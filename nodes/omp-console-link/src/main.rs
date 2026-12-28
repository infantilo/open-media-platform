//! omp-console-link (Kapitel 143): Anbindung externer Tonpulte und Audio-DSP-Cores mit JSON-Parameterbaum über WebSocket
//! (`/api/ws`). Nur Steuerung und Spiegel; der Ton läuft über die AES67-Gateways. Die Oberfläche des Audiomischers
//! (`mixState`, `channel.<id>.*`, `levelsUrl`) wird nachgebildet, damit Studio-Logik, MIDI-Pult und Stream Deck damit
//! arbeiten. Regeln: Standard ist „nur lesen“; beim Verbinden wird nie geschrieben; die Hand am Pult gewinnt.
//! Vertrag: `docs/contracts/CONTRACT-CONSOLE-LINK.md`.

mod driver;
mod model;
mod motion;
mod protocol;
mod sim;
mod tree;
mod uibundle;

use std::collections::BTreeMap;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::mpsc::{Sender, channel};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use driver::{Cmd, Link, Shared, Target};
use model::{Channel, OnAir};
use omp_node_sdk::{Descriptor, InvokeError, MethodArg, MethodSpec, NodeConfig, ParamSpec, ParamStore, ParamType, RawResponse, SetError};
use serde_json::{Map, Value, json};

/// Freigaben und Zuordnung: das Einzige, was in `/state` steht — nie Werte des Pults.
#[derive(Clone, Debug, PartialEq, Default)]
struct Config {
    /// Fernbedienung freigegeben („control“).
    control: bool,
    allow_scenes: bool,
    allow_logic: bool,
    on_air: OnAir,
    /// Freigegebene Logik-Einträge.
    logics: Vec<String>,
}

struct Store {
    shared: Arc<Mutex<Shared>>,
    config: Arc<Mutex<Config>>,
    known: Arc<Mutex<BTreeMap<String, String>>>,
    commands: Sender<Cmd>,
    levels_url: String,
    /// Im Simulatorbetrieb ist das Ziel fest.
    simulated: bool,
}

fn ro(name: &str, kind: ParamType) -> ParamSpec {
    ParamSpec { name: name.to_string(), kind, unit: None, range: None, readonly: true }
}

fn method(name: &str, args: &[(&str, ParamType)]) -> MethodSpec {
    MethodSpec { name: name.to_string(), args: args.iter().map(|(n, k)| MethodArg { name: n.to_string(), kind: *k }).collect() }
}

fn fail(text: &str) -> InvokeError {
    InvokeError::Message(text.to_string())
}

/// `host[:port]` ohne Schema und Pfad.
fn check_address(text: &str) -> Result<String, String> {
    let t = text.trim();
    if t.is_empty() {
        return Ok(String::new());
    }
    if omp_node_sdk::validate::host(t).is_ok() || omp_node_sdk::validate::host_port(t, false).is_ok() {
        Ok(t.to_string())
    } else {
        Err("address must be host or host:port".to_string())
    }
}

fn channels(shared: &Shared, config: &Config, known: &mut BTreeMap<String, String>) -> Vec<Channel> {
    if shared.link == Link::Online {
        model::channels(&shared.tree, shared.target.mixer, &config.on_air, known)
    } else {
        // Ohne Verbindung bleiben die Namen, aber nichts ist bedienbar.
        known.iter().map(|(id, label)| Channel { id: id.clone(), label: label.clone(), strip: None, gain_db: model::PLATFORM_OFF_DB, mute: true, pfl: false, on_air: false }).collect()
    }
}

impl Store {
    fn channels(&self) -> Vec<Channel> {
        let shared = self.shared.lock().expect("lock poisoned");
        let config = self.config.lock().expect("lock poisoned").clone();
        channels(&shared, &config, &mut self.known.lock().expect("lock poisoned"))
    }

    fn config_json(&self) -> Value {
        let c = self.config.lock().expect("lock poisoned").clone();
        let t = self.shared.lock().expect("lock poisoned").target.clone();
        json!({"target": if self.simulated { "" } else { &t.address }, "tls": t.tls, "mixer": t.mixer, "meters": t.meters,
               "accessMode": if c.control { "control" } else { "read" }, "allowScenes": c.allow_scenes, "allowLogic": c.allow_logic,
               "onAir": c.on_air.name(), "logics": c.logics, "simulated": self.simulated})
    }

