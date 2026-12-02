//! omp-scaler (Nutzerwunsch 2026-07-28: "einfaches Scaler/Framerate-
//! Converter-Node"): liest eine per Drag & Drop verbundene MXL-
//! Videoquelle beliebiger Auflösung/Framerate und schreibt sie als
//! zweiten MXL-Flow in einem fest konfigurierten Zielformat zurück —
//! ergänzt die einstellbaren Standard-Formate pro Rolle
//! (`orchestrator/internal/workflows/formats.go`, Nachtrag 109): eine
//! Quelle mit z. B. `480p25` lässt sich damit hochskalieren, bevor sie
//! z. B. einen `1080p50`-Bildmischer erreicht, oder umgekehrt.
//!
//! Kein eigener Konvertierungs-Code: `omp_mediaio::mxl::MxlVideoOutput`
//! baut die Skalier-/Rate-Kette bereits selbst (s. `pipeline.rs`-
//! Moduldoku) — dieser Node ist nur die Verkabelung MXL-Eingang →
//! MXL-Ausgang im Zielformat.

mod pipeline;

use std::sync::Arc;
use std::sync::Mutex;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};

use omp_node_sdk::connection::{
    bulk_cors_methods, bulk_discovery, bulk_patch, list_ids, root_discovery, ReceiverConnection,
    ReceiverControl, ReceiverResource,
};
use omp_node_sdk::is04::{RegistryClient, TRANSPORT_MXL};
use omp_node_sdk::node::FlowSpec;
use omp_node_sdk::{
    Descriptor, InvokeError, LatencyInfo, LatencyRange, MethodArg, MethodSpec, NodeConfig,
    ParamSpec, ParamStore, ParamType, RawResponse, ReceiverSpec, SenderSpec, SetError,
};
use serde_json::Value;

/// Setzt IS-05-PATCHes (Quellwahl) auf die Pipeline um — identisches
/// Muster zu `omp-viewer::main::ViewerControl`: löst `sender_id` über
/// die Registry-Query-API zu einer MXL-`flow_id` auf und lässt die
/// Pipeline neu aufbauen. Ein leerer/abwesender `sender_id` (oder
/// `master_enable=false`) trennt.
struct ScalerControl {
    registry: RegistryClient,
    pipeline: pipeline::PipelineHandle,
    connected_flow_id: Arc<Mutex<String>>,
}

impl ReceiverControl for ScalerControl {
    fn apply(&self, resource: &ReceiverResource) {
        match (&resource.sender_id, resource.master_enable) {
            (Some(sender_id), true) => match self.registry.get_sender(sender_id) {
                Ok(sender) => match sender.flow_id {
                    Some(flow_id) => {
                        *self.connected_flow_id.lock().expect("lock poisoned") = flow_id.clone();
                        self.pipeline.connect(flow_id);
                    }
                    None => eprintln!("omp-scaler: sender {sender_id} has no flow_id"),
                },
                Err(e) => eprintln!("omp-scaler: resolve sender {sender_id} failed: {e}"),
            },
            _ => {
                *self.connected_flow_id.lock().expect("lock poisoned") = String::new();
                self.pipeline.disconnect();
            }
        }
    }
}

struct ScalerStore {
    connected_flow_id: Arc<Mutex<String>>,
    target_flow_id: String,
    target_width: u32,
    target_height: u32,
    target_framerate_numerator: u32,
    target_framerate_denominator: u32,
    /// Wirksame Bildratenwandlung (`videorate`/`blend`, nach Plugin-Prüfung).
    rate_mode: omp_mediaio::framerate::RateMode,
    connection: Arc<ReceiverConnection<ScalerControl>>,
    // pipeline (D8 Teil 3): eigener Klon nur für `invoke("setOutputDelay")`
    // — `ScalerControl` hält den anderen für IS-05-Connect/Disconnect.
    pipeline: pipeline::PipelineHandle,
}

