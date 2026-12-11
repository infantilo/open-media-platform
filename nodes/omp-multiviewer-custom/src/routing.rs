//! Kacheln als IS-05-Ziele: jede als schaltbar markierte Kachel bekommt einen Video-Receiver. Eine Kachel mit
//! gekoppeltem Pegel ist immer ein Ziel (Video- und Audio-Receiver), auch ohne Markierung. Eine Schaltung (X/Y-Panel, Flow-Editor) schreibt die Quelle in dasselbe
//! Layout, das auch der Editor bearbeitet; umgekehrt meldet der Receiver eine im Editor gewählte Quelle als aktiv.
//! Die Receiver einer Kachel tragen den Tag `group.pip-<n>`, damit das X/Y-Panel sie als ein Ziel führt.

use std::collections::HashMap;
use std::sync::{Arc, Mutex};

use omp_node_sdk::ReceiverSpec;
use omp_node_sdk::connection::{ReceiverConnection, ReceiverControl, ReceiverResource};
use omp_node_sdk::is04::TRANSPORT_MXL;
use omp_node_sdk::node::NodeHandle;

use crate::{Layout, SourceInfo, follow_tag, resolve};
use crate::pipeline::PipelineHandle;

/// Zustand, in den eine Schaltung schreibt.
#[derive(Clone)]
pub struct Router {
    pub layout: Arc<Mutex<Layout>>,
    pub sources: Arc<Mutex<Vec<SourceInfo>>>,
    pub pipeline: PipelineHandle,
}

impl Router {
    fn route(&self, pip_id: &str, audio: bool, sender_id: Option<&str>) {
        let mut layout = self.layout.lock().expect("lock poisoned");
        if !set_source(&mut layout, pip_id, audio, sender_id) {
            return;
        }
        let sources = self.sources.lock().expect("lock poisoned");
        self.pipeline.set_layout(resolve(&layout, &sources));
    }
}

/// Trägt die Quelle ein; `false`, wenn sich nichts ändert.
fn set_source(layout: &mut Layout, pip_id: &str, audio: bool, sender_id: Option<&str>) -> bool {
    let Some(pip) = layout.pips.iter_mut().find(|p| p.id == pip_id) else { return false };
    let slot = match (audio, pip.meters.as_mut()) {
        (false, _) => &mut pip.sender_id,
        (true, Some(m)) => &mut m.sender_id,
        (true, None) => return false,
    };
    if slot.as_deref() == sender_id {
        return false;
    }
    *slot = sender_id.map(str::to_string);
    true
}

pub struct PipControl {
    router: Router,
    pip_id: String,
    audio: bool,
    /// Zuletzt mit dem Receiver abgeglichene Quelle.
    known: Arc<Mutex<Option<String>>>,
}

impl ReceiverControl for PipControl {
    fn apply(&self, resource: &ReceiverResource) {
        let sender = resource.sender_id.clone().filter(|_| resource.master_enable);
        *self.known.lock().expect("lock poisoned") = sender.clone();
        self.router.route(&self.pip_id, self.audio, sender.as_deref());
    }
}

/// Ein gewünschter bzw. registrierter Receiver.
#[derive(Debug, Clone, PartialEq)]
struct Wanted {
    pip_id: String,
    audio: bool,
    label: String,
    tags: Vec<String>,
    sender_id: Option<String>,
}

fn wanted(layout: &Layout, node_label: &str) -> Vec<Wanted> {
    let shown = layout.grid.map_or(layout.pips.len(), |n| n as usize);
    let mut out = Vec::new();
    for (i, pip) in layout.pips.iter().take(shown).enumerate().filter(|(_, p)| p.routable || p.meters.is_some()) {
        let n = i + 1;
        let group = format!("group.pip-{n}");
        out.push(Wanted {
            pip_id: pip.id.clone(),
            audio: false,
            label: format!("{node_label} PiP {n} Video"),
            tags: vec![group.clone()],
            sender_id: pip.sender_id.clone(),
        });
        if let Some(m) = &pip.meters {
            let mut tags = vec![group];
            tags.extend(m.follow.split(',').filter_map(follow_tag));
            out.push(Wanted { pip_id: pip.id.clone(), audio: true, label: format!("{node_label} PiP {n} Audio"), tags, sender_id: m.sender_id.clone() });
        }
    }
    out
}

/// Gleichbleibende Receiver-ID je Instanz, Kachel und Medienart (gespeicherte Verbindungen überleben einen Neustart).
fn stable_id(seed: &str, pip_id: &str, audio: bool) -> String {
    let fnv = |start: u64| {
        format!("{seed}/{pip_id}/{audio}").bytes().fold(start, |h, b| (h ^ u64::from(b)).wrapping_mul(0x0100_0000_01b3))
    };
    let (a, b) = (fnv(0xcbf2_9ce4_8422_2325), fnv(0x8422_2325_cbf2_9ce4));
    format!(
        "{:08x}-{:04x}-4{:03x}-8{:03x}-{:012x}",
        a >> 32,
        (a >> 16) & 0xffff,
        a & 0xfff,
        b >> 52,
        b & 0xffff_ffff_ffff
    )
}

struct Entry {
    id: String,
    wanted: Wanted,
    connection: Arc<ReceiverConnection<PipControl>>,
    known: Arc<Mutex<Option<String>>>,
}

/// Die registrierten Kachel-Receiver.
#[derive(Clone, Default)]
pub struct Receivers(Arc<Mutex<HashMap<(String, bool), Arc<Entry>>>>);

