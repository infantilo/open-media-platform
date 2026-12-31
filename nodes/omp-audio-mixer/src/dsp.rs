//! Eigenes Echtzeit-DSP des Audiomischers (Kapitel 26, `docs/entwuerfe/AUDIOMIXER-PLAN.md`).
//!
//! Warum eigener Code statt GStreamer-Elementen: auf dem Zielsystem sind
//! keine LADSPA/LV2-Plugins installiert, `audiodynamic` hat weder
//! Attack/Release/Knee noch Gain-Reduction-Auslesung, und es gibt weder
//! Gate/Expander, Kanal-Delay noch HPF im Standardumfang. Die Stufen hier
//! sind reine Rechenkerne auf interleaved-F32-Stereo (kein GStreamer-Bezug,
//! daher per Unit-Test prüfbar); `pipeline.rs` hängt sie als Pad-Probes in
//! den Streaming-Thread — dieselbe Realtime-Infrastruktur wie vorher, kein
//! zweiter Audio-Pfad.
//!
//! Kette pro Kanal: [`ProcStage`] (HPF → EQ → Detektor → Gate → Kompressor →
//! Delay → Pan) und danach [`FaderStage`] (Fader · Mute · AutoMix · Ducking,
//! geglättet). Fader steht bewusst *nach* der Bearbeitung und als eigene
//! Stufe, damit Pre-/Post-Fader-Abgriffe (Aux) echte unterschiedliche
//! Signalpunkte sind.

use crate::autogain::Slot;
use crate::leveler::{Leveler, LevelerParams};
use omp_audio_rules::meter::ShortTermMeter;
use std::f64::consts::{FRAC_1_SQRT_2, PI};
use std::sync::atomic::{AtomicU32, AtomicU64, Ordering};

pub const FS: f64 = 48000.0;
pub const CH: usize = 2;
const MAX_DELAY_MS: f64 = 2000.0;
/// Anzahl EQ-Bänder: Low-Shelf, Mid 1, Mid 2, High-Shelf (+ HPF separat).
pub const EQ_BANDS: usize = 4;

pub fn db_to_lin(db: f64) -> f64 {
    10f64.powf(db / 20.0)
}

pub fn lin_to_db(lin: f64) -> f64 {
    20.0 * lin.max(1e-9).log10()
}

/// `f32` in einem `AtomicU32` — Meter-/Zielwerte zwischen Audio-Thread und
/// Engine/UI ohne Lock.
#[derive(Default)]
pub struct AtomicF32(AtomicU32);

impl AtomicF32 {
    pub fn new(v: f32) -> Self {
        AtomicF32(AtomicU32::new(v.to_bits()))
    }
    pub fn get(&self) -> f32 {
        f32::from_bits(self.0.load(Ordering::Relaxed))
    }
    pub fn set(&self, v: f32) {
        self.0.store(v.to_bits(), Ordering::Relaxed);
    }
}

/// Filter- und Hüllkurvenzustände nach jedem Block bereinigen. Bei digitaler Stille klingen sie sonst bis in den Bereich der
/// Denormalzahlen aus und bleiben dort hängen; jede Rechnung damit dauert ein Vielfaches (gemessen 2–14 % eines Kerns je
/// stillem Kanal statt 0,1–1 %). Unendlich/NaN beginnt neu, statt den Kanal für immer zu verderben. −500 dB ist unhörbar.
fn settle<'a>(states: impl IntoIterator<Item = &'a mut f64>) {
    for s in states {
        if !(1e-25..1e12).contains(&s.abs()) {
            *s = 0.0;
        }
    }
}

// ───────────────────────────── Biquad / EQ ─────────────────────────────

#[derive(Clone, Copy, PartialEq, Debug)]
pub enum FilterKind {
    HighPass,
    LowShelf,
    Peak,
    HighShelf,
}

#[derive(Clone, Copy, Default)]
struct Biquad {
    b0: f64,
    b1: f64,
    b2: f64,
    a1: f64,
    a2: f64,
    z1: [f64; CH],
    z2: [f64; CH],
}

impl Biquad {
    fn identity() -> Self {
        Biquad {
            b0: 1.0,
            ..Default::default()
        }
    }

    /// RBJ-Audio-EQ-Cookbook.
    fn design(kind: FilterKind, freq: f64, q: f64, gain_db: f64) -> (f64, f64, f64, f64, f64) {
        let f = freq.clamp(10.0, FS * 0.45);
        let q = q.clamp(0.1, 20.0);
        let w0 = 2.0 * PI * f / FS;
        let (sw, cw) = w0.sin_cos();
        let alpha = sw / (2.0 * q);
        let a = 10f64.powf(gain_db / 40.0);
        let (b0, b1, b2, a0, a1, a2) = match kind {
            FilterKind::HighPass => (
                (1.0 + cw) / 2.0,
                -(1.0 + cw),
                (1.0 + cw) / 2.0,
                1.0 + alpha,
                -2.0 * cw,
                1.0 - alpha,
            ),
            FilterKind::Peak => (
                1.0 + alpha * a,
                -2.0 * cw,
                1.0 - alpha * a,
                1.0 + alpha / a,
                -2.0 * cw,
                1.0 - alpha / a,
            ),
            FilterKind::LowShelf => {
                let s = 2.0 * a.sqrt() * alpha;
                (
                    a * ((a + 1.0) - (a - 1.0) * cw + s),
                    2.0 * a * ((a - 1.0) - (a + 1.0) * cw),
                    a * ((a + 1.0) - (a - 1.0) * cw - s),
                    (a + 1.0) + (a - 1.0) * cw + s,
                    -2.0 * ((a - 1.0) + (a + 1.0) * cw),
                    (a + 1.0) + (a - 1.0) * cw - s,
                )
            }
            FilterKind::HighShelf => {
                let s = 2.0 * a.sqrt() * alpha;
                (
                    a * ((a + 1.0) + (a - 1.0) * cw + s),
                    -2.0 * a * ((a - 1.0) + (a + 1.0) * cw),
                    a * ((a + 1.0) + (a - 1.0) * cw - s),
                    (a + 1.0) - (a - 1.0) * cw + s,
                    2.0 * ((a - 1.0) - (a + 1.0) * cw),
                    (a + 1.0) - (a - 1.0) * cw - s,
                )
            }
        };
        (b0 / a0, b1 / a0, b2 / a0, a1 / a0, a2 / a0)
    }

    fn set(&mut self, kind: FilterKind, freq: f64, q: f64, gain_db: f64) {
        let (b0, b1, b2, a1, a2) = Self::design(kind, freq, q, gain_db);
        self.b0 = b0;
        self.b1 = b1;
        self.b2 = b2;
        self.a1 = a1;
        self.a2 = a2;
    }

    #[inline]
    fn process(&mut self, c: usize, x: f64) -> f64 {
        // Transponierte Direktform II.
        let y = self.b0 * x + self.z1[c];
        self.z1[c] = self.b1 * x - self.a1 * y + self.z2[c];
        self.z2[c] = self.b2 * x - self.a2 * y;
        y
    }

    fn settle(&mut self) {
        settle(self.z1.iter_mut().chain(&mut self.z2));
    }
}

/// Bandbreite in Hz (Altformat von `equalizer-nbands`, bleibt API) → Q.
pub fn bandwidth_to_q(freq: f64, width_hz: f64) -> f64 {
    (freq / width_hz.max(1.0)).clamp(0.1, 20.0)
}

#[derive(Clone, Copy, PartialEq, Debug)]
pub struct EqBandParams {
    pub freq: f64,
    pub q: f64,
    pub gain_db: f64,
}

#[derive(Clone, Copy, PartialEq, Debug)]
pub struct EqParams {
    pub bypass: bool,
    pub hp_enabled: bool,
    pub hp_freq: f64,
    pub bands: [EqBandParams; EQ_BANDS],
}

impl Default for EqParams {
    /// Frequenzen/Q der drei Altbänder wie vor Kapitel 26
    /// (Low 100/200 Hz, Mid 1000/1000 Hz, High 8000/4000 Hz Bandbreite).
    fn default() -> Self {
        EqParams {
            bypass: false,
            hp_enabled: false,
            hp_freq: 80.0,
            bands: [
                EqBandParams {
                    freq: 100.0,
                    q: bandwidth_to_q(100.0, 200.0),
                    gain_db: 0.0,
                },
                EqBandParams {
                    freq: 1000.0,
                    q: bandwidth_to_q(1000.0, 1000.0),
                    gain_db: 0.0,
                },
                EqBandParams {
                    freq: 3500.0,
                    q: 1.0,
                    gain_db: 0.0,
                },
                EqBandParams {
                    freq: 8000.0,
                    q: bandwidth_to_q(8000.0, 4000.0),
                    gain_db: 0.0,
                },
            ],
        }
    }
}

const BAND_KINDS: [FilterKind; EQ_BANDS] = [
    FilterKind::LowShelf,
    FilterKind::Peak,
    FilterKind::Peak,
    FilterKind::HighShelf,
];

struct Eq {
    params: EqParams,
    hp: Biquad,
    bands: [Biquad; EQ_BANDS],
    active: [bool; EQ_BANDS],
}

impl Eq {
    fn new() -> Self {
        let mut e = Eq {
            params: EqParams::default(),
            hp: Biquad::identity(),
            bands: [Biquad::identity(); EQ_BANDS],
            active: [false; EQ_BANDS],
        };
        e.set(EqParams::default());
        e
    }

    fn set(&mut self, p: EqParams) {
        self.params = p;
        self.hp
            .set(FilterKind::HighPass, p.hp_freq, FRAC_1_SQRT_2, 0.0);
        for (i, b) in p.bands.iter().enumerate() {
            self.bands[i].set(BAND_KINDS[i], b.freq, b.q, b.gain_db);
            // Flache Bänder überspringen (Gain 0 dB = exakt neutral).
            self.active[i] = b.gain_db.abs() > 0.01;
        }
    }

    #[inline]
    fn process(&mut self, c: usize, mut x: f64) -> f64 {
        if self.params.bypass {
            return x;
        }
        if self.params.hp_enabled {
            x = self.hp.process(c, x);
        }
        for i in 0..EQ_BANDS {
            if self.active[i] {
                x = self.bands[i].process(c, x);
            }
        }
        x
    }
}

// ───────────────────────────── Dynamik ─────────────────────────────

#[derive(Clone, Copy, PartialEq, Debug)]
pub struct CompParams {
    pub enabled: bool,
    pub threshold_db: f64,
    pub ratio: f64,
    pub attack_ms: f64,
    pub release_ms: f64,
    pub knee_db: f64,
    pub makeup_db: f64,
    /// `false` = Peak-, `true` = RMS-Detektion.
    pub rms: bool,
}

