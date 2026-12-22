//! Dauerausgang des Replay-Betriebs: die MXL-Flows bestehen, solange der Node läuft. Ein Takt gibt das **zuletzt
//! gelieferte Bild** (vorher Schwarz) und den anstehenden Ton (sonst Stille) aus. Die Wiedergaben liefern in diesen
//! Puffer, statt selbst MXL-Ausgänge auf- und abzubauen — ein angeschlossener Mischer verliert das Signal nie.
//! Die Bilder werden nach ihrer Ausgabezeit zugeordnet (nicht „das neueste“), sonst schwebten zwei Takte gegeneinander
//! und es gäbe doppelte und fehlende Bilder. Preis: rund 0,1 s zusätzliche Verzögerung.

use crate::lane;
use crate::plan;
use gstreamer as gst;
use gstreamer::prelude::*;
use gstreamer_app as gst_app;
use omp_mediaio::Output;
use omp_mediaio::mxl::{MxlAudioOutput, MxlContext, MxlVideoOutput, tai_reference_caps};
use omp_mediaio::timebase::{tai_now_ns, tai_to_running};
use std::collections::VecDeque;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::thread::JoinHandle;

/// Vorlauf, mit dem der Takt der Uhr voraus schreibt.
const LEAD_NS: u64 = 60_000_000;
/// So viele noch nicht gezeigte Bilder werden höchstens gehalten.
const PICTURES_MAX: usize = 16;
/// Höchstens so viel Ton wird gepuffert; Älteres fällt weg (kein wachsender Versatz).
const AUDIO_MAX_S: usize = 1;
const BLOCK_SAMPLES: usize = 480;

/// Was die laufende Wiedergabe zuletzt geliefert hat.
type Picture = (gst::Buffer, gst::Caps);

#[derive(Default)]
struct Pictures {
    /// (Ausgabezeit der Wiedergabe, Bild)
    queue: VecDeque<(u64, Picture)>,
    shown: Option<Picture>,
}

#[derive(Default)]
pub struct Feed {
    pictures: Mutex<Pictures>,
    audio: Mutex<VecDeque<u8>>,
}

impl Feed {
    /// Ein Bild der Wiedergabe; seine Ausgabezeit steht als TAI im Puffer.
    pub fn picture(&self, buffer: gst::Buffer, caps: gst::Caps) {
        let tai = buffer.meta::<gst::ReferenceTimestampMeta>().map_or(0, |m| m.timestamp().nseconds());
        let mut p = self.pictures.lock().expect("lock poisoned");
        p.queue.push_back((tai, (buffer, caps)));
        let over = p.queue.len().saturating_sub(PICTURES_MAX);
        p.queue.drain(..over);
    }
    /// Das jüngste Bild, dessen Ausgabezeit bis `cutoff` liegt; sonst das zuletzt gezeigte.
    fn picture_for(&self, cutoff: u64) -> Option<Picture> {
        let mut p = self.pictures.lock().expect("lock poisoned");
        while p.queue.front().is_some_and(|(tai, _)| *tai <= cutoff) {
            p.shown = p.queue.pop_front().map(|(_, picture)| picture);
        }
        p.shown.clone()
    }
    pub fn audio(&self, bytes: &[u8], max: usize) {
        let mut q = self.audio.lock().expect("lock poisoned");
        q.extend(bytes);
        let over = q.len().saturating_sub(max);
        q.drain(..over);
    }
    /// Ton einer abgebrochenen Wiedergabe verwerfen.
    pub fn flush(&self) {
        self.pictures.lock().expect("lock poisoned").queue.clear();
        self.audio.lock().expect("lock poisoned").clear();
    }
    /// Genau `len` Byte: Anstehendes, mit Stille aufgefüllt.
    fn take_audio(&self, len: usize) -> Vec<u8> {
        let mut q = self.audio.lock().expect("lock poisoned");
        let n = len.min(q.len());
        let mut out: Vec<u8> = q.drain(..n).collect();
        out.resize(len, 0);
        out
    }
}

pub struct Format {
    pub video_flow_id: String,
    pub audio_flow_id: String,
    pub label: String,
    pub width: u32,
    pub height: u32,
    pub fps_num: u32,
    pub fps_den: u32,
    pub sample_rate: u32,
    pub channels: u32,
}

