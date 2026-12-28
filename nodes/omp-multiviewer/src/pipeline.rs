//! GStreamer-Pipeline von `omp-multiviewer` (dynamische Eingangszahl,
//! Nutzeranforderung 2026-07-12): ein `compositor`-Grid, eine Kachel pro
//! per IS-04-Discovery gefundenem MXL-Video-Sender (gleicher Discovery-
//! /Rebuild-Stil wie `omp-switcher`, C7: eine geänderte externe
//! Quellenmenge baut die **gesamte** Pipeline neu auf, kein dynamisches
//! Pad-Relinking) — anders als der Switcher aber alle Quellen
//! **gleichzeitig** sichtbar (Compositor-Grid statt `input-selector`),
//! wie C10s DVE-Kompositing (`xpos`/`ypos`/`width`/`height` als
//! `compositor`-Sink-Pad-Properties). Ausgang ist reines Monitoring
//! (MJPEG-über-HTTP, `omp_mediaio::preview` — dieselbe, aus `omp-viewer`
//! (C6) hierher extrahierte Encode-Kette) statt eines MXL-Sende-Flows:
//! ein Multiviewer speist in der Praxis eine Bedienplatz-Anzeige, kein
//! weiterverkettbares Programmsignal.

use std::sync::atomic::{AtomicBool, AtomicI32, AtomicU64, Ordering};
use std::sync::mpsc::{Receiver, Sender};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use gst::prelude::*;
use gstreamer as gst;
use omp_mediaio::mxl::{MxlContext, MxlVideoInput};
use omp_mediaio::preview::{self, Broadcaster};
use tokio::sync::mpsc::UnboundedSender;
use tokio::sync::oneshot;

pub const TILE_WIDTH: u32 = 320;
pub const TILE_HEIGHT: u32 = 180;
/// Bildrate der Vorschau (Parameter `previewFps`): zugleich Takt des Rasters und der Eingänge.
pub const PREVIEW_FPS_DEFAULT: i32 = 5;
pub const PREVIEW_FPS_MIN: i32 = 1;
pub const PREVIEW_FPS_MAX: i32 = 25;
const PREVIEW_JPEG_QUALITY: i32 = 70;
/// Bei 0 Quellen zeigt der Multiviewer ein einzelnes Schwarzbild in
/// Kachelgröße statt eines leeren/fehlerhaften Canvas.
const EMPTY_CANVAS_TILES: (u32, u32) = (1, 1);

pub struct Config {
    pub domain: String,
}

#[derive(Debug, Clone)]
pub struct DiscoveredInput {
    pub sender_id: String,
    pub label: String,
    pub flow_id: String,
    /// Kapitel 15 Teil 3 (docs/END-GOAL-FEATURES.md §15.4): per
    /// `urn:x-nmos:tag:grouphint/v1.0` gefundener Lowres-Begleit-Sender
    /// dieser Quelle — `None`, wenn die Quelle keinen meldet (Rückfall
    /// auf `flow_id`/Highres+Downscale, unverändertes Verhalten vor
    /// diesem Schritt) oder wenn die Aktivierung beim Quell-Node
    /// fehlschlug (`main.rs::discovery_loop`, dort auf `None`
    /// zurückgesetzt statt eine dauerhaft schwarze Kachel zu riskieren).
    pub lowres_sender_id: Option<String>,
    pub lowres_flow_id: Option<String>,
}

pub enum Event {
    Error(String),
}

enum Command {
    SetInputs(Vec<DiscoveredInput>),
    SetFps,
}

#[derive(Clone)]
pub struct PipelineHandle {
    commands: Sender<Command>,
    /// "media-ready"-Flags aller aktuell aktiven Eingänge (s.
    /// `ActivePipeline::flowed`) — bei jeder Quellenmengen-Änderung neu
    /// befüllt (analog `omp-switcher`, C7).
    flowed: Arc<Mutex<Vec<Arc<AtomicBool>>>>,
    fps: Arc<AtomicI32>,
}

