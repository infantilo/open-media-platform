//! omp-radio-automation (Radio, Kapitel 89/RB4): spielt einen Log über den Segue-Player ab. Der Node plant die Übergänge aus den
//! Marken (`omp_playout_core::segue`), schickt die Stimmen rechtzeitig (Vorlauf) mit `startAt` auf TAI an den Segue-Player und führt
//! ein As-Run. Kein Medien-I/O; Fernaufrufe laufen über den Orchestrator-Proxy (wie `omp-playout-automation`).

mod air;
mod autoload;
mod breaks;
/// Mischlogik des Segue-Players unverändert eingebunden: „Sendequalität prüfen“ rechnet mit exakt demselben Code wie die Sendung.
#[path = "../../omp-segue-player/src/mix.rs"]
#[allow(dead_code)]
mod mix;
mod runner;
mod segue_api;
mod uibundle;

use std::collections::{BTreeMap, HashMap, VecDeque};
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use omp_node_sdk::is04::RegistryClient;
use omp_node_sdk::{Descriptor, InvokeError, MethodArg, MethodSpec, NodeConfig, ParamSpec, ParamStore, ParamType, RawResponse, SetError};
use omp_playout_core::remote::{self, OrchestratorAuth, ProxyClient};
use omp_playout_core::backtime;
use omp_playout_core::segue::{Config, Placed};
use serde_json::{Value, json};

use runner::{Log, PlayCall};

fn tai_now_ns() -> u64 {
    let mut ts = libc::timespec { tv_sec: 0, tv_nsec: 0 };
    // SAFETY: gültiger Zeiger auf eine lokale timespec
    unsafe { libc::clock_gettime(libc::CLOCK_TAI, &mut ts) };
    ts.tv_sec as u64 * 1_000_000_000 + ts.tv_nsec as u64
}

/// Unterschied TAI − Wanduhr in ns (für die Anzeige in Ortszeit und Startzeiten „um 14:00“).
fn tai_offset_ns() -> i128 {
    let mut ts = libc::timespec { tv_sec: 0, tv_nsec: 0 };
    // SAFETY: gültiger Zeiger auf eine lokale timespec
    unsafe { libc::clock_gettime(libc::CLOCK_REALTIME, &mut ts) };
    tai_now_ns() as i128 - (ts.tv_sec as i128 * 1_000_000_000 + ts.tv_nsec as i128)
}

/// Ansicht für das Bedienfeld: Zustand, Plan je Element (Beginn/Ende in ms ab Logstart), gesendet-Markierung, Startzeit in Wanduhr-ms.
fn view_json(r: &Run) -> Value {
    let off = tai_offset_ns();
    let now_unix_ms = ((tai_now_ns() as i128 - off) / 1_000_000) as i64;
    let unix = |tai: u64| ((tai as i128 - off) / 1_000_000) as i64;
    let elapsed = r.elapsed_ms(tai_now_ns());
    // Während einer offenen Unterbrechung wandert der rechnerische Beginn mit: die angezeigten Zeiten stimmen, falls sie jetzt endete.
    let start_unix_ms = match (r.hold_ms, r.start_tai_ns) {
        (_, 0) => 0,
        (Some(h), _) => now_unix_ms - h,
        (None, s) => unix(s),
    };
    let items: Vec<Value> = r
        .placed
        .iter()
        .enumerate()
        .map(|(i, p)| {
            let it = r.log.as_ref().and_then(|l| l.items.get(i));
            json!({"index": i, "id": p.id, "kind": it.map(|x| x.kind), "file": it.map(|x| x.file.clone()), "startMs": p.start_ms, "endMs": p.end_ms, "nextStartMs": p.next_start_ms,
                   "fadeInMs": p.fade_in_ms, "fadeOutMs": p.fade_out_ms, "stopAtMs": p.stop_at_ms, "sent": r.sent.contains_key(&i)})
        })
        .collect();
    let now_tai = tai_now_ns();
    let carts: Vec<Value> = r
        .carts
        .iter()
        .enumerate()
        .map(|(i, c)| {
            let playing = r.cart_fired.get(&i).is_some_and(|f| c.duration_ms > 0 && now_tai < f.start_tai_ns + c.duration_ms as u64 * 1_000_000);
            let elapsed = r.cart_fired.get(&i).map(|f| (now_tai.saturating_sub(f.start_tai_ns) / 1_000_000) as i64).unwrap_or(0);
            json!({"index": i, "label": c.label, "color": c.color, "file": c.file, "durationMs": c.duration_ms, "gainDb": c.gain_db, "playing": playing, "elapsedMs": if playing { elapsed } else { 0 }})
        })
        .collect();
    let presets: Vec<Value> = r
        .presets
        .iter()
        .map(|p| {
            let mut v = serde_json::to_value(p).unwrap_or_default();
            match breaks::lengths(p, &r.files) {
                Ok((l, notes)) => {
                    v["ready"] = json!(true);
                    v["lengthMs"] = json!(l.jingle_in + l.body + l.jingle_out);
                    v["problem"] = json!(notes.join("; "));
                }
                Err(e) => {
                    v["ready"] = json!(false);
                    v["problem"] = json!(e);
                }
            }
            v
        })
        .collect();
    let pending: Vec<Value> = r
        .pending
        .iter()
        .map(|p| json!({"uid": p.uid, "label": r.preset(&p.preset_id).map(|x| x.label.clone()), "kind": r.preset(&p.preset_id).map(|x| x.kind.clone()), "music": p.at_tai_ns.is_none(), "auto": p.auto, "atUnixMs": unix(r.due_at(p, now_tai))}))
        .collect();
    let active = r.active.as_ref().map(|a| {
        json!({"uid": a.uid, "label": a.preset.label, "kind": a.preset.kind, "text": a.preset.text, "mode": a.preset.mode, "return": a.preset.ret, "phase": a.phase(now_tai), "open": a.t_out.is_none(),
               "startUnixMs": unix(a.t0), "endUnixMs": a.t1.map(unix), "maxUnixMs": unix(a.t0 + (a.len.jingle_in + a.preset.max_ms) * breaks::MS), "delivered": a.delivered()})
    });
    json!({"presets": presets, "pending": pending, "active": active, "elapsedMs": elapsed, "holding": r.hold_ms.is_some(), "state": Store::state_value(r), "startUnixMs": start_unix_ms, "nowUnixMs": now_unix_ms, "items": items, "carts": carts})
}

