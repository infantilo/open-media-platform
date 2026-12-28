//! omp-plugin-host (UMSETZUNG.md Kapitel 139): CLAP-Plugins als Ton-Node, Mono bis 7.1.4. Der Node selbst lädt keinen
//! fremden Code; das tut `omp-plugin-worker` in bubblewrap. Ein MXL-Eingang, ein MXL-Ausgang, jedes Sample behält
//! seinen Ursprungsindex.
//!
//! `omp-plugin-host list | approve <datei> | revoke <datei>` verwaltet die Freigaben dieses Rechners.

mod input;
mod supervisor;
mod uibundle;

use base64::Engine as _;
use base64::engine::general_purpose::STANDARD;
use std::collections::BTreeMap;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU64, Ordering::Relaxed};
use std::sync::mpsc::Sender;
use std::sync::{Arc, Mutex};

use omp_mediaio::mxl::{MxlContext, audio_flow_def};
use omp_mediaio::rawproc::{Output, RawProc};
use omp_node_sdk::connection::{ReceiverConnection, bulk_cors_methods, bulk_discovery, bulk_patch, list_ids, root_discovery};
use omp_node_sdk::is04::{RegistryClient, SourceChannel, TRANSPORT_MXL};
use omp_node_sdk::node::FlowSpec;
use omp_node_sdk::{
    Descriptor, InvokeError, LatencyInfo, LatencyRange, MethodArg, MethodSpec, NodeConfig, NodeHandle, ParamSpec, ParamStore, ParamType, Range,
    RawResponse, ReceiverSpec, SenderSpec, SetError,
};
use omp_plugin_host::catalog::{Entry, Policy, format_of, vst3_preset_files};
use omp_plugin_host::link::{Launch, scan};
use omp_plugin_host::proc::{PluginProc, Stats};
use omp_plugin_host::settings::{ChainEntry, LAYOUTS, RESERVE_MAX, RESERVE_MIN, Settings, channel_names, check_chain};
use omp_plugin_ipc::{BLOCK, RATE};
use serde_json::{Map, Value, json};
use tokio::sync::mpsc::{UnboundedSender, unbounded_channel};

use input::{InputControl, connect};
use supervisor::{PresetSource, Cmd, Engine, Runtime, Supervisor};

type Presets = BTreeMap<String, Vec<ChainEntry>>;

struct Store {
    settings: Arc<Mutex<Settings>>,
    presets: Mutex<Presets>,
    runtime: Arc<Mutex<Runtime>>,
    catalog: Arc<Mutex<Vec<Entry>>>,
    stats: Arc<Stats>,
    engine: Engine,
    policy: Policy,
    launch: Launch,
    conn: Arc<ReceiverConnection<InputControl>>,
    supervisor: Mutex<Sender<Cmd>>,
    /// Engine mit anderem Layout oder anderer Reserve nötig.
    restart_engine: UnboundedSender<()>,
    next_uid: AtomicU64,
}

fn clap_uid(e: &mut ChainEntry, next: &AtomicU64) {
    e.uid = next.fetch_add(1, Relaxed);
}

impl Store {
    fn send(&self, cmd: Cmd) {
        let _ = self.supervisor.lock().expect("lock poisoned").send(cmd);
    }

    /// Übernimmt einen geprüften Stand und baut neu auf, was sich geändert hat.
    fn want(&self, mut next: Settings) -> Result<(), String> {
        next.check()?;
        next.chain.iter_mut().filter(|e| e.uid == 0).for_each(|e| clap_uid(e, &self.next_uid));
        let mut current = self.settings.lock().expect("lock poisoned");
        let engine = current.layout != next.layout || current.reserve != next.reserve;
        *current = next;
        drop(current);
        if engine {
            let _ = self.restart_engine.send(());
        } else {
            self.send(Cmd::Rebuild);
        }
        Ok(())
    }

    fn current(&self) -> Settings {
        self.settings.lock().expect("lock poisoned").clone()
    }

