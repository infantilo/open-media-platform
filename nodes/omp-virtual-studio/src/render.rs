//! Ein Bild von `v210` nach `v210`: Matte → Hintergrund → Zusammensetzen → Vordergrund, zeilenweise, je Thread ein waagrechter Streifen.

use std::sync::Arc;

use omp_mediaio::v210::stride;

use crate::key::{self, KeyColor, KeyConst, KeyParams, Matte, PLATE_H, PLATE_W, Plate, Scratch};
use crate::person::Person;
use crate::rows::{Row, pack, unpack};
use crate::scene::{Compositor, Layer, Pen, Placed, Pose, lerp_rows, sample_row};
use crate::screen::{Picture, SCREENS, Screen};
use crate::settings::Settings;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Mode {
    /// Quelle unverändert durchreichen.
    Bypass,
    Chroma,
    Person,
}

/// Alles, was das Aussehen bestimmt (ein unveränderlicher Stand je Bild).
#[derive(Clone)]
pub struct Look {
    pub mode: Mode,
    pub key: KeyParams,
    pub plate: Option<Arc<Plate>>,
    /// Matte in voller statt halber Zeilenzahl.
    pub fine: bool,
    /// Glättungsdurchgänge der Matte.
    pub smooth: u32,
    /// Nutzfeld: links, rechts, oben, unten (Bruchteile); außerhalb ist immer Hintergrund.
    pub crop: [f32; 4],
    pub person_every: u32,
    pub person_softness: f32,
    pub person_shrink: f32,
    /// Weichgezeichnetes Livebild (0…1) statt der Bildebenen.
    pub live_blur: Option<f32>,
    pub back: Option<Placed>,
    pub middle: Option<Placed>,
    pub front: Option<Placed>,
    /// Monitorflächen im Hintergrundbild.
    pub screens: [Option<Arc<Screen>>; SCREENS],
    /// Ändert sich, sobald eine Ebene getauscht oder versetzt wurde.
    pub version: u64,
}

impl Default for Look {
    fn default() -> Self {
        Look {
            mode: Mode::Chroma,
            key: KeyParams::default(),
            plate: None,
            fine: false,
            smooth: 1,
            crop: [0.0; 4],
            person_every: 1,
            person_softness: 0.5,
            person_shrink: 0.3,
            live_blur: None,
            back: None,
            middle: None,
            front: None,
            screens: Default::default(),
            version: 0,
        }
    }
}

/// Holt eine Ebene: (Bildname, mit Deckkraft, Weichzeichnung 0…1).
pub type LayerSource<'a> = &'a mut dyn FnMut(&str, bool, f32) -> Option<Arc<Layer>>;

/// Name des Hintergrunds „weichgezeichnetes Livebild“.
pub const LIVE_BLUR: &str = "live:blur";

