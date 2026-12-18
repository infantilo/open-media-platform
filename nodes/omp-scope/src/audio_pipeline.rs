//! Audio-Zweig von `omp-scope`: EIN per IS-05-Receiver-PATCH gewählter
//! MXL-Audio-Flow (anders als `omp-viewer`s dynamisch vermehrbare
//! Audio-Eingänge — ein Messgerät braucht hier nur einen festen
//! Messpunkt, kein Kreuzschienen-Sammelbecken). Zwei parallele Zweige ab
//! `MxlAudioInput.tail` über ein `tee`:
//!
//! - **Pegel** (Peak/RMS): `level`-Element, exakt `omp-viewer::
//!   audio_meters`s bereits bewährtes Muster (`appsink` statt
//!   `fakesink` — dort live gefunden, dass `fakesink` den MXL-Reader-
//!   Thread in `futex_wait` hängen lässt), Bus-Message über
//!   `omp_mediaio::levels::parse_level_message` in dasselbe `/levels`-
//!   SSE-Format `{inputId,rms,peak}` (hier immer `inputId="audio"`,
//!   `<omp-meter>`-Kit-Element im UI-Bundle).
//! - **Lautheit** (EBU R128 M/S/I/LRA): roher interleaved-F32-Sample-Tap
//!   über einen zweiten `appsink`, gefüttert in `ebur128::EbuR128`
//!   (`Cargo.toml`-Kommentar begründet die Bibliothekswahl). Kanalzahl/
//!   Abtastrate werden NICHT geraten, sondern aus den tatsächlich
//!   verhandelten Caps des ersten Samples gelesen — `EbuR128` wird erst
//!   dann lazily konstruiert.

use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::mpsc::{Receiver, Sender};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use ebur128::{EbuR128, Mode};
use gst::prelude::*;
use gstreamer as gst;
use gstreamer_app as gst_app;
use omp_mediaio::levels::parse_level_message;
use omp_mediaio::mxl::{MxlAudioInput, MxlContext};
use tokio::sync::mpsc::UnboundedSender;
use tokio::sync::oneshot;

use crate::flowmeta::{self, AudioFlowMeta};
use crate::qc::{self, AudioQc, AudioQcSnapshot};
use crate::timing::{FlowTiming, TimingSnapshot};

fn snapshot_momentary(m: &EbuR128) -> Option<f64> {
    m.loudness_momentary().ok()
}

pub const METER_INPUT_ID: &str = "audio";
const LEVEL_INTERVAL_NS: u64 = 50_000_000;

#[derive(Clone, Copy, Default)]
pub struct LoudnessSnapshot {
    pub momentary_lufs: Option<f64>,
    pub short_term_lufs: Option<f64>,
    pub integrated_lufs: Option<f64>,
    pub range_lu: Option<f64>,
    /// True Peak nach ITU-R BS.1770 (4-fach überabgetastet, also der
    /// Pegel, den ein D/A-Wandler oder ein datenreduzierender Codec
    /// tatsächlich sieht — NICHT der reine Abtastwert-Spitzenpegel).
    /// Höchstwert seit Verbindungsaufbau, denn genau darum geht es bei
    /// der EBU-R-128-Grenze von −1 dBTP.
    pub true_peak_dbtp: Option<f64>,
    /// True Peak nur des zuletzt verarbeiteten Blocks — Grundlage der
    /// Stille-Erkennung (s. `qc::AudioQc::observe`).
    pub block_peak_dbfs: Option<f64>,
    pub sample_rate: Option<u32>,
    pub channels: Option<u32>,
}

pub enum Event {
    LevelMeter { rms: f64, peak: f64 },
}

enum Command {
    Connect(String),
    Disconnect,
}