    /// Zuordnung (Bedienrecht): Mixer-Nummer, On-Air-Quelle, Logik-Auswahl, Pegel. Nur genannte Felder ändern sich.
    fn apply_config(&self, doc: &Value) -> Result<(), InvokeError> {
        let mut shared = self.shared.lock().expect("lock poisoned");
        let mut config = self.config.lock().expect("lock poisoned");
        let mut target = shared.target.clone();
        let mut next = config.clone();
        if let Some(v) = doc.get("mixer") {
            target.mixer = v.as_u64().filter(|m| *m < 16).ok_or_else(|| fail("mixer: 0..15"))? as u32;
        }
        if let Some(v) = doc.get("meters") {
            target.meters = v.as_bool().ok_or_else(|| fail("meters: boolean"))?;
        }
        if let Some(v) = doc.get("onAir") {
            next.on_air = v.as_str().and_then(OnAir::parse).ok_or_else(|| fail("onAir: faderstart, onFader or logic:<id>"))?;
        }
        if let Some(v) = doc.get("logics") {
            let list = v.as_array().filter(|a| a.len() <= 64).ok_or_else(|| fail("logics: up to 64 ids"))?;
            next.logics = list.iter().filter_map(Value::as_str).filter(|s| !s.is_empty() && s.len() <= 16).map(String::from).collect();
        }
        shared.target = target;
        shared.revision += 1;
        *config = next;
        Ok(())
    }

    /// Freigaben (Konfigurationsrecht, eigene Route am Orchestrator).
    fn apply_access(&self, doc: &Value) -> bool {
        let mut config = self.config.lock().expect("lock poisoned");
        let flag = |name: &str, old: bool| doc.get(name).and_then(Value::as_bool).unwrap_or(old);
        match doc.get("accessMode").and_then(Value::as_str) {
            Some("read") => config.control = false,
            Some("control") => config.control = true,
            Some(_) => return false,
            None => {}
        }
        config.allow_scenes = flag("allowScenes", config.allow_scenes);
        config.allow_logic = flag("allowLogic", config.allow_logic);
        true
    }

    fn set_target(&self, address: &str, tls: bool) -> Result<(), InvokeError> {
        if self.simulated {
            return Err(fail("the target is fixed in simulator mode"));
        }
        let address = check_address(address).map_err(InvokeError::Message)?;
        let mut shared = self.shared.lock().expect("lock poisoned");
        shared.target.address = address;
        shared.target.tls = tls;
        shared.revision += 1;
        Ok(())
    }

    /// Schreiben ist nur mit Freigabe und stehender Verbindung möglich.
    fn writable(&self) -> Result<(), InvokeError> {
        if !self.config.lock().expect("lock poisoned").control {
            return Err(fail("read only: remote control is not enabled"));
        }
        if self.shared.lock().expect("lock poisoned").link != Link::Online {
            return Err(fail("no connection to the console"));
        }
        Ok(())
    }

    fn send(&self, cmd: Cmd) -> Result<(), InvokeError> {
        self.commands.send(cmd).map_err(|_| fail("driver stopped"))
    }

    fn channel_method(&self, id: &str, name: &str, args: &Map<String, Value>) -> Result<(), InvokeError> {
        self.writable()?;
        let strip = self.channels().into_iter().find(|c| c.id == id).ok_or(InvokeError::Unknown)?.strip;
        let Some(strip) = strip else { return Err(fail("this source is not on any fader right now")) };
        let (mixer, range) = {
            let s = self.shared.lock().expect("lock poisoned");
            (s.target.mixer, s.tree.range(&format!("{}/{strip}/fader", model::faders_path(s.target.mixer))))
        };
        let base = format!("{}/{strip}", model::faders_path(mixer));
        let number = |key: &str| args.get(key).and_then(Value::as_f64).filter(|v| v.is_finite()).ok_or_else(|| fail(&format!("{key}: number")));
        // Unterste Stellung der Plattform heißt am Gerät „aus“; sonst gilt der Bereich des Geräts.
        let device_db = |db: f64| {
            let db = if db <= model::PLATFORM_OFF_DB { model::DEVICE_OFF_DB } else { db };
            range.map_or(db.min(0.0), |r| r.clamp(db))
        };
        let flag = |key: &str| args.get(key).and_then(Value::as_bool).ok_or_else(|| fail(&format!("{key}: boolean")));
        match name {
            "setGain" => self.send(Cmd::Gain { path: format!("{base}/fader"), db: device_db(number("db")?) }),
            "fadeTo" => {
                let ms = number("ms")?;
                if !(0.0..=30_000.0).contains(&ms) {
                    return Err(fail("ms: 0..30000"));
                }
                self.send(Cmd::Fade { path: format!("{base}/fader"), to: device_db(number("db")?), ms: ms as u64 })
            }
            "setMute" => self.send(Cmd::Set { path: format!("{base}/on"), value: json!(!flag("muted")?) }),
            "setPfl" => self.send(Cmd::Set { path: format!("{base}/pfl1"), value: json!(flag("enabled")?) }),
            _ => Err(InvokeError::Unknown),
        }
    }

