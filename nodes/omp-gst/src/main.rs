//! `omp-gst`: eigene GStreamer-Pipeline als Medienfunktion (UMSETZUNG.md Kapitel 110). Arten `source`, `processor` und `sink` (Eingänge per IS-05).
//!
//! Umgebung: `OMP_GST_TEMPLATE` (Kennung der Vorlage, Standard `test-pattern`), `OMP_GST_TEMPLATE_DIR` (zusätzliche Vorlagen
//! des Host-Administrators), `OMP_GST_PARAMS` (JSON-Objekt der Parameterwerte), `OMP_GST_ALLOWLIST` (zusätzliche Positivliste,
//! ebenfalls Sache des Host-Administrators), `OMP_GST_STALL_SECONDS` (Standard 15, 0 = aus), `OMP_GST_PREVIEW_PORT`, dazu die
//! üblichen Node-Variablen und das Flow-Format (`OMP_WIDTH` …).

mod key;
mod pipeline;

use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};

use gstreamer as gst;
use omp_gst::live::{Live, Reject};
use omp_gst::template::{ParamKind, RESERVED};
use omp_gst::{Allowlist, Kind, store};
use omp_mediaio::preview;
use omp_node_sdk::connection::{
    ReceiverConnection, ReceiverControl, ReceiverResource, bulk_cors_methods, bulk_discovery,
    bulk_patch, list_ids, root_discovery,
};
use omp_node_sdk::is04::{RegistryClient, TRANSPORT_MXL};
use omp_node_sdk::node::FlowSpec;
use omp_node_sdk::{
    Descriptor, InvokeError, NodeConfig, ParamSpec, ParamStore, ParamType, Range, RawResponse,
    ReceiverSpec, SenderSpec, SetError,
};
use pipeline::{CHANNELS, Command, SAMPLE_RATE, Shared};
use serde_json::{Value, json};

/// IS-05-Verbindung eines Eingangs → Flow-ID an den Pipeline-Thread.
struct Control {
    registry: RegistryClient,
    commands: std::sync::mpsc::Sender<Command>,
    audio: bool,
    connected: Arc<Mutex<String>>,
}

impl ReceiverControl for Control {
    fn apply(&self, resource: &ReceiverResource) {
        let flow = match (&resource.sender_id, resource.master_enable) {
            (Some(sender_id), true) => match self.registry.get_sender(sender_id) {
                Ok(sender) => sender.flow_id,
                Err(e) => {
                    eprintln!("omp-gst: Sender {sender_id} nicht auflösbar: {e}");
                    return;
                }
            },
            _ => None,
        };
        *self.connected.lock().expect("lock poisoned") = flow.clone().unwrap_or_default();
        let command = if self.audio {
            Command::Audio(flow)
        } else {
            Command::Video(flow)
        };
        let _ = self.commands.send(command);
    }
}

struct Input {
    connection: Arc<ReceiverConnection<Control>>,
    connected: Arc<Mutex<String>>,
    audio: bool,
}

struct Store {
    inputs: Vec<Input>,
    live: Arc<Live>,
    commands: std::sync::mpsc::Sender<Command>,
    shared: Shared,
    fps: Arc<Mutex<f64>>,
    template: String,
    video_flow_id: Option<String>,
    audio_flow_id: Option<String>,
    key_flow_id: Option<String>,
    preview_url: String,
}

/// Eigene, nur lesbare Parameter in der Reihenfolge von [`RESERVED`].
const KINDS: [ParamType; RESERVED.len()] = {
    use ParamType::{Number as N, String as S};
    [S, S, S, N, N, S, S, S, S, S, S]
};

/// Beschreibung eines Vorlagen-Parameters für Oberfläche und Zustandssicherung.
fn spec(p: &omp_gst::template::Param) -> ParamSpec {
    let (kind, range) = match &p.kind {
        ParamKind::String { .. } | ParamKind::Uri { .. } => (ParamType::String, None),
        ParamKind::Int { min, max } => (
            ParamType::Number,
            Some(Range::Number {
                min: *min as f64,
                max: *max as f64,
            }),
        ),
        ParamKind::Number { min, max } => (
            ParamType::Number,
            Some(Range::Number {
                min: *min,
                max: *max,
            }),
        ),
        ParamKind::Bool => (ParamType::Boolean, None),
        ParamKind::Enum { values } => (
            ParamType::Enum,
            Some(Range::Enum {
                values: values.clone(),
            }),
        ),
    };
    ParamSpec {
        name: p.name.clone(),
        kind,
        unit: None,
        range,
        readonly: false,
    }
}