impl Look {
    pub fn from_settings(s: &Settings, layers: LayerSource) -> Look {
        let p = |n: &str| s.num(n) / 100.0;
        let live_blur = (s.text("background.image") == LIVE_BLUR).then(|| p("background.blur"));
        let mut place = |image: &str, alpha, blur, depth, floor| {
            let name = s.text(image);
            (!name.is_empty() && live_blur.is_none()).then(|| layers(name, alpha, blur)).flatten().map(|layer| Placed { layer, depth, floor })
        };
        Look {
            mode: match s.text("mode") {
                "person" => Mode::Person,
                "bypass" => Mode::Bypass,
                _ => Mode::Chroma,
            },
            key: s.key(),
            plate: s.plate.clone(),
            fine: s.text("matte.quality") == "full",
            smooth: s.num("matte.smooth") as u32,
            crop: [p("crop.left"), p("crop.right"), p("crop.top"), p("crop.bottom")],
            person_every: s.num("person.every") as u32,
            person_softness: p("person.softness"),
            person_shrink: p("person.shrink"),
            live_blur,
            back: place("background.image", false, p("background.blur"), p("background.depth"), p("background.floor")),
            middle: place("set.image", true, 0.0, p("set.depth"), p("set.floor")),
            front: place("front.image", true, 0.0, -p("front.depth"), 1.0),
            screens: Default::default(),
            version: 0,
        }
    }
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum View {
    Program,
    Source,
    /// Weiß = Person, Schwarz = Hintergrund.
    Matte,
    /// Das ganze Hintergrundbild ohne Kamerabewegung (zum Einstellen der Monitorflächen).
    Backdrop,
}

pub struct Renderer {
    w: usize,
    h: usize,
    /// Ein Arbeitsspeicher je Thread.
    lanes: Vec<Lane>,
    /// Zeile für alles, was nur auf einem Thread läuft.
    row: Row,
    pub matte: Matte,
    comp: Compositor,
    blur: LiveBlur,
    /// Aktuelle Bilder der Monitor-Eingänge.
    pub pictures: [Option<Arc<Picture>>; SCREENS],
}

/// Verbrauchte Rechenzeit des laufenden Threads in Millisekunden (ohne Wartezeit durch andere Prozesse).
pub fn thread_cpu_ms() -> f64 {
    let mut t = libc::timespec { tv_sec: 0, tv_nsec: 0 };
    // SAFETY: gültiger Zeiger auf eine lokale Struktur.
    unsafe { libc::clock_gettime(libc::CLOCK_THREAD_CPUTIME_ID, &mut t) };
    t.tv_sec as f64 * 1e3 + t.tv_nsec as f64 / 1e6
}

/// So viele Zeilen teilen sich die örtlichen Werte der Wandaufnahme (das Raster ist viel gröber).
const PLATE_STEP: usize = crate::bands::ALIGN;

/// Arbeitsspeicher eines Threads.
struct Lane {
    row: Row,
    scratch: Scratch,
    /// Örtliche Werte der Wand: Helligkeit, Farblänge, Kehrwert.
    wall: [Vec<f32>; 3],
    pen: Pen,
}

impl Lane {
    fn new(w: usize) -> Lane {
        Lane { row: Row::new(w), scratch: Scratch::new(w), wall: std::array::from_fn(|_| vec![1.0; w / 2]), pen: Pen::new(w) }
    }
}

/// Wandwerte für Bildzeile `y` nachführen; `start` = erste Zeile des Streifens.
fn set_wall([yk, len, inv]: &mut [Vec<f32>; 3], look: &Look, k: &KeyConst, y: usize, h: usize, start: bool) {
    match &look.plate {
        Some(p) if start || y.is_multiple_of(PLATE_STEP) => p.fill_row(((y - y % PLATE_STEP) as f32 + PLATE_STEP as f32 * 0.5) / h as f32, yk, len, inv),
        None if start => {
            yk.fill(k.ky);
            len.fill(k.len);
            inv.fill(1.0 / k.len);
        }
        _ => {}
    }
}

impl Renderer {
    pub fn new(w: usize, h: usize) -> Renderer {
        Renderer {
            w,
            h,
            lanes: vec![Lane::new(w)],
            row: Row::new(w),
            matte: Matte::default(),
            comp: Compositor::new(w, h),
            blur: LiveBlur::default(),
            pictures: Default::default(),
        }
    }

    /// Auf so viele Threads wird ein Bild verteilt (mindestens 1).
    pub fn set_threads(&mut self, n: usize) {
        let w = self.w;
        self.lanes.resize_with(n.max(1), || Lane::new(w));
    }

