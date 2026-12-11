//! GStreamer-Pipeline von `omp-multiviewer-custom` (Nutzerauftrag
//! 2026-08-20: "neues microservice multiviewer erstellen: layout editor,
//! selektierbare quellen, dynamische anzahl an pip's. tally und umd pro
//! pip") — Geschwister von `omp-multiviewer` (jetzt "Automatic
//! Multiviewer", gleicher Kommentar dort zur Umbenennung), aber MANUELL
//! konfiguriert statt automatischer Alle-Quellen-Discovery: ein
//! `compositor` mit einer frei positionierbaren/skalierbaren Kachel je
//! konfiguriertem `ResolvedPip` (`xpos`/`ypos`/`width`/`height`, gleiches
//! Muster wie `omp-video-mixer-me`s DVE-Box) statt eines automatischen
//! Quadrat-Rasters.
//!
//! **Tally per Property-Set, kein Rebuild.** Jede Kachel bekommt einen
//! zweiten Compositor-Sink-Pad darunter (`zorder` eins niedriger): einen
//! `videotestsrc pattern=solid-color`, etwas größer als die eigentliche
//! Kachel, sodass er als farbiger Rahmen sichtbar bleibt. Dessen
//! `foreground-color`-Property ist ein einfacher `guint` (kein GEnum,
//! anders als z. B. `valignment`, s. Kommentar unten) — `set_tally()`
//! ändert nur diese eine Property zur Laufzeit, exakt dieselbe
//! Effizienz-Überlegung wie `omp-video-mixer-me::apply_dve_box` (reine
//! Property-Sets statt eines teuren Pipeline-Neuaufbaus für einen
//! häufigen, zeitkritischen Zustandswechsel).
//!
//! Jede STRUKTURELLE Änderung (Kachel hinzugefügt/entfernt, Quelle/
//! Position/Größe/UMD-Text geändert) baut dagegen wie beim automatischen
//! Multiviewer/`omp-switcher` die GESAMTE Pipeline neu auf (kein
//! dynamisches Pad-Relinking, Projekt-Konvention) — `layout_changed()`
//! vergleicht dafür den kompletten Zustand, damit ein unveränderter
//! erneuter `set_layout()`-Aufruf (z. B. vom periodischen
//! Quellen-Re-Resolve in `main.rs`) nicht sichtbar flackert.

use std::collections::HashMap;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::mpsc::{Receiver, Sender};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use gst::prelude::*;
use gstreamer as gst;
use omp_mediaio::Output;
use omp_mediaio::mxl::{MxlContext, MxlVideoInput, MxlVideoOutput};
use omp_mediaio::preview::{self, Broadcaster};
use tokio::sync::mpsc::UnboundedSender;
use tokio::sync::oneshot;

use crate::layout::{Orientation, Rect};
use crate::meters;

const PREVIEW_FPS: i32 = 5;
const PREVIEW_JPEG_QUALITY: i32 = 70;
pub const DEFAULT_CANVAS_WIDTH: u32 = 1280;
pub const DEFAULT_CANVAS_HEIGHT: u32 = 720;
/// Framerate des optionalen PGM-MXL-Ausgangs (s. `Config::pgm_flow_id`-
/// Doku) — bewusst fest, nicht an die MJPEG-Vorschau-Rate (`PREVIEW_FPS`,
/// absichtlich gedrosselt fürs Browser-Bandbreitenbudget) gekoppelt: ein
/// echtes Sendesignal für einen physischen Monitor braucht eine reguläre
/// Broadcast-Framerate. 25fps passt zum sonstigen Projekt-Default (s.
/// `omp-video-mixer-me::pipeline::FRAMERATE_NUMERATOR`).
const PGM_FRAMERATE_NUMERATOR: i32 = 25;
const PGM_FRAMERATE_DENOMINATOR: i32 = 1;
/// Kleinste erlaubte Kachel-Kantenlänge (`main.rs`s `/state`-Validierung) —
/// darunter hat weder der Tally-Rahmen noch der UMD-Text sinnvoll Platz.
pub const MIN_PIP_SIZE: u32 = 32;
const TALLY_BORDER_PX: i32 = 6;
/// Neutrales Dunkelgrau — Kachel-Rahmen ohne Tally (`foreground-color` ist
/// ein `0xAARRGGBB`-`guint`, kein GEnum, direkt per `.property()` setzbar).
const TALLY_COLOR_OFF: u32 = 0xFF3A3A3A;
/// Broadcast-übliches Tally-Rot.
const TALLY_COLOR_ON: u32 = 0xFFE53935;
/// Alarm-Rahmenfarben (Vorrang vor Tally): Ampel Grün/Gelb/Rot.
const ALARM_COLOR_OK: u32 = 0xFF2E9E5B;
const ALARM_COLOR_WARN: u32 = 0xFFE0A100;
const ALARM_COLOR_BAD: u32 = 0xFFD7263D;

/// Nach einem Neuaufbau: gespeicherte Alarmfarben auf die neuen Rahmen setzen.
fn reapply_alarms(alarms: &Arc<Mutex<HashMap<String, u32>>>, borders: &Arc<Mutex<HashMap<String, gst::Element>>>) {
    let a = alarms.lock().expect("lock poisoned");
    let b = borders.lock().expect("lock poisoned");
    for (id, c) in a.iter() {
        if let Some(el) = b.get(id) {
            el.set_property("foreground-color", *c);
        }
    }
}

/// Rahmenfarbe zu einer Alarmstufe ("ok" | "warn" | "bad"); `None` bei unbekannter oder leerer Stufe.
pub fn alarm_color(level: &str) -> Option<u32> {
    match level {
        "ok" => Some(ALARM_COLOR_OK),
        "warn" => Some(ALARM_COLOR_WARN),
        "bad" => Some(ALARM_COLOR_BAD),
        _ => None,
    }
}
const PLACEHOLDER_COLOR: u32 = 0xFF1A1A1A;
/// CPU-Optimierung 2026-10-09: Live-Kacheln werden nur mit dieser Rate aus
/// MXL gelesen (`MxlVideoInput::max_fps`, Grains werden vor der Kopie
/// verworfen); der Compositor wiederholt das letzte Bild bis zum nächsten.
const TILE_MAX_FPS: i32 = 12;
/// Jede Compositor-Ebene läuft mit voller Bildrate: eine live laufende Ebene mit niedriger Rate hält den Ausgang um bis
/// zu eine Periode zurück (gemessen 2026-12-11: ~1 s durch 1-fps-Labels). Statische Ebenen (Label, Platzhalter) werden
/// nur EINMAL erzeugt und per `imagefreeze` ohne Neuberechnung wiederholt (`freeze`). `repeat-after-eos` am
/// Compositor-Pad wäre der naheliegende Weg, kostet aber rund 0,7 CPU-Kerne.
const TALLY_LAYER_FPS: i32 = 25;
const METER_FPS: i32 = 25;
/// Low-Latency-Modus: Vorschau mit voller Bildrate, Kacheln ungedrosselt und ohne Haltepuffer.
const LOW_LATENCY_FPS: i32 = 25;