/// Gegenstück zu `video_pipeline::Measurements` für den Audiozweig.
#[derive(Clone, Default)]
pub struct Measurements {
    timing: Arc<Mutex<FlowTiming>>,
    qc: Arc<Mutex<AudioQc>>,
    flow: Arc<Mutex<AudioFlowMeta>>,
    /// Profil, Messfenster und Verlauf der Lautheit (s. `loudness.rs`).
    pub loud: Arc<Mutex<crate::loudness::LoudState>>,
}

impl Measurements {
    pub fn timing(&self) -> TimingSnapshot {
        self.timing.lock().expect("lock poisoned").snapshot()
    }

    pub fn qc(&self) -> AudioQcSnapshot {
        self.qc.lock().expect("lock poisoned").snapshot()
    }

    pub fn flow(&self) -> AudioFlowMeta {
        self.flow.lock().expect("lock poisoned").clone()
    }

    fn reset(&self) {
        self.timing.lock().expect("lock poisoned").reset();
        self.qc.lock().expect("lock poisoned").reset();
        *self.flow.lock().expect("lock poisoned") = AudioFlowMeta::default();
        self.loud.lock().expect("lock poisoned").on_connect();
    }
}

#[derive(Clone)]
pub struct AudioHandle {
    commands: Sender<Command>,
    loudness: Arc<Mutex<LoudnessSnapshot>>,
    flowed: Arc<AtomicBool>,
}

impl AudioHandle {
    pub fn connect(&self, flow_id: String) {
        self.flowed.store(false, Ordering::Relaxed);
        let _ = self.commands.send(Command::Connect(flow_id));
    }

    pub fn disconnect(&self) {
        self.flowed.store(false, Ordering::Relaxed);
        let _ = self.commands.send(Command::Disconnect);
    }

    pub fn media_ready(&self) -> bool {
        self.flowed.load(Ordering::Relaxed)
    }

    pub fn loudness(&self) -> LoudnessSnapshot {
        *self.loudness.lock().expect("lock poisoned")
    }
}

struct ActiveBranch {
    pipeline: gst::Pipeline,
    _input: MxlAudioInput,
    /// Signalisiert dem Bus-Watcher-Thread unten (`build()`), dass diese
    /// Branch abgebaut wird — `gst::Bus::timed_pop_filtered` liefert nach
    /// dem Abbau der Pipeline für immer nur noch Timeouts (kein
    /// zuverlässiges "Bus tot"-Signal in den Bindings verfügbar), ohne
    /// dieses Flag würde der Watcher-Thread bei jedem Connect/Disconnect-
    /// Zyklus verwaisen statt sich zu beenden.
    watcher_alive: Arc<AtomicBool>,
}

impl Drop for ActiveBranch {
    fn drop(&mut self) {
        self.watcher_alive.store(false, Ordering::Relaxed);
        let _ = self.pipeline.set_state(gst::State::Null);
    }
}

