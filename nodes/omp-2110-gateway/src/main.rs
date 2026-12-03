//! `omp-2110-gateway` (Kapitel 19 Teil 1, `docs/END-GOAL-FEATURES.md`
//! §19.3a Punkt 4/§19.4): bidirektionale Brücke zwischen SMPTE-2110-
//! Multicast (LAN, Fremdgeräte) und dem OMP-internen MXL-Fabric.
//! Gerichtet je Instanz (`OMP_2110_GATEWAY_DIRECTION=ingest|output`,
//! gleiches Muster wie `omp-srt-gateway`s `OMP_SRT_GATEWAY_DIRECTION`),
//! **anders als `omp-srt-gateway` aber mit MXL-Bezug auf einer Seite**
//! (Details: `pipeline.rs`-Moduldoku).
//!
//! - **Ingest** fix per Env-Var(s) konfiguriert, kein Live-Parameter —
//!   gleiche "einmal konfiguriert, dauerhaft aktiv"-Philosophie wie
//!   `omp-srt-gateway` (dortige Moduldoku). Zwei Konfigurationswege
//!   (§19.3a Punkt 4: "SDP-Annahme... statt aus Einzel-Env-Vars" — als
//!   Alternative, nicht als Ersatz umgesetzt): `OMP_2110_GATEWAY_SDP`/
//!   `_SDP_FILE` (echtes SDP, `sdp.rs` parst Adresse/Port/Breite/Höhe/
//!   Framerate) hat Vorrang vor den einzelnen `OMP_2110_GATEWAY_*`-Vars.
//! - **Output** wählt die MXL-Quelle dynamisch per echtem IS-05-
//!   Receiver-PATCH (Flow-Editor drag&drop, gleiches Muster wie
//!   `omp-viewer`), der 2110-Zielendpunkt bleibt fix (Env-Var) — anders
//!   als bei `omp-srt-gateway`s Downlink, wo *beide* Seiten fix sind.
//! - **Audio (D21, `UMSETZUNG.md`):** war bis dahin komplett out of
//!   scope ("Video-only... Audio-Ingest/-Output folgt bei konkretem
//!   Bedarf", Nachtrag 46) — jetzt ergänzt, weil AMWA IS-08 einen
//!   Audio-Signalweg braucht, um Kanäle darauf umzuroutern (s.
//!   `pipeline.rs`-Moduldoku für die genaue Kopplung Video/Audio je
//!   Richtung). Konfiguration exakt nach demselben Zwei-Wege-Muster wie
//!   Video (`OMP_2110_GATEWAY_AUDIO_SDP`/`_AUDIO_SDP_FILE` vor den
//!   einzelnen `OMP_2110_GATEWAY_AUDIO_*`-Vars), bewusst OHNE SAP
//!   (anders als `omp-aes67-gateway` — reines ST2110, keine 
//!   AES67-Discovery-Erwartung).

mod pipeline;
mod redundancy;
mod ptpmon;
mod sdp;

use std::collections::BTreeMap;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use omp_node_sdk::channelmapping::{
    Channel, ChannelMapApply, ChannelMapping, InputSpec, MapEntry, OutputSpec, CONTROL_TYPE as CM_CONTROL_TYPE,
};
use omp_node_sdk::connection::{
    bulk_cors_methods, bulk_discovery, bulk_patch, list_ids, root_discovery, ReceiverConnection,
    ReceiverControl, ReceiverResource,
};
use omp_node_sdk::is04::{RegistryClient, TRANSPORT_MXL};
use omp_node_sdk::node::FlowSpec;
use omp_node_sdk::{
    Descriptor, InvokeError, NodeConfig, ParamSpec, ParamStore, ParamType, ReceiverSpec, SenderSpec, SetError,
};
use pipeline::{AudioOutputConfig, IngestConfig, OutputConfig};
use serde_json::Value;

/// Generische Kanal-Labels für IS-08-Inputs/Outputs — s.
/// `omp-aes67-gateway::main::generic_channels`-Doku (bewusst dupliziert).
fn generic_channels(count: i32) -> Vec<Channel> {
    (1..=count.max(1)).map(|n| Channel { label: format!("Channel {n}") }).collect()
}

/// NMOS IS-08 (D21) — steuert `audiomixmatrix` in der Ingest-Pipeline
/// (2110 → MXL) live neu.
struct IngestMatrixApply(Arc<pipeline::IngestHandle>);
impl ChannelMapApply for IngestMatrixApply {
    fn apply(&self, _output_id: &str, map: &BTreeMap<u32, MapEntry>) {
        self.0.set_channel_map(map);
    }
}

/// S. `IngestMatrixApply`-Doku — Audio-Output-Pipeline-Pendant (MXL →
/// 2110).
struct AudioOutputMatrixApply(pipeline::AudioOutputPipelineHandle);
impl ChannelMapApply for AudioOutputMatrixApply {
    fn apply(&self, _output_id: &str, map: &BTreeMap<u32, MapEntry>) {
        self.0.set_channel_map(map.clone());
    }
}

#[derive(Clone, Copy, PartialEq, Eq)]
enum Direction {
    Ingest,
    Output,
}

fn env_or(key: &str, fallback: &str) -> String {
    std::env::var(key).unwrap_or_else(|_| fallback.to_string())
}

/// `224.0.0.0`–`239.255.255.255` (IPv4-Multicast-Bereich, RFC 5771) —
/// entscheidet, ob eine aus einem SDP gelesene `c=`-Adresse als
/// `multicast_group` an `St2110VideoInput` weitergereicht werden muss
/// (s. dortige Doku) oder eine reine Unicast-Zieladresse ist, die für
/// den Empfänger-eigenen Listen-Socket ohne Bedeutung ist.
fn is_multicast(host: &str) -> bool {
    host.split('.')
        .next()
        .and_then(|first| first.parse::<u8>().ok())
        .is_some_and(|first| (224..=239).contains(&first))
}

struct IngestStore {
    /// PTP-Angaben, Grandmaster und Alarme (Kapitel 115.8).
    ptp: Arc<ptpmon::PtpMon>,
    flow_id: String,
    listen_port: u16,
    multicast_group: Option<String>,
    ptp_domain: Option<u32>,
    pipeline: Arc<pipeline::IngestHandle>,
    /// AMWA BCP-008-01 (NMOS Receiver Status Monitoring, `docs/
    /// decisions.md` BCP-008-Nachtrag 2026-09-11) — Ingest empfängt
    /// echten 2110-Traffic aus dem Netzwerk, ist also der "Receiver"
    /// dieses Gateways (die MXL-Weiterleitung ist nur die interne
    /// Konsequenz, nicht die überwachte Seite). Immer aktiv (kein
    /// Enable/Disable-Konzept, s. Moduldoku), `monitor.activate()`
    /// direkt nach dem erfolgreichen Pipeline-Start. Deckt seit D21
    /// BEIDE Essenzen ab (s. `spawn_ingest_monitor_tick`) — ein
    /// eigener zweiter Monitor pro Essenz wäre spec-genauer (BCP-008
    /// ist pro NMOS-Ressource gedacht), aber `omp-capture-card` (D18)
    /// etabliert bereits das "ein Monitor pro Richtung"-Muster für
    /// genau diesen Fall, hier bewusst konsistent übernommen.
    monitor: Arc<omp_node_sdk::Monitor>,
    /// D21: Audio-Ingest-Parameter fürs Descriptor (Video hat keine
    /// eigenen — `flowId`/`listenEndpoint` blieben absichtlich Video-
    /// exklusiv benannt, s. u.).
    audio_flow_id: String,
    audio_listen_port: u16,
    audio_multicast_group: Option<String>,
    audio_channels: i32,
    /// AMWA IS-08 (D21).
    channel_mapping: Arc<ChannelMapping<IngestMatrixApply>>,
    /// ST 2022-7 je Weg (Kapitel 115).
    redundancy: Arc<redundancy::Redundancy>,
    /// Eigener BCP-008-Monitor für Audio, wenn `OMP_2110_GATEWAY_MONITOR_GROUPS=video,audio` (115.3b); sonst zählt Audio
    /// in `monitor` mit.
    audio_monitor: Option<Arc<omp_node_sdk::Monitor>>,
}

/// `video+audio` (Standard): ein gemeinsamer Monitor. `video,audio`: je einer. `true` = getrennt.
fn separate_monitors(value: Option<&str>) -> Result<bool, String> {
    match value.map(str::trim).filter(|v| !v.is_empty()) {
        None | Some("video+audio") => Ok(false),
        Some("video,audio") => Ok(true),
        Some(v) => Err(format!("OMP_2110_GATEWAY_MONITOR_GROUPS={v}: möglich sind video+audio oder video,audio")),
    }
}

