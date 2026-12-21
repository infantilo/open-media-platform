//! omp-multiviewer-custom (Nutzerauftrag 2026-08-20: "altes service
//! multiviewer zu automatic multiviewer umbenennen. neues microservice
//! multiviewer erstellen: layout editor, selektierbare quellen,
//! dynamische anzahl an pip's. tally und umd pro pip"): manuell
//! konfigurierter Multiviewer, Geschwister von `omp-multiviewer` (jetzt
//! "Automatic Multiviewer" — Discovery findet ALLE Quellen automatisch,
//! festes Quadrat-Raster, kein Tally). Hier bestimmt der Bediener über
//! einen node-eigenen grafischen Layout-Editor (`ui/bundle.js`, `GET`/
//! `POST /state`) explizit, WELCHE Quelle in WELCHER Kachel an WELCHER
//! Position/Größe erscheint, mit individuellem UMD-Text; das Broadcast-
//! übliche Tally (`omp.tally.<nodeId>`-Bus, bereits von
//! `omp-video-mixer-me`s Crosspoint bespielt) färbt den Kachelrahmen live.
//!
//! **Zwei getrennte Auflösungspfade** (s. `resolve_pips`/`discovery_loop`-
//! Doku unten): Quelle→Flow-Auflösung ist rein synchron aus dem zuletzt
//! gepollten Sender-Cache (kein Registry-Rundlauf im Anfrage-Pfad, sofort
//! wirksam bei `POST /state`); Quelle→Node-Auflösung fürs Tally-Routing
//! bleibt asynchron+gecacht (exakt `omp-video-mixer-me`s
//! `resolve_node_id`-Muster) und darf bis zu einem 2s-Poll nachlaufen —
//! ein frisch hinzugefügter Kachel-Rahmen bleibt dadurch bis zu 2s neutral
//! grau statt sofort tally-fähig, kein sichtbarer Nachteil für ein
//! Monitoring-Werkzeug.

mod layout;
mod meters;
mod pipeline;
mod routing;
mod uibundle;

use std::collections::HashMap;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use layout::{Edge, MAX_GRID, MAX_METERS, Orientations, Rect, Side};
use omp_node_sdk::connection::{ReceiverConnection, ReceiverControl, ReceiverResource};
use omp_node_sdk::health;
use omp_node_sdk::is04::{self, RegistryClient, TRANSPORT_MXL};
use omp_node_sdk::node::FlowSpec;
use omp_node_sdk::{
    Descriptor, InvokeError, NodeConfig, ParamSpec, ParamStore, ParamType, RawResponse, ReceiverSpec, SenderSpec, SetError,
};
use pipeline::{DEFAULT_CANVAS_HEIGHT, DEFAULT_CANVAS_WIDTH, MIN_PIP_SIZE, PipelineHandle, ResolvedMeter, ResolvedPip};
use serde::{Deserialize, Serialize};
use serde_json::Value;

fn env_or(key: &str, fallback: &str) -> String {
    std::env::var(key).unwrap_or_else(|_| fallback.to_string())
}

// ---------------------------------------------------------------------
// Layout-Zustand (Wire-Format von GET/POST /state)
// ---------------------------------------------------------------------

/// Eine vom Bediener konfigurierte Kachel — Wire-Format-Pendant zu
/// `pipeline::ResolvedPip`, aber VOR jeder Quellenauflösung (`senderId`
/// bleibt ein reiner String-Verweis, kein `flow_id`).
#[derive(Debug, Clone, Default, Serialize, Deserialize, PartialEq)]
struct PipConfig {
    id: String,
    #[serde(rename = "senderId", default, skip_serializing_if = "Option::is_none")]
    sender_id: Option<String>,
    x: i32,
    y: i32,
    width: u32,
    height: u32,
    #[serde(default)]
    umd: String,
    /// Alarmstufe der Kachel ("ok" | "warn" | "bad"; leer = keine): färbt den Rahmen, Vorrang vor Tally, ohne Neuaufbau.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    alarm: Option<String>,
    /// Über IS-05 (X/Y-Panel) schaltbar: die Kachel bekommt eigene Receiver.
    #[serde(default, skip_serializing_if = "is_false")]
    routable: bool,
    /// An die Kachel gekoppelter Pegel (Ton zum Bild).
    #[serde(default, skip_serializing_if = "Option::is_none")]
    meters: Option<PipMeters>,
}

/// Pegel innerhalb einer Kachel. Quelle: ausdrücklich gewählte/geschaltete, sonst der Ton zur Bildquelle
/// (gleiche NMOS-Gruppe bzw. gleiches Gerät), bei `follow` bevorzugt der passende.
#[derive(Debug, Clone, Default, Serialize, Deserialize, PartialEq)]
struct PipMeters {
    #[serde(rename = "senderId", default, skip_serializing_if = "Option::is_none")]
    sender_id: Option<String>,
    /// Tag oder Namensteil, z. B. „ST-PT“; mehrere mit Komma (alle müssen passen).
    #[serde(default, skip_serializing_if = "String::is_empty")]
    follow: String,
    #[serde(default)]
    side: Side,
    /// Gezeigte Kanäle (Standard 2) — bestimmt auch die Breite der Leiste.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    channels: Option<u8>,
    /// Erster gezeigter Kanal, ab 1.
    #[serde(rename = "firstChannel", default, skip_serializing_if = "Option::is_none")]
    first_channel: Option<u8>,
}

impl PipMeters {
    fn channel_count(&self) -> u32 {
        u32::from(self.channels.unwrap_or(2))
    }
}

/// Eine Pegelanzeige an einer Leinwandkante; Quelle ist ein MXL-Audio-Sender.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
struct MeterConfig {
    id: String,
    #[serde(rename = "senderId", default, skip_serializing_if = "Option::is_none")]
    sender_id: Option<String>,
    edge: Edge,
    /// Beschriftung; leer = Name der Quelle.
    #[serde(default)]
    umd: String,
    /// Ohne gewählte Quelle: erster Audio-Sender, auf den Tag bzw. Namensteil passen (z. B. „ST-PT“).
    #[serde(default, skip_serializing_if = "String::is_empty")]
    follow: String,
    /// Gezeigte Kanäle (ohne Angabe alle).
    #[serde(default, skip_serializing_if = "Option::is_none")]
    channels: Option<u8>,
    #[serde(rename = "firstChannel", default, skip_serializing_if = "Option::is_none")]
    first_channel: Option<u8>,
}

