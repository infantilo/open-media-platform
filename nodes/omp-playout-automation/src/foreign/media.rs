//! Medien zum Mitlauf (Kap. 112.4): Medienkennung → Asset (damit Preflight und Bereitstellung greifen), Start- und
//! Segmentmarken aus der Eingangskontrolle, und die **Pullliste** aller anstehenden Events, denen etwas fehlt.

use std::collections::BTreeMap;
use std::sync::Arc;
use std::time::Duration;

use serde::Serialize;
use serde_json::{json, Value};

use super::reconcile::Link;
use crate::{readiness, schedule, AutomationState, AutomationStore, ItemMedia, ItemMeta, StartType};

const BATCH: usize = 200;
/// Nicht Gefundenes frühestens nach dieser Zeit erneut suchen.
const RETRY_MS: i64 = 30_000;

fn link(meta: &ItemMeta) -> Option<Link> {
    meta.media_ref.foreign.clone().and_then(|v| serde_json::from_value(v).ok())
}

/// Braucht das Event Marken, die noch fehlen? Ein Segment darf ohne Marken **nicht** gespielt werden.
pub fn segment_block(meta: &ItemMeta) -> Option<String> {
    let l = link(meta)?;
    // Ein fest genanntes Asset darf nicht durch eine gleichnamige Datei ersetzt werden.
    if !l.asset_id.is_empty() && meta.media_ref.asset.is_none() {
        return Some(format!("Asset „{}\u{201c} noch nicht zugeordnet", l.asset_id));
    }
    (l.segment > 0 && meta.media_ref.som_ms.is_none()).then(|| format!("Segment {} nicht abgesteckt/freigegeben", l.segment))
}

#[derive(Debug, Clone, PartialEq)]
pub struct Wanted {
    pub id: String,
    pub name: String,
    pub asset_id: Option<String>,
    pub segment: u32,
    pub som_timecode_ms: i64,
}

/// Events ab der Sendeposition, denen Asset oder Marken fehlen (das laufende bleibt unangetastet).
pub fn wanted(state: &AutomationState) -> Vec<Wanted> {
    let from = state.playlist.current_index().map(|i| if state.playlist.on_air() { i + 1 } else { i }).unwrap_or(0);
    state
        .playlist
        .items()
        .iter()
        .skip(from)
        .filter_map(|id| {
            let m = state.metadata.get(id)?;
            if !matches!(m.media, ItemMedia::File { .. }) {
                return None;
            }
            let l = link(m)?;
            let bound = m.media_ref.asset.is_some();
            let asset = m.media_ref.asset.as_ref().map(|a| a.asset_id.clone()).or_else(|| (!l.asset_id.is_empty()).then(|| l.asset_id.clone()));
            let marks = (l.segment > 0 || l.som_timecode_ms != 0) && m.media_ref.som_ms.is_none();
            (!l.name.is_empty() && (!bound || marks))
                .then(|| Wanted { id: id.clone(), name: l.name, asset_id: asset, segment: l.segment, som_timecode_ms: l.som_timecode_ms })
        })
        .collect()
}

fn request(w: &Wanted) -> Value {
    let mut v = json!({"key": w.id, "mediaName": w.name, "segment": w.segment, "somTimecodeMs": w.som_timecode_ms});
    if let Some(a) = &w.asset_id {
        v["assetId"] = json!(a);
    }
    v
}