impl Default for CompParams {
    /// Threshold/Ratio wie der Altzustand (`-20 dB`, `2:1`), sonst moderate
    /// Rundfunk-Werte (nicht aggressiv).
    fn default() -> Self {
        CompParams {
            enabled: false,
            threshold_db: -20.0,
            ratio: 2.0,
            attack_ms: 15.0,
            release_ms: 150.0,
            knee_db: 6.0,
            makeup_db: 0.0,
            rms: true,
        }
    }
}

/// Faktor zu einem dB-Wert; gerechnet wird nur, wenn er sich ändert (`powf` je Sample ist der teuerste Teil der Dynamik).
#[derive(Default)]
struct DbGain {
    db: f64,
    lin: Option<f64>,
}

impl DbGain {
    #[inline]
    fn get(&mut self, db: f64) -> f64 {
        if let Some(lin) = self.lin.filter(|_| db == self.db) {
            return lin;
        }
        let lin = db_to_lin(db);
        (self.db, self.lin) = (db, Some(lin));
        lin
    }
}

/// Ein Schritt der Glättung; am Ziel rastet sie ein, statt sich ihm endlos zu nähern.
#[inline]
fn glide(cur: f64, target: f64, k: f64) -> f64 {
    let next = k * cur + (1.0 - k) * target;
    if (next - target).abs() < 1e-6 { target } else { next }
}

fn smooth_coeff(ms: f64) -> f64 {
    (-1.0 / (ms.max(0.01) * 0.001 * FS)).exp()
}

struct Compressor {
    p: CompParams,
    att: f64,
    rel: f64,
    rms_coeff: f64,
    sq: f64,
    /// Geglättete Gain-Reduction in dB (≤ 0).
    gr_db: f64,
    lin: DbGain,
}

impl Compressor {
    fn new() -> Self {
        let mut c = Compressor {
            p: CompParams::default(),
            att: 0.0,
            rel: 0.0,
            rms_coeff: smooth_coeff(10.0),
            sq: 0.0,
            gr_db: 0.0,
            lin: DbGain::default(),
        };
        c.set(CompParams::default());
        c
    }

    fn set(&mut self, p: CompParams) {
        self.p = p;
        self.att = smooth_coeff(p.attack_ms);
        self.rel = smooth_coeff(p.release_ms);
    }

    /// Statische Kennlinie (Soft-Knee nach Giannoulis/Massberg/Reiss).
    fn static_gain_db(&self, level_db: f64) -> f64 {
        let (t, r, w) = (
            self.p.threshold_db,
            self.p.ratio.max(1.0),
            self.p.knee_db.max(0.0),
        );
        let over = level_db - t;
        let out = if 2.0 * over < -w {
            level_db
        } else if 2.0 * over.abs() <= w {
            level_db + (1.0 / r - 1.0) * (over + w / 2.0).powi(2) / (2.0 * w.max(1e-9))
        } else {
            t + over / r
        };
        out - level_db
    }

    /// Verarbeitet einen Frame (verlinkt, gleiche Reduktion für beide Kanäle).
    #[inline]
    fn frame(&mut self, l: f64, r: f64) -> f64 {
        if !self.p.enabled {
            // Reduktion sanft auf 0 zurücklaufen lassen (kein Sprung bei Bypass).
            self.gr_db *= self.rel;
            if self.gr_db > -0.001 {
                self.gr_db = 0.0;
            }
            // Ausgeschaltet und zurückgelaufen: Faktor ist 1, `powf` je Sample sparen.
            if self.gr_db == 0.0 {
                return 1.0;
            }
            return db_to_lin(self.gr_db);
        }
        let level = if self.p.rms {
            let e = 0.5 * (l * l + r * r);
            self.sq = self.rms_coeff * self.sq + (1.0 - self.rms_coeff) * e;
            lin_to_db(self.sq.sqrt())
        } else {
            lin_to_db(l.abs().max(r.abs()))
        };
        let target = self.static_gain_db(level);
        let k = if target < self.gr_db {
            self.att
        } else {
            self.rel
        };
        self.gr_db = glide(self.gr_db, target, k);
        self.lin.get(self.gr_db + self.p.makeup_db)
    }
}

#[derive(Clone, Copy, PartialEq, Debug)]
pub struct GateParams {
    pub enabled: bool,
    pub threshold_db: f64,
    /// Maximale Absenkung in dB (negativ).
    pub range_db: f64,
    /// `>= 20` = klassisches Gate, darunter Expander (sanfter, für Sprache).
    pub ratio: f64,
    pub attack_ms: f64,
    pub hold_ms: f64,
    pub release_ms: f64,
    pub hysteresis_db: f64,
}

impl Default for GateParams {
    /// Sprach-tauglich: Expander 2:1, begrenzte Absenkung.
    fn default() -> Self {
        GateParams {
            enabled: false,
            threshold_db: -55.0,
            range_db: -30.0,
            ratio: 2.0,
            attack_ms: 5.0,
            hold_ms: 80.0,
            release_ms: 300.0,
            hysteresis_db: 4.0,
        }
    }
}

struct Gate {
    p: GateParams,
    att: f64,
    rel: f64,
    env: f64,
    open: bool,
    hold_left: f64,
    gain_db: f64,
    lin: DbGain,
}

impl Gate {
    fn new() -> Self {
        let mut g = Gate {
            p: GateParams::default(),
            att: 0.0,
            rel: 0.0,
            env: 0.0,
            open: true,
            hold_left: 0.0,
            gain_db: 0.0,
            lin: DbGain::default(),
        };
        g.set(GateParams::default());
        g
    }

    fn set(&mut self, p: GateParams) {
        self.p = p;
        self.att = smooth_coeff(p.attack_ms);
        self.rel = smooth_coeff(p.release_ms);
    }

    #[inline]
    fn frame(&mut self, l: f64, r: f64) -> f64 {
        if !self.p.enabled {
            self.gain_db *= self.att;
            if self.gain_db > -0.001 {
                self.gain_db = 0.0;
            }
            // Ausgeschaltet und zurückgelaufen: Faktor ist 1, `powf` je Sample sparen.
            if self.gain_db == 0.0 {
                self.open = true;
                return 1.0;
            }
            self.open = true;
            return db_to_lin(self.gain_db);
        }
        // Peak-Hüllkurve mit schnellem Anstieg und langsamem Abfall.
        let x = l.abs().max(r.abs());
        self.env = if x > self.env {
            x
        } else {
            self.env * 0.9995 + x * 0.0005
        };
        let level = lin_to_db(self.env);
        let thr = self.p.threshold_db;
        if level > thr {
            self.open = true;
            self.hold_left = self.p.hold_ms * 0.001 * FS;
        } else if self.open && level < thr - self.p.hysteresis_db {
            if self.hold_left > 0.0 {
                self.hold_left -= 1.0;
            } else {
                self.open = false;
            }
        }
        let range = self.p.range_db.min(0.0);
        let target = if self.open {
            0.0
        } else if self.p.ratio >= 20.0 {
            range
        } else {
            ((level - thr) * (self.p.ratio.max(1.0) - 1.0)).clamp(range, 0.0)
        };
        // Öffnen = Attack (Gain steigt), Schließen = Release.
        let k = if target > self.gain_db {
            self.att
        } else {
            self.rel
        };
        self.gain_db = glide(self.gain_db, target, k);
        self.lin.get(self.gain_db)
    }
}

// ───────────────────────────── Delay / Pan ─────────────────────────────

struct Delay {
    buf: Vec<f32>,
    cap: usize,
    pos: usize,
    cur: usize,
    tgt: usize,
    xfade: usize,
    enabled: bool,
}

const DELAY_XFADE: usize = 480;

impl Delay {
    fn new() -> Self {
        let cap = (MAX_DELAY_MS * 0.001 * FS) as usize + 2;
        Delay {
            buf: vec![0.0; cap * CH],
            cap,
            pos: 0,
            cur: 0,
            tgt: 0,
            xfade: 0,
            enabled: false,
        }
    }

    fn set(&mut self, enabled: bool, ms: f64) {
        let samples = ((ms.clamp(0.0, MAX_DELAY_MS) * 0.001 * FS) as usize).min(self.cap - 1);
        let tgt = if enabled { samples } else { 0 };
        self.enabled = enabled;
        if tgt != self.tgt {
            // Laufende Überblendung abschließen (auf alten Zielwert springen
            // wäre ein Klick), dann neue starten.
            if self.xfade > 0 {
                self.cur = self.tgt;
            }
            self.tgt = tgt;
            self.xfade = DELAY_XFADE;
        }
    }

    #[inline]
    fn read(&self, back: usize, c: usize) -> f32 {
        let idx = (self.pos + self.cap - back) % self.cap;
        self.buf[idx * CH + c]
    }

    /// `frame` ist ein Frame (L,R); schreibt, liest verzögert.
    #[inline]
    fn frame(&mut self, f: [f32; CH]) -> [f32; CH] {
        self.buf[self.pos * CH] = f[0];
        self.buf[self.pos * CH + 1] = f[1];
        let mut out = [0f32; CH];
        if self.cur == 0 && self.tgt == 0 && self.xfade == 0 {
            out = f;
        } else if self.xfade > 0 {
            let x = 1.0 - self.xfade as f32 / DELAY_XFADE as f32;
            for (c, o) in out.iter_mut().enumerate() {
                *o = self.read(self.cur, c) * (1.0 - x) + self.read(self.tgt, c) * x;
            }
            self.xfade -= 1;
            if self.xfade == 0 {
                self.cur = self.tgt;
            }
        } else {
            for (c, o) in out.iter_mut().enumerate() {
                *o = self.read(self.cur, c);
            }
        }
        self.pos = (self.pos + 1) % self.cap;
        out
    }
}

/// Balance-Gesetz für Stereo-Quellen: Mitte = Unity (bestehendes Verhalten
/// bleibt unverändert), zur Seite wird die Gegenseite mit Cosinus
/// abgesenkt. `pan` −1 (links) … +1 (rechts).
pub fn pan_gains(pan: f64) -> (f64, f64) {
    let p = pan.clamp(-1.0, 1.0);
    if p >= 0.0 {
        (((p * PI / 2.0).cos()).max(0.0), 1.0)
    } else {
        (1.0, ((-p * PI / 2.0).cos()).max(0.0))
    }
}

// ───────────────────────────── Meter / Detektor ─────────────────────────────

