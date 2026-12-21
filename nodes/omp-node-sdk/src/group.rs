//! Natural-Group-Name einer Node-Instanz (NMOS `grouphint`, AMWA BCP-002-01).
//!
//! **Muss identisch zu `omp_mediaio::group` bleiben** (die Crates hängen nicht
//! voneinander ab). Der Gruppenteil ist der Instanzname aus `OMP_LABEL` /
//! `OMP_INSTANCE_ID` (vom Launcher gesetzt); dasselbe schreibt `omp-mediaio` in
//! die MXL-Flow-Definitionen, damit IS-04-Sender-Tag und MXL-Flow-Tag derselben
//! Instanz zur selben Gruppe gehören.

pub const GROUPHINT_TAG: &str = "urn:x-nmos:tag:grouphint/v1.0";

pub fn name(label: &str, instance_id: Option<&str>) -> Option<String> {
    let label: String = label.replace(':', "-").trim().to_string();
    if label.is_empty() {
        return None;
    }
    let short = instance_id.map(|i| i.chars().take(8).collect::<String>()).filter(|s| !s.is_empty());
    Some(match short {
        Some(s) if !label.contains(&s) => format!("{label} ({s})"),
        _ => label,
    })
}

/// Name der laufenden Instanz; `None` ohne `OMP_LABEL` (dann kein Auto-Tag).
pub fn from_env() -> Option<String> {
    let label = std::env::var("OMP_LABEL").ok()?;
    let id = std::env::var("OMP_INSTANCE_ID").ok();
    name(&label, id.as_deref())
}

/// Instanzname, sonst `fallback` (z. B. Flow-ID) — für Nodes mit eigenen Rollen.
pub fn name_or(fallback: &str) -> String {
    from_env().unwrap_or_else(|| fallback.to_string())
}

/// Rolle für einen automatisch getaggten Sender: bereinigtes Sender-Label,
/// sonst die Art (`Video`), ab dem zweiten Sender derselben Art `Video #2`
/// (Rollen einer Gruppe müssen verschieden sein). `ordinal` zählt von 0.
pub fn auto_role(kind: &str, label: Option<&str>, ordinal: usize, node_label: &str) -> String {
    // Der Node-Name steckt schon im Gruppennamen — in der Rolle weglassen („Mixer Monitor“ → „Monitor“).
    let label = label.map(|l| l.strip_prefix(node_label).unwrap_or(l));
    match label.map(|l| l.replace(':', "-").trim().to_string()).filter(|l| !l.is_empty()) {
        Some(l) => l,
        None if ordinal == 0 => kind.to_string(),
        None => format!("{kind} #{}", ordinal + 1),
    }
}

/// Rolle so wählen, dass sie in der Gruppe noch nicht vergeben ist (BCP-002-01:
/// „role MUST be unique among resources of the same type inside the same group“).
/// Ist `base` belegt, wird `base #2`, `base #3` … versucht.
pub fn unique_role(base: String, taken: &[String]) -> String {
    if !taken.contains(&base) {
        return base;
    }
    (2..).map(|n| format!("{base} #{n}")).find(|c| !taken.contains(c)).unwrap_or(base)
}

/// Rolle aus dem ersten Grouphint-Wert (`"<Gruppe>:<Rolle>[:<Geltungsbereich>]"`).
/// Nach der Spezifikation zählt nur der erste Eintrag des Arrays als natürliche Gruppe.
pub fn role_of(tags: &std::collections::HashMap<String, Vec<String>>) -> Option<String> {
    let first = tags.get(GROUPHINT_TAG)?.first()?;
    first.split(':').nth(1).filter(|r| !r.is_empty()).map(str::to_string)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn name_vektoren() {
        assert_eq!(name("Source (3f2a1b9c)", Some("3f2a1b9c-1111")).as_deref(), Some("Source (3f2a1b9c)"));
        assert_eq!(name("Regie 1", Some("3f2a1b9c-1111")).as_deref(), Some("Regie 1 (3f2a1b9c)"));
        assert_eq!(name("Regie: 1", None).as_deref(), Some("Regie- 1"));
        assert_eq!(name("  ", Some("abcd")), None);
    }

    #[test]
    fn rolle() {
        assert_eq!(auto_role("Video", Some("PGM"), 0, "X"), "PGM");
        assert_eq!(auto_role("Audio", Some("Mixer 1 Monitor"), 1, "Mixer 1"), "Monitor");
        assert_eq!(auto_role("Audio", Some("Mixer 1"), 0, "Mixer 1"), "Audio");
        assert_eq!(auto_role("Audio", None, 0, "X"), "Audio");
        assert_eq!(auto_role("Audio", None, 1, "X"), "Audio #2");
    }

    #[test]
    fn rollen_eindeutig() {
        assert_eq!(unique_role("Video".into(), &[]), "Video");
        assert_eq!(unique_role("Video".into(), &["Video".into()]), "Video #2");
        assert_eq!(unique_role("Video".into(), &["Video".into(), "Video #2".into()]), "Video #3");
    }

    #[test]
    fn rolle_aus_tag() {
        let mut t = std::collections::HashMap::new();
        assert_eq!(role_of(&t), None);
        t.insert(GROUPHINT_TAG.to_string(), vec!["Regie 1:PGM:node".to_string(), "x:y".to_string()]);
        assert_eq!(role_of(&t).as_deref(), Some("PGM"));
        t.insert(GROUPHINT_TAG.to_string(), vec!["".to_string()]);
        assert_eq!(role_of(&t), None);
    }
}
