//! Bilder für die Ebenen: Dateien aus dem Medienordner (PNG, JPEG über GStreamer) und eingebaute, gerechnete Bilder.

use std::path::{Component, Path, PathBuf};

use gst::prelude::*;
use gstreamer as gst;
use gstreamer_app as gst_app;

use crate::scene::{Layer, Rgba};
use crate::screen::{self, SCREENS, Screen, Spec};

/// Eingebaute Bilder: Name → wofür gedacht.
pub const BUILTIN_BACK: [&str; 4] = ["builtin:skyline", "builtin:neutral", "builtin:grid", "builtin:screens"];
pub const BUILTIN_MIDDLE: [&str; 1] = ["builtin:window"];
pub const BUILTIN_FRONT: [&str; 1] = ["builtin:desk"];

const EXTENSIONS: [&str; 3] = ["png", "jpg", "jpeg"];
/// Größte angenommene Bilddatei und Kantenlänge (Schutz vor Speicherfressern).
const MAX_FILE: u64 = 64 << 20;
const MAX_EDGE: i32 = 16384;

/// Bilddateien im Medienordner (bis drei Ebenen tief, höchstens 500), Pfade relativ zum Ordner.
pub fn list(dir: &Path) -> Vec<String> {
    fn walk(root: &Path, dir: &Path, depth: usize, out: &mut Vec<String>) {
        let Ok(entries) = std::fs::read_dir(dir) else { return };
        for e in entries.flatten() {
            let (p, Ok(t)) = (e.path(), e.file_type()) else { continue };
            if e.file_name().to_string_lossy().starts_with('.') || out.len() >= 500 {
                continue;
            }
            if t.is_dir() && depth < 3 {
                walk(root, &p, depth + 1, out);
            } else if t.is_file() && is_image(&p) && let Ok(r) = p.strip_prefix(root) {
                out.push(r.to_string_lossy().into_owned());
            }
        }
    }
    let mut out = Vec::new();
    walk(dir, dir, 0, &mut out);
    out.sort();
    out
}

fn is_image(p: &Path) -> bool {
    p.extension().and_then(|e| e.to_str()).is_some_and(|e| EXTENSIONS.contains(&e.to_ascii_lowercase().as_str()))
}

/// Änderungszeit und Größe einer Bilddatei; `None` bei eingebauten, unzulässigen und fehlenden Bildern.
pub type Stamp = Option<(std::time::SystemTime, u64)>;

pub fn stamp(dir: &Path, name: &str) -> Stamp {
    let m = std::fs::metadata(resolve(dir, name).ok()?).ok()?;
    Some((m.modified().ok()?, m.len()))
}

/// Nur relative Pfade innerhalb des Medienordners (auch nach Auflösen von Verweisen).
pub fn resolve(dir: &Path, name: &str) -> Result<PathBuf, String> {
    let rel = Path::new(name);
    if !is_image(rel) || rel.components().any(|c| !matches!(c, Component::Normal(_))) {
        return Err(format!("„{name}“ ist kein zulässiger Bildname (PNG oder JPEG aus dem Medienordner)"));
    }
    let (root, path) = (dir.canonicalize(), dir.join(rel).canonicalize());
    match (root, path) {
        (Ok(r), Ok(p)) if p.starts_with(&r) => Ok(p),
        (Ok(_), Ok(_)) => Err(format!("„{name}“ liegt außerhalb des Medienordners")),
        _ => Err(format!("Bild „{name}“ fehlt im Medienordner")),
    }
}

/// Lädt eine Ebene, die das Bild `w`×`h` samt Rand `margin` (Bruchteil) füllt. `alpha`: Transparenz der Datei verwenden.
/// `blur` 0…1 zeichnet weich (Schärfentiefe), einmalig beim Laden.
pub fn load(dir: &Path, name: &str, w: usize, h: usize, margin: f32, alpha: bool, blur: f32) -> Result<Layer, String> {
    load_with_screens(dir, name, w, h, margin, alpha, blur, &Default::default()).map(|(l, _)| l)
}

