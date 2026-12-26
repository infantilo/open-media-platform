//! MXL-Zero-Copy-Transport (`UMSETZUNG.md` C4).
//!
//! Es gibt **kein** `mxlsink`/`mxlsrc`-GStreamer-Element (siehe
//! `docs/decisions.md`, 2026-07-09 "MXL-GStreamer-Integration
//! richtiggestellt") — MXL v1.0.1 liefert dafür die Crates `mxl`/`mxl-sys`
//! (`third_party/mxl/rust/mxl`, per `deploy/dev/install-mxl.sh` geklont),
//! die einen sicheren Wrapper um die C-API bieten (`FlowWriter`/
//! `FlowReader`, `GrainWriter`/`GrainReader`). Diese Datei baut die dafür
//! nötige `appsink`/`appsrc`-Brücke selbst, nach dem Muster aus
//! `tools/mxl-gst/testsrc.cpp` (Schreiben) bzw. `sink.cpp` (Lesen) im
//! MXL-Repo, aber bewusst vereinfacht (siehe Kommentare unten).
//!
//! `libmxl.so` wird zur Laufzeit per `dlopen` geladen (`libloading`,
//! Funktion [`mxl::load_api`]) — muss über `LD_LIBRARY_PATH` auffindbar
//! sein (`deploy/dev/mxl.env`).

use crate::mxlsamples::{ReadBlock, WriteBlock};
use std::sync::{Arc, Mutex};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::thread;
use std::time::Duration;

/// Nach so langer Zeit ohne gelesenes Grain/Sample wird ein Reader neu geöffnet (s. read_loop).
const STALE_READER_AFTER: Duration = Duration::from_secs(3);
/// Ab dieser Lücke gilt ein Videofluss als unterbrochen (s. read_loop).
const PAUSE_AFTER: Duration = Duration::from_millis(100);

/// Wartezeit eines blockierenden Lesens (Futex im Kernel): kehrt SOFORT zurück, sobald der Schreiber das Grain committet
/// hat; die 100 ms sind nur die Obergrenze, nach der die Schleife ihre Stopp-/Wächter-Bedingungen prüft.
const READ_WAIT: Duration = Duration::from_millis(100);

/// Lesemodus der MXL-Leseschleifen. Standard: **blockierend** (`get_complete_grain`/`get_samples` mit Timeout) — der
/// Lese-Thread schläft im Kernel, bis das nächste Grain da ist, statt alle 5 ms nachzusehen (gemessen am Viewer: 172
/// Aufwachen/s und 5 % eines Kerns allein für die Abfrage; docs/decisions.md 2026-11-18). Grund für das frühere Abfragen war der
/// "MXL-Read-Livelock" (2026-07-17), mit MXL 1.1.0 GA nicht mehr reproduzierbar (8 Leser, Dauer-Öffnen/Schließen).
/// `OMP_MXL_READ_MODE=poll` schaltet auf das alte Abfragen zurück (Rückfallebene, falls ein Aufbau Probleme macht).
fn blocking_reads() -> bool {
    static MODE: std::sync::OnceLock<bool> = std::sync::OnceLock::new();
    *MODE.get_or_init(|| std::env::var("OMP_MXL_READ_MODE").map(|v| v != "poll").unwrap_or(true))
}

use gst::prelude::*;
use gstreamer as gst;
use gstreamer_app as gst_app;

use crate::framerate::{self, RateMode};
use crate::Output;

/// Referenz-Caps-Name für `GstReferenceTimestampMeta` (ARCHITECTURE.md
/// §15 Punkt 4, nachgezogen 2026-07-12 per Fable-Konsultation): markiert
/// eine an einem MXL-Lesepfad angehängte Ursprungs-Zeitangabe als
/// "MXL-TAI", damit ein Schreibpfad sie eindeutig von anderen
/// Referenz-Zeitstempeln unterscheiden kann, die dieselbe Pipeline aus
/// anderen Gründen tragen könnte. Video und Audio teilen sich denselben
/// Namen — die Meta selbst trägt keine Formatinformation, die ist über
/// den jeweiligen Flow/Node ohnehin bekannt.
pub const TAI_REFERENCE_CAPS_NAME: &str = "timestamp/x-mxl-tai";

pub fn tai_reference_caps() -> gst::Caps {
    gst::Caps::new_empty_simple(TAI_REFERENCE_CAPS_NAME)
}

/// Geladene MXL-API + geöffnete Instanz für eine Domain (Shared-Memory-
/// Verzeichnis). Ein `MxlContext` pro Prozess reicht — Reader und Writer
/// für beliebig viele Flows teilen sich dieselbe Instanz (z. B.
/// `omp-switcher`, `UMSETZUNG.md` C7: N `MxlVideoInput` + 1
/// `MxlVideoOutput` in einem Prozess).
pub struct MxlContext {
    instance: mxl::MxlInstance,
    domain: String,
    /// MXL-v1.1-Flow-Synchronization-Group (Kapitel 30, Spike): nur mit
    /// `OMP_MXL_SYNCGROUP=1`. Alle über diesen Kontext gelesenen Flows
    /// werden zu einer Gruppe; die Lese-Threads geben ein Grain/Batch erst
    /// frei, wenn ALLE Flows der Gruppe Daten zum selben TAI-Zeitpunkt
    /// haben (nicht blockierend, fail-open nach `SYNC_GATE_MAX_WAIT`).
    sync_group: Option<Arc<mxl::SyncGroup>>,
    /// Gemeinsame Anzeige-Latenz der Leser (s. [`SharedLatency`]) — `None` = je Leser eigene Latenz.
    shared_latency: Option<Arc<SharedLatency>>,
    /// S. [`Self::steady`].
    steady: bool,
}

/// Längstes Warten eines Lesers auf die übrigen Flows der Gruppe, danach
/// wird trotzdem gelesen (ein toter/fehlender Flow darf keinen anderen
/// einfrieren).
const SYNC_GATE_MAX_WAIT: Duration = Duration::from_millis(40);

/// Zustand des Lese-Tors je Leser-Thread.
#[derive(Default)]
struct GateState {
    /// Diagnose-Zähler, von außen lesbar (s. [`GateStats`]).
    stats: Arc<GateStats>,
    /// Sicherung: nach einer Zeitüberschreitung (ein Flow der Gruppe liefert
    /// nicht) das Tor für `SYNC_GATE_PAUSE` aussetzen — sonst würde jeder
    /// andere Leser je Lesevorgang 40 ms warten und verhungern (Audio-
    /// Batches à 10 ms!).
    off_until: Option<std::time::Instant>,
}

/// Latenzausgleich eines Workflows (Kap. 129), nur wenn der Orchestrator ihn für diesen Node eingeschaltet hat
/// (`OMP_SYNC_ALIGN=1`): **alle** Leser des Prozesses, auch über mehrere Kontexte hinweg (ST-2110-Ausgang), bekommen dieselbe
/// Latenz. Damit verlassen Bild und Ton jeden Node mit demselben Abstand zum Ursprung.
pub fn sync_align_enabled() -> bool {
    std::env::var("OMP_SYNC_ALIGN").is_ok_and(|v| v == "1")
}

/// Feste Untergrenze der Leselatenz am Ende der Kette (`OMP_SYNC_OUTPUT_MS`, 0 = keine).
fn sync_output_floor_ns() -> u64 {
    static FLOOR: std::sync::OnceLock<u64> = std::sync::OnceLock::new();
    *FLOOR.get_or_init(|| std::env::var("OMP_SYNC_OUTPUT_MS").ok().and_then(|v| v.parse::<u64>().ok()).filter(|v| *v <= 1_000).unwrap_or(0) * 1_000_000)
}

/// Gemeinsame Anzeige-Latenz aller Leser EINES Kontexts (Lip-Sync, Kapitel 30).
///
/// **Befund (2026-10-05, echte Marker-Messung `examples/av_marker_probe`):** jeder
/// Leser hatte seine eigene adaptive Latenz in GANZEN PERIODEN SEINES Flows
/// (Video 40 ms, Audio 10 ms). Der Video-Leser kam wegen seines schwereren
/// Quellpfads auf z. B. 3 Perioden = 120 ms, der Audio-Leser auf 2 Perioden =
/// 20 ms — der PTS `TAI(Etikett) + L` verschob Ton und Bild um die Differenz
/// (40–100 ms) gegeneinander, obwohl die Quelle korrekt etikettiert hatte.
/// Mit gemeinsamer Latenz bekommen alle Leser eines Kontexts `max` ihrer
/// Einzel-Latenzen: die Etiketten-Differenz bleibt exakt erhalten.
#[derive(Default)]
pub struct SharedLatency {
    slots: Mutex<std::collections::HashMap<u64, (u64, std::time::Instant)>>,
    next_id: AtomicU64,
    /// Zeitpunkt der ersten Anmeldung — Grundlage des Anlauf-Fensters (s. [`SHARED_LATENCY_SETTLE`]).
    first_register: Mutex<Option<std::time::Instant>>,
}

/// Anlauf-Fenster: so lange nach der ersten Anmeldung geben die Leser noch KEIN Bild/keinen
/// Block aus, damit alle Leser ihre Anfangs-Latenz melden können und von Anfang an dieselbe
/// (größte) Latenz verwenden. Vorher sprang die Latenz des zuerst startenden Lesers
/// beim Eintreffen der anderen um bis zu 100 ms → 50–60 ms Tonlücke am Anfang jeder Aufnahme.
const SHARED_LATENCY_SETTLE: Duration = Duration::from_millis(250);

/// Slots, die länger nicht aktualisiert wurden (Leser ohne Daten), zählen nicht mit —
/// ein toter Eingang soll die Latenz der anderen nicht dauerhaft hochhalten.
const SHARED_LATENCY_STALE: Duration = Duration::from_secs(3);

impl SharedLatency {
    pub fn register(self: &Arc<Self>) -> LatencyMember {
        self.first_register.lock().unwrap_or_else(|p| p.into_inner()).get_or_insert_with(std::time::Instant::now);
        LatencyMember { domain: self.clone(), id: self.next_id.fetch_add(1, Ordering::Relaxed) }
    }
}

pub struct LatencyMember {
    domain: Arc<SharedLatency>,
    id: u64,
}

impl LatencyMember {
    /// `true`, sobald das Anlauf-Fenster seit der ersten Anmeldung vorbei ist.
    pub fn settled(&self) -> bool {
        self.domain.first_register.lock().unwrap_or_else(|p| p.into_inner()).is_none_or(|t| t.elapsed() >= SHARED_LATENCY_SETTLE)
    }

    /// Meldet die eigene Latenz und liefert die wirksame (Maximum aller frischen Slots).
    pub fn update(&self, own_ns: u64) -> u64 {
        let now = std::time::Instant::now();
        let mut g = self.domain.slots.lock().unwrap_or_else(|p| p.into_inner());
        g.insert(self.id, (own_ns, now));
        g.retain(|_, (_, t)| now.duration_since(*t) < SHARED_LATENCY_STALE);
        g.values().map(|(l, _)| *l).max().unwrap_or(own_ns)
    }
}

impl Drop for LatencyMember {
    fn drop(&mut self) {
        self.domain.slots.lock().unwrap_or_else(|p| p.into_inner()).remove(&self.id);
    }
}

/// Von außen lesbare Zähler des Lese-Tors eines Eingangs
/// (`MxlVideoInput::gate_stats`/`MxlAudioInput::gate_stats`) — damit ein Node
/// zeigen kann, OB die Synchronization-Group aktiv ist und wie oft sie wartet.
#[derive(Default)]
pub struct GateStats {
    /// Reader ist Mitglied einer Gruppe (Tor aktiv).
    pub member: AtomicBool,
    /// Tor hat wirklich gewartet (>0,5 ms).
    pub waited: AtomicU64,
    /// Zeitüberschreitungen (fail-open, danach Pause).
    pub timeouts: AtomicU64,
    /// Leselatenz: so viel später als sein Zeitstempel läuft ein Bild/Block durch die Pipeline (ns, 0 = noch nichts gelesen).
    pub latency_ns: AtomicU64,
    /// Mindest-Leselatenz (ns), vom Node im Betrieb einstellbar; 0 = keine Vorgabe. Mit einer gemeinsamen Vorgabe liegen alle
    /// Eingänge gleich spät — Voraussetzung für einen festen Bild/Ton-Bezug (Kap. 127).
    pub min_ns: AtomicU64,
    /// `min_ns` ist der feste Wert statt der Untergrenze (Kap. 129).
    pub fixed: AtomicBool,
    /// Latenz, die der Eingang braucht (ns); über `min_ns` = er kommt für die Vorgabe zu spät.
    pub need_ns: AtomicU64,
    /// Um so viel ist das Etikett der Quelle zu spät (ns), z. B. Rückweg eines externen Effektgeräts; wird abgezogen.
    pub offset_ns: AtomicU64,
    /// Der Eingang wird gerade nicht gezeigt bzw. nicht gehört: die Latenz darf zügig sinken.
    pub idle: AtomicBool,
}

impl GateStats {
    /// Kurztext fürs Panel, z. B. `aktiv, 31 Waits, 0 Timeouts` bzw. `aus`.
    pub fn summary(&self) -> String {
        if self.member.load(Ordering::Relaxed) {
            format!("aktiv, {} Waits, {} Timeouts", self.waited.load(Ordering::Relaxed), self.timeouts.load(Ordering::Relaxed))
        } else {
            "aus".to_string()
        }
    }
}

const SYNC_GATE_PAUSE: Duration = Duration::from_secs(2);

/// Nicht blockierende Torprüfung (kehrt zurück, sobald gelesen werden darf). Wartet
/// in 2-ms-Schritten (Timeout 0 → kein Futex-Wait, s. `Sync.cpp`; die
/// Futex-Hänger der blockierenden Lesepfade betreffen genau das nicht)
/// maximal [`SYNC_GATE_MAX_WAIT`], danach fail-open + Pause (s. [`GateState`]).
fn sync_gate(context: &MxlContext, group: &mxl::SyncGroup, rate: &mxl_sys::Rational, index: u64, running: &AtomicBool, st: &mut GateState) {
    if st.off_until.is_some_and(|t| std::time::Instant::now() < t) {
        return;
    }
    let Ok(ts) = context.instance.index_to_timestamp(index, rate) else { return };
    let started = std::time::Instant::now();
    while running.load(Ordering::Relaxed) {
        match group.wait_for_data_at(ts, 0) {
            Ok(true) => break,
            Ok(false) if started.elapsed() < SYNC_GATE_MAX_WAIT => thread::sleep(Duration::from_millis(2)),
            Ok(false) => {
                st.stats.timeouts.fetch_add(1, Ordering::Relaxed);
                st.off_until = Some(std::time::Instant::now() + SYNC_GATE_PAUSE);
                break;
            }
            Err(_) => break,
        }
    }
    if started.elapsed() > Duration::from_micros(500) {
        st.stats.waited.fetch_add(1, Ordering::Relaxed);
    }
}

/// Strikte Ursprungs-Etiketten für Video-Ausgänge (Standard AN; `OMP_MXL_STRICT_ORIGIN=0`
/// = früheres Ratschen-Verhalten, s. `compute_write_index`).
fn strict_origin_labels() -> bool {
    std::env::var("OMP_MXL_STRICT_ORIGIN").map_or(true, |v| v != "0")
}

/// Grain, das der Schreiber nie befüllt hat (Index übersprungen): Nutzdaten stammen von früher.
pub fn grain_invalid(flags: u32) -> bool {
    flags & mxl_sys::MXL_GRAIN_FLAG_INVALID != 0
}

pub fn sync_group_enabled() -> bool {
    std::env::var("OMP_MXL_SYNCGROUP").is_ok_and(|v| v == "1")
}

impl MxlContext {
    /// Lädt `libmxl.so` (Name reicht, sofern über `LD_LIBRARY_PATH`
    /// auffindbar — kein fest einprogrammierter Pfad, damit der Build-
    /// Preset des jeweiligen `install-mxl.sh`-Laufs egal ist) und
    /// öffnet/erstellt die Instanz für `domain`.
    pub fn new(domain: &str) -> Result<Self, String> {
        Self::build(domain, sync_group_enabled(), std::env::var("OMP_MXL_SHARED_LATENCY").is_ok_and(|v| v == "1"))
    }

    /// Für Nodes, die zusammengehörige Video- UND Audio-Flows lesen (channel-
    /// player, Recorder, Monitor, DeckLink-Ausgang): wie [`Self::new`], aber mit
    /// **gemeinsamer Anzeige-Latenz** aller Leser ([`SharedLatency`]) als Standard,
    /// damit die Quell-Etiketten bei der Wiedergabe-Zeit exakt erhalten bleiben.
    /// Abschaltbar mit `OMP_MXL_SHARED_LATENCY=0`.
    pub fn new_av_aligned(domain: &str) -> Result<Self, String> {
        Self::build(domain, sync_group_enabled(), std::env::var("OMP_MXL_SHARED_LATENCY").map_or(true, |v| v != "0"))
    }

    /// Für Nodes, deren Kontext genau die zusammengehörigen Flows liest
    /// (Recorder, channel-player, Monitor, DeckLink-Ausgang). **Seit der
    /// Live-Messung 2026-10-05 wie [`Self::new`]: Gruppe nur mit
    /// `OMP_MXL_SYNCGROUP=1`** — die Gruppe verbesserte die A/V-Lage im
    /// Gesamtstack nicht, in 3 von 5 Läufen verschlechterte sie sie
    /// (`docs/decisions.md`). Der Aufruf bleibt, damit ein späteres
    /// Wiedereinschalten pro Node nur diese Funktion berührt.
    pub fn new_synced(domain: &str) -> Result<Self, String> {
        Self::new_av_aligned(domain)
    }

    fn build(domain: &str, sync: bool, shared_latency: bool) -> Result<Self, String> {
        let api = mxl::load_api("libmxl.so").map_err(|e| format!("libmxl.so laden: {e}"))?;
        let instance =
            mxl::MxlInstance::new(api, domain, "").map_err(|e| format!("MXL-Instanz: {e}"))?;
        let sync_group = if sync {
            Some(instance.create_sync_group().map_err(|e| format!("Sync-Group: {e}"))?)
        } else {
            None
        };
        static PROCESS: std::sync::OnceLock<Arc<SharedLatency>> = std::sync::OnceLock::new();
        let shared_latency = if sync_align_enabled() {
            Some(PROCESS.get_or_init(Default::default).clone())
        } else {
            shared_latency.then(|| Arc::new(SharedLatency::default()))
        };
        Ok(MxlContext { instance, domain: domain.to_string(), sync_group, shared_latency, steady: false })
    }

    /// Für Ton auf Sendung: jede Änderung der Leselatenz ist ein Sprung im Zeitstempel und damit ein Knackser. Die Latenz beginnt mit
    /// [`crate::timebase::STEADY_RESERVE_NS`] Reserve und sinkt im Betrieb nicht mehr.
    pub fn steady(mut self) -> Self {
        self.steady = true;
        self
    }

    /// Neue, leere Synchronization-Group dieser Instanz (für
    /// [`MxlVideoInput::new_unsynced_in_group`]). `None`, solange
    /// `OMP_MXL_SYNCGROUP=1` nicht gesetzt ist (Standard AUS).
    pub fn create_sync_group(&self) -> Option<Arc<mxl::SyncGroup>> {
        if !sync_group_enabled() {
            return None;
        }
        self.instance.create_sync_group().ok()
    }

    /// Aktuelle MXL-Zeit in Nanosekunden — **dieselbe Epoche**, aus der
    /// auch die an Lesepfad-Puffern haengende [`tai_reference_caps`]-Meta
    /// stammt (beides geht auf `mxlGetTime()`/`mxlIndexToTimestamp()` in
    /// `third_party/mxl/lib/include/mxl/time.h` zurueck). Genau deshalb
    /// ist `now_ns() - <Grain-TAI>` eine echte Messung des Grain-Alters
    /// am Tap und keine Schaetzung ueber die lokale Systemuhr, deren
    /// Epoche (UTC statt TAI) um die Schaltsekunden-Differenz daneben
    /// laege. Genutzt von `omp-scope`s Transport-Latenz-/Lipsync-Messung
    /// (`nodes/omp-scope/src/timing.rs`).
    pub fn now_ns(&self) -> u64 {
        self.instance.get_time()
    }

    pub(crate) fn domain(&self) -> &str {
        &self.domain
    }

    /// Die zugrunde liegende MXL-Instanz (für Messwerkzeuge, die Samples direkt lesen, z. B. `omp-segue-player/examples/onset_probe.rs`).
    pub fn instance(&self) -> &mxl::MxlInstance {
        &self.instance
    }

    /// MXL-Zeit (TAI, ns) des Beginns von Grain-/Sample-Index `index` bei der Rate `num/den`
    /// (Kapitel 39: Ausgabetakt, der exakt auf dem MXL-Raster liegt). `None` bei ungültiger Rate.
    pub fn index_to_ns(&self, index: u64, num: u32, den: u32) -> Option<u64> {
        self.instance
            .index_to_timestamp(index, &mxl_sys::Rational { numerator: num as i64, denominator: den as i64 })
            .ok()
    }

    /// Gegenstück zu [`Self::index_to_ns`]: Index, in dem die MXL-Zeit `ns` liegt.
    pub fn ns_to_index(&self, ns: u64, num: u32, den: u32) -> Option<u64> {
        self.instance
            .timestamp_to_index(ns, &mxl_sys::Rational { numerator: num as i64, denominator: den as i64 })
            .ok()
    }

    /// Roh-JSON der `flow_def` eines Flows, wie der SCHREIBER sie in der
    /// Domain deklariert hat (`mxlGetFlowDef`). Bisher nur intern von
    /// [`MxlVideoInput::new`]/[`MxlAudioInput::new`] genutzt, um Caps
    /// aufzubauen; oeffentlich, damit ein Messgeraet dieselben Angaben
    /// auch ANZEIGEN kann, ohne sie aus verhandelten GStreamer-Caps
    /// zurueckzurechnen (die durch die eigene Konvertierungskette
    /// veraendert sein koennen — s. `omp-scope`s `videoWidth`-Bugfund,
    /// docs/decisions.md Nachtrag 225).
    pub fn flow_def(&self, flow_id: &str) -> Result<String, String> {
        self.instance
            .get_flow_def(flow_id)
            .map_err(|e| format!("get_flow_def({flow_id}): {e}"))
    }
}

pub fn video_flow_def(
    flow_id: &str,
    label: &str,
    width: u32,
    height: u32,
    grain_rate_numerator: u32,
    grain_rate_denominator: u32,
    interlaced_tff: bool,
) -> String {
    // Format/Layout 1:1 nach third_party/mxl/lib/tests/data/v210_flow.json
    // (offizielles Beispiel des MXL-Projekts) — Y in voller Breite, Cb/Cr
    // in halber Breite (4:2:2), 10 bit, wie von GStreamers `v210`-Caps
    // erzeugt. Kein eigenes Rätselraten über MXLs Flow-JSON-Schema: gleiche
    // Struktur wie das mitgelieferte Beispiel, nur Werte ausgetauscht.
    serde_json::json!({
        "id": flow_id,
        "label": label,
        "description": format!("OpenMediaPlatform: {label}"),
        "tags": {
            // Pflichtfeld, Format "<group-name>:<role-in-group>" (siehe
            // FlowParser.cpp-Fehlermeldung). Laut mxlCreateFlowWriter-Doku
            // ist der Gruppenname der Name der Media-Function-Instanz, damit
            // Video/Audio/ANC desselben Nodes eine Gruppe bilden (`group.rs`);
            // ohne Instanznamen (Werkzeuge/Tests) die Flow-ID wie bisher.
            "urn:x-nmos:tag:grouphint/v1.0": [crate::group::tag_value("Video", flow_id)],
        },
        "format": "urn:x-nmos:format:video",
        "parents": [],
        "media_type": "video/v210",
        "grain_rate": {
            "numerator": grain_rate_numerator,
            "denominator": grain_rate_denominator,
        },
        "frame_width": width,
        "frame_height": height,
        "interlace_mode": if interlaced_tff { "interlaced_tff" } else { "progressive" },
        // IS-04 v1.3: colorspace + transfer_characteristic (SDR/HLG/PQ), Prozessvorgabe OMP_COLORIMETRY
        "colorspace": crate::colorimetry::Colorimetry::process_default().colorspace,
        "transfer_characteristic": crate::colorimetry::Colorimetry::process_default().transfer,
        "components": [
            {"name": "Y", "width": width, "height": height, "bit_depth": 10},
            {"name": "Cb", "width": width / 2, "height": height, "bit_depth": 10},
            {"name": "Cr", "width": width / 2, "height": height, "bit_depth": 10},
        ],
    })
    .to_string()
}

/// Zeitbasis-Schalter (docs/decisions.md Nachtrag 271): `true` (Default)
/// = Medienzeit aus dem Grain-Index (Lesen) bzw. aus dem PTS (Schreiben),
/// s. `crate::timebase`. `OMP_MXL_TIMEBASE=arrival` stellt das frühere
/// Ankunftszeit-Verhalten (`do-timestamp`/Wallclock-beim-Abholen) wieder
/// her — für A/B-Messungen und als Notfall-Rückweg, ohne Neubau.
pub fn index_timebase_enabled() -> bool {
    static ENABLED: std::sync::OnceLock<bool> = std::sync::OnceLock::new();
    *ENABLED.get_or_init(|| std::env::var("OMP_MXL_TIMEBASE").map(|v| v != "arrival").unwrap_or(true))
}

fn video_caps(
    width: u32,
    height: u32,
    framerate_numerator: u32,
    framerate_denominator: u32,
) -> gst::Caps {
    gst::Caps::builder("video/x-raw")
        .field("format", "v210")
        .field("width", width as i32)
        .field("height", height as i32)
        .field(
            "framerate",
            gst::Fraction::new(framerate_numerator as i32, framerate_denominator as i32),
        )
        .build()
}

/// MXL-Video-Ausgang: `videoconvert ! videoscale ! videorate !
/// capsfilter(v210, fix WxH@fps) ! valve ! appsink`, dahinter ein Thread,
/// der Samples zieht und als Grains in den Flow schreibt.
///
/// **Index-Herkunft (s. `compute_write_index`, D8 Teil 3):** trägt ein
/// durchgereichter Puffer eine TAI-Ursprungszeit (`ReferenceTimestampMeta`
/// eines vorgelagerten MXL-Lesepfads), wird DIESE in einen Index
/// umgerechnet; sonst wird bei JEDEM Sample frisch gegen
/// `get_current_index()` gerechnet — **kein** einmaliger Anker mit
/// nachfolgendem freiem Hochzählen. Dieser Kommentar behauptete das bis
/// 2026-09-18 fälschlich noch (Stand vor dem D8-Teil-3-Refactor vom
/// 2026-08-03, nie nachgezogen) — genau dieser veraltete Text wurde in
/// docs/decisions.md Nachtrag 226 als Erklärung für den dort gemessenen
/// „~4 Bilder voraus"-Befund zitiert, obwohl der Code zu diesem Zeitpunkt
/// bereits selbstkorrigierend war. Ein gezielter Isolationstest
/// (`videotestsrc` direkt in `MxlVideoOutput`, mit temporärer
/// Instrumentierung "deklarierter TAI-Index minus `MxlContext::now_ns()`")
/// zeigt für den ursprungslosen Fall nur ein Rauschen von wenigen ms, kein
/// konstanter oder wachsender Versatz — die tatsächliche Ursache des
/// Nachtrag-226-Befunds liegt also nicht (mehr) hier; `MxlAudioOutput`
/// hatte dagegen bis 2026-09-18 tatsächlich den beschriebenen
/// Freilauf-Bug (s. dortige Doku in `write_audio_loop`), das erklärt die
/// dort gemessene wachsende Audio-Drift.
///
/// **Nachtrag (2026-09-18, docs/decisions.md Nachtrag 237):** live gegen
/// einen echten `omp-source` mit `omp-scope`/`mxl-info` nachgemessen —
/// der Video-Befund reproduzierte sich doch, nur nicht als fester
/// Startwert, sondern als langsames Kriechen (ein frischer Schreiber
/// begann im Takt und driftete über ~90s auf −2 Grains). Ursache war der
/// Monotonie-Schutz in `compute_write_index` selbst: er kann den
/// Ratschen-Boden nur vorwärts schieben (jeder Scheduling-Stocker
/// verschiebt ihn ein Stück vor die Wallclock), aber nie wieder
/// zurückfallen lassen. Gefixt über `MAX_RATCHET_AHEAD_STEPS` (s. dort)
/// — derselbe Mechanismus wie `MxlAudioOutput`s Freilauf-Bug, nur
/// milder, weil hier ohnehin jeder Aufruf frisch gegen die Wallclock
/// rechnet.
/// Rückruf nach jedem geschriebenen Videobild: (Grain-Index, PTS des Bildes).
pub type FrameHook = Box<dyn Fn(u64, Option<gst::ClockTime>) + Send>;

/// Ergänzt Farbmetrik und Farblage, die ohne Angabe für Format und Größe gelten (HD: BT.709, SD: BT.601). Fehlen sie, hält der
/// `compositor` ein gleichartiges Bild für abweichend und wandelt es in jedem Takt um — oder ein Bild in fremder Farbmetrik
/// geht ungewandelt durch.
pub fn name_colors(caps: &mut gst::Caps) -> Result<(), String> {
    let info = gstreamer_video::VideoInfo::from_caps(caps).map_err(|e| format!("Caps: {e}"))?;
    let caps = caps.make_mut();
    caps.set("colorimetry", info.colorimetry().to_string());
    // Ohne Farbebenen (GRAY8) gibt es keine Farblage; `to_str()` liefe dort auf einen Nullzeiger.
    if !info.chroma_site().is_empty() {
        caps.set("chroma-site", info.chroma_site().to_str());
    }
    Ok(())
}

/// Weg vom Eingangsformat nach v210 im [`MxlVideoOutput`].
#[derive(Clone, Copy, PartialEq, Eq)]
enum Hop {
    /// Ein `videoconvert`.
    None,
    /// RGBA → Y42B → v210.
    Y42b,
    /// AYUV bis zum Schreib-Thread, der direkt in das Grain wandelt.
    Ayuv,
}

