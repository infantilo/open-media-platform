//! Profil `intercom/event-links@2` („Bedarf statt Befehl“, docs/contracts/CONTRACT-INTERCOM.md §9): Der Aufrufer meldet, wer in
//! welcher Gruppe miteinander sprechen soll; dieses Intercom setzt das auf Kanäle und Sprechstellen um und meldet je Gruppe, was es
//! erfüllt hat. Der Bedarf gilt befristet (`lease_s`): ohne Erneuerung räumt der Dienst ab.

use serde::Deserialize;
use serde_json::{Value, json};

use crate::event_links::{EventLinks, LinkChannel, Member};

/// Wünsche, die dieses Intercom umsetzt (alle anderen werden in `hints_ignored` gemeldet).
pub const KNOWN_HINTS: &[&str] = &[];
pub const MAX_LEASE_S: u64 = 3600;
pub const DEFAULT_LEASE_S: u64 = 60;

#[derive(Clone, Debug, Default, Deserialize)]
pub struct DemandMember {
    #[serde(rename = "ref")]
    pub r#ref: String,
    #[serde(default)]
    pub talk: bool,
    #[serde(default)]
    pub listen: bool,
}

#[derive(Clone, Debug, Default, Deserialize)]
pub struct Want {
    #[serde(default)]
    pub want: bool,
}

#[derive(Clone, Debug, Default, Deserialize)]
pub struct DemandGroup {
    pub key: String,
    #[serde(default)]
    pub label: String,
    /// Bestehender Kanal der Einrichtung (Kennung des Dienstes); ohne Angabe entsteht ein eigener Kanal aus `label`.
    #[serde(default)]
    pub existing: Option<Existing>,
    #[serde(default)]
    pub members: Vec<DemandMember>,
    #[serde(default)]
    pub program_in: Want,
    #[serde(default)]
    pub mix_out: Want,
    #[serde(default)]
    pub hints: serde_json::Map<String, Value>,
}

/// Kennung eines bestehenden Kanals: dieses Intercom vergibt Zahlen (Text wird abgelehnt).
pub type Existing = u32;

#[derive(Clone, Debug, Default, Deserialize)]
pub struct Demand {
    #[serde(default)]
    pub profile: String,
    #[serde(default)]
    pub owner: String,
    #[serde(default)]
    pub label: String,
    #[serde(default)]
    pub lease_s: u64,
    #[serde(default)]
    pub groups: Vec<DemandGroup>,
}

