//! Kamerabewegung aus dem Bild: verfolgt Stellen im **Hintergrund** des Kamerabildes (die Person ist über die Matte
//! ausgeblendet) und schätzt daraus Verschiebung und Zoom gegenüber der Nullstellung. Für eine schwenkende und zoomende
//! Kamera (Stativ) stimmt das gut; bei seitlicher Bewegung (Handy in der Hand) nur ungefähr, Rollen wird nicht erfasst.
//! Ohne Struktur im Hintergrund (einfarbige Wand) gibt es nichts zu verfolgen: die letzte Lage bleibt stehen.
//!
//! Verglichen wird mit Referenzbildern statt Bild für Bild, damit sich kein Fehler aufsummiert; erst wenn der Ausschnitt
//! zu weit weggewandert ist, kommt ein neues Referenzbild dazu. Zurück an der Nullstellung zählt wieder das erste.

/// Verkleinertes Helligkeitsbild mit Hintergrundmaske (`true` = Hintergrund).
#[derive(Clone, Default)]
pub struct Gray {
    pub w: usize,
    pub h: usize,
    pub px: Vec<u8>,
    pub bg: Vec<bool>,
}

/// Abbildung Referenz → aktuelles Bild um die Bildmitte: `q = zoom · p + (dx, dy)`, in Pixeln des verkleinerten Bildes.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Motion {
    pub zoom: f32,
    pub dx: f32,
    pub dy: f32,
}

impl Default for Motion {
    fn default() -> Self {
        Motion { zoom: 1.0, dx: 0.0, dy: 0.0 }
    }
}

impl Motion {
    /// Erst `self`, dann `next`.
    fn then(self, next: Motion) -> Motion {
        Motion { zoom: self.zoom * next.zoom, dx: next.zoom * self.dx + next.dx, dy: next.zoom * self.dy + next.dy }
    }
}

const BLOCK: usize = 12;
const STEP: usize = 20;
/// Mehr Stellen bringen keine Genauigkeit, nur Rechenzeit.
const MAX_FEATURES: usize = 48;
/// So wenig Abweichung am erwarteten Ort heißt: getroffen, nur noch die Nachbarn prüfen.
const GOOD_ENOUGH: f32 = 4.0;
/// Suchweite um die Vorhersage.
const RADIUS: i32 = 6;
/// Mindestens so viele übereinstimmende Stellen, sonst gilt die Messung nicht.
const MIN_INLIERS: usize = 8;
/// Mittlere Abweichung je Pixel (nach Helligkeitsausgleich), ab der eine Stelle nicht mehr passt.
const MAX_ERROR: f32 = 14.0;
/// Mindeststruktur: mittlerer Helligkeitssprung je Pixel, waagerecht **und** senkrecht.
const MIN_TEXTURE: u32 = 3;

struct Key {
    img: Gray,
    /// Linke obere Ecke jeder brauchbaren Stelle.
    features: Vec<(usize, usize)>,
    /// Nullstellung → dieses Referenzbild.
    from_zero: Motion,
}

impl Key {
    fn new(img: Gray, from_zero: Motion) -> Key {
        let mut features = Vec::new();
        for y in (2..img.h.saturating_sub(BLOCK + 2)).step_by(STEP) {
            for x in (2..img.w.saturating_sub(BLOCK + 2)).step_by(STEP) {
                let (mut gx, mut gy, mut bg) = (0u32, 0u32, 0usize);
                for j in y..y + BLOCK {
                    for i in x..x + BLOCK {
                        let p = img.px[j * img.w + i] as i32;
                        gx += p.abs_diff(img.px[j * img.w + i + 1] as i32);
                        gy += p.abs_diff(img.px[(j + 1) * img.w + i] as i32);
                        bg += img.bg[j * img.w + i] as usize;
                    }
                }
                let n = (BLOCK * BLOCK) as u32;
                if bg * 10 >= BLOCK * BLOCK * 9 && gx >= MIN_TEXTURE * n && gy >= MIN_TEXTURE * n {
                    features.push((x, y));
                }
            }
        }
        // Gleichmäßig über das Bild ausdünnen.
        let n = features.len();
        if n > MAX_FEATURES {
            features = (0..MAX_FEATURES).map(|i| features[i * n / MAX_FEATURES]).collect();
        }
        Key { img, features, from_zero }
    }
}

