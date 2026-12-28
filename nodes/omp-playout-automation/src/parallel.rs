//! Parallelkanal (Kap. 127): ein zweiter Kanal sendet das Programm des Hauptkanals und weicht nur dort ab, wo es vorgesehen ist
//! (z. B. eine barrierefreie Fassung oder fehlende Rechte).
//!
//! Kein eigener Ablauf, sondern **Hauptprogramm + Abweichungsschicht**: aus den Events des Hauptkanals, deren Marken
//! („Abweichung beginnt/endet“) und den Zuordnungen dieses Kanals entsteht laufend eine Zeitleiste „was gehört wann auf den
//! Ausgang“. Der Regler ([`tick`]) vergleicht sie mit dem, was gerade läuft, und schaltet bei Unterschied — zustandsbasiert, nicht
//! auf einzelne Auslöser angewiesen: Neustart, verpasste Meldung oder Handgriff heilen sich von selbst.
//!
//! **Fail-closed:** In einer Abweichung geht nie das Hauptprogramm auf den Ausgang, solange es der Bediener nicht ausdrücklich
//! verlangt. Fehlt der Ersatz, kommt der Notersatz (Hinweistafel, Evergreen), zuletzt Schwarz.
//!
//! Medien stehen überall als Kurzform `art:wert` (wie die Idle-Quelle): `live:<Name>`, `file:<Datei>`, `image:<Bild>`, dazu
//! `notice` (Hinweistafel), `evergreen` und `main` (Hauptprogramm).

use std::collections::{BTreeMap, BTreeSet};
use std::sync::Arc;
use std::time::{Duration, Instant};

use serde::{Deserialize, Serialize};
use serde_json::{json, Value};

use crate::{AutomationState, AutomationStore, Channel, ItemMedia, ItemMeta, StartType, Transition};

pub const MAIN: &str = "main";
const BLACK: &str = "pattern:black";
/// Item-ID, unter der die laufende Ausgabe im As-Run geführt wird.
pub const ITEM: &str = "parallel";

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct Config {
    pub enabled: bool,
    /// Woher der Ablauf des Hauptkanals kommt: `node:<Label>` (Playout-Automation) oder `list:<Adapter>` (Fremdliste dieses Nodes).
    pub main: String,
    /// Programmsignal des Hauptkanals (`live:<Name>`).
    pub main_source: String,
    /// Programmton des Hauptkanals (`live:<Name>` eines Tonsenders); leer = Tonmischer des Hauptkanals, sonst der Ton des Programmsignals.
    pub main_sound: String,
    /// Laufzeit des Hauptsignals bis hierher (z. B. Sicherheitspuffer): um so viel später wird geschaltet.
    pub main_delay_ms: i64,
    /// Dateiname der Ersatzfassung aus der Medienkennung, z. B. `{name}_B.mxf` (leer = keine automatische Zuordnung).
    pub clip_template: String,
    /// Ersatz für markierte Events ohne eigene Zuordnung (Kurzform; leer = keiner).
    pub default_replacement: String,
    pub notice: String,
    pub evergreen: String,
    /// Notersatz: `notice` oder `evergreen` zuerst.
    pub fallback: String,
    /// Bei Hinweistafel/Evergreen so viel früher weg vom Hauptprogramm und später zurück.
    pub guard_ms: i64,
    /// Vorwarnung für fehlenden Ersatz.
    pub warn_min: i64,
    /// Wiederkehrende Zuordnungen, die erste passende gilt.
    pub rules: Vec<Rule>,
}

impl Default for Config {
    fn default() -> Self {
        Config {
            enabled: false,
            main: String::new(),
            main_source: String::new(),
            main_sound: String::new(),
            main_delay_ms: 0,
            clip_template: String::new(),
            default_replacement: String::new(),
            notice: String::new(),
            evergreen: String::new(),
            fallback: "notice".into(),
            guard_ms: 200,
            warn_min: 30,
            rules: Vec::new(),
        }
    }
}

/// `pattern` (mit `*`/`?`) passt auf Titel oder Medienkennung bzw. Live-Quelle des Haupt-Events.
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct Rule {
    pub pattern: String,
    pub replacement: String,
    /// Auch ohne Marke im Ablauf anwenden (z. B. Sendungen, für die nie Rechte bestehen).
    pub always: bool,
}

/// Teil eines Events (`from`/`to` in ms ab dessen Beginn; fehlt eine Grenze, gilt Anfang bzw. Ende).
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct Part {
    #[serde(skip_serializing_if = "Option::is_none")]
    pub from_ms: Option<i64>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub to_ms: Option<i64>,
    pub replacement: String,
}

/// Gespeicherter Zustand.
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct Saved {
    pub config: Config,
    /// Zuordnungen je Haupt-Event (Schlüssel wie im Abgleich).
    pub assignments: BTreeMap<String, Vec<Part>>,
    /// Handbetrieb: leer = Automatik, sonst Kurzform (`main`, `notice`, `evergreen`, …).
    pub override_to: String,
    /// Der Handbetrieb endet mit diesem Event (leer = bleibt, bis er aufgehoben wird).
    pub override_key: String,
    /// Events, die zuletzt innerhalb einer Abweichung lagen (die Liste schneidet Gelaufenes oben ab — auch den Beginn eines Blocks).
    pub inside: BTreeSet<String>,
}

/// Laufender Stand (nicht gespeichert).
#[derive(Debug, Default)]
pub struct Live {
    pub main: Option<Main>,
    pub main_rev: String,
    pub main_at: Option<Instant>,
    /// Der Hauptkanal weiß gerade nicht, was auf seinem Programm steht; `main` ist der letzte sichere Stand.
    main_unsure: bool,
    /// Schaltzeitpunkt eines Handgriffs weg vom erlaubten Hauptprogramm.
    hand_at: Option<i64>,
    pub timeline: Vec<Segment>,
    pub warnings: Vec<String>,
    pub current: Option<OnOutput>,
    pub note: String,
    fetch_error: Option<String>,
    since: Option<Instant>,
    /// (Player-Node, [`load_key`]): dieser Inhalt liegt schon auf dem Standby-Kanal.
    pub prepared: Option<(String, String)>,
    /// Schranke am Mischer: bis zu diesem Ursprung (TAI ns) darf das Hauptprogramm zu sehen sein; wann zuletzt gesetzt.
    lease: Option<(u64, Instant)>,
    prepare_retry: Option<Instant>,
    /// Schranke am Tonmischer zuletzt gesetzt: (Tonmischer, Player-Node) → (bis, wann).
    sound: BTreeMap<(String, String), (u64, Instant)>,
    /// Kein Parallelkanal: vorhandene Schranken sind aufgehoben.
    released: bool,
    /// Letzter Takt des Reglers; nach einer Pause gilt der Ablauf des Hauptkanals bis zum nächsten Abruf als veraltet.
    ticked: Option<Instant>,
    resumed: Option<Instant>,
    /// Der Player auf Sendung antwortet nicht mehr: seit wann, und wann zuletzt gefragt wurde.
    silent: Option<Instant>,
    probed: Option<Instant>,
    /// Rückkehr zum Hauptprogramm wartet auf den Schnitt im Hauptkanal; seit wann, und ob das Ende der Ersatzdatei gehalten wird.
    waiting: Option<Instant>,
    clip_held: bool,
    failures: u32,
    retry_at: Option<Instant>,
    warned: BTreeSet<String>,
}

#[derive(Debug, Clone, PartialEq)]
pub struct OnOutput {
    pub identity: String,
    pub spec: String,
    pub title: String,
    pub since_ms: i64,
    pub player_node: Option<String>,
    /// Bildmischer, an dem geschaltet wurde (neu gestartet = neue Node: neu aufschalten).
    pub mixer_node: Option<String>,
    /// Geladene Live-Quelle (Sender-ID), sonst leer.
    pub sender: String,
    /// Hier ist die Ersatzdatei zu Ende (UTC ms), soweit bekannt.
    pub clip_end_ms: Option<i64>,
    pub fallback: bool,
}

/// Ein Event des Hauptkanals.
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct MainEvent {
    pub key: String,
    pub title: String,
    /// Medienkennung bzw. Live-Quelle.
    pub media: String,
    pub live: bool,
    pub start_ms: Option<i64>,
    /// 0 = offen.
    pub duration_ms: i64,
    /// Endet nicht nach der Uhr.
    pub hold: bool,
    pub mark_start: bool,
    pub mark_stop: bool,
}

#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct Main {
    pub on_air: bool,
    /// Nicht auf Sendung, aber womöglich steht noch ein Beitrag auf dem Programm (Automation gerade gestartet, Liste ausgetauscht).
    pub unsure: bool,
    /// Laufzeit des Mischers im Hauptkanal (ms), 0 = unbekannt.
    pub delay_ms: i64,
    /// Bildmischer des Hauptkanals (Node-ID) und der Sender, der dort nach dem letzten Take im Programm stehen muss (leer = unbekannt).
    pub mixer: String,
    pub program: String,
    /// Tonmischer des Hauptkanals (Node-ID, leer = keiner).
    pub sound: String,
    /// Schlüssel des laufenden Events.
    pub current: String,
    pub events: Vec<MainEvent>,
}

#[derive(Debug, Clone, PartialEq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Segment {
    pub key: String,
    pub title: String,
    /// UTC ms am Ausgang dieses Kanals; `None` = noch nicht bestimmbar.
    pub start_ms: Option<i64>,
    pub end_ms: Option<i64>,
    /// Was auf den Ausgang gehört (Kurzform, nie `notice`/`evergreen`, sondern deren Inhalt).
    pub spec: String,
    /// Beginn des Haupt-Events: davon hängt die Position in einer Ersatzfassung ab (Hinweistafel und Evergreen beginnen vorn).
    pub base_ms: Option<i64>,
    /// Der vorgesehene Ersatz ist nicht da; es läuft der Notersatz.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub problem: Option<String>,
    /// Vorgesehener Ersatz, der fehlt (für die Pullliste).
    #[serde(skip_serializing_if = "Option::is_none")]
    pub missing: Option<String>,
    /// Hinweistafel oder Evergreen statt einer Ersatzfassung.
    pub blocked: bool,
    /// Der Hauptkanal hat dieses Event schon erreicht (nicht nur geplant).
    pub confirmed: bool,
}

impl Segment {
    /// Gleicher Wert = am Ausgang ändert sich nichts. Dateien gehören zu ihrem Event, alles andere läuft durch.
    pub fn identity(&self) -> String {
        if self.spec.starts_with("file:") { format!("{}@{}", self.spec, self.key) } else { self.spec.clone() }
    }
    pub fn is_main(&self) -> bool {
        self.spec == MAIN
    }
}

/// Je Event: liegt es in einer Abweichung? Der Schluss gilt nach dem Event, das ihn trägt; ein weiterer Beginn im Block ändert nichts.
pub fn inside_flags(events: &[MainEvent], memory: &BTreeSet<String>, warnings: &mut Vec<String>) -> Vec<bool> {
    let mut inside = false;
    let mut seen_mark = false;
    let mut out = Vec::with_capacity(events.len());
    let mut opened: Option<&MainEvent> = None;
    for e in events {
        if e.mark_start {
            seen_mark = true;
            if !inside {
                opened = Some(e);
            }
            inside = true;
        }
        // Der Beginn kann oben aus der Liste gefallen sein: dann gilt, was wir uns gemerkt haben.
        let here = inside || (!seen_mark && memory.contains(&e.key)) || e.mark_stop;
        if e.mark_stop {
            if !inside && !memory.contains(&e.key) {
                warnings.push(format!("„{}\u{201c}: Abweichung endet, ohne dass ein Beginn bekannt ist — nur dieses Event weicht ab", e.title));
            }
            inside = false;
            seen_mark = true;
        }
        out.push(here);
    }
    if inside && let Some(e) = opened {
        warnings.push(format!("Abweichung ab „{}\u{201c} hat kein Ende im Ablauf", e.title));
    }
    out
}

/// Prüft, ob ein Medium spielbar ist (`None` = ja, sonst der Grund).
pub type Check<'a> = dyn Fn(&str) -> Option<String> + 'a;

fn expand(spec: &str, cfg: &Config) -> String {
    match spec {
        "notice" => cfg.notice.clone(),
        "evergreen" => cfg.evergreen.clone(),
        s => s.to_string(),
    }
}

