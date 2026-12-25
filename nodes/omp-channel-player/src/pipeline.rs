//! omp-channel-player: einzweigige, Isel-freie "Kanal"-Wiedergabe
//! (Kapitel 6 Teil 6, `docs/decisions.md` neuer Nachtrag) — gedacht als
//! EINE von zwei physischen Quellen am Video-Mixer-Crosspoint für echten
//! Crossfade (`docs/END-GOAL-FEATURES.md:1203-1211`, "ehrliche v1-Grenze:
//! Xfade nur zwischen zwei Player-Instanzen"). `load()` reißt den
//! aktuellen Zweig komplett ab und baut den neuen direkt bis `Playing`
//! neu auf — kein `input-selector`, keine A/B-Slots, kein
//! Active-Pad-Umschalten. Exakt das Muster aus
//! `omp-mxf-player-direct::pipeline::build()` (dort für den EOS-Loop-
//! Zyklus bereits bewiesen: EINE fertig aufgebaute Pipeline, EIN
//! Sammel-Übergang nach `Playing`, kein mehrphasiger Preroll-Tanz nötig,
//! weil nie in eine bereits laufende, geteilte Pipeline hineingebaut
//! wird) — hier verallgemeinert von "immer dieselbe MXF-Datei" auf
//! `TestPattern`/`File`(MXF ODER generisch)/`Live`.
//!
//! **Element-Konstruktion pro Quellart wortgleich/angepasst übernommen**
//! (§0 Punkt 9 — kopiert, nicht neu hergeleitet):
//! - `TestPattern`/`File`(generisch, `uridecodebin`)/`Live` (`MxlVideoInput`/
//!   `MxlAudioInput`) aus `omp-player/src/pipeline.rs` — dort allerdings
//!   hinter einem `input-selector`-Sink-Pad, hier direkt vor die
//!   `MxlVideoOutput`/`MxlAudioOutput`-Kette verkabelt.
//! - `File`(MXF, `filesrc`!`mxfdemux`, Multi-Mono-Audiogruppen-Interleave
//!   "Audio-Shuffling") aus `omp-mxf-player-direct/src/pipeline.rs`,
//!   selbst wortgleich aus `omp-mxf-player/src/pipeline.rs::
//!   build_mxf_branch` — hier auf EINE feste Ausgabegruppe
//!   (Programmton/Stereo-Preset, s. `presets.rs`) verengt, weil dieser
//!   Node (anders als `omp-mxf-player[-direct]`) genau EINEN Video- +
//!   EINEN Audio-Sender hat (gleiche Kontraktform wie jeder andere
//!   Player-Node, s. `main.rs`).
//!
//! **Anlass:** Live-Diagnose im "Playout"-Workflow (clip→live→clip) ergab,
//! dass `omp-player`s `input-selector`-Active-Pad-Umschaltung das
//! ausgegebene Bild nach dem ersten Take dauerhaft einfriert (MXL-
//! Grain-Index läuft weiter, Bildinhalt nicht — bestätigt per `mxl-info`
//! und Viewer-Frame-Grab). Dieser Node hat strukturell kein
//! Active-Pad-Switching mehr, der Bug kann hier nicht auftreten.
//!
//! **Dateiende:** Standard ist KEIN Loop — danach leeres Bild bis zum nächsten `load()`; mit `OMP_LOOP=1`
//! gilt der folgende Loop-Neuaufbau.
//!
//! **EOS-Loop** (nur für `File`-Items relevant, `TestPattern`/`Live` sind
//! endlose Live-Quellen): wie bei `omp-mxf-player-direct` baut ein echtes
//! Dateiende den ZULETZT geladenen Zweig automatisch neu auf (dieselben
//! MXL-`flow_id`s bleiben über jeden Zyklus gleich) statt für immer
//! stillzustehen — bis das nächste `load()` etwas anderes vorgibt.

use std::sync::atomic::{AtomicBool, AtomicI64, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};

use gst::prelude::*;
use gstreamer as gst;
use omp_mediaio::Output;
use omp_mediaio::preview;
use omp_mediaio::mxl::{GateStats, MxlAudioInput, MxlAudioOutput, MxlContext, MxlVideoInput, MxlVideoOutput};
use tokio::sync::mpsc::UnboundedSender;
use tokio::sync::oneshot;

use omp_audio_rules::{AudioPlan, Mapping, SourceKind};

use crate::audio::{self, AudioCtx, Distributor};

pub const DEFAULT_WIDTH: u32 = 1920;
pub const DEFAULT_HEIGHT: u32 = 1080;
/// Standard-Bildrate des Ausgangs; gilt, wenn `OMP_FRAMERATE_NUM`/`OMP_FRAMERATE_DEN` fehlen oder ungültig sind.
pub const DEFAULT_FRAMERATE_NUMERATOR: u32 = 25;
pub const DEFAULT_FRAMERATE_DENOMINATOR: u32 = 1;

/// Bildrate des Ausgangs (Zähler, Nenner): `OMP_FRAMERATE_NUM`/`OMP_FRAMERATE_DEN`, die der Orchestrator aus der Formatwahl der
/// Rolle bzw. des Workflows setzt (z. B. 1080p50 → 50/1); sonst 25/1. Einmal beim ersten Zugriff gelesen.
pub fn framerate() -> (u32, u32) {
    static RATE: std::sync::OnceLock<(u32, u32)> = std::sync::OnceLock::new();
    *RATE.get_or_init(|| {
        let num = std::env::var("OMP_FRAMERATE_NUM").ok().and_then(|v| v.trim().parse::<u32>().ok()).filter(|n| *n > 0);
        let den = std::env::var("OMP_FRAMERATE_DEN").ok().and_then(|v| v.trim().parse::<u32>().ok()).filter(|n| *n > 0);
        match (num, den) {
            (Some(n), Some(d)) => (n, d),
            (Some(n), None) => (n, 1),
            _ => (DEFAULT_FRAMERATE_NUMERATOR, DEFAULT_FRAMERATE_DENOMINATOR),
        }
    })
}
pub const SAMPLE_RATE: u32 = 48000;
pub const CHANNELS: u32 = 2;
/// Default-Pattern/-Ton für einen Live-Item ohne gefundenen Video- bzw.
/// Audio-Begleiter (s. `ItemSource::Live`-Doku) — gleicher "schwarz/
/// still"-Fallback wie `omp-player`s `EMPTY_PATTERN`/`EMPTY_TONE_FREQ`.
pub const EMPTY_PATTERN: &str = "black";
const EMPTY_TONE_FREQ: f64 = 0.0;

pub struct Config {
    pub domain: String,
    pub video_flow_id: String,
    /// Dynamische Audio-Zielgruppen (je Gruppe ein MXL-Audio-Flow), s. `audio.rs`.
    pub audio: Arc<AudioCtx>,
    pub label: String,
    /// Reiner Tonbetrieb (Radio, Kapitel 89/RA1): kein Bild-Sender und kein Bild-Zweig; `media_ready` fragt nur den Ton.
    pub audio_only: bool,
    /// Vorschaubild für Quellentasten (Bildmischer, Kreuzschiene); `None` im Tonbetrieb.
    pub preview: Option<Arc<preview::Broadcaster>>,
    pub width: u32,
    pub height: u32,
    /// Bildnummer der Medienposition des laufenden Clips (Stream-Zeit × Bildrate, 0 = Clipanfang bei Medienzeit 0), -1 = kein Clip
    /// mit Medienzeit (Testbild, Live, Standbild). Quelle des Zeitcode-Ausgangs (ST 12-2, `tc.rs`).
    pub tc_frame: Arc<crate::tc::TcSource>,
}

/// Woher ein geladenes Item seine Essenz bezieht — deckungsgleich mit
/// `omp-player`s `ItemMedia`/`pipeline::ItemSource` (C21), s. Moduldoku.
#[derive(Clone, Debug)]
pub enum ItemSource {
    TestPattern { pattern: String, tone_freq: f64 },
    /// Absoluter Dateipfad (Auflösung/Traversal-Schutz passiert in
    /// `main.rs`, s. dortiges `resolve_media_path`) — `.mxf`
    /// (Groß-/Kleinschreibung egal) wählt den MXF-Pfad
    /// (`build_mxf_file`), alles andere den generischen
    /// `uridecodebin`-Pfad (`build_generic_file`).
    File { path: String },
    /// Standbild (JPEG/PNG/…; Kapitel 27 / P2b) — ausdrücklich per
    /// `mediaType=image` gewählt, NICHT an der Dateiendung erkannt (Spec §10).
    /// Ein Bild liefert über `uridecodebin` genau EIN Bild und dann EOS;
    /// `imagefreeze` hält es als Videostrom (`build_image_file`), der Ton ist Stille.
    Image { path: String },
    /// Bereits von `main.rs` (`discovery::resolve`) zu MXL-Flow-IDs
    /// aufgelöste Live-Quelle — `pipeline.rs` bleibt registry-agnostisch
    /// (gleiche Trennung wie `omp-player`). `None` fällt auf
    /// schwarz/stumm zurück, kein harter Fehler.
    Live { video_flow_id: Option<String>, audio_flow_id: Option<String> },
}

fn media_type_str(source: &ItemSource) -> &'static str {
    match source {
        ItemSource::TestPattern { .. } => "pattern",
        ItemSource::File { path } if path.to_ascii_lowercase().ends_with(".mxf") => "mxf",
        ItemSource::File { .. } => "file",
        ItemSource::Image { .. } => "image",
        ItemSource::Live { .. } => "live",
    }
}

