//! Gespeicherter Zustand (`/state`): Layout, Reserve, Kette, Presets. Maßgeblich ist der undurchsichtige Zustand
//! (`blob`) des Plugins; `params` ist die lesbare Zugabe und Rückfall für Plugins ohne Zustand, `unsaved` sind Werte,
//! die seit dem letzten `blob` gesetzt wurden.

use std::collections::BTreeMap;

use omp_plugin_ipc::MAX_CHAIN;
use omp_plugin_ipc::proto::SlotSpec;
use serde::{Deserialize, Serialize};

pub const MAX_BLOB_BASE64: usize = (8 << 20) * 4 / 3 + 4;
pub const RESERVE_DEFAULT: u32 = 2400;
pub const RESERVE_MIN: u32 = 960;
pub const RESERVE_MAX: u32 = 24_000;

pub const LAYOUTS: &[(&str, &[&str])] = &[
    ("mono", &["M"]),
    ("stereo", &["L", "R"]),
    ("5.1", &["L", "R", "C", "LFE", "Ls", "Rs"]),
    ("7.1", &["L", "R", "C", "LFE", "Ls", "Rs", "Lrs", "Rrs"]),
    ("5.1.4", &["L", "R", "C", "LFE", "Ls", "Rs", "Ltf", "Rtf", "Ltr", "Rtr"]),
    ("7.1.4", &["L", "R", "C", "LFE", "Ls", "Rs", "Lrs", "Rrs", "Ltf", "Rtf", "Ltr", "Rtr"]),
];

pub fn channel_names(layout: &str) -> &'static [&'static str] {
    LAYOUTS.iter().find(|(n, _)| *n == layout).map_or(LAYOUTS[1].1, |(_, c)| c)
}

#[derive(Clone, Debug, Default, Serialize, Deserialize, PartialEq)]
#[serde(default, rename_all = "camelCase")]
pub struct ChainEntry {
    /// Zur Laufzeit vergebene Nummer (nicht gespeichert).
    #[serde(skip)]
    pub uid: u64,
    pub format: String,
    pub file: String,
    pub id: String,
    pub name: String,
    pub plugin_version: String,
    pub bypass: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub blob: Option<String>,
    pub params: BTreeMap<u32, f64>,
    #[serde(skip_serializing_if = "BTreeMap::is_empty")]
    pub unsaved: BTreeMap<u32, f64>,
}

impl ChainEntry {
    /// Auftrag an den Worker. `refused`: nicht ladbar — der Platz bleibt durchgeschaltet, der Eintrag unverändert.
    pub fn spec(&self, refused: bool) -> SlotSpec {
        if refused {
            return SlotSpec::default();
        }
        let params = if self.blob.is_some() {
            self.unsaved.clone()
        } else {
            self.params.iter().chain(&self.unsaved).map(|(&k, &v)| (k, v)).collect()
        };
        SlotSpec { path: self.file.clone(), id: self.id.clone(), bypass: self.bypass, blob: self.blob.clone(), params }
    }
}

#[derive(Clone, Debug, Serialize, Deserialize, PartialEq)]
#[serde(default)]
pub struct Settings {
    pub layout: String,
    /// Samples; die Gesamtverzögerung des Nodes.
    pub reserve: u32,
    /// Ganze Kette umgehen.
    pub bypass: bool,
    pub chain: Vec<ChainEntry>,
}

impl Default for Settings {
    fn default() -> Self {
        Self { layout: "stereo".into(), reserve: RESERVE_DEFAULT, bypass: false, chain: Vec::new() }
    }
}

pub fn check_chain(chain: &[ChainEntry]) -> Result<(), String> {
    if chain.len() > MAX_CHAIN {
        return Err(format!("höchstens {MAX_CHAIN} Plugins je Kette"));
    }
    for e in chain {
        if crate::catalog::format_of(&e.file) != Some(e.format.as_str()) {
            return Err(format!("Plugin-Format „{}“ wird nicht unterstützt", e.format));
        }
        if e.file.is_empty() || e.file.len() > 4096 || e.id.is_empty() || e.id.len() > 512 || e.name.len() > 512 || e.plugin_version.len() > 128 {
            return Err("Plugin-Angaben fehlen oder sind zu lang".into());
        }
        if e.blob.as_ref().is_some_and(|b| b.len() > MAX_BLOB_BASE64) {
            return Err(format!("Zustand von „{}“ größer als 8 MiB", e.name));
        }
        if e.params.len() > 2000 || e.unsaved.len() > 2000 || e.params.values().chain(e.unsaved.values()).any(|v| !v.is_finite()) {
            return Err(format!("Parameter von „{}“ ungültig", e.name));
        }
    }
    Ok(())
}

impl Settings {
    pub fn check(&self) -> Result<(), String> {
        if !LAYOUTS.iter().any(|(n, _)| *n == self.layout) {
            return Err(format!("Layout „{}“ gibt es nicht", self.layout));
        }
        if !(RESERVE_MIN..=RESERVE_MAX).contains(&self.reserve) {
            return Err(format!("Reserve {RESERVE_MIN}…{RESERVE_MAX} Samples"));
        }
        check_chain(&self.chain)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn entry() -> ChainEntry {
        ChainEntry { format: "clap".into(), file: "/p/a.clap".into(), id: "a".into(), params: [(1, 0.5)].into(), ..Default::default() }
    }

    #[test]
    fn state_round_trips_exactly() {
        let s = Settings { chain: vec![ChainEntry { blob: Some("AAAA".into()), ..entry() }], ..Default::default() };
        let text = serde_json::to_string(&s).unwrap();
        assert_eq!(serde_json::from_str::<Settings>(&text).unwrap(), s);
        s.check().unwrap();
    }

    #[test]
    fn blob_wins_over_readable_params() {
        let mut e = entry();
        assert_eq!(e.spec(false).params.len(), 1);
        e.blob = Some("AAAA".into());
        assert!(e.spec(false).params.is_empty());
        assert!(e.spec(true).path.is_empty());
    }

    #[test]
    fn bad_values_are_rejected() {
        for s in [
            Settings { layout: "9.9".into(), ..Default::default() },
            Settings { reserve: 10, ..Default::default() },
            Settings { chain: vec![entry(); 9], ..Default::default() },
            Settings { chain: vec![ChainEntry { format: "vst2".into(), ..entry() }], ..Default::default() },
        ] {
            assert!(s.check().is_err(), "{s:?}");
        }
    }
}