impl IngestStore {
    /// Einträge für `GetLostPacketCounters` der gewünschten Essenzen.
    fn lost_counters(&self, video: bool, audio: bool) -> Vec<(String, String, i64)> {
        let entry = |name: &str, text: &str, value: u64| (name.to_string(), text.to_string(), value as i64);
        let mut out = Vec::new();
        if video {
            let (lost, late) = self.pipeline.jitterbuffer_stats();
            out.push(entry("num-lost", "RTP-Pakete (Video), laut rtpjitterbuffer verloren", lost));
            out.push(entry("num-late", "RTP-Pakete (Video), laut rtpjitterbuffer zu spät angekommen", late));
        }
        if audio {
            let (lost, late) = self.pipeline.audio_jitterbuffer_stats();
            out.push(entry("audio-num-lost", "RTP-Pakete (Audio), laut rtpjitterbuffer verloren", lost));
            out.push(entry("audio-num-late", "RTP-Pakete (Audio), laut rtpjitterbuffer zu spät angekommen", late));
        }
        out.extend(self.redundancy.lost_counters().into_iter().filter(|(n, ..)| if n.starts_with("audio-") { audio } else { video }));
        out
    }
}

impl ParamStore for IngestStore {
    fn descriptor(&self) -> Descriptor {
        let mut parameters = vec![
            ParamSpec {
                name: "direction".to_string(),
                kind: ParamType::String,
                unit: None,
                range: None,
                readonly: true,
            },
            ParamSpec {
                name: "flowId".to_string(),
                kind: ParamType::String,
                unit: None,
                range: None,
                readonly: true,
            },
            ParamSpec {
                name: "listenEndpoint".to_string(),
                kind: ParamType::String,
                unit: None,
                range: None,
                readonly: true,
            },
            ParamSpec {
                name: "audioFlowId".to_string(),
                kind: ParamType::String,
                unit: None,
                range: None,
                readonly: true,
            },
            ParamSpec {
                name: "audioListenEndpoint".to_string(),
                kind: ParamType::String,
                unit: None,
                range: None,
                readonly: true,
            },
            ParamSpec {
                name: "audioChannels".to_string(),
                kind: ParamType::Number,
                unit: None,
                range: None,
                readonly: true,
            },
            ParamSpec {
                name: "ptpSynced".to_string(),
                kind: ParamType::Boolean,
                unit: None,
                range: None,
                readonly: true,
            },
            // 106.8: Etiketten aus RTP-Zeitstempeln statt aus der Ankunft.
            ParamSpec { name: "ingest.labelSource".to_string(), kind: ParamType::String, unit: None, range: None, readonly: false },
            ParamSpec { name: "ingest.labelClock".to_string(), kind: ParamType::String, unit: None, range: None, readonly: true },
            ParamSpec { name: "ingest.labelJumps".to_string(), kind: ParamType::Number, unit: None, range: None, readonly: true },
            ParamSpec { name: "ingest.labelFallbacks".to_string(), kind: ParamType::Number, unit: None, range: None, readonly: true },
            ParamSpec { name: "ingest.labelMessage".to_string(), kind: ParamType::String, unit: None, range: None, readonly: true },
        ];
        parameters.extend(self.redundancy.param_specs());
        parameters.extend(self.monitor.param_specs("monitor"));
        parameters.extend(self.ptp.param_specs());
        let mut methods = self.monitor.method_specs("monitor");
        if let Some(m) = &self.audio_monitor {
            parameters.extend(m.param_specs("audioMonitor"));
            methods.extend(m.method_specs("audioMonitor"));
        }
        Descriptor { latency: None, parameters, methods }
    }

    fn get(&self, name: &str) -> Option<Value> {
        if name.starts_with("ptp.") {
            return self.ptp.get(name);
        }
        if name.starts_with("redundancy.") {
            return self.redundancy.get(name);
        }
        match name {
            "direction" => Some(serde_json::json!("ingest")),
            "flowId" => Some(serde_json::json!(self.flow_id)),
            "listenEndpoint" => {
                let group = self.multicast_group.as_deref().unwrap_or("0.0.0.0");
                Some(serde_json::json!(format!("{group}:{}", self.listen_port)))
            }
            "audioFlowId" => Some(serde_json::json!(self.audio_flow_id)),
            "audioListenEndpoint" => {
                let group = self.audio_multicast_group.as_deref().unwrap_or("0.0.0.0");
                Some(serde_json::json!(format!("{group}:{}", self.audio_listen_port)))
            }
            "audioChannels" => Some(serde_json::json!(self.audio_channels)),
            "ingest.labelSource" => Some(serde_json::json!(if self.pipeline.video_labels.use_rtp.load(std::sync::atomic::Ordering::Relaxed) { "rtp" } else { "arrival" })),
            "ingest.labelClock" => Some(serde_json::json!(self.pipeline.label_clock)),
            "ingest.labelJumps" => Some(serde_json::json!(
                self.pipeline.video_labels.jumps.load(std::sync::atomic::Ordering::Relaxed) + self.pipeline.audio_labels.jumps.load(std::sync::atomic::Ordering::Relaxed)
            )),
            "ingest.labelFallbacks" => Some(serde_json::json!(
                self.pipeline.video_labels.fallbacks.load(std::sync::atomic::Ordering::Relaxed) + self.pipeline.audio_labels.fallbacks.load(std::sync::atomic::Ordering::Relaxed)
            )),
            "ingest.labelMessage" => Some(serde_json::json!(self.pipeline.video_labels.last_message())),
            // `null`, wenn keine PTP-Domain konfiguriert ist (kein
            // stillschweigendes `false` — "nicht aktiviert" und "aktiv,
            // aber noch nicht synchronisiert" sind unterschiedliche
            // Zustände).
            "ptpSynced" => match self.ptp_domain {
                Some(_) => Some(serde_json::json!(self.pipeline.ptp_synced().unwrap_or(false))),
                None => Some(Value::Null),
            },
            _ => match &self.audio_monitor {
                Some(audio) if name.starts_with("audioMonitor.") => audio.get("audioMonitor", name, None, || self.lost_counters(false, true)),
                separate => self.monitor.get("monitor", name, self.ptp.source_id().as_deref(), || self.lost_counters(true, separate.is_none())),
            },
        }
    }

    fn set(&self, name: &str, value: Value) -> Result<(), SetError> {
        if name.starts_with("redundancy.") {
            return if self.redundancy.set(name, &value) { Ok(()) } else { Err(SetError::Unknown) };
        }
        if name == "ingest.labelSource" {
            let on = match value.as_str() {
                Some("rtp") => true,
                Some("arrival") => false,
                _ => return Err(SetError::Unknown),
            };
            if on && self.pipeline.label_clock == "none" {
                eprintln!("omp-2110-gateway: ingest.labelSource=rtp braucht eine synchrone PTP-Uhr (OMP_PTP_DOMAIN)");
                return Err(SetError::Unknown);
            }
            self.pipeline.video_labels.use_rtp.store(on, std::sync::atomic::Ordering::Relaxed);
            self.pipeline.audio_labels.use_rtp.store(on, std::sync::atomic::Ordering::Relaxed);
            return Ok(());
        }
        if let Some(audio) = self.audio_monitor.as_ref().filter(|_| name.starts_with("audioMonitor.")) {
            return match audio.set("audioMonitor", name, &value) {
                Some(true) => Ok(()),
                Some(false) => Err(SetError::Unknown),
                None => Err(SetError::ReadOnly),
            };
        }
        match self.monitor.set("monitor", name, &value) {
            Some(true) => Ok(()),
            Some(false) => Err(SetError::Unknown),
            None => Err(SetError::ReadOnly),
        }
    }

    fn invoke(&self, name: &str, _args: &serde_json::Map<String, Value>) -> Result<(), InvokeError> {
        if self.monitor.invoke("monitor", name) || self.audio_monitor.as_ref().is_some_and(|m| m.invoke("audioMonitor", name)) {
            self.redundancy.reset_counters();
            Ok(())
        } else {
            Err(InvokeError::Unknown)
        }
    }

    fn extra_route(&self, method: &str, path: &str, body: &[u8]) -> Option<omp_node_sdk::RawResponse> {
        self.channel_mapping
            .handle(method, path, body)
            .map(|(status, content_type, body)| omp_node_sdk::RawResponse { status, content_type, body })
    }

    fn extra_options(&self, path: &str) -> Option<Vec<&'static str>> {
        self.channel_mapping.cors_methods(path)
    }
}

/// Sendeseite (ST 2022-7): nur das eingerichtete zweite Ziel. Ob es im Netz ankommt, sieht der Sender nicht.
fn targets(prefix: &str) -> Value {
    match pipeline::redundant_tx(prefix) {
        Ok(Some((host, port))) => serde_json::json!(format!("zweiter Weg: {host}:{port}")),
        Ok(None) => serde_json::json!("kein zweiter Weg"),
        Err(e) => serde_json::json!(e),
    }
}

