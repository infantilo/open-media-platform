//! Vom Gerätebaum zum Mischer-Modell. Die Kanal-ID hängt an der **Quelle**, nicht am Faderplatz: ein Fader kann seine
//! Quelle wechseln, und ein Rotlicht am Platz würde dann das falsche Mikrofon melden.

use std::collections::BTreeMap;

use serde_json::{Value, json};

use crate::tree::Tree;

/// Gerät „aus“ und unterste Stellung in der Plattform.
pub const DEVICE_OFF_DB: f64 = -160.0;
pub const PLATFORM_OFF_DB: f64 = -60.0;

/// Woher „auf Sendung“ kommt.
#[derive(Clone, Debug, PartialEq, Default)]
pub enum OnAir {
    /// Faderstart des Geräts.
    #[default]
    FaderStart,
    /// Kanal ein und Fader offen.
    OnAndOpen,
    /// Ein Logik-Ausgang (z. B. Rotlicht) und der Kanal ist offen.
    Logic(String),
}

impl OnAir {
    pub fn parse(s: &str) -> Option<OnAir> {
        match s {
            "faderstart" => Some(OnAir::FaderStart),
            "onFader" => Some(OnAir::OnAndOpen),
            _ => s.strip_prefix("logic:").filter(|id| !id.is_empty() && id.len() <= 16 && id.chars().all(|c| c.is_ascii_alphanumeric())).map(|id| OnAir::Logic(id.to_string())),
        }
    }

    pub fn name(&self) -> String {
        match self {
            OnAir::FaderStart => "faderstart".into(),
            OnAir::OnAndOpen => "onFader".into(),
            OnAir::Logic(id) => format!("logic:{id}"),
        }
    }
}

#[derive(Clone, Debug, PartialEq)]
pub struct Channel {
    pub id: String,
    pub label: String,
    /// Faderplatz; `None` = Quelle liegt auf keinem Fader (nicht bedienbar).
    pub strip: Option<String>,
    pub gain_db: f64,
    pub mute: bool,
    pub pfl: bool,
    pub on_air: bool,
}

impl Channel {
    pub fn to_json(&self) -> Value {
        json!({"id": self.id, "label": self.label, "strip": self.strip, "gainDb": self.gain_db, "mute": self.mute, "pfl": self.pfl,
               "onAir": self.on_air, "assigned": self.strip.is_some(), "source": self.id})
    }
}

pub fn faders_path(mixer: u32) -> String {
    format!("/audio/mixers/{mixer}/faders")
}

/// Einmal gesehene Quellen (ID → Name) bleiben bekannt, auch wenn ihr Fader inzwischen etwas anderes führt.
pub fn channels(tree: &Tree, mixer: u32, on_air: &OnAir, known: &mut BTreeMap<String, String>) -> Vec<Channel> {
    let base = faders_path(mixer);
    let logic_on = match on_air {
        OnAir::Logic(id) => tree.bool(&format!("/control/logics/{id}/value")),
        _ => None,
    };
    let mut out: Vec<Channel> = Vec::new();
    for strip in tree.children(&base) {
        let at = |leaf: &str| format!("{base}/{strip}/{leaf}");
        let Some(source) = tree.get(&at("sourceid")).and_then(Value::as_i64).filter(|s| *s > 0) else { continue };
        let id = format!("s{source}");
        // Dieselbe Quelle auf zwei Fadern: der erste zählt.
        if out.iter().any(|c| c.id == id) {
            continue;
        }
        let device_db = tree.f64(&at("fader")).unwrap_or(DEVICE_OFF_DB);
        let on = tree.bool(&at("on")).unwrap_or(false);
        let open = on && device_db > PLATFORM_OFF_DB;
        let label = [at("label"), at("_defaultlabel")].iter().find_map(|p| tree.str(p).filter(|s| !s.is_empty())).unwrap_or(&id).to_string();
        known.insert(id.clone(), label.clone());
        out.push(Channel {
            id,
            label,
            strip: Some(strip.to_string()),
            gain_db: device_db.max(PLATFORM_OFF_DB),
            mute: !on,
            pfl: tree.bool(&at("pfl1")).unwrap_or(false),
            on_air: match on_air {
                OnAir::FaderStart => tree.bool(&at("_faderstart")).unwrap_or(false),
                OnAir::OnAndOpen => open,
                OnAir::Logic(_) => open && logic_on == Some(true),
            },
        });
    }
    for (id, label) in known.iter() {
        if !out.iter().any(|c| c.id == *id) {
            out.push(Channel { id: id.clone(), label: label.clone(), strip: None, gain_db: PLATFORM_OFF_DB, mute: true, pfl: false, on_air: false });
        }
    }
    out
}

/// Logik-Einträge des Geräts (`id`, Name, Pfad, Zustand).
pub fn logics(tree: &Tree) -> Vec<Value> {
    tree.children("/control/logics")
        .into_iter()
        .map(|id| {
            let at = |leaf: &str| format!("/control/logics/{id}/{leaf}");
            json!({"id": id, "name": tree.str(&at("_name")).unwrap_or(id), "path": tree.str(&at("_path")).unwrap_or(""), "value": tree.bool(&at("value"))})
        })
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    fn tree() -> Tree {
        let mut t = Tree::default();
        t.replace(&faders_path(0), json!({
            "0": {"sourceid": 7, "label": "Mod", "fader": 0.0, "on": true, "_faderstart": true},
            "1": {"sourceid": 9, "label": "", "_defaultlabel": "Tel", "fader": -160.0, "on": true},
            "2": {"sourceid": 0, "label": "leer"}
        }));
        t
    }

    #[test]
    fn channel_follows_the_source_not_the_strip() {
        let mut t = tree();
        let mut known = BTreeMap::new();
        let c = channels(&t, 0, &OnAir::FaderStart, &mut known);
        assert_eq!(c.len(), 2);
        assert_eq!((c[0].id.as_str(), c[0].on_air, c[0].strip.as_deref()), ("s7", true, Some("0")));
        assert_eq!((c[1].label.as_str(), c[1].gain_db, c[1].mute), ("Tel", -60.0, false));
        // Fader 0 bekommt eine andere Quelle.
        t.replace("/audio/mixers/0/faders/0/sourceid", json!(11));
        t.replace("/audio/mixers/0/faders/0/label", json!("Gast"));
        let c = channels(&t, 0, &OnAir::FaderStart, &mut known);
        let old = c.iter().find(|c| c.id == "s7").unwrap();
        assert_eq!((old.strip.as_deref(), old.on_air, old.label.as_str()), (None, false, "Mod"));
        assert!(c.iter().any(|c| c.id == "s11" && c.on_air));
    }

    #[test]
    fn on_air_sources() {
        let mut t = tree();
        let mut known = BTreeMap::new();
        assert!(channels(&t, 0, &OnAir::OnAndOpen, &mut known)[0].on_air);
        assert!(!channels(&t, 0, &OnAir::OnAndOpen, &mut known)[1].on_air, "Fader zu");
        let logic = OnAir::parse("logic:3").unwrap();
        assert!(!channels(&t, 0, &logic, &mut known)[0].on_air);
        t.replace("/control/logics/3/value", json!(true));
        assert!(channels(&t, 0, &logic, &mut known)[0].on_air);
        assert_eq!(OnAir::parse("logic:"), None);
        assert_eq!(OnAir::parse(&logic.name()), Some(logic));
    }
}
