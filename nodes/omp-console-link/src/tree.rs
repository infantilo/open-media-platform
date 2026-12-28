//! Spiegel des Parameterbaums eines Geräts. Pfade und Wertebereiche kommen immer vom Gerät; nichts ist fest angenommen.

use serde_json::{Map, Value};

/// Größte Tiefe eines Pfads (Schutz vor unsinnigen Eingaben).
const MAX_DEPTH: usize = 32;

fn segments(path: &str) -> impl Iterator<Item = &str> {
    path.split('/').filter(|s| !s.is_empty())
}

#[derive(Debug, Default)]
pub struct Tree {
    root: Value,
}

/// Wertebereich aus `/range/<Pfad>`.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Range {
    pub min: f64,
    pub max: f64,
}

impl Range {
    pub fn clamp(&self, v: f64) -> f64 {
        v.clamp(self.min, self.max)
    }
}

impl Tree {
    pub fn get(&self, path: &str) -> Option<&Value> {
        segments(path).try_fold(&self.root, |node, s| node.get(s))
    }

    pub fn f64(&self, path: &str) -> Option<f64> {
        self.get(path).and_then(Value::as_f64)
    }

    pub fn bool(&self, path: &str) -> Option<bool> {
        self.get(path).and_then(Value::as_bool)
    }

    pub fn str(&self, path: &str) -> Option<&str> {
        self.get(path).and_then(Value::as_str)
    }

    /// Kinder eines Knotens, Zahlen-Schlüssel in Zahlenreihenfolge („2“ vor „10“).
    pub fn children(&self, path: &str) -> Vec<&str> {
        let mut keys: Vec<&str> = self.get(path).and_then(Value::as_object).map(|m| m.keys().map(String::as_str).collect()).unwrap_or_default();
        keys.sort_by_key(|k| (k.parse::<u32>().unwrap_or(u32::MAX), *k));
        keys
    }

    pub fn range(&self, path: &str) -> Option<Range> {
        let base = format!("range/{}", path.trim_start_matches('/'));
        let range = Range { min: self.f64(&format!("{base}/_min"))?, max: self.f64(&format!("{base}/_max"))? };
        (range.min <= range.max).then_some(range)
    }

    /// Antwort eines `get`: ersetzt den Teilbaum (das Gerät hat recht).
    pub fn replace(&mut self, path: &str, value: Value) -> bool {
        if segments(path).count() > MAX_DEPTH {
            return false;
        }
        let mut node = &mut self.root;
        for s in segments(path) {
            if !node.is_object() {
                *node = Value::Object(Map::new());
            }
            node = node.as_object_mut().expect("eben gesetzt").entry(s).or_insert(Value::Null);
        }
        *node = value;
        true
    }

    /// `update`-Meldung: enthält alle Änderungen von der Wurzel aus. Objekte werden vereinigt, alles andere ersetzt.
    pub fn merge(&mut self, changes: Value) {
        merge(&mut self.root, changes);
    }

    pub fn clear(&mut self) {
        self.root = Value::Null;
    }
}

fn merge(into: &mut Value, changes: Value) {
    match changes {
        Value::Object(changes) => {
            if !into.is_object() {
                *into = Value::Object(Map::new());
            }
            let into = into.as_object_mut().expect("eben gesetzt");
            for (k, v) in changes {
                merge(into.entry(k).or_insert(Value::Null), v);
            }
        }
        other => *into = other,
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    #[test]
    fn replace_merge_and_read() {
        let mut t = Tree::default();
        t.replace("/audio/mixers/0/automix/1/", json!({"_active":true,"attmax":12,"attpassive":15,"hold":0,"ratio":1.5,"release":8.5}));
        assert_eq!(t.f64("/audio/mixers/0/automix/1/attmax"), Some(12.0));
        t.replace("/audio/mixers/0/automix/1/hold", json!(42));
        assert_eq!(t.f64("audio/mixers/0/automix/1/hold"), Some(42.0));
        t.merge(json!({"audio": {"levels": {"0": {"_left": -14.2, "_right": -14.2}}}}));
        t.merge(json!({"audio": {"levels": {"0": {"_left": -20.0}}}}));
        assert_eq!(t.f64("/audio/levels/0/_right"), Some(-14.2));
        assert_eq!(t.f64("/audio/levels/0/_left"), Some(-20.0));
        assert_eq!(t.f64("/audio/mixers/0/automix/1/hold"), Some(42.0), "andere Zweige bleiben");
        assert_eq!(t.get("/audio/unknown/0"), None);
    }

    #[test]
    fn numeric_order_and_ranges() {
        let mut t = Tree::default();
        t.replace("/audio/mixers/0/faders", json!({"10": {}, "2": {}, "0": {}}));
        assert_eq!(t.children("/audio/mixers/0/faders"), ["0", "2", "10"]);
        t.replace("/range/audio/mixers/0/faders/0/params/gain/gain", json!({"_min": 0, "_max": 84, "_step": 1, "_unit": "dB"}));
        let r = t.range("/audio/mixers/0/faders/0/params/gain/gain").unwrap();
        assert_eq!((r.clamp(100.0), r.clamp(-1.0)), (84.0, 0.0));
        assert_eq!(t.range("/audio/mixers/0/faders/1/params/gain/gain"), None);
        assert!(!t.replace(&"/a".repeat(40), json!(1)));
    }
}