impl PipelineHandle {
    pub fn preview_fps(&self) -> i32 {
        self.fps.load(Ordering::Relaxed)
    }

    /// Wird auf den gültigen Bereich begrenzt; die Pipeline baut sich mit der neuen Rate neu auf.
    pub fn set_preview_fps(&self, fps: i32) {
        let fps = fps.clamp(PREVIEW_FPS_MIN, PREVIEW_FPS_MAX);
        if self.fps.swap(fps, Ordering::Relaxed) != fps {
            let _ = self.commands.send(Command::SetFps);
        }
    }

    pub fn set_inputs(&self, inputs: Vec<DiscoveredInput>) {
        let _ = self.commands.send(Command::SetInputs(inputs));
    }

    /// "media-ready" (ARCHITECTURE.md §5 Punkt 6, UMSETZUNG.md D5-prep-2): ein
    /// reiner Monitor ohne deklarierte Quellen hat nichts abzuwarten
    /// (vakuos "bereit", Schwarzbild-Fallback, s. `build()`); sind
    /// Quellen deklariert, genügt mindestens eine tatsächlich fließende
    /// Kachel — ein einzelner ausgefallener Zubringer soll den Monitor
    /// nicht als "nicht bereit" erscheinen lassen, solange er noch
    /// irgendetwas zeigt.
    pub fn media_ready(&self) -> bool {
        let flowed = self.flowed.lock().expect("lock poisoned");
        flowed.is_empty() || flowed.iter().any(|f| f.load(Ordering::Relaxed))
    }
}

/// Rasterlayout für `n` Kacheln: möglichst quadratisch (Spalten =
/// aufgerundete Wurzel), damit das Grid bei wachsender Quellenzahl nicht
/// einseitig in die Breite/Höhe ausufert.
fn grid_dimensions(n: usize) -> (u32, u32) {
    if n == 0 {
        return EMPTY_CANVAS_TILES;
    }
    let cols = (n as f64).sqrt().ceil() as u32;
    let rows = (n as u32).div_ceil(cols);
    (cols, rows)
}

/// Vergleicht zwei Discovery-Ergebnisse per Sender-ID-Menge (Reihenfolge
/// egal) — identisch zu `omp-switcher`s gleichnamiger Funktion (C7).
fn inputs_changed(current: &[DiscoveredInput], new: &[DiscoveredInput]) -> bool {
    // Auch die Flows zählen: eine neu gestartete Quelle behält ihre Sender-ID, schreibt aber in einen neuen Flow.
    fn keys(inputs: &[DiscoveredInput]) -> Vec<(&str, &str, Option<&str>)> {
        let mut keys: Vec<_> = inputs.iter().map(|i| (i.sender_id.as_str(), i.flow_id.as_str(), i.lowres_flow_id.as_deref())).collect();
        keys.sort_unstable();
        keys
    }
    keys(current) != keys(new)
}

struct ActivePipeline {
    pipeline: gst::Pipeline,
    _inputs: Vec<MxlVideoInput>,
    flowed: Vec<Arc<AtomicBool>>,
    /// Flows mit Platzhalter statt Bild; sobald einer auftaucht, wird neu aufgebaut.
    missing: Vec<String>,
    built: std::time::Instant,
}

impl Drop for ActivePipeline {
    fn drop(&mut self) {
        let _ = self.pipeline.set_state(gst::State::Null);
    }
}

const RETRY_MISSING: Duration = Duration::from_secs(5);
const STALL_LIMIT: Duration = Duration::from_secs(15);

/// Format aller Kacheln, Platzhalter und der Leinwand: fest I420 mit HD-Farbraum. Ohne Vorgabe handeln
/// `videotestsrc` und `compositor` ein 16-Bit-Format aus, das je Ausgabebild gewandelt werden muss.
fn layer_caps() -> gst::caps::Builder<gst::caps::NoFeature> {
    gst::Caps::builder("video/x-raw").field("format", "I420").field("chroma-site", "mpeg2").field("colorimetry", "bt709")
}

