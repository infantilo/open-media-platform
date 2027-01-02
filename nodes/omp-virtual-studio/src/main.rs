//! omp-virtual-studio: Kamera vor Grün-/Blauwand (oder ohne Wand, per Personenerkennung) in ein virtuelles Studio aus Bildebenen
//! setzen, ohne Grafikkarte. Kern in der Bibliothek dieses Crates; hier Node-Vertrag (Parameter, Methoden, Sicherung, IS-05).

mod pipeline;
mod uibundle;

use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex, OnceLock};

use omp_mediaio::preview::Broadcaster;
use omp_mediaio::rawcopy::AvDelay;
use omp_node_sdk::connection::{
    ReceiverConnection, ReceiverControl, ReceiverResource, bulk_cors_methods, bulk_discovery, bulk_patch, list_ids, root_discovery,
};
use omp_node_sdk::is04::{RegistryClient, TRANSPORT_MXL};
use omp_node_sdk::datalink::{MEDIA_TYPE_PTZ, TRANSPORT_BUS};
use omp_node_sdk::node::FlowSpec;
use omp_node_sdk::{
    Descriptor, InvokeError, LatencyInfo, LatencyRange, MethodArg, MethodSpec, NodeConfig, ParamSpec, ParamStore, ParamType, RawResponse,
    ReceiverSpec, SenderSpec, SetError,
};
use omp_virtual_studio::engine::{self, Shared};
use omp_virtual_studio::set3d::Editor;
use omp_virtual_studio::screen::SCREENS;
use omp_virtual_studio::settings::{Kind as ValueKind, TABLE};
use serde_json::{Value, json};

#[derive(Clone, Copy)]
enum Kind {
    Video,
    Audio,
    /// Monitor-Eingang (0-basiert).
    Screen(usize),
}

/// Setzt IS-05-PATCHes (Quellwahl) um: löst den Sender zur MXL-`flow_id` auf und lässt den Zweig neu aufbauen.
/// Die PTZ-Leitung aus dem Flow-Editor: Datagramme des verbundenen Senders gehen an den eigenen VISCA-Empfänger.
struct PtzLink {
    target: std::sync::OnceLock<std::net::SocketAddr>,
    bridge: std::sync::Mutex<(Option<String>, Option<omp_node_sdk::datalink::Bridge>)>,
    runtime: tokio::runtime::Handle,
    nats_url: String,
}

struct PtzControl(Arc<PtzLink>);

impl ReceiverControl for PtzControl {
    fn apply(&self, resource: &ReceiverResource) {
        let sender = resource.sender_id.clone().filter(|_| resource.master_enable);
        let link = self.0.clone();
        let mut state = link.bridge.lock().expect("lock poisoned");
        if state.0 == sender {
            return;
        }
        *state = (sender.clone(), None);
        drop(state);
        let (Some(sender), Some(&target)) = (sender, link.target.get()) else { return };
        let task = link.clone();
        link.runtime.spawn(async move {
            match omp_node_sdk::datalink::device(&task.nats_url, &sender, target).await {
                Ok(bridge) => {
                    let mut state = task.bridge.lock().expect("lock poisoned");
                    if state.0.as_deref() == Some(sender.as_str()) {
                        state.1 = Some(bridge);
                    }
                }
                Err(e) => eprintln!("omp-virtual-studio: PTZ-Leitung nicht verfügbar: {e}"),
            }
        });
    }
}

struct StudioControl {
    registry: RegistryClient,
    pipeline: pipeline::PipelineHandle,
    kind: Kind,
    connected: Arc<Mutex<String>>,
}

