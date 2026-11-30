//! Parameterwerte im Betrieb (110.4). Ein Wert wird **erst geprüft** (Typ und Bereich der Vorlage, dann Bereich des Elements
//! an einer ruhenden Probe-Pipeline), dann gemerkt und an die laufende Pipeline gegeben. Lässt sich die Eigenschaft nicht im
//! Betrieb ändern, verlangt [`Live::set`] einen Neuaufbau. Die gemerkten Werte gelten für jeden weiteren Aufbau.
//!
//! Über Stop/Start sichert der Orchestrator die schreibbaren Parameter und setzt sie wieder (wie bei allen Nodes ohne
//! `/state`); der Node selbst speichert nichts.

use std::sync::Mutex;

use gstreamer as gst;
use gstreamer::prelude::*;
use serde_json::{Map, Value};

use crate::allow::{self, Allowlist};
use crate::build::{self, Violation};
use crate::template::{Checked, Param, Setting};

#[derive(Debug, PartialEq, Eq)]
pub enum Reject {
    Unknown,
    Invalid(String),
}

struct State {
    values: Map<String, Value>,
    /// Die laufende Pipeline, falls eine läuft.
    current: Option<gst::Pipeline>,
}

pub struct Live {
    checked: Checked,
    /// Ruhende Pipeline der Vorlage (Zustand `NULL`), nur zum Prüfen von Werten.
    probe: gst::Pipeline,
    state: Mutex<State>,
}

impl Live {
    /// Prüft die Startwerte (ergänzt Voreinstellungen) und baut die Probe-Pipeline. Braucht `gst::init()`.
    pub fn new(
        checked: Checked,
        mut values: Map<String, Value>,
        allow: &Allowlist,
    ) -> Result<Live, String> {
        let settings = checked.settings(&values)?;
        let (probe, _) = build::build(&checked, &settings, allow)?;
        for p in &checked.template.params {
            if let Some(d) = &p.default {
                values.entry(p.name.clone()).or_insert_with(|| d.clone());
            }
        }
        Ok(Live {
            checked,
            probe,
            state: Mutex::new(State {
                values,
                current: None,
            }),
        })
    }

    pub fn params(&self) -> &[Param] {
        &self.checked.template.params
    }

    pub fn value(&self, name: &str) -> Option<Value> {
        self.state
            .lock()
            .expect("lock poisoned")
            .values
            .get(name)
            .cloned()
    }

    /// Baut eine Pipeline mit den aktuellen Werten und merkt sie als laufend. Die Sperre bleibt dabei gehalten, damit kein
    /// gleichzeitig gesetzter Wert verloren geht.
    pub fn start(&self, allow: &Allowlist) -> Result<(gst::Pipeline, Violation), String> {
        let mut state = self.state.lock().expect("lock poisoned");
        let settings = self.checked.settings(&state.values)?;
        let (pipeline, violation) = build::build(&self.checked, &settings, allow)?;
        state.current = Some(pipeline.clone());
        Ok((pipeline, violation))
    }

    /// Die laufende Pipeline wird abgebaut.
    pub fn retire(&self) {
        self.state.lock().expect("lock poisoned").current = None;
    }

