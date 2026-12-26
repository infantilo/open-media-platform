//! Virtuelles Studio aus Bildebenen: Hintergrund (hinten), Kulisse (dazwischen), Vordergrund (vor der Person).
//!
//! Jede Ebene hat eine **Tiefe** `t`: 0 = auf Höhe der Person, 1 = sehr weit hinten, negativ = vor der Person. Bewegt sich die
//! (virtuelle) Kamera seitlich, verschiebt sich eine Ebene gegenüber der Person um `Weg · t` — das ist genau die Parallaxe
//! `f · dx · (1/z_Person − 1/z_Ebene)`. Unterhalb der **Bodenlinie** nimmt `t` je Zeile bis 0 (Füße) ab: auf einem ebenen Boden ist
//! 1/z linear in der Bildzeile, darum stimmt die Perspektive dort ohne 3D-Rechnung.
//!
//! Gerechnet wird nur, wenn sich die Lage ändert; steht die Kamera, kommt der Hintergrund fertig aus dem Speicher.

use std::sync::Arc;

use crate::rows::{PAD, Row};
use crate::screen::{Picture, Screen};

/// Eine Bildebene in 10-Bit-Ebenen. Mit Deckkraft sind die Farbwerte bereits damit multipliziert (um Schwarz bzw. Grau).
pub struct Layer {
    pub w: usize,
    pub h: usize,
    pub y: Vec<u16>,
    pub u: Vec<u16>,
    pub v: Vec<u16>,
    /// 0…256 je Pixel; `None` = deckend.
    pub a: Option<Vec<u16>>,
    /// Je Zeile der Bereich mit Deckkraft > 0 (nur mit `a`).
    span: Vec<(usize, usize)>,
}

/// Farbe mit Deckkraft, Werte 0…1 (Gamma-behaftet wie im Bild).
pub type Rgba = [f32; 4];

impl Layer {
    /// Aus einer Funktion über Pixelkoordinaten.
    pub fn from_fn(w: usize, h: usize, alpha: bool, f: impl Fn(usize, usize) -> Rgba) -> Layer {
        let (w, h) = (w.max(16).next_multiple_of(2), h.max(16));
        let mut l = Layer { w, h, y: vec![0; w * h], u: vec![0; w / 2 * h], v: vec![0; w / 2 * h], a: alpha.then(|| vec![0; w * h]), span: vec![] };
        for y in 0..h {
            let (mut first, mut last) = (w, 0);
            let mut left = (0.0, 0.0);
            for x in 0..w {
                let [r, g, b, a] = f(x, y).map(|v| v.clamp(0.0, 1.0));
                let a = if alpha { a } else { 1.0 };
                let luma = 0.2126 * r + 0.7152 * g + 0.0722 * b;
                l.y[y * w + x] = (64.0 + 876.0 * luma * a + 0.5) as u16;
                let c = ((b - luma) / 1.8556 * 896.0 * a, (r - luma) / 1.5748 * 896.0 * a);
                if x & 1 == 1 {
                    l.u[(y * w + x) / 2] = (512.5 + (left.0 + c.0) * 0.5) as u16;
                    l.v[(y * w + x) / 2] = (512.5 + (left.1 + c.1) * 0.5) as u16;
                }
                left = c;
                if let Some(p) = &mut l.a {
                    p[y * w + x] = (a * 256.0 + 0.5) as u16;
                    if a > 0.0 {
                        first = first.min(x);
                        last = x + 1;
                    }
                }
            }
            l.span.push(if alpha { (first, last) } else { (0, w) });
        }
        l
    }
}

/// Lage der Kamera für ein Bild, in Ausgangspixeln: eine Ebene der Tiefe `t` wird um `rot + shift · t` verschoben.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Pose {
    pub rot: (f32, f32),
    pub shift: (f32, f32),
    pub zoom: f32,
}

impl Default for Pose {
    fn default() -> Self {
        Pose { rot: (0.0, 0.0), shift: (0.0, 0.0), zoom: 1.0 }
    }
}

