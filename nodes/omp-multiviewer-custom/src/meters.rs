//! Pegelanzeigen im Multiviewer-Bild: je Pegel ein Lesezweig auf den MXL-Audio-Flow (Spitzenwert je Kanal) und ein
//! `appsrc`, in den ein gemeinsamer Zeichen-Thread die Balken malt. Die Werte laufen ohne Neuaufbau der Pipeline.
//!
//! Gemessen wird der digitale Abtast-Spitzenwert in dBFS (kein True Peak, keine PPM-Ballistik).

use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use gst::prelude::*;
use gstreamer as gst;
use gstreamer_app as gst_app;
use omp_mediaio::mxl::{MxlAudioInput, MxlContext};

use crate::layout::Orientation;

/// Untere Grenze der Skala.
pub const FLOOR_DB: f32 = -60.0;
/// Farbgrenzen: darunter grün, bis `RED_DB` gelb, darüber rot.
const AMBER_DB: f32 = -18.0;
const RED_DB: f32 = -9.0;
/// Rücklauf des Balkens und Haltezeit der Spitzenmarke.
const FALL_DB_PER_S: f32 = 24.0;
const HOLD: Duration = Duration::from_millis(1500);
const MAX_CHANNELS: usize = 16;

pub fn db(peak: f32) -> f32 {
    if peak <= 0.0 { FLOOR_DB } else { (20.0 * peak.log10()).clamp(FLOOR_DB, 0.0) }
}

#[derive(Debug, Clone, Copy)]
pub struct Channel {
    pub level: f32,
    pub hold: f32,
    hold_since: Instant,
}

impl Channel {
    pub fn new(now: Instant) -> Self {
        Channel { level: FLOOR_DB, hold: FLOOR_DB, hold_since: now }
    }

    pub fn update(&mut self, input_db: f32, dt: Duration, now: Instant) {
        self.level = input_db.max(self.level - FALL_DB_PER_S * dt.as_secs_f32()).max(FLOOR_DB);
        if input_db >= self.hold || now.duration_since(self.hold_since) > HOLD {
            self.hold = input_db;
            self.hold_since = now;
        }
    }
}

const BG: [u8; 4] = [0x16, 0x18, 0x1b, 0xff];
const TRACK: [u8; 4] = [0x24, 0x27, 0x2b, 0xff];
const TICK: [u8; 4] = [0x60, 0x66, 0x6e, 0xff];

fn color(db: f32) -> [u8; 4] {
    if db >= RED_DB {
        [0xe5, 0x39, 0x35, 0xff]
    } else if db >= AMBER_DB {
        [0xfb, 0xb0, 0x20, 0xff]
    } else {
        [0x43, 0xa0, 0x47, 0xff]
    }
}

/// Malt alle Kanäle nebeneinander (senkrecht) bzw. untereinander (waagrecht) in ein RGBA-Bild `width`×`height`.
pub fn draw(width: usize, height: usize, orientation: Orientation, channels: &[Channel]) -> Vec<u8> {
    let mut buf = BG.repeat(width * height);
    let vertical = orientation == Orientation::Vertical;
    let (length, across) = if vertical { (height, width) } else { (width, height) };
    let n = channels.len().max(1);
    let pitch = (across / n).max(1);
    let gap = usize::from(pitch > 3);
    // `pos` zählt vom leisen Ende, `lane` quer dazu.
    let mut put = |pos: usize, lane: usize, c: [u8; 4]| {
        let (x, y) = if vertical { (lane, length - 1 - pos) } else { (pos, lane) };
        let o = (y * width + x) * 4;
        buf[o..o + 4].copy_from_slice(&c);
    };
    let position = |db: f32| (((db - FLOOR_DB) / -FLOOR_DB) * length as f32) as usize;
    for (i, ch) in channels.iter().enumerate() {
        let lit = position(ch.level);
        let hold = (ch.hold > FLOOR_DB).then(|| position(ch.hold).min(length.saturating_sub(1)));
        for pos in 0..length {
            let at = FLOOR_DB - FLOOR_DB * pos as f32 / length as f32;
            let c = if pos < lit || hold.is_some_and(|h| pos == h || pos + 1 == h) {
                color(at)
            } else if pos == position(AMBER_DB) || pos == position(RED_DB) {
                TICK
            } else {
                TRACK
            };
            for lane in i * pitch..((i + 1) * pitch - gap).min(across) {
                put(pos, lane, c);
            }
        }
    }
    buf
}

