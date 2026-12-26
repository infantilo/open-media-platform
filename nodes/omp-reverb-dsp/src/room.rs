//! Gerechnete Räume (§5.1): Spiegelquellen des Quaders für die frühen Reflexionen, danach je
//! Oktavband abklingendes Rauschen. Der Direktschall ist **nicht** enthalten (er ist der
//! Dry-Weg); die Zeit 0 der Antwort ist seine Ankunft. Gleiche Eingaben = gleiche Antwort.

use realfft::RealFftPlanner;
use realfft::num_complex::Complex32;
use serde::{Deserialize, Serialize};

use crate::RATE;
use crate::layout::Layout;

pub const BANDS: [f32; 8] = [63.0, 125.0, 250.0, 500.0, 1000.0, 2000.0, 4000.0, 8000.0];
const SPEED: f32 = 343.0;
const MAX_EARLY_S: f32 = 0.08;
const MAX_LEN_S: f32 = 10.0;

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", deny_unknown_fields)]
pub struct Room {
    pub length_m: f32,
    pub width_m: f32,
    pub height_m: f32,
    /// Nachhallzeit je Oktavband 63 Hz … 8 kHz in Sekunden.
    pub rt60_s: [f32; 8],
    /// Abstand Quelle – Hörort.
    pub distance_m: f32,
    /// Pegel der frühen Reflexionen (0 … 2, 1 = physikalisch).
    pub early: f32,
    /// Pegel des späten Halls (0 … 2).
    pub late: f32,
    pub seed: u64,
}

impl Room {
    pub fn validate(&self) -> Result<(), String> {
        let within = |name: &str, v: f32, lo: f32, hi: f32| {
            if v.is_finite() && v >= lo && v <= hi { Ok(()) } else { Err(format!("{name}: {lo} bis {hi} erlaubt")) }
        };
        within("lengthM", self.length_m, 2.0, 100.0)?;
        within("widthM", self.width_m, 2.0, 100.0)?;
        within("heightM", self.height_m, 2.0, 100.0)?;
        for t in self.rt60_s {
            within("rt60S", t, 0.05, MAX_LEN_S)?;
        }
        within("distanceM", self.distance_m, 0.3, 50.0)?;
        within("early", self.early, 0.0, 2.0)?;
        within("late", self.late, 0.0, 2.0)
    }

    fn volume(&self) -> f32 {
        self.length_m * self.width_m * self.height_m
    }
}

/// Werksräume: (ID, Raum).
pub fn presets() -> Vec<(&'static str, Room)> {
    let room = |l, w, h, rt: [f32; 8], d, early, seed| Room { length_m: l, width_m: w, height_m: h, rt60_s: rt, distance_m: d, early, late: 1.0, seed };
    vec![
        ("booth", room(2.4, 2.1, 2.3, [0.25, 0.22, 0.2, 0.18, 0.17, 0.16, 0.15, 0.13], 0.6, 1.0, 1)),
        ("studio", room(7.3, 5.4, 3.2, [0.55, 0.5, 0.45, 0.42, 0.4, 0.38, 0.34, 0.28], 1.8, 1.0, 2)),
        ("meeting", room(9.1, 6.2, 3.0, [0.9, 0.85, 0.75, 0.7, 0.65, 0.6, 0.5, 0.4], 2.5, 1.0, 3)),
        ("theatre", room(24.0, 17.0, 9.0, [1.5, 1.4, 1.25, 1.15, 1.1, 1.0, 0.85, 0.65], 8.0, 1.0, 4)),
        ("concerthall", room(41.0, 23.0, 16.0, [2.6, 2.4, 2.2, 2.1, 2.0, 1.8, 1.5, 1.0], 12.0, 1.0, 5)),
        ("church", room(52.0, 21.0, 19.0, [5.0, 4.8, 4.4, 4.0, 3.6, 3.0, 2.2, 1.4], 15.0, 0.8, 6)),
        ("plate", room(4.0, 3.0, 2.0, [1.2, 1.5, 1.9, 2.1, 2.2, 2.1, 1.9, 1.5], 0.5, 0.0, 7)),
        ("hall", room(35.0, 28.0, 10.0, [3.2, 3.0, 2.7, 2.4, 2.2, 1.9, 1.5, 1.0], 10.0, 0.9, 8)),
    ]
}

/// Kleiner deterministischer Zufallsgenerator (SplitMix64).
pub struct Rng(u64);

impl Rng {
    pub fn new(seed: u64) -> Self {
        Self(seed)
    }

