//! Abbildung Zwischenmodell → Playlist-Items (formatunabhängiger Kern, `docs/entwuerfe/ENTWURF-FREMDPLAYLIST-UND-DURCHLAUF.md` §3).
//!
//! Rein: erzeugt je Fremd-Event die Argumente der vorhandenen Methoden `append` und `updateItem` (so greifen
//! alle bestehenden Prüfungen) plus einen Bericht. Nichts verschwindet stillschweigend: was nicht
//! abgebildet werden kann, steht in `dropped`, was nur angenähert ist, in `approximated`.

use std::collections::BTreeMap;

use serde_json::{json, Map, Value};

use super::{EndMode, ForeignEvent, ForeignList, Kind, StartMode};
use crate::schedule::format_start_at;

#[derive(Debug, Clone)]
pub struct MapConfig {
    /// Dateiname aus der Medienkennung; `{name}` wird ersetzt.
    pub media_template: String,
    /// Logische Live-Quelle → Selektor-JSON (`omp_resolver::Selector`). Ohne Eintrag: `required: [<Name>]`.
    pub live_map: BTreeMap<String, Value>,
    /// Fremder Kind-Typ → Vorlage eines Child Events (JSON, `children.rs`); `delayMs`/`durationMs` werden gesetzt.
    pub child_map: BTreeMap<String, Value>,
    /// Audio-Shuffle-Vorlage der Liste → ID einer OMP-Audio-Zuordnung.
    pub audio_map: BTreeMap<String, Value>,
    /// AFD-Angabe der Liste (z. B. `4:3`) → Umgang am Player (`fit` | `stretch` | `zoom`).
    pub aspect_map: BTreeMap<String, Value>,
    /// Merkmal eines Events (z. B. ein Makro-Trigger) → Vorlage eines Child Events; Platzhalter `{value}`, `{title}`.
    pub feature_map: BTreeMap<String, Value>,
    /// Medienkennungen von Kindern, die „nichts zeigen“ bedeuten (Anfang der Kennung, z. B. `transparent`).
    pub off_media: Vec<String>,
    /// Bereits gelaufene Events (Fremdzustand `Done`) auslassen.
    pub skip_done: bool,
    /// Event bekommt das Freigabe-Flag (Kap. 74.3).
    pub require_release: bool,
    /// Merkmale (Muster mit `*`), die beim Parallelkanal Beginn bzw. Ende einer Abweichung bedeuten (Kap. 127).
    pub parallel_start: Vec<String>,
    pub parallel_stop: Vec<String>,
}

impl MapConfig {
    /// Marke eines Events für den Parallelkanal: (Beginn, Ende).
    pub fn parallel_marks(&self, e: &ForeignEvent) -> (bool, bool) {
        let any = |names: &[String]| e.features.keys().any(|f| names.iter().any(|n| super::sync::glob(n, f)));
        (any(&self.parallel_start), any(&self.parallel_stop))
    }
}

impl Default for MapConfig {
    fn default() -> Self {
        Self { media_template: "{name}".into(), live_map: BTreeMap::new(), child_map: BTreeMap::new(), off_media: Vec::new(), feature_map: BTreeMap::new(), audio_map: BTreeMap::new(), aspect_map: BTreeMap::new(), skip_done: true, require_release: false, parallel_start: Vec::new(), parallel_stop: Vec::new() }
    }
}

impl MapConfig {
    /// Liest die Plugin-Konfiguration (unbekannte/fehlende Felder → Standard).
    pub fn from_json(v: &Value) -> Self {
        let mut c = Self::default();
        if let Some(s) = v.get("mediaTemplate").and_then(Value::as_str).filter(|s| s.contains("{name}")) {
            c.media_template = s.to_string();
        }
        for (key, dst) in [("liveMap", &mut c.live_map), ("childMap", &mut c.child_map), ("featureMap", &mut c.feature_map), ("audioMap", &mut c.audio_map), ("aspectMap", &mut c.aspect_map)] {
            if let Some(o) = v.get(key).and_then(Value::as_object) {
                *dst = o.iter().map(|(k, v)| (k.clone(), v.clone())).collect();
            }
        }
        if let Some(a) = v.get("offMedia").and_then(Value::as_array) {
            c.off_media = a.iter().filter_map(Value::as_str).filter(|s| !s.is_empty()).map(str::to_string).collect();
        }
        // Kommagetrennt oder als Liste.
        let names = |k: &str| -> Vec<String> {
            let parts: Vec<&str> = match v.get(k) {
                Some(Value::String(s)) => s.split(',').collect(),
                Some(Value::Array(a)) => a.iter().filter_map(Value::as_str).collect(),
                _ => Vec::new(),
            };
            parts.into_iter().map(str::trim).filter(|s| !s.is_empty()).map(str::to_string).collect()
        };
        c.parallel_start = names("parallelStart");
        c.parallel_stop = names("parallelStop");
        if let Some(b) = v.get("skipDone").and_then(Value::as_bool) {
            c.skip_done = b;
        }
        if let Some(b) = v.get("requireRelease").and_then(Value::as_bool) {
            c.require_release = b;
        }
        c
    }
}

