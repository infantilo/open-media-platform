//! Monitorflächen: grüne oder blaue Bereiche **im Hintergrundbild**, in die ein weiterer Live-Eingang eingesetzt wird (Monitor in
//! der Dekoration, Rückprojektion). Geometrie und Maske entstehen einmal beim Laden des Bilds in dessen Koordinaten; je Bild wird nur
//! noch eingesetzt. Dadurch folgt die Fläche Schwenk, Zoom und Parallaxe des Hintergrunds, und Kulisse, Person und Vordergrund
//! verdecken sie von selbst.

use crate::rows::{Row, unpack};
use crate::scene::Rgba;

/// So viele Flächen (und Live-Eingänge) gibt es.
pub const SCREENS: usize = 2;
/// Kleinere Farbflecken gelten nicht als Fläche (Bruchteil des Bilds).
const MIN_AREA: f32 = 0.003;
/// „Monitor aus“: so bleibt die Fläche ohne Eingang, und nichts vom Farbton scheint beim Weichzeichnen in die Umgebung.
const DARK: [f32; 3] = [0.025, 0.028, 0.035];

/// Vier Ecken (oben links, oben rechts, unten rechts, unten links) als Bruchteile des Hintergrundbilds.
pub type Quad = [[f32; 2]; 4];

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Color {
    Green,
    Blue,
    /// Keine Farberkennung: die ganze Fläche zwischen den Ecken.
    Free,
}

#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Spec {
    pub color: Color,
    /// 0…1: wie weit Farbton, Sättigung und Helligkeit abweichen dürfen.
    pub tolerance: f32,
    /// Von Hand gesetzte Ecken; `None` = automatisch suchen.
    pub corners: Option<Quad>,
    /// Bild formatfüllend beschneiden statt verzerren.
    pub cover: bool,
}

/// Liest `x,y;x,y;x,y;x,y`. Die Ecken müssen im Uhrzeigersinn ein Viereck ohne Einbuchtung bilden.
pub fn parse_quad(text: &str) -> Result<Quad, String> {
    let bad = || "vier Ecken „x,y;x,y;x,y;x,y“ mit Werten von 0 bis 1 erwartet".to_string();
    let points: Vec<[f32; 2]> = text
        .split(';')
        .map(|p| {
            let (x, y) = p.split_once(',').ok_or_else(bad)?;
            let v = |s: &str| s.trim().parse::<f32>().ok().filter(|v| (0.0..=1.0).contains(v)).ok_or_else(bad);
            Ok([v(x)?, v(y)?])
        })
        .collect::<Result<_, String>>()?;
    let q: Quad = points.try_into().map_err(|_| bad())?;
    let turn = |i: usize| {
        let (a, b, c) = (q[i], q[(i + 1) % 4], q[(i + 2) % 4]);
        (b[0] - a[0]) * (c[1] - b[1]) - (b[1] - a[1]) * (c[0] - b[0])
    };
    if (0..4).any(|i| turn(i) < 1e-5) {
        return Err("die Ecken müssen oben links beginnend im Uhrzeigersinn ein Viereck ohne Einbuchtung bilden".into());
    }
    Ok(q)
}

/// Eine fertige Fläche in Pixelkoordinaten ihrer Ebene.
pub struct Screen {
    /// Ecken als Bruchteile (für die Anzeige).
    pub quad: Quad,
    /// Ausschnitt der Ebene, in dem die Maske liegt: links, oben, Breite, Höhe.
    bbox: [usize; 4],
    /// Deckkraft 0…256.
    mask: Vec<u16>,
    /// Ebene → Einheitsquadrat (3×3, zeilenweise).
    inv: [f32; 9],
    /// Seitenverhältnis der Fläche.
    aspect: f32,
    cover: bool,
    /// Sinnvolle Breite des eingesetzten Bilds (weicher Hintergrund braucht weniger).
    pub want_width: u32,
}

fn is_color(c: &Rgba, color: Color, tolerance: f32) -> bool {
    let (r, g, b) = (c[0], c[1], c[2]);
    let max = r.max(g).max(b);
    let d = max - r.min(g).min(b);
    if max < 0.45 - 0.4 * tolerance || d < max * (0.75 - 0.6 * tolerance) || d <= 0.0 {
        return false;
    }
    let hue = 60.0 * if max == r { ((g - b) / d).rem_euclid(6.0) } else if max == g { (b - r) / d + 2.0 } else { (r - g) / d + 4.0 };
    let centre = if color == Color::Green { 120.0 } else { 230.0 };
    (hue - centre).abs() <= 15.0 + 50.0 * tolerance
}

