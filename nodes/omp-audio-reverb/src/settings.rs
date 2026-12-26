//! Parameter des Halls (§7): ein flaches, speicherbares Dokument. Jeder Parameter wird einzeln
//! gesetzt und dabei geprüft; Presets und `/state` sichern dasselbe Dokument.

use omp_reverb_dsp::layout::Layout;
use omp_reverb_dsp::room::Room;
use serde::{Deserialize, Serialize};
use serde_json::Value;

use crate::proc::{MAX_PREDELAY_MS, Tone};
use crate::room::{Source, preset, valid_id};

#[derive(Debug, Clone, Copy, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum Mode {
    Insert,
    Send,
}

#[derive(Debug, Clone, Copy, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum SourceKind {
    Room,
    File,
}

/// Kennung eines selbst gerechneten Raums (`room.config`).
pub const CUSTOM: &str = "custom";

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct Settings {
    pub mode: Mode,
    pub wet_db: f32,
    pub dry_db: f32,
    pub predelay_ms: f32,
    pub low_cut_hz: f32,
    pub high_cut_hz: f32,
    pub width: f32,
    pub source: SourceKind,
    pub ir: String,
    #[serde(rename = "room.config")]
    pub room_config: String,
    #[serde(rename = "layout.in")]
    pub layout_in: Layout,
    #[serde(rename = "layout.out")]
    pub layout_out: Layout,
    pub ir_length_s: f32,
    pub bypass: bool,
}

impl Default for Settings {
    fn default() -> Self {
        let t = Tone::default();
        Self {
            mode: Mode::Insert,
            wet_db: t.wet_db,
            dry_db: t.dry_db,
            predelay_ms: t.predelay_ms,
            low_cut_hz: t.low_cut_hz,
            high_cut_hz: t.high_cut_hz,
            width: 100.0,
            source: SourceKind::Room,
            ir: "studio".into(),
            room_config: String::new(),
            layout_in: Layout::Stereo,
            layout_out: Layout::Stereo,
            ir_length_s: 10.0,
            bypass: false,
        }
    }
}

/// (Name, Minimum, Maximum, Einheit) der Zahlenparameter.
pub const NUMBERS: [(&str, f64, f64, &str); 7] = [
    ("wetDb", -90.0, 12.0, "dB"),
    ("dryDb", -90.0, 6.0, "dB"),
    ("predelayMs", 0.0, MAX_PREDELAY_MS as f64, "ms"),
    ("lowCutHz", 20.0, 1000.0, "Hz"),
    ("highCutHz", 1000.0, 20_000.0, "Hz"),
    ("width", 0.0, 150.0, "%"),
    ("irLengthS", 0.1, 10.0, "s"),
];

pub const ENUMS: [(&str, &[&str]); 4] =
    [("mode", &["insert", "send"]), ("source", &["room", "file"]), ("layout.in", &["mono", "stereo", "5.1"]), ("layout.out", &["mono", "stereo", "5.1"])];

impl Settings {
    pub fn tone(&self) -> Tone {
        Tone {
            send: self.mode == Mode::Send,
            wet_db: self.wet_db,
            dry_db: self.dry_db,
            predelay_ms: self.predelay_ms,
            low_cut_hz: self.low_cut_hz,
            high_cut_hz: self.high_cut_hz,
            width: self.width / 100.0,
            bypass: self.bypass,
        }
    }

    /// Ändert sich eines davon, muss die Impulsantwort neu gebaut werden.
    pub fn ir_differs(&self, other: &Settings) -> bool {
        self.source != other.source
            || self.ir != other.ir
            || (self.ir == CUSTOM && self.room_config != other.room_config)
            || self.ir_length_s != other.ir_length_s
            || self.layout_differs(other)
    }

    pub fn layout_differs(&self, other: &Settings) -> bool {
        self.layout_in != other.layout_in || self.layout_out != other.layout_out
    }

    pub fn room(&self) -> Result<Room, String> {
        if self.ir == CUSTOM {
            let room: Room = serde_json::from_str(&self.room_config).map_err(|e| format!("Raum: {e}"))?;
            room.validate()?;
            Ok(room)
        } else {
            preset(&self.ir).ok_or_else(|| format!("Werksraum „{}“ gibt es nicht", self.ir))
        }
    }

    pub fn ir_source(&self, dir: &std::path::Path) -> Result<Source, String> {
        Ok(match self.source {
            SourceKind::Room => Source::Room(Box::new(self.room()?)),
            SourceKind::File => Source::File(crate::room::file_path(dir, &self.ir)?),
        })
    }

    pub fn get(&self, name: &str) -> Option<Value> {
        serde_json::to_value(self).ok()?.get(name).cloned()
    }

    /// Neuer Stand mit geändertem Parameter; `Err` mit Grund, `Ok(None)` = unbekannt.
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
        // Raum auch als Objekt annehmen.
        let value = match value {
            Value::Object(_) if name == "room.config" => Value::String(value.to_string()),
            v => v.clone(),
        };
        doc[name] = value;
        let mut next: Settings = serde_json::from_value(doc).map_err(|e| e.to_string())?;
        if name == "room.config" {
            next.ir = CUSTOM.into();
            next.source = SourceKind::Room;
        }
        next.check()?;
        Ok(Some(next))
    }

    /// Zusammenhänge zwischen Parametern.
    pub fn check(&self) -> Result<(), String> {
        for (name, min, max, unit) in NUMBERS {
            let v = self.get(name).and_then(|v| v.as_f64()).unwrap_or(f64::NAN);
            if !(v >= min - 1e-6 && v <= max + 1e-6) {
                return Err(format!("{name}: {min} bis {max} {unit} erlaubt"));
            }
        }
        if self.layout_in == Layout::Surround51 && self.layout_out != Layout::Surround51 {
            return Err("5.1-Eingang braucht 5.1-Ausgang".into());
        }
        if !valid_id(&self.ir) {
            return Err("ir: nur Buchstaben, Ziffern, - und _".into());
        }
        if self.source == SourceKind::Room {
            self.room()?;
        } else if self.ir == CUSTOM {
            return Err("source=file braucht die ID einer Datei".into());
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    #[test]
    fn values_are_checked() {
        let s = Settings::default();
        assert!(s.check().is_ok());
        assert!(s.with("wetDb", &json!(13)).is_err());
        assert!(s.with("wetDb", &json!("x")).is_err());
        assert!(s.with("mode", &json!("aux")).is_err());
        assert!(s.with("ir", &json!("../etc")).is_err());
        assert!(s.with("ir", &json!("nichtda")).is_err());
        assert!(s.with("layout.in", &json!("5.1")).is_err(), "5.1 → Stereo gibt es nicht");
        assert!(s.with("unbekannt", &json!(1)).unwrap().is_none());
        assert_eq!(s.with("wetDb", &json!(-3)).unwrap().unwrap().wet_db, -3.0);
    }

    #[test]
    fn own_room_selects_custom() {
        let room = preset("hall").unwrap();
        let s = Settings::default().with("room.config", &serde_json::to_value(&room).unwrap()).unwrap().unwrap();
        assert_eq!(s.ir, CUSTOM);
        assert_eq!(s.room().unwrap(), room);
        assert!(s.ir_differs(&Settings::default()));
        assert!(Settings::default().with("room.config", &json!("{}")).is_err());
    }
}
