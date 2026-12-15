//! GStreamer-Pipeline von `omp-source`: `videotestsrc is-live=true
//! pattern=<p>` über einen `tee` in zwei Zweige — `fakesink` (FPS-Messung,
//! wie `playout`s C2-Muster) und `MxlVideoOutput` (`UMSETZUNG.md` C4).
//! Kein Valve/IS-05-Sender-Connection in v0 (Fable-Plan, `docs/decisions.md`
//! 2026-07-09): der Flow wird geschrieben, sobald die Pipeline läuft, ohne
//! extra Scharfschaltung — ein Test-Quell-Node hat nichts, das er "stumm"
//! schalten müsste, das nicht schon `omp-switcher`s Auswahl übernimmt.
//! `pattern` ist live per GStreamer-Property änderbar (keine Topologie-
//! Änderung, siehe `UMSETZUNG.md` C5).
//!
//! **Audio-Begleitton (nachgezogen, 2026-07-12):** ein zweiter, fester
//! `audiotestsrc`-Zweig läuft immer mit (kein Pattern-Wechsel wie beim
//! Video, ein Testton reicht als Software-Testmittel) und wird als
//! eigener MXL-Audio-Sender registriert — gleiches `MxlAudioOutput`-
//! Muster wie `omp-player`/`omp-audio-mixer` (C11/C12), damit z. B. der
//! Audiomischer echte externe Testquellen statt nur des internen
//! Testtons zur Auswahl hat.

use std::sync::{Arc, Mutex};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::time::Duration;

use gstreamer as gst;
use gstreamer_video as gst_video;
use gst_video::prelude::*;
use omp_mediaio::tsstrip;
use omp_mediaio::Output;
use omp_mediaio::mxl::{MxlAudioOutput, MxlContext, MxlVideoOutput};
use omp_mediaio::preview;
use tokio::sync::mpsc::UnboundedSender;
use tokio::sync::oneshot;

// Bugliste 2026-09-25 #6 (Vorschaubild-Umschalter am Switcher/Mixer,
// s. dortige UI-Bundle-Moduldoku): vierter `tee`-Zweig, exakt dasselbe
// `omp_mediaio::preview::build_mjpeg_branch`-Muster wie `omp-viewer`/
// `omp-multiviewer` — macht `omp-source` (die in dieser Entwicklungs-
// umgebung mit Abstand häufigste Crosspoint-Eingangsquelle) zum ersten
// tatsächlich vorschaubild-fähigen Switcher-Eingang; die anderen bisher
// preview-fähigen Nodes (`omp-viewer`/`omp-multiviewer`/`-custom`/
// `omp-scope`) sind reine Empfänger, kommen als Switcher-Eingang gar
// nicht in Frage. Niedrige, feste Werte (kein einstellbares `previewFps`
// wie bei `omp-viewer`) — reicht für eine Quellenauswahl-Kachel, keine
// vollwertige Vorschau.
const PREVIEW_WIDTH: u32 = 320;
const PREVIEW_HEIGHT: u32 = 180;
const PREVIEW_FPS: i32 = 5;
const PREVIEW_JPEG_QUALITY: i32 = 70;

/// Fallback, falls `main.rs` keine `OMP_WIDTH`/`OMP_HEIGHT`-Umgebungs-
/// variable findet (Kapitel 15, docs/END-GOAL-FEATURES.md §15.3c,
/// 2026-07-17: Workflow-Auflösungs-Setting) — `Config::width`/`height`
/// tragen den tatsächlich verwendeten Wert, diese Konstanten sind nur
/// noch der Default dafür, keine feste Pipeline-Vorgabe mehr.
pub const DEFAULT_WIDTH: u32 = 640;
pub const DEFAULT_HEIGHT: u32 = 480;
pub const FRAMERATE_NUMERATOR: u32 = 25;
pub const FRAMERATE_DENOMINATOR: u32 = 1;
pub const SAMPLE_RATE: u32 = 48000;
/// Standard-Kanalzahl des Tons.
pub const DEFAULT_CHANNELS: u32 = 2;

