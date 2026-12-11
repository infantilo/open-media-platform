//! omp-multiviewer ("Automatic Multiviewer", umbenannt 2026-08-20 —
//! Nutzerauftrag, s. `nodes/omp-multiviewer-custom` für das neue,
//! manuell konfigurierte Geschwister mit Layout-Editor/Tally/UMD pro
//! Kachel): dynamische Eingangszahl, Grid-Monitoring ALLER entdeckten
//! MXL-Video-Sender (Nutzeranforderung 2026-07-12, gleiche
//! §13-Produktions-Microservice-Einordnung wie C10-C12). Discovery rein
//! über IS-04 (gleicher Poll-Stil wie `omp-switcher`, C7): alle ~2s
//! werden alle registrierten MXL-Video-Sender abgefragt, jeder erscheint
//! automatisch als Kachel im Grid — kein manuelles Patchen pro Quelle
//! nötig, aber auch keine Auswahl/kein individuelles Layout (dafür der
//! neue `omp-multiviewer-custom`). Reiner Monitor: kein MXL-Sende-
//! Ausgang, nur MJPEG-über-HTTP (`omp_mediaio::preview`, aus
//! `omp-viewer`/C6 hierher extrahiert) — ein Multiviewer speist in der
//! Praxis eine Bedienplatz-Anzeige, kein weiterverkettbares
//! Programmsignal.

mod pipeline;
mod uibundle;

use std::collections::{HashMap, HashSet};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use omp_mediaio::preview;
use omp_node_sdk::connection::{ReceiverConnection, ReceiverControl, ReceiverResource};
use omp_node_sdk::is04::{self, RegistryClient, Sender, TRANSPORT_MXL};
use omp_node_sdk::{
    Descriptor, InvokeError, NodeConfig, ParamSpec, ParamStore, ParamType, PeerClient, Range, RawResponse, ReceiverSpec, SetError,
    resolve_owning_node_href,
};
use pipeline::DiscoveredInput;
use serde_json::Value;

/// Kapitel 15 Teil 3 (docs/END-GOAL-FEATURES.md §15.3b/§15.4): gegen die
/// echte AMWA-NMOS-Parameter-Registry verifiziertes Tag (nicht geraten,
/// s. `docs/decisions.md` Nachtrag 37/38) — Format
/// `"<group-name>:<role-in-group>[:<group-scope>]"`, hier auf Sendern
/// gesetzt von `omp-source` (bisher einziger Node mit Lowres-Begleit-
/// Sender).
const GROUPHINT_TAG: &str = "urn:x-nmos:tag:grouphint/v1.0";

/// IS-05-Steuerung des Aux-Eingangs „Untertitel“ (Daten-Flow): der Text erscheint in der Vorschau der Shell als HTML-Overlay.
/// (Dieser Multiviewer hat nur die Browser-Vorschau, keinen PGM-Ausgang — Einbrennen gibt es hier nicht.)
struct SubtitleControl {
    registry: RegistryClient,
    context: Arc<omp_mediaio::mxl::MxlContext>,
    input: Arc<omp_mediaio::mxl::SubtitleInput>,
}

impl ReceiverControl for SubtitleControl {
    fn apply(&self, resource: &ReceiverResource) {
        match (&resource.sender_id, resource.master_enable) {
            (Some(sender_id), true) => match self.registry.get_sender(sender_id) {
                Ok(sender) => match sender.flow_id {
                    Some(flow_id) => {
                        if let Err(e) = self.input.connect(self.context.clone(), &flow_id) {
                            eprintln!("omp-multiviewer: Untertitel-Eingang {flow_id}: {e}");
                        }
                    }
                    None => eprintln!("omp-multiviewer: sender {sender_id} has no flow_id"),
                },
                Err(e) => eprintln!("omp-multiviewer: resolve sender {sender_id} failed: {e}"),
            },
            _ => self.input.disconnect(),
        }
    }
}

/// Ebenen-Filter (Nutzerwunsch 2026-11-24): NMOS-Node-IDs, deren Quellen angezeigt werden dürfen.
/// `None` = (noch) kein Filter gesetzt; die Oberfläche setzt ihn je nach Ebene (Root/Gruppe) des Multiviewers.
type Scope = Arc<Mutex<Option<HashSet<String>>>>;