impl Receivers {
    /// IS-05-Anfrage an einen der Receiver.
    pub fn handle(&self, method: &str, path: &str, body: &[u8]) -> Option<(u16, &'static str, Vec<u8>)> {
        let entries: Vec<Arc<Entry>> = self.0.lock().expect("lock poisoned").values().cloned().collect();
        entries.iter().find_map(|e| e.connection.handle(method, path, body))
    }

    /// Gleicht die Registrierung mit dem Layout ab: Receiver anlegen/entfernen, im Editor geänderte Quellen als
    /// aktive Verbindung übernehmen.
    pub async fn reconcile(&self, handle: &NodeHandle, router: &Router, node_label: &str, seed: &str) {
        let target = wanted(&router.layout.lock().expect("lock poisoned"), node_label);
        let current: Vec<Arc<Entry>> = self.0.lock().expect("lock poisoned").values().cloned().collect();
        for e in &current {
            let keep = target
                .iter()
                .any(|w| (&w.pip_id, w.audio, &w.label, &w.tags) == (&e.wanted.pip_id, e.wanted.audio, &e.wanted.label, &e.wanted.tags));
            if !keep {
                self.0.lock().expect("lock poisoned").remove(&(e.wanted.pip_id.clone(), e.wanted.audio));
                if let Err(err) = handle.remove_receiver(&e.id).await {
                    eprintln!("omp-multiviewer-custom: Receiver {} entfernen: {err}", e.wanted.label);
                }
            }
        }
        for w in target {
            let key = (w.pip_id.clone(), w.audio);
            let existing = self.0.lock().expect("lock poisoned").get(&key).cloned();
            let entry = match existing {
                Some(e) => e,
                None => {
                    let id = stable_id(seed, &w.pip_id, w.audio);
                    let spec = ReceiverSpec {
                        id: Some(id.clone()),
                        transport: Some(TRANSPORT_MXL.to_string()),
                        media_types: Some(vec![if w.audio { "audio/float32" } else { "video/v210" }.to_string()]),
                        label: Some(w.label.clone()),
                        tags: HashMap::from([("urn:x-omp:tags".to_string(), w.tags.clone())]),
                    };
                    if let Err(err) = handle.add_receiver(spec).await {
                        eprintln!("omp-multiviewer-custom: Receiver {} anlegen: {err}", w.label);
                        continue;
                    }
                    let known = Arc::new(Mutex::new(None));
                    let control = PipControl { router: router.clone(), pip_id: w.pip_id.clone(), audio: w.audio, known: known.clone() };
                    let entry = Arc::new(Entry { connection: Arc::new(ReceiverConnection::new(id.clone(), control)), id, wanted: w.clone(), known });
                    self.0.lock().expect("lock poisoned").insert(key, entry.clone());
                    entry
                }
            };
            // Vom Editor geändert (oder neuer Receiver): als aktive Verbindung nachziehen.
            if *entry.known.lock().expect("lock poisoned") != w.sender_id {
                let patch = serde_json::json!({ "sender_id": w.sender_id, "master_enable": w.sender_id.is_some() });
                entry.connection.patch_staged(patch.to_string().as_bytes());
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::{PipConfig, PipMeters};

    #[test]
    fn routable_or_metered_pips_get_receivers_and_audio_needs_a_meter() {
        let pip = |id: &str, routable, meters| PipConfig { id: id.into(), routable, meters, ..PipConfig::default() };
        let meters = Some(PipMeters { follow: "ST-PT".into(), ..PipMeters::default() });
        let layout = Layout { pips: vec![pip("a", false, None), pip("b", true, meters), pip("c", true, None)], ..Layout::default() };
        let w = wanted(&layout, "MV");
        let labels: Vec<&str> = w.iter().map(|w| w.label.as_str()).collect();
        assert_eq!(labels, ["MV PiP 2 Video", "MV PiP 2 Audio", "MV PiP 3 Video"]);
        assert_eq!(w[1].tags, ["group.pip-2", "role.st-pt"]);
        let grid = Layout { grid: Some(1), ..layout };
        assert!(wanted(&grid, "MV").is_empty());

        // Pegel in der Kachel ohne Häkchen „schaltbar“: trotzdem Bild- und Ton-Eingang.
        let metered = Layout { pips: vec![pip("d", false, Some(PipMeters::default()))], ..Layout::default() };
        let labels: Vec<String> = wanted(&metered, "MV").into_iter().map(|w| w.label).collect();
        assert_eq!(labels, ["MV PiP 1 Video", "MV PiP 1 Audio"]);
    }

    #[test]
    fn routing_writes_video_and_audio_into_the_pip() {
        let mut layout = Layout {
            pips: vec![PipConfig { id: "a".into(), meters: Some(PipMeters::default()), ..PipConfig::default() }],
            ..Layout::default()
        };
        assert!(set_source(&mut layout, "a", false, Some("v")));
        assert!(set_source(&mut layout, "a", true, Some("s")));
        assert!(!set_source(&mut layout, "a", true, Some("s")));
        assert_eq!((layout.pips[0].sender_id.as_deref(), layout.pips[0].meters.as_ref().unwrap().sender_id.as_deref()), (Some("v"), Some("s")));
        assert!(!set_source(&mut layout, "x", false, Some("v")));
    }

    #[test]
    fn receiver_ids_are_stable_valid_uuids() {
        let a = stable_id("inst", "p1", false);
        assert_eq!(a, stable_id("inst", "p1", false));
        assert_ne!(a, stable_id("inst", "p1", true));
        assert!(omp_node_sdk::connection::is_mxl_uuid(&a), "{a}");
    }
}
