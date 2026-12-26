//! omp-audio-reverb (docs/entwuerfe/ENTWURF-RAUMHALL.md): Raumhall aus gerechneten Quaderräumen oder eigenen Impulsantworten,
//! Mono bis 5.1. Ein MXL-Eingang, ein MXL-Ausgang; jedes Sample behält seinen Ursprungsindex. Faltung: `omp-reverb-dsp`,
//! Takt und Puffer: `omp_mediaio::rawproc`.

mod proc;
mod room;
mod settings;
mod uibundle;

use std::collections::BTreeMap;
use std::path::PathBuf;
use std::sync::atomic::Ordering::Relaxed;
use std::sync::{Arc, Mutex};

use omp_mediaio::mxl::{MxlContext, audio_flow_def};
use omp_mediaio::rawproc::{Output, RawProc};
use omp_node_sdk::connection::{ReceiverConnection, ReceiverControl, ReceiverResource, bulk_cors_methods, bulk_discovery, bulk_patch, list_ids, root_discovery};
use omp_node_sdk::is04::{RegistryClient, SourceChannel, TRANSPORT_MXL};
use omp_node_sdk::node::FlowSpec;
use omp_node_sdk::{
    Descriptor, InvokeError, LatencyInfo, LatencyRange, MethodArg, MethodSpec, NodeConfig, NodeHandle, ParamSpec, ParamStore, ParamType, Range,
    RawResponse, ReceiverSpec, SenderSpec, SetError,
};
use omp_reverb_dsp::conv::Convolver;
use omp_reverb_dsp::layout::Layout;
use omp_reverb_dsp::{BLOCK, RATE};
use serde_json::{Map, Value, json};
use tokio::sync::mpsc::{UnboundedSender, unbounded_channel};

use proc::{Meters, ReverbProc};
use settings::{ENUMS, NUMBERS, Settings, SourceKind};

type Engine = Arc<Mutex<Option<Arc<RawProc<ReverbProc>>>>>;

/// Was der Worker tun soll: den gewünschten Stand herstellen (mit dieser Überblendzeit für eine neue Impulsantwort).
struct Apply {
    fade_ms: f64,
}

#[derive(Default)]
struct Status {
    loading: bool,
    error: String,
    paths: usize,
    seconds: f32,
    envelope: Vec<f32>,
}

struct Store {
    desired: Mutex<Settings>,
    presets: Mutex<BTreeMap<String, Settings>>,
    status: Mutex<Status>,
    meters: Arc<Meters>,
    engine: Engine,
    ctx: Arc<MxlContext>,
    ir_dir: PathBuf,
    input_flow: Arc<Mutex<Option<String>>>,
    conn: Arc<ReceiverConnection<InputControl>>,
    commands: UnboundedSender<Apply>,
}

struct InputControl {
    registry: RegistryClient,
    engine: Engine,
    flow: Arc<Mutex<Option<String>>>,
}

impl ReceiverControl for InputControl {
    fn apply(&self, resource: &ReceiverResource) {
        let flow = match (&resource.sender_id, resource.master_enable) {
            (Some(id), true) => match self.registry.get_sender(id).map(|s| s.flow_id) {
                Ok(Some(f)) => Some(f),
                Ok(None) => return eprintln!("omp-audio-reverb: Sender {id} hat keine flow_id"),
                Err(e) => return eprintln!("omp-audio-reverb: Sender {id}: {e}"),
            },
            _ => None,
        };
        *self.flow.lock().expect("lock poisoned") = flow.clone();
        connect(&self.engine, flow);
    }
}

fn connect(engine: &Engine, flow: Option<String>) {
    let engine = engine.lock().expect("lock poisoned").clone();
    if let Some(e) = engine
        && let Err(err) = e.connect_input(0, flow)
    {
        eprintln!("omp-audio-reverb: {err}");
    }
}