    fn mix_state(&self) -> Value {
        let channels = self.channels();
        json!({"channels": channels.iter().map(Channel::to_json).collect::<Vec<_>>(), "auxBuses": [], "online": self.shared.lock().expect("lock poisoned").link == Link::Online})
    }

    fn device(&self) -> Value {
        let s = self.shared.lock().expect("lock poisoned");
        s.tree.get("/general").cloned().unwrap_or_else(|| json!({}))
    }

    fn logics(&self) -> Value {
        let allowed = self.config.lock().expect("lock poisoned").logics.clone();
        let s = self.shared.lock().expect("lock poisoned");
        Value::Array(model::logics(&s.tree).into_iter().map(|mut l| {
            l["allowed"] = json!(l["id"].as_str().is_some_and(|id| allowed.iter().any(|a| a == id)));
            l
        }).collect())
    }
}

impl ParamStore for Store {
    fn descriptor(&self) -> Descriptor {
        let mut parameters: Vec<ParamSpec> = ["target", "link", "accessMode", "device", "mixState", "levelsUrl", "scenes", "logics", "config", "lastError", "sdps"]
            .iter()
            .map(|n| ro(n, ParamType::String))
            .collect();
        parameters.push(ro("channels", ParamType::String));
        let mut methods = vec![
            method("setTarget", &[("target", ParamType::String), ("tls", ParamType::Boolean)]),
            method("setConfig", &[("json", ParamType::String)]),
            method("activateScene", &[("sceneId", ParamType::String)]),
            method("setLogic", &[("id", ParamType::String), ("value", ParamType::Boolean)]),
            method("loadSdps", &[("module", ParamType::Number)]),
        ];
        for c in self.channels() {
            let id = &c.id;
            for (name, kind) in [("onAir", ParamType::Boolean), ("mute", ParamType::Boolean), ("gain", ParamType::Number), ("pfl", ParamType::Boolean)] {
                parameters.push(ro(&format!("channel.{id}.{name}"), kind));
            }
            methods.push(method(&format!("channel.{id}.setGain"), &[("db", ParamType::Number)]));
            methods.push(method(&format!("channel.{id}.setMute"), &[("muted", ParamType::Boolean)]));
            methods.push(method(&format!("channel.{id}.setPfl"), &[("enabled", ParamType::Boolean)]));
            methods.push(method(&format!("channel.{id}.fadeTo"), &[("db", ParamType::Number), ("ms", ParamType::Number)]));
        }
        Descriptor { latency: None, parameters, methods }
    }

    fn get(&self, name: &str) -> Option<Value> {
        if let Some(rest) = name.strip_prefix("channel.") {
            let (id, leaf) = rest.rsplit_once('.')?;
            // Unbekannt ist nicht „aus“: ohne Verbindung gibt es keinen Wert.
            if self.shared.lock().expect("lock poisoned").link != Link::Online {
                return None;
            }
            let c = self.channels().into_iter().find(|c| c.id == id && c.strip.is_some())?;
            return match leaf {
                "onAir" => Some(json!(c.on_air)),
                "mute" => Some(json!(c.mute)),
                "gain" => Some(json!(c.gain_db)),
                "pfl" => Some(json!(c.pfl)),
                _ => None,
            };
        }
        Some(match name {
            "target" => self.config_json()["target"].clone(),
            "link" => json!(self.shared.lock().expect("lock poisoned").link.name()),
            "accessMode" => self.config_json()["accessMode"].clone(),
            "device" => json!(self.device().to_string()),
            "mixState" => json!(self.mix_state().to_string()),
            "channels" => Value::Array(self.channels().iter().map(|c| json!({"id": c.id, "label": c.label})).collect()),
            "levelsUrl" => json!(self.levels_url),
            "scenes" => json!(Value::Array(self.shared.lock().expect("lock poisoned").scenes.clone()).to_string()),
            "logics" => json!(self.logics().to_string()),
            "config" => json!(self.config_json().to_string()),
            "sdps" => json!(Value::Array(self.shared.lock().expect("lock poisoned").sdps.clone()).to_string()),
            "lastError" => json!(self.shared.lock().expect("lock poisoned").error),
            _ => return None,
        })
    }

