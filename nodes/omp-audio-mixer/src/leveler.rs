//! Pegelautomatik je Kanal (Kap. 141): führt die Verstärkung so nach, dass die Short-Term-Lautheit
//! gegen ein Ziel läuft. Ohne Vorausschau (keine Zusatzlatenz), mit begrenzter Geschwindigkeit und
//! begrenztem Hub. Sie misst VOR ihrer eigenen Verstärkung (Vorwärtsregler).

use omp_audio_rules::meter::ShortTermMeter;

/// Nach Start oder Quellenwechsel so lange nur messen.
const SETTLE_SECONDS: f64 = 1.0;
/// Fällt die Momentary-Lautheit so weit unter die Short-Term-Lautheit, läuft das Signal gerade aus: halten.
const DROPOUT_DB: f64 = 3.0;
/// Höchsthub in einer aktiven AutoMix-Gruppe (gegen Aufschaukeln durch Übersprechen).
pub const AUTOMIX_LIMIT_DB: f64 = 3.0;

#[derive(Clone, Copy, PartialEq, Debug)]
pub struct LevelerParams {
    pub enabled: bool,
    pub target_lufs: f64,
    pub max_boost_db: f64,
    pub max_cut_db: f64,
    pub rise_db_per_s: f64,
    pub fall_db_per_s: f64,
    /// Unterhalb dieser Momentary-Lautheit gilt das Signal als Pause.
    pub gate_lufs: f64,
    /// Von der Bedienung angehalten.
    pub hold: bool,
}

impl Default for LevelerParams {
    fn default() -> Self {
        LevelerParams { enabled: false, target_lufs: -23.0, max_boost_db: 3.0, max_cut_db: 6.0, rise_db_per_s: 1.0, fall_db_per_s: 2.0, gate_lufs: -45.0, hold: false }
    }
}

pub struct Leveler {
    /// Erst beim ersten Einschalten angelegt.
    meter: Option<ShortTermMeter>,
    seconds: f64,
    gain_db: f64,
}

impl Leveler {
    pub fn new() -> Self {
        Leveler { meter: None, seconds: 0.0, gain_db: 0.0 }
    }

    /// Nach einem Neuaufbau des Zweigs (Quellenwechsel) mit der bisherigen Verstärkung weitermachen;
    /// gemessen wird neu.
    pub fn resume(gain_db: f64) -> Self {
        Leveler { gain_db, ..Self::new() }
    }

    pub fn gain_db(&self) -> f64 {
        self.gain_db
    }

    /// Short-Term-Lautheit vor der Regelung, solange die Automatik läuft.
    pub fn lufs(&self) -> Option<f64> {
        self.meter.as_ref().and_then(ShortTermMeter::short_term)
    }

    /// Verarbeitet einen Block (Stereo, verschränkt, noch ohne Regelverstärkung) und liefert die ab
    /// jetzt geltende Verstärkung in dB. `frozen`: Kanal ist zu (stumm, Fader unten, AFV-Tor zu).
    /// `narrow`: Kanal mischt in einer aktiven AutoMix-Gruppe mit.
    pub fn step(&mut self, block: &[f32], frozen: bool, narrow: bool, p: &LevelerParams) -> f64 {
        let secs = block.len() as f64 / 2.0 / 48_000.0;
        if !p.enabled {
            (self.meter, self.seconds) = (None, 0.0);
            // Ausschalten ohne Sprung zurück.
            self.gain_db = approach(self.gain_db, 0.0, p.fall_db_per_s.max(6.0) * secs);
            return self.gain_db;
        }
        if frozen || p.hold {
            return self.gain_db;
        }
        let meter = match &mut self.meter {
            Some(m) => m,
            none => match ShortTermMeter::new(2, 48_000) {
                Ok(m) => none.insert(m),
                Err(_) => return self.gain_db,
            },
        };
        meter.push(block);
        self.seconds += secs;
        let (Some(momentary), Some(short)) = (meter.momentary(), meter.short_term()) else { return self.gain_db };
        // Bis das 3-s-Fenster voll ist, zählt die Momentary-Lautheit (der Rest wäre scheinbare Stille).
        let measured = if meter.is_full() { short } else { momentary };
        if self.seconds < SETTLE_SECONDS || momentary < p.gate_lufs || momentary < measured - DROPOUT_DB {
            return self.gain_db;
        }
        let limit = |v: f64| if narrow { v.min(AUTOMIX_LIMIT_DB) } else { v };
        let desired = (p.target_lufs - measured).clamp(-limit(p.max_cut_db), limit(p.max_boost_db));
        let rate = if desired > self.gain_db { p.rise_db_per_s } else { p.fall_db_per_s };
        self.gain_db = approach(self.gain_db, desired, rate * secs);
        self.gain_db
    }
}