fn build(
    context: &Arc<MxlContext>,
    flow_id: &str,
    tx: UnboundedSender<Event>,
    loudness: Arc<Mutex<LoudnessSnapshot>>,
    flowed: Arc<AtomicBool>,
    measurements: &Measurements,
) -> Result<ActiveBranch, String> {
    let pipeline = gst::Pipeline::new();
    let input = MxlAudioInput::new(&pipeline, context.clone(), flow_id)?;

    // Essenz-Deklaration aus der MXL-Domain (s. `video_pipeline::build`
    // für die Begründung, warum die Deklaration getrennt vom Ist-Wert
    // geführt wird).
    match context.flow_def(flow_id) {
        Ok(json) => {
            let meta = flowmeta::parse_audio(&json);
            if let Some(rate) = meta.sample_rate.filter(|r| *r > 0) {
                // `MxlAudioInput`s Lesepfad holt feste 10-ms-Batches
                // (`batch_size = sample_rate / 100`) — das ist die
                // Soll-Kadenz dieses Taps, nicht die Abtastperiode.
                let batch = (rate / 100).max(1);
                measurements
                    .timing
                    .lock()
                    .expect("lock poisoned")
                    .set_nominal_period_ns(batch * 1_000_000_000 / rate);
            }
            *measurements.flow.lock().expect("lock poisoned") = meta;
        }
        Err(e) => eprintln!("omp-scope: audio flow_def({flow_id}) unavailable: {e}"),
    }

    // Transportlatenz/Kadenz am rohen `appsrc` (gleiche Begründung wie
    // im Videozweig: nur dort trägt der Puffer noch die
    // `timestamp/x-mxl-tai`-Meta des MXL-Lesepfads).
    let timing_probe = measurements.timing.clone();
    let timing_context = context.clone();
    let raw_src_pad = input.elements[0].static_pad("src").expect("input appsrc has a src pad");
    raw_src_pad.add_probe(gst::PadProbeType::BUFFER, move |_pad, info| {
        if let Some(gst::PadProbeData::Buffer(buffer)) = &info.data
            && let Some(meta) = buffer.meta::<gst::ReferenceTimestampMeta>()
            && meta.reference().structure(0).is_some_and(|s| s.name() == omp_mediaio::mxl::TAI_REFERENCE_CAPS_NAME)
        {
            timing_probe
                .lock()
                .expect("lock poisoned")
                .observe(meta.timestamp().nseconds(), timing_context.now_ns());
        }
        gst::PadProbeReturn::Ok
    });

    let flowed_probe = flowed.clone();
    let tail_src_pad = input.tail.static_pad("src").expect("tail has a src pad");
    tail_src_pad.add_probe(gst::PadProbeType::BUFFER, move |_pad, _info| {
        flowed_probe.store(true, Ordering::Relaxed);
        gst::PadProbeReturn::Ok
    });

    let tee = gst::ElementFactory::make("tee").build().map_err(|e| format!("tee: {e}"))?;
    pipeline.add(&tee).map_err(|e| format!("add tee: {e}"))?;
    gst::Element::link_many([&input.tail, &tee]).map_err(|e| format!("link input to tee: {e}"))?;

    // Pegel-Zweig (Peak/RMS über `level`, s. Moduldoku).
    let level_queue = gst::ElementFactory::make("queue").build().map_err(|e| format!("queue (level): {e}"))?;
    let level = gst::ElementFactory::make("level")
        .property("interval", LEVEL_INTERVAL_NS)
        .build()
        .map_err(|e| format!("level: {e}"))?;
    let level_sink = gst::ElementFactory::make("appsink")
        .property("sync", false)
        .property("async", false)
        .property("max-buffers", 8u32)
        .property("drop", true)
        .build()
        .map_err(|e| format!("appsink (level): {e}"))?;
    pipeline
        .add(&level_queue)
        .and_then(|()| pipeline.add(&level))
        .and_then(|()| pipeline.add(&level_sink))
        .map_err(|e| format!("add level branch: {e}"))?;
    gst::Element::link_many([&tee, &level_queue, &level, &level_sink]).map_err(|e| format!("link level branch: {e}"))?;
    let level_app_sink: gst_app::AppSink = level_sink.dynamic_cast().map_err(|_| "level appsink cast failed".to_string())?;
    level_app_sink.set_callbacks(
        gst_app::AppSinkCallbacks::builder()
            .new_sample(|sink| {
                let _ = sink.pull_sample().map_err(|_| gst::FlowError::Eos)?;
                Ok(gst::FlowSuccess::Ok)
            })
            .build(),
    );
    // `level` meldet nicht per `new_sample` (der Zweig oben holt nur die
    // Buffer aus dem Weg), sondern per Bus-Element-Message — ein
    // Bus-Watcher-Thread liest sie unten in `run()`, exakt wie
    // `omp-viewer::audio_meters::run`.
    let level_name = level.name().to_string();

    // Lautheits-Zweig (roher interleaved-F32-Sample-Tap für `ebur128`).
    let ebur_queue = gst::ElementFactory::make("queue").build().map_err(|e| format!("queue (ebur128): {e}"))?;
    let convert = gst::ElementFactory::make("audioconvert").build().map_err(|e| format!("audioconvert (ebur128): {e}"))?;
    let caps = gst::ElementFactory::make("capsfilter")
        .property(
            "caps",
            gst::Caps::builder("audio/x-raw")
                .field("format", "F32LE")
                .field("layout", "interleaved")
                .build(),
        )
        .build()
        .map_err(|e| format!("capsfilter (ebur128): {e}"))?;
    let ebur_sink = gst::ElementFactory::make("appsink")
        .property("sync", false)
        .property("max-buffers", 8u32)
        .property("drop", true)
        .build()
        .map_err(|e| format!("appsink (ebur128): {e}"))?;
    pipeline
        .add(&ebur_queue)
        .and_then(|()| pipeline.add(&convert))
        .and_then(|()| pipeline.add(&caps))
        .and_then(|()| pipeline.add(&ebur_sink))
        .map_err(|e| format!("add loudness branch: {e}"))?;
    gst::Element::link_many([&tee, &ebur_queue, &convert, &caps, &ebur_sink]).map_err(|e| format!("link loudness branch: {e}"))?;

    let ebur_app_sink: gst_app::AppSink = ebur_sink.dynamic_cast().map_err(|_| "ebur128 appsink cast failed".to_string())?;
    let mut meter: Option<EbuR128> = None;
    let audio_qc = measurements.qc.clone();
    let loud = measurements.loud.clone();
    let qc_context = context.clone();
    ebur_app_sink.set_callbacks(
        gst_app::AppSinkCallbacks::builder()
            .new_sample(move |sink| {
                let sample = sink.pull_sample().map_err(|_| gst::FlowError::Eos)?;
                let Some(caps) = sample.caps() else { return Ok(gst::FlowSuccess::Ok) };
                let Some(rate_val) = caps.structure(0).and_then(|s| s.get::<i32>("rate").ok()) else {
                    return Ok(gst::FlowSuccess::Ok);
                };
                let Some(channels_val) = caps.structure(0).and_then(|s| s.get::<i32>("channels").ok()) else {
                    return Ok(gst::FlowSuccess::Ok);
                };
                if meter.is_none() {
                    // `Mode::TRUE_PEAK` zusätzlich: ITU-R BS.1770 misst
                    // den True Peak über eine 4-fache Überabtastung —
                    // der Wert, auf den sich EBU R 128s Grenze von
                    // −1 dBTP bezieht. Der reine Abtastwert-Spitzenpegel
                    // (`SAMPLE_PEAK`) läge hier systematisch zu niedrig
                    // und würde eine Übersteuerung übersehen, die nach
                    // der Rekonstruktion im Wandler sehr wohl auftritt.
                    match EbuR128::new(channels_val as u32, rate_val as u32, Mode::M | Mode::S | Mode::I | Mode::LRA | Mode::TRUE_PEAK) {
                        Ok(m) => meter = Some(m),
                        Err(e) => {
                            eprintln!("omp-scope: ebur128 init failed (channels={channels_val}, rate={rate_val}): {e:?}");
                            return Ok(gst::FlowSuccess::Ok);
                        }
                    }
                    let mut snap = loudness.lock().expect("lock poisoned");
                    snap.sample_rate = Some(rate_val as u32);
                    snap.channels = Some(channels_val as u32);
                }
                let Some(buffer) = sample.buffer() else { return Ok(gst::FlowSuccess::Ok) };
                let Ok(map) = buffer.map_readable() else { return Ok(gst::FlowSuccess::Ok) };
                // `map.as_slice()` ist `&[u8]`; F32LE interleaved -> 4
                // Bytes/Sample, native Endianness auf allen hier
                // relevanten Zielplattformen (x86_64/aarch64) = Little
                // Endian, deckt sich mit der erzwungenen `F32LE`-Caps.
                let bytes = map.as_slice();
                let sample_count = bytes.len() / 4;
                let mut samples = Vec::with_capacity(sample_count);
                for chunk in bytes.chunks_exact(4) {
                    samples.push(f32::from_le_bytes([chunk[0], chunk[1], chunk[2], chunk[3]]));
                }
                if let Some(m) = meter.as_mut() {
                    {
                        // Messfenster: Zurücksetzen auf Anforderung, bei Pause keine Lautheitsmessung.
                        let mut st = loud.lock().expect("lock poisoned");
                        if st.reset_requested {
                            m.reset();
                            st.clear_window();
                            st.reset_requested = false;
                        }
                        if st.paused {
                            return Ok(gst::FlowSuccess::Ok);
                        }
                    }
                    let _ = m.add_frames_f32(&samples);
                    // Über alle Kanäle maximieren: R 128s True-Peak-
                    // Grenze gilt pro Kanal, verletzt ist sie also,
                    // sobald EIN Kanal sie reißt.
                    let peak_over_channels = |f: &dyn Fn(u32) -> Option<f64>| -> Option<f64> {
                        (0..channels_val as u32).filter_map(f).fold(None, |acc: Option<f64>, v| Some(acc.map_or(v, |a: f64| a.max(v))))
                    };
                    let session_peak = peak_over_channels(&|ch| m.true_peak(ch).ok());
                    let block_peak = peak_over_channels(&|ch| m.prev_true_peak(ch).ok());
                    let block_peak_dbfs = block_peak.map(qc::linear_to_dbfs);
                    if let Some(db) = block_peak_dbfs {
                        audio_qc.lock().expect("lock poisoned").observe(db, qc_context.now_ns());
                        // Überwachung (106.13c)
                        let now = qc_context.now_ns();
                        let mon = crate::monitor::rt();
                        mon.audio_block(now);
                        mon.feed("silence", db < mon.cfg("silence").threshold, now, None);
                        let ch = channels_val as usize;
                        let clip = mon.cfg("clipping");
                        mon.feed("clipping", crate::monitor::clipping_run(&samples, ch, clip.threshold as f32) >= clip.min_samples.max(1), now, None);
                        mon.feed("loudness", snapshot_momentary(m).is_some_and(|l| l > mon.cfg("loudness").threshold), now, None);
                        if ch >= 2 {
                            mon.feed("phase", crate::monitor::correlation(&samples, ch, 0, 1).is_some_and(|c| c < mon.cfg("phase").threshold), now, None);
                            mon.feed("monoDropout", crate::monitor::mono_dropout(&crate::monitor::channel_peaks_db(&samples, ch), 0, 1, mon.cfg("monoDropout").threshold), now, None);
                        }
                    }
                    let mut snap = loudness.lock().expect("lock poisoned");
                    snap.momentary_lufs = m.loudness_momentary().ok();
                    snap.short_term_lufs = m.loudness_shortterm().ok();
                    snap.integrated_lufs = m.loudness_global().ok();
                    snap.range_lu = m.loudness_range().ok();
                    snap.true_peak_dbtp = session_peak.map(qc::linear_to_dbfs);
                    snap.block_peak_dbfs = block_peak_dbfs;
                    let secs = samples.len() as f64 / (channels_val.max(1) as f64 * rate_val.max(1) as f64);
                    loud.lock().expect("lock poisoned").advance(secs, snap.momentary_lufs, snap.short_term_lufs, snap.integrated_lufs);
                }
                Ok(gst::FlowSuccess::Ok)
            })
            .build(),
    );

    // Bus-Watcher für die `level`-Element-Message (gleiches Muster wie
    // `omp-viewer::audio_meters::run`, hier lokal statt in der äußeren
    // Kommando-Schleife, weil `run()` unten mehrere Verbindungen über
    // ihre Lebenszeit hinweg bedient — der Watcher lebt nur so lange wie
    // diese eine `ActiveBranch`).
    let watcher_alive = Arc::new(AtomicBool::new(true));
    {
        let bus = pipeline.bus().expect("pipeline has a bus");
        let tx = tx.clone();
        let watcher_alive = watcher_alive.clone();
        std::thread::spawn(move || {
            loop {
                if !watcher_alive.load(Ordering::Relaxed) {
                    break;
                }
                let Some(msg) = bus.timed_pop_filtered(gst::ClockTime::from_mseconds(500), &[gst::MessageType::Element, gst::MessageType::Eos]) else {
                    continue;
                };
                if matches!(msg.view(), gst::MessageView::Eos(_)) {
                    break;
                }
                let gst::MessageView::Element(el) = msg.view() else { continue };
                let Some(structure) = el.structure() else { continue };
                if structure.name() != "level" {
                    continue;
                }
                let name = msg.src().map(|o| o.name().to_string()).unwrap_or_default();
                if name != level_name {
                    continue;
                }
                let Some((rms, peak)) = parse_level_message(structure) else { continue };
                let _ = tx.send(Event::LevelMeter { rms, peak });
            }
        });
    }

    pipeline.set_state(gst::State::Playing).map_err(|e| format!("set state playing: {e}"))?;

    Ok(ActiveBranch { pipeline, _input: input, watcher_alive })
}

