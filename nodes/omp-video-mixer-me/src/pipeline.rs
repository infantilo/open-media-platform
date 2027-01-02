//! GStreamer-Pipeline von `omp-video-mixer-me` (`UMSETZUNG.md` C10,
//! `ARCHITECTURE.md` §13.1) — Crossfade-/DVE-/Keyer-Topologie aus
//! PIPELINE CONTROLLERs `MasterPipeline.js` übernommen (nicht neu
//! erfunden, `UMSETZUNG.md` §0 Punkt 9): `isel` = Programm-Bus (fg),
//! `isel_bg` = Preset-Mirror (bg, während einer Transition sichtbar),
//! `compositor` mit fg auf `zorder=2` über bg auf `zorder=1`, ein
//! Keyer-Layer ganz oben (`KEYER_Z`, über den PIPs). Jeder Eingang wird zweimal per
//! `MxlVideoInput` gelesen (einmal für `isel`, einmal für `isel_bg`) —
//! Spiegel des Vorbilds, das denselben `intervideosrc`-Kanal zweimal
//! liest; MXLs Ring-Buffer ist für mehrere unabhängige Reader ausgelegt
//! (bereits produktiv: `omp-viewer` + `omp-switcher` lesen denselben
//! `omp-source`-Flow prozessübergreifend).
//!
//! **Vereinfachung ggü. dem Vorbild:** dort werden DVE-Box/Alpha über
//! zusätzliche `videobox`/`alpha`-Elemente gesetzt, weil die dortige
//! JS-Bindung (`gst-kit`) `GstCompositorPad`-Properties nur zur Parse-Zeit
//! setzen kann (Kommentar dort: „kann NICHT zur Laufzeit setzen"). Diese
//! Einschränkung gilt für `gstreamer-rs` nicht (siehe `gst-inspect-1.0
//! compositor`: `xpos`/`ypos`/`width`/`height`/`alpha`/`zorder` sind alle
//! `controllable`, zur Laufzeit setzbar) — hier direkt als Properties auf
//! den `comp`-Request-Pads gesetzt, keine Zusatzelemente nötig.
//!
//! **Crosspoint-Semantik:** `select(senderId)` setzt nur die
//! Preset-Bus-Auswahl, ändert das Programmbild nicht. `cut()` schaltet
//! Preset sofort hart auf Programm. `autoTrans()` überblendet über die
//! per `crosspoint.setTransRate` gewählte Dauer (Bug 4, vormals fest auf
//! `TRANS_DURATION_MS`/25 Frames verdrahtet, s. `DEFAULT_TRANS_RATE_FRAMES`
//! /`frames_to_ms`) in `STEP_MS`-Schritten (40ms ≙ eine Bildperiode
//! @25fps, wie im Vorbild). Läuft bereits eine Transition, werden weitere
//! `cut()`/`autoTrans()`-Aufrufe ignoriert (`fading`-Sperre) — ausreichend
//! fürs manuelle Bedienen; alles darüber hinaus (Warteschlange, weitere
//! Transitionsarten) ist wie volle DVE/Keyer-Tiefe Community-Scope
//! (`UMSETZUNG.md` C10). **Transitionsarten (`TransKind`, Nutzerauftrag
//! 2026-09-29):** Mix, V-Fade (über Schwarz), Slide (neues Bild fährt über
//! das stehende alte) und Push (neues Bild schiebt das alte hinaus) je in
//! vier Richtungen — ausschließlich über Alpha und `xpos`/`ypos` der
//! Compositor-Pads (sofort wirksam, KEINE Caps-Änderung, kein Element in
//! der Signalkette). Gilt für AUTO und den manuellen T-Bar gleichermaßen
//! (`apply_transition_frame`).
//!
//! **Bewusst KEIN Crop-Wipe (Freeze-Ursache, 2026-09-29):** ein erster Wurf
//! nutzte `videocrop` vor den Compositor-Pads (echte Wipe-Kanten). Jede
//! `videocrop`-Property-Änderung schickt aber ein RECONFIGURE stromaufwärts
//! bis in die GETEILTE Quellenkette (`appsrc`→`videoconvert`→…→`tee`);
//! scheitert dort die Neuverhandlung auch nur einmal transient
//! (`videoconvert: not negotiated`), stoppt `appsrc` dauerhaft
//! (`streaming stopped, reason not-negotiated`) — der Eingang liefert nie
//! wieder ein Bild, der PGM-Ausgang friert bei Umschalten auf ihn ein.
//! Regel: in dieser Pipeline nie zur Laufzeit etwas tun, das Caps neu
//! verhandelt (Crop/Scale-Elemente umparametrieren, Relink).
//!
//! **Keyer:** kein Chroma-/Luma-Keying eines externen Eingangs (dafür
//! fehlt im Dev-Sandbox mangels Kamera/Greenscreen-Footage ein
//! sinnvolles Testsignal, `UMSETZUNG.md` §0 Punkt 7), sondern ein
//! DSK-artiger fester Farbflächen-Layer (`videotestsrc
//! pattern=solid-color`), per/via `keyer.setEnabled` ein-/ausblendbar —
//! deckt exakt die C10-Verifikation „Farbfläche über Hintergrund" ab.
//!
//! **Kapitel 15 Teil 3 (Rest 2) rückgebaut (2026-07-23, Viewer-Freeze-
//! Untersuchung):** dieses Modul hatte bis 2026-07-23 einen reaktiven
//! Highres/Lowres-Hot-Swap für nicht-selektierte Eingänge (Pad-Block-
//! Relink zur Laufzeit, analog `omp-switcher::swap_input_resolution`).
//! Nutzerreport "friert nach mehrmaligem Umschnitt zwischen zwei Quellen
//! und Schwarz irgendwann ein" live reproduziert (zwei `omp-source`,
//! Mixer, Viewer, wiederholtes `crosspoint.take` zwischen beiden Quellen
//! und Schwarz — bereits bei realistischem Bedien-Tempo, nicht nur unter
//! künstlichem Dauerfeuer): `comp`s Ausgang blieb nach einer Highres-
//! Promotion permanent auf dem letzten Bildinhalt eingefroren (per
//! `mxl-info` bestätigt — die MXL-Ausgangs-Flow lief mit gesundem,
//! kontinuierlich wachsendem Head-Index weiter, nur der tatsächliche
//! Pixelinhalt änderte sich nie mehr), exakt das seit 2026-07-22 als
//! „Restproblem, NICHT behoben" dokumentierte, nie root-gecauste
//! Verhalten dieses Hot-Swaps (mehrere GStreamer-interne Hypothesen
//! bereits damals geprüft und verworfen, s. `docs/decisions.md`
//! Nachtrag 65). Ein zweiter, unabhängiger Bug im selben Mechanismus
//! (Pad-Wiederverwendung über beliebig viele Swaps ohne
//! `release_request_pad`) wurde in derselben Untersuchung gefunden und
//! wäre für sich genommen behebbar gewesen (Fix kurz im Einsatz: pro
//! Swap einen frischen Pad anfordern) — angesichts des UNGELÖSTEN
//! ersten Bugs im selben Mechanismus aber witzlos, PGM darf niemals
//! einfrieren.
//!
//! **Entscheidung:** die gesamte reaktive Demote/Promote-Maschinerie
//! (`swap_input_resolution`, `retarget_branch`, `promote_to_highres`,
//! `demote_fg_to_lowres`, `demote_bg_to_lowres`, `demote_to_lowres`,
//! `InputBranch::open_flow_id`) ist ersatzlos entfernt. Jeder Zweig
//! bleibt ab jetzt für seine gesamte Lebensdauer in Highres — exakt das
//! bereits seit der „Highres-Start"-Entscheidung vom 2026-07-22 für den
//! initialen Aufbau geltende Verhalten, jetzt einfach dauerhaft statt nur
//! am Build. Ein `SetInputs`-Rebuild (Quellenmenge ändert sich) baut
//! ohnehin schon immer alle Zweige komplett neu auf (nachweislich
//! zuverlässig, s. damalige Doku) — dieser Pfad bleibt der EINZIGE Weg,
//! wie sich der von einem Zweig gelesene Flow noch ändert. Bewusst
//! aufgegeben: die Bandbreiten-/CPU-Einsparung aus Kapitel 15 Teil 2/3
//! für nicht-selektierte Mixer-Eingänge (PGM-Zuverlässigkeit hat
//! Vorrang) — `main.rs`s `activateLowresPreview`/`releaseLowresPreview`-
//! Aktivierung und `DiscoveredInput::lowres_sender_id`/`lowres_flow_id`
//! sind im selben Zug entfernt, da dieses Modul die Lowres-Flows nun nie
//! mehr liest. `omp-switcher`/`omp-multiviewer` sind NICHT betroffen
//! (jeweils eigener, unabhängiger Mechanismus, s. dortige Moduldoku).
//!
//! Unverändert: während einer laufenden `autoTrans()` zeigt
//! `comp_bg_pad` das **ausgehende** Bild noch sichtbar (Alpha rampt erst
//! über die gewählte Rampendauer von 1 auf 0), `isel_bg`s aktiver Pad
//! wechselt erst am Ende des Fades (`spawn_autotrans`) auf den neuen
//! Eingang.

/// z-Ordnung des Keyers/DSK im Compositor: über allen PIP-Slots (4 + Slot, Fokus 200, s. `pipstate::FOCUS_Z`).
const KEYER_Z: u32 = 1000;

use std::collections::{HashMap, HashSet};
use std::sync::atomic::{AtomicBool, AtomicU8, AtomicU64, AtomicUsize, Ordering};
use std::sync::mpsc::{Receiver, Sender};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use gst::prelude::*;
use gstreamer as gst;

use crate::pip::PipPose;
use omp_mediaio::Output;
use omp_mediaio::mxl::{MxlContext, MxlVideoInput, MxlVideoOutput, ReadFormat};
use tokio::sync::mpsc::UnboundedSender;
use tokio::sync::oneshot;

/// Fallback, falls `main.rs` keine `OMP_WIDTH`/`OMP_HEIGHT`-Umgebungs-
/// variable findet (Kapitel 15, docs/END-GOAL-FEATURES.md §15.3c,
/// 2026-07-17: Workflow-Auflösungs-Setting) — `Config::width`/`height`
/// tragen den tatsächlich verwendeten Wert, diese Konstanten sind nur
/// noch der Default dafür, keine feste Pipeline-Vorgabe mehr.
pub const DEFAULT_WIDTH: u32 = 1280;
pub const DEFAULT_HEIGHT: u32 = 720;
pub const FRAMERATE_NUMERATOR: u32 = 25;
pub const FRAMERATE_DENOMINATOR: u32 = 1;

/// Eine Bildperiode @25fps — Animationsschrittweite für `autoTrans()`,
/// identisch zu PIPELINE CONTROLLERs `STEP_MS`.
const STEP_MS: u64 = 40;

/// `crosspoint.transRate` (Bug 4, vormals ausgegraut, s.
/// `../ui/bundle.js`-Moduldoku "K3-Teil-2"): Default-Rate, bis der
/// Operator eine der vier UI-Tasten (6f/12f/25f/50f) wählt. 25 Frames
/// @25fps ≙ 1000ms — bewusst identisch zum bisherigen festen
/// `TRANS_DURATION_MS`, damit sich am Standardverhalten nichts ändert.
pub const DEFAULT_TRANS_RATE_FRAMES: u32 = 25;

/// Rechnet eine Bildanzahl (`crosspoint.transRate`, an der aktuellen
/// `FRAMERATE_NUMERATOR`/`_DENOMINATOR` gemessen) in eine Millisekunden-
/// Dauer für `spawn_autotrans` um.
fn frames_to_ms(frames: u32) -> u64 {
    frames as u64 * 1000 * FRAMERATE_DENOMINATOR as u64 / FRAMERATE_NUMERATOR as u64
}

/// Art der Überblendung (`crosspoint.transType`), s. Moduldoku.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum TransKind {
    Mix,
    /// Ausgehendes Bild blendet auf Schwarz, dann blendet das neue auf.
    VFade,
    /// Fade-Cut: das ausgehende Bild blendet über die ganze Dauer auf Schwarz, danach steht das neue hart da.
    FadeCut,
    /// Cut-Fade: hart auf Schwarz, dann blendet das neue Bild über die ganze Dauer auf.
    CutFade,
    /// Slide: das neue Bild fährt über das stehende alte. Pfeil = Bewegungsrichtung.
    SlideR,
    SlideL,
    SlideD,
    SlideU,
    /// Push: das neue Bild schiebt das alte in dieselbe Richtung hinaus.
    PushR,
    PushL,
    PushD,
    PushU,
    /// Paternoster (Kapitel 90.3): beide Bilder laufen im Fenster (`crosspoint.setTransWindow`, meist die Zone einer
    /// Rahmen-Grafik) wie Kabinen vertikal aneinander vorbei. Ohne Fenster wie Push über das ganze Bild.
    PaternosterU,
    PaternosterD,
}

impl TransKind {
    const ALL: [TransKind; 14] = [
        Self::Mix,
        Self::VFade,
        Self::FadeCut,
        Self::CutFade,
        Self::SlideR,
        Self::SlideL,
        Self::SlideD,
        Self::SlideU,
        Self::PushR,
        Self::PushL,
        Self::PushD,
        Self::PushU,
        Self::PaternosterU,
        Self::PaternosterD,
    ];

    pub fn from_name(name: &str) -> Option<Self> {
        Self::ALL.iter().copied().find(|k| k.name() == name)
    }

    pub fn name(self) -> &'static str {
        match self {
            Self::Mix => "mix",
            Self::VFade => "vfade",
            Self::FadeCut => "fadecut",
            Self::CutFade => "cutfade",
            Self::SlideR => "slideR",
            Self::SlideL => "slideL",
            Self::SlideD => "slideD",
            Self::SlideU => "slideU",
            Self::PushR => "pushR",
            Self::PushL => "pushL",
            Self::PushD => "pushD",
            Self::PushU => "pushU",
            Self::PaternosterU => "paternosterU",
            Self::PaternosterD => "paternosterD",
        }
    }

    fn from_u8(v: u8) -> Self {
        Self::ALL.get(v as usize).copied().unwrap_or(Self::Mix)
    }

    fn to_u8(self) -> u8 {
        Self::ALL.iter().position(|k| *k == self).unwrap_or(0) as u8
    }

    /// Bewegungsrichtung als Einheitsvektor (x, y) für Slide/Push, sonst `None`.
    fn direction(self) -> Option<(i32, i32)> {
        match self {
            Self::SlideR | Self::PushR => Some((1, 0)),
            Self::SlideL | Self::PushL => Some((-1, 0)),
            Self::SlideD | Self::PushD | Self::PaternosterD => Some((0, 1)),
            Self::SlideU | Self::PushU | Self::PaternosterU => Some((0, -1)),
            _ => None,
        }
    }

    fn is_push(self) -> bool {
        matches!(self, Self::PushR | Self::PushL | Self::PushD | Self::PushU | Self::PaternosterU | Self::PaternosterD)
    }
}

/// Diagnose (env `OMP_MXL_DEBUG`): zählt Puffer an ausgewählten Pads und gibt
/// alle 2 s die Deltas aus. Nur zur Freeze-Analyse, ohne Wirkung wenn nicht gesetzt.
static DBG_COUNTERS: std::sync::Mutex<Vec<(String, Arc<AtomicU64>, u64)>> = std::sync::Mutex::new(Vec::new());
static DBG_THREAD: std::sync::Once = std::sync::Once::new();

fn dbg_probe(pad: &gst::Pad, label: String) {
    if std::env::var("OMP_MXL_DEBUG").is_err() {
        return;
    }
    let counter = Arc::new(AtomicU64::new(0));
    let c = counter.clone();
    pad.add_probe(gst::PadProbeType::BUFFER, move |_, _| {
        c.fetch_add(1, Ordering::Relaxed);
        gst::PadProbeReturn::Ok
    });
    DBG_COUNTERS.lock().expect("lock").push((label, counter, 0));
    DBG_THREAD.call_once(|| {
        std::thread::spawn(|| loop {
            std::thread::sleep(Duration::from_secs(2));
            let mut v = DBG_COUNTERS.lock().expect("lock");
            let mut out = String::new();
            for (label, counter, last) in v.iter_mut() {
                let now = counter.load(Ordering::Relaxed);
                if now != *last || label.contains("comp-out") {
                    out.push_str(&format!(" {label}=+{}", now - *last));
                }
                *last = now;
            }
            if !out.is_empty() {
                eprintln!("PIPEDBG{out}");
            }
        });
    });
}

/// Feste DSK-Farbfläche des Keyers (ARGB, big-endian, wie
/// `videotestsrc::foreground-color`): kräftiges Magenta, im Viewer klar
/// vom SMPTE-/Quellbild unterscheidbar.
const KEYER_COLOR_ARGB: u32 = 0xFFFF00FF;

/// Wie beim Switcher (C7): Reader-/Writer-Threads setzen bei `Drop` nur
/// ein Stop-Flag, kein `JoinHandle`. Vor dem Öffnen eines neuen
/// `MxlVideoOutput`-Writers auf denselben `flow_id` (Rebuild) kurz warten,
/// damit nicht zwei Writer-Threads überlappend schreiben.
const OLD_WRITER_DRAIN: Duration = Duration::from_millis(300);

/// Nutzerreport 2026-07-30: "source->scaler->videomixer m/e schaltet
/// scaler nicht auf pgm, PGM ist schwarz". Root Cause per Log-Analyse
/// gefunden (nicht geraten, `UMSETZUNG.md` §0 Punkt 9): ein frisch
/// gestarteter Scaler ist manchmal schon per IS-04 als Sender discoverbar,
/// bevor sein MXL-Flow für andere Prozesse tatsächlich lesbar ist
/// (`get_flow_def` liefert "Flow not found") — `build_one_input` überspringt
/// diesen einen Eingang dann korrekt (kein Pipeline-Abschuss), aber
/// `inputs_changed` verglich bisher nur die Sender-ID-MENGE: bleibt die
/// Menge über den nächsten Poll (alle 2s) unverändert, fand nie wieder ein
/// Rebuild-Versuch statt — der Eingang blieb für die gesamte Lebensdauer
/// der Pipeline dauerhaft schwarz, PGM sprang beim Auswählen auf BLK
/// zurück. Fix unten: fehlende Eingänge werden jetzt unabhängig von der
/// ID-Mengen-Änderung auf jedem Leerlauf-Tick erneut versucht.
///
/// Nachtrag (Kapitel 6 Teil 7 Live-Verifikation, Bug 2, 2026-09-11): ein
/// zunächst hier eingebautes FESTES Retry-Budget (`MISSING_INPUT_RETRIES`,
/// ~2.5s) reichte für diese ursprüngliche Diagnose (kurze Registrierungs-
/// Race) aus, ist aber zu kurz für den viel häufigeren Fall bei
/// `omp-channel-player`: dessen NMOS-Sender wird sofort beim Prozessstart
/// registriert, sein MXL-Output-Flow (`MxlVideoOutput`) aber laut
/// `pipeline::run()` erst beim ERSTEN `load()`-Aufruf tatsächlich angelegt
/// (`create_flow_writer`) — bis dahin liefert `get_flow_def` dauerhaft
/// "Flow not found". Liegt zwischen Workflow-Start und dem ersten
/// `cue`/`take` (z. B. via `omp-playout-automation`) mehr als ~2.5s, lief
/// das Budget aus, BEVOR der Flow existierte — der Eingang blieb bis zur
/// nächsten echten Sender-ID-Mengenänderung dauerhaft schwarz, exakt das
/// live beobachtete Symptom (`crosspoint.programInput` bleibt nach
/// `cut`/`take`/`autoTrans` leer, `presetInput` aber korrekt). Live per
/// `/proc/<pid>/fd` verifiziert: der Channel-Player öffnet vor dem ersten
/// `load()` buchstäblich keine MXL-Dateien. Fix: kein festes Budget
/// mehr — solange ein Eingang fehlt, wird auf JEDEM Leerlauf-Tick erneut
/// versucht (kostet nur dann etwas, wenn tatsächlich ein Eingang fehlt),
/// bis der Flow lesbar wird oder sich die Sender-ID-Menge ändert.

pub struct Config {
    pub domain: String,
    /// Ein Flow-ID je M/E-Ebene (Nutzerwunsch 2026-08-14: "jede
    /// Mischerebene soll eigenen Output erzeugen") — Länge = Anzahl
    /// Ebenen, `main.rs` erzeugt sie 1:1 mit den registrierten
    /// `SenderSpec`s. Länge 1 = unverändertes Vor-Ebenen-Verhalten.
    pub flow_ids: Vec<String>,
    /// Flow-IDs der Vorschau-Ausgänge (PST), je Ebene; leer = kein Vorschau-Ausgang (`OMP_MIXER_PST_OUTPUT`, ab Werk aus).
    pub pst_flow_ids: Vec<String>,
    pub label: String,
    pub width: u32,
    pub height: u32,
    /// Bugliste 2026-09-25 #7: einmal beim Node-Start ermittelt
    /// (`omp_mediaio::hwaccel::HwAccel::probe()` in `main.rs`), hier nur
    /// durchgereicht — kein wiederholter Selbsttest pro Pipeline-Aufbau.
    pub hwaccel: omp_mediaio::hwaccel::HwAccel,
    /// Freeze-Speicher (s. `StillStore`).
    pub stills: StillStore,
    /// Kapitel 87: PIP-Slots je Ebene (feste Reserve, kein Pad-Umbau im Betrieb) und wie viele davon (ab Slot 0)
    /// ein Transform-Element für Trapez/Rotation tragen.
    pub pip_slots: usize,
    pub pip_2d_slots: usize,
}

/// Standbild ("Freeze") eines PGM-Bildes: RGBA in Mischer-Auflösung, Zeile für Zeile ohne Padding.
pub struct Still {
    pub width: u32,
    pub height: u32,
    pub rgba: Vec<u8>,
}

/// Geteilter Speicher aller Freezes (Schlüssel = Freeze-ID); `main.rs` lädt/speichert, die Pipeline liest.
pub type StillStore = Arc<Mutex<HashMap<String, Arc<Still>>>>;

/// Präfix von Flow-/Sender-ID eines Freezes: `freeze:<id>`. So erscheint ein Freeze wie eine normale Quelle.
pub const FREEZE_PREFIX: &str = "freeze:";

#[derive(Debug, Clone)]
pub struct DiscoveredInput {
    pub sender_id: String,
    pub label: String,
    pub flow_id: String,
    /// IS-04-`device_id` des Senders — Grundlage für die Sender→Device→
    /// Node-Auflösung, die `main.rs` fürs Tally-Event braucht (Tally
    /// zielt auf die Node-Kachel, Discovery liefert nur `device_id`).
    pub device_id: String,
    /// Auflösung/Bildrate des Quell-Flows laut Registry (None, falls der
    /// Flow keine trägt) — Grundlage der Formatabweichungs-Anzeige.
    pub format: Option<omp_node_sdk::is04::VideoFormat>,
}

/// Ein per NMOS-Device gefundenes Fill+Key-Senderpaar (`main.rs::
/// discover_keyfill`) — Kandidat für den Keyer-DSK-Eingang (§13.1 „Keyer:
/// Chroma/Luma/DSK"). Klarstellung ARCHITECTURE.md 2026-07-12: „ein DSK
/// ist signalflusstechnisch nichts anderes als ein Keyer, der den
/// Programmbus als Hintergrund nimmt und OGrafs Ausgang als Quelle
/// wählt" — `omp-ograf` (Kapitel 5) veröffentlicht genau ein solches Paar
/// (`<Label> Fill` + `<Label> Key`, beide `video/v210`, s. dortige
/// Moduldoku „Teil 2 (Mixer-DSK-Anschluss) compositiert beide
/// zusammen") pro Grafik-Instanz; jede künftige CG-Quelle mit derselben
/// Sender-Namenskonvention wird automatisch mit erkannt.
#[derive(Debug, Clone)]
pub struct DiscoveredKeyFill {
    pub device_id: String,
    /// Basis-Label ohne " Fill"-Suffix (z. B. "OGraf Grafik (27396541)"),
    /// fürs UI-Dropdown.
    pub label: String,
    pub fill_sender_id: String,
    pub fill_flow_id: String,
    pub key_sender_id: String,
    pub key_flow_id: String,
}

#[derive(Debug, Clone, Copy, PartialEq)]
pub struct DveBox {
    pub x: i32,
    pub y: i32,
    pub width: i32,
    pub height: i32,
}

impl DveBox {
    pub fn full_frame(width: u32, height: u32) -> Self {
        DveBox {
            x: 0,
            y: 0,
            width: width as i32,
            height: height as i32,
        }
    }
}

impl Default for DveBox {
    fn default() -> Self {
        DveBox::full_frame(DEFAULT_WIDTH, DEFAULT_HEIGHT)
    }
}

pub enum Event {
    Error(String),
    /// Ergebnis von `capture_freeze`: Standbild liegt (Ok) im `StillStore` oder der Grund (Err).
    FreezeCaptured { id: String, result: Result<(), String> },
    /// Positives Gegenstück zu `Error` für den Missing-Input-Retry
    /// (Nachtrag 2026-09-13, Root-Cause-Session "mixer recovery bug"):
    /// der Retry-Erfolg selbst wurde bisher NIRGENDS geloggt — nur der
    /// letzte Fehlschlag blieb für den Rest der Pipeline-Lebensdauer als
    /// letzte Zeile im rohen stdout-Log stehen (BCP-008-Status im
    /// Diagnose-Cockpit räumt korrekt auf, s. `report_missing_inputs`,
    /// aber ein Operator, der nur `docker logs`/rohes stdout beobachtet,
    /// hielt die Pipeline deshalb für dauerhaft hängen, obwohl PGM längst
    /// wieder lief — live per `mxl-info` widerlegt, s. `docs/decisions.md`).
    Info(String),
    /// Programm hat wirklich umgeschaltet (nach `cut()` sofort, nach
    /// `autoTrans()` bei Transitionsbeginn — Tally soll im selben Moment
    /// rot werden, in dem der Operator die Aktion auslöst, nicht erst
    /// wenn die Überblendung optisch fertig ist). `level` (Nutzerwunsch
    /// 2026-08-14, "M/E-Ebenen"): 0-basierter Ebenen-Index, immer 0 bei
    /// genau einer Ebene (unverändertes Vor-Ebenen-Verhalten).
    ProgramChanged {
        level: usize,
        previous: Option<String>,
        current: Option<String>,
    },
    PresetChanged {
        level: usize,
        preset: Option<String>,
    },
    /// Pose eines PIP-Slots hat sich geändert (Kapitel 87).
    DveBoxChanged {
        level: usize,
        slot: usize,
        pose: PipPose,
    },
    /// Manueller T-Bar (`docs/END-GOAL-FEATURES.md` §3.4 Teil 2,
    /// Nutzerauftrag 2026-09-04): Live-Position der laufenden/zuletzt
    /// abgeschlossenen Transition, 0..1 — s. `Command::
    /// SetTransitionPosition`-Doku für die Endpunkt-Semantik.
    TransitionPositionChanged {
        level: usize,
        position: f64,
    },
    KeyerChanged {
        level: usize,
        enabled: bool,
    },
    /// PIP-Layer (Nutzerwunsch 2026-07-22, s. Moduldoku "PIP als
    /// eigenständiger Layer") — gleiches Muster wie `KeyerChanged`.
    PipChanged {
        level: usize,
        slot: usize,
        enabled: bool,
    },
    /// z-Wert (Compositor-Ebenenreihenfolge) eines PIP-Slots hat sich geändert.
    PipZChanged {
        level: usize,
        slot: usize,
        z: u32,
    },
}

enum Command {
    /// Geplanter Befehl (Kap. 31.4): der Befehls-Thread wartet auf den Puffer mit TAI-Zeitmarke `at`
    /// (Alter der Ziel-Quelle am Selektor eingerechnet) und führt dann `inner` aus.
    At(u64, u64, Box<Command>),
    /// Wechsel für diesen Zeitpunkt vormerken (`takeAt`), s. [`Plans`].
    Plan(u64, Box<Command>),
    /// Der am Compositor geplante harte Wechsel ist erfolgt (Ebene, neue Quelle).
    FlipDone(usize, Option<String>),
    /// Nach dem Einlaufen des Vordergrund-Zweigs: Bild von Hintergrund auf Vordergrund zurücklegen.
    FlipSettle(usize, Option<String>, u32),
    /// Vom jetzigen Programm (Ebene) ab diesem Ursprungszeitpunkt (TAI ns) kein Bild mehr zeigen: sein letztes erlaubtes Bild
    /// bleibt bis zum geplanten Wechsel stehen.
    HoldOld(usize, u64),
    SetInputs(Vec<DiscoveredInput>),
    /// Make-before-break bei einem Quellen-Umzug: (alter Sender, neuer Sender)-Paare. Der neue Zweig wird warm
    /// gehalten und übernimmt Programm/Preset des alten, sobald er Bilder liefert; erst danach verschwindet der alte.
    ReplaceInputs(Vec<(String, String)>),
    SelectPreset(usize, Option<String>),
    /// `force` = auch auf eine Quelle ohne Bild schalten (Automation: ihr Flow entsteht oft erst beim Laden).
    Cut(usize, bool),
    Take(usize, Option<String>),
    AutoTrans(usize, bool),
    /// Manueller T-Bar (`docs/END-GOAL-FEATURES.md` §3.4 Teil 2): `f64` ist
    /// die Zielposition 0..1, s. `PipelineHandle::set_transition_position`-
    /// Doku für die Endpunkt-Semantik (Abbruch bei <=0, Commit bei >=1).
    SetTransitionPosition(usize, f64),
    SetDveBox(usize, usize, PipPose),
    ResetDve(usize, usize),
    SetPipZ(usize, usize, u32),
    SetKeyerEnabled(usize, bool),
    SetKeyFillInputs(Vec<DiscoveredKeyFill>),
    SetKeyerSource(usize, Option<String>),
    /// Wiederherstellung: Keyer-Quelle über den Namen (Basis-Label) wählen; die Sender-ID wird bei jeder Discovery neu aufgelöst.
    SetKeyerLabel(usize, String),
    SetPipEnabled(usize, usize, bool),
    SetPipSource(usize, usize, Option<String>),
    /// Freeze: letztes PGM-Bild der Ebene als Standbild unter dieser ID im `StillStore` ablegen.
    CaptureFreeze(usize, String),
    /// PIP-Fahrt (Nutzerauftrag 2026-09-29): setzt die Box sofort auf
    /// `from`, fährt in `duration_ms` (Ease in/out) nach `to`; mit
    /// `then_disable` wird PIP am Ende ausgeschaltet.
    ///
    /// Kapitel 87: je Slot. `from == None` startet an der **tatsächlich angezeigten** Pose (wichtig, wenn eine Fahrt
    /// mitten in einer anderen umgekehrt wird). `z_during` gilt ab Fahrtbeginn, `z_after` nach dem Ende (Fokusfahrt:
    /// nach oben, danach wieder auf den Szenenwert).
    PipAnimate {
        level: usize,
        slot: usize,
        from: Option<PipPose>,
        to: PipPose,
        duration_ms: u64,
        then_disable: bool,
        z_during: Option<u32>,
        z_after: Option<u32>,
    },
}

#[derive(Clone)]
pub struct PipelineHandle {
    commands: Sender<Command>,
    /// S. `omp-switcher::pipeline::PipelineHandle::flowed` — gleiche
    /// Begründung (Rebuild bei jeder Quellenmengen-Änderung, C10 folgt
    /// demselben Discovery-Muster wie C7). Ein Eintrag je M/E-Ebene
    /// (Nutzerwunsch 2026-08-14) — Index 0 bei genau einer Ebene
    /// unverändert wie vor diesem Feature.
    flowed: Arc<Mutex<Vec<Option<Arc<AtomicBool>>>>>,
    /// Letztes PGM-Bild je Ebene (für den PGM-Monitor, `monitor.rs`); wird nach jedem Neuaufbau ersetzt.
    frames: Arc<Mutex<Vec<Arc<Mutex<Option<gst::Sample>>>>>>,
    /// Eingänge ohne lesbaren Flow.
    missing: Arc<Mutex<Vec<String>>>,
    /// output_delay (D8 Teil 3, ARCHITECTURE.md §15.1 Punkt 3/4): anders
    /// als `flowed` bewusst KEIN `Mutex<Option<...>>>`, das bei jedem
    /// Rebuild neu belegt wird — dieselben `Arc`s werden bei jedem
    /// Rebuild erneut in `MxlVideoOutput::new` hineingereicht (s.
    /// `build()`), bleiben also über Input-Set-Änderungen hinweg stabil,
    /// exakt wie bei `omp-scaler::pipeline::PipelineHandle::output_delay`.
    /// Ein Eintrag je Ebene.
    output_delays: Vec<Arc<AtomicU64>>,
    /// `crosspoint.transRate` (Bug 4): wie `output_delay` ein reiner
    /// atomarer Store statt eines `Command` — die Rate wird beim nächsten
    /// `AutoTrans` gelesen, kein Pipeline-Neuaufbau nötig, s.
    /// `set_trans_rate`. Ein Eintrag je Ebene.
    trans_rate_ms: Vec<Arc<AtomicU64>>,
    /// `crosspoint.transType`: wie `trans_rate_ms` ein atomarer Store,
    /// gelesen beim Start von AUTO bzw. bei jedem T-Bar-Schritt.
    trans_kind: Vec<Arc<AtomicU8>>,
    /// Paternoster-Fenster je Ebene (Kapitel 90.3).
    trans_window: Vec<Arc<Mutex<Option<[i32; 4]>>>>,
    /// Option je Ebene (Nutzerwunsch 2026-10-15): nach CUT, AUTO und einem
    /// abgeschlossenen T-Bar-Zug wird das bisherige Programm zum neuen
    /// Preset (PGM/PST tauschen, wie "flip-flop" am Hardware-Pult). Ein
    /// Hot-Take auf dem PGM-Bus und geplante (`takeAt`) Wechsel lassen
    /// das Preset unverändert.
    swap_on_transition: Vec<Arc<AtomicBool>>,
    /// „Next Transition“ je Ebene (Bitmaske `NEXT_*`): welche Ebenen CUT/AUTO/T-Bar gemeinsam umschalten.
    next_layers: Vec<Arc<AtomicU8>>,
    /// Anzahl angekündigter, noch nicht abgeschlossener Quellenwechsel (`replace_inputs`).
    handover_pending: Arc<AtomicUsize>,
}

impl PipelineHandle {
    /// Kündigt Quellenwechsel an (Host-Wartung). Zählt sofort hoch, damit `handover_pending()` ohne Race
    /// schon vor der Verarbeitung im Pipeline-Thread `true` meldet.
    pub fn replace_inputs(&self, pairs: Vec<(String, String)>) {
        if pairs.is_empty() {
            return;
        }
        self.handover_pending.fetch_add(pairs.len(), Ordering::AcqRel);
        let _ = self.commands.send(Command::ReplaceInputs(pairs));
    }

    pub fn handover_pending(&self) -> bool {
        self.handover_pending.load(Ordering::Acquire) > 0
    }

    /// "media-ready" (ARCHITECTURE.md §5 Punkt 6, UMSETZUNG.md D5-prep-2): der
    /// Programm-Ausgang produziert immer etwas (mindestens Schwarzbild),
    /// wird also i. d. R. kurz nach jedem (Re-)Build `true`. Bei mehreren
    /// Ebenen (Nutzerwunsch 2026-08-14) erst `true`, wenn ALLE Ebenen
    /// liefern — der Node insgesamt ist erst dann wirklich "bereit",
    /// nicht schon, wenn nur eine seiner mehreren registrierten
    /// NMOS-Sender lebt.
    pub fn media_ready(&self) -> bool {
        self.flowed
            .lock()
            .expect("lock poisoned")
            .iter()
            .all(|f| f.as_ref().is_some_and(|f| f.load(Ordering::Relaxed)))
    }

    /// `setOutputDelay` (D8 Teil 3) — reiner atomarer Store, kein
    /// Pipeline-Neuaufbau nötig. `level` außerhalb des gültigen Bereichs
    /// (z. B. Orchestrator ruft mit veraltetem Ebenen-Count) wird still
    /// ignoriert statt zu panicen — dieselbe Toleranz wie überall sonst
    /// hier gegenüber Timing-Racen.
    pub fn set_output_delay(&self, level: usize, frames: u64) {
        if let Some(d) = self.output_delays.get(level) {
            d.store(frames, Ordering::Relaxed);
        }
    }

    pub fn set_inputs(&self, inputs: Vec<DiscoveredInput>) {
        let _ = self.commands.send(Command::SetInputs(inputs));
    }

    pub fn select_preset(&self, level: usize, sender_id: Option<String>) {
        let _ = self.commands.send(Command::SelectPreset(level, sender_id));
    }

    /// Gemeinsamer Schaltzeitpunkt (Kap. 31.4): `at_tai_ns` ist ein absoluter
    /// TAI-Zeitpunkt (ns). Liegt er in der Zukunft, schaltet der Mischer erst, wenn der Puffer mit dieser
    /// Zeitmarke den Selektor erreicht (Alter der Quelle eingerechnet); sonst sofort.
    /// Die Wartezeit liegt in einem eigenen Thread — der Command-Thread bleibt frei.
    fn send_at(&self, at_tai_ns: Option<u64>, cmd: Command) {
        match at_tai_ns {
            Some(at) if at > omp_mediaio::timebase::tai_now_ns() => {
                let _ = self.commands.send(Command::Plan(at, Box::new(cmd)));
            }
            _ => {
                let _ = self.commands.send(cmd);
            }
        }
    }

    /// `oldUntil` eines geplanten Wechsels, s. `Command::HoldOld`.
    pub fn hold_old(&self, level: usize, until_tai_ns: u64) {
        let _ = self.commands.send(Command::HoldOld(level, until_tai_ns));
    }

    pub fn cut_at(&self, level: usize, at_tai_ns: Option<u64>, force: bool) {
        self.send_at(at_tai_ns, Command::Cut(level, force));
    }

