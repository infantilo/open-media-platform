//! Durchgehende Zeitbasis im MXL-Verbund (docs/decisions.md Nachtrag 271,
//! Nutzer-Direktive 2026-09-22: "durchgehende, konsistente Zeitbasis im
//! gesamten DMF/MXL-Verbund ist oberste Prämisse").
//!
//! Modell wie bei ST 2110/NMOS: **Medienzeit = Grain-Index auf TAI**, von
//! Ende zu Ende.
//!   - Schreiben: der Index eines Bildes/Samples kommt aus seinem PTS
//!     (über die Pipeline-Uhr nach TAI umgerechnet), nicht aus dem
//!     Moment, in dem der Schreib-Thread es zufällig abholt.
//!   - Lesen: der PTS eines Grains kommt aus seinem Index (TAI → Pipeline-
//!     Laufzeit) plus einer kleinen, adaptiven Latenz — nicht aus dem
//!     Ankunftsmoment (`do-timestamp`).
//!
//! Alle Umrechnungen sind UHR-UNABHÄNGIG: sie arbeiten mit dem aktuell
//! gemessenen Abstand zwischen Pipeline-Uhr und TAI (`MxlContext::now_ns`,
//! dieselbe `CLOCK_TAI`, die libmxl für Indizes nutzt). Eine Pipeline mit
//! Monotonic-Systemuhr, TAI-Systemuhr oder (ST 2110/AES67-Gateways)
//! `PtpClock` rechnet damit identisch — PTP ersetzt später nur die Quelle
//! der TAI-Zeit, nicht diese Logik.
//!
//! Reine Funktionen/Strukturen ohne GStreamer/MXL-Abhängigkeit, damit sie
//! per Unit-Test prüfbar sind.

/// Aktuelle TAI-Zeit in Nanosekunden (`CLOCK_TAI`, dieselbe Uhr wie
/// `MxlContext::now_ns`/libmxl) — ohne MXL-Kontext nutzbar, z. B. für
/// geplante Schaltzeitpunkte (`takeAt`, Kap. 31.4).
pub fn tai_now_ns() -> u64 {
    let mut ts = libc::timespec { tv_sec: 0, tv_nsec: 0 };
    // SAFETY: `ts` ist ein gültiger, beschreibbarer timespec.
    let rc = unsafe { libc::clock_gettime(libc::CLOCK_TAI, &mut ts) };
    if rc != 0 {
        return 0;
    }
    ts.tv_sec as u64 * 1_000_000_000 + ts.tv_nsec as u64
}

/// Wartet (blockierend) bis `tai_ns - lead_ns` erreicht ist; liegt der
/// Zeitpunkt schon in der Vergangenheit, kehrt es sofort zurück.
pub fn sleep_until_tai(tai_ns: u64, lead_ns: u64) {
    let target = tai_ns.saturating_sub(lead_ns);
    loop {
        let now = tai_now_ns();
        if now >= target {
            return;
        }
        let remaining = target - now;
        // Grob schlafen, die letzten ~1,5 ms aktiv warten (Frame-Genauigkeit).
        if remaining > 2_000_000 {
            std::thread::sleep(std::time::Duration::from_nanos(remaining - 1_500_000));
        } else {
            std::hint::spin_loop();
        }
    }
}

/// Pipeline-Laufzeit eines Puffers → TAI-Nanosekunden.
///
/// `base_time`/`clock_now` stammen von der Pipeline-Uhr (beliebiger Typ),
/// `tai_now` ist die zur selben Zeit gelesene TAI-Zeit. Der Puffer lag bei
/// Uhrzeit `base_time + running`; relativ zu "jetzt" ist das
/// `clock_now - (base_time + running)` her — dieselbe Spanne vor `tai_now`.
pub fn running_to_tai(running: u64, base_time: u64, clock_now: u64, tai_now: u64) -> Option<u64> {
    let v = tai_now as i128 - (clock_now as i128 - (base_time as i128 + running as i128));
    (v >= 0).then_some(v as u64)
}

