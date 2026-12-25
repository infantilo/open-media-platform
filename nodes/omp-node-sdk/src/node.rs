//! Hoher-Level-Einstiegspunkt des SDK: verbindet Descriptor-HTTP-Server
//! (`server`), IS-04-Registrierung+Heartbeat und NATS-Health-Publisher
//! (`health`) zu dem Lifecycle, den jeder Node braucht — Rust-Pendant zu
//! `main()` im Go-Mock-Node (`nodes/mock/main.go`), als wiederverwendbare
//! Funktion statt kopierbarem Beispielcode.
//!
//! `start()` gibt sofort ein [`NodeHandle`] zurück und hält
//! Registrierung/Heartbeat/Health-Publish als Hintergrund-Task am Laufen —
//! nötig, damit Nodes mit eigener Nutzlast (z. B. der Playout-Node mit
//! seiner GStreamer-Pipeline, `UMSETZUNG.md` C2) nebenläufig arbeiten und
//! zusätzliche Events (z. B. Alarme) über dieselbe NATS-Verbindung
//! veröffentlichen können. `run()` bleibt als einfacher Wrapper für Nodes
//! ohne eigene Nutzlast (z. B. `examples/hello_node.rs`).

use std::collections::HashMap;
use std::error::Error;
use std::sync::Arc;
use std::time::Duration;

use serde_json::Value;

use crate::health;
use crate::is04::{
    self, AudioFlow, DataFlow, Device, Flow, FlowResource, HeartbeatError, INSTANCE_TAG, NodeResource,
    Receiver, RegistryClient, Sender, Source,
};
use crate::server::{self, ParamStore};

type BoxError = Box<dyn Error + Send + Sync>;

/// Heartbeat-/Health-Publish-Intervall — wie beim Mock-Node (`UMSETZUNG.md`
/// A7: "alle 5s"), deutlich unter `registration_expiry_interval` (60s,
/// `deploy/nmos/registry.json`).
const HEARTBEAT_INTERVAL: Duration = Duration::from_secs(5);
const REGISTER_RETRY_INTERVAL: Duration = Duration::from_secs(2);

/// Konfiguration eines Nodes: Label, Netzwerk-Adresse, Senders/Receivers,
/// Adressen von Registry und NATS.
pub struct NodeConfig {
    pub label: String,
    pub host: String,
    pub port: u16,
    pub registry_url: String,
    pub nats_url: String,
    pub senders: Vec<SenderSpec>,
    pub receivers: Vec<ReceiverSpec>,
    /// Setzt den IS-04-Node-Tag `urn:x-omp:instance` (`UMSETZUNG.md` C8):
    /// vom Instanz-Launcher über `OMP_INSTANCE_ID` vorgegeben, damit der
    /// Orchestrator eine laufende Instanz mit dem passenden Registry-
    /// Node korrelieren kann, ohne Ports zu kennen. `None` bei manuell
    /// (nicht über den Launcher) gestarteten Nodes.
    pub instance_id: Option<String>,
    /// Bereitschafts-Quelle für das "media-ready"-Signal im Health-Status
    /// (`ARCHITECTURE.md` §5 Punkt 6, `UMSETZUNG.md` D5-prep) — bewusst
    /// ohne Default, jeder Node muss sich explizit einordnen (s.
    /// [`MediaReadySource`]).
    pub media_ready: MediaReadySource,
}

/// Beschreibt einen einzelnen Sender. `id`/`manifest_href` sind optional:
/// ohne beides verhält sich ein Sender wie bisher (auto-generierte ID,
/// kein Manifest). Nodes, die ihre eigene Sender-ID vorab kennen müssen
/// (z. B. um `manifest_href` auf einen von der ID abhängigen Pfad wie
/// `.../senders/<id>/transportfile` zu setzen, `UMSETZUNG.md` C3), geben
/// `id` selbst vor (`crate::idgen::new_v4()`) statt es generieren zu
/// lassen. `transport` überschreibt den Default (RTP) — z. B.
/// `is04::TRANSPORT_MXL`. `flow` registriert zusätzlich eine Source+Flow
/// und setzt `flow_id` auf dem Sender (`UMSETZUNG.md` C4: Flow-UUID ==
/// MXL-`flow-id`-Konvention — `FlowSpec.id` sollte daher die tatsächliche
/// MXL-`flow-id` des Nodes sein, nicht separat generiert werden).
#[derive(Default)]
pub struct SenderSpec {
    pub id: Option<String>,
    pub manifest_href: Option<String>,
    pub transport: Option<String>,
    pub flow: Option<FlowSpec>,
    /// Überschreibt das generische `"<NodeLabel> Sender <n>"` (Nutzerfund
    /// 2026-07-16: an einer Kachel mit mehreren gleichartigen Ports — z. B.
    /// einem Bildmischer-Programm-/Vorschau-Ausgang oder `omp-ograf`s
    /// Fill-/Key-Sendern — ließ sich von außen nicht erkennen, welcher
    /// Port welches Signal führt). `None` verhält sich unverändert wie
    /// bisher.
    pub label: Option<String>,
    /// IS-04-Tags für diesen Sender (`is04::Sender::tags` direkt
    /// durchgereicht) — z. B. `urn:x-nmos:tag:grouphint/v1.0` (Kapitel 15
    /// Teil 2, docs/END-GOAL-FEATURES.md §15.3b/§15.4): gegen die echte
    /// AMWA-NMOS-Parameter-Registry verifiziertes Format
    /// `"<group-name>:<role-in-group>[:<group-scope>]"`, laut Spec nur
    /// für Sender/Receiver definiert (nicht Flow/Source, trotz
    /// abweichender Doku-Formulierung — s. `docs/decisions.md`). Leer
    /// (Default) verhält sich unverändert wie bisher.
    pub tags: HashMap<String, Vec<String>>,
    /// Halbbild-Quelle (Top Field First): die IS-04-Flow-Ressource meldet `interlaced_tff` statt `progressive`
    /// (nur für `FlowSpec::Video` relevant). Default `false`.
    pub interlaced_tff: bool,
    /// Echte Kanalbeschriftung der IS-04-Audio-Source (`source_audio.channels[]`, Kap. 107); `None` (oder falsche Länge) =
    /// generische „Channel n“. Nur bei `FlowSpec::Audio` relevant.
    pub audio_channels: Option<Vec<is04::SourceChannel>>,
}

/// Flow-Angaben für einen MXL-Sender (`SenderSpec::flow`), Video **oder**
/// Audio — zwei Varianten statt eines gemeinsamen Felderbags, weil die
/// IS-04-Pflichtfelder für Video (`frame_width`/`grain_rate`/…) und Audio
/// (`sample_rate`/`bit_depth`/…) sich nicht überschneiden (s.
/// `is04::Flow` vs. `is04::AudioFlow`). `id` sollte die MXL-`flow-id` des
/// schreibenden Nodes sein (Konvention Flow-UUID == MXL-flow-id,
/// `UMSETZUNG.md` C4) — ohne `id` wird eine neue UUID generiert, die dann
/// selbst als MXL-`flow-id` verwendet werden muss.
pub enum FlowSpec {
    Video {
        id: Option<String>,
        frame_width: u32,
        frame_height: u32,
        grain_rate_numerator: u32,
        grain_rate_denominator: u32,
    },
    /// `media_type`/`bit_depth` folgen `omp_mediaio::mxl`s Audio-
    /// Konvention (`"audio/float32"`/32) — hier trotzdem als Argumente
    /// statt hartkodiert, damit ein künftiger Node mit anderem PCM-Format
    /// (z. B. `audio/L24`) `is04::AudioFlow` nicht duplizieren muss.
    Audio {
        id: Option<String>,
        sample_rate_numerator: u32,
        channel_count: u32,
        media_type: String,
        bit_depth: u32,
        /// Wie `id`, aber für die zugehörige IS-04-Source statt den Flow
        /// (`UMSETZUNG.md` D17): ein Node, der die Source-UUID vorab
        /// kennen muss (z. B. für `channelmapping::OutputSpec::
        /// source_id`, das mit der tatsächlich registrierten Source
        /// übereinstimmen MUSS, `docs/Interoperability - NMOS
        /// IS-04.md`), gibt sie selbst vor statt sie generieren zu
        /// lassen — gleiches Henne-Ei-Muster wie `SenderSpec::id`.
        /// `None` verhält sich unverändert wie bisher (neue UUID).
        source_id: Option<String>,
    },
    /// Ancillary-Daten (`video/smpte291`, Kapitel 37): Bildrate des Daten-Flows, `did_sdid` = enthaltene Pakettypen.
    Data { id: Option<String>, grain_rate_numerator: u32, grain_rate_denominator: u32, did_sdid: Vec<(u8, u8)> },
    /// Steuerdaten-Leitung ([`crate::datalink`]), z. B. PTZ.
    Control { id: Option<String>, media_type: String },
}

