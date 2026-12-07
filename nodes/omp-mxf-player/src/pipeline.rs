//! GStreamer-Pipeline von `omp-mxf-player` — A/B-Slot-Cue/Take-Architektur
//! 1:1 von `omp-player` übernommen (`omp-player/src/pipeline.rs`s
//! Moduldoku gilt inhaltlich genauso: zwei feste `input-selector`-Sink-
//! Pads pro Ausgang, `cue()` baut nur den Zweig hinter dem nicht-on-air
//! Pad neu, `take()` schaltet ausschließlich `active-pad` um), hier auf
//! MEHRERE gleichzeitig aktive Audio-Ausgänge verallgemeinert: statt
//! einem `input-selector` für Video + einem für Audio gibt es einen für
//! Video + einen JE PROGRAMMGRUPPE (`Config::groups`, laufzeit-geladen —
//! standardmäßig 5: Programmton/Hörfilm-AD/Originalton/Dolby E/5.1
//! diskret, s. `presets.rs`/`orchestrator_settings.rs`).
//!
//! **Warum kein `uridecodebin`:** `omp-player`s Datei-Zweig nutzt
//! `uridecodebin(expose-all-streams=false)` — liefert genau EINEN
//! Audio-Pad. Reale MXF-Dateien aus dem Rundfunk-Umfeld tragen die 8
//! Tonspuren aber als 8 SEPARATE MONO-Essenzspuren (`ffprobe` gegen
//! `/home/infantilo/PIPELINE CONTROLLER/media/ET270438.mxf` live
//! verifiziert: 8× `pcm_s24le, channels=1`), die alle gleichzeitig
//! gebraucht werden. Dieser Node nutzt daher `filesrc ! mxfdemux`
//! direkt: `mxfdemux`s Src-Pad-Template `track_%u` liefert PCM-Audio
//! bereits als `audio/x-raw` (kein Zusatz-Decoder nötig), nur die
//! Videospur läuft zusätzlich durch `decodebin` (Codec generisch,
//! automatisch — MPEG-2 heute, XAVC-100/300 künftig ohne Code-Änderung,
//! solange der passende GStreamer-Decoder installiert ist).
//!
//! **Track-Zuordnung**: `mxfdemux`s dynamische `pad-added`-Signale
//! liefern die Audiospuren in unbestimmter Reihenfolge relativ
//! zueinander — deshalb werden sie erst gesammelt (Track-Nummer aus dem
//! Pad-Namen `track_<N>` geparst) und erst bei `no-more-pads`
//! (Standard-GStreamer-Demuxer-Signal: "alle Pads für diese
//! Streamkonfiguration liegen jetzt vor") aufsteigend sortiert als
//! Tonspur 1..N interpretiert — robust auch für Dateien mit weniger als
//! 8 Spuren (ältere/kleinere Files): `presets::matrix_for` überspringt
//! Routes auf nicht existierende Spuren statt zu fehlern.
//!
//! **Kein Element trägt einen festen `.name(...)`** außer den EINMALIGEN
//! Pipeline-weiten iseln (`video_isel`, `isel_<group>`) — alle
//! transienten Pro-Slot-/Pro-Cue-Elemente (mxfdemux, decodebin,
//! interleave, tee, audiomixmatrix, …) bleiben unbenannt (GStreamer
//! vergibt automatisch eindeutige Namen). Grund: `omp-mediaio::mxl::
//! MxlAudioOutput`s eigener Kommentar dokumentiert einen live gefundenen
//! Bug — zwei Instanzen mit demselben festen Namen in derselben Pipeline
//! lassen `pipeline.add()` bei der zweiten mit "Failed to add element"
//! scheitern. Dieser Node hat davon fünf (`MxlAudioOutput` je Gruppe)
//! plus potenziell zwei Slots mit jeweils eigenem `audiomixmatrix` je
//! Gruppe gleichzeitig in der Pipeline — dieselbe Kollisionsklasse, hier
//! konsequent vermieden.

use std::collections::HashMap;
use std::sync::atomic::{AtomicBool, AtomicI64, AtomicU64, AtomicU8, Ordering};
use std::sync::mpsc::{Receiver, Sender};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use gst::prelude::*;
use gstreamer as gst;
use omp_mediaio::Output;
use omp_mediaio::mxl::{MxlAudioOutput, MxlContext, MxlVideoOutput};
use tokio::sync::mpsc::UnboundedSender;
use tokio::sync::oneshot;

use crate::presets;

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

const EMPTY_PATTERN: &str = "black";

pub struct Config {
    pub domain: String,
    pub video_flow_id: String,
    /// Reihenfolge == `groups`.
    pub group_flow_ids: Vec<String>,
    /// Vom Orchestrator geladen oder `presets::default_settings()`-
    /// Fallback (main.rs) — nicht mehr `presets::GROUPS` (Nutzerwunsch
    /// 2026-08-06, s. presets.rs-Moduldoku).
    pub groups: Vec<presets::ProgramGroup>,
    pub presets: Vec<presets::AudioPreset>,
    /// Gemeinsames Audio-Dokument: die Matrizen je Gruppe löst `omp_audio_rules::resolve` auf.
    pub audio: Arc<omp_audio_rules::AudioSettings>,
    pub label: String,
    pub width: u32,
    pub height: u32,
}

#[derive(Clone, Debug)]
pub enum ItemSource {
    /// Leerer/schwarzer+stiller Default (frisch gebauter, noch nicht
    /// gecuter Slot) — s. `omp-player::pipeline`-Vorbild.
    TestPattern,
    Mxf { path: String, preset_id: String },
}

#[derive(Clone, Copy, PartialEq, Eq, Debug, Hash)]
pub enum Slot {
    A,
    B,
}

impl Slot {
    pub fn other(self) -> Slot {
        match self {
            Slot::A => Slot::B,
            Slot::B => Slot::A,
        }
    }

    fn pad_index(self) -> u32 {
        match self {
            Slot::A => 0,
            Slot::B => 1,
        }
    }

    fn code(self) -> u8 {
        match self {
            Slot::A => 0,
            Slot::B => 1,
        }
    }
}

enum Command {
    LoadSlot { slot: Slot, source: ItemSource },
    SetActive(Slot),
    /// Jog/Shuttle/Seek (Nutzerauftrag 2026-08-21) — wirken immer auf den
    /// aktuell On-Air-Zweig (`ActivePipeline::onair_slot`), nicht auf
    /// einen explizit übergebenen Slot: ein Bedienpult scrubbt das
    /// laufende Programm, nicht einen im Hintergrund gecuten Zweig.
    /// `Seek`: absolute Zielposition in ms. `Step`: relative Framezahl
    /// (±, Jog). `SetRate`: Shuttle-Geschwindigkeit — bewusst NICHT als
    /// echter GStreamer-Segment-Rate-Seek umgesetzt (Rückwärts-Decoding
    /// ist bei `mxfdemux`/MPEG-2-Software-Decodern kein verlässlich
    /// unterstützter Pfad, s. `run()`s Shuttle-Tick-Kommentar) — stattdessen
    /// per getakteten Einzel-Seeks simuliert, die immer vorwärts mit
    /// Rate 1.0 decodieren.
    Seek(i64),
    Step(i64),
    SetRate(f64),
}

pub enum Event {
    Error(String),
}

#[derive(Clone)]
pub struct PipelineHandle {
    commands: Sender<Command>,
    video_flowed: Arc<AtomicBool>,
    group_flowed: Vec<Arc<AtomicBool>>,
    position_ms: Arc<AtomicI64>,
    rate_milli: Arc<AtomicI64>,
}

impl PipelineHandle {
    pub fn load_slot(&self, slot: Slot, source: ItemSource) {
        let _ = self.commands.send(Command::LoadSlot { slot, source });
    }

    pub fn set_active(&self, slot: Slot) {
        let _ = self.commands.send(Command::SetActive(slot));
    }

    /// Absoluter Sprung zur Zielposition (ms) im On-Air-Zweig.
    pub fn seek(&self, position_ms: i64) {
        let _ = self.commands.send(Command::Seek(position_ms));
    }

    /// Jog: relativer Sprung um `frames` Bilder (± = rückwärts/vorwärts)
    /// gegenüber der aktuellen Position.
    pub fn step(&self, frames: i64) {
        let _ = self.commands.send(Command::Step(frames));
    }

    /// Shuttle: Such-Geschwindigkeit als Vielfaches der Normalgeschwindigkeit
    /// (negativ = rückwärts, `1.0` = normale Wiedergabe). `0.0` kehrt zur
    /// normalen Vorwärtswiedergabe zurück (kein echtes Anhalten/Standbild —
    /// s. `Command::SetRate`-Doku).
    pub fn set_rate(&self, rate: f64) {
        let _ = self.commands.send(Command::SetRate(rate));
    }

    /// Aktuelle Position im On-Air-Zweig in ms — echte Pipeline-Position
    /// (`query_position`), keine Wanduhr mehr (Bugfix 2026-08-21: die
    /// bisherige `Instant::now() - onair_since`-Berechnung in `main.rs`
    /// lief nach jedem Seek/Shuttle sofort auseinander).
    pub fn position_ms(&self) -> i64 {
        self.position_ms.load(Ordering::Relaxed)
    }

    /// Aktuelle Shuttle-Rate (s. `set_rate`).
    pub fn rate(&self) -> f64 {
        self.rate_milli.load(Ordering::Relaxed) as f64 / 1000.0
    }

    /// "media-ready" (ARCHITECTURE.md §5 Punkt 6): Video- UND alle
    /// Gruppen-Ausgänge müssen jeweils mindestens einmal geflossen sein.
    pub fn media_ready(&self) -> bool {
        self.video_flowed.load(Ordering::Relaxed)
            && self.group_flowed.iter().all(|f| f.load(Ordering::Relaxed))
    }
}

fn video_caps(width: u32, height: u32) -> gst::Caps {
    gst::Caps::builder("video/x-raw")
        .field("width", width as i32)
        .field("height", height as i32)
        .field(
            "framerate",
            gst::Fraction::new(framerate().0 as i32, framerate().1 as i32),
        )
        .build()
}

fn group_audio_caps(channels: u32) -> gst::Caps {
    gst::Caps::builder("audio/x-raw")
        .field("format", "F32LE")
        .field("rate", SAMPLE_RATE as i32)
        .field("channels", channels as i32)
        .field("layout", "interleaved")
        .build()
}

/// Konvertiert eine Zeilen-Matrix (Ausgabekanal → Eingabekanal-
/// Koeffizienten, s. `presets::matrix_for`) in GStreamers eigenes
/// `GstValueArray-of-GstValueArray`-Property-Format (`gst::Array` von
/// `gst::Array`, s. `gst-inspect-1.0 audiomixmatrix`).
fn matrix_to_gst_array(matrix: &[Vec<f64>]) -> gst::Array {
    gst::Array::new(matrix.iter().map(|row| gst::Array::new(row.iter().copied())))
}

/// Ein Terminal-Zweig: eine Elementkette, deren letztes Element per
/// `src`-Pad an einen FESTEN isel-Sink-Pad gelinkt ist. `sink_pad` ist der
/// isel-seitige Pad (bleibt über `replace_slot`-Zyklen hinweg bestehen),
/// `tail_src_pad` der zugehörige Quell-Pad auf der anderen Seite (fürs
/// saubere `unlink()` bei `teardown_branch` — Reihenfolge Unlink-vs-
/// State-Null ist kritisch, s. `omp-player::pipeline::teardown_branch`s
/// ausführliche Doku dazu, hier identisch übernommen).
struct Terminal {
    sink_pad: gst::Pad,
    tail_src_pad: gst::Pad,
}

