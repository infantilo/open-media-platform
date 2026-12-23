//! omp-stream-out: Streaming-Ausgang. Nimmt Bild und Ton per IS-05 entgegen und sendet H.264/AAC als RTMP(S) oder stellt
//! HLS (RFC 8216) bzw. DASH als Dateien bereit, die der Node unter `/hls/…` bzw. `/dash/…` ausliefert.
//!
//! Der Stream-Key kommt nur aus `OMP_STREAM_KEY_FILE` (0600), nie aus Parametern.

mod config;
mod pipeline;
mod uibundle;

use std::path::PathBuf;
use std::sync::atomic::{AtomicBool, AtomicU16, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};

use config::{Mode, SETTINGS, Settings, served_file};
use omp_node_sdk::connection::{ReceiverConnection, ReceiverControl, ReceiverResource, bulk_cors_methods, bulk_discovery, bulk_patch, list_ids, root_discovery};
use omp_node_sdk::is04::{RegistryClient, TRANSPORT_MXL};
use omp_node_sdk::{Descriptor, InvokeError, NodeConfig, ParamSpec, ParamStore, ParamType, RawResponse, ReceiverSpec, SetError};
use pipeline::Shared;
use serde_json::{Value, json};

struct Control {
    registry: RegistryClient,
    slot: Arc<Mutex<String>>,
    reconfigure: Arc<AtomicBool>,
}

impl ReceiverControl for Control {
    fn apply(&self, resource: &ReceiverResource) {
        let flow = match (&resource.sender_id, resource.master_enable) {
            (Some(sender), true) => match self.registry.get_sender(sender) {
                Ok(s) => s.flow_id.unwrap_or_default(),
                Err(e) => {
                    eprintln!("omp-stream-out: Sender {sender} nicht auflösbar: {e}");
                    return;
                }
            },
            _ => String::new(),
        };
        *self.slot.lock().expect("lock poisoned") = flow;
        self.reconfigure.store(true, Ordering::Relaxed);
    }
}

struct Store {
    shared: Shared,
    dir: PathBuf,
    public_host: String,
    /// echter Port (bei OMP_PORT=0 erst nach dem Start bekannt)
    public_port: Arc<AtomicU16>,
    key_configured: bool,
    video: Arc<ReceiverConnection<Control>>,
    audio: Arc<ReceiverConnection<Control>>,
}

fn spec(name: &str, kind: ParamType, readonly: bool) -> ParamSpec {
    ParamSpec { name: name.to_string(), kind, unit: None, range: None, readonly }
}

impl Store {
    fn mode(&self) -> Mode {
        self.shared.settings.lock().expect("lock poisoned").mode
    }

    fn apply(&self, name: &str, value: &Value) -> Result<(), String> {
        self.shared.settings.lock().expect("lock poisoned").set(name, value)?;
        self.shared.reconfigure.store(true, Ordering::Relaxed);
        Ok(())
    }
}

impl ParamStore for Store {
    fn descriptor(&self) -> Descriptor {
        use ParamType::{Boolean, Number, String as Text};
        let mut parameters: Vec<ParamSpec> = SETTINGS
            .iter()
            .map(|n| {
                let kind = match *n {
                    "stream.mode" | "stream.url" => Text,
                    "stream.enabled" => Boolean,
                    _ => Number,
                };
                spec(n, kind, false)
            })
            .collect();
        parameters.extend([
            spec("stream.state", Text, true),
            spec("stream.lastError", Text, true),
            spec("stream.bitrateKbps", Number, true),
            spec("stream.reconnects", Number, true),
            spec("stream.playbackUrl", Text, true),
            spec("stream.keyConfigured", Boolean, true),
            spec("connectedVideoFlowId", Text, true),
            spec("connectedAudioFlowId", Text, true),
        ]);
        Descriptor { latency: None, parameters, methods: vec![] }
    }

    fn get(&self, name: &str) -> Option<Value> {
        let s = &self.shared;
        if let Some(v) = s.settings.lock().expect("lock poisoned").get(name) {
            return Some(v);
        }
        Some(match name {
            "stream.state" => json!(*s.state.lock().expect("lock poisoned")),
            "stream.lastError" => json!(*s.last_error.lock().expect("lock poisoned")),
            "stream.bitrateKbps" => json!(s.bitrate_kbps.load(Ordering::Relaxed)),
            "stream.reconnects" => json!(s.reconnects.load(Ordering::Relaxed)),
            "stream.playbackUrl" => {
                let path = self.mode().playlist();
                json!(if path.is_empty() { String::new() } else { format!("http://{}:{}{path}", self.public_host, self.public_port.load(Ordering::Relaxed)) })
            }
            "stream.keyConfigured" => json!(self.key_configured),
            "connectedVideoFlowId" => json!(*s.video_flow.lock().expect("lock poisoned")),
            "connectedAudioFlowId" => json!(*s.audio_flow.lock().expect("lock poisoned")),
            _ => return None,
        })
    }