    pub fn take_at(&self, level: usize, sender_id: Option<String>, at_tai_ns: Option<u64>) {
        self.send_at(at_tai_ns, Command::Take(level, sender_id));
    }

    pub fn auto_trans_at(&self, level: usize, at_tai_ns: Option<u64>, force: bool) {
        self.send_at(at_tai_ns, Command::AutoTrans(level, force));
    }

    /// PGM-Hot-Cut (K3-Teil-2, `docs/END-GOAL-FEATURES.md` §3.5 offene
    /// Frage 1, entschieden 2026-07-16: PGM-Bus-Buttons schalten direkt
    /// um): schaltet das Programm-Bild sofort auf `sender_id`, **ohne**
    /// den gestagten Preset-Wert zu berühren — anders als ein impliziter
    /// `select_preset` + `cut()`-Umweg, der die Preset-Auswahl
    /// überschreiben würde (genau das Risiko, das die ursprüngliche
    /// PGM-„nur Anzeige"-Entscheidung vermeiden wollte).
    pub fn take(&self, level: usize, sender_id: Option<String>) {
        let _ = self.commands.send(Command::Take(level, sender_id));
    }

    /// Manueller T-Bar (`docs/END-GOAL-FEATURES.md` §3.4 Teil 2,
    /// Nutzerauftrag 2026-09-04 "der Mixer Transition Fader lässt sich
    /// nicht händisch bedienen"): `pos` wird im Command-Verarbeiter auf
    /// `[0,1]` geklemmt. Semantik siehe dortige Doku (`Command::
    /// SetTransitionPosition`-Zweig in `run()`): `pos<=0` bricht sauber
    /// ab (Programm unverändert), `0<pos<1` blendet live ohne zu
    /// committen, `pos>=1` committet PGM genau wie das Ende von
    /// `spawn_autotrans`.
    pub fn set_transition_position(&self, level: usize, pos: f64) {
        let _ = self.commands.send(Command::SetTransitionPosition(level, pos));
    }

    /// `crosspoint.setTransRate` (Bug 4): setzt die Rampendauer für die
    /// NÄCHSTE(n) `autoTrans()`-Aufrufe dieser Ebene — eine bereits
    /// laufende Überblendung läuft mit ihrer ursprünglichen Dauer zu Ende
    /// (`spawn_autotrans` liest `duration_ms` einmalig beim Start).
    /// Fenster `[x, y, w, h]` (Mischer-Pixel) für Paternoster; `None` löscht es. Wirkt ab der nächsten Überblendung.
    pub fn set_trans_window(&self, level: usize, window: Option<[i32; 4]>) {
        if let Some(w) = self.trans_window.get(level) {
            *w.lock().expect("lock poisoned") = window;
        }
    }

    pub fn set_trans_kind(&self, level: usize, kind: TransKind) {
        if let Some(k) = self.trans_kind.get(level) {
            k.store(kind.to_u8(), Ordering::Relaxed);
        }
    }

    /// `crosspoint.setNextTransition`: Bitmaske der gemeinsam umgeschalteten Ebenen (`NEXT_BKGD`, `NEXT_KEY1`, `NEXT_DSK`).
    pub fn set_next_layers(&self, level: usize, mask: u8) {
        if let Some(f) = self.next_layers.get(level) {
            f.store(mask & NEXT_ALL, Ordering::Relaxed);
        }
    }

    /// `crosspoint.setSwapOnTransition`: PGM/PST nach CUT/AUTO/T-Bar tauschen.
    pub fn without_picture(&self) -> Vec<String> {
        self.missing.lock().expect("lock poisoned").clone()
    }

    pub fn set_swap_on_transition(&self, level: usize, on: bool) {
        if let Some(f) = self.swap_on_transition.get(level) {
            f.store(on, Ordering::Relaxed);
        }
    }

    /// Startet eine PIP-Fahrt, s. `Command::PipAnimate`.
    #[allow(clippy::too_many_arguments)]
    pub fn pip_animate(
        &self,
        level: usize,
        slot: usize,
        from: Option<PipPose>,
        to: PipPose,
        duration_ms: u64,
        then_disable: bool,
        z_during: Option<u32>,
        z_after: Option<u32>,
    ) {
        let _ = self.commands.send(Command::PipAnimate { level, slot, from, to, duration_ms, then_disable, z_during, z_after });
    }

    pub fn set_trans_rate(&self, level: usize, frames: u32) {
        if let Some(r) = self.trans_rate_ms.get(level) {
            r.store(frames_to_ms(frames), Ordering::Relaxed);
        }
    }

    pub fn set_dve_box(&self, level: usize, slot: usize, pose: PipPose) {
        let _ = self.commands.send(Command::SetDveBox(level, slot, pose));
    }

    pub fn reset_dve(&self, level: usize, slot: usize) {
        let _ = self.commands.send(Command::ResetDve(level, slot));
    }

    /// Letztes PGM-Bild der Ebene (leer, solange noch keins kam).
    pub fn last_frame(&self, level: usize) -> Option<gst::Sample> {
        let slot = self.frames.lock().expect("lock poisoned").get(level).cloned()?;
        slot.lock().expect("lock poisoned").clone()
    }

    pub fn set_pip_z(&self, level: usize, slot: usize, z: u32) {
        let _ = self.commands.send(Command::SetPipZ(level, slot, z));
    }

    pub fn set_keyer_enabled(&self, level: usize, enabled: bool) {
        let _ = self.commands.send(Command::SetKeyerEnabled(level, enabled));
    }

    pub fn set_keyfill_inputs(&self, inputs: Vec<DiscoveredKeyFill>) {
        let _ = self.commands.send(Command::SetKeyFillInputs(inputs));
    }

    /// `fill_sender_id` wählt das Fill+Key-Paar (identifiziert über den
    /// Fill-Sender, s. `DiscoveredKeyFill`), `None` schaltet zurück auf
    /// die synthetische Test-Farbfläche (Default, s. `build`).
    pub fn set_keyer_label(&self, level: usize, label: String) {
        let _ = self.commands.send(Command::SetKeyerLabel(level, label));
    }

    pub fn set_keyer_source(&self, level: usize, fill_sender_id: Option<String>) {
        let _ = self.commands.send(Command::SetKeyerSource(level, fill_sender_id));
    }

    /// PIP-Layer (Nutzerwunsch 2026-07-22, s. Moduldoku "PIP als
    /// eigenständiger Layer") — Sichtbarkeit, gleiches Muster wie
    /// `set_keyer_enabled`. `dve.setBox`/`dve.reset` (s. `set_dve_box`/
    /// `reset_dve` oben, unverändert) steuern seither die Box-Geometrie
    /// dieses Layers statt des PGM-Bilds selbst.
    pub fn set_pip_enabled(&self, level: usize, slot: usize, enabled: bool) {
        let _ = self.commands.send(Command::SetPipEnabled(level, slot, enabled));
    }

    /// `sender_id` wählt eine beliebige Crosspoint-Quelle (`crosspoint.
    /// inputs`, kein Fill+Key-Paar nötig — PIP zeigt ein normales Bild),
    /// `None` schaltet auf den Schwarzbild-Fallback zurück.
    /// Nimmt das aktuelle PGM-Bild der Ebene als Standbild `id` auf (Ergebnis kommt als `Event::FreezeCaptured`).
    pub fn capture_freeze(&self, level: usize, id: String) {
        let _ = self.commands.send(Command::CaptureFreeze(level, id));
    }

    pub fn set_pip_source(&self, level: usize, slot: usize, sender_id: Option<String>) {
        let _ = self.commands.send(Command::SetPipSource(level, slot, sender_id));
    }
}

fn video_caps(width: u32, height: u32) -> gst::Caps {
    gst::Caps::builder("video/x-raw")
        .field("width", width as i32)
        .field("height", height as i32)
        .field(
            "framerate",
            gst::Fraction::new(FRAMERATE_NUMERATOR as i32, FRAMERATE_DENOMINATOR as i32),
        )
        .build()
}

/// Pixelformat der Programm-/Preset-/PIP-Ebenen und des Compositor-Ausgangs: **AYUV** (YUV 4:4:4 mit Alpha) statt RGBA.
/// Die Quellen kommen als YUV (v210 → Y42B), der Ausgang geht wieder nach YUV (Y42B → v210): in AYUV entfallen die beiden
/// Farbmatrix-Umrechnungen (gemessen mit `gst-launch`, 720p, 400 Bilder: Eingang Y42B→AYUV 1,1 s statt →RGBA 2,0 s;
/// Ausgang AYUV→Y42B 0,8 s statt 2,05 s). **Im Sendebetrieb gemessen (A/B, Player A spielt 720p):** Mischer RGBA 99/104/84 %
/// → AYUV 73/74/78 % eines Kerns. Verworfen: BGRx (Keyer-Ebene mit Alpha lässt sich bei Ausgang ohne Alpha nicht verlinken;
/// im Leerlauf täuschend gut, weil dort die Ausgangsumwandlung stillliegt) und Y444 ohne Alpha (im Mikrotest schneller, live
/// 87–94 % statt 73–78 %). Der Keyer bleibt RGBA (Fill+Key); den wandelt der Compositor nur, wenn er sichtbar ist. Mit
/// GPU-Konvertierung bleibt es bei RGBA.
fn program_format(hwaccel: omp_mediaio::hwaccel::HwAccel) -> &'static str {
    // Diagnose-Schalter für Messvergleiche (nicht dokumentiert, kein Betriebsparameter): OMP_ME_PROGRAM_FORMAT=RGBA|BGRx|AYUV|Y444.
    match std::env::var("OMP_ME_PROGRAM_FORMAT").as_deref() {
        Ok("RGBA") => return "RGBA",
        Ok("BGRx") => return "BGRx",
        Ok("AYUV") => return "AYUV",
        Ok("Y444") => return "Y444",
        _ => {}
    }
    if hwaccel.video_convert_scale_available() {
        "RGBA"
    } else {
        "AYUV"
    }
}

/// Ausgangsformat des Compositors: **muss einen Alpha-Kanal haben** (AYUV), sonst lässt sich die RGBA-Keyer-Ebene nicht
/// verlinken (Alpha-Pads brauchen einen Alpha-Ausgang). Mit GPU-Konvertierung RGBA.
fn output_format(hwaccel: omp_mediaio::hwaccel::HwAccel) -> &'static str {
    if hwaccel.video_convert_scale_available() || program_format(hwaccel) == "RGBA" {
        "RGBA"
    } else {
        "AYUV"
    }
}

/// Programmebene des Compositors: bei voller Deckkraft kopieren (`operator=source`), sobald ein Übergang die Deckkraft
/// senkt, wieder normal überblenden (`over`). Läuft als Reaktion auf jede Änderung von `alpha` (unabhängig davon, an welcher
/// Stelle des Codes sie gesetzt wird); ändert nur Pad-Eigenschaften, nie Caps.
fn attach_fg_operator(pad: &gst::Object) {
    pad.set_property_from_str("operator", "source");
    pad.connect_notify(Some("alpha"), |pad, _| {
        let alpha: f64 = pad.property("alpha");
        pad.set_property_from_str("operator", if alpha >= 1.0 { "source" } else { "over" });
    });
}

/// Wandelt ein Einzelbild (Rohdaten in `format`, Mischer-Auflösung) über eine kurze Wegwerf-Pipeline nach RGBA. Nur für
/// den seltenen Freeze-Abgriff; die Farbmatrix bestimmt GStreamer (`videoconvert`), nicht handgeschriebener Code.
fn convert_frame_to_rgba(data: &[u8], format: &str, width: u32, height: u32) -> Result<Vec<u8>, String> {
    let src_caps = pixel_caps(format, width, height);
    let appsrc = gstreamer_app::AppSrc::builder().caps(&src_caps).format(gst::Format::Time).build();
    let conv = gst::ElementFactory::make("videoconvert").build().map_err(|e| format!("videoconvert (Freeze): {e}"))?;
    let sink = gstreamer_app::AppSink::builder().caps(&pixel_caps("RGBA", width, height)).max_buffers(1).build();
    let pipeline = gst::Pipeline::new();
    let src_el: gst::Element = appsrc.clone().upcast();
    let sink_el: gst::Element = sink.clone().upcast();
    pipeline.add_many([&src_el, &conv, &sink_el]).map_err(|e| format!("Freeze-Pipeline: {e}"))?;
    gst::Element::link_many([&src_el, &conv, &sink_el]).map_err(|e| format!("Freeze-Pipeline verlinken: {e}"))?;
    pipeline.set_state(gst::State::Playing).map_err(|e| format!("Freeze-Pipeline starten: {e}"))?;
    let result = (|| {
        appsrc.push_buffer(gst::Buffer::from_slice(data.to_vec())).map_err(|e| format!("Freeze-Bild einspeisen: {e}"))?;
        let _ = appsrc.end_of_stream();
        let sample = sink.try_pull_sample(gst::ClockTime::from_seconds(3)).ok_or("Freeze-Umwandlung ohne Ergebnis")?;
        let buf = sample.buffer().ok_or("Freeze-Bild ohne Puffer")?;
        let map = buf.map_readable().map_err(|e| format!("Freeze-Puffer nicht lesbar: {e}"))?;
        Ok::<Vec<u8>, String>(map.as_slice().to_vec())
    })();
    let _ = pipeline.set_state(gst::State::Null);
    result
}

fn rgba_caps(width: u32, height: u32) -> gst::Caps {
    pixel_caps("RGBA", width, height)
}

fn pixel_caps(format: &str, width: u32, height: u32) -> gst::Caps {
    gst::Caps::builder("video/x-raw")
        .field("format", format)
        .field("width", width as i32)
        .field("height", height as i32)
        .field(
            "framerate",
            gst::Fraction::new(FRAMERATE_NUMERATOR as i32, FRAMERATE_DENOMINATOR as i32),
        )
        // Quadratische Pixel FEST: nur dann setzt `videoscale add-borders` die
        // Quelle mit erhaltenem Seitenverhältnis und ZENTRIERT (Balken
        // seitlich/oben+unten) ins Zielbild. Ohne feste PAR wählte es die PAR
        // selbst, der `compositor` rechnete sie in eine 960×720-Fläche links
        // oben um (4:3-Quelle im 16:9-Mixer stand links, rechts schwarz).
        .field("pixel-aspect-ratio", gst::Fraction::new(1, 1))
        .build()
}

/// Nach einer Pause des Bildflusses (`MxlVideoInput::hold_handle`) füllt `videorate` nur Lücken bis zu dieser Länge mit Wiederholungen; längere gelten
/// als Diskontinuität (sonst käme ein Schwall alter Bilder).
const RESUME_GAP_NS: u64 = 200_000_000;

/// Format, in dem der Lese-Thread die Bilder abgibt: gleich das Programmformat, bei einer größeren Quelle Y42B (wird erst
/// verkleinert). Mit GPU-Umwandlung oder abweichendem Programmformat unverändert v210.
fn read_format(sw: u32, sh: u32, width: u32, height: u32, hwaccel: omp_mediaio::hwaccel::HwAccel) -> ReadFormat {
    if hwaccel.video_convert_scale_available() || program_format(hwaccel) != "AYUV" {
        return ReadFormat::V210;
    }
    match sw_scale_plan(sw, sh, width, height) {
        SwScalePlan::ScaleThenConvert => ReadFormat::Y42b,
        SwScalePlan::ConvertOnly | SwScalePlan::ConvertThenScale => ReadFormat::Ayuv,
    }
}

/// Löst die gewählten Keyer-Namen gegen die entdeckten Fill+Key-Paare auf und trägt die aktuelle Fill-Sender-ID ein.
/// `true`, wenn sich dadurch eine Quelle geändert hat. Ohne Treffer bleibt die bisherige ID stehen.
fn resolve_keyer_labels(labels: &[Option<String>], inputs: &[DiscoveredKeyFill], sources: &mut [Option<String>]) -> bool {
    let mut changed = false;
    for (level, label) in labels.iter().enumerate() {
        let Some(label) = label else { continue };
        let Some(found) = inputs.iter().find(|k| &k.label == label) else { continue };
        if sources.get(level).is_some_and(|s| s.as_deref() != Some(found.fill_sender_id.as_str())) {
            sources[level] = Some(found.fill_sender_id.clone());
            changed = true;
        }
    }
    changed
}

/// Fill- und Key-Leser eines externen Keyers samt Paarung — müssen mit der Pipeline leben, sonst endet ihr Thread beim `Drop`.
type KeyerInputs = (MxlVideoInput, MxlVideoInput, crate::keymerge::KeyMerge);

/// Baut Fill+Key-MXL-Eingänge zu einem einzigen, alpha-tragenden `tail`-Element zusammen (`keymerge`) — Gegenstück zum
/// synthetischen `videotestsrc pattern=solid-color` (Default ohne gewählte Quelle, s. `build`). Der Fill kommt schon als AYUV
/// aus dem Lese-Thread, der Key als Alpha-Ebene: er läuft als Luma im Videobereich (16…235) durch MXL (so schreibt ihn
/// `MxlVideoOutput`); ohne Aufweitung auf 0…255 käme eine deckende Grafik mit 92 % und eine durchsichtige Fläche mit 6 % an.
fn build_keyfill_tail(
    pipeline: &gst::Pipeline,
    context: &Arc<MxlContext>,
    keyfill: &DiscoveredKeyFill,
) -> Result<(gst::Element, KeyerInputs), String> {
    // `new_unsynced…()` + `activate()` erst nach vollständiger Verlinkung (`docs/decisions.md` Nachtrag 272, s. ausführliche
    // Doku bei `build_source_branch`) — sonst friert die Quelle womöglich dauerhaft ein.
    // Fill+Key gehören zusammen: eigene Synchronization-Group NUR für dieses
    // Paar (Kapitel 30.4) — alle übrigen Mixer-Eingänge bleiben ungekoppelt.
    let pair_group = context.create_sync_group();
    let read = |flow: &str, sender: &str, what: &str, format: ReadFormat| {
        let input = MxlVideoInput::new_unsynced_converted(pipeline, context.clone(), flow, pair_group.clone(), |_, _| format)
            .map_err(|e| format!("MxlVideoInput(keyer-{what}, {sender}): {e}"))?;
        // Das Taktraster bildet erst der gemeinsame Zweig dahinter; hier hielte `videorate` nur jedes Bild fest (eine Bilddauer
        // Verzug und eine zweite Referenz, `keymerge` müsste das Bild zum Beschreiben kopieren).
        input.tail.set_property("drop-only", true);
        Ok::<_, String>(input)
    };
    let fill = read(&keyfill.fill_flow_id, &keyfill.fill_sender_id, "fill", ReadFormat::Ayuv)?;
    let key = read(&keyfill.key_flow_id, &keyfill.key_sender_id, "key", ReadFormat::KeyGray8)?;
    let (tail, merge) = crate::keymerge::attach(pipeline, &fill.tail, &key.tail, fill.width, frame_period())?;
    for (input, sender) in [(&fill, &keyfill.fill_sender_id), (&key, &keyfill.key_sender_id)] {
        input.activate().map_err(|e| format!("activate MxlVideoInput(keyer, {sender}): {e}"))?;
    }
    Ok((tail, (fill, key, merge)))
}

/// Dauer eines Programmbilds.
fn frame_period() -> Duration {
    Duration::from_nanos(1_000_000_000 * FRAMERATE_DENOMINATOR as u64 / FRAMERATE_NUMERATOR as u64)
}

/// Ein normalisierter Zweig (`videoconvert ! videoscale ! videorate !
/// capsfilter(rgba)`) vor einem `input-selector`-Sink-Pad — gemeinsame
/// Bauvorschrift für Programm- und Preset-Zweig eines Eingangs. Gibt neben
/// dem `capsfilter` (Anschlusspunkt für den Aufrufer) auch alle vier
/// selbst hinzugefügten Elemente zurück, damit ein Aufrufer, der diesen
/// einen Zweig später wieder verwerfen muss (s. `build_one_input`), sie
/// gezielt aus der Pipeline entfernen kann statt sie verwaisen zu lassen.
///
/// `native` = native Bildgröße der Quelle (`MxlVideoInput::width/height`),
/// sofern bekannt: dann läuft die Software-Kette über
/// [`build_normalized_branch_sw`] (CPU-optimierte Reihenfolge), sonst die
/// bisherige Kette (`None`, oder GPU-Pfad).
fn build_normalized_branch(
    pipeline: &gst::Pipeline,
    tail: &gst::Element,
    name_suffix: &str,
    width: u32,
    height: u32,
    native: Option<(u32, u32, ReadFormat)>,
    hwaccel: omp_mediaio::hwaccel::HwAccel,
    format: &str,
) -> Result<(gst::Element, Vec<gst::Element>), String> {
    if let (Some((sw, sh, read)), false) = (native, hwaccel.video_convert_scale_available()) {
        return build_normalized_branch_sw(pipeline, tail, name_suffix, sw, sh, width, height, format, read);
    }
    // `queue` zwischen `tail` und der Konvertierungskette: ohne ein
    // pufferndes Element hier beantwortet keins der nachgelagerten
    // Elemente (videoconvert/-scale/-rate sind reine GstBaseTransforms,
    // reichen Latenz-Queries unveraendert durch) die Latenz-Query des
    // `compositor`s (`GstAggregator`) mit einer endlichen Max-Latenz —
    // live gefunden per `GST_DEBUG=3`: "input-selector: minimum latency
    // bigger than maximum latency" / "aggregator: Impossible to configure
    // latency: max 0:00:00.000000000 < min 0:00:00.080000000. Add queues
    // or other buffering elements." (genau das von GStreamer selbst
    // vorgeschlagene Mittel). Ohne gueltige Latenzkonfiguration verwirft
    // der `compositor` jeden ankommenden Puffer als verspaetet — PGM
    // bleibt dauerhaft schwarz, obwohl `appsrc`/`MxlVideoInput` nachweislich
    // (per `mxl-info`) durchgehend echte Frames liefert. `leaky=downstream`
    // + kleines `max-size-buffers` haelt die Latenz trotzdem niedrig, kein
    // Live-Rueckstau.
    let queue = gst::ElementFactory::make("queue")
        .property_from_str("leaky", "downstream")
        .property("max-size-buffers", BRANCH_QUEUE_BUFFERS)
        .property("max-size-bytes", 0u32)
        .property("max-size-time", 0u64)
        .build()
        .map_err(|e| format!("queue ({name_suffix}): {e}"))?;
    no_allocation_query(&queue);
    pipeline.add(&queue).map_err(|e| format!("add branch elements ({name_suffix}): {e}"))?;
    gst::Element::link(tail, &queue).map_err(|e| format!("link branch ({name_suffix}): {e}"))?;

    // Bugliste 2026-09-25 #7: Format+Größe per GPU (`vaapipostproc`),
    // wenn auf diesem Host per Selbsttest nachgewiesen nutzbar (s.
    // `omp_mediaio::hwaccel`-Moduldoku — reine Existenzprüfung wäre hier
    // unsicher gewesen, live gefunden per SEGFAULT auf virtio-gpu/virgl),
    // sonst unverändert `videoconvert ! videoscale`. OHNE Framerate in
    // diesen Ziel-Caps — die übernimmt weiterhin ausschließlich das
    // nachfolgende `videorate` (kein GPU-Äquivalent dafür im Einsatz).
    let format_size_caps = gst::Caps::builder("video/x-raw").field("format", format).field("width", width as i32).field("height", height as i32).build();
    let (convert_scale_tail, mut elements) =
        omp_mediaio::hwaccel::build_convert_scale(pipeline, &queue, name_suffix, &format_size_caps, hwaccel)?;

    let videorate = gst::ElementFactory::make("videorate")
        .property("max-duplication-time", RESUME_GAP_NS)
        .build()
        .map_err(|e| format!("videorate ({name_suffix}): {e}"))?;
    let caps = gst::ElementFactory::make("capsfilter")
        .property("caps", pixel_caps(format, width, height))
        .build()
        .map_err(|e| format!("capsfilter ({name_suffix}): {e}"))?;
    pipeline
        .add(&videorate)
        .and_then(|()| pipeline.add(&caps))
        .map_err(|e| format!("add branch elements ({name_suffix}): {e}"))?;
    gst::Element::link_many([&convert_scale_tail, &videorate, &caps]).map_err(|e| format!("link branch ({name_suffix}): {e}"))?;

    elements.insert(0, queue);
    elements.push(videorate);
    elements.push(caps.clone());
    Ok((caps, elements))
}

/// Schritte der Software-Normalisierung, abhängig von Quell- und Zielgröße —
/// reine Entscheidungslogik, getrennt vom GStreamer-Aufbau (testbar).
///
/// **CPU-Befund (2026-10-02, „Video-Mixer braucht unmengen CPU", gemessen mit
/// `gst-launch` pro Eingang bei 25 fps, 640×480 → 1280×720):** die frühere
/// Kette `[MxlVideoInput: videoconvert ! videoscale ! videorate] ! queue !
/// videoconvert ! videoscale ! capsfilter(RGBA Zielgröße)` ließ GStreamer
/// die Skalierung im ersten `videoscale` des `MxlVideoInput` erledigen —
/// auf dem ROHEN v210-Bild (kein SIMD-Pfad) — und danach v210 → RGBA auf der
/// vollen Zielgröße (zweiter, langsamer Pfad) konvertieren: ≈ 25–30 ms CPU
/// je Bild und Eingang (≈ 65 % eines Kerns). Neu: Quellgröße festnageln,
/// v210 → Y42B (8 Bit, 4:2:2 bleibt erhalten, ~halbe Kosten der direkten
/// v210 → RGBA-Konvertierung), dann entweder in Y42B herunterskalieren
/// (Quelle größer als Ziel) oder erst in RGBA konvertieren und dort
/// hochskalieren (Quelle kleiner/gleich) — jeweils die Variante mit den
/// weniger zu verarbeitenden Pixeln. Messung: 8,8 / 17,3 / 35,8 ms statt
/// 25,4 / 23,3 / 51,3 ms (640×480 / 1280×720 / 1920×1080 → 1280×720).
/// Pixelvergleich gegen die direkte Konvertierung: max. Abweichung 5/255
/// (Rundung), nicht über I420 — dort bis 119/255 an Farbkanten, weil die
/// vertikale Chroma-Auflösung halbiert würde.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum SwScalePlan {
    /// Quelle hat bereits die Zielgröße: nur Konvertierung.
    ConvertOnly,
    /// Quelle kleiner als Ziel: in RGBA konvertieren (kleines Bild), dann RGBA hochskalieren.
    ConvertThenScale,
    /// Quelle größer als Ziel: in Y42B herunterskalieren, dann in RGBA konvertieren (kleines Bild).
    ScaleThenConvert,
}

fn sw_scale_plan(sw: u32, sh: u32, width: u32, height: u32) -> SwScalePlan {
    if (sw, sh) == (width, height) {
        SwScalePlan::ConvertOnly
    } else if (sw as u64) * (sh as u64) > (width as u64) * (height as u64) {
        SwScalePlan::ScaleThenConvert
    } else {
        SwScalePlan::ConvertThenScale
    }
}

fn raw_caps(format: Option<&str>, width: u32, height: u32) -> gst::Caps {
    let mut b = gst::Caps::builder("video/x-raw").field("width", width as i32).field("height", height as i32);
    if let Some(f) = format {
        b = b.field("format", f);
    }
    b.build()
}

/// Wie [`raw_caps`], aber mit festen quadratischen Pixeln (s. `rgba_caps`):
/// Voraussetzung dafür, dass `videoscale add-borders` zentriert letterboxt.
fn raw_caps_square(format: Option<&str>, width: u32, height: u32) -> gst::Caps {
    let mut c = raw_caps(format, width, height);
    c.make_mut().set("pixel-aspect-ratio", gst::Fraction::new(1, 1));
    c
}

/// Fassungsvermögen der Queues in den Eingangszweigen. Mit einer Vorhaltezeit (`setInputLatency`, bis 800 ms) liegen die
/// Bilder so lange im Zweig, bis der `compositor` sie abholt; eine zu kleine leckende Queue verwürfe sie. Ein Rückstau
/// baut sich damit nicht auf: die Bilder tragen ihre Ausgabezeit, die Queue ist nur so voll wie die Vorhaltezeit lang.
const BRANCH_QUEUE_BUFFERS: u32 = 50;

/// Hält ALLOCATION-Anfragen von der Queue eines Eingangszweigs fern. Die Anfrage ist serialisiert: sie wartet in der
/// Queue, bis der `compositor` alle Bilder davor abgeholt hat, und so lange steht der `appsrc` der Quelle. Ausgelöst
/// wird sie durch jede Umschaltung (RECONFIGURE); mit 200 ms Vorhaltezeit stand die neue Quelle dadurch direkt nach dem
/// Schnitt rund 300 ms, danach fehlten am Ausgang einzelne Bilder (gemessen 25.12.2026). Ohne Antwort legen die Elemente
/// eigene Puffer an.
fn no_allocation_query(queue: &gst::Element) {
    if let Some(pad) = queue.static_pad("sink") {
        pad.add_probe(gst::PadProbeType::QUERY_DOWNSTREAM, |_, info| match &info.data {
            Some(gst::PadProbeData::Query(q)) if q.type_() == gst::QueryType::Allocation => gst::PadProbeReturn::Drop,
            _ => gst::PadProbeReturn::Ok,
        });
    }
}

/// Software-Variante von `build_normalized_branch` mit festgelegter
/// Quellgröße, s. [`SwScalePlan`]. Gleiche Außenschnittstelle (letztes
/// Element = Capsfilter mit `rgba_caps`), `videoscale` behält `add-borders`
/// (Seitenverhältnis erhalten, Nutzerfund 2026-09-30).
#[allow(clippy::too_many_arguments)]
fn build_normalized_branch_sw(
    pipeline: &gst::Pipeline,
    tail: &gst::Element,
    name_suffix: &str,
    sw: u32,
    sh: u32,
    width: u32,
    height: u32,
    format: &str,
    // Format, in dem `tail` die Bilder liefert (s. `read_format`).
    read: ReadFormat,
) -> Result<(gst::Element, Vec<gst::Element>), String> {
    let make = |factory: &str, what: &str| -> Result<gst::Element, String> {
        gst::ElementFactory::make(factory).build().map_err(|e| format!("{factory} ({what}, {name_suffix}): {e}"))
    };
    let capsf = |caps: gst::Caps, what: &str| -> Result<gst::Element, String> {
        gst::ElementFactory::make("capsfilter")
            .property("caps", caps)
            .build()
            .map_err(|e| format!("capsfilter ({what}, {name_suffix}): {e}"))
    };
    let scaler = |what: &str| -> Result<gst::Element, String> {
        gst::ElementFactory::make("videoscale")
            .property("add-borders", true)
            .build()
            .map_err(|e| format!("videoscale ({what}, {name_suffix}): {e}"))
    };

    // Native Größe festnageln: das `videoscale` im `MxlVideoInput` bleibt
    // dadurch ein Durchreicher (sonst skaliert es das rohe v210-Bild).
    let pin = capsf(raw_caps(None, sw, sh), "pin native")?;
    let queue = gst::ElementFactory::make("queue")
        .property_from_str("leaky", "downstream")
        .property("max-size-buffers", BRANCH_QUEUE_BUFFERS)
        .property("max-size-bytes", 0u32)
        .property("max-size-time", 0u64)
        .build()
        .map_err(|e| format!("queue ({name_suffix}): {e}"))?;
    no_allocation_query(&queue);
    let mut chain: Vec<gst::Element> = vec![pin, queue];
    let plan = sw_scale_plan(sw, sh, width, height);
    if read == ReadFormat::Ayuv {
        // Schon im Programmformat: höchstens noch hochskalieren.
        if plan != SwScalePlan::ConvertOnly {
            chain.push(scaler("AYUV")?);
        }
    } else {
        if read == ReadFormat::V210 {
            chain.push(make("videoconvert", "v210->Y42B")?);
        }
        chain.push(capsf(raw_caps(Some("Y42B"), sw, sh), "Y42B native")?);
        match plan {
            SwScalePlan::ConvertOnly => {
                chain.push(make("videoconvert", "Y42B->RGBA")?);
            }
            SwScalePlan::ConvertThenScale => {
                chain.push(make("videoconvert", "Y42B->RGBA")?);
                chain.push(capsf(raw_caps(Some(format), sw, sh), "native target format")?);
                chain.push(scaler("RGBA up")?);
            }
            SwScalePlan::ScaleThenConvert => {
                chain.push(scaler("Y42B down")?);
                chain.push(capsf(raw_caps_square(Some("Y42B"), width, height), "Y42B target")?);
                chain.push(make("videoconvert", "Y42B->RGBA")?);
            }
        }
    }
    // Nach dem CPU-Gate (`refresh_source_gates`) ist beim Wieder-Öffnen eine
    // Zeitlücke im Strom: ohne Begrenzung würde `videorate` sie mit
    // Duplikaten füllen (Burst, Latenz); mit Begrenzung gilt sie als
    // Diskontinuität.
    let rate = make("videorate", "rate")?;
    rate.set_property("max-duplication-time", RESUME_GAP_NS);
    chain.push(rate);
    let out_caps = capsf(pixel_caps(format, width, height), "target format")?;
    chain.push(out_caps.clone());

    let refs: Vec<&gst::Element> = chain.iter().collect();
    pipeline.add_many(refs.iter().copied()).map_err(|e| format!("add branch elements ({name_suffix}): {e}"))?;
    let mut linked = vec![tail];
    linked.extend(refs.iter().copied());
    if let Err(e) = gst::Element::link_many(linked) {
        for el in &chain {
            let _ = pipeline.remove(el);
        }
        return Err(format!("link branch ({name_suffix}): {e}"));
    }
    Ok((out_caps, chain))
}

/// Vereinfachte Variante von `build_normalized_branch` für rein
/// synthetische Quellen (`videotestsrc` schwarz/Farbfläche als Fallback für
/// bg/Keyer/PIP, s. `build()`/`build_pip_tail`) — anders als bei einer
/// echten externen Quelle unbekannten Formats/unbekannter Auflösung
/// bestimmen wir das Format hier selbst: `videotestsrc` liefert jedes
/// angeforderte `video/x-raw`-Format/Auflösung/Framerate direkt, ein
/// `capsfilter` reicht, `videoconvert`/`videoscale`/`videorate` sind reine
/// Verschwendung. `queue` bleibt (gleicher Grund wie dort: `compositor`
/// braucht ein puffendes Element für seine Latenz-Query, reine
/// `GstBaseTransform`s wie `capsfilter` reichen die Query unverändert
/// durch).
///
/// **Root-Cause-Fund Bugliste 2026-09-25 #5** ("Video-Mixer M/E braucht
/// 130% CPU selbst wenn er nur schwarz als Quelle hat"): der `compositor`
/// hat pro Ebene IMMER vier verbundene Sink-Pads (fg/bg/Keyer/PIP,
/// `build()`-Doku "PIP als eigenständiger Layer") — auch ohne gewählte
/// Quelle, Keyer oder PIP laufen bg/Keyer/PIP als volle, dauerhaft aktive
/// Zubringer-Zweige mit, nur mit `alpha=0` (unsichtbar, aber weiterhin
/// jeden Frame reell gerendert/konvertiert/geblendet — `alpha=0` überspringt
/// beim `compositor` keine Arbeit, s. GStreamer-Doku). Ein dynamisches
/// Ab-/Wiederanhängen dieser Pads je nach Bedarf wäre dieselbe Klasse
/// Pad-Hot-Swap, die in Kapitel 15 Teil 3 (Rest 2, s. Moduldoku oben)
/// bereits einen dauerhaften Freeze verursacht hat und deshalb bewusst
/// zurückgebaut wurde — hier daher NICHT erneut versucht. Stattdessen: die
/// vier IMMER laufenden synthetischen Zubringer (fg-schwarz, bg-schwarz,
/// Keyer-Farbfläche, PIP-schwarz) bekommen diese schlankere Kette statt
/// der vollen `build_normalized_branch`, die für sie ohnehin nichts zu tun
/// hatte außer identisches Format in identisches Format zu "konvertieren".
/// Reale externe Quellen (angeschlossene Sender, Fill+Key, echtes PIP-
/// Bild) behalten weiterhin die volle `build_normalized_branch`-Kette,
/// deren Konvertierung dort tatsächlich gebraucht wird.
fn build_synthetic_branch(
    pipeline: &gst::Pipeline,
    tail: &gst::Element,
    name_suffix: &str,
    width: u32,
    height: u32,
    format: &str,
) -> Result<(gst::Element, Vec<gst::Element>), String> {
    let queue = gst::ElementFactory::make("queue")
        .property_from_str("leaky", "downstream")
        .property("max-size-buffers", BRANCH_QUEUE_BUFFERS)
        .property("max-size-bytes", 0u32)
        .property("max-size-time", 0u64)
        .build()
        .map_err(|e| format!("queue ({name_suffix}): {e}"))?;
    no_allocation_query(&queue);
    let caps = gst::ElementFactory::make("capsfilter")
        .property("caps", pixel_caps(format, width, height))
        .build()
        .map_err(|e| format!("capsfilter ({name_suffix}): {e}"))?;

    pipeline
        .add(&queue)
        .and_then(|()| pipeline.add(&caps))
        .map_err(|e| format!("add branch elements ({name_suffix}): {e}"))?;
    gst::Element::link_many([tail, &queue, &caps]).map_err(|e| format!("link branch ({name_suffix}): {e}"))?;

    Ok((caps.clone(), vec![queue, caps]))
}

/// Entfernt zuvor per `pipeline.add()` hinzugefügte Elemente wieder
/// (`Null`-Zustand + `remove`) — Aufräumen für einen einzelnen, verworfenen
/// Eingang, s. `build_one_input`. Gleicher Verwaisungs-Schutz wie in
/// `omp-mediaio::mxl` (`docs/decisions.md` 2026-07-16 "Nachtrag 2",
/// Registry-Geist-OOM).
fn remove_elements(pipeline: &gst::Pipeline, elements: &[gst::Element]) {
    for el in elements {
        let _ = el.set_state(gst::State::Null);
        let _ = pipeline.remove(el);
    }
}

