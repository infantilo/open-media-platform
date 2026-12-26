//! omp-dialog-clarity („Klare Sprache“, docs/entwuerfe/ENTWURF-DIALOGVERSTAENDLICHKEIT.md, K2–K4): erzeugt aus dem Programmton
//! oder aus getrennten Spuren eine zweite Tonspur mit besser verständlicher Sprache. Wege: Stems, neuronales Modell (eigener
//! Prozess, `model`), klassisch.
//! Jedes Sample behält seinen Ursprungsindex. Regelung: `omp-clarity-dsp`, Takt und Puffer: `omp_mediaio::rawproc`.

mod model;
mod settings;
mod uibundle;

use std::collections::{BTreeMap, VecDeque};
use std::sync::{Arc, Mutex};

use omp_clarity_dsp::{Active, Clarity, Layout, Meters, Mode, Params, RATE, SHIFT};
use omp_mediaio::mxl::{MxlContext, audio_flow_def};
use omp_mediaio::rawproc::{BlockProc, InBlock, Output, RawProc};
use omp_node_sdk::connection::{ReceiverConnection, ReceiverControl, ReceiverResource, bulk_cors_methods, bulk_discovery, bulk_patch, list_ids, root_discovery};
use omp_node_sdk::is04::{RegistryClient, SourceChannel, TRANSPORT_MXL};
use omp_node_sdk::node::FlowSpec;
use omp_node_sdk::{
    Descriptor, InvokeError, LatencyInfo, LatencyRange, MethodArg, MethodSpec, NodeConfig, NodeHandle, ParamSpec, ParamStore, ParamType, Range,
    RawResponse, ReceiverSpec, SenderSpec, SetError,
};
use serde_json::{Map, Value, json};
use tokio::sync::mpsc::{UnboundedSender, unbounded_channel};

use model::{Model, ModelFiles, Status};
use settings::{ENUMS, NUMBERS, Settings};

/// Eingänge in dieser Reihenfolge.
const INPUTS: [&str; 3] = ["Programm", "Sprache", "Hintergrund"];

type Engine = Arc<Mutex<Option<Arc<RawProc<ClarityProc>>>>>;
type Flows = Arc<Mutex<[Option<String>; 3]>>;
type Shown = Arc<Mutex<(Active, Meters)>>;

/// Ein Block je Eingang, `None` = nicht vorhanden.
type Blocks = Vec<Option<Vec<Vec<f32>>>>;

struct ClarityProc {
    core: Clarity,
    shown: Shown,
    layout: Layout,
    /// Nur mit installiertem Modell: dann laufen alle Wege um dessen Verzögerung später, damit Umschalten nichts verschiebt.
    model: Option<Model>,
    held: VecDeque<Blocks>,
    mode: Mode,
}

impl ClarityProc {
    fn set_params(&mut self, params: Params) {
        self.mode = params.mode;
        self.core.set_params(params);
    }
}

impl BlockProc for ClarityProc {
    fn shift(&self) -> usize {
        SHIFT + if self.model.is_some() { model::DELAY } else { 0 }
    }

    fn process(&mut self, inputs: &[InBlock], outputs: &mut [Vec<f32>]) {
        let now: Blocks = (0..INPUTS.len()).map(|i| inputs.get(i).filter(|b| b.present).map(|b| b.channels.clone())).collect();
        let mut estimate = None;
        let block = match &mut self.model {
            None => now,
            Some(model) => {
                let needed = self.mode == Mode::Model || self.mode == Mode::Auto && now[1].is_none();
                if needed && let Some(x) = &now[0] {
                    let mid: Vec<f32> = match self.layout {
                        Layout::Stereo if x.len() >= 2 => x[0].iter().zip(&x[1]).map(|(l, r)| (l + r) * 0.5).collect(),
                        Layout::Surround51 if x.len() > 2 => x[2].clone(),
                        _ => x[0].clone(),
                    };
                    estimate = model.estimate(&mid);
                } else {
                    model.idle();
                }
                self.held.push_back(now);
                if self.held.len() > model::DELAY / 480 { self.held.pop_front().unwrap_or_default() } else { vec![None; INPUTS.len()] }
            }
        };
        let input = |i: usize| block.get(i).and_then(|b| b.as_deref());
        let state = self.core.process(input(0), input(1), input(2), estimate.as_deref(), outputs);
        if let Ok(mut s) = self.shown.try_lock() {
            *s = state;
        }
    }