#[derive(Clone, Debug)]
pub struct Item {
    pub label: String,
    pub source: ItemSource,
    /// Vorab bekannte Dauer (z. B. vom Aufrufer mitgeschickt oder per
    /// `gst_pbutils::Discoverer` vorab ermittelt, s. `main.rs`) — `None`
    /// lässt `durationMs` bei `0`, bis der Positions-/Dauer-Poll-Tick
    /// (nur MXF/generische Datei, s. `run()`) einen echten Wert liefert.
    pub duration_hint_ms: Option<i64>,
    /// Audio-Zuordnung (ID einer Vorlage aus den Audio-Einstellungen); `None` =
    /// Standard (MXF: `audio::DEFAULT_MXF_MAPPING`, sonst Programmton der Quelle).
    pub audio_mapping: Option<String>,
    /// Start-/Endpunkt und Haltemodus (Kap. 31.5); nur für `File`-Items wirksam.
    pub timing: Timing,
    /// Nur für `File`-Items wirksam.
    pub aspect: Aspect,
}

/// Framegenauer Start (Kap. 31.5): `hold` baut die Pipeline bis zum Preroll auf und hält sie an
/// (erstes Bild + erster Ton stehen bereit), `play_at` gibt sie dann auf einen TAI-Zeitpunkt frei.
/// `som_ms`/`eom_ms` = Start-/Endmarke (Start of/End of Message) der Wiedergabe in der Datei.
#[derive(Clone, Debug, Default)]
pub struct Timing {
    pub hold: bool,
    pub som_ms: Option<u64>,
    pub eom_ms: Option<u64>,
}

pub enum Event {
    Error(String),
}

enum Command {
    /// Mit `Some(ack)`: Der Aufrufer wartet, bis der Aufbau (inkl. Preroll) fertig oder gescheitert ist.
    Load(Item, Option<std::sync::mpsc::Sender<()>>),
    /// Gehaltene Pipeline auf TAI-Zeitpunkt (ns) freigeben; 0 = sofort.
    PlayAt(u64),
}

/// Vereinigt externe Kommandos UND das interne "Zyklus zu Ende"-Signal in
/// EINEM Kanal — identisches Muster wie `omp-mxf-player-direct::pipeline::
/// LoopEvent`.
enum LoopEvent {
    CycleDone,
    Cmd(Command),
}

struct SharedState {
    label: String,
    media_type: String,
    // Vom jeweils AKTUELLEN Baulauf übernommen (s. `omp-mxf-player-direct`s
    // identisches Muster) — ein fester Wert wäre nach jedem `load()`/
    // EOS-Neuaufbau bereits veraltet (neue `MxlVideoOutput`/
    // `MxlAudioOutput`-Instanz, neues `AtomicBool`).
    video_flowed: Arc<AtomicBool>,
    audio_flowed: Arc<AtomicBool>,
    /// Lese-Tor-Zähler der Live-Eingänge (Video, Audio), nur bei `Live`.
    gate: (Option<Arc<GateStats>>, Option<Arc<GateStats>>),
}

#[derive(Clone)]
pub struct PipelineHandle {
    events: std::sync::mpsc::Sender<LoopEvent>,
    shared: Arc<Mutex<SharedState>>,
    position_ms: Arc<AtomicI64>,
    duration_ms: Arc<AtomicI64>,
    /// Zuletzt aufgelöster Audio-Plan (JSON im Parameter `audioPlan`).
    audio_plan: Arc<Mutex<Option<AudioPlan>>>,
}

impl PipelineHandle {
    pub fn audio_plan_json(&self) -> serde_json::Value {
        match &*self.audio_plan.lock().expect("lock poisoned") {
            Some(p) => serde_json::to_value(p).unwrap_or(serde_json::Value::Null),
            None => serde_json::Value::Null,
        }
    }

    /// "media-ready" (ARCHITECTURE.md §5 Punkt 6) — Video- UND
    /// Audio-Ausgang müssen jeweils mindestens einmal geflossen sein.
    pub fn media_ready(&self) -> bool {
        let s = self.shared.lock().expect("lock poisoned");
        s.video_flowed.load(Ordering::Relaxed) && s.audio_flowed.load(Ordering::Relaxed)
    }

    /// Gibt ein mit `hold` geladenes Item frei: das erste Bild/der erste Ton liegen exakt am
    /// TAI-Zeitpunkt `at_tai_ns` an (0 = sofort).
    pub fn play_at(&self, at_tai_ns: u64) {
        let _ = self.events.send(LoopEvent::Cmd(Command::PlayAt(at_tai_ns)));
    }

    /// Gehaltene Items (`hold`) warten, bis die Pipeline im Preroll steht (höchstens 10 s): der
    /// Aufrufer legt den Schaltzeitpunkt (`takeAt`) erst danach fest — die Aufbauzeit (Dekoder-
    /// Laden, Kaltstart) darf den Take nicht verspäten. Andere Items laden asynchron wie bisher.
    pub fn load(&self, item: Item) {
        let wait = item.timing.hold;
        let (ack_tx, ack_rx) = std::sync::mpsc::channel();
        let _ = self.events.send(LoopEvent::Cmd(Command::Load(item, wait.then_some(ack_tx))));
        if wait {
            let _ = ack_rx.recv_timeout(std::time::Duration::from_secs(10));
        }
    }

    pub fn current_label(&self) -> String {
        self.shared.lock().expect("lock poisoned").label.clone()
    }

    pub fn media_type(&self) -> String {
        self.shared.lock().expect("lock poisoned").media_type.clone()
    }

    /// Zustand der MXL-Synchronization-Group der Live-Eingänge für das Panel.
    /// Leselatenz des Live-Eingangs in ms.
    pub fn live_delay_ms(&self) -> u64 {
        self.shared.lock().expect("lock poisoned").gate.0.as_ref().map_or(0, |g| g.latency_ns.load(std::sync::atomic::Ordering::Relaxed) / 1_000_000)
    }

    pub fn sync_gate(&self) -> String {
        let s = self.shared.lock().expect("lock poisoned");
        match (&s.gate.0, &s.gate.1) {
            (None, None) => "kein Live-Eingang".to_string(),
            (v, a) => format!(
                "Video: {} | Audio: {}",
                v.as_ref().map_or("-".to_string(), |g| g.summary()),
                a.as_ref().map_or("-".to_string(), |g| g.summary())
            ),
        }
    }

    pub fn position_ms(&self) -> i64 {
        self.position_ms.load(Ordering::Relaxed)
    }

    pub fn duration_ms(&self) -> i64 {
        self.duration_ms.load(Ordering::Relaxed)
    }
}

fn video_caps(width: u32, height: u32) -> gst::Caps {
    gst::Caps::builder("video/x-raw")
        .field("width", width as i32)
        .field("height", height as i32)
        .field("framerate", gst::Fraction::new(framerate().0 as i32, framerate().1 as i32))
        // Quadratische Bildpunkte: sonst „löst“ videoscale ein 4:3-Bild über ein anderes Pixelseitenverhältnis, das im
        // MXL-Flow verloren geht — das Bild erschiene verzerrt statt mit Balken.
        .field("pixel-aspect-ratio", gst::Fraction::new(1, 1))
        .build()
}

/// Umgang mit Material, dessen Seitenverhältnis vom Ausgang abweicht (z. B. 4:3 in 16:9).
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub enum Aspect {
    /// Seitenverhältnis behalten, Rest schwarz (Pillar-/Letterbox).
    #[default]
    Fit,
    /// Verzerrt auf das ganze Bild ziehen (anamorphes Material ohne Kennzeichnung).
    Stretch,
    /// Bildfüllend: Mitte ausschneiden, Seitenverhältnis behalten.
    Zoom,
}

impl Aspect {
    pub fn parse(s: &str) -> Option<Self> {
        match s {
            "" | "fit" => Some(Self::Fit),
            "stretch" => Some(Self::Stretch),
            "zoom" => Some(Self::Zoom),
            _ => None,
        }
    }
}

/// Skalierstufe eines Datei-Zweigs: `[aspectratiocrop !] videoscale`. Liefert (erstes, letztes) Element; beide sind in
/// die Pipeline eingefügt und miteinander verbunden.
fn build_scaler(pipeline: &gst::Pipeline, width: u32, height: u32, aspect: Aspect) -> Result<(gst::Element, gst::Element), String> {
    let scale = gst::ElementFactory::make("videoscale")
        .property("add-borders", aspect != Aspect::Stretch)
        .property("n-threads", 4u32)
        .build()
        .map_err(|e| format!("videoscale: {e}"))?;
    pipeline.add(&scale).map_err(|e| format!("add videoscale: {e}"))?;
    if aspect != Aspect::Zoom {
        return Ok((scale.clone(), scale));
    }
    let crop = gst::ElementFactory::make("aspectratiocrop")
        .property("aspect-ratio", gst::Fraction::new(width as i32, height as i32))
        .build()
        .map_err(|e| format!("aspectratiocrop: {e}"))?;
    pipeline.add(&crop).map_err(|e| format!("add aspectratiocrop: {e}"))?;
    gst::Element::link(&crop, &scale).map_err(|e| format!("link aspectratiocrop: {e}"))?;
    Ok((crop, scale))
}

fn audio_caps() -> gst::Caps {
    gst::Caps::builder("audio/x-raw")
        .field("format", "F32LE")
        .field("rate", SAMPLE_RATE as i32)
        .field("channels", CHANNELS as i32)
        .field("layout", "interleaved")
        .build()
}

