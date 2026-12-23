//! Kleiner Ausführer für das Personen-Modell (`selfie_segmenter_landscape.tflite`, 33 Mio. Multiplikationen je Bild).
//!
//! Warum selbst: das Modell braucht nur zehn einfache Rechenarten auf `f32`. Eine allgemeine Laufzeit brächte gemessen rund
//! 35 MB Programm, zehn Minuten Bauzeit und viele fremde Pakete mit, und die reine Rust-Laufzeit kennt eine der Rechenarten
//! dieses Modells nicht. Gelesen wird die unveränderte Originaldatei des Herausgebers (TensorFlow-Lite-Format, FlatBuffers).
//!
//! Unbekannte Rechenarten, Formen oder beschädigte Dateien ergeben einen Fehler beim Laden, nie einen Absturz: jeder Zugriff auf
//! die Datei ist bereichsgeprüft, alle Formen werden vor dem ersten Bild festgelegt.

use crate::key::multiversion;

struct Buf<'a>(&'a [u8]);
type R<T> = Result<T, String>;

impl Buf<'_> {
    fn bytes<const N: usize>(&self, at: usize) -> R<[u8; N]> {
        at.checked_add(N).and_then(|e| self.0.get(at..e)).map(|s| s.try_into().expect("Länge N")).ok_or_else(|| "Modelldatei beschädigt".to_string())
    }
    fn u32(&self, at: usize) -> R<usize> {
        Ok(u32::from_le_bytes(self.bytes(at)?) as usize)
    }
    fn i32(&self, at: usize) -> R<i32> {
        Ok(i32::from_le_bytes(self.bytes(at)?))
    }
    fn follow(&self, at: usize) -> R<usize> {
        Ok(at + self.u32(at)?)
    }
    /// Lage des Feldes `n` einer Tabelle (`None` = Vorgabewert).
    fn field(&self, table: usize, n: usize) -> R<Option<usize>> {
        let vt = (table as i64 - self.i32(table)? as i64).try_into().map_err(|_| "Modelldatei beschädigt")?;
        let size = u16::from_le_bytes(self.bytes(vt)?) as usize;
        let o = 4 + 2 * n;
        if o + 2 > size {
            return Ok(None);
        }
        let off = u16::from_le_bytes(self.bytes(vt + o)?) as usize;
        Ok((off != 0).then_some(table + off))
    }
    fn vector(&self, table: usize, n: usize) -> R<(usize, usize)> {
        let Some(f) = self.field(table, n)? else { return Ok((0, 0)) };
        let v = self.follow(f)?;
        let len = self.u32(v)?;
        if len > self.0.len() {
            return Err("Modelldatei beschädigt".into());
        }
        Ok((v + 4, len))
    }
    fn tables(&self, table: usize, n: usize) -> R<Vec<usize>> {
        let (at, len) = self.vector(table, n)?;
        (0..len).map(|i| self.follow(at + 4 * i)).collect()
    }
    fn ints(&self, table: usize, n: usize) -> R<Vec<i32>> {
        let (at, len) = self.vector(table, n)?;
        (0..len).map(|i| self.i32(at + 4 * i)).collect()
    }
    fn byte(&self, table: usize, n: usize) -> R<u8> {
        self.field(table, n)?.map_or(Ok(0), |f| Ok(self.bytes::<1>(f)?[0]))
    }
}

fn half_to_f32(h: u16) -> f32 {
    let (sign, exp, man) = ((h >> 15) as u32, (h >> 10 & 31) as i32, (h & 1023) as f32);
    let v = match exp {
        0 => man * 2f32.powi(-24),
        31 => 0.0, // Unendlich/NaN kommt in Gewichten nicht vor
        _ => (1.0 + man / 1024.0) * 2f32.powi(exp - 15),
    };
    if sign == 1 { -v } else { v }
}

/// (Höhe, Breite, Kanäle)
type Shape = (usize, usize, usize);