/// Kanalzahl des Tons: `OMP_AUDIO_CHANNELS` (1…64, Standard 2). Bei mehr (oder weniger) als 2 Kanälen erzeugt jeder Kanal einen eigenen
/// Sinuston (Kanal k = 220·k Hz) — Testquelle für Mehrkanalton und Tonteiler: aus der Frequenz erkennt man, welcher Kanal wo ankommt.
pub fn channels() -> u32 {
    std::env::var("OMP_AUDIO_CHANNELS").ok().and_then(|v| v.trim().parse::<u32>().ok()).filter(|c| (1..=64).contains(c)).unwrap_or(DEFAULT_CHANNELS)
}
/// Fixer Begleitton — akustisch unterscheidbar von den 220 Hz-Vielfachen,
/// die C11/C12s dynamisch angelegte Kanäle/Items verwenden, damit ein
/// Source-Testton im Mix erkennbar bleibt.
const TONE_FREQ_HZ: f64 = 330.0;
const TONE_VOLUME: f64 = 0.3;
pub const TONE_FREQ_MIN: f64 = 20.0;
pub const TONE_FREQ_MAX: f64 = 20_000.0;
/// Wellenformen des Tons (Namen von `audiotestsrc`), zur Laufzeit wählbar.
pub const TONE_WAVES: &[&str] = &["sine", "square", "saw", "triangle", "white-noise", "pink-noise", "ticks", "silence"];

/// Aktueller Zustand des Prüftons.
#[derive(Clone, Debug)]
pub struct ToneState {
    pub wave: String,
    pub freq: f64,
    pub volume: f64,
}

pub struct Config {
    pub domain: String,
    pub flow_id: String,
    pub audio_flow_id: String,
    pub label: String,
    pub initial_pattern: String,
    pub width: u32,
    pub height: u32,
    /// Nutzerwunsch 2026-07-28: einstellbares Standard-Format je
    /// Source-Instanz (nicht mehr nur Breite/Höhe) — dieselbe
    /// Env-Var-Konvention wie `width`/`height` (0/fehlend fällt auf
    /// `FRAMERATE_NUMERATOR`/`FRAMERATE_DENOMINATOR` zurück), s. main.rs.
    pub framerate_numerator: u32,
    pub framerate_denominator: u32,
    /// Bugliste 2026-09-25 #6: MJPEG-Vorschau-Broadcaster, in `main.rs`
    /// vor dem Pipeline-Thread erzeugt (dort läuft auch der zugehörige
    /// `preview::spawn()`-HTTP-Server) — hier nur durchgereicht.
    pub preview_broadcaster: Arc<preview::Broadcaster>,
    /// Startwerte der Prüfsignale; die Handle-Methoden ändern sie zur Laufzeit.
    pub signals: Arc<TestSignals>,
    /// Wellenform ohne A/V-Marker (`OMP_SOURCE_AUDIO_WAVE`).
    pub audio_wave: String,
}

pub enum Event {
    Fps(f64),
    Error(String),
}

/// Schaltbare Prüfsignale, zur Laufzeit änderbar.
#[derive(Default)]
pub struct TestSignals {
    /// Zeitstempel-Streifen oben im Bild (Latenzmessung, [`tsstrip`]).
    pub timestamp: AtomicBool,
    /// A/V-Marker: je Sekunde ein weißes Bild und gleichzeitig ein Tonimpuls.
    pub av_marker: AtomicBool,
    /// Pegeltreppe unter dem Zeitstempel (Bildqualität).
    pub levels: AtomicBool,
}