/// TAI-Nanosekunden → Pipeline-Laufzeit (Umkehrung von
/// [`running_to_tai`]), plus `latency`. `None`, wenn das Ergebnis vor dem
/// Pipeline-Start läge.
/// Größter noch plausibler Vorlauf eines berechneten PTS vor der aktuellen
/// Pipeline-Laufzeit: Latenz ist auf 1 s begrenzt (`LatencyTracker`), also
/// ist alles darüber ein Rechenfehler, kein Zeitstempel.
pub const MAX_PTS_AHEAD_NS: u64 = 10_000_000_000;

/// Freeze-Ursache 2026-09-29: startet ein Reader-Thread, während die
/// Pipeline gerade auf PLAYING geht, ist `clock()` schon gesetzt, aber
/// `base_time()` noch 0 (ein gültiger `ClockTime`, kein `None`) — der PTS
/// wird dann als Systemlaufzeit (Stunden!) berechnet. Jeder folgende, echte
/// PTS liegt darunter und wurde von der Monotonie-Prüfung dauerhaft
/// verworfen: der Eingang lieferte nie wieder ein Bild.
/// `true` = PTS liegt in einem sinnvollen Bereich um die aktuelle Laufzeit.
pub fn pts_plausible(pts: u64, running_now: u64) -> bool {
    pts <= running_now.saturating_add(MAX_PTS_AHEAD_NS)
}

pub fn tai_to_running(tai: u64, base_time: u64, clock_now: u64, tai_now: u64, latency: u64) -> Option<u64> {
    let v = tai as i128 - tai_now as i128 + clock_now as i128 - base_time as i128 + latency as i128;
    (v >= 0).then_some(v as u64)
}

/// Plausibilitätsgrenze für PTS-abgeleitete Schreib-Indizes relativ zum
/// aktuellen Wallclock-Index: ein Puffer, dessen PTS mehr als
/// `max_ahead` Grains in der Zukunft oder mehr als `max_behind` Grains in
/// der Vergangenheit liegt, hat keinen verwertbaren Echtzeit-PTS (z. B.
/// eine nicht live getaktete Quelle, deren PTS bei 0 beginnt) — dann
/// bleibt es beim bisherigen Wallclock-Index.
pub fn plausible_index(candidate: u64, now_index: u64, max_ahead: u64, max_behind: u64) -> bool {
    candidate <= now_index + max_ahead && candidate + max_behind >= now_index
}

/// Kontinuitäts-Einrasten: liegt die TAI-Zeit eines Puffers weniger als
/// `half_window` von der erwarteten Fortsetzung (`expected_tai`, TAI des
/// Index `letzter + step`) entfernt, gilt er als lückenlose Fortsetzung.
/// Grund: PTS→TAI→Index hat µs-Rauschen (zwei Uhren werden nacheinander
/// gelesen); landet ein Bild genau auf einer Grain-/Sample-Grenze, kippt
/// der ganzzahlige Index sonst sporadisch um 1 — bei Video ein
/// übersprungenes Grain, bei Audio eine Ein-Sample-Lücke (Knacken).
/// Echte Sprünge (Aussetzer der Quelle) sind größer und bleiben erhalten.
pub fn continues(tai: u64, expected_tai: u64, half_window: u64) -> bool {
    tai.abs_diff(expected_tai) < half_window
}

