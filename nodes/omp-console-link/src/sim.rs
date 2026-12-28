//! Geräte-Simulator: spricht die Steuerschnittstelle so, wie wir die Herstellerdoku lesen. Er belegt nicht, wie sich ein
//! echtes Gerät verhält. Schaltbare Störfälle: falscher Token, Gerät ohne Token, Trennung, Verbindungsgrenze,
//! Firmware 10.3 ohne Erstwert, Neustart.

use std::net::{Shutdown, TcpStream};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use omp_node_sdk::wsserver;
use serde_json::{Map, Value, json};

use crate::protocol;
use crate::tree::Tree;

pub const FADERS: usize = 8;

#[derive(Clone, Debug)]
pub struct Faults {
    /// `None` = Gerät ohne Anmeldung; ein leeres `auth` bleibt dann unbeantwortet.
    pub token: Option<String>,
    /// Trennt jede Verbindung nach dieser Zeit.
    pub drop_after: Option<Duration>,
    pub max_connections: usize,
    /// Wie 10.3: nach `subscribe` kommt kein Erstwert.
    pub no_initial_value: bool,
}

impl Default for Faults {
    fn default() -> Self {
        Faults { token: Some("sim-token".into()), drop_after: None, max_connections: 5, no_initial_value: false }
    }
}

struct State {
    tree: Tree,
    faults: Faults,
    sockets: Vec<(usize, TcpStream)>,
    next_id: usize,
    /// Alle angenommenen Schreibbefehle (`set`-Pfad oder `rpc`-Methode).
    writes: Vec<String>,
}

#[derive(Clone)]
pub struct Sim {
    state: Arc<Mutex<State>>,
    pub port: u16,
}

fn device() -> Tree {
    let names = ["Moderation", "Gast 1", "Gast 2", "Telefon", "Zuspiel A", "Zuspiel B", "Atmo", "Reserve"];
    let mut faders = Map::new();
    let mut ranges = Map::new();
    for (i, name) in names.iter().enumerate().take(FADERS) {
        faders.insert(
            i.to_string(),
            json!({"fader": -160.0, "on": false, "offair": false, "pfl1": false, "label": name, "_defaultlabel": format!("Src {}", i + 1),
                   "sourceid": i + 1, "_faderstart": false, "meter": {"_input": [-160.0], "_pfl": [-160.0], "_afl": [-160.0]}}),
        );
        ranges.insert(i.to_string(), json!({"fader": {"_min": -160, "_max": 10, "_step": 0.5, "_unit": "dB"}}));
    }
    let logics = json!({
        "0": {"_name": "Rotlicht Studio", "_path": "logic function", "value": false},
        "1": {"_name": "Taste Regie", "_path": "logic function", "value": false}
    });
    let mut tree = Tree::default();
    tree.replace("/general", json!({"_firmware_version": "10.4.0.0", "_api_version": "1.2.0", "_maxwebsockets": 5}));
    tree.replace("/audio/mixers/0/faders", Value::Object(faders));
    tree.replace("/audio/levels/0", json!({"_name": "PGM1", "_left": -160.0, "_right": -160.0}));
    tree.replace("/control/logics", logics);
    tree.replace("/range/audio/mixers/0/faders", Value::Object(ranges));
    // Sendeströme des AES67-Moduls (hier im selben Baum; das echte Modul hat eine eigene Adresse /modules/<n>/).
    tree.replace("/streams/tx-streams", json!({"0": {"_sdp": SDP}}));
    tree
}

pub const SDP: &str = "v=0\r\no=- 1 1 IN IP4 127.0.0.1\r\ns=Sim PGM\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio 6100 RTP/AVP 98\r\na=rtpmap:98 L24/48000/2\r\na=ptime:1\r\n";

pub const SNAPSHOTS: [(&str, &str); 2] = [("default", "Default"), ("7d0c6f2e-0000-4000-8000-000000000001", "Magazin")];

#[cfg_attr(not(test), allow(dead_code))] // Eingriffe in den Simulator nutzen nur die Tests
impl Sim {
    pub fn start(addr: &str, faults: Faults) -> std::io::Result<Sim> {
        let state = Arc::new(Mutex::new(State { tree: device(), faults, sockets: Vec::new(), next_id: 0, writes: Vec::new() }));
        let shared = state.clone();
        let port = wsserver::spawn(addr, move |stream| serve(&shared, stream))?;
        Ok(Sim { state, port })
    }

