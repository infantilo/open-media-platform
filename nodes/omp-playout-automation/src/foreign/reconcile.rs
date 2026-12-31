//! Abgleich der laufenden Playlist mit der Fremdliste (Kap. 112.2, `docs/entwuerfe/ENTWURF-SYNC-MITLAUF.md` §3).
//!
//! Rein: aus dem lokalen Stand, dem Plan der Fremdliste und dem Gedächtnis des letzten Abgleichs entsteht die neue
//! Reihenfolge samt Änderungen und Abweichungen. Schutzregeln:
//! * Gelaufenes und das **laufende** Event werden nie verschoben, entfernt oder mit neuem Medium geladen.
//! * Das als Nächstes fällige Event wird innerhalb des Sperrfensters nur angefasst, wenn die Zeit zum Neu-Cuen reicht.
//! * Vom Bediener Geändertes, Entferntes und Eingefügtes bleibt; die Reihenfolge folgt der Fremdliste erst, wenn diese
//!   selbst umsortiert.

use std::collections::{BTreeSet, HashMap, HashSet};

use serde::{Deserialize, Serialize};
use serde_json::Value;

use super::map::PlanItem;

/// Schlüssel eines Fremd-Events: Planungsschlüssel, sonst UID. Haupt- und Reserveliste liefern denselben Schlüssel.
pub fn block(i: &PlanItem) -> &str {
    i.patch.get("blockKey").and_then(Value::as_str).unwrap_or("")
}

pub fn key(i: &PlanItem) -> String {
    i.reconcile_key.clone().filter(|k| !k.is_empty()).unwrap_or_else(|| format!("uid:{}", i.uid))
}

/// Alles, was von der Fremdliste in das Item einfließt (ohne Notizen).
pub fn source_print(i: &PlanItem) -> String {
    let mut patch = i.patch.clone();
    patch.remove("note");
    serde_json::json!([i.append, patch, i.extra]).to_string()
}

/// Was beim Ändern ein neues Laden am Player erzwingt: Datei bzw. Quelle, Startmarke, Segment.
pub fn media_print(i: &PlanItem) -> String {
    let a = |k: &str| i.append.get(k).cloned().unwrap_or(Value::Null);
    let x = |k: &str| i.extra.get(k).cloned().unwrap_or_default();
    let mut v = vec![a("file"), a("eventType"), a("sourceSelectorJson"), x("SOM").into(), x("Segment").into()];
    // Nur wenn gesetzt, sonst sähe nach einem Update jedes gemerkte Medium geändert aus.
    if !i.asset_id.is_empty() {
        v.push(i.asset_id.clone().into());
    }
    Value::Array(v).to_string()
}

/// Verbindung eines lokalen Items zur Fremdliste (wird mit dem Item gespeichert).
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct Link {
    pub key: String,
    /// [`source_print`] des zuletzt übernommenen Stands.
    pub source: String,
    /// [`media_print`] des zuletzt übernommenen Stands.
    pub media: String,
    /// Medienkennung der Fremdliste (Asset-Suche), Segment (ab 1, 0 = keines) und Start-Timecode.
    #[serde(default)]
    pub name: String,
    #[serde(default)]
    pub segment: u32,
    #[serde(default, rename = "somTimecodeMs")]
    pub som_timecode_ms: i64,
    /// Fest zugeordnetes Asset der Zulieferung.
    #[serde(default, rename = "assetId", skip_serializing_if = "String::is_empty")]
    pub asset_id: String,
    /// Werbeblock-Kennung der Zulieferung: seine Events werden nur gemeinsam geändert.
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub block: String,
    /// Abdruck der lokalen Eigenschaften direkt nach dem Übernehmen; weicht er ab, hat der Bediener geändert.
    pub local: String,
}

#[derive(Debug, Clone, Default)]
pub struct LocalItem {
    pub id: String,
    pub link: Option<Link>,
    /// Lokale Eigenschaften weichen vom zuletzt Übernommenen ab.
    pub edited: bool,
}

