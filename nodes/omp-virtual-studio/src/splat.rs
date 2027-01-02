//! Gaussian Splats (3DGS-`.ply`) als Quelle für Studio-Ebenen (Kap. 198.1): auf der CPU einmal je Kamerastellung
//! gerechnet, nicht im Bildtakt. Nach Abstand getrennt in Hintergrund und Vordergrund.

use std::io::{BufRead, Read};
use std::sync::atomic::{AtomicUsize, Ordering};

/// Obergrenzen gegen Speicherfresser.
const MAX_SPLATS: usize = 4_000_000;
const MAX_HEADER_LINES: usize = 200;
const TILE: usize = 64;
/// Näher an der Kamera wird nicht gezeichnet (Einheiten der Szene).
const NEAR: f32 = 0.1;

#[derive(Debug)]
pub struct Splat {
    pub pos: [f32; 3],
    /// Obere Hälfte der Kovarianz: xx, xy, xz, yy, yz, zz.
    cov: [f32; 6],
    opacity: f32,
    /// Grundfarbe (Grad 0) und höhere Kugelflächenanteile je Koeffizient als RGB.
    dc: [f32; 3],
    sh: Box<[[f32; 3]]>,
}

#[derive(Debug)]
pub struct Cloud {
    pub splats: Vec<Splat>,
}

#[derive(Clone, Copy, Debug)]
pub struct Camera {
    pub eye: [f32; 3],
    pub target: [f32; 3],
    /// Oben in der Szene; Aufnahmen nach üblicher Konvention haben `[0, -1, 0]`.
    pub up: [f32; 3],
    /// Waagrechter Öffnungswinkel in Grad, bezogen auf das Bild ohne Rand.
    pub fov: f32,
}

/// RGBA8 ohne Vormultiplikation, `w`×`h` einschließlich Rand.
pub struct Picture {
    pub w: usize,
    pub h: usize,
    pub rgba: Vec<u8>,
}

impl Cloud {
    /// Liest binäres `.ply` (little endian) mit den üblichen 3DGS-Feldern.
    pub fn read_ply(mut r: impl BufRead) -> Result<Cloud, String> {
        let mut names: Vec<String> = Vec::new();
        let mut count = None;
        let mut binary = false;
        let mut in_vertex = false;
        let mut line = String::new();
        for i in 0.. {
            line.clear();
            let n = (&mut r).take(512).read_line(&mut line).map_err(|e| format!("Kopf nicht lesbar: {e}"))?;
            let words: Vec<&str> = line.split_whitespace().collect();
            if n == 0 || i > MAX_HEADER_LINES || (i == 0 && words != ["ply"]) {
                return Err("keine PLY-Datei".into());
            }
            match words.as_slice() {
                ["format", f, _] => binary = *f == "binary_little_endian",
                ["element", "vertex", n] if count.is_none() => {
                    count = n.parse::<usize>().ok();
                    in_vertex = true;
                }
                // Weitere Elemente stehen hinter den Punkten und werden nicht gelesen.
                ["element", ..] if count.is_some() => in_vertex = false,
                ["element", ..] => return Err("Punkte müssen das erste Element sein".into()),
                ["property", "float" | "float32", name] if in_vertex => names.push(name.to_string()),
                ["property", ..] if in_vertex => return Err("nur Gleitkomma-Felder (float) werden gelesen".into()),
                ["end_header"] => break,
                _ => {}
            }
        }
        let count = count.filter(|n| (1..=MAX_SPLATS).contains(n)).ok_or_else(|| format!("1 bis {MAX_SPLATS} Punkte erwartet"))?;
        if !binary {
            return Err("nur binary_little_endian wird gelesen".into());
        }
        if names.len() > 128 {
            return Err("zu viele Felder".into());
        }
        let at = |n: &str| names.iter().position(|x| x == n).ok_or_else(|| format!("Feld „{n}“ fehlt: keine Splat-Datei"));
        let pos = [at("x")?, at("y")?, at("z")?];
        let dc = [at("f_dc_0")?, at("f_dc_1")?, at("f_dc_2")?];
        let scale = [at("scale_0")?, at("scale_1")?, at("scale_2")?];
        let rot = [at("rot_0")?, at("rot_1")?, at("rot_2")?, at("rot_3")?];
        let opacity = at("opacity")?;
        let rest: Vec<usize> = (0..).map_while(|i| at(&format!("f_rest_{i}")).ok()).collect();
        // Vollständige Grade 0 bis 3 haben 0, 9, 24 oder 45 Werte.
        if ![0, 9, 24, 45].contains(&rest.len()) {
            return Err(format!("{} f_rest-Felder ergeben keinen vollständigen Grad", rest.len()));
        }
        let per = rest.len() / 3;
        let mut bytes = vec![0u8; names.len() * 4];
        let mut v = vec![0f32; names.len()];
        // Nicht nach der Angabe im Kopf vorbelegen: eine kurze Datei darf keinen großen Speicher belegen.
        let mut splats = Vec::with_capacity(count.min(1 << 16));
        for _ in 0..count {
            r.read_exact(&mut bytes).map_err(|_| "Datei ist kürzer als im Kopf angegeben".to_string())?;
            for (v, b) in v.iter_mut().zip(bytes.as_chunks::<4>().0) {
                *v = f32::from_le_bytes(*b);
            }
            if v.iter().any(|x| !x.is_finite()) {
                continue;
            }
            splats.push(Splat {
                pos: pos.map(|i| v[i]),
                cov: covariance(rot.map(|i| v[i]), scale.map(|i| v[i].min(20.0).exp())),
                opacity: 1.0 / (1.0 + (-v[opacity]).exp()),
                dc: dc.map(|i| v[i]),
                // Datei: erst alle Rot-, dann alle Grün-, dann alle Blauwerte.
                sh: (0..per).map(|k| std::array::from_fn(|c| v[rest[c * per + k]])).collect(),
            });
        }
        if splats.is_empty() {
            return Err("keine gültigen Punkte".into());
        }
        Ok(Cloud { splats })
    }