    fn set(&self, name: &str, _value: Value) -> Result<(), SetError> {
        if self.get(name).is_some() { Err(SetError::ReadOnly) } else { Err(SetError::Unknown) }
    }

    fn invoke(&self, name: &str, args: &Map<String, Value>) -> Result<(), InvokeError> {
        let text = |key: &str| args.get(key).and_then(Value::as_str).ok_or_else(|| fail(&format!("{key}: text")));
        if let Some(rest) = name.strip_prefix("channel.") {
            let (id, leaf) = rest.rsplit_once('.').ok_or(InvokeError::Unknown)?;
            return self.channel_method(id, leaf, args);
        }
        match name {
            "setTarget" => self.set_target(text("target")?, args.get("tls").and_then(Value::as_bool).unwrap_or(false)),
            "loadSdps" => {
                let module = args.get("module").and_then(Value::as_u64).filter(|m| *m < 100).ok_or_else(|| fail("module: 0..99"))? as u32;
                let (target, token, ca) = {
                    let s = self.shared.lock().expect("lock poisoned");
                    (s.target.clone(), s.token.clone(), s.ca_pem.clone())
                };
                if target.address.is_empty() {
                    return Err(fail("no address"));
                }
                let found = driver::fetch_sdps(&target, token.as_deref(), ca, module).map_err(InvokeError::Message)?;
                self.shared.lock().expect("lock poisoned").sdps = found;
                Ok(())
            }
            "setConfig" => self.apply_config(&serde_json::from_str(text("json")?).map_err(|_| fail("json: invalid"))?),
            "activateScene" => {
                self.writable()?;
                if !self.config.lock().expect("lock poisoned").allow_scenes {
                    return Err(fail("loading scenes is not enabled"));
                }
                let id = text("sceneId")?;
                let mixer = {
                    let s = self.shared.lock().expect("lock poisoned");
                    if !s.scenes.iter().any(|x| x["id"] == id) {
                        return Err(fail("unknown scene"));
                    }
                    s.target.mixer
                };
                self.send(Cmd::Rpc { method: "loadsnapshot", params: json!({"mixer": mixer, "id": id}) })
            }
            "setLogic" => {
                self.writable()?;
                let id = text("id")?;
                let config = self.config.lock().expect("lock poisoned").clone();
                if !config.allow_logic || !config.logics.iter().any(|l| l == id) {
                    return Err(fail("this logic is not enabled"));
                }
                let value = args.get("value").and_then(Value::as_bool).ok_or_else(|| fail("value: boolean"))?;
                self.send(Cmd::Set { path: format!("/control/logics/{id}/value"), value: json!(value) })
            }
            _ => Err(InvokeError::Unknown),
        }
    }

    fn extra_route(&self, verb: &str, path: &str, body: &[u8]) -> Option<RawResponse> {
        if let Some(r) = uibundle::route(verb, path) {
            return Some(r);
        }
        let reply = |status: u16, v: Value| RawResponse { status, content_type: "application/json", body: serde_json::to_vec(&v).unwrap_or_default() };
        let parsed = || serde_json::from_slice::<Value>(body).ok();
        match (verb, path) {
            ("GET", "/state") => Some(reply(200, json!({"state": self.config_json()}))),
            ("POST", "/state") => {
                let Some(doc) = parsed() else { return Some(reply(400, json!({"error": "invalid JSON body"}))) };
                let s = &doc["state"];
                if !self.simulated
                    && let Some(t) = s["target"].as_str()
                {
                    let _ = self.set_target(t, s["tls"].as_bool().unwrap_or(false));
                }
                let _ = self.apply_config(s);
                self.apply_access(s);
                Some(reply(200, json!({"ok": true})))
            }
            ("POST", "/access") => Some(match parsed() {
                Some(doc) if self.apply_access(&doc) => reply(200, json!({"ok": true})),
                _ => reply(400, json!({"error": "accessMode: read or control"})),
            }),
            _ => None,
        }
    }

