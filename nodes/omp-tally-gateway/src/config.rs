//! Einstellungen des Tally-Gateways: Zuordnung Quelle → Anzeige und die Ziele. Wird als JSON gesetzt und gesichert.

use serde::{Deserialize, Serialize};

#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default, deny_unknown_fields)]
pub struct Config {
    pub entries: Vec<Entry>,
    pub outputs: Vec<Output>,
}

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Entry {
    /// Name (Label) des Quell-Nodes, dessen Tally angezeigt wird. Node-IDs wechseln beim Neustart, Namen bleiben.
    pub source: String,
    /// Adresse der Anzeige (V3.1/V4.0: 0…126)
    pub index: u16,
    /// Beschriftung; leer = Name der Quelle
    #[serde(default)]
    pub text: String,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize, Deserialize)]
pub enum Version {
    #[serde(rename = "3.1")]
    V31,
    #[serde(rename = "4.0")]
    V40,
    #[serde(rename = "5.0")]
    V50,
}

#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum Transport {
    #[default]
    Udp,
    Tcp,
}

/// Welche Lampen bei „auf Sendung“ rot werden (V4.0/V5.0).
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum Lamps {
    #[default]
    All,
    Lh,
    Rh,
    Text,
}

fn full() -> u8 {
    3
}

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Output {
    pub host: String,
    pub port: u16,
    pub version: Version,
    #[serde(default)]
    pub transport: Transport,
    /// nur V5.0
    #[serde(default)]
    pub screen: u16,
    #[serde(default = "full")]
    pub brightness: u8,
    #[serde(default)]
    pub lamps: Lamps,
}

pub const MAX_ENTRIES: usize = 512;
pub const MAX_OUTPUTS: usize = 16;

impl Config {
    pub fn validate(&self) -> Result<(), String> {
        if self.entries.len() > MAX_ENTRIES {
            return Err(format!("höchstens {MAX_ENTRIES} Zuordnungen"));
        }
        if self.outputs.len() > MAX_OUTPUTS {
            return Err(format!("höchstens {MAX_OUTPUTS} Ziele"));
        }
        let mut seen = std::collections::HashSet::new();
        for e in &self.entries {
            if e.source.trim().is_empty() {
                return Err("Zuordnung ohne Quelle".into());
            }
            if e.index == u16::MAX {
                return Err("Adresse 65535 ist für „alle“ reserviert".into());
            }
            if !seen.insert(e.index) {
                return Err(format!("Adresse {} ist doppelt vergeben", e.index));
            }
        }
        for o in &self.outputs {
            if o.host.trim().is_empty() || o.port == 0 {
                return Err("Ziel ohne Adresse oder Port".into());
            }
            if o.brightness > 3 {
                return Err("Helligkeit 0…3".into());
            }
            if o.version != Version::V50 {
                if o.transport == Transport::Tcp {
                    return Err("V3.1/V4.0 laufen nur über UDP (ein Paket je Anzeige)".into());
                }
                if let Some(e) = self.entries.iter().find(|e| e.index > crate::tsl::V31_MAX_ADDRESS) {
                    return Err(format!("V3.1/V4.0 erlauben Adressen 0…126 („{}“ hat {})", e.source, e.index));
                }
            }
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn parse(s: &str) -> Result<Config, String> {
        let c: Config = serde_json::from_str(s).map_err(|e| e.to_string())?;
        c.validate().map(|()| c)
    }

    #[test]
    fn accepts_full_config_with_defaults() {
        let c = parse(r#"{"entries":[{"source":"Cam 1","index":0}],"outputs":[{"host":"10.0.0.1","port":4003,"version":"5.0"}]}"#).unwrap();
        assert_eq!((c.outputs[0].brightness, c.outputs[0].lamps, c.outputs[0].transport), (3, Lamps::All, Transport::Udp));
    }

    #[test]
    fn rejects_duplicates_tcp_for_v31_and_high_addresses() {
        assert!(parse(r#"{"entries":[{"source":"a","index":1},{"source":"b","index":1}]}"#).is_err());
        assert!(parse(r#"{"outputs":[{"host":"h","port":1,"version":"3.1","transport":"tcp"}]}"#).is_err());
        assert!(parse(r#"{"entries":[{"source":"a","index":200}],"outputs":[{"host":"h","port":1,"version":"4.0"}]}"#).is_err());
        assert!(parse(r#"{"unknown":1}"#).is_err());
    }
}