    /// Mitte (Median je Achse) und Halbmesser, der 90 % der Punkte enthält: Anhalt für die Kamera.
    pub fn extent(&self) -> ([f32; 3], f32) {
        let mid: [f32; 3] = std::array::from_fn(|k| {
            let mut v: Vec<f32> = self.splats.iter().map(|s| s.pos[k]).collect();
            let m = v.len() / 2;
            *v.select_nth_unstable_by(m, f32::total_cmp).1
        });
        let mut d: Vec<f32> = self.splats.iter().map(|s| length(sub(s.pos, mid))).collect();
        let i = d.len() * 9 / 10;
        (mid, *d.select_nth_unstable_by(i, f32::total_cmp).1)
    }

    /// Rechnet Hintergrund und Vordergrund (Punkte näher als `split` entlang der Blickrichtung). Der Hintergrund ist
    /// deckend (Lücken schwarz), der zweite Wert nennt den Anteil der kaum bedeckten Pixel. Der Vordergrund ist `None`,
    /// wenn kein Punkt davor liegt.
    pub fn render(&self, cam: &Camera, width: usize, height: usize, margin: f32, split: f32, threads: usize) -> Result<(Picture, f32, Option<Picture>), String> {
        let (w, h) = (even(width as f32 * (1.0 + margin)), even(height as f32 * (1.0 + margin)));
        if width == 0 || height == 0 || w > 8192 || h > 8192 {
            return Err("unzulässige Bildgröße".into());
        }
        if !(1.0..=150.0).contains(&cam.fov) {
            return Err("Öffnungswinkel muss zwischen 1° und 150° liegen".into());
        }
        let forward = unit(sub(cam.target, cam.eye)).ok_or("Kamera und Ziel fallen zusammen")?;
        let right = unit(cross(forward, cam.up)).ok_or("„oben“ zeigt in Blickrichtung")?;
        let basis = [right, cross(forward, right), forward];
        let focal = width as f32 * 0.5 / (cam.fov.to_radians() * 0.5).tan();
        let mut seen: Vec<Flat> = self.splats.iter().filter_map(|s| project(s, cam.eye, &basis, focal, w, h)).collect();
        seen.sort_unstable_by(|a, b| a.depth.total_cmp(&b.depth));
        let cut = seen.partition_point(|f| f.depth < split);
        let (back, cover) = rasterize(&seen[cut..], w, h, threads);
        let mut holes = 0usize;
        let mut rgba = Vec::with_capacity(w * h * 4);
        for (c, a) in back.iter().zip(&cover) {
            holes += (*a < 0.5) as usize;
            rgba.extend_from_slice(&[byte(c[0]), byte(c[1]), byte(c[2]), 255]);
        }
        let front = (cut > 0).then(|| {
            let (color, cover) = rasterize(&seen[..cut], w, h, threads);
            let mut rgba = Vec::with_capacity(w * h * 4);
            for (c, a) in color.iter().zip(&cover) {
                let n = if *a > 1e-4 { 1.0 / a } else { 0.0 };
                rgba.extend_from_slice(&[byte(c[0] * n), byte(c[1] * n), byte(c[2] * n), byte(*a)]);
            }
            Picture { w, h, rgba }
        });
        Ok((Picture { w, h, rgba }, holes as f32 / (w * h) as f32, front))
    }
}