    fn state_name(&self) -> &'static str {
        {
            let runtime = self.runtime.lock().expect("lock poisoned");
            match runtime.phase {
                "starting" => return "loading",
                "crashed" | "held" | "error" => return "error",
                // Ein Plugin fehlt oder ist gesperrt: die Kette läuft, aber nicht wie eingestellt.
                _ if runtime.slots.iter().any(|s| !s.info.error.is_empty()) => return "error",
                _ => {}
            }
        }
        let engine = self.engine.lock().expect("lock poisoned").clone();
        let connected = engine.is_some_and(|e| e.shared.inputs.lock().expect("lock poisoned").first().is_some_and(|i| i.live));
        if connected { "ready" } else { "noInput" }
    }

    /// Alles für die Oberfläche in einer Abfrage.
    fn view(&self) -> Value {
        let settings = self.current();
        let runtime = self.runtime.lock().expect("lock poisoned");
        let chain: Vec<Value> = settings
            .chain
            .iter()
            .map(|e| {
                let slot = runtime.slots.iter().find(|s| s.uid == e.uid).cloned().unwrap_or_default();
                json!({
                    "name": if slot.info.name.is_empty() { &e.name } else { &slot.info.name },
                    "id": e.id, "file": e.file, "bypass": e.bypass, "version": slot.info.version,
                    "loaded": slot.info.loaded, "error": slot.info.error, "latency": slot.info.latency, "mode": slot.info.mode,
                    "params": slot.info.params,
                    "factory": slot.info.presets.iter().cloned().chain(self.preset_files(e).into_iter().map(|p| p.0)).collect::<Vec<_>>(),
                    "values": slot.values,
                })
            })
            .collect();
        let (phase, error, latency, crashes) = (runtime.phase, runtime.error.clone(), runtime.latency, runtime.crashes);
        drop(runtime);
        let mut doc = json!({
            "phase": phase, "error": error, "pluginLatency": latency, "crashes": crashes, "chain": chain,
            "layout": settings.layout, "reserve": settings.reserve, "bypass": settings.bypass,
            "presets": self.presets.lock().expect("lock poisoned").keys().collect::<Vec<_>>(),
            "layouts": LAYOUTS.iter().map(|(n, _)| n).collect::<Vec<_>>(),
        });
        for k in ["state", "flowing", "loadPercent", "misses", "badValues"] {
            doc[k] = self.get(k).unwrap_or_default();
        }
        doc
    }

    /// Werkspresets als Dateien (nur VST3); sie folgen in der Liste auf die des Plugins.
    fn preset_files(&self, entry: &ChainEntry) -> Vec<(String, PathBuf)> {
        if entry.format != "vst3" {
            return Vec::new();
        }
        let vendor = self.catalog.lock().expect("lock poisoned").iter().find(|c| c.file == entry.file && c.id == entry.id).map(|c| c.vendor.clone()).unwrap_or_default();
        let mut roots = vec![PathBuf::from("/usr/share/vst3/presets"), PathBuf::from("/usr/local/share/vst3/presets")];
        if let Ok(home) = std::env::var("HOME") {
            roots.insert(0, PathBuf::from(home).join(".vst3/presets"));
        }
        vst3_preset_files(&roots, &vendor, &entry.name)
    }

    fn load_preset(&self, uid: u64, source: PresetSource) -> Result<(), String> {
        let (reply, answer) = std::sync::mpsc::channel();
        self.send(Cmd::Preset { uid, source, reply });
        answer.recv_timeout(std::time::Duration::from_secs(20)).map_err(|_| "Plugin-Prozess antwortet nicht".to_string())?
    }

    fn add(&self, file: &str, id: &str) -> Result<(), String> {
        self.policy.check(file)?;
        let found = scan(&self.launch, Path::new(file), std::time::Duration::from_secs(20))?;
        let found = found.into_iter().find(|f| f.id == id).ok_or_else(|| format!("Plugin {id} gibt es in der Datei nicht"))?;
        let mut next = self.current();
        let format = format_of(file).ok_or("unbekanntes Plugin-Format")?.to_string();
        next.chain.push(ChainEntry { format, file: file.into(), id: found.id, name: found.name, plugin_version: found.version, ..Default::default() });
        self.want(next)
    }

    fn approvals(&self) -> Value {
        let approved = self.policy.approved();
        let files: Vec<Value> = self
            .policy
            .files()
            .iter()
            .map(|f| {
                let hash = omp_plugin_host::catalog::sha256(f).unwrap_or_default();
                json!({"file": f.to_string_lossy(), "sha256": hash, "approved": approved.contains_key(&hash)})
            })
            .collect();
        json!({"files": files, "required": self.policy.required})
    }

    /// Nur gefundene Dateien: freigeben lässt sich nichts außerhalb der Plugin-Ordner.
    fn set_approval(&self, file: &str, approved: bool) -> Result<(), String> {
        let file = self.policy.files().into_iter().find(|f| f.as_os_str() == file).ok_or("Datei liegt in keinem Plugin-Ordner")?;
        if approved {
            self.policy.approve(&file)?;
        } else {
            self.policy.revoke(&file)?;
        }
        self.rescan();
        self.send(Cmd::Rebuild);
        Ok(())
    }

    fn rescan(&self) {
        let (policy, launch, catalog) = (self.policy.clone(), self.launch.clone(), self.catalog.clone());
        std::thread::spawn(move || {
            let found = policy.scan_all(&launch);
            *catalog.lock().expect("lock poisoned") = found;
        });
    }
}