/// Notersatz: das Erste, das da ist — nie das Hauptprogramm.
pub fn fallback(cfg: &Config, check: &Check) -> String {
    let order = if cfg.fallback == "evergreen" { [&cfg.evergreen, &cfg.notice] } else { [&cfg.notice, &cfg.evergreen] };
    order.into_iter().find(|s| !s.is_empty() && *s != MAIN && check(s).is_none()).cloned().unwrap_or_else(|| BLACK.to_string())
}

/// Vorgesehener Ersatz für ein Event ohne eigene Zuordnung.
fn planned(e: &MainEvent, marked: bool, cfg: &Config, check: &Check) -> Option<String> {
    let rule = cfg.rules.iter().find(|r| {
        (marked || r.always) && !r.pattern.is_empty() && (crate::foreign::sync::glob(&r.pattern, &e.title) || (!e.media.is_empty() && crate::foreign::sync::glob(&r.pattern, &e.media)))
    });
    if let Some(r) = rule {
        return Some(r.replacement.clone());
    }
    if !marked {
        return Some(MAIN.to_string());
    }
    let clip = (!e.live && !e.media.is_empty() && cfg.clip_template.contains("{name}")).then(|| {
        let stem = e.media.rsplit_once('.').filter(|(_, x)| x.len() <= 4).map_or(e.media.as_str(), |x| x.0);
        format!("file:{}", cfg.clip_template.replace("{name}", stem))
    });
    match clip {
        Some(c) if check(&c).is_none() || cfg.default_replacement.is_empty() => Some(c),
        _ => Some(cfg.default_replacement.clone()).filter(|r| !r.is_empty()),
    }
}

/// Baut die Zeitleiste ab dem Event, das `now` am Ausgang läuft. Das kann vor dem laufenden des Hauptkanals liegen: er kündigt
/// einen Wechsel vor dem Schnitt an, und sein Signal braucht bis hierher (`main_delay_ms`).
pub fn build(main: &Main, saved: &Saved, now: i64, check: &Check) -> (Vec<Segment>, BTreeSet<String>, Vec<String>) {
    let cfg = &saved.config;
    let mut warnings = Vec::new();
    let flags = inside_flags(&main.events, &saved.inside, &mut warnings);
    let inside: BTreeSet<String> = main.events.iter().zip(&flags).filter(|(_, f)| **f).map(|(e, _)| e.key.clone()).collect();
    let cur = main.events.iter().position(|e| e.key == main.current).unwrap_or(0);
    let mut from = cur;
    while from > 0 && main.events[from].start_ms.is_some_and(|s| s + cfg.main_delay_ms + cfg.guard_ms > now) {
        from -= 1;
    }
    let mut raw: Vec<Segment> = Vec::new();
    for (i, e) in main.events.iter().enumerate().skip(from) {
        let start = e.start_ms.map(|s| s + cfg.main_delay_ms);
        let end = if e.hold && i >= cur {
            None
        } else {
            main.events.get(i + 1).and_then(|n| n.start_ms).map(|s| s + cfg.main_delay_ms).or_else(|| start.filter(|_| e.duration_ms > 0).map(|s| s + e.duration_ms))
        };
        let default = planned(e, flags[i], cfg, check);
        let mut parts: Vec<Part> = saved.assignments.get(&e.key).cloned().unwrap_or_default();
        parts.retain(|p| !p.replacement.is_empty());
        parts.sort_by_key(|p| p.from_ms.unwrap_or(0));
        // Lücken zwischen den Teilen füllt die Vorgabe des Events.
        let mut cuts: Vec<(i64, Option<i64>, Option<String>)> = Vec::new();
        let mut at = 0i64;
        for p in &parts {
            let f = p.from_ms.unwrap_or(0).max(at);
            if p.to_ms.is_some_and(|t| t <= f) {
                continue;
            }
            if f > at {
                cuts.push((at, Some(f), default.clone()));
            }
            cuts.push((f, p.to_ms, Some(p.replacement.clone())));
            match p.to_ms {
                Some(t) => at = t,
                None => {
                    at = i64::MAX;
                    break;
                }
            }
        }
        if at != i64::MAX {
            cuts.push((at, None, default));
        }
        for (f, t, spec) in cuts {
            let s = start.map(|s| s + f);
            let mut en = match (t, start) {
                (Some(t), Some(s)) => Some(s + t),
                _ => end,
            };
            if let (Some(a), Some(b)) = (en, end) {
                en = Some(a.min(b));
            }
            if matches!((s, en), (Some(a), Some(b)) if b <= a) {
                continue;
            }
            let want = spec.map(|s| expand(&s, cfg)).filter(|s| !s.is_empty());
            let mut missing = None;
            let (spec, problem) = match want {
                Some(w) if w == MAIN => (w, None),
                Some(w) => match check(&w) {
                    None => (w, None),
                    Some(why) => {
                        missing = Some(w);
                        (fallback(cfg, check), Some(why))
                    }
                },
                None => (fallback(cfg, check), Some("kein Ersatz zugeordnet".to_string())),
            };
            let blocked = spec != MAIN && (problem.is_some() || spec == cfg.notice || spec == cfg.evergreen);
            raw.push(Segment { key: e.key.clone(), title: e.title.clone(), start_ms: s, end_ms: en, spec, base_ms: start.filter(|_| !blocked), problem, missing, blocked, confirmed: i <= cur });
        }
    }
    // Zusammenfassen, was am Ausgang durchläuft (nie über eine unbekannte Zeitgrenze hinweg: dort entscheidet erst der Hauptkanal).
    let mut out: Vec<Segment> = Vec::new();
    for s in raw {
        match out.last_mut() {
            Some(l) if l.identity() == s.identity() && l.problem == s.problem && l.missing == s.missing && s.start_ms.is_some() && l.end_ms == s.start_ms => l.end_ms = s.end_ms,
            _ => out.push(s),
        }
    }
    // Sicherheitsabstand um gesperrte Abschnitte: früher vom Hauptprogramm weg, später zurück.
    if cfg.guard_ms > 0 {
        for i in 1..out.len() {
            let shift = match (out[i - 1].is_main(), out[i - 1].blocked, out[i].is_main(), out[i].blocked) {
                (true, _, _, true) => -cfg.guard_ms,
                (_, true, true, _) => cfg.guard_ms,
                _ => 0,
            };
            if shift != 0 && let Some(t) = out[i].start_ms {
                let t = t + shift;
                if out[i - 1].start_ms.is_none_or(|p| t > p) && out[i].end_ms.is_none_or(|e| t < e) {
                    out[i].start_ms = Some(t);
                    out[i - 1].end_ms = Some(t);
                }
            }
        }
    }
    (out, inside, warnings)
}

/// Abschnitt zum Zeitpunkt `t`: nach der Uhr weiter, aber nie über ein offenes Ende hinaus. Von einer Abweichung zurück
/// zum Hauptprogramm genügt die geplante Zeit nicht — überzieht der Hauptkanal, liefe sonst das rechtelose Bild: dort muss er das
/// neue Event wirklich erreicht haben.
pub fn at(timeline: &[Segment], t: i64) -> Option<&Segment> {
    let mut cur = timeline.first()?;
    for next in &timeline[1..] {
        match (cur.end_ms, next.start_ms) {
            (Some(_), Some(s)) if s <= t && !(!cur.is_main() && next.is_main() && !next.confirmed && next.key != cur.key) => cur = next,
            _ => break,
        }
    }
    // Ende des bekannten Ablaufs überschritten: Stand unbekannt.
    (cur.end_ms.is_none_or(|e| t < e) || !std::ptr::eq(cur, timeline.last()?)).then_some(cur)
}

/// Ablauf dieses Kanals für einen Parallelkanal (Parameter `parallelFeed`). `current` ist, was wirklich auf Sendung ist — auch wenn
/// schon das nächste Event gecued wartet.
pub fn feed(state: &AutomationState, program: &str, now_ms: i64) -> Main {
    let items = state.playlist.items();
    let held = !state.playlist.on_air() && state.held_cue.is_some();
    let shown = if held { state.last_live_item_id.as_ref().and_then(|id| state.playlist.index_of(id)) } else { state.playlist.current_index() };
    let on_air = state.playlist.on_air() || held;
    // Vor der Sendung: der Ablauf ist schon da (Zuordnungen vorbereiten, Fehlendes melden), Zeiten gibt es ab dem ersten festen Beginn.
    let cur = shown.unwrap_or(0);
    let from = if on_air { cur.saturating_sub(40) } else { cur };
    let first = if on_air { cur } else { (cur..items.len()).find(|i| items.get(*i).and_then(|id| state.metadata.get(id)).is_some_and(|m| m.start_type == StartType::Fixtime)).unwrap_or(items.len()) };
    let anchor = items.get(first).filter(|_| !on_air).and_then(|id| state.metadata.get(id)).and_then(crate::fixtime_target_utc_ms);
    let base = if let Some(a) = anchor { a } else if state.cut_utc_ms != 0 { state.cut_utc_ms } else { state.onair_since.map_or(now_ms, |s| now_ms - s.elapsed().as_millis() as i64) };
    let meta = |i: usize| items.get(i).and_then(|id| state.metadata.get(id));
    let inputs: Vec<crate::schedule::PlanInput> = (first..items.len())
        .take(300)
        .filter_map(|i| {
            meta(i).map(|m| crate::schedule::PlanInput {
                id: items[i].clone(),
                duration_ms: m.duration_ms,
                anchor_utc_ms: if m.start_type == StartType::Fixtime { crate::fixtime_target_utc_ms(m) } else { None },
                manual: m.start_type == StartType::Manual,
            })
        })
        .collect();
    let starts: BTreeMap<String, Option<i64>> = crate::schedule::plan(&inputs, base).into_iter().map(|e| (e.id, e.start_ms)).collect();
    // Bereits Gelaufenes rückwärts gerechnet (Ende = Beginn des nächsten).
    let mut past = base;
    let mut starts = starts;
    for i in (from..cur).rev().filter(|_| on_air) {
        let Some(d) = meta(i).map(|m| m.duration_ms).filter(|d| *d > 0) else { break };
        past -= d as i64;
        starts.insert(items[i].clone(), Some(past));
    }
    let events = (from..(cur + 300).min(items.len()))
        .filter_map(|i| {
            let m = meta(i)?;
            let (media, live) = match &m.media {
                ItemMedia::File { path } | ItemMedia::Image { path } => (path.clone(), false),
                ItemMedia::Live { sender_id } => (state.sources.iter().find(|s| &s.sender_id == sender_id).map_or(sender_id.clone(), |s| s.label.clone()), true),
                ItemMedia::LiveSelect { selector } => (selector.required.join(" "), true),
                _ => (String::new(), false),
            };
            let link = m.media_ref.foreign.as_ref();
            let of = |k: &str| link.and_then(|l| l.get(k)).and_then(Value::as_str).filter(|s| !s.is_empty()).map(str::to_string);
            Some(MainEvent {
                key: of("key").unwrap_or_else(|| items[i].clone()),
                title: m.label.clone(),
                media: of("name").filter(|_| !live).unwrap_or(media),
                live,
                start_ms: if i == cur && on_air { Some(base) } else { starts.get(&items[i]).copied().flatten() },
                duration_ms: m.duration_ms as i64,
                hold: m.duration_ms == 0 || m.media_ref.end_type == "manual" || (i == cur && (held || state.playlist.mode() == crate::Mode::Hold)) || meta(i + 1).is_some_and(|n| n.start_type == StartType::Manual),
                mark_start: matches!(m.media_ref.parallel_mark.as_str(), "start" | "both"),
                mark_stop: matches!(m.media_ref.parallel_mark.as_str(), "stop" | "both"),
            })
        })
        .collect::<Vec<_>>();
    let current = events.get(cur - from).filter(|_| on_air).map(|e| e.key.clone()).unwrap_or_default();
    Main { on_air, unsure: false, delay_ms: state.mixer_delay_ms, mixer: state.mixer_node_id.clone().unwrap_or_default(), program: program.to_string(), sound: state.audio_mixer_node_id.clone().unwrap_or_default(), current, events }
}

impl AutomationStore {
    pub fn parallel_feed(&self, state: &AutomationState) -> Main {
        let mut m = feed(state, &self.program_sender.lock().expect("lock poisoned"), chrono::Utc::now().timestamp_millis());
        m.unsure = !m.on_air && !self.program_idle.load(std::sync::atomic::Ordering::SeqCst);
        m
    }
}

