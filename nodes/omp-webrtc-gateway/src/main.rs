//! `omp-webrtc-gateway` (Nachtrag 240/241): Smartphone-Kamera per WebRTC
//! (WHIP, H.264 + Opus) → MXL-Flow. Schritt 1 des Plans aus Nachtrag 240:
//! nur die Kamera-Richtung (Ingest), Signalisierung und Testseite; die
//! Monitor-Richtung (WHEP) und die Handy-Bedienseite folgen.
//!
//! Endpunkte (über `ParamStore::extra_route`, Port = Node-Port):
//! - `POST /whip` — SDP-Offer (`application/sdp`) → `201` + SDP-Answer.
//!   Eine laufende Sitzung wird ersetzt (eine Kamera je Node).
//! - `DELETE /whip` — Sitzung beenden (kein sitzungsspezifisches
//!   `Location`-Ziel, weil `RawResponse` keine Zusatz-Header kennt).
//! - `GET /` (= `/camera.html`, Alias `/whip-test.html`) — Handy-Sendeseite
//!   (Kamera → WHIP, Kameraauswahl, Latenzmessung).
//! - `GET /clock` — Server-Uhrzeit für den Uhrenabgleich der Latenzmessung.
//!
//! Richtung `monitor` (`OMP_WEBRTC_GATEWAY_DIRECTION=monitor`, Schritt 3):
//! MXL → Handy. Zwei IS-05-Receiver (Video, Audio) wählen die Quelle,
//! `POST /whep` / `DELETE /whep` bedient den Zuschauer, `GET /` liefert die
//! Monitor-Seite (`monitor.html`).

mod ice;
mod invite;
mod monitor;
mod pipeline;
mod tally;
mod uibundle;

use std::sync::{Arc, Mutex};
use std::time::Duration;

use omp_node_sdk::connection::{
    ReceiverConnection, ReceiverControl, ReceiverResource, bulk_cors_methods, bulk_discovery,
    bulk_patch, list_ids, root_discovery,
};
use omp_node_sdk::is04::{RegistryClient, TRANSPORT_MXL};
use omp_node_sdk::node::FlowSpec;
use omp_node_sdk::{
    Descriptor, InvokeError, NodeConfig, ParamSpec, ParamStore, ParamType, RawResponse,
    ReceiverSpec, RouteRequest, SenderSpec, SetError,
};
use serde_json::Value;

const CAMERA_PAGE: &str = include_str!("camera.html");
const MONITOR_PAGE: &str = include_str!("monitor.html");
const TESTSIGNAL_PAGE: &str = include_str!("testsignal.html");

/// Sagt der Seite, ob sie ohne Einladungs-Token starten darf.
fn with_access(page: &str, open: bool) -> String {
    if open { page.replacen("const OPEN_ACCESS = false;", "const OPEN_ACCESS = true;", 1) } else { page.to_string() }
}

/// Einladungsablage dieser Instanz (Kap. 81): `OMP_WEBRTC_GATEWAY_STATE_DIR`,
/// sonst `.run/webrtc-gateway` relativ zum Arbeitsverzeichnis des Nodes (Dev:
/// Projektwurzel). Eine Datei je Zustandsschlüssel und Richtung. Der Schlüssel
/// ist `OMP_STATE_KEY` (setzt der Orchestrator; bleibt bei einem manuellen
/// Neustart mit neuer Instanz-ID gleich), sonst `OMP_INSTANCE_ID`, sonst
/// `default`. Räumt beim Start Dateien anderer Instanzen weg, die länger als
/// 90 Tage unverändert sind (`OMP_WEBRTC_GATEWAY_INVITE_KEEP_DAYS`).
fn invite_store(direction: &str) -> Arc<invite::InviteStore> {
    let dir = env_or("OMP_WEBRTC_GATEWAY_STATE_DIR", ".run/webrtc-gateway");
    let safe = |v: String| Some(v).filter(|s| !s.is_empty() && s.chars().all(|c| c.is_ascii_alphanumeric() || c == '-'));
    let key = std::env::var("OMP_STATE_KEY").ok().and_then(safe)
        .or_else(|| std::env::var("OMP_INSTANCE_ID").ok().and_then(safe))
        .unwrap_or_else(|| "default".into());
    let days: u64 = env_or("OMP_WEBRTC_GATEWAY_INVITE_KEEP_DAYS", "90").parse().unwrap_or(90);
    let open = matches!(env_or("OMP_WEBRTC_GATEWAY_OPEN_ACCESS", "").to_ascii_lowercase().as_str(), "1" | "true" | "on");
    if open {
        eprintln!("omp-webrtc-gateway: OFFENER ZUGANG — ohne Einladung kann jeder, der diesen Node im Netz erreicht, senden bzw. zusehen");
    }
    let file = std::path::Path::new(&dir).join(format!("invites-{direction}-{key}.json"));
    let store = Arc::new(invite::InviteStore::persistent(file).with_open_access(open));
    invite::spawn_housekeeping(store.clone(), Duration::from_secs(days.max(1) * 24 * 3600));
    store
}

fn env_or(key: &str, fallback: &str) -> String {
    match std::env::var(key) {
        Ok(v) if !v.is_empty() => v,
        _ => fallback.to_string(),
    }
}

fn latency_value(v: Option<f64>) -> Value {
    v.map_or(Value::Null, |ms| {
        serde_json::json!((ms * 10.0).round() / 10.0)
    })
}

struct CameraStore {
    preview_url: String,
    flow_id: String,
    audio_flow_id: String,
    gateway: Arc<pipeline::Gateway>,
    invites: Arc<invite::InviteStore>,
    // Bugliste 2026-09-25 #1: der Token, der die AKTUELL aktive WHIP-
    // Sitzung eröffnet hat (`None` ohne aktive Sitzung) — ermöglicht dem
    // `DELETE /invites?disconnect=true`-Pfad, gezielt NUR dann zu
    // trennen, wenn der widerrufene Token tatsächlich zur laufenden
    // Sitzung gehört (nicht z. B. zu einer bereits ersetzten/beendeten).
    active_token: Arc<Mutex<Option<String>>>,
    /// Tally für die Sendeseite (`GET /tally`).
    tally: Arc<tally::TallyState>,
    /// Handy-Sendeseite mit den Betriebswerten des Gateways als vorgewählte
    /// Auflösung/Bildrate (einmal beim Start gebaut).
    camera_page: Vec<u8>,
    /// AMWA BCP-008-02 (Sender-Status): keine Sendesitzung bzw. keine Bilder → `Unhealthy` (s. `spawn_camera_monitor_tick`).
    monitor: Arc<omp_node_sdk::Monitor>,
}