pub struct Config {
    pub domain: String,
    /// Nutzerauftrag 2026-08-20: "der multiviewer braucht optional ...
    /// einen output um das signal auch zb auf ein gateway routen zu
    /// können" — zusätzlich zur MJPEG-Vorschau (Browser-Monitoring)
    /// registriert der Node einen zweiten, echten MXL-Video-Sender für
    /// dieselbe komponierte Leinwand, den z. B. ein `omp-capture-card` in
    /// Ausgabe-Richtung oder `omp-2110-gateway` unverändert abgreifen
    /// kann (physischer Monitor statt Browser-Tab). "Optional" heißt
    /// hier: der Sender existiert immer in der NMOS-Registry (wie jeder
    /// andere Sender-Node), MUSS aber von niemandem verbunden werden —
    /// unbenutzte Sender sind der NMOS-Normalfall, kein Sonderzustand.
    /// Stabile Flow-ID über die gesamte Prozesslaufzeit (von `main.rs`
    /// einmalig erzeugt, gleiches Muster wie `omp-capture-card`s
    /// `flow_id`) — Breite/Höhe des Flows folgen dagegen bei jedem
    /// strukturellen Rebuild der jeweils AKTUELLEN Leinwandgröße
    /// (`Layout::canvas_width/-height`, per Editor änderbar); ein bereits
    /// verbundener Empfänger sieht die neue Auflösung dann wie bei jeder
    /// anderen Auflösungsänderung im Graph (kein Sonderfall dieses Nodes).
    pub pgm_flow_id: String,
    pub label: String,
}

/// Eine vollständig aufgelöste Kachel, wie `pipeline::run` sie braucht —
/// `main.rs` löst `sender_id`→`flow_id`/`node_id` VOR dem Aufruf auf
/// (Registry-Zugriff bleibt komplett in `main.rs`, gleiche Trennung wie
/// beim automatischen Multiviewer). `flow_id: None` bedeutet entweder
/// "keine Quelle zugewiesen" oder "zugewiesene Quelle gerade nicht
/// auflösbar" — beide zeigen dieselbe Platzhalter-Kachel (kein
/// Unterschied für die Pipeline, `main.rs` loggt den Unterschied bereits).
#[derive(Debug, Clone, PartialEq)]
pub struct ResolvedPip {
    pub id: String,
    pub flow_id: Option<String>,
    /// IS-04-Sender-Label der zugewiesenen Quelle (NICHT die Sender-UID
    /// — Nutzerfund 2026-08-20: "source label (nicht die source uid)
    /// anzeigen") — `None` ohne zugewiesene/auflösbare Quelle, zeigt dann
    /// denselben "kein Signal"-Text wie zuvor der leere `umd`-Fallback.
    pub source_label: Option<String>,
    /// Freier, vom Bediener editierbarer UMD-Text (Nutzeranforderung
    /// "umd pro pip") — UNABHÄNGIG von `source_label`, beide werden
    /// gleichzeitig angezeigt (Nutzerfund 2026-08-20: "zusätzlich zum
    /// umd (freitext) auch die source label anzeigen" — vorher überschrieb
    /// ein leerer UMD-Text den Quellen-Namen ersatzlos, s. `build_tile`).
    pub umd: String,
    pub x: i32,
    pub y: i32,
    pub width: u32,
    pub height: u32,
    /// Bildfläche innerhalb der Kachel (kleiner als die Kachel, wenn ein Pegel an sie gekoppelt ist).
    pub video: Rect,
}

/// Ein Pegel mit fertiger Geometrie (`layout::arrange_meters` bzw. `layout::pip_meter`).
#[derive(Debug, Clone, PartialEq)]
pub struct ResolvedMeter {
    pub flow_id: Option<String>,
    pub label: String,
    pub rect: Rect,
    pub orientation: Orientation,
    pub channels: meters::Channels,
}

#[derive(Debug, Clone, PartialEq)]
pub struct Layout {
    pub canvas_width: u32,
    pub canvas_height: u32,
    pub pips: Vec<ResolvedPip>,
    pub meters: Vec<ResolvedMeter>,
    pub low_latency: bool,
}

impl Layout {
    fn empty() -> Self {
        Layout { canvas_width: DEFAULT_CANVAS_WIDTH, canvas_height: DEFAULT_CANVAS_HEIGHT, pips: Vec::new(), meters: Vec::new(), low_latency: false }
    }
}

pub enum Event {
    Error(String),
}

enum Command {
    /// Untertitel ins PGM-Bild einbrennen an/aus (Neuaufbau der Pipeline, damit bei „aus“ nichts mitläuft).
    SetBurn(bool),
    SetLayout(Layout),
}

#[derive(Clone)]
pub struct PipelineHandle {
    commands: Sender<Command>,
    /// "media-ready"-Flags nur der Kacheln MIT zugewiesener Quelle (s.
    /// `PipelineHandle::media_ready`-Doku).
    flowed: Arc<Mutex<Vec<Arc<AtomicBool>>>>,
    /// Kachel-ID → Tally-Rahmen-Element, für `set_tally()`s reinen
    /// Property-Set-Pfad (s. Moduldoku) — bei jedem strukturellen Rebuild
    /// neu befüllt.
    tally_borders: Arc<Mutex<HashMap<String, gst::Element>>>,
    /// Kachel-ID → Alarmstufe; hat Vorrang vor Tally und überlebt einen Neuaufbau (`reapply_alarms`).
    alarms: Arc<Mutex<HashMap<String, u32>>>,
}

impl PipelineHandle {
    /// Setzt die Alarmstufe einer Kachel (`None` = kein Alarm, Tally gilt wieder). Reines Property-Set, kein Neuaufbau.
    pub fn set_alarm(&self, pip_id: &str, level: Option<&str>) {
        let color = level.and_then(alarm_color);
        {
            let mut a = self.alarms.lock().expect("lock poisoned");
            match color {
                Some(c) => {
                    a.insert(pip_id.to_string(), c);
                }
                None => {
                    a.remove(pip_id);
                }
            }
        }
        if let Some(c) = color
            && let Some(el) = self.tally_borders.lock().expect("lock poisoned").get(pip_id)
        {
            el.set_property("foreground-color", c);
        }
    }

    /// Schaltet das Einbrennen des Untertitels in den PGM-Ausgang (nicht in die Browser-Vorschau).
    pub fn set_burn(&self, on: bool) {
        let _ = self.commands.send(Command::SetBurn(on));
    }

    pub fn set_layout(&self, layout: Layout) {
        let _ = self.commands.send(Command::SetLayout(layout));
    }