#[derive(Default)]
pub struct Tracker {
    zero: Option<Key>,
    /// Aktuelles Referenzbild, wenn es nicht die Nullstellung ist.
    key: Option<Key>,
    /// Zuletzt gültige Lage: Nullstellung → aktuelles Bild.
    pose: Motion,
    previous: Gray,
    /// Übereinstimmende Stellen der letzten Messung; 0 = verloren.
    pub points: usize,
}

impl Tracker {
    pub fn pose(&self) -> Motion {
        self.pose
    }

    /// Das nächste Bild wird die Nullstellung.
    pub fn reset(&mut self) {
        *self = Tracker::default();
    }

    pub fn update(&mut self, img: Gray) -> Motion {
        if self.zero.as_ref().is_none_or(|z| z.img.w != img.w || z.img.h != img.h) {
            self.reset();
            let zero = Key::new(img.clone(), Motion::default());
            if zero.features.len() >= MIN_INLIERS {
                self.points = zero.features.len();
                self.zero = Some(zero);
                self.previous = img;
            }
            return self.pose;
        }
        // Grobe Verschiebung seit dem letzten Bild (schnelle Schwenks liegen weit außerhalb der Feinsuche).
        let (cx, cy) = coarse(&self.previous, &img);
        let guess = Motion { dx: self.pose.dx + cx, dy: self.pose.dy + cy, ..self.pose };
        let near_zero = guess.dx.abs() < img.w as f32 * 0.15 && guess.dy.abs() < img.h as f32 * 0.15 && (0.87..1.15).contains(&guess.zoom);
        let zero = self.zero.as_ref().expect("oben gesetzt");
        // Nahe der Nullstellung (oder verloren) zählt das erste Referenzbild: so kann nichts wegdriften.
        let mut found = (near_zero || self.points == 0 || self.key.is_none()).then(|| measure(zero, &img, guess)).flatten().map(|m| (m, true));
        if found.is_none()
            && let Some(key) = &self.key
        {
            found = measure(key, &img, guess).map(|m| (m, false));
        }
        match found {
            Some(((pose, points, total), from_zero)) => {
                // Kleinstes Zittern unterdrücken.
                let still = (pose.dx - self.pose.dx).abs() < 0.08 && (pose.dy - self.pose.dy).abs() < 0.08 && (pose.zoom - self.pose.zoom).abs() < 0.0015;
                if !still {
                    self.pose = pose;
                }
                self.points = points;
                if from_zero {
                    self.key = None;
                }
                let base = self.key.as_ref().map_or(Motion::default(), |k| k.from_zero);
                let far = (pose.dx - base.zoom.recip() * base.dx * pose.zoom).abs() > img.w as f32 * 0.2
                    || (pose.dy - base.zoom.recip() * base.dy * pose.zoom).abs() > img.h as f32 * 0.2
                    || !(0.8..1.25).contains(&(pose.zoom / base.zoom));
                if far || points * 2 < total {
                    let next = Key::new(img.clone(), self.pose);
                    if next.features.len() >= MIN_INLIERS * 2 {
                        self.key = Some(next);
                    }
                }
                self.previous = img;
            }
            None => self.points = 0,
        }
        self.pose
    }
}

/// Verschiebung zweier Bilder auf 1/4-Größe, nur Hintergrund; (0, 0), wenn nichts Eindeutiges zu finden ist.
fn coarse(a: &Gray, b: &Gray) -> (f32, f32) {
    const N: usize = 4;
    const R: i32 = 8;
    if a.w != b.w || a.h != b.h || a.w < 64 {
        return (0.0, 0.0);
    }
    let (w, h) = ((a.w / N) as i32, (a.h / N) as i32);
    let at = |g: &Gray, x: i32, y: i32| {
        let i = y as usize * N * g.w + x as usize * N;
        (g.px[i] as i32, g.bg[i])
    };
    let cost = |dx: i32, dy: i32| {
        let (mut sum, mut n) = (0u64, 0u64);
        for y in (-dy).max(0)..(h - dy).min(h) {
            for x in (-dx).max(0)..(w - dx).min(w) {
                let ((p, m), (q, o)) = (at(a, x, y), at(b, x + dx, y + dy));
                if m && o {
                    sum += p.abs_diff(q) as u64;
                    n += 1;
                }
            }
        }
        (n > (w * h) as u64 / 8).then(|| sum as f32 / n as f32)
    };
    let still = cost(0, 0).unwrap_or(f32::MAX);
    if still < GOOD_ENOUGH {
        return (0.0, 0.0);
    }
    let mut best = (still, 0, 0);
    for dy in -R..=R {
        for dx in -R..=R {
            if let Some(c) = cost(dx, dy)
                && c < best.0
            {
                best = (c, dx, dy);
            }
        }
    }
    // Nur eine deutliche Verbesserung gilt als Bewegung.
    if best.0 < still * 0.8 { ((best.1 * N as i32) as f32, (best.2 * N as i32) as f32) } else { (0.0, 0.0) }
}

