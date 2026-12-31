//! Zulieferung von Sendelisten (UMSETZUNG.md Kap. 184): Der Orchestrator liefert die wirksame Liste als [`ForeignList`]
//! an `POST /feed/apply`. Anders als beim Mitlauf führt **diese** Automation: Es gibt kein fremdes „on air“, also weder
//! Einstieg noch Umschalten. Übernommen wird über denselben Abgleich wie beim Mitlauf — Gelaufenes und das laufende Event
//! bleiben, von Hand Geändertes bleibt, kurz vor dem Wechsel greift das Sperrfenster.

use std::collections::HashMap;

use omp_node_sdk::PluginRegistry;
use serde::Deserialize;
use serde_json::{json, Value};

use super::map::{self, MapConfig};
use super::{adapters, apply, reconcile, ForeignList, Kind};
use crate::{AutomationState, AutomationStore};

/// Plugin je Kanal: erst eingeschaltet nimmt die Automation Zulieferungen an.
pub const PLUGIN: &str = "schedule-feed";

pub fn register(plugins: &PluginRegistry) {
    plugins.register(
        PLUGIN.to_string(),
        "Zulieferung von Sendelisten".to_string(),
        json!({ "mediaTemplate": "{name}", "liveMap": {}, "audioMap": {}, "requireRelease": false, "freezeSec": 10, "minRecueSec": 3 }),
    );
}

pub fn enabled(plugins: &PluginRegistry) -> bool {
    plugins.get(PLUGIN).is_some_and(|p| p.enabled)
}

#[derive(Deserialize)]
struct Delivery {
    seq: u64,
    list: ForeignList,
}

fn refuse(status: u16, code: &str, message: &str) -> (u16, Value) {
    (status, json!({ "error": message, "code": code }))
}

/// Datiert die Events fortlaufend (fest gesetzte Zeiten gelten) und kennzeichnet Vergangenes. Nach einem `hold` ist die
/// Zeit bis zur nächsten festen Uhrzeit unbekannt.
fn date(list: &mut ForeignList, now_ms: i64) -> usize {
    let mut next: Option<i64> = None;
    let mut past = 0;
    for e in &mut list.events {
        e.start_ms = e.start_ms.or(next);
        next = match e.kind {
            Kind::Hold => None,
            _ => e.start_ms.zip(e.duration_ms).map(|(s, d)| s + d),
        };
        e.end_ms = next;
        if e.end_ms.is_some_and(|end| end <= now_ms) {
            e.state = "Done".into();
            past += 1;
        }
    }
    past
}

/// Wendet einen gelieferten Stand auf den gesperrten Zustand an. Kein Netz; neu zu cuen liefert das Ergebnis zurück.
fn apply_list(state: &mut AutomationState, mut list: ForeignList, cfg: &Value, seq: u64, now_ms: i64) -> (Value, Option<String>) {
    let past = date(&mut list, now_ms);
    let mut map_cfg = MapConfig::from_json(cfg);
    // Gelaufenes filtert der Abgleich selbst (er behält, was hier noch aussteht).
    map_cfg.skip_done = false;
    map_cfg.aspect_map = ["fit", "stretch", "zoom"].iter().map(|a| (a.to_string(), json!(a))).collect();
    let plan = map::plan(&list, &map_cfg);
    let mut opts = apply::Options::from_json(cfg);
    opts.limits.trusted = true;
    opts.resync_ms = 0;
    let done = apply::apply(state, &plan, None, &HashMap::new(), opts, now_ms);
    state.foreign.feed_seq = seq;
    state.foreign.by_clock = false;
    let notes: Vec<&String> = plan.dropped.iter().chain(&plan.approximated).take(50).collect();
    let mut out = serde_json::to_value(&done).unwrap_or_else(|_| json!({}));
    out["seq"] = json!(seq);
    out["past"] = json!(past);
    out["notes"] = json!(notes);
    (out, done.tasks.recue)
}