    /// Färbt den Tally-Rahmen einer Kachel um — No-op, wenn `pip_id`
    /// gerade nicht existiert (z. B. ein spätes Tally-Event für eine seit
    /// dem letzten Rebuild entfernte Kachel).
    pub fn set_tally(&self, pip_id: &str, on: bool) {
        if self.alarms.lock().expect("lock poisoned").contains_key(pip_id) {
            return; // Alarmfarbe hat Vorrang vor Tally
        }
        let borders = self.tally_borders.lock().expect("lock poisoned");
        if let Some(el) = borders.get(pip_id) {
            el.set_property("foreground-color", if on { TALLY_COLOR_ON } else { TALLY_COLOR_OFF });
        }
    }

    /// "media-ready" (ARCHITECTURE.md §5 Punkt 6): keine Kachel MIT
    /// zugewiesener Quelle konfiguriert (leeres Layout ODER jede Kachel
    /// ohne Quelle) hat nichts abzuwarten (vakuos "bereit", gleiche
    /// Begründung wie `omp-multiviewer::PipelineHandle::media_ready`);
    /// sind Quellen zugewiesen, genügt mindestens eine tatsächlich
    /// fließende Kachel.
    pub fn media_ready(&self) -> bool {
        let flowed = self.flowed.lock().expect("lock poisoned");
        flowed.is_empty() || flowed.iter().any(|f| f.load(Ordering::Relaxed))
    }
}

struct ActivePipeline {
    pipeline: gst::Pipeline,
    /// Flows mit Platzhalter statt Bild; sobald einer auftaucht, wird neu aufgebaut.
    missing: Vec<String>,
    built: std::time::Instant,
    _inputs: Vec<MxlVideoInput>,
    flowed: Vec<Arc<AtomicBool>>,
    tally_borders: HashMap<String, gst::Element>,
    // Optionaler PGM-MXL-Ausgang (s. Config::pgm_flow_id-Doku) — nur
    // gehalten, damit sein Schreib-Thread über die Lebensdauer dieser
    // ActivePipeline läuft (kein weiterer Zugriff nötig, „_"-Präfix wie
    // bei `_inputs`).
    _pgm_output: MxlVideoOutput,
    /// Nachführung des eingebrannten Untertitels (nur wenn eingeschaltet).
    _burn: Option<BurnPoller>,
    /// Pegel: Zeichen-Thread und Audio-Lesezweige.
    _painter: Option<meters::Painter>,
    _audio: Vec<omp_mediaio::mxl::MxlAudioInput>,
}

/// Ein Puffer tiefe, verwerfende Queue: entkoppelt (eigener Thread je Zweig) ohne Rückstau.
fn leaky_queue() -> Result<gst::Element, String> {
    let q = gst::ElementFactory::make("queue")
        .property("max-size-buffers", 1u32)
        .property("max-size-bytes", 0u32)
        .property("max-size-time", 0u64)
        .build()
        .map_err(|e| format!("queue (low latency): {e}"))?;
    q.set_property_from_str("leaky", "downstream");
    Ok(q)
}

/// Hält `text` eines `textoverlay` auf dem aktuellen Untertitel (10 Hz, nur bei Änderung) — reiner Property-Set, kein Neuaufbau.
struct BurnPoller {
    stop: Arc<AtomicBool>,
}

impl BurnPoller {
    fn spawn(input: Arc<omp_mediaio::mxl::SubtitleInput>, overlay: gst::Element) -> Self {
        let stop = Arc::new(AtomicBool::new(false));
        let stop_t = stop.clone();
        std::thread::spawn(move || {
            let mut last = String::new();
            while !stop_t.load(Ordering::Relaxed) {
                let t = input.text();
                if t != last {
                    overlay.set_property("text", t.as_str());
                    last = t;
                }
                std::thread::sleep(Duration::from_millis(100));
            }
        });
        BurnPoller { stop }
    }
}

impl Drop for BurnPoller {
    fn drop(&mut self) {
        self.stop.store(true, Ordering::Relaxed);
    }
}

impl Drop for ActivePipeline {
    fn drop(&mut self) {
        // Dieselbe gstreamer-rs-Falle wie omp-capture-card/omp-multiviewer —
        // Pipeline::Drop räumt NICHT automatisch über NULL ab.
        let _ = self.pipeline.set_state(gst::State::Null);
    }
}

const PADS_PER_PIP: usize = 4;

/// Caps der selbst erzeugten Ebenen: fest I420 wie die Leinwand. Ohne Angabe handeln `videotestsrc` und Compositor
/// `Y412_LE` aus, das bei jedem Ausgabebild gewandelt wird (gemessen 2026-12-11: rund 0,8 Kerne bei einer Kachel).
fn layer_caps() -> gst::caps::Builder<gst::caps::NoFeature> {
    gst::Caps::builder("video/x-raw").field("format", "I420").field("chroma-site", "mpeg2").field("colorimetry", "bt709")
}

/// Stehender schwarzer Grund innerhalb des Tally-Rahmens.
fn build_backing(pipeline: &gst::Pipeline, comp: &gst::Element, tile: Rect, sink_index: usize) -> Result<(), String> {
    let inset = TALLY_BORDER_PX;
    let (width, height) = (tile.width.saturating_sub(2 * inset as u32).max(2), tile.height.saturating_sub(2 * inset as u32).max(2));
    let src = gst::ElementFactory::make("videotestsrc").property("num-buffers", 1i32).build().map_err(|e| format!("videotestsrc (backing): {e}"))?;
    src.set_property_from_str("pattern", "black");
    let caps = gst::ElementFactory::make("capsfilter")
        .property("caps", layer_caps().field("width", width as i32).field("height", height as i32).build())
        .build()
        .map_err(|e| format!("capsfilter (backing): {e}"))?;
    pipeline.add(&src).and_then(|()| pipeline.add(&caps)).map_err(|e| format!("add backing elements: {e}"))?;
    src.link(&caps).map_err(|e| format!("link backing: {e}"))?;
    let still = freeze(pipeline, &caps)?;
    let pad = comp.request_pad_simple(&format!("sink_{sink_index}")).ok_or_else(|| format!("compositor: request sink_{sink_index} (backing) failed"))?;
    still.static_pad("src").ok_or("backing: no src pad")?.link(&pad).map_err(|e| format!("link backing to compositor: {e}"))?;
    pad.set_property("xpos", tile.x + inset);
    pad.set_property("ypos", tile.y + inset);
    pad.set_property("width", width as i32);
    pad.set_property("height", height as i32);
    pad.set_property("zorder", sink_index as u32);
    Ok(())
}

