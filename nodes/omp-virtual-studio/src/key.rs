//! Chroma-Key (Farbdifferenz in der gedrehten Farbebene) und Zusammensetzen.
//!
//! **Verfahren.** Die Farbebene (Cb/Cr) wird so gedreht, dass die Stanzfarbe auf der x-Achse liegt. Der Stanzanteil eines
//! Pixels ist `k = max(0, x − |z| · tan)`: wie viel Stanzfarbe übrig bleibt, wenn man alles abzieht, was auch zu einer anderen
//! Farbe gehören kann. `k / |Stanzfarbe|` ist der Hintergrundanteil `b` (0 = Person, 1 = Wand) — stetig, darum bleiben Haare,
//! Bewegungsunschärfe und Glas halbdurchsichtig statt ausgefranst.
//!
//! **Zusammensetzen** subtraktiv: `Bild − b · Stanzfarbe + b · Hintergrund`. Der Grünanteil halbdurchsichtiger Kanten wird also
//! wirklich herausgerechnet statt überblendet; ein Schatten auf der Wand (dunkleres Grün) dunkelt von selbst den Hintergrund ab.
//!
//! Alle Kerne sind einfache Schleifen über Zeilenpuffer, die der Compiler für AVX2 übersetzt (zur Laufzeit gewählt).

/// Stanzfarbe in 10-Bit-Werten (Y 64…940, Cb/Cr um 512).
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct KeyColor {
    pub y: f32,
    pub cb: f32,
    pub cr: f32,
}

impl Default for KeyColor {
    /// Übliches Studiogrün.
    fn default() -> Self {
        KeyColor { y: 460.0, cb: 340.0, cr: 330.0 }
    }
}

#[derive(Clone, Copy, Debug)]
pub struct KeyParams {
    pub color: KeyColor,
    /// 0…1: wie weit die Wand von der Stanzfarbe abweichen darf (dunkler, blasser) und noch voll durchsichtig ist.
    pub tolerance: f32,
    /// 0…1: Breite des Übergangs zwischen Person und Hintergrund (0 = hart, 1 = linear bis zur Person).
    pub softness: f32,
    /// 0…1: Unterdrückung der Farbstreuung auf der Person.
    pub spill: f32,
    /// 0…1: Übernahme von Schatten der Wand in den Hintergrund (zusätzlich zum subtraktiven Anteil).
    pub shadow: f32,
    /// Öffnungswinkel der Farbtöne, die als Stanzfarbe zählen (Grad, 30…170).
    pub range_deg: f32,
    /// Öffnungswinkel für das Entfernen des Farbstichs (Grad, 30…175). Weiter als `range_deg`: Grün auf braunem Haar ist Oliv.
    pub spill_deg: f32,
}

impl Default for KeyParams {
    fn default() -> Self {
        KeyParams { color: KeyColor::default(), tolerance: 0.35, softness: 0.8, spill: 1.0, shadow: 0.5, range_deg: 120.0, spill_deg: 165.0 }
    }
}

/// Vorberechnete Werte eines Bildes.
#[derive(Clone, Copy, Debug)]
pub struct KeyConst {
    pub ub: f32,
    pub ur: f32,
    /// Farbsättigung der Stanzfarbe (Länge in der Farbebene).
    pub len: f32,
    pub tan_inv: f32,
    pub spill_tan_inv: f32,
    pub lo: f32,
    pub gain: f32,
    /// Helligkeit der Stanzfarbe über Schwarz.
    pub ky: f32,
    pub spill: f32,
    pub shadow: f32,
}