/// `gst::Element::set_property_from_str` panikt INTERN (kein `Result`,
/// kein per `?` fangbarer Fehler), wenn `nick` kein gültiger Wert der
/// Ziel-Enum-Property ist — live gefunden: ein Tippfehler im
/// `pattern`-Argument von `invoke("load", ...)` (z. B. `"ebu"` statt
/// `"ebu-bars"`) riss den kompletten Pipeline-Thread mit runter, der
/// Node blieb danach dauerhaft unbedienbar (kein Prozess-Crash, nur ein
/// still gestorbener Thread — dieselbe Fallen-Kategorie wie das
/// dokumentierte "HTTP-Erfolg heißt nur enqueued"-Muster andernorts in
/// diesem Projekt). Hier vorab per `glib::EnumClass` geprüft, ein
/// unbekannter Wert wird als regulärer `Err` gemeldet statt den Prozess
/// zu gefährden.
fn set_enum_property_checked(el: &gst::Element, prop: &str, nick: &str) -> Result<(), String> {
    let pspec = el.find_property(prop).ok_or_else(|| format!("{prop}: unbekannte Property"))?;
    let enum_class = gst::glib::EnumClass::with_type(pspec.value_type()).ok_or_else(|| format!("{prop}: keine Enum-Property"))?;
    if enum_class.value_by_nick(nick).is_none() {
        return Err(format!("{prop}: unbekannter Wert {nick:?}"));
    }
    el.set_property_from_str(prop, nick);
    Ok(())
}

/// `TestPattern`-Videozweig — aus `omp-player::build_video_branch`
/// übernommen, ohne den dortigen isel-Sink-Pad-Link (hier gibt der
/// Aufrufer den `caps`-Tail direkt an `MxlVideoOutput::new_paced`
/// weiter). Auch als "schwarz"-Fallback für `ItemSource::Live` ohne
/// gefundenen Video-Begleiter verwendet.
fn build_testpattern_video(pipeline: &gst::Pipeline, pattern: &str, width: u32, height: u32, live: bool) -> Result<gst::Element, String> {
    let src = gst::ElementFactory::make("videotestsrc")
        .property("is-live", live)
        .build()
        .map_err(|e| format!("videotestsrc: {e}"))?;
    set_enum_property_checked(&src, "pattern", pattern)?;
    let convert = gst::ElementFactory::make("videoconvert").build().map_err(|e| format!("videoconvert: {e}"))?;
    let scale = gst::ElementFactory::make("videoscale").build().map_err(|e| format!("videoscale: {e}"))?;
    let rate = gst::ElementFactory::make("videorate").build().map_err(|e| format!("videorate: {e}"))?;
    let caps = gst::ElementFactory::make("capsfilter")
        .property("caps", video_caps(width, height))
        .build()
        .map_err(|e| format!("capsfilter: {e}"))?;

    pipeline
        .add(&src)
        .and_then(|()| pipeline.add(&convert))
        .and_then(|()| pipeline.add(&scale))
        .and_then(|()| pipeline.add(&rate))
        .and_then(|()| pipeline.add(&caps))
        .map_err(|e| format!("add testpattern video: {e}"))?;
    gst::Element::link_many([&src, &convert, &scale, &rate, &caps]).map_err(|e| format!("link testpattern video: {e}"))?;
    Ok(caps.upcast())
}

/// `TestPattern`-Audiozweig — aus `omp-player::build_audio_branch`
/// übernommen, ohne isel-Sink-Pad-Link. Auch als "still"-Fallback für
/// `ItemSource::Live` ohne gefundenen Audio-Begleiter verwendet.
fn build_testpattern_audio(pipeline: &gst::Pipeline, tone_freq: f64, live: bool) -> Result<gst::Element, String> {
    let src = gst::ElementFactory::make("audiotestsrc")
        .property("is-live", live)
        .property("freq", tone_freq.max(1.0))
        .property("volume", if tone_freq > 0.0 { 0.3 } else { 0.0 })
        .build()
        .map_err(|e| format!("audiotestsrc: {e}"))?;
    src.set_property_from_str("wave", "sine");
    let convert = gst::ElementFactory::make("audioconvert").build().map_err(|e| format!("audioconvert: {e}"))?;

    pipeline
        .add(&src)
        .and_then(|()| pipeline.add(&convert))
        .map_err(|e| format!("add testpattern audio: {e}"))?;
    gst::Element::link_many([&src, &convert]).map_err(|e| format!("link testpattern audio: {e}"))?;
    Ok(convert.upcast())
}

/// Generischer Datei-Zweig (MP4/MOV/…, `uridecodebin`) — aus
/// `omp-player::build_file_branches` übernommen, ohne isel-Sink-Pad-Link
/// und ohne die dortige explizite `sync_state_with_parent()`-
/// Reihenfolge: diese Pipeline wird IMMER frisch gebaut und geht danach
/// als Ganzes EINMAL nach `Playing` (s. Moduldoku) — GStreamers eigene
/// Zustands-Kaskadierung reicht dafür, die dort nötige manuelle
/// Konsument-vor-Quelle-Reihenfolge ist nur bei einer bereits laufenden
/// Zielpipeline (dortiger Anwendungsfall: Branch in eine geteilte,
/// laufende Pipeline einfügen) erforderlich.
/// Rückgabe: (`uridecodebin`-Element für Positions-/Dauer-Query,
/// Video-Tail, Audio-Tail).
fn build_generic_file(pipeline: &gst::Pipeline, uri: &str, width: u32, height: u32, with_video: bool, aspect: Aspect) -> Result<(gst::Element, Option<gst::Element>, gst::Element), String> {
    if !with_video {
        return build_generic_audio_file(pipeline, uri).map(|(s, a)| (s, None, a));
    }
    let vdeint = make_deinterlace()?;
    let vconvert = gst::ElementFactory::make("videoconvert").build().map_err(|e| format!("videoconvert: {e}"))?;
    let (scale_in, scale_out) = build_scaler(pipeline, width, height, aspect)?;
    let vrate = gst::ElementFactory::make("videorate").build().map_err(|e| format!("videorate: {e}"))?;
    let vcaps = gst::ElementFactory::make("capsfilter")
        .property("caps", video_caps(width, height))
        .build()
        .map_err(|e| format!("capsfilter(video): {e}"))?;
    pipeline
        .add(&vdeint)
        .and_then(|()| pipeline.add(&vconvert))
        .and_then(|()| pipeline.add(&vrate))
        .and_then(|()| pipeline.add(&vcaps))
        .map_err(|e| format!("add file video chain: {e}"))?;
    gst::Element::link_many([&vdeint, &vconvert, &scale_in]).map_err(|e| format!("link file video chain: {e}"))?;
    gst::Element::link_many([&scale_out, &vrate, &vcaps]).map_err(|e| format!("link file video chain: {e}"))?;

    let aconvert = gst::ElementFactory::make("audioconvert").build().map_err(|e| format!("audioconvert: {e}"))?;
    let aresample = gst::ElementFactory::make("audioresample").build().map_err(|e| format!("audioresample: {e}"))?;
    let acaps = gst::ElementFactory::make("capsfilter")
        .property("caps", audio_caps())
        .build()
        .map_err(|e| format!("capsfilter(audio): {e}"))?;
    pipeline
        .add(&aconvert)
        .and_then(|()| pipeline.add(&aresample))
        .and_then(|()| pipeline.add(&acaps))
        .map_err(|e| format!("add file audio chain: {e}"))?;
    gst::Element::link_many([&aconvert, &aresample, &acaps]).map_err(|e| format!("link file audio chain: {e}"))?;

    let src = gst::ElementFactory::make("uridecodebin")
        .property("uri", uri)
        .property("expose-all-streams", false)
        .build()
        .map_err(|e| format!("uridecodebin: {e}"))?;
    pipeline.add(&src).map_err(|e| format!("add uridecodebin: {e}"))?;

    let video_sink_pad = vdeint.static_pad("sink").ok_or("deinterlace: no sink pad")?;
    let audio_sink_pad = aconvert.static_pad("sink").ok_or("audioconvert: no sink pad")?;
    src.connect_pad_added(move |_src, new_pad| {
        let Some(caps) = new_pad.current_caps() else { return };
        let Some(structure) = caps.structure(0) else { return };
        let name = structure.name();
        let target = if name.starts_with("video/") {
            Some(&video_sink_pad)
        } else if name.starts_with("audio/") {
            Some(&audio_sink_pad)
        } else {
            None
        };
        let Some(target) = target else { return };
        if target.is_linked() {
            return;
        }
        if let Err(e) = new_pad.link(target) {
            eprintln!("omp-channel-player: uridecodebin pad-added link failed: {e:?}");
        }
    });

    Ok((src, Some(vcaps.upcast()), acaps.upcast()))
}

/// Tondatei ohne Bildzweig (Radio): `uridecodebin` mit nur dem Audiozweig; vorhandene Bildspuren (z. B. Cover in MP3/MP4)
/// laufen in eine Senke, damit der Dekoder nicht an einem unverbundenen Ausgang stehen bleibt.
fn build_generic_audio_file(pipeline: &gst::Pipeline, uri: &str) -> Result<(gst::Element, gst::Element), String> {
    let aconvert = gst::ElementFactory::make("audioconvert").build().map_err(|e| format!("audioconvert: {e}"))?;
    let aresample = gst::ElementFactory::make("audioresample").build().map_err(|e| format!("audioresample: {e}"))?;
    let acaps = gst::ElementFactory::make("capsfilter").property("caps", audio_caps()).build().map_err(|e| format!("capsfilter(audio): {e}"))?;
    let drain = gst::ElementFactory::make("fakesink").property("sync", false).property("async", false).build().map_err(|e| format!("fakesink: {e}"))?;
    pipeline.add_many([&aconvert, &aresample, &acaps, &drain]).map_err(|e| format!("add audio file chain: {e}"))?;
    gst::Element::link_many([&aconvert, &aresample, &acaps]).map_err(|e| format!("link audio file chain: {e}"))?;
    let src = gst::ElementFactory::make("uridecodebin").property("uri", uri).property("expose-all-streams", false).build().map_err(|e| format!("uridecodebin: {e}"))?;
    pipeline.add(&src).map_err(|e| format!("add uridecodebin: {e}"))?;
    let audio_sink = aconvert.static_pad("sink").ok_or("audioconvert: no sink pad")?;
    let drain_sink = drain.static_pad("sink").ok_or("fakesink: no sink pad")?;
    src.connect_pad_added(move |_src, new_pad| {
        let Some(caps) = new_pad.current_caps() else { return };
        let Some(structure) = caps.structure(0) else { return };
        let target = if structure.name().starts_with("audio/") { &audio_sink } else if structure.name().starts_with("video/") || structure.name().starts_with("image/") { &drain_sink } else { return };
        if !target.is_linked() && let Err(e) = new_pad.link(target) {
            eprintln!("omp-channel-player: uridecodebin pad-added link failed: {e:?}");
        }
    });
    Ok((src, acaps.upcast()))
}