fn db(linear_bits: u32) -> f64 {
    let v = f32::from_bits(linear_bits);
    if v <= 0.0 { -120.0 } else { (20.0 * v.log10() as f64 * 10.0).round() / 10.0 }
}

impl Store {
    /// Übernimmt einen geprüften Stand und stößt den Worker an.
    fn want(&self, next: Settings, fade_ms: f64) -> Result<(), String> {
        next.check()?;
        if next.source == SourceKind::File {
            room::file_path(&self.ir_dir, &next.ir)?;
        }
        *self.desired.lock().expect("lock poisoned") = next;
        self.commands.send(Apply { fade_ms }).map_err(|_| "Worker beendet".to_string())
    }

    fn set_param(&self, name: &str, value: &Value, fade_ms: f64) -> Result<(), SetError> {
        let next = self.desired.lock().expect("lock poisoned").with(name, value).map_err(SetError::Rejected)?;
        match next {
            Some(next) => self.want(next, fade_ms).map_err(SetError::Rejected),
            None => Err(SetError::Unknown),
        }
    }

    fn recall(&self, name: &str, fade_ms: f64, at_tai: Option<u64>) -> Result<(), String> {
        let next = self.presets.lock().expect("lock poisoned").get(name).cloned().ok_or_else(|| format!("Preset „{name}“ gibt es nicht"))?;
        let wait = at_tai.map(|t| t.saturating_sub(self.ctx.now_ns())).unwrap_or(0);
        if wait == 0 {
            return self.want(next, fade_ms);
        }
        if wait > 3_600_000_000_000 {
            return Err("atTai liegt mehr als eine Stunde voraus".into());
        }
        next.check()?;
        let (commands, desired_name) = (self.commands.clone(), name.to_string());
        // Der Stand wird erst zum Zeitpunkt übernommen; bis dahin bleibt alles bedienbar.
        let presets = self.presets.lock().expect("lock poisoned").clone();
        PENDING.with(&desired_name, presets, std::time::Duration::from_nanos(wait), commands, fade_ms);
        Ok(())
    }

    fn state_name(&self) -> &'static str {
        let st = self.status.lock().expect("lock poisoned");
        if st.loading {
            return "loading";
        }
        if !st.error.is_empty() {
            return "error";
        }
        drop(st);
        let engine = self.engine.lock().expect("lock poisoned").clone();
        let connected = engine.is_some_and(|e| e.shared.inputs.lock().expect("lock poisoned").first().is_some_and(|i| i.live));
        if connected { "ready" } else { "noInput" }
    }
}

/// Zeitgesteuerter Preset-Abruf: ein Thread je Anforderung, die neueste gewinnt.
struct Pending {
    generation: std::sync::atomic::AtomicU64,
    due: Mutex<Option<Settings>>,
}

static PENDING: Pending = Pending { generation: std::sync::atomic::AtomicU64::new(0), due: Mutex::new(None) };

impl Pending {
    fn with(&'static self, name: &str, presets: BTreeMap<String, Settings>, wait: std::time::Duration, commands: UnboundedSender<Apply>, fade_ms: f64) {
        let mine = self.generation.fetch_add(1, Relaxed) + 1;
        let Some(next) = presets.get(name).cloned() else { return };
        std::thread::spawn(move || {
            std::thread::sleep(wait);
            if self.generation.load(Relaxed) == mine {
                *self.due.lock().expect("lock poisoned") = Some(next);
                let _ = commands.send(Apply { fade_ms });
            }
        });
    }
}

fn ro(name: &str, kind: ParamType) -> ParamSpec {
    ParamSpec { name: name.into(), kind, unit: None, range: None, readonly: true }
}

fn arg(name: &str, kind: ParamType) -> MethodArg {
    MethodArg { name: name.into(), kind }
}

fn method(name: &str, args: Vec<MethodArg>) -> MethodSpec {
    MethodSpec { name: name.into(), args }
}

