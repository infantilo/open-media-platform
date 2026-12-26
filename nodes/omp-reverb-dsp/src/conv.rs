//! Gleichmäßig partitionierte Faltung (Overlap-Save). Die Eingangsspektren werden einmal je
//! Eingang gerechnet, die Rücktransformation einmal je Ausgang. [`Convolver::process`] und
//! [`Switcher::process`] fordern keinen Speicher an.

use std::sync::Arc;

use realfft::num_complex::Complex32;
use realfft::{ComplexToReal, RealFftPlanner, RealToComplex};

use crate::BLOCK;

const FFT: usize = 2 * BLOCK;
const BINS: usize = BLOCK + 1;

/// Ein Weg der Matrix: Eingang → Ausgang mit eigener Impulsantwort.
pub struct Path {
    pub input: usize,
    pub output: usize,
    pub ir: Vec<f32>,
    pub gain: f32,
}

struct PreparedPath {
    input: usize,
    output: usize,
    /// `partitions × BINS`, Partition 0 zuerst.
    spectra: Split,
    partitions: usize,
}

/// Spektren mit getrennten Real- und Imaginärteilen: so kann der Compiler die Summe vektorisieren.
struct Split {
    re: Vec<f32>,
    im: Vec<f32>,
}

impl Split {
    fn zero(len: usize) -> Self {
        Self { re: vec![0.0; len], im: vec![0.0; len] }
    }

    fn fill_zero(&mut self) {
        self.re.fill(0.0);
        self.im.fill(0.0);
    }

    fn store(&mut self, at: usize, from: &[Complex32]) {
        for ((re, im), v) in self.re[at..].iter_mut().zip(&mut self.im[at..]).zip(from) {
            (*re, *im) = (v.re, v.im);
        }
    }
}

/// `sum += x · h` (komplex), alle vier Felder gleich lang.
#[inline]
fn accumulate(sum_re: &mut [f32], sum_im: &mut [f32], x_re: &[f32], x_im: &[f32], h_re: &[f32], h_im: &[f32]) {
    let n = sum_re.len();
    let (sum_im, x_re, x_im, h_re, h_im) = (&mut sum_im[..n], &x_re[..n], &x_im[..n], &h_re[..n], &h_im[..n]);
    for k in 0..n {
        sum_re[k] += x_re[k] * h_re[k] - x_im[k] * h_im[k];
        sum_im[k] += x_re[k] * h_im[k] + x_im[k] * h_re[k];
    }
}

struct Plans {
    forward: Arc<dyn RealToComplex<f32>>,
    inverse: Arc<dyn ComplexToReal<f32>>,
}

/// Faltung mit festem Satz an Impulsantworten samt Zustand.
pub struct Convolver {
    plans: Plans,
    inputs: usize,
    outputs: usize,
    paths: Vec<PreparedPath>,
    /// Ringlänge in Partitionen (längster Weg).
    depth: usize,
    head: usize,
    /// Je Eingang die letzten 2 Blöcke (Overlap-Save).
    history: Vec<Vec<f32>>,
    /// Je Eingang `depth × BINS`.
    ring: Vec<Split>,
    sum: Split,
    /// Arbeitsspektrum für die Transformationen.
    spectrum: Vec<Complex32>,
    time: Vec<f32>,
    fwd_scratch: Vec<Complex32>,
    inv_scratch: Vec<Complex32>,
}