    pub fn uniform(&mut self) -> f64 {
        self.0 = self.0.wrapping_add(0x9e37_79b9_7f4a_7c15);
        let mut z = self.0;
        z = (z ^ (z >> 30)).wrapping_mul(0xbf58_476d_1ce4_e5b9);
        z = (z ^ (z >> 27)).wrapping_mul(0x94d0_49bb_1331_11eb);
        z ^= z >> 31;
        (z >> 11) as f64 / (1u64 << 53) as f64
    }

    fn gauss(&mut self) -> f32 {
        let u = self.uniform().max(1e-12);
        let v = self.uniform();
        ((-2.0 * u.ln()).sqrt() * (std::f64::consts::TAU * v).cos()) as f32
    }
}

/// Lautsprecher (Azimut in Grad, positiv = links) je Ausgangs-Layout, ohne LFE:
/// Reihenfolge wie [`Layout::reverb_channels`].
fn speakers(layout: Layout) -> &'static [f32] {
    match layout {
        Layout::Mono => &[0.0],
        Layout::Stereo => &[30.0, -30.0],
        Layout::Surround51 => &[30.0, -30.0, 0.0, 110.0, -110.0],
    }
}

/// Leistungstreue Gewichte je Lautsprecher für eine Einfallsrichtung.
fn pan(layout: Layout, azimuth: f32, gains: &mut [f32]) {
    gains.fill(0.0);
    match layout {
        Layout::Mono => gains[0] = 1.0,
        Layout::Stereo => {
            // Hinten nach vorn spiegeln, dann zwischen ±30° (darüber: ganz außen) verteilen.
            let front = if azimuth.abs() > 90.0 { azimuth.signum() * (180.0 - azimuth.abs()) } else { azimuth };
            let pos = ((front / 60.0).clamp(-0.5, 0.5) + 0.5) * std::f32::consts::FRAC_PI_2;
            gains[0] = pos.sin();
            gains[1] = pos.cos();
        }
        Layout::Surround51 => {
            // Kreis: C(0) L(30) Ls(110) Rs(250) R(330).
            const RING: [(f32, usize); 6] = [(0.0, 2), (30.0, 0), (110.0, 3), (250.0, 4), (330.0, 1), (360.0, 2)];
            let a = azimuth.rem_euclid(360.0);
            for w in RING.windows(2) {
                let ((a0, s0), (a1, s1)) = (w[0], w[1]);
                if a >= a0 && a <= a1 {
                    let pos = (a - a0) / (a1 - a0) * std::f32::consts::FRAC_PI_2;
                    gains[s0] = pos.cos();
                    gains[s1] = pos.sin();
                    break;
                }
            }
        }
    }
}

/// Gewicht des Bandes `band` bei der Frequenz `f`; alle Bänder summieren sich zu 1
/// (Kosinus-Übergänge auf der logarithmischen Frequenzachse).
fn band_weight(band: usize, f: f32) -> f32 {
    let pos = if f <= BANDS[0] { 0.0 } else { (f / BANDS[0]).log2().min((BANDS.len() - 1) as f32) };
    let d = (pos - band as f32).abs();
    if d >= 1.0 { 0.0 } else { (d * std::f32::consts::FRAC_PI_2).cos().powi(2) }
}