/// Baut `mxl_input` vollständig ab, statt es nur fallen zu lassen — s.
/// `MxlVideoInput::elements`-Doku (`omp-mediaio`): ein bloßes `drop()`
/// entfernt seine vier intern angelegten Elemente **nicht** aus der
/// Pipeline, unschädlich nur beim Abbau der ganzen Pipeline, ein
/// nachgewiesener, unbegrenzt wachsender Speicherverbrauch bei jeder
/// chirurgischen Einzel-Entfernung (Registry-Geist-Fehlschlag hier oder
/// Auflösungs-Hot-Swap, `swap_input_resolution`). Identisch zu
/// `omp-switcher::pipeline::remove_mxl_video_input`.
fn remove_mxl_video_input(pipeline: &gst::Pipeline, mxl_input: MxlVideoInput) {
    // Live gefundener Bug (Nutzerreport "Viewer schwarz, hohe Latenz bei
    // PGM-Umschaltung"): `stop()` MUSS vor `remove_elements` laufen, nicht
    // erst über das `drop(mxl_input)` danach — sonst rennt der
    // `read_loop`-Thread noch `push_buffer()` gegen ein `appsrc`, das der
    // Kontroll-Thread hier gerade auf `Null` setzt/aus der Pipeline
    // entfernt (per `GST_DEBUG=3` bestätigt: `<appsrcN>: streaming
    // stopped, reason not-linked`, gefolgt von einem GStreamer-eigenen
    // "Unexpected item dequeued ... refcounting problem?" in einer
    // völlig anderen Queue). Der kurze Schlaf gibt dem Thread eine
    // realistische Chance, seine laufende Schleifen-Iteration noch vor
    // `remove_elements` zu beenden (s. `MxlVideoInput::stop`-Doku für
    // Details, warum das kein reines Zeit-Raten ist).
    mxl_input.stop();
    std::thread::sleep(Duration::from_millis(20));
    remove_elements(pipeline, &mxl_input.elements);
    drop(mxl_input);
}

/// EIN `MxlVideoInput`-Reader plus die normalisierende Konvertierungskette
/// (`build_normalized_branch`) für genau einen entdeckten Eingang, per
/// `tee` an beliebig viele Verbraucher verteilt (s. `tap_source_branch`) —
/// ersetzt seit "M/E-Ebenen" (docs/decisions.md, Nutzerwunsch 2026-08-14)
/// die vormalige Duplizierung (ein eigener `MxlVideoInput` je fg **und**
/// bg desselben Eingangs). Grund für den Umbau: ein dritter unabhängiger
/// Reader pro Eingang (für einen früher versuchten, wieder verworfenen
/// PST-Ausgang) hatte 2026-07-16 den MXL-Read-Livelock deutlich häufiger
/// ausgelöst (docs/decisions.md "Nachtrag 2") — mit `tee` bleibt es bei
/// GENAU EINEM Reader pro Quelle, unabhängig davon, wie viele Verbraucher
/// (fg, bg, künftig weitere M/E-Ebenen) daraus lesen. Bleibt für seine
/// gesamte Lebensdauer in Highres (s. Moduldoku "Kapitel 15 Teil 3
/// (Rest 2) rückgebaut") — kein Hot-Swap-Ziel mehr.
struct SourceBranch {
    /// `None` bei einem Freeze (`feeder` liefert dort die Bilder).
    mxl_input: Option<MxlVideoInput>,
    feeder: Option<StillFeeder>,
    /// CPU-Gate eines Freezes (`feeder`); ein MXL-Eingang wird über `MxlVideoInput::hold_handle` angehalten, s. `set_open`.
    gate: Arc<AtomicBool>,
    /// Root-Cause-Fund Bugliste 2026-09-25 #7-Nachbesserung: vorher fünf
    /// einzeln benannte Felder (`queue`/`videoconvert`/`videoscale`/
    /// `videorate`/`caps`), die `build_normalized_branch` unter der
    /// Annahme IMMER GENAU FÜNF Elemente zu liefern per `try_into()`
    /// destrukturiert hatte — seit `omp_mediaio::hwaccel::
    /// build_convert_scale` liefert die Konvertierungs-/Skalierungs-
    /// Kette GPU-abhängig ZWEI (`vaapipostproc`+`capsfilter`) ODER DREI
    /// (`videoconvert`+`videoscale`+`capsfilter`) Elemente statt fest
    /// zwei — macht die Gesamtlänge variabel (5 ODER 6), `try_into::<[_;
    /// 5]>()` paniert live reproduzierbar, sobald tatsächlich ein echter
    /// Eingang verbunden wird (nicht beim reinen Schwarzbild-Fallback,
    /// der `build_synthetic_branch` nutzt — deshalb bei der Nachtrag-
    /// 292-Live-Verifikation unentdeckt geblieben, s. docs/decisions.md).
    /// Keiner dieser fünf Namen wird je einzeln gebraucht (nur fürs
    /// Aufräumen, s. `teardown_source_branch`) — ein `Vec` plus separat
    /// gehaltenem `caps` (letztes Element, für den `caps->tee`-Link
    /// gebraucht) reicht.
    chain_elements: Vec<gst::Element>,
    tee: gst::Element,
    taps: Vec<SourceTap>,
}

impl SourceBranch {
    /// CPU-Gate (s. `refresh_source_gates`): geschlossen läuft der Leser im Takt mit, kopiert und wandelt aber kein Bild. Nur ein
    /// Flag — kein Element, keine Caps-Änderung, kein Relink.
    fn set_open(&self, open: bool) {
        self.gate.store(open, Ordering::Relaxed);
        if let Some(m) = &self.mxl_input {
            m.hold_handle().store(!open, Ordering::Relaxed);
        }
    }
}

/// Ein einzelner Abgriff eines `SourceBranch`s Richtung genau eines
/// Verbrauchers (z. B. `isel`- oder `isel_bg`-Sink-Pad) — eigene `queue`
/// zwischen `tee`-Src-Pad und Verbraucher (Puffer-Entkopplung, damit ein
/// langsamer/blockierter Verbraucher den `tee` und damit ALLE anderen
/// Abgriffe derselben Quelle nicht mitreißt — `GstTee` propagiert
/// Rückstau sonst an alle Zweige gleichermaßen).
struct SourceTap {
    queue: gst::Element,
    tee_pad: gst::Pad,
}

/// Baut einen `SourceBranch` (`MxlVideoInput` + Konvertierungskette +
/// `tee`, noch ohne Abgriffe), räumt bei jedem Fehlschlag vollständig
/// auf, was diese Funktion selbst bereits angelegt hat — gleicher
/// Verwaisungs-Schutz wie überall sonst in diesem Modul.
/// `sync_state_with_parent` ist beim Erstaufbau (Pipeline wechselt erst
/// danach auf `PLAYING`) ein No-Op.
#[allow(clippy::too_many_arguments)]
fn build_source_branch(
    pipeline: &gst::Pipeline,
    context: &Arc<MxlContext>,
    read_flow_id: &str,
    sender_id: &str,
    name_suffix: &str,
    width: u32,
    height: u32,
    hwaccel: omp_mediaio::hwaccel::HwAccel,
    // `false` beim Hinzufügen in eine LAUFENDE Pipeline (add_input_live): der Reader wird erst nach den
    // Abgriffen aktiviert, damit der `tee` seine Request-Pads vor dem ersten Puffer hat (s. Tee-Race-Notiz).
    activate_now: bool,
) -> Result<SourceBranch, String> {
    // `new_unsynced()` statt `new()` (`docs/decisions.md` Nachtrag 272,
    // gleicher Fix wie bereits in `omp-switcher::pipeline::build_branch`
    // — dessen Doku nannte diese Funktion hier sogar namentlich als
    // strukturell ebenso betroffen, ohne dass es je nachgezogen wurde):
    // das einphasige `new()` zog `mxl_input`s interne Kette (`appsrc`/
    // `videoconvert`/`videoscale`/`videorate`) schon VOR der externen
    // Verlinkung unten (bis zum `tee`) auf den Zustand der Eltern-
    // Pipeline hoch — `appsrc`s eigener Streaming-Task konnte dadurch
    // bereits zu pushen beginnen, BEVOR `tail` extern verlinkt war;
    // `gst_base_src_loop` meldet dann `not-linked` und stellt sich
    // PERMANENT ab, sobald ein echter Datenpuffer (nicht nur ein
    // Sticky-Event) den noch unverlinkten Pad erreicht. Live gefunden
    // (Nutzerreport 2026-09-29: "Quelle2 stallt beim Take, Preview-
    // Thumbnail läuft aber weiter") — `isel_l0:sinkN` erhielt trotz
    // korrekt empfangener stream-start/caps-Events NIE auch nur einen
    // einzigen Puffer, per `GST_DEBUG=input-selector:6,GST_EVENT:5`
    // bestätigt. `activate()` jetzt explizit erst ganz unten, NACH der
    // vollständigen Verlinkung bis zum `tee`.
    let mut read = ReadFormat::V210;
    let mxl_input = MxlVideoInput::new_unsynced_as(pipeline, context.clone(), read_flow_id, |sw, sh| {
        read = read_format(sw, sh, width, height, hwaccel);
        read
    })
        .map_err(|e| format!("MxlVideoInput({name_suffix}, {sender_id}): {e}"))?;
    // CPU-Gate: Start OFFEN, bis die erste `refresh_source_gates`-Runde entscheidet.
    let gate = Arc::new(AtomicBool::new(true));
    mxl_input.tail.set_property("max-duplication-time", RESUME_GAP_NS);
    // Zeitcode: PTS des Eingangsbildes ↔ Ursprungs-Grain der Quelle (für den bildgenauen Zeitcode am Programmausgang, `tc.rs`)
    if let (Some(bridge), Some(pad)) = (crate::tc::bridge(), mxl_input.tail.static_pad("src")) {
        let (sender, ctx) = (sender_id.to_string(), context.clone());
        pad.add_probe(gst::PadProbeType::BUFFER, move |_, info| {
            if let Some(buf) = info.buffer()
                && let Some(pts) = buf.pts()
                && let Some(origin) = omp_mediaio::mxl::buffer_origin_index(&ctx, buf, FRAMERATE_NUMERATOR as i64, FRAMERATE_DENOMINATOR as i64)
            {
                bridge.note_input(&sender, pts.nseconds(), origin);
            }
            gst::PadProbeReturn::Ok
        });
    }
    let (_, elements) = match build_normalized_branch(
        pipeline,
        &mxl_input.tail,
        name_suffix,
        width,
        height,
        Some((mxl_input.width, mxl_input.height, read)),
        hwaccel,
        program_format(hwaccel),
    ) {
        Ok(r) => r,
        Err(e) => {
            remove_mxl_video_input(pipeline, mxl_input);
            return Err(e);
        }
    };
    for el in &elements {
        if let Err(e) = el.sync_state_with_parent() {
            remove_elements(pipeline, &elements);
            remove_mxl_video_input(pipeline, mxl_input);
            return Err(format!("sync_state_with_parent ({name_suffix}): {e}"));
        }
    }
    // `caps` (letztes Element) verlinkt unten auf `tee` — s.
    // `SourceBranch::chain_elements`-Doku für den Grund, warum hier kein
    // fixes `[T; N]`-Destrukturieren mehr passiert.
    let caps = elements.last().cloned().expect("build_normalized_branch always returns at least one element");

    let tee = match gst::ElementFactory::make("tee")
        .property("allow-not-linked", true)
        .build()
    {
        Ok(t) => t,
        Err(e) => {
            remove_elements(pipeline, &elements);
            remove_mxl_video_input(pipeline, mxl_input);
            return Err(format!("tee ({name_suffix}): {e}"));
        }
    };
    if let Err(e) = pipeline.add(&tee) {
        remove_elements(pipeline, &elements);
        remove_mxl_video_input(pipeline, mxl_input);
        return Err(format!("add tee ({name_suffix}): {e}"));
    }
    if let Err(e) = tee.sync_state_with_parent() {
        remove_elements(pipeline, &elements);
        remove_elements(pipeline, &[tee]);
        remove_mxl_video_input(pipeline, mxl_input);
        return Err(format!("sync_state_with_parent (tee {name_suffix}): {e}"));
    }
    if let Err(e) = gst::Element::link(&caps, &tee) {
        remove_elements(pipeline, &elements);
        remove_elements(pipeline, &[tee]);
        remove_mxl_video_input(pipeline, mxl_input);
        return Err(format!("link caps->tee ({name_suffix}): {e}"));
    }

    if let Some(pad) = mxl_input.tail.static_pad("src") {
        dbg_probe(&pad, format!("{}/{name_suffix}/tail", pipeline.name()));
    }
    if let Some(pad) = caps.static_pad("src") {
        dbg_probe(&pad, format!("{}/{name_suffix}/precap", pipeline.name()));
    }
    // `mxl_input`s eigene interne Kette erst JETZT hochziehen, nachdem
    // sie bis zum `tee` vollständig extern verlinkt ist (s. Kommentar
    // oben, Nachtrag 272) — der `tee` selbst toleriert noch unverlinkte
    // Abgriffe (`allow-not-linked: true`, die kommen erst in
    // `tap_source_branch`), nur `appsrc`s EIGENE Kette bis hierhin darf
    // beim Aktivieren keine Lücke mehr haben.
    if activate_now && let Err(e) = mxl_input.activate() {
        remove_elements(pipeline, &elements);
        remove_elements(pipeline, &[tee]);
        remove_mxl_video_input(pipeline, mxl_input);
        return Err(format!("activate MxlVideoInput ({name_suffix}): {e}"));
    }

    Ok(SourceBranch {
        mxl_input: Some(mxl_input),
        feeder: None,
        gate,
        chain_elements: elements,
        tee,
        taps: Vec::new(),
    })
}

/// Liefert das Standbild eines Freezes als Live-Quelle: 25 B/s dasselbe Bild (Puffer-Kopien teilen den Speicher).
/// Folgt dem CPU-Gate wie ein MXL-Eingang (geschlossen = kein Bild gepusht).
struct StillFeeder {
    appsrc: gstreamer_app::AppSrc,
    buffer: gst::Buffer,
    stop: Arc<AtomicBool>,
    started: AtomicBool,
    gate: Arc<AtomicBool>,
}

impl StillFeeder {
    fn start(&self) {
        if self.started.swap(true, Ordering::AcqRel) {
            return;
        }
        let appsrc = self.appsrc.clone();
        let buffer = self.buffer.clone();
        let stop = self.stop.clone();
        let gate = self.gate.clone();
        std::thread::spawn(move || {
            let period = frame_period();
            let mut next = Instant::now();
            while !stop.load(Ordering::Relaxed) {
                if gate.load(Ordering::Relaxed) {
                    let mut b = buffer.copy();
                    if let Some(m) = b.get_mut() {
                        m.set_duration(gst::ClockTime::from_nseconds(period.as_nanos() as u64));
                    }
                    // Fehler sind vorübergehend (Pipeline noch nicht oder nicht mehr PLAYING): weiterlaufen bis `stop`, sonst bliebe
                    // ein beim Neuaufbau vor PLAYING gestarteter Freeze dauerhaft schwarz.
                    let _ = appsrc.push_buffer(b);
                }
                next += period;
                let now = Instant::now();
                if next > now {
                    std::thread::sleep(next - now);
                } else {
                    next = now;
                }
            }
        });
    }
}

impl Drop for StillFeeder {
    fn drop(&mut self) {
        self.stop.store(true, Ordering::Relaxed);
    }
}

/// Schwarzbild als Live-Quelle: EIN Puffer, der in jedem Takt nur neu referenziert wird. Ein `videotestsrc` malte dasselbe Bild
/// 25-mal je Sekunde neu (gemessen 9 % eines Kerns bei 720p, auch wenn Schwarz nirgends zu sehen war).
fn build_black_source(width: u32, height: u32, format: &str) -> Result<StillFeeder, String> {
    let mut caps = pixel_caps(format, width, height);
    let pixel: [u8; 4] = match format {
        "AYUV" => [255, 16, 128, 128],
        "RGBA" | "BGRx" => [0, 0, 0, 255],
        other => return Err(format!("kein Schwarz für {other}")),
    };
    if format == "AYUV" {
        omp_mediaio::mxl::name_colors(&mut caps)?;
    }
    let appsrc = gstreamer_app::AppSrc::builder()
        .caps(&caps)
        .is_live(true)
        .format(gst::Format::Time)
        .do_timestamp(true)
        .block(false)
        .build();
    // Auch bei angehaltener Pipeline kein Anwachsen (nur Referenzen auf denselben Speicher, trotzdem begrenzt).
    appsrc.set_property("max-buffers", 3u64);
    appsrc.set_property("max-bytes", 0u64);
    appsrc.set_property_from_str("leaky-type", "downstream");
    Ok(StillFeeder {
        appsrc,
        buffer: gst::Buffer::from_slice(pixel.repeat((width * height) as usize)),
        stop: Arc::new(AtomicBool::new(false)),
        started: AtomicBool::new(false),
        gate: Arc::new(AtomicBool::new(true)),
    })
}

/// Baut den `SourceBranch` eines Freezes: `appsrc` (RGBA, Mischer-Auflösung) → `tee`, der Feeder startet erst mit
/// `activate_now` bzw. nach den Abgriffen (`add_input_live`), wie der MXL-Reader (Tee-Race-Notiz oben).
fn build_still_branch(
    pipeline: &gst::Pipeline,
    still: &Still,
    name_suffix: &str,
    width: u32,
    height: u32,
    activate_now: bool,
    format: &str,
) -> Result<SourceBranch, String> {
    if still.width != width || still.height != height || still.rgba.len() != (width * height * 4) as usize {
        return Err(format!("Freeze hat {}x{}, der Mischer {}x{}", still.width, still.height, width, height));
    }
    let appsrc = gstreamer_app::AppSrc::builder()
        .caps(&rgba_caps(width, height))
        .is_live(true)
        .format(gst::Format::Time)
        .do_timestamp(true)
        .block(false)
        .build();
    let tee = gst::ElementFactory::make("tee")
        .property("allow-not-linked", true)
        .build()
        .map_err(|e| format!("tee ({name_suffix}): {e}"))?;
    let src_el: gst::Element = appsrc.clone().upcast();
    // Programmformat ≠ RGBA: das Standbild (RGBA-Bytes) wird vor dem tee einmal in das Programmformat gewandelt, damit alle
    // Eingänge eines Selektors identische Caps haben (kein Caps-Wechsel beim Umschalten).
    let mut chain: Vec<gst::Element> = vec![src_el.clone()];
    if format != "RGBA" {
        let conv = gst::ElementFactory::make("videoconvert").build().map_err(|e| format!("videoconvert ({name_suffix}): {e}"))?;
        let caps = gst::ElementFactory::make("capsfilter")
            .property("caps", pixel_caps(format, width, height))
            .build()
            .map_err(|e| format!("capsfilter ({name_suffix}): {e}"))?;
        chain.push(conv);
        chain.push(caps);
    }
    let chain_refs: Vec<&gst::Element> = chain.iter().collect();
    pipeline.add_many(chain_refs.iter().copied()).map_err(|e| format!("add freeze elements ({name_suffix}): {e}"))?;
    if let Err(e) = pipeline.add(&tee) {
        remove_elements(pipeline, &chain);
        return Err(format!("add tee ({name_suffix}): {e}"));
    }
    let mut to_link: Vec<&gst::Element> = chain.iter().collect();
    to_link.push(&tee);
    let linked = gst::Element::link_many(to_link.iter().copied())
        .map_err(|e| format!("link freeze chain->tee ({name_suffix}): {e}"))
        .and_then(|()| tee.sync_state_with_parent().map_err(|e| format!("sync tee ({name_suffix}): {e}")))
        .and_then(|()| {
            chain
                .iter()
                .try_for_each(|el| el.sync_state_with_parent().map(|_| ()).map_err(|e| format!("sync freeze element ({name_suffix}): {e}")))
        });
    if let Err(e) = linked {
        remove_elements(pipeline, &chain);
        remove_elements(pipeline, &[tee]);
        return Err(e);
    }
    let gate = Arc::new(AtomicBool::new(true));
    let feeder = StillFeeder {
        appsrc,
        buffer: gst::Buffer::from_slice(still.rgba.clone()),
        stop: Arc::new(AtomicBool::new(false)),
        started: AtomicBool::new(false),
        gate: gate.clone(),
    };
    if activate_now {
        feeder.start();
    }
    Ok(SourceBranch { mxl_input: None, feeder: Some(feeder), gate, chain_elements: chain, tee, taps: Vec::new() })
}

/// Baut den Elemente-Satz eines `SourceBranch`s vollständig ab (Gegenstück
/// zu `build_source_branch`) — löst zuerst alle noch offenen Abgriffe
/// (`taps`), dann den Rest.
fn teardown_source_branch(pipeline: &gst::Pipeline, branch: SourceBranch) {
    for tap in &branch.taps {
        let _ = tap.queue.set_state(gst::State::Null);
        let _ = pipeline.remove(&tap.queue);
        branch.tee.release_request_pad(&tap.tee_pad);
    }
    // `branch.caps` steckt bereits in `chain_elements` (dessen letztes
    // Element, s. `build_source_branch`) — kein doppelter Eintrag nötig,
    // `remove_elements` verträgt ohnehin ein bereits entferntes Element
    // (stiller No-Op, `let _ = pipeline.remove(el)`).
    if let Some(feeder) = &branch.feeder {
        feeder.stop.store(true, Ordering::Relaxed);
        std::thread::sleep(Duration::from_millis(50));
    }
    remove_elements(pipeline, &branch.chain_elements);
    remove_elements(pipeline, &[branch.tee]);
    if let Some(mxl_input) = branch.mxl_input {
        remove_mxl_video_input(pipeline, mxl_input);
    }
}

/// Zapft `branch` per neuem `tee`-Src-Pad für genau einen Verbraucher an
/// (eigene `queue` dazwischen, s. `SourceTap`-Doku) und verlinkt sie auf
/// den bereits reservierten Ziel-Sink-Pad (z. B. ein `isel`-/`isel_bg`-
/// Sink-Pad). Bei Fehlschlag räumt diese Funktion nur den eigenen,
/// halbfertigen Abgriff ab — `branch` selbst (und bereits erfolgreich
/// verlinkte frühere Abgriffe) bleiben unangetastet, der Aufrufer
/// entscheidet über deren weiteres Schicksal (s. `build_one_input`).
fn tap_source_branch(
    pipeline: &gst::Pipeline,
    branch: &mut SourceBranch,
    name_suffix: &str,
    sink_pad: &gst::Pad,
) -> Result<(), String> {
    let queue = gst::ElementFactory::make("queue")
        .property_from_str("leaky", "downstream")
        .property("max-size-buffers", BRANCH_QUEUE_BUFFERS)
        .property("max-size-bytes", 0u32)
        .property("max-size-time", 0u64)
        .build()
        .map_err(|e| format!("queue (tap {name_suffix}): {e}"))?;
    no_allocation_query(&queue);
    pipeline.add(&queue).map_err(|e| format!("add tap queue ({name_suffix}): {e}"))?;
    if let Err(e) = queue.sync_state_with_parent() {
        let _ = pipeline.remove(&queue);
        return Err(format!("sync_state_with_parent (tap queue {name_suffix}): {e}"));
    }

    let tee_pad = match branch.tee.request_pad_simple("src_%u") {
        Some(p) => p,
        None => {
            let _ = queue.set_state(gst::State::Null);
            let _ = pipeline.remove(&queue);
            return Err(format!("tee: request src pad failed ({name_suffix})"));
        }
    };
    let link_result = queue
        .static_pad("sink")
        .ok_or_else(|| "tap queue: no sink pad".to_string())
        .and_then(|sink| tee_pad.link(&sink).map_err(|e| format!("link tee->tap queue ({name_suffix}): {e}")))
        .and_then(|_| {
            queue
                .static_pad("src")
                .ok_or_else(|| "tap queue: no src pad".to_string())
        })
        .and_then(|src| src.link(sink_pad).map_err(|e| format!("link tap queue->sink ({name_suffix}): {e}")));
    if let Err(e) = link_result {
        branch.tee.release_request_pad(&tee_pad);
        let _ = queue.set_state(gst::State::Null);
        let _ = pipeline.remove(&queue);
        return Err(e);
    }

    if let Some(pad) = queue.static_pad("src") {
        dbg_probe(&pad, format!("{}/{name_suffix}/tap", pipeline.name()));
    }
    branch.taps.push(SourceTap { queue, tee_pad });
    Ok(())
}

/// Baut fg+bg-Abgriffe für genau einen Eingang, EINMAL geteilt über ALLE
/// M/E-Ebenen (`isels`/`isel_bgs`, je ein Element pro Ebene, gleiche
/// Reihenfolge) aus einem einzigen `SourceBranch` (s. dortige Doku).
/// Schlägt irgendein Schritt fehl (z. B. `MxlVideoInput::new` gegen einen
/// Registry-Geist-Sender, dessen Flow bereits per `mxl-info -g`
/// eingesammelt wurde), räumt diese Funktion alles, was sie selbst für
/// DIESEN Eingang bereits angelegt hat, vollständig wieder ab, statt es
/// im (bei anderen Eingängen weiterhin erfolgreichen) `pipeline`
/// verwaisen zu lassen — genau das war die beobachtete OOM-Ursache: ein
/// einzelner kaputter Sender riss früher den GANZEN Build via `?` ab, was
/// den Aufrufer zu wiederholten Voll-Rebuild-Versuchen zwang, von denen
/// jeder erneut denselben Geist traf.
///
/// Startet immer in Highres — s. Moduldoku "Architekturentscheidung
/// 2026-07-22": Lowres wird ausschließlich reaktiv per Hot-Swap-Demote
/// erreicht, nie am Build.
#[allow(clippy::too_many_arguments)]
fn build_one_input(
    pipeline: &gst::Pipeline,
    context: &Arc<MxlContext>,
    isels: &[gst::Element],
    isel_bgs: &[gst::Element],
    isel_pips: &[gst::Element],
    input: &DiscoveredInput,
    pad_index: usize,
    width: u32,
    height: u32,
    hwaccel: omp_mediaio::hwaccel::HwAccel,
    activate_now: bool,
    stills: &StillStore,
) -> Result<(Vec<gst::Pad>, Vec<gst::Pad>, Vec<gst::Pad>, SourceBranch), String> {
    let mut branch = if let Some(id) = input.flow_id.strip_prefix(FREEZE_PREFIX) {
        let still = stills.lock().expect("lock poisoned").get(id).cloned().ok_or_else(|| format!("Freeze {id} nicht im Speicher"))?;
        build_still_branch(pipeline, &still, &format!("input-{pad_index}"), width, height, activate_now, program_format(hwaccel))?
    } else {
        build_source_branch(
            pipeline,
            context,
            &input.flow_id,
            &input.sender_id,
            &format!("input-{pad_index}"),
            width,
            height,
            hwaccel,
            activate_now,
        )?
    };

    // Rollback-Hilfe: alle bereits erfolgreich angeforderten (isel, pad)
    // -Paare, damit ein Fehlschlag auf einer SPÄTEREN Ebene die bereits
    // erfolgreich verlinkten früheren Ebenen sauber wieder freigibt,
    // statt sie an einem halbfertigen `branch` verwaist zu lassen.
    let mut requested: Vec<(&gst::Element, gst::Pad)> = Vec::with_capacity(isels.len() + isel_bgs.len() + isel_pips.len());
    let fail = |branch: SourceBranch, requested: Vec<(&gst::Element, gst::Pad)>, err: String| {
        for (sel, pad) in requested {
            sel.release_request_pad(&pad);
        }
        teardown_source_branch(pipeline, branch);
        Err(err)
    };

    let mut fg_pads = Vec::with_capacity(isels.len());
    for (level_idx, isel) in isels.iter().enumerate() {
        let fg_pad = match isel.request_pad_simple(&format!("sink_{pad_index}")) {
            Some(p) => p,
            None => return fail(branch, requested, format!("isel[{level_idx}]: request sink_{pad_index} failed")),
        };
        if let Err(e) = tap_source_branch(pipeline, &mut branch, &format!("input-{pad_index}-fg{level_idx}"), &fg_pad) {
            isel.release_request_pad(&fg_pad);
            return fail(branch, requested, e);
        }
        requested.push((isel, fg_pad.clone()));
        fg_pads.push(fg_pad);
    }

    let mut bg_pads = Vec::with_capacity(isel_bgs.len());
    for (level_idx, isel_bg) in isel_bgs.iter().enumerate() {
        let bg_pad = match isel_bg.request_pad_simple(&format!("sink_{pad_index}")) {
            Some(p) => p,
            None => return fail(branch, requested, format!("isel_bg[{level_idx}]: request sink_{pad_index} failed")),
        };
        if let Err(e) = tap_source_branch(pipeline, &mut branch, &format!("input-{pad_index}-bg{level_idx}"), &bg_pad) {
            isel_bg.release_request_pad(&bg_pad);
            return fail(branch, requested, e);
        }
        requested.push((isel_bg, bg_pad.clone()));
        bg_pads.push(bg_pad);
    }

    // PIP-Selektor je Ebene (live umschaltbar, kein Rebuild): ein weiterer Abgriff derselben Quelle.
    let mut pip_pads = Vec::with_capacity(isel_pips.len());
    for (level_idx, isel_pip) in isel_pips.iter().enumerate() {
        let pip_pad = match isel_pip.request_pad_simple(&format!("sink_{pad_index}")) {
            Some(p) => p,
            None => return fail(branch, requested, format!("isel_pip[{level_idx}]: request sink_{pad_index} failed")),
        };
        if let Err(e) = tap_source_branch(pipeline, &mut branch, &format!("input-{pad_index}-pip{level_idx}"), &pip_pad) {
            isel_pip.release_request_pad(&pip_pad);
            return fail(branch, requested, e);
        }
        requested.push((isel_pip, pip_pad.clone()));
        pip_pads.push(pip_pad);
    }

    Ok((fg_pads, bg_pads, pip_pads, branch))
}

/// Baut den Vorschau-Ausgang einer Ebene: `input-selector` (mit Schwarz auf sink_0) → `compositor` → MXL.
fn build_pst_output(
    pipeline: &gst::Pipeline,
    context: &Arc<MxlContext>,
    config: &Config,
    level: usize,
    flow_id: &str,
    delay: Arc<AtomicU64>,
) -> Result<(gst::Element, gst::Pad, MxlVideoOutput, StillFeeder), String> {
    let isel = gst::ElementFactory::make("input-selector")
        .name(format!("isel_pst_l{level}"))
        .property("sync-streams", false)
        .build()
        .map_err(|e| format!("input-selector (pst {level}): {e}"))?;
    let comp = gst::ElementFactory::make("compositor")
        .name(format!("comp_pst_l{level}"))
        .property_from_str("background", "black")
        .property("min-upstream-latency", 200_000_000u64)
        .build()
        .map_err(|e| format!("compositor (pst {level}): {e}"))?;
    let black = build_black_source(config.width, config.height, program_format(config.hwaccel))?;
    let black_src: gst::Element = black.appsrc.clone().upcast();
    let black_tee = gst::ElementFactory::make("tee")
        .property("allow-not-linked", true)
        .build()
        .map_err(|e| format!("tee (black pst {level}): {e}"))?;
    let mut out_caps = video_caps(config.width, config.height);
    out_caps.make_mut().set("format", output_format(config.hwaccel));
    if output_format(config.hwaccel) == "AYUV" {
        omp_mediaio::mxl::name_colors(&mut out_caps)?;
    }
    let out = gst::ElementFactory::make("capsfilter").property("caps", out_caps).build().map_err(|e| format!("capsfilter (pst {level}): {e}"))?;
    pipeline.add_many([&isel, &comp, &black_src, &black_tee, &out]).map_err(|e| format!("add pst {level}: {e}"))?;
    gst::Element::link(&black_src, &black_tee).map_err(|e| format!("link black (pst {level}): {e}"))?;
    let (black_caps, _) = build_synthetic_branch(pipeline, &black_tee, &format!("black-pst-l{level}"), config.width, config.height, program_format(config.hwaccel))?;
    let black_pad = isel.request_pad_simple("sink_0").ok_or("isel_pst: sink_0")?;
    black_caps.static_pad("src").ok_or("black-pst: src")?.link(&black_pad).map_err(|e| format!("link black to isel_pst: {e}"))?;
    let comp_pad = comp.request_pad_simple("sink_0").ok_or("comp_pst: sink_0")?;
    ignore_inactive_when_flowing(&comp, &comp_pad);
    comp_pad.set_property("width", config.width as i32);
    comp_pad.set_property("height", config.height as i32);
    isel.static_pad("src").ok_or("isel_pst: src")?.link(&comp_pad).map_err(|e| format!("link isel_pst: {e}"))?;
    gst::Element::link(&comp, &out).map_err(|e| format!("link comp_pst: {e}"))?;
    let new_output = if output_format(config.hwaccel) == "AYUV" { MxlVideoOutput::new_from_ayuv } else { MxlVideoOutput::new_from_rgba };
    let output = new_output(
        pipeline,
        &out,
        context.clone(),
        flow_id,
        &format!("{} PST {}", config.label, level + 1),
        config.width,
        config.height,
        FRAMERATE_NUMERATOR,
        FRAMERATE_DENOMINATOR,
        delay,
    )
    .map_err(|e| format!("MxlVideoOutput (pst {level}): {e}"))?;
    output.set_active(true);
    Ok((isel, black_pad, output, black))
}

/// Ein PIP-Slot einer Ebene (Kapitel 87). Der Selektor wählt die Quelle live (`SetPipSource`), bei "pst:N" folgt er
/// dem Preset der Ebene N. Mit `xform` (Slot ist "2D") läuft das Bild durch `perspective` auf einer ARGB-Zeichenfläche
/// (Außenpixel transparent) und der Pad deckt das ganze Bild; ohne `xform` setzt `apply_pose` nur die Pad-Geometrie.
struct PipSlot {
    isel: gst::Element,
    black_pad: gst::Pad,
    source_pads: HashMap<String, gst::Pad>,
    comp_pad: gst::Pad,
    xform: Option<gst::Element>,
    /// 2D-Slot: `false` = ausgeschaltet, Pufferfluss am Kettenanfang wird verworfen (kein `perspective`-Rechnen im Leerlauf).
    live: Arc<AtomicBool>,
}

/// Eine unabhängige M/E-Bank (Nutzerwunsch 2026-08-14, "dynamische Anzahl
/// an Mischerebenen... jede mit eigenem Output"): eigener Crosspoint
/// (`isel`/`isel_bg`), eigener Compositor (`comp_*_pad`), eigener Keyer/
/// PIP-Zuspieler, eigener `MxlVideoOutput`/NMOS-Sender. Was NICHT hier
/// liegt, weil es zwischen allen Ebenen GETEILT wird (s. `ActivePipeline`):
/// das `gst::Pipeline`-Objekt selbst und die `SourceBranch`es (ein
/// `MxlVideoInput`-Reader pro entdecktem Eingang, nicht pro Ebene — s.
/// dortige Doku, exakt das Sicherheitsziel des Tee-Umbaus).
struct LevelPipeline {
    isel: gst::Element,
    isel_bg: gst::Element,
    pst: Option<PstOutput>,
    black_pad_fg: gst::Pad,
    black_pad_bg: gst::Pad,
    source_pads_fg: HashMap<String, gst::Pad>,
    source_pads_bg: HashMap<String, gst::Pad>,
    /// PIP-Slots (Kapitel 87): feste Reserve, jeder mit eigenem Selektor und Compositor-Pad.
    pips: Vec<PipSlot>,
    comp_fg_pad: gst::Pad,
    comp_bg_pad: gst::Pad,
    comp_keyer_pad: gst::Pad,
    _mxl_output: MxlVideoOutput,
    /// `Some` nur, wenn der Keyer gerade eine echte Fill+Key-Quelle liest
    /// (statt der synthetischen Test-Farbfläche) — hält deren
    /// `MxlVideoInput`s am Leben, sonst stirbt ihr `read_loop`-Thread
    /// beim `Drop` (s. `build_keyfill_tail`).
    _keyer_keyfill: Option<KeyerInputs>,
    /// Fill-Flow, den der Keyer gerade liest (zum Vergleich mit der aufgelösten Quelle nach einer Discovery).
    keyer_flow: Option<String>,
    flowed: Arc<AtomicBool>,
    /// Letztes PGM-Bild (Quelle für Freezes).
    last_frame: Arc<Mutex<Option<gst::Sample>>>,
    /// Zahl der erzeugten PGM-Bilder (Stillstands-Wächter, s. `StallWatch`).
    frames: Arc<AtomicU64>,
    /// Bilder, die der Vordergrund-Selektor ausgegeben hat, und der Stand beim letzten geplanten Wechsel (s. `FlipSettle`).
    fg_frames: Arc<AtomicU64>,
    fg_mark: Arc<AtomicU64>,
    /// Laufzeit (ns), ab der der Vordergrund nach dem Umstellen lückenlos die neue Quelle führt (ab dem dritten Bild, davor kann
    /// noch eines der alten unterwegs sein). 0 = noch nicht da.
    fg_new: Arc<AtomicU64>,
    /// Laufzeit (ns) des jüngsten Bildes hinter dem Vordergrund-Selektor und deren Stand beim letzten geplanten Wechsel: bis dahin
    /// reichen die Bilder der alten Quelle in der Warteschlange des Compositors.
    fg_tail: Arc<AtomicU64>,
    fg_old_tail: u64,
    /// Wie `fg_tail` für den Hintergrund, ohne Schwarz.
    bg_tail: Arc<AtomicU64>,
    /// Laufzeit (ns) des zuletzt ausgegebenen Bildes.
    shown: Arc<AtomicU64>,
}