impl FlowSpec {
    fn kind(&self) -> &'static str {
        match self {
            FlowSpec::Video { .. } => "Video",
            FlowSpec::Audio { .. } => "Audio",
            FlowSpec::Data { .. } | FlowSpec::Control { .. } => "Data",
        }
    }

    fn id(&self) -> &Option<String> {
        match self {
            FlowSpec::Video { id, .. } => id,
            FlowSpec::Audio { id, .. } => id,
            FlowSpec::Data { id, .. } | FlowSpec::Control { id, .. } => id,
        }
    }
}

/// Beschreibt einen einzelnen Receiver. `id` optional wie bei
/// [`SenderSpec`]: Nodes, die vorab eine eigene IS-05-Receiver-Connection-
/// API dafür anbieten müssen (z. B. `omp-viewer`, `UMSETZUNG.md` C6, über
/// `crate::connection::ReceiverConnection`), geben `id` selbst vor
/// (`crate::idgen::new_v4()`), damit sie den `ReceiverConnection`-Endpoint
/// vor dem Aufruf von `start()` unter der endgültigen ID verdrahten
/// können — gleiches Henne-Ei-Problem wie bei `SenderSpec::id`/
/// `manifest_href`. `transport`/`media_types` überschreiben die RTP-
/// Defaults (z. B. `is04::TRANSPORT_MXL` + `["video/v210"]`).
#[derive(Default)]
pub struct ReceiverSpec {
    pub id: Option<String>,
    pub transport: Option<String>,
    pub media_types: Option<Vec<String>>,
    /// S. `SenderSpec::label` — gleiche Begründung, gleiches Verhalten bei
    /// `None`.
    pub label: Option<String>,
    /// IS-04-Tags der Senke (`is04::Receiver::tags` direkt durchgereicht),
    /// z. B. `urn:x-omp:tags` = `["role.commentator"]` für die tag-basierte
    /// Schaltung (X/Y-Panel). Leer (Default) verhält sich wie bisher.
    pub tags: HashMap<String, Vec<String>>,
}

/// Bereitschafts-Quelle für das „media-ready"-Signal aus dem Node-Contract
/// (`ARCHITECTURE.md` §5 Punkt 6, `UMSETZUNG.md` D5-prep): ergänzt den
/// bestehenden Health-Status ("Prozess lebt und ist registriert") um
/// "produziert/konsumiert tatsächlich Medien" — Grundlage für die
/// Betriebsbereitschafts-Prüfung einer Make-before-break-Migration (§6.1
/// Punkt 3), noch nicht Teil dieses Schritts.
///
/// Drei bewusst unterschiedene Fälle statt eines einzelnen `Option<Probe>`
/// mit `None` als Default: ein still auf `true` fallender Default für
/// Nodes ohne verdrahtete Erkennung würde eine Bereitschaft vortäuschen,
/// die nicht geprüft wurde — genau das soll dieses Signal verhindern
/// (`docs/decisions.md`, D5-prep).
pub enum MediaReadySource {
    /// Der Node hat kein Medien-I/O (z. B. ein reiner Control-Plane-Node
    /// wie `omp-playout-automation` — `senders`/`receivers` leer) — gilt
    /// per Definition sofort als bereit, es gibt nichts abzuwarten.
    NotApplicable,
    /// Der Node hat Medien-I/O, aber noch keine Bereitschafts-Probe
    /// verdrahtet (dokumentierte Folgearbeit) — meldet konservativ nie
    /// "bereit", statt eine ungeprüfte Bereitschaft vorzutäuschen.
    Unknown,
    /// Bereitschaft wird bei jedem Health-Tick über die gegebene Funktion
    /// abgefragt (z. B. "mindestens ein echter Medien-Buffer ist durch die
    /// Pipeline geflossen").
    Probe(Arc<dyn Fn() -> bool + Send + Sync>),
}

impl MediaReadySource {
    fn is_ready(&self) -> bool {
        match self {
            MediaReadySource::NotApplicable => true,
            MediaReadySource::Unknown => false,
            MediaReadySource::Probe(probe) => probe(),
        }
    }
}

/// Gemeinsamer, veränderlicher Registrierungszustand zwischen dem
/// Heartbeat-Task und [`NodeHandle::add_receiver`]/[`NodeHandle::
/// remove_receiver`] (2026-08-06, `omp-viewer`s dynamische Audio-
/// Eingänge — erste Node in OMP, die Empfänger nach `start()` noch
/// hinzufügt/entfernt, statt sie einmalig aus `NodeConfig::receivers`
/// abzuleiten). `node`/`sources`/`flows`/`senders` bleiben nach `start()`
/// unverändert (kein Node braucht bisher dynamische Sender/Flows) — nur
/// `device` (dessen `receivers`-Liste referenziert werden muss) und
/// `receivers` selbst wandern hier rein, alles andere bleibt wie bisher
/// direkt in `heartbeat_loop` gefangen.
struct RegisteredReceivers {
    device: Device,
    receivers: Vec<Receiver>,
    /// Per [`NodeHandle::add_sender`] nach `start()` hinzugefügte Sender
    /// samt zugehöriger Source/Flow (2026-09-30).
    extra_senders: Vec<ExtraSender>,
    /// Grouphint-Rollen der beim Start angelegten Sender (für eindeutige Rollen nachträglicher Sender).
    sender_roles: Vec<String>,
}

struct ExtraSender {
    sender: Sender,
    source: Option<Source>,
    flow: Option<FlowResource>,
}

/// Griff auf einen laufenden Node: Identität + (falls NATS erreichbar war)
/// die Möglichkeit, zusätzliche Events wie Alarme zu veröffentlichen.
#[derive(Clone)]
pub struct NodeHandle {
    pub node_id: String,
    /// Der tatsächlich gebundene Port (`UMSETZUNG.md` D17) — bei
    /// `NodeConfig::port == 0` (Instanz-Launcher, s. `start()`-Doku
    /// unten) vom OS zugewiesen und daher erst NACH dem Binden bekannt.
    /// Erste Nutzung: `omp-aes67-gateway` kündigt seine IS-08-Channel-
    /// Mapping-API mit dem echten Port an (`add_device_control`), nicht
    /// dem ggf. bedeutungslosen `NodeConfig::port` von 0.
    pub port: u16,
    publisher: Option<Arc<health::Publisher>>,
    registry: RegistryClient,
    label: String,
    shared_receivers: Arc<std::sync::Mutex<RegisteredReceivers>>,
    liveness: Arc<crate::liveness::LivenessMonitor>,
    kpis: Arc<crate::kpi::RateKpis>,
    net: Arc<std::sync::Mutex<Option<serde_json::Value>>>,
    clocks: Arc<std::sync::Mutex<Option<Vec<serde_json::Value>>>>,
    problems: Problems,
    /// Quellen, die dieser Node gerade auf Sendung hat; `None`, solange er nie Tally gesendet hat (kein Geber).
    tally_on: Arc<std::sync::Mutex<Option<std::collections::BTreeSet<String>>>>,
}

/// Anstehende Probleme je Port-ID (leer = ganzer Node).
type Problems = Arc<std::sync::Mutex<std::collections::BTreeMap<String, String>>>;

/// Abstand der Zustandsmeldung eines Tally-Gebers (`omp.tallystate.<geber>`).
const TALLY_STATE_INTERVAL: std::time::Duration = std::time::Duration::from_secs(10);

/// Führt die Menge der auf Sendung stehenden Quellen nach.
fn remember_tally(set: &mut Option<std::collections::BTreeSet<String>>, target: &str, on: bool) {
    let set = set.get_or_insert_with(Default::default);
    if on {
        set.insert(target.to_string());
    } else {
        set.remove(target);
    }
}

impl NodeHandle {
    /// Registriert einen Node-internen Worker-Thread für die generische
    /// Liveness-Überwachung (`docs/decisions.md` Nachtrag 123: Bug-Klasse
    /// "Thread stirbt still, Prozess/Health melden trotzdem weiter
    /// 'ok'"). `counter` muss der Worker selbst bei JEDEM
    /// Schleifendurchlauf erhöhen (z. B. `omp_mediaio::mxl::
    /// MxlAudioInput::heartbeat_handle()`), unabhängig davon, ob dabei
    /// Daten flossen — s. `liveness`-Moduldoku. Rein additiv: ein Node,
    /// der dies nie aufruft, verhält sich unverändert (`status` bleibt
    /// immer `"ok"`).
    pub fn register_worker(
        &self,
        name: impl Into<String>,
        counter: Arc<std::sync::atomic::AtomicU64>,
    ) {
        self.liveness.register(name, counter);
    }