/// Ein Slot-Zweig: alle für DIESEN Slot bei `cue()` neu angelegten
/// Elemente (Video-Decodekette + gesamte Audio-Demux-/Routing-Kette),
/// plus die Terminals, in die er mündet (Video + je Gruppe eines).
/// `elements` ist `Arc<Mutex<…>>` statt eines schlichten `Vec`, weil
/// `build_mxf_branch`s `no-more-pads`-Handler (läuft asynchron, NACH
/// Rückgabe des `Branch`, s. dortige Doku) selbst noch pro Tonspur ein
/// `queue`-Element nachträgt (Deadlock-Fix, s. dort) — dieser geteilte
/// Speicher ist die einzige Stelle, an der `teardown_branch` diese
/// nachträglich entstandenen Elemente wiederfindet.
struct Branch {
    elements: Arc<Mutex<Vec<gst::Element>>>,
    video: Terminal,
    /// Reihenfolge == die `groups`-Liste, mit der dieser Branch gebaut wurde.
    groups: Vec<Terminal>,
    /// `mxfdemux`-Element dieses Zweigs (Jog/Shuttle/Seek, Nutzerauftrag
    /// 2026-08-21) — `None` beim "schwarz/stumm"-Leerlaufzweig
    /// (`build_empty_branch`, kein Datei-Decode, nichts zu seeken).
    /// `seek()` auf `demux` statt auf die gesamte `pipeline` gerufen:
    /// betrifft dadurch garantiert nur DIESEN Zweig, nicht den parallel
    /// im anderen Slot laufenden (s. `build()`-Moduldoku zum
    /// A/B-Slot-Modell — beide Zweige laufen unabhängig durch dieselbe
    /// `pipeline`, ein `pipeline`-weiter Seek würde fälschlich beide treffen).
    demux: Option<gst::Element>,
    /// `interleave`-Element dieses Zweigs (Nachtrag 157, 2026-08-21) —
    /// `None` beim Leerlaufzweig. Einziger Zweck: `teardown_branch` kann
    /// vor jedem Element-Stop per Pad-Probe auf DESSEN Src-Pad
    /// nachweislich abwarten, dass `interleave`s `GstCollectPads` alle
    /// 8 Tonspuren wirklich vollständig eingesammelt hat — s. dortige
    /// Doku für den Deadlock, den das sonst verursacht.
    interleave: Option<gst::Element>,
    /// Woraus dieser Zweig gebaut wurde (Nachtrag 159, 2026-08-21) —
    /// einziger Zweck: `maybe_revive_onair_branch` kann denselben Zweig
    /// 1:1 neu aufbauen, wenn `mxfdemux`s Pull-Task nach echtem EOS
    /// bereits gestoppt hat und ein Seek/Jog ihn deshalb nicht mehr
    /// erreicht (s. docs/decisions.md Nachtrag 158 — ein reiner
    /// `PAUSED`→`PLAYING`-Zyklus reicht bei `mxfdemux` dafür
    /// nachweislich NICHT aus).
    source: ItemSource,
}

/// Bringt `el` auf `GST_STATE_NULL` und wartet auf den TATSÄCHLICHEN
/// Abschluss des Übergangs, statt das Ergebnis von `set_state()` zu
/// verwerfen. Live gefunden (2026-08-06, exakt dieselbe Bug-Klasse wie
/// der PIPELINE-CONTROLLER-`gst-kit`-Fund derselben Sitzung, s.
/// docs/decisions.md Nachtrag 119): `set_state(Null)` kann `Async`
/// liefern — der Übergang läuft dann im Hintergrund weiter, u. a. weil
/// `mxfdemux`s interne Streaming-Schleife (Moduldoku oben) noch
/// beendet werden muss. Der bisherige Code (`let _ =
/// el.set_state(Null)`) wertete das nie aus und entfernte das Element
/// sofort aus der Pipeline (`pipeline.remove()`, vormals direkt im
/// Anschluss) — bei einer noch laufenden Streaming-Schleife blieb
/// deren Thread dabei orphaned zurück (spinnt weiter, versucht in eine
/// entfernte/ungelinkte Pipeline zu schreiben). Reproduzierbar live
/// beobachtet: zweiter `cue()`/`take()`-Zyklus auf derselben Instanz
/// ließ `node`-Prozess-CPU auf 500-700% springen UND den neu gebauten
/// Branch komplett ohne fließende Daten stehen (`mxl-info`s "Head
/// index" blieb über mehrere Sekunden exakt konstant, während der
/// ERSTE Zyklus auf einer frisch gestarteten Instanz denselben Wert
/// nachweislich kontinuierlich vorantrieb) — der Leak vom ersten Zyklus
/// (dessen Branch nur den harmlosen `videotestsrc`/`audiotestsrc`-
/// Leerlauf-Zweig betraf, keine komplexe Streaming-Schleife) fiel dabei
/// noch nicht auf, der zweite (echter `mxfdemux`) schon.
fn stop_element_and_wait(el: &gst::Element) {
    let confirmed = match el.set_state(gst::State::Null) {
        Ok(gst::StateChangeSuccess::Success) => true,
        _ => el.state(gst::ClockTime::from_mseconds(500)).0.is_ok(),
    };
    if confirmed {
        return;
    }
    // Erster Versuch nicht innerhalb 500ms bestätigt — derselbe bereits
    // angestoßene Übergang läuft weiter (kein erneuter set_state()
    // nötig), nur mit deutlich längerem Timeout erneut abgefragt.
    if el.state(gst::ClockTime::from_seconds(3)).0.is_err() {
        eprintln!(
            "omp-mxf-player: {} erreichte GST_STATE_NULL nicht innerhalb ~3.5s — möglicher Thread-/Ressourcen-Leak",
            el.name()
        );
    }
}

/// Vier kleine Phasen-Helfer statt einer monolithischen Funktion
/// (Nachtrag 160, 2026-08-21) — `build_mxf_branch` muss zwischen dem
/// Anfordern und dem Bestätigen von PAUSED noch auf `mxfdemux`s
/// `no-more-pads` warten (die per-Tonspur-Queues entstehen erst darin,
/// s. dortige Doku), eine einzelne Rundum-Funktion könnte diesen
/// Zwischenschritt nicht abbilden.
///
/// Übersetzung des in PIPELINE CONTROLLERs `lib/PlayerPipeline.js::
/// _tryPipeline` bewährten Musters (dort: EIN `pause()` auf die ganze
/// eigene, isolierte Pipeline, danach blockierend auf die Bus-Nachricht
/// `async-done` warten — explizit NICHT auf `stream-start`/`new-clock`,
/// die dort nachweislich zu früh feuern) auf unser Modell einer
/// dauerhaft laufenden, von beiden A/B-Slots gemeinsam genutzten
/// Pipeline: die kann nicht als Ganzes pausiert werden (der jeweils
/// andere Slot kann gerade on air sein), also wird hier PRO ELEMENT
/// `set_state(Paused)` angefordert statt `sync_state_with_parent()` (das
/// würde direkt Richtung PLAYING zielen, weil die GEMEINSAME Pipeline
/// durchgehend läuft) — und zwar für ALLE Elemente in einem einzigen,
/// nicht-wartenden Durchlauf, genau wie `GstBin` es intern für seine
/// Kinder tut, wenn man `set_state()` auf die ganze Bin ruft. Erst
/// NACHDEM alle angefordert sind, wird auf die tatsächliche Bestätigung
/// jedes einzelnen gewartet (`confirm_branch_state`).
///
/// Sequenzielles Anfordern+Bestätigen (wie das alte
/// `start_element_and_wait` es pro Element tat) würde hier deadlocken:
/// das zuerst angefragte Element (z. B. ein Downstream-`queue`) käme nie
/// auf bestätigtes PAUSED, weil der Produzent (`filesrc`/`demux`) noch
/// gar nicht angefragt wäre und deshalb keine Daten liefert — ein Sink
/// erreicht bestätigtes PAUSED erst, sobald er tatsächlich einen ersten
/// Puffer geprerollt hat.
fn request_branch_paused(elements: &[gst::Element]) -> Result<(), String> {
    for el in elements {
        // `set_locked_state(false)` GENAU HIER, unmittelbar vor unserem
        // eigenen `set_state(Paused)` (Root-Cause-Fix 2026-09-03, live
        // gefunden bei einem zweiten `cue()` auf denselben Node, s.
        // docs/decisions.md Nachtrag 165 Zweitfund): jedes Element dieses
        // Zweigs wurde beim `build_mxf_branch`-eigenen `pipeline.add()`
        // per `set_locked_state(true)` VOR `GstBin`s automatischer
        // Zustands-Promotion abgeschirmt (die Kinder sonst sofort Richtung
        // des durchgehend PLAYING laufenden `pipeline`-Zustands schiebt,
        // BEVOR wir überhaupt hier ankommen — unter Last, z. B. während
        // ein anderer Slot bereits aktiv decodiert, reproduzierbar
        // GEWONNEN von `GstBin`, sichtbar als "Element meldet nach dem
        // Warten Zustand Playing statt Paused"). Erst hier, direkt vor
        // unserem eigenen expliziten `Paused`-Request, wird die Sperre
        // wieder aufgehoben — `GstBin` bekommt so NIE eine Gelegenheit,
        // dazwischenzufunken.
        el.set_locked_state(false);
        el.set_state(gst::State::Paused)
            .map_err(|e| format!("set Paused ({}): {e}", el.name()))?;
    }
    Ok(())
}

/// S. `request_branch_paused`-Doku. Bestätigt für jedes Element in
/// `elements` den tatsächlichen Abschluss des zuvor angeforderten
/// Übergangs nach `target` (nicht nur "kein Fehler", sondern auch den
/// TATSÄCHLICH erreichten Zustand, s. Nachtrag-160-Analyse: `async=false`
/// hätte hier fälschlich sofort "fertig" melden können, ohne wirklich
/// geprerollt zu haben — betrifft diesen Appsink nicht mehr, s.
/// `mxl::MxlVideoOutput::new_paced`, ist aber der Grund, warum hier
/// explizit auf `target` statt nur auf Erfolg geprüft wird).
fn confirm_branch_state(elements: &[gst::Element], target: gst::State, timeout: gst::ClockTime) -> Result<(), String> {
    for el in elements {
        let (result, state, _pending) = el.state(timeout);
        result.map_err(|e| format!("{} erreichte {target:?} nicht: {e}", el.name()))?;
        if state != target {
            return Err(format!("{} meldet nach dem Warten Zustand {state:?} statt {target:?}", el.name()));
        }
    }
    Ok(())
}

/// S. `request_branch_paused`-Doku — Playing-Gegenstück. Anders als die
/// Paused-Phase per `sync_state_with_parent()` (nicht `set_state(Playing)`):
/// das berechnet korrekt die Basiszeit für den Einstieg in die bereits
/// laufende, gemeinsam genutzte Pipeline (genau der dafür vorgesehene
/// Zweck von `sync_state_with_parent()` bei einem bereits geprerollten
/// Element, s. GStreamer-Doku zu dynamisch hinzugefügten Elementen).
fn request_branch_playing(elements: &[gst::Element]) -> Result<(), String> {
    for el in elements {
        el.sync_state_with_parent()
            .map_err(|e| format!("sync to Playing ({}): {e}", el.name()))?;
    }
    Ok(())
}

fn remove_elements(pipeline: &gst::Pipeline, elements: &[gst::Element]) {
    for el in elements {
        let _ = pipeline.remove(el);
    }
}