/// Eine Ebene an ihrem Platz.
#[derive(Clone)]
pub struct Placed {
    pub layer: Arc<Layer>,
    pub depth: f32,
    /// Bodenlinie als Bruchteil der Ebenenhöhe; 1 = kein Boden.
    pub floor: f32,
}

pub struct Compositor {
    w: usize,
    h: usize,
    /// Zusammengesetzter Hintergrund (nur gültig für `cached`).
    back: Vec<Row>,
    cached: Option<(Pose, u64)>,
}

/// Arbeitsspeicher eines Threads zum Zeichnen; der [`Compositor`] selbst wird dabei nur gelesen.
pub struct Pen {
    line: Row,
    alpha: Vec<u16>,
    tmp: Vec<u16>,
    /// Eine Zeile mit eingesetzten Monitorbildern.
    screened: Row,
}

impl Pen {
    pub fn new(w: usize) -> Pen {
        Pen { line: Row::new(w), alpha: vec![0; w + PAD], tmp: Vec::new(), screened: Row::new(w) }
    }
}

impl Compositor {
    pub fn new(w: usize, h: usize) -> Compositor {
        Compositor { w, h, back: vec![Row::new(w); h], cached: None }
    }

    /// Stellt den Hintergrund für `pose` bereit; `version` ändert sich, wenn Ebenen getauscht wurden. Rückgabe: ob gerechnet wurde.
    /// Je Eintrag in `pens` rechnet ein Thread einen Streifen.
    pub fn prepare(&mut self, back: &[&Placed], pose: &Pose, version: u64, pens: &mut [&mut Pen]) -> bool {
        if self.cached == Some((*pose, version)) {
            return false;
        }
        let mut rows = std::mem::take(&mut self.back);
        let band = crate::bands::height(self.h, pens.len());
        let this = &*self;
        crate::bands::run(rows.chunks_mut(band).zip(pens.iter_mut()), |i, (rows, pen)| {
            for (n, row) in rows.iter_mut().enumerate() {
                // Fehlt eine deckende Ebene, liegt Schwarz darunter (sonst bliebe das vorige Bild stehen).
                if back.first().is_none_or(|p| p.layer.a.is_some()) {
                    row.y.fill(64);
                    row.u.fill(512);
                    row.v.fill(512);
                }
                for p in back {
                    this.draw(pen, p, pose, i * band + n, row);
                }
            }
        });
        self.back = rows;
        self.cached = Some((*pose, version));
        true
    }

    pub fn back(&self, y: usize) -> &Row {
        &self.back[y]
    }

    /// Ein eigener Hintergrund (weichgezeichnetes Livebild) schreibt hier hinein; der Speicher gilt danach als veraltet.
    pub fn back_mut(&mut self) -> &mut [Row] {
        self.cached = None;
        &mut self.back
    }

    /// Wohin die Bildzeile `y` in der Ebene fällt: (Start, Schrittweite, Zeile).
    fn map(&self, p: &Placed, pose: &Pose, y: usize) -> (f32, f32, f32) {
        let (l, w) = (&*p.layer, self.w);
        let zoom = pose.zoom.max(0.05);
        // Senkrecht: Tiefe der Ebene selbst, Bild so begrenzt, dass der Rand der Ebene nicht sichtbar wird.
        let limit = |off: f32, layer: usize, out: usize| {
            let m = ((layer as f32 * zoom - out as f32) * 0.5).max(0.0);
            if l.a.is_none() { off.clamp(-m, m) } else { off }
        };
        let oy = limit(pose.rot.1 + pose.shift.1 * p.depth, l.h, self.h);
        let ly = (y as f32 + 0.5 - self.h as f32 * 0.5 - oy) / zoom + l.h as f32 * 0.5 - 0.5;
        let floor = p.floor * l.h as f32;
        let depth = if ly > floor { p.depth * (1.0 - (ly - floor) / (l.h as f32 - floor).max(1.0)).max(0.0) } else { p.depth };
        let ox = limit(pose.rot.0 + pose.shift.0 * depth, l.w, w);
        ((0.5 - w as f32 * 0.5 - ox) / zoom + l.w as f32 * 0.5 - 0.5, 1.0 / zoom, ly)
    }

