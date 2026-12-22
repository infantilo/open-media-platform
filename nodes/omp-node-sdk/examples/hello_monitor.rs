//! Minimales Beispiel für `omp-node-sdk`: ein Node mit zwei Parametern
//! (`label`, `gain`) und einer Methode (`reset`) — bewusst identisch zum
//! Go-Mock-Node (`nodes/mock`), damit beide im Flow-Editor vergleichbar
//! sind. Verifikation von C1 (`UMSETZUNG.md`): startet, erscheint in
//! Registry + Flow-Editor, Parameter über das generische Panel änderbar.
//!
//! Mit `HELLO_RTP=1` hat der Node einen RTP-Empfänger (mit `HELLO_MONITOR=sender`: RTP-Sender) mit IS-05: Aktivieren/Deaktivieren steuert den Monitor. Es kommt kein
//! Strom an, der Stream-Status wird nach der Entprellzeit „ungesund“. Gebraucht für die AMWA-Suiten BCP-008-01/02, die
//! RTP-Ressourcen verlangen.
//!
//! Start: `cargo run --example hello_monitor`
//! Env (alle optional): `OMP_LABEL`, `OMP_HOST`, `OMP_PORT`,
//! `OMP_REGISTRY_URL`, `OMP_NATS_URL`.

use std::collections::HashMap;
use std::sync::{Arc, Mutex};

use omp_node_sdk::connection::{ReceiverConnection, ReceiverControl, ReceiverResource, SenderConnection, SenderControl, SenderResource, SenderSdp, list_ids};
use omp_node_sdk::{
    Descriptor, InvokeError, MethodSpec, NodeConfig, ParamSpec, ParamStore, ParamType, Range,
    SenderSpec, RawResponse, SetError,
};

const RTP_RECEIVER_ID: &str = "5a3f2c10-9b2e-4c1a-8f7d-0b6f3a1e2d4c";
const RTP_SENDER_ID: &str = "7c1e9a44-2d3b-4f6a-9c21-5e8d4b7a1f30";
const TRANSPORT_RTP: &str = "urn:x-nmos:transport:rtp";
use serde_json::Value;

struct HelloStore {
    values: Mutex<HashMap<String, Value>>,
    monitor: Arc<omp_node_sdk::Monitor>,
    rtp: Option<ReceiverConnection<RtpControl>>,
    rtp_tx: Option<SenderConnection<RtpControl, NoSdp>>,
}

/// IS-05-Aktivierung → Monitor (ohne Medienpfad).
struct RtpControl(Arc<omp_node_sdk::Monitor>);

impl SenderControl for RtpControl {
    fn apply(&self, r: &SenderResource) {
        if r.master_enable {
            self.0.activate();
        } else {
            self.0.deactivate();
        }
    }
}

struct NoSdp;
impl SenderSdp for NoSdp {
    fn sdp(&self, _r: &SenderResource) -> String {
        "v=0\r\no=- 0 0 IN IP4 127.0.0.1\r\ns=hello\r\nt=0 0\r\n".to_string()
    }
}

impl ReceiverControl for RtpControl {
    fn apply(&self, r: &ReceiverResource) {
        if r.master_enable {
            self.0.activate();
        } else {
            self.0.deactivate();
        }
    }
}

impl HelloStore {
    fn new(label: &str, monitor: Arc<omp_node_sdk::Monitor>) -> Self {
        let mut values = HashMap::new();
        values.insert("label".to_string(), Value::String(label.to_string()));
        values.insert("gain".to_string(), serde_json::json!(0.0));
        // HELLO_RTP: je nach Monitor-Art ein RTP-Empfänger bzw. -Sender; der Monitor beginnt dann inaktiv.
        let rtp_on = std::env::var("HELLO_RTP").is_ok();
        let tx = rtp_on && is_sender();
        let rtp = (rtp_on && !tx)
            .then(|| ReceiverConnection::new(RTP_RECEIVER_ID, RtpControl(monitor.clone())).with_transport(TRANSPORT_RTP));
        let rtp_tx = tx.then(|| SenderConnection::new(RTP_SENDER_ID, RtpControl(monitor.clone()), NoSdp).with_transport(TRANSPORT_RTP));
        if rtp_on {
            monitor.deactivate();
        } else {
            monitor.activate();
        }
        HelloStore {
            values: Mutex::new(values),
            monitor,
            rtp,
            rtp_tx,
        }
    }
}

impl ParamStore for HelloStore {
    fn descriptor(&self) -> Descriptor {
        let mut d = Descriptor {
            latency: None,
            parameters: vec![
                ParamSpec {
                    name: "label".to_string(),
                    kind: ParamType::String,
                    unit: None,
                    range: None,
                    readonly: false,
                },
                ParamSpec {
                    name: "gain".to_string(),
                    kind: ParamType::Number,
                    unit: Some("dB".to_string()),
                    range: Some(Range::Number {
                        min: -96.0,
                        max: 12.0,
                    }),
                    readonly: false,
                },
            ],
            methods: vec![MethodSpec {
                name: "reset".to_string(),
                args: vec![],
            }],
        };
        d.parameters.extend(self.monitor.param_specs("monitor"));
        d.methods.extend(self.monitor.method_specs("monitor"));
        d
    }