/// Abstand (in Pixeln) nach innen: kleinster Abstand zu den vier Kanten, außen negativ.
fn inside(q: &Quad, x: f32, y: f32) -> f32 {
    (0..4).fold(f32::MAX, |m, i| {
        let (a, b) = (q[i], q[(i + 1) % 4]);
        let (dx, dy) = (b[0] - a[0], b[1] - a[1]);
        m.min((dx * (y - a[1]) - dy * (x - a[0])) / dx.hypot(dy).max(1e-6))
    })
}

/// Zusammenhängende Farbflecken, größter zuerst.
fn regions(hit: &[bool], w: usize, h: usize) -> Vec<Vec<usize>> {
    let mut seen = vec![false; w * h];
    let mut out = Vec::new();
    for start in 0..w * h {
        if !hit[start] || seen[start] {
            continue;
        }
        seen[start] = true;
        let (mut region, mut i) = (vec![start], 0);
        while i < region.len() {
            let p = region[i];
            let (x, y) = (p % w, p / w);
            let next = [(x > 0).then(|| p - 1), (x + 1 < w).then(|| p + 1), (y > 0).then(|| p - w), (y + 1 < h).then(|| p + w)];
            for n in next.into_iter().flatten() {
                if hit[n] && !seen[n] {
                    seen[n] = true;
                    region.push(n);
                }
            }
            i += 1;
        }
        if region.len() as f32 >= MIN_AREA * (w * h) as f32 {
            out.push(region);
        }
    }
    out.sort_by_key(|r| std::cmp::Reverse(r.len()));
    out
}

/// Ecken eines Flecks: die äußersten Punkte entlang der beiden Diagonalen.
fn corners_of(region: &[usize], w: usize, h: usize) -> Quad {
    let pts = || region.iter().map(|p| ((p % w) as i64, (p / w) as i64));
    let tl = pts().min_by_key(|(x, y)| x + y).unwrap_or_default();
    let br = pts().max_by_key(|(x, y)| x + y).unwrap_or_default();
    let tr = pts().max_by_key(|(x, y)| x - y).unwrap_or_default();
    let bl = pts().min_by_key(|(x, y)| x - y).unwrap_or_default();
    let f = |(x, y): (i64, i64), dx: i64, dy: i64| [(x + dx) as f32 / w as f32, (y + dy) as f32 / h as f32];
    [f(tl, 0, 0), f(tr, 1, 0), f(br, 1, 1), f(bl, 0, 1)]
}

/// Abbildung Einheitsquadrat → Viereck (Heckbert), umgekehrt.
fn inverse_homography(q: &Quad) -> Option<[f32; 9]> {
    let [p0, p1, p2, p3] = q.map(|p| [p[0] as f64, p[1] as f64]);
    let (dx1, dx2, sx) = (p1[0] - p2[0], p3[0] - p2[0], p0[0] - p1[0] + p2[0] - p3[0]);
    let (dy1, dy2, sy) = (p1[1] - p2[1], p3[1] - p2[1], p0[1] - p1[1] + p2[1] - p3[1]);
    let den = dx1 * dy2 - dx2 * dy1;
    if den.abs() < 1e-9 {
        return None;
    }
    let (g, h) = ((sx * dy2 - dx2 * sy) / den, (dx1 * sy - sx * dy1) / den);
    let (a, b, c) = (p1[0] - p0[0] + g * p1[0], p3[0] - p0[0] + h * p3[0], p0[0]);
    let (d, e, f) = (p1[1] - p0[1] + g * p1[1], p3[1] - p0[1] + h * p3[1], p0[1]);
    // Die Adjunkte genügt: ein gemeinsamer Faktor kürzt sich beim Teilen heraus.
    let inv = [e - f * h, c * h - b, b * f - c * e, f * g - d, a - c * g, c * d - a * f, d * h - e * g, b * g - a * h, a * e - b * d];
    let scale = inv.iter().fold(0f64, |m, v| m.max(v.abs()));
    Some(inv.map(|v| (v / scale) as f32))
}