/// Standbild-Zweig (Kapitel 27 / P2b): `uridecodebin ! videoconvert !
/// videoscale ! capsfilter(v210, Zielgröße) ! imagefreeze ! videorate !
/// capsfilter`. Konvertierung und Skalierung laufen nur EINMAL, für das eine
/// decodierte Bild; `imagefreeze` wiederholt danach den fertigen v210-Puffer
/// als Videostrom (der Paced-Appsink drosselt auf Echtzeit) — ohne es endete
/// der Strom nach einem Bild mit EOS und der Ausgang stünde. (Erste Fassung
/// stellte `imagefreeze` an den Anfang: Konvertierung+Skalierung liefen dann
/// jedes Bild neu, 56 % CPU für ein Standbild.) `videoscale` mit `add-borders`:
/// ein 4:3-Foto bekommt Balken statt auf 16:9 gestreckt zu werden.
/// Rückgabe: (`uridecodebin`, Video-Tail).
fn build_image_file(pipeline: &gst::Pipeline, uri: &str, width: u32, height: u32) -> Result<(gst::Element, gst::Element), String> {
    let vconvert = gst::ElementFactory::make("videoconvert").build().map_err(|e| format!("videoconvert: {e}"))?;
    let vscale = gst::ElementFactory::make("videoscale")
        .property("add-borders", true)
        .build()
        .map_err(|e| format!("videoscale: {e}"))?;
    let pre = gst::ElementFactory::make("capsfilter")
        .property(
            "caps",
            gst::Caps::builder("video/x-raw")
                .field("format", "v210")
                .field("width", width as i32)
                .field("height", height as i32)
                .build(),
        )
        .build()
        .map_err(|e| format!("capsfilter(image v210): {e}"))?;
    let freeze = gst::ElementFactory::make("imagefreeze").build().map_err(|e| format!("imagefreeze: {e}"))?;
    let vrate = gst::ElementFactory::make("videorate").build().map_err(|e| format!("videorate: {e}"))?;
    let vcaps = gst::ElementFactory::make("capsfilter")
        .property("caps", video_caps(width, height))
        .build()
        .map_err(|e| format!("capsfilter(video): {e}"))?;
    pipeline
        .add(&vconvert)
        .and_then(|()| pipeline.add(&vscale))
        .and_then(|()| pipeline.add(&pre))
        .and_then(|()| pipeline.add(&freeze))
        .and_then(|()| pipeline.add(&vrate))
        .and_then(|()| pipeline.add(&vcaps))
        .map_err(|e| format!("add image video chain: {e}"))?;
    gst::Element::link_many([&vconvert, &vscale, &pre, &freeze, &vrate, &vcaps]).map_err(|e| format!("link image video chain: {e}"))?;

    let src = gst::ElementFactory::make("uridecodebin")
        .property("uri", uri)
        .property("expose-all-streams", false)
        .build()
        .map_err(|e| format!("uridecodebin: {e}"))?;
    pipeline.add(&src).map_err(|e| format!("add uridecodebin: {e}"))?;
    let video_sink_pad = vconvert.static_pad("sink").ok_or("videoconvert: no sink pad")?;
    src.connect_pad_added(move |_src, new_pad| {
        let Some(caps) = new_pad.current_caps() else { return };
        let Some(structure) = caps.structure(0) else { return };
        if structure.name().starts_with("video/") && !video_sink_pad.is_linked() {
            if let Err(e) = new_pad.link(&video_sink_pad) {
                eprintln!("omp-channel-player: image pad-added link failed: {e:?}");
            }
        }
    });
    Ok((src, vcaps.upcast()))
}

/// Deinterlace VOR `videoconvert` (Nutzerfund 2026-09-30, `omp-mxf-player-direct`: Kammartefakte bei
/// Bewegung). Der MXL-Flow ist als progressiv deklariert, interlaced Quellmaterial (Broadcast-MXF 1080i,
/// `field_order=tt`) lief bisher unverändert durch. `mode=auto` lässt progressive Quellen unberührt (kein
/// Rechenaufwand); `fields=top` liefert Einzelrate (25i → 25p), passend zum festen Ausgangstakt.
///
/// Die Methode wählt `OMP_DEINTERLACE_METHOD` (`greedyh` Standard = beste Qualität; `linear`/`vfir` sparen
/// bei 1080i-Material rund ein Viertel der Rechenzeit, `tomsmocomp`, `greedyl`, `scalerbob` ebenfalls möglich).
fn make_deinterlace() -> Result<gst::Element, String> {
    let method = std::env::var("OMP_DEINTERLACE_METHOD").ok().filter(|m| ["greedyh", "greedyl", "linear", "vfir", "tomsmocomp", "scalerbob", "linearblend"].contains(&m.as_str())).unwrap_or_else(|| "greedyh".to_string());
    gst::ElementFactory::make("deinterlace")
        .property_from_str("mode", "auto")
        .property_from_str("fields", "top")
        .property_from_str("method", &method)
        .build()
        .map_err(|e| format!("deinterlace: {e}"))
}

/// Element erzeugen, in die laufende Pipeline hängen und deren Zustand übernehmen.
fn add_synced(pipeline: &gst::Pipeline, factory: &str) -> Result<gst::Element, String> {
    let e = gst::ElementFactory::make(factory).build().map_err(|e| format!("{factory}: {e}"))?;
    pipeline.add(&e).map_err(|e| format!("add {factory}: {e}"))?;
    e.sync_state_with_parent().map_err(|e| format!("sync {factory}: {e}"))?;
    Ok(e)
}