/// Außerhalb der Sendung feststellen, ob vom eigenen Player noch etwas auf dem Programm steht.
fn check_idle(store: &AutomationStore) {
    use std::sync::atomic::Ordering::SeqCst;
    if store.program_idle.load(SeqCst) || !store.persistence.settled() {
        return;
    }
    let state = store.state.lock().expect("lock poisoned");
    if state.parallel.config.enabled || state.playlist.on_air() || state.held_cue.is_some() || state.active_cart.is_some() {
        return;
    }
    let idle = if state.target_mixer_label.trim().is_empty() {
        true
    } else if store.last_switch.lock().expect("lock poisoned").is_some_and(|t| t.elapsed() < Duration::from_secs(5)) {
        false
    } else {
        let Some(m) = state.mixer_node_id.clone() else { return };
        // Ohne Antwort des Mischers bleibt es unklar.
        if store.proxy_client(m).get_param("crosspoint.programInput").is_err() {
            return;
        }
        let node = match crate::channel_on_program(store, &state) {
            Some(Channel::A) => state.player_a_node_id.clone(),
            Some(Channel::B) => state.player_b_node_id.clone(),
            None => None,
        };
        node.is_none_or(|n| store.proxy_client(n).get_param("currentLabel").is_ok_and(|l| l.as_str() == Some("")))
    };
    if idle {
        store.program_idle.store(true, SeqCst);
    }
}

pub async fn idle_loop(store: Arc<AutomationStore>) {
    let mut interval = tokio::time::interval(Duration::from_secs(1));
    interval.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Delay);
    loop {
        interval.tick().await;
        let s = store.clone();
        let _ = tokio::task::spawn_blocking(move || check_idle(&s)).await;
    }
}

/// Kurzkennung eines Ablaufs: ändert sie sich, lohnt das Holen des ganzen.
pub fn revision(m: &Main) -> String {
    use std::hash::{Hash, Hasher};
    let mut h = std::collections::hash_map::DefaultHasher::new();
    serde_json::to_string(m).unwrap_or_default().hash(&mut h);
    format!("{:016x}", h.finish())
}

fn media_check<'a>(state: &'a AutomationState) -> impl Fn(&str) -> Option<String> + 'a {
    move |spec| {
        let (kind, v) = spec.split_once(':')?;
        match kind {
            "file" | "image" if !state.media_library.is_empty() && !state.media_library.iter().any(|f| f == v) => Some(format!("Datei {v} fehlt am Player")),
            "live" => match live_source(state, v) {
                Some((_, true)) => None,
                Some(_) => Some(format!("Quelle {v} ist offline")),
                None if state.sources.is_empty() && state.available_sources.is_empty() => None,
                None => Some(format!("Quelle {v} nicht gefunden")),
            },
            _ => None,
        }
    }
}

fn media_of(state: &AutomationState, spec: &str) -> Option<ItemMedia> {
    let spec = if spec == MAIN { state.parallel.config.main_source.as_str() } else { spec };
    if let Some(name) = spec.strip_prefix("live:")
        && let Some((sender_id, _)) = live_source(state, name)
    {
        return Some(ItemMedia::Live { sender_id });
    }
    crate::idle_media(spec, &[])
}

/// Live-Quelle zu einem Namen, wie ihn die Auswahlliste zeigt („Node · Sender“), oder zur Sender-ID; dazu, ob sie erreichbar ist.
fn live_source(state: &AutomationState, name: &str) -> Option<(String, bool)> {
    let list = crate::selectable_live_sources(state);
    let hit = |s: &&Value| s["senderId"].as_str() == Some(name) || crate::source_name(s).eq_ignore_ascii_case(name.trim());
    let found = list.iter().filter(hit).max_by_key(|s| s["online"].as_bool() != Some(false))?;
    Some((found["senderId"].as_str()?.to_string(), found["online"].as_bool() != Some(false)))
}

/// Tonsender einer Quelle ohne Bild; Abhörausgänge zählen nicht.
fn is_sound(s: &omp_resolver::Source) -> bool {
    s.visible && s.media_type == Some(omp_resolver::MediaType::Audio) && !s.label.ends_with("Monitor")
}

fn sound_name(s: &omp_resolver::Source) -> String {
    if s.node_label.is_empty() || s.label.starts_with(&s.node_label) { s.label.clone() } else { format!("{} · {}", s.node_label, s.label) }
}

/// Sender-ID des Programmtons des Hauptkanals; leer = der Ton des Programmsignals selbst.
fn main_sound(state: &AutomationState) -> String {
    let c = &state.parallel.config;
    let pick = |f: &dyn Fn(&omp_resolver::Source) -> bool| state.sources.iter().filter(|s| is_sound(s) && f(s)).max_by_key(|s| s.online).map(|s| s.sender_id.clone());
    match c.main_sound.strip_prefix("live:") {
        Some(name) => pick(&|s| s.sender_id == name || sound_name(s).eq_ignore_ascii_case(name.trim())),
        None => state.parallel_live.main.as_ref().map(|m| m.sound.clone()).filter(|n| !n.is_empty()).and_then(|n| pick(&|s| s.node_id == n)),
    }
    .unwrap_or_default()
}

/// Warum das Hauptprogramm hier stumm wäre. Besonders mit einer Fremdliste: dort gibt es keine Automation, die ihren Tonmischer nennt.
fn sound_problem(state: &AutomationState) -> Option<String> {
    let c = &state.parallel.config;
    let sound = main_sound(state);
    if !sound.is_empty() {
        return state.sources.iter().any(|s| s.sender_id == sound && !s.online).then(|| "Tonquelle offline".into());
    }
    if let Some(name) = c.main_sound.strip_prefix("live:") {
        return Some(format!("„{name}\u{201c} nicht gefunden"));
    }
    let id = live_source(state, c.main_source.strip_prefix("live:")?)?.0;
    let video = state.sources.iter().find(|s| s.sender_id == id)?;
    let own = state.sources.iter().any(|s| is_sound(s) && s.node_id == video.node_id);
    (!own).then(|| "das Programmsignal bringt keinen Ton mit — Tonquelle wählen".into())
}

/// Was geladen würde: gleicher Schlüssel = derselbe Inhalt an derselben Stelle.
pub fn load_key(meta: &ItemMeta) -> String {
    format!("{:?}|{}|{}", meta.media, meta.media_ref.som_ms.unwrap_or(0), meta.media_ref.audio_sender)
}

/// Inhalt zu einer Kurzform, das Hauptprogramm mit seinem Ton.
fn item_of(state: &AutomationState, spec: &str, label: String, duration_ms: u64) -> Option<ItemMeta> {
    let mut meta = plain_item(label, media_of(state, spec)?, duration_ms);
    if spec == MAIN {
        meta.media_ref.audio_sender = main_sound(state);
    }
    Some(meta)
}

/// Sender hinter einer Live-Quelle bzw. dem Hauptprogramm (Bild und Ton); leer = keine Live-Quelle oder gerade nicht bekannt.
fn sender_of(state: &AutomationState, spec: &str) -> String {
    let name = if spec == MAIN { state.parallel.config.main_source.as_str() } else { spec };
    let id = name.strip_prefix("live:").and_then(|n| live_source(state, n)).map(|(id, _)| id).unwrap_or_default();
    match main_sound(state) {
        s if spec == MAIN && !id.is_empty() && !s.is_empty() => format!("{id}|{s}"),
        _ => id,
    }
}

fn valid_spec(s: &str, words: &[&str]) -> bool {
    s.is_empty() || words.contains(&s) || s.split_once(':').is_some_and(|(k, v)| matches!(k, "live" | "file" | "image") && !v.trim().is_empty())
}

pub fn set_config(state: &mut AutomationState, text: &str) -> Result<(), String> {
    let c: Config = serde_json::from_str(text).map_err(|e| format!("Einstellungen ungültig: {e}"))?;
    let all = [MAIN, "notice", "evergreen"];
    if c.enabled {
        if !c.main.split_once(':').is_some_and(|(k, v)| matches!(k, "node" | "list") && !v.trim().is_empty()) {
            return Err("Hauptkanal wählen (Automation oder Fremdliste)".into());
        }
        if !c.main_source.starts_with("live:") || c.main_source.len() < 6 {
            return Err("Programmsignal des Hauptkanals wählen".into());
        }
        if c.notice.is_empty() && c.evergreen.is_empty() {
            return Err("Hinweistafel oder Evergreen angeben — ohne Notersatz bliebe bei fehlendem Ersatz nur Schwarz".into());
        }
    }
    if !c.main_sound.is_empty() && !c.main_sound.starts_with("live:") {
        return Err("Programmton des Hauptkanals: Quelle wählen oder leer lassen".into());
    }
    for (name, v) in [("Hinweistafel", &c.notice), ("Evergreen", &c.evergreen)] {
        if !valid_spec(v, &[]) {
            return Err(format!("{name}: live:…, file:… oder image:… erwartet"));
        }
    }
    if !valid_spec(&c.default_replacement, &["notice", "evergreen"]) || c.rules.iter().any(|r| r.replacement.is_empty() || !valid_spec(&r.replacement, &all)) {
        return Err("Ersatz: live:…, file:…, image:…, notice, evergreen oder (in Regeln) main erwartet".into());
    }
    if !c.clip_template.is_empty() && !c.clip_template.contains("{name}") {
        return Err("Dateimuster der Ersatzfassung braucht {name}".into());
    }
    if !(0..=60_000).contains(&c.main_delay_ms) || !(0..=5_000).contains(&c.guard_ms) || !(1..=1440).contains(&c.warn_min) || !matches!(c.fallback.as_str(), "notice" | "evergreen") {
        return Err("Wert außerhalb des Bereichs (Laufzeit 0–60 s, Sicherheitsabstand 0–5 s, Vorwarnung 1–1440 min)".into());
    }
    if c.enabled && !state.parallel.config.enabled && state.playlist.on_air() {
        return Err("hier läuft eine eigene Playlist — zuerst stoppen".into());
    }
    if c.main != state.parallel.config.main {
        state.parallel.inside.clear();
        state.parallel_live = Live::default();
    }
    state.parallel.config = c;
    Ok(())
}

pub fn assign(state: &mut AutomationState, key: &str, text: &str) -> Result<(), String> {
    if key.is_empty() {
        return Err("Event fehlt".into());
    }
    let parts: Vec<Part> = serde_json::from_str(text).map_err(|e| format!("Zuordnung ungültig: {e}"))?;
    if parts.len() > 20 || parts.iter().any(|p| p.replacement.is_empty() || !valid_spec(&p.replacement, &[MAIN, "notice", "evergreen"])) {
        return Err("Ersatz: live:…, file:…, image:…, notice, evergreen oder main erwartet".into());
    }
    if parts.iter().any(|p| p.from_ms.is_some_and(|f| f < 0) || matches!((p.from_ms.unwrap_or(0), p.to_ms), (f, Some(t)) if t <= f)) {
        return Err("Abschnitt: „bis“ muss nach „von“ liegen".into());
    }
    let mut sorted: Vec<(i64, i64)> = parts.iter().map(|p| (p.from_ms.unwrap_or(0), p.to_ms.unwrap_or(i64::MAX))).collect();
    sorted.sort_unstable();
    if sorted.windows(2).any(|w| w[1].0 < w[0].1) {
        return Err("Abschnitte überschneiden sich".into());
    }
    if parts.is_empty() {
        state.parallel.assignments.remove(key);
    } else {
        state.parallel.assignments.insert(key.to_string(), parts);
    }
    Ok(())
}

pub fn set_override(state: &mut AutomationState, to: &str, until_event: bool) -> Result<(), String> {
    if !matches!(to, "" | "auto") && !valid_spec(to, &[MAIN, "notice", "evergreen"]) {
        return Err("Handbetrieb: auto, main, notice, evergreen oder ein Medium".into());
    }
    let to = if to == "auto" { "" } else { to };
    state.parallel_live.hand_at = None;
    state.parallel.override_to = to.to_string();
    state.parallel.override_key = if until_event && !to.is_empty() { state.parallel_live.main.as_ref().map(|m| m.current.clone()).unwrap_or_default() } else { String::new() };
    Ok(())
}