fn build(px: &[Rgba], w: usize, h: usize, spec: &Spec, quad: Quad, soft: usize) -> Option<(Screen, Vec<usize>)> {
    // Ecken in Abtastkoordinaten: Pixel i hat seine Mitte bei i.
    let q: Quad = quad.map(|p| [p[0] * w as f32 - 0.5, p[1] * h as f32 - 0.5]);
    let pad = soft + 2;
    let range = |axis: usize, n: usize| {
        let v = q.map(|p| p[axis]);
        let lo = (v.iter().copied().fold(f32::MAX, f32::min).floor().max(0.0) as usize).saturating_sub(pad);
        let hi = (v.iter().copied().fold(f32::MIN, f32::max).ceil().max(0.0) as usize + pad + 1).min(n);
        (lo.min(n), hi)
    };
    let ((x0, x1), (y0, y1)) = (range(0, w), range(1, h));
    let (bw, bh) = (x1.checked_sub(x0)?, y1.checked_sub(y0)?);
    let coloured = spec.color != Color::Free;
    let mut hit = vec![false; bw * bh];
    let mut area = 0usize;
    for y in 0..bh {
        for x in 0..bw {
            let d = inside(&q, (x0 + x) as f32, (y0 + y) as f32);
            if d >= -0.5 {
                area += 1;
                hit[y * bw + x] = !coloured || is_color(&px[(y0 + y) * w + x0 + x], spec.color, spec.tolerance);
            }
        }
    }
    let count = hit.iter().filter(|v| **v).count();
    if area == 0 || count * 20 < area {
        return None;
    }
    if coloured {
        // Einen Pixel wachsen: der halbfarbige Saum der Kante gehört zur Fläche.
        let core = hit.clone();
        for y in 0..bh {
            for x in 0..bw {
                let near = (x > 0 && core[y * bw + x - 1])
                    || (x + 1 < bw && core[y * bw + x + 1])
                    || (y > 0 && core[(y - 1) * bw + x])
                    || (y + 1 < bh && core[(y + 1) * bw + x]);
                if near && inside(&q, (x0 + x) as f32, (y0 + y) as f32) >= -1.5 {
                    hit[y * bw + x] = true;
                }
            }
        }
    }
    let covered: Vec<usize> = (0..bw * bh).filter(|i| hit[*i]).map(|i| (y0 + i / bw) * w + x0 + i % bw).collect();
    // Weiche Kante passend zur Unschärfe des Bilds (zwei Kastendurchgänge).
    let mut m: Vec<f32> = hit.iter().map(|v| f32::from(u8::from(*v))).collect();
    let r = soft.max(1) as isize;
    for (len, lines, step, stride) in [(bw, bh, 1, bw), (bh, bw, bw, 1)] {
        let mut line = vec![0f32; len];
        for l in 0..lines {
            (0..len).for_each(|i| line[i] = m[l * stride + i * step]);
            for i in 0..len {
                let at = |k: isize| line[(i as isize + k).clamp(0, len as isize - 1) as usize];
                m[l * stride + i * step] = (-r..=r).map(at).sum::<f32>() / (2 * r + 1) as f32;
            }
        }
    }
    let len = |a: usize, b: usize| (q[a][0] - q[b][0]).hypot(q[a][1] - q[b][1]);
    let (width, height) = (len(0, 1) + len(3, 2), len(0, 3) + len(1, 2));
    let screen = Screen {
        quad,
        bbox: [x0, y0, bw, bh],
        mask: m.iter().map(|v| (v * 256.0 + 0.5) as u16).collect(),
        inv: inverse_homography(&q)?,
        aspect: width / height.max(1.0),
        cover: spec.cover,
        want_width: (width * 0.5 / (1.0 + soft as f32 * 0.5)) as u32,
    };
    Some((screen, covered))
}

/// Sucht bzw. baut die Flächen im (noch scharfen) Bild und schaltet sie darin dunkel. `soft`: Unschärfe des Bilds in Pixeln.
pub fn prepare(px: &mut [Rgba], w: usize, h: usize, specs: &[Option<Spec>; SCREENS], soft: usize) -> [Option<Screen>; SCREENS] {
    let mut found: Vec<(Color, Vec<Vec<usize>>)> = Vec::new();
    let mut dark = Vec::new();
    let out = std::array::from_fn(|i| {
        let spec = specs[i].as_ref()?;
        let quad = match spec.corners {
            Some(q) => q,
            None if spec.color == Color::Free => [[0.3, 0.2], [0.7, 0.2], [0.7, 0.6], [0.3, 0.6]],
            None => {
                let at = match found.iter().position(|f| f.0 == spec.color) {
                    Some(at) => at,
                    None => {
                        let hit: Vec<bool> = px.iter().map(|c| is_color(c, spec.color, spec.tolerance)).collect();
                        found.push((spec.color, regions(&hit, w, h)));
                        found.len() - 1
                    }
                };
                // Zwei Flächen gleicher Farbe teilen sich die Flecken: die erste nimmt den größten, die zweite den nächsten.
                if found[at].1.is_empty() {
                    return None;
                }
                let region = found[at].1.remove(0);
                corners_of(&region, w, h)
            }
        };
        let (screen, covered) = build(px, w, h, spec, quad, soft)?;
        dark.extend(covered);
        Some(screen)
    });
    for i in dark {
        px[i][..3].copy_from_slice(&DARK);
    }
    out
}

