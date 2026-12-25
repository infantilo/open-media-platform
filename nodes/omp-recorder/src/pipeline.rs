//! GStreamer-Pipeline von `omp-recorder` (`UMSETZUNG.md` C22,
//! `ARCHITECTURE.md` §24.7): zwei unabhängige MXL-Receiver (Video/Audio,
//! IS-05-PATCH-wählbar wie bei `omp-viewer`, C6) — aber anders als dort
//! bauen `ConnectVideo`/`ConnectAudio` **keine** Lese-Pipeline auf, sie
//! merken sich nur den zuletzt gewählten `flow_id`. Die eigentliche
//! Lese-/Encode-/Mux-Pipeline entsteht ausschließlich zwischen
//! `record.start`/`record.stop` — "warm, unabonniert" bis zum Start,
//! dasselbe Muster, das für Hot-Standby vorgesehen ist
//! (`docs/END-GOAL-FEATURES.md` §7.4 Teil 4): kein Rendering-/Lese-
//! Overhead im Leerlauf, kein dynamisches Pad-Relinking einer laufenden
//! Pipeline (Projekt-Konvention: bei jeder Zustandsänderung komplett neu
//! aufbauen, s. `omp-viewer`/`omp-switcher`).
//!
//! Encoder-/Muxer-Wahl spiegelt PIPELINE CONTROLLERs `lib/OutputEngine.js`
//! `file`-Sink 1:1 (Muster übernommen, nicht geraten — `UMSETZUNG.md` §0
//! Punkt 9): `x264enc tune=zerolatency speed-preset=veryfast bitrate=…
//! key-int-max=50 ! h264parse config-interval=1` für Video, `avenc_aac
//! bitrate=192000 ! aacparse` für Audio, `matroskamux streamable=true`
//! als Muxer. `streamable=true` ist hier bewusst wichtig: anders als
//! `mp4mux` braucht Matroska keinen abschließenden Header-Rewrite mit
//! bekannter Gesamtdauer — die Datei bleibt auch bei einem harten
//! Prozess-Abbruch (kein vorheriges `record.stop()`) abspielbar, nicht
//! nur bei sauberem EOS. `record.stop()` schickt trotzdem ein echtes EOS
//! und wartet bis zu drei Sekunden darauf (gleiche Frist wie PIPELINE
//! CONTROLLERs `pipeline.stop(3000)`), bevor es die Pipeline hart auf
//! `Null` setzt — sauberer Regelfall, robuster Rückfall.

use std::path::{Component, Path, PathBuf};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::mpsc::{Receiver, Sender};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use crate::audio_plan::{self, AudioPlan};
use gst::prelude::*;
use gstreamer as gst;
use omp_mediaio::mxl::{MxlAudioInput, MxlContext, MxlVideoInput};
use tokio::sync::mpsc::UnboundedSender as TokioUnboundedSender;
use tokio::sync::oneshot;

const VIDEO_BITRATE_KBPS: u32 = 4000;
const AUDIO_BITRATE_BPS: i32 = 192_000;
const STOP_EOS_TIMEOUT: Duration = Duration::from_secs(3);
const COMMAND_POLL_INTERVAL: Duration = Duration::from_millis(200);


/// Diagnose (`OMP_AV_MARKER_TAP=1`, mit der Marker-Quelle von `omp-source`): misst direkt hinter
/// den MXL-Eingängen die PTS-Differenz Ton-Tick − Marker-Bild und gibt den Median beim Stoppen
/// aus (`Drop` des Tap) — trennt Lese-Kette von Encoder/Muxer (Lip-Sync-Suche 2026-10-05).
struct MarkerTap {
    vflips: Arc<Mutex<Vec<u64>>>,
    aticks: Arc<Mutex<Vec<u64>>>,
}

impl MarkerTap {
    fn attach(video_tail: Option<&gst::Element>, audio_tail: Option<&gst::Element>) -> Option<MarkerTap> {
        if !std::env::var("OMP_AV_MARKER_TAP").is_ok_and(|v| v == "1") {
            return None;
        }
        let vflips = Arc::new(Mutex::new(Vec::new()));
        let aticks = Arc::new(Mutex::new(Vec::new()));
        if let Some(pad) = video_tail.and_then(|e| e.static_pad("src")) {
            let v = vflips.clone();
            let bright = Arc::new(AtomicBool::new(false));
            pad.add_probe(gst::PadProbeType::BUFFER, move |_pad, info| {
                if let Some(gst::PadProbeData::Buffer(b)) = &info.data
                    && let (Some(pts), Ok(map)) = (b.pts(), b.map_readable())
                {
                    let n = map.len().min(1 << 15);
                    let mean = map[..n].iter().map(|&x| x as f64).sum::<f64>() / n as f64;
                    let now_bright = mean > 100.0;
                    if now_bright && !bright.swap(now_bright, Ordering::Relaxed) {
                        v.lock().unwrap().push(pts.nseconds());
                    } else {
                        bright.store(now_bright, Ordering::Relaxed);
                    }
                }
                gst::PadProbeReturn::Ok
            });
        }
        if let Some(pad) = audio_tail.and_then(|e| e.static_pad("src")) {
            let a = aticks.clone();
            let quiet = Arc::new(std::sync::atomic::AtomicU64::new(u64::MAX / 2));
            pad.add_probe(gst::PadProbeType::BUFFER, move |pad, info| {
                if let Some(gst::PadProbeData::Buffer(b)) = &info.data
                    && let (Some(pts), Ok(map)) = (b.pts(), b.map_readable())
                {
                    let ch = pad.current_caps().and_then(|c| c.structure(0).and_then(|s| s.get::<i32>("channels").ok())).unwrap_or(1).max(1) as usize;
                    for (i, c) in map.chunks_exact(4 * ch).enumerate() {
                        let x = f32::from_le_bytes(c[..4].try_into().unwrap());
                        if x.abs() > 0.05 {
                            if quiet.load(Ordering::Relaxed) > 24_000 {
                                a.lock().unwrap().push(pts.nseconds() + i as u64 * 1_000_000_000 / 48_000);
                            }
                            quiet.store(0, Ordering::Relaxed);
                        } else {
                            quiet.fetch_add(1, Ordering::Relaxed);
                        }
                    }
                }
                gst::PadProbeReturn::Ok
            });
        }
        Some(MarkerTap { vflips, aticks })
    }
}