struct MultiviewerStore {
    scope: Scope,
    inputs: Arc<Mutex<Vec<DiscoveredInput>>>,
    preview_url: String,
    pipeline: pipeline::PipelineHandle,
    subtitle: Arc<omp_mediaio::mxl::SubtitleInput>,
    subtitle_connection: Arc<ReceiverConnection<SubtitleControl>>,
}

impl ParamStore for MultiviewerStore {
    fn descriptor(&self) -> Descriptor {
        Descriptor {
            latency: None,
            parameters: vec![
                // JSON-Array [{senderId,label}] — gleiche Array-Ausnahme
                // wie omp-switchers "inputs" (v0-Schema kennt keinen
                // Array-Typ, docs/descriptor-v0.schema.json).
                ParamSpec {
                    name: "inputs".to_string(),
                    kind: ParamType::String,
                    unit: None,
                    range: None,
                    readonly: true,
                },
                // Generischer Parametername wie omp-viewer (C6) — die
                // Flow-Editor-Kachel (flow-canvas.ts) zeigt jeden Node mit
                // diesem Parameter automatisch als Inline-Vorschau,
                // unabhängig vom Node-Typ (Nutzeranforderung 2026-07-12).
                ParamSpec {
                    name: "previewUrl".to_string(),
                    kind: ParamType::String,
                    unit: None,
                    range: None,
                    readonly: true,
                },
                // Bildrate der Vorschau (gleicher Parametername wie omp-viewer)
                ParamSpec {
                    name: "previewFps".to_string(),
                    kind: ParamType::Number,
                    unit: Some("fps".to_string()),
                    range: Some(Range::Number { min: pipeline::PREVIEW_FPS_MIN as f64, max: pipeline::PREVIEW_FPS_MAX as f64 }),
                    readonly: false,
                },
                // JSON-Array von NMOS-Node-IDs: nur deren Quellen werden gekachelt (Ebene des Multiviewers); leer = kein Filter
                ParamSpec { name: "scopeNodeIds".to_string(), kind: ParamType::String, unit: None, range: None, readonly: false },
                // Aux-Eingang „Untertitel“: aktueller Text (leer = nichts), als HTML-Overlay in der Vorschau
                ParamSpec { name: "subtitle".to_string(), kind: ParamType::String, unit: None, range: None, readonly: true },
            ],
            methods: vec![],
        }
    }

    fn get(&self, name: &str) -> Option<Value> {
        match name {
            "inputs" => {
                let inputs = self.inputs.lock().expect("lock poisoned");
                Some(serde_json::json!(
                    inputs
                        .iter()
                        .map(|i| serde_json::json!({"senderId": i.sender_id, "label": i.label}))
                        .collect::<Vec<_>>()
                ))
            }
            "previewUrl" => Some(serde_json::json!(self.preview_url)),
            "previewFps" => Some(serde_json::json!(self.pipeline.preview_fps())),
            "scopeNodeIds" => {
                let scope = self.scope.lock().expect("lock poisoned");
                Some(serde_json::json!(match &*scope {
                    Some(ids) => {
                        let mut v: Vec<&String> = ids.iter().collect();
                        v.sort();
                        serde_json::to_string(&v).unwrap_or_default()
                    }
                    None => String::new(),
                }))
            }
            "subtitle" => Some(serde_json::json!(self.subtitle.text())),
            _ => None,
        }
    }

    fn set(&self, name: &str, value: Value) -> Result<(), SetError> {
        if name == "previewFps" {
            let fps = value.as_f64().ok_or(SetError::Unknown)?;
            self.pipeline.set_preview_fps(fps.round() as i32);
            return Ok(());
        }
        if name == "scopeNodeIds" {
            let text = value.as_str().ok_or(SetError::Unknown)?.trim();
            let parsed = if text.is_empty() {
                None
            } else {
                Some(serde_json::from_str::<Vec<String>>(text).map_err(|_| SetError::Unknown)?.into_iter().collect())
            };
            *self.scope.lock().expect("lock poisoned") = parsed;
            return Ok(());
        }
        Err(SetError::ReadOnly)
    }

    fn invoke(
        &self,
        _name: &str,
        _args: &serde_json::Map<String, Value>,
    ) -> Result<(), InvokeError> {
        Err(InvokeError::Unknown)
    }

    fn extra_route(&self, method: &str, path: &str, body: &[u8]) -> Option<RawResponse> {
        if let Some(r) = uibundle::route(method, path) {
            return Some(r);
        }
        self.subtitle_connection.handle(method, path, body).map(|(status, content_type, body)| RawResponse { status, content_type, body })
    }
}

