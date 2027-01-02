//! Wandlung eines gerenderten Bildes (BGRA, vormultipliziert) in die beiden Ausgänge **Fill** und **Key** (beide v210, 10 Bit
//! 4:2:2) in einem Durchgang.
//!
//! Ersetzt je Ausgang `videoconvert` samt eigener Wiederholungs-Erkennung. Der Gewinn entsteht dadurch, dass nur gerechnet
//! wird, was sich geändert hat: unveränderte Bilder liefern dieselben Puffer noch einmal, in geänderten Bildern werden nur die
//! geänderten **Zeilen** gewandelt (4:2:2 tastet nur waagerecht ab, jede Zeile ist für sich). Ein Laufband am unteren Rand
//! kostet so nur sein Band, nicht das ganze Bild.
//!
//! Farben wie `videoconvert` (Test `matches_videoconvert`): Matrix nach der üblichen Farbmetrik der Bildgröße, eingeschränkter
//! Wertebereich, Farbdifferenz auf gerader Spalte mit Gewichten 1-2-1. Der Key trägt die Alpha ebenfalls im eingeschränkten
//! Wertebereich (0…255 → 64…940): so liest ihn der Bildmischer zurück (`omp_mediaio::mxl::ReadFormat::KeyGray8`).

use gstreamer as gst;
use gstreamer_video as gst_video;

const BLACK_Y: u32 = 64;
const NEUTRAL: u32 = 512;
const SHIFT: i32 = 14;

/// Bytes je Zeile (Vorgabe des Formats: Vielfache von 48 Bildpunkten zu 128 Byte).
pub fn stride(width: usize) -> usize {
    width.div_ceil(48) * 128
}

/// Festkomma-Gewichte (`<< SHIFT`) für B, G, R.
#[derive(Clone, Copy)]
struct Matrix {
    y: [i32; 3],
    cb: [i32; 3],
    cr: [i32; 3],
}

impl Matrix {
    fn for_size(width: u32, height: u32) -> Matrix {
        let (kr, kb) = gst_video::VideoInfo::builder(gst_video::VideoFormat::V210, width, height)
            .build()
            .ok()
            .and_then(|i| match i.colorimetry().matrix() {
                gst_video::VideoColorMatrix::Bt601 => Some((0.299, 0.114)),
                gst_video::VideoColorMatrix::Bt2020 => Some((0.2627, 0.0593)),
                _ => None,
            })
            .unwrap_or((0.2126, 0.0722)); // BT.709
        let kg = 1.0 - kr - kb;
        let one = f64::from(1 << SHIFT);
        let fix = |v: f64| (v * one).round() as i32;
        let (sy, sc) = (876.0 / 255.0, 448.0 / 255.0);
        Matrix {
            y: [fix(sy * kb), fix(sy * kg), fix(sy * kr)],
            cb: [fix(sc), fix(-sc * kg / (1.0 - kb)), fix(-sc * kr / (1.0 - kb))],
            cr: [fix(-sc * kb / (1.0 - kr)), fix(-sc * kg / (1.0 - kr)), fix(sc)],
        }
    }
}

/// Ergebnis für ein Bild.
pub struct Frame {
    pub fill: gst::Buffer,
    pub key: gst::Buffer,
    /// Kein einziger sichtbarer Bildpunkt (Alpha überall 0).
    pub blank: bool,
    /// Gewandelte Zeilen (0 = Bild unverändert).
    pub rows: usize,
}

pub struct Converter {
    width: usize,
    height: usize,
    matrix: Matrix,
    /// Voriges Eingangsbild als **eigene Kopie** (nur geänderte Zeilen werden nachgezogen). Den Puffer selbst darf hier niemand
    /// festhalten: ohne Grafikkarte ist er der gemeinsame Speicher des Renderers; der gibt ihn nach eigenem Ermessen frei oder
    /// wartet auf seine Rückgabe (am 2027-01-01 mit einer Fassung, die ihn hielt: Segfault beim Ausblenden, stehender Renderer).
    prev: Vec<u8>,
    fill: gst::Buffer,
    key: gst::Buffer,
    row_blank: Vec<bool>,
    blank_rows: usize,
    // Zwischenspeicher einer Zeile
    px: Vec<u8>,
    luma: Vec<u16>,
    cb: Vec<i32>,
    cr: Vec<i32>,
    chroma: Vec<u16>,
}

