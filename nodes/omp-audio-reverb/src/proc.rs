//! Tonteil des Halls (§3): Predelay und Filter im Hallweg, Faltung, Breite, Mischung mit dem
//! trockenen Signal. Läuft im Echtzeit-Thread und fordert keinen Speicher an.

use std::sync::Arc;
use std::sync::atomic::{AtomicU32, AtomicU64, Ordering::Relaxed};
use std::sync::mpsc::SyncSender;

use omp_mediaio::rawproc::{BlockProc, InBlock};
use omp_reverb_dsp::conv::{Convolver, Switcher};
use omp_reverb_dsp::layout::{LFE, Layout};
use omp_reverb_dsp::{BLOCK, RATE, flush_denormals_to_zero};

pub const MAX_PREDELAY_MS: f32 = 250.0;
const MAX_CHANNELS: usize = 6;
/// Pegel unterhalb davon bedeutet „aus“.
pub const OFF_DB: f32 = -90.0;

/// Einstellungen, die ohne neue Impulsantwort wirken.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct Tone {
    pub send: bool,
    pub wet_db: f32,
    pub dry_db: f32,
    pub predelay_ms: f32,
    pub low_cut_hz: f32,
    pub high_cut_hz: f32,
    /// 0 … 1,5 (nur Stereo-Ausgang).
    pub width: f32,
    pub bypass: bool,
}

impl Default for Tone {
    fn default() -> Self {
        Self { send: false, wet_db: -12.0, dry_db: 0.0, predelay_ms: 0.0, low_cut_hz: 80.0, high_cut_hz: 12_000.0, width: 1.0, bypass: false }
    }
}

fn lin(db: f32) -> f32 {
    if db <= OFF_DB { 0.0 } else { 10f32.powf(db / 20.0) }
}

/// Pegel und Zähler für die Anzeige (f32 als Bits).
#[derive(Default)]
pub struct Meters {
    pub input: AtomicU32,
    pub output: AtomicU32,
    pub overs: AtomicU64,
}

#[derive(Clone, Copy, Default)]
struct Biquad {
    b: [f32; 3],
    a: [f32; 2],
    z: [f32; 2],
}

impl Biquad {
    /// Butterworth 2. Ordnung.
    fn set(&mut self, high_pass: bool, hz: f32) {
        let w = std::f32::consts::TAU * hz / RATE as f32;
        let (sin, cos) = w.sin_cos();
        let alpha = sin / std::f32::consts::SQRT_2;
        let a0 = 1.0 + alpha;
        let b = if high_pass { [(1.0 + cos) / 2.0, -(1.0 + cos), (1.0 + cos) / 2.0] } else { [(1.0 - cos) / 2.0, 1.0 - cos, (1.0 - cos) / 2.0] };
        self.b = b.map(|v| v / a0);
        self.a = [-2.0 * cos / a0, (1.0 - alpha) / a0];
    }

    fn run(&mut self, x: &mut [f32]) {
        for v in x {
            let y = self.b[0] * *v + self.z[0];
            self.z[0] = self.b[1] * *v - self.a[0] * y + self.z[1];
            self.z[1] = self.b[2] * *v - self.a[1] * y;
            *v = y;
        }
    }
}

/// Gleitender Wert: nähert sich je Block höchstens um die Hälfte der Spanne (≈ 20 ms Rampe).
#[derive(Clone, Copy)]
struct Smooth {
    now: f32,
    target: f32,
    step: f32,
}

impl Smooth {
    fn new(v: f32) -> Self {
        Self { now: v, target: v, step: 0.0 }
    }

    fn set(&mut self, v: f32) {
        self.target = v;
        self.step = (v - self.now).abs() / 2.0;
    }

    /// (Anfang, Ende) dieses Blocks.
    fn block(&mut self) -> (f32, f32) {
        let from = self.now;
        let d = self.target - from;
        self.now = if d.abs() <= self.step { self.target } else { from + self.step.copysign(d) };
        (from, self.now)
    }
}

pub struct ReverbProc {
    layout_in: Layout,
    layout_out: Layout,
    tone: Tone,
    wet: Smooth,
    dry: Smooth,
    bypass: Smooth,
    width: Smooth,
    predelay: usize,
    /// Je Eingangskanal ein Ring für das Predelay.
    delay: Vec<Vec<f32>>,
    pos: usize,
    filters: Vec<[Biquad; 2]>,
    /// Aufbereiteter Hall-Eingang und -Ausgang.
    send: Vec<Vec<f32>>,
    wet_out: Vec<Vec<f32>>,
    switcher: Switcher,
    /// Wartet, bis der vorige Wechsel fertig ist; die neueste Anforderung gewinnt.
    pending: Option<(Box<Convolver>, usize)>,
    retired: SyncSender<Box<Convolver>>,
    meters: Arc<Meters>,
    prepared: bool,
}