impl KeyConst {
    pub fn new(p: &KeyParams) -> KeyConst {
        let (cb, cr) = (p.color.cb - 512.0, p.color.cr - 512.0);
        // Grau als Stanzfarbe ergibt keine Richtung: Länge nach unten begrenzt, dann bleibt alles Vordergrund.
        let len = (cb * cb + cr * cr).sqrt();
        let (ub, ur) = if len < 1.0 { (1.0, 0.0) } else { (cb / len, cr / len) };
        let hi = 1.0 - p.tolerance.clamp(0.0, 1.0) * 0.9;
        let lo = hi * (1.0 - p.softness.clamp(0.02, 1.0));
        KeyConst {
            ub,
            ur,
            len: len.max(16.0),
            tan_inv: 1.0 / (p.range_deg.clamp(30.0, 170.0).to_radians() * 0.5).tan(),
            spill_tan_inv: 1.0 / (p.spill_deg.clamp(30.0, 175.0).to_radians() * 0.5).tan(),
            lo,
            gain: 1.0 / (hi - lo),
            ky: (p.color.y - 64.0).max(1.0),
            spill: p.spill.clamp(0.0, 1.0),
            shadow: p.shadow.clamp(0.0, 1.0),
        }
    }

    /// Stanzanteil eines Farbwerts (Test und Farbwahl); der Kern unten rechnet dasselbe.
    pub fn amount(&self, cb: f32, cr: f32) -> f32 {
        let (cb, cr) = (cb - 512.0, cr - 512.0);
        let x = cb * self.ub + cr * self.ur;
        let z = (cr * self.ub - cb * self.ur).abs();
        (x - z * self.tan_inv).max(0.0)
    }
}