fn ro(name: &str, kind: ParamType) -> ParamSpec {
    ParamSpec { name: name.into(), kind, unit: None, range: None, readonly: true }
}

fn method(name: &str, args: &[(&str, ParamType)]) -> MethodSpec {
    MethodSpec { name: name.into(), args: args.iter().map(|(n, k)| MethodArg { name: (*n).into(), kind: k.clone() }).collect() }
}

impl ParamStore for Store {
    fn descriptor(&self) -> Descriptor {
        let mut parameters = vec![
            ParamSpec { name: "layout".into(), kind: ParamType::Enum, unit: None, range: Some(Range::Enum { values: LAYOUTS.iter().map(|(n, _)| n.to_string()).collect() }), readonly: false },
            ParamSpec { name: "reserve".into(), kind: ParamType::Number, unit: Some("samples".into()), range: Some(Range::Number { min: RESERVE_MIN as f64, max: RESERVE_MAX as f64 }), readonly: false },
            ParamSpec { name: "bypass".into(), kind: ParamType::Boolean, unit: None, range: None, readonly: false },
        ];
        for name in ["view", "catalog", "state", "timeOrigin", "lastError"] {
            parameters.push(ro(name, ParamType::String));
        }
        parameters.push(ro("flowing", ParamType::Boolean));
        for name in ["latencyMs", "pluginLatency", "loadPercent", "misses", "badValues", "crashes"] {
            parameters.push(ro(name, ParamType::Number));
        }
        let reserve = self.current().reserve;
        let number = ParamType::Number;
        let text = ParamType::String;
        Descriptor {
            latency: Some(LatencyInfo { video: None, audio: Some(LatencyRange { min_latency_frames: reserve, max_latency_frames: reserve + BLOCK as u32 }), data: None, supports_delay_compensation: false }),
            parameters,
            methods: vec![
                method("addPlugin", &[("file", text.clone()), ("id", text.clone())]),
                method("removePlugin", &[("index", number.clone())]),
                method("movePlugin", &[("index", number.clone()), ("to", number.clone())]),
                method("setBypass", &[("index", number.clone()), ("on", ParamType::Boolean)]),
                method("setParam", &[("index", number.clone()), ("param", number.clone()), ("value", number.clone())]),
                method("savePreset", &[("name", text.clone())]),
                method("recallPreset", &[("name", text.clone())]),
                method("deletePreset", &[("name", text.clone())]),
                method("importPreset", &[("index", number.clone()), ("name", text.clone()), ("data", text.clone())]),
                method("loadFactoryPreset", &[("index", number.clone()), ("preset", number.clone())]),
                method("rescan", &[]),
                method("release", &[]),
            ],
        }
    }