impl ParamStore for Store {
    fn descriptor(&self) -> Descriptor {
        let mut parameters: Vec<ParamSpec> = NUMBERS
            .iter()
            .map(|&(name, min, max, unit)| ParamSpec { name: name.into(), kind: ParamType::Number, unit: Some(unit.into()), range: Some(Range::Number { min, max }), readonly: false })
            .collect();
        parameters.extend(ENUMS.iter().map(|&(name, values)| ParamSpec {
            name: name.into(),
            kind: ParamType::Enum,
            unit: None,
            range: Some(Range::Enum { values: values.iter().map(|v| v.to_string()).collect() }),
            readonly: false,
        }));
        for (name, kind) in [("ir", ParamType::String), ("room.config", ParamType::String), ("bypass", ParamType::Boolean)] {
            parameters.push(ParamSpec { name: name.into(), kind, unit: None, range: None, readonly: false });
        }
        for name in ["view", "irList", "irInfo", "presets", "state", "timeOrigin", "lastError", "irDir"] {
            parameters.push(ro(name, ParamType::String));
        }
        parameters.push(ro("flowing", ParamType::Boolean));
        for name in ["latencyMs", "marginMs", "loadPercent", "paths", "inputLevelDb", "outputLevelDb", "overs", "timeJumps"] {
            parameters.push(ro(name, ParamType::Number));
        }
        Descriptor {
            latency: Some(LatencyInfo { video: None, audio: Some(LatencyRange { min_latency_frames: BLOCK as u32, max_latency_frames: 2 * BLOCK as u32 }), data: None, supports_delay_compensation: false }),
            parameters,
            methods: vec![
                method("loadIr", vec![arg("id", ParamType::String), arg("fadeMs", ParamType::Number)]),
                method("applyRoom", vec![arg("room", ParamType::String), arg("fadeMs", ParamType::Number)]),
                method("savePreset", vec![arg("name", ParamType::String)]),
                method("recallPreset", vec![arg("name", ParamType::String), arg("fadeMs", ParamType::Number), arg("atTai", ParamType::Number)]),
                method("deletePreset", vec![arg("name", ParamType::String)]),
                method("setBypass", vec![arg("on", ParamType::Boolean)]),
            ],
        }
    }

    fn get(&self, name: &str) -> Option<Value> {
        let engine = self.engine.lock().expect("lock poisoned").clone();
        let ms = |v: f32| json!((v as f64 * 10.0).round() / 10.0);
        Some(match name {
            // Alles für die Oberfläche in einer Abfrage.
            "view" => {
                let keys = ["state", "flowing", "latencyMs", "marginMs", "loadPercent", "paths", "inputLevelDb", "outputLevelDb", "overs", "lastError", "irInfo", "presets", "irDir"];
                let mut doc: Map<String, Value> = keys.iter().filter_map(|k| Some((k.to_string(), self.get(k)?))).collect();
                doc.insert("settings".into(), serde_json::to_value(&*self.desired.lock().expect("lock poisoned")).unwrap_or_default());
                json!(Value::Object(doc).to_string())
            }
            "irList" => json!(serde_json::to_string(&room::list(&self.ir_dir)).unwrap_or_default()),
            "irInfo" => {
                let s = self.status.lock().expect("lock poisoned");
                json!(json!({"seconds": s.seconds, "paths": s.paths, "envelope": s.envelope}).to_string())
            }
            "presets" => json!(serde_json::to_string(&self.presets.lock().expect("lock poisoned").keys().collect::<Vec<_>>()).unwrap_or_default()),
            "state" => json!(self.state_name()),
            "timeOrigin" => json!("origin"),
            "lastError" => json!(self.status.lock().expect("lock poisoned").error.clone()),
            "irDir" => json!(std::path::absolute(&self.ir_dir).unwrap_or_else(|_| self.ir_dir.clone()).to_string_lossy()),
            "flowing" => json!(engine.is_some_and(|e| e.flowing())),
            "latencyMs" => ms(engine.map_or(0.0, |e| *e.shared.latency_ms.lock().expect("lock poisoned"))),
            "marginMs" => ms(engine.map_or(0.0, |e| *e.shared.margin_ms.lock().expect("lock poisoned"))),
            "loadPercent" => ms(engine.map_or(0.0, |e| *e.shared.load_percent.lock().expect("lock poisoned"))),
            "paths" => json!(self.status.lock().expect("lock poisoned").paths),
            "inputLevelDb" => json!(db(self.meters.input.load(Relaxed))),
            "outputLevelDb" => json!(db(self.meters.output.load(Relaxed))),
            "overs" => json!(self.meters.overs.load(Relaxed)),
            "timeJumps" => json!(engine.map_or(0, |e| e.shared.time_jumps.load(Relaxed))),
            _ => return self.desired.lock().expect("lock poisoned").get(name),
        })
    }