    /// Setzt einen Parameter. `Ok(true)`: die laufende Pipeline muss dafür neu aufgebaut werden.
    pub fn set(&self, name: &str, value: Value) -> Result<bool, Reject> {
        let p = self
            .params()
            .iter()
            .find(|p| p.name == name)
            .ok_or(Reject::Unknown)?;
        let text = p.kind.check(&value).map_err(Reject::Invalid)?;
        let (element, property) = p.target.split_once('.').expect("in check() geprüft");
        if allow::forbidden_setting(property, &text) {
            return Err(Reject::Invalid(
                "Passphrasen sind hier nicht erlaubt".into(),
            ));
        }
        let setting = Setting {
            element: element.to_string(),
            property: property.to_string(),
            value: text,
        };
        let mut state = self.state.lock().expect("lock poisoned");
        if state
            .values
            .get(name)
            .and_then(|old| p.kind.check(old).ok())
            .as_deref()
            == Some(setting.value.as_str())
        {
            return Ok(false); // unverändert, z. B. beim Wiederherstellen eines gesicherten Zustands
        }
        build::apply(&self.probe, &setting).map_err(Reject::Invalid)?;
        state.values.insert(name.to_string(), value);
        let Some(current) = &state.current else {
            return Ok(false);
        };
        let live = p.live.unwrap_or_else(|| {
            current
                .by_name(element)
                .and_then(|e| e.find_property(property))
                .is_some_and(|spec| {
                    spec.flags()
                        .intersects(gst::PARAM_FLAG_CONTROLLABLE | gst::PARAM_FLAG_MUTABLE_PLAYING)
                })
        });
        Ok(!live || build::apply(current, &setting).is_err())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::template::Template;
    use serde_json::json;

    fn live(values: Value) -> Live {
        gst::init().unwrap();
        let json = include_str!("../templates/test-pattern.json");
        let allow = Allowlist::builtin();
        let checked = Template::from_json(json).unwrap().check(&allow).unwrap();
        Live::new(checked, values.as_object().unwrap().clone(), &allow).unwrap()
    }

    fn property(p: &gst::Pipeline, element: &str, name: &str) -> String {
        p.by_name(element)
            .unwrap()
            .property_value(name)
            .serialize()
            .unwrap()
            .to_string()
    }

    #[test]
    fn values_reach_the_running_and_every_later_pipeline() {
        let l = live(json!({"pattern": "ball"}));
        assert_eq!(
            l.value("frequency"),
            Some(json!(1000)),
            "Voreinstellung ist lesbar"
        );
        assert_eq!(
            l.set("frequency", json!(500)),
            Ok(false),
            "ohne laufende Pipeline nur merken"
        );
        let (p, _) = l.start(&Allowlist::builtin()).unwrap();
        assert_eq!(property(&p, "tone", "freq"), "500");
        assert_eq!(
            l.set("frequency", json!(700)),
            Ok(false),
            "steuerbar: im Betrieb"
        );
        assert_eq!(property(&p, "tone", "freq"), "700");
        assert_eq!(
            l.set("pattern", json!("snow")),
            Ok(false),
            "Vorlage sagt live"
        );
        assert_eq!(property(&p, "video", "pattern"), "snow");
        l.retire();
        let (next, _) = l.start(&Allowlist::builtin()).unwrap();
        assert_eq!(property(&next, "tone", "freq"), "700");
        assert_eq!(property(&next, "video", "pattern"), "snow");
    }

    #[test]
    fn rejected_values_change_nothing() {
        let l = live(json!({}));
        let (p, _) = l.start(&Allowlist::builtin()).unwrap();
        for (name, v) in [
            ("frequency", json!(5)),
            ("frequency", json!("laut")),
            ("pattern", json!("circular")),
        ] {
            assert!(matches!(l.set(name, v), Err(Reject::Invalid(_))), "{name}");
        }
        assert_eq!(l.set("nix", json!(1)), Err(Reject::Unknown));
        assert_eq!(l.value("frequency"), Some(json!(1000)));
        assert_eq!(property(&p, "tone", "freq"), "1000");
    }

    #[test]
    fn property_without_live_flag_asks_for_a_rebuild() {
        gst::init().unwrap();
        let allow = Allowlist::builtin();
        let checked = Template::from_json(include_str!("../templates/rtp-audio-out.json"))
            .unwrap()
            .check(&allow)
            .unwrap();
        let l = Live::new(checked, Map::new(), &allow).unwrap();
        assert_eq!(
            l.set("port", json!(6000)),
            Ok(false),
            "nichts läuft: nichts neu aufzubauen"
        );
        let _running = l.start(&allow).unwrap();
        assert_eq!(l.set("port", json!(6000)), Ok(false), "gleicher Wert");
        assert_eq!(l.set("port", json!(6002)), Ok(true));
        assert_eq!(l.value("port"), Some(json!(6002)));
    }
}