pub struct MxlVideoOutput {
    videorate: gst::Element,
    frame_hook: Arc<Mutex<Option<FrameHook>>>,
    valve: gst::Element,
    /// Gesetzt von [`MxlVideoOutput::gate_on_consumers`], solange geparkt.
    gate_parked: Arc<AtomicBool>,
    running: Arc<AtomicBool>,
    flowed: Arc<AtomicBool>,
    // heartbeat (Bug-Klasse 2026-08-07, docs/decisions.md Nachtrag 123:
    // omp-viewers audio_meters-Reader-Thread starb still, ohne Panic,
    // nach einem gedroppten Guard — der Prozess lief weiter, health blieb
    // "ok"): anders als `flowed` (bleibt für immer `true`, sobald einmal
    // etwas floss) zählt `heartbeat` JEDEN Schleifendurchlauf von
    // `write_loop`, unabhängig davon, ob dabei tatsächlich Daten
    // geschrieben wurden. Ein Aufrufer (`omp-node-sdk::liveness::
    // LivenessMonitor`) erkennt einen still gestorbenen Thread daran,
    // dass sich der Zähler zwischen zwei Health-Ticks nicht mehr bewegt
    // — `flowed` allein hätte den Bug NICHT erkannt, da es sticky ist.
    heartbeat: Arc<AtomicU64>,
}

impl MxlVideoOutput {
    /// Unverändertes Verhalten aller bisherigen Aufrufer (`sync=false`,
    /// `async=false` — s. `new_impl`-Dokumentation für den K5-Teil-1-
    /// Deadlock-Fund, den `async=false` dort verhindert).
    #[allow(clippy::too_many_arguments)]
    pub fn new(
        pipeline: &gst::Pipeline,
        upstream: &gst::Element,
        context: Arc<MxlContext>,
        flow_id: &str,
        label: &str,
        width: u32,
        height: u32,
        framerate_numerator: u32,
        framerate_denominator: u32,
        output_delay: Arc<AtomicU64>,
    ) -> Result<Self, String> {
        Self::new_impl(
            pipeline,
            upstream,
            context,
            flow_id,
            label,
            width,
            height,
            framerate_numerator,
            framerate_denominator,
            output_delay,
            false,
            Hop::None,
            RateMode::Videorate,
            false,
        )
    }

    /// Für Quellen, die selbst exakt in der Zielrate takten (`omp-source`s `videotestsrc`): jedes Bild geht sofort
    /// weiter. Sonst hält `videorate` ein Bild, bis das nächste da ist (gemessen 2026-12-10 bei 25 fps: rund 54 ms).
    /// Preis: Lücken werden nicht mehr mit Wiederholungen gefüllt. Vor dem Start der Pipeline aufrufen.
    pub fn forward_immediately(&self) {
        self.videorate.set_property("drop-only", true);
    }

    /// Wie [`Self::new`] für Halbbild-Quellen (z. B. 1080i50 einer Capture-Karte): Flow-Definition
    /// `interlace_mode: interlaced_tff`; der Grain bleibt das ganze Bild (Zeilen beider Halbbilder verschränkt).
    /// Bottom Field First wird bewusst nicht angeboten (SDI-Normen 1080i sind TFF).
    #[allow(clippy::too_many_arguments)]
    pub fn new_interlaced_tff(
        pipeline: &gst::Pipeline,
        upstream: &gst::Element,
        context: Arc<MxlContext>,
        flow_id: &str,
        label: &str,
        width: u32,
        height: u32,
        framerate_numerator: u32,
        framerate_denominator: u32,
        output_delay: Arc<AtomicU64>,
    ) -> Result<Self, String> {
        Self::new_impl(
            pipeline, upstream, context, flow_id, label, width, height, framerate_numerator, framerate_denominator,
            output_delay, false, Hop::None, RateMode::Videorate, true,
        )
    }

    /// Wie [`Self::new`], aber für einen Aufrufer, dessen `upstream` RGBA
    /// liefert (z. B. der Compositor von `omp-video-mixer-me`): die
    /// Konvertierung nach v210 läuft über einen Zwischenschritt Y42B
    /// (RGBA → Y42B → v210 ≈ 4,3 ms statt 7,1 ms CPU je 720p-Bild; gemessen
    /// 2026-10-02 mit `gst-launch`). Bewusst NICHT der Standard von
    /// [`Self::new`]: liefert `upstream` bereits ein YUV-Format, wäre der
    /// Umweg über Y42B eine zusätzliche, unnötige Konvertierung.
    #[allow(clippy::too_many_arguments)]
    pub fn new_from_rgba(
        pipeline: &gst::Pipeline,
        upstream: &gst::Element,
        context: Arc<MxlContext>,
        flow_id: &str,
        label: &str,
        width: u32,
        height: u32,
        framerate_numerator: u32,
        framerate_denominator: u32,
        output_delay: Arc<AtomicU64>,
    ) -> Result<Self, String> {
        Self::new_impl(
            pipeline,
            upstream,
            context,
            flow_id,
            label,
            width,
            height,
            framerate_numerator,
            framerate_denominator,
            output_delay,
            false,
            Hop::Y42b,
            RateMode::Videorate,
            false,
        )
    }

    /// Echtzeit-getaktete Variante (Nachtrag 160, 2026-08-21):
    /// `sync=true` statt `sync=false` am Appsink, für Aufrufer, deren
    /// vorgelagerte Kette (anders als z. B. `omp-source`s selbstgetaktete
    /// `videotestsrc`) NICHT von sich aus in Echtzeit produziert — aktuell
    /// nur `omp-mxf-player` (Datei-Decode läuft sonst unkontrolliert
    /// schneller als Echtzeit durch die Pipeline, s. docs/decisions.md
    /// Nachtrag 153/156/160). Setzt voraus, dass der Aufrufer den
    /// vorgelagerten Zweig VOR dem Aufruf per explizitem, bestätigtem
    /// PAUSED-Preroll vorbereitet (s. Nachtrag 160) — ohne das friert die
    /// Ausgabe nach 1-2 Frames ein (dreifach live bestätigter Fund dieser
    /// Sitzung, s. `new_impl`-Dokumentation).
    #[allow(clippy::too_many_arguments)]
    pub fn new_paced(
        pipeline: &gst::Pipeline,
        upstream: &gst::Element,
        context: Arc<MxlContext>,
        flow_id: &str,
        label: &str,
        width: u32,
        height: u32,
        framerate_numerator: u32,
        framerate_denominator: u32,
        output_delay: Arc<AtomicU64>,
    ) -> Result<Self, String> {
        Self::new_impl(
            pipeline,
            upstream,
            context,
            flow_id,
            label,
            width,
            height,
            framerate_numerator,
            framerate_denominator,
            output_delay,
            true,
            Hop::None,
            RateMode::Videorate,
            false,
        )
    }

    /// Wie [`Self::new`], aber mit wählbarer Bildratenwandlung
    /// (`OMP_FRAMERATE_CONVERSION`, s. [`crate::framerate`]): `Blend` setzt vor
    /// die Wandlung nach v210 das Plugin `avvideofilter` (FFmpeg-Filter
    /// `framerate`, überblendet statt zu verwerfen/verdoppeln); fehlt es,
    /// bleibt es bei `videorate`.
    #[allow(clippy::too_many_arguments)]
    pub fn new_with_rate_mode(
        pipeline: &gst::Pipeline,
        upstream: &gst::Element,
        context: Arc<MxlContext>,
        flow_id: &str,
        label: &str,
        width: u32,
        height: u32,
        framerate_numerator: u32,
        framerate_denominator: u32,
        output_delay: Arc<AtomicU64>,
        rate_mode: RateMode,
    ) -> Result<Self, String> {
        Self::new_impl(
            pipeline,
            upstream,
            context,
            flow_id,
            label,
            width,
            height,
            framerate_numerator,
            framerate_denominator,
            output_delay,
            false,
            Hop::None,
            rate_mode,
            false,
        )
    }

    /// Für einen Aufrufer, dessen `upstream` AYUV liefert (Compositor des Videomischers): der Schreib-Thread wandelt direkt in
    /// das Grain ([`crate::v210::from_ayuv`]), statt über `Y42B` und `v210` in Zwischenpuffer und dann zu kopieren. Bitgleich.
    #[allow(clippy::too_many_arguments)]
    pub fn new_from_ayuv(
        pipeline: &gst::Pipeline,
        upstream: &gst::Element,
        context: Arc<MxlContext>,
        flow_id: &str,
        label: &str,
        width: u32,
        height: u32,
        framerate_numerator: u32,
        framerate_denominator: u32,
        output_delay: Arc<AtomicU64>,
    ) -> Result<Self, String> {
        Self::new_impl(
            pipeline, upstream, context, flow_id, label, width, height, framerate_numerator, framerate_denominator,
            output_delay, false, Hop::Ayuv, RateMode::Videorate, false,
        )
    }

    #[allow(clippy::too_many_arguments)]
    fn new_impl(
        pipeline: &gst::Pipeline,
        upstream: &gst::Element,
        context: Arc<MxlContext>,
        flow_id: &str,
        label: &str,
        width: u32,
        height: u32,
        framerate_numerator: u32,
        framerate_denominator: u32,
        // output_delay (D8 Teil 3, ARCHITECTURE.md §15.1 Punkt 3/4):
        // vom AUFRUFER gehaltener, über Pipeline-Neuaufbauten hinweg
        // stabiler Griff (Gegenstück zu `flowed_handle()` oben, das
        // einen Wert NACH außen exponiert — hier fließt der Wert VON
        // außen rein). Nodes ohne Delay-Fähigkeit übergeben einfach
        // `Arc::new(AtomicU64::new(0))` (No-Op, unverändertes
        // Verhalten). `write_loop` liest ihn live, s. dort.
        output_delay: Arc<AtomicU64>,
        // `paced` (Nachtrag 160, 2026-08-21): `true` nur über `new_paced`
        // erreichbar — hält `sync=false`/`async=false` für ALLE
        // bestehenden Aufrufer strukturell unverändert bei (kein
        // gemeinsamer Blast-Radius über einen einzelnen Bool-Parameter an
        // 13 Aufrufstellen, s. dortige Doku).
        paced: bool,
        hop: Hop,
        rate_mode: RateMode,
        // `true`: Halbbilder, Top Field First (`interlaced_tff`) — ein Grain ist das ganze Bild mit verschränkten Zeilen.
        interlaced_tff: bool,
    ) -> Result<Self, String> {
        let rate_mode = framerate::resolve(rate_mode);
        let videoconvert = gst::ElementFactory::make("videoconvert")
            .build()
            .map_err(|e| format!("videoconvert: {e}"))?;
        let videoscale = gst::ElementFactory::make("videoscale")
            .build()
            .map_err(|e| format!("videoscale: {e}"))?;
        // `max-duplication-time`: Lücken über 1 s im Eingangsstrom (Stau, vor
        // allem aber ein wieder geöffnetes Ventil nach langer Pause) werden
        // NICHT mit Duplikaten aufgefüllt — Standard (0) hätte nach z. B.
        // 20 s Pause einen Schwall von 500 Wiederholungen erzeugt. Kurze Staus
        // (<1 s, s. appsink max-buffers unten) werden weiter aufgefüllt.
        let videorate = gst::ElementFactory::make("videorate")
            .property("max-duplication-time", 1_000_000_000u64)
            .build()
            .map_err(|e| format!("videorate: {e}"))?;
        let ayuv = hop == Hop::Ayuv;
        let mut sink_caps = video_caps(width, height, framerate_numerator, framerate_denominator);
        if ayuv {
            sink_caps.make_mut().set("format", "AYUV");
            // Der Flow trägt keine Angabe: es gilt die übliche Farbmetrik der Größe, `videoscale` wandelt Abweichendes um.
            name_colors(&mut sink_caps)?;
        }
        let caps = gst::ElementFactory::make("capsfilter")
            .property("caps", sink_caps)
            .build()
            .map_err(|e| format!("capsfilter(v210): {e}"))?;
        // Kein fester `.name(...)` (anders als früher): `omp-ograf`
        // (K5-Teil-1) instanziiert `MxlVideoOutput` zweimal in derselben
        // Pipeline (Fill + Key) — ein fest verdrahteter Name hätte beim
        // zweiten Aufruf mit "Failed to add element" kollidiert (per
        // Live-Test gefunden, nicht angenommen). GStreamer vergibt ohne
        // `.name(...)` automatisch eindeutige Namen, exakt wie die
        // Geschwister-Elemente in dieser Funktion (`videoconvert` etc.)
        // es ohnehin schon tun — kein Code sucht dieses Element je über
        // seinen Namen (`self.valve` hält die Referenz direkt).
        let valve = gst::ElementFactory::make("valve")
            .property("drop", true)
            .build()
            .map_err(|e| format!("valve: {e}"))?;
        // `async=false` bei `paced=false` (Live-Test-Fund K5-Teil-1,
        // docs/decisions.md 2026-07-16, bestätigtes Muster aus
        // `PIPELINE CONTROLLER/lib/PlayerPipeline.js`/`MasterPipeline.js`,
        // `UMSETZUNG.md` §0 Punkt 9): ohne dieses Flag muss der Sink erst
        // einen Puffer empfangen (Preroll), bevor sein eigener
        // PAUSED→PLAYING-Übergang als abgeschlossen gilt — bei `omp-ograf`
        // (K5-Teil-1) mit `wpesrc` und drei Appsinks in einer
        // `tee`-Topologie führte das reproduzierbar zu einem
        // Dauer-Deadlock in `gst_base_sink_wait_preroll()` (per
        // `gdb`/`GST_DEBUG=GST_STATES:5` hart nachgewiesen), sobald ein
        // Zweig minimal langsamer lief als die anderen. `async=false`
        // lässt den Zustandswechsel synchron/sofort durchlaufen,
        // unabhängig davon, ob/wann der erste Puffer ankommt.
        //
        // `sync=true`/`async` bleibt Standard(`true`) bei `paced=true`
        // (Nachtrag 160, 2026-08-21, nur über `new_paced` erreichbar,
        // s. dortige Doku): zwei frühere `sync=true`-Versuche (Nachtrag
        // 153/156) ließen `async=false` unverändert stehen und froren
        // die Ausgabe nach 1-2 Frames ein — mit `async=false` meldet der
        // Appsink seinen eigenen PAUSED-Übergang als abgeschlossen, OHNE
        // tatsächlich auf den ersten Puffer gewartet zu haben, weshalb
        // ein nachgelagertes "auf bestätigtes PAUSED warten" (wie
        // Nachtrag 160 es jetzt braucht) wirkungslos gewesen wäre.
        // `paced=true` lässt `async` deshalb bewusst auf dem Standard
        // (`true`), NUR dieser Zweig betrifft `omp-mxf-player` — die
        // anderen 12 `new()`-Aufrufer bleiben exakt beim bisherigen,
        // K5-Teil-1-sicheren `async=false` (s. `new`-Wrapper oben).
        let appsink = if paced {
            gst::ElementFactory::make("appsink")
                .property("sync", true)
                .property("max-buffers", 2u32)
                .property("drop", true)
                .build()
                .map_err(|e| format!("appsink: {e}"))?
        } else {
            // max-buffers 8 statt 2 (Nachtrag 271, per Harness gemessen):
            // nach einem Netz-Stau liefert `videorate` die aufgelaufenen
            // Takt-Slots in einem Rutsch (3-4 Bilder in Mikrosekunden);
            // bei 2 verwarf der Appsink die ältesten, bevor `write_loop`
            // sie abholte — eine Lücke im Grain-Index, beim Leser als
            // wiederholtes Bild sichtbar. 8 Bilder decken ~320 ms Stau
            // bei 25 fps; `drop=true` bleibt als Schutz gegen einen
            // hängenden Schreib-Thread (Pipeline darf nie blockieren).
            gst::ElementFactory::make("appsink")
                .property("sync", false)
                .property("async", false)
                .property("max-buffers", 8u32)
                .property("drop", true)
                .build()
                .map_err(|e| format!("appsink: {e}"))?
        };

        pipeline
            .add(&videoconvert)
            .and_then(|()| pipeline.add(&videoscale))
            .and_then(|()| pipeline.add(&videorate))
            .and_then(|()| pipeline.add(&caps))
            .and_then(|()| pipeline.add(&valve))
            .and_then(|()| pipeline.add(&appsink))
            .map_err(|e| format!("add mxl output elements: {e}"))?;

        // Das Ventil sitzt AM KOPF der Kette (nicht am Ende): ein inaktiver
        // Ausgang (z. B. der Lowres-Begleitfluss, solange niemand die Vorschau
        // nutzt) wandelt/skaliert so keinen einzigen Frame, statt die volle
        // Kette zu rechnen und das Ergebnis erst am Schluss zu verwerfen
        // (gemessen am omp-ograf: ~100 % CPU für einen unbenutzten
        // Lowres-Zweig bei 720p).
        //
        // Reihenfolge `videoscale` VOR `videoconvert`: erst im Eingangsformat auf
        // die Zielgröße skalieren, dann nach v210 wandeln. Umgekehrt (bis
        // 2026-10-01) wurde das volle Bild zuerst nach v210 gewandelt und dann das
        // v210-Bild skaliert (langsamer Pfad) — beim Lowres-Zweig (z. B.
        // 640×480 → 320×180) kostete das ~24 % CPU je Quelle bei aktiver Vorschau.
        // Ohne Größenänderung ist `videoscale` ein Durchreicher.
        // Optionaler Y42B-Zwischenschritt (`new_from_rgba`): eigenes
        // `videoconvert` + `capsfilter(Y42B)` zwischen `videoscale` und dem
        // eigentlichen `videoconvert` (das dann Y42B → v210 macht).
        let hop: Option<(gst::Element, gst::Element)> = if hop == Hop::Y42b {
            let to_y42b = gst::ElementFactory::make("videoconvert")
                .build()
                .map_err(|e| format!("videoconvert (y42b hop): {e}"))?;
            let y42b = gst::ElementFactory::make("capsfilter")
                .property("caps", gst::Caps::builder("video/x-raw").field("format", "Y42B").build())
                .build()
                .map_err(|e| format!("capsfilter (y42b hop): {e}"))?;
            pipeline
                .add(&to_y42b)
                .and_then(|()| pipeline.add(&y42b))
                .map_err(|e| format!("add y42b hop: {e}"))?;
            Some((to_y42b, y42b))
        } else {
            None
        };
        // Blend-Stufe (nur wenn `avvideofilter` da ist): das Plugin kennt kein
        // v210, deshalb VOR der Wandlung nach v210 in I422_10LE (gleiche
        // Abtastung/Tiefe wie v210, verlustfrei). `latency-input-frames=1`:
        // der FFmpeg-Filter `framerate` braucht für jedes Ratenpaar genau
        // ein Eingangsbild Vorlauf (README des Plugins). Das nachfolgende
        // `videorate` bleibt als Sicherung (Lückenbegrenzung, Taktung).
        let blend: Option<[gst::Element; 3]> = if rate_mode == RateMode::Blend {
            let to_i422 = gst::ElementFactory::make("videoconvert")
                .build()
                .map_err(|e| format!("videoconvert (blend): {e}"))?;
            let i422 = gst::ElementFactory::make("capsfilter")
                .property("caps", gst::Caps::builder("video/x-raw").field("format", "I422_10LE").build())
                .build()
                .map_err(|e| format!("capsfilter (blend): {e}"))?;
            let avf = gst::ElementFactory::make("avvideofilter")
                .property("filter-desc", framerate::blend_filter_desc(framerate_numerator, framerate_denominator))
                .property("latency-input-frames", 1u32)
                // libavfilter startet sonst mehrere Threads je Instanz (live gemessen: Scaler 640x360, 30→25: ~4x CPU
                // gegenüber videorate); ein Thread reicht für `framerate`.
                .property("threads", 1i32)
                .build()
                .map_err(|e| format!("avvideofilter: {e}"))?;
            pipeline
                .add(&to_i422)
                .and_then(|()| pipeline.add(&i422))
                .and_then(|()| pipeline.add(&avf))
                .map_err(|e| format!("add blend stage: {e}"))?;
            Some([to_i422, i422, avf])
        } else {
            None
        };
        let mut chain: Vec<&gst::Element> = vec![upstream, &valve, &videoscale];
        if let Some((a, b)) = &hop {
            chain.push(a);
            chain.push(b);
        }
        if let Some(stage) = &blend {
            chain.extend(stage.iter());
        }
        chain.extend([&videoconvert, &videorate, &caps, &appsink]);
        gst::Element::link_many(chain).map_err(|e| format!("link mxl output chain: {e}"))?;

        // Gleicher Verwaisungs-Schutz wie `MxlVideoInput::new` (s. dort):
        // ab hier hängen sechs Elemente bereits im `pipeline`, ein
        // Fehlschlag der folgenden MXL-Schritte darf sie nicht über `?`
        // zurücklassen.
        let cleanup_partial = || {
            for el in [
                &videoconvert,
                &videoscale,
                &videorate,
                &caps,
                &valve,
                &appsink,
            ] {
                let _ = el.set_state(gst::State::Null);
                let _ = pipeline.remove(el);
            }
            if let Some((a, b)) = &hop {
                for el in [a, b] {
                    let _ = el.set_state(gst::State::Null);
                    let _ = pipeline.remove(el);
                }
            }
            if let Some(stage) = &blend {
                for el in stage {
                    let _ = el.set_state(gst::State::Null);
                    let _ = pipeline.remove(el);
                }
            }
        };

        let flow_def = video_flow_def(
            flow_id,
            label,
            width,
            height,
            framerate_numerator,
            framerate_denominator,
            interlaced_tff,
        );
        let (grain_writer, was_created) = match crate::flowwriter::open(&context.instance, &flow_def, |w| w.to_grain_writer()) {
            Ok(w) => w,
            Err(e) => {
                cleanup_partial();
                return Err(format!("create_flow_writer: {e}"));
            }
        };
        if !was_created {
            eprintln!("omp-mediaio(mxl): reusing existing flow {flow_id}");
        }

        let grain_rate = mxl_sys::Rational {
            numerator: framerate_numerator as i64,
            denominator: framerate_denominator as i64,
        };

        let running = Arc::new(AtomicBool::new(true));
        let running_thread = running.clone();
        let flowed = Arc::new(AtomicBool::new(false));
        let flowed_thread = flowed.clone();
        let heartbeat = Arc::new(AtomicU64::new(0));
        let heartbeat_thread = heartbeat.clone();
        let app_sink: gst_app::AppSink = match appsink.clone().dynamic_cast::<gst_app::AppSink>() {
            Ok(a) => a,
            Err(_) => {
                cleanup_partial();
                return Err("appsink: cast to AppSink failed".to_string());
            }
        };

        let frame_hook: Arc<Mutex<Option<FrameHook>>> = Arc::new(Mutex::new(None));
        let frame_hook_thread = frame_hook.clone();
        let time_note = TimeNote::new(&context.domain, flow_id);
        let port = omp_portstat::register("out", flow_id);
        let gate_parked = Arc::new(AtomicBool::new(false));
        let parked_thread = gate_parked.clone();
        named_thread("mxl-video-out", move || {
            write_loop(
                (&port, &parked_thread),
                time_note,
                &frame_hook_thread,
                &context,
                grain_writer,
                &grain_rate,
                &app_sink,
                &running_thread,
                &flowed_thread,
                &heartbeat_thread,
                &output_delay,
                ayuv.then_some(width as usize),
            );
        });

        Ok(MxlVideoOutput {
            videorate,
            frame_hook,
            valve,
            gate_parked,
            running,
            flowed,
            heartbeat,
        })
    }
}

/// Woher die Etiketten eines Flows stammen (ENTWURF-SYNCHRONISATION S2), je Schreibvorgang festgestellt.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum TimeOrigin {
    /// Ursprungszeit vom Eingang übernommen.
    Origin,
    /// Aus dem Bild-/Sampletakt (PTS) der eigenen Pipeline.
    Pts,
    /// Uhr im Moment des Schreibens (kein brauchbarer PTS).
    Clock,
}

impl TimeOrigin {
    pub fn name(self) -> &'static str {
        match self {
            TimeOrigin::Origin => "origin",
            TimeOrigin::Pts => "pts",
            TimeOrigin::Clock => "clock",
        }
    }
}

/// Legt die Herkunft neben dem Flow ab (`<Domain>/.omp-time/<Flow-ID>`), nur bei Änderung; beim Ende entfernt. Die
/// Flow-Definition selbst ist nach dem Anlegen unveränderlich, die Herkunft zeigt sich aber erst beim Schreiben.
pub(crate) struct TimeNote {
    path: std::path::PathBuf,
    last: Option<TimeOrigin>,
}

impl TimeNote {
    pub(crate) fn new(domain: &str, flow_id: &str) -> Self {
        TimeNote { path: std::path::Path::new(domain).join(".omp-time").join(flow_id), last: None }
    }

    pub(crate) fn note(&mut self, kind: TimeOrigin) {
        if self.last == Some(kind) {
            return;
        }
        if self.last.is_none() {
            self.sweep();
        }
        self.last = Some(kind);
        // Nur Diagnose: ein Fehler (z. B. fremde Rechte) darf den Medienpfad nicht stören.
        if let Some(dir) = self.path.parent() {
            let _ = std::fs::create_dir_all(dir);
        }
        let _ = std::fs::write(&self.path, kind.name());
    }
}

impl TimeNote {
    /// Einträge ohne Flow entfernen: Nodes werden oft beendet, ohne dass `Drop` läuft.
    fn sweep(&self) {
        let Some((dir, domain)) = self.path.parent().and_then(|d| Some((d, d.parent()?))) else { return };
        let Ok(entries) = std::fs::read_dir(dir) else { return };
        for e in entries.flatten() {
            if !domain.join(format!("{}.mxl-flow", e.file_name().to_string_lossy())).exists() {
                let _ = std::fs::remove_file(e.path());
            }
        }
    }
}

impl Drop for TimeNote {
    fn drop(&mut self) {
        if self.last.is_some() {
            let _ = std::fs::remove_file(&self.path);
        }
    }
}

/// Wie viele Schritte (1 Grain bei Video, `batch_size` Samples bei Audio)
/// der Monotonie-Schutz in `compute_write_index`s ursprungslosem
/// (wallclock-basiertem) Zweig maximal vor die echte Wallclock vorauseilen
/// darf, bevor statt eines weiteren Vorwärts-Ratschens das aktuelle Sample
/// verworfen wird (docs/decisions.md Nachtrag 237, live gefunden mit
/// `omp-scope`/`mxl-info` gegen einen echten `omp-source`: ein frisch
/// gestarteter Schreiber begann im Takt, driftete über ~90s gewöhnlichen
/// Betriebs aber auf −2 Grains — kein einzelner großer Aussetzer, sondern
/// viele kleine Scheduling-Stocker, von denen JEDER den Ratschen-Boden
/// `letzter + step` ein Stück vor die Wallclock schiebt, ohne dass er von
/// dort je wieder zurückfällt).
///
/// **Warum verwerfen statt rückwärts springen:** ein Rückwärtssprung wäre
/// die naheliegendere "Resync"-Idee, ist in der vendorten MXL-Bibliothek
/// aber aktiv gefährlich, nicht bloß unschön: `PosixDiscreteFlowWriter::
/// open()` (third_party/mxl/lib/internal/src/PosixDiscreteFlowWriter.cpp)
/// berechnet beim Öffnen eines Index `skippedCount = in_index -
/// _lastCommittedIndex - 1` OHNE Vorzeichenprüfung — ein `in_index`
/// UNTER dem bereits committeten Stand unterläuft dabei einem
/// `u64`-Unterlauf und invalidiert (`invalidatedCount = min(skippedCount,
/// grainCount)`, danach clamped auf die volle Ringgröße) im Ergebnis den
/// GESAMTEN Ring als Kollateralschaden, nicht nur die übersprungenen
/// Grains. `commit()` setzt außerdem `headIndex` bedingungslos auf
/// `_currentIndex`, liefe also bei einem Rückwärtsschreiben ebenfalls
/// rückwärts — wovon `PosixDiscreteFlowReader`s eigene Bereichsprüfungen
/// (`OutOfRangeTooLate`/`OutOfRangeTooEarly`) ausdrücklich NICHT ausgehen.
/// Die einzig sichere Korrektur ist deshalb Anhalten (dieses Sample
/// verwerfen, `last_written` unverändert lassen) statt Zurückspringen —
/// die Wallclock holt den Ratschen-Boden dann von selbst im echten
/// 1:1-Realzeittakt wieder ein, ohne dass der Schreibpfad je einen Index
/// kleiner als `last_written` an `open_grain`/`open_samples` übergibt.
const MAX_RATCHET_AHEAD_STEPS: u64 = 2;