fn env_or(key: &str, fallback: &str) -> String {
    std::env::var(key).unwrap_or_else(|_| fallback.to_string())
}

#[tokio::main(flavor = "current_thread")]
async fn main() -> Result<(), Box<dyn std::error::Error + Send + Sync>> {
    let label = env_or("OMP_LABEL", "Automatic Multiviewer");
    let host = env_or("OMP_HOST", "127.0.0.1");
    let port: u16 = env_or("OMP_PORT", "9380").parse()?;
    let registry_url = env_or("OMP_REGISTRY_URL", "http://127.0.0.1:8010");
    let nats_url = env_or("OMP_NATS_URL", "nats://localhost:4222");
    let domain = env_or("OMP_MXL_DOMAIN", "/dev/shm/omp-mxl");
    // Default 0 (freier Port vom OS), gleicher Grund wie omp-viewer C6/C8:
    // mehrere vom Instanz-Launcher gestartete Multiviewer dürfen sich
    // keinen festen Preview-Port teilen.
    let preview_port: u16 = env_or("OMP_MULTIVIEWER_PREVIEW_PORT", "0").parse()?;
    let instance_id = std::env::var("OMP_INSTANCE_ID").ok();

    let broadcaster = Arc::new(preview::Broadcaster::new());
    let preview_heartbeat = Arc::new(AtomicU64::new(0));
    let actual_preview_port = preview::spawn(
        &format!("0.0.0.0:{preview_port}"),
        broadcaster.clone(),
        preview_heartbeat.clone(),
    )?;
    let preview_url = format!("http://{host}:{actual_preview_port}/preview");

    let (tx, mut rx) = tokio::sync::mpsc::unbounded_channel::<pipeline::Event>();
    let shutdown = Arc::new(AtomicBool::new(false));
    let (ready_tx, ready_rx) = tokio::sync::oneshot::channel();

    let subtitle_context = Arc::new(omp_mediaio::mxl::MxlContext::new(&domain)?);
    let pipeline_config = pipeline::Config { domain };
    let pipeline_shutdown = shutdown.clone();
    let broadcaster_for_pipeline = broadcaster.clone();
    let pipeline_heartbeat = Arc::new(AtomicU64::new(0));
    let pipeline_heartbeat_thread = pipeline_heartbeat.clone();
    let pipeline_thread = std::thread::spawn(move || {
        pipeline::run(
            pipeline_config,
            broadcaster_for_pipeline,
            tx,
            pipeline_shutdown,
            ready_tx,
            pipeline_heartbeat_thread,
        )
    });

    let pipeline_handle = match ready_rx.await {
        Ok(Ok(handle)) => handle,
        Ok(Err(e)) => {
            eprintln!("omp-multiviewer: pipeline init failed: {e}");
            return Err(e.into());
        }
        Err(_) => {
            eprintln!("omp-multiviewer: pipeline thread ended before reporting readiness");
            return Err("pipeline thread ended before reporting readiness".into());
        }
    };

    let inputs = Arc::new(Mutex::new(Vec::<DiscoveredInput>::new()));
    let media_ready_pipeline = pipeline_handle.clone();

    let subtitle = Arc::new(omp_mediaio::mxl::SubtitleInput::new());
    {
        let diag_subtitle = subtitle.clone();
        omp_node_sdk::diag::register("subtitle", Arc::new(move || diag_subtitle.diag_snapshot()));
    }
    let subtitle_receiver_id = omp_node_sdk::idgen::new_v4();
    let subtitle_connection = Arc::new(ReceiverConnection::new(
        subtitle_receiver_id.clone(),
        SubtitleControl { registry: RegistryClient::new(registry_url.clone()), context: subtitle_context, input: subtitle.clone() },
    ));
    let subtitle_label = format!("{label} Untertitel");
    let scope: Scope = Arc::new(Mutex::new(None));
    let store: Arc<dyn ParamStore> = Arc::new(MultiviewerStore {
        scope: scope.clone(),
        inputs: inputs.clone(),
        preview_url,
        pipeline: pipeline_handle.clone(),
        subtitle,
        subtitle_connection,
    });

    let handle = omp_node_sdk::start(
        NodeConfig {
            label,
            host,
            port,
            registry_url: registry_url.clone(),
            nats_url,
            senders: vec![],
            receivers: vec![ReceiverSpec {
                id: Some(subtitle_receiver_id),
                transport: Some(TRANSPORT_MXL.to_string()),
                media_types: Some(vec!["video/smpte291".to_string()]),
                label: Some(subtitle_label),
                ..Default::default()
            }],
            instance_id,
            // "media-ready" über PipelineHandle::media_ready()
            // (ARCHITECTURE.md §5 Punkt 6, UMSETZUNG.md D5-prep-2).
            media_ready: omp_node_sdk::MediaReadySource::Probe(Arc::new(move || {
                media_ready_pipeline.media_ready()
            })),
        },
        store,
    )
    .await?;

    // omp_node_sdk::liveness::LivenessMonitor (docs/decisions.md
    // Nachtrag 130-133).
    handle.register_worker("pipeline", pipeline_heartbeat);
    handle.register_worker("preview-accept", preview_heartbeat);

    let discovery = discovery_loop(registry_url, pipeline_handle, inputs, scope);

    let events = async {
        while let Some(event) = rx.recv().await {
            match event {
                pipeline::Event::Error(message) => {
                    // Fehlercode [OMP-nnnn] voranstellen, wenn die Meldung einem Katalogeintrag entspricht (Kap. 72.8)
                    let message = omp_node_sdk::errcode::tag(&message);
                    eprintln!("omp-multiviewer: pipeline error: {message}");
                    handle.publish_alert(message).await;
                }
            }
        }
    };

    tokio::select! {
        _ = tokio::signal::ctrl_c() => {
            eprintln!("omp-multiviewer: shutdown requested");
        }
        _ = events => {
            eprintln!("omp-multiviewer: pipeline thread ended");
        }
        _ = discovery => {
            eprintln!("omp-multiviewer: discovery loop ended");
        }
    }

    shutdown.store(true, Ordering::Relaxed);
    let _ = pipeline_thread.join();

    Ok(())
}