/// BCP-008-02-Tick der Kamera-Richtung (1 s): `transmissionStatus` folgt der WHIP-Sitzung (ohne Handy-Verbindung
/// `Unhealthy`), `essenceStatus` zusätzlich dem Bildfluss (Sitzung steht, aber seit dem letzten Tick kein Bild →
/// `Unhealthy`). Der Signalweg liest daraus „Gateway liefert kein Bild“.
fn spawn_camera_monitor_tick(
    monitor: Arc<omp_node_sdk::Monitor>,
    gateway: Arc<pipeline::Gateway>,
    invites: Arc<invite::InviteStore>,
    active_token: Arc<Mutex<Option<String>>>,
) {
    tokio::spawn(async move {
        let mut ticker = tokio::time::interval(Duration::from_secs(1));
        let mut last_frames = gateway.frames();
        loop {
            ticker.tick().await;
            // Läuft die Einladung der sendenden Kamera ab, endet ihre Sitzung.
            {
                let mut active = active_token.lock().expect("lock poisoned");
                if active.as_deref().is_some_and(|t| !invites.is_valid(t)) {
                    gateway.teardown();
                    *active = None;
                }
            }
            let delay = monitor.status_reporting_delay();
            let frames = gateway.frames();
            let flowing = frames != last_frames;
            last_frames = frames;
            let connected = gateway.connection_state() == "connected";
            let ok = omp_node_sdk::HealthLevel::Healthy;
            let bad = omp_node_sdk::HealthLevel::Unhealthy;
            monitor.activity.observe(
                if connected { ok } else { bad },
                delay,
                Some("keine Sendesitzung: das Handy ist nicht verbunden"),
            );
            monitor.content.observe(
                if connected && flowing { ok } else { bad },
                delay,
                Some(if connected { "Sitzung steht, aber es kommen keine Bilder an" } else { "keine Sendesitzung, daher kein Bild" }),
            );
        }
    });
}

impl ParamStore for CameraStore {
    fn descriptor(&self) -> Descriptor {
        let ro = |name: &str, kind: ParamType| ParamSpec {
            name: name.to_string(),
            kind,
            unit: None,
            range: None,
            readonly: true,
        };
        let mut parameters = vec![
                ro("previewUrl", ParamType::String),
                ro("flowId", ParamType::String),
                ro("audioFlowId", ParamType::String),
                ro("whipEndpoint", ParamType::String),
                ro("openAccess", ParamType::Boolean),
                ro("connectionState", ParamType::String),
                ro("sessionActive", ParamType::Boolean),
                ro("jitterbufferMs", ParamType::Number),
                // Glas-zu-Glas-Messung (Sendeseite im Messmodus), null ohne
                // frische Messung; Endpunkt: Zeitstempel-Zeichnung im Bild
                // bis direkt hinter den Decoder (ohne Kamera-Aufnahme und
                // MXL-Schreiben, s. pipeline.rs / Nachtrag 242).
                ro("e2eLatencyMs", ParamType::Number),
                ro("e2eLatencyLastMs", ParamType::Number),
                ro("e2eLatencyMaxMs", ParamType::Number),
                // Gefilmte Prüftafel (/testsignal.html): Latenz einschließlich Kamerasensor bzw. Mikrofon
                ro("camTestVideoLatencyMs", ParamType::Number),
                ro("camTestAudioLatencyMs", ParamType::Number),
        ];
        parameters.extend(self.monitor.param_specs("monitor"));
        Descriptor { latency: None, parameters, methods: self.monitor.method_specs("monitor") }
    }

    fn get(&self, name: &str) -> Option<Value> {
        match name {
            "previewUrl" => Some(serde_json::json!(self.preview_url)),
            "flowId" => Some(serde_json::json!(self.flow_id)),
            "audioFlowId" => Some(serde_json::json!(self.audio_flow_id)),
            "whipEndpoint" => Some(serde_json::json!("/whip")),
            "openAccess" => Some(serde_json::json!(self.invites.is_open())),
            "connectionState" => Some(serde_json::json!(self.gateway.connection_state())),
            "sessionActive" => Some(serde_json::json!(
                self.gateway.connection_state() == "connected"
            )),
            "jitterbufferMs" => Some(serde_json::json!(self.gateway.latency_ms())),
            "camTestVideoLatencyMs" => Some(latency_value(self.gateway.cam_test().0)),
            "camTestAudioLatencyMs" => Some(latency_value(self.gateway.cam_test().1)),
            "e2eLatencyMs" => Some(latency_value(
                self.gateway.latency_stats().map(|(avg, _, _)| avg),
            )),
            "e2eLatencyLastMs" => Some(latency_value(
                self.gateway.latency_stats().map(|(_, last, _)| last),
            )),
            "e2eLatencyMaxMs" => Some(latency_value(
                self.gateway.latency_stats().map(|(_, _, max)| max),
            )),
            _ => self.monitor.get("monitor", name, None, Vec::new),
        }
    }

    fn set(&self, name: &str, _value: Value) -> Result<(), SetError> {
        match name {
            "previewUrl" | "flowId" | "audioFlowId" | "openAccess" | "whipEndpoint" | "connectionState" | "sessionActive"
            | "jitterbufferMs" | "e2eLatencyMs" | "e2eLatencyLastMs" | "e2eLatencyMaxMs" | "camTestVideoLatencyMs" | "camTestAudioLatencyMs" => {
                Err(SetError::ReadOnly)
            }
            _ => match self.monitor.set("monitor", name, &_value) {
                Some(true) => Ok(()),
                _ => Err(SetError::Unknown),
            },
        }
    }

    fn invoke(
        &self,
        name: &str,
        _args: &serde_json::Map<String, Value>,
    ) -> Result<(), InvokeError> {
        if self.monitor.invoke("monitor", name) { Ok(()) } else { Err(InvokeError::Unknown) }
    }

    fn extra_route_ext(&self, req: &RouteRequest<'_>) -> Option<(RawResponse, Vec<(String, String)>)> {
        ws_route(req, "/whip", |m, p, b| self.extra_route(m, p, b))
    }