/// Berechnet den für einen Buffer zu schreibenden Grain-/Sample-Index (D8
/// Teil 3, ARCHITECTURE.md §15.1 Punkt 3/4: Ausgangs-Grain(N) =
/// Eingangs-Grain(N) plus D) — aus `write_loop`/`write_audio_loop`
/// extrahiert für isolierte Testbarkeit ohne echte GStreamer-Pipeline/
/// MXL-Domain. `step` ist die pro Aufruf erwartete Fortschrittsgröße (1
/// Grain bei Video, `batch_size` Samples bei Audio) — dieselbe Funktion
/// bedient beide Schreibpfade, statt die Ratschen-/Cap-Logik zweimal
/// leicht unterschiedlich zu pflegen.
///
/// Ursprungs-Index bevorzugen, falls ein durchgereichter Node (z. B.
/// `omp-scaler`) die TAI-Herkunftszeit als Meta trägt (ARCHITECTURE.md §15
/// Punkt 4) — sonst gegen die aktuelle Wallclock rechnen (z. B. ein
/// Mixer-Ausgang oder eine Test-Quelle ohne durchgereichten Ursprung, per
/// Definition ein neuer Ursprung). `delay` UND (im ursprungslosen Fall)
/// `now()` werden bei JEDEM Aufruf neu gelesen, nicht nur einmalig beim
/// ersten Frame — live gefunden (D8-Teil-3-Verifikation, Mixer-PGM-Test):
/// eine frühere Fassung fror den Freilauf-Zähler nach dem ersten Frame
/// auf `anchor() + delay` ein und ignorierte jede SPÄTERE
/// `setOutputDelay()`-Änderung dauerhaft — der Orchestrator ruft
/// `setOutputDelay` aber erst NACH `awaitRegistration` auf (der Node
/// muss zuerst über die Registry erreichbar sein, um seine API-Adresse
/// zu kennen), zu diesem Zeitpunkt hat ein Node wie der Mixer (der
/// "immer etwas produziert", auch ohne Eingang) oft schon Frames
/// geschrieben — der eingefrorene Zähler hätte das Delay dann NIE mehr
/// angewendet. `max(candidate, letzter+step)` schützt weiterhin vor
/// Rückwärtssprüngen (z. B. durch von `videorate` duplizierte Buffer mit
/// identischer Meta, oder einen zwischenzeitlich VERKLEINERTEN Delay-
/// Wert — Letzteres bewusst in Kauf genommen: ein Delay lässt sich live
/// erhöhen, aber nicht unter den bereits geschriebenen Stand senken, ohne
/// Rückwärtssprünge zu riskieren) — das gilt unverändert und OHNE Cap im
/// Origin-Zweig, weil ein dort zurückfallender Wert eine bewusste
/// Operator-Aktion ist, keine Clock-Drift.
///
/// Im ursprungslosen (wallclock-basierten) Zweig greift zusätzlich
/// `MAX_RATCHET_AHEAD_STEPS`: eilt `letzter + step` der aktuellen
/// Wallclock um mehr als das Cap voraus, liefert diese Funktion `None`
/// (Sample verwerfen, `last_written` bleibt stehen) statt den
/// Ratschen-Boden weiter zu bedienen — verhindert genau die in Nachtrag
/// 237 gemessene, unbegrenzte Vorauseilung.
fn compute_write_index(
    origin_index: Option<u64>,
    last_written: Option<u64>,
    step: u64,
    strict_origin: bool,
    now: impl FnOnce() -> u64,
) -> Option<u64> {
    match origin_index {
        Some(origin) => {
            // Cap auch im Origin-Zweig (Nachtrag 271, live gemessen): ohne
            // ihn schob jedes Bild, das schneller als Echtzeit ankam
            // (Anlauf, Umschalten, `videorate`-Duplikate mit derselben
            // Ursprungs-Meta), den Schreib-Index DAUERHAFT in die Zukunft
            // — ein omp-switcher schrieb +33 bis +100 Grains (1,3-4 s) vor
            // seiner Quelle, Leser bei "jetzt" bekamen TooLate/nichts.
            // Ein verkleinerter Delay führt jetzt zu einem kurzen
            // Standbild (Samples verwerfen, bis der Ursprung aufholt)
            // statt zu einem bleibenden Vorlauf.
            let candidate = origin;
            match last_written {
                Some(last) => {
                    let floor = last + step;
                    // `strict_origin` (Video, Lip-Sync 2026-10-05): ein `videorate`-
                    // Duplikat (gleiche Ursprungs-Meta) bekam früher `last+1`, und
                    // das nächste echte Bild (Ursprung = last) wurde dahinter auf
                    // `last+2` geschoben — das Etikett lief so bis zum Cap (2 Bilder =
                    // 40–80 ms) dem Ursprung DAUERHAFT hinterher, während Audio (kein
                    // Duplikat, kein Ratschen) exakt blieb: gemessener A/V-Versatz
                    // 40–80 ms hinter dem channel-player. Jetzt wird ein Bild, dessen
                    // Etikett schon belegt ist (Duplikat), VERWORFEN statt dahinter
                    // geschrieben — die Etiketten bleiben gleich dem Ursprung; die
                    // Lücke füllt der Leser (wiederholt das letzte Bild).
                    if (strict_origin && floor > candidate) || floor > candidate + MAX_RATCHET_AHEAD_STEPS * step {
                        None
                    } else {
                        Some(candidate.max(floor))
                    }
                }
                None => Some(candidate),
            }
        }
        None => {
            let candidate = now();
            match last_written {
                Some(last) => {
                    let floor = last + step;
                    // `* step` (Nachtrag 271): der Cap zählt in SCHRITTEN, nicht
                    // in Indizes — bei Audio (step = 480 Samples) war er sonst
                    // 2 SAMPLES groß, und schon ~1 ms Abhol-Jitter der Wallclock
                    // verwarf einen ganzen 10-ms-Block (Knacken).
                    if floor > candidate + MAX_RATCHET_AHEAD_STEPS * step {
                        None
                    } else {
                        Some(candidate.max(floor))
                    }
                }
                None => Some(candidate),
            }
        }
    }
}

/// Grenzen, innerhalb derer ein PTS-abgeleiteter Schreib-Index als
/// Echtzeit gilt (s. `crate::timebase::plausible_index`): bis 1 s voraus
/// (z. B. Leser-Latenz eines vorgelagerten Hops im PTS), bis 10 s zurück.
/// In Grains bei 25 fps; bei anderen Raten nur großzügiger/strenger, nie
/// sicherheitsrelevant (Rückfall ist der bisherige Wallclock-Index).
const PTS_INDEX_MAX_AHEAD: u64 = 25;
const PTS_INDEX_MAX_BEHIND: u64 = 250;

/// Schreib-Index aus dem PTS eines Samples: Segment → Laufzeit → über den
/// aktuellen Abstand Pipeline-Uhr↔TAI nach TAI → Grain-/Sample-Index,
/// mit Kontinuitäts-Einrasten auf `last + step` (s.
/// `crate::timebase::continues`). `None` = kein verwertbarer PTS (oder
/// unplausibel weit von der Wallclock entfernt) → Aufrufer nimmt die
/// Wallclock wie bisher.
#[allow(clippy::too_many_arguments)]
fn pts_index(
    context: &Arc<MxlContext>,
    element: &impl IsA<gst::Element>,
    sample: &gst::Sample,
    rate: &mxl_sys::Rational,
    last_written: Option<u64>,
    step: u64,
    max_ahead: u64,
    max_behind: u64,
) -> Option<u64> {
    let buffer = sample.buffer()?;
    let pts = buffer.pts()?;
    let segment = sample.segment()?.downcast_ref::<gst::format::Time>()?;
    let running = segment.to_running_time(pts)?;
    let clock = element.clock()?;
    let base = element.base_time()?;
    let tai_now = context.instance.get_time();
    let tai = crate::timebase::running_to_tai(running.nseconds(), base.nseconds(), clock.time().nseconds(), tai_now)?;
    let candidate = context.instance.timestamp_to_index(tai, rate).ok()?;
    let now_index = context.instance.get_current_index(rate);
    if !crate::timebase::plausible_index(candidate, now_index, max_ahead, max_behind) {
        return None;
    }
    if let Some(last) = last_written {
        let expected = last + step;
        if let (Ok(expected_tai), Ok(next_tai)) =
            (context.instance.index_to_timestamp(expected, rate), context.instance.index_to_timestamp(expected + step, rate))
            && crate::timebase::continues(tai, expected_tai, next_tai.saturating_sub(expected_tai) / 2)
        {
            return Some(expected);
        }
    }
    Some(candidate)
}

#[allow(clippy::too_many_arguments)]
fn write_loop(
    // Zähler dieses Ausgangs und ob er ohne Leser geparkt ist.
    (port, parked): (&omp_portstat::PortStat, &AtomicBool),
    mut time_note: TimeNote,
    frame_hook: &Arc<Mutex<Option<FrameHook>>>,
    context: &Arc<MxlContext>,
    mut grain_writer: crate::flowwriter::Switch<mxl::GrainWriter>,
    grain_rate: &mxl_sys::Rational,
    app_sink: &gst_app::AppSink,
    running: &Arc<AtomicBool>,
    flowed: &Arc<AtomicBool>,
    heartbeat: &Arc<AtomicU64>,
    output_delay: &Arc<AtomicU64>,
    // `Some(Breite)`: die Bilder kommen als AYUV und werden hier in das Grain gewandelt.
    ayuv_width: Option<usize>,
) {
    let reference_caps = tai_reference_caps();
    let mut last_written: Option<u64> = None;
    // Nachtrag 161, 2026-08-21: zählt AUFEINANDERFOLGENDE `None`+`is_eos()`-
    // Treffer, s. Doku beim Flush-Zweig unten — unterscheidet einen
    // GENUINEN, dauerhaften EOS-Stau (Zweig fertig, `apply_active` noch
    // nicht gewechselt) von einem nur VORÜBERGEHENDEN `is_eos()==true`
    // während eines gerade laufenden, mit `sync=true`
    // (`mxl::MxlVideoOutput::new_paced`) nun echt mehrere hundert
    // Millisekunden bis Sekunden dauernden PAUSED-Preroll-Vorgangs
    // (Nachtrag 160/161, `build_mxf_branch`).
    let mut consecutive_eos_polls: u32 = 0;
    // `setOutputDelay`: Bilder warten hier mit unverändertem Etikett auf ihre Bereitstellung.
    let mut delayed: crate::timebase::DelayLine<(u64, Option<gst::ClockTime>, Vec<u8>)> = Default::default();
    let period = std::time::Duration::from_nanos(1_000_000_000u64 * grain_rate.denominator.max(1) as u64 / grain_rate.numerator.max(1) as u64);
    let mut gaps = crate::gapfill::GrainGaps::default();
    let mut publish = |index: u64, pts: Option<gst::ClockTime>, data: &[u8]| {
        let Some((writer, replaced)) = grain_writer.writer() else {
            return;
        };
        if replaced {
            gaps = Default::default();
        }
        let written = gaps.write(writer, index, |payload| {
            match ayuv_width {
                Some(width) => crate::v210::from_ayuv(data, payload, width),
                None => {
                    let n = payload.len().min(data.len());
                    payload[..n].copy_from_slice(&data[..n]);
                }
            }
            port.content(payload);
            true
        });
        match written {
            Ok(_) => {
                // Nachgeschriebene Indizes (z. B. Ratenwandlung 25 → 50) sind geliefert, also kein Verlust.
                if gaps.filled > 0 {
                    port.skip(index - gaps.filled, gaps.filled);
                }
                port.unit(index, 1, parked.load(Ordering::Relaxed));
                flowed.store(true, Ordering::Relaxed);
                if let Some(hook) = frame_hook.lock().expect("lock poisoned").as_ref() {
                    hook(index, pts);
                }
            }
            Err(e) => {
                port.rejected(index, 1);
                eprintln!("omp-mediaio(mxl): write grain {index} failed: {e}")
            }
        }
    };
    while running.load(Ordering::Relaxed) {
        heartbeat.fetch_add(1, Ordering::Relaxed);
        while let Some((index, pts, data)) = delayed.pop_due(std::time::Instant::now()) {
            publish(index, pts, &data);
        }
        let wait = delayed.next_in(std::time::Instant::now()).map_or(200, |d| (d.as_millis() as u64).clamp(1, 200));
        let polled = std::time::Instant::now();
        let sample = match app_sink.try_pull_sample(gst::ClockTime::from_mseconds(wait)) {
            Some(sample) => sample,
            // 2026-08-21 root-caused per `gdb`-Backtrace an
            // `omp-mxf-player` (docs/decisions.md Nachtrag 154): einmal
            // EOS erreicht, liefert `try_pull_sample` `None` SOFORT statt
            // den 200ms-Timeout abzuwarten (dokumentiertes, korrektes
            // GStreamer-Verhalten — nichts wartet mehr auf EOS). Ein
            // schlichtes `continue` drehte diese Schleife danach
            // unbegrenzt weiter, ohne dass `running` je auf `false`
            // gesetzt wird — ~100% CPU auf diesem Thread für immer,
            // sichtbar sogar in `gst_debug_log` selbst (so oft aufgerufen,
            // dass GStreamers eigenes Logging im Profil auftaucht).
            //
            // `last_written.is_some()` zusätzlich zu `is_eos()` geprüft
            // (2026-08-21, zweiter Fund direkt beim Verifizieren des
            // ersten): `gst_app_sink_is_eos()` liefert laut GStreamer-
            // Doku AUCH `TRUE`, wenn der Appsink noch gar nicht in
            // PAUSED/PLAYING angekommen ist — nicht nur bei echtem EOS.
            //
            // `break` (statt Schlafen+Weiterlaufen) war ein DRITTER,
            // schwerwiegenderer Fund beim Fixen von Nachtrag 155 ("Position
            // bleibt kurz nach zweitem take() stehen"): dieser Thread wird
            // GENAU EINMAL pro Prozesslaufzeit gestartet
            // (`MxlVideoOutput::new()`/`build()`), nicht neu pro Cue/Take-
            // Zyklus — er bedient über die gesamte Lebensdauer des Nodes
            // hinweg JEDEN Zweig, der der A/B-Slot-Architektur zufolge
            // nacheinander aktiv geschaltet wird (`apply_active`s
            // `active-pad`-Wechsel am gemeinsamen `input-selector`). EOS
            // hier bedeutet nur "DIESER Zweig ist fertig", nicht "der Node
            // ist fertig" — ein `break` beendete den Thread nach dem
            // ERSTEN Playlist-Item dauerhaft; jeder folgende Cue/Take
            // schaltete danach zwar korrekt auf einen neuen, echt
            // laufenden Zweig um, aber niemand pullte dessen Samples mehr
            // vom (gemeinsamen) Appsink ab — per `gdb` bestätigt: nach dem
            // ersten EOS keine `write_loop`/`write_audio_loop`-Threads
            // mehr im Backtrace vorhanden. Jetzt: kurzer Schlaf statt
            // Spinnen, Schleife läuft weiter (identisches Prinzip zum
            // 200ms-Timeout, den ein `None` normalerweise ohnehin
            // abgewartet hätte).
            None if last_written.is_some() && app_sink.is_eos() => {
                // EXPERIMENT 2026-08-21 (docs/decisions.md Nachtrag 155,
                // Fortsetzung): den Appsink selbst per Flush auf seinem
                // eigenen Sink-Pad aus dem EOS-Latch holen — entkoppelt
                // vom `apply_active`-Zeitpunkt (der frühere Versuch,
                // stattdessen beim `active-pad`-Wechsel über den
                // `input-selector`-Src zu flushen, störte den bereits
                // laufenden Preroll des NEUEN Zweigs und brach sogar das
                // bislang funktionierende erste `take()`). Hier passiert
                // das idempotent, sooft der Appsink im EOS-Zustand
                // verharrt — sobald echte neue Daten fließen, verlässt
                // die Schleife diesen Zweig ohnehin von selbst.
                //
                // ERST ab mehreren AUFEINANDERFOLGENDEN Treffern flushen
                // (Nachtrag 161, 2026-08-21, live per `GST_DEBUG=
                // basesink:6` gefunden): `is_eos()` liefert laut
                // GStreamer-Doku (s. oben) AUCH `TRUE`, solange der
                // Appsink noch gar nicht in PAUSED/PLAYING angekommen
                // ist — mit `sync=true` (`new_paced`) dauert der ECHTE,
                // bestätigte PAUSED-Preroll eines neuen Zweigs
                // (`build_mxf_branch`, Nachtrag 160) jetzt real mehrere
                // hundert Millisekunden bis über eine Sekunde, statt wie
                // vorher praktisch sofort durchzulaufen. Ein SOFORTIGER
                // Flush auf dem ersten Treffer traf dadurch reproduzierbar
                // GENAU in dieses Preroll-Fenster hinein und störte es
                // (Beobachtung: Video spielte danach nur noch einige
                // Frames/Sekunden lang echt getaktet, dann dauerhaft
                // Stillstand — MXL-Grain-Head-Index bestätigt eingefroren,
                // obwohl `GstDebug` weiterhin normale
                // `gst_base_sink_chain_unlocked`-Aktivität zeigte, also
                // eine Diskrepanz zwischen "Appsink rendert" und "unser
                // Schreib-Thread bekommt es tatsächlich ab", genau wie
                // ein durch diesen Flush zurückgesetzter Segment-/
                // Preroll-Zustand es erklären würde). Ein echter,
                // dauerhafter EOS-Stau (Zweig fertig, `apply_active` noch
                // nicht gewechselt) bleibt dagegen PERSISTENT über viele
                // aufeinanderfolgende Polls hinweg — 5 Treffer (~1s bei
                // 200ms Poll-Intervall) unterscheiden das zuverlässig von
                // einem nur vorübergehenden Preroll-Fenster, ohne die
                // eigentliche Nachtrag-155-Reparatur selbst aufzugeben.
                consecutive_eos_polls += 1;
                if consecutive_eos_polls >= 5 {
                    if let Some(sink_pad) = app_sink.static_pad("sink") {
                        let _ = sink_pad.send_event(gst::event::FlushStart::new());
                        let _ = sink_pad.send_event(gst::event::FlushStop::new(true));
                    }
                    consecutive_eos_polls = 0;
                }
                std::thread::sleep(std::time::Duration::from_millis(200));
                continue;
            }
            None => {
                consecutive_eos_polls = 0;
                // Steht die Pipeline (Fehler/EOS vor dem ersten Bild, Appsink nicht gestartet), kehrt `try_pull_sample`
                // sofort zurück: ohne Pause lief dieser Thread dauerhaft mit 100 % CPU (Befund 2026-11-26).
                if polled.elapsed() < std::time::Duration::from_millis(20) && delayed.next_in(polled).is_none() {
                    std::thread::sleep(std::time::Duration::from_millis(20));
                }
                continue;
            }
        };
        consecutive_eos_polls = 0;
        let Some(buffer) = sample.buffer() else {
            continue;
        };
        let Ok(map) = buffer.map_readable() else {
            eprintln!("omp-mediaio(mxl): buffer map_readable failed, dropping frame");
            continue;
        };

        let delay = output_delay.load(Ordering::Relaxed);
        let origin_index = origin_index_from_buffer(context, buffer, &reference_caps, grain_rate);
        if mxl_debug() && last_written.is_some_and(|l| l % 100 == 50) {
            eprintln!("MXLDBG write video origin_index={origin_index:?} pts={:?} last_written={last_written:?}", buffer.pts());
        }
        let mut kind = TimeOrigin::Origin;
        let Some(this_index) = compute_write_index(origin_index, last_written, 1, strict_origin_labels(), || {
            // Zeitbasis (Nachtrag 271): ohne durchgereichten Ursprung den
            // Index aus dem PTS des Bildes ableiten (Aufnahme-/Erzeugungs-
            // zeit), nicht aus dem Moment des Abholens — sonst bekommen
            // stoßweise ankommende Bilder (WebRTC/Netz) aufgestaute bzw.
            // übersprungene Indizes. Unplausibler PTS → wie bisher Wallclock.
            let from_pts = index_timebase_enabled()
                .then(|| pts_index(context, app_sink, &sample, grain_rate, last_written, 1, PTS_INDEX_MAX_AHEAD, PTS_INDEX_MAX_BEHIND))
                .flatten();
            kind = if from_pts.is_some() { TimeOrigin::Pts } else { TimeOrigin::Clock };
            from_pts.unwrap_or_else(|| context.instance.get_current_index(grain_rate))
        }) else {
            // Ratschen-Boden eilt der Wallclock um mehr als
            // `MAX_RATCHET_AHEAD_STEPS` voraus (s. dortige Doku) — dieses
            // Sample verwerfen statt den Vorsprung weiter zu vergrößern,
            // `last_written` bleibt unverändert, die Wallclock holt von
            // selbst auf.
            continue;
        };

        time_note.note(kind);
        let steps = delay.min(crate::timebase::MAX_DELAY_STEPS) as u32;
        if steps == 0 && delayed.next_in(std::time::Instant::now()).is_none() {
            publish(this_index, buffer.pts(), map.as_slice());
        } else {
            delayed.push(std::time::Instant::now() + period * steps, (this_index, buffer.pts(), map.as_slice().to_vec()));
        }

        last_written = Some(this_index);
    }
}

/// Liest die per [`ReferenceTimestampMeta`](gst::ReferenceTimestampMeta)
/// mitgeführte TAI-Ursprungszeit (falls vorhanden, s.
/// [`tai_reference_caps`]) und rechnet sie zurück in einen Grain-/Sample-
/// Index — `None`, wenn keine solche Meta anliegt (z. B. Ausgang eines
/// Mixers/einer Testquelle) oder die Umrechnung fehlschlägt.
fn origin_index_from_buffer(
    context: &Arc<MxlContext>,
    buffer: &gst::BufferRef,
    reference_caps: &gst::Caps,
    rate: &mxl_sys::Rational,
) -> Option<u64> {
    let meta = buffer.meta::<gst::ReferenceTimestampMeta>()?;
    if meta.reference() != reference_caps.as_ref() {
        return None;
    }
    context
        .instance
        .timestamp_to_index(meta.timestamp().nseconds(), rate)
        .ok()
}

/// Grain-Index, aus dem ein Puffer ursprünglich stammt (Ursprungs-Meta des Eingangs); `None` ohne Meta.
pub fn buffer_origin_index(context: &Arc<MxlContext>, buffer: &gst::BufferRef, rate_num: i64, rate_den: i64) -> Option<u64> {
    origin_index_from_buffer(context, buffer, &tai_reference_caps(), &mxl_sys::Rational { numerator: rate_num, denominator: rate_den })
}

impl Output for MxlVideoOutput {
    fn set_active(&self, active: bool) {
        self.valve.set_property("drop", !active);
    }

    fn is_active(&self) -> bool {
        !self.valve.property::<bool>("drop")
    }
}

/// Fragt ab, wann ein Flow zuletzt gelesen wurde (MXL: `FlowRuntimeInfo::lastReadTime`). Die Abfrage selbst zählt nicht als Lesen.
pub struct ReadWatch {
    context: Arc<MxlContext>,
    reader: mxl::GrainReader,
}

impl ReadWatch {
    pub fn new(context: Arc<MxlContext>, flow_id: &str) -> Result<ReadWatch, String> {
        let reader = context.instance.create_flow_reader(flow_id).map_err(|e| format!("create_flow_reader({flow_id}): {e}"))?;
        let reader = reader.to_grain_reader().map_err(|e| format!("to_grain_reader: {e}"))?;
        Ok(ReadWatch { context, reader })
    }

    /// Zeit seit dem letzten erfolgreichen Lesen; `None`, wenn nicht feststellbar.
    pub fn since_read(&self) -> Option<Duration> {
        let info = self.reader.get_runtime_info().ok()?;
        Some(Duration::from_nanos(self.context.instance.get_time().saturating_sub(info.lastReadTime)))
    }
}

/// Tuning von [`MxlVideoOutput::gate_on_consumers`].
const GATE_POLL: Duration = Duration::from_millis(500);
/// Ein Leser gilt als aktiv, wenn `lastReadTime` jünger ist als dies.
const GATE_CONSUMER_FRESH_NS: u64 = 3_000_000_000;
/// So lange ohne Leser, bevor der Ausgang geparkt wird (Hysterese gegen
/// kurze Lücken, z. B. Leser-Neustart).
const GATE_IDLE_BEFORE_PARK_NS: u64 = 10_000_000_000;
/// Geparkt: alle `GATE_PULSE_EVERY` wird das Ventil für `GATE_PULSE_LEN`
/// geöffnet. MXL-Leser berühren die `access`-Datei (→ `lastReadTime`) nur
/// nach einem ERFOLGREICHEN Grain-Read — ohne diese Impulse könnte ein neuer
/// Leser gegen einen stillstehenden Schreiber nie lesen und der Ausgang
/// würde nie wieder aktiviert.
const GATE_PULSE_EVERY: Duration = Duration::from_secs(2);
const GATE_PULSE_LEN: Duration = Duration::from_millis(500);

impl MxlVideoOutput {
    /// Aktiviert den Ausgang nur, solange jemand den Flow liest (MXL 1.1:
    /// `FlowRuntimeInfo::lastReadTime`, vom Domain-Watcher des Schreibers aus
    /// der `access`-Datei der Leser gepflegt). Ohne Leser wird das Ventil
    /// (sitzt VOR Skalierung/Konvertierung) geschlossen und spart deren CPU;
    /// kurze Impulse (`GATE_PULSE_*`) erlauben einem neuen Leser den Anlauf.
    /// Der Aufrufer sollte vorher `set_active(true)` gesetzt haben; der
    /// Thread endet mit dem Ausgang (`running`).
    pub fn gate_on_consumers(&self, context: Arc<MxlContext>, flow_id: &str) -> Result<(), String> {
        let reader = context
            .instance
            .create_flow_reader(flow_id)
            .map_err(|e| format!("gate: create_flow_reader({flow_id}): {e}"))?
            .to_grain_reader()
            .map_err(|e| format!("gate: to_grain_reader: {e}"))?;
        let valve = self.valve.clone();
        let running = self.running.clone();
        let parked = self.gate_parked.clone();
        let ctl = omp_portstat::flowctl::handle(flow_id);
        thread::spawn(move || {
            let mut idle_since: Option<u64> = None;
            let mut last_pulse = std::time::Instant::now();
            let mut pulse_open_until: Option<std::time::Instant> = None;
            while running.load(Ordering::Relaxed) {
                thread::sleep(GATE_POLL);
                if ctl.target().is_some() {
                    parked.store(false, Ordering::Relaxed);
                    valve.set_property("drop", false);
                    continue;
                }
                let Ok(info) = reader.get_runtime_info() else { continue };
                let now = context.instance.get_time();
                let fresh = now.saturating_sub(info.lastReadTime) < GATE_CONSUMER_FRESH_NS;
                if fresh {
                    idle_since = None;
                    pulse_open_until = None;
                    if parked.swap(false, Ordering::Relaxed) {
                        eprintln!("omp-mediaio(mxl): Leser erkannt, Ausgang aktiv");
                    }
                    valve.set_property("drop", false);
                    continue;
                }
                let since = *idle_since.get_or_insert(now);
                if now.saturating_sub(since) < GATE_IDLE_BEFORE_PARK_NS {
                    continue;
                }
                if !parked.swap(true, Ordering::Relaxed) {
                    eprintln!("omp-mediaio(mxl): kein Leser, Ausgang geparkt");
                    valve.set_property("drop", true);
                    last_pulse = std::time::Instant::now();
                }
                if let Some(until) = pulse_open_until {
                    if std::time::Instant::now() >= until {
                        valve.set_property("drop", true);
                        pulse_open_until = None;
                    }
                } else if last_pulse.elapsed() >= GATE_PULSE_EVERY {
                    valve.set_property("drop", false);
                    pulse_open_until = Some(std::time::Instant::now() + GATE_PULSE_LEN);
                    last_pulse = std::time::Instant::now();
                }
            }
        });
        Ok(())
    }

    /// `true`, solange `gate_on_consumers` den Ausgang mangels Leser geparkt hat — Quellen, die selbst
    /// rechnen (z. B. omp-sign-avatar), sparen dann ihr Rendern.
    /// Meldet jedes geschriebene Bild (Grain-Index, PTS) — z. B. um einen Zeitcode-Grain auf denselben Index zu schreiben.
    pub fn set_frame_hook(&self, hook: FrameHook) {
        *self.frame_hook.lock().expect("lock poisoned") = Some(hook);
    }

    pub fn parked_handle(&self) -> Arc<AtomicBool> {
        self.gate_parked.clone()
    }

    /// Eigenständiger, klonbarer Griff auf das "media-ready"-Flag
    /// (`ARCHITECTURE.md` §5 Punkt 6) — für Aufrufer, deren
    /// `MxlVideoOutput`-Instanz nicht über die gesamte Prozesslaufzeit
    /// erreichbar bleibt (z. B. `omp-player`s `ActivePipeline`, die nur
    /// im Pipeline-Thread lebt), aber das Flag trotzdem von außen
    /// (`NodeConfig::media_ready`) abfragen muss.
    pub fn flowed_handle(&self) -> Arc<AtomicBool> {
        self.flowed.clone()
    }

    /// Griff auf den Liveness-Heartbeat des Schreib-Threads (s. Struct-
    /// Doku oben zu `heartbeat`) — für
    /// `omp_node_sdk::liveness::LivenessMonitor::register`.
    pub fn heartbeat_handle(&self) -> Arc<AtomicU64> {
        self.heartbeat.clone()
    }
}

impl crate::MediaFlow for MxlVideoOutput {
    fn has_flowed(&self) -> bool {
        self.flowed.load(Ordering::Relaxed)
    }
}

impl Drop for MxlVideoOutput {
    fn drop(&mut self) {
        self.running.store(false, Ordering::Relaxed);
    }
}

pub fn audio_flow_def(flow_id: &str, label: &str, sample_rate: u32, channel_count: u32) -> String {
    // Struktur 1:1 nach third_party/mxl/lib/tests/data/audio_flow.json
    // (offizielles Beispiel) — kein Rätselraten über MXLs Audio-Flow-
    // Schema. Audio ist bei MXL ein **"continuous"**-Flow (Sample-Ring-
    // Buffer), kein "discrete"-Grain-Flow wie Video (`third_party/mxl/
    // docs/Architecture.md`: "Discrete ringbuffers are used for granular
    // data types such as video ... Continuous ringbuffers are used for
    // audio") — deshalb kein `grain_rate`-Feld, sondern `sample_rate`,
    // und `to_samples_writer()` statt `to_grain_writer()` beim Öffnen
    // (`MxlAudioOutput::new` unten).
    serde_json::json!({
        "id": flow_id,
        "label": label,
        "description": format!("OpenMediaPlatform: {label}"),
        "tags": {
            "urn:x-nmos:tag:grouphint/v1.0": [crate::group::tag_value("Audio", flow_id)],
        },
        "format": "urn:x-nmos:format:audio",
        "parents": [],
        "media_type": "audio/float32",
        "sample_rate": {
            "numerator": sample_rate,
            "denominator": 1,
        },
        "channel_count": channel_count,
        "bit_depth": 32,
    })
    .to_string()
}

fn audio_caps(sample_rate: u32, channels: u32, layout: &str) -> gst::Caps {
    // `layout=non-interleaved` (planar, ein Kanal nach dem anderen im
    // gemappten Buffer) passt direkt auf MXLs `channel_data_mut(channel)`-
    // Zugriff (`SamplesWriteAccess`, ein eigener Byte-Slice pro Kanal) —
    // kein manuelles Kanal-Deinterleaving nötig. `audiobuffersplit`
    // akzeptiert aber nur `layout=interleaved` (`gst-inspect-1.0
    // audiobuffersplit`, Sink- **und** Src-Pad-Template) — deshalb hier
    // parametrisiert statt fest verdrahtet: interleaved bis inklusive
    // `audiobuffersplit`, non-interleaved erst danach (s.
    // `MxlAudioOutput::new`).
    gst::Caps::builder("audio/x-raw")
        .field("format", "F32LE")
        .field("rate", sample_rate as i32)
        .field("channels", channels as i32)
        .field("layout", layout)
        .build()
}