impl ReceiverControl for StudioControl {
    fn apply(&self, resource: &ReceiverResource) {
        match (&resource.sender_id, resource.master_enable) {
            (Some(sender_id), true) => match self.registry.get_sender(sender_id) {
                Ok(sender) => match sender.flow_id {
                    Some(flow_id) => {
                        *self.connected.lock().expect("lock poisoned") = flow_id.clone();
                        match self.kind {
                            Kind::Video => self.pipeline.connect_video(flow_id),
                            Kind::Audio => self.pipeline.connect_audio(flow_id),
                            Kind::Screen(slot) => self.pipeline.connect_screen(slot, flow_id),
                        }
                    }
                    None => eprintln!("omp-virtual-studio: sender {sender_id} has no flow_id"),
                },
                Err(e) => eprintln!("omp-virtual-studio: resolve sender {sender_id} failed: {e}"),
            },
            _ => {
                *self.connected.lock().expect("lock poisoned") = String::new();
                match self.kind {
                    Kind::Video => self.pipeline.disconnect_video(),
                    Kind::Audio => self.pipeline.disconnect_audio(),
                    Kind::Screen(slot) => self.pipeline.disconnect_screen(slot),
                }
            }
        }
    }
}

struct StudioStore {
    domain: String,
    preview_url: String,
    editor: Editor,
    /// Erst nach dem Start bekannt: der Launcher lässt den Port frei wählen.
    set3d_preview_url: Arc<OnceLock<String>>,
    shared: Arc<Shared>,
    delay: Arc<AvDelay>,
    frame_ms: f64,
    video_connected: Arc<Mutex<String>>,
    audio_connected: Arc<Mutex<String>>,
    video_flow_id: String,
    audio_flow_id: String,
    format: String,
    video_conn: Arc<ReceiverConnection<StudioControl>>,
    audio_conn: Arc<ReceiverConnection<StudioControl>>,
    ptz_conn: Arc<ReceiverConnection<PtzControl>>,
    screen_conns: [Arc<ReceiverConnection<StudioControl>>; SCREENS],
    pipeline: pipeline::PipelineHandle,
}

const READ_ONLY: &[(&str, ParamType)] = &[
    ("mxlDomain", ParamType::String),
    ("previewUrl", ParamType::String),
    ("set3dStatus", ParamType::String),
    ("set3dPreviewUrl", ParamType::String),
    ("connectedVideoFlowId", ParamType::String),
    ("connectedAudioFlowId", ParamType::String),
    ("targetVideoFlowId", ParamType::String),
    ("targetAudioFlowId", ParamType::String),
    ("format", ParamType::String),
    ("videoMode", ParamType::String),
    ("audioMode", ParamType::String),
    ("videoFlowing", ParamType::Boolean),
    ("audioFlowing", ParamType::Boolean),
    ("stats.frameMs", ParamType::Number),
    ("stats.budgetMs", ParamType::Number),
    ("stats.corePercent", ParamType::Number),
    ("stats.inferMs", ParamType::Number),
    ("stats.dropped", ParamType::Number),
    ("stats.idle", ParamType::Boolean),
    ("images", ParamType::String),
    ("mediaDir", ParamType::String),
    ("status", ParamType::String),
];

const METHODS: &[(&str, &[(&str, ParamType)])] = &[
    ("pickColor", &[("x", ParamType::Number), ("y", ParamType::Number)]),
    ("autoColor", &[]),
    ("capturePlate", &[]),
    ("clearPlate", &[]),
    ("setPose", &[("x", ParamType::Number), ("y", ParamType::Number), ("zoom", ParamType::Number)]),
    ("setReference", &[]),
    ("savePreset", &[("name", ParamType::String)]),
    ("recallPreset", &[("name", ParamType::String)]),
    ("deletePreset", &[("name", ParamType::String)]),
    ("setOutputDelay", &[("frames", ParamType::Number)]),
    ("set3d", &[("request", ParamType::String)]),
];

