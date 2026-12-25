//! Bedienwerte des Nodes an einer Stelle: Name, Grenzen, Vorgabe. Beschreibung (`/descriptor.json`), Prüfung, Sicherung
//! (`/state`) und Voreinstellungen leiten sich daraus ab.

use std::collections::BTreeMap;

use serde_json::{Map, Value, json};

use crate::key::{KeyColor, KeyParams, Plate};
use crate::screen::{self, SCREENS};
use crate::track::Lens;

pub enum Kind {
    Num(f64, f64, f64, Option<&'static str>),
    Enum(&'static [&'static str]),
    /// Freier Text (Bildname) mit Vorgabe.
    Text(&'static str),
    /// Vier Ecken `x,y;…` als Bruchteile; leer = automatisch.
    Corners,
}
use Kind::{Corners, Enum, Num, Text};

const PCT: Option<&str> = Some("%");

#[rustfmt::skip]
pub const TABLE: &[(&str, Kind)] = &[
    ("mode", Enum(&["chroma", "person", "bypass"])),
    ("key.y", Num(64.0, 940.0, 460.0, None)),
    ("key.cb", Num(64.0, 960.0, 340.0, None)),
    ("key.cr", Num(64.0, 960.0, 330.0, None)),
    ("key.tolerance", Num(0.0, 100.0, 35.0, PCT)),
    ("key.softness", Num(2.0, 100.0, 80.0, PCT)),
    ("key.spill", Num(0.0, 100.0, 100.0, PCT)),
    ("key.spillRange", Num(30.0, 175.0, 165.0, Some("°"))),
    ("key.shadow", Num(0.0, 100.0, 50.0, PCT)),
    ("key.range", Num(30.0, 170.0, 120.0, Some("°"))),
    ("matte.quality", Enum(&["half", "full"])),
    ("matte.smooth", Num(0.0, 3.0, 1.0, None)),
    ("crop.left", Num(0.0, 100.0, 0.0, PCT)),
    ("crop.right", Num(0.0, 100.0, 0.0, PCT)),
    ("crop.top", Num(0.0, 100.0, 0.0, PCT)),
    ("crop.bottom", Num(0.0, 100.0, 0.0, PCT)),
    ("person.every", Num(0.0, 4.0, 0.0, Some("frames"))),
    ("person.softness", Num(10.0, 100.0, 50.0, PCT)),
    ("person.shrink", Num(0.0, 100.0, 30.0, PCT)),
    ("background.image", Text("builtin:skyline")),
    ("background.blur", Num(0.0, 100.0, 15.0, PCT)),
    ("background.depth", Num(0.0, 100.0, 100.0, PCT)),
    ("background.floor", Num(10.0, 100.0, 100.0, PCT)),
    ("set.image", Text("builtin:window")),
    ("set.depth", Num(0.0, 100.0, 45.0, PCT)),
    ("set.floor", Num(10.0, 100.0, 78.0, PCT)),
    ("front.image", Text("")),
    ("front.depth", Num(0.0, 100.0, 30.0, PCT)),
    ("screen1.color", Enum(&["off", "green", "blue", "free"])),
    ("screen1.tolerance", Num(0.0, 100.0, 50.0, PCT)),
    ("screen1.corners", Corners),
    ("screen1.fit", Enum(&["cover", "stretch"])),
    ("screen2.color", Enum(&["off", "green", "blue", "free"])),
    ("screen2.tolerance", Num(0.0, 100.0, 50.0, PCT)),
    ("screen2.corners", Corners),
    ("screen2.fit", Enum(&["cover", "stretch"])),
    ("scene.margin", Num(0.0, 50.0, 20.0, PCT)),
    ("camera.source", Enum(&["manual", "drift", "person", "tracking", "image"])),
    ("camera.x", Num(-100.0, 100.0, 0.0, PCT)),
    ("camera.y", Num(-100.0, 100.0, 0.0, PCT)),
    ("camera.zoom", Num(100.0, 300.0, 100.0, PCT)),
    ("camera.time", Num(0.0, 20.0, 1.5, Some("s"))),
    ("camera.amount", Num(0.0, 100.0, 50.0, PCT)),
    ("camera.period", Num(5.0, 120.0, 30.0, Some("s"))),
    ("tracking.port", Num(1024.0, 65535.0, 40000.0, None)),
    ("tracking.camera", Num(0.0, 255.0, 0.0, None)),
    ("tracking.delayMs", Num(0.0, 1000.0, 80.0, Some("ms"))),
    ("tracking.fovWide", Num(1.0, 150.0, 60.0, Some("°"))),
    ("tracking.fovTele", Num(1.0, 150.0, 5.0, Some("°"))),
    ("tracking.rawWide", Num(0.0, 16777215.0, 0.0, None)),
    ("tracking.rawTele", Num(0.0, 16777215.0, 16384.0, None)),
    ("tracking.distance", Num(0.3, 100.0, 3.0, Some("m"))),
];

/// Längster Bildname.
const MAX_TEXT: usize = 300;
const MAX_PRESETS: usize = 64;

#[derive(Clone, Debug)]
pub struct Settings {
    values: BTreeMap<&'static str, Value>,
    pub plate: Option<std::sync::Arc<Plate>>,
}

impl Default for Settings {
    fn default() -> Self {
        let values = TABLE
            .iter()
            .map(|(n, k)| {
                (*n, match k {
                    Num(_, _, d, _) => json!(d),
                    Enum(v) => json!(v[0]),
                    Text(d) => json!(d),
                    Corners => json!(""),
                })
            })
            .collect();
        Settings { values, plate: None }
    }
}

impl Settings {
    pub fn get(&self, name: &str) -> Option<&Value> {
        self.values.get(name)
    }
    pub fn num(&self, name: &str) -> f32 {
        self.values.get(name).and_then(Value::as_f64).unwrap_or(0.0) as f32
    }
    pub fn text(&self, name: &str) -> &str {
        self.values.get(name).and_then(Value::as_str).unwrap_or("")
    }