/// Ein Pegel: Lesezweig (Spitzenwerte seit dem letzten Bild) und Zeichenziel.
pub struct Meter {
    peaks: Arc<Mutex<Vec<f32>>>,
    appsrc: gst_app::AppSrc,
    width: usize,
    height: usize,
    orientation: Orientation,
}

/// Welche Kanäle einer Quelle ein Pegel zeigt.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct Channels {
    /// Erster gezeigter Kanal (ab 0).
    pub first: usize,
    /// Anzahl; `None` = alle ab `first`.
    pub count: Option<usize>,
}

impl Channels {
    /// (übersprungene, gezeigte) Kanäle bei `total` vorhandenen; hinter dem Ende bleibt der letzte Kanal.
    fn select(&self, total: usize) -> (usize, usize) {
        let first = self.first.min(total.saturating_sub(1));
        (first, self.count.unwrap_or(total).min(total - first).clamp(1, MAX_CHANNELS))
    }
}

/// Baut Bildquelle und (mit lesbarer Quelle) Audio-Lesezweig eines Pegels. Liefert den Lesezweig getrennt, damit der
/// Aufrufer ihn über die Lebensdauer der Pipeline hält. Eine nicht lesbare Quelle ergibt einen leeren Balken.
pub fn build(
    pipeline: &gst::Pipeline,
    context: &Arc<MxlContext>,
    comp_pad: &gst::Pad,
    flow_id: Option<&str>,
    width: u32,
    height: u32,
    orientation: Orientation,
    fps: i32,
    channels: Channels,
) -> Result<(Meter, Option<MxlAudioInput>), String> {
    let caps = gst::Caps::builder("video/x-raw")
        .field("format", "RGBA")
        .field("width", width as i32)
        .field("height", height as i32)
        .field("framerate", gst::Fraction::new(fps, 1))
        .field("pixel-aspect-ratio", gst::Fraction::new(1, 1))
        .build();
    let appsrc = gst_app::AppSrc::builder().caps(&caps).format(gst::Format::Time).is_live(true).do_timestamp(true).build();
    appsrc.set_property("max-buffers", 1u64);
    appsrc.set_property_from_str("leaky-type", "downstream");
    pipeline.add(&appsrc).map_err(|e| format!("add meter appsrc: {e}"))?;
    appsrc
        .static_pad("src")
        .ok_or("meter appsrc: no src pad")?
        .link(comp_pad)
        .map_err(|e| format!("link meter to compositor: {e}"))?;

    let peaks = Arc::new(Mutex::new(Vec::new()));
    let input = flow_id.and_then(|id| {
        build_reader(pipeline, context, id, &peaks, channels).inspect_err(|e| eprintln!("omp-multiviewer-custom: Pegel-Quelle {id} nicht lesbar: {e}")).ok()
    });
    Ok((Meter { peaks, appsrc, width: width as usize, height: height as usize, orientation }, input))
}

fn build_reader(pipeline: &gst::Pipeline, context: &Arc<MxlContext>, flow_id: &str, peaks: &Arc<Mutex<Vec<f32>>>, channels: Channels) -> Result<MxlAudioInput, String> {
    let input = MxlAudioInput::new_unsynced(pipeline, context.clone(), flow_id)?;
    let total = input.channels.max(1) as usize;
    let (skip, shown) = channels.select(total);
    *peaks.lock().expect("lock poisoned") = vec![0.0; shown];
    let convert = gst::ElementFactory::make("audioconvert").build().map_err(|e| format!("audioconvert (meter): {e}"))?;
    let sink = gst_app::AppSink::builder()
        .caps(&gst::Caps::builder("audio/x-raw").field("format", "F32LE").field("layout", "interleaved").build())
        .sync(false)
        .async_(false)
        .max_buffers(8)
        .drop(true)
        .build();
    let store = peaks.clone();
    sink.set_callbacks(
        gst_app::AppSinkCallbacks::builder()
            .new_sample(move |sink| {
                let sample = sink.pull_sample().map_err(|_| gst::FlowError::Eos)?;
                if let Some(buffer) = sample.buffer()
                    && let Ok(map) = buffer.map_readable()
                {
                    let mut p = store.lock().expect("lock poisoned");
                    for frame in map.as_slice().chunks_exact(4 * total) {
                        for (value, s) in p.iter_mut().zip(frame.chunks_exact(4).skip(skip)) {
                            *value = value.max(f32::from_le_bytes([s[0], s[1], s[2], s[3]]).abs());
                        }
                    }
                }
                Ok(gst::FlowSuccess::Ok)
            })
            .build(),
    );
    let sink: gst::Element = sink.upcast();
    pipeline.add(&convert).and_then(|()| pipeline.add(&sink)).map_err(|e| format!("add meter reader: {e}"))?;
    gst::Element::link_many([&input.tail, &convert, &sink]).map_err(|e| format!("link meter reader: {e}"))?;
    Ok(input)
}

