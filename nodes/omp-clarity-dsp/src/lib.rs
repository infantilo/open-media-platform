//! „Klare Sprache“: aus dem Programmton (oder aus getrennten Spuren) eine zweite Tonspur mit besser verständlicher Sprache.
//! Die Sprache wird angehoben und geformt, der Hintergrund nur **abgesenkt**, nie entfernt. [`Clarity::process`] fordert
//! keinen Speicher an.

pub mod filter;
pub mod limiter;

use filter::{Biquad, KWeight};
use limiter::Limiter;

pub const RATE: u32 = 48_000;
pub const BLOCK: usize = 480;
const MAX_CH: usize = 6;
const DT: f32 = BLOCK as f32 / RATE as f32;
const CENTER: usize = 2;
const HALF_POWER: f32 = std::f32::consts::FRAC_1_SQRT_2;

#[derive(Debug, Clone, Copy, PartialEq)]
pub enum Layout {
    Mono,
    Stereo,
    Surround51,
}

impl Layout {
    pub fn channels(self) -> usize {
        match self {
            Self::Mono => 1,
            Self::Stereo => 2,
            Self::Surround51 => 6,
        }
    }

    /// K-Bewertungsgewicht je Kanal (BS.1770: Surround 1,41; LFE zählt nicht).
    fn weight(self, c: usize) -> f32 {
        match (self, c) {
            (Self::Surround51, 3) => 0.0,
            (Self::Surround51, 4 | 5) => 1.41,
            _ => 1.0,
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq)]
pub enum Mode {
    /// Stems, wenn vorhanden, sonst das Modell, sonst der klassische Weg.
    Auto,
    Stems,
    /// Sprachschätzung des neuronalen Modells; fehlt sie, der klassische Weg.
    Model,
    Classic,
    Bypass,
}

#[derive(Debug, Clone, Copy, PartialEq)]
pub enum StemUse {
    SpeechAndBackground,
    SpeechPlusProgramme,
}

/// Was gerade tatsächlich läuft.
#[derive(Debug, Clone, Copy, PartialEq)]
pub enum Active {
    Stems,
    Model,
    Classic,
    Bypass,
}

#[derive(Debug, Clone, Copy, PartialEq)]
pub struct Params {
    pub mode: Mode,
    pub stem_use: StemUse,
    /// Ziel-Abstand Sprache − Hintergrund in LU.
    pub target_ld: f32,
    pub max_reduction_db: f32,
    pub max_boost_db: f32,
    pub presence_db: f32,
    pub pause_reduction_db: f32,
    /// Hochpass und Kompressor auf der Sprache.
    pub shape_speech: bool,
    pub loudness_match: bool,
}

impl Default for Params {
    fn default() -> Self {
        Self {
            mode: Mode::Auto,
            stem_use: StemUse::SpeechAndBackground,
            target_ld: 15.0,
            max_reduction_db: 12.0,
            max_boost_db: 3.0,
            presence_db: 2.0,
            pause_reduction_db: 3.0,
            shape_speech: true,
            loudness_match: true,
        }
    }
}

/// Messwerte für die Anzeige.
#[derive(Debug, Clone, Copy, Default)]
pub struct Meters {
    /// Abstand vor bzw. nach der Bearbeitung (LU, geschätzt).
    pub ld_in: f32,
    pub ld_out: f32,
    pub reduction_db: f32,
    pub boost_db: f32,
    pub speech_active: bool,
    /// Kurzzeit-Lautheit (3 s) Programm und Spur in LUFS.
    pub loudness_in: f32,
    pub loudness_out: f32,
    pub match_db: f32,
    /// Höchster Ausgangs-Samplewert dieses Blocks in dBFS.
    pub peak_db: f32,
}

fn lin(db: f32) -> f32 {
    10f32.powf(db / 20.0)
}

fn lufs(power: f32) -> f32 {
    if power <= 1e-12 { -120.0 } else { -0.691 + 10.0 * power.log10() }
}

fn smooth(state: &mut f32, value: f32, tau: f32) {
    *state += (value - *state) * (1.0 - (-DT / tau).exp());
}

/// Ein Eingang: planar; `None` = nicht vorhanden.
pub type Input<'a> = Option<&'a [Vec<f32>]>;

fn sample(input: &[Vec<f32>], c: usize, n: usize) -> f32 {
    input.get(c).map_or(0.0, |v| v[n])
}

pub struct Clarity {
    layout: Layout,
    out: Layout,
    params: Params,
    /// EQ-Kette je Sprachkanal: Hochpass, Glocke.
    eq: [[Biquad; 2]; MAX_CH],
    /// Bandbegrenzung des klassischen Sprachschätzers.
    band: [Biquad; 2],
    k_speech: [KWeight; MAX_CH],
    k_rest: [KWeight; MAX_CH],
    k_in: [KWeight; MAX_CH],
    k_out: [KWeight; MAX_CH],
    p_speech: f32,
    p_rest: f32,
    p_in: f32,
    p_out: f32,
    active: bool,
    hold: f32,
    reduction: f32,
    boost: f32,
    gains: (f32, f32),
    comp_env: f32,
    match_db: f32,
    match_gain: f32,
    limiter: Limiter,
    /// Verzögerungsleitung des unveränderten Programms (für Bypass, gleiche Lage wie der Begrenzer).
    dry: Vec<Vec<f32>>,
    dry_pos: usize,
    bypass: f32,
    /// Arbeitspuffer: Sprachschätzung, Hintergrund, Ergebnis im Eingangs-Layout.
    speech: Vec<Vec<f32>>,
    rest: Vec<Vec<f32>>,
    mix: Vec<Vec<f32>>,
    /// Letzter Sample der Sprachschätzung je Kanal und Weg des letzten Blocks (gegen Knackser beim Wegwechsel).
    last_speech: [f32; MAX_CH],
    last_active: Active,
}

/// Inhalt liegt so viele Samples hinter dem Eingangsblock (Begrenzer mit Vorausschau).
pub const SHIFT: usize = limiter::DELAY;

impl Clarity {
    pub fn new(layout: Layout, out: Layout, params: Params) -> Self {
        let buf = || vec![vec![0.0f32; BLOCK]; layout.channels()];
        let mut c = Self {
            layout,
            out,
            params,
            eq: Default::default(),
            band: [Biquad::high_pass(150.0), Biquad::low_pass(8000.0)],
            k_speech: Default::default(),
            k_rest: Default::default(),
            k_in: Default::default(),
            k_out: Default::default(),
            p_speech: 0.0,
            p_rest: 0.0,
            p_in: 0.0,
            p_out: 0.0,
            active: false,
            hold: 0.0,
            reduction: 0.0,
            boost: 0.0,
            gains: (1.0, 1.0),
            comp_env: 0.0,
            match_db: 0.0,
            match_gain: 1.0,
            limiter: Limiter::new(out.channels(), lin(-1.0)),
            dry: vec![vec![0.0; SHIFT]; out.channels()],
            dry_pos: 0,
            bypass: f32::from(params.mode == Mode::Bypass),
            speech: buf(),
            rest: buf(),
            mix: buf(),
            last_speech: [0.0; MAX_CH],
            last_active: Active::Bypass,
        };
        c.set_params(params);
        c
    }

