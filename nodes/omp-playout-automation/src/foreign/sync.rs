//! Watchfolder-Mitlauf (Kern, `docs/entwuerfe/ENTWURF-FREMDPLAYLIST-UND-DURCHLAUF.md` §2): neueste vollständige Datei finden,
//! gegen den bisherigen Stand abgleichen, Position und Veralterung bestimmen. Rein bis auf den Verzeichnisscan.

use std::path::{Path, PathBuf};

use serde::Serialize;

use super::map::PlanItem;
use super::{EndMode, ForeignEvent, ForeignFormat, ForeignList, Kind};

/// Dateiname `Autosaved_<Kennung>_<hh-mm-ss-ff>_<dd-mm-yyyy>.<ext>` → (Kennung, Sortierschlüssel `yyyymmddhhmmssff`).
pub fn parse_name(name: &str) -> Option<(String, u64)> {
    let stem = name.rsplit_once('.').map(|x| x.0).unwrap_or(name);
    let mut it = stem.split('_');
    if it.next()? != "Autosaved" {
        return None;
    }
    let key = it.next()?.to_string();
    let t: Vec<u64> = it.next()?.split('-').map(|x| x.parse().ok()).collect::<Option<_>>()?;
    let d: Vec<u64> = it.next()?.split('-').map(|x| x.parse().ok()).collect::<Option<_>>()?;
    if t.len() != 4 || d.len() != 3 || it.next().is_some() {
        return None;
    }
    Some((key, (((d[2] * 100 + d[1]) * 100 + d[0]) * 100 + t[0]) * 1_000_000 + (t[1] * 100 + t[2]) * 100 + t[3]))
}

/// Welche Dateien zur Liste gehören.
#[derive(Debug, Default, Clone, PartialEq)]
pub struct Names {
    /// Kanalkennungen (Haupt- und Reserveliste; leer = alle). Die neueste brauchbare Datei gewinnt, egal von welcher.
    pub keys: Vec<String>,
    /// Dateimuster mit `*` und `?` statt der Kennung.
    pub pattern: Option<String>,
}

impl Names {
    pub fn parse(keys: &str, pattern: &str) -> Self {
        Names {
            keys: keys.split([',', ';', ' ']).map(str::trim).filter(|k| !k.is_empty()).map(str::to_string).collect(),
            pattern: Some(pattern.trim()).filter(|p| !p.is_empty()).map(str::to_string),
        }
    }
}

/// `*` = beliebig viele, `?` = genau ein Zeichen; Groß-/Kleinschreibung egal.
pub fn glob(pattern: &str, name: &str) -> bool {
    fn go(p: &[char], n: &[char]) -> bool {
        match p.split_first() {
            None => n.is_empty(),
            Some(('*', rest)) => (0..=n.len()).any(|i| go(rest, &n[i..])),
            Some(('?', rest)) => !n.is_empty() && go(rest, &n[1..]),
            Some((c, rest)) => n.first() == Some(c) && go(rest, &n[1..]),
        }
    }
    let l = |s: &str| s.to_lowercase().chars().collect::<Vec<_>>();
    // Mehrere Sterne hintereinander sind einer (hält die Suche kurz).
    let mut p = l(pattern);
    p.dedup_by(|a, b| *a == '*' && *b == '*');
    go(&p, &l(name))
}

#[derive(Debug, Default, Serialize)]
pub struct ScanOutcome {
    /// Neueste vollständige Datei (Pfad, Bytes), falls neuer als `after`.
    #[serde(skip)]
    pub file: Option<(PathBuf, Vec<u8>, u64)>,
    /// Dateien, die gefunden, aber (noch) nicht brauchbar waren.
    pub rejected: Vec<String>,
    /// Anzahl passender Dateien.
    pub candidates: usize,
    /// Als unbrauchbar erkannte Dateien (Sortierschlüssel, Größe) — beim nächsten Durchlauf nicht erneut lesen.
    #[serde(skip)]
    pub bad: Vec<(u64, u64)>,
}