/// Ein auf das Bild abgebildeter Splat.
struct Flat {
    depth: f32,
    x: f32,
    y: f32,
    /// Inverse der 2D-Kovarianz: xx, xy, yy.
    inv: [f32; 3],
    /// Halbe Breite und Höhe des umschließenden Rechtecks (3 Sigma).
    rx: f32,
    ry: f32,
    opacity: f32,
    color: [f32; 3],
}

fn project(s: &Splat, eye: [f32; 3], basis: &[[f32; 3]; 3], focal: f32, w: usize, h: usize) -> Option<Flat> {
    let rel = sub(s.pos, eye);
    let [x, y, z] = basis.map(|b| dot(b, rel));
    if z < NEAR || s.opacity < 1.0 / 255.0 {
        return None;
    }
    // Zeilen der Ableitung Bild ← Welt.
    let k = focal / z;
    let ju: [f32; 3] = std::array::from_fn(|i| k * (basis[0][i] - x / z * basis[2][i]));
    let jv: [f32; 3] = std::array::from_fn(|i| k * (basis[1][i] - y / z * basis[2][i]));
    let c = &s.cov;
    let mul = |v: [f32; 3]| [c[0] * v[0] + c[1] * v[1] + c[2] * v[2], c[1] * v[0] + c[3] * v[1] + c[4] * v[2], c[2] * v[0] + c[4] * v[1] + c[5] * v[2]];
    // Der Zuschlag hält sehr kleine Splats mindestens etwa ein Pixel groß (gegen Flimmern).
    let (a, b, d) = (dot(ju, mul(ju)) + 0.3, dot(ju, mul(jv)), dot(jv, mul(jv)) + 0.3);
    let det = a * d - b * b;
    let (px, py) = (w as f32 * 0.5 + k * x, h as f32 * 0.5 + k * y);
    let (rx, ry) = (3.0 * a.sqrt(), 3.0 * d.sqrt());
    let visible = det > 0.0 && px + rx > 0.0 && py + ry > 0.0 && px - rx < w as f32 && py - ry < h as f32;
    // Splats, die das halbe Bild überdecken, stammen aus fehlerhaften Rändern der Aufnahme.
    (visible && rx < w as f32 && ry < h as f32).then(|| Flat {
        depth: z,
        x: px,
        y: py,
        inv: [d / det, -b / det, a / det],
        rx,
        ry,
        opacity: s.opacity,
        color: color(s, unit(rel).unwrap_or(basis[2])),
    })
}

/// Farbe eines Splats aus Blickrichtung `d` (Kugelflächenfunktionen bis Grad 3).
fn color(s: &Splat, d: [f32; 3]) -> [f32; 3] {
    let [x, y, z] = d;
    let basis = [
        -0.488_602_5 * y,
        0.488_602_5 * z,
        -0.488_602_5 * x,
        1.092_548_4 * x * y,
        -1.092_548_4 * y * z,
        0.315_391_57 * (2.0 * z * z - x * x - y * y),
        -1.092_548_4 * x * z,
        0.546_274_2 * (x * x - y * y),
        -0.590_043_6 * y * (3.0 * x * x - y * y),
        2.890_611_4 * x * y * z,
        -0.457_045_8 * y * (4.0 * z * z - x * x - y * y),
        0.373_176_34 * z * (2.0 * z * z - 3.0 * x * x - 3.0 * y * y),
        -0.457_045_8 * x * (4.0 * z * z - x * x - y * y),
        1.445_305_7 * z * (x * x - y * y),
        -0.590_043_6 * x * (x * x - 3.0 * y * y),
    ];
    std::array::from_fn(|c| (0.5 + 0.282_094_8 * s.dc[c] + s.sh.iter().zip(&basis).map(|(k, b)| k[c] * b).sum::<f32>()).clamp(0.0, 1.0))
}