/// Sucht die Stellen des Referenzbildes im neuen Bild und passt Zoom und Verschiebung an.
/// Liefert die Lage gegenüber der Nullstellung, die Zahl der passenden und der gesuchten Stellen.
fn measure(key: &Key, img: &Gray, guess: Motion) -> Option<(Motion, usize, usize)> {
    // Vorhersage gegenüber dem Referenzbild: guess = from_zero.then(rel).
    let z = guess.zoom / key.from_zero.zoom;
    let mut rel = Motion { zoom: z, dx: guess.dx - z * key.from_zero.dx, dy: guess.dy - z * key.from_zero.dy };
    let (cx, cy) = (img.w as f32 * 0.5, img.h as f32 * 0.5);
    let mut inliers = 0;
    // Zweiter Durchgang mit der verbesserten Vorhersage (vor allem beim Zoomen).
    for _ in 0..2 {
        let mut matches: Vec<([f32; 2], [f32; 2])> = Vec::with_capacity(key.features.len());
        for &(x, y) in &key.features {
            let p = [x as f32 + BLOCK as f32 * 0.5 - cx, y as f32 + BLOCK as f32 * 0.5 - cy];
            if let Some((ox, oy)) = find(key, img, (x, y), p, rel) {
                matches.push((p, [rel.zoom * p[0] + rel.dx + ox, rel.zoom * p[1] + rel.dy + oy]));
            }
        }
        let before = rel;
        (rel, inliers) = fit(&matches, rel)?;
        // Lag die Vorhersage schon richtig, bringt ein zweiter Durchgang nichts.
        if (rel.zoom - before.zoom).abs() < 0.006 && (rel.dx - before.dx).hypot(rel.dy - before.dy) < 3.0 {
            break;
        }
    }
    if inliers < MIN_INLIERS || inliers * 3 < key.features.len().min(3 * MIN_INLIERS) || !(0.3..3.5).contains(&rel.zoom) {
        return None;
    }
    Some((key.from_zero.then(rel), inliers, key.features.len()))
}

