//! omp-video-mixer-me: erster §13.1-Referenzknoten (`UMSETZUNG.md` C10) —
//! ein M/E-Bank-Prozess mit Crosspoint (Program-/Preset-Bus, Take/Cut/
//! AutoTrans), einem DVE-Kanal und einem Keyer als `NcWorker`-Members
//! desselben `NcBlock` (§11.1/§13.1-Methodik), nicht als separate
//! MXL-verkettete Nodes. Baut auf `omp-switcher`s (C7) IS-04-Discovery-
//! Muster auf, erweitert um Sender→Device→Node-Auflösung fürs
//! Tally-Event.
//!
//! **Deskriptor-Namensraum:** Das v0-Descriptor-Schema
//! (`docs/descriptor-v0.schema.json`) kennt keine `NcBlock`/`NcWorker`-
//! Verschachtelung (nur eine flache Parameter-/Methodenliste je Node,
//! siehe `omp-node-sdk/src/descriptor.rs`) — die drei `NcWorker` aus der
//! §13.1-Skizze (`Crosspoint`, `DveChannel`, `Keyer`) werden deshalb per
//! Namenskonvention `<worker>.<name>` abgebildet (`crosspoint.select`,
//! `dve.setBox`, `keyer.setEnabled`, …), keine Protokollerweiterung.
//! `StillStore` (§13.1) ist nicht Teil dieses Minimalausbaus (C10-Text:
//! „hier nur so viel, dass Take/Cut/AutoTrans/… vorführbar sind").
//!
//! **MS-05-02 gegen Standardklassen geprüft (`UMSETZUNG.md` §0 Punkt 6,
//! 2026-07-11 recherchiert):** Der MS-05-02-Kernstandard definiert nur
//! das Metamodell (`NcObject`/`NcBlock`/`NcWorker`/`NcManager` + Methoden-
//! /Property-Framework), keine konkreten Domänenklassen; das dafür
//! vorgesehene Folgedokument MS-05-03 „Control Block Specs" ist Stand
//! Juli 2026 „Work In Progress" ohne veröffentlichte Crosspoint-/DVE-/
//! Keyer-Blockspecs. Eigene Klassen für `Crosspoint`/`DveChannel`/`Keyer`
//! sind damit nach §11.1 Punkt 3 („Custom-Klassen nur für das
//! domänen-Eigene") korrekt, kein Standard wird dupliziert.

mod freeze;
mod monitor;
mod pip;
#[cfg(test)]
mod load_test;
#[cfg(test)]
mod pip_live_test;
mod keymerge;
mod pipeline;
mod pipstate;
mod tc;
#[cfg(test)]
mod tc_probe;
mod uibundle;

use std::collections::HashMap;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use omp_node_sdk::is04;
use omp_node_sdk::is04::{RegistryClient, Sender, TRANSPORT_MXL};
use omp_node_sdk::node::FlowSpec;
use omp_node_sdk::{
    Descriptor, InvokeError, LatencyInfo, LatencyRange, MethodArg, MethodSpec, NodeConfig,
    ParamSpec, ParamStore, ParamType, RawResponse, SenderSpec, SetError,
};
use pip::PipPose;
use pipeline::{DEFAULT_TRANS_RATE_FRAMES, DiscoveredInput, DiscoveredKeyFill, DveBox, TransKind};
use pipstate::{LevelPips, PipEntry, PipPreset};
use serde_json::Value;

/// Optionale Box aus flachen Methoden-Argumenten `<prefix>X/Y/Width/Height` (alle vier oder keins) — Altformat von
/// `pip.savePreset`; die Szenen-Logik selbst steht in `pipstate.rs`.
fn opt_box_args(args: &serde_json::Map<String, Value>, prefix: &str) -> Option<PipPose> {
    let num = |suffix: &str| args.get(&format!("{prefix}{suffix}")).and_then(Value::as_f64).map(|v| v as i32);
    Some(PipPose::from_box(&DveBox { x: num("X")?, y: num("Y")?, width: num("Width")?, height: num("Height")? }))
}

/// Slot-Argument (0-basiert); fehlt es, gilt Slot 0 (alte Aufrufer kennen keine Slots).
fn slot_arg(args: &serde_json::Map<String, Value>) -> Option<usize> {
    args.get("slot").and_then(Value::as_f64).filter(|v| v.is_finite() && *v >= 0.0).map(|v| v as usize)
}

/// Kapitel 15 Teil 3 (Rest 2, docs/END-GOAL-FEATURES.md §15.3b/§15.4):
/// identisch zu `omp-switcher::GROUPHINT_TAG`/`omp-multiviewer`, bewusst
/// dupliziert (jeder Node ein eigenständiges Binary, s. dortige Doku).
const GROUPHINT_TAG: &str = "urn:x-nmos:tag:grouphint/v1.0";

/// Ein `MixerStore`-Feld je M/E-Ebene (Nutzerwunsch 2026-08-14: "dynamische
/// Anzahl an Mischerebenen... jede mit eigenem Output") — Länge =
/// `level_count`, Index = 0-basierter Ebenen-Index (`level_name`/
/// `parse_level` rechnen dagegen mit 1-basierten Namen `level1.…`,
/// `level2.…`). Länge 1 entspricht exakt dem Vor-Ebenen-Verhalten (Feld
/// enthält dann genau einen Eintrag, `descriptor()`/`get()`/`invoke()`
/// nutzen dafür weiterhin den unpräfigierten Namen).
type PerLevel<T> = Vec<Arc<Mutex<T>>>;

/// So lange nach der letzten Meldung der Automation gilt das Programm noch als von ihr gehalten (so lange läuft auch deren Schranke).
const PROGRAM_GUARD: std::time::Duration = std::time::Duration::from_secs(15);

struct MixerStore {
    /// Abweichende Tastaturbelegung der Bedienoberfläche als JSON-Objekt Aktion → Tastencode (leer = Standard).
    key_map: Mutex<String>,
    /// Mixer-Auflösung (`OMP_WIDTH`/`OMP_HEIGHT`) für den Formatvergleich
    /// der Eingänge in `level_get` ("crosspoint.inputs").
    width: u32,
    height: u32,
    /// Geteilter Quellen-Pool (Nutzerwunsch 2026-08-14: "teilen sich
    /// denselben Quellen-Pool") — EIN Eintrag für alle Ebenen, nicht
    /// `PerLevel`. Enthält seit dem Nachtrag 2026-08-14 ("Mastereben
    /// braucht feste Buttons für die Ausgänge der anderen Ebenen, wie bei
    /// einem Hardware-Bildmischer mit mehreren M/E-Bänken") AUCH die
    /// eigenen PGM-Ausgänge dieses Nodes — `discover()` schließt sie
    /// nicht mehr aus. Nur die Selbstreferenz EINER Ebene auf sich selbst
    /// bleibt gesperrt, gefiltert beim Lesen in `level_get`s
    /// "crosspoint.inputs"-Zweig per `sender_ids[level]`, s. dort.
    inputs: Arc<Mutex<Vec<DiscoveredInput>>>,
    /// Eigene NMOS-Sender-IDs, ein Eintrag je Ebene (Index = Ebene,
    /// gleiche Reihenfolge wie bei der Registrierung in `main()`) — nur
    /// für die Selbstausschluss-Filterung in `level_get` gebraucht, s.
    /// `inputs`-Doku oben.
    sender_ids: Vec<String>,
    program: PerLevel<Option<String>>,
    preset: PerLevel<Option<String>>,
    /// Das Programm gehört einer Automation, die es unter einer Schranke hält (`crosspoint.holdProgram`): zuletzt gemeldet. Solange
    /// das gilt, stehen PGM und PST nicht im gesicherten Zustand — ein älterer Stand brächte sonst nach einem Neustart eine
    /// Quelle auf Sendung, die inzwischen gesperrt sein kann.
    program_guard: PerLevel<Option<std::time::Instant>>,
    keyer_enabled: PerLevel<bool>,
    /// Geteilt wie `inputs` — dieselben Fill+Key-Kandidaten stehen jeder
    /// Ebene zur Auswahl.
    keyfill_inputs: Arc<Mutex<Vec<DiscoveredKeyFill>>>,
    keyer_source: PerLevel<Option<String>>,
    /// Gewählte Keyer-Quelle als Name (Basis-Label): überlebt den Neustart der Grafik (neue Sender-ID) und des Mischers.
    keyer_label: PerLevel<Option<String>>,
    /// PIP-Layer (Nutzerwunsch 2026-07-22, s. `pipeline.rs`-Moduldoku
    /// "PIP als eigenständiger Layer") — gleiches Muster wie
    /// `keyer_enabled`/`keyer_source`.
    /// Kapitel 87: Zustand aller PIP-Slots je Ebene (Quelle, Pose, z, Fokus), s. `pipstate.rs`.
    pip: PerLevel<LevelPips>,
    /// Vorschau-URL des PGM-Monitors je Ebene (Kapitel 87, `monitor.rs`); leer, wenn abgeschaltet.
    pgm_preview_urls: Vec<String>,
    /// Kuratierte Kreuzschiene (Nutzerwunsch 2026-07-22): welche
    /// entdeckten Quellen der Operator sich per "+" als dauerhafte PGM/
    /// PST-Tasten angelegt hat — bewusst getrennt von `inputs` (dem
    /// vollen Discovery-Satz, weiterhin die Grundlage für "+"s
    /// Auswahlliste). Reine Buchführung, keine Pipeline-Wirkung:
    /// `crosspoint.select`/`take` funktionieren unverändert mit jeder
    /// entdeckten `senderId`, unabhängig vom Pin-Status. Je Ebene
    /// unabhängig (Nutzerwunsch 2026-08-14: "jede wählt unabhängig
    /// PGM/PST/Keyer/PIP").
    pinned: PerLevel<Vec<String>>,
    /// Zuletzt gesehenes Label je angehefteter Sender-ID (alle Ebenen) — wird mitgesichert, damit die Pins auch nach einem
    /// Neustart des ganzen Workflows (alle Quellen mit neuen IDs) ihren Quellen folgen (`repin_by_label`).
    pin_labels: Arc<Mutex<HashMap<String, String>>>,
    /// Vom Bediener vergebene Quellennamen (`source.rename`), Schlüssel ist das Original-Label der Quelle (übersteht
    /// Neustarts mit neuer Sender-ID). Nur Anzeige (`alias` in `crosspoint.inputs`); `label` bleibt unverändert, weil
    /// Automationen daran Quellen erkennen.
    source_names: Mutex<HashMap<String, String>>,
    /// `crosspoint.transRate` (Bug 4, vormals ausgegraut — s.
    /// `ui/bundle.js`-Moduldoku "K3-Teil-2"): Rampendauer für
    /// `crosspoint.autoTrans`, in Frames @25fps (6/12/25/50, s.
    /// `ui/bundle.js::RATES`). Nur Buchführung fürs `get()`, die
    /// eigentliche Umrechnung/Anwendung läuft über
    /// `pipeline::PipelineHandle::set_trans_rate`.
    trans_rate: PerLevel<i32>,
    /// `crosspoint.swapOnTransition`: PGM/PST nach CUT/AUTO/T-Bar tauschen
    /// (Buchführung fürs `get()`, Wirkung in `pipeline.rs`).
    swap_on_transition: PerLevel<bool>,
    /// `crosspoint.nextTransition`: Bitmaske der gemeinsam mit CUT/AUTO/T-Bar umgeschalteten Ebenen (1 BKGD, 2 KEY 1, 4 DSK).
    next_transition: PerLevel<u8>,
    /// `crosspoint.transType` (`TransKind::name`), Buchführung fürs `get()`.
    trans_kind: PerLevel<TransKind>,
    /// Manueller T-Bar (`docs/END-GOAL-FEATURES.md` §3.4 Teil 2,
    /// Nutzerauftrag 2026-09-04): Live-Position 0..1, aktualisiert über
    /// `pipeline::Event::TransitionPositionChanged` (s. `handle_events`)
    /// — reiner Readback für ein neu ladendes/verbindendes UI, s.
    /// `pipeline.rs`-Doku zur Ruheposition.
    transition_position: PerLevel<f64>,
    /// PIP-Presets (Nutzerauftrag 2026-09-04, s. `PipPreset`-Doku) —
    /// je Ebene unabhängig, gleiches Muster wie `pinned`.
    pip_presets: PerLevel<Vec<PipPreset>>,
    /// Aktuell aktiviertes PIP-Preset dieser Ebene (`None` = PIP aus oder
    /// zuletzt per Low-Level-Methode statt per Preset gesetzt) — nur für
    /// die UI-Anzeige, welcher "Mixer"-Button gerade leuchten soll.
    active_pip_preset: PerLevel<Option<String>>,
    /// NMOS-Registry (für Szenen mit Grafik: der Mischer findet den Grafik-Knoten über seinen Namen).
    registry_url: String,
    pipeline: pipeline::PipelineHandle,
    /// Freezes (Standbilder des PGM, wie Quellen aufrufbar), s. `freeze.rs`.
    freezes: Arc<freeze::Freezes>,
    /// AMWA BCP-008-01 (NMOS Receiver Status Monitoring, `docs/
    /// decisions.md` BCP-008-Nachtrag) — informell wie bei `omp-srt-
    /// gateway`: die Crosspoint-Eingänge sind fremde NMOS-Sender, keine
    /// eigenen Receiver dieses Nodes, also kein echter Touchpoint.
    /// EIN aggregierter Monitor für den gesamten Mixer (nicht je
    /// M/E-Ebene) — `connectionStatus` spiegelt direkt `pipeline.rs`s
    /// `missing_input_ids()` (genau das Signal, das Bug 2/Nachtrag 206
    /// sofort sichtbar gemacht hätte). Bewusst top-level statt
    /// `level_name`-präfigiert, gleiche Einordnung wie `setOutputDelay`.
    monitor: Arc<omp_node_sdk::Monitor>,
}

/// Anzahl M/E-Ebenen dieses `MixerStore` — jedes `PerLevel`-Feld hat
/// dieselbe Länge, `program` ist als Referenz beliebig.
fn level_count(store: &MixerStore) -> usize {
    store.program.len()
}

/// Param-/Methodenname für Ebene `level` (0-basiert): unpräfigiert bei
/// genau einer Ebene (Rückwärtskompatibilität — bestehende Presets/UI-
/// Aufrufe bleiben gültig), sonst `level<N>.`-präfigiert (1-basiert in
/// der öffentlichen Benennung, "level1" = erste Ebene).
fn level_name(level_count: usize, level: usize, base: &str) -> String {
    if level_count <= 1 {
        base.to_string()
    } else {
        format!("level{}.{base}", level + 1)
    }
}

/// Kehrrichtung zu `level_name`: zerlegt einen ankommenden Param-/
/// Methodennamen in (Ebenen-Index, Basisname). Bei `level_count <= 1`
/// wird `name` unverändert als Ebene 0 interpretiert (kein Präfix
/// erwartet). Liefert `None` bei einem unbekannten/außerhalb des
/// gültigen Bereichs liegenden Ebenen-Präfix, statt zu raten.
fn parse_level<'a>(name: &'a str, level_count: usize) -> Option<(usize, &'a str)> {
    if level_count <= 1 {
        return Some((0, name));
    }
    let rest = name.strip_prefix("level")?;
    let dot = rest.find('.')?;
    let level: usize = rest[..dot].parse().ok()?;
    if level == 0 || level > level_count {
        return None;
    }
    Some((level - 1, &rest[dot + 1..]))
}

/// Prüft eine Tastaturbelegung: flaches Objekt, höchstens 100 kurze Einträge. `{}` bedeutet Standardbelegung.
fn parse_key_map(json: &str) -> Option<String> {
    if json.trim().is_empty() {
        return Some(String::new());
    }
    let map: std::collections::BTreeMap<String, String> = serde_json::from_str(json).ok()?;
    let short = |s: &String| s.len() <= 32 && s.chars().all(|c| c.is_ascii_alphanumeric() || c == '.');
    (map.len() <= 100 && map.iter().all(|(k, v)| short(k) && short(v))).then(|| if map.is_empty() { String::new() } else { serde_json::json!(map).to_string() })
}

fn json_number(args: &serde_json::Map<String, Value>, name: &str) -> Result<i32, InvokeError> {
    args.get(name)
        .and_then(Value::as_f64)
        .map(|v| v as i32)
        .ok_or(InvokeError::Unknown)
}