/// Stand für die Oberfläche (Parameter `parallel`).
pub fn status(state: &AutomationState) -> Value {
    let l = &state.parallel_live;
    json!({
        "saved": state.parallel,
        "running": state.parallel.config.enabled,
        "guardMs": guard_of(&state.parallel.config),
        "delayMs": state.parallel.config.main_delay_ms + l.main.as_ref().map_or(0, |m| m.delay_ms),
        "onOutput": l.current.as_ref().map(|c| json!({"spec": c.spec, "title": c.title, "sinceMs": c.since_ms, "fallback": c.fallback})),
        "timeline": l.timeline.iter().take(200).collect::<Vec<_>>(),
        // Ganzer Ablauf des Hauptkanals (auch das Gelaufene, `past`), damit er sich wie eine Playlist lesen lässt.
        "events": l.main.as_ref().map(|m| {
            let at = m.events.iter().position(|e| e.key == m.current).unwrap_or(0);
            m.events.iter().enumerate().skip(at.saturating_sub(100)).take(300).map(|(i, e)| json!({"key": e.key, "title": e.title, "media": e.media, "live": e.live, "startMs": e.start_ms, "durationMs": e.duration_ms, "inside": state.parallel.inside.contains(&e.key), "past": i < at})).collect::<Vec<_>>()
        }),
        "currentKey": l.main.as_ref().map(|m| m.current.clone()),
        "mainOnAir": l.main.as_ref().map(|m| m.on_air),
        "mainAgeMs": l.main_at.map(|t| t.elapsed().as_millis() as u64),
        "warnings": l.warnings,
        "soundSources": state.sources.iter().filter(|s| is_sound(s)).map(sound_name).collect::<BTreeSet<_>>(),
        "note": l.note,
        "nowMs": chrono::Utc::now().timestamp_millis(),
    })
}

/// Ablauf des Hauptkanals holen (blockierend).
fn fetch_main(store: &AutomationStore, source: &str) -> Result<(), String> {
    match source.split_once(':') {
        Some(("node", label)) => {
            let id = MAIN_NODE.lock().unwrap_or_else(|e| e.into_inner()).clone().filter(|(l, _, at)| l == label && at.elapsed() < Duration::from_secs(10)).map(|x| x.1);
            let id = match id {
                Some(id) => id,
                None => {
                    let index = crate::remote::fetch_node_index(&store.orchestrator_url, &store.auth).map_err(|e| e.to_string())?;
                    let id = index.resolve(label).ok_or_else(|| format!("Hauptkanal „{label}\u{201c} nicht gefunden"))?;
                    *MAIN_NODE.lock().unwrap_or_else(|e| e.into_inner()) = Some((label.to_string(), id.clone(), Instant::now()));
                    id
                }
            };
            let client = store.proxy_client(id);
            let rev = client.get_param("parallelRevision").map_err(|e| e.to_string())?.as_str().unwrap_or("").to_string();
            let known = store.state.lock().expect("lock poisoned").parallel_live.main_rev.clone();
            let main = if rev != known || rev.is_empty() {
                let v = client.get_param("parallelFeed").map_err(|e| e.to_string())?;
                Some(serde_json::from_value::<Main>(v).map_err(|e| format!("Ablauf des Hauptkanals unlesbar: {e}"))?)
            } else {
                None
            };
            let mut st = store.state.lock().expect("lock poisoned");
            if let Some(m) = main {
                st.parallel_live.main_rev = revision(&m);
                if !take_feed(&mut st.parallel_live, m) {
                    st.parallel_live.main_rev.clear();
                    return Err("Hauptkanal: noch unklar, was dort auf Sendung ist".into());
                }
            }
            st.parallel_live.main_at = Some(Instant::now());
            Ok(())
        }
        Some(("list", adapter)) => {
            let m = crate::foreign::runtime::main_events(store, adapter).ok_or("noch keine Liste des Hauptkanals geladen")?;
            let mut st = store.state.lock().expect("lock poisoned");
            st.parallel_live.main = Some(m);
            st.parallel_live.main_at = Some(Instant::now());
            Ok(())
        }
        _ => Err("Hauptkanal nicht gewählt".into()),
    }
}

/// Neuen Ablauf übernehmen. Weiß der Hauptkanal gerade selbst nicht, was auf seinem Programm steht, gilt der letzte bekannte Ablauf
/// weiter — „keine Sendung“ gäbe sonst einen gesperrten Beitrag frei, der dort noch läuft. `false`: es gibt keinen früheren.
fn take_feed(live: &mut Live, m: Main) -> bool {
    live.main_unsure = m.unsure;
    if !m.unsure {
        live.main = Some(m);
    }
    live.main.is_some()
}

static MAIN_NODE: std::sync::Mutex<Option<(String, String, Instant)>> = std::sync::Mutex::new(None);

/// Vorlauf, mit dem ein Wechsel angestoßen wird (Laden + Schaltvorlauf).
const LEAD_MS: i64 = 1_700;
/// Vorlauf eines Handgriffs: so lange dauern Laden und Schaltvorlauf.
const HAND_LEAD_MS: i64 = 1_200;

/// Was soll jetzt laufen, und wann ist umzuschalten? Rein bis auf den Zustand.
struct Decision {
    seg: Segment,
    at_ms: i64,
    /// Der Hauptkanal ist hier maßgeblich unbekannt.
    note: String,
}

/// Bei einer Fremdliste lässt sich der Schnitt am Hauptmischer nicht bestätigen: allein der Abstand schützt, wenn der Hauptkanal
/// seiner Liste hinterherläuft (gemessen 2026-12-25: bei 0,5 s Verzug mit 200 ms noch 0,16 s gesperrter Beitrag).
const LIST_GUARD_MS: i64 = 1_000;

fn guard_of(c: &Config) -> i64 {
    if c.main.starts_with("list:") { c.guard_ms.max(LIST_GUARD_MS) } else { c.guard_ms }
}

/// Einstellungen mit der Laufzeit des Hauptmischers: sein Ausgang zeigt einen Beitrag um so viel später, als er dort geschaltet wurde.
/// Alles Weitere bis hierher zählt nicht — geschaltet wird nach dem Zeitstempel, den das Bild am Ausgang des Hauptkanals bekam und
/// den Player und Mischer unverändert weitergeben.
fn timed(state: &AutomationState, main: &Main) -> Saved {
    let mut s = state.parallel.clone();
    s.config.main_delay_ms += main.delay_ms;
    s.config.guard_ms = guard_of(&s.config);
    s
}

fn decide(state: &mut AutomationState, now: i64) -> Decision {
    let (timeline, inside, mut warnings, on_air) = match &state.parallel_live.main {
        Some(m) if m.on_air => {
            let check = media_check(state);
            let (t, i, w) = build(m, &timed(state, m), now, &check);
            (t, i, w, true)
        }
        // Noch nicht auf Sendung: der Ablauf zeigt schon, was fehlt.
        Some(m) => {
            let (t, i, w) = build(m, &timed(state, m), now, &media_check(state));
            (t, i, w, false)
        }
        None => (Vec::new(), state.parallel.inside.clone(), Vec::new(), true),
    };
    let known = state.parallel_live.main.is_some();
    let fb = fallback(&state.parallel.config, &media_check(state));
    let single = |spec: String, title: &str, problem: Option<String>| Segment { key: String::new(), title: title.into(), start_ms: None, end_ms: None, spec, base_ms: None, blocked: problem.is_some(), problem, missing: None, confirmed: true };
    let mut note = String::new();
    // Handbetrieb.
    let mut to = state.parallel.override_to.clone();
    if !to.is_empty() && !state.parallel.override_key.is_empty() && state.parallel_live.main.as_ref().is_some_and(|m| m.current != state.parallel.override_key) {
        to.clear();
        state.parallel.override_to.clear();
        state.parallel.override_key.clear();
    }
    let decision = if !to.is_empty() {
        let spec = expand(&to, &state.parallel.config);
        let bad = if spec.is_empty() { Some("nicht eingestellt".to_string()) } else if spec == MAIN { None } else { media_check(state)(&spec) };
        note = "Handbetrieb".into();
        let seg = match bad {
            None => single(spec, "Handbetrieb", None),
            Some(p) => single(fb, "Handbetrieb", Some(p)),
        };
        // Läuft gerade erlaubtes Hauptprogramm, bleibt es hörbar und sichtbar, bis der Ersatz geladen ist; sonst sofort weg.
        let on_main = state.parallel_live.current.as_ref().is_none_or(|c| c.spec == MAIN);
        let allowed = |t: i64| !on_air || at(&timeline, t).is_some_and(Segment::is_main);
        if known && on_main && !seg.is_main() && !state.parallel_live.main_unsure && allowed(now) && allowed(now + HAND_LEAD_MS) {
            state.parallel_live.hand_at.get_or_insert(now + HAND_LEAD_MS);
        }
        let at_ms = state.parallel_live.hand_at.filter(|_| on_main && allowed(now)).map_or(now, |t| t.max(now));
        Decision { seg, at_ms, note }
    } else if !known {
        // Ohne Ablauf ist nicht bekannt, ob der Hauptkanal gesendet werden darf.
        Decision { seg: single(fb, "Ablauf des Hauptkanals unbekannt", Some("Ablauf des Hauptkanals unbekannt".into())), at_ms: now, note: "Ablauf des Hauptkanals unbekannt".into() }
    } else if !on_air {
        Decision { seg: single(MAIN.into(), "Hauptkanal (keine Sendung)", None), at_ms: now, note }
    } else {
        // Läuft schon das Richtige, zählt der nächste Wechsel innerhalb des Vorlaufs.
        let here = at(&timeline, now);
        let soon = at(&timeline, now + LEAD_MS);
        let running = state.parallel_live.current.as_ref().map(|c| c.identity.clone());
        match (here, soon) {
            (Some(h), _) if running.as_deref() != Some(h.identity().as_str()) && soon.is_none_or(|s| running.as_deref() != Some(s.identity().as_str())) => Decision { at_ms: h.start_ms.unwrap_or(now).max(now), seg: h.clone(), note },
            (_, Some(s)) => Decision { seg: s.clone(), at_ms: s.start_ms.unwrap_or(now).max(now), note },
            (Some(h), None) => Decision { seg: h.clone(), at_ms: now, note },
            (None, None) => {
                let mut seg = single(fb, "Ablauf des Hauptkanals zu Ende", Some("Ablauf des Hauptkanals zu Ende — Fortsetzung unbekannt".into()));
                // Der Beginn ist das Ende des Bekannten: dort hält die Schranke das Hauptprogramm an, auch solange noch gewartet wird.
                seg.start_ms = timeline.last().and_then(|s| s.end_ms);
                let at_ms = seg.start_ms.filter(|_| running.as_deref() == Some(MAIN)).map_or(now, |e| (e + END_GRACE_MS).max(now));
                Decision { seg, at_ms, note: "Ablauf des Hauptkanals zu Ende".into() }
            }
        }
    };
    for s in &timeline {
        if let Some(p) = &s.problem {
            warnings.push(format!("„{}\u{201c}: {p}", s.title));
        }
    }
    if let Some(p) = media_check(state)(&state.parallel.config.main_source) {
        warnings.push(format!("Programmsignal des Hauptkanals: {p}"));
    } else if let Some(p) = sound_problem(state) {
        warnings.push(format!("Programmton des Hauptkanals: {p}"));
    }
    state.parallel.inside = inside;
    state.parallel_live.timeline = timeline;
    state.parallel_live.warnings = warnings;
    decision
}

/// Muss die Tafel (oder ein anderer Notersatz) jetzt neu beginnen? Liefert das Ende des laufenden Durchgangs.
fn loop_end(c: &OnOutput, seg: &Segment, now: i64) -> Option<i64> {
    let looped = seg.identity() == c.identity && c.spec.starts_with("file:") && (c.fallback || seg.blocked);
    c.clip_end_ms.filter(|e| looped && *e != i64::MAX && now >= e - LEAD_MS)
}