    fn set(&self, name: &str, value: Value) -> Result<(), SetError> {
        if !SETTINGS.contains(&name) {
            return Err(if self.get(name).is_some() { SetError::ReadOnly } else { SetError::Unknown });
        }
        self.apply(name, &value).map_err(|e| {
            eprintln!("omp-stream-out: {e}");
            SetError::Rejected(e)
        })
    }

    fn invoke(&self, _name: &str, _args: &serde_json::Map<String, Value>) -> Result<(), InvokeError> {
        Err(InvokeError::Unknown)
    }

    fn extra_route(&self, method: &str, path: &str, body: &[u8]) -> Option<RawResponse> {
        if let Some(r) = uibundle::route(method, path) {
            return Some(r);
        }
        let reply = |status: u16, v: Value| RawResponse { status, content_type: "application/json", body: v.to_string().into_bytes() };
        if method == "GET" && path == "/state" {
            let st = self.shared.settings.lock().expect("lock poisoned").clone();
            let state: serde_json::Map<String, Value> = SETTINGS.iter().filter_map(|n| st.get(n).map(|v| (n.to_string(), v))).collect();
            return Some(reply(200, json!({"state": state})));
        }
        if method == "POST" && path == "/state" {
            let Ok(v) = serde_json::from_slice::<Value>(body) else { return Some(reply(400, json!({"error": "invalid JSON body"}))) };
            for n in SETTINGS {
                if let Some(value) = v["state"].get(n)
                    && let Err(e) = self.apply(n, value)
                {
                    return Some(reply(400, json!({"error": e})));
                }
            }
            return Some(reply(200, json!({"ok": true})));
        }
        if method == "GET"
            && let Some((name, content_type)) = served_file(self.mode(), path)
        {
            return Some(match std::fs::read(self.dir.join(name)) {
                Ok(body) => RawResponse { status: 200, content_type, body },
                Err(_) => reply(404, json!({"error": "nicht vorhanden"})),
            });
        }
        let to_raw = |(status, content_type, body)| RawResponse { status, content_type, body };
        let (vid, aid) = (self.video.id(), self.audio.id());
        root_discovery(method, path)
            .or_else(|| list_ids(method, path, "receivers", &[vid, aid]))
            .or_else(|| bulk_discovery(method, path))
            .or_else(|| {
                bulk_patch(method, path, "receivers", body, |id, params| {
                    if id == vid {
                        Some(self.video.patch_staged(params).0)
                    } else if id == aid {
                        Some(self.audio.patch_staged(params).0)
                    } else {
                        None
                    }
                })
            })
            .or_else(|| bulk_patch(method, path, "senders", body, |_, _| None))
            .or_else(|| self.video.handle(method, path, body))
            .or_else(|| self.audio.handle(method, path, body))
            .map(to_raw)
    }

    fn extra_options(&self, path: &str) -> Option<Vec<&'static str>> {
        self.video
            .cors_methods(path)
            .or_else(|| self.audio.cors_methods(path))
            .or_else(|| bulk_cors_methods(path, "senders"))
            .or_else(|| bulk_cors_methods(path, "receivers"))
    }
}

fn env_or(key: &str, fallback: &str) -> String {
    std::env::var(key).unwrap_or_else(|_| fallback.to_string())
}