/// Warum hier nichts angenommen wird (`None` = annehmen).
fn blocked(store: &AutomationStore) -> Option<(u16, Value)> {
    if !enabled(&store.plugins) {
        return Some(refuse(409, "feed.disabled", "schedule feed is not enabled on this channel"));
    }
    let syncing = adapters().iter().any(|a| {
        store.plugins.get(&format!("{}{}", super::runtime::PLUGIN_PREFIX, a.id())).is_some_and(|p| p.enabled && super::runtime::is_sync(&p.config))
    });
    if syncing {
        return Some(refuse(409, "feed.conflict", "a foreign playlist is followed on this channel"));
    }
    if store.state.lock().expect("lock poisoned").parallel.config.enabled {
        return Some(refuse(409, "feed.conflict", "this channel runs as a parallel channel"));
    }
    None
}

/// `POST /feed/apply`.
pub fn apply_body(store: &AutomationStore, body: &[u8]) -> (u16, Value) {
    let delivery: Delivery = match serde_json::from_slice(body) {
        Ok(d) => d,
        Err(e) => return refuse(400, "feed.bad-json", &format!("invalid delivery: {e}")),
    };
    if let Some(r) = blocked(store) {
        return r;
    }
    let Some(plugin) = store.plugins.get(PLUGIN) else { return refuse(409, "feed.disabled", "schedule feed is not available") };
    let (mut out, recue) = {
        let mut st = store.state.lock().expect("lock poisoned");
        if delivery.seq < st.foreign.feed_seq {
            return (409, json!({ "error": "older than the applied state", "code": "feed.stale", "seq": st.foreign.feed_seq }));
        }
        apply_list(&mut st, delivery.list, &plugin.config, delivery.seq, chrono::Utc::now().timestamp_millis())
    };
    for block in out["lockedBlocks"].as_array().into_iter().flatten().filter_map(Value::as_str) {
        crate::report_throttled(store, format!("Zulieferung: Werbeblock „{block}\u{201c} war gesperrt und blieb unverändert"));
    }
    if let Some(id) = recue
        && let Err(e) = store.do_cue(&id)
    {
        out["errors"] = json!([format!("cue failed: {e}")]);
        crate::report_throttled(store, format!("Zulieferung: neu cuen fehlgeschlagen: {e}"));
    }
    (200, out)
}

/// Ist dieses Clip-Medium jetzt spielbar? `library`: Dateien am Player, `answer`: Preflight-Auskunft des Orchestrators.
fn verdict(file: &str, asset_id: &str, segment: u32, library: &[String], answer: Option<&Value>) -> Result<(), String> {
    // Ohne festes Asset und ohne Segment genügt die Datei am Player.
    if asset_id.is_empty() && segment == 0 && library.iter().any(|f| f == file) {
        return Ok(());
    }
    let Some(a) = answer else { return Err(format!("„{file}\u{201c} liegt nicht am Player")) };
    let text = |k: &str| a.get(k).and_then(Value::as_str).unwrap_or("");
    if text("state") != "READY" {
        let detail = text("detail");
        return Err(format!("„{file}\u{201c} liegt nicht am Player und ist auch nicht als Asset bereit ({}{}{detail})", if text("state").is_empty() { "unbekannt" } else { text("state") }, if detail.is_empty() { "" } else { ": " }));
    }
    if segment > 0 && a.get("somMs").and_then(Value::as_i64).is_none() {
        return Err(format!("Segment {segment} nicht abgesteckt/freigegeben {}", text("markProblem")));
    }
    Ok(())
}