    /// Die Hintergrundzeile `y` mit eingesetzten Monitorbildern (Kulisse wieder darüber); `None`, wenn keine Fläche sie berührt.
    pub fn screen_row<'a>(&self, pen: &'a mut Pen, back: &Placed, middle: Option<&Placed>, screens: &[(&Screen, &Picture)], pose: &Pose, y: usize) -> Option<&'a Row> {
        let (start, step, ly) = self.map(back, pose, y);
        if !screens.iter().any(|(s, _)| s.covers_row(ly)) {
            return None;
        }
        let mut row = std::mem::replace(&mut pen.screened, Row { y: vec![], u: vec![], v: vec![] });
        // Ohne Kulisse ist die fertige Hintergrundzeile genau das Gesuchte: kopieren statt neu abtasten.
        if middle.is_none() {
            let done = &self.back[y];
            row.y.copy_from_slice(&done.y);
            row.u.copy_from_slice(&done.u);
            row.v.copy_from_slice(&done.v);
        } else {
            self.draw(pen, back, pose, y, &mut row);
        }
        for (s, picture) in screens.iter().filter(|(s, _)| s.covers_row(ly)) {
            s.draw_row(picture, start, step, ly, self.w, &mut row);
        }
        if let Some(m) = middle {
            self.draw(pen, m, pose, y, &mut row);
        }
        pen.screened = row;
        Some(&pen.screened)
    }

    /// Zeichnet eine Ebene in die Bildzeile `y` (deckend oder darüber).
    pub fn draw(&self, pen: &mut Pen, p: &Placed, pose: &Pose, y: usize, out: &mut Row) {
        let (l, w) = (&*p.layer, self.w);
        let (start, step, ly) = self.map(p, pose, y);
        if l.a.is_some() && !(-1.0..=l.h as f32).contains(&ly) {
            return;
        }
        let ly = ly.clamp(0.0, l.h as f32 - 1.0);
        let (r0, r1) = (ly as usize, (ly as usize + 1).min(l.h - 1));
        let fy = (ly.fract() * 256.0) as u32;

        let mut plane = |src: &[u16], n: usize, start: f32, step: f32, o: &mut [u16]| {
            let (a, b) = (&src[r0 * n..][..n], &src[r1 * n..][..n]);
            // Nur der Ausschnitt der Zeile, der gebraucht wird.
            let from = (start.max(0.0) as usize).min(n - 2);
            let to = ((start + step * o.len() as f32).max(0.0) as usize + 2).clamp(from + 2, n);
            let (a, b, start, n) = (&a[from..to], &b[from..to], start - from as f32, to - from);
            let lines = if fy == 0 {
                a
            } else {
                pen.tmp.resize(n.max(pen.tmp.len()), 0);
                lerp_rows(a, b, fy, &mut pen.tmp[..n]);
                &pen.tmp[..n]
            };
            sample_row(lines, start, step, o);
        };
        match &l.a {
            None => {
                plane(&l.y, l.w, start, step, &mut out.y[..w]);
                plane(&l.u, l.w / 2, start * 0.5, step, &mut out.u[..w / 2]);
                plane(&l.v, l.w / 2, start * 0.5, step, &mut out.v[..w / 2]);
            }
            Some(a) => {
                // Nur der Bereich, in dem die Ebene deckt.
                let (s0, s1) = (l.span[r0].0.min(l.span[r1].0), l.span[r0].1.max(l.span[r1].1));
                if s0 >= s1 {
                    return;
                }
                let to_out = |x: f32| ((x - start) / step).clamp(0.0, w as f32);
                let x0 = to_out(s0 as f32 - 1.0) as usize & !1;
                let x1 = (to_out(s1 as f32 + 1.0).ceil() as usize).next_multiple_of(2).min(w);
                // Außerhalb der Ebene durchsichtig: Positionen dort lassen den Rand nicht verschmieren.
                let x0 = x0.max((to_out(0.0).ceil() as usize).next_multiple_of(2));
                let x1 = x1.min(to_out(l.w as f32 - 1.0) as usize & !1);
                if x0 >= x1 {
                    return;
                }
                let (s, sc) = (start + x0 as f32 * step, (start + x0 as f32 * step) * 0.5);
                let line = &mut pen.line;
                plane(a, l.w, s, step, &mut pen.alpha[x0..x1]);
                plane(&l.y, l.w, s, step, &mut line.y[x0..x1]);
                plane(&l.u, l.w / 2, sc, step, &mut line.u[x0 / 2..x1 / 2]);
                plane(&l.v, l.w / 2, sc, step, &mut line.v[x0 / 2..x1 / 2]);
                over::<1>(&mut out.y[x0..x1], &line.y[x0..x1], &pen.alpha[x0..x1], 64);
                over::<2>(&mut out.u[x0 / 2..x1 / 2], &line.u[x0 / 2..x1 / 2], &pen.alpha[x0..x1], 512);
                over::<2>(&mut out.v[x0 / 2..x1 / 2], &line.v[x0 / 2..x1 / 2], &pen.alpha[x0..x1], 512);
            }
        }
    }
}