#[tokio::main(flavor = "current_thread")]
async fn main() -> Result<(), Box<dyn std::error::Error + Send + Sync>> {
    let label = env_or("OMP_LABEL", "Stream Output");
    let host = env_or("OMP_HOST", "127.0.0.1");
    let port: u16 = env_or("OMP_PORT", "9398").parse()?;
    let registry_url = env_or("OMP_REGISTRY_URL", "http://127.0.0.1:8010");
    let nats_url = env_or("OMP_NATS_URL", "nats://localhost:4222");
    let instance_id = std::env::var("OMP_INSTANCE_ID").ok();

    let mut settings = Settings::default();
    for (var, name, numeric) in [
        ("OMP_STREAM_MODE", "stream.mode", false),
        ("OMP_STREAM_URL", "stream.url", false),
        ("OMP_STREAM_VIDEO_KBPS", "stream.videoKbps", true),
        ("OMP_STREAM_AUDIO_KBPS", "stream.audioKbps", true),
        ("OMP_STREAM_HEIGHT", "stream.height", true),
        ("OMP_STREAM_SEGMENT_SECONDS", "stream.segmentSeconds", true),
    ] {
        let text = env_or(var, "");
        if text.is_empty() {
            continue;
        }
        let value = if numeric { json!(text.trim().parse::<u32>().map_err(|e| format!("{var}: {e}"))?) } else { json!(text) };
        settings.set(name, &value)?;
    }
    settings.enabled = env_or("OMP_STREAM_ENABLED", "0") == "1";

    let key_file = std::env::var("OMP_STREAM_KEY_FILE").ok().filter(|p| !p.is_empty());
    let dir = match std::env::var("OMP_STREAM_DIR") {
        Ok(d) if !d.is_empty() => PathBuf::from(d),
        _ => std::env::temp_dir().join(format!("omp-stream-{}", instance_id.clone().unwrap_or_else(|| std::process::id().to_string()))),
    };

    let shared = Shared::new(settings);
    // Direkte Bindung an Flows (Test/Alleinbetrieb); im Betrieb verbindet IS-05.
    for (var, slot) in [("OMP_STREAM_VIDEO_FLOW_ID", &shared.video_flow), ("OMP_STREAM_AUDIO_FLOW_ID", &shared.audio_flow)] {
        if let Ok(f) = std::env::var(var) {
            *slot.lock().expect("lock poisoned") = f;
        }
    }

    let (tx, mut rx) = tokio::sync::mpsc::unbounded_channel::<pipeline::Event>();
    let shutdown = Arc::new(AtomicBool::new(false));
    let heartbeat = Arc::new(AtomicU64::new(0));
    let cfg = pipeline::Config { domain: env_or("OMP_MXL_DOMAIN", "/dev/shm/omp-mxl"), key_file: key_file.clone(), dir: dir.clone(), ffmpeg: env_or("OMP_FFMPEG", "ffmpeg") };
    let thread = {
        let (s, sd, hb) = (shared.clone(), shutdown.clone(), heartbeat.clone());
        std::thread::spawn(move || pipeline::run(cfg, s, tx, sd, hb))
    };

    let (video_id, audio_id) = (omp_node_sdk::idgen::new_v4(), omp_node_sdk::idgen::new_v4());
    let make = |id: &str, slot: &Arc<Mutex<String>>| {
        let control = Control { registry: RegistryClient::new(registry_url.clone()), slot: slot.clone(), reconfigure: shared.reconfigure.clone() };
        Arc::new(ReceiverConnection::new(id.to_string(), control))
    };
    let public_port = Arc::new(AtomicU16::new(port));
    let store = Arc::new(Store {
        shared: shared.clone(),
        dir,
        public_host: host.clone(),
        public_port: public_port.clone(),
        key_configured: key_file.is_some(),
        video: make(&video_id, &shared.video_flow),
        audio: make(&audio_id, &shared.audio_flow),
    });
    let state = shared.clone();
    let receiver = |id: String, media: &str| ReceiverSpec { id: Some(id), transport: Some(TRANSPORT_MXL.to_string()), media_types: Some(vec![media.to_string()]), ..Default::default() };
    let handle = omp_node_sdk::start(
        NodeConfig {
            label,
            host,
            port,
            registry_url,
            nats_url,
            senders: vec![],
            receivers: vec![receiver(video_id, "video/v210"), receiver(audio_id, "audio/float32")],
            instance_id,
            media_ready: omp_node_sdk::MediaReadySource::Probe(Arc::new(move || matches!(state.state.lock().expect("lock poisoned").as_str(), "playing" | "off"))),
        },
        store,
    )
    .await?;
    public_port.store(handle.port, Ordering::Relaxed);
    handle.register_worker("pipeline", heartbeat);
    handle.register_rate_kpi("video_fps", shared.frames.clone());

    let events = async {
        while let Some(pipeline::Event::Error(m)) = rx.recv().await {
            let m = omp_node_sdk::errcode::tag(&m);
            eprintln!("omp-stream-out: {m}");
            handle.publish_alert(m).await;
        }
    };
    tokio::select! {
        _ = tokio::signal::ctrl_c() => {}
        _ = events => eprintln!("omp-stream-out: pipeline thread ended"),
    }
    shutdown.store(true, Ordering::Relaxed);
    let _ = thread.join();
    Ok(())
}