/// Caps des Lese-`appsrc`: wie [`audio_caps`], bei mehr als 2 Kanälen aber mit
/// `channel-mask=0` (unpositioniert). Ohne Maske lehnt das nachfolgende `audioconvert`
/// jeden Flow mit mehr als 2 Kanälen ab ("no channel-mask property given") — ein
/// 5.1-Flow war so für keinen Leser nutzbar. Der Schreibpfad bleibt unverändert,
/// weil dort die vorgelagerte Kette die Kanalmaske bestimmt.
fn reader_audio_caps(sample_rate: u32, channels: u32) -> gst::Caps {
    let mut caps = audio_caps(sample_rate, channels, "interleaved");
    if channels > 2 {
        caps.make_mut().structure_mut(0).expect("audio caps structure").set("channel-mask", gst::Bitmask::new(0));
    }
    caps
}

/// MXL-Audio-Ausgang, Pendant zu [`MxlVideoOutput`] für **continuous**-
/// Flows (s. `audio_flow_def`). `audiobuffersplit` erzwingt eine feste
/// Blockgröße (`output-buffer-duration` 1/100 = 10ms, gleicher Batch-Wert
/// wie der Default im offiziellen `mxl`-Rust-Beispiel
/// `rust/mxl/examples/flow-writer.rs::write_samples`, dessen Aufruf-Muster
/// — `open_samples(index, batch_size)`, danach `index += batch_size` —
/// hier 1:1 übernommen wird, nur mit echten Pipeline-Samples statt
/// synthetischer Testbytes) — ohne feste Blockgröße hätte jeder
/// `appsink`-Pull eine andere Byteanzahl, `open_samples` erwartet aber
/// eine pro Batch vorab bekannte `count`.
pub struct MxlAudioOutput {
    valve: gst::Element,
    running: Arc<AtomicBool>,
    flowed: Arc<AtomicBool>,
    /// S. `MxlVideoOutput::heartbeat`.
    heartbeat: Arc<AtomicU64>,
}

impl MxlAudioOutput {
    /// Unverändertes Verhalten aller bisherigen Aufrufer, s. `MxlVideoOutput::new`.
    #[allow(clippy::too_many_arguments)]
    pub fn new(
        pipeline: &gst::Pipeline,
        upstream: &gst::Element,
        context: Arc<MxlContext>,
        flow_id: &str,
        label: &str,
        sample_rate: u32,
        channels: u32,
    ) -> Result<Self, String> {
        Self::new_impl(pipeline, upstream, context, flow_id, label, sample_rate, channels, false)
    }

    /// S. `MxlVideoOutput::new_paced` (Nachtrag 160, 2026-08-21).
    #[allow(clippy::too_many_arguments)]
    pub fn new_paced(
        pipeline: &gst::Pipeline,
        upstream: &gst::Element,
        context: Arc<MxlContext>,
        flow_id: &str,
        label: &str,
        sample_rate: u32,
        channels: u32,
    ) -> Result<Self, String> {
        Self::new_impl(pipeline, upstream, context, flow_id, label, sample_rate, channels, true)
    }

    #[allow(clippy::too_many_arguments)]
    fn new_impl(
        pipeline: &gst::Pipeline,
        upstream: &gst::Element,
        context: Arc<MxlContext>,
        flow_id: &str,
        label: &str,
        sample_rate: u32,
        channels: u32,
        paced: bool,
    ) -> Result<Self, String> {
        let audioconvert = gst::ElementFactory::make("audioconvert")
            .build()
            .map_err(|e| format!("audioconvert: {e}"))?;
        let audioresample = gst::ElementFactory::make("audioresample")
            .build()
            .map_err(|e| format!("audioresample: {e}"))?;
        let caps = gst::ElementFactory::make("capsfilter")
            .property("caps", audio_caps(sample_rate, channels, "interleaved"))
            .build()
            .map_err(|e| format!("capsfilter(audio): {e}"))?;
        let split = gst::ElementFactory::make("audiobuffersplit")
            .property("output-buffer-duration", gst::Fraction::new(1, 100))
            .build()
            .map_err(|e| format!("audiobuffersplit: {e}"))?;
        // Erst nach `audiobuffersplit` auf non-interleaved wandeln (s.
        // `audio_caps`-Kommentar) — eigener `audioconvert`, weil der
        // erste bereits für Format/Kanalzahl gebraucht wird und
        // `audiobuffersplit` zwischen beiden ausschließlich interleaved
        // akzeptiert.
        let planar_convert = gst::ElementFactory::make("audioconvert")
            .build()
            .map_err(|e| format!("audioconvert (planar): {e}"))?;
        let planar_caps = gst::ElementFactory::make("capsfilter")
            .property(
                "caps",
                audio_caps(sample_rate, channels, "non-interleaved"),
            )
            .build()
            .map_err(|e| format!("capsfilter(audio planar): {e}"))?;
        // Kein `.name(...)`: die feste Bezeichnung "mxl_audio_output_valve"
        // war live gefundener Bug (Nutzerwunsch 2026-07-29, Solo/PFL-
        // Monitor-Bus, `omp-audio-mixer`) — ein Node mit ZWEI
        // `MxlAudioOutput`s in derselben Pipeline (Programm- + Monitor-
        // Ausgang) ließ `pipeline.add()` beim zweiten mit "Failed to add
        // element" scheitern (GStreamer erlaubt keine zwei gleichnamigen
        // Elemente in einer Bin). Der Name wurde nirgends per
        // `get_by_name` nachgeschlagen, ohne ihn vergibt GStreamer
        // automatisch eindeutige Namen (`valve0`, `valve1`, …).
        let valve = gst::ElementFactory::make("valve")
            .property("drop", true)
            .build()
            .map_err(|e| format!("valve: {e}"))?;
        // `sync`/`paced`: s. `MxlVideoOutput::new_impl`-Kommentar (gleicher
        // Fund/gleiche Begründung, `async` bleibt hier für BEIDE Zweige
        // unangetastet auf dem Standard `true` — dieser Appsink hatte nie
        // ein explizites `async=false`, der K5-Teil-1-Fund betraf nur den
        // Video-Zweig).
        // max-buffers 50 (500 ms) statt 4 (Nachtrag 271, per Audio-Harness
        // gemessen): nach einem Netz-Stau kommen ~12 Blöcke à 10 ms auf
        // einmal; bei 4 verwarf der Appsink die ältesten, bevor
        // `write_audio_loop` sie abholte — Lücken im Sample-Index, beim
        // Leser als veraltete Ringpuffer-Daten hörbar (Knacken). Ein Block
        // hat ~2 kB je Kanal, der Puffer kostet praktisch nichts;
        // `drop=true` bleibt als Schutz gegen einen hängenden Schreib-Thread.
        let appsink = gst::ElementFactory::make("appsink")
            .property("sync", paced)
            .property("max-buffers", 50u32)
            .property("drop", true)
            .build()
            .map_err(|e| format!("appsink: {e}"))?;

        pipeline
            .add(&audioconvert)
            .and_then(|()| pipeline.add(&audioresample))
            .and_then(|()| pipeline.add(&caps))
            .and_then(|()| pipeline.add(&split))
            .and_then(|()| pipeline.add(&planar_convert))
            .and_then(|()| pipeline.add(&planar_caps))
            .and_then(|()| pipeline.add(&valve))
            .and_then(|()| pipeline.add(&appsink))
            .map_err(|e| format!("add mxl audio output elements: {e}"))?;

        gst::Element::link_many([
            upstream,
            &audioconvert,
            &audioresample,
            &caps,
            &split,
            &planar_convert,
            &planar_caps,
            &valve,
            &appsink,
        ])
        .map_err(|e| format!("link mxl audio output chain: {e}"))?;

        // Gleicher Verwaisungs-Schutz wie `MxlVideoInput::new` (s. dort).
        let cleanup_partial = || {
            for el in [
                &audioconvert,
                &audioresample,
                &caps,
                &split,
                &planar_convert,
                &planar_caps,
                &valve,
                &appsink,
            ] {
                let _ = el.set_state(gst::State::Null);
                let _ = pipeline.remove(el);
            }
        };

        let flow_def = audio_flow_def(flow_id, label, sample_rate, channels);
        let (samples_writer, was_created) = match crate::flowwriter::open(&context.instance, &flow_def, |w| w.to_samples_writer()) {
            Ok(w) => w,
            Err(e) => {
                cleanup_partial();
                return Err(format!("create_flow_writer(audio): {e}"));
            }
        };
        if !was_created {
            eprintln!("omp-mediaio(mxl): reusing existing audio flow {flow_id}");
        }

        let sample_rate_r = mxl_sys::Rational {
            numerator: sample_rate as i64,
            denominator: 1,
        };
        let batch_size = (sample_rate / 100).max(1) as u64;

        let running = Arc::new(AtomicBool::new(true));
        let running_thread = running.clone();
        let flowed = Arc::new(AtomicBool::new(false));
        let flowed_thread = flowed.clone();
        let heartbeat = Arc::new(AtomicU64::new(0));
        let heartbeat_thread = heartbeat.clone();
        let app_sink: gst_app::AppSink = match appsink.clone().dynamic_cast::<gst_app::AppSink>() {
            Ok(a) => a,
            Err(_) => {
                cleanup_partial();
                return Err("appsink: cast to AppSink failed".to_string());
            }
        };

        let time_note = TimeNote::new(&context.domain, flow_id);
        let port = omp_portstat::register("out", flow_id);
        named_thread("mxl-audio-out", move || {
            write_audio_loop(
                &port,
                time_note,
                &context,
                samples_writer,
                &sample_rate_r,
                batch_size,
                channels as usize,
                &app_sink,
                &running_thread,
                &flowed_thread,
                &heartbeat_thread,
            );
        });

        Ok(MxlAudioOutput {
            valve,
            running,
            flowed,
            heartbeat,
        })
    }
}

#[allow(clippy::too_many_arguments)]
fn write_audio_loop(
    port: &omp_portstat::PortStat,
    mut time_note: TimeNote,
    context: &Arc<MxlContext>,
    mut samples_writer: crate::flowwriter::Switch<mxl::SamplesWriter>,
    sample_rate: &mxl_sys::Rational,
    batch_size: u64,
    channels: usize,
    app_sink: &gst_app::AppSink,
    running: &Arc<AtomicBool>,
    flowed: &Arc<AtomicBool>,
    heartbeat: &Arc<AtomicU64>,
) {
    let reference_caps = tai_reference_caps();
    let mut last_written: Option<u64> = None;
    let mut gaps = crate::gapfill::SampleGaps::default();
    // S. `write_loop`-Kommentar (Nachtrag 161).
    let mut consecutive_eos_polls: u32 = 0;
    while running.load(Ordering::Relaxed) {
        heartbeat.fetch_add(1, Ordering::Relaxed);
        let polled = std::time::Instant::now();
        let sample = match app_sink.try_pull_sample(gst::ClockTime::from_mseconds(200)) {
            Some(sample) => sample,
            // Gleicher Fund/gleiche Begründung wie in `write_loop` oben,
            // inkl. `last_written.is_some()`-Zusatzbedingung, Schlafen-
            // statt-`break` UND Appsink-Selbst-Flush (Nachtrag 155), UND
            // die Aufeinanderfolge-Schwelle gegen den Preroll-Fenster-Fund
            // (Nachtrag 161).
            None if last_written.is_some() && app_sink.is_eos() => {
                consecutive_eos_polls += 1;
                if consecutive_eos_polls >= 5 {
                    if let Some(sink_pad) = app_sink.static_pad("sink") {
                        let _ = sink_pad.send_event(gst::event::FlushStart::new());
                        let _ = sink_pad.send_event(gst::event::FlushStop::new(true));
                    }
                    consecutive_eos_polls = 0;
                }
                std::thread::sleep(std::time::Duration::from_millis(200));
                continue;
            }
            None => {
                consecutive_eos_polls = 0;
                // Steht die Pipeline (Fehler/EOS vor dem ersten Bild, Appsink nicht gestartet), kehrt `try_pull_sample`
                // sofort zurück: ohne Pause lief dieser Thread dauerhaft mit 100 % CPU (Befund 2026-11-26).
                if polled.elapsed() < std::time::Duration::from_millis(20) {
                    std::thread::sleep(std::time::Duration::from_millis(20));
                }
                continue;
            }
        };
        consecutive_eos_polls = 0;
        let Some(buffer) = sample.buffer() else {
            continue;
        };
        let Ok(map) = buffer.map_readable() else {
            eprintln!("omp-mediaio(mxl): audio buffer map_readable failed, dropping batch");
            continue;
        };
        let bytes = map.as_slice();
        let bytes_per_channel = bytes.len() / channels.max(1);

        // Gleiches Prinzip wie im Video-Schreibpfad (`write_loop`), über
        // dieselbe `compute_write_index` (s. dortige Doku für die
        // Ratschen-Cap/Nachtrag-226-Audio-Freilauf-Historie) — `step` ist
        // hier `batch_size` statt `1`, Audio kennt (noch) kein
        // `output_delay`, daher fest `0`.
        let origin_index =
            origin_index_from_buffer(context, buffer, &reference_caps, sample_rate);
        let mut kind = TimeOrigin::Origin;
        let Some(this_index) = compute_write_index(origin_index, last_written, batch_size, false, || {
            // Zeitbasis (Nachtrag 271), wie write_loop: Sample-Index aus dem
            // PTS (1 s voraus / 10 s zurück plausibel), sonst Wallclock.
            let rate_hz = (sample_rate.numerator / sample_rate.denominator.max(1)).max(1) as u64;
            let from_pts = index_timebase_enabled()
                .then(|| pts_index(context, app_sink, &sample, sample_rate, last_written, batch_size, rate_hz, rate_hz * 10))
                .flatten();
            kind = if from_pts.is_some() { TimeOrigin::Pts } else { TimeOrigin::Clock };
            from_pts.unwrap_or_else(|| context.instance.get_current_index(sample_rate))
        }) else {
            continue;
        };

        time_note.note(kind);
        if mxl_debug() {
            let n = (bytes_per_channel / 4) as u64;
            let jump = last_written.map(|l| this_index as i64 - (l + batch_size) as i64);
            if n != batch_size || jump.is_some_and(|j| j != 0) {
                eprintln!("MXLDBG audio batch n={n} (soll {batch_size}) index-Sprung={jump:?} pts={:?}", buffer.pts());
            }
        }
        let Some((writer, replaced)) = samples_writer.writer() else {
            // Angehalten (IS-05): Daten verwerfen, die Zeitbasis läuft weiter.
            last_written = Some(this_index);
            continue;
        };
        if replaced {
            gaps = Default::default();
        }
        gaps.fill(writer, this_index);
        match writer.open_block(this_index, batch_size as usize) {
            Ok(mut access) => {
                for channel in 0..access.channels().min(channels) {
                    let Ok((dst_1, dst_2)) = access.channel_data_mut(channel) else {
                        continue;
                    };
                    let src_start = channel * bytes_per_channel;
                    let src_end = (src_start + bytes_per_channel).min(bytes.len());
                    let src = &bytes[src_start..src_end];
                    let n1 = dst_1.len().min(src.len());
                    dst_1[..n1].copy_from_slice(&src[..n1]);
                    let remaining = &src[n1..];
                    let n2 = dst_2.len().min(remaining.len());
                    dst_2[..n2].copy_from_slice(&remaining[..n2]);
                }
                let levels: Vec<(&[u8], &[u8])> = bytes.chunks_exact(bytes_per_channel.max(1)).map(|c| (c, &[][..])).collect();
                port.audio(&levels);
                match access.commit() {
                    Ok(()) => {
                        port.unit(this_index, batch_size, false);
                        flowed.store(true, Ordering::Relaxed);
                        gaps.wrote(this_index, batch_size as usize);
                    }
                    Err(e) => {
                        port.rejected(this_index, batch_size);
                        eprintln!("omp-mediaio(mxl): commit samples at {this_index} failed: {e}");
                    }
                }
            }
            Err(e) => {
                port.rejected(this_index, batch_size);
                eprintln!("omp-mediaio(mxl): open_samples {this_index} failed: {e}");
            }
        }

        last_written = Some(this_index);
    }
}

impl Output for MxlAudioOutput {
    fn set_active(&self, active: bool) {
        self.valve.set_property("drop", !active);
    }

    fn is_active(&self) -> bool {
        !self.valve.property::<bool>("drop")
    }
}

impl MxlAudioOutput {
    /// S. `MxlVideoOutput::flowed_handle`.
    pub fn flowed_handle(&self) -> Arc<AtomicBool> {
        self.flowed.clone()
    }

    /// S. `MxlVideoOutput::heartbeat_handle`.
    pub fn heartbeat_handle(&self) -> Arc<AtomicU64> {
        self.heartbeat.clone()
    }
}

impl crate::MediaFlow for MxlAudioOutput {
    fn has_flowed(&self) -> bool {
        self.flowed.load(Ordering::Relaxed)
    }
}

impl Drop for MxlAudioOutput {
    fn drop(&mut self) {
        self.running.store(false, Ordering::Relaxed);
    }
}

/// Format, in dem [`MxlVideoInput`] seine Bilder an die Pipeline gibt. Alles außer `V210` wandelt der Lese-Thread direkt aus dem
/// gemeinsamen Speicher um (s. [`crate::v210`]): ein Durchgang statt Kopie plus `videoconvert`, bitgleiches Ergebnis.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ReadFormat {
    /// Unverändert (Kopie des Grains).
    V210,
    Ayuv,
    Y42b,
    /// Nur die Helligkeit als GRAY8, von 16…235 auf 0…255 aufgeweitet: die Key-Ebene eines Fill+Key-Paars als Alpha.
    KeyGray8,
}

impl ReadFormat {
    fn gst_name(self) -> &'static str {
        match self {
            Self::V210 => "v210",
            Self::Ayuv => "AYUV",
            Self::Y42b => "Y42B",
            Self::KeyGray8 => "GRAY8",
        }
    }

    fn frame_size(self, w: usize, h: usize) -> usize {
        match self {
            Self::V210 => crate::v210::frame_size(w, h),
            Self::Ayuv => w * h * 4,
            Self::Y42b => crate::v210::y42b_layout(w, h).2,
            Self::KeyGray8 => w.next_multiple_of(4) * h,
        }
    }

    fn convert(self, grain: &[u8], dst: &mut [u8], w: usize, h: usize) {
        match self {
            // Unverändert: `read_frame` kopiert ohne Umweg über den Puffervorrat.
            Self::V210 => {}
            Self::Ayuv => crate::v210::to_ayuv(grain, dst, w),
            Self::Y42b => crate::v210::to_y42b(grain, dst, w, h),
            Self::KeyGray8 => crate::v210::to_key_gray8(grain, dst, w),
        }
    }
}

/// MXL-Video-Eingang: Thread liest Grains und schiebt sie in ein `appsrc
/// do-timestamp=true` (dieselbe Rolle wie PIPELINE CONTROLLERs
/// `intervideosrc … do-timestamp=true` — verwirft die ursprüngliche
/// Grain-Herkunftszeit und stempelt stattdessen mit der Laufzeit der
/// lesenden Pipeline neu, siehe `docs/decisions.md` 2026-07-09 zur
/// offenen Timestamp-Frage), danach `videoconvert ! videoscale !
/// videorate` zur weiteren Verarbeitung durch den Aufrufer.
pub struct MxlVideoInput {
    pub tail: gst::Element,
    /// Alle von diesem Eingang selbst zur Pipeline hinzugefügten Elemente
    /// (`appsrc`/`videoconvert`/`videoscale`/`videorate` = `tail`, in
    /// Verkettungsreihenfolge) — live gefunden (Kapitel 15 Teil 3
    /// Ergänzung, `docs/decisions.md`): `Drop` setzt bislang nur das
    /// Lese-Thread-Stop-Flag, entfernt aber keines dieser vier Elemente
    /// aus der Pipeline. Unschädlich, solange jeder Aufrufer
    /// `MxlVideoInput` ausschließlich beim Abbau der **ganzen** Pipeline
    /// fallen lässt (der Bin-Dispose reißt dann alles mit) — brach aber
    /// nachweislich (unbegrenzt wachsender Speicherverbrauch, per RSS-
    /// Messung bestätigt, sogar nach nur einem einzigen Vorgang noch
    /// weiterwachsend) an der ersten Stelle, die einen einzelnen Eingang
    /// **innerhalb** einer weiterlaufenden Pipeline chirurgisch ersetzt
    /// (`omp-switcher`s Kapitel-15-Teil-3-Auflösungs-Hot-Swap). Exakt
    /// dasselbe Feld/Muster wie [`MxlAudioInput::elements`] (dortige Doku
    /// nannte dieses Bedürfnis für `omp-audio-mixer` bereits explizit,
    /// nur `MxlVideoInput` hatte es bis jetzt nicht gebraucht) — der
    /// Aufrufer ist dafür verantwortlich, bei einer chirurgischen
    /// Entfernung jedes Element hier selbst auf `Null` zu setzen und aus
    /// der Pipeline zu entfernen, nicht nur `MxlVideoInput` fallen zu
    /// lassen.
    pub elements: Vec<gst::Element>,
    /// Native Bildgröße des gelesenen Flows (aus der Flow-Definition; der
    /// `appsrc` ist auf genau diese Größe festgelegt). Aufrufer können damit
    /// die Skalierung gezielt NACH der Konvertierung in ein billiges Format
    /// legen, statt sie GStreamers Caps-Verhandlung zu überlassen: ohne
    /// Festlegung skaliert das erste `videoscale` dieser Kette das rohe
    /// v210-Bild auf die Zielgröße (langsamer Pfad) und die Konvertierung
    /// zu RGBA läuft danach auf der vollen Zielgröße.
    pub width: u32,
    pub height: u32,
    /// Bildrate des gelesenen Flows (`grain_rate` der Flow-Definition) — damit ein
    /// Aufrufer prüfen kann, ob überhaupt eine Ratenwandlung nötig ist.
    pub framerate_numerator: u32,
    pub framerate_denominator: u32,
    running: Arc<AtomicBool>,
    flowed: Arc<AtomicBool>,
    /// S. `MxlVideoOutput::heartbeat`.
    heartbeat: Arc<AtomicU64>,
    gate: Arc<GateStats>,
    /// Obergrenze der weitergereichten Bilder/s (0 = volle Flow-Rate).
    /// Der Lese-Thread überspringt überzählige Grains VOR der Kopie nach
    /// GStreamer (~3,5 MB je 720p-v210-Bild) — für Vorschau-Verbraucher.
    pub max_fps: Arc<std::sync::atomic::AtomicI32>,
    hold: Arc<AtomicBool>,
}

impl MxlVideoInput {
    /// `true` hält den Bildfluss an: der Leser läuft im Takt mit, kopiert und wandelt aber nichts. Danach hat der Strom eine
    /// Zeitlücke — der Aufrufer begrenzt `max-duplication-time` an `tail` (`videorate`), sonst füllt es sie mit Wiederholungen.
    pub fn hold_handle(&self) -> Arc<AtomicBool> {
        self.hold.clone()
    }

    /// Für reine Anzeigezweige (Viewer-Vorschau): `videorate` gibt jedes Bild sofort weiter. Ohne `drop-only` hält es ein Bild
    /// fest, bis das nächste kommt (eine Periode Zusatzlatenz, bei 5 Bildern/s 200 ms; gemessen 2026-12-02). Nicht für Zweige,
    /// die ein lückenloses Taktraster brauchen (Mischer, Ausgänge).
    pub fn emit_immediately(&self) {
        self.tail.set_property("drop-only", true);
    }

    /// Baut die interne Lesekette, verlinkt sie intern UND zieht sie
    /// sofort auf den Zustand der Eltern-Pipeline hoch (`activate()`
    /// unten, s. dortige Doku). Für einen chirurgischen Hot-Swap in eine
    /// bereits `PLAYING`-Pipeline (der Aufrufer verlinkt `tail` danach
    /// selbst extern) **NICHT** diese Funktion verwenden, sondern
    /// [`Self::new_unsynced`] + eigene externe Verlinkung + `activate()`
    /// — s. dortige Doku (`docs/decisions.md` Nachtrag 272).
    pub fn new(
        pipeline: &gst::Pipeline,
        context: Arc<MxlContext>,
        flow_id: &str,
    ) -> Result<Self, String> {
        let input = Self::new_unsynced(pipeline, context, flow_id)?;
        if let Err(e) = input.activate() {
            // Gleicher Aufräum-Zwang wie `new_unsynced`s `cleanup_partial`
            // (Nachtrag 51/58 OOM-Bug) — `input.elements` sind zu diesem
            // Zeitpunkt bereits zur Pipeline hinzugefügt.
            for el in &input.elements {
                let _ = el.set_state(gst::State::Null);
                let _ = pipeline.remove(el);
            }
            return Err(e);
        }
        Ok(input)
    }

    /// Wie [`Self::new`], aber OHNE die interne Kette
    /// (`appsrc`/`videoconvert`/`videoscale`/`videorate`) auf den
    /// Zustand der Eltern-Pipeline zu ziehen — der Aufrufer MUSS `tail`
    /// erst vollständig extern verlinken (und, falls er selbst weitere
    /// Elemente dazwischenhängt, auch DIESE) und ERST DANACH
    /// [`Self::activate`] aufrufen.
    ///
    /// **Live gefundener Bug (`docs/decisions.md` Nachtrag 272):** die
    /// alte, einphasige `new()` zog die interne Kette schon VOR der
    /// Rückgabe auf `PLAYING` hoch (nötig, damit zur Laufzeit
    /// hinzugefügte Elemente nicht für immer in `NULL` hängen bleiben,
    /// s. `activate()`-Doku) — bei einem Aufrufer, der `tail` ERST NACH
    /// `new()`s Rückkehr extern verlinkt (`omp-webrtc-gateway::monitor`,
    /// strukturell auch `omp-switcher`/`omp-video-mixer-me`/
    /// `omp-audio-mixer`), konnte `appsrc`s eigener, durch die PLAYING-
    /// Aktivierung sofort gestarteter Streaming-Task in diesem
    /// Zeitfenster bereits zu pushen beginnen, BEVOR die externe
    /// Verlinkung existierte: `gst_base_src_loop` meldet dann
    /// `not-linked` und stellt den Task DAUERHAFT ein, sobald ein
    /// echter Datenpuffer (nicht nur ein Sticky-Event) auf den noch
    /// unverlinkten Pad trifft — reproduzierbar am `omp-webrtc-gateway`-
    /// WHEP-Monitor (0 Video-RTP), live per `GST_DEBUG=appsrc:6,
    /// GST_PADS:5,basesrc:5` bestätigt. Gleicher Grundmechanismus wie
    /// der bereits gefixte Tee-Pad-Race (Nachtrag 250), nur auf der
    /// Lese- statt der Sende-Seite. Zwei-Phasen-Aufteilung ist der
    /// GStreamer-eigene Weg ("Dynamically Changing the Pipeline": erst
    /// verlinken, dann auf den Ziel-Zustand ziehen).
    pub fn new_unsynced(
        pipeline: &gst::Pipeline,
        context: Arc<MxlContext>,
        flow_id: &str,
    ) -> Result<Self, String> {
        let group = context.sync_group.clone();
        Self::new_unsynced_in_group(pipeline, context, flow_id, group)
    }

    /// Wie [`Self::new_unsynced`], aber mit ausdrücklich gewählter
    /// Synchronization-Group (`None` = kein Tor) statt der des Kontexts —
    /// für gezielte Paare (z. B. Keyer Fill+Key im `omp-video-mixer-me`,
    /// Kapitel 30.4), ohne alle anderen Eingänge desselben Kontexts zu
    /// koppeln. Gruppe aus [`MxlContext::create_sync_group`].
    pub fn new_unsynced_in_group(
        pipeline: &gst::Pipeline,
        context: Arc<MxlContext>,
        flow_id: &str,
        group: Option<Arc<mxl::SyncGroup>>,
    ) -> Result<Self, String> {
        Self::new_unsynced_converted(pipeline, context, flow_id, group, |_, _| ReadFormat::V210)
    }

    /// Wie [`Self::new_unsynced`], das Ausgabeformat wählt `format(Breite, Höhe)` nach der Größe des Flows.
    pub fn new_unsynced_as(
        pipeline: &gst::Pipeline,
        context: Arc<MxlContext>,
        flow_id: &str,
        format: impl FnOnce(u32, u32) -> ReadFormat,
    ) -> Result<Self, String> {
        let group = context.sync_group.clone();
        Self::new_unsynced_converted(pipeline, context, flow_id, group, format)
    }