    /// Rechnet ein Bild. `person` wird nur in [`Mode::Person`] gebraucht; fehlt sie dort, ist nur der Hintergrund zu sehen.
    pub fn frame(&mut self, src: &[u8], dst: &mut [u8], look: &Look, pose: &Pose, person: Option<&mut Person>) {
        let (w, h, st) = (self.w, self.h, stride(self.w));
        assert!(src.len() >= st * h && dst.len() >= st * h);
        let mut key = look.key;
        if let Some(p) = &look.plate {
            key.color = p.color;
        }
        let k = KeyConst::new(&key);
        match (look.mode, person) {
            (Mode::Chroma, _) => {
                let rows = if look.fine { 1 } else { 2 };
                self.matte.resize(w / 2, h / rows);
                let (n, band) = (w / 2, crate::bands::height(h, self.lanes.len()) / rows);
                crate::bands::run(self.matte.data[..h / rows * n].chunks_mut(band * n).zip(self.lanes.iter_mut()), |i, (out, lane)| {
                    for (at, out) in out.chunks_mut(n).enumerate() {
                        let y = (i * band + at) * rows;
                        set_wall(&mut lane.wall, look, &k, y, h, at == 0);
                        unpack(&src[y * st..], &mut lane.row, w);
                        key::matte_row(&lane.row.u[..n], &lane.row.v[..n], &lane.wall[2], &k, out);
                    }
                });
            }
            (Mode::Person, Some(p)) => p.matte(src, st, w, h, look.person_every, look.person_softness, look.person_shrink, &mut self.row, &mut self.matte),
            // Ohne Erkennung nie den echten Raum zeigen: überall Hintergrund.
            (Mode::Person, None) => {
                self.matte.resize(w / 2, h / 2);
                self.matte.data.fill(255);
            }
            (Mode::Bypass, _) => {
                dst[..st * h].copy_from_slice(&src[..st * h]);
                return;
            }
        }
        for _ in 0..look.smooth {
            self.matte.smooth();
        }
        self.matte.crop(look.crop[0], look.crop[1], look.crop[2], look.crop[3]);

        if let Some(amount) = look.live_blur {
            self.blur.fill(src, w, h, amount, &self.matte, &mut self.row, self.comp.back_mut());
        } else {
            let layers: Vec<&Placed> = look.back.iter().chain(&look.middle).collect();
            let mut pens: Vec<&mut Pen> = self.lanes.iter_mut().map(|l| &mut l.pen).collect();
            self.comp.prepare(&layers, pose, look.version, &mut pens);
        }

        let half = self.matte.h < h;
        let pictures = self.pictures.clone();
        let screens: Vec<(&Screen, &Picture)> = if look.live_blur.is_some() {
            Vec::new()
        } else {
            look.screens.iter().zip(&pictures).filter_map(|(s, p)| Some((&**s.as_ref()?, &**p.as_ref()?))).collect()
        };
        let band = crate::bands::height(h, self.lanes.len());
        let (comp, matte) = (&self.comp, &self.matte);
        let compose = |i: usize, (out, lane): (&mut [u8], &mut Lane)| {
            let Lane { row: r, scratch, wall, pen } = lane;
            for (at, out) in out.chunks_mut(st).enumerate() {
                let y = i * band + at;
                unpack(&src[y * st..], r, w);
                // Halbe Zeilenzahl: gerade Zeilen treffen die Matte, ungerade liegen dazwischen.
                let (m0, m1, t) = if half { (y / 2, y / 2 + y % 2, (y % 2) as f32 * 0.5) } else { (y, y, 0.0) };
                key::matte_lerp(matte.row(m0), matte.row(m1), t, &mut scratch.b);
                let screened = match &look.back {
                    Some(back) if !screens.is_empty() => comp.screen_row(pen, back, look.middle.as_ref(), &screens, pose, y),
                    _ => None,
                };
                let bg = screened.unwrap_or_else(|| comp.back(y));
                if look.mode == Mode::Chroma {
                    set_wall(wall, look, &k, y, h, at == 0);
                    let [yk, len, _] = wall;
                    key::chroma(&r.y, &mut r.u, &mut r.v, &bg.u, &bg.v, yk, len, &k, scratch);
                    key::luma(&mut r.y, &bg.y, scratch);
                } else {
                    key::blend(&mut r.y, &mut r.u, &mut r.v, &bg.y, &bg.u, &bg.v, scratch);
                }
                if let (Some(f), None) = (&look.front, look.live_blur) {
                    comp.draw(pen, f, pose, y, r);
                }
                pack(r, out, w);
            }
        };
        crate::bands::run(dst[..st * h].chunks_mut(band * st).zip(self.lanes.iter_mut()), compose);
    }