/// Antwort des Orchestrators übernehmen. Liefert Hinweise (nicht gefunden, Marken fehlen, Länge weicht ab).
pub fn bind(state: &mut AutomationState, wanted: &[Wanted], answers: &[Value]) -> Vec<String> {
    let mut notes = Vec::new();
    for a in answers {
        let Some(id) = a.get("key").and_then(Value::as_str) else { continue };
        let Some(w) = wanted.iter().find(|w| w.id == id) else { continue };
        let current = state.playlist.current_index().and_then(|i| state.playlist.items().get(i)).is_some_and(|c| c == id) && state.playlist.on_air();
        let Some(meta) = state.metadata.get_mut(id) else { continue };
        let Some(mut l) = link(meta) else { continue };
        // Inzwischen geändert (neue Liste) oder auf Sendung: nicht anfassen.
        if current || l.name != w.name || l.segment != w.segment {
            continue;
        }
        let text = |k: &str| a.get(k).and_then(Value::as_str).filter(|s| !s.is_empty()).map(str::to_string);
        let untouched = l.local == super::apply::local_print(meta);
        if meta.media_ref.asset.is_none() {
            let asset_id = text("assetId").or_else(|| w.asset_id.clone());
            match (asset_id, text("fileName")) {
                (Some(asset_id), Some(file)) => {
                    meta.media = ItemMedia::File { path: file };
                    meta.media_ref.asset = Some(readiness::AssetRef { asset_id, ..Default::default() });
                }
                _ => notes.push(format!("„{}\u{201c}: {}", meta.label, text("detail").unwrap_or_else(|| "kein Asset gefunden".into()))),
            }
        }
        if let Some(som) = a.get("somMs").and_then(Value::as_i64).filter(|v| *v >= 0) {
            meta.media_ref.som_ms = Some(som as u64);
            meta.media_ref.eom_ms = a.get("eomMs").and_then(Value::as_i64).filter(|v| *v > som).map(|v| v as u64);
            if let Some(eom) = meta.media_ref.eom_ms {
                let len = eom as i64 - som;
                if (len - meta.duration_ms as i64).abs() > 40 {
                    notes.push(format!("„{}\u{201c}: Segment ist {len} ms lang, die Liste nennt {} ms", meta.label, meta.duration_ms));
                }
            }
        } else if let Some(p) = text("markProblem") {
            notes.push(format!("„{}\u{201c}: {p}", meta.label));
        }
        // Das Übernommene ist kein Eingriff des Bedieners.
        if untouched {
            l.local = super::apply::local_print(meta);
            meta.media_ref.foreign = serde_json::to_value(l).ok();
        }
        state.readiness.remove(id);
    }
    notes
}

#[derive(Debug, Clone, PartialEq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct PullEntry {
    /// `media` | `segment` | `graphic`
    pub kind: &'static str,
    pub name: String,
    pub title: String,
    pub state: String,
    pub detail: String,
    /// Erste geplante Sendezeit (UTC ms), `None` = unbekannt (nach manuellem Start).
    pub first_start_ms: Option<i64>,
    /// Anzahl betroffener Events.
    pub count: usize,
    /// Zeit bis zur ersten Sendung: `now` (< 15 min oder überfällig) | `soon` (< 2 h) | `today` (< 24 h) | `later` | `unknown`.
    pub urgency: &'static str,
    /// Bekanntes Asset (leer = im System unbekannt, muss erst geliefert werden).
    #[serde(skip_serializing_if = "String::is_empty")]
    pub asset_id: String,
    /// Lässt sich mit `pull.fetch` zum Player holen.
    pub fetchable: bool,
    /// Laufende Übertragung (0–1) und geschätzte Dauer.
    pub progress: f64,
    pub estimate_seconds: f64,
    #[serde(skip)]
    pub asset: Option<readiness::AssetRef>,
}

pub fn urgency(start_ms: Option<i64>, now_ms: i64) -> &'static str {
    match start_ms.map(|s| (s - now_ms) / 60_000) {
        None => "unknown",
        Some(m) if m < 15 => "now",
        Some(m) if m < 120 => "soon",
        Some(m) if m < 1440 => "today",
        _ => "later",
    }
}

/// Ersatzfassungen, die einem Parallelkanal fehlen.
pub fn replacements(timeline: &[crate::parallel::Segment]) -> Vec<Candidate> {
    timeline
        .iter()
        .filter_map(|s| {
            let file = s.missing.as_ref()?.strip_prefix("file:").or_else(|| s.missing.as_ref()?.strip_prefix("image:"))?;
            Some(Candidate { id: s.key.clone(), title: s.title.clone(), start_ms: s.start_ms, file: Some(file.to_string()), asset: None, segment: None, templates: vec![], replacement: true })
        })
        .collect()
}