impl Drop for MarkerTap {
    fn drop(&mut self) {
        let (v, a) = (self.vflips.lock().unwrap(), self.aticks.lock().unwrap());
        let mut d: Vec<f64> = a.iter().filter_map(|t| v.iter().min_by_key(|f| (**f as i64 - *t as i64).abs()).map(|f| (*t as i64 - *f as i64) as f64 / 1e6)).filter(|d| d.abs() < 500.0).collect();
        d.sort_by(|x, y| x.partial_cmp(y).unwrap());
        eprintln!("MARKERTAP flips={} ticks={} median PTS_a - PTS_v = {:.1} ms", v.len(), a.len(), d.get(d.len() / 2).copied().unwrap_or(f64::NAN));
    }
}

pub struct Config {
    pub domain: String,
    pub media_dir: String,
    /// Anzahl der Audio-Receiver (Kapitel 45): Eingang 1 = Hauptquelle, weitere für zusätzliche Quellen im Kanalplan.
    pub audio_inputs: usize,
}

pub enum Event {
    /// Nicht fatal für den Node-Prozess (anders als bei `omp-viewer`
    /// o. Ä. läuft `omp-recorder` bei einem Aufnahme-Fehler einfach mit
    /// `record.status == "error"` weiter) — nur zur NATS-Alarmierung
    /// (`handle.publish_alert`, `main.rs`).
    Warning(String),
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum RecordStatus {
    Idle,
    Recording,
    Error,
}

impl RecordStatus {
    pub fn as_str(self) -> &'static str {
        match self {
            RecordStatus::Idle => "idle",
            RecordStatus::Recording => "recording",
            RecordStatus::Error => "error",
        }
    }
}

enum Command {
    ConnectVideo(String),
    DisconnectVideo,
    ConnectAudio(usize, String),
    DisconnectAudio(usize),
    StartRecording(String, Option<String>, Option<String>, String, Sender<Result<(), String>>),
    StopRecording(Sender<Result<(), String>>),
}

/// Griff für den async Node-Lifecycle (`main.rs`): reine Befehls-
/// Weiterleitung an den Pipeline-Thread, plus lock-freies Auslesen von
/// Status/Dauer für die `ParamStore::get`-Antworten.
#[derive(Clone)]
pub struct PipelineHandle {
    commands: Sender<Command>,
    status: Arc<Mutex<RecordStatus>>,
    started_at: Arc<Mutex<Option<Instant>>>,
    frozen_duration_ms: Arc<AtomicU64>,
    flowed: Arc<AtomicBool>,
}

impl PipelineHandle {
    pub fn connect_video(&self, flow_id: String) {
        let _ = self.commands.send(Command::ConnectVideo(flow_id));
    }

    pub fn disconnect_video(&self) {
        let _ = self.commands.send(Command::DisconnectVideo);
    }

    pub fn connect_audio(&self, input: usize, flow_id: String) {
        let _ = self.commands.send(Command::ConnectAudio(input, flow_id));
    }

    pub fn disconnect_audio(&self, input: usize) {
        let _ = self.commands.send(Command::DisconnectAudio(input));
    }

    /// Blockiert (Pipeline-Thread braucht nur wenige ms für den
    /// Pipeline-Aufbau) — `ParamStore::invoke` ist selbst synchron
    /// (`tiny_http`, ein Request nach dem anderen je Node-Prozess, s.
    /// `omp-node-sdk/src/server.rs`), ein kurzer Block hier ist also
    /// unbedenklich.
    pub fn start_recording(&self, file_name: String, mca_plan: Option<String>, audio_plan: Option<String>, profile: String) -> Result<(), String> {
        let (reply_tx, reply_rx) = std::sync::mpsc::channel();
        self.commands
            .send(Command::StartRecording(file_name, mca_plan, audio_plan, profile, reply_tx))
            .map_err(|_| "Pipeline-Thread nicht erreichbar".to_string())?;
        reply_rx
            .recv()
            .map_err(|_| "Pipeline-Thread hat nicht geantwortet".to_string())?
    }

    /// Blockiert bis zu `STOP_EOS_TIMEOUT` (EOS-Bestätigung abwarten,
    /// s. Moduldoku oben) — bewusst in Kauf genommene kurze Blockade
    /// aller anderen Anfragen an diesen Node-Prozess währenddessen,
    /// gleiche Abwägung wie bei PIPELINE CONTROLLERs `pipeline.stop(3000)`.
    pub fn stop_recording(&self) -> Result<(), String> {
        let (reply_tx, reply_rx) = std::sync::mpsc::channel();
        self.commands
            .send(Command::StopRecording(reply_tx))
            .map_err(|_| "Pipeline-Thread nicht erreichbar".to_string())?;
        reply_rx
            .recv()
            .map_err(|_| "Pipeline-Thread hat nicht geantwortet".to_string())?
    }

    pub fn status(&self) -> RecordStatus {
        *self.status.lock().expect("lock poisoned")
    }

    pub fn duration_ms(&self) -> u64 {
        match *self.started_at.lock().expect("lock poisoned") {
            Some(t) => t.elapsed().as_millis() as u64,
            None => self.frozen_duration_ms.load(Ordering::Relaxed),
        }
    }

    /// "media-ready" (ARCHITECTURE.md §5 Punkt 6): true, sobald seit dem
    /// letzten `record.start` mindestens ein echter Buffer den Muxer
    /// erreicht hat — false im Leerlauf (kein Sender-Pendant hier, s.
    /// `senders: vec![]` in `main.rs`) und direkt nach jedem Start, bis
    /// nachgewiesen.
    pub fn media_ready(&self) -> bool {
        self.flowed.load(Ordering::Relaxed)
    }
}

struct ActiveRecording {
    pipeline: gst::Pipeline,
    // Nur am Leben halten (Reader-Threads hängen an diesen Werten, s.
    // `MxlVideoInput`/`MxlAudioInput`-Doku in `omp-mediaio`) — nie
    // gelesen.
    _video_input: Option<MxlVideoInput>,
    _audio_inputs: Vec<MxlAudioInput>,
    _marker_tap: Option<MarkerTap>,
    gaps: crate::gaps::GapLog,
    /// MXF-Ausgabe: Zieldatei + Label-Plan, der nach dem Finalisieren per Injektor
    /// (`omp-mxf-mca`, Kap. 33.2) in die Datei geschrieben wird — `mxfmux` selbst
    /// schreibt keine MCA-Sub-Descriptors.
    mca: Option<(PathBuf, omp_mxf_mca::inject::Plan)>,
}