/// Detektorwerte eines Kanals (dB, FS = 0 dB) — vom Audio-Thread
/// geschrieben, von AutoMix/Ducking/UI gelesen. Alle Werte stammen aus dem
/// Signal *nach* HPF/EQ, aber *vor* Gate/Kompressor/Fader.
#[derive(Default)]
pub struct Meters {
    pub peak_db: AtomicF32,
    /// ~50 ms RMS.
    pub rms_db: AtomicF32,
    /// ~400 ms (Short-Term-Energie).
    pub short_db: AtomicF32,
    /// RMS im Sprachband (300–3400 Hz).
    pub speech_db: AtomicF32,
    pub comp_gr_db: AtomicF32,
    pub gate_gr_db: AtomicF32,
    /// Verstärkung der Pegelautomatik und die Lautheit davor (−120 = nicht gemessen).
    pub leveler_db: AtomicF32,
    pub lufs_s: AtomicF32,
    /// Pegel nach der Bearbeitung (vor Fader).
    pub post_rms_db: AtomicF32,
    /// Zeitstempel der letzten Aktualisierung (ms, monotone Uhr) — dient
    /// der Engine als Ausfallerkennung des Detektors.
    pub updated_ms: AtomicU64,
}

pub fn now_ms() -> u64 {
    use std::sync::OnceLock;
    use std::time::Instant;
    static T0: OnceLock<Instant> = OnceLock::new();
    // Offset, damit 0 als "noch nie" (z. B. `engine_beat_ms`) unterscheidbar bleibt.
    T0.get_or_init(Instant::now).elapsed().as_millis() as u64 + 100_000
}

impl Meters {
    pub fn new() -> Self {
        let m = Meters::default();
        for a in [
            &m.peak_db,
            &m.rms_db,
            &m.short_db,
            &m.speech_db,
            &m.post_rms_db,
        ] {
            a.set(-120.0);
        }
        m
    }
}

struct Detector {
    sq_fast: f64,
    sq_short: f64,
    sq_speech: f64,
    speech_hp: Biquad,
    speech_lp: Biquad,
    k_fast: f64,
    k_short: f64,
}

impl Detector {
    fn new() -> Self {
        let mut hp = Biquad::identity();
        hp.set(FilterKind::HighPass, 300.0, FRAC_1_SQRT_2, 0.0);
        // Tiefpass als gespiegelter Hochpass ist nicht nötig: einfacher
        // Sprachband-Näherung genügt hier ein zweiter Hochpass bei 3400 Hz
        // abgezogen — wir nutzen stattdessen ein HighShelf-Dämpfen.
        let mut lp = Biquad::identity();
        lp.set(FilterKind::HighShelf, 3400.0, FRAC_1_SQRT_2, -18.0);
        Detector {
            sq_fast: 0.0,
            sq_short: 0.0,
            sq_speech: 0.0,
            speech_hp: hp,
            speech_lp: lp,
            k_fast: smooth_coeff(50.0),
            k_short: smooth_coeff(400.0),
        }
    }
}

// ───────────────────────────── Verarbeitungsstufe ─────────────────────────────

/// Alle Bearbeitungsparameter eines Kanals (Config + Audio-State, ohne
/// Fader/Routing).
#[derive(Clone, Copy, PartialEq, Debug)]
pub struct ProcParams {
    pub eq: EqParams,
    pub comp: CompParams,
    pub gate: GateParams,
    pub delay_enabled: bool,
    pub delay_ms: f64,
    pub pan: f64,
    /// Polaritätsumkehr (Phase) am Kanaleingang.
    pub phase_invert: bool,
    /// Eingangsverstärkung (Einpegeln) vor EQ und Detektor; der Fader bleibt davon unberührt.
    pub input_gain_db: f64,
    /// Pegelautomatik (Kap. 141), nach Gate und Kompressor.
    pub leveler: LevelerParams,
}

impl Default for ProcParams {
    fn default() -> Self {
        ProcParams {
            eq: EqParams::default(),
            comp: CompParams::default(),
            gate: GateParams::default(),
            delay_enabled: false,
            delay_ms: 0.0,
            pan: 0.0,
            phase_invert: false,
            input_gain_db: 0.0,
            leveler: LevelerParams::default(),
        }
    }
}

pub struct ProcStage {
    eq: Eq,
    gate: Gate,
    comp: Compressor,
    delay: Delay,
    det: Detector,
    pan_l: f64,
    pan_r: f64,
    /// Aktuelle (geglättete) Eingangsverstärkung, linear.
    in_gain: f64,
    leveler: Leveler,
    /// Block vor der Pegelautomatik (Messsignal), wiederverwendet.
    lev_in: Vec<f32>,
    /// Zuletzt angewandte Verstärkung der Automatik, linear.
    lev_gain: f64,
    /// Von außen: Kanal zu bzw. in aktiver AutoMix-Gruppe (s. [`Leveler::step`]).
    pub frozen: bool,
    pub narrow: bool,
    /// Einpegeln läuft: Messwerte sammeln (s. `autogain`).
    pub measure: bool,
    pub measured: Vec<Slot>,
    probe: Option<(ShortTermMeter, usize, f64)>,
    probe_in: Vec<f32>,
    params: ProcParams,
}

impl ProcStage {
    pub fn new() -> Self {
        ProcStage {
            eq: Eq::new(),
            gate: Gate::new(),
            comp: Compressor::new(),
            delay: Delay::new(),
            det: Detector::new(),
            pan_l: 1.0,
            pan_r: 1.0,
            in_gain: 1.0,
            leveler: Leveler::new(),
            lev_in: Vec::new(),
            lev_gain: 1.0,
            frozen: false,
            narrow: false,
            measure: false,
            measured: Vec::new(),
            probe: None,
            probe_in: Vec::new(),
            params: ProcParams::default(),
        }
    }

    /// Verstärkung der Pegelautomatik nach einem Neuaufbau des Zweigs übernehmen.
    pub fn resume_leveler(&mut self, gain_db: f64) {
        self.leveler = Leveler::resume(gain_db);
        self.lev_gain = db_to_lin(gain_db);
    }

    pub fn set_params(&mut self, p: ProcParams) {
        if p.eq != self.params.eq {
            self.eq.set(p.eq);
        }
        if p.gate != self.params.gate {
            self.gate.set(p.gate);
        }
        if p.comp != self.params.comp {
            self.comp.set(p.comp);
        }
        if p.delay_enabled != self.params.delay_enabled || p.delay_ms != self.params.delay_ms {
            self.delay.set(p.delay_enabled, p.delay_ms);
        }
        self.params = p;
    }

    fn settle(&mut self) {
        let (eq, det) = (&mut self.eq, &mut self.det);
        eq.bands.iter_mut().chain([&mut eq.hp, &mut det.speech_hp, &mut det.speech_lp]).for_each(Biquad::settle);
        settle([
            &mut det.sq_fast,
            &mut det.sq_short,
            &mut det.sq_speech,
            &mut self.gate.env,
            &mut self.gate.gain_db,
            &mut self.comp.sq,
            &mut self.comp.gr_db,
        ]);
    }

    /// Bearbeitet `buf` (interleaved L/R) in place und aktualisiert `meters`.
    pub fn process(&mut self, buf: &mut [f32], meters: &Meters) {
        let frames = buf.len() / CH;
        if frames == 0 {
            return;
        }
        let (tl, tr) = pan_gains(self.params.pan);
        let (mut gl, mut gr) = (self.pan_l, self.pan_r);
        let (dl, dr) = ((tl - gl) / frames as f64, (tr - gr) / frames as f64);
        let mut peak = 0f64;
        let mut sum_pre = 0f64;
        let mut sum_post = 0f64;
        let mut min_comp = 0f64;
        let mut min_gate = 0f64;
        let pol = if self.params.phase_invert { -1.0 } else { 1.0 };
        // Ein einziger ungültiger Wert machte sonst die ganze Summe stumm.
        let input = |x: f32| if x.is_finite() { x as f64 * pol } else { 0.0 };
        // Verstärkungssprünge über rund 20 ms glätten (Zeitkonstante 5 ms bei 48 kHz).
        let in_target = db_to_lin(self.params.input_gain_db);
        const IN_SMOOTH: f64 = 1.0 / 240.0;
        // Die Automatik regelt mit dem Ergebnis des vorigen Blocks (keine Vorausschau), als Rampe.
        let lev_target = db_to_lin(self.leveler.gain_db());
        let mut lev = self.lev_gain;
        let lev_step = (lev_target - lev) / frames as f64;
        self.lev_in.clear();
        self.probe_in.clear();
        for n in 0..frames {
            if self.in_gain != in_target {
                self.in_gain += (in_target - self.in_gain) * IN_SMOOTH;
                if (self.in_gain - in_target).abs() < 1e-6 * in_target {
                    self.in_gain = in_target;
                }
            }
            let l = self.eq.process(0, input(buf[n * CH]) * self.in_gain);
            let r = self.eq.process(1, input(buf[n * CH + 1]) * self.in_gain);

            if self.measure {
                self.probe_in.extend([l as f32, r as f32]);
            }

            // Detektor (vor Dynamik).
            peak = peak.max(l.abs()).max(r.abs());
            let e = 0.5 * (l * l + r * r);
            sum_pre += e;
            let d = &mut self.det;
            d.sq_fast = d.k_fast * d.sq_fast + (1.0 - d.k_fast) * e;
            d.sq_short = d.k_short * d.sq_short + (1.0 - d.k_short) * e;
            let m = 0.5 * (l + r);
            let s = d.speech_lp.process(0, d.speech_hp.process(0, m));
            d.sq_speech = d.k_fast * d.sq_speech + (1.0 - d.k_fast) * s * s;

            let g_gate = self.gate.frame(l, r);
            let (l2, r2) = (l * g_gate, r * g_gate);
            let g_comp = self.comp.frame(l2, r2);
            min_gate = min_gate.min(self.gate.gain_db);
            min_comp = min_comp.min(self.comp.gr_db);
            let (l3, r3) = (l2 * g_comp, r2 * g_comp);
            if self.params.leveler.enabled {
                self.lev_in.extend([l3 as f32, r3 as f32]);
            }
            lev += lev_step;
            let out = self.delay.frame([(l3 * lev) as f32, (r3 * lev) as f32]);
            gl += dl;
            gr += dr;
            let (ol, or) = (out[0] as f64 * gl, out[1] as f64 * gr);
            sum_post += 0.5 * (ol * ol + or * or);
            buf[n * CH] = ol as f32;
            buf[n * CH + 1] = or as f32;
        }
        self.pan_l = tl;
        self.pan_r = tr;
        self.settle();
        self.lev_gain = lev_target;
        if self.params.leveler.enabled || self.leveler.gain_db() != 0.0 {
            if !self.params.leveler.enabled {
                self.lev_in.resize(frames * CH, 0.0);
            }
            self.leveler.step(&self.lev_in, self.frozen, self.narrow, &self.params.leveler);
        }
        if !self.measure {
            self.probe = None;
        } else if self.probe.is_none() {
            self.probe = ShortTermMeter::new(2, 48_000).ok().map(|m| (m, 0, 0.0));
        }
        if let Some((meter, updates, held)) = &mut self.probe {
            *held = held.max(peak);
            if meter.push(&self.probe_in) {
                *updates += 1;
                // Die ersten 400 ms füllen erst das Fenster.
                if *updates >= 4 {
                    self.measured.push(Slot {
                        lufs: meter.momentary().unwrap_or(-120.0),
                        // Sprachband höchstens 12 dB unter dem Gesamtpegel (sonst Brummen, Trittschall).
                        speechy: self.det.sq_speech > self.det.sq_fast * 0.063,
                        peak_db: lin_to_db(*held),
                    });
                    *held = 0.0;
                }
            }
        }
        meters.leveler_db.set(self.leveler.gain_db() as f32);
        meters.lufs_s.set(self.leveler.lufs().map_or(-120.0, |l| l as f32));
        let nf = frames as f64;
        meters.peak_db.set(lin_to_db(peak) as f32);
        meters
            .rms_db
            .set(lin_to_db((self.det.sq_fast).sqrt()) as f32);
        meters
            .short_db
            .set(lin_to_db((self.det.sq_short).sqrt()) as f32);
        meters
            .speech_db
            .set(lin_to_db((self.det.sq_speech).sqrt()) as f32);
        meters
            .post_rms_db
            .set(lin_to_db((sum_post / nf).sqrt()) as f32);
        let _ = sum_pre;
        meters.comp_gr_db.set(min_comp as f32);
        meters.gate_gr_db.set(min_gate as f32);
        meters.updated_ms.store(now_ms(), Ordering::Relaxed);
    }
}