fn is_false(v: &bool) -> bool {
    !*v
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
struct Layout {
    #[serde(rename = "canvasWidth")]
    canvas_width: u32,
    #[serde(rename = "canvasHeight")]
    canvas_height: u32,
    pips: Vec<PipConfig>,
    /// Raster-Modus: so viele gleich große Kacheln (die ersten n aus `pips`); ohne Angabe gelten deren x/y/Maße.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    grid: Option<u32>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    meters: Vec<MeterConfig>,
    #[serde(rename = "meterOrientation", default)]
    meter_orientation: Orientations,
    #[serde(rename = "lowLatency", default, skip_serializing_if = "is_false")]
    low_latency: bool,
}

impl Default for Layout {
    fn default() -> Self {
        Layout {
            canvas_width: DEFAULT_CANVAS_WIDTH,
            canvas_height: DEFAULT_CANVAS_HEIGHT,
            pips: Vec::new(),
            grid: None,
            meters: Vec::new(),
            meter_orientation: Orientations::default(),
            low_latency: false,
        }
    }
}

/// Ein benanntes, gespeichertes Layout (Nutzerauftrag 2026-08-20:
/// "mehrere layouts pro multiviewer anlegbar/aufrufbar machen, layouts
/// export/import") — zusätzlich zum EINEN aktuell aktiven Layout
/// (`Layout`/`GET`/`POST /state`, unverändert) kann der Bediener beliebig
/// viele weitere Layouts unter einem Namen ablegen und später erneut
/// aktivieren (`POST /layouts/<name>/apply`, ruft intern dieselbe
/// `apply_layout`-Anwendung wie `POST /state` auf — ein Preset-Wechsel
/// verhält sich exakt wie manuelles Neu-Speichern). Export/Import
/// brauchen keine eigene Route: `GET /layouts` liefert bereits die
/// VOLLEN Layout-Dokumente (nicht nur Namen), der Editor bietet einen
/// Eintrag daraus direkt als Datei-Download an; Import ist ein normales
/// `POST /layouts` mit dem Inhalt einer hochgeladenen Datei als Body.
/// Nur im Prozessspeicher gehalten (`Arc<Mutex<Vec<NamedLayout>>>` in
/// `main()`) — dieselbe Haltbarkeitsstufe wie das aktuell aktive Layout
/// selbst (kein Postgres-Store für Node-eigene Inhalte in diesem
/// Projekt, s. `docs/decisions.md`), geht also bei einem Prozess-Neustart
/// verloren; Export/Import ist der dafür vorgesehene Weg, ein Layout
/// dauerhaft zu sichern.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
struct NamedLayout {
    name: String,
    layout: Layout,
}

/// Validiert ein per `POST /state` eingereichtes Layout — "ehrliche
/// Ablehnung statt stillem Clamping" (gleiche Linie wie `omp-capture-card`s
/// `audio_channels`-Validierung): ein zu kleines/negatives Maß wäre sonst
/// erst als kryptischer GStreamer-Pipeline-Fehler beim nächsten Rebuild
/// sichtbar, weit weg vom eigentlichen Bedienfehler.
fn validate_layout(layout: &Layout) -> Result<(), String> {
    if layout.canvas_width < MIN_PIP_SIZE || layout.canvas_height < MIN_PIP_SIZE {
        return Err(format!("canvas too small (min {MIN_PIP_SIZE}x{MIN_PIP_SIZE})"));
    }
    if layout.canvas_width > 7680 || layout.canvas_height > 4320 {
        return Err("canvas too large (max 7680x4320)".to_string());
    }
    let mut seen_ids = std::collections::HashSet::new();
    for pip in &layout.pips {
        if pip.id.trim().is_empty() {
            return Err("pip id must not be empty".to_string());
        }
        if !seen_ids.insert(pip.id.as_str()) {
            return Err(format!("duplicate pip id {:?}", pip.id));
        }
        if layout.grid.is_none() && (pip.width < MIN_PIP_SIZE || pip.height < MIN_PIP_SIZE) {
            return Err(format!("pip {:?}: width/height below minimum {MIN_PIP_SIZE}", pip.id));
        }
        if let Some(a) = pip.alarm.as_deref()
            && !a.is_empty()
            && pipeline::alarm_color(a).is_none()
        {
            return Err(format!("pip {:?}: unknown alarm level {a:?} (ok|warn|bad)", pip.id));
        }
    }
    let meter_settings = layout
        .pips
        .iter()
        .filter_map(|p| p.meters.as_ref().map(|m| (&p.id, &m.follow, m.channels, m.first_channel)))
        .chain(layout.meters.iter().map(|m| (&m.id, &m.follow, m.channels, m.first_channel)));
    for (id, follow, channels, first) in meter_settings {
        if follow.len() > 64 || channels.is_some_and(|c| !(1..=16).contains(&c)) || first.is_some_and(|c| !(1..=64).contains(&c)) {
            return Err(format!("meter of {id:?}: follow up to 64 characters, channels 1..=16, firstChannel 1..=64"));
        }
    }
    if let Some(n) = layout.grid
        && !(1..=MAX_GRID).contains(&n)
    {
        return Err(format!("grid must be 1..={MAX_GRID}"));
    }
    if layout.meters.len() > MAX_METERS {
        return Err(format!("too many meters (max {MAX_METERS})"));
    }
    let mut meter_ids = std::collections::HashSet::new();
    for m in &layout.meters {
        if m.id.trim().is_empty() || !meter_ids.insert(m.id.as_str()) {
            return Err(format!("meter id {:?} empty or duplicate", m.id));
        }
    }
    Ok(())
}

/// Raster-Modus: fehlende Kacheln als leere anhängen (mit Rastergeometrie, damit ein späterer Wechsel auf freies
/// Layout brauchbar bleibt). Überzählige bleiben erhalten, werden aber nicht gezeigt.
fn pad_grid(layout: &mut Layout) {
    let Some(n) = layout.grid else { return };
    let cells = layout::grid_cells(n, Rect { x: 0, y: 0, width: layout.canvas_width, height: layout.canvas_height });
    let mut serial = 0;
    while layout.pips.len() < n as usize {
        serial += 1;
        let id = format!("grid-{serial}");
        if layout.pips.iter().any(|p| p.id == id) {
            continue;
        }
        let c = cells[layout.pips.len()];
        layout.pips.push(PipConfig { id, x: c.x, y: c.y, width: c.width, height: c.height, ..PipConfig::default() });
    }
}

/// Fertige Geometrie eines Layouts: Pegelzellen, Videofläche und die Rechtecke der gezeigten Kacheln.
#[derive(Debug, Serialize)]
struct Geometry {
    area: Rect,
    meters: Vec<Rect>,
    pips: Vec<Rect>,
    /// Bildfläche je Kachel (kleiner als die Kachel mit gekoppeltem Pegel).
    videos: Vec<Rect>,
    #[serde(rename = "pipMeters")]
    pip_meters: Vec<Option<Rect>>,
    /// Nur freies Layout: Abbildung Kachelkoordinate → Leinwand.
    fit: layout::Fit,
}

fn geometry(layout: &Layout) -> Geometry {
    let edges: Vec<Edge> = layout.meters.iter().map(|m| m.edge).collect();
    let (area, meters) = layout::arrange_meters(layout.canvas_width, layout.canvas_height, &edges, &layout.meter_orientation);
    let fit = layout::fit(layout.canvas_width, layout.canvas_height, area);
    let pips = match layout.grid {
        Some(n) => layout::grid_cells(n, area),
        None => layout.pips.iter().map(|p| fit.apply(Rect { x: p.x, y: p.y, width: p.width, height: p.height })).collect(),
    };
    let (videos, pip_meters) = layout
        .pips
        .iter()
        .zip(&pips)
        .map(|(pip, &tile)| match pip.meters.as_ref().and_then(|m| layout::pip_meter(tile, m.side, m.channel_count())) {
            Some((video, meter)) => (video, Some(meter)),
            None => (tile, None),
        })
        .unzip();
    Geometry { area, meters, pips, videos, pip_meters, fit }
}

// ---------------------------------------------------------------------
// Quellen-Discovery (rein IS-04, gleicher Poll-/Filter-Stil wie
// `omp-multiviewer::discover` — hier ohne dessen Lowres-BEVORZUGUNG beim
// Lesen (Kapitel 15 Teil 3: bewusst nicht Teil dieser Runde, s.
// Moduldoku, das wäre eine reine Performance-Optimierung), aber mit
// demselben Lowres-Begleit-Sender-AUSSCHLUSS aus der Quellenliste — live
// beim ersten Test gefunden: ohne Filter zeigte der Quellen-Picker jede
// Kamera doppelt ("cam1 Sender 1" UND "cam1 Lowres"), die zweite ist kein
// unabhängig wählbares Signal, nur ein technischer Begleit-Sender.
// ---------------------------------------------------------------------

/// Kapitel 15 Teil 3 (docs/END-GOAL-FEATURES.md §15.3b/§15.4): gegen die
/// echte AMWA-NMOS-Parameter-Registry verifiziertes Tag — identisch zu
/// `omp-multiviewer::GROUPHINT_TAG`.
const GROUPHINT_TAG: &str = "urn:x-nmos:tag:grouphint/v1.0";

/// Ob `s` ein Lowres-Begleit-Sender ist (Rolle `low`) — identisch zu
/// `omp-multiviewer::is_lowres_companion`, hier nur zum Ausschluss aus
/// der Quellenliste genutzt (kein bevorzugtes Lesen wie dort, s.
/// Moduldoku).
fn is_lowres_companion(s: &is04::Sender) -> bool {
    s.tags
        .get(GROUPHINT_TAG)
        .map(|values| values.iter().any(|v| v.split(':').nth(1) == Some("low")))
        .unwrap_or(false)
}

#[derive(Debug, Clone)]
struct SourceInfo {
    sender_id: String,
    label: String,
    flow_id: String,
    device_id: String,
    audio: bool,
    /// IS-04-Tags (`urn:x-omp:tags`).
    tags: Vec<String>,
    /// Gruppe aus dem NMOS-Grouphint (Bild und Ton derselben Quelle).
    group: Option<String>,
}

fn discover_sources(registry: &RegistryClient, own_pgm_flow_id: &str) -> Result<Vec<SourceInfo>, String> {
    let senders = registry.list_senders().map_err(|e| e.to_string())?;
    let mut discovered = Vec::new();
    for s in &senders {
        if s.transport != TRANSPORT_MXL || is_lowres_companion(s) {
            continue;
        }
        let Some(flow_id) = &s.flow_id else { continue };
        // Selbstausschluss (Nutzerauftrag 2026-08-20, PGM-MXL-Ausgang):
        // seit dieser Node selbst einen MXL-Video-Sender registriert
        // (anders als der automatische Multiviewer, dessen Kommentar
        // "kein Selbstausschluss nötig" hier NICHT mehr gilt), würde er
        // sich sonst live in seiner eigenen Quellenliste sehen — live
        // beim ersten Test gefunden ("mv Sender 1" tauchte im
        // Quellen-Picker auf).
        if flow_id == own_pgm_flow_id {
            continue;
        }
        let audio = match registry.get_flow_format(flow_id) {
            Ok(format) if format == is04::FORMAT_VIDEO => false,
            Ok(format) if format == is04::FORMAT_AUDIO => true,
            _ => continue,
        };
        discovered.push(SourceInfo {
            sender_id: s.id.clone(),
            label: s.label.clone(),
            flow_id: flow_id.clone(),
            device_id: s.device_id.clone(),
            audio,
            tags: s.tags.get("urn:x-omp:tags").cloned().unwrap_or_default(),
            group: s.tags.get(GROUPHINT_TAG).and_then(|v| v.first()).and_then(|v| v.split_once(':')).map(|(g, _)| g.to_string()),
        });
    }
    discovered.sort_by(|a, b| (&a.label, &a.sender_id).cmp(&(&b.label, &b.sender_id)));
    Ok(discovered)
}

/// Tag-Form eines Folge-Begriffs: `role.pt` bleibt, „ST-PT“ wird zu `role.st-pt`. `None`, wenn daraus kein
/// gültiger Tag wird.
fn follow_tag(wanted: &str) -> Option<String> {
    let w = wanted.trim().to_ascii_lowercase().replace(' ', "-");
    let valid = !w.is_empty() && w.chars().all(|c| c.is_ascii_lowercase() || c.is_ascii_digit() || c == '-' || c == '.');
    valid.then(|| if w.contains('.') { w } else { format!("role.{w}") })
}

/// Ob alle Komma-Begriffe als Tag oder im Namen der Quelle vorkommen.
fn matches_follow(source: &SourceInfo, follow: &str) -> bool {
    let label = source.label.to_lowercase();
    let mut terms = follow.split(',').map(str::trim).filter(|t| !t.is_empty()).peekable();
    terms.peek().is_some()
        && terms.all(|t| {
            let t = t.to_lowercase();
            // Voller Tag, der Teil nach dem ersten Punkt („stereo“ für `audio.stereo`) oder ein Namensteil.
            follow_tag(&t).is_some_and(|tag| source.tags.contains(&tag))
                || source.tags.iter().any(|tag| tag.split_once('.').is_some_and(|(_, rest)| rest == t))
                || label.contains(&t)
        })
}

/// Ton eines Kachel-Pegels (s. [`PipMeters`]).
fn pip_audio<'a>(meters: &PipMeters, video: Option<&SourceInfo>, sources: &'a [SourceInfo]) -> Option<&'a SourceInfo> {
    let audio = || sources.iter().filter(|s| s.audio);
    if let Some(id) = &meters.sender_id {
        return audio().find(|s| &s.sender_id == id);
    }
    // Erst dieselbe NMOS-Gruppe, sonst dasselbe Gerät.
    let same_group = |s: &&SourceInfo| video.is_some_and(|v| v.group.is_some() && s.group == v.group);
    let mut companions: Vec<&SourceInfo> = audio().filter(same_group).collect();
    if companions.is_empty() {
        companions = audio().filter(|s| video.is_some_and(|v| s.device_id == v.device_id)).collect();
    }
    if meters.follow.trim().is_empty() {
        return companions.first().copied();
    }
    companions.into_iter().find(|s| matches_follow(s, &meters.follow)).or_else(|| audio().find(|s| matches_follow(s, &meters.follow)))
}