/// Ein Event der Pullliste vor der Auskunft des Orchestrators.
#[derive(Debug, Clone)]
pub struct Candidate {
    pub id: String,
    pub title: String,
    pub start_ms: Option<i64>,
    pub file: Option<String>,
    pub asset: Option<readiness::AssetRef>,
    pub segment: Option<String>,
    pub templates: Vec<String>,
    /// Ersatzfassung des Parallelkanals.
    pub replacement: bool,
}

pub fn candidates(state: &AutomationState, now_ms: i64) -> Vec<Candidate> {
    let from = state.playlist.current_index().unwrap_or(0);
    let base = match (state.playlist.on_air(), state.onair_since) {
        (true, Some(since)) => now_ms - since.elapsed().as_millis() as i64,
        _ => now_ms,
    };
    let ids: Vec<&String> = state.playlist.items().iter().skip(from).collect();
    let inputs: Vec<schedule::PlanInput> = ids
        .iter()
        .filter_map(|id| {
            state.metadata.get(*id).map(|m| schedule::PlanInput {
                id: (*id).clone(),
                duration_ms: m.duration_ms,
                anchor_utc_ms: if m.start_type == StartType::Fixtime { m.start_at_utc_ms } else { None },
                manual: m.start_type == StartType::Manual,
            })
        })
        .collect();
    schedule::plan(&inputs, base)
        .iter()
        .filter_map(|e| {
            let m = state.metadata.get(&e.id)?;
            let file = match &m.media {
                ItemMedia::File { path } | ItemMedia::Image { path } => Some(path.clone()),
                _ => None,
            };
            let templates = m.children.iter().filter(|c| c.kind.is_graphics() && !c.template_id.contains("{{")).map(|c| c.template_id.clone()).collect();
            Some(Candidate { id: e.id.clone(), title: m.label.clone(), start_ms: e.start_ms, file, asset: m.media_ref.asset.clone(), segment: segment_block(m), templates, replacement: false })
        })
        .collect()
}

/// Rechnet die Pullliste: je fehlendem Medium/Segment/Vorlage ein Eintrag mit erster Sendezeit.
/// `answers`: Preflight-Antwort je Event-ID; `library`: Dateien am Player; `templates`: Vorlagen des Grafik-Nodes
/// (`None` = unbekannt, dann nicht geprüft).
pub fn pull_list(candidates: &[Candidate], answers: &BTreeMap<String, Value>, library: &[String], templates: Option<&[String]>, now_ms: i64) -> Vec<PullEntry> {
    let mut out: BTreeMap<(&'static str, String), PullEntry> = BTreeMap::new();
    let mut add = |kind: &'static str, name: String, c: &Candidate, state: &str, detail: String| {
        let e = out.entry((kind, name.clone())).or_insert_with(|| PullEntry {
            kind,
            name,
            title: c.title.clone(),
            state: state.to_string(),
            detail,
            first_start_ms: c.start_ms,
            count: 0,
            urgency: "",
            asset_id: c.asset.as_ref().map(|a| a.asset_id.clone()).unwrap_or_default(),
            fetchable: false,
            progress: 0.0,
            estimate_seconds: 0.0,
            asset: c.asset.clone(),
        });
        if let Some(a) = answers.get(&c.id).filter(|_| kind == "media") {
            e.fetchable = a.get("materializable").and_then(Value::as_bool).unwrap_or(false) && state != "TRANSFERRING";
            e.progress = a.get("progress").and_then(Value::as_f64).unwrap_or(0.0);
            e.estimate_seconds = a.get("estimateSeconds").and_then(Value::as_f64).unwrap_or(0.0);
        }
        e.count += 1;
        e.first_start_ms = match (e.first_start_ms, c.start_ms) {
            (Some(a), Some(b)) => Some(a.min(b)),
            (a, b) => a.or(b),
        };
    };
    for c in candidates {
        if let Some(file) = &c.file {
            match (&c.asset, answers.get(&c.id)) {
                (Some(_), Some(a)) => {
                    let st = a.get("state").and_then(Value::as_str).unwrap_or("");
                    if st != "READY" {
                        add("media", file.clone(), c, st, a.get("detail").and_then(Value::as_str).unwrap_or("").to_string());
                    }
                }
                (Some(_), None) => {}
                (None, _) if !library.iter().any(|f| f == file) => add(if c.replacement { "replacement" } else { "media" }, file.clone(), c, "MISSING", "weder Asset noch Datei am Player".to_string()),
                (None, _) => {}
            }
            if let Some(why) = &c.segment {
                add("segment", format!("{file} · {why}"), c, "MISSING", why.clone());
            }
        }
        if let Some(known) = templates {
            for t in c.templates.iter().filter(|t| !known.contains(t)) {
                add("graphic", t.clone(), c, "MISSING", "Vorlage fehlt am Grafik-Node".to_string());
            }
        }
    }
    let mut v: Vec<PullEntry> = out.into_values().collect();
    for e in &mut v {
        e.urgency = urgency(e.first_start_ms, now_ms);
    }
    v.sort_by_key(|e| (e.first_start_ms.unwrap_or(i64::MAX), e.name.clone()));
    v
}