/// Fader am unteren Anschlag: die Stellung neu angelegter Kanäle.
pub const FADER_CLOSED_DB: f64 = -60.0;

/// Zwischen Control-Pfad, Engine-Thread und Audio-Thread geteilter
/// Kanalzustand. Audio-Thread liest nur (Parameter hinter kurzem Lock mit
/// Versionszähler, Gains als Atomics) und schreibt die Meter.
pub struct ChannelShared {
    params: std::sync::Mutex<ProcParams>,
    version: AtomicU64,
    pub meters: Meters,
    /// Manueller Fader (dB).
    pub fader_db: AtomicF32,
    pub muted: std::sync::atomic::AtomicBool,
    /// Anteil des AutoMix (dB, ≤ 0) und des Duckings (dB, ≤ 0) — von der
    /// Engine geschrieben, getrennt vom Fader, damit die UI die Ursache
    /// einer Pegeländerung unterscheiden kann.
    pub auto_db: AtomicF32,
    pub duck_db: AtomicF32,
    /// Gruppen-Fader/-Mute (von der Engine aus der Gruppenkonfiguration
    /// geschrieben) — additiv zum individuellen Fader, der unverändert bleibt.
    pub group_db: AtomicF32,
    pub group_muted: std::sync::atomic::AtomicBool,
    /// Lebenszeichen der Automations-Engine (ms, `now_ms`). Ist es älter als
    /// [`ENGINE_TIMEOUT_MS`], ignoriert die Fader-Stufe AutoMix/Ducking
    /// (Fail-Safe: Fader bleibt der manuelle Wert, keine hängenden Anteile).
    pub engine_beat_ms: AtomicU64,
    /// Kanal ist auf den Programm-Bus geroutet. Aux-Sends bleiben davon
    /// unberührt (ein Kanal kann nur auf Aux/N-1 laufen).
    pub main_route: std::sync::atomic::AtomicBool,
    /// Kanal mischt in einer aktiven AutoMix-Gruppe (Engine): begrenzt die Pegelautomatik.
    pub leveler_narrow: std::sync::atomic::AtomicBool,
    /// Einpegeln: an, solange gemessen wird; die Messwerte legt die Bearbeitungsstufe hier ab.
    pub measuring: std::sync::atomic::AtomicBool,
    pub measured: std::sync::Mutex<Vec<Slot>>,
    /// Abgeleitet (Engine): tatsächlich hörbar im Programm (`rules::on_air`).
    pub on_air: std::sync::atomic::AtomicBool,
    /// Audio-folgt-Video-Tor (Kap. 31.3): Ziel (linear, 1 = offen, 0 = zu) und Rampenlänge in
    /// Frames; `afv_ver` zählt die Aufträge. Die Rampe läuft sample-genau in den Audio-Stufen
    /// ([`AfvGate`]), nicht zeitgesteuert über die Steuerschnittstelle.
    afv_target: AtomicF32,
    afv_frames: AtomicU64,
    afv_ver: AtomicU64,
    /// Geplanter Schaltzeitpunkt (TAI ns, `takeAt`, Kap. 31.4); 0 = sofort.
    afv_at: AtomicU64,
    /// Lesezustand des Eingangs: seine Latenz verschiebt den Zeitstempel im Mischer gegen den Ursprung des Tons.
    pub input: std::sync::Mutex<Option<std::sync::Arc<omp_mediaio::mxl::GateStats>>>,
    /// Ab diesem Ursprung (TAI ns) ist der Kanal stumm, 0 = keine Schranke: Gegenstück zum angehaltenen Bild des Bildmischers
    /// (Kap. 127), unabhängig vom AFV-Tor.
    pub limit_at: AtomicU64,
    /// Bis zu diesem Ursprung (TAI ns) ist der Kanal noch stumm, 0 = keine Untergrenze. Der Parallelkanal öffnet einen Kanal damit
    /// genau am Umschaltpunkt: was der Player davor noch liefert (altes Material während des Ladens), ist nie zu hören.
    pub open_from: AtomicU64,
    /// Vorgegebene Mindest-Leselatenz (ns, Kap. 127); 0 = keine.
    pub min_latency_ns: AtomicU64,
    /// Die Vorgabe ist der feste Wert statt der Untergrenze (Kap. 129).
    pub latency_fixed: std::sync::atomic::AtomicBool,
    /// Etikett-Abzug (ns, Kap. 129): um so viel ist der Ton zu spät gestempelt, z. B. Rückweg eines externen Effektgeräts.
    pub offset_ns: AtomicU64,
    /// Aux-Sends dieses Kanals (Schlüssel = Aux-ID).
    sends: std::sync::Mutex<std::collections::HashMap<String, std::sync::Arc<SendShared>>>,
}

pub const ENGINE_TIMEOUT_MS: u64 = 1000;

/// Zustand eines Aux-Sends (Kanal → Aux-Bus), vom Audio-Thread der
/// Send-Probe gelesen. Es gibt nur einen Abgriff (nach der Bearbeitung,
/// vor dem Fader): *Pre-Fader* nutzt das Signal unverändert, *Post-Fader*
/// multipliziert den aktuellen Fader-Gesamtgain (Fader · Mute · AutoMix ·
/// Ducking · Gruppe) darauf — dadurch folgt ein Post-Send exakt dem, was
/// im Programm hörbar ist, und ein Pre-Send bleibt davon unberührt.
pub struct SendShared {
    pub enabled: std::sync::atomic::AtomicBool,
    pub level_db: AtomicF32,
    pub post: std::sync::atomic::AtomicBool,
    /// Surround-Panner (Kap. 32.2) für Sends auf 5.1-/7.1-Busse; `pan_ver` zählt die Änderungen.
    pub pan: std::sync::Mutex<PanParams>,
    pub pan_ver: AtomicU64,
}

/// Aus dem „Joystick“ abgeleitete Panner-Parameter eines Sends auf einen Surround-Bus.
/// `x` −1 links … +1 rechts (Balance des Stereobilds), `y` +1 vorn … −1 hinten,
/// `center` 0…1 (Anteil des Mittensignals auf den Center-Lautsprecher), `lfe_db` Pegel
/// auf den LFE-Kanal ([`PAN_LFE_OFF_DB`] = aus).
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct PanParams {
    pub x: f64,
    pub y: f64,
    pub center: f64,
    pub lfe_db: f64,
}

pub const PAN_LFE_OFF_DB: f64 = -60.0;

impl Default for PanParams {
    /// Entspricht der früheren Abbildung per `audioconvert`: L→FL, R→FR, sonst still.
    fn default() -> Self {
        PanParams {
            x: 0.0,
            y: 1.0,
            center: 0.0,
            lfe_db: PAN_LFE_OFF_DB,
        }
    }
}

impl PanParams {
    pub fn clamped(self) -> Self {
        PanParams {
            x: self.x.clamp(-1.0, 1.0),
            y: self.y.clamp(-1.0, 1.0),
            center: self.center.clamp(0.0, 1.0),
            lfe_db: self.lfe_db.clamp(PAN_LFE_OFF_DB, 6.0),
        }
    }
}

/// Mischmatrix (Zeilen = Buskanäle, Spalten = L/R des Kanals) für einen 5.1-Bus (`out` = 6:
/// FL FR FC LFE RL RR) oder 7.1-Bus (`out` = 8: … SL SR). Konstante Leistung zwischen vorn und
/// hinten; das Stereobild bleibt erhalten (L→links, R→rechts), `x` ist eine Balance.
pub fn pan_matrix(out: u32, p: &PanParams) -> Vec<Vec<f64>> {
    let p = p.clamped();
    let theta = (1.0 - p.y) / 2.0 * std::f64::consts::FRAC_PI_2;
    let (front, rear) = (theta.cos(), theta.sin());
    let gl = if p.x <= 0.0 {
        1.0
    } else {
        (p.x * std::f64::consts::FRAC_PI_2).cos()
    };
    let gr = if p.x >= 0.0 {
        1.0
    } else {
        (-p.x * std::f64::consts::FRAC_PI_2).cos()
    };
    let c = p.center;
    let h = std::f64::consts::FRAC_1_SQRT_2;
    let lfe = if p.lfe_db <= PAN_LFE_OFF_DB + 0.01 {
        0.0
    } else {
        db_to_lin(p.lfe_db) * 0.5
    };
    let mut m = vec![
        vec![front * gl * (1.0 - c), 0.0],
        vec![0.0, front * gr * (1.0 - c)],
        vec![c * front * gl * h, c * front * gr * h],
        vec![lfe, lfe],
    ];
    if out == 8 {
        // Hinten teilt sich konstant-leistend auf Rear und Side.
        m.push(vec![rear * gl * h, 0.0]);
        m.push(vec![0.0, rear * gr * h]);
        m.push(vec![rear * gl * h, 0.0]);
        m.push(vec![0.0, rear * gr * h]);
    } else {
        m.push(vec![rear * gl, 0.0]);
        m.push(vec![0.0, rear * gr]);
    }
    m
}

/// `audiomixmatrix`-Syntax (`<<a,b>,<c,d>>`) für [`pan_matrix`].
pub fn matrix_to_gst_string(m: &[Vec<f64>]) -> String {
    let rows: Vec<String> = m
        .iter()
        .map(|r| {
            format!(
                "<{}>",
                r.iter()
                    .map(|v| format!("(double){v:.6}"))
                    .collect::<Vec<_>>()
                    .join(",")
            )
        })
        .collect();
    format!("<{}>", rows.join(","))
}