    fn extra_route(&self, method: &str, path: &str, body: &[u8]) -> Option<RawResponse> {
        let text = |status: u16, body: String| RawResponse {
            status,
            content_type: "text/plain",
            body: body.into_bytes(),
        };
        // `path` trägt einen eventuellen Query-String mit (`/whip?token=…`,
        // `tiny_http::Request::url()`) — für den Routenvergleich unten
        // ausblenden, s. `uibundle.rs`-Vorbild ("der Orchestrator hängt
        // `?access_token=` an"). Der volle `path` bleibt für
        // `invite::token_from_query` erhalten.
        let bare_path = path.split('?').next().unwrap_or(path);
        match (method, bare_path) {
            // Handy-Sendeseite (`/whip-test.html` bleibt als Alias aus Schritt 1).
            ("GET", "/" | "/camera.html" | "/whip-test.html") => Some(RawResponse {
                status: 200,
                content_type: "text/html; charset=utf-8",
                body: if self.invites.is_open() {
                    with_access(&String::from_utf8_lossy(&self.camera_page), true).into_bytes()
                } else {
                    self.camera_page.clone()
                },
            }),
            // Prüftafel für Kamera-Messungen: auf einem zweiten Gerät öffnen und mit der Kamera filmen.
            ("GET", "/testsignal.html") => Some(RawResponse {
                status: 200,
                content_type: "text/html; charset=utf-8",
                body: TESTSIGNAL_PAGE.as_bytes().to_vec(),
            }),
            // Uhrenabgleich für die Latenzmessung: die Seite schätzt daraus
            // ihren Versatz zur Server-Uhr (NTP-artig, kleinste RTT gewinnt).
            ("GET", "/clock") => Some(RawResponse {
                status: 200,
                content_type: "application/json",
                body: serde_json::json!({"ms": pipeline::server_epoch_ms()})
                    .to_string()
                    .into_bytes(),
            }),
            ("GET", "/tally") if self.invites.is_valid(invite::token_from_query(path)) => Some(RawResponse {
                status: 200,
                content_type: "application/json",
                body: self.tally.json().to_string().into_bytes(),
            }),
            (_, "/whip" | "/tally") if !self.invites.is_valid(invite::token_from_query(path)) => {
                // Einladungspflicht (Nutzerwunsch 2026-09-23, "security!")
                // — s. invite.rs-Moduldoku: kein Fallback auf das alte,
                // offene Verhalten, auch nicht bei leerem Einladungssatz.
                Some(text(401, "missing or invalid invite token".to_string()))
            }
            ("POST", "/whip") => {
                let Ok(offer) = std::str::from_utf8(body) else {
                    return Some(text(400, "offer is not UTF-8".to_string()));
                };
                Some(match self.gateway.whip_offer(offer) {
                    Ok(answer) => {
                        // Bugliste 2026-09-25 #1: dieser Token hat gerade
                        // die (jede vorherige ersetzende, s. Moduldoku
                        // "eine Kamera je Node") aktive Sitzung eröffnet.
                        *self.active_token.lock().expect("lock poisoned") =
                            Some(invite::token_from_query(path).to_string());
                        RawResponse {
                            status: 201,
                            content_type: "application/sdp",
                            body: answer.into_bytes(),
                        }
                    }
                    Err(e) => {
                        eprintln!("omp-webrtc-gateway: WHIP offer failed: {e}");
                        text(500, e)
                    }
                })
            }
            ("DELETE", "/whip") => {
                self.gateway.teardown();
                *self.active_token.lock().expect("lock poisoned") = None;
                Some(text(200, "ok".to_string()))
            }
            _ => invite::route(&self.invites, method, path, body, |token, also_disconnect| {
                if also_disconnect {
                    let mut active = self.active_token.lock().expect("lock poisoned");
                    if active.as_deref() == Some(token) {
                        self.gateway.teardown();
                        *active = None;
                    }
                }
            })
            .or_else(|| uibundle::route(method, bare_path)),
        }
    }

    /// Browser und Handys rufen diese Seiten und Endpunkte direkt am Node auf; sie sind durch das Einladungs-Token geschützt (invite.rs),
    /// nicht durch das Node-API-Token (Audit 2026-10-23 B1).
    fn public_route(&self, method: &str, path: &str) -> bool {
        let bare = path.split('?').next().unwrap_or(path);
        matches!((method, bare), ("GET", "/" | "/camera.html" | "/whip-test.html" | "/testsignal.html" | "/clock" | "/health") | (_, "/whip" | "/tally"))
    }

    fn extra_options(&self, path: &str) -> Option<Vec<&'static str>> {
        // CORS-Preflight spiegelt die echte Ziel-URL inkl. Query-String
        // (der Browser hängt `?token=…` an dieselbe Anfrage) — hier
        // ebenfalls ausblenden.
        (path.split('?').next().unwrap_or(path) == "/whip").then(|| vec!["POST", "DELETE"])
    }
}