    /// Wie [`Self::new_unsynced_in_group`], das Ausgabeformat wählt `format(Breite, Höhe)` nach der Größe des Flows.
    pub fn new_unsynced_converted(
        pipeline: &gst::Pipeline,
        context: Arc<MxlContext>,
        flow_id: &str,
        group: Option<Arc<mxl::SyncGroup>>,
        format: impl FnOnce(u32, u32) -> ReadFormat,
    ) -> Result<Self, String> {
        let flow_def_json = context
            .instance
            .get_flow_def(flow_id)
            .map_err(|e| format!("get_flow_def({flow_id}): {e}"))?;
        let flow_def: serde_json::Value = serde_json::from_str(&flow_def_json)
            .map_err(|e| format!("flow_def JSON parsen: {e}"))?;
        // HDR-Kennzeichnung (Kapitel 79): abweichende Quelle melden, nicht umrechnen.
        crate::colorimetry::warn_if_mismatch(flow_id, &crate::colorimetry::Colorimetry::from_fields(flow_def["colorspace"].as_str(), flow_def["transfer_characteristic"].as_str()));
        let width = flow_def["frame_width"]
            .as_u64()
            .ok_or("flow_def: frame_width fehlt")? as u32;
        let height = flow_def["frame_height"]
            .as_u64()
            .ok_or("flow_def: frame_height fehlt")? as u32;
        let framerate_numerator = flow_def["grain_rate"]["numerator"]
            .as_i64()
            .ok_or("flow_def: grain_rate.numerator fehlt")?;
        let framerate_denominator = flow_def["grain_rate"]["denominator"]
            .as_i64()
            .ok_or("flow_def: grain_rate.denominator fehlt")?;
        let format = format(width, height);
        let mut caps = video_caps(width, height, framerate_numerator as u32, framerate_denominator as u32);
        if format != ReadFormat::V210 {
            caps.make_mut().set("format", format.gst_name());
            name_colors(&mut caps)?;
        }

        let appsrc = gst::ElementFactory::make("appsrc")
            .property("format", gst::Format::Time)
            .property("is-live", true)
            // Zeitbasis (Nachtrag 271): PTS kommt aus dem Grain-Index
            // (read_loop), nicht aus dem Ankunftsmoment.
            .property("do-timestamp", !index_timebase_enabled())
            .property("caps", caps)
            // Live gefundener OOM-Bug (Kapitel 15 Teil 3 Rest 2, `docs/
            // decisions.md` Nachtrag 58): ohne `leaky-type`/`max-buffers`
            // ist `appsrc`s interne Warteschlange trotz `max-bytes`
            // (Default 200000) NICHT wirklich begrenzt — `block=false`
            // (Default) bedeutet, `push_buffer` akzeptiert immer weiter,
            // `max-bytes` löst nur ein `need-data`/`enough-data`-Signal
            // aus, das `read_loop` unten nicht auswertet. Live per
            // GStreamer-eigenem Debug-Log bestätigt (`GST_DEBUG=appsrc:5`):
            // die interne Queue wuchs in einem beobachteten Fehlerfall
            // unbegrenzt weiter ("queue filled", weit über 200000 Bytes
            // hinaus), während stromabwärts kein einziger Puffer mehr
            // ankam — Ursache dafür (warum der interne Weiterleitungs-Task
            // in diesem Fall nicht lief) bleibt eine offene Frage für eine
            // künftige Sitzung, aber `leaky-type=upstream` (ältere,
            // bereits gepufferte Bilder verwerfen, nicht neue ablehnen —
            // für eine Live-Quelle ist das aktuellste Bild immer
            // interessanter als ein Bild-Rückstand) + ein kleines
            // `max-buffers` (5, identisch zur MXL-Ringpuffergröße dieses
            // Projekts) verhindern unabhängig von dieser noch offenen
            // Frage jedes unbegrenzte Wachstum: der Speicherverbrauch
            // dieser Warteschlange ist damit hart nach oben gedeckelt,
            // ein hängender Weiterleitungs-Task verliert im schlimmsten
            // Fall nur Bilder, nie mehr unbegrenzt Speicher.
            .property_from_str("leaky-type", "upstream")
            // Zeitbasis (Nachtrag 271): ein Grain wartet jetzt bis zu L
            // (adaptive Leselatenz, max. 1 s) auf seine Render-Zeit — die
            // Warteschlange muss diese Latenz fassen, sonst verwirft der
            // Leaky-`appsrc` NEUE Bilder (per Harness gemessen: bei L≈7
            // Perioden und früher max-buffers=5 ein wiederholtes Bild
            // alle ~200 ms). 1 s bei 30 fps + Reserve; bleibt eine harte
            // Obergrenze gegen unbegrenztes Wachstum (Nachtrag 58).
            .property("max-buffers", if index_timebase_enabled() { 40u64 } else { 5u64 })
            // …und `max-bytes` (Default 200 000 B) darf NICHT zusätzlich
            // greifen: schon ein 320×180-v210-Bild hat 161 kB, die Leaky-
            // Queue fasste damit faktisch EIN Bild und verwarf bei jeder
            // Latenz > 1 Periode neue Bilder (Harness: 202 von 250 Grains
            // kamen aus dem appsrc). Grenze ist allein `max-buffers`.
            .property("max-bytes", if index_timebase_enabled() { 0u64 } else { 200_000u64 })
            .build()
            .map_err(|e| format!("appsrc: {e}"))?;
        let videoconvert = gst::ElementFactory::make("videoconvert")
            .build()
            .map_err(|e| format!("videoconvert: {e}"))?;
        let videoscale = gst::ElementFactory::make("videoscale")
            .build()
            .map_err(|e| format!("videoscale: {e}"))?;
        let videorate = gst::ElementFactory::make("videorate")
            .build()
            .map_err(|e| format!("videorate: {e}"))?;

        pipeline
            .add(&appsrc)
            .and_then(|()| pipeline.add(&videoconvert))
            .and_then(|()| pipeline.add(&videoscale))
            .and_then(|()| pipeline.add(&videorate))
            .map_err(|e| format!("add mxl input elements: {e}"))?;
        gst::Element::link_many([&appsrc, &videoconvert, &videoscale, &videorate])
            .map_err(|e| format!("link mxl input chain: {e}"))?;

        // Ab hier bereits vier Elemente im `pipeline` verankert (fremder,
        // langlebiger Owner!) — ein Fehlschlag der beiden folgenden Schritte
        // (z. B. ein Registry-GeisterEintrag: `get_flow_def` fand die
        // Metadaten noch, aber die zugehörige MXL-Shared-Memory-Flow wurde
        // per `mxl-info -g` bereits eingesammelt → "Flow not found") darf
        // sie nicht einfach über `?` verwaisen lassen: der Aufrufer
        // (`omp-video-mixer-me`/`omp-switcher` `build()`) baut bei jeder
        // Eingangsänderung die GANZE Pipeline neu, verwirft sie bei einem
        // Fehlschlag aber nicht zwingend sofort wieder — wiederholte
        // Rebuild-Versuche gegen denselben Geist-Sender akkumulieren sonst
        // unbegrenzt tote Elemente im `pipeline`-Objekt (beobachteter OOM,
        // `docs/decisions.md` 2026-07-16 "Nachtrag 2").
        let cleanup_partial = || {
            for el in [&appsrc, &videoconvert, &videoscale, &videorate] {
                let _ = el.set_state(gst::State::Null);
                let _ = pipeline.remove(el);
            }
        };

        // Live gefundener OOM-Bug (Kapitel 15 Teil 3 Rest 2, `docs/
        // decisions.md` Nachtrag 51+58): `pipeline.add()` allein bringt
        // ein neu hinzugefügtes Element NICHT automatisch auf den
        // Zustand der bereits laufenden Pipeline — beim allerersten
        // Aufbau (Pipeline noch nicht `PLAYING`) unschädlich, weil der
        // anschließende `pipeline.set_state(Playing)` des Aufrufers
        // ohnehin auf ALLE Kinder kaskadiert; bei jedem chirurgischen
        // Hot-Swap **innerhalb** einer bereits `PLAYING`-Pipeline
        // (`omp-switcher`/`omp-video-mixer-me`s Auflösungs-Hot-Swap)
        // blieben diese vier Elemente dagegen für immer in `NULL`
        // hängen — der `appsrc` startete seine interne Streaming-Aufgabe
        // nie, `read_loop` unten pushte trotzdem unbeirrt weiter (jedes
        // `push_buffer` landet nur in `appsrc`s eigener, standardmäßig
        // unbegrenzter interner Warteschlange, `max-bytes`/`block`/
        // `leaky-type` sind hier bewusst nicht gesetzt, s. Moduldoku
        // unten) — ein stiller, downstream nie geleerter Puffer, der pro
        // betroffenem Hot-Swap unbegrenzt weiterwuchs, bis der Prozess
        // per OOM-Killer beendet wurde.
        //
        // `sync_state_with_parent()` ALLEIN reicht dabei nicht — live per
        // minimalem, GStreamer-only Reproduktionsversuch außerhalb des
        // vollen Mixer-Nodes bestätigt (`nodes/omp-video-mixer-me/
        // examples/oom_repro.rs`): der Aufruf STÖSST die Zustandsänderung
        // nur an, GStreamer darf sie aber `ASYNC` beantworten (Übergang
        // noch nicht abgeschlossen, wenn die Funktion zurückkehrt). Ein
        // kurzer, NICHT-fataler `Element::state()`-Blick gibt dem
        // Übergang eine knappe Chance zum Abschließen, bevor die
        // Funktion zurückkehrt — bewusst kein harter Fehler bei Timeout
        // (live gefunden: ein zu langes/zu strenges Warten hier, noch
        // dazu sequentiell für alle vier Elemente, addierte sich unter
        // echter CPU-Last zu mehreren Sekunden Verzögerung PRO
        // `MxlVideoInput::new`-Aufruf auf — bei mehreren, nacheinander
        // im selben Thread angelegten Readern verschob das spätere
        // Reader-Starts so weit, dass ein bereits bestehender Test
        // mit festem Beobachtungsfenster reproduzierbar flakiger wurde,
        // s. `three_concurrent_readers_same_flow_do_not_hang`). Ein
        // Timeout hier bedeutet nur "vielleicht noch nicht ganz
        // fertig", nicht zwingend "dauerhaft kaputt" — der eigentliche,
        // noch offene Restfehler (s. `swap_input_resolution`-Doku in
        // `omp-video-mixer-me`) wird dadurch nicht verdeckt, nur nicht
        // durch einen übereifrigen, selbst fehleranfälligen Warte-Fix
        // ersetzt.
        // Zustand der Eltern-Pipeline (`sync_state_with_parent()`) wird
        // bewusst NICHT hier gezogen, s. Moduldoku oben — das macht
        // `new()` (Einphasen-Fall) unmittelbar danach, bzw. ruft der
        // Hot-Swap-Aufrufer selbst über [`Self::activate`] auf, NACHDEM
        // `tail` extern verlinkt ist.
        let reader = match context.instance.create_flow_reader(flow_id) {
            Ok(r) => r,
            Err(e) => {
                cleanup_partial();
                return Err(format!("create_flow_reader({flow_id}): {e}"));
            }
        };
        let grain_reader = match reader.to_grain_reader() {
            Ok(gr) => gr,
            Err(e) => {
                cleanup_partial();
                return Err(format!("to_grain_reader: {e}"));
            }
        };
        let grain_rate = mxl_sys::Rational {
            numerator: framerate_numerator,
            denominator: framerate_denominator,
        };

        let running = Arc::new(AtomicBool::new(true));
        let running_thread = running.clone();
        let flowed = Arc::new(AtomicBool::new(false));
        let flowed_thread = flowed.clone();
        let heartbeat = Arc::new(AtomicU64::new(0));
        let heartbeat_thread = heartbeat.clone();
        let app_src: gst_app::AppSrc = match appsrc.clone().dynamic_cast::<gst_app::AppSrc>() {
            Ok(a) => a,
            Err(_) => {
                cleanup_partial();
                return Err("appsrc: cast to AppSrc failed".to_string());
            }
        };

        let flow_id_owned = flow_id.to_string();
        let gate = Arc::new(GateStats::default());
        let gate_thread = gate.clone();
        let max_fps = Arc::new(std::sync::atomic::AtomicI32::new(0));
        let max_fps_thread = max_fps.clone();
        let hold = Arc::new(AtomicBool::new(false));
        let hold_thread = hold.clone();
        named_thread("mxl-video-in", move || {
            read_loop(
                &context,
                group,
                gate_thread,
                grain_reader,
                &flow_id_owned,
                &grain_rate,
                &app_src,
                &running_thread,
                &flowed_thread,
                &heartbeat_thread,
                &max_fps_thread,
                &hold_thread,
                (format, width as usize, height as usize),
            );
        });

        Ok(MxlVideoInput {
            elements: vec![appsrc, videoconvert, videoscale, videorate.clone()],
            tail: videorate,
            width,
            height,
            framerate_numerator: framerate_numerator as u32,
            framerate_denominator: framerate_denominator as u32,
            running,
            flowed,
            heartbeat,
            gate,
            max_fps,
            hold,
        })
    }

    /// Zieht die vier internen Elemente (`appsrc`/`videoconvert`/
    /// `videoscale`/`videorate`) auf den Zustand der Eltern-Pipeline
    /// hoch — nötig, weil neu zu einer bereits `PLAYING`-Pipeline
    /// hinzugefügte Elemente sonst für immer in `NULL` hängen bleiben
    /// (Kapitel 15 Teil 3, s. Struct-Doku). Von [`Self::new`] sofort
    /// nach dem Bau aufgerufen; ein Aufrufer von [`Self::new_unsynced`]
    /// MUSS diese Methode selbst aufrufen, aber ERST NACHDEM `tail`
    /// (und jede eigene, dazwischenhängende Kette) vollständig extern
    /// verlinkt ist — sonst derselbe `not-linked`-Bug wie Nachtrag 272
    /// (s. dortige Doku bei `new_unsynced`).
    ///
    /// `sync_state_with_parent()` ALLEIN reicht dabei nicht (GStreamer
    /// darf `ASYNC` antworten) — ein kurzer, nicht-fataler
    /// `Element::state()`-Blick gibt dem Übergang eine knappe Chance,
    /// bewusst ohne hartes Timeout-Warten (s. ausführliche Doku bei
    /// `new_unsynced`/`docs/decisions.md` Nachtrag 58).
    pub fn activate(&self) -> Result<(), String> {
        const STATE_CHANGE_TIMEOUT: gst::ClockTime = gst::ClockTime::from_mseconds(100);
        for el in &self.elements {
            el.sync_state_with_parent()
                .map_err(|e| format!("sync_state_with_parent (MxlVideoInput): {e}"))?;
        }
        for el in &self.elements {
            let (result, state, pending) = el.state(STATE_CHANGE_TIMEOUT);
            if result.is_err() {
                eprintln!(
                    "omp-mediaio(mxl): MxlVideoInput: {} not settled within {STATE_CHANGE_TIMEOUT} (state={state:?}, pending={pending:?}) — continuing anyway",
                    el.name()
                );
            }
        }
        Ok(())
    }
}

/// Wiederverwendete Bildpuffer eines umwandelnden Lesers: je Bild neu angelegt kämen große Puffer (UHD) jedes Mal frisch vom
/// System (Seitenfehler für jede Seite).
struct FramePool(Option<gst::BufferPool>);

impl FramePool {
    fn new(size: usize) -> Self {
        let pool = gst::BufferPool::new();
        let mut config = pool.config();
        config.set_params(None, size as u32, 0, 0);
        let ok = pool.set_config(config).and_then(|()| pool.set_active(true));
        if let Err(e) = &ok {
            eprintln!("omp-mediaio(mxl): Bildpuffer-Vorrat ({size} Byte): {e}");
        }
        FramePool(ok.is_ok().then_some(pool))
    }

    fn buffer(&mut self, fill: impl FnOnce(&mut [u8])) -> Option<gst::Buffer> {
        let mut buffer = self.0.as_ref()?.acquire_buffer(None).ok()?;
        fill(buffer.get_mut()?.map_writable().ok()?.as_mut_slice());
        Some(buffer)
    }
}

impl Drop for FramePool {
    fn drop(&mut self) {
        if let Some(pool) = &self.0 {
            let _ = pool.set_active(false);
        }
    }
}

/// Ein Grain als Bildpuffer im gewünschten Format; ohne Umwandlung wie bisher eine einfache Kopie.
fn read_frame(frames: &mut Option<FramePool>, format: ReadFormat, grain: &[u8], width: usize, height: usize) -> Option<gst::Buffer> {
    match frames {
        Some(pool) => pool.buffer(|dst| format.convert(grain, dst, width, height)),
        None => Some(gst::Buffer::from_slice(grain.to_vec())),
    }
}

/// `OMP_MXL_DEBUG` gesetzt? Einmal gelesen: die Schleifen fragen je Bild bzw. je Tonblock.
fn mxl_debug() -> bool {
    static ON: std::sync::OnceLock<bool> = std::sync::OnceLock::new();
    *ON.get_or_init(|| std::env::var("OMP_MXL_DEBUG").is_ok())
}

/// Thread mit Namen (höchstens 15 Zeichen sichtbar): in `top -H` und im Profil ist erkennbar, wem die Last gehört.
fn named_thread(name: &str, run: impl FnOnce() + Send + 'static) {
    if let Err(e) = thread::Builder::new().name(name.into()).spawn(run) {
        eprintln!("omp-mediaio(mxl): Thread {name}: {e}");
    }
}

/// Wo ein Leser (wieder) einsteigt: am Schreibkopf, wenn die Quelle später schreibt als ihre Etiketten sagen, sonst beim Index
/// der Uhr. Mit dem Uhr-Index wartete er bei einer Quelle mit z. B. 320 ms Verzug ebenso lange auf „jetzt“ und ließ alle Bilder
/// bis dahin aus. Ein Kopf von vor mehr als `recent` Schritten gehört zu einem stehenden Fluss.
fn resume_index(current: u64, head: Option<u64>, recent: u64) -> u64 {
    match head {
        Some(h) if h < current && current - h <= recent => h,
        _ => current,
    }
}

enum IndexPts {
    Push(u64),
    Skip,
    NotPlaying,
    /// Gemeinsame Latenz schwingt noch ein: nichts ausgeben, Index auf "jetzt" nachführen.
    Settling,
}

/// PTS eines gelesenen Grains aus seinem Index (Nachtrag 271, s.
/// `crate::timebase`): Pipeline-Laufzeit von TAI(index) plus adaptiver
/// Latenz. Misst dabei den Verzug (Ankunft − TAI(index)) für den
/// `LatencyTracker`. `Skip` = dieses Grain nicht ausgeben (Latenz wurde
/// um eine Periode verkleinert, oder der PTS wäre nicht monoton).
fn index_pts(
    context: &Arc<MxlContext>,
    element: &impl IsA<gst::Element>,
    rate: &mxl_sys::Rational,
    index: u64,
    period_ns: u64,
    latency: &mut Option<crate::timebase::LatencyTracker>,
    last_pts: &mut Option<u64>,
    shared: Option<&LatencyMember>,
    note: &mut crate::readernote::ReaderNote,
    tolerance: crate::timebase::Tolerance,
    offset_ns: u64,
) -> IndexPts {
    use crate::timebase::{tai_to_running, LatencyChange, LatencyTracker};
    let (Some(clock), Some(base)) = (element.clock(), element.base_time()) else {
        return IndexPts::NotPlaying;
    };
    // Start-Race (s. `timebase::pts_plausible`): Uhr schon gesetzt, `base_time`
    // aber noch 0 bzw. Element noch nicht PLAYING → noch nicht rechnen.
    if base.nseconds() == 0 || element.current_state() != gst::State::Playing {
        return IndexPts::NotPlaying;
    }
    let running_now = clock.time().nseconds().saturating_sub(base.nseconds());
    // Selbstheilung: ein bereits verseuchter `last_pts` (weit in der Zukunft)
    // würde sonst jeden echten PTS als "nicht monoton" verwerfen.
    if last_pts.is_some_and(|last| !crate::timebase::pts_plausible(last, running_now)) {
        *last_pts = None;
    }
    let Ok(index_tai) = context.instance.index_to_timestamp(index, rate) else {
        return IndexPts::Skip;
    };
    // Zu spätes Etikett der Quelle (Kap. 129): der Ton entstand früher.
    let index_tai = index_tai.saturating_sub(offset_ns);
    let tai_now = context.instance.get_time();
    let clock_now = clock.time().nseconds();
    let lag = tai_now as i64 - index_tai as i64;
    let tracker = latency.get_or_insert_with(|| {
        // Startwert: aktueller Verzug + eine halbe Periode Reserve (dieselbe
        // Regel wie LatencyTracker::needed_periods), min. 1, max. 1 s.
        let initial = if lag > 0 { (lag as u64 + period_ns / 2).div_ceil(period_ns) } else { 1 };
        let max = (1_000_000_000 / period_ns).max(2);
        let min = tolerance.min_latency_ns.div_ceil(period_ns).clamp(1, max);
        let tracker = LatencyTracker::new(period_ns, initial, min, max).with_slack(tolerance.slack_ns);
        if context.steady { tracker.steady() } else { tracker }
    });
    if let Some(m) = shared {
        // Anfangs-Latenz melden, aber noch nichts ausgeben, bis alle Leser gemeldet haben.
        m.update(tracker.latency_ns());
        if !m.settled() {
            return IndexPts::Settling;
        }
    }
    match tracker.observe(lag) {
        LatencyChange::Shrink => return IndexPts::Skip,
        LatencyChange::Grow(n) if mxl_debug() => eprintln!("MXLDBG Leselatenz +{n} auf {} (Verzug {} ms)", tracker.latency_periods, lag / 1_000_000),
        _ => {}
    }
    // Gemeinsame Latenz (Lip-Sync): wirksam ist das Maximum aller Leser des Kontexts.
    let own_latency = tracker.latency_ns();
    let effective_latency = shared.map_or(own_latency, |m| m.update(own_latency));
    tracker.effective_ns = effective_latency;
    static DBG_N: AtomicU64 = AtomicU64::new(0);
    // Auch jeder Block, der erst nach der gewählten Latenz ankommt.
    if mxl_debug() && (lag > effective_latency as i64 || DBG_N.fetch_add(1, Ordering::Relaxed) % 150 == 0) {
        eprintln!("MXLDBG latency rate={}/{} own_ms={} effective_ms={} lag_ms={}", rate.numerator, rate.denominator, own_latency / 1_000_000, effective_latency / 1_000_000, lag / 1_000_000);
    }
    let Some(pts) = tai_to_running(index_tai, base.nseconds(), clock_now, tai_now, effective_latency) else {
        return IndexPts::Skip;
    };
    if !crate::timebase::pts_plausible(pts, running_now) {
        return IndexPts::NotPlaying;
    }
    if last_pts.is_some_and(|last| pts <= last) {
        return IndexPts::Skip;
    }
    *last_pts = Some(pts);
    note.observe(effective_latency as i64 - lag);
    IndexPts::Push(pts)
}