/// Baut den Tally-Rahmen einer Kachel (`videotestsrc pattern=solid-color`,
/// exakt kachelgroß, `zorder` eins UNTER der eigentlichen Kachel — der
/// `TALLY_BORDER_PX`-Einzug der Kachel selbst lässt ihn ringsum sichtbar
/// hervorschauen, s. Moduldoku) und verlinkt ihn an einen neuen
/// Compositor-Sink-Pad.
fn build_tally_border(pipeline: &gst::Pipeline, comp: &gst::Element, pip: &ResolvedPip, sink_index: usize) -> Result<gst::Element, String> {
    let src = gst::ElementFactory::make("videotestsrc")
        .property("is-live", true)
        .build()
        .map_err(|e| format!("videotestsrc (tally border): {e}"))?;
    src.set_property_from_str("pattern", "solid-color");
    src.set_property("foreground-color", TALLY_COLOR_OFF);
    let caps = gst::ElementFactory::make("capsfilter")
        .property(
            "caps",
            layer_caps()
                .field("width", pip.width as i32)
                .field("height", pip.height as i32)
                .field("framerate", gst::Fraction::new(TALLY_LAYER_FPS, 1))
                .build(),
        )
        .build()
        .map_err(|e| format!("capsfilter (tally border): {e}"))?;
    pipeline
        .add(&src)
        .and_then(|()| pipeline.add(&caps))
        .map_err(|e| format!("add tally border elements: {e}"))?;
    gst::Element::link_many([&src, &caps]).map_err(|e| format!("link tally border chain: {e}"))?;

    let pad = comp
        .request_pad_simple(&format!("sink_{sink_index}"))
        .ok_or_else(|| format!("compositor: request sink_{sink_index} (tally border) failed"))?;
    caps.static_pad("src")
        .ok_or("tally border capsfilter: no src pad")?
        .link(&pad)
        .map_err(|e| format!("link tally border to compositor: {e}"))?;
    pad.set_property("xpos", pip.x);
    pad.set_property("ypos", pip.y);
    pad.set_property("width", pip.width as i32);
    pad.set_property("height", pip.height as i32);
    pad.set_property("zorder", sink_index as u32);

    Ok(src)
}

/// Höhe der Label-Leiste UNTERHALB des Videos (Nutzerfund 2026-08-20:
/// "umd/source name muss unterhalb des videos, zentriert gerendert
/// werden" — vorher lagen beide Texte als transparentes Overlay AUF dem
/// Bild, jetzt bekommen sie einen eigenen, vom Video getrennten
/// Compositor-Sink-Pad darunter). Nimmt höchstens ein Drittel der
/// Kachelhöhe ein (`build_tile`), damit auch sehr kleine Kacheln noch
/// überwiegend Bild statt Label zeigen.
const LABEL_STRIP_PX: u32 = 44;
/// Hintergrund der Label-Leiste — dunkles, fast schwarzes Grau (kein
/// reines Schwarz, damit die Leiste sich sichtbar vom `compositor`s
/// eigenem Schwarz-Hintergrund zwischen Kacheln abhebt).
const LABEL_BG_COLOR: u32 = 0xFF16181B;

/// Schrift der Label-Leiste in Pixeln: so groß, dass alle Zeilen in die Höhe und die längste Zeile in die Breite passt.
fn label_font(text: &str, width: u32, height: u32) -> String {
    let lines = text.lines().count().max(1) as u32;
    let chars = text.lines().map(|l| l.chars().count()).max().unwrap_or(1).max(1) as u32;
    // Zeilenhöhe inkl. Umriss/Schatten ≈ 1,6 × Schriftgröße (am gerenderten Bild gemessen: 13 px passt zweizeilig in 44 px)
    let by_height = height * 10 / (lines * 16);
    // fette Sans: mittlere Zeichenbreite ≈ 0,62 × Schriftgröße
    let by_width = width.saturating_sub(8) * 100 / (chars * 62);
    format!("Sans Bold {}px", by_height.min(by_width).clamp(7, 24))
}

/// Baut die eigentliche Kachel: bei zugewiesener Quelle den echten
/// MXL-Videopfad, sonst eine Platzhalter-Kachel — in beiden Fällen mit
/// einer eigenen Label-Leiste UNTERHALB des Bildes (Quellen-Label immer,
/// UMD-Freitext optional als zweite Zeile, beide horizontal zentriert,
/// s. `ResolvedPip`-Doku), zeigt den konfigurierten UMD-Text also schon
/// VOR einer Quellzuweisung (nützlich beim Einrichten, s. Moduldoku
/// "flow_id: None"). Um `TALLY_BORDER_PX` eingezogen, damit der
/// Tally-Rahmen darunter ringsum sichtbar bleibt.
fn build_tile(
    pipeline: &gst::Pipeline,
    context: &Arc<MxlContext>,
    comp: &gst::Element,
    pip: &ResolvedPip,
    video_sink_index: usize,
    label_sink_index: usize,
    low_latency: bool,
) -> Result<(Option<MxlVideoInput>, Option<Arc<AtomicBool>>), String> {
    let v = pip.video;
    let inner_width = v.width.saturating_sub(2 * TALLY_BORDER_PX as u32).max(1);
    let inner_height = v.height.saturating_sub(2 * TALLY_BORDER_PX as u32).max(1);
    let inner_x = v.x + TALLY_BORDER_PX;
    let inner_y = v.y + TALLY_BORDER_PX;
    // Höchstens ein Drittel der Kachel für die Label-Leiste (s.
    // LABEL_STRIP_PX-Doku) — der Rest bleibt IMMER Video, auch bei sehr
    // niedrigen Kacheln.
    let label_height = LABEL_STRIP_PX.min(inner_height / 3).max(1);
    let video_height = inner_height.saturating_sub(label_height).max(1);

    let tail: gst::Element;
    let mut mxl_input = None;
    let mut flowed_handle = None;

    // Eine nicht lesbare Quelle (Flow noch nicht da, Sender offline) darf nur ihre eigene Kachel kosten: sie bekommt den
    // Platzhalter, die übrigen laufen. `new` scheitert vor dem ersten `pipeline.add`, es bleiben keine Reste zurück.
    let opened = pip.flow_id.as_ref().and_then(|flow_id| {
        MxlVideoInput::new(pipeline, context.clone(), flow_id)
            .inspect_err(|e| eprintln!("omp-multiviewer-custom: pip {}: Quelle {flow_id} nicht lesbar: {e}", pip.id))
            .ok()
    });

    if let Some(input) = opened {
        if low_latency {
            input.emit_immediately();
        } else {
            input.max_fps.store(TILE_MAX_FPS, std::sync::atomic::Ordering::Relaxed);
        }
        let videoconvert = gst::ElementFactory::make("videoconvert")
            .build()
            .map_err(|e| format!("videoconvert (pip {}): {e}", pip.id))?;
        let videoscale = gst::ElementFactory::make("videoscale")
            .build()
            .map_err(|e| format!("videoscale (pip {}): {e}", pip.id))?;
        let caps = gst::ElementFactory::make("capsfilter")
            .property(
                "caps",
                gst::Caps::builder("video/x-raw")
                    .field("width", inner_width as i32)
                    .field("height", video_height as i32)
                    // Quadratische Pixel: sonst passt `videoscale` das Pixelseitenverhältnis an, der Compositor zieht die
                    // Kachel dann nicht auf volle Breite (Bild linksbündig, rechts ein Streifen Tally-Rahmen).
                    .field("pixel-aspect-ratio", gst::Fraction::new(1, 1))
                    .build(),
            )
            .build()
            .map_err(|e| format!("capsfilter (pip {}): {e}", pip.id))?;
        pipeline
            .add(&videoconvert)
            .and_then(|()| pipeline.add(&videoscale))
            .and_then(|()| pipeline.add(&caps))
            .map_err(|e| format!("add pip {} elements: {e}", pip.id))?;
        let head = if low_latency {
            let q = leaky_queue()?;
            pipeline.add(&q).map_err(|e| format!("add pip {} queue: {e}", pip.id))?;
            input.tail.link(&q).map_err(|e| format!("link pip {} queue: {e}", pip.id))?;
            q
        } else {
            input.tail.clone()
        };
        gst::Element::link_many([&head, &videoconvert, &videoscale, &caps])
            .map_err(|e| format!("link pip {} chain: {e}", pip.id))?;
        tail = caps;
        flowed_handle = Some(input.flowed_handle());
        mxl_input = Some(input);
    } else {
        let placeholder = gst::ElementFactory::make("videotestsrc")
            .property("num-buffers", 1i32)
            .build()
            .map_err(|e| format!("videotestsrc (placeholder, pip {}): {e}", pip.id))?;
        placeholder.set_property_from_str("pattern", "solid-color");
        placeholder.set_property("foreground-color", PLACEHOLDER_COLOR);
        let caps = gst::ElementFactory::make("capsfilter")
            .property(
                "caps",
                layer_caps()
                    .field("width", inner_width as i32)
                    .field("height", video_height as i32)
                    .build(),
            )
            .build()
            .map_err(|e| format!("capsfilter (placeholder, pip {}): {e}", pip.id))?;
        pipeline
            .add(&placeholder)
            .and_then(|()| pipeline.add(&caps))
            .map_err(|e| format!("add placeholder pip {} elements: {e}", pip.id))?;
        gst::Element::link_many([&placeholder, &caps])
            .map_err(|e| format!("link placeholder pip {} chain: {e}", pip.id))?;
        tail = freeze(pipeline, &caps)?;
    }

    let video_pad = comp
        .request_pad_simple(&format!("sink_{video_sink_index}"))
        .ok_or_else(|| format!("compositor: request sink_{video_sink_index} (pip {}) failed", pip.id))?;
    tail.static_pad("src")
        .ok_or("pip video chain: no src pad")?
        .link(&video_pad)
        .map_err(|e| format!("link pip {} video to compositor: {e}", pip.id))?;
    video_pad.set_property("xpos", inner_x);
    video_pad.set_property("ypos", inner_y);
    video_pad.set_property("width", inner_width as i32);
    video_pad.set_property("height", video_height as i32);
    video_pad.set_property("zorder", video_sink_index as u32);

    // Eigene Label-Leiste UNTERHALB des Videos (Nutzerfund 2026-08-20) —
    // ein eigener Compositor-Sink-Pad statt eines Overlays AUF dem Bild:
    // Quellen-Label (NIE die UID, s. `ResolvedPip::source_label`-Doku)
    // immer als erste Zeile, UMD-Freitext optional als zweite — beide in
    // EINEM `textoverlay` (Mehrzeilentext per `\n`), horizontal UND
    // vertikal innerhalb der Leiste zentriert.
    let source_label_text = pip.source_label.as_deref().unwrap_or("— kein Signal / no signal —");
    let label_text = if pip.umd.trim().is_empty() {
        source_label_text.to_string()
    } else {
        format!("{source_label_text}\n{}", pip.umd)
    };
    let label_rect = Rect { x: inner_x, y: inner_y + video_height as i32, width: inner_width, height: label_height };
    build_label(pipeline, comp, &label_text, label_rect, label_sink_index)?;

    Ok((mxl_input, flowed_handle))
}