    fn get(&self, name: &str) -> Option<Value> {
        let engine = self.engine.lock().expect("lock poisoned").clone();
        let ms = |v: f32| json!((v as f64 * 10.0).round() / 10.0);
        Some(match name {
            "view" => json!(self.view().to_string()),
            "catalog" => json!(serde_json::to_string(&*self.catalog.lock().expect("lock poisoned")).unwrap_or_default()),
            "layout" => json!(self.current().layout),
            "reserve" => json!(self.current().reserve),
            "bypass" => json!(self.current().bypass),
            "state" => json!(self.state_name()),
            "timeOrigin" => json!("origin"),
            "lastError" => json!(self.runtime.lock().expect("lock poisoned").error.clone()),
            "flowing" => json!(engine.is_some_and(|e| e.flowing())),
            "latencyMs" => ms(engine.map_or(0.0, |e| *e.shared.latency_ms.lock().expect("lock poisoned"))),
            "loadPercent" => ms(engine.map_or(0.0, |e| *e.shared.load_percent.lock().expect("lock poisoned"))),
            "pluginLatency" => json!(self.runtime.lock().expect("lock poisoned").latency),
            "crashes" => json!(self.runtime.lock().expect("lock poisoned").crashes),
            "misses" => json!(self.stats.misses.load(Relaxed)),
            "badValues" => json!(self.stats.bad_values.load(Relaxed)),
            _ => return None,
        })
    }

    fn set(&self, name: &str, value: Value) -> Result<(), SetError> {
        let mut next = self.current();
        let bad = || SetError::Rejected(format!("{name}: falscher Typ"));
        match name {
            "layout" => next.layout = value.as_str().ok_or_else(bad)?.to_string(),
            "reserve" => next.reserve = value.as_f64().filter(|v| v.is_finite()).ok_or_else(bad)?.round().clamp(0.0, u32::MAX as f64) as u32,
            "bypass" => next.bypass = value.as_bool().ok_or_else(bad)?,
            _ => return Err(if self.get(name).is_some() { SetError::ReadOnly } else { SetError::Unknown }),
        }
        next.check().map_err(SetError::Rejected)?;
        if name == "bypass" {
            // Ohne Worker-Neustart.
            let on = next.bypass;
            *self.settings.lock().expect("lock poisoned") = next;
            if let Some(e) = self.engine.lock().expect("lock poisoned").clone() {
                e.with(move |p| p.set_bypass(on));
            }
            return Ok(());
        }
        self.want(next).map_err(SetError::Rejected)
    }