/// Adaptive Leselatenz (Jitterbuffer-Prinzip) in ganzen Grain-Perioden.
///
/// Ein Leser rendert Grain `i` zur Zeit TAI(i) + L. Kommt ein Grain erst
/// später an (Verzug = Ankunft − TAI(i)), wäre es zu spät. `observe`
/// meldet, ob L vergrößert (sofort, um so viele Perioden wie nötig) oder
/// verkleinert (langsam, eine Periode, erst nach `shrink_after`
/// Beobachtungen mit reichlich Reserve) werden soll. Einzelne sehr
/// späte Ausreißer (echte Aussetzer der Quelle) sollen L NICHT dauerhaft
/// aufblähen: vergrößert wird erst, wenn `grow_hits` der letzten
/// `window` Grains zu spät kamen — ein einzelner Aussetzer zeigt sich als
/// kurzes Standbild, danach läuft das Bild wieder pünktlich weiter.
#[derive(Debug, Clone)]
pub struct LatencyTracker {
    period_ns: u64,
    pub latency_periods: u64,
    min_periods: u64,
    max_periods: u64,
    window: std::collections::VecDeque<i64>,
    window_len: usize,
    grow_hits: usize,
    shrink_after: u32,
    comfortable_streak: u32,
    /// Verspätung über L hinaus, die der Abnehmer noch auffängt (s. [`Tolerance`]).
    slack_ns: u64,
    /// Zuletzt tatsächlich angewandte Latenz (mit gemeinsamer Latenz: das Maximum aller Leser).
    pub effective_ns: u64,
    /// Verkleinern ohne Schonfrist: der Eingang wird gerade nicht gezeigt, ein ausgelassenes Bild sieht niemand (Kap. 127).
    pub unseen: bool,
    steady: bool,
    /// Feste Latenz (gemeinsames D, Kap. 129): weder wachsen noch sinken, Verspätung nur melden.
    fixed: bool,
}

/// Anfangsreserve eines Lesers mit fester Latenz: ein Bild bei 25/s.
pub const STEADY_RESERVE_NS: u64 = 40_000_000;

/// Vorgaben eines Abnehmers, der verspätete Blöcke selbst eine Weile abwartet (Tonmischer). Jede Änderung der Leselatenz ist
/// bei Ton ein hörbarer Sprung im Zeitstempel; mit Toleranz bleibt sie aus, solange der Abnehmer den Block noch rechtzeitig
/// bekommt. Die Mindestlatenz sorgt zugleich dafür, dass alle Quellen im selben Rechner gleich spät liegen — sonst wären
/// Kanäle desselben Ereignisses um ganze Blöcke gegeneinander versetzt (Kammfilter).
#[derive(Debug, Clone, Copy, Default)]
pub struct Tolerance {
    pub min_latency_ns: u64,
    pub slack_ns: u64,
}

/// Mindestdauer ununterbrochen reichlicher Reserve, bevor die Latenz um
/// eine Periode sinkt.
const SHRINK_AFTER_NS: u64 = 30_000_000_000;

/// Wie [`SHRINK_AFTER_NS`], für einen gerade nicht gezeigten Eingang (Beobachtungen in Folge).
const UNSEEN_SHRINK_AFTER: u32 = 12;

#[derive(Debug, PartialEq, Eq)]
pub enum LatencyChange {
    None,
    /// L um n Perioden vergrößert (nächster PTS springt vor → Downstream
    /// wiederholt das letzte Bild, kein Rückwärts-PTS).
    Grow(u64),
    /// L um eine Periode verkleinert — der Aufrufer muss GENAU EIN Grain
    /// überspringen, damit der PTS monoton bleibt.
    Shrink,
}

impl LatencyTracker {
    pub fn new(period_ns: u64, initial_periods: u64, min_periods: u64, max_periods: u64) -> Self {
        LatencyTracker {
            period_ns,
            latency_periods: initial_periods.clamp(min_periods, max_periods),
            min_periods,
            max_periods,
            window: std::collections::VecDeque::new(),
            window_len: 25,
            grow_hits: 3,
            // Zeit-, nicht zählbasiert (Audio-Harness, Nachtrag 271): 250
            // Beobachtungen waren bei Video 10 s, bei 10-ms-Audioblöcken nur
            // 2,5 s — jedes Verkleinern verwirft einen Block, bei Audio ein
            // hörbares Knacken alle 2,5 s. Jetzt frühestens alle 30 s.
            shrink_after: (SHRINK_AFTER_NS / period_ns.max(1)).max(1) as u32,
            comfortable_streak: 0,
            slack_ns: 0,
            effective_ns: 0,
            unseen: false,
            steady: false,
            fixed: false,
        }
    }