#[derive(Default)]
struct Run {
    log: Option<Log>,
    placed: Vec<Placed>,
    /// TAI-Zeitpunkt des Logbeginns; 0 = nicht gestartet.
    start_tai_ns: u64,
    /// Schon geschickte Elemente und ihre Stimme.
    sent: BTreeMap<usize, String>,
    /// Generation der Stimmen (siehe `runner::voice_id`).
    epoch: u64,
    /// Vor diesem Zeitpunkt setzt nichts ein (Rückkehr nach einer Unterbrechung).
    floor_tai_ns: u64,
    /// Offene Unterbrechung: Stelle, an der das Programm steht.
    hold_ms: Option<i64>,
    /// „Stoppen“ steht noch aus (Überblendzeit), bis der Player es bestätigt hat.
    stop_pending: Option<u64>,
    presets: Vec<breaks::Preset>,
    pending: Vec<breaks::Pending>,
    active: Option<breaks::Active>,
    files: breaks::Files,
    auto_done: BTreeMap<String, i64>,
    last_uid: u64,
    as_run: Vec<Value>,
    /// Noch nicht an den Orchestrator gemeldete As-Run-Zeilen.
    outbox: VecDeque<Value>,
    target_label: String,
    lookahead_ms: u64,
    last_error: String,
    /// Hotkey-Wand (Carts) und je Taste die zuletzt gestartete Stimme.
    carts: Vec<Cart>,
    cart_fired: HashMap<usize, CartFired>,
    /// Automatisches Laden/Starten der freigegebenen Sendung zur Sendezeit.
    auto_load: bool,
    auto_lead_ms: i64,
    /// Zuletzt behandelte Sendung (`id:rowVersion`) — verhindert erneutes Laden nach Neustart und Wiederholung.
    auto_key: String,
    auto_status: String,
}

/// Eine Taste der Hotkey-Wand.
#[derive(Clone, Debug, serde::Serialize, serde::Deserialize)]
#[serde(rename_all = "camelCase")]
struct Cart {
    #[serde(default)]
    label: String,
    #[serde(default)]
    color: String,
    #[serde(default)]
    file: String,
    #[serde(default)]
    duration_ms: i64,
    #[serde(default)]
    gain_db: f64,
}

#[derive(Clone, Debug)]
struct CartFired {
    voice_id: String,
    start_tai_ns: u64,
}

/// Fernzugriff für Methoden, die sofort etwas am Segue-Player auslösen (Hotkeys).
struct Remote {
    orchestrator_url: String,
    auth: OrchestratorAuth,
    registry: RegistryClient,
}

/// Log laden (Plan rechnen, Zustand zurücksetzen; Hotkeys und Einstellungen bleiben). Gemeinsam für `load` und das automatische Laden.
fn load_log(r: &mut Run, log: Log) -> Result<(), String> {
    let placed = runner::plan(&log, &Config::default())?;
    r.log = Some(log);
    r.placed = placed;
    r.start_tai_ns = 0;
    r.floor_tai_ns = 0;
    r.hold_ms = None;
    r.next_gen();
    r.last_error.clear();
    Ok(())
}

/// Ablauf starten (`start_tai` = TAI-Zeitpunkt des Logbeginns); rechnet das Backtiming gegen harte Marken und schreibt es ins As-Run.
fn start_run(r: &mut Run, start_tai: u64) -> Result<(), String> {
    r.floor_tai_ns = 0;
    r.hold_ms = None;
    r.next_gen();
    let start_unix_ms = ((start_tai as i128 - tai_offset_ns()) / 1_000_000) as i64;
    if r.log.as_ref().is_some_and(|l| l.items.iter().any(|i| i.fix_at_unix_ms.is_some())) {
        let log = r.log.clone().expect("log");
        let (adj, notes, residual) = runner::apply_fixtimes(&log, start_unix_ms, &Config::default(), &backtime::Params::default())?;
        r.placed = runner::plan(&adj, &Config::default())?;
        r.log = Some(adj);
        for n in notes {
            r.note("backtiming", n);
        }
        r.log_event(json!({"event": "backtiming-result", "residualMs": residual, "taiNs": tai_now_ns()}));
    }
    r.start_tai_ns = start_tai;
    Ok(())
}

struct Store {
    run: Arc<Mutex<Run>>,
    remote: Remote,
}

fn ro(name: &str, kind: ParamType) -> ParamSpec {
    ParamSpec { name: name.to_string(), kind, unit: None, range: None, readonly: true }
}

impl Store {
    fn state_value(r: &Run) -> &'static str {
        if r.log.is_none() {
            "empty"
        } else if r.start_tai_ns == 0 {
            "loaded"
        } else if r.placed.is_empty() {
            "loaded"
        } else if r.running(tai_now_ns()) {
            "running"
        } else {
            "finished"
        }
    }
}

impl ParamStore for Store {
    fn descriptor(&self) -> Descriptor {
        Descriptor {
            latency: None,
            parameters: vec![
                ParamSpec { name: "target".to_string(), kind: ParamType::String, unit: None, range: None, readonly: false },
                ParamSpec { name: "lookaheadMs".to_string(), kind: ParamType::Number, unit: Some("ms".to_string()), range: None, readonly: false },
                ParamSpec { name: "autoLoad".to_string(), kind: ParamType::Boolean, unit: None, range: None, readonly: false },
                ParamSpec { name: "autoLeadMs".to_string(), kind: ParamType::Number, unit: Some("ms".to_string()), range: None, readonly: false },
                ro("autoStatus", ParamType::String),
                ro("state", ParamType::String),
                ro("logId", ParamType::String),
                ro("itemCount", ParamType::Number),
                ro("sentCount", ParamType::Number),
                ro("startTaiNs", ParamType::Number),
                ro("asRun", ParamType::String),
                ro("view", ParamType::String),
                ro("log", ParamType::String),
                ro("carts", ParamType::String),
                ro("breaks", ParamType::String),
                ro("lastError", ParamType::String),
            ],
            methods: vec![
                MethodSpec { name: "load".to_string(), args: vec![MethodArg { name: "log".to_string(), kind: ParamType::String }] },
                MethodSpec { name: "start".to_string(), args: vec![MethodArg { name: "atTai".to_string(), kind: ParamType::Number }, MethodArg { name: "atUnixMs".to_string(), kind: ParamType::Number }, MethodArg { name: "delayMs".to_string(), kind: ParamType::Number }] },
                MethodSpec { name: "stop".to_string(), args: vec![MethodArg { name: "fadeMs".to_string(), kind: ParamType::Number }] },
                MethodSpec { name: "setCarts".to_string(), args: vec![MethodArg { name: "carts".to_string(), kind: ParamType::String }] },
                MethodSpec { name: "setBreaks".to_string(), args: vec![MethodArg { name: "breaks".to_string(), kind: ParamType::String }] },
                MethodSpec { name: "fireBreak".to_string(), args: vec![MethodArg { name: "id".to_string(), kind: ParamType::String }, MethodArg { name: "when".to_string(), kind: ParamType::String }, MethodArg { name: "atUnixMs".to_string(), kind: ParamType::Number }] },
                MethodSpec { name: "endBreak".to_string(), args: vec![] },
                MethodSpec { name: "abortBreak".to_string(), args: vec![] },
                MethodSpec { name: "cancelBreak".to_string(), args: vec![MethodArg { name: "uid".to_string(), kind: ParamType::Number }] },
                MethodSpec { name: "fireCart".to_string(), args: vec![MethodArg { name: "index".to_string(), kind: ParamType::Number }] },
                MethodSpec { name: "stopCart".to_string(), args: vec![MethodArg { name: "index".to_string(), kind: ParamType::Number }, MethodArg { name: "fadeMs".to_string(), kind: ParamType::Number }] },
            ],
        }
    }