    /// Verkleinertes Helligkeitsbild (Breite höchstens 320) mit Hintergrundmaske aus der Matte des vorigen Bildes, für die
    /// Kameraschätzung ([`crate::motion`]). Ohne Matte gilt alles als Hintergrund.
    pub fn gray(&mut self, src: &[u8]) -> (crate::motion::Gray, f32) {
        let n = self.w.div_ceil(320).max(1);
        let (gw, gh) = (self.w / n, self.h / n);
        let st = stride(self.w);
        let mut g = crate::motion::Gray { w: gw, h: gh, px: vec![0; gw * gh], bg: vec![true; gw * gh] };
        let m = &self.matte;
        for y in 0..gh {
            unpack(&src[y * n * st..], &mut self.row, self.w);
            for (x, out) in g.px[y * gw..][..gw].iter_mut().enumerate() {
                let sum: u32 = self.row.y[x * n..(x + 1) * n].iter().map(|v| *v as u32).sum();
                *out = (sum / n as u32 / 4) as u8;
            }
            if m.w > 0 && m.h > 0 {
                let row = m.row(y * n * m.h / self.h);
                for (x, b) in g.bg[y * gw..][..gw].iter_mut().enumerate() {
                    *b = row[(x * n / 2).min(m.w - 1)] > 200;
                }
            }
        }
        (g, n as f32)
    }

    /// Verkleinertes Kontrollbild (I420, Zeilen dicht) mit Breite `w / n`; `n` so gewählt, dass die Breite ≤ 480 bleibt.
    pub fn preview(&mut self, frame: &[u8], view: View) -> (usize, usize, Vec<u8>) {
        let n = self.w.div_ceil(480).next_multiple_of(2);
        // Vielfache von 8: Zeilen ohne Auffüllung, auch in halber Farbauflösung.
        let (pw, ph) = ((self.w / n) & !7, (self.h / n) & !1);
        let mut out = vec![128u8; pw * ph * 3 / 2];
        let (py, pc) = out.split_at_mut(pw * ph);
        let (pu, pv) = pc.split_at_mut(pw * ph / 4);
        let st = stride(self.w);
        for y in 0..ph {
            let sy = y * n + n / 2;
            let line = &mut py[y * pw..(y + 1) * pw];
            if view == View::Matte {
                if self.matte.h == 0 {
                    continue;
                }
                let m = self.matte.row(sy * self.matte.h / self.h);
                // Videobereich 16…235
                line.iter_mut().enumerate().for_each(|(x, o)| *o = (235 - (m[(x * n + n / 2) / 2] as u32 * 219 / 255)) as u8);
                continue;
            }
            unpack(&frame[sy * st..], &mut self.row, self.w);
            let mean = |p: &[u16]| (p.iter().map(|v| *v as u32).sum::<u32>() / p.len() as u32 / 4) as u8;
            line.iter_mut().zip(self.row.y.chunks_exact(n)).for_each(|(o, p)| *o = mean(p));
            if y % 2 == 0 {
                let r = y / 2 * (pw / 2)..(y / 2 + 1) * (pw / 2);
                pu[r.clone()].iter_mut().zip(self.row.u.chunks_exact(n)).for_each(|(o, p)| *o = mean(p));
                pv[r].iter_mut().zip(self.row.v.chunks_exact(n)).for_each(|(o, p)| *o = mean(p));
            }
        }
        (pw, ph, out)
    }

