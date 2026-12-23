//! Minimale, gültige IS-04-v1.3-Resources (Node, Device, Sender, Receiver)
//! plus Registration-API-Client. Feldnamen 1:1 vom bereits gegen die
//! Spezifikation geprüften Go-Pendant übernommen (`nodes/mock/internal/is04`,
//! `docs/decisions.md` "IS-04-Feldnamen aus der Spezifikation, nicht aus dem
//! Gedächtnis") — keine erneute Spec-Recherche nötig, da das Wire-Format
//! sprachunabhängig ist.

use std::collections::HashMap;
use std::fmt;
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use serde::{Deserialize, Serialize};
use serde_json::Value;

const INTERFACE_NAME: &str = "eth0";
/// `pub` seit IS-05-01-Basis-Discovery (UMSETZUNG.md D9): `connection`
/// braucht dieselbe URN für den `transporttype/`-Endpoint, keine zweite
/// Kopie des Literals.
pub const TRANSPORT_RTP: &str = "urn:x-nmos:transport:rtp";
/// IS-04-Format-URN für Video-Flows/-Sources — `pub`, damit discovery-
/// polling Nodes (`omp-switcher`/`omp-video-mixer-me`, C7/C10) MXL-Sender
/// per `get_flow_format()` danach filtern können, statt den String selbst
/// zu duplizieren.
pub const FORMAT_VIDEO: &str = "urn:x-nmos:format:video";
/// `pub` aus demselben Grund wie `FORMAT_VIDEO` — `omp-audio-mixer`
/// (`UMSETZUNG.md` C11) filtert seine Quellen-Discovery per
/// `get_flow_format()` darauf.
pub const FORMAT_AUDIO: &str = "urn:x-nmos:format:audio";
/// IS-04-Format für Ancillary-/Daten-Flows (`video/smpte291`, Kapitel 37).
pub const FORMAT_DATA: &str = "urn:x-nmos:format:data";

/// Transport-URN für MXL-Zero-Copy-Sender/-Receiver (`UMSETZUNG.md` C4).
/// Seit AMWA BCP-007-03 v1.0.0 (2026-08-21, "NMOS Support for MXL") die
/// standardisierte URN statt der früheren projekteigenen
/// `urn:x-omp:transport:mxl` — genau der in der alten Doku vorgemerkte
/// Migrationspunkt. `sender_transport_params_mxl`/
/// `receiver_transport_params_mxl` (`mxl_domain_id`/`mxl_flow_id`) s.
/// [`crate::connection`].
pub const TRANSPORT_MXL: &str = "urn:x-nmos:transport:mxl";

/// IS-04-Node-Tag-Name, den der Instanz-Launcher-korrelierte Node-Wert
/// trägt (`UMSETZUNG.md` C8) — Wert ist `OMP_INSTANCE_ID`, Schlüssel
/// dieser konstante String (`orchestrator/internal/registry` liest
/// denselben Tag-Namen als String-Literal, da Go/Rust keine Konstante
/// teilen können).
pub const INSTANCE_TAG: &str = "urn:x-omp:instance";

/// Node-Tag mit der ID des Workflows, zu dem die Node gehört (aus
/// `OMP_WORKFLOW_ID`, gesetzt vom Orchestrator für Workflow-Rollen). Fehlt
/// bei manuell gestarteten Nodes.
pub const WORKFLOW_TAG: &str = "urn:x-omp:workflow";

/// Sender-/Receiver-Tag mit der Anschluss-Rolle (z. B. `program-in`, `mix-out`) und der laufenden Nummer ab 1 (`PORT_INDEX_TAG`).
/// Fachdienste und Node-Plätze der Plattform finden ihre Anschlüsse darüber statt über den Beschriftungstext
/// (`orchestrator/internal/registry` liest dieselben Namen als Zeichenketten).
pub const PORT_TAG: &str = "urn:x-omp:port";
pub const PORT_INDEX_TAG: &str = "urn:x-omp:port-index";

/// Tags für einen Anschluss: Rolle und Nummer (ab 1).
pub fn port_tags(role: &str, index: usize) -> HashMap<String, Vec<String>> {
    HashMap::from([(PORT_TAG.to_string(), vec![role.to_string()]), (PORT_INDEX_TAG.to_string(), vec![index.to_string()])])
}

