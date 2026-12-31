//! Modus `sync` (Kap. 112.3): wendet das Ergebnis des Abgleichs ([`super::reconcile`]) als Einzeländerungen auf die
//! laufende Playlist an — nie über `load`. Alles hier arbeitet auf dem gesperrten Zustand (kein Netz); was einen
//! Fernaufruf braucht (neu cuen, Einstieg, Folgen bei „Hold“), liefert [`apply`] als Aufgabe zurück, [`run`] führt sie aus.

use std::collections::HashMap;
use std::time::{Duration, Instant};

use serde::{Deserialize, Serialize};
use serde_json::{json, Map, Value};

use super::map::{Plan, PlanItem};
use super::reconcile::{self, media_print, source_print, Alarm, Limits, Link, Local, LocalItem, Memory, Step};
use crate::{
    apply_item_patch, children::ChildState, item_media_from_args, AutomationState, ChildAction, ItemMedia, ItemMeta,
    ItemPatch, ScheduledChild, StartType, Transition, DEFAULT_DURATION_MS,
};

/// Dauerhafter Zustand des Mitlaufs (wird mit dem Playlist-Stand gespeichert).
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
pub struct SyncState {
    pub memory: Memory,
    /// Einstieg ins laufende Event, noch auszuführen: (Item-ID, Versatz in ms).
    #[serde(skip)]
    pub join: Option<(String, u64)>,
    /// Zuletzt berechnete Pullliste (Anzeige und API).
    #[serde(skip)]
    pub pull: Value,
    /// Seit wann (UTC ms) lokal und in der Fremdliste Verschiedenes läuft.
    #[serde(skip)]
    pub deviation_since_ms: Option<i64>,
    /// Holbare Einträge der Pullliste (Kennung → Asset), dringendstes zuerst.
    #[serde(skip)]
    pub pull_assets: Vec<(String, crate::readiness::AssetRef)>,
    /// Vom Bediener gestoppt: nicht von selbst wieder einsteigen (auch nicht nach einem Neustart).
    #[serde(default)]
    pub stopped: bool,
    /// Zulieferung (`foreign/feed.rs`): Nummer des zuletzt übernommenen Stands.
    #[serde(default)]
    pub feed_seq: u64,
    /// Mitlauf eingeschaltet: Unterbrechungen kehren an die Stelle laut Uhr zurück.
    #[serde(skip)]
    pub by_clock: bool,
}

#[derive(Debug, Clone, Copy)]
pub struct Options {
    pub limits: Limits,
    /// Abweichung, ab der gemeldet wird; zugleich die größte Differenz, um die der eigene Takt nachgezogen wird.
    pub tolerance_ms: i64,
    /// Läuft hier so lange etwas anderes als in der Fremdliste, wird auf deren Event umgeschaltet (0 = nur melden).
    pub resync_ms: i64,
}

impl Options {
    pub fn from_json(v: &Value) -> Self {
        let sec = |k: &str, d: i64| v.get(k).and_then(Value::as_i64).unwrap_or(d).clamp(1, 600) * 1000;
        Self { limits: Limits { freeze_ms: sec("freezeSec", 10), min_recue_ms: sec("minRecueSec", 3), trusted: false }, tolerance_ms: sec("deviationSec", 10), resync_ms: v.get("resyncSec").and_then(Value::as_i64).unwrap_or(20).clamp(0, 3600) * 1000 }
    }
}

/// Was nach dem Anwenden noch per Fernaufruf zu tun ist.
#[derive(Debug, Default)]
pub struct Tasks {
    /// Gecuetes Item neu auf den Standby-Player laden.
    pub recue: Option<String>,
    /// Jetzt cuen und auf Sendung nehmen (Einstieg bzw. Folgen bei „Hold“).
    pub take: Option<String>,
}

#[derive(Debug, Default, Serialize)]
pub struct Applied {
    pub added: usize,
    pub updated: usize,
    pub removed: usize,
    pub reordered: bool,
    pub alarms: Vec<String>,
    pub errors: Vec<String>,
    /// Werbeblöcke, die gesperrt waren und deshalb unverändert blieben.
    #[serde(rename = "lockedBlocks")]
    pub locked_blocks: Vec<String>,
    #[serde(skip)]
    pub tasks: Tasks,
}

/// Abdruck der Eigenschaften, die der Bediener ändern kann (ohne Verbindung zur Fremdliste und ohne Darstellung).
pub fn local_print(meta: &ItemMeta) -> String {
    let mut v = serde_json::to_value(meta).unwrap_or(Value::Null);
    if let Some(o) = v.as_object_mut() {
        for k in ["foreign", "note", "icon", "color"] {
            o.remove(k);
        }
    }
    v.to_string()
}