/// Sucht im Ordner die neueste passende Datei, die **fertig** ist: Änderungszeit mindestens `settle_ms` her,
/// Format meldet vollständig. Unbrauchbare neuere Dateien werden übersprungen (die nächst ältere gültige gewinnt),
/// niemals eine halbe Datei geladen. `after`: nur Dateien mit größerem Sortierschlüssel.
pub fn scan(
    dir: &Path,
    names: &Names,
    fmt: &dyn ForeignFormat,
    after: u64,
    settle_ms: u64,
    known_bad: &std::collections::HashMap<u64, u64>,
) -> std::io::Result<ScanOutcome> {
    let mut out = ScanOutcome::default();
    let mut found: Vec<(u64, PathBuf)> = Vec::new();
    // Dateien, die weder Kennung noch Muster treffen: nur genannt, solange noch gar keine Liste geladen ist.
    let mut other: Vec<String> = Vec::new();
    for ent in std::fs::read_dir(dir)? {
        let ent = ent?;
        let name = ent.file_name().to_string_lossy().to_string();
        // Automatisch gesicherte Listen tragen Kennung und Zeit im Namen. Andere Listendateien (von Hand oder von einer
        // Zentrale gespeichert) nur mit ausdrücklichem Muster (`filePattern`); dort zählt die Änderungszeit.
        let order = match (&names.pattern, parse_name(&name)) {
            (None, Some((key, order))) => {
                if !names.keys.is_empty() && !names.keys.contains(&key) {
                    other.push(name);
                    continue;
                }
                order
            }
            (Some(p), _) if glob(p, &name) => match ent.metadata().and_then(|m| m.modified()) {
                Ok(t) => t.duration_since(std::time::UNIX_EPOCH).map(|d| d.as_millis() as u64).unwrap_or(0),
                Err(_) => continue,
            },
            _ => {
                other.push(name);
                continue;
            }
        };
        if order <= after {
            continue;
        }
        found.push((order, ent.path()));
    }
    out.candidates = found.len();
    if found.is_empty() && after == 0 {
        other.retain(|n| [".mpl", ".xml"].iter().any(|e| n.to_lowercase().ends_with(e)));
        other.sort();
        out.rejected.extend(other.iter().rev().take(3).map(|n| format!("{n}: passt nicht zu Kanalkennung oder Dateimuster")));
    }
    found.sort_by(|a, b| b.0.cmp(&a.0));
    for (order, path) in found {
        let name = path.file_name().map(|n| n.to_string_lossy().to_string()).unwrap_or_default();
        let settled = std::fs::metadata(&path)
            .and_then(|m| m.modified())
            .ok()
            .and_then(|t| t.elapsed().ok())
            .map(|d| d.as_millis() as u64 >= settle_ms)
            .unwrap_or(false);
        if !settled {
            out.rejected.push(format!("{name}: wird noch geschrieben"));
            continue;
        }
        let size = std::fs::metadata(&path).map(|m| m.len()).unwrap_or(0);
        if known_bad.get(&order) == Some(&size) {
            out.rejected.push(format!("{name}: unvollständig oder fehlerhaft"));
            out.bad.push((order, size));
            continue;
        }
        match std::fs::read(&path) {
            Ok(b) if fmt.is_complete(&b) => {
                out.file = Some((path, b, order));
                return Ok(out);
            }
            Ok(_) => {
                out.rejected.push(format!("{name}: unvollständig oder fehlerhaft"));
                out.bad.push((order, size));
            }
            Err(e) => out.rejected.push(format!("{name}: {e}")),
        }
    }
    Ok(out)
}

#[derive(Debug, Default, PartialEq, Eq, Serialize)]
pub struct Diff {
    pub added: Vec<String>,
    pub removed: Vec<String>,
    pub changed: Vec<String>,
    /// Gegenüber den übrigen Events umsortiert.
    pub moved: Vec<String>,
}

impl Diff {
    pub fn is_empty(&self) -> bool {
        self.added.is_empty() && self.removed.is_empty() && self.changed.is_empty() && self.moved.is_empty()
    }
}

fn key(i: &PlanItem) -> String {
    i.reconcile_key.clone().filter(|k| !k.is_empty()).unwrap_or_else(|| format!("uid:{}", i.uid))
}

/// Inhaltlich gleich? Notizen (Kommentare, Blockname) zählen nicht: sie wandern, wenn die Fremdliste oben Zeilen abschneidet.
fn same(a: &PlanItem, b: &PlanItem) -> bool {
    let strip = |p: &PlanItem| {
        let mut m = p.patch.clone();
        m.remove("note");
        m
    };
    a.append == b.append && a.extra == b.extra && strip(a) == strip(b)
}