fn channels_of(first: Option<u8>, count: Option<u32>) -> meters::Channels {
    meters::Channels { first: usize::from(first.unwrap_or(1).max(1) - 1), count: count.map(|c| c as usize) }
}

/// Löst `layout` rein synchron gegen den zuletzt gepollten Quellen-Cache auf (Geometrie + Flows) — KEIN
/// Registry-Zugriff (der lebt ausschließlich im `discovery_loop`), deshalb direkt aus `POST /state` aufrufbar. Eine
/// gewählte, aber (noch) nicht im Cache stehende `senderId` liefert `flow_id: None` (Platzhalter), self-heilend über
/// den nächsten Poll.
fn resolve(layout: &Layout, sources: &[SourceInfo]) -> pipeline::Layout {
    let find = |id: Option<&str>, audio: bool| id.and_then(|id| sources.iter().find(|s| s.sender_id == id && s.audio == audio));
    let g = geometry(layout);
    let pips = layout
        .pips
        .iter()
        .zip(&g.pips)
        .zip(&g.videos)
        .map(|((pip, rect), video)| {
            let source = find(pip.sender_id.as_deref(), false);
            ResolvedPip {
                id: pip.id.clone(),
                flow_id: source.map(|s| s.flow_id.clone()),
                // Quellen-LABEL (s. ResolvedPip-Doku), nie die rohe senderId — Nutzerfund 2026-08-20.
                source_label: source.map(|s| s.label.clone()),
                umd: pip.umd.clone(),
                x: rect.x,
                y: rect.y,
                width: rect.width,
                height: rect.height,
                video: *video,
            }
        })
        .collect();
    let mut meters: Vec<ResolvedMeter> = layout
        .meters
        .iter()
        .zip(&g.meters)
        .map(|(m, rect)| {
            let source = match &m.sender_id {
                Some(id) => find(Some(id), true),
                None => sources.iter().find(|s| s.audio && matches_follow(s, &m.follow)),
            };
            let label = if m.umd.trim().is_empty() { source.map(|s| s.label.clone()).unwrap_or_else(|| "—".to_string()) } else { m.umd.clone() };
            let channels = channels_of(m.first_channel, m.channels.map(u32::from));
            ResolvedMeter { flow_id: source.map(|s| s.flow_id.clone()), label, rect: *rect, orientation: layout.meter_orientation.of(m.edge), channels }
        })
        .collect();
    for (pip, rect) in layout.pips.iter().zip(&g.pip_meters) {
        let (Some(settings), Some(rect)) = (&pip.meters, rect) else { continue };
        let source = pip_audio(settings, find(pip.sender_id.as_deref(), false), sources);
        meters.push(ResolvedMeter {
            flow_id: source.map(|s| s.flow_id.clone()),
            label: String::new(),
            rect: *rect,
            orientation: layout::Orientation::Vertical,
            channels: channels_of(settings.first_channel, Some(settings.channel_count())),
        });
    }
    pipeline::Layout { canvas_width: layout.canvas_width, canvas_height: layout.canvas_height, pips, meters, low_latency: layout.low_latency }
}

/// Löst `device_id` per IS-04-Query-API zu `node_id` auf (gecacht) —
/// identisches Muster wie `omp-video-mixer-me::resolve_node_id` (dortige
/// Doku: "Devices/Nodes ändern sich nicht, solange derselbe Prozess
/// läuft").
async fn resolve_node_id(registry_url: &str, device_id: &str, cache: &Arc<Mutex<HashMap<String, String>>>) -> Option<String> {
    if let Some(cached) = cache.lock().expect("lock poisoned").get(device_id) {
        return Some(cached.clone());
    }
    let registry = RegistryClient::new(registry_url.to_string());
    let device_id_owned = device_id.to_string();
    let result = tokio::task::spawn_blocking(move || registry.get_device(&device_id_owned)).await;
    match result {
        Ok(Ok(device)) => {
            cache.lock().expect("lock poisoned").insert(device_id.to_string(), device.node_id.clone());
            Some(device.node_id)
        }
        Ok(Err(e)) => {
            eprintln!("omp-multiviewer-custom: get_device({device_id}) failed: {e}");
            None
        }
        Err(e) => {
            eprintln!("omp-multiviewer-custom: get_device({device_id}) task panicked: {e}");
            None
        }
    }
}