fn link_of(meta: &ItemMeta) -> Option<Link> {
    meta.media_ref.foreign.clone().and_then(|v| serde_json::from_value(v).ok())
}

/// Schlüssel des Zulieferers bzw. Planungssystems; interne Ersatzschlüssel (`uid:`) zählen nicht.
pub fn external_key(meta: &ItemMeta) -> String {
    link_of(meta).map(|l| l.key).filter(|k| !k.starts_with("uid:")).unwrap_or_default()
}

fn set_link(meta: &mut ItemMeta, p: &PlanItem) {
    let link = Link {
        key: reconcile::key(p),
        source: source_print(p),
        media: media_print(p),
        name: p.media_name.clone().unwrap_or_default(),
        block: reconcile::block(p).to_string(),
        asset_id: p.asset_id.clone(),
        segment: p.segment,
        som_timecode_ms: p.som_timecode_ms,
        local: local_print(meta),
    };
    meta.media_ref.foreign = serde_json::to_value(link).ok();
}

/// Medium aus der Fremdliste setzen: bei geändertem Medium verfallen Asset-Bezug und Marken.
fn set_media(meta: &mut ItemMeta, p: &PlanItem) {
    if link_of(meta).is_some_and(|l| l.media == media_print(p)) {
        return;
    }
    meta.media = media_of(p);
    meta.media_ref.asset = None;
    meta.media_ref.som_ms = None;
    meta.media_ref.eom_ms = None;
    meta.media_ref.clip_mode.clear();
    meta.media_ref.clip_segment = None;
}

fn media_of(p: &PlanItem) -> ItemMedia {
    let text = |k: &str| p.append.get(k).and_then(Value::as_str);
    let selector = text("sourceSelectorJson").and_then(|j| serde_json::from_str(j).ok());
    item_media_from_args(None, text("file"), None, None, text("eventType"), None, selector.as_ref())
}

fn blank(p: &PlanItem) -> ItemMeta {
    ItemMeta {
        label: p.title.clone(),
        media: media_of(p),
        duration_ms: p.append.get("durationMs").and_then(Value::as_u64).unwrap_or(DEFAULT_DURATION_MS),
        start_type: StartType::default(),
        fixtime_hms: None,
        start_at_utc_ms: None,
        transition: Transition::default(),
        transition_rate_frames: None,
        children: Vec::new(),
        audio: None,
        media_ref: Default::default(),
    }
}

/// Vollständiger Patch: was die Fremdliste nicht nennt, wird auf den Standard zurückgesetzt (sonst bliebe Altes stehen).
fn full_patch(p: &PlanItem) -> Result<ItemPatch, String> {
    let mut m: Map<String, Value> = json!({
        "label": p.append.get("label").cloned().unwrap_or_else(|| json!(p.title)),
        "durationMs": p.append.get("durationMs").and_then(Value::as_u64).unwrap_or(DEFAULT_DURATION_MS),
        "startType": "sequence", "endType": "", "transition": "cut", "children": [], "note": "", "audioMapping": "", "aspect": "", "adClass": "", "blockKey": "",
    })
    .as_object()
    .cloned()
    .unwrap_or_default();
    m.extend(p.patch.clone());
    let mut patch: ItemPatch = serde_json::from_value(Value::Object(m)).map_err(|e| format!("Eigenschaften ungültig: {e}"))?;
    if let Some(kids) = patch.children.as_mut() {
        for (n, c) in kids.iter_mut().enumerate() {
            if c.id.trim().is_empty() {
                c.id = format!("c{}", n + 1);
            }
        }
        let mut bad = Vec::new();
        kids.retain(|c| c.validate().map_err(|e| bad.push(format!("{}: {e}", c.id))).is_ok());
        if !bad.is_empty() {
            return Err(format!("Kinder verworfen: {}", bad.join("; ")));
        }
    }
    Ok(patch)
}

fn patch_item(state: &mut AutomationState, id: &str, p: &PlanItem) -> Result<(), String> {
    let patch = full_patch(p)?;
    let start_type = patch.start_type.as_deref().and_then(StartType::parse);
    let start_at = match patch.start_at.as_deref() {
        Some(t) => Some(Some(crate::schedule::parse_start_at(t).ok_or("startAt ungültig")?)),
        None => None,
    };
    let clip = patch.clip.as_ref().map(crate::validate_clip).transpose()?;
    apply_item_patch(state, id, None, start_type, start_at, None, None, clip, patch)
}