    fn get(&self, name: &str) -> Option<Value> {
        let r = self.run.lock().expect("lock poisoned");
        Some(match name {
            "target" => json!(r.target_label),
            "lookaheadMs" => json!(r.lookahead_ms),
            "autoLoad" => json!(r.auto_load),
            "autoLeadMs" => json!(r.auto_lead_ms),
            "autoStatus" => json!(r.auto_status),
            "state" => json!(Self::state_value(&r)),
            "logId" => json!(r.log.as_ref().map(|l| l.log_id.clone()).unwrap_or_default()),
            "itemCount" => json!(r.log.as_ref().map_or(0, |l| l.items.len())),
            "sentCount" => json!(r.sent.len()),
            "startTaiNs" => json!(r.start_tai_ns),
            "asRun" => json!(serde_json::to_string(&r.as_run).unwrap_or_default()),
            "view" => json!(view_json(&r).to_string()),
            "log" => json!(r.log.as_ref().map(|l| serde_json::to_string(l).unwrap_or_default()).unwrap_or_default()),
            "carts" => json!(serde_json::to_string(&r.carts).unwrap_or_default()),
            "breaks" => json!(serde_json::to_string(&r.presets).unwrap_or_default()),
            "lastError" => json!(r.last_error),
            _ => return None,
        })
    }

    fn set(&self, name: &str, value: Value) -> Result<(), SetError> {
        let mut r = self.run.lock().expect("lock poisoned");
        match name {
            "target" => {
                r.target_label = value.as_str().ok_or(SetError::Unknown)?.trim().to_string();
                Ok(())
            }
            "lookaheadMs" => {
                let v = value.as_u64().filter(|v| (2000..=300_000).contains(v)).ok_or(SetError::Unknown)?;
                r.lookahead_ms = v;
                Ok(())
            }
            "autoLoad" => {
                r.auto_load = value.as_bool().ok_or(SetError::Unknown)?;
                r.auto_status = if r.auto_load { "wartet auf die nächste freigegebene Sendung".to_string() } else { String::new() };
                Ok(())
            }
            "autoLeadMs" => {
                r.auto_lead_ms = value.as_i64().filter(|v| (10_000..=3_600_000).contains(v)).ok_or(SetError::Unknown)?;
                Ok(())
            }
            _ => {
                drop(r);
                if self.get(name).is_some() { Err(SetError::ReadOnly) } else { Err(SetError::Unknown) }
            }
        }
    }