/// Vorschau-Ausgang (PST) einer Ebene: eigener Selektor über dieselben Quellen, folgt dem Preset. Zeigt die Quelle ohne
/// Keyer/PIP; ein eigener Compositor mit nur einem Pad sorgt für gleichmäßigen Takt wie am Programmausgang.
struct PstOutput {
    isel: gst::Element,
    black_pad: gst::Pad,
    source_pads: HashMap<String, gst::Pad>,
    _output: MxlVideoOutput,
}

/// Mindestzeit ohne neues PGM-Bild, ab der die Pipeline neu gebaut wird.
const STALL_LIMIT: Duration = Duration::from_secs(8);
/// Nach so vielen Bildern am Stück gilt ein Neubau als erfolgreich (Wartezeit wieder Grundwert).
const STALL_HEALTHY_FRAMES: u64 = 250;

/// Erkennt eine stehende Ausgabe (Nutzerbefund 2026-11-26 und 2026-11-10: PGM Head-Index 0, Mischer-Monitor dauerhaft
/// schwarz, weil nach einem Pipeline-Fehler beim Kaltstart niemand neu baute). Reine Entscheidungslogik ohne GStreamer.
/// Jeder erfolglose Neubau verdoppelt die Wartezeit (bis 8-fach), damit ein dauerhafter Fehler nicht im Sekundentakt baut.
#[derive(Default)]
struct StallWatch {
    /// Bildzähler je Ebene beim letzten Fortschritt und dessen Zeitpunkt.
    seen: Vec<(u64, Instant)>,
    retries: u32,
}

impl StallWatch {
    /// `true`, wenn mindestens eine Ebene seit Ablauf der Wartezeit kein neues Bild erzeugt hat. Setzt sich dann zurück.
    fn stalled(&mut self, counts: &[u64], now: Instant) -> bool {
        if self.seen.len() != counts.len() {
            self.seen = counts.iter().map(|&c| (c, now)).collect();
            return false;
        }
        let limit = STALL_LIMIT * (1 << self.retries.min(3));
        let mut stalled = false;
        for (seen, &count) in self.seen.iter_mut().zip(counts) {
            if count != seen.0 {
                *seen = (count, now);
            } else if now.duration_since(seen.1) >= limit {
                stalled = true;
            }
        }
        if stalled {
            self.retries += 1;
            self.seen.clear();
        } else if counts.iter().all(|&c| c >= STALL_HEALTHY_FRAMES) {
            self.retries = 0;
        }
        stalled
    }

    /// Nach einem Neubau aus anderem Grund: neue Zähler, neue Wartezeit.
    fn reset(&mut self) {
        self.seen.clear();
    }
}

/// Leert den Bus der Pipeline und liefert die Fehlermeldungen. Ohne diesen Abruf blieben GStreamer-Fehler unsichtbar
/// (und alle Meldungen sammelten sich unbegrenzt in der Bus-Warteschlange).
fn drain_bus_errors(pipeline: &gst::Pipeline) -> Vec<String> {
    let mut errors = Vec::new();
    let Some(bus) = pipeline.bus() else { return errors };
    while let Some(msg) = bus.pop() {
        if let gst::MessageView::Error(e) = msg.view() {
            let source = msg.src().map(|s| s.path_string().to_string()).unwrap_or_default();
            errors.push(format!("GStreamer: {source}: {} ({})", e.error(), e.debug().unwrap_or_default()));
        }
    }
    errors
}

/// Der volle gebaute Pipeline-Zustand: EIN geteiltes `gst::Pipeline`-
/// Objekt (GStreamer-Elemente können nur innerhalb derselben Pipeline
/// verlinkt werden — `SourceBranch`es lassen sich deshalb nicht über
/// mehrere separate `gst::Pipeline`s teilen, s. `LevelPipeline`-Doku),
/// EIN geteilter Satz `SourceBranch`es (ein Reader pro entdecktem
/// Eingang) und `levels.len()` unabhängige M/E-Bänke (Nutzerwunsch
/// 2026-08-14). `levels.len() == 1` (Default) entspricht exakt dem
/// Vor-Ebenen-Verhalten.
struct ActivePipeline {
    pipeline: gst::Pipeline,
    /// Schwarzbild je Ebene (Thread endet mit dem Eintrag).
    _blacks: Vec<StillFeeder>,
    /// Nie mehr gelesen seit dem Rückbau des Highres/Lowres-Hot-Swaps
    /// (s. Moduldoku "Kapitel 15 Teil 3 (Rest 2) rückgebaut") — hält die
    /// `SourceBranch`es (und damit deren `MxlVideoInput`-Reader-Threads
    /// sowie ihre pro-Ebene-`SourceTap`s) für die Lebensdauer der
    /// Pipeline am Leben, gleicher Grund wie `LevelPipeline`s
    /// `_keyer_keyfill`/`_pip_input`. Ein Eintrag pro entdecktem
    /// Eingang, unabhängig von der Ebenen-Anzahl — s. `SourceBranch`-Doku.
    _branches: HashMap<String, SourceBranch>,
    levels: Vec<LevelPipeline>,
    /// Nächster freier `sink_N`-Index der Selektoren (Eingänge werden zur Laufzeit hinzugefügt/entfernt,
    /// der Zähler wird nie wiederverwendet).
    next_pad_index: usize,
}

impl Drop for ActivePipeline {
    fn drop(&mut self) {
        let _ = self.pipeline.set_state(gst::State::Null);
    }
}

/// Setzt `isel`s `active-pad` auf den Eingang `selected` (Schwarzbild bei
/// `None` oder unbekannter `senderId`) und liefert die tatsächlich aktiv
/// geschaltete `senderId` zurück.
/// So früh vor `takeAt` übergibt der Wartethread den Befehl an den Befehls-Thread (der die Quelle
/// im Hintergrund-Zweig vorbereitet, damit ihre Bilder am Compositor bereitstehen).
const TAKE_AT_EARLY_NS: u64 = 400_000_000;
/// Liefert das Ziel so lange nach seinem erwarteten Bild (Leselatenz eingerechnet) keines, wird trotzdem geschaltet.
const FLIP_TIMEOUT_NS: u64 = 500_000_000;
/// So lange nach einem Wechsel werden Bilder der neuen Quelle von vor `takeAt` noch verworfen (Reste in den Warteschlangen).
const STALE_FILTER_NS: u64 = 2_000_000_000;
/// So lange läuft nach einem geplanten Cut der Vordergrund-Zweig ein (Selektor + Warteschlangen),
/// bevor das Bild von Hintergrund auf Vordergrund zurückgelegt wird.
const FLIP_SETTLE: Duration = Duration::from_millis(200);
/// Höchstens so lange über `takeAt` hinaus wartet ein geplanter Wechsel, bis der vorige ganz abgeschlossen ist.
const PREVIOUS_TAKE_WAIT_NS: u64 = 2_000_000_000;
/// Ab diesem Abstand zum geplanten Wechsel wird eine noch laufende Blende abgeschlossen.
const AT_FADE_WAIT_NS: u64 = 120_000_000;

/// Leselatenz eines Eingangs in ns: um so viel später als sein Zeitstempel erreicht ein Bild den Ausgang.
fn input_latency(input: Option<&Arc<omp_mediaio::mxl::GateStats>>) -> u64 {
    input.map_or(0, |g| g.latency_ns.load(Ordering::Relaxed)).min(1_000_000_000)
}

/// Geplanter Wechsel am Compositor (Kap. 31.4, 127): geschaltet wird nicht zu einer errechneten Zeit, sondern wenn das erste BILD des
/// Ziels mit Ursprung ≥ `takeAt` wirklich da ist. Die Leselatenz eines Eingangs schwankt (gemessen 40 bis 520 ms, auch noch nach dem
/// Laden); jede Rechnung damit ließ alte Bilder der neuen Quelle oder Reste der alten aufblitzen.
///
/// Ablauf: beim Scharfschalten liegt der (unsichtbare) Hintergrund auf Schwarz. Der Probe am Selektor-Eingang des Ziels verwirft
/// dessen Bilder von vor `takeAt`, stellt beim ersten gültigen den Selektor um und merkt sich dessen Laufzeit (`ready`). Der Probe am
/// Compositor-Ausgang legt die Alpha-Werte vor genau dem Ausgangsbild um, für das der Compositor dieses Bild nimmt.
struct FlipJob {
    at_tai_ns: u64,
    /// `true`: harter Wechsel (Alpha umlegen, dann `FlipDone`); `false`: Überblendung per `AutoTrans` anstoßen.
    cut: bool,
    target: Option<String>,
    /// Laufzeit (ns) des ersten gültigen Bildes am Hintergrund-Eingang.
    ready: Option<u64>,
    /// Ursprungszeit dieses Bildes (TAI ns), fürs Protokoll.
    origin: u64,
    /// Ohne Bildstempel am Ziel (Schwarz, Standbild): Ausgangszeit (TAI ns), zu der das bisherige Programm `takeAt` erreicht.
    fixed: Option<u64>,
    /// Ausgangszeit (TAI ns), zu der auch ohne Bild geschaltet wird.
    deadline: u64,
    /// Lesezustand des Ziels (Leselatenz).
    input: Option<Arc<omp_mediaio::mxl::GateStats>>,
    isel_bg: gst::Element,
    /// Laufzeit (ns) des jüngsten Quellenbildes hinter dem Hintergrund-Selektor: Bilder der alten Quelle können in der Warteschlange
    /// des Compositors in der Zukunft liegen, dahinter erst darf das neue anfangen.
    bg_tail: Arc<AtomicU64>,
    comp_fg: gst::Pad,
    comp_bg: gst::Pad,
    tx: Sender<Command>,
}

static FLIPS: std::sync::LazyLock<Mutex<HashMap<usize, FlipJob>>> = std::sync::LazyLock::new(|| Mutex::new(HashMap::new()));

/// Schranken am Vordergrund einer Ebene rund um einen geplanten Wechsel.
#[derive(Default)]
struct FgLimits {
    /// (Quelle, ab): Bilder der neuen Quelle mit älterem Ursprung verwerfen, bis (TAI ns).
    not_before: Option<(String, u64, u64)>,
    /// (Quelle, bis): ab diesem Ursprung zeigt die alte Quelle nur noch ihr letztes erlaubtes Bild.
    not_after: Option<(String, u64)>,
}

static FG_LIMITS: std::sync::LazyLock<Mutex<HashMap<usize, FgLimits>>> = std::sync::LazyLock::new(|| Mutex::new(HashMap::new()));

/// Ob auf einer Ebene ein geplanter Wechsel scharf ist (Parameter `takePending`).
pub fn take_pending() -> bool {
    !FLIPS.lock().expect("lock poisoned").is_empty()
}

/// Ein sofortiger Wechsel hebt die Schranken des letzten geplanten auf.
fn release_fg_limits(level: usize) {
    FG_LIMITS.lock().expect("lock poisoned").remove(&level);
}

fn planned_level(cmd: &Command) -> Option<usize> {
    match cmd {
        Command::Take(l, _) | Command::Cut(l, _) | Command::AutoTrans(l, _) => Some(*l),
        _ => None,
    }
}

/// Vorgemerkte Wechsel je Ebene (laufende Nummer → `takeAt`). Ein neuer verdrängt ältere für denselben oder einen späteren Zeitpunkt:
/// wer sie bestellt hat, hat es sich anders überlegt — sonst stünde am Ende der überholte auf Sendung. Frühere bleiben.
#[derive(Default)]
struct Plans {
    seq: u64,
    levels: HashMap<usize, HashMap<u64, u64>>,
}

impl Plans {
    fn add(&mut self, level: usize, at: u64) -> u64 {
        self.seq += 1;
        let l = self.levels.entry(level).or_default();
        l.retain(|_, a| *a < at);
        l.insert(self.seq, at);
        self.seq
    }

    fn valid(&self, level: usize, seq: u64) -> bool {
        self.levels.get(&level).is_some_and(|l| l.contains_key(&seq))
    }

    fn done(&mut self, level: usize, seq: u64) {
        if let Some(l) = self.levels.get_mut(&level) {
            l.remove(&seq);
        }
    }
}

#[cfg(test)]
mod plan_tests {
    use super::Plans;

    #[test]
    fn a_new_plan_replaces_later_ones_and_keeps_earlier_ones() {
        let mut p = Plans::default();
        let (first, late, other) = (p.add(0, 100), p.add(0, 300), p.add(1, 300));
        let new = p.add(0, 200);
        assert!(p.valid(0, first) && !p.valid(0, late) && p.valid(0, new) && p.valid(1, other));
        let same = p.add(0, 200);
        assert!(!p.valid(0, new) && p.valid(0, same), "derselbe Zeitpunkt: der letzte Auftrag gilt");
        p.done(0, first);
        assert!(!p.valid(0, first));
    }
}

fn armed_target(level: usize) -> Option<Option<String>> {
    FLIPS.lock().expect("lock poisoned").get(&level).map(|j| j.target.clone())
}

fn running_ns(pad: &gst::Pad, pts: gst::ClockTime) -> Option<u64> {
    let ev = pad.sticky_event::<gst::event::Segment>(0)?;
    Some(ev.segment().downcast_ref::<gst::ClockTime>()?.to_running_time(pts)?.nseconds())
}

fn to_tai(el: &gst::Element, running: u64) -> Option<u64> {
    let (clock, base) = (el.clock()?, el.base_time()?);
    omp_mediaio::timebase::running_to_tai(running, base.nseconds(), clock.time().nseconds(), omp_mediaio::timebase::tai_now_ns())
}

/// Ursprungszeit (TAI ns) eines Bildes aus dem Stempel des MXL-Eingangs; `None` bei Schwarz und Standbildern.
pub(crate) fn origin_tai(buffer: &gst::Buffer) -> Option<u64> {
    let meta = buffer.meta::<gst::ReferenceTimestampMeta>()?;
    (meta.reference() == omp_mediaio::mxl::tai_reference_caps().as_ref()).then(|| meta.timestamp().nseconds())
}

/// Ist dieses Bild das von `at` oder ein späteres? Ein halbes Bild Toleranz: `takeAt` liegt nie genau auf der Bildgrenze.
fn reaches(origin: u64, at: u64) -> bool {
    origin.saturating_add(frame_period().as_nanos() as u64 / 2) >= at
}

/// Probe am Hintergrund-Eingang einer Quelle: wartet auf das erste Bild eines geplanten Wechsels, s. [`FlipJob`].
fn attach_bg_watch(pad: &gst::Pad, level: usize, sender_id: &str) {
    let sender = sender_id.to_string();
    pad.add_probe(gst::PadProbeType::BUFFER, move |pad, info| {
        let switch = {
            let mut flips = FLIPS.lock().expect("lock poisoned");
            let Some(job) = flips.get_mut(&level).filter(|j| j.ready.is_none() && j.target.as_deref() == Some(sender.as_str())) else {
                return gst::PadProbeReturn::Ok;
            };
            let Some(running) = info.buffer().and_then(|b| b.pts()).and_then(|p| running_ns(pad, p)) else { return gst::PadProbeReturn::Ok };
            // Ohne Stempel (Hardware-Umwandlung verliert ihn womöglich): aus Laufzeit und Leselatenz.
            let origin = info
                .buffer()
                .and_then(origin_tai)
                .or_else(|| Some(to_tai(&pad.parent_element()?, running)?.saturating_sub(input_latency(job.input.as_ref()))))
                .unwrap_or(u64::MAX);
            if reaches(origin, job.at_tai_ns) && (!job.cut || running > job.bg_tail.load(Ordering::Relaxed)) {
                job.ready = Some(running);
                job.origin = origin;
                // Nach einem Neuaufbau der Pipeline gehört der Selektor des Auftrags nicht mehr dazu.
                (job.cut && pad.parent_element().as_ref() == Some(&job.isel_bg)).then(|| job.isel_bg.clone())
            } else if job.cut {
                // `Handled` statt `Drop`: kein GStreamer-CRITICAL je Bild.
                info.data.take();
                return gst::PadProbeReturn::Handled;
            } else {
                None
            }
        };
        // Sperre schon los: das Umstellen meldet sich beim Selektor, der selbst sperrt.
        if let Some(isel) = switch {
            isel.set_property("active-pad", pad);
        }
        gst::PadProbeReturn::Ok
    });
}

/// Um so viel ältere Zeiten trägt das Schwarz im Hintergrund, solange ein geplanter Schnitt wartet: Bilder einer MXL-Quelle kommen
/// etwa ein Bild nach ihrer Zeit an, zeitgleiches Schwarz läge sonst über dem ersten Bild der neuen Quelle.
const BLACK_BACKDATE_NS: u64 = 120_000_000;

/// Probe am Schwarz-Eingang des Hintergrund-Selektors, s. [`BLACK_BACKDATE_NS`].
fn attach_black_backdate(pad: &gst::Pad, level: usize) {
    pad.add_probe(gst::PadProbeType::BUFFER, move |_, info| {
        if FLIPS.lock().expect("lock poisoned").get(&level).is_some_and(|j| j.fixed.is_none())
            && let Some(gst::PadProbeData::Buffer(b)) = &mut info.data
            && let Some(pts) = b.pts()
        {
            let b = b.make_mut();
            b.set_pts(pts.saturating_sub(gst::ClockTime::from_nseconds(BLACK_BACKDATE_NS)));
        }
        gst::PadProbeReturn::Ok
    });
}

/// Probe am Vordergrund-Eingang einer Quelle: hält die Schranken aus [`FgLimits`] ein.
fn attach_fg_limits(pad: &gst::Pad, level: usize, sender_id: &str) {
    let sender = sender_id.to_string();
    let last_good: Mutex<Option<gst::Buffer>> = Mutex::new(None);
    pad.add_probe(gst::PadProbeType::BUFFER, move |_, info| {
        let Some(origin) = info.buffer().and_then(origin_tai) else { return gst::PadProbeReturn::Ok };
        let (stale, beyond) = match FG_LIMITS.lock().expect("lock poisoned").get(&level) {
            None => (false, None),
            Some(l) => (
                l.not_before.as_ref().is_some_and(|(s, at, until)| *s == sender && !reaches(origin, *at) && omp_mediaio::timebase::tai_now_ns() < *until),
                l.not_after.as_ref().filter(|(s, _)| *s == sender).map(|(_, until)| reaches(origin, *until)),
            ),
        };
        if stale {
            info.data.take();
            return gst::PadProbeReturn::Handled;
        }
        let mut good = last_good.lock().expect("lock poisoned");
        match (beyond, &mut info.data) {
            // Letztes erlaubtes Bild mit der Zeit des gesperrten: der Compositor läuft ohne Warten weiter.
            (Some(true), Some(gst::PadProbeData::Buffer(b))) => {
                if let Some(g) = good.as_ref() {
                    let mut copy = g.copy();
                    if let Some(m) = copy.get_mut() {
                        m.set_pts(b.pts());
                        m.set_duration(b.duration());
                    }
                    *b = copy;
                    return gst::PadProbeReturn::Ok;
                }
                info.data.take();
                gst::PadProbeReturn::Handled
            }
            (_, Some(gst::PadProbeData::Buffer(b))) => {
                // Nur eine Referenz, kein Kopieren.
                *good = Some(b.clone());
                gst::PadProbeReturn::Ok
            }
            _ => gst::PadProbeReturn::Ok,
        }
    });
}

/// Hängt den Wechsel-Probe an den Ausgang des Compositors einer Ebene; liefert die Laufzeit (ns) des zuletzt ausgegebenen Bildes.
fn attach_flip_probe(comp: &gst::Element, level: usize, frame_ns: u64) -> Arc<AtomicU64> {
    let shown = Arc::new(AtomicU64::new(0));
    let Some(src) = comp.static_pad("src") else { return shown };
    let shown_probe = shown.clone();
    src.add_probe(gst::PadProbeType::BUFFER, move |pad, info| {
        let Some(running) = info.buffer().and_then(|b| b.pts()).and_then(|p| running_ns(pad, p)) else { return gst::PadProbeReturn::Ok };
        shown_probe.store(running, Ordering::Release);
        let mut flips = FLIPS.lock().expect("lock poisoned");
        let Some(job) = flips.get(&level) else { return gst::PadProbeReturn::Ok };
        let Some(tai) = pad.parent_element().and_then(|el| to_tai(&el, running)) else { return gst::PadProbeReturn::Ok };
        // Das nächste Ausgangsbild beginnt bei `running + frame_ns`; der Compositor nimmt dafür ein Eingangsbild, das vor dessen Ende beginnt.
        let due = match (job.ready, job.fixed) {
            (Some(ready), _) => running + 2 * frame_ns > ready + 1_000_000,
            (None, Some(fixed)) => tai + frame_ns + frame_ns / 2 + 500_000 >= fixed,
            (None, None) => false,
        };
        if (due || tai + frame_ns >= job.deadline)
            && let Some(job) = flips.remove(&level)
        {
            drop(flips);
            if let Some(id) = &job.target {
                let until = omp_mediaio::timebase::tai_now_ns() + STALE_FILTER_NS;
                FG_LIMITS.lock().expect("lock poisoned").entry(level).or_default().not_before = Some((id.clone(), job.at_tai_ns, until));
            }
            flip_log(level, job.at_tai_ns, if job.origin != 0 { job.origin } else { tai }, frame_ns);
            if job.cut {
                if job.ready.is_none() && job.fixed.is_none() {
                    eprintln!("omp-video-mixer-me: geplanter Schnitt ohne Bild der neuen Quelle {:?}", job.target);
                }
                job.comp_bg.set_property("alpha", 1.0f64);
                job.comp_fg.set_property("alpha", 0.0f64);
                let _ = job.tx.send(Command::FlipDone(level, job.target));
            } else {
                let _ = job.tx.send(Command::AutoTrans(level, true));
            }
        }
        gst::PadProbeReturn::Ok
    });
    shown
}

/// Protokoll der geplanten Wechsel (`takeAt`, Kap. 109 D1): je Wechsel Ebene, der verlangte Zeitpunkt, die TAI-Zeit des Bildes, auf dem der
/// Wechsel am Compositor liegt, und dessen Rasterindex (auf das Bildraster gerundet, wie beim Beschriften der Bilder). Zwei Mischer, die
/// denselben `takeAt` im selben Bild ausführen, haben denselben Rasterindex — das macht den Gleichschritt von Primär und Standby messbar.
static TAKE_AT_LOG: std::sync::LazyLock<Mutex<std::collections::VecDeque<(usize, u64, u64, u64)>>> =
    std::sync::LazyLock::new(|| Mutex::new(std::collections::VecDeque::new()));

fn flip_log(level: usize, at: u64, frame_tai: u64, frame_ns: u64) {
    if frame_ns == 0 {
        return;
    }
    let mut log = TAKE_AT_LOG.lock().expect("lock poisoned");
    if log.len() >= 64 {
        log.pop_front();
    }
    log.push_back((level, at, frame_tai, (frame_tai + frame_ns / 2) / frame_ns));
}

/// Die letzten geplanten Wechsel als JSON-Liste (Parameter `takeAtLog`).
pub fn take_at_log_json() -> String {
    let log = TAKE_AT_LOG.lock().expect("lock poisoned");
    serde_json::Value::Array(
        log.iter()
            .map(|(level, at, tai, idx)| serde_json::json!({"level": level, "at": at, "frameTai": tai, "frameIndex": idx}))
            .collect(),
    )
    .to_string()
}

/// Kopiert das letzte PGM-Bild der Ebene als RGBA-Standbild (Mischer-Auflösung, ohne Zeilen-Padding).
fn capture_still(lvl: &LevelPipeline, width: u32, height: u32) -> Result<Still, String> {
    let sample = lvl.last_frame.lock().expect("lock poisoned").clone().ok_or("noch kein Bild am Ausgang")?;
    let caps = sample.caps().ok_or("Bild ohne Caps")?;
    let st = caps.structure(0).ok_or("Caps ohne Struktur")?;
    let fmt = st.get::<&str>("format").unwrap_or("?");
    let (w, h) = (st.get::<i32>("width").unwrap_or(0) as u32, st.get::<i32>("height").unwrap_or(0) as u32);
    if !matches!(fmt, "RGBA" | "AYUV") || w != width || h != height {
        return Err(format!("Ausgangsbild ist {fmt} {w}x{h}, erwartet RGBA oder AYUV {width}x{height}"));
    }
    let buffer = sample.buffer().ok_or("Bild ohne Puffer")?;
    let map = buffer.map_readable().map_err(|e| format!("Puffer nicht lesbar: {e}"))?;
    if map.len() != (width * height * 4) as usize {
        return Err(format!("Ausgangsbild hat {} Bytes, erwartet {}", map.len(), width * height * 4));
    }
    // Standbilder werden als RGBA geführt: das Programmformat (AYUV) einmalig über GStreamer zurückwandeln.
    let rgba = if fmt == "AYUV" { convert_frame_to_rgba(map.as_slice(), fmt, width, height)? } else { map.as_slice().to_vec() };
    if rgba.len() != (width * height * 4) as usize {
        return Err(format!("Freeze-Bild hat {} Bytes, erwartet {}", rgba.len(), width * height * 4));
    }
    Ok(Still { width, height, rgba })
}

/// Aufgelöste PIP-Quelle einer Ebene: "pst:N" (1-basierte Ebene N) folgt dem Preset-Bus dieser Ebene,
/// alles andere ist eine Sender-ID.
fn pip_target(source: &Option<String>, preset: &[Option<String>]) -> Option<String> {
    let id = source.as_ref()?;
    match id.strip_prefix("pst:") {
        Some(n) => n.parse::<usize>().ok().and_then(|n| n.checked_sub(1)).and_then(|i| preset.get(i).cloned().flatten()),
        None => Some(id.clone()),
    }
}

/// Schleifenschutz: zeigt `sender` (direkt oder über andere Ebenen) auf das Ausgangsbild der Ebene `level`?
/// Ein Ebenen-Ausgang ist ein Eingang, dessen Flow der PGM-Flow einer Ebene ist; seine Abhängigkeiten sind
/// Programm, Preset und PIP-Quelle dieser Ebene.
fn feeds_level(
    sender: &str,
    level: usize,
    config: &Config,
    inputs: &[DiscoveredInput],
    program: &[Option<String>],
    preset: &[Option<String>],
    pip_sources: &[Vec<Option<String>>],
    visited: &mut HashSet<usize>,
) -> bool {
    let Some(input) = inputs.iter().find(|i| i.sender_id == sender) else { return false };
    let Some(j) = config.flow_ids.iter().position(|f| *f == input.flow_id) else { return false };
    if j == level {
        return true;
    }
    if !visited.insert(j) {
        return false;
    }
    let mut deps = vec![program.get(j).cloned().flatten(), preset.get(j).cloned().flatten()];
    deps.extend(pip_sources.get(j).into_iter().flatten().map(|src| pip_target(src, preset)));
    deps.iter().flatten().any(|d| feeds_level(d, level, config, inputs, program, preset, pip_sources, visited))
}

/// Stellt je Ebene den PIP-Selektor auf die aufgelöste Quelle (Schwarz bei unbekannter Quelle oder Schleife).
/// Billig genug für jede Schleifenrunde: schaltet nur, wenn sich etwas geändert hat.
fn apply_pip_sources(
    p: &ActivePipeline,
    config: &Config,
    inputs: &[DiscoveredInput],
    program: &[Option<String>],
    preset: &[Option<String>],
    pip_sources: &[Vec<Option<String>>],
) {
    for (level, lvl) in p.levels.iter().enumerate() {
        for (slot_idx, slot) in lvl.pips.iter().enumerate() {
            let src = pip_sources.get(level).and_then(|v| v.get(slot_idx)).cloned().flatten();
            let target = pip_target(&src, preset).filter(|id| {
                !feeds_level(id, level, config, inputs, program, preset, pip_sources, &mut HashSet::new())
            });
            let want = target.as_ref().and_then(|id| slot.source_pads.get(id));
            let ok = match want {
                Some(pad) => is_active_pad(&slot.isel, Some(pad)),
                None => is_active_pad(&slot.isel, Some(&slot.black_pad)),
            };
            if !ok {
                slot.isel.set_property("active-pad", want.unwrap_or(&slot.black_pad));
            }
        }
    }
}

fn switch_isel(isel: &gst::Element, pads: &HashMap<String, gst::Pad>, black: &gst::Pad, selected: &Option<String>) -> Option<String> {
    let pad = selected
        .as_ref()
        .and_then(|id| pads.get(id).map(|pad| (id.clone(), pad)));
    match pad {
        Some((id, pad)) => {
            isel.set_property("active-pad", pad);
            Some(id)
        }
        None => {
            isel.set_property("active-pad", black);
            None
        }
    }
}

/// Wie lange ein Eingang nach dem letzten Einsatz (Programm oder Preset)
/// noch „warm" bleibt, bevor sein CPU-Gate schließt.
const GATE_GRACE: Duration = Duration::from_secs(2);

/// Führt der Vordergrund am Ausgang schon die neue Quelle? Die Warteschlange des Compositors kann noch Bilder der alten mit Zeiten
/// weit voraus enthalten (deren Leselatenz).
fn fg_caught_up(lvl: &LevelPipeline) -> bool {
    let frame = frame_period().as_nanos() as u64;
    let (shown, new) = (lvl.shown.load(Ordering::Acquire), lvl.fg_new.load(Ordering::Relaxed));
    new != 0 && shown >= new + frame && shown >= lvl.fg_old_tail + 2 * frame
}

/// Legt das Bild nach einem geplanten Schnitt vom Hintergrund auf den Vordergrund zurück (beide zeigen dieselbe Quelle).
fn settle_on_fg(lvl: &LevelPipeline) {
    lvl.comp_fg_pad.set_property("alpha", 1.0f64);
    lvl.comp_bg_pad.set_property("alpha", 0.0f64);
    set_pos(&lvl.comp_fg_pad, 0, 0);
    set_pos(&lvl.comp_bg_pad, 0, 0);
}

/// Hintergrund auf die neue Programmquelle mitziehen — außer ein geplanter Schnitt wartet dort gerade auf sein Bild.
fn bg_follows(lvl: &LevelPipeline, level: usize, selected: &Option<String>) {
    if armed_target(level).is_none() {
        switch_isel(&lvl.isel_bg, &lvl.source_pads_bg, &lvl.black_pad_bg, selected);
    }
}

fn is_active_pad(isel: &gst::Element, pad: Option<&gst::Pad>) -> bool {
    match (isel.property::<Option<gst::Pad>>("active-pad"), pad) {
        (Some(active), Some(p)) => &active == p,
        _ => false,
    }
}

/// CPU-Befund 2026-10-02: jeder angeschlossene Eingang wurde dauernd mit
/// voller Bildrate nach RGBA konvertiert/skaliert — auch wenn er weder auf
/// Programm (`isel`) noch auf Preset (`isel_bg`) lag; bei acht Eingängen
/// liefen sechs davon umsonst. Dieses Gate lässt die Puffer eines Eingangs
/// nur durch, solange er auf irgendeiner Ebene als `active-pad` eines
/// Selektors oder als Preset gewählt ist (sonst fehlte beim CUT das erste
/// Bild und das alte stünde so lange), plus `GATE_GRACE` danach
/// (und beim ersten Sehen, damit ein frisch gebauter Eingang warm startet).
/// Wird am Anfang JEDER Schleifenrunde des Pipeline-Threads aufgerufen —
/// also unmittelbar nach jedem Kommando (`SelectPreset` öffnet das Gate
/// binnen eines Bildes), höchstens 500 ms nach Änderungen aus dem
/// Auto-Transition-Thread.
fn refresh_source_gates(p: &ActivePipeline, last_used: &mut HashMap<String, Instant>, pinned: &HashSet<&str>, preset: &[Option<String>]) {
    let now = Instant::now();
    let min = MIN_LATENCY_NS.load(Ordering::Relaxed);
    let fixed = LATENCY_FIXED.load(Ordering::Relaxed);
    let mut delays = std::collections::BTreeMap::new();
    let mut overrun = 0;
    for (id, b) in &p._branches {
        if let Some(g) = b.mxl_input.as_ref().map(|i| i.gate_stats()) {
            g.min_ns.store(min, Ordering::Relaxed);
            g.fixed.store(fixed, Ordering::Relaxed);
            delays.insert(id.clone(), input_latency(Some(&g)) / 1_000_000);
            if min != 0 {
                overrun = overrun.max(g.need_ns.load(Ordering::Relaxed).saturating_sub(min));
            }
        }
    }
    OVERRUN_NS.store(overrun, Ordering::Relaxed);
    *INPUT_DELAYS.lock().expect("lock poisoned") = delays;
    let armed: Vec<String> = FLIPS.lock().expect("lock poisoned").values().filter_map(|j| j.target.clone()).collect();
    for (id, branch) in &p._branches {
        // `pinned`: Ersatz-Quellen einer laufenden Übergabe bleiben warm, damit der Wechsel ein laufendes Bild vorfindet.
        let in_use = pinned.contains(id.as_str())
            || preset.iter().flatten().any(|p| p == id)
            || armed.contains(id)
            || p.levels.iter().any(|lvl| {
                is_active_pad(&lvl.isel, lvl.source_pads_fg.get(id))
                    || is_active_pad(&lvl.isel_bg, lvl.source_pads_bg.get(id))
                    || lvl.pips.iter().any(|slot| is_active_pad(&slot.isel, slot.source_pads.get(id)))
                    || lvl.pst.as_ref().is_some_and(|s| is_active_pad(&s.isel, s.source_pads.get(id)))
            });
        let seen = last_used.entry(id.clone()).or_insert(now);
        if in_use {
            *seen = now;
        }
        let open = in_use || now.duration_since(*seen) < GATE_GRACE;
        branch.set_open(open);
    }
    let input = p.levels.first().and_then(|l| p._branches.iter().find(|(id, _)| is_active_pad(&l.isel, l.source_pads_fg.get(*id)))).and_then(|(_, b)| b.mxl_input.as_ref());
    PROGRAM_DELAY_NS.store(input_latency(input.map(|i| i.gate_stats()).as_ref()), Ordering::Relaxed);
}

/// Leselatenz der Programmquelle (erste Ebene): so viel später als am Ausgang des Zuspielers erscheint ein Bild am Programmausgang.
static PROGRAM_DELAY_NS: AtomicU64 = AtomicU64::new(0);

/// Vorgabe `setInputLatency` (ns, 0 = keine): so spät erscheint jedes Eingangsbild mindestens am Ausgang.
static MIN_LATENCY_NS: AtomicU64 = AtomicU64::new(0);
/// Größte einstellbare Vorgabe: die Warteschlange eines Eingangs fasst 40 Bilder.
pub const MAX_INPUT_LATENCY_MS: u64 = 800;

/// Vorgabe fest statt Untergrenze (Kap. 129) bzw. vom Workflow gesetzt (dann lässt die Playout-Automation sie stehen).
static LATENCY_FIXED: AtomicBool = AtomicBool::new(false);
static LATENCY_MANAGED: AtomicBool = AtomicBool::new(false);
/// So viel braucht der langsamste Eingang über die Vorgabe hinaus (ns).
static OVERRUN_NS: AtomicU64 = AtomicU64::new(0);

pub fn set_latency_flags(fixed: Option<bool>, managed: Option<bool>) {
    if let Some(v) = fixed {
        LATENCY_FIXED.store(v, Ordering::Relaxed);
    }
    if let Some(v) = managed {
        LATENCY_MANAGED.store(v, Ordering::Relaxed);
    }
}

pub fn latency_managed() -> bool {
    LATENCY_MANAGED.load(Ordering::Relaxed)
}

pub fn input_overrun_ms() -> u64 {
    OVERRUN_NS.load(Ordering::Relaxed) / 1_000_000
}

pub fn set_input_latency_ms(ms: u64) {
    MIN_LATENCY_NS.store(ms.min(MAX_INPUT_LATENCY_MS) * 1_000_000, Ordering::Relaxed);
}

pub fn input_latency_ms() -> u64 {
    MIN_LATENCY_NS.load(Ordering::Relaxed) / 1_000_000
}

/// Leselatenz je Eingang (Sender-ID → ms) als JSON, Parameter `inputDelays`.
static INPUT_DELAYS: std::sync::LazyLock<Mutex<std::collections::BTreeMap<String, u64>>> = std::sync::LazyLock::new(Default::default);

pub fn input_delays_json() -> String {
    serde_json::to_string(&*INPUT_DELAYS.lock().expect("lock poisoned")).unwrap_or_default()
}

/// Parameter `programDelayMs`.
pub fn program_delay_ms() -> u64 {
    PROGRAM_DELAY_NS.load(Ordering::Relaxed) / 1_000_000
}

/// Ob für `level` gerade ein ECHTER Hintergrund-Animations-Thread läuft
/// (nur `AutoTrans` startet einen) — anders als das gröbere
/// `fading[level]`-Flag, das AUCH "T-Bar wurde per Hand gezogen und
/// mitten in der Bewegung losgelassen, kein Thread aktiv" mit abdeckt
/// (`SetTransitionPosition` setzt `fading[level]=true` beim Start einer
/// Drag-Session, räumt es aber nur bei `pos>=1.0` wieder auf — ein an
/// beliebiger Zwischenposition losgelassener T-Bar lässt es bewusst
/// stehen, echtes Hardware-Verhalten: der Bediener kann eine Blende
/// mitten parken). Bugfund 2026-09-28 (Nutzermeldung: eine Aufnahme auf
/// Programm oder BLK schalten hatte gar keine Wirkung mehr, "alte"
/// Quelle blieb dauerhaft on air) — `Cut`/`Take`/`AutoTrans` prüften
/// bisher gegen genau dieses `fading[level]`, blockierten sich dadurch
/// nach jedem nur teilweise gezogenen T-Bar selbst PERMANENT, obwohl der
/// Code-Kommentar bei `Cut` das Gegenteil dokumentierte ("CUT ersetzt
/// einen eventuell mitten geparkten manuellen Zug" — das war nie
/// erreichbar, weil die Sperre davor schon griff). `SetTransitionPosition`
/// selbst prüfte schon immer korrekt gegen den echten Thread-Zustand
/// (s. dort) — dieselbe Prüfung jetzt auch hier.
fn auto_trans_running(fade_threads: &[Arc<Mutex<Option<std::thread::JoinHandle<()>>>>], level: usize) -> bool {
    fade_threads
        .get(level)
        .is_some_and(|h| h.lock().expect("lock poisoned").as_ref().is_some_and(|handle| !handle.is_finished()))
}