/// Aufnahmeprofil: das bisherige H.264 (x264, lange GOP) oder AVC-Intra (nur Intraframes, 10 Bit 4:2:2, MXF mit Einzelspur-Ton).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum VideoProfile {
    H264,
    /// AVC-Intra Class 50/100/200 (SMPTE RDD 32; `x264enc` mit `avcintra-class`). Class 100 gilt auch für 1080/50p (rund
    /// 230 Mbit/s), Class 200 verdoppelt das. Die Klasse prüft x264 gegen Auflösung und Bildrate selbst.
    AvcIntra(u32),
}

impl VideoProfile {
    /// Anzahl der Tonspuren, wenn ohne Kanalplan aufgenommen wird: AVC-Intra-Produktionsdateien tragen 16 Einzelspuren.
    pub const AVCI_DEFAULT_TRACKS: usize = 16;

    pub fn parse(text: &str) -> Result<VideoProfile, String> {
        match text.trim().to_ascii_lowercase().as_str() {
            "" | "h264" => Ok(VideoProfile::H264),
            "avci50" => Ok(VideoProfile::AvcIntra(50)),
            "avci100" => Ok(VideoProfile::AvcIntra(100)),
            "avci200" => Ok(VideoProfile::AvcIntra(200)),
            other => Err(format!("unbekanntes Aufnahmeprofil {other:?} (h264, avci50, avci100, avci200)")),
        }
    }
}

/// Kanalplan für AVC-Intra ohne eigenen Plan: die Kanäle des ersten Audio-Eingangs der Reihe nach, der Rest Stille, insgesamt
/// [`VideoProfile::AVCI_DEFAULT_TRACKS`] Spuren.
fn default_avci_plan(input_channels: u32) -> AudioPlan {
    let channels = (0..VideoProfile::AVCI_DEFAULT_TRACKS)
        .map(|i| {
            if (i as u32) < input_channels {
                audio_plan::OutChannel { input: Some(0), channel: i, gain_db: 0.0 }
            } else {
                audio_plan::OutChannel { input: None, channel: 0, gain_db: 0.0 }
            }
        })
        .collect();
    AudioPlan { channels }
}

fn is_mxf(path: &Path) -> bool {
    path.extension().is_some_and(|e| e.eq_ignore_ascii_case("mxf"))
}

/// Nimmt einen vom Operator frei eingegebenen Dateinamen (`record.start`-
/// Methodenargument, über die generische Parameter-Panel-`prompt()` im
/// UI oder direkt per HTTP) entgegen und liefert einen sicheren
/// Zielpfad **innerhalb** von `media_dir` — Pfad-Traversal (`../…`,
/// absolute Pfade) wird verworfen, nicht toleriert. Hängt `.mkv` an,
/// falls der Nutzer keine Endung mitgegeben hat.
fn safe_target_path(media_dir: &str, file_name: &str) -> Result<PathBuf, String> {
    let requested = Path::new(file_name);
    let base = requested
        .file_name()
        .ok_or_else(|| "Dateiname leer oder ungültig".to_string())?;
    // `Path::file_name()` liefert bereits nur die letzte Komponente
    // (kein "/", kein "..") — trotzdem defensiv die volle Komponenten-
    // liste prüfen, falls sich das Verhalten je ändert.
    if requested.components().any(|c| {
        matches!(
            c,
            Component::ParentDir | Component::RootDir | Component::Prefix(_)
        )
    }) {
        return Err("Dateiname darf keine Pfadangaben enthalten".to_string());
    }
    let mut path = PathBuf::from(media_dir);
    path.push(base);
    if path.extension().is_none() {
        path.set_extension("mkv");
    }
    Ok(path)
}

/// Liegt die Medien-ID (Dateiname) in einem der Verzeichnisse schon als Datei vor? (Kein Überschreiben ohne Absicht.)
pub fn existing_clip(dirs: &[&str], file_name: &str) -> Option<PathBuf> {
    dirs.iter()
        .filter(|d| !d.trim().is_empty())
        .filter_map(|d| safe_target_path(d, file_name).ok())
        .find(|p| p.is_file())
}

/// Hängt `n` Mono-Spuren (24 Bit PCM) hinter `source` (F32LE, `n` Kanäle) an den MXF-Muxer: `tee`, je Spur eine Ein-Kanal-Matrix auf
/// den Kanal der Spur, ein eigener `bwf_audio_sink_%u`. Die Muxer-Pads werden in Spurreihenfolge angefordert (Spur 1 = Kanal 1).
/// Gibt den Ausgang der ersten Spur zurück (für die „es fließt“-Messung).
fn arm_tracks(pipeline: &gst::Pipeline, muxer: &gst::Element, source: &gst::Element, n: usize) -> Result<gst::Pad, String> {
    let tee = gst::ElementFactory::make("tee").build().map_err(|e| format!("tee (Tonspuren): {e}"))?;
    pipeline.add(&tee).map_err(|e| format!("add tee: {e}"))?;
    source.link(&tee).map_err(|e| format!("link Tonquelle zu tee: {e}"))?;
    let mut first: Option<gst::Pad> = None;
    for k in 0..n {
        let q_in = gst::ElementFactory::make("queue").build().map_err(|e| format!("queue (Spur {}): {e}", k + 1))?;
        let matrix = gst::ElementFactory::make("audiomixmatrix").build().map_err(|e| format!("audiomixmatrix (Spur {}): {e}", k + 1))?;
        matrix.set_property("in-channels", n as u32);
        matrix.set_property("out-channels", 1u32);
        let row: Vec<f64> = (0..n).map(|c| if c == k { 1.0 } else { 0.0 }).collect();
        matrix.set_property("matrix", gst::Array::new([gst::Array::new(row)]));
        let convert = gst::ElementFactory::make("audioconvert").build().map_err(|e| format!("audioconvert (Spur {}): {e}", k + 1))?;
        let pcm = gst::ElementFactory::make("capsfilter")
            .property("caps", gst::Caps::builder("audio/x-raw").field("format", "S24LE").field("layout", "interleaved").field("channels", 1i32).build())
            .build()
            .map_err(|e| format!("capsfilter (Spur {}): {e}", k + 1))?;
        let q_out = gst::ElementFactory::make("queue").build().map_err(|e| format!("queue (Spur {}): {e}", k + 1))?;
        pipeline.add_many([&q_in, &matrix, &convert, &pcm, &q_out]).map_err(|e| format!("add Spur {}: {e}", k + 1))?;
        let tee_pad = tee.request_pad_simple("src_%u").ok_or("tee: kein Pad")?;
        tee_pad.link(&q_in.static_pad("sink").ok_or("queue ohne sink")?).map_err(|e| format!("link tee zu Spur {}: {e}", k + 1))?;
        gst::Element::link_many([&q_in, &matrix, &convert, &pcm, &q_out]).map_err(|e| format!("link Spur {}: {e}", k + 1))?;
        let mux_pad = muxer.request_pad_simple("bwf_audio_sink_%u").ok_or("muxer: kein Audio-Pad")?;
        let out = q_out.static_pad("src").ok_or("queue ohne src")?;
        out.link(&mux_pad).map_err(|e| format!("link Spur {} zum Muxer: {e}", k + 1))?;
        if first.is_none() {
            first = Some(out);
        }
    }
    first.ok_or_else(|| "keine Tonspur".to_string())
}