    /// Setzt einen Wert. Fehler: unbekannter Name, falscher Typ, außerhalb der Grenzen. `Ok(false)` = unverändert.
    pub fn set(&mut self, name: &str, value: &Value) -> Result<bool, String> {
        let (name, kind) = TABLE.iter().find(|(n, _)| *n == name).ok_or_else(|| format!("{name}: unbekannt"))?;
        let v = match kind {
            Num(lo, hi, _, _) => {
                let v = value.as_f64().filter(|v| (*lo..=*hi).contains(v)).ok_or_else(|| format!("{name}: Zahl von {lo} bis {hi} erwartet"))?;
                json!(v)
            }
            Enum(all) => json!(value.as_str().filter(|v| all.contains(v)).ok_or_else(|| format!("{name}: einer von {all:?} erwartet"))?),
            Text(_) => json!(value.as_str().map(str::trim).filter(|v| v.len() <= MAX_TEXT).ok_or_else(|| format!("{name}: Text erwartet"))?),
            Corners => {
                let v = value.as_str().map(str::trim).filter(|v| v.len() <= MAX_TEXT).ok_or_else(|| format!("{name}: Text erwartet"))?;
                if !v.is_empty() {
                    screen::parse_quad(v).map_err(|e| format!("{name}: {e}"))?;
                }
                json!(v)
            }
        };
        Ok(self.values.insert(name, v.clone()) != Some(v))
    }

    pub fn to_json(&self) -> Value {
        let mut m: Map<String, Value> = self.values.iter().map(|(k, v)| (k.to_string(), v.clone())).collect();
        m.insert("plate".into(), self.plate.as_ref().map_or(Value::Null, |p| p.to_json()));
        Value::Object(m)
    }
    /// Übernimmt alles Gültige (auch aus älteren oder neueren Ständen); Fehlendes bleibt, wie es ist.
    pub fn merge(&mut self, v: &Value) {
        for (k, v) in v.as_object().into_iter().flatten() {
            if k == "plate" {
                self.plate = Plate::from_json(v).map(std::sync::Arc::new);
            } else if let Err(e) = self.set(k, v) {
                eprintln!("omp-virtual-studio: gesicherter Wert übergangen: {e}");
            }
        }
    }