pub fn run(
    context: Arc<MxlContext>,
    tx: UnboundedSender<Event>,
    shutdown: Arc<AtomicBool>,
    ready: oneshot::Sender<Result<AudioHandle, String>>,
    heartbeat: Arc<AtomicU64>,
    measurements: Measurements,
) {
    if gst::init().is_err() {
        let _ = ready.send(Err("gst init failed (audio)".to_string()));
        return;
    }

    let (commands_tx, commands_rx): (Sender<Command>, Receiver<Command>) = std::sync::mpsc::channel();
    let flowed = Arc::new(AtomicBool::new(false));
    let loudness = Arc::new(Mutex::new(LoudnessSnapshot::default()));
    let _ = ready.send(Ok(AudioHandle { commands: commands_tx, loudness: loudness.clone(), flowed: flowed.clone() }));

    let mut active: Option<ActiveBranch> = None;
    // Root-Cause-Fund Bugliste 2026-09-25 #3 (gleiches Muster wie
    // `omp-viewer::pipeline::run`): merkt sich die zuletzt gewünschte,
    // noch nicht erfolgreich verbundene Quelle für den Timeout-Retry
    // unten.
    let mut retry_target: Option<String> = None;
    loop {
        heartbeat.fetch_add(1, Ordering::Relaxed);
        if shutdown.load(Ordering::Relaxed) {
            break;
        }
        match commands_rx.recv_timeout(Duration::from_millis(500)) {
            Ok(Command::Connect(flow_id)) => {
                active = None;
                *loudness.lock().expect("lock poisoned") = LoudnessSnapshot::default();
                measurements.reset();
                match build(&context, &flow_id, tx.clone(), loudness.clone(), flowed.clone(), &measurements) {
                    Ok(branch) => {
                        active = Some(branch);
                        retry_target = None;
                    }
                    Err(e) => {
                        eprintln!("omp-scope: audio connect {flow_id} failed: {e}");
                        retry_target = Some(flow_id);
                    }
                }
            }
            Ok(Command::Disconnect) => {
                active = None;
                retry_target = None;
                *loudness.lock().expect("lock poisoned") = LoudnessSnapshot::default();
                measurements.reset();
            }
            Err(std::sync::mpsc::RecvTimeoutError::Timeout) => {
                if active.is_none()
                    && let Some(flow_id) = retry_target.clone()
                {
                    *loudness.lock().expect("lock poisoned") = LoudnessSnapshot::default();
                    measurements.reset();
                    if let Ok(branch) = build(&context, &flow_id, tx.clone(), loudness.clone(), flowed.clone(), &measurements) {
                        active = Some(branch);
                        retry_target = None;
                    }
                }
            }
            Err(std::sync::mpsc::RecvTimeoutError::Disconnected) => break,
        }
    }

    drop(active);
}