    fn reset(&mut self) {
        self.core.reset();
        self.held.clear();
    }
}

struct InputControl {
    slot: usize,
    registry: RegistryClient,
    engine: Engine,
    flows: Flows,
}

impl ReceiverControl for InputControl {
    fn apply(&self, resource: &ReceiverResource) {
        let flow = match (&resource.sender_id, resource.master_enable) {
            (Some(id), true) => match self.registry.get_sender(id).map(|s| s.flow_id) {
                Ok(Some(f)) => Some(f),
                Ok(None) => return eprintln!("omp-dialog-clarity: Sender {id} hat keine flow_id"),
                Err(e) => return eprintln!("omp-dialog-clarity: Sender {id}: {e}"),
            },
            _ => None,
        };
        self.flows.lock().expect("lock poisoned")[self.slot] = flow.clone();
        connect(&self.engine, self.slot, flow);
    }
}

fn connect(engine: &Engine, slot: usize, flow: Option<String>) {
    let engine = engine.lock().expect("lock poisoned").clone();
    if let Some(e) = engine
        && let Err(err) = e.connect_input(slot, flow)
    {
        eprintln!("omp-dialog-clarity: {}: {err}", INPUTS[slot]);
    }
}

struct Store {
    desired: Mutex<Settings>,
    presets: Mutex<BTreeMap<String, Settings>>,
    last_error: Mutex<String>,
    shown: Shown,
    engine: Engine,
    model_files: Option<ModelFiles>,
    model_status: Arc<Mutex<Status>>,
    conns: Vec<Arc<ReceiverConnection<InputControl>>>,
    commands: UnboundedSender<()>,
}

fn active_name(a: Active) -> &'static str {
    match a {
        Active::Stems => "stems",
        Active::Model => "model",
        Active::Classic => "classic",
        Active::Bypass => "bypass",
    }
}

impl Store {
    fn want(&self, next: Settings) -> Result<(), String> {
        next.check()?;
        *self.desired.lock().expect("lock poisoned") = next;
        self.commands.send(()).map_err(|_| "Worker beendet".to_string())
    }

    fn set_param(&self, name: &str, value: &Value) -> Result<(), SetError> {
        let next = self.desired.lock().expect("lock poisoned").with(name, value).map_err(SetError::Rejected)?;
        match next {
            Some(next) => self.want(next).map_err(SetError::Rejected),
            None => Err(SetError::Unknown),
        }
    }

    fn inputs_live(&self) -> Vec<bool> {
        let engine = self.engine.lock().expect("lock poisoned").clone();
        engine.map_or_else(|| vec![false; 3], |e| e.shared.inputs.lock().expect("lock poisoned").iter().map(|i| i.live).collect())
    }