#[derive(Debug, Clone)]
pub struct PlanItem {
    pub uid: String,
    pub reconcile_key: Option<String>,
    /// Argumente für `append`.
    pub append: Map<String, Value>,
    /// Patch für `updateItem` (`patchJson`); leer = nichts zu patchen.
    pub patch: Map<String, Value>,
    /// Medienkennung des Fremdsystems (für Abgleich/Freigabe).
    pub media_name: Option<String>,
    pub title: String,
    pub is_live: bool,
    /// Geplante Zeiten aus der Fremdliste (UTC ms).
    pub start_ms: Option<i64>,
    pub end_ms: Option<i64>,
    /// Angaben der Fremdliste, die (noch) nicht abgebildet werden — nur für den Abgleich, damit ihre Änderung auffällt.
    pub extra: BTreeMap<String, String>,
    /// Laut Fremdliste gelaufen (nur ohne `skipDone` im Plan).
    pub done: bool,
    /// Sendesegment (ab 1; 0 = ganze Datei ab `som_timecode_ms`).
    pub segment: u32,
    /// Start-Timecode laut Fremdliste in ms (0 = Dateianfang).
    pub som_timecode_ms: i64,
    /// Fest zugeordnetes Asset (leer = keines).
    pub asset_id: String,
}

/// Nummer eines Sendesegments (`Markup <Name> <n>`); andere Segmentarten nennen keine Marken in der Eingangskontrolle.
fn segment_number(e: &ForeignEvent) -> u32 {
    e.meta.get("segment").filter(|s| s.starts_with("Markup ")).and_then(|s| s.rsplit(' ').next()).and_then(|n| n.parse().ok()).unwrap_or(0)
}

#[derive(Debug, Default)]
pub struct Plan {
    pub items: Vec<PlanItem>,
    pub approximated: Vec<String>,
    pub dropped: Vec<String>,
    pub skipped_done: usize,
}

fn transition(t: &str) -> (&'static str, bool) {
    match t {
        "Cut" => ("cut", false),
        "Mix" => ("mix", false),
        _ => ("mix", true), // Fade Cut, V-Fade, … → weich
    }
}

fn effective_duration(e: &ForeignEvent) -> Option<i64> {
    let from_list = e.duration_ms.filter(|d| *d > 0);
    match e.end_mode {
        // Die berechneten Zeiten verschieben sich im Betrieb; die Dauer aus dem Ablauf bleibt stabil.
        EndMode::Duration | EndMode::Hold if from_list.is_some() => from_list,
        _ => match (e.start_ms, e.end_ms) {
            (Some(s), Some(en)) if en > s => Some(en - s),
            _ => None,
        },
    }
}

/// Zeitangaben eines Kindes aus seinem **Ablauf** (Versatz und Bezug), nicht aus den berechneten Zeiten: die fehlen bei
/// gelaufenen Kindern eines noch laufenden Events und ändern sich mit jeder Verschiebung.
/// Liefert `false`, wenn der Bezug nicht abbildbar ist (dann Näherung aus den Zeiten).
fn child_timing(c: &ForeignEvent, parent: &ForeignEvent, o: &mut Map<String, Value>) -> bool {
    for k in ["timing", "delayMs", "endBeforeEndMs", "endAfterEndMs"] {
        o.remove(k);
    }
    let offset = c.start_offset_ms.unwrap_or(0).max(0);
    let (timing, delay, exact) = match c.start_mode {
        StartMode::ParentStart => ("RELATIVE_TO_START", offset, true),
        StartMode::ParentEnd => ("RELATIVE_TO_END", offset, true),
        StartMode::AfterParentEnd => ("AFTER_END", offset, true),
        StartMode::Fixed | StartMode::Sequential => {
            let d = match (c.start_ms, parent.start_ms) {
                (Some(cs), Some(ps)) if cs >= ps => cs - ps,
                _ => 0,
            };
            ("RELATIVE_TO_START", d, false)
        }
    };
    o.insert("timing".into(), json!(timing));
    o.insert("delayMs".into(), json!(delay));
    let end = c.end_offset_ms.unwrap_or(0).max(0);
    // `durationMs` 0 = bis zum Ende des Events.
    let duration = match c.end_mode {
        EndMode::Duration => c.duration_ms.unwrap_or(0).max(0),
        EndMode::ParentEnd if end > 0 => {
            o.insert("endAfterEndMs".into(), json!(end));
            0
        }
        EndMode::BeforeParentEnd if end > 0 => {
            o.insert("endBeforeEndMs".into(), json!(end));
            0
        }
        _ => 0,
    };
    // Eine feste Dauer aus der Vorlage (`childMap`) gilt, wenn die Liste selbst keine nennt.
    if duration > 0 {
        o.insert("durationMs".into(), json!(duration));
    } else {
        o.entry("durationMs").or_insert(json!(0));
    }
    exact
}