/// Von vorn nach hinten gemischt; Ergebnis je Pixel: vormultiplizierte Farbe und Deckung.
fn rasterize(splats: &[Flat], w: usize, h: usize, threads: usize) -> (Vec<[f32; 3]>, Vec<f32>) {
    let (tw, th) = (w.div_ceil(TILE), h.div_ceil(TILE));
    let mut bins = vec![Vec::new(); tw * th];
    for (i, f) in splats.iter().enumerate() {
        let span = |c: f32, r: f32, n: usize| (((c - r).max(0.0) as usize) / TILE, (((c + r).max(0.0) as usize) / TILE).min(n - 1));
        let ((x0, x1), (y0, y1)) = (span(f.x, f.rx, tw), span(f.y, f.ry, th));
        for ty in y0..=y1 {
            for tx in x0..=x1 {
                bins[ty * tw + tx].push(i as u32);
            }
        }
    }
    let next = AtomicUsize::new(0);
    let tiles: Vec<(usize, Vec<[f32; 4]>)> = std::thread::scope(|s| {
        let workers: Vec<_> = (0..threads.max(1))
            .map(|_| {
                s.spawn(|| {
                    let mut done = Vec::new();
                    loop {
                        let i = next.fetch_add(1, Ordering::Relaxed);
                        let Some(list) = bins.get(i) else { return done };
                        done.push((i, tile(splats, list, i % tw * TILE, i / tw * TILE, w, h)));
                    }
                })
            })
            .collect();
        workers.into_iter().flat_map(|t| t.join().expect("Rechen-Thread")).collect()
    });
    let (mut color, mut cover) = (vec![[0.0; 3]; w * h], vec![0.0; w * h]);
    for (i, t) in tiles {
        let (ox, oy) = (i % tw * TILE, i / tw * TILE);
        for y in oy..(oy + TILE).min(h) {
            for x in ox..(ox + TILE).min(w) {
                let [r, g, b, a] = t[(y - oy) * TILE + x - ox];
                color[y * w + x] = [r, g, b];
                cover[y * w + x] = a;
            }
        }
    }
    (color, cover)
}

fn tile(splats: &[Flat], list: &[u32], ox: usize, oy: usize, w: usize, h: usize) -> Vec<[f32; 4]> {
    let mut out = vec![[0.0f32; 4]; TILE * TILE];
    for &i in list {
        let f = &splats[i as usize];
        let x0 = ((f.x - f.rx).max(0.0) as usize).max(ox);
        let x1 = ((f.x + f.rx).max(0.0) as usize + 1).min(ox + TILE).min(w);
        let y0 = ((f.y - f.ry).max(0.0) as usize).max(oy);
        let y1 = ((f.y + f.ry).max(0.0) as usize + 1).min(oy + TILE).min(h);
        for y in y0..y1 {
            let dy = y as f32 + 0.5 - f.y;
            for x in x0..x1 {
                let p = &mut out[(y - oy) * TILE + x - ox];
                if p[3] > 0.996 {
                    continue;
                }
                let dx = x as f32 + 0.5 - f.x;
                let q = f.inv[0] * dx * dx + 2.0 * f.inv[1] * dx * dy + f.inv[2] * dy * dy;
                if q > 9.0 {
                    continue;
                }
                let a = f.opacity * (-0.5 * q).exp() * (1.0 - p[3]);
                for c in 0..3 {
                    p[c] += a * f.color[c];
                }
                p[3] += a;
            }
        }
    }
    out
}

/// Kovarianz aus Drehung (w, x, y, z) und Halbachsen.
fn covariance(q: [f32; 4], s: [f32; 3]) -> [f32; 6] {
    let n = q.iter().map(|v| v * v).sum::<f32>().sqrt();
    let [w, x, y, z] = if n > 1e-9 { q.map(|v| v / n) } else { [1.0, 0.0, 0.0, 0.0] };
    let m = [
        [1.0 - 2.0 * (y * y + z * z), 2.0 * (x * y - w * z), 2.0 * (x * z + w * y)],
        [2.0 * (x * y + w * z), 1.0 - 2.0 * (x * x + z * z), 2.0 * (y * z - w * x)],
        [2.0 * (x * z - w * y), 2.0 * (y * z + w * x), 1.0 - 2.0 * (x * x + y * y)],
    ];
    let c = |i: usize, j: usize| (0..3).map(|k| m[i][k] * m[j][k] * s[k] * s[k]).sum();
    [c(0, 0), c(0, 1), c(0, 2), c(1, 1), c(1, 2), c(2, 2)]
}

fn even(v: f32) -> usize {
    (v / 2.0).round() as usize * 2
}
fn byte(v: f32) -> u8 {
    (v.clamp(0.0, 1.0) * 255.0 + 0.5) as u8
}
fn sub(a: [f32; 3], b: [f32; 3]) -> [f32; 3] {
    std::array::from_fn(|i| a[i] - b[i])
}
fn dot(a: [f32; 3], b: [f32; 3]) -> f32 {
    a[0] * b[0] + a[1] * b[1] + a[2] * b[2]
}
fn cross(a: [f32; 3], b: [f32; 3]) -> [f32; 3] {
    [a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]]
}
fn length(a: [f32; 3]) -> f32 {
    dot(a, a).sqrt()
}
fn unit(a: [f32; 3]) -> Option<[f32; 3]> {
    let n = length(a);
    (n > 1e-6 && n.is_finite()).then(|| a.map(|v| v / n))
}