fn build(
    context: &Arc<MxlContext>,
    video_flow_id: Option<&str>,
    audio_flow_ids: &[Option<String>],
    media_dir: &str,
    file_name: &str,
    mca_plan: Option<&str>,
    audio_plan: Option<&str>,
    profile: &str,
    flowed: Arc<AtomicBool>,
) -> Result<ActiveRecording, String> {
    let target = safe_target_path(media_dir, file_name)?;
    let mxf = is_mxf(&target);
    let plan = match mca_plan.map(str::trim).filter(|p| !p.is_empty()) {
        None => None,
        Some(_) if !mxf => return Err("MCA-Labels brauchen eine .mxf-Zieldatei".to_string()),
        Some(text) => Some(omp_mxf_mca::inject::Plan::from_json(text).map_err(|e| format!("MCA-Plan: {e}"))?),
    };

    let video_profile = VideoProfile::parse(profile)?;
    if matches!(video_profile, VideoProfile::AvcIntra(_)) && !mxf {
        return Err("AVC-Intra braucht eine .mxf-Zieldatei".to_string());
    }
    let mut audio_plan = AudioPlan::parse(audio_plan.unwrap_or(""))?;

    let pipeline = gst::Pipeline::new();

    // Zustand dieser Pipeline für die Node-Diagnose (GET /diag/pipelines, Kap. 72.7)

    {

        let diag_pipeline = pipeline.clone();

        omp_node_sdk::diag::register("main", std::sync::Arc::new(move || omp_mediaio::diag::snapshot(&diag_pipeline)));

    }

    let muxer = gst::ElementFactory::make(if mxf { "mxfmux" } else { "matroskamux" });
    let muxer = if mxf { muxer } else { muxer.property("streamable", true) }
        .build()
        .map_err(|e| format!("muxer: {e}"))?;
    let filesink = gst::ElementFactory::make("filesink")
        .property("location", target.to_string_lossy().to_string())
        .property("sync", false)
        .build()
        .map_err(|e| format!("filesink: {e}"))?;
    pipeline
        .add(&muxer)
        .and_then(|()| pipeline.add(&filesink))
        .map_err(|e| format!("add muxer/filesink: {e}"))?;
    gst::Element::link(&muxer, &filesink).map_err(|e| format!("link muxer to filesink: {e}"))?;

    let mut flowed_armed = false;
    let mut arm_flowed_probe = |tail_pad: &gst::Pad| {
        if flowed_armed {
            return;
        }
        flowed_armed = true;
        let flowed = flowed.clone();
        tail_pad.add_probe(gst::PadProbeType::BUFFER, move |_pad, _info| {
            flowed.store(true, Ordering::Relaxed);
            gst::PadProbeReturn::Remove
        });
    };

    let video_input = match video_flow_id {
        Some(flow_id) => {
            let input = MxlVideoInput::new(&pipeline, context.clone(), flow_id)
                .map_err(|e| format!("MxlVideoInput({flow_id}): {e}"))?;
            let videoconvert = gst::ElementFactory::make("videoconvert")
                .build()
                .map_err(|e| format!("videoconvert: {e}"))?;
            let x264enc = if let VideoProfile::AvcIntra(class) = video_profile {
                // AVC-Intra: Bitrate, GOP (nur I-Bilder), Slices und HRD legt x264 über `avcintra-class` selbst fest — eigene
                // Rate-/Preset-Angaben würden dagegen arbeiten. Eingang 10 Bit 4:2:2 (s. Capsfilter unten).
                gst::ElementFactory::make("x264enc")
                    .property("option-string", format!("avcintra-class={class}"))
                    .build()
                    .map_err(|e| format!("x264enc: {e}"))?
            } else {
                let e = gst::ElementFactory::make("x264enc")
                    .property("bitrate", VIDEO_BITRATE_KBPS)
                    .property("key-int-max", 50u32)
                    .build()
                    .map_err(|e| format!("x264enc: {e}"))?;
                // GEnum/GFlags — Laufzeit-Registrierung, `.property()` mit
                // einem Rust-Wert schlägt hier fehl (bereits bekannter
                // Fund, s. Projekt-Memory "GStreamer enum properties are
                // runtime-only").
                e.set_property_from_str("speed-preset", "veryfast");
                e.set_property_from_str("tune", "zerolatency");
                e
            };
            let vcaps = gst::ElementFactory::make("capsfilter")
                .property("caps", gst::Caps::builder("video/x-raw").field("format", "I422_10LE").build())
                .build()
                .map_err(|e| format!("capsfilter (video 10 Bit): {e}"))?;
            let h264parse = gst::ElementFactory::make("h264parse")
                .property("config-interval", 1i32)
                .build()
                .map_err(|e| format!("h264parse: {e}"))?;
            let queue = gst::ElementFactory::make("queue")
                .build()
                .map_err(|e| format!("queue (video): {e}"))?;
            // mxfmux nimmt H.264 nur als Byte-Stream mit AU-Alignment.
            let mxf_caps = gst::ElementFactory::make("capsfilter")
                .property("caps", gst::Caps::builder("video/x-h264").field("stream-format", "byte-stream").field("alignment", "au").build())
                .build()
                .map_err(|e| format!("capsfilter (video): {e}"))?;

            pipeline
                .add(&videoconvert)
                .and_then(|()| pipeline.add(&x264enc))
                .and_then(|()| pipeline.add(&h264parse))
                .and_then(|()| pipeline.add(&queue))
                .map_err(|e| format!("add video branch: {e}"))?;
            if matches!(video_profile, VideoProfile::AvcIntra(_)) {
                pipeline.add_many([&mxf_caps, &vcaps]).map_err(|e| format!("add video caps: {e}"))?;
                gst::Element::link_many([&input.tail, &videoconvert, &vcaps, &x264enc, &h264parse, &mxf_caps, &queue])
            } else if mxf {
                pipeline.add(&mxf_caps).map_err(|e| format!("add video caps: {e}"))?;
                gst::Element::link_many([&input.tail, &videoconvert, &x264enc, &h264parse, &mxf_caps, &queue])
            } else {
                gst::Element::link_many([&input.tail, &videoconvert, &x264enc, &h264parse, &queue])
            }
            .map_err(|e| format!("link video branch: {e}"))?;

            let mux_pad = muxer
                .request_pad_simple(if mxf { "mpeg_video_sink_%u" } else { "video_%u" })
                .ok_or("muxer: request video pad failed")?;
            queue
                .static_pad("src")
                .ok_or("queue (video): no src pad")?
                .link(&mux_pad)
                .map_err(|e| format!("link video queue to muxer: {e}"))?;

            arm_flowed_probe(&queue.static_pad("src").expect("queue has src pad"));
            Some(input)
        }
        None => None,
    };

    let mut audio_inputs: Vec<MxlAudioInput> = Vec::new();
    {
        // Eingänge öffnen: ohne Plan nur Eingang 1 (alle seine Kanäle, wie bisher), mit Plan alle im Plan verwendeten.
        let wanted: Vec<usize> = match &audio_plan {
            Some(p) => p.used_inputs(),
            None => audio_flow_ids.first().and_then(|f| f.as_ref()).map(|_| vec![0]).unwrap_or_default(),
        };
        let avci = matches!(video_profile, VideoProfile::AvcIntra(_));
        let mut opened: Vec<(usize, usize)> = Vec::new(); // (Eingangsnummer, Index in audio_inputs)
        for i in &wanted {
            let flow_id = audio_flow_ids
                .get(*i)
                .and_then(|f| f.as_deref())
                .ok_or_else(|| format!("Audio-Eingang {} ist nicht verbunden", i + 1))?;
            let input = MxlAudioInput::new(&pipeline, context.clone(), flow_id).map_err(|e| format!("MxlAudioInput({flow_id}): {e}"))?;
            opened.push((*i, audio_inputs.len()));
            audio_inputs.push(input);
        }
        // AVC-Intra ohne eigenen Plan: 16 Spuren aus dem ersten Eingang (der Rest Stille)
        if avci && audio_plan.is_none() && !audio_inputs.is_empty() {
            audio_plan = Some(default_avci_plan(audio_inputs[0].channels));
            opened = vec![(0, 0)];
        }
        if !audio_inputs.is_empty() {
            let audio_tail = match &audio_plan {
                Some(plan) => {
                    plan.validate(&|i| opened.iter().find(|(n, _)| *n == i).map(|(_, k)| audio_inputs[*k].channels))?;
                    let ins: Vec<(usize, gst::Element, u32)> =
                        opened.iter().map(|(n, k)| (*n, audio_inputs[*k].tail.clone(), audio_inputs[*k].channels)).collect();
                    if !mxf && plan.channels.len() > 8 {
                        return Err("Mehr als 8 Ausgabekanäle gehen nur in .mxf (AAC in Matroska: höchstens 8)".to_string());
                    }
                    audio_plan::build_matrix_graph(&pipeline, plan, &ins)?
                }
                None => audio_inputs[0].tail.clone(),
            };
            if avci {
                // AVC-Intra-Produktionsdateien tragen jeden Tonkanal als eigene Mono-Spur (nicht als eine Mehrkanalspur): ein
                // `tee`, je Spur eine Ein-Kanal-Matrix auf den gewählten Kanal, 24 Bit PCM, ein eigener Muxer-Pad in Spurreihenfolge.
                let n_ch = audio_plan.as_ref().map(|p| p.channels.len()).unwrap_or(1).max(1);
                let first = arm_tracks(&pipeline, &muxer, &audio_tail, n_ch)?;
                arm_flowed_probe(&first);
            } else {
            let audioconvert = gst::ElementFactory::make("audioconvert").build().map_err(|e| format!("audioconvert: {e}"))?;
            let audioresample = gst::ElementFactory::make("audioresample").build().map_err(|e| format!("audioresample: {e}"))?;
            // `OMP_RECORDER_RAW_AUDIO=1` (Diagnose): unkomprimierter PCM-Ton statt AAC — trennt
            // Encoder-/Dekoder-Vorlauf von echtem Versatz bei der A/V-Messung.
            // MXF (BWF-Audio) trägt immer unkomprimierten PCM (24 Bit), nie AAC.
            let raw_audio = mxf || std::env::var("OMP_RECORDER_RAW_AUDIO").is_ok_and(|v| v == "1");
            let avenc_aac = gst::ElementFactory::make(if raw_audio { "identity" } else { "avenc_aac" })
                .build()
                .map_err(|e| format!("audio encoder: {e}"))?;
            if !raw_audio {
                avenc_aac.set_property("bitrate", AUDIO_BITRATE_BPS);
            }
            let aacparse = gst::ElementFactory::make(if raw_audio { "identity" } else { "aacparse" })
                .build()
                .map_err(|e| format!("aacparse: {e}"))?;
            let queue = gst::ElementFactory::make("queue")
                .build()
                .map_err(|e| format!("queue (audio): {e}"))?;
            let pcm_caps = gst::ElementFactory::make("capsfilter")
                .property("caps", gst::Caps::builder("audio/x-raw").field("format", "S24LE").field("layout", "interleaved").build())
                .build()
                .map_err(|e| format!("capsfilter (audio): {e}"))?;

            pipeline
                .add(&audioconvert)
                .and_then(|()| pipeline.add(&audioresample))
                .and_then(|()| pipeline.add(&avenc_aac))
                .and_then(|()| pipeline.add(&aacparse))
                .and_then(|()| pipeline.add(&queue))
                .map_err(|e| format!("add audio branch: {e}"))?;
            if mxf {
                pipeline.add(&pcm_caps).map_err(|e| format!("add audio caps: {e}"))?;
                gst::Element::link_many([&audio_tail, &audioconvert, &audioresample, &pcm_caps, &queue])
            } else {
                gst::Element::link_many([&audio_tail, &audioconvert, &audioresample, &avenc_aac, &aacparse, &queue])
            }
            .map_err(|e| format!("link audio branch: {e}"))?;

            let mux_pad = muxer
                .request_pad_simple(if mxf { "bwf_audio_sink_%u" } else { "audio_%u" })
                .ok_or("muxer: request audio pad failed")?;
            queue
                .static_pad("src")
                .ok_or("queue (audio): no src pad")?
                .link(&mux_pad)
                .map_err(|e| format!("link audio queue to muxer: {e}"))?;

            arm_flowed_probe(&queue.static_pad("src").expect("queue has src pad"));
            }
        }
    }

    if let Err(e) = pipeline.set_state(gst::State::Playing) {
        // Ursache steht auf dem Bus (welches Element, welcher Grund) — ohne sie ist „failed to change its state“ nicht auswertbar
        let detail = pipeline
            .bus()
            .and_then(|b| b.pop_filtered(&[gst::MessageType::Error]))
            .and_then(|m| match m.view() {
                gst::MessageView::Error(err) => Some(format!(
                    " — {}: {}{}",
                    m.src().map(|s| s.path_string().to_string()).unwrap_or_default(),
                    err.error(),
                    err.debug().map(|d| format!(" ({d})")).unwrap_or_default()
                )),
                _ => None,
            })
            .unwrap_or_default();
        let _ = pipeline.set_state(gst::State::Null);
        return Err(format!("set state playing: {e}{detail}"));
    }

    let marker_tap = MarkerTap::attach(video_input.as_ref().map(|i| &i.tail), audio_inputs.first().map(|i| &i.tail));
    let mut sources: Vec<(String, &str)> = video_flow_id.map(|f| ("Bild".to_string(), f)).into_iter().collect();
    sources.extend(audio_flow_ids.iter().enumerate().filter_map(|(i, f)| f.as_deref().map(|f| (format!("Ton {}", i + 1), f))));
    let gaps = crate::gaps::GapLog::new(&target, &sources);
    Ok(ActiveRecording {
        gaps,
        pipeline,
        _video_input: video_input,
        _audio_inputs: audio_inputs,
        _marker_tap: marker_tap,
        mca: plan.map(|p| (target, p)),
    })
}