    pub fn set_params(&mut self, params: Params) {
        self.params = params;
        for eq in &mut self.eq {
            eq[0].set_high_pass(100.0);
            eq[1].set_peak(2500.0, params.presence_db, 0.9);
        }
    }

    pub fn reset(&mut self) {
        let fresh = Self::new(self.layout, self.out, self.params);
        *self = fresh;
    }

    /// Wechselt der Weg, springt die Sprachschätzung nicht: der Unterschied klingt über den Block aus.
    fn declick(&mut self, active: Active, channels: usize) {
        if self.last_active == active || self.last_active == Active::Bypass {
            return;
        }
        for c in 0..channels {
            let step = self.last_speech[c] - self.speech[c][0];
            for (n, v) in self.speech[c].iter_mut().enumerate() {
                *v += step * (1.0 - n as f32 / BLOCK as f32);
            }
        }
    }

    /// Ein Block. `estimate` ist die Sprachschätzung des Modells zu genau diesem Block (Mitte bzw. Center, mono).
    /// `outputs` hat die Kanalzahl des Ausgangs-Layouts.
    pub fn process(&mut self, programme: Input, speech: Input, background: Input, estimate: Option<&[f32]>, outputs: &mut [Vec<f32>]) -> (Active, Meters) {
        let p = self.params;
        let n_in = self.layout.channels();
        let have_stems = speech.is_some() && (p.stem_use == StemUse::SpeechPlusProgramme && programme.is_some() || p.stem_use == StemUse::SpeechAndBackground && background.is_some());
        let have_model = estimate.is_some() && programme.is_some();
        let active = match p.mode {
            Mode::Bypass => Active::Bypass,
            Mode::Auto if have_stems => Active::Stems,
            Mode::Stems if have_stems => Active::Stems,
            Mode::Auto | Mode::Model if have_model => Active::Model,
            Mode::Auto | Mode::Model | Mode::Classic if programme.is_some() => Active::Classic,
            _ => Active::Bypass,
        };

        // 1) Sprache und Rest bestimmen.
        for c in 0..MAX_CH.min(n_in) {
            self.speech[c].fill(0.0);
            self.rest[c].fill(0.0);
        }
        match active {
            Active::Model => {
                let (x, s) = (programme.unwrap_or(&[]), estimate.unwrap_or(&[]));
                for n in 0..BLOCK {
                    for c in 0..n_in {
                        let speech = if self.layout == Layout::Surround51 && c != CENTER { 0.0 } else { s[n] };
                        self.speech[c][n] = speech;
                    }
                }
                self.declick(active, n_in);
                for n in 0..BLOCK {
                    for c in 0..n_in {
                        self.rest[c][n] = sample(x, c, n) - self.speech[c][n];
                    }
                }
            }
            Active::Classic => {
                let x = programme.unwrap_or(&[]);
                for n in 0..BLOCK {
                    let centre = match self.layout {
                        Layout::Mono => sample(x, 0, n),
                        Layout::Stereo => (sample(x, 0, n) + sample(x, 1, n)) * 0.5,
                        Layout::Surround51 => sample(x, CENTER, n),
                    };
                    let high = self.band[0].run(centre);
                    let s = self.band[1].run(high);
                    match self.layout {
                        Layout::Mono => (self.speech[0][n], self.rest[0][n]) = (s, centre - s),
                        Layout::Stereo => {
                            for c in 0..2 {
                                self.speech[c][n] = s;
                                self.rest[c][n] = sample(x, c, n) - s;
                            }
                        }
                        Layout::Surround51 => {
                            for c in 0..6 {
                                self.speech[c][n] = if c == CENTER { s } else { 0.0 };
                                self.rest[c][n] = sample(x, c, n) - self.speech[c][n];
                            }
                        }
                    }
                }
                if self.last_active != active && self.last_active != Active::Bypass {
                    self.declick(active, n_in);
                    for n in 0..BLOCK {
                        for c in 0..n_in {
                            self.rest[c][n] = sample(x, c, n) - self.speech[c][n];
                        }
                    }
                }
            }
            Active::Stems => {
                let s = speech.unwrap_or(&[]);
                for n in 0..BLOCK {
                    for c in 0..n_in {
                        // Mono-Sprache: 5.1 in den Center, Stereo mit −3 dB auf beide.
                        self.speech[c][n] = match (s.len(), self.layout) {
                            (1, Layout::Surround51) => if c == CENTER { sample(s, 0, n) } else { 0.0 },
                            (1, Layout::Stereo) => sample(s, 0, n) * HALF_POWER,
                            _ => sample(s, c, n),
                        };
                        self.rest[c][n] = match p.stem_use {
                            StemUse::SpeechAndBackground => background.map_or(0.0, |b| sample(b, c, n)),
                            StemUse::SpeechPlusProgramme => programme.map_or(0.0, |x| sample(x, c, n)) - self.speech[c][n],
                        };
                    }
                }
            }
            Active::Bypass => {}
        }

        for c in 0..n_in {
            self.last_speech[c] = self.speech[c][BLOCK - 1];
        }
        self.last_active = active;

        // 2) Abstand messen und Verstärkungen regeln.
        let mut energy = (0.0f32, 0.0f32);
        for c in 0..n_in {
            let w = self.layout.weight(c);
            for n in 0..BLOCK {
                energy.0 += w * self.k_speech[c].run(self.speech[c][n]).powi(2);
                energy.1 += w * self.k_rest[c].run(self.rest[c][n]).powi(2);
            }
        }
        smooth(&mut self.p_speech, energy.0 / BLOCK as f32, 0.4);
        smooth(&mut self.p_rest, energy.1 / BLOCK as f32, 0.4);
        let share = self.p_speech / (self.p_speech + self.p_rest + 1e-12);
        // Hysterese, damit kurze Pausen den Regler nicht öffnen.
        let present = lufs(self.p_speech) > -50.0 && share > if self.active { 0.05 } else { 0.12 };
        if present {
            self.active = true;
            self.hold = 0.8;
        } else {
            self.hold -= DT;
            self.active &= self.hold > 0.0;
        }
        let ld_in = lufs(self.p_speech) - lufs(self.p_rest);
        let (want_red, want_boost) = if self.active {
            let need = (p.target_ld - ld_in).max(0.0);
            let boost = (need * 0.25).min(p.max_boost_db);
            ((need - boost).min(p.max_reduction_db), boost)
        } else {
            (p.pause_reduction_db.min(p.max_reduction_db), 0.0)
        };
        let tau = |want: f32, now: f32| if want > now { 0.15 } else { 1.5 };
        let (tau_red, tau_boost) = (tau(want_red, self.reduction), tau(want_boost, self.boost));
        smooth(&mut self.reduction, want_red, tau_red);
        smooth(&mut self.boost, want_boost, tau_boost);

        // 3) Sprache formen.
        if p.shape_speech || p.presence_db != 0.0 {
            for c in 0..n_in {
                for v in self.speech[c].iter_mut() {
                    let mut x = *v;
                    if p.shape_speech {
                        x = self.eq[c][0].run(x);
                    }
                    if p.presence_db != 0.0 {
                        x = self.eq[c][1].run(x);
                    }
                    *v = x;
                }
            }
        }
        if p.shape_speech {
            // Kompressor 2:1 über −24 dBFS, gemeinsam für alle Sprachkanäle.
            for n in 0..BLOCK {
                let level = (0..n_in).fold(0.0f32, |m, c| m.max(self.speech[c][n].abs()));
                let tau = if level > self.comp_env { 0.005 } else { 0.15 };
                self.comp_env += (level - self.comp_env) * (1.0 - (-1.0 / (tau * RATE as f32)).exp());
                let over = 20.0 * (self.comp_env.max(1e-6)).log10() + 24.0;
                if over > 0.0 {
                    let g = lin(-over * 0.5);
                    self.speech.iter_mut().take(n_in).for_each(|c| c[n] *= g);
                }
            }
        }

        // 4) Zusammensetzen.
        let (gs0, gb0) = self.gains;
        let (gs1, gb1) = (lin(self.boost), lin(-self.reduction));
        self.gains = (gs1, gb1);
        let added = active == Active::Stems && p.stem_use == StemUse::SpeechPlusProgramme;
        for n in 0..BLOCK {
            let t = (n + 1) as f32 / BLOCK as f32;
            let (gs, gb) = (gs0 + (gs1 - gs0) * t, gb0 + (gb1 - gb0) * t);
            match active {
                Active::Bypass => {
                    for c in 0..n_in {
                        self.mix[c][n] = programme.map_or(0.0, |x| sample(x, c, n));
                    }
                }
                // Nur addieren: nach Summenbearbeitung ist der Stem nicht mehr sample-gleich im Programm.
                Active::Stems if added => {
                    for c in 0..n_in {
                        self.mix[c][n] = programme.map_or(0.0, |x| sample(x, c, n)) + (gs - 1.0) * self.speech[c][n];
                    }
                }
                _ => {
                    for c in 0..n_in {
                        self.mix[c][n] = gs * self.speech[c][n] + gb * self.rest[c][n];
                    }
                    if active == Active::Classic && self.layout == Layout::Stereo {
                        // Seite höchstens um 9 dB senken: Sprache außerhalb der Mitte bleibt erhalten.
                        let floor = gb.max(lin(-9.0));
                        let x = programme.unwrap_or(&[]);
                        let side = (sample(x, 0, n) - sample(x, 1, n)) * 0.5 * (floor - gb);
                        self.mix[0][n] += side;
                        self.mix[1][n] -= side;
                    }
                }
            }
        }

        // 5) Ausgangs-Layout.
        for (c, out) in outputs.iter_mut().enumerate().take(self.out.channels()) {
            for n in 0..BLOCK {
                out[n] = match (self.layout, self.out) {
                    (Layout::Surround51, Layout::Stereo) => self.mix[c][n] + HALF_POWER * (self.mix[CENTER][n] + self.mix[4 + c][n]),
                    _ => self.mix.get(c).map_or(0.0, |m| m[n]),
                };
            }
        }

        // 6) Lautheit an das Programm angleichen (nur wenn bearbeitet wird).
        let (mut e_in, mut e_out) = (0.0f32, 0.0f32);
        if let Some(x) = programme {
            for c in 0..n_in {
                for n in 0..BLOCK {
                    e_in += self.layout.weight(c) * self.k_in[c].run(sample(x, c, n)).powi(2);
                }
            }
        }
        for (c, out) in outputs.iter().enumerate().take(self.out.channels()) {
            for v in out {
                e_out += self.out.weight(c) * self.k_out[c].run(*v).powi(2);
            }
        }
        smooth(&mut self.p_in, e_in / BLOCK as f32, 3.0);
        smooth(&mut self.p_out, e_out / BLOCK as f32, 3.0);
        let (l_in, l_out) = (lufs(self.p_in), lufs(self.p_out));
        let want_match = if !p.loudness_match || active == Active::Bypass {
            Some(0.0)
        } else {
            (l_in > -60.0 && l_out > -60.0).then(|| (l_in - l_out).clamp(-6.0, 6.0))
        };
        if let Some(m) = want_match {
            smooth(&mut self.match_db, m, if active == Active::Bypass { 0.05 } else { 10.0 });
        }
        let (g0, g1) = (self.match_gain, lin(self.match_db));
        self.match_gain = g1;
        for out in outputs.iter_mut() {
            for (n, v) in out.iter_mut().enumerate() {
                *v *= g0 + (g1 - g0) * (n + 1) as f32 / BLOCK as f32;
            }
        }

        // 7) Spitzen begrenzen; Bypass in 50 ms auf das unveränderte, gleich verzögerte Programm überblenden.
        self.limiter.process(outputs);
        let target = f32::from(active == Active::Bypass);
        let step = DT / 0.05;
        let (by0, by1) = (self.bypass, (self.bypass + (target - self.bypass).clamp(-step, step)).clamp(0.0, 1.0));
        self.bypass = by1;
        let mut peak = 0.0f32;
        let start = self.dry_pos;
        for (c, out) in outputs.iter_mut().enumerate().take(self.out.channels()) {
            let mut pos = start;
            for (n, v) in out.iter_mut().enumerate() {
                let now = match (self.layout, self.out, programme) {
                    (Layout::Surround51, Layout::Stereo, Some(x)) => sample(x, c, n) + HALF_POWER * (sample(x, CENTER, n) + sample(x, 4 + c, n)),
                    (_, _, Some(x)) => sample(x, c, n),
                    _ => 0.0,
                };
                let dry = std::mem::replace(&mut self.dry[c][pos], now);
                pos = (pos + 1) % SHIFT;
                let by = by0 + (by1 - by0) * (n + 1) as f32 / BLOCK as f32;
                if by > 0.0 {
                    *v += (dry - *v) * by;
                }
                peak = peak.max(v.abs());
            }
        }
        self.dry_pos = (start + BLOCK) % SHIFT;

        let meters = Meters {
            ld_in,
            ld_out: ld_in + self.boost + if added { 0.0 } else { self.reduction },
            reduction_db: if added { 0.0 } else { self.reduction },
            boost_db: self.boost,
            speech_active: self.active,
            loudness_in: l_in,
            loudness_out: l_out + self.match_db,
            match_db: self.match_db,
            peak_db: 20.0 * peak.max(1e-6).log10(),
        };
        (active, meters)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn tone(hz: f32, amp: f32, block: usize) -> Vec<f32> {
        (0..BLOCK).map(|n| amp * (std::f32::consts::TAU * hz * (block * BLOCK + n) as f32 / RATE as f32).sin()).collect()
    }

    fn neutral(mode: Mode) -> Params {
        Params { mode, target_ld: 0.0, max_reduction_db: 0.0, max_boost_db: 0.0, presence_db: 0.0, pause_reduction_db: 0.0, shape_speech: false, loudness_match: false, ..Params::default() }
    }

    /// Ausgang gegen den um [`SHIFT`] verzögerten Eingang.
    fn deviation_db(params: Params, layout: Layout) -> f32 {
        let mut c = Clarity::new(layout, layout, params);
        let mut x_all = vec![Vec::new(); layout.channels()];
        let mut y_all = vec![Vec::new(); layout.channels()];
        for b in 0..20 {
            let x: Vec<Vec<f32>> = (0..layout.channels()).map(|ch| tone(300.0 + 111.0 * ch as f32, 0.3, b)).collect();
            let mut y = vec![vec![0.0; BLOCK]; layout.channels()];
            c.process(Some(&x), None, None, None, &mut y);
            for ch in 0..layout.channels() {
                x_all[ch].extend_from_slice(&x[ch]);
                y_all[ch].extend_from_slice(&y[ch]);
            }
        }
        let worst = (0..layout.channels()).flat_map(|ch| y_all[ch][SHIFT + 4800..].iter().zip(&x_all[ch][4800..]).map(|(y, x)| (y - x).abs())).fold(0.0f32, f32::max);
        20.0 * worst.max(1e-9).log10()
    }

    #[test]
    fn neutral_settings_give_the_original() {
        for layout in [Layout::Mono, Layout::Stereo, Layout::Surround51] {
            for mode in [Mode::Classic, Mode::Bypass] {
                let db = deviation_db(neutral(mode), layout);
                assert!(db < -110.0, "{layout:?} {mode:?}: {db}");
            }
        }
    }

    fn run_stems(params: Params, speech_amp: f32, bg_amp: f32, blocks: usize) -> Meters {
        let mut c = Clarity::new(Layout::Mono, Layout::Mono, params);
        let mut last = Meters::default();
        for b in 0..blocks {
            let s = vec![tone(1000.0, speech_amp, b)];
            let bg = vec![tone(400.0, bg_amp, b)];
            let mut y = vec![vec![0.0; BLOCK]];
            let (active, m) = c.process(None, Some(&s), Some(&bg), None, &mut y);
            assert_eq!(active, Active::Stems);
            last = m;
        }
        last
    }

    #[test]
    fn controller_reaches_the_target_distance_within_its_limits() {
        let params = Params { loudness_match: false, ..Params::default() };
        // Abstand vorher rund 4 LU (inkl. K-Bewertung), Ziel 15 LU, erreichbar.
        let m = run_stems(params, 0.2, 0.1, 300);
        assert!(m.speech_active);
        assert!((m.ld_out - 15.0).abs() < 1.0, "{m:?}");
        // Zu weit weg: an der Grenze bleiben.
        let m = run_stems(params, 0.1, 0.4, 300);
        assert!(m.reduction_db <= 12.01 && m.boost_db <= 3.01, "{m:?}");
        // Abstand schon groß: nichts tun.
        let m = run_stems(params, 0.3, 0.003, 300);
        assert!(m.reduction_db < 0.1 && m.boost_db < 0.1, "{m:?}");
    }

    #[test]
    fn pause_reduction_is_small_and_missing_stems_fall_back() {
        let m = run_stems(Params::default(), 0.0, 0.2, 300);
        assert!(!m.speech_active && (m.reduction_db - 3.0).abs() < 0.1, "{m:?}");
        let mut c = Clarity::new(Layout::Stereo, Layout::Stereo, Params { mode: Mode::Stems, ..Params::default() });
        let x = vec![tone(500.0, 0.2, 0); 2];
        let mut y = vec![vec![0.0; BLOCK]; 2];
        assert_eq!(c.process(Some(&x), None, None, None, &mut y).0, Active::Bypass);
        let mut c = Clarity::new(Layout::Stereo, Layout::Stereo, Params::default());
        assert_eq!(c.process(Some(&x), None, None, None, &mut y).0, Active::Classic);
    }

    #[test]
    fn loudness_follows_the_programme() {
        // Klassisch auf Sprache in der Mitte plus Seite: die Spur soll so laut wie das Programm sein.
        let mut c = Clarity::new(Layout::Stereo, Layout::Stereo, Params::default());
        let mut last = Meters::default();
        for b in 0..4000 {
            let speech = tone(1000.0, 0.1, b);
            let wide = tone(330.0, 0.1, b);
            let x = vec![speech.iter().zip(&wide).map(|(s, w)| s + w).collect::<Vec<_>>(), speech.iter().zip(&wide).map(|(s, w)| s - w).collect()];
            let mut y = vec![vec![0.0; BLOCK]; 2];
            last = c.process(Some(&x), None, None, None, &mut y).1;
        }
        assert!((last.loudness_out - last.loudness_in).abs() < 0.5, "{last:?}");
    }

    #[test]
    fn model_estimate_is_used_and_losing_it_does_not_click() {
        let mut c = Clarity::new(Layout::Mono, Layout::Mono, neutral(Mode::Auto));
        let (mut x_all, mut y_all) = (Vec::new(), Vec::new());
        for b in 0..40 {
            let speech = tone(1000.0, 0.2, b);
            let x = vec![speech.iter().zip(&tone(5000.0, 0.1, b)).map(|(s, n)| s + n).collect::<Vec<_>>()];
            let mut y = vec![vec![0.0; BLOCK]];
            let estimate = (b % 7 != 3).then_some(speech.as_slice());
            let (active, _) = c.process(Some(&x), None, None, estimate, &mut y);
            assert_eq!(active, if estimate.is_some() { Active::Model } else { Active::Classic });
            x_all.extend_from_slice(&x[0]);
            y_all.extend_from_slice(&y[0]);
        }
        // Neutrale Werte: Summe aus Schätzung und Rest ist in jedem Weg das Original.
        let worst = (SHIFT + 4800..y_all.len()).map(|n| (y_all[n] - x_all[n - SHIFT]).abs());
        assert!(worst.fold(0.0f32, f32::max) < 1e-4);
    }
}