#[allow(clippy::too_many_arguments)]
fn read_loop(
    context: &Arc<MxlContext>,
    group: Option<Arc<mxl::SyncGroup>>,
    gate_stats: Arc<GateStats>,
    grain_reader: mxl::GrainReader,
    flow_id: &str,
    grain_rate: &mxl_sys::Rational,
    app_src: &gst_app::AppSrc,
    running: &Arc<AtomicBool>,
    flowed: &Arc<AtomicBool>,
    heartbeat: &Arc<AtomicU64>,
    max_fps: &Arc<std::sync::atomic::AtomicI32>,
    hold: &Arc<AtomicBool>,
    (format, width, height): (ReadFormat, usize, usize),
) {
    let mut frames = (format != ReadFormat::V210).then(|| FramePool::new(format.frame_size(width, height)));
    let mut last_slot: i64 = -1;
    // Letztes vom Vorschau-Takt (`max_fps`) übersprungenes Grain: bleibt der Fluss danach stehen (Schreiber pausiert, z. B.
    // Grafik AUS), wäre sonst ein älteres Bild das letzte, das der Leser ausgibt — das leere Schlussbild ginge verloren.
    let mut held: Option<u64> = None;
    let reference_caps = tai_reference_caps();
    let mut index = context.instance.get_current_index(grain_rate);
    // `Option`, nicht der nackte `GrainReader` (s. `FLOW_INVALID`-Zweig
    // unten für den Grund) — außerhalb dieses einen Zweigs immer `Some`.
    let mut grain_reader = Some(grain_reader);
    // NACH dem Reader deklariert → beim Verlassen vor ihm zerstört.
    let mut member = group.as_ref().and_then(|g| g.add_grain_reader(grain_reader.as_ref().unwrap()).ok());
    let mut gate_stat = GateState { stats: gate_stats, ..GateState::default() };
    gate_stat.stats.member.store(member.is_some(), Ordering::Relaxed);
    let timebase = index_timebase_enabled();
    let period_ns = (1_000_000_000u64 * grain_rate.denominator.max(1) as u64) / grain_rate.numerator.max(1) as u64;
    let mut note = crate::readernote::ReaderNote::new(&context.domain, flow_id);
    let port = omp_portstat::register("in", flow_id);
    let mut latency: Option<crate::timebase::LatencyTracker> = None;
    let latency_member = context.shared_latency.as_ref().map(|d| d.register());
    let mut last_pts: Option<u64> = None;
    let dbg = mxl_debug();
    let mut last_ok = std::time::Instant::now();
    // Nach einer Pause der Quelle noch kein Bild gelesen (s. `min_ns`).
    let mut restarted = false;
    let mut st = [0u32; 8]; // ok, mismatch, skip, notplaying, toolate, tooearly, pusherr, other
    let mut st_t = std::time::Instant::now();
    while running.load(Ordering::Relaxed) {
        heartbeat.fetch_add(1, Ordering::Relaxed);
        if dbg && st_t.elapsed() > Duration::from_secs(2) {
            eprintln!("MXLDBG {flow_id} ok={} mismatch={} skip={} notplaying={} toolate={} tooearly={} pusherr={} gatewait={} gatetimeout={} idx={index} lastpts={last_pts:?} appsrc_state={:?}", st[0],st[1],st[2],st[3],st[4],st[5],st[6], gate_stat.stats.waited.load(Ordering::Relaxed), gate_stat.stats.timeouts.load(Ordering::Relaxed), app_src.current_state());
            st = [0; 8];
            st_t = std::time::Instant::now();
        }
        if let (Some(_), Some(g)) = (&member, &group) {
            sync_gate(context, g, grain_rate, index, running, &mut gate_stat);
        }
        // Stale-Reader-Wächter (Nutzerfund 2026-10-09: Viewer hinter dem Video-Mixer friert nach
        // einem Quellumzug ein, Neu-Verbinden hilft): legt der Schreiber seine Flow-Dateien neu an
        // (Mixer-Rebuild, gleiche Flow-ID), meldet der alte Mapping-Reader nicht zwingend
        // FLOW_INVALID, sondern kann ewig OutOfRangeTooEarly liefern. Kam seit STALE_READER_AFTER
        // kein einziges Grain an, wird der Reader daher wie bei FLOW_INVALID neu geöffnet (harmlos
        // bei einer ohnehin ruhenden Quelle: ein Reopen alle paar Sekunden).
        let read_result = if last_ok.elapsed() > STALE_READER_AFTER {
            last_ok = std::time::Instant::now();
            Err(mxl::Error::FlowInvalid)
        } else {
            {
                let r = grain_reader.as_ref().expect("grain_reader is Some outside the FLOW_INVALID branch");
                if blocking_reads() { r.get_complete_grain(index, READ_WAIT) } else { r.get_grain_non_blocking(index) }
            }
        };
        let paused = read_result.is_ok() && last_ok.elapsed() > PAUSE_AFTER;
        if read_result.is_ok() {
            last_ok = std::time::Instant::now();
        }
        restarted |= paused;
        match read_result {
            Ok(grain) => {
                // Nach einer Pause des Schreibers (Player lädt den nächsten Clip) kann der Leser hinter dem Kopf liegen. Den Rückstand
                // nicht Bild für Bild aufholen: er zählte als Verzug der Quelle und hob die Latenz dauerhaft um 100 bis 200 ms.
                // Maß ist der Kopf des Flusses, nicht die Uhr: eine Quelle darf dauerhaft später schreiben.
                let head = if paused { grain_reader.as_ref().and_then(|r| r.get_runtime_info().ok()).map_or(0, |i| i.headIndex) } else { 0 };
                if head > index + 1 {
                    index = head;
                    continue;
                }
                // Veralteter Ringpuffer-Slot (Nachtrag 271): libmxl prüft
                // in `getGrainImpl` nur, ob der Slot vollständig ist, NICHT
                // ob er wirklich das angefragte Grain enthält. Hat der
                // Schreiber diesen Index übersprungen, liegt dort noch ein
                // ÄLTERES Bild — früher ausgegeben (sichtbar als
                // Rücksprung im Bild). Überspringen: der PTS-Abstand lässt
                // `videorate` das letzte Bild wiederholen.
                if grain.index != index {
                    st[1] += 1;
                    if grain.index < index {
                        index += 1;
                    } else {
                        index = context.instance.get_current_index(grain_rate);
                    }
                    continue;
                }
                // Vom Schreiber ausgelassener Index (z. B. 25 → 50 Bilder: nur jeder zweite Platz beschrieben): libmxl
                // markiert ihn ungültig, die Nutzdaten sind alt. Überspringen, `videorate` wiederholt das letzte Bild.
                if grain_invalid(grain.flags) {
                    port.skip(index, 1);
                    index += 1;
                    continue;
                }
                // Neu angelaufener Fluss: die Latenz neu bestimmen statt die des vorigen Beitrags mitzuschleppen.
                let min_ns = match gate_stat.stats.min_ns.load(Ordering::Relaxed) {
                    0 => sync_output_floor_ns(),
                    v => v,
                };
                if min_ns != 0 && restarted {
                    latency = None;
                }
                restarted = false;
                if let Some(t) = latency.as_mut() {
                    t.set_fixed(min_ns != 0 && gate_stat.stats.fixed.load(Ordering::Relaxed));
                    if min_ns != 0 {
                        t.set_min_ns(min_ns);
                    }
                    gate_stat.stats.need_ns.store(t.needed_ns(), Ordering::Relaxed);
                    t.unseen = hold.load(Ordering::Relaxed) || gate_stat.stats.idle.load(Ordering::Relaxed);
                    gate_stat.stats.latency_ns.store(t.effective_ns, Ordering::Relaxed);
                }
                let pts = if timebase {
                    match index_pts(context, app_src, grain_rate, index, period_ns, &mut latency, &mut last_pts, latency_member.as_ref(), &mut note, crate::timebase::Tolerance { min_latency_ns: min_ns, slack_ns: 0 }, gate_stat.stats.offset_ns.load(Ordering::Relaxed)) {
                        IndexPts::Push(pts) => {
                            // Schon zum ersten Block: der Abnehmer rechnet damit auf den Ursprung zurück.
                            gate_stat.stats.latency_ns.store(latency.as_ref().map_or(0, |t| t.effective_ns), Ordering::Relaxed);
                            Some(pts)
                        }
                        IndexPts::Skip => {
                            st[2] += 1;
                            index += 1;
                            continue;
                        }
                        IndexPts::Settling => {
                            thread::sleep(Duration::from_millis(5));
                            index = context.instance.get_current_index(grain_rate);
                            continue;
                        }
                        IndexPts::NotPlaying => {
                            // Pipeline noch nicht PLAYING (keine Uhr/
                            // base_time) — kurz warten.
                            // Danach beim aktuellen Bild anfangen: mit dem alten zählte die Anlaufzeit der
                            // Pipeline als Verzug der Quelle und bliebe als Latenz stehen (Kap. 127, gemessen 8 Bilder).
                            st[3] += 1;
                            thread::sleep(Duration::from_millis(5));
                            index = context.instance.get_current_index(grain_rate);
                            continue;
                        }
                    }
                } else {
                    None
                };
                let fps = max_fps.load(Ordering::Relaxed);
                if fps > 0 {
                    let slot = (index as u128 * period_ns as u128 * fps as u128 / 1_000_000_000) as i64;
                    if slot == last_slot {
                        held = Some(index);
                        port.skip(index, 1);
                        index += 1;
                        continue;
                    }
                    last_slot = slot;
                }
                held = None;
                if hold.load(Ordering::Relaxed) {
                    // Kein Bild gebraucht: die Zeitbasis lief mit, nur Kopie/Umwandlung und Ausgabe entfallen.
                    flowed.store(true, Ordering::Relaxed);
                    port.skip(index, 1);
                    index += 1;
                    continue;
                }
                port.content(grain.payload);
                let Some(mut buffer) = read_frame(&mut frames, format, grain.payload, width, height) else {
                    index += 1;
                    continue;
                };
                if let (Some(pts), Some(b)) = (pts, buffer.get_mut()) {
                    b.set_pts(gst::ClockTime::from_nseconds(pts));
                    b.set_duration(gst::ClockTime::from_nseconds(period_ns));
                }
                // Ursprungs-Zeitstempel als Referenz-Meta anhängen
                // (ARCHITECTURE.md §15 Punkt 4) — `do-timestamp=true`
                // oben bleibt unverändert (PTS/Pipeline-Verhalten
                // unangetastet), die Meta reist zusätzlich mit, damit ein
                // Schreibpfad weiter unten den echten Ursprung kennt statt
                // ihn wie bisher zu verwerfen.
                if let Ok(ts_ns) = context.instance.index_to_timestamp(index, grain_rate)
                    && let Some(buffer_mut) = buffer.get_mut()
                {
                    gst::ReferenceTimestampMeta::add(
                        buffer_mut,
                        &reference_caps,
                        gst::ClockTime::from_nseconds(ts_ns),
                        gst::ClockTime::NONE,
                    );
                }
                // Bei vollem Leaky-`appsrc` (leaky-type=upstream,
                // max-buffers gesetzt, s. u.) liefert `push_buffer()` bei
                // kurzem Downstream-Rueckstau einen Fehler (Eos) statt wie
                // angenommen still zu verwerfen — empirisch verifiziert
                // via `examples/leaky_appsrc_test.rs`, nicht geraten. Das
                // ist der gewollte Leaky-Drop-Fall, kein fataler Fehler:
                // frueher brach der Loop hier dauerhaft ab (toter Reader-
                // Thread nach dem ersten kurzen Rueckstau, z. B. direkt
                // beim Pipeline-Start waehrend Caps-Verhandlung — genau
                // das Symptom des vom Nutzer gemeldeten "broken image" im
                // omp-viewer). Grain gilt als konsumiert, egal ob der Push
                // ankam; nur bei Erfolg zaehlt er als "flowed".
                if app_src.push_buffer(buffer).is_ok() {
                    port.unit(index, 1, false);
                    st[0] += 1;
                    flowed.store(true, Ordering::Relaxed);
                } else {
                    port.rejected(index, 1);
                    st[6] += 1;
                }
                index += 1;
            }
            Err(mxl::Error::OutOfRangeTooLate) => {
                note.dropped();
                st[4] += 1;
                // Live gefundener Busy-Loop (Nutzerreport "Viewer freezt
                // nach DSK aktivieren", tatsächlich unabhängig von DSK
                // reproduziert — reines Timing-Race, nicht deterministisch
                // an einen Aufruf gebunden): dieser Zweig hatte, anders als
                // `OutOfRangeTooEarly` direkt darunter, KEINEN Backoff — bei
                // einem Treffer, bei dem `get_current_index()` sofort wieder
                // einen ebenfalls-TooLate-Index liefert (per `gdb`/`/proc`
                // bestätigt: ein Reader-Thread lief mit 100 % CPU, `wchan=0`
                // — reiner Userspace-Spin, keinerlei Syscall-Wartezeit —,
                // "Last read time" in `mxl-info` blieb dabei für immer
                // eingefroren, da nie ein Ok(grain) mehr zustande kam),
                // dreht die Schleife dann mit voller CPU-Geschwindigkeit
                // ohne jede Wartezeit. `gdb`-Backtrace des spinnenden
                // Threads war in dieser Sandbox nicht möglich (`ptrace:
                // Operation not permitted`) — Diagnose stattdessen über
                // `/proc/<pid>/task/<tid>/stat`+`wchan` (aktiv steigende
                // `utime` ohne jeden Wait-Channel) und eine temporäre,
                // zähler-basierte `eprintln!`-Instrumentierung in beiden
                // Zweigen dieser Sitzung (wieder entfernt). Fix: derselbe
                // 5ms-Backoff wie bei `OutOfRangeTooEarly` — verhindert die
                // CPU-Sättigung in jedem Fall, unabhängig davon, ob die
                // zugrundeliegende Ursache (vermutlich ein Batch-Commit-
                // Sichtbarkeits-Timing zwischen `get_current_index()` und
                // dem tatsächlich lesbaren Head in der vendorten MXL-C++-
                // Bibliothek) je genauer eingegrenzt wird. Gleicher Fix in
                // `read_audio_loop` unten.
                let head = grain_reader.as_ref().and_then(|r| r.get_runtime_info().ok()).map(|i| i.headIndex);
                index = resume_index(context.instance.get_current_index(grain_rate), head, 1_000_000_000 / period_ns.max(1)).max(index + 1);
                thread::sleep(Duration::from_millis(5));
            }
            // Timeout (blockierender Modus): schon gewartet — wie "noch nicht geschrieben", aber ohne zusätzliches Schlafen.
            Err(e @ (mxl::Error::OutOfRangeTooEarly | mxl::Error::Timeout)) => {
                st[5] += 1;
                // Fluss steht (seit 4 Perioden kein Grain): das zuletzt übersprungene Grain nachliefern. Ohne PTS: `do-timestamp`
                // des appsrc stempelt es mit der aktuellen Laufzeit.
                if let Some(h) = held
                    && last_ok.elapsed() > Duration::from_nanos(period_ns * 4)
                {
                    held = None;
                    if let Some(Ok(g)) = grain_reader.as_ref().map(|r| r.get_grain_non_blocking(h))
                        && g.index == h
                        && !grain_invalid(g.flags)
                    {
                        last_pts = None;
                        if let Some(b) = read_frame(&mut frames, format, g.payload, width, height) {
                            let _ = app_src.push_buffer(b);
                        }
                    }
                }
                // Noch nicht geschrieben — gleichen Index nach kurzem
                // Rust-seitigem Backoff erneut versuchen.
                //
                // Bewusst `get_grain_non_blocking` statt des blockierenden
                // `get_complete_grain` (docs/decisions.md, 2026-07-17
                // "MXL-Read-Livelock — root-caused, per Non-Blocking-Read
                // umgangen"): der blockierende Pfad ruft im vendorten C++
                // (`third_party/mxl/lib/internal/src/{Sync,
                // PosixDiscreteFlowReader}.cpp`) intern `waitUntilChanged`
                // → einen rohen `FUTEX_WAIT`-Syscall auf, der bei ≥3
                // gleichzeitigen Lesern auf demselben Flow nachweislich
                // (gdb-Backtrace aller Reader-Threads, per Diagnose-Test
                // reproduziert) über sein eigenes `timeoutNs`-Argument
                // hinaus hängen bleibt — nicht durch einen Fehler im
                // Rust-Wrapper hier, sondern *innerhalb* des Syscalls
                // selbst. Der nicht-blockierende Aufruf durchläuft diesen
                // Codepfad gar nicht erst (reine Speicher-Prüfung, kein
                // Futex/Wait), der Timeout/Poll-Rhythmus liegt komplett und
                // korrekt hier in Rust. 5ms liegen deutlich unter einer
                // Frame-Periode (40ms bei 25fps) und verzögern kein
                // tatsächlich verfügbares Grain spürbar.
                // [2026-11-18] Standard ist jetzt der blockierende Lesepfad (s. `blocking_reads`); nur im Abfragemodus
                // (OMP_MXL_READ_MODE=poll) oder bei einem Index weit in der Zukunft wird hier geschlafen.
                if !matches!(e, mxl::Error::Timeout) {
                    thread::sleep(Duration::from_millis(5));
                }
            }
            // Der `mxl`-Crate meldet einen ersetzten Flow seit dem Pin vom 2026-12-11 als eigene Variante `FlowInvalid`
            // (zuvor `Unknown(11)`). Kap. 127: der Zweig prüfte noch auf den alten Wert und griff nie — nach jedem neu
            // angelegten Flow stand das Bild bis zu 3 s, bis der Stale-Reader-Wächter einsprang.
            // Live gefunden (mixer→viewer, Nutzerreport
            // "Viewer schwarz nach Umschnitt"): sobald der schreibende Node
            // seine Flow-Datei neu anlegt (z. B. `omp-video-mixer-me`s
            // `SetInputs`-Rebuild, das bei jeder Eingangsänderung die ganze
            // Pipeline inkl. `MxlVideoOutput` neu aufbaut, selbe Flow-ID),
            // wird ein bereits offener Reader hier permanent ungültig —
            // ohne diesen Zweig fiel das vorher in den generischen
            // Catch-all-Zweig unten, der nie neu öffnet: derselbe Index
            // wurde für immer wiederholt (per `mxl-info` bestätigt: "Last
            // read time" fror ein, "Last write time" lief weiter). Fix:
            // den Reader gegen dieselbe Flow-ID neu öffnen und den Index
            // auf den aktuellen Head springen lassen, statt für immer zu
            // spinnen.
            Err(mxl::Error::FlowInvalid) => {
                // Echter Root Cause gefunden (Nutzerreport "Viewer freezt
                // nach OGraf als DSK-Quelle wählen + DSK aktivieren" —
                // `keyer.setSource` löst einen vollen Mixer-Pipeline-
                // Rebuild aus, der die Flow-Dateien komplett neu anlegt,
                // unlink+create, statt sie wiederzuverwenden wie beim
                // `SetInputs`-Fall aus Nachtrag 64). Im vendorten C++
                // (`third_party/mxl/lib/internal/src/Instance.cpp`,
                // `Instance::getFlowReader`) hält die `Instance` einen
                // nach `flowId` schlüsselten, referenzgezählten Reader-
                // Cache: existiert für diese `flowId` bereits ein Eintrag,
                // liefert `getFlowReader` genau DIESEN (nur `addReference`)
                // zurück, statt echt neu zu öffnen — der `else`-Zweig mit
                // `_flowManager.openFlow(...)` läuft nur, wenn der Zähler
                // für diese Flow-ID bei null steht. Rief dieser Zweig
                // vorher `create_flow_reader` auf, WÄHREND der alte
                // `grain_reader` noch lebte (Rust droppt den alten Wert
                // einer Zuweisung erst NACH Auswertung der rechten Seite),
                // bekam er unweigerlich denselben, längst auf gelöschte
                // Dateien zeigenden Reader zurück (per `/proc/<pid>/fd`
                // bestätigt: ausschließlich `(deleted)`-Deskriptoren,
                // >18.000 Versuche über >90s ohne eine einzige erfolgreiche
                // Lesung) — ein sich selbst nie auflösender Zirkelbezug,
                // da die Referenzzahl für diese Flow-ID nie auf null fiel.
                // Fix: den alten Reader (`GrainReader::drop` ruft im
                // vendorten C++ `release_flow_reader`/`Instance::
                // releaseReader` auf, das den Zähler erst bei diesem
                // Aufruf dekrementiert) explizit VOR dem nächsten
                // `create_flow_reader`-Aufruf fallenlassen, nicht erst bei
                // der Zuweisung danach — dafür ist `grain_reader` jetzt
                // `Option<GrainReader>`, `None` genau in diesem Fenster.
                drop(member.take());
                drop(grain_reader.take());
                // Quelle weg: nachlassend oft versuchen (200 ms bis 2 s), selten melden, beim Stoppen aufgeben.
                let mut attempts = 0u32;
                while running.load(Ordering::Relaxed) {
                    match context
                        .instance
                        .create_flow_reader(flow_id)
                        .and_then(|r| r.to_grain_reader())
                    {
                        Ok(new_reader) => {
                            member = group.as_ref().and_then(|g| g.add_grain_reader(&new_reader).ok());
                            gate_stat.stats.member.store(member.is_some(), Ordering::Relaxed);
                            let head = new_reader.get_runtime_info().ok().map(|i| i.headIndex);
                            grain_reader = Some(new_reader);
                            // Nicht hinter das zuletzt Gelesene zurück (der Wächter öffnet auch einen nur ruhenden Fluss neu).
                            index = resume_index(context.instance.get_current_index(grain_rate), head, 1_000_000_000 / period_ns.max(1)).max(index);
                            break;
                        }
                        Err(e) => {
                            // beim ersten Versuch und dann etwa jede Minute
                            if attempts % 30 == 0 {
                                eprintln!("omp-mediaio(mxl): reopen {flow_id} after FLOW_INVALID failed: {e} — retrying");
                            }
                            attempts += 1;
                            thread::sleep(Duration::from_millis(200 * u64::from(attempts.min(10))));
                        }
                    }
                }
            }
            Err(e) => {
                eprintln!("omp-mediaio(mxl): get_grain_non_blocking {index} failed: {e}");
                thread::sleep(Duration::from_millis(200));
            }
        }
    }
}

impl MxlVideoInput {
    /// S. `MxlVideoOutput::flowed_handle`.
    pub fn flowed_handle(&self) -> Arc<AtomicBool> {
        self.flowed.clone()
    }

    /// Zähler des Lese-Tors (Synchronization-Group) dieses Eingangs.
    pub fn gate_stats(&self) -> Arc<GateStats> {
        self.gate.clone()
    }

    /// S. `MxlVideoOutput::heartbeat_handle`.
    pub fn heartbeat_handle(&self) -> Arc<AtomicU64> {
        self.heartbeat.clone()
    }

    /// Signalisiert dem `read_loop`-Thread das Ende, OHNE die eigenen
    /// GStreamer-Elemente anzufassen — für Aufrufer, die (anders als ein
    /// simples `drop()`) diese Elemente selbst chirurgisch aus der
    /// Pipeline entfernen (`omp-video-mixer-me`/`omp-switcher`s
    /// `remove_mxl_video_input`). Live gefundener Bug (Nutzerreport
    /// "Viewer schwarz, hohe Latenz bei PGM-Umschaltung"): bisher rief
    /// so ein Aufrufer immer erst `remove_elements` (setzt `appsrc` u. a.
    /// auf `Null`, entfernt sie aus der Pipeline) und ERST DANACH
    /// `drop(mxl_input)` (setzt dieses Flag) — der `read_loop`-Thread lief
    /// also weiter unbeirrt `push_buffer()` gegen ein bereits auf `Null`
    /// gesetztes/aus der Pipeline entferntes `appsrc`, waehrend der
    /// Kontroll-Thread gleichzeitig an genau diesem Element herumbaute.
    /// Per `GST_DEBUG=3` bestätigt: `<appsrcN>: streaming stopped, reason
    /// not-linked`, gefolgt von einem GStreamer-eigenen `WARNING
    /// **: Unexpected item ... dequeued from queue (refcounting
    /// problem?)` und einem harten `ERROR queue_dataflow: exit because we
    /// have no item in the queue` in einer voellig ANDEREN, unbeteiligten
    /// Queue — ein klassisches Speicher-/Refcounting-Rennen zwischen zwei
    /// Threads auf demselben GStreamer-Element. Aufrufer müssen dies vor
    /// jedem `remove_elements`-Aufruf auf demselben `MxlVideoInput`
    /// aufrufen, nicht erst beim finalen `drop()`.
    pub fn stop(&self) {
        self.running.store(false, Ordering::Relaxed);
    }
}

impl crate::MediaFlow for MxlVideoInput {
    fn has_flowed(&self) -> bool {
        self.flowed.load(Ordering::Relaxed)
    }
}

impl Drop for MxlVideoInput {
    fn drop(&mut self) {
        self.running.store(false, Ordering::Relaxed);
    }
}

/// MXL-Audio-Eingang, Pendant zu [`MxlVideoInput`] für **continuous**-
/// Flows (s. `audio_flow_def`/`MxlAudioOutput`) — gebraucht seit
/// `omp-audio-mixer` echte externe Kanalquellen wählen kann
/// (`UMSETZUNG.md` C11, `channel.<id>.setSource`), nicht nur den
/// internen Testton. Liest per `SamplesReader::get_samples_non_blocking`
/// (nicht blockierend, Rust-seitiger 5ms-Poll-Backoff — gleicher Stil wie
/// `MxlVideoInput`s `get_grain_non_blocking`, inkl. derselben
/// `OutOfRangeTooLate`/`OutOfRangeTooEarly`-Behandlung, siehe Kommentar
/// dort) feste
/// 10ms-Batches, verkettet die pro Kanal getrennten Byte-Slices
/// (`SamplesData::channel_data`) zu einem planaren (non-interleaved)
/// Puffer und schiebt ihn in ein `appsrc`. `tail` liefert bereits
/// interleaved-gewandeltes Audio (per `audioconvert`), damit der
/// Aufrufer (Channel-Strip-Zweig in `omp-audio-mixer`) identisch zum
/// internen Testton weiterverarbeiten kann, unabhängig von der Quelle.
pub struct MxlAudioInput {
    pub tail: gst::Element,
    /// Kanalzahl des gelesenen Flows (Kap. 31.2).
    pub channels: u32,
    /// Alle von diesem Eingang selbst zur Pipeline hinzugefügten Elemente
    /// (`appsrc`/`audioconvert`/`capsfilter`, in Verkettungsreihenfolge)
    /// — anders als bei [`MxlVideoInput`] (dort baut der Aufrufer bei
    /// jeder Quellenänderung die **ganze** Pipeline neu, `omp-switcher`/
    /// `omp-video-mixer-me`, C7/C10) entfernt `omp-audio-mixer`
    /// einzelne Kanal-Zweige chirurgisch aus der laufenden Pipeline
    /// (`UMSETZUNG.md` C11) — dafür muss der Aufrufer jedes Element
    /// selbst auf `Null` setzen und aus der Pipeline entfernen können,
    /// nicht nur den Lese-Thread stoppen (das leistet `Drop` weiterhin,
    /// s. u., aber eben nicht die Pipeline-Aufräumarbeit).
    pub elements: Vec<gst::Element>,
    running: Arc<AtomicBool>,
    flowed: Arc<AtomicBool>,
    /// S. `MxlVideoOutput::heartbeat`.
    heartbeat: Arc<AtomicU64>,
    gate: Arc<GateStats>,
}

impl MxlAudioInput {
    /// S. `MxlVideoInput::new`-Doku (identisches Muster). Für einen
    /// chirurgischen Hot-Swap in eine bereits `PLAYING`-Pipeline NICHT
    /// diese Funktion verwenden, sondern [`Self::new_unsynced`] +
    /// eigene externe Verlinkung + `activate()` (`docs/decisions.md`
    /// Nachtrag 272).
    pub fn new(pipeline: &gst::Pipeline, context: Arc<MxlContext>, flow_id: &str) -> Result<Self, String> {
        let input = Self::new_unsynced(pipeline, context, flow_id)?;
        if let Err(e) = input.activate() {
            for el in &input.elements {
                let _ = el.set_state(gst::State::Null);
                let _ = pipeline.remove(el);
            }
            return Err(e);
        }
        Ok(input)
    }

    /// S. `MxlVideoInput::new_unsynced`-Doku (identisches Muster/Bug,
    /// Nachtrag 272).
    pub fn new_unsynced(pipeline: &gst::Pipeline, context: Arc<MxlContext>, flow_id: &str) -> Result<Self, String> {
        Self::new_unsynced_tolerant(pipeline, context, flow_id, Default::default())
    }

    /// Wie [`Self::new_unsynced`] für einen Abnehmer, der Verspätung selbst auffängt (`audiomixer` mit `latency`).
    pub fn new_unsynced_tolerant(
        pipeline: &gst::Pipeline,
        context: Arc<MxlContext>,
        flow_id: &str,
        tolerance: crate::timebase::Tolerance,
    ) -> Result<Self, String> {
        let flow_def_json = context
            .instance
            .get_flow_def(flow_id)
            .map_err(|e| format!("get_flow_def({flow_id}): {e}"))?;
        let flow_def: serde_json::Value = serde_json::from_str(&flow_def_json)
            .map_err(|e| format!("flow_def JSON parsen: {e}"))?;
        let sample_rate = flow_def["sample_rate"]["numerator"]
            .as_u64()
            .ok_or("flow_def: sample_rate.numerator fehlt")? as u32;
        let channel_count = flow_def["channel_count"]
            .as_u64()
            .ok_or("flow_def: channel_count fehlt")? as u32;

        // Interleaved, nicht non-interleaved: `read_audio_loop` verwebt
        // die pro Kanal getrennten MXL-Bytes (`SamplesData::channel_data`)
        // unten selbst zu einem interleaved-Puffer, statt einen
        // non-interleaved-Puffer per `appsrc` einzuspeisen. Grund
        // (2026-07-11 beim ersten Testlauf gefunden, nicht vorab
        // erkannt): ein non-interleaved-`GstBuffer` braucht zwingend ein
        // begleitendes `GstAudioMeta`, das eine echte GStreamer-
        // Transformation (z. B. `audioconvert`) automatisch mitgibt, ein
        // von Hand per `Buffer::from_slice` gebauter Puffer aber nicht —
        // Folge war `gst_audio_buffer_map`-Assertion-Fehler downstream.
        // Interleaved ist der Default-Layout-Fall, der genau dieses Meta
        // nicht braucht (`MxlAudioOutput`s Schreibpfad umgeht dasselbe
        // Problem andersherum: dort erzeugt ein echter `audioconvert` den
        // non-interleaved-Puffer, nicht Handarbeit — deshalb dort nie
        // aufgefallen).
        let appsrc = gst::ElementFactory::make("appsrc")
            .property("format", gst::Format::Time)
            .property("is-live", true)
            // Zeitbasis (Nachtrag 271): PTS aus dem Sample-Index
            // (read_audio_loop). Arrival-Zeitstempel ließen die Audio-Sinks
            // ständig nachregeln/resyncen ("Roboterstimme", Nachtrag 253).
            .property("do-timestamp", !index_timebase_enabled())
            .property("caps", reader_audio_caps(sample_rate, channel_count))
            // Gleicher live gefundener OOM-Bug wie `MxlVideoInput::new` —
            // s. dortige ausführliche Doku, `docs/decisions.md` Nachtrag
            // 58.
            .property_from_str("leaky-type", "upstream")
            // Muss die adaptive Leselatenz (bis 1 s = 100 Batches à 10 ms)
            // fassen, s. MxlVideoInput; max-bytes allein begrenzt nicht.
            .property("max-buffers", if index_timebase_enabled() { 120u64 } else { 5u64 })
            .property("max-bytes", if index_timebase_enabled() { 0u64 } else { 200_000u64 })
            .build()
            .map_err(|e| format!("appsrc: {e}"))?;
        let convert = gst::ElementFactory::make("audioconvert")
            .build()
            .map_err(|e| format!("audioconvert (input): {e}"))?;

        pipeline
            .add(&appsrc)
            .and_then(|()| pipeline.add(&convert))
            .map_err(|e| format!("add mxl audio input elements: {e}"))?;
        gst::Element::link_many([&appsrc, &convert])
            .map_err(|e| format!("link mxl audio input chain: {e}"))?;

        // Gleicher Verwaisungs-Schutz wie `MxlVideoInput::new` (s. dort) —
        // trifft hier ebenso zu, seit `omp-audio-mixer` (UMSETZUNG.md C11)
        // Audio-Sender in der Registry anmeldet, die derselben Geist-
        // Registrierung (Registry-Eintrag ohne lebende MXL-Flow) zum Opfer
        // fallen können wie Video-Sender.
        let cleanup_partial = || {
            for el in [&appsrc, &convert] {
                let _ = el.set_state(gst::State::Null);
                let _ = pipeline.remove(el);
            }
        };

        // Gleicher live gefundener OOM-Bug wie `MxlVideoInput::new` (s.
        // dortige ausführliche Doku, `docs/decisions.md` Nachtrag 58) —
        // trifft hier sogar noch direkter zu, da `omp-audio-mixer`
        // Kanal-Zweige laut Struct-Doku oben ohnehin **chirurgisch** aus
        // einer bereits laufenden Pipeline entfernt/hinzufügt (C11), nie
        // nur beim Erstaufbau. Das Hochziehen auf den Zustand der
        // Eltern-Pipeline (früher hier inline, s. `git blame`) sitzt
        // jetzt in `activate()` (Nachtrag 272) — bewusst NICHT hier,
        // s. `MxlVideoInput::new_unsynced`-Doku (identischer Bug: ein
        // sofort startender `appsrc`-Task vor der externen Verlinkung).
        let reader = match context.instance.create_flow_reader(flow_id) {
            Ok(r) => r,
            Err(e) => {
                cleanup_partial();
                return Err(format!("create_flow_reader({flow_id}): {e}"));
            }
        };
        let samples_reader = match reader.to_samples_reader() {
            Ok(sr) => sr,
            Err(e) => {
                cleanup_partial();
                return Err(format!("to_samples_reader: {e}"));
            }
        };
        let sample_rate_r = mxl_sys::Rational {
            numerator: sample_rate as i64,
            denominator: 1,
        };
        let batch_size = (sample_rate / 100).max(1) as u64;

        let running = Arc::new(AtomicBool::new(true));
        let running_thread = running.clone();
        let flowed = Arc::new(AtomicBool::new(false));
        let flowed_thread = flowed.clone();
        let heartbeat = Arc::new(AtomicU64::new(0));
        let heartbeat_thread = heartbeat.clone();
        let app_src: gst_app::AppSrc = match appsrc.clone().dynamic_cast::<gst_app::AppSrc>() {
            Ok(a) => a,
            Err(_) => {
                cleanup_partial();
                return Err("appsrc: cast to AppSrc failed".to_string());
            }
        };

        let flow_id_owned = flow_id.to_string();
        let gate = Arc::new(GateStats::default());
        let gate_thread = gate.clone();
        named_thread("mxl-audio-in", move || {
            read_audio_loop(
                &context,
                gate_thread,
                samples_reader,
                &flow_id_owned,
                &sample_rate_r,
                batch_size,
                &app_src,
                &running_thread,
                &flowed_thread,
                &heartbeat_thread,
                tolerance,
            );
        });

        Ok(MxlAudioInput {
            elements: vec![appsrc, convert.clone()],
            tail: convert,
            channels: channel_count,
            running,
            flowed,
            heartbeat,
            gate,
        })
    }

    /// S. `MxlVideoInput::activate`-Doku (identisches Muster).
    pub fn activate(&self) -> Result<(), String> {
        const AUDIO_STATE_CHANGE_TIMEOUT: gst::ClockTime = gst::ClockTime::from_mseconds(100);
        for el in &self.elements {
            el.sync_state_with_parent()
                .map_err(|e| format!("sync_state_with_parent (MxlAudioInput): {e}"))?;
        }
        for el in &self.elements {
            let (result, state, pending) = el.state(AUDIO_STATE_CHANGE_TIMEOUT);
            if result.is_err() {
                eprintln!(
                    "omp-mediaio(mxl): MxlAudioInput: {} not settled within {AUDIO_STATE_CHANGE_TIMEOUT} (state={state:?}, pending={pending:?}) — continuing anyway",
                    el.name()
                );
            }
        }
        Ok(())
    }
}

/// Bytes pro Sample bei `audio/float32` (32 bit = 4 Byte) — einzige
/// Audio-`media_type`, die dieser Node schreibt/liest (s.
/// `audio_flow_def`), deshalb hier fest statt aus dem Flow-Def geparst.
const BYTES_PER_SAMPLE: usize = 4;

/// Verwebt die pro Kanal getrennten MXL-Byte-Slices
/// (`SamplesData::channel_data`, je Kanal in bis zu zwei Fragmente
/// gesplittet, falls der Ringpuffer umbricht) zu einem interleaved
/// `[s0c0, s0c1, …, s1c0, s1c1, …]`-Puffer, wie ihn ein plain
/// `audio/x-raw`-Buffer ohne `GstAudioMeta` erwartet (s. Kommentar bei
/// `MxlAudioInput::new`).
fn interleave_samples(data: &mxl::SamplesData<'_>) -> Vec<u8> {
    let channels = data.num_of_channels();
    if channels == 0 {
        return Vec::new();
    }
    let Ok((d1, d2)) = data.channel_data(0) else {
        return Vec::new();
    };
    let samples_per_channel = (d1.len() + d2.len()) / BYTES_PER_SAMPLE;

    let mut buf = vec![0u8; samples_per_channel * channels * BYTES_PER_SAMPLE];
    for channel in 0..channels {
        let Ok((d1, d2)) = data.channel_data(channel) else {
            continue;
        };
        let samples = d1.as_chunks::<BYTES_PER_SAMPLE>().0.iter().chain(d2.as_chunks::<BYTES_PER_SAMPLE>().0);
        let slots = buf.as_chunks_mut::<BYTES_PER_SAMPLE>().0.iter_mut();
        for (dst, sample) in slots.skip(channel).step_by(channels).zip(samples) {
            *dst = *sample;
        }
    }
    buf
}