    /// Die eingeschalteten Monitorflächen.
    pub fn screens(&self) -> [Option<screen::Spec>; SCREENS] {
        std::array::from_fn(|i| {
            let name = |n: &str| format!("screen{}.{n}", i + 1);
            let color = match self.text(&name("color")) {
                "green" => screen::Color::Green,
                "blue" => screen::Color::Blue,
                "free" => screen::Color::Free,
                _ => return None,
            };
            Some(screen::Spec {
                color,
                tolerance: self.num(&name("tolerance")) / 100.0,
                corners: screen::parse_quad(self.text(&name("corners"))).ok(),
                cover: self.text(&name("fit")) != "stretch",
            })
        })
    }

    pub fn key(&self) -> KeyParams {
        let p = |n: &str| self.num(n) / 100.0;
        KeyParams {
            color: KeyColor { y: self.num("key.y"), cb: self.num("key.cb"), cr: self.num("key.cr") },
            tolerance: p("key.tolerance"),
            softness: p("key.softness"),
            spill: p("key.spill"),
            shadow: p("key.shadow"),
            range_deg: self.num("key.range"),
            spill_deg: self.num("key.spillRange"),
        }
    }
    pub fn set_key_color(&mut self, c: KeyColor) {
        for (n, v) in [("key.y", c.y), ("key.cb", c.cb), ("key.cr", c.cr)] {
            let _ = self.set(n, &json!((v.clamp(64.0, 940.0) as f64 * 10.0).round() / 10.0));
        }
    }
    pub fn lens(&self) -> Lens {
        Lens {
            fov_wide: self.num("tracking.fovWide"),
            fov_tele: self.num("tracking.fovTele"),
            raw_wide: self.num("tracking.rawWide"),
            raw_tele: self.num("tracking.rawTele"),
            distance: self.num("tracking.distance"),
        }
    }
}

/// Benannte Voreinstellungen (vollständige Stände, samt Wandaufnahme).
#[derive(Default)]
pub struct Presets(pub BTreeMap<String, Value>);

impl Presets {
    pub fn save(&mut self, name: &str, s: &Settings) -> Result<(), String> {
        let name = name.trim();
        if name.is_empty() || name.chars().count() > 40 {
            return Err("Name mit 1 bis 40 Zeichen nötig".into());
        }
        if self.0.len() >= MAX_PRESETS && !self.0.contains_key(name) {
            return Err(format!("höchstens {MAX_PRESETS} Voreinstellungen"));
        }
        self.0.insert(name.to_string(), s.to_json());
        Ok(())
    }
    pub fn from_json(v: &Value) -> Presets {
        Presets(v.as_object().into_iter().flatten().take(MAX_PRESETS).filter(|(_, v)| v.is_object()).map(|(k, v)| (k.clone(), v.clone())).collect())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn grenzen_und_typen() {
        let mut s = Settings::default();
        assert_eq!(s.set("key.tolerance", &json!(50)), Ok(true));
        assert_eq!(s.set("key.tolerance", &json!(50.0)), Ok(false));
        for (n, v) in [("key.tolerance", json!(101)), ("key.tolerance", json!("x")), ("mode", json!("luma")), ("gibtsnicht", json!(1)), ("set.image", json!("x".repeat(400)))] {
            assert!(s.set(n, &v).is_err(), "{n} {v}");
        }
    }

    #[test]
    fn sicherung_ist_vollstaendig_und_vertraegt_unbekanntes() {
        let mut s = Settings::default();
        s.set("camera.x", &json!(-30)).unwrap();
        s.set("mode", &json!("person")).unwrap();
        s.plate = Some(std::sync::Arc::new(Plate { color: KeyColor::default(), cells: vec![(300.0, 200.0); crate::key::PLATE_W * crate::key::PLATE_H] }));
        let mut doc = s.to_json();
        assert_eq!(doc.as_object().unwrap().len(), TABLE.len() + 1);
        doc["neu"] = json!(1);
        doc["key.spill"] = json!("kaputt");
        let mut t = Settings::default();
        t.merge(&doc);
        assert_eq!((t.num("camera.x"), t.text("mode")), (-30.0, "person"));
        assert_eq!((t.num("key.spill"), t.plate == s.plate), (100.0, true));
        let mut p = Presets::default();
        p.save(" A ", &s).unwrap();
        assert!(p.save("", &s).is_err());
        assert!(Presets::from_json(&json!(p.0)).0.contains_key("A"));
    }
}