/// `pub(crate)` seit 2026-08-06: `node::NodeHandle::add_receiver`/
/// `remove_receiver` müssen `Device::version` selbst auffrischen, bevor
/// sie das mutierte Device erneut registrieren (IS-04-Registries
/// behandeln `version` als striktes Änderungs-Ordnungskriterium — ein
/// erneutes POST mit UNVERÄNDERTEM `version`-Wert wurde von der echten
/// nmos-cpp-Registry live mit HTTP 400 abgelehnt, nicht angenommen,
/// s. docs/decisions.md).
pub(crate) fn now_version() -> String {
    let now = SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .expect("Systemzeit vor 1970");
    format!("{}:{}", now.as_secs(), now.subsec_nanos())
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct NodeResource {
    pub id: String,
    pub version: String,
    pub label: String,
    pub description: String,
    pub tags: HashMap<String, Vec<String>>,
    pub href: String,
    pub caps: HashMap<String, Value>,
    pub api: NodeApi,
    pub services: Vec<Value>,
    pub clocks: Vec<Value>,
    pub interfaces: Vec<NodeInterface>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct NodeApi {
    pub versions: Vec<String>,
    pub endpoints: Vec<NodeEndpoint>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct NodeEndpoint {
    pub host: String,
    pub port: u16,
    pub protocol: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct NodeInterface {
    pub chassis_id: Option<String>,
    pub port_id: String,
    pub name: String,
}

impl NodeResource {
    /// Baut ein minimales, gültiges Node-Resource für host:port.
    pub fn new(id: &str, label: &str, host: &str, port: u16) -> Self {
        let mac = format!("00-00-00-00-{:02x}-01", port & 0xff);
        NodeResource {
            id: id.to_string(),
            version: now_version(),
            label: label.to_string(),
            description: String::new(),
            tags: HashMap::new(),
            href: format!("http://{host}:{port}/"),
            caps: HashMap::new(),
            api: NodeApi {
                versions: vec!["v1.3".to_string()],
                endpoints: vec![NodeEndpoint {
                    host: host.to_string(),
                    port,
                    protocol: "http".to_string(),
                }],
            },
            services: vec![],
            clocks: vec![],
            interfaces: vec![NodeInterface {
                chassis_id: None,
                port_id: mac,
                name: INTERFACE_NAME.to_string(),
            }],
        }
    }
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct Device {
    pub id: String,
    pub version: String,
    pub label: String,
    pub description: String,
    pub tags: HashMap<String, Vec<String>>,
    #[serde(rename = "type")]
    pub device_type: String,
    pub node_id: String,
    pub senders: Vec<String>,
    pub receivers: Vec<String>,
    pub controls: Vec<Value>,
}

impl Device {
    /// Baut ein minimales, gültiges Device-Resource unterhalb von node_id.
    pub fn new(
        id: &str,
        label: &str,
        node_id: &str,
        sender_ids: Vec<String>,
        receiver_ids: Vec<String>,
    ) -> Self {
        Device {
            id: id.to_string(),
            version: now_version(),
            label: label.to_string(),
            description: String::new(),
            tags: HashMap::new(),
            device_type: "urn:x-nmos:device:generic".to_string(),
            node_id: node_id.to_string(),
            senders: sender_ids,
            receivers: receiver_ids,
            controls: vec![],
        }
    }
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct SenderSubscription {
    pub receiver_id: Option<String>,
    pub active: bool,
}

/// Minimale Teilmenge eines IS-04-v1.3-Sender-Resource. Ohne echten
/// gerouteten Flow bleibt `flow_id` immer `None` (wie beim Mock-Node).
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct Sender {
    pub id: String,
    pub version: String,
    pub label: String,
    pub description: String,
    pub tags: HashMap<String, Vec<String>>,
    pub flow_id: Option<String>,
    pub transport: String,
    pub device_id: String,
    pub manifest_href: Option<String>,
    pub interface_bindings: Vec<String>,
    pub subscription: SenderSubscription,
}

impl Sender {
    pub fn new(id: &str, label: &str, device_id: &str) -> Self {
        Sender {
            id: id.to_string(),
            version: now_version(),
            label: label.to_string(),
            description: String::new(),
            tags: HashMap::new(),
            flow_id: None,
            transport: TRANSPORT_RTP.to_string(),
            device_id: device_id.to_string(),
            manifest_href: None,
            interface_bindings: vec![INTERFACE_NAME.to_string()],
            subscription: SenderSubscription {
                receiver_id: None,
                active: false,
            },
        }
    }
}

/// Audio-Kanalbeschreibung (`source_audio.json`: `channels[].label`
/// Pflicht, `symbol` optional aus der VSF-TR-03-Anhang-A-Liste) — gegen
/// die AMWA-Spec verifiziert (`AMWA-TV/nmos-discovery-registration`,
/// `APIs/schemas/source_audio.json`, 2026-07-11), nicht geraten.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct SourceChannel {
    pub label: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub symbol: Option<String>,
}

/// Minimale, gültige IS-04-v1.3-Source-Resource, Video **und** Audio
/// (`channels` optional, nur bei Audio gesetzt, s. u.) — Pflichtfeld-
/// Kombination aus `resource_core.json` + `source_core.json` +
/// `source_generic.json`/`source_audio.json`, gegen die AMWA-Spec
/// verifiziert (specs.amwa.tv / `AMWA-TV/is-04` v1.3.x), nicht geraten.
/// Jeder MXL-Sender braucht eine Source (Flows referenzieren `source_id`),
/// aber für OMPs Zwecke (keine Rig-Topologie, ein Sender = eine Source)
/// reicht dieses generische Minimum.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct Source {
    pub id: String,
    pub version: String,
    pub label: String,
    pub description: String,
    pub tags: HashMap<String, Vec<String>>,
    pub caps: HashMap<String, Value>,
    pub device_id: String,
    pub parents: Vec<String>,
    pub clock_name: Option<String>,
    pub format: String,
    /// Nur bei Audio-Sources gesetzt (`source_audio.json`: `channels`
    /// Pflichtfeld dort, in `source_video.json` unbekannt) — deshalb
    /// `skip_serializing_if`, damit Video-Sources exakt dasselbe JSON wie
    /// bisher senden (keine Regression am bereits gegen nmos-cpp
    /// verifizierten Video-Pfad, C5).
    #[serde(skip_serializing_if = "Option::is_none")]
    pub channels: Option<Vec<SourceChannel>>,
}

impl Source {
    pub fn new_video(id: &str, label: &str, device_id: &str) -> Self {
        Source {
            id: id.to_string(),
            version: now_version(),
            label: label.to_string(),
            description: String::new(),
            tags: HashMap::new(),
            caps: HashMap::new(),
            device_id: device_id.to_string(),
            parents: vec![],
            clock_name: None,
            format: FORMAT_VIDEO.to_string(),
            channels: None,
        }
    }

    /// Daten-/Ancillary-Source (Kapitel 37: SCTE-104 als `video/smpte291`).
    pub fn new_data(id: &str, label: &str, device_id: &str) -> Self {
        Source { format: FORMAT_DATA.to_string(), ..Source::new_video(id, label, device_id) }
    }

    /// `channel_count` erzeugt generische Kanal-Labels ("Channel 1", …) —
    /// reicht fürs Minimalausbau-Ziel (`UMSETZUNG.md` C11); ein Node mit
    /// echten benannten Kanälen (z. B. "L"/"R") kann `channels` später
    /// direkt am Rückgabewert überschreiben.
    pub fn new_audio(id: &str, label: &str, device_id: &str, channel_count: u32) -> Self {
        let channels = (1..=channel_count.max(1))
            .map(|n| SourceChannel {
                label: format!("Channel {n}"),
                symbol: None,
            })
            .collect();
        Source {
            id: id.to_string(),
            version: now_version(),
            label: label.to_string(),
            description: String::new(),
            tags: HashMap::new(),
            caps: HashMap::new(),
            device_id: device_id.to_string(),
            parents: vec![],
            clock_name: None,
            format: FORMAT_AUDIO.to_string(),
            channels: Some(channels),
        }
    }
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct GrainRate {
    pub numerator: u32,
    pub denominator: u32,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct FlowComponent {
    pub name: String,
    pub width: u32,
    pub height: u32,
    pub bit_depth: u32,
}

/// Minimale, gültige IS-04-v1.3-Flow-Resource (Video) — Pflichtfelder aus
/// `resource_core.json` + `flow_core.json` + `flow_video.json` **und**
/// `flow_video_raw.json`, gegen die AMWA-Spec verifiziert. Der zunächst
/// implementierte Feldsatz (nur `flow_video.json`) wurde von nmos-cpp mit
/// "no subschema has succeeded" abgelehnt: das Registration-API-Schema
/// (`flow.json`) validiert `data` nicht gegen `flow_video.json` direkt,
/// sondern gegen `flow_video_raw.json` (o. ä. Coded/Audio/Data-Varianten),
/// welches zusätzlich `media_type` und `components` verlangt (siehe
/// `docs/decisions.md`, C5-Blocker-Eintrag). `media_type`/`components`
/// spiegeln bewusst dieselbe v210-4:2:2-10bit-Struktur wie
/// `omp-mediaio::mxl::video_flow_def` (das MXL-eigene Flow-JSON) — beide
/// beschreiben denselben, tatsächlich über MXL laufenden Videostrom, keine
/// zwei unabhängig geratenen Layouts.
///
/// Konvention (`UMSETZUNG.md` C4): bei MXL-Sendern ist `id` **identisch
/// mit der MXL-`flow-id`** (`mxlsink`-Äquivalent des schreibenden Nodes) —
/// macht Discovery rein IS-04-basiert (C7), ohne Seitenkanal zwischen
/// NMOS und MXL-Domain.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct Flow {
    pub id: String,
    pub version: String,
    pub label: String,
    pub description: String,
    pub tags: HashMap<String, Vec<String>>,
    pub source_id: String,
    pub device_id: String,
    pub parents: Vec<String>,
    pub grain_rate: GrainRate,
    pub format: String,
    pub media_type: String,
    pub components: Vec<FlowComponent>,
    pub frame_width: u32,
    pub frame_height: u32,
    pub colorspace: String,
    pub interlace_mode: String,
}

impl Flow {
    #[allow(clippy::too_many_arguments)]
    pub fn new_video(
        id: &str,
        label: &str,
        device_id: &str,
        source_id: &str,
        frame_width: u32,
        frame_height: u32,
        grain_rate_numerator: u32,
        grain_rate_denominator: u32,
    ) -> Self {
        Flow {
            id: id.to_string(),
            version: now_version(),
            label: label.to_string(),
            description: String::new(),
            tags: HashMap::new(),
            source_id: source_id.to_string(),
            device_id: device_id.to_string(),
            parents: vec![],
            grain_rate: GrainRate {
                numerator: grain_rate_numerator,
                denominator: grain_rate_denominator,
            },
            format: FORMAT_VIDEO.to_string(),
            media_type: "video/v210".to_string(),
            components: vec![
                FlowComponent {
                    name: "Y".to_string(),
                    width: frame_width,
                    height: frame_height,
                    bit_depth: 10,
                },
                FlowComponent {
                    name: "Cb".to_string(),
                    width: frame_width / 2,
                    height: frame_height,
                    bit_depth: 10,
                },
                FlowComponent {
                    name: "Cr".to_string(),
                    width: frame_width / 2,
                    height: frame_height,
                    bit_depth: 10,
                },
            ],
            frame_width,
            frame_height,
            colorspace: "BT709".to_string(),
            interlace_mode: "progressive".to_string(),
        }
    }
}

/// Minimale, gültige IS-04-v1.3-Audio-Flow-Resource — eigener Typ statt
/// weiterer optionaler Felder auf [`Flow`] (dessen Felder wie
/// `frame_width`/`components`/`colorspace` sind zwingend video-spezifisch
/// und für Audio schlicht falsch, kein gemeinsames Schema). Pflichtfeld-
/// Kombination aus `flow_core.json` + `flow_audio.json` +
/// `flow_audio_raw.json`, gegen die AMWA-Spec verifiziert
/// (`AMWA-TV/nmos-discovery-registration`, `APIs/schemas/flow_audio_raw.json`,
/// 2026-07-11), nicht geraten — `media_type` akzeptiert laut Schema neben
/// den vier `audio/L*`-PCM-Enum-Werten auch das Muster `^audio\/[^\s\/]+$`,
/// was `omp_mediaio::mxl`s `"audio/float32"` (MXLs eigene Konvention,
/// `third_party/mxl/lib/tests/data/audio_flow.json`) direkt abdeckt.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct AudioFlow {
    pub id: String,
    pub version: String,
    pub label: String,
    pub description: String,
    pub tags: HashMap<String, Vec<String>>,
    pub source_id: String,
    pub device_id: String,
    pub parents: Vec<String>,
    pub format: String,
    pub sample_rate: GrainRate,
    pub media_type: String,
    pub bit_depth: u32,
}

impl AudioFlow {
    pub fn new(
        id: &str,
        label: &str,
        device_id: &str,
        source_id: &str,
        sample_rate_numerator: u32,
        media_type: &str,
        bit_depth: u32,
    ) -> Self {
        AudioFlow {
            id: id.to_string(),
            version: now_version(),
            label: label.to_string(),
            description: String::new(),
            tags: HashMap::new(),
            source_id: source_id.to_string(),
            device_id: device_id.to_string(),
            parents: vec![],
            format: FORMAT_AUDIO.to_string(),
            sample_rate: GrainRate {
                numerator: sample_rate_numerator,
                denominator: 1,
            },
            media_type: media_type.to_string(),
            bit_depth,
        }
    }
}

/// IS-04-v1.3-Flow für Ancillary-Daten nach `flow_sdianc_data.json` (`video/smpte291`,
/// RFC 8331) — Kapitel 37 (SCTE-104 in MXL). `DID_SDID` benennt die enthaltenen Pakettypen.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct DataFlow {
    pub id: String,
    pub version: String,
    pub label: String,
    pub description: String,
    pub tags: HashMap<String, Vec<String>>,
    pub source_id: String,
    pub device_id: String,
    pub parents: Vec<String>,
    pub grain_rate: GrainRate,
    pub format: String,
    pub media_type: String,
    #[serde(rename = "DID_SDID", default, skip_serializing_if = "Vec::is_empty")]
    pub did_sdid: Vec<DidSdid>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct DidSdid {
    #[serde(rename = "DID")]
    pub did: String,
    #[serde(rename = "SDID")]
    pub sdid: String,
}

impl DataFlow {
    pub fn new(id: &str, label: &str, device_id: &str, source_id: &str, rate_num: u32, rate_den: u32, did_sdid: Vec<(u8, u8)>) -> Self {
        DataFlow {
            id: id.to_string(),
            version: now_version(),
            label: label.to_string(),
            description: String::new(),
            tags: HashMap::new(),
            source_id: source_id.to_string(),
            device_id: device_id.to_string(),
            parents: vec![],
            grain_rate: GrainRate { numerator: rate_num, denominator: rate_den },
            format: FORMAT_DATA.to_string(),
            media_type: "video/smpte291".to_string(),
            did_sdid: did_sdid.into_iter().map(|(d, s)| DidSdid { did: format!("0x{d:02X}"), sdid: format!("0x{s:02X}") }).collect(),
        }
    }
}

/// Video-, Audio- oder Daten-Flow — `#[serde(untagged)]`, damit
/// `RegistryClient::register("flow", &resource)` exakt das jeweils
/// innere Objekt sendet (kein zusätzlicher Enum-Diskriminator-Key, den
/// nmos-cpps Schema nicht kennt).
#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(untagged)]
pub enum FlowResource {
    Video(Flow),
    Audio(AudioFlow),
    Data(DataFlow),
}

/// Auflösung + Bildrate eines Video-Flows.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct VideoFormat {
    pub width: u32,
    pub height: u32,
    pub rate_num: u32,
    pub rate_den: u32,
}

impl VideoFormat {
    /// Gleiche Bildrate (Kreuzmultiplikation, 30000/1001 != 30/1).
    pub fn same_rate(&self, num: u32, den: u32) -> bool {
        u64::from(self.rate_num) * u64::from(den) == u64::from(num) * u64::from(self.rate_den)
    }

    pub fn describe(&self) -> String {
        let fps = f64::from(self.rate_num) / f64::from(self.rate_den);
        let fps = if (fps - fps.round()).abs() < 0.005 { format!("{}", fps.round() as u32) } else { format!("{fps:.2}") };
        format!("{}×{}@{}", self.width, self.height, fps)
    }
}

/// Ergebnis von `RegistryClient::get_flow_info`.
#[derive(Debug, Clone)]
pub struct FlowInfo {
    pub format: String,
    pub video: Option<VideoFormat>,
}

impl FlowResource {
    pub fn label_mut(&mut self) -> &mut String {
        match self {
            FlowResource::Video(f) => &mut f.label,
            FlowResource::Audio(f) => &mut f.label,
            FlowResource::Data(f) => &mut f.label,
        }
    }

    pub fn id(&self) -> &str {
        match self {
            FlowResource::Video(f) => &f.id,
            FlowResource::Audio(f) => &f.id,
            FlowResource::Data(f) => &f.id,
        }
    }
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ReceiverSubscription {
    pub sender_id: Option<String>,
    pub active: bool,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ReceiverCaps {
    pub media_types: Vec<String>,
    /// BCP-004-01; nur zusammen mit `version`.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub constraint_sets: Option<Vec<serde_json::Value>>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub version: Option<String>,
}

/// Minimale Teilmenge eines IS-04-v1.3-Video-Receiver-Resource
/// (`receiver_video.json`: zusätzlich zu receiver_core `format` und `caps`
/// erforderlich).
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct Receiver {
    pub id: String,
    pub version: String,
    pub label: String,
    pub description: String,
    pub tags: HashMap<String, Vec<String>>,
    pub device_id: String,
    pub transport: String,
    pub interface_bindings: Vec<String>,
    pub subscription: ReceiverSubscription,
    pub format: String,
    pub caps: ReceiverCaps,
}

impl Receiver {
    pub fn new(id: &str, label: &str, device_id: &str) -> Self {
        Receiver {
            id: id.to_string(),
            version: now_version(),
            label: label.to_string(),
            description: String::new(),
            tags: HashMap::new(),
            device_id: device_id.to_string(),
            transport: TRANSPORT_RTP.to_string(),
            interface_bindings: vec![INTERFACE_NAME.to_string()],
            subscription: ReceiverSubscription {
                sender_id: None,
                active: false,
            },
            format: FORMAT_VIDEO.to_string(),
            caps: ReceiverCaps {
                media_types: vec!["video/raw".to_string()],
                constraint_sets: None,
                version: None,
            },
        }
    }
}

/// Fehler beim Registrieren einer Resource.
#[derive(Debug)]
pub enum RegisterError {
    Request(String),
    Status(u16),
}

impl fmt::Display for RegisterError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            RegisterError::Request(e) => write!(f, "register: {e}"),
            RegisterError::Status(code) => write!(f, "register: unexpected status {code}"),
        }
    }
}

impl std::error::Error for RegisterError {}

/// Fehler beim Heartbeat. `NotRegistered` (HTTP 404) signalisiert dem
/// Aufrufer, dass neu registriert werden muss (z. B. nach einem
/// Registry-Neustart) — Pendant zu `is04.ErrNotRegistered` im Go-Mock-Node.
#[derive(Debug)]
pub enum HeartbeatError {
    NotRegistered,
    Request(String),
    Status(u16),
}

impl fmt::Display for HeartbeatError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            HeartbeatError::NotRegistered => write!(f, "heartbeat: node not registered (404)"),
            HeartbeatError::Request(e) => write!(f, "heartbeat: {e}"),
            HeartbeatError::Status(code) => write!(f, "heartbeat: unexpected status {code}"),
        }
    }
}