impl Converter {
    pub fn new(width: u32, height: u32) -> Converter {
        let (w, h) = (width as usize, height as usize);
        let empty = {
            let mut line = vec![0u8; stride(w)];
            pack_flat(&mut line);
            gst::Buffer::from_slice(line.repeat(h))
        };
        // Zwei Plätze Reserve: letzte Sechsergruppe einer Breite, die nicht durch 6 teilbar ist.
        let padded = w.div_ceil(6) * 6;
        Converter {
            width: w,
            height: h,
            matrix: Matrix::for_size(width, height),
            prev: vec![0; w * 4 * h],
            fill: empty.clone(),
            key: empty,
            row_blank: vec![true; h],
            blank_rows: h,
            px: vec![0; w * 4],
            luma: vec![BLACK_Y as u16; padded],
            cb: vec![0; w],
            cr: vec![0; w],
            chroma: vec![NEUTRAL as u16; padded],
        }
    }

    /// Wandelt ein BGRA-Bild (dicht gepackt). `None`, wenn der Puffer zu klein ist.
    pub fn convert(&mut self, input: &gst::Buffer) -> Option<Frame> {
        let cur = input.map_readable().ok()?;
        let line = self.width * 4;
        // Anfangs gilt das leere Bild als Vorgänger: seine Ausgabe steht schon in `fill`/`key`.
        let now = cur.get(..line * self.height)?;
        let changed: Vec<usize> = if now == self.prev {
            Vec::new()
        } else {
            (0..self.height).filter(|r| now[r * line..][..line] != self.prev[r * line..][..line]).collect()
        };
        if !changed.is_empty() {
            let bytes = stride(self.width);
            // Die vorigen Ausgaben können noch beim Schreiber liegen: neue Puffer, unveränderte Zeilen übernommen.
            let mut fill = self.fill.map_readable().ok()?.as_slice().to_vec();
            let mut key = self.key.map_readable().ok()?.as_slice().to_vec();
            for &r in &changed {
                let src = &now[r * line..][..line];
                self.prev[r * line..][..line].copy_from_slice(src);
                let (f, k) = (&mut fill[r * bytes..][..bytes], &mut key[r * bytes..][..bytes]);
                let blank = src.chunks_exact(4).all(|p| p[3] == 0);
                if blank != self.row_blank[r] {
                    self.row_blank[r] = blank;
                    if blank { self.blank_rows += 1 } else { self.blank_rows -= 1 }
                }
                if blank {
                    pack_flat(f);
                    pack_flat(k);
                } else {
                    self.fill_row(src, f);
                    self.key_row(src, k);
                }
            }
            self.fill = gst::Buffer::from_slice(fill);
            self.key = gst::Buffer::from_slice(key);
        }
        Some(Frame { fill: self.fill.copy(), key: self.key.copy(), blank: self.blank_rows == self.height, rows: changed.len() })
    }

    fn fill_row(&mut self, src: &[u8], out: &mut [u8]) {
        self.px.copy_from_slice(src);
        // Der Keyer erwartet gerade Alpha (s. `omp_mediaio::alpha`).
        omp_mediaio::alpha::unpremultiply(&mut self.px);
        let m = self.matrix;
        let half = 1 << (SHIFT - 1);
        for (((p, y), cb), cr) in self.px.chunks_exact(4).zip(&mut self.luma).zip(&mut self.cb).zip(&mut self.cr) {
            let (b, g, r) = (i32::from(p[0]), i32::from(p[1]), i32::from(p[2]));
            *y = (((m.y[0] * b + m.y[1] * g + m.y[2] * r + half) >> SHIFT) + 64) as u16;
            *cb = m.cb[0] * b + m.cb[1] * g + m.cb[2] * r;
            *cr = m.cr[0] * b + m.cr[1] * g + m.cr[2] * r;
        }
        // Farbdifferenz je Bildpunktpaar (die Breite ist gerade, s. `pipeline::width`): Nachbarn der geraden Spalte 1-2-1, am
        // linken Rand wiederholt.
        let round = 1 << (SHIFT + 1);
        let mean = |l: i32, c: i32, r: i32| (((l + 2 * c + r + round) >> (SHIFT + 2)) + 512) as u16;
        let (mut left_b, mut left_r) = (self.cb[0], self.cr[0]);
        for ((c, cb), cr) in self.chroma.chunks_exact_mut(2).zip(self.cb.chunks_exact(2)).zip(self.cr.chunks_exact(2)) {
            c[0] = mean(left_b, cb[0], cb[1]);
            c[1] = mean(left_r, cr[0], cr[1]);
            (left_b, left_r) = (cb[1], cr[1]);
        }
        pack(&self.luma, &self.chroma, out);
    }

    fn key_row(&mut self, src: &[u8], out: &mut [u8]) {
        for (p, y) in src.chunks_exact(4).zip(&mut self.luma) {
            *y = ((u32::from(p[3]) * 876 + 127) / 255 + BLACK_Y) as u16;
        }
        self.chroma.fill(NEUTRAL as u16);
        pack(&self.luma, &self.chroma, out);
    }
}