/// Beendet eine laufende Überblendung sofort (Sprung auf deren Endbild) und wartet auf den Rampen-Thread (höchstens ein Schritt).
/// Für zwingende Wechsel der Automation: ein Take darf nie an einer noch laufenden Blende scheitern — sonst bliebe das Programm auf
/// der alten Quelle, die gleich danach freigegeben wird.
fn finish_fade_now(fade_threads: &[Arc<Mutex<Option<std::thread::JoinHandle<()>>>>], fading: &[Arc<AtomicBool>], level: usize) {
    if let Some(f) = fading.get(level) {
        f.store(false, Ordering::Release);
    }
    if let Some(handle) = fade_threads.get(level).and_then(|t| t.lock().expect("lock poisoned").take()) {
        let _ = handle.join();
    }
}

/// Quelle, die eine Ebene zeigen soll, für die es (noch) keinen Eingang gibt: wird vorgemerkt und nachgeholt, sobald er da ist —
/// auch wenn der Mischer den Sender noch gar nicht kennt (eben erst gestarteter Kanal-Player).
fn pending_for(applied: &Option<String>, wanted: &Option<String>) -> Option<String> {
    match (applied, wanted) {
        (None, Some(id)) => Some(id.clone()),
        _ => None,
    }
}

/// Liefert die `sender_id`s aus `inputs`, für die `build_one_input`
/// keinen Pad in `pads` anlegen konnte (Registry-Discovery vs. tatsächlich
/// lesbarer MXL-Flow ist ein bekanntes Zeitfenster, s. Moduldoku "Start-
/// Race zwischen IS-04-Sender-Discovery und MXL-Flow-Verfügbarkeit"
/// unten): Grundlage für die Retry-Logik der Haupt-Loop, statt einen
/// einmal übersprungenen Eingang bis zur nächsten echten Mengenänderung
/// dauerhaft schwarz zu lassen.
fn missing_input_ids(inputs: &[DiscoveredInput], pads: &HashMap<String, gst::Pad>) -> Vec<String> {
    inputs
        .iter()
        .map(|i| i.sender_id.clone())
        .filter(|id| !pads.contains_key(id))
        .collect()
}

/// Füttert `monitor.activity` (BCP-008-01 `connectionStatus`, s.
/// `run()`s Monitor-Doku) direkt aus `missing_input_ids()`s Ergebnis —
/// an beiden Stellen aufgerufen, an denen die Hauptschleife das ohnehin
/// schon berechnet.
fn report_missing_inputs(monitor: &omp_node_sdk::Monitor, missing: &[String], shown: &Mutex<Vec<String>>) {
    *shown.lock().expect("lock poisoned") = missing.to_vec();
    let delay = monitor.status_reporting_delay();
    let level = if missing.is_empty() { omp_node_sdk::HealthLevel::Healthy } else { omp_node_sdk::HealthLevel::Unhealthy };
    monitor.activity.observe(
        level,
        delay,
        (!missing.is_empty()).then(|| format!("{} Crosspoint-Eingang/-Eingänge nicht lesbar (Flow not found): {missing:?}", missing.len())).as_deref(),
    );
}

/// Teiler der Zeichenfläche eines 2D-Slots: ab 1080p halbe Auflösung (der Slot rechnet jedes Bild auf Vollbildgröße
/// durch `perspective`, ca. 3 ms je 360p-Bild gemessen, `examples/persp_probe.rs`); der Compositor-Pad skaliert wieder hoch.
pub fn pip_2d_div(height: u32) -> u32 {
    // CPU-Messung 2026-11-07: ein 2D-Slot kostete bei 720p voller Zeichenfläche ≈ 27–30 ms je Bild (≈ 70 % eines Kerns),
    // bei halber 9 ms. Standard daher ab 720p halbe Fläche (PIP im Vollbild-Fokus etwas weicher); `OMP_PIP_2D_DIV=1`
    // stellt die volle Auflösung wieder her.
    static OVERRIDE: std::sync::OnceLock<Option<u32>> = std::sync::OnceLock::new();
    let forced = *OVERRIDE.get_or_init(|| std::env::var("OMP_PIP_2D_DIV").ok().and_then(|v| v.parse::<u32>().ok()).filter(|d| (1..=4).contains(d)));
    forced.unwrap_or(if height >= 720 { 2 } else { 1 })
}

/// Kette eines 2D-Slots: `isel_pip` → videoconvert → videoscale → ARGB (Zeichenfläche) → `perspective` → queue → Pad.
/// ARGB, weil `perspective` die Außenpixel dort mit 0 füllt (= transparent); in AYUV wären sie deckend schwarz. Gibt
/// das `perspective`-Element zurück. Alles feste Elemente — zur Laufzeit ändert sich nur die Matrix (keine Caps).
fn build_pip_2d_chain(
    pipeline: &gst::Pipeline,
    isel_pip: &gst::Element,
    comp_pad: &gst::Pad,
    level_idx: usize,
    slot: usize,
    width: u32,
    height: u32,
    live: Arc<AtomicBool>,
) -> Result<gst::Element, String> {
    let div = pip_2d_div(height);
    let (cw, ch) = ((width / div) as i32, (height / div) as i32);
    let mk = |factory: &str, name: &str| -> Result<gst::Element, String> {
        gst::ElementFactory::make(factory)
            .name(format!("{name}_l{level_idx}_s{slot}"))
            .build()
            .map_err(|e| format!("{factory} (pip 2d, level {level_idx}, slot {slot}): {e}"))
    };
    let convert = mk("videoconvert", "pip2d_conv")?;
    let scale = mk("videoscale", "pip2d_scale")?;
    let caps = gst::ElementFactory::make("capsfilter")
        .name(format!("pip2d_caps_l{level_idx}_s{slot}"))
        .property(
            "caps",
            gst::Caps::builder("video/x-raw")
                .field("format", "ARGB")
                .field("width", cw)
                .field("height", ch)
                .build(),
        )
        .build()
        .map_err(|e| format!("capsfilter (pip 2d): {e}"))?;
    let persp = mk("perspective", "pip2d_persp")?;
    persp.set_property_from_str("off-edge-pixels", "ignore");
    let queue = gst::ElementFactory::make("queue")
        .name(format!("pip2d_queue_l{level_idx}_s{slot}"))
        .property_from_str("leaky", "downstream")
        .property("max-size-buffers", BRANCH_QUEUE_BUFFERS)
        .property("max-size-bytes", 0u32)
        .property("max-size-time", 0u64)
        .build()
        .map_err(|e| format!("queue (pip 2d): {e}"))?;
    no_allocation_query(&queue);
    // Erst verkleinern, dann in ARGB wandeln: die Umwandlung rechnet dann nur noch die verkleinerte Fläche.
    let chain = [&scale, &convert, &caps, &persp, &queue];
    pipeline.add_many(chain).map_err(|e| format!("add pip 2d chain (level {level_idx}, slot {slot}): {e}"))?;
    gst::Element::link_many([isel_pip, &scale, &convert, &caps, &persp, &queue])
        .map_err(|e| format!("link pip 2d chain (level {level_idx}, slot {slot}): {e}"))?;
    queue
        .static_pad("src")
        .ok_or("pip 2d queue: no src pad")?
        .link(comp_pad)
        .map_err(|e| format!("link pip 2d to compositor (level {level_idx}, slot {slot}): {e}"))?;
    set_persp_matrix(&persp, &IDENTITY3);
    // CPU-Messung 2026-11-07: ein ausgeschalteter 2D-Slot rechnete `perspective` weiter (≈ 70 % eines Kerns je Slot, der
    // Compositor überspringt nur das Mischen bei alpha=0). Am Kettenanfang werden die Puffer deshalb verworfen, solange der
    // Slot aus ist; `spawn_gap_filler` verhindert das Warten auf das stumme Pad. Abschaltbar mit
    // `OMP_PIP_2D_IDLE_SKIP=0`.
    if std::env::var("OMP_PIP_2D_IDLE_SKIP").map_or(true, |v| v != "0") {
        if let Some(pad) = scale.static_pad("sink") {
            pad.add_probe(gst::PadProbeType::BUFFER, move |_, _| {
                // `Handled`, nicht `Drop`: mit gstreamer-rs und GStreamer 1.22 meldet `Drop` bei jedem Puffer „mini_object != NULL“
                if live.load(Ordering::Relaxed) { gst::PadProbeReturn::Ok } else { gst::PadProbeReturn::Handled }
            });
        }
    } else {
        live.store(true, Ordering::Relaxed);
    }
    Ok(persp)
}

const IDENTITY3: [f64; 9] = [1.0, 0.0, 0.0, 0.0, 1.0, 0.0, 0.0, 0.0, 1.0];

fn set_persp_matrix(persp: &gst::Element, m: &[f64; 9]) {
    persp.set_property("matrix", gst::glib::ValueArray::new(m.iter().map(|v| v.to_value())));
}

/// Pose auf einen PIP-Slot anwenden: Slot ohne Transform-Element → umschließendes Rechteck als Pad-Geometrie;
/// 2D-Slot → Matrix für `perspective` (Pad bleibt vollflächig). Nur Properties, nie Caps.
fn apply_pose(slot: &PipSlot, pose: &PipPose, width: u32, height: u32) {
    apply_pose_to(&slot.comp_pad, slot.xform.as_ref(), pose, width, height);
}

fn apply_pose_to(comp_pad: &gst::Pad, xform: Option<&gst::Element>, pose: &PipPose, width: u32, height: u32) {
    match xform {
        Some(persp) => {
            let div = pip_2d_div(height) as f64;
            let (cw, ch) = (width as f64 / div, height as f64 / div);
            if let Some(m) = pose.inverse_matrix(cw, ch, div) {
                set_persp_matrix(persp, &m);
            }
        }
        None => apply_dve_box(comp_pad, &pose.bounds()),
    }
}

/// `ignore-inactive-pads` am Compositor erst einschalten, wenn die Programmebene läuft. Von Anfang an gesetzt beendete sich die
/// Ausgabe beim Kaltstart mitunter selbst: läuft der erste Timeout ab, bevor irgendein Pad ein Bild hat, zählt der `compositor`
/// (GStreamer 1.22) keine einzige Ebene, hält alle für beendet und sendet EOS — das PGM blieb schwarz, bis der Wächter
/// (`StallWatch`) neu baute.
fn ignore_inactive_when_flowing(comp: &gst::Element, pad: &gst::Pad) {
    let comp = comp.downgrade();
    let first = AtomicBool::new(true);
    pad.add_probe(gst::PadProbeType::BUFFER, move |_, _| {
        // Erst beim zweiten Bild: dann ist das erste sicher angenommen.
        if first.swap(false, Ordering::Relaxed) {
            return gst::PadProbeReturn::Ok;
        }
        if let Some(c) = comp.upgrade() {
            c.set_property("ignore-inactive-pads", true);
        }
        gst::PadProbeReturn::Remove
    });
}

/// Hält das Compositor-Pad eines ausgeschalteten 2D-Slots mit GAP-Events in Gang. `ignore-inactive-pads` hilft nur, bis das Pad
/// sein erstes Bild hatte: danach wartete der Compositor nach dem Ausschalten bei jedem Bild den ganzen Timeout ab (PGM stand
/// ~250 ms und lief mit 200 ms mehr Verzug weiter), und beim Wiedereinschalten erschien kurz das alte Bild.
fn spawn_gap_filler(pad: gst::Pad, live: Arc<AtomicBool>, stop: Arc<AtomicBool>) {
    // Das Pad hatte ein Bild / hat seit dem letzten Einschalten wieder eines.
    let (seen, fresh) = (Arc::new(AtomicBool::new(false)), Arc::new(AtomicBool::new(false)));
    let (seen_probe, fresh_probe, live_probe) = (seen.clone(), fresh.clone(), live.clone());
    pad.add_probe(gst::PadProbeType::BUFFER, move |_, _| {
        seen_probe.store(true, Ordering::Relaxed);
        if live_probe.load(Ordering::Relaxed) {
            fresh_probe.store(true, Ordering::Relaxed);
        }
        gst::PadProbeReturn::Ok
    });
    let run = move || {
        let period = frame_period();
        let duration = gst::ClockTime::from_nseconds(period.as_nanos() as u64);
        while !stop.load(Ordering::Relaxed) {
            std::thread::sleep(period);
            if !live.load(Ordering::Relaxed) {
                fresh.store(false, Ordering::Relaxed);
            }
            if fresh.load(Ordering::Relaxed) || !seen.load(Ordering::Relaxed) {
                continue;
            }
            let now = pad.parent_element().and_then(|e| e.current_running_time());
            if let Some(start) = now.and_then(|n| n.checked_sub(duration)) {
                pad.send_event(gst::event::Gap::builder(start).duration(duration).build());
            }
        }
    };
    if let Err(e) = std::thread::Builder::new().name("pip-gap".into()).spawn(run) {
        eprintln!("omp-video-mixer-me: Thread pip-gap: {e}");
    }
}

/// Laufzeitzustand aller PIP-Slots (Kapitel 87), im Pipeline-Thread geführt. `pose` ist die **angezeigte** Pose
/// (die Fahrt schreibt jeden Schritt hinein), `z` der Compositor-z-Wert, `anim_gen` bricht eine laufende Fahrt ab.
struct PipRuntime {
    width: u32,
    height: u32,
    pose: Vec<Vec<Arc<Mutex<PipPose>>>>,
    enabled: Vec<Vec<bool>>,
    z: Vec<Vec<u32>>,
    source: Vec<Vec<Option<String>>>,
    anim_gen: Vec<Vec<Arc<AtomicU64>>>,
}

impl PipRuntime {
    fn new(levels: usize, slots: usize, width: u32, height: u32) -> Self {
        let full = PipPose::from_box(&DveBox::full_frame(width, height));
        PipRuntime {
            width,
            height,
            pose: (0..levels).map(|_| (0..slots).map(|_| Arc::new(Mutex::new(full))).collect()).collect(),
            enabled: vec![vec![false; slots]; levels],
            z: (0..levels).map(|_| (0..slots).map(|s| 4 + s as u32).collect()).collect(),
            source: vec![vec![None; slots]; levels],
            anim_gen: (0..levels).map(|_| (0..slots).map(|_| Arc::new(AtomicU64::new(0))).collect()).collect(),
        }
    }

    fn slot_ok(&self, level: usize, slot: usize) -> bool {
        self.pose.get(level).is_some_and(|l| slot < l.len())
    }

    /// Nach einem (Neu-)Aufbau: Pose, z-Wert und Sichtbarkeit aller Slots auf die frischen Pads übertragen.
    fn apply_all(&self, p: &ActivePipeline) {
        for (level, lvl) in p.levels.iter().enumerate() {
            for (slot_idx, slot) in lvl.pips.iter().enumerate() {
                let pose = *self.pose[level][slot_idx].lock().expect("lock poisoned");
                apply_pose(slot, &pose, self.width, self.height);
                slot.comp_pad.set_property("zorder", self.z[level][slot_idx]);
                slot.live.store(self.enabled[level][slot_idx], Ordering::Relaxed);
                slot.comp_pad.set_property("alpha", if self.enabled[level][slot_idx] { 1.0f64 } else { 0.0f64 });
            }
        }
    }
}

fn apply_dve_box(pad: &gst::Pad, box_: &DveBox) {
    pad.set_property("xpos", box_.x);
    pad.set_property("ypos", box_.y);
    pad.set_property("width", box_.width);
    pad.set_property("height", box_.height);
}


/// Alles, was eine M/E-Ebene braucht, AUSSER den angezapften Quellen
/// (`source_pads_fg`/`source_pads_bg`) — Zwischenstand von `build()`s
/// erster Ebenen-Schleife (Compositor+Keyer/PIP+eigener `MxlVideoOutput`),
/// bevor die Eingänge angezapft werden. Reihenfolge-Fund 2026-08-14 (s.
/// `build()`-Doku unten): der eigene `MxlVideoOutput`-Schreiber MUSS
/// existieren, bevor eine ANDERE Ebene ihn per `MxlVideoInput` als
/// Eingang öffnet (Mastereben-Routing), sonst schlägt `get_flow_def`
/// fehl — daher zwei getrennte Ebenen-Durchläufe statt einem.
struct PartialLevel {
    pst: Option<(gst::Element, gst::Pad, MxlVideoOutput)>,
    frames: Arc<AtomicU64>,
    isel: gst::Element,
    isel_bg: gst::Element,
    /// (Selektor, Schwarz-Pad, Compositor-Pad, Transform-Element) je Slot, Pads der Quellen kommen später.
    pip_parts: Vec<(gst::Element, gst::Pad, gst::Pad, Option<gst::Element>, Arc<AtomicBool>)>,
    black_pad_fg: gst::Pad,
    black_pad_bg: gst::Pad,
    comp_fg_pad: gst::Pad,
    comp_bg_pad: gst::Pad,
    comp_keyer_pad: gst::Pad,
    mxl_output: MxlVideoOutput,
    keyer_keyfill: Option<KeyerInputs>,
    keyer_flow: Option<String>,
    flowed: Arc<AtomicBool>,
    last_frame: Arc<Mutex<Option<gst::Sample>>>,
    shown: Arc<AtomicU64>,
}

/// Baut die Mixer-Pipeline. Ein einzelner kaputter Eingang (z. B. ein
/// Registry-Geist-Sender, s. `build_one_input`) lässt den restlichen
/// Build nicht scheitern — er wird übersprungen und als Eintrag im
/// zweiten Rückgabewert gemeldet, den der Aufrufer (`run()`) als
/// `Event::Error` weiterreicht.
#[allow(clippy::too_many_arguments)]
fn build(
    context: &Arc<MxlContext>,
    config: &Config,
    inputs: &[DiscoveredInput],
    keyfill_inputs: &[DiscoveredKeyFill],
    // Ein Eintrag je M/E-Ebene (Nutzerwunsch 2026-08-14), gleiche
    // Reihenfolge/Länge wie `config.flow_ids` — Länge 1 entspricht dem
    // unveränderten Vor-Ebenen-Verhalten.
    keyer_sources: &[Option<String>],
    output_delays: &[Arc<AtomicU64>],
) -> Result<(ActivePipeline, Vec<String>), String> {
    let level_count = config.flow_ids.len();
    let slots = config.pip_slots.max(1);
    let pipeline = gst::Pipeline::new();
    // Zustand dieser Pipeline für die Node-Diagnose (GET /diag/pipelines, Kap. 72.7)
    {
        let diag_pipeline = pipeline.clone();
        omp_node_sdk::diag::register("main", std::sync::Arc::new(move || omp_mediaio::diag::snapshot(&diag_pipeline)));
    }

    // ── Ein (isel, isel_bg)-Paar je Ebene, VOR den Eingängen gebaut —
    //    `build_one_input` unten braucht sie alle gleichzeitig, um jeden
    //    Eingang per `tee` auf ALLE Ebenen zu verteilen (s. `SourceBranch`-
    //    Doku). Feste Namen ("isel"/"isel_bg"/"comp" im Vorbild) müssen
    //    hier pro Ebene eindeutig sein, sonst lehnt `pipeline.add()` das
    //    zweite Element mit demselben Namen ab.
    let mut isels = Vec::with_capacity(level_count);
    let mut isel_bgs = Vec::with_capacity(level_count);
    let mut isel_pips = Vec::with_capacity(level_count);
    let mut black_pads_pip = Vec::with_capacity(level_count);
    let mut black_pads_fg = Vec::with_capacity(level_count);
    // Je Ebene EIN geteiltes Schwarzbild (`tee`) für fg, bg und PIP-Fallback.
    let mut black_tees: Vec<gst::Element> = Vec::with_capacity(level_count);
    let mut blacks: Vec<StillFeeder> = Vec::with_capacity(level_count);
    let mut black_pads_bg = Vec::with_capacity(level_count);
    for level_idx in 0..level_count {
        let isel = gst::ElementFactory::make("input-selector")
            .name(format!("isel_l{level_idx}"))
            .property("sync-streams", false)
            .build()
            .map_err(|e| format!("input-selector (fg, level {level_idx}): {e}"))?;
        let isel_bg = gst::ElementFactory::make("input-selector")
            .name(format!("isel_bg_l{level_idx}"))
            .property("sync-streams", false)
            .build()
            .map_err(|e| format!("input-selector (bg, level {level_idx}): {e}"))?;
        pipeline
            .add(&isel)
            .and_then(|()| pipeline.add(&isel_bg))
            .map_err(|e| format!("add isel (level {level_idx}): {e}"))?;

        // ── Schwarzbild-Fallback, auf beiden Selektoren (fg + bg)
        //    verfügbar, exakt wie im Vorbild (dort black auf isel UND
        //    isel_bg gespiegelt) — je Ebene unabhängig (billig, kein
        //    MXL-Reader, kein Tee-Sharing nötig).
        // Eine Quelle + `tee` für fg, bg und alle PIP-Slots: die Puffer werden
        // nur referenziert (kein Kopieren), jeder Verbraucher behält seine
        // eigene `queue` (s. `build_synthetic_branch`).
        let black = build_black_source(config.width, config.height, program_format(config.hwaccel))?;
        let black_src: gst::Element = black.appsrc.clone().upcast();
        blacks.push(black);
        let black_tee = gst::ElementFactory::make("tee")
            .property("allow-not-linked", true)
            .build()
            .map_err(|e| format!("tee (black, level {level_idx}): {e}"))?;
        pipeline
            .add(&black_src)
            .and_then(|()| pipeline.add(&black_tee))
            .map_err(|e| format!("add black source (level {level_idx}): {e}"))?;
        gst::Element::link(&black_src, &black_tee)
            .map_err(|e| format!("link black source to tee (level {level_idx}): {e}"))?;
        let (black_caps_fg, _) = build_synthetic_branch(
            &pipeline,
            &black_tee,
            &format!("black-fg-l{level_idx}"),
            config.width,
            config.height,
            program_format(config.hwaccel),
        )?;
        let (black_caps_bg, _) = build_synthetic_branch(
            &pipeline,
            &black_tee,
            &format!("black-bg-l{level_idx}"),
            config.width,
            config.height,
            program_format(config.hwaccel),
        )?;
        for slot in 0..slots {
            let isel_pip = gst::ElementFactory::make("input-selector")
                .name(format!("isel_pip_l{level_idx}_s{slot}"))
                .property("sync-streams", false)
                .build()
                .map_err(|e| format!("input-selector (pip, level {level_idx}, slot {slot}): {e}"))?;
            pipeline.add(&isel_pip).map_err(|e| format!("add isel_pip (level {level_idx}, slot {slot}): {e}"))?;
            let (black_caps_pip, _) = build_synthetic_branch(
                &pipeline,
                &black_tee,
                &format!("black-pip-l{level_idx}-s{slot}"),
                config.width,
                config.height,
                program_format(config.hwaccel),
            )?;
            let black_pad_pip = isel_pip
                .request_pad_simple("sink_0")
                .ok_or_else(|| format!("isel_pip: request sink_0 failed (level {level_idx}, slot {slot})"))?;
            black_caps_pip
                .static_pad("src")
                .ok_or("black-pip capsfilter: no src pad")?
                .link(&black_pad_pip)
                .map_err(|e| format!("link black-pip to isel_pip (level {level_idx}, slot {slot}): {e}"))?;
            isel_pip.set_property("active-pad", &black_pad_pip);
            isel_pips.push(isel_pip);
            black_pads_pip.push(black_pad_pip);
        }
        black_tees.push(black_tee);

        let black_pad_fg = isel
            .request_pad_simple("sink_0")
            .ok_or_else(|| format!("isel: request sink_0 failed (level {level_idx})"))?;
        black_caps_fg
            .static_pad("src")
            .ok_or("black-fg capsfilter: no src pad")?
            .link(&black_pad_fg)
            .map_err(|e| format!("link black-fg to isel (level {level_idx}): {e}"))?;
        let black_pad_bg = isel_bg
            .request_pad_simple("sink_0")
            .ok_or_else(|| format!("isel_bg: request sink_0 failed (level {level_idx})"))?;
        black_caps_bg
            .static_pad("src")
            .ok_or("black-bg capsfilter: no src pad")?
            .link(&black_pad_bg)
            .map_err(|e| format!("link black-bg to isel_bg (level {level_idx}): {e}"))?;
        attach_black_backdate(&black_pad_bg, level_idx);

        isels.push(isel);
        isel_bgs.push(isel_bg);
        black_pads_fg.push(black_pad_fg);
        black_pads_bg.push(black_pad_bg);
    }

    // ── Pro Ebene: Compositor + Keyer/PIP-Zuspieler + eigener
    //    `MxlVideoOutput` (Nutzerwunsch 2026-08-14) — bewusst VOR dem
    //    Anzapfen der Eingänge (nächster Block unten), NICHT mehr danach
    //    wie im Vorbild vor dem Mastereben-Routing (Nachtrag 2026-08-14):
    //    live gefunden — zapft der nächste Block den eigenen PGM-Ausgang
    //    einer ANDEREN Ebene als Eingang an (Mastereben-Routing), muss
    //    dessen `MxlVideoOutput`-Schreiber zu dem Zeitpunkt bereits
    //    existieren, sonst schlägt `MxlVideoInput::new`s `get_flow_def`
    //    mit "Flow not found" fehl — reproduzierbar bei JEDEM Rebuild,
    //    nicht nur einem Start-Race (das ursprüngliche Vorbild brauchte
    //    diese Reihenfolge nicht, da nie der eigene Ausgang gelesen
    //    wurde). Ergebnis landet zunächst in `PartialLevel` (ohne
    //    `source_pads_fg`/`_bg`, die kommen erst danach), NICHT direkt in
    //    `LevelPipeline` — s. `PartialLevel`-Doku.
    let mut partial_levels = Vec::with_capacity(level_count);
    let mut pst_blacks: Vec<StillFeeder> = Vec::new();
    for level_idx in 0..level_count {
        let isel = isels[level_idx].clone();
        let isel_bg = isel_bgs[level_idx].clone();

        let comp = gst::ElementFactory::make("compositor")
            .name(format!("comp_l{level_idx}"))
            .property_from_str("background", "black")
            // `min-upstream-latency` (GstAggregator-Property, laut eigener
            // GStreamer-Doku fuer genau diesen Fall gedacht: "sources with a
            // higher latency are expected to be plugged in dynamically after
            // the aggregator has started playing", exakt was
            // `swap_input_resolution` bei jedem Highres/Lowres-Hot-Swap tut).
            // Defensive Zusatz-Toleranz — behebt NICHT alleine das in
            // `swap_input_resolution` dokumentierte, noch offene Restproblem
            // (dort ausführlich beschrieben, inkl. Repro-Anleitung); bei
            // Tests mit dieser Property allein (200ms bis 2s) blieb die
            // Fehlerquote nicht bei null. Trotzdem beibehalten als reines
            // Sicherheitsnetz gegen die zwei tatsaechlich behobenen,
            // verwandten Race-Conditions, ohne im Bild sichtbar zu verzögern
            // (reine Aggregator-Toleranz, kein zusätzlicher Puffer
            // in der eigentlichen Pipeline).
            .property("min-upstream-latency", 200_000_000u64)
            // `ignore-inactive-pads` erst ab dem ersten Programmbild, s. `ignore_inactive_when_flowing`.
            .build()
            .map_err(|e| format!("compositor (level {level_idx}): {e}"))?;
        pipeline
            .add(&comp)
            .map_err(|e| format!("add compositor (level {level_idx}): {e}"))?;
        let shown = attach_flip_probe(&comp, level_idx, 1_000_000_000 * FRAMERATE_DENOMINATOR as u64 / FRAMERATE_NUMERATOR as u64);

        // ── comp.sink_0 = Programm (fg, zorder 2). Dauerhaft vollflächig
        //    (Architekturentscheidung 2026-07-22, s. Moduldoku "PIP als
        //    eigenständiger Layer"): PIP verkleinert nicht mehr das PGM-Bild
        //    selbst, sondern ist ein eigener Layer mit eigener Quelle
        //    (comp.sink_3 unten) — `apply_dve_box` trifft seither
        //    `comp_pip_pad`, nie mehr diesen Pad.
        let comp_fg_pad = comp
            .request_pad_simple("sink_0")
            .ok_or_else(|| format!("comp: request sink_0 (fg) failed (level {level_idx})"))?;
        ignore_inactive_when_flowing(&comp, &comp_fg_pad);
        comp_fg_pad.set_property("zorder", 2u32);
        comp_fg_pad.set_property("alpha", 1.0f64);
        // Deckende Programmebene (alpha 1) wird KOPIERT statt pro Pixel geblendet (`operator=source`, gemessen schneller);
        // sobald ein Übergang alpha < 1 setzt, schaltet der Handler auf `over` zurück. Wirkt nur auf Pad-Eigenschaften zur
        // Laufzeit, keine Caps-Änderung. Diagnose: OMP_ME_FG_OPERATOR=over schaltet es ab.
        if std::env::var("OMP_ME_FG_OPERATOR").as_deref() != Ok("over") {
            attach_fg_operator(comp_fg_pad.upcast_ref());
        }
        comp_fg_pad.set_property("xpos", 0i32);
        comp_fg_pad.set_property("ypos", 0i32);
        comp_fg_pad.set_property("width", config.width as i32);
        comp_fg_pad.set_property("height", config.height as i32);
        isel.static_pad("src")
            .ok_or("isel: no src pad")?
            .link(&comp_fg_pad)
            .map_err(|e| format!("link isel to comp.sink_0 (level {level_idx}): {e}"))?;

        // ── comp.sink_1 = Preset-Mirror (bg, zorder 1, während normalem
        //    Betrieb transparent — alpha 0 —, während `autoTrans()` sichtbar).
        let comp_bg_pad = comp
            .request_pad_simple("sink_1")
            .ok_or_else(|| format!("comp: request sink_1 (bg) failed (level {level_idx})"))?;
        comp_bg_pad.set_property("zorder", 1u32);
        comp_bg_pad.set_property("alpha", 0.0f64);
        isel_bg
            .static_pad("src")
            .ok_or("isel_bg: no src pad")?
            .link(&comp_bg_pad)
            .map_err(|e| format!("link isel_bg to comp.sink_1 (level {level_idx}): {e}"))?;

        // ── comp.sink_2 = Keyer/DSK (zorder `KEYER_Z`, über allen PIPs, alpha vom Aufrufer
        //    nach dem Build per `keyer.enabled`-Zustand gesetzt). Zwei
        //    Varianten: ohne gewählte Fill+Key-Quelle die bisherige
        //    synthetische Test-Farbfläche (kleine, zentrierte Box — reine
        //    Demo-Anzeige, keine echte Keying-Semantik); mit gewählter Quelle
        //    ein echtes Downstream-Key aus Fill+Key-MXL-Flows (`omp-ograf`
        //    o. Ä., s. `build_keyfill_tail`) — vollflächig wie der
        //    Programm-Bus, weil eine reale Grafik/CG-Quelle ihre eigene
        //    Transparenz über die Key-Ebene selbst mitbringt, nicht über eine
        //    vom Mixer vorgegebene Box.
        let keyer_source_input = keyer_sources[level_idx]
            .as_ref()
            .and_then(|id| keyfill_inputs.iter().find(|k| &k.fill_sender_id == id));
        // Root-Cause-Fund Bugliste 2026-09-25 #5 (s. `build_synthetic_
        // branch`-Doku): die synthetische Farbfläche (kein Fill+Key
        // gewählt) braucht keine `videoconvert`/`videoscale`/`videorate`-
        // Kette, ein echter externer Fill+Key-Flow (unbekannte Auflösung/
        // Format) weiterhin schon — deshalb hier zweigeteilt statt wie
        // vorher gemeinsam über `build_normalized_branch` danach.
        let (keyer_caps, keyer_keyfill, keyer_flow) = match keyer_source_input {
            Some(kf) => {
                let (tail, inputs) = build_keyfill_tail(&pipeline, context, kf)?;
                let native = Some((inputs.0.width, inputs.0.height, ReadFormat::Ayuv));
                let (caps, _) = build_normalized_branch(&pipeline, &tail, &format!("keyer-l{level_idx}"), config.width, config.height, native, config.hwaccel, output_format(config.hwaccel))?;
                (caps, Some(inputs), Some(kf.fill_flow_id.clone()))
            }
            None => {
                let keyer_src = gst::ElementFactory::make("videotestsrc")
                    .property("is-live", true)
                    .property("foreground-color", KEYER_COLOR_ARGB)
                    .build()
                    .map_err(|e| format!("videotestsrc (keyer, level {level_idx}): {e}"))?;
                keyer_src.set_property_from_str("pattern", "solid-color");
                pipeline
                    .add(&keyer_src)
                    .map_err(|e| format!("add keyer source (level {level_idx}): {e}"))?;
                // Einfarbige Fläche: muss nicht in voller Mixer-Größe erzeugt
                // werden (je ~2,5 ms CPU/Bild bei 720p) — der Compositor
                // skaliert sie über `width`/`height` des Pads ohnehin auf die
                // Keyer-Box (unten), bei einer Farbfläche ohne sichtbaren
                // Unterschied.
                let (caps, _) = build_synthetic_branch(
                    &pipeline,
                    &keyer_src,
                    &format!("keyer-l{level_idx}"),
                    (config.width / 8).max(2),
                    (config.height / 8).max(2),
                    "RGBA",
                )?;
                (caps, None, None)
            }
        };
        let comp_keyer_pad = comp
            .request_pad_simple("sink_2")
            .ok_or_else(|| format!("comp: request sink_2 (keyer) failed (level {level_idx})"))?;
        comp_keyer_pad.set_property("zorder", KEYER_Z);
        comp_keyer_pad.set_property("alpha", 0.0f64);
        if keyer_keyfill.is_some() {
            comp_keyer_pad.set_property("xpos", 0i32);
            comp_keyer_pad.set_property("ypos", 0i32);
            comp_keyer_pad.set_property("width", config.width as i32);
            comp_keyer_pad.set_property("height", config.height as i32);
        } else {
            let keyer_width = (config.width / 3) as i32;
            let keyer_height = (config.height / 3) as i32;
            comp_keyer_pad.set_property("xpos", (config.width as i32 - keyer_width) / 2);
            comp_keyer_pad.set_property("ypos", (config.height as i32 - keyer_height) / 2);
            comp_keyer_pad.set_property("width", keyer_width);
            comp_keyer_pad.set_property("height", keyer_height);
        }
        keyer_caps
            .static_pad("src")
            .ok_or("keyer capsfilter: no src pad")?
            .link(&comp_keyer_pad)
            .map_err(|e| format!("link keyer to comp.sink_2 (level {level_idx}): {e}"))?;

        // ── comp.sink_3 = PIP (Bild-im-Bild, zorder 4.., unter dem Keyer (Nutzerwunsch 2026-11-07: Grafikrahmen mit Fenstern/
        //    runden Ecken liegt über den PIPs; vorher lagen die PIPs über dem Keyer) —
        //    Architekturentscheidung 2026-07-22, s. Moduldoku "PIP als
        //    eigenständiger Layer"): unabhängig vom PGM-/PST-Bus wählbare
        //    Quelle aus `crosspoint.inputs` (nicht `keyer.inputs` — jede
        //    entdeckte Quelle taugt als PIP-Bild, kein Fill+Key-Paar nötig).
        //    Box-Geometrie kommt vom Aufrufer nach dem Build via
        //    `apply_dve_box` (dieselbe Funktion, die vorher `comp_fg_pad`
        //    traf).
        //    Kapitel 87: `slots` solche Layer je Ebene (sink_3 + Slot), z-Ordnung 4 + Slot.
        let mut pip_parts = Vec::with_capacity(slots);
        for slot in 0..slots {
            let isel_pip = isel_pips[level_idx * slots + slot].clone();
            let black_pad_pip = black_pads_pip[level_idx * slots + slot].clone();
            let comp_pip_pad = comp
                .request_pad_simple(&format!("sink_{}", 3 + slot))
                .ok_or_else(|| format!("comp: request sink_{} (pip) failed (level {level_idx})", 3 + slot))?;
            comp_pip_pad.set_property("zorder", 4 + slot as u32);
            comp_pip_pad.set_property("alpha", 0.0f64);
            let mut xform = None;
            let live = Arc::new(AtomicBool::new(false));
            if slot < config.pip_2d_slots {
                let persp = build_pip_2d_chain(&pipeline, &isel_pip, &comp_pip_pad, level_idx, slot, config.width, config.height, live.clone())?;
                spawn_gap_filler(comp_pip_pad.clone(), live.clone(), blacks[level_idx].stop.clone());
                comp_pip_pad.set_property("xpos", 0i32);
                comp_pip_pad.set_property("ypos", 0i32);
                comp_pip_pad.set_property("width", config.width as i32);
                comp_pip_pad.set_property("height", config.height as i32);
                xform = Some(persp);
            } else {
                isel_pip
                    .static_pad("src")
                    .ok_or("isel_pip: no src pad")?
                    .link(&comp_pip_pad)
                    .map_err(|e| format!("link pip to comp.sink_{} (level {level_idx}): {e}", 3 + slot))?;
            }
            pip_parts.push((isel_pip, black_pad_pip, comp_pip_pad, xform, live));
        }

        // Ausgangsformat des Compositors FEST (AYUV, mit Alpha): sonst wählt er wegen der RGBA-Keyer-Ebene RGBA und wandelt
        // jede Programm-/Preset-Ebene in jedem Bild um.
        let mut comp_out = video_caps(config.width, config.height);
        comp_out.make_mut().set("format", output_format(config.hwaccel));
        // Auch die Farbmetrik: sonst übernähme er die einer SD-Quelle (BT.601) für ein HD-Programm.
        if output_format(config.hwaccel) == "AYUV" {
            omp_mediaio::mxl::name_colors(&mut comp_out)?;
        }
        let comp_out_caps = gst::ElementFactory::make("capsfilter")
            .property("caps", comp_out)
            .build()
            .map_err(|e| format!("capsfilter (comp out, level {level_idx}): {e}"))?;
        pipeline
            .add(&comp_out_caps)
            .map_err(|e| format!("add comp out capsfilter (level {level_idx}): {e}"))?;
        gst::Element::link(&comp, &comp_out_caps)
            .map_err(|e| format!("link comp to caps (level {level_idx}): {e}"))?;
        if let Some(pad) = comp_out_caps.static_pad("src") {
            dbg_probe(&pad, format!("{}/comp-out{level_idx}", pipeline.name()));
        }
        // Letztes PGM-Bild dieser Ebene (nur eine Referenz, kein Kopieren) — Quelle für `freeze.capture`.
        let last_frame: Arc<Mutex<Option<gst::Sample>>> = Arc::new(Mutex::new(None));
        let frames = Arc::new(AtomicU64::new(0));
        if let Some(pad) = comp_out_caps.static_pad("src") {
            let slot = last_frame.clone();
            let count = frames.clone();
            let caps_pad = pad.clone();
            pad.add_probe(gst::PadProbeType::BUFFER, move |_, info| {
                count.fetch_add(1, Ordering::Relaxed);
                if let (Some(buf), Some(caps)) = (info.buffer(), caps_pad.current_caps()) {
                    *slot.lock().expect("lock poisoned") = Some(gst::Sample::builder().buffer(buf).caps(&caps).build());
                }
                gst::PadProbeReturn::Ok
            });
        }

        let new_output = if output_format(config.hwaccel) == "AYUV" { MxlVideoOutput::new_from_ayuv } else { MxlVideoOutput::new_from_rgba };
        let mxl_output = new_output(
            &pipeline,
            &comp_out_caps,
            context.clone(),
            &config.flow_ids[level_idx],
            &format!("{} L{}", config.label, level_idx + 1),
            config.width,
            config.height,
            FRAMERATE_NUMERATOR,
            FRAMERATE_DENOMINATOR,
            output_delays[level_idx].clone(),
        )
        .map_err(|e| format!("MxlVideoOutput (level {level_idx}): {e}"))?;
        if let Some(bridge) = crate::tc::bridge() {
            mxl_output.set_frame_hook(Box::new(move |index, pts| bridge.on_frame(level_idx, index, pts)));
        }
        mxl_output.set_active(true);
        let flowed = mxl_output.flowed_handle();

        let pst = match config.pst_flow_ids.get(level_idx) {
            Some(flow_id) => {
                let (isel, black_pad, output, black) = build_pst_output(&pipeline, context, config, level_idx, flow_id, output_delays[level_idx].clone())?;
                pst_blacks.push(black);
                Some((isel, black_pad, output))
            }
            None => None,
        };

        partial_levels.push(PartialLevel {
            pst,
            isel,
            isel_bg,
            pip_parts,
            black_pad_fg: black_pads_fg[level_idx].clone(),
            black_pad_bg: black_pads_bg[level_idx].clone(),
            comp_fg_pad,
            comp_bg_pad,
            comp_keyer_pad,
            mxl_output,
            keyer_keyfill,
            keyer_flow,
            flowed,
            last_frame,
            frames,
            shown,
        });
    }

    // ── Ein Eingang = EIN geteilter `SourceBranch` (s. dortige Doku),
    //    per `tee` auf jede Ebene verteilt. Läuft ERST HIER (s. Doku bei
    //    `partial_levels` oben) — jeder eigene `MxlVideoOutput`-Schreiber
    //    existiert an dieser Stelle bereits, ein Eingang, der auf den
    //    eigenen PGM-Ausgang einer ANDEREN Ebene zeigt (Mastereben-
    //    Routing), findet seinen Flow also vor. Ein einzelner kaputter
    //    Eingang wird übersprungen (`build_one_input` räumt seinen
    //    eigenen Teilbau selbst ab) statt den ganzen Build abzureißen —
    //    s. Funktionsdoku.
    // Erst jetzt anhängen: `blacks[level]` oben rechnet mit genau einem Eintrag je Ebene.
    blacks.extend(pst_blacks);
    let mut source_pads_fg: Vec<HashMap<String, gst::Pad>> =
        (0..level_count).map(|_| HashMap::with_capacity(inputs.len())).collect();
    let mut source_pads_bg: Vec<HashMap<String, gst::Pad>> =
        (0..level_count).map(|_| HashMap::with_capacity(inputs.len())).collect();
    // Ein Eintrag je PIP-Slot, Index = Ebene * Slots + Slot.
    let mut source_pads_pip: Vec<HashMap<String, gst::Pad>> =
        (0..level_count * slots).map(|_| HashMap::with_capacity(inputs.len())).collect();
    let mut branches = HashMap::with_capacity(inputs.len());
    let mut warnings = Vec::new();
    // Die Vorschau-Selektoren werden wie zusätzliche PIP-Selektoren angezapft (hinten angehängt, danach wieder abgetrennt).
    let pst_isels: Vec<gst::Element> = partial_levels.iter().filter_map(|p| p.pst.as_ref().map(|(i, _, _)| i.clone())).collect();
    let mut source_pads_pst: Vec<HashMap<String, gst::Pad>> = (0..pst_isels.len()).map(|_| HashMap::new()).collect();
    let pip_count = isel_pips.len();
    let isel_taps: Vec<gst::Element> = isel_pips.iter().chain(&pst_isels).cloned().collect();
    for (i, input) in inputs.iter().enumerate() {
        let pad_index = i + 1;
        match build_one_input(&pipeline, context, &isels, &isel_bgs, &isel_taps, input, pad_index, config.width, config.height, config.hwaccel, true, &config.stills) {
            Ok((fg_pads, bg_pads, mut pip_pads, branch)) => {
                for (level_idx, pad) in pip_pads.split_off(pip_count).into_iter().enumerate() {
                    source_pads_pst[level_idx].insert(input.sender_id.clone(), pad);
                }
                for (level_idx, pad) in pip_pads.into_iter().enumerate() {
                    source_pads_pip[level_idx].insert(input.sender_id.clone(), pad);
                }
                for (level_idx, pad) in fg_pads.into_iter().enumerate() {
                    attach_fg_limits(&pad, level_idx, &input.sender_id);
                    source_pads_fg[level_idx].insert(input.sender_id.clone(), pad);
                }
                for (level_idx, pad) in bg_pads.into_iter().enumerate() {
                    attach_bg_watch(&pad, level_idx, &input.sender_id);
                    source_pads_bg[level_idx].insert(input.sender_id.clone(), pad);
                }
                branches.insert(input.sender_id.clone(), branch);
            }
            Err(e) => {
                warnings.push(format!(
                    "input {} ({}) übersprungen: {e}",
                    input.sender_id, input.label
                ));
            }
        }
    }

    // ── `LevelPipeline`s aus den beiden Teilen zusammensetzen (letzter
    //    Schritt, rein buchhalterisch — keine Pipeline-Seiteneffekte
    //    mehr).
    let mut levels = Vec::with_capacity(level_count);
    for (level_idx, partial) in partial_levels.into_iter().enumerate() {
        let fg_frames = Arc::new(AtomicU64::new(0));
        let fg_tail = Arc::new(AtomicU64::new(0));
        let bg_tail = Arc::new(AtomicU64::new(0));
        if let Some(pad) = partial.isel_bg.static_pad("src") {
            let tail = bg_tail.clone();
            pad.add_probe(gst::PadProbeType::BUFFER, move |pad, info| {
                if let Some(b) = info.buffer()
                    && origin_tai(b).is_some()
                    && let Some(t) = b.pts().and_then(|p| running_ns(pad, p))
                {
                    tail.store(t, Ordering::Relaxed);
                }
                gst::PadProbeReturn::Ok
            });
        }
        let (fg_mark, fg_new) = (Arc::new(AtomicU64::new(0)), Arc::new(AtomicU64::new(0)));
        if let Some(pad) = partial.isel.static_pad("src") {
            let (n, tail, mark, new) = (fg_frames.clone(), fg_tail.clone(), fg_mark.clone(), fg_new.clone());
            pad.add_probe(gst::PadProbeType::BUFFER, move |pad, info| {
                let count = n.fetch_add(1, Ordering::Relaxed) + 1;
                if let Some(t) = info.buffer().and_then(|b| b.pts()).and_then(|p| running_ns(pad, p)) {
                    let before = tail.swap(t, Ordering::Relaxed);
                    // Nach einer Lücke (Stau hinter alten Bildern) steht das alte Bild bis zum nächsten neuen: von dort neu zählen.
                    let gap = t > before + frame_period().as_nanos() as u64 * 3 / 2;
                    if count >= mark.load(Ordering::Relaxed) + 3 && (gap || new.load(Ordering::Relaxed) == 0) {
                        new.store(t, Ordering::Relaxed);
                    }
                }
                gst::PadProbeReturn::Ok
            });
        }
        levels.push(LevelPipeline {
            fg_frames,
            fg_mark,
            fg_new,
            fg_tail,
            fg_old_tail: 0,
            bg_tail,
            shown: partial.shown,
            isel: partial.isel,
            isel_bg: partial.isel_bg,
            pst: partial.pst.map(|(isel, black_pad, output)| PstOutput {
                isel,
                black_pad,
                source_pads: source_pads_pst.get_mut(level_idx).map(std::mem::take).unwrap_or_default(),
                _output: output,
            }),
            pips: partial
                .pip_parts
                .into_iter()
                .enumerate()
                .map(|(slot, (isel, black_pad, comp_pad, xform, live))| PipSlot {
                    isel,
                    black_pad,
                    source_pads: std::mem::take(&mut source_pads_pip[level_idx * slots + slot]),
                    comp_pad,
                    xform,
                    live,
                })
                .collect(),
            black_pad_fg: partial.black_pad_fg,
            black_pad_bg: partial.black_pad_bg,
            source_pads_fg: std::mem::take(&mut source_pads_fg[level_idx]),
            source_pads_bg: std::mem::take(&mut source_pads_bg[level_idx]),
            comp_fg_pad: partial.comp_fg_pad,
            comp_bg_pad: partial.comp_bg_pad,
            comp_keyer_pad: partial.comp_keyer_pad,
            _mxl_output: partial.mxl_output,
            _keyer_keyfill: partial.keyer_keyfill,
            keyer_flow: partial.keyer_flow,
            flowed: partial.flowed,
            last_frame: partial.last_frame,
            frames: partial.frames,
        });
    }

    pipeline
        .set_state(gst::State::Playing)
        .map_err(|e| format!("set state playing: {e}"))?;
    blacks.iter().for_each(StillFeeder::start);

    Ok((
        ActivePipeline {
            pipeline,
            _blacks: blacks,
            _branches: branches,
            levels,
            next_pad_index: inputs.len() + 1,
        },
        warnings,
    ))
}