impl SendShared {
    pub fn new() -> Self {
        SendShared {
            enabled: std::sync::atomic::AtomicBool::new(false),
            level_db: AtomicF32::new(0.0),
            post: std::sync::atomic::AtomicBool::new(true),
            pan: std::sync::Mutex::new(PanParams::default()),
            pan_ver: AtomicU64::new(0),
        }
    }

    pub fn set_pan(&self, p: PanParams) {
        *self.pan.lock().expect("lock poisoned") = p.clamped();
        self.pan_ver.fetch_add(1, Ordering::Release);
    }

    pub fn pan(&self) -> PanParams {
        *self.pan.lock().expect("lock poisoned")
    }

    /// Ziel-Gain (linear) dieses Sends für den aktuellen Kanalzustand.
    pub fn target_gain(&self, ch: &ChannelShared) -> f64 {
        if !self.enabled.load(Ordering::Relaxed) {
            return 0.0;
        }
        let post = if self.post.load(Ordering::Relaxed) {
            ch.total_gain()
        } else {
            1.0
        };
        db_to_lin(self.level_db.get() as f64) * post
    }
}

impl Default for SendShared {
    fn default() -> Self {
        Self::new()
    }
}

impl ChannelShared {
    /// Leselatenz des Eingangs (ns). Kap. 127: ein geplanter Wechsel gilt für den Ton, der zu diesem Zeitpunkt GEHÖRT —
    /// sonst öffnet der Kanal, bevor der neue Ton da ist (Loch), und schließt, bevor der alte zu Ende ist.
    pub fn input_latency_ns(&self) -> u64 {
        self.input.lock().expect("lock poisoned").as_ref().map_or(0, |g| g.latency_ns.load(Ordering::Relaxed))
    }

    /// Vorgabe an den Leser weiterreichen (je Block: der Eingang kann gewechselt haben). Ein geschlossener Kanal ist unhörbar,
    /// seine Latenz darf zügig sinken.
    pub fn steer_input(&self) {
        if let Some(g) = self.input.lock().expect("lock poisoned").as_ref() {
            self.steer(g);
        }
    }

    pub fn steer(&self, g: &omp_mediaio::mxl::GateStats) {
        g.min_ns.store(self.min_latency_ns.load(Ordering::Relaxed), Ordering::Relaxed);
        g.fixed.store(self.latency_fixed.load(Ordering::Relaxed), Ordering::Relaxed);
        g.offset_ns.store(self.offset_ns.load(Ordering::Relaxed), Ordering::Relaxed);
        g.idle.store(!self.afv_is_open(), Ordering::Relaxed);
    }

    pub fn new() -> Self {
        ChannelShared {
            params: std::sync::Mutex::new(ProcParams::default()),
            version: AtomicU64::new(1),
            meters: Meters::new(),
            fader_db: AtomicF32::new(0.0),
            muted: std::sync::atomic::AtomicBool::new(false),
            auto_db: AtomicF32::new(0.0),
            duck_db: AtomicF32::new(0.0),
            group_db: AtomicF32::new(0.0),
            group_muted: std::sync::atomic::AtomicBool::new(false),
            engine_beat_ms: AtomicU64::new(0),
            main_route: std::sync::atomic::AtomicBool::new(true),
            leveler_narrow: std::sync::atomic::AtomicBool::new(false),
            measuring: std::sync::atomic::AtomicBool::new(false),
            measured: std::sync::Mutex::new(Vec::new()),
            on_air: std::sync::atomic::AtomicBool::new(false),
            afv_target: AtomicF32::new(1.0),
            afv_frames: AtomicU64::new(0),
            afv_ver: AtomicU64::new(0),
            afv_at: AtomicU64::new(0),
            input: std::sync::Mutex::new(None),
            limit_at: AtomicU64::new(0),
            open_from: AtomicU64::new(0),
            min_latency_ns: AtomicU64::new(0),
            latency_fixed: Default::default(),
            offset_ns: AtomicU64::new(0),
            sends: std::sync::Mutex::new(std::collections::HashMap::new()),
        }
    }

    /// Send-Zustand für `aux_id` (wird bei Bedarf angelegt).
    pub fn send(&self, aux_id: &str) -> std::sync::Arc<SendShared> {
        self.sends
            .lock()
            .expect("lock poisoned")
            .entry(aux_id.to_string())
            .or_insert_with(|| std::sync::Arc::new(SendShared::new()))
            .clone()
    }

    /// Alle Sends, die aktuell eingeschaltet sind (Aux-ID).
    pub fn enabled_sends(&self) -> Vec<String> {
        self.sends
            .lock()
            .expect("lock poisoned")
            .iter()
            .filter(|(_, s)| s.enabled.load(Ordering::Relaxed))
            .map(|(k, _)| k.clone())
            .collect()
    }

    pub fn set_params(&self, p: ProcParams) {
        *self.params.lock().expect("lock poisoned") = p;
        self.version.fetch_add(1, Ordering::Release);
    }

    /// Audio-Thread: übernimmt neue Parameter, falls sich die Version geändert hat.
    pub fn refresh(&self, stage: &mut ProcStage, seen: &mut u64) {
        let v = self.version.load(Ordering::Acquire);
        if v != *seen {
            let p = *self.params.lock().expect("lock poisoned");
            stage.set_params(p);
            *seen = v;
        }
    }

    /// Lebt die Automations-Engine (für diesen Kanal)?
    pub fn engine_alive(&self) -> bool {
        now_ms().saturating_sub(self.engine_beat_ms.load(Ordering::Relaxed)) < ENGINE_TIMEOUT_MS
    }

    /// AFV-Tor öffnen/schließen: `open` mit Rampe über `frames` Samples (0 = hart).
    #[cfg(test)]
    pub fn set_afv(&self, open: bool, frames: u64) {
        self.set_afv_at(open, frames, 0);
    }

    /// Wie [`set_afv`](Self::set_afv), aber erst ab dem Sample, das auf `at_tai_ns` (TAI) fällt
    /// (0 = sofort). Der Audio-Thread rechnet den Zeitpunkt in einen Sample-Versatz im Buffer um.
    pub fn set_afv_at(&self, open: bool, frames: u64, at_tai_ns: u64) {
        self.afv_target.set(if open { 1.0 } else { 0.0 });
        self.afv_frames.store(frames, Ordering::Relaxed);
        self.afv_at.store(at_tai_ns, Ordering::Relaxed);
        self.afv_ver.fetch_add(1, Ordering::Release);
    }

    /// AFV-Tor offen (Ziel; die Rampe läuft sample-genau im Audio-Thread).
    pub fn afv_is_open(&self) -> bool {
        self.afv_target.get() > 0.5
    }

    /// Vom Bediener geöffnet: nicht stumm (Kanal/Gruppe), Kanal- und Gruppenfader offen. Anders als On-Air ohne AFV-Tor,
    /// AutoMix und Ducking: „Video folgt Audio“ braucht auch das Mikrofon, das erst durch den Bildschnitt hörbar wird.
    pub fn is_opened(&self) -> bool {
        let fader = self.fader_db.get();
        let open = crate::rules::FADER_OPEN_DB as f32;
        !self.muted.load(Ordering::Relaxed)
            && !self.group_muted.load(Ordering::Relaxed)
            && fader > open
            && fader + self.group_db.get() > open
    }

    /// Gain Richtung Programm-Bus: wie [`total_gain`](Self::total_gain),
    /// aber 0 ohne Programm-Routing.
    pub fn main_gain(&self) -> f64 {
        if self.main_route.load(Ordering::Relaxed) {
            self.total_gain()
        } else {
            0.0
        }
    }

    /// Effektiver Pegel (dB) im Programm vor dem Routing: Fader + Gruppe +
    /// AutoMix + Ducking (`-inf`-Ersatz −120 bei Mute) — Eingang der On-Air-Ableitung.
    pub fn effective_db(&self) -> f64 {
        let g = self.total_gain() * self.afv_target.get() as f64;
        if g <= 0.0 { -120.0 } else { lin_to_db(g) }
    }

    /// Gesamtgain der Fader-Stufe (linear): Fader + Gruppe (+ AutoMix +
    /// Ducking, solange die Engine lebt). Mute (Kanal oder Gruppe) = Stille.
    pub fn total_gain(&self) -> f64 {
        if self.muted.load(Ordering::Relaxed) || self.group_muted.load(Ordering::Relaxed) {
            return 0.0;
        }
        let mut db = self.fader_db.get() as f64;
        // Unterer Anschlag („−∞“ in der Oberfläche): wirklich still, nicht nur −60 dB leiser.
        if db <= FADER_CLOSED_DB {
            return 0.0;
        }
        if self.engine_alive() {
            db +=
                self.group_db.get() as f64 + self.auto_db.get() as f64 + self.duck_db.get() as f64;
        }
        db_to_lin(db)
    }
}

// ───────────────────────────── Fader-Stufe ─────────────────────────────

/// Geglätteter Endgain: Fader · Mute · AutoMix · Ducking. Die vier
/// Anteile bleiben getrennt lesbar (UI: manuell ≠ AutoMix ≠ Duck).
pub struct FaderStage {
    last: f64,
    /// Kanalzahl der verarbeiteten Puffer (Standard Stereo; Gruppen-Busse bis 16).
    ch: usize,
}

impl FaderStage {
    pub fn new() -> Self {
        FaderStage { last: 1.0, ch: CH }
    }

    pub fn with_channels(ch: usize) -> Self {
        FaderStage {
            last: 1.0,
            ch: ch.max(1),
        }
    }

    /// Rampt linear über den Buffer vom letzten zum neuen Gesamtgain
    /// (kein Zipper-Rauschen bei Fader-/Engine-Änderungen).
    pub fn process(&mut self, buf: &mut [f32], target: f64) {
        let ch = self.ch;
        let frames = buf.len() / ch;
        if frames == 0 {
            return;
        }
        if (target - self.last).abs() < 1e-9 && (target - 1.0).abs() < 1e-9 {
            return;
        }
        let step = (target - self.last) / frames as f64;
        let mut g = self.last;
        for n in 0..frames {
            g += step;
            for c in 0..ch {
                buf[n * ch + c] = (buf[n * ch + c] as f64 * g) as f32;
            }
        }
        self.last = target;
    }
}

/// Sample-genaue AFV-Rampe (Kap. 31.3): pro Audio-Stufe ein Zustand, der dem Auftrag aus
/// [`ChannelShared::set_afv`] folgt; linear in der Amplitude über die vorgegebene Frame-Zahl.
pub struct AfvGate {
    cur: f64,
    step: f64,
    remaining: u64,
    target: f64,
    seen: u64,
    ch: usize,
    /// Auftrag, der auf seinen TAI-Zeitpunkt wartet: (Zeitpunkt, Ziel, Rampen-Frames).
    pending: Option<(u64, f64, u64)>,
    /// Verstärkung der Schranke `limit_at` (1 = offen).
    lim: f64,
}