/// Gemeinsame Hülle um `extra_route` für `/whip` und `/whep` (Vertrag für WHIP/WHEP-Clients wie Kommentatoren-Seiten):
/// - `Authorization: Bearer <Token>` gilt wie `?token=` (keine Zugangsdaten in der URL nötig),
/// - die 201-Antwort trägt `Location` (RFC 9725; es gibt eine Sitzung je Endpunkt, das Ziel für `DELETE` ist der Endpunkt),
/// - `GET /health` meldet `{"ok":true}` ohne Anmeldung.
fn ws_route(
    req: &RouteRequest<'_>,
    endpoint: &str,
    inner: impl Fn(&str, &str, &[u8]) -> Option<RawResponse>,
) -> Option<(RawResponse, Vec<(String, String)>)> {
    let bare = req.path.split('?').next().unwrap_or(req.path);
    if req.method == "GET" && bare == "/health" {
        return Some((RawResponse { status: 200, content_type: "application/json", body: br#"{"ok":true}"#.to_vec() }, Vec::new()));
    }
    let path = invite::path_with_bearer(req.path, req.headers);
    let r = inner(req.method, &path, req.body)?;
    let extra = if req.method == "POST" && bare == endpoint && r.status == 201 { vec![("Location".to_string(), endpoint.to_string())] } else { Vec::new() };
    Some((r, extra))
}

/// Für beide Richtungen gleiche Node-Basiskonfiguration.
struct Common {
    label: String,
    host: String,
    port: u16,
    registry_url: String,
    nats_url: String,
    domain: String,
    instance_id: Option<String>,
}

#[tokio::main(flavor = "current_thread")]
async fn main() -> Result<(), Box<dyn std::error::Error + Send + Sync>> {
    // `OMP_WEBRTC_GATEWAY_DIRECTION=camera|monitor` (Muster wie
    // `OMP_2110_GATEWAY_DIRECTION`): camera = Handy → MXL (WHIP),
    // monitor = MXL → Handy (WHEP).
    let monitor = env_or("OMP_WEBRTC_GATEWAY_DIRECTION", "camera") == "monitor";
    let common = Common {
        label: env_or(
            "OMP_LABEL",
            if monitor {
                "WebRTC-Monitor"
            } else {
                "WebRTC-Kamera"
            },
        ),
        host: env_or("OMP_HOST", "127.0.0.1"),
        port: env_or("OMP_PORT", if monitor { "9442" } else { "9440" }).parse()?,
        registry_url: env_or("OMP_REGISTRY_URL", "http://127.0.0.1:8010"),
        nats_url: env_or("OMP_NATS_URL", "nats://localhost:4222"),
        domain: env_or("OMP_MXL_DOMAIN", "/dev/shm/omp-mxl"),
        instance_id: std::env::var("OMP_INSTANCE_ID").ok(),
    };
    if monitor {
        run_monitor(common).await
    } else {
        run_camera(common).await
    }
}

async fn run_camera(common: Common) -> Result<(), Box<dyn std::error::Error + Send + Sync>> {
    let Common {
        label,
        host,
        port,
        registry_url,
        nats_url,
        domain,
        instance_id,
    } = common;
    // Workflow-Auflösung/-Format (wie omp-source): fehlt/ungültig → Default.
    let width: u32 = env_or("OMP_WIDTH", "").parse().unwrap_or(1280);
    let height: u32 = env_or("OMP_HEIGHT", "").parse().unwrap_or(720);
    let fps_num: u32 = env_or("OMP_FRAMERATE_NUM", "").parse().unwrap_or(25);
    let fps_den: u32 = env_or("OMP_FRAMERATE_DEN", "").parse().unwrap_or(1);
    let latency_ms: u32 = env_or("OMP_WEBRTC_LATENCY_MS", "40").parse()?;
    let sample_rate = 48_000u32;
    let channels = 2u32;

    let flow_id = omp_node_sdk::idgen::new_v4();
    let audio_flow_id = omp_node_sdk::idgen::new_v4();

    let (tx, mut rx) = tokio::sync::mpsc::unbounded_channel::<pipeline::Event>();
    // Vorschaubild auf eigenem Port (`previewUrl`), wie bei `omp-source`.
    let preview_broadcaster = Arc::new(omp_mediaio::preview::Broadcaster::new());
    let preview_heartbeat = Arc::new(std::sync::atomic::AtomicU64::new(0));
    let preview_port = omp_mediaio::preview::spawn("0.0.0.0:0", preview_broadcaster.clone(), preview_heartbeat.clone())?;
    let preview_url = format!("http://{host}:{preview_port}/preview");
    let gateway = pipeline::Gateway::new(
        pipeline::Config {
            domain,
            flow_id: flow_id.clone(),
            audio_flow_id: audio_flow_id.clone(),
            label: label.clone(),
            width,
            height,
            fps_num,
            fps_den,
            sample_rate,
            channels,
            latency_ms,
        },
        preview_broadcaster,
        tx,
    )?;
    let media_ready_gateway = gateway.clone();
    let heartbeat = gateway.heartbeat.clone();

    let tally_state = tally::TallyState::new(&env_or("OMP_TALLY_SOURCES", ""));
    let tally_nats = nats_url.clone();
    let tally_registry = registry_url.clone();
    let monitor = Arc::new(omp_node_sdk::Monitor::new(omp_node_sdk::MonitorKind::Sender));
    monitor.activate();
    let invites = invite_store("camera");
    let active_token: Arc<Mutex<Option<String>>> = Arc::default();
    spawn_camera_monitor_tick(monitor.clone(), gateway.clone(), invites.clone(), active_token.clone());
    let store: Arc<dyn ParamStore> = Arc::new(CameraStore {
        preview_url,
        monitor,
        tally: tally_state.clone(),
        flow_id: flow_id.clone(),
        audio_flow_id: audio_flow_id.clone(),
        gateway: gateway.clone(),
        invites,
        active_token,
        // Remote-Nutzer sollen Auflösung/Bildrate schon passend zum
        // Gateway-Betrieb vorgewählt vorfinden (Nutzerwunsch 2026-10-05).
        camera_page: CAMERA_PAGE
            .replace(
                "/*OMP_DEFAULTS*/null",
                &serde_json::json!({
                    "w": width,
                    "h": height,
                    "fps": (fps_num as f64 / fps_den.max(1) as f64).round() as u32,
                })
                .to_string(),
            )
            .into_bytes(),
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
                        id: Some(flow_id),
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
                        sample_rate_numerator: sample_rate,
                        channel_count: channels,
                        media_type: "audio/float32".to_string(),
                        bit_depth: 32,
                        source_id: None,
                    }),
                    ..Default::default()
                },
            ],
            receivers: vec![],
            instance_id,
            // Wie omp-2110-gateway-Ingest: "bereit" erst, wenn echte
            // Medien geflossen sind (Handy verbunden), nicht schon beim Start.
            media_ready: omp_node_sdk::MediaReadySource::Probe(Arc::new(move || {
                media_ready_gateway.media_ready()
            })),
        },
        store,
    )
    .await?;
    handle.register_worker("pipeline", heartbeat);
    tally_state.set_node_id(&handle.node_id);
    tokio::spawn(tally::run(tally_state, tally_nats, tally_registry));

    let events = async {
        while let Some(event) = rx.recv().await {
            match event {
                pipeline::Event::Error(message) => {
                    // Fehlercode [OMP-nnnn] voranstellen, wenn die Meldung einem Katalogeintrag entspricht (Kap. 72.8)
                    let message = omp_node_sdk::errcode::tag(&message);
                    eprintln!("omp-webrtc-gateway: pipeline error: {message}");
                    handle.publish_alert(message).await;
                }
            }
        }
    };
    tokio::select! {
        _ = tokio::signal::ctrl_c() => eprintln!("omp-webrtc-gateway: shutdown requested"),
        _ = events => eprintln!("omp-webrtc-gateway: pipeline event channel closed"),
    }
    Ok(())
}