    fn extra_options(&self, _path: &str) -> Option<Vec<&'static str>> {
        None
    }
}

/// Pegel und On-Air als Live-Strom in denselben Meldungen wie der Audiomischer.
fn publish_levels(shared: &Arc<Mutex<Shared>>, config: &Arc<Mutex<Config>>, known: &Arc<Mutex<BTreeMap<String, String>>>, out: &omp_mediaio::levels::Broadcaster) {
    let messages: Vec<Value> = {
        let s = shared.lock().expect("lock poisoned");
        if s.link != Link::Online {
            return;
        }
        let config = config.lock().expect("lock poisoned").clone();
        let base = model::faders_path(s.target.mixer);
        channels(&s, &config, &mut known.lock().expect("lock poisoned"))
            .into_iter()
            .filter_map(|c| {
                let db = s.tree.f64(&format!("{base}/{}/meter/_input/0", c.strip.as_deref()?));
                // `_input` ist ein Feld je Tonkanal; `get` kennt Feldindizes nicht.
                let db = db.or_else(|| s.tree.get(&format!("{base}/{}/meter/_input", c.strip.as_deref()?)).and_then(Value::as_array).and_then(|a| a.iter().filter_map(Value::as_f64).reduce(f64::max)));
                let level = db.map_or(0.0, omp_mediaio::levels::db_to_meter_level);
                Some([json!({"channelId": c.id, "rms": level, "peak": level}), json!({"type": "dsp", "channelId": c.id, "onAir": c.on_air})])
            })
            .flatten()
            .collect()
    };
    for m in messages {
        out.publish_with(|| m.to_string());
    }
}

fn env_or(key: &str, fallback: &str) -> String {
    std::env::var(key).unwrap_or_else(|_| fallback.to_string())
}

/// Inhalt einer per Umgebungsvariable genannten Datei (Token, CA) — nie als Parameter oder im Log.
fn env_file(key: &str) -> Option<String> {
    let path = std::env::var(key).ok().filter(|p| !p.is_empty())?;
    match std::fs::read_to_string(&path) {
        Ok(text) => Some(text.trim().to_string()).filter(|t| !t.is_empty()),
        Err(e) => {
            eprintln!("omp-console-link: {key} nicht lesbar: {e}");
            None
        }
    }
}