fn snapshot(state: &AutomationState, now: Instant, now_ms: i64) -> (Local, Option<usize>) {
    let ids = state.playlist.items();
    let items = ids
        .iter()
        .map(|id| {
            let meta = state.metadata.get(id);
            let link = meta.and_then(link_of);
            let edited = matches!((&link, meta), (Some(l), Some(m)) if l.local != local_print(m));
            LocalItem { id: id.clone(), link, edited }
        })
        .collect();
    let mut current = state.playlist.current_index();
    let mut on_air = state.playlist.on_air();
    // „Manual Hold“: das Folge-Event ist gecued, auf Sendung ist weiter das vorige.
    let held = !on_air && current.and_then(|c| ids.get(c)).is_some_and(|id| state.held_cue.as_deref() == Some(id));
    if held && let Some(live) = state.last_live_item_id.as_ref().and_then(|id| state.playlist.index_of(id)) {
        current = Some(live);
        on_air = true;
    }
    let meta = |i: usize| ids.get(i).and_then(|id| state.metadata.get(id));
    let cur = current.and_then(meta);
    let following = current.map(|c| if on_air { c + 1 } else { c }).and_then(meta);
    let waits = held
        || (on_air
            && (cur.is_some_and(|m| m.media_ref.end_type == "manual" || m.duration_ms == 0)
                || following.is_some_and(|m| m.start_type == StartType::Manual)));
    let until_fix = following
        .filter(|m| m.start_type == StartType::Fixtime)
        .and_then(|m| m.start_at_utc_ms)
        .map(|at| at - now_ms)
        .filter(|left| *left > 0);
    let remaining = match (on_air && !waits, state.onair_since, cur) {
        (true, Some(since), Some(m)) if m.duration_ms > 0 => Some(m.duration_ms as i64 - now.saturating_duration_since(since).as_millis() as i64),
        _ => None,
    };
    let next_in_ms = match (until_fix, remaining) {
        (Some(a), Some(b)) => Some(a.min(b)),
        (a, b) => a.or(b),
    };
    (Local { items, current, on_air, next_in_ms, waits }, current)
}

/// Änderungen am laufenden Event: Dauer, Ende, Titel; Kinder nur hinzufügen oder entfernen. Was schon läuft, bleibt.
fn update_on_air(state: &mut AutomationState, id: &str, p: &PlanItem) -> Result<(), String> {
    let patch = full_patch(p)?;
    let Some(since) = state.onair_since.or_else(|| state.playlist.on_air().then(Instant::now)) else {
        return Ok(());
    };
    let new_children = patch.children.unwrap_or_default();
    let meta = state.metadata.get_mut(id).ok_or("Metadaten fehlen")?;
    if let Some(l) = patch.label {
        meta.label = l;
    }
    let duration_changed = patch.duration_ms.is_some_and(|d| d != meta.duration_ms);
    if let Some(d) = patch.duration_ms {
        meta.duration_ms = d;
    }
    meta.media_ref.end_type = if patch.end_type.as_deref() == Some("manual") { "manual".into() } else { String::new() };
    meta.media_ref.note = patch.note.unwrap_or_default();
    let old = std::mem::replace(&mut meta.children, new_children.clone());
    let now = Instant::now();
    // Entfallene Kinder: noch nicht gestartete verwerfen, laufende jetzt stoppen.
    let gone: Vec<String> = old.iter().filter(|o| !new_children.iter().any(|n| n.id == o.id)).map(|c| c.id.clone()).collect();
    // Noch nicht gestartete werden mit neuer Dauer bzw. neuen Angaben neu eingeplant.
    let waiting: Vec<String> = state
        .child_runtime
        .iter()
        .filter(|r| r.item_id == id && matches!(r.state, ChildState::Scheduled | ChildState::Armed))
        .filter(|r| duration_changed || gone.contains(&r.child.id) || new_children.iter().any(|n| n.id == r.child.id && *n != r.child))
        .map(|r| r.child.id.clone())
        .collect();
    state.child_runtime.retain(|r| !(r.item_id == id && waiting.contains(&r.child.id)));
    state.child_schedule.retain(|e| !(e.item_id == id && waiting.contains(&e.child_id)));
    for child_id in &gone {
        let running = state
            .child_runtime
            .iter()
            .any(|r| r.item_id == id && &r.child.id == child_id && matches!(r.state, ChildState::Fired | ChildState::Active));
        if running {
            state.child_schedule.retain(|e| !(e.item_id == id && &e.child_id == child_id));
            state.child_schedule.push(ScheduledChild { fire_at: now, item_id: id.to_string(), child_id: child_id.clone(), action: ChildAction::Stop });
        }
    }
    let to_plan: std::collections::HashSet<String> = new_children
        .iter()
        .map(|c| c.id.clone())
        .filter(|c| !state.child_runtime.iter().any(|r| r.item_id == id && &r.child.id == c))
        .collect();
    if !to_plan.is_empty() {
        crate::plan_children_only(state, id, since, &to_plan);
    }
    Ok(())
}