#[derive(Clone, Copy)]
enum Unary {
    Relu,
    HardSwish,
    Sigmoid,
}

enum Op {
    /// Faltung mit `k`×`k`, Gewichte zu Streifen umgeordnet (s. `pack_weights`).
    Conv { input: usize, out: usize, k: usize, stride: usize, pad: (usize, usize), w: Vec<f32>, bias: Vec<f32> },
    Depthwise { input: usize, out: usize, k: usize, stride: usize, pad: (usize, usize), w: Vec<f32>, bias: Vec<f32> },
    Unary { input: usize, out: usize, f: Unary },
    Mean { input: usize, out: usize },
    Add { a: usize, b: usize, out: usize },
    /// `b` ist entweder gleich groß oder ein Wert je Kanal.
    Mul { a: usize, b: usize, out: usize },
    Resize { input: usize, out: usize },
    /// Umgekehrte Faltung 2×2 mit Schrittweite 2 auf einen Kanal.
    Up2 { input: usize, out: usize, w: Vec<f32>, bias: f32 },
}

pub struct Model {
    ops: Vec<Op>,
    shapes: Vec<Shape>,
    values: Vec<Vec<f32>>,
    input: usize,
    output: usize,
    patch: Vec<f32>,
}

/// Gewichte `[aus][k][k][ein]` → Streifen zu 16 Ausgängen, darin je Eingang 16 Werte nebeneinander (Rest mit 0 aufgefüllt).
fn pack_weights(w: &[f32], outs: usize, ins: usize) -> Vec<f32> {
    let mut p = vec![0.0; outs.div_ceil(16) * 16 * ins];
    for o in 0..outs {
        for i in 0..ins {
            p[o / 16 * 16 * ins + i * 16 + o % 16] = w[o * ins + i];
        }
    }
    p
}