    /// `missing` (nicht installiert), `loading`, `ready`, `recovering`.
    fn model_state(&self) -> &'static str {
        if self.model_files.is_none() { "missing" } else { self.model_status.lock().expect("lock poisoned").state }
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
        for (name, kind) in [("loudnessMatch", ParamType::Boolean), ("language", ParamType::String)] {
            parameters.push(ParamSpec { name: name.into(), kind, unit: None, range: None, readonly: false });
        }
        for name in ["view", "presets", "state", "activeMode", "modelState", "timeOrigin", "lastError"] {
            parameters.push(ro(name, ParamType::String));
        }
        for name in ["flowing", "enhancing", "speechActive"] {
            parameters.push(ro(name, ParamType::Boolean));
        }
        for name in ["modelLate", "latencyMs", "loadPercent", "ldIn", "ldOut", "reductionDb", "loudnessIn", "loudnessOut", "ldr", "peakDb"] {
            parameters.push(ro(name, ParamType::Number));
        }
        let samples = (SHIFT + if self.model_files.is_some() { model::DELAY } else { 0 }) as u32 + 480;
        Descriptor {
            latency: Some(LatencyInfo { video: None, audio: Some(LatencyRange { min_latency_frames: samples, max_latency_frames: samples + 480 }), data: None, supports_delay_compensation: false }),
            parameters,
            methods: vec![
                method("setStrength", vec![arg("name", ParamType::String)]),
                method("setBypass", vec![arg("on", ParamType::Boolean)]),
                method("savePreset", vec![arg("name", ParamType::String)]),
                method("recallPreset", vec![arg("name", ParamType::String)]),
                method("deletePreset", vec![arg("name", ParamType::String)]),
            ],
        }
    }

    fn get(&self, name: &str) -> Option<Value> {
        let engine = self.engine.lock().expect("lock poisoned").clone();
        let (active, m) = *self.shown.lock().expect("lock poisoned");
        let one = |v: f32| json!((v as f64 * 10.0).round() / 10.0);
        Some(match name {
            // Alles für die Oberfläche in einer Abfrage.
            "view" => {
                let keys = ["state", "modelState", "modelLate", "activeMode", "enhancing", "speechActive", "latencyMs", "loadPercent", "ldIn", "ldOut", "reductionDb", "loudnessIn", "loudnessOut", "ldr", "peakDb", "lastError", "presets"];
                let mut doc: Map<String, Value> = keys.iter().filter_map(|k| Some((k.to_string(), self.get(k)?))).collect();
                doc.insert("inputs".into(), json!(self.inputs_live()));
                doc.insert("settings".into(), serde_json::to_value(&*self.desired.lock().expect("lock poisoned")).unwrap_or_default());
                json!(Value::Object(doc).to_string())
            }
            "presets" => json!(serde_json::to_string(&self.presets.lock().expect("lock poisoned").keys().collect::<Vec<_>>()).unwrap_or_default()),
            "state" => {
                let live = self.inputs_live();
                json!(if !self.last_error.lock().expect("lock poisoned").is_empty() { "error" } else if live[0] || live[1] { "ready" } else { "noInput" })
            }
            "activeMode" => json!(active_name(active)),
            "modelState" => json!(self.model_state()),
            "modelLate" => json!(self.model_status.lock().expect("lock poisoned").late),
            "enhancing" => json!(active != Active::Bypass && (self.inputs_live()[0] || self.inputs_live()[1])),
            "speechActive" => json!(m.speech_active),
            "timeOrigin" => json!("origin"),
            "lastError" => json!(self.last_error.lock().expect("lock poisoned").clone()),
            "flowing" => json!(engine.is_some_and(|e| e.flowing())),
            "latencyMs" => one(engine.map_or(0.0, |e| *e.shared.latency_ms.lock().expect("lock poisoned"))),
            "loadPercent" => one(engine.map_or(0.0, |e| *e.shared.load_percent.lock().expect("lock poisoned"))),
            "ldIn" => one(m.ld_in),
            "ldOut" => one(m.ld_out),
            "reductionDb" => one(m.reduction_db),
            "loudnessIn" => one(m.loudness_in),
            "loudnessOut" => one(m.loudness_out),
            // Abstand Programm − Sprache, wie EBU R 128 s4 ihn als LDR anzeigt (hier aus der geschätzten Sprache).
            "ldr" => one((10.0 * (1.0 + 10f32.powf(-m.ld_in / 10.0)).log10()).clamp(0.0, 60.0)),
            "peakDb" => one(m.peak_db),
            _ => return self.desired.lock().expect("lock poisoned").get(name),
        })
    }

    fn set(&self, name: &str, value: Value) -> Result<(), SetError> {
        match self.set_param(name, &value) {
            Err(SetError::Unknown) if self.get(name).is_some() => Err(SetError::ReadOnly),
            other => other,
        }
    }

    fn invoke(&self, name: &str, args: &Map<String, Value>) -> Result<(), InvokeError> {
        let text = |k: &str| args.get(k).and_then(Value::as_str).map(str::to_string).ok_or_else(|| InvokeError::Message(format!("{k} fehlt")));
        let msg = |e: SetError| match e {
            SetError::Rejected(r) => InvokeError::Message(r),
            _ => InvokeError::Message("abgelehnt".into()),
        };
        let gone = |n: &str| InvokeError::Message(format!("Preset „{n}“ gibt es nicht"));
        match name {
            "setStrength" => self.set_param("strength", &json!(text("name")?)).map_err(msg),
            "setBypass" => {
                let on = args.get("on").and_then(Value::as_bool).ok_or_else(|| InvokeError::Message("on fehlt".into()))?;
                self.set_param("mode", &json!(if on { "bypass" } else { "auto" })).map_err(msg)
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
                let name = text("name")?;
                let next = self.presets.lock().expect("lock poisoned").get(&name).cloned().ok_or_else(|| gone(&name))?;
                self.want(next).map_err(InvokeError::Message)
            }
            "deletePreset" => {
                let name = text("name")?;
                self.presets.lock().expect("lock poisoned").remove(&name).map(|_| ()).ok_or_else(|| gone(&name))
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
                *self.desired.lock().expect("lock poisoned") = next;
                let _ = self.commands.send(());
            }
            return reply(200, json!({"ok": true}));
        }
        let to_raw = |(status, content_type, body)| RawResponse { status, content_type, body };
        root_discovery(method, path)
            .or_else(|| list_ids(method, path, "receivers", &self.conns.iter().map(|c| c.id()).collect::<Vec<_>>()))
            .or_else(|| bulk_discovery(method, path))
            .or_else(|| bulk_patch(method, path, "receivers", body, |rid, params| self.conns.iter().find(|c| c.id() == rid).map(|c| c.patch_staged(params).0)))
            .or_else(|| bulk_patch(method, path, "senders", body, |_, _| None))
            .or_else(|| self.conns.iter().find_map(|c| c.handle(method, path, body)))
            .map(to_raw)
    }

    fn extra_options(&self, path: &str) -> Option<Vec<&'static str>> {
        self.conns.iter().find_map(|c| c.cors_methods(path)).or_else(|| bulk_cors_methods(path, "senders")).or_else(|| bulk_cors_methods(path, "receivers"))
    }
}