    pub fn with_slack(mut self, slack_ns: u64) -> Self {
        self.slack_ns = slack_ns;
        self
    }

    /// Feste Latenz (Kap. 129): die Vorgabe aus [`Self::set_min_ns`] ist dann der genaue Wert. Er wächst nicht, wenn ein
    /// Eingang zu spät kommt; das zeigt nur [`Self::needed_ns`].
    pub fn set_fixed(&mut self, fixed: bool) {
        if fixed && !self.fixed {
            self.latency_periods = self.min_periods;
            self.comfortable_streak = 0;
        }
        self.fixed = fixed;
    }

    /// Latenz, die dieser Eingang braucht (ns). Fest: aus den letzten Beobachtungen, nach derselben Regel wie beim Wachsen
    /// (erst ab `grow_hits` Verspätungen); sonst die eigene Latenz.
    pub fn needed_ns(&self) -> u64 {
        if !self.fixed {
            return self.latency_ns();
        }
        let mut n: Vec<u64> = self.window.iter().map(|l| self.needed_periods(*l - self.slack_ns as i64)).collect();
        n.sort_unstable_by(|a, b| b.cmp(a));
        n.get(self.grow_hits - 1).copied().unwrap_or(self.min_periods) * self.period_ns
    }

    /// Mit Reserve beginnen und nie verkleinern (Ton auf Sendung: jeder Schritt knackt).
    pub fn steady(mut self) -> Self {
        self.steady = true;
        self.latency_periods = (self.latency_periods + STEADY_RESERVE_NS.div_ceil(self.period_ns.max(1))).min(self.max_periods);
        self
    }

    pub fn latency_ns(&self) -> u64 {
        self.latency_periods * self.period_ns
    }

    /// Mindestlatenz im Betrieb ändern. Eine kleinere wirkt über das gewöhnliche Verkleinern, eine größere sofort.
    pub fn set_min_ns(&mut self, ns: u64) {
        self.min_periods = ns.div_ceil(self.period_ns.max(1)).clamp(1, self.max_periods);
        if self.latency_periods < self.min_periods || (self.fixed && self.latency_periods != self.min_periods) {
            self.latency_periods = self.min_periods;
            self.window.clear();
            self.comfortable_streak = 0;
        }
    }

    /// Nötige Perioden, damit ein Grain mit diesem Verzug noch mit einer
    /// halben Periode Reserve rechtzeitig ist.
    fn needed_periods(&self, lag_ns: i64) -> u64 {
        if lag_ns <= 0 {
            return self.min_periods;
        }
        let needed = (lag_ns as u64 + self.period_ns / 2).div_ceil(self.period_ns);
        needed.clamp(self.min_periods, self.max_periods)
    }