/// Positionen, die **nicht** zur längsten aufsteigenden Teilfolge gehören — also möglichst wenige „verschobene“ Events.
fn out_of_order(seq: &[usize]) -> Vec<usize> {
    let mut tails: Vec<usize> = Vec::new(); // Index in `seq` je Länge
    let mut prev: Vec<Option<usize>> = vec![None; seq.len()];
    for (i, v) in seq.iter().enumerate() {
        let at = tails.partition_point(|&t| seq[t] < *v);
        prev[i] = at.checked_sub(1).map(|a| tails[a]);
        if at == tails.len() {
            tails.push(i);
        } else {
            tails[at] = i;
        }
    }
    let mut keep = vec![false; seq.len()];
    let mut cur = tails.last().copied();
    while let Some(i) = cur {
        keep[i] = true;
        cur = prev[i];
    }
    (0..seq.len()).filter(|i| !keep[*i]).collect()
}

/// Abgleich über den Planungsschlüssel (sonst UID): neu, entfallen, inhaltlich geändert, umsortiert.
pub fn diff(old: &[PlanItem], new: &[PlanItem]) -> Diff {
    let mut d = Diff::default();
    let o: std::collections::HashMap<String, &PlanItem> = old.iter().map(|i| (key(i), i)).collect();
    let n: std::collections::HashMap<String, &PlanItem> = new.iter().map(|i| (key(i), i)).collect();
    let old_pos: std::collections::HashMap<String, usize> = old.iter().enumerate().map(|(n, i)| (key(i), n)).collect();
    let mut common: Vec<(String, usize)> = Vec::new();
    for i in new {
        match o.get(&key(i)) {
            None => d.added.push(key(i)),
            Some(p) if !same(p, i) => d.changed.push(key(i)),
            _ => {}
        }
        if let Some(n) = old_pos.get(&key(i)) {
            common.push((key(i), *n));
        }
    }
    let seq: Vec<usize> = common.iter().map(|c| c.1).collect();
    d.moved = out_of_order(&seq).into_iter().map(|n| common[n].0.clone()).collect();
    for i in old {
        if !n.contains_key(&key(i)) {
            d.removed.push(key(i));
        }
    }
    d
}

/// Welches Haupt-Event läuft jetzt? Der Fremdzustand (`Running`, sonst `Ending`) gilt. Die Uhr gewinnt nur, wenn die Datei
/// den Wechsel noch nicht kennen kann: sie wurde vor dem Beginn des Folge-Events geschrieben, das gemeldete Event ist
/// planmäßig zu Ende und endet nicht erst durch Bedienung (`Hold`). Ohne gemeldetes Event entscheidet die Uhr.
pub fn on_air<'a>(list: &'a ForeignList, now_ms: i64) -> Option<&'a ForeignEvent> {
    let is_media = |e: &&ForeignEvent| matches!(e.kind, Kind::Clip | Kind::Live);
    let by_time = list
        .events
        .iter()
        .filter(is_media)
        .filter(|e| e.start_ms.is_some_and(|s| s <= now_ms) && e.end_ms.map(|en| en > now_ms).unwrap_or(true))
        .last();
    let in_state = |s: &str| list.events.iter().filter(is_media).find(|e| e.state == s);
    let Some(r) = in_state("Running").or_else(|| in_state("Ending")) else { return by_time };
    let Some(t) = by_time.filter(|t| t.uid != r.uid) else { return Some(r) };
    let unknown_to_file = matches!((list.house_time_ms, t.start_ms), (Some(h), Some(s)) if h < s);
    let over = r.end_ms.is_some_and(|en| en <= now_ms);
    if unknown_to_file && over && r.end_mode != EndMode::Hold { Some(t) } else { Some(r) }
}

/// Ist der Eingang veraltet? Entweder ist die Datei älter als `max_age_ms`, oder ein darin angekündigter Wechsel ist seit
/// mehr als `grace_ms` fällig und keine neuere Datei gekommen (nicht bei `Hold`: dessen Ende steht nicht fest).
/// `None`: Alter unbekannt.
pub fn stale(list: &ForeignList, now_ms: i64, max_age_ms: i64, grace_ms: i64) -> Option<bool> {
    let house = list.house_time_ms?;
    if now_ms - house > max_age_ms {
        return Some(true);
    }
    if on_air(list, house).is_some_and(|e| e.end_mode == EndMode::Hold) {
        return Some(false);
    }
    let next = list
        .events
        .iter()
        .filter(|e| matches!(e.kind, Kind::Clip | Kind::Live) && e.state != "Validation failed")
        .filter_map(|e| e.start_ms)
        .filter(|s| *s > house)
        .min();
    Some(next.is_some_and(|n| now_ms - n > grace_ms))
}