/// Baut den "schwarz/stumm"-Default-Zweig eines frisch angelegten oder
/// gerade zurückgesetzten Slots — `videotestsrc(black)` + je Gruppe
/// `audiotestsrc(silence)`, direkt analog `omp-player::pipeline::
/// build_video_branch`/`build_audio_branch`.
fn build_empty_branch(
    pipeline: &gst::Pipeline,
    video_pad: gst::Pad,
    group_pads: Vec<gst::Pad>,
    groups: &[presets::ProgramGroup],
    width: u32,
    height: u32,
) -> Result<Branch, String> {
    let mut elements = Vec::new();

    // CPU (Befund 2026-10-02): ein MXF-Player ohne Clip brauchte ~78 % eines
    // Kerns; ein Teil davon war, dass JEDER der zwei Slots dauerhaft ein
    // 1080p-Schwarzbild neu erzeugte (`videotestsrc`, ~10 % je Slot). Jetzt
    // wird EIN schwarzes Bild einmal erzeugt (`videotestsrc num-buffers=1`)
    // und `imagefreeze is-live=true` wiederholt es in Echtzeit — dieselbe
    // Pufferreferenz, nur neue Zeitstempel (gemessen 10 % → ~1,5 %). Das
    // Format wird auf v210 festgelegt (= das Ausgabeformat des Players, die
    // Kette dahinter bleibt Durchreicher). Ohne `imagefreeze` (Plugin fehlt)
    // der bisherige Live-`videotestsrc`.
    let (vsrc, vfreeze) = match gst::ElementFactory::make("imagefreeze").property("is-live", true).build() {
        Ok(freeze) => {
            let src = gst::ElementFactory::make("videotestsrc")
                .property("num-buffers", 1i32)
                .build()
                .map_err(|e| format!("videotestsrc: {e}"))?;
            src.set_property_from_str("pattern", EMPTY_PATTERN);
            (src, Some(freeze))
        }
        Err(_) => {
            let src = gst::ElementFactory::make("videotestsrc")
                .property("is-live", true)
                .build()
                .map_err(|e| format!("videotestsrc: {e}"))?;
            src.set_property_from_str("pattern", EMPTY_PATTERN);
            (src, None)
        }
    };
    let vfmt = gst::ElementFactory::make("capsfilter")
        .property(
            "caps",
            gst::Caps::builder("video/x-raw")
                .field("format", "v210")
                .field("width", width as i32)
                .field("height", height as i32)
                .build(),
        )
        .build()
        .map_err(|e| format!("capsfilter(empty video format): {e}"))?;
    let vconvert = gst::ElementFactory::make("videoconvert").build().map_err(|e| format!("videoconvert: {e}"))?;
    let vscale = gst::ElementFactory::make("videoscale").build().map_err(|e| format!("videoscale: {e}"))?;
    let vrate = gst::ElementFactory::make("videorate").build().map_err(|e| format!("videorate: {e}"))?;
    let vcaps = gst::ElementFactory::make("capsfilter")
        .property("caps", video_caps(width, height))
        .build()
        .map_err(|e| format!("capsfilter(video): {e}"))?;
    pipeline
        .add(&vsrc)
        .and_then(|()| pipeline.add(&vfmt))
        .and_then(|()| pipeline.add(&vconvert))
        .and_then(|()| pipeline.add(&vscale))
        .and_then(|()| pipeline.add(&vrate))
        .and_then(|()| pipeline.add(&vcaps))
        .map_err(|e| format!("add empty video branch: {e}"))?;
    if let Some(freeze) = &vfreeze {
        pipeline.add(freeze).map_err(|e| format!("add imagefreeze: {e}"))?;
        gst::Element::link_many([&vsrc, &vfmt, freeze, &vconvert, &vscale, &vrate, &vcaps])
            .map_err(|e| format!("link empty video branch: {e}"))?;
    } else {
        gst::Element::link_many([&vsrc, &vfmt, &vconvert, &vscale, &vrate, &vcaps])
            .map_err(|e| format!("link empty video branch: {e}"))?;
    }
    let video_tail_pad = vcaps.static_pad("src").ok_or("empty video branch: no src pad")?;
    video_tail_pad
        .link(&video_pad)
        .map_err(|e| format!("link empty video branch to isel: {e}"))?;
    elements.extend([vsrc, vfmt]);
    elements.extend(vfreeze);
    elements.extend([vconvert, vscale, vrate, vcaps]);

    let mut group_terminals = Vec::with_capacity(group_pads.len());
    for (group, pad) in groups.iter().zip(group_pads.into_iter()) {
        let asrc = gst::ElementFactory::make("audiotestsrc")
            .property("is-live", true)
            .property("volume", 0.0)
            .build()
            .map_err(|e| format!("audiotestsrc({}): {e}", group.id))?;
        asrc.set_property_from_str("wave", "silence");
        let acaps = gst::ElementFactory::make("capsfilter")
            .property("caps", group_audio_caps(group.channels))
            .build()
            .map_err(|e| format!("capsfilter(audio {}): {e}", group.id))?;
        pipeline
            .add(&asrc)
            .and_then(|()| pipeline.add(&acaps))
            .map_err(|e| format!("add empty audio branch ({}): {e}", group.id))?;
        gst::Element::link(&asrc, &acaps).map_err(|e| format!("link empty audio branch ({}): {e}", group.id))?;
        let tail_pad = acaps
            .static_pad("src")
            .ok_or_else(|| format!("empty audio branch ({}): no src pad", group.id))?;
        tail_pad
            .link(&pad)
            .map_err(|e| format!("link empty audio branch ({}) to isel: {e}", group.id))?;
        elements.extend([asrc, acaps]);
        group_terminals.push(Terminal { sink_pad: pad, tail_src_pad: tail_pad });
    }

    // SENKE → QUELLE (Lehre aus dem Audiomischer, 2026-10-01): wird der Zweig in
    // eine laufende Pipeline eingehängt, darf die Quelle erst starten, wenn alles
    // hinter ihr läuft — sonst pusht sie in noch nicht laufende Elemente, geht in
    // FLUSHING und pausiert still und dauerhaft. Für den Einmal-Schwarzbild-
    // Zweig (ein einziger Puffer) ist das zwingend: ein verlorener Puffer hieße
    // dauerhaft kein Bild.
    for el in elements.iter().rev() {
        el.sync_state_with_parent()
            .map_err(|e| format!("sync_state_with_parent (empty branch): {e}"))?;
    }

    Ok(Branch {
        elements: Arc::new(Mutex::new(elements)),
        video: Terminal { sink_pad: video_pad, tail_src_pad: video_tail_pad },
        groups: group_terminals,
        demux: None,
        interleave: None,
        source: ItemSource::TestPattern,
    })
}

/// Gemeinsamer Zustand zwischen `mxfdemux`s `pad-added`-Callback (läuft
/// auf GStreamers Streaming-Thread) und dem `no-more-pads`-Callback, der
/// die gesammelten Audiospuren tatsächlich verlinkt — s. Moduldoku zur
/// Track-Sammel-Strategie.
struct PendingAudio {
    pads: Vec<(u32, gst::Pad)>,
}