/// Setzt IS-05-PATCHes (Quellwahl) auf die Output-Pipeline um — gleiches
/// Muster wie `omp-viewer::main::ViewerControl`, hier ohne UMD-Label
/// (der 2110-Ausgang trägt kein Textoverlay).
struct OutputControl {
    registry: RegistryClient,
    pipeline: pipeline::OutputPipelineHandle,
    connected_flow_id: Arc<Mutex<String>>,
    /// S. `OutputStore::monitor`-Doku — `activate()`/`deactivate()` bei
    /// jedem echten Connect/Disconnect (IS-05-PATCH), nicht nur beim
    /// Pipeline-Rebuild-Erfolg: ein Disconnect ist der einzige Signal-
    /// geber für "dieser Sender ist jetzt inaktiv" (BCP-008-02s
    /// `overallStatus`/`transmissionStatus`/`essenceStatus`-Sonderfall).
    monitor: Arc<omp_node_sdk::Monitor>,
    /// Tally-Geber (`OMP_TALLY_GIVER=1`): die aufgeschaltete Quelle gilt als "auf Sendung".
    tally: Arc<omp_node_sdk::tally_giver::TallyGiver>,
}

impl ReceiverControl for OutputControl {
    fn apply(&self, resource: &ReceiverResource) {
        self.tally.set("video", resource.sender_id.as_deref().filter(|_| resource.master_enable));
        match (&resource.sender_id, resource.master_enable) {
            (Some(sender_id), true) => match self.registry.get_sender(sender_id) {
                Ok(sender) => match sender.flow_id {
                    Some(flow_id) => {
                        *self.connected_flow_id.lock().expect("lock poisoned") = flow_id.clone();
                        self.pipeline.connect(flow_id);
                        self.monitor.activate();
                    }
                    None => eprintln!("omp-2110-gateway: sender {sender_id} has no flow_id"),
                },
                Err(e) => eprintln!("omp-2110-gateway: resolve sender {sender_id} failed: {e}"),
            },
            _ => {
                *self.connected_flow_id.lock().expect("lock poisoned") = String::new();
                self.pipeline.disconnect();
                self.monitor.deactivate();
            }
        }
    }
}

/// D21: Audio-Pendant zu `OutputControl` — bewusst EIN eigener Typ statt
/// `OutputControl` generisch über den Pipeline-Handle-Typ zu machen
/// (`pipeline::OutputPipelineHandle` und `pipeline::
/// AudioOutputPipelineHandle` sind unabhängige Typen, s. `pipeline.rs`-
/// Moduldoku zur bewusst getrennten Video-/Audio-Ausgangspipeline).
/// Rührt `monitor` NICHT an (anders als `OutputControl`) — Video bleibt
/// wie bisher der alleinige Treiber von `activate()`/`deactivate()`
/// (identisches Muster zu `omp-capture-card::main::OutputControl::is_video`,
/// dort ebenfalls nur die Video-Instanz).
struct AudioOutputControl {
    registry: RegistryClient,
    pipeline: pipeline::AudioOutputPipelineHandle,
    connected_flow_id: Arc<Mutex<String>>,
    tally: Arc<omp_node_sdk::tally_giver::TallyGiver>,
}

impl ReceiverControl for AudioOutputControl {
    fn apply(&self, resource: &ReceiverResource) {
        self.tally.set("audio", resource.sender_id.as_deref().filter(|_| resource.master_enable));
        match (&resource.sender_id, resource.master_enable) {
            (Some(sender_id), true) => match self.registry.get_sender(sender_id) {
                Ok(sender) => match sender.flow_id {
                    Some(flow_id) => {
                        *self.connected_flow_id.lock().expect("lock poisoned") = flow_id.clone();
                        self.pipeline.connect(flow_id);
                    }
                    None => eprintln!("omp-2110-gateway: audio sender {sender_id} has no flow_id"),
                },
                Err(e) => eprintln!("omp-2110-gateway: resolve audio sender {sender_id} failed: {e}"),
            },
            _ => {
                *self.connected_flow_id.lock().expect("lock poisoned") = String::new();
                self.pipeline.disconnect();
            }
        }
    }
}

/// ST 2110-40 (ANC/Untertitel): dritter, unabhängiger Ausgang. Der gewählte MXL-Daten-Flow (`video/smpte291`) wird als RTP
/// (RFC 8331) an das ANC-Ziel gesendet. Nur im Rundlauf geprüft (`omp_mediaio::st2110_anc`), nicht mit echten Empfängern.
struct AncOutputControl {
    registry: RegistryClient,
    context: Arc<omp_mediaio::mxl::MxlContext>,
    destination_host: String,
    destination_port: u16,
    connected_flow_id: Arc<Mutex<String>>,
    output: Arc<Mutex<Option<omp_mediaio::st2110_anc::St2110AncOutput>>>,
}

impl ReceiverControl for AncOutputControl {
    fn apply(&self, resource: &ReceiverResource) {
        let flow_id = match (&resource.sender_id, resource.master_enable) {
            (Some(sender_id), true) => match self.registry.get_sender(sender_id) {
                Ok(sender) => sender.flow_id,
                Err(e) => {
                    eprintln!("omp-2110-gateway: resolve anc sender {sender_id} failed: {e}");
                    return;
                }
            },
            _ => None,
        };
        let mut out = self.output.lock().expect("lock poisoned");
        *out = None;
        match flow_id {
            Some(flow_id) => {
                let ssrc = flow_id.bytes().fold(0x811C_9DC5u32, |h, b| (h ^ b as u32).wrapping_mul(0x0100_0193));
                match pipeline::redundant_tx("OMP_2110_GATEWAY_ANC_DEST").and_then(|b| omp_mediaio::st2110_anc::St2110AncOutput::new_redundant(self.context.clone(), &flow_id, &self.destination_host, self.destination_port, b.as_ref().map(|(h, p)| (h.as_str(), *p)), ssrc)) {
                    Ok(o) => {
                        *out = Some(o);
                        *self.connected_flow_id.lock().expect("lock poisoned") = flow_id;
                    }
                    Err(e) => {
                        eprintln!("omp-2110-gateway: anc connect {flow_id} failed: {e}");
                        *self.connected_flow_id.lock().expect("lock poisoned") = String::new();
                    }
                }
            }
            None => *self.connected_flow_id.lock().expect("lock poisoned") = String::new(),
        }
    }
}

struct OutputStore {
    /// PTP-Angaben, Grandmaster und Alarme (Kapitel 115.8).
    ptp: Arc<ptpmon::PtpMon>,
    destination_host: String,
    destination_port: u16,
    connected_flow_id: Arc<Mutex<String>>,
    connection: Arc<ReceiverConnection<OutputControl>>,
    ptp_domain: Option<u32>,
    pipeline: pipeline::OutputPipelineHandle,
    /// AMWA BCP-008-02 (NMOS Sender Status Monitoring) — Output sendet
    /// echten 2110-Traffic ins Netzwerk, ist also der "Sender" dieses
    /// Gateways. Aktiv/inaktiv folgt der IS-05-Receiver-Verbindung (s.
    /// `OutputControl::apply`), nicht dem Prozess-Lebenszyklus — anders
    /// als bei Ingest, das immer aktiv ist.
    monitor: Arc<omp_node_sdk::Monitor>,
    /// D21: Audio-Output — unabhängige Pipeline/Verbindung (s.
    /// `pipeline.rs`-Moduldoku), teilt sich aber `monitor` mit Video
    /// (Video bleibt alleiniger Treiber von activate/deactivate, s.
    /// `AudioOutputControl`-Doku).
    destination_audio_host: String,
    destination_audio_port: u16,
    connected_audio_flow_id: Arc<Mutex<String>>,
    audio_connection: Arc<ReceiverConnection<AudioOutputControl>>,
    audio_pipeline: pipeline::AudioOutputPipelineHandle,
    /// AMWA IS-08 (D21).
    channel_mapping: Arc<ChannelMapping<AudioOutputMatrixApply>>,
    /// ST 2110-40 (ANC): s. `AncOutputControl`.
    destination_anc_host: String,
    destination_anc_port: u16,
    connected_anc_flow_id: Arc<Mutex<String>>,
    anc_connection: Arc<ReceiverConnection<AncOutputControl>>,
    anc_output: Arc<Mutex<Option<omp_mediaio::st2110_anc::St2110AncOutput>>>,
}

