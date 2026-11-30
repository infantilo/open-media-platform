//! Positivliste der Elemente. Die mitgelieferte Liste (`elements.json`) kann der Administrator **des Hosts** um eine Datei
//! erweitern; die fest gesperrten Elemente ([`NEVER`]) lassen sich auch damit nicht freigeben.

use std::collections::BTreeSet;

/// Eingebettete Voreinstellung.
const DEFAULT: &str = include_str!("elements.json");

/// Nie erlaubt: lesen/schreiben Dateien oder Dateideskriptoren des Hosts, oder greifen über beliebige URIs darauf zu.
pub const NEVER: [&str; 14] = [
    "filesrc",
    "filesink",
    "multifilesrc",
    "multifilesink",
    "splitfilesrc",
    "splitmuxsrc",
    "splitmuxsink",
    "fdsrc",
    "fdsink",
    "giosrc",
    "giosink",
    "giostreamsrc",
    "giostreamsink",
    "downloadbuffer",
];

#[derive(Debug, Clone)]
pub struct Allowlist(BTreeSet<String>);

#[derive(serde::Deserialize)]
#[serde(deny_unknown_fields)]
struct File {
    elements: Vec<String>,
}

impl Allowlist {
    pub fn builtin() -> Self {
        let mut list = Allowlist(BTreeSet::new());
        list.extend_from_json(DEFAULT)
            .expect("eingebettete Positivliste ist gültig");
        list
    }

    /// Ergänzt die Liste um `{"elements": [...]}`; ein gesperrtes Element macht die ganze Datei ungültig.
    pub fn extend_from_json(&mut self, json: &str) -> Result<(), String> {
        let f: File = serde_json::from_str(json).map_err(|e| format!("Positivliste: {e}"))?;
        if let Some(bad) = f.elements.iter().find(|e| NEVER.contains(&e.as_str())) {
            return Err(format!("Positivliste: „{bad}“ ist grundsätzlich gesperrt"));
        }
        self.0.extend(f.elements);
        Ok(())
    }

    pub fn allows(&self, factory: &str) -> bool {
        !NEVER.contains(&factory) && self.0.contains(factory)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn builtin_list_excludes_file_access() {
        let a = Allowlist::builtin();
        assert!(a.allows("videotestsrc") && a.allows("identity"));
        for e in NEVER {
            assert!(!a.allows(e), "{e}");
        }
    }

    #[test]
    fn extension_cannot_unlock_forbidden_elements() {
        let mut a = Allowlist::builtin();
        assert!(!a.allows("wpesrc"));
        assert!(
            a.extend_from_json(r#"{"elements":["wpesrc","filesink"]}"#)
                .is_err()
        );
        assert!(!a.allows("wpesrc"), "eine abgelehnte Datei ändert nichts");
        a.extend_from_json(r#"{"elements":["wpesrc"]}"#).unwrap();
        assert!(a.allows("wpesrc"));
    }
}