impl ParamStore for Store {
    fn descriptor(&self) -> Descriptor {
        Descriptor {
            // Die Latenz hängt von der Vorlage ab und wird nicht geschätzt.
            latency: None,
            parameters: RESERVED
                .iter()
                .zip(KINDS)
                .map(|(name, kind)| ParamSpec {
                    name: name.to_string(),
                    kind,
                    unit: None,
                    range: None,
                    readonly: true,
                })
                .chain(self.live.params().iter().map(spec))
                .collect(),
            methods: vec![],
        }
    }

    fn get(&self, name: &str) -> Option<Value> {
        let text = |m: &Mutex<String>| json!(*m.lock().expect("lock poisoned"));
        Some(match name {
            "template" => json!(self.template),
            "state" => text(&self.shared.state),
            "lastError" => text(&self.shared.last_error),
            "restarts" => json!(self.shared.restarts.load(Ordering::Relaxed)),
            "fps" => json!(*self.fps.lock().expect("lock poisoned")),
            "flowId" => json!(self.video_flow_id),
            "audioFlowId" => json!(self.audio_flow_id),
            "previewUrl" => json!(self.preview_url),
            "keyFlowId" => json!(self.key_flow_id),
            "connectedFlowId" | "connectedAudioFlowId" => {
                let audio = name == "connectedAudioFlowId";
                json!(
                    self.inputs.iter().find(|i| i.audio == audio).map(|i| i
                        .connected
                        .lock()
                        .expect("lock poisoned")
                        .clone())
                )
            }
            _ => return self.live.value(name),
        })
    }

    fn set(&self, name: &str, value: Value) -> Result<(), SetError> {
        if RESERVED.contains(&name) {
            return Err(SetError::ReadOnly);
        }
        match self.live.set(name, value) {
            Ok(rebuild) => {
                if rebuild {
                    let _ = self.commands.send(Command::Rebuild);
                }
                Ok(())
            }
            Err(Reject::Unknown) => Err(SetError::Unknown),
            Err(Reject::Invalid(e)) => {
                eprintln!("omp-gst: Parameter {name} abgelehnt: {e}");
                Err(SetError::Invalid)
            }
        }
    }

    fn invoke(
        &self,
        _name: &str,
        _args: &serde_json::Map<String, Value>,
    ) -> Result<(), InvokeError> {
        Err(InvokeError::Unknown)
    }

    fn extra_route(&self, method: &str, path: &str, body: &[u8]) -> Option<RawResponse> {
        if self.inputs.is_empty() {
            return None;
        }
        let ids: Vec<&str> = self.inputs.iter().map(|i| i.connection.id()).collect();
        root_discovery(method, path)
            .or_else(|| list_ids(method, path, "receivers", &ids))
            .or_else(|| bulk_discovery(method, path))
            .or_else(|| {
                bulk_patch(method, path, "receivers", body, |id, params| {
                    self.inputs
                        .iter()
                        .find(|i| i.connection.id() == id)
                        .map(|i| i.connection.patch_staged(params).0)
                })
            })
            .or_else(|| bulk_patch(method, path, "senders", body, |_, _| None))
            .or_else(|| {
                self.inputs
                    .iter()
                    .find_map(|i| i.connection.handle(method, path, body))
            })
            .map(|(status, content_type, body)| RawResponse {
                status,
                content_type,
                body,
            })
    }

    fn extra_options(&self, path: &str) -> Option<Vec<&'static str>> {
        if self.inputs.is_empty() {
            return None;
        }
        self.inputs
            .iter()
            .find_map(|i| i.connection.cors_methods(path))
            .or_else(|| bulk_cors_methods(path, "senders"))
            .or_else(|| bulk_cors_methods(path, "receivers"))
    }
}

fn env_or(key: &str, fallback: &str) -> String {
    std::env::var(key)
        .ok()
        .filter(|v| !v.trim().is_empty())
        .unwrap_or_else(|| fallback.to_string())
}

fn env_num<T: std::str::FromStr>(key: &str, fallback: T) -> T {
    env_or(key, "").trim().parse().unwrap_or(fallback)
}

fn read(path: &str) -> Result<String, String> {
    std::fs::read_to_string(path).map_err(|e| format!("{path}: {e}"))
}