pub(super) fn post(store: &AutomationStore, channel: &str, label: &str, items: &[Value]) -> Result<Vec<Value>, String> {
    let body = json!({"target": {"nodeLabel": label}, "items": items});
    let resp = crate::remote::post_json(&store.orchestrator_url, &store.auth, &format!("/api/v1/playout/channels/{channel}/preflight"), &body)?;
    Ok(resp.get("items").and_then(Value::as_array).cloned().unwrap_or_default())
}

/// Vorlagen-IDs des Grafik-Nodes (`templates`: Liste von Objekten mit `id` oder von Zeichenketten).
pub fn template_ids(v: &Value) -> Option<Vec<String>> {
    let parsed = match v {
        Value::String(s) => serde_json::from_str(s).ok()?,
        other => other.clone(),
    };
    let ids: Vec<String> = parsed.as_array()?.iter().filter_map(|t| t.as_str().or_else(|| t.get("id").and_then(Value::as_str)).map(str::to_string)).collect();
    (!ids.is_empty()).then_some(ids)
}

fn bind_once(store: &AutomationStore, asked: &mut BTreeMap<(String, String, u32), i64>, now: i64) {
    let channel = store.persistence.channel_id();
    let (mut list, label) = {
        let st = store.state.lock().expect("lock poisoned");
        (wanted(&st), st.target_player_a_label.clone())
    };
    if channel.is_empty() || label.is_empty() {
        return;
    }
    asked.retain(|_, at| now - *at < RETRY_MS);
    list.retain(|w| !asked.contains_key(&(w.id.clone(), w.name.clone(), w.segment)));
    list.truncate(BATCH);
    if list.is_empty() {
        return;
    }
    for w in &list {
        asked.insert((w.id.clone(), w.name.clone(), w.segment), now);
    }
    let body: Vec<Value> = list.iter().map(request).collect();
    match post(store, &channel, &label, &body) {
        Ok(answers) => {
            let notes = bind(&mut store.state.lock().expect("lock poisoned"), &list, &answers);
            // Die vollständige Aufzählung steht in der Pullliste; gemeldet wird nur eine Zusammenfassung.
            if let Some(first) = notes.first() {
                crate::report_throttled(store, format!("Mitlauf-Medien: {} offen, z. B. {first}", notes.len()));
            }
        }
        Err(e) => crate::report_throttled(store, format!("Medienzuordnung nicht möglich: {e}")),
    }
}