/// Wie [`load`], sucht dabei im noch scharfen Bild die Monitorflächen ([`crate::screen`]) und schaltet sie dunkel.
#[allow(clippy::too_many_arguments)]
pub fn load_with_screens(
    dir: &Path,
    name: &str,
    w: usize,
    h: usize,
    margin: f32,
    alpha: bool,
    blur: f32,
    specs: &[Option<Spec>; SCREENS],
) -> Result<(Layer, [Option<Screen>; SCREENS]), String> {
    let (lw, lh) = (((w as f32 * (1.0 + margin)) as usize).next_multiple_of(2), (h as f32 * (1.0 + margin)) as usize);
    let mut px: Vec<Rgba> = if let Some(b) = name.strip_prefix("builtin:") {
        builtin(b, lw, lh)?
    } else {
        decode(&resolve(dir, name)?, lw, lh)?
    };
    let r = (blur.clamp(0.0, 1.0) * w as f32 / 60.0).round() as usize;
    let screens = screen::prepare(&mut px, lw, lh, specs, r);
    if r > 0 {
        // Dreimal Kasten ≈ Gauß. Die Farben sind dabei mit der Deckkraft gewichtet, sonst entstünden dunkle Säume.
        px.iter_mut().for_each(|p| (0..3).for_each(|c| p[c] *= p[3]));
        for _ in 0..3 {
            px = blur_transpose(&px, lw, lh, r);
            px = blur_transpose(&px, lh, lw, r);
        }
        px.iter_mut().for_each(|p| (0..3).for_each(|c| p[c] /= p[3].max(1e-4)));
    }
    Ok((Layer::from_fn(lw, lh, alpha, |x, y| px[y * lw + x]), screens))
}

/// Kastenfilter waagerecht; das Ergebnis liegt gestürzt (h×w), zweimal angewandt ist es wieder aufrecht.
fn blur_transpose(p: &[Rgba], w: usize, h: usize, r: usize) -> Vec<Rgba> {
    let mut out = vec![[0f32; 4]; w * h];
    let n = 1.0 / (2 * r + 1) as f32;
    for y in 0..h {
        let line = &p[y * w..][..w];
        let at = |x: isize| line[x.clamp(0, w as isize - 1) as usize];
        let mut s = [0f32; 4];
        for x in -(r as isize)..=r as isize {
            (0..4).for_each(|c| s[c] += at(x)[c]);
        }
        for x in 0..w {
            out[x * h + y] = s.map(|v| v * n);
            let (add, sub) = (at((x + r + 1) as isize), at(x as isize - r as isize));
            (0..4).for_each(|c| s[c] += add[c] - sub[c]);
        }
    }
    out
}

fn decode(path: &Path, w: usize, h: usize) -> Result<Vec<Rgba>, String> {
    let size = std::fs::metadata(path).map_err(|e| e.to_string())?.len();
    if size > MAX_FILE {
        return Err("Bilddatei größer als 64 MB".into());
    }
    gst::init().map_err(|e| e.to_string())?;
    let png = path.extension().is_some_and(|e| e.eq_ignore_ascii_case("png"));
    let make = |n: &str| gst::ElementFactory::make(n).build().map_err(|_| format!("GStreamer-Element {n} fehlt"));
    let pipeline = gst::Pipeline::new();
    let src = make("filesrc")?;
    src.set_property("location", path.to_str().ok_or("Dateiname nicht lesbar")?);
    let (dec, convert, sink) = (make(if png { "pngdec" } else { "jpegdec" })?, make("videoconvert")?, make("appsink")?);
    let sink: gst_app::AppSink = sink.dynamic_cast().map_err(|_| "appsink")?;
    sink.set_caps(Some(&gst::Caps::builder("video/x-raw").field("format", "RGBA").build()));
    sink.set_sync(false);
    let end: &gst::Element = sink.upcast_ref();
    pipeline.add_many([&src, &dec, &convert, end]).map_err(|e| e.to_string())?;
    gst::Element::link_many([&src, &dec, &convert, end]).map_err(|e| e.to_string())?;
    struct Stop(gst::Pipeline);
    impl Drop for Stop {
        fn drop(&mut self) {
            let _ = self.0.set_state(gst::State::Null);
        }
    }
    let _stop = Stop(pipeline.clone());
    pipeline.set_state(gst::State::Playing).map_err(|e| e.to_string())?;
    let sample = sink.try_pull_sample(gst::ClockTime::from_seconds(20)).ok_or("Bilddatei nicht lesbar")?;
    let s = sample.caps().and_then(|c| c.structure(0).map(|s| (s.get::<i32>("width"), s.get::<i32>("height"))));
    let Some((Ok(iw), Ok(ih))) = s else { return Err("Bildgröße unbekannt".into()) };
    if !(1..=MAX_EDGE).contains(&iw) || !(1..=MAX_EDGE).contains(&ih) {
        return Err(format!("Bildgröße {iw}×{ih} nicht unterstützt"));
    }
    let map = sample.buffer().ok_or("leeres Bild")?.map_readable().map_err(|e| e.to_string())?;
    let (iw, ih) = (iw as usize, ih as usize);
    if map.len() < iw * ih * 4 {
        return Err("Bilddatei unvollständig".into());
    }
    Ok(cover(map.as_slice(), iw, ih, w, h))
}