fn env_or(key: &str, fallback: &str) -> String {
    std::env::var(key).ok().filter(|v| !v.is_empty()).unwrap_or_else(|| fallback.to_string())
}

fn initial_settings() -> Settings {
    let mut s = Settings::default();
    for (env, name) in [("OMP_CLARITY_LAYOUT", "layout"), ("OMP_CLARITY_OUTPUT_LAYOUT", "outputLayout"), ("OMP_CLARITY_MODE", "mode"), ("OMP_CLARITY_STRENGTH", "strength"), ("OMP_CLARITY_LANGUAGE", "language")] {
        let value = env_or(env, "");
        if value.is_empty() {
            continue;
        }
        match s.with(name, &json!(value)) {
            Ok(Some(next)) => s = next,
            _ => eprintln!("omp-dialog-clarity: {env}={value} ignoriert"),
        }
    }
    s
}

fn symbols(layout: Layout) -> Vec<SourceChannel> {
    // Mono trägt das Kanalsymbol HI (IS-04 `channels[]`), sonst die üblichen Lautsprechersymbole.
    let names: &[&str] = match layout {
        Layout::Mono => &["HI"],
        Layout::Stereo => &["L", "R"],
        Layout::Surround51 => &["L", "R", "C", "LFE", "Ls", "Rs"],
    };
    names.iter().map(|n| SourceChannel { label: n.to_string(), symbol: Some(n.to_string()) }).collect()
}