    fn invoke(&self, name: &str, args: &serde_json::Map<String, Value>) -> Result<(), InvokeError> {
        let mut r = self.run.lock().expect("lock poisoned");
        match name {
            "load" => {
                if r.start_tai_ns != 0 && Self::state_value(&r) == "running" {
                    return Err(InvokeError::Message("Log läuft — erst stop".to_string()));
                }
                let log: Log = match args.get("log") {
                    Some(Value::String(s)) => serde_json::from_str(s).map_err(|e| InvokeError::Message(format!("Log ungültig: {e}")))?,
                    Some(v) => serde_json::from_value(v.clone()).map_err(|e| InvokeError::Message(format!("Log ungültig: {e}")))?,
                    None => return Err(InvokeError::Unknown),
                };
                load_log(&mut r, log).map_err(InvokeError::Message)?;
                Ok(())
            }
            "start" => {
                if r.log.is_none() {
                    return Err(InvokeError::Message("kein Log geladen".to_string()));
                }
                if r.running(tai_now_ns()) {
                    return Err(InvokeError::Message("läuft bereits".to_string()));
                }
                let at = args
                    .get("atTai")
                    .and_then(Value::as_u64)
                    .filter(|v| *v > 0)
                    .or_else(|| args.get("atUnixMs").and_then(Value::as_u64).filter(|v| *v > 0).map(|ms| (ms as i128 * 1_000_000 + tai_offset_ns()) as u64));
                let delay = args.get("delayMs").and_then(Value::as_u64).unwrap_or(3000);
                let start_tai = at.unwrap_or_else(|| tai_now_ns() + delay * 1_000_000);
                start_run(&mut r, start_tai).map_err(InvokeError::Message)?;
                Ok(())
            }
            "stop" => {
                let fade = args.get("fadeMs").and_then(Value::as_u64).unwrap_or(1000);
                r.stop_all(fade);
                drop(r);
                wake_breaks();
                Ok(())
            }
            "setCarts" => {
                let carts: Vec<Cart> = match args.get("carts") {
                    Some(Value::String(t)) => serde_json::from_str(t).map_err(|e| InvokeError::Message(format!("Hotkeys ungültig: {e}")))?,
                    Some(v) => serde_json::from_value(v.clone()).map_err(|e| InvokeError::Message(format!("Hotkeys ungültig: {e}")))?,
                    None => return Err(InvokeError::Unknown),
                };
                if carts.len() > 64 {
                    return Err(InvokeError::Message("höchstens 64 Tasten".to_string()));
                }
                let n = carts.len();
                r.carts = carts;
                r.cart_fired.retain(|i, _| *i < n);
                Ok(())
            }
            "setBreaks" => {
                let list: Vec<breaks::Preset> = match args.get("breaks") {
                    Some(Value::String(t)) => serde_json::from_str(t),
                    Some(v) => serde_json::from_value(v.clone()),
                    None => return Err(InvokeError::Unknown),
                }
                .map_err(|e| InvokeError::Message(format!("Meldungen ungültig: {e}")))?;
                breaks::validate(&list).map_err(InvokeError::Message)?;
                r.pending.retain(|p| list.iter().any(|x| x.id == p.preset_id));
                r.presets = list;
                Ok(())
            }
            "fireBreak" => {
                let id = args.get("id").and_then(Value::as_str).unwrap_or("");
                let at = match args.get("when").and_then(Value::as_str).unwrap_or("now") {
                    // 0 = sofort: verdrängt eine laufende Meldung
                    "now" => Some(0),
                    "music" => None,
                    "at" => {
                        let ms = args.get("atUnixMs").and_then(Value::as_i64).filter(|t| (0..86_400_000).contains(&(t - unix_now_ms()))).ok_or_else(|| InvokeError::Message("Uhrzeit fehlt oder liegt nicht in den nächsten 24 Stunden".to_string()))?;
                        Some((ms as i128 * 1_000_000 + tai_offset_ns()) as u64)
                    }
                    _ => return Err(InvokeError::Message("when: now, music oder at".to_string())),
                };
                r.enqueue(id, at, false).map_err(InvokeError::Message)?;
                drop(r);
                wake_breaks();
                Ok(())
            }
            "endBreak" | "abortBreak" => {
                let jingle = name == "endBreak";
                if r.active.is_none() {
                    return Err(InvokeError::Message("keine Meldung auf Sendung".to_string()));
                }
                r.break_finish(tai_now_ns(), jingle, if jingle { "operator" } else { "abort" });
                drop(r);
                wake_breaks();
                Ok(())
            }
            "cancelBreak" => {
                let uid = args.get("uid").and_then(Value::as_u64).ok_or_else(|| InvokeError::Message("uid fehlt".to_string()))?;
                let n = r.pending.len();
                r.pending.retain(|p| p.uid != uid);
                if r.pending.len() == n { Err(InvokeError::Message("diese Meldung wartet nicht mehr".to_string())) } else { Ok(()) }
            }
            "fireCart" | "stopCart" => {
                let idx = args.get("index").and_then(Value::as_u64).ok_or_else(|| InvokeError::Message("index fehlt".to_string()))? as usize;
                let cart = r.carts.get(idx).cloned().ok_or_else(|| InvokeError::Message(format!("Taste {idx} gibt es nicht")))?;
                let target = r.target_label.clone();
                if target.is_empty() {
                    return Err(InvokeError::Message("kein Ziel (Segue-Player) gewählt".to_string()));
                }
                let now = tai_now_ns();
                let fired = r.cart_fired.get(&idx).cloned();
                let voice = if name == "fireCart" { format!("cart-{}-{}", idx + 1, now / 1_000_000) } else { fired.as_ref().map(|f| f.voice_id.clone()).unwrap_or_default() };
                drop(r);
                if name == "stopCart" && voice.is_empty() {
                    return Ok(());
                }
                let id = resolve_target(&self.remote.orchestrator_url, &self.remote.auth, &self.remote.registry, &target).ok_or_else(|| InvokeError::Message(format!("Ziel „{target}“ nicht gefunden")))?;
                let client = ProxyClient::new(self.remote.orchestrator_url.clone(), id, self.remote.auth.clone());
                if name == "fireCart" {
                    if cart.file.trim().is_empty() {
                        return Err(InvokeError::Message("Taste ohne Datei".to_string()));
                    }
                    client.invoke("play", json!({"voiceId": voice, "file": cart.file, "gainDb": cart.gain_db, "label": cart.label, "bus": "insert"})).map_err(|e| InvokeError::Message(e.to_string()))?;
                    let mut r = self.run.lock().expect("lock poisoned");
                    r.cart_fired.insert(idx, CartFired { voice_id: voice, start_tai_ns: now });
                    r.log_event(json!({"event": "cart", "index": idx, "label": cart.label, "taiNs": now}));
                } else {
                    let fade = args.get("fadeMs").and_then(Value::as_u64).unwrap_or(300);
                    client.invoke("stop", json!({"voiceId": voice, "fadeMs": fade})).map_err(|e| InvokeError::Message(e.to_string()))?;
                    self.run.lock().expect("lock poisoned").cart_fired.remove(&idx);
                }
                Ok(())
            }
            _ => Err(InvokeError::Unknown),
        }
    }