impl std::error::Error for HeartbeatError {}

/// Fehler beim Abfragen der Query-API.
#[derive(Debug)]
pub enum QueryError {
    Request(String),
    Status(u16),
}

impl fmt::Display for QueryError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            QueryError::Request(e) => write!(f, "query: {e}"),
            QueryError::Status(code) => write!(f, "query: unexpected status {code}"),
        }
    }
}

impl std::error::Error for QueryError {}

/// Client für eine Standard-IS-04-Registration-API (v1.3). Hält nur die
/// Basis-URL, daher billig klonbar (nötig, um Aufrufe per
/// `spawn_blocking` in einen eigenen Thread zu verschieben).
#[derive(Debug, Clone)]
pub struct RegistryClient {
    base_url: String,
    flows: Arc<Mutex<FlowCache>>,
}

/// Flow-Cache gegen das N+1-Muster der Discovery-Schleifen (Lastfund 2026-11-12): Schalter, Mischer, Multiviewer u. a. fragen
/// alle 2 s je Sender einzeln `flows/<id>` ab; bei 100 Quellen und mehreren Verbrauchern sind das hunderte Registry-
/// Anfragen pro Takt. Häufen sich Einzelabfragen (>= BULK_AFTER innerhalb von BULK_WINDOW), wird die Flow-Liste einmal
/// seitenweise geholt und kurz (CACHE_TTL) für die folgenden Abfragen genutzt. Wenige Abfragen bleiben Einzelabfragen;
/// ein im Cache fehlender Flow fällt ebenfalls auf die Einzelabfrage zurück.
#[derive(Debug, Default)]
struct FlowCache {
    at: Option<Instant>,
    map: HashMap<String, FlowInfo>,
    window_start: Option<Instant>,
    lookups: u32,
}

