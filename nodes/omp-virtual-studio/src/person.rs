//! Freistellen ohne Stanzwand: ein kleines Netz (256×144) liefert eine grobe Personenmaske, ein geführter Filter zieht sie am
//! Helligkeitsbild auf ein Viertel der Bildauflösung nach, die Matte entsteht daraus in halber Auflösung.
//!
//! Das Netz läuft im Bildtakt des Ausgangs mit (`every` = nur jedes n-te Bild); dazwischen werden nur die Filterwerte auf das neue
//! Bild angewandt. Es gibt keine zusätzliche Bildverzögerung.

use crate::key::{Matte, multiversion, round_u};
use crate::rows::{Row, unpack};
use crate::tflite::{Model, half_pixel};

pub struct Person {
    model: Model,
    /// Geglättete Maske in Modellauflösung (1 = Person).
    mask: Vec<f32>,
    fresh: bool,
    frame: u32,
    q: Quarter,
    a: Vec<f32>,
    b: Vec<f32>,
    boxes: Boxes,
    /// Rechenzeit der letzten Erkennung (Netz und Filter) in Millisekunden.
    pub infer_ms: f32,
}

/// Verkleinertes Bild (Viertel in beiden Richtungen), Werte 0…1 bzw. Farbe um 0.
#[derive(Default)]
struct Quarter {
    w: usize,
    h: usize,
    y: Vec<f32>,
    cb: Vec<f32>,
    cr: Vec<f32>,
}

impl Quarter {
    fn fill(&mut self, src: &[u8], stride: usize, w: usize, h: usize, row: &mut Row) {
        (self.w, self.h) = (w / 4, h / 4);
        let n = self.w * self.h;
        for v in [&mut self.y, &mut self.cb, &mut self.cr] {
            v.resize(n, 0.0);
        }
        for qy in 0..self.h {
            unpack(&src[(qy * 4 + 2) * stride..], row, w);
            let at = qy * self.w;
            for (x, p) in row.y.chunks_exact(4).take(self.w).enumerate() {
                self.y[at + x] = ((p[0] + p[1] + p[2] + p[3]) as f32 * 0.25 - 64.0) / 876.0;
            }
            for (o, c) in [(&mut self.cb, &row.u), (&mut self.cr, &row.v)] {
                for (x, p) in c.chunks_exact(2).take(self.w).enumerate() {
                    o[at + x] = ((p[0] + p[1]) as f32 * 0.5 - 512.0) / 896.0;
                }
            }
        }
    }

    /// Eingabe des Netzes: RGB 0…1 (BT.709).
    fn rgb(&self, out: &mut [f32], ow: usize, oh: usize) {
        let xs: Vec<(usize, usize, f32)> = (0..ow).map(|x| half_pixel(x, ow, self.w)).collect();
        let mut line = vec![0f32; self.w];
        let mut planes = [vec![0f32; ow], vec![0f32; ow], vec![0f32; ow]];
        for (y, out) in out.chunks_exact_mut(ow * 3).enumerate() {
            let (y0, y1, fy) = half_pixel(y, oh, self.h);
            for (o, p) in planes.iter_mut().zip([&self.y, &self.cb, &self.cr]) {
                mix(&p[y0 * self.w..][..self.w], &p[y1 * self.w..][..self.w], fy, &mut line);
                o.iter_mut().zip(&xs).for_each(|(o, (a, b, f))| *o = line[*a] * (1.0 - f) + line[*b] * f);
            }
            let [py, pcb, pcr] = &planes;
            for (x, px) in out.chunks_exact_mut(3).enumerate() {
                let (y, cb, cr) = (py[x], pcb[x], pcr[x]);
                px[0] = (y + 1.5748 * cr).clamp(0.0, 1.0);
                px[1] = (y - 0.1873 * cb - 0.4681 * cr).clamp(0.0, 1.0);
                px[2] = (y + 1.8556 * cb).clamp(0.0, 1.0);
            }
        }
    }
}

/// Hilfsspeicher des Kastenfilters.
#[derive(Default)]
pub struct Boxes {
    sum: Vec<f32>,
    tmp: Vec<f32>,
}