#[allow(clippy::too_many_arguments)]
fn read_audio_loop(
    context: &Arc<MxlContext>,
    gate_stats: Arc<GateStats>,
    samples_reader: mxl::SamplesReader,
    flow_id: &str,
    sample_rate: &mxl_sys::Rational,
    batch_size: u64,
    app_src: &gst_app::AppSrc,
    running: &Arc<AtomicBool>,
    flowed: &Arc<AtomicBool>,
    heartbeat: &Arc<AtomicU64>,
    tolerance: crate::timebase::Tolerance,
) {
    let reference_caps = tai_reference_caps();
    let mut index = context.instance.get_current_index(sample_rate);
    // `Option`, gleicher Grund wie in `read_loop` (s. dortiger
    // `FLOW_INVALID`-Zweig) — außerhalb dieses einen Zweigs immer `Some`.
    let mut samples_reader = Some(samples_reader);
    let mut member = context.sync_group.as_ref().and_then(|g| g.add_samples_reader(samples_reader.as_ref().unwrap()).ok());
    let mut gate_stat = GateState { stats: gate_stats, ..GateState::default() };
    gate_stat.stats.member.store(member.is_some(), Ordering::Relaxed);
    let timebase = index_timebase_enabled();
    let batch_ns = (batch_size * 1_000_000_000 * sample_rate.denominator.max(1) as u64) / sample_rate.numerator.max(1) as u64;
    let mut note = crate::readernote::ReaderNote::new(&context.domain, flow_id);
    let port = omp_portstat::register("in", flow_id);
    let mut latency: Option<crate::timebase::LatencyTracker> = None;
    let latency_member = context.shared_latency.as_ref().map(|d| d.register());
    let mut last_pts: Option<u64> = None;
    let mut last_ok = std::time::Instant::now();
    while running.load(Ordering::Relaxed) {
        heartbeat.fetch_add(1, Ordering::Relaxed);
        if let (Some(_), Some(g)) = (&member, &context.sync_group) {
            // Die Gruppe wartet auf eine Zeit; der Block ist erst mit seinem Ende vollständig.
            sync_gate(context, g, sample_rate, index + batch_size, running, &mut gate_stat);
        }
        // Stale-Reader-Wächter: s. read_loop (Video).
        let read_result = if last_ok.elapsed() > STALE_READER_AFTER {
            last_ok = std::time::Instant::now();
            Err(mxl::Error::FlowInvalid)
        } else {
            {
                let r = samples_reader.as_ref().expect("samples_reader is Some outside the FLOW_INVALID branch");
                if blocking_reads() { r.read_block(index, batch_size as usize, READ_WAIT) } else { r.read_block_now(index, batch_size as usize) }
            }
        };
        let paused = read_result.is_ok() && last_ok.elapsed() > PAUSE_AFTER;
        if read_result.is_ok() {
            last_ok = std::time::Instant::now();
        }
        match read_result {
            Ok(data) => {
                let min_ns = match gate_stat.stats.min_ns.load(Ordering::Relaxed) {
                    0 => sync_output_floor_ns(),
                    v => v,
                };
                if min_ns != 0 && paused {
                    latency = None;
                }
                let tolerance = crate::timebase::Tolerance { min_latency_ns: tolerance.min_latency_ns.max(min_ns), ..tolerance };
                if let Some(t) = latency.as_mut() {
                    t.set_fixed(min_ns != 0 && gate_stat.stats.fixed.load(Ordering::Relaxed));
                    if min_ns != 0 {
                        t.set_min_ns(tolerance.min_latency_ns);
                    }
                    gate_stat.stats.need_ns.store(t.needed_ns(), Ordering::Relaxed);
                    t.unseen = gate_stat.stats.idle.load(Ordering::Relaxed);
                    gate_stat.stats.latency_ns.store(t.effective_ns, Ordering::Relaxed);
                }
                let pts = if timebase {
                    match index_pts(context, app_src, sample_rate, index, batch_ns, &mut latency, &mut last_pts, latency_member.as_ref(), &mut note, tolerance, gate_stat.stats.offset_ns.load(Ordering::Relaxed)) {
                        IndexPts::Push(pts) => {
                            // Schon zum ersten Block: der Abnehmer rechnet damit auf den Ursprung zurück.
                            gate_stat.stats.latency_ns.store(latency.as_ref().map_or(0, |t| t.effective_ns), Ordering::Relaxed);
                            Some(pts)
                        }
                        IndexPts::Skip => {
                            index += batch_size;
                            continue;
                        }
                        IndexPts::Settling => {
                            thread::sleep(Duration::from_millis(5));
                            index = context.instance.get_current_index(sample_rate);
                            continue;
                        }
                        IndexPts::NotPlaying => {
                            // Wie beim Bild: beim aktuellen Block anfangen, sonst zählt die Anlaufzeit als Verzug.
                            thread::sleep(Duration::from_millis(5));
                            index = context.instance.get_current_index(sample_rate);
                            continue;
                        }
                    }
                } else {
                    None
                };
                let levels: Vec<(&[u8], &[u8])> = (0..data.num_of_channels()).map(|c| data.channel_data(c).unwrap_or((&[], &[]))).collect();
                port.audio(&levels);
                let mut buffer = gst::Buffer::from_slice(interleave_samples(&data));
                if let (Some(pts), Some(b)) = (pts, buffer.get_mut()) {
                    b.set_pts(gst::ClockTime::from_nseconds(pts));
                    b.set_duration(gst::ClockTime::from_nseconds(batch_ns));
                }
                // Ursprungs-Zeitstempel des Batch-Starts als Referenz-Meta
                // (gleiches Prinzip wie im Video-Lesepfad, `read_loop`).
                if let Ok(ts_ns) = context.instance.index_to_timestamp(index, sample_rate)
                    && let Some(buffer_mut) = buffer.get_mut()
                {
                    gst::ReferenceTimestampMeta::add(
                        buffer_mut,
                        &reference_caps,
                        gst::ClockTime::from_nseconds(ts_ns),
                        gst::ClockTime::NONE,
                    );
                }
                // Gleiches Prinzip wie in `read_loop` oben: ein Leaky-
                // `push_buffer()`-Fehlschlag bei kurzem Rueckstau ist der
                // gewollte Drop-Fall, kein fataler Fehler, und darf den
                // Reader-Thread nicht dauerhaft beenden.
                if app_src.push_buffer(buffer).is_ok() {
                    port.unit(index, batch_size, false);
                    flowed.store(true, Ordering::Relaxed);
                } else {
                    port.rejected(index, batch_size);
                }
                index += batch_size;
            }
            Err(mxl::Error::OutOfRangeTooLate) => {
                note.dropped();
                // Wie bei MxlVideoInputs read_loop: zu weit zurück, auf
                // den aktuellen Head springen statt endlos veraltete
                // Indizes anzufragen. Backoff wie bei OutOfRangeTooEarly
                // (s. dortiger read_loop-Fix, gleicher live gefundener
                // CPU-Spin-Bug — dieser Zweig hatte bislang keinen).
                let head = samples_reader.as_ref().and_then(|r| r.get_runtime_info().ok()).map(|i| i.headIndex.saturating_sub(batch_size));
                index = resume_index(context.instance.get_current_index(sample_rate), head, 1_000_000_000 / batch_ns.max(1) * batch_size).max(index + 1);
                thread::sleep(Duration::from_millis(5));
            }
            Err(e @ (mxl::Error::OutOfRangeTooEarly | mxl::Error::Timeout)) => {
                // Noch nicht geschrieben — gleichen Index nach kurzem
                // Rust-seitigem Backoff erneut versuchen. Gleicher Grund
                // wie bei `MxlVideoInput`s `read_loop`: bewusst
                // `get_samples_non_blocking` statt des blockierenden
                // `get_samples` (docs/decisions.md, 2026-07-17), das den
                // nachgewiesenen Futex-Hang im vendorten MXL-C++ bei ≥3
                // gleichzeitigen Lesern umgeht. [2026-11-18] Standard jetzt blockierend (s. `blocking_reads`).
                if !matches!(e, mxl::Error::Timeout) {
                    thread::sleep(Duration::from_millis(5));
                }
            }
            // Gleiches Prinzip wie in `read_loop` oben: Reader gegen dieselbe Flow-ID neu öffnen.
            Err(mxl::Error::FlowInvalid) => {
                // Echter Root Cause: s. `read_loop`s ausführliche Doku am
                // gleichnamigen Zweig — der alte Reader muss VOR dem
                // nächsten `create_flow_reader`-Aufruf fallengelassen
                // werden, sonst liefert der Instance-interne, nach
                // `flowId` referenzgezählte Reader-Cache im vendorten C++
                // (`Instance::getFlowReader`) auf ewig denselben, längst
                // auf gelöschte Dateien zeigenden Reader zurück.
                drop(member.take());
                drop(samples_reader.take());
                // Quelle weg: nachlassend oft versuchen (200 ms bis 2 s), selten melden, beim Stoppen aufgeben.
                let mut attempts = 0u32;
                while running.load(Ordering::Relaxed) {
                    match context
                        .instance
                        .create_flow_reader(flow_id)
                        .and_then(|r| r.to_samples_reader())
                    {
                        Ok(new_reader) => {
                            member = context.sync_group.as_ref().and_then(|g| g.add_samples_reader(&new_reader).ok());
                            gate_stat.stats.member.store(member.is_some(), Ordering::Relaxed);
                            samples_reader = Some(new_reader);
                            index = context.instance.get_current_index(sample_rate);
                            break;
                        }
                        Err(e) => {
                            // beim ersten Versuch und dann etwa jede Minute
                            if attempts % 30 == 0 {
                                eprintln!("omp-mediaio(mxl): reopen {flow_id} after FLOW_INVALID failed: {e} — retrying");
                            }
                            attempts += 1;
                            thread::sleep(Duration::from_millis(200 * u64::from(attempts.min(10))));
                        }
                    }
                }
            }
            Err(e) => {
                eprintln!("omp-mediaio(mxl): get_samples_non_blocking {index} failed: {e}");
                thread::sleep(Duration::from_millis(200));
            }
        }
    }
}

impl MxlAudioInput {
    /// S. `MxlVideoOutput::flowed_handle`.
    pub fn flowed_handle(&self) -> Arc<AtomicBool> {
        self.flowed.clone()
    }

    /// Zähler des Lese-Tors (Synchronization-Group) dieses Eingangs.
    pub fn gate_stats(&self) -> Arc<GateStats> {
        self.gate.clone()
    }

    /// S. `MxlVideoOutput::heartbeat_handle`.
    pub fn heartbeat_handle(&self) -> Arc<AtomicU64> {
        self.heartbeat.clone()
    }

    /// S. `MxlVideoInput::stop` — identisches Muster/identische
    /// Begründung, Aufrufer, die diesen Eingang chirurgisch aus einer
    /// laufenden Pipeline entfernen, müssen dies vor `remove_elements`
    /// aufrufen statt sich auf das finale `drop()` zu verlassen.
    pub fn stop(&self) {
        self.running.store(false, Ordering::Relaxed);
    }
}

impl crate::MediaFlow for MxlAudioInput {
    fn has_flowed(&self) -> bool {
        self.flowed.load(Ordering::Relaxed)
    }
}

impl Drop for MxlAudioInput {
    fn drop(&mut self) {
        self.running.store(false, Ordering::Relaxed);
    }
}

#[cfg(test)]
mod tests {
    //! End-to-End-Loopback-Test für C4s Verifikationsschritt: schreibt
    //! einige Frames über `MxlVideoOutput`, liest sie über einen zweiten
    //! `MxlContext` (simuliert einen zweiten Prozess, wie es
    //! `omp-viewer`/`omp-switcher` real tun würden) über `MxlVideoInput`
    //! zurück und zählt angekommene Buffer. Braucht ein gebautes
    //! `libmxl.so` im `LD_LIBRARY_PATH` (`source deploy/dev/mxl.env`) —
    //! ohne das schlägt `MxlContext::new` kontrolliert fehl statt zu
    //! hängen.
    /// Ohne gebautes `libmxl.so` (`source deploy/dev/mxl.env`) überspringen
    /// die MXL-Tests mit einem Hinweis, statt rot zu werden.
    fn libmxl_available() -> bool {
        let ok = mxl::load_api("libmxl.so").is_ok();
        if !ok {
            eprintln!("SKIP: libmxl.so nicht ladbar (source deploy/dev/mxl.env)");
        }
        ok
    }

    use std::sync::atomic::{AtomicU32, Ordering};

    use super::*;

    #[test]
    fn farbangaben_je_format_und_groesse() {
        gst::init().unwrap();
        for (format, height, want) in [("AYUV", 720, "bt709"), ("Y42B", 576, "bt601"), ("GRAY8", 720, ""), ("GRAY8", 576, "")] {
            let mut caps = video_caps(height * 16 / 9, height, 25, 1);
            caps.make_mut().set("format", format);
            name_colors(&mut caps).unwrap();
            let s = caps.structure(0).unwrap();
            assert!(want.is_empty() || s.get::<&str>("colorimetry") == Ok(want), "{s}");
            assert_eq!(s.has_field("chroma-site"), !want.is_empty(), "{s}");
        }
    }

    const TEST_FLOW_ID: &str = "6f2a9c1e-6b7d-4a3a-9c1e-6b7d4a3a9c1e";

    // D8 Teil 3 (ARCHITECTURE.md §15.1 Punkt 3/4): `compute_write_index`
    // ist eine reine Funktion, keine echte MXL-Domain/GStreamer-Pipeline
    // nötig — anders als die übrigen Tests in diesem Modul.

    #[test]
    fn time_note_writes_on_change_and_removes_itself() {
        let dir = std::env::temp_dir().join(format!("omp-time-test-{}", std::process::id()));
        let path = dir.join(".omp-time").join("flow");
        std::fs::create_dir_all(dir.join(".omp-time")).expect("dir");
        std::fs::write(dir.join(".omp-time").join("verwaist"), "pts").expect("alt");
        {
            let mut n = TimeNote::new(dir.to_str().expect("utf8"), "flow");
            n.note(TimeOrigin::Pts);
            assert_eq!(std::fs::read_to_string(&path).expect("datei"), "pts");
            assert!(!dir.join(".omp-time").join("verwaist").exists(), "Eintrag ohne Flow wird entfernt");
            n.note(TimeOrigin::Origin);
            assert_eq!(std::fs::read_to_string(&path).expect("datei"), "origin");
        }
        assert!(!path.exists());
        let _ = std::fs::remove_dir_all(dir);
    }

    #[test]
    fn compute_write_index_keeps_the_origin_as_label() {
        let index = compute_write_index(Some(1000), None, 1, false, || unreachable!("mit Ursprung zählt die Uhr nicht"));
        assert_eq!(index, Some(1000), "Etikett bleibt, der Latenzausgleich geschieht beim Bereitstellen");
    }

    #[test]
    fn wiedereinstieg_am_schreibkopf_einer_spaeten_quelle() {
        assert_eq!(resume_index(1000, Some(992), 25), 992, "schreibt 8 Bilder später als die Etiketten");
        assert_eq!(resume_index(1000, Some(700), 25), 1000, "stehender Fluss");
        assert_eq!(resume_index(1000, Some(1001), 25), 1000);
        assert_eq!(resume_index(1000, None, 25), 1000);
    }

    #[test]
    fn strict_origin_drops_a_duplicate_instead_of_ratcheting_the_label_ahead() {
        // Bild mit Ursprung 100 wurde auf Etikett 100 geschrieben; `videorate` liefert ein
        // Duplikat (Ursprung 100): strikt → verworfen (kein Etikett 101).
        assert_eq!(compute_write_index(Some(100), Some(100), 1, true, || 0), None);
        // Das nächste echte Bild (Ursprung 101) bekommt dann exakt 101 (nicht 102).
        assert_eq!(compute_write_index(Some(101), Some(100), 1, true, || 0), Some(101));
        // Altes Verhalten (nicht strikt): Duplikat → 101, nächstes echtes Bild → 102 (Drift).
        assert_eq!(compute_write_index(Some(100), Some(100), 1, false, || 0), Some(101));
        assert_eq!(compute_write_index(Some(101), Some(101), 1, false, || 0), Some(102));
    }

    #[test]
    fn compute_write_index_origin_stays_monotonic_and_capped() {
        assert_eq!(compute_write_index(Some(1000), Some(999), 1, false, || 0), Some(1000));
        // Letzter knapp davor (innerhalb des Caps): kein Rückwärtssprung.
        assert_eq!(compute_write_index(Some(1000), Some(1000), 1, false, || 0), Some(1001));
        // Weit davor (Bilder schneller als Echtzeit): verwerfen statt dauerhaft in die Zukunft zu schreiben (Nachtrag 271).
        assert_eq!(compute_write_index(Some(1000), Some(1010), 1, false, || 0), None);
        // Audio: Cap in Batches.
        assert_eq!(compute_write_index(Some(48_000), Some(48_000 + 480 * 3), 480, false, || 0), None);
        assert_eq!(compute_write_index(Some(48_000), Some(48_000), 480, false, || 0), Some(48_480));
    }

    #[test]
    fn compute_write_index_without_origin_reads_the_wallclock_every_call() {
        assert_eq!(compute_write_index(None, None, 1, false, || 2000), Some(2000));
        assert_eq!(compute_write_index(None, Some(2000), 1, false, || 2010), Some(2010), "nicht der alte Anker");
    }

    #[test]
    fn compute_write_index_no_origin_monotonic_guard_within_cap_still_advances() {
        // Ratschen-Boden liegt nur 1 Schritt vor der Wallclock (innerhalb
        // von MAX_RATCHET_AHEAD_STEPS=2) -> weiterhin normal bedient, kein
        // Verwerfen bei jedem kleinen, harmlosen Vorsprung.
        let index = compute_write_index(None, Some(2010), 1, false, || 2010);
        assert_eq!(index, Some(2011), "max(wallclock+delay, letzter+1) innerhalb des Caps");
    }

    #[test]
    fn compute_write_index_no_origin_drops_sample_when_ratchet_drifted_too_far() {
        // Nachtrag 237 (2026-09-18, live mit omp-scope/mxl-info gefunden):
        // der Ratschen-Boden (letzter+step) kann durch Scheduling-Stocker
        // vor die Wallclock geschoben werden und fiel bisher NIE wieder
        // zurück -- hier liegt er 9 vor der Wallclock, klar über dem Cap
        // von 2. Erwartung: `None` (Sample verwerfen), NICHT einfach der
        // alte Ratschen-Wert 2011 wie vor dem Fix.
        let index = compute_write_index(None, Some(2010), 1, false, || 2001);
        assert_eq!(
            index, None,
            "Vorsprung von 9 > Cap 2 -> verwerfen statt Ratschen-Boden weiter zu bedienen"
        );
    }

    #[test]
    fn compute_write_index_no_origin_recovers_once_wallclock_catches_up() {
        // Anschluss an den vorigen Test: der Aufrufer lässt `last_written`
        // nach einem `None` unverändert (s. `write_loop`/`write_audio_loop`
        // — `continue` ohne `last_written`-Update). Holt die Wallclock
        // wieder bis auf das Cap auf, läuft das Schreiben ohne
        // Rückwärtssprung von selbst weiter.
        let index = compute_write_index(None, Some(2010), 1, false, || 2009);
        assert_eq!(index, Some(2011), "Vorsprung wieder innerhalb des Caps -> normales Ratschen");
    }

    #[test]
    fn compute_write_index_step_parameter_covers_audio_batches() {
        // `step` ist `batch_size` im Audio-Schreibpfad (`write_audio_loop`),
        // nicht `1` wie bei Video — dieselbe Cap-Logik muss dafür
        // unverändert funktionieren, nur mit größerer Schrittweite.
        let index = compute_write_index(None, Some(1000), 480, false, || 1480);
        assert_eq!(index, Some(1480), "Wallclock exakt im Takt -> kein Ratschen nötig");

        // Wallclock ~1,7 ms (80 Samples) hinter dem Boden: normaler Abhol-
        // Jitter, KEIN Verwerfen (früher: Cap in Samples statt Batches,
        // verwarf hier einen ganzen Block, Nachtrag 271).
        let index = compute_write_index(None, Some(1000), 480, false, || 1400);
        assert_eq!(index, Some(1480), "Jitter innerhalb von 2 Batches wird bedient");

        let index = compute_write_index(None, Some(1480), 480, false, || 900);
        assert_eq!(
            index, None,
            "Wallclock weit hinter dem Ratschen-Boden -> verwerfen, exakt wie bei Video"
        );
    }

    #[test]
    fn write_then_read_loopback() {
        if !libmxl_available() {
            return;
        }
        gst::init().expect("gst::init");

        let domain = std::env::temp_dir().join("omp-mxl-test-domain");
        std::fs::create_dir_all(&domain).expect("create test domain dir");
        let domain = domain.to_string_lossy().to_string();

        let write_context = Arc::new(MxlContext::new(&domain).expect(
            "MxlContext::new (writer) — libmxl.so im LD_LIBRARY_PATH? source deploy/dev/mxl.env",
        ));

        let write_pipeline = gst::Pipeline::new();
        let videotestsrc = gst::ElementFactory::make("videotestsrc")
            .property("is-live", true)
            .property("num-buffers", 50i32)
            .property_from_str("pattern", "smpte")
            .build()
            .expect("videotestsrc");
        write_pipeline.add(&videotestsrc).expect("add videotestsrc");

        let _output = MxlVideoOutput::new(
            &write_pipeline,
            &videotestsrc,
            write_context,
            TEST_FLOW_ID,
            "omp-mediaio loopback test",
            640,
            480,
            25,
            1,
            Arc::new(AtomicU64::new(0)),
        )
        .expect("MxlVideoOutput::new");
        _output.set_active(true);

        write_pipeline
            .set_state(gst::State::Playing)
            .expect("write pipeline playing");

        // Dem Writer-Thread etwas Zeit geben, den Flow anzulegen und ein
        // paar Grains zu schreiben, bevor der Reader aufmacht.
        std::thread::sleep(Duration::from_millis(500));

        let read_context = Arc::new(MxlContext::new(&domain).expect("MxlContext::new (reader)"));
        let read_pipeline = gst::Pipeline::new();
        let input = MxlVideoInput::new(&read_pipeline, read_context, TEST_FLOW_ID)
            .expect("MxlVideoInput::new");
        let fakesink = gst::ElementFactory::make("fakesink")
            .property("sync", false)
            .build()
            .expect("fakesink");
        read_pipeline.add(&fakesink).expect("add fakesink");
        input.tail.link(&fakesink).expect("link tail to fakesink");

        let received = Arc::new(AtomicU32::new(0));
        let received_probe = received.clone();
        fakesink
            .static_pad("sink")
            .expect("fakesink sink pad")
            .add_probe(gst::PadProbeType::BUFFER, move |_pad, _info| {
                received_probe.fetch_add(1, Ordering::Relaxed);
                gst::PadProbeReturn::Ok
            });

        read_pipeline
            .set_state(gst::State::Playing)
            .expect("read pipeline playing");

        std::thread::sleep(Duration::from_secs(3));

        write_pipeline
            .set_state(gst::State::Null)
            .expect("write pipeline null");
        read_pipeline
            .set_state(gst::State::Null)
            .expect("read pipeline null");

        assert!(
            received.load(Ordering::Relaxed) > 0,
            "expected at least one buffer to arrive at the reader's fakesink via MXL"
        );
    }

    /// Bisher gab es keinen einzigen Test, der `MxlAudioOutput` real über
    /// eine GStreamer-Pipeline schreiben lässt (2026-09-18, beim Fixen der
    /// in Nachtrag 226 gemessenen Audio-Index-Drift aufgefallen — s.
    /// Kommentar in `write_audio_loop`). Nachgezogen als einfacher
    /// Fluss-Regressionstest, analog zu `write_then_read_loopback`.
    #[test]
    fn audio_output_flows() {
        if !libmxl_available() {
            return;
        }
        gst::init().expect("gst::init");
        let domain = std::env::temp_dir().join("omp-mxl-test-audio-flow");
        let _ = std::fs::remove_dir_all(&domain);
        std::fs::create_dir_all(&domain).expect("create test domain dir");
        let domain = domain.to_string_lossy().to_string();

        let write_context = Arc::new(MxlContext::new(&domain).expect("MxlContext::new (writer)"));
        let write_pipeline = gst::Pipeline::new();
        let audiotestsrc = gst::ElementFactory::make("audiotestsrc")
            .property("is-live", true)
            .property("num-buffers", 100i32)
            .build()
            .expect("audiotestsrc");
        write_pipeline.add(&audiotestsrc).expect("add audiotestsrc");

        let output = MxlAudioOutput::new(
            &write_pipeline,
            &audiotestsrc,
            write_context,
            "6f2a9c1e-6b7d-4a3a-9c1e-6b7d4a3a9c2f",
            "omp-mediaio audio flow test",
            48000,
            2,
        )
        .expect("MxlAudioOutput::new");
        output.set_active(true);
        let flowed = output.flowed_handle();

        write_pipeline
            .set_state(gst::State::Playing)
            .expect("write pipeline playing");
        std::thread::sleep(Duration::from_secs(2));
        write_pipeline
            .set_state(gst::State::Null)
            .expect("write pipeline null");

        assert!(flowed.load(Ordering::Relaxed), "expected MxlAudioOutput to have written at least one batch");
    }

    /// Regressionstest für den echten Produktionspfad (`MxlVideoInput::new`
    /// → `read_loop`, über GStreamer/`appsrc`, nicht die rohen `mxl`-Crate-
    /// Aufrufe wie `three_readers_livelock_diagnostic`): drei unabhängige
    /// `MxlVideoInput`s (eigener `MxlContext` je Instanz, wie
    /// `omp-video-mixer-me`s fg/bg/pst-Zweige es real täten) lesen
    /// gleichzeitig denselben Flow. Vor dem `get_grain_non_blocking`-Fix
    /// (docs/decisions.md 2026-07-17) hing dieses Szenario zuverlässig
    /// (siehe `three_readers_livelock_diagnostic`); dieser Test muss
    /// innerhalb der festen Sleep-Dauer fertig werden (kein offenes
    /// Polling, kein `#[ignore]` nötig) und alle drei Leser müssen Frames
    /// bekommen haben.
    #[test]
    fn three_concurrent_readers_same_flow_do_not_hang() {
        if !libmxl_available() {
            return;
        }
        gst::init().expect("gst::init");

        let domain = std::env::temp_dir().join("omp-mxl-test-domain-three-readers");
        let _ = std::fs::remove_dir_all(&domain);
        std::fs::create_dir_all(&domain).expect("create test domain dir");
        let domain = domain.to_string_lossy().to_string();

        const FLOW_ID: &str = "c2f66b0d-3333-4a3a-9c1e-6b7d4a3a9c1e";

        let write_context = Arc::new(MxlContext::new(&domain).expect("MxlContext::new (writer)"));
        let write_pipeline = gst::Pipeline::new();
        let videotestsrc = gst::ElementFactory::make("videotestsrc")
            .property("is-live", true)
            .property("num-buffers", 250i32) // ~10s bei 25fps
            .property_from_str("pattern", "smpte")
            .build()
            .expect("videotestsrc");
        write_pipeline.add(&videotestsrc).expect("add videotestsrc");
        let _output = MxlVideoOutput::new(
            &write_pipeline,
            &videotestsrc,
            write_context,
            FLOW_ID,
            "omp-mediaio three-readers test",
            640,
            480,
            25,
            1,
            Arc::new(AtomicU64::new(0)),
        )
        .expect("MxlVideoOutput::new");
        _output.set_active(true);
        write_pipeline
            .set_state(gst::State::Playing)
            .expect("write pipeline playing");

        thread::sleep(Duration::from_millis(500));

        struct ReaderHandle {
            _pipeline: gst::Pipeline,
            // Muss am Leben bleiben: `MxlVideoInput::drop` setzt
            // `running=false`, was den `read_loop`-Thread sofort beendet.
            _input: MxlVideoInput,
            received: Arc<AtomicU32>,
        }

        let readers: Vec<ReaderHandle> = (0..3)
            .map(|i| {
                let read_context =
                    Arc::new(MxlContext::new(&domain).expect("MxlContext::new (reader)"));
                let read_pipeline = gst::Pipeline::new();
                let input = MxlVideoInput::new(&read_pipeline, read_context, FLOW_ID)
                    .expect("MxlVideoInput::new");
                let fakesink = gst::ElementFactory::make("fakesink")
                    .property("sync", false)
                    .build()
                    .expect("fakesink");
                read_pipeline.add(&fakesink).expect("add fakesink");
                input.tail.link(&fakesink).expect("link tail to fakesink");

                let received = Arc::new(AtomicU32::new(0));
                let received_probe = received.clone();
                fakesink
                    .static_pad("sink")
                    .expect("fakesink sink pad")
                    .add_probe(gst::PadProbeType::BUFFER, move |_pad, _info| {
                        received_probe.fetch_add(1, Ordering::Relaxed);
                        gst::PadProbeReturn::Ok
                    });

                read_pipeline
                    .set_state(gst::State::Playing)
                    .unwrap_or_else(|e| panic!("read pipeline {i} playing: {e}"));

                ReaderHandle {
                    _pipeline: read_pipeline,
                    _input: input,
                    received,
                }
            })
            .collect();

        // Feste, bewusst kurze Wartezeit statt Polling: vor dem Fix wäre
        // dieser Test nie an diesen Punkt gekommen (Prozess hängt in
        // read_loop -> get_complete_grain, weit über jede sinnvolle
        // Sleep-Dauer hinaus, s. `three_readers_livelock_diagnostic`).
        thread::sleep(Duration::from_secs(5));

        write_pipeline
            .set_state(gst::State::Null)
            .expect("write pipeline null");

        for (i, r) in readers.iter().enumerate() {
            r._pipeline
                .set_state(gst::State::Null)
                .unwrap_or_else(|e| panic!("read pipeline {i} null: {e}"));
        }

        let counts: Vec<u32> = readers
            .iter()
            .map(|r| r.received.load(Ordering::Relaxed))
            .collect();
        println!("received counts: {counts:?}");
        for (i, count) in counts.iter().enumerate() {
            assert!(
                *count > 0,
                "reader {i} received no frames — three concurrent readers on the same flow \
                 must all flow independently (all counts: {counts:?})"
            );
        }
    }

    /// Verifiziert den in `read_loop`/`write_loop` genutzten Mechanismus
    /// (ARCHITECTURE.md §15 Punkt 4, nachgezogen 2026-07-12) direkt auf
    /// Buffer-Ebene, ohne eine volle Zwei-Prozess-Pipeline: ein Index,
    /// über `index_to_timestamp` in eine TAI-Zeit gewandelt und als
    /// `ReferenceTimestampMeta` angehängt, muss über
    /// `origin_index_from_buffer` unverändert zurückkommen.
    #[test]
    fn origin_timestamp_meta_round_trips_to_same_index() {
        if !libmxl_available() {
            return;
        }
        gst::init().expect("gst::init");

        let domain = std::env::temp_dir().join("omp-mxl-test-domain-origin");
        std::fs::create_dir_all(&domain).expect("create test domain dir");
        let domain = domain.to_string_lossy().to_string();

        let context = Arc::new(MxlContext::new(&domain).expect(
            "MxlContext::new — libmxl.so im LD_LIBRARY_PATH? source deploy/dev/mxl.env",
        ));
        let rate = mxl_sys::Rational {
            numerator: 25,
            denominator: 1,
        };
        let origin_index = context.instance.get_current_index(&rate) + 1000;
        let ts = context
            .instance
            .index_to_timestamp(origin_index, &rate)
            .expect("index_to_timestamp");

        let reference_caps = tai_reference_caps();
        let mut buffer = gst::Buffer::from_slice(vec![0u8; 4]);
        gst::ReferenceTimestampMeta::add(
            buffer.get_mut().expect("exclusive buffer"),
            &reference_caps,
            gst::ClockTime::from_nseconds(ts),
            gst::ClockTime::NONE,
        );

        let recovered = origin_index_from_buffer(&context, &buffer, &reference_caps, &rate);
        assert_eq!(
            recovered,
            Some(origin_index),
            "origin index should round-trip through the reference-timestamp meta unchanged"
        );
    }

