//! MXL → H.264/AAC → Ausgang. Jede Änderung baut die Pipeline neu.
//!
//! ```text
//! MxlVideoInput ─ videoconvert ─ [videoscale] ─ x264enc ─ h264parse ─┐   RTMP: flvmux ─ rtmp2sink
//!                                                                    ├─► HLS:  hlssink2 (MPEG-TS-Segmente, RFC 8216)
//! MxlAudioInput ─ audioconvert ─ audioresample ─ avenc_aac ─ aacparse┘   DASH: mpegtsmux ─ fdsink ─► ffmpeg -f dash (fMP4)
//! ```
//!
//! DASH läuft über `ffmpeg`, weil das GStreamer-`dashsink` nur TS-Segmente brauchbar erzeugt (Browser-Player brauchen fMP4)
//! und alte Segmente nicht löscht.

use std::os::fd::AsRawFd;
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use gst::prelude::*;
use gstreamer as gst;
use omp_mediaio::mxl::{MxlAudioInput, MxlContext, MxlVideoInput};
use tokio::sync::mpsc::UnboundedSender;

use crate::config::{Mode, Settings};

#[derive(Clone)]
pub struct Shared {
    pub settings: Arc<Mutex<Settings>>,
    pub video_flow: Arc<Mutex<String>>,
    pub audio_flow: Arc<Mutex<String>>,
    pub reconfigure: Arc<AtomicBool>,
    /// `off` | `waiting` | `connecting` | `playing` | `error`
    pub state: Arc<Mutex<String>>,
    pub last_error: Arc<Mutex<String>>,
    pub reconnects: Arc<AtomicU64>,
    pub bitrate_kbps: Arc<AtomicU64>,
    pub frames: Arc<AtomicU64>,
}

impl Shared {
    pub fn new(settings: Settings) -> Self {
        Shared {
            settings: Arc::new(Mutex::new(settings)),
            video_flow: Arc::default(),
            audio_flow: Arc::default(),
            reconfigure: Arc::default(),
            state: Arc::new(Mutex::new("off".into())),
            last_error: Arc::default(),
            reconnects: Arc::default(),
            bitrate_kbps: Arc::default(),
            frames: Arc::default(),
        }
    }
    fn set_state(&self, s: &str) {
        *self.state.lock().expect("lock poisoned") = s.to_string();
    }
    fn set_error(&self, s: &str) {
        *self.last_error.lock().expect("lock poisoned") = s.to_string();
    }
}

#[derive(Clone)]
pub struct Config {
    pub domain: String,
    /// Stream-Key (nur aus Datei), an die RTMP-Adresse angehängt
    pub key_file: Option<String>,
    /// Verzeichnis für HLS-/DASH-Dateien (gehört allein diesem Node)
    pub dir: PathBuf,
    pub ffmpeg: String,
}

pub enum Event {
    Error(String),
}

fn make(factory: &str) -> Result<gst::Element, String> {
    gst::ElementFactory::make(factory).build().map_err(|e| format!("{factory}: {e}"))
}

struct Active {
    pipeline: gst::Pipeline,
    ffmpeg: Option<Child>,
    _video: MxlVideoInput,
    _audio: Option<MxlAudioInput>,
    /// kodierte Bytes (Bild + Ton)
    bytes: Arc<AtomicU64>,
}

impl Drop for Active {
    fn drop(&mut self) {
        let _ = self.pipeline.set_state(gst::State::Null);
        if let Some(mut c) = self.ffmpeg.take() {
            let _ = c.kill();
            let _ = c.wait();
        }
    }
}

/// Stream-Key lesen; die Datei darf nur für den Eigentümer lesbar sein.
pub fn read_key(path: &str) -> Result<String, String> {
    use std::os::unix::fs::PermissionsExt;
    let meta = std::fs::metadata(path).map_err(|e| format!("Stream-Key-Datei {path}: {e}"))?;
    if meta.permissions().mode() & 0o077 != 0 {
        return Err(format!("Stream-Key-Datei {path}: Rechte zu weit (0600 verlangt)"));
    }
    let key = std::fs::read_to_string(path).map_err(|e| format!("Stream-Key-Datei {path}: {e}"))?;
    Ok(key.trim().to_string())
}

