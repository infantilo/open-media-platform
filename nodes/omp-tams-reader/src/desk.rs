//! Replay-Pult: Kameras (aufgenommene Flows) und Ereignisse (Zeitmarken). Reine Logik.
//!
//! Alle Kameras werden auf derselben TAI-Achse aufgezeichnet; ein Ereignis ist deshalb nur ein Zeitbereich und kann aus
//! jeder Kamera abgespielt werden.

use crate::replay::Clip;
use serde::{Deserialize, Serialize};

pub const MAX_CAMERAS: usize = 16;
pub const MAX_EVENTS: usize = 500;
/// Längster Clip (s).
pub const MAX_CLIP_S: f64 = 3600.0;

#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Camera {
    pub name: String,
    pub video: String,
    pub audio: String,
}

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub struct Event {
    pub id: u32,
    pub name: String,
    /// TAI-Nanosekunden
    pub start: i64,
    pub end: i64,
}

#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Desk {
    pub cameras: Vec<Camera>,
    pub events: Vec<Event>,
    pub next_id: u32,
    /// gesetzte In-Marke, noch ohne Out
    pub open_in: Option<i64>,
}

fn flow_id(s: &str) -> bool {
    s.len() == 36 && s.chars().enumerate().all(|(i, c)| if [8, 13, 18, 23].contains(&i) { c == '-' } else { c.is_ascii_hexdigit() })
}

impl Desk {
    pub fn validate(&self) -> Result<(), String> {
        if self.cameras.len() > MAX_CAMERAS {
            return Err(format!("höchstens {MAX_CAMERAS} Kameras"));
        }
        for c in &self.cameras {
            if !flow_id(&c.video) {
                return Err(format!("Kamera „{}“: Video-Flow fehlt oder ist keine UUID", c.name));
            }
            if !c.audio.is_empty() && !flow_id(&c.audio) {
                return Err(format!("Kamera „{}“: Ton-Flow ist keine UUID", c.name));
            }
        }
        if self.events.len() > MAX_EVENTS || self.events.iter().any(|e| e.end <= e.start) {
            return Err("Ereignisliste ungültig".into());
        }
        Ok(())
    }

    fn push(&mut self, start: i64, end: i64) -> Result<u32, String> {
        if end <= start {
            return Err("Out liegt nicht nach In".into());
        }
        if (end - start) as f64 > MAX_CLIP_S * 1e9 {
            return Err(format!("Clip länger als {MAX_CLIP_S} s"));
        }
        if self.events.len() >= MAX_EVENTS {
            return Err(format!("höchstens {MAX_EVENTS} Ereignisse"));
        }
        self.next_id = self.next_id.max(self.events.iter().map(|e| e.id).max().unwrap_or(0)) + 1;
        let id = self.next_id;
        self.events.push(Event { id, name: format!("#{id}"), start, end });
        Ok(id)
    }

    pub fn mark_in(&mut self, now: i64) {
        self.open_in = Some(now);
    }

    pub fn mark_out(&mut self, now: i64) -> Result<u32, String> {
        let start = self.open_in.ok_or("zuerst In setzen")?;
        let id = self.push(start, now)?;
        self.open_in = None;
        Ok(id)
    }

    /// Die letzten `seconds` Sekunden als Ereignis.
    pub fn last(&mut self, now: i64, seconds: f64) -> Result<u32, String> {
        if !(0.5..=MAX_CLIP_S).contains(&seconds) {
            return Err(format!("Sekunden 0,5…{MAX_CLIP_S}"));
        }
        self.push(now - (seconds * 1e9) as i64, now)
    }

    pub fn rename(&mut self, id: u32, name: &str) -> Result<(), String> {
        let e = self.events.iter_mut().find(|e| e.id == id).ok_or("Ereignis unbekannt")?;
        e.name = name.trim().chars().take(80).collect();
        Ok(())
    }

    /// In/Out um Sekunden verschieben (Feinschnitt).
    pub fn trim(&mut self, id: u32, in_s: f64, out_s: f64) -> Result<(), String> {
        let e = self.events.iter_mut().find(|e| e.id == id).ok_or("Ereignis unbekannt")?;
        let (start, end) = (e.start + (in_s * 1e9) as i64, e.end + (out_s * 1e9) as i64);
        if end - start < 200_000_000 || (end - start) as f64 > MAX_CLIP_S * 1e9 {
            return Err("Clip zu kurz oder zu lang".into());
        }
        (e.start, e.end) = (start, end);
        Ok(())
    }

    pub fn delete(&mut self, id: u32) -> Result<(), String> {
        let before = self.events.len();
        self.events.retain(|e| e.id != id);
        if self.events.len() == before { Err("Ereignis unbekannt".into()) } else { Ok(()) }
    }

    /// Clips der Ereignisse (in der angegebenen Reihenfolge) aus Kamera `camera`.
    pub fn clips(&self, ids: &[u32], camera: usize) -> Result<Vec<Clip>, String> {
        let cam = self.cameras.get(camera).ok_or("Kamera wählen")?;
        if ids.is_empty() {
            return Err("kein Ereignis gewählt".into());
        }
        ids.iter()
            .map(|id| {
                let e = self.events.iter().find(|e| e.id == *id).ok_or(format!("Ereignis {id} unbekannt"))?;
                Ok(Clip {
                    video: Some(cam.video.clone()),
                    audio: (!cam.audio.is_empty()).then(|| cam.audio.clone()),
                    start_ns: e.start as i128,
                    end_ns: e.end as i128,
                })
            })
            .collect()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    const S: i64 = 1_000_000_000;
    const V: &str = "aaaaaaaa-1111-4111-8111-aaaaaaaaaaaa";

    #[test]
    fn marks_last_trim_and_clips() {
        let mut d = Desk { cameras: vec![Camera { name: "K1".into(), video: V.into(), audio: String::new() }], ..Default::default() };
        assert!(d.mark_out(10 * S).is_err(), "Out ohne In");
        d.mark_in(10 * S);
        assert!(d.mark_out(9 * S).is_err());
        assert_eq!(d.open_in, Some(10 * S), "In bleibt nach Fehler stehen");
        let a = d.mark_out(15 * S).unwrap();
        let b = d.last(100 * S, 8.0).unwrap();
        d.trim(b, -2.0, 1.0).unwrap();
        d.rename(b, "  Tor  ").unwrap();
        let clips = d.clips(&[b, a], 0).unwrap();
        assert_eq!((clips[0].start_ns, clips[0].end_ns, clips[0].audio.clone()), (90 * S as i128, 101 * S as i128, None));
        assert_eq!(clips[1].start_ns, 10 * S as i128);
        assert!(d.clips(&[a], 1).is_err());
        d.delete(a).unwrap();
        assert!(d.clips(&[a], 0).is_err());
        assert!(d.last(100 * S, 8.0).unwrap() > b, "Nummern werden nicht wiederverwendet");
        assert!(d.validate().is_ok());
    }

    #[test]
    fn rejects_bad_flow_ids() {
        let d = Desk { cameras: vec![Camera { name: "x".into(), video: "../etc".into(), audio: String::new() }], ..Default::default() };
        assert!(d.validate().is_err());
    }
}