/// Mischt zwei Zeilen; `f` = Anteil von `b` in 1/256 (0…255), Werte bis 1023.
pub fn lerp_rows(a: &[u16], b: &[u16], f: u32, o: &mut [u16]) {
    let n = o.len();
    let (a, b) = (&a[..n], &b[..n]);
    #[allow(unused_mut)]
    let mut done = 0;
    #[cfg(target_arch = "x86_64")]
    if std::arch::is_x86_feature_detected!("avx2") {
        #[target_feature(enable = "avx2")]
        unsafe fn fast(a: &[u16], b: &[u16], f: u32, o: &mut [u16]) -> usize {
            use std::arch::x86_64::*;
            let n = o.len() / 16;
            unsafe {
                // (b − a) · 32 passt für 10-Bit-Werte gerade in i16; das gerundete Produkt mit f · 128 trägt fünf Nachkommabits.
                let (f, half) = (_mm256_set1_epi16((f * 128) as i16), _mm256_set1_epi16(16));
                for i in 0..n {
                    let x = _mm256_loadu_si256(a.as_ptr().add(i * 16).cast());
                    let y = _mm256_loadu_si256(b.as_ptr().add(i * 16).cast());
                    let d = _mm256_mulhrs_epi16(_mm256_slli_epi16(_mm256_sub_epi16(y, x), 5), f);
                    let r = _mm256_add_epi16(x, _mm256_srai_epi16(_mm256_add_epi16(d, half), 5));
                    _mm256_storeu_si256(o.as_mut_ptr().add(i * 16).cast(), r);
                }
            }
            n * 16
        }
        // SAFETY: AVX2 vorhanden; alle drei Zeilen haben mindestens `o.len()` Werte.
        done = unsafe { fast(a, b, f, o) };
    }
    for i in done..n {
        o[i] = ((a[i] as u32 * (256 - f) + b[i] as u32 * f + 128) >> 8) as u16;
    }
}

/// `over` für vormultiplizierte Werte um `mid` (Schwarz bzw. Grau); `N` = Schrittweite in der Deckkraft-Zeile.
fn over<const N: usize>(d: &mut [u16], s: &[u16], a: &[u16], mid: i32) {
    #[inline(always)]
    fn body<const N: usize>(d: &mut [u16], s: &[u16], a: &[u16], mid: i32) {
        for ((d, s), a) in d.iter_mut().zip(s).zip(a.chunks_exact(N)) {
            let r = *s as i32 + (((*d as i32 - mid) * (256 - a[0] as i32) + 128) >> 8);
            *d = r.clamp(4, 1019) as u16;
        }
    }
    #[cfg(target_arch = "x86_64")]
    {
        #[target_feature(enable = "avx2")]
        fn fast<const N: usize>(d: &mut [u16], s: &[u16], a: &[u16], mid: i32) {
            body::<N>(d, s, a, mid)
        }
        if std::arch::is_x86_feature_detected!("avx2") {
            // SAFETY: AVX2 ist vorhanden.
            return unsafe { fast::<N>(d, s, a, mid) };
        }
    }
    body::<N>(d, s, a, mid)
}