/// Ein Takt des Reglers (blockierend).
fn tick(store: &AutomationStore) {
    let now = chrono::Utc::now().timestamp_millis();
    let mut state = store.state.lock().expect("lock poisoned");
    if !state.parallel.config.enabled {
        if !state.parallel_live.released && state.mixer_node_id.is_some() {
            let players = [state.player_a_node_id.clone(), state.player_b_node_id.clone()];
            if let Some(m) = state.mixer_node_id.clone() {
                let _ = store.proxy_client(m).invoke("crosspoint.holdProgram", json!({"until": 0, "guard": false}));
            }
            for p in players.iter().flatten() {
                limit_sound(store, &mut state, p, 0, Some(0));
            }
            state.parallel_live.sound.clear();
            state.parallel_live.released = true;
        }
        state.parallel_live.current = None;
        state.parallel_live.since = None;
        return;
    }
    state.parallel_live.released = false;
    // Ziele noch nicht aufgelöst: nichts zu schalten.
    if state.mixer_node_id.is_none() || (state.player_a_node_id.is_none() && state.player_b_node_id.is_none()) {
        state.parallel_live.note = "Player oder Mischer noch nicht verbunden".into();
        return;
    }
    // Nach dem Start kurz auf den Ablauf des Hauptkanals warten: auf dem Ausgang steht noch das Richtige von vorher.
    let since = *state.parallel_live.since.get_or_insert_with(Instant::now);
    if state.parallel_live.main.is_none() && state.parallel_live.current.is_none() && since.elapsed() < Duration::from_secs(8) {
        state.parallel_live.note = "Ablauf des Hauptkanals wird geholt".into();
        return;
    }
    // Nach einem Stillstand (Prozess angehalten, Rechner überlastet) nicht nach dem alten Ablauf schalten.
    if state.parallel_live.ticked.replace(Instant::now()).is_some_and(|t| t.elapsed() > Duration::from_secs(2)) {
        state.parallel_live.resumed = Some(Instant::now());
    }
    if let Some(t) = state.parallel_live.resumed {
        if state.parallel_live.main_at.is_none_or(|m| m < t) && t.elapsed() < Duration::from_secs(3) {
            return;
        }
        state.parallel_live.resumed = None;
    }
    if state.parallel_live.current.is_none() {
        adopt(store, &mut state, now);
    }
    let mut d = decide(&mut state, now);
    if let Some(e) = state.parallel_live.fetch_error.clone() {
        let old = state.parallel_live.main_at.map(|t| t.elapsed().as_secs());
        d.note = match old {
            Some(s) => format!("Hauptkanal seit {s} s nicht erreichbar ({e}) — weiter nach dem letzten bekannten Ablauf"),
            None => e.clone(),
        };
        if old.is_none_or(|s| s >= 5) {
            crate::report_throttled(store, format!("Parallelkanal: {e}"));
        }
    }
    if state.parallel_live.main_unsure && d.note.is_empty() {
        d.note = "Hauptkanal neu gestartet oder Liste ausgetauscht — weiter nach dem letzten bekannten Ablauf".into();
    }
    state.parallel_live.note = d.note.clone();
    warn_ahead(store, &mut state, now);

    // Weg vom Hauptprogramm mindestens zwei Bilder früher, damit kein Rundungsfehler eines seiner Bilder durchlässt.
    let by_hand = !state.parallel.override_to.is_empty();
    let on_main = state.parallel_live.current.as_ref().is_none_or(|c| c.spec == MAIN);
    if on_main && !d.seg.is_main() && !by_hand && d.at_ms > now {
        d.at_ms = (d.at_ms - away_ms(&d.seg, &state.parallel.config)).max(now);
    }
    if on_main {
        keep_lease(store, &mut state, &d, now);
    } else {
        keep_open(store, &mut state);
    }
    close_standby(store, &mut state);
    let lost = player_lost(store, &mut state);

    // Beginn liegt noch weiter voraus als der Vorlauf: abwarten.
    if d.at_ms > now + LEAD_MS + 500 && state.parallel_live.current.is_some() {
        return;
    }
    let identity = d.seg.identity();
    let mut ended = false;
    // Hinweistafel, Evergreen und Notersatz laufen in Schleife: rechtzeitig vor dem Ende auf den anderen Kanal, nahtlos.
    if let Some(c) = &state.parallel_live.current
        && let Some(end) = loop_end(c, &d.seg, now)
    {
        ended = true;
        d.seg.spec = c.spec.clone();
        d.seg.base_ms = None;
        if c.fallback && d.seg.problem.is_none() {
            d.seg.problem = Some("Notersatz läuft weiter".into());
        }
        d.at_ms = (end - 60).max(now);
    }
    // Ersatzdatei vorzeitig zu Ende: Notersatz statt stehendem oder schwarzem Bild.
    if let Some(c) = &state.parallel_live.current
        && c.clip_end_ms.is_some_and(|e| e != i64::MAX && now >= e - 200)
        && identity == c.identity
        && !ended
    {
        // Meist endet die Fassung mit dem Event und der Hauptkanal schaltet gerade: ihr letztes Bild so lange stehen lassen.
        let end = c.clip_end_ms.unwrap_or(now);
        if !state.parallel_live.clip_held {
            state.parallel_live.clip_held = true;
            limit_picture(store, &state, crate::tai_of_utc_ms(end - 60));
        }
        if now < end + CLIP_GRACE_MS {
            drop(state);
            return;
        }
        ended = true;
        d.seg.spec = fallback(&state.parallel.config, &media_check(&state));
        d.seg.problem = Some("Ersatzfassung ist kürzer als das Event".into());
        d.at_ms = now;
    }
    let node = match state.live_channel {
        Channel::A => state.player_a_node_id.clone(),
        Channel::B => state.player_b_node_id.clone(),
    };
    let same = !ended && state.parallel_live.current.as_ref().is_some_and(|c| c.identity == identity && (c.player_node == node || node.is_none()) && c.mixer_node == state.mixer_node_id) && !lost;
    // Die Quelle wurde neu gestartet und hat eine neue Sender-ID: neu aufschalten, sonst bliebe der Ausgang schwarz.
    let sender = sender_of(&state, &d.seg.spec);
    let same = same && (sender.is_empty() || state.parallel_live.current.as_ref().is_some_and(|c| c.sender == sender || c.fallback));
    if same {
        // Titel nachziehen, wenn die Ausgabe über Eventgrenzen durchläuft.
        if let Some(c) = state.parallel_live.current.as_mut() {
            c.title = d.seg.title.clone();
        }
        let next = to_prepare(&state, now);
        drop(state);
        prepare(store, next);
        watch_clip(store);
        return;
    }
    if state.parallel_live.retry_at.is_some_and(|t| Instant::now() < t) {
        return;
    }
    let from_main = on_main;
    // Zurück zum Hauptprogramm erst, wenn der Hauptmischer wirklich geschaltet hat — nicht schon, wenn er es vorhat.
    if d.seg.is_main() && !by_hand && state.parallel_live.current.as_ref().is_none_or(|c| c.spec != MAIN) {
        state.parallel_live.waiting.get_or_insert_with(Instant::now);
        if let Some(next) = to_prepare(&state, now) {
            drop(state);
            prepare(store, Some(next));
            return; // Rest im nächsten Takt (40 ms)
        }
        if let Some(end) = state.parallel_live.current.as_ref().and_then(|c| c.clip_end_ms).filter(|e| *e != i64::MAX && now >= e - 200)
            && !state.parallel_live.clip_held
        {
            state.parallel_live.clip_held = true;
            limit_picture(store, &state, crate::tai_of_utc_ms(end - 60));
        }
        // Ist der Hauptkanal schon in diesem Event (Rückkehr mitten im Event) oder gibt es dort keinen Mischer, steht der Zeitpunkt vorher fest.
        let settled = state.parallel_live.main.as_ref().is_some_and(|m| m.mixer.is_empty() || (!d.seg.key.is_empty() && m.current == d.seg.key));
        if now < d.at_ms - if settled { RETURN_LEAD_MS } else { 0 } || !main_switched(store, state.parallel_live.main.as_ref()) {
            if state.parallel_live.waiting.is_some_and(|t| t.elapsed() > Duration::from_secs(5)) {
                state.parallel_live.note = "Hauptmischer zeigt noch nicht das erwartete Programm — Ersatz bleibt auf Sendung".into();
                crate::report_throttled(store, "Parallelkanal: Hauptmischer zeigt nicht das Programm seiner Automation — Ersatz bleibt auf Sendung (Rückkehr von Hand möglich)".into());
            }
            return;
        }
        d.at_ms = d.at_ms.max(chrono::Utc::now().timestamp_millis() + RETURN_MIN_MS);
    }
    state.parallel_live.waiting = None;
    // Mehrfach gescheitert: Notersatz.
    if state.parallel_live.failures >= 2 && !d.seg.is_main() && d.seg.problem.is_none() {
        d.seg.spec = fallback(&state.parallel.config, &media_check(&state));
        d.seg.problem = Some("Ersatz lässt sich nicht laden".into());
    }
    // Der Standby-Kanal ist noch auf Sendung (eben geschaltet): nicht laden, die Schranken halten solange.
    if crate::still_on_air(store) {
        return;
    }
    let switched = switch(store, &mut state, &d, now);
    state.parallel_live.prepared = None;
    eprintln!(
        "omp-playout-automation: Parallelkanal: {} auf Kanal {:?} ab {} ms (angestoßen {now}, fertig {}), geschaltet zu {} ms{}",
        d.seg.spec,
        state.live_channel,
        d.at_ms,
        chrono::Utc::now().timestamp_millis(),
        crate::tai_ns_to_utc_ms(state.cut_tai_ns).unwrap_or(0),
        switched.as_ref().err().map(|e| format!(" — gescheitert: {e}")).unwrap_or_default()
    );
    match switched {
        Ok(()) => {
            state.parallel_live.clip_held = false;
            state.parallel_live.silent = None;
            state.parallel_live.lease = None;
            state.parallel_live.failures = 0;
            state.parallel_live.retry_at = None;
            let clip = d.seg.spec.starts_with("file:");
            state.parallel_live.current = Some(OnOutput {
                // Bei Notersatz bleibt die Kennung des Abschnitts: er wird nicht im Takt neu versucht.
                identity,
                spec: d.seg.spec.clone(),
                title: d.seg.title.clone(),
                sender: sender_of(&state, &d.seg.spec),
                since_ms: d.at_ms,
                player_node: match state.live_channel {
                    Channel::A => state.player_a_node_id.clone(),
                    Channel::B => state.player_b_node_id.clone(),
                },
                mixer_node: state.mixer_node_id.clone(),
                clip_end_ms: clip.then_some(i64::MAX),
                fallback: d.seg.problem.is_some(),
            });
            if let Some(p) = &d.seg.problem {
                crate::report_throttled(store, format!("Parallelkanal: Notersatz auf Sendung — „{}\u{201c}: {p}", d.seg.title));
            }
        }
        Err(e) => {
            // Ein Player, der gerade neu startet, sagt nichts über den Ersatz.
            let there = crate::standby_target(&state).is_ok_and(|(n, _)| store.proxy_client(n).get_param("mediaType").is_ok());
            state.parallel_live.failures += u32::from(there);
            state.parallel_live.retry_at = Some(Instant::now() + Duration::from_millis(500));
            crate::report_throttled(store, format!("Parallelkanal: Umschaltung auf „{}\u{201c} gescheitert: {e}", d.seg.title));
            // Letzte Sicherung: das Hauptprogramm darf hier nicht stehen bleiben.
            if !d.seg.is_main() && from_main && now >= d.at_ms && let Some(m) = state.mixer_node_id.clone() {
                let _ = store.proxy_client(m).invoke("crosspoint.take", json!({"senderId": ""}));
            }
        }
    }
}

fn plain_item(label: String, media: ItemMedia, duration_ms: u64) -> ItemMeta {
    ItemMeta {
        label,
        media,
        duration_ms,
        start_type: StartType::default(),
        fixtime_hms: None,
        start_at_utc_ms: None,
        transition: Transition::Cut,
        transition_rate_frames: None,
        children: Vec::new(),
        audio: None,
        media_ref: Default::default(),
    }
}

fn switch(store: &AutomationStore, state: &mut AutomationState, d: &Decision, now: i64) -> Result<(), String> {
    let mixer = state.mixer_node_id.clone().ok_or("Ziel-Mixer nicht aufgelöst")?;
    let label = if d.seg.is_main() { format!("Hauptprogramm · {}", d.seg.title) } else { d.seg.title.clone() };
    let duration = d.seg.end_ms.filter(|_| d.seg.spec.starts_with("file:")).map_or(0, |e| (e - d.at_ms).max(0) as u64);
    let mut meta = item_of(state, &d.seg.spec, label, duration).ok_or("Medium nicht auflösbar")?;
    meta.media_ref.tag = tag_of(state, &d.seg);
    // Position in der Ersatzdatei: so weit, wie das Haupt-Event beim Umschalten schon ist.
    let visible = d.at_ms.max(now + 300);
    let offset = d.seg.base_ms.map_or(0, |b| (visible - b).max(0) as u64);
    state.take_at_hint_ns = (d.at_ms > now + 20).then(|| crate::utc_ms_to_tai_ns(d.at_ms)).flatten();
    let taken = crate::take_on_targets(store, state, &mixer, &crate::with_offset(&meta, offset), Transition::Cut, None);
    state.take_at_hint_ns = None;
    state.live_channel = taken?;
    state.metadata.insert(ITEM.to_string(), meta);
    let since = Instant::now();
    state.onair_since = Some(since);
    state.asrun.cause = "parallel";
    store.schedule_children(state, ITEM, since);
    Ok(())
}

