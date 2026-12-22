//! omp-tally-gateway: gibt das OMP-Tally (NATS `omp.tally.<node>`) als TSL-UMD (V3.1/V4.0/V5.0) an fremde Monitore und
//! Multiviewer weiter. Zuordnung Quelle → Anzeigenadresse nach **Node-Namen**; OMP kennt heute nur „Programm“ (rot),
//! es gibt kein Vorschau-Tally.

mod config;
mod sender;
mod tsl;
mod uibundle;

use std::collections::{HashMap, HashSet};
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::mpsc::Sender;
use std::sync::{Arc, Mutex};
use std::time::Duration;

use config::{Config, Output};
use omp_node_sdk::health::{self, TallyBoard};
use omp_node_sdk::is04::RegistryClient;
use omp_node_sdk::{Descriptor, InvokeError, MethodArg, MethodSpec, NodeConfig, ParamSpec, ParamStore, ParamType, RawResponse, SetError};
use sender::{Line, Status};
use serde_json::{Value, json};

struct Link {
    output: Output,
    tx: Sender<Vec<Line>>,
    status: Arc<Mutex<Status>>,
}

struct State {
    config: Config,
    /// Node-Name → Node-ID(s), aus der Registry
    names: HashMap<String, HashSet<String>>,
    board: TallyBoard,
    links: Vec<Link>,
    lines: Vec<Line>,
    refresh: Duration,
}

impl State {
    fn current_lines(&self) -> Vec<Line> {
        self.config
            .entries
            .iter()
            .map(|e| Line {
                index: e.index,
                text: if e.text.is_empty() { e.source.clone() } else { e.text.clone() },
                on: self.names.get(&e.source).is_some_and(|ids| ids.iter().any(|id| self.board.is_on(id))),
            })
            .collect()
    }

    /// Stand neu berechnen und bei Änderung an alle Ziele geben.
    fn publish(&mut self) {
        let lines = self.current_lines();
        if lines != self.lines {
            self.lines = lines;
            for l in &self.links {
                let _ = l.tx.send(self.lines.clone());
            }
        }
    }

    fn apply_config(&mut self, config: Config) {
        let mut links = Vec::new();
        for output in &config.outputs {
            // unverändertes Ziel behält Verbindung und Zähler
            if let Some(i) = self.links.iter().position(|l| &l.output == output) {
                links.push(self.links.swap_remove(i));
                continue;
            }
            let (tx, rx) = std::sync::mpsc::channel();
            let status = Arc::new(Mutex::new(Status::default()));
            let (o, st, refresh) = (output.clone(), status.clone(), self.refresh);
            std::thread::spawn(move || sender::run(o, rx, st, refresh));
            links.push(Link { output: output.clone(), tx, status });
        }
        self.links = links; // entfallene Ziele: Kanal schließt, Thread endet
        self.config = config;
        self.lines = self.current_lines();
        for l in &self.links {
            let _ = l.tx.send(self.lines.clone());
        }
    }
}

struct Store {
    state: Arc<Mutex<State>>,
}

fn spec(name: &str, readonly: bool) -> ParamSpec {
    ParamSpec { name: name.to_string(), kind: ParamType::String, unit: None, range: None, readonly }
}

fn parse_config(text: &str) -> Result<Config, String> {
    let c: Config = serde_json::from_str(text).map_err(|e| e.to_string())?;
    c.validate()?;
    Ok(c)
}

impl ParamStore for Store {
    fn descriptor(&self) -> Descriptor {
        Descriptor {
            latency: None,
            parameters: vec![spec("config", false), spec("displays", true), spec("outputs", true), spec("sources", true)],
            methods: vec![MethodSpec { name: "apply".to_string(), args: vec![MethodArg { name: "config".to_string(), kind: ParamType::String }] }],
        }
    }

    fn get(&self, name: &str) -> Option<Value> {
        let s = self.state.lock().expect("lock poisoned");
        Some(match name {
            "config" => json!(serde_json::to_string(&s.config).unwrap_or_default()),
            "displays" => json!(Value::Array(s.lines.iter().map(|l| json!({"index": l.index, "text": l.text, "on": l.on})).collect()).to_string()),
            "outputs" => json!(
                Value::Array(
                    s.links
                        .iter()
                        .map(|l| {
                            let st = l.status.lock().expect("lock poisoned").clone();
                            json!({"host": l.output.host, "port": l.output.port, "sent": st.sent, "error": st.error})
                        })
                        .collect()
                )
                .to_string()
            ),
            "sources" => {
                let mut names: Vec<&String> = s.names.keys().collect();
                names.sort();
                json!(json!(names).to_string())
            }
            _ => return None,
        })
    }

    fn set(&self, name: &str, value: Value) -> Result<(), SetError> {
        if name != "config" {
            return Err(if self.get(name).is_some() { SetError::ReadOnly } else { SetError::Unknown });
        }
        let config = value.as_str().ok_or(SetError::Unknown).and_then(|t| {
            parse_config(t).map_err(|e| {
                eprintln!("omp-tally-gateway: Einstellungen abgelehnt: {e}");
                SetError::Unknown
            })
        })?;
        self.state.lock().expect("lock poisoned").apply_config(config);
        Ok(())
    }