/// Splittet einen Grouphint-Tag-Wert (`"<group>:<role>[:<scope>]"`, s.
/// `GROUPHINT_TAG`-Doku) in `(group, role)` — Scope (dritter Teil) wird
/// hier nicht gebraucht (nur ein Multiviewer-Prozess pro Domain-Poll,
/// kein Geräte-/Node-Scope-Konflikt).
fn parse_grouphint(value: &str) -> Option<(&str, &str)> {
    let mut parts = value.splitn(3, ':');
    let group = parts.next()?;
    let role = parts.next()?;
    Some((group, role))
}

/// Baut `group-name -> (lowres sender_id, lowres flow_id)` aus dem vollen
/// Sender-Satz (Kapitel 15 Teil 3) — ein Durchlauf, kein zusätzlicher
/// Registry-Umlauf gegenüber der bisherigen Discovery.
fn lowres_by_group(senders: &[Sender]) -> HashMap<String, (String, String)> {
    let mut map = HashMap::new();
    for s in senders {
        let Some(flow_id) = &s.flow_id else { continue };
        let Some(values) = s.tags.get(GROUPHINT_TAG) else { continue };
        for v in values {
            if let Some((group, "low")) = parse_grouphint(v) {
                map.insert(group.to_string(), (s.id.clone(), flow_id.clone()));
            }
        }
    }
    map
}

/// Ob `s` selbst ein Lowres-Begleit-Sender ist (Rolle `low`) — solche
/// Sender bekommen keine eigene Kachel, sie werden nur über
/// `DiscoveredInput::lowres_flow_id` ihres Highres-Geschwisters gelesen.
fn is_lowres_companion(s: &Sender) -> bool {
    s.tags
        .get(GROUPHINT_TAG)
        .map(|values| {
            values
                .iter()
                .any(|v| matches!(parse_grouphint(v), Some((_, "low"))))
        })
        .unwrap_or(false)
}