/// Baut den Wiedergabe-Zweig eines MXF-Items: `filesrc ! mxfdemux`,
/// Video über `decodebin` (Codec generisch), Audio über
/// `interleave ! audioconvert ! tee` mit je Gruppe einem
/// `audiomixmatrix` (Koeffizienten aus `preset`, s. `presets::
/// matrix_for`). Track-Zuordnung erst bei `no-more-pads` (Moduldoku).
fn build_mxf_branch(
    pipeline: &gst::Pipeline,
    video_pad: gst::Pad,
    group_pads: Vec<gst::Pad>,
    groups: &[presets::ProgramGroup],
    path: &str,
    preset: &presets::AudioPreset,
    audio: Arc<omp_audio_rules::AudioSettings>,
    width: u32,
    height: u32,
) -> Result<Branch, String> {
    let filesrc = gst::ElementFactory::make("filesrc")
        .property("location", path)
        .build()
        .map_err(|e| format!("filesrc: {e}"))?;
    let demux = gst::ElementFactory::make("mxfdemux").build().map_err(|e| format!("mxfdemux: {e}"))?;
    // `set_locked_state(true)` VOR jedem `pipeline.add()` (Root-Cause-Fix
    // 2026-09-03, s. `request_branch_paused`-Doku für die volle
    // Begründung): verhindert, dass `GstBin` diesen Element schon beim
    // `add()` selbst Richtung PLAYING promoviert, BEVOR der explizite
    // Preroll unten überhaupt anfängt.
    for el in [&filesrc, &demux] {
        el.set_locked_state(true);
    }
    pipeline
        .add(&filesrc)
        .and_then(|()| pipeline.add(&demux))
        .map_err(|e| format!("add filesrc/mxfdemux: {e}"))?;
    gst::Element::link(&filesrc, &demux).map_err(|e| format!("link filesrc to mxfdemux: {e}"))?;

    // Video-Kette: decodebin (Codec generisch) → Konform-Kette → video_pad.
    // Queue vor dem Decoder: Dekodieren läuft in einem eigenen Thread statt im Streaming-Thread von mxfdemux
    // (1080i MPEG-2 50 Mbit schaffte ein Kern allein nicht in Echtzeit, s. omp-channel-player).
    let dqueue = gst::ElementFactory::make("queue").build().map_err(|e| format!("queue(decode): {e}"))?;
    let decodebin = gst::ElementFactory::make("decodebin").build().map_err(|e| format!("decodebin: {e}"))?;
    let vconvert = gst::ElementFactory::make("videoconvert").property("n-threads", 4u32).build().map_err(|e| format!("videoconvert: {e}"))?;
    let vscale = gst::ElementFactory::make("videoscale").property("n-threads", 4u32).build().map_err(|e| format!("videoscale: {e}"))?;
    let vrate = gst::ElementFactory::make("videorate").build().map_err(|e| format!("videorate: {e}"))?;
    let vcaps = gst::ElementFactory::make("capsfilter")
        .property("caps", video_caps(width, height))
        .build()
        .map_err(|e| format!("capsfilter(video): {e}"))?;
    let vqueue = gst::ElementFactory::make("queue").build().map_err(|e| format!("queue(video): {e}"))?;
    for el in [&dqueue, &decodebin, &vconvert, &vscale, &vrate, &vcaps, &vqueue] {
        el.set_locked_state(true);
    }
    pipeline
        .add(&dqueue)
        .and_then(|()| pipeline.add(&decodebin))
        .and_then(|()| pipeline.add(&vconvert))
        .and_then(|()| pipeline.add(&vscale))
        .and_then(|()| pipeline.add(&vrate))
        .and_then(|()| pipeline.add(&vcaps))
        .and_then(|()| pipeline.add(&vqueue))
        .map_err(|e| format!("add video chain: {e}"))?;
    gst::Element::link(&dqueue, &decodebin).map_err(|e| format!("link queue(decode) to decodebin: {e}"))?;
    gst::Element::link_many([&vconvert, &vscale, &vrate, &vcaps, &vqueue])
        .map_err(|e| format!("link video chain: {e}"))?;
    let video_tail_pad = vqueue.static_pad("src").ok_or("video chain: no src pad")?;
    video_tail_pad
        .link(&video_pad)
        .map_err(|e| format!("link video chain to isel: {e}"))?;
    let decodebin_sink = vconvert.static_pad("sink").ok_or("videoconvert: no sink pad")?;
    decodebin.connect_pad_added(move |_db, new_pad| {
        let Some(caps) = new_pad.current_caps() else { return };
        let Some(structure) = caps.structure(0) else { return };
        if structure.name().starts_with("video/") && !decodebin_sink.is_linked() {
            if let Err(e) = new_pad.link(&decodebin_sink) {
                eprintln!("omp-mxf-player: decodebin pad-added link failed: {e:?}");
            }
        }
    });

    // Audio-Backbone: interleave sammelt die N Mono-Tonspuren zu einem
    // interleaved Strom, tee speist je Gruppe ein eigenes
    // audiomixmatrix. Alle hier bereits angelegt (out-channels/matrix
    // stehen fest, in-channels/Matrix-Inhalt kommen erst bei
    // `no-more-pads` nach — Property-Änderung an einem noch nicht
    // datenführenden Element ist unproblematisch).
    let interleave = gst::ElementFactory::make("interleave").build().map_err(|e| format!("interleave: {e}"))?;
    let aconvert = gst::ElementFactory::make("audioconvert").build().map_err(|e| format!("audioconvert(bridge): {e}"))?;
    let atee = gst::ElementFactory::make("tee").build().map_err(|e| format!("tee(audio): {e}"))?;
    for el in [&interleave, &aconvert, &atee] {
        el.set_locked_state(true);
    }
    pipeline
        .add(&interleave)
        .and_then(|()| pipeline.add(&aconvert))
        .and_then(|()| pipeline.add(&atee))
        .map_err(|e| format!("add audio backbone: {e}"))?;
    gst::Element::link_many([&interleave, &aconvert, &atee]).map_err(|e| format!("link audio backbone: {e}"))?;

    // Index 2 = Ziel des Video-Pads von mxfdemux (unten): die Decoder-Queue.
    let mut elements = vec![filesrc.clone(), demux.clone(), dqueue, decodebin, vconvert, vscale, vrate, vcaps, vqueue];
    elements.extend([interleave.clone(), aconvert, atee.clone()]);

    let mut group_terminals = Vec::with_capacity(group_pads.len());
    let mut matrix_elements = Vec::with_capacity(group_pads.len());
    for (group, pad) in groups.iter().zip(group_pads.into_iter()) {
        let queue = gst::ElementFactory::make("queue").build().map_err(|e| format!("queue({}): {e}", group.id))?;
        // Reihenfolge kritisch (live gefunden): der Builder-Kette
        // (`.property().property()…build()`) ist NICHT garantiert, dass
        // GObject-Properties in Aufrufreihenfolge gesetzt werden — landet
        // `matrix` vor `out-channels`/`in-channels`, validiert
        // `audiomixmatrix` die Matrixform noch gegen die Default-Werte
        // (0/0) und lehnt jede nichtleere Matrix ab ("property 'matrix'
        // … invalid or out of range"). Fix: erst bauen, dann explizit
        // sequenziell setzen (`set_property` garantiert Aufrufreihenfolge).
        let matrix = gst::ElementFactory::make("audiomixmatrix")
            .build()
            .map_err(|e| format!("audiomixmatrix({}): {e}", group.id))?;
        matrix.set_property("out-channels", group.channels);
        matrix.set_property("in-channels", 1u32);
        matrix.set_property("matrix", matrix_to_gst_array(&vec![vec![0.0f64; 1]; group.channels as usize]));
        let caps = gst::ElementFactory::make("capsfilter")
            .property("caps", group_audio_caps(group.channels))
            .build()
            .map_err(|e| format!("capsfilter({}): {e}", group.id))?;
        for el in [&queue, &matrix, &caps] {
            el.set_locked_state(true);
        }
        pipeline
            .add(&queue)
            .and_then(|()| pipeline.add(&matrix))
            .and_then(|()| pipeline.add(&caps))
            .map_err(|e| format!("add group chain ({}): {e}", group.id))?;
        gst::Element::link_many([&atee, &queue, &matrix, &caps])
            .map_err(|e| format!("link group chain ({}): {e}", group.id))?;
        let tail_pad = caps
            .static_pad("src")
            .ok_or_else(|| format!("group chain ({}): no src pad", group.id))?;
        tail_pad
            .link(&pad)
            .map_err(|e| format!("link group chain ({}) to isel: {e}", group.id))?;
        elements.extend([queue, matrix.clone(), caps]);
        group_terminals.push(Terminal { sink_pad: pad, tail_src_pad: tail_pad });
        matrix_elements.push((group.id.clone(), group.channels, matrix));
    }

    // Preroll-Reihenfolge jetzt komplett anders als früher (Nachtrag 160,
    // 2026-08-21, s. `request_branch_paused`-Doku): kein "Konsument vor
    // Produzent, sequenziell je Element sofort auf PLAYING" mehr — erst
    // NACH der Handler-Registrierung unten wird `demux`/`filesrc`
    // überhaupt erst angestoßen (request_branch_paused), sonst würden
    // `pad-added`/`no-more-pads` verpasst.
    let elements = Arc::new(Mutex::new(elements));

    let pending = Arc::new(Mutex::new(PendingAudio { pads: Vec::new() }));
    let pending_pad_added = pending.clone();
    demux.connect_pad_added(move |_demux, new_pad| {
        let Some(caps) = new_pad.current_caps() else { return };
        let Some(structure) = caps.structure(0) else { return };
        // Video ist bereits über den `decodebin`-eigenen `pad-added`-
        // Handler oben abgedeckt (dort verlinkt `mxfdemux`s Video-Pad
        // direkt an `decodebin`s Sink — kein zweiter Handler nötig, DIESER
        // Handler behandelt nur Audio-Tonspuren).
        if !structure.name().starts_with("audio/") {
            return;
        }
        // Tonspur-Nummer aus dem `track_<N>`-Padnamen (Moduldoku) — fällt
        // bei unerwartetem Namen defensiv auf 0 zurück (Route würde dann
        // nie greifen statt falsch zu routen).
        let pad_name = new_pad.name();
        let track_num: u32 = pad_name.rsplit('_').next().and_then(|s| s.parse().ok()).unwrap_or(0);
        pending_pad_added.lock().expect("lock poisoned").pads.push((track_num, new_pad.clone()));
    });

    // `mxfdemux`s Video-Pad separat behandeln: dessen `pad-added` liefert
    // Video UND Audio über dasselbe Signal, der `decodebin`-Handler oben
    // reagiert nur auf Video-Caps — hier zusätzlich direkt am `mxfdemux`
    // registriert (zweiter Listener auf demselben Signal, GStreamer
    // unterstützt beliebig viele `connect_pad_added`-Handler).
    let decodebin_sink_target = elements.lock().expect("lock poisoned")[2]
        .static_pad("sink")
        .ok_or("queue(decode): no sink pad")?;
    demux.connect_pad_added(move |_demux, new_pad| {
        let Some(caps) = new_pad.current_caps() else { return };
        let Some(structure) = caps.structure(0) else { return };
        if structure.name().starts_with("video/") && !decodebin_sink_target.is_linked() {
            if let Err(e) = new_pad.link(&decodebin_sink_target) {
                eprintln!("omp-mxf-player: mxfdemux video pad link failed: {e:?}");
            }
        }
    });

    // Geklonter, owned Preset statt eines erneuten Id-Lookups im Closure
    // (vor der Umstellung auf laufzeit-ladbare Settings war `preset` ein
    // `&'static AudioPreset` aus der festen `PRESETS`-Konstante — ein
    // GStreamer-Signal-Closure muss 'static sein, ein Klon des bereits
    // vorliegenden Presets ist hier einfacher und robuster als eine
    // erneute Id-Suche in einer geklonten Presets-Liste, s. presets.rs).
    let preset_id_owned = preset.id.clone();
    let path_owned = path.to_string();
    let pipeline_for_nmp = pipeline.clone();
    let elements_for_nmp = elements.clone();
    // Geklont, damit die ursprüngliche `interleave`-Variable NICHT vom
    // Closure verschluckt wird — wird unten für `Branch::interleave`
    // gebraucht (Nachtrag 157, `drain_interleave`).
    let interleave_for_nmp = interleave.clone();
    // Signalisiert (Nachtrag 160, 2026-08-21), dass `no-more-pads`
    // vollständig abgearbeitet ist — d. h. alle per-Tonspur-Queues
    // existieren, sind verlinkt UND bereits Richtung PAUSED angefordert.
    // Erst DANACH darf der aufrufende Thread unten den vollständigen
    // `elements`-Bestand für die finale Preroll-Bestätigung einsammeln
    // (s. `request_branch_paused`-Doku zum kompletten Ablauf).
    let (nmp_done_tx, nmp_done_rx) = std::sync::mpsc::channel::<()>();
    demux.connect_no_more_pads(move |_demux| {
        let mut sorted = std::mem::take(&mut pending.lock().expect("lock poisoned").pads);
        sorted.sort_by_key(|(track, _)| *track);
        let input_channels = sorted.len() as u32;

        // `mxfdemux` demultiplext über EINE einzige interne Streaming-
        // Schleife sequenziell auf alle Track-Pads (live per `gst-launch`-
        // Fehlermeldung `gst_mxf_demux_loop()` bestätigt — kein Thread pro
        // Pad, anders als z. B. `uridecodebin`). Direkt an `interleave`
        // verlinkt (ohne Puffer dazwischen) blockiert das: `interleave`
        // sammelt (wie `audiomixer`/`compositor`) Daten von ALLEN
        // Sink-Pads, bevor es einen kombinierten Puffer ausgibt — der
        // erste `gst_pad_push()` von `mxfdemux`s einziger Schleife auf
        // Pad 0 blockiert dann für immer, weil `interleave` auf Pad 1..7
        // wartet, die dieselbe Schleife nie erreicht (live per Python/
        // GStreamer-Diagnose isoliert: ohne Queue kam auf 7 von 8
        // `interleave`-Sink-Pads nicht einmal das `stream-start`-Event
        // an). Fix: je Tonspur ein `queue` als Thread-Entkopplung,
        // Standard-GStreamer-Pattern für "Ein-Thread-Multi-Pad-Quelle
        // speist synchronisierenden Collector".
        for (rank, (_, pad)) in sorted.iter().enumerate() {
            let Some(sink) = interleave_for_nmp.request_pad_simple(&format!("sink_{rank}")) else {
                eprintln!("omp-mxf-player: interleave: request sink_{rank} failed");
                continue;
            };
            let queue = match gst::ElementFactory::make("queue").build() {
                Ok(q) => q,
                Err(e) => {
                    eprintln!("omp-mxf-player: queue(track {rank}): {e}");
                    continue;
                }
            };
            // S. `set_locked_state`-Kommentar oben in `build_mxf_branch` —
            // dieselbe Race, hier zusätzlich relevant, weil dieser Handler
            // im Streaming-Thread von `demux` läuft, der unter Last (z. B.
            // ein zweiter `cue()`, während der bereits on-air Zweig aktiv
            // decodiert) selbst Sekundenbruchteile verzögert sein kann.
            queue.set_locked_state(true);
            if let Err(e) = pipeline_for_nmp.add(&queue) {
                eprintln!("omp-mxf-player: add queue(track {rank}) failed: {e:?}");
                continue;
            }
            // `set_state(Paused)` statt `sync_state_with_parent()`
            // (Nachtrag 160, 2026-08-21): `sync_state_with_parent()` zielt
            // auf den Zustand der GEMEINSAMEN Pipeline (durchgehend
            // PLAYING) — würde diese frisch entstandene Queue sofort an
            // PLAYING vorbeischleusen, am unten folgenden bestätigten
            // PAUSED-Preroll aller Zweig-Elemente vorbei. `request_branch_playing`
            // holt sie später gemeinsam mit allen anderen nach.
            queue.set_locked_state(false);
            if let Err(e) = queue.set_state(gst::State::Paused) {
                eprintln!("omp-mxf-player: set Paused (queue track {rank}) failed: {e:?}");
                continue;
            }
            let Some(queue_sink) = queue.static_pad("sink") else { continue };
            let Some(queue_src) = queue.static_pad("src") else { continue };
            if let Err(e) = pad.link(&queue_sink) {
                eprintln!("omp-mxf-player: link mxfdemux track {rank} to queue failed: {e:?}");
                continue;
            }
            if let Err(e) = queue_src.link(&sink) {
                eprintln!("omp-mxf-player: link queue to interleave (track {rank}) failed: {e:?}");
                continue;
            }
            elements_for_nmp.lock().expect("lock poisoned").push(queue);
        }

        // Spurzahl steht fest: Plan der gemeinsamen Audio-Engine auflösen (Spurschema, Zuordnung, Ersatzregeln).
        let source = audio.mxf_source(input_channels, &path_owned);
        let mapping = audio.mappings.iter().find(|m| m.id == preset_id_owned);
        let plan = omp_audio_rules::resolve(&audio.output_profile, &source, mapping, &audio.rule_set);
        for w in &plan.warnings {
            eprintln!("omp-mxf-player: Audio: {w}");
        }
        let ncols = plan.src_channels.len().max(1);
        for (group_id, group_channels, matrix_el) in &matrix_elements {
            let coeffs: Vec<Vec<f64>> = match plan.groups.iter().find(|g| &g.group == group_id) {
                Some(g) if g.matrix.iter().all(|r| r.len() == ncols) => g.matrix.iter().map(|r| r.iter().map(|&c| f64::from(c)).collect()).collect(),
                _ => vec![vec![0.0; ncols]; *group_channels as usize],
            };
            matrix_el.set_property("in-channels", ncols as u32);
            matrix_el.set_property("out-channels", *group_channels);
            matrix_el.set_property("matrix", matrix_to_gst_array(&coeffs));
        }
        let _ = nmp_done_tx.send(());
    });

    // Preroll-Ablauf (Nachtrag 160, 2026-08-21, s. `request_branch_paused`-
    // Doku für die volle Begründung):
    //
    // 1) PAUSED für alle bisher bekannten (statischen) Elemente anfordern
    //    — das stößt `demux`/`filesrc` überhaupt erst an; die per-Tonspur-
    //    Queues existieren zu diesem Zeitpunkt noch NICHT.
    request_branch_paused(&elements.lock().expect("lock poisoned"))?;

    // 2) Auf `no-more-pads` warten — erst dann existieren/sind verlinkt
    //    auch die per-Tonspur-Queues (oben bereits einzeln Richtung
    //    PAUSED angefordert). `mxfdemux` liest den MXF-Header sehr früh
    //    (Spurliste steht am Dateianfang), 3s sind großzügig bemessen.
    if nmp_done_rx.recv_timeout(Duration::from_secs(3)).is_err() {
        return Err("mxfdemux: no-more-pads nicht innerhalb 3s erreicht (Datei-Header-Parse hängt?)".to_string());
    }

    // 3) Jetzt den VOLLSTÄNDIGEN Zweig (statische Elemente + frisch
    //    entstandene Queues) einsammeln, bestätigtes PAUSED für alle
    //    abwarten (= echter Preroll, s. Moduldoku), dann gemeinsam auf
    //    PLAYING wechseln und auch das bestätigen.
    let full = elements.lock().expect("lock poisoned").clone();
    confirm_branch_state(&full, gst::State::Paused, gst::ClockTime::from_seconds(3))?;
    request_branch_playing(&full)?;
    confirm_branch_state(&full, gst::State::Playing, gst::ClockTime::from_seconds(3))?;

    // Root-Cause-Fix 2026-09-03 (docs/decisions.md): `filesrc`/`mxfdemux`/
    // `decodebin` sind KEINE Live-Quellen — anders als `build_empty_branch`s
    // `videotestsrc(is-live=true)`/`audiotestsrc(is-live=true)` (die ihre
    // Puffer automatisch relativ zur ECHTEN Pipeline-Clock zeitstempeln,
    // deshalb unbetroffen) beginnt `mxfdemux`s Segment bei PTS≈0, bezogen
    // auf die Dateiposition — ohne Korrektur bedeutet das für einen Zweig,
    // der erst NACH Prozessstart per `cue()` dynamisch in die längst
    // laufende, gemeinsame Pipeline eingehängt wird: seine Running-Time
    // (= PTS, da Segment-Start 0) liegt sofort weit in der Vergangenheit
    // der tatsächlichen Pipeline-Running-Time (die seit Prozessstart
    // kontinuierlich läuft). Der `sync=true`-Appsink (`new_paced`,
    // Nachtrag 160) wartet dann NIE, weil jeder Puffer schon "überfällig"
    // erscheint — live per `GST_DEBUG=basesink:6` bestätigt: eine 10s-Datei
    // rennt nach `take()` in ~3.3 Echtzeit-Sekunden durch (statt real
    // getaktet), landet auf EOS und schreibt danach keine weiteren MXL-
    // Grains mehr — sieht bei jeder späteren `mxl-info`-Prüfung wie ein
    // von Anfang an eingefrorener Head-Index aus. `sync-streams: true` am
    // `input-selector` (naheliegender erster Versuch) behebt das NICHT
    // (live getestet, unverändertes Rennen) — das ist reine Inter-Pad-
    // Segment-Konsistenz des Selektors, keine Laufzeit-Korrektur. Die
    // Pad-`offset`-Eigenschaft dagegen ist exakt für "spät zu einer
    // laufenden Pipeline hinzugefügte Quelle" vorgesehen (GStreamer-
    // Standardmuster): sie addiert sich zu jedem PTS/DTS, das anschließend
    // durch DIESEN Pad läuft — auf dem eigenen Tail-Pad des Zweigs gesetzt
    // (nach `sink_pad`, vor dem `isel`), gilt sie für alle nachfolgenden
    // Puffer dieses Zweigs. `pipeline.current_running_time()` an GENAU
    // dieser Stelle (Zweig gerade bestätigt PLAYING) ist die beste
    // verfügbare Annäherung an "jetzt" — die Zeit zwischen hier und dem
    // ersten tatsächlichen PTS=0-Puffer ist minimal (kein zusätzlicher
    // Preroll mehr nötig, s. oben).
    let running_time_offset = pipeline.current_running_time().unwrap_or(gst::ClockTime::ZERO).nseconds() as i64;
    video_tail_pad.set_offset(running_time_offset);
    for terminal in &group_terminals {
        terminal.tail_src_pad.set_offset(running_time_offset);
    }

    Ok(Branch {
        elements,
        video: Terminal { sink_pad: video_pad, tail_src_pad: video_tail_pad },
        groups: group_terminals,
        demux: Some(demux),
        interleave: Some(interleave),
        source: ItemSource::Mxf { path: path.to_string(), preset_id: preset.id.clone() },
    })
}