impl Model {
    pub fn load(data: &[u8]) -> R<Model> {
        let b = Buf(data);
        if data.get(4..8) != Some(b"TFL3") {
            return Err("keine TensorFlow-Lite-Datei".into());
        }
        let root = b.follow(0)?;
        let mut codes = Vec::new();
        for c in b.tables(root, 1)? {
            let old = b.byte(c, 0)? as i32;
            let new = b.field(c, 3)?.map_or(Ok(0), |f| b.i32(f))?;
            let (at, len) = b.vector(c, 1)?;
            codes.push((old.max(new), data.get(at..at + len).unwrap_or_default().to_vec()));
        }
        let graph = *b.tables(root, 2)?.first().ok_or("Modell ohne Graph")?;
        let buffers = b.tables(root, 4)?;
        let mut dims: Vec<Vec<usize>> = Vec::new();
        let mut constants: Vec<Option<Vec<f32>>> = Vec::new();
        let mut total = 0usize;
        for t in b.tables(graph, 0)? {
            let d: Vec<usize> = b.ints(t, 0)?.into_iter().map(|v| v.clamp(0, 1 << 16) as usize).collect();
            let kind = b.byte(t, 1)?;
            let index = b.field(t, 2)?.map_or(Ok(0), |f| b.u32(f))?;
            let (at, len) = b.vector(*buffers.get(index).ok_or("Modelldatei beschädigt")?, 0)?;
            let raw = if len > 0 { data.get(at..at + len).ok_or("Modelldatei beschädigt")? } else { &[] };
            let count = d.iter().try_fold(1usize, |a, x| a.checked_mul(*x)).filter(|n| *n <= 1 << 22).ok_or("Modell zu groß")?;
            total += count;
            let value: Option<Vec<f32>> = match kind {
                0 if !raw.is_empty() => Some(raw.chunks_exact(4).map(|c| f32::from_le_bytes([c[0], c[1], c[2], c[3]])).collect()),
                1 if !raw.is_empty() => Some(raw.chunks_exact(2).map(|c| half_to_f32(u16::from_le_bytes([c[0], c[1]]))).collect()),
                _ => None,
            };
            if value.as_ref().is_some_and(|v| v.len() != count) {
                return Err("Modelldatei beschädigt".into());
            }
            dims.push(d);
            constants.push(value);
        }
        if total > 1 << 24 {
            return Err("Modell zu groß".into());
        }
        let shape = |t: usize| -> R<Shape> {
            match dims[t][..] {
                [1, h, w, c] if h * w * c > 0 => Ok((h, w, c)),
                _ => Err(format!("Form {:?} nicht unterstützt", dims[t])),
            }
        };
        let mut ops = Vec::new();
        for o in b.tables(graph, 3)? {
            let code = b.field(o, 0)?.map_or(Ok(0), |f| b.u32(f))?;
            let (code, name) = codes.get(code).ok_or("Modelldatei beschädigt")?;
            let ids = |n: usize| -> R<Vec<usize>> {
                b.ints(o, n)?.into_iter().map(|v| usize::try_from(v).ok().filter(|v| *v < dims.len()).ok_or_else(|| "Modelldatei beschädigt".to_string())).collect()
            };
            let (i, out) = (ids(1)?, *ids(2)?.first().ok_or("Modelldatei beschädigt")?);
            let arg = |n: usize| i.get(n).copied().ok_or_else(|| "Modelldatei beschädigt".to_string());
            let options = b.field(o, 4)?.map(|f| b.follow(f)).transpose()?;
            let opt = |n: usize| options.map_or(Ok(0), |t| b.byte(t, n));
            let constant = |t: usize| constants[t].clone().ok_or_else(|| "Gewichte fehlen".to_string());
            let same = |ok: bool| if ok { Ok(()) } else { Err(format!("Formen passen nicht (Rechenart {code})")) };
            // Rand wie im Original („SAME“: Überhang hinten/unten größer; „VALID“: keiner)
            let padding = |size: usize, outs: usize, k: usize, stride: usize| ((outs - 1) * stride + k).saturating_sub(size) / 2;
            match code {
                // f16 → f32: beim Laden erledigt
                6 => constants[out] = Some(constant(arg(0)?)?),
                3 | 4 => {
                    let (s, d, wd) = (shape(arg(0)?)?, shape(out)?, dims[arg(1)?].clone());
                    let (w, bias) = (constant(arg(1)?)?, constant(arg(2)?)?);
                    let depthwise = *code == 4;
                    let [a, k, k2, c] = wd[..] else { return Err("Gewichte: falsche Form".into()) };
                    let stride = opt(1)? as usize;
                    same(k == k2 && k > 0 && stride > 0 && opt(1)? == opt(2)? && bias.len() == d.2 && opt(if depthwise { 4 } else { 3 })? == 0)?;
                    let valid = opt(0)? == 1;
                    let size = |n: usize| if valid { (n + stride).saturating_sub(k) / stride } else { n.div_ceil(stride) };
                    same((d.0, d.1) == (size(s.0), size(s.1)))?;
                    let pad = if valid { (0, 0) } else { (padding(s.0, d.0, k, stride), padding(s.1, d.1, k, stride)) };
                    if depthwise {
                        same(a == 1 && c == s.2 && c == d.2 && opt(3)? == 1)?;
                        ops.push(Op::Depthwise { input: arg(0)?, out, k, stride, pad, w, bias });
                    } else {
                        same(a == d.2 && c == s.2)?;
                        let mut bias = bias;
                        bias.resize(d.2.div_ceil(16) * 16, 0.0);
                        ops.push(Op::Conv { input: arg(0)?, out, k, stride, pad, w: pack_weights(&w, d.2, c * k * k), bias });
                    }
                }
                14 | 19 | 117 => {
                    same(shape(arg(0)?)? == shape(out)?)?;
                    let f = match code {
                        14 => Unary::Sigmoid,
                        19 => Unary::Relu,
                        _ => Unary::HardSwish,
                    };
                    ops.push(Op::Unary { input: arg(0)?, out, f });
                }
                40 => {
                    let (s, d) = (shape(arg(0)?)?, shape(out)?);
                    same(d == (1, 1, s.2))?;
                    ops.push(Op::Mean { input: arg(0)?, out });
                }
                0 => {
                    let (a, c) = (arg(0)?, arg(1)?);
                    same(shape(a)? == shape(c)? && shape(a)? == shape(out)? && opt(0)? == 0)?;
                    ops.push(Op::Add { a, b: c, out });
                }
                18 => {
                    let (a, c) = (arg(0)?, arg(1)?);
                    let (sa, sc) = (shape(a)?, shape(c)?);
                    same((sc == sa || sc == (1, 1, sa.2)) && sa == shape(out)? && opt(0)? == 0)?;
                    ops.push(Op::Mul { a, b: c, out });
                }
                23 => {
                    let (s, d) = (shape(arg(0)?)?, shape(out)?);
                    same(s.2 == d.2 && opt(2)? == 0 && opt(3)? == 1)?;
                    ops.push(Op::Resize { input: arg(0)?, out });
                }
                32 if name == b"Convolution2DTransposeBias" => {
                    let (s, d) = (shape(arg(0)?)?, shape(out)?);
                    same(dims[arg(1)?] == [1, 2, 2, s.2] && d == (s.0 * 2, s.1 * 2, 1))?;
                    ops.push(Op::Up2 { input: arg(0)?, out, w: constant(arg(1)?)?, bias: *constant(arg(2)?)?.first().ok_or("Gewichte fehlen")? });
                }
                _ => return Err(format!("Rechenart {code} {} nicht unterstützt", String::from_utf8_lossy(name))),
            }
        }
        let one = |n: usize| -> R<usize> {
            let v = b.ints(graph, n)?;
            v.first().and_then(|v| usize::try_from(*v).ok()).filter(|v| v < &dims.len()).ok_or_else(|| "Modelldatei beschädigt".to_string())
        };
        let (input, output) = (one(1)?, one(2)?);
        shape(input)?;
        shape(output)?;
        // Jeder Zwischenwert muss vor seiner Verwendung entstehen; nur diese bekommen Speicher.
        let mut ready = vec![false; dims.len()];
        ready[input] = true;
        for op in &ops {
            let (ins, out) = op.wires();
            if ins.iter().any(|i| !ready[*i] || *i == out) {
                return Err("Reihenfolge der Rechenschritte ungültig".into());
            }
            ready[out] = true;
        }
        if !ready[output] {
            return Err("Ausgang wird nicht berechnet".into());
        }
        let shapes: Vec<Shape> = (0..dims.len()).map(|t| if ready[t] { shape(t) } else { Ok((0, 0, 0)) }).collect::<R<_>>()?;
        let values = shapes.iter().map(|s| vec![0.0; s.0 * s.1 * s.2]).collect();
        Ok(Model { ops, shapes, values, input, output, patch: Vec::new() })
    }