    fn set(&self, name: &str, value: Value) -> Result<(), SetError> {
        match self.set_param(name, &value, 0.0) {
            Err(SetError::Unknown) if self.get(name).is_some() => Err(SetError::ReadOnly),
            other => other,
        }
    }

    fn invoke(&self, name: &str, args: &Map<String, Value>) -> Result<(), InvokeError> {
        let text = |k: &str| args.get(k).and_then(Value::as_str).map(str::to_string).ok_or_else(|| InvokeError::Message(format!("{k} fehlt")));
        let fade = args.get("fadeMs").and_then(Value::as_f64).unwrap_or(0.0).clamp(0.0, 10_000.0);
        let msg = |e: SetError| match e {
            SetError::Rejected(r) => InvokeError::Message(r),
            _ => InvokeError::Message("abgelehnt".into()),
        };
        match name {
            "loadIr" => {
                let id = text("id")?;
                let mut next = self.desired.lock().expect("lock poisoned").clone();
                next.source = if room::preset(&id).is_some() { SourceKind::Room } else { SourceKind::File };
                next.ir = id;
                self.want(next, fade).map_err(InvokeError::Message)
            }
            "applyRoom" => {
                let room = args.get("room").cloned().ok_or_else(|| InvokeError::Message("room fehlt".into()))?;
                self.set_param("room.config", &room, fade).map_err(msg)
            }
            "savePreset" => {
                let name = text("name")?;
                if name.trim().is_empty() || name.chars().count() > 64 {
                    return Err(InvokeError::Message("Name mit 1 bis 64 Zeichen".into()));
                }
                let now = self.desired.lock().expect("lock poisoned").clone();
                let mut presets = self.presets.lock().expect("lock poisoned");
                if presets.len() >= 64 && !presets.contains_key(&name) {
                    return Err(InvokeError::Message("höchstens 64 Presets".into()));
                }
                presets.insert(name, now);
                Ok(())
            }
            "recallPreset" => {
                let at = args.get("atTai").and_then(Value::as_u64).filter(|t| *t > 0);
                self.recall(&text("name")?, fade, at).map_err(InvokeError::Message)
            }
            "deletePreset" => {
                let name = text("name")?;
                self.presets.lock().expect("lock poisoned").remove(&name).map(|_| ()).ok_or_else(|| InvokeError::Message(format!("Preset „{name}“ gibt es nicht")))
            }
            "setBypass" => {
                let on = args.get("on").and_then(Value::as_bool).ok_or_else(|| InvokeError::Message("on fehlt".into()))?;
                self.set_param("bypass", &json!(on), 0.0).map_err(msg)
            }
            _ => Err(InvokeError::Unknown),
        }
    }