/// Pullliste neu berechnen und im Zustand ablegen (blockierend).
pub fn refresh_pull_list(store: &AutomationStore) {
    let now = chrono::Utc::now().timestamp_millis();
    let channel = store.persistence.channel_id();
    let (list, label, library, graphics) = {
        let st = store.state.lock().expect("lock poisoned");
        let mut c = if st.parallel.config.enabled { Vec::new() } else { candidates(&st, now) };
        c.extend(replacements(&st.parallel_live.timeline));
        (c, st.target_player_a_label.clone(), st.media_library.clone(), st.graphics_node_id.clone())
    };
    let mut answers = BTreeMap::new();
    let mut error = String::new();
    let with_asset: Vec<Value> = list
        .iter()
        .filter_map(|c| c.asset.as_ref().map(|a| json!({"key": c.id, "assetId": a.asset_id, "versionId": a.version_id, "representationType": a.representation_type})))
        .collect();
    if !channel.is_empty() && !label.is_empty() {
        for chunk in with_asset.chunks(BATCH) {
            match post(store, &channel, &label, chunk) {
                Ok(v) => answers.extend(v.into_iter().filter_map(|e| Some((e.get("key")?.as_str()?.to_string(), e)))),
                Err(e) => error = e,
            }
        }
    } else if !with_asset.is_empty() {
        error = "Channel oder Ziel-Player unbekannt — Verfügbarkeit nicht geprüft".to_string();
    }
    let templates = graphics.and_then(|id| store.proxy_client(id).get_param("templates").ok()).and_then(|v| template_ids(&v));
    let entries = pull_list(&list, &answers, &library, templates.as_deref(), now);
    let assets = entries.iter().filter_map(|e| e.asset.clone().filter(|_| e.fetchable).map(|a| (e.name.clone(), a))).collect();
    let doc = json!({"updatedMs": now, "events": list.len(), "error": error, "entries": entries});
    let mut st = store.state.lock().expect("lock poisoned");
    st.foreign.pull = doc;
    st.foreign.pull_assets = assets;
}

/// Holt fehlende Medien zum Player (Bereitstellungsprozess des Orchestrators). `name` leer = alles Holbare, dringendstes zuerst.
/// Übertragungen laufen am Orchestrator weiter; hier wird nur angestoßen (blockierend).
pub fn fetch(store: &AutomationStore, name: &str) -> Result<(), String> {
    let (assets, labels) = {
        let st = store.state.lock().expect("lock poisoned");
        let mut labels = vec![st.target_player_a_label.clone(), st.target_player_b_label.clone()];
        labels.retain(|l| !l.is_empty());
        labels.dedup();
        (st.foreign.pull_assets.clone(), labels)
    };
    let wanted: Vec<_> = assets.into_iter().filter(|(n, _)| name.is_empty() || n == name).take(20).collect();
    if wanted.is_empty() {
        return Err("nichts davon lässt sich holen — das Medium ist im System unbekannt oder schon da".into());
    }
    if labels.is_empty() {
        return Err("kein Ziel-Player gewählt".into());
    }
    let channel = store.persistence.channel_id();
    let mut errors = Vec::new();
    for (n, asset) in &wanted {
        // Beide Player: meist dasselbe Verzeichnis, dann ist der zweite Auftrag schon erledigt.
        for l in &labels {
            if let Err(e) = crate::materialize_request(store, &channel, l, n, asset) {
                errors.push(format!("{n}: {e}"));
            }
        }
    }
    refresh_pull_list(store);
    if errors.is_empty() { Ok(()) } else { Err(errors.join("; ")) }
}