/// Schickt ein echtes EOS und wartet bis zu `STOP_EOS_TIMEOUT` auf dessen
/// Ankunft am Bus, bevor die Pipeline hart auf `Null` gesetzt wird —
/// s. Moduldoku für die Begründung (Matroska `streamable=true` toleriert
/// den Timeout-Fall, ist also kein harter Fehler, nur eine Warnung).
fn stop_gracefully(pipeline: &gst::Pipeline) -> Option<String> {
    let warning = match pipeline.bus() {
        None => {
            Some("Pipeline ohne Bus — Datei möglicherweise nicht sauber finalisiert".to_string())
        }
        Some(bus) => {
            pipeline.send_event(gst::event::Eos::new());
            match bus.timed_pop_filtered(
                gst::ClockTime::from_mseconds(STOP_EOS_TIMEOUT.as_millis() as u64),
                &[gst::MessageType::Eos, gst::MessageType::Error],
            ) {
                Some(msg) => match msg.view() {
                    gst::MessageView::Eos(_) => None,
                    gst::MessageView::Error(err) => Some(format!(
                        "Pipeline-Fehler beim Stoppen: {} ({})",
                        err.error(),
                        err.debug().unwrap_or_default()
                    )),
                    _ => None,
                },
                None => Some(format!(
                    "kein EOS innerhalb von {}s — Datei bleibt dank streamable=true trotzdem abspielbar",
                    STOP_EOS_TIMEOUT.as_secs()
                )),
            }
        }
    };
    let _ = pipeline.set_state(gst::State::Null);
    warning
}