/// Dateien eines früheren Laufs entfernen (nur unsere Endungen).
pub fn clean_dir(dir: &Path) {
    let Ok(entries) = std::fs::read_dir(dir) else { return };
    for e in entries.flatten() {
        let p = e.path();
        if matches!(p.extension().and_then(|x| x.to_str()), Some("m3u8" | "ts" | "mpd" | "m4s" | "tmp")) {
            let _ = std::fs::remove_file(p);
        }
    }
}

fn count(element: &gst::Element, bytes: &Arc<AtomicU64>, frames: Option<Arc<AtomicU64>>) -> Result<(), String> {
    let bytes = bytes.clone();
    element.static_pad("src").ok_or("Encoder ohne src")?.add_probe(gst::PadProbeType::BUFFER, move |_, info| {
        if let Some(gst::PadProbeData::Buffer(b)) = &info.data {
            bytes.fetch_add(b.size() as u64, Ordering::Relaxed);
            if let Some(f) = &frames {
                f.fetch_add(1, Ordering::Relaxed);
            }
        }
        gst::PadProbeReturn::Ok
    });
    Ok(())
}

fn build(config: &Config, shared: &Shared, ctx: &Arc<MxlContext>, st: &Settings, video_flow: &str, audio_flow: &str) -> Result<Active, String> {
    let pipeline = gst::Pipeline::new();
    let bytes = Arc::new(AtomicU64::new(0));
    let ffmpeg: Option<Child>;

    // Ziel (Multiplexer bzw. Sink mit eigenen Eingängen "video"/"audio" bzw. "sink_%d")
    let (mux, video_pad, audio_pad): (gst::Element, &str, &str) = match st.mode {
        Mode::Rtmp => {
            if st.url.is_empty() {
                return Err("kein RTMP-Ziel eingestellt".into());
            }
            let mux = make("flvmux")?;
            mux.set_property("streamable", true);
            let sink = make("rtmp2sink")?;
            let location = match &config.key_file {
                Some(f) => format!("{}/{}", st.url, read_key(f)?),
                None => st.url.clone(),
            };
            sink.set_property("location", &location);
            sink.set_property("sync", false);
            pipeline.add_many([&mux, &sink]).map_err(|e| format!("add: {e}"))?;
            mux.link(&sink).map_err(|e| format!("link Ziel: {e}"))?;
            ffmpeg = None;
            (mux, "video", "audio")
        }
        Mode::Hls => {
            std::fs::create_dir_all(&config.dir).map_err(|e| format!("{}: {e}", config.dir.display()))?;
            clean_dir(&config.dir);
            let sink = make("hlssink2")?;
            let path = |n: &str| config.dir.join(n).to_string_lossy().into_owned();
            sink.set_property("location", path("seg%05d.ts"));
            sink.set_property("playlist-location", path("index.m3u8"));
            sink.set_property("target-duration", st.segment_seconds);
            sink.set_property("playlist-length", 6u32);
            sink.set_property("max-files", 10u32);
            pipeline.add(&sink).map_err(|e| format!("add: {e}"))?;
            ffmpeg = None;
            (sink, "video", "audio")
        }
        Mode::Dash => {
            std::fs::create_dir_all(&config.dir).map_err(|e| format!("{}: {e}", config.dir.display()))?;
            clean_dir(&config.dir);
            let seg = st.segment_seconds.to_string();
            let mut child = Command::new(&config.ffmpeg)
                .args(["-hide_banner", "-loglevel", "error", "-nostdin", "-f", "mpegts", "-i", "pipe:0", "-c", "copy", "-tag:v", "avc1", "-tag:a", "mp4a", "-f", "dash"])
                .args(["-seg_duration", &seg, "-window_size", "6", "-extra_window_size", "3", "-use_template", "1", "-use_timeline", "1"])
                .arg(config.dir.join("manifest.mpd"))
                .stdin(Stdio::piped())
                .stdout(Stdio::null())
                .spawn()
                .map_err(|e| format!("{}: {e} (DASH braucht ffmpeg, OMP_FFMPEG)", config.ffmpeg))?;
            let fd = child.stdin.as_ref().ok_or("ffmpeg ohne stdin")?.as_raw_fd();
            ffmpeg = Some(child);
            let mux = make("mpegtsmux")?;
            let sink = make("fdsink")?;
            sink.set_property("fd", fd);
            sink.set_property("sync", false);
            pipeline.add_many([&mux, &sink]).map_err(|e| format!("add: {e}"))?;
            mux.link(&sink).map_err(|e| format!("link Ziel: {e}"))?;
            (mux, "sink_%d", "sink_%d")
        }
    };

    // Bild
    let video = MxlVideoInput::new(&pipeline, ctx.clone(), video_flow)?;
    let convert = make("videoconvert")?;
    let scale = make("videoscale")?;
    let mut caps = gst::Caps::builder("video/x-raw").field("format", "I420");
    if st.height > 0 {
        // Breite im Verhältnis 16:9, gerade Pixelzahl; abweichende Seitenverhältnisse bekommen Ränder
        let width = (st.height * 16 / 9 + 1) & !1;
        caps = caps.field("width", width as i32).field("height", (st.height & !1) as i32).field("pixel-aspect-ratio", gst::Fraction::new(1, 1));
    }
    let filter = make("capsfilter")?;
    filter.set_property("caps", caps.build());
    let x264 = make("x264enc")?;
    x264.set_property("bitrate", st.video_kbps);
    x264.set_property_from_str("tune", "zerolatency");
    x264.set_property_from_str("speed-preset", "veryfast");
    x264.set_property("key-int-max", 50u32);
    let h264 = make("h264parse")?;
    h264.set_property("config-interval", -1i32);
    let vqueue = make("queue")?;
    pipeline.add_many([&convert, &scale, &filter, &x264, &h264, &vqueue]).map_err(|e| format!("add: {e}"))?;
    gst::Element::link_many([&video.tail.clone(), &convert, &scale, &filter, &x264, &h264, &vqueue]).map_err(|e| format!("link Bild: {e}"))?;
    vqueue.link_pads(Some("src"), &mux, Some(video_pad)).map_err(|e| format!("link Bild → Ziel: {e}"))?;
    count(&x264, &bytes, Some(shared.frames.clone()))?;

    // Ton (optional)
    let audio = if audio_flow.is_empty() {
        None
    } else {
        let audio = MxlAudioInput::new(&pipeline, ctx.clone(), audio_flow)?;
        let conv = make("audioconvert")?;
        let res = make("audioresample")?;
        let two = make("capsfilter")?;
        two.set_property("caps", gst::Caps::builder("audio/x-raw").field("rate", 48_000i32).field("channels", gst::IntRange::new(1, 2)).build());
        let aac = make("avenc_aac")?;
        aac.set_property("bitrate", (st.audio_kbps * 1000) as i32);
        let parse = make("aacparse")?;
        let aqueue = make("queue")?;
        pipeline.add_many([&conv, &res, &two, &aac, &parse, &aqueue]).map_err(|e| format!("add: {e}"))?;
        gst::Element::link_many([&audio.tail.clone(), &conv, &res, &two, &aac, &parse, &aqueue]).map_err(|e| format!("link Ton: {e}"))?;
        aqueue.link_pads(Some("src"), &mux, Some(audio_pad)).map_err(|e| format!("link Ton → Ziel: {e}"))?;
        count(&aac, &bytes, None)?;
        Some(audio)
    };

    pipeline.set_state(gst::State::Playing).map_err(|e| format!("Playing: {e}"))?;
    Ok(Active { pipeline, ffmpeg, _video: video, _audio: audio, bytes })
}