/// Vorlage, Positivliste und Parameterwerte laden und prüfen.
fn load() -> Result<(omp_gst::template::Checked, Live, Allowlist), String> {
    let mut allow = Allowlist::builtin();
    // Mehrere Listen durch „:“ (z. B. die des Container-Pakets und eine des Administrators).
    for file in env_or("OMP_GST_ALLOWLIST", "")
        .split(':')
        .filter(|f| !f.is_empty())
    {
        allow.extend_from_json(&read(file)?)?;
    }
    let id = env_or("OMP_GST_TEMPLATE", "test-pattern");
    let checked =
        store::load(&id, &env_or("OMP_GST_TEMPLATE_DIR", store::DEFAULT_DIR))?.check(&allow)?;

    gst::init().map_err(|e| format!("gst init: {e}"))?;
    checked.check_installed()?;
    let values: serde_json::Map<String, Value> =
        serde_json::from_str(&env_or("OMP_GST_PARAMS", "{}"))
            .map_err(|e| format!("OMP_GST_PARAMS: {e}"))?;
    // Baut die Pipeline einmal zur Probe: Fehler in Pipeline oder Werten beenden den Start, nicht erst die erste Verbindung.
    let live = Live::new(checked.clone(), values, &allow)?;
    Ok((checked, live, allow))
}