fn poll_error(pipeline: &gst::Pipeline, timeout: Duration) -> Option<String> {
    let bus = pipeline.bus()?;
    let msg = bus.timed_pop_filtered(
        gst::ClockTime::from_mseconds(timeout.as_millis() as u64),
        &[gst::MessageType::Error],
    )?;
    match msg.view() {
        gst::MessageView::Error(err) => Some(format!(
            "{} ({})",
            err.error(),
            err.debug().unwrap_or_default()
        )),
        _ => None,
    }
}

/// Läuft auf einem eigenen Thread (analog `omp-viewer::pipeline::run`):
/// verwaltet nur die zuletzt gewählten Video-/Audio-`flow_id`s, bis
/// `record.start` die eigentliche Pipeline aufbaut.
pub fn run(
    config: Config,
    tx: TokioUnboundedSender<Event>,
    shutdown: Arc<AtomicBool>,
    ready: oneshot::Sender<Result<PipelineHandle, String>>,
    heartbeat: Arc<AtomicU64>,
) {
    if let Err(e) = gst::init() {
        let msg = format!("gst init failed: {e}");
        let _ = ready.send(Err(msg));
        return;
    }

    let context = match MxlContext::new_synced(&config.domain) {
        Ok(c) => Arc::new(c),
        Err(e) => {
            let _ = ready.send(Err(e));
            return;
        }
    };

    let (commands_tx, commands_rx): (Sender<Command>, Receiver<Command>) =
        std::sync::mpsc::channel();
    let status = Arc::new(Mutex::new(RecordStatus::Idle));
    let started_at = Arc::new(Mutex::new(None::<Instant>));
    let frozen_duration_ms = Arc::new(AtomicU64::new(0));
    let flowed = Arc::new(AtomicBool::new(false));

    let _ = ready.send(Ok(PipelineHandle {
        commands: commands_tx,
        status: status.clone(),
        started_at: started_at.clone(),
        frozen_duration_ms: frozen_duration_ms.clone(),
        flowed: flowed.clone(),
    }));

    let mut video_flow_id: Option<String> = None;
    let mut audio_flow_ids: Vec<Option<String>> = vec![None; config.audio_inputs.max(1)];
    let mut active: Option<ActiveRecording> = None;

    let freeze_duration = |started_at: &Mutex<Option<Instant>>, frozen: &AtomicU64| {
        if let Some(t) = started_at.lock().expect("lock poisoned").take() {
            frozen.store(t.elapsed().as_millis() as u64, Ordering::Relaxed);
        }
    };

    loop {
        // omp_node_sdk::liveness::LivenessMonitor (docs/decisions.md
        // Nachtrag 130/131).
        heartbeat.fetch_add(1, Ordering::Relaxed);
        if shutdown.load(Ordering::Relaxed) {
            break;
        }

        if let Some(rec) = &mut active {
            rec.gaps.poll();
        }
        if let Some(rec) = &active
            && let Some(err) = poll_error(&rec.pipeline, Duration::from_millis(50))
        {
            let _ = rec.pipeline.set_state(gst::State::Null);
            active = None;
            *status.lock().expect("lock poisoned") = RecordStatus::Error;
            freeze_duration(&started_at, &frozen_duration_ms);
            let _ = tx.send(Event::Warning(format!("Aufnahme abgebrochen: {err}")));
        }

        match commands_rx.recv_timeout(COMMAND_POLL_INTERVAL) {
            Ok(Command::ConnectVideo(flow_id)) => video_flow_id = Some(flow_id),
            Ok(Command::DisconnectVideo) => video_flow_id = None,
            Ok(Command::ConnectAudio(i, flow_id)) => {
                if let Some(slot) = audio_flow_ids.get_mut(i) {
                    *slot = Some(flow_id);
                }
            }
            Ok(Command::DisconnectAudio(i)) => {
                if let Some(slot) = audio_flow_ids.get_mut(i) {
                    *slot = None;
                }
            }
            Ok(Command::StartRecording(file_name, mca_plan, audio_plan, profile, reply)) => {
                let result = if active.is_some() {
                    Err("Aufnahme läuft bereits — erst record.stop".to_string())
                } else if video_flow_id.is_none() && audio_flow_ids.iter().all(Option::is_none) {
                    Err("keine Quelle verbunden (Video-/Audio-Receiver)".to_string())
                } else {
                    flowed.store(false, Ordering::Relaxed);
                    build(
                        &context,
                        video_flow_id.as_deref(),
                        &audio_flow_ids,
                        &config.media_dir,
                        &file_name,
                        mca_plan.as_deref(),
                        audio_plan.as_deref(),
                        &profile,
                        flowed.clone(),
                    )
                };
                match result {
                    Ok(rec) => {
                        active = Some(rec);
                        *status.lock().expect("lock poisoned") = RecordStatus::Recording;
                        *started_at.lock().expect("lock poisoned") = Some(Instant::now());
                        let _ = reply.send(Ok(()));
                    }
                    Err(e) => {
                        *status.lock().expect("lock poisoned") = RecordStatus::Error;
                        let _ = reply.send(Err(e));
                    }
                }
            }
            Ok(Command::StopRecording(reply)) => match active.take() {
                None => {
                    let _ = reply.send(Err("keine laufende Aufnahme".to_string()));
                }
                Some(rec) => {
                    // Vor dem Anhalten: danach Verpasstes gehört nicht mehr zur Aufnahme.
                    let gap_hint = rec.gaps.finish();
                    let mut warning = stop_gracefully(&rec.pipeline);
                    if let Some((path, plan)) = &rec.mca {
                        match omp_mxf_mca::inject::inject(path, path, plan) {
                            Ok(r) => eprintln!("omp-recorder: {} MCA-Label(s) in {} geschrieben (in place: {})", r.labels_written, path.display(), r.in_place),
                            Err(e) => warning = Some(format!("MCA-Labels nicht geschrieben ({}): {e}", path.display())),
                        }
                    }
                    freeze_duration(&started_at, &frozen_duration_ms);
                    *status.lock().expect("lock poisoned") = RecordStatus::Idle;
                    if let Some(w) = warning {
                        let _ = tx.send(Event::Warning(w));
                    }
                    if let Some(w) = gap_hint {
                        let _ = tx.send(Event::Warning(w));
                    }
                    let _ = reply.send(Ok(()));
                }
            },
            Err(std::sync::mpsc::RecvTimeoutError::Timeout) => {}
            Err(std::sync::mpsc::RecvTimeoutError::Disconnected) => break,
        }
    }

    if let Some(rec) = active.take() {
        stop_gracefully(&rec.pipeline);
    }
}