impl ParamStore for ScalerStore {
    fn descriptor(&self) -> Descriptor {
        Descriptor {
            // D8 Teil 1 (UMSETZUNG.md, ARCHITECTURE.md §15.1 Punkt 1/4): live
            // per Kopf-Index-Vergleich gemessen (5 Samples eines echten
            // Testworkflows `src(25fps)->scaler->mix`, `docs/decisions.md`
            // Nachtrag zu D8 Teil 1) — `omp-scaler` reicht den MXL-Origin-
            // Index unverändert durch (C13-Nachtrag 2), der Scaler-Ausgang
            // lag deshalb in allen 5 Samples exakt einen Grain (=1 Frame der
            // Ziel-Framerate) hinter dem Eingang zurück, deterministisch
            // (min==max). Ergänzende `omp-video-mixer-me`/`omp-audio-mixer`-
            // Vermessung: `nodes/omp-video-mixer-me/src/main.rs`,
            // `nodes/omp-audio-mixer/src/main.rs`.
            // supportsDelayCompensation: true seit D8 Teil 3 (ARCHITECTURE.md
            // §15.1 Punkt 3) — `setOutputDelay(frames)` unten real
            // implementiert (nicht nur deklariert), `omp-scaler` reicht den
            // MXL-Origin-Index unverändert durch (s. Latenz-Kommentar oben),
            // "Ausgangs-Grain(N) = Eingangs-Grain(N) + D" gilt hier direkt.
            latency: Some(LatencyInfo {
                // Blend: der FFmpeg-Filter `framerate` braucht ein Eingangsbild Vorlauf
                // (`latency-input-frames=1`). Gemessen (`examples/rate_check.rs`,
                // `OMP_RC_MODE=latency`, Blitzbild-Laufzeit gegenüber `videorate`):
                // 30→25 +9 ms, 60→25 +13 ms, 25→50 +43 ms; bei gleicher Rate entfällt
                // die Stufe (+0 ms). Obergrenze = 1 Eingangsbild der langsamsten
                // üblichen Quelle (24 fps) in Zielbildern.
                video: Some(LatencyRange {
                    min_latency_frames: 1,
                    max_latency_frames: if self.rate_mode == omp_mediaio::framerate::RateMode::Blend {
                        1 + (self.target_framerate_numerator as f64 / self.target_framerate_denominator.max(1) as f64 / 24.0).ceil() as u32
                    } else {
                        1
                    },
                }),
                audio: None,
                data: None,
                supports_delay_compensation: true,
            }),
            parameters: vec![
                ParamSpec {
                    name: "connectedFlowId".to_string(),
                    kind: ParamType::String,
                    unit: None,
                    range: None,
                    readonly: true,
                },
                ParamSpec {
                    name: "targetFlowId".to_string(),
                    kind: ParamType::String,
                    unit: None,
                    range: None,
                    readonly: true,
                },
                ParamSpec {
                    name: "targetWidth".to_string(),
                    kind: ParamType::Number,
                    unit: None,
                    range: None,
                    readonly: true,
                },
                ParamSpec {
                    name: "targetHeight".to_string(),
                    kind: ParamType::Number,
                    unit: None,
                    range: None,
                    readonly: true,
                },
                ParamSpec {
                    name: "targetFramerate".to_string(),
                    kind: ParamType::String,
                    unit: None,
                    range: None,
                    readonly: true,
                },
                ParamSpec {
                    name: "frameRateConversion".to_string(),
                    kind: ParamType::String,
                    unit: None,
                    range: None,
                    readonly: true,
                },
            ],
            methods: vec![MethodSpec {
                name: "setOutputDelay".to_string(),
                args: vec![MethodArg {
                    name: "frames".to_string(),
                    kind: ParamType::Number,
                }],
            }],
        }
    }

    fn get(&self, name: &str) -> Option<Value> {
        match name {
            "connectedFlowId" => Some(serde_json::json!(
                *self.connected_flow_id.lock().expect("lock poisoned")
            )),
            "targetFlowId" => Some(serde_json::json!(self.target_flow_id)),
            "targetWidth" => Some(serde_json::json!(self.target_width)),
            "targetHeight" => Some(serde_json::json!(self.target_height)),
            "targetFramerate" => Some(serde_json::json!(format!(
                "{}/{}",
                self.target_framerate_numerator, self.target_framerate_denominator
            ))),
            "frameRateConversion" => Some(serde_json::json!(self.rate_mode.name())),
            _ => None,
        }
    }

    fn set(&self, _name: &str, _value: Value) -> Result<(), SetError> {
        Err(SetError::ReadOnly)
    }