/// Ein Thread malt alle Pegel einer Pipeline im festen Takt.
pub struct Painter {
    stop: Arc<AtomicBool>,
}

impl Painter {
    pub fn spawn(meters: Vec<Meter>, fps: i32) -> Self {
        let stop = Arc::new(AtomicBool::new(false));
        let stop_t = stop.clone();
        std::thread::spawn(move || {
            let period = Duration::from_millis(1000 / fps.max(1) as u64);
            let mut state: Vec<Vec<Channel>> = meters.iter().map(|_| Vec::new()).collect();
            let mut last = Instant::now();
            while !stop_t.load(Ordering::Relaxed) {
                let now = Instant::now();
                let dt = now - last;
                last = now;
                for (m, channels) in meters.iter().zip(&mut state) {
                    let input: Vec<f32> = m.peaks.lock().expect("lock poisoned").iter_mut().map(std::mem::take).collect();
                    channels.resize_with(input.len().max(1), || Channel::new(now));
                    for (c, peak) in channels.iter_mut().zip(input.iter().copied().chain(std::iter::repeat(0.0))) {
                        c.update(db(peak), dt, now);
                    }
                    let frame = draw(m.width, m.height, m.orientation, channels);
                    // Erst ab PLAYING schieben: vorher gibt es keine Uhr, `do-timestamp` liefert keinen PTS, und der
                    // Compositor weist das Bild mit einem Fehler ab, der die Quelle dauerhaft anhält (gemessen 2026-12-11).
                    if m.appsrc.current_state() == gst::State::Playing {
                        let _ = m.appsrc.push_buffer(gst::Buffer::from_mut_slice(frame));
                    }
                }
                std::thread::sleep(period.saturating_sub(now.elapsed()));
            }
        });
        Painter { stop }
    }
}

impl Drop for Painter {
    fn drop(&mut self) {
        self.stop.store(true, Ordering::Relaxed);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn pixel(buf: &[u8], width: usize, x: usize, y: usize) -> [u8; 4] {
        let o = (y * width + x) * 4;
        [buf[o], buf[o + 1], buf[o + 2], buf[o + 3]]
    }

    #[test]
    fn full_scale_vertical_bar_is_green_below_and_red_on_top() {
        let now = Instant::now();
        let mut c = Channel::new(now);
        c.update(0.0, Duration::ZERO, now);
        let buf = draw(10, 120, Orientation::Vertical, &[c]);
        assert_eq!(buf.len(), 10 * 120 * 4);
        assert_eq!(pixel(&buf, 10, 3, 119), color(FLOOR_DB));
        assert_eq!(pixel(&buf, 10, 3, 0), color(0.0));
    }

    #[test]
    fn silent_horizontal_bar_shows_only_the_track() {
        let buf = draw(120, 10, Orientation::Horizontal, &[Channel::new(Instant::now()); 2]);
        assert_eq!(pixel(&buf, 120, 0, 0), TRACK);
        assert_eq!(pixel(&buf, 120, 0, 5), TRACK);
    }

    #[test]
    fn level_falls_with_time_and_hold_stays_then_expires() {
        let t0 = Instant::now();
        let mut c = Channel::new(t0);
        c.update(db(1.0), Duration::ZERO, t0);
        c.update(FLOOR_DB, Duration::from_millis(500), t0 + Duration::from_millis(500));
        assert_eq!((c.level, c.hold), (-12.0, 0.0));
        c.update(FLOOR_DB, Duration::from_secs(2), t0 + Duration::from_millis(2500));
        assert_eq!((c.level, c.hold), (FLOOR_DB, FLOOR_DB));
    }

    #[test]
    fn channel_selection_stays_inside_the_source() {
        let pick = |first, count, total| Channels { first, count }.select(total);
        assert_eq!(pick(0, None, 2), (0, 2));
        assert_eq!(pick(0, None, 64), (0, 16));
        assert_eq!(pick(2, Some(2), 8), (2, 2));
        assert_eq!(pick(7, Some(6), 8), (7, 1));
        assert_eq!(pick(9, Some(2), 2), (1, 1));
    }

    #[test]
    fn db_of_half_scale_is_minus_six() {
        assert!((db(0.5) + 6.02).abs() < 0.01);
        assert_eq!(db(0.0), FLOOR_DB);
        assert_eq!(db(2.0), 0.0);
    }
}