/// Führt `f` auf einem eigenen Thread aus und wartet höchstens `timeout`
/// darauf — Sicherheitsnetz gegen echte GStreamer-interne Deadlocks
/// (docs/decisions.md Nachtrag 157: `interleave`s `GstCollectPads` kann
/// beim Teardown eines Zweigs, dessen `mxfdemux` bereits vorher gestoppt
/// wurde, für immer auf ein nie ankommendes Geschwister-Track-Event
/// warten — per `gdb` an zwei verschiedenen Stellen bestätigt, einmal
/// sogar im eigens dagegen eingebauten Flush-Versuch selbst). Ohne
/// dieses Sicherheitsnetz legt ein einzelner solcher Hänger den
/// GESAMTEN Pipeline-Kommando-Thread für immer lahm (der Node meldet
/// sich dauerhaft `degraded`, jeder künftige Cue/Take/Seek bleibt
/// wirkungslos). Bei Timeout wird der Hilfs-Thread NICHT abgebrochen
/// (kein sicherer Weg, einen blockierten OS-/GStreamer-Thread von außen
/// zu unterbrechen) — er läuft im Hintergrund weiter und wird beim
/// nächsten Erfolg einfach fallengelassen; ein gelegentlicher
/// Leck-Thread ist der klar kleinere Schaden gegenüber einem dauerhaft
/// eingefrorenen Node.
fn run_with_timeout<F: FnOnce() + Send + 'static>(timeout: Duration, f: F) -> bool {
    let (done_tx, done_rx) = std::sync::mpsc::channel();
    std::thread::spawn(move || {
        f();
        let _ = done_tx.send(());
    });
    done_rx.recv_timeout(timeout).is_ok()
}

/// Löst ein FRISCHES, selbst ausgelöstes EOS an `demux` aus und wartet
/// PER PAD-PROBE (nicht per Zeitschätzung) darauf, dass es tatsächlich
/// `interleave`s Src-Pad passiert, bevor `teardown_branch` überhaupt ein
/// einziges Element anfasst — GStreamers eigenes empfohlenes Muster für
/// "Teilbaum sicher aus laufender Pipeline entfernen" (docs/
/// decisions.md Nachtrag 157, zweiter Anlauf nach einem verworfenen
/// reinen Flush-Versuch).
///
/// **Warum ein SELBST ausgelöstes EOS statt auf das natürliche
/// Datei-Ende zu warten:** deckt zwei Fälle gleichermaßen ab, die vorher
/// nicht unterschieden wurden — (a) ein Item, das bereits real
/// durchgelaufen ist (dessen natürliches EOS könnte schon vorbei sein,
/// als reines Zeit-Warten unzuverlässig bestätigt), UND (b) ein Item,
/// das noch MITTEN in der Wiedergabe steckt und jetzt durch einen neuen
/// `cue()` vorzeitig abgebrochen wird (dort gibt es GAR KEIN
/// natürliches EOS abzuwarten). `gst_element_send_event` auf ein
/// Sink-seitiges Element wie `mxfdemux` ist der dokumentierte,
/// idiomatische Weg, einer Quelle "hör jetzt auf" zu signalisieren.
///
/// **Warum eine Pad-Probe statt (wie im ersten Anlauf) ein direkter
/// Flush:** ein Flush-Event AKTIV an `interleave`s Pads SENDEN
/// (`pad.send_event`) kollidiert nachweislich mit `GstCollectPads`
/// eigenem internen Lock, wenn gleichzeitig noch ein Producer-Thread
/// mitten in einem Push steckt (per `gdb` an genau dieser Stelle
/// zweite, andere Deadlock-Variante gefunden). Eine Probe dagegen
/// BEOBACHTET nur passiv, was ohnehin durch den Pad fließt — kein
/// eigener Lock-Erwerb im kritischen Pfad, keine Kollision möglich.
fn drain_interleave(demux: &gst::Element, interleave: &gst::Element, timeout: Duration) {
    let Some(src_pad) = interleave.static_pad("src") else { return };
    let (tx, rx) = std::sync::mpsc::channel::<()>();
    let tx = Mutex::new(Some(tx));
    let probe_id = src_pad.add_probe(gst::PadProbeType::EVENT_DOWNSTREAM, move |_pad, info| {
        if info.event().is_some_and(|ev| ev.type_() == gst::EventType::Eos)
            && let Some(tx) = tx.lock().expect("lock poisoned").take()
        {
            let _ = tx.send(());
        }
        gst::PadProbeReturn::Ok
    });

    // `demux.send_event(Eos)` statt einzelner Pads (verworfen, Root-Cause-
    // Fix 2026-09-03): `mxfdemux` betreibt nachweislich (live per `/proc/
    // <pid>/task` UND per minimaler `gst-launch-1.0`-Reproduktion ganz
    // OHNE diesen Node bestätigt, s. CPU-Baseline-Untersuchung derselben
    // Sitzung) EINEN eigenen internen Thread JE Tonspur-Pad — im
    // Widerspruch zu diesem Moduls ursprünglicher Annahme "EINE einzige
    // interne Streaming-Schleife" oben. `gst_element_send_event()` auf
    // das `demux`-Element selbst adressiert nachweislich nur EINEN
    // internen Zustand/Pfad — bei 8 unabhängigen Track-Threads reicht das
    // nicht zuverlässig zu JEDEM von ihnen durch, weshalb `interleave`s
    // `GstCollectPads` auf das EOS eines Geschwister-Tracks warten kann,
    // dessen eigener Thread von diesem einzelnen `send_event` nie
    // erreicht wurde — exakt das seit Nachtrag 157 dokumentierte Muster
    // ("kein EOS innerhalb Xs"). Fix: EOS einzeln an JEDEN Src-Pad von
    // `demux` senden (`ElementExtManual::src_pads()`) — pro Pad, nicht
    // pro Element, erreicht dadurch jeden der 8 Track-Threads einzeln.
    // `push_event` statt `send_event`: `send_event` interpretiert ein
    // SRC-Pad-Ziel als "erwartet ein UPSTREAM-Event" (GStreamer-Konvention
    // für von der Anwendung eingespeiste Events) — bei einem DOWNSTREAM-
    // Event wie EOS auf einem Src-Pad live per `GStreamer-WARNING
    // "sending eos event in wrong direction"` bestätigt falsch;
    // `push_event` ist die korrekte Funktion, um ein Event tatsächlich
    // downstream durch einen Src-Pad zu schieben.
    for pad in demux.src_pads() {
        let _ = pad.push_event(gst::event::Eos::new());
    }

    if rx.recv_timeout(timeout).is_err() {
        eprintln!(
            "omp-mxf-player: interleave lieferte kein EOS innerhalb {timeout:?} — fahre trotzdem mit dem Teardown fort (Nachtrag 157, der äußere run_with_timeout-Watchdog greift notfalls zusätzlich)"
        );
    }
    if let Some(id) = probe_id {
        src_pad.remove_probe(id);
    }
}