/// Tastet eine Zeile an `start + i · step` bilinear ab (Rand wird wiederholt).
pub fn sample_row(src: &[u16], start: f32, step: f32, o: &mut [u16]) {
    let last = src.len() - 1;
    let end = start + step * (o.len() as f32 - 1.0);
    if (step - 1.0).abs() < 1e-6 && start >= 0.0 && end + 1.0 <= last as f32 {
        let i = start as usize;
        return lerp_rows(&src[i..i + o.len()], &src[i + 1..i + 1 + o.len()], (start.fract() * 256.0) as u32, o);
    }
    let scalar = |r: std::ops::Range<usize>, o: &mut [u16]| {
        for i in r {
            let p = (start + step * i as f32).clamp(0.0, last as f32);
            let k = p as usize;
            let f = ((p - k as f32) * 256.0) as u32;
            o[i] = ((src[k] as u32 * (256 - f) + src[(k + 1).min(last)] as u32 * f + 128) >> 8) as u16;
        }
    };
    let n = o.len();
    #[cfg(target_arch = "x86_64")]
    if step <= 2.0 && src.len() > 16 && src.len() < 1 << 14 && std::arch::is_x86_feature_detected!("avx2") {
        // Nur der Teil, um den herum acht Werte in der Zeile liegen; die Ränder rechnet die einfache Fassung.
        let from = if start >= 0.0 { 0 } else { ((-start / step).ceil() as usize).min(n) };
        let to = if end + 9.0 <= last as f32 { n } else { (((last as f32 - 9.0 - start) / step).max(0.0) as usize).clamp(from, n) };
        // SAFETY: AVX2 vorhanden, `src` hat mindestens acht Werte, `step` ≤ 2; jede Leseposition wird auf 0…len−8 begrenzt.
        let done = from + unsafe { sample_avx2(src, start + step * from as f32, step, &mut o[from..to]) };
        scalar(0..from, o);
        scalar(done..n, o);
        return;
    }
    scalar(0..n, o);
}