const BULK_AFTER: u32 = 4;
const BULK_WINDOW: Duration = Duration::from_secs(2);
const CACHE_TTL: Duration = Duration::from_millis(1500);

impl RegistryClient {
    pub fn new(base_url: impl Into<String>) -> Self {
        let mut base_url = base_url.into();
        while base_url.ends_with('/') {
            base_url.pop();
        }
        RegistryClient { base_url, flows: Arc::new(Mutex::new(FlowCache::default())) }
    }

    /// Flow aus dem Sammel-Cache (s. [`FlowCache`]) oder `None` -> Einzelabfrage.
    fn flow_cached(&self, flow_id: &str) -> Option<FlowInfo> {
        let mut c = self.flows.lock().ok()?;
        let now = Instant::now();
        if c.window_start.is_none_or(|w| now.duration_since(w) > BULK_WINDOW) {
            c.window_start = Some(now);
            c.lookups = 0;
        }
        c.lookups += 1;
        let fresh = c.at.is_some_and(|a| now.duration_since(a) < CACHE_TTL);
        if !fresh && c.lookups >= BULK_AFTER {
            #[derive(Deserialize)]
            struct Rate {
                numerator: u32,
                denominator: u32,
            }
            #[derive(Deserialize)]
            struct Raw {
                id: String,
                format: String,
                frame_width: Option<u32>,
                frame_height: Option<u32>,
                grain_rate: Option<Rate>,
            }
            if let Ok(all) = self.list_paged::<Raw>("flows") {
                c.map = all
                    .into_iter()
                    .map(|r| {
                        let video = match (r.frame_width, r.frame_height, r.grain_rate) {
                            (Some(width), Some(height), Some(g)) if g.denominator > 0 => {
                                Some(VideoFormat { width, height, rate_num: g.numerator, rate_den: g.denominator })
                            }
                            _ => None,
                        };
                        (r.id, FlowInfo { format: r.format, video })
                    })
                    .collect();
                c.at = Some(now);
            }
        }
        if c.at.is_some_and(|a| now.duration_since(a) < CACHE_TTL) {
            return c.map.get(flow_id).cloned();
        }
        None
    }