// ---------------------------------------------------------------------
// Monitor-Richtung (MXL → Handy, WHEP), Nachtrag 243
// ---------------------------------------------------------------------

/// IS-05-Quellwahl für den Video-Receiver (Muster `omp-2110-gateway`
/// `OutputControl`, hier ohne Pipeline-Neuaufbau: die dauerhafte
/// Monitor-Pipeline tauscht nur die Quelle aus).
// Root-Cause-Fund Bugliste 2026-09-25 #3 (gleiches Muster wie
// `omp-viewer::pipeline::run`): `connect_video`/`connect_audio` schlagen
// fehl, wenn der `flow_id`-MXL-Flow der Quelle im Moment des IS-05-
// `apply()` noch nicht existiert (Kamera/Player erzeugt, aber noch nichts
// aufgenommen/geladen) — bisher OHNE Retry, nur `eprintln!` und
// dauerhaft leeres `connected`. Anders als bei `omp-viewer` gibt es hier
// keinen bestehenden Kommando-Loop mit periodischem Tick, an den sich
// ein Retry anhängen ließe (`apply()` ist ein synchroner, einmaliger
// Trait-Aufruf) — `pending` merkt sich stattdessen die zuletzt
// gewünschte, noch nicht erfolgreich verbundene `flow_id`, ein neuer,
// dedizierter Tokio-Interval-Task (`spawn_video_reconnect_task`/
// `spawn_audio_reconnect_task`, s. `main()`) versucht sie alle 500ms
// erneut, bis sie entweder verbindet oder durch ein neues `apply()`
// ersetzt/gelöscht wird.
struct VideoControl {
    registry: RegistryClient,
    monitor: Arc<monitor::Monitor>,
    connected: Arc<Mutex<String>>,
    pending: Arc<Mutex<Option<String>>>,
}

impl ReceiverControl for VideoControl {
    fn apply(&self, resource: &ReceiverResource) {
        match (&resource.sender_id, resource.master_enable) {
            (Some(sender_id), true) => match self.registry.get_sender(sender_id) {
                Ok(sender) => match sender.flow_id {
                    Some(flow_id) => match self.monitor.connect_video(&flow_id) {
                        Ok(()) => {
                            *self.connected.lock().expect("lock poisoned") = flow_id;
                            *self.pending.lock().expect("lock poisoned") = None;
                        }
                        Err(e) => {
                            eprintln!("omp-webrtc-gateway: connect video {flow_id} failed: {e}");
                            *self.pending.lock().expect("lock poisoned") = Some(flow_id);
                        }
                    },
                    None => eprintln!("omp-webrtc-gateway: sender {sender_id} has no flow_id"),
                },
                Err(e) => eprintln!("omp-webrtc-gateway: resolve sender {sender_id} failed: {e}"),
            },
            _ => {
                self.connected.lock().expect("lock poisoned").clear();
                *self.pending.lock().expect("lock poisoned") = None;
                self.monitor.disconnect_video();
            }
        }
    }
}

/// Audio-Pendant zu [`VideoControl`].
struct AudioControl {
    registry: RegistryClient,
    monitor: Arc<monitor::Monitor>,
    connected: Arc<Mutex<String>>,
    pending: Arc<Mutex<Option<String>>>,
}

impl ReceiverControl for AudioControl {
    fn apply(&self, resource: &ReceiverResource) {
        match (&resource.sender_id, resource.master_enable) {
            (Some(sender_id), true) => match self.registry.get_sender(sender_id) {
                Ok(sender) => match sender.flow_id {
                    Some(flow_id) => match self.monitor.connect_audio(&flow_id) {
                        Ok(()) => {
                            *self.connected.lock().expect("lock poisoned") = flow_id;
                            *self.pending.lock().expect("lock poisoned") = None;
                        }
                        Err(e) => {
                            eprintln!("omp-webrtc-gateway: connect audio {flow_id} failed: {e}");
                            *self.pending.lock().expect("lock poisoned") = Some(flow_id);
                        }
                    },
                    None => {
                        eprintln!("omp-webrtc-gateway: audio sender {sender_id} has no flow_id")
                    }
                },
                Err(e) => {
                    eprintln!("omp-webrtc-gateway: resolve audio sender {sender_id} failed: {e}")
                }
            },
            _ => {
                self.connected.lock().expect("lock poisoned").clear();
                *self.pending.lock().expect("lock poisoned") = None;
                self.monitor.disconnect_audio();
            }
        }
    }
}

/// Retry-Task zu `VideoControl`/`AudioControl`s `pending`-Feld (s. dortige
/// Doku): versucht alle 500ms erneut, sobald ein `apply()` fehlgeschlagen
/// ist — bricht selbst NICHT ab, `pending` wird durch das nächste
/// erfolgreiche/abgebrochene `apply()` ohnehin ersetzt/gelöscht.
fn spawn_video_reconnect_task(monitor: Arc<monitor::Monitor>, connected: Arc<Mutex<String>>, pending: Arc<Mutex<Option<String>>>) {
    tokio::spawn(async move {
        let mut ticker = tokio::time::interval(Duration::from_millis(500));
        loop {
            ticker.tick().await;
            let flow_id = pending.lock().expect("lock poisoned").clone();
            if let Some(flow_id) = flow_id
                && monitor.connect_video(&flow_id).is_ok()
            {
                *connected.lock().expect("lock poisoned") = flow_id;
                *pending.lock().expect("lock poisoned") = None;
            }
        }
    });
}

/// Audio-Pendant zu [`spawn_video_reconnect_task`].
fn spawn_audio_reconnect_task(monitor: Arc<monitor::Monitor>, connected: Arc<Mutex<String>>, pending: Arc<Mutex<Option<String>>>) {
    tokio::spawn(async move {
        let mut ticker = tokio::time::interval(Duration::from_millis(500));
        loop {
            ticker.tick().await;
            let flow_id = pending.lock().expect("lock poisoned").clone();
            if let Some(flow_id) = flow_id
                && monitor.connect_audio(&flow_id).is_ok()
            {
                *connected.lock().expect("lock poisoned") = flow_id;
                *pending.lock().expect("lock poisoned") = None;
            }
        }
    });
}

