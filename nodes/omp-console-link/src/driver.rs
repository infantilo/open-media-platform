//! Eine Verbindung zum Gerät (ein Thread): anmelden, Baum lesen, abonnieren, Änderungen einmischen, Befehle senden.
//! Geschrieben wird ausschließlich auf ausdrücklichen Befehl — nie beim Verbinden; nach einem Abbruch verfallen offene
//! Befehle.

use std::sync::mpsc::Receiver;
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use omp_node_sdk::wsclient::{self, Event, Options, WsClient};
use serde_json::{Value, json};

use crate::model::faders_path;
use crate::motion::Motion;
use crate::protocol::{self, Incoming};
use crate::tree::Tree;

const REQUEST_TIMEOUT: Duration = Duration::from_secs(5);

#[derive(Clone, Copy, Debug, PartialEq)]
pub enum Link {
    Off,
    Connecting,
    Online,
    Denied,
    Lost,
    Busy,
}

impl Link {
    pub fn name(self) -> &'static str {
        match self {
            Link::Off => "off",
            Link::Connecting => "connecting",
            Link::Online => "online",
            Link::Denied => "denied",
            Link::Lost => "lost",
            Link::Busy => "busy",
        }
    }
}

#[derive(Debug)]
pub enum Cmd {
    Gain { path: String, db: f64 },
    Fade { path: String, to: f64, ms: u64 },
    Set { path: String, value: Value },
    Rpc { method: &'static str, params: Value },
}

/// Ziel der Verbindung; eine Änderung baut sie neu auf.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct Target {
    /// `host[:port]`, leer = aus.
    pub address: String,
    pub tls: bool,
    pub mixer: u32,
    pub meters: bool,
}

pub struct Shared {
    pub target: Target,
    pub token: Option<String>,
    pub ca_pem: Option<Vec<u8>>,
    pub tree: Tree,
    pub link: Link,
    pub error: String,
    pub scenes: Vec<Value>,
    /// Zuletzt gelesene Sendeströme des AES67-Moduls.
    pub sdps: Vec<Value>,
    /// Zählt Änderungen an Baum oder Verbindung.
    pub revision: u64,
}

impl Shared {
    pub fn new(target: Target, token: Option<String>, ca_pem: Option<Vec<u8>>) -> Self {
        Shared { target, token, ca_pem, tree: Tree::default(), link: Link::Off, error: String::new(), scenes: Vec::new(), sdps: Vec::new(), revision: 0 }
    }

    fn set_link(&mut self, link: Link, error: &str) {
        self.link = link;
        self.error = error.to_string();
        if link != Link::Online {
            self.tree.clear();
            self.scenes.clear();
        }
        self.revision += 1;
    }
}

struct Failure {
    link: Link,
    text: String,
}

impl Failure {
    fn lost(text: impl std::fmt::Display) -> Self {
        Failure { link: Link::Lost, text: text.to_string() }
    }

    fn api(e: &protocol::ApiError) -> Self {
        let link = match e.code {
            protocol::CODE_UNAUTHORIZED | protocol::CODE_INVALID_TOKEN => Link::Denied,
            protocol::CODE_TOO_MANY_CONNECTIONS => Link::Busy,
            _ => Link::Lost,
        };
        Failure { link, text: format!("{} ({})", e.message, e.code) }
    }
}

struct Session {
    client: WsClient,
    shared: Arc<Mutex<Shared>>,
    next_id: u64,
    motion: Motion,
    start: Instant,
    /// Die Verbindung trägt nur dieses Ziel.
    target: Target,
}

impl Session {
    fn now(&self) -> u64 {
        self.start.elapsed().as_millis() as u64
    }

    fn id(&mut self) -> u64 {
        self.next_id += 1;
        self.next_id
    }

    fn send(&mut self, text: String) -> Result<(), Failure> {
        self.client.send_text(&text).map_err(Failure::lost)
    }

    /// Änderungen einmischen und Handeingriffe an die Fernbewegung melden.
    fn merge(&mut self, changes: Value) {
        let base = faders_path(self.target.mixer);
        let now = self.now();
        if let Some(faders) = changes.pointer(&base).and_then(Value::as_object) {
            for (strip, f) in faders {
                if let Some(v) = f.get("fader").and_then(Value::as_f64) {
                    self.motion.device_value(&format!("{base}/{strip}/fader"), now, v);
                }
            }
        }
        let mut s = self.shared.lock().expect("lock poisoned");
        s.tree.merge(changes);
        s.revision += 1;
    }

    /// Eine Nachricht abholen; Updates werden sofort verarbeitet.
    fn step(&mut self) -> Result<Option<Incoming>, Failure> {
        match self.client.poll().map_err(Failure::lost)? {
            Event::Idle => Ok(None),
            Event::Closed(code) => Err(Failure::lost(format!("closed by device ({code})"))),
            Event::Text(t) => Ok(match protocol::parse(&t) {
                Some(Incoming::Update(u)) => {
                    self.merge(u);
                    None
                }
                other => other,
            }),
        }
    }