    fn extra_route(&self, method: &str, path: &str, body: &[u8]) -> Option<RawResponse> {
        if let Some(r) = uibundle::route(method, path) {
            return Some(r);
        }
        // Sicherung: Log, Startzeit und gesendete Plätze überleben einen Neustart (kein Doppelstart, kein Verlust des Ablaufs)
        let json_ok = |v: Value| RawResponse { status: 200, content_type: "application/json", body: serde_json::to_vec(&v).unwrap_or_default() };
        // Segue-Editor (RB7.2): Plan nach derselben Rechnung wie die Sendung, Spitzenwerte für die Wellenform
        if method == "POST" && path == "/segue/plan" {
            let (status, v) = segue_api::plan_response(body);
            return Some(RawResponse { status, content_type: "application/json", body: serde_json::to_vec(&v).unwrap_or_default() });
        }
        if method == "GET" && path.starts_with("/segue/peaks") {
            let (status, v) = segue_api::peaks_response(path.split_once('?').map(|(_, q)| q).unwrap_or(""));
            return Some(RawResponse { status, content_type: "application/json", body: serde_json::to_vec(&v).unwrap_or_default() });
        }
        if method == "POST" && path == "/segue/render" {
            let (status, body, content_type) = segue_api::render_response(body);
            return Some(RawResponse { status, content_type, body });
        }
        if method == "GET" && path.starts_with("/segue/audio") {
            let (status, body, content_type) = segue_api::audio_response(path.split_once('?').map(|(_, q)| q).unwrap_or(""));
            return Some(RawResponse { status, content_type, body });
        }
        if method == "GET" && path == "/state" {
            let r = self.run.lock().expect("lock poisoned");
            return Some(json_ok(json!({"state": {"log": r.log, "startTaiNs": r.start_tai_ns, "sent": r.sent.keys().collect::<Vec<_>>(), "sentVoices": r.sent, "epoch": r.epoch, "floorTaiNs": r.floor_tai_ns, "holdMs": r.hold_ms, "stopPending": r.stop_pending, "breaks": r.presets, "breaksPending": r.pending, "breakActive": r.active, "breaksAutoDone": r.auto_done, "asRun": &r.as_run[r.as_run.len().saturating_sub(300)..], "target": r.target_label, "lookaheadMs": r.lookahead_ms, "carts": r.carts, "autoLoad": r.auto_load, "autoLeadMs": r.auto_lead_ms, "autoKey": r.auto_key}})));
        }
        if method == "POST" && path == "/state" {
            let v: Value = match serde_json::from_slice(body) {
                Ok(v) => v,
                Err(_) => return Some(RawResponse { status: 400, content_type: "application/json", body: br#"{"error":"invalid JSON body"}"#.to_vec() }),
            };
            let s = v.get("state").cloned().unwrap_or(Value::Null);
            let mut r = self.run.lock().expect("lock poisoned");
            if let Some(log) = s.get("log").and_then(|l| serde_json::from_value::<Log>(l.clone()).ok()) {
                if let Ok(placed) = runner::plan(&log, &Config::default()) {
                    r.log = Some(log);
                    r.placed = placed;
                    r.start_tai_ns = s.get("startTaiNs").and_then(Value::as_u64).unwrap_or(0);
                    let voices: BTreeMap<usize, String> = s.get("sentVoices").and_then(|v| serde_json::from_value(v.clone()).ok()).unwrap_or_default();
                    // Ältere Sicherungen kennen nur die Plätze.
                    let places = s.get("sent").and_then(Value::as_array).cloned().unwrap_or_default();
                    r.sent = places.iter().filter_map(Value::as_u64).map(|n| (n as usize, voices.get(&(n as usize)).cloned().unwrap_or_default())).collect();
                    r.epoch = s.get("epoch").and_then(Value::as_u64).unwrap_or(0);
                    r.floor_tai_ns = s.get("floorTaiNs").and_then(Value::as_u64).unwrap_or(0);
                    r.hold_ms = s.get("holdMs").and_then(Value::as_i64);
                }
            }
            fn part<T: serde::de::DeserializeOwned>(s: &Value, k: &str) -> Option<T> {
                s.get(k).filter(|v| !v.is_null()).and_then(|v| serde_json::from_value(v.clone()).ok())
            }
            if let Some(l) = part::<Vec<breaks::Preset>>(&s, "breaks").filter(|l| breaks::validate(l).is_ok()) {
                r.presets = l;
            }
            r.active = part(&s, "breakActive");
            if r.active.is_none() {
                r.hold_ms = None;
            }
            // „Sofort“ gilt nur für den Augenblick, nicht nach einem Neustart.
            r.pending = part::<Vec<breaks::Pending>>(&s, "breaksPending").unwrap_or_default().into_iter().filter(|p| p.at_tai_ns != Some(0)).collect();
            r.auto_done = part(&s, "breaksAutoDone").unwrap_or_default();
            r.stop_pending = part(&s, "stopPending");
            if let Some(l) = part(&s, "asRun") {
                r.as_run = l;
            }
            if let Some(b) = s.get("autoLoad").and_then(Value::as_bool) {
                r.auto_load = b;
            }
            if let Some(l) = s.get("autoLeadMs").and_then(Value::as_i64).filter(|v| (10_000..=3_600_000).contains(v)) {
                r.auto_lead_ms = l;
            }
            if let Some(k) = s.get("autoKey").and_then(Value::as_str) {
                r.auto_key = k.to_string();
            }
            if let Some(c) = s.get("carts").and_then(|c| serde_json::from_value::<Vec<Cart>>(c.clone()).ok()) {
                r.carts = c;
            }
            if let Some(t) = s.get("target").and_then(Value::as_str) {
                r.target_label = t.to_string();
            }
            if let Some(l) = s.get("lookaheadMs").and_then(Value::as_u64).filter(|v| (2000..=300_000).contains(v)) {
                r.lookahead_ms = l;
            }
            return Some(json_ok(json!({"ok": true})));
        }
        None
    }

    fn extra_options(&self, _path: &str) -> Option<Vec<&'static str>> {
        None
    }
}

/// Thread der Meldungen, damit ein Tastendruck ohne Wartezeit wirkt.
static BREAK_THREAD: std::sync::OnceLock<std::thread::Thread> = std::sync::OnceLock::new();

fn wake_breaks() {
    if let Some(t) = BREAK_THREAD.get() {
        t.unpark();
    }
}

impl Run {
    fn due(&self, now: u64) -> Vec<PlayCall> {
        // Erst wenn eine Meldung vollständig zugestellt ist, dürfen Programmstimmen danach folgen (ihr „Programm beenden“ träfe sie sonst).
        if self.start_tai_ns == 0 || self.hold_ms.is_some() || self.stop_pending.is_some() || self.active.as_ref().is_some_and(|a| !a.delivered()) {
            return vec![];
        }
        self.log.as_ref().map_or(vec![], |log| runner::due(log, &self.placed, self.start_tai_ns, self.floor_tai_ns, now, self.lookahead_ms, self.epoch, &self.sent))
    }
}

/// Weg zum Segue-Player. `gate` ordnet die Aufrufe der Threads: niemand schickt Programmstimmen, während eine Meldung einsetzt.
struct Link {
    run: Arc<Mutex<Run>>,
    url: String,
    auth: OrchestratorAuth,
    registry: RegistryClient,
    gate: Mutex<()>,
    target: Mutex<Option<(String, String, std::time::Instant)>>,
}

impl Link {
    /// As-Run an den Orchestrator melden (idempotent); Misslungenes bleibt für den nächsten Versuch liegen.
    fn report_as_run(&self) {
        let batch: Vec<Value> = {
            let r = self.run.lock().expect("lock poisoned");
            r.outbox.iter().take(200).cloned().collect()
        };
        let Some(token) = self.auth.header_value().filter(|_| !batch.is_empty()) else { return };
        let sent = ureq::post(&format!("{}/api/v1/radio/as-run", self.url.trim_end_matches('/')))
            .config()
            .timeout_global(Some(Duration::from_secs(5)))
            .build()
            .header("Authorization", &token)
            .send_json(json!({ "events": batch }));
        match sent {
            // Eine abgelehnte Lieferung würde sonst alles Folgende blockieren.
            Ok(_) | Err(ureq::Error::StatusCode(400)) => {
                let mut r = self.run.lock().expect("lock poisoned");
                let n = batch.len().min(r.outbox.len());
                r.outbox.drain(..n);
            }
            Err(e) => eprintln!("omp-radio-automation: As-Run nicht gemeldet: {e}"),
        }
    }