    fn invoke(&self, name: &str, args: &Map<String, Value>) -> Result<(), InvokeError> {
        let msg = |s: String| InvokeError::Message(s);
        let text = |k: &str| args.get(k).and_then(Value::as_str).map(str::to_string).ok_or_else(|| msg(format!("{k} fehlt")));
        let index = |k: &str, len: usize| {
            args.get(k).and_then(Value::as_f64).filter(|v| *v >= 0.0 && v.fract() == 0.0 && (*v as usize) < len).map(|v| v as usize).ok_or_else(|| msg(format!("{k}: ungültige Stelle")))
        };
        let mut next = self.current();
        let len = next.chain.len();
        match name {
            "addPlugin" => self.add(&text("file")?, &text("id")?).map_err(msg),
            "removePlugin" => {
                next.chain.remove(index("index", len)?);
                self.want(next).map_err(msg)
            }
            "movePlugin" => {
                let entry = next.chain.remove(index("index", len)?);
                let to = index("to", len)?;
                next.chain.insert(to, entry);
                self.want(next).map_err(msg)
            }
            "setBypass" => {
                let i = index("index", len)?;
                let on = args.get("on").and_then(Value::as_bool).ok_or_else(|| msg("on fehlt".into()))?;
                let uid = next.chain[i].uid;
                next.chain[i].bypass = on;
                *self.settings.lock().expect("lock poisoned") = next;
                self.send(Cmd::Bypass { uid, on });
                Ok(())
            }
            "setParam" => {
                let i = index("index", len)?;
                let param = args.get("param").and_then(Value::as_u64).and_then(|v| u32::try_from(v).ok()).ok_or_else(|| msg("param fehlt".into()))?;
                let value = args.get("value").and_then(Value::as_f64).filter(|v| v.is_finite()).ok_or_else(|| msg("value fehlt".into()))?;
                let uid = next.chain[i].uid;
                let value = {
                    let runtime = self.runtime.lock().expect("lock poisoned");
                    let slot = runtime.slots.iter().find(|s| s.uid == uid && s.info.loaded).ok_or_else(|| {
                        msg(if runtime.phase == "starting" { "Plugin wird gerade geladen, gleich noch einmal".into() } else { "Plugin ist nicht geladen".into() })
                    })?;
                    let p = slot.info.params.iter().find(|p| p.id == param && !p.readonly).ok_or_else(|| msg("Parameter gibt es nicht".into()))?;
                    value.clamp(p.min.min(p.max), p.max.max(p.min))
                };
                next.chain[i].params.insert(param, value);
                next.chain[i].unsaved.insert(param, value);
                *self.settings.lock().expect("lock poisoned") = next;
                self.send(Cmd::Set { uid, param, value });
                Ok(())
            }
            "savePreset" => {
                let name = text("name")?;
                if name.trim().is_empty() || name.chars().count() > 64 {
                    return Err(msg("Name mit 1 bis 64 Zeichen".into()));
                }
                let mut presets = self.presets.lock().expect("lock poisoned");
                if presets.len() >= 32 && !presets.contains_key(&name) {
                    return Err(msg("höchstens 32 Presets".into()));
                }
                presets.insert(name, next.chain);
                Ok(())
            }
            "recallPreset" => {
                let name = text("name")?;
                next.chain = self.presets.lock().expect("lock poisoned").get(&name).cloned().ok_or_else(|| msg(format!("Preset „{name}“ gibt es nicht")))?;
                next.chain.iter_mut().for_each(|e| e.uid = 0);
                self.want(next).map_err(msg)
            }
            "deletePreset" => {
                let name = text("name")?;
                self.presets.lock().expect("lock poisoned").remove(&name).map(|_| ()).ok_or_else(|| msg(format!("Preset „{name}“ gibt es nicht")))
            }
            "importPreset" => {
                let i = index("index", len)?;
                let (name, data) = (text("name")?, text("data")?);
                if name.is_empty() || name.chars().count() > 200 || data.len() > MAX_IMPORT_BASE64 {
                    return Err(msg("Presetdatei: höchstens 6 MiB".into()));
                }
                self.load_preset(next.chain[i].uid, PresetSource::File { name, data }).map_err(msg)
            }
            "loadFactoryPreset" => {
                let i = index("index", len)?;
                let entry = &next.chain[i];
                let own = {
                    let runtime = self.runtime.lock().expect("lock poisoned");
                    runtime.slots.iter().find(|s| s.uid == entry.uid && s.info.loaded).map(|s| s.info.presets.len()).ok_or_else(|| msg("Plugin ist nicht geladen".into()))?
                };
                let files = self.preset_files(entry);
                let n = index("preset", own + files.len())?;
                let source = match n.checked_sub(own) {
                    None => PresetSource::Factory(n),
                    Some(f) => {
                        let path = &files[f].1;
                        let data = std::fs::metadata(path).ok().filter(|m| m.len() <= 6 << 20).and_then(|_| std::fs::read(path).ok()).ok_or_else(|| msg("Presetdatei nicht lesbar oder zu groß".into()))?;
                        PresetSource::File { name: "factory.vstpreset".into(), data: STANDARD.encode(data) }
                    }
                };
                self.load_preset(entry.uid, source).map_err(msg)
            }
            "rescan" => {
                self.rescan();
                Ok(())
            }
            "release" => {
                self.send(Cmd::Release);
                Ok(())
            }
            _ => Err(InvokeError::Unknown),
        }
    }