struct MonitorStore {
    monitor: Arc<monitor::Monitor>,
    video_connection: Arc<ReceiverConnection<VideoControl>>,
    audio_connection: Arc<ReceiverConnection<AudioControl>>,
    connected_video: Arc<Mutex<String>>,
    connected_audio: Arc<Mutex<String>>,
    invites: Arc<invite::InviteStore>,
    /// Ort der letzten 201-Antwort (`/whep/<id>`) für den `Location`-Header (`extra_route_ext` liest ihn direkt danach).
    last_location: Mutex<Option<String>>,
    /// AMWA BCP-008-01 (Receiver-Status), s. `spawn_monitor_direction_tick`.
    bcp: Arc<omp_node_sdk::Monitor>,
}

/// BCP-008-Tick der Monitor-Richtung (1 s): `connectionStatus` = ist eine Quelle (MXL-Flow) verbunden; `streamStatus` =
/// Handy-Sitzung steht UND es sind Bilder von der Quelle angekommen. Der Signalweg zeigt daraus „Handy-Monitor ohne Bild“.
fn spawn_monitor_direction_tick(
    bcp: Arc<omp_node_sdk::Monitor>,
    monitor: Arc<monitor::Monitor>,
    connected_video: Arc<Mutex<String>>,
    invites: Arc<invite::InviteStore>,
) {
    tokio::spawn(async move {
        let mut ticker = tokio::time::interval(Duration::from_secs(1));
        loop {
            ticker.tick().await;
            monitor.reap(|token| invites.is_valid(token));
            let delay = bcp.status_reporting_delay();
            let ok = omp_node_sdk::HealthLevel::Healthy;
            let bad = omp_node_sdk::HealthLevel::Unhealthy;
            let source = !connected_video.lock().expect("lock poisoned").is_empty();
            let session = monitor.connection_state() == "connected";
            let flowing = monitor.media_ready();
            bcp.activity.observe(if source { ok } else { bad }, delay, Some("keine Quelle am Handy-Monitor verbunden"));
            bcp.content.observe(
                if session && flowing { ok } else { bad },
                delay,
                Some(if !session { "Handy nicht verbunden, das Retourbild geht nirgends hin" } else { "Handy verbunden, aber von der Quelle kommen keine Bilder" }),
            );
        }
    });
}

impl ParamStore for MonitorStore {
    fn descriptor(&self) -> Descriptor {
        let ro = |name: &str, kind: ParamType| ParamSpec {
            name: name.to_string(),
            kind,
            unit: None,
            range: None,
            readonly: true,
        };
        let mut parameters = vec![
                ro("direction", ParamType::String),
                ro("whepEndpoint", ParamType::String),
                ro("openAccess", ParamType::Boolean),
                ro("connectionState", ParamType::String),
                ro("sessionActive", ParamType::Boolean),
                ro("viewers", ParamType::Number),
                ro("videoFlowId", ParamType::String),
                ro("audioFlowId", ParamType::String),
                ro("videoFlowing", ParamType::Boolean),
                ro("audioFlowing", ParamType::Boolean),
                ro("bitrateKbps", ParamType::Number),
                ro("syncGate", ParamType::String),
        ];
        parameters.extend(self.bcp.param_specs("monitor"));
        Descriptor { latency: None, parameters, methods: self.bcp.method_specs("monitor") }
    }

    fn get(&self, name: &str) -> Option<Value> {
        match name {
            "direction" => Some(serde_json::json!("monitor")),
            "whepEndpoint" => Some(serde_json::json!("/whep")),
            "openAccess" => Some(serde_json::json!(self.invites.is_open())),
            "connectionState" => Some(serde_json::json!(self.monitor.connection_state())),
            "sessionActive" => Some(serde_json::json!(
                self.monitor.connection_state() == "connected"
            )),
            "viewers" => Some(serde_json::json!(self.monitor.viewer_count())),
            "videoFlowId" => Some(serde_json::json!(
                *self.connected_video.lock().expect("lock poisoned")
            )),
            "audioFlowId" => Some(serde_json::json!(
                *self.connected_audio.lock().expect("lock poisoned")
            )),
            "videoFlowing" => Some(serde_json::json!(self.monitor.media_ready())),
            "audioFlowing" => Some(serde_json::json!(self.monitor.audio_flowed())),
            "bitrateKbps" => Some(serde_json::json!(self.monitor.bitrate_kbps())),
            "syncGate" => Some(serde_json::json!(self.monitor.sync_gate())),
            _ => self.bcp.get("monitor", name, None, Vec::new),
        }
    }

    fn set(&self, name: &str, _value: Value) -> Result<(), SetError> {
        match name {
            "direction" | "openAccess" | "whepEndpoint" | "connectionState" | "sessionActive" | "viewers" | "videoFlowId"
            | "audioFlowId" | "videoFlowing" | "audioFlowing" | "bitrateKbps" | "syncGate" => {
                Err(SetError::ReadOnly)
            }
            _ => match self.bcp.set("monitor", name, &_value) {
                Some(true) => Ok(()),
                _ => Err(SetError::Unknown),
            },
        }
    }

    fn invoke(
        &self,
        name: &str,
        _args: &serde_json::Map<String, Value>,
    ) -> Result<(), InvokeError> {
        if self.bcp.invoke("monitor", name) { Ok(()) } else { Err(InvokeError::Unknown) }
    }

    fn extra_route_ext(&self, req: &RouteRequest<'_>) -> Option<(RawResponse, Vec<(String, String)>)> {
        let (resp, mut extra) = ws_route(req, "/whep", |m, p, b| self.extra_route(m, p, b))?;
        if !extra.is_empty()
            && let Some(loc) = self.last_location.lock().expect("lock poisoned").take()
        {
            extra = vec![("Location".to_string(), loc)];
        }
        Some((resp, extra))
    }