/// So viel früher weg vom Hauptprogramm (ms) und nach dem bestätigten Schnitt später zurück: zwei Bilder.
const MARGIN_MS: i64 = 80;
/// So viel vor dem Zeitpunkt wird die Rückkehr zum Hauptprogramm angestoßen, wenn der Hauptkanal schon richtig steht; sonst so
/// bald nach der Bestätigung.
const RETURN_LEAD_MS: i64 = 600;
const RETURN_MIN_MS: i64 = 120;
/// Länger als das bleibt das letzte Bild einer zu kurzen Ersatzfassung nicht stehen (dann Notersatz).
const CLIP_GRACE_MS: i64 = 500;
/// Ohne Lebenszeichen dieser Automation darf das Hauptprogramm höchstens so lange weiter zu sehen sein.
const LEASE_MS: i64 = 15_000;
/// So lange nach dem Schaltzeitpunkt hat der Schnitt den Ausgang sicher erreicht (größte Vorhaltezeit des Mischers und Reserve).
const CUT_DONE_MS: i64 = 1_500;
/// Nach dem Ende des bekannten Ablaufs steht das letzte erlaubte Bild so lange, bevor die Hinweistafel kommt: meist meldet der
/// Hauptkanal gleich „keine Sendung“ oder neue Events.
const END_GRACE_MS: i64 = 3_000;

/// Das Programm des eigenen Mischers bleibt ab diesem Ursprung (TAI ns) auf seinem letzten Bild stehen; 0 hebt auf.
fn limit_picture(store: &AutomationStore, state: &AutomationState, until: u64) {
    if let Some(m) = state.mixer_node_id.clone()
        && let Err(e) = store.proxy_client(m).invoke("crosspoint.holdProgram", json!({"until": until}))
    {
        eprintln!("omp-playout-automation: Schranke am Bildmischer nicht gesetzt: {e}");
    }
}

/// Fenster, in dem der Ton eines Players am Tonmischer hörbar ist; ohne `from` bleibt der bisherige Beginn.
fn limit_sound(store: &AutomationStore, state: &mut AutomationState, player: &str, until: u64, from: Option<u64>) {
    let Some(a) = state.audio_mixer_node_id.clone() else { return };
    let mut args = json!({"source": player, "until": until});
    if let Some(f) = from {
        args["from"] = json!(f);
    }
    match store.proxy_client(a.clone()).invoke("limitSource", args) {
        Ok(()) => {
            state.parallel_live.sound.insert((a, player.to_string()), (until, Instant::now()));
        }
        Err(e) => eprintln!("omp-playout-automation: Schranke am Tonmischer nicht gesetzt: {e}"),
    }
}

/// Wann steht dieses `until` schon am Tonmischer? `None` = nicht (mehr).
fn sound_age(state: &AutomationState, player: &str, until: u64) -> Option<Duration> {
    let key = (state.audio_mixer_node_id.clone()?, player.to_string());
    state.parallel_live.sound.get(&key).filter(|(u, _)| *u == until).map(|(_, t)| t.elapsed())
}

/// Beim Umschalten: der Zielkanal trägt den neuen Inhalt und wird genau ab dem Umschaltpunkt hörbar. Vorher liegt dort oft schon das
/// vorgeladene Hauptprogramm.
pub fn open_sound(store: &AutomationStore, state: &AutomationState, player: &str, from: u64) {
    if !state.parallel.config.enabled {
        return;
    }
    let Some(a) = state.audio_mixer_node_id.clone() else { return };
    // Bis zur ersten Schranke des neuen Inhalts (nächster Takt) höchstens wie üblich.
    let until = crate::tai_of_utc_ms(chrono::Utc::now().timestamp_millis() + LEASE_MS);
    if let Err(e) = store.proxy_client(a).invoke("limitSource", json!({"source": player, "until": until, "from": from.max(1)})) {
        eprintln!("omp-playout-automation: Ton des Zielkanals nicht freigegeben: {e}");
    }
}

/// Vor dem Verbinden neuer Tonkanäle: ein Player ohne bekannte Schranke beginnt gesperrt.
pub fn guard_new_players(store: &AutomationStore, players: &[String]) {
    let mut state = store.state.lock().expect("lock poisoned");
    if !state.parallel.config.enabled {
        return;
    }
    let Some(a) = state.audio_mixer_node_id.clone() else { return };
    for p in players {
        if !state.parallel_live.sound.contains_key(&(a.clone(), p.clone())) {
            limit_sound(store, &mut state, p, 1, None);
        }
    }
}

/// Solange das Hauptprogramm auf dem Ausgang ist, steht am Mischer immer eine Schranke: der Beginn der nächsten Abweichung, sonst
/// `LEASE_MS` voraus. Der Mischer hält sie selbst ein — auch wenn das Umschalten scheitert, zu spät kommt oder diese Automation
/// ausfällt, erscheint kein Bild und kein Ton über sie hinaus.
fn keep_lease(store: &AutomationStore, state: &mut AutomationState, d: &Decision, now: i64) {
    let open = state.parallel.override_to == MAIN;
    let next = if !d.seg.is_main() {
        // Der wahre Beginn, auch wenn er schon vorbei ist: bei einem ungeplanten Wechsel im Hauptkanal liegen dessen Bilder noch
        // in der Vorhaltezeit des eigenen Mischers und dürfen nicht mehr heraus.
        Some(d.seg.start_ms.map_or(d.at_ms, |s| (s - away_ms(&d.seg, &state.parallel.config)).min(d.at_ms)))
    } else {
        let on_air = state.parallel_live.main.as_ref().is_some_and(|m| m.on_air);
        state.parallel_live.timeline.iter().filter(|s| on_air && !s.is_main()).filter_map(|s| s.start_ms).find(|t| *t > now).map(|t| t - MARGIN_MS)
    };
    let limit = next.unwrap_or(i64::MAX).min(now + LEASE_MS);
    let until = if open { 0 } else { crate::tai_of_utc_ms(limit).max(1) };
    // Erneuern: jede Sekunde, sofort bei einer früheren Grenze, und kurz nach dem Aufschalten in jedem Takt (vorher gilt sie noch der alten Quelle).
    let fresh = state.parallel_live.current.as_ref().is_some_and(|c| now < c.since_ms + 3_000);
    if state.parallel_live.lease.is_some_and(|(u, t)| !fresh && t.elapsed() < Duration::from_secs(1) && (u == until || (until > u && u != 0))) {
        return;
    }
    limit_picture(store, state, until);
    if let Some(n) = live_player(state) {
        limit_sound(store, state, &n, until, None);
    }
    state.parallel_live.lease = Some((until, Instant::now()));
}

fn live_player(state: &AutomationState) -> Option<String> {
    match state.live_channel {
        Channel::A => state.player_a_node_id.clone(),
        Channel::B => state.player_b_node_id.clone(),
    }
}

/// In einer Abweichung ist der Kanal auf Sendung ohne Ende offen — regelmäßig gemeldet, denn neu gestartete Mischer beginnen gesperrt.
fn keep_open(store: &AutomationStore, state: &mut AutomationState) {
    let Some(node) = live_player(state) else { return };
    if sound_age(state, &node, 0).is_some_and(|t| t < Duration::from_secs(1)) {
        return;
    }
    // Die Bildschranke gilt noch dem Hauptprogramm, bis der Schnitt den Ausgang erreicht hat: kam er verspätet, liegen gesperrte
    // Bilder in der Vorhaltezeit des Mischers.
    if !state.parallel_live.clip_held && chrono::Utc::now().timestamp_millis() > state.cut_utc_ms.max(state.parallel_live.current.as_ref().map_or(0, |c| c.since_ms)) + CUT_DONE_MS {
        limit_picture(store, state, 0);
    }
    limit_sound(store, state, &node, 0, None);
}

/// Der Standby-Kanal ist am Tonmischer immer gesperrt: dort liegt vor der Rückkehr schon das Hauptprogramm, und auf das Tally allein
/// ist nach einem Neustart von Player oder Tonmischer kein Verlass. Das Umschalten öffnet ihn (`open_sound`).
fn close_standby(store: &AutomationStore, state: &mut AutomationState) {
    let Ok((node, _)) = crate::standby_target(state) else { return };
    // Der eben verlassene Kanal ist bis zum Schnitt noch auf Sendung.
    if state.parallel_live.current.as_ref().is_none_or(|c| chrono::Utc::now().timestamp_millis() < c.since_ms + 1_000)
        || sound_age(state, &node, 1).is_some_and(|t| t < Duration::from_millis(500))
    {
        return;
    }
    limit_sound(store, state, &node, 1, None);
}

/// Merker am Player: was dort läuft, für eine neu gestartete Automation.
fn tag_of(state: &AutomationState, seg: &Segment) -> String {
    json!({"identity": seg.identity(), "spec": seg.spec, "sender": sender_of(state, &seg.spec), "fallback": seg.problem.is_some()}).to_string()
}

/// Nach dem eigenen Neustart: läuft auf dem Ausgang noch, was diese Automation dort zuletzt geladen hat, wird das übernommen statt neu
/// aufgeschaltet.
fn adopt(store: &AutomationStore, state: &mut AutomationState, now: i64) {
    let Some(ch) = crate::channel_on_program(store, state) else { return };
    state.live_channel = ch;
    let Some(node) = live_player(state) else { return };
    let client = store.proxy_client(node.clone());
    let text = |k: &str| client.get_param(k).ok().and_then(|v| v.as_str().map(str::to_string)).unwrap_or_default();
    let Ok(tag) = serde_json::from_str::<Value>(&text("loadTag")) else { return };
    let title = text("currentLabel");
    let field = |k: &str| tag[k].as_str().unwrap_or("").to_string();
    let spec = field("spec");
    // Ohne Titel ist die Datei schon zu Ende.
    if spec.is_empty() || title.is_empty() {
        return;
    }
    state.parallel_live.current = Some(OnOutput {
        identity: field("identity"),
        title,
        since_ms: now - 5_000,
        player_node: Some(node),
        mixer_node: state.mixer_node_id.clone(),
        sender: field("sender"),
        clip_end_ms: spec.starts_with("file:").then_some(i64::MAX),
        fallback: tag["fallback"].as_bool() == Some(true),
        spec,
    });
    state.onair_since = Some(Instant::now());
}

/// Antwortet der Player auf Sendung nicht mehr (abgestürzt, neu gestartet), übernimmt sofort der andere — nicht erst, wenn er
/// wieder da ist.
fn player_lost(store: &AutomationStore, state: &mut AutomationState) -> bool {
    let Some(node) = state.parallel_live.current.as_ref().and_then(|c| c.player_node.clone()) else { return false };
    if state.parallel_live.probed.is_none_or(|t| t.elapsed() >= Duration::from_millis(400)) {
        state.parallel_live.probed = Some(Instant::now());
        // Antwortet auch der Mischer nicht, ist der Steuerweg gestört, nicht der Player.
        let alive = |n: Option<String>| n.is_some_and(|n| store.proxy_client(n).get_param("mediaType").is_ok());
        let mixer = || state.mixer_node_id.clone().is_some_and(|m| store.proxy_client(m).get_param("takePending").is_ok());
        if alive(Some(node)) || !mixer() {
            state.parallel_live.silent = None;
        } else {
            state.parallel_live.silent.get_or_insert_with(Instant::now);
        }
    }
    state.parallel_live.silent.is_some_and(|t| t.elapsed() >= Duration::from_millis(700))
}

/// So lange vorher liegt der nächste Inhalt auf dem Standby-Kanal: ein kalt geöffneter Clip braucht unter Last über zwei Sekunden.
const PREPARE_MS: i64 = 10_000;

