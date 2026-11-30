//! Vorlagen finden (110.5). Eine Instanz wählt eine Vorlage nur über ihre **Kennung**, nie über einen Pfad: wer eine Instanz
//! konfigurieren darf, soll damit keine beliebige Datei als Vorlage unterschieben können. Neue Vorlagen legt der Administrator
//! des Rechners als `<kennung>.json` in ein Vorlagenverzeichnis (`OMP_GST_TEMPLATE_DIR`, mehrere durch `:`).

use std::path::Path;

use crate::template::{Template, is_id};

/// Verzeichnis des Administrators, wenn nichts anderes gesetzt ist (relativ zum Arbeitsverzeichnis des Nodes, wie die übrigen
/// Datenpfade).
pub const DEFAULT_DIR: &str = "../data/gst-templates";

/// Mitgelieferte Vorlagen (Kennung, Inhalt); sie stecken im Programm und gelten damit auf jedem Rechner.
pub const BUILTIN: [(&str, &str); 3] = [
    (
        "test-pattern",
        include_str!("../templates/test-pattern.json"),
    ),
    ("colour", include_str!("../templates/colour.json")),
    (
        "rtp-audio-out",
        include_str!("../templates/rtp-audio-out.json"),
    ),
];

pub fn load(id: &str, dirs: &str) -> Result<Template, String> {
    if !is_id(id) {
        return Err(format!(
            "Vorlage „{id}“: Kennung aus Kleinbuchstaben, Ziffern und „-“ erwartet (kein Pfad)"
        ));
    }
    let file = format!("{id}.json");
    let found: Vec<_> = dirs
        .split(':')
        .filter(|d| !d.is_empty())
        .map(|d| Path::new(d).join(&file))
        .filter(|p| p.is_file())
        .collect();
    let builtin = BUILTIN.iter().find(|(b, _)| *b == id);
    let json = match (builtin, found.as_slice()) {
        (Some((_, json)), []) => json.to_string(),
        (Some(_), [p, ..]) => {
            return Err(format!(
                "{}: die Kennung „{id}“ gehört einer mitgelieferten Vorlage",
                p.display()
            ));
        }
        (None, [p]) => std::fs::read_to_string(p).map_err(|e| format!("{}: {e}", p.display()))?,
        (None, []) => {
            let known: Vec<&str> = BUILTIN.iter().map(|(b, _)| *b).collect();
            return Err(format!(
                "Vorlage „{id}“ nicht gefunden (mitgeliefert: {}; Verzeichnisse: {dirs})",
                known.join(", ")
            ));
        }
        (None, _) => return Err(format!("Vorlage „{id}“ liegt in mehreren Verzeichnissen")),
    };
    let template = Template::from_json(&json)?;
    if template.id != id {
        return Err(format!(
            "Vorlage „{id}“: die Datei nennt die Kennung „{}“",
            template.id
        ));
    }
    Ok(template)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn shipped_container_templates_pass_with_their_allow_list() {
        let mut allow = crate::allow::Allowlist::builtin();
        allow
            .extend_from_json(include_str!("../../../deploy/omp-gst/allow.json"))
            .unwrap();
        let json = include_str!("../../../deploy/omp-gst/templates/web-overlay.json");
        let c = Template::from_json(json).unwrap().check(&allow).unwrap();
        assert!(c.template.key);
        let url = &c.template.params[0].kind;
        assert!(
            url.check(&serde_json::json!("https://example.com/o.html"))
                .is_ok()
        );
        assert!(url.check(&serde_json::json!("file:///etc/passwd")).is_err());
        let without = Template::from_json(json)
            .unwrap()
            .check(&crate::allow::Allowlist::builtin());
        assert!(without.unwrap_err().contains("wpesrc"));
    }

    #[test]
    fn builtin_and_admin_templates_by_id_only() {
        let dir = std::env::temp_dir().join(format!("omp-gst-store-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let d = dir.to_str().unwrap();
        for (id, _) in BUILTIN {
            assert_eq!(load(id, "/gibt/es/nicht").unwrap().id, id);
        }
        let own = r#"{"id":"mine","label":"M","kind":"sink","audio":true,"pipeline":"identity name=omp_ain ! fakesink"}"#;
        std::fs::write(dir.join("mine.json"), own).unwrap();
        assert_eq!(load("mine", d).unwrap().label, "M");
        std::fs::write(dir.join("other.json"), own).unwrap();
        assert!(
            load("other", d).unwrap_err().contains("mine"),
            "Datei und Kennung müssen zusammenpassen"
        );
        std::fs::write(dir.join("colour.json"), own).unwrap();
        assert!(load("colour", d).unwrap_err().contains("mitgeliefert"));
        for bad in ["../mine", "/etc/passwd", "mine.json", "", "A"] {
            assert!(load(bad, d).is_err(), "{bad:?}");
        }
        assert!(load("fehlt", d).unwrap_err().contains("nicht gefunden"));
        std::fs::remove_dir_all(&dir).unwrap();
    }
}