    /// Meldet eine Resource vom angegebenen Typ ("node", "device", "sender",
    /// "receiver") an. 200 und 201 gelten beide als Erfolg (IS-04-Spec) —
    /// ureq behandelt jeden 2xx-Status standardmäßig als `Ok`.
    pub fn register<T: Serialize>(
        &self,
        resource_type: &str,
        data: &T,
    ) -> Result<(), RegisterError> {
        let body = serde_json::json!({"type": resource_type, "data": data});
        let url = format!("{}/x-nmos/registration/v1.3/resource", self.base_url);
        match ureq::post(&url).send_json(body) {
            Ok(_) => Ok(()),
            Err(ureq::Error::StatusCode(code)) => Err(RegisterError::Status(code)),
            Err(e) => Err(RegisterError::Request(e.to_string())),
        }
    }

    /// Löst einen Sender per Standard-IS-04-Query-API auf (`GET
    /// .../senders/<id>`, dieselbe Registry-Basis-URL wie die
    /// Registration-API, siehe `orchestrator/internal/registry/client.go`)
    /// — Grundlage für `omp-viewer`s Quellwahl über IS-05-Receiver-PATCH
    /// (`UMSETZUNG.md` C6): der Receiver kennt aus dem PATCH-Body nur die
    /// `sender_id` und muss daraus `flow_id` ableiten (Konvention
    /// Flow-UUID == MXL-`flow-id`, `UMSETZUNG.md` C4).
    pub fn get_sender(&self, sender_id: &str) -> Result<Sender, QueryError> {
        let url = format!("{}/x-nmos/query/v1.3/senders/{}", self.base_url, sender_id);
        match ureq::get(&url).call() {
            Ok(mut resp) => resp
                .body_mut()
                .read_json::<Sender>()
                .map_err(|e| QueryError::Request(e.to_string())),
            Err(ureq::Error::StatusCode(code)) => Err(QueryError::Status(code)),
            Err(e) => Err(QueryError::Request(e.to_string())),
        }
    }