/// Skaliert formatfüllend (Seitenverhältnis bleibt, Überstand wird beidseitig beschnitten); verkleinert mit Flächenmittel.
fn cover(p: &[u8], iw: usize, ih: usize, w: usize, h: usize) -> Vec<Rgba> {
    let scale = (iw as f32 / w as f32).min(ih as f32 / h as f32);
    let (ox, oy) = ((iw as f32 - w as f32 * scale) * 0.5, (ih as f32 - h as f32 * scale) * 0.5);
    let n = scale.ceil().clamp(1.0, 8.0) as usize;
    let at = |x: usize, y: usize| {
        let i = (y.min(ih - 1) * iw + x.min(iw - 1)) * 4;
        let a = p[i + 3] as f32 / 255.0;
        [p[i] as f32 / 255.0 * a, p[i + 1] as f32 / 255.0 * a, p[i + 2] as f32 / 255.0 * a, a]
    };
    let mut out = Vec::with_capacity(w * h);
    for y in 0..h {
        for x in 0..w {
            let mut s = [0f32; 4];
            for k in 0..n * n {
                let fx = (ox + (x as f32 + ((k % n) as f32 + 0.5) / n as f32) * scale - 0.5).max(0.0);
                let fy = (oy + (y as f32 + ((k / n) as f32 + 0.5) / n as f32) * scale - 0.5).max(0.0);
                let (x0, y0, tx, ty) = (fx as usize, fy as usize, fx.fract(), fy.fract());
                let (a, b, c, d) = (at(x0, y0), at(x0 + 1, y0), at(x0, y0 + 1), at(x0 + 1, y0 + 1));
                for i in 0..4 {
                    s[i] += (a[i] * (1.0 - tx) + b[i] * tx) * (1.0 - ty) + (c[i] * (1.0 - tx) + d[i] * tx) * ty;
                }
            }
            let a = s[3] / (n * n) as f32;
            let c = |i: usize| if s[3] > 1e-4 { s[i] / s[3] } else { 0.0 };
            out.push([c(0), c(1), c(2), a]);
        }
    }
    out
}

fn mix(a: Rgba, b: Rgba, t: f32) -> Rgba {
    let t = t.clamp(0.0, 1.0);
    std::array::from_fn(|i| a[i] + (b[i] - a[i]) * t)
}
fn smooth(a: f32, b: f32, x: f32) -> f32 {
    let t = ((x - a) / (b - a)).clamp(0.0, 1.0);
    t * t * (3.0 - 2.0 * t)
}
fn hash(x: i32, y: i32) -> f32 {
    let h = (x as u32).wrapping_mul(0x9e37_79b1) ^ (y as u32).wrapping_mul(0x85eb_ca77);
    let h = (h ^ h >> 15).wrapping_mul(0x2c1b_3c6d);
    ((h ^ h >> 13) & 0xffff) as f32 / 65535.0
}

/// Gerechnete Bilder (keine Bildrechte Dritter). `u` 0…1 über die Breite, `v` 0…1 über die Höhe, je Pixel 2×2 Proben.
fn builtin(name: &str, w: usize, h: usize) -> Result<Vec<Rgba>, String> {
    let f: fn(f32, f32) -> Rgba = match name {
        "skyline" => skyline,
        "neutral" => neutral,
        "grid" => grid,
        "screens" => screens,
        "window" => window,
        "desk" => desk,
        _ => return Err(format!("Eingebautes Bild „{name}“ gibt es nicht")),
    };
    Ok((0..w * h)
        .map(|i| {
            let mut s = [0f32; 4];
            for k in 0..4 {
                let u = ((i % w) as f32 + 0.25 + 0.5 * (k % 2) as f32) / w as f32;
                let v = ((i / w) as f32 + 0.25 + 0.5 * (k / 2) as f32) / h as f32;
                let c = f(u, v);
                (0..3).for_each(|n| s[n] += c[n] * c[3]);
                s[3] += c[3];
            }
            let a = s[3].max(1e-4);
            // Ein Hauch Rauschen gegen sichtbare Stufen in den Verläufen.
            let d = (hash((i % w) as i32, (i / w) as i32) - 0.5) / 600.0;
            [s[0] / a + d, s[1] / a + d, s[2] / a + d, s[3] / 4.0]
        })
        .collect())
}