/// `POST /feed/check`: Sind die Medien dieser Events (z. B. eines Werbetauschs) jetzt spielbar? Ändert nichts.
pub fn check_body(store: &AutomationStore, body: &[u8]) -> (u16, Value) {
    let list: ForeignList = match serde_json::from_slice(body) {
        Ok(l) => l,
        Err(e) => return refuse(400, "feed.bad-json", &format!("invalid list: {e}")),
    };
    if let Some(r) = blocked(store) {
        return r;
    }
    let Some(plugin) = store.plugins.get(PLUGIN) else { return refuse(409, "feed.disabled", "schedule feed is not available") };
    let plan = map::plan(&list, &MapConfig::from_json(&plugin.config));
    let (library, label) = {
        let st = store.state.lock().expect("lock poisoned");
        (st.media_library.clone(), st.target_player_a_label.clone())
    };
    let channel = store.persistence.channel_id();
    let clips: Vec<&map::PlanItem> = plan.items.iter().filter(|p| !p.is_live && p.media_name.is_some()).collect();
    let file = |p: &map::PlanItem| p.append.get("file").and_then(Value::as_str).unwrap_or("").to_string();
    let requests: Vec<Value> = clips
        .iter()
        .map(|p| {
            let mut v = json!({"key": reconcile::key(p), "mediaName": p.media_name, "segment": p.segment});
            if !p.asset_id.is_empty() {
                v["assetId"] = json!(p.asset_id);
            }
            v
        })
        .collect();
    let answers = if label.is_empty() || requests.is_empty() { Vec::new() } else { super::media::post(store, &channel, &label, &requests).unwrap_or_default() };
    let items: Vec<Value> = clips
        .iter()
        .map(|p| {
            let key = reconcile::key(p);
            let answer = answers.iter().find(|a| a.get("key").and_then(Value::as_str) == Some(key.as_str()));
            match verdict(&file(p), &p.asset_id, p.segment, &library, answer) {
                Ok(()) => json!({"externalKey": key, "ok": true}),
                Err(reason) => json!({"externalKey": key, "ok": false, "reason": reason}),
            }
        })
        .collect();
    (200, json!({ "items": items }))
}