impl ParamStore for OutputStore {
    fn descriptor(&self) -> Descriptor {
        let mut parameters = vec![
            ParamSpec {
                name: "direction".to_string(),
                kind: ParamType::String,
                unit: None,
                range: None,
                readonly: true,
            },
            ParamSpec {
                name: "connectedFlowId".to_string(),
                kind: ParamType::String,
                unit: None,
                range: None,
                readonly: true,
            },
            ParamSpec {
                name: "destinationEndpoint".to_string(),
                kind: ParamType::String,
                unit: None,
                range: None,
                readonly: true,
            },
            ParamSpec {
                name: "connectedAudioFlowId".to_string(),
                kind: ParamType::String,
                unit: None,
                range: None,
                readonly: true,
            },
            ParamSpec {
                name: "destinationAudioEndpoint".to_string(),
                kind: ParamType::String,
                unit: None,
                range: None,
                readonly: true,
            },
            ParamSpec { name: "connectedAncFlowId".to_string(), kind: ParamType::String, unit: None, range: None, readonly: true },
            ParamSpec { name: "destinationAncEndpoint".to_string(), kind: ParamType::String, unit: None, range: None, readonly: true },
            ParamSpec { name: "ancSdp".to_string(), kind: ParamType::String, unit: None, range: None, readonly: true },
            ParamSpec { name: "ancStats".to_string(), kind: ParamType::String, unit: None, range: None, readonly: true },
            ParamSpec {
                name: "ptpSynced".to_string(),
                kind: ParamType::Boolean,
                unit: None,
                range: None,
                readonly: true,
            },
            ParamSpec {
                name: "audioPtpSynced".to_string(),
                kind: ParamType::Boolean,
                unit: None,
                range: None,
                readonly: true,
            },
        ];
        for essence in ["video", "audio", "anc"] {
            parameters.push(ParamSpec { name: format!("redundancy.{essence}.targets"), kind: ParamType::String, unit: None, range: None, readonly: true });
        }
        parameters.extend(self.monitor.param_specs("monitor"));
        parameters.extend(self.ptp.param_specs());
        Descriptor { latency: None, parameters, methods: self.monitor.method_specs("monitor") }
    }

    fn get(&self, name: &str) -> Option<Value> {
        if name.starts_with("ptp.") {
            return self.ptp.get(name);
        }
        match name {
            "direction" => Some(serde_json::json!("output")),
            "connectedFlowId" => Some(serde_json::json!(
                *self.connected_flow_id.lock().expect("lock poisoned")
            )),
            "destinationEndpoint" => Some(serde_json::json!(format!(
                "{}:{}",
                self.destination_host, self.destination_port
            ))),
            "connectedAudioFlowId" => Some(serde_json::json!(
                *self.connected_audio_flow_id.lock().expect("lock poisoned")
            )),
            "destinationAudioEndpoint" => Some(serde_json::json!(format!(
                "{}:{}",
                self.destination_audio_host, self.destination_audio_port
            ))),
            "connectedAncFlowId" => Some(serde_json::json!(*self.connected_anc_flow_id.lock().expect("lock poisoned"))),
            "redundancy.video.targets" => Some(targets("OMP_2110_GATEWAY_DEST")),
            "redundancy.audio.targets" => Some(targets("OMP_2110_GATEWAY_AUDIO_DEST")),
            "redundancy.anc.targets" => Some(targets("OMP_2110_GATEWAY_ANC_DEST")),
            "destinationAncEndpoint" => Some(serde_json::json!(format!("{}:{}", self.destination_anc_host, self.destination_anc_port))),
            "ancSdp" => {
                let (origin_ip, mac) = omp_mediaio::st2110_anc::local_route_info(&self.destination_anc_host);
                let sdp = omp_mediaio::st2110_anc::sdp(
                    "OMP ANC",
                    &self.destination_anc_host,
                    self.destination_anc_port,
                    &[(0x61, 0x01)],
                    &omp_mediaio::st2110_anc::SdpOptions { origin_ip, ptp: self.ptp_domain.is_some(), mac },
                );
                Some(serde_json::json!(sdp))
            }
            "ancStats" => Some(serde_json::json!(match &*self.anc_output.lock().expect("lock poisoned") {
                Some(o) => serde_json::json!({
                    "frames": o.frames.load(std::sync::atomic::Ordering::Relaxed),
                    "packets": o.packets.load(std::sync::atomic::Ordering::Relaxed),
                    "errors": o.errors.load(std::sync::atomic::Ordering::Relaxed),
                    "flowing": o.flowed(),
                }),
                None => serde_json::json!({}),
            }.to_string())),
            "ptpSynced" => match self.ptp_domain {
                Some(_) => Some(serde_json::json!(self.pipeline.ptp_synced().unwrap_or(false))),
                None => Some(Value::Null),
            },
            "audioPtpSynced" => match self.ptp_domain {
                Some(_) => Some(serde_json::json!(self.audio_pipeline.ptp_synced().unwrap_or(false))),
                None => Some(Value::Null),
            },
            // Keine echte Transmission-Error-Erkennung auf der Sende-
            // seite verfügbar (kein Rückkanal von einem 2110-Empfänger)
            // — `Vec::new` liefert bewusst eine leere Zählerliste statt
            // erfundener Werte, spec-konform für "capability absent"
            // (`GetTransmissionErrorCounters`-Doku).
            _ => self.monitor.get("monitor", name, self.ptp.source_id().as_deref(), Vec::new),
        }
    }

    fn set(&self, name: &str, value: Value) -> Result<(), SetError> {
        match self.monitor.set("monitor", name, &value) {
            Some(true) => Ok(()),
            Some(false) => Err(SetError::Unknown),
            None => Err(SetError::ReadOnly),
        }
    }

    fn invoke(&self, name: &str, _args: &serde_json::Map<String, Value>) -> Result<(), InvokeError> {
        if self.monitor.invoke("monitor", name) {
            Ok(())
        } else {
            Err(InvokeError::Unknown)
        }
    }

    fn extra_route(&self, method: &str, path: &str, body: &[u8]) -> Option<omp_node_sdk::RawResponse> {
        let to_raw = |(status, content_type, body)| omp_node_sdk::RawResponse { status, content_type, body };
        root_discovery(method, path)
            .or_else(|| {
                list_ids(method, path, "receivers", &[self.connection.id(), self.audio_connection.id(), self.anc_connection.id()])
            })
            .or_else(|| bulk_discovery(method, path))
            .or_else(|| {
                bulk_patch(method, path, "receivers", body, |id, params| {
                    if self.connection.id() == id {
                        Some(self.connection.patch_staged(params).0)
                    } else if self.audio_connection.id() == id {
                        Some(self.audio_connection.patch_staged(params).0)
                    } else if self.anc_connection.id() == id {
                        Some(self.anc_connection.patch_staged(params).0)
                    } else {
                        None
                    }
                })
            })
            .or_else(|| bulk_patch(method, path, "senders", body, |_, _| None))
            .or_else(|| self.connection.handle(method, path, body))
            .or_else(|| self.audio_connection.handle(method, path, body))
            .or_else(|| self.anc_connection.handle(method, path, body))
            .or_else(|| self.channel_mapping.handle(method, path, body))
            .map(to_raw)
    }

    fn extra_options(&self, path: &str) -> Option<Vec<&'static str>> {
        self.connection
            .cors_methods(path)
            .or_else(|| self.audio_connection.cors_methods(path))
            .or_else(|| self.anc_connection.cors_methods(path))
            .or_else(|| bulk_cors_methods(path, "senders"))
            .or_else(|| bulk_cors_methods(path, "receivers"))
            .or_else(|| self.channel_mapping.cors_methods(path))
    }
}

struct IngestParams {
    listen_port: u16,
    multicast_group: Option<String>,
    width: i32,
    height: i32,
    fps_num: i32,
    fps_den: i32,
    depth: u8,
    interlaced: bool,
}