    fn lock(&self) -> std::sync::MutexGuard<'_, State> {
        self.state.lock().expect("lock poisoned")
    }

    /// Für den Simulatorbetrieb des Nodes: Pegel bewegen sich, ein Mikrofon ist offen.
    pub fn demo(&self) {
        for (path, value) in [("on", json!(true)), ("fader", json!(0.0)), ("_faderstart", json!(true))] {
            self.hand(&format!("/audio/mixers/0/faders/0/{path}"), value);
        }
        let sim = self.clone();
        std::thread::spawn(move || {
            let mut t = 0.0f64;
            loop {
                std::thread::sleep(Duration::from_millis(200));
                t += 0.2;
                for i in 0..FADERS {
                    let db = -24.0 + 10.0 * (t * (1.3 + i as f64 * 0.21)).sin();
                    sim.hand(&format!("/audio/mixers/0/faders/{i}/meter/_input"), json!([(db * 10.0).round() / 10.0]));
                }
            }
        });
    }

    /// Bedienung „am Pult“.
    pub fn hand(&self, path: &str, value: Value) {
        self.lock().tree.replace(path, value);
    }

    pub fn value(&self, path: &str) -> Option<Value> {
        self.lock().tree.get(path).cloned()
    }

    pub fn writes(&self) -> Vec<String> {
        self.lock().writes.clone()
    }

    pub fn set_faults(&self, faults: Faults) {
        self.lock().faults = faults;
    }

    pub fn connections(&self) -> usize {
        self.lock().sockets.len()
    }

    /// Wie ein Neustart des Geräts: alle Verbindungen brechen ab.
    pub fn kick(&self) {
        for (_, s) in &self.lock().sockets {
            let _ = s.shutdown(Shutdown::Both);
        }
    }
}

struct Session {
    authed: bool,
    started: Instant,
    /// Abonnierter Pfad → zuletzt gesendeter Wert.
    subs: Vec<(String, Option<Value>)>,
}

fn nested(path: &str, value: Value) -> Value {
    path.split('/').filter(|s| !s.is_empty()).rev().fold(value, |inner, s| {
        let mut m = Map::new();
        m.insert(s.to_string(), inner);
        Value::Object(m)
    })
}

fn reply(id: &Value, method: &str, path: Option<&str>, payload: Value) -> String {
    let mut doc = json!({"msgID": id, "method": method, "payload": payload, "success": true});
    if let Some(p) = path {
        doc["path"] = json!(p);
    }
    doc.to_string()
}

fn error(id: &Value, method: &str, code: i64, message: &str) -> String {
    json!({"msgID": id, "method": method, "success": false, "error": {"code": code, "message": message}}).to_string()
}

fn handle(state: &mut State, session: &mut Session, text: &str) -> Vec<String> {
    let Ok(doc) = serde_json::from_str::<Value>(text) else { return vec![error(&Value::Null, "", 1200, "parse error")] };
    let (id, method) = (doc["msgID"].clone(), doc["method"].as_str().unwrap_or_default().to_string());
    let path = doc["path"].as_str().unwrap_or_default().to_string();
    if method == "auth" {
        let token = doc["token"].as_str().unwrap_or_default();
        return match &state.faults.token {
            None if token.is_empty() => Vec::new(),
            Some(expected) if expected == token => {
                session.authed = true;
                vec![json!({"msgID": id, "method": "auth", "token": token, "success": "true"}).to_string()]
            }
            _ => vec![json!({"msgID": id, "method": "auth", "success": "false", "error": {"code": protocol::CODE_INVALID_TOKEN, "message": "invalid token"}}).to_string()],
        };
    }
    if !session.authed && state.faults.token.is_some() {
        return vec![error(&id, &method, protocol::CODE_UNAUTHORIZED, "unauthorized")];
    }
    let not_found = |id: &Value| vec![error(id, &method, protocol::CODE_PATH_NOT_FOUND, "path not found")];
    match method.as_str() {
        "get" => match state.tree.get(&path) {
            Some(v) => vec![reply(&id, "get", Some(&path), v.clone())],
            None => not_found(&id),
        },
        "set" => {
            let writable = !path.split('/').any(|s| s.starts_with('_'));
            if !writable || state.tree.get(&path).is_none() {
                return not_found(&id);
            }
            let mut value = doc["payload"].clone();
            if let (Some(v), Some(range)) = (value.as_f64(), state.tree.range(&path)) {
                value = json!(range.clamp(v));
            }
            state.tree.replace(&path, value.clone());
            state.writes.push(path.clone());
            vec![reply(&id, "set", Some(&path), value)]
        }
        "subscribe" => {
            let Some(current) = state.tree.get(&path).cloned() else { return not_found(&id) };
            let known = state.faults.no_initial_value.then_some(current);
            session.subs.retain(|(p, _)| *p != path);
            session.subs.push((path.clone(), known));
            vec![json!({"msgID": id, "method": "subscribe", "path": path, "success": true}).to_string()]
        }
        "unsubscribe" => {
            session.subs.retain(|(p, _)| *p != path);
            vec![json!({"msgID": id, "method": "unsubscribe", "path": path, "success": true}).to_string()]
        }
        "rpc" => rpc(state, &id, &doc["payload"]),
        _ => vec![error(&id, &method, 1202, "method not found")],
    }
}

