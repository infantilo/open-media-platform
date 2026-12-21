//! Divergenz-Monitor (Kapitel 109 Stufe D3): vergleicht je Ursprungs-Bildindex das Bild des Hauptsignals (Slot 0) mit dem der
//! Notquelle 1 (Slot 1) — im Redundanzpaar sind das PGM des Primär-Mischers und des Live-Standby. Verglichen wird kein Hash, sondern
//! ein grober Fingerabdruck (16×9 Blockmittel der Helligkeit): zwei Mischer rendern nie bitgleich (andere Skalierer-Rundung,
//! Zeitpunkt der Überblendung), aber ein anderes Programmbild, ein verfehlter Schnitt oder ein fehlender Key fallen deutlich auf.
//!
//! Gemeldet wird nur eine **anhaltende** Abweichung (Fenster der letzten Vergleiche), nicht der einzelne Bildfehler beim Schnitt.

use std::collections::VecDeque;

pub const GRID_W: usize = 16;
pub const GRID_H: usize = 9;
pub type Fingerprint = [u8; GRID_W * GRID_H];

/// Mittlere absolute Abweichung (0–255) der Blockmittel, ab der ein Bildpaar als abweichend zählt.
pub const DIFF_THRESHOLD: f64 = 8.0;
/// Anzahl der letzten Vergleiche, über die geurteilt wird.
pub const WINDOW: usize = 50;
/// Abweichend, wenn mindestens so viele der letzten `WINDOW` Vergleiche abweichen …
pub const RAISE_AT: usize = 20;
/// … und wieder in Ordnung, wenn höchstens so viele es tun.
pub const CLEAR_AT: usize = 2;
const RING: usize = 128;

/// Fingerabdruck aus einem Graustufenbild (`w`×`h`, Zeile für Zeile): Mittel je Block des 16×9-Rasters.
pub fn fingerprint(gray: &[u8], w: usize, h: usize) -> Option<Fingerprint> {
    if w < GRID_W || h < GRID_H || gray.len() < w * h {
        return None;
    }
    let mut out = [0u8; GRID_W * GRID_H];
    for by in 0..GRID_H {
        let (y0, y1) = (by * h / GRID_H, (by + 1) * h / GRID_H);
        for bx in 0..GRID_W {
            let (x0, x1) = (bx * w / GRID_W, (bx + 1) * w / GRID_W);
            let mut sum = 0u64;
            for y in y0..y1 {
                sum += gray[y * w + x0..y * w + x1].iter().map(|v| *v as u64).sum::<u64>();
            }
            let n = ((y1 - y0) * (x1 - x0)) as u64;
            out[by * GRID_W + bx] = (sum / n.max(1)) as u8;
        }
    }
    Some(out)
}

pub fn mean_abs_diff(a: &Fingerprint, b: &Fingerprint) -> f64 {
    a.iter().zip(b.iter()).map(|(x, y)| (*x as i32 - *y as i32).unsigned_abs() as f64).sum::<f64>() / a.len() as f64
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum State {
    /// Noch keine gemeinsamen Bilder verglichen (ein Eingang fehlt oder die Ursprungsindizes passen nicht zusammen).
    Unavailable,
    Ok,
    Diverged,
}

impl State {
    pub fn name(self) -> &'static str {
        match self {
            State::Unavailable => "unavailable",
            State::Ok => "ok",
            State::Diverged => "diverged",
        }
    }
}

#[derive(Default)]
pub struct Monitor {
    rings: [VecDeque<(u64, Fingerprint)>; 2],
    last_origin: Option<u64>,
    window: VecDeque<bool>,
    pub compared: u64,
    pub diverged: u64,
    pub last_diff: f64,
    pub max_diff: f64,
    state: Option<State>,
}

impl Monitor {
    pub fn push(&mut self, slot: usize, origin: u64, fp: Fingerprint) {
        if let Some(r) = self.rings.get_mut(slot) {
            if r.back().is_some_and(|(o, _)| *o == origin) {
                return; // gleicher Ursprung noch einmal (wiederholtes Bild)
            }
            r.push_back((origin, fp));
            while r.len() > RING {
                r.pop_front();
            }
        }
    }

    /// Eingang getrennt oder Flow gewechselt: alte Fingerabdrücke und Fenster verwerfen.
    pub fn reset(&mut self) {
        self.rings = Default::default();
        self.window.clear();
        self.last_origin = None;
        self.state = None;
    }

    pub fn state(&self) -> State {
        self.state.unwrap_or(State::Unavailable)
    }

    pub fn window_diverged(&self) -> usize {
        self.window.iter().filter(|d| **d).count()
    }