/// Liest die Ingest-Konfiguration bevorzugt aus einem gereichten SDP
/// (`OMP_2110_GATEWAY_SDP_FILE` > `OMP_2110_GATEWAY_SDP`, §19.3a
/// Punkt 4), sonst aus den einzelnen `OMP_2110_GATEWAY_*`-Variablen.
fn resolve_ingest_params() -> Result<IngestParams, String> {
    let sdp_content = if let Ok(path) = std::env::var("OMP_2110_GATEWAY_SDP_FILE") {
        Some(std::fs::read_to_string(&path).map_err(|e| format!("SDP-Datei '{path}' lesen: {e}"))?)
    } else {
        std::env::var("OMP_2110_GATEWAY_SDP").ok()
    };

    if let Some(sdp_content) = sdp_content {
        if omp_mediaio::jxs::sdp_is_jxs(&sdp_content) {
            // ST 2110-22 (JPEG XS): optionales Profil, der Gateway-Datenpfad ist dafür noch nicht verdrahtet. Klare Meldung
            // statt falsch als Rohvideo zu lesen; `video/raw` bleibt unverändert.
            let a = omp_mediaio::jxs::availability();
            return Err(if a.can_receive() {
                "SDP beschreibt JPEG XS (video/jxsv, ST 2110-22): im 2110-Gateway noch nicht angeschlossen — nur video/raw (ST 2110-20)".to_string()
            } else {
                format!("SDP beschreibt JPEG XS (video/jxsv, ST 2110-22): Plugins fehlen ({}) — nur video/raw (ST 2110-20) möglich", a.missing().join(", "))
            }.into());
        }
        let parsed = sdp::parse_video_sdp(&sdp_content)?;
        let multicast_group = is_multicast(&parsed.host).then_some(parsed.host);
        return Ok(IngestParams {
            listen_port: parsed.port,
            multicast_group,
            width: parsed.width,
            height: parsed.height,
            fps_num: parsed.framerate_numerator,
            fps_den: parsed.framerate_denominator,
            depth: parsed.depth,
            interlaced: parsed.interlaced,
        });
    }

    Ok(IngestParams {
        listen_port: env_or("OMP_2110_GATEWAY_LISTEN_PORT", "6000")
            .parse()
            .map_err(|e| format!("OMP_2110_GATEWAY_LISTEN_PORT: {e}"))?,
        multicast_group: std::env::var("OMP_2110_GATEWAY_MULTICAST_GROUP").ok(),
        width: env_or("OMP_2110_GATEWAY_WIDTH", "1920")
            .parse()
            .map_err(|e| format!("OMP_2110_GATEWAY_WIDTH: {e}"))?,
        height: env_or("OMP_2110_GATEWAY_HEIGHT", "1080")
            .parse()
            .map_err(|e| format!("OMP_2110_GATEWAY_HEIGHT: {e}"))?,
        fps_num: env_or("OMP_2110_GATEWAY_FPS_NUM", "25")
            .parse()
            .map_err(|e| format!("OMP_2110_GATEWAY_FPS_NUM: {e}"))?,
        fps_den: env_or("OMP_2110_GATEWAY_FPS_DEN", "1")
            .parse()
            .map_err(|e| format!("OMP_2110_GATEWAY_FPS_DEN: {e}"))?,
        depth: pipeline::wire_depth()?,
        interlaced: pipeline::wire_interlaced(),
    })
}

struct AudioIngestParams {
    listen_port: u16,
    multicast_group: Option<String>,
    sample_rate: i32,
    channels: i32,
    bits: u8,
}

/// D21: Audio-Pendant zu `resolve_ingest_params` — bewusst OHNE SAP (s.
/// Moduldoku oben).
fn resolve_audio_ingest_params() -> Result<AudioIngestParams, String> {
    let sdp_content = if let Ok(path) = std::env::var("OMP_2110_GATEWAY_AUDIO_SDP_FILE") {
        Some(std::fs::read_to_string(&path).map_err(|e| format!("Audio-SDP-Datei '{path}' lesen: {e}"))?)
    } else {
        std::env::var("OMP_2110_GATEWAY_AUDIO_SDP").ok()
    };

    if let Some(sdp_content) = sdp_content {
        let parsed = sdp::parse_audio_sdp(&sdp_content)?;
        let multicast_group = is_multicast(&parsed.host).then_some(parsed.host);
        return Ok(AudioIngestParams {
            listen_port: parsed.port,
            multicast_group,
            sample_rate: parsed.sample_rate,
            channels: parsed.channels,
            bits: parsed.bits,
        });
    }

    Ok(AudioIngestParams {
        listen_port: env_or("OMP_2110_GATEWAY_AUDIO_LISTEN_PORT", "6002")
            .parse()
            .map_err(|e| format!("OMP_2110_GATEWAY_AUDIO_LISTEN_PORT: {e}"))?,
        multicast_group: std::env::var("OMP_2110_GATEWAY_AUDIO_MULTICAST_GROUP").ok(),
        sample_rate: env_or("OMP_2110_GATEWAY_AUDIO_SAMPLE_RATE", "48000")
            .parse()
            .map_err(|e| format!("OMP_2110_GATEWAY_AUDIO_SAMPLE_RATE: {e}"))?,
        channels: env_or("OMP_2110_GATEWAY_AUDIO_CHANNELS", "2")
            .parse()
            .map_err(|e| format!("OMP_2110_GATEWAY_AUDIO_CHANNELS: {e}"))?,
        bits: pipeline::audio_wire()?.0,
    })
}