/// Wiederholt das eine Bild einer statischen Ebene als Live-Strom (ohne Kopie und ohne neu zu zeichnen).
fn freeze(pipeline: &gst::Pipeline, upstream: &gst::Element) -> Result<gst::Element, String> {
    let still = gst::ElementFactory::make("imagefreeze").property("is-live", true).build().map_err(|e| format!("imagefreeze: {e}"))?;
    let rate = gst::ElementFactory::make("capsfilter")
        .property("caps", gst::Caps::builder("video/x-raw").field("framerate", gst::Fraction::new(PGM_FRAMERATE_NUMERATOR, PGM_FRAMERATE_DENOMINATOR)).build())
        .build()
        .map_err(|e| format!("capsfilter (imagefreeze): {e}"))?;
    pipeline.add(&still).and_then(|()| pipeline.add(&rate)).map_err(|e| format!("add imagefreeze: {e}"))?;
    gst::Element::link_many([upstream, &still, &rate]).map_err(|e| format!("link imagefreeze: {e}"))?;
    Ok(rate)
}

/// Beschriftungsfeld (Hintergrund + zentrierter Text) als eigener Compositor-Pad.
fn build_label(pipeline: &gst::Pipeline, comp: &gst::Element, label_text: &str, rect: Rect, sink_index: usize) -> Result<(), String> {
    let font_desc = label_font(label_text, rect.width, rect.height);

    let label_bg = gst::ElementFactory::make("videotestsrc")
        .property("num-buffers", 1i32)
        .build()
        .map_err(|e| format!("videotestsrc (label bg {sink_index}): {e}"))?;
    label_bg.set_property_from_str("pattern", "solid-color");
    label_bg.set_property("foreground-color", LABEL_BG_COLOR);
    let label_caps = gst::ElementFactory::make("capsfilter")
        .property(
            "caps",
            layer_caps()
                .field("width", rect.width as i32)
                .field("height", rect.height as i32)
                .build(),
        )
        .build()
        .map_err(|e| format!("capsfilter (label {sink_index}): {e}"))?;
    let label_overlay = gst::ElementFactory::make("textoverlay")
        .property("text", label_text)
        .property("font-desc", font_desc.as_str())
        // Ohne dies skaliert `textoverlay` die Schrift mit Bildbreite/640 — auf breiten Kacheln lief der Text aus der Leiste.
        .property("auto-resize", false)
        .property("xpad", 4i32)
        .property("ypad", 0i32)
        .build()
        .map_err(|e| format!("textoverlay (label {sink_index}): {e}"))?;
    // GEnums sind nur zur Laufzeit aufgelöst (`gstreamer enum properties
    // are runtime-only`, per Absturz gefunden) — `set_property_from_str`,
    // kein `.property()`.
    label_overlay.set_property_from_str("valignment", "center");
    label_overlay.set_property_from_str("halignment", "center");
    pipeline
        .add(&label_bg)
        .and_then(|()| pipeline.add(&label_caps))
        .and_then(|()| pipeline.add(&label_overlay))
        .map_err(|e| format!("add label {sink_index} elements: {e}"))?;
    gst::Element::link_many([&label_bg, &label_caps, &label_overlay])
        .map_err(|e| format!("link label {sink_index} chain: {e}"))?;

    let label_pad = comp
        .request_pad_simple(&format!("sink_{sink_index}"))
        .ok_or_else(|| format!("compositor: request sink_{sink_index} ) failed"))?;
    freeze(pipeline, &label_overlay)?
        .static_pad("src")
        .ok_or("label overlay: no src pad")?
        .link(&label_pad)
        .map_err(|e| format!("link label {sink_index} to compositor: {e}"))?;
    label_pad.set_property("xpos", rect.x);
    label_pad.set_property("ypos", rect.y);
    label_pad.set_property("width", rect.width as i32);
    label_pad.set_property("height", rect.height as i32);
    label_pad.set_property("zorder", sink_index as u32);

    Ok(())
}