/// Was als Nächstes auf den Standby-Kanal gehört (er ist nicht auf Sendung): Player-Node, Inhalt, Merker. `None` = nichts zu tun.
fn to_prepare(state: &AutomationState, now: i64) -> Option<(String, ItemMeta, (String, String))> {
    // Erst wenn der vorige Kanal sicher vom Ausgang ist.
    let cur = state.parallel_live.current.as_ref().filter(|c| now > c.since_ms + 2_000)?;
    let waiting = state.parallel_live.waiting.is_some();
    let next = state.parallel_live.timeline.iter().find(|s| {
        s.identity() != cur.identity && ((s.is_main() && waiting) || s.start_ms.is_some_and(|t| t > now - 1_000 && t <= now + PREPARE_MS))
    })?;
    // Kommt gleich die Umschaltung selbst, nicht mehr dazwischenladen.
    if !next.is_main() && next.start_ms.is_none_or(|t| t < now + LEAD_MS + 1_000) {
        return None;
    }
    let mut meta = item_of(state, &next.spec, next.title.clone(), 0)?;
    meta.media_ref.tag = tag_of(state, next);
    let (node, _) = crate::standby_target(state).ok()?;
    let start = next.start_ms.unwrap_or(now) - if cur.spec == MAIN { away_ms(next, &state.parallel.config) } else { 0 };
    let meta = crate::with_offset(&meta, next.base_ms.filter(|_| !next.is_main()).map_or(0, |b| (start - b).max(0) as u64));
    let want = (node.clone(), load_key(&meta));
    if state.parallel_live.prepared.as_ref() == Some(&want) || state.parallel_live.prepare_retry.is_some_and(|t| Instant::now() < t) {
        return None;
    }
    Some((node, meta, want))
}

/// Lädt ohne die Zustandssperre: ein kalter Clip braucht Sekunden, so lange soll die Oberfläche bedienbar bleiben.
fn prepare(store: &AutomationStore, next: Option<(String, ItemMeta, (String, String))>) {
    let Some((node, meta, want)) = next else { return };
    if crate::still_on_air(store) {
        return;
    }
    // Während des Ladens gilt der Kanal als unbestimmt.
    store.state.lock().expect("lock poisoned").parallel_live.prepared = None;
    let result = crate::load_onto_channel(store, &node, &meta, true);
    let mut state = store.state.lock().expect("lock poisoned");
    match result {
        Ok(()) => state.parallel_live.prepared = Some(want),
        Err(e) => {
            state.parallel_live.prepare_retry = Some(Instant::now() + Duration::from_secs(1));
            eprintln!("omp-playout-automation: „{}\u{201c} nicht vorgeladen: {e}", meta.label);
        }
    }
}

/// So viel früher weg vom Hauptprogramm, wie der Abschnitt es nicht schon selbst (Sicherheitsabstand) vorsieht.
fn away_ms(seg: &Segment, c: &Config) -> i64 {
    if seg.blocked { (MARGIN_MS - c.guard_ms).max(0) } else { MARGIN_MS }
}

/// Hat der Hauptmischer den letzten Take seiner Automation ausgeführt? Ohne erreichbaren Mischer: nein (der Ersatz bleibt). Eine
/// Fremdliste hat keinen Mischer — dort gelten nur Plan und Sicherheitsabstand.
fn main_switched(store: &AutomationStore, main: Option<&Main>) -> bool {
    let Some(m) = main.filter(|m| !m.mixer.is_empty()) else { return true };
    let mixer = store.proxy_client(m.mixer.clone());
    let idle = mixer.get_param("takePending").ok().and_then(|v| v.as_bool()) == Some(false)
        && mixer.get_param("crosspoint.transitionPosition").ok().and_then(|v| v.as_f64()) == Some(0.0);
    idle && (m.program.is_empty() || mixer.get_param("crosspoint.programInput").ok().and_then(|v| v.as_str().map(|p| p == m.program)) == Some(true))
}

/// Länge der laufenden Ersatzdatei am Player lesen (einmal, sobald bekannt).
fn watch_clip(store: &AutomationStore) {
    let node = {
        let st = store.state.lock().expect("lock poisoned");
        match &st.parallel_live.current {
            Some(c) if c.clip_end_ms == Some(i64::MAX) => c.player_node.clone(),
            _ => return,
        }
    };
    let Some(node) = node else { return };
    let client = store.proxy_client(node);
    let num = |k: &str| client.get_param(k).ok().and_then(|v| v.as_f64());
    let (Some(pos), Some(dur)) = (num("positionMs"), num("durationMs")) else { return };
    if dur <= 0.0 || pos <= 0.0 {
        return;
    }
    let end = chrono::Utc::now().timestamp_millis() + (dur - pos) as i64;
    if let Some(c) = store.state.lock().expect("lock poisoned").parallel_live.current.as_mut().filter(|c| c.clip_end_ms.is_some()) {
        c.clip_end_ms = Some(end);
    }
}

/// Einmal je Abschnitt warnen, wenn der Ersatz in der Vorwarnzeit noch fehlt.
fn warn_ahead(store: &AutomationStore, state: &mut AutomationState, now: i64) {
    let horizon = now + state.parallel.config.warn_min * 60_000;
    let due: Vec<(String, String)> = state
        .parallel_live
        .timeline
        .iter()
        .filter(|s| s.start_ms.is_some_and(|t| t > now && t <= horizon))
        .filter_map(|s| {
            let p = s.problem.as_ref()?;
            let min = (s.start_ms.unwrap_or(now) - now) / 60_000;
            Some((format!("{}|{p}", s.key), format!("Parallelkanal: in {min} min „{}\u{201c} — {p}; es liefe der Notersatz", s.title)))
        })
        .collect();
    for (k, text) in due {
        if state.parallel_live.warned.insert(k) {
            store.report(text);
        }
    }
}

/// Holt den Ablauf des Hauptkanals. Eigener Takt: ist er nicht erreichbar, wird nach dem letzten bekannten Ablauf weiter geschaltet.
pub async fn fetch_loop(store: Arc<AutomationStore>) {
    let mut interval = tokio::time::interval(Duration::from_millis(250));
    interval.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Delay);
    loop {
        interval.tick().await;
        let source = {
            let st = store.state.lock().expect("lock poisoned");
            if !st.parallel.config.enabled {
                continue;
            }
            st.parallel.config.main.clone()
        };
        let s = store.clone();
        let error = match tokio::task::spawn_blocking(move || fetch_main(&s, &source)).await {
            Ok(r) => r.err(),
            Err(_) => Some("Abruf des Hauptkanals abgestürzt".to_string()),
        };
        let failed = error.is_some();
        store.state.lock().expect("lock poisoned").parallel_live.fetch_error = error;
        if failed {
            // Neu auflösen (Node ersetzt) und die Gegenstelle nicht bestürmen.
            *MAIN_NODE.lock().unwrap_or_else(|e| e.into_inner()) = None;
            tokio::time::sleep(Duration::from_millis(750)).await;
        }
    }
}