    fn invoke(&self, name: &str, args: &serde_json::Map<String, Value>) -> Result<(), InvokeError> {
        if name != "apply" {
            return Err(InvokeError::Unknown);
        }
        let text = args.get("config").and_then(Value::as_str).ok_or_else(|| InvokeError::Message("config fehlt".to_string()))?;
        let config = parse_config(text).map_err(InvokeError::Message)?;
        self.state.lock().expect("lock poisoned").apply_config(config);
        Ok(())
    }

    fn extra_route(&self, method: &str, path: &str, body: &[u8]) -> Option<RawResponse> {
        if let Some(r) = uibundle::route(method, path) {
            return Some(r);
        }
        let reply = |status: u16, v: Value| RawResponse { status, content_type: "application/json", body: v.to_string().into_bytes() };
        match (method, path) {
            ("GET", "/state") => Some(reply(200, json!({"state": {"config": self.state.lock().expect("lock poisoned").config}}))),
            ("POST", "/state") => {
                let config = serde_json::from_slice::<Value>(body)
                    .map_err(|e| e.to_string())
                    .and_then(|v| parse_config(&v["state"]["config"].to_string()));
                Some(match config {
                    Ok(c) => {
                        self.state.lock().expect("lock poisoned").apply_config(c);
                        reply(200, json!({"ok": true}))
                    }
                    Err(e) => reply(400, json!({"error": e})),
                })
            }
            _ => None,
        }
    }
}

/// Registry abfragen: Namen → IDs. Verschwundene Nodes verlieren ihre Stimme als Tally-Geber (ein beendeter Mischer
/// meldet kein „aus“ mehr).
fn discovery(registry: RegistryClient, state: Arc<Mutex<State>>, heartbeat: Arc<AtomicU64>) {
    let mut known: HashSet<String> = HashSet::new();
    loop {
        heartbeat.fetch_add(1, Ordering::Relaxed);
        match registry.list_nodes() {
            Ok(nodes) => {
                let ids: HashSet<String> = nodes.iter().map(|n| n.id.clone()).collect();
                let mut names: HashMap<String, HashSet<String>> = HashMap::new();
                for n in nodes {
                    names.entry(n.label).or_default().insert(n.id);
                }
                let mut s = state.lock().expect("lock poisoned");
                for gone in known.difference(&ids) {
                    s.board.drop_giver(gone);
                }
                known = ids;
                s.names = names;
                s.publish();
            }
            Err(e) => eprintln!("omp-tally-gateway: Registry: {e}"),
        }
        std::thread::sleep(Duration::from_secs(2));
    }
}

async fn tally_loop(nats_url: String, state: Arc<Mutex<State>>) {
    loop {
        match health::subscribe_tally(&nats_url, &health::NatsTlsConfig::from_env()).await {
            Ok(mut sub) => {
                while let Some(event) = sub.next_event().await {
                    let mut s = state.lock().expect("lock poisoned");
                    if s.board.apply(&event).is_some() {
                        s.publish();
                    }
                }
            }
            Err(e) => eprintln!("omp-tally-gateway: Tally abonnieren: {e}"),
        }
        tokio::time::sleep(Duration::from_secs(2)).await;
    }
}

fn env_or(key: &str, fallback: &str) -> String {
    std::env::var(key).unwrap_or_else(|_| fallback.to_string())
}

#[tokio::main(flavor = "current_thread")]
async fn main() -> Result<(), Box<dyn std::error::Error + Send + Sync>> {
    let label = env_or("OMP_LABEL", "Tally Gateway");
    let host = env_or("OMP_HOST", "127.0.0.1");
    let port: u16 = env_or("OMP_PORT", "0").parse()?;
    let registry_url = env_or("OMP_REGISTRY_URL", "http://127.0.0.1:8010");
    let nats_url = env_or("OMP_NATS_URL", "nats://localhost:4222");
    let instance_id = std::env::var("OMP_INSTANCE_ID").ok();
    let refresh = Duration::from_millis(env_or("OMP_TALLY_REFRESH_MS", "1000").parse::<u64>()?.clamp(100, 60_000));

    let state = Arc::new(Mutex::new(State { config: Config::default(), names: HashMap::new(), board: TallyBoard::new(), links: Vec::new(), lines: Vec::new(), refresh }));
    // Startwert aus Datei (optional); im Betrieb setzt das Bedienfeld bzw. ein Workflow die Einstellungen.
    if let Ok(path) = std::env::var("OMP_TALLY_CONFIG_FILE")
        && !path.is_empty()
    {
        let config = parse_config(&std::fs::read_to_string(&path)?).map_err(|e| format!("{path}: {e}"))?;
        state.lock().expect("lock poisoned").apply_config(config);
    }

    let heartbeat = Arc::new(AtomicU64::new(0));
    {
        let (registry, state, hb) = (RegistryClient::new(registry_url.clone()), state.clone(), heartbeat.clone());
        std::thread::spawn(move || discovery(registry, state, hb));
    }
    tokio::spawn(tally_loop(nats_url.clone(), state.clone()));

    let store: Arc<dyn ParamStore> = Arc::new(Store { state });
    let handle = omp_node_sdk::start(
        NodeConfig { label, host, port, registry_url, nats_url, senders: vec![], receivers: vec![], instance_id, media_ready: omp_node_sdk::MediaReadySource::NotApplicable },
        store,
    )
    .await?;
    handle.register_worker("discovery", heartbeat);
    tokio::signal::ctrl_c().await?;
    Ok(())
}