/// Versatz der besten Übereinstimmung gegenüber der Vorhersage (mit Nachkommastellen).
fn find(key: &Key, img: &Gray, (x, y): (usize, usize), p: [f32; 2], rel: Motion) -> Option<(f32, f32)> {
    const HALF: usize = BLOCK / 2;
    let mut tpl = [0i32; BLOCK * BLOCK];
    let mut pos = [(0i32, 0i32); BLOCK * BLOCK];
    let (cx, cy) = (img.w as f32 * 0.5, img.h as f32 * 0.5);
    for j in 0..BLOCK {
        for i in 0..BLOCK {
            let k = j * BLOCK + i;
            tpl[k] = key.img.px[(y + j) * key.img.w + x + i] as i32;
            let ox = i as f32 + 0.5 - HALF as f32;
            let oy = j as f32 + 0.5 - HALF as f32;
            pos[k] = ((rel.zoom * (p[0] + ox) + rel.dx + cx - 0.5).round() as i32, (rel.zoom * (p[1] + oy) + rel.dy + cy - 0.5).round() as i32);
        }
    }
    // Schachbrett: die Hälfte der Pixel.
    let sparse: [usize; BLOCK * BLOCK / 2] = std::array::from_fn(|i| {
        let row = i / (BLOCK / 2);
        row * BLOCK + (i % (BLOCK / 2)) * 2 + row % 2
    });
    let mean = sparse.iter().map(|&k| tpl[k]).sum::<i32>() / sparse.len() as i32;
    let (min_x, max_x) = pos.iter().fold((i32::MAX, i32::MIN), |a, q| (a.0.min(q.0), a.1.max(q.0)));
    let (min_y, max_y) = pos.iter().fold((i32::MAX, i32::MIN), |a, q| (a.0.min(q.1), a.1.max(q.1)));
    let cost = |dx: i32, dy: i32| -> f32 {
        if min_x + dx < 0 || min_y + dy < 0 || max_x + dx >= img.w as i32 || max_y + dy >= img.h as i32 {
            return f32::MAX;
        }
        let mut cur = [0i32; BLOCK * BLOCK / 2];
        let (mut sum, mut bg) = (0, 0);
        for (c, q) in cur.iter_mut().zip(sparse.iter().map(|&k| &pos[k])) {
            let i = (q.1 + dy) as usize * img.w + (q.0 + dx) as usize;
            *c = img.px[i] as i32;
            sum += *c;
            bg += img.bg[i] as usize;
        }
        if bg * 10 < cur.len() * 8 {
            return f32::MAX;
        }
        let off = sum / cur.len() as i32 - mean;
        cur.iter().zip(sparse.iter().map(|&k| tpl[k])).map(|(c, t)| (c - off).abs_diff(t)).sum::<u32>() as f32 / cur.len() as f32
    };
    let mut best = (f32::MAX, 0, 0);
    let here = cost(0, 0);
    if here < GOOD_ENOUGH {
        best = (here, 0, 0);
    } else {
        for dy in (-RADIUS..=RADIUS).step_by(2) {
            for dx in (-RADIUS..=RADIUS).step_by(2) {
                let c = cost(dx, dy);
                if c < best.0 {
                    best = (c, dx, dy);
                }
            }
        }
    }
    let (_, sx, sy) = best;
    for dy in sy - 1..=sy + 1 {
        for dx in sx - 1..=sx + 1 {
            let c = cost(dx, dy);
            if c < best.0 {
                best = (c, dx, dy);
            }
        }
    }
    let (c, bx, by) = best;
    if c > MAX_ERROR || bx.abs() > RADIUS || by.abs() > RADIUS {
        return None;
    }
    // Scheitel einer Parabel durch die Nachbarwerte.
    let sub = |m: f32, n: f32| {
        let d = m + n - 2.0 * c;
        if m == f32::MAX || n == f32::MAX || d <= 0.0 { 0.0 } else { (0.5 * (m - n) / d).clamp(-0.5, 0.5) }
    };
    Some((bx as f32 + sub(cost(bx - 1, by), cost(bx + 1, by)), by as f32 + sub(cost(bx, by - 1), cost(bx, by + 1))))
}