    /// Kehrseite von `register_worker` — aufrufen, wenn ein Worker
    /// absichtlich beendet wird (sonst meldet `status` ihn ab dann für
    /// immer fälschlich als hängend).
    pub fn unregister_worker(&self, name: &str) {
        self.liveness.unregister(name);
    }

    /// Meldet eine Rate als Kennzahl (Audit M7, [`crate::kpi`]): `counter` zählt Ereignisse (z. B. erzeugte Bilder) und muss nur monoton steigen; der
    /// Health-Takt veröffentlicht daraus `kpis[name]` = Ereignisse je Sekunde, der Orchestrator zeigt Mittel/Minimum im Health-Tab.
    pub fn register_rate_kpi(&self, name: impl Into<String>, counter: Arc<std::sync::atomic::AtomicU64>) {
        self.kpis.register(name, counter);
    }

    /// Netz-Messwerte, die der nächste Health-Takt im Feld `net` mitschickt.
    pub fn set_net_health(&self, value: serde_json::Value) {
        *self.net.lock().expect("lock poisoned") = Some(value);
    }

    /// IS-04 `clocks` des Node-Eintrags ersetzen; wirkt mit dem nächsten Heartbeat (Neuregistrierung).
    pub fn set_clocks(&self, clocks: Vec<serde_json::Value>) {
        *self.clocks.lock().expect("lock poisoned") = Some(clocks);
    }

    pub fn unregister_rate_kpi(&self, name: &str) {
        self.kpis.unregister(name);
    }

    /// Setzt (`Some`) oder löscht (`None`) ein anstehendes Problem eines Ein-/Ausgangs (`port` = dessen ID, leer = ganzer Node).
    /// Anders als [`publish_alert`](Self::publish_alert) bleibt es sichtbar (Kachel, Leitung, Alarme, Diagnose), bis der Node
    /// es löscht. Ein neues oder geändertes Problem löst zusätzlich einen Alarm aus.
    pub async fn set_problem(&self, port: &str, message: Option<String>) {
        let message = message.map(|m| crate::errcode::tag(&m).to_string());
        let changed = {
            let mut problems = self.problems.lock().expect("lock poisoned");
            match &message {
                Some(m) => problems.insert(port.to_string(), m.clone()).as_ref() != Some(m),
                None => {
                    problems.remove(port);
                    false
                }
            }
        };
        if changed && let Some(m) = message {
            self.publish_alert(m).await;
        }
    }

    /// Veröffentlicht einen Alarm auf `omp.alert.<node_id>` (z. B. bei
    /// einem Pipeline-Fehler, `UMSETZUNG.md` C2). Kein NATS verbunden ⇒
    /// stiller No-Op, nur eine Log-Zeile — Alarme sind Zusatzinformation,
    /// kein Ersatz für den Health-Mechanismus.
    pub async fn publish_alert(&self, message: impl Into<String>) {
        let Some(publisher) = &self.publisher else {
            eprintln!(
                "omp-node-sdk: alert dropped (no nats connection): {}",
                message.into()
            );
            return;
        };
        let alert = health::Alert { node_id: self.node_id.clone(), message: message.into(), kind: None, state: None, severity: None, line: None };
        if let Err(e) = publisher.publish_alert(&alert).await {
            eprintln!("omp-node-sdk: alert publish failed: {e}");
        }
    }

    /// Wie [`publish_alert`](Self::publish_alert) mit strukturierten Angaben (Art, Zustand `raised`/`cleared`, Schweregrad, Leitung),
    /// damit Empfänger Eintritt und Ende eines Alarms zuordnen können (Kapitel 106.13c).
    pub async fn publish_alert_ex(&self, kind: &str, state: &str, severity: &str, line: &str, message: impl Into<String>) {
        let Some(publisher) = &self.publisher else {
            eprintln!("omp-node-sdk: alert dropped (no nats connection): {kind} {state}");
            return;
        };
        let alert = health::Alert {
            node_id: self.node_id.clone(),
            message: message.into(),
            kind: Some(kind.to_string()),
            state: Some(state.to_string()),
            severity: Some(severity.to_string()),
            line: if line.is_empty() { None } else { Some(line.to_string()) },
        };
        if let Err(e) = publisher.publish_alert(&alert).await {
            eprintln!("omp-node-sdk: alert publish failed: {e}");
        }
    }

    /// Veröffentlicht ein Tally-Event auf `omp.tally.<target_node_id>`
    /// (`UMSETZUNG.md` C10) — anders als `publish_alert` gilt das Event
    /// nicht dem eigenen Node, sondern der Kachel `target_node_id` (z. B.
    /// dem gerade auf Programm geschalteten Quell-Node). Kein NATS
    /// verbunden ⇒ stiller No-Op wie bei `publish_alert`.
    pub async fn publish_tally(&self, target_node_id: &str, on: bool) {
        // Vor dem Senden merken: die Zustandsmeldung heilt so auch ein verlorenes Ereignis.
        remember_tally(&mut self.tally_on.lock().expect("lock poisoned"), target_node_id, on);
        let Some(publisher) = &self.publisher else {
            eprintln!("omp-node-sdk: tally dropped (no nats connection): {target_node_id} on={on}");
            return;
        };
        if let Err(e) = publisher.publish_tally(target_node_id, on, Some(&self.node_id)).await {
            eprintln!("omp-node-sdk: tally publish failed: {e}");
        }
    }

    /// Veröffentlicht eine JSON-Nachricht auf `subject` (Ereignisse eigener Node-Typen, z. B.
    /// `omp.gpio.<node_id>.in.<pin>`). Kein NATS verbunden ⇒ `false`, sonst Ergebnis des Sendens.
    pub async fn publish_json(&self, subject: String, payload: &Value) -> bool {
        let Some(publisher) = &self.publisher else { return false };
        match publisher.publish_json(subject, payload).await {
            Ok(()) => true,
            Err(e) => {
                eprintln!("omp-node-sdk: event publish failed: {e}");
                false
            }
        }
    }

    /// Eigene Node-ID (für Betreffzeilen eigener Ereignisse).
    pub fn node_id(&self) -> &str {
        &self.node_id
    }

    /// Veröffentlicht ein `ItemEnded`-Event auf
    /// `omp.player.<node_id>.itemEnded` (K2-Teil-1) — gilt dem eigenen
    /// Node (anders als `publish_tally`), gleiches No-Op-Verhalten ohne
    /// NATS-Verbindung wie `publish_alert`.
    pub async fn publish_item_ended(&self, item_id: &str) {
        let Some(publisher) = &self.publisher else {
            eprintln!("omp-node-sdk: itemEnded dropped (no nats connection): {item_id}");
            return;
        };
        if let Err(e) = publisher.publish_item_ended(&self.node_id, item_id).await {
            eprintln!("omp-node-sdk: itemEnded publish failed: {e}");
        }
    }
}