/// `GET /feed/state`.
pub fn state_json(store: &AutomationStore) -> Value {
    let reason = blocked(store).map(|(_, v)| v["code"].clone());
    let seq = store.state.lock().expect("lock poisoned").foreign.feed_seq;
    json!({ "seq": seq, "accepting": reason.is_none(), "reason": reason })
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Vom Orchestrator erzeugte Liste (`orchestrator/internal/feed`, gleiche Datei dort als Soll).
    fn composed() -> ForeignList {
        serde_json::from_str(include_str!("fixtures/feed-composed.json")).expect("fixture")
    }

    fn state() -> AutomationState {
        AutomationState::new("a".into(), "b".into(), "m".into(), "g".into())
    }

    fn labels(st: &AutomationState) -> Vec<String> {
        st.playlist.items().iter().map(|i| st.metadata[i].label.clone()).collect()
    }

    const BEFORE: i64 = 1_798_000_000_000; // vor dem 05.01.2027

    fn event(key: &str, secs: i64) -> super::super::ForeignEvent {
        let mut e = composed().events[1].clone();
        (e.uid, e.reconcile_key, e.title, e.media_name) = (key.into(), Some(key.into()), key.into(), Some(key.into()));
        e.ad_class = String::new();
        e.duration_ms = Some(secs * 1000);
        e.start_ms = None;
        e
    }

    fn list_of(events: Vec<super::super::ForeignEvent>) -> ForeignList {
        ForeignList { events, ..composed() }
    }

    #[test]
    fn fixture_wird_vollstaendig_uebernommen() {
        let mut st = state();
        let (out, recue) = apply_list(&mut st, composed(), &json!({}), 3, BEFORE);
        assert_eq!(out["added"], 4, "{out}");
        assert!(recue.is_none());
        assert_eq!(st.foreign.feed_seq, 3);
        assert!(!st.playlist.on_air() && st.foreign.join.is_none(), "Zulieferung schaltet nichts");
        let meta: Vec<_> = st.playlist.items().iter().map(|i| &st.metadata[i]).collect();
        assert_eq!(meta[0].duration_ms, 30_480);
        assert_eq!(meta[0].media_ref.aspect, "fit");
        assert_eq!(meta[1].media_ref.ad_class, "commercial");
        assert_eq!(meta[2].media_ref.ad_class, "commercial");
        assert_eq!(meta[2].media_ref.block_key, meta[1].media_ref.block_key);
        assert!(!meta[1].media_ref.block_key.is_empty());
        assert_eq!(apply::external_key(meta[0]), "E-1");
    }

    #[test]
    fn dateimarken_stehen_am_event() {
        let mut e = event("m", 10);
        (e.marks_reference, e.som_ms, e.eom_ms) = ("file".into(), Some(2_000), Some(12_000));
        let mut st = state();
        apply_list(&mut st, list_of(vec![e]), &json!({}), 1, BEFORE);
        let m = &st.metadata[&st.playlist.items()[0]];
        assert_eq!((m.media_ref.som_ms, m.media_ref.eom_ms, m.duration_ms), (Some(2_000), Some(12_000), 10_000));
        apply_list(&mut st, list_of(vec![event("m", 10)]), &json!({}), 2, BEFORE);
        let m = &st.metadata[&st.playlist.items()[0]];
        assert_eq!((m.media_ref.som_ms, m.media_ref.eom_ms), (None, None), "zurückgenommene Marken entfallen");
    }

    #[test]
    fn vergangenes_wird_nicht_geladen_und_hold_bleibt() {
        let mut first = event("alt", 10);
        first.start_ms = Some(BEFORE - 100_000);
        let mut hold = event("halt", 0);
        (hold.kind, hold.media_name, hold.duration_ms) = (Kind::Hold, None, None);
        let mut st = state();
        let (out, _) = apply_list(&mut st, list_of(vec![first, hold, event("neu", 5)]), &json!({}), 1, BEFORE);
        assert_eq!(out["past"], 1, "{out}");
        assert_eq!(labels(&st), ["halt", "neu"]);
    }

    #[test]
    fn neue_staende_ersetzen_auch_stark_gekuerzt_und_wieder_aufgenommen() {
        let keys: Vec<String> = (0..20).map(|n| format!("e{n}")).collect();
        let all = || list_of(keys.iter().map(|k| event(k, 10)).collect());
        let mut st = state();
        apply_list(&mut st, all(), &json!({}), 1, BEFORE);
        let (out, _) = apply_list(&mut st, list_of(vec![event("e5", 10)]), &json!({}), 2, BEFORE);
        assert_eq!(labels(&st), ["e5"], "{out}");
        apply_list(&mut st, list_of(vec![]), &json!({}), 3, BEFORE);
        assert!(labels(&st).is_empty());
        apply_list(&mut st, all(), &json!({}), 4, BEFORE);
        assert_eq!(labels(&st).len(), 20);
    }

    #[test]
    fn eingriffe_des_bedieners_bleiben() {
        let mut st = state();
        apply_list(&mut st, list_of(vec![event("a", 10), event("b", 10), event("c", 10)]), &json!({}), 1, BEFORE);
        let ids = st.playlist.items().to_vec();
        st.metadata.get_mut(&ids[1]).unwrap().label = "von Hand".into();
        st.playlist.remove(2).expect("remove");
        st.metadata.remove(&ids[2]);
        let (out, _) = apply_list(&mut st, list_of(vec![event("a", 10), event("b", 20), event("c", 10)]), &json!({}), 2, BEFORE);
        assert_eq!(labels(&st), ["a", "von Hand"], "{out}");
    }

    #[test]
    fn media_is_only_playable_when_it_is_really_there() {
        let lib = vec!["a.mxf".to_string()];
        let ready = json!({"state": "READY"});
        assert!(verdict("a.mxf", "", 0, &lib, None).is_ok());
        assert!(verdict("b.mxf", "", 0, &lib, None).is_err());
        assert!(verdict("b.mxf", "", 0, &lib, Some(&ready)).is_ok());
        assert!(verdict("a.mxf", "as-1", 0, &lib, None).is_err(), "ein genanntes Asset ersetzt keine gleichnamige Datei");
        assert!(verdict("b.mxf", "as-1", 0, &lib, Some(&json!({"state": "TRANSFERRING"}))).is_err());
        assert!(verdict("b.mxf", "", 2, &lib, Some(&ready)).is_err(), "Segment ohne Marken");
        assert!(verdict("b.mxf", "", 2, &lib, Some(&json!({"state": "READY", "somMs": 1000}))).is_ok());
    }
}