    /// Löst ein Device per Standard-IS-04-Query-API auf (`GET
    /// .../devices/<id>`) — Grundlage für die Sender→Device→Node-
    /// Auflösung, die `omp-video-mixer-me` (`UMSETZUNG.md` C10) braucht,
    /// um beim Crosspoint-Wechsel das Tally-Event (`omp.tally.<node_id>`)
    /// auf die Kachel des tatsächlich angewählten Quell-**Nodes** zu legen
    /// (der Discovery-Poll kennt aus der Sender-Liste nur `device_id`,
    /// nicht `node_id` — beide sind laut IS-04 unterschiedliche Resources).
    pub fn get_device(&self, device_id: &str) -> Result<Device, QueryError> {
        let url = format!("{}/x-nmos/query/v1.3/devices/{}", self.base_url, device_id);
        match ureq::get(&url).call() {
            Ok(mut resp) => resp
                .body_mut()
                .read_json::<Device>()
                .map_err(|e| QueryError::Request(e.to_string())),
            Err(ureq::Error::StatusCode(code)) => Err(QueryError::Status(code)),
            Err(e) => Err(QueryError::Request(e.to_string())),
        }
    }

    /// Löst eine Node per Standard-IS-04-Query-API auf (`GET
    /// .../nodes/<id>`) — Ergänzung zu `get_sender`/`get_device` für die
    /// vollständige Sender→Device→Node-Kette (Kapitel 15 Teil 3,
    /// docs/END-GOAL-FEATURES.md §15.4: ein Konsument muss den `href`
    /// des Node auflösen können, der einen entdeckten Sender besitzt, um
    /// dessen Descriptor-API direkt anzusprechen — `peer::PeerClient`).
    /// Vorher gab es nur `list_nodes()` + clientseitiges Filtern; dieses
    /// Einzel-Lookup spart bei vielen registrierten Nodes unnötige
    /// Übertragung, analog `get_sender`/`get_device` gegenüber einem
    /// hypothetischen `list_senders()`-Filter für denselben Zweck.
    pub fn get_node(&self, node_id: &str) -> Result<NodeResource, QueryError> {
        let url = format!("{}/x-nmos/query/v1.3/nodes/{}", self.base_url, node_id);
        match ureq::get(&url).call() {
            Ok(mut resp) => resp
                .body_mut()
                .read_json::<NodeResource>()
                .map_err(|e| QueryError::Request(e.to_string())),
            Err(ureq::Error::StatusCode(code)) => Err(QueryError::Status(code)),
            Err(e) => Err(QueryError::Request(e.to_string())),
        }
    }

    /// Löst nur das `format`-Feld eines Flows auf (`GET .../flows/<id>`,
    /// z. B. `"urn:x-nmos:format:video"`/`"urn:x-nmos:format:audio"`) —
    /// seit `omp-audio-mixer` (`UMSETZUNG.md` C11) gibt es MXL-Sender
    /// unterschiedlichen Formats im selben Netz; reine
    /// `transport==MXL`-Discovery (wie `omp-switcher`/
    /// `omp-video-mixer-me`, C7/C10) würde sonst versuchen, einen
    /// Audio-Flow als Video-Eingang zu öffnen. Absichtlich nicht der
    /// volle `Flow`/`AudioFlow`-Typ: der Aufrufer braucht nur das eine
    /// Feld, beide Flow-Varianten haben es unter demselben Namen.
    pub fn get_flow_format(&self, flow_id: &str) -> Result<String, QueryError> {
        if let Some(info) = self.flow_cached(flow_id) {
            return Ok(info.format);
        }
        #[derive(Deserialize)]
        struct FlowFormat {
            format: String,
        }
        let url = format!("{}/x-nmos/query/v1.3/flows/{}", self.base_url, flow_id);
        match ureq::get(&url).call() {
            Ok(mut resp) => resp
                .body_mut()
                .read_json::<FlowFormat>()
                .map(|f| f.format)
                .map_err(|e| QueryError::Request(e.to_string())),
            Err(ureq::Error::StatusCode(code)) => Err(QueryError::Status(code)),
            Err(e) => Err(QueryError::Request(e.to_string())),
        }
    }