fn rpc(state: &mut State, id: &Value, payload: &Value) -> Vec<String> {
    let name = payload["method"].as_str().unwrap_or_default();
    let params = &payload["params"];
    let result = match name {
        "getsnapshotlist" => Value::Array(SNAPSHOTS.iter().map(|(i, n)| json!({"factory": *i == "default", "id": i, "name": n})).collect()),
        "loadsnapshot" => {
            if !SNAPSHOTS.iter().any(|(i, _)| Some(*i) == params["id"].as_str()) {
                return vec![error(id, "rpc", 1204, "invalid params")];
            }
            state.writes.push(name.to_string());
            json!({})
        }
        "fadetovalue" => {
            let (Some(fader), Some(value)) = (params["fader"].as_u64(), params["value"].as_f64()) else { return vec![error(id, "rpc", 1204, "invalid params")] };
            let path = format!("/audio/mixers/{}/faders/{fader}/fader", params["mixer"].as_u64().unwrap_or(0));
            if state.tree.get(&path).is_none() {
                return vec![error(id, "rpc", 1204, "invalid params")];
            }
            // Ohne Zeitverlauf: der Endwert steht sofort.
            state.tree.replace(&path, json!(value));
            state.writes.push(name.to_string());
            json!({})
        }
        _ => return vec![error(id, "rpc", 1300, "rpc error")],
    };
    vec![json!({"msgID": id, "method": "rpc", "payload": {"method": name, "params": params, "result": result}, "success": true}).to_string()]
}

/// Geänderte Abonnements als eine `update`-Meldung.
fn updates(state: &State, session: &mut Session) -> Option<String> {
    let mut merged = Tree::default();
    let mut any = false;
    for (path, known) in &mut session.subs {
        let current = state.tree.get(path).cloned();
        if current != *known
            && let Some(v) = current.clone()
        {
            merged.merge(nested(path, v));
            *known = current;
            any = true;
        }
    }
    any.then(|| json!({"method": "update", "payload": merged.get("").expect("Wurzel")}).to_string())
}