    /// Zugang zum gewählten Ziel. Eine bekannte Zuordnung gilt weiter, bis die Suche eine neue liefert (Ausfall der Suche ≠ Ausfall des Ziels).
    fn client(&self) -> Result<ProxyClient, String> {
        let label = self.run.lock().expect("lock poisoned").target_label.clone();
        if label.is_empty() {
            return Err("kein Ziel (Segue-Player) gewählt".to_string());
        }
        let known = self.target.lock().expect("lock poisoned").clone().filter(|k| k.0 == label);
        let id = match known {
            Some((_, id, at)) if at.elapsed() < Duration::from_secs(10) => id,
            old => {
                let id = resolve_target(&self.url, &self.auth, &self.registry, &label).or(old.map(|k| k.1)).ok_or_else(|| format!("Ziel „{label}“ nicht gefunden"))?;
                *self.target.lock().expect("lock poisoned") = Some((label, id.clone(), std::time::Instant::now()));
                id
            }
        };
        Ok(ProxyClient::new(self.url.clone(), id, self.auth.clone()))
    }

    fn error(&self, e: String) {
        self.run.lock().expect("lock poisoned").last_error = e;
    }

    /// Ausstehendes „Stoppen“ und die Befehle der laufenden Meldung zustellen; Misslungenes bleibt stehen und wird wiederholt.
    fn deliver(&self) {
        let _gate = self.gate.lock().expect("lock poisoned");
        self.run.lock().expect("lock poisoned").break_tick(tai_now_ns());
        let (stop, open) = {
            let r = self.run.lock().expect("lock poisoned");
            (r.stop_pending, r.active.as_ref().is_some_and(|a| !a.delivered()))
        };
        if stop.is_none() && !open {
            return;
        }
        let client = match self.client() {
            Ok(c) => c,
            Err(e) => return self.error(e),
        };
        if let Some(fade) = stop {
            let res = client.invoke("stopAll", json!({"fadeMs": fade})).and_then(|()| client.invoke("busFade", json!({"bus": "program", "gainDb": 0, "ms": 0, "atTai": tai_now_ns() + (fade + 100) * 1_000_000})));
            if let Err(e) = res {
                return self.error(format!("Stoppen noch nicht bestätigt: {e}"));
            }
            let mut r = self.run.lock().expect("lock poisoned");
            r.stop_pending = None;
            r.last_error.clear();
        }
        loop {
            let next = {
                let r = self.run.lock().expect("lock poisoned");
                r.active.as_ref().and_then(|a| a.calls.iter().find(|c| !c.done).map(|c| (a.uid, c.clone())))
            };
            let Some((uid, c)) = next else { return };
            let res = client.invoke(&c.method, c.args.clone());
            let mut r = self.run.lock().expect("lock poisoned");
            match &res {
                Ok(()) => {}
                // Abgelehnt (Datei weg, Stimme schon vorbei): Wiederholen hilft nicht, der Rest der Meldung soll laufen.
                Err(remote::RemoteError::Rejected(400 | 422, _)) => {
                    if c.method == "play" {
                        let text = format!("Teil einer Meldung nicht spielbar: {}", res.as_ref().unwrap_err());
                        r.last_error = text.clone();
                        r.note("break-note", text);
                    }
                }
                Err(e) => {
                    r.last_error = format!("Meldung noch nicht zugestellt: {e}");
                    return;
                }
            }
            if let Some(x) = r.active.as_mut().filter(|a| a.uid == uid).and_then(|a| a.calls.iter_mut().find(|x| !x.done && **x == c)) {
                x.done = true;
            }
        }
    }

    /// Fällige Programmstimmen schicken.
    fn send_program(&self) {
        loop {
            let _gate = self.gate.lock().expect("lock poisoned");
            let Some(c) = self.run.lock().expect("lock poisoned").due(tai_now_ns()).into_iter().next() else { return };
            let res = match self.client() {
                Ok(client) => client.invoke("play", c.args()),
                Err(e) => return self.error(e),
            };
            let now = tai_now_ns();
            let mut r = self.run.lock().expect("lock poisoned");
            match res {
                Ok(()) => {
                    r.sent.insert(c.index, c.voice_id.clone());
                    r.last_error.clear();
                    let title = r.log.as_ref().and_then(|l| l.items.iter().find(|i| i.id == c.item_id)).and_then(|i| i.title.clone());
                    let duration = r.placed.get(c.index).map(|p| p.end_ms - p.start_ms);
                    r.log_event(json!({"event": "scheduled", "title": title, "durationMs": duration, "index": c.index, "id": c.item_id, "voiceId": c.voice_id, "startTaiNs": c.start_at_tai_ns, "sentTaiNs": now, "leadMs": (c.start_at_tai_ns as i128 - now as i128) / 1_000_000}));
                }
                // Der Player nimmt die Datei nicht: überspringen, sonst bliebe die Sendung an dieser Stelle stehen.
                Err(remote::RemoteError::Rejected(400 | 422, e)) => {
                    r.skip_item(c.index, &e, now);
                }
                Err(e) => {
                    r.last_error = format!("{}: {e}", c.item_id);
                    return;
                }
            }
        }
    }