/// Ein Discovery-Durchlauf (blockierend, s. `spawn_blocking`-Aufrufer) —
/// gleicher Filter-Stil wie zuvor (`transport==MXL`, `format==video`),
/// zusätzlich Kapitel 15 Teil 3: pro Kachel den Lowres-Begleit-Sender
/// (falls vorhanden) verlinken, Lowres-Sender selbst nicht als eigene
/// Kachel führen.
fn discover(registry: &RegistryClient, scope: Option<&HashSet<String>>) -> Result<Vec<DiscoveredInput>, String> {
    let senders = registry.list_senders().map_err(|e| e.to_string())?;
    let lowres_map = lowres_by_group(&senders);

    // Workflow-Scoping (Nutzerwunsch 2026-09-30): läuft dieser Multiviewer
    // als Rolle eines Workflows (`OMP_WORKFLOW_ID`, vom Orchestrator
    // gesetzt), zeigt er nur Quellen von Nodes DESSELBEN Workflows
    // (NMOS-Node-Tag `urn:x-omp:workflow`) — sonst würde er bei vielen
    // laufenden Workflows alle Signale aller Workflows kacheln. Manuell
    // gestartet (keine Workflow-ID) bleibt es beim bisherigen "alle
    // MXL-Video-Sender".
    let own_workflow = std::env::var("OMP_WORKFLOW_ID").ok().filter(|w| !w.is_empty());
    // Ebenen-Filter: als Workflow-Rolle gilt allein der Workflow-Tag (der Gruppenbaum kann veraltete Node-IDs halten).
    let scope = if own_workflow.is_some() { None } else { scope };
    let node_workflow: HashMap<String, String> = if own_workflow.is_some() || scope.is_some() {
        registry
            .list_nodes()
            .map_err(|e| e.to_string())?
            .into_iter()
            .filter_map(|n| n.tags.get(is04::WORKFLOW_TAG).and_then(|v| v.first().cloned()).map(|w| (n.id, w)))
            .collect()
    } else {
        HashMap::new()
    };
    let mut device_workflow: HashMap<String, Option<String>> = HashMap::new();
    let mut device_node: HashMap<String, Option<String>> = HashMap::new();

    let mut discovered = Vec::new();
    for s in &senders {
        if s.transport != TRANSPORT_MXL || is_lowres_companion(s) {
            continue;
        }
        // Ebenen-Filter: nur Quellen von Nodes der eigenen Ebene (Root bzw. Gruppe des Multiviewers)
        if let Some(allowed) = scope {
            let node_id = device_node
                .entry(s.device_id.clone())
                .or_insert_with(|| registry.get_device(&s.device_id).ok().map(|d| d.node_id))
                .clone();
            // Nodes eines Workflows gehören nie zur Root-/Gruppen-Ebene (auch nicht, wenn der Gruppenbaum sie nicht kennt)
            if !node_id.as_ref().is_some_and(|n| allowed.contains(n) && !node_workflow.contains_key(n)) {
                continue;
            }
        }
        if let Some(own) = &own_workflow {
            let sender_workflow = device_workflow
                .entry(s.device_id.clone())
                .or_insert_with(|| {
                    registry.get_device(&s.device_id).ok().and_then(|d| node_workflow.get(&d.node_id).cloned())
                })
                .clone();
            if sender_workflow.as_deref() != Some(own.as_str()) {
                continue;
            }
        }
        let Some(flow_id) = &s.flow_id else { continue };
        if !matches!(registry.get_flow_format(flow_id), Ok(format) if format == is04::FORMAT_VIDEO) {
            continue;
        }

        let group = s
            .tags
            .get(GROUPHINT_TAG)
            .and_then(|values| values.first())
            .and_then(|v| parse_grouphint(v))
            .map(|(group, _)| group.to_string());
        let lowres = group.and_then(|g| lowres_map.get(&g).cloned());

        discovered.push(DiscoveredInput {
            sender_id: s.id.clone(),
            label: s.label.clone(),
            flow_id: flow_id.clone(),
            lowres_sender_id: lowres.as_ref().map(|(id, _)| id.clone()),
            lowres_flow_id: lowres.as_ref().map(|(_, fid)| fid.clone()),
        });
    }
    Ok(discovered)
}