    fn invoke(
        &self,
        name: &str,
        args: &serde_json::Map<String, Value>,
    ) -> Result<(), InvokeError> {
        match name {
            // D8 Teil 3 (ARCHITECTURE.md §15.1 Punkt 3): vom Orchestrator
            // beim Start aufgerufen, um den Ausgang um genau `frames`
            // Bilder später bereitzustellen; das Etikett bleibt der
            // durchgereichte Ursprung (`omp-mediaio::mxl::write_loop`).
            "setOutputDelay" => {
                let frames = args
                    .get("frames")
                    .and_then(Value::as_f64)
                    .filter(|v| v.is_finite() && *v >= 0.0)
                    .map(|v| v as u64)
                    .ok_or(InvokeError::Unknown)?;
                self.pipeline.set_output_delay(frames);
                Ok(())
            }
            _ => Err(InvokeError::Unknown),
        }
    }

    fn extra_route(&self, method: &str, path: &str, body: &[u8]) -> Option<RawResponse> {
        let to_raw = |(status, content_type, body)| RawResponse {
            status,
            content_type,
            body,
        };
        root_discovery(method, path)
            .or_else(|| list_ids(method, path, "receivers", &[self.connection.id()]))
            .or_else(|| bulk_discovery(method, path))
            .or_else(|| {
                bulk_patch(method, path, "receivers", body, |id, params| {
                    (self.connection.id() == id).then(|| self.connection.patch_staged(params).0)
                })
            })
            .or_else(|| bulk_patch(method, path, "senders", body, |_, _| None))
            .or_else(|| self.connection.handle(method, path, body))
            .map(to_raw)
    }

    fn extra_options(&self, path: &str) -> Option<Vec<&'static str>> {
        self.connection
            .cors_methods(path)
            .or_else(|| bulk_cors_methods(path, "senders"))
            .or_else(|| bulk_cors_methods(path, "receivers"))
    }
}

fn env_or(key: &str, fallback: &str) -> String {
    std::env::var(key).unwrap_or_else(|_| fallback.to_string())
}