/// Fügt einen Eingang in die LAUFENDE Pipeline ein (kein Rebuild, PGM läuft unberührt weiter): neuer
/// Reader + Konvertierung + Abgriffe auf alle Ebenen; der Reader startet erst nach den Abgriffen.
fn add_input_live(
    p: &mut ActivePipeline,
    context: &Arc<MxlContext>,
    input: &DiscoveredInput,
    width: u32,
    height: u32,
    hwaccel: omp_mediaio::hwaccel::HwAccel,
    stills: &StillStore,
) -> Result<(), String> {
    let isels: Vec<gst::Element> = p.levels.iter().map(|l| l.isel.clone()).collect();
    let isel_bgs: Vec<gst::Element> = p.levels.iter().map(|l| l.isel_bg.clone()).collect();
    let pad_index = p.next_pad_index;
    p.next_pad_index += 1;
    let isel_pips: Vec<gst::Element> = p.levels.iter().flat_map(|l| l.pips.iter().map(|s| s.isel.clone())).collect();
    let pip_count = isel_pips.len();
    let pst_isels = p.levels.iter().filter_map(|l| l.pst.as_ref().map(|s| s.isel.clone()));
    let isel_pips: Vec<gst::Element> = isel_pips.into_iter().chain(pst_isels).collect();
    let (fg_pads, bg_pads, mut pip_pads, branch) =
        build_one_input(&p.pipeline, context, &isels, &isel_bgs, &isel_pips, input, pad_index, width, height, hwaccel, false, stills)?;
    if let Some(feeder) = &branch.feeder {
        feeder.start();
    }
    if let Err(e) = branch.mxl_input.as_ref().map_or(Ok(()), |m| m.activate()) {
        for (isel, pad) in isels.iter().zip(&fg_pads) {
            isel.release_request_pad(pad);
        }
        for (isel_bg, pad) in isel_bgs.iter().zip(&bg_pads) {
            isel_bg.release_request_pad(pad);
        }
        for (isel_pip, pad) in isel_pips.iter().zip(&pip_pads) {
            isel_pip.release_request_pad(pad);
        }
        teardown_source_branch(&p.pipeline, branch);
        return Err(format!("activate MxlVideoInput (live input {}): {e}", input.sender_id));
    }
    for (level, (lvl, pad)) in p.levels.iter_mut().zip(fg_pads).enumerate() {
        attach_fg_limits(&pad, level, &input.sender_id);
        lvl.source_pads_fg.insert(input.sender_id.clone(), pad);
    }
    for (level, (lvl, pad)) in p.levels.iter_mut().zip(bg_pads).enumerate() {
        attach_bg_watch(&pad, level, &input.sender_id);
        lvl.source_pads_bg.insert(input.sender_id.clone(), pad);
    }
    let pst_pads = pip_pads.split_off(pip_count);
    for (pst, pad) in p.levels.iter_mut().filter_map(|l| l.pst.as_mut()).zip(pst_pads) {
        pst.source_pads.insert(input.sender_id.clone(), pad);
    }
    let mut pip_pads = pip_pads.into_iter();
    for lvl in p.levels.iter_mut() {
        for slot in lvl.pips.iter_mut() {
            if let Some(pad) = pip_pads.next() {
                slot.source_pads.insert(input.sender_id.clone(), pad);
            }
        }
    }
    // Freeze: Feeder erst jetzt starten (nach allen Abgriffen), s. `build_still_branch`.
    if let Some(feeder) = &branch.feeder {
        feeder.start();
    }
    p._branches.insert(input.sender_id.clone(), branch);
    Ok(())
}

/// Entfernt einen Eingang aus der laufenden Pipeline. Ist er gerade auf einem Selektor aktiv, wird dieser
/// zuerst auf Schwarz gestellt (der Aufrufer führt `program` nach, s. `drop_input_everywhere`).
fn remove_input_live(p: &mut ActivePipeline, sender_id: &str) {
    for lvl in p.levels.iter_mut() {
        if let Some(pad) = lvl.source_pads_fg.remove(sender_id) {
            if is_active_pad(&lvl.isel, Some(&pad)) {
                lvl.isel.set_property("active-pad", &lvl.black_pad_fg);
            }
            lvl.isel.release_request_pad(&pad);
        }
        if let Some(pad) = lvl.source_pads_bg.remove(sender_id) {
            if is_active_pad(&lvl.isel_bg, Some(&pad)) {
                lvl.isel_bg.set_property("active-pad", &lvl.black_pad_bg);
            }
            lvl.isel_bg.release_request_pad(&pad);
        }
        if let Some(pst) = lvl.pst.as_mut()
            && let Some(pad) = pst.source_pads.remove(sender_id)
        {
            if is_active_pad(&pst.isel, Some(&pad)) {
                pst.isel.set_property("active-pad", &pst.black_pad);
            }
            pst.isel.release_request_pad(&pad);
        }
        for slot in lvl.pips.iter_mut() {
            if let Some(pad) = slot.source_pads.remove(sender_id) {
                if is_active_pad(&slot.isel, Some(&pad)) {
                    slot.isel.set_property("active-pad", &slot.black_pad);
                }
                slot.isel.release_request_pad(&pad);
            }
        }
    }
    if let Some(branch) = p._branches.remove(sender_id) {
        teardown_source_branch(&p.pipeline, branch);
    }
}

/// Wie lange auf den ersten Bildfluss einer Ersatz-Quelle gewartet wird, bevor die Übergabe aufgegeben wird.
const HANDOVER_TIMEOUT: Duration = Duration::from_secs(20);

/// Angekündigter Quellenwechsel (Host-Wartung): `new` löst `old` ab, sobald `new` Bilder liefert.
struct Handover {
    old: String,
    new: String,
    since: Instant,
}

/// Stellt alle Ebenen, auf denen `sender_id` Programm ist, auf Schwarz und führt `program` nach
/// (der Eingang verschwindet). Preset bleibt unangetastet, wie beim früheren Voll-Rebuild.
fn drop_input_everywhere(
    p: &mut ActivePipeline,
    sender_id: &str,
    program: &mut [Option<String>],
    tx: &UnboundedSender<Event>,
) {
    for (level_idx, lvl) in p.levels.iter().enumerate() {
        if program[level_idx].as_deref() == Some(sender_id) {
            switch_isel(&lvl.isel, &lvl.source_pads_fg, &lvl.black_pad_fg, &None);
            switch_isel(&lvl.isel_bg, &lvl.source_pads_bg, &lvl.black_pad_bg, &None);
            let previous = program[level_idx].take();
            let _ = tx.send(Event::ProgramChanged { level: level_idx, previous, current: None });
        }
    }
    remove_input_live(p, sender_id);
}

/// Führt angekündigte Quellenwechsel aus, sobald die Ersatz-Quelle Bilder liefert (oder das Zeitlimit läuft).
/// Programm/Preset des alten Eingangs gehen dabei auf den neuen über — auf einem bereits laufenden Pad,
/// also ohne Schwarz-/Standbild-Lücke. `fading`: laufende Überblendungen werden nicht angefasst, die
/// Übergabe wartet dann bis zur nächsten Runde.
fn process_handovers(
    p: &mut ActivePipeline,
    handovers: &mut Vec<Handover>,
    zombies: &mut HashSet<String>,
    program: &mut [Option<String>],
    preset: &mut [Option<String>],
    fading: bool,
    pending: &AtomicUsize,
    tx: &UnboundedSender<Event>,
) {
    if handovers.is_empty() {
        return;
    }
    let mut done: Vec<usize> = Vec::new();
    for (i, h) in handovers.iter().enumerate() {
        let new_flowing = p._branches.get(&h.new).is_some_and(|b| b.mxl_input.as_ref().is_some_and(|m| m.flowed_handle().load(Ordering::Relaxed)));
        let timed_out = h.since.elapsed() >= HANDOVER_TIMEOUT;
        if !(new_flowing || timed_out) || (new_flowing && fading) {
            continue;
        }
        if new_flowing {
            for (level_idx, lvl) in p.levels.iter().enumerate() {
                if program[level_idx].as_deref() == Some(h.old.as_str()) {
                    let target = Some(h.new.clone());
                    switch_isel(&lvl.isel, &lvl.source_pads_fg, &lvl.black_pad_fg, &target);
                    switch_isel(&lvl.isel_bg, &lvl.source_pads_bg, &lvl.black_pad_bg, &target);
                    let previous = program[level_idx].replace(h.new.clone());
                    let _ = tx.send(Event::ProgramChanged { level: level_idx, previous, current: Some(h.new.clone()) });
                }
                if preset[level_idx].as_deref() == Some(h.old.as_str()) {
                    preset[level_idx] = Some(h.new.clone());
                    let _ = tx.send(Event::PresetChanged { level: level_idx, preset: preset[level_idx].clone() });
                }
            }
            let _ = tx.send(Event::Info(format!("input {} übernimmt von {} (Make-before-break)", h.new, h.old)));
        } else {
            let _ = tx.send(Event::Error(format!("Quellenwechsel {} -> {}: neue Quelle liefert nicht, Übergabe aufgegeben", h.old, h.new)));
        }
        done.push(i);
    }
    for i in done.into_iter().rev() {
        let h = handovers.remove(i);
        pending.fetch_sub(1, Ordering::AcqRel);
        if zombies.remove(&h.old) {
            drop_input_everywhere(p, &h.old, program, tx);
        }
    }
}

/// Wendet eine Änderung der Eingangsmenge auf die LAUFENDE Pipeline an (Zweige hinzufügen/entfernen statt
/// Voll-Rebuild — PGM wird nicht unterbrochen). Rückgabe: Warnungen; nicht lesbare neue Eingänge landen in `missing`.
#[allow(clippy::too_many_arguments)]
fn apply_input_delta(
    p: &mut ActivePipeline,
    context: &Arc<MxlContext>,
    config: &Config,
    old: &[DiscoveredInput],
    new: &[DiscoveredInput],
    keep: &HashSet<String>,
    zombies: &mut HashSet<String>,
    program: &mut [Option<String>],
    missing: &mut Vec<String>,
    tx: &UnboundedSender<Event>,
) -> Vec<String> {
    let mut warnings = Vec::new();
    for gone in old.iter().filter(|o| !new.iter().any(|n| n.sender_id == o.sender_id)) {
        missing.retain(|m| m != &gone.sender_id);
        if keep.contains(&gone.sender_id) && p._branches.contains_key(&gone.sender_id) {
            zombies.insert(gone.sender_id.clone());
        } else {
            drop_input_everywhere(p, &gone.sender_id, program, tx);
        }
    }
    // Gleicher Sender, neuer Flow (Quelle neu gestartet): Zweig neu aufbauen, Auswahl auf allen Selektoren behalten.
    for moved in new.iter().filter(|n| old.iter().any(|o| o.sender_id == n.sender_id && o.flow_id != n.flow_id)) {
        missing.retain(|m| m != &moved.sender_id);
        let selected = selectors_showing(p, &moved.sender_id);
        remove_input_live(p, &moved.sender_id);
        match add_input_live(p, context, moved, config.width, config.height, config.hwaccel, &config.stills) {
            Ok(()) => show_on(p, &moved.sender_id, &selected),
            Err(e) => {
                warnings.push(format!("input {} ({}) übersprungen: {e}", moved.sender_id, moved.label));
                missing.push(moved.sender_id.clone());
            }
        }
    }
    for added in new.iter().filter(|n| !old.iter().any(|o| o.sender_id == n.sender_id)) {
        zombies.remove(&added.sender_id);
        if p._branches.contains_key(&added.sender_id) {
            continue;
        }
        if let Err(e) = add_input_live(p, context, added, config.width, config.height, config.hwaccel, &config.stills) {
            warnings.push(format!("input {} ({}) übersprungen: {e}", added.sender_id, added.label));
            missing.push(added.sender_id.clone());
        }
    }
    warnings
}

fn inputs_changed(current: &[DiscoveredInput], new: &[DiscoveredInput]) -> bool {
    // Auch der Flow zählt: eine neu gestartete Quelle behält ihre Sender-ID, schreibt aber in einen neuen Flow. Wer nur die
    // Sender vergleicht, liest den alten weiter und zeigt dessen letztes Bild.
    fn keys(inputs: &[DiscoveredInput]) -> Vec<(&str, &str)> {
        let mut keys: Vec<(&str, &str)> = inputs.iter().map(|i| (i.sender_id.as_str(), i.flow_id.as_str())).collect();
        keys.sort_unstable();
        keys
    }
    keys(current) != keys(new)
}

/// Selektoren, die gerade den Eingang `sender_id` zeigen (auch Vordergrund einer halb gezogenen Überblendung und PIP).
fn selectors_showing(p: &ActivePipeline, sender_id: &str) -> Vec<(usize, Selector)> {
    let mut found = Vec::new();
    for (level, lvl) in p.levels.iter().enumerate() {
        if is_active_pad(&lvl.isel, lvl.source_pads_fg.get(sender_id)) {
            found.push((level, Selector::Fg));
        }
        if is_active_pad(&lvl.isel_bg, lvl.source_pads_bg.get(sender_id)) {
            found.push((level, Selector::Bg));
        }
        if lvl.pst.as_ref().is_some_and(|s| is_active_pad(&s.isel, s.source_pads.get(sender_id))) {
            found.push((level, Selector::Pst));
        }
        for (slot, pip) in lvl.pips.iter().enumerate() {
            if is_active_pad(&pip.isel, pip.source_pads.get(sender_id)) {
                found.push((level, Selector::Pip(slot)));
            }
        }
    }
    found
}

/// Schaltet die genannten Selektoren (wieder) auf den Eingang `sender_id`.
fn show_on(p: &ActivePipeline, sender_id: &str, selectors: &[(usize, Selector)]) {
    for &(level, selector) in selectors {
        let Some(lvl) = p.levels.get(level) else { continue };
        let target = match selector {
            Selector::Fg => lvl.source_pads_fg.get(sender_id).map(|pad| (&lvl.isel, pad)),
            Selector::Bg => lvl.source_pads_bg.get(sender_id).map(|pad| (&lvl.isel_bg, pad)),
            Selector::Pst => lvl.pst.as_ref().and_then(|s| s.source_pads.get(sender_id).map(|pad| (&s.isel, pad))),
            Selector::Pip(slot) => lvl.pips.get(slot).and_then(|s| s.source_pads.get(sender_id).map(|pad| (&s.isel, pad))),
        };
        if let Some((isel, pad)) = target {
            isel.set_property("active-pad", pad);
        }
    }
}

#[derive(Debug, Clone, Copy)]
enum Selector {
    Fg,
    Bg,
    Pst,
    Pip(usize),
}

/// Führt eine Mix-Überblendung von `from` (Programm, aktuell auf fg) nach
/// `to` (Preset, aktuell nur auf bg gespiegelt) auf einem eigenen Thread
/// aus — direkte Pad-Property-Writes (`gst::Pad` ist `Send`+`Sync`,
/// GObject-Properties sind von jedem Thread aus setzbar), damit der
/// Command-Loop währenddessen weiter auf `recv_timeout` reagieren kann
/// (z. B. für einen parallelen `SetInputs`-Rebuild, der zuerst diesen
/// Thread joint). Erwartet, dass der Aufrufer `bg_pad`/`fg_pad`-Alpha
/// bereits synchron auf den Startzustand (bg=1, fg=0) gesetzt UND `isel`
/// bereits auf den neuen Eingang geschaltet hat (Reihenfolge-Grund siehe
/// `Command::AutoTrans`) — dieser Thread startet direkt mit der Rampe.
/// Nach Ablauf: bg stumm schalten (alpha 0), `isel_bg` auf den neuen
/// Programm-Eingang mitziehen (nächste Transition findet dort direkt ein
/// laufendes Bild vor, kein kalter Wechsel).
/// Alles, was ein Überblendungs-Frame anfasst (s. `apply_transition_frame`).
#[derive(Clone)]
struct TransPads {
    fg: gst::Pad,
    bg: gst::Pad,
    width: i32,
    height: i32,
    /// Fenster `[x, y, w, h]` in Mischer-Pixeln für Paternoster (Kapitel 90.3); `None` = ganzes Bild.
    window: Option<[i32; 4]>,
}

fn set_pos(pad: &gst::Pad, x: i32, y: i32) {
    pad.set_property("xpos", x);
    pad.set_property("ypos", y);
}

/// Grundlage jeder Überblendung: alle Pads zurück an den Ursprung.
fn reset_positions(t: &TransPads) {
    set_pos(&t.fg, 0, 0);
    set_pos(&t.bg, 0, 0);
    if t.window.is_some() {
        // Größe zurück auf „Eingangsgröße“ (-1, Standard des Compositor-Pads); nur Pad-Properties, keine Caps-Änderung.
        set_size(&t.fg, -1, -1);
        set_size(&t.bg, -1, -1);
    }
}

fn set_size(pad: &gst::Pad, w: i32, h: i32) {
    pad.set_property("width", w);
    pad.set_property("height", h);
}

/// Setzt EINEN Überblendungs-Frame für Position `pos` (0..1): `fg` ist das
/// neue Bild (oben), `bg` das ausgehende. Gemeinsam für AUTO und T-Bar.
/// Nur Alpha und Pad-Positionen — nichts, das Caps neu verhandelt.
fn apply_transition_frame(t: &TransPads, kind: TransKind, pos: f64) {
    let pos = pos.clamp(0.0, 1.0);
    match kind {
        // Neues Bild teiltransparent über dem (deckenden) alten = lineare
        // Überblendung ohne Helligkeitseinbruch.
        TransKind::Mix => {
            t.fg.set_property("alpha", pos);
            t.bg.set_property("alpha", 1.0f64);
        }
        TransKind::VFade => {
            if pos < 0.5 {
                t.fg.set_property("alpha", 0.0f64);
                t.bg.set_property("alpha", 1.0 - 2.0 * pos);
            } else {
                t.fg.set_property("alpha", 2.0 * pos - 1.0);
                t.bg.set_property("alpha", 0.0f64);
            }
        }
        // Ganze Dauer ausblenden (`fg` bleibt unsichtbar); erst am Ende (`pos >= 1`) steht das neue Bild hart da.
        TransKind::FadeCut => {
            t.fg.set_property("alpha", if pos >= 1.0 { 1.0f64 } else { 0.0f64 });
            t.bg.set_property("alpha", if pos >= 1.0 { 0.0f64 } else { 1.0 - pos });
        }
        // Sofort Schwarz (`bg` weg), das neue Bild blendet über die ganze Dauer auf.
        TransKind::CutFade => {
            t.bg.set_property("alpha", 0.0f64);
            t.fg.set_property("alpha", pos);
        }
        // Paternoster im Fenster: beide Bilder auf Fenstergröße, eine Fensterhöhe Weg; der Überstand wird von der
        // deckenden Rahmen-Grafik (Keyer, darüber) verdeckt.
        TransKind::PaternosterU | TransKind::PaternosterD if t.window.is_some() => {
            let [wx, wy, ww, wh] = t.window.unwrap_or([0, 0, t.width, t.height]);
            let dy = kind.direction().map_or(-1, |d| d.1);
            t.bg.set_property("alpha", 1.0f64);
            set_size(&t.fg, ww, wh);
            set_size(&t.bg, ww, wh);
            let travel = (pos * wh as f64).round() as i32;
            set_pos(&t.bg, wx, wy + dy * travel);
            set_pos(&t.fg, wx, wy + dy * (travel - wh));
            t.fg.set_property("alpha", if pos <= 0.0 { 0.0f64 } else { 1.0f64 });
        }
        slide_or_push => {
            let (dx, dy) = slide_or_push.direction().unwrap_or((1, 0));
            t.bg.set_property("alpha", 1.0f64);
            if pos <= 0.0 {
                // Start: neues Bild komplett außerhalb und unsichtbar.
                t.fg.set_property("alpha", 0.0f64);
                reset_positions(t);
                return;
            }
            let travel_x = (pos * t.width as f64).round() as i32;
            let travel_y = (pos * t.height as f64).round() as i32;
            // Neues Bild kommt von der Gegenseite herein: Position = -Richtung*(1-pos)*Größe.
            let fg_x = dx * (travel_x - t.width);
            let fg_y = dy * (travel_y - t.height);
            let (bg_x, bg_y) = if slide_or_push.is_push() { (dx * travel_x, dy * travel_y) } else { (0, 0) };
            t.fg.set_property("alpha", 1.0f64);
            set_pos(&t.bg, bg_x, bg_y);
            set_pos(&t.fg, fg_x, fg_y);
        }
    }
}

/// Preset gewählt, aber sein Flow ist nicht lesbar: eine Überblendung dorthin ergäbe Schwarz.
fn without_picture(preset: &Option<String>, missing: &[String]) -> bool {
    preset.as_ref().is_some_and(|id| missing.contains(id))
}

/// Endzustand nach einer abgeschlossenen Überblendung: neues Bild
/// vollflächig oben an Position 0, ausgehendes Bild ausgeblendet.
/// Option "PGM/PST nach Übergang tauschen" (`PipelineHandle::
/// set_swap_on_transition`): das bisherige Programm wird zum Preset.
fn swap_preset_after_transition(
    flags: &[Arc<AtomicBool>],
    level: usize,
    previous: Option<String>,
    preset: &mut [Option<String>],
    tx: &tokio::sync::mpsc::UnboundedSender<Event>,
) {
    if !flags.get(level).is_some_and(|f| f.load(Ordering::Relaxed)) {
        return;
    }
    if let Some(p) = preset.get_mut(level) {
        *p = previous;
        let _ = tx.send(Event::PresetChanged { level, preset: p.clone() });
    }
}

/// „Next Transition“ (Nutzerauftrag 2026-12-17): welche Ebenen eine Überblendung gemeinsam mitnehmen. BKGD = Hintergrund
/// (PGM/PST), KEY 1 = PIP-Fenster 1 (obere Ebene), DSK = Keyer. Eine gewählte Key-Ebene **kippt** ihren Zustand mit der
/// Überblendung (aus → blendet ein, an → blendet aus), wie die NEXT-TRANSITION-Tasten eines Hardware-Mischers.
pub const NEXT_BKGD: u8 = 1;
pub const NEXT_KEY1: u8 = 2;
pub const NEXT_DSK: u8 = 4;
pub const NEXT_ALL: u8 = NEXT_BKGD | NEXT_KEY1 | NEXT_DSK;

#[derive(Clone, Copy, PartialEq, Eq)]
enum Layer {
    Key1,
    Dsk,
}

/// Eine mitgeblendete Key-Ebene: Pad, Alpha von/nach und (PIP) das Durchlass-Flag der Slot-Kette.
#[derive(Clone)]
struct LayerRamp {
    layer: Layer,
    pad: gst::Pad,
    from: f64,
    to: f64,
    live: Option<Arc<AtomicBool>>,
}

fn plan_layers(mask: u8, level: usize, lp: &LevelPipeline, keyer_enabled: &[bool], pips: &PipRuntime) -> Vec<LayerRamp> {
    let mut v = Vec::new();
    if mask & NEXT_KEY1 != 0
        && pips.slot_ok(level, 0)
        && let Some(slot) = lp.pips.first()
    {
        let on = pips.enabled[level][0];
        v.push(LayerRamp { layer: Layer::Key1, pad: slot.comp_pad.clone(), from: if on { 1.0 } else { 0.0 }, to: if on { 0.0 } else { 1.0 }, live: Some(slot.live.clone()) });
    }
    if mask & NEXT_DSK != 0
        && let Some(&on) = keyer_enabled.get(level)
    {
        v.push(LayerRamp { layer: Layer::Dsk, pad: lp.comp_keyer_pad.clone(), from: if on { 1.0 } else { 0.0 }, to: if on { 0.0 } else { 1.0 }, live: None });
    }
    v
}

/// Vor der Rampe: eine einblendende PIP-Kette muss Puffer durchlassen.
fn begin_layers(ramps: &[LayerRamp]) {
    for r in ramps {
        if r.to > 0.5
            && let Some(l) = &r.live
        {
            l.store(true, Ordering::Relaxed);
        }
    }
}

fn set_layers(ramps: &[LayerRamp], pos: f64) {
    for r in ramps {
        r.pad.set_property("alpha", r.from + (r.to - r.from) * pos.clamp(0.0, 1.0));
    }
}

/// Nach der Rampe: Endalpha, ausgeblendete PIP-Kette wieder sperren.
fn end_layers(ramps: &[LayerRamp]) {
    for r in ramps {
        r.pad.set_property("alpha", r.to);
        if r.to <= 0.5
            && let Some(l) = &r.live
        {
            l.store(false, Ordering::Relaxed);
        }
    }
}

/// Zustand der Ebenen nachführen (Buchführung der Pipeline + Ereignis an die Oberfläche).
fn commit_layers(ramps: &[LayerRamp], level: usize, keyer_enabled: &mut [bool], pips: &mut PipRuntime, tx: &UnboundedSender<Event>) {
    for r in ramps {
        let on = r.to > 0.5;
        match r.layer {
            Layer::Dsk => {
                if let Some(e) = keyer_enabled.get_mut(level) {
                    *e = on;
                }
                let _ = tx.send(Event::KeyerChanged { level, enabled: on });
            }
            Layer::Key1 => {
                pips.anim_gen[level][0].fetch_add(1, Ordering::AcqRel);
                pips.enabled[level][0] = on;
                let _ = tx.send(Event::PipChanged { level, slot: 0, enabled: on });
            }
        }
    }
}

/// Rampe der Key-Ebenen auf eigenem Thread. `finish`: nur-Ebenen-Überblendung — am Ende Sperre lösen und T-Bar auf 0.
fn spawn_layers(ramps: Vec<LayerRamp>, duration_ms: u64, finish: Option<(Arc<AtomicBool>, UnboundedSender<Event>, usize)>) -> std::thread::JoinHandle<()> {
    std::thread::spawn(move || {
        let steps = (duration_ms / STEP_MS).max(2);
        let start = std::time::Instant::now();
        set_layers(&ramps, 0.0);
        for i in 1..=steps {
            let target = Duration::from_millis(duration_ms * i / steps);
            if let Some(wait) = target.checked_sub(start.elapsed()) {
                std::thread::sleep(wait);
            }
            if finish.as_ref().is_some_and(|(f, _, _)| !f.load(Ordering::Acquire)) {
                break;
            }
            set_layers(&ramps, (start.elapsed().as_millis() as f64 / duration_ms as f64).min(1.0));
        }
        end_layers(&ramps);
        if let Some((fading, tx, level)) = finish {
            fading.store(false, Ordering::Release);
            let _ = tx.send(Event::TransitionPositionChanged { level, position: 0.0 });
        }
    })
}

/// T-Bar zurück auf 0 gezogen: Ebenen auf den Ausgangszustand, Slot-Kette wie vorher.
fn abort_layers(ramps: &[LayerRamp]) {
    set_layers(ramps, 0.0);
    for r in ramps {
        if let Some(l) = &r.live {
            l.store(r.from > 0.5, Ordering::Relaxed);
        }
    }
}

fn finish_transition(t: &TransPads) {
    reset_positions(t);
    t.fg.set_property("alpha", 1.0f64);
    t.bg.set_property("alpha", 0.0f64);
}