struct Worker {
    store: Arc<Store>,
    handle: NodeHandle,
    ctx: Arc<MxlContext>,
    label: String,
    sender_id: String,
    flows: Flows,
    /// (Eingangs-, Ausgangs-Layout) der laufenden Engine.
    running: Option<(Layout, Layout)>,
}

impl Worker {
    async fn apply(&mut self) {
        let want = self.store.desired.lock().expect("lock poisoned").clone();
        let layouts = (want.input_layout(), want.out_layout());
        if self.running != Some(layouts) {
            match self.start_engine(&want).await {
                Ok(()) => self.store.last_error.lock().expect("lock poisoned").clear(),
                Err(e) => {
                    eprintln!("omp-dialog-clarity: {e}");
                    *self.store.last_error.lock().expect("lock poisoned") = e.clone();
                    return self.handle.publish_alert(e).await;
                }
            }
            self.running = Some(layouts);
        }
        let engine = self.store.engine.lock().expect("lock poisoned").clone();
        if let Some(engine) = engine {
            let params = want.params();
            engine.with(move |p| p.set_params(params));
        }
    }

    /// Neuer Ausgangs-Flow (bei anderem Layout); der Sender behält seine ID, die Eingänge bleiben verbunden.
    async fn start_engine(&mut self, want: &Settings) -> Result<(), String> {
        let had = self.store.engine.lock().expect("lock poisoned").take().is_some();
        if had && let Err(e) = self.handle.remove_sender(&self.sender_id).await {
            eprintln!("omp-dialog-clarity: remove_sender: {e}");
        }
        let (input, out) = (want.input_layout(), want.out_layout());
        let channels = out.channels();
        let flow_id = omp_node_sdk::idgen::new_v4();
        let output = Output { flow_def: audio_flow_def(&flow_id, &self.label, RATE, channels as u32), flow_id: flow_id.clone(), channels, sample_rate: RATE };
        let params = want.params();
        let proc = ClarityProc {
            core: Clarity::new(input, out, params),
            shown: self.store.shown.clone(),
            layout: input,
            model: self.store.model_files.clone().map(|f| Model::new(f, self.store.model_status.clone())),
            held: VecDeque::new(),
            mode: params.mode,
        };
        let engine = Arc::new(RawProc::start(self.ctx.clone(), INPUTS.len(), output, proc, "clarity")?);
        *self.store.engine.lock().expect("lock poisoned") = Some(engine);
        let flows = self.flows.lock().expect("lock poisoned").clone();
        for (slot, flow) in flows.into_iter().enumerate() {
            connect(&self.store.engine, slot, flow);
        }
        let spec = SenderSpec {
            id: Some(self.sender_id.clone()),
            transport: Some(TRANSPORT_MXL.to_string()),
            flow: Some(FlowSpec::Audio { id: Some(flow_id), sample_rate_numerator: RATE, channel_count: channels as u32, media_type: "audio/float32".to_string(), bit_depth: 32, source_id: None }),
            label: Some("Klare Sprache".to_string()),
            audio_channels: Some(symbols(out)),
            ..Default::default()
        };
        self.handle.add_sender(spec).await.map_err(|e| format!("Sender: {e}"))?;
        Ok(())
    }
}