/// Takt: Medienzuordnung alle 2 s (nur wenn etwas offen ist), Pullliste jede Minute.
pub async fn media_loop(store: Arc<AutomationStore>) {
    let mut interval = tokio::time::interval(Duration::from_secs(2));
    let mut asked = BTreeMap::new();
    let mut ticks = 0u64;
    loop {
        interval.tick().await;
        let s = store.clone();
        let mut a = std::mem::take(&mut asked);
        let pull = ticks % 30 == 5;
        ticks += 1;
        let r = tokio::task::spawn_blocking(move || {
            bind_once(&s, &mut a, chrono::Utc::now().timestamp_millis());
            if pull {
                refresh_pull_list(&s);
            }
            a
        })
        .await;
        asked = r.unwrap_or_default();
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn state_with(segment: u32) -> (AutomationState, String) {
        let mut st = AutomationState::new("a".into(), "b".into(), "m".into(), "g".into());
        let mut meta = ItemMeta {
            label: "Clip".into(),
            media: ItemMedia::File { path: "MED1".into() },
            duration_ms: 10_000,
            start_type: StartType::default(),
            fixtime_hms: None,
            start_at_utc_ms: None,
            transition: Default::default(),
            transition_rate_frames: None,
            children: vec![],
            audio: None,
            media_ref: Default::default(),
        };
        let l = Link { key: "K".into(), name: "MED1".into(), segment, local: super::super::apply::local_print(&meta), ..Default::default() };
        meta.media_ref.foreign = serde_json::to_value(l).ok();
        st.metadata.insert("item1".into(), meta);
        st.playlist.append("item1".into());
        (st, "item1".into())
    }

    #[test]
    fn asset_und_segment_werden_zugeordnet() {
        let (mut st, id) = state_with(2);
        assert!(segment_block(&st.metadata[&id]).is_some());
        let w = wanted(&st);
        assert_eq!(w.len(), 1);
        // Nicht gefunden: Hinweis, nichts geändert.
        let n = bind(&mut st, &w, &[json!({"key": id, "state": "MISSING", "detail": "kein Asset"})]);
        assert_eq!(n.len(), 1);
        assert!(st.metadata[&id].media_ref.asset.is_none());
        // Gefunden, aber Segment fehlt: bleibt gesperrt.
        bind(&mut st, &w, &[json!({"key": id, "assetId": "as1", "fileName": "MED1.mxf", "markProblem": "keine freigegebenen Segmente"})]);
        let m = &st.metadata[&id];
        assert_eq!(m.media, ItemMedia::File { path: "MED1.mxf".into() });
        assert!(segment_block(m).is_some());
        let w = wanted(&st);
        assert_eq!(w[0].asset_id.as_deref(), Some("as1"));
        let n = bind(&mut st, &w, &[json!({"key": id, "somMs": 20_000, "eomMs": 30_000})]);
        let m = &st.metadata[&id];
        assert!(n.is_empty() && segment_block(m).is_none() && wanted(&st).is_empty());
        assert_eq!((m.media_ref.som_ms, m.media_ref.eom_ms), (Some(20_000), Some(30_000)));
        assert_eq!(link(m).unwrap().local, super::super::apply::local_print(m), "zählt nicht als Eingriff");
    }

    #[test]
    fn pullliste_je_medium_mit_erster_sendezeit() {
        let c = |id: &str, file: &str, asset: bool, start: i64| Candidate {
            id: id.into(),
            title: id.into(),
            start_ms: Some(start),
            file: Some(file.into()),
            asset: asset.then(|| readiness::AssetRef { asset_id: "x".into(), ..Default::default() }),
            segment: None,
            templates: vec!["logo".into(), "bauchbinde".into()],
            replacement: false,
        };
        let list = [c("1", "da.mxf", false, 10), c("2", "fehlt", false, 40), c("3", "fehlt", false, 30), c("4", "fern.mxf", true, 20), c("5", "gut.mxf", true, 5)];
        let answers = BTreeMap::from([("4".to_string(), json!({"state": "REMOTE_ONLY"})), ("5".to_string(), json!({"state": "READY"}))]);
        let known = vec!["logo".to_string()];
        let p = pull_list(&list, &answers, &["da.mxf".to_string()], Some(&known), 0);
        let got: Vec<(&str, &str, usize, Option<i64>)> = p.iter().map(|e| (e.kind, e.name.as_str(), e.count, e.first_start_ms)).collect();
        assert_eq!(got, vec![("graphic", "bauchbinde", 5, Some(5)), ("media", "fern.mxf", 1, Some(20)), ("media", "fehlt", 2, Some(30))]);
        assert!(pull_list(&list[..1], &answers, &["da.mxf".to_string()], None, 0).is_empty());
        assert_eq!(template_ids(&json!("[{\"id\":\"a\"},\"b\"]")), Some(vec!["a".to_string(), "b".to_string()]));
        assert_eq!(template_ids(&json!("kaputt")), None);
        // Dringlichkeit nach Zeit bis zur Sendung.
        let min = |m: i64| urgency(Some(m * 60_000), 0);
        assert_eq!([min(-5), min(20), min(600), min(2000), urgency(None, 0)], ["now", "soon", "today", "later", "unknown"]);
    }
}