/// Alter der Liste in Millisekunden (Hausuhr der Datei gegen jetzt); negativ → 0.
pub fn age_ms(list: &ForeignList, now_ms: i64) -> Option<i64> {
    list.house_time_ms.map(|h| (now_ms - h).max(0))
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::foreign::mpl3::Mpl3;
    use crate::foreign::{map, ParseCtx};

    const MINI: &str = include_str!("fixtures/mini.mpl");

    fn tmp(tag: &str) -> PathBuf {
        let d = std::env::temp_dir().join(format!("omp-foreign-{tag}-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&d);
        std::fs::create_dir_all(&d).unwrap();
        d
    }

    #[test]
    fn dateiname() {
        let (k, o) = parse_name("Autosaved_5002_08-31-46-11_28-10-2026.mpl").unwrap();
        assert_eq!(k, "5002");
        let (_, spaeter) = parse_name("Autosaved_5002_08-31-46-12_28-10-2026.mpl").unwrap();
        let (_, naechster_tag) = parse_name("Autosaved_5002_00-00-00-00_29-10-2026.mpl").unwrap();
        let (_, vorjahr) = parse_name("Autosaved_5002_23-59-59-24_31-12-2025.mpl").unwrap();
        assert!(o < spaeter && spaeter < naechster_tag && vorjahr < o);
        assert!(parse_name("anderes.mpl").is_none() && parse_name("Autosaved_x_1-2-3_4-5-6.mpl").is_none());
    }

    #[test]
    fn scan_nimmt_neueste_vollstaendige() {
        let d = tmp("scan");
        let w = |n: &str, b: &[u8]| std::fs::write(d.join(n), b).unwrap();
        w("Autosaved_5000_08-00-00-00_28-10-2026.mpl", MINI.as_bytes());
        w("Autosaved_5000_09-00-00-00_28-10-2026.mpl", &MINI.as_bytes()[..MINI.len() / 2]); // neuer, aber halb
        w("Autosaved_5001_10-00-00-00_28-10-2026.mpl", MINI.as_bytes()); // anderer Kanal
        w("notiz.txt", b"x");
        let o = scan(&d, &Names::parse("5000", ""), &Mpl3, 0, 0, &Default::default()).unwrap();
        assert_eq!(o.candidates, 2);
        let (p, _, order) = o.file.unwrap();
        assert!(p.to_string_lossy().contains("08-00-00-00"));
        assert_eq!(o.rejected.len(), 1);
        // Nichts Neueres als `order` → nichts zu tun.
        assert!(scan(&d, &Names::parse("5000", ""), &Mpl3, order, 0, &Default::default()).unwrap().file.is_none());
        // Noch frisch geschrieben → nicht anfassen.
        let o = scan(&d, &Names::parse("5000", ""), &Mpl3, 0, 3_600_000, &Default::default()).unwrap();
        assert!(o.file.is_none() && o.rejected.len() == 2);
        // Keine Datei passt: der Bediener sieht, welche übergangen wurden.
        let o = scan(&d, &Names::parse("7000", ""), &Mpl3, 0, 0, &Default::default()).unwrap();
        assert!(o.file.is_none() && o.rejected.len() == 3 && o.rejected[0].contains("passt nicht"), "{:?}", o.rejected);
        std::fs::remove_dir_all(d).unwrap();
    }

    #[test]
    fn diff_und_position() {
        let l = Mpl3.parse(MINI.as_bytes(), &ParseCtx::default()).unwrap();
        let cfg = map::MapConfig::default();
        let a = map::plan(&l, &cfg).items;
        assert!(diff(&a, &a).is_empty());
        let mut l2 = l.clone();
        l2.events[1].title = "Geändert".into();
        l2.events.remove(2);
        let b = map::plan(&l2, &cfg).items;
        let d = diff(&a, &b);
        assert_eq!(d.changed, vec!["KEY-1"]);
        assert_eq!(d.removed, vec!["KEY-2"]);
        assert!(d.added.is_empty());
        // Position: Zustand Running.
        assert_eq!(on_air(&l, l.events[1].start_ms.unwrap() + 1000).unwrap().uid, "2");
        // Datei hängt hinterher: Uhr zeigt bereits das Live-Event.
        assert_eq!(on_air(&l, l.events[2].start_ms.unwrap() + 1000).unwrap().uid, "5");
        assert!(on_air(&l, 0).is_some()); // Running gewinnt, wenn die Uhr nichts findet
        assert_eq!(age_ms(&l, l.house_time_ms.unwrap() + 90_000), Some(90_000));
    }

    #[test]
    fn mehrere_kennungen_und_dateimuster() {
        let d = std::env::temp_dir().join(format!("omp-foreign-names-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&d);
        std::fs::create_dir_all(&d).unwrap();
        for n in ["Autosaved_5000_08-00-00-00_28-10-2026.mpl", "Autosaved_5001_08-00-05-00_28-10-2026.mpl", "Autosaved_7000_09-00-00-00_28-10-2026.mpl", "Kanal1 Abend.mpl"] {
            std::fs::write(d.join(n), MINI).unwrap();
        }
        let newest = |keys: &str, pattern: &str| {
            scan(&d, &Names::parse(keys, pattern), &Mpl3, 0, 0, &Default::default()).unwrap().file.map(|f| f.0.file_name().unwrap().to_string_lossy().to_string())
        };
        assert_eq!(newest("5000, 5001", "").unwrap(), "Autosaved_5001_08-00-05-00_28-10-2026.mpl", "die jüngere der beiden Listen");
        assert_eq!(newest("", "kanal1*.mpl").unwrap(), "Kanal1 Abend.mpl");
        assert_eq!(newest("", "*.xml"), None);
        assert!(glob("a?c*", "ABCdef") && !glob("a?c", "ac"));
        std::fs::remove_dir_all(d).unwrap();
    }

    fn mini() -> ForeignList {
        Mpl3.parse(MINI.as_bytes(), &ParseCtx::default()).unwrap()
    }

    #[test]
    fn umsortieren_und_merkmale_fallen_auf() {
        let l = mini();
        let cfg = map::MapConfig::default();
        let a = map::plan(&l, &cfg).items;
        let mut l2 = l.clone();
        l2.events.swap(1, 2);
        let d = diff(&a, &map::plan(&l2, &cfg).items);
        assert_eq!((d.moved.len(), d.changed.len(), d.added.len()), (1, 0, 0));
        assert!(!d.is_empty());
        // Nur die Untertitel-Kennung bzw. nur ein Feld eines nicht zugeordneten Kindes ändert sich.
        for (from, to) in [("10280930", "10281000"), ("Ein Titel", "Anderer Titel")] {
            let l3 = Mpl3.parse(MINI.replace(from, to).as_bytes(), &ParseCtx::default()).unwrap();
            assert_eq!(diff(&a, &map::plan(&l3, &cfg).items).changed, vec!["KEY-1"], "{from}");
        }
        // Wegfallende Events am Listenanfang sind kein Umsortieren.
        let d = diff(&a, &a[1..]);
        assert!(d.moved.is_empty() && d.removed.len() == 1);
        assert_eq!(out_of_order(&[3, 0, 1, 2]), vec![0]);
        assert!(out_of_order(&[]).is_empty());
    }

    #[test]
    fn blockname_und_kommentar_sind_keine_aenderung() {
        let l = mini();
        let cfg = map::MapConfig::default();
        let a = map::plan(&l, &cfg).items;
        let mut l2 = l.clone();
        l2.events.remove(0); // Blockanfang oben abgeschnitten
        assert!(diff(&a, &map::plan(&l2, &cfg).items).is_empty());
    }

    #[test]
    fn ueberzogenes_event_bleibt_on_air() {
        let mut l = mini();
        let start_next = l.events[2].start_ms.unwrap();
        // Datei nach dem planmäßigen Beginn des Folge-Events geschrieben und meldet weiter `Running`.
        l.house_time_ms = Some(start_next + 5000);
        assert_eq!(on_air(&l, start_next + 6000).unwrap().uid, "2");
        // Ebenso bei Hold, auch wenn die Datei älter ist.
        let mut l = mini();
        l.events[1].end_mode = EndMode::Hold;
        assert_eq!(on_air(&l, start_next + 1000).unwrap().uid, "2");
        // `Ending` zählt als laufend.
        let mut l = mini();
        l.events[1].state = "Ending".into();
        assert_eq!(on_air(&l, l.events[1].start_ms.unwrap() + 1000).unwrap().uid, "2");
    }

    #[test]
    fn veraltet_erst_bei_faelligem_wechsel_oder_hoechstalter() {
        let mut l = mini();
        let house = l.house_time_ms.unwrap();
        let next = l.events[2].start_ms.unwrap();
        let (max, grace) = (3_600_000, 30_000);
        assert_eq!(stale(&l, house + 121_000, max, grace), Some(false));
        assert_eq!(stale(&l, next + 31_000, max, grace), Some(true));
        assert_eq!(stale(&l, house + max + 1, max, grace), Some(true));
        l.events[1].end_mode = EndMode::Hold;
        assert_eq!(stale(&l, next + 31_000, max, grace), Some(false));
        l.house_time_ms = None;
        assert_eq!(stale(&l, next, max, grace), None);
    }
}
