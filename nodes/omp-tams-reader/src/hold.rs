//! Dauerausgang des Replay-Betriebs: die MXL-Flows bestehen, solange der Node läuft. Ein Takt gibt das **zuletzt
//! gelieferte Bild** (vorher Schwarz) und den anstehenden Ton (sonst Stille) aus. Die Wiedergaben liefern in diesen
//! Puffer, statt selbst MXL-Ausgänge auf- und abzubauen — ein angeschlossener Mischer verliert das Signal nie.
//! Preis: höchstens ein Bild bzw. ein Tonblock zusätzliche Verzögerung.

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
const LEAD_NS: u64 = 100_000_000;
/// Höchstens so viel Ton wird gepuffert; Älteres fällt weg (kein wachsender Versatz).
const AUDIO_MAX_S: usize = 1;
const BLOCK_SAMPLES: usize = 480;

/// Was die laufende Wiedergabe zuletzt geliefert hat.
#[derive(Default)]
pub struct Feed {
    picture: Mutex<Option<(gst::Buffer, gst::Caps)>>,
    audio: Mutex<VecDeque<u8>>,
}

impl Feed {
    pub fn picture(&self, buffer: gst::Buffer, caps: gst::Caps) {
        *self.picture.lock().expect("lock poisoned") = Some((buffer, caps));
    }
    pub fn audio(&self, bytes: &[u8], max: usize) {
        let mut q = self.audio.lock().expect("lock poisoned");
        q.extend(bytes);
        let over = q.len().saturating_sub(max);
        q.drain(..over);
    }
    /// Ton einer abgebrochenen Wiedergabe verwerfen.
    pub fn flush_audio(&self) {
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

/// Gibt Puffer im festen Raster aus, bis `stop`.
fn pace(pipeline: &gst::Pipeline, src: &gst_app::AppSrc, step_ns: u64, stop: &AtomicBool, mut next: impl FnMut() -> (gst::Buffer, gst::Caps)) {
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
        let (mut buffer, caps) = next();
        {
            let b = buffer.make_mut();
            b.set_pts(gst::ClockTime::from_nseconds(running));
            b.set_dts(gst::ClockTime::NONE);
            b.set_duration(gst::ClockTime::from_nseconds(step_ns));
            gst::ReferenceTimestampMeta::add(b, &tai_reference_caps(), gst::ClockTime::from_nseconds(at), gst::ClockTime::NONE);
        }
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
            pace(&p, &vsrc, period, &st, || fd.picture.lock().expect("lock poisoned").clone().unwrap_or_else(|| (black.clone(), black_caps.clone())));
        }));
        let (p, fd, st, step) = (pipeline.clone(), feed.clone(), stop.clone(), BLOCK_SAMPLES as u64 * 1_000_000_000 / f.sample_rate.max(1) as u64);
        threads.push(std::thread::spawn(move || {
            pace(&p, &asrc, step, &st, || (gst::Buffer::from_mut_slice(fd.take_audio(BLOCK_SAMPLES * bytes_per_frame)), audio_caps.clone()));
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
    fn audio_is_padded_with_silence_and_bounded() {
        let f = Feed::default();
        assert_eq!(f.take_audio(4), vec![0; 4]);
        f.audio(&[1, 2, 3, 4, 5, 6], 4);
        assert_eq!(f.take_audio(6), vec![3, 4, 5, 6, 0, 0], "Älteres fällt weg, Rest ist Stille");
        f.audio(&[9], 4);
        f.flush_audio();
        assert_eq!(f.take_audio(1), vec![0]);
    }
}