/// Entfernt die Elemente eines Zweigs (Unlink + State Null + aus der
/// Pipeline entfernen) — die isel-Sink-Pads selbst (`Terminal::sink_pad`)
/// bleiben bestehen, damit `replace_slot` denselben Pad-Referenzwert
/// wiederverwenden kann. Reihenfolge (State-Null vor Unlink, alle
/// Elemente vor jedem `pipeline.remove()`) exakt wie
/// `omp-player::pipeline::teardown_branch` — dort ausführlich per `gdb`
/// hergeleitet (Use-after-free, wenn ein noch aktiver Streaming-Thread
/// eines `queue`-Elements während des Unlink schiebt), hier identisch
/// übernommen statt riskant neu zu erfinden.
fn teardown_branch(pipeline: &gst::Pipeline, branch: Branch) {
    // Nachtrag 157 (2026-08-21, echter Live-Deadlock per `gdb` gefunden,
    // reproduzierbar spätestens ab dem zweiten `cue()`/`take()`-Zyklus
    // auf einem Item, das bereits echtes EOS erreicht hatte): `interleave`
    // sammelt (GstCollectPads) auf ALLEN seinen Sink-Pads, bevor es
    // irgendetwas weiterreicht — auch das EOS-Event. Stand ein Track-
    // Queue (z. B. `queue0`) mitten in `gst_pad_push_event()` (schiebt
    // sein eigenes EOS in `interleave`), während `mxfdemux` (der EINZIGE
    // Produzent für ALLE 8 Tracks) bereits weiter unten in dieser
    // Funktion auf Null gesetzt wird, kommt das fehlende EOS eines
    // Geschwister-Tracks NIE mehr an — `interleave`s Collect wartet für
    // immer, `queue0`s Task-Thread bleibt für immer in diesem Push
    // hängen, und der SPÄTERE `stop_element_and_wait(queue0)` weiter
    // unten blockiert dann seinerseits für immer beim Versuch,
    // `gst_pad_stop_task()` auf diesen nie endenden Thread anzuwenden —
    // der komplette Pipeline-Kommando-Thread hängt, `LivenessMonitor`
    // meldet den Node dauerhaft "degraded". Fix: `drain_interleave`
    // GARANTIERT (per Pad-Probe, nicht per Zeitschätzung) abwarten, dass
    // `interleave`s Collect wirklich fertig ist, bevor auch nur ein
    // einziges `set_state(Null)` versucht wird.
    if let (Some(demux), Some(interleave)) = (&branch.demux, &branch.interleave) {
        drain_interleave(demux, interleave, Duration::from_secs(2));
    }
    let elements = branch.elements.lock().expect("lock poisoned");
    // State-Null MUSS vor dem Unlink passieren (Reihenfolge exakt wie
    // vor diesem Fix, `omp-player::pipeline::teardown_branch`-Lektion:
    // Use-after-free, wenn ein noch aktiver Streaming-Thread eines
    // `queue`-Elements während des Unlink schiebt) — jetzt zusätzlich
    // mit ECHTEM Warten auf den Abschluss statt eines verworfenen
    // `set_state()`-Ergebnisses, s. `stop_element_and_wait`-Doku.
    for el in elements.iter() {
        stop_element_and_wait(el);
    }
    let _ = branch.video.tail_src_pad.unlink(&branch.video.sink_pad);
    for terminal in &branch.groups {
        let _ = terminal.tail_src_pad.unlink(&terminal.sink_pad);
    }
    remove_elements(pipeline, &elements);
}

struct ActivePipeline {
    pipeline: gst::Pipeline,
    video_isel: gst::Element,
    group_isels: Vec<gst::Element>,
    branches: HashMap<Slot, Branch>,
    groups: Vec<presets::ProgramGroup>,
    presets: Vec<presets::AudioPreset>,
    audio: Arc<omp_audio_rules::AudioSettings>,
    width: u32,
    height: u32,
    _mxl_video_output: MxlVideoOutput,
    _mxl_group_outputs: Vec<MxlAudioOutput>,
    video_flowed: Arc<AtomicBool>,
    group_flowed: Vec<Arc<AtomicBool>>,
    onair_slot: Arc<AtomicU8>,
}

impl Drop for ActivePipeline {
    fn drop(&mut self) {
        let _ = self.pipeline.set_state(gst::State::Null);
    }
}

/// Fordert ein FRISCHES Paar `input-selector`-Sink-Pads für `slot` an
/// (`sink_%u`, "On request" — beliebig viele über die anfänglichen zwei
/// hinaus, s. `gst-inspect-1.0 input-selector`). `apply_active`/`take()`
/// lesen den Sink-Pad IMMER dynamisch aus `active.branches[slot].video.
/// sink_pad` (nie fest verdrahtet auf Pad-Index 0/1) — ein Wechsel auf
/// einen neuen Pad braucht dadurch KEINE Änderung an `apply_active`/
/// `take()`. Verwendet von `replace_slot` sowohl nach einem Teardown-
/// Timeout als auch als Fallback nach einem gescheiterten Branch-Aufbau
/// (s. dortige Doku) — in BEIDEN Fällen könnte der bisherige Pad noch an
/// einen kaputten/verwaisten Zweig gebunden sein (Teardown hängt im
/// Hintergrund weiter, oder der fehlgeschlagene Aufbau hat den Pad
/// bereits verlinkt, bevor er später scheiterte), ein simples Wieder-
/// verwenden würde dann mit "pad already linked" fehlschlagen.
fn fresh_slot_pads(active: &ActivePipeline, slot: Slot) -> Result<(gst::Pad, Vec<gst::Pad>), String> {
    let video_pad = active
        .video_isel
        .request_pad_simple("sink_%u")
        .ok_or_else(|| format!("video isel: frischer Pad für Slot {slot:?} fehlgeschlagen"))?;
    let mut group_pads = Vec::with_capacity(active.group_isels.len());
    for (isel, group) in active.group_isels.iter().zip(active.groups.iter()) {
        let pad = isel
            .request_pad_simple("sink_%u")
            .ok_or_else(|| format!("isel({}): frischer Pad für Slot {slot:?} fehlgeschlagen", group.id))?;
        group_pads.push(pad);
    }
    Ok((video_pad, group_pads))
}