#[tokio::main(flavor = "current_thread")]
async fn main() -> Result<(), Box<dyn std::error::Error + Send + Sync>> {
    let label = env_or("OMP_LABEL", "Scaler");
    let host = env_or("OMP_HOST", "127.0.0.1");
    let port: u16 = env_or("OMP_PORT", "9380").parse()?;
    let registry_url = env_or("OMP_REGISTRY_URL", "http://127.0.0.1:8010");
    let nats_url = env_or("OMP_NATS_URL", "nats://localhost:4222");
    let domain = env_or("OMP_MXL_DOMAIN", "/dev/shm/omp-mxl");
    // Zielformat wie bei `omp-source` (Nachtrag 109): dieselben
    // OMP_WIDTH/OMP_HEIGHT/OMP_FRAMERATE_NUM/OMP_FRAMERATE_DEN-
    // Umgebungsvariablen, gesetzt aus derselben Rollen-Formatwahl
    // (orchestrator/internal/workflows/formats.go) — ein unkonfigurierter
    // Scaler verhält sich wie eine unkonfigurierte Source (640×480@25).
    let target_width: u32 = env_or("OMP_WIDTH", "").parse().unwrap_or(640);
    let target_height: u32 = env_or("OMP_HEIGHT", "").parse().unwrap_or(480);
    let target_framerate_numerator: u32 = env_or("OMP_FRAMERATE_NUM", "").parse().unwrap_or(25);
    let target_framerate_denominator: u32 = env_or("OMP_FRAMERATE_DEN", "").parse().unwrap_or(1);
    // Bildratenwandlung: `videorate` (Standard) oder `blend` (Plugin
    // `avvideofilter`, überblendet statt zu verwerfen/verdoppeln). `rate_mode`
    // ist der Wunsch, `rate_mode_effective` das, was wirklich läuft.
    let rate_mode = omp_mediaio::framerate::RateMode::from_env();
    let rate_mode_effective = omp_mediaio::framerate::resolve(rate_mode);
    // Vom Instanz-Launcher gesetzt (`UMSETZUNG.md` C8), sonst leer bei
    // manuellem Start.
    let instance_id = std::env::var("OMP_INSTANCE_ID").ok();

    // Wie bei omp-viewer/omp-recorder: die Receiver-ID wird hier erzeugt,
    // weil der IS-05-Receiver-Connection-Endpoint (ReceiverConnection)
    // schon vor start() unter der endgültigen ID verdrahtet sein muss.
    let receiver_id = omp_node_sdk::idgen::new_v4();
    // Flow-UUID == MXL-flow-id-Konvention (`UMSETZUNG.md` C4), wie bei
    // omp-source.
    let target_flow_id = omp_node_sdk::idgen::new_v4();

    let (tx, mut rx) = tokio::sync::mpsc::unbounded_channel::<pipeline::Event>();
    let shutdown = Arc::new(AtomicBool::new(false));
    let (ready_tx, ready_rx) = tokio::sync::oneshot::channel();

    let pipeline_config = pipeline::Config {
        domain,
        target_flow_id: target_flow_id.clone(),
        label: label.clone(),
        target_width,
        target_height,
        target_framerate_numerator,
        target_framerate_denominator,
        rate_mode,
    };
    let pipeline_shutdown = shutdown.clone();
    let pipeline_heartbeat = Arc::new(AtomicU64::new(0));
    let pipeline_heartbeat_thread = pipeline_heartbeat.clone();
    let pipeline_thread = std::thread::spawn(move || {
        pipeline::run(pipeline_config, tx, pipeline_shutdown, ready_tx, pipeline_heartbeat_thread)
    });

    let pipeline_handle = match ready_rx.await {
        Ok(Ok(handle)) => handle,
        Ok(Err(e)) => {
            eprintln!("omp-scaler: pipeline init failed: {e}");
            return Err(e.into());
        }
        Err(_) => {
            eprintln!("omp-scaler: pipeline thread ended before reporting readiness");
            return Err("pipeline thread ended before reporting readiness".into());
        }
    };

    let media_ready_pipeline = pipeline_handle.clone();
    // D8 Teil 3: eigener Klon für `invoke("setOutputDelay")` — der
    // Original-Handle wandert unten vollständig in `ScalerControl`.
    let delay_pipeline = pipeline_handle.clone();
    let connected_flow_id = Arc::new(Mutex::new(String::new()));
    let connection = Arc::new(ReceiverConnection::new(
        receiver_id.clone(),
        ScalerControl {
            registry: RegistryClient::new(registry_url.clone()),
            pipeline: pipeline_handle,
            connected_flow_id: connected_flow_id.clone(),
        },
    ));

    let store: Arc<dyn ParamStore> = Arc::new(ScalerStore {
        connected_flow_id,
        target_flow_id: target_flow_id.clone(),
        target_width,
        target_height,
        target_framerate_numerator,
        target_framerate_denominator,
        rate_mode: rate_mode_effective,
        connection,
        pipeline: delay_pipeline,
    });

    let handle = omp_node_sdk::start(
        NodeConfig {
            label,
            host,
            port,
            registry_url,
            nats_url,
            senders: vec![SenderSpec {
                transport: Some(TRANSPORT_MXL.to_string()),
                flow: Some(FlowSpec::Video {
                    id: Some(target_flow_id),
                    frame_width: target_width,
                    frame_height: target_height,
                    grain_rate_numerator: target_framerate_numerator,
                    grain_rate_denominator: target_framerate_denominator,
                }),
                ..Default::default()
            }],
            receivers: vec![ReceiverSpec {
                id: Some(receiver_id),
                transport: Some(TRANSPORT_MXL.to_string()),
                media_types: Some(vec!["video/v210".to_string()]),
                ..Default::default()
            }],
            instance_id,
            // "media-ready" (ARCHITECTURE.md §5 Punkt 6) über
            // PipelineHandle::media_ready() — false vor dem ersten
            // Connect und direkt nach jedem Quellwechsel, bis der neu
            // aufgebaute Ausgang nachweislich schreibt.
            media_ready: omp_node_sdk::MediaReadySource::Probe(Arc::new(move || {
                media_ready_pipeline.media_ready()
            })),
        },
        store,
    )
    .await?;

    // omp_node_sdk::liveness::LivenessMonitor (docs/decisions.md
    // Nachtrag 130/131).
    handle.register_worker("pipeline", pipeline_heartbeat);

    let events = async {
        while let Some(event) = rx.recv().await {
            match event {
                pipeline::Event::Error(message) => {
                    // Fehlercode [OMP-nnnn] voranstellen, wenn die Meldung einem Katalogeintrag entspricht (Kap. 72.8)
                    let message = omp_node_sdk::errcode::tag(&message);
                    eprintln!("omp-scaler: pipeline error: {message}");
                    handle.publish_alert(message).await;
                }
            }
        }
    };

    tokio::select! {
        _ = tokio::signal::ctrl_c() => {
            eprintln!("omp-scaler: shutdown requested");
        }
        _ = events => {
            eprintln!("omp-scaler: pipeline thread ended");
        }
    }

    shutdown.store(true, Ordering::Relaxed);
    let _ = pipeline_thread.join();

    Ok(())
}