/// Ergebnis der Übersetzung: die Verknüpfungen und je Gruppe abgelehnte Teilnehmer (`(Gruppe, ref, Grund)`).
pub struct Translated {
    pub links: EventLinks,
    pub rejected: Vec<(String, String, &'static str)>,
}

pub fn lease(d: &Demand) -> u64 {
    if d.lease_s == 0 { DEFAULT_LEASE_S } else { d.lease_s.min(MAX_LEASE_S) }
}

/// Bedarf → Verknüpfungen. `ref`: `user:<Name>`, `group:<Name>`, `station:<Nummer>`; `role:` löst der Aufrufer selbst auf.
pub fn translate(event: &str, d: &Demand) -> Result<Translated, String> {
    if !d.profile.is_empty() && d.profile != "intercom/event-links@2" {
        return Err(format!("Profil „{}“ wird nicht unterstützt", d.profile));
    }
    let mut channels = Vec::new();
    let mut rejected = Vec::new();
    for g in &d.groups {
        if g.key.is_empty() {
            return Err("jede Gruppe braucht einen Schlüssel".into());
        }
        let mut members = Vec::new();
        for m in &g.members {
            let mem = |f: &dyn Fn(&mut Member)| {
                let mut x = Member { talk: m.talk, listen: m.listen, ..Default::default() };
                f(&mut x);
                x
            };
            match m.r#ref.split_once(':') {
                Some(("user", n)) if !n.is_empty() => members.push(mem(&|x| x.users = vec![n.to_string()])),
                Some(("group", n)) if !n.is_empty() => members.push(mem(&|x| x.groups = vec![n.to_string()])),
                Some(("station", n)) => match n.parse::<u32>() {
                    Ok(id) => members.push(mem(&|x| x.parties = vec![id])),
                    Err(_) => rejected.push((g.key.clone(), m.r#ref.clone(), "unknown_station")),
                },
                Some(("role", _)) => rejected.push((g.key.clone(), m.r#ref.clone(), "unsupported_ref")),
                _ => rejected.push((g.key.clone(), m.r#ref.clone(), "bad_ref")),
            }
        }
        let name = if g.label.trim().is_empty() { g.key.clone() } else { g.label.clone() };
        channels.push(LinkChannel { key: g.key.clone(), existing: g.existing, name, program: g.program_in.want, output: g.mix_out.want, members, ..Default::default() });
    }
    Ok(Translated { links: EventLinks { event: event.to_string(), name: if d.label.trim().is_empty() { event.to_string() } else { d.label.clone() }, channels }, rejected })
}

/// Antwort des Profils aus der Antwort von `set_event_links` (Kanäle mit IDs/Anschlüssen, Warnungen) und den Ablehnungen.
pub fn answer(d: &Demand, set: &Value, rejected: &[(String, String, &'static str)], expires_in_s: u64) -> Value {
    let chans = set["channels"].as_array().cloned().unwrap_or_default();
    let warnings = set["warnings"].clone();
    let mut all_ok = true;
    let groups: Vec<Value> = d
        .groups
        .iter()
        .map(|g| {
            let c = chans.iter().find(|c| c["key"] == g.key.as_str());
            let rej: Vec<Value> = rejected.iter().filter(|r| r.0 == g.key).map(|r| json!({"ref": r.1, "state": "rejected", "reason": r.2})).collect();
            let (ret_in, mix_out) = c.map_or((0, 0), |c| (c["ret_in"].as_u64().unwrap_or(0), c["mix_out"].as_u64().unwrap_or(0)));
            let want_missing = (g.program_in.want && ret_in == 0) || (g.mix_out.want && mix_out == 0);
            let state = if c.is_none() { "failed" } else if want_missing || !rej.is_empty() { "partial" } else { "applied" };
            if state != "applied" {
                all_ok = false;
            }
            let mut o = json!({"key": g.key, "state": state, "members": rej});
            if let Some(c) = c {
                o["provider_ref"] = c["id"].clone();
                // Anschlüsse als Nummer des Anschlusses (Tag `urn:x-omp:port-index`, Rolle `program-in` bzw. `mix-out`).
                if ret_in > 0 {
                    o["program_in"] = json!({"port": ret_in});
                }
                if mix_out > 0 {
                    o["mix_out"] = json!({"port": mix_out});
                }
            }
            let ignored: Vec<&String> = g.hints.keys().filter(|k| !KNOWN_HINTS.contains(&k.as_str())).collect();
            if !ignored.is_empty() {
                o["hints_ignored"] = json!(ignored);
            }
            o
        })
        .collect();
    json!({"state": if all_ok { "applied" } else { "partial" }, "groups": groups, "warnings": warnings, "expires_in_s": expires_in_s})
}

#[cfg(test)]
mod tests {
    use super::*;

    fn demand() -> Demand {
        serde_json::from_value(json!({
            "profile": "intercom/event-links@2", "owner": "mcr", "label": "Derby", "lease_s": 30,
            "groups": [{"key": "p", "label": "Produktion",
                "members": [{"ref": "user:anna", "talk": true, "listen": true}, {"ref": "group:regie", "listen": true},
                            {"ref": "station:7", "talk": true}, {"ref": "role:lead", "talk": true}, {"ref": "station:x1"}, {"ref": "zzz"}],
                "program_in": {"want": true}, "mix_out": {"want": true}, "hints": {"duck_db": 12}}]
        }))
        .unwrap()
    }

    #[test]
    fn uebersetzt_refs_und_lehnt_unbekanntes_je_teilnehmer_ab() {
        let t = translate("ev1", &demand()).unwrap();
        let c = &t.links.channels[0];
        assert_eq!((c.key.as_str(), c.name.as_str(), c.program, c.output), ("p", "Produktion", true, true));
        assert_eq!(c.members.len(), 3);
        assert_eq!(c.members[2].parties, vec![7]);
        let reasons: Vec<_> = t.rejected.iter().map(|r| (r.1.as_str(), r.2)).collect();
        assert_eq!(reasons, vec![("role:lead", "unsupported_ref"), ("station:x1", "unknown_station"), ("zzz", "bad_ref")]);
    }

    #[test]
    fn fremdes_profil_und_lease_grenzen() {
        let mut d = demand();
        d.profile = "intercom/event-links@9".into();
        assert!(translate("e", &d).is_err());
        d.lease_s = 0;
        assert_eq!(lease(&d), DEFAULT_LEASE_S);
        d.lease_s = 999_999;
        assert_eq!(lease(&d), MAX_LEASE_S);
    }

    #[test]
    fn antwort_meldet_zustand_hinweise_und_anschluesse() {
        let d = demand();
        let t = translate("ev1", &d).unwrap();
        let set = json!({"channels": [{"key": "p", "id": 900000, "ret_in": 2, "mix_out": 0}], "warnings": []});
        let a = answer(&d, &set, &t.rejected, 30);
        assert_eq!(a["state"], "partial");
        let g = &a["groups"][0];
        assert_eq!(g["state"], "partial");
        assert_eq!(g["program_in"]["port"], 2);
        assert!(g.get("mix_out").is_none());
        assert_eq!(g["hints_ignored"], json!(["duck_db"]));
        assert_eq!(g["members"].as_array().unwrap().len(), 3);
    }
}