    /// Wie [`get_flow_format`](Self::get_flow_format), liefert aber
    /// zusätzlich das Videoformat (Auflösung/Framerate), sofern der Flow
    /// eines trägt (2026-09-30: Formatabweichungs-Anzeige im Mixer).
    pub fn get_flow_info(&self, flow_id: &str) -> Result<FlowInfo, QueryError> {
        if let Some(info) = self.flow_cached(flow_id) {
            return Ok(info);
        }
        #[derive(Deserialize)]
        struct Rate {
            numerator: u32,
            denominator: u32,
        }
        #[derive(Deserialize)]
        struct Raw {
            format: String,
            frame_width: Option<u32>,
            frame_height: Option<u32>,
            grain_rate: Option<Rate>,
        }
        let url = format!("{}/x-nmos/query/v1.3/flows/{}", self.base_url, flow_id);
        match ureq::get(&url).call() {
            Ok(mut resp) => {
                let raw = resp.body_mut().read_json::<Raw>().map_err(|e| QueryError::Request(e.to_string()))?;
                let video = match (raw.frame_width, raw.frame_height, raw.grain_rate) {
                    (Some(width), Some(height), Some(r)) if r.denominator > 0 => {
                        Some(VideoFormat { width, height, rate_num: r.numerator, rate_den: r.denominator })
                    }
                    _ => None,
                };
                Ok(FlowInfo { format: raw.format, video })
            }
            Err(ureq::Error::StatusCode(code)) => Err(QueryError::Status(code)),
            Err(e) => Err(QueryError::Request(e.to_string())),
        }
    }

    /// Liest eine IS-04-Query-Collection vollständig. nmos-cpp pagniert
    /// (Default `paging.limit=10`, live gefunden 2026-09-21: bei 12
    /// Sendern lieferte jede Einzelabfrage nur 10, welche zwei fehlten,
    /// wechselte) — deshalb `paging.limit=100` und dem `rel="next"`-Link
    /// bis zur leeren Seite folgen.
    fn list_paged<T: serde::de::DeserializeOwned>(
        &self,
        resource: &str,
    ) -> Result<Vec<T>, QueryError> {
        let mut url = format!(
            "{}/x-nmos/query/v1.3/{resource}?paging.limit=100",
            self.base_url
        );
        let mut all: Vec<T> = Vec::new();
        // nmos-cpp liefert ohne paging.since die JÜNGSTEN 100 Ressourcen; ältere stehen hinter rel="prev" (Lastfund
        // 2026-11-12: bei >100 Ressourcen blieben sonst alle älteren unsichtbar). Nach der Vorwärtsrunde rückwärts folgen.
        let mut prev: Option<String> = None;
        for page in 0..1000 {
            let mut resp = match ureq::get(&url).call() {
                Ok(r) => r,
                Err(ureq::Error::StatusCode(code)) => return Err(QueryError::Status(code)),
                Err(e) => return Err(QueryError::Request(e.to_string())),
            };
            let link = resp.headers().get("Link").and_then(|v| v.to_str().ok()).map(str::to_string);
            let next = link.as_deref().and_then(next_link);
            if page == 0 {
                prev = link.as_deref().and_then(prev_link);
            }
            let page: Vec<T> = resp
                .body_mut()
                .read_json()
                .map_err(|e| QueryError::Request(e.to_string()))?;
            if page.is_empty() {
                break;
            }
            all.extend(page);
            match next {
                Some(n) => url = n,
                None => break,
            }
        }
        let mut last_prev = String::new();
        for _ in 0..1000 {
            let Some(p) = prev.take() else { break };
            if p == last_prev {
                break;
            }
            last_prev = p.clone();
            let mut resp = match ureq::get(&p).call() {
                Ok(r) => r,
                Err(ureq::Error::StatusCode(code)) => return Err(QueryError::Status(code)),
                Err(e) => return Err(QueryError::Request(e.to_string())),
            };
            prev = resp
                .headers()
                .get("Link")
                .and_then(|v| v.to_str().ok())
                .and_then(prev_link);
            let page: Vec<T> = resp
                .body_mut()
                .read_json()
                .map_err(|e| QueryError::Request(e.to_string()))?;
            if page.is_empty() {
                break;
            }
            all.extend(page);
        }
        Ok(all)
    }

    /// Listet alle bei der Registry registrierten Sender (`GET
    /// .../senders`, dieselbe Query-API wie `get_sender`) — Grundlage für
    /// `omp-switcher`s reine IS-04-Discovery (`UMSETZUNG.md` C7, gleicher
    /// Poll-Stil wie A5/`orchestrator/internal/registry/client.go`, hier
    /// aber ohne Node-/Device-Join: der Switcher braucht pro Sender nur
    /// `id`/`label`/`transport`/`flow_id`, kein Graph-Modell).
    pub fn list_senders(&self) -> Result<Vec<Sender>, QueryError> {
        self.list_paged("senders")
    }

    /// Listet alle bei der Registry registrierten Nodes (`GET .../nodes`,
    /// dieselbe Query-API wie `list_senders`) — Grundlage für die
    /// Label-basierte Ziel-Node-Auflösung eines Controller-Nodes ohne
    /// eigene Medien-I/O (`UMSETZUNG.md` C14/C15: `omp-playout-automation`
    /// löst seine konfigurierten `targetPlayerLabel`/`targetMixerLabel`
    /// damit zu einem `href` auf, statt Adressen hartzukodieren).
    pub fn list_nodes(&self) -> Result<Vec<NodeResource>, QueryError> {
        self.list_paged("nodes")
    }

    /// Meldet eine Node explizit bei der Registry ab (`DELETE
    /// .../resource/nodes/<id>`, IS-04 Registration API v1.3, 204 bei
    /// Erfolg — Pfad/Statuscode gegen `specs.amwa.tv`s
    /// RegistrationAPI.html verifiziert, nicht geraten). Best-Effort-
    /// Aufruf beim Shutdown (`node.rs`s SIGTERM-Handler): ohne das
    /// wartet die Registry auf den nächsten verpassten Heartbeat über
    /// `registration_expiry_interval` hinweg (bis zu 60s), bevor sie den
    /// Node als verschwunden meldet — im Flow-Editor bis dahin sichtbar
    /// als "Geister-Kachel" eines längst beendeten Prozesses (Bugfix
    /// 2026-07-26, docs/decisions.md). Ein 404 (schon abgemeldet, z. B.
    /// durch zwischenzeitlichen Heartbeat-Ablauf) zählt als Erfolg, kein
    /// Fehlerfall.
    pub fn deregister_node(&self, node_id: &str) -> Result<(), String> {
        let url = format!(
            "{}/x-nmos/registration/v1.3/resource/nodes/{}",
            self.base_url, node_id
        );
        match ureq::delete(&url).call() {
            Ok(_) => Ok(()),
            Err(ureq::Error::StatusCode(404)) => Ok(()),
            Err(e) => Err(e.to_string()),
        }
    }