/// Baut Sender + (falls `spec.flow` gesetzt) Source + Flow aus einer
/// [`SenderSpec`] — gemeinsame Logik von `start()` und
/// [`NodeHandle::add_sender`] (2026-09-30, dynamische Audio-Gruppen von
/// `omp-mxf-player-direct`).
fn build_sender_parts(
    id: &str,
    i: usize,
    kind_ordinal: usize,
    spec: &SenderSpec,
    device_id: &str,
    node_label: &str,
    taken_roles: &[String],
) -> (Sender, Option<Source>, Option<FlowResource>) {
    let mut source_out: Option<Source> = None;
    let mut flow_out: Option<FlowResource> = None;
            let label = spec
                .label
                .clone()
                .unwrap_or_else(|| format!("{} Sender {}", node_label, i + 1));
            let mut sender = Sender::new(id, &label, device_id);
            sender.manifest_href = spec.manifest_href.clone();
            sender.tags = spec.tags.clone();
            if let Some(transport) = &spec.transport {
                sender.transport = transport.clone();
            }
            if sender.transport == is04::TRANSPORT_MXL {
                sender.interface_bindings.clear();
            }
            if let Some(flow_spec) = &spec.flow {
                let source_id = match flow_spec {
                    FlowSpec::Audio {
                        source_id: Some(id),
                        ..
                    } => id.clone(),
                    _ => crate::idgen::new_v4(),
                };
                let flow_id = flow_spec.id().clone().unwrap_or_else(crate::idgen::new_v4);
                match flow_spec {
                    FlowSpec::Video {
                        frame_width,
                        frame_height,
                        grain_rate_numerator,
                        grain_rate_denominator,
                        ..
                    } => {
                        source_out = Some(Source::new_video(&source_id, &label, device_id));
                        let mut flow = Flow::new_video(
                            &flow_id,
                            &label,
                            device_id,
                            &source_id,
                            *frame_width,
                            *frame_height,
                            *grain_rate_numerator,
                            *grain_rate_denominator,
                        );
                        if spec.interlaced_tff {
                            flow.interlace_mode = "interlaced_tff".to_string();
                        }
                        flow_out = Some(FlowResource::Video(flow));
                    }
                    FlowSpec::Audio {
                        sample_rate_numerator,
                        channel_count,
                        media_type,
                        bit_depth,
                        ..
                    } => {
                        let mut audio_source = Source::new_audio(&source_id, &label, device_id, *channel_count);
                        if let Some(ch) = spec.audio_channels.as_ref().filter(|c| c.len() == *channel_count as usize) {
                            audio_source.channels = Some(ch.clone());
                        }
                        source_out = Some(audio_source);
                        flow_out = Some(FlowResource::Audio(AudioFlow::new(
                            &flow_id,
                            &label,
                            device_id,
                            &source_id,
                            *sample_rate_numerator,
                            media_type,
                            *bit_depth,
                        )));
                    }
                    FlowSpec::Control { media_type, .. } => {
                        source_out = Some(Source::new_data(&source_id, &label, device_id));
                        let mut flow = DataFlow::new(&flow_id, &label, device_id, &source_id, 25, 1, vec![]);
                        flow.media_type = media_type.clone();
                        flow_out = Some(FlowResource::Data(flow));
                    }
                    FlowSpec::Data { grain_rate_numerator, grain_rate_denominator, did_sdid, .. } => {
                        source_out = Some(Source::new_data(&source_id, &label, device_id));
                        flow_out = Some(FlowResource::Data(DataFlow::new(&flow_id, &label, device_id, &source_id, *grain_rate_numerator, *grain_rate_denominator, did_sdid.clone())));
                    }
                }
                sender.flow_id = Some(flow_id);
                // Natural Group (BCP-002-01): jeder Sender mit Flow, der keinen eigenen
                // Grouphint mitbringt, gehört zur Gruppe seiner Instanz — so erscheinen
                // Video/Audio/ANC eines Nodes zusammen. Nodes mit eigenen Rollen
                // (`high`/`low`/`audio`) bleiben unberührt.
                if !sender.tags.contains_key(crate::group::GROUPHINT_TAG) {
                    if let Some(group) = crate::group::from_env() {
                        let role = crate::group::unique_role(
                            crate::group::auto_role(flow_spec.kind(), spec.label.as_deref(), kind_ordinal, node_label),
                            taken_roles,
                        );
                        sender.tags.insert(crate::group::GROUPHINT_TAG.to_string(), vec![format!("{group}:{role}")]);
                    }
                }
            }
    (sender, source_out, flow_out)
}

/// Baut ein einzelnes `Receiver`-Resource aus einer [`ReceiverSpec`] —
/// gemeinsame Logik von `start()` (einmalig aus `NodeConfig::receivers`)
/// und [`NodeHandle::add_receiver`] (2026-08-06, nach `start()` zur
/// Laufzeit). `label_index` speist nur den generischen Fallback-Namen
/// ("<Label> Receiver <n>"), keine Identität.
fn build_receiver(
    id: &str,
    label_index: usize,
    spec: &ReceiverSpec,
    device_id: &str,
    node_label: &str,
    taken_roles: &[String],
) -> Receiver {
    let label = spec
        .label
        .clone()
        .unwrap_or_else(|| format!("{node_label} Receiver {}", label_index + 1));
    let mut receiver = Receiver::new(id, &label, device_id);
    receiver.tags = spec.tags.clone();
    if let Some(transport) = &spec.transport {
        receiver.transport = transport.clone();
    }
    if let Some(media_types) = &spec.media_types {
        receiver.caps.media_types = media_types.clone();
        // Live gefunden (Kapitel 19 Teil 3, `docs/decisions.md`):
        // `Receiver::new` setzt `format` fest auf `FORMAT_VIDEO`,
        // unabhängig von `media_types` — inkonsistent zu
        // `caps.media_types` und von der Registry mit HTTP 400
        // abgelehnt, sobald ein Node einen Audio-Receiver mit eigenen
        // `media_types` deklariert. `format` muss zum tatsächlichen
        // Medientyp passen, nicht am Video-Default kleben bleiben.
        if let Some(first) = media_types.first() {
            if first.starts_with("audio/") {
                receiver.format = is04::FORMAT_AUDIO.to_string();
            } else if first == "video/smpte291" || first.starts_with("application/") {
                // Ancillary-Daten (ST 291) tragen den Registry-Typ „data“, auch wenn der Medientyp mit „video/“ beginnt.
                receiver.format = is04::FORMAT_DATA.to_string();
            } else if first.starts_with("video/") {
                receiver.format = is04::FORMAT_VIDEO.to_string();
            }
        }
    }
    if receiver.transport == is04::TRANSPORT_MXL {
        declare_mxl_receiver(&mut receiver);
    }
    // Natural Group (BCP-002-01) gilt auch für Empfänger: ohne eigenen Grouphint gehört der
    // Empfänger zur Gruppe seiner Instanz, die Rolle ist unter den Empfängern eindeutig.
    if !receiver.tags.contains_key(crate::group::GROUPHINT_TAG) {
        if let Some(group) = crate::group::from_env() {
            let kind = match receiver.format.as_str() {
                f if f == is04::FORMAT_AUDIO => "Audio",
                f if f == is04::FORMAT_DATA => "Data",
                _ => "Video",
            };
            let role = crate::group::unique_role(crate::group::auto_role(kind, spec.label.as_deref(), 0, node_label), taken_roles);
            receiver.tags.insert(crate::group::GROUPHINT_TAG.to_string(), vec![format!("{group}:{role}")]);
        }
    }
    receiver
}

/// BCP-007-03 für MXL-Receiver: keine Netzschnittstellen, Fähigkeiten als `constraint_sets` mit `version` (BCP-004-01).
fn declare_mxl_receiver(receiver: &mut Receiver) {
    receiver.interface_bindings.clear();
    // `video/raw` ist der RTP-Vorgabewert; MXL-Bild ist `video/v210`.
    if receiver.caps.media_types == ["video/raw"] {
        receiver.caps.media_types = vec!["video/v210".to_string()];
    }
    receiver.caps.constraint_sets = Some(vec![serde_json::json!({"urn:x-nmos:cap:format:media_type": {"enum": receiver.caps.media_types}})]);
    receiver.caps.version = Some(receiver.version.clone());
}

impl NodeHandle {
    /// Registriert einen zusätzlichen Sender (samt Source/Flow) **nach**
    /// `start()` — Gegenstück zu [`add_receiver`](Self::add_receiver),
    /// erste Nutzung `omp-mxf-player-direct` (2026-09-30: Audio-Ausgangs-
    /// gruppen zur Laufzeit anlegen/löschen). Device + Sender werden
    /// sofort registriert und vom Heartbeat-Task ab jetzt mitgeführt.
    pub async fn add_sender(&self, spec: SenderSpec) -> Result<Sender, BoxError> {
        let id = spec.id.clone().unwrap_or_else(crate::idgen::new_v4);
        let (sender, source, flow, device_snapshot) = {
            let mut shared = self.shared_receivers.lock().expect("lock poisoned");
            let index = shared.device.senders.len();
            let taken: Vec<String> = shared.sender_roles.iter().cloned().chain(shared.extra_senders.iter().filter_map(|e| crate::group::role_of(&e.sender.tags))).collect();
            let (sender, source, flow) = build_sender_parts(&id, index, 0, &spec, &shared.device.id, &self.label, &taken);
            crate::connection::register_default_sender(&id, spec.transport.as_deref());
            crate::connection::note_sender_flow(&id, sender.flow_id.as_deref());
            crate::ncp::add_resource(true, &id);
            shared.device.senders.push(id.clone());
            shared.device.version = is04::now_version();
            shared.extra_senders.push(ExtraSender { sender: sender.clone(), source: source.clone(), flow: flow.clone() });
            (sender, source, flow, shared.device.clone())
        };
        let registry = self.registry.clone();
        let sender_for_register = sender.clone();
        tokio::task::spawn_blocking(move || -> Result<(), is04::RegisterError> {
            registry.register("device", &device_snapshot)?;
            if let Some(source) = &source {
                registry.register("source", source)?;
            }
            if let Some(flow) = &flow {
                registry.register("flow", flow)?;
            }
            registry.register("sender", &sender_for_register)?;
            Ok(())
        })
        .await??;
        Ok(sender)
    }