/// Robuste Ausgleichsrechnung `q = zoom · p + d`: Start beim Median der Abweichungen, dann Ausreißer schrittweise entfernen.
fn fit(matches: &[([f32; 2], [f32; 2])], guess: Motion) -> Option<(Motion, usize)> {
    if matches.len() < MIN_INLIERS {
        return None;
    }
    let median = |mut v: Vec<f32>| {
        v.sort_by(f32::total_cmp);
        v[v.len() / 2]
    };
    let mut m = Motion {
        zoom: guess.zoom,
        dx: median(matches.iter().map(|(p, q)| q[0] - guess.zoom * p[0]).collect()),
        dy: median(matches.iter().map(|(p, q)| q[1] - guess.zoom * p[1]).collect()),
    };
    let mut inliers = 0;
    for limit in [6.0f32, 3.0, 1.5, 1.2] {
        let good: Vec<_> = matches.iter().filter(|(p, q)| (m.zoom * p[0] + m.dx - q[0]).hypot(m.zoom * p[1] + m.dy - q[1]) < limit).collect();
        inliers = good.len();
        if inliers < 3 {
            return None;
        }
        let n = inliers as f32;
        let mean = |f: &dyn Fn(&([f32; 2], [f32; 2])) -> f32| good.iter().map(|g| f(g)).sum::<f32>() / n;
        let (px, py, qx, qy) = (mean(&|g| g.0[0]), mean(&|g| g.0[1]), mean(&|g| g.1[0]), mean(&|g| g.1[1]));
        let (mut a, mut b) = (0.0, 0.0);
        for (p, q) in &good {
            a += (p[0] - px) * (q[0] - qx) + (p[1] - py) * (q[1] - qy);
            b += (p[0] - px).powi(2) + (p[1] - py).powi(2);
        }
        // Liegen alle Stellen dicht beisammen, ist der Zoom nicht bestimmbar.
        let zoom = if b / n > 400.0 { a / b } else { guess.zoom };
        m = Motion { zoom, dx: qx - zoom * px, dy: qy - zoom * py };
    }
    Some((m, inliers))
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Raum mit Struktur, gesehen durch eine Kamera mit (zoom, dx, dy); davor eine „Person“ an `person`, maskiert.
    fn scene(m: Motion, person: usize) -> Gray {
        let (w, h) = (320usize, 180usize);
        let noise = |x: f32, y: f32| {
            let cell = |i: i32, j: i32| ((i.wrapping_mul(374_761_393) ^ j.wrapping_mul(668_265_263)) as u32).wrapping_mul(1_274_126_177) >> 24;
            let (fx, fy) = (x / 7.0, y / 7.0);
            let (i, j) = (fx.floor() as i32, fy.floor() as i32);
            let (tx, ty) = (fx - i as f32, fy - j as f32);
            let a = cell(i, j) as f32 * (1.0 - tx) + cell(i + 1, j) as f32 * tx;
            let b = cell(i, j + 1) as f32 * (1.0 - tx) + cell(i + 1, j + 1) as f32 * tx;
            a * (1.0 - ty) + b * ty
        };
        let mut g = Gray { w, h, px: vec![0; w * h], bg: vec![true; w * h] };
        for y in 0..h {
            for x in 0..w {
                let p = ((x as f32 + 0.5 - 160.0 - m.dx) / m.zoom, (y as f32 + 0.5 - 90.0 - m.dy) / m.zoom);
                g.px[y * w + x] = noise(p.0 + 1000.0, p.1 + 1000.0) as u8;
                if x.abs_diff(person) < 40 && y > 40 {
                    g.px[y * w + x] = ((x - person + 40) * 3) as u8;
                    g.bg[y * w + x] = false;
                }
            }
        }
        g
    }

    fn near(a: Motion, b: Motion) -> bool {
        (a.dx - b.dx).abs() < 0.8 && (a.dy - b.dy).abs() < 0.8 && (a.zoom - b.zoom).abs() < 0.01
    }

    #[test]
    fn schwenk_und_zoom_werden_gemessen_die_person_zaehlt_nicht() {
        let mut t = Tracker::default();
        t.update(scene(Motion::default(), 100));
        // Nur die Person läuft: keine Kamerabewegung.
        assert!(near(t.update(scene(Motion::default(), 130)), Motion::default()), "{:?}", t.pose());
        for m in [Motion { zoom: 1.0, dx: 4.3, dy: -2.6 }, Motion { zoom: 1.04, dx: 9.0, dy: -4.0 }, Motion { zoom: 1.1, dx: 12.0, dy: -5.0 }] {
            let got = t.update(scene(m, 180));
            assert!(near(got, m), "{got:?} statt {m:?} ({} Stellen)", t.points);
        }
    }

    #[test]
    fn weiter_schwenk_mit_neuem_referenzbild_und_zurueck_zur_nullstellung() {
        let mut t = Tracker::default();
        t.update(scene(Motion::default(), 160));
        let path = (1..=20).chain((0..20).rev());
        for step in path {
            let m = Motion { zoom: 1.0, dx: step as f32 * 9.3, dy: step as f32 * 1.7 };
            let got = t.update(scene(m, 160));
            assert!((got.dx - m.dx).abs() < 3.0 && (got.dy - m.dy).abs() < 3.0, "Schritt {step}: {got:?} statt {m:?}");
        }
        assert!(near(t.pose(), Motion::default()), "kein Wegdriften: {:?}", t.pose());
    }

    #[test]
    fn einfarbige_wand_haelt_die_letzte_lage() {
        let mut t = Tracker::default();
        t.update(scene(Motion::default(), 160));
        let m = t.update(scene(Motion { zoom: 1.0, dx: 5.0, dy: 0.0 }, 160));
        let flat = Gray { w: 320, h: 180, px: vec![90; 320 * 180], bg: vec![true; 320 * 180] };
        assert_eq!((t.update(flat), t.points), (m, 0));
    }
}