/// Zeichnet Marker und Zeitstempel in das fertige Bild (v210 oder 8 Bit planar), ohne das Format zu ändern.
fn draw_test_signals(frame: &mut gst_video::VideoFrameRef<&mut gst::BufferRef>, marker: bool, levels: bool, ts_ms: Option<u64>) {
    use gst_video::VideoFormat as F;
    let (width, height) = (frame.width() as usize, frame.height() as usize);
    match frame.format() {
        F::V210 => {
            let stride = frame.plane_stride()[0] as usize;
            let Ok(data) = frame.plane_data_mut(0) else { return };
            if marker {
                // Ein weißes Bild: eine Zeile weiß zeichnen (neutrale Farbe) und auf alle Zeilen kopieren.
                let mut white = vec![0u8; stride];
                for group in white.chunks_exact_mut(16) {
                    for (dst, w) in group.chunks_exact_mut(4).zip([0x200u32 | (940 << 10) | (0x200 << 20), 940 | (0x200 << 10) | (940 << 20), 0x200 | (940 << 10) | (0x200 << 20), 940 | (0x200 << 10) | (940 << 20)]) {
                        dst.copy_from_slice(&w.to_le_bytes());
                    }
                }
                for row in data.chunks_mut(stride) {
                    row.copy_from_slice(&white[..row.len()]);
                }
            }
            if levels && !marker {
                tsstrip::draw_levels_v210(data, width, height);
            }
            if let Some(ts) = ts_ms {
                tsstrip::draw_v210(data, width, height, ts);
            }
        }
        F::I420 | F::Y42b | F::Y444 => {
            let stride = frame.plane_stride()[0] as usize;
            let chroma_rows = |rows: usize| if frame.format() == F::I420 { rows.div_ceil(2) } else { rows };
            let strip_rows = chroma_rows(tsstrip::rows(height));
            for plane in 1..3 {
                let chroma_stride = frame.plane_stride()[plane as usize] as usize;
                if let Ok(c) = frame.plane_data_mut(plane) {
                    let n = if marker || levels { c.len() } else if ts_ms.is_some() { (chroma_stride * strip_rows).min(c.len()) } else { 0 };
                    c[..n].fill(128);
                }
            }
            let Ok(luma) = frame.plane_data_mut(0) else { return };
            if marker {
                luma.fill(235);
            }
            if levels && !marker {
                tsstrip::draw_levels_luma8(luma, stride, width, height);
            }
            if let Some(ts) = ts_ms {
                tsstrip::draw_luma8(luma, stride, width, height, ts);
            }
        }
        other => {
            static ONCE: std::sync::Once = std::sync::Once::new();
            ONCE.call_once(|| eprintln!("omp-source: Prüfsignale werden im Bildformat {other:?} nicht gezeichnet"));
        }
    }
}

struct PipelineError(String);

impl std::fmt::Display for PipelineError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "{}", self.0)
    }
}

struct Pipeline {
    pipeline: gst::Pipeline,
    videotestsrc: gst::Element,
    tone_sources: Vec<gst::Element>,
    video_buffers: Arc<AtomicU64>,
    /// Monoton steigende Bildzahl (nie zurückgesetzt) — Grundlage der Kennzahl `video_fps` im Health-Ereignis (Audit M7).
    video_total: Arc<AtomicU64>,
    /// Sticky-Flag, einmalig gesetzt beim ersten beobachteten Video-Buffer
    /// — anders als `video_buffers` (bei jedem `take_video_fps()`-Aufruf
    /// zurückgesetzt) bleibt dies wahr, sobald die Pipeline nachweislich
    /// einmal Medien produziert hat. Grundlage des "media-ready"-Signals
    /// (`ARCHITECTURE.md` §5 Punkt 6, `UMSETZUNG.md` D5-prep) — misst nur
    /// den Video-Zweig (gleicher Umfang wie die bestehende FPS-Messung),
    /// der `tee` verteilt an den MXL-Zweig gleichzeitig, der Audio-Zweig
    /// wird nicht separat geprüft (dokumentierte Vereinfachung).
    video_flowed: Arc<AtomicBool>,
    _mxl_output: MxlVideoOutput,
    _mxl_audio_output: MxlAudioOutput,
    /// Bugliste 2026-09-25 #6: MJPEG-Vorschau-Zweig (vierter `tee`-Tap)
    /// — nur am Leben gehalten, nie einzeln angefasst (die Vorschau läuft immer mit,
    /// sobald ein Client tatsächlich pollt, s. `preview::Broadcaster`-
    /// Moduldoku für das Push-nur-bei-Abonnent-Verhalten).
    _mjpeg_elements: Vec<gst::Element>,
}