#[tokio::main(flavor = "current_thread")]
async fn main() -> Result<(), Box<dyn std::error::Error + Send + Sync>> {
    let label = env_or("OMP_LABEL", "2110 Gateway");
    let host = env_or("OMP_HOST", "127.0.0.1");
    let port: u16 = env_or("OMP_PORT", "9400").parse()?;
    let registry_url = env_or("OMP_REGISTRY_URL", "http://127.0.0.1:8010");
    let nats_url = env_or("OMP_NATS_URL", "nats://localhost:4222");
    let domain = env_or("OMP_MXL_DOMAIN", "/dev/shm/omp-mxl");
    let instance_id = std::env::var("OMP_INSTANCE_ID").ok();
    // Kapitel 19 Teil 2 (opt-in, `docs/END-GOAL-FEATURES.md` §19.3a
    // Punkt 3): ohne die Variable unverändertes Free-Run-Verhalten.
    let ptp_domain: Option<u32> = match std::env::var("OMP_PTP_DOMAIN") {
        Ok(v) => Some(v.parse().map_err(|e| format!("OMP_PTP_DOMAIN: {e}"))?),
        Err(_) => None,
    };

    let direction = match env_or("OMP_2110_GATEWAY_DIRECTION", "ingest").as_str() {
        "output" => Direction::Output,
        _ => Direction::Ingest,
    };

    let (events_tx, mut events_rx) = tokio::sync::mpsc::unbounded_channel::<pipeline::Event>();
    let shutdown = Arc::new(AtomicBool::new(false));

    match direction {
        Direction::Ingest => {
            let IngestParams { listen_port, multicast_group, width, height, fps_num, fps_den, depth, interlaced } =
                resolve_ingest_params()?;
            let AudioIngestParams {
                listen_port: audio_listen_port,
                multicast_group: audio_multicast_group,
                sample_rate: audio_sample_rate,
                channels: audio_channels,
                bits: audio_bits,
            } = resolve_audio_ingest_params()?;
            let flow_id = omp_node_sdk::idgen::new_v4();
            let audio_flow_id = omp_node_sdk::idgen::new_v4();
            // S. `omp-capture-card::main`-Pendant-Kommentar (`UMSETZUNG.md`
            // D17/D18): `FlowSpec::Audio` UND `ChannelMapping`s
            // `OutputSpec::source_id` brauchen dieselbe, tatsächlich
            // registrierte Source-UUID.
            let audio_source_id = omp_node_sdk::idgen::new_v4();
            let control_host = host.clone();

            let cfg = IngestConfig {
                domain,
                flow_id: flow_id.clone(),
                label: label.clone(),
                listen_port,
                multicast_group: multicast_group.clone(),
                width,
                height,
                framerate_numerator: fps_num,
                framerate_denominator: fps_den,
                ptp_domain,
                audio_flow_id: audio_flow_id.clone(),
                audio_listen_port,
                audio_multicast_group: audio_multicast_group.clone(),
                audio_sample_rate,
                audio_channels,
                depth,
                audio_bits,
                interlaced,
            };

            let (ready_tx, ready_rx) = tokio::sync::oneshot::channel();
            let pipeline_shutdown = shutdown.clone();
            let pipeline_heartbeat = Arc::new(AtomicU64::new(0));
            let pipeline_heartbeat_thread = pipeline_heartbeat.clone();
            let pipeline_thread = std::thread::spawn(move || {
                pipeline::run_ingest(cfg, events_tx, pipeline_shutdown, ready_tx, pipeline_heartbeat_thread)
            });

            let pipeline_handle = match ready_rx.await {
                Ok(Ok(handle)) => handle,
                Ok(Err(e)) => {
                    eprintln!("omp-2110-gateway: ingest pipeline build failed: {}", omp_node_sdk::errcode::tag(&e.to_string()));
                    return Err(e.into());
                }
                Err(_) => {
                    eprintln!("omp-2110-gateway: ingest pipeline thread ended before reporting readiness");
                    return Err("ingest pipeline thread ended before reporting readiness".into());
                }
            };

            let pipeline_handle = Arc::new(pipeline_handle);
            let media_ready_pipeline = pipeline_handle.clone();

            let monitor = Arc::new(omp_node_sdk::Monitor::new(omp_node_sdk::MonitorKind::Receiver));
            // Ingest ist "einmal konfiguriert, dauerhaft aktiv" (s.
            // Moduldoku) — sofort aktivieren, kein IS-05-Connect-Ereignis
            // wie bei Output.
            monitor.activate();
            let redundancy = Arc::new(redundancy::Redundancy::new(pipeline_handle.video_redundancy.clone(), pipeline_handle.audio_redundancy.clone()));
            let (net_tx, net_rx) = tokio::sync::mpsc::unbounded_channel();
            let audio_monitor = separate_monitors(std::env::var("OMP_2110_GATEWAY_MONITOR_GROUPS").ok().as_deref())?.then(|| {
                let m = Arc::new(omp_node_sdk::Monitor::new(omp_node_sdk::MonitorKind::Receiver));
                m.activate();
                m
            });
            let ptp = Arc::new(ptpmon::PtpMon::new(ptp_domain));
            spawn_ingest_monitor_tick(monitor.clone(), audio_monitor.clone(), pipeline_handle.clone(), redundancy.clone(), ptp.clone(), net_tx);

            // AMWA IS-08 (D21) — "2110-audio-in" bündelt die per Netzwerk
            // empfangenen Audiokanäle (kein IS-04-Receiver dafür
            // registriert, reine Netzwerk-Erfassung, `parent` bleibt
            // null/null — identisches Muster zu `omp-capture-card`s "sdi-in"),
            // "mxl-audio-out" die des ausgehenden MXL-Audio-Senders.
            let channel_mapping = Arc::new(ChannelMapping::new(
                vec![InputSpec {
                    id: "2110-audio-in".to_string(),
                    name: "ST2110-30 Audio Input".to_string(),
                    description: "Per Netzwerk empfangene Audiokanäle".to_string(),
                    channels: generic_channels(audio_channels),
                    parent_id: None,
                    parent_type: None,
                    reordering: true,
                    block_size: 1,
                }],
                vec![OutputSpec {
                    id: "mxl-audio-out".to_string(),
                    name: "MXL Audio Output".to_string(),
                    description: "Ausgehender MXL-Audio-Flow".to_string(),
                    channels: generic_channels(audio_channels),
                    source_id: Some(audio_source_id.clone()),
                    routable_inputs: Some(vec![Some("2110-audio-in".to_string()), None]),
                }],
                IngestMatrixApply(pipeline_handle.clone()),
            ));

            let store: Arc<dyn ParamStore> = Arc::new(IngestStore {
                ptp,
                flow_id: flow_id.clone(),
                listen_port,
                multicast_group,
                ptp_domain,
                pipeline: pipeline_handle,
                monitor,
                audio_flow_id: audio_flow_id.clone(),
                audio_listen_port,
                audio_multicast_group,
                audio_channels,
                channel_mapping,
                redundancy,
                audio_monitor,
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
                                frame_width: width as u32,
                                frame_height: height as u32,
                                grain_rate_numerator: fps_num as u32,
                                grain_rate_denominator: fps_den as u32,
                            }),
                            interlaced_tff: interlaced,
                            ..Default::default()
                        },
                        SenderSpec {
                            transport: Some(TRANSPORT_MXL.to_string()),
                            flow: Some(FlowSpec::Audio {
                                id: Some(audio_flow_id),
                                sample_rate_numerator: audio_sample_rate as u32,
                                channel_count: audio_channels as u32,
                                media_type: "audio/L24".to_string(),
                                bit_depth: 24,
                                source_id: Some(audio_source_id),
                            }),
                            ..Default::default()
                        },
                    ],
                    receivers: vec![],
                    instance_id,
                    media_ready: omp_node_sdk::MediaReadySource::Probe(Arc::new(move || {
                        media_ready_pipeline.media_ready()
                    })),
                },
                store,
            )
            .await?;

            // AMWA IS-08 (D21) — kündigt die Channel-Mapping-API im
            // IS-04-Device an, erst nach `start()` möglich (`handle.port`
            // steht erst nach dem tatsächlichen Binden fest).
            if let Err(e) = handle
                .add_device_control(serde_json::json!({
                    "type": CM_CONTROL_TYPE,
                    "href": format!("http://{control_host}:{}/x-nmos/channelmapping/v1.0/", handle.port),
                }))
                .await
            {
                eprintln!("omp-2110-gateway: announcing channelmapping control failed: {e}");
            }

            // omp_node_sdk::liveness::LivenessMonitor (docs/decisions.md
            // Nachtrag 130/131).
            handle.register_worker("pipeline", pipeline_heartbeat);

            run_event_loop(handle, &mut events_rx, Some(net_rx), shutdown, vec![pipeline_thread]).await;
        }
        Direction::Output => {
            let destination_host = env_or("OMP_2110_GATEWAY_DEST_HOST", "239.1.1.1");
            let destination_port: u16 = env_or("OMP_2110_GATEWAY_DEST_PORT", "6000").parse()?;
            let width: i32 = env_or("OMP_2110_GATEWAY_WIDTH", "1920").parse()?;
            let height: i32 = env_or("OMP_2110_GATEWAY_HEIGHT", "1080").parse()?;
            let fps_num: i32 = env_or("OMP_2110_GATEWAY_FPS_NUM", "25").parse()?;
            let fps_den: i32 = env_or("OMP_2110_GATEWAY_FPS_DEN", "1").parse()?;
            let destination_audio_host = env_or("OMP_2110_GATEWAY_AUDIO_DEST_HOST", "239.1.1.2");
            let destination_audio_port: u16 = env_or("OMP_2110_GATEWAY_AUDIO_DEST_PORT", "6002").parse()?;
            let audio_sample_rate: i32 = env_or("OMP_2110_GATEWAY_AUDIO_SAMPLE_RATE", "48000").parse()?;
            let audio_channels: i32 = env_or("OMP_2110_GATEWAY_AUDIO_CHANNELS", "2").parse()?;
            let destination_anc_host = env_or("OMP_2110_GATEWAY_ANC_DEST_HOST", "239.1.1.3");
            let destination_anc_port: u16 = env_or("OMP_2110_GATEWAY_ANC_DEST_PORT", "6004").parse()?;
            let control_host = host.clone();
            let anc_context = Arc::new(omp_mediaio::mxl::MxlContext::new(&domain)?);

            let cfg = OutputConfig {
                domain: domain.clone(),
                destination_host: destination_host.clone(),
                destination_port,
                width,
                height,
                framerate_numerator: fps_num,
                framerate_denominator: fps_den,
                ptp_domain,
            };

            let audio_events_tx = events_tx.clone();
            let (ready_tx, ready_rx) = tokio::sync::oneshot::channel();
            let pipeline_shutdown = shutdown.clone();
            let pipeline_heartbeat = Arc::new(AtomicU64::new(0));
            let pipeline_heartbeat_thread = pipeline_heartbeat.clone();
            let pipeline_thread = std::thread::spawn(move || {
                pipeline::run_output(cfg, events_tx, pipeline_shutdown, ready_tx, pipeline_heartbeat_thread)
            });

            let pipeline_handle = match ready_rx.await {
                Ok(Ok(handle)) => handle,
                Ok(Err(e)) => {
                    eprintln!("omp-2110-gateway: output pipeline build failed: {}", omp_node_sdk::errcode::tag(&e.to_string()));
                    return Err(e.into());
                }
                Err(_) => {
                    eprintln!("omp-2110-gateway: output pipeline thread ended before reporting readiness");
                    return Err("output pipeline thread ended before reporting readiness".into());
                }
            };

            // D21: eigene, unabhängige Audio-Ausgangspipeline (s.
            // `pipeline.rs`-Moduldoku) — eigener Thread, eigener
            // Heartbeat-Worker, eigenes Ready-Signal.
            let audio_cfg = AudioOutputConfig {
                domain,
                destination_host: destination_audio_host.clone(),
                destination_port: destination_audio_port,
                sample_rate: audio_sample_rate,
                channels: audio_channels,
                ptp_domain,
            };
            let (audio_ready_tx, audio_ready_rx) = tokio::sync::oneshot::channel();
            let audio_pipeline_shutdown = shutdown.clone();
            let audio_pipeline_heartbeat = Arc::new(AtomicU64::new(0));
            let audio_pipeline_heartbeat_thread = audio_pipeline_heartbeat.clone();
            let audio_pipeline_thread = std::thread::spawn(move || {
                pipeline::run_audio_output(
                    audio_cfg,
                    audio_events_tx,
                    audio_pipeline_shutdown,
                    audio_ready_tx,
                    audio_pipeline_heartbeat_thread,
                )
            });
            let audio_pipeline_handle = match audio_ready_rx.await {
                Ok(Ok(handle)) => handle,
                Ok(Err(e)) => {
                    eprintln!("omp-2110-gateway: audio output pipeline build failed: {}", omp_node_sdk::errcode::tag(&e.to_string()));
                    return Err(e.into());
                }
                Err(_) => {
                    eprintln!("omp-2110-gateway: audio output pipeline thread ended before reporting readiness");
                    return Err("audio output pipeline thread ended before reporting readiness".into());
                }
            };

            let media_ready_pipeline = pipeline_handle.clone();
            let ptp_pipeline = pipeline_handle.clone();
            let receiver_id = omp_node_sdk::idgen::new_v4();
            let audio_receiver_id = omp_node_sdk::idgen::new_v4();
            let connected_flow_id = Arc::new(Mutex::new(String::new()));
            let connected_audio_flow_id = Arc::new(Mutex::new(String::new()));
            let registry = RegistryClient::new(registry_url.clone());
            let tally_giver = omp_node_sdk::tally_giver::TallyGiver::from_env(&registry_url);
            let monitor = Arc::new(omp_node_sdk::Monitor::new(omp_node_sdk::MonitorKind::Sender));
            // Startzustand `Inactive` (noch kein IS-05-Connect erfolgt) —
            // anders als bei Ingest kein sofortiges `activate()` hier,
            // das übernimmt `OutputControl::apply` beim ersten echten
            // Video-Connect (Video bleibt alleiniger Treiber, s.
            // `AudioOutputControl`-Doku).
            monitor.deactivate();
            let ptp = Arc::new(ptpmon::PtpMon::new(ptp_domain));
            let (net_tx, net_rx) = tokio::sync::mpsc::unbounded_channel();
            spawn_output_monitor_tick(
                ptp.clone(),
                net_tx,
                monitor.clone(),
                pipeline_handle.clone(),
                audio_pipeline_handle.clone(),
                connected_audio_flow_id.clone(),
            );
            let connection = Arc::new(ReceiverConnection::new(
                receiver_id.clone(),
                OutputControl {
                    registry: registry.clone(),
                    pipeline: pipeline_handle,
                    connected_flow_id: connected_flow_id.clone(),
                    monitor: monitor.clone(),
                    tally: tally_giver.clone(),
                },
            ));
            let anc_receiver_id = omp_node_sdk::idgen::new_v4();
            let connected_anc_flow_id = Arc::new(Mutex::new(String::new()));
            let anc_output = Arc::new(Mutex::new(None));
            let anc_connection = Arc::new(ReceiverConnection::new(
                anc_receiver_id.clone(),
                AncOutputControl {
                    registry: registry.clone(),
                    context: anc_context,
                    destination_host: destination_anc_host.clone(),
                    destination_port: destination_anc_port,
                    connected_flow_id: connected_anc_flow_id.clone(),
                    output: anc_output.clone(),
                },
            ));
            let audio_connection = Arc::new(ReceiverConnection::new(
                audio_receiver_id.clone(),
                AudioOutputControl {
                    registry,
                    pipeline: audio_pipeline_handle.clone(),
                    connected_flow_id: connected_audio_flow_id.clone(),
                    tally: tally_giver.clone(),
                },
            ));

            // AMWA IS-08 (D21): "mxl-audio-in" hängt am tatsächlich
            // registrierten IS-04-Audio-Receiver (`parent`, s. `docs/
            // Interoperability - NMOS IS-04.md`-Pflicht), "2110-audio-out"
            // hat KEINE Source (`source_id: None` — reiner Netzwerk-
            // Ausgang, keine NMOS-Ressource, identisches Muster zu
            // `omp-capture-card`s "sdi-out").
            let channel_mapping = Arc::new(ChannelMapping::new(
                vec![InputSpec {
                    id: "mxl-audio-in".to_string(),
                    name: "MXL Audio Input".to_string(),
                    description: "Ausgewählte MXL-Audioquelle".to_string(),
                    channels: generic_channels(audio_channels),
                    parent_id: Some(audio_receiver_id.clone()),
                    parent_type: Some("receiver"),
                    reordering: true,
                    block_size: 1,
                }],
                vec![OutputSpec {
                    id: "2110-audio-out".to_string(),
                    name: "ST2110-30 Audio Output".to_string(),
                    description: "Ausgehende Audiokanäle über das Netzwerk".to_string(),
                    channels: generic_channels(audio_channels),
                    source_id: None,
                    routable_inputs: Some(vec![Some("mxl-audio-in".to_string()), None]),
                }],
                AudioOutputMatrixApply(audio_pipeline_handle.clone()),
            ));

            let store: Arc<dyn ParamStore> = Arc::new(OutputStore {
                ptp,
                destination_host,
                destination_port,
                connected_flow_id,
                connection,
                ptp_domain,
                pipeline: ptp_pipeline,
                monitor,
                destination_audio_host,
                destination_audio_port,
                connected_audio_flow_id,
                audio_connection,
                audio_pipeline: audio_pipeline_handle,
                channel_mapping,
                destination_anc_host,
                destination_anc_port,
                connected_anc_flow_id,
                anc_connection,
                anc_output,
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
                            id: Some(receiver_id),
                            transport: Some(TRANSPORT_MXL.to_string()),
                            media_types: Some(vec!["video/v210".to_string()]),
                            ..Default::default()
                        },
                        ReceiverSpec {
                            id: Some(audio_receiver_id),
                            transport: Some(TRANSPORT_MXL.to_string()),
                            media_types: Some(vec!["audio/L24".to_string()]),
                            label: Some("Audio".to_string()),
                            ..Default::default()
                        },
                        ReceiverSpec {
                            id: Some(anc_receiver_id),
                            transport: Some(TRANSPORT_MXL.to_string()),
                            media_types: Some(vec!["video/smpte291".to_string()]),
                            label: Some("ANC / Untertitel".to_string()),
                            ..Default::default()
                        },
                    ],
                    instance_id,
                    media_ready: omp_node_sdk::MediaReadySource::Probe(Arc::new(move || {
                        media_ready_pipeline.media_ready()
                    })),
                },
                store,
            )
            .await?;

            // AMWA IS-08 (D21) — s. Ingest-Zweig-Kommentar.
            if let Err(e) = handle
                .add_device_control(serde_json::json!({
                    "type": CM_CONTROL_TYPE,
                    "href": format!("http://{control_host}:{}/x-nmos/channelmapping/v1.0/", handle.port),
                }))
                .await
            {
                eprintln!("omp-2110-gateway: announcing channelmapping control failed: {e}");
            }

            // omp_node_sdk::liveness::LivenessMonitor (docs/decisions.md
            // Nachtrag 130/131).
            handle.register_worker("pipeline", pipeline_heartbeat);
            handle.register_worker("audio-pipeline", audio_pipeline_heartbeat);
            tally_giver.attach(handle.clone());

            run_event_loop(handle, &mut events_rx, Some(net_rx), shutdown, vec![pipeline_thread, audio_pipeline_thread]).await;
        }
    }

    Ok(())
}

