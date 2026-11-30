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

/// Eigenschaften, die an keinem Element gesetzt werden dürfen: Dateizugriff (`queue2`, `x264enc`) oder Geheimnisse, die sonst
/// in Vorlage, Umgebung und Oberfläche stünden.
const FORBIDDEN_PROPERTIES: [&str; 7] = [
    "temp-template",
    "temp-location",
    "multipass-cache-file",
    "option-string",
    "passphrase",
    "user-pw",
    "proxy-pw",
];

/// Ist das Setzen dieser Eigenschaft (bzw. dieses Werts, z. B. `…?passphrase=` in einer Adresse) verboten?
pub fn forbidden_setting(property: &str, value: &str) -> bool {
    let value = value.trim_start().to_ascii_lowercase();
    // `file:` auch als Wert: Elemente mit einer Adresse (z. B. eine Web-Quelle) läsen sonst Dateien des Rechners.
    FORBIDDEN_PROPERTIES.contains(&property)
        || value.contains("passphrase=")
        || value.starts_with("file:")
}

#[derive(Debug, Clone)]
pub struct Allowlist {
    /// In Vorlagen verwendbar.
    elements: BTreeSet<String>,
    /// Nur als Innenleben eines erlaubten Bins (nicht in Vorlagen).
    internal: BTreeSet<String>,
}

#[derive(serde::Deserialize)]
#[serde(deny_unknown_fields)]
struct File {
    elements: Vec<String>,
    #[serde(default)]
    internal: Vec<String>,
}

impl Allowlist {
    pub fn builtin() -> Self {
        let mut list = Allowlist {
            elements: BTreeSet::new(),
            internal: BTreeSet::new(),
        };
        list.extend_from_json(DEFAULT)
            .expect("eingebettete Positivliste ist gültig");
        list
    }

    /// Ergänzt die Liste um `{"elements": [...]}`; ein gesperrtes Element macht die ganze Datei ungültig.
    pub fn extend_from_json(&mut self, json: &str) -> Result<(), String> {
        let f: File = serde_json::from_str(json).map_err(|e| format!("Positivliste: {e}"))?;
        if let Some(bad) = f
            .elements
            .iter()
            .chain(&f.internal)
            .find(|e| NEVER.contains(&e.as_str()))
        {
            return Err(format!("Positivliste: „{bad}“ ist grundsätzlich gesperrt"));
        }
        self.elements.extend(f.elements);
        self.internal.extend(f.internal);
        Ok(())
    }

    pub fn allows(&self, factory: &str) -> bool {
        !NEVER.contains(&factory) && self.elements.contains(factory)
    }

    /// Darf dieses Element innerhalb eines erlaubten Bins entstehen?
    pub fn allows_internal(&self, factory: &str) -> bool {
        self.allows(factory) || (!NEVER.contains(&factory) && self.internal.contains(factory))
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
    fn forbidden_values() {
        assert!(
            forbidden_setting("location", "file:///etc/passwd")
                && forbidden_setting("uri", "  FILE:/x")
        );
        assert!(forbidden_setting("uri", "srt://h:1?PassPhrase=x"));
        assert!(
            !forbidden_setting("text", "Datei: file.txt")
                && !forbidden_setting("location", "https://example.com/file")
        );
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
