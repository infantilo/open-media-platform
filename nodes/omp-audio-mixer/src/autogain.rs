//! Einpegeln (Kap. 141): einige Sekunden messen, daraus die Eingangsverstärkung vorschlagen.
//! Reine Logik; Zeit und Messwerte kommen von außen.

/// Ein Messwert (400-ms-Block, alle 100 ms) am Detektorpunkt, also mit der aktuellen Eingangsverstärkung.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Slot {
    pub lufs: f64,
    /// Nennenswerter Anteil im Sprachband (sonst Brummen, Trittschall).
    pub speechy: bool,
    pub peak_db: f64,
}

/// Darunter ist es Raumgeräusch, keine Sprache.
const FLOOR_LUFS: f64 = -60.0;
/// Pausen: was so weit unter dem Mittel liegt, zählt nicht.
const RELATIVE_GATE_LU: f64 = 10.0;
/// Mindestens 2 s Sprache.
const MIN_SLOTS: usize = 20;
/// Höchster Spitzenwert nach dem Einpegeln.
const CEILING_DBFS: f64 = -6.0;
pub const GAIN_MIN_DB: f64 = -20.0;
pub const GAIN_MAX_DB: f64 = 40.0;

/// Ergebnis einer Messung: (gemessene Lautheit, vorgeschlagene Eingangsverstärkung), `None` = zu wenig Sprache.
pub fn evaluate(slots: &[Slot], current_gain_db: f64, target_lufs: f64) -> Option<(f64, f64)> {
    let speech: Vec<f64> = slots.iter().filter(|s| s.speechy && s.lufs > FLOOR_LUFS).map(|s| 10f64.powf(s.lufs / 10.0)).collect();
    let mean = |v: &[f64]| 10.0 * (v.iter().sum::<f64>() / v.len() as f64).log10();
    if speech.len() < MIN_SLOTS {
        return None;
    }
    let gate = 10f64.powf((mean(&speech) - RELATIVE_GATE_LU) / 10.0);
    let loud: Vec<f64> = speech.into_iter().filter(|e| *e >= gate).collect();
    if loud.len() < MIN_SLOTS {
        return None;
    }
    let measured = mean(&loud);
    let peak = slots.iter().map(|s| s.peak_db).fold(f64::NEG_INFINITY, f64::max);
    let gain = (current_gain_db + target_lufs - measured).min(current_gain_db + CEILING_DBFS - peak).clamp(GAIN_MIN_DB, GAIN_MAX_DB);
    Some((measured, (gain * 10.0).round() / 10.0))
}

/// Stand des Einpegelns eines Kanals.
#[derive(Clone, Debug, PartialEq)]
pub enum State {
    Measuring { until_ms: u64, target_lufs: f64, start_gain_db: f64 },
    /// Kanal war auf Sendung: nur Vorschlag.
    Proposed { measured_lufs: f64, gain_db: f64 },
    Applied { measured_lufs: f64, gain_db: f64, previous_db: f64 },
    Failed { reason: &'static str },
}

impl State {
    /// Abschluss einer Messung. `current_gain_db` anders als beim Start = von Hand verstellt.
    pub fn finish(&self, slots: &[Slot], current_gain_db: f64, on_air: bool) -> State {
        let State::Measuring { target_lufs, start_gain_db, .. } = *self else { return self.clone() };
        if (current_gain_db - start_gain_db).abs() > 0.05 {
            return State::Failed { reason: "manual" };
        }
        match evaluate(slots, current_gain_db, target_lufs) {
            None => State::Failed { reason: "noSpeech" },
            Some((measured_lufs, gain_db)) if on_air => State::Proposed { measured_lufs, gain_db },
            Some((measured_lufs, gain_db)) => State::Applied { measured_lufs, gain_db, previous_db: current_gain_db },
        }
    }

    pub fn to_json(&self, now_ms: u64) -> serde_json::Value {
        match self {
            State::Measuring { until_ms, .. } => serde_json::json!({"state": "measuring", "remainingS": until_ms.saturating_sub(now_ms).div_ceil(1000)}),
            State::Proposed { measured_lufs, gain_db } => serde_json::json!({"state": "proposed", "measuredLufs": measured_lufs, "proposalDb": gain_db}),
            State::Applied { measured_lufs, gain_db, previous_db } => serde_json::json!({"state": "applied", "measuredLufs": measured_lufs, "proposalDb": gain_db, "previousDb": previous_db}),
            State::Failed { reason } => serde_json::json!({"state": "failed", "reason": reason}),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Sprache mit Pausen: 3 s laut, 2 s Raumgeräusch.
    fn talk(lufs: f64, peak: f64) -> Vec<Slot> {
        let s = |lufs, speechy, peak_db| Slot { lufs, speechy, peak_db };
        (0..50).map(|i| if i % 5 < 3 { s(lufs + [-1.0, 1.0, 0.0][i % 3], true, peak) } else { s(-65.0, true, -55.0) }).collect()
    }

    fn start(target_lufs: f64, start_gain_db: f64) -> State {
        State::Measuring { until_ms: 5000, target_lufs, start_gain_db }
    }

    #[test]
    fn speech_with_pauses_hits_the_target_within_one_lu() {
        let done = start(-23.0, 0.0).finish(&talk(-41.0, -30.0), 0.0, false);
        let State::Applied { gain_db, previous_db, .. } = done else { panic!("{done:?}") };
        assert!((gain_db - 18.0).abs() < 1.0, "{gain_db}");
        assert_eq!(previous_db, 0.0);
        assert!(matches!(start(-23.0, 0.0).finish(&talk(-41.0, -30.0), 0.0, true), State::Proposed { .. }), "auf Sendung nur Vorschlag");
    }

    #[test]
    fn peaks_limit_the_gain_and_silence_hum_or_hand_fail() {
        let (_, gain) = evaluate(&talk(-41.0, -10.0), 0.0, -23.0).unwrap();
        assert_eq!(gain, 4.0, "Spitze −10 dBFS darf höchstens auf −6");
        let silent = vec![Slot { lufs: -75.0, speechy: true, peak_db: -70.0 }; 50];
        assert_eq!(start(-23.0, 0.0).finish(&silent, 0.0, false), State::Failed { reason: "noSpeech" });
        let hum = vec![Slot { lufs: -30.0, speechy: false, peak_db: -25.0 }; 50];
        assert_eq!(start(-23.0, 0.0).finish(&hum, 0.0, false), State::Failed { reason: "noSpeech" });
        assert_eq!(start(-23.0, 0.0).finish(&talk(-41.0, -30.0), 3.0, false), State::Failed { reason: "manual" });
    }
}