    fn get(&self, name: &str) -> Option<Value> {
        if name.starts_with("monitor.") {
            return self.monitor.get("monitor", name, None, Vec::new);
        }
        self.values
            .lock()
            .expect("lock poisoned")
            .get(name)
            .cloned()
    }

    fn set(&self, name: &str, value: Value) -> Result<(), SetError> {
        if name.starts_with("monitor.") {
            return match self.monitor.set("monitor", name, &value) { Some(true) => Ok(()), Some(false) => Err(SetError::Unknown), None => Err(SetError::ReadOnly) };
        }
        let mut values = self.values.lock().expect("lock poisoned");
        if !values.contains_key(name) {
            return Err(SetError::Unknown);
        }
        values.insert(name.to_string(), value);
        Ok(())
    }

    fn extra_route(&self, method: &str, path: &str, body: &[u8]) -> Option<RawResponse> {
        if self.rtp.is_none() && self.rtp_tx.is_none() {
            return None;
        }
        let rx: Vec<&str> = self.rtp.iter().map(|c| c.id()).collect();
        let tx: Vec<&str> = self.rtp_tx.iter().map(|c| c.id()).collect();
        list_ids(method, path, "receivers", &rx)
            .or_else(|| list_ids(method, path, "senders", &tx))
            .or_else(|| self.rtp.as_ref().and_then(|c| c.handle(method, path, body)))
            .or_else(|| self.rtp_tx.as_ref().and_then(|c| c.handle(method, path, body)))
            .map(|(status, content_type, body)| RawResponse { status, content_type, body })
    }

    fn invoke(
        &self,
        name: &str,
        _args: &serde_json::Map<String, Value>,
    ) -> Result<(), InvokeError> {
        if self.monitor.invoke("monitor", name) {
            return Ok(());
        }
        if name != "reset" {
            return Err(InvokeError::Unknown);
        }
        let mut values = self.values.lock().expect("lock poisoned");
        values.insert("gain".to_string(), serde_json::json!(0.0));
        Ok(())
    }
}

fn is_sender() -> bool {
    std::env::var("HELLO_MONITOR").as_deref() == Ok("sender")
}

fn env_or(key: &str, fallback: &str) -> String {
    std::env::var(key).unwrap_or_else(|_| fallback.to_string())
}

#[tokio::main(flavor = "current_thread")]
async fn main() -> Result<(), Box<dyn std::error::Error + Send + Sync>> {
    let label = env_or("OMP_LABEL", "Hello Node");
    let host = env_or("OMP_HOST", "127.0.0.1");
    let port: u16 = env_or("OMP_PORT", "9101").parse()?;
    let registry_url = env_or("OMP_REGISTRY_URL", "http://127.0.0.1:8010");
    let nats_url = env_or("OMP_NATS_URL", "nats://localhost:4222");

    let kind = if is_sender() { omp_node_sdk::MonitorKind::Sender } else { omp_node_sdk::MonitorKind::Receiver };
    let monitor = Arc::new(omp_node_sdk::Monitor::new(kind));
    let store: Arc<dyn ParamStore> = Arc::new(HelloStore::new(&label, monitor.clone()));

    let rtp = std::env::var("HELLO_RTP").is_ok();
    let sender = if rtp && is_sender() {
        SenderSpec { id: Some(RTP_SENDER_ID.to_string()), transport: Some(TRANSPORT_RTP.to_string()), ..Default::default() }
    } else {
        SenderSpec::default()
    };
    let receiver = if rtp && !is_sender() {
        omp_node_sdk::ReceiverSpec {
            id: Some(RTP_RECEIVER_ID.to_string()),
            transport: Some(TRANSPORT_RTP.to_string()),
            media_types: Some(vec!["video/raw".to_string()]),
            ..Default::default()
        }
    } else {
        omp_node_sdk::ReceiverSpec::default()
    };
    let handle = omp_node_sdk::start(
        NodeConfig {
            label,
            host,
            port,
            registry_url,
            nats_url,
            senders: vec![sender],
            receivers: vec![receiver],
            instance_id: std::env::var("OMP_INSTANCE_ID").ok(),
            // hello_node hat keine echte Pipeline, nur Beispiel-Parameter
            // (ARCHITECTURE.md §5 Punkt 6, UMSETZUNG.md D5-prep).
            media_ready: omp_node_sdk::MediaReadySource::NotApplicable,
        },
        store,
    )
    .await?;
    if rtp {
        handle
            .add_device_control(serde_json::json!({
                "type": "urn:x-nmos:control:sr-ctrl/v1.1",
                "href": format!("http://{}:{}/x-nmos/connection/v1.1/", env_or("OMP_HOST", "127.0.0.1"), handle.port),
            }))
            .await?;
    }
    // Ohne Medienpfad bleibt ein aktiver RTP-Empfänger ohne Strom: nach der Entprellzeit „ungesund“.
    let mut ticker = tokio::time::interval(std::time::Duration::from_millis(500));
    loop {
        // Der SDK-Signalhandler wandelt SIGTERM in SIGINT um; ohne dieses Warten bliebe der Prozess stehen.
        tokio::select! {
            _ = tokio::signal::ctrl_c() => break,
            _ = ticker.tick() => {}
        }
        if rtp && monitor.overall() != omp_node_sdk::HealthLevel::Neutral {
            let delay = monitor.status_reporting_delay();
            monitor.content.observe(omp_node_sdk::HealthLevel::Unhealthy, delay, Some("no stream"));
        }
    }
    Ok(())
}