fn serve(shared: &Arc<Mutex<State>>, stream: TcpStream) {
    let Ok(socket) = stream.try_clone() else { return };
    let number = {
        let mut state = shared.lock().expect("lock poisoned");
        state.next_id += 1;
        let number = state.next_id;
        state.sockets.push((number, socket));
        number
    };
    let session = Mutex::new(Session { authed: false, started: Instant::now(), subs: Vec::new() });
    let busy = || {
        let state = shared.lock().expect("lock poisoned");
        state.sockets.iter().position(|(n, _)| *n == number).is_some_and(|i| i >= state.faults.max_connections)
    };
    wsserver::serve_connection(
        stream,
        &|r| r.path == protocol::PATH || (r.path.starts_with("/modules/") && r.path.ends_with(protocol::PATH)),
        |text| {
            if busy() {
                return vec![json!({"success": false, "error": {"code": protocol::CODE_TOO_MANY_CONNECTIONS, "message": "max number of connections reached"}}).to_string()];
            }
            let mut state = shared.lock().expect("lock poisoned");
            let mut session = session.lock().expect("lock poisoned");
            // Wie am Gerät: eine Bewegung am Pult geht hinaus, bevor der nächste Befehl wirkt.
            let mut out: Vec<String> = updates(&state, &mut session).into_iter().collect();
            out.extend(handle(&mut state, &mut session, text));
            out
        },
        || {
            let state = shared.lock().expect("lock poisoned");
            let mut session = session.lock().expect("lock poisoned");
            if state.faults.drop_after.is_some_and(|d| session.started.elapsed() >= d) {
                if let Some((_, s)) = state.sockets.iter().find(|(n, _)| *n == number) {
                    let _ = s.shutdown(Shutdown::Both);
                }
                return Vec::new();
            }
            updates(&state, &mut session).into_iter().collect()
        },
    );
    shared.lock().expect("lock poisoned").sockets.retain(|(n, _)| *n != number);
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::protocol::Incoming;
    use omp_node_sdk::wsclient::{self, Event, Options, WsClient};

    fn connect(sim: &Sim) -> WsClient {
        wsclient::connect(&format!("ws://127.0.0.1:{}{}", sim.port, protocol::PATH), &Options { tick: Duration::from_millis(20), ..Options::default() }).unwrap()
    }

    /// Nächste Nachricht, die `want` erfüllt; `None` nach `ms` oder bei Verbindungsende.
    fn wait(c: &mut WsClient, ms: u64, want: impl Fn(&Incoming) -> bool) -> Option<Incoming> {
        let end = Instant::now() + Duration::from_millis(ms);
        while Instant::now() < end {
            match c.poll() {
                Ok(Event::Text(t)) => {
                    if let Some(m) = protocol::parse(&t).filter(|m| want(m)) {
                        return Some(m);
                    }
                }
                Ok(Event::Idle) => {}
                _ => return None,
            }
        }
        None
    }

    fn ask(c: &mut WsClient, request: String) -> (Value, Option<i64>) {
        c.send_text(&request).unwrap();
        match wait(c, 1500, |m| matches!(m, Incoming::Response { .. })) {
            Some(Incoming::Response { payload, error, .. }) => (payload, error.map(|e| e.code)),
            other => panic!("keine Antwort: {other:?}"),
        }
    }

    const FADER: &str = "/audio/mixers/0/faders/1/fader";

    fn is_update(m: &Incoming) -> bool {
        matches!(m, Incoming::Update(_))
    }

    #[test]
    fn normal_session_then_wrong_and_missing_token() {
        let sim = Sim::start("127.0.0.1:0", Faults::default()).unwrap();
        let mut c = connect(&sim);
        assert_eq!(ask(&mut c, protocol::get(1, "/general")).1, Some(protocol::CODE_UNAUTHORIZED));
        assert_eq!(ask(&mut c, protocol::auth(2, "falsch")).1, Some(protocol::CODE_INVALID_TOKEN));
        assert_eq!(ask(&mut c, protocol::auth(3, "sim-token")).1, None);
        assert_eq!(ask(&mut c, protocol::get(4, "/audio/mixers/0/faders/1/label")).0, json!("Gast 1"));
        assert_eq!(ask(&mut c, protocol::get(5, "/audio/nichts")).1, Some(protocol::CODE_PATH_NOT_FOUND));
        ask(&mut c, protocol::subscribe(6, FADER));
        assert!(wait(&mut c, 1000, is_update).is_some(), "Erstwert");
        sim.hand(FADER, json!(-6.0));
        let Some(Incoming::Update(u)) = wait(&mut c, 1000, is_update) else { panic!("Änderung am Pult muss kommen") };
        assert_eq!(u["audio"]["mixers"]["0"]["faders"]["1"]["fader"], -6.0);
        assert!(sim.writes().is_empty(), "nur gelesen");
        assert_eq!(ask(&mut c, protocol::set(7, FADER, &json!(99))).0, json!(10.0), "Gerät begrenzt");
        assert_eq!(sim.writes(), [FADER]);
        let (payload, error) = ask(&mut c, protocol::rpc(8, "getsnapshotlist", json!({"type": 2})));
        assert_eq!((payload["result"][1]["name"].as_str(), error), (Some("Magazin"), None));

        // Gerät ohne Token: ein leeres auth bleibt unbeantwortet, ohne auth geht alles.
        let open = Sim::start("127.0.0.1:0", Faults { token: None, ..Faults::default() }).unwrap();
        let mut c = connect(&open);
        c.send_text(&protocol::auth(1, "")).unwrap();
        assert!(wait(&mut c, 300, |_| true).is_none());
        assert_eq!(ask(&mut c, protocol::get(2, "/general")).1, None);
    }

    #[test]
    fn disconnect_busy_old_firmware_and_restart() {
        let sim = Sim::start("127.0.0.1:0", Faults { drop_after: Some(Duration::from_millis(300)), ..Faults::default() }).unwrap();
        let mut c = connect(&sim);
        let error = (0..200).find_map(|_| c.poll().err());
        assert!(error.is_some(), "Trennung durch das Gerät");

        sim.set_faults(Faults { max_connections: 1, ..Faults::default() });
        let mut first = connect(&sim);
        assert_eq!(ask(&mut first, protocol::auth(1, "sim-token")).1, None);
        let mut second = connect(&sim);
        assert_eq!(ask(&mut second, protocol::auth(1, "sim-token")).1, Some(protocol::CODE_TOO_MANY_CONNECTIONS));

        let old = Sim::start("127.0.0.1:0", Faults { no_initial_value: true, ..Faults::default() }).unwrap();
        let mut c = connect(&old);
        ask(&mut c, protocol::auth(1, "sim-token"));
        ask(&mut c, protocol::subscribe(2, FADER));
        assert!(wait(&mut c, 500, is_update).is_none(), "10.3: kein Erstwert");
        old.hand(FADER, json!(0.0));
        assert!(wait(&mut c, 1000, is_update).is_some(), "Änderungen kommen trotzdem");
        old.kick();
        assert!((0..200).find_map(|_| c.poll().err()).is_some(), "Neustart bricht die Verbindung");
    }
}