/// Packt Sechsergruppen: je vier 32-Bit-Worte mit drei 10-Bit-Werten (Cb Y Cr · Y Cb Y · Cr Y Cb · Y Cr Y).
fn pack(y: &[u16], c: &[u16], out: &mut [u8]) {
    for ((o, y), c) in out.chunks_exact_mut(16).zip(y.chunks_exact(6)).zip(c.chunks_exact(6)) {
        let w = |a: u16, b: u16, d: u16| (u32::from(a) | u32::from(b) << 10 | u32::from(d) << 20).to_le_bytes();
        o[0..4].copy_from_slice(&w(c[0], y[0], c[1]));
        o[4..8].copy_from_slice(&w(y[1], c[2], y[2]));
        o[8..12].copy_from_slice(&w(c[3], y[3], c[4]));
        o[12..16].copy_from_slice(&w(y[4], c[5], y[5]));
    }
}

/// Zeile in Schwarz ohne Farbe (durchsichtig).
fn pack_flat(out: &mut [u8]) {
    let a = (NEUTRAL | BLACK_Y << 10 | NEUTRAL << 20).to_le_bytes();
    let b = (BLACK_Y | NEUTRAL << 10 | BLACK_Y << 20).to_le_bytes();
    for o in out.chunks_exact_mut(8) {
        o[..4].copy_from_slice(&a);
        o[4..].copy_from_slice(&b);
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use gst::prelude::*;
    use gstreamer_app as gst_app;

    /// (Y je Bildpunkt, Cb/Cr abwechselnd je Bildpunkt) ohne Auffüllung.
    fn unpack(data: &[u8], w: usize, h: usize) -> (Vec<i32>, Vec<i32>) {
        let (mut ys, mut cs) = (Vec::new(), Vec::new());
        for row in data.chunks_exact(stride(w)).take(h) {
            let (mut y, mut c) = (Vec::new(), Vec::new());
            for g in row.chunks_exact(16) {
                let v: Vec<i32> = g
                    .chunks_exact(4)
                    .flat_map(|b| {
                        let x = u32::from_le_bytes(b.try_into().unwrap());
                        [x & 1023, x >> 10 & 1023, x >> 20 & 1023]
                    })
                    .map(|x| x as i32)
                    .collect();
                for (i, x) in v.into_iter().enumerate() {
                    if i % 2 == 0 { c.push(x) } else { y.push(x) }
                }
            }
            ys.extend_from_slice(&y[..w]);
            cs.extend_from_slice(&c[..w]);
        }
        (ys, cs)
    }

    /// Referenz: dasselbe Bild durch `videoconvert`.
    fn reference(format: &str, data: Vec<u8>, w: u32, h: u32) -> Vec<u8> {
        gst::init().unwrap();
        let p = gst::parse::launch(&format!(
            "appsrc name=a format=time caps=video/x-raw,format={format},width={w},height={h},framerate=25/1 ! videoconvert ! video/x-raw,format=v210 ! appsink name=s sync=false"
        ))
        .unwrap()
        .downcast::<gst::Pipeline>()
        .unwrap();
        let src: gst_app::AppSrc = p.by_name("a").unwrap().dynamic_cast().unwrap();
        let sink: gst_app::AppSink = p.by_name("s").unwrap().dynamic_cast().unwrap();
        p.set_state(gst::State::Playing).unwrap();
        src.push_buffer(gst::Buffer::from_slice(data)).unwrap();
        let s = sink.try_pull_sample(gst::ClockTime::from_seconds(5)).expect("sample");
        let out = s.buffer().unwrap().map_readable().unwrap().to_vec();
        p.set_state(gst::State::Null).unwrap();
        out
    }

    fn picture(w: usize, h: usize) -> Vec<u8> {
        let mut v = vec![0u8; w * h * 4];
        for (i, p) in v.chunks_exact_mut(4).enumerate() {
            let (x, y) = (i % w, i / w);
            let a = [255, 255, 128, 0][(y / 4) % 4] as usize;
            let c = [(x * 3) % 256, (x + y * 5) % 256, (x / 8 * 40) % 256];
            for k in 0..3 {
                p[k] = (c[k] * a / 255) as u8;
            }
            p[3] = a as u8;
        }
        v
    }

    fn worst(a: &[i32], b: &[i32]) -> i32 {
        assert_eq!(a.len(), b.len());
        a.iter().zip(b).map(|(x, y)| (x - y).abs()).max().unwrap()
    }

    #[test]
    fn matches_videoconvert() {
        for (w, h) in [(1280u32, 720u32), (1000, 720), (1920, 1080)] {
            let (wu, hu) = (w as usize, h as usize);
            let px = picture(wu, hu);
            let mut straight = px.clone();
            omp_mediaio::alpha::unpremultiply(&mut straight);
            let want_fill = unpack(&reference("BGRA", straight, w, h), wu, hu);
            let want_key = unpack(&reference("GRAY8", px.chunks_exact(4).map(|p| p[3]).collect(), w, h), wu, hu);
            let f = Converter::new(w, h).convert(&gst::Buffer::from_slice(px)).unwrap();
            let fill = unpack(&f.fill.map_readable().unwrap(), wu, hu);
            let key = unpack(&f.key.map_readable().unwrap(), wu, hu);
            // Das letzte Paar einer nicht durch 6 teilbaren Breite füllt `videoconvert` anders auf: nicht verglichen.
            let inner = |c: &[i32]| -> Vec<i32> { c.chunks_exact(wu).flat_map(|r| r[..wu - 2].to_vec()).collect() };
            let d = [worst(&fill.0, &want_fill.0), worst(&inner(&fill.1), &inner(&want_fill.1)), worst(&key.0, &want_key.0), worst(&key.1, &want_key.1)];
            println!("{w}x{h}: Abweichung Fill Y/C {} {}, Key Y/C {} {} (10 Bit)", d[0], d[1], d[2], d[3]);
            assert!(d.iter().all(|x| *x <= 5), "{w}x{h}: {d:?}");
            assert!(!f.blank);
        }
    }

    #[test]
    fn only_changed_rows_are_converted_and_match_a_full_conversion() {
        gst::init().unwrap();
        let (w, h) = (96usize, 40usize);
        let a = picture(w, h);
        let mut b = a.clone();
        for x in b[10 * w * 4..12 * w * 4].iter_mut() {
            *x = 255;
        }
        b[20 * w * 4..21 * w * 4].fill(0);
        let mut c = Converter::new(w as u32, h as u32);
        let buf = |v: &Vec<u8>| gst::Buffer::from_slice(v.clone());
        let first = c.convert(&buf(&a)).unwrap();
        assert!(first.rows > 0);
        let same = c.convert(&buf(&a)).unwrap();
        assert_eq!(same.rows, 0);
        assert_eq!(same.fill.map_readable().unwrap().as_slice(), first.fill.map_readable().unwrap().as_slice());
        let kept = first.fill.map_readable().unwrap().to_vec();
        let part = c.convert(&buf(&b)).unwrap();
        assert!(part.rows == 3, "{}", part.rows);
        let full = Converter::new(w as u32, h as u32).convert(&buf(&b)).unwrap();
        assert_eq!(part.fill.map_readable().unwrap().as_slice(), full.fill.map_readable().unwrap().as_slice());
        assert_eq!(part.key.map_readable().unwrap().as_slice(), full.key.map_readable().unwrap().as_slice());
        // ein schon ausgelieferter Puffer ändert sich nicht mehr
        assert_eq!(first.fill.map_readable().unwrap().as_slice(), kept.as_slice());
    }

    /// Rechenzeit je Bild (nur Messung): `cargo test --release -p omp-ograf -- --ignored --nocapture convert_time`.
    #[test]
    #[ignore = "nur Messung"]
    fn convert_time() {
        gst::init().unwrap();
        for (w, h) in [(1280u32, 720u32), (1920, 1080)] {
            let a = picture(w as usize, h as usize);
            let b: Vec<u8> = a.chunks_exact(4).flat_map(|p| [p[0], p[2].min(p[3]), p[1], p[3]]).collect();
            let (a, b) = (gst::Buffer::from_slice(a), gst::Buffer::from_slice(b));
            let mut c = Converter::new(w, h);
            let mut time = |bufs: [&gst::Buffer; 2], what: &str| {
                let t = std::time::Instant::now();
                let rows: usize = (0..40).map(|i| c.convert(bufs[i % 2]).unwrap().rows).sum();
                println!("{w}x{h} {what}: {:.2} ms je Bild, {} Zeilen", t.elapsed().as_secs_f64() * 1000.0 / 40.0, rows / 40);
            };
            time([&a, &b], "ganzes Bild neu");
            time([&b, &b], "unverändert");
        }
    }

    #[test]
    fn blank_follows_the_alpha() {
        gst::init().unwrap();
        let (w, h) = (48usize, 8usize);
        let mut c = Converter::new(48, 8);
        let clear = vec![0u8; w * h * 4];
        let mut dot = clear.clone();
        dot[3 * w * 4 + 7] = 1;
        assert!(c.convert(&gst::Buffer::from_slice(clear.clone())).unwrap().blank);
        assert!(!c.convert(&gst::Buffer::from_slice(dot)).unwrap().blank);
        assert!(c.convert(&gst::Buffer::from_slice(clear)).unwrap().blank);
        assert!(c.convert(&gst::Buffer::from_slice(vec![0u8; 16])).is_none(), "zu kleiner Puffer");
    }
}