    fn extra_route(&self, method: &str, path: &str, body: &[u8]) -> Option<RawResponse> {
        if let Some(r) = uibundle::route(method, path) {
            return Some(r);
        }
        let reply = |status, v: Value| Some(RawResponse { status, content_type: "application/json", body: serde_json::to_vec(&v).unwrap_or_default() });
        if path == "/state" && method == "GET" {
            return reply(200, json!({"state": {"settings": &*self.desired.lock().expect("lock poisoned"), "presets": &*self.presets.lock().expect("lock poisoned")}}));
        }
        if path == "/state" && method == "POST" {
            let Ok(v) = serde_json::from_slice::<Value>(body) else { return reply(400, json!({"error": "invalid JSON body"})) };
            let Some(state) = v.get("state") else { return reply(400, json!({"error": "state fehlt"})) };
            if let Some(p) = state.get("presets") {
                match serde_json::from_value::<BTreeMap<String, Settings>>(p.clone()) {
                    Ok(p) => *self.presets.lock().expect("lock poisoned") = p,
                    Err(e) => return reply(400, json!({"error": format!("Presets: {e}")})),
                }
            }
            if let Some(s) = state.get("settings") {
                let next: Settings = match serde_json::from_value(s.clone()) {
                    Ok(n) => n,
                    Err(e) => return reply(400, json!({"error": format!("Einstellungen: {e}")})),
                };
                if let Err(e) = next.check() {
                    return reply(400, json!({"error": e}));
                }
                // Auch bei fehlender Datei übernehmen: der Node läuft dann trocken und meldet den Fehler.
                *self.desired.lock().expect("lock poisoned") = next;
                let _ = self.commands.send(Apply { fade_ms: 0.0 });
            }
            return reply(200, json!({"ok": true}));
        }
        let to_raw = |(status, content_type, body)| RawResponse { status, content_type, body };
        root_discovery(method, path)
            .or_else(|| list_ids(method, path, "receivers", &[self.conn.id()]))
            .or_else(|| bulk_discovery(method, path))
            .or_else(|| bulk_patch(method, path, "receivers", body, |rid, params| (rid == self.conn.id()).then(|| self.conn.patch_staged(params).0)))
            .or_else(|| bulk_patch(method, path, "senders", body, |_, _| None))
            .or_else(|| self.conn.handle(method, path, body))
            .map(to_raw)
    }

    fn extra_options(&self, path: &str) -> Option<Vec<&'static str>> {
        self.conn.cors_methods(path).or_else(|| bulk_cors_methods(path, "senders")).or_else(|| bulk_cors_methods(path, "receivers"))
    }
}

fn env_or(key: &str, fallback: &str) -> String {
    std::env::var(key).ok().filter(|v| !v.is_empty()).unwrap_or_else(|| fallback.to_string())
}

/// Startwerte aus den Startoptionen.
fn initial_settings() -> Settings {
    let mut s = Settings::default();
    for (env, name) in [("OMP_REVERB_LAYOUT_IN", "layout.in"), ("OMP_REVERB_LAYOUT_OUT", "layout.out"), ("OMP_REVERB_MODE", "mode"), ("OMP_REVERB_ROOM", "ir")] {
        let value = env_or(env, "");
        if value.is_empty() {
            continue;
        }
        match s.with(name, &json!(value)) {
            Ok(Some(next)) => s = next,
            // 5.1-Eingang vor dem 5.1-Ausgang gelesen: ohne Zwischenprüfung übernehmen.
            _ if name == "layout.in" && value == "5.1" => {
                s.layout_in = Layout::Surround51;
                s.layout_out = Layout::Surround51;
            }
            _ => eprintln!("omp-audio-reverb: {env}={value} ignoriert"),
        }
    }
    s
}

fn symbols(layout: Layout) -> Vec<SourceChannel> {
    let names: &[&str] = match layout {
        Layout::Mono => &["M"],
        Layout::Stereo => &["L", "R"],
        Layout::Surround51 => &["L", "R", "C", "LFE", "Ls", "Rs"],
    };
    names.iter().map(|n| SourceChannel { label: n.to_string(), symbol: (layout != Layout::Mono).then(|| n.to_string()) }).collect()
}