#[cfg(test)]
mod tests {
    use gst::prelude::*;
    use gstreamer as gst;
    use super::*;

    #[test]
    fn existing_clip_wird_erkannt_und_leere_verzeichnisse_ignoriert() {
        let d = std::env::temp_dir().join(format!("omp-rec-clip-{}", std::process::id()));
        std::fs::create_dir_all(&d).unwrap();
        std::fs::write(d.join("a.mxf"), b"x").unwrap();
        let ds = d.to_string_lossy().to_string();
        assert!(super::existing_clip(&[ds.as_str()], "a.mxf").is_some());
        assert!(super::existing_clip(&["", ds.as_str()], "a.mxf").is_some());
        assert!(super::existing_clip(&[ds.as_str()], "b.mxf").is_none());
        assert!(super::existing_clip(&[ds.as_str()], "../a.mxf").is_none(), "Pfadangaben werden nie aufgelöst");
        std::fs::remove_dir_all(d).unwrap();
    }

    #[test]
    fn plain_name_gets_media_dir_prefix_and_mkv_extension() {
        let path = safe_target_path("/data", "clip1").unwrap();
        assert_eq!(path, std::path::PathBuf::from("/data/clip1.mkv"));
    }

    #[test]
    fn existing_extension_is_kept() {
        let path = safe_target_path("/data", "clip1.mkv").unwrap();
        assert_eq!(path, std::path::PathBuf::from("/data/clip1.mkv"));
    }