#[tokio::main(flavor = "current_thread")]
async fn main() -> Result<(), Box<dyn std::error::Error + Send + Sync>> {
    let (checked, live, allow) =
        load().inspect_err(|e| eprintln!("omp-gst: {}", omp_node_sdk::errcode::tag(e)))?;
    let (has_video, has_audio) = (checked.template.video, checked.template.audio);
    let template = checked.template.id.clone();
    let kind = checked.template.kind;
    let (reads, writes) = (kind != Kind::Source, kind != Kind::Sink);
    let label = env_or("OMP_LABEL", &checked.template.label);
    let host = env_or("OMP_HOST", "127.0.0.1");
    let port: u16 = env_or("OMP_PORT", "0").parse()?;
    let width: u32 = env_num("OMP_WIDTH", 1280);
    let height: u32 = env_num("OMP_HEIGHT", 720);
    let framerate_numerator: u32 = env_num("OMP_FRAMERATE_NUM", 25);
    let framerate_denominator: u32 = env_num("OMP_FRAMERATE_DEN", 1);
    let video_flow_id = omp_node_sdk::idgen::new_v4();
    let audio_flow_id = omp_node_sdk::idgen::new_v4();
    let key_flow_id = omp_node_sdk::idgen::new_v4();
    let key = checked.template.key;

    let preview_broadcaster = Arc::new(preview::Broadcaster::new());
    let preview_heartbeat = Arc::new(AtomicU64::new(0));
    // Im Container ist nur der vom Launcher veröffentlichte Zusatz-Port von außen erreichbar.
    let preview_port: u16 =
        env_or("OMP_GST_PREVIEW_PORT", &env_or("OMP_EXTRA_PORT", "0")).parse()?;
    let actual_preview_port = preview::spawn(
        &format!("0.0.0.0:{preview_port}"),
        preview_broadcaster.clone(),
        preview_heartbeat.clone(),
    )?;

    let live = Arc::new(live);
    let config = pipeline::Config {
        checked,
        live: live.clone(),
        allow,
        domain: env_or("OMP_MXL_DOMAIN", "/dev/shm/omp-mxl"),
        video_flow_id: video_flow_id.clone(),
        audio_flow_id: audio_flow_id.clone(),
        key_flow_id: key.then(|| key_flow_id.clone()),
        label: label.clone(),
        width,
        height,
        framerate_numerator,
        framerate_denominator,
        stall_secs: env_num("OMP_GST_STALL_SECONDS", 15),
        preview_broadcaster,
    };
    let shared = Shared::default();
    let shutdown = Arc::new(AtomicBool::new(false));
    let heartbeat = Arc::new(AtomicU64::new(0));
    let (tx, mut rx) = tokio::sync::mpsc::unbounded_channel();
    let (ready_tx, ready_rx) = tokio::sync::oneshot::channel();
    let (command_tx, command_rx) = std::sync::mpsc::channel();
    let thread = {
        let (shared, shutdown, heartbeat) = (shared.clone(), shutdown.clone(), heartbeat.clone());
        std::thread::spawn(move || {
            pipeline::run(
                config, shared, tx, command_rx, shutdown, ready_tx, heartbeat,
            )
        })
    };
    ready_rx
        .await?
        .inspect_err(|e| eprintln!("omp-gst: {}", omp_node_sdk::errcode::tag(e)))?;

    let registry_url = env_or("OMP_REGISTRY_URL", "http://127.0.0.1:8010");
    let mut inputs = Vec::new();
    let mut receivers = Vec::new();
    for (audio, needed, media_type) in [
        (false, has_video, "video/v210"),
        (true, has_audio, "audio/float32"),
    ] {
        if !(reads && needed) {
            continue;
        }
        let id = omp_node_sdk::idgen::new_v4();
        let connected = Arc::new(Mutex::new(String::new()));
        let control = Control {
            registry: RegistryClient::new(registry_url.clone()),
            commands: command_tx.clone(),
            audio,
            connected: connected.clone(),
        };
        inputs.push(Input {
            connection: Arc::new(ReceiverConnection::new(id.clone(), control)),
            connected,
            audio,
        });
        receivers.push(ReceiverSpec {
            id: Some(id),
            transport: Some(TRANSPORT_MXL.to_string()),
            media_types: Some(vec![media_type.to_string()]),
            ..Default::default()
        });
    }
    let (has_video_out, has_audio_out) = (writes && has_video, writes && has_audio);

    let fps = Arc::new(Mutex::new(0.0));
    let store: Arc<dyn ParamStore> = Arc::new(Store {
        inputs,
        live,
        commands: command_tx,
        shared: shared.clone(),
        fps: fps.clone(),
        template,
        video_flow_id: has_video_out.then(|| video_flow_id.clone()),
        audio_flow_id: has_audio_out.then(|| audio_flow_id.clone()),
        key_flow_id: key.then(|| key_flow_id.clone()),
        preview_url: if has_video_out {
            format!("http://{host}:{actual_preview_port}/preview")
        } else {
            String::new()
        },
    });

    let group = omp_node_sdk::group::name_or(&video_flow_id);
    let grouphint = |role: &str| {
        (
            "urn:x-nmos:tag:grouphint/v1.0".to_string(),
            vec![format!("{group}:{role}")],
        )
    };
    let mut senders = Vec::new();
    if has_video_out {
        senders.push(SenderSpec {
            label: key.then(|| format!("{label} Fill")),
            transport: Some(TRANSPORT_MXL.to_string()),
            flow: Some(FlowSpec::Video {
                id: Some(video_flow_id),
                frame_width: width,
                frame_height: height,
                grain_rate_numerator: framerate_numerator,
                grain_rate_denominator: framerate_denominator,
            }),
            tags: [
                grouphint("high"),
                (
                    "urn:x-omp:tags".to_string(),
                    vec!["source.live".to_string()],
                ),
            ]
            .into_iter()
            .filter(|(k, _)| !reads || k != "urn:x-omp:tags")
            .collect(),
            ..Default::default()
        });
    }
    if key {
        // Eigener Sender ohne Gruppen-Kennzeichen, am Namen erkennbar (wie bei `omp-ograf`).
        senders.push(SenderSpec {
            transport: Some(TRANSPORT_MXL.to_string()),
            flow: Some(FlowSpec::Video {
                id: Some(key_flow_id),
                frame_width: width,
                frame_height: height,
                grain_rate_numerator: framerate_numerator,
                grain_rate_denominator: framerate_denominator,
            }),
            label: Some(format!("{label} Key")),
            ..Default::default()
        });
    }
    if has_audio_out {
        senders.push(SenderSpec {
            transport: Some(TRANSPORT_MXL.to_string()),
            flow: Some(FlowSpec::Audio {
                id: Some(audio_flow_id),
                sample_rate_numerator: SAMPLE_RATE,
                channel_count: CHANNELS,
                media_type: "audio/float32".to_string(),
                bit_depth: 32,
                source_id: None,
            }),
            tags: [grouphint("audio")].into(),
            ..Default::default()
        });
    }
    let media_ready = shared.clone();
    let handle = omp_node_sdk::start(
        NodeConfig {
            label,
            host,
            port,
            registry_url,
            nats_url: env_or("OMP_NATS_URL", "nats://localhost:4222"),
            senders,
            receivers,
            instance_id: std::env::var("OMP_INSTANCE_ID").ok(),
            media_ready: omp_node_sdk::MediaReadySource::Probe(Arc::new(move || {
                *media_ready.state.lock().expect("lock poisoned") == "playing"
            })),
        },
        store,
    )
    .await?;
    handle.register_worker("pipeline", heartbeat);
    handle.register_worker("preview-accept", preview_heartbeat);
    if has_video {
        // Bei einer Senke die angenommenen, sonst die erzeugten Bilder.
        handle.register_rate_kpi("video_fps", shared.video_total.clone());
    }

    let events = async {
        while let Some(event) = rx.recv().await {
            match event {
                pipeline::Event::Fps(measured) => *fps.lock().expect("lock poisoned") = measured,
                pipeline::Event::Error(message) => {
                    let message = omp_node_sdk::errcode::tag(&message);
                    eprintln!("omp-gst: {message}");
                    handle.publish_alert(message).await;
                }
            }
        }
    };
    // Endet der Pipeline-Thread (verbotenes Element), bleibt der Node stehen und zeigt den Fehler; die Flows sind weg.
    tokio::select! {
        _ = tokio::signal::ctrl_c() => eprintln!("omp-gst: Ende angefordert"),
        _ = async { events.await; std::future::pending::<()>().await } => {}
    }
    shutdown.store(true, Ordering::Relaxed);
    let _ = thread.join();
    Ok(())
}
