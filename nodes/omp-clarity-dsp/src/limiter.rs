//! Spitzenbegrenzer mit Vorausschau und vierfacher Überabtastung für Spitzen zwischen den Samples. Gemeinsame Verstärkung
//! für alle Kanäle.

/// Vorausschau in Samples (1,5 ms).
const LOOK: usize = 72;
/// Halbe Länge des Überabtastfilters.
const HALF: usize = 6;
/// Verzögerung des Ausgangs gegen den Eingang.
pub const DELAY: usize = LOOK - 1 + HALF;
const TAPS: usize = 2 * HALF;
/// Anstieg der Verstärkung je Sample (≈ 100 ms von 0 auf 1).
const RELEASE: f32 = 1.0 / 4800.0;

pub struct Limiter {
    ceiling: f32,
    phases: [[f32; TAPS]; 3],
    history: Vec<[f32; TAPS]>,
    delay: Vec<[f32; DELAY]>,
    pos: usize,
    need: [f32; LOOK],
    held: [f32; LOOK],
    index: usize,
    last: f32,
    sum: f32,
}

impl Limiter {
    pub fn new(channels: usize, ceiling: f32) -> Self {
        // Gefensterter Sinc an den Stellen 1/4, 2/4, 3/4 zwischen zwei Samples.
        let phases = std::array::from_fn(|p| {
            let frac = (p + 1) as f32 / 4.0;
            std::array::from_fn(|k| {
                let d = k as f32 - (HALF - 1) as f32 - frac;
                let x = std::f32::consts::PI * d;
                (x.sin() / x) * (0.5 + 0.5 * (x / HALF as f32).cos())
            })
        });
        Self {
            // Etwas Reserve für den Schätzfehler der Überabtastung.
            ceiling: ceiling * 0.98,
            phases,
            history: vec![[0.0; TAPS]; channels],
            delay: vec![[0.0; DELAY]; channels],
            pos: 0,
            need: [1.0; LOOK],
            held: [1.0; LOOK],
            index: 0,
            last: 1.0,
            sum: LOOK as f32,
        }
    }

    pub fn process(&mut self, io: &mut [Vec<f32>]) {
        let len = io.first().map_or(0, Vec::len);
        for n in 0..len {
            let mut peak = 0.0f32;
            for (c, ch) in io.iter_mut().enumerate().take(self.history.len()) {
                let x = ch[n];
                let h = &mut self.history[c];
                h.copy_within(1.., 0);
                h[TAPS - 1] = x;
                // Sample in der Mitte des Fensters und die drei Zwischenwerte danach.
                peak = peak.max(h[HALF - 1].abs());
                for phase in &self.phases {
                    peak = peak.max(h.iter().zip(phase).map(|(a, b)| a * b).sum::<f32>().abs());
                }
                ch[n] = std::mem::replace(&mut self.delay[c][self.pos], x);
            }
            self.pos = (self.pos + 1) % DELAY;
            // Der Zwischenwert hinter dem vorigen Sample gehört auch zu diesem: beide begrenzen.
            let need = if peak > self.ceiling { self.ceiling / peak } else { 1.0 };
            let previous = self.need[(self.index + LOOK - 1) % LOOK];
            self.need[self.index] = need;
            let window = self.need.iter().copied().fold(previous.min(1.0), f32::min);
            self.last = window.min(self.last + RELEASE);
            self.sum += self.last - self.held[self.index];
            self.held[self.index] = self.last;
            self.index = (self.index + 1) % LOOK;
            if self.index == 0 {
                // Rundungsfehler der laufenden Summe nicht anhäufen.
                self.sum = self.held.iter().sum();
            }
            let gain = (self.sum / LOOK as f32).min(1.0);
            if gain < 1.0 {
                io.iter_mut().for_each(|ch| ch[n] *= gain);
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Wahre Spitze durch achtfache Überabtastung mit langem Filter.
    fn true_peak(x: &[f32]) -> f32 {
        let mut peak = 0.0f32;
        for n in 64..x.len() - 64 {
            for p in 0..8 {
                let t = n as f32 + p as f32 / 8.0;
                let v: f32 = (n - 32..n + 33)
                    .map(|k| {
                        let a = std::f32::consts::PI * (t - k as f32);
                        let sinc = if a.abs() < 1e-6 { 1.0 } else { a.sin() / a };
                        x[k] * sinc * (0.5 + 0.5 * (a / 33.0).cos())
                    })
                    .sum();
                peak = peak.max(v.abs());
            }
        }
        peak
    }

    #[test]
    fn keeps_minus_one_dbtp_on_intersample_peaks() {
        let ceiling = 10f32.powf(-1.0 / 20.0);
        for (hz, phase) in [(12_000.0, 0.785), (997.0, 0.0), (7_351.0, 0.3)] {
            let mut l = Limiter::new(1, ceiling);
            let x: Vec<f32> = (0..9600).map(|n| 1.3 * (std::f32::consts::TAU * hz * n as f32 / 48_000.0 + phase).sin()).collect();
            let mut io = vec![x];
            l.process(&mut io);
            let db = 20.0 * (true_peak(&io[0][2000..]) / ceiling).log10();
            assert!(db < 0.3, "{hz} Hz: {db} dB über der Grenze");
            assert!(db > -2.0, "{hz} Hz: zu stark begrenzt ({db} dB)");
        }
    }

    #[test]
    fn leaves_quiet_signals_untouched_and_delays_them() {
        let mut l = Limiter::new(1, 0.9);
        let x: Vec<f32> = (0..1000).map(|n| 0.5 * (n as f32 * 0.1).sin()).collect();
        let mut io = vec![x.clone()];
        l.process(&mut io);
        assert_eq!(&io[0][DELAY..], &x[..1000 - DELAY]);
    }
}