/// Ersetzt in allen Texten der Vorlage `{media}` (Medienkennung), `{preset}` (Audio-Preset, sonst Medienkennung),
/// `{title}` (Titel des Events) und `{cg.<Feld>}` durch die Angaben des Fremd-Kinds.
fn fill_placeholders(v: &mut Value, c: &ForeignEvent, title: &str) {
    match v {
        Value::String(s) if s.contains('{') => {
            let media = c.media_name.clone().unwrap_or_default();
            let preset = c.meta.get("audioMixer.preset").cloned().unwrap_or_else(|| media.clone());
            let mut out = s.replace("{media}", &media).replace("{preset}", &preset).replace("{title}", title);
            for (k, val) in c.meta.iter().filter(|(k, _)| k.starts_with("cg.")) {
                out = out.replace(&format!("{{{k}}}"), val);
            }
            *s = out;
        }
        Value::Array(a) => a.iter_mut().for_each(|x| fill_placeholders(x, c, title)),
        Value::Object(o) => o.values_mut().for_each(|x| fill_placeholders(x, c, title)),
        _ => {}
    }
}

/// Platzhalter eines Merkmals: `{value}` (Wert aus der Liste) und `{title}`.
fn fill_value(v: &mut Value, value: &str, title: &str) {
    match v {
        Value::String(s) if s.contains('{') => *s = s.replace("{value}", value).replace("{title}", title),
        Value::Array(a) => a.iter_mut().for_each(|x| fill_value(x, value, title)),
        Value::Object(o) => o.values_mut().for_each(|x| fill_value(x, value, title)),
        _ => {}
    }
}

/// Laufende Nummer unter Kindern gleicher Art (Typ, Vorlage, Versatz).
fn n_same(kids: &[Value], t: &str, c: &ForeignEvent) -> usize {
    let prefix = format!("f-{t}-{}-{}-", c.media_name.as_deref().unwrap_or(""), c.start_offset_ms.unwrap_or(0));
    kids.iter().filter(|k| k.get("id").and_then(Value::as_str).is_some_and(|i| i.starts_with(&prefix))).count()
}

/// Alles, was an einem Event hängt und nicht in `append`/`patch` landet.
fn unmapped(e: &ForeignEvent) -> BTreeMap<String, String> {
    let mut m = BTreeMap::new();
    for (k, v) in &e.features {
        m.insert(k.clone(), v.clone());
    }
    if let Some(s) = e.som_ms.filter(|s| *s != 0) {
        m.insert("SOM".into(), format!("{s} ms"));
    }
    if let Some(s) = e.meta.get("segment") {
        m.insert("Segment".into(), s.clone());
    }
    if let Some(b) = e.backup_source.as_ref().filter(|b| e.source.as_ref() != Some(b)) {
        m.insert("Rückfallquelle".into(), b.clone());
    }
    m
}

/// Meldung für eine nicht abgebildete Angabe. Der Wert steht am Ende in Klammern, damit der Bericht nach Merkmal gruppiert.
fn not_mapped(uid: &str, label: &str, what: &str, value: &str) -> String {
    let v = if value.is_empty() { String::new() } else { format!(" („{value}“)") };
    format!("{uid} „{label}“: {what} nicht abgebildet{v}")
}

