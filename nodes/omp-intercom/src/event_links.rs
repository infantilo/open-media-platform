//! Event-Verknüpfungen (UMSETZUNG Kapitel 114.1, docs/entwuerfe/ENTWURF-MCR-INTERCOM.md §3): ein Event bringt Kanäle und
//! Zuordnungen mit. Sie liegen **getrennt** von der Handkonfiguration; wirksam ist die Summe ([`Config::effective`]).
//! Die Handkonfiguration wird nie geändert, nichts wird entzogen, mit dem Löschen verschwindet genau das Mitgebrachte.

use serde::{Deserialize, Serialize};
use serde_json::{Value, json};

use crate::admin::{Admin, AdminError, AuditNote, Channel, Config, Key, Layout, MAX_PAGES, Page, Party, Route};

/// Kanal- und Teilnehmer-IDs der Events: oberer Bereich, damit von Hand vergebene (aufsteigend ab 1) nie kollidieren.
const CHANNEL_BASE: u32 = 900_000;
const PARTY_BASE: u32 = 90_000;

#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
pub struct Member {
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub users: Vec<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub groups: Vec<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub parties: Vec<u32>,
    #[serde(default)]
    pub talk: bool,
    #[serde(default)]
    pub listen: bool,
}

#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
pub struct LinkChannel {
    /// Schlüssel des Aufrufers; bei erneutem Setzen bleiben IDs und Anschlüsse je Schlüssel gleich.
    pub key: String,
    /// Bestehender Kanal der Einrichtung; ohne Angabe legt das Event einen eigenen an (`name`).
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub existing: Option<u32>,
    #[serde(default)]
    pub name: String,
    /// Programmeingang für den Ton einer Leitung (Quelle in diesen Kanal).
    #[serde(default)]
    pub program: bool,
    /// Mix-Ausgang mit dem Kanal-Mix (für eine Rückleitung).
    #[serde(default)]
    pub output: bool,
    #[serde(default)]
    pub members: Vec<Member>,
    // --- vom Dienst vergeben ---
    #[serde(default)]
    pub id: u32,
    #[serde(default)]
    pub prog_party: u32,
    #[serde(default)]
    pub ret_in: u32,
    #[serde(default)]
    pub port_party: u32,
    #[serde(default)]
    pub mix_out: u32,
}

#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
pub struct EventLinks {
    #[serde(default)]
    pub event: String,
    #[serde(default)]
    pub name: String,
    #[serde(default)]
    pub channels: Vec<LinkChannel>,
}

/// Namen sind in der Einrichtung eindeutig; zwei Events mit gleich benannten Kanälen bekommen einen Zusatz.
fn unique(name: String, taken: impl Fn(&str) -> bool) -> String {
    if !taken(&name) {
        return name;
    }
    (2..).map(|n| format!("{name} ({n})")).find(|c| !taken(c)).unwrap_or(name)
}

fn is_station(p: &Party) -> bool {
    p.kind != "program" && p.kind != "port"
}

fn matches(m: &Member, p: &Party) -> bool {
    m.parties.contains(&p.id) || m.users.iter().any(|u| p.users.iter().any(|x| x.eq_ignore_ascii_case(u))) || m.groups.iter().any(|g| p.groups.contains(g))
}