/// Impulsantworten eines Raums: `sources` Quellorte (1 oder 2, links/rechts) × die verhallten
/// Kanäle von `output`, in der Reihenfolge `Quelle 0: Kanal 0…, Quelle 1: …`.
pub fn render(room: &Room, sources: usize, output: Layout) -> Result<Vec<Vec<f32>>, String> {
    room.validate()?;
    let rate = RATE as f32;
    let speakers = speakers(output);
    let channels = speakers.len();
    let longest = room.rt60_s.iter().copied().fold(0.0, f32::max);
    let len = ((longest.min(MAX_LEN_S)) * rate) as usize;
    let mix_s = (room.volume().sqrt() / 1000.0 * 2.0).clamp(0.01, MAX_EARLY_S);
    let pad = 2048;
    let size = (len + pad * 2).next_power_of_two();
    let mut planner = RealFftPlanner::<f32>::new();
    let forward = planner.plan_fft_forward(size);
    let inverse = planner.plan_fft_inverse(size);

    let surface = 2.0 * (room.length_m * room.width_m + room.length_m * room.height_m + room.width_m * room.height_m);
    // Reflexionsfaktor (Druck) je Band aus Eyring.
    let beta: Vec<f32> = room.rt60_s.iter().map(|t| (-0.161 * room.volume() / (surface * t)).exp().sqrt()).collect();

    // Hörort und Quellen im Raum (x = Länge nach vorn, y = Breite nach links, z = Höhe).
    let dims = [room.length_m, room.width_m, room.height_m];
    let distance = room.distance_m.min(room.length_m * 0.8);
    let listener = [room.length_m * 0.57, room.width_m * 0.47, (1.5f32).min(room.height_m * 0.6)];
    let mut result = Vec::with_capacity(sources * channels);
    for source_index in 0..sources.clamp(1, 2) {
        let spread = match (sources, source_index) {
            (1, _) => 0.0,
            (_, 0) => room.width_m * 0.17,
            _ => -room.width_m * 0.19,
        };
        let source = [(listener[0] + distance).min(dims[0] - 0.2), (listener[1] + spread).clamp(0.2, dims[1] - 0.2), listener[2]];
        let direct = (0..3).map(|a| (source[a] - listener[a]).powi(2)).sum::<f32>().sqrt().max(0.3);

        // Frühe Reflexionen: je Kanal und Band eine Impulsfolge.
        let mut early = vec![vec![vec![0.0f32; size]; BANDS.len()]; channels];
        let reach = direct + SPEED * mix_s;
        let order: [i32; 3] = std::array::from_fn(|a| (reach / (2.0 * dims[a])).ceil() as i32);
        let mut gains = vec![0.0f32; channels];
        let mut jitter = Rng::new(room.seed ^ 0x5eed ^ source_index as u64);
        for nx in -order[0]..=order[0] {
            for ny in -order[1]..=order[1] {
                for nz in -order[2]..=order[2] {
                    let n = [nx, ny, nz];
                    for mirror in 0..8u32 {
                        let mut pos = [0.0f32; 3];
                        let mut hits = 0;
                        for a in 0..3 {
                            let m = (mirror >> a & 1) as i32;
                            let sign = if m == 0 { 1.0 } else { -1.0 };
                            pos[a] = sign * source[a] + 2.0 * n[a] as f32 * dims[a];
                            hits += (n[a] - m).abs() + n[a].abs();
                        }
                        if hits == 0 {
                            continue; // Direktschall
                        }
                        // Leicht verwürfelt gegen Flatterechos und Kammfilter.
                        let rel: [f32; 3] = std::array::from_fn(|a| pos[a] - listener[a] + (jitter.uniform() as f32 - 0.5) * 0.1);
                        let r = rel.iter().map(|v| v * v).sum::<f32>().sqrt();
                        let delay = (r - direct) / SPEED;
                        if delay <= 0.0 || delay > mix_s {
                            continue;
                        }
                        pan(output, rel[1].atan2(rel[0]).to_degrees(), &mut gains);
                        let at = delay * rate + pad as f32;
                        let (i, frac) = (at.floor() as usize, at.fract());
                        for (c, g) in gains.iter().enumerate().filter(|(_, g)| **g > 0.0) {
                            for (b, band) in early[c].iter_mut().enumerate() {
                                let amp = room.early * g * direct / r * beta[b].powi(hits);
                                band[i] += amp * (1.0 - frac);
                                band[i + 1] += amp * frac;
                            }
                        }
                    }
                }
            }
        }

        // Später Hall: Energie je Sample wie die Echodichte des Spiegelquellenmodells,
        // auf die Kanäle verteilt; unabhängiges Rauschen je Kanal.
        let late_amp = room.late * (4.0 * std::f32::consts::PI * SPEED * direct * direct / (room.volume() * rate * channels as f32)).sqrt();
        let fade_from = (mix_s * 0.5 * rate) as usize;
        let fade_to = (mix_s * rate) as usize;
        for (c, bands) in early.iter_mut().enumerate() {
            let mut rng = Rng::new(room.seed.wrapping_mul(0x100_0001).wrapping_add((source_index * channels + c) as u64 + 1));
            let noise: Vec<f32> = (0..len).map(|_| rng.gauss()).collect();
            let mut spectrum = vec![Complex32::default(); size / 2 + 1];
            let mut part = vec![Complex32::default(); size / 2 + 1];
            for (b, band) in bands.iter_mut().enumerate() {
                let t60 = room.rt60_s[b];
                for (n, x) in noise.iter().enumerate() {
                    let fade = if n >= fade_to {
                        1.0
                    } else if n <= fade_from {
                        0.0
                    } else {
                        let p = (n - fade_from) as f32 / (fade_to - fade_from).max(1) as f32;
                        (p * std::f32::consts::FRAC_PI_2).sin()
                    };
                    let t = n as f32 / rate + direct / SPEED;
                    band[pad + n] += x * fade * late_amp * (-6.907_755 * t / t60).exp();
                }
                forward.process(band, &mut part).map_err(|e| e.to_string())?;
                for (i, (s, p)) in spectrum.iter_mut().zip(&part).enumerate() {
                    let w = band_weight(b, i as f32 * rate / size as f32);
                    *s += p * w;
                }
            }
            let mut time = vec![0.0f32; size];
            spectrum[0].im = 0.0;
            if let Some(last) = spectrum.last_mut() {
                last.im = 0.0;
            }
            inverse.process(&mut spectrum, &mut time).map_err(|e| e.to_string())?;
            let mut ir: Vec<f32> = time[pad..pad + len].iter().map(|v| v / size as f32).collect();
            // Letzte 50 ms ausblenden.
            let fade = (RATE as usize / 20).min(ir.len());
            let start = ir.len() - fade;
            for (i, v) in ir[start..].iter_mut().enumerate() {
                *v *= 1.0 - (i + 1) as f32 / fade as f32;
            }
            result.push(ir);
        }
    }
    Ok(result)
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Nachhallzeit aus der Rückwärtsintegration (T30: −5 bis −35 dB) im Band `f`.
    fn rt60(ir: &[f32], f: f32) -> f32 {
        // Bandpass (Biquad, Q ≈ 1,4 = eine Oktave), zweimal.
        let w = std::f32::consts::TAU * f / RATE as f32;
        let alpha = w.sin() / (2.0 * 1.414);
        let (b0, a0, a1, a2) = (alpha, 1.0 + alpha, -2.0 * w.cos(), 1.0 - alpha);
        let mut x = ir.to_vec();
        for _ in 0..2 {
            let (mut x1, mut x2, mut y1, mut y2) = (0.0, 0.0, 0.0, 0.0);
            for v in x.iter_mut() {
                let y = (b0 * *v - b0 * x2 - a1 * y1 - a2 * y2) / a0;
                (x2, x1, y2, y1) = (x1, *v, y1, y);
                *v = y;
            }
        }
        let mut acc = 0.0f64;
        let mut curve: Vec<f64> = x.iter().rev().map(|v| { acc += (*v as f64).powi(2); acc }).collect();
        curve.reverse();
        let total = curve[0];
        let at = |db: f64| curve.iter().position(|e| 10.0 * (e / total).log10() <= db).unwrap() as f32 / RATE as f32;
        (at(-35.0) - at(-5.0)) * 2.0
    }

    #[test]
    fn reverberation_time_matches_the_request() {
        let mut room = presets().remove(3).1;
        room.rt60_s = [1.6, 1.6, 1.5, 1.4, 1.2, 1.1, 0.9, 0.7];
        room.early = 0.0;
        let ir = render(&room, 1, Layout::Mono).unwrap().remove(0);
        for (b, f) in BANDS.iter().enumerate().skip(2) {
            let got = rt60(&ir, *f);
            // Das Messfilter nimmt die Nachbarbänder mit; ±15 % decken das ab.
            assert!((got / room.rt60_s[b] - 1.0).abs() < 0.15, "{f} Hz: {got} statt {}", room.rt60_s[b]);
        }
    }

    #[test]
    fn deterministic_and_complete() {
        for (id, room) in presets() {
            assert!(room.validate().is_ok(), "{id}");
        }
        let room = presets().remove(1).1;
        let a = render(&room, 2, Layout::Surround51).unwrap();
        assert_eq!(a, render(&room, 2, Layout::Surround51).unwrap());
        assert_eq!(a.len(), 10);
        assert!(a.iter().all(|c| c.iter().all(|v| v.is_finite()) && c.iter().any(|v| v.abs() > 1e-6)));
        // Kanäle sind unabhängig (Umhüllung).
        let dot: f32 = a[0].iter().zip(&a[1]).skip(4000).map(|(x, y)| x * y).sum();
        let norm = |c: &[f32]| c.iter().skip(4000).map(|v| v * v).sum::<f32>().sqrt();
        assert!((dot / (norm(&a[0]) * norm(&a[1]))).abs() < 0.2);
    }

    #[test]
    fn panning_keeps_power() {
        let mut g = [0.0f32; 5];
        for az in (-180..=180).step_by(7) {
            pan(Layout::Surround51, az as f32, &mut g);
            assert!((g.iter().map(|v| v * v).sum::<f32>() - 1.0).abs() < 1e-4, "{az}");
        }
    }
}