    /// `lag_ns` = Ankunftszeit − TAI(Grain-Index), in TAI-Nanosekunden.
    pub fn observe(&mut self, lag_ns: i64) -> LatencyChange {
        self.window.push_back(lag_ns);
        if self.window.len() > self.window_len {
            self.window.pop_front();
        }
        if self.fixed {
            return LatencyChange::None;
        }
        let late: Vec<u64> = self
            .window
            .iter()
            .map(|l| self.needed_periods(*l - self.slack_ns as i64))
            .filter(|n| *n > self.latency_periods)
            .collect();
        if late.len() >= self.grow_hits {
            // Auf den kleinsten Wert anheben, der die Mehrheit der
            // verspäteten Grains abdeckt (nicht den größten Ausreißer).
            let mut sorted = late;
            sorted.sort_unstable();
            let target = sorted[sorted.len() / 2].max(self.latency_periods + 1);
            let grow = target - self.latency_periods;
            self.latency_periods = target;
            self.window.clear();
            self.comfortable_streak = 0;
            return LatencyChange::Grow(grow);
        }
        // Mit Toleranz auch erst bei entsprechend großer Reserve verkleinern: jeder Schritt verwirft einen Block.
        if !self.steady && self.needed_periods(lag_ns) + 1 + self.slack_ns / self.period_ns.max(1) < self.latency_periods {
            self.comfortable_streak += 1;
            if self.comfortable_streak >= if self.unseen { UNSEEN_SHRINK_AFTER } else { self.shrink_after } && self.latency_periods > self.min_periods {
                self.latency_periods -= 1;
                self.comfortable_streak = 0;
                self.window.clear();
                return LatencyChange::Shrink;
            }
        } else {
            self.comfortable_streak = 0;
        }
        LatencyChange::None
    }
}

/// Latenzausgleich (`setOutputDelay`): ein Bild behält sein Etikett und wird erst später bereitgestellt. Reihenfolge bleibt
/// erhalten, auch wenn die Verzögerung im Betrieb verkleinert wird.
pub struct DelayLine<T> {
    queue: std::collections::VecDeque<(std::time::Instant, T)>,
    limit: usize,
}

/// Obergrenze gegen unbegrenzten Speicher (10 s bei 25 Bildern/s).
pub const MAX_DELAY_STEPS: u64 = 250;

impl<T> Default for DelayLine<T> {
    fn default() -> Self {
        DelayLine::bounded(MAX_DELAY_STEPS as usize + 2)
    }
}

impl<T> DelayLine<T> {
    /// Eigene Obergrenze (z. B. Tonblöcke: deutlich kürzer als Bilder, darum mehr Einträge).
    pub fn bounded(limit: usize) -> Self {
        DelayLine { queue: std::collections::VecDeque::new(), limit }
    }

    pub fn is_empty(&self) -> bool {
        self.queue.is_empty()
    }

    pub fn push(&mut self, due: std::time::Instant, item: T) {
        self.queue.push_back((due, item));
        // Mehr Einträge als die längste zulässige Verzögerung heißt: es wird nicht abgeholt — Ältestes verwerfen.
        while self.queue.len() > self.limit {
            self.queue.pop_front();
        }
    }

    pub fn pop_due(&mut self, now: std::time::Instant) -> Option<T> {
        if self.queue.front().is_some_and(|(due, _)| *due <= now) { self.queue.pop_front().map(|(_, item)| item) } else { None }
    }

    /// Wartezeit bis zum nächsten fälligen Eintrag (`None` = leer).
    pub fn next_in(&self, now: std::time::Instant) -> Option<std::time::Duration> {
        self.queue.front().map(|(due, _)| due.saturating_duration_since(now))
    }
}

#[cfg(test)]
mod delay_line_tests {
    use super::*;
    use std::time::{Duration, Instant};

    #[test]
    fn mindestlatenz_im_betrieb() {
        let mut t = LatencyTracker::new(40_000_000, 1, 1, 25);
        t.set_min_ns(200_000_000);
        assert_eq!(t.latency_periods, 5);
        // Unter der Mindestlatenz wird nie verkleinert.
        t.unseen = true;
        for _ in 0..200 {
            t.observe(5_000_000);
        }
        assert_eq!(t.latency_periods, 5);
        t.set_min_ns(40_000_000);
        for _ in 0..200 {
            t.observe(5_000_000);
        }
        assert!(t.latency_periods < 5, "{}", t.latency_periods);
    }