impl ParamStore for StudioStore {
    fn descriptor(&self) -> Descriptor {
        let one = LatencyRange { min_latency_frames: 1, max_latency_frames: 2 };
        let mut parameters: Vec<ParamSpec> = TABLE
            .iter()
            .map(|(name, kind)| {
                let (kind, unit, range) = match kind {
                    ValueKind::Num(min, max, _, unit) => (ParamType::Number, *unit, Some(omp_node_sdk::Range::Number { min: *min, max: *max })),
                    ValueKind::Enum(v) => (ParamType::Enum, None, Some(omp_node_sdk::Range::Enum { values: v.iter().map(|s| s.to_string()).collect() })),
                    ValueKind::Text(_) | ValueKind::Corners => (ParamType::String, None, None),
                };
                ParamSpec { name: name.to_string(), kind, unit: unit.map(str::to_string), range, readonly: false }
            })
            .collect();
        parameters.push(ParamSpec {
            name: "preview.view".into(),
            kind: ParamType::Enum,
            unit: None,
            range: Some(omp_node_sdk::Range::Enum { values: ["program", "source", "matte", "backdrop"].map(str::to_string).to_vec() }),
            readonly: false,
        });
        parameters.extend(READ_ONLY.iter().map(|(n, k)| ParamSpec { name: n.to_string(), kind: *k, unit: None, range: None, readonly: true }));
        Descriptor {
            // Gerechnet wird, sobald das Bild vollständig in MXL liegt: ein Bild; zwei, wenn das Rechnen fast die Bilddauer braucht. Der Ton läuft mit seinem Sample-Index durch.
            latency: Some(LatencyInfo { video: Some(one), audio: None, data: None, supports_delay_compensation: true }),
            parameters,
            methods: METHODS
                .iter()
                .map(|(n, a)| MethodSpec { name: n.to_string(), args: a.iter().map(|(n, k)| MethodArg { name: n.to_string(), kind: *k }).collect() })
                .collect(),
        }
    }

    fn get(&self, name: &str) -> Option<Value> {
        if let Some(v) = self.shared.get(name) {
            return Some(v);
        }
        if let Some(n) = name.strip_prefix("stats.") {
            return self.shared.status()["stats"].get(n).cloned();
        }
        Some(match name {
            "mxlDomain" => json!(self.domain),
            "previewUrl" => json!(self.preview_url),
            "set3dStatus" => json!(self.editor.status().to_string()),
            "set3dPreviewUrl" => json!(self.set3d_preview_url.get().map_or("", String::as_str)),
            "preview.view" => json!(self.shared.view()),
            "connectedVideoFlowId" => json!(*self.video_connected.lock().expect("lock poisoned")),
            "connectedAudioFlowId" => json!(*self.audio_connected.lock().expect("lock poisoned")),
            "targetVideoFlowId" => json!(self.video_flow_id),
            "targetAudioFlowId" => json!(self.audio_flow_id),
            "format" => json!(self.format),
            "videoMode" => json!(self.pipeline.video_mode()),
            "audioMode" => json!(self.pipeline.audio_mode()),
            "videoFlowing" => json!(self.pipeline.media_ready()),
            "audioFlowing" => json!(self.pipeline.audio_flowed()),
            "images" => json!(self.shared.images().to_string()),
            "mediaDir" => json!(self.shared.media_dir()),
            "status" => {
                let mut s = self.shared.status();
                s["format"] = json!(self.format);
                s["videoMode"] = json!(self.pipeline.video_mode());
                s["flowing"] = json!(self.pipeline.media_ready());
                json!(s.to_string())
            }
            _ => return None,
        })
    }

    fn set(&self, name: &str, value: Value) -> Result<(), SetError> {
        if name == "preview.view" {
            return if value.as_str().is_some_and(|v| self.shared.set_view(v)) { Ok(()) } else { Err(SetError::Invalid) };
        }
        if READ_ONLY.iter().any(|(n, _)| *n == name) {
            return Err(SetError::ReadOnly);
        }
        if self.shared.get(name).is_none() {
            return Err(SetError::Unknown);
        }
        self.shared.set(name, &value).map_err(|_| SetError::Invalid)
    }