fn build(config: &Config, context: &Arc<MxlContext>, broadcaster: &Arc<Broadcaster>, layout: &Layout, burn: Option<&Arc<omp_mediaio::mxl::SubtitleInput>>) -> Result<ActivePipeline, String> {
    let pipeline = gst::Pipeline::new();
    // Zustand dieser Pipeline für die Node-Diagnose (GET /diag/pipelines, Kap. 72.7)
    {
        let diag_pipeline = pipeline.clone();
        omp_node_sdk::diag::register("main", std::sync::Arc::new(move || omp_mediaio::diag::snapshot(&diag_pipeline)));
    }

    let comp = gst::ElementFactory::make("compositor")
        .name("grid")
        .build()
        .map_err(|e| format!("compositor: {e}"))?;
    pipeline.add(&comp).map_err(|e| format!("add compositor: {e}"))?;
    // Kacheln decken bei einem freien Layout nicht notwendigerweise die
    // gesamte Leinwand ab (anders als `omp-multiviewer`s exaktes
    // Quadrat-Raster) — ohne dies wäre die Lücke standardmäßig ein
    // Schachbrett-Muster statt eines sauberen Schwarzbilds.
    comp.set_property_from_str("background", "black");
    // Normalbetrieb: ein Misch-Thread. Die Automatik (Pool je CPU-Kern) kostet bei neun Kacheln rund 0,6 Kerne mehr
    // und bringt 50 bis 85 ms weniger Latenz — die bekommt nur der Low-Latency-Modus (gemessen 2026-12-11).
    if !layout.low_latency {
        comp.set_property("max-threads", 1u32);
    }
    // Erzwingt die konfigurierte Leinwandgröße unabhängig davon, ob die
    // Kacheln sie tatsächlich lückenlos ausfüllen (`compositor` würde
    // sonst seine Ausgabegröße aus der Vereinigung der Sink-Pad-Boxen
    // ableiten — bei einem freien Layout i. A. NICHT dasselbe wie
    // `layout.canvas_width`/`-height`, was die xpos/ypos-Rechnung der
    // Kacheln sichtbar verzerren würde).
    let canvas_caps = gst::ElementFactory::make("capsfilter")
        .property(
            "caps",
            gst::Caps::builder("video/x-raw")
                .field("width", layout.canvas_width as i32)
                .field("height", layout.canvas_height as i32)
                // Format fest I420 (s. omp-multiviewer, 2026-09-30): der
                // MJPEG-Zweig hat kein `videoconvert`, ein vom compositor
                // gewähltes v210 blockierte ihn still.
                .field("format", "I420")
                // Farbraum wie `layer_caps` (HD): sonst richtet ihn der Compositor nach der ersten Quelle, und jede
                // erzeugte Ebene wird bei jedem Bild umgerechnet.
                .field("chroma-site", "mpeg2")
                .field("colorimetry", "bt709")
                // Ausgaberate fest: seit die Kacheln gedrosselt lesen
                // (`TILE_MAX_FPS`) und statische Ebenen 1 fps liefern,
                // würde der Compositor sonst der schnellsten Ebene folgen.
                .field("framerate", gst::Fraction::new(PGM_FRAMERATE_NUMERATOR, PGM_FRAMERATE_DENOMINATOR))
                .build(),
        )
        .build()
        .map_err(|e| format!("capsfilter (canvas): {e}"))?;
    pipeline.add(&canvas_caps).map_err(|e| format!("add canvas capsfilter: {e}"))?;
    comp.link(&canvas_caps).map_err(|e| format!("link compositor to canvas capsfilter: {e}"))?;

    let mut mxl_inputs = Vec::new();
    let mut flowed = Vec::new();
    let mut tally_borders = HashMap::new();
    let mut missing = Vec::new();

    if layout.pips.is_empty() && layout.meters.is_empty() {
        // Gleiche Begründung wie `omp-multiviewer::build`s
        // `EMPTY_CANVAS_TILES`: ein leeres Layout zeigt ein einzelnes
        // Schwarzbild statt einer leeren/fehlerhaften Kompositions-Kette
        // (ein `compositor` ohne jeden Sink-Pad liefert keine Buffer).
        let black = gst::ElementFactory::make("videotestsrc")
            .property("is-live", true)
            .build()
            .map_err(|e| format!("videotestsrc (black): {e}"))?;
        black.set_property_from_str("pattern", "black");
        pipeline.add(&black).map_err(|e| format!("add black source: {e}"))?;
        let black_caps = gst::ElementFactory::make("capsfilter")
            .property("caps", layer_caps().field("width", layout.canvas_width as i32).field("height", layout.canvas_height as i32).build())
            .build()
            .map_err(|e| format!("capsfilter (black): {e}"))?;
        pipeline.add(&black_caps).map_err(|e| format!("add black capsfilter: {e}"))?;
        black.link(&black_caps).map_err(|e| format!("link black source: {e}"))?;
        let pad = comp.request_pad_simple("sink_0").ok_or("compositor: request sink_0 failed")?;
        black_caps
            .static_pad("src")
            .ok_or("black source: no src pad")?
            .link(&pad)
            .map_err(|e| format!("link black source to compositor: {e}"))?;
    } else {
        for (i, pip) in layout.pips.iter().enumerate() {
            // Vier Compositor-Sink-Pads pro Kachel: Tally-Rahmen, schwarzer Grund (nur mit gekoppeltem Pegel,
            // sonst schiene die Rahmenfarbe neben dem verkleinerten Bild durch), Video, Label.
            let border_index = i * PADS_PER_PIP;
            let video_index = i * PADS_PER_PIP + 2;
            let label_index = i * PADS_PER_PIP + 3;
            let border = build_tally_border(&pipeline, &comp, pip, border_index)?;
            tally_borders.insert(pip.id.clone(), border);
            let tile = Rect { x: pip.x, y: pip.y, width: pip.width, height: pip.height };
            if pip.video != tile {
                build_backing(&pipeline, &comp, tile, border_index + 1)?;
            }
            let (input, flowed_handle) = build_tile(&pipeline, context, &comp, pip, video_index, label_index, layout.low_latency)?;
            match input {
                Some(input) => mxl_inputs.push(input),
                None => missing.extend(pip.flow_id.clone()),
            }
            if let Some(handle) = flowed_handle {
                flowed.push(handle);
            }
        }
    }

    // Pegel: je Anzeige ein Bild-Pad und ein Beschriftungs-Pad, nach den Kacheln nummeriert.
    let meter_fps = METER_FPS;
    let mut sink_index = (layout.pips.len() * PADS_PER_PIP).max(1);
    let mut meter_list = Vec::new();
    let mut audio = Vec::new();
    for meter in &layout.meters {
        let r = meter.rect;
        // An eine Kachel gekoppelte Pegel haben keine eigene Beschriftung (die Kachel trägt sie).
        let label_height = match meter.orientation {
            _ if meter.label.is_empty() => 0,
            Orientation::Vertical => (r.height / 3).min((layout.canvas_height / 40).max(8)),
            Orientation::Horizontal => (r.height * 2 / 5).min((layout.canvas_height / 45).max(8)),
        } & !1;
        let (bar, label) = match meter.orientation {
            _ if label_height == 0 => (r, r),
            // Senkrechter Balken: Beschriftung darunter; waagrechter: darüber.
            Orientation::Vertical => (
                Rect { x: r.x + 2, y: r.y + 2, width: r.width.saturating_sub(4).max(2), height: r.height.saturating_sub(label_height + 4).max(2) },
                Rect { x: r.x, y: r.y + r.height as i32 - label_height as i32, width: r.width, height: label_height.max(2) },
            ),
            Orientation::Horizontal => (
                Rect { x: r.x + 4, y: r.y + label_height as i32, width: r.width.saturating_sub(8).max(2), height: r.height.saturating_sub(label_height + 2).max(2) },
                Rect { x: r.x, y: r.y, width: r.width, height: label_height.max(2) },
            ),
        };
        let pad = comp
            .request_pad_simple(&format!("sink_{sink_index}"))
            .ok_or_else(|| format!("compositor: request sink_{sink_index} (meter) failed"))?;
        pad.set_property("xpos", bar.x);
        pad.set_property("ypos", bar.y);
        pad.set_property("width", bar.width as i32);
        pad.set_property("height", bar.height as i32);
        pad.set_property("zorder", sink_index as u32);
        let (m, input) = meters::build(&pipeline, context, &pad, meter.flow_id.as_deref(), bar.width, bar.height, meter.orientation, meter_fps, meter.channels)?;
        meter_list.push(m);
        match input {
            Some(input) => audio.push(input),
            None => missing.extend(meter.flow_id.clone()),
        }
        if label_height > 0 {
            // Schmale Felder: Text kürzen statt über den Rand laufen lassen.
            let max_chars = (label.width / (label.height * 2 / 5).max(1)).max(3) as usize;
            let text: String = meter.label.chars().take(max_chars).collect();
            build_label(&pipeline, &comp, &text, label, sink_index + 1)?;
        }
        sink_index += 2;
    }
    let painter = (!meter_list.is_empty()).then(|| meters::Painter::spawn(meter_list, meter_fps));

    // Fan-out der komponierten Leinwand auf ZWEI unabhängige Abnehmer
    // (Nutzerauftrag 2026-08-20, s. Config::pgm_flow_id-Doku): die
    // bestehende MJPEG-Vorschau (Browser-Monitoring) UND ein echter
    // PGM-MXL-Sender (physischer Monitor/Gateway-Routing). `compositor`s
    // einzelner Src-Pad kann nicht zweimal direkt verlinkt werden — `tee`
    // ist das Standard-GStreamer-Muster dafür (gleiche Idee wie
    // `omp-source`s/`omp-ograf`s Lowres-/Fill-Tee-Zweige), je ein eigener
    // `queue` pro Zweig entkoppelt sie (ein langsamer Abnehmer blockiert
    // sonst über den gemeinsamen `tee` auch den anderen).
    let tee = gst::ElementFactory::make("tee").build().map_err(|e| format!("tee (canvas fan-out): {e}"))?;
    pipeline.add(&tee).map_err(|e| format!("add canvas tee: {e}"))?;
    canvas_caps.link(&tee).map_err(|e| format!("link canvas capsfilter to tee: {e}"))?;

    let branch_queue = |name: &str| -> Result<gst::Element, String> {
        if layout.low_latency {
            leaky_queue()
        } else {
            gst::ElementFactory::make("queue").build().map_err(|e| format!("queue ({name} branch): {e}"))
        }
    };
    let mjpeg_queue = branch_queue("mjpeg")?;
    pipeline.add(&mjpeg_queue).map_err(|e| format!("add mjpeg branch queue: {e}"))?;
    tee.link(&mjpeg_queue).map_err(|e| format!("link tee to mjpeg branch queue: {e}"))?;
    preview::build_mjpeg_branch(
        &pipeline,
        &mjpeg_queue,
        broadcaster,
        layout.canvas_width,
        layout.canvas_height,
        if layout.low_latency { LOW_LATENCY_FPS } else { PREVIEW_FPS },
        PREVIEW_JPEG_QUALITY,
    )?;

    let pgm_queue = branch_queue("pgm")?;
    pipeline.add(&pgm_queue).map_err(|e| format!("add pgm branch queue: {e}"))?;
    tee.link(&pgm_queue).map_err(|e| format!("link tee to pgm branch queue: {e}"))?;
    // Optional: Untertitel ins PGM-Bild brennen (kostet CPU, deshalb nur auf Wunsch). Die Browser-Vorschau bleibt sauber, dort
    // liegt der Untertitel als HTML-Overlay.
    let mut pgm_upstream = pgm_queue.clone();
    let mut burn_poller = None;
    if let Some(input) = burn {
        let overlay = gst::ElementFactory::make("textoverlay")
            .property("text", "")
            .property("font-desc", format!("Sans Bold {}", (layout.canvas_height / 40).max(9)).as_str())
            .property("shaded-background", true)
            .property("ypad", (layout.canvas_height / 14) as i32)
            .build()
            .map_err(|e| format!("textoverlay (subtitle burn): {e}"))?;
        overlay.set_property_from_str("valignment", "bottom");
        overlay.set_property_from_str("halignment", "center");
        overlay.set_property_from_str("line-alignment", "center");
        pipeline.add(&overlay).map_err(|e| format!("add subtitle overlay: {e}"))?;
        pgm_queue.link(&overlay).map_err(|e| format!("link pgm queue to subtitle overlay: {e}"))?;
        burn_poller = Some(BurnPoller::spawn(input.clone(), overlay.clone()));
        pgm_upstream = overlay;
    }
    let pgm_output = MxlVideoOutput::new(
        &pipeline,
        &pgm_upstream,
        context.clone(),
        &config.pgm_flow_id,
        &config.label,
        layout.canvas_width,
        layout.canvas_height,
        PGM_FRAMERATE_NUMERATOR as u32,
        PGM_FRAMERATE_DENOMINATOR as u32,
        // Kein Delay-Bedarf (wie omp-capture-card/-source): dieser Node setzt
        // selbst den Ursprung, keine MXL-Eingangsseite zum Abgleichen.
        Arc::new(AtomicU64::new(0)),
    )
    .map_err(|e| format!("MxlVideoOutput (pgm): {e}"))?;
    if layout.low_latency {
        pgm_output.forward_immediately();
    }
    pgm_output.set_active(true);
    // PGM nur bei Abnehmer (Nutzerauftrag 2026-10-09): ohne Leser Ventil zu.
    pgm_output
        .gate_on_consumers(context.clone(), &config.pgm_flow_id)
        .map_err(|e| format!("gate pgm output: {e}"))?;

    pipeline
        .set_state(gst::State::Playing)
        .map_err(|e| format!("set state playing: {e}"))?;

    Ok(ActivePipeline { pipeline, missing, built: std::time::Instant::now(), _inputs: mxl_inputs, flowed, tally_borders, _pgm_output: pgm_output, _burn: burn_poller, _painter: painter, _audio: audio })
}