#[allow(clippy::too_many_arguments)]
fn spawn_autotrans(
    pads: TransPads,
    kind: TransKind,
    isel_bg: gst::Element,
    bg_target_pad: gst::Pad,
    fading: Arc<AtomicBool>,
    duration_ms: u64,
    // Manueller T-Bar (`docs/END-GOAL-FEATURES.md` §3.4 Teil 2): am Ende
    // der Rampe "retracted" der T-Bar auf Position 0 (s. `Command::
    // SetTransitionPosition`-Doku "Ruheposition"), damit ein neu
    // geladenes/verbundenes UI nach einem AUTO korrekt bei 0 startet statt
    // fälschlich bei 1 zu verharren. Kein Zwischenschritt-Progress (bewusst
    // nicht gebaut, s. Moduldoku/Plan) — ein einzelner Event am Ende reicht.
    tx: UnboundedSender<Event>,
    level: usize,
) -> std::thread::JoinHandle<()> {
    std::thread::spawn(move || {
        let steps = (duration_ms / STEP_MS).max(2);
        let start = std::time::Instant::now();
        // Startbild der Rampe sofort setzen: bei Cut-Fade ist es Schwarz (hartes Wegschalten des alten Bildes),
        // bei allen anderen Arten entspricht Position 0 dem unveränderten Ausgangszustand.
        apply_transition_frame(&pads, kind, 0.0);
        for i in 1..=steps {
            let target = Duration::from_millis(duration_ms * i / steps);
            if let Some(wait) = target.checked_sub(start.elapsed()) {
                std::thread::sleep(wait);
            }
            if !fading.load(Ordering::Acquire) {
                break; // vorzeitig beendet (`finish_fade_now`): Endzustand herstellen
            }
            let t = (start.elapsed().as_millis() as f64 / duration_ms as f64).min(1.0);
            apply_transition_frame(&pads, kind, t);
        }
        finish_transition(&pads);
        isel_bg.set_property("active-pad", &bg_target_pad);

        fading.store(false, Ordering::Release);
        let _ = tx.send(Event::TransitionPositionChanged { level, position: 0.0 });
    })
}

/// Läuft auf einem eigenen Thread (analog `omp-switcher`s `pipeline::run`).
pub fn run(
    config: Config,
    tx: UnboundedSender<Event>,
    shutdown: Arc<AtomicBool>,
    ready: oneshot::Sender<Result<PipelineHandle, String>>,
    heartbeat: Arc<AtomicU64>,
    // AMWA BCP-008-01 (NMOS Receiver Status Monitoring, `docs/
    // decisions.md` BCP-008-Nachtrag) — informell wie bei `omp-srt-
    // gateway` (kein echter NMOS-Touchpoint: die Crosspoint-Eingänge
    // sind fremde Sender, keine eigenen Receiver dieses Nodes).
    // `connectionStatus` wird direkt an den beiden Stellen gefüttert,
    // an denen `missing_input_ids()` ohnehin schon berechnet wird (s.
    // unten) — kein separater Tick-Task nötig, dieser Thread pollt
    // bereits alle 500ms.
    monitor: Arc<omp_node_sdk::Monitor>,
) {
    if let Err(e) = gst::init() {
        let msg = format!("gst init failed: {e}");
        let _ = tx.send(Event::Error(msg.clone()));
        let _ = ready.send(Err(msg));
        return;
    }
    // Mixer läuft immer (kein Enable/Disable-Konzept) — sofort aktiv.
    monitor.activate();

    let context = match MxlContext::new(&config.domain) {
        Ok(c) => Arc::new(c),
        Err(e) => {
            let _ = tx.send(Event::Error(e.clone()));
            let _ = ready.send(Err(e));
            return;
        }
    };

    let level_count = config.flow_ids.len().max(1);
    let flowed_slot: Arc<Mutex<Vec<Option<Arc<AtomicBool>>>>> = Arc::new(Mutex::new(Vec::new()));
    let frames_slot: Arc<Mutex<Vec<Arc<Mutex<Option<gst::Sample>>>>>> = Arc::new(Mutex::new(Vec::new()));
    let output_delays: Vec<Arc<AtomicU64>> = (0..level_count).map(|_| Arc::new(AtomicU64::new(0))).collect();
    let trans_rate_ms: Vec<Arc<AtomicU64>> = (0..level_count)
        .map(|_| Arc::new(AtomicU64::new(frames_to_ms(DEFAULT_TRANS_RATE_FRAMES))))
        .collect();

    let trans_kind: Vec<Arc<AtomicU8>> = (0..level_count).map(|_| Arc::new(AtomicU8::new(TransKind::Mix.to_u8()))).collect();
    let trans_window: Vec<Arc<Mutex<Option<[i32; 4]>>>> = (0..level_count).map(|_| Arc::new(Mutex::new(None))).collect();
    let swap_on_transition: Vec<Arc<AtomicBool>> = (0..level_count).map(|_| Arc::new(AtomicBool::new(true))).collect();
    let next_layers: Vec<Arc<AtomicU8>> = (0..level_count).map(|_| Arc::new(AtomicU8::new(NEXT_BKGD))).collect();
    // Ebenen-Rampen eines laufenden manuellen T-Bar-Zugs je Ebene (leer = keiner).
    let mut drag_layers: Vec<Vec<LayerRamp>> = vec![Vec::new(); level_count];
    // Hat der laufende T-Bar-Zug den Hintergrund (BKGD) mit im Spiel?
    let mut drag_bg: Vec<bool> = vec![true; level_count];
    // Generationszähler je Ebene für PIP-Fahrten: jede neue Box-/PIP-Änderung
    // erhöht ihn und bricht damit eine laufende Fahrt ab.
    let mut pips = PipRuntime::new(level_count, config.pip_slots.max(1), config.width, config.height);

    // Art der gerade laufenden manuellen T-Bar-Session je Ebene (s. `SetTransitionPosition`).
    let handover_pending = Arc::new(AtomicUsize::new(0));
    let mut handovers: Vec<Handover> = Vec::new();
    // Eingänge, die aus der Discovery verschwunden sind, aber für eine laufende Übergabe noch gebraucht werden.
    let mut zombies: HashSet<String> = HashSet::new();
    let mut drag_kinds: Vec<TransKind> = vec![TransKind::Mix; level_count];
    let mut current_inputs: Vec<DiscoveredInput> = Vec::new();
    let mut keyfill_inputs: Vec<DiscoveredKeyFill> = Vec::new();
    let mut keyer_sources: Vec<Option<String>> = vec![None; level_count];
    // Gewählte Keyer-Quelle als NAME (Basis-Label): Sender-IDs ändern sich, wenn die Grafik neu startet, der Name nicht.
    let mut keyer_labels: Vec<Option<String>> = vec![None; level_count];
    let mut active = match build(&context, &config, &current_inputs, &keyfill_inputs, &keyer_sources, &output_delays) {
        Ok((p, _warnings)) => {
            *flowed_slot.lock().expect("lock poisoned") = p.levels.iter().map(|l| Some(l.flowed.clone())).collect();
            *frames_slot.lock().expect("lock poisoned") = p.levels.iter().map(|l| l.last_frame.clone()).collect();
            Some(p)
        }
        Err(e) => {
            let _ = tx.send(Event::Error(format!("initial build failed: {e}")));
            let _ = ready.send(Err(e));
            return;
        }
    };
    let mut program: Vec<Option<String>> = vec![None; level_count];
    let mut preset: Vec<Option<String>> = vec![None; level_count];
    // Gewünschtes Programm einer Ebene, dessen Eingang beim Schalten noch fehlte (Kaltstart: der Kanal-Player legt seinen Fluss
    // erst beim ersten `load` an, der Mischer holt den Eingang erst im Wiederholungstakt nach). Ohne diese Vormerkung blieb das
    // Programm danach dauerhaft Schwarz, obwohl der Eingang kurz darauf lesbar war.
    let mut pending_program: Vec<Option<String>> = vec![None; level_count];
    // Missing-Input-Retry (s. Doku oben bei `OLD_WRITER_DRAIN`/Nachtrag
    // Bug 2): Eingänge, die beim letzten Build keinen Pad bekamen — kein
    // festes Budget mehr, es wird auf JEDEM Leerlauf-Tick erneut versucht,
    // solange die Liste nicht leer ist. Wird nach jedem erfolgreichen
    // Rebuild neu berechnet. Eine Ebene reicht als Referenz (s.
    // `reapply_all_levels`-Doku: alle Ebenen teilen sich dieselben
    // `SourceBranch`es, ein Eingang fehlt also für ALLE Ebenen gleichzeitig
    // oder für keine).
    let mut missing_inputs: Vec<String> = Vec::new();
    // Dieselbe Liste für die Bedienoberfläche (`crosspoint.inputs` → `noSignal`).
    let missing_shown: Arc<Mutex<Vec<String>>> = Arc::default();
    let mut keyer_enabled: Vec<bool> = vec![false; level_count];
    let fading: Vec<Arc<AtomicBool>> = (0..level_count).map(|_| Arc::new(AtomicBool::new(false))).collect();
    let fade_threads: Vec<Arc<Mutex<Option<std::thread::JoinHandle<()>>>>> =
        (0..level_count).map(|_| Arc::new(Mutex::new(None))).collect();

    let (commands_tx, commands_rx): (Sender<Command>, Receiver<Command>) =
        std::sync::mpsc::channel();
    let anim_tx = commands_tx.clone();
    let _ = ready.send(Ok(PipelineHandle {
        commands: commands_tx,
        flowed: flowed_slot.clone(),
        frames: frames_slot.clone(),
        output_delays: output_delays.clone(),
        trans_rate_ms: trans_rate_ms.clone(),
        trans_kind: trans_kind.clone(),
        trans_window: trans_window.clone(),
        swap_on_transition: swap_on_transition.clone(),
        next_layers: next_layers.clone(),
        missing: missing_shown.clone(),
        handover_pending: handover_pending.clone(),
    }));

    /// Wartet auf einen laufenden Transition-Thread, falls vorhanden —
    /// vor jedem Rebuild nötig, damit der Thread nicht auf Pads einer
    /// bereits zerstörten `ActivePipeline` schreibt.
    fn join_fade(fade_thread: &Arc<Mutex<Option<std::thread::JoinHandle<()>>>>) {
        if let Some(handle) = fade_thread.lock().expect("lock poisoned").take() {
            let _ = handle.join();
        }
    }

    /// Joint+resettet ALLE Ebenen — vor jedem Voll-Rebuild nötig (der
    /// ersetzt die GESAMTE `ActivePipeline`, alle Ebenen gleichzeitig).
    fn join_all_fades(fade_threads: &[Arc<Mutex<Option<std::thread::JoinHandle<()>>>>], fading: &[Arc<AtomicBool>]) {
        for ft in fade_threads {
            join_fade(ft);
        }
        for f in fading {
            f.store(false, Ordering::Release);
        }
    }

    /// Nach einem erfolgreichen Rebuild: pro Ebene den gemerkten
    /// Programm-/DVE-/Keyer-/PIP-Zustand erneut anwenden (ein Rebuild
    /// verliert alle Pad-Properties/`active-pad`-Zustände, s.
    /// `build()`) und `ProgramChanged` je Ebene senden.
    fn reapply_all_levels(
        p: &ActivePipeline,
        program: &mut [Option<String>],
        pips: &PipRuntime,
        keyer_enabled: &[bool],
        tx: &UnboundedSender<Event>,
    ) {
        pips.apply_all(p);
        for (level_idx, lvl) in p.levels.iter().enumerate() {
            let applied = switch_isel(&lvl.isel, &lvl.source_pads_fg, &lvl.black_pad_fg, &program[level_idx]);
            switch_isel(&lvl.isel_bg, &lvl.source_pads_bg, &lvl.black_pad_bg, &program[level_idx]);
            lvl.comp_keyer_pad
                .set_property("alpha", if keyer_enabled[level_idx] { 1.0f64 } else { 0.0f64 });
            let previous = program[level_idx].clone();
            program[level_idx] = applied;
            let _ = tx.send(Event::ProgramChanged {
                level: level_idx,
                previous,
                current: program[level_idx].clone(),
            });
        }
    }

    /// Fallback-Pfad (s. jede Rebuild-Stelle unten): ein Build mit LEEREN
    /// Eingängen kann nicht scheitern (kein MXL-Reader zu öffnen) — setzt
    /// alle Ebenen konsistent auf Schwarzbild/keine Preset-Auswahl zurück.
    fn reset_all_levels_to_black(
        p: &ActivePipeline,
        program: &mut [Option<String>],
        preset: &mut [Option<String>],
        pips: &PipRuntime,
        tx: &UnboundedSender<Event>,
    ) {
        pips.apply_all(p);
        for (level_idx, _lvl) in p.levels.iter().enumerate() {
            let previous = program[level_idx].take();
            preset[level_idx] = None;
            let _ = tx.send(Event::ProgramChanged {
                level: level_idx,
                previous,
                current: None,
            });
        }
    }

    fn update_flowed(flowed_slot: &Arc<Mutex<Vec<Option<Arc<AtomicBool>>>>>, frames_slot: &Arc<Mutex<Vec<Arc<Mutex<Option<gst::Sample>>>>>>, p: &ActivePipeline) {
        *frames_slot.lock().expect("lock poisoned") = p.levels.iter().map(|l| l.last_frame.clone()).collect();
        *flowed_slot.lock().expect("lock poisoned") = p.levels.iter().map(|l| Some(l.flowed.clone())).collect();
    }

    // Schaltzeiten (je Ebene) geplanter Wechsel, die auf den vorigen warten.
    let mut plans = Plans::default();
    let mut deferred: HashMap<usize, std::collections::BTreeSet<u64>> = HashMap::new();
    let mut gate_last_used: HashMap<String, Instant> = HashMap::new();
    // Voller Rebuild nach einer Änderung der Keyer-Quelle (gemeinsam für `SetKeyerSource`/`SetKeyerLabel`/Discovery).
    macro_rules! rebuild_for_keyer {
        () => {{
                join_all_fades(&fade_threads, &fading);
                active = None;
                std::thread::sleep(OLD_WRITER_DRAIN);
                match build(&context, &config, &current_inputs, &keyfill_inputs, &keyer_sources, &output_delays) {
                    Ok((p, warnings)) => {
                        for w in warnings {
                            let _ = tx.send(Event::Error(w));
                        }
                        reapply_all_levels(&p, &mut program, &pips, &keyer_enabled, &tx);
                        update_flowed(&flowed_slot, &frames_slot, &p);
                        active = Some(p);
                    }
                    Err(e) => {
                        let _ = tx.send(Event::Error(format!(
                            "keyer source rebuild failed: {e} — falling back to black"
                        )));
                        match build(&context, &config, &[], &keyfill_inputs, &keyer_sources, &output_delays) {
                            Ok((p, _warnings)) => {
                                reset_all_levels_to_black(&p, &mut program, &mut preset, &pips, &tx);
                                update_flowed(&flowed_slot, &frames_slot, &p);
                                active = Some(p);
                            }
                            Err(e2) => {
                                let _ = tx.send(Event::Error(format!(
                                    "fallback black-only build also failed: {e2}"
                                )));
                                break;
                            }
                        }
                    }
                }
                    }};
    }
    let mut stall_watch = StallWatch::default();
    loop {
        // omp_node_sdk::liveness::LivenessMonitor (docs/decisions.md
        // Nachtrag 130/131).
        heartbeat.fetch_add(1, Ordering::Relaxed);
        if shutdown.load(Ordering::Relaxed) {
            break;
        }
        let mut stalled = false;
        if let Some(p) = &active {
            for error in drain_bus_errors(&p.pipeline) {
                let _ = tx.send(Event::Error(error));
            }
            let counts: Vec<u64> = p.levels.iter().map(|l| l.frames.load(Ordering::Relaxed)).collect();
            stalled = stall_watch.stalled(&counts, Instant::now());
        } else {
            stall_watch.reset();
        }
        if stalled {
            let _ = tx.send(Event::Error("PGM-Ausgabe steht — Pipeline wird neu gebaut".into()));
            handovers.clear();
            zombies.clear();
            handover_pending.store(0, Ordering::Release);
            rebuild_for_keyer!();
            // Alle Eingänge erneut prüfen: der Wiederholungstakt lädt fehlende nach und überspringt vorhandene.
            missing_inputs = current_inputs.iter().map(|i| i.sender_id.clone()).collect();
        }
        if let Some(p) = active.as_mut() {
            let any_fading = fading.iter().any(|f| f.load(Ordering::Acquire));
            process_handovers(p, &mut handovers, &mut zombies, &mut program, &mut preset, any_fading, &handover_pending, &tx);
        }
        if let Some(p) = &active {
            apply_pip_sources(p, &config, &current_inputs, &program, &preset, &pips.source);
        }
        if let Some(p) = &active {
            let pinned: HashSet<&str> = handovers.iter().map(|h| h.new.as_str()).collect();
            refresh_source_gates(p, &mut gate_last_used, &pinned, &preset);
        }

        // Vorgemerktes Programm nachholen, sobald der Eingang da ist (Kaltstart, eben erst gestarteter Kanal-Player).
        for level in 0..pending_program.len() {
            let Some(id) = pending_program[level].clone() else { continue };
            if auto_trans_running(&fade_threads, level) {
                continue;
            }
            let (Some(lp), Some(prog)) = (active.as_ref().and_then(|a| a.levels.get(level)), program.get_mut(level)) else { continue };
            if !lp.source_pads_fg.contains_key(&id) {
                continue;
            }
            pending_program[level] = None;
            let sel = Some(id);
            let previous = prog.clone();
            let applied = switch_isel(&lp.isel, &lp.source_pads_fg, &lp.black_pad_fg, &sel);
            bg_follows(lp, level, &sel);
            lp.comp_fg_pad.set_property("alpha", 1.0f64);
            lp.comp_bg_pad.set_property("alpha", 0.0f64);
            *prog = applied;
            let _ = tx.send(Event::ProgramChanged { level, previous, current: prog.clone() });
        }

        // Vorschau-Ausgänge folgen dem Preset (auch nach Schnitt, Überblendung, Quellenwechsel und Neuaufbau).
        if let Some(active) = active.as_ref() {
            for (level, lvl) in active.levels.iter().enumerate() {
                if let Some(pst) = &lvl.pst {
                    switch_isel(&pst.isel, &pst.source_pads, &pst.black_pad, &preset[level]);
                }
            }
        }

        let wait = if handovers.is_empty() { Duration::from_millis(500) } else { Duration::from_millis(40) };
        let received = match commands_rx.recv_timeout(wait) {
            Ok(Command::Plan(at, inner)) => {
                let Some(level) = planned_level(&inner) else { continue };
                // Das Ziel steht jetzt fest: das Preset kann bis zum Schnitt schon dem nächsten gehören.
                let inner = match *inner {
                    Command::Cut(l, true) if preset.get(l).is_some_and(Option::is_some) => Box::new(Command::Take(l, preset[l].clone())),
                    other => Box::new(other),
                };
                let seq = plans.add(level, at);
                if let Some(q) = deferred.get_mut(&level) {
                    q.retain(|t| *t < at);
                }
                let mut flips = FLIPS.lock().expect("lock poisoned");
                if flips.get(&level).is_some_and(|j| j.at_tai_ns >= at) {
                    flips.remove(&level);
                }
                drop(flips);
                let tx = anim_tx.clone();
                std::thread::spawn(move || {
                    // Grob warten; die genaue Wartezeit (Alter der Quelle am Selektor) bestimmt der
                    // Befehls-Thread, der die Pads kennt, s. `Command::At`.
                    omp_mediaio::timebase::sleep_until_tai(at, TAKE_AT_EARLY_NS);
                    let _ = tx.send(Command::At(at, seq, inner));
                });
                continue;
            }
            Ok(Command::At(at, seq, inner)) => {
                let level = planned_level(&inner).unwrap_or(0);
                if !plans.valid(level, seq) {
                    continue;
                }
                // Geplanter Take/Cut/Mix (Kap. 31.4): Zielquelle jetzt im Hintergrund-Zweig bereitstellen und
                // den Wechsel am Compositor auf das Bild `takeAt` scharf schalten. Ohne aktive Pipeline oder
                // bei laufender Überblendung: wie ein sofortiger Befehl.
                let plan = match &*inner {
                    Command::Take(level, sender) => Some((*level, Some(sender.clone()))),
                    Command::Cut(level, _) => preset.get(*level).map(|p| (*level, Some(p.clone()))),
                    Command::AutoTrans(level, _) => Some((*level, None)),
                    _ => None,
                };
                // Läuft noch eine Blende, erst kurz vor dem Schaltzeitpunkt eingreifen: bis dahin darf sie zu Ende laufen, danach wird
                // sie abgeschlossen (nie den geplanten Wechsel verwerfen).
                if let Some((level, _)) = &plan
                    && auto_trans_running(&fade_threads, *level)
                {
                    if at > omp_mediaio::timebase::tai_now_ns() + AT_FADE_WAIT_NS {
                        let retry_tx = anim_tx.clone();
                        std::thread::spawn(move || {
                            std::thread::sleep(Duration::from_millis(20));
                            let _ = retry_tx.send(Command::At(at, seq, inner));
                        });
                        continue;
                    }
                    finish_fade_now(&fade_threads, &fading, *level);
                }
                // Ohne `force` und ohne Bild am Ziel entscheidet der normale Zweig (Programm bleibt stehen).
                let no_picture = matches!(&*inner, Command::Cut(level, false) if preset.get(*level).is_some_and(|p| without_picture(p, &missing_inputs)));
                // Der vorige geplante Schnitt wartet noch auf sein Bild, oder der Hintergrund ist danach noch auf Sendung: erst
                // abschließen lassen, auch wenn dieser Schnitt dadurch einige Bilder später kommt — sonst ginge einer verloren
                // oder ein altes Bild blitzte auf.
                if let Some((level, _)) = &plan
                    && let Some(lvl) = active.as_ref().and_then(|a| a.levels.get(*level))
                    && !fading.get(*level).is_some_and(|f| f.load(Ordering::Acquire))
                {
                    // Reihenfolge wahren, wenn mehrere geplante Wechsel warten.
                    let queue = deferred.entry(*level).or_default();
                    let waiting = armed_target(*level).is_some() || queue.iter().any(|t| *t < at);
                    let on_bg = lvl.comp_fg_pad.property::<f64>("alpha") < 0.5;
                    if waiting || on_bg {
                        if omp_mediaio::timebase::tai_now_ns() < at + PREVIOUS_TAKE_WAIT_NS {
                            if !waiting && fg_caught_up(lvl) {
                                settle_on_fg(lvl);
                            }
                            queue.insert(at);
                            let retry_tx = anim_tx.clone();
                            std::thread::spawn(move || {
                                std::thread::sleep(Duration::from_millis(20));
                                let _ = retry_tx.send(Command::At(at, seq, inner));
                            });
                            continue;
                        }
                        settle_on_fg(lvl);
                    }
                    queue.remove(&at);
                }
                plans.done(level, seq);
                let armed = plan.filter(|_| !no_picture).and_then(|(level, cut_to)| {
                    let branches = &active.as_ref()?._branches;
                    let lvl = active.as_ref()?.levels.get(level)?;
                    let cut = cut_to.is_some();
                    let target = cut_to.unwrap_or_else(|| preset.get(level).cloned().flatten());
                    let latency = |id: Option<&String>| input_latency(id.and_then(|id| branches.get(id)?.mxl_input.as_ref()).map(|m| m.gate_stats()).as_ref());
                    let old = latency(program.get(level).and_then(|p| p.as_ref()));
                    // Schwarz, Standbild und ein (noch) fehlender Eingang liefern kein gestempeltes Bild.
                    let stamped = target.as_ref().and_then(|id| branches.get(id)).is_some_and(|b| b.mxl_input.is_some());
                    if cut && !fading.get(level).is_some_and(|f| f.load(Ordering::Acquire)) {
                        let bg = if stamped { &None } else { &target };
                        switch_isel(&lvl.isel_bg, &lvl.source_pads_bg, &lvl.black_pad_bg, bg);
                    }
                    FLIPS.lock().expect("lock poisoned").insert(
                        level,
                        FlipJob {
                            at_tai_ns: at,
                            cut,
                            ready: None,
                            origin: 0,
                            fixed: (!stamped).then_some(at + old),
                            deadline: at + latency(target.as_ref()).max(old) + FLIP_TIMEOUT_NS,
                            target: target.clone(),
                            input: target.as_ref().and_then(|id| branches.get(id)?.mxl_input.as_ref()).map(|m| m.gate_stats()),
                            isel_bg: lvl.isel_bg.clone(),
                            bg_tail: lvl.bg_tail.clone(),
                            comp_fg: lvl.comp_fg_pad.clone(),
                            comp_bg: lvl.comp_bg_pad.clone(),
                            tx: anim_tx.clone(),
                        },
                    );
                    Some(())
                });
                match armed {
                    Some(()) => continue,
                    None => Ok(*inner),
                }
            }
            other => other,
        };
        match received {
            Ok(Command::At(..) | Command::Plan(..)) => {}
            // Geplanter Cut ist am Compositor erfolgt (Alpha umgelegt): Programm-Zustand nachziehen, den
            // Vordergrund-Selektor auf die Quelle stellen und nach `FLIP_SETTLE` das Bild vom Hintergrund
            // auf den Vordergrund zurücklegen (dann zeigen beide dieselbe Quelle — unsichtbarer Tausch).
            Ok(Command::FlipDone(level, target)) => {
                if let (Some(p), Some(prog), Some(fading_l)) = (
                    active.as_mut().and_then(|a| a.levels.get_mut(level)),
                    program.get_mut(level),
                    fading.get(level),
                ) {
                    let previous = prog.clone();
                    p.fg_mark.store(p.fg_frames.load(Ordering::Relaxed), Ordering::Relaxed);
                    p.fg_new.store(0, Ordering::Relaxed);
                    p.fg_old_tail = p.fg_tail.load(Ordering::Relaxed);
                    let applied = switch_isel(&p.isel, &p.source_pads_fg, &p.black_pad_fg, &target);
                    pending_program[level] = pending_for(&applied, &target);
                    // `not_after` galt der alten Quelle.
                    FG_LIMITS.lock().expect("lock poisoned").entry(level).or_default().not_after = None;
                    *prog = applied;
                    fading_l.store(false, Ordering::Release);
                    let _ = tx.send(Event::ProgramChanged { level, previous, current: prog.clone() });
                    let _ = tx.send(Event::TransitionPositionChanged { level, position: 0.0 });
                    let settle_tx = anim_tx.clone();
                    std::thread::spawn(move || {
                        std::thread::sleep(FLIP_SETTLE);
                        let _ = settle_tx.send(Command::FlipSettle(level, target, 40));
                    });
                }
            }
            Ok(Command::HoldOld(level, until)) => {
                // 0 hebt die Schranke auf.
                let limit = program.get(level).cloned().flatten().filter(|_| until != 0).map(|id| (id, until));
                FG_LIMITS.lock().expect("lock poisoned").entry(level).or_default().not_after = limit;
            }
            Ok(Command::FlipSettle(level, target, tries)) => {
                // Der Vordergrund zeigt die neue Quelle noch nicht (Rechner überlastet): warten, sonst blitzt das alte Bild auf.
                if tries > 0
                    && let Some(lvl) = active.as_ref().and_then(|a| a.levels.get(level))
                    && lvl.comp_fg_pad.property::<f64>("alpha") < 0.5
                    && !fg_caught_up(lvl)
                {
                    let settle_tx = anim_tx.clone();
                    std::thread::spawn(move || {
                        std::thread::sleep(Duration::from_millis(60));
                        let _ = settle_tx.send(Command::FlipSettle(level, target, tries - 1));
                    });
                    continue;
                }
                if let (Some(p), Some(prog)) = (active.as_ref().and_then(|a| a.levels.get(level)), program.get(level))
                    && *prog == target
                    && !auto_trans_running(&fade_threads, level)
                    // Schon zurückgelegt (ein weiterer Schnitt hat es vorgezogen): der Hintergrund gehört jetzt diesem.
                    && p.comp_fg_pad.property::<f64>("alpha") < 0.5
                {
                    settle_on_fg(p);
                    if armed_target(level).is_none() {
                        switch_isel(&p.isel_bg, &p.source_pads_bg, &p.black_pad_bg, &target);
                    }
                }
            }
            Ok(Command::SetInputs(inputs)) => {
                if inputs_changed(&current_inputs, &inputs) {
                    // Inkrementell, wenn keine Keyer-/PIP-Quelle betroffen ist: Zweige hinzufügen/entfernen, PGM läuft
                    // ununterbrochen weiter. Sonst (und ohne aktive Pipeline) der bisherige Voll-Rebuild.
                    let gone_used_elsewhere = false;
                    if let (Some(p), false) = (active.as_mut(), gone_used_elsewhere) {
                        let keep: HashSet<String> = handovers.iter().map(|h| h.old.clone()).collect();
                        let warnings = apply_input_delta(p, &context, &config, &current_inputs, &inputs, &keep, &mut zombies, &mut program, &mut missing_inputs, &tx);
                        for w in warnings {
                            let _ = tx.send(Event::Error(w));
                        }
                        current_inputs = inputs;
                        report_missing_inputs(&monitor, &missing_inputs, &missing_shown);
                        continue;
                    }
                    current_inputs = inputs;
                    join_all_fades(&fade_threads, &fading);
                    active = None;
                    std::thread::sleep(OLD_WRITER_DRAIN);
                    match build(&context, &config, &current_inputs, &keyfill_inputs, &keyer_sources, &output_delays) {
                        Ok((p, warnings)) => {
                            for w in warnings {
                                let _ = tx.send(Event::Error(w));
                            }
                            reapply_all_levels(&p, &mut program, &pips, &keyer_enabled, &tx);
                            missing_inputs = p
                                .levels
                                .first()
                                .map(|l| missing_input_ids(&current_inputs, &l.source_pads_fg))
                                .unwrap_or_default();
                            report_missing_inputs(&monitor, &missing_inputs, &missing_shown);
                            update_flowed(&flowed_slot, &frames_slot, &p);
                            active = Some(p);
                        }
                        Err(e) => {
                            // Ein einzelner kaputter/verwaister Eingang darf
                            // den Mixer nicht abschießen — Fallback auf
                            // Schwarzbild-Pipeline statt Threadende (gleiche
                            // Linie wie omp-switcher, C7).
                            let _ = tx.send(Event::Error(format!(
                                "rebuild with {} inputs failed: {e} — falling back to black",
                                current_inputs.len()
                            )));
                            match build(&context, &config, &[], &keyfill_inputs, &keyer_sources, &output_delays) {
                                Ok((p, _warnings)) => {
                                    reset_all_levels_to_black(&p, &mut program, &mut preset, &pips, &tx);
                                    update_flowed(&flowed_slot, &frames_slot, &p);
                                    active = Some(p);
                                }
                                Err(e2) => {
                                    let _ = tx.send(Event::Error(format!(
                                        "fallback black-only build also failed: {e2}"
                                    )));
                                    break;
                                }
                            }
                        }
                    }
                }
            }
            Ok(Command::ReplaceInputs(pairs)) => {
                for (old, new) in pairs {
                    // Nichts zu übergeben, wenn `old` kein Eingang dieses Mischers ist (z. B. ein Audio-Sender
                    // derselben Quelle) oder alt == neu.
                    let known = current_inputs.iter().any(|i| i.sender_id == old)
                        || active.as_ref().is_some_and(|a| a._branches.contains_key(&old));
                    if old == new || !known {
                        handover_pending.fetch_sub(1, Ordering::AcqRel);
                        continue;
                    }
                    handovers.push(Handover { old, new, since: Instant::now() });
                }
            }
            Ok(Command::SetKeyFillInputs(inputs)) => {
                // Reine Buchführung, kein Rebuild — anders als
                // `SetInputs`s Crosspoint-Kandidaten wird eine gerade
                // NICHT als Keyer-Quelle gewählte Fill+Key-Quelle im
                // laufenden Pipeline-Zustand gar nicht berührt (kein
                // `MxlVideoInput` dafür existiert). Ändert sich die
                // Menge, während eine Quelle AKTIV gewählt ist, greift der
                // neue Stand erst beim nächsten `keyer.setSource`
                // (bewusst einfach gehalten für den ersten Ausbau, s.
                // `docs/decisions.md`).
                keyfill_inputs = inputs;
                // Quelle über den Namen neu auflösen (Grafik neu gestartet → neue Sender-ID) und neu aufbauen, wenn der
                // Keyer andere Flows lesen müsste als die laufende Pipeline (auch beim Start: Wiederherstellung vor der Discovery).
                let changed = resolve_keyer_labels(&keyer_labels, &keyfill_inputs, &mut keyer_sources);
                let stale = active.as_ref().is_some_and(|p| {
                    p.levels.iter().enumerate().any(|(l, lp)| {
                        let want = keyer_sources.get(l).and_then(|s| s.as_ref()).and_then(|id| keyfill_inputs.iter().find(|k| &k.fill_sender_id == id)).map(|k| k.fill_flow_id.as_str());
                        let have = lp.keyer_flow.as_deref();
                        want != have
                    })
                });
                if changed || stale {
                    rebuild_for_keyer!();
                }
            }
            // Nutzerfund 2026-08-14 (bekannte, bewusst in Kauf genommene
            // Einschränkung dieser Sitzung): ein Keyer-/PIP-Quellwechsel
            // auf EINER Ebene löst — wie schon vor den M/E-Ebenen — einen
            // VOLLEN Rebuild aus (neue `MxlVideoInput`-Verbindung), der
            // seit diesem Feature ALLE Ebenen gleichzeitig kurz
            // unterbricht, nicht nur die betroffene. Isolierte
            // Teil-Rebuilds (nur die eine Ebene) sind eine gezielte
            // Folge-Optimierung, kein Teil dieser Sitzung — s.
            // Zusammenfassung an den Nutzer.
            Ok(Command::SetKeyerSource(level, source)) if keyer_sources.get(level).is_some_and(|s| *s != source) => {
                keyer_labels[level] = source
                    .as_ref()
                    .and_then(|id| keyfill_inputs.iter().find(|k| &k.fill_sender_id == id))
                    .map(|k| k.label.clone());
                keyer_sources[level] = source;
                rebuild_for_keyer!();
            }
            Ok(Command::SetKeyerLabel(level, label)) if level < level_count => {
                keyer_labels[level] = Some(label);
                if resolve_keyer_labels(&keyer_labels, &keyfill_inputs, &mut keyer_sources) {
                    rebuild_for_keyer!();
                }
            }
            Ok(Command::SetKeyerSource(..)) => {}
            Ok(Command::SetKeyerLabel(..)) => {}
            // PIP-Layer (Nutzerwunsch 2026-07-22, s. Moduldoku "PIP als
            // eigenständiger Layer") — Quellwechsel, exakt gespiegelt von
            // `SetKeyerSource` oben (voller Rebuild, da eine neue
            // `MxlVideoInput`-Verbindung entsteht), nur ohne Fill+Key-Paar.
            // Gleiche Cross-Ebenen-Einschränkung wie dort.
            Ok(Command::SetPipSource(level, slot, source)) if pips.source.get(level).and_then(|l| l.get(slot)).is_some_and(|s| *s != source) => {
                // Live am PIP-Selektor umschalten (kein Rebuild, PGM läuft ungestört); "pst:N" folgt dem Preset der Ebene N
                // (s. `apply_pip_sources`, läuft in jeder Schleifenrunde).
                pips.source[level][slot] = source;
            }
            Ok(Command::SetPipSource(..)) => {}
            Ok(Command::CaptureFreeze(level, id)) => {
                let result = match active.as_ref().and_then(|p| p.levels.get(level)) {
                    Some(lvl) => capture_still(lvl, config.width, config.height).map(|still| {
                        config.stills.lock().expect("lock poisoned").insert(id.clone(), Arc::new(still));
                    }),
                    None => Err("keine aktive Pipeline".to_string()),
                };
                let _ = tx.send(Event::FreezeCaptured { id, result });
            }
            Ok(Command::SelectPreset(level, sender_id)) => {
                // Reine Metadaten-Änderung, bewusst ohne Pipeline-
                // Seiteneffekt: `isel_bg` bleibt bis zu `cut()`/
                // `autoTrans()` auf dem Programm stehen (Invariante s.o.)
                // — die Preset-Auswahl wird erst beim Take/AutoTrans
                // wirksam, exakt die Programm-/Preset-Bus-Semantik eines
                // Bildmischers (§13.1).
                if let Some(p) = preset.get_mut(level) {
                    *p = sender_id;
                    let _ = tx.send(Event::PresetChanged { level, preset: p.clone() });
                }
            }
            Ok(Command::Cut(level, force)) => {
                release_fg_limits(level);
                if force {
                    finish_fade_now(&fade_threads, &fading, level);
                }
                if auto_trans_running(&fade_threads, level) {
                    // Eine ECHT laufende Animation sofort abschließen
                    // statt überlagern (einfache Sperre) — ein bloß
                    // geparkter manueller T-Bar-Zug (kein Thread aktiv)
                    // blockiert NICHT mehr, s. `auto_trans_running`-Doku.
                    continue;
                }
                if let (Some(p), Some(prog), Some(pre), Some(fading_l)) = (
                    active.as_mut().and_then(|a| a.levels.get_mut(level)),
                    program.get_mut(level),
                    preset.get(level),
                    fading.get(level),
                ) {
                    let mut mask = next_layers.get(level).map_or(NEXT_BKGD, |m| m.load(Ordering::Relaxed));
                    if !force && without_picture(pre, &missing_inputs) {
                        mask &= !NEXT_BKGD; // Programm bleibt auf der laufenden Quelle statt auf Schwarz
                    }
                    // „Next Transition“: gewählte Key-Ebenen springen mit dem CUT (kippen ihren Zustand).
                    let ramps = plan_layers(mask & !NEXT_BKGD, level, p, &keyer_enabled, &pips);
                    if !ramps.is_empty() {
                        begin_layers(&ramps);
                        end_layers(&ramps);
                        commit_layers(&ramps, level, &mut keyer_enabled, &mut pips, &tx);
                    }
                    if mask & NEXT_BKGD != 0 {
                    let previous = prog.clone();
                    let swap_prev = previous.clone();
                    let applied = switch_isel(&p.isel, &p.source_pads_fg, &p.black_pad_fg, pre);
                    pending_program[level] = pending_for(&applied, pre);
                    p.comp_fg_pad.set_property("alpha", 1.0f64);
                    p.comp_bg_pad.set_property("alpha", 0.0f64);
                    // Ein zuvor geparkter manueller Slide/Push hinterlässt sonst Versatz.
                    set_pos(&p.comp_fg_pad, 0, 0);
                    set_pos(&p.comp_bg_pad, 0, 0);
                    // isel_bg auf denselben Eingang mitziehen (nächste
                    // Transition findet dort ein laufendes Bild vor).
                    bg_follows(p, level, pre);
                    *prog = applied;
                    // Ein zuvor bloß geparkter manueller T-Bar-Zug wird
                    // hier vollständig zurückgesetzt (Bugfund 2026-09-28)
                    // — sonst hielte die NÄCHSTE T-Bar-Bewegung
                    // fälschlich für bereits mitten in einer Drag-Session
                    // zu sein (s. `SetTransitionPosition`s `dragging`-
                    // Prüfung).
                    fading_l.store(false, Ordering::Release);
                    let _ = tx.send(Event::ProgramChanged {
                        level,
                        previous,
                        current: prog.clone(),
                    });
                    // T-Bar "retracted" auf Ruheposition (s.
                    // `spawn_autotrans`-Doku) — CUT ersetzt einen
                    // eventuell mitten geparkten manuellen Zug.
                    let _ = tx.send(Event::TransitionPositionChanged { level, position: 0.0 });
                    swap_preset_after_transition(&swap_on_transition, level, swap_prev, &mut preset, &tx);
                    }
                }
            }
            Ok(Command::Take(level, sender_id)) => {
                if sender_id.is_some() && armed_target(level) == Some(sender_id.clone()) {
                    // Genau dieser Wechsel ist schon geplant und kommt mit dem ersten gültigen Bild; sofort stünde ein altes da.
                    continue;
                }
                release_fg_limits(level);
                // PGM-Hot-Cut: identisch zu `Cut` (sofortiger fg/bg-
                // Pad-Wechsel, kein Fade), aber gegen `sender_id` statt
                // `preset` geschaltet — `preset`/`PresetChanged` bleiben
                // unverändert, exakt die Zusicherung aus `take()`s Doku.
                // Die Quelle ist ausdrücklich genannt: eine laufende Blende wird abgeschlossen, der Take gilt.
                finish_fade_now(&fade_threads, &fading, level);
                if let (Some(p), Some(prog), Some(fading_l)) = (
                    active.as_mut().and_then(|a| a.levels.get_mut(level)),
                    program.get_mut(level),
                    fading.get(level),
                ) {
                    let previous = prog.clone();
                    let applied = switch_isel(&p.isel, &p.source_pads_fg, &p.black_pad_fg, &sender_id);
                    pending_program[level] = pending_for(&applied, &sender_id);
                    p.comp_fg_pad.set_property("alpha", 1.0f64);
                    p.comp_bg_pad.set_property("alpha", 0.0f64);
                    // Ein zuvor geparkter manueller Slide/Push hinterlässt sonst Versatz.
                    set_pos(&p.comp_fg_pad, 0, 0);
                    set_pos(&p.comp_bg_pad, 0, 0);
                    bg_follows(p, level, &sender_id);
                    *prog = applied;
                    fading_l.store(false, Ordering::Release);
                    let _ = tx.send(Event::ProgramChanged {
                        level,
                        previous,
                        current: prog.clone(),
                    });
                    let _ = tx.send(Event::TransitionPositionChanged { level, position: 0.0 });
                }
            }
            Ok(Command::AutoTrans(level, _)) | Ok(Command::SetTransitionPosition(level, _)) if armed_target(level).is_some() => {
                // Der geplante Wechsel kommt in wenigen Bildern und braucht den Hintergrund.
                let _ = tx.send(Event::Error("Übergang nicht gestartet: ein geplanter Schnitt steht unmittelbar bevor".to_string()));
            }
            Ok(Command::AutoTrans(level, force)) => {
                if let Some(l) = FG_LIMITS.lock().expect("lock poisoned").get_mut(&level) {
                    l.not_after = None;
                }
                if force {
                    finish_fade_now(&fade_threads, &fading, level);
                }
                if auto_trans_running(&fade_threads, level) {
                    continue;
                }
                if let (Some(p), Some(prog), Some(pre), Some(fading_l), Some(fade_thread_l), Some(rate)) = (
                    active.as_mut().and_then(|a| a.levels.get_mut(level)),
                    program.get_mut(level),
                    preset.get(level),
                    fading.get(level),
                    fade_threads.get(level),
                    trans_rate_ms.get(level),
                ) {
                    let mut mask = next_layers.get(level).map_or(NEXT_BKGD, |m| m.load(Ordering::Relaxed));
                    if !force && without_picture(pre, &missing_inputs) {
                        mask &= !NEXT_BKGD;
                    }
                    let bg_run = mask & NEXT_BKGD != 0 && pre != prog;
                    let ramps = plan_layers(mask & !NEXT_BKGD, level, p, &keyer_enabled, &pips);
                    if !bg_run && ramps.is_empty() {
                        // Nichts zu überblenden (Preset == Programm, keine Key-Ebene gewählt).
                        continue;
                    }
                    if !ramps.is_empty() {
                        begin_layers(&ramps);
                        commit_layers(&ramps, level, &mut keyer_enabled, &mut pips, &tx);
                    }
                    if !bg_run {
                        // Nur Key-Ebenen: eigene Rampe, die auch die Sperre hält.
                        fading_l.store(true, Ordering::Release);
                        let handle = spawn_layers(ramps, rate.load(Ordering::Relaxed), Some((fading_l.clone(), tx.clone(), level)));
                        *fade_thread_l.lock().expect("lock poisoned") = Some(handle);
                        continue;
                    }
                    if !ramps.is_empty() {
                        // Die Key-Ebenen laufen auf eigenem Thread im Gleichschritt mit dem Hintergrund.
                        std::mem::drop(spawn_layers(ramps, rate.load(Ordering::Relaxed), None));
                    }
                    let previous = prog.clone();
                    let swap_prev = previous.clone();
                    // Programm-Zustand gilt sofort als gewechselt (Tally
                    // reagiert im Moment des Auslösens, Moduldoku) — die
                    // sichtbare Überblendung läuft danach asynchron.
                    let target_pad_bg = pre
                        .as_ref()
                        .and_then(|id| p.source_pads_bg.get(id))
                        .cloned()
                        .unwrap_or_else(|| p.black_pad_bg.clone());
                    // Reihenfolge wie im Vorbild (MasterPipeline.js
                    // `xFadeTo`): erst bg sichtbar machen, dann fg
                    // unsichtbar, ERST DANACH isel auf den neuen Eingang
                    // schalten — sonst zeigt ein Frame lang das neue Bild
                    // bei altem (vollem) Alpha, bevor der Thread unten
                    // überhaupt zum Zug kommt.
                    let kind = trans_kind.get(level).map_or(TransKind::Mix, |k| TransKind::from_u8(k.load(Ordering::Relaxed)));
                    let trans_pads = TransPads {
                        fg: p.comp_fg_pad.clone(),
                        bg: p.comp_bg_pad.clone(),
                        width: config.width as i32,
                        height: config.height as i32,
                        window: trans_window.get(level).and_then(|w| *w.lock().expect("lock poisoned")),
                    };
                    reset_positions(&trans_pads);
                    p.comp_bg_pad.set_property("alpha", 1.0f64);
                    p.comp_fg_pad.set_property("alpha", 0.0f64);
                    let applied = switch_isel(&p.isel, &p.source_pads_fg, &p.black_pad_fg, pre);
                    pending_program[level] = pending_for(&applied, pre);
                    *prog = pre.clone();
                    fading_l.store(true, Ordering::Release);
                    let handle = spawn_autotrans(
                        trans_pads,
                        kind,
                        p.isel_bg.clone(),
                        target_pad_bg,
                        fading_l.clone(),
                        rate.load(Ordering::Relaxed),
                        tx.clone(),
                        level,
                    );
                    *fade_thread_l.lock().expect("lock poisoned") = Some(handle);
                    let _ = tx.send(Event::ProgramChanged {
                        level,
                        previous,
                        current: prog.clone(),
                    });
                    swap_preset_after_transition(&swap_on_transition, level, swap_prev, &mut preset, &tx);
                }
            }
            // Manueller T-Bar (`docs/END-GOAL-FEATURES.md` §3.4 Teil 2,
            // Nutzerauftrag 2026-09-04): synchron im Command-Thread statt
            // per Hintergrund-Thread wie `AutoTrans` — jeder Aufruf setzt
            // die Compositor-Alpha direkt, kein Ramping nötig (das UI
            // liefert bereits die Zwischenwerte, pointermove-getaktet).
            //
            // `fading[level]` dient hier als reine "wird gerade manuell
            // gezogen"-Markierung (identisches Feld wie bei AutoTrans, aber
            // AutoTrans' eigener Thread ist die einzige andere Quelle, die
            // es setzt/löscht) — `is_finished()` auf dem zuletzt
            // gespeicherten Thread-Handle unterscheidet "eine ECHTE
            // AUTO-Rampe läuft gerade" (blockieren) von "das ist meine
            // eigene, bereits laufende Drag-Session" (fortsetzen): der
            // Handle-Slot wird sonst nie auf `None` zurückgesetzt (nur bei
            // einem Voll-Rebuild, `join_all_fades`), aber `spawn_autotrans`
            // räumt `fading` synchron als LETZTEN Schritt vor seiner
            // Rückkehr auf — `is_finished()==true` garantiert also bereits
            // `fading==false` an dieser Stelle, kein Race.
            Ok(Command::SetTransitionPosition(level, raw_pos)) => {
                let pos = raw_pos.clamp(0.0, 1.0);
                if let (Some(p), Some(prog), Some(pre), Some(fading_l), Some(fade_thread_l)) = (
                    active.as_mut().and_then(|a| a.levels.get_mut(level)),
                    program.get_mut(level),
                    preset.get(level),
                    fading.get(level),
                    fade_threads.get(level),
                ) {
                    let auto_running = fade_thread_l
                        .lock()
                        .expect("lock poisoned")
                        .as_ref()
                        .is_some_and(|h| !h.is_finished());
                    if auto_running {
                        continue;
                    }
                    let dragging = fading_l.load(Ordering::Acquire);
                    if !dragging {
                        let mask = next_layers.get(level).map_or(NEXT_BKGD, |m| m.load(Ordering::Relaxed));
                        let bg = mask & NEXT_BKGD != 0 && pre != prog && !without_picture(pre, &missing_inputs);
                        let ramps = plan_layers(mask & !NEXT_BKGD, level, p, &keyer_enabled, &pips);
                        if pos <= 0.0 || (!bg && ramps.is_empty()) {
                            // Ruheposition oder nichts zum Überblenden
                            // (Preset == Programm, gleicher Guard wie
                            // AutoTrans) — kein Effekt.
                            continue;
                        }
                        // Start einer neuen Drag-Session — identischer
                        // Aufbau wie der Beginn von `AutoTrans` (isel(fg)
                        // sofort auf `pre` schalten, bg zeigt weiterhin das
                        // alte Bild), nur OHNE sofortigen Programm-/
                        // Tally-Commit (der folgt erst bei `pos>=1.0`
                        // unten).
                        // Die Art wird beim Start der Drag-Session festgehalten,
                        // ein Wechsel mitten im Zug wirkt erst beim nächsten Zug.
                        drag_kinds[level] =
                            trans_kind.get(level).map_or(TransKind::Mix, |k| TransKind::from_u8(k.load(Ordering::Relaxed)));
                        drag_bg[level] = bg;
                        begin_layers(&ramps);
                        drag_layers[level] = ramps;
                        if bg {
                            let start_pads = TransPads {
                                fg: p.comp_fg_pad.clone(),
                                bg: p.comp_bg_pad.clone(),
                                width: config.width as i32,
                                height: config.height as i32,
                                window: trans_window.get(level).and_then(|w| *w.lock().expect("lock poisoned")),
                            };
                            reset_positions(&start_pads);
                            p.comp_bg_pad.set_property("alpha", 1.0f64);
                            p.comp_fg_pad.set_property("alpha", 0.0f64);
                            switch_isel(&p.isel, &p.source_pads_fg, &p.black_pad_fg, pre);
                        }
                        fading_l.store(true, Ordering::Release);
                    }
                    let kind = drag_kinds[level];
                    let trans_pads = TransPads {
                        fg: p.comp_fg_pad.clone(),
                        bg: p.comp_bg_pad.clone(),
                        width: config.width as i32,
                        height: config.height as i32,
                        window: trans_window.get(level).and_then(|w| *w.lock().expect("lock poisoned")),
                    };
                    if drag_bg[level] {
                        apply_transition_frame(&trans_pads, kind, pos);
                    }
                    set_layers(&drag_layers[level], pos);
                    if pos >= 1.0 && !drag_bg[level] {
                        // Nur Key-Ebenen: Zug abschließen, Zustand kippen, T-Bar zurück auf 0.
                        let ramps = std::mem::take(&mut drag_layers[level]);
                        end_layers(&ramps);
                        commit_layers(&ramps, level, &mut keyer_enabled, &mut pips, &tx);
                        fading_l.store(false, Ordering::Release);
                        let _ = tx.send(Event::TransitionPositionChanged { level, position: 0.0 });
                    } else if pos >= 1.0 {
                        let ramps = std::mem::take(&mut drag_layers[level]);
                        end_layers(&ramps);
                        commit_layers(&ramps, level, &mut keyer_enabled, &mut pips, &tx);
                        finish_transition(&trans_pads);
                        // Abschluss-Kommit (`docs/END-GOAL-FEATURES.md`
                        // §3.4 Teil 2) — identisch zum Ende von
                        // `spawn_autotrans`, inkl. T-Bar-Rückstellung auf
                        // die Ruheposition 0 für den nächsten Zug.
                        bg_follows(p, level, pre);
                        let previous = prog.clone();
                        let swap_prev = previous.clone();
                        *prog = pre.clone();
                        fading_l.store(false, Ordering::Release);
                        let _ = tx.send(Event::ProgramChanged { level, previous, current: prog.clone() });
                        let _ = tx.send(Event::TransitionPositionChanged { level, position: 0.0 });
                        swap_preset_after_transition(&swap_on_transition, level, swap_prev, &mut preset, &tx);
                    } else {
                        if pos <= 0.0 {
                            // Sauberer Abbruch: zurück auf 0 gezogen, bevor
                            // der Endanschlag erreicht wurde — Programm
                            // bleibt unverändert, Sperre wird wieder
                            // freigegeben.
                            if drag_bg[level] {
                                reset_positions(&trans_pads);
                            }
                            abort_layers(&drag_layers[level]);
                            drag_layers[level].clear();
                            fading_l.store(false, Ordering::Release);
                        }
                        let _ = tx.send(Event::TransitionPositionChanged { level, position: pos });
                    }
                }
            }
            Ok(Command::PipAnimate { level, slot, from, to, duration_ms, then_disable, z_during, z_after }) => {
                if pips.slot_ok(level, slot) {
                    let my_gen = pips.anim_gen[level][slot].fetch_add(1, Ordering::AcqRel) + 1;
                    let live = pips.pose[level][slot].clone();
                    let start = from.unwrap_or_else(|| *live.lock().expect("lock poisoned"));
                    *live.lock().expect("lock poisoned") = start;
                    if let Some(z) = z_during {
                        pips.z[level][slot] = z;
                    }
                    if let Some(slot_ref) = active.as_ref().and_then(|a| a.levels.get(level)).and_then(|l| l.pips.get(slot)) {
                        apply_pose(slot_ref, &start, config.width, config.height);
                        if let Some(z) = z_during {
                            slot_ref.comp_pad.set_property("zorder", z);
                            let _ = tx.send(Event::PipZChanged { level, slot, z });
                        }
                        let pad = slot_ref.comp_pad.clone();
                        let xform = slot_ref.xform.clone();
                        let anim_gen = pips.anim_gen[level][slot].clone();
                        let cmd_tx = anim_tx.clone();
                        let (w, h) = (config.width, config.height);
                        let delay_ms = crate::pipstate::anim_delay_ms();
                        std::thread::spawn(move || {
                            let steps = (duration_ms / STEP_MS).max(1);
                            if delay_ms > 0 {
                                std::thread::sleep(Duration::from_millis(delay_ms));
                                if anim_gen.load(Ordering::Acquire) != my_gen {
                                    return;
                                }
                            }
                            let t0 = std::time::Instant::now();
                            for i in 1..=steps {
                                let target = Duration::from_millis(duration_ms * i / steps);
                                if let Some(wait) = target.checked_sub(t0.elapsed()) {
                                    std::thread::sleep(wait);
                                }
                                if anim_gen.load(Ordering::Acquire) != my_gen {
                                    return; // von neuerer Pose-/PIP-Änderung abgelöst
                                }
                                let t = (t0.elapsed().as_millis() as f64 / duration_ms.max(1) as f64).min(1.0);
                                let e = t * t * (3.0 - 2.0 * t); // Ease in/out
                                let pose = start.lerp(&to, e);
                                apply_pose_to(&pad, xform.as_ref(), &pose, w, h);
                                *live.lock().expect("lock poisoned") = pose;
                            }
                            if anim_gen.load(Ordering::Acquire) != my_gen {
                                return;
                            }
                            let _ = cmd_tx.send(Command::SetDveBox(level, slot, to));
                            if let Some(z) = z_after {
                                let _ = cmd_tx.send(Command::SetPipZ(level, slot, z));
                            }
                            if then_disable {
                                let _ = cmd_tx.send(Command::SetPipEnabled(level, slot, false));
                            }
                        });
                    }
                    let _ = tx.send(Event::DveBoxChanged { level, slot, pose: start });
                }
            }
            Ok(Command::SetDveBox(level, slot, pose)) => {
                if pips.slot_ok(level, slot) {
                    pips.anim_gen[level][slot].fetch_add(1, Ordering::AcqRel);
                    *pips.pose[level][slot].lock().expect("lock poisoned") = pose;
                    if let Some(slot_ref) = active.as_ref().and_then(|a| a.levels.get(level)).and_then(|l| l.pips.get(slot)) {
                        apply_pose(slot_ref, &pose, config.width, config.height);
                    }
                    let _ = tx.send(Event::DveBoxChanged { level, slot, pose });
                }
            }
            Ok(Command::ResetDve(level, slot)) => {
                if pips.slot_ok(level, slot) {
                    pips.anim_gen[level][slot].fetch_add(1, Ordering::AcqRel);
                    let pose = PipPose::from_box(&DveBox::full_frame(config.width, config.height));
                    *pips.pose[level][slot].lock().expect("lock poisoned") = pose;
                    if let Some(slot_ref) = active.as_ref().and_then(|a| a.levels.get(level)).and_then(|l| l.pips.get(slot)) {
                        apply_pose(slot_ref, &pose, config.width, config.height);
                    }
                    let _ = tx.send(Event::DveBoxChanged { level, slot, pose });
                }
            }
            Ok(Command::SetPipZ(level, slot, z)) => {
                if pips.slot_ok(level, slot) {
                    pips.z[level][slot] = z;
                    if let Some(slot_ref) = active.as_ref().and_then(|a| a.levels.get(level)).and_then(|l| l.pips.get(slot)) {
                        slot_ref.comp_pad.set_property("zorder", z);
                    }
                    let _ = tx.send(Event::PipZChanged { level, slot, z });
                }
            }
            Ok(Command::SetKeyerEnabled(level, enabled)) => {
                if let Some(e) = keyer_enabled.get_mut(level) {
                    *e = enabled;
                    if let Some(p) = active.as_ref().and_then(|a| a.levels.get(level)) {
                        p.comp_keyer_pad
                            .set_property("alpha", if enabled { 1.0f64 } else { 0.0f64 });
                    }
                    let _ = tx.send(Event::KeyerChanged { level, enabled });
                }
            }
            Ok(Command::SetPipEnabled(level, slot, enabled)) => {
                if pips.slot_ok(level, slot) {
                    pips.anim_gen[level][slot].fetch_add(1, Ordering::AcqRel);
                    pips.enabled[level][slot] = enabled;
                    if let Some(slot_ref) = active.as_ref().and_then(|a| a.levels.get(level)).and_then(|l| l.pips.get(slot)) {
                        slot_ref.live.store(enabled, Ordering::Relaxed);
                        slot_ref.comp_pad.set_property("alpha", if enabled { 1.0f64 } else { 0.0f64 });
                    }
                    let _ = tx.send(Event::PipChanged { level, slot, enabled });
                }
            }
            Err(std::sync::mpsc::RecvTimeoutError::Timeout) => {
                // `connectionStatus` entprellt eine ERHOLUNG (Healthy erst nach `status_reporting_delay`
                // ununterbrochen): dafür muss der Rohwert regelmäßig neu gemeldet werden, nicht nur beim
                // Rebuild — sonst blieb nach einem erfolgreichen Retry die „nicht lesbar“-Meldung dauerhaft
                // stehen (Start-Race-Befund 2026-10-07: Eingänge liefen längst, Status blieb Unhealthy).
                report_missing_inputs(&monitor, &missing_inputs, &missing_shown);
                // Missing-Input-Retry (s. Doku bei `OLD_WRITER_DRAIN`/
                // Nachtrag Bug 2): ohne diesen Zweig bliebe ein beim
                // letzten Build übersprungener Eingang bis zur nächsten
                // echten Mengenänderung dauerhaft schwarz — kein Wechsel
                // der Eingangsmenge nötig hier, nur ein erneuter Versuch
                // mit denselben `current_inputs`, falls der Flow
                // inzwischen lesbar geworden ist. Kein festes Budget mehr:
                // ein `omp-channel-player` legt seinen MXL-Output-Flow
                // erst beim ersten `load()` an, das kann beliebig lange
                // nach der NMOS-Registrierung passieren (z. B. erst beim
                // ersten `cue` via `omp-playout-automation`) — deshalb
                // wird hier versucht, bis es klappt oder sich die
                // Sender-ID-Menge ändert (dann übernimmt der `SetInputs`-
                // Zweig oben).
                if !missing_inputs.is_empty()
                    && fading.iter().all(|f| !f.load(Ordering::Acquire))
                    && let Some(p) = active.as_mut()
                {
                    // Inkrementell nachladen statt Voll-Rebuild: ein spät entstehender Flow (z. B. Kanal-Player beim
                    // ersten `load`) darf PGM nicht unterbrechen.
                    let mut still_missing = Vec::new();
                    for id in std::mem::take(&mut missing_inputs) {
                        let Some(input) = current_inputs.iter().find(|i| i.sender_id == id).cloned() else { continue };
                        if p._branches.contains_key(&id) {
                            continue;
                        }
                        match add_input_live(p, &context, &input, config.width, config.height, config.hwaccel, &config.stills) {
                            Ok(()) => {
                                // War der Eingang auf Programm oder Vorschau (neuer Flow erst verzögert lesbar), wieder zeigen.
                                let selected: Vec<(usize, Selector)> = (0..p.levels.len())
                                    .flat_map(|l| {
                                        let fg = (program.get(l) == Some(&Some(id.clone()))).then_some((l, Selector::Fg));
                                        let pst = (preset.get(l) == Some(&Some(id.clone()))).then_some((l, Selector::Pst));
                                        fg.into_iter().chain(pst)
                                    })
                                    .collect();
                                show_on(p, &id, &selected);
                                let _ = tx.send(Event::Info(format!(
                                    "input {} ({}) wieder verfügbar (Flow jetzt lesbar)",
                                    input.sender_id, input.label
                                )));
                            }
                            Err(_) => still_missing.push(id),
                        }
                    }
                    missing_inputs = still_missing;
                    report_missing_inputs(&monitor, &missing_inputs, &missing_shown);
                }
            }
            Err(std::sync::mpsc::RecvTimeoutError::Disconnected) => break,
        }
    }

    join_all_fades(&fade_threads, &fading);
    drop(active);
}