fn approach(from: f64, to: f64, max_step: f64) -> f64 {
    from + (to - from).clamp(-max_step, max_step)
}

#[cfg(test)]
mod tests {
    use super::*;

    /// 1-kHz-Sinus auf beiden Kanälen, Lautheit ≈ Spitzenpegel in dBFS.
    fn tone(lufs: f64, block: usize) -> Vec<f32> {
        let amp = 10f64.powf(lufs / 20.0);
        (0..480).flat_map(|i| {
            let v = (amp * ((block * 480 + i) as f64 * 1000.0 / 48_000.0 * std::f64::consts::TAU).sin()) as f32;
            [v, v]
        }).collect()
    }

    fn run(l: &mut Leveler, p: &LevelerParams, lufs: f64, seconds: f64, frozen: bool, narrow: bool) -> f64 {
        for b in 0..(seconds * 100.0) as usize {
            l.step(&tone(lufs, b), frozen, narrow, p);
        }
        l.gain_db()
    }

    fn on() -> LevelerParams {
        LevelerParams { enabled: true, max_boost_db: 9.0, max_cut_db: 12.0, ..LevelerParams::default() }
    }

    #[test]
    fn quiet_signal_rises_with_the_set_speed_up_to_the_limit() {
        let (mut l, p) = (Leveler::new(), on());
        let g = run(&mut l, &p, -35.0, 5.0, false, false);
        assert!((g - 4.0).abs() < 0.2, "1 s Einschwingen, dann 4 s × 1 dB/s: {g}");
        assert!((run(&mut l, &p, -35.0, 10.0, false, false) - 9.0).abs() < 0.01, "Höchsthub");
        assert!((run(&mut l, &p, -11.0, 20.0, false, false) - -12.0).abs() < 0.05, "Absenken bis zur Grenze");
        assert!((run(&mut Leveler::new(), &p, -35.0, 10.0, false, true) - AUTOMIX_LIMIT_DB).abs() < 0.01, "AutoMix-Gruppe");
    }

    #[test]
    fn silence_closed_channel_hold_and_restart_leave_the_gain_alone() {
        let (mut l, p) = (Leveler::new(), on());
        let g = run(&mut l, &p, -30.0, 4.0, false, false);
        assert!(g > 1.0);
        // Pause: höchstens der Nachlauf eines Momentary-Fensters.
        let after = run(&mut l, &p, -90.0, 5.0, false, false);
        assert!((after - g).abs() < 0.5, "{g} → {after}");
        assert_eq!(run(&mut l, &p, -30.0, 3.0, true, false), after, "Kanal zu");
        assert_eq!(run(&mut l, &LevelerParams { hold: true, ..p }, -30.0, 3.0, false, false), after);
        let mut fresh = Leveler::new();
        assert_eq!(run(&mut fresh, &p, -30.0, 0.9, false, false), 0.0, "erst messen");
        assert_eq!(run(&mut Leveler::resume(after), &p, -30.0, 0.9, false, false), after, "Quellenwechsel");
        let off = LevelerParams { enabled: false, ..p };
        assert!(run(&mut l, &off, -30.0, 2.0, false, false).abs() < 1e-9);
        assert_eq!(l.lufs(), None);
    }
}