fn tile_caps() -> gst::Caps {
    layer_caps()
        .field("width", TILE_WIDTH as i32)
        .field("height", TILE_HEIGHT as i32)
        // Quadratische Pixel, sonst passt `videoscale` das Seitenverhältnis statt der Bildgröße an.
        .field("pixel-aspect-ratio", gst::Fraction::new(1, 1))
        .build()
}

/// Schwarze Fläche in Kachelgröße und Rasterrate (Platzhalter bzw. leeres Raster).
fn black_source(pipeline: &gst::Pipeline, fps: i32) -> Result<gst::Element, String> {
    let src = gst::ElementFactory::make("videotestsrc").property("is-live", true).build().map_err(|e| format!("videotestsrc (black): {e}"))?;
    src.set_property_from_str("pattern", "black");
    let caps = gst::ElementFactory::make("capsfilter")
        .property("caps", layer_caps().field("width", TILE_WIDTH as i32).field("height", TILE_HEIGHT as i32).field("framerate", gst::Fraction::new(fps, 1)).build())
        .build()
        .map_err(|e| format!("capsfilter (black): {e}"))?;
    pipeline.add(&src).and_then(|()| pipeline.add(&caps)).map_err(|e| format!("add black source: {e}"))?;
    src.link(&caps).map_err(|e| format!("link black source: {e}"))?;
    Ok(caps)
}

fn flow_exists(domain: &str, flow_id: &str) -> bool {
    std::path::Path::new(domain).join(format!("{flow_id}.mxl-flow")).join("flow_def.json").exists()
}