    /// Entfernt einen per [`add_sender`](Self::add_sender) hinzugefügten
    /// Sender samt Flow und Source wieder (idempotent).
    pub async fn remove_sender(&self, sender_id: &str) -> Result<(), BoxError> {
        let (removed, device_snapshot) = {
            let mut shared = self.shared_receivers.lock().expect("lock poisoned");
            let removed = shared
                .extra_senders
                .iter()
                .position(|e| e.sender.id == sender_id)
                .map(|pos| shared.extra_senders.remove(pos));
            shared.device.senders.retain(|id| id != sender_id);
            crate::connection::unregister_default_sender(sender_id);
            shared.device.version = is04::now_version();
            (removed, shared.device.clone())
        };
        let registry = self.registry.clone();
        let sender_id = sender_id.to_string();
        tokio::task::spawn_blocking(move || -> Result<(), BoxError> {
            registry.deregister_resource("senders", &sender_id).map_err(|e| -> BoxError { e.into() })?;
            if let Some(removed) = removed {
                if let Some(flow) = &removed.flow {
                    registry.deregister_resource("flows", flow.id()).map_err(|e| -> BoxError { e.into() })?;
                }
                if let Some(source) = &removed.source {
                    registry.deregister_resource("sources", &source.id).map_err(|e| -> BoxError { e.into() })?;
                }
            }
            registry.register("device", &device_snapshot)?;
            Ok(())
        })
        .await??;
        Ok(())
    }

    /// Registriert einen zusätzlichen Receiver **nach** `start()` — erste
    /// Nutzung in OMP (2026-08-06, `omp-viewer`s dynamische Audio-
    /// Eingänge: "wie viele Meter ich sehen will, ist eine Operator-
    /// Entscheidung zur Laufzeit, keine Startkonfiguration"). Jeder
    /// andere Node bleibt unverändert bei der statischen
    /// `NodeConfig::receivers`-Liste aus `start()` — dieser Pfad ist rein
    /// additiv, keine bestehende Nutzung ändert sich.
    ///
    /// Registriert den neuen Receiver UND das aktualisierte Device
    /// (dessen `receivers`-Liste ihn jetzt referenzieren muss) sofort
    /// (nicht erst beim nächsten Heartbeat-Tick, für zügige Sichtbarkeit
    /// im Flow-Editor) und trägt ihn in die geteilte Liste ein, die der
    /// Heartbeat-Task ab jetzt mit am Leben hält.
    pub async fn add_receiver(&self, spec: ReceiverSpec) -> Result<Receiver, BoxError> {
        let id = spec.id.clone().unwrap_or_else(crate::idgen::new_v4);
        let (receiver, device_snapshot) = {
            let mut shared = self.shared_receivers.lock().expect("lock poisoned");
            let label_index = shared.receivers.len();
            let taken: Vec<String> = shared.receivers.iter().filter_map(|r| crate::group::role_of(&r.tags)).collect();
            let receiver = build_receiver(&id, label_index, &spec, &shared.device.id, &self.label, &taken);
            crate::ncp::add_resource(false, &receiver.id);
            shared.receivers.push(receiver.clone());
            shared.device.receivers.push(id.clone());
            shared.device.version = is04::now_version();
            (receiver, shared.device.clone())
        };

        let registry = self.registry.clone();
        let receiver_for_register = receiver.clone();
        tokio::task::spawn_blocking(move || -> Result<(), is04::RegisterError> {
            registry.register("device", &device_snapshot)?;
            registry.register("receiver", &receiver_for_register)?;
            Ok(())
        })
        .await??;

        Ok(receiver)
    }

    /// Entfernt einen per [`add_receiver`](Self::add_receiver) hinzugefügten
    /// Receiver wieder — deregistriert ihn bei der Registry und
    /// aktualisiert das Device (dessen `receivers`-Liste ihn nicht mehr
    /// referenzieren darf, sonst meldet die Registry ein Device mit einem
    /// toten Receiver-Verweis). Kein Fehler, wenn `receiver_id` unbekannt
    /// ist (idempotent, gleiche Linie wie `RegistryClient::deregister_node`).
    pub async fn remove_receiver(&self, receiver_id: &str) -> Result<(), BoxError> {
        let device_snapshot = {
            let mut shared = self.shared_receivers.lock().expect("lock poisoned");
            crate::ncp::remove_resource(receiver_id);
            shared.receivers.retain(|r| r.id != receiver_id);
            shared.device.receivers.retain(|id| id != receiver_id);
            shared.device.version = is04::now_version();
            shared.device.clone()
        };

        let registry = self.registry.clone();
        let id = receiver_id.to_string();
        tokio::task::spawn_blocking(move || -> Result<(), BoxError> {
            registry
                .deregister_receiver(&id)
                .map_err(|e| -> BoxError { e.into() })?;
            registry.register("device", &device_snapshot)?;
            Ok(())
        })
        .await??;

        Ok(())
    }

    /// Ergänzt das Device um einen weiteren `controls[]`-Eintrag **nach**
    /// `start()` (`UMSETZUNG.md` D17, erste Nutzung: `omp-aes67-gateway`
    /// kündigt seine IS-08-Channel-Mapping-API an, sobald sie unter der
    /// tatsächlich gebundenen Port/Adresse feststeht). Bewusst additiv
    /// wie `add_receiver`/`remove_receiver`, keine Änderung an
    /// `NodeConfig` nötig (das hätte alle ~24 Rust-Node-Aufrufstellen von
    /// `NodeConfig { .. }` betroffen, obwohl nur ein einzelner Node
    /// diesen Schritt braucht). Idempotent bzgl. `control_type` — ein
    /// zweiter Aufruf mit demselben `"type"` ersetzt den vorherigen
    /// Eintrag statt ihn zu duplizieren (ein Node kündigt seine eigene
    /// Control-API üblicherweise genau einmal pro Prozesslauf an, aber
    /// ein versehentlicher zweiter Aufruf soll die Registry-Ressource
    /// nicht mit doppelten Einträgen kaputt machen).
    pub async fn add_device_control(&self, mut control: Value) -> Result<(), BoxError> {
        mark_authorization(&mut control);
        let control_type = control.get("type").cloned();
        let device_snapshot = {
            let mut shared = self.shared_receivers.lock().expect("lock poisoned");
            if control_type.is_some() {
                shared
                    .device
                    .controls
                    .retain(|c| c.get("type") != control_type.as_ref());
            }
            shared.device.controls.push(control);
            shared.device.version = is04::now_version();
            shared.device.clone()
        };

        let registry = self.registry.clone();
        tokio::task::spawn_blocking(move || -> Result<(), BoxError> {
            registry.register("device", &device_snapshot)?;
            Ok(())
        })
        .await??;

        Ok(())
    }
}