    /// Ein Buffer ohne die Meta (z. B. ein Mixer-/Testquellen-Ausgang,
    /// der per Definition einen neuen Ursprung setzt) muss `None` liefern,
    /// damit der Aufrufer sauber auf das bisherige Zähler-Verhalten
    /// zurückfällt (`write_loop`/`write_audio_loop`).
    #[test]
    fn origin_index_from_buffer_returns_none_without_meta() {
        if !libmxl_available() {
            return;
        }
        gst::init().expect("gst::init");

        let domain = std::env::temp_dir().join("omp-mxl-test-domain-origin-none");
        std::fs::create_dir_all(&domain).expect("create test domain dir");
        let domain = domain.to_string_lossy().to_string();

        let context = Arc::new(
            MxlContext::new(&domain).expect("MxlContext::new"),
        );
        let rate = mxl_sys::Rational {
            numerator: 25,
            denominator: 1,
        };
        let reference_caps = tai_reference_caps();
        let buffer = gst::Buffer::from_slice(vec![0u8; 4]);

        assert_eq!(
            origin_index_from_buffer(&context, &buffer, &reference_caps, &rate),
            None,
            "a buffer without the meta must fall back to None (caller uses the counter-based index)"
        );
    }

    /// Diagnose-Test für den in `docs/decisions.md` (2026-07-10 "C8",
    /// 2026-07-16 "Nachtrag 2") dokumentierten MXL-Read-Livelock: schreibt
    /// ~16s Frames auf einen Flow und liest ihn gleichzeitig mit drei
    /// unabhängigen `MxlContext`s (simuliert drei getrennte Prozesse, wie
    /// `omp-video-mixer-me`s fg/bg/pst-Zweige es real täten) — exakt der
    /// Loop-Stil aus `read_loop` oben. Statt auf Erfolg/Fehlschlag zu
    /// prüfen, misst er die Wanduhrzeit jedes einzelnen
    /// `get_complete_grain`-Aufrufs: bleibt einer davon deutlich über dem
    /// übergebenen 500ms-Timeout hängen, ist das der direkte Beweis für das
    /// TOCTOU-Fenster in `waitUntilChanged`/`getGrain`
    /// (vendored `third_party/mxl/lib/internal/src/{Sync,
    /// PosixDiscreteFlowReader}.cpp`) — nicht nur eine Vermutung.
    /// `#[ignore]`, weil er ~16s läuft; gezielt aufrufen mit
    /// `cargo test --release -p omp-mediaio -- --ignored --nocapture
    /// three_readers_livelock_diagnostic`.
    #[test]
    #[ignore]
    fn three_readers_livelock_diagnostic() {
        gst::init().expect("gst::init");

        let domain = std::env::temp_dir().join("omp-mxl-test-domain-livelock");
        let _ = std::fs::remove_dir_all(&domain);
        std::fs::create_dir_all(&domain).expect("create test domain dir");
        let domain = domain.to_string_lossy().to_string();

        const FLOW_ID: &str = "b1e55a9c-1234-4d3e-9a1a-1234567890ab";
        const FRAME_MS: u64 = 40; // 25fps
        const WRITER_FRAMES: u64 = 400; // ~16s
        const READER_COUNT: usize = 3;
        const READ_TIMEOUT: Duration = Duration::from_millis(500);
        // Deutlich über READ_TIMEOUT: jeder einzelne Aufruf, der länger
        // braucht, kann nicht mehr durch legitimes Blockieren bis zum
        // Timeout erklärt werden.
        const HANG_THRESHOLD: Duration = Duration::from_millis(1500);

        let write_context = Arc::new(MxlContext::new(&domain).expect("MxlContext::new (writer)"));
        let rate = mxl_sys::Rational {
            numerator: 25,
            denominator: 1,
        };
        let flow_def = video_flow_def(FLOW_ID, "livelock-diagnostic", 640, 480, 25, 1, false);
        let (writer, _config, _was_created) = write_context
            .instance
            .create_flow_writer(&flow_def, None)
            .expect("create_flow_writer");
        let grain_writer = writer.to_grain_writer().expect("to_grain_writer");

        let writer_handle = thread::spawn(move || {
            let mut index = write_context.instance.get_current_index(&rate);
            for _ in 0..WRITER_FRAMES {
                match grain_writer.open_grain(index) {
                    Ok(mut access) => {
                        let payload = access.payload_mut();
                        payload.fill((index % 256) as u8);
                        let total_slices = access.total_slices();
                        if let Err(e) = access.commit(total_slices) {
                            eprintln!("[writer] commit {index} failed: {e}");
                        }
                    }
                    Err(e) => eprintln!("[writer] open_grain {index} failed: {e}"),
                }
                index += 1;
                thread::sleep(Duration::from_millis(FRAME_MS));
            }
        });

        // Schreiber etwas Vorlauf geben, wie im übrigen Test-Stil dieser
        // Datei.
        thread::sleep(Duration::from_millis(300));

        struct ReaderStats {
            id: usize,
            calls: u64,
            grains_received: u64,
            max_call_elapsed: Duration,
            hangs: Vec<(u64, Duration)>, // (call-index, elapsed) über HANG_THRESHOLD
        }

        let domain_for_readers = domain.clone();
        let reader_handles: Vec<_> = (0..READER_COUNT)
            .map(|id| {
                let domain = domain_for_readers.clone();
                thread::spawn(move || -> ReaderStats {
                    let context = MxlContext::new(&domain).expect("MxlContext::new (reader)");
                    let reader = context
                        .instance
                        .create_flow_reader(FLOW_ID)
                        .expect("create_flow_reader");
                    let grain_reader = reader.to_grain_reader().expect("to_grain_reader");

                    let mut stats = ReaderStats {
                        id,
                        calls: 0,
                        grains_received: 0,
                        max_call_elapsed: Duration::ZERO,
                        hangs: Vec::new(),
                    };
                    let mut index = context.instance.get_current_index(&rate);
                    // Etwas mehr Versuche als der Writer Frames schreibt,
                    // damit ein Reader, der ein paar Mal ins Leere pollt,
                    // trotzdem fertig wird, aber klar begrenzt bleibt.
                    let max_calls = WRITER_FRAMES * 3 + 200;

                    while stats.calls < max_calls {
                        let call_start = std::time::Instant::now();
                        let result = grain_reader.get_complete_grain(index, READ_TIMEOUT);
                        let elapsed = call_start.elapsed();
                        stats.calls += 1;
                        if elapsed > stats.max_call_elapsed {
                            stats.max_call_elapsed = elapsed;
                        }
                        if elapsed > HANG_THRESHOLD {
                            stats.hangs.push((stats.calls, elapsed));
                        }

                        match result {
                            Ok(_grain) => {
                                stats.grains_received += 1;
                                index += 1;
                            }
                            Err(mxl::Error::OutOfRangeTooLate) => {
                                index = context.instance.get_current_index(&rate);
                            }
                            Err(mxl::Error::Timeout | mxl::Error::OutOfRangeTooEarly) => {
                                thread::sleep(Duration::from_millis(5));
                            }
                            Err(_e) => {
                                thread::sleep(Duration::from_millis(200));
                            }
                        }
                    }
                    stats
                })
            })
            .collect();

        writer_handle.join().expect("writer thread panicked");

        // Den Lesern nach Schreib-Ende noch kurz Zeit geben, ihre letzten
        // Aufrufe regulär (per Timeout) zu beenden.
        let all_stats: Vec<ReaderStats> = reader_handles
            .into_iter()
            .map(|h| h.join().expect("reader thread panicked"))
            .collect();

        let mut any_hang = false;
        for s in &all_stats {
            println!(
                "[reader {}] calls={} grains_received={} max_call_elapsed={:?} hangs={:?}",
                s.id, s.calls, s.grains_received, s.max_call_elapsed, s.hangs
            );
            if !s.hangs.is_empty() {
                any_hang = true;
            }
        }

        if any_hang {
            println!(
                "LIVELOCK REPRODUCED: at least one get_complete_grain() call exceeded {:?} \
                 despite a requested timeout of {:?} — confirms the TOCTOU deadline-skip in \
                 vendored MXL C++ (waitUntilChanged / PosixDiscreteFlowReader::getGrain).",
                HANG_THRESHOLD, READ_TIMEOUT
            );
        } else {
            println!(
                "No call exceeded {:?} in this run ({} readers, {} writer frames) — livelock is \
                 timing-dependent, did not trigger this time.",
                HANG_THRESHOLD, READER_COUNT, WRITER_FRAMES
            );
        }
    }
}

#[cfg(test)]
mod shared_latency_tests {
    use super::*;

    #[test]
    fn effective_latency_is_the_maximum_of_all_members() {
        let d = Arc::new(SharedLatency::default());
        let video = d.register();
        let audio = d.register();
        assert_eq!(video.update(120_000_000), 120_000_000);
        // Audio hätte allein 20 ms, wirksam sind die 120 ms des Videos → gleiche Verschiebung.
        assert_eq!(audio.update(20_000_000), 120_000_000);
        // Video wächst → Audio folgt beim nächsten Update.
        assert_eq!(video.update(160_000_000), 160_000_000);
        assert_eq!(audio.update(20_000_000), 160_000_000);
    }

    #[test]
    fn domain_settles_only_after_the_startup_window() {
        let d = Arc::new(SharedLatency::default());
        let m = d.register();
        assert!(!m.settled(), "direkt nach der Anmeldung läuft das Anlauf-Fenster noch");
        std::thread::sleep(SHARED_LATENCY_SETTLE + Duration::from_millis(30));
        assert!(m.settled());
    }

    #[test]
    fn dropped_member_no_longer_holds_the_latency_up() {
        let d = Arc::new(SharedLatency::default());
        let video = d.register();
        let audio = d.register();
        video.update(120_000_000);
        assert_eq!(audio.update(20_000_000), 120_000_000);
        drop(video);
        assert_eq!(audio.update(20_000_000), 20_000_000);
    }
}

// ---------------------------------------------------------------------------
// Daten-/Ancillary-Ausgang (Kapitel 37)
// ---------------------------------------------------------------------------

/// Flow-Definition eines Ancillary-Daten-Flows (`video/smpte291`), Struktur wie
/// `third_party/mxl/lib/tests/data/data_flow.json`.
pub(crate) fn data_flow_def(flow_id: &str, label: &str, group: &str, rate_num: u32, rate_den: u32) -> String {
    serde_json::json!({
        "id": flow_id,
        "label": label,
        "description": format!("OpenMediaPlatform: {label}"),
        "tags": { "urn:x-nmos:tag:grouphint/v1.0": [format!("{}:{}", crate::group::name_or(group), crate::group::role_for("Ancillary Data", flow_id))] },
        "format": "urn:x-nmos:format:data",
        "parents": [],
        "media_type": "video/smpte291",
        "grain_rate": { "numerator": rate_num, "denominator": rate_den },
    })
    .to_string()
}

/// Schreiber für einen MXL-Daten-Flow (`video/smpte291`): ein Grain je Bildperiode, Index aus der
/// MXL-TAI-Zeit. Die Aufrufer (z. B. `omp-scte35`) bilden die Grain-Nutzlast selbst.
pub struct MxlDataOutput {
    context: Arc<MxlContext>,
    writer: Mutex<(crate::flowwriter::Switch<mxl::GrainWriter>, crate::gapfill::GrainGaps)>,
    rate: mxl_sys::Rational,
    flow_id: String,
}

impl MxlDataOutput {
    pub fn new(context: Arc<MxlContext>, flow_id: &str, label: &str, group: &str, rate_num: u32, rate_den: u32) -> Result<Self, String> {
        let def = data_flow_def(flow_id, label, group, rate_num, rate_den);
        let (writer, was_created) = crate::flowwriter::open(&context.instance, &def, |w| w.to_grain_writer()).map_err(|e| format!("create_flow_writer(data): {e}"))?;
        if !was_created {
            eprintln!("omp-mediaio(mxl): reusing existing data flow {flow_id}");
        }
        Ok(MxlDataOutput {
            context,
            writer: Mutex::new((writer, Default::default())),
            rate: mxl_sys::Rational { numerator: rate_num as i64, denominator: rate_den as i64 },
            flow_id: flow_id.to_string(),
        })
    }

    pub fn flow_id(&self) -> &str {
        &self.flow_id
    }

    /// Dauer einer Bildperiode in Nanosekunden.
    pub fn period_ns(&self) -> u64 {
        (1_000_000_000u128 * self.rate.denominator as u128 / self.rate.numerator as u128) as u64
    }

    /// Aktueller Grain-Index (TAI).
    pub fn current_index(&self) -> u64 {
        self.context.instance.get_current_index(&self.rate)
    }

    /// Grain-Index der nächstgelegenen Bildgrenze zum Zeitpunkt `now + delay_ns`. Schnittzeitpunkte liegen
    /// auf Bildgrenzen und kommen mit Rundungsrauschen (ms-Umrechnung, zwei Uhrablesungen) an: „nächste
    /// Grenze“ statt „aufrunden“ verhindert, dass ein Rauschen von +1 ms ein Bild später schneidet.
    pub fn index_after_ns(&self, delay_ns: u64) -> u64 {
        self.index_at_ns(self.context.now_ns().saturating_add(delay_ns))
    }

    /// Wie [`Self::index_after_ns`], aber für einen absoluten MXL-Zeitpunkt (TAI ns) — ohne Laufzeitverlust
    /// eines relativen Vorlaufs auf dem Weg zum Aufrufer.
    pub fn index_at_ns(&self, target: u64) -> u64 {
        let idx = self.context.instance.timestamp_to_index(target, &self.rate).unwrap_or_else(|_| self.current_index());
        match (self.context.instance.index_to_timestamp(idx, &self.rate), self.context.instance.index_to_timestamp(idx + 1, &self.rate)) {
            (Ok(a), Ok(b)) if target.abs_diff(b) < target.abs_diff(a) => idx + 1,
            _ => idx,
        }
    }

    /// Schläft bis zum Beginn des Grains `index`.
    pub fn sleep_until_index(&self, index: u64) {
        if let Ok(d) = self.context.instance.get_duration_until_index(index, &self.rate) {
            self.context.instance.sleep_for(d);
        }
    }

    /// Schreibt die Nutzlast als Grain `index` (kürzere Nutzlast wird mit Nullen aufgefüllt).
    pub fn write_grain(&self, index: u64, payload: &[u8]) -> Result<(), String> {
        let mut guard = self.writer.lock().map_err(|_| "Schreiber vergiftet".to_string())?;
        let (writer, gaps) = &mut *guard;
        let Some((writer, replaced)) = writer.writer() else {
            return Ok(());
        };
        if replaced {
            *gaps = Default::default();
        }
        let mut too_large = None;
        gaps.write(writer, index, |buf| {
            if payload.len() > buf.len() {
                too_large = Some(buf.len());
                return false;
            }
            buf[..payload.len()].copy_from_slice(payload);
            buf[payload.len()..].fill(0);
            true
        })
        .map_err(|e| format!("write grain {index}: {e}"))?;
        match too_large {
            Some(len) => Err(format!("Nutzlast {} Byte größer als der Grain ({len})", payload.len())),
            None => Ok(()),
        }
    }
}

// ---------------------------------------------------------------------------
// Daten-/Ancillary-Eingang (Untertitel-Aux-Eingang von Viewer und Multiviewer)
// ---------------------------------------------------------------------------

/// Leser für einen MXL-Daten-Flow (`video/smpte291`): ein eigener Thread liest Grain für Grain (nicht blockierend,
/// 5-ms-Backoff wie `read_loop`, s. dort zum Futex-Livelock) und reicht jede Nutzlast an `on_grain`. Öffnet den
/// Leser neu, wenn der Schreiber seinen Flow neu anlegt (`FLOW_INVALID`) oder lange nichts ankam.
pub struct MxlDataInput {
    running: Arc<AtomicBool>,
    flowed: Arc<AtomicBool>,
    heartbeat: Arc<AtomicU64>,
}

pub fn grain_rate_of(def: &str) -> (i64, i64) {
    serde_json::from_str::<serde_json::Value>(def)
        .ok()
        .and_then(|v| Some((v.get("grain_rate")?.get("numerator")?.as_i64()?, v.get("grain_rate")?.get("denominator").and_then(|d| d.as_i64()).unwrap_or(1))))
        .filter(|(n, d)| *n > 0 && *d > 0)
        .unwrap_or((25, 1))
}

impl MxlDataInput {
    pub fn new(context: Arc<MxlContext>, flow_id: &str, on_grain: impl Fn(&[u8]) + Send + 'static) -> Result<Self, String> {
        Self::new_indexed(context, flow_id, move |_, payload| on_grain(payload))
    }

    /// Wie [`Self::new`], der Rückruf bekommt zusätzlich den Grain-Index (→ `MxlContext::index_to_ns` mit der Rate des Flows).
    /// Taugt für jeden Grain-Flow, auch Video (Frame-Messungen).
    pub fn new_indexed(context: Arc<MxlContext>, flow_id: &str, on_grain: impl Fn(u64, &[u8]) + Send + 'static) -> Result<Self, String> {
        let def = context.flow_def(flow_id)?;
        let (num, den) = grain_rate_of(&def);
        let rate = mxl_sys::Rational { numerator: num, denominator: den };
        let open = {
            let context = context.clone();
            let flow_id = flow_id.to_string();
            move || context.instance.create_flow_reader(&flow_id).and_then(|r| r.to_grain_reader()).map_err(|e| format!("create_flow_reader({flow_id}): {e}"))
        };
        let reader = open()?;
        let running = Arc::new(AtomicBool::new(true));
        let flowed = Arc::new(AtomicBool::new(false));
        let heartbeat = Arc::new(AtomicU64::new(0));
        let (running_t, flowed_t, heartbeat_t) = (running.clone(), flowed.clone(), heartbeat.clone());
        thread::spawn(move || {
            let mut reader = Some(reader);
            let mut index = context.instance.get_current_index(&rate);
            let mut last_ok = std::time::Instant::now();
            while running_t.load(Ordering::Relaxed) {
                heartbeat_t.fetch_add(1, Ordering::Relaxed);
                let result = if last_ok.elapsed() > STALE_READER_AFTER {
                    last_ok = std::time::Instant::now();
                    Err(mxl::Error::FlowInvalid)
                } else {
                    {
                        let r = reader.as_ref().expect("Leser vorhanden");
                        if blocking_reads() { r.get_complete_grain(index, READ_WAIT) } else { r.get_grain_non_blocking(index) }
                    }
                };
                match result {
                    Ok(grain) => {
                        last_ok = std::time::Instant::now();
                        if grain.index != index {
                            index = if grain.index < index { index + 1 } else { context.instance.get_current_index(&rate) };
                            continue;
                        }
                        if grain_invalid(grain.flags) {
                            index += 1;
                            continue;
                        }
                        // Teil-Grains überspringen wir bewusst nicht aus: ein Daten-Grain hat eine Slice.
                        if grain.payload.len() >= crate::anc::HEADER_LEN {
                            on_grain(index, grain.payload);
                            flowed_t.store(true, Ordering::Relaxed);
                        }
                        index += 1;
                    }
                    Err(mxl::Error::Timeout) => {} // blockierender Modus: schon gewartet
                    Err(mxl::Error::OutOfRangeTooEarly) => thread::sleep(Duration::from_millis(5)),
                    Err(mxl::Error::OutOfRangeTooLate) => {
                        index = context.instance.get_current_index(&rate);
                        thread::sleep(Duration::from_millis(5));
                    }
                    Err(_) => {
                        // Flow ungültig (Schreiber hat ihn neu angelegt) oder lange nichts gelesen: Leser neu öffnen.
                        drop(reader.take());
                        loop {
                            if !running_t.load(Ordering::Relaxed) {
                                return;
                            }
                            match open() {
                                Ok(r) => {
                                    reader = Some(r);
                                    index = context.instance.get_current_index(&rate);
                                    break;
                                }
                                Err(_) => thread::sleep(Duration::from_millis(200)),
                            }
                        }
                    }
                }
            }
        });
        Ok(MxlDataInput { running, flowed, heartbeat })
    }

    pub fn flowed_handle(&self) -> Arc<AtomicBool> {
        self.flowed.clone()
    }

    pub fn heartbeat_handle(&self) -> Arc<AtomicU64> {
        self.heartbeat.clone()
    }

    pub fn stop(&self) {
        self.running.store(false, Ordering::Relaxed);
    }
}

impl Drop for MxlDataInput {
    fn drop(&mut self) {
        self.running.store(false, Ordering::Relaxed);
    }
}

/// Aux-Eingang „Zeitcode“ für Empfänger-Nodes (Viewer, Multiviewer): hält den zuletzt gelesenen Zeitcode (ST 12-2, ATC_LTC) des
/// verbundenen Daten-Flows. Ein Grain ohne Zeitcodepaket lässt den Wert stehen und zählt als „kein Zeitcode“, damit die Anzeige
/// einen ausgefallenen Zeitcode nicht als gültig weiterzeigt (`stale`).
#[derive(Default)]
pub struct TimecodeInput {
    state: Arc<Mutex<TcState>>,
    input: Mutex<Option<MxlDataInput>>,
    flow_id: Mutex<String>,
}

#[derive(Default)]
struct TcState {
    last: Option<crate::anc::AtcInfo>,
    /// Grains in Folge ohne Zeitcodepaket.
    missing: u32,
    /// Letzte Grains nach Grain-Index (für die bildgenaue Zuordnung im Mischer), `None` = Grain ohne Zeitcode.
    history: std::collections::VecDeque<(u64, Option<crate::anc::AtcInfo>)>,
    manual_index: u64,
}

impl TimecodeInput {
    pub fn new() -> Self {
        Self::default()
    }

    pub fn connect(&self, context: Arc<MxlContext>, flow_id: &str) -> Result<(), String> {
        self.disconnect();
        let state = self.state.clone();
        let input = MxlDataInput::new_indexed(context, flow_id, move |index, grain| Self::feed_at(&state, Some(index), grain))?;
        *self.input.lock().expect("lock poisoned") = Some(input);
        *self.flow_id.lock().expect("lock poisoned") = flow_id.to_string();
        Ok(())
    }

    fn feed_at(state: &Mutex<TcState>, index: Option<u64>, grain: &[u8]) {
        let mut s = state.lock().expect("lock poisoned");
        let parsed = crate::anc::parse_atc_grain(grain);
        let index = index.unwrap_or_else(|| {
            s.manual_index += 1;
            s.manual_index
        });
        s.history.push_back((index, parsed.clone()));
        while s.history.len() > 64 {
            s.history.pop_front();
        }
        match parsed {
            Some(a) => {
                s.last = Some(a);
                s.missing = 0;
            }
            None => s.missing = s.missing.saturating_add(1),
        }
    }

    /// Zeitcode des Grains mit genau diesem Index (aus den letzten 64); `None`, wenn nicht (mehr) bekannt oder ohne Zeitcode.
    pub fn at_index(&self, index: u64) -> Option<crate::anc::AtcInfo> {
        self.state.lock().expect("lock poisoned").history.iter().rev().find(|(i, _)| *i == index).and_then(|(_, a)| a.clone())
    }

    /// Einen Grain von Hand einspeisen (Tests, Wiedergabe ohne MXL).
    pub fn feed_grain(&self, grain: &[u8]) {
        Self::feed_at(&self.state, None, grain);
    }

    pub fn disconnect(&self) {
        *self.input.lock().expect("lock poisoned") = None;
        self.flow_id.lock().expect("lock poisoned").clear();
        *self.state.lock().expect("lock poisoned") = TcState::default();
    }

    /// Anzeige des aktuellen Zeitcodes (`HH:MM:SS:FF`, bei Drop-Frame `;`); leer, wenn keiner anliegt oder er seit mehr als
    /// 10 Bildern fehlt. Ein als ungültig markierter Zeitcode trägt ein „?“ am Ende.
    pub fn display(&self) -> String {
        let s = self.state.lock().expect("lock poisoned");
        match &s.last {
            Some(a) if s.missing <= 10 => format!("{}{}", a.timecode.display(), if a.valid { "" } else { " ?" }),
            _ => String::new(),
        }
    }

    /// Medienzeit des aktuellen Zeitcodes in Millisekunden (Stunden:Minuten:Sekunden plus Bild/Bildrate), `None`, wenn keiner anliegt
    /// oder er fehlt (wie [`Self::display`]). Zeitcode-Basis ist die Bildrate des Flows (`rate_num/rate_den`); Drop-Frame-Zeitcode
    /// wird als Zählung ohne Auslassung gelesen — die Abweichung (0,1 %) spielt für Untertitel keine Rolle.
    pub fn media_ms(&self, rate_num: u32, rate_den: u32) -> Option<u64> {
        let s = self.state.lock().expect("lock poisoned");
        let a = s.last.as_ref().filter(|_| s.missing <= 10)?;
        let t = &a.timecode;
        let secs = t.hours as u64 * 3600 + t.minutes as u64 * 60 + t.seconds as u64;
        // über 30 Bilder/s zählt der Zeitcode Bildpaare; das Halbbild-Bit trägt die zweite Hälfte
        let nominal = (rate_num as f64 / rate_den.max(1) as f64).round() as u64;
        let (frames, per_sec) = if nominal > 30 { (t.frames as u64 * 2 + t.field as u64, nominal) } else { (t.frames as u64, nominal.max(1)) };
        Some(secs * 1000 + frames * 1000 / per_sec)
    }

    /// Letzter gelesener Zeitcode samt Gültigkeit; `None`, wenn keiner anliegt oder er seit mehr als 10 Bildern fehlt.
    pub fn latest(&self) -> Option<crate::anc::AtcInfo> {
        let s = self.state.lock().expect("lock poisoned");
        s.last.clone().filter(|_| s.missing <= 10)
    }

    pub fn connected_flow_id(&self) -> String {
        self.flow_id.lock().expect("lock poisoned").clone()
    }

    pub fn flowed(&self) -> bool {
        self.input.lock().expect("lock poisoned").as_ref().is_some_and(|i| i.flowed_handle().load(Ordering::Relaxed))
    }
}

/// Aux-Eingang „Untertitel“ für Empfänger-Nodes (Viewer, Multiviewer): hält den aktuell anzuzeigenden Text des verbundenen
/// Text-Stroms (`anc::text_packet`). Ein Grain ohne Text-Paket löscht ihn. Verbinden/Trennen ist billig (nur ein Lese-Thread).
#[derive(Default)]
pub struct SubtitleInput {
    state: Arc<Mutex<(u16, String)>>,
    input: Mutex<Option<MxlDataInput>>,
    flow_id: Mutex<String>,
}

impl SubtitleInput {
    pub fn new() -> Self {
        Self::default()
    }

    /// Verbindet mit dem Daten-Flow `flow_id` (ersetzt eine bestehende Verbindung).
    pub fn connect(&self, context: Arc<MxlContext>, flow_id: &str) -> Result<(), String> {
        self.disconnect();
        let state = self.state.clone();
        // Hängt der Eingang am CEA-608-Strom (CDP) statt am Text-Strom, wird der Untertitel daraus gelesen.
        let cea = Mutex::new(crate::cea608::Cea608Decoder::new());
        let input = MxlDataInput::new(context, flow_id, move |grain| {
            let mut s = state.lock().expect("lock poisoned");
            if let Some((seq, text)) = crate::anc::parse_text_grain(grain) {
                *s = (seq, text);
                return;
            }
            let cdps: Vec<_> = crate::anc::parse_mxl_grain(grain).unwrap_or_default().into_iter().filter(|p| p.did == 0x61 && p.sdid == 0x01).collect();
            if cdps.is_empty() {
                s.1.clear();
            } else {
                let mut cea = cea.lock().expect("lock poisoned");
                for p in &cdps {
                    cea.feed_cdp(&p.udw);
                }
                s.1 = cea.text();
            }
        })?;
        *self.input.lock().expect("lock poisoned") = Some(input);
        *self.flow_id.lock().expect("lock poisoned") = flow_id.to_string();
        Ok(())
    }

    pub fn disconnect(&self) {
        *self.input.lock().expect("lock poisoned") = None;
        self.flow_id.lock().expect("lock poisoned").clear();
        self.state.lock().expect("lock poisoned").1.clear();
    }

    /// Aktueller Text (leer = nichts anzeigen).
    pub fn text(&self) -> String {
        self.state.lock().expect("lock poisoned").1.clone()
    }

    pub fn connected_flow_id(&self) -> String {
        self.flow_id.lock().expect("lock poisoned").clone()
    }

    /// Hat der verbundene Flow Grains geliefert?
    pub fn flowed(&self) -> bool {
        self.input.lock().expect("lock poisoned").as_ref().is_some_and(|i| i.flowed_handle().load(Ordering::Relaxed))
    }

    /// Zustand für die Node-Diagnose (`omp_node_sdk::diag`, gleiche Form wie `diag::snapshot`): ein Glied „Untertitel-Eingang“, das
    /// Playing zeigt, wenn Grains des verbundenen Flows ankommen; solange nichts verbunden ist, bleibt der Zustand leer
    /// (ein unbenutzter optionaler Eingang ist kein Fehler und löst keinen Diagnose-Hinweis aus).
    pub fn diag_snapshot(&self) -> serde_json::Value {
        let flow = self.connected_flow_id();
        let (state, text) = if flow.is_empty() {
            ("", String::new())
        } else if self.flowed() {
            ("Playing", self.text())
        } else {
            ("Ready", String::new())
        };
        serde_json::json!({
            "state": state,
            "clock": false,
            "elements": [{
                "name": "Untertitel-Eingang",
                "factory": if flow.is_empty() { "kein Flow".to_string() } else { format!("mxl-data {}", &flow[..flow.len().min(8)]) },
                "state": state,
                "parent": null,
                "pads": [],
                "text": text,
            }],
        })
    }
}