fn build(
    context: &Arc<MxlContext>,
    broadcaster: &Arc<Broadcaster>,
    inputs: &[DiscoveredInput],
    fps: i32,
) -> Result<ActivePipeline, String> {
    let pipeline = gst::Pipeline::new();
    // Zustand dieser Pipeline für die Node-Diagnose (GET /diag/pipelines, Kap. 72.7)
    {
        let diag_pipeline = pipeline.clone();
        omp_node_sdk::diag::register("main", std::sync::Arc::new(move || omp_mediaio::diag::snapshot(&diag_pipeline)));
    }
    let (cols, rows) = grid_dimensions(inputs.len());
    let canvas_width = cols * TILE_WIDTH;
    let canvas_height = rows * TILE_HEIGHT;

    let comp = gst::ElementFactory::make("compositor")
        .name("grid")
        .build()
        .map_err(|e| format!("compositor: {e}"))?;
    pipeline
        .add(&comp)
        .map_err(|e| format!("add compositor: {e}"))?;
    // Ein Misch-Thread genügt; die Automatik (Pool je CPU-Kern) kostet spürbar mehr.
    comp.set_property("max-threads", 1u32);

    let mut mxl_inputs = Vec::with_capacity(inputs.len());
    let mut flowed = Vec::with_capacity(inputs.len());
    let mut missing = Vec::new();
    if inputs.is_empty() {
        let black = black_source(&pipeline, fps)?;
        let pad = comp
            .request_pad_simple("sink_0")
            .ok_or("compositor: request sink_0 failed")?;
        black
            .static_pad("src")
            .ok_or("black source: no src pad")?
            .link(&pad)
            .map_err(|e| format!("link black source to compositor: {e}"))?;
    } else {
        for (i, input) in inputs.iter().enumerate() {
            // Kapitel 15 Teil 3: bevorzugt den Lowres-Flow lesen, sofern
            // vorhanden und aktiviert (`main.rs::discovery_loop`) — jede
            // Kachel skaliert ohnehin auf `TILE_WIDTH`×`TILE_HEIGHT`
            // herunter (s. `videoscale`/`capsfilter` unten), `MxlVideoInput`
            // selbst braucht keine Anpassung (liest die tatsächliche
            // Flow-Auflösung aus dem MXL-Flow-Def, s. `omp-mediaio::mxl`).
            let read_flow_id = input.lowres_flow_id.as_deref().unwrap_or(&input.flow_id);
            // Eine nicht lesbare Quelle kostet nur ihre Kachel (schwarzes Platzhalterbild), nicht das ganze Raster.
            let mxl_input = MxlVideoInput::new(&pipeline, context.clone(), read_flow_id)
                .inspect_err(|e| eprintln!("omp-multiviewer: Quelle {} nicht lesbar: {e}", input.sender_id))
                .ok();
            // Nur so viele Bilder aus MXL lesen, wie die Vorschau zeigt (der Lese-Thread verwirft den Rest vor der
            // Kopie und der Wandlung) und jedes sofort weitergeben.
            if let Some(i) = &mxl_input {
                i.emit_immediately();
                i.max_fps.store(fps, Ordering::Relaxed);
            }
            let (head, label) = match &mxl_input {
                Some(i) => (i.tail.clone(), input.label.clone()),
                None => {
                    missing.push(read_flow_id.to_string());
                    let src = black_source(&pipeline, fps)?;
                    (src, format!("{} — kein Signal", input.label))
                }
            };

            let videoconvert = gst::ElementFactory::make("videoconvert")
                .build()
                .map_err(|e| format!("videoconvert (tile {i}): {e}"))?;
            let videoscale = gst::ElementFactory::make("videoscale")
                .build()
                .map_err(|e| format!("videoscale (tile {i}): {e}"))?;
            let caps = gst::ElementFactory::make("capsfilter")
                .property("caps", tile_caps())
                .build()
                .map_err(|e| format!("capsfilter (tile {i}): {e}"))?;
            // UMD-artiges Textoverlay mit der IS-04-Sender-Bezeichnung
            // dieser Kachel (Nutzeranforderung 2026-07-12) — nach der
            // Kachelgröße statt vorher, damit Textgröße/-position pro
            // Kachel konsistent bleiben, unabhängig von der jeweiligen
            // Quellauflösung.
            // `valignment`/`halignment` sind GEnums, keine Strings — s.
            // Kommentar in omp-viewer/src/pipeline.rs (per Absturz
            // gefunden).
            let umd = gst::ElementFactory::make("textoverlay")
                .property("text", label.as_str())
                .property("shaded-background", true)
                .property("font-desc", "Sans Bold 13")
                .build()
                .map_err(|e| format!("textoverlay (tile {i}): {e}"))?;
            umd.set_property_from_str("valignment", "bottom");
            umd.set_property_from_str("halignment", "center");

            pipeline
                .add(&videoconvert)
                .and_then(|()| pipeline.add(&videoscale))
                .and_then(|()| pipeline.add(&caps))
                .and_then(|()| pipeline.add(&umd))
                .map_err(|e| format!("add tile {i} elements: {e}"))?;
            gst::Element::link_many([&head, &videoconvert, &videoscale, &caps, &umd])
                .map_err(|e| format!("link tile {i} chain: {e}"))?;

            let pad = comp
                .request_pad_simple(&format!("sink_{i}"))
                .ok_or_else(|| format!("compositor: request sink_{i} failed"))?;
            umd.static_pad("src")
                .ok_or("tile textoverlay: no src pad")?
                .link(&pad)
                .map_err(|e| format!("link tile {i} to compositor: {e}"))?;

            let col = (i as u32) % cols;
            let row = (i as u32) / cols;
            pad.set_property("xpos", (col * TILE_WIDTH) as i32);
            pad.set_property("ypos", (row * TILE_HEIGHT) as i32);
            pad.set_property("width", TILE_WIDTH as i32);
            pad.set_property("height", TILE_HEIGHT as i32);

            if let Some(mxl_input) = mxl_input {
                flowed.push(mxl_input.flowed_handle());
                mxl_inputs.push(mxl_input);
            }
        }
    }

    // Ausgabeformat des Grids fest auf I420 (Nutzerfund 2026-09-30, Automatic
    // Multiviewer "nicht verbunden" trotz laufender Quelle): MXL liefert
    // v210, ohne Vorgabe reichte die Kachelkette v210 bis zum `compositor`
    // durch, der es als Ausgabeformat wählte — der MJPEG-Zweig
    // (`videoscale ! videorate ! jpegenc`, kein `videoconvert`) kann v210
    // nicht encodieren, die Aushandlung scheiterte still und der
    // `compositor` blieb nach dem ersten Bild stehen (Vorschau dauerhaft
    // 503).
    let grid_caps = gst::ElementFactory::make("capsfilter")
        .property(
            "caps",
            layer_caps().field("width", canvas_width as i32).field("height", canvas_height as i32).field("framerate", gst::Fraction::new(fps, 1)).build(),
        )
        .build()
        .map_err(|e| format!("capsfilter (grid): {e}"))?;
    pipeline.add(&grid_caps).map_err(|e| format!("add grid capsfilter: {e}"))?;
    comp.link(&grid_caps).map_err(|e| format!("link compositor to grid capsfilter: {e}"))?;

    preview::build_mjpeg_branch(
        &pipeline,
        &grid_caps,
        broadcaster,
        canvas_width,
        canvas_height,
        fps,
        PREVIEW_JPEG_QUALITY,
    )?;

    pipeline
        .set_state(gst::State::Playing)
        .map_err(|e| format!("set state playing: {e}"))?;

    Ok(ActivePipeline {
        pipeline,
        _inputs: mxl_inputs,
        flowed,
        missing,
        built: std::time::Instant::now(),
    })
}