/// Ein Abgleich: Plan der Fremdliste auf den Zustand anwenden.
pub fn apply(
    state: &mut AutomationState,
    plan: &Plan,
    source_on_air: Option<&str>,
    source_states: &HashMap<String, String>,
    opts: Options,
    now_ms: i64,
) -> Applied {
    let mut done = Applied::default();
    let now = Instant::now();
    let first = state.foreign.memory.applied.is_empty() && !state.metadata.values().any(|m| m.media_ref.foreign.is_some());
    let on_air_uid = |k: &str| plan.items.iter().find(|i| reconcile::key(i) == k);
    let (local, current) = snapshot(state, now, now_ms);
    // Gelaufenes bleibt nur, solange es hier noch aussteht und gerade erst vorbei ist (wir hinken innerhalb der Toleranz).
    let known: std::collections::HashSet<String> = local.items.iter().filter_map(|i| i.link.as_ref()).map(|l| l.key.clone()).collect();
    let items: Vec<PlanItem> = plan
        .items
        .iter()
        .filter(|p| !p.done || (known.contains(&reconcile::key(p)) && p.end_ms.is_some_and(|e| e >= now_ms - opts.tolerance_ms)))
        .cloned()
        .collect();
    let out = reconcile::reconcile(&local, &items, source_on_air, source_states, &state.foreign.memory, opts.limits);

    let old_ids: Vec<String> = local.items.iter().map(|i| i.id.clone()).collect();
    let protected = if local.on_air { current.map(|c| c + 1).unwrap_or(0) } else { 0 };
    let on_air_id = if local.on_air { current.and_then(|c| old_ids.get(c)).cloned() } else { None };
    let held = state.held_cue.is_some() && !state.playlist.on_air();
    let mut ids = Vec::with_capacity(out.order.len());
    let mut recue = None;
    for (pos, step) in out.order.iter().enumerate() {
        match step {
            Step::New { plan: n } => {
                let p = &items[*n];
                state.next_item_seq += 1;
                let id = format!("item{}", state.next_item_seq);
                state.metadata.insert(id.clone(), blank(p));
                // Für `apply_item_patch` muss das Item in der Liste stehen.
                state.playlist.append(id.clone());
                if let Err(e) = patch_item(state, &id, p) {
                    done.errors.push(format!("„{}\u{201c}: {e}", p.title));
                }
                if let Some(meta) = state.metadata.get_mut(&id) {
                    set_link(meta, p);
                }
                done.added += 1;
                ids.push(id);
            }
            Step::Keep { id, update, recue: r } => {
                if let Some(n) = update {
                    let p = &items[*n];
                    let result = if on_air_id.as_deref() == Some(id) && pos < protected {
                        update_on_air(state, id, p)
                    } else {
                        if let Some(meta) = state.metadata.get_mut(id) {
                            set_media(meta, p);
                        }
                        patch_item(state, id, p)
                    };
                    if let Err(e) = result {
                        done.errors.push(format!("„{}\u{201c}: {e}", p.title));
                    }
                    if let Some(meta) = state.metadata.get_mut(id) {
                        set_link(meta, p);
                    }
                    done.updated += 1;
                }
                if *r {
                    recue = Some(id.clone());
                }
                ids.push(id.clone());
            }
        }
    }
    for id in &out.removed {
        state.metadata.remove(id);
        state.readiness.remove(id);
        state.release.remove(id);
        state.fixtime_resolved.remove(id);
        done.removed += 1;
    }
    let survivors: Vec<&String> = old_ids.iter().filter(|i| ids.contains(i)).collect();
    done.reordered = !ids.iter().filter(|i| old_ids.contains(i)).eq(survivors.into_iter());

    // Cursor auf demselben Item halten.
    let cur_id = state.playlist.current_index().and_then(|_| {
        // `append` oben kann die leere Liste gecued haben; maßgeblich ist der Stand davor.
        if held { state.held_cue.clone() } else { current.and_then(|c| old_ids.get(c)).cloned() }
    });
    let (was_on_air, mode) = (state.playlist.on_air(), state.playlist.mode());
    let old_pos = current.unwrap_or(0);
    let new_index = cur_id
        .as_ref()
        .and_then(|c| ids.iter().position(|i| i == c))
        .or_else(|| (!ids.is_empty()).then(|| old_pos.min(ids.len() - 1)));
    if held && state.held_cue.as_ref().is_some_and(|h| !ids.contains(h)) {
        state.held_cue = new_index.and_then(|i| ids.get(i)).cloned();
    }
    state.playlist.restore(ids, new_index, was_on_air, mode);
    if done.added + done.updated + done.removed > 0 || done.reordered {
        state.timeline.invalidate_from(0);
    }
    state.foreign.memory = out.memory.clone();

    if let Some(id) = recue
        && !state.playlist.on_air()
        && state.held_cue.is_none()
        && state.playlist.current_index().and_then(|i| state.playlist.items().get(i)) == Some(&id)
    {
        done.tasks.recue = Some(id);
    }

    // Eigenen Takt an die Fremdliste anlegen: gleiches Event on air → Beginn laut Liste übernehmen (verhindert, dass sich
    // Schaltverzögerungen über Stunden aufsummieren). Es wird nichts geschaltet.
    if state.playlist.on_air()
        && let Some(since) = state.onair_since
        && let Some(id) = state.playlist.current_index().and_then(|i| state.playlist.items().get(i))
        && let Some(link) = state.metadata.get(id).and_then(link_of)
        && source_on_air == Some(link.key.as_str())
        && let Some(start) = on_air_uid(&link.key).and_then(|p| p.start_ms)
        && start <= now_ms
    {
        let ours = now_ms - now.saturating_duration_since(since).as_millis() as i64;
        let duration = state.metadata.get(id).map_or(0, |m| m.duration_ms as i64);
        // Nie so weit verschieben, dass das laufende Event dadurch sofort zu Ende wäre.
        if (ours - start).abs() > 40
            && (duration == 0 || now_ms - start < duration)
            && let Some(t) = now.checked_sub(Duration::from_millis((now_ms - start) as u64))
        {
            state.onair_since = Some(t);
            // Am Schnitt hängt der nächste Wechsel (`auto_advance_loop`): alle Zeitfelder gemeinsam verschieben.
            let by = start - ours;
            state.onair_utc_ms += by;
            state.cut_utc_ms += by;
            if state.cut_tai_ns != 0 {
                state.cut_tai_ns = state.cut_tai_ns.saturating_add_signed(by * 1_000_000);
            }
        }
    }

    // „Hold“: die Fremdliste hat weitergeschaltet.
    if let Some(f) = &out.follow
        && let Some(id) = state.playlist.items().iter().find(|id| state.metadata.get(*id).and_then(link_of).is_some_and(|l| l.key == f.key)).cloned()
    {
        match f.at_ms.filter(|at| *at > now_ms + 500) {
            Some(at) => {
                if let Some(meta) = state.metadata.get_mut(&id) {
                    let link = link_of(meta);
                    meta.start_type = StartType::Fixtime;
                    meta.start_at_utc_ms = Some(at);
                    // Die Fixzeit ist kein Eingriff des Bedieners.
                    if let Some(mut l) = link {
                        l.local = local_print(meta);
                        meta.media_ref.foreign = serde_json::to_value(l).ok();
                    }
                    state.fixtime_resolved.remove(&id);
                }
            }
            None => done.tasks.take = Some(id),
        }
    }

    // Einstieg mitten in das laufende Event: beim ersten Einschalten und immer, wenn hier nichts läuft, ohne dass der Bediener
    // gestoppt hat (Neustart, Listenende nach einer Lücke). Läuft längere Zeit etwas anderes als dort, ebenso.
    let resync = opts.resync_ms > 0
        && state.foreign.deviation_since_ms.is_some_and(|s| now_ms - s >= opts.resync_ms)
        && out.alarms.iter().any(|a| matches!(a, Alarm::Deviation { .. }))
        && state.playlist.mode() == crate::Mode::Auto
        && on_air_id.as_ref().is_some_and(|id| local.items.iter().any(|i| &i.id == id && !i.edited));
    let idle = !state.playlist.on_air() && state.held_cue.is_none() && !state.foreign.stopped && state.foreign.join.is_none();
    if (first || idle || resync)
        && state.active_cart.is_none()
        && done.tasks.take.is_none()
        && (resync || !state.playlist.on_air())
        && let Some(k) = source_on_air
        && let Some(p) = on_air_uid(k)
        && let Some(id) = state.playlist.items().iter().find(|id| state.metadata.get(*id).and_then(link_of).is_some_and(|l| l.key == k)).cloned()
    {
        let offset = p.start_ms.map(|s| (now_ms - s).max(0) as u64).unwrap_or(0);
        if resync {
            done.alarms.push(format!("Mitlauf: weicht seit {} s ab — Wechsel auf „{}\u{201c}", (now_ms - state.foreign.deviation_since_ms.unwrap_or(now_ms)) / 1000, p.title));
            state.foreign.deviation_since_ms = None;
        }
        state.foreign.join = Some((id.clone(), offset));
        done.tasks.take = Some(id);
    }

    // Einstieg noch nicht gelungen (z. B. Player erst später bereit): wiederholen, solange das Event noch läuft.
    if !first
        && done.tasks.take.is_none()
        && let Some((id, _)) = state.foreign.join.clone()
    {
        let still = (!state.playlist.on_air() || state.playlist.current_index().and_then(|i| state.playlist.items().get(i)) != Some(&id))
            && state.metadata.get(&id).and_then(link_of).filter(|l| source_on_air == Some(l.key.as_str())).and_then(|l| on_air_uid(&l.key)).is_some();
        if still {
            let start = source_on_air.and_then(on_air_uid).and_then(|p| p.start_ms);
            state.foreign.join = Some((id.clone(), start.map(|s| (now_ms - s).max(0) as u64).unwrap_or(0)));
            done.tasks.take = Some(id);
        } else {
            state.foreign.join = None;
        }
    }

    // Abweichung erst melden, wenn sie länger besteht (Schaltmomente sind normal).
    let deviating = out.alarms.iter().any(|a| matches!(a, Alarm::Deviation { .. }));
    state.foreign.deviation_since_ms = deviating.then(|| state.foreign.deviation_since_ms.unwrap_or(now_ms));
    done.locked_blocks = out.alarms.iter().filter_map(|a| match a { Alarm::BlockLocked { block } => Some(block.clone()), _ => None }).collect();
    for a in &out.alarms {
        if matches!(a, Alarm::Deviation { .. }) && state.foreign.deviation_since_ms.is_some_and(|s| now_ms - s < opts.tolerance_ms) {
            continue;
        }
        done.alarms.push(alarm_text(a, state));
    }
    done
}