fn replace_slot(active: &mut ActivePipeline, slot: Slot, source: &ItemSource) -> Result<(), String> {
    let old = active.branches.remove(&slot).ok_or("replace_slot: branch missing")?;
    let old_video_pad = old.video.sink_pad.clone();
    let old_group_pads: Vec<gst::Pad> = old.groups.iter().map(|t| t.sink_pad.clone()).collect();
    // `run_with_timeout` statt eines direkten Aufrufs (Nachtrag 157, s.
    // dortige Doku): ein hängender Teardown darf NIEMALS den gesamten
    // Kommando-Thread mitreißen. Bei Timeout gab dieser Cue-Versuch bis
    // 2026-09-03 komplett auf und ließ `slot` für den Rest der
    // Prozesslaufzeit "ohne Zweig" — da `active.branches.remove()` oben
    // den Eintrag schon entfernt hatte und dieser Pfad nie bis zum
    // späteren `active.branches.insert()` kam, schlug JEDER folgende
    // `cue()` auf `slot` sofort mit `"replace_slot: branch missing"` fehl
    // (Live-Fund derselben Sitzung: einmal ausgelöst, kaskadiert das auf
    // BEIDE Slots, weil `take()`/`apply_active` den Fehlschlag nicht
    // sieht — `state.onair_slot`/`currentItemId` wechseln im Store
    // trotzdem "erfolgreich" weiter, während real gar keine Zweige mehr
    // existieren — ein einziger, seltener Timeout genügte, um den Node
    // für den Rest seiner Laufzeit still komplett unbrauchbar zu machen,
    // trotz durchgehend `{"ok":true}`-Antworten).
    let pipeline_for_teardown = active.pipeline.clone();
    let teardown_completed = run_with_timeout(Duration::from_secs(5), move || {
        teardown_branch(&pipeline_for_teardown, old);
    });
    // Root-Cause-Fix 2026-09-03: bei Timeout NICHT mehr aufgeben, sondern
    // frische Pads anfordern (`fresh_slot_pads`) statt die alten,
    // potenziell noch vom hängenden Teardown-Thread im Hintergrund
    // berührten Pads wiederzuverwenden. Die alten Pads/Elemente bleiben
    // bewusst verwaist zurück (derselbe bereits akzeptierte Kompromiss
    // wie ein einzelner Leck-Thread, s. `run_with_timeout`-Doku) — der
    // Hintergrund-Thread räumt sie auf, sobald/falls der Deadlock sich
    // doch noch löst, sonst leckt exakt EIN `input-selector`-Pad
    // dauerhaft, statt den ganzen Slot zu töten.
    let (video_pad, group_pads) = if teardown_completed {
        (old_video_pad, old_group_pads)
    } else {
        eprintln!(
            "omp-mxf-player: teardown von Slot {slot:?} nach 5s abgebrochen (vermutlich GStreamer-Deadlock, docs/decisions.md Nachtrag 157) — fordere frische isel-Pads an statt {slot:?} dauerhaft ohne Zweig zu lassen"
        );
        fresh_slot_pads(active, slot)?
    };

    // Root-Cause-Fix 2026-09-03, Zweitfund: nicht nur ein hängender
    // Teardown, sondern JEDER Fehlschlag von `build_mxf_branch` selbst
    // (z. B. live beobachtet: "decodebin4 erreichte Paused nicht" oder
    // "filesrc3 meldet ... Paused statt Playing" — dieselbe Klasse von
    // GStreamer-Preroll-Races wie Nachtrag 164/165, unter Last durch den
    // PARALLEL bereits aktiven anderen Slot ausgelöst) ließ `slot` bis
    // hierhin GENAUSO dauerhaft "branch missing" zurück, weil die Funktion
    // per `?` sofort zurückkehrte, bevor `active.branches.insert()`
    // überhaupt erreicht wurde — identische Kaskade wie beim Teardown-
    // Timeout, nur mit anderem Auslöser. Fix: bei JEDEM Fehlschlag hier
    // auf den bewährten, simplen schwarz/stumm-Leerlaufzweig zurückfallen
    // (frische Pads, s. `fresh_slot_pads`-Doku — der fehlgeschlagene
    // Aufbau könnte den ursprünglichen Pad bereits verlinkt haben) und
    // DIESEN erfolgreich einfügen — der Slot bleibt dadurch für den
    // NÄCHSTEN `cue()` benutzbar, auch wenn DIESER eine Fehlermeldung
    // zurückgibt (der Aufrufer/`run()` behandelt das unverändert als
    // `Event::Error`, nur eben ohne den Slot dauerhaft zu verlieren).
    let build_result = match source {
        ItemSource::TestPattern => build_empty_branch(&active.pipeline, video_pad, group_pads, &active.groups, active.width, active.height),
        ItemSource::Mxf { path, preset_id } => match presets::find_preset(&active.presets, preset_id) {
            Some(preset) => build_mxf_branch(&active.pipeline, video_pad, group_pads, &active.groups, path, preset, active.audio.clone(), active.width, active.height),
            None => Err(format!("unknown preset: {preset_id}")),
        },
    };
    match build_result {
        Ok(branch) => {
            active.branches.insert(slot, branch);
            Ok(())
        }
        Err(e) => {
            eprintln!(
                "omp-mxf-player: Branch-Aufbau für Slot {slot:?} fehlgeschlagen ({e}) — falle auf schwarzen/stummen Leerlaufzweig zurück, damit {slot:?} nicht dauerhaft ohne Zweig bleibt"
            );
            let (fallback_video_pad, fallback_group_pads) = fresh_slot_pads(active, slot)
                .map_err(|pad_err| format!("{e} (UND Fallback-Pad-Anforderung schlug ebenfalls fehl: {pad_err})"))?;
            let fallback = build_empty_branch(
                &active.pipeline,
                fallback_video_pad,
                fallback_group_pads,
                &active.groups,
                active.width,
                active.height,
            )
            .map_err(|fallback_err| format!("{e} (UND Fallback auf Leerlaufzweig schlug ebenfalls fehl: {fallback_err})"))?;
            active.branches.insert(slot, fallback);
            Err(e)
        }
    }
}

fn apply_active(active: &ActivePipeline, slot: Slot) {
    let Some(branch) = active.branches.get(&slot) else { return };
    active.video_isel.set_property("active-pad", &branch.video.sink_pad);
    for (isel, terminal) in active.group_isels.iter().zip(branch.groups.iter()) {
        isel.set_property("active-pad", &terminal.sink_pad);
    }
    active.onair_slot.store(slot.code(), Ordering::Relaxed);
}

fn build(context: &Arc<MxlContext>, config: &Config, _event_tx: UnboundedSender<Event>) -> Result<ActivePipeline, String> {
    let pipeline = gst::Pipeline::new();
    // Zustand dieser Pipeline für die Node-Diagnose (GET /diag/pipelines, Kap. 72.7)
    {
        let diag_pipeline = pipeline.clone();
        omp_node_sdk::diag::register("main", std::sync::Arc::new(move || omp_mediaio::diag::snapshot(&diag_pipeline)));
    }

    // `sync-streams: true` (Default, hier explizit — Root-Cause-Fix
    // 2026-09-03, s. docs/decisions.md): mit `false` (Zustand seit dem
    // allerersten Commit dieses Nodes, unverändert übernommen aus
    // `omp-player`, das damals noch `MxlVideoOutput::new`/`sync=false`
    // nutzte) bekommt ein gerade per `take()` aktiv geschalteter Zweig
    // KEINE Laufzeit-Korrektur auf die bereits lange laufende,
    // gemeinsame Pipeline-Clock — sein frisches, bei 0 beginnendes
    // Segment gilt dadurch sofort als "längst überfällig" gegenüber der
    // tatsächlichen Running-Time. Der `new_paced`-Appsink (`sync=true`,
    // Nachtrag 160, 2026-08-21 — erst NACH dieser `sync-streams:false`-
    // Zeile eingeführt, nie damit abgeglichen) wartet dann nie, sondern
    // rendert jeden Puffer sofort: der ganze Clip rast in einem Bruchteil
    // der echten Laufzeit durch (live per `GST_DEBUG=basesink:6`
    // bestätigt: 10s-Datei komplett in ~3.3 Echtzeit-Sekunden), landet
    // dann auf EOS und steht danach still — sieht bei jeder späteren
    // `mxl-info`-Prüfung wie ein eingefrorener Head-Index aus, ist aber
    // tatsächlich "schon fertig, bevor irgendwer hinschaute". `true`
    // lässt `input-selector` das neu aktive Segment beim Umschalten
    // selbst auf die aktuelle Running-Time ausrichten (GStreamer-eigene
    // Dokumentation der Property), womit `sync=true` am Appsink wieder
    // wie vorgesehen paced.
    let video_isel = gst::ElementFactory::make("input-selector")
        .name("video_isel")
        .property("sync-streams", true)
        .build()
        .map_err(|e| format!("video input-selector: {e}"))?;
    pipeline.add(&video_isel).map_err(|e| format!("add video isel: {e}"))?;

    let mut group_isels = Vec::with_capacity(config.groups.len());
    for group in &config.groups {
        let isel = gst::ElementFactory::make("input-selector")
            .name(format!("isel_{}", group.id))
            .property("sync-streams", true)
            .build()
            .map_err(|e| format!("isel({}): {e}", group.id))?;
        pipeline.add(&isel).map_err(|e| format!("add isel({}): {e}", group.id))?;
        group_isels.push(isel);
    }

    let mut branches = HashMap::new();
    for slot in [Slot::A, Slot::B] {
        let video_pad = video_isel
            .request_pad_simple(&format!("sink_{}", slot.pad_index()))
            .ok_or_else(|| format!("video isel: request sink_{} failed", slot.pad_index()))?;
        let mut group_pads = Vec::with_capacity(group_isels.len());
        for (isel, group) in group_isels.iter().zip(config.groups.iter()) {
            let pad = isel
                .request_pad_simple(&format!("sink_{}", slot.pad_index()))
                .ok_or_else(|| format!("isel({}): request sink_{} failed", group.id, slot.pad_index()))?;
            group_pads.push(pad);
        }
        let branch = build_empty_branch(&pipeline, video_pad, group_pads, &config.groups, config.width, config.height)?;
        branches.insert(slot, branch);
    }

    // `new_paced` (Nachtrag 160, 2026-08-21): omp-mxf-player-Datei-Decode
    // ist NICHT selbstgetaktet (anders als `new`s Standardannahme
    // "videotestsrc"), braucht also echte `sync=true`-Ausgabe-Drosselung.
    // Voraussetzung dafür ist der explizite, bestätigte PAUSED-Preroll in
    // `build_mxf_branch` (s. dort) — ohne den friert dieser Appsink nach
    // 1-2 Frames ein (dreifach live bestätigt, s. docs/decisions.md).
    let mxl_video_output = MxlVideoOutput::new_paced(
        &pipeline,
        &video_isel,
        context.clone(),
        &config.video_flow_id,
        &config.label,
        config.width,
        config.height,
        framerate().0,
        framerate().1,
        Arc::new(AtomicU64::new(0)),
    )
    .map_err(|e| format!("MxlVideoOutput: {e}"))?;
    mxl_video_output.set_active(true);

    let mut mxl_group_outputs = Vec::with_capacity(group_isels.len());
    for i in 0..group_isels.len() {
        let isel = &group_isels[i];
        let group = &config.groups[i];
        let flow_id = &config.group_flow_ids[i];
        // S. `new_paced`-Kommentar beim Video-Output oben.
        let output = MxlAudioOutput::new_paced(
            &pipeline,
            isel,
            context.clone(),
            flow_id,
            &format!("{} {}", config.label, group.label),
            SAMPLE_RATE,
            group.channels,
        )
        .map_err(|e| format!("MxlAudioOutput({}): {e}", group.id))?;
        output.set_active(true);
        mxl_group_outputs.push(output);
    }

    pipeline.set_state(gst::State::Playing).map_err(|e| format!("set state playing: {e}"))?;
    // Nachtrag 161, 2026-08-21: TATSÄCHLICHEN Abschluss dieses initialen
    // Übergangs abwarten, statt sofort zurückzukehren — Live-Fund (per
    // MXL-Grain-Head-Index bestätigt, nicht nur vermutet): ein sehr
    // schnell nach Prozessstart eintreffender `cue()`/`take()` (z. B.
    // vom Orchestrator automatisiert ausgelöst, ohne die manuelle
    // Verzögerung mehrerer Curl-Aufrufe wie bei einem von Hand
    // getesteten Ablauf) kann `build_mxf_branch`s eigenen Preroll- und
    // `sync_state_with_parent()`-Ablauf treffen, WÄHREND die Pipeline
    // selbst noch mitten in ihrem EIGENEN, hier bisher nie bestätigten
    // `Playing`-Übergang steckt (Basiszeit/Clock evtl. noch nicht final
    // gesetzt) — reproduzierbar als "erste paar Grains geschrieben, dann
    // für immer eingefroren" (identischer Head-Index über >8s bestätigt),
    // während ein Ablauf mit mehr natürlicher Verzögerung zwischen
    // Prozessstart und erstem `cue()`/`take()` (z. B. manuell getestet)
    // dieselbe Race NIE traf und sauber mit Echtzeit-Tempo durchlief
    // (per `GST_DEBUG=basesink:6` bestätigt: über die volle 10s-Datei
    // hinweg korrekt getaktete Frame-Renderings).
    let (result, state, _pending) = pipeline.state(gst::ClockTime::from_seconds(5));
    result.map_err(|e| format!("pipeline erreichte PLAYING nicht: {e}"))?;
    if state != gst::State::Playing {
        return Err(format!("pipeline meldet nach dem Warten Zustand {state:?} statt PLAYING"));
    }

    video_isel.set_property("active-pad", &branches[&Slot::A].video.sink_pad);
    for (isel, terminal) in group_isels.iter().zip(branches[&Slot::A].groups.iter()) {
        isel.set_property("active-pad", &terminal.sink_pad);
    }

    let video_flowed = mxl_video_output.flowed_handle();
    let group_flowed = mxl_group_outputs.iter().map(|o| o.flowed_handle()).collect();

    Ok(ActivePipeline {
        pipeline,
        video_isel,
        group_isels,
        branches,
        groups: config.groups.clone(),
        presets: config.presets.clone(),
        audio: config.audio.clone(),
        width: config.width,
        height: config.height,
        _mxl_video_output: mxl_video_output,
        _mxl_group_outputs: mxl_group_outputs,
        video_flowed,
        group_flowed,
        onair_slot: Arc::new(AtomicU8::new(Slot::A.code())),
    })
}