struct Worker {
    store: Arc<Store>,
    handle: NodeHandle,
    label: String,
    sender_id: String,
    retired: std::sync::mpsc::SyncSender<Box<Convolver>>,
    max_work: usize,
    applied: Option<Settings>,
    /// Zuletzt geladener Stand der Impulsantwort.
    loaded: Option<Settings>,
}

impl Worker {
    async fn apply(&mut self, fade_ms: f64) {
        if let Some(due) = PENDING.due.lock().expect("lock poisoned").take() {
            *self.store.desired.lock().expect("lock poisoned") = due;
        }
        let want = self.store.desired.lock().expect("lock poisoned").clone();
        let rebuild = self.applied.as_ref().is_none_or(|a| a.layout_differs(&want));
        if rebuild {
            if let Err(e) = self.start_engine(&want).await {
                return self.fail(e).await;
            }
            self.loaded = None;
        }
        let engine = self.store.engine.lock().expect("lock poisoned").clone();
        let Some(engine) = engine else { return };
        let tone = want.tone();
        engine.with(move |p| p.set_tone(tone));
        self.applied = Some(want.clone());
        if self.loaded.as_ref().is_some_and(|l| !l.ir_differs(&want)) {
            return;
        }
        self.store.status.lock().expect("lock poisoned").loading = true;
        let (dir, max_work, settings) = (self.store.ir_dir.clone(), self.max_work, want.clone());
        let built = tokio::task::spawn_blocking(move || {
            let source = settings.ir_source(&dir)?;
            room::build(&source, settings.layout_in, settings.layout_out, settings.ir_length_s, max_work)
        })
        .await
        .unwrap_or_else(|e| Err(e.to_string()));
        match built {
            Ok(b) => {
                let fade = (fade_ms / 1000.0 * RATE as f64 / BLOCK as f64).round() as usize;
                let conv = b.conv;
                engine.with(move |p| p.load(conv, fade));
                let mut st = self.store.status.lock().expect("lock poisoned");
                *st = Status { loading: false, error: String::new(), paths: b.paths, seconds: b.seconds, envelope: b.envelope };
                if b.truncated {
                    st.error = "Datei länger als 10 s, gekürzt".into();
                }
                self.loaded = Some(want);
            }
            Err(e) => self.fail(e).await,
        }
    }

    async fn fail(&self, e: String) {
        eprintln!("omp-audio-reverb: {e}");
        {
            let mut st = self.store.status.lock().expect("lock poisoned");
            st.loading = false;
            st.error = e.clone();
        }
        self.handle.publish_alert(e).await;
    }

    /// Neuer Ausgangs-Flow (bei anderem Layout); der Sender behält seine ID, der Eingang bleibt verbunden.
    async fn start_engine(&mut self, want: &Settings) -> Result<(), String> {
        let had = self.store.engine.lock().expect("lock poisoned").take().is_some();
        if had && let Err(e) = self.handle.remove_sender(&self.sender_id).await {
            eprintln!("omp-audio-reverb: remove_sender: {e}");
        }
        let channels = want.layout_out.channels();
        let flow_id = omp_node_sdk::idgen::new_v4();
        let output = Output { flow_def: audio_flow_def(&flow_id, &self.label, RATE, channels as u32), flow_id: flow_id.clone(), channels, sample_rate: RATE };
        let proc = ReverbProc::new(want.layout_in, want.layout_out, want.tone(), self.retired.clone(), self.store.meters.clone());
        let engine = Arc::new(RawProc::start(self.store.ctx.clone(), 1, output, proc, "reverb")?);
        *self.store.engine.lock().expect("lock poisoned") = Some(engine);
        connect(&self.store.engine, self.store.input_flow.lock().expect("lock poisoned").clone());
        let spec = SenderSpec {
            id: Some(self.sender_id.clone()),
            transport: Some(TRANSPORT_MXL.to_string()),
            flow: Some(FlowSpec::Audio { id: Some(flow_id), sample_rate_numerator: RATE, channel_count: channels as u32, media_type: "audio/float32".to_string(), bit_depth: 32, source_id: None }),
            label: Some("Ausgang".to_string()),
            audio_channels: Some(symbols(want.layout_out)),
            ..Default::default()
        };
        self.handle.add_sender(spec).await.map_err(|e| format!("Sender: {e}"))?;
        Ok(())
    }
}