/// Läuft auf einem eigenen Thread (analog `omp-switcher::pipeline::run`,
/// C7): baut sofort ein leeres (Schwarzbild-)Grid, wartet danach auf
/// Discovery-getriebene `SetInputs`-Kommandos und baut bei jeder
/// Änderung komplett neu.
pub fn run(
    config: Config,
    broadcaster: Arc<Broadcaster>,
    tx: UnboundedSender<Event>,
    shutdown: Arc<AtomicBool>,
    ready: oneshot::Sender<Result<PipelineHandle, String>>,
    heartbeat: Arc<AtomicU64>,
) {
    let fps = Arc::new(AtomicI32::new(PREVIEW_FPS_DEFAULT));
    if let Err(e) = gst::init() {
        let msg = format!("gst init failed: {e}");
        let _ = tx.send(Event::Error(msg.clone()));
        let _ = ready.send(Err(msg));
        return;
    }

    let context = match MxlContext::new(&config.domain) {
        Ok(c) => Arc::new(c),
        Err(e) => {
            let _ = tx.send(Event::Error(e.clone()));
            let _ = ready.send(Err(e));
            return;
        }
    };

    let flowed_slot: Arc<Mutex<Vec<Arc<AtomicBool>>>> = Arc::new(Mutex::new(Vec::new()));

    let mut current_inputs: Vec<DiscoveredInput> = Vec::new();
    let mut active = match build(&context, &broadcaster, &current_inputs, fps.load(Ordering::Relaxed)) {
        Ok(p) => {
            *flowed_slot.lock().expect("lock poisoned") = p.flowed.clone();
            Some(p)
        }
        Err(e) => {
            let _ = tx.send(Event::Error(format!("initial build failed: {e}")));
            let _ = ready.send(Err(e));
            return;
        }
    };

    let (commands_tx, commands_rx): (Sender<Command>, Receiver<Command>) =
        std::sync::mpsc::channel();
    let _ = ready.send(Ok(PipelineHandle {
        commands: commands_tx,
        flowed: flowed_slot.clone(),
        fps: fps.clone(),
    }));

    let mut watch = omp_mediaio::preview::FrameWatch::default();

    loop {
        // omp_node_sdk::liveness::LivenessMonitor (docs/decisions.md
        // Nachtrag 130/131).
        heartbeat.fetch_add(1, Ordering::Relaxed);
        if shutdown.load(Ordering::Relaxed) {
            break;
        }
        match commands_rx.recv_timeout(Duration::from_millis(500)) {
            Ok(Command::SetInputs(inputs)) => {
                // Discovery meldet unverändert bei jedem 2s-Tick erneut
                // (wie omp-switcher, C7) — nur bei tatsächlich anderer
                // Quellenmenge neu aufbauen, sonst würde das Grid alle 2s
                // sichtbar flackern.
                if inputs_changed(&current_inputs, &inputs) {
                    current_inputs = inputs;
                    watch.restart();
                    active = None; // Reader-Threads/State-Null vor dem Neuaufbau stoppen.
                    match build(&context, &broadcaster, &current_inputs, fps.load(Ordering::Relaxed)) {
                        Ok(p) => {
                            *flowed_slot.lock().expect("lock poisoned") = p.flowed.clone();
                            active = Some(p);
                        }
                        Err(e) => {
                            let _ = tx.send(Event::Error(format!(
                                "rebuild with {} inputs failed: {e}",
                                current_inputs.len()
                            )));
                        }
                    }
                }
            }
            Ok(Command::SetFps) => {
                watch.restart();
                active = None;
                match build(&context, &broadcaster, &current_inputs, fps.load(Ordering::Relaxed)) {
                    Ok(p) => {
                        *flowed_slot.lock().expect("lock poisoned") = p.flowed.clone();
                        active = Some(p);
                    }
                    Err(e) => {
                        let _ = tx.send(Event::Error(format!("rebuild with new frame rate failed: {e}")));
                    }
                }
            }
            // Root-Cause-Fund Bugliste 2026-09-25 #3 (gleiches Muster wie
            // `omp-viewer::pipeline::run`): eine Quelle kann bereits
            // entdeckt/registriert sein, BEVOR ihr MXL-Flow tatsächlich
            // existiert (Player erzeugt, noch nichts geladen/abgespielt) —
            // `build()` schlägt dann für die GESAMTE Kachel-Pipeline fehl.
            // Bisher blieb `active` dauerhaft `None`, weil `inputs_changed`
            // beim NÄCHSTEN identischen `SetInputs` (Discovery meldet
            // unverändert alle 2s erneut) `false` liefert — ein Retry kam
            // so NIE zustande, auch nachdem die Quelle später zu schreiben
            // begann. Deshalb hier zusätzlich bei jedem 500ms-Tick erneut
            // versuchen, solange keine aktive Pipeline steht.
            Err(std::sync::mpsc::RecvTimeoutError::Timeout) => {
                let appeared = active.as_ref().is_some_and(|a| a.built.elapsed() >= RETRY_MISSING && a.missing.iter().any(|f| flow_exists(&config.domain, f)));
                let stalled = active.is_some() && watch.stalled(&broadcaster, STALL_LIMIT);
                if stalled {
                    eprintln!("omp-multiviewer: seit {} s kein neues Bild, Pipeline wird neu aufgebaut", STALL_LIMIT.as_secs());
                }
                if appeared || stalled {
                    active = None;
                }
                if active.is_none()
                    && let Ok(p) = build(&context, &broadcaster, &current_inputs, fps.load(Ordering::Relaxed))
                {
                    *flowed_slot.lock().expect("lock poisoned") = p.flowed.clone();
                    active = Some(p);
                }
            }
            Err(std::sync::mpsc::RecvTimeoutError::Disconnected) => break,
        }
    }

    drop(active);
}