impl Convolver {
    /// Rechnet die Spektren; nicht im Echtzeit-Thread aufrufen.
    pub fn new(inputs: usize, outputs: usize, paths: &[Path]) -> Result<Self, String> {
        let mut planner = RealFftPlanner::<f32>::new();
        let plans = Plans { forward: planner.plan_fft_forward(FFT), inverse: planner.plan_fft_inverse(FFT) };
        let mut fwd_scratch = plans.forward.make_scratch_vec();
        let mut time = vec![0.0f32; FFT];
        let mut spectrum = vec![Complex32::default(); BINS];
        let mut prepared = Vec::with_capacity(paths.len());
        for p in paths {
            if p.input >= inputs || p.output >= outputs {
                return Err(format!("Weg {}→{} liegt außerhalb von {inputs}×{outputs}", p.input, p.output));
            }
            if p.ir.iter().any(|v| !v.is_finite()) {
                return Err("Impulsantwort enthält nicht endliche Werte".into());
            }
            let partitions = p.ir.len().div_ceil(BLOCK);
            if partitions == 0 {
                return Err("leere Impulsantwort".into());
            }
            let mut spectra = Split::zero(partitions * BINS);
            for part in 0..partitions {
                time.fill(0.0);
                let start = part * BLOCK;
                let end = (start + BLOCK).min(p.ir.len());
                for (t, v) in time.iter_mut().zip(&p.ir[start..end]) {
                    // 1/FFT: die Rücktransformation skaliert nicht.
                    *t = v * p.gain / FFT as f32;
                }
                plans.forward.process_with_scratch(&mut time, &mut spectrum, &mut fwd_scratch).map_err(|e| e.to_string())?;
                spectra.store(part * BINS, &spectrum);
            }
            prepared.push(PreparedPath { input: p.input, output: p.output, spectra, partitions });
        }
        let depth = prepared.iter().map(|p| p.partitions).max().unwrap_or(1);
        let inv_scratch = plans.inverse.make_scratch_vec();
        Ok(Self {
            inputs,
            outputs,
            paths: prepared,
            depth,
            head: 0,
            history: vec![vec![0.0; FFT]; inputs],
            ring: (0..inputs).map(|_| Split::zero(depth * BINS)).collect(),
            sum: Split::zero(BINS),
            spectrum,
            time,
            fwd_scratch,
            inv_scratch,
            plans,
        })
    }

    pub fn inputs(&self) -> usize {
        self.inputs
    }

    pub fn outputs(&self) -> usize {
        self.outputs
    }

    /// Blöcke, bis nach dem letzten Eingangssignal alles ausgeklungen ist.
    pub fn tail_blocks(&self) -> usize {
        self.depth + 1
    }

    /// Summe über alle Wege `Partitionen` — Maß für die Rechenlast (§8).
    pub fn work(&self) -> usize {
        self.paths.iter().map(|p| p.partitions).sum()
    }

    pub fn reset(&mut self) {
        self.head = 0;
        self.history.iter_mut().for_each(|h| h.fill(0.0));
        self.ring.iter_mut().for_each(Split::fill_zero);
    }

    /// Ein Block: `inputs[i]` mit [`BLOCK`] Samples (oder `None` = Stille), das Ergebnis wird
    /// auf `outputs[o]` **addiert**, mit `gain` von `from` linear nach `to`.
    pub fn process(&mut self, inputs: &[Option<&[f32]>], outputs: &mut [Vec<f32>], from: f32, to: f32) {
        self.head = (self.head + 1) % self.depth;
        for i in 0..self.inputs {
            let history = &mut self.history[i];
            history.copy_within(BLOCK.., 0);
            match inputs.get(i).copied().flatten() {
                Some(x) if x.len() == BLOCK => history[BLOCK..].copy_from_slice(x),
                _ => history[BLOCK..].fill(0.0),
            }
            self.time.copy_from_slice(history);
            // Längen stimmen per Konstruktion; ein Fehler ist hier nicht möglich.
            let _ = self.plans.forward.process_with_scratch(&mut self.time, &mut self.spectrum, &mut self.fwd_scratch);
            self.ring[i].store(self.head * BINS, &self.spectrum);
        }
        for (o, out) in outputs.iter_mut().enumerate().take(self.outputs) {
            self.sum.fill_zero();
            let mut used = false;
            for path in self.paths.iter().filter(|p| p.output == o) {
                used = true;
                let ring = &self.ring[path.input];
                for part in 0..path.partitions {
                    let x = (self.head + self.depth - part) % self.depth * BINS;
                    let h = part * BINS;
                    accumulate(
                        &mut self.sum.re,
                        &mut self.sum.im,
                        &ring.re[x..x + BINS],
                        &ring.im[x..x + BINS],
                        &path.spectra.re[h..h + BINS],
                        &path.spectra.im[h..h + BINS],
                    );
                }
            }
            if !used {
                continue;
            }
            for ((v, re), im) in self.spectrum.iter_mut().zip(&self.sum.re).zip(&self.sum.im) {
                *v = Complex32::new(*re, *im);
            }
            self.spectrum[0].im = 0.0;
            self.spectrum[BINS - 1].im = 0.0;
            let _ = self.plans.inverse.process_with_scratch(&mut self.spectrum, &mut self.time, &mut self.inv_scratch);
            let step = (to - from) / BLOCK as f32;
            for (n, (y, v)) in out.iter_mut().zip(&self.time[BLOCK..]).enumerate() {
                *y += v * (from + step * (n + 1) as f32);
            }
        }
    }
}