pub struct Hold {
    pub feed: Arc<Feed>,
    pub audio_max: usize,
    pipeline: gst::Pipeline,
    stop: Arc<AtomicBool>,
    threads: Vec<JoinHandle<()>>,
    _video: MxlVideoOutput,
    _audio: MxlAudioOutput,
}

fn source(pipeline: &gst::Pipeline) -> Result<(gst_app::AppSrc, gst::Element), String> {
    let src = gst_app::AppSrc::builder().format(gst::Format::Time).is_live(true).block(true).max_bytes(1 << 20).build();
    let ident = gst::ElementFactory::make("identity").property("sync", true).build().map_err(|e| e.to_string())?;
    pipeline.add_many([src.upcast_ref::<gst::Element>(), &ident]).map_err(|e| e.to_string())?;
    src.link(&ident).map_err(|e| e.to_string())?;
    Ok((src, ident))
}

/// Setzt Zeit und Ausgabe-TAI. Ein gehaltenes Bild trägt noch die TAI der Wiedergabe: die muss weg, sonst schriebe
/// der MXL-Ausgang es immer wieder an dieselbe Stelle und der Flow stünde still.
fn stamp(b: &mut gst::BufferRef, running: u64, step_ns: u64, tai: u64) {
    b.set_pts(gst::ClockTime::from_nseconds(running));
    b.set_dts(gst::ClockTime::NONE);
    b.set_duration(gst::ClockTime::from_nseconds(step_ns));
    while let Some(old) = b.meta_mut::<gst::ReferenceTimestampMeta>() {
        if old.remove().is_err() {
            break;
        }
    }
    gst::ReferenceTimestampMeta::add(b, &tai_reference_caps(), gst::ClockTime::from_nseconds(tai), gst::ClockTime::NONE);
}

/// Gibt Puffer im festen Raster aus, bis `stop`.
fn pace(pipeline: &gst::Pipeline, src: &gst_app::AppSrc, step_ns: u64, stop: &AtomicBool, mut next: impl FnMut(u64) -> (gst::Buffer, gst::Caps)) {
    let mut at = tai_now_ns() + LEAD_NS;
    let mut current: Option<gst::Caps> = None;
    while !stop.load(Ordering::Relaxed) {
        let now = tai_now_ns();
        if at < now || at > now + 10 * LEAD_NS {
            at = now + LEAD_NS;
        }
        let running = pipeline.clock().zip(pipeline.base_time()).and_then(|(c, base)| tai_to_running(at, base.nseconds(), c.time().nseconds(), tai_now_ns(), 0));
        let Some(running) = running else {
            std::thread::sleep(std::time::Duration::from_millis(10));
            continue;
        };
        let (mut buffer, caps) = next(at);
        stamp(buffer.make_mut(), running, step_ns, at);
        if current.as_ref() != Some(&caps) {
            src.set_caps(Some(&caps));
            current = Some(caps);
        }
        if src.push_buffer(buffer).is_err() {
            return;
        }
        at += step_ns;
        // nicht weiter als den Vorlauf vorausschreiben
        let ahead = at.saturating_sub(tai_now_ns());
        if ahead > LEAD_NS {
            std::thread::sleep(std::time::Duration::from_nanos(ahead - LEAD_NS));
        }
    }
}