    /// (Höhe, Breite, Kanäle)
    pub fn input_shape(&self) -> Shape {
        self.shapes[self.input]
    }
    pub fn output_shape(&self) -> Shape {
        self.shapes[self.output]
    }
    pub fn input_mut(&mut self) -> &mut [f32] {
        &mut self.values[self.input]
    }
    pub fn output(&self) -> &[f32] {
        &self.values[self.output]
    }

    pub fn run(&mut self) {
        for op in &self.ops {
            let (_, out) = op.wires();
            let mut o = std::mem::take(&mut self.values[out]);
            let (v, s, d) = (&self.values, &self.shapes, self.shapes[out]);
            match op {
                Op::Conv { input, k, stride, pad, w, bias, .. } => conv(&v[*input], s[*input], &mut o, d, *k, *stride, *pad, w, bias, &mut self.patch),
                Op::Depthwise { input, k, stride, pad, w, bias, .. } => depthwise(&v[*input], s[*input], &mut o, d, *k, *stride, *pad, w, bias),
                Op::Unary { input, f: Unary::Relu, .. } => relu(&v[*input], &mut o),
                Op::Unary { input, f: Unary::HardSwish, .. } => hard_swish(&v[*input], &mut o),
                Op::Unary { input, f: Unary::Sigmoid, .. } => o.iter_mut().zip(&v[*input]).for_each(|(o, x)| *o = 1.0 / (1.0 + (-x).exp())),
                Op::Mean { input, .. } => mean(&v[*input], &mut o),
                Op::Add { a, b, .. } => add(&v[*a], &v[*b], &mut o),
                Op::Mul { a, b, .. } => mul(&v[*a], &v[*b], &mut o),
                Op::Resize { input, .. } => resize(&v[*input], s[*input], &mut o, d),
                Op::Up2 { input, w, bias, .. } => up2(&v[*input], s[*input], &mut o, w, *bias),
            }
            self.values[out] = o;
        }
    }
}