    fn invoke(&self, name: &str, args: &serde_json::Map<String, Value>) -> Result<(), InvokeError> {
        let msg = InvokeError::Message;
        let num = |n: &str| args.get(n).and_then(Value::as_f64).filter(|v| v.is_finite());
        let need = |n: &str| num(n).ok_or_else(|| msg(format!("{n}: Zahl erwartet")));
        let text = |n: &str| args.get(n).and_then(Value::as_str).map(str::trim).filter(|v| !v.is_empty()).ok_or_else(|| msg(format!("{n}: Text erwartet")));
        let s = &self.shared;
        match name {
            "pickColor" => s.pick(need("x")?, need("y")?).map_err(msg),
            "autoColor" => s.auto_color().map_err(msg),
            "capturePlate" => s.capture_plate().map_err(msg),
            "set3d" => self.editor.request(text("request")?).map_err(msg),
            "clearPlate" => {
                s.clear_plate();
                Ok(())
            }
            "setPose" => s.set_pose([("camera.x", num("x")), ("camera.y", num("y")), ("camera.zoom", num("zoom"))]).map_err(msg),
            "setReference" => s.set_reference().map_err(msg),
            "savePreset" => s.save_preset(text("name")?).map_err(msg),
            "recallPreset" => s.recall_preset(text("name")?).map_err(msg),
            "deletePreset" => s.delete_preset(text("name")?).map_err(msg),
            // Latenzausgleich: Bild und Ton gemeinsam später bereitstellen, Zeitstempel unverändert.
            "setOutputDelay" => {
                self.delay.set_output_delay_ns((need("frames")?.max(0.0) * self.frame_ms * 1e6) as u64);
                Ok(())
            }
            _ => Err(InvokeError::Unknown),
        }
    }

    fn extra_route(&self, method: &str, path: &str, body: &[u8]) -> Option<RawResponse> {
        if let Some(r) = uibundle::route(method, path) {
            return Some(r);
        }
        if method == "GET" && path.split('?').next() == Some("/set3d/preview") {
            let jpeg = self.editor.preview();
            return Some(RawResponse { status: if jpeg.is_empty() { 404 } else { 200 }, content_type: "image/jpeg", body: jpeg.to_vec() });
        }
        if path == "/state" {
            let json = |status, v: Value| RawResponse { status, content_type: "application/json", body: v.to_string().into_bytes() };
            match method {
                "GET" => return Some(json(200, json!({"state": self.shared.state()}))),
                "POST" => {
                    return Some(match serde_json::from_slice::<Value>(body) {
                        Ok(v) if v["state"].is_object() => {
                            self.shared.restore(&v["state"]);
                            json(200, json!({"ok": true}))
                        }
                        _ => json(400, json!({"error": "invalid JSON body"})),
                    });
                }
                _ => {}
            }
        }
        let to_raw = |(status, content_type, body)| RawResponse {
            status,
            content_type,
            body,
        };
        let (vid, aid, pid) = (self.video_conn.id(), self.audio_conn.id(), self.ptz_conn.id());
        let screens = self.screen_conns.each_ref().map(|c| c.id());
        let mut ids = vec![vid, aid, pid];
        ids.extend(screens);
        root_discovery(method, path)
            .or_else(|| list_ids(method, path, "receivers", &ids))
            .or_else(|| bulk_discovery(method, path))
            .or_else(|| {
                bulk_patch(method, path, "receivers", body, |id, params| {
                    if id == vid {
                        Some(self.video_conn.patch_staged(params).0)
                    } else if id == aid {
                        Some(self.audio_conn.patch_staged(params).0)
                    } else {
                        self.screen_conns.iter().find(|c| c.id() == id).map(|c| c.patch_staged(params).0)
                    }
                })
            })
            .or_else(|| bulk_patch(method, path, "senders", body, |_, _| None))
            .or_else(|| self.video_conn.handle(method, path, body))
            .or_else(|| self.audio_conn.handle(method, path, body))
            .or_else(|| self.ptz_conn.handle(method, path, body))
            .or_else(|| self.screen_conns.iter().find_map(|c| c.handle(method, path, body)))
            .map(to_raw)
    }

    fn extra_options(&self, path: &str) -> Option<Vec<&'static str>> {
        self.video_conn
            .cors_methods(path)
            .or_else(|| self.audio_conn.cors_methods(path))
            .or_else(|| self.ptz_conn.cors_methods(path))
            .or_else(|| self.screen_conns.iter().find_map(|c| c.cors_methods(path)))
            .or_else(|| bulk_cors_methods(path, "senders"))
            .or_else(|| bulk_cors_methods(path, "receivers"))
    }
}