impl Config {
    /// Handkonfiguration plus alle Event-Verknüpfungen: das, was der Node wirklich fährt.
    pub fn effective(&self) -> Config {
        let mut out = self.clone();
        for ev in &self.event_links {
            let mut added: Vec<(u32, Vec<u32>)> = Vec::new(); // Teilnehmer -> durch dieses Event hinzugekommene Kanäle
            for ch in &ev.channels {
                if ch.existing.is_none() {
                    let name = unique(ch.name.clone(), |n| out.channels.iter().any(|c| c.name.eq_ignore_ascii_case(n)));
                    out.channels.push(Channel { id: ch.id, name, kind: "party".into(), ..Default::default() });
                } else if !out.channels.iter().any(|c| c.id == ch.id) {
                    continue; // der von Hand gepflegte Kanal wurde inzwischen gelöscht
                }
                for p in out.parties.iter_mut().filter(|p| is_station(p)) {
                    let (talk, listen) = ch.members.iter().filter(|m| matches(m, p)).fold((false, false), |a, m| (a.0 || m.talk, a.1 || m.listen));
                    if !talk && !listen {
                        continue;
                    }
                    match p.routes.iter_mut().find(|r| r.ch == ch.id) {
                        Some(r) => {
                            r.talk |= talk;
                            r.listen |= listen;
                        }
                        None => p.routes.push(Route { ch: ch.id, talk, listen, ..Default::default() }),
                    }
                    match added.iter_mut().find(|a| a.0 == p.id) {
                        Some(a) => a.1.push(ch.id),
                        None => added.push((p.id, vec![ch.id])),
                    }
                }
                // Eine Handbelegung desselben Anschlusses gewinnt (nie zwei Quellen auf einem Eingang).
                if ch.ret_in > 0 && !out.parties.iter().any(|p| p.mxl_in == ch.ret_in) {
                    out.parties.push(Party {
                        id: ch.prog_party,
                        name: unique(format!("{} Ton", ch.name), |n| out.parties.iter().any(|p| p.name.eq_ignore_ascii_case(n))),
                        kind: "program".into(),
                        mxl_in: ch.ret_in,
                        routes: vec![Route { ch: ch.id, talk: true, ..Default::default() }],
                        token: format!("event-{}", ch.prog_party),
                        ..Default::default()
                    });
                }
                if ch.mix_out > 0 && !out.parties.iter().any(|p| p.mxl_out == ch.mix_out) {
                    out.parties.push(Party {
                        id: ch.port_party,
                        name: unique(format!("{} Ausgang", ch.name), |n| out.parties.iter().any(|p| p.name.eq_ignore_ascii_case(n))),
                        kind: "port".into(),
                        mxl_out: ch.mix_out,
                        routes: vec![Route { ch: ch.id, listen: true, ..Default::default() }],
                        token: format!("event-{}", ch.port_party),
                        ..Default::default()
                    });
                }
            }
            // Eigene bzw. Vorlagen-Layouts zeigen neue Kanäle nicht von selbst: für die Dauer des Events eine Seite anhängen.
            for (party, chans) in added {
                let Some(p) = out.parties.iter().find(|p| p.id == party) else { continue };
                let Some(layout) = out.effective_layout(p) else { continue };
                let shown: Vec<u32> = layout.pages.iter().flat_map(|pg| &pg.keys).filter(|k| k.kind == "channel").map(|k| k.ch).collect();
                let keys: Vec<Key> = chans.into_iter().filter(|c| !shown.contains(c)).map(|ch| Key { kind: "channel".into(), ch, ..Default::default() }).collect();
                if keys.is_empty() || layout.pages.len() >= MAX_PAGES {
                    continue;
                }
                let mut pages = layout.pages.clone();
                pages.push(Page { name: ev.name.chars().take(20).collect(), keys });
                if let Some(p) = out.parties.iter_mut().find(|p| p.id == party) {
                    p.layout = Some(Layout { pages });
                }
            }
        }
        out
    }
}