pub fn plan(list: &ForeignList, cfg: &MapConfig) -> Plan {
    let mut out = Plan::default();
    let mut pending_block: Option<String> = None;
    let mut pending_notes: Vec<String> = Vec::new();
    for e in &list.events {
        match &e.kind {
            Kind::BlockStart => {
                pending_block = Some(if !e.title.is_empty() { e.title.clone() } else { e.meta.get("block").cloned().unwrap_or_default() });
                continue;
            }
            Kind::BlockEnd => {
                pending_block = None;
                continue;
            }
            Kind::Comment => {
                if let Some(c) = &e.comment {
                    pending_notes.push(c.clone());
                }
                continue;
            }
            Kind::Other(t) => {
                out.dropped.push(format!("{}: unbekannter Typ „{t}“", e.uid));
                continue;
            }
            Kind::Child(t) => {
                out.dropped.push(format!("{}: Kind-Typ „{t}“ in der Hauptliste", e.uid));
                continue;
            }
            Kind::Clip | Kind::Live | Kind::Hold => {}
        }
        // Kommentare gehören zum nächsten Sendeevent, auch wenn dieses ausgelassen wird — sonst wandern sie weiter.
        let mut notes = std::mem::take(&mut pending_notes);
        if !e.enabled {
            out.dropped.push(format!("{} „{}“: deaktiviert", e.uid, e.title));
            continue;
        }
        if cfg.skip_done && e.state == "Done" {
            out.skipped_done += 1;
            continue;
        }
        let mut append = Map::new();
        let mut patch = Map::new();
        let label = if e.title.is_empty() { e.media_name.clone().unwrap_or_else(|| format!("Event {}", e.uid)) } else { e.title.clone() };
        append.insert("label".into(), json!(label));
        match &e.kind {
            Kind::Clip => match &e.media_name {
                Some(m) => {
                    append.insert("file".into(), json!(cfg.media_template.replace("{name}", m)));
                }
                None => {
                    out.dropped.push(format!("{} „{label}“: Datei-Event ohne Medienkennung", e.uid));
                    continue;
                }
            },
            Kind::Hold => {
                append.insert("eventType".into(), json!("HOLD"));
            }
            _ => {
                let name = e.source.clone().unwrap_or_default();
                let sel = cfg.live_map.get(&name).cloned().unwrap_or_else(|| {
                    out.approximated.push(format!("{} „{label}“: Live-Quelle „{name}“ ist nicht zugeordnet (liveMap) — Auswahl nach Tag „{name}“", e.uid));
                    json!({ "required": [name] })
                });
                append.insert("eventType".into(), json!("LIVE"));
                append.insert("sourceSelectorJson".into(), json!(sel.to_string()));
            }
        }
        if let Some(d) = effective_duration(e) {
            append.insert("durationMs".into(), json!(d));
        }
        match (e.start_mode, e.start_ms) {
            (StartMode::Fixed, Some(ms)) => {
                patch.insert("startType".into(), json!("fixtime"));
                patch.insert("startAt".into(), json!(format_start_at(ms)));
            }
            (StartMode::Fixed, None) => out.approximated.push(format!("{} „{label}“: Fixzeit ohne Zeitpunkt, als Folgestart gelesen", e.uid)),
            _ => {}
        }
        if e.end_mode == EndMode::Hold {
            // Kein selbsttätiges Weiterschalten; die Dauer bleibt als Planwert (Anzeige, Kinder relativ zum Ende).
            patch.insert("endType".into(), json!("manual"));
        }
        if let Some(t) = &e.transition {
            let (tr, soft) = transition(t);
            patch.insert("transition".into(), json!(tr));
            if soft && t != "Mix" {
                out.approximated.push(format!("{} „{label}“: Übergang „{t}“ als Mix", e.uid));
            }
        }
        if !e.ad_class.is_empty() {
            patch.insert("adClass".into(), json!(e.ad_class));
        }
        if !e.block_key.is_empty() {
            patch.insert("blockKey".into(), json!(e.block_key));
        }
        // Marken ab Dateianfang stehen direkt am Event; Timecode-Marken löst die Medienzuordnung auf (som_timecode_ms),
        // das Ende ergibt sich dort aus der Dauer.
        let file_marks = e.kind == Kind::Clip && e.marks_reference == "file";
        if file_marks {
            let mut clip = json!({"mode": "user", "somMs": e.som_ms.unwrap_or(0).max(0)});
            if let Some(eom) = e.eom_ms {
                clip["eomMs"] = json!(eom.max(0));
            }
            patch.insert("clip".into(), clip);
        } else if list.format == "feed" && e.kind == Kind::Clip && e.marks_reference.is_empty() {
            // Zulieferung ohne Marken: früher gelieferte Dateimarken entfallen.
            patch.insert("clip".into(), json!({ "mode": "media" }));
        }
        if cfg.require_release {
            patch.insert("requireRelease".into(), json!(true));
        }
        if let Some(b) = &pending_block {
            notes.insert(0, format!("Block: {b}"));
        }
        // Kinder
        let mut kids = Vec::new();
        let mut extra = unmapped(e);
        for (n, c) in e.children.iter().enumerate() {
            let t = match &c.kind {
                Kind::Child(t) => t,
                Kind::Comment => {
                    if let Some(text) = &c.comment {
                        notes.push(text.clone());
                    }
                    continue;
                }
                other => {
                    out.dropped.push(format!("{} „{label}“: Kind vom Typ {other:?} nicht abgebildet", c.uid));
                    continue;
                }
            };
            // Für den Abgleich: auch nicht abgebildete Kinder und Felder (Audio-Preset, Merkmale).
            let mut print = format!("{t} {} {:?} {:?} {:?} {:?} {:?}", c.media_name.as_deref().unwrap_or(""), c.start_mode, c.start_offset_ms, c.end_mode, c.duration_ms, c.end_offset_ms);
            for (k, v) in c.meta.iter().chain(c.features.iter()) {
                print.push_str(&format!(" {k}={v}"));
            }
            extra.insert(format!("Kind {n}"), print);
            if !c.enabled {
                out.dropped.push(format!("{} „{label}“: Kind „{t}“ deaktiviert", c.uid));
                continue;
            }
            // Bewusst nichts: „Logo aus“-Kennung oder Kind-Art in der Zuordnung auf `null` gesetzt.
            if c.media_name.as_ref().is_some_and(|m| cfg.off_media.iter().any(|o| m.starts_with(o.as_str()))) || cfg.child_map.get(t).is_some_and(Value::is_null) {
                continue;
            }
            let Some(tpl) = cfg.child_map.get(t) else {
                out.dropped.push(format!("{} „{label}“: Kind „{t}“ ohne Eintrag in childMap", c.uid));
                continue;
            };
            let mut k = tpl.clone();
            fill_placeholders(&mut k, c, &label);
            let uses_preset = tpl.to_string().contains("{preset}") || tpl.to_string().contains("{media}");
            if let Some(o) = k.as_object_mut() {
                if !child_timing(c, e, o) {
                    out.approximated.push(format!("{} „{label}“: Zeitbezug von Kind „{t}“ nur angenähert", c.uid));
                }
                for (k2, v) in &c.meta {
                    // `cg.layer` ist die Ebene im Fremdsystem, kein Feld der Vorlage.
                    if let Some(f) = k2.strip_prefix("cg.").filter(|f| *f != "layer") {
                        o.entry("data").or_insert_with(|| json!({})).as_object_mut().map(|d| d.insert(f.to_string(), json!(v)));
                    }
                }
                if let Some(m) = &c.media_name
                    && matches!(o.get("type").and_then(Value::as_str), None | Some("GRAPHIC" | "LOGO" | "CHANNEL_BRANDING" | "GRAPHICS"))
                {
                    o.entry("templateId").or_insert(json!(m));
                }
            }
            if let Some(l) = c.meta.get("cg.layer").filter(|l| *l != "Auto") {
                out.approximated.push(format!("{} „{label}“: Grafik-Ebene nicht abgebildet („{l}“)", c.uid));
            }
            if let Some(p) = c.meta.get("audioMixer.preset").filter(|_| !uses_preset) {
                out.approximated.push(format!("{} „{label}“: Audio-Preset nicht abgebildet („{p}“)", c.uid));
            }
            for (f, v) in &c.features {
                out.approximated.push(not_mapped(&c.uid, &label, f, v));
            }
            // Stabile Kennung (Typ, Vorlage, Zeitbezug): bleibt gleich, wenn Nachbarn dazukommen oder wegfallen.
            if let Some(o) = k.as_object_mut() {
                let base = format!("f-{t}-{}-{}-{}", c.media_name.as_deref().unwrap_or(""), c.start_offset_ms.unwrap_or(0), n_same(&kids, t, c));
                o.insert("id".into(), json!(base));
            }
            kids.push(k);
        }
        // Audio-Shuffle und AFD: Zuordnung auf Event-Eigenschaften.
        let mut handled = Vec::new();
        for (feature, field, table) in [("AudioShuffle", "audioMapping", &cfg.audio_map), ("AFD", "aspect", &cfg.aspect_map)] {
            if let Some(v) = e.features.get(feature).and_then(|v| table.get(v)).and_then(Value::as_str) {
                patch.insert(field.into(), json!(v));
                handled.push(feature);
            }
        }
        if !cfg.parallel_start.is_empty() || !cfg.parallel_stop.is_empty() {
            // Immer setzen: eine in der Fremdliste entfernte Marke muss auch hier verschwinden.
            let mark = match cfg.parallel_marks(e) {
                (true, true) => "both",
                (true, false) => "start",
                (false, true) => "stop",
                _ => "",
            };
            patch.insert("parallelMark".into(), json!(mark));
        }
        // Merkmale mit Zuordnung werden zu eigenen Kindern (zum Start des Events, falls die Vorlage nichts anderes sagt).
        for (feature, value) in &e.features {
            let Some(tpl) = cfg.feature_map.get(feature).filter(|t| !t.is_null()) else { continue };
            let mut k = tpl.clone();
            fill_value(&mut k, value, &label);
            if let Some(o) = k.as_object_mut() {
                o.entry("timing").or_insert(json!("RELATIVE_TO_START"));
                o.insert("id".into(), json!(format!("m-{feature}")));
                kids.push(k);
            }
        }
        if !kids.is_empty() {
            patch.insert("children".into(), Value::Array(kids));
        }
        if !notes.is_empty() {
            patch.insert("note".into(), json!(notes.join(" | ")));
        }
        for (f, v) in unmapped(e) {
            // SOM und Sendesegmente werden über das Asset aufgelöst (Eingangskontrolle).
            if e.kind == Kind::Clip && (f == "SOM" || (f == "Segment" && segment_number(e) > 0)) {
                continue;
            }
            let mark = cfg.parallel_start.iter().chain(&cfg.parallel_stop).any(|n| super::sync::glob(n, &f));
            if mark || cfg.feature_map.contains_key(&f) || handled.contains(&f.as_str()) {
                continue;
            }
            out.approximated.push(not_mapped(&e.uid, &label, &f, &v));
        }
        out.items.push(PlanItem {
            uid: e.uid.clone(),
            reconcile_key: e.reconcile_key.clone(),
            append,
            patch,
            media_name: e.media_name.clone(),
            title: label.clone(),
            is_live: e.kind == Kind::Live,
            start_ms: e.start_ms,
            end_ms: e.end_ms,
            extra,
            done: e.state == "Done",
            segment: segment_number(e),
            asset_id: if e.kind == Kind::Clip { e.asset_id.clone() } else { String::new() },
            som_timecode_ms: if file_marks { 0 } else { e.som_ms.unwrap_or(0) },
        });
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::foreign::{mpl3::Mpl3, ForeignFormat, ParseCtx};

    fn list() -> ForeignList {
        Mpl3.parse(include_str!("fixtures/mini.mpl").as_bytes(), &ParseCtx::default()).unwrap()
    }

    #[test]
    fn clip_live_und_bericht() {
        let p = plan(&list(), &MapConfig::default());
        assert_eq!(p.items.len(), 2);
        let c = &p.items[0];
        assert_eq!(c.append["file"], "MEDIA0001");
        assert_eq!(c.append["label"], "Beispielsendung");
        assert_eq!(c.append["durationMs"], 60_560);
        assert_eq!(c.patch["transition"], "mix");
        assert_eq!(c.patch["note"], "Block: Block eins");
        assert!(p.approximated.iter().any(|a| a.contains("Fade Cut")));
        assert!(p.approximated.iter().any(|a| a.contains("Loudness")));
        // Kinder ohne childMap werden gemeldet, nicht verschluckt.
        assert_eq!(p.dropped.len(), 2);
        let l = &p.items[1];
        assert_eq!(l.append["eventType"], "LIVE");
        assert_eq!(l.patch["startType"], "fixtime");
        assert!(l.patch["startAt"].as_str().unwrap().ends_with('Z'));
        assert!(p.approximated.iter().any(|a| a.contains("RP21") && a.contains("liveMap")));
        // Der Kommentar vor dem Blockende hängt an keinem Folge-Event → bleibt für das nächste (hier keines).
    }

    #[test]
    fn template_livemap_childmap() {
        let cfg = MapConfig::from_json(&json!({
            "mediaTemplate": "{name}.mxf",
            "liveMap": {"RP21": {"exactId": "abc"}},
            "childMap": {"LogoHD": {"type": "GRAPHICS", "templateId": "logo"}, "VIZ": {"type": "GRAPHICS"}},
        }));
        let p = plan(&list(), &cfg);
        assert_eq!(p.items[0].append["file"], "MEDIA0001.mxf");
        assert_eq!(p.items[1].append["sourceSelectorJson"], "{\"exactId\":\"abc\"}");
        let kids = p.items[0].patch["children"].as_array().unwrap();
        assert_eq!(kids.len(), 2);
        assert_eq!(kids[0]["templateId"], "logo");
        assert_eq!(kids[0]["delayMs"], 0);
        assert_eq!(kids[1]["data"]["Titel"], "Ein Titel");
        assert!(p.dropped.is_empty());
    }

    #[test]
    fn hold_schaltet_nicht_selbst_weiter() {
        let p = plan(&list(), &MapConfig::default());
        let live = &p.items[1];
        assert_eq!(live.patch["endType"], "manual");
        // Geplante Dauer aus dem Ablauf (8:30), nicht aus den berechneten Zeiten.
        assert_eq!(live.append["durationMs"], 510_000);
        assert!(!p.items[0].patch.contains_key("endType"));
    }

    #[test]
    fn kinderzeiten_aus_dem_ablauf() {
        let cfg = MapConfig::from_json(&json!({"childMap": {"LogoHD": {"type": "LOGO"}, "VIZ": {"type": "GRAPHIC"}}}));
        let mut l = list();
        let before = plan(&l, &cfg).items[0].patch["children"].clone();
        assert_eq!(before[0], json!({"type": "LOGO", "timing": "RELATIVE_TO_START", "delayMs": 0, "durationMs": 0, "templateId": "transparent_720", "id": "f-LogoHD-transparent_720-0-0"}));
        assert_eq!(before[1]["endBeforeEndMs"], 10_000);
        assert!(before[1]["data"].get("layer").is_none());
        // Gelaufene Kinder eines noch laufenden Events haben keine Zeiten mehr: keine Änderung.
        for c in &mut l.events[1].children {
            c.start_ms = None;
            c.end_ms = None;
            c.state = "Done".into();
        }
        assert_eq!(plan(&l, &cfg).items[0].patch["children"], before);
        let c = &mut l.events[1].children[1];
        (c.start_mode, c.start_offset_ms, c.end_mode, c.duration_ms) = (StartMode::ParentEnd, Some(60_000), EndMode::Duration, Some(32_000));
        let k = plan(&l, &cfg).items[0].patch["children"][1].clone();
        assert_eq!((k["timing"].as_str(), k["delayMs"].as_u64(), k["durationMs"].as_u64()), (Some("RELATIVE_TO_END"), Some(60_000), Some(32_000)));
        // Alle erzeugten Kinder bestehen die Prüfung des Automators.
        for k in plan(&l, &cfg).items[0].patch["children"].as_array().unwrap() {
            serde_json::from_value::<crate::children::ChildEvent>(k.clone()).unwrap().validate().unwrap();
        }
    }

    #[test]
    fn jedes_nicht_abgebildete_merkmal_steht_im_bericht() {
        let xml = include_str!("fixtures/mini.mpl").replace(
            "<features>",
            "<features><feature type=\"AFD\"><properties><aspectRatio type=\"16:9\"/></properties></feature><feature type=\"REGIO START\"><properties><macro value=\"START (Delay)\"/></properties></feature>",
        )
        .replace("<video jobType=\"Play\"/>", "<video jobType=\"Play\"/><segment type=\"Markup\"><markup name=\"TxSegments\" orderNo=\"1\"/></segment>");
        let p = plan(&Mpl3.parse(xml.as_bytes(), &ParseCtx::default()).unwrap(), &MapConfig::default());
        assert_eq!((p.items[0].segment, p.items[0].som_timecode_ms), (1, 36_000_000));
        for what in ["AFD", "REGIO START nicht abgebildet („START (Delay)“)", "Loudness", "Subtitle"] {
            assert!(p.approximated.iter().any(|a| a.contains(what)), "{what}: {:?}", p.approximated);
        }
        assert_eq!(p.items[0].extra.get("AFD").map(String::as_str), Some("16:9"));
    }

    #[test]
    fn kommentar_bleibt_bei_seinem_event() {
        let mut l = list();
        let comment = l.events.remove(3);
        l.events.insert(1, comment); // vor dem Datei-Event
        assert!(plan(&l, &MapConfig::default()).items[0].patch["note"].as_str().unwrap().contains("Validierungsproblem"));
        l.events[2].state = "Done".into();
        let p = plan(&l, &MapConfig::default());
        assert!(!p.items[0].patch.get("note").and_then(Value::as_str).unwrap_or("").contains("Validierungsproblem"));
    }

    #[test]
    fn logo_aus_platzhalter_und_ziel_je_art() {
        let cfg = MapConfig::from_json(&json!({
            "offMedia": ["transparent"],
            "childMap": {"LogoHD": {"type": "LOGO"}, "VIZ": {"type": "AUDIO", "target": "Tonmischer", "method": "scene.recall", "params": {"sceneId": "{preset}", "info": "{title}/{cg.Titel}"}}},
        }));
        let p = plan(&list(), &cfg);
        let kids = p.items[0].patch["children"].as_array().unwrap();
        // Das transparente Logo fällt bewusst weg (keine Meldung), der Audio-Befehl bekommt die Werte.
        assert_eq!(kids.len(), 1);
        assert_eq!(kids[0]["params"], json!({"sceneId": "02700221", "info": "Beispielsendung/Ein Titel"}));
        assert!(kids[0].get("templateId").is_none());
        serde_json::from_value::<crate::children::ChildEvent>(kids[0].clone()).unwrap().validate().unwrap();
        assert!(p.dropped.is_empty());
        // `null` = diese Art absichtlich ignorieren.
        let p = plan(&list(), &MapConfig::from_json(&json!({"childMap": {"LogoHD": null, "VIZ": null}})));
        assert!(p.dropped.is_empty() && !p.items[0].patch.contains_key("children"));
    }

    #[test]
    fn regional_trigger_aus_merkmal() {
        let xml = include_str!("fixtures/mini.mpl").replace(
            "<features>",
            "<features><feature type=\"REGIO START\"><properties><macro value=\"START (Delay)\"/></properties></feature>",
        );
        let l = Mpl3.parse(xml.as_bytes(), &ParseCtx::default()).unwrap();
        let cfg = MapConfig::from_json(&json!({"featureMap": {"REGIO START": {"type": "CHANNEL_TRIGGER", "delayMs": 2000,
            "params": {"event": "TRIGGER", "target": {"channel": "Regional"}, "args": {"action": "start", "note": "{value}"}}}}}));
        let p = plan(&l, &cfg);
        let kids = p.items[0].patch["children"].as_array().unwrap();
        assert_eq!((kids[0]["id"].as_str(), kids[0]["params"]["args"]["note"].as_str()), (Some("m-REGIO START"), Some("START (Delay)")));
        let c: crate::children::ChildEvent = serde_json::from_value(kids[0].clone()).unwrap();
        c.validate().unwrap();
        assert!(!p.approximated.iter().any(|a| a.contains("REGIO START")));
    }

    #[test]
    fn audio_shuffle_und_afd_zuordnen() {
        let xml = include_str!("fixtures/mini.mpl").replace(
            "<features>",
            "<features><feature type=\"AFD\"><properties><aspectRatio type=\"4:3\"/></properties></feature><feature type=\"AudioShuffle\"><properties><effect><audioShuffle><trackPreset name=\"ST-AD\"/></audioShuffle></effect></properties></feature>",
        );
        let l = Mpl3.parse(xml.as_bytes(), &ParseCtx::default()).unwrap();
        let cfg = MapConfig::from_json(&json!({"audioMap": {"ST-AD": "stereo-ad"}, "aspectMap": {"4:3": "fit"}}));
        let p = plan(&l, &cfg);
        assert_eq!((p.items[0].patch["audioMapping"].as_str(), p.items[0].patch["aspect"].as_str()), (Some("stereo-ad"), Some("fit")));
        assert!(!p.approximated.iter().any(|a| a.contains("AFD") || a.contains("AudioShuffle")));
        // Ohne Zuordnung bleibt es gemeldet.
        assert!(plan(&l, &MapConfig::default()).approximated.iter().any(|a| a.contains("AudioShuffle")));
    }

    #[test]
    fn freigabe_flag_wird_gesetzt() {
        let p = plan(&list(), &MapConfig::from_json(&json!({"requireRelease": true})));
        assert!(p.items.iter().all(|i| i.patch["requireRelease"] == true));
        let p = plan(&list(), &MapConfig::default());
        assert!(p.items.iter().all(|i| !i.patch.contains_key("requireRelease")));
    }

    #[test]
    fn fertige_und_ohne_kennung() {
        let mut l = list();
        l.events[1].state = "Done".into();
        assert_eq!(plan(&l, &MapConfig::default()).skipped_done, 1);
        assert_eq!(plan(&l, &MapConfig { skip_done: false, ..Default::default() }).items.len(), 2);
        l.events[1].media_name = None;
        let p = plan(&l, &MapConfig { skip_done: false, ..Default::default() });
        assert_eq!(p.items.len(), 1);
        assert!(p.dropped.iter().any(|d| d.contains("Medienkennung")));
    }

    #[test]
    fn echtdateien_plan() {
        let Ok(v) = std::env::var("OMP_TEST_MPL") else { return };
        for f in v.split(':') {
            let l = Mpl3.parse(&std::fs::read(f).unwrap(), &ParseCtx::default()).unwrap();
            let p = plan(&l, &MapConfig::default());
            eprintln!("{f}: {} Items, {} fertig, {} angenähert, {} verworfen", p.items.len(), p.skipped_done, p.approximated.len(), p.dropped.len());
            assert!(!p.items.is_empty());
        }
    }
}