/// Abendhimmel mit Stadtsilhouette in drei Entfernungen.
fn skyline(u: f32, v: f32) -> Rgba {
    let sky = mix([0.05, 0.09, 0.22, 1.0], [0.86, 0.52, 0.36, 1.0], smooth(0.05, 0.72, v).powf(1.4));
    let mut c = mix(sky, [0.98, 0.78, 0.55, 1.0], 0.5 * (-((u - 0.68) * 5.0).powi(2) - ((v - 0.62) * 7.0).powi(2)).exp());
    for (n, (count, base, height, dark)) in [(46.0, 0.60, 0.16, 0.55), (30.0, 0.66, 0.26, 0.75), (19.0, 0.74, 0.36, 0.92)].into_iter().enumerate() {
        let x = u * count;
        let id = x.floor() as i32;
        let top = base - height * hash(id, n as i32 * 31 + 7).powi(2);
        if v > top && x.fract() > 0.04 {
            c = mix(c, [0.045, 0.06, 0.12, 1.0], dark);
            // erleuchtete Fenster
            let (wx, wy) = (x.fract() * 9.0, (v - top) * 110.0);
            if wx.fract() > 0.45 && wy.fract() > 0.5 && hash(id * 97 + wx as i32, wy as i32 + n as i32 * 991) > 0.72 {
                c = mix(c, [1.0, 0.82, 0.5, 1.0], 0.25 + 0.2 * n as f32);
            }
        }
    }
    c
}

/// Ruhige Wand mit Lichtschein und Boden.
fn neutral(u: f32, v: f32) -> Rgba {
    let glow = (-((u - 0.5) * 2.2).powi(2) - ((v - 0.40) * 2.4).powi(2)).exp();
    let wall = mix([0.09, 0.11, 0.15, 1.0], [0.40, 0.46, 0.55, 1.0], glow);
    let floor = mix(mix([0.14, 0.16, 0.20, 1.0], wall, 0.4), [0.05, 0.06, 0.08, 1.0], (v - 0.74) * 2.6);
    mix(wall, floor, smooth(0.735, 0.745, v))
}

/// Raster zum Einmessen von Schwenk, Zoom und Fahrt: 16×9 Felder, Mitte rot.
fn grid(u: f32, v: f32) -> Rgba {
    let (x, y) = (u * 16.0, v * 9.0);
    let line = |p: f32, w: f32| (p - p.round()).abs() < w;
    if (line(x, 0.03) && (x - 8.0).abs() < 0.5) || (line(y - 0.5, 0.03) && (y - 4.5).abs() < 0.5) {
        [0.85, 0.15, 0.12, 1.0]
    } else if line(x, 0.02) || line(y, 0.02) {
        [0.85, 0.85, 0.85, 1.0]
    } else if (x as i32 + y as i32) % 2 == 0 {
        [0.22, 0.24, 0.28, 1.0]
    } else {
        [0.30, 0.32, 0.36, 1.0]
    }
}

/// Ruhige Studiowand mit einem grünen Monitor (rechts, schräg) und einer blauen Rückprojektion (links).
fn screens(u: f32, v: f32) -> Rgba {
    let inside = |q: [[f32; 2]; 4]| {
        (0..4).all(|i| {
            let (a, b) = (q[i], q[(i + 1) % 4]);
            (b[0] - a[0]) * (v - a[1]) - (b[1] - a[1]) * (u - a[0]) >= 0.0
        })
    };
    if inside([[0.62, 0.20], [0.86, 0.17], [0.86, 0.50], [0.62, 0.47]]) {
        [0.0, 0.72, 0.16, 1.0]
    } else if inside([[0.608, 0.185], [0.872, 0.152], [0.872, 0.518], [0.608, 0.485]]) {
        [0.02, 0.02, 0.025, 1.0]
    } else if inside([[0.14, 0.24], [0.34, 0.24], [0.34, 0.52], [0.14, 0.52]]) {
        [0.04, 0.12, 0.80, 1.0]
    } else {
        neutral(u, v)
    }
}