impl Admin {
    /// Ersetzt den ganzen Satz eines Events (idempotent). Antwort: vergebene IDs/Anschlüsse und Warnungen.
    pub fn set_event_links(&mut self, actor: &str, event: &str, input: EventLinks) -> Result<(Value, AuditNote), AdminError> {
        if event.trim().is_empty() || input.name.trim().is_empty() {
            return Err(AdminError::Invalid(vec!["Event und Name fehlen".into()]));
        }
        let old = self.cfg.event_links.iter().find(|e| e.event == event).cloned().unwrap_or_default();
        let others: Vec<&LinkChannel> = self.cfg.event_links.iter().filter(|e| e.event != event).flat_map(|e| &e.channels).collect();
        let mut used_in: Vec<u32> = self.cfg.parties.iter().map(|p| p.mxl_in).chain(others.iter().map(|c| c.ret_in)).collect();
        let mut used_out: Vec<u32> = self.cfg.parties.iter().map(|p| p.mxl_out).chain(others.iter().map(|c| c.mix_out)).collect();
        let mut used_ch: Vec<u32> = others.iter().filter(|c| c.existing.is_none()).map(|c| c.id).collect();
        used_ch.extend(old.channels.iter().filter(|c| c.existing.is_none()).map(|c| c.id));
        let mut used_party: Vec<u32> = others.iter().chain(old.channels.iter().collect::<Vec<_>>().iter()).flat_map(|c| [c.prog_party, c.port_party]).collect();
        let take = |used: &mut Vec<u32>, range: std::ops::RangeInclusive<u32>| {
            let n = range.into_iter().find(|n| !used.contains(n));
            used.extend(n);
            n
        };
        let mut warnings: Vec<String> = Vec::new();
        let mut channels = Vec::new();
        let mut keys: Vec<String> = Vec::new();
        for mut ch in input.channels {
            if ch.key.is_empty() || keys.contains(&ch.key) {
                return Err(AdminError::Invalid(vec!["jeder Kanal braucht einen eindeutigen Schlüssel".into()]));
            }
            keys.push(ch.key.clone());
            let prev = old.channels.iter().find(|c| c.key == ch.key);
            match ch.existing {
                Some(id) => {
                    let Some(c) = self.cfg.channels.iter().find(|c| c.id == id) else {
                        warnings.push(format!("Kanal {id} gibt es im Intercom nicht"));
                        continue;
                    };
                    ch.id = id;
                    ch.name = c.name.clone();
                }
                None => {
                    if ch.name.trim().is_empty() {
                        return Err(AdminError::Invalid(vec!["ein Event-Kanal braucht einen Namen".into()]));
                    }
                    ch.id = match prev.filter(|p| p.existing.is_none()) {
                        Some(p) => p.id,
                        None => take(&mut used_ch, CHANNEL_BASE..=CHANNEL_BASE + 9_999).ok_or_else(|| AdminError::Invalid(vec!["keine freien Kanal-IDs".into()]))?,
                    };
                }
            }
            (ch.prog_party, ch.ret_in, ch.port_party, ch.mix_out) = (0, 0, 0, 0);
            for (wanted, previous, previous_party, used, max, what) in [
                (ch.program, prev.map_or(0, |p| p.ret_in), prev.map_or(0, |p| p.prog_party), &mut used_in, self.mxl_inputs, "Programmeingang"),
                (ch.output, prev.map_or(0, |p| p.mix_out), prev.map_or(0, |p| p.port_party), &mut used_out, self.mxl_outputs, "Mix-Ausgang"),
            ] {
                if !wanted {
                    continue;
                }
                let slot = if previous > 0 && !used.contains(&previous) {
                    used.push(previous);
                    Some(previous)
                } else {
                    take(used, 1..=max.min(16))
                };
                let Some(slot) = slot else {
                    warnings.push(format!("Kanal „{}“: kein freier {what} ({max} vorhanden)", ch.name));
                    continue;
                };
                let party = if previous_party > 0 { Some(previous_party) } else { take(&mut used_party, PARTY_BASE..=PARTY_BASE + 9_999) };
                let party = party.ok_or_else(|| AdminError::Invalid(vec!["keine freien Teilnehmer-IDs".into()]))?;
                if what == "Programmeingang" {
                    (ch.prog_party, ch.ret_in) = (party, slot);
                } else {
                    (ch.port_party, ch.mix_out) = (party, slot);
                }
            }
            let stations: Vec<&Party> = self.cfg.parties.iter().filter(|p| is_station(p)).collect();
            for m in &ch.members {
                for u in m.users.iter().filter(|u| !stations.iter().any(|p| p.users.iter().any(|x| x.eq_ignore_ascii_case(u)))) {
                    warnings.push(format!("„{u}“ hat keine Sprechstelle (Kanal „{}“)", ch.name));
                }
                for g in m.groups.iter().filter(|g| !stations.iter().any(|p| p.groups.contains(g))) {
                    warnings.push(format!("Gruppe „{g}“ hat keine Sprechstelle (Kanal „{}“)", ch.name));
                }
                for id in m.parties.iter().filter(|id| !stations.iter().any(|p| p.id == **id)) {
                    warnings.push(format!("Sprechstelle {id} gibt es nicht (Kanal „{}“)", ch.name));
                }
            }
            channels.push(ch);
        }
        warnings.sort();
        warnings.dedup();
        let next = EventLinks { event: event.to_string(), name: input.name.trim().to_string(), channels };
        let out = json!({
            "channels": next.channels.iter().map(|c| json!({"key": c.key, "id": c.id, "ret_in": c.ret_in, "mix_out": c.mix_out})).collect::<Vec<_>>(),
            "warnings": warnings,
        });
        let changed = old != next;
        if changed {
            let prev = self.cfg.clone();
            self.cfg.event_links.retain(|e| e.event != event);
            if !next.channels.is_empty() {
                self.cfg.event_links.push(next);
            }
            self.persist_or_restore(prev)?;
        }
        let action = if changed { "event-links-set" } else { "event-links-unchanged" };
        Ok((out, AuditNote { id: event.to_string(), action, details: json!({"actor": actor}) }))
    }