/// Pollt alle 2s die IS-04-Query-API nach MXL-Video-Sendern (gleicher
/// Poll-/Filter-Stil wie `omp-switcher`, C7/C11: `get_flow_format`-Filter
/// auf `format==video`, sonst würden Audio-Sender als Grid-Kacheln
/// auftauchen) — kein Selbstausschluss nötig, der Multiviewer registriert
/// selbst keinen MXL-Sender.
///
/// Kapitel 15 Teil 3 (docs/END-GOAL-FEATURES.md §15.4, docs/decisions.md
/// Nachtrag 38): gleicht zusätzlich bei jedem Poll die beim jeweiligen
/// Quell-Node aktivierten Lowres-Sender an die aktuelle Kachel-Menge an
/// (`activateLowresPreview`/`releaseLowresPreview`, Kapitel 15 Teil 2) —
/// `activated_lowres` merkt sich dafür den Aktivierungsstand über Polls
/// hinweg, damit nicht bei jedem 2s-Tick erneut aktiviert/freigegeben
/// wird. Schlägt eine Aktivierung fehl (Quell-Node gerade nicht
/// erreichbar/auflösbar), fällt genau diese Kachel auf Highres+Downscale
/// zurück (`input.lowres_*` wird auf `None` zurückgesetzt) statt
/// dauerhaft schwarz zu bleiben. Kein Graceful-Release beim Multiviewer-
/// Shutdown (dokumentierte Lücke, nicht Teil dieser Scheibe) — der
/// Quell-Node bleibt in dem Fall bis zu seinem eigenen Neustart aktiv.
async fn discovery_loop(
    registry_url: String,
    pipeline: pipeline::PipelineHandle,
    inputs: Arc<Mutex<Vec<DiscoveredInput>>>,
    scope: Scope,
) {
    let registry = RegistryClient::new(registry_url);
    let mut interval = tokio::time::interval(Duration::from_secs(2));
    let mut activated_lowres: HashMap<String, String> = HashMap::new();

    loop {
        interval.tick().await;
        let registry_for_poll = registry.clone();
        let scope_now = scope.lock().expect("lock poisoned").clone();
        let result = tokio::task::spawn_blocking(move || discover(&registry_for_poll, scope_now.as_ref())).await;

        let mut discovered = match result {
            Ok(Ok(discovered)) => discovered,
            Ok(Err(e)) => {
                eprintln!("omp-multiviewer: discovery poll failed: {e}");
                continue;
            }
            Err(e) => {
                eprintln!("omp-multiviewer: discovery poll task panicked: {e}");
                continue;
            }
        };

        // Nicht mehr gewünschte Aktivierungen freigeben.
        let wanted_ids: std::collections::HashSet<&str> = discovered
            .iter()
            .filter_map(|i| i.lowres_sender_id.as_deref())
            .collect();
        let stale: Vec<(String, String)> = activated_lowres
            .iter()
            .filter(|(id, _)| !wanted_ids.contains(id.as_str()))
            .map(|(id, href)| (id.clone(), href.clone()))
            .collect();
        for (lowres_sender_id, href) in stale {
            let result = tokio::task::spawn_blocking(move || PeerClient::new(href).invoke("releaseLowresPreview")).await;
            if let Ok(Err(e)) = result {
                eprintln!("omp-multiviewer: releaseLowresPreview({lowres_sender_id}) failed: {e}");
            }
            activated_lowres.remove(&lowres_sender_id);
        }

        // Neue Lowres-Kacheln aktivieren; bei Fehlschlag Rückfall auf
        // Highres für genau diese Kachel (s. Funktionsdoku oben).
        for input in discovered.iter_mut() {
            let Some(lowres_sender_id) = input.lowres_sender_id.clone() else { continue };
            if activated_lowres.contains_key(&lowres_sender_id) {
                continue;
            }
            let registry_for_resolve = registry.clone();
            let sender_id_for_resolve = lowres_sender_id.clone();
            let href = tokio::task::spawn_blocking(move || {
                resolve_owning_node_href(&registry_for_resolve, &sender_id_for_resolve)
            })
            .await
            .ok()
            .flatten();
            let Some(href) = href else {
                eprintln!(
                    "omp-multiviewer: owning node for lowres sender {lowres_sender_id} not resolvable, falling back to highres"
                );
                input.lowres_sender_id = None;
                input.lowres_flow_id = None;
                continue;
            };
            let href_for_call = href.clone();
            let activate_result =
                tokio::task::spawn_blocking(move || PeerClient::new(href_for_call).invoke("activateLowresPreview")).await;
            match activate_result {
                Ok(Ok(())) => {
                    activated_lowres.insert(lowres_sender_id, href);
                }
                Ok(Err(e)) => {
                    eprintln!("omp-multiviewer: activateLowresPreview({lowres_sender_id}) failed: {e}, falling back to highres");
                    input.lowres_sender_id = None;
                    input.lowres_flow_id = None;
                }
                Err(e) => {
                    eprintln!("omp-multiviewer: activateLowresPreview({lowres_sender_id}) task panicked: {e}, falling back to highres");
                    input.lowres_sender_id = None;
                    input.lowres_flow_id = None;
                }
            }
        }

        *inputs.lock().expect("lock poisoned") = discovered.clone();
        pipeline.set_inputs(discovered);
    }
}