impl Pipeline {
    fn build(config: &Config) -> Result<Self, PipelineError> {
        gst::init().map_err(|e| PipelineError(format!("gst init failed: {e}")))?;

        let pipeline = gst::Pipeline::new();

        // Zustand dieser Pipeline für die Node-Diagnose (GET /diag/pipelines, Kap. 72.7)

        {

            let diag_pipeline = pipeline.clone();

            omp_node_sdk::diag::register("main", std::sync::Arc::new(move || omp_mediaio::diag::snapshot(&diag_pipeline)));

        }

        let videotestsrc = gst::ElementFactory::make("videotestsrc")
            .name("videotestsrc")
            .property("is-live", true)
            .build()
            .map_err(|e| PipelineError(format!("videotestsrc: {e}")))?;
        videotestsrc.set_property_from_str("pattern", &config.initial_pattern);

        let caps_builder = gst::Caps::builder("video/x-raw");
        let caps = gst::ElementFactory::make("capsfilter")
            .property(
                "caps",
                caps_builder
                    .field("width", config.width as i32)
                    .field("height", config.height as i32)
                    .field(
                        "framerate",
                        gst::Fraction::new(
                            config.framerate_numerator as i32,
                            config.framerate_denominator as i32,
                        ),
                    )
                    .build(),
            )
            .build()
            .map_err(|e| PipelineError(format!("capsfilter: {e}")))?;
        // Prüfsignale (Parameter `testSignal*`, Startwert `OMP_SOURCE_TIMESTAMP_STRIP`/`OMP_SOURCE_VIDEO_MARKER`): je volle
        // Sekunde der Pipeline-Laufzeit EIN weißes Bild — passend zum Audio-Tick (Sekundenbeginn).
        if let Some(pad) = caps.static_pad("src") {
            let signals = config.signals.clone();
            let frame_ns = 1_000_000_000 * u64::from(config.framerate_denominator) / u64::from(config.framerate_numerator.max(1));
            pad.add_probe(gst::PadProbeType::BUFFER, move |pad, info| {
                let stamp = signals.timestamp.load(Ordering::Relaxed);
                let marker_on = signals.av_marker.load(Ordering::Relaxed);
                let levels = signals.levels.load(Ordering::Relaxed);
                if !stamp && !marker_on && !levels {
                    return gst::PadProbeReturn::Ok;
                }
                if let Some(gst::PadProbeData::Buffer(buf)) = &mut info.data {
                    let marker = marker_on && buf.pts().is_some_and(|p| p.nseconds() % 1_000_000_000 < frame_ns);
                    let ts = stamp.then(tsstrip::epoch_ms);
                    if (marker || levels || ts.is_some())
                        && let Some(info) = pad.current_caps().and_then(|c| gst_video::VideoInfo::from_caps(&c).ok())
                        && let Ok(mut frame) = gst_video::VideoFrameRef::from_buffer_ref_writable(buf.make_mut(), &info)
                    {
                        draw_test_signals(&mut frame, marker, levels, ts);
                    }
                }
                gst::PadProbeReturn::Ok
            });
        }
        let tee = gst::ElementFactory::make("tee")
            .name("video_tee")
            .build()
            .map_err(|e| PipelineError(format!("tee: {e}")))?;

        let fps_queue = gst::ElementFactory::make("queue")
            .build()
            .map_err(|e| PipelineError(format!("queue: {e}")))?;
        let videosink = gst::ElementFactory::make("fakesink")
            .name("videosink")
            .property("sync", true)
            .build()
            .map_err(|e| PipelineError(format!("fakesink: {e}")))?;

        let mxl_queue = gst::ElementFactory::make("queue")
            .build()
            .map_err(|e| PipelineError(format!("queue (mxl): {e}")))?;

        pipeline
            .add(&videotestsrc)
            .and_then(|()| pipeline.add(&caps))
            .and_then(|()| pipeline.add(&tee))
            .and_then(|()| pipeline.add(&fps_queue))
            .and_then(|()| pipeline.add(&videosink))
            .and_then(|()| pipeline.add(&mxl_queue))
            .map_err(|e| PipelineError(format!("add elements: {e}")))?;

        gst::Element::link_many([&videotestsrc, &caps, &tee])
            .map_err(|e| PipelineError(format!("link video source chain: {e}")))?;
        gst::Element::link_many([&tee, &fps_queue, &videosink])
            .map_err(|e| PipelineError(format!("link fps branch: {e}")))?;
        gst::Element::link_many([&tee, &mxl_queue])
            .map_err(|e| PipelineError(format!("link mxl branch: {e}")))?;
        // Bugliste 2026-09-25 #6: MJPEG-über-HTTP-
        // Vorschau — `build_mjpeg_branch` fordert seinen eigenen `queue`-
        // Sink-Pad direkt vom `tee` an, kein eigener Zwischen-`queue`.
        let mjpeg_elements = preview::build_mjpeg_branch(
            &pipeline,
            &tee,
            &config.preview_broadcaster,
            PREVIEW_WIDTH,
            PREVIEW_HEIGHT,
            PREVIEW_FPS,
            PREVIEW_JPEG_QUALITY,
        )
        .map_err(PipelineError)?;

        let mxl_context = Arc::new(
            MxlContext::new(&config.domain)
                .map_err(|e| PipelineError(format!("MxlContext::new: {e}")))?,
        );
        let mxl_output = MxlVideoOutput::new(
            &pipeline,
            &mxl_queue,
            mxl_context.clone(),
            &config.flow_id,
            &config.label,
            config.width,
            config.height,
            config.framerate_numerator,
            config.framerate_denominator,
            // D8 Teil 3: kein Delay-Bedarf für dieses Ausgangsformat.
            Arc::new(AtomicU64::new(0)),
        )
        .map_err(PipelineError)?;
        // videotestsrc liefert exakt die Zielrate: kein Bild in `videorate` zurückhalten.
        mxl_output.forward_immediately();
        mxl_output.set_active(true);

        let audiotestsrc = gst::ElementFactory::make("audiotestsrc")
            .property("is-live", true)
            .property("freq", TONE_FREQ_HZ)
            .property("volume", TONE_VOLUME)
            .build()
            .map_err(|e| PipelineError(format!("audiotestsrc: {e}")))?;
        // `OMP_SOURCE_AUDIO_WAVE=ticks` (Diagnose): periodische Ticks im
        // Sekundentakt — zusammen mit dem Muster `blink` ein Marker-Paar
        // zur echten A/V-Versatzmessung (`examples/av_marker_probe`).
        let wave = config.audio_wave.clone();
        let marker_on = config.signals.av_marker.load(Ordering::Relaxed);
        audiotestsrc.set_property_from_str("wave", if marker_on { "ticks" } else { &wave });
        let mut tone_sources = Vec::new();
        // `OMP_SOURCE_AUDIO_OFFSET_MS` (Diagnose, nur Tests): verschiebt den Ton relativ zum Bild. Positiv = Ton später
        // (hinkt nach), negativ = Ton früher. Wirkt über den Pad-Versatz, also auf die Zeit der Etiketten (106.4).
        if let Some(ms) = std::env::var("OMP_SOURCE_AUDIO_OFFSET_MS").ok().and_then(|v| v.parse::<i64>().ok())
            && let Some(pad) = audiotestsrc.static_pad("src")
        {
            pad.set_offset(ms * 1_000_000);
        }
        let audioconvert = gst::ElementFactory::make("audioconvert")
            .build()
            .map_err(|e| PipelineError(format!("audioconvert: {e}")))?;
        let audio_channels = channels();
        pipeline.add(&audioconvert).map_err(|e| PipelineError(format!("add audio elements: {e}")))?;
        if audio_channels == DEFAULT_CHANNELS {
            pipeline.add(&audiotestsrc).map_err(|e| PipelineError(format!("add audio elements: {e}")))?;
            tone_sources.push(audiotestsrc.clone());
            gst::Element::link_many([&audiotestsrc, &audioconvert]).map_err(|e| PipelineError(format!("link audio chain: {e}")))?;
        } else {
            // Mehrkanal: je Kanal ein Mono-Sinuston (220·k Hz), zusammengeführt mit `interleave`.
            let interleave = gst::ElementFactory::make("interleave").build().map_err(|e| PipelineError(format!("interleave: {e}")))?;
            pipeline.add(&interleave).map_err(|e| PipelineError(format!("add interleave: {e}")))?;
            for k in 0..audio_channels {
                let src = gst::ElementFactory::make("audiotestsrc")
                    .property("is-live", true)
                    .property("freq", 220.0f64 * (k + 1) as f64)
                    .property("volume", TONE_VOLUME)
                    .build()
                    .map_err(|e| PipelineError(format!("audiotestsrc: {e}")))?;
                src.set_property_from_str("wave", if marker_on { "ticks" } else { &wave });
                tone_sources.push(src.clone());
                let caps = gst::ElementFactory::make("capsfilter")
                    .property("caps", gst::Caps::builder("audio/x-raw").field("channels", 1i32).field("rate", SAMPLE_RATE as i32).build())
                    .build()
                    .map_err(|e| PipelineError(format!("capsfilter: {e}")))?;
                pipeline.add_many([&src, &caps]).map_err(|e| PipelineError(format!("add audio elements: {e}")))?;
                src.link(&caps).map_err(|e| PipelineError(format!("link audio chain: {e}")))?;
                let pad = interleave.request_pad_simple("sink_%u").ok_or_else(|| PipelineError("interleave: kein Eingang".into()))?;
                caps.static_pad("src").ok_or_else(|| PipelineError("capsfilter ohne src".into()))?.link(&pad).map_err(|e| PipelineError(format!("link interleave: {e}")))?;
            }
            interleave.link(&audioconvert).map_err(|e| PipelineError(format!("link audio chain: {e}")))?;
        }

        let mxl_audio_output = MxlAudioOutput::new(
            &pipeline,
            &audioconvert,
            mxl_context.clone(),
            &config.audio_flow_id,
            &config.label,
            SAMPLE_RATE,
            audio_channels,
        )
        .map_err(PipelineError)?;
        mxl_audio_output.set_active(true);

        let video_buffers = Arc::new(AtomicU64::new(0));
        let video_flowed = Arc::new(AtomicBool::new(false));
        let video_total = Arc::new(AtomicU64::new(0));
        let total = video_total.clone();
        let counter = video_buffers.clone();
        let flowed = video_flowed.clone();
        let video_sink_pad = videosink
            .static_pad("sink")
            .expect("fakesink has a sink pad");
        video_sink_pad.add_probe(gst::PadProbeType::BUFFER, move |_pad, _info| {
            counter.fetch_add(1, Ordering::Relaxed);
            total.fetch_add(1, Ordering::Relaxed);
            flowed.store(true, Ordering::Relaxed);
            gst::PadProbeReturn::Ok
        });

        // A/V-Versatz: Bild-PTS liegen sonst beliebig zum MXL-Bildraster und werden beim
        // Schreiben bis zu einem Bild verschoben, Ton (Sample-genau) nicht → bis ~40 ms
        // Ton-Vorlauf. Laufzeit 0 auf den nächsten Rasterpunkt legen: Bild- und Ton-PTS
        // treffen dann exakt das Raster (40 ms = Vielfaches von 1/48000 s).
        // ACHTUNG: derzeit AUS (nur mit OMP_SOURCE_GRID_BASETIME=1). Gemessen 2026-10-14: mit diesem
        // Block liefert der Source nach ~1 s keine Bilder mehr (0 fps, Flow ungültig) — Ursache offen.
        let grid_basetime = std::env::var("OMP_SOURCE_GRID_BASETIME").is_ok_and(|v| v == "1");
        if let Some(grid) = mxl_context.index_to_ns(
            mxl_context.ns_to_index(mxl_context.now_ns(), config.framerate_numerator, config.framerate_denominator).unwrap_or(0) + 1,
            config.framerate_numerator,
            config.framerate_denominator,
        ) {
            let tai_now = mxl_context.now_ns();
            // Die Uhr der PIPELINE (nicht blind die Systemuhr): sonst steht die Laufzeit falsch und
            // der Live-Source liefert nichts mehr (gemessen: 0 fps).
            let clock = pipeline.pipeline_clock();
            if grid_basetime && grid > tai_now {
                pipeline.set_start_time(gst::ClockTime::NONE);
                pipeline.set_base_time(clock.time() + gst::ClockTime::from_nseconds(grid - tai_now));
            }
        }
        pipeline
            .set_state(gst::State::Playing)
            .map_err(|e| PipelineError(format!("set state playing: {e}")))?;

        Ok(Pipeline {
            pipeline,
            videotestsrc,
            tone_sources,
            video_buffers,
            video_total,
            video_flowed,
            _mxl_output: mxl_output,
            _mxl_audio_output: mxl_audio_output,
            _mjpeg_elements: mjpeg_elements,
        })
    }