pub fn run(
    config: Config,
    tx: UnboundedSender<Event>,
    shutdown: Arc<AtomicBool>,
    ready: oneshot::Sender<Result<PipelineHandle, String>>,
    heartbeat: Arc<AtomicU64>,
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

    let mut active = match build(&context, &config, tx.clone()) {
        Ok(p) => p,
        Err(e) => {
            let _ = tx.send(Event::Error(format!("initial build failed: {e}")));
            let _ = ready.send(Err(e));
            return;
        }
    };

    let (commands_tx, commands_rx): (Sender<Command>, Receiver<Command>) = std::sync::mpsc::channel();
    let position_ms = Arc::new(AtomicI64::new(0));
    // 1000 == Rate 1.0 ("normal"), s. `Command::SetRate`-Doku.
    let rate_milli = Arc::new(AtomicI64::new(1000));
    let _ = ready.send(Ok(PipelineHandle {
        commands: commands_tx,
        video_flowed: active.video_flowed.clone(),
        group_flowed: active.group_flowed.clone(),
        position_ms: position_ms.clone(),
        rate_milli: rate_milli.clone(),
    }));

    // Tick-Intervall von vormals 500ms auf 200ms verkürzt: sowohl für
    // spürbar reaktionsschnelleres Shuttle (s. unten) als auch für
    // aktuellere `position_ms`-Werte — der Heartbeat (LivenessMonitor)
    // feuert dabei einfach häufiger, das ist unschädlich.
    const TICK: Duration = Duration::from_millis(200);
    loop {
        // omp_node_sdk::liveness::LivenessMonitor (docs/decisions.md
        // Nachtrag 130/131).
        heartbeat.fetch_add(1, Ordering::Relaxed);
        if shutdown.load(Ordering::Relaxed) {
            break;
        }
        match commands_rx.recv_timeout(TICK) {
            Ok(Command::LoadSlot { slot, source }) => {
                if let Err(e) = replace_slot(&mut active, slot, &source) {
                    let _ = tx.send(Event::Error(format!("cue into slot {slot:?} failed: {e}")));
                }
            }
            Ok(Command::SetActive(slot)) => {
                apply_active(&active, slot);
            }
            Ok(Command::Seek(target_ms)) => {
                seek_onair_with_revive(&mut active, target_ms.max(0) as u64);
            }
            Ok(Command::Step(frames)) => {
                if let Some(current) = onair_demux(&active).and_then(query_position_ms) {
                    let delta_ms = frames * 1000 * framerate().1 as i64 / framerate().0 as i64;
                    let target = (current + delta_ms).max(0) as u64;
                    seek_onair_with_revive(&mut active, target);
                }
            }
            Ok(Command::SetRate(rate)) => {
                rate_milli.store((rate * 1000.0).round() as i64, Ordering::Relaxed);
            }
            Err(std::sync::mpsc::RecvTimeoutError::Timeout) => {}
            Err(std::sync::mpsc::RecvTimeoutError::Disconnected) => break,
        }

        if let Some(pos_ms) = onair_demux(&active).and_then(query_position_ms) {
            position_ms.store(pos_ms, Ordering::Relaxed);

            // Shuttle (Nutzerauftrag 2026-08-21): bewusst KEIN echter
            // GStreamer-Segment-Rate-Seek (Rückwärts-Decoding ist bei
            // `mxfdemux`/MPEG-2-Software-Decodern kein verlässlich
            // unterstützter Pfad) — stattdessen simuliert per getakteten
            // Einzel-Seeks, die IMMER vorwärts mit Rate 1.0 decodieren:
            // jeden Tick um `rate × TICK` weiterspringen. Rate `1.0`
            // ("normal") tickt bewusst NICHT — dort läuft die Pipeline
            // ungestört durch statt alle 200ms neu zu seeken.
            let rate = rate_milli.load(Ordering::Relaxed) as f64 / 1000.0;
            if rate != 1.0 {
                let delta_ms = (rate * TICK.as_millis() as f64) as i64;
                let target = (pos_ms + delta_ms).max(0) as u64;
                seek_onair_with_revive(&mut active, target);
            }
        }
    }

    drop(active);
}

/// `mxfdemux`-Element des aktuell On-Air-Zweigs (`None` beim
/// "schwarz/stumm"-Leerlaufzweig oder falls das Item bereits ausgetauscht
/// wurde, während `onair_slot` noch den alten Wert trägt — reiner
/// Best-Effort-Zugriff, kein Fehlerfall).
fn onair_demux(active: &ActivePipeline) -> Option<&gst::Element> {
    let slot = if active.onair_slot.load(Ordering::Relaxed) == Slot::A.code() {
        Slot::A
    } else {
        Slot::B
    };
    active.branches.get(&slot)?.demux.as_ref()
}

fn query_position_ms(demux: &gst::Element) -> Option<i64> {
    demux.query_position::<gst::ClockTime>().map(|t| t.mseconds() as i64)
}

/// Absoluter, flushender, framegenauer Seek auf `target_ms` — immer mit
/// Rate 1.0 vorwärts (s. `Command::SetRate`-Doku, gilt für `Seek`, `Step`
/// UND den Shuttle-Tick oben gleichermaßen). Fehler werden bewusst
/// verschluckt: ein Seek über das Dateiende hinaus (Shuttle/Jog am
/// Item-Ende) soll nicht den gesamten Node-Prozess mit einer
/// `Event::Error`-Meldung überschwemmen, sondern schlicht wirkungslos
/// bleiben (`mxfdemux` ignoriert einen Seek jenseits der Dauer bereits
/// selbst, meist ohne Fehler — dieses `let _ =` deckt nur die übrigen,
/// seltenen Fehlerfälle ab, z. B. noch nicht preroll-fertige Elemente).
fn seek_to(demux: &gst::Element, target_ms: u64) {
    let _ = demux.seek(
        1.0,
        gst::SeekFlags::FLUSH | gst::SeekFlags::ACCURATE,
        gst::SeekType::Set,
        gst::ClockTime::from_mseconds(target_ms),
        gst::SeekType::None,
        gst::ClockTime::NONE,
    );
    // 2026-08-21 root-caused per Diagnose-Build (Nutzerfund "seek und
    // einfaches play geht nicht" — bestätigt an der laufenden Instanz):
    // `demux.seek()` liefert `Ok(())` und meldet damit Erfolg, sobald
    // aber `mxfdemux`s eigener Pull-Mode-Task nach echtem Datei-EOS
    // bereits selbst gestoppt hat (`gst_pad_pause_task()`), bewirkt der
    // Seek NICHTS — der Task läuft nie wieder an, um das neue Ziel
    // überhaupt zu bemerken (`GST_ELEMENT(demux)`s Zustand bleibt dabei
    // unverändert PLAYING, ein einfaches "nochmal auf Playing setzen"
    // wäre daher ein GStreamer-seitiges No-Op). Ein expliziter
    // PAUSED→PLAYING-Zyklus zwingt GStreamers normale
    // Zustandsübergangs-Maschinerie dazu, `gst_pad_start_task()` für
    // den Sink-Pad-Task erneut aufzurufen — anders als der reine
    // Seek-Aufruf allein.
    //
    // Live-Test-Fund (direkt beim Verifizieren dieses Fixes, dieselbe
    // Sitzung): ein reines Hintereinander-`set_state()` ohne auf den
    // Abschluss von PAUSED zu warten, war selbst noch unzuverlässig
    // (mal wirkte der Seek, mal nicht — exakt dieselbe Bug-Klasse wie
    // `start_element_and_wait`/`stop_element_and_wait` an anderer
    // Stelle: ein `set_state()`-Aufruf kann `Async` liefern, der
    // NÄCHSTE `set_state()`-Aufruf trifft dann auf einen noch
    // laufenden Übergang). Jetzt wird auf PAUSED echt gewartet, bevor
    // PLAYING erneut angefordert wird.
    let _ = demux.set_state(gst::State::Paused);
    let _ = demux.state(gst::ClockTime::from_mseconds(500));
    let _ = demux.set_state(gst::State::Playing);
}

/// Führt einen Seek auf den aktuellen On-Air-Zweig aus und baut ihn bei
/// Bedarf automatisch neu auf (Nachtrag 159, 2026-08-21). Hintergrund:
/// `seek_to`s PAUSED→PLAYING-Zyklus reicht nachweislich NICHT aus, um
/// `mxfdemux`s Pull-Task nach echtem Datei-EOS wieder anlaufen zu lassen
/// (per `gdb` an der laufenden Instanz bestätigt, 5 Wiederholungen, s.
/// `seek_to`-Doku) — ein Seek/Jog danach bliebe sonst für immer
/// wirkungslos. Erkennung bewusst simpel und ohne GStreamer-interne
/// Zustände abzufragen (die laut gdb-Befund dabei PLAYING bleiben, also
/// kein brauchbares Signal liefern): Position vor und nach dem Seek
/// vergleichen — bewegt sie sich trotz eines eigentlich nötigen Sprungs
/// nicht, war der Task tot. Der Neuaufbau nutzt bewusst denselben Weg wie
/// `cue()`/`take()` (`replace_slot`/`build_mxf_branch`), der in dieser
/// Sitzung bereits über 18 Zyklen hinweg live verifiziert wurde (Nachtrag
/// 157) — kein neuer, unabhängig zu verifizierender Codepfad. Gilt für
/// `Seek`, `Step` UND den Shuttle-Tick gleichermaßen (alle drei rufen
/// diese Funktion statt `seek_to` direkt).
fn seek_onair_with_revive(active: &mut ActivePipeline, target_ms: u64) {
    let slot = if active.onair_slot.load(Ordering::Relaxed) == Slot::A.code() {
        Slot::A
    } else {
        Slot::B
    };
    let Some(branch) = active.branches.get(&slot) else { return };
    let Some(demux) = branch.demux.clone() else {
        // Leerlaufzweig (`build_empty_branch`, kein Datei-Decode) — nichts zu seeken.
        return;
    };
    let source = branch.source.clone();
    // `branch`-Ausleihe endet hier (letzte Verwendung oben) — ab jetzt
    // wieder frei für die `&mut active`-Aufrufe unten (`replace_slot`).

    let before_pos = query_position_ms(&demux);
    seek_to(&demux, target_ms);
    // Live-Test-Fund: ein lebendiger Task reagiert auf einen Seek nahezu
    // sofort (<100ms bis sich die Position bewegt) — 250ms Toleranz
    // reicht für eine zuverlässige Erkennung, ohne Jog/Shuttle spürbar zu
    // verlangsamen.
    std::thread::sleep(Duration::from_millis(250));
    let after_pos = query_position_ms(&demux);
    let seek_was_needed = before_pos != Some(target_ms as i64);
    let stuck = seek_was_needed && before_pos.is_some() && after_pos == before_pos;
    if !stuck {
        return;
    }

    eprintln!(
        "omp-mxf-player: Seek auf Slot {slot:?} (Ziel {target_ms}ms) wirkungslos — mxfdemux-Task vermutlich nach EOS gestoppt, baue Zweig neu auf (Nachtrag 159)"
    );
    if let Err(e) = replace_slot(active, slot, &source) {
        eprintln!("omp-mxf-player: Zweig-Neuaufbau für Seek fehlgeschlagen: {e}");
        return;
    }
    if let Some(new_demux) = active.branches.get(&slot).and_then(|b| b.demux.as_ref()) {
        seek_to(new_demux, target_ms);
    }
}