pub async fn run_loop(store: Arc<AutomationStore>) {
    let mut interval = tokio::time::interval(Duration::from_millis(200));
    interval.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Skip);
    loop {
        // Während der Rückkehr zum Hauptprogramm zählt jedes Bild.
        if store.state.lock().expect("lock poisoned").parallel_live.waiting.is_some() {
            tokio::time::sleep(Duration::from_millis(40)).await;
        } else {
            interval.tick().await;
        }
        let s = store.clone();
        if tokio::task::spawn_blocking(move || tick(&s)).await.is_err() {
            crate::report_throttled(&store, "Parallelkanal: Regler abgestürzt".to_string());
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn ev(key: &str, start: i64, dur: i64, marks: &str) -> MainEvent {
        MainEvent { key: key.into(), title: key.to_uppercase(), media: format!("m_{key}"), start_ms: Some(start), duration_ms: dur, mark_start: marks.contains('+'), mark_stop: marks.contains('-'), ..Default::default() }
    }
    fn main(current: &str, events: Vec<MainEvent>) -> Main {
        Main { on_air: true, current: current.into(), events, ..Default::default() }
    }
    fn saved() -> Saved {
        Saved { config: Config { enabled: true, clip_template: "{name}_B.mxf".into(), notice: "image:tafel.png".into(), evergreen: "live:Studio".into(), guard_ms: 0, ..Default::default() }, ..Default::default() }
    }
    /// Alles da, außer was mit `fehlt` beginnt.
    fn ok(spec: &str) -> Option<String> {
        spec.contains("fehlt").then(|| "fehlt".to_string())
    }
    fn short(t: &[Segment]) -> Vec<(String, i64, i64)> {
        t.iter().map(|s| (s.spec.clone(), s.start_ms.unwrap_or(-1), s.end_ms.unwrap_or(-1))).collect()
    }

    #[test]
    fn markiertes_event_und_block_werden_ersetzt_sonst_laeuft_das_hauptprogramm() {
        let m = main("a", vec![ev("a", 0, 10, ""), ev("b", 10, 10, "+-"), ev("c", 20, 10, ""), ev("d", 30, 10, "+"), ev("e", 40, 10, "+"), ev("f", 50, 10, "-"), ev("g", 60, 10, "")]);
        let (t, inside, w) = build(&m, &saved(), 0, &ok);
        assert_eq!(
            short(&t),
            [("main", 0, 10), ("file:m_b_B.mxf", 10, 20), ("main", 20, 30), ("file:m_d_B.mxf", 30, 40), ("file:m_e_B.mxf", 40, 50), ("file:m_f_B.mxf", 50, 60), ("main", 60, 70)].map(|x| (x.0.to_string(), x.1, x.2))
        );
        assert_eq!(inside.into_iter().collect::<Vec<_>>(), ["b", "d", "e", "f"]);
        assert!(w.is_empty(), "{w:?}");
    }

    #[test]
    fn live_ersatz_laeuft_ueber_den_block_durch() {
        let mut s = saved();
        s.config.clip_template.clear();
        s.config.default_replacement = "live:Zweitregie".into();
        let m = main("a", vec![ev("a", 0, 10, "+"), ev("b", 10, 10, ""), ev("c", 20, 10, "-"), ev("d", 30, 10, "")]);
        assert_eq!(short(&build(&m, &s, 0, &ok).0), [("live:Zweitregie".to_string(), 0, 30), ("main".to_string(), 30, 40)]);
    }

    #[test]
    fn fehlt_der_ersatz_kommt_nie_das_hauptprogramm() {
        let mut s = saved();
        s.config.clip_template = "{name}_fehlt.mxf".into();
        let m = main("a", vec![ev("a", 0, 10, "+-")]);
        let (t, ..) = build(&m, &s, 0, &ok);
        assert_eq!((t[0].spec.as_str(), t[0].problem.is_some()), ("image:tafel.png", true));
        s.config.notice = "image:fehlt.png".into();
        assert_eq!(build(&m, &s, 0, &ok).0[0].spec, "live:Studio");
        s.config.evergreen = MAIN.into();
        assert_eq!(build(&m, &s, 0, &ok).0[0].spec, BLACK, "auch eine falsche Einstellung öffnet das Hauptprogramm nicht");
    }

    #[test]
    fn teilbereich_eines_events_ohne_rechte() {
        let mut s = saved();
        s.assignments.insert("a".into(), vec![Part { from_ms: Some(2_000), to_ms: Some(5_000), replacement: "notice".into() }]);
        let m = main("a", vec![ev("a", 100_000, 10_000, ""), ev("b", 110_000, 5_000, "")]);
        assert_eq!(short(&build(&m, &s, 0, &ok).0), [("main", 100_000, 102_000), ("image:tafel.png", 102_000, 105_000), ("main", 105_000, 115_000)].map(|x| (x.0.to_string(), x.1, x.2)));
        // Sicherheitsabstand: früher weg, später zurück; Laufzeit verschiebt alles.
        s.config.guard_ms = 200;
        s.config.main_delay_ms = 1_000;
        assert_eq!(short(&build(&m, &s, 0, &ok).0), [("main", 101_000, 102_800), ("image:tafel.png", 102_800, 106_200), ("main", 106_200, 116_000)].map(|x| (x.0.to_string(), x.1, x.2)));
    }

    #[test]
    fn regeln_und_eigene_zuordnung_haben_vorrang() {
        let mut s = saved();
        s.config.rules = vec![Rule { pattern: "Sport*".into(), replacement: "evergreen".into(), always: true }, Rule { pattern: "m_b".into(), replacement: "live:Regie B".into(), always: false }];
        let mut a = ev("a", 0, 10, "");
        a.title = "Sport am Sonntag".into();
        let m = main("a", vec![a, ev("b", 10, 10, ""), ev("b2", 20, 10, "")]);
        assert_eq!(short(&build(&m, &s, 0, &ok).0)[..2], [("live:Studio".to_string(), 0, 10), ("main".to_string(), 10, 30)]);
        s.assignments.insert("a".into(), vec![Part { replacement: MAIN.into(), ..Default::default() }]);
        assert_eq!(short(&build(&m, &s, 0, &ok).0), [("main".to_string(), 0, 30)], "der Bediener gibt das Event frei");
        let m = main("b", vec![ev("b", 10, 10, "+-")]);
        assert_eq!(build(&m, &s, 0, &ok).0[0].spec, "live:Regie B");
    }

    #[test]
    fn abgeschnittener_blockbeginn_bleibt_gemerkt() {
        let mut s = saved();
        let (_, inside, _) = build(&main("a", vec![ev("a", 0, 10, "+"), ev("b", 10, 10, ""), ev("c", 20, 10, "-")]), &s, 0, &ok);
        s.inside = inside;
        // Das erste Event ist aus der Liste gefallen.
        let (t, inside, w) = build(&main("b", vec![ev("b", 10, 10, ""), ev("c", 20, 10, "-"), ev("d", 30, 10, "")]), &s, 0, &ok);
        assert_eq!(t.iter().map(|x| x.is_main()).collect::<Vec<_>>(), [false, false, true]);
        assert_eq!(inside.len(), 2);
        assert!(w.is_empty(), "{w:?}");
        // Ohne Gedächtnis: nur das Event mit der Schlussmarke, mit Hinweis.
        let (t, _, w) = build(&main("b", vec![ev("b", 10, 10, ""), ev("c", 20, 10, "-")]), &saved(), 0, &ok);
        assert_eq!((t[0].is_main(), t[1].is_main(), w.len()), (true, false, 1));
    }

    #[test]
    fn nach_der_uhr_weiter_aber_nicht_ueber_ein_offenes_ende() {
        let mut hold = ev("b", 10, 10, "+-");
        hold.hold = true;
        let m = main("a", vec![ev("a", 0, 10, ""), hold, ev("c", 20, 10, "")]);
        let (t, ..) = build(&m, &saved(), 0, &ok);
        assert_eq!(at(&t, 5).unwrap().key, "a");
        assert_eq!(at(&t, 15).unwrap().key, "b");
        assert_eq!(at(&t, 500).unwrap().key, "b", "das gehaltene Event läuft, bis der Hauptkanal weiterschaltet");
        let (t, ..) = build(&main("c", vec![ev("c", 20, 10, "")]), &saved(), 0, &ok);
        assert!(at(&t, 31).is_none(), "nach dem bekannten Ablauf ist der Stand unbekannt");
    }

    #[test]
    fn rueckkehr_aus_gesperrtem_abschnitt_erst_wenn_der_hauptkanal_weiter_ist() {
        let mut s = saved();
        s.config.rules = vec![Rule { pattern: "B".into(), replacement: "notice".into(), always: true }];
        let events = vec![ev("a", 0, 1_000, ""), ev("b", 1_000, 1_000, ""), ev("c", 2_000, 1_000, "")];
        let (t, ..) = build(&main("a", events.clone()), &s, 500, &ok);
        assert_eq!(at(&t, 1_100).unwrap().key, "b", "weg vom Hauptprogramm nach der Uhr");
        let (t, ..) = build(&main("b", events.clone()), &s, 2_500, &ok);
        assert_eq!(at(&t, 2_500).unwrap().key, "b", "der Hauptkanal überzieht");
        // Angekündigt, aber noch nicht geschnitten: bis dahin bleibt b.
        let (t, ..) = build(&main("c", events.clone()), &s, 1_500, &ok);
        assert_eq!((at(&t, 1_500).unwrap().key.as_str(), at(&t, 2_000).unwrap().key.as_str()), ("b", "c"));
        // Laufzeit des Hauptsignals: das vorige Event läuft hier noch.
        s.config.main_delay_ms = 700;
        let (t, ..) = build(&main("c", events), &s, 2_500, &ok);
        assert_eq!((at(&t, 2_500).unwrap().key.as_str(), at(&t, 2_700).unwrap().key.as_str()), ("b", "c"));
    }

    #[test]
    fn programmton_und_vorladen() {
        use omp_resolver::{MediaType, Source};
        let src = |id: &str, node: &str, label: &str, t: MediaType| Source { sender_id: id.into(), label: label.into(), node_id: node.into(), node_label: node.into(), workflow_id: String::new(), media_type: Some(t), group_hint: String::new(), channel_count: 2, online: true, visible: true, selectable: true, tags: vec![] };
        let mut st = AutomationState::new(String::new(), String::new(), String::new(), String::new());
        st.sources = vec![src("v", "Bild", "PGM", MediaType::Video), src("m", "Ton", "Ton Monitor", MediaType::Audio), src("a", "Ton", "Ton Sender 1", MediaType::Audio), src("x", "Regie", "Mischton", MediaType::Audio)];
        st.parallel.config.main_source = "live:Bild · PGM".into();
        assert_eq!(sender_of(&st, MAIN), "v", "ohne Tonmischer der Ton des Programmsignals");
        assert!(sound_problem(&st).unwrap().contains("Tonquelle wählen"));
        st.parallel_live.main = Some(Main { sound: "Ton".into(), ..Default::default() });
        assert_eq!(sender_of(&st, MAIN), "v|a", "Programmausgang, nicht der Abhörausgang");
        let meta = item_of(&st, MAIN, "x".into(), 0).unwrap();
        assert_eq!(crate::load_args(&meta)["audioSenderId"], "a");
        st.parallel.config.main_sound = "live:Regie · Mischton".into();
        assert_eq!(main_sound(&st), "x");
        assert_eq!(sound_problem(&st), None);
        assert_ne!(load_key(&meta), load_key(&item_of(&st, MAIN, "x".into(), 0).unwrap()));
        // Ersatzfassungen laufen mit dem Event mit, die Hinweistafel beginnt vorn.
        let mut s = saved();
        s.assignments.insert("a".into(), vec![Part { from_ms: Some(2_000), to_ms: Some(5_000), replacement: "notice".into() }, Part { from_ms: Some(6_000), to_ms: Some(8_000), replacement: "file:b.mxf".into() }]);
        let (t, ..) = build(&main("a", vec![ev("a", 100_000, 10_000, "")]), &s, 0, &ok);
        assert_eq!(t.iter().filter(|x| !x.is_main()).map(|x| x.base_ms).collect::<Vec<_>>(), [None, Some(100_000)]);
        assert_eq!(away_ms(&t[1], &Config { guard_ms: 200, ..Default::default() }), 0);
        assert_eq!(away_ms(&t[3], &Config::default()), MARGIN_MS);
    }

    #[test]
    fn datei_ersatz_kehrt_erst_nach_bestaetigung_zurueck() {
        let events = vec![ev("a", 0, 1_000, "+-"), ev("b", 1_000, 1_000, "")];
        let (t, ..) = build(&main("a", events.clone()), &saved(), 1_500, &ok);
        assert_eq!(at(&t, 1_500).unwrap().spec, "file:m_a_B.mxf", "der Hauptkanal überzieht das gesperrte Event");
        let (t, ..) = build(&main("b", events), &saved(), 1_500, &ok);
        assert_eq!(at(&t, 1_500).unwrap().spec, MAIN);
    }

    fn output(identity: &str, spec: &str) -> OnOutput {
        OnOutput { identity: identity.into(), title: String::new(), since_ms: 0, player_node: None, mixer_node: None, sender: String::new(), clip_end_ms: Some(10_000), fallback: false, spec: spec.into() }
    }

    #[test]
    fn hinweistafel_laeuft_in_schleife_eine_fassung_nicht() {
        let mut s = saved();
        s.config.notice = "file:tafel.mxf".into();
        s.config.clip_template = "{name}_fehlt.mxf".into();
        let (t, ..) = build(&main("a", vec![ev("a", 0, 60_000, "+-")]), &s, 0, &ok);
        let mut c = output(&t[0].identity(), "file:tafel.mxf");
        assert_eq!(loop_end(&c, &t[0], 10_000 - LEAD_MS - 1), None);
        assert_eq!(loop_end(&c, &t[0], 10_000 - LEAD_MS), Some(10_000));
        c.clip_end_ms = Some(i64::MAX);
        assert_eq!(loop_end(&c, &t[0], 50_000), None, "Länge noch unbekannt");
        let (t, ..) = build(&main("a", vec![ev("a", 0, 60_000, "+-")]), &saved(), 0, &ok);
        assert_eq!(loop_end(&output(&t[0].identity(), &t[0].spec), &t[0], 9_900), None);
    }

    #[test]
    fn unklarer_hauptkanal_gibt_das_hauptprogramm_nicht_frei() {
        let mut st = AutomationState::new(String::new(), String::new(), String::new(), String::new());
        st.parallel = saved();
        st.parallel_live.current = Some(output(MAIN, MAIN));
        let unsure = Main { unsure: true, ..Default::default() };
        assert!(!take_feed(&mut st.parallel_live, unsure.clone()), "noch kein Ablauf bekannt");
        assert!(!decide(&mut st, 500).seg.is_main());
        assert!(take_feed(&mut st.parallel_live, main("a", vec![ev("a", 0, 10_000, "+-")])));
        assert!(take_feed(&mut st.parallel_live, unsure));
        assert!(!decide(&mut st, 500).seg.is_main(), "der gesperrte Beitrag steht dort noch");
        assert!(take_feed(&mut st.parallel_live, Main::default()));
        assert!(decide(&mut st, 500).seg.is_main(), "sicher keine Sendung");
    }

    #[test]
    fn am_ablaufende_steht_das_letzte_bild_bis_zur_tafel() {
        let mut st = AutomationState::new(String::new(), String::new(), String::new(), String::new());
        st.parallel = saved();
        st.parallel_live.main = Some(main("a", vec![ev("a", 0, 10_000, "")]));
        st.parallel_live.main.as_mut().unwrap().on_air = true;
        st.parallel_live.current = Some(output(MAIN, MAIN));
        let d = decide(&mut st, 10_100);
        assert!(!d.seg.is_main());
        assert_eq!((d.seg.start_ms, d.at_ms), (Some(10_000), 10_000 + END_GRACE_MS), "Schranke am Ende, Tafel später");
        // Läuft schon ein Ersatz, wird nicht gewartet.
        st.parallel_live.current = Some(output("x", "file:x.mxf"));
        assert_eq!(decide(&mut st, 10_100).at_ms, 10_100);
    }

    #[test]
    fn fremdliste_haelt_mehr_abstand() {
        let m = main("a", vec![ev("a", 0, 10_000, ""), ev("b", 10_000, 10_000, "+-"), ev("c", 20_000, 10_000, "")]);
        let mut st = AutomationState::new(String::new(), String::new(), String::new(), String::new());
        st.parallel = saved();
        st.parallel.config.clip_template.clear();
        st.parallel.config.guard_ms = 200;
        let tafel = |st: &AutomationState| build(&m, &timed(st, &m), 0, &ok).0[1].clone();
        assert_eq!((tafel(&st).start_ms, tafel(&st).end_ms), (Some(9_800), Some(20_200)));
        st.parallel.config.main = "list:mpl3".into();
        assert_eq!((tafel(&st).start_ms, tafel(&st).end_ms), (Some(9_000), Some(21_000)));
    }

    #[test]
    fn handgriff_laesst_das_erlaubte_programm_bis_zum_schnitt_stehen() {
        let mut st = AutomationState::new(String::new(), String::new(), String::new(), String::new());
        st.parallel = saved();
        st.parallel_live.main = Some(main("a", vec![ev("a", 0, 10_000, ""), ev("b", 10_000, 10_000, "+-")]));
        set_override(&mut st, "notice", false).unwrap();
        assert_eq!(decide(&mut st, 5_000).at_ms, 5_000 + HAND_LEAD_MS);
        assert_eq!(decide(&mut st, 5_040).at_ms, 5_000 + HAND_LEAD_MS, "der Zeitpunkt wandert nicht mit");
        assert_eq!(decide(&mut st, 7_000).at_ms, 7_000, "verpasst: sofort");
        // Kurz vor oder in einem gesperrten Beitrag gilt der Handgriff sofort.
        for now in [9_500, 12_000] {
            set_override(&mut st, "notice", false).unwrap();
            assert_eq!(decide(&mut st, now).at_ms, now);
        }
    }
}