impl Boxes {
    /// Mittelwert im Quadrat ±r (am Rand über die vorhandenen Werte), an Ort und Stelle.
    pub fn mean(&mut self, p: &mut [f32], w: usize, h: usize, r: usize) {
        self.tmp.resize(w * h, 0.0);
        self.sum.clear();
        self.sum.resize(w, 0.0);
        // senkrecht
        for y in 0..r.min(h) {
            add(&mut self.sum, &p[y * w..][..w], 1.0);
        }
        for y in 0..h {
            if y + r < h {
                add(&mut self.sum, &p[(y + r) * w..][..w], 1.0);
            }
            if y > r {
                add(&mut self.sum, &p[(y - r - 1) * w..][..w], -1.0);
            }
            let n = 1.0 / ((y + r).min(h - 1) - y.saturating_sub(r) + 1) as f32;
            self.tmp[y * w..][..w].iter_mut().zip(&self.sum).for_each(|(o, s)| *o = s * n);
        }
        // waagerecht, acht Zeilen nebeneinander (die laufende Summe einer einzelnen Zeile ließe den Prozessor warten)
        for (o, i) in p.chunks_mut(8 * w).zip(self.tmp.chunks(8 * w)) {
            if o.len() == 8 * w { lines::<8>(i, o, w, r) } else { o.chunks_exact_mut(w).zip(i.chunks_exact(w)).for_each(|(o, i)| lines::<1>(i, o, w, r)) }
        }
    }
}

/// Laufender Mittelwert ±r über `N` Zeilen gleichzeitig.
#[inline(always)]
#[allow(clippy::needless_range_loop)]
fn lines<const N: usize>(i: &[f32], o: &mut [f32], w: usize, r: usize) {
    let rows: [&[f32]; N] = std::array::from_fn(|k| &i[k * w..][..w]);
    let mut s = [0f32; N];
    for x in 0..r.min(w) {
        (0..N).for_each(|k| s[k] += rows[k][x]);
    }
    for x in 0..w {
        if x + r < w {
            (0..N).for_each(|k| s[k] += rows[k][x + r]);
        }
        if x > r {
            (0..N).for_each(|k| s[k] -= rows[k][x - r - 1]);
        }
        let n = 1.0 / ((x + r).min(w - 1) - x.saturating_sub(r) + 1) as f32;
        (0..N).for_each(|k| o[k * w + x] = s[k] * n);
    }
}

fn add(a: &mut [f32], b: &[f32], f: f32) {
    a.iter_mut().zip(b).for_each(|(a, b)| *a += b * f);
}

impl Person {
    pub fn load(path: &std::path::Path) -> Result<Person, String> {
        let data = std::fs::read(path).map_err(|e| format!("{}: {e}", path.display()))?;
        let model = Model::load(&data)?;
        let (i, o) = (model.input_shape(), model.output_shape());
        if i.2 != 3 || o != (i.0, i.1, 1) {
            return Err(format!("Modell mit Ein-/Ausgang {i:?}/{o:?} nicht verwendbar"));
        }
        Ok(Person { mask: vec![0.0; o.0 * o.1], model, fresh: true, frame: 0, q: Quarter::default(), a: vec![], b: vec![], boxes: Boxes::default(), infer_ms: 0.0 })
    }

    /// Nach einem Quellwechsel: keine Glättung mit dem alten Bild.
    pub fn reset(&mut self) {
        self.fresh = true;
        self.frame = 0;
    }

    /// Füllt `matte` (Hintergrundanteil, halbe Auflösung). `softness` 0…1 = Breite der Kante, `shrink` 0…1 = Kante nach innen.
    #[allow(clippy::too_many_arguments)]
    pub fn matte(&mut self, src: &[u8], stride: usize, w: usize, h: usize, every: u32, softness: f32, shrink: f32, row: &mut Row, matte: &mut Matte) {
        if self.fresh || self.frame.is_multiple_of(every.max(1)) {
            let t = crate::render::thread_cpu_ms();
            self.infer(src, stride, w, h, row);
            self.infer_ms = (crate::render::thread_cpu_ms() - t) as f32;
        }
        self.frame = self.frame.wrapping_add(1);
        matte.resize(w / 2, h / 2);
        // Die Kante wird leicht nach innen gezogen: der Saum trägt noch Farbe des echten Hintergrunds.
        let gain = 1.0 / softness.clamp(0.1, 1.0);
        let (qw, qh) = (self.q.w, self.q.h);
        let mut lines = [vec![0f32; qw + 1], vec![0f32; qw + 1]];
        let mut wide = [vec![0f32; w / 2], vec![0f32; w / 2]];
        for (my, out) in matte.data.chunks_exact_mut(w / 2).enumerate() {
            unpack(&src[my * 2 * stride..], row, w);
            let (y0, y1, t) = half_pixel(my, h / 2, qh);
            for ((l, o), p) in lines.iter_mut().zip(&mut wide).zip([&self.a, &self.b]) {
                mix(&p[y0 * qw..][..qw], &p[y1 * qw..][..qw], t, &mut l[..qw]);
                l[qw] = l[qw - 1];
                crate::key::widen(l, o);
            }
            alpha_row(&row.y[..w], &wide[0], &wide[1], gain, 0.5 + 0.5 * shrink, out);
        }
    }