struct Retiring {
    conv: Box<Convolver>,
    done: usize,
    total: usize,
    /// `true`: Überblendung (bekommt weiter Eingang); `false`: nur ausklingen.
    crossfade: bool,
}

/// Wechsel der Impulsantwort ohne Knackser (§7.1). Höchstens zwei Rechner gleichzeitig.
pub struct Switcher {
    current: Option<Box<Convolver>>,
    old: Option<Retiring>,
    fade_in: Option<(usize, usize)>,
}

impl Default for Switcher {
    fn default() -> Self {
        Self::new()
    }
}

impl Switcher {
    pub fn new() -> Self {
        Self { current: None, old: None, fade_in: None }
    }

    /// Ein weiterer Wechsel wartet, bis der alte Rechner fertig ist.
    pub fn can_swap(&self) -> bool {
        self.old.is_none()
    }

    /// `fade_blocks == 0`: der alte Rechner klingt aus, der neue beginnt mit dem laufenden
    /// Eingang. Sonst lineare Überblendung. Liefert `next` zurück, wenn noch gewechselt wird.
    pub fn swap(&mut self, next: Box<Convolver>, fade_blocks: usize) -> Result<(), Box<Convolver>> {
        if !self.can_swap() {
            return Err(next);
        }
        if let Some(conv) = self.current.replace(next) {
            let crossfade = fade_blocks > 0;
            let total = if crossfade { fade_blocks } else { conv.tail_blocks() };
            self.old = Some(Retiring { conv, done: 0, total, crossfade });
            self.fade_in = crossfade.then_some((0, fade_blocks));
        }
        Ok(())
    }

    pub fn reset(&mut self) {
        if let Some(c) = &mut self.current {
            c.reset();
        }
        if let Some(o) = &mut self.old {
            o.conv.reset();
        }
    }