impl ParamStore for MixerStore {
    fn descriptor(&self) -> Descriptor {
        Descriptor {
            // D8 Teil 1 (UMSETZUNG.md, ARCHITECTURE.md §15.1 Punkt 1/4): live
            // per Kopf-Index/Wallclock-Skew-Verfahren gemessen (5 Samples
            // eines echten Testworkflows, `docs/decisions.md` Nachtrag zu D8
            // Teil 1). Anders als `omp-scaler` reicht der Mixer den MXL-
            // Origin-Index NICHT durch (Compositing kombiniert mehrere
            // Eingänge zu einem Ausgangs-Grain — nach Definition ein neuer
            // Ursprung, ARCHITECTURE.md §15.1 Punkt 4 letzter Absatz) —
            // gemessen wurde deshalb die eigene Kopfindex-Distanz zur
            // Wallclock, nicht die kumulierte Latenz gegenüber dem
            // Scaler-Eingang. Beobachtete Streuung 0-2 Grains (Queue-/
            // Compositor-Jitter, s. `docs/decisions.md` Nachtrag 63).
            // supportsDelayCompensation: true seit D8 Teil 3 (ARCHITECTURE.md
            // §15.1 Punkt 3) — `setOutputDelay(frames)` unten real
            // implementiert. Der Mixer setzt beim Compositing zwar einen
            // NEUEN Ursprung (s. o.), §15.1 Punkt 4 letzter Absatz definiert
            // "Ausgangs-Grain(N) = Eingangs-Grain(N) + D" für diesen Fall
            // gegenüber der Wallclock statt eines durchgereichten Origin-
            // Index — genau das rechnet `omp-mediaio::mxl::write_loop`s
            // Freilauf-Zähler-Zweig um.
            latency: Some(LatencyInfo {
                video: Some(LatencyRange { min_latency_frames: 0, max_latency_frames: 2 }),
                audio: None,
                data: None,
                supports_delay_compensation: true,
            }),
            parameters: (0..level_count(self))
                .flat_map(|level| level_param_specs(level_count(self), level))
                // Make-before-break (Host-Wartung): true, solange angekündigte Quellenwechsel noch laufen.
                .chain(std::iter::once(ParamSpec {
                    name: "handoverPending".to_string(),
                    kind: ParamType::Boolean,
                    unit: None,
                    range: None,
                    readonly: true,
                }))
                .chain(std::iter::once(ParamSpec {
                    name: "programDelayMs".to_string(),
                    kind: ParamType::Number,
                    unit: Some("ms".to_string()),
                    range: None,
                    readonly: true,
                }))
                .chain(["inputLatencyMs", "inputDelays", "takePending", "inputLatencyManaged", "inputOverrunMs"].into_iter().map(|n| ParamSpec {
                    name: n.to_string(),
                    kind: match n {
                        "inputLatencyMs" | "inputOverrunMs" => ParamType::Number,
                        "takePending" | "inputLatencyManaged" => ParamType::Boolean,
                        _ => ParamType::String,
                    },
                    unit: (n == "inputLatencyMs").then(|| "ms".to_string()),
                    range: None,
                    readonly: true,
                }))
                .chain(std::iter::once(ParamSpec {
                    name: "takeAtLog".to_string(),
                    kind: ParamType::String,
                    unit: None,
                    range: None,
                    readonly: true,
                }))
                .chain(std::iter::once(ParamSpec {
                    name: "keyMap".to_string(),
                    kind: ParamType::String,
                    unit: None,
                    range: None,
                    readonly: true,
                }))
                .chain(std::iter::once(ParamSpec {
                    name: "freeze.list".to_string(),
                    kind: ParamType::String,
                    unit: None,
                    range: None,
                    readonly: true,
                }))
                .chain(self.monitor.param_specs("monitor"))
                .collect(),
            methods: (0..level_count(self))
                .flat_map(|level| level_method_specs(level_count(self), level))
                // D8 Teil 3 (ARCHITECTURE.md §15.1 Punkt 3): vom
                // Orchestrator beim Start aufgerufen — bewusst NICHT
                // Ebenen-präfigiert (der Orchestrator ruft den festen
                // Namen `"setOutputDelay"` fest verdrahtet auf, s.
                // `orchestrator/internal/workflows/delayassignment.go`),
                // wirkt bei mehreren Ebenen nur auf Ebene 1 — Delay-
                // Kompensation je einzelner Ebene ist eine spätere
                // Erweiterung (Orchestrator müsste dafür Ebenen kennen).
                .chain(std::iter::once(MethodSpec {
                    name: "setOutputDelay".to_string(),
                    args: vec![MethodArg {
                        name: "frames".to_string(),
                        kind: ParamType::Number,
                    }],
                }))
                .chain([
                    MethodSpec {
                        name: "setKeyMap".to_string(),
                        args: vec![MethodArg { name: "json".to_string(), kind: ParamType::String }],
                    },
                    MethodSpec {
                        name: "setInputLatency".to_string(),
                        args: vec![
                            MethodArg { name: "ms".to_string(), kind: ParamType::Number },
                            MethodArg { name: "fixed".to_string(), kind: ParamType::Boolean },
                            MethodArg { name: "managed".to_string(), kind: ParamType::Boolean },
                        ],
                    },
                    MethodSpec {
                        name: "source.rename".to_string(),
                        args: vec![
                            MethodArg { name: "senderId".to_string(), kind: ParamType::String },
                            MethodArg { name: "name".to_string(), kind: ParamType::String },
                        ],
                    },
                    MethodSpec {
                        name: "freeze.delete".to_string(),
                        args: vec![MethodArg { name: "id".to_string(), kind: ParamType::String }],
                    },
                    MethodSpec {
                        name: "freeze.rename".to_string(),
                        args: vec![
                            MethodArg { name: "id".to_string(), kind: ParamType::String },
                            MethodArg { name: "name".to_string(), kind: ParamType::String },
                        ],
                    },
                ])
                .chain(self.monitor.method_specs("monitor"))
                .collect(),
        }
    }

    fn get(&self, name: &str) -> Option<Value> {
        if name == "handoverPending" {
            return Some(serde_json::json!(self.pipeline.handover_pending()));
        }
        if name == "programDelayMs" {
            return Some(serde_json::json!(crate::pipeline::program_delay_ms()));
        }
        if name == "inputLatencyMs" {
            return Some(serde_json::json!(crate::pipeline::input_latency_ms()));
        }
        if name == "inputLatencyManaged" {
            return Some(serde_json::json!(crate::pipeline::latency_managed()));
        }
        if name == "inputOverrunMs" {
            return Some(serde_json::json!(crate::pipeline::input_overrun_ms()));
        }
        if name == "inputDelays" {
            return Some(serde_json::json!(crate::pipeline::input_delays_json()));
        }
        // Ein geplanter Wechsel wartet auf das erste Bild seiner Quelle.
        if name == "takePending" {
            return Some(serde_json::json!(crate::pipeline::take_pending()));
        }
        if name == "takeAtLog" {
            return Some(serde_json::json!(crate::pipeline::take_at_log_json()));
        }
        if name == "keyMap" {
            return Some(serde_json::json!(self.key_map.lock().expect("lock poisoned").clone()));
        }
        if name == "freeze.list" {
            return Some(self.freezes.list_json());
        }
        level_get(self, name).or_else(|| self.monitor.get("monitor", name, None, Vec::new))
    }

    fn set(&self, name: &str, value: Value) -> Result<(), SetError> {
        match self.monitor.set("monitor", name, &value) {
            Some(true) => Ok(()),
            Some(false) => Err(SetError::Unknown),
            None => Err(SetError::ReadOnly),
        }
    }

    fn invoke(&self, name: &str, args: &serde_json::Map<String, Value>) -> Result<(), InvokeError> {
        if self.monitor.invoke("monitor", name) {
            return Ok(());
        }
        if name == "setKeyMap" {
            let json = args.get("json").and_then(Value::as_str).ok_or(InvokeError::Unknown)?;
            *self.key_map.lock().expect("lock poisoned") = parse_key_map(json).ok_or(InvokeError::Unknown)?;
            return Ok(());
        }
        level_invoke(self, name, args)
    }