#[tokio::main(flavor = "current_thread")]
async fn main() -> Result<(), Box<dyn std::error::Error + Send + Sync>> {
    let label = env_or("OMP_LABEL", "External audio console");
    let host = env_or("OMP_HOST", "127.0.0.1");
    let port: u16 = env_or("OMP_PORT", "0").parse()?;
    let registry_url = env_or("OMP_REGISTRY_URL", "http://127.0.0.1:8010");
    let nats_url = env_or("OMP_NATS_URL", "nats://localhost:4222");
    let instance_id = std::env::var("OMP_INSTANCE_ID").ok();

    let simulated = env_or("OMP_CONSOLE_LINK_SIM", "0") == "1";
    let mut target = Target { address: check_address(&env_or("OMP_CONSOLE_LINK_TARGET", ""))?, tls: env_or("OMP_CONSOLE_LINK_TLS", "0") == "1", mixer: 0, meters: true };
    let mut token = env_file("OMP_CONSOLE_LINK_TOKEN_FILE");
    if simulated {
        let sim = sim::Sim::start("127.0.0.1:0", sim::Faults::default())?;
        target = Target { address: format!("127.0.0.1:{}", sim.port), tls: false, ..target };
        token = sim::Faults::default().token;
        sim.demo();
    }
    let ca = env_file("OMP_CONSOLE_LINK_CA_FILE").map(String::into_bytes);

    let broadcaster = Arc::new(omp_mediaio::levels::Broadcaster::new());
    let levels_beat = Arc::new(AtomicU64::new(0));
    let levels_port = omp_mediaio::levels::spawn("0.0.0.0:0", broadcaster.clone(), levels_beat.clone())?;

    let shared = Arc::new(Mutex::new(Shared::new(target, token, ca)));
    let config = Arc::new(Mutex::new(Config::default()));
    let known = Arc::new(Mutex::new(BTreeMap::new()));
    let (commands, receiver) = channel();
    let beat = Arc::new(AtomicU64::new(0));
    {
        let (shared, beat) = (shared.clone(), beat.clone());
        std::thread::spawn(move || {
            driver::run(shared, receiver, || {
                beat.fetch_add(1, Ordering::Relaxed);
            })
        });
    }
    let store: Arc<dyn ParamStore> = Arc::new(Store { shared: shared.clone(), config: config.clone(), known: known.clone(), commands, levels_url: format!("http://{host}:{levels_port}/levels"), simulated });
    let handle = omp_node_sdk::start(
        NodeConfig { label, host, port, registry_url, nats_url, senders: vec![], receivers: vec![], instance_id, media_ready: omp_node_sdk::MediaReadySource::NotApplicable },
        store,
    )
    .await?;
    handle.register_worker("driver", beat);

    let alerts = {
        let (shared, handle) = (shared.clone(), handle.clone());
        async move {
            let mut last = Link::Off;
            let mut tick = tokio::time::interval(Duration::from_millis(100));
            loop {
                tick.tick().await;
                publish_levels(&shared, &config, &known, &broadcaster);
                let (link, error) = {
                    let s = shared.lock().expect("lock poisoned");
                    (s.link, s.error.clone())
                };
                if link != last {
                    if matches!(link, Link::Lost | Link::Denied | Link::Busy) {
                        handle.publish_alert(format!("Externes Tonpult: {} — {error}", link.name())).await;
                    }
                    last = link;
                }
            }
        }
    };
    tokio::select! {
        r = tokio::signal::ctrl_c() => r?,
        _ = alerts => {}
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::time::Instant;

    fn start(sim: &sim::Sim) -> Store {
        let target = Target { address: format!("127.0.0.1:{}", sim.port), tls: false, mixer: 0, meters: true };
        let shared = Arc::new(Mutex::new(Shared::new(target, sim::Faults::default().token, None)));
        let (commands, receiver) = channel();
        let driver_side = shared.clone();
        std::thread::spawn(move || driver::run(driver_side, receiver, || {}));
        Store { shared, config: Default::default(), known: Default::default(), commands, levels_url: String::new(), simulated: false }
    }

    fn until(what: &str, f: impl Fn() -> bool) {
        let end = Instant::now() + Duration::from_secs(8);
        while !f() {
            assert!(Instant::now() < end, "Zeitüberschreitung: {what}");
            std::thread::sleep(Duration::from_millis(20));
        }
    }

    fn invoke(store: &Store, name: &str, args: Value) -> Result<(), InvokeError> {
        store.invoke(name, args.as_object().unwrap())
    }

    const FADER: &str = "/audio/mixers/0/faders/0/fader";

    #[test]
    fn connecting_reads_only_and_state_restores_without_writing() {
        let sim = sim::Sim::start("127.0.0.1:0", sim::Faults::default()).unwrap();
        sim.hand("/audio/mixers/0/faders/0/on", json!(true));
        sim.hand(FADER, json!(-7.0));
        let store = start(&sim);
        until("online", || store.get("link") == Some(json!("online")));
        assert_eq!(store.get("channel.s1.gain"), Some(json!(-7.0)));
        assert!(invoke(&store, "channel.s1.setGain", json!({"db": 0})).is_err(), "nur lesen");
        assert!(store.apply_access(&json!({"accessMode": "control", "allowScenes": true})));
        store.apply_config(&json!({"onAir": "onFader"})).unwrap();
        let state = store.extra_route("GET", "/state", b"").unwrap().body;
        assert!(!String::from_utf8_lossy(&state).contains("-7"), "keine Pultwerte im Zustand");
        // „Neustart“: neuer Node, Zustand zurück.
        let restarted = start(&sim);
        assert_eq!(restarted.extra_route("POST", "/state", &state).unwrap().status, 200);
        until("online", || restarted.get("link") == Some(json!("online")));
        assert_eq!(restarted.get("config"), store.get("config"));
        std::thread::sleep(Duration::from_millis(300));
        assert!(sim.writes().is_empty(), "beim Verbinden und Wiederherstellen wird nichts geschrieben: {:?}", sim.writes());
    }

    #[test]
    fn writes_are_limited_gated_and_the_hand_wins() {
        let sim = sim::Sim::start("127.0.0.1:0", sim::Faults::default()).unwrap();
        sim.hand(FADER, json!(-30.0));
        let store = start(&sim);
        until("online", || store.get("link") == Some(json!("online")));
        store.apply_access(&json!({"accessMode": "control"}));
        invoke(&store, "channel.s1.setGain", json!({"db": 40})).unwrap();
        until("begrenzt", || sim.value(FADER) == Some(json!(10.0)));
        invoke(&store, "channel.s1.setGain", json!({"db": -60})).unwrap();
        until("unterste Stellung = aus", || sim.value(FADER) == Some(json!(-160.0)));
        assert!(invoke(&store, "activateScene", json!({"sceneId": "default"})).is_err(), "Szenen nicht freigegeben");
        assert!(invoke(&store, "setLogic", json!({"id": "0", "value": true})).is_err(), "Logik nicht freigegeben");

        // Kurz nach einem eigenen Befehl gilt ein Dreh am Pult als Eingriff; danach ist wieder frei.
        std::thread::sleep(Duration::from_millis(900));
        sim.hand(FADER, json!(-40.0));
        until("gelesen", || store.get("channel.s1.gain") == Some(json!(-40.0)));
        invoke(&store, "channel.s1.fadeTo", json!({"db": 0, "ms": 3000})).unwrap();
        until("Fahrt läuft", || sim.value(FADER).and_then(|v| v.as_f64()).is_some_and(|v| v > -35.0));
        // Die Hand bleibt einen Moment am Fader.
        for _ in 0..20 {
            sim.hand(FADER, json!(-50.0));
            std::thread::sleep(Duration::from_millis(20));
        }
        std::thread::sleep(Duration::from_millis(600));
        assert_eq!(sim.value(FADER), Some(json!(-50.0)), "Hand gewinnt, Fahrt beendet");
        assert_eq!(store.get("channel.s1.gain"), Some(json!(-50.0)));
    }

    #[test]
    fn sdp_list_of_the_aes67_module() {
        let sim = sim::Sim::start("127.0.0.1:0", sim::Faults::default()).unwrap();
        let store = start(&sim);
        invoke(&store, "loadSdps", json!({"module": 1})).unwrap();
        let sdps: Value = serde_json::from_str(store.get("sdps").unwrap().as_str().unwrap()).unwrap();
        assert_eq!(sdps[0]["name"], "Sim PGM");
        assert_eq!(sdps[0]["sdp"], sim::SDP);
        assert!(sim.writes().is_empty());
    }

    #[test]
    fn red_light_stays_with_the_microphone_and_unknown_is_not_off() {
        let sim = sim::Sim::start("127.0.0.1:0", sim::Faults::default()).unwrap();
        sim.hand("/audio/mixers/0/faders/0/_faderstart", json!(true));
        let store = start(&sim);
        until("auf Sendung", || store.get("channel.s1.onAir") == Some(json!(true)));
        // Fader 1 bekommt eine andere Quelle: s1 ist nicht mehr bedienbar und hat keinen Wert, s42 ist offen.
        sim.hand("/audio/mixers/0/faders/0/sourceid", json!(42));
        until("Quelle gewechselt", || store.get("channel.s42.onAir") == Some(json!(true)));
        assert_eq!(store.get("channel.s1.onAir"), None);
        store.apply_access(&json!({"accessMode": "control"}));
        assert!(matches!(invoke(&store, "channel.s1.setMute", json!({"muted": true})), Err(InvokeError::Message(_))));
        // Verbindung weg: kein Wert statt „aus“, Kanalnamen bleiben.
        sim.set_faults(sim::Faults { token: Some("anders".into()), ..Default::default() });
        sim.kick();
        until("abgelehnt", || store.get("link") == Some(json!("denied")));
        assert_eq!(store.get("channel.s42.onAir"), None);
        assert!(store.get("channels").unwrap().as_array().unwrap().len() >= 8);
        assert!(invoke(&store, "channel.s42.setMute", json!({"muted": true})).is_err());
    }
}