impl ReverbProc {
    pub fn new(layout_in: Layout, layout_out: Layout, tone: Tone, retired: SyncSender<Box<Convolver>>, meters: Arc<Meters>) -> Self {
        let ring = (MAX_PREDELAY_MS / 1000.0 * RATE as f32) as usize + BLOCK;
        let mut proc = Self {
            layout_in,
            layout_out,
            tone,
            wet: Smooth::new(lin(tone.wet_db)),
            dry: Smooth::new(if tone.send { 0.0 } else { lin(tone.dry_db) }),
            bypass: Smooth::new(f32::from(tone.bypass)),
            width: Smooth::new(tone.width),
            predelay: 0,
            delay: vec![vec![0.0; ring]; layout_in.channels()],
            pos: 0,
            filters: vec![[Biquad::default(); 2]; layout_in.channels()],
            send: vec![vec![0.0; BLOCK]; layout_in.channels()],
            wet_out: vec![vec![0.0; BLOCK]; layout_out.channels()],
            switcher: Switcher::new(),
            pending: None,
            retired,
            meters,
            prepared: false,
        };
        proc.set_tone(tone);
        proc
    }

    pub fn set_tone(&mut self, tone: Tone) {
        self.tone = tone;
        self.wet.set(lin(tone.wet_db));
        self.dry.set(if tone.send { 0.0 } else { lin(tone.dry_db) });
        self.bypass.set(f32::from(tone.bypass));
        self.width.set(tone.width);
        self.predelay = (tone.predelay_ms.clamp(0.0, MAX_PREDELAY_MS) / 1000.0 * RATE as f32) as usize;
        for f in &mut self.filters {
            f[0].set(true, tone.low_cut_hz);
            f[1].set(false, tone.high_cut_hz);
        }
    }

    /// Neue Impulsantwort; `fade_blocks == 0` lässt die alte ausklingen.
    pub fn load(&mut self, conv: Box<Convolver>, fade_blocks: usize) {
        self.pending = Some((conv, fade_blocks));
    }

    /// Trockener Anteil für Ausgangskanal `o`: welcher Eingangskanal gehört dorthin.
    fn dry_source(&self, o: usize) -> Option<usize> {
        use Layout::*;
        match (self.layout_in, self.layout_out) {
            (a, b) if a == b => Some(o),
            (Mono, Stereo) => Some(0),
            (Mono, Surround51) => (o == 2).then_some(0),
            (Stereo, Surround51) => (o < 2).then_some(o),
            _ => None,
        }
    }
}

impl BlockProc for ReverbProc {
    fn process(&mut self, inputs: &[InBlock], outputs: &mut [Vec<f32>]) {
        if !self.prepared {
            flush_denormals_to_zero();
            self.prepared = true;
        }
        if self.switcher.can_swap()
            && let Some((conv, fade)) = self.pending.take()
        {
            // `can_swap` wurde eben geprüft, der Wechsel gelingt.
            let _ = self.switcher.swap(conv, fade);
        }
        let input = inputs.first().filter(|i| i.present);
        // Eine Quelle mit weniger Kanälen speist alle Eingänge des Layouts aus ihrem letzten.
        let channel = |c: usize| input.and_then(|i| i.channels.get(c.min(i.channels.len().saturating_sub(1))));
        let ring = self.delay.first().map_or(BLOCK, Vec::len);
        let mut peak_in = 0.0f32;
        for c in 0..self.layout_in.channels() {
            let x = channel(c);
            for n in 0..BLOCK {
                let v = x.map_or(0.0, |x| x[n]);
                peak_in = peak_in.max(v.abs());
                self.delay[c][(self.pos + n) % ring] = if self.tone.bypass { 0.0 } else { v };
                self.send[c][n] = self.delay[c][(self.pos + n + ring - self.predelay) % ring];
            }
            self.filters[c][0].run(&mut self.send[c]);
            self.filters[c][1].run(&mut self.send[c]);
        }
        self.pos = (self.pos + BLOCK) % ring;

        let mut refs: [Option<&[f32]>; MAX_CHANNELS] = [None; MAX_CHANNELS];
        for (r, s) in refs.iter_mut().zip(&self.send) {
            *r = Some(s.as_slice());
        }
        if let Some(old) = self.switcher.process(&refs[..self.send.len()], &mut self.wet_out) {
            // Freigeben außerhalb dieses Threads; ist der Kanal voll, geht es hier.
            let _ = self.retired.try_send(old);
        }

        let width = self.width.block().1;
        if self.layout_out == Layout::Stereo && (width - 1.0).abs() > f32::EPSILON {
            let (l, r) = self.wet_out.split_at_mut(1);
            for (l, r) in l[0].iter_mut().zip(r[0].iter_mut()) {
                let (m, s) = ((*l + *r) * 0.5, (*l - *r) * 0.5 * width);
                (*l, *r) = (m + s, m - s);
            }
        }

        let (wet0, wet1) = self.wet.block();
        let (dry0, dry1) = self.dry.block();
        let (by0, by1) = self.bypass.block();
        let lfe = self.layout_in == Layout::Surround51 && self.layout_out == Layout::Surround51;
        // Bypass: Eingang unverändert; im Send-Betrieb Stille.
        let through = if self.tone.send { 0.0 } else { 1.0 };
        let mut peak_out = 0.0f32;
        for (o, out) in outputs.iter_mut().enumerate().take(self.wet_out.len()) {
            let source = self.dry_source(o).and_then(channel);
            let keep = lfe && o == LFE;
            for (n, y) in out.iter_mut().enumerate() {
                let t = (n + 1) as f32 / BLOCK as f32;
                let at = |a: f32, b: f32| a + (b - a) * t;
                let dry = source.map_or(0.0, |s| s[n]);
                let processed = if keep { dry * through } else { dry * at(dry0, dry1) + self.wet_out[o][n] * at(wet0, wet1) };
                let by = at(by0, by1);
                // Ohne Überblendung exakt rechnen (bei 0 dB und Hall aus bitgleich).
                *y = if by == 0.0 { processed } else { processed + (dry * through - processed) * by };
                peak_out = peak_out.max(y.abs());
            }
        }
        if peak_out > 1.0 {
            self.meters.overs.fetch_add(1, Relaxed);
        }
        self.meters.input.store(peak_in.to_bits(), Relaxed);
        self.meters.output.store(peak_out.to_bits(), Relaxed);
    }