/// Baut IS-04-Resources, registriert sie, startet den Descriptor-Server und
/// hält Heartbeat + Health-Publish als Hintergrund-Task am Laufen. `store`
/// ist die einzige Node-spezifische Eingabe. Gibt sofort nach erfolgreicher
/// Erstregistrierung zurück.
pub async fn start(config: NodeConfig, store: Arc<dyn ParamStore>) -> Result<NodeHandle, BoxError> {
    // Audit 2026-10-23 H9: Panics in Hintergrund-Threads dürfen keinen Zombie-Node hinterlassen, s. panicguard.
    crate::panicguard::install();
    // Bug 2026-08-10: "beim Stoppen/Neustarten eines Workflows verlieren
    // viele Nodes ihre UID" — bislang würfelte jeder Prozessstart
    // node_id/device_id komplett neu, auch wenn derselbe Launcher dieselbe
    // Workflow-Rolle nur neu gestartet hat. `OMP_ROLE_SEED` (vom
    // Orchestrator ausschließlich für Workflow-Rollen gesetzt, nie für
    // manuelle Katalog-Starts oder während einer Live-Migration mit
    // parallel weiterlaufender alter Instanz, s. `workflows/service.go`
    // runStart/runRestartRole) macht node_id/device_id über einen
    // Stop/Start-Zyklus hinweg stabil, ohne dass jeder einzelne Node-Typ
    // dafür etwas tun muss. Ohne den Env-Var (unverändertes Verhalten):
    // zufällig wie bisher.
    let role_seed = std::env::var("OMP_ROLE_SEED").ok();
    let node_id = role_seed
        .as_deref()
        .map(|seed| crate::idgen::deterministic_v4(&format!("node:{seed}")))
        .unwrap_or_else(crate::idgen::new_v4);
    let device_id = role_seed
        .as_deref()
        .map(|seed| crate::idgen::deterministic_v4(&format!("device:{seed}")))
        .unwrap_or_else(crate::idgen::new_v4);
    // Sender-/Receiver-IDs mit Seed ebenfalls stabil (Nutzerfund 2026-10-16:
    // Bild-/Tonmischer verlieren Quellbuttons, weil gespeicherte Zustände
    // Sender-IDs fremder Rollen/Workflows referenzieren, die bei jedem Start
    // neu gewürfelt wurden). Index = Position in der SenderSpec-Liste.
    let sender_ids: Vec<String> = config
        .senders
        .iter()
        .enumerate()
        .map(|(i, spec)| {
            spec.id.clone().unwrap_or_else(|| match role_seed.as_deref() {
                Some(seed) => crate::idgen::deterministic_v4(&format!("sender:{seed}:{i}")),
                None => crate::idgen::new_v4(),
            })
        })
        .collect();
    let receiver_ids: Vec<String> = config
        .receivers
        .iter()
        .enumerate()
        .map(|(i, spec)| {
            spec.id.clone().unwrap_or_else(|| match role_seed.as_deref() {
                Some(seed) => crate::idgen::deterministic_v4(&format!("receiver:{seed}:{i}")),
                None => crate::idgen::new_v4(),
            })
        })
        .collect();

    let mut device_res = Device::new(
        &device_id,
        &format!("{} Device", config.label),
        &node_id,
        sender_ids.clone(),
        receiver_ids.clone(),
    );
    let mut sources: Vec<Source> = vec![];
    let mut flows: Vec<FlowResource> = vec![];
    let mut taken_sender_roles: Vec<String> = vec![];
    let senders: Vec<Sender> = sender_ids
        .iter()
        .zip(&config.senders)
        .enumerate()
        .map(|(i, (id, spec))| {
            // Reihenfolge innerhalb der Art (erstes Video heißt „Video“, nicht „Video #1“).
            let ordinal = spec.flow.as_ref().map_or(0, |f| config.senders[..i].iter().filter(|s| s.flow.as_ref().is_some_and(|g| g.kind() == f.kind())).count());
            let (sender, source, flow) = build_sender_parts(id, i, ordinal, spec, &device_id, &config.label, &taken_sender_roles);
            taken_sender_roles.extend(crate::group::role_of(&sender.tags));
            sources.extend(source);
            flows.extend(flow);
            sender
        })
        .collect();
    // Standard-IS-05-Sender-Endpunkte (connection.rs) für alle MXL-Sender, die der Node nicht selbst bedient.
    for (id, spec) in sender_ids.iter().zip(&config.senders) {
        crate::connection::register_default_sender(id, spec.transport.as_deref());
    }
    for sender in &senders {
        crate::connection::note_sender_flow(&sender.id, sender.flow_id.as_deref());
    }
    // IS-10: Schlüssel schon beim Start holen, nicht erst mit der ersten Anfrage.
    let _ = crate::authz::verifier();
    crate::ncp::set_resources(senders.iter().map(|s| s.id.clone()).collect(), receiver_ids.clone());
    let mut taken_receiver_roles: Vec<String> = vec![];
    let receivers: Vec<Receiver> = receiver_ids
        .iter()
        .zip(&config.receivers)
        .enumerate()
        .map(|(i, (id, spec))| {
            let r = build_receiver(id, i, spec, &device_id, &config.label, &taken_receiver_roles);
            taken_receiver_roles.extend(crate::group::role_of(&r.tags));
            r
        })
        .collect();

    let registry = RegistryClient::new(config.registry_url.clone());

    // `config.port == 0` lässt das OS einen freien Port zuweisen
    // (`UMSETZUNG.md` C8: der Instanz-Launcher startet mehrere Node-
    // Instanzen desselben Typs auf einem Host, die sich sonst einen
    // festen Port teilen müssten) — registriert wird deshalb erst nach
    // dem tatsächlichen Binden, mit dem wirklich belegten Port.
    let bind_addr = format!("0.0.0.0:{}", config.port);
    let (actual_port, _server_handle) = server::spawn(&bind_addr, store.clone())?;
    // IS-12 (WebSocket, eigener Port) und IS-14 (REST auf dem Node-Port) — beide am IS-04-Device angekündigt (`ncp.rs`).
    // `OMP_NCP=0` schaltet beides ab; `OMP_NCP_PORT` legt den IS-12-Port fest (sonst frei).
    if crate::ncp::enabled() {
        let fixed: u16 = std::env::var("OMP_NCP_PORT").ok().and_then(|v| v.trim().parse().ok()).unwrap_or(0);
        match crate::ncp::spawn_ws(&format!("0.0.0.0:{fixed}"), store.clone()) {
            Ok(ncp_port) => {
                eprintln!("omp-node-sdk: IS-12 auf Port {ncp_port} (ws://{}:{ncp_port}{})", config.host, crate::ncp::WS_PATH);
                device_res.controls.push(serde_json::json!({"type": crate::ncp::CONTROL_TYPE_NCP, "href": format!("ws://{}:{ncp_port}{}", config.host, crate::ncp::WS_PATH)}));
            }
            Err(e) => eprintln!("omp-node-sdk: IS-12 nicht verfügbar: {e}"),
        }
        device_res.controls.push(serde_json::json!({"type": crate::ncp::CONTROL_TYPE_CONFIG, "href": format!("http://{}:{actual_port}{}/", config.host, crate::ncp::CONFIG_BASE)}));
    }
    // IS-05 (IS-04 `controls[]`): ohne diesen Eintrag findet ein fremder Controller die Connection API nicht.
    if !config.senders.is_empty() || !config.receivers.is_empty() {
        for version in ["v1.1", "v1.2"] {
            device_res.controls.push(serde_json::json!({"type": format!("urn:x-nmos:control:sr-ctrl/{version}"), "href": format!("http://{}:{actual_port}/x-nmos/connection/{version}/", config.host)}));
        }
    }
    device_res.controls.iter_mut().for_each(mark_authorization);
    // Optional: zusätzlicher TLS-Listener (OMP_HTTPS=1), z. B. für die Handy-Kamera-Seite.
    if crate::https::enabled() {
        let https_host = crate::https::public_host(&config.host);
        // `OMP_HTTPS_PORT` = fester TLS-Port (für Portweiterleitung, z. B. Crostini→ChromeOS);
        // ist er belegt (zweite Instanz), fällt der Node auf einen freien Port zurück.
        let fixed_port: u16 = std::env::var("OMP_HTTPS_PORT").ok().and_then(|v| v.trim().parse().ok()).unwrap_or(0);
        let cert_key = crate::https::load_or_create_cert(&https_host);
        let retry_cert = cert_key.as_ref().ok().cloned();
        match cert_key.and_then(|(c, k)| {
            if fixed_port != 0 {
                match server::spawn_tls(&format!("0.0.0.0:{fixed_port}"), actual_port, c.clone(), k.clone()) {
                    Ok(r) => return Ok(r),
                    Err(e) => eprintln!("omp-node-sdk: HTTPS-Port {fixed_port} nicht bindbar ({e}), nehme freien Port"),
                }
            }
            server::spawn_tls("0.0.0.0:0", actual_port, c, k).map_err(|e| e.to_string())
        }) {
            Ok((https_port, _h)) => {
                crate::https::set_bound(&https_host, https_port);
                eprintln!("omp-node-sdk: HTTPS auf Port {https_port} (https://{https_host}:{https_port})");
                // Make-before-break (Umzug auf einen Host, auf dem die alte Instanz den festen Port noch hält):
                // den festen Port später übernehmen, sobald er frei wird — Links, QR-Codes und offene Seiten
                // zeigen auf ihn. Der Ausweich-Port bleibt offen, damit bereits geöffnete Seiten weiterlaufen.
                if fixed_port != 0 && https_port != fixed_port {
                    if let Some((c, k)) = retry_cert {
                        let host = https_host.clone();
                        let _ = std::thread::Builder::new().name("https-port-reclaim".into()).spawn(move || {
                            for _ in 0..300 {
                                std::thread::sleep(std::time::Duration::from_secs(2));
                                if let Ok((p, _h)) = server::spawn_tls(&format!("0.0.0.0:{fixed_port}"), actual_port, c.clone(), k.clone()) {
                                    crate::https::set_bound(&host, p);
                                    eprintln!("omp-node-sdk: HTTPS-Port {p} ist frei geworden und übernommen (https://{host}:{p}); Ausweich-Port {https_port} bleibt offen");
                                    return; // der Listener läuft in seinem eigenen Thread weiter
                                }
                            }
                        });
                    }
                }
            }
            Err(e) => eprintln!("omp-node-sdk: HTTPS nicht verfügbar: {e}"),
        }
    }

    let mut node_res = NodeResource::new(&node_id, &config.label, &config.host, actual_port);
    if let Some(instance_id) = &config.instance_id {
        node_res
            .tags
            .insert(INSTANCE_TAG.to_string(), vec![instance_id.clone()]);
    }
    node_res.tags.insert(crate::buildinfo::BUILD_TAG.to_string(), crate::buildinfo::tag_values());
    if let Ok(workflow_id) = std::env::var("OMP_WORKFLOW_ID") {
        if !workflow_id.is_empty() {
            node_res.tags.insert(is04::WORKFLOW_TAG.to_string(), vec![workflow_id]);
        }
    }

    register_with_retry(
        &registry,
        &node_res,
        &device_res,
        &sources,
        &flows,
        &senders,
        &receivers,
    )
    .await;
    eprintln!("omp-node-sdk: node registered: {node_id}");

    let nats_tls = health::NatsTlsConfig::from_env();
    let publisher = match health::Publisher::connect(&config.nats_url, &nats_tls).await {
        Ok(p) => Some(Arc::new(p)),
        Err(e) => {
            eprintln!(
                "omp-node-sdk: nats connect failed, continuing without health publishing: {e}"
            );
            None
        }
    };

    let shared_receivers = Arc::new(std::sync::Mutex::new(RegisteredReceivers {
        device: device_res.clone(),
        receivers: receivers.clone(),
        extra_senders: Vec::new(),
        sender_roles: senders.iter().filter_map(|s| crate::group::role_of(&s.tags)).collect(),
    }));

    let liveness = Arc::new(crate::liveness::LivenessMonitor::new());
    let kpis = Arc::new(crate::kpi::RateKpis::new());
    let net: Arc<std::sync::Mutex<Option<serde_json::Value>>> = Default::default();
    let clocks: Arc<std::sync::Mutex<Option<Vec<serde_json::Value>>>> = Default::default();
    let problems: Problems = Default::default();

    let handle = NodeHandle {
        node_id: node_id.clone(),
        port: actual_port,
        publisher: publisher.clone(),
        registry: registry.clone(),
        label: config.label.clone(),
        shared_receivers: shared_receivers.clone(),
        liveness: liveness.clone(),
        kpis: kpis.clone(),
        net: net.clone(),
        clocks: clocks.clone(),
        problems: problems.clone(),
        tally_on: Default::default(),
    };

    // Zustandsmeldung des Tally-Gebers: Ereignisse (`omp.tally.>`) werden nicht aufbewahrt; wer neu hinzukommt (z. B. der
    // Orchestrator nach einem Neustart), erfährt den Stand über dieses eigene Thema, ohne dass Ereignis-Empfänger Wiederholungen sehen.
    if let Some(p) = publisher.clone() {
        let (tally_on, subject) = (handle.tally_on.clone(), format!("omp.tallystate.{}", handle.node_id));
        tokio::spawn(async move {
            let mut tick = tokio::time::interval(TALLY_STATE_INTERVAL);
            loop {
                tick.tick().await;
                let on = tally_on.lock().expect("lock poisoned").clone();
                if let Some(on) = on {
                    let payload = serde_json::json!({ "on": on });
                    // Zeitlimit: ein hängender `flush()` darf die Schleife nicht für immer anhalten.
                    let _ = tokio::time::timeout(std::time::Duration::from_secs(3), p.publish_json(subject.clone(), &payload)).await;
                }
            }
        });
    }

    // Bugfix 2026-07-26 (Geister-Kacheln im Flow-Editor nach Stop/
    // Pause): der Instanz-Launcher stoppt eine lokale Node ausschließlich
    // per SIGTERM (`orchestrator/internal/launcher/launcher.go`, "SIGTERM,
    // Grace, SIGKILL") — `tokio::signal::ctrl_c()`, das jeder Node in
    // seiner eigenen `main()` für die eigene Pipeline-Abschaltung nutzt,
    // reagiert auf Unix aber ausschließlich auf SIGINT, nicht SIGTERM.
    // Ohne einen eigenen SIGTERM-Handler beendet die Standard-Aktion des
    // Betriebssystems den Prozess sofort, ohne dass irgendein Rust-Code
    // (auch kein `Drop`) noch läuft — die Node bleibt bei der Registry
    // bis zum nächsten verpassten Heartbeat "registriert" (bis zu
    // `registration_expiry_interval`, 60s) und erscheint so lange als
    // tote Kachel im Flow-Editor.
    //
    // Korrektur 2026-08-21 (docs/decisions.md Nachtrag 153): der
    // ursprüngliche Fix rief hier direkt `std::process::exit(0)` auf —
    // das deregistriert zwar sofort, überspringt dabei aber JEDEN
    // Rust-`Drop` im Prozess (`process::exit` läuft keine Destruktoren),
    // insbesondere `ActivePipeline::drop()` in jedem GStreamer-Node
    // (setzt die Pipeline sauber auf `Null`, lässt MXL-Reader-/
    // Writer-Threads regulär aus ihrer Push/Pull-Schleife aussteigen).
    // Statt hier selbst zu exiten, wird SIGINT an den eigenen Prozess
    // gesendet (`libc::kill`) — dasselbe Signal, auf das jede Node-
    // `main()` bereits per `tokio::signal::ctrl_c()` für ihre EIGENE,
    // bereits korrekte Pipeline-Abschaltsequenz wartet. Kein einziger
    // Node muss dafür geändert werden: Nodes mit `ctrl_c()`-Handler
    // fahren jetzt bei SIGTERM genauso sauber herunter wie bei
    // manuellem Ctrl+C; Nodes ohne eigenen `ctrl_c()`-Handler (kein
    // Pipeline-Lifecycle) verhalten sich wie zuvor (SIGINTs
    // Standardaktion beendet den Prozess), kein Regressionsrisiko.
    let dereg_registry = registry.clone();
    let dereg_node_id = node_id.clone();
    tokio::spawn(async move {
        match tokio::signal::unix::signal(tokio::signal::unix::SignalKind::terminate()) {
            Ok(mut term) => {
                term.recv().await;
            }
            Err(e) => {
                eprintln!("omp-node-sdk: failed to install SIGTERM handler: {e}");
                return;
            }
        }
        eprintln!("omp-node-sdk: SIGTERM received, deregistering {dereg_node_id}");
        if let Err(e) = dereg_registry.deregister_node(&dereg_node_id) {
            eprintln!("omp-node-sdk: deregister failed: {e}");
        }
        eprintln!("omp-node-sdk: forwarding as SIGINT for graceful pipeline shutdown");
        // SAFETY: `kill(2)` mit der eigenen PID und SIGINT — keine
        // Speicherzugriffe, reiner Syscall-Wrapper.
        unsafe {
            libc::kill(std::process::id() as libc::pid_t, libc::SIGINT);
        }
    });

    tokio::spawn(heartbeat_loop(
        registry,
        node_id,
        node_res,
        sources,
        flows,
        senders,
        shared_receivers,
        publisher,
        config.label,
        config.media_ready,
        liveness,
        kpis,
        net,
        clocks,
        problems,
    ));

    Ok(handle)
}