/// MXF-Datei-Zweig — Element-Konstruktion wortgleich aus
/// `omp-mxf-player-direct/src/pipeline.rs::build()` übernommen (dort
/// selbst wortgleich aus `omp-mxf-player`), auf EINE feste Ausgabegruppe
/// (`MXF_GROUP_ID`/`MXF_PRESET_ID`) verengt statt aller `presets::
/// default_settings()`-Gruppen — dieser Node hat nur einen Audio-Sender,
/// s. Moduldoku. Rückgabe: (`mxfdemux`-Element für Positions-/Dauer-
/// Query, Video-Tail, Audio-Tail).
fn build_mxf_file(pipeline: &gst::Pipeline, path: &str, width: u32, height: u32, dist: Arc<Distributor>, mapping: Option<Mapping>, aspect: Aspect) -> Result<(gst::Element, gst::Element, gst::Element), String> {
    let filesrc = gst::ElementFactory::make("filesrc")
        .property("location", path)
        .build()
        .map_err(|e| format!("filesrc: {e}"))?;
    let demux = gst::ElementFactory::make("mxfdemux").build().map_err(|e| format!("mxfdemux: {e}"))?;
    pipeline
        .add(&filesrc)
        .and_then(|()| pipeline.add(&demux))
        .map_err(|e| format!("add filesrc/mxfdemux: {e}"))?;
    gst::Element::link(&filesrc, &demux).map_err(|e| format!("link filesrc to mxfdemux: {e}"))?;

    // Je eine Queue vor dem Decoder und nach dem Deinterlacer: Dekodieren, Deinterlacen und Wandeln/Skalieren laufen
    // so in eigenen Threads statt alle im Streaming-Thread des Demuxers (1080i MPEG-2 50 Mbit schaffte ein Kern allein
    // nicht in Echtzeit — der Player fiel Sekunden zurück, das Mischer-Bild ruckelte).
    let dqueue = gst::ElementFactory::make("queue").build().map_err(|e| format!("queue(decode): {e}"))?;
    let decodebin = gst::ElementFactory::make("decodebin").build().map_err(|e| format!("decodebin: {e}"))?;
    let vdeint = make_deinterlace()?;
    let pqueue = gst::ElementFactory::make("queue").build().map_err(|e| format!("queue(post-deinterlace): {e}"))?;
    let vconvert = gst::ElementFactory::make("videoconvert").property("n-threads", 4u32).build().map_err(|e| format!("videoconvert: {e}"))?;
    let (scale_in, scale_out) = build_scaler(pipeline, width, height, aspect)?;
    let vrate = gst::ElementFactory::make("videorate").build().map_err(|e| format!("videorate: {e}"))?;
    let vcaps = gst::ElementFactory::make("capsfilter")
        .property("caps", video_caps(width, height))
        .build()
        .map_err(|e| format!("capsfilter(video): {e}"))?;
    let vqueue = gst::ElementFactory::make("queue").build().map_err(|e| format!("queue(video): {e}"))?;
    pipeline
        .add(&dqueue)
        .and_then(|()| pipeline.add(&decodebin))
        .and_then(|()| pipeline.add(&vdeint))
        .and_then(|()| pipeline.add(&pqueue))
        .and_then(|()| pipeline.add(&vconvert))
        .and_then(|()| pipeline.add(&vrate))
        .and_then(|()| pipeline.add(&vcaps))
        .and_then(|()| pipeline.add(&vqueue))
        .map_err(|e| format!("add video chain: {e}"))?;
    gst::Element::link(&dqueue, &decodebin).map_err(|e| format!("link queue(decode) to decodebin: {e}"))?;
    gst::Element::link_many([&vdeint, &pqueue, &vconvert, &scale_in]).map_err(|e| format!("link video chain: {e}"))?;
    gst::Element::link_many([&scale_out, &vrate, &vcaps, &vqueue]).map_err(|e| format!("link video chain: {e}"))?;

    let decodebin_sink = vdeint.static_pad("sink").ok_or("deinterlace: no sink pad")?;
    decodebin.connect_pad_added(move |_db, new_pad| {
        let Some(caps) = new_pad.current_caps() else { return };
        let Some(structure) = caps.structure(0) else { return };
        if structure.name().starts_with("video/") && !decodebin_sink.is_linked()
            && let Err(e) = new_pad.link(&decodebin_sink) {
                eprintln!("omp-channel-player: decodebin pad-added link failed: {e:?}");
            }
    });

    let interleave = gst::ElementFactory::make("interleave").build().map_err(|e| format!("interleave: {e}"))?;
    let aconvert = gst::ElementFactory::make("audioconvert").build().map_err(|e| format!("audioconvert(bridge): {e}"))?;
    // Alle Spuren bleiben als interleaved F32LE-Strom (N Kanäle) erhalten; die
    // Zuordnung zu den Zielgruppen macht der Verteiler (`audio::Distributor`).
    let acaps = gst::ElementFactory::make("capsfilter")
        .property(
            "caps",
            gst::Caps::builder("audio/x-raw").field("format", "F32LE").field("rate", SAMPLE_RATE as i32).field("layout", "interleaved").build(),
        )
        .build()
        .map_err(|e| format!("capsfilter(audio): {e}"))?;
    pipeline
        .add(&interleave)
        .and_then(|()| pipeline.add(&aconvert))
        .and_then(|()| pipeline.add(&acaps))
        .map_err(|e| format!("add audio backbone: {e}"))?;
    gst::Element::link_many([&interleave, &aconvert, &acaps]).map_err(|e| format!("link audio backbone: {e}"))?;

    let pending: Arc<Mutex<Vec<(u32, gst::Pad)>>> = Arc::new(Mutex::new(Vec::new()));
    let pending_pad_added = pending.clone();
    demux.connect_pad_added(move |_demux, new_pad| {
        let Some(caps) = new_pad.current_caps() else { return };
        let Some(structure) = caps.structure(0) else { return };
        if !structure.name().starts_with("audio/") {
            return;
        }
        let pad_name = new_pad.name();
        let track_num: u32 = pad_name.rsplit('_').next().and_then(|s| s.parse().ok()).unwrap_or(0);
        pending_pad_added.lock().expect("lock poisoned").push((track_num, new_pad.clone()));
    });

    let decodebin_sink_target = dqueue.static_pad("sink").ok_or("queue(decode): no sink pad")?;
    demux.connect_pad_added(move |_demux, new_pad| {
        let Some(caps) = new_pad.current_caps() else { return };
        let Some(structure) = caps.structure(0) else { return };
        if structure.name().starts_with("video/") && !decodebin_sink_target.is_linked()
            && let Err(e) = new_pad.link(&decodebin_sink_target) {
                eprintln!("omp-channel-player: mxfdemux video pad link failed: {e:?}");
            }
    });

    let path_for_plan = path.to_string();
    // SCHWACHE Referenz statt `pipeline.clone()` (Nutzerfund
    // `omp-mxf-player-direct`, s. dortige ausführliche Doku): dieser Node
    // baut wie jener die ganze Pipeline pro EOS-Zyklus neu auf — ein
    // starker Klon hier wäre derselbe GObject-Referenzzirkel.
    let pipeline_weak = pipeline.downgrade();
    demux.connect_no_more_pads(move |_demux| {
        let Some(pipeline_for_nmp) = pipeline_weak.upgrade() else { return };
        let mut sorted = std::mem::take(&mut *pending.lock().expect("lock poisoned"));
        sorted.sort_by_key(|(track, _)| *track);
        // Je Tonkanal (nicht je Spur) ein Eingang: eine Spur kann Mono sein oder mehrere Kanäle tragen (Stereo-MXF aus
        // dem Dateibereich); Mehrkanal-Spuren zerlegt ein `deinterleave`.
        let mut input_channels = 0u32;
        for (track, (_, pad)) in sorted.iter().enumerate() {
            let channels = pad.current_caps().and_then(|c| c.structure(0).and_then(|s| s.get::<i32>("channels").ok())).unwrap_or(1).max(1) as u32;
            let mut sinks = Vec::new();
            for rank in input_channels..input_channels + channels {
                let Some(sink) = interleave.request_pad_simple(&format!("sink_{rank}")) else {
                    eprintln!("omp-channel-player: interleave: request sink_{rank} failed");
                    continue;
                };
                sinks.push(sink);
            }
            input_channels += channels;
            if sinks.len() != channels as usize {
                continue;
            }
            let queue = match add_synced(&pipeline_for_nmp, "queue") {
                Ok(q) => q,
                Err(e) => {
                    eprintln!("omp-channel-player: queue(track {track}): {e}");
                    continue;
                }
            };
            let (Some(queue_sink), Some(queue_src)) = (queue.static_pad("sink"), queue.static_pad("src")) else { continue };
            if channels == 1 {
                if let Err(e) = queue_src.link(&sinks[0]) {
                    eprintln!("omp-channel-player: link queue to interleave (track {track}) failed: {e:?}");
                }
            } else {
                let split = match add_synced(&pipeline_for_nmp, "deinterleave") {
                    Ok(d) => d,
                    Err(e) => {
                        eprintln!("omp-channel-player: deinterleave(track {track}): {e}");
                        continue;
                    }
                };
                let weak = pipeline_for_nmp.downgrade();
                split.connect_pad_added(move |_, src| {
                    let index: Option<usize> = src.name().rsplit('_').next().and_then(|n| n.parse().ok());
                    let (Some(pipeline), Some(sink)) = (weak.upgrade(), index.and_then(|n| sinks.get(n))) else { return };
                    // Eigene Queue je Kanal: `interleave` wartet auf alle Eingänge.
                    let linked = add_synced(&pipeline, "queue").and_then(|q| {
                        let (Some(qin), Some(qout)) = (q.static_pad("sink"), q.static_pad("src")) else { return Err("queue ohne Pads".to_string()) };
                        qout.link(sink).map_err(|e| format!("{e:?}"))?;
                        src.link(&qin).map_err(|e| format!("{e:?}")).map(|_| ())
                    });
                    if let Err(e) = linked {
                        eprintln!("omp-channel-player: Kanal einer Mehrkanal-Spur nicht verbunden: {e}");
                    }
                });
                if let Err(e) = queue.link(&split) {
                    eprintln!("omp-channel-player: link queue to deinterleave (track {track}) failed: {e}");
                }
            }
            if let Err(e) = pad.link(&queue_sink) {
                eprintln!("omp-channel-player: link mxfdemux track {track} to queue failed: {e:?}");
            }
        }

        // Spurzahl steht jetzt fest: Plan auflösen und Matrizen setzen, bevor Daten fließen.
        let source = dist.mxf_source(input_channels, &path_for_plan);
        dist.configure(&source, mapping.as_ref());
    });

    Ok((demux, vqueue.upcast(), acaps.upcast()))
}

/// Live-Videozweig — aus `omp-player::build_live_video_branch`
/// übernommen, ohne isel-Sink-Pad-Link.
fn build_live_video(pipeline: &gst::Pipeline, context: Arc<MxlContext>, flow_id: &str, width: u32, height: u32) -> Result<(gst::Element, MxlVideoInput), String> {
    let mxl_input = MxlVideoInput::new(pipeline, context, flow_id).map_err(|e| format!("MxlVideoInput({flow_id}): {e}"))?;
    let convert = gst::ElementFactory::make("videoconvert").build().map_err(|e| format!("videoconvert (live video): {e}"))?;
    let scale = gst::ElementFactory::make("videoscale").build().map_err(|e| format!("videoscale (live video): {e}"))?;
    let rate = gst::ElementFactory::make("videorate").build().map_err(|e| format!("videorate (live video): {e}"))?;
    let caps = gst::ElementFactory::make("capsfilter")
        .property("caps", video_caps(width, height))
        .build()
        .map_err(|e| format!("capsfilter (live video): {e}"))?;
    pipeline
        .add(&convert)
        .and_then(|()| pipeline.add(&scale))
        .and_then(|()| pipeline.add(&rate))
        .and_then(|()| pipeline.add(&caps))
        .map_err(|e| format!("add live video branch: {e}"))?;
    gst::Element::link_many([&mxl_input.tail, &convert, &scale, &rate, &caps]).map_err(|e| format!("link live video branch: {e}"))?;
    Ok((caps.upcast(), mxl_input))
}

