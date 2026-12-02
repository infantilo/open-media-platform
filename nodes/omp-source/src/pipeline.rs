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

use std::sync::Arc;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::time::Duration;

use gst::prelude::*;
use gstreamer as gst;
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
}

pub enum Event {
    Fps(f64),
    Error(String),
}

/// Zeitstempel-Streifen in die Luma-Ebene eines I420-Bildes: 49 Zellen über die volle Breite, oberste 1/40 der Höhe;
/// 1 Marker (hell) + 44 Bit Epoch-Millisekunden + 4 Bit Prüfsumme (Summe der 11 Nibbles mod 16). Format wie
/// `omp-webrtc-gateway` (`decode_timestamp_strip`).
fn draw_timestamp_strip(frame: &mut [u8], width: usize, height: usize, ts_ms: u64) {
    const CELLS: usize = 49;
    let stride = width.next_multiple_of(4);
    let rows = (height / 40).max(2);
    if width < CELLS * 2 || frame.len() < stride * rows {
        return;
    }
    let ts = ts_ms & ((1 << 44) - 1);
    let chk = (0..11).map(|k| (ts >> (4 * k)) & 0xf).sum::<u64>() % 16;
    for row in frame.chunks_mut(stride).take(rows) {
        for (x, px) in row.iter_mut().take(width).enumerate() {
            let cell = x * CELLS / width;
            let on = match cell {
                0 => true,
                1..=44 => (ts >> (44 - cell)) & 1 == 1,
                _ => (chk >> (48 - cell)) & 1 == 1,
            };
            *px = if on { 235 } else { 16 };
        }
    }
    // Farbe im Streifen neutral, sonst färben die Testbalken die Zellen ein.
    let luma_len = stride * height.next_multiple_of(2);
    let chroma_stride = (width.next_multiple_of(2) / 2).next_multiple_of(4);
    let chroma_len = chroma_stride * height.next_multiple_of(2) / 2;
    for plane in 0..2 {
        let start = luma_len + plane * chroma_len;
        if let Some(c) = frame.get_mut(start..start + chroma_stride * rows.div_ceil(2)) {
            c.fill(128);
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

        let marker_mode = std::env::var("OMP_SOURCE_VIDEO_MARKER").is_ok_and(|v| v == "1");
        let mut caps_builder = gst::Caps::builder("video/x-raw");
        // `OMP_SOURCE_TIMESTAMP_STRIP=1` (Latenzmessung, `tools/browser-latency`): Erzeugungszeit als Streifen oben im Bild.
        let strip_mode = std::env::var("OMP_SOURCE_TIMESTAMP_STRIP").is_ok_and(|v| v == "1");
        if marker_mode || strip_mode {
            caps_builder = caps_builder.field("format", "I420");
        }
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
        // `OMP_SOURCE_VIDEO_MARKER=1` (Diagnose, zusammen mit `OMP_SOURCE_PATTERN=black`
        // und `OMP_SOURCE_AUDIO_WAVE=ticks`): je volle Sekunde der Pipeline-Laufzeit
        // EIN weißes Bild — passend zum Audio-Tick (Sekundenbeginn), zur echten
        // A/V-Versatzmessung der MXL-Etiketten (`omp-mediaio` `av_marker_probe`).
        if std::env::var("OMP_SOURCE_VIDEO_MARKER").is_ok_and(|v| v == "1")
            && let Some(pad) = caps.static_pad("src")
        {
            pad.add_probe(gst::PadProbeType::BUFFER, |pad, info| {
                if let Some(gst::PadProbeData::Buffer(buf)) = &mut info.data {
                    let is_marker = buf.pts().is_some_and(|p| p.nseconds() % 1_000_000_000 < 40_000_000);
                    let fmt_i420 = pad
                        .current_caps()
                        .and_then(|c| c.structure(0).and_then(|s| s.get::<String>("format").ok()))
                        .is_some_and(|f| f == "I420");
                    if is_marker && let Some(p) = buf.pts() {
                        eprintln!("MARKER video pts_ns={}", p.nseconds());
                    }
                    if is_marker && fmt_i420 {
                        let b = buf.make_mut();
                        if let Ok(mut m) = b.map_writable() {
                            m.as_mut_slice().fill(235);
                        }
                    }
                }
                gst::PadProbeReturn::Ok
            });
        }
        if strip_mode && let Some(pad) = caps.static_pad("src") {
            let (width, height) = (config.width as usize, config.height as usize);
            pad.add_probe(gst::PadProbeType::BUFFER, move |_, info| {
                if let Some(gst::PadProbeData::Buffer(buf)) = &mut info.data
                    && let Ok(now) = std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH)
                    && let Ok(mut map) = buf.make_mut().map_writable()
                {
                    draw_timestamp_strip(map.as_mut_slice(), width, height, now.as_millis() as u64);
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
        mxl_output.set_active(true);

        let audiotestsrc = gst::ElementFactory::make("audiotestsrc")
            .property("is-live", true)
            .property("freq", TONE_FREQ_HZ)
            .property("volume", 0.3f64)
            .build()
            .map_err(|e| PipelineError(format!("audiotestsrc: {e}")))?;
        // `OMP_SOURCE_AUDIO_WAVE=ticks` (Diagnose): periodische Ticks im
        // Sekundentakt — zusammen mit dem Muster `blink` ein Marker-Paar
        // zur echten A/V-Versatzmessung (`examples/av_marker_probe`).
        let wave = std::env::var("OMP_SOURCE_AUDIO_WAVE").ok().filter(|w| matches!(w.as_str(), "sine" | "ticks" | "silence")).unwrap_or_else(|| "sine".to_string());
        audiotestsrc.set_property_from_str("wave", &wave);
        if std::env::var("OMP_SOURCE_VIDEO_MARKER").is_ok_and(|v| v == "1")
            && let Some(pad) = audiotestsrc.static_pad("src")
        {
            pad.add_probe(gst::PadProbeType::BUFFER, |_pad, info| {
                if let Some(gst::PadProbeData::Buffer(buf)) = &info.data
                    && let (Some(pts), Some(off)) = (buf.pts(), Some(buf.offset()))
                {
                    // Sample-Offset des Buffer-Beginns; ein Tick beginnt bei jedem Vielfachen von 48000.
                    let n = buf.duration().map_or(0, |d| d.nseconds() * 48_000 / 1_000_000_000);
                    let next = off.div_ceil(48_000) * 48_000;
                    if next >= off && next < off + n {
                        let tick_pts = pts.nseconds() + (next - off) * 1_000_000_000 / 48_000;
                        eprintln!("MARKER audio tick pts_ns={tick_pts} (buf pts={} offset={off} samples={n})", pts.nseconds());
                    }
                }
                gst::PadProbeReturn::Ok
            });
        }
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
            gst::Element::link_many([&audiotestsrc, &audioconvert]).map_err(|e| PipelineError(format!("link audio chain: {e}")))?;
        } else {
            // Mehrkanal: je Kanal ein Mono-Sinuston (220·k Hz), zusammengeführt mit `interleave`.
            let interleave = gst::ElementFactory::make("interleave").build().map_err(|e| PipelineError(format!("interleave: {e}")))?;
            pipeline.add(&interleave).map_err(|e| PipelineError(format!("add interleave: {e}")))?;
            for k in 0..audio_channels {
                let src = gst::ElementFactory::make("audiotestsrc")
                    .property("is-live", true)
                    .property("freq", 220.0f64 * (k + 1) as f64)
                    .property("volume", 0.3f64)
                    .build()
                    .map_err(|e| PipelineError(format!("audiotestsrc: {e}")))?;
                src.set_property_from_str("wave", &wave);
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