/// Wie `start()`, hält den aufrufenden Task danach aber unbegrenzt am
/// Laufen — für Nodes ohne eigene Nutzlast (z. B. `hello_node`), die
/// IS-10: `authorization: true` an jedem `controls[]`-Eintrag, wenn der Node Tokens verlangt (IS-04, BCP-003-02).
fn mark_authorization(control: &mut Value) {
    if crate::authz::verifier().is_some()
        && let Some(o) = control.as_object_mut()
    {
        o.insert("authorization".into(), Value::Bool(true));
    }
}

/// selbst nichts anderes zu tun haben, als registriert zu bleiben.
pub async fn run(config: NodeConfig, store: Arc<dyn ParamStore>) -> Result<(), BoxError> {
    let _handle = start(config, store).await?;
    std::future::pending().await
}

/// Von `POST /label` (server.rs) gesetztes, noch nicht angewandtes neues Label
/// (Nutzerwunsch 2026-10-09: Instanz umbenennen ohne Neustart). Die Heartbeat-
/// Schleife holt es ab, benennt Node/Device/Sender/Receiver um und registriert neu.
static PENDING_LABEL: std::sync::Mutex<Option<String>> = std::sync::Mutex::new(None);
static LABEL_NOTIFY: std::sync::LazyLock<tokio::sync::Notify> =
    std::sync::LazyLock::new(tokio::sync::Notify::new);