/// Führt `$body` einmal für AVX2+FMA übersetzt und einmal für die Grundausstattung aus.
macro_rules! multiversion {
    ($(#[$m:meta])* pub fn $name:ident($($arg:ident: $ty:ty),* $(,)?) $body:block) => {
        $(#[$m])*
        #[allow(clippy::too_many_arguments)]
        pub fn $name($($arg: $ty),*) {
            #[inline(always)]
            #[allow(clippy::too_many_arguments)]
            fn body($($arg: $ty),*) $body
            #[cfg(target_arch = "x86_64")]
            {
                #[target_feature(enable = "avx2,fma")]
                #[allow(clippy::too_many_arguments)]
                fn fast($($arg: $ty),*) { body($($arg),*) }
                if std::arch::is_x86_feature_detected!("avx2") && std::arch::is_x86_feature_detected!("fma") {
                    // SAFETY: AVX2 und FMA sind vorhanden.
                    return unsafe { fast($($arg),*) };
                }
            }
            body($($arg),*)
        }
    };
}
pub(crate) use multiversion;

/// Rundet einen Wert, der sicher in `0..=max` liegt (Aufrufer begrenzt vorher), ohne die langsame Sättigung von `as`.
#[inline(always)]
pub(crate) fn round_u(v: f32) -> i32 {
    // SAFETY: alle Aufrufer begrenzen v vorher auf 0…1023 (NaN kann nicht entstehen: endliche Eingaben, Nenner > 0).
    unsafe { (v + 0.5).to_int_unchecked::<i32>() }
}

multiversion! {
    /// Durchgang 1: Hintergrundanteil (0 = Person, 255 = Hintergrund) für eine Farbzeile. `inv` = 1 / örtliche Sättigung der Wand.
    pub fn matte_row(u: &[u16], v: &[u16], inv: &[f32], k: &KeyConst, out: &mut [u8]) {
        let n = out.len();
        let (u, v, inv) = (&u[..n], &v[..n], &inv[..n]);
        for i in 0..n {
            let (cb, cr) = (u[i] as f32 - 512.0, v[i] as f32 - 512.0);
            let x = cb * k.ub + cr * k.ur;
            let z = (cr * k.ub - cb * k.ur).abs();
            let b = ((x - z * k.tan_inv).max(0.0) * inv[i] - k.lo) * k.gain;
            out[i] = round_u(b.clamp(0.0, 1.0) * 255.0) as u8;
        }
    }
}

/// Zwischenwerte einer Zeile, wiederverwendet.
pub struct Scratch {
    /// Hintergrundanteil je Farbprobe (ein Wert mehr für die Mittelung am Rand).
    pub b: Vec<f32>,
    ykb: Vec<f32>,
    gain: Vec<f32>,
    b2: Vec<f32>,
    ykb2: Vec<f32>,
    gain2: Vec<f32>,
}

impl Scratch {
    pub fn new(width: usize) -> Scratch {
        let (n, w) = (width / 2 + 1, width);
        Scratch { b: vec![0.0; n], ykb: vec![0.0; n], gain: vec![0.0; n], b2: vec![0.0; w], ykb2: vec![0.0; w], gain2: vec![0.0; w] }
    }
}

multiversion! {
    /// Mischt zwei Matte-Zeilen (`t` = Anteil der zweiten) nach `out`; der letzte Wert wird für die Mittelung verdoppelt.
    pub fn matte_lerp(m0: &[u8], m1: &[u8], t: f32, out: &mut [f32]) {
        let n = out.len() - 1;
        let (m0, m1) = (&m0[..n], &m1[..n]);
        let (a, b) = ((1.0 - t) / 255.0, t / 255.0);
        for i in 0..n {
            out[i] = m0[i] as f32 * a + m1[i] as f32 * b;
        }
        out[n] = out[n - 1];
    }
}

multiversion! {
    /// Verdoppelt Farbproben auf Helligkeitsauflösung: gerade Pixel liegen auf der Probe, ungerade genau dazwischen.
    pub fn widen(src: &[f32], out: &mut [f32]) {
        let n = out.len() / 2;
        let (a, b) = (&src[..n], &src[1..n + 1]);
        for ((o, &a), &b) in out.chunks_exact_mut(2).zip(a).zip(b) {
            o[0] = a;
            o[1] = (a + b) * 0.5;
        }
    }
}

/// Ab diesem Hintergrundanteil verschwinden Reste (Rauschen, Falten der Wand) linear: `(1 − b) · RESIDUE`.
const RESIDUE: f32 = 6.0;
/// Helligkeitsabweichung der Wand, die noch nicht als Schatten zählt.
const SHADOW_DEADBAND: f32 = 0.08;

multiversion! {
    /// Farbzeile im Stanzbetrieb. `yk`/`len` = örtliche Helligkeit/Sättigung der Wand; schreibt auch die Zwischenwerte für [`luma`].
    pub fn chroma(y: &[u16], u: &mut [u16], v: &mut [u16], bu: &[u16], bv: &[u16], yk: &[f32], len: &[f32], k: &KeyConst, s: &mut Scratch) {
        let n = s.b.len() - 1;
        let y = &y[..2 * n];
        let (u, v, bu, bv, yk, len) = (&mut u[..n], &mut v[..n], &bu[..n], &bv[..n], &yk[..n], &len[..n]);
        let (b, ykb, gain) = (&s.b[..n], &mut s.ykb[..n], &mut s.gain[..n]);
        for i in 0..n {
            let (cb, cr) = (u[i] as f32 - 512.0, v[i] as f32 - 512.0);
            let x = cb * k.ub + cr * k.ur;
            let z = (cr * k.ub - cb * k.ur).abs();
            let amount = (x - z * k.tan_inv).max(0.0);
            let b = b[i];
            // Nie mehr abziehen, als an Stanzfarbe da ist: sonst kippt die Kante in die Gegenfarbe.
            let sub = (b * len[i]).min(amount).max(k.spill * (x - z * k.spill_tan_inv).max(0.0));
            let g = ((1.0 - b) * RESIDUE).min(1.0);
            let wall = (y[2 * i] as f32 + y[2 * i + 1] as f32) * 0.5 - 64.0;
            let dark = (1.0 - SHADOW_DEADBAND - wall / yk[i]).clamp(0.0, 1.0);
            let bg = b * (1.0 - k.shadow * dark);
            u[i] = round_u((512.0 + (cb - sub * k.ub) * g + bg * (bu[i] as f32 - 512.0)).clamp(4.0, 1019.0)) as u16;
            v[i] = round_u((512.0 + (cr - sub * k.ur) * g + bg * (bv[i] as f32 - 512.0)).clamp(4.0, 1019.0)) as u16;
            ykb[i] = b * yk[i];
            gain[i] = bg;
        }
        s.ykb[n] = s.ykb[n - 1];
        s.gain[n] = s.gain[n - 1];
    }
}

/// Helligkeitszeile im Stanzbetrieb, nach [`chroma`].
pub fn luma(y: &mut [u16], by: &[u16], s: &mut Scratch) {
    widen(&s.b, &mut s.b2);
    widen(&s.ykb, &mut s.ykb2);
    widen(&s.gain, &mut s.gain2);
    luma_row(y, by, &s.b2, &s.ykb2, &s.gain2);
}

multiversion! {
    pub fn luma_row(y: &mut [u16], by: &[u16], b: &[f32], ykb: &[f32], gain: &[f32]) {
        let w = b.len();
        let (y, by, ykb, gain) = (&mut y[..w], &by[..w], &ykb[..w], &gain[..w]);
        for i in 0..w {
            let g = ((1.0 - b[i]) * RESIDUE).min(1.0);
            let f = (y[i] as f32 - 64.0 - ykb[i]).max(0.0) * g;
            y[i] = round_u((64.0 + f + gain[i] * (by[i] as f32 - 64.0)).clamp(4.0, 1019.0)) as u16;
        }
    }
}

/// Einfache Überblendung (Betrieb ohne Wand: es gibt keine Stanzfarbe, die herauszurechnen wäre).
pub fn blend(y: &mut [u16], u: &mut [u16], v: &mut [u16], by: &[u16], bu: &[u16], bv: &[u16], s: &mut Scratch) {
    widen(&s.b, &mut s.b2);
    mix_row(y, by, &s.b2);
    let n = s.b.len() - 1;
    mix_row(u, bu, &s.b[..n]);
    mix_row(v, bv, &s.b[..n]);
}

multiversion! {
    pub fn mix_row(a: &mut [u16], bg: &[u16], b: &[f32]) {
        let n = b.len();
        let (a, bg) = (&mut a[..n], &bg[..n]);
        for i in 0..n {
            let f = a[i] as f32;
            a[i] = round_u((f + (bg[i] as f32 - f) * b[i]).clamp(4.0, 1019.0)) as u16;
        }
    }
}

/// Die Matte eines Bildes: Hintergrundanteil je Farbprobe (`width/2`), `h` = Bildhöhe oder halbe Bildhöhe.
#[derive(Clone, Default)]
pub struct Matte {
    pub w: usize,
    pub h: usize,
    pub data: Vec<u8>,
    tmp: Vec<u8>,
}

impl Matte {
    pub fn resize(&mut self, w: usize, h: usize) {
        if (self.w, self.h) != (w, h) {
            *self = Matte { w, h, data: vec![0; w * h], tmp: vec![0; w * h] };
        }
    }
    pub fn row(&self, y: usize) -> &[u8] {
        let y = y.min(self.h - 1);
        &self.data[y * self.w..(y + 1) * self.w]
    }
    /// Glättet mit [1 2 1] in beiden Richtungen (gegen Rauschen und Treppen).
    pub fn smooth(&mut self) {
        let (w, h) = (self.w, self.h);
        if w < 3 || h < 3 {
            return;
        }
        for (o, i) in self.tmp.chunks_exact_mut(w).zip(self.data.chunks_exact(w)) {
            o[0] = i[0];
            o[w - 1] = i[w - 1];
            avg3(&i[..w - 2], &i[1..w - 1], &i[2..], &mut o[1..w - 1]);
        }
        for y in 0..h {
            let r = |y: usize| &self.tmp[y * w..(y + 1) * w];
            avg3(r(y.saturating_sub(1)), r(y), r((y + 1).min(h - 1)), &mut self.data[y * w..(y + 1) * w]);
        }
    }
    /// Alles außerhalb des Nutzfelds wird Hintergrund (Bruchteile 0…1 je Kante).
    pub fn crop(&mut self, left: f32, right: f32, top: f32, bottom: f32) {
        let px = |f: f32, n: usize| (f.clamp(0.0, 1.0) * n as f32).round() as usize;
        let (l, r) = (px(left, self.w).min(self.w), self.w - px(right, self.w).min(self.w));
        let (t, b) = (px(top, self.h), self.h - px(bottom, self.h).min(self.h));
        if l == 0 && r == self.w && t == 0 && b == self.h {
            return;
        }
        for (y, row) in self.data.chunks_exact_mut(self.w).enumerate() {
            if y < t || y >= b || l >= r {
                row.fill(255);
            } else {
                row[..l].fill(255);
                row[r..].fill(255);
            }
        }
    }
    /// Schwerpunkt und Fläche der Person: (x 0…1, y 0…1, Anteil der Bildfläche). Aus jeder 8. Zeile und 8. Spalte.
    pub fn centroid(&self) -> Option<(f32, f32, f32)> {
        let (mut sx, mut sy, mut n, mut total) = (0u64, 0u64, 0u64, 0u64);
        for y in (4..self.h).step_by(8) {
            for (x, m) in self.row(y).iter().enumerate().skip(4).step_by(8) {
                total += 1;
                if *m < 128 {
                    sx += x as u64;
                    sy += y as u64;
                    n += 1;
                }
            }
        }
        let area = n as f32 / total.max(1) as f32;
        (area > 0.005).then(|| (sx as f32 / n as f32 / self.w as f32, sy as f32 / n as f32 / self.h as f32, area))
    }
}

multiversion! {
    pub fn avg3(a: &[u8], b: &[u8], c: &[u8], o: &mut [u8]) {
        let n = o.len();
        let (a, b, c) = (&a[..n], &b[..n], &c[..n]);
        for i in 0..n {
            o[i] = ((a[i] as u16 + 2 * b[i] as u16 + c[i] as u16 + 2) >> 2) as u8;
        }
    }
}

/// Aufnahme der leeren Wand: örtliche Helligkeit und Sättigung der Stanzfarbe in einem groben Raster. Gleicht ungleiches Licht aus.
#[derive(Clone, Debug, PartialEq)]
pub struct Plate {
    pub color: KeyColor,
    /// Je Rasterfeld (Helligkeit über Schwarz, Sättigung entlang der Stanzfarbe).
    pub cells: Vec<(f32, f32)>,
}
pub const PLATE_W: usize = 32;
pub const PLATE_H: usize = 18;

impl Plate {
    /// `cells`: Mittelwerte (Y, Cb, Cr) je Rasterfeld. Felder, die nicht zur Stanzfarbe gehören (Stativ, Türrahmen, Person), bekommen
    /// den Wert der Gesamtfarbe. Fehler, wenn weniger als ein Viertel des Bildes Wand ist.
    pub fn from_cells(cells: &[KeyColor], range_deg: f32) -> Result<Plate, String> {
        assert_eq!(cells.len(), PLATE_W * PLATE_H);
        // Bezug: Median der stärker gesättigten Hälfte.
        let sat = |c: &KeyColor| (c.cb - 512.0).hypot(c.cr - 512.0);
        let mut order: Vec<&KeyColor> = cells.iter().collect();
        order.sort_by(|a, b| sat(b).total_cmp(&sat(a)));
        let reference = *order[order.len() / 4];
        if sat(&reference) < 40.0 {
            return Err("Keine farbige Wand im Bild gefunden".to_string());
        }
        let k = KeyConst::new(&KeyParams { color: reference, range_deg, ..Default::default() });
        let amounts: Vec<f32> = cells.iter().map(|c| k.amount(c.cb, c.cr)).collect();
        let good: Vec<usize> = (0..cells.len()).filter(|&i| amounts[i] > 0.35 * k.len).collect();
        if good.len() * 4 < cells.len() {
            return Err("Die Wand füllt weniger als ein Viertel des Bildes".to_string());
        }
        let mean = |f: &dyn Fn(usize) -> f32| good.iter().map(|&i| f(i)).sum::<f32>() / good.len() as f32;
        let color = KeyColor { y: mean(&|i| cells[i].y), cb: mean(&|i| cells[i].cb), cr: mean(&|i| cells[i].cr) };
        let k = KeyConst::new(&KeyParams { color, range_deg, ..Default::default() });
        let cells = cells
            .iter()
            .enumerate()
            .map(|(i, c)| if good.contains(&i) { ((c.y - 64.0).max(8.0), k.amount(c.cb, c.cr).max(16.0)) } else { (k.ky, k.len) })
            .collect();
        Ok(Plate { color, cells })
    }

    /// Örtliche Werte für Bildzeile `y` (Bruchteil 0…1) auf `yk`/`len`/`inv` verteilt.
    pub fn fill_row(&self, y: f32, yk: &mut [f32], len: &mut [f32], inv: &mut [f32]) {
        let at = |v: f32, n: usize| {
            let p = (v * n as f32 - 0.5).clamp(0.0, n as f32 - 1.0);
            (p as usize, (p as usize + 1).min(n - 1), p.fract())
        };
        let (r0, r1, t) = at(y, PLATE_H);
        let mut line = [(0f32, 0f32); PLATE_W];
        for (c, o) in line.iter_mut().enumerate() {
            let (a, b) = (self.cells[r0 * PLATE_W + c], self.cells[r1 * PLATE_W + c]);
            *o = (a.0 + (b.0 - a.0) * t, a.1 + (b.1 - a.1) * t);
        }
        let n = yk.len();
        for x in 0..n {
            let (c0, c1, t) = at((x as f32 + 0.5) / n as f32, PLATE_W);
            yk[x] = line[c0].0 + (line[c1].0 - line[c0].0) * t;
            len[x] = line[c0].1 + (line[c1].1 - line[c0].1) * t;
            inv[x] = 1.0 / len[x];
        }
    }

    /// Für `/state`: 2 × 576 ganze Zahlen.
    pub fn to_json(&self) -> serde_json::Value {
        let v: Vec<i64> = self.cells.iter().flat_map(|c| [c.0.round() as i64, c.1.round() as i64]).collect();
        serde_json::json!({"y": self.color.y, "cb": self.color.cb, "cr": self.color.cr, "cells": v})
    }
    pub fn from_json(v: &serde_json::Value) -> Option<Plate> {
        let f = |k: &str| v.get(k)?.as_f64().map(|x| x as f32);
        let raw: Vec<f32> = v.get("cells")?.as_array()?.iter().filter_map(|x| x.as_f64()).map(|x| x as f32).collect();
        if raw.len() != 2 * PLATE_W * PLATE_H || raw.iter().any(|x| !(1.0..=1023.0).contains(x)) {
            return None;
        }
        Some(Plate { color: KeyColor { y: f("y")?, cb: f("cb")?, cr: f("cr")? }, cells: raw.chunks_exact(2).map(|c| (c[0], c[1])).collect() })
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    const N: usize = 16;

    /// Ein Pixelfeld aus einer Farbe durch beide Durchgänge; Ergebnis (Matte 0…255, Y, Cb, Cr).
    fn run(p: &KeyParams, px: (u16, u16, u16), bg: (u16, u16, u16)) -> (u8, u16, u16, u16) {
        let k = KeyConst::new(p);
        let (mut y, mut u, mut v) = (vec![px.0; 2 * N], vec![px.1; N], vec![px.2; N]);
        let (yk, len, inv) = (vec![k.ky; N], vec![k.len; N], vec![1.0 / k.len; N]);
        let mut m = vec![0u8; N];
        matte_row(&u, &v, &inv, &k, &mut m);
        let mut s = Scratch::new(2 * N);
        matte_lerp(&m, &m, 0.0, &mut s.b);
        chroma(&y.clone(), &mut u, &mut v, &[bg.1; N], &[bg.2; N], &yk, &len, &k, &mut s);
        luma(&mut y, &[bg.0; 2 * N], &mut s);
        assert!(y.iter().all(|x| *x == y[0]) && u.iter().all(|x| *x == u[0]), "gleichmäßiges Feld");
        (m[0], y[0], u[0], v[0])
    }
    const BG: (u16, u16, u16) = (300, 600, 450);
    fn key() -> (u16, u16, u16) {
        let c = KeyColor::default();
        (c.y as u16, c.cb as u16, c.cr as u16)
    }
    fn near(a: u16, b: u16, d: i32) -> bool {
        (a as i32 - b as i32).abs() <= d
    }

    #[test]
    fn wand_wird_hintergrund_person_bleibt_unveraendert() {
        let p = KeyParams::default();
        let (m, y, u, v) = run(&p, key(), BG);
        assert_eq!(m, 255);
        assert!(near(y, BG.0, 1) && near(u, BG.1, 1) && near(v, BG.2, 1), "{y} {u} {v}");
        // Hautton, Weiß, Schwarz, Rot, Blau: keine Stanzfarbe → bitgleich.
        for px in [(600, 450, 590), (940, 512, 512), (64, 512, 512), (250, 440, 900), (150, 900, 470)] {
            let (m, y, u, v) = run(&p, px, BG);
            assert_eq!((m, y, u, v), (0, px.0, px.1, px.2));
        }
    }

    #[test]
    fn halbdurchsichtige_kante_rechnet_die_stanzfarbe_heraus() {
        // Voller linearer Bereich: Matte = wahrer Anteil.
        let p = KeyParams { tolerance: 0.0, softness: 1.0, shadow: 0.0, spill: 0.0, ..Default::default() };
        let (k, skin) = (key(), (600u16, 480u16, 540u16));
        for a in [0.25f32, 0.5, 0.75] {
            let mix = |f: u16, b: u16| (f as f32 * a + b as f32 * (1.0 - a)).round() as u16;
            let edge = (mix(skin.0, k.0), mix(skin.1, k.1), mix(skin.2, k.2));
            let (_, y, u, v) = run(&p, edge, BG);
            // Farbdifferenz unterschätzt die Deckkraft bei Hauttönen leicht: 45 Stufen (≈ 4 %) Spielraum.
            let want = (mix(skin.0, BG.0), mix(skin.1, BG.1), mix(skin.2, BG.2));
            assert!(near(y, want.0, 45) && near(u, want.1, 45) && near(v, want.2, 45), "{a}: {:?} statt {want:?}", (y, u, v));
        }
    }

    #[test]
    fn spill_wird_entfernt_ohne_die_helligkeit_zu_aendern() {
        let px = (600u16, 470u16, 480u16); // Grauer Stoff mit Grünstich
        let on = run(&KeyParams { tolerance: 0.0, softness: 0.5, ..Default::default() }, px, BG);
        let off = run(&KeyParams { tolerance: 0.0, softness: 0.5, spill: 0.0, ..Default::default() }, px, BG);
        assert_eq!((on.0, on.1), (0, 600));
        assert_eq!((off.2, off.3), (470, 480));
        let sat = |u: u16, v: u16| (u as f32 - 512.0).hypot(v as f32 - 512.0);
        assert!(sat(on.2, on.3) < 0.35 * sat(off.2, off.3), "{on:?}");
    }

    #[test]
    fn oliver_haarsaum_wird_braun_hautton_bleibt() {
        let hair = (300u16, 452u16, 512u16);
        let (m, _, u, v) = run(&KeyParams::default(), hair, BG);
        assert!(m < 20 && v > 520 && u > 452, "{m} {u} {v}");
    }

    #[test]
    fn schatten_dunkelt_den_hintergrund_ab_und_ist_abschaltbar() {
        let k = key();
        let dark = |x: u16| 512 - ((512 - x) as f32 * 0.75) as u16;
        let shadow = (64 + ((k.0 - 64) as f32 * 0.7) as u16, dark(k.1), dark(k.2));
        let on = run(&KeyParams { shadow: 1.0, ..Default::default() }, shadow, BG);
        let off = run(&KeyParams { shadow: 0.0, ..Default::default() }, shadow, BG);
        assert_eq!(on.0, 255);
        assert!(near(off.1, BG.0, 1), "{off:?}");
        assert!(on.1 < BG.0 - 30, "{on:?}");
    }

    #[test]
    fn toleranz_und_weichheit_verschieben_die_schwellen() {
        let k = key();
        let pale = (k.0, 512 - ((512 - k.1) as f32 * 0.6) as u16, 512 - ((512 - k.2) as f32 * 0.6) as u16);
        let m = |tolerance, softness| run(&KeyParams { tolerance, softness, ..Default::default() }, pale, BG).0;
        assert_eq!(m(0.6, 0.5), 255);
        assert!((100..200).contains(&m(0.0, 1.0)), "{}", m(0.0, 1.0));
        assert_eq!(m(0.0, 0.1), 0);
    }

    #[test]
    fn blauwand_geht_genauso() {
        let p = KeyParams { color: KeyColor { y: 200.0, cb: 760.0, cr: 470.0 }, ..Default::default() };
        assert_eq!(run(&p, (200, 760, 470), BG).0, 255);
        assert_eq!(run(&p, key(), BG).0, 0);
        assert_eq!(run(&p, (600, 450, 590), BG).0, 0);
    }

    #[test]
    fn wandaufnahme_gleicht_ungleiches_licht_aus() {
        let c = KeyColor::default();
        // Rechts nur 45 % des Lichts, ein Zehntel des Bildes ist keine Wand.
        let light = |x: usize| 1.0 - 0.55 * x as f32 / (PLATE_W - 1) as f32;
        let cells: Vec<KeyColor> = (0..PLATE_W * PLATE_H)
            .map(|i| {
                let (x, y) = (i % PLATE_W, i / PLATE_W);
                if y >= PLATE_H - 2 {
                    return KeyColor { y: 200.0, cb: 512.0, cr: 520.0 };
                }
                let l = light(x);
                KeyColor { y: 64.0 + (c.y - 64.0) * l, cb: 512.0 + (c.cb - 512.0) * l, cr: 512.0 + (c.cr - 512.0) * l }
            })
            .collect();
        let plate = Plate::from_cells(&cells, 120.0).unwrap();
        let n = 960;
        let (mut yk, mut len, mut inv) = (vec![0.0; n], vec![0.0; n], vec![0.0; n]);
        plate.fill_row(0.4, &mut yk, &mut len, &mut inv);
        let k = KeyConst::new(&KeyParams { color: plate.color, tolerance: 0.1, ..Default::default() });
        for x in [10, 300, 700, 950] {
            let l = light(0) - 0.55 * ((x as f32 + 0.5) / n as f32 * PLATE_W as f32 - 0.5) / (PLATE_W - 1) as f32;
            let (u, v) = ((512.0 + (c.cb - 512.0) * l).round() as u16, (512.0 + (c.cr - 512.0) * l).round() as u16);
            let mut m = [0u8];
            matte_row(&[u], &[v], &inv[x..], &k, &mut m);
            assert_eq!(m[0], 255, "Spalte {x}");
        }
        assert_eq!(Plate::from_json(&plate.to_json()).unwrap().cells.len(), plate.cells.len());
        let grey = vec![KeyColor { y: 400.0, cb: 512.0, cr: 512.0 }; PLATE_W * PLATE_H];
        assert!(Plate::from_cells(&grey, 120.0).is_err());
    }

    #[test]
    fn nutzfeld_und_schwerpunkt() {
        let mut m = Matte::default();
        m.resize(160, 90);
        m.data.fill(0);
        m.crop(0.5, 0.0, 0.0, 0.0);
        let (x, y, a) = m.centroid().unwrap();
        assert!((x - 0.75).abs() < 0.05 && (y - 0.5).abs() < 0.05 && (a - 0.5).abs() < 0.05, "{x} {y} {a}");
        m.crop(1.0, 1.0, 0.0, 0.0);
        assert!(m.centroid().is_none());
    }
}