/// Live-Audiozweig — aus `omp-player::build_live_audio_branch`
/// übernommen, ohne isel-Sink-Pad-Link.
fn build_live_audio(pipeline: &gst::Pipeline, context: Arc<MxlContext>, flow_id: &str) -> Result<(gst::Element, MxlAudioInput), String> {
    let mxl_input = MxlAudioInput::new(pipeline, context, flow_id).map_err(|e| format!("MxlAudioInput({flow_id}): {e}"))?;
    let convert = gst::ElementFactory::make("audioconvert").build().map_err(|e| format!("audioconvert (live audio): {e}"))?;
    let resample = gst::ElementFactory::make("audioresample").build().map_err(|e| format!("audioresample (live audio): {e}"))?;
    let caps = gst::ElementFactory::make("capsfilter")
        .property("caps", audio_caps())
        .build()
        .map_err(|e| format!("capsfilter (live audio): {e}"))?;
    pipeline
        .add(&convert)
        .and_then(|()| pipeline.add(&resample))
        .and_then(|()| pipeline.add(&caps))
        .map_err(|e| format!("add live audio branch: {e}"))?;
    gst::Element::link_many([&mxl_input.tail, &convert, &resample, &caps]).map_err(|e| format!("link live audio branch: {e}"))?;
    Ok((caps.upcast(), mxl_input))
}

struct ActivePipeline {
    pipeline: gst::Pipeline,
    /// `mxfdemux`/`uridecodebin`-Element für Positions-/Dauer-Query
    /// (`run()`s Tick) — `None` bei `TestPattern`/`Live` (kein
    /// Positions-Konzept).
    query_el: Option<gst::Element>,
    video_flowed: Arc<AtomicBool>,
    audio_flowed: Arc<AtomicBool>,
    // MÜSSEN für die Lebensdauer der Pipeline gehalten werden — beide
    // Output-Typen setzen in ihrem `Drop` `running=false`, s.
    // `omp-mxf-player-direct::ActivePipeline`-Doku.
    _mxl_video_output: Option<MxlVideoOutput>,
    /// Ein MXL-Audio-Ausgang je Zielgruppe (Profil-Reihenfolge).
    _mxl_audio_outputs: Vec<MxlAudioOutput>,
    // Dito für Live-Empfang (`read_loop`-Thread).
    _mxl_video_input: Option<MxlVideoInput>,
    _mxl_audio_input: Option<MxlAudioInput>,
    gate: (Option<Arc<GateStats>>, Option<Arc<GateStats>>),
    /// Gehalten im PAUSED-Preroll (Kap. 31.5), wartet auf `PlayAt`.
    held: bool,
}

impl ActivePipeline {
    /// Gibt die gehaltene Pipeline frei. Mit Zeitpunkt in der Zukunft wird die Basiszeit so
    /// gesetzt, dass das erste Bild/der erste Ton (Laufzeit 0) genau bei `at_tai_ns` (TAI)
    /// gerendert wird — der MXL-Ausgang leitet den Index aus genau dieser Zeit ab.
    fn release(&mut self, at_tai_ns: u64) -> Result<(), String> {
        if !self.held {
            return Ok(());
        }
        let tai_now = omp_mediaio::timebase::tai_now_ns();
        if at_tai_ns > tai_now {
            // Im PAUSED-Zustand ist noch keine Pipeline-Uhr gewählt; ohne Uhr-Anbieter (appsink,
            // Dekoder) ist das beim Wechsel nach PLAYING die Standard-Systemuhr.
            let clock = self.pipeline.clock().unwrap_or_else(|| gst::SystemClock::obtain().upcast());
            let base = clock.time().nseconds() + (at_tai_ns - tai_now);
            self.pipeline.set_start_time(gst::ClockTime::NONE);
            self.pipeline.set_base_time(gst::ClockTime::from_nseconds(base));
        }
        self.pipeline.set_state(gst::State::Playing).map_err(|e| format!("set state playing: {e}"))?;
        self.held = false;
        Ok(())
    }
}

impl ActivePipeline {
    /// S. `omp-mxf-player-direct::ActivePipeline::teardown` — identisches
    /// Muster: EIN `set_state(Null)` reicht, weil hier (anders als
    /// `omp-player`) immer die GANZE Pipeline abgebaut wird, nie nur ein
    /// Zweig neben einem weiterlaufenden zweiten.
    fn teardown(&self) {
        if let Err(e) = self.pipeline.set_state(gst::State::Null) {
            eprintln!("omp-channel-player: Pipeline-Teardown (set_state Null) fehlgeschlagen: {e}");
            return;
        }
        let (result, state, _pending) = self.pipeline.state(gst::ClockTime::from_seconds(3));
        if result.is_err() || state != gst::State::Null {
            eprintln!("omp-channel-player: Pipeline erreichte NULL nicht innerhalb 3s beim Teardown (state={state:?}) — möglicher Ressourcen-Leak");
        }
    }
}

fn query_position_ms(el: &gst::Element) -> Option<i64> {
    el.query_position::<gst::ClockTime>().map(|t| t.mseconds() as i64)
}

fn query_duration_ms(el: &gst::Element) -> Option<i64> {
    el.query_duration::<gst::ClockTime>().map(|t| t.mseconds() as i64)
}

/// Baut den vollständigen Graphen für `item` und fordert EINMAL `Playing`
/// für die gesamte Pipeline an (s. Moduldoku "kein mehrphasiger
/// Preroll-Tanz nötig"). `new_paced` (statt `new`) passt sich derselben
/// Begründung wie bei `omp-mxf-player-direct` an: Datei-Decode-Quellen
/// produzieren nicht von sich aus in Echtzeit.
/// Pad-Probe am Ende des Videozweigs: aus Segment und Zeitstempel die Medienposition (Stream-Zeit) jedes Bildes als Bildnummer.
/// Nach einem Seek (SOM) zeigt sie die echte Position in der Datei; im Halt (Pause) bleibt sie stehen, weil keine Bilder laufen.
fn attach_timecode_probe(tail: &gst::Element, tc_frame: Arc<crate::tc::TcSource>) {
    let Some(pad) = tail.static_pad("src") else { return };
    let segment: Arc<Mutex<Option<gst::FormattedSegment<gst::ClockTime>>>> = Arc::new(Mutex::new(None));
    pad.add_probe(gst::PadProbeType::BUFFER | gst::PadProbeType::EVENT_DOWNSTREAM, move |_, info| {
        match &info.data {
            Some(gst::PadProbeData::Event(ev)) => {
                if let gst::EventView::Segment(seg) = ev.view()
                    && let Ok(s) = seg.segment().clone().downcast::<gst::ClockTime>()
                {
                    *segment.lock().expect("lock poisoned") = Some(s);
                }
            }
            Some(gst::PadProbeData::Buffer(buf)) => {
                if let (Some(pts), Some(seg)) = (buf.pts(), segment.lock().expect("lock poisoned").as_ref())
                    && let Some(st) = seg.to_stream_time(pts)
                {
                    let frame = (st.nseconds() as u128 * framerate().0 as u128 + (framerate().1 as u128 * 500_000_000)) / (framerate().1 as u128 * 1_000_000_000);
                    tc_frame.set(frame as i64);
                    tc_frame.note_pts(pts.nseconds(), frame as i64);
                }
            }
            _ => {}
        }
        gst::PadProbeReturn::Ok
    });
}