#[derive(Debug, Clone, Default)]
pub struct Local {
    pub items: Vec<LocalItem>,
    /// Laufendes bzw. gecuetes Item.
    pub current: Option<usize>,
    pub on_air: bool,
    /// Zeit bis zum nächsten Wechsel; `None`, wenn kein Wechsel nach Uhr ansteht.
    pub next_in_ms: Option<i64>,
    /// Das laufende Event endet nicht von selbst (Hold bzw. manueller Start des Folgenden).
    pub waits: bool,
}

/// Gedächtnis des letzten Abgleichs.
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct Memory {
    /// Schlüssel in der Reihenfolge des letzten Plans.
    pub order: Vec<String>,
    /// Schlüssel, die schon einmal in die Playlist übernommen wurden (fehlt eines lokal, hat der Bediener es entfernt).
    pub applied: BTreeSet<String>,
}

#[derive(Debug, Clone, Copy)]
pub struct Limits {
    /// Sperrfenster vor dem nächsten Wechsel.
    pub freeze_ms: i64,
    /// Unter dieser Restzeit wird das nächste Event nicht mehr angefasst.
    pub min_recue_ms: i64,
    /// Die Quelle zählt ihre Stände selbst (Zulieferung): auch eine stark gekürzte oder leere Liste gilt.
    pub trusted: bool,
}