impl Op {
    fn wires(&self) -> (Vec<usize>, usize) {
        match self {
            Op::Conv { input, out, .. }
            | Op::Depthwise { input, out, .. }
            | Op::Unary { input, out, .. }
            | Op::Mean { input, out }
            | Op::Resize { input, out }
            | Op::Up2 { input, out, .. } => (vec![*input], *out),
            Op::Add { a, b, out } | Op::Mul { a, b, out } => (vec![*a, *b], *out),
        }
    }
}

/// Kern: `P` Bildpunkte gegen einen Gewichtsstreifen mit 16 Ausgängen.
#[inline(always)]
fn kernel<const P: usize>(x: &[f32], ins: usize, w: &[f32], bias: &[f32], out: &mut [f32], outs: usize, at: usize) {
    let mut acc = [[0f32; 16]; P];
    acc.fill(bias[..16].try_into().expect("16 Werte"));
    for (i, w) in w.chunks_exact(16).take(ins).enumerate() {
        let w: &[f32; 16] = w.try_into().expect("16 Werte");
        for (p, a) in acc.iter_mut().enumerate() {
            let v = x[p * ins + i];
            for k in 0..16 {
                a[k] = fma(v, w[k], a[k]);
            }
        }
    }
    let n = (outs - at).min(16);
    for (p, a) in acc.iter().enumerate() {
        out[p * outs + at..p * outs + at + n].copy_from_slice(&a[..n]);
    }
}

/// Auf x86-64 ohne FMA wäre `mul_add` ein Bibliotheksaufruf je Wert.
#[inline(always)]
fn fma(a: f32, b: f32, c: f32) -> f32 {
    if cfg!(any(target_feature = "fma", target_arch = "aarch64")) { a.mul_add(b, c) } else { a * b + c }
}

multiversion! {
    pub fn conv(x: &[f32], s: Shape, o: &mut [f32], d: Shape, k: usize, stride: usize, pad: (usize, usize), w: &[f32], bias: &[f32], patch: &mut Vec<f32>) {
        let ins = s.2 * k * k;
        for (oy, row) in o.chunks_exact_mut(d.1 * d.2).enumerate() {
            let line: &[f32] = if k == 1 && stride == 1 {
                &x[oy * s.1 * s.2..(oy + 1) * s.1 * s.2]
            } else {
                patch.clear();
                patch.resize(d.1 * ins, 0.0);
                for (ox, p) in patch.chunks_exact_mut(ins).enumerate() {
                    for (ky, p) in p.chunks_exact_mut(k * s.2).enumerate() {
                        let y = (oy * stride + ky) as isize - pad.0 as isize;
                        for (kx, p) in p.chunks_exact_mut(s.2).enumerate() {
                            let xx = (ox * stride + kx) as isize - pad.1 as isize;
                            if y >= 0 && (y as usize) < s.0 && xx >= 0 && (xx as usize) < s.1 {
                                let at = (y as usize * s.1 + xx as usize) * s.2;
                                p.copy_from_slice(&x[at..at + s.2]);
                            }
                        }
                    }
                }
                patch
            };
            for (panel, (w, b)) in w.chunks_exact(16 * ins).zip(bias.chunks_exact(16)).enumerate() {
                let mut px = 0;
                while px + 4 <= d.1 {
                    kernel::<4>(&line[px * ins..], ins, w, b, &mut row[px * d.2..], d.2, panel * 16);
                    px += 4;
                }
                while px < d.1 {
                    kernel::<1>(&line[px * ins..], ins, w, b, &mut row[px * d.2..], d.2, panel * 16);
                    px += 1;
                }
            }
        }
    }
}