fn build(config: &Config, item: &Item, tx: UnboundedSender<Event>, events: std::sync::mpsc::Sender<LoopEvent>, plan_slot: Arc<Mutex<Option<AudioPlan>>>) -> Result<ActivePipeline, String> {
    if let Some(p) = &config.preview {
        p.reset(); // kein Bild des vorigen Items stehen lassen
    }
    config.tc_frame.clear();
    let context = Arc::new(MxlContext::new_synced(&config.domain)?.steady());
    let pipeline = gst::Pipeline::new();
    // Zustand dieser Pipeline für die Node-Diagnose (GET /diag/pipelines, Kap. 72.7)
    {
        let diag_pipeline = pipeline.clone();
        omp_node_sdk::diag::register("main", std::sync::Arc::new(move || omp_mediaio::diag::snapshot(&diag_pipeline)));
    }

    *plan_slot.lock().expect("lock poisoned") = None;
    let dist = Arc::new(Distributor::build(&pipeline, config.audio.clone(), plan_slot)?);
    // Zuordnung: ausdrücklich gewählt, sonst für MXF die frühere Standardwahl.
    let requested_mapping = item.audio_mapping.as_deref().and_then(|id| {
        let m = dist.mapping_named(id);
        if m.is_none() {
            eprintln!("omp-channel-player: Audio-Zuordnung '{id}' unbekannt — Standard");
        }
        m
    });
    let mut mxf_audio = false;

    let mut query_el: Option<gst::Element> = None;
    let mut mxl_video_input: Option<MxlVideoInput> = None;
    let mut mxl_audio_input: Option<MxlAudioInput> = None;

    let (video_tail, audio_tail) = match &item.source {
        ItemSource::TestPattern { pattern, tone_freq } => {
            // Mit `hold` nicht live: Quelle prerollt in PAUSED wie eine Datei und kann auf `playAt` exakt starten.
            let v = if config.audio_only { None } else { Some(build_testpattern_video(&pipeline, pattern, config.width, config.height, !item.timing.hold)?) };
            let a = build_testpattern_audio(&pipeline, *tone_freq, !item.timing.hold)?;
            (v, a)
        }
        ItemSource::File { path } => {
            if config.audio_only && path.to_ascii_lowercase().ends_with(".mxf") {
                return Err("MXF-Dateien werden im Tonbetrieb nicht unterstützt (WAV, FLAC, MP3, AAC, Ogg, …)".to_string());
            }
            if path.to_ascii_lowercase().ends_with(".mxf") {
                let mapping = requested_mapping.clone().or_else(|| dist.mapping_named(audio::DEFAULT_MXF_MAPPING));
                let (demux, v, a) = build_mxf_file(&pipeline, path, config.width, config.height, dist.clone(), mapping, item.aspect)?;
                mxf_audio = true;
                query_el = Some(demux);
                (Some(v), a)
            } else {
                let uri = gst::glib::filename_to_uri(path, None).map_err(|e| format!("filename_to_uri({path}): {e}"))?;
                let (src, v, a) = build_generic_file(&pipeline, uri.as_str(), config.width, config.height, !config.audio_only, item.aspect)?;
                query_el = Some(src);
                (v, a)
            }
        }
        ItemSource::Image { .. } if config.audio_only => return Err("Standbilder gibt es im Tonbetrieb nicht".to_string()),
        ItemSource::Image { path } => {
            let uri = gst::glib::filename_to_uri(path, None).map_err(|e| format!("filename_to_uri({path}): {e}"))?;
            let (_src, v) = build_image_file(&pipeline, uri.as_str(), config.width, config.height)?;
            // Standbild ohne Ton: Stille (kein eigener Audio-Strom im Bild).
            let a = build_testpattern_audio(&pipeline, 0.0, !item.timing.hold)?;
            (Some(v), a)
        }
        ItemSource::Live { video_flow_id, audio_flow_id } => {
            let (v, mv) = match video_flow_id {
                _ if config.audio_only => (None, None),
                Some(flow_id) => {
                    let (tail, input) = build_live_video(&pipeline, context.clone(), flow_id, config.width, config.height)?;
                    (Some(tail), Some(input))
                }
                None => (Some(build_testpattern_video(&pipeline, EMPTY_PATTERN, config.width, config.height, true)?), None),
            };
            let (a, ma) = match audio_flow_id {
                Some(flow_id) => {
                    let (tail, input) = build_live_audio(&pipeline, context.clone(), flow_id)?;
                    (tail, Some(input))
                }
                None => (build_testpattern_audio(&pipeline, EMPTY_TONE_FREQ, true)?, None),
            };
            mxl_video_input = mv;
            mxl_audio_input = ma;
            (v, a)
        }
    };

    if !mxf_audio {
        // Quelle ohne Mehrspur-Container (Live, Testton, Standbild, generische Datei): ein Programmton-Stream.
        // VOR dem Linken konfigurieren: die Matrizen stehen anfangs auf einem Eingangskanal, und ein Zweig mit
        // festen Stereo-Caps (Live, generische Datei) ließe sich sonst nicht mit dem Verteiler verbinden.
        let kind = if matches!(item.source, ItemSource::Live { .. }) { SourceKind::Live } else { SourceKind::File };
        dist.configure(&dist.stereo_program_source(kind), requested_mapping.as_ref());
    }
    audio_tail.link(&dist.input).map_err(|e| format!("link audio to distributor: {e}"))?;

    let (mxl_video_output, video_flowed) = match video_tail.as_ref() {
        None => (None, Arc::new(AtomicBool::new(true))), // Tonbetrieb: kein Bild, nichts abzuwarten
        Some(video_tail) => {
            // Verteiler: MXL-Ausgang und Vorschaubild (320×180, 5 Bilder/s) je mit eigener Warteschlange.
            let writer_tail = match &config.preview {
                Some(broadcaster) => {
                    let tee = gst::ElementFactory::make("tee").build().map_err(|e| format!("tee: {e}"))?;
                    let queue = gst::ElementFactory::make("queue").build().map_err(|e| format!("queue: {e}"))?;
                    pipeline.add_many([&tee, &queue]).map_err(|e| format!("add preview tee: {e}"))?;
                    gst::Element::link_many([video_tail, &tee, &queue]).map_err(|e| format!("link preview tee: {e}"))?;
                    preview::build_mjpeg_branch(&pipeline, &tee, broadcaster, 320, 180, 5, 70)?;
                    queue
                }
                None => video_tail.clone(),
            };
            let out = MxlVideoOutput::new_paced(
                &pipeline,
                &writer_tail,
                context.clone(),
                &config.video_flow_id,
                &config.label,
                config.width,
                config.height,
                framerate().0,
                framerate().1,
                Arc::new(AtomicU64::new(0)),
            )
            .map_err(|e| {
                let _ = pipeline.set_state(gst::State::Null);
                format!("MxlVideoOutput: {e}")
            })?;
            if matches!(item.source, ItemSource::File { .. }) {
                attach_timecode_probe(video_tail, config.tc_frame.clone());
                let tc = config.tc_frame.clone();
                out.set_frame_hook(Box::new(move |index, pts| tc.on_frame(index, pts)));
            }
            out.set_active(true);
            let flowed = out.flowed_handle();
            (Some(out), flowed)
        }
    };

    let mut mxl_audio_outputs = Vec::new();
    for (i, (group, tail)) in config.audio.groups.iter().zip(dist.tails()).enumerate() {
        // Die erste Gruppe behält das bisherige Label ("<Node> Audio"), die übrigen tragen ihren Namen.
        let label = if i == 0 { config.label.clone() } else { format!("{} {}", config.label, group.label) };
        let out = MxlAudioOutput::new_paced(&pipeline, &tail, context.clone(), &group.flow_id, &label, SAMPLE_RATE, group.channels).map_err(|e| {
            let _ = pipeline.set_state(gst::State::Null);
            format!("MxlAudioOutput({}): {e}", group.id)
        })?;
        out.set_active(true);
        mxl_audio_outputs.push(out);
    }
    let audio_flowed = mxl_audio_outputs.first().ok_or("kein Audio-Ausgang (Ausgabeprofil ohne Zielgruppen)")?.flowed_handle();

    let held = item.timing.hold && matches!(item.source, ItemSource::File { .. } | ItemSource::TestPattern { .. } | ItemSource::Image { .. });
    let wants_seek = matches!(item.source, ItemSource::File { .. }) && (item.timing.som_ms.is_some() || item.timing.eom_ms.is_some());
    if held || wants_seek {
        // Erst PAUSED (Preroll: erstes Bild + erster Ton stehen bereit), dann ggf. SOM/EOM-Seek.
        pipeline.set_state(gst::State::Paused).map_err(|e| format!("set state paused: {e}"))?;
        let (result, state, _pending) = pipeline.state(gst::ClockTime::from_seconds(8));
        if result.is_err() || state != gst::State::Paused {
            let _ = pipeline.set_state(gst::State::Null);
            return Err(format!("pipeline erreichte Paused nicht innerhalb 8s (state={state:?})"));
        }
        if wants_seek {
            let start = gst::ClockTime::from_mseconds(item.timing.som_ms.unwrap_or(0));
            let (stop_type, stop) = match item.timing.eom_ms {
                Some(ms) => (gst::SeekType::Set, gst::ClockTime::from_mseconds(ms)),
                None => (gst::SeekType::None, gst::ClockTime::ZERO),
            };
            // Wie `omp-mxf-player-direct::seek_to`: direkt auf dem Demuxer, nicht auf der Pipeline.
            let demux = query_el.as_ref().ok_or("SOM/EOM: kein Demuxer (nur Dateien)")?;
            demux
                .seek(1.0, gst::SeekFlags::FLUSH | gst::SeekFlags::ACCURATE, gst::SeekType::Set, start, stop_type, stop)
                .map_err(|e| format!("SOM/EOM-Seek fehlgeschlagen: {e}"))?;
            let (result, state, _pending) = pipeline.state(gst::ClockTime::from_seconds(8));
            if result.is_err() || state != gst::State::Paused {
                let _ = pipeline.set_state(gst::State::Null);
                return Err(format!("pipeline erreichte Paused nach Seek nicht innerhalb 8s (state={state:?})"));
            }
        }
    }
    if !held {
        pipeline.set_state(gst::State::Playing).map_err(|e| format!("set state playing: {e}"))?;
        let (result, state, _pending) = pipeline.state(gst::ClockTime::from_seconds(8));
        if result.is_err() || state != gst::State::Playing {
            let _ = pipeline.set_state(gst::State::Null);
            return Err(format!("pipeline erreichte Playing nicht innerhalb 8s (state={state:?})"));
        }
    }

    // EOS ist bei `File`-Items erstklassig (Loop-Neuaufbau, s.
    // Moduldoku), bei `TestPattern`/`Live` irrelevant (nie erreicht).
    let bus = pipeline.bus().expect("pipeline has no bus");
    let tx_for_bus = tx.clone();
    std::thread::spawn(move || {
        for msg in bus.iter_timed(gst::ClockTime::NONE) {
            use gst::MessageView;
            match msg.view() {
                MessageView::Error(err) => {
                    let _ = tx_for_bus.send(Event::Error(format!("{} ({:?})", err.error(), err.debug())));
                    let _ = events.send(LoopEvent::CycleDone);
                    return;
                }
                MessageView::Eos(_) => {
                    let _ = events.send(LoopEvent::CycleDone);
                    return;
                }
                _ => {}
            }
        }
    });

    let mxl_video_input_gate = mxl_video_input.as_ref().map(|i| i.gate_stats());
    let mxl_audio_input_gate = mxl_audio_input.as_ref().map(|i| i.gate_stats());
    Ok(ActivePipeline {
        pipeline,
        query_el,
        video_flowed,
        audio_flowed,
        _mxl_video_output: mxl_video_output,
        _mxl_audio_outputs: mxl_audio_outputs,
        gate: (mxl_video_input_gate, mxl_audio_input_gate),
        _mxl_video_input: mxl_video_input,
        _mxl_audio_input: mxl_audio_input,
        held,
    })
}

const TICK: std::time::Duration = std::time::Duration::from_millis(200);

/// Das leere Bild (Leerlauf, nach `stop` und nach dem Ende einer Datei).
pub fn empty_item() -> Item {
    Item {
        label: String::new(),
        source: ItemSource::TestPattern { pattern: EMPTY_PATTERN.to_string(), tone_freq: 0.0 },
        duration_hint_ms: None,
        audio_mapping: None,
        timing: Timing::default(),
        aspect: Default::default(),
    }
}