impl Hold {
    pub fn start(ctx: &Arc<MxlContext>, f: &Format) -> Result<Hold, String> {
        let pipeline = gst::Pipeline::new();
        let (vsrc, vident) = source(&pipeline)?;
        // Platz für den ganzen Vorlauf, sonst bestimmte die volle Warteschlange den Zeitpunkt der Bildwahl
        vsrc.set_max_bytes(u64::from(f.width) * u64::from(f.height) * 3 / 2 * 6);
        let (asrc, aident) = source(&pipeline)?;
        let video = MxlVideoOutput::new(&pipeline, &vident, ctx.clone(), &f.video_flow_id, &f.label, f.width, f.height, f.fps_num, f.fps_den, Arc::new(AtomicU64::new(0)))?;
        video.set_active(true);
        let audio = MxlAudioOutput::new(&pipeline, &aident, ctx.clone(), &f.audio_flow_id, &f.label, f.sample_rate, f.channels)?;
        audio.set_active(true);
        pipeline.set_state(gst::State::Playing).map_err(|e| format!("Dauerausgang starten: {e}"))?;

        let feed = Arc::new(Feed::default());
        let stop = Arc::new(AtomicBool::new(false));
        let black_caps = gst::Caps::builder("video/x-raw")
            .field("format", "I420")
            .field("width", f.width as i32)
            .field("height", f.height as i32)
            .field("framerate", gst::Fraction::new(f.fps_num as i32, f.fps_den.max(1) as i32))
            .field("pixel-aspect-ratio", gst::Fraction::new(1, 1))
            .build();
        let black = lane::black_i420(&black_caps).ok_or("Schwarzbild nicht erzeugbar")?;
        let audio_caps = gst::Caps::builder("audio/x-raw")
            .field("format", "F32LE")
            .field("layout", "interleaved")
            .field("rate", f.sample_rate as i32)
            .field("channels", f.channels as i32)
            .field("channel-mask", gst::Bitmask::new(if f.channels == 2 { 3 } else { 0 }))
            .build();
        let bytes_per_frame = 4 * f.channels.max(1) as usize;
        let mut threads = Vec::new();
        let (p, fd, st, period) = (pipeline.clone(), feed.clone(), stop.clone(), plan::period_ns(f.fps_num, f.fps_den) as u64);
        threads.push(std::thread::spawn(move || {
            // ein Bild Abstand hinter dem Vorlauf: die Wiedergabe liefert ihr Bild zu dessen Ausgabezeit
            pace(&p, &vsrc, period, &st, |at| fd.picture_for(at.saturating_sub(LEAD_NS + period)).unwrap_or_else(|| (black.clone(), black_caps.clone())));
        }));
        let (p, fd, st, step) = (pipeline.clone(), feed.clone(), stop.clone(), BLOCK_SAMPLES as u64 * 1_000_000_000 / f.sample_rate.max(1) as u64);
        threads.push(std::thread::spawn(move || {
            pace(&p, &asrc, step, &st, |_| (gst::Buffer::from_mut_slice(fd.take_audio(BLOCK_SAMPLES * bytes_per_frame)), audio_caps.clone()));
        }));
        let audio_max = AUDIO_MAX_S * f.sample_rate as usize * bytes_per_frame;
        Ok(Hold { feed, audio_max, pipeline, stop, threads, _video: video, _audio: audio })
    }
}

impl Drop for Hold {
    fn drop(&mut self) {
        self.stop.store(true, Ordering::Relaxed);
        let _ = self.pipeline.set_state(gst::State::Null);
        for t in self.threads.drain(..) {
            let _ = t.join();
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_held_picture_gets_exactly_the_new_output_time() {
        gst::init().unwrap();
        let mut held = gst::Buffer::with_size(4).unwrap();
        stamp(held.make_mut(), 1, 40, 1000);
        let mut again = held.clone();
        stamp(again.make_mut(), 2, 40, 2000);
        let times: Vec<u64> = again.iter_meta::<gst::ReferenceTimestampMeta>().map(|m| m.timestamp().nseconds()).collect();
        assert_eq!(times, vec![2000]);
    }

    #[test]
    fn pictures_follow_their_output_time_not_the_arrival() {
        gst::init().unwrap();
        let f = Feed::default();
        let caps = gst::Caps::builder("video/x-raw").build();
        let at = |tai: u64, byte: u8| {
            let mut b = gst::Buffer::from_slice([byte]);
            stamp(b.make_mut(), 0, 40, tai);
            f.picture(b, caps.clone());
        };
        let shown = |cutoff| f.picture_for(cutoff).map(|(b, _)| b.map_readable().unwrap()[0]);
        assert_eq!(shown(100), None);
        at(100, 1);
        at(140, 2);
        assert_eq!(shown(99), None);
        assert_eq!(shown(100), Some(1), "zwei Bilder liegen vor, gezeigt wird das fällige");
        assert_eq!(shown(139), Some(1));
        assert_eq!(shown(140), Some(2));
        assert_eq!(shown(500), Some(2), "das letzte Bild bleibt stehen");
    }

    #[test]
    fn audio_is_padded_with_silence_and_bounded() {
        let f = Feed::default();
        assert_eq!(f.take_audio(4), vec![0; 4]);
        f.audio(&[1, 2, 3, 4, 5, 6], 4);
        assert_eq!(f.take_audio(6), vec![3, 4, 5, 6, 0, 0], "Älteres fällt weg, Rest ist Stille");
        f.audio(&[9], 4);
        f.flush();
        assert_eq!(f.take_audio(1), vec![0]);
    }
}