    fn poll_error(&self, timeout: Duration) -> Option<String> {
        let bus = self.pipeline.bus()?;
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

    fn take_video_fps(&self) -> f64 {
        self.video_buffers.swap(0, Ordering::Relaxed) as f64
    }

    fn shutdown(&self) {
        let _ = self.pipeline.set_state(gst::State::Null);
    }
}

/// Griff auf die laufende Pipeline für den async Node-Lifecycle: erlaubt,
/// `pattern` live zu ändern (Property-Set, kein Pipeline-Neuaufbau) und das
/// "media-ready"-Signal abzufragen (`ARCHITECTURE.md` §5 Punkt 6).
#[derive(Clone)]
pub struct PipelineHandle {
    videotestsrc: gst::Element,
    tone_sources: Vec<gst::Element>,
    pub signals: Arc<TestSignals>,
    /// Wellenform, Grundfrequenz und Pegel des Tons; zur Laufzeit änderbar (`toneWave`, `toneFreq`, `toneVolume`).
    tone: Arc<Mutex<ToneState>>,
    video_flowed: Arc<AtomicBool>,
    video_total: Arc<AtomicU64>,
}

impl PipelineHandle {
    /// Zähler der erzeugten Bilder (monoton) für `register_rate_kpi`.
    pub fn video_counter(&self) -> Arc<AtomicU64> {
        self.video_total.clone()
    }