/// IS-05-Steuerung des Aux-Eingangs „Untertitel“ (Daten-Flow, `video/smpte291`): der Text erscheint im Panel als HTML-Overlay
/// über der Vorschau und — nur auf Wunsch (`burnSubtitle`) — eingebrannt im PGM-Ausgang.
struct SubtitleControl {
    registry: RegistryClient,
    context: Arc<omp_mediaio::mxl::MxlContext>,
    input: Arc<omp_mediaio::mxl::SubtitleInput>,
}

impl ReceiverControl for SubtitleControl {
    fn apply(&self, resource: &ReceiverResource) {
        match (&resource.sender_id, resource.master_enable) {
            (Some(sender_id), true) => match self.registry.get_sender(sender_id) {
                Ok(sender) => match resource.mxl_flow_id().or(sender.flow_id) {
                    Some(flow_id) => {
                        if let Err(e) = self.input.connect(self.context.clone(), &flow_id) {
                            eprintln!("omp-multiviewer-custom: Untertitel-Eingang {flow_id}: {e}");
                        }
                    }
                    None => eprintln!("omp-multiviewer-custom: sender {sender_id} has no flow_id"),
                },
                Err(e) => eprintln!("omp-multiviewer-custom: resolve sender {sender_id} failed: {e}"),
            },
            _ => self.input.disconnect(),
        }
    }
}

// ---------------------------------------------------------------------
// ParamStore
// ---------------------------------------------------------------------

struct MultiviewerCustomStore {
    layout: Arc<Mutex<Layout>>,
    sources: Arc<Mutex<Vec<SourceInfo>>>,
    pipeline: PipelineHandle,
    preview_url: String,
    // Nur für den readonly "pgmFlowId"-Parameter (Introspektion/Debug,
    // gleiches Muster wie omp-capture-cards "flowId") — die eigentliche
    // Registrierung läuft über NodeConfig.senders, unabhängig von diesem
    // Feld.
    pgm_flow_id: String,
    // Benannte, gespeicherte Layouts (s. `NamedLayout`-Doku) — getrennt
    // vom aktuell AKTIVEN `layout` oben.
    saved_layouts: Arc<Mutex<Vec<NamedLayout>>>,
    subtitle: Arc<omp_mediaio::mxl::SubtitleInput>,
    subtitle_connection: Arc<ReceiverConnection<SubtitleControl>>,
    /// Untertitel ins PGM-Bild einbrennen (Standard aus, spart Ressourcen).
    burn: Arc<AtomicBool>,
    /// IS-05-Receiver der schaltbaren Kacheln.
    receivers: routing::Receivers,
}

impl MultiviewerCustomStore {
    /// `POST /state`s eigentliche Anwendung: validieren, übernehmen, SOFORT
    /// (synchron, s. Moduldoku) mit dem aktuellen Quellen-Cache anwenden —
    /// kein Warten auf den nächsten 2s-Discovery-Tick, "explizites
    /// Speichern" (Editor-Konvention dieses Projekts) soll sich sofort
    /// sichtbar auswirken.
    fn apply_layout(&self, mut layout: Layout) -> Result<(), String> {
        validate_layout(&layout)?;
        pad_grid(&mut layout);
        let resolved = {
            let sources = self.sources.lock().expect("lock poisoned");
            resolve(&layout, &sources)
        };
        self.pipeline.set_layout(resolved);
        for pip in &layout.pips {
            self.pipeline.set_alarm(&pip.id, pip.alarm.as_deref());
        }
        *self.layout.lock().expect("lock poisoned") = layout;
        Ok(())
    }

    /// `POST /layouts`: legt ein benanntes Layout an oder überschreibt ein
    /// gleichnamiges (Upsert, s. `NamedLayout`-Doku) — validiert wie
    /// `apply_layout`, wendet es aber NICHT an (reines Ablegen, das
    /// aktuell aktive Layout bleibt unverändert, bis der Bediener es
    /// explizit per `apply` abruft).
    fn save_named_layout(&self, named: NamedLayout) -> Result<(), String> {
        if named.name.trim().is_empty() {
            return Err("layout name must not be empty".to_string());
        }
        validate_layout(&named.layout)?;
        let mut saved = self.saved_layouts.lock().expect("lock poisoned");
        if let Some(existing) = saved.iter_mut().find(|l| l.name == named.name) {
            *existing = named;
        } else {
            saved.push(named);
        }
        Ok(())
    }

    /// `POST /layouts/<name>/apply`: sucht das benannte Layout und wendet
    /// es exakt wie `POST /state` an (dasselbe `apply_layout`) — ein
    /// Preset-Wechsel ist funktional identisch zu "Layout X exportieren,
    /// dann importieren", nur ohne den Datei-Umweg.
    fn apply_named_layout(&self, name: &str) -> Result<(), String> {
        let layout = {
            let saved = self.saved_layouts.lock().expect("lock poisoned");
            saved.iter().find(|l| l.name == name).map(|l| l.layout.clone())
        };
        match layout {
            Some(layout) => self.apply_layout(layout),
            None => Err(format!("no saved layout named {name:?}")),
        }
    }

    /// `DELETE /layouts/<name>` — `Ok(false)`, wenn `name` nicht existiert
    /// (Aufrufer meldet das als 404, kein Fehler-Text nötig).
    fn delete_named_layout(&self, name: &str) -> bool {
        let mut saved = self.saved_layouts.lock().expect("lock poisoned");
        let before = saved.len();
        saved.retain(|l| l.name != name);
        saved.len() != before
    }
}

impl ParamStore for MultiviewerCustomStore {
    fn descriptor(&self) -> Descriptor {
        Descriptor {
            latency: None,
            parameters: vec![
                // JSON-Array [{senderId,label}] der aktuell verfügbaren
                // Quellen — gespeist vom Layout-Editor-Bundle für dessen
                // Quellen-Dropdown je Kachel (gleiche Array-als-String-
                // Ausnahme wie `omp-multiviewer`s "inputs").
                ParamSpec { name: "sources".to_string(), kind: ParamType::String, unit: None, range: None, readonly: true },
                // Wie "sources", aber MXL-Audio-Sender (Quellen der Pegelanzeigen).
                ParamSpec { name: "audioSources".to_string(), kind: ParamType::String, unit: None, range: None, readonly: true },
                ParamSpec { name: "previewUrl".to_string(), kind: ParamType::String, unit: None, range: None, readonly: true },
                // Optionaler PGM-MXL-Ausgang (Nutzerauftrag 2026-08-20) —
                // rein informativ (welchen Flow ein Gateway/Decklink-
                // Ausgang verbinden würde), die eigentliche NMOS-
                // Registrierung läuft unabhängig über NodeConfig.senders.
                ParamSpec { name: "pgmFlowId".to_string(), kind: ParamType::String, unit: None, range: None, readonly: true },
                // Aux-Eingang „Untertitel“: aktueller Text (leer = nichts) als HTML-Overlay im Panel; `burnSubtitle` brennt ihn
                // zusätzlich ins PGM-Bild (Standard aus — spart die Textdarstellung, solange niemand sie braucht).
                ParamSpec { name: "subtitle".to_string(), kind: ParamType::String, unit: None, range: None, readonly: true },
                ParamSpec { name: "subtitleFlowId".to_string(), kind: ParamType::String, unit: None, range: None, readonly: true },
                ParamSpec { name: "burnSubtitle".to_string(), kind: ParamType::Boolean, unit: None, range: None, readonly: false },
            ],
            methods: vec![],
        }
    }

    fn get(&self, name: &str) -> Option<Value> {
        match name {
            "sources" | "audioSources" => {
                let audio = name == "audioSources";
                let sources = self.sources.lock().expect("lock poisoned");
                Some(serde_json::json!(
                    sources
                        .iter()
                        .filter(|s| s.audio == audio)
                        .map(|s| serde_json::json!({"senderId": s.sender_id, "label": s.label}))
                        .collect::<Vec<_>>()
                ))
            }
            "previewUrl" => Some(serde_json::json!(self.preview_url)),
            "pgmFlowId" => Some(serde_json::json!(self.pgm_flow_id)),
            "subtitle" => Some(serde_json::json!(self.subtitle.text())),
            "subtitleFlowId" => Some(serde_json::json!(self.subtitle.connected_flow_id())),
            "burnSubtitle" => Some(serde_json::json!(self.burn.load(Ordering::Relaxed))),
            _ => None,
        }
    }