#[cfg(test)]
mod tests {
    use super::*;

    const FIELDS: [&str; 14] = ["x", "y", "z", "f_dc_0", "f_dc_1", "f_dc_2", "opacity", "scale_0", "scale_1", "scale_2", "rot_0", "rot_1", "rot_2", "rot_3"];

    /// Runde, deckende Splats: (Ort, Größe, Farbe).
    fn ply(points: &[([f32; 3], f32, [f32; 3])]) -> Vec<u8> {
        let mut out = format!("ply\nformat binary_little_endian 1.0\nelement vertex {}\n", points.len());
        for f in FIELDS {
            out += &format!("property float {f}\n");
        }
        let mut out = (out + "end_header\n").into_bytes();
        for (p, size, rgb) in points {
            let dc = rgb.map(|c| (c - 0.5) / 0.282_094_8);
            let l = size.ln();
            for v in [p[0], p[1], p[2], dc[0], dc[1], dc[2], 10.0, l, l, l, 1.0, 0.0, 0.0, 0.0] {
                out.extend_from_slice(&v.to_le_bytes());
            }
        }
        out
    }

    const CAM: Camera = Camera { eye: [0.0; 3], target: [0.0, 0.0, 1.0], up: [0.0, -1.0, 0.0], fov: 90.0 };

    #[test]
    fn places_and_splits_by_depth() {
        // Links hinten rot, rechts vorn grün, unten (y nach unten positiv) blau.
        let data = ply(&[([-1.0, 0.0, 4.0], 0.2, [1.0, 0.0, 0.0]), ([0.5, 0.0, 2.0], 0.1, [0.0, 1.0, 0.0]), ([0.0, 1.0, 4.0], 0.2, [0.0, 0.0, 1.0])]);
        let cloud = Cloud::read_ply(data.as_slice()).unwrap();
        let (back, holes, front) = cloud.render(&CAM, 160, 90, 0.2, 3.0, 2).unwrap();
        let front = front.unwrap();
        assert_eq!((back.w, back.h), (192, 108));
        let px = |p: &Picture, x: usize, y: usize| p.rgba[(y * p.w + x) * 4..][..4].to_vec();
        // Brennweite 80: x = 96 + 80·X/Z, y = 54 + 80·Y/Z.
        assert!(px(&back, 76, 54)[0] > 200 && px(&back, 76, 54)[1] < 30);
        assert!(px(&back, 96, 74)[2] > 200);
        assert!(px(&front, 116, 54)[1] > 200 && px(&front, 116, 54)[3] > 200);
        assert_eq!(px(&front, 76, 54)[3], 0);
        assert_eq!(px(&back, 116, 54)[..3], [0, 0, 0]);
        assert!(holes > 0.5);
        assert!(cloud.render(&CAM, 160, 90, 0.2, 0.0, 1).unwrap().2.is_none());
    }

    #[test]
    fn nearer_splat_covers_farther() {
        let data = ply(&[([0.0, 0.0, 5.0], 0.5, [1.0, 0.0, 0.0]), ([0.0, 0.0, 3.0], 0.5, [0.0, 1.0, 0.0])]);
        let (back, _, _) = Cloud::read_ply(data.as_slice()).unwrap().render(&CAM, 64, 64, 0.0, 0.0, 1).unwrap();
        let mid = &back.rgba[(32 * 64 + 32) * 4..][..3];
        assert!(mid[1] > 240 && mid[0] < 20, "{mid:?}");
    }

    #[test]
    fn rejects_broken_files() {
        let good = ply(&[([0.0, 0.0, 1.0], 0.1, [1.0; 3])]);
        assert!(Cloud::read_ply(&good[..good.len() - 1]).unwrap_err().contains("kürzer"));
        assert!(Cloud::read_ply(&b"solid x\n"[..]).is_err());
        let huge = b"ply\nformat binary_little_endian 1.0\nelement vertex 999999999\nend_header\n";
        assert!(Cloud::read_ply(&huge[..]).unwrap_err().contains("Punkte"));
        let mesh = b"ply\nformat binary_little_endian 1.0\nelement vertex 1\nproperty float x\nproperty float y\nproperty float z\nend_header\n";
        assert!(Cloud::read_ply(&mesh[..]).unwrap_err().contains("keine Splat-Datei"));
    }
}