/// Rampe der Schranke: 1 ms.
const LIMIT_STEP: f64 = 1.0 / 48.0;

impl AfvGate {
    pub fn new(ch: usize) -> Self {
        AfvGate {
            cur: 1.0,
            step: 0.0,
            remaining: 0,
            target: 1.0,
            seen: 0,
            ch: ch.max(1),
            pending: None,
            lim: 1.0,
        }
    }

    /// Tor für einen neu aufgebauten Kanalzweig: beginnt im geltenden Zustand statt offen. Ein noch geplanter Auftrag wartet weiter,
    /// bis dahin gilt sein Gegenteil. Mit Schranke beginnt der Zweig geschlossen.
    pub fn resume(ch: usize, shared: &ChannelShared) -> Self {
        let mut g = Self::new(ch);
        g.seen = shared.afv_ver.load(Ordering::Acquire);
        if g.seen != 0 {
            let target = shared.afv_target.get() as f64;
            let at = shared.afv_at.load(Ordering::Relaxed);
            g.cur = if at == 0 { target } else { 1.0 - target };
            g.target = g.cur;
            g.pending = (at != 0).then(|| (at, target, shared.afv_frames.load(Ordering::Relaxed)));
        }
        if shared.limit_at.load(Ordering::Relaxed) != 0 || shared.open_from.load(Ordering::Relaxed) != 0 {
            g.lim = 0.0;
        }
        g
    }

    fn apply(&mut self, target: f64, frames: u64) {
        self.target = target;
        if frames == 0 {
            self.cur = target;
            self.remaining = 0;
        } else {
            self.remaining = frames;
            self.step = (target - self.cur) / frames as f64;
        }
    }

    #[cfg(test)]
    pub fn process(&mut self, buf: &mut [f32], shared: &ChannelShared) {
        self.process_at(buf, shared, &|| None);
    }

    /// `buf_tai` liefert die TAI-Zeit des ersten Samples dieses Buffers (nur bei geplantem
    /// Auftrag aufgerufen); `None` = unbekannt → Auftrag sofort ausführen.
    pub fn process_at(
        &mut self,
        buf: &mut [f32],
        shared: &ChannelShared,
        buf_tai: &dyn Fn() -> Option<u64>,
    ) {
        let v = shared.afv_ver.load(Ordering::Acquire);
        if v != self.seen {
            self.seen = v;
            let target = shared.afv_target.get() as f64;
            let frames = shared.afv_frames.load(Ordering::Relaxed);
            let at = shared.afv_at.load(Ordering::Relaxed);
            if at == 0 {
                self.pending = None;
                self.apply(target, frames);
            } else {
                self.pending = Some((at, target, frames));
            }
        }
        // Frame-Index im Buffer, ab dem der geplante Auftrag gilt.
        let ch = self.ch;
        let nframes = buf.len() / ch;
        let mut apply_at: Option<(usize, f64, u64)> = None;
        if let Some((at, target, frames)) = self.pending {
            let off = match buf_tai() {
                Some(t0) if at > t0 => ((at - t0) as u128 * 48_000 + 500_000_000) / 1_000_000_000,
                _ => 0,
            } as usize;
            if off < nframes {
                apply_at = Some((off, target, frames));
                self.pending = None;
            }
        }
        // Fenster in Frame-Indizes: hörbar von `open` bis `limit`; ohne bekannte Zeit geschlossen.
        let index = |at: u64| match buf_tai() {
            Some(t0) if at > t0 => Some(((at - t0) as u128 * 48_000 / 1_000_000_000) as usize),
            Some(_) => Some(0),
            None => None,
        };
        let limit = match shared.limit_at.load(Ordering::Relaxed) {
            0 => usize::MAX,
            at => index(at).unwrap_or(0),
        };
        let open = match shared.open_from.load(Ordering::Relaxed) {
            0 => 0,
            at => index(at).unwrap_or(usize::MAX),
        };
        if apply_at.is_none() && self.remaining == 0 && (self.cur - 1.0).abs() < 1e-9 && open == 0 && limit >= nframes && self.lim >= 1.0 {
            return;
        }
        for (i, frame) in buf.chunks_exact_mut(ch).enumerate() {
            if let Some((off, target, frames)) = apply_at
                && i == off
            {
                self.apply(target, frames);
                apply_at = None;
            }
            if self.remaining > 0 {
                self.cur += self.step;
                self.remaining -= 1;
                if self.remaining == 0 {
                    self.cur = self.target;
                }
            }
            self.lim = if i >= limit || i < open { (self.lim - LIMIT_STEP).max(0.0) } else { (self.lim + LIMIT_STEP).min(1.0) };
            for s in frame {
                *s = (*s as f64 * self.cur * self.lim) as f32;
            }
        }
    }
}

/// Master-Limiter/-Kompressor (gleiche Kompressor-Mathematik wie pro Kanal).
pub struct MasterStage {
    comp: Compressor,
    params: CompParams,
}

impl MasterStage {
    pub fn new() -> Self {
        MasterStage {
            comp: Compressor::new(),
            params: CompParams::default(),
        }
    }
    pub fn set(&mut self, p: CompParams) {
        if p != self.params {
            self.comp.set(p);
            self.params = p;
        }
    }
    pub fn process(&mut self, buf: &mut [f32], gr_out: &AtomicF32) {
        let frames = buf.len() / CH;
        let mut min_gr = 0f64;
        for n in 0..frames {
            let g = self.comp.frame(buf[n * CH] as f64, buf[n * CH + 1] as f64);
            min_gr = min_gr.min(self.comp.gr_db);
            buf[n * CH] = (buf[n * CH] as f64 * g) as f32;
            buf[n * CH + 1] = (buf[n * CH + 1] as f64 * g) as f32;
        }
        settle([&mut self.comp.sq, &mut self.comp.gr_db]);
        gr_out.set(min_gr as f32);
    }
}

#[cfg(test)]
mod pan_tests {
    use super::*;

    #[test]
    fn default_pan_matches_plain_stereo_upmix() {
        let m = pan_matrix(6, &PanParams::default());
        assert_eq!(m[0], vec![1.0, 0.0]);
        assert_eq!(m[1], vec![0.0, 1.0]);
        for row in &m[2..] {
            assert!(row.iter().all(|v| v.abs() < 1e-12), "{row:?}");
        }
    }

    #[test]
    fn rear_position_moves_signal_to_rear_with_constant_power() {
        let m = pan_matrix(
            6,
            &PanParams {
                y: -1.0,
                ..PanParams::default()
            },
        );
        assert!(
            m[0][0].abs() < 1e-9 && (m[4][0] - 1.0).abs() < 1e-9 && (m[5][1] - 1.0).abs() < 1e-9
        );
        let mid = pan_matrix(
            6,
            &PanParams {
                y: 0.0,
                ..PanParams::default()
            },
        );
        let power = mid[0][0].powi(2) + mid[4][0].powi(2);
        assert!((power - 1.0).abs() < 1e-9, "front²+rear² = {power}");
    }

    #[test]
    fn center_and_lfe_and_seven_one_layout() {
        let m = pan_matrix(
            8,
            &PanParams {
                center: 1.0,
                lfe_db: 0.0,
                y: 0.0,
                x: 0.0,
            },
        );
        assert_eq!(m.len(), 8);
        assert!(
            m[0][0].abs() < 1e-9,
            "mit center=1 kein Direktanteil auf FL"
        );
        assert!(m[2][0] > 0.4 && (m[2][0] - m[2][1]).abs() < 1e-9);
        assert!((m[3][0] - 0.5).abs() < 1e-9, "LFE 0 dB = halbe Summe");
        let rear_power: f64 = [4, 6].iter().map(|&r| m[r][0].powi(2)).sum();
        assert!(
            (rear_power - 0.5).abs() < 1e-9,
            "Rear+Side teilen sich den Rear-Anteil: {rear_power}"
        );
    }

    #[test]
    fn balance_attenuates_the_far_channel_only() {
        let m = pan_matrix(
            6,
            &PanParams {
                x: 1.0,
                ..PanParams::default()
            },
        );
        assert!(m[0][0].abs() < 1e-9 && (m[1][1] - 1.0).abs() < 1e-9);
    }

    #[test]
    fn gst_string_has_double_cells() {
        assert_eq!(
            matrix_to_gst_string(&[vec![1.0, 0.0], vec![0.0, 1.0]]),
            "<<(double)1.000000,(double)0.000000>,<(double)0.000000,(double)1.000000>>"
        );
    }
}

#[cfg(test)]
mod opened_tests {
    use super::*;

    #[test]
    fn opened_ignores_afv_but_not_mute_and_fader() {
        let sh = ChannelShared::new();
        assert!(sh.is_opened());
        sh.set_afv(false, 0);
        assert!(sh.is_opened(), "ein geschlossenes AFV-Tor schließt das Mikrofon nicht");
        sh.fader_db.set(FADER_CLOSED_DB as f32);
        assert!(!sh.is_opened());
        sh.fader_db.set(0.0);
        sh.group_db.set(-60.0);
        assert!(!sh.is_opened());
        sh.group_db.set(0.0);
        sh.muted.store(true, Ordering::Relaxed);
        assert!(!sh.is_opened());
    }
}

#[cfg(test)]
mod afv_tests {
    use super::*;

    #[test]
    fn afv_ramp_is_sample_exact_and_linear() {
        let sh = ChannelShared::new();
        let mut g = AfvGate::new(2);
        let mut buf = vec![1.0f32; 2 * 100];
        g.process(&mut buf, &sh);
        assert!(buf.iter().all(|s| *s == 1.0));
        sh.set_afv(false, 200);
        let mut a = vec![1.0f32; 2 * 100];
        g.process(&mut a, &sh);
        assert!((a[0] - 0.995).abs() < 1e-6, "erster Frame");
        assert!((a[2 * 99] - 0.5).abs() < 1e-6, "Frame 100 = halb");
        let mut b = vec![1.0f32; 2 * 150];
        g.process(&mut b, &sh);
        assert!(b[2 * 99].abs() < 1e-6, "Frame 200 = zu");
        assert!(
            b[2 * 120].abs() < 1e-9 && b[2 * 149 + 1].abs() < 1e-9,
            "danach still"
        );
        sh.set_afv(true, 0);
        let mut c = vec![1.0f32; 2 * 10];
        g.process(&mut c, &sh);
        assert!(c.iter().all(|s| *s == 1.0));
    }