    fn extra_route(&self, method: &str, path: &str, body: &[u8]) -> Option<RawResponse> {
        if let Some(r) = uibundle::route(method, path) {
            return Some(r);
        }
        let reply = |status, v: Value| Some(RawResponse { status, content_type: "application/json", body: serde_json::to_vec(&v).unwrap_or_default() });
        // Freigaben: nur über die Admin-Route des Orchestrators (der normale Node-Proxy kennt den Pfad nicht).
        if path == "/approvals" && method == "GET" {
            return reply(200, self.approvals());
        }
        if path == "/approvals" && method == "POST" {
            let v = serde_json::from_slice::<Value>(body).unwrap_or_default();
            let (Some(file), Some(approved)) = (v.get("file").and_then(Value::as_str), v.get("approved").and_then(Value::as_bool)) else {
                return reply(400, json!({"error": "file und approved erwartet"}));
            };
            return match self.set_approval(file, approved) {
                Ok(()) => reply(200, self.approvals()),
                Err(e) => reply(400, json!({"error": e})),
            };
        }
        if path == "/state" && method == "GET" {
            return reply(200, json!({"state": {"version": 1, "settings": self.current(), "presets": &*self.presets.lock().expect("lock poisoned")}}));
        }
        if path == "/state" && method == "POST" {
            let Ok(v) = serde_json::from_slice::<Value>(body) else { return reply(400, json!({"error": "invalid JSON body"})) };
            let Some(state) = v.get("state") else { return reply(400, json!({"error": "state fehlt"})) };
            let presets: Option<Presets> = match state.get("presets").map(|p| serde_json::from_value(p.clone())).transpose() {
                Ok(p) => p,
                Err(e) => return reply(400, json!({"error": format!("Presets: {e}")})),
            };
            if let Some(p) = &presets
                && let Err(e) = if p.len() > 32 { Err("höchstens 32 Presets".into()) } else { p.values().try_for_each(|c| check_chain(c)) }
            {
                return reply(400, json!({"error": e}));
            }
            if let Some(s) = state.get("settings") {
                let mut next: Settings = match serde_json::from_value(s.clone()) {
                    Ok(n) => n,
                    Err(e) => return reply(400, json!({"error": format!("Einstellungen: {e}")})),
                };
                next.chain.iter_mut().for_each(|e| e.uid = 0);
                // Fehlende Plugins sind kein Fehler: der Eintrag bleibt, der Ton läuft durch.
                if let Err(e) = self.want(next) {
                    return reply(400, json!({"error": e}));
                }
            }
            if let Some(p) = presets {
                *self.presets.lock().expect("lock poisoned") = p;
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

/// Debian/Ubuntu legen Plugins zusätzlich je Architektur ab.
const MULTIARCH: &str = if cfg!(target_arch = "aarch64") { "/usr/lib/aarch64-linux-gnu" } else { "/usr/lib/x86_64-linux-gnu" };
/// Presetdatei als Base64 (rund 6 MiB Datei).
const MAX_IMPORT_BASE64: usize = 8 << 20;

fn policy() -> Policy {
    let home = PathBuf::from(env_or("HOME", "/nonexistent"));
    let mut dirs: Vec<PathBuf> = Vec::new();
    for var in ["OMP_PLUGIN_PATH", "CLAP_PATH", "LV2_PATH", "VST3_PATH"] {
        dirs.extend(env_or(var, "").split(':').filter(|d| !d.is_empty()).map(PathBuf::from));
    }
    for (own, name) in [(".clap", "clap"), (".lv2", "lv2"), (".vst3", "vst3")] {
        dirs.push(home.join(own));
        for root in ["/usr/lib", "/usr/local/lib", "/usr/lib64", MULTIARCH] {
            dirs.push(PathBuf::from(root).join(name));
        }
    }
    let dirs = dirs.into_iter().filter_map(|d| std::path::absolute(d).ok()).collect();
    let approvals = std::env::var("OMP_PLUGIN_APPROVALS").ok().filter(|v| !v.is_empty()).map_or_else(|| home.join(".config/omp/plugin-approvals.json"), PathBuf::from);
    Policy { dirs, approvals, required: env_or("OMP_PLUGIN_APPROVAL", "required") != "off" }
}

fn launch() -> Launch {
    let worker = std::env::var("OMP_PLUGIN_WORKER").ok().filter(|v| !v.is_empty()).map(PathBuf::from).unwrap_or_else(|| {
        std::env::current_exe().ok().and_then(|p| p.parent().map(|d| d.join("omp-plugin-worker"))).unwrap_or_else(|| "omp-plugin-worker".into())
    });
    Launch { worker, sandbox: env_or("OMP_PLUGIN_SANDBOX", "namespace") != "none" }
}

fn cli(args: &[String]) -> Result<(), String> {
    let policy = policy();
    let file = || args.get(1).map(|f| std::path::absolute(f).unwrap_or_else(|_| f.into())).ok_or("Datei fehlt".to_string());
    match args[0].as_str() {
        "list" => {
            let approved = policy.approved();
            for f in policy.files() {
                let hash = omp_plugin_host::catalog::sha256(&f).unwrap_or_default();
                println!("{}  {}", if approved.contains_key(&hash) { "freigegeben      " } else { "nicht freigegeben" }, f.display());
            }
            println!("Plugin-Ordner: {}", policy.dirs.iter().map(|d| d.display().to_string()).collect::<Vec<_>>().join(", "));
            println!("Freigaben: {}", policy.approvals.display());
            Ok(())
        }
        "approve" => {
            let file = file()?;
            println!("freigegeben: {} ({})", file.display(), policy.approve(&file)?);
            Ok(())
        }
        "revoke" => policy.revoke(&file()?),
        other => Err(format!("unbekannt: {other} (list | approve <datei> | revoke <datei>)")),
    }
}

struct Output_ {
    store: Arc<Store>,
    handle: NodeHandle,
    ctx: Arc<MxlContext>,
    label: String,
    sender_id: String,
    input_flow: Arc<Mutex<Option<String>>>,
}

impl Output_ {
    /// Neuer Ausgangs-Flow (anderes Layout oder andere Reserve); der Sender behält seine ID, der Eingang bleibt verbunden.
    async fn start_engine(&mut self) -> Result<(), String> {
        let want = self.store.current();
        let had = self.store.engine.lock().expect("lock poisoned").take().is_some();
        if had && let Err(e) = self.handle.remove_sender(&self.sender_id).await {
            eprintln!("omp-plugin-host: remove_sender: {e}");
        }
        let names = channel_names(&want.layout);
        let channels = names.len();
        let flow_id = omp_node_sdk::idgen::new_v4();
        let output = Output { flow_def: audio_flow_def(&flow_id, &self.label, RATE, channels as u32), flow_id: flow_id.clone(), channels, sample_rate: RATE };
        let proc = PluginProc::new(want.reserve as usize, channels, self.store.stats.clone());
        let engine = Arc::new(RawProc::start(self.ctx.clone(), 1, output, proc, "plugin-host")?);
        *self.store.engine.lock().expect("lock poisoned") = Some(engine);
        connect(&self.store.engine, self.input_flow.lock().expect("lock poisoned").clone());
        let spec = SenderSpec {
            id: Some(self.sender_id.clone()),
            transport: Some(TRANSPORT_MXL.to_string()),
            flow: Some(FlowSpec::Audio { id: Some(flow_id), sample_rate_numerator: RATE, channel_count: channels as u32, media_type: "audio/float32".to_string(), bit_depth: 32, source_id: None }),
            label: Some("Ausgang".to_string()),
            audio_channels: Some(names.iter().map(|n| SourceChannel { label: n.to_string(), symbol: (channels > 1).then(|| n.to_string()) }).collect()),
            ..Default::default()
        };
        self.handle.add_sender(spec).await.map_err(|e| format!("Sender: {e}"))?;
        self.store.send(Cmd::Rebuild);
        Ok(())
    }
}

#[tokio::main(flavor = "current_thread")]
async fn main() -> Result<(), Box<dyn std::error::Error + Send + Sync>> {
    let args: Vec<String> = std::env::args().skip(1).collect();
    if !args.is_empty() {
        return cli(&args).map_err(Into::into);
    }
    let label = env_or("OMP_LABEL", "Plugin Host");
    let registry_url = env_or("OMP_REGISTRY_URL", "http://127.0.0.1:8010");
    let ctx = Arc::new(MxlContext::new(&env_or("OMP_MXL_DOMAIN", "/dev/shm/omp-mxl"))?);

    let mut initial = Settings::default();
    let layout = env_or("OMP_PLUGIN_LAYOUT", &initial.layout);
    let reserve = env_or("OMP_PLUGIN_LATENCY_RESERVE", "").parse().unwrap_or(initial.reserve);
    let wanted = Settings { layout, reserve, ..Default::default() };
    match wanted.check() {
        Ok(()) => initial = wanted,
        Err(e) => eprintln!("omp-plugin-host: Startoptionen ignoriert: {e}"),
    }

    let engine: Engine = Arc::default();
    let input_flow = Arc::new(Mutex::new(None));
    let receiver_id = omp_node_sdk::idgen::new_v4();
    let conn = Arc::new(ReceiverConnection::new(receiver_id.clone(), InputControl { registry: RegistryClient::new(registry_url.clone()), engine: engine.clone(), flow: input_flow.clone() }));
    let (supervisor_tx, supervisor_rx) = std::sync::mpsc::channel();
    let (restart_tx, mut restart_rx) = unbounded_channel();
    let (alert_tx, mut alert_rx) = unbounded_channel();
    let settings = Arc::new(Mutex::new(initial));
    let runtime = Arc::new(Mutex::new(Runtime { phase: "empty", ..Default::default() }));
    let stats = Arc::new(Stats::default());
    let store = Arc::new(Store {
        settings: settings.clone(),
        presets: Mutex::default(),
        runtime: runtime.clone(),
        catalog: Arc::default(),
        stats: stats.clone(),
        engine: engine.clone(),
        policy: policy(),
        launch: launch(),
        conn,
        supervisor: Mutex::new(supervisor_tx),
        restart_engine: restart_tx.clone(),
        next_uid: AtomicU64::new(1),
    });
    let supervisor = Supervisor { launch: store.launch.clone(), policy: store.policy.clone(), settings, runtime, engine: engine.clone(), stats, alerts: alert_tx };
    std::thread::Builder::new().name("plugin-supervisor".into()).spawn(move || supervisor.run(supervisor_rx))?;
    store.rescan();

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

    let mut sender = Output_ { store, handle, ctx, label, sender_id: omp_node_sdk::idgen::new_v4(), input_flow };
    let _ = restart_tx.send(());
    let run = async {
        loop {
            tokio::select! {
                Some(()) = restart_rx.recv() => {
                    while restart_rx.try_recv().is_ok() {}
                    if let Err(e) = sender.start_engine().await {
                        eprintln!("omp-plugin-host: {e}");
                        sender.handle.publish_alert(e).await;
                    }
                }
                Some(alert) = alert_rx.recv() => sender.handle.publish_alert(alert).await,
                else => break,
            }
        }
    };
    tokio::select! {
        _ = tokio::signal::ctrl_c() => eprintln!("omp-plugin-host: shutdown requested"),
        _ = run => {},
    }
    Ok(())
}