    #[test]
    fn gibt_erst_bei_faelligkeit_und_in_reihenfolge_aus() {
        let t0 = Instant::now();
        let ms = Duration::from_millis;
        let mut d = DelayLine::default();
        d.push(t0 + ms(40), 1);
        d.push(t0 + ms(10), 2); // Verzögerung im Betrieb verkleinert
        assert_eq!(d.pop_due(t0 + ms(20)), None, "Zweites überholt das Erste nicht");
        assert_eq!(d.next_in(t0), Some(ms(40)));
        assert_eq!(d.pop_due(t0 + ms(40)), Some(1));
        assert_eq!(d.pop_due(t0 + ms(40)), Some(2));
        assert_eq!(d.next_in(t0), None);
    }

    #[test]
    fn waechst_nicht_unbegrenzt() {
        let t0 = Instant::now();
        let mut d = DelayLine::default();
        for i in 0..(MAX_DELAY_STEPS + 20) {
            d.push(t0, i);
        }
        assert_eq!(d.pop_due(t0), Some(18));
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    const P: u64 = 40_000_000; // 25 fps

    #[test]
    fn running_tai_round_trip_is_clock_independent() {
        // Pipeline-Uhr läuft 5 s hinter TAI (z. B. Monotonic seit Boot).
        let (base, clock_now, tai_now) = (1_000_000_000u64, 9_000_000_000u64, 14_000_000_000u64);
        let running = 7_500_000_000u64; // Puffer lag 0,5 s vor "jetzt"
        let tai = running_to_tai(running, base, clock_now, tai_now).unwrap();
        assert_eq!(tai, 13_500_000_000);
        assert_eq!(tai_to_running(tai, base, clock_now, tai_now, 0), Some(running));
        assert_eq!(tai_to_running(tai, base, clock_now, tai_now, P), Some(running + P));
        assert_eq!(tai_to_running(0, base, clock_now, tai_now, 0), None);
    }

    #[test]
    fn continues_snaps_only_small_deviations() {
        assert!(continues(1_000_010_000, 1_000_000_000, P / 2));
        assert!(continues(999_990_000, 1_000_000_000, P / 2));
        assert!(!continues(1_000_000_000 + P, 1_000_000_000, P / 2));
    }

    #[test]
    fn plausible_index_bounds() {
        assert!(plausible_index(1000, 1000, 25, 250));
        assert!(plausible_index(1025, 1000, 25, 250));
        assert!(!plausible_index(1026, 1000, 25, 250));
        assert!(plausible_index(750, 1000, 25, 250));
        assert!(!plausible_index(749, 1000, 25, 250));
    }

    #[test]
    fn tracker_grows_on_persistent_lateness_not_on_single_outlier() {
        let mut t = LatencyTracker::new(P, 2, 1, 25);
        // Einzelner Aussetzer (700 ms) → kein Wachstum.
        assert_eq!(t.observe(700_000_000), LatencyChange::None);
        // Fenster (25) läuft weiter, der Ausreißer fällt heraus.
        for _ in 0..30 {
            assert_eq!(t.observe(30_000_000), LatencyChange::None);
        }
        assert_eq!(t.latency_periods, 2);
        // Bursts: wiederholt ~130 ms Verzug → Wachstum auf 4 Perioden.
        assert_eq!(t.observe(130_000_000), LatencyChange::None);
        assert_eq!(t.observe(130_000_000), LatencyChange::None);
        assert_eq!(t.observe(130_000_000), LatencyChange::Grow(2));
        assert_eq!(t.latency_periods, 4);
        assert_eq!(t.latency_ns(), 4 * P);
    }

    #[test]
    fn tracker_shrinks_slowly_one_period_at_a_time() {
        let mut t = LatencyTracker::new(P, 6, 1, 25);
        let mut shrinks = 0;
        // 30 s bei 40 ms = 750 Beobachtungen je Stufe.
        for _ in 0..1600 {
            if t.observe(10_000_000) == LatencyChange::Shrink {
                shrinks += 1;
            }
        }
        assert_eq!(shrinks, 2, "750 Beobachtungen (30 s) je Stufe");
        assert_eq!(t.latency_periods, 4);
        // Audio (10-ms-Blöcke): ebenfalls erst nach 30 s = 3000 Blöcken.
        let mut a = LatencyTracker::new(10_000_000, 6, 1, 100);
        let first = (1..=4000).find(|_| a.observe(1_000_000) == LatencyChange::Shrink);
        assert_eq!(first, Some(3000));
    }

    #[test]
    fn tracker_with_slack_keeps_latency_while_the_consumer_waits() {
        const B: u64 = 10_000_000;
        let ms = |v: i64| v * 1_000_000;
        // L = 30 ms, der Abnehmer wartet weitere 30 ms: 45 ms Verzug ist noch rechtzeitig.
        let mut t = LatencyTracker::new(B, 1, 3, 100).with_slack(30_000_000);
        assert_eq!(t.latency_periods, 3);
        assert!((0..500).all(|_| t.observe(ms(45)) == LatencyChange::None));
        // 70 ms nicht mehr.
        assert!((0..3).any(|_| t.observe(ms(70)) != LatencyChange::None));
        assert_eq!(t.latency_periods, 5);
        // Kleine Reserve ist kein Grund, einen Block zu verwerfen.
        assert!((0..10_000).all(|_| t.observe(ms(5)) == LatencyChange::None));
    }

    #[test]
    fn tracker_clamps_to_bounds() {
        let mut t = LatencyTracker::new(P, 0, 1, 5);
        assert_eq!(t.latency_periods, 1);
        for _ in 0..3 {
            t.observe(10_000_000_000);
        }
        assert_eq!(t.latency_periods, 5);
    }
}

#[cfg(test)]
mod pts_guard_tests {
    use super::*;