/// Läuft in einer Endlosschleife, kommandogesteuert (nur `Load`, s.
/// Moduldoku — kein Cue/Take/Seek/Play/Stop wie bei `omp-mxf-player[-
/// direct]`, dieser Node kennt nur "zeig jetzt X"). **Kein Autoplay beim
/// Prozessstart** (gleiches Muster wie `omp-mxf-player-direct`, dort
/// Nutzerfund 2026-09-03): `active` startet `None`, die
/// `PipelineHandle` wird sofort an `ready` gesendet, nicht erst nach dem
/// ersten erfolgreichen Aufbau — der Node registriert sich im Leerlauf,
/// Wiedergabe beginnt erst auf das erste `load()`; bis dahin steht
/// das leere Bild ([`empty_item`]).
pub fn run(config: Config, tx: UnboundedSender<Event>, ready: oneshot::Sender<Result<PipelineHandle, String>>) {
    if let Err(e) = gst::init() {
        let msg = format!("gst init failed: {e}");
        let _ = tx.send(Event::Error(msg.clone()));
        let _ = ready.send(Err(msg));
        return;
    }

    let (event_tx, event_rx) = std::sync::mpsc::channel::<LoopEvent>();
    let shared = Arc::new(Mutex::new(SharedState {
        label: String::new(),
        media_type: "none".to_string(),
        video_flowed: Arc::new(AtomicBool::new(false)),
        audio_flowed: Arc::new(AtomicBool::new(false)),
        gate: (None, None),
    }));
    let position_ms = Arc::new(AtomicI64::new(0));
    let duration_ms = Arc::new(AtomicI64::new(0));
    let audio_plan: Arc<Mutex<Option<AudioPlan>>> = Arc::new(Mutex::new(None));

    let _ = ready.send(Ok(PipelineHandle {
        audio_plan: audio_plan.clone(),
        events: event_tx.clone(),
        shared: shared.clone(),
        position_ms: position_ms.clone(),
        duration_ms: duration_ms.clone(),
    }));

    let mut active: Option<ActivePipeline> = None;
    let mut current_item: Option<Item> = None;
    // Das leere Bild von Anfang an: die Flows gibt es dann schon, und die Mischer verbinden den Kanal, bevor er das erste Mal gebraucht
    // wird — nach dem Neustart eines Players in der Sendung zählt jede Sekunde (Kap. 127).
    let _ = event_tx.send(LoopEvent::Cmd(Command::Load(empty_item(), None)));

    loop {
        match event_rx.recv_timeout(TICK) {
            Ok(LoopEvent::CycleDone) => {
                if let Some(a) = active.take() {
                    a.teardown();
                }
                std::thread::sleep(std::time::Duration::from_millis(500));
                // Kein Endlos-Loop im Playout: Nach dem Dateiende (auch wenn der Kanal längst nicht mehr im
                // Programm ist) geht der Kanal auf das leere Bild, bis die Automation das nächste Item lädt.
                // `OMP_LOOP=1` stellt den alten Loop-Neuaufbau wieder her (Einzelbetrieb ohne Automation).
                if std::env::var("OMP_LOOP").map(|v| v == "1").unwrap_or(false) == false
                    && matches!(current_item.as_ref().map(|i| &i.source), Some(ItemSource::File { .. }))
                {
                    current_item = Some(empty_item());
                    shared.lock().expect("lock poisoned").label = String::new();
                }
                if let Some(item) = current_item.clone() {
                    match build(&config, &item, tx.clone(), event_tx.clone(), audio_plan.clone()) {
                        Ok(p) => {
                            let mut s = shared.lock().expect("lock poisoned");
                            s.video_flowed = p.video_flowed.clone();
                            s.audio_flowed = p.audio_flowed.clone();
                            s.gate = p.gate.clone();
                            drop(s);
                            active = Some(p);
                        }
                        Err(e) => {
                            let _ = tx.send(Event::Error(format!("build failed (loop): {e}")));
                        }
                    }
                }
            }
            Ok(LoopEvent::Cmd(Command::Load(item, ack))) => {
                let t_cmd = std::time::Instant::now();
                if let Some(a) = active.take() {
                    a.teardown();
                }
                position_ms.store(0, Ordering::Relaxed);
                duration_ms.store(item.duration_hint_ms.unwrap_or(0), Ordering::Relaxed);
                let t_load = std::time::Instant::now();
                if std::env::var_os("OMP_LOAD_TIMING").is_some() {
                    eprintln!("omp-channel-player: teardown {} ms", t_cmd.elapsed().as_millis());
                }
                match build(&config, &item, tx.clone(), event_tx.clone(), audio_plan.clone()) {
                    Ok(p) => {
                        let mut s = shared.lock().expect("lock poisoned");
                        s.label = item.label.clone();
                        s.media_type = media_type_str(&item.source).to_string();
                        s.video_flowed = p.video_flowed.clone();
                        s.audio_flowed = p.audio_flowed.clone();
                        s.gate = p.gate.clone();
                        drop(s);
                        if std::env::var_os("OMP_LOAD_TIMING").is_some() {
                            eprintln!("omp-channel-player: load '{}' aufgebaut in {} ms (hold={})", item.label, t_load.elapsed().as_millis(), p.held);
                        }
                        active = Some(p);
                        current_item = Some(item);
                    }
                    Err(e) => {
                        let _ = tx.send(Event::Error(format!("load failed: {e}")));
                        current_item = None;
                    }
                }
                if let Some(ack) = ack {
                    let _ = ack.send(());
                }
            }
            Ok(LoopEvent::Cmd(Command::PlayAt(at))) => {
                if let Some(a) = active.as_mut()
                    && let Err(e) = a.release(at)
                {
                    let _ = tx.send(Event::Error(format!("playAt failed: {e}")));
                }
            }
            Err(std::sync::mpsc::RecvTimeoutError::Timeout) => {}
            Err(std::sync::mpsc::RecvTimeoutError::Disconnected) => return,
        }

        if let Some(a) = &active
            && let Some(el) = &a.query_el
        {
            if let Some(pos) = query_position_ms(el) {
                position_ms.store(pos, Ordering::Relaxed);
            }
            if let Some(dur) = query_duration_ms(el)
                && dur > 0
            {
                duration_ms.store(dur, Ordering::Relaxed);
            }
        }
    }
}

#[cfg(test)]
mod aspect_tests {
    use super::*;
    use gst::prelude::*;

    /// Ein 4:3-Bild (720x576, anamorphe Bildpunkte 16:15) durch die Skalierstufe nach 320x180; Helligkeit am linken Rand
    /// und in der Mitte der mittleren Zeile.
    fn run(aspect: Aspect) -> (u8, u8) {
        gst::init().unwrap();
        let p = gst::Pipeline::new();
        let src = gst::ElementFactory::make("videotestsrc").property("num-buffers", 1i32).property_from_str("pattern", "white").build().unwrap();
        let input = gst::ElementFactory::make("capsfilter")
            .property("caps", gst::Caps::builder("video/x-raw").field("format", "GRAY8").field("width", 720i32).field("height", 576i32).field("pixel-aspect-ratio", gst::Fraction::new(16, 15)).build())
            .build()
            .unwrap();
        p.add_many([&src, &input]).unwrap();
        let (first, last) = build_scaler(&p, 320, 180, aspect).unwrap();
        let mut caps = video_caps(320, 180);
        caps.make_mut().set("format", "GRAY8");
        let out = gst::ElementFactory::make("capsfilter").property("caps", caps).build().unwrap();
        let sink = gst::ElementFactory::make("appsink").property("sync", false).build().unwrap();
        p.add_many([&out, &sink]).unwrap();
        gst::Element::link_many([&src, &input, &first]).unwrap();
        gst::Element::link_many([&last, &out, &sink]).unwrap();
        p.set_state(gst::State::Playing).unwrap();
        let sample: gst::Sample = sink.emit_by_name::<Option<gst::Sample>>("pull-sample", &[]).expect("sample");
        let map = sample.buffer().unwrap().map_readable().unwrap();
        let row = 90 * 320;
        let out = (map[row + 2], map[row + 160]);
        let _ = p.set_state(gst::State::Null);
        out
    }

    #[test]
    fn four_by_three_is_pillarboxed_stretched_or_zoomed() {
        let (edge, mid) = run(Aspect::Fit);
        assert!(edge < 40 && mid > 200, "Balken links: {edge}/{mid}");
        for a in [Aspect::Stretch, Aspect::Zoom] {
            let (edge, mid) = run(a);
            assert!(edge > 200 && mid > 200, "{a:?}: {edge}/{mid}");
        }
        assert_eq!((Aspect::parse(""), Aspect::parse("zoom"), Aspect::parse("x")), (Some(Aspect::Fit), Some(Aspect::Zoom), None));
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn media_type_str_distinguishes_mxf_from_generic_file() {
        assert_eq!(media_type_str(&ItemSource::TestPattern { pattern: "smpte".to_string(), tone_freq: 0.0 }), "pattern");
        assert_eq!(media_type_str(&ItemSource::File { path: "/media/clip.MXF".to_string() }), "mxf");
        assert_eq!(media_type_str(&ItemSource::File { path: "/media/clip.mp4".to_string() }), "file");
        // Bild wird nie an der Endung erkannt, sondern ausdrücklich gewählt.
        assert_eq!(media_type_str(&ItemSource::Image { path: "/media/still.jpg".to_string() }), "image");
        assert_eq!(media_type_str(&ItemSource::File { path: "/media/still.jpg".to_string() }), "file");
        assert_eq!(media_type_str(&ItemSource::Live { video_flow_id: None, audio_flow_id: None }), "live");
    }
}