    /// Vergleicht alle neuen gemeinsamen Ursprungsindizes. Liefert `Some(neuer Zustand)` bei einem Wechsel zwischen Ok und Abweichung.
    pub fn evaluate(&mut self) -> Option<State> {
        let before = self.state();
        let newest_b = self.rings[1].back().map(|(o, _)| *o);
        let (a, b) = (&self.rings[0], &self.rings[1]);
        let mut results = Vec::new();
        for (o, fa) in a.iter() {
            if self.last_origin.is_some_and(|l| *o <= l) {
                continue;
            }
            if newest_b.is_some_and(|nb| *o > nb) {
                break; // die Gegenseite hat dieses Bild noch nicht
            }
            if let Some((_, fb)) = b.iter().find(|(ob, _)| ob == o) {
                results.push((*o, mean_abs_diff(fa, fb)));
            }
        }
        for (o, d) in results {
            self.last_origin = Some(o);
            self.compared += 1;
            self.last_diff = d;
            self.max_diff = self.max_diff.max(d);
            let bad = d > DIFF_THRESHOLD;
            if bad {
                self.diverged += 1;
            }
            self.window.push_back(bad);
            while self.window.len() > WINDOW {
                self.window.pop_front();
            }
            if self.window.len() >= WINDOW / 2 {
                let n = self.window_diverged();
                let next = match self.state {
                    Some(State::Diverged) if n > CLEAR_AT => State::Diverged,
                    _ if n >= RAISE_AT => State::Diverged,
                    _ => State::Ok,
                };
                self.state = Some(next);
            }
        }
        let after = self.state();
        (before != after && before != State::Unavailable || (before == State::Unavailable && after == State::Diverged)).then_some(after)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn flat(v: u8) -> Fingerprint {
        [v; GRID_W * GRID_H]
    }

    #[test]
    fn fingerprint_averages_blocks() {
        let (w, h) = (160, 90);
        let mut img = vec![0u8; w * h];
        for y in 0..h {
            for x in 0..w / 2 {
                img[y * w + x] = 200;
            }
        }
        let fp = fingerprint(&img, w, h).unwrap();
        assert_eq!(fp[0], 200);
        assert_eq!(fp[GRID_W - 1], 0);
        assert!(fingerprint(&img[..10], w, h).is_none());
    }

    #[test]
    fn equal_pictures_stay_ok_and_small_noise_is_tolerated() {
        let mut m = Monitor::default();
        for o in 0..60u64 {
            m.push(0, o, flat(100));
            m.push(1, o, flat(103));
            m.evaluate();
        }
        assert_eq!(m.state(), State::Ok);
        assert_eq!(m.compared, 60);
        assert_eq!(m.diverged, 0);
    }

    #[test]
    fn sustained_difference_raises_and_recovery_clears() {
        let mut m = Monitor::default();
        let mut raised = false;
        for o in 0..40u64 {
            m.push(0, o, flat(100));
            m.push(1, o, flat(100));
            m.evaluate();
        }
        for o in 40..80u64 {
            m.push(0, o, flat(100));
            m.push(1, o, flat(180));
            if m.evaluate() == Some(State::Diverged) {
                raised = true;
            }
        }
        assert!(raised && m.state() == State::Diverged);
        let mut cleared = false;
        for o in 80..200u64 {
            m.push(0, o, flat(100));
            m.push(1, o, flat(100));
            if m.evaluate() == Some(State::Ok) {
                cleared = true;
            }
        }
        assert!(cleared && m.state() == State::Ok);
    }

    #[test]
    fn single_wrong_frame_does_not_alarm() {
        let mut m = Monitor::default();
        for o in 0..100u64 {
            m.push(0, o, flat(100));
            m.push(1, o, flat(if o == 50 { 250 } else { 100 }));
            assert_ne!(m.evaluate(), Some(State::Diverged));
        }
        assert_eq!(m.state(), State::Ok);
    }

    #[test]
    fn unmatched_origins_are_never_compared() {
        let mut m = Monitor::default();
        for o in 0..60u64 {
            m.push(0, o * 2, flat(10));
            m.push(1, o * 2 + 1, flat(250));
            m.evaluate();
        }
        assert_eq!(m.compared, 0);
        assert_eq!(m.state(), State::Unavailable);
    }

    #[test]
    fn late_standby_is_compared_when_it_arrives() {
        let mut m = Monitor::default();
        for o in 0..10u64 {
            m.push(0, o, flat(100));
        }
        m.evaluate();
        assert_eq!(m.compared, 0);
        for o in 0..10u64 {
            m.push(1, o, flat(100));
        }
        m.evaluate();
        assert_eq!(m.compared, 10);
    }
}