    fn reset(&mut self) {
        self.delay.iter_mut().for_each(|d| d.fill(0.0));
        self.filters.iter_mut().for_each(|f| f.iter_mut().for_each(|b| b.z = [0.0; 2]));
        self.switcher.reset();
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use omp_reverb_dsp::conv::Path;

    fn block(channels: &[Vec<f32>]) -> [InBlock; 1] {
        [InBlock { present: true, channels: channels.to_vec() }]
    }

    fn proc(tone: Tone, input: Layout, output: Layout) -> ReverbProc {
        ReverbProc::new(input, output, tone, std::sync::mpsc::sync_channel(4).0, Arc::default())
    }

    fn signal(seed: usize) -> Vec<f32> {
        (0..BLOCK).map(|n| ((n * 7 + seed) % 101) as f32 / 101.0 - 0.5).collect()
    }

    #[test]
    fn dry_only_is_bit_exact_also_with_bypass_and_without_room() {
        let x = [signal(1), signal(2)];
        for tone in [Tone { wet_db: OFF_DB, ..Tone::default() }, Tone { bypass: true, ..Tone::default() }] {
            let mut p = proc(tone, Layout::Stereo, Layout::Stereo);
            let mut out = vec![vec![0.0; BLOCK]; 2];
            p.process(&block(&x), &mut out);
            assert_eq!(out, x);
        }
    }

    #[test]
    fn send_mode_has_no_dry_and_predelay_shifts_the_reverb() {
        let tone = Tone { send: true, wet_db: 0.0, predelay_ms: 15.0, low_cut_hz: 20.0, high_cut_hz: 20_000.0, ..Tone::default() };
        let mut p = proc(tone, Layout::Mono, Layout::Mono);
        p.load(Box::new(Convolver::new(1, 1, &[Path { input: 0, output: 0, ir: vec![1.0], gain: 1.0 }]).unwrap()), 0);
        let mut impulse = vec![0.0; BLOCK];
        impulse[0] = 1.0;
        let mut all = Vec::new();
        for i in 0..4 {
            let mut out = vec![vec![0.0; BLOCK]];
            let x = if i == 0 { impulse.clone() } else { vec![0.0; BLOCK] };
            p.process(&block(&[x]), &mut out);
            all.extend_from_slice(&out[0]);
        }
        let first = all.iter().position(|v| v.abs() > 0.05).unwrap();
        assert_eq!(first, 720, "15 ms");
    }

    #[test]
    fn lfe_stays_dry_in_surround() {
        let x: Vec<Vec<f32>> = (0..6).map(signal).collect();
        let mut p = proc(Tone { dry_db: -6.0, ..Tone::default() }, Layout::Surround51, Layout::Surround51);
        let mut out = vec![vec![0.0; BLOCK]; 6];
        p.process(&block(&x), &mut out);
        assert_eq!(out[LFE], x[LFE]);
        assert!((out[0][100] - x[0][100] * lin(-6.0)).abs() < 1e-6);
    }
}