#[cfg(test)]
mod trans_kind_tests {
    use super::*;

    #[test]
    fn sw_scale_plan_picks_the_variant_with_fewer_pixels_to_process() {
        // Quelle == Ziel: nur konvertieren.
        assert_eq!(sw_scale_plan(1280, 720, 1280, 720), SwScalePlan::ConvertOnly);
        // Kleinere Quelle: erst im kleinen Bild nach RGBA, dann hochskalieren.
        assert_eq!(sw_scale_plan(640, 480, 1280, 720), SwScalePlan::ConvertThenScale);
        // Größere Quelle: erst herunterskalieren (Y42B), dann konvertieren.
        assert_eq!(sw_scale_plan(1920, 1080, 1280, 720), SwScalePlan::ScaleThenConvert);
        // Gleiche Pixelzahl, andere Form: kein Herunterskalieren nötig.
        assert_eq!(sw_scale_plan(720, 1280, 1280, 720), SwScalePlan::ConvertThenScale);
    }

    #[test]
    fn names_and_ids_roundtrip() {
        for k in TransKind::ALL {
            assert_eq!(TransKind::from_name(k.name()), Some(k));
            assert_eq!(TransKind::from_u8(k.to_u8()), k);
        }
        assert_eq!(TransKind::from_name("nope"), None);
        assert_eq!(TransKind::from_u8(200), TransKind::Mix);
    }

    #[test]
    fn slide_and_push_directions() {
        assert_eq!(TransKind::Mix.direction(), None);
        assert_eq!(TransKind::VFade.direction(), None);
        assert_eq!(TransKind::FadeCut.direction(), None);
        assert_eq!(TransKind::CutFade.direction(), None);
        assert_eq!(TransKind::SlideR.direction(), Some((1, 0)));
        assert_eq!(TransKind::PushL.direction(), Some((-1, 0)));
        assert_eq!(TransKind::SlideD.direction(), Some((0, 1)));
        assert_eq!(TransKind::PushU.direction(), Some((0, -1)));
        assert!(TransKind::PushR.is_push() && !TransKind::SlideR.is_push());
    }
}

#[cfg(test)]
mod letterbox_tests {
    use super::*;
    use gstreamer_app as gst_app;

    /// Spaltenbereich [erste, letzte] der nicht-schwarzen Pixel in der
    /// Bildmitte (RGBA) sowie Zeilenbereich in der Bildmitte-Spalte.
    fn content_bounds(buf: &[u8], w: usize, h: usize) -> ((usize, usize), (usize, usize)) {
        let lit = |x: usize, y: usize| buf[(y * w + x) * 4] > 40;
        let row = h / 2;
        let col = w / 2;
        let xs: Vec<usize> = (0..w).filter(|&x| lit(x, row)).collect();
        let ys: Vec<usize> = (0..h).filter(|&y| lit(col, y)).collect();
        ((*xs.first().unwrap(), *xs.last().unwrap()), (*ys.first().unwrap(), *ys.last().unwrap()))
    }

    /// Quelle beliebiger Größe → Mixer-Zielformat: Seitenverhältnis bleibt,
    /// Bild sitzt ZENTRIERT (gleich breite Balken links/rechts bzw. oben/unten).
    fn run(sw: u32, sh: u32) -> ((usize, usize), (usize, usize)) {
        gst::init().expect("gst init");
        let (w, h) = (1280u32, 720u32);
        let pipeline = gst::Pipeline::new();
        let src = gst::ElementFactory::make("videotestsrc")
            .property("num-buffers", 30i32)
            .property_from_str("pattern", "white")
            .property("is-live", true)
            .build()
            .unwrap();
        let caps = gst::ElementFactory::make("capsfilter")
            .property(
                "caps",
                gst::Caps::builder("video/x-raw")
                    .field("format", "I420")
                    .field("width", sw as i32)
                    .field("height", sh as i32)
                    .field("framerate", gst::Fraction::new(25, 1))
                    .build(),
            )
            .build()
            .unwrap();
        let sink = gst::ElementFactory::make("appsink").property("sync", false).property("max-buffers", 1u32).property("drop", true).build().unwrap();
        pipeline.add_many([&src, &caps, &sink]).unwrap();
        src.link(&caps).unwrap();
        let (tail, _els) = build_normalized_branch_sw(&pipeline, &caps, "t", sw, sh, w, h, "RGBA", ReadFormat::V210).expect("branch");
        tail.link(&sink).unwrap();
        pipeline.set_state(gst::State::Playing).unwrap();
        let app: gst_app::AppSink = sink.dynamic_cast().unwrap();
        let mut last = None;
        for _ in 0..20 {
            if let Some(s) = app.try_pull_sample(gst::ClockTime::from_seconds(2)) {
                last = Some(s);
            } else {
                break;
            }
            if last.is_some() {
                break;
            }
        }
        let sample = last.expect("sample");
        let st = sample.caps().unwrap().structure(0).unwrap().to_owned();
        assert_eq!((st.get::<i32>("width").unwrap(), st.get::<i32>("height").unwrap()), (w as i32, h as i32));
        let buf = sample.buffer().unwrap().map_readable().unwrap();
        let r = content_bounds(buf.as_slice(), w as usize, h as usize);
        pipeline.set_state(gst::State::Null).unwrap();
        r
    }

    #[test]
    fn four_by_three_source_is_pillarboxed_and_centered() {
        let ((x0, x1), (y0, y1)) = run(640, 480);
        // 4:3 in 16:9 → 960×720 mittig: Balken je 160 px.
        assert!((x0 as i32 - 160).abs() <= 2, "linker Balken {x0}");
        assert!((1279 - x1 as i32 - 160).abs() <= 2, "rechter Balken {}", 1279 - x1);
        assert!(y0 <= 1 && y1 >= 718);
    }

    #[test]
    fn small_source_is_scaled_up_and_centered() {
        let ((x0, x1), (y0, y1)) = run(320, 240);
        assert!((x0 as i32 - 160).abs() <= 2 && (1279 - x1 as i32 - 160).abs() <= 2, "{x0} {x1}");
        assert!(y0 <= 1 && y1 >= 718);
    }

    #[test]
    fn large_source_is_scaled_down_and_centered() {
        // 1920×1200 (16:10) → 1152×720 mittig: Balken je 64 px.
        let ((x0, x1), (y0, y1)) = run(1920, 1200);
        assert!((x0 as i32 - 64).abs() <= 2 && (1279 - x1 as i32 - 64).abs() <= 2, "{x0} {x1}");
        assert!(y0 <= 1 && y1 >= 718);
    }

    #[test]
    fn wide_source_is_letterboxed_top_and_bottom_centered() {
        // 2.4:1-Quelle 1920×800 → 1280×533 mittig: Balken oben/unten je ~93 px.
        let ((x0, x1), (y0, y1)) = run(1920, 800);
        assert!(x0 <= 1 && x1 >= 1278);
        assert!((y0 as i32 - 93).abs() <= 3 && (719 - y1 as i32 - 93).abs() <= 3, "{y0} {y1}");
    }
}

#[cfg(test)]
mod pip_loop_tests {
    use super::*;

    fn input(sender: &str, flow: &str) -> DiscoveredInput {
        DiscoveredInput { sender_id: sender.into(), label: sender.into(), flow_id: flow.into(), device_id: String::new(), format: None }
    }

    fn config() -> Config {
        Config {
            domain: String::new(),
            flow_ids: vec!["f1".into(), "f2".into()],
            pst_flow_ids: Vec::new(),
            label: String::new(),
            width: 1280,
            height: 720,
            hwaccel: omp_mediaio::hwaccel::HwAccel::default(),
            stills: Arc::new(Mutex::new(HashMap::new())),
            pip_slots: 2,
            pip_2d_slots: 0,
        }
    }

    #[test]
    fn pst_source_resolves_to_the_preset_of_that_level() {
        let preset = vec![Some("a".to_string()), None];
        assert_eq!(pip_target(&Some("pst:1".into()), &preset), Some("a".to_string()));
        assert_eq!(pip_target(&Some("pst:2".into()), &preset), None);
        assert_eq!(pip_target(&Some("pst:9".into()), &preset), None);
        assert_eq!(pip_target(&Some("x".into()), &preset), Some("x".to_string()));
        assert_eq!(pip_target(&None, &preset), None);
    }

    #[test]
    fn own_level_output_is_a_loop_directly_and_via_another_level() {
        let inputs = vec![input("cam", "c"), input("pgm1", "f1"), input("pgm2", "f2")];
        let program = vec![None, None];
        let preset = vec![None, None];
        let pip: Vec<Vec<Option<String>>> = vec![vec![None, None], vec![None, None]];
        let cfg = config();
        // Ebene 1 zeigt den eigenen Ausgang: Schleife.
        assert!(feeds_level("pgm1", 0, &cfg, &inputs, &program, &preset, &pip, &mut HashSet::new()));
        // Kamera: keine Schleife.
        assert!(!feeds_level("cam", 0, &cfg, &inputs, &program, &preset, &pip, &mut HashSet::new()));
        // Ebene 2 zeigt andere Ebene (pgm2), die selbst nichts von Ebene 1 nutzt: erlaubt.
        assert!(!feeds_level("pgm2", 0, &cfg, &inputs, &program, &preset, &pip, &mut HashSet::new()));
        // Ebene 2 hat Ebene 1 als Programm: pgm2 -> pgm1 -> Schleife für Ebene 1.
        let program = vec![None, Some("pgm1".to_string())];
        assert!(feeds_level("pgm2", 0, &cfg, &inputs, &program, &preset, &pip, &mut HashSet::new()));
        // ... auch über die PIP-Quelle von Ebene 2 ("pst:1" mit Preset pgm1).
        let program = vec![None, None];
        let preset = vec![Some("pgm1".to_string()), None];
        let pip = vec![vec![None, None], vec![None, Some("pst:1".to_string())]]; // zweiter Slot von Ebene 2
        assert!(feeds_level("pgm2", 0, &cfg, &inputs, &program, &preset, &pip, &mut HashSet::new()));
    }
}

#[cfg(test)]
mod program_format_tests {
    use super::*;

    #[test]
    fn freeze_abgriff_wandelt_ayuv_korrekt_nach_rgba() {
        gst::init().expect("gst init");
        let (w, h) = (16u32, 8u32);
        // AYUV-Byte-Reihenfolge je Pixel: A, Y, U, V. Weiß (Y=235) und Schwarz (Y=16) im Videobereich, volles Alpha.
        let px = |y: u8| [255u8, y, 128, 128];
        let mut data = Vec::new();
        for row in 0..h {
            for _ in 0..w {
                data.extend_from_slice(&px(if row < h / 2 { 235 } else { 16 }));
            }
        }
        let rgba = convert_frame_to_rgba(&data, "AYUV", w, h).expect("Umwandlung");
        assert_eq!(rgba.len(), (w * h * 4) as usize);
        let top = &rgba[0..4];
        let bottom = &rgba[(w * (h - 1) * 4) as usize..(w * (h - 1) * 4 + 4) as usize];
        assert!(top[0] >= 250 && top[1] >= 250 && top[2] >= 250 && top[3] == 255, "oben weiß: {top:?}");
        assert!(bottom[0] <= 5 && bottom[1] <= 5 && bottom[2] <= 5 && bottom[3] == 255, "unten schwarz: {bottom:?}");
    }

    #[test]
    fn programmformat_ohne_gpu_ist_ayuv_und_keyer_bleibt_rgba() {
        gst::init().expect("gst init");
        // `HwAccel` ohne nutzbare GPU-Konvertierung (Standard in Tests) → AYUV; die RGBA-Caps des Keyers bleiben unberührt.
        assert_eq!(rgba_caps(64, 36).structure(0).unwrap().get::<&str>("format").unwrap(), "RGBA");
        assert_eq!(pixel_caps("AYUV", 64, 36).structure(0).unwrap().get::<&str>("format").unwrap(), "AYUV");
    }
}

#[cfg(test)]
mod fg_operator_tests {
    use super::*;

    fn operator_nick(pad: &gst::Pad) -> String {
        let v = pad.property_value("operator");
        let (_, e) = gst::glib::EnumValue::from_value(&v).expect("enum");
        e.nick().to_string()
    }

    #[test]
    fn programmebene_kopiert_bei_voller_deckkraft_und_blendet_beim_uebergang() {
        gst::init().expect("gst init");
        let comp = gst::ElementFactory::make("compositor").build().expect("compositor");
        let pad = comp.request_pad_simple("sink_0").expect("pad");
        pad.set_property("alpha", 1.0f64);
        attach_fg_operator(pad.upcast_ref());
        assert_eq!(operator_nick(&pad), "source");
        pad.set_property("alpha", 0.6f64);
        assert_eq!(operator_nick(&pad), "over", "Überblendung braucht normales Blenden");
        pad.set_property("alpha", 0.0f64);
        assert_eq!(operator_nick(&pad), "over");
        pad.set_property("alpha", 1.0f64);
        assert_eq!(operator_nick(&pad), "source", "wieder deckend → kopieren");
    }
}

#[cfg(test)]
mod stall_watch_tests {
    use super::*;

    #[test]
    fn detects_stall_backs_off_and_recovers() {
        let t = Instant::now();
        let at = |s: u64| t + Duration::from_secs(s);
        let mut w = StallWatch::default();
        assert!(!w.stalled(&[0], at(0)));
        assert!(!w.stalled(&[0], at(7)));
        assert!(w.stalled(&[0], at(8)), "nie ein Bild: nach der Grundwartezeit neu bauen");
        assert!(!w.stalled(&[0], at(9)));
        assert!(!w.stalled(&[0], at(24)), "zweiter Versuch wartet doppelt so lange");
        assert!(w.stalled(&[0], at(25)));
        assert!(!w.stalled(&[300], at(26)));
        assert!(!w.stalled(&[600], at(60)));
        assert_eq!(w.retries, 0);
        assert!(w.stalled(&[600], at(68)), "Stillstand im laufenden Betrieb");
    }

    #[test]
    fn one_stalled_level_is_enough() {
        let t = Instant::now();
        let mut w = StallWatch::default();
        assert!(!w.stalled(&[1, 1], t));
        assert!(w.stalled(&[500, 1], t + STALL_LIMIT));
    }
}