/// Ein verkleinertes Bild eines Eingangs (10 Bit, 4:2:2).
pub struct Picture {
    pub w: usize,
    pub h: usize,
    y: Vec<u16>,
    u: Vec<u16>,
    v: Vec<u16>,
}

impl Picture {
    /// Aus einem `v210`-Bild `w`×`h`, ungefähr auf `want` Breite verkleinert (ganzzahliger Teiler).
    pub fn from_v210(src: &[u8], w: usize, h: usize, want: u32) -> Option<Picture> {
        let st = omp_mediaio::v210::stride(w);
        if w < 16 || h < 16 || src.len() < st * h {
            return None;
        }
        let n = (w / (want as usize).clamp(64, w)).clamp(1, 16);
        let (ow, oh) = ((w / n) & !1, h / n);
        let mut p = Picture { w: ow, h: oh, y: vec![0; ow * oh], u: vec![0; ow / 2 * oh], v: vec![0; ow / 2 * oh] };
        let mut a = Row::new(w);
        let mut b = Row::new(w);
        for j in 0..oh {
            unpack(&src[j * n * st..], &mut a, w);
            unpack(&src[(j * n + n / 2) * st..], &mut b, w);
            let shrink = |o: &mut [u16], a: &[u16], b: &[u16]| {
                for (i, o) in o.iter_mut().enumerate() {
                    let sum: u32 = a[i * n..][..n].iter().chain(&b[i * n..][..n]).map(|v| *v as u32).sum();
                    *o = ((sum + n as u32) / (2 * n as u32)) as u16;
                }
            };
            shrink(&mut p.y[j * ow..][..ow], &a.y, &b.y);
            shrink(&mut p.u[j * ow / 2..][..ow / 2], &a.u, &b.u);
            shrink(&mut p.v[j * ow / 2..][..ow / 2], &a.v, &b.v);
        }
        Some(p)
    }
}

impl Screen {
    /// Liegt die Ebenenzeile `ly` in der Fläche?
    pub fn covers_row(&self, ly: f32) -> bool {
        let [_, y0, _, h] = self.bbox;
        ly + 0.5 >= y0 as f32 && ly + 0.5 < (y0 + h) as f32
    }