/// BCP-008-Tick für die Ingest-Richtung (`omp_node_sdk::MonitorKind::
/// Receiver`) — läuft als eigener Tokio-Task neben `run_event_loop`,
/// bis der Node beendet wird (kein Shutdown-Signal nötig: der ganze
/// Prozess endet, der Task stirbt mit ihm). 1s-Kadenz, deutlich unter
/// `statusReportingDelay` (Default 3s), damit die Entprellung in
/// `Monitor`/`DebouncedDomain` echte Wirkung hat statt vom Poll-Intervall
/// selbst verschluckt zu werden.
///
/// **Ehrliche Grenze (kein Raten):** `linkStatus` bleibt hier dauerhaft
/// `AllUp` — es gibt in dieser Umgebung kein echtes NIC-/PHY-Signal
/// dafür (anders als z. B. `omp-capture-card`s Kabel-Erkennungssignal, s.
/// `docs/decisions.md` BCP-008-Nachtrag: geplanter Folgeschritt). Ein
/// kompletter Paketausfall zeigt sich stattdessen ehrlich im
/// `connectionStatus` (`num-lost` bleibt 0, aber `media_ready()` fällt
/// zurück auf `false`, sobald der Depayloader keine neuen Buffer mehr
/// sieht — s. `pipeline::IngestHandle`-Doku zur "media-ready"-Probe).
fn spawn_ingest_monitor_tick(
    monitor: Arc<omp_node_sdk::Monitor>,
    audio_monitor: Option<Arc<omp_node_sdk::Monitor>>,
    pipeline: Arc<pipeline::IngestHandle>,
    redundancy: Arc<redundancy::Redundancy>,
    ptp: Arc<ptpmon::PtpMon>,
    net: tokio::sync::mpsc::UnboundedSender<redundancy::Outcome>,
) {
    tokio::spawn(async move {
        let mut ticker = tokio::time::interval(Duration::from_secs(1));
        let mut prev = [pipeline.jitterbuffer_stats(), pipeline.audio_jitterbuffer_stats()];
        loop {
            ticker.tick().await;
            // Getrennte Monitore: Video nur in `monitor`, Audio nur in `audio_monitor`; sonst beide in `monitor`.
            let groups: Vec<(&omp_node_sdk::Monitor, &[usize])> = match &audio_monitor {
                Some(audio) => vec![(&monitor, &[0]), (audio, &[1])],
                None => vec![(&monitor, &[0, 1])],
            };
            let mut outcome = redundancy.tick(monitor.status_reporting_delay());
            let now = [pipeline.jitterbuffer_stats(), pipeline.audio_jitterbuffer_stats()];
            let delta = [0, 1].map(|i| (now[i].0.saturating_sub(prev[i].0), now[i].1.saturating_sub(prev[i].1)));
            prev = now;
            let ready = [pipeline.media_ready(), pipeline.audio_media_ready()];
            let redundant = [redundancy.has_video(), redundancy.has_audio()];
            let sync = ptp.tick(pipeline.ptp_synced(), monitor.status_reporting_delay(), &mut outcome);
            for (m, essences) in groups {
                let delay = m.status_reporting_delay();
                m.sync.observe(sync.level, delay, Some(&sync.message));
                observe_link(m, essences.iter().flat_map(|&i| pipeline.interfaces[i].iter().cloned()).collect(), delay);

                let lost: u64 = essences.iter().map(|&i| delta[i].0).sum();
                // ST 2022-7: Mit zweitem Weg zählt der Jitterbuffer die Doppelpakete als „zu spät“ (Vorprüfung 115.0),
                // deshalb geht `num-late` dieser Essenz nicht in den Status ein. Echter Verlust steht weiter in `num-lost`.
                let late: u64 = essences.iter().filter(|&&i| !redundant[i]).map(|&i| delta[i].1).sum();
                let degraded: Vec<String> = essences.iter().filter_map(|&i| outcome.degraded[i].clone()).collect();
                let level = if lost > 0 {
                    omp_node_sdk::HealthLevel::Unhealthy
                } else if late > 0 || !degraded.is_empty() {
                    omp_node_sdk::HealthLevel::PartiallyHealthy
                } else {
                    omp_node_sdk::HealthLevel::Healthy
                };
                let message = if lost == 0 && !degraded.is_empty() {
                    degraded.join("; ")
                } else {
                    format!("rtpjitterbuffer meldet {lost} verlorene/{late} verspätete Pakete seit dem letzten Tick")
                };
                m.activity.observe(level, delay, Some(&message));

                let stream_level = if essences.iter().all(|&i| ready[i]) {
                    omp_node_sdk::HealthLevel::Healthy
                } else {
                    omp_node_sdk::HealthLevel::Unhealthy
                };
                m.content.observe(stream_level, delay, Some("kein dekodiertes Bild/kein Ton seit dem letzten Tick"));
            }
            let _ = net.send(outcome);
        }
    });
}