/// Studiowand mit drei Fensterfeldern (durchsichtig), Lichtleisten und Boden.
fn window(u: f32, v: f32) -> Rgba {
    let wall = {
        let base = mix([0.16, 0.18, 0.22, 1.0], [0.075, 0.085, 0.11, 1.0], (v * 1.3).min(1.0));
        // senkrechte Holzlamellen links und rechts
        let slat = ((u * 90.0).fract() - 0.5).abs();
        if !(0.13..=0.87).contains(&u) { mix([0.34, 0.22, 0.14, 1.0], [0.12, 0.07, 0.045, 1.0], smooth(0.28, 0.46, slat)) } else { base }
    };
    let strip = |x: f32| (-((u - x) * 260.0).powi(2)).exp() + 0.22 * (-((u - x) * 34.0).powi(2)).exp();
    let light = (strip(0.13) + strip(0.87)).min(1.0) * smooth(0.80, 0.74, v);
    if v > 0.78 {
        // Boden: dunkler Lack, spiegelt Fenster und Leisten gedämpft
        let r = 1.56 - v;
        let mut c = mix([0.10, 0.11, 0.14, 1.0], [0.035, 0.04, 0.055, 1.0], (v - 0.78) * 4.5);
        if (0.18..0.82).contains(&u) && ((u - 0.18) / 0.64 * 3.0).fract() > 0.03 {
            c = mix(c, [0.55, 0.42, 0.36, 1.0], 0.35 * smooth(0.55, 0.78, r));
        }
        c = mix(c, [0.55, 0.75, 1.0, 1.0], 0.45 * (strip(0.13) + strip(0.87)).min(1.0) * smooth(1.0, 0.78, v));
        return c;
    }
    let pane = (u - 0.18) / 0.64 * 3.0;
    if (0.0..3.0).contains(&pane) && (0.14..0.66).contains(&v) && (0.035..0.965).contains(&pane.fract()) {
        // Glas: fast durchsichtig, leichter Schimmer schräg darüber
        let shine = smooth(0.06, 0.0, ((u + v * 0.35) * 2.2).fract() - 0.1);
        return [0.8, 0.88, 1.0, 0.03 + 0.05 * shine];
    }
    mix(wall, [0.62, 0.80, 1.0, 1.0], light)
}

/// Tischkante vor der Person.
fn desk(u: f32, v: f32) -> Rgba {
    let top = 0.86 + 0.05 * ((u - 0.5) * 2.0).powi(2);
    if v < top || !(0.08..=0.92).contains(&u) {
        return [0.0; 4];
    }
    let d = v - top;
    if d < 0.03 {
        mix([0.62, 0.66, 0.72, 1.0], [0.36, 0.39, 0.45, 1.0], d / 0.03)
    } else if d < 0.036 {
        [0.55, 0.78, 1.0, 1.0]
    } else {
        mix([0.15, 0.17, 0.21, 1.0], [0.05, 0.06, 0.08, 1.0], (d - 0.036) * 9.0)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn nur_bilder_innerhalb_des_medienordners() {
        let dir = std::env::temp_dir().join(format!("omp-studio-test-{}", std::process::id()));
        std::fs::create_dir_all(dir.join("a")).unwrap();
        std::fs::write(dir.join("a/b.png"), b"x").unwrap();
        std::fs::write(dir.join("a/c.txt"), b"x").unwrap();
        assert_eq!(list(&dir), ["a/b.png"]);
        assert!(resolve(&dir, "a/b.png").is_ok());
        let first = stamp(&dir, "a/b.png");
        std::fs::write(dir.join("a/b.png"), b"xy").unwrap();
        assert!(first.is_some() && stamp(&dir, "a/b.png") != first, "überschrieben");
        assert!(stamp(&dir, "fehlt.png").is_none() && stamp(&dir, "builtin:grid").is_none());
        for bad in ["../b.png", "/etc/x.png", "a/c.txt", "a/../../x.png", "fehlt.png", ""] {
            assert!(resolve(&dir, bad).is_err(), "{bad}");
        }
        assert!(load(&dir, "a/b.png", 64, 36, 0.1, false, 0.0).is_err(), "kein echtes Bild");
        std::fs::remove_dir_all(&dir).unwrap();
    }

    #[test]
    fn eingebaute_bilder_und_deckkraft() {
        let dir = Path::new(".");
        for n in BUILTIN_BACK {
            let l = load(dir, n, 160, 90, 0.15, false, 0.2).unwrap();
            assert!(l.a.is_none() && l.w == 184 && l.h == 103);
        }
        let win = load(dir, BUILTIN_MIDDLE[0], 160, 90, 0.0, true, 0.0).unwrap();
        let a = win.a.as_ref().unwrap();
        assert!(a[40 * 160 + 80] < 40 && a[5 * 160 + 80] == 256);
        assert!(load(dir, "builtin:nichts", 64, 36, 0.0, false, 0.0).is_err());
    }

    #[test]
    fn formatfuellend_ohne_verzerrung() {
        // 40×10, linke Hälfte rot, rechte blau → auf 10×10: Mitte des Bildes, Grenze in der Mitte.
        let p: Vec<u8> = (0..400).flat_map(|i| if i % 40 < 20 { [255, 0, 0, 255] } else { [0, 0, 255, 255] }).collect();
        let o = cover(&p, 40, 10, 10, 10);
        assert!(o[50][0] > 0.99 && o[59][2] > 0.99);
    }
}