/// Meldet ein neues Node-Label an die Heartbeat-Schleife (leere Labels ignoriert der Aufrufer).
pub(crate) fn request_relabel(label: String) {
    *PENDING_LABEL.lock().expect("lock poisoned") = Some(label);
    LABEL_NOTIFY.notify_one();
}

/// Ersetzt den Präfix `old` durch `new` — Ressourcen-Labels sind `"<Node-Label> Device"`,
/// `"<Node-Label> Sender 1"` usw.; explizit gesetzte Spec-Labels ohne diesen Präfix bleiben.
fn relabel(s: &mut String, old: &str, new: &str) {
    if let Some(rest) = s.strip_prefix(old) {
        *s = format!("{new}{rest}");
    }
}

#[allow(clippy::too_many_arguments)]
async fn heartbeat_loop(
    registry: RegistryClient,
    node_id: String,
    mut node_res: NodeResource,
    mut sources: Vec<Source>,
    mut flows: Vec<FlowResource>,
    mut senders: Vec<Sender>,
    shared_receivers: Arc<std::sync::Mutex<RegisteredReceivers>>,
    publisher: Option<Arc<health::Publisher>>,
    mut label: String,
    media_ready: MediaReadySource,
    liveness: Arc<crate::liveness::LivenessMonitor>,
    kpis: Arc<crate::kpi::RateKpis>,
    net: Arc<std::sync::Mutex<Option<serde_json::Value>>>,
    clocks: Arc<std::sync::Mutex<Option<Vec<serde_json::Value>>>>,
    problems: Problems,
) {
    let mut interval = tokio::time::interval(HEARTBEAT_INTERVAL);
    loop {
        let mut force_register = false;
        tokio::select! {
            _ = interval.tick() => {}
            _ = LABEL_NOTIFY.notified() => {}
        }
        let pending = PENDING_LABEL.lock().expect("lock poisoned").take();
        if let Some(new_label) = pending {
            if new_label != label {
                relabel(&mut node_res.label, &label, &new_label);
                for s in &mut sources { relabel(&mut s.label, &label, &new_label); }
                for f in &mut flows { relabel(f.label_mut(), &label, &new_label); }
                for s in &mut senders { relabel(&mut s.label, &label, &new_label); }
                {
                    let mut shared = shared_receivers.lock().expect("lock poisoned");
                    relabel(&mut shared.device.label, &label, &new_label);
                    for r in &mut shared.receivers { relabel(&mut r.label, &label, &new_label); }
                    for extra in &mut shared.extra_senders {
                        relabel(&mut extra.sender.label, &label, &new_label);
                        if let Some(src) = extra.source.as_mut() { relabel(&mut src.label, &label, &new_label); }
                        if let Some(fl) = extra.flow.as_mut() { relabel(fl.label_mut(), &label, &new_label); }
                    }
                }
                label = new_label;
                force_register = true;
            }
        }

        if let Some(new_clocks) = clocks.lock().expect("lock poisoned").take() {
            node_res.clocks = new_clocks;
            node_res.version = is04::now_version();
            force_register = true;
        }

        let registry_clone = registry.clone();
        let node_id_clone = node_id.clone();
        let heartbeat_result =
            tokio::task::spawn_blocking(move || registry_clone.heartbeat(&node_id_clone)).await;
        // Aktuellen Stand von Device/Receivers bei JEDEM Tick frisch aus
        // dem geteilten Zustand lesen (statt einer beim Start
        // eingefrorenen Kopie) — sonst würde ein per `add_receiver` nach
        // `start()` hinzugefügter Receiver bei einer nötigen
        // Re-Registrierung (z. B. nach Registry-Neustart) wieder
        // verschwinden.
        let (device_snapshot, receivers_snapshot, all_sources, all_flows, all_senders) = {
            let shared = shared_receivers.lock().expect("lock poisoned");
            let mut all_sources = sources.clone();
            let mut all_flows = flows.clone();
            let mut all_senders = senders.clone();
            for extra in &shared.extra_senders {
                all_sources.extend(extra.source.clone());
                all_flows.extend(extra.flow.clone());
                all_senders.push(extra.sender.clone());
            }
            (shared.device.clone(), shared.receivers.clone(), all_sources, all_flows, all_senders)
        };
        match heartbeat_result {
            Ok(Ok(())) if !force_register => {}
            Ok(Ok(())) | Ok(Err(HeartbeatError::NotRegistered)) => {
                register_with_retry(
                    &registry,
                    &node_res,
                    &device_snapshot,
                    &all_sources,
                    &all_flows,
                    &all_senders,
                    &receivers_snapshot,
                )
                .await;
            }
            Ok(Err(e)) => eprintln!("omp-node-sdk: heartbeat failed: {e}"),
            Err(e) => eprintln!("omp-node-sdk: heartbeat task panicked: {e}"),
        }

        if let Some(publisher) = &publisher {
            // Bug 2026-08-07 (docs/decisions.md Nachtrag 123): `status`
            // war bislang IMMER "ok" — der einzige Weg, wie ein Node sich
            // selbst als beeinträchtigt melden konnte, war `media_ready`,
            // und das ist sticky (bleibt für immer `true`, sobald einmal
            // Daten flossen). `liveness.check()` schließt die Lücke: ein
            // registrierter, aber seit dem letzten Tick nicht mehr
            // vorangekommener Worker (z. B. ein still gestorbener MXL-
            // Reader-Thread) zieht `status` auf "degraded", mit den
            // Namen im Log — ohne registrierte Worker (die meisten
            // Node-Typen heute, s. `liveness`-Moduldoku) unverändert
            // immer "ok".
            let (workers_alive, stuck_workers) = liveness.check();
            if !workers_alive {
                eprintln!(
                    "omp-node-sdk: worker liveness check failed, node {node_id} degraded: {stuck_workers:?}"
                );
            }
            let status = health::Status {
                node_id: node_id.clone(),
                label: label.clone(),
                status: if workers_alive { "ok" } else { "degraded" }.to_string(),
                stuck: stuck_workers,
                ports: omp_portstat::snapshot(),
                work: omp_portstat::work_snapshot(),
                senders: all_senders.len(),
                receivers: receivers_snapshot.len(),
                // Reiner Empfänger ohne aktive Verbindung: nichts zu liefern, also bereit (kein Fehlalarm im Signalweg).
                media_ready: media_ready.is_ready() || (all_senders.is_empty() && crate::connection::receivers_all_idle()),
                kpis: kpis.sample(std::time::Instant::now()),
                net: net.lock().expect("lock poisoned").clone(),
                problems: problems.lock().expect("lock poisoned").iter().map(|(port, message)| health::Problem { port: port.clone(), message: message.clone() }).collect(),
            };
            if let Err(e) = publisher.publish(&status).await {
                eprintln!("omp-node-sdk: health publish failed: {e}");
            }
        }
    }
}

/// Registriert Node, Device und alle Senders/Receivers; wiederholt bei
/// Fehlern bis zum Erfolg (verhindert, dass eine kurzzeitig nicht
/// erreichbare Registry den Node abstürzen lässt — gleiche Resilienz-Linie
/// wie `registerWithRetry` im Go-Mock-Node).
#[allow(clippy::too_many_arguments)]
async fn register_with_retry(
    registry: &RegistryClient,
    node: &NodeResource,
    device: &Device,
    sources: &[Source],
    flows: &[FlowResource],
    senders: &[Sender],
    receivers: &[Receiver],
) {
    loop {
        let registry = registry.clone();
        let node = node.clone();
        let device = device.clone();
        let sources = sources.to_vec();
        let flows = flows.to_vec();
        let senders = senders.to_vec();
        let receivers = receivers.to_vec();

        let result = tokio::task::spawn_blocking(move || -> Result<(), is04::RegisterError> {
            registry.register("node", &node)?;
            registry.register("device", &device)?;
            for s in &sources {
                registry.register("source", s)?;
            }
            for f in &flows {
                registry.register("flow", f)?;
            }
            for s in &senders {
                registry.register("sender", s)?;
            }
            for r in &receivers {
                registry.register("receiver", r)?;
            }
            Ok(())
        })
        .await;

        match result {
            Ok(Ok(())) => return,
            Ok(Err(e)) => eprintln!("omp-node-sdk: registration failed, retrying: {e}"),
            Err(e) => eprintln!("omp-node-sdk: registration task panicked, retrying: {e}"),
        }
        tokio::time::sleep(REGISTER_RETRY_INTERVAL).await;
    }
}