    #[test]
    fn afv_scheduled_cut_lands_on_exact_sample() {
        let sh = ChannelShared::new();
        let mut g = AfvGate::new(2);
        // Buffer beginnt bei TAI 1_000_000 ns; Zeitpunkt = Sample 240 (5 ms später).
        sh.set_afv_at(false, 0, 1_000_000 + 5_000_000);
        let mut a = vec![1.0f32; 2 * 480];
        g.process_at(&mut a, &sh, &|| Some(1_000_000));
        assert_eq!(a[2 * 239], 1.0);
        assert_eq!(a[2 * 240], 0.0);
        assert_eq!(a[2 * 479 + 1], 0.0);
    }

    #[test]
    fn limit_mutes_from_its_origin_and_can_be_moved() {
        let sh = ChannelShared::new();
        let mut g = AfvGate::new(2);
        let mut run = |sh: &ChannelShared, t0: u64| {
            let mut a = vec![1.0f32; 2 * 480];
            g.process_at(&mut a, sh, &|| Some(t0));
            a
        };
        sh.limit_at.store(5_000_000, Ordering::Relaxed);
        let a = run(&sh, 0);
        assert_eq!((a[2 * 239], a[2 * 290], a[2 * 479]), (1.0, 0.0, 0.0));
        assert!(run(&sh, 10_000_000).iter().all(|s| *s == 0.0), "bleibt stumm");
        // Verlängert: wieder hörbar, bis zur neuen Grenze.
        sh.limit_at.store(1_000_000_000, Ordering::Relaxed);
        assert_eq!(run(&sh, 20_000_000)[2 * 479], 1.0);
        sh.limit_at.store(0, Ordering::Relaxed);
        assert!(run(&sh, 2_000_000_000).iter().all(|s| *s == 1.0));
        // Fenster: erst ab `open_from` hörbar.
        sh.open_from.store(2_015_000_000, Ordering::Relaxed);
        let a = run(&sh, 2_010_000_000);
        assert_eq!((a[2 * 235], a[2 * 239], a[2 * 300]), (0.0, 0.0, 1.0));
        // Neu aufgebauter Zweig: beginnt geschlossen, nicht erst nach einer Rampe.
        let mut fresh = AfvGate::resume(2, &sh);
        let mut a = vec![1.0f32; 2 * 480];
        fresh.process_at(&mut a, &sh, &|| Some(2_000_000_000));
        assert!(a.iter().all(|s| *s == 0.0));
    }

    #[test]
    fn rebuilt_branch_keeps_the_gate_state() {
        let one = |g: &mut AfvGate, sh: &ChannelShared, t0: u64| {
            let mut a = vec![1.0f32; 2 * 480];
            g.process_at(&mut a, sh, &|| Some(t0));
            (a[0], a[2 * 479])
        };
        let sh = ChannelShared::new();
        assert_eq!(one(&mut AfvGate::resume(2, &sh), &sh, 1), (1.0, 1.0));
        sh.set_afv(false, 24_000);
        assert_eq!(one(&mut AfvGate::resume(2, &sh), &sh, 1), (0.0, 0.0), "geschlossen, ohne neue Rampe");
        // Öffnen ist für später geplant: bis dahin zu.
        sh.set_afv_at(true, 0, 1_000_000_000);
        let mut g = AfvGate::resume(2, &sh);
        assert_eq!(one(&mut g, &sh, 500_000_000), (0.0, 0.0));
        assert_eq!(one(&mut g, &sh, 1_000_000_000), (1.0, 1.0));
    }

    #[test]
    fn afv_scheduled_in_later_buffer_waits_then_applies() {
        let sh = ChannelShared::new();
        let mut g = AfvGate::new(2);
        sh.set_afv_at(false, 0, 30_000_000);
        let mut a = vec![1.0f32; 2 * 480];
        g.process_at(&mut a, &sh, &|| Some(0)); // 0..10 ms
        assert!(a.iter().all(|s| *s == 1.0));
        let mut b = vec![1.0f32; 2 * 480];
        g.process_at(&mut b, &sh, &|| Some(30_000_000)); // genau am Zeitpunkt
        assert!(b.iter().all(|s| *s == 0.0));
    }
}

#[cfg(test)]
#[allow(clippy::field_reassign_with_default)]
mod tests {
    use super::*;

    fn sine(freq: f64, amp: f64, frames: usize, offset: usize) -> Vec<f32> {
        (0..frames)
            .flat_map(|n| {
                let v = (amp * (2.0 * PI * freq * (n + offset) as f64 / FS).sin()) as f32;
                [v, v]
            })
            .collect()
    }

    fn rms_db(buf: &[f32]) -> f64 {
        let s: f64 = buf.iter().map(|x| (*x as f64).powi(2)).sum::<f64>() / buf.len() as f64;
        lin_to_db(s.sqrt())
    }

    /// Lässt `stage` ~1 s Signal verarbeiten und liefert den RMS-Pegel des letzten Buffers.
    fn run(stage: &mut ProcStage, freq: f64, amp: f64) -> f64 {
        let meters = Meters::new();
        let mut last = vec![];
        for i in 0..100 {
            let mut b = sine(freq, amp, 480, i * 480);
            stage.process(&mut b, &meters);
            last = b;
        }
        rms_db(&last)
    }

    #[test]
    fn phase_invert_flips_polarity_exactly() {
        let mut p = ProcParams::default();
        p.phase_invert = true;
        let mut s = ProcStage::new();
        s.set_params(p);
        let input = sine(440.0, 0.5, 480, 0);
        let mut b = input.clone();
        s.process(&mut b, &Meters::new());
        for (a, b) in input.iter().zip(&b) {
            assert!((a + b).abs() < 1e-6);
        }
    }

    #[test]
    fn input_gain_adds_exactly_and_zero_is_bit_identical() {
        let input = sine(1000.0, 0.25, 480, 0);
        let mut s = ProcStage::new();
        let mut b = input.clone();
        s.process(&mut b, &Meters::new());
        assert_eq!(b, input, "0 dB ändert kein Bit");
        let p = ProcParams { input_gain_db: 6.0, ..ProcParams::default() };
        s.set_params(p);
        for i in 0..10 {
            b = sine(1000.0, 0.25, 480, i * 480);
            s.process(&mut b, &Meters::new());
        }
        let diff = rms_db(&b) - rms_db(&sine(1000.0, 0.25, 480, 9 * 480));
        assert!((diff - 6.0).abs() < 0.005, "{diff}");
    }

    #[test]
    fn neutral_stage_is_transparent() {
        let mut s = ProcStage::new();
        let input = sine(1000.0, 0.5, 480, 0);
        let mut b = input.clone();
        s.process(&mut b, &Meters::new());
        for (a, b) in input.iter().zip(&b) {
            assert!((a - b).abs() < 1e-6);
        }
    }

    #[test]
    fn eq_peak_boosts_at_center_frequency() {
        let mut s = ProcStage::new();
        let mut p = ProcParams::default();
        p.eq.bands[1].gain_db = 9.0;
        s.set_params(p);
        let flat = rms_db(&sine(1000.0, 0.1, 480, 0));
        let boosted = run(&mut s, 1000.0, 0.1);
        assert!(
            (boosted - flat - 9.0).abs() < 0.6,
            "boost {}",
            boosted - flat
        );
    }

    #[test]
    fn eq_shelves_act_on_their_side() {
        let mut p = ProcParams::default();
        p.eq.bands[0].gain_db = -12.0;
        p.eq.bands[3].gain_db = 6.0;
        let mut s = ProcStage::new();
        s.set_params(p);
        let low = run(&mut s, 30.0, 0.1) - rms_db(&sine(30.0, 0.1, 480, 0));
        let mut s = ProcStage::new();
        s.set_params(p);
        let high = run(&mut s, 15000.0, 0.1) - rms_db(&sine(15000.0, 0.1, 480, 0));
        assert!(low < -9.0, "low {low}");
        assert!(high > 4.0, "high {high}");
    }

    #[test]
    fn eq_highpass_attenuates_below_cutoff_and_bypass_disables() {
        let mut p = ProcParams::default();
        p.eq.hp_enabled = true;
        p.eq.hp_freq = 200.0;
        let mut s = ProcStage::new();
        s.set_params(p);
        let atten = run(&mut s, 50.0, 0.1) - rms_db(&sine(50.0, 0.1, 480, 0));
        assert!(atten < -20.0, "{atten}");
        p.eq.bypass = true;
        let mut s = ProcStage::new();
        s.set_params(p);
        let through = run(&mut s, 50.0, 0.1) - rms_db(&sine(50.0, 0.1, 480, 0));
        assert!(through.abs() < 0.1);
    }

    #[test]
    fn compressor_reduces_by_ratio_and_reports_gr() {
        let mut p = ProcParams::default();
        p.comp = CompParams {
            enabled: true,
            threshold_db: -20.0,
            ratio: 4.0,
            attack_ms: 1.0,
            release_ms: 50.0,
            knee_db: 0.0,
            makeup_db: 0.0,
            rms: true,
        };
        let mut s = ProcStage::new();
        s.set_params(p);
        let meters = Meters::new();
        let amp = db_to_lin(-6.0 + 3.0103); // RMS −6 dBFS (Sinus: Amp = RMS·√2)
        let mut last = vec![];
        for i in 0..200 {
            let mut b = sine(1000.0, amp, 480, i * 480);
            s.process(&mut b, &meters);
            last = b;
        }
        // Eingang −6 dB RMS, 14 dB über Threshold → bei 4:1 bleiben 3.5 dB → −16.5 dB.
        let out = rms_db(&last);
        assert!((out - (-16.5)).abs() < 1.0, "out {out}");
        assert!(
            meters.comp_gr_db.get() < -9.0,
            "gr {}",
            meters.comp_gr_db.get()
        );
    }

    #[test]
    fn compressor_makeup_and_bypass() {
        let mut p = ProcParams::default();
        p.comp.enabled = true;
        p.comp.threshold_db = 0.0; // nichts über Threshold
        p.comp.makeup_db = 6.0;
        let mut s = ProcStage::new();
        s.set_params(p);
        let up = run(&mut s, 1000.0, 0.05) - rms_db(&sine(1000.0, 0.05, 480, 0));
        assert!((up - 6.0).abs() < 0.3, "{up}");
        p.comp.enabled = false;
        let mut s = ProcStage::new();
        s.set_params(p);
        let off = run(&mut s, 1000.0, 0.05) - rms_db(&sine(1000.0, 0.05, 480, 0));
        assert!(off.abs() < 0.1);
    }

    #[test]
    fn compressor_soft_knee_is_between_hard_and_none() {
        let mut c = Compressor::new();
        let mut p = CompParams::default();
        p.threshold_db = -20.0;
        p.ratio = 4.0;
        p.knee_db = 10.0;
        c.set(p);
        let at_thr = c.static_gain_db(-20.0);
        assert!(at_thr < 0.0 && at_thr > -1.0, "{at_thr}");
        assert_eq!(c.static_gain_db(-40.0), 0.0);
        p.knee_db = 0.0;
        c.set(p);
        assert!((c.static_gain_db(0.0) - (-15.0)).abs() < 1e-9);
    }

