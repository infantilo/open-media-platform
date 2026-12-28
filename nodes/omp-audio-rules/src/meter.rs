//! Sparsame Lautheitsmessung für Regler je Kanal: Momentary (400 ms) und Short-Term (3 s) aus
//! 100-ms-Teilsummen.
//!
//! `ebur128` summiert bei jeder Short-Term-Abfrage das ganze 3-s-Fenster neu. Bei einem Kanal ist das
//! egal, bei 16–32 Kanälen unnötig teuer. Hier liefert die Bibliothek weiterhin die K-Gewichtung und
//! Kanalwertung, aber nur für die jeweils letzten 100 ms; das Fenster entsteht aus einem Ring von 30
//! solchen Werten. Neue Messwerte gibt es also zehnmal je Sekunde.

use ebur128::{EbuR128, Mode};

/// 30 × 100 ms = 3 s (Short-Term), davon die letzten 4 = 400 ms (Momentary).
const SLOTS: usize = 30;
const MOMENTARY_SLOTS: usize = 4;
/// Versatz zwischen Energie und LUFS in BS.1770, so wie `ebur128` ihn verwendet.
const OFFSET: f64 = -0.691;

pub struct ShortTermMeter {
    ebu: EbuR128,
    channels: usize,
    slot_frames: usize,
    /// Rahmen, die für die laufende Teilsumme schon eingespeist sind.
    in_slot: usize,
    ring: [f64; SLOTS],
    next: usize,
    filled: usize,
}

impl ShortTermMeter {
    pub fn new(channels: u32, rate: u32) -> Result<Self, String> {
        let ebu = EbuR128::new(channels, rate, Mode::M).map_err(|e| format!("ebur128: {e}"))?;
        Ok(Self { ebu, channels: channels as usize, slot_frames: rate as usize / 10, in_slot: 0, ring: [0.0; SLOTS], next: 0, filled: 0 })
    }

    /// Speist interleaved F32-Samples ein; `true`, wenn dabei mindestens ein neuer Messwert entstand.
    pub fn push(&mut self, mut interleaved: &[f32]) -> bool {
        let mut updated = false;
        while interleaved.len() >= self.channels && self.channels > 0 {
            let frames = (interleaved.len() / self.channels).min(self.slot_frames - self.in_slot);
            let (now, rest) = interleaved.split_at(frames * self.channels);
            let _ = self.ebu.add_frames_f32(now);
            interleaved = rest;
            self.in_slot += frames;
            if self.in_slot == self.slot_frames {
                self.in_slot = 0;
                let lufs = self.ebu.loudness_window(100).unwrap_or(f64::NEG_INFINITY);
                self.ring[self.next] = if lufs.is_finite() { 10f64.powf((lufs - OFFSET) / 10.0) } else { 0.0 };
                self.next = (self.next + 1) % SLOTS;
                self.filled = (self.filled + 1).min(SLOTS);
                updated = true;
            }
        }
        updated
    }

    /// Lautheit der letzten 3 s; `None` bei digitaler Stille. Vor Ablauf von 3 s zählt der fehlende
    /// Teil als Stille (wie bei `ebur128`), s. [`Self::is_full`].
    pub fn short_term(&self) -> Option<f64> {
        self.window(SLOTS)
    }

    /// Lautheit der letzten 400 ms.
    pub fn momentary(&self) -> Option<f64> {
        self.window(MOMENTARY_SLOTS)
    }

    /// Ist das 3-s-Fenster ganz mit Signal seit dem letzten [`Self::clear`] gefüllt?
    pub fn is_full(&self) -> bool {
        self.filled == SLOTS
    }

    /// Messfenster leeren, z. B. nach einem Quellenwechsel.
    pub fn clear(&mut self) {
        self.ebu.reset();
        self.ring = [0.0; SLOTS];
        (self.next, self.filled, self.in_slot) = (0, 0, 0);
    }

    fn window(&self, slots: usize) -> Option<f64> {
        let sum: f64 = (1..=slots).map(|back| self.ring[(self.next + SLOTS - back) % SLOTS]).sum();
        (sum > 0.0).then(|| 10.0 * (sum / slots as f64).log10() + OFFSET)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    const RATE: u32 = 48_000;

    /// Stereo: Sinus, Rauschen, „Sprache“ (silbenweise modulierte Töne) und Pausen, je 4 s.
    fn material() -> Vec<f32> {
        let mut seed = 1u32;
        let mut out = Vec::new();
        for i in 0..(RATE as usize * 16) {
            let t = i as f64 / f64::from(RATE);
            seed = seed.wrapping_mul(1_103_515_245).wrapping_add(12_345);
            let noise = f64::from(seed >> 8) / f64::from(1u32 << 24) - 0.5;
            let v = match (t / 4.0) as usize {
                0 => 0.2 * (t * 997.0 * std::f64::consts::TAU).sin(),
                1 => 0.1 * noise,
                2 => {
                    let syllable = (t * 4.0 * std::f64::consts::TAU).sin().max(0.0);
                    0.3 * syllable * ((t * 180.0 * std::f64::consts::TAU).sin() + noise)
                }
                _ => if t.fract() < 0.3 { 0.15 * (t * 440.0 * std::f64::consts::TAU).sin() } else { 0.0 },
            };
            out.extend([v as f32, (v * 0.7) as f32]);
        }
        out
    }

    #[test]
    fn matches_ebur128_within_a_tenth_lu_and_ignores_block_size() {
        let audio = material();
        let mut meter = ShortTermMeter::new(2, RATE).unwrap();
        let mut reference = EbuR128::new(2, RATE, Mode::M | Mode::S).unwrap();
        // Blöcke mit ungerader Länge: die 100-ms-Grenzen liegen mitten darin.
        let slot = RATE as usize / 10 * 2;
        let mut compared = 0;
        for chunk in audio.chunks(slot) {
            for part in chunk.chunks(331 * 2) {
                meter.push(part);
            }
            reference.add_frames_f32(chunk).unwrap();
            for (ours, theirs) in [(meter.short_term(), reference.loudness_shortterm().unwrap()), (meter.momentary(), reference.loudness_momentary().unwrap())] {
                if theirs > -70.0 {
                    let ours = ours.expect("Messwert");
                    assert!((ours - theirs).abs() <= 0.1, "{ours} statt {theirs}");
                    compared += 1;
                }
            }
        }
        assert!(compared > 250, "{compared}");
    }

    #[test]
    fn silence_and_clear_give_no_value() {
        let mut m = ShortTermMeter::new(2, RATE).unwrap();
        assert!(!m.push(&[0.0; 200]), "noch keine 100 ms");
        assert!(m.push(&vec![0.0; 9600 * 2]));
        assert_eq!(m.short_term(), None);
        m.push(&vec![0.2; 9600 * 40]);
        assert!(m.is_full());
        m.clear();
        assert_eq!((m.momentary(), m.is_full()), (None, false));
    }
}