fn problem(a: &mut Active) -> Option<String> {
    if let Some(c) = a.ffmpeg.as_mut()
        && let Ok(Some(status)) = c.try_wait()
    {
        return Some(format!("ffmpeg beendet ({status})"));
    }
    let msg = a.pipeline.bus()?.timed_pop_filtered(gst::ClockTime::from_mseconds(500), &[gst::MessageType::Error, gst::MessageType::Eos])?;
    match msg.view() {
        gst::MessageView::Error(e) => Some(format!("{}", e.error())),
        gst::MessageView::Eos(_) => Some("Strom beendet (EOS)".to_string()),
        _ => None,
    }
}

/// Wartet; `false` bei Ende, `true` auch dann, wenn neu eingestellt wurde.
fn pause(d: Duration, shutdown: &AtomicBool, hb: &AtomicU64, shared: &Shared) -> bool {
    let end = Instant::now() + d;
    while Instant::now() < end && !shared.reconfigure.load(Ordering::Relaxed) {
        if shutdown.load(Ordering::Relaxed) {
            return false;
        }
        hb.fetch_add(1, Ordering::Relaxed);
        std::thread::sleep(Duration::from_millis(200));
    }
    !shutdown.load(Ordering::Relaxed)
}

pub fn run(config: Config, shared: Shared, tx: UnboundedSender<Event>, shutdown: Arc<AtomicBool>, heartbeat: Arc<AtomicU64>) {
    let ctx = match gst::init().map_err(|e| format!("gst init: {e}")).and_then(|()| MxlContext::new(&config.domain)) {
        Ok(c) => Arc::new(c),
        Err(e) => {
            let _ = tx.send(Event::Error(e));
            return;
        }
    };
    let mut attempt = 0u32;
    while !shutdown.load(Ordering::Relaxed) {
        heartbeat.fetch_add(1, Ordering::Relaxed);
        shared.reconfigure.store(false, Ordering::Relaxed);
        shared.bitrate_kbps.store(0, Ordering::Relaxed);
        let st = shared.settings.lock().expect("lock poisoned").clone();
        let video = shared.video_flow.lock().expect("lock poisoned").clone();
        let audio = shared.audio_flow.lock().expect("lock poisoned").clone();
        if !st.enabled || video.is_empty() {
            shared.set_state(if st.enabled { "waiting" } else { "off" });
            if !st.enabled {
                shared.set_error("");
                clean_dir(&config.dir);
            }
            pause(Duration::from_millis(400), &shutdown, &heartbeat, &shared);
            continue;
        }
        shared.set_state("connecting");
        let failure = match build(&config, &shared, &ctx, &st, &video, &audio) {
            Err(e) => Some(e),
            Ok(mut active) => {
                let started = Instant::now();
                let mut prev = (0u64, Instant::now());
                let mut playing = false;
                let mut moved = (0u64, Instant::now());
                loop {
                    heartbeat.fetch_add(1, Ordering::Relaxed);
                    if shutdown.load(Ordering::Relaxed) || shared.reconfigure.load(Ordering::Relaxed) {
                        break None;
                    }
                    if let Some(p) = problem(&mut active) {
                        break Some(p);
                    }
                    let total = active.bytes.load(Ordering::Relaxed);
                    if !playing && total > 0 && started.elapsed() > Duration::from_secs(2) {
                        playing = true;
                        attempt = 0;
                        shared.set_state("playing");
                        shared.set_error("");
                    }
                    if !playing && started.elapsed() > Duration::from_secs(20) {
                        break Some("keine Daten am Ausgang (Quelle liefert nichts)".to_string());
                    }
                    if total != moved.0 {
                        moved = (total, Instant::now());
                    } else if playing && moved.1.elapsed() > Duration::from_secs(10) {
                        break Some("seit 10 s keine Daten mehr (Quelle steht)".to_string());
                    }
                    let dt = prev.1.elapsed();
                    if dt >= Duration::from_secs(2) {
                        shared.bitrate_kbps.store(((total - prev.0) as f64 * 8.0 / 1000.0 / dt.as_secs_f64()) as u64, Ordering::Relaxed);
                        prev = (total, Instant::now());
                    }
                }
            }
        };
        let Some(failure) = failure else {
            attempt = 0;
            continue;
        };
        // Adressen mit Key dürfen nicht in Meldungen auftauchen
        let failure = match config.key_file.as_deref().and_then(|f| read_key(f).ok()) {
            Some(k) if !k.is_empty() => failure.replace(&k, "***"),
            _ => failure,
        };
        shared.reconnects.fetch_add(1, Ordering::Relaxed);
        shared.set_error(&failure);
        shared.set_state("error");
        let _ = tx.send(Event::Error(format!("{failure} — neuer Versuch")));
        pause(Duration::from_secs(1 << attempt.min(5)), &shutdown, &heartbeat, &shared);
        attempt = attempt.saturating_add(1);
    }
    clean_dir(&config.dir);
}