    #[test]
    fn parent_dir_traversal_is_rejected() {
        assert!(safe_target_path("/data", "../../etc/passwd").is_err());
    }

    #[test]
    fn absolute_path_is_rejected() {
        assert!(safe_target_path("/data", "/etc/passwd").is_err());
    }

    #[test]
    fn empty_name_is_rejected() {
        assert!(safe_target_path("/data", "").is_err());
    }

    #[test]
    fn profile_parsing() {
        assert_eq!(VideoProfile::parse("").unwrap(), VideoProfile::H264);
        assert_eq!(VideoProfile::parse("h264").unwrap(), VideoProfile::H264);
        assert_eq!(VideoProfile::parse("AVCI100").unwrap(), VideoProfile::AvcIntra(100));
        assert_eq!(VideoProfile::parse(" avci200 ").unwrap(), VideoProfile::AvcIntra(200));
        assert!(VideoProfile::parse("avci300").is_err());
        assert!(VideoProfile::parse("prores").is_err());
    }

    #[test]
    fn default_avci_plan_has_16_tracks_and_pads_with_silence() {
        let p = default_avci_plan(8);
        assert_eq!(p.channels.len(), 16);
        assert_eq!(p.channels[7].input, Some(0));
        assert_eq!(p.channels[7].channel, 7);
        assert_eq!(p.channels[8].input, None);
        assert_eq!(p.channels[15].input, None);
        let q = default_avci_plan(32); // mehr Kanäle als Spuren: nur die ersten 16
        assert_eq!(q.channels.len(), 16);
        assert!(q.channels.iter().all(|c| c.input == Some(0)));
    }

    /// Echter Lauf: AVC-Intra Class 100 (1080p50, 10 Bit 4:2:2) mit 16 Einzelspuren (24 Bit PCM) in eine MXF-Datei; `ffprobe`
    /// (falls vorhanden) bestätigt Codec, Profil und die 16 Mono-Spuren.
    #[test]
    fn avc_intra_100_with_16_mono_tracks_into_mxf() {
        gst::init().unwrap();
        for f in ["x264enc", "mxfmux", "h264parse"] {
            if gst::ElementFactory::find(f).is_none() {
                eprintln!("uebersprungen: GStreamer-Element {f} fehlt");
                return;
            }
        }
        let dir = tempfile_dir();
        let path = dir.join("avci.mxf");
        let pipeline = gst::Pipeline::new();
        let muxer = gst::ElementFactory::make("mxfmux").build().unwrap();
        let sink = gst::ElementFactory::make("filesink").property("location", path.to_string_lossy().to_string()).build().unwrap();
        pipeline.add_many([&muxer, &sink]).unwrap();
        muxer.link(&sink).unwrap();
        let vsrc = gst::ElementFactory::make("videotestsrc").property("num-buffers", 12i32).build().unwrap();
        let vcaps = gst::ElementFactory::make("capsfilter")
            .property("caps", gst::Caps::builder("video/x-raw").field("format", "I422_10LE").field("width", 1920i32).field("height", 1080i32).field("framerate", gst::Fraction::new(50, 1)).build())
            .build()
            .unwrap();
        let enc = gst::ElementFactory::make("x264enc").property("option-string", "avcintra-class=100").build().unwrap();
        let parse = gst::ElementFactory::make("h264parse").build().unwrap();
        let bs = gst::ElementFactory::make("capsfilter")
            .property("caps", gst::Caps::builder("video/x-h264").field("stream-format", "byte-stream").field("alignment", "au").build())
            .build()
            .unwrap();
        let vq = gst::ElementFactory::make("queue").build().unwrap();
        pipeline.add_many([&vsrc, &vcaps, &enc, &parse, &bs, &vq]).unwrap();
        gst::Element::link_many([&vsrc, &vcaps, &enc, &parse, &bs, &vq]).unwrap();
        vq.static_pad("src").unwrap().link(&muxer.request_pad_simple("mpeg_video_sink_%u").unwrap()).unwrap();
        let asrc = gst::ElementFactory::make("audiotestsrc").property("num-buffers", 12i32).property("samplesperbuffer", 960i32).build().unwrap();
        let acaps = gst::ElementFactory::make("capsfilter")
            .property("caps", gst::Caps::builder("audio/x-raw").field("format", "F32LE").field("layout", "interleaved").field("rate", 48000i32).field("channels", 16i32).field("channel-mask", gst::Bitmask::new(0)).build())
            .build()
            .unwrap();
        pipeline.add_many([&asrc, &acaps]).unwrap();
        asrc.link(&acaps).unwrap();
        arm_tracks(&pipeline, &muxer, &acaps, 16).unwrap();
        pipeline.set_state(gst::State::Playing).unwrap();
        let bus = pipeline.bus().unwrap();
        let msg = bus.timed_pop_filtered(gst::ClockTime::from_seconds(60), &[gst::MessageType::Eos, gst::MessageType::Error]);
        pipeline.set_state(gst::State::Null).unwrap();
        assert!(matches!(msg.as_ref().map(|m| m.type_()), Some(gst::MessageType::Eos)), "msg = {msg:?}");
        let size = std::fs::metadata(&path).unwrap().len();
        assert!(size > 1_000_000, "MXF zu klein: {size}");
        if let Ok(out) = std::process::Command::new("ffprobe").args(["-v", "error", "-show_entries", "stream=codec_type,codec_name,profile,width,height,channels,bits_per_raw_sample", "-of", "compact"]).arg(&path).output() {
            let text = String::from_utf8_lossy(&out.stdout).to_string();
            assert!(text.contains("profile=High 4:2:2 Intra"), "kein Intra-Profil: {text}");
            assert!(text.contains("width=1920") && text.contains("height=1080"), "{text}");
            assert_eq!(text.matches("codec_type=audio").count(), 16, "16 Tonspuren erwartet: {text}");
            assert!(text.matches("channels=1").count() >= 16, "jede Spur mono: {text}");
        }
    }

    fn tempfile_dir() -> std::path::PathBuf {
        let d = std::env::temp_dir().join(format!("omp-recorder-test-{}-{}", std::process::id(), std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).unwrap().as_nanos()));
        std::fs::create_dir_all(&d).unwrap();
        d
    }
}