    #[test]
    fn pts_near_running_time_is_plausible() {
        assert!(pts_plausible(5_000_000_000, 5_000_000_000));
        assert!(pts_plausible(6_000_000_000, 5_000_000_000)); // 1 s Latenz-Vorlauf
        assert!(pts_plausible(0, 5_000_000_000));
    }

    #[test]
    fn uptime_sized_pts_is_rejected() {
        // Beobachtet: base_time=0 → PTS = Systemlaufzeit (~6 h) bei Laufzeit ~20 s.
        assert!(!pts_plausible(21_808_627_498_926, 20_000_000_000));
    }

    #[test]
    fn steady_latency_starts_with_reserve_and_never_shrinks() {
        let ms = 1_000_000;
        let mut t = LatencyTracker::new(10 * ms, 5, 1, 100).steady();
        assert_eq!(t.latency_periods, 9);
        for _ in 0..20_000 {
            assert_eq!(t.observe(20 * ms as i64), LatencyChange::None);
        }
        // Gelegentlich 30 ms mehr Verzug fängt die Reserve auf, dauerhaft mehr nicht.
        for _ in 0..50 {
            assert_eq!(t.observe(80 * ms as i64), LatencyChange::None);
        }
        assert!((0..5).any(|_| matches!(t.observe(130 * ms as i64), LatencyChange::Grow(_))));
    }

    #[test]
    fn fixed_latency_does_not_grow_but_reports_need() {
        let mut t = LatencyTracker::new(20_000_000, 1, 1, 50);
        t.set_min_ns(80_000_000);
        t.set_fixed(true);
        for _ in 0..25 {
            assert_eq!(t.observe(130_000_000), LatencyChange::None);
        }
        assert_eq!(t.latency_ns(), 80_000_000);
        assert!(t.needed_ns() > 80_000_000);
        // Kleinere Vorgabe gilt bei fester Latenz sofort.
        t.set_min_ns(40_000_000);
        assert_eq!(t.latency_ns(), 40_000_000);
        t.set_fixed(false);
        for _ in 0..25 {
            t.observe(130_000_000);
        }
        assert!(t.latency_ns() > 80_000_000);
    }
}