    fn set(&self, name: &str, value: Value) -> Result<(), SetError> {
        if name == "burnSubtitle" {
            let on = value.as_bool().ok_or(SetError::Unknown)?;
            if self.burn.swap(on, Ordering::Relaxed) != on {
                self.pipeline.set_burn(on);
            }
            return Ok(());
        }
        Err(SetError::ReadOnly)
    }

    fn invoke(&self, _name: &str, _args: &serde_json::Map<String, Value>) -> Result<(), InvokeError> {
        Err(InvokeError::Unknown)
    }

    fn extra_route(&self, method: &str, path: &str, body: &[u8]) -> Option<RawResponse> {
        let path = path.split('?').next().unwrap_or(path);
        if let Some((status, content_type, body)) = self.receivers.handle(method, path, body) {
            return Some(RawResponse { status, content_type, body });
        }
        if let Some((status, content_type, body)) = self.subtitle_connection.handle(method, path, body) {
            return Some(RawResponse { status, content_type, body });
        }
        // Wire-Format `{"state": ...}` auf BEIDEN Seiten — kein
        // Freiraum hier: `orchestrator/internal/snapshots/nodeclient.go`
        // (Backup/Restore, GetState/ApplyState) parst/baut exakt dieses
        // Objekt, ein abweichendes Top-Level-Feld würde dieses Node still
        // vom Snapshot-Mechanismus ausschließen (gleiche Konvention wie
        // `omp-audio-mixer`/`omp-video-mixer-me`s `/state`-Route).
        if method == "GET" && path == "/state" {
            let layout = self.layout.lock().expect("lock poisoned").clone();
            let payload = serde_json::to_vec(&serde_json::json!({ "state": layout })).unwrap_or_default();
            return Some(RawResponse { status: 200, content_type: "application/json", body: payload });
        }
        if method == "POST" && path == "/state" {
            let parsed: Result<Value, _> = serde_json::from_slice(body);
            let layout = match parsed {
                Ok(v) => serde_json::from_value::<Layout>(v.get("state").cloned().unwrap_or(Value::Null)),
                Err(e) => Err(e),
            };
            return Some(match layout {
                Ok(layout) => match self.apply_layout(layout) {
                    Ok(()) => RawResponse { status: 200, content_type: "application/json", body: br#"{"ok":true}"#.to_vec() },
                    Err(e) => RawResponse {
                        status: 400,
                        content_type: "application/json",
                        body: serde_json::to_vec(&serde_json::json!({"error": e})).unwrap_or_default(),
                    },
                },
                Err(e) => RawResponse {
                    status: 400,
                    content_type: "application/json",
                    body: serde_json::to_vec(&serde_json::json!({"error": format!("invalid state document: {e}")})).unwrap_or_default(),
                },
            });
        }

        // Benannte Layouts (Nutzerauftrag 2026-08-20, s. `NamedLayout`-
        // Doku) — gleiches Registrierungsmuster wie `/plugins`/
        // `/plugins/<name>` (orchestrator/internal/httpapi/server.go:
        // ein `{name}`-Platzhalter pro Route).
        if method == "GET" && path == "/layouts" {
            let saved = self.saved_layouts.lock().expect("lock poisoned").clone();
            let payload = serde_json::to_vec(&serde_json::json!({ "layouts": saved })).unwrap_or_default();
            return Some(RawResponse { status: 200, content_type: "application/json", body: payload });
        }
        if method == "POST" && path == "/layouts" {
            let parsed: Result<NamedLayout, _> = serde_json::from_slice(body);
            return Some(match parsed {
                Ok(named) => match self.save_named_layout(named) {
                    Ok(()) => RawResponse { status: 200, content_type: "application/json", body: br#"{"ok":true}"#.to_vec() },
                    Err(e) => RawResponse {
                        status: 400,
                        content_type: "application/json",
                        body: serde_json::to_vec(&serde_json::json!({"error": e})).unwrap_or_default(),
                    },
                },
                Err(e) => RawResponse {
                    status: 400,
                    content_type: "application/json",
                    body: serde_json::to_vec(&serde_json::json!({"error": format!("invalid layout document: {e}")})).unwrap_or_default(),
                },
            });
        }
        if let Some(name) = path.strip_prefix("/layouts/").and_then(|rest| rest.strip_suffix("/apply"))
            && method == "POST"
        {
            let name = urlencoding_decode(name);
            return Some(match self.apply_named_layout(&name) {
                Ok(()) => RawResponse { status: 200, content_type: "application/json", body: br#"{"ok":true}"#.to_vec() },
                Err(e) => RawResponse {
                    status: 404,
                    content_type: "application/json",
                    body: serde_json::to_vec(&serde_json::json!({"error": e})).unwrap_or_default(),
                },
            });
        }
        if let Some(name) = path.strip_prefix("/layouts/")
            && method == "DELETE"
        {
            let name = urlencoding_decode(name);
            return Some(if self.delete_named_layout(&name) {
                RawResponse { status: 200, content_type: "application/json", body: br#"{"ok":true}"#.to_vec() }
            } else {
                RawResponse {
                    status: 404,
                    content_type: "application/json",
                    body: serde_json::to_vec(&serde_json::json!({"error": format!("no saved layout named {name:?}")})).unwrap_or_default(),
                }
            });
        }

        uibundle::route(method, path)
    }
}

/// Minimaler `%XX`-Decoder für den `<name>`-Pfadsegment-Anteil von
/// `/layouts/<name>`/`/layouts/<name>/apply` — Layout-Namen sind
/// Nutzertext (Leerzeichen/Sonderzeichen erwartet), der Node-Server
/// selbst dekodiert den Pfad nicht (`omp_node_sdk::server`s generische
/// `/params/<name>`-Route braucht das nicht, dort sind Namen immer
/// einfache Bezeichner) — keine externe Dependency nur für diesen einen
/// Anwendungsfall, `serde_urlencoded`/`url` sind sonst nirgends im
/// Crate-Graphen dieses Nodes nötig.
fn urlencoding_decode(s: &str) -> String {
    let bytes = s.as_bytes();
    let mut out = Vec::with_capacity(bytes.len());
    let mut i = 0;
    while i < bytes.len() {
        // Auf Byte-Ebene statt `&s[i+1..i+3]` (Nutzerfund-Kategorie
        // "kein Absturz bei Fehleingabe"): eine Str-Slice-Indexierung
        // würde bei fehlerhafter/mehrbyte-UTF-8-Eingabe nach einem
        // einzelnen `%` mit "byte index is not a char boundary"
        // panicken — `str::from_utf8` liefert stattdessen ein `Result`.
        if bytes[i] == b'%'
            && i + 2 < bytes.len()
            && let Ok(hex) = std::str::from_utf8(&bytes[i + 1..i + 3])
            && let Ok(byte) = u8::from_str_radix(hex, 16)
        {
            out.push(byte);
            i += 3;
            continue;
        }
        if bytes[i] == b'+' {
            out.push(b' ');
        } else {
            out.push(bytes[i]);
        }
        i += 1;
    }
    String::from_utf8_lossy(&out).into_owned()
}

// ---------------------------------------------------------------------
// main
// ---------------------------------------------------------------------

#[tokio::main(flavor = "current_thread")]
async fn main() -> Result<(), Box<dyn std::error::Error + Send + Sync>> {
    let label = env_or("OMP_LABEL", "Multiviewer");
    let host = env_or("OMP_HOST", "127.0.0.1");
    let port: u16 = env_or("OMP_PORT", "9430").parse()?;
    let registry_url = env_or("OMP_REGISTRY_URL", "http://127.0.0.1:8010");
    let nats_url = env_or("OMP_NATS_URL", "nats://localhost:4222");
    let domain = env_or("OMP_MXL_DOMAIN", "/dev/shm/omp-mxl");
    // Default 0 (freier Port vom OS), gleicher Grund wie
    // `omp-multiviewer`s OMP_MULTIVIEWER_PREVIEW_PORT: mehrere Instanzen
    // dürfen sich keinen festen Preview-Port teilen.
    let preview_port: u16 = env_or("OMP_MULTIVIEWER_CUSTOM_PREVIEW_PORT", "0").parse()?;
    let instance_id = std::env::var("OMP_INSTANCE_ID").ok();

    let broadcaster = Arc::new(omp_mediaio::preview::Broadcaster::new());
    let preview_heartbeat = Arc::new(AtomicU64::new(0));
    let actual_preview_port = omp_mediaio::preview::spawn(&format!("0.0.0.0:{preview_port}"), broadcaster.clone(), preview_heartbeat.clone())?;
    let preview_url = format!("http://{host}:{actual_preview_port}/preview");

    let (tx, mut rx) = tokio::sync::mpsc::unbounded_channel::<pipeline::Event>();
    let shutdown = Arc::new(AtomicBool::new(false));
    let (ready_tx, ready_rx) = tokio::sync::oneshot::channel();

    // Optionaler PGM-MXL-Ausgang (Nutzerauftrag 2026-08-20, s.
    // pipeline::Config::pgm_flow_id-Doku) — stabile Flow-UUID über die
    // gesamte Prozesslaufzeit, gleiche Konvention wie omp-capture-cards
    // flow_id.
    let pgm_flow_id = omp_node_sdk::idgen::new_v4();
    let subtitle_context = Arc::new(omp_mediaio::mxl::MxlContext::new(&domain)?);
    let subtitle = Arc::new(omp_mediaio::mxl::SubtitleInput::new());
    {
        let diag_subtitle = subtitle.clone();
        omp_node_sdk::diag::register("subtitle", Arc::new(move || diag_subtitle.diag_snapshot()));
    }
    let burn = Arc::new(AtomicBool::new(env_or("OMP_MULTIVIEWER_SUBTITLE_BURN", "0") == "1"));
    let pipeline_config = pipeline::Config { domain, pgm_flow_id: pgm_flow_id.clone(), label: label.clone() };
    let (subtitle_for_pipeline, initial_burn) = (subtitle.clone(), burn.load(Ordering::Relaxed));
    let pipeline_shutdown = shutdown.clone();
    let broadcaster_for_pipeline = broadcaster.clone();
    let pipeline_heartbeat = Arc::new(AtomicU64::new(0));
    let pipeline_heartbeat_thread = pipeline_heartbeat.clone();
    let pipeline_thread = std::thread::spawn(move || {
        pipeline::run(pipeline_config, broadcaster_for_pipeline, tx, pipeline_shutdown, ready_tx, pipeline_heartbeat_thread, subtitle_for_pipeline, initial_burn)
    });

    let pipeline_handle = match ready_rx.await {
        Ok(Ok(handle)) => handle,
        Ok(Err(e)) => {
            eprintln!("omp-multiviewer-custom: pipeline init failed: {e}");
            return Err(e.into());
        }
        Err(_) => {
            eprintln!("omp-multiviewer-custom: pipeline thread ended before reporting readiness");
            return Err("pipeline thread ended before reporting readiness".into());
        }
    };

    let layout = Arc::new(Mutex::new(Layout::default()));
    let sources = Arc::new(Mutex::new(Vec::<SourceInfo>::new()));
    let media_ready_pipeline = pipeline_handle.clone();

    let subtitle_receiver_id = omp_node_sdk::idgen::new_v4();
    let subtitle_connection = Arc::new(ReceiverConnection::new(
        subtitle_receiver_id.clone(),
        SubtitleControl { registry: RegistryClient::new(registry_url.clone()), context: subtitle_context, input: subtitle.clone() },
    ));
    let subtitle_label = format!("{label} Untertitel");
    let receivers = routing::Receivers::default();
    let router = routing::Router { layout: layout.clone(), sources: sources.clone(), pipeline: pipeline_handle.clone() };
    let node_label = label.clone();
    let receiver_seed = instance_id.clone().unwrap_or_else(|| label.clone());
    let store: Arc<dyn ParamStore> = Arc::new(MultiviewerCustomStore {
        layout: layout.clone(),
        sources: sources.clone(),
        pipeline: pipeline_handle.clone(),
        preview_url,
        pgm_flow_id: pgm_flow_id.clone(),
        saved_layouts: Arc::new(Mutex::new(Vec::new())),
        subtitle,
        subtitle_connection,
        burn,
        receivers: receivers.clone(),
    });

    let handle = omp_node_sdk::start(
        NodeConfig {
            label,
            host,
            port,
            registry_url: registry_url.clone(),
            nats_url: nats_url.clone(),
            senders: vec![SenderSpec {
                transport: Some(TRANSPORT_MXL.to_string()),
                flow: Some(FlowSpec::Video {
                    id: Some(pgm_flow_id.clone()),
                    frame_width: DEFAULT_CANVAS_WIDTH,
                    frame_height: DEFAULT_CANVAS_HEIGHT,
                    grain_rate_numerator: 25,
                    grain_rate_denominator: 1,
                }),
                tags: HashMap::new(),
                ..Default::default()
            }],
            receivers: vec![ReceiverSpec {
                id: Some(subtitle_receiver_id),
                transport: Some(TRANSPORT_MXL.to_string()),
                media_types: Some(vec!["video/smpte291".to_string()]),
                label: Some(subtitle_label),
                ..Default::default()
            }],
            instance_id,
            media_ready: omp_node_sdk::MediaReadySource::Probe(Arc::new(move || media_ready_pipeline.media_ready())),
        },
        store,
    )
    .await?;

    handle.register_worker("pipeline", pipeline_heartbeat);
    handle.register_worker("preview-accept", preview_heartbeat);

    let node_id_cache: Arc<Mutex<HashMap<String, String>>> = Arc::new(Mutex::new(HashMap::new()));
    // pip_id -> node_id der aktuell zugewiesenen Quelle (s.
    // `discovery_loop`/`tally_loop`-Doku) — getrennt vom `node_id_cache`
    // oben (device_id -> node_id, prozessweit gültig): diese Map ist
    // layout-abhängig und wird bei jedem Discovery-Tick komplett ersetzt.
    let pip_node_ids: Arc<Mutex<HashMap<String, String>>> = Arc::new(Mutex::new(HashMap::new()));
    let discovery = discovery_loop(
        registry_url,
        layout.clone(),
        sources,
        pipeline_handle.clone(),
        node_id_cache,
        pip_node_ids.clone(),
        pgm_flow_id,
    );
    let tally = tally_loop(nats_url, pipeline_handle, pip_node_ids);
    let routing = async {
        let mut interval = tokio::time::interval(Duration::from_millis(500));
        loop {
            interval.tick().await;
            receivers.reconcile(&handle, &router, &node_label, &receiver_seed).await;
        }
    };

    let events = async {
        while let Some(event) = rx.recv().await {
            match event {
                pipeline::Event::Error(message) => {
                    // Fehlercode [OMP-nnnn] voranstellen, wenn die Meldung einem Katalogeintrag entspricht (Kap. 72.8)
                    let message = omp_node_sdk::errcode::tag(&message);
                    eprintln!("omp-multiviewer-custom: pipeline error: {message}");
                    handle.publish_alert(message).await;
                }
            }
        }
    };

    tokio::select! {
        _ = tokio::signal::ctrl_c() => {
            eprintln!("omp-multiviewer-custom: shutdown requested");
        }
        _ = events => {
            eprintln!("omp-multiviewer-custom: pipeline thread ended");
        }
        _ = discovery => {
            eprintln!("omp-multiviewer-custom: discovery loop ended");
        }
        () = routing => {}
        _ = tally => {
            eprintln!("omp-multiviewer-custom: tally loop ended");
        }
    }

    shutdown.store(true, Ordering::Relaxed);
    let _ = pipeline_thread.join();

    Ok(())
}

/// Pollt alle 2s die IS-04-Query-API nach MXL-Video-Sendern (Cache für
/// `MultiviewerCustomStore::apply_layout`s synchronen Pfad, s. Moduldoku),
/// löst danach das AKTUELL konfigurierte Layout gegen den frischen Cache
/// erneut auf (holt eine beim letzten `POST /state` noch nicht
/// auflösbare Quelle nach, sobald sie erscheint) und aktualisiert die
/// Tally-Node-ID-Zuordnung (`pip_node_ids`) für `tally_loop`.
async fn discovery_loop(
    registry_url: String,
    layout: Arc<Mutex<Layout>>,
    sources: Arc<Mutex<Vec<SourceInfo>>>,
    pipeline: PipelineHandle,
    node_id_cache: Arc<Mutex<HashMap<String, String>>>,
    pip_node_ids: Arc<Mutex<HashMap<String, String>>>,
    pgm_flow_id: String,
) {
    let registry = RegistryClient::new(registry_url.clone());
    let mut interval = tokio::time::interval(Duration::from_secs(2));
    loop {
        interval.tick().await;
        let registry_for_poll = registry.clone();
        let pgm_flow_id_for_poll = pgm_flow_id.clone();
        let result = tokio::task::spawn_blocking(move || discover_sources(&registry_for_poll, &pgm_flow_id_for_poll)).await;
        let discovered = match result {
            Ok(Ok(discovered)) => discovered,
            Ok(Err(e)) => {
                eprintln!("omp-multiviewer-custom: discovery poll failed: {e}");
                continue;
            }
            Err(e) => {
                eprintln!("omp-multiviewer-custom: discovery poll task panicked: {e}");
                continue;
            }
        };
        *sources.lock().expect("lock poisoned") = discovered.clone();

        let current_layout = layout.lock().expect("lock poisoned").clone();
        pipeline.set_layout(resolve(&current_layout, &discovered));

        // Tally-Node-ID-Zuordnung (pip_id -> node_id) neu aufbauen, s.
        // `tally_loop` — nur für Kacheln mit einer aktuell auflösbaren
        // Quelle; kompletter Ersatz statt Merge, damit eine entfernte/
        // nicht mehr auflösbare Kachel automatisch aus der Zuordnung
        // verschwindet (gleiche Überlegung wie `omp-multiviewer::
        // discovery_loop`s `activated_lowres`-Abgleich).
        let mut new_pip_node_ids = HashMap::new();
        for pip in &current_layout.pips {
            let Some(sender_id) = &pip.sender_id else { continue };
            let Some(source) = discovered.iter().find(|s| &s.sender_id == sender_id) else { continue };
            if let Some(node_id) = resolve_node_id(&registry_url, &source.device_id, &node_id_cache).await {
                new_pip_node_ids.insert(pip.id.clone(), node_id);
            }
        }
        *pip_node_ids.lock().expect("lock poisoned") = new_pip_node_ids;
    }
}

/// Abonniert `omp.tally.>` (s. `omp_node_sdk::health::subscribe_tally`,
/// erste Nutzung durch `omp-audio-mixer`s Audio-Follow-Video, hier
/// zweite) und färbt bei jedem Event den Rahmen JEDER Kachel um, deren
/// zugewiesene Quelle laut `pip_node_ids` (von `discovery_loop`
/// gepflegt) zu `node_id` gehört — mehrere Kacheln dürfen dieselbe
/// Quelle zeigen (z. B. Übersicht + Detail derselben Kamera), beide
/// sollen tally-fähig sein.
async fn tally_loop(nats_url: String, pipeline: PipelineHandle, pip_node_ids: Arc<Mutex<HashMap<String, String>>>) {
    let mut subscription = match health::subscribe_tally(&nats_url, &health::NatsTlsConfig::from_env()).await {
        Ok(s) => s,
        Err(e) => {
            eprintln!("omp-multiviewer-custom: tally subscribe failed, Tally-Anzeige inaktiv: {e}");
            return;
        }
    };
    // Kapitel 51: mehrere Geber je Quelle — Gesamtzustand statt „letzter Geber gewinnt“.
    let mut board = health::TallyBoard::new();
    while let Some(event) = subscription.next_event().await {
        let Some(on) = board.apply(&event) else { continue };
        let node_id = event.target;
        let matching: Vec<String> = pip_node_ids
            .lock()
            .expect("lock poisoned")
            .iter()
            .filter(|(_, nid)| **nid == node_id)
            .map(|(pip_id, _)| pip_id.clone())
            .collect();
        for pip_id in matching {
            pipeline.set_tally(&pip_id, on);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn pip(id: &str, sender_id: Option<&str>) -> PipConfig {
        PipConfig { id: id.to_string(), sender_id: sender_id.map(str::to_string), width: 480, height: 270, ..PipConfig::default() }
    }

    #[test]
    fn validate_layout_accepts_empty_layout() {
        assert!(validate_layout(&Layout::default()).is_ok());
    }

    #[test]
    fn validate_layout_rejects_canvas_below_minimum() {
        let layout = Layout { canvas_width: 8, canvas_height: 1080, ..Layout::default() };
        assert!(validate_layout(&layout).is_err());
    }

    #[test]
    fn validate_layout_rejects_canvas_above_maximum() {
        let layout = Layout { canvas_width: 99999, canvas_height: 1080, ..Layout::default() };
        assert!(validate_layout(&layout).is_err());
    }

    #[test]
    fn validate_layout_rejects_pip_below_minimum_size() {
        let mut layout = Layout::default();
        layout.pips.push(PipConfig { width: 4, height: 4, ..pip("p1", None) });
        assert!(validate_layout(&layout).is_err());
    }

    #[test]
    fn validate_layout_rejects_empty_pip_id() {
        let mut layout = Layout::default();
        layout.pips.push(pip("", None));
        assert!(validate_layout(&layout).is_err());
    }

    #[test]
    fn validate_layout_rejects_duplicate_pip_ids() {
        let mut layout = Layout::default();
        layout.pips.push(pip("p1", None));
        layout.pips.push(pip("p1", None));
        assert!(validate_layout(&layout).is_err());
    }

    #[test]
    fn validate_layout_accepts_well_formed_pips() {
        let mut layout = Layout::default();
        layout.pips.push(pip("p1", Some("sender-1")));
        layout.pips.push(pip("p2", None));
        assert!(validate_layout(&layout).is_ok());
    }

    fn source(sender_id: &str, flow_id: &str) -> SourceInfo {
        SourceInfo { sender_id: sender_id.to_string(), label: "Label".to_string(), flow_id: flow_id.to_string(), device_id: "dev-1".to_string(), audio: false, tags: Vec::new(), group: None }
    }

    #[test]
    fn resolve_maps_known_sender_to_its_flow_id() {
        let mut layout = Layout::default();
        layout.pips.push(pip("p1", Some("sender-1")));
        let resolved = resolve(&layout, &[source("sender-1", "flow-1")]).pips;
        assert_eq!(resolved.len(), 1);
        assert_eq!(resolved[0].flow_id.as_deref(), Some("flow-1"));
    }

    #[test]
    fn resolve_carries_the_source_label_not_the_sender_id() {
        // Nutzerfund 2026-08-20: die Kachel muss den menschenlesbaren
        // Quellen-Label zeigen, nie die rohe senderId.
        let mut layout = Layout::default();
        layout.pips.push(pip("p1", Some("sender-1")));
        let resolved = resolve(&layout, &[source("sender-1", "flow-1")]).pips;
        assert_eq!(resolved[0].source_label.as_deref(), Some("Label"));
    }

    #[test]
    fn resolve_leaves_source_label_none_without_a_resolvable_source() {
        let mut layout = Layout::default();
        layout.pips.push(pip("p1", None));
        let resolved = resolve(&layout, &[source("sender-1", "flow-1")]).pips;
        assert_eq!(resolved[0].source_label, None);
    }

    #[test]
    fn resolve_leaves_unassigned_pip_without_flow_id() {
        let mut layout = Layout::default();
        layout.pips.push(pip("p1", None));
        let resolved = resolve(&layout, &[source("sender-1", "flow-1")]).pips;
        assert_eq!(resolved[0].flow_id, None);
    }

    #[test]
    fn resolve_falls_back_to_none_for_a_currently_unresolvable_sender() {
        // Live gefundenes Szenario (s. Moduldoku "zwei getrennte
        // Auflösungspfade"): eine gewählte, aber (noch) nicht im
        // Quellen-Cache stehende senderId darf den Start nicht
        // blockieren, sondern zeigt die Platzhalter-Kachel.
        let mut layout = Layout::default();
        layout.pips.push(pip("p1", Some("sender-offline")));
        let resolved = resolve(&layout, &[source("sender-1", "flow-1")]).pips;
        assert_eq!(resolved[0].flow_id, None);
    }

    #[test]
    fn urlencoding_decode_handles_spaces_and_percent_sequences() {
        assert_eq!(urlencoding_decode("Regie%201"), "Regie 1");
        assert_eq!(urlencoding_decode("Regie+1"), "Regie 1");
        assert_eq!(urlencoding_decode("plain"), "plain");
    }

    #[test]
    fn urlencoding_decode_does_not_panic_on_malformed_percent_sequence() {
        // Live gefundene Absturzkategorie (dieselbe Session, s.
        // omp-capture-card-Historie): eine Str-Slice-Indexierung nach einem
        // einzelnen "%" hätte bei mehrbyte-UTF-8-Folgezeichen mit
        // "byte index is not a char boundary" paniken können —
        // `urlencoding_decode` nutzt bewusst `str::from_utf8` (Result)
        // statt einer Slice-Indexierung, dieser Test belegt es.
        assert_eq!(urlencoding_decode("%"), "%");
        assert_eq!(urlencoding_decode("%2"), "%2");
        assert_eq!(urlencoding_decode("%zz"), "%zz");
        assert_eq!(urlencoding_decode("100%€"), "100%€");
    }

    #[test]
    fn alarm_level_is_validated_and_optional() {
        let mut layout = Layout::default();
        layout.pips.push(PipConfig { alarm: Some("bad".into()), ..pip("p1", None) });
        layout.pips.push(PipConfig { alarm: Some(String::new()), ..pip("p2", None) });
        layout.pips.push(pip("p3", None));
        assert!(validate_layout(&layout).is_ok());
        layout.pips.push(PipConfig { alarm: Some("rot".into()), ..pip("p4", None) });
        assert!(validate_layout(&layout).unwrap_err().contains("alarm"));
    }

    #[test]
    fn grid_mode_pads_pips_and_ignores_their_geometry() {
        let mut layout = Layout { grid: Some(4), ..Layout::default() };
        layout.pips.push(PipConfig { width: 0, height: 0, ..pip("p1", Some("sender-1")) });
        assert!(validate_layout(&layout).is_ok());
        pad_grid(&mut layout);
        assert_eq!(layout.pips.len(), 4);
        assert!(validate_layout(&layout).is_ok());
        let r = resolve(&layout, &[source("sender-1", "flow-1")]);
        assert_eq!((r.pips.len(), r.pips[0].width, r.pips[0].height), (4, 640, 360));
        assert_eq!(r.pips[0].flow_id.as_deref(), Some("flow-1"));
        layout.grid = Some(1);
        assert_eq!(resolve(&layout, &[]).pips.len(), 1);
        layout.grid = Some(37);
        assert!(validate_layout(&layout).is_err());
    }

    fn meter(id: &str, sender_id: Option<&str>, edge: Edge, umd: &str) -> MeterConfig {
        MeterConfig { id: id.into(), sender_id: sender_id.map(str::to_string), edge, umd: umd.into(), follow: String::new(), channels: None, first_channel: None }
    }

    #[test]
    fn pip_meter_takes_the_companion_audio_and_follows_a_tag() {
        let src = |id: &str, label: &str, audio, group: &str, tags: &[&str]| SourceInfo {
            label: label.into(),
            audio,
            group: Some(group.into()),
            device_id: group.into(),
            tags: tags.iter().map(|t| t.to_string()).collect(),
            ..source(id, id)
        };
        let sources = [
            src("v", "Cam", false, "cam", &[]),
            src("a1", "Cam Ambience", true, "cam", &[]),
            src("a2", "Cam Programme", true, "cam", &["role.st-pt"]),
            src("m", "Mixer ST-PT", true, "mix", &[]),
        ];
        let video = Some(&sources[0]);
        let pick = |follow: &str, id: Option<&str>, video| {
            let m = PipMeters { follow: follow.into(), sender_id: id.map(str::to_string), ..PipMeters::default() };
            pip_audio(&m, video, &sources).map(|s| s.sender_id.as_str())
        };
        assert_eq!(pick("", None, video), Some("a1"));
        assert_eq!(pick("ST-PT", None, video), Some("a2"));
        assert_eq!(pick("ST-PT", None, None), Some("a2"));
        assert_eq!(pick("mixer, st-pt", None, video), Some("m"));
        assert_eq!(pick("ST-PT", Some("m"), video), Some("m"));
        assert_eq!(pick("nix", None, video), None);
        assert_eq!(pick("role.st-pt", None, video), Some("a2"));

        let mut layout = Layout { grid: Some(4), ..Layout::default() };
        layout.pips.push(PipConfig { meters: Some(PipMeters::default()), ..pip("p1", Some("v")) });
        pad_grid(&mut layout);
        let r = resolve(&layout, &sources);
        assert_eq!(r.meters.len(), 1);
        assert_eq!(r.meters[0].flow_id.as_deref(), Some("a1"));
        assert!(r.pips[0].video.width < r.pips[0].width);
        assert!(r.meters[0].rect.x >= r.pips[0].video.x + r.pips[0].video.width as i32);
        assert_eq!(r.pips[1].video.width, r.pips[1].width);
    }

    #[test]
    fn meters_shrink_the_video_area_and_resolve_only_audio_sources() {
        let mut layout = Layout::default();
        layout.pips.push(PipConfig { width: 1280, height: 720, ..pip("p1", None) });
        layout.meters.push(meter("m1", Some("a"), Edge::Left, ""));
        layout.meters.push(meter("m2", Some("sender-1"), Edge::Right, "PGM"));
        let audio = SourceInfo { audio: true, ..source("a", "flow-a") };
        let r = resolve(&layout, &[audio, source("sender-1", "flow-1")]);
        assert_eq!((r.meters[0].flow_id.as_deref(), r.meters[1].flow_id.as_deref()), (Some("flow-a"), None));
        assert_eq!(r.meters[1].label, "PGM");
        assert_eq!((r.pips[0].x, r.pips[0].width), (40, 1200));
    }

    #[test]
    fn old_layout_documents_still_parse_and_stay_unchanged_on_output() {
        let layout: Layout = serde_json::from_str(r#"{"canvasWidth":1280,"canvasHeight":720,"pips":[]}"#).unwrap();
        assert_eq!(layout, Layout::default());
        let out = serde_json::to_string(&layout).unwrap();
        assert!(!out.contains("grid") && !out.contains("meters\"") && !out.contains("lowLatency"), "{out}");
    }

    /// Gemeinsame Fälle mit der JavaScript-Nachbildung im Editor (`ui/geometry_test.ts`). Nach gewollten Änderungen
    /// neu schreiben: `OMP_WRITE_FIXTURES=1 cargo test -p omp-multiviewer-custom geometry_fixture`.
    #[test]
    fn geometry_fixture() {
        let edge_meter = |i: usize, edge| meter(&format!("m{i}"), None, edge, "");
        let mut cases = Vec::new();
        for (w, h) in [(1280, 720), (1920, 1080)] {
            for grid in [None, Some(1), Some(3), Some(10), Some(36)] {
                for per_edge in [[0, 0, 0, 0], [2, 1, 0, 0], [0, 0, 3, 7], [9, 9, 9, 9]] {
                    for flipped in [false, true] {
                        let mut layout = Layout { canvas_width: w, canvas_height: h, grid, ..Layout::default() };
                        layout.pips.push(PipConfig { x: 101, y: 33, width: 641, height: 359, ..pip("p1", None) });
                        let side = if flipped { Side::Left } else { Side::Right };
                        let coupled = PipMeters { side, channels: (per_edge[0] > 0).then_some(8), ..PipMeters::default() };
                        layout.pips.push(PipConfig { x: 5, y: 7, width: 333, height: 191, meters: Some(coupled), ..pip("p2", None) });
                        for (edge, n) in [Edge::Left, Edge::Right, Edge::Top, Edge::Bottom].into_iter().zip(per_edge) {
                            for _ in 0..n {
                                layout.meters.push(edge_meter(layout.meters.len(), edge));
                            }
                        }
                        if flipped {
                            use layout::Orientation::{Horizontal, Vertical};
                            layout.meter_orientation = Orientations { left: Horizontal, right: Horizontal, top: Vertical, bottom: Vertical };
                        }
                        cases.push(serde_json::json!({ "layout": layout, "geometry": geometry(&layout) }));
                    }
                }
            }
        }
        let path = concat!(env!("CARGO_MANIFEST_DIR"), "/ui/geometry_cases.json");
        let text = serde_json::to_string(&cases).unwrap() + "\n";
        if std::env::var_os("OMP_WRITE_FIXTURES").is_some() {
            std::fs::write(path, &text).unwrap();
        }
        assert_eq!(std::fs::read_to_string(path).unwrap_or_default(), text, "Geometrie geändert: Fixture neu schreiben und die JS-Nachbildung anpassen");
    }
}