/// BCP-008 `linkStatus` aus den eingestellten Netzkarten; ohne Angabe bleibt es wie bisher bei `AllUp`.
fn observe_link(monitor: &omp_node_sdk::Monitor, interfaces: Vec<String>, delay: Duration) {
    if interfaces.is_empty() {
        return;
    }
    let (links, down) = omp_mediaio::netif::link_status(std::path::Path::new("/sys/class/net"), &interfaces);
    let level = match links {
        omp_mediaio::netif::Links::AllUp => omp_node_sdk::HealthLevel::Healthy,
        omp_mediaio::netif::Links::SomeDown => omp_node_sdk::HealthLevel::PartiallyHealthy,
        omp_mediaio::netif::Links::AllDown => omp_node_sdk::HealthLevel::Unhealthy,
    };
    monitor.link.observe(level, delay, Some(&format!("Netzkarte ohne Verbindung: {}", down.join(", "))));
}

/// BCP-008-Tick für die Output-Richtung (`omp_node_sdk::MonitorKind::
/// Sender`) — s. `spawn_ingest_monitor_tick`-Doku (gleiche Kadenz/
/// Begründung). Kein Paketverlust-Signal auf der Senderseite verfügbar
/// (kein Rückkanal von einem echten 2110-Empfänger in dieser Umgebung)
/// — `transmissionStatus` stützt sich deshalb, wie `essenceStatus`, auf
/// `media_ready()` (liefert die Pipeline tatsächlich Bilder an
/// `udpsink`?). D21: `audio_pipeline`/`connected_audio_flow_id` fließen
/// NUR ein, solange Audio tatsächlich verbunden ist (Video bleibt
/// alleiniger Treiber von `activate()`/`deactivate()`, s.
/// `AudioOutputControl`-Doku) — sonst würde ein rein Video-Setup ohne
/// jemals verbundenes Audio fälschlich als "Audio fehlt" degradiert.
fn spawn_output_monitor_tick(
    ptp: Arc<ptpmon::PtpMon>,
    net: tokio::sync::mpsc::UnboundedSender<redundancy::Outcome>,
    monitor: Arc<omp_node_sdk::Monitor>,
    pipeline: pipeline::OutputPipelineHandle,
    audio_pipeline: pipeline::AudioOutputPipelineHandle,
    connected_audio_flow_id: Arc<Mutex<String>>,
) {
    tokio::spawn(async move {
        let mut ticker = tokio::time::interval(Duration::from_secs(1));
        loop {
            ticker.tick().await;
            let delay = monitor.status_reporting_delay();

            let mut outcome = redundancy::Outcome::default();
            let sync = ptp.tick(pipeline.ptp_synced(), delay, &mut outcome);
            monitor.sync.observe(sync.level, delay, Some(&sync.message));
            let _ = net.send(outcome);

            // Nur relevant, solange verbunden (`Monitor::deactivate()`
            // hat `activity`/`content` sonst schon auf `Inactive`
            // gesetzt, s. `OutputControl::apply`) — ein `observe()` mit
            // `Healthy` würde das sofort wieder aufheben, ohne echten
            // Grund, DESHALB hier auf `overall()` prüfen statt blind zu
            // observieren.
            if monitor.overall() == omp_node_sdk::HealthLevel::Neutral {
                continue;
            }
            let audio_connected = !connected_audio_flow_id.lock().expect("lock poisoned").is_empty();
            let level = if pipeline.media_ready() && (!audio_connected || audio_pipeline.media_ready()) {
                omp_node_sdk::HealthLevel::Healthy
            } else {
                omp_node_sdk::HealthLevel::Unhealthy
            };
            monitor.activity.observe(
                level,
                delay,
                Some("keine Bilder/kein Ton an den 2110-Ausgang seit dem letzten Tick"),
            );
            monitor.content.observe(level, delay, Some("keine gültige Essenz seit dem letzten Tick"));
        }
    });
}

/// `pipeline_threads`: ein Eintrag bei Ingest (ein gemeinsames Video+
/// Audio-`gst::Pipeline`, s. `pipeline.rs`-Moduldoku), zwei bei Output
/// (unabhängige Video-/Audio-Ausgangspipelines, D21) — der `events`-
/// Kanal schließt erst, wenn ALLE zugehörigen Sender (ein Klon pro
/// Pipeline-Thread) verworfen wurden.
async fn run_event_loop(
    handle: omp_node_sdk::NodeHandle,
    events_rx: &mut tokio::sync::mpsc::UnboundedReceiver<pipeline::Event>,
    net_rx: Option<tokio::sync::mpsc::UnboundedReceiver<redundancy::Outcome>>,
    shutdown: Arc<AtomicBool>,
    pipeline_threads: Vec<std::thread::JoinHandle<()>>,
) {
    // Netz-Messwerte und -Alarme (Kapitel 115); endet nie von selbst, damit allein die Pipeline über das Ende entscheidet.
    let net = async {
        if let Some(mut rx) = net_rx {
            while let Some(outcome) = rx.recv().await {
                if let Some(health) = outcome.health {
                    handle.set_net_health(health);
                }
                if let Some(clocks) = outcome.clocks {
                    handle.set_clocks(clocks);
                }
                for a in outcome.alerts {
                    eprintln!("omp-2110-gateway: {} {}: {}", a.kind, a.state, a.message);
                    handle.publish_alert_ex(a.kind, a.state, a.severity, "", a.message).await;
                }
            }
        }
        std::future::pending::<()>().await
    };
    let events = async {
        while let Some(event) = events_rx.recv().await {
            match event {
                pipeline::Event::Error(message) => {
                    // Fehlercode [OMP-nnnn] voranstellen, wenn die Meldung einem Katalogeintrag entspricht (Kap. 72.8)
                    let message = omp_node_sdk::errcode::tag(&message);
                    eprintln!("omp-2110-gateway: pipeline error: {message}");
                    handle.publish_alert(message).await;
                }
            }
        }
    };

    tokio::select! {
        _ = tokio::signal::ctrl_c() => {
            eprintln!("omp-2110-gateway: shutdown requested");
        }
        _ = net => {}
        _ = events => {
            eprintln!("omp-2110-gateway: pipeline thread ended");
        }
    }

    shutdown.store(true, Ordering::Relaxed);
    for t in pipeline_threads {
        let _ = t.join();
    }
}