    /// Schreibt den Hallweg nach `outputs` (wird zuvor geleert). Ein fertig ausgeklungener
    /// Rechner wird zurückgegeben, damit er **außerhalb** des Echtzeit-Threads freigegeben wird.
    #[must_use]
    pub fn process(&mut self, inputs: &[Option<&[f32]>], outputs: &mut [Vec<f32>]) -> Option<Box<Convolver>> {
        outputs.iter_mut().for_each(|o| o.fill(0.0));
        if let Some(current) = &mut self.current {
            let (from, to) = match &mut self.fade_in {
                Some((done, total)) => {
                    let from = *done as f32 / *total as f32;
                    *done += 1;
                    (from, *done as f32 / *total as f32)
                }
                None => (1.0, 1.0),
            };
            current.process(inputs, outputs, from, to);
            if self.fade_in.is_some_and(|(done, total)| done >= total) {
                self.fade_in = None;
            }
        }
        let old = self.old.as_mut()?;
        let at = |n: usize| if old.crossfade { 1.0 - n as f32 / old.total as f32 } else { 1.0 };
        let (from, to) = (at(old.done), at(old.done + 1));
        old.conv.process(if old.crossfade { inputs } else { &[] }, outputs, from, to);
        old.done += 1;
        if old.done >= old.total {
            return self.old.take().map(|r| r.conv);
        }
        None
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    pub(crate) fn noise(seed: u64, n: usize) -> Vec<f32> {
        let mut rng = crate::room::Rng::new(seed);
        (0..n).map(|_| rng.uniform() as f32 * 2.0 - 1.0).collect()
    }

    fn direct(x: &[f32], h: &[f32], len: usize) -> Vec<f32> {
        (0..len)
            .map(|n| (0..h.len()).filter(|&k| k <= n && n - k < x.len()).map(|k| h[k] as f64 * x[n - k] as f64).sum::<f64>() as f32)
            .collect()
    }

    fn run(conv: &mut Convolver, x: &[Vec<f32>], blocks: usize) -> Vec<Vec<f32>> {
        let mut all = vec![Vec::new(); conv.outputs()];
        for b in 0..blocks {
            let inputs: Vec<Option<&[f32]>> = x.iter().map(|c| c.get(b * BLOCK..(b + 1) * BLOCK)).collect();
            let mut out = vec![vec![0.0; BLOCK]; conv.outputs()];
            conv.process(&inputs, &mut out, 1.0, 1.0);
            for (a, o) in all.iter_mut().zip(out) {
                a.extend(o);
            }
        }
        all
    }

    fn worst_db(a: &[f32], b: &[f32]) -> f32 {
        let peak = b.iter().fold(0.0f32, |m, v| m.max(v.abs()));
        let diff = a.iter().zip(b).fold(0.0f32, |m, (x, y)| m.max((x - y).abs()));
        20.0 * (diff / peak).max(1e-12).log10()
    }

    #[test]
    fn matches_direct_convolution() {
        for len in [1usize, 479, 480, 481, 4800] {
            let x = vec![noise(1, 12 * BLOCK), noise(2, 12 * BLOCK)];
            // True Stereo: 4 Wege.
            let paths: Vec<Path> = [(0, 0), (0, 1), (1, 0), (1, 1)]
                .iter()
                .enumerate()
                .map(|(i, &(input, output))| Path { input, output, ir: noise(10 + i as u64, len), gain: 0.5 })
                .collect();
            let mut conv = Convolver::new(2, 2, &paths).unwrap();
            let got = run(&mut conv, &x, 12);
            for o in 0..2 {
                let mut want = vec![0.0; 12 * BLOCK];
                for p in paths.iter().filter(|p| p.output == o) {
                    for (w, v) in want.iter_mut().zip(direct(&x[p.input], &p.ir, 12 * BLOCK)) {
                        *w += v * p.gain;
                    }
                }
                let db = worst_db(&got[o], &want);
                assert!(db < -110.0, "Länge {len}, Ausgang {o}: {db} dB");
            }
        }
    }

    #[test]
    fn unit_impulse_keeps_position() {
        let mut ir = vec![0.0; 1000];
        ir[0] = 1.0;
        let mut conv = Convolver::new(1, 1, &[Path { input: 0, output: 0, ir, gain: 1.0 }]).unwrap();
        let x = vec![noise(3, 6 * BLOCK)];
        let got = run(&mut conv, &x, 6);
        assert!(worst_db(&got[0], &x[0]) < -110.0);
    }

    #[test]
    fn switching_has_no_step() {
        // Sinus mit ganzen Perioden je Block; alt und neu sind dieselbe Verstärkung → jede
        // Art zu wechseln darf keinen Sprung größer als den des Sinus selbst erzeugen.
        let sine: Vec<f32> = (0..BLOCK).map(|n| (n as f32 * std::f32::consts::TAU * 5.0 / BLOCK as f32).sin()).collect();
        let max_step = std::f32::consts::TAU * 5.0 / BLOCK as f32 * 1.01;
        let make = |len: usize| {
            let mut ir = vec![0.0; len];
            ir[0] = 1.0;
            Box::new(Convolver::new(1, 1, &[Path { input: 0, output: 0, ir, gain: 1.0 }]).unwrap())
        };
        let mut sw = Switcher::new();
        assert!(sw.swap(make(1000), 0).is_ok());
        let mut out = vec![vec![0.0; BLOCK]];
        let mut all = Vec::new();
        let mut retired = 0;
        for b in 0..20 {
            if b == 5 {
                assert!(sw.swap(make(2000), 4).is_ok());
                assert!(sw.swap(make(10), 4).is_err(), "dritter Rechner muss warten");
            }
            retired += usize::from(sw.process(&[Some(&sine)], &mut out).is_some());
            all.extend_from_slice(&out[0]);
        }
        assert_eq!(retired, 1);
        for w in all[BLOCK..].windows(2) {
            assert!((w[1] - w[0]).abs() <= max_step, "Sprung {}", (w[1] - w[0]).abs());
        }
    }

    #[test]
    fn rejects_bad_input() {
        assert!(Convolver::new(1, 1, &[Path { input: 1, output: 0, ir: vec![1.0], gain: 1.0 }]).is_err());
        assert!(Convolver::new(1, 1, &[Path { input: 0, output: 0, ir: vec![], gain: 1.0 }]).is_err());
        assert!(Convolver::new(1, 1, &[Path { input: 0, output: 0, ir: vec![f32::NAN], gain: 1.0 }]).is_err());
    }
}