    #[test]
    fn gate_closes_below_threshold_with_range_and_opens_again() {
        let mut p = ProcParams::default();
        p.gate = GateParams {
            enabled: true,
            threshold_db: -40.0,
            range_db: -30.0,
            ratio: 100.0,
            attack_ms: 1.0,
            hold_ms: 10.0,
            release_ms: 20.0,
            hysteresis_db: 3.0,
        };
        let mut s = ProcStage::new();
        s.set_params(p);
        let quiet = run(&mut s, 1000.0, db_to_lin(-60.0));
        let quiet_in = -60.0 - 3.0103;
        assert!((quiet - (quiet_in - 30.0)).abs() < 2.0, "quiet {quiet}");
        let loud = run(&mut s, 1000.0, 0.3);
        assert!(
            (loud - rms_db(&sine(1000.0, 0.3, 480, 0))).abs() < 0.5,
            "loud {loud}"
        );
    }

    #[test]
    fn expander_is_gentler_than_gate() {
        let mut gp = ProcParams::default();
        gp.gate = GateParams {
            enabled: true,
            threshold_db: -40.0,
            range_db: -40.0,
            ratio: 100.0,
            ..GateParams::default()
        };
        let mut ep = gp;
        ep.gate.ratio = 1.5;
        let amp = db_to_lin(-50.0);
        let mut a = ProcStage::new();
        a.set_params(gp);
        let mut b = ProcStage::new();
        b.set_params(ep);
        assert!(run(&mut b, 1000.0, amp) > run(&mut a, 1000.0, amp) + 5.0);
    }

    #[test]
    fn delay_shifts_signal_by_exact_samples() {
        let mut p = ProcParams::default();
        p.delay_enabled = true;
        p.delay_ms = 10.0; // 480 Samples
        let mut s = ProcStage::new();
        s.set_params(p);
        let meters = Meters::new();
        let mut out_all = vec![];
        let mut in_all = vec![];
        for i in 0..20 {
            let mut b = sine(440.0, 0.5, 480, i * 480);
            in_all.extend_from_slice(&b);
            s.process(&mut b, &meters);
            out_all.extend_from_slice(&b);
        }
        // Nach Abschluss der Überblendung (480 Frames) entspricht out[n] = in[n−480].
        let n0 = 5000;
        for n in n0..n0 + 100 {
            assert!((out_all[n * CH] - in_all[(n - 480) * CH]).abs() < 1e-4);
        }
    }

    #[test]
    fn delay_disabled_is_bit_transparent() {
        let mut p = ProcParams::default();
        p.delay_ms = 100.0;
        p.delay_enabled = false;
        let mut s = ProcStage::new();
        s.set_params(p);
        let input = sine(440.0, 0.5, 480, 0);
        let mut b = input.clone();
        s.process(&mut b, &Meters::new());
        assert_eq!(input, b);
    }

    #[test]
    fn pan_center_left_right_and_continuous() {
        assert_eq!(pan_gains(0.0), (1.0, 1.0));
        let (l, r) = pan_gains(-1.0);
        assert_eq!(l, 1.0);
        assert!(r < 1e-9);
        let (l, r) = pan_gains(1.0);
        assert!(l < 1e-9 && r == 1.0);
        let (l, _) = pan_gains(0.5);
        assert!(l > 0.0 && l < 1.0);
        let mut p = ProcParams::default();
        p.pan = 1.0;
        let mut s = ProcStage::new();
        s.set_params(p);
        let meters = Meters::new();
        let mut last = vec![];
        for i in 0..10 {
            let mut b = sine(440.0, 0.5, 480, i * 480);
            s.process(&mut b, &meters);
            last = b;
        }
        let left: Vec<f32> = last.iter().step_by(2).cloned().collect();
        assert!(left.iter().all(|x| x.abs() < 1e-3));
    }

    #[test]
    fn fader_stage_ramps_without_jump() {
        let mut f = FaderStage::new();
        let mut b = vec![1.0f32; 960];
        f.process(&mut b, 0.0);
        assert!(b[0] > 0.99);
        assert!(b[b.len() - 2].abs() < 0.01);
        // monoton fallend
        for w in b.chunks(2).collect::<Vec<_>>().windows(2) {
            assert!(w[1][0] <= w[0][0] + 1e-6);
        }
        let mut b2 = vec![1.0f32; 960];
        f.process(&mut b2, 0.0);
        assert!(b2.iter().all(|x| x.abs() < 1e-6));
    }

    #[test]
    fn total_gain_adds_parts_while_engine_lives_and_falls_back_to_fader_when_it_dies() {
        let sh = ChannelShared::new();
        sh.fader_db.set(-6.0);
        sh.auto_db.set(-10.0);
        sh.duck_db.set(-4.0);
        // Engine nie gestartet / ausgefallen → nur manueller Fader.
        assert!((lin_to_db(sh.total_gain()) - -6.0).abs() < 1e-4);
        sh.engine_beat_ms.store(now_ms(), Ordering::Relaxed);
        assert!((lin_to_db(sh.total_gain()) - -20.0).abs() < 1e-3);
        // Gruppe additiv, Mute dominiert.
        sh.group_db.set(-3.0);
        assert!((lin_to_db(sh.total_gain()) - -23.0).abs() < 1e-3);
        sh.group_muted.store(true, Ordering::Relaxed);
        assert_eq!(sh.total_gain(), 0.0);
        sh.group_muted.store(false, Ordering::Relaxed);
        sh.muted.store(true, Ordering::Relaxed);
        assert_eq!(sh.total_gain(), 0.0);
        // Geschlossener Fader (neuer Kanal): still, auch wenn AutoMix/Gruppe anheben würden.
        sh.muted.store(false, Ordering::Relaxed);
        sh.fader_db.set(FADER_CLOSED_DB as f32);
        sh.group_db.set(12.0);
        assert_eq!(sh.total_gain(), 0.0);
    }

    #[test]
    fn main_route_silences_program_but_not_post_sends() {
        let sh = ChannelShared::new();
        assert!((sh.main_gain() - 1.0).abs() < 1e-9);
        sh.main_route.store(false, Ordering::Relaxed);
        assert_eq!(sh.main_gain(), 0.0, "nicht auf Programm geroutet");
        let send = SendShared::new();
        send.enabled.store(true, Ordering::Relaxed);
        assert!(
            (send.target_gain(&sh) - 1.0).abs() < 1e-9,
            "Post-Aux folgt weiter dem Fader"
        );
        sh.muted.store(true, Ordering::Relaxed);
        assert_eq!(sh.effective_db(), -120.0);
    }

    #[test]
    fn send_pre_ignores_fader_and_mute_post_follows_them() {
        let ch = ChannelShared::new();
        let pre = SendShared::new();
        pre.enabled.store(true, Ordering::Relaxed);
        pre.post.store(false, Ordering::Relaxed);
        pre.level_db.set(-6.0);
        let post = SendShared::new();
        post.enabled.store(true, Ordering::Relaxed);
        post.post.store(true, Ordering::Relaxed);
        post.level_db.set(-6.0);

        let want = db_to_lin(-6.0);
        ch.fader_db.set(-20.0);
        assert!(
            (pre.target_gain(&ch) - want).abs() < 1e-9,
            "Pre unabhängig vom Fader"
        );
        assert!(
            (post.target_gain(&ch) - want * db_to_lin(-20.0)).abs() < 1e-9,
            "Post folgt dem Fader"
        );
        ch.muted.store(true, Ordering::Relaxed);
        assert!(
            (pre.target_gain(&ch) - want).abs() < 1e-9,
            "Pre hört auch bei Mute"
        );
        assert_eq!(post.target_gain(&ch), 0.0, "Post stumm bei Mute");
        pre.enabled.store(false, Ordering::Relaxed);
        assert_eq!(pre.target_gain(&ch), 0.0);
        // Post folgt auch AutoMix/Ducking, solange die Engine lebt.
        ch.muted.store(false, Ordering::Relaxed);
        ch.fader_db.set(0.0);
        ch.auto_db.set(-10.0);
        ch.engine_beat_ms.store(now_ms(), Ordering::Relaxed);
        assert!((post.target_gain(&ch) - want * db_to_lin(-10.0)).abs() < 1e-9);
    }

    #[test]
    fn stille_und_ungueltige_werte_hinterlassen_keine_reste() {
        let mut p = ProcParams::default();
        p.eq.hp_enabled = true;
        p.eq.bands.iter_mut().for_each(|b| b.gain_db = 3.0);
        p.comp.enabled = true;
        p.gate.enabled = true;
        let (mut s, m) = (ProcStage::new(), Meters::new());
        s.set_params(p);
        let tone = || -> Vec<f32> { (0..960).map(|i| ((i / 2) as f32 * 0.13).sin() * 0.3).collect() };
        let run = |s: &mut ProcStage, mut b: Vec<f32>| {
            s.process(&mut b, &m);
            b
        };
        (0..20).for_each(|_| drop(run(&mut s, tone())));
        // 10 s digitale Stille: alle Zustände exakt 0, keine Denormalzahlen
        (0..1000).for_each(|_| drop(run(&mut s, vec![0.0; 960])));
        let states = |s: &ProcStage| -> Vec<f64> {
            let filters = s.eq.bands.iter().chain([&s.eq.hp, &s.det.speech_hp, &s.det.speech_lp]);
            filters.flat_map(|b| b.z1.into_iter().chain(b.z2)).chain([s.det.sq_fast, s.det.sq_short, s.det.sq_speech, s.gate.env, s.comp.sq]).collect()
        };
        assert!(states(&s).iter().all(|v| *v == 0.0 || v.is_normal()), "{:?}", states(&s));

        // NaN und Unendlich im Eingang: der Block bleibt endlich, danach läuft der Ton wieder.
        let mut bad = tone();
        (bad[10], bad[401], bad[700]) = (f32::NAN, f32::INFINITY, f32::NEG_INFINITY);
        assert!(run(&mut s, bad).iter().all(|v| v.is_finite()));
        let out = (0..50).map(|_| run(&mut s, tone())).last().unwrap();
        assert!(out.iter().all(|v| v.is_finite()) && out.iter().any(|v| v.abs() > 0.05));
    }

    #[test]
    fn detector_reports_levels_and_freshness() {
        let mut s = ProcStage::new();
        let meters = Meters::new();
        for i in 0..50 {
            let mut b = sine(1000.0, 0.5, 480, i * 480);
            s.process(&mut b, &meters);
        }
        assert!((meters.rms_db.get() as f64 - (-9.0)).abs() < 0.5);
        assert!(meters.peak_db.get() > -7.0);
        assert!(meters.speech_db.get() > -20.0);
        assert!(now_ms() - meters.updated_ms.load(Ordering::Relaxed) < 1000);
    }
}