const RETRY_MISSING: Duration = Duration::from_secs(5);
const STALL_LIMIT: Duration = Duration::from_secs(15);

fn flow_exists(domain: &str, flow_id: &str) -> bool {
    std::path::Path::new(domain).join(format!("{flow_id}.mxl-flow")).join("flow_def.json").exists()
}

/// Läuft auf einem eigenen Thread (analog `omp-multiviewer::pipeline::run`):
/// baut sofort ein leeres (Schwarzbild-)Layout, wartet danach auf
/// `SetLayout`-Kommandos und baut bei strukturellen Änderungen komplett
/// neu.
pub fn run(
    config: Config,
    broadcaster: Arc<Broadcaster>,
    tx: UnboundedSender<Event>,
    shutdown: Arc<AtomicBool>,
    ready: oneshot::Sender<Result<PipelineHandle, String>>,
    heartbeat: Arc<AtomicU64>,
    subtitle: Arc<omp_mediaio::mxl::SubtitleInput>,
    initial_burn: bool,
) {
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
    let tally_borders_slot: Arc<Mutex<HashMap<String, gst::Element>>> = Arc::new(Mutex::new(HashMap::new()));
    let alarms_slot: Arc<Mutex<HashMap<String, u32>>> = Arc::new(Mutex::new(HashMap::new()));

    let mut current_layout = Layout::empty();
    let mut burn = initial_burn;
    let mut active = match build(&config, &context, &broadcaster, &current_layout, burn.then_some(&subtitle)) {
        Ok(p) => {
            *flowed_slot.lock().expect("lock poisoned") = p.flowed.clone();
            *tally_borders_slot.lock().expect("lock poisoned") = p.tally_borders.clone();
            reapply_alarms(&alarms_slot, &tally_borders_slot);
            Some(p)
        }
        Err(e) => {
            let _ = tx.send(Event::Error(format!("initial build failed: {e}")));
            let _ = ready.send(Err(e));
            return;
        }
    };

    let (commands_tx, commands_rx): (Sender<Command>, Receiver<Command>) = std::sync::mpsc::channel();
    let _ = ready.send(Ok(PipelineHandle {
        commands: commands_tx,
        flowed: flowed_slot.clone(),
        tally_borders: tally_borders_slot.clone(),
        alarms: alarms_slot.clone(),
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
            Ok(Command::SetBurn(on)) => {
                if on != burn {
                    burn = on;
                    active = None;
                    match build(&config, &context, &broadcaster, &current_layout, burn.then_some(&subtitle)) {
                        Ok(p) => {
                            *flowed_slot.lock().expect("lock poisoned") = p.flowed.clone();
                            *tally_borders_slot.lock().expect("lock poisoned") = p.tally_borders.clone();
                            reapply_alarms(&alarms_slot, &tally_borders_slot);
                            active = Some(p);
                        }
                        Err(e) => {
                            let _ = tx.send(Event::Error(format!("rebuild (Untertitel einbrennen {on}) failed: {e}")));
                        }
                    }
                }
            }
            Ok(Command::SetLayout(new_layout)) => {
                if new_layout != current_layout {
                    current_layout = new_layout;
                    watch.restart();
                    active = None; // Reader-Threads/State-Null vor dem Neuaufbau stoppen.
                    match build(&config, &context, &broadcaster, &current_layout, burn.then_some(&subtitle)) {
                        Ok(p) => {
                            *flowed_slot.lock().expect("lock poisoned") = p.flowed.clone();
                            *tally_borders_slot.lock().expect("lock poisoned") = p.tally_borders.clone();
                            reapply_alarms(&alarms_slot, &tally_borders_slot);
                            active = Some(p);
                        }
                        Err(e) => {
                            let _ = tx.send(Event::Error(format!(
                                "rebuild with {} pips failed: {e}",
                                current_layout.pips.len()
                            )));
                            // Tally-Rahmen der gescheiterten Kompositions-
                            // schließen weder alte Property-Handles noch
                            // eine leere Map — set_tally() bleibt bis zum
                            // nächsten erfolgreichen Rebuild ein No-op statt
                            // gegen tote Elemente zu schreiben.
                            *tally_borders_slot.lock().expect("lock poisoned") = HashMap::new();
                        }
                    }
                }
            }
            // Root-Cause-Fund Bugliste 2026-09-25 #3 (gleiches Muster wie
            // `omp-viewer`/`omp-multiviewer::pipeline::run`): eine PIP-
            // Quelle kann bereits im Layout stehen, BEVOR ihr MXL-Flow
            // existiert — `build()` schlägt dann fehl und `active` blieb
            // bisher dauerhaft `None`, weil ein erneutes, IDENTISCHES
            // `SetLayout` (`new_layout == current_layout`) nie einen neuen
            // Versuch auslöst. Deshalb hier zusätzlich bei jedem 500ms-Tick
            // erneut versuchen, solange keine aktive Pipeline steht.
            Err(std::sync::mpsc::RecvTimeoutError::Timeout) => {
                // Ebenso, wenn eine Kachel mit Platzhalter läuft und ihr Flow inzwischen existiert (höchstens alle 5 s,
                // falls er vorhanden, aber nicht lesbar ist).
                let appeared = active.as_ref().is_some_and(|a| a.built.elapsed() >= RETRY_MISSING && a.missing.iter().any(|f| flow_exists(&config.domain, f)));
                let stalled = active.is_some() && watch.stalled(&broadcaster, STALL_LIMIT);
                if stalled {
                    eprintln!("omp-multiviewer-custom: seit {} s kein neues Bild, Pipeline wird neu aufgebaut", STALL_LIMIT.as_secs());
                }
                if appeared || stalled {
                    active = None;
                }
                if active.is_none()
                    && let Ok(p) = build(&config, &context, &broadcaster, &current_layout, burn.then_some(&subtitle))
                {
                    *flowed_slot.lock().expect("lock poisoned") = p.flowed.clone();
                    *tally_borders_slot.lock().expect("lock poisoned") = p.tally_borders.clone();
                    reapply_alarms(&alarms_slot, &tally_borders_slot);
                    active = Some(p);
                }
            }
            Err(std::sync::mpsc::RecvTimeoutError::Disconnected) => break,
        }
    }

    drop(active);
}