    /// Meldet einen einzelnen Receiver bei der Registry ab (`DELETE
    /// .../resource/receivers/<id>`, gleiches Pfad-Schema wie
    /// `deregister_node` — die IS-04-Registration-API generalisiert über
    /// `<resourceType>s/<id>` für jeden Resource-Typ, s.
    /// `specs.amwa.tv`s RegistrationAPI.html). Neu 2026-08-06 für
    /// [`crate::node::NodeHandle::remove_receiver`] — bislang gab es
    /// nichts, das einen Receiver EINZELN (statt den ganzen Node) wieder
    /// entfernt. 404 zählt wie bei `deregister_node` als Erfolg
    /// (idempotent).
    pub fn deregister_receiver(&self, receiver_id: &str) -> Result<(), String> {
        let url = format!(
            "{}/x-nmos/registration/v1.3/resource/receivers/{}",
            self.base_url, receiver_id
        );
        match ureq::delete(&url).call() {
            Ok(_) => Ok(()),
            Err(ureq::Error::StatusCode(404)) => Ok(()),
            Err(e) => Err(e.to_string()),
        }
    }

    /// Meldet eine beliebige Ressource ab (`resource_type` im Plural:
    /// `senders`/`flows`/`sources`); 404 zählt als Erfolg (idempotent).
    pub fn deregister_resource(&self, resource_type: &str, id: &str) -> Result<(), String> {
        let url = format!("{}/x-nmos/registration/v1.3/resource/{}/{}", self.base_url, resource_type, id);
        match ureq::delete(&url).call() {
            Ok(_) => Ok(()),
            Err(ureq::Error::StatusCode(404)) => Ok(()),
            Err(e) => Err(e.to_string()),
        }
    }

    /// Hält eine registrierte Node am Leben (muss innerhalb von
    /// `registration_expiry_interval` wiederholt werden).
    pub fn heartbeat(&self, node_id: &str) -> Result<(), HeartbeatError> {
        let url = format!(
            "{}/x-nmos/registration/v1.3/health/nodes/{}",
            self.base_url, node_id
        );
        match ureq::post(&url).send(()) {
            Ok(_) => Ok(()),
            Err(ureq::Error::StatusCode(404)) => Err(HeartbeatError::NotRegistered),
            Err(ureq::Error::StatusCode(code)) => Err(HeartbeatError::Status(code)),
            Err(e) => Err(HeartbeatError::Request(e.to_string())),
        }
    }
}

/// Zieht die `rel="next"`-URL aus einem HTTP-`Link`-Header.
fn next_link(header: &str) -> Option<String> {
    rel_link(header, "next")
}

/// Zieht die `rel="prev"`-URL (ältere Seite) aus einem HTTP-`Link`-Header.
fn prev_link(header: &str) -> Option<String> {
    rel_link(header, "prev")
}

fn rel_link(header: &str, want: &str) -> Option<String> {
    header.split(',').find_map(|part| {
        let (url, rel) = part.split_once(';')?;
        if rel.trim().trim_start_matches("rel=").trim_matches('"') != want {
            return None;
        }
        Some(
            url.trim()
                .trim_start_matches('<')
                .trim_end_matches('>')
                .to_string(),
        )
    })
}

#[cfg(test)]
mod next_link_tests {
    use super::{next_link, prev_link};

    #[test]
    fn picks_prev_among_several_rels() {
        let h = r#"<http://r/q?until=5>; rel="prev", <http://r/q?since=9>; rel="next""#;
        assert_eq!(prev_link(h).as_deref(), Some("http://r/q?until=5"));
        assert_eq!(prev_link(r#"<http://r/q>; rel="first""#), None);
    }

    #[test]
    fn picks_next_among_several_rels() {
        let h = r#"<http://r/q?since=1>; rel="prev", <http://r/q?since=9>; rel="next", <http://r/q>; rel="first""#;
        assert_eq!(next_link(h).as_deref(), Some("http://r/q?since=9"));
        assert_eq!(next_link(r#"<http://r/q>; rel="first""#), None);
    }
}

#[cfg(test)]
mod data_flow_tests {
    use super::*;

    #[test]
    fn data_flow_serializes_as_an_ancillary_flow_with_did_sdid() {
        let f = DataFlow::new("f", "ANC", "d", "s", 25, 1, vec![(0x41, 0x07)]);
        let v = serde_json::to_value(FlowResource::Data(f)).unwrap();
        assert_eq!(v["format"], "urn:x-nmos:format:data");
        assert_eq!(v["media_type"], "video/smpte291");
        assert_eq!(v["grain_rate"]["numerator"], 25);
        assert_eq!(v["DID_SDID"][0]["DID"], "0x41");
        assert_eq!(v["DID_SDID"][0]["SDID"], "0x07");
        assert!(v.get("frame_width").is_none(), "keine Video-Felder");
        assert_eq!(Source::new_data("s", "ANC", "d").format, FORMAT_DATA);
    }
}

#[cfg(test)]
mod port_tag_tests {
    use super::*;

    #[test]
    fn port_tags_tragen_rolle_und_nummer() {
        let t = port_tags("mix-out", 3);
        assert_eq!(t[PORT_TAG], vec!["mix-out".to_string()]);
        assert_eq!(t[PORT_INDEX_TAG], vec!["3".to_string()]);
    }
}