    /// Abgleich mit dem Player: verlorene Stimmen (Neustart des Players) noch einmal schicken, unspielbare Elemente überspringen.
    fn check_voices(&self) {
        let _gate = self.gate.lock().expect("lock poisoned");
        {
            let r = self.run.lock().expect("lock poisoned");
            if r.sent.is_empty() && r.active.is_none() {
                return;
            }
        }
        let Ok(client) = self.client() else { return };
        let Ok(Value::Array(voices)) = client.get_param("voices") else { return };
        let known: HashMap<&str, &Value> = voices.iter().filter_map(|v| Some((v["voiceId"].as_str()?, v))).collect();
        let now = tai_now_ns();
        let mut stale = Vec::new();
        {
            let mut r = self.run.lock().expect("lock poisoned");
            if r.active.as_ref().is_some_and(|a| a.t1.is_none_or(|t| t > now) && a.voices().iter().any(|v| !known.contains_key(v))) {
                r.note("resent", "Segue-Player neu gestartet: Meldung erneut geschickt".into());
                r.active.as_mut().expect("eben geprüft").redeliver();
            }
            let el = r.elapsed_ms(now).unwrap_or(0);
            let ahead: Vec<(usize, String)> = r.sent.iter().filter(|(i, v)| !v.is_empty() && r.placed.get(**i).is_some_and(|p| p.end_ms > el + 1_000)).map(|(i, v)| (*i, v.clone())).collect();
            let lost: Vec<usize> = ahead.iter().filter(|(_, v)| !known.contains_key(v.as_str())).map(|(i, _)| *i).collect();
            if !lost.is_empty() {
                r.note("resent", format!("Segue-Player neu gestartet: {} Element(e) erneut geschickt", lost.len()));
                lost.iter().for_each(|i| {
                    r.sent.remove(i);
                });
            }
            let broken = ahead.iter().find_map(|(i, v)| known.get(v.as_str()).filter(|k| k["state"] == "error").map(|k| (*i, k["error"].as_str().unwrap_or("").to_string())));
            if let Some((i, e)) = broken {
                stale = r.skip_item(i, &e, now);
            }
        }
        for v in stale {
            let _ = client.invoke("stop", json!({"voiceId": v, "fadeMs": 0}));
        }
    }