    /// Kontrollbild des ganzen Hintergrundbilds samt eingesetzter Monitorbilder; gleiche Größe wie [`preview`](Self::preview).
    /// Bildpunkte hier entsprechen den Bruchteilen der Flächen-Ecken.
    pub fn preview_backdrop(&mut self, look: &Look) -> (usize, usize, Vec<u8>) {
        let n = self.w.div_ceil(480).next_multiple_of(2);
        let (pw, ph) = ((self.w / n) & !7, (self.h / n) & !1);
        let mut out = vec![128u8; pw * ph * 3 / 2];
        let (py, pc) = out.split_at_mut(pw * ph);
        let (pu, pv) = pc.split_at_mut(pw * ph / 4);
        py.fill(16);
        let Some(back) = &look.back else { return (pw, ph, out) };
        let l = &back.layer;
        let (step, start) = (l.w as f32 / pw as f32, l.w as f32 / pw as f32 * 0.5 - 0.5);
        let mut row = Row::new(pw);
        for y in 0..ph {
            let ly = (y as f32 + 0.5) * l.h as f32 / ph as f32 - 0.5;
            let sy = (ly.max(0.0) as usize).min(l.h - 1);
            for x in 0..pw {
                let sx = ((start + x as f32 * step).max(0.0) as usize).min(l.w - 1);
                row.y[x] = l.y[sy * l.w + sx];
                row.u[x / 2] = l.u[sy * (l.w / 2) + sx / 2];
                row.v[x / 2] = l.v[sy * (l.w / 2) + sx / 2];
            }
            for (s, p) in look.screens.iter().zip(&self.pictures) {
                if let (Some(s), Some(p)) = (s, p)
                    && s.covers_row(ly)
                {
                    s.draw_row(p, start, step, ly, pw, &mut row);
                }
            }
            py[y * pw..(y + 1) * pw].iter_mut().zip(&row.y).for_each(|(o, v)| *o = (*v / 4) as u8);
            if y % 2 == 0 {
                let r = y / 2 * (pw / 2)..(y / 2 + 1) * (pw / 2);
                pu[r.clone()].iter_mut().zip(&row.u).for_each(|(o, v)| *o = (*v / 4) as u8);
                pv[r].iter_mut().zip(&row.v).for_each(|(o, v)| *o = (*v / 4) as u8);
            }
        }
        (pw, ph, out)
    }

    /// Mittlere Farbe um einen Bildpunkt (0…1), Feld von etwa 1,5 % der Bildbreite.
    pub fn pick(&mut self, src: &[u8], x: f32, y: f32) -> KeyColor {
        let r = (self.w / 128).max(2);
        let cx = ((x.clamp(0.0, 1.0) * self.w as f32) as usize).clamp(r, self.w - r);
        let cy = ((y.clamp(0.0, 1.0) * self.h as f32) as usize).clamp(r, self.h - r);
        self.mean(src, cx - r..cx + r, cy - r..cy + r, 1)
    }

    fn mean(&mut self, src: &[u8], xs: std::ops::Range<usize>, ys: std::ops::Range<usize>, step: usize) -> KeyColor {
        let (mut s, mut n) = ([0u64; 3], 0u64);
        for y in ys.step_by(step) {
            unpack(&src[y * stride(self.w)..], &mut self.row, self.w);
            s[0] += self.row.y[xs.clone()].iter().map(|v| *v as u64).sum::<u64>();
            let c = xs.start / 2..xs.end / 2;
            s[1] += 2 * self.row.u[c.clone()].iter().map(|v| *v as u64).sum::<u64>();
            s[2] += 2 * self.row.v[c].iter().map(|v| *v as u64).sum::<u64>();
            n += (xs.end - xs.start) as u64;
        }
        let f = |v: u64| v as f32 / n.max(1) as f32;
        KeyColor { y: f(s[0]), cb: f(s[1]), cr: f(s[2]) }
    }