    /// Baut alles ab, was das Event gebracht hat (idempotent).
    pub fn delete_event_links(&mut self, event: &str) -> Result<(usize, AuditNote), AdminError> {
        let prev = self.cfg.clone();
        let n: usize = self.cfg.event_links.iter().filter(|e| e.event == event).map(|e| e.channels.len()).sum();
        let had = self.cfg.event_links.iter().any(|e| e.event == event);
        self.cfg.event_links.retain(|e| e.event != event);
        if had {
            self.persist_or_restore(prev)?;
        }
        Ok((n, AuditNote { id: event.to_string(), action: "event-links-delete", details: json!({"removed": n}) }))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Dieses Intercom vergibt Zahlen als Kennungen; eine Text-Kennung wird sauber abgelehnt (nicht still umgedeutet).
    #[test]
    fn text_kennungen_werden_abgelehnt() {
        let ok: Result<EventLinks, _> = serde_json::from_value(json!({"name": "E", "channels": [{"key": "a", "existing": 3, "members": [{"parties": [7], "talk": true}]}]}));
        assert!(ok.is_ok());
        let bad: Result<EventLinks, _> = serde_json::from_value(json!({"name": "E", "channels": [{"key": "a", "existing": "kanal-a", "members": []}]}));
        assert!(bad.is_err());
        let bad: Result<EventLinks, _> = serde_json::from_value(json!({"name": "E", "channels": [{"key": "a", "members": [{"parties": ["p-1"]}]}]}));
        assert!(bad.is_err());
    }

    fn admin() -> Admin {
        let mut a = Admin::open(None).expect("admin");
        a.cfg = serde_json::from_value(json!({
            "channels": [{"id": 1, "name": "Regie"}],
            "parties": [
                {"id": 1, "name": "Regie 1", "users": ["anna"], "routes": [{"ch": 1, "talk": false, "listen": true}], "token": "t1",
                 "layout": {"pages": [{"name": "A", "keys": [{"type": "channel", "ch": 1}]}]}},
                {"id": 2, "name": "Ton", "groups": ["ton"], "token": "t2"}
            ]
        }))
        .expect("config");
        a
    }

    fn links(v: Value) -> EventLinks {
        serde_json::from_value(v).expect("links")
    }

    fn sample() -> EventLinks {
        links(json!({"name": "Finale", "channels": [
            {"key": "prod", "name": "Finale Produktion", "program": true, "output": true, "members": [{"users": ["anna", "bert"], "talk": true, "listen": true}, {"groups": ["ton"], "listen": true}]},
            {"key": "regie", "existing": 1, "members": [{"parties": [1], "talk": true}]}
        ]}))
    }

    #[test]
    fn overlay_adds_without_touching_the_manual_configuration() {
        let mut a = admin();
        let manual = a.cfg.clone();
        let (out, _) = a.set_event_links("mcr", "ev1", sample()).expect("set");
        assert_eq!((&a.cfg.channels, &a.cfg.parties), (&manual.channels, &manual.parties));
        assert_eq!(out["warnings"], json!(["„bert“ hat keine Sprechstelle (Kanal „Finale Produktion“)"]));
        let e = a.cfg.effective();
        e.validate().expect("gültig");
        let regie = e.parties.iter().find(|p| p.id == 1).expect("regie");
        assert!(regie.routes.iter().any(|r| r.ch == 1 && r.talk && r.listen), "Rechte addieren sich");
        assert!(regie.routes.iter().any(|r| r.ch == CHANNEL_BASE && r.talk));
        assert_eq!(regie.layout.as_ref().expect("layout").pages.len(), 2, "neuer Kanal bekommt eine Seite");
        let ton = e.parties.iter().find(|p| p.id == 2).expect("ton");
        assert_eq!(ton.routes, vec![Route { ch: CHANNEL_BASE, listen: true, ..Default::default() }]);
        assert_eq!((out["channels"][0]["ret_in"].as_u64(), out["channels"][0]["mix_out"].as_u64()), (Some(1), Some(1)));
        assert!(e.parties.iter().any(|p| p.mxl_in == 1 && p.kind == "program") && e.parties.iter().any(|p| p.mxl_out == 1 && p.kind == "port"));
    }

    #[test]
    fn repeat_is_stable_events_overlap_and_delete_is_complete() {
        let mut a = admin();
        let manual = a.cfg.clone();
        let (first, _) = a.set_event_links("mcr", "ev1", sample()).expect("set");
        let (again, note) = a.set_event_links("mcr", "ev1", sample()).expect("again");
        assert_eq!((first, note.action), (again, "event-links-unchanged"));
        let (second, _) = a.set_event_links("mcr", "ev2", sample()).expect("second");
        assert_eq!(second["channels"][0]["id"], json!(CHANNEL_BASE + 1));
        assert_eq!(second["channels"][0]["ret_in"], json!(2));
        a.cfg.effective().validate().expect("gültig");
        a.delete_event_links("ev1").expect("delete");
        assert_eq!(a.cfg.effective().channels.len(), 2);
        a.delete_event_links("ev2").expect("delete");
        a.delete_event_links("ev2").expect("idempotent");
        assert_eq!(a.cfg, manual);
        assert_eq!(a.cfg.effective(), manual);
    }

    #[test]
    fn manual_save_keeps_links_and_deleted_channel_is_skipped() {
        let mut a = admin();
        a.set_event_links("mcr", "ev1", sample()).expect("set");
        let mut edited = a.cfg.clone();
        edited.channels.clear();
        edited.parties[0].routes.clear();
        edited.parties[0].layout = None;
        edited.event_links.clear(); // die Oberfläche darf die Verknüpfungen nicht entfernen können
        a.update("anna", edited).expect("update");
        assert_eq!(a.cfg.event_links.len(), 1);
        let e = a.cfg.effective();
        assert!(!e.channels.iter().any(|c| c.id == 1) && !e.parties[0].routes.iter().any(|r| r.ch == 1));
        e.validate().expect("gültig");
    }
}