    /// Setzt `picture` in eine Zeile ein, die die Ebene an `lx = start + x · step`, `ly` zeigt. `width`: Pixel der Zeile.
    pub fn draw_row(&self, picture: &Picture, start: f32, step: f32, ly: f32, width: usize, out: &mut Row) {
        let [x0, y0, bw, bh] = self.bbox;
        let my = ((ly + 0.5) as usize).saturating_sub(y0).min(bh - 1);
        let line = &self.mask[my * bw..][..bw];
        let to_out = |lx: f32| ((lx - start) / step).clamp(0.0, width as f32);
        let from = to_out(x0 as f32 - 0.5) as usize & !1;
        let to = (to_out((x0 + bw) as f32).ceil() as usize).next_multiple_of(2).min(width);
        // Formatfüllend: den überstehenden Teil des Bilds abschneiden.
        let ratio = self.aspect / (picture.w as f32 / picture.h as f32);
        let (su, sv) = if !self.cover { (1.0, 1.0) } else if ratio < 1.0 { (ratio, 1.0) } else { (1.0, 1.0 / ratio) };
        let m = &self.inv;
        let (pw, ph, cw) = (picture.w, picture.h, picture.w / 2);
        // Lage im Eingangsbild als Festkommazahl (16 Nachkommabits). Die Perspektive wird nur an den Enden kurzer Abschnitte
        // gerechnet und dazwischen linear fortgeschrieben (Fehler unter einem Zehntelpixel).
        let at = |x: usize| {
            let lx = start + x as f32 * step;
            let k = 1.0 / (m[6] * lx + m[7] * ly + m[8]);
            let u = 0.5 + ((m[0] * lx + m[1] * ly + m[2]) * k - 0.5) * su;
            let v = 0.5 + ((m[3] * lx + m[4] * ly + m[5]) * k - 0.5) * sv;
            let fixed = |p: f32, n: usize| ((p * n as f32 - 0.5).clamp(-64.0, n as f32 + 64.0) * 65536.0) as i32;
            (fixed(u, pw), fixed(v, ph))
        };
        let (max_x, max_y) = (((pw - 1) << 16) as i32, ((ph - 1) << 16) as i32);
        let limit = |p: i32, max: i32| p.clamp(0, max) as u32;
        const RUN: usize = 16;
        let mut left = at(from);
        for run in (from..to).step_by(RUN) {
            let right = at(run + RUN);
            let (du, dv) = ((right.0 - left.0) / RUN as i32, (right.1 - left.1) / RUN as i32);
            let (mut u, mut v) = left;
            left = right;
            for x in (run..(run + RUN).min(to)).step_by(2) {
                let alpha = |x: usize| {
                    let mx = start + x as f32 * step + 0.5 - x0 as f32;
                    if mx >= 0.0 && mx < bw as f32 { line[mx as usize] as u32 } else { 0 }
                };
                let (a, b) = (alpha(x), alpha(x + 1));
                if a | b != 0 {
                    let mix = |old: u16, new: u32, a: u32| ((old as u32 * (256 - a) + new * a + 128) >> 8) as u16;
                    let (pu, pv) = (limit(u, max_x), limit(v, max_y));
                    let second = (limit(u + du, max_x), limit(v + dv, max_y));
                    out.y[x] = mix(out.y[x], sample(&picture.y, pw, ph, pu, pv), a);
                    out.y[x + 1] = mix(out.y[x + 1], sample(&picture.y, pw, ph, second.0, second.1), b);
                    // Farbe: halbe Breite, die Stützstelle liegt auf dem linken Pixel des Paars.
                    let c = x / 2;
                    out.u[c] = mix(out.u[c], sample(&picture.u, cw, ph, pu / 2, pv), a);
                    out.v[c] = mix(out.v[c], sample(&picture.v, cw, ph, pu / 2, pv), a);
                }
                u += 2 * du;
                v += 2 * dv;
            }
        }
    }
}

