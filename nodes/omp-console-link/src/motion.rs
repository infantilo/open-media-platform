//! Fernbewegungen der Fader (Zeit als Argument): höchstens 20 Werte je Sekunde und Fader, Blenden im Node gerechnet, und
//! **die Hand am Pult gewinnt**: meldet das Gerät während einer Fernbewegung einen Wert, den wir nicht gesendet haben,
//! endet die Bewegung.

use std::collections::BTreeMap;

pub const STEP_MS: u64 = 50;
/// So lange nach dem letzten gesendeten Wert gilt eine Bewegung noch als Fernbewegung (Echos kommen verzögert).
const ECHO_MS: u64 = 700;
/// Nach einem Handeingriff werden Fernwerte dieses Faders so lange verworfen.
pub const HAND_HOLD_MS: u64 = 1000;
/// Geräte runden auf ihre Schrittweite: so nah an einem gesendeten Wert gilt als Echo.
const ECHO_DB: f64 = 0.6;

#[derive(Default)]
struct Move {
    /// Noch zu sendender Zielwert.
    pending: Option<f64>,
    /// (Start, Dauer, von, nach)
    ramp: Option<(u64, u64, f64, f64)>,
    /// Zuletzt gesendete Werte mit Zeit.
    sent: Vec<(u64, f64)>,
    hand_until: u64,
}

#[derive(Default)]
pub struct Motion {
    moves: BTreeMap<String, Move>,
}

impl Motion {
    pub fn held(&self, path: &str, now: u64) -> bool {
        self.moves.get(path).is_some_and(|m| now < m.hand_until)
    }

    pub fn set(&mut self, path: &str, now: u64, value: f64) -> bool {
        if self.held(path, now) {
            return false;
        }
        let m = self.moves.entry(path.to_string()).or_default();
        m.ramp = None;
        m.pending = Some(value);
        true
    }

    pub fn fade(&mut self, path: &str, now: u64, from: f64, to: f64, ms: u64) -> bool {
        if self.held(path, now) {
            return false;
        }
        let m = self.moves.entry(path.to_string()).or_default();
        m.pending = None;
        m.ramp = Some((now, ms.max(STEP_MS), from, to));
        true
    }

    /// Wert vom Gerät. `true` = Handeingriff erkannt (Bewegung beendet).
    pub fn device_value(&mut self, path: &str, now: u64, value: f64) -> bool {
        let Some(m) = self.moves.get_mut(path) else { return false };
        m.sent.retain(|(t, _)| now.saturating_sub(*t) <= ECHO_MS);
        let moving = m.ramp.is_some() || m.pending.is_some() || !m.sent.is_empty();
        if !moving || m.sent.iter().any(|(_, v)| (v - value).abs() < ECHO_DB) {
            return false;
        }
        // Vor dem ersten gesendeten Wert ist ein Gerätewert noch der alte Stand.
        if m.sent.is_empty() {
            return false;
        }
        m.pending = None;
        m.ramp = None;
        m.sent.clear();
        m.hand_until = now + HAND_HOLD_MS;
        true
    }

    /// Fällige Werte.
    pub fn due(&mut self, now: u64) -> Vec<(String, f64)> {
        let mut out = Vec::new();
        for (path, m) in &mut self.moves {
            m.sent.retain(|(t, _)| now.saturating_sub(*t) <= ECHO_MS);
            if m.sent.last().is_some_and(|(t, _)| now.saturating_sub(*t) < STEP_MS) {
                continue;
            }
            let value = if let Some((start, ms, from, to)) = m.ramp {
                let x = (now.saturating_sub(start) as f64 / ms as f64).min(1.0);
                if x >= 1.0 {
                    m.ramp = None;
                }
                Some(((from + (to - from) * x) * 10.0).round() / 10.0)
            } else {
                m.pending.take()
            };
            if let Some(v) = value {
                m.sent.push((now, v));
                out.push((path.clone(), v));
            }
        }
        out
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn rate_is_limited_and_the_newest_value_wins() {
        let mut m = Motion::default();
        let mut sent = Vec::new();
        for t in 0..1000u64 {
            if t % 10 == 0 {
                m.set("f", t, -(t as f64) / 100.0);
            }
            sent.extend(m.due(t));
        }
        sent.extend(m.due(1100));
        assert!((19..=22).contains(&sent.len()), "{}", sent.len());
        assert_eq!(sent.last().unwrap().1, -9.9);
    }

    #[test]
    fn hand_ends_a_fade_and_echoes_do_not() {
        let mut m = Motion::default();
        m.fade("f", 0, -20.0, 0.0, 1000);
        let (mut t, mut last) = (0, 0.0);
        while t < 400 {
            for (_, v) in m.due(t) {
                last = v;
                assert!(!m.device_value("f", t + 5, v), "eigenes Echo");
            }
            t += 10;
        }
        assert!(!m.device_value("f", t, last + 0.4), "Rundung des Geräts");
        assert!(m.device_value("f", t, -33.0), "Hand");
        assert!(m.due(t + 100).is_empty(), "Fahrt beendet");
        assert!(!m.set("f", t + 200, 0.0), "Fernwert gleich danach verworfen");
        assert!(m.set("f", t + HAND_HOLD_MS + 1, 0.0));
        // Ohne Fernbewegung ist jeder Gerätewert einfach der Stand.
        assert!(!m.device_value("g", 0, 3.0));
    }

    #[test]
    fn fade_reaches_the_target() {
        let mut m = Motion::default();
        m.fade("f", 0, 0.0, -10.0, 500);
        let last = (0..800).flat_map(|t| m.due(t)).last().unwrap();
        assert_eq!(last.1, -10.0);
    }
}
