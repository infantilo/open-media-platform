//! Parameter (§8): ein flaches, speicherbares Dokument; jeder Wert wird beim Setzen geprüft.

use omp_clarity_dsp::{Layout, Mode, Params, StemUse};
use serde::{Deserialize, Serialize};
use serde_json::Value;

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct Settings {
    pub mode: String,
    pub stem_use: String,
    pub strength: String,
    pub target_ld: f32,
    pub max_reduction_db: f32,
    pub max_speech_boost_db: f32,
    pub presence_db: f32,
    pub pause_reduction_db: f32,
    pub layout: String,
    pub output_layout: String,
    pub loudness_match: bool,
    pub language: String,
}

impl Default for Settings {
    fn default() -> Self {
        Self {
            mode: "auto".into(),
            stem_use: "speechAndBackground".into(),
            strength: "clear".into(),
            target_ld: 15.0,
            max_reduction_db: 12.0,
            max_speech_boost_db: 3.0,
            presence_db: 2.0,
            pause_reduction_db: 3.0,
            layout: "stereo".into(),
            output_layout: "same".into(),
            loudness_match: true,
            language: String::new(),
        }
    }
}

pub const NUMBERS: [(&str, f64, f64, &str); 5] = [
    ("targetLd", 5.0, 25.0, "LU"),
    ("maxReductionDb", 0.0, 24.0, "dB"),
    ("maxSpeechBoostDb", 0.0, 6.0, "dB"),
    ("presenceDb", 0.0, 6.0, "dB"),
    ("pauseReductionDb", 0.0, 12.0, "dB"),
];

pub const ENUMS: [(&str, &[&str]); 5] = [
    ("mode", &["auto", "stems", "model", "classic", "bypass"]),
    ("stemUse", &["speechAndBackground", "speechPlusProgramme"]),
    ("strength", &["light", "clear", "strong", "custom"]),
    ("layout", &["mono", "stereo", "5.1"]),
    ("outputLayout", &["same", "stereo"]),
];

fn layout_of(name: &str) -> Layout {
    match name {
        "mono" => Layout::Mono,
        "5.1" => Layout::Surround51,
        _ => Layout::Stereo,
    }
}

impl Settings {
    pub fn input_layout(&self) -> Layout {
        layout_of(&self.layout)
    }

    pub fn out_layout(&self) -> Layout {
        // „stereo“ aus Mono ergäbe keinen Sinn; Mono bleibt Mono.
        match (self.input_layout(), self.output_layout.as_str()) {
            (Layout::Surround51, "stereo") => Layout::Stereo,
            (l, _) => l,
        }
    }

    pub fn params(&self) -> Params {
        Params {
            mode: match self.mode.as_str() {
                "stems" => Mode::Stems,
                "model" => Mode::Model,
                "classic" => Mode::Classic,
                "bypass" => Mode::Bypass,
                _ => Mode::Auto,
            },
            stem_use: if self.stem_use == "speechPlusProgramme" { StemUse::SpeechPlusProgramme } else { StemUse::SpeechAndBackground },
            target_ld: self.target_ld,
            max_reduction_db: self.max_reduction_db,
            max_boost_db: self.max_speech_boost_db,
            presence_db: self.presence_db,
            pause_reduction_db: self.pause_reduction_db,
            shape_speech: self.strength != "light",
            loudness_match: self.loudness_match,
        }
    }

    /// Werte einer Stufe (§3.2): Startwerte für die Hörabnahme, keine Normwerte.
    fn apply_strength(&mut self) {
        let values = match self.strength.as_str() {
            "light" => (10.0, 6.0, 2.0, 0.0),
            "clear" => (15.0, 12.0, 3.0, 2.0),
            "strong" => (20.0, 18.0, 4.0, 4.0),
            _ => return,
        };
        (self.target_ld, self.max_reduction_db, self.max_speech_boost_db, self.presence_db) = values;
    }

    pub fn get(&self, name: &str) -> Option<Value> {
        serde_json::to_value(self).ok()?.get(name).cloned()
    }

    /// Neuer Stand mit geändertem Parameter; `Ok(None)` = unbekannt.
    pub fn with(&self, name: &str, value: &Value) -> Result<Option<Settings>, String> {
        let mut doc = serde_json::to_value(self).map_err(|e| e.to_string())?;
        if doc.get(name).is_none() {
            return Ok(None);
        }
        if let Some((_, min, max, unit)) = NUMBERS.iter().find(|n| n.0 == name) {
            let v = value.as_f64().ok_or("Zahl erwartet")?;
            if !(v >= *min && v <= *max) {
                return Err(format!("{min} bis {max} {unit} erlaubt"));
            }
        }
        if let Some((_, values)) = ENUMS.iter().find(|n| n.0 == name)
            && !value.as_str().is_some_and(|v| values.contains(&v))
        {
            return Err(format!("erlaubt: {}", values.join(", ")));
        }
        if name == "language" && !value.as_str().is_some_and(|v| v.len() <= 35 && v.chars().all(|c| c.is_ascii_alphanumeric() || c == '-')) {
            return Err("Sprachkennung wie de oder de-AT".into());
        }
        doc[name] = value.clone();
        let mut next: Settings = serde_json::from_value(doc).map_err(|e| e.to_string())?;
        if name == "strength" {
            next.apply_strength();
        } else if NUMBERS.iter().any(|n| n.0 == name && n.0 != "pauseReductionDb") {
            next.strength = "custom".into();
        }
        Ok(Some(next))
    }

    pub fn check(&self) -> Result<(), String> {
        let doc = serde_json::to_value(self).map_err(|e| e.to_string())?;
        for (name, min, max, unit) in NUMBERS {
            if !doc[name].as_f64().is_some_and(|v| v >= min && v <= max) {
                return Err(format!("{name}: {min} bis {max} {unit} erlaubt"));
            }
        }
        for (name, values) in ENUMS {
            if !doc[name].as_str().is_some_and(|v| values.contains(&v)) {
                return Err(format!("{name}: erlaubt {}", values.join(", ")));
            }
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    #[test]
    fn strength_sets_values_and_own_values_become_custom() {
        let s = Settings::default().with("strength", &json!("strong")).unwrap().unwrap();
        assert_eq!((s.target_ld, s.max_reduction_db, s.presence_db), (20.0, 18.0, 4.0));
        let s = s.with("targetLd", &json!(12)).unwrap().unwrap();
        assert_eq!(s.strength, "custom");
        assert!(s.with("targetLd", &json!(40)).is_err());
        assert!(s.with("mode", &json!("neural")).is_err(), "unbekannter Weg");
        assert!(s.with("language", &json!("../x")).is_err());
        let light = s.with("strength", &json!("light")).unwrap().unwrap().params();
        assert!(!light.shape_speech && light.presence_db == 0.0);
    }

    #[test]
    fn downmix_only_from_surround() {
        let mut s = Settings { output_layout: "stereo".into(), layout: "mono".into(), ..Settings::default() };
        assert_eq!(s.out_layout(), Layout::Mono);
        s.layout = "5.1".into();
        assert_eq!(s.out_layout(), Layout::Stereo);
    }
}