    /// Anfrage senden und die passende Antwort abwarten.
    fn request(&mut self, build: impl FnOnce(u64) -> String) -> Result<(Value, Option<protocol::ApiError>), Failure> {
        let id = self.id();
        self.send(build(id))?;
        let end = Instant::now() + REQUEST_TIMEOUT;
        while Instant::now() < end {
            if let Some(Incoming::Response { id: got, payload, error, method, .. }) = self.step()? {
                if got == Some(id) {
                    return Ok((payload, error));
                }
                // Fehler ohne passende Anfrage, z. B. Verbindungsgrenze.
                if let Some(e) = error.filter(|_| method.is_empty()) {
                    return Err(Failure::api(&e));
                }
            }
        }
        Err(Failure::lost("no answer from device"))
    }

    /// Teilbaum lesen; fehlt der Pfad am Gerät, bleibt er leer.
    fn load(&mut self, path: &str) -> Result<bool, Failure> {
        let (payload, error) = self.request(|id| protocol::get(id, path))?;
        match error {
            None => {
                let mut s = self.shared.lock().expect("lock poisoned");
                s.tree.replace(path, payload);
                s.revision += 1;
                Ok(true)
            }
            Some(e) if e.code == protocol::CODE_PATH_NOT_FOUND => Ok(false),
            Some(e) => Err(Failure::api(&e)),
        }
    }

    fn synchronize(&mut self) -> Result<(), Failure> {
        let token = self.shared.lock().expect("lock poisoned").token.clone();
        // Geräte ohne Anmeldung lassen ein leeres `auth` unbeantwortet, deshalb ohne Token gar keins.
        if let Some(token) = token
            && let (_, Some(e)) = self.request(|id| protocol::auth(id, &token))?
        {
            return Err(Failure::api(&e));
        }
        let mixer = self.target.mixer;
        let base = faders_path(mixer);
        if !self.load(&base)? {
            return Err(Failure::lost(format!("device has no mixer {mixer}")));
        }
        for path in ["/general".to_string(), format!("/range{base}"), "/control/logics".to_string()] {
            self.load(&path)?;
        }
        let (result, error) = self.request(|id| protocol::rpc(id, "getsnapshotlist", json!({"type": 2, "mixer": mixer})))?;
        if error.is_none() {
            let list = result.get("result").and_then(Value::as_array).cloned().unwrap_or_default();
            let scenes = list.iter().filter_map(|s| Some(json!({"id": s.get("id")?, "label": s.get("name").or(s.get("id"))?}))).collect();
            self.shared.lock().expect("lock poisoned").scenes = scenes;
        }
        // Abonnements je Blatt; fehlende Pfade werden übersprungen.
        let (strips, logics): (Vec<String>, Vec<String>) = {
            let s = self.shared.lock().expect("lock poisoned");
            (s.tree.children(&base).into_iter().map(String::from).collect(), s.tree.children("/control/logics").into_iter().map(String::from).collect())
        };
        let mut leaves = vec!["fader", "on", "pfl1", "label", "sourceid", "_faderstart"];
        if self.target.meters {
            leaves.push("meter/_input");
        }
        let mut paths: Vec<String> = strips.iter().flat_map(|f| leaves.iter().map(|l| format!("{base}/{f}/{l}")).collect::<Vec<_>>()).collect();
        paths.extend(logics.iter().map(|l| format!("/control/logics/{l}/value")));
        for path in paths {
            self.request(|id| protocol::subscribe(id, &path))?;
        }
        Ok(())
    }

    fn command(&mut self, cmd: Cmd) -> Result<(), Failure> {
        let now = self.now();
        match cmd {
            Cmd::Gain { path, db } => {
                self.motion.set(&path, now, db);
            }
            Cmd::Fade { path, to, ms } => {
                let from = self.shared.lock().expect("lock poisoned").tree.f64(&path);
                if let Some(from) = from {
                    // Von „aus“ (−160) wird erst ab der untersten hörbaren Stellung gefahren.
                    self.motion.fade(&path, now, from.max(-60.0), to.max(-60.0), ms);
                }
            }
            Cmd::Set { path, value } => {
                let id = self.id();
                self.send(protocol::set(id, &path, &value))?;
            }
            Cmd::Rpc { method, params } => {
                let id = self.id();
                self.send(protocol::rpc(id, method, params))?;
            }
        }
        Ok(())
    }

    /// Läuft, bis die Verbindung endet oder sich das Ziel ändert.
    fn run(&mut self, commands: &Receiver<Cmd>, beat: &impl Fn()) -> Result<(), Failure> {
        loop {
            beat();
            while let Ok(cmd) = commands.try_recv() {
                self.command(cmd)?;
            }
            for (path, value) in self.motion.due(self.now()) {
                let id = self.id();
                self.send(protocol::set(id, &path, &json!(value)))?;
            }
            match self.step()? {
                Some(Incoming::Response { method, path, payload, error, .. }) => {
                    if let Some(e) = error {
                        if method.is_empty() || e.code == protocol::CODE_UNAUTHORIZED {
                            return Err(Failure::api(&e));
                        }
                        let mut s = self.shared.lock().expect("lock poisoned");
                        s.error = format!("{method} {}: {} ({})", path.unwrap_or_default(), e.message, e.code);
                        s.revision += 1;
                    } else if method == "set"
                        && let Some(path) = path
                    {
                        // Die Antwort trägt den Wert, den das Gerät übernommen hat.
                        let mut s = self.shared.lock().expect("lock poisoned");
                        s.tree.replace(&path, payload);
                        s.revision += 1;
                    }
                }
                _ => {}
            }
            if self.shared.lock().expect("lock poisoned").target != self.target {
                return Ok(());
            }
        }
    }
}