multiversion! {
    pub fn depthwise(x: &[f32], s: Shape, o: &mut [f32], d: Shape, k: usize, stride: usize, pad: (usize, usize), w: &[f32], bias: &[f32]) {
        let c = s.2;
        for (i, out) in o.chunks_exact_mut(c).enumerate() {
            let (oy, ox) = (i / d.1, i % d.1);
            out.copy_from_slice(&bias[..c]);
            for ky in 0..k {
                let y = (oy * stride + ky) as isize - pad.0 as isize;
                if y < 0 || y as usize >= s.0 {
                    continue;
                }
                for kx in 0..k {
                    let xx = (ox * stride + kx) as isize - pad.1 as isize;
                    if xx < 0 || xx as usize >= s.1 {
                        continue;
                    }
                    let at = (y as usize * s.1 + xx as usize) * c;
                    let (x, w) = (&x[at..at + c], &w[(ky * k + kx) * c..][..c]);
                    for n in 0..c {
                        out[n] = fma(x[n], w[n], out[n]);
                    }
                }
            }
        }
    }
}

multiversion! {
    pub fn relu(x: &[f32], o: &mut [f32]) {
        o.iter_mut().zip(x).for_each(|(o, x)| *o = x.max(0.0));
    }
}
multiversion! {
    pub fn hard_swish(x: &[f32], o: &mut [f32]) {
        o.iter_mut().zip(x).for_each(|(o, x)| *o = x * (x + 3.0).clamp(0.0, 6.0) * (1.0 / 6.0));
    }
}
multiversion! {
    pub fn add(a: &[f32], b: &[f32], o: &mut [f32]) {
        o.iter_mut().zip(a).zip(b).for_each(|((o, a), b)| *o = a + b);
    }
}
multiversion! {
    pub fn mul(a: &[f32], b: &[f32], o: &mut [f32]) {
        for (o, a) in o.chunks_exact_mut(b.len()).zip(a.chunks_exact(b.len())) {
            o.iter_mut().zip(a).zip(b).for_each(|((o, a), b)| *o = a * b);
        }
    }
}
multiversion! {
    pub fn mean(x: &[f32], o: &mut [f32]) {
        let c = o.len();
        o.fill(0.0);
        for x in x.chunks_exact(c) {
            o.iter_mut().zip(x).for_each(|(o, x)| *o += x);
        }
        let n = c as f32 / x.len() as f32;
        o.iter_mut().for_each(|o| *o *= n);
    }
}

/// Stützstellen einer bilinearen Vergrößerung mit Pixelmitten: (links, rechts, Anteil rechts).
pub fn half_pixel(o: usize, outs: usize, ins: usize) -> (usize, usize, f32) {
    let p = ((o as f32 + 0.5) * ins as f32 / outs as f32 - 0.5).max(0.0);
    let i = (p as usize).min(ins - 1);
    (i, (i + 1).min(ins - 1), p - i as f32)
}