/// Je vier Zielpixel liegen (bei `step` ≤ 2) in acht aufeinanderfolgenden Quellwerten: ein Laden und ein Umsortieren statt der
/// `gather`-Befehle, die auf vielen Prozessoren seit den Sicherheits-Updates ein Vielfaches kosten.
#[cfg(target_arch = "x86_64")]
#[target_feature(enable = "avx2")]
unsafe fn sample_avx2(src: &[u16], start: f32, step: f32, o: &mut [u16]) -> usize {
    use std::arch::x86_64::*;
    let n = o.len() / 8;
    let last = src.len() as i32 - 8;
    unsafe {
        let ramp = _mm256_setr_ps(0.0, 1.0, 2.0, 3.0, 4.0, 5.0, 6.0, 7.0);
        let spread = _mm256_setr_epi8(
            0, 0, 0, 0, 4, 4, 4, 4, 8, 8, 8, 8, 12, 12, 12, 12, 0, 0, 0, 0, 4, 4, 4, 4, 8, 8, 8, 8, 12, 12, 12, 12,
        );
        let pair_bytes = _mm256_set1_epi32(0x0302_0100);
        let ends = _mm256_setr_epi32(0, 0, 0, 0, 4, 4, 4, 4);
        for i in 0..n {
            let x = _mm256_add_ps(_mm256_set1_ps(i as f32 * 8.0), ramp);
            let p = _mm256_add_ps(_mm256_set1_ps(start), _mm256_mul_ps(x, _mm256_set1_ps(step)));
            let k = _mm256_min_epi32(_mm256_max_epi32(_mm256_cvttps_epi32(p), _mm256_setzero_si256()), _mm256_set1_epi32(last));
            // Rundung kann den Anteil um ein Haar aus 0…255 schieben.
            let f = _mm256_cvttps_epi32(_mm256_mul_ps(_mm256_sub_ps(p, _mm256_cvtepi32_ps(k)), _mm256_set1_ps(256.0)));
            let f = _mm256_min_epi32(_mm256_max_epi32(f, _mm256_setzero_si256()), _mm256_set1_epi32(255));
            let base = _mm256_permutevar8x32_epi32(k, ends);
            let (b0, b1) = (_mm256_castsi256_si128(base), _mm256_extracti128_si256::<1>(base));
            let near = _mm_loadu_si128(src.as_ptr().add(_mm_cvtsi128_si32(b0) as usize).cast());
            let far = _mm_loadu_si128(src.as_ptr().add(_mm_cvtsi128_si32(b1) as usize).cast());
            let data = _mm256_inserti128_si256::<1>(_mm256_castsi128_si256(near), far);
            let rel = _mm256_shuffle_epi8(_mm256_slli_epi32::<1>(_mm256_sub_epi32(k, base)), spread);
            let pair = _mm256_shuffle_epi8(data, _mm256_add_epi8(rel, pair_bytes));
            // Gewichte (256−f, f) als i16-Paar
            let w = _mm256_or_si256(_mm256_sub_epi32(_mm256_set1_epi32(256), f), _mm256_slli_epi32::<16>(f));
            let r = _mm256_srli_epi32::<8>(_mm256_add_epi32(_mm256_madd_epi16(pair, w), _mm256_set1_epi32(128)));
            let r = _mm_packus_epi32(_mm256_castsi256_si128(r), _mm256_extracti128_si256::<1>(r));
            _mm_storeu_si128(o.as_mut_ptr().add(i * 8).cast(), r);
        }
    }
    n * 8
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Ebene, deren Helligkeit die Spalte verrät (4 Stufen je Pixel).
    fn ramp(w: usize, h: usize) -> Arc<Layer> {
        Arc::new(Layer::from_fn(w, h, false, |x, _| [x as f32 * 4.0 / 876.0; 4]))
    }
    fn column(l: &Placed, pose: Pose, w: usize, h: usize, y: usize) -> f32 {
        let mut c = Compositor::new(w, h);
        c.prepare(&[l], &pose, 1, &mut [&mut Pen::new(w)]);
        (c.back(y).y[w / 2] as f32 - 64.0) / 4.0
    }

    #[test]
    fn parallaxe_waechst_mit_der_tiefe_und_boden_steht_an_den_fuessen() {
        let (w, h) = (96, 60);
        let l = ramp(144, 90);
        let pose = |x: f32| Pose { shift: (x, 0.0), ..Default::default() };
        let at = |depth: f32, floor: f32, x: f32, y: usize| column(&Placed { layer: l.clone(), depth, floor }, pose(x), w, h, y);
        let still = at(1.0, 1.0, 0.0, 30);
        assert!((still - 72.0).abs() < 0.6, "{still}");
        assert!((still - at(1.0, 1.0, 12.0, 30) - 12.0).abs() < 0.3);
        assert!((still - at(0.5, 1.0, 12.0, 30) - 6.0).abs() < 0.3);
        assert!((still - at(-0.5, 1.0, 12.0, 30) + 6.0).abs() < 0.3);
        // Boden ab der Mitte: oben voll, zum unteren Bildrand hin abnehmend.
        let top = still - at(1.0, 0.5, 12.0, 10);
        let bottom = still - at(1.0, 0.5, 12.0, 59);
        assert!((top - 12.0).abs() < 0.3 && bottom > 2.0 && bottom < 6.0, "{top} {bottom}");
    }

    #[test]
    fn schwenk_verschiebt_alle_tiefen_gleich_zoom_um_die_mitte() {
        let l = ramp(144, 90);
        for depth in [0.2, 1.0] {
            let p = Placed { layer: l.clone(), depth, floor: 1.0 };
            let d = column(&p, Pose::default(), 96, 60, 5) - column(&p, Pose { rot: (10.0, 0.0), ..Default::default() }, 96, 60, 5);
            assert!((d - 10.0).abs() < 0.3, "{d}");
        }
        let p = Placed { layer: l, depth: 1.0, floor: 1.0 };
        let mut c = Compositor::new(96, 60);
        c.prepare(&[&p], &Pose { zoom: 2.0, ..Default::default() }, 1, &mut [&mut Pen::new(96)]);
        let width = (c.back(10).y[95] - c.back(10).y[0]) as f32 / 4.0;
        assert!((width - 47.5).abs() < 0.6, "{width}");
    }

    #[test]
    fn hintergrund_zeigt_nie_ueber_den_rand_hinaus() {
        let p = Placed { layer: ramp(144, 90), depth: 1.0, floor: 1.0 };
        let v = column(&p, Pose { shift: (-1000.0, 0.0), ..Default::default() }, 96, 60, 5);
        assert!((v - 96.0).abs() < 0.6, "Mitte bei größtem Weg: {v}");
    }

    #[test]
    fn abtasten_simd_gleich_skalar() {
        let src: Vec<u16> = (0..500).map(|i| (i * 7919 % 940) as u16).collect();
        for (start, step) in [(0.0f32, 0.5f32), (3.3, 0.77), (0.25, 1.0), (1.5, 1.9), (-7.4, 0.125), (300.2, 1.3)] {
            let mut o = vec![0u16; 253];
            sample_row(&src, start, step, &mut o);
            for (i, got) in o.iter().enumerate() {
                let p = (start + step * i as f32).clamp(0.0, 499.0);
                let k = p as usize;
                let want = src[k] as f32 + (src[(k + 1).min(499)] as f32 - src[k] as f32) * p.fract();
                assert!((*got as f32 - want).abs() < 5.0, "{start}/{step} bei {i}: {got} statt {want}");
            }
        }
    }

    #[test]
    fn zeilen_mischen_auch_an_den_grenzen() {
        let a: Vec<u16> = (0..40).map(|i| if i % 2 == 0 { 0 } else { 1023 }).collect();
        let b: Vec<u16> = (0..40).map(|i| [1023, 0, 512, 7][i % 4]).collect();
        for f in [0u32, 1, 127, 255] {
            let mut o = vec![0; 40];
            lerp_rows(&a, &b, f, &mut o);
            for i in 0..40 {
                let want = (a[i] as f32 * (256 - f) as f32 + b[i] as f32 * f as f32) / 256.0;
                assert!((o[i] as f32 - want).abs() <= 1.0, "{f} {i}: {} statt {want}", o[i]);
            }
        }
    }

    #[test]
    fn ebene_mit_deckkraft_liegt_darueber() {
        let back = Placed { layer: Arc::new(Layer::from_fn(96, 60, false, |_, _| [0.5; 4])), depth: 1.0, floor: 1.0 };
        let front = Placed { layer: Arc::new(Layer::from_fn(96, 60, true, |x, _| [1.0, 1.0, 1.0, if x < 32 { 1.0 } else if x < 64 { 0.5 } else { 0.0 }])), depth: 0.0, floor: 1.0 };
        let mut c = Compositor::new(96, 60);
        c.prepare(&[&back, &front], &Pose::default(), 1, &mut [&mut Pen::new(96)]);
        let r = c.back(20);
        assert!((r.y[10] as i32 - 940).abs() < 3 && (r.y[50] as i32 - 721).abs() < 4 && (r.y[80] as i32 - 502).abs() < 3, "{:?}", (r.y[10], r.y[50], r.y[80]));
        assert!(!c.prepare(&[&back, &front], &Pose::default(), 1, &mut [&mut Pen::new(96)]), "unverändert: aus dem Speicher");
        assert!(c.prepare(&[&back], &Pose::default(), 2, &mut [&mut Pen::new(96)]));
    }
}