impl Default for Limits {
    fn default() -> Self {
        Self { freeze_ms: 10_000, min_recue_ms: 3_000, trusted: false }
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Step {
    /// Bestehendes Item; `update` = Index im Plan, wenn Eigenschaften zu übernehmen sind.
    Keep { id: String, update: Option<usize>, recue: bool },
    /// Neues Item aus dem Plan.
    New { plan: usize },
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(tag = "kind", rename_all = "camelCase")]
pub enum Alarm {
    /// Die Fremdliste nennt für das laufende Event ein anderes Medium.
    OnAirMediaChanged { key: String },
    /// Das laufende Event fehlt in der Fremdliste.
    OnAirMissing { key: String },
    /// Lokal und in der Fremdliste laufen verschiedene Events.
    Deviation { local: String, source: String },
    /// Änderung am nächsten Event kam zu spät.
    TooLate { key: String },
    /// Vom Bediener geändert, in der Fremdliste anders: bleibt wie lokal.
    KeptLocal { key: String },
    /// Die neue Liste ist unplausibel (zu viel fehlt): nichts geändert.
    Implausible { missing: usize, of: usize },
    /// Ein Werbeblock ist gesperrt (läuft, steht an oder ist geändert): er bleibt als Ganzes.
    BlockLocked { block: String },
}

/// Die Fremdliste hat bei einem wartenden Event weitergeschaltet.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct Follow {
    pub key: String,
    /// Geplanter Start laut Fremdliste (UTC ms).
    pub at_ms: Option<i64>,
}

#[derive(Debug, Default)]
pub struct Outcome {
    /// Vollständige neue Reihenfolge.
    pub order: Vec<Step>,
    pub removed: Vec<String>,
    pub alarms: Vec<Alarm>,
    pub follow: Option<Follow>,
    /// Gedächtnis für den nächsten Abgleich (Schlüssel neu übernommener Items inklusive).
    pub memory: Memory,
}

impl Outcome {
    /// Ändert sich an der Playlist etwas?
    pub fn changes(&self, local: &Local) -> bool {
        !self.removed.is_empty()
            || self.order.len() != local.items.len()
            || self.order.iter().zip(&local.items).any(|(s, l)| !matches!(s, Step::Keep { id, update: None, .. } if *id == l.id))
    }
}

fn keep(id: &str) -> Step {
    Step::Keep { id: id.to_string(), update: None, recue: false }
}

fn unchanged(local: &Local, mem: &Memory) -> Outcome {
    Outcome { order: local.items.iter().map(|i| keep(&i.id)).collect(), memory: mem.clone(), ..Default::default() }
}

/// `source_on_air`: Schlüssel des laut Fremdliste laufenden Events. `source_states`: Fremdzustand je Schlüssel.
pub fn reconcile(local: &Local, plan: &[PlanItem], source_on_air: Option<&str>, source_states: &HashMap<String, String>, mem: &Memory, lim: Limits) -> Outcome {
    let mut out = Outcome::default();
    let keys: Vec<String> = plan.iter().map(key).collect();
    let index: HashMap<&str, usize> = keys.iter().enumerate().map(|(n, k)| (k.as_str(), n)).collect();
    // Unantastbarer Anfang: alles Gelaufene und das laufende Event.
    let split = match local.current {
        Some(c) if local.on_air => (c + 1).min(local.items.len()),
        Some(c) => c.min(local.items.len()),
        None => 0,
    };
    let (head, tail) = local.items.split_at(split);
    let on_air = local.current.filter(|_| local.on_air).and_then(|c| local.items.get(c));
    let on_air_key = on_air.and_then(|i| i.link.as_ref()).map(|l| l.key.as_str());

    if let (Some(k), Some(s)) = (on_air_key, source_on_air)
        && k != s
    {
        out.alarms.push(Alarm::Deviation { local: k.to_string(), source: s.to_string() });
    }

    // Soll-Folge: alles im Plan nach dem laufenden Event, ohne das, was lokal schon hinter uns liegt.
    let behind: HashSet<&str> = head.iter().filter_map(|i| i.link.as_ref()).map(|l| l.key.as_str()).collect();
    let from = on_air_key.and_then(|k| index.get(k)).map(|n| n + 1).unwrap_or(0);
    let tail_keys: HashSet<&str> = tail.iter().filter_map(|i| i.link.as_ref()).map(|l| l.key.as_str()).collect();
    let desired: Vec<usize> = (from..plan.len())
        .filter(|n| !behind.contains(keys[*n].as_str()))
        // Schon übernommen, aber lokal nicht mehr da: vom Bediener entfernt.
        .filter(|n| tail_keys.contains(keys[*n].as_str()) || !mem.applied.contains(&keys[*n]))
        .collect();
    let wanted: HashSet<usize> = desired.iter().copied().collect();

    // Plausibilität, bevor irgendetwas entfernt wird.
    let linked = tail.iter().filter(|i| i.link.is_some()).count();
    let missing = tail.iter().filter_map(|i| i.link.as_ref()).filter(|l| !index.contains_key(l.key.as_str())).count();
    if !lim.trusted && ((linked > 0 && plan.is_empty()) || (linked >= 10 && missing * 2 > linked)) {
        let mut o = unchanged(local, mem);
        o.alarms = out.alarms;
        o.alarms.push(Alarm::Implausible { missing, of: linked });
        return o;
    }

    // Laufendes Event: nur weiche Änderungen.
    let mut head_steps: Vec<Step> = head.iter().map(|i| keep(&i.id)).collect();
    if let Some(item) = on_air
        && let Some(link) = &item.link
    {
        match index.get(link.key.as_str()) {
            None => out.alarms.push(Alarm::OnAirMissing { key: link.key.clone() }),
            Some(&n) if media_print(&plan[n]) != link.media => out.alarms.push(Alarm::OnAirMediaChanged { key: link.key.clone() }),
            Some(&n) if source_print(&plan[n]) != link.source => {
                if item.edited {
                    out.alarms.push(Alarm::KeptLocal { key: link.key.clone() });
                } else if let Some(Step::Keep { update, .. }) = head_steps.last_mut() {
                    *update = Some(n);
                }
            }
            Some(_) => {}
        }
    }

    // Bleibende Items des Rests.
    let mut kept: HashMap<usize, Step> = HashMap::new();
    let mut local_only: Vec<(usize, Step)> = Vec::new(); // (Position im alten Rest, Item)
    for (pos, item) in tail.iter().enumerate() {
        let found = item.link.as_ref().and_then(|l| index.get(l.key.as_str()).copied()).filter(|n| wanted.contains(n) && !kept.contains_key(n));
        match (&item.link, found) {
            (Some(link), Some(n)) => {
                let mut update = None;
                if source_print(&plan[n]) != link.source {
                    if item.edited {
                        out.alarms.push(Alarm::KeptLocal { key: link.key.clone() });
                    } else {
                        update = Some(n);
                    }
                }
                kept.insert(n, Step::Keep { id: item.id.clone(), update, recue: false });
            }
            (Some(link), None) if item.edited => {
                out.alarms.push(Alarm::KeptLocal { key: link.key.clone() });
                local_only.push((pos, keep(&item.id)));
            }
            (Some(_), None) => out.removed.push(item.id.clone()),
            (None, _) => local_only.push((pos, keep(&item.id))),
        }
    }

    // Reihenfolge: hat die Fremdliste umsortiert, gilt ihre; sonst bleibt die lokale und Neues kommt dazwischen.
    let previous: HashMap<&str, usize> = mem.order.iter().enumerate().map(|(n, k)| (k.as_str(), n)).collect();
    let mut seen_before = desired.iter().filter_map(|n| previous.get(keys[*n].as_str())).peekable();
    let mut reordered = false;
    while let Some(a) = seen_before.next() {
        if seen_before.peek().is_some_and(|b| *b < a) {
            reordered = true;
        }
    }
    let mut seq: Vec<usize> = if reordered {
        desired.clone()
    } else {
        let mut seq: Vec<usize> = tail
            .iter()
            .filter_map(|i| i.link.as_ref())
            .filter_map(|l| index.get(l.key.as_str()).copied())
            .filter(|n| kept.contains_key(n))
            .collect();
        seq.dedup();
        for (pos, n) in desired.iter().enumerate() {
            if kept.contains_key(n) {
                continue;
            }
            let at = desired[..pos].iter().rev().find_map(|p| seq.iter().position(|s| s == p)).map(|i| i + 1).unwrap_or(0);
            seq.insert(at, *n);
        }
        seq
    };
    seq.retain(|n| wanted.contains(n));
    let mut rest: Vec<Step> = seq.iter().map(|n| kept.remove(n).unwrap_or(Step::New { plan: *n })).collect();
    // Lokale Items hinter ihren bisherigen Vorgänger setzen.
    for (pos, step) in local_only {
        let at = tail[..pos]
            .iter()
            .rev()
            .find_map(|p| rest.iter().position(|s| matches!(s, Step::Keep { id, .. } if *id == p.id)))
            .map(|i| i + 1)
            .unwrap_or(0);
        rest.insert(at, step);
    }

    // Sperrfenster: das nächste fällige Event.
    if let Some(first) = tail.first()
        && let Some(left) = local.next_in_ms.filter(|l| *l < lim.freeze_ms)
    {
        let media_changes = matches!(rest.first(), Some(Step::Keep { id, update: Some(n), .. })
            if *id == first.id && first.link.as_ref().is_some_and(|l| media_print(&plan[*n]) != l.media));
        let replaced = !matches!(rest.first(), Some(Step::Keep { id, .. }) if *id == first.id);
        if replaced || media_changes {
            let k = first.link.as_ref().map(|l| l.key.clone()).unwrap_or_else(|| first.id.clone());
            if left < lim.min_recue_ms {
                out.alarms.push(Alarm::TooLate { key: k });
                out.removed.retain(|r| *r != first.id);
                rest.retain(|s| !matches!(s, Step::Keep { id, .. } if *id == first.id));
                rest.insert(0, keep(&first.id));
            } else if let Some(Step::Keep { recue, .. }) = rest.first_mut() {
                *recue = true;
            }
        }
    }

    keep_locked_blocks(local, plan, split, lim, &mut head_steps, &mut rest, &mut out);

    // Wartet das laufende Event und die Fremdliste hat weitergeschaltet?
    if local.waits
        && local.on_air
        && let Some(next) = (from..plan.len()).find(|n| !behind.contains(keys[*n].as_str()))
        && on_air_key.is_some_and(|k| index.contains_key(k) || source_on_air.is_some())
    {
        let k = &keys[next];
        let state = source_states.get(k).map(String::as_str).unwrap_or("");
        if matches!(state, "Preroll" | "Running") || source_on_air == Some(k.as_str()) {
            out.follow = Some(Follow { key: k.clone(), at_ms: plan[next].start_ms });
        }
    }

    out.memory = Memory { order: keys.clone(), applied: mem.applied.clone() };
    for s in &rest {
        if let Step::New { plan } = s {
            out.memory.applied.insert(keys[*plan].clone());
        }
    }
    // Schlüssel, die es in der Fremdliste nicht mehr gibt, vergessen.
    out.memory.applied.retain(|k| index.contains_key(k.as_str()));
    head_steps.append(&mut rest);
    out.order = head_steps;
    out
}

/// Ganz oder gar nicht: ein gesperrter Werbeblock bleibt vollständig wie er ist, statt halb getauscht zu werden.
/// Gesperrt ist er, sobald eines seiner Events läuft oder gelaufen ist, sein erstes noch ausstehendes innerhalb des
/// Sperrfensters liegt oder der Bediener eines geändert hat.
fn keep_locked_blocks(local: &Local, plan: &[PlanItem], split: usize, lim: Limits, head: &mut [Step], rest: &mut Vec<Step>, out: &mut Outcome) {
    let block_of = |i: &LocalItem| i.link.as_ref().map(|l| l.block.clone()).unwrap_or_default();
    let tail = &local.items[split..];
    let mut blocks: Vec<String> = local.items.iter().map(block_of).filter(|b| !b.is_empty()).collect();
    blocks.dedup();
    let imminent = local.next_in_ms.is_some_and(|left| left < lim.freeze_ms);
    for b in blocks {
        let members: Vec<&LocalItem> = local.items.iter().filter(|i| block_of(i) == b).collect();
        let locked = local.items[..split].iter().any(|i| block_of(i) == b)
            || (imminent && tail.first().is_some_and(|i| block_of(i) == b))
            || members.iter().any(|i| i.edited);
        if !locked {
            continue;
        }
        let ours = |id: &str| members.iter().any(|m| m.id == id);
        let touches = |s: &Step| match s {
            Step::New { plan: n } => block(&plan[*n]) == b,
            Step::Keep { id, update, .. } => update.is_some_and(|n| ours(id) || block(&plan[n]) == b),
        };
        if !out.removed.iter().any(|r| ours(r)) && !head.iter().chain(rest.iter()).any(touches) {
            continue;
        }
        for s in head.iter_mut() {
            if let Step::Keep { id, update, .. } = s
                && ours(id)
            {
                *update = None;
            }
        }
        out.removed.retain(|r| !ours(r));
        let is_of_block = |s: &Step| match s {
            Step::New { plan: n } => block(&plan[*n]) == b,
            Step::Keep { id, .. } => ours(id),
        };
        let at = rest.iter().position(is_of_block);
        rest.retain(|s| !is_of_block(s));
        let old: Vec<usize> = (0..tail.len()).filter(|p| block_of(&tail[*p]) == b).collect();
        if let Some(&first) = old.first() {
            let at = at.map(|a| a.min(rest.len())).unwrap_or_else(|| {
                tail[..first]
                    .iter()
                    .rev()
                    .find_map(|p| rest.iter().position(|s| matches!(s, Step::Keep { id, .. } if *id == p.id)))
                    .map(|i| i + 1)
                    .unwrap_or(0)
            });
            for (offset, p) in old.iter().enumerate() {
                rest.insert(at + offset, keep(&tail[*p].id));
            }
        }
        out.alarms.push(Alarm::BlockLocked { block: b });
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    fn item(k: &str) -> PlanItem {
        PlanItem {
            uid: format!("u-{k}"),
            reconcile_key: Some(k.to_string()),
            append: json!({"label": k, "file": format!("{k}.mxf"), "durationMs": 60_000}).as_object().unwrap().clone(),
            patch: Default::default(),
            media_name: Some(k.into()),
            title: k.into(),
            is_live: false,
            start_ms: Some(1000),
            end_ms: None,
            extra: Default::default(),
            done: false,
            segment: 0,
            som_timecode_ms: 0,
            asset_id: String::new(),
        }
    }

    fn plan(keys: &str) -> Vec<PlanItem> {
        keys.split_whitespace().map(item).collect()
    }

    /// Lokale Liste, die genau dem Plan entspricht; `on_air` = Index des laufenden Items.
    fn local(p: &[PlanItem], on_air: usize) -> (Local, Memory) {
        let items = p
            .iter()
            .map(|i| LocalItem { id: format!("i{}", key(i)), link: Some(Link { key: key(i), source: source_print(i), media: media_print(i), ..Default::default() }), edited: false })
            .collect();
        let mem = Memory { order: p.iter().map(key).collect(), applied: p.iter().map(key).collect() };
        (Local { items, current: Some(on_air), on_air: true, next_in_ms: Some(60_000), waits: false }, mem)
    }

    fn run(l: &Local, p: &[PlanItem], m: &Memory) -> Outcome {
        reconcile(l, p, l.current.and_then(|c| l.items[c].link.as_ref()).map(|x| x.key.as_str()), &HashMap::new(), m, Limits::default())
    }

    /// Neue Reihenfolge lesbar: `a` unverändert, `a*` Update, `a!` mit Neu-Cuen, `+a` neu.
    fn show(o: &Outcome, p: &[PlanItem]) -> String {
        o.order
            .iter()
            .map(|s| match s {
                Step::Keep { id, update, recue } => format!("{}{}{}", &id[1..], if update.is_some() { "*" } else { "" }, if *recue { "!" } else { "" }),
                Step::New { plan } => format!("+{}", key(&p[*plan])),
            })
            .collect::<Vec<_>>()
            .join(" ")
    }

    #[test]
    fn gleiche_liste_aendert_nichts() {
        let p = plan("a b c d");
        let (l, m) = local(&p, 1);
        let o = run(&l, &p, &m);
        assert!(!o.changes(&l) && o.alarms.is_empty() && o.follow.is_none());
    }

    #[test]
    fn einfuegen_loeschen_verschieben_aendern() {
        let p = plan("a b c d");
        let (l, m) = local(&p, 0);
        let p2 = plan("a b x c d");
        let o = run(&l, &p2, &m);
        assert_eq!(show(&o, &p2), "a b +x c d");
        assert!(o.changes(&l) && o.memory.applied.contains("x"));
        let p2 = plan("a b d");
        let o = run(&l, &p2, &m);
        assert_eq!((show(&o, &p2).as_str(), o.removed.clone()), ("a b d", vec!["ic".to_string()]));
        let p2 = plan("a d b c");
        assert_eq!(show(&run(&l, &p2, &m), &p2), "a d b c");
        let mut p2 = p.clone();
        p2[2].append.insert("durationMs".into(), json!(30_000));
        assert_eq!(show(&run(&l, &p2, &m), &p2), "a b c* d");
    }

    #[test]
    fn gelaufenes_und_laufendes_bleiben() {
        let p = plan("a b c d");
        let (l, m) = local(&p, 1);
        // Gelaufenes verschwindet aus der Fremdliste: lokal unangetastet.
        let p2 = plan("b c d");
        let o = run(&l, &p2, &m);
        assert!(!o.changes(&l) && o.alarms.is_empty());
        // Laufendes verschwindet: Alarm, nichts am laufenden Event.
        let p2 = plan("c d");
        let o = run(&l, &p2, &m);
        assert!(!o.changes(&l));
        assert!(o.alarms.contains(&Alarm::OnAirMissing { key: "b".into() }));
        // Anderes Medium am laufenden Event: Alarm, kein Update.
        let mut p2 = p.clone();
        p2[1].append.insert("file".into(), json!("anders.mxf"));
        let o = run(&l, &p2, &m);
        assert!(!o.changes(&l));
        assert_eq!(o.alarms, vec![Alarm::OnAirMediaChanged { key: "b".into() }]);
        // Nur das Ende ändert sich: weiches Update.
        let mut p2 = p.clone();
        p2[1].append.insert("durationMs".into(), json!(90_000));
        assert_eq!(show(&run(&l, &p2, &m), &p2), "a b* c d");
    }

    #[test]
    fn sperrfenster() {
        let p = plan("a b c");
        let (mut l, m) = local(&p, 0);
        let p2 = plan("a x b c");
        l.next_in_ms = Some(8_000);
        assert_eq!(show(&run(&l, &p2, &m), &p2), "a +x b c");
        l.next_in_ms = Some(1_000);
        let o = run(&l, &p2, &m);
        assert_eq!(show(&o, &p2), "a b +x c");
        assert!(o.alarms.contains(&Alarm::TooLate { key: "b".into() }));
        // Zu spät entfernt: bleibt.
        let p2 = plan("a c");
        let o = run(&l, &p2, &m);
        assert!(o.removed.is_empty() && show(&o, &p2) == "a b c");
        // Medienwechsel mit genug Zeit: neu cuen; Titeländerung: kein neues Cue.
        l.next_in_ms = Some(5_000);
        let mut p2 = p.clone();
        p2[1].append.insert("file".into(), json!("neu.mxf"));
        assert_eq!(show(&run(&l, &p2, &m), &p2), "a b*! c");
        let mut p2 = p.clone();
        p2[1].append.insert("label".into(), json!("neu"));
        assert_eq!(show(&run(&l, &p2, &m), &p2), "a b* c");
    }

    #[test]
    fn bediener_hat_vorrang() {
        let p = plan("a b c d");
        let (mut l, m) = local(&p, 0);
        // Geändert: kein Update, Hinweis.
        l.items[2].edited = true;
        let mut p2 = p.clone();
        p2[2].append.insert("durationMs".into(), json!(1));
        let o = run(&l, &p2, &m);
        assert!(!o.changes(&l));
        assert_eq!(o.alarms, vec![Alarm::KeptLocal { key: "c".into() }]);
        // Entfernt: kommt nicht wieder. Eingefügt: bleibt hinter seinem Vorgänger.
        let (mut l, m) = local(&p, 0);
        l.items.remove(2);
        l.items.insert(2, LocalItem { id: "iEIGEN".into(), ..Default::default() });
        let o = run(&l, &p, &m);
        assert_eq!(show(&o, &p), "a b EIGEN d");
        assert!(!o.changes(&l));
        // Lokal umsortiert bleibt, solange die Fremdliste ihre Folge nicht ändert …
        let (mut l, m) = local(&p, 0);
        l.items.swap(2, 3);
        assert!(!run(&l, &p, &m).changes(&l));
        let p2 = plan("a b x c d");
        assert_eq!(show(&run(&l, &p2, &m), &p2), "a b +x d c");
        // … und folgt ihr, sobald sie umsortiert.
        let p2 = plan("a c b d");
        assert_eq!(show(&run(&l, &p2, &m), &p2), "a c b d");
    }

    #[test]
    fn haupt_und_reserveliste_sind_gleich() {
        let p = plan("a b c");
        let (l, m) = local(&p, 0);
        let mut other = p.clone();
        other.iter_mut().for_each(|i| i.uid = format!("andere-{}", i.uid));
        let o = run(&l, &other, &m);
        assert!(!o.changes(&l) && o.alarms.is_empty());
    }

    #[test]
    fn unplausible_liste_aendert_nichts() {
        let p = plan("a b c d e f g h i j k l");
        let (l, m) = local(&p, 0);
        let o = run(&l, &plan("a b c"), &m);
        assert!(!o.changes(&l));
        assert!(matches!(o.alarms.last(), Some(Alarm::Implausible { missing: 9, of: 11 })));
        assert!(!run(&l, &[], &m).changes(&l));
    }

    #[test]
    fn hold_folgt_der_fremdliste() {
        let p = plan("a b c");
        let (mut l, m) = local(&p, 0);
        l.waits = true;
        l.next_in_ms = None;
        let states = |s: &str| HashMap::from([("b".to_string(), s.to_string())]);
        let f = |l: &Local, src: &str, st: &str| reconcile(l, &p, Some(src), &states(st), &m, Limits::default()).follow;
        assert!(f(&l, "a", "Cued").is_none());
        assert_eq!(f(&l, "a", "Preroll"), Some(Follow { key: "b".into(), at_ms: Some(1000) }));
        assert_eq!(f(&l, "b", "Running").map(|f| f.key), Some("b".into()));
        // Ohne Warten entscheidet die eigene Uhr; Abweichung wird gemeldet.
        l.waits = false;
        let o = reconcile(&l, &p, Some("c"), &states("Running"), &m, Limits::default());
        assert!(o.follow.is_none());
        assert!(o.alarms.contains(&Alarm::Deviation { local: "a".into(), source: "c".into() }));
    }

    #[test]
    fn erster_abgleich_in_leere_liste() {
        let p = plan("a b c");
        let o = run_empty(&p);
        assert_eq!(show(&o, &p), "+a +b +c");
    }

    fn run_empty(p: &[PlanItem]) -> Outcome {
        reconcile(&Local::default(), p, Some("a"), &HashMap::new(), &Memory::default(), Limits::default())
    }

    /// Plan mit Werbeblock `W`: alle Keys, die mit `w` beginnen.
    fn with_block(keys: &str) -> Vec<PlanItem> {
        let mut p = plan(keys);
        for i in &mut p {
            if i.title.starts_with('w') {
                i.patch.insert("blockKey".into(), json!("W"));
            }
        }
        p
    }

    fn block_local(p: &[PlanItem]) -> (Local, Memory) {
        let (mut l, m) = local(p, 0);
        for (item, i) in l.items.iter_mut().zip(p) {
            item.link.as_mut().unwrap().block = block(i).to_string();
        }
        (l, m)
    }

    #[test]
    fn a_block_is_swapped_as_a_whole_or_not_at_all() {
        let old = with_block("a w1 w2 b");
        let new = with_block("a w3 w4 b");
        let (mut l, m) = block_local(&old);
        l.next_in_ms = Some(10_000); // genau an der Grenze: noch offen
        let o = run(&l, &new, &m);
        assert_eq!(show(&o, &new), "a +w3 +w4 b");
        assert!(o.removed.len() == 2 && !o.alarms.iter().any(|a| matches!(a, Alarm::BlockLocked { .. })));
        l.next_in_ms = Some(9_999); // eine Millisekunde später: gesperrt
        let o = run(&l, &new, &m);
        assert_eq!(show(&o, &new), "a w1 w2 b");
        assert!(o.removed.is_empty() && o.alarms.contains(&Alarm::BlockLocked { block: "W".into() }), "{:?}", o.alarms);
        assert!(!o.memory.applied.contains("w3"), "Verworfenes gilt nicht als übernommen");
    }

    #[test]
    fn a_running_or_edited_block_stays_complete() {
        let old = with_block("a w1 w2 b");
        let new = with_block("a w3 b");
        let (mut l, m) = block_local(&old);
        l.current = Some(1); // erstes Block-Event läuft
        let o = run(&l, &new, &m);
        assert_eq!(show(&o, &new), "a w1 w2 b");
        assert!(o.removed.is_empty());
        l.current = Some(0);
        l.items[2].edited = true;
        let o = run(&l, &new, &m);
        assert_eq!(show(&o, &new), "a w1 w2 b");
        // ein unveränderter gesperrter Block meldet nichts
        let o = run(&l, &old, &m);
        assert!(!o.alarms.iter().any(|a| matches!(a, Alarm::BlockLocked { .. })));
    }
}