/// Bilineare Abtastung an (x, y) in Festkomma-Pixeln (16 Nachkommabits, ≥ 0) einer Ebene `w`×`h`.
#[inline(always)]
fn sample(plane: &[u16], w: usize, h: usize, x: u32, y: u32) -> u32 {
    let (x0, y0) = (((x >> 16) as usize).min(w - 1), ((y >> 16) as usize).min(h - 1));
    let (x1, y1) = ((x0 + 1).min(w - 1), (y0 + 1).min(h - 1));
    let (fx, fy) = ((x >> 8) & 255, (y >> 8) & 255);
    let (a, b) = (&plane[y0 * w..][..w], &plane[y1 * w..][..w]);
    let top = a[x0] as u32 * (256 - fx) + a[x1] as u32 * fx;
    let bottom = b[x0] as u32 * (256 - fx) + b[x1] as u32 * fx;
    (top * (256 - fy) + bottom * fy + (1 << 15)) >> 16
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::rows::pack;

    const GREEN: Rgba = [0.0, 0.8, 0.1, 1.0];
    const BLUE: Rgba = [0.05, 0.1, 0.85, 1.0];
    const GREY: Rgba = [0.5, 0.5, 0.5, 1.0];

    fn spec(color: Color) -> Option<Spec> {
        Some(Spec { color, tolerance: 0.5, corners: None, cover: false })
    }
    /// 200×100 grau mit zwei Rechtecken; im grünen steht etwas Graues davor.
    fn picture() -> Vec<Rgba> {
        (0..200 * 100)
            .map(|i| {
                let (x, y) = (i % 200, i / 200);
                if (20..80).contains(&x) && (10..50).contains(&y) && !((40..50).contains(&x) && y >= 30) {
                    GREEN
                } else if (120..180).contains(&x) && (20..60).contains(&y) {
                    BLUE
                } else {
                    GREY
                }
            })
            .collect()
    }

    #[test]
    fn findet_beide_farben_und_laesst_verdeckendes_stehen() {
        let mut px = picture();
        let [a, b] = prepare(&mut px, 200, 100, &[spec(Color::Green), spec(Color::Blue)], 0);
        let (a, b) = (a.unwrap(), b.unwrap());
        for (s, want) in [(&a, [[0.1, 0.1], [0.4, 0.1], [0.4, 0.5], [0.1, 0.5]]), (&b, [[0.6, 0.2], [0.9, 0.2], [0.9, 0.6], [0.6, 0.6]])] {
            for (got, want) in s.quad.iter().zip(want) {
                assert!((got[0] - want[0]).abs() < 0.011 && (got[1] - want[1]).abs() < 0.021, "{:?}", s.quad);
            }
        }
        assert_eq!(px[20 * 200 + 30][..3], DARK, "Fläche dunkel geschaltet");
        assert_eq!(px[40 * 200 + 45], GREY, "was davorsteht, bleibt");
        let [x0, y0, w, _] = a.bbox;
        assert!(a.mask[(40 - y0) * w + 45 - x0] < 40 && a.mask[(20 - y0) * w + 30 - x0] == 256);
    }

    #[test]
    fn zweite_flaeche_gleicher_farbe_nimmt_den_naechsten_fleck() {
        let mut px: Vec<Rgba> = picture().into_iter().map(|c| if c == BLUE { GREEN } else { c }).collect();
        let [a, b] = prepare(&mut px, 200, 100, &[spec(Color::Green), spec(Color::Green)], 0);
        assert!((a.unwrap().quad[0][0] - 0.6).abs() < 0.011, "der größere zuerst");
        assert!((b.unwrap().quad[0][0] - 0.1).abs() < 0.011);
        assert!(prepare(&mut picture(), 200, 100, &[spec(Color::Blue), spec(Color::Blue)], 0)[1].is_none());
    }

    #[test]
    fn ecken_von_hand_und_pruefung() {
        let q = parse_quad("0.1,0.1; 0.5,0.15; 0.5,0.6; 0.1,0.7").unwrap();
        assert_eq!(q[1], [0.5, 0.15]);
        for bad in ["", "1,2", "0,0;1,0;1,1", "0,0;1,0;1,1;0,2", "0,0;0,1;1,1;1,0", "0,0;1,0;0.2,0.2;0,1", "a,b;1,0;1,1;0,1"] {
            assert!(parse_quad(bad).is_err(), "{bad}");
        }
        let free = Some(Spec { color: Color::Free, tolerance: 0.5, corners: Some(q), cover: false });
        assert!(prepare(&mut picture(), 200, 100, &[free, None], 2)[0].is_some());
        // Farbe verlangt, aber dort ist keine.
        let wrong = Some(Spec { color: Color::Blue, tolerance: 0.5, corners: Some(q), cover: false });
        assert!(prepare(&mut picture(), 200, 100, &[wrong, None], 0)[0].is_none());
    }

    #[test]
    fn eingesetztes_bild_steht_perspektivisch_richtig() {
        // Eingang: linke Hälfte dunkel, rechte hell.
        let (w, h) = (192usize, 108usize);
        let mut row = Row::new(w);
        let mut src = vec![0u8; omp_mediaio::v210::stride(w) * h];
        for line in src.chunks_exact_mut(omp_mediaio::v210::stride(w)) {
            (0..w).for_each(|x| row.y[x] = if x < w / 2 { 100 } else { 900 });
            row.u.fill(512);
            row.v.fill(512);
            pack(&row, line, w);
        }
        let picture = Picture::from_v210(&src, w, h, w as u32).unwrap();
        // Trapez: rechte Kante kürzer. Die Bildmitte liegt dadurch rechts der geometrischen Mitte.
        let q = [[0.1, 0.1], [0.9, 0.3], [0.9, 0.7], [0.1, 0.9]];
        let spec = Some(Spec { color: Color::Free, tolerance: 0.5, corners: Some(q), cover: false });
        let mut px = vec![GREY; 200 * 100];
        let s = prepare(&mut px, 200, 100, &[spec, None], 0)[0].take().unwrap();
        let mut out = Row::new(200);
        out.y.fill(0);
        s.draw_row(&picture, 0.0, 1.0, 50.0, 200, &mut out);
        assert!(out.y[10] == 0 && out.y[195] == 0, "außerhalb unverändert");
        let edge = (20..180).find(|x| out.y[*x] > 500).unwrap();
        assert!((118..150).contains(&edge), "Bildmitte bei {edge}, geometrische Mitte wäre 100");
    }
}