    /// Dateien der Meldungen beim Player vorladen und ihre Längen holen.
    fn refresh_files(&self) {
        let files: std::collections::BTreeSet<String> = {
            let r = self.run.lock().expect("lock poisoned");
            r.presets.iter().flat_map(|p| [&p.jingle_in, &p.body, &p.jingle_out]).map(|f| f.trim().to_string()).filter(|f| !f.is_empty()).collect()
        };
        if files.is_empty() {
            return;
        }
        let Ok(client) = self.client() else { return };
        for f in &files {
            let _ = client.invoke("preload", json!({"file": f}));
        }
        if let Ok(Value::Array(l)) = client.get_param("preloaded") {
            let got = l.iter().filter_map(|x| {
                let f = x["file"].as_str().filter(|f| files.contains(*f))?;
                Some((f.to_string(), x["durationMs"].as_u64().ok_or_else(|| x["error"].as_str().unwrap_or("nicht lesbar").to_string())))
            });
            let got: breaks::Files = got.collect();
            self.run.lock().expect("lock poisoned").files = got;
        }
    }
}

fn env_or(key: &str, fallback: &str) -> String {
    std::env::var(key).unwrap_or_else(|_| fallback.to_string())
}

fn resolve_target(orchestrator_url: &str, auth: &OrchestratorAuth, registry: &RegistryClient, label: &str) -> Option<String> {
    let idx = remote::fetch_node_index(orchestrator_url, auth).unwrap_or_else(|_| remote::node_index_from_registry(registry));
    idx.resolve(label)
}

fn unix_now_ms() -> i64 {
    let mut ts = libc::timespec { tv_sec: 0, tv_nsec: 0 };
    // SAFETY: gültiger Zeiger auf eine lokale timespec
    unsafe { libc::clock_gettime(libc::CLOCK_REALTIME, &mut ts) };
    ts.tv_sec as i64 * 1000 + ts.tv_nsec as i64 / 1_000_000
}

/// Automatisches Laden (alle 5 s): die früheste freigegebene Sendung in Reichweite holen und nach `autoload::decide` laden und zum
/// Beginn des Zeitfensters starten. Fehler stehen in `autoStatus`; die Sendung wird je Stand nur einmal behandelt.
fn auto_tick(run: &Arc<Mutex<Run>>, url: &str, auth: &OrchestratorAuth) {
    let (enabled, lead, key, running) = {
        let r = run.lock().expect("lock poisoned");
        (r.auto_load, r.auto_lead_ms, r.auto_key.clone(), Store::state_value(&r) == "running")
    };
    if !enabled {
        return;
    }
    let set_status = |t: String| run.lock().expect("lock poisoned").auto_status = t;
    let now = unix_now_ms();
    let path = format!("/api/v1/radio/shows?template=0&from={}&to={}", autoload::fmt_rfc3339_ms(now), autoload::fmt_rfc3339_ms(now + lead));
    let list = match remote::get_json(url, auth, &path) {
        Ok(v) => v,
        Err(e) => return set_status(format!("Sendungen nicht lesbar: {e}")),
    };
    let candidate = list.as_array().and_then(|a| a.iter().find(|s| matches!(s.get("status").and_then(Value::as_str), Some("ready") | Some("live")))).cloned();
    let Some(c) = candidate else { return set_status("wartet auf die nächste freigegebene Sendung".to_string()) };
    let id = c.get("id").and_then(Value::as_str).unwrap_or("").to_string();
    // vor dem Nachladen des Inhalts prüfen, ob die Liste (ohne Inhalt) schon „behandelt“ sagt
    if autoload::key_of(&c) == key {
        return;
    }
    let full = match remote::get_json(url, auth, &format!("/api/v1/radio/shows/{id}")) {
        Ok(v) => v,
        Err(e) => return set_status(format!("Sendung nicht lesbar: {e}")),
    };
    match autoload::decide(Some(&full), now, lead, running, &key) {
        autoload::Decision::Nothing => {}
        autoload::Decision::Note(t) => set_status(t),
        autoload::Decision::Load { key, title, log, carts, start_unix_ms, late, .. } => {
            let log: Log = match serde_json::from_value(log) {
                Ok(l) => l,
                Err(e) => return set_status(format!("Log der Sendung „{title}“ ungültig: {e}")),
            };
            let carts: Vec<Cart> = serde_json::from_value(carts).unwrap_or_default();
            let mut r = run.lock().expect("lock poisoned");
            if Store::state_value(&r) == "running" {
                return;
            }
            if let Err(e) = load_log(&mut r, log) {
                r.auto_status = format!("Log der Sendung „{title}“ nicht planbar: {e}");
                return;
            }
            r.carts = carts;
            r.auto_key = key;
            let mut note = format!("Sendung „{title}“ geladen");
            if let Some(ms) = start_unix_ms {
                let tai = (ms as i128 * 1_000_000 + tai_offset_ns()) as u64;
                match start_run(&mut r, tai) {
                    Ok(()) => note.push_str(&format!(", Start um {}", autoload::fmt_rfc3339_ms(ms))),
                    Err(e) => note.push_str(&format!(", Start fehlgeschlagen: {e}")),
                }
            } else if late {
                note.push_str(" — Zeitfenster hat begonnen, bitte manuell starten");
            }
            r.log_event(json!({"event": "autoload", "text": note, "taiNs": tai_now_ns()}));
            r.auto_status = note;
        }
    }
}

/// Planer: alle 250 ms fällige Stimmen senden; Fehler stehen in `lastError`, ein misslungener Aufruf wird beim nächsten Takt wiederholt
/// (die `voiceId` macht die Wiederholung folgenlos).
fn scheduler_loop(link: Arc<Link>, heartbeat: Arc<AtomicU64>) {
    let mut last_check = std::time::Instant::now();
    loop {
        heartbeat.fetch_add(1, Ordering::Relaxed);
        std::thread::sleep(Duration::from_millis(250));
        link.send_program();
        if last_check.elapsed() >= Duration::from_secs(2) {
            last_check = std::time::Instant::now();
            link.check_voices();
        }
    }
}

/// Meldungen: eigener Thread, damit weder das automatische Laden noch das Programm sie aufhält.
fn break_loop(link: Arc<Link>, heartbeat: Arc<AtomicU64>) {
    let _ = BREAK_THREAD.set(std::thread::current());
    loop {
        heartbeat.fetch_add(1, Ordering::Relaxed);
        link.run.lock().expect("lock poisoned").enqueue_auto(unix_now_ms());
        link.deliver();
        std::thread::park_timeout(Duration::from_millis(100));
    }
}

/// Nebenarbeiten ohne Einfluss auf den Sendeablauf: Sendung automatisch laden, Dateien der Meldungen vorladen.
fn side_loop(link: Arc<Link>) {
    let mut tick = 0u64;
    loop {
        if tick % 2 == 0 {
            link.report_as_run();
        }
        if tick % 5 == 0 {
            auto_tick(&link.run, &link.url, &link.auth);
        }
        // Noch Unbekanntes jede Sekunde, sonst alle 10 s (überschriebene Dateien, etwa neue Nachrichten).
        let unknown = {
            let r = link.run.lock().expect("lock poisoned");
            r.presets.iter().flat_map(|p| [&p.jingle_in, &p.body, &p.jingle_out]).any(|f| !f.trim().is_empty() && !r.files.contains_key(f.trim()))
        };
        if unknown || tick % 10 == 0 {
            link.refresh_files();
        }
        tick += 1;
        std::thread::sleep(Duration::from_secs(1));
    }
}

#[tokio::main(flavor = "current_thread")]
async fn main() -> Result<(), Box<dyn std::error::Error + Send + Sync>> {
    let label = env_or("OMP_LABEL", "Radio Automation");
    let host = env_or("OMP_HOST", "127.0.0.1");
    let port: u16 = env_or("OMP_PORT", "0").parse()?;
    let registry_url = env_or("OMP_REGISTRY_URL", "http://127.0.0.1:8010");
    let nats_url = env_or("OMP_NATS_URL", "nats://localhost:4222");
    let orchestrator_url = env_or("OMP_ORCHESTRATOR_URL", "http://localhost:8000");
    let launch_secret = std::env::var("OMP_LAUNCH_SECRET").unwrap_or_default();
    let instance_id = std::env::var("OMP_INSTANCE_ID").ok();

    let auth = OrchestratorAuth::new();
    if let (Some(id), false) = (instance_id.as_deref(), launch_secret.is_empty()) {
        // Token holen und stündlich erneuern. Startet der Node innerhalb eines Workflows, kennt der Orchestrator die Instanz manchmal noch
        // nicht (404) — dann alle 2 s wiederholen, nicht erst nach einer Stunde (sonst bleiben alle Fernaufrufe ohne Token).
        let (url, id, secret, auth2) = (orchestrator_url.clone(), id.to_string(), launch_secret.clone(), auth.clone());
        let name = "omp-radio-automation";
        std::thread::spawn(move || {
            let mut warned = false;
            loop {
                match remote::fetch_service_token(&url, &id, &secret) {
                    Ok(t) => {
                        auth2.set(t);
                        warned = false;
                        std::thread::sleep(Duration::from_secs(3600));
                    }
                    Err(e) => {
                        if !warned {
                            eprintln!("{name}: Service-Token noch nicht erhalten ({e}) — erneuter Versuch alle 2 s");
                            warned = true;
                        }
                        std::thread::sleep(Duration::from_secs(2));
                    }
                }
            }
        });
    } else {
        eprintln!("omp-radio-automation: OMP_INSTANCE_ID/OMP_LAUNCH_SECRET fehlen — keine Fernsteuerung des Segue-Players");
    }

    let run = Arc::new(Mutex::new(Run { target_label: env_or("OMP_RADIO_TARGET_LABEL", ""), lookahead_ms: 30_000, auto_lead_ms: 120_000, presets: breaks::defaults(), ..Run::default() }));
    let registry = RegistryClient::new(registry_url.clone());
    let heartbeat = Arc::new(AtomicU64::new(0));
    let break_heartbeat = Arc::new(AtomicU64::new(0));
    let link = Arc::new(Link { run: run.clone(), url: orchestrator_url.clone(), auth: auth.clone(), registry: registry.clone(), gate: Mutex::new(()), target: Mutex::new(None) });
    {
        let (l, hb) = (link.clone(), heartbeat.clone());
        std::thread::spawn(move || scheduler_loop(l, hb));
        let (l, hb) = (link.clone(), break_heartbeat.clone());
        std::thread::spawn(move || break_loop(l, hb));
        std::thread::spawn(move || side_loop(link));
    }
    let store: Arc<dyn ParamStore> = Arc::new(Store { run, remote: Remote { orchestrator_url: orchestrator_url.clone(), auth: auth.clone(), registry: registry.clone() } });
    let handle = omp_node_sdk::start(
        NodeConfig { label, host, port, registry_url, nats_url, senders: vec![], receivers: vec![], instance_id, media_ready: omp_node_sdk::MediaReadySource::NotApplicable },
        store,
    )
    .await?;
    handle.register_worker("scheduler", heartbeat);
    handle.register_worker("breaks", break_heartbeat);
    tokio::signal::ctrl_c().await?;
    Ok(())
}