#[tokio::main(flavor = "current_thread")]
async fn main() -> Result<(), Box<dyn std::error::Error + Send + Sync>> {
    let label = env_or("OMP_LABEL", "Clear Speech");
    let registry_url = env_or("OMP_REGISTRY_URL", "http://127.0.0.1:8010");
    let ctx = Arc::new(MxlContext::new(&env_or("OMP_MXL_DOMAIN", "/dev/shm/omp-mxl"))?);

    let registry = RegistryClient::new(registry_url.clone());
    let engine: Engine = Arc::default();
    let flows: Flows = Arc::default();
    let ids: [String; 3] = std::array::from_fn(|_| omp_node_sdk::idgen::new_v4());
    let conns: Vec<_> = ids
        .iter()
        .enumerate()
        .map(|(slot, id)| Arc::new(ReceiverConnection::new(id.clone(), InputControl { slot, registry: registry.clone(), engine: engine.clone(), flows: flows.clone() })))
        .collect();
    let receivers: Vec<ReceiverSpec> = ids
        .iter()
        .zip(INPUTS)
        .map(|(id, name)| ReceiverSpec { id: Some(id.clone()), transport: Some(TRANSPORT_MXL.to_string()), media_types: Some(vec!["audio/float32".to_string()]), label: Some(name.to_string()), ..Default::default() })
        .collect();
    let (commands, mut rx) = unbounded_channel::<()>();
    let store = Arc::new(Store {
        desired: Mutex::new(initial_settings()),
        presets: Mutex::default(),
        last_error: Mutex::default(),
        shown: Arc::new(Mutex::new((Active::Bypass, Meters::default()))),
        engine: engine.clone(),
        model_files: ModelFiles::find(env_or("OMP_CLARITY_MODEL", "data/dialog-clarity/DeepFilterNet3_onnx.tar.gz").into()),
        model_status: Arc::default(),
        conns,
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
            receivers,
            instance_id: std::env::var("OMP_INSTANCE_ID").ok(),
            media_ready: omp_node_sdk::MediaReadySource::Probe(Arc::new(move || probe.lock().expect("lock poisoned").as_ref().is_some_and(|e| e.flowing()))),
        },
        store.clone(),
    )
    .await?;

    let mut worker = Worker { store: store.clone(), handle, ctx, label, sender_id: omp_node_sdk::idgen::new_v4(), flows, running: None };
    let _ = commands.send(());
    // Fällt eine Sprachspur im Betrieb aus, sagt es eine Meldung (mit Entwarnung).
    let mut tick = tokio::time::interval(std::time::Duration::from_secs(2));
    let (mut had_stems, mut lost, mut model_lost) = (false, false, false);
    let run = async {
        loop {
            tokio::select! {
                msg = rx.recv() => {
                    if msg.is_none() { break; }
                    while rx.try_recv().is_ok() {}
                    worker.apply().await;
                }
                _ = tick.tick() => {
                    let uses_model = matches!(store.desired.lock().expect("lock poisoned").mode.as_str(), "auto" | "model");
                    let failed = uses_model && store.model_state() == "recovering";
                    if failed != model_lost {
                        model_lost = failed;
                        let (state, text) = if failed { ("raised", "Sprachmodell ausgefallen, Klare Sprache läuft vereinfacht weiter") } else { ("cleared", "Sprachmodell läuft wieder") };
                        worker.handle.publish_alert_ex("dialog-clarity-fallback", state, "warning", "Modell", text).await;
                    }
                    let stems = store.shown.lock().expect("lock poisoned").0 == Active::Stems;
                    let wanted = matches!(store.desired.lock().expect("lock poisoned").mode.as_str(), "auto" | "stems");
                    let speech_connected = worker.flows.lock().expect("lock poisoned")[1].is_some();
                    let now_lost = had_stems && !stems && wanted && speech_connected;
                    had_stems |= stems;
                    if now_lost != lost {
                        lost = now_lost;
                        let (state, text) = if lost { ("raised", "Sprachspur ausgefallen, Klare Sprache läuft vereinfacht weiter") } else { ("cleared", "Sprachspur wieder da") };
                        worker.handle.publish_alert_ex("dialog-clarity-fallback", state, "warning", "Sprache", text).await;
                    }
                }
            }
        }
    };
    tokio::select! {
        _ = tokio::signal::ctrl_c() => eprintln!("omp-dialog-clarity: shutdown requested"),
        _ = run => {},
    }
    Ok(())
}