    /// Mittelwerte im Raster der Wandaufnahme.
    pub fn cells(&mut self, src: &[u8]) -> Vec<KeyColor> {
        let (w, h) = (self.w, self.h);
        (0..PLATE_W * PLATE_H)
            .map(|i| {
                let (x, y) = (i % PLATE_W, i / PLATE_W);
                self.mean(src, (x * w / PLATE_W) & !1..((x + 1) * w / PLATE_W) & !1, y * h / PLATE_H..(y + 1) * h / PLATE_H, 6)
            })
            .collect()
    }
}

/// Weichgezeichnetes Livebild ohne Grünwand: Achtelgröße, mit der Matte gewichtet (die Person färbt nicht in den Hintergrund).
#[derive(Default)]
struct LiveBlur {
    planes: [Vec<f32>; 4],
    small: [Vec<u16>; 3],
    line: Vec<u16>,
    boxes: crate::person::Boxes,
}

impl LiveBlur {
    #[allow(clippy::too_many_arguments)]
    fn fill(&mut self, src: &[u8], w: usize, h: usize, amount: f32, matte: &Matte, row: &mut Row, out: &mut [Row]) {
        let (sw, sh, st) = (w / 8, h / 8, stride(w));
        let n = sw * sh;
        self.planes.iter_mut().for_each(|p| p.resize(n, 0.0));
        for y in 0..sh {
            unpack(&src[(y * 8 + 4) * st..], row, w);
            let m = matte.row((y * 8 + 4) * matte.h / h);
            for x in 0..sw {
                let g = 0.02 + m[x * 4 + 2] as f32;
                let at = y * sw + x;
                self.planes[0][at] = row.y[x * 8..x * 8 + 8].iter().map(|v| *v as u32).sum::<u32>() as f32 / 8.0 * g;
                self.planes[1][at] = row.u[x * 4..x * 4 + 4].iter().map(|v| *v as u32).sum::<u32>() as f32 / 4.0 * g;
                self.planes[2][at] = row.v[x * 4..x * 4 + 4].iter().map(|v| *v as u32).sum::<u32>() as f32 / 4.0 * g;
                self.planes[3][at] = g;
            }
        }
        let r = ((amount.clamp(0.0, 1.0) * sw as f32 / 14.0) as usize).max(1);
        for p in &mut self.planes {
            for _ in 0..2 {
                self.boxes.mean(p, sw, sh, r);
            }
        }
        for c in 0..3 {
            self.small[c].resize(n, 0);
            for i in 0..n {
                self.small[c][i] = (self.planes[c][i] / self.planes[3][i] + 0.5) as u16;
            }
        }
        self.line.resize(sw, 0);
        for (y, o) in out.iter_mut().enumerate().take(h) {
            let p = ((y as f32 + 0.5) / 8.0 - 0.5).clamp(0.0, sh as f32 - 1.0);
            let (y0, y1, f) = (p as usize, (p as usize + 1).min(sh - 1), (p.fract() * 256.0) as u32);
            for (c, (o, step)) in [(&mut o.y[..w], 0.125), (&mut o.u[..w / 2], 0.25), (&mut o.v[..w / 2], 0.25)].into_iter().enumerate() {
                let s = &self.small[c];
                lerp_rows(&s[y0 * sw..][..sw], &s[y1 * sw..][..sw], f, &mut self.line);
                sample_row(&self.line, 0.5 * step - 0.5, step, o);
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Testbild: grüne Wand, in der Mitte ein hautfarbenes Rechteck.
    fn picture(w: usize, h: usize) -> Vec<u8> {
        let c = KeyColor::default();
        let mut out = vec![0u8; stride(w) * h];
        let mut r = Row::new(w);
        for y in 0..h {
            for x in 0..w {
                let person = (w / 4..3 * w / 4).contains(&x) && y >= h / 4;
                r.y[x] = if person { 600 } else { c.y as u16 };
                r.u[x / 2] = if person { 450 } else { c.cb as u16 };
                r.v[x / 2] = if person { 590 } else { c.cr as u16 };
            }
            pack(&r, &mut out[y * stride(w)..][..stride(w)], w);
        }
        out
    }
    fn pixel(f: &[u8], w: usize, x: usize, y: usize) -> (u16, u16, u16) {
        let mut r = Row::new(w);
        unpack(&f[y * stride(w)..], &mut r, w);
        (r.y[x], r.u[x / 2], r.v[x / 2])
    }

    #[test]
    fn mehrere_threads_rechnen_bitgleich() {
        let (w, h) = (640, 486);
        let src = picture(w, h);
        let layer = |seed: f32, alpha| Placed {
            layer: Arc::new(Layer::from_fn(w + 40, h + 40, alpha, |x, y| [(x % 97) as f32 / 97.0, (y % 31) as f32 / 31.0, seed, if x % 200 < 60 { 0.7 } else { 0.0 }])),
            depth: 1.0,
            floor: 0.7,
        };
        let plate = Arc::new(Plate::from_cells(&Renderer::new(w, h).cells(&src), 120.0).unwrap());
        for (fine, plate) in [(false, None), (true, Some(plate))] {
            let look = Look { back: Some(layer(0.3, false)), middle: Some(layer(0.6, true)), front: Some(layer(0.9, true)), fine, plate, ..Default::default() };
            let pose = Pose { shift: (7.5, 2.0), zoom: 1.1, ..Default::default() };
            let render = |threads| {
                let mut r = Renderer::new(w, h);
                r.set_threads(threads);
                let mut dst = vec![0u8; src.len()];
                r.frame(&src, &mut dst, &look, &pose, None);
                (dst, r.matte.data.clone())
            };
            let one = render(1);
            for n in [2, 3, 7, 100] {
                assert!(render(n) == one, "{n} Threads, fine={fine}");
            }
        }
    }

    #[test]
    fn ganzes_bild_in_beiden_aufloesungen_der_matte() {
        for (w, h) in [(640, 480), (1280, 720)] {
            let src = picture(w, h);
            let mut dst = vec![0u8; src.len()];
            let back = Placed { layer: Arc::new(Layer::from_fn(w, h, false, |_, _| [0.2, 0.3, 0.6, 1.0])), depth: 1.0, floor: 1.0 };
            let want = (back.layer.y[0], back.layer.u[0], back.layer.v[0]);
            for fine in [false, true] {
                let look = Look { back: Some(back.clone()), fine, ..Default::default() };
                let mut r = Renderer::new(w, h);
                r.frame(&src, &mut dst, &look, &Pose::default(), None);
                let near = |a: (u16, u16, u16), b: (u16, u16, u16)| a.0.abs_diff(b.0) <= 1 && a.1.abs_diff(b.1) <= 1 && a.2.abs_diff(b.2) <= 1;
                assert!(near(pixel(&dst, w, 10, h / 2), want), "{:?} statt {want:?}", pixel(&dst, w, 10, h / 2));
                assert_eq!(pixel(&dst, w, w / 2, h / 2), (600, 450, 590));
                let (_, _, area) = r.matte.centroid().unwrap();
                assert!((area - 0.375).abs() < 0.03, "{area}");
            }
            let mut r = Renderer::new(w, h);
            r.frame(&src, &mut dst, &Look { mode: Mode::Bypass, ..Default::default() }, &Pose::default(), None);
            assert!(dst == src, "Umgehung ist bitgleich");
            let blur = Look { mode: Mode::Person, live_blur: Some(0.5), ..Default::default() };
            r.frame(&src, &mut dst, &blur, &Pose::default(), None);
            assert!(r.matte.data.iter().all(|m| *m == 255), "ohne Erkennung bleibt niemand scharf stehen");
            let p = r.pick(&src, 0.05, 0.5);
            assert!((p.y - KeyColor::default().y).abs() < 1.0 && (p.cb - 340.0).abs() < 1.0);
            assert!(Plate::from_cells(&r.cells(&src), 120.0).is_ok());
            let (pw, ph, i420) = r.preview(&src, View::Source);
            assert!(pw <= 480 && i420.len() == pw * ph * 3 / 2);
        }
    }
}