fn alarm_text(a: &Alarm, state: &AutomationState) -> String {
    let name = |k: &str| {
        state
            .metadata
            .values()
            .find(|m| link_of(m).is_some_and(|l| l.key == k))
            .map(|m| m.label.clone())
            .unwrap_or_else(|| k.to_string())
    };
    match a {
        Alarm::OnAirMediaChanged { key } => format!("Mitlauf: anderes Medium für das laufende Event „{}\u{201c} — nicht übernommen", name(key)),
        Alarm::OnAirMissing { key } => format!("Mitlauf: das laufende Event „{}\u{201c} fehlt in der Fremdliste — läuft weiter", name(key)),
        Alarm::Deviation { local, source } => format!("Mitlauf: Abweichung — hier läuft „{}\u{201c}, laut Fremdliste „{}\u{201c}", name(local), name(source)),
        Alarm::TooLate { key } => format!("Mitlauf: Änderung an „{}\u{201c} kam zu spät — nicht übernommen", name(key)),
        Alarm::KeptLocal { key } => format!("Mitlauf: „{}\u{201c} ist hier geändert und bleibt so (Fremdliste weicht ab)", name(key)),
        Alarm::BlockLocked { block } => format!("Werbeblock „{block}\u{201c} ist gesperrt (läuft, steht unmittelbar an oder wurde hier geändert) — Änderung nicht übernommen"),
        Alarm::Implausible { missing, of } => format!("Mitlauf: Fremdliste unplausibel ({missing} von {of} Events fehlen) — nichts geändert"),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::foreign::map::{self, MapConfig};
    use crate::foreign::mpl3::Mpl3;
    use crate::foreign::{ForeignFormat, ForeignList, ParseCtx};

    fn list() -> ForeignList {
        Mpl3.parse(include_str!("fixtures/mini.mpl").as_bytes(), &ParseCtx::default()).unwrap()
    }

    fn plan_of(l: &ForeignList) -> Plan {
        map::plan(l, &MapConfig::from_json(&json!({"childMap": {"LogoHD": {"type": "LOGO"}, "VIZ": {"type": "GRAPHIC"}}})))
    }

    fn state() -> AutomationState {
        AutomationState::new("a".into(), "b".into(), "m".into(), "g".into())
    }

    fn run(st: &mut AutomationState, p: &Plan, on_air: Option<&str>, now_ms: i64) -> Applied {
        apply(st, p, on_air, &HashMap::new(), Options::from_json(&json!({})), now_ms)
    }

    fn labels(st: &AutomationState) -> Vec<String> {
        st.playlist.items().iter().map(|i| st.metadata[i].label.clone()).collect()
    }

    /// Erstes Item auf Sendung nehmen, wie nach dem Einstieg.
    fn go_on_air(st: &mut AutomationState) -> String {
        st.playlist.cue(0).unwrap();
        st.playlist.take().unwrap();
        st.onair_since = Some(Instant::now());
        let id = st.playlist.items()[0].clone();
        st.last_live_item_id = Some(id.clone());
        id
    }

    #[test]
    fn erster_abgleich_baut_auf_und_will_einsteigen() {
        let l = list();
        let p = plan_of(&l);
        let mut st = state();
        let start = p.items[0].start_ms.unwrap();
        let a = run(&mut st, &p, Some("KEY-1"), start + 5_000);
        assert_eq!((a.added, a.removed, a.errors.len()), (2, 0, 0), "{:?}", a.errors);
        assert_eq!(labels(&st), ["Beispielsendung", "Live"]);
        assert_eq!(a.tasks.take.as_deref(), Some(st.playlist.items()[0].as_str()));
        assert_eq!(st.foreign.join.as_ref().map(|j| j.1), Some(5_000));
        let m = &st.metadata[&st.playlist.items()[1]];
        assert_eq!((m.media_ref.end_type.as_str(), m.start_type), ("manual", StartType::Fixtime));
        // Einstieg noch offen → wird wiederholt, Versatz neu berechnet.
        let r = run(&mut st, &p, Some("KEY-1"), start + 5_500);
        assert_eq!((r.tasks.take.is_some(), st.foreign.join.as_ref().map(|j| j.1)), (true, Some(5_500)));
        st.foreign.join = None;
        // Neustart bzw. Listenende: läuft hier nichts, wird wieder eingestiegen — außer der Bediener hat gestoppt.
        let r = run(&mut st, &p, Some("KEY-1"), start + 5_800);
        assert_eq!((r.tasks.take.is_some(), st.foreign.join.take().map(|j| j.1)), (true, Some(5_800)));
        st.foreign.stopped = true;
        // Zweiter Lauf: nichts.
        let b = run(&mut st, &p, Some("KEY-1"), start + 6_000);
        assert_eq!((b.added, b.updated, b.removed, b.reordered), (0, 0, 0, false));
        assert!(b.tasks.take.is_none() && b.alarms.is_empty());
    }

    #[test]
    fn laufendes_event_bleibt_nur_ende_und_kinder_aendern_sich() {
        let mut l = list();
        let p = plan_of(&l);
        let mut st = state();
        let start = p.items[0].start_ms.unwrap();
        run(&mut st, &p, Some("KEY-1"), start);
        let id = go_on_air(&mut st);
        let all = st.metadata[&id].children.iter().map(|c| c.id.clone()).collect();
        crate::plan_children_only(&mut st, &id, Instant::now(), &all);
        let runtimes = st.child_runtime.len();
        // Dauer verlängert, Logo entfernt, Medium geändert → Alarm, nichts am Medium.
        l.events[1].duration_ms = Some(120_000);
        l.events[1].children.remove(0);
        let a = run(&mut st, &plan_of(&l), Some("KEY-1"), start);
        assert_eq!((a.updated, a.added, a.removed), (1, 0, 0), "{:?} {:?}", a.errors, a.alarms);
        assert_eq!((st.metadata[&id].duration_ms, st.metadata[&id].children.len()), (120_000, 1));
        assert!(st.playlist.on_air() && st.playlist.current_index() == Some(0));
        assert!(st.child_runtime.len() <= runtimes);
        l.events[1].media_name = Some("ANDERS".into());
        let a = run(&mut st, &plan_of(&l), Some("KEY-1"), start);
        assert_eq!(a.updated, 0);
        assert!(a.alarms.iter().any(|x| x.contains("anderes Medium")));
        assert_eq!(st.metadata[&id].media, ItemMedia::File { path: "MEDIA0001".into() });
    }

    #[test]
    fn bedieneraenderung_bleibt_und_einfuegen_haelt_den_cursor() {
        let mut l = list();
        let p = plan_of(&l);
        let mut st = state();
        let start = p.items[0].start_ms.unwrap();
        run(&mut st, &p, Some("KEY-1"), start);
        let id = go_on_air(&mut st);
        let live = st.playlist.items()[1].clone();
        st.metadata.get_mut(&live).unwrap().duration_ms = 1234;
        let mut extra = l.events[1].clone();
        extra.uid = "99".into();
        extra.reconcile_key = Some("KEY-9".into());
        extra.title = "Neu".into();
        extra.children.clear();
        l.events.insert(2, extra);
        l.events[3].title = "Live geändert".into();
        let a = run(&mut st, &plan_of(&l), Some("KEY-1"), start);
        assert_eq!((a.added, a.updated), (1, 0), "{:?}", a.errors);
        assert_eq!(labels(&st), ["Beispielsendung", "Neu", "Live"]);
        assert_eq!(st.metadata[&live].duration_ms, 1234);
        assert_eq!(st.playlist.items()[st.playlist.current_index().unwrap()], id);
        assert!(st.playlist.on_air());
    }

    #[test]
    fn anhaltende_abweichung_wird_aufgeloest() {
        let l = list();
        let p = plan_of(&l);
        let mut st = state();
        let start = p.items[0].start_ms.unwrap();
        run(&mut st, &p, Some("KEY-1"), start);
        st.foreign.join = None;
        let id = go_on_air(&mut st);
        st.playlist.set_mode(crate::Mode::Auto);
        let live_start = p.items[1].start_ms.unwrap();
        assert!(run(&mut st, &p, Some("KEY-2"), live_start + 1_000).tasks.take.is_none(), "erst nur beobachten");
        // Vom Bediener geändertes laufendes Event wird nicht verdrängt.
        let link = st.metadata[&id].media_ref.foreign.clone();
        st.metadata.get_mut(&id).unwrap().duration_ms += 1;
        assert!(run(&mut st, &p, Some("KEY-2"), live_start + 30_000).tasks.take.is_none());
        st.metadata.get_mut(&id).unwrap().duration_ms -= 1;
        st.metadata.get_mut(&id).unwrap().media_ref.foreign = link;
        let a = run(&mut st, &p, Some("KEY-2"), live_start + 31_000);
        assert_eq!(a.tasks.take.as_deref(), Some(st.playlist.items()[1].as_str()), "{:?}", a.alarms);
        assert_eq!(st.foreign.join.as_ref().map(|j| j.1), Some(31_000));
        // Nur melden, wenn abgeschaltet.
        st.foreign.join = None;
        st.foreign.deviation_since_ms = Some(live_start);
        let o = Options::from_json(&json!({"resyncSec": 0}));
        assert!(apply(&mut st, &p, Some("KEY-2"), &HashMap::new(), o, live_start + 60_000).tasks.take.is_none());
    }

    #[test]
    fn hold_folgt_und_takt_wird_angelegt() {
        let l = list();
        let p = plan_of(&l);
        let mut st = state();
        let start = p.items[0].start_ms.unwrap();
        run(&mut st, &p, Some("KEY-1"), start);
        let id = go_on_air(&mut st);
        // 2 s Verzug: wird auf den Beginn laut Liste nachgezogen.
        run(&mut st, &p, Some("KEY-1"), start + 2_000);
        let elapsed = st.onair_since.unwrap().elapsed().as_millis();
        assert!((1_900..2_500).contains(&elapsed), "{elapsed}");
        // Auch der Schnitt (Grundlage des nächsten Wechsels) wandert mit.
        let tai = 2_000_000_000_000_000_000;
        (st.cut_tai_ns, st.onair_since) = (tai, Some(Instant::now()));
        run(&mut st, &p, Some("KEY-1"), start + 3_000);
        assert!((2_900_000_000..3_100_000_000).contains(&(tai - st.cut_tai_ns)), "{}", tai - st.cut_tai_ns);
        // Laufendes Event wartet (Hold), Fremdliste ist weiter.
        st.metadata.get_mut(&id).unwrap().media_ref.end_type = "manual".into();
        let states = HashMap::from([("KEY-2".to_string(), "Running".to_string())]);
        let next_start = p.items[1].start_ms.unwrap();
        let a = apply(&mut st, &p, Some("KEY-2"), &states, Options::from_json(&json!({})), next_start + 100);
        assert_eq!(a.tasks.take.as_deref(), Some(st.playlist.items()[1].as_str()));
        // In der Zukunft: als Fixzeit eingeplant.
        let a = apply(&mut st, &p, Some("KEY-2"), &states, Options::from_json(&json!({})), next_start - 5_000);
        assert!(a.tasks.take.is_none());
        assert_eq!(st.metadata[&st.playlist.items()[1]].start_at_utc_ms, Some(next_start));
    }
}