multiversion! {
    pub fn resize(x: &[f32], s: Shape, o: &mut [f32], d: Shape) {
        let c = s.2;
        for (i, out) in o.chunks_exact_mut(c).enumerate() {
            let (y0, y1, fy) = half_pixel(i / d.1, d.0, s.0);
            let (x0, x1, fx) = half_pixel(i % d.1, d.1, s.1);
            let at = |y: usize, xx: usize| &x[(y * s.1 + xx) * c..][..c];
            let (a, b, e, f) = (at(y0, x0), at(y0, x1), at(y1, x0), at(y1, x1));
            let (wa, wb, we, wf) = ((1.0 - fy) * (1.0 - fx), (1.0 - fy) * fx, fy * (1.0 - fx), fy * fx);
            for n in 0..c {
                out[n] = a[n] * wa + b[n] * wb + e[n] * we + f[n] * wf;
            }
        }
    }
}

multiversion! {
    pub fn up2(x: &[f32], s: Shape, o: &mut [f32], w: &[f32], bias: f32) {
        let (c, ow) = (s.2, s.1 * 2);
        for (i, x) in x.chunks_exact(c).enumerate() {
            let (y, xx) = (i / s.1 * 2, i % s.1 * 2);
            for (k, w) in w.chunks_exact(c).enumerate() {
                let sum: f32 = x.iter().zip(w).map(|(x, w)| x * w).sum();
                o[(y + k / 2) * ow + xx + k % 2] = sum + bias;
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn halbe_genauigkeit() {
        for (h, f) in [(0x3c00u16, 1.0f32), (0xc000, -2.0), (0x3555, 0.33325195), (0x0001, 5.9604645e-8), (0, 0.0)] {
            assert_eq!(half_to_f32(h), f);
        }
    }

    #[test]
    fn faltung_wie_von_hand_gerechnet() {
        // 5×7×3 → 3×4×18, Kern 3×3, Schrittweite 2, gegen die direkte Summe.
        let (s, d, k) = ((5usize, 7usize, 3usize), (3usize, 4usize, 18usize), 3usize);
        let x: Vec<f32> = (0..s.0 * s.1 * s.2).map(|i| ((i * 37 % 19) as f32 - 9.0) / 7.0).collect();
        let w: Vec<f32> = (0..d.2 * k * k * s.2).map(|i| ((i * 53 % 23) as f32 - 11.0) / 9.0).collect();
        let mut bias: Vec<f32> = (0..d.2).map(|i| i as f32 / 10.0).collect();
        let mut o = vec![0.0; d.0 * d.1 * d.2];
        let plain = bias.clone();
        bias.resize(32, 0.0);
        conv(&x, s, &mut o, d, k, 2, (1, 1), &pack_weights(&w, d.2, k * k * s.2), &bias, &mut Vec::new());
        for (i, got) in o.iter().enumerate() {
            let (c, px) = (i % d.2, i / d.2);
            let (oy, ox) = (px / d.1, px % d.1);
            let mut want = plain[c];
            for (ky, kx, ch) in (0..27).map(|n| (n / 9, n / 3 % 3, n % 3)) {
                let (y, xx) = ((oy * 2 + ky).wrapping_sub(1), (ox * 2 + kx).wrapping_sub(1));
                if y < s.0 && xx < s.1 {
                    want += x[(y * s.1 + xx) * 3 + ch] * w[c * 27 + (ky * 3 + kx) * 3 + ch];
                }
            }
            assert!((got - want).abs() < 1e-4, "{i}: {got} statt {want}");
        }
    }

    #[test]
    fn beschaedigte_dateien_ergeben_fehler() {
        assert!(Model::load(b"").is_err());
        assert!(Model::load(b"\x1c\0\0\0TFL3").is_err());
        let mut x = 7u32;
        for _ in 0..200 {
            let mut d: Vec<u8> = (0..256)
                .map(|_| {
                    x = x.wrapping_mul(1664525).wrapping_add(1013904223);
                    (x >> 28) as u8
                })
                .collect();
            d[4..8].copy_from_slice(b"TFL3");
            let _ = Model::load(&d);
        }
    }
}
