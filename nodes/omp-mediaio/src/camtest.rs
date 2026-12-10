//! Messung einer gefilmten Prüftafel (Kamera/Handy filmt einen Bildschirm, der zu jeder vollen Sekunde der Server-Uhr kurz
//! weiß aufblitzt und piept, `testsignal.html` des WebRTC-Gateways). Aus der Ankunftszeit von Blitz und Piep folgen die
//! Latenz von Bild und Ton einschließlich Sensor und Mikrofon sowie der A/V-Versatz. Es wird nur die mittlere Helligkeit
//! bzw. der Spitzenpegel gebraucht, kein Auffinden eines Musters im schräg gefilmten Bild.
//!
//! Grenzen: Latenz nur eindeutig unter 1 s; Anzeige- und Lautsprecherverzögerung des Prüfgeräts stecken mit im Wert.

use std::collections::VecDeque;

const PERIOD_MS: f64 = 1000.0;
/// Fenster für Minimum/Maximum des Pegels.
const HISTORY_MS: u64 = 2500;
const KEEP: usize = 10;
const NEEDED: usize = 3;

/// Findet steigende Flanken in einem Pegelverlauf und prüft, ob sie im Sekundentakt kommen.
#[derive(Default)]
pub struct EdgeTimer {
    history: VecDeque<(u64, f64)>,
    high: bool,
    onsets: VecDeque<u64>,
}

impl EdgeTimer {
    /// `at_ms`: Server-Zeit der Ankunft; `min_contrast`: Mindestabstand zwischen dunkel/leise und hell/laut.
    pub fn feed(&mut self, at_ms: u64, level: f64, min_contrast: f64) {
        self.history.push_back((at_ms, level));
        while self.history.front().is_some_and(|(t, _)| at_ms.saturating_sub(*t) > HISTORY_MS) {
            self.history.pop_front();
        }
        let (lo, hi) = self.history.iter().fold((f64::MAX, f64::MIN), |(lo, hi), (_, v)| (lo.min(*v), hi.max(*v)));
        if hi - lo < min_contrast {
            self.high = false;
            return;
        }
        let high = level > lo + (hi - lo) / 2.0;
        if high && !self.high && self.onsets.back().is_none_or(|last| at_ms.saturating_sub(*last) > 500) {
            if self.onsets.len() == KEEP {
                self.onsets.pop_front();
            }
            self.onsets.push_back(at_ms);
        }
        self.high = high;
    }

    /// Latenz in ms (Median); `None`, solange nicht mehrere Flanken im Sekundenabstand gesehen wurden oder sie veraltet sind.
    pub fn latency_ms(&self, now_ms: u64) -> Option<f64> {
        let last = *self.onsets.back()?;
        if now_ms.saturating_sub(last) > 3000 {
            return None;
        }
        let periodic: Vec<f64> = self
            .onsets
            .iter()
            .zip(self.onsets.iter().skip(1))
            .filter(|(a, b)| ((**b - **a) as f64 - PERIOD_MS).abs() < 150.0)
            .map(|(_, b)| (*b % PERIOD_MS as u64) as f64)
            .collect();
        if periodic.len() < NEEDED - 1 {
            return None;
        }
        // Werte um den Sekundenwechsel (990 ms und 10 ms) gehören zusammen: relativ zum ersten Wert mitteln.
        let reference = periodic[0];
        let mut rel: Vec<f64> = periodic.iter().map(|v| wrap(v - reference)).collect();
        rel.sort_by(f64::total_cmp);
        Some((reference + rel[rel.len() / 2]).rem_euclid(PERIOD_MS))
    }
}

/// Auf (−500, 500] ms falten.
fn wrap(ms: f64) -> f64 {
    let m = ms.rem_euclid(PERIOD_MS);
    if m > PERIOD_MS / 2.0 { m - PERIOD_MS } else { m }
}

/// A/V-Versatz in Projektkonvention (wie `avmarker`): positiv = Ton eilt dem Bild voraus.
pub fn av_offset_ms(video_latency: f64, audio_latency: f64) -> f64 {
    wrap(video_latency - audio_latency)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn feed(t: &mut EdgeTimer, latency: u64, step: u64) -> u64 {
        let base = 1_800_000_000_000u64;
        let mut now = base;
        while now < base + 6000 {
            let phase = (now - latency) % 1000;
            t.feed(now, if phase < 80 { 220.0 } else { 20.0 }, 60.0);
            now += step;
        }
        now
    }

    #[test]
    fn periodic_flashes_give_latency() {
        for latency in [5u64, 180, 990] {
            let mut t = EdgeTimer::default();
            let now = feed(&mut t, latency, 5);
            let got = t.latency_ms(now).expect("Messwert");
            assert!(wrap(got - latency as f64).abs() <= 5.0, "{latency} → {got}");
        }
    }

    #[test]
    fn flat_or_aperiodic_picture_gives_nothing() {
        let mut t = EdgeTimer::default();
        for i in 0..200u64 {
            t.feed(i * 40, 100.0, 60.0);
        }
        assert_eq!(t.latency_ms(8000), None);
        let mut t = EdgeTimer::default();
        for i in 0..200u64 {
            t.feed(i * 40, if (i / 17) % 2 == 0 { 20.0 } else { 220.0 }, 60.0);
        }
        assert_eq!(t.latency_ms(8000), None);
    }

    #[test]
    fn offset_sign_matches_project_convention() {
        assert_eq!(av_offset_ms(200.0, 150.0), 50.0); // Ton früher da: eilt voraus
        assert_eq!(av_offset_ms(10.0, 990.0), 20.0);
    }
}