#[tokio::main(flavor = "current_thread")]
async fn main() -> Result<(), Box<dyn std::error::Error + Send + Sync>> {
    let label = env_or("OMP_LABEL", "Reverb");
    let registry_url = env_or("OMP_REGISTRY_URL", "http://127.0.0.1:8010");
    let domain = env_or("OMP_MXL_DOMAIN", "/dev/shm/omp-mxl");
    let ir_dir: PathBuf = match std::env::var("OMP_REVERB_IR_DIR").ok().filter(|v| !v.is_empty()) {
        Some(d) => d.into(),
        None => PathBuf::from(env_or("OMP_MEDIA_DIR", "data/media")).join("reverb-ir"),
    };
    let max_work = env_or("OMP_REVERB_MAX_WORK", "").parse().unwrap_or(room::DEFAULT_MAX_WORK);
    let ctx = Arc::new(MxlContext::new(&domain)?);

    let registry = RegistryClient::new(registry_url.clone());
    let engine: Engine = Arc::default();
    let input_flow = Arc::new(Mutex::new(None));
    let receiver_id = omp_node_sdk::idgen::new_v4();
    let conn = Arc::new(ReceiverConnection::new(receiver_id.clone(), InputControl { registry, engine: engine.clone(), flow: input_flow.clone() }));
    let (commands, mut rx) = unbounded_channel();
    let store = Arc::new(Store {
        desired: Mutex::new(initial_settings()),
        presets: Mutex::default(),
        status: Mutex::default(),
        meters: Arc::default(),
        engine: engine.clone(),
        ctx,
        ir_dir,
        input_flow,
        conn,
        commands: commands.clone(),
    });
    let probe = engine.clone();
    let handle = omp_node_sdk::start(
        NodeConfig {
            label: label.clone(),
            host: env_or("OMP_HOST", "127.0.0.1"),
            port: env_or("OMP_PORT", "0").parse()?,
            registry_url,
            nats_url: env_or("OMP_NATS_URL", "nats://localhost:4222"),
            senders: vec![],
            receivers: vec![ReceiverSpec { id: Some(receiver_id), transport: Some(TRANSPORT_MXL.to_string()), media_types: Some(vec!["audio/float32".to_string()]), label: Some("Eingang".to_string()), ..Default::default() }],
            instance_id: std::env::var("OMP_INSTANCE_ID").ok(),
            media_ready: omp_node_sdk::MediaReadySource::Probe(Arc::new(move || probe.lock().expect("lock poisoned").as_ref().is_some_and(|e| e.flowing()))),
        },
        store.clone(),
    )
    .await?;

    // Ausgeklungene Faltungsrechner außerhalb des Echtzeit-Threads freigeben.
    let (retired, retired_rx) = std::sync::mpsc::sync_channel::<Box<Convolver>>(8);
    std::thread::spawn(move || for old in retired_rx { drop(old) });

    let mut worker = Worker { store, handle, label, sender_id: omp_node_sdk::idgen::new_v4(), retired, max_work, applied: None, loaded: None };
    let _ = commands.send(Apply { fade_ms: 0.0 });
    let run = async {
        while let Some(mut a) = rx.recv().await {
            while let Ok(next) = rx.try_recv() {
                a = next;
            }
            worker.apply(a.fade_ms).await;
        }
    };
    tokio::select! {
        _ = tokio::signal::ctrl_c() => eprintln!("omp-audio-reverb: shutdown requested"),
        _ = run => {},
    }
    Ok(())
}