    fn extra_route(&self, method: &str, path: &str, body: &[u8]) -> Option<RawResponse> {
        let text = |status: u16, body: String| RawResponse {
            status,
            content_type: "text/plain",
            body: body.into_bytes(),
        };
        // s. CameraStore::extra_route-Kommentar: `path` trägt einen
        // eventuellen Query-String mit, für den Routenvergleich hier
        // ausgeblendet.
        let bare_path = path.split('?').next().unwrap_or(path);
        let page = match (method, bare_path) {
            ("GET", "/" | "/monitor.html") => Some(RawResponse {
                status: 200,
                content_type: "text/html; charset=utf-8",
                body: with_access(MONITOR_PAGE, self.invites.is_open()).into_bytes(),
            }),
            ("GET", "/clock") => Some(RawResponse {
                status: 200,
                content_type: "application/json",
                body: serde_json::json!({"ms": pipeline::server_epoch_ms()})
                    .to_string()
                    .into_bytes(),
            }),
            // Verzögerungsanteile bis hinter den Encoder; reine Zahlen, daher wie `/clock` ohne Einladung.
            ("GET", "/latency") => {
                let (input, encode) = self.monitor.stage_latency();
                Some(RawResponse {
                    status: 200,
                    content_type: "application/json",
                    body: serde_json::json!({"inputMs": input, "encodeMs": encode}).to_string().into_bytes(),
                })
            }
            (_, p) if (p == "/whep" || p.starts_with("/whep/")) && !self.invites.is_valid(invite::token_from_query(path)) => {
                // Einladungspflicht (Nutzerwunsch 2026-09-23, "security!")
                // — s. invite.rs-Moduldoku.
                Some(text(401, "missing or invalid invite token".to_string()))
            }
            ("POST", "/whep") => Some(match std::str::from_utf8(body) {
                Err(_) => text(400, "offer is not UTF-8".to_string()),
                Ok(offer) => match self.monitor.whep_offer(offer, invite::token_from_query(path)) {
                    Ok((id, answer)) => {
                        *self.last_location.lock().expect("lock poisoned") = Some(format!("/whep/{id}"));
                        RawResponse {
                            status: 201,
                            content_type: "application/sdp",
                            body: answer.into_bytes(),
                        }
                    }
                    Err(e) if e.starts_with("busy") => text(503, e),
                    Err(e) => {
                        eprintln!("omp-webrtc-gateway: WHEP offer failed: {e}");
                        text(500, e)
                    }
                },
            }),
            // Eine Sitzung beenden (Location der 201-Antwort).
            ("DELETE", p) if p.starts_with("/whep/") => Some(match p["/whep/".len()..].parse::<u64>() {
                Ok(id) if self.monitor.teardown_id(id, invite::token_from_query(path)) => text(200, "ok".to_string()),
                _ => text(404, "unknown session".to_string()),
            }),
            ("GET", "/whep/ice") if self.invites.is_valid(invite::token_from_query(path)) => Some(RawResponse {
                status: 200,
                content_type: "application/json",
                body: omp_node_sdk::turn::ice_servers("viewer").to_string().into_bytes(),
            }),
            // Zeitstempel zum Einmessen: nur mit gültiger Einladung (der Guard oben gilt für alle /whep/…-Pfade).
            ("GET", "/whep/strip") => Some(RawResponse {
                status: 200,
                content_type: "application/json",
                body: serde_json::json!({"fromGateway": self.monitor.show_strip()}).to_string().into_bytes(),
            }),
            // Ohne Sitzungsnummer (ältere Zuschauerseite): alle Sitzungen dieser Einladung.
            ("DELETE", "/whep") => {
                self.monitor.teardown_token(invite::token_from_query(path));
                Some(text(200, "ok".to_string()))
            }
            _ => invite::route(&self.invites, method, path, body, |token, also_disconnect| {
                if also_disconnect {
                    self.monitor.teardown_token(token);
                }
            })
            .or_else(|| uibundle::route(method, bare_path)),
        };
        if page.is_some() {
            return page;
        }
        let to_raw = |(status, content_type, body)| RawResponse {
            status,
            content_type,
            body,
        };
        root_discovery(method, path)
            .or_else(|| {
                list_ids(
                    method,
                    path,
                    "receivers",
                    &[self.video_connection.id(), self.audio_connection.id()],
                )
            })
            .or_else(|| bulk_discovery(method, path))
            .or_else(|| {
                bulk_patch(method, path, "receivers", body, |id, params| {
                    if self.video_connection.id() == id {
                        Some(self.video_connection.patch_staged(params).0)
                    } else if self.audio_connection.id() == id {
                        Some(self.audio_connection.patch_staged(params).0)
                    } else {
                        None
                    }
                })
            })
            .or_else(|| bulk_patch(method, path, "senders", body, |_, _| None))
            .or_else(|| self.video_connection.handle(method, path, body))
            .or_else(|| self.audio_connection.handle(method, path, body))
            .map(to_raw)
    }

    /// Zuschauerseite und /whep: Einladungs-Token statt Node-API-Token (s. CameraStore::public_route).
    fn public_route(&self, method: &str, path: &str) -> bool {
        let bare = path.split('?').next().unwrap_or(path);
        matches!((method, bare), ("GET", "/" | "/monitor.html" | "/clock" | "/latency" | "/health") | (_, "/whep"))
            || bare.starts_with("/whep/")
    }

    fn extra_options(&self, path: &str) -> Option<Vec<&'static str>> {
        // s. CameraStore::extra_options-Kommentar.
        let path = path.split('?').next().unwrap_or(path);
        if path == "/whep" {
            return Some(vec!["POST", "DELETE"]);
        }
        if path == "/whep/ice" || path == "/whep/strip" {
            return Some(vec!["GET"]);
        }
        if path.starts_with("/whep/") {
            return Some(vec!["DELETE"]);
        }
        self.video_connection
            .cors_methods(path)
            .or_else(|| self.audio_connection.cors_methods(path))
            .or_else(|| bulk_cors_methods(path, "senders"))
            .or_else(|| bulk_cors_methods(path, "receivers"))
    }
}