    pub fn set_pattern(&self, pattern: &str) {
        self.videotestsrc.set_property_from_str("pattern", pattern);
    }

    /// Schaltet den A/V-Marker (Bild folgt über das Flag, Ton über die Wellenform).
    pub fn set_av_marker(&self, on: bool) {
        self.signals.av_marker.store(on, Ordering::Relaxed);
        self.apply_wave();
    }

    /// Wellenform, die gerade ins Gerät geht: der A/V-Marker erzwingt Ticks, sonst gilt `toneWave`.
    fn apply_wave(&self) {
        let wave = self.tone.lock().expect("lock poisoned").wave.clone();
        let on = self.signals.av_marker.load(Ordering::Relaxed);
        for src in &self.tone_sources {
            src.set_property_from_str("wave", if on { "ticks" } else { &wave });
        }
    }

    pub fn tone(&self) -> ToneState {
        self.tone.lock().expect("lock poisoned").clone()
    }

    pub fn set_tone_wave(&self, wave: &str) -> bool {
        if !TONE_WAVES.contains(&wave) {
            return false;
        }
        self.tone.lock().expect("lock poisoned").wave = wave.to_string();
        self.apply_wave();
        true
    }

    /// Grundfrequenz in Hz. Stereo: beide Kanäle gleich; Mehrkanal: Kanal k = Grundfrequenz · k.
    pub fn set_tone_freq(&self, hz: f64) -> bool {
        if !(TONE_FREQ_MIN..=TONE_FREQ_MAX).contains(&hz) {
            return false;
        }
        self.tone.lock().expect("lock poisoned").freq = hz;
        let n = self.tone_sources.len();
        for (k, src) in self.tone_sources.iter().enumerate() {
            let f = if n == 1 { hz } else { hz * (k + 1) as f64 };
            src.set_property("freq", f.min(TONE_FREQ_MAX));
        }
        true
    }