fn connect(shared: &Arc<Mutex<Shared>>, target: &Target) -> Result<Session, Failure> {
    let ca_pem = shared.lock().expect("lock poisoned").ca_pem.clone();
    let url = format!("{}://{}{}", if target.tls { "wss" } else { "ws" }, target.address, protocol::PATH);
    let options = Options { tick: Duration::from_millis(20), ca_pem, ..Options::default() };
    let client = wsclient::connect(&url, &options).map_err(Failure::lost)?;
    Ok(Session { client, shared: shared.clone(), next_id: 0, motion: Motion::default(), start: Instant::now(), target: target.clone() })
}

/// Hauptschleife mit wachsendem Abstand zwischen den Versuchen.
pub fn run(shared: Arc<Mutex<Shared>>, commands: Receiver<Cmd>, beat: impl Fn()) {
    let mut delay = Duration::from_secs(1);
    let mut wait_until = Instant::now();
    let mut last_target = Target::default();
    loop {
        beat();
        let target = shared.lock().expect("lock poisoned").target.clone();
        if target != last_target {
            last_target = target.clone();
            delay = Duration::from_secs(1);
            wait_until = Instant::now();
            shared.lock().expect("lock poisoned").set_link(Link::Off, "");
        }
        // Ohne Verbindung verfallen Befehle — sie dürfen nicht später nachgeholt werden.
        while commands.try_recv().is_ok() {}
        if target.address.is_empty() || Instant::now() < wait_until {
            std::thread::sleep(Duration::from_millis(100));
            continue;
        }
        if shared.lock().expect("lock poisoned").link == Link::Off {
            shared.lock().expect("lock poisoned").set_link(Link::Connecting, "");
        }
        let outcome = connect(&shared, &target).and_then(|mut session| {
            session.synchronize()?;
            {
                let mut s = shared.lock().expect("lock poisoned");
                s.link = Link::Online;
                s.error.clear();
                s.revision += 1;
            }
            delay = Duration::from_secs(1);
            while commands.try_recv().is_ok() {}
            session.run(&commands, &beat)
        });
        if let Err(f) = outcome {
            shared.lock().expect("lock poisoned").set_link(f.link, &f.text);
            // Abgelehnt oder belegt: seltener versuchen.
            let pause = if matches!(f.link, Link::Denied | Link::Busy) { delay.max(Duration::from_secs(10)) } else { delay };
            wait_until = Instant::now() + pause;
            delay = (delay * 2).min(Duration::from_secs(30));
        }
    }
}

/// Sendeströme eines AES67-Moduls mit ihrem SDP — eine kurze eigene Verbindung, nur lesend, nur auf Wunsch.
pub fn fetch_sdps(target: &Target, token: Option<&str>, ca_pem: Option<Vec<u8>>, module: u32) -> Result<Vec<Value>, String> {
    let url = format!("{}://{}/modules/{module}{}", if target.tls { "wss" } else { "ws" }, target.address, protocol::PATH);
    let mut client = wsclient::connect(&url, &Options { tick: Duration::from_millis(20), ca_pem, ..Options::default() }).map_err(|e| e.to_string())?;
    let mut ask = |request: String| -> Result<Value, String> {
        client.send_text(&request).map_err(|e| e.to_string())?;
        let end = Instant::now() + REQUEST_TIMEOUT;
        while Instant::now() < end {
            match client.poll().map_err(|e| e.to_string())? {
                Event::Text(t) => {
                    if let Some(Incoming::Response { payload, error, .. }) = protocol::parse(&t) {
                        return match error {
                            None => Ok(payload),
                            Some(e) => Err(format!("{} ({})", e.message, e.code)),
                        };
                    }
                }
                Event::Closed(code) => return Err(format!("closed by device ({code})")),
                Event::Idle => {}
            }
        }
        Err("no answer from device".into())
    };
    if let Some(token) = token {
        ask(protocol::auth(1, token))?;
    }
    let streams = ask(protocol::get(2, "/streams/tx-streams"))?;
    let mut tree = Tree::default();
    tree.replace("s", streams);
    Ok(tree
        .children("s")
        .into_iter()
        .filter_map(|id| {
            let sdp = tree.str(&format!("s/{id}/_sdp")).filter(|s| s.starts_with("v=0"))?;
            let name = sdp.lines().find_map(|l| l.strip_prefix("s=")).unwrap_or(id);
            Some(json!({"id": id, "name": name.trim(), "sdp": sdp}))
        })
        .collect())
}