    fn extra_route(&self, method: &str, path: &str, body: &[u8]) -> Option<RawResponse> {
        if method == "GET" && path == "/state" {
            let payload = serde_json::to_vec(&serde_json::json!({ "state": self.capture_state() }))
                .unwrap_or_default();
            return Some(RawResponse { status: 200, content_type: "application/json", body: payload });
        }
        if method == "POST" && path == "/state" {
            let parsed: Result<Value, _> = serde_json::from_slice(body);
            let state = match parsed {
                Ok(v) => v.get("state").cloned().unwrap_or(Value::Null),
                Err(_) => {
                    return Some(RawResponse {
                        status: 400,
                        content_type: "application/json",
                        body: br#"{"error":"invalid JSON body"}"#.to_vec(),
                    });
                }
            };
            self.restore_state(&state);
            return Some(RawResponse { status: 200, content_type: "application/json", body: br#"{"ok":true}"#.to_vec() });
        }
        // POST /handover {"replacements":[{"old":"<senderId>","new":"<senderId>"}]}: ein Quell-Umzug (Host-Wartung)
        // ersetzt Sender `old` durch `new`. Der Mischer hält `new` warm und übernimmt Programm/Preset von `old`,
        // sobald `new` Bilder liefert — erst danach verschwindet `old`. Fortschritt: Parameter `handoverPending`.
        if method == "POST" && path == "/handover" {
            let pairs: Vec<(String, String)> = serde_json::from_slice::<Value>(body)
                .ok()
                .and_then(|v| v.get("replacements").and_then(Value::as_array).cloned())
                .unwrap_or_default()
                .iter()
                .filter_map(|r| Some((r.get("old")?.as_str()?.to_string(), r.get("new")?.as_str()?.to_string())))
                .collect();
            self.pipeline.replace_inputs(pairs);
            return Some(RawResponse { status: 200, content_type: "application/json", body: br#"{"ok":true}"#.to_vec() });
        }
        uibundle::route(method, path)
    }
}

/// Param-Deklarationen EINER M/E-Ebene, mit `level_name` auf diese Ebene
/// präfigiert — `descriptor()` ruft das `level_count`-mal auf (einmal je
/// Ebene) und hängt die Ergebnisse aneinander.
fn level_param_specs(level_count: usize, level: usize) -> Vec<ParamSpec> {
    let n = |base: &str| level_name(level_count, level, base);
    vec![
        // Wie bei omp-switcher (C7): "inputs" ist ein JSON-Array,
        // das v0-Schema kennt keinen Array-Typ — der Wert wird
        // trotzdem als solcher geliefert, gelesen vom eigenen
        // UI-Bundle (uibundle.rs), nicht vom generischen B6-Panel.
        ParamSpec {
            name: n("crosspoint.inputs"),
            kind: ParamType::String,
            unit: None,
            range: None,
            readonly: true,
        },
        ParamSpec {
            name: n("crosspoint.programInput"),
            kind: ParamType::String,
            unit: None,
            range: None,
            readonly: true,
        },
        ParamSpec {
            name: n("crosspoint.presetInput"),
            kind: ParamType::String,
            unit: None,
            range: None,
            readonly: true,
        },
        // JSON-Objekt {x,y,width,height}, gleiche Array-/Objekt-
        // Ausnahme wie "crosspoint.inputs".
        ParamSpec {
            name: n("dve.box"),
            kind: ParamType::String,
            unit: None,
            range: None,
            readonly: true,
        },
        ParamSpec {
            name: n("keyer.enabled"),
            kind: ParamType::Boolean,
            unit: None,
            range: None,
            readonly: true,
        },
        // Fill+Key-Senderpaare (`omp-ograf` o. Ä., s.
        // `pipeline::DiscoveredKeyFill`-Doku) — JSON-Array, gleiche
        // Array-Ausnahme wie "crosspoint.inputs".
        ParamSpec {
            name: n("keyer.inputs"),
            kind: ParamType::String,
            unit: None,
            range: None,
            readonly: true,
        },
        ParamSpec {
            name: n("keyer.source"),
            kind: ParamType::String,
            unit: None,
            range: None,
            readonly: true,
        },
        ParamSpec {
            name: n("pip.enabled"),
            kind: ParamType::Boolean,
            unit: None,
            range: None,
            readonly: true,
        },
        ParamSpec {
            name: n("pip.source"),
            kind: ParamType::String,
            unit: None,
            range: None,
            readonly: true,
        },
        // Kuratierte Kreuzschiene (Nutzerwunsch 2026-07-22): vom
        // Operator per "+" angepinnte `senderId`s — JSON-Array,
        // gleiche Array-Ausnahme wie "crosspoint.inputs".
        // Bug 4 (vormals "K3-Teil-2", s. `ui/bundle.js`-Moduldoku):
        // aktuelle Rampendauer für `crosspoint.autoTrans`, in
        // Frames @25fps — Mutation über die Methode
        // `crosspoint.setTransRate` unten, gleiche Konvention wie
        // die übrigen `readonly:true`-Parameter hier (s.
        // Modul-Doku zu MS-05-02/eigenen Klassen oben).
        ParamSpec {
            name: n("crosspoint.transRate"),
            kind: ParamType::Number,
            unit: Some("frames".to_string()),
            range: None,
            readonly: true,
        },
        ParamSpec {
            name: n("crosspoint.nextTransition"),
            kind: ParamType::Number,
            unit: None,
            range: None,
            readonly: true,
        },
        ParamSpec {
            name: n("crosspoint.swapOnTransition"),
            kind: ParamType::Boolean,
            unit: None,
            range: None,
            readonly: true,
        },
        ParamSpec {
            name: n("crosspoint.transType"),
            kind: ParamType::String,
            unit: None,
            range: None,
            readonly: true,
        },
        ParamSpec {
            name: n("crosspoint.pinnedSenderIds"),
            kind: ParamType::String,
            unit: None,
            range: None,
            readonly: true,
        },
        // Manueller T-Bar (`docs/END-GOAL-FEATURES.md` §3.4 Teil 2):
        // Live-Position 0..1, s. `MixerStore::transition_position`-Doku.
        ParamSpec {
            name: n("crosspoint.transitionPosition"),
            kind: ParamType::Number,
            unit: None,
            range: None,
            readonly: true,
        },
        // PIP-Presets (Nutzerauftrag 2026-09-04, s. `PipPreset`-Doku) —
        // JSON-Array, gleiche Array-Ausnahme wie "crosspoint.inputs".
        ParamSpec {
            name: n("pip.presets"),
            kind: ParamType::String,
            unit: None,
            range: None,
            readonly: true,
        },
        ParamSpec {
            name: n("pip.activePresetId"),
            kind: ParamType::String,
            unit: None,
            range: None,
            readonly: true,
        },
        // Kapitel 87: alle PIP-Slots (JSON-Array) und der fokussierte Slot (-1 = keiner).
        ParamSpec { name: n("pip.slots"), kind: ParamType::String, unit: None, range: None, readonly: true },
        // Koordinatenraum aller PIP-Positionen: die Auflösung dieses Mischers.
        ParamSpec { name: n("pip.canvas"), kind: ParamType::String, unit: None, range: None, readonly: true },
        ParamSpec { name: n("pip.focusedSlot"), kind: ParamType::Number, unit: None, range: None, readonly: true },
        // URL des PGM-Monitor-Bildes (über den Stream-Proxy des Orchestrators abrufbar), s. `monitor.rs`.
        ParamSpec { name: n("pgmPreviewUrl"), kind: ParamType::String, unit: None, range: None, readonly: true },
    ]
}

/// Methoden-Deklarationen EINER M/E-Ebene — s. `level_param_specs`-Doku.
fn level_method_specs(level_count: usize, level: usize) -> Vec<MethodSpec> {
    let n = |base: &str| level_name(level_count, level, base);
    vec![
        MethodSpec {
            name: n("crosspoint.select"),
            args: vec![MethodArg {
                name: "senderId".to_string(),
                kind: ParamType::String,
            }],
        },
        MethodSpec {
            name: n("crosspoint.cut"),
            args: vec![],
        },
        MethodSpec {
            name: n("crosspoint.take"),
            args: vec![MethodArg {
                name: "senderId".to_string(),
                kind: ParamType::String,
            }],
        },
        MethodSpec {
            name: n("crosspoint.holdProgram"),
            args: vec![MethodArg { name: "until".to_string(), kind: ParamType::Number }, MethodArg { name: "guard".to_string(), kind: ParamType::Boolean }],
        },
        MethodSpec {
            name: n("crosspoint.autoTrans"),
            args: vec![],
        },
        MethodSpec {
            name: n("dve.setBox"),
            args: vec![
                MethodArg {
                    name: "x".to_string(),
                    kind: ParamType::Number,
                },
                MethodArg {
                    name: "y".to_string(),
                    kind: ParamType::Number,
                },
                MethodArg {
                    name: "width".to_string(),
                    kind: ParamType::Number,
                },
                MethodArg {
                    name: "height".to_string(),
                    kind: ParamType::Number,
                },
                MethodArg { name: "slot".to_string(), kind: ParamType::Number },
            ],
        },
        MethodSpec {
            name: n("dve.reset"),
            args: vec![MethodArg { name: "slot".to_string(), kind: ParamType::Number }],
        },
        MethodSpec {
            name: n("keyer.setEnabled"),
            args: vec![MethodArg {
                name: "enabled".to_string(),
                kind: ParamType::Boolean,
            }],
        },
        // Leerer String wählt die synthetische Test-Farbfläche
        // (Default) ab statt einer echten Fill+Key-Quelle, gleiche
        // Konvention wie "crosspoint.select"/"crosspoint.take".
        MethodSpec {
            name: n("keyer.setSource"),
            args: vec![MethodArg {
                name: "senderId".to_string(),
                kind: ParamType::String,
            }],
        },
        MethodSpec {
            name: n("pip.setEnabled"),
            args: vec![
                MethodArg { name: "enabled".to_string(), kind: ParamType::Boolean },
                MethodArg { name: "slot".to_string(), kind: ParamType::Number },
            ],
        },
        // Leerer String wählt Schwarz ab (kein PIP-Bild), gleiche
        // Konvention wie "keyer.setSource".
        MethodSpec {
            name: n("pip.setSource"),
            args: vec![
                MethodArg { name: "senderId".to_string(), kind: ParamType::String },
                MethodArg { name: "slot".to_string(), kind: ParamType::Number },
            ],
        },
        // Kapitel 87: Pose als JSON ({corners:[[x,y]×4]} oder {x,y,width,height}), z-Wert, Fokus.
        MethodSpec {
            name: n("pip.setPose"),
            args: vec![
                MethodArg { name: "pose".to_string(), kind: ParamType::String },
                MethodArg { name: "slot".to_string(), kind: ParamType::Number },
            ],
        },
        MethodSpec { name: n("pip.setAnimDelay"), args: vec![MethodArg { name: "ms".to_string(), kind: ParamType::Number }] },
        MethodSpec {
            name: n("pip.setZ"),
            args: vec![
                MethodArg { name: "z".to_string(), kind: ParamType::Number },
                MethodArg { name: "slot".to_string(), kind: ParamType::Number },
            ],
        },
        MethodSpec {
            name: n("pip.focus"),
            args: vec![
                MethodArg { name: "slot".to_string(), kind: ParamType::Number },
                MethodArg { name: "ms".to_string(), kind: ParamType::Number },
            ],
        },
        MethodSpec {
            name: n("pip.toggleFocus"),
            args: vec![
                MethodArg { name: "slot".to_string(), kind: ParamType::Number },
                MethodArg { name: "ms".to_string(), kind: ParamType::Number },
            ],
        },
        MethodSpec { name: n("pip.unfocus"), args: vec![MethodArg { name: "ms".to_string(), kind: ParamType::Number }] },
        // Klick im PGM-Bild in Mischer-Pixeln: der oberste getroffene PIP-Slot wird fokussiert bzw. zurückgeholt.
        MethodSpec {
            name: n("pip.clickAt"),
            args: vec![
                MethodArg { name: "x".to_string(), kind: ParamType::Number },
                MethodArg { name: "y".to_string(), kind: ParamType::Number },
                MethodArg { name: "ms".to_string(), kind: ParamType::Number },
            ],
        },
        MethodSpec {
            name: n("crosspoint.pin"),
            args: vec![MethodArg {
                name: "senderId".to_string(),
                kind: ParamType::String,
            }],
        },
        // Reihenfolge der angehefteten Quellen (= Reihenfolge der PGM/PST-Tasten) ändern.
        MethodSpec {
            name: n("crosspoint.movePin"),
            args: vec![
                MethodArg { name: "senderId".to_string(), kind: ParamType::String },
                MethodArg { name: "toIndex".to_string(), kind: ParamType::Number },
            ],
        },
        MethodSpec {
            name: n("crosspoint.unpin"),
            args: vec![MethodArg {
                name: "senderId".to_string(),
                kind: ParamType::String,
            }],
        },
        // Bug 4: Rate-Wahl-Tasten in der UI (6f/12f/25f/50f, s.
        // `ui/bundle.js::RATES`) — Frames statt Millisekunden, um
        // dieselben Werte wie ein "echtes Pult" (PGM-Tasten-
        // Beschriftung, §3.3) zu zeigen.
        MethodSpec {
            name: n("crosspoint.setTransType"),
            args: vec![MethodArg { name: "type".to_string(), kind: ParamType::String }],
        },
        MethodSpec {
            name: n("crosspoint.setNextTransition"),
            args: vec![
                MethodArg { name: "bkgd".to_string(), kind: ParamType::Boolean },
                MethodArg { name: "key1".to_string(), kind: ParamType::Boolean },
                MethodArg { name: "dsk".to_string(), kind: ParamType::Boolean },
            ],
        },
        MethodSpec {
            name: n("crosspoint.setSwapOnTransition"),
            args: vec![MethodArg { name: "enabled".to_string(), kind: ParamType::Boolean }],
        },
        MethodSpec {
            name: n("crosspoint.setTransRate"),
            args: vec![MethodArg {
                name: "frames".to_string(),
                kind: ParamType::Number,
            }],
        },
        // Kapitel 90.3: Fenster des Paternoster-Übergangs in Mischer-Pixeln; ohne Breite/Höhe wird es gelöscht.
        MethodSpec {
            name: n("crosspoint.setTransWindow"),
            args: vec![
                MethodArg { name: "x".to_string(), kind: ParamType::Number },
                MethodArg { name: "y".to_string(), kind: ParamType::Number },
                MethodArg { name: "width".to_string(), kind: ParamType::Number },
                MethodArg { name: "height".to_string(), kind: ParamType::Number },
            ],
        },
        // Manueller T-Bar (`docs/END-GOAL-FEATURES.md` §3.4 Teil 2).
        MethodSpec {
            name: n("crosspoint.setTransitionPosition"),
            args: vec![MethodArg {
                name: "position".to_string(),
                kind: ParamType::Number,
            }],
        },
        // PIP-Presets (Nutzerauftrag 2026-09-04, s. `PipPreset`-Doku).
        MethodSpec {
            name: n("pip.savePreset"),
            args: vec![
                // Optional (JSON-Text): DSK `{label, enabled}` und Grafik `{node, templateId, layerId}` der Szene.
                MethodArg { name: "keyer".to_string(), kind: ParamType::String },
                MethodArg { name: "graphic".to_string(), kind: ParamType::String },
                MethodArg { name: "id".to_string(), kind: ParamType::String },
                MethodArg { name: "name".to_string(), kind: ParamType::String },
                MethodArg { name: "senderId".to_string(), kind: ParamType::String },
                MethodArg { name: "x".to_string(), kind: ParamType::Number },
                MethodArg { name: "y".to_string(), kind: ParamType::Number },
                MethodArg { name: "width".to_string(), kind: ParamType::Number },
                MethodArg { name: "height".to_string(), kind: ParamType::Number },
                // Optionale Fahrt-Positionen (alle vier je Punkt oder keine)
                // + Dauern in ms.
                MethodArg { name: "startX".to_string(), kind: ParamType::Number },
                MethodArg { name: "startY".to_string(), kind: ParamType::Number },
                MethodArg { name: "startWidth".to_string(), kind: ParamType::Number },
                MethodArg { name: "startHeight".to_string(), kind: ParamType::Number },
                MethodArg { name: "endX".to_string(), kind: ParamType::Number },
                MethodArg { name: "endY".to_string(), kind: ParamType::Number },
                MethodArg { name: "endWidth".to_string(), kind: ParamType::Number },
                MethodArg { name: "endHeight".to_string(), kind: ParamType::Number },
                MethodArg { name: "inMs".to_string(), kind: ParamType::Number },
                MethodArg { name: "outMs".to_string(), kind: ParamType::Number },
                // Kapitel 87: Szene mit mehreren Slot-Einträgen (JSON-Array, s. `pipstate::entry_from_json`); ersetzt
                // die flachen Felder, wenn gesetzt.
                MethodArg { name: "entries".to_string(), kind: ParamType::String },
            ],
        },
        MethodSpec {
            name: n("pip.deletePreset"),
            args: vec![MethodArg { name: "id".to_string(), kind: ParamType::String }],
        },
        MethodSpec {
            name: n("pip.applyPreset"),
            args: vec![MethodArg { name: "id".to_string(), kind: ParamType::String }],
        },
        // Freeze: aktuelles PGM-Bild dieser Ebene als Standbild aufnehmen (Name optional).
        MethodSpec {
            name: n("freeze.capture"),
            args: vec![MethodArg { name: "name".to_string(), kind: ParamType::String }],
        },
    ]
}

/// `get()`-Implementierung: `name` per `parse_level` in (Ebene, Basisname)
/// zerlegt, dann exakt dieselbe Logik wie vor den M/E-Ebenen, nur je
/// Ebene indiziert. `inputs`/`keyfill_inputs` sind geteilt (kein Index
/// nötig) — jede Ebene liest denselben Wert.
fn level_get(store: &MixerStore, name: &str) -> Option<Value> {
    let (level, base) = parse_level(name, level_count(store))?;
    match base {
        "crosspoint.inputs" => {
            // Seit Nachtrag 2026-08-14 enthält der geteilte Pool auch die
            // eigenen PGM-Ausgänge dieses Nodes (s. `MixerStore::inputs`-
            // Doku) — nur die Selbstreferenz DIESER Ebene auf sich selbst
            // wird hier ausgefiltert, jede ANDERE Ebene bleibt sichtbar
            // (Mastereben kann so z. B. Ebene 2 als Quelle wählen).
            let own_id = &store.sender_ids[level];
            let inputs = store.inputs.lock().expect("lock poisoned");
            let without_picture = store.pipeline.without_picture();
            Some(serde_json::json!(
                inputs
                    .iter()
                    .filter(|i| &i.sender_id != own_id)
                    .map(|i| {
                        // Formatabweichung zur Mixer-Auflösung/-Rate
                        // (Nutzerwunsch 2026-09-30) — die Quelle wird
                        // trotzdem verarbeitet (skaliert/Letterbox bzw.
                        // Rate umgetaktet), aber sichtbar gemacht.
                        let mismatch = i.format.is_some_and(|f| {
                            f.width != store.width
                                || f.height != store.height
                                || !f.same_rate(pipeline::FRAMERATE_NUMERATOR, pipeline::FRAMERATE_DENOMINATOR)
                        });
                        serde_json::json!({
                            "senderId": i.sender_id,
                            "label": i.label,
                            "alias": store.source_names.lock().expect("lock poisoned").get(&i.label),
                            "format": i.format.map(|f| f.describe()),
                            "mismatch": mismatch,
                            "noSignal": without_picture.contains(&i.sender_id),
                            "mixerFormat": omp_node_sdk::is04::VideoFormat {
                                width: store.width,
                                height: store.height,
                                rate_num: pipeline::FRAMERATE_NUMERATOR,
                                rate_den: pipeline::FRAMERATE_DENOMINATOR,
                            }
                            .describe(),
                        })
                    })
                    .collect::<Vec<_>>()
            ))
        }
        "crosspoint.programInput" => Some(serde_json::json!(
            store.program[level].lock().expect("lock poisoned").clone().unwrap_or_default()
        )),
        "crosspoint.presetInput" => Some(serde_json::json!(
            store.preset[level].lock().expect("lock poisoned").clone().unwrap_or_default()
        )),
        "dve.box" => {
            let b = store.pip[level].lock().expect("lock poisoned").slots[0].pose.bounds();
            Some(serde_json::json!({"x": b.x, "y": b.y, "width": b.width, "height": b.height}))
        }
        "keyer.enabled" => Some(serde_json::json!(
            *store.keyer_enabled[level].lock().expect("lock poisoned")
        )),
        "keyer.inputs" => {
            let inputs = store.keyfill_inputs.lock().expect("lock poisoned");
            Some(serde_json::json!(
                inputs
                    .iter()
                    .map(|k| serde_json::json!({
                        "senderId": k.fill_sender_id,
                        "label": k.label,
                        "deviceId": k.device_id,
                    }))
                    .collect::<Vec<_>>()
            ))
        }
        "keyer.source" => Some(serde_json::json!(store.resolved_keyer_source(level).unwrap_or_default())),
        "pip.enabled" => Some(serde_json::json!(
            store.pip[level].lock().expect("lock poisoned").slots.iter().any(|s| s.enabled)
        )),
        "pip.source" => Some(serde_json::json!(
            store.pip[level].lock().expect("lock poisoned").slots[0].source.clone().unwrap_or_default()
        )),
        "pip.slots" => Some(store.pip[level].lock().expect("lock poisoned").slots_json()),
        "pip.canvas" => Some(serde_json::json!({"width": store.width, "height": store.height})),
        "pgmPreviewUrl" => Some(serde_json::json!(store.pgm_preview_urls.get(level).cloned().unwrap_or_default())),
        "pip.focusedSlot" => Some(serde_json::json!(
            store.pip[level].lock().expect("lock poisoned").focused.map_or(-1, |s| s as i64)
        )),
        "crosspoint.pinnedSenderIds" => Some(serde_json::json!(
            store.pinned[level].lock().expect("lock poisoned").clone()
        )),
        "crosspoint.transRate" => Some(serde_json::json!(
            *store.trans_rate[level].lock().expect("lock poisoned")
        )),
        "crosspoint.nextTransition" => Some(serde_json::json!(*store.next_transition[level].lock().expect("lock poisoned"))),
        "crosspoint.swapOnTransition" => Some(serde_json::json!(
            *store.swap_on_transition[level].lock().expect("lock poisoned")
        )),
        "crosspoint.transType" => Some(serde_json::json!(
            store.trans_kind[level].lock().expect("lock poisoned").name()
        )),
        "crosspoint.transitionPosition" => Some(serde_json::json!(
            *store.transition_position[level].lock().expect("lock poisoned")
        )),
        "pip.presets" => {
            let presets = store.pip_presets[level].lock().expect("lock poisoned");
            Some(Value::Array(presets.iter().map(pipstate::preset_to_json).collect()))
        }
        "pip.activePresetId" => Some(serde_json::json!(
            store.active_pip_preset[level].lock().expect("lock poisoned").clone().unwrap_or_default()
        )),
        _ => None,
    }
}

/// Optionaler gemeinsamer Schaltzeitpunkt (`takeAt`, Kap. 31.4): absoluter TAI-Zeitpunkt in ns.
fn force_arg(args: &serde_json::Map<String, Value>) -> bool {
    args.get("force").and_then(Value::as_bool) == Some(true)
}

/// Optional `oldUntil` (TAI ns): ab diesem Bild zeigt die bisherige Quelle nichts Neues mehr, auch wenn der Schnitt später kommt.
fn hold_old_arg(store: &MixerStore, level: usize, args: &serde_json::Map<String, Value>) {
    if let Some(until) = args.get("oldUntil").and_then(Value::as_u64).filter(|v| *v > 0) {
        store.pipeline.hold_old(level, until);
    }
}

fn take_at_arg(args: &serde_json::Map<String, Value>) -> Option<u64> {
    args.get("takeAt").and_then(Value::as_u64).filter(|v| *v > 0)
}

/// Dauer einer Fokusfahrt (Argument `ms`, sonst `FOCUS_MS`).
fn focus_ms(args: &serde_json::Map<String, Value>) -> u32 {
    args.get("ms").and_then(Value::as_f64).filter(|v| v.is_finite()).map_or(pipstate::FOCUS_MS, |v| v.clamp(0.0, 10_000.0) as u32)
}

/// Pose eines Slots von Hand setzen: wird zur neuen Ruhepose (dorthin kehrt der Slot nach einem Fokus zurück).
fn set_slot_pose(store: &MixerStore, level: usize, slot: usize, pose: PipPose) -> Result<(), InvokeError> {
    {
        let mut pips = store.pip[level].lock().expect("lock poisoned");
        let st = pips.slots.get_mut(slot).ok_or(InvokeError::Unknown)?;
        st.hold = pose;
    }
    store.pipeline.set_dve_box(level, slot, pose);
    Ok(())
}

/// `invoke()`-Implementierung — s. `level_get`-Doku zur Level-Auflösung.
/// `setOutputDelay` bleibt bewusst UNPRÄFIGIERT (s. `descriptor()`-Doku)
/// und wirkt immer auf Ebene 0.
fn level_invoke(store: &MixerStore, name: &str, args: &serde_json::Map<String, Value>) -> Result<(), InvokeError> {
    if name == "setOutputDelay" {
        let frames = args
            .get("frames")
            .and_then(Value::as_f64)
            .filter(|v| v.is_finite() && *v >= 0.0)
            .map(|v| v as u64)
            .ok_or(InvokeError::Unknown)?;
        store.pipeline.set_output_delay(0, frames);
        return Ok(());
    }
    // Vorhaltezeit aller Eingänge: Bild- und Tonmischer mit gleicher Vorgabe geben Bild und Ton gleich spät aus (Kap. 127).
    if name == "setInputLatency" {
        let ms = args.get("ms").and_then(Value::as_f64).filter(|v| (0.0..=pipeline::MAX_INPUT_LATENCY_MS as f64).contains(v)).ok_or(InvokeError::Unknown)?;
        let flag = |k: &str| match args.get(k) {
            None => Ok(None),
            Some(v) => v.as_bool().map(Some).ok_or(InvokeError::Unknown),
        };
        pipeline::set_latency_flags(flag("fixed")?, flag("managed")?);
        pipeline::set_input_latency_ms(ms as u64);
        return Ok(());
    }
    if name == "source.rename" {
        let id = args.get("senderId").and_then(Value::as_str).ok_or(InvokeError::Unknown)?;
        let new_name = args.get("name").and_then(Value::as_str).ok_or(InvokeError::Unknown)?.trim();
        let label = store.inputs.lock().expect("lock poisoned").iter().find(|i| i.sender_id == id).map(|i| i.label.clone()).ok_or(InvokeError::Unknown)?;
        let mut names = store.source_names.lock().expect("lock poisoned");
        // Leerer Name = zurück zum Original.
        if new_name.is_empty() {
            names.remove(&label);
        } else {
            names.insert(label, new_name.chars().take(40).collect());
        }
        return Ok(());
    }
    if name == "freeze.delete" {
        let id = args.get("id").and_then(Value::as_str).ok_or(InvokeError::Unknown)?;
        return if store.freezes.delete(id) { Ok(()) } else { Err(InvokeError::Unknown) };
    }
    if name == "freeze.rename" {
        let id = args.get("id").and_then(Value::as_str).ok_or(InvokeError::Unknown)?;
        let new_name = args.get("name").and_then(Value::as_str).ok_or(InvokeError::Unknown)?;
        return if store.freezes.rename(id, new_name) { Ok(()) } else { Err(InvokeError::Unknown) };
    }
    let (level, base) = parse_level(name, level_count(store)).ok_or(InvokeError::Unknown)?;
    match base {
        "freeze.capture" => {
            let name = args.get("name").and_then(Value::as_str).map(str::to_string);
            store.freezes.capture(level, name);
            Ok(())
        }
        "crosspoint.select" => {
            let sender_id = args
                .get("senderId")
                .and_then(Value::as_str)
                .ok_or(InvokeError::Unknown)?;
            let selected = if sender_id.is_empty() { None } else { Some(sender_id.to_string()) };
            store.pipeline.select_preset(level, selected);
            Ok(())
        }
        // Notbremse des Parallelkanals: das Programm bleibt ab diesem Bild (`until`, TAI ns) stehen, bis der nächste Wechsel kommt.
        // `guard: false` gibt das Programm frei (s. `MixerStore::program_guard`).
        "crosspoint.holdProgram" => {
            let until = args.get("until").and_then(Value::as_u64).ok_or(InvokeError::Unknown)?;
            let guard = args.get("guard").and_then(Value::as_bool).unwrap_or(true);
            *store.program_guard[level].lock().expect("lock poisoned") = guard.then(std::time::Instant::now);
            store.pipeline.hold_old(level, until);
            Ok(())
        }
        "crosspoint.cut" => {
            hold_old_arg(store, level, args);
            store.pipeline.cut_at(level, take_at_arg(args), force_arg(args));
            Ok(())
        }
        "crosspoint.take" => {
            let sender_id = args
                .get("senderId")
                .and_then(Value::as_str)
                .ok_or(InvokeError::Unknown)?;
            let selected = if sender_id.is_empty() { None } else { Some(sender_id.to_string()) };
            hold_old_arg(store, level, args);
            store.pipeline.take_at(level, selected, take_at_arg(args));
            Ok(())
        }
        "crosspoint.autoTrans" => {
            store.pipeline.auto_trans_at(level, take_at_arg(args), force_arg(args));
            Ok(())
        }
        // Bug 4: Rate-Wahl-Tasten (6f/12f/25f/50f) — wirkt erst auf den
        // NÄCHSTEN `autoTrans()`, s. `PipelineHandle::set_trans_rate`-
        // Doku. Obergrenze 250 Frames (10s @25fps) ist eine reine
        // Plausibilitätsschranke, keine UI-/Standardvorgabe.
        "crosspoint.setTransType" => {
            let kind = args
                .get("type")
                .and_then(Value::as_str)
                .and_then(TransKind::from_name)
                .ok_or(InvokeError::Unknown)?;
            *store.trans_kind[level].lock().expect("lock poisoned") = kind;
            store.pipeline.set_trans_kind(level, kind);
            Ok(())
        }
        "crosspoint.setNextTransition" => {
            let flag = |k: &str| args.get(k).and_then(Value::as_bool).ok_or(InvokeError::Unknown);
            let mask = (flag("bkgd")? as u8) * pipeline::NEXT_BKGD + (flag("key1")? as u8) * pipeline::NEXT_KEY1 + (flag("dsk")? as u8) * pipeline::NEXT_DSK;
            *store.next_transition[level].lock().expect("lock poisoned") = mask;
            store.pipeline.set_next_layers(level, mask);
            Ok(())
        }
        "crosspoint.setSwapOnTransition" => {
            let on = args.get("enabled").and_then(Value::as_bool).ok_or(InvokeError::Unknown)?;
            *store.swap_on_transition[level].lock().expect("lock poisoned") = on;
            store.pipeline.set_swap_on_transition(level, on);
            Ok(())
        }
        "crosspoint.setTransWindow" => {
            let num = |k: &str| args.get(k).and_then(Value::as_f64).filter(|v| v.is_finite()).map(|v| v.round() as i32);
            let window = match (num("x"), num("y"), num("width"), num("height")) {
                (Some(x), Some(y), Some(w), Some(h)) if w >= 2 && h >= 2 => Some([x, y, w.min(store.width as i32 * 2), h.min(store.height as i32 * 2)]),
                _ => None,
            };
            store.pipeline.set_trans_window(level, window);
            Ok(())
        }
        "crosspoint.setTransRate" => {
            let frames = args
                .get("frames")
                .and_then(Value::as_f64)
                .filter(|v| v.is_finite() && *v >= 1.0 && *v <= 250.0)
                .map(|v| v as i32)
                .ok_or(InvokeError::Unknown)?;
            *store.trans_rate[level].lock().expect("lock poisoned") = frames;
            store.pipeline.set_trans_rate(level, frames as u32);
            Ok(())
        }
        "dve.setBox" => {
            let box_ = DveBox {
                x: json_number(args, "x")?,
                y: json_number(args, "y")?,
                width: json_number(args, "width")?,
                height: json_number(args, "height")?,
            };
            set_slot_pose(store, level, slot_arg(args).unwrap_or(0), PipPose::from_box(&box_))
        }
        "pip.setPose" => {
            // `pose` darf JSON-Text oder direkt ein Objekt sein; sonst eine verstaendliche Meldung statt „unknown method“.
            let v = match args.get("pose") {
                Some(Value::String(raw)) => serde_json::from_str::<Value>(raw).ok(),
                Some(o @ Value::Object(_)) => Some(o.clone()),
                _ => None,
            };
            let pose = v
                .and_then(|v| PipPose::from_json(&v))
                .ok_or_else(|| InvokeError::Message("pose: JSON {x,y,width,height} oder {corners:[[x,y]x4]} erwartet".to_string()))?;
            set_slot_pose(store, level, slot_arg(args).unwrap_or(0), pose)
        }
        "dve.reset" => {
            let slot = slot_arg(args).unwrap_or(0);
            {
                let mut pips = store.pip[level].lock().expect("lock poisoned");
                let st = pips.slots.get_mut(slot).ok_or(InvokeError::Unknown)?;
                st.hold = PipPose::from_box(&DveBox::full_frame(store.width, store.height));
            }
            store.pipeline.reset_dve(level, slot);
            Ok(())
        }
        "pip.setAnimDelay" => {
            let ms = args.get("ms").and_then(Value::as_f64).filter(|v| v.is_finite() && *v >= 0.0).ok_or(InvokeError::Unknown)?;
            pipstate::set_anim_delay_ms(ms as u64);
            Ok(())
        }
        "pip.setZ" => {
            let slot = slot_arg(args).unwrap_or(0);
            let z = args.get("z").and_then(Value::as_f64).filter(|v| v.is_finite()).map(|v| v.clamp(0.0, 1000.0) as u32).ok_or(InvokeError::Unknown)?;
            {
                let mut pips = store.pip[level].lock().expect("lock poisoned");
                let st = pips.slots.get_mut(slot).ok_or(InvokeError::Unknown)?;
                st.z = z;
                st.scene_z = z;
            }
            store.pipeline.set_pip_z(level, slot, z);
            Ok(())
        }
        "pip.focus" | "pip.toggleFocus" => {
            let slot = slot_arg(args).ok_or(InvokeError::Unknown)?;
            let ms = focus_ms(args);
            let actions = {
                let mut pips = store.pip[level].lock().expect("lock poisoned");
                if slot >= pips.slots.len() {
                    return Err(InvokeError::Unknown);
                }
                if base == "pip.focus" { pips.plan_focus(slot, ms) } else { pips.plan_toggle(slot, ms) }
            };
            actions.iter().for_each(|a| a.run(&store.pipeline, level));
            Ok(())
        }
        "pip.unfocus" => {
            let actions = store.pip[level].lock().expect("lock poisoned").plan_unfocus(focus_ms(args));
            actions.iter().for_each(|a| a.run(&store.pipeline, level));
            Ok(())
        }
        "pip.clickAt" => {
            let coord = |k: &str| args.get(k).and_then(Value::as_f64).filter(|v| v.is_finite()).ok_or(InvokeError::Unknown);
            let (x, y) = (coord("x")?, coord("y")?);
            let hit = store.pip[level].lock().expect("lock poisoned").plan_click(x, y, focus_ms(args));
            if let Some((_, actions)) = hit {
                actions.iter().for_each(|a| a.run(&store.pipeline, level));
            }
            Ok(())
        }
        "keyer.setEnabled" => {
            let enabled = args.get("enabled").and_then(Value::as_bool).ok_or(InvokeError::Unknown)?;
            store.pipeline.set_keyer_enabled(level, enabled);
            Ok(())
        }
        "keyer.setSource" => {
            let sender_id = args
                .get("senderId")
                .and_then(Value::as_str)
                .ok_or(InvokeError::Unknown)?;
            let selected = if sender_id.is_empty() { None } else { Some(sender_id.to_string()) };
            *store.keyer_label[level].lock().expect("lock poisoned") = selected.as_ref().and_then(|id| {
                store.keyfill_inputs.lock().expect("lock poisoned").iter().find(|k| &k.fill_sender_id == id).map(|k| k.label.clone())
            });
            *store.keyer_source[level].lock().expect("lock poisoned") = selected.clone();
            store.pipeline.set_keyer_source(level, selected);
            Ok(())
        }
        "pip.setEnabled" => {
            let enabled = args.get("enabled").and_then(Value::as_bool).ok_or(InvokeError::Unknown)?;
            let slot = slot_arg(args);
            if !enabled {
                // Ausschalten löscht das "aktive Preset" (Nutzerauftrag 2026-09-04) — kein Mixer-Button soll danach
                // noch leuchten. Ohne Slot-Angabe gehen alle Slots aus; hat die aktive Szene eine Ausfahrt, fährt
                // der Slot dorthin und schaltet sich erst danach ab.
                let active_id = if slot.is_none() { store.active_pip_preset[level].lock().expect("lock poisoned").take() } else { None };
                let active_id = active_id.or_else(|| store.active_pip_preset[level].lock().expect("lock poisoned").clone());
                let scene = active_id.and_then(|id| store.pip_presets[level].lock().expect("lock poisoned").iter().find(|p| p.id == id).cloned());
                let actions = store.pip[level].lock().expect("lock poisoned").plan_disable(slot, scene.as_ref());
                actions.iter().for_each(|a| a.run(&store.pipeline, level));
                if slot.is_none() {
                    if let Some(g) = scene.as_ref().and_then(|p| p.graphic.clone()) {
                        scene_graphic_hide(store.registry_url.clone(), g, scene.as_ref().map_or(0, |p| p.entries.iter().map(|e| e.out_ms as u64).max().unwrap_or(0)));
                    }
                }
                return Ok(());
            }
            let slot = slot.unwrap_or(0);
            {
                let mut pips = store.pip[level].lock().expect("lock poisoned");
                pips.slots.get_mut(slot).ok_or(InvokeError::Unknown)?.enabled = true;
            }
            store.pipeline.set_pip_enabled(level, slot, true);
            Ok(())
        }
        "pip.setSource" => {
            let sender_id = args.get("senderId").and_then(Value::as_str).ok_or(InvokeError::Unknown)?;
            let selected = if sender_id.is_empty() { None } else { Some(sender_id.to_string()) };
            let slot = slot_arg(args).unwrap_or(0);
            {
                let mut pips = store.pip[level].lock().expect("lock poisoned");
                pips.slots.get_mut(slot).ok_or(InvokeError::Unknown)?.source = selected.clone();
            }
            store.pipeline.set_pip_source(level, slot, selected);
            Ok(())
        }
        "crosspoint.pin" => {
            let sender_id = args
                .get("senderId")
                .and_then(Value::as_str)
                .ok_or(InvokeError::Unknown)?;
            let mut pinned = store.pinned[level].lock().expect("lock poisoned");
            if !pinned.iter().any(|s| s == sender_id) {
                pinned.push(sender_id.to_string());
            }
            Ok(())
        }
        "crosspoint.movePin" => {
            let sender_id = args.get("senderId").and_then(Value::as_str).ok_or(InvokeError::Unknown)?;
            let to = args.get("toIndex").and_then(Value::as_f64).filter(|v| v.is_finite() && *v >= 0.0).ok_or(InvokeError::Unknown)? as usize;
            let mut pinned = store.pinned[level].lock().expect("lock poisoned");
            let from = pinned.iter().position(|s| s == sender_id).ok_or(InvokeError::Unknown)?;
            let item = pinned.remove(from);
            let at = to.min(pinned.len());
            pinned.insert(at, item);
            Ok(())
        }
        "crosspoint.unpin" => {
            let sender_id = args
                .get("senderId")
                .and_then(Value::as_str)
                .ok_or(InvokeError::Unknown)?;
            store.pinned[level].lock().expect("lock poisoned").retain(|s| s != sender_id);
            Ok(())
        }
        // Manueller T-Bar (`docs/END-GOAL-FEATURES.md` §3.4 Teil 2) — die
        // eigentliche Logik (Ruheposition/Abbruch/Commit) lebt in
        // `pipeline.rs::Command::SetTransitionPosition`, hier nur die
        // Argument-Extraktion.
        "crosspoint.setTransitionPosition" => {
            let position = args
                .get("position")
                .and_then(Value::as_f64)
                .filter(|v| v.is_finite())
                .ok_or(InvokeError::Unknown)?;
            store.pipeline.set_transition_position(level, position);
            Ok(())
        }
        // PIP-Presets (Nutzerauftrag 2026-09-04, s. `PipPreset`-Doku) —
        // reine Buchführung, keine Pipeline-Wirkung (die hat erst
        // "pip.applyPreset" unten).
        "pip.savePreset" => {
            let id = args.get("id").and_then(Value::as_str).ok_or(InvokeError::Unknown)?.to_string();
            let name = args.get("name").and_then(Value::as_str).ok_or(InvokeError::Unknown)?.to_string();
            let slots = store.pip[level].lock().expect("lock poisoned").slots.len();
            let entries: Vec<PipEntry> = match args.get("entries").and_then(Value::as_str) {
                Some(raw) => serde_json::from_str::<Value>(raw)
                    .ok()
                    .and_then(|v| v.as_array().map(|a| a.iter().filter_map(pipstate::entry_from_json).collect()))
                    .ok_or(InvokeError::Unknown)?,
                None => {
                    // Altformat: ein Eintrag für Slot 0 aus den flachen Feldern
                    let sender_id = args.get("senderId").and_then(Value::as_str).filter(|s| !s.is_empty()).map(str::to_string);
                    let pose = PipPose::from_box(&DveBox {
                        x: json_number(args, "x")?,
                        y: json_number(args, "y")?,
                        width: json_number(args, "width")?,
                        height: json_number(args, "height")?,
                    });
                    let ms = |key: &str| {
                        args.get(key).and_then(Value::as_f64).filter(|v| v.is_finite()).map_or(0, |v| v.clamp(0.0, 60_000.0) as u32)
                    };
                    vec![PipEntry {
                        slot: 0,
                        sender_id,
                        pose,
                        start: opt_box_args(args, "start"),
                        end: opt_box_args(args, "end"),
                        in_ms: ms("inMs"),
                        out_ms: ms("outMs"),
                        z: None,
                        focus: None,
                    }]
                }
            };
            // Slots müssen existieren und dürfen nicht doppelt vorkommen
            let mut seen = std::collections::HashSet::new();
            if entries.is_empty() || entries.iter().any(|e| e.slot >= slots || !seen.insert(e.slot)) {
                return Err(InvokeError::Unknown);
            }
            // Optional: DSK und Grafik der Szene (JSON-Text); fehlt das Argument, bleibt der bisherige Wert.
            let parse = |k: &str| args.get(k).and_then(Value::as_str).map(|raw| serde_json::from_str::<Value>(raw).unwrap_or(Value::Null));
            let keyer = parse("keyer").map(|v| pipstate::keyer_from_json(Some(&v)));
            let graphic = parse("graphic").map(|v| pipstate::graphic_from_json(Some(&v)));
            let mut presets = store.pip_presets[level].lock().expect("lock poisoned");
            match presets.iter_mut().find(|p| p.id == id) {
                Some(existing) => {
                    existing.name = name;
                    existing.entries = entries;
                    if let Some(k) = keyer {
                        existing.keyer = k;
                    }
                    if let Some(g) = graphic {
                        existing.graphic = g;
                    }
                }
                None => presets.push(PipPreset { keyer: keyer.flatten(), graphic: graphic.flatten(), id, name, entries }),
            }
            Ok(())
        }
        "pip.deletePreset" => {
            let id = args.get("id").and_then(Value::as_str).ok_or(InvokeError::Unknown)?;
            store.pip_presets[level].lock().expect("lock poisoned").retain(|p| p.id != id);
            let mut active = store.active_pip_preset[level].lock().expect("lock poisoned");
            if active.as_deref() == Some(id) {
                *active = None;
                drop(active);
                let actions = store.pip[level].lock().expect("lock poisoned").plan_disable(None, None);
                actions.iter().for_each(|a| a.run(&store.pipeline, level));
            }
            Ok(())
        }
        "pip.applyPreset" => {
            let id = args.get("id").and_then(Value::as_str).ok_or(InvokeError::Unknown)?;
            let preset = store.pip_presets[level]
                .lock()
                .expect("lock poisoned")
                .iter()
                .find(|p| p.id == id)
                .cloned()
                .ok_or(InvokeError::Unknown)?;
            if let Some(g) = &preset.graphic {
                scene_graphic_show(&store.registry_url, g);
            }
            let actions = store.pip[level].lock().expect("lock poisoned").plan_apply(&preset);
            actions.iter().for_each(|a| a.run(&store.pipeline, level));
            apply_scene_extras(store, level, &preset);
            *store.active_pip_preset[level].lock().expect("lock poisoned") = Some(preset.id);
            Ok(())
        }
        _ => Err(InvokeError::Unknown),
    }
}

/// DSK und Grafik einer Szene anwenden (nach den PIP-Slots): Keyer ein/aus mit Quelle per Name, Grafik-Ebene einblenden.
fn apply_scene_extras(store: &MixerStore, level: usize, scene: &PipPreset) {
    if let Some(k) = &scene.keyer {
        store.pipeline.set_keyer_enabled(level, k.enabled);
        if !k.label.is_empty() {
            *store.keyer_label[level].lock().expect("lock poisoned") = Some(k.label.clone());
            store.pipeline.set_keyer_label(level, k.label.clone());
        }
    }
}

/// Zuletzt gefundene Grafik-Nodes (Label → href): die Registry-Abfrage ist unter Last langsam und verzögerte Ein-/Ausblenden.
fn graphic_peer(registry_url: &str, label: &str) -> Option<omp_node_sdk::peer::PeerClient> {
    static CACHE: std::sync::OnceLock<Mutex<std::collections::HashMap<String, String>>> = std::sync::OnceLock::new();
    let cache = CACHE.get_or_init(Default::default);
    let cached = cache.lock().expect("lock poisoned").get(label).cloned();
    let probe = |href: &str| omp_node_sdk::peer::PeerClient::new(href.to_string()).get_param("layers").ok().map(|_| ());
    if let Some(href) = cached {
        if probe(&href).is_some() {
            return Some(omp_node_sdk::peer::PeerClient::new(href));
        }
    }
    let node = RegistryClient::new(registry_url.to_string()).list_nodes().ok()?.into_iter().find(|n| n.label == label)?;
    cache.lock().expect("lock poisoned").insert(label.to_string(), node.href.clone());
    Some(omp_node_sdk::peer::PeerClient::new(node.href))
}

/// Szenen-Grafik einblenden und warten, bis die Seite Zeit zum Aufbauen hatte (nur wenn sie neu erscheint): erst danach
/// starten die PIP-Fahrten, sonst käme die Grafik sichtbar zu spät. Läuft im Aufrufer (kurz, Peer ist gecacht).
fn scene_graphic_show(registry_url: &str, g: &pipstate::SceneGraphic) {
    let Some(peer) = graphic_peer(registry_url, &g.node) else {
        eprintln!("omp-video-mixer-me: Szenen-Grafik: Knoten „{}“ nicht gefunden", g.node);
        return;
    };
    let visible = peer
        .get_param("layers")
        .ok()
        .and_then(|v| v.as_array().map(|a| a.iter().any(|l| l["id"] == g.layer_id.as_str())))
        .unwrap_or(false);
    if visible {
        return;
    }
    match peer.invoke_with("show", serde_json::json!({"templateId": g.template_id, "layerId": g.layer_id})) {
        Ok(_) => {
            let ms: u64 = std::env::var("OMP_SCENE_GRAPHIC_PREROLL_MS").ok().and_then(|v| v.parse().ok()).unwrap_or(700);
            std::thread::sleep(std::time::Duration::from_millis(ms.min(3000)));
        }
        Err(e) => eprintln!("omp-video-mixer-me: Szenen-Grafik einblenden fehlgeschlagen: {e}"),
    }
}

/// Szenen-Grafik ausblenden: sofort angefordert, zeitgenau zum Ende der PIP-Ausfahrt (`atUtcMs`), im Hintergrund.
fn scene_graphic_hide(registry_url: String, g: pipstate::SceneGraphic, exit_ms: u64) {
    // Bewusst hier warten statt mit `atUtcMs`: ein zeitgesteuerter Befehl blockiert die Befehlsschlange der Grafik, und die
    // Folge-Updates der Rahmen kämen während der Ausfahrt nicht an.
    let wait = pipstate::anim_delay_ms() + exit_ms;
    std::thread::spawn(move || {
        let peer = graphic_peer(&registry_url, &g.node);
        std::thread::sleep(std::time::Duration::from_millis(wait));
        if let Some(peer) = peer {
            let _ = peer.invoke_with("hide", serde_json::json!({"layerId": g.layer_id}));
        }
    });
}

impl MixerStore {
    /// Keyer-Quelle (Fill-Sender-ID) der Ebene: über den gespeicherten Namen gegen die aktuell entdeckten Paare aufgelöst,
    /// sonst die zuletzt gesetzte ID.
    fn resolved_keyer_source(&self, level: usize) -> Option<String> {
        if let Some(label) = self.keyer_label[level].lock().expect("lock poisoned").clone() {
            if let Some(k) = self.keyfill_inputs.lock().expect("lock poisoned").iter().find(|k| k.label == label) {
                return Some(k.fill_sender_id.clone());
            }
        }
        self.keyer_source[level].lock().expect("lock poisoned").clone()
    }

    /// Node-eigener Vollzustand (§4.6 Punkt 4, `docs/END-GOAL-FEATURES.md`
    /// "Mixer-Presets", `docs/decisions.md` Nachtrag 40) hinter `GET
    /// /state` — dasselbe Node-Contract-Muster wie `omp-audio-mixer`
    /// (gleicher Grund: alle Parameter hier sind `readonly:true`, s.
    /// Modul-Doku oben zu MS-05-02/eigenen Klassen, Mutation läuft nur
    /// über `crosspoint.*`/`dve.*`/`keyer.*`-Methoden).
    /// Bei genau einer Ebene (Default) exakt das flache Vor-Ebenen-Schema
    /// (Rückwärtskompatibilität bestehender Presets); bei mehreren Ebenen
    /// (Nutzerwunsch 2026-08-14) ein `levels`-Array, ein Eintrag je
    /// Ebene, gleiches Schema wie bisher pro Eintrag.
    fn capture_state(&self) -> Value {
        let mut state = if level_count(self) <= 1 {
            self.capture_level_state(0)
        } else {
            serde_json::json!({ "levels": (0..level_count(self)).map(|l| self.capture_level_state(l)).collect::<Vec<_>>() })
        };
        state["keyMap"] = serde_json::json!(self.key_map.lock().expect("lock poisoned").clone());
        state
    }

    fn capture_level_state(&self, level: usize) -> Value {
        let pip_presets: Vec<Value> =
            self.pip_presets[level].lock().expect("lock poisoned").iter().map(pipstate::preset_to_json).collect();
        // Kapitel 87: alle Slots; die Altfelder (`dveBox`, `pipEnabled`, `pipSourceSenderId`) bleiben für Slot 0
        // erhalten, damit ältere Momentaufnahmen lesbar und neue von älteren Versionen nicht missverstanden werden.
        let (slot0, slots_doc) = {
            let pips = self.pip[level].lock().expect("lock poisoned");
            let doc: Vec<Value> = pips
                .slots
                .iter()
                .map(|s| {
                    serde_json::json!({
                        "enabled": s.enabled,
                        "senderId": s.source,
                        "pose": s.hold.to_json(),
                        "focusPose": s.focus_pose.to_json(),
                        "z": s.scene_z,
                    })
                })
                .collect();
            (pips.slots[0].clone(), doc)
        };
        let box_ = slot0.hold.bounds();
        let pinned_labels: serde_json::Map<String, Value> = {
            let labels = self.pin_labels.lock().expect("lock poisoned");
            self.pinned[level].lock().expect("lock poisoned").iter().filter_map(|id| labels.get(id).map(|l| (id.clone(), serde_json::json!(l)))).collect()
        };
        let guarded = self.guarded(level);
        serde_json::json!({
            "programGuarded": guarded,
            "inputLatencyMs": pipeline::input_latency_ms(),
            "programSenderId": self.program[level].lock().expect("lock poisoned").clone().filter(|_| !guarded),
            "presetSenderId": self.preset[level].lock().expect("lock poisoned").clone().filter(|_| !guarded),
            "dveBox": {"x": box_.x, "y": box_.y, "width": box_.width, "height": box_.height},
            "keyerEnabled": *self.keyer_enabled[level].lock().expect("lock poisoned"),
            "keyerSourceSenderId": self.resolved_keyer_source(level),
            "keyerSourceLabel": self.keyer_label[level].lock().expect("lock poisoned").clone(),
            "pipEnabled": slot0.enabled,
            "pipSourceSenderId": slot0.source,
            "pipSlots": slots_doc,
            "pinnedSenderIds": self.pinned[level].lock().expect("lock poisoned").clone(),
            "pinnedLabels": pinned_labels,
            "sourceNames": &*self.source_names.lock().expect("lock poisoned"),
            "transRateFrames": *self.trans_rate[level].lock().expect("lock poisoned"),
            "transType": self.trans_kind[level].lock().expect("lock poisoned").name(),
            "swapOnTransition": *self.swap_on_transition[level].lock().expect("lock poisoned"),
            "nextTransition": *self.next_transition[level].lock().expect("lock poisoned"),
            // PIP-Presets (Nutzerauftrag 2026-09-04): ein Mixer-Snapshot
            // nimmt die selbst angelegten Presets mit, sonst würde ein
            // Restore die "Mixer"-Buttons der UI wieder verschwinden
            // lassen.
            "pipPresets": pip_presets,
            "activePipPresetId": self.active_pip_preset[level].lock().expect("lock poisoned").clone(),
        })
    }

    /// Kehrseite von `capture_state` — s. dortige Doku zum Schema-
    /// Unterschied nach Ebenen-Anzahl.
    fn restore_state(&self, doc: &Value) {
        if let Some(map) = doc.get("keyMap").and_then(Value::as_str).and_then(parse_key_map) {
            *self.key_map.lock().expect("lock poisoned") = map;
        }
        if level_count(self) <= 1 {
            self.restore_level_state(0, doc);
            return;
        }
        if let Some(levels) = doc.get("levels").and_then(Value::as_array) {
            for (level, entry) in levels.iter().enumerate().take(level_count(self)) {
                self.restore_level_state(level, entry);
            }
        }
    }

    /// Preset-Bus zuerst gesetzt (`select_preset`), Programm-Bus danach
    /// direkt per PGM-Hot-Cut (`take`, s. `pipeline.rs`-Doku dort —
    /// berührt den Preset-Wert bewusst nicht), damit beide Busse
    /// unabhängig auf den gespeicherten Stand zurückkehren, genau wie sie
    /// unabhängig erfasst wurden.
    /// Einen Slot aus der Momentaufnahme wiederherstellen (Quelle, Pose, z, Sichtbarkeit).
    fn restore_pip_slot(&self, level: usize, slot: usize, entry: &Value) {
        let pose = entry.get("pose").and_then(PipPose::from_json);
        let focus = entry.get("focusPose").and_then(PipPose::from_json);
        let source = entry.get("senderId").and_then(Value::as_str).filter(|s| !s.is_empty()).map(str::to_string);
        let enabled = entry.get("enabled").and_then(Value::as_bool).unwrap_or(false);
        let z = entry.get("z").and_then(Value::as_u64).map(|z| z as u32);
        {
            let mut pips = self.pip[level].lock().expect("lock poisoned");
            let Some(st) = pips.slots.get_mut(slot) else { return };
            if let Some(p) = pose {
                st.hold = p;
            }
            if let Some(f) = focus {
                st.focus_pose = f;
            }
            if let Some(z) = z {
                st.z = z;
                st.scene_z = z;
            }
            st.source = source.clone();
            st.enabled = enabled;
        }
        if let Some(p) = pose {
            self.pipeline.set_dve_box(level, slot, p);
        }
        if let Some(z) = z {
            self.pipeline.set_pip_z(level, slot, z);
        }
        self.pipeline.set_pip_source(level, slot, source);
        self.pipeline.set_pip_enabled(level, slot, enabled);
    }

    /// Hält gerade eine Automation das Programm dieser Ebene unter einer Schranke?
    fn guarded(&self, level: usize) -> bool {
        self.program_guard[level].lock().expect("lock poisoned").is_some_and(|t| t.elapsed() < PROGRAM_GUARD)
    }

    fn restore_level_state(&self, level: usize, doc: &Value) {
        let program = doc.get("programSenderId").and_then(Value::as_str).map(str::to_string);
        let preset = doc.get("presetSenderId").and_then(Value::as_str).map(str::to_string);
        if let Some(ms) = doc.get("inputLatencyMs").and_then(Value::as_u64) {
            pipeline::set_input_latency_ms(ms);
        }
        // Unter der Schranke schaltet nur die Automation; nach einem Neustart bleibt es schwarz, bis sie neu aufschaltet.
        if doc.get("programGuarded").and_then(Value::as_bool) == Some(true) {
            self.program_guard[level].lock().expect("lock poisoned").get_or_insert_with(std::time::Instant::now);
        }
        if !self.guarded(level) {
            self.pipeline.select_preset(level, preset);
            self.pipeline.take(level, program);
        }

        if let Some(slots) = doc.get("pipSlots").and_then(Value::as_array) {
            for (slot, entry) in slots.iter().enumerate() {
                self.restore_pip_slot(level, slot, entry);
            }
        } else if let Some(b) = doc.get("dveBox") {
            // Altes Format (vor Kapitel 87): ein PIP in Slot 0
            let box_ = DveBox {
                x: b.get("x").and_then(Value::as_i64).unwrap_or(0) as i32,
                y: b.get("y").and_then(Value::as_i64).unwrap_or(0) as i32,
                width: b.get("width").and_then(Value::as_i64).unwrap_or(0) as i32,
                height: b.get("height").and_then(Value::as_i64).unwrap_or(0) as i32,
            };
            let _ = set_slot_pose(self, level, 0, PipPose::from_box(&box_));
        }
        if let Some(enabled) = doc.get("keyerEnabled").and_then(Value::as_bool) {
            self.pipeline.set_keyer_enabled(level, enabled);
        }
        if let Some(source) = doc.get("keyerSourceSenderId").and_then(Value::as_str).map(str::to_string) {
            *self.keyer_source[level].lock().expect("lock poisoned") = Some(source.clone());
            self.pipeline.set_keyer_source(level, Some(source));
        }
        // Name vor ID: die gespeicherte Sender-ID ist nach dem Neustart der Grafik veraltet, der Name löst sich neu auf.
        if let Some(label) = doc.get("keyerSourceLabel").and_then(Value::as_str).filter(|l| !l.is_empty()).map(str::to_string) {
            *self.keyer_label[level].lock().expect("lock poisoned") = Some(label.clone());
            self.pipeline.set_keyer_label(level, label);
        }
        if doc.get("pipSlots").is_none() {
            if let Some(enabled) = doc.get("pipEnabled").and_then(Value::as_bool) {
                self.pip[level].lock().expect("lock poisoned").slots[0].enabled = enabled;
                self.pipeline.set_pip_enabled(level, 0, enabled);
            }
            if let Some(source) = doc.get("pipSourceSenderId").and_then(Value::as_str).map(str::to_string) {
                self.pip[level].lock().expect("lock poisoned").slots[0].source = Some(source.clone());
                self.pipeline.set_pip_source(level, 0, Some(source));
            }
        }
        if let Some(names) = doc.get("sourceNames").and_then(Value::as_object) {
            *self.source_names.lock().expect("lock poisoned") =
                names.iter().filter_map(|(k, v)| v.as_str().map(|v| (k.clone(), v.to_string()))).collect();
        }
        if let Some(labels) = doc.get("pinnedLabels").and_then(Value::as_object) {
            let mut known = self.pin_labels.lock().expect("lock poisoned");
            for (id, label) in labels {
                if let Some(l) = label.as_str() {
                    known.insert(id.clone(), l.to_string());
                }
            }
        }
        if let Some(pinned) = doc.get("pinnedSenderIds").and_then(Value::as_array) {
            *self.pinned[level].lock().expect("lock poisoned") = pinned
                .iter()
                .filter_map(Value::as_str)
                .map(str::to_string)
                .collect();
        }
        if let Some(frames) = doc.get("transRateFrames").and_then(Value::as_f64) {
            let frames = frames as i32;
            *self.trans_rate[level].lock().expect("lock poisoned") = frames;
            self.pipeline.set_trans_rate(level, frames as u32);
        }
        if let Some(mask) = doc.get("nextTransition").and_then(Value::as_u64) {
            let mask = (mask as u8) & pipeline::NEXT_ALL;
            *self.next_transition[level].lock().expect("lock poisoned") = mask;
            self.pipeline.set_next_layers(level, mask);
        }
        if let Some(on) = doc.get("swapOnTransition").and_then(Value::as_bool) {
            *self.swap_on_transition[level].lock().expect("lock poisoned") = on;
            self.pipeline.set_swap_on_transition(level, on);
        }
        if let Some(kind) = doc.get("transType").and_then(Value::as_str).and_then(TransKind::from_name) {
            *self.trans_kind[level].lock().expect("lock poisoned") = kind;
            self.pipeline.set_trans_kind(level, kind);
        }
        // PIP-Presets (Nutzerauftrag 2026-09-04) — reine Buchführung wie
        // "pinnedSenderIds" oben, keine Pipeline-Wirkung (die aktive
        // Anzeige bleibt an `pipEnabled`/`pipSourceSenderId`/`dveBox`
        // oben gebunden, exakt wie vor diesem Feature).
        if let Some(presets) = doc.get("pipPresets").and_then(Value::as_array) {
            let restored: Vec<PipPreset> = presets.iter().filter_map(pipstate::preset_from_json).collect();
            *self.pip_presets[level].lock().expect("lock poisoned") = restored;
        }
        if let Some(id) = doc.get("activePipPresetId").and_then(Value::as_str) {
            *self.active_pip_preset[level].lock().expect("lock poisoned") =
                if id.is_empty() { None } else { Some(id.to_string()) };
        }
    }
}

fn env_or(key: &str, fallback: &str) -> String {
    std::env::var(key).unwrap_or_else(|_| fallback.to_string())
}

#[tokio::main(flavor = "current_thread")]
async fn main() -> Result<(), Box<dyn std::error::Error + Send + Sync>> {
    let label = env_or("OMP_LABEL", "Video Mixer M/E");
    let host = env_or("OMP_HOST", "127.0.0.1");
    let port: u16 = env_or("OMP_PORT", "9360").parse()?;
    let registry_url = env_or("OMP_REGISTRY_URL", "http://127.0.0.1:8010");
    let nats_url = env_or("OMP_NATS_URL", "nats://localhost:4222");
    let domain = env_or("OMP_MXL_DOMAIN", "/dev/shm/omp-mxl");
    let instance_id = std::env::var("OMP_INSTANCE_ID").ok();
    // Kapitel 15 (docs/END-GOAL-FEATURES.md §15.3c): Workflow-Auflösungs-
    // Setting landet hier als OMP_WIDTH/OMP_HEIGHT (orchestrator/internal/
    // workflows/service.go runStart) — ungültige oder fehlende Werte
    // fallen ohne Fehler auf den Node-eigenen Default zurück.
    let width: u32 = env_or("OMP_WIDTH", "")
        .parse()
        .unwrap_or(pipeline::DEFAULT_WIDTH);
    let height: u32 = env_or("OMP_HEIGHT", "")
        .parse()
        .unwrap_or(pipeline::DEFAULT_HEIGHT);
    // Nutzerwunsch 2026-08-14 ("dynamische Anzahl an Mischerebenen... jede
    // mit eigenem Output"): fest bei Workflow-Start, wie OMP_WIDTH/
    // OMP_HEIGHT (Teil 3 verdrahtet ein Workflow-Rollen-Setting dafür,
    // s. UMSETZUNG.md-Plan) — 0/fehlend/ungültig fällt auf 1 zurück, nie
    // ein Fehler.
    let level_count: usize = env_or("OMP_ME_LEVELS", "1").parse().unwrap_or(1).max(1);
    // Kapitel 87: PIP-Slots je Ebene (1–8) und wie viele davon (ab Slot 0) Trapez/Rotation können (`perspective`,
    // rechnet jedes Bild auf Vollbildgröße: nur so viele wie gebraucht).
    let pip_slots: usize = env_or("OMP_PIP_SLOTS", "4").parse().unwrap_or(4).clamp(1, 8);
    let pip_2d_slots: usize = env_or("OMP_PIP_2D_SLOTS", "2").parse().unwrap_or(2).min(pip_slots);

    let sender_ids: Vec<String> = (0..level_count).map(|_| omp_node_sdk::idgen::new_v4()).collect();
    let flow_ids: Vec<String> = (0..level_count).map(|_| omp_node_sdk::idgen::new_v4()).collect();

    // Vorschau-Ausgang (PST), ab Werk aus: kostet je Ebene einen weiteren Ausgang.
    let pst_output = env_or("OMP_MIXER_PST_OUTPUT", "0") == "1";
    let pst_sender_ids: Vec<String> = (0..if pst_output { level_count } else { 0 }).map(|_| omp_node_sdk::idgen::new_v4()).collect();
    let pst_flow_ids: Vec<String> = pst_sender_ids.iter().map(|_| omp_node_sdk::idgen::new_v4()).collect();
    PST_SENDER_IDS.set(pst_sender_ids.clone()).expect("einmal beim Start");

    let (tx, mut rx) = tokio::sync::mpsc::unbounded_channel::<pipeline::Event>();
    let shutdown = Arc::new(AtomicBool::new(false));
    let (ready_tx, ready_rx) = tokio::sync::oneshot::channel();

    // Bugliste 2026-09-25 #7: einmal beim Start ermittelt (kostet bis zu
    // 5s Selbsttest, s. `omp_mediaio::hwaccel`-Moduldoku für den Grund,
    // warum das kein bloßer `ElementFactory::find`-Check ist), nicht pro
    // Pipeline-Neuaufbau.
    let hwaccel = omp_mediaio::hwaccel::HwAccel::probe();
    let stills: pipeline::StillStore = Arc::new(Mutex::new(HashMap::new()));

    let tc_context = match omp_mediaio::mxl::MxlContext::new(&domain).map(Arc::new) {
        Ok(c) => Some(c),
        Err(e) => {
            eprintln!("omp-video-mixer-me: Zeitcode-Ausgang aus — {e}");
            None
        }
    };
    let source_timecodes = tc_context.clone().map(|c| Arc::new(tc::SourceTimecodes::new(c)));
    if let Some(b) = &source_timecodes {
        tc::install(b.clone());
    }
    let pipeline_config = pipeline::Config {
        domain,
        flow_ids: flow_ids.clone(),
        pst_flow_ids: pst_flow_ids.clone(),
        label: label.clone(),
        width,
        height,
        hwaccel,
        stills: stills.clone(),
        pip_slots,
        pip_2d_slots,
    };
    let pipeline_shutdown = shutdown.clone();
    let pipeline_heartbeat = Arc::new(AtomicU64::new(0));
    let pipeline_heartbeat_thread = pipeline_heartbeat.clone();
    let monitor = Arc::new(omp_node_sdk::Monitor::new(omp_node_sdk::MonitorKind::Receiver));
    let monitor_for_pipeline = monitor.clone();
    let pipeline_thread = std::thread::spawn(move || {
        pipeline::run(pipeline_config, tx, pipeline_shutdown, ready_tx, pipeline_heartbeat_thread, monitor_for_pipeline)
    });

    let pipeline_handle = match ready_rx.await {
        Ok(Ok(handle)) => handle,
        Ok(Err(e)) => {
            eprintln!("omp-video-mixer-me: pipeline init failed: {e}");
            return Err(e.into());
        }
        Err(_) => {
            eprintln!("omp-video-mixer-me: pipeline thread ended before reporting readiness");
            return Err("pipeline thread ended before reporting readiness".into());
        }
    };

    let inputs = Arc::new(Mutex::new(Vec::<DiscoveredInput>::new()));
    let keyfill_inputs = Arc::new(Mutex::new(Vec::<DiscoveredKeyFill>::new()));
    let program: PerLevel<Option<String>> = (0..level_count).map(|_| Arc::new(Mutex::new(None))).collect();
    let preset: PerLevel<Option<String>> = (0..level_count).map(|_| Arc::new(Mutex::new(None))).collect();
    let keyer_enabled: PerLevel<bool> = (0..level_count).map(|_| Arc::new(Mutex::new(false))).collect();
    let keyer_source: PerLevel<Option<String>> = (0..level_count).map(|_| Arc::new(Mutex::new(None))).collect();
    let keyer_label: PerLevel<Option<String>> = (0..level_count).map(|_| Arc::new(Mutex::new(None))).collect();
    let pip: PerLevel<LevelPips> = (0..level_count).map(|_| Arc::new(Mutex::new(LevelPips::new(pip_slots, pip_2d_slots, width, height)))).collect();
    let pinned: PerLevel<Vec<String>> = (0..level_count).map(|_| Arc::new(Mutex::new(Vec::new()))).collect();
    let pin_labels: Arc<Mutex<HashMap<String, String>>> = Arc::new(Mutex::new(HashMap::new()));
    let trans_rate: PerLevel<i32> =
        (0..level_count).map(|_| Arc::new(Mutex::new(DEFAULT_TRANS_RATE_FRAMES as i32))).collect();
    let swap_on_transition: PerLevel<bool> = (0..level_count).map(|_| Arc::new(Mutex::new(true))).collect();
    let next_transition: PerLevel<u8> = (0..level_count).map(|_| Arc::new(Mutex::new(pipeline::NEXT_BKGD))).collect();
    let transition_position: PerLevel<f64> = (0..level_count).map(|_| Arc::new(Mutex::new(0.0))).collect();
    let trans_kind: PerLevel<TransKind> = (0..level_count).map(|_| Arc::new(Mutex::new(TransKind::Mix))).collect();
    let pip_presets: PerLevel<Vec<PipPreset>> = (0..level_count).map(|_| Arc::new(Mutex::new(Vec::new()))).collect();
    let active_pip_preset: PerLevel<Option<String>> =
        (0..level_count).map(|_| Arc::new(Mutex::new(None))).collect();

    // Freezes liegen je Mischer-Label im Datenverzeichnis (Instanz-IDs wechseln bei jedem Workflow-Start).
    let freeze_dir = std::env::var("OMP_FREEZE_DIR").map(std::path::PathBuf::from).unwrap_or_else(|_| {
        let base = std::env::var("XDG_DATA_HOME")
            .map(std::path::PathBuf::from)
            .or_else(|_| std::env::var("HOME").map(|h| std::path::PathBuf::from(h).join(".local/share")))
            .unwrap_or_else(|_| std::path::PathBuf::from("/tmp"));
        let safe: String = label.chars().map(|c| if c.is_ascii_alphanumeric() || c == '-' || c == '_' { c } else { '_' }).collect();
        base.join("omp").join("mixer-freezes").join(safe)
    });
    // PGM-Monitor (Kapitel 87): Bild nur auf Abruf; mit OMP_ME_PGM_MONITOR=0 abschaltbar.
    let mut pgm_urls: Vec<String> = Vec::new();
    let mut monitor_heartbeats: Vec<Arc<AtomicU64>> = Vec::new();
    if env_or("OMP_ME_PGM_MONITOR", "1") != "0" {
        match monitor::start(pipeline_handle.clone(), level_count, &host, shutdown.clone()) {
            Ok(list) => {
                for (url, hb) in list {
                    pgm_urls.push(url);
                    monitor_heartbeats.push(hb);
                }
            }
            Err(e) => eprintln!("omp-video-mixer-me: PGM-Monitor aus — {e}"),
        }
    }
    let freezes = freeze::Freezes::load(freeze_dir, width, height, stills.clone(), inputs.clone(), pipeline_handle.clone(), pinned.clone());
    let store: Arc<dyn ParamStore> = Arc::new(MixerStore {
        key_map: Mutex::new(String::new()),
        freezes: freezes.clone(),
        width,
        height,
        inputs: inputs.clone(),
        sender_ids: sender_ids.clone(),
        program: program.clone(),
        preset: preset.clone(),
        program_guard: (0..level_count).map(|_| Arc::new(Mutex::new(None))).collect(),
        keyer_enabled: keyer_enabled.clone(),
        keyfill_inputs: keyfill_inputs.clone(),
        keyer_source: keyer_source.clone(),
        keyer_label: keyer_label.clone(),
        pip: pip.clone(),
        pgm_preview_urls: pgm_urls,
        pinned: pinned.clone(),
        pin_labels: pin_labels.clone(),
        source_names: Mutex::new(HashMap::new()),
        trans_rate: trans_rate.clone(),
        swap_on_transition: swap_on_transition.clone(),
        next_transition: next_transition.clone(),
        trans_kind: trans_kind.clone(),
        transition_position: transition_position.clone(),
        pip_presets: pip_presets.clone(),
        active_pip_preset: active_pip_preset.clone(),
        registry_url: registry_url.clone(),
        pipeline: pipeline_handle.clone(),
        monitor: monitor.clone(),
    });

    // Port-Label "PGM"/"PGM {n}" (Nutzerfund 2026-07-16, §22 Flow-Editor-
    // Lesbarkeit, erweitert 2026-08-14 um mehrere Ebenen): der generische
    // "<Label> Sender N" verriet an der Kachel nicht, dass dieser Ausgang
    // der Programm-Bus ist. Ein Sender je Ebene (Nutzerwunsch: "jede
    // Mischerebene soll eigenen Output erzeugen").
    let tc_flow_ids: Vec<String> = (0..level_count).map(|_| omp_node_sdk::idgen::new_v4()).collect();
    let mut tc_senders: Vec<SenderSpec> = Vec::new();
    if let (Some(ctx), Some(src)) = (&tc_context, &source_timecodes) {
        for (level, flow_id) in tc_flow_ids.iter().enumerate() {
            let name = if level_count <= 1 { "PGM".to_string() } else { format!("PGM {}", level + 1) };
            match omp_mediaio::mxl::MxlDataOutput::new(ctx.clone(), flow_id, &format!("{label} {name} Zeitcode"), &label, pipeline::FRAMERATE_NUMERATOR, pipeline::FRAMERATE_DENOMINATOR) {
                Ok(out) => {
                    // geschrieben wird vom Video-Schreiber-Hook der Ebene (derselbe Grain-Index wie das Bild), s. `tc.rs`
                    src.add_output(Arc::new(out), program[level].clone());
                    tc_senders.push(SenderSpec {
                        transport: Some(TRANSPORT_MXL.to_string()),
                        flow: Some(FlowSpec::Data {
                            id: Some(flow_id.clone()),
                            grain_rate_numerator: pipeline::FRAMERATE_NUMERATOR,
                            grain_rate_denominator: pipeline::FRAMERATE_DENOMINATOR,
                            did_sdid: vec![(omp_mediaio::anc::DID_ATC, omp_mediaio::anc::SDID_ATC)],
                        }),
                        label: Some(format!("{name} Zeitcode (ANC)")),
                        ..Default::default()
                    });
                }
                Err(e) => eprintln!("omp-video-mixer-me: Zeitcode-Ausgang {name} aus — {e}"),
            }
        }
    }

    let mut senders: Vec<SenderSpec> = sender_ids
        .iter()
        .zip(flow_ids.iter())
        .enumerate()
        .map(|(level, (sender_id, flow_id))| SenderSpec {
            id: Some(sender_id.clone()),
            transport: Some(TRANSPORT_MXL.to_string()),
            flow: Some(FlowSpec::Video {
                id: Some(flow_id.clone()),
                frame_width: width,
                frame_height: height,
                grain_rate_numerator: pipeline::FRAMERATE_NUMERATOR,
                grain_rate_denominator: pipeline::FRAMERATE_DENOMINATOR,
            }),
            label: Some(if level_count <= 1 { "PGM".to_string() } else { format!("PGM {}", level + 1) }),
            ..Default::default()
        })
        .collect();
    senders.extend(pst_sender_ids.iter().zip(&pst_flow_ids).enumerate().map(|(level, (sender_id, flow_id))| SenderSpec {
        id: Some(sender_id.clone()),
        transport: Some(TRANSPORT_MXL.to_string()),
        flow: Some(FlowSpec::Video {
            id: Some(flow_id.clone()),
            frame_width: width,
            frame_height: height,
            grain_rate_numerator: pipeline::FRAMERATE_NUMERATOR,
            grain_rate_denominator: pipeline::FRAMERATE_DENOMINATOR,
        }),
        label: Some(if level_count <= 1 { "PST".to_string() } else { format!("PST {}", level + 1) }),
        ..Default::default()
    }));
    senders.extend(tc_senders);

    let handle = omp_node_sdk::start(
        NodeConfig {
            label,
            host,
            port,
            registry_url: registry_url.clone(),
            nats_url,
            senders,
            receivers: vec![],
            instance_id,
            // "media-ready" über PipelineHandle::media_ready()
            // (ARCHITECTURE.md §5 Punkt 6, UMSETZUNG.md D5-prep-2).
            media_ready: {
                let pipeline = pipeline_handle.clone();
                omp_node_sdk::MediaReadySource::Probe(Arc::new(move || pipeline.media_ready()))
            },
        },
        store,
    )
    .await?;

    // omp_node_sdk::liveness::LivenessMonitor (docs/decisions.md
    // Nachtrag 130/131).
    handle.register_worker("pipeline", pipeline_heartbeat);
    for (i, hb) in monitor_heartbeats.into_iter().enumerate() {
        handle.register_worker(&format!("pgm-monitor-accept-{}", i + 1), hb);
    }

    // Sender→Device→Node-Auflösung fürs Tally-Event (`omp.tally.<node_id>`,
    // C10-Moduldoku `pipeline.rs`): pro `device_id` höchstens einmal
    // abgefragt, danach aus dem Cache bedient — Devices/Nodes ändern sich
    // nicht, solange derselbe Prozess läuft (der jeweilige `omp-source`
    // müsste dafür neu starten, was ohnehin eine neue `device_id` erzeugt).
    let node_id_cache: Arc<Mutex<HashMap<String, String>>> = Arc::new(Mutex::new(HashMap::new()));

    let discovery = discovery_loop(
        registry_url.clone(),
        sender_ids,
        pipeline_handle,
        freezes.clone(),
        keyfill_inputs,
        source_timecodes,
        pinned.clone(),
        pin_labels.clone(),
    );

    let events = handle_events(
        &mut rx,
        &handle,
        registry_url,
        node_id_cache,
        inputs,
        program,
        preset,
        keyer_enabled,
        pip,
        transition_position,
        freezes,
    );

    tokio::select! {
        _ = tokio::signal::ctrl_c() => {
            eprintln!("omp-video-mixer-me: shutdown requested");
        }
        _ = events => {
            eprintln!("omp-video-mixer-me: pipeline thread ended");
        }
        _ = discovery => {
            eprintln!("omp-video-mixer-me: discovery loop ended");
        }
    }

    shutdown.store(true, Ordering::Relaxed);
    let _ = pipeline_thread.join();

    Ok(())
}

/// Löst `device_id` zu `node_id` auf und veröffentlicht das Tally-Event —
/// wird per `tokio::spawn` als EIGENE, losgelöste Task gestartet (nicht
/// `.await`et), s. `handle_events`-Aufrufstelle. Deshalb ausschließlich
/// EIGENE (nicht geliehene) Werte als Parameter — Voraussetzung für eine
/// `'static`-Task.
///
/// Bugfund 2026-09-28, zwei Teile, beide live root-caused statt geraten
/// (Nutzermeldung "Sender X hat permanent Tally", dann Folgemeldung "die
/// Knöpfe hängen jetzt"):
///
/// **Teil 1 (Freeze):** `handle_events` verarbeitet Ereignisse streng
/// sequentiell (`while let Some(event) = rx.recv().await`) — ein
/// hängender Registry-Lookup ODER NATS-`flush()` (`Publisher::
/// publish_tally` hat selbst kein Timeout) fror dadurch die GESAMTE
/// Schleife für immer ein: jedes folgende `ProgramChanged`-Ereignis (und
/// damit `program_l`/Tally, die einzigen nach außen sichtbaren Programm-
/// /Tally-Zustände) blieb für immer eingefroren, obwohl die Pipeline
/// selbst (eigener Thread, `pipeline::run()`) weiterhin korrekt intern
/// umschaltete — per Debug-Instrumentierung bestätigt: nach dem
/// allerersten echten Tally-Publish beim Start blieb `handle_events` für
/// den Rest der Sitzung bei JEDEM weiteren Kommando stumm.
///
/// **Teil 2 (Lag statt Freeze):** die erste Behebung wickelte diese
/// Funktion noch MIT `.await` UND einem 3s-Timeout direkt in
/// `handle_events` ab — behob den Freeze, aber jeder Tally-Publish
/// schlägt auf diesem Host tatsächlich JEDES Mal fehl (Ursache noch
/// offen, vermutlich ein hängender NATS-`flush()` — Registry-Lookup ist
/// live auf <50ms gemessen), lief also JEDES Mal in die vollen 3
/// Sekunden — bei zwei Aufrufen je Umschaltung (Tally AUS für die alte,
/// AN für die neue Quelle) macht das bis zu 6 Sekunden BLOCKIERTE
/// Wartezeit vor dem nächsten verarbeiteten Kommando: aus "eingefroren"
/// wurde "spürbar träge", Nutzermeldung "die Knöpfe hängen jetzt".
/// Endgültiger Fix: `tokio::spawn` statt `.await` — `handle_events`
/// aktualisiert `program_l` weiterhin SOFORT und verarbeitet sofort
/// danach das nächste Kommando, der (weiterhin per 3s-Timeout
/// begrenzte) Tally-Versuch läuft komplett unabhängig im Hintergrund.
/// Schlägt er fehl, bleibt nur die Tally-Anzeige im Flow Editor falsch —
/// nie mehr die eigentliche Programm-Umschaltung.
async fn resolve_and_publish_tally(
    registry_url: String,
    device_id: String,
    cache: Arc<Mutex<HashMap<String, String>>>,
    handle: omp_node_sdk::NodeHandle,
    on: bool,
) {
    let work = async {
        if let Some(node_id) = resolve_node_id(&registry_url, &device_id, &cache).await {
            handle.publish_tally(&node_id, on).await;
        }
    };
    if tokio::time::timeout(Duration::from_secs(3), work).await.is_err() {
        eprintln!("omp-video-mixer-me: tally publish for device {device_id} (on={on}) timed out after 3s, giving up for this event");
    }
}

/// Löst `device_id` per IS-04-Query-API zu `node_id` auf (gecacht) — nötig,
/// weil die Sender-Liste (`discovery_loop`) nur `device_id` liefert, das
/// Tally-Event aber die Node-Kachel im Graph adressieren muss.
async fn resolve_node_id(
    registry_url: &str,
    device_id: &str,
    cache: &Arc<Mutex<HashMap<String, String>>>,
) -> Option<String> {
    if let Some(cached) = cache.lock().expect("lock poisoned").get(device_id) {
        return Some(cached.clone());
    }
    let registry = RegistryClient::new(registry_url.to_string());
    let device_id = device_id.to_string();
    let result =
        tokio::task::spawn_blocking(move || registry.get_device(&device_id)).await;
    match result {
        Ok(Ok(device)) => {
            cache
                .lock()
                .expect("lock poisoned")
                .insert(device.id.clone(), device.node_id.clone());
            Some(device.node_id)
        }
        Ok(Err(e)) => {
            eprintln!("omp-video-mixer-me: get_device failed: {e}");
            None
        }
        Err(e) => {
            eprintln!("omp-video-mixer-me: get_device task panicked: {e}");
            None
        }
    }
}

#[allow(clippy::too_many_arguments)]
async fn handle_events(
    rx: &mut tokio::sync::mpsc::UnboundedReceiver<pipeline::Event>,
    handle: &omp_node_sdk::NodeHandle,
    registry_url: String,
    node_id_cache: Arc<Mutex<HashMap<String, String>>>,
    // Derselbe Arc wie `MixerStore.inputs`/`discovery_loop` — für die
    // Sender→Device-Auflösung beim Tally-Publish gebraucht.
    inputs: Arc<Mutex<Vec<DiscoveredInput>>>,
    program: PerLevel<Option<String>>,
    preset: PerLevel<Option<String>>,
    keyer_enabled: PerLevel<bool>,
    pip: PerLevel<LevelPips>,
    transition_position: PerLevel<f64>,
    freezes: Arc<freeze::Freezes>,
) {
    while let Some(event) = rx.recv().await {
        match event {
            pipeline::Event::FreezeCaptured { id, result } => {
                let f = freezes.clone();
                let message = tokio::task::spawn_blocking(move || f.on_captured(&id, result)).await.ok().flatten();
                if let Some(m) = message {
                    eprintln!("omp-video-mixer-me: {m}");
                    handle.publish_alert(m).await;
                }
            }
            pipeline::Event::Error(message) => {
                // Fehlercode [OMP-nnnn] voranstellen, wenn die Meldung einem Katalogeintrag entspricht (Kap. 72.8)
                let message = omp_node_sdk::errcode::tag(&message);
                eprintln!("omp-video-mixer-me: pipeline error: {message}");
                handle.publish_alert(message).await;
            }
            pipeline::Event::Info(message) => {
                println!("omp-video-mixer-me: pipeline info: {message}");
                handle.publish_alert(message).await;
            }
            pipeline::Event::ProgramChanged { level, previous, current } => {
                let Some(program_l) = program.get(level) else { continue };
                *program_l.lock().expect("lock poisoned") = current.clone();
                let device_id_of = |sender_id: &str| -> Option<String> {
                    inputs
                        .lock()
                        .expect("lock poisoned")
                        .iter()
                        .find(|i| i.sender_id == sender_id)
                        .map(|i| i.device_id.clone())
                        .filter(|d| !d.is_empty()) // Freezes haben kein Gerät/keine Tally-Node
                };
                // Nutzerwunsch 2026-08-14 ("mehrere Mischerebenen"):
                // Tally-AUS für `prev_sender` nur, wenn KEINE andere
                // Ebene ihn noch als Programm führt — sonst würde z. B.
                // ein Cut auf Ebene 2 weg von Quelle X das Tally-Licht
                // von X löschen, obwohl Ebene 1 X immer noch sendet.
                if let Some(prev_sender) = &previous {
                    if Some(prev_sender) != current.as_ref()
                        && !program.iter().enumerate().any(|(i, p)| {
                            i != level && p.lock().expect("lock poisoned").as_deref() == Some(prev_sender.as_str())
                        })
                    {
                        if let Some(device_id) = device_id_of(prev_sender) {
                            tokio::spawn(resolve_and_publish_tally(registry_url.clone(), device_id, node_id_cache.clone(), handle.clone(), false));
                        }
                    }
                }
                if let Some(cur_sender) = &current {
                    if let Some(device_id) = device_id_of(cur_sender) {
                        tokio::spawn(resolve_and_publish_tally(registry_url.clone(), device_id, node_id_cache.clone(), handle.clone(), true));
                    }
                }
            }
            pipeline::Event::PresetChanged { level, preset: sender_id } => {
                if let Some(p) = preset.get(level) {
                    *p.lock().expect("lock poisoned") = sender_id;
                }
            }
            pipeline::Event::DveBoxChanged { level, slot, pose } => {
                if let Some(st) = pip.get(level).and_then(|p| p.lock().expect("lock poisoned").slots.get_mut(slot).map(|s| s.pose = pose)) {
                    let _ = st;
                }
            }
            pipeline::Event::PipZChanged { level, slot, z } => {
                if let Some(p) = pip.get(level) {
                    if let Some(st) = p.lock().expect("lock poisoned").slots.get_mut(slot) {
                        st.z = z;
                    }
                }
            }
            pipeline::Event::KeyerChanged { level, enabled } => {
                if let Some(e) = keyer_enabled.get(level) {
                    *e.lock().expect("lock poisoned") = enabled;
                }
            }
            pipeline::Event::PipChanged { level, slot, enabled } => {
                if let Some(p) = pip.get(level) {
                    if let Some(st) = p.lock().expect("lock poisoned").slots.get_mut(slot) {
                        st.enabled = enabled;
                    }
                }
            }
            pipeline::Event::TransitionPositionChanged { level, position } => {
                if let Some(p) = transition_position.get(level) {
                    *p.lock().expect("lock poisoned") = position;
                }
            }
        }
    }
}

/// Splittet einen Grouphint-Tag-Wert (`"<group>:<role>[:<scope>]"`) in
/// `(group, role)` — identisch zu `omp-switcher`/`omp-multiviewer`s
/// gleichnamiger Funktion, bewusst dupliziert statt geteilt.
fn parse_grouphint(value: &str) -> Option<(&str, &str)> {
    let mut parts = value.splitn(3, ':');
    let group = parts.next()?;
    let role = parts.next()?;
    Some((group, role))
}

/// Ob `s` selbst ein Lowres-Begleit-Sender ist (Rolle `low`) — solche
/// Sender bekommen keinen eigenen Eingangs-Button in der Kreuzschiene
/// (auch wenn dieser Node ihre Lowres-Flows seit 2026-07-23, s.
/// `pipeline.rs`-Moduldoku "Kapitel 15 Teil 3 (Rest 2) rückgebaut", nie
/// mehr selbst liest).
fn is_lowres_companion(s: &Sender) -> bool {
    s.tags
        .get(GROUPHINT_TAG)
        .map(|values| values.iter().any(|v| matches!(parse_grouphint(v), Some((_, "low")))))
        .unwrap_or(false)
}

/// Ein Discovery-Durchlauf (blockierend, s. `spawn_blocking`-Aufrufer):
/// gleicher Filter-Stil wie zuvor (`transport==MXL`, `format==video`,
/// eigener Sender ausgeschlossen — seit `omp-audio-mixer`, `UMSETZUNG.md`
/// C11, melden auch Audio-Nodes MXL-Sender an, nur `transport==MXL`
/// filtern würde versuchen, deren Flow als Video-Eingang zu öffnen).
fn discover(
    registry: &RegistryClient,
    // Nachtrag 2026-08-14 ("Mastereben braucht feste Buttons für die
    // Ausgänge der anderen Ebenen, wie bei einem Hardware-Bildmischer mit
    // mehreren M/E-Bänken"): die eigenen PGM-Ausgänge dieses Nodes werden
    // HIER nicht mehr ausgeschlossen — nur `discover_keyfill` unten
    // filtert sie weiterhin komplett heraus (der eigene PGM-Ausgang taugt
    // nicht als DSK-Fill/Key-Quelle). Die Selbstreferenz EINER Ebene auf
    // sich selbst wird stattdessen erst beim Lesen gefiltert
    // (`level_get`s "crosspoint.inputs"-Zweig, per `sender_ids[level]`).
    //
    // **Root-Cause-Fund Bugliste 2026-09-25 #5** ("Video-Mixer M/E
    // braucht 130% CPU selbst wenn er nur schwarz als Quelle hat"): die
    // obige Nichtausschluss-Regel gilt WORTWÖRTLICH auch bei genau EINER
    // Ebene (`level_count == 1`, der Standardfall laut Moduldoku
    // `pipeline.rs` — "entspricht exakt dem alten Ein-Ebenen-Verhalten")
    // — dort gibt es aber gar keine "ANDERE Ebene", die diesen Sender
    // sinnvoll als Eingang lesen könnte: die einzige Ebene liest dann
    // schlicht ihren EIGENEN PGM-Ausgang zurück, `build()`s "ein Zweig
    // pro entdeckter Quelle" baut dafür einen VOLLEN, dauerhaft aktiven
    // `MxlVideoInput`-Reader+Konvertierungskette+`tee`-Zweig auf, der nie
    // auswählbar ist (von der API-Ebene aus gefiltert) und nie irgendeinen
    // Zweck erfüllt — reine Verschwendung. Bei mehreres Ebenen
    // (`own_sender_ids.len() > 1`) bleibt das Verhalten UNVERÄNDERT (echtes
    // Mastereben-Routing braucht die Sichtbarkeit fremder eigener
    // Ausgänge weiterhin).
    own_sender_ids: &[String],
) -> Result<(Vec<DiscoveredInput>, Vec<DiscoveredKeyFill>, HashMap<String, String>), String> {
    let senders = registry.list_senders().map_err(|e| e.to_string())?;
    let exclude_own_from_inputs = own_sender_ids.len() <= 1;

    let mut discovered = Vec::new();
    for s in &senders {
        if s.transport != TRANSPORT_MXL || is_lowres_companion(s) {
            continue;
        }
        // Die eigene Vorschau ist nie ein Eingang (Schleife auf sich selbst).
        if PST_SENDER_IDS.get().is_some_and(|ids| ids.contains(&s.id)) {
            continue;
        }
        if exclude_own_from_inputs && own_sender_ids.iter().any(|id| id == &s.id) {
            continue;
        }
        let Some(flow_id) = &s.flow_id else { continue };
        let Ok(info) = registry.get_flow_info(flow_id) else { continue };
        if info.format != is04::FORMAT_VIDEO {
            continue;
        }

        discovered.push(DiscoveredInput {
            format: info.video,
            sender_id: s.id.clone(),
            label: s.label.clone(),
            flow_id: flow_id.clone(),
            device_id: s.device_id.clone(),
        });
    }
    let timecodes = discover_timecodes(&senders, &discovered);
    Ok((discovered, discover_keyfill(&senders, own_sender_ids), timecodes))
}

/// Zeitcode-Sender (Label „… Zeitcode (ANC)“, Daten-Flow) je Quelle: Video-Sender-ID → Flow-ID des Zeitcode-Senders am selben Gerät.
fn discover_timecodes(senders: &[Sender], inputs: &[DiscoveredInput]) -> HashMap<String, String> {
    let mut by_device: HashMap<&str, &str> = HashMap::new();
    for s in senders {
        if s.transport == TRANSPORT_MXL && s.label.ends_with("Zeitcode (ANC)") && let Some(flow) = &s.flow_id {
            by_device.insert(s.device_id.as_str(), flow.as_str());
        }
    }
    inputs.iter().filter_map(|i| Some((i.sender_id.clone(), by_device.get(i.device_id.as_str())?.to_string()))).collect()
}

/// Findet Fill+Key-Senderpaare je NMOS-Device (Keyer-DSK-Kandidaten, s.
/// `pipeline::DiscoveredKeyFill`-Doku) in einer bereits abgerufenen
/// Sender-Liste — arbeitet bewusst auf demselben `senders`-Schnappschuss
/// wie die Crosspoint-Eingangs-Erkennung oben (ein `list_senders()`-Ruf
/// pro Poll reicht). Namenskonvention exakt wie von `omp-ograf`
/// veröffentlicht: `"<Label> Fill"` + `"<Label> Key"` auf demselben
/// `device_id` (die dritte, `"<Label> Fill Lowres"`, ist bewusst
/// ausgeschlossen — nur eine reine Vorschau, s. `omp-ograf`s Kapitel-15-
/// Teil-4-Moduldoku).
/// Sender der eigenen Vorschau-Ausgänge (PST), beim Start gesetzt.
static PST_SENDER_IDS: std::sync::OnceLock<Vec<String>> = std::sync::OnceLock::new();

fn discover_keyfill(senders: &[Sender], own_sender_ids: &[String]) -> Vec<DiscoveredKeyFill> {
    let mut by_device: HashMap<&str, Vec<&Sender>> = HashMap::new();
    for s in senders {
        if PST_SENDER_IDS.get().is_some_and(|ids| ids.contains(&s.id)) {
            continue;
        }
        if s.transport != TRANSPORT_MXL || own_sender_ids.iter().any(|id| id == &s.id) {
            continue;
        }
        by_device.entry(s.device_id.as_str()).or_default().push(s);
    }

    let mut result = Vec::new();
    for (device_id, group) in by_device {
        let fill = group.iter().find(|s| s.label.ends_with(" Fill"));
        let key = group.iter().find(|s| s.label.ends_with(" Key"));
        let (Some(fill), Some(key)) = (fill, key) else { continue };
        let (Some(fill_flow_id), Some(key_flow_id)) = (&fill.flow_id, &key.flow_id) else { continue };
        let label = fill.label.strip_suffix(" Fill").unwrap_or(&fill.label).to_string();
        result.push(DiscoveredKeyFill {
            device_id: device_id.to_string(),
            label,
            fill_sender_id: fill.id.clone(),
            fill_flow_id: fill_flow_id.clone(),
            key_sender_id: key.id.clone(),
            key_flow_id: key_flow_id.clone(),
        });
    }
    result
}

/// Wie bei `omp-switcher` (C7): pollt alle 2s die IS-04-Query-API nach
/// MXL-Sendern, filtert den eigenen Sender heraus. Zusätzlich zu C7:
/// nimmt `device_id` mit (für die Tally-Node-Auflösung, s. o.).
///
/// Aktiviert seit 2026-07-23 (s. `pipeline.rs`-Moduldoku "Kapitel 15 Teil
/// 3 (Rest 2) rückgebaut") KEINE Lowres-Begleit-Sender mehr — dieser Node
/// liest nie mehr etwas anderes als die Highres-Flows seiner Eingänge,
/// die frühere `activateLowresPreview`/`releaseLowresPreview`-Buchführung
/// entfällt ersatzlos.
async fn discovery_loop(
    registry_url: String,
    own_sender_ids: Vec<String>,
    pipeline: pipeline::PipelineHandle,
    freezes: Arc<freeze::Freezes>,
    keyfill_inputs: Arc<Mutex<Vec<DiscoveredKeyFill>>>,
    source_timecodes: Option<Arc<tc::SourceTimecodes>>,
    pinned: PerLevel<Vec<String>>,
    pin_labels: Arc<Mutex<HashMap<String, String>>>,
) {
    let registry = RegistryClient::new(registry_url);
    let mut interval = tokio::time::interval(Duration::from_secs(2));

    loop {
        interval.tick().await;
        let registry_for_poll = registry.clone();
        let own_sender_ids_for_poll = own_sender_ids.clone();
        let result =
            tokio::task::spawn_blocking(move || discover(&registry_for_poll, &own_sender_ids_for_poll)).await;

        let (discovered, discovered_keyfill, timecodes) = match result {
            Ok(Ok(discovered)) => discovered,
            Ok(Err(e)) => {
                eprintln!("omp-video-mixer-me: discovery poll failed: {e}");
                continue;
            }
            Err(e) => {
                eprintln!("omp-video-mixer-me: discovery poll task panicked: {e}");
                continue;
            }
        };
        if let Some(t) = &source_timecodes {
            t.sync(&timecodes);
        }
        *keyfill_inputs.lock().expect("lock poisoned") = discovered_keyfill.clone();
        pipeline.set_keyfill_inputs(discovered_keyfill);

        let seen: Vec<(String, String)> = discovered.iter().map(|i| (i.sender_id.clone(), i.label.clone())).collect();
        for level_pins in &pinned {
            let mut p = level_pins.lock().expect("lock poisoned");
            let mut labels = pin_labels.lock().expect("lock poisoned");
            for (old, new) in repin_by_label(&mut p, &mut labels, &seen) {
                println!("omp-video-mixer-me: angeheftete Quelle neu zugeordnet (Sender neu gestartet): {old} → {new}");
            }
        }

        // Registry-Quellen + Freezes (Standbilder) zusammen als Eingänge.
        freezes.publish(Some(discovered));
    }
}

/// Startet eine Quelle neu (z. B. ein Kanal-Player), meldet sie sich mit einer NEUEN Sender-ID an — ihre Taste verschwand
/// dann von der Kreuzschiene, weil die Pin-Liste die alte ID hielt. Eine angeheftete ID, die nicht mehr angeboten wird, geht
/// deshalb auf die Quelle mit demselben Label über (nur wenn das Label eindeutig ist und die neue ID nicht schon angeheftet ist).
/// Rückgabe: die Umzüge (alt, neu).
fn repin_by_label(pinned: &mut [String], labels: &mut HashMap<String, String>, inputs: &[(String, String)]) -> Vec<(String, String)> {
    for (id, label) in inputs {
        if pinned.contains(id) {
            labels.insert(id.clone(), label.clone());
        }
    }
    let mut moved = Vec::new();
    for i in 0..pinned.len() {
        if inputs.iter().any(|(id, _)| *id == pinned[i]) {
            continue;
        }
        let Some(label) = labels.get(&pinned[i]).cloned() else { continue };
        let mut same = inputs.iter().filter(|(_, l)| *l == label);
        let (Some((new_id, _)), None) = (same.next(), same.next()) else { continue };
        if pinned.contains(new_id) {
            continue;
        }
        // Altes Label bleibt stehen: andere Ebenen können dieselbe alte ID angeheftet haben.
        let old = std::mem::replace(&mut pinned[i], new_id.clone());
        labels.insert(new_id.clone(), label);
        moved.push((old, new_id.clone()));
    }
    moved
}

#[cfg(test)]
mod repin_tests {
    use super::*;

    fn inp(v: &[(&str, &str)]) -> Vec<(String, String)> {
        v.iter().map(|(a, b)| (a.to_string(), b.to_string())).collect()
    }

    #[test]
    fn restarted_source_keeps_its_pin_and_position() {
        let mut pinned = vec!["a1".to_string(), "b1".to_string()];
        let mut labels = HashMap::new();
        repin_by_label(&mut pinned, &mut labels, &inp(&[("a1", "Player A Sender"), ("b1", "Player B Sender")]));
        // Neustart: beide verschwinden kurz, dann kommen sie mit neuen IDs zurück.
        assert!(repin_by_label(&mut pinned, &mut labels, &inp(&[])).is_empty());
        let moved = repin_by_label(&mut pinned, &mut labels, &inp(&[("b2", "Player B Sender"), ("a2", "Player A Sender")]));
        assert_eq!(pinned, vec!["a2", "b2"]);
        assert_eq!(moved.len(), 2);
    }

    #[test]
    fn labels_from_a_saved_state_carry_pins_across_a_workflow_restart() {
        // Nach dem Workflow-Neustart kennt der Mischer die alten IDs nur aus dem gesicherten Zustand (`pinnedLabels`).
        let mut labels: HashMap<String, String> = [("a1".to_string(), "Player A Sender".to_string())].into();
        let mut level1 = vec!["a1".to_string()];
        let mut level2 = vec!["a1".to_string()];
        let seen = inp(&[("a9", "Player A Sender")]);
        repin_by_label(&mut level1, &mut labels, &seen);
        repin_by_label(&mut level2, &mut labels, &seen);
        assert_eq!((level1, level2), (vec!["a9".to_string()], vec!["a9".to_string()]));
    }

    #[test]
    fn ambiguous_or_unknown_labels_are_left_alone() {
        let mut pinned = vec!["x1".to_string()];
        let mut labels = HashMap::new();
        repin_by_label(&mut pinned, &mut labels, &inp(&[("x1", "Kamera")]));
        repin_by_label(&mut pinned, &mut labels, &inp(&[("x2", "Kamera"), ("x3", "Kamera")]));
        assert_eq!(pinned, vec!["x1"]);
        let mut never_seen = vec!["y1".to_string()];
        repin_by_label(&mut never_seen, &mut HashMap::new(), &inp(&[("y2", "Kamera")]));
        assert_eq!(never_seen, vec!["y1"]);
    }
}

#[cfg(test)]
mod pip_arg_tests {
    use super::*;

    #[test]
    fn opt_box_args_needs_all_four_fields() {
        let mut args = serde_json::Map::new();
        for (k, v) in [("startX", 1), ("startY", 2), ("startWidth", 3)] {
            args.insert(k.into(), serde_json::json!(v));
        }
        assert_eq!(opt_box_args(&args, "start"), None);
        args.insert("startHeight".into(), serde_json::json!(4));
        assert_eq!(opt_box_args(&args, "start"), Some(PipPose::from_box(&DveBox { x: 1, y: 2, width: 3, height: 4 })));
        assert_eq!(opt_box_args(&args, "end"), None);
    }

    #[test]
    fn slot_arg_defaults_and_rejects_garbage() {
        let mut args = serde_json::Map::new();
        assert_eq!(slot_arg(&args), None);
        args.insert("slot".into(), serde_json::json!(2));
        assert_eq!(slot_arg(&args), Some(2));
        args.insert("slot".into(), serde_json::json!(-1));
        assert_eq!(slot_arg(&args), None);
    }
}

#[cfg(test)]
mod key_map_tests {
    #[test]
    fn key_map_accepts_only_small_flat_objects() {
        assert_eq!(super::parse_key_map(""), Some(String::new()));
        assert_eq!(super::parse_key_map("{}"), Some(String::new()));
        assert_eq!(super::parse_key_map(r#"{"cut":"Enter","dsk":""}"#), Some(r#"{"cut":"Enter","dsk":""}"#.to_string()));
        assert_eq!(super::parse_key_map("[1]"), None);
        assert_eq!(super::parse_key_map(r#"{"cut":1}"#), None);
        assert_eq!(super::parse_key_map(r#"{"cut":"<script>"}"#), None);
    }
}