fn env_or(key: &str, fallback: &str) -> String {
    std::env::var(key).ok().filter(|v| !v.is_empty()).unwrap_or_else(|| fallback.to_string())
}

#[tokio::main(flavor = "current_thread")]
async fn main() -> Result<(), Box<dyn std::error::Error + Send + Sync>> {
    let label = env_or("OMP_LABEL", "Virtuelles Studio");
    let host = env_or("OMP_HOST", "127.0.0.1");
    let ptz_host = host.clone();
    let port: u16 = env_or("OMP_PORT", "9455").parse()?;
    let registry_url = env_or("OMP_REGISTRY_URL", "http://127.0.0.1:8010");
    let nats_url = env_or("OMP_NATS_URL", "nats://localhost:4222");
    let domain = env_or("OMP_MXL_DOMAIN", "/dev/shm/omp-mxl");
    // Der Node wandelt nicht: Format = Format der Kamera.
    let width: u32 = env_or("OMP_WIDTH", "").parse().unwrap_or(1280);
    let height: u32 = env_or("OMP_HEIGHT", "").parse().unwrap_or(720);
    let fps_num: u32 = env_or("OMP_FRAMERATE_NUM", "").parse().unwrap_or(25);
    let fps_den: u32 = env_or("OMP_FRAMERATE_DEN", "").parse().unwrap_or(1);
    let audio_channels: u32 = env_or("OMP_AUDIO_CHANNELS", "")
        .parse()
        .ok()
        .filter(|c| (1..=64).contains(c))
        .unwrap_or(2);
    // Reserve für den Latenzausgleich; das Studio selbst verzögert nicht.
    let delay = AvDelay::new(1);
    let frame_ms = 1000.0 * fps_den as f64 / fps_num.max(1) as f64;
    let instance_id = std::env::var("OMP_INSTANCE_ID").ok();

    let video_receiver_id = omp_node_sdk::idgen::new_v4();
    let audio_receiver_id = omp_node_sdk::idgen::new_v4();
    let ptz_receiver_id = omp_node_sdk::idgen::new_v4();
    let ptz_link = Arc::new(PtzLink { target: Default::default(), bridge: Default::default(), runtime: tokio::runtime::Handle::current(), nats_url: env_or("OMP_NATS_URL", "nats://localhost:4222") });
    let (video_receiver_port, audio_receiver_port) = (video_receiver_id.clone(), audio_receiver_id.clone());
    let screen_receiver_ids: [String; SCREENS] = std::array::from_fn(|_| omp_node_sdk::idgen::new_v4());
    let video_flow_id = omp_node_sdk::idgen::new_v4();
    let audio_flow_id = omp_node_sdk::idgen::new_v4();

    let preview = Arc::new(Broadcaster::new());
    let preview_heartbeat = Arc::new(AtomicU64::new(0));
    let preview_port: u16 = env_or("OMP_STUDIO_PREVIEW_PORT", "").parse().unwrap_or(0);
    let preview_port = omp_mediaio::preview::spawn(&format!("0.0.0.0:{preview_port}"), preview.clone(), preview_heartbeat.clone())?;
    let preview_url = format!("http://{host}:{preview_port}/preview");
    gstreamer::init()?;
    let shared = Shared::new(
        engine::Config {
            width: width as usize,
            height: height as usize,
            fps: fps_num as f32 / fps_den.max(1) as f32,
            media_dir: env_or("OMP_MEDIA_DIR", "data/media").into(),
            model: env_or("OMP_STUDIO_MODEL", "data/virtual-studio/selfie_segmenter_landscape.tflite").into(),
            idle_save: env_or("OMP_STUDIO_IDLE_SAVE", "true") != "false",
        },
        preview,
    );
    // Startwert; eine zurückgespielte Sicherung überschreibt ihn.
    if let Err(e) = shared.set("mode", &json!(env_or("OMP_STUDIO_MODE", "chroma"))) {
        eprintln!("omp-virtual-studio: OMP_STUDIO_MODE: {e}");
    }

    let (tx, mut rx) = tokio::sync::mpsc::unbounded_channel::<pipeline::Event>();
    let shutdown = Arc::new(AtomicBool::new(false));
    let (ready_tx, ready_rx) = tokio::sync::oneshot::channel();

    let config = pipeline::Config {
        domain: domain.clone(),
        video_flow_id: video_flow_id.clone(),
        audio_flow_id: audio_flow_id.clone(),
        label: label.clone(),
        width,
        height,
        framerate_numerator: fps_num,
        framerate_denominator: fps_den,
        audio_channels,
        delay: delay.clone(),
        shared: shared.clone(),
    };
    let pipeline_shutdown = shutdown.clone();
    let pipeline_heartbeat = Arc::new(AtomicU64::new(0));
    let hb = pipeline_heartbeat.clone();
    let pipeline_thread =
        std::thread::spawn(move || pipeline::run(config, tx, pipeline_shutdown, ready_tx, hb));

    let pipeline_handle = match ready_rx.await {
        Ok(Ok(h)) => h,
        Ok(Err(e)) => {
            eprintln!("omp-virtual-studio: pipeline init failed: {e}");
            return Err(e.into());
        }
        Err(_) => return Err("pipeline thread ended before reporting readiness".into()),
    };

    let video_connected = Arc::new(Mutex::new(String::new()));
    let audio_connected = Arc::new(Mutex::new(String::new()));
    let make = |id: &str, kind: Kind, connected: &Arc<Mutex<String>>| {
        Arc::new(ReceiverConnection::new(
            id.to_string(),
            StudioControl {
                registry: RegistryClient::new(registry_url.clone()),
                pipeline: pipeline_handle.clone(),
                kind,
                connected: connected.clone(),
            },
        ))
    };
    let ptz_conn = Arc::new(ReceiverConnection::new(ptz_receiver_id.clone(), PtzControl(ptz_link.clone())).with_transport(TRANSPORT_BUS));
    let video_conn = make(&video_receiver_id, Kind::Video, &video_connected);
    let audio_conn = make(&audio_receiver_id, Kind::Audio, &audio_connected);

    let screen_connected: [Arc<Mutex<String>>; SCREENS] = Default::default();
    let screen_conns = std::array::from_fn(|i| make(&screen_receiver_ids[i], Kind::Screen(i), &screen_connected[i]));
    let media_ready = pipeline_handle.clone();
    let set3d_preview_url: Arc<OnceLock<String>> = Default::default();
    let set3d_host = host.clone();
    let store: Arc<dyn ParamStore> = Arc::new(StudioStore {
        domain,
        preview_url,
        editor: Editor::start(shared.clone()),
        set3d_preview_url: set3d_preview_url.clone(),
        shared: shared.clone(),
        delay,
        frame_ms,
        video_connected,
        audio_connected,
        video_flow_id: video_flow_id.clone(),
        audio_flow_id: audio_flow_id.clone(),
        format: format!("{width}x{height} {fps_num}/{fps_den}"),
        video_conn,
        audio_conn,
        ptz_conn: ptz_conn.clone(),
        screen_conns,
        pipeline: pipeline_handle,
    });

    let handle = omp_node_sdk::start(
        NodeConfig {
            label,
            host,
            port,
            registry_url,
            nats_url,
            senders: vec![
                SenderSpec {
                    transport: Some(TRANSPORT_MXL.to_string()),
                    flow: Some(FlowSpec::Video {
                        id: Some(video_flow_id),
                        frame_width: width,
                        frame_height: height,
                        grain_rate_numerator: fps_num,
                        grain_rate_denominator: fps_den,
                    }),
                    ..Default::default()
                },
                SenderSpec {
                    transport: Some(TRANSPORT_MXL.to_string()),
                    flow: Some(FlowSpec::Audio {
                        id: Some(audio_flow_id),
                        sample_rate_numerator: pipeline::SAMPLE_RATE,
                        channel_count: audio_channels,
                        media_type: "audio/float32".to_string(),
                        bit_depth: 32,
                        source_id: None,
                    }),
                    ..Default::default()
                },
            ],
            receivers: [
                ReceiverSpec {
                    id: Some(video_receiver_id),
                    transport: Some(TRANSPORT_MXL.to_string()),
                    media_types: Some(vec!["video/v210".to_string()]),
                    label: Some("Kamerabild".to_string()),
                    ..Default::default()
                },
                ReceiverSpec {
                    id: Some(audio_receiver_id),
                    transport: Some(TRANSPORT_MXL.to_string()),
                    media_types: Some(vec!["audio/float32".to_string()]),
                    label: Some("Ton".to_string()),
                    ..Default::default()
                },
                ReceiverSpec {
                    id: Some(ptz_receiver_id),
                    transport: Some(TRANSPORT_BUS.to_string()),
                    media_types: Some(vec![MEDIA_TYPE_PTZ.to_string()]),
                    label: Some("PTZ-Steuerung".to_string()),
                    tags: Default::default(),
                },
            ]
            .into_iter()
            // Hinten angehängt, damit bestehende Verbindungen an den bisherigen Eingängen bleiben.
            .chain(screen_receiver_ids.iter().enumerate().map(|(i, id)| ReceiverSpec {
                id: Some(id.clone()),
                transport: Some(TRANSPORT_MXL.to_string()),
                media_types: Some(vec!["video/v210".to_string()]),
                label: Some(format!("Monitor {}", i + 1)),
                ..Default::default()
            }))
            .collect(),
            instance_id,
            media_ready: omp_node_sdk::MediaReadySource::Probe(Arc::new(move || {
                media_ready.media_ready()
            })),
        },
        store,
    )
    .await?;

    _ = set3d_preview_url.set(format!("http://{set3d_host}:{}/set3d/preview", handle.port));
    handle.register_worker("pipeline", pipeline_heartbeat);
    let visca_port: u16 = env_or("OMP_STUDIO_VISCA_PORT", "").parse().unwrap_or(52381);
    match omp_virtual_studio::ptz_in::spawn(shared.clone(), &ptz_host, visca_port) {
        Ok(port) => {
            let _ = shared.ptz_address.set(format!("{ptz_host}:{port}"));
            // Die Leitung aus dem Flow-Editor endet beim selben Empfänger.
            let local = if ptz_host == "0.0.0.0" { "127.0.0.1" } else { ptz_host.as_str() };
            if let Ok(a) = format!("{local}:{port}").parse() {
                let _ = ptz_link.target.set(a);
            }
        }
        Err(e) => eprintln!("omp-virtual-studio: PTZ-Steuerung (VISCA) nicht verfügbar: {e}"),
    }
    handle.register_worker("preview", preview_heartbeat);
    handle.register_rate_kpi("video_fps", shared.frames.clone());

    let input_ports: Vec<String> = [video_receiver_port, audio_receiver_port].into_iter().chain(screen_receiver_ids.iter().cloned()).collect();
    let events = async {
        while let Some(event) = rx.recv().await {
            match event {
                pipeline::Event::Input(stream, message) => {
                    shared.input_error.lock().expect("lock poisoned")[stream] = message.clone().unwrap_or_default();
                    handle.set_problem(&input_ports[stream], message).await;
                }
                pipeline::Event::Overload(message) => handle.set_problem("", message).await,
                pipeline::Event::Error(message) => {
                    let message = omp_node_sdk::errcode::tag(&message);
                    eprintln!("omp-virtual-studio: pipeline error: {message}");
                    handle.publish_alert(message).await;
                }
            }
        }
    };
    tokio::select! {
        _ = tokio::signal::ctrl_c() => eprintln!("omp-virtual-studio: shutdown requested"),
        _ = events => eprintln!("omp-virtual-studio: pipeline thread ended"),
    }
    shutdown.store(true, Ordering::Relaxed);
    shared.stop();
    let _ = pipeline_thread.join();
    Ok(())
}