    pub fn set_tone_volume(&self, volume: f64) -> bool {
        if !(0.0..=1.0).contains(&volume) {
            return false;
        }
        self.tone.lock().expect("lock poisoned").volume = volume;
        for src in &self.tone_sources {
            src.set_property("volume", volume);
        }
        true
    }

    /// Ob mindestens ein echter Video-Buffer durch die Pipeline geflossen
    /// ist — genutzt als `MediaReadySource::Probe`, s. `main.rs`.
    pub fn media_ready(&self) -> bool {
        self.video_flowed.load(Ordering::Relaxed)
    }

}

pub fn run(
    config: Config,
    tx: UnboundedSender<Event>,
    shutdown: Arc<AtomicBool>,
    ready: oneshot::Sender<Result<PipelineHandle, String>>,
    heartbeat: Arc<AtomicU64>,
) {
    let pipeline = match Pipeline::build(&config) {
        Ok(p) => p,
        Err(e) => {
            let _ = tx.send(Event::Error(e.to_string()));
            let _ = ready.send(Err(e.to_string()));
            return;
        }
    };

    let _ = ready.send(Ok(PipelineHandle {
        videotestsrc: pipeline.videotestsrc.clone(),
        tone_sources: pipeline.tone_sources.clone(),
        signals: config.signals.clone(),
        tone: Arc::new(Mutex::new(ToneState {
            wave: config.audio_wave.clone(),
            freq: if pipeline.tone_sources.len() == 1 { TONE_FREQ_HZ } else { 220.0 },
            volume: TONE_VOLUME,
        })),
        video_flowed: pipeline.video_flowed.clone(),
        video_total: pipeline.video_total.clone(),
    }));

    loop {
        // omp_node_sdk::liveness::LivenessMonitor (docs/decisions.md
        // Nachtrag 130) — tickt jeden Durchlauf, unabhängig davon, ob
        // dabei ein Fehler/Fps-Event anfiel, s. `main.rs`s
        // `register_worker`-Aufruf.
        heartbeat.fetch_add(1, Ordering::Relaxed);
        if shutdown.load(Ordering::Relaxed) {
            break;
        }
        if let Some(err) = pipeline.poll_error(Duration::from_secs(1)) {
            let _ = tx.send(Event::Error(err));
            break;
        }
        let _ = tx.send(Event::Fps(pipeline.take_video_fps()));
    }

    pipeline.shutdown();
}