async fn run_monitor(common: Common) -> Result<(), Box<dyn std::error::Error + Send + Sync>> {
    let Common {
        label,
        host,
        port,
        registry_url,
        nats_url,
        domain,
        instance_id,
    } = common;
    // Ausgabeformat für den Zuschauer (Encoder-Größe): Workflow-Werte wie
    // bei der Kamera, sonst 1280x720@25 (Handy-Monitor, nicht Sendequalität).
    let width: u32 = env_or("OMP_WIDTH", "").parse().unwrap_or(1280);
    let height: u32 = env_or("OMP_HEIGHT", "").parse().unwrap_or(720);
    let fps_num: u32 = env_or("OMP_FRAMERATE_NUM", "").parse().unwrap_or(25);
    let fps_den: u32 = env_or("OMP_FRAMERATE_DEN", "").parse().unwrap_or(1);
    let bitrate_kbps: u32 = env_or("OMP_WEBRTC_BITRATE_KBPS", "4000").parse()?;

    let (tx, mut rx) = tokio::sync::mpsc::unbounded_channel::<pipeline::Event>();
    let monitor = monitor::Monitor::new(
        monitor::Config {
            domain,
            width,
            height,
            fps_num,
            fps_den,
            sample_rate: 48_000,
            channels: 2,
            bitrate_kbps,
        },
        tx,
    )?;
    let media_ready_monitor = monitor.clone();
    let heartbeat = monitor.heartbeat.clone();

    let registry = RegistryClient::new(registry_url.clone());
    let video_receiver_id = omp_node_sdk::idgen::new_v4();
    let audio_receiver_id = omp_node_sdk::idgen::new_v4();
    let connected_video = Arc::new(Mutex::new(String::new()));
    let connected_audio = Arc::new(Mutex::new(String::new()));
    let pending_video = Arc::new(Mutex::new(None));
    let pending_audio = Arc::new(Mutex::new(None));
    spawn_video_reconnect_task(monitor.clone(), connected_video.clone(), pending_video.clone());
    spawn_audio_reconnect_task(monitor.clone(), connected_audio.clone(), pending_audio.clone());
    let video_connection = Arc::new(ReceiverConnection::new(
        video_receiver_id.clone(),
        VideoControl {
            registry: registry.clone(),
            monitor: monitor.clone(),
            connected: connected_video.clone(),
            pending: pending_video,
        },
    ));
    let audio_connection = Arc::new(ReceiverConnection::new(
        audio_receiver_id.clone(),
        AudioControl {
            registry,
            monitor: monitor.clone(),
            connected: connected_audio.clone(),
            pending: pending_audio,
        },
    ));

    let bcp = Arc::new(omp_node_sdk::Monitor::new(omp_node_sdk::MonitorKind::Receiver));
    bcp.activate();
    let invites = invite_store("monitor");
    spawn_monitor_direction_tick(bcp.clone(), monitor.clone(), connected_video.clone(), invites.clone());
    let store: Arc<dyn ParamStore> = Arc::new(MonitorStore {
        bcp,
        monitor: monitor.clone(),
        video_connection,
        audio_connection,
        connected_video,
        connected_audio,
        invites: invites,
        last_location: Mutex::new(None),
    });

    let handle = omp_node_sdk::start(
        NodeConfig {
            label,
            host,
            port,
            registry_url,
            nats_url,
            senders: vec![],
            receivers: vec![
                ReceiverSpec {
                    id: Some(video_receiver_id),
                    transport: Some(TRANSPORT_MXL.to_string()),
                    media_types: Some(vec!["video/v210".to_string()]),
                    ..Default::default()
                },
                ReceiverSpec {
                    id: Some(audio_receiver_id),
                    transport: Some(TRANSPORT_MXL.to_string()),
                    media_types: Some(vec!["audio/float32".to_string()]),
                    label: Some("Audio".to_string()),
                    ..Default::default()
                },
            ],
            instance_id,
            media_ready: omp_node_sdk::MediaReadySource::Probe(Arc::new(move || {
                media_ready_monitor.media_ready()
            })),
        },
        store,
    )
    .await?;
    handle.register_worker("pipeline", heartbeat);

    let events = async {
        while let Some(event) = rx.recv().await {
            match event {
                pipeline::Event::Error(message) => {
                    // Fehlercode [OMP-nnnn] voranstellen, wenn die Meldung einem Katalogeintrag entspricht (Kap. 72.8)
                    let message = omp_node_sdk::errcode::tag(&message);
                    eprintln!("omp-webrtc-gateway: pipeline error: {message}");
                    handle.publish_alert(message).await;
                }
            }
        }
    };
    tokio::select! {
        _ = tokio::signal::ctrl_c() => eprintln!("omp-webrtc-gateway: shutdown requested"),
        _ = events => eprintln!("omp-webrtc-gateway: pipeline event channel closed"),
    }
    Ok(())
}

#[cfg(test)]
mod ws_route_tests {
    use super::*;

    fn req<'a>(method: &'a str, path: &'a str, headers: &'a [(String, String)]) -> RouteRequest<'a> {
        RouteRequest { method, path, headers, body: b"" }
    }

    #[test]
    fn health_is_answered_without_inner_route() {
        let (r, h) = ws_route(&req("GET", "/health", &[]), "/whip", |_, _, _| panic!("darf nicht aufgerufen werden")).unwrap();
        assert_eq!((r.status, r.body.as_slice()), (200, br#"{"ok":true}"#.as_slice()));
        assert!(h.is_empty());
    }

    #[test]
    fn bearer_reaches_inner_as_query_token_and_201_gets_location() {
        let headers = vec![("authorization".to_string(), "Bearer tok-1".to_string())];
        let seen = std::cell::RefCell::new(String::new());
        let (r, h) = ws_route(&req("POST", "/whip", &headers), "/whip", |_, p, _| {
            *seen.borrow_mut() = p.to_string();
            Some(RawResponse { status: 201, content_type: "application/sdp", body: Vec::new() })
        })
        .unwrap();
        assert_eq!(seen.borrow().as_str(), "/whip?token=tok-1");
        assert_eq!(r.status, 201);
        assert_eq!(h, vec![("Location".to_string(), "/whip".to_string())]);
    }

    #[test]
    fn no_location_on_errors_or_other_routes() {
        let (_, h) = ws_route(&req("POST", "/whip", &[]), "/whip", |_, _, _| Some(RawResponse { status: 401, content_type: "text/plain", body: Vec::new() })).unwrap();
        assert!(h.is_empty());
        let (_, h) = ws_route(&req("GET", "/clock", &[]), "/whip", |_, _, _| Some(RawResponse { status: 201, content_type: "text/plain", body: Vec::new() })).unwrap();
        assert!(h.is_empty());
        assert!(ws_route(&req("GET", "/nope", &[]), "/whip", |_, _, _| None).is_none());
    }
}
