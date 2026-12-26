//! Biquads (Transposed Direct Form II) und die K-Bewertung aus ITU-R BS.1770 (Koeffizienten für 48 kHz).

use crate::RATE;

#[derive(Clone, Copy)]
pub struct Biquad {
    b: [f32; 3],
    a: [f32; 2],
    z: [f32; 2],
}

impl Default for Biquad {
    fn default() -> Self {
        Self { b: [1.0, 0.0, 0.0], a: [0.0; 2], z: [0.0; 2] }
    }
}

impl Biquad {
    fn set(&mut self, b: [f32; 3], a: [f32; 3]) {
        self.b = b.map(|v| v / a[0]);
        self.a = [a[1] / a[0], a[2] / a[0]];
    }

    fn angle(hz: f32, q: f32) -> (f32, f32) {
        let w = std::f32::consts::TAU * hz / RATE as f32;
        (w.cos(), w.sin() / (2.0 * q))
    }

    pub fn set_high_pass(&mut self, hz: f32) {
        let (cos, alpha) = Self::angle(hz, std::f32::consts::FRAC_1_SQRT_2);
        self.set([(1.0 + cos) / 2.0, -(1.0 + cos), (1.0 + cos) / 2.0], [1.0 + alpha, -2.0 * cos, 1.0 - alpha]);
    }

    pub fn high_pass(hz: f32) -> Self {
        let mut f = Self::default();
        f.set_high_pass(hz);
        f
    }

    pub fn low_pass(hz: f32) -> Self {
        let (cos, alpha) = Self::angle(hz, std::f32::consts::FRAC_1_SQRT_2);
        let mut f = Self::default();
        f.set([(1.0 - cos) / 2.0, 1.0 - cos, (1.0 - cos) / 2.0], [1.0 + alpha, -2.0 * cos, 1.0 - alpha]);
        f
    }

    pub fn set_peak(&mut self, hz: f32, gain_db: f32, q: f32) {
        let (cos, alpha) = Self::angle(hz, q);
        let a = 10f32.powf(gain_db / 40.0);
        self.set([1.0 + alpha * a, -2.0 * cos, 1.0 - alpha * a], [1.0 + alpha / a, -2.0 * cos, 1.0 - alpha / a]);
    }

    #[inline]
    pub fn run(&mut self, x: f32) -> f32 {
        let y = self.b[0] * x + self.z[0];
        self.z[0] = self.b[1] * x - self.a[0] * y + self.z[1];
        self.z[1] = self.b[2] * x - self.a[1] * y;
        y
    }
}

/// Vorfilter (Höhen-Anhebung) und Hochpass der K-Bewertung.
#[derive(Clone, Copy)]
pub struct KWeight([Biquad; 2]);

impl Default for KWeight {
    fn default() -> Self {
        let shelf = Biquad { b: [1.535_124_9, -2.691_696_2, 1.198_392_8], a: [-1.690_659_3, 0.732_480_77], z: [0.0; 2] };
        let high = Biquad { b: [1.0, -2.0, 1.0], a: [-1.990_047_5, 0.990_072_25], z: [0.0; 2] };
        Self([shelf, high])
    }
}

impl KWeight {
    #[inline]
    pub fn run(&mut self, x: f32) -> f32 {
        let y = self.0[0].run(x);
        self.0[1].run(y)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn k_weighting_reference_tone() {
        // BS.1770: ein Sinus mit 0 dBFS bei 997 Hz in einem Kanal misst −3,01 LUFS.
        let mut k = KWeight::default();
        let n = 48_000;
        let power: f32 = (0..n).map(|i| k.run((std::f32::consts::TAU * 997.0 * i as f32 / 48_000.0).sin()).powi(2)).skip(4800).sum::<f32>() / (n - 4800) as f32;
        assert!((-0.691 + 10.0 * power.log10() + 3.01).abs() < 0.05);
    }
}