    fn infer(&mut self, src: &[u8], stride: usize, w: usize, h: usize, row: &mut Row) {
        self.q.fill(src, stride, w, h, row);
        let (mh, mw, _) = self.model.input_shape();
        self.q.rgb(self.model.input_mut(), mw, mh);
        self.model.run();
        // Zeitliche Glättung: kleine Änderungen (Flimmern) stark, große (Bewegung) gar nicht dämpfen.
        for (m, n) in self.mask.iter_mut().zip(self.model.output()) {
            let d = n - *m;
            *m += d * if self.fresh { 1.0 } else { (0.35 + 1.6 * d.abs()).min(1.0) };
            // Verschwindend kleine Werte rechnet der Prozessor um ein Vielfaches langsamer (Denormalzahlen).
            if *m < 1e-4 {
                *m = 0.0;
            }
        }
        self.fresh = false;
        self.guide(mw, mh);
    }

    /// Geführter Filter (He, Sun, Tang 2010): Maske ≈ a · Helligkeit + b, a und b je Umgebung ausgeglichen.
    fn guide(&mut self, mw: usize, mh: usize) {
        let (w, h) = (self.q.w, self.q.h);
        let n = w * h;
        let r = (w / 60).max(2);
        let i = &self.q.y;
        let mut p = vec![0f32; n];
        let xs: Vec<(usize, usize, f32)> = (0..w).map(|x| half_pixel(x, w, mw)).collect();
        let mut m = vec![0f32; mw];
        for (y, line) in p.chunks_exact_mut(w).enumerate() {
            let (y0, y1, fy) = half_pixel(y, h, mh);
            mix(&self.mask[y0 * mw..][..mw], &self.mask[y1 * mw..][..mw], fy, &mut m);
            line.iter_mut().zip(&xs).for_each(|(o, (a, b, f))| *o = m[*a] * (1.0 - f) + m[*b] * f);
        }
        self.a.resize(n, 0.0);
        self.b.resize(n, 0.0);
        self.a.iter_mut().zip(&p).zip(i).for_each(|((o, p), i)| *o = p * i);
        let mut ii: Vec<f32> = i.iter().map(|v| v * v).collect();
        let mut mi = i.clone();
        for v in [&mut p, &mut self.a, &mut ii, &mut mi] {
            self.boxes.mean(v, w, h, r);
        }
        for x in 0..n {
            let a = (self.a[x] - mi[x] * p[x]) / (ii[x] - mi[x] * mi[x] + 4e-4);
            self.a[x] = a;
            self.b[x] = p[x] - a * mi[x];
        }
        self.boxes.mean(&mut self.a, w, h, r);
        self.boxes.mean(&mut self.b, w, h, r);
    }
}

multiversion! {
    pub fn mix(a: &[f32], b: &[f32], t: f32, o: &mut [f32]) {
        o.iter_mut().zip(a).zip(b).for_each(|((o, a), b)| *o = a + (b - a) * t);
    }
}

multiversion! {
    /// Hintergrundanteil einer Zeile in halber Breite aus Filterwerten und Helligkeit; `mid` = Maskenwert auf der Kante.
    pub fn alpha_row(y: &[u16], a: &[f32], b: &[f32], gain: f32, mid: f32, out: &mut [u8]) {
        let n = out.len();
        let (y, a, b) = (&y[..2 * n], &a[..n], &b[..n]);
        for x in 0..n {
            let l = ((y[2 * x] as f32 + y[2 * x + 1] as f32) * 0.5 - 64.0) * (1.0 / 876.0);
            let m = 0.5 - (a[x] * l + b[x] - mid) * gain;
            out[x] = round_u(m.clamp(0.0, 1.0) * 255.0) as u8;
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn kastenfilter_erhaelt_flaechen_und_mittelt() {
        let (w, h) = (20, 12);
        let mut flat = vec![0.7f32; w * h];
        let mut b = Boxes::default();
        b.mean(&mut flat, w, h, 3);
        assert!(flat.iter().all(|v| (v - 0.7).abs() < 1e-5));
        let mut dot = vec![0f32; w * h];
        dot[6 * w + 10] = 1.0;
        b.mean(&mut dot, w, h, 1);
        assert!((dot[5 * w + 9] - 1.0 / 9.0).abs() < 1e-6 && dot[4 * w + 9].abs() < 1e-6);
        assert!((dot.iter().sum::<f32>() - 1.0).abs() < 1e-5);
    }
}
