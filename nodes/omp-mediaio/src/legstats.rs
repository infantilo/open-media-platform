//! Messwerte je Netzweg bei ST 2022-7 (ARCHITECTURE §39.3), reiner Rechenteil ohne GStreamer.
//!
//! [`Leg`] wird je Weg von **genau einem** Thread beschrieben (dem Streaming-Thread seines `udpsrc`) und von einem Takt
//! gelesen. Alles liegt in Atomics (`Relaxed`), es gibt keine Sperre und keine Speicheranforderung je Paket. Kleine
//! Unschärfen zwischen zwei Feldern beim Lesen sind für eine Anzeige hinnehmbar.
//!
//! Sequenznummern: Verfahren nach RFC 3550 Anhang A.1/A.3. Video kann zusätzlich die erweiterte Nummer (RFC 4175) als obere
//! 16 Bit nutzen; bleibt sie beim Überlauf stehen (so bei `rtpvrawpay` 1.22), fällt der Weg auf 16 Bit zurück.
//! Alle Fenster und Schwellen sind OMP-Vorgaben, keine Normwerte.

use std::sync::atomic::{AtomicBool, AtomicU64, Ordering::Relaxed, Ordering::Acquire, Ordering::Release};

const RING: usize = 64;
const NONE: u64 = u64::MAX;

/// Fenster der Sequenzprüfung.
#[derive(Clone, Copy, Debug)]
pub struct Windows {
    pub max_dropout: u64,
    pub max_misorder: u64,
}

pub const AUDIO_WINDOWS: Windows = Windows { max_dropout: 3000, max_misorder: 100 };
pub const VIDEO16_WINDOWS: Windows = Windows { max_dropout: 30_000, max_misorder: 3_000 };
pub const WIDE_WINDOWS: Windows = Windows { max_dropout: 1 << 20, max_misorder: 1 << 12 };

pub struct Leg {
    windows16: Windows,
    divisor: u64,
    wide: AtomicBool,
    packets: AtomicU64,
    invalid: AtomicU64,
    reordered: AtomicU64,
    restarts: AtomicU64,
    ssrc: AtomicU64,
    last_ns: AtomicU64,
    // laufender Abschnitt (seit dem letzten Neubeginn)
    base: AtomicU64,
    max: AtomicU64,
    received: AtomicU64,
    // abgeschlossene Abschnitte, damit die Zähler monoton bleiben
    prior_expected: AtomicU64,
    prior_received: AtomicU64,
    bad_next: AtomicU64,
    ring_seq: [AtomicU64; RING],
    ring_ns: [AtomicU64; RING],
}

/// Stand eines Weges, vom Takt gelesen.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub struct Snapshot {
    pub packets: u64,
    pub expected: u64,
    pub lost: u64,
    pub reordered: u64,
    pub restarts: u64,
    pub invalid: u64,
    pub ssrc: Option<u32>,
    pub last_ns: Option<u64>,
    pub wide: bool,
}

impl Leg {
    /// `extended`: erweiterte Nummer verwenden (Video); `divisor`: jede wievielte Nummer für den Laufzeitvergleich.
    pub fn new(windows16: Windows, extended: bool, divisor: u64) -> Self {
        Leg {
            windows16,
            divisor: divisor.max(1),
            wide: AtomicBool::new(extended),
            packets: AtomicU64::new(0),
            invalid: AtomicU64::new(0),
            reordered: AtomicU64::new(0),
            restarts: AtomicU64::new(0),
            ssrc: AtomicU64::new(NONE),
            last_ns: AtomicU64::new(NONE),
            base: AtomicU64::new(NONE),
            max: AtomicU64::new(0),
            received: AtomicU64::new(0),
            prior_expected: AtomicU64::new(0),
            prior_received: AtomicU64::new(0),
            bad_next: AtomicU64::new(NONE),
            ring_seq: std::array::from_fn(|_| AtomicU64::new(NONE)),
            ring_ns: std::array::from_fn(|_| AtomicU64::new(0)),
        }
    }

    /// Ein ankommendes Paket (ganzer RTP-Datenblock), `now_ns` = Zeitstempel des Puffers.
    pub fn on_rtp(&self, data: &[u8], now_ns: u64) {
        match parse(data) {
            Some(p) => self.on_packet(p.seq, p.extended, p.ssrc, now_ns),
            None => {
                self.invalid.fetch_add(1, Relaxed);
            }
        }
    }

    pub fn on_packet(&self, seq: u16, high: Option<u16>, ssrc: u32, now_ns: u64) {
        self.packets.fetch_add(1, Relaxed);
        self.last_ns.store(now_ns, Relaxed);
        let old_ssrc = self.ssrc.swap(ssrc as u64, Relaxed);
        if old_ssrc != NONE && old_ssrc != ssrc as u64 {
            self.restart(NONE);
        }
        let mut wide = self.wide.load(Relaxed) && high.is_some();
        let base = self.base.load(Relaxed);
        let max = self.max.load(Relaxed);
        // Erweiterte Nummer steht beim 16-Bit-Überlauf still: ab jetzt 16 Bit.
        if wide && base != NONE && (max & 0xffff) > 0xc000 && seq < 0x4000 && high.map(u64::from) == Some(max >> 16) {
            self.wide.store(false, Relaxed);
            wide = false;
        }
        let (value, modulus, w) = match (wide, high) {
            (true, Some(h)) => ((u64::from(h) << 16) | u64::from(seq), 1u64 << 32, WIDE_WINDOWS),
            _ => (u64::from(seq), 1u64 << 16, self.windows16),
        };
        if base == NONE {
            self.start(value);
            self.mark(value, now_ns);
            return;
        }
        // `max` ist fortlaufend (über Überläufe hinweg); Abstand modulo Zahlenraum.
        let ahead = (value + modulus - (max % modulus)) % modulus;
        if ahead <= w.max_dropout {
            // 0 = Wiederholung der höchsten Nummer
            self.max.store(max + ahead, Relaxed);
            self.received.fetch_add(1, Relaxed);
            self.bad_next.store(NONE, Relaxed);
        } else if modulus - ahead <= w.max_misorder {
            self.reordered.fetch_add(1, Relaxed);
            self.received.fetch_add(1, Relaxed);
        } else if self.bad_next.load(Relaxed) == value {
            // zwei Pakete hintereinander nach dem Sprung: Neubeginn (RFC 3550 A.1)
            self.restart(value);
        } else {
            self.bad_next.store((value + 1) % modulus, Relaxed);
            return;
        }
        self.mark(value, now_ns);
    }

    fn start(&self, value: u64) {
        self.base.store(value, Relaxed);
        self.max.store(value, Relaxed);
        self.received.store(1, Relaxed);
        self.bad_next.store(NONE, Relaxed);
    }

    fn restart(&self, value: u64) {
        let base = self.base.load(Relaxed);
        if base != NONE {
            self.prior_expected.fetch_add(self.max.load(Relaxed) - base + 1, Relaxed);
            self.prior_received.fetch_add(self.received.load(Relaxed), Relaxed);
            self.restarts.fetch_add(1, Relaxed);
        }
        if value == NONE {
            self.base.store(NONE, Relaxed);
            self.received.store(0, Relaxed);
        } else {
            self.start(value);
        }
    }

    fn mark(&self, value: u64, now_ns: u64) {
        if value % self.divisor == 0 {
            let slot = ((value / self.divisor) as usize) % RING;
            self.ring_seq[slot].store(NONE, Release);
            self.ring_ns[slot].store(now_ns, Release);
            self.ring_seq[slot].store(value, Release);
        }
    }

    pub fn snapshot(&self) -> Snapshot {
        let base = self.base.load(Relaxed);
        let (mut expected, mut received) = (self.prior_expected.load(Relaxed), self.prior_received.load(Relaxed));
        if base != NONE {
            expected += self.max.load(Relaxed).saturating_sub(base) + 1;
            received += self.received.load(Relaxed);
        }
        let ssrc = self.ssrc.load(Relaxed);
        let last = self.last_ns.load(Relaxed);
        Snapshot {
            packets: self.packets.load(Relaxed),
            expected,
            lost: expected.saturating_sub(received),
            reordered: self.reordered.load(Relaxed),
            restarts: self.restarts.load(Relaxed),
            invalid: self.invalid.load(Relaxed),
            ssrc: (ssrc != NONE).then_some(ssrc as u32),
            last_ns: (last != NONE).then_some(last),
            wide: self.wide.load(Relaxed),
        }
    }

    fn slot(&self, i: usize) -> Option<(u64, u64)> {
        let seq = self.ring_seq[i].load(Acquire);
        let ns = self.ring_ns[i].load(Acquire);
        (seq != NONE && self.ring_seq[i].load(Acquire) == seq).then_some((seq, ns))
    }
}

/// Laufzeitunterschied B − A in Mikrosekunden (Mittel, Minimum, Maximum) über Nummern, die beide Wege gesehen haben und die
/// auf Weg A nach `since_ns` ankamen. Nur so genau wie die Software-Zeitstempel (etwa Millisekunden).
pub fn diff_delay_us(a: &Leg, b: &Leg, since_ns: u64) -> Option<(i64, i64, i64)> {
    let (mut sum, mut n, mut min, mut max) = (0i64, 0i64, i64::MAX, i64::MIN);
    for i in 0..RING {
        if let (Some((sa, ta)), Some((sb, tb))) = (a.slot(i), b.slot(i)) {
            // gleiche Nummer, und nicht aus verschiedenen Überläufen (Abstand über 5 s)
            let d = (tb as i64 - ta as i64) / 1000;
            if sa == sb && ta >= since_ns && d.abs() < 5_000_000 {
                sum += d;
                n += 1;
                min = min.min(d);
                max = max.max(d);
            }
        }
    }
    (n > 0).then(|| (sum / n, min, max))
}

pub struct Packet {
    pub seq: u16,
    pub ssrc: u32,
    /// Obere 16 Bit der erweiterten Nummer (RFC 4175: erste zwei Bytes der Nutzlast).
    pub extended: Option<u16>,
}

pub fn parse(d: &[u8]) -> Option<Packet> {
    if d.len() < 12 || d[0] >> 6 != 2 {
        return None;
    }
    let mut off = 12 + usize::from(d[0] & 0x0f) * 4;
    if d[0] & 0x10 != 0 {
        let words = u16::from_be_bytes([*d.get(off + 2)?, *d.get(off + 3)?]);
        off += 4 + usize::from(words) * 4;
    }
    Some(Packet {
        seq: u16::from_be_bytes([d[2], d[3]]),
        ssrc: u32::from_be_bytes([d[8], d[9], d[10], d[11]]),
        extended: d.get(off..off + 2).map(|b| u16::from_be_bytes([b[0], b[1]])),
    })
}

// ---- Auswertung im Takt ------------------------------------------------------------------------------------------

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum State {
    Protected,
    Degraded,
    SingleA,
    SingleB,
    Down,
}

impl State {
    pub fn name(self) -> &'static str {
        match self {
            State::Protected => "Protected",
            State::Degraded => "Degraded",
            State::SingleA => "SingleA",
            State::SingleB => "SingleB",
            State::Down => "Down",
        }
    }
}

#[derive(Clone, Copy, Debug)]
pub struct Thresholds {
    pub leg_timeout_ms: u64,
    pub alarm_hold_ms: u64,
    pub clear_hold_ms: u64,
    pub diff_warn_percent: u64,
    pub loss_alarm_per_mille: u64,
    /// Latenz des Jitterbuffers, Bezug für den Laufzeitunterschied.
    pub latency_ms: u64,
}

impl Default for Thresholds {
    fn default() -> Self {
        Thresholds { leg_timeout_ms: 1000, alarm_hold_ms: 2000, clear_hold_ms: 3000, diff_warn_percent: 50, loss_alarm_per_mille: 1, latency_ms: 200 }
    }
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Edge {
    Raised,
    Cleared,
}

#[derive(Clone, Copy, Debug)]
pub struct Verdict {
    pub state: State,
    pub up: [bool; 2],
    pub ssrc_mismatch: bool,
    /// Flanke des Alarms „Redundanz verloren“ in diesem Takt.
    pub redundancy: Option<Edge>,
    /// Flanke der Warnung „Laufzeitunterschied zu groß“.
    pub diff_delay: Option<Edge>,
}

/// Merkt sich zwischen den Takten den vorigen Stand für Verlustanteil, Haltezeiten und Hysterese.
#[derive(Default)]
pub struct Evaluator {
    prev: [Snapshot; 2],
    bad_since: Option<u64>,
    good_since: Option<u64>,
    alarm: bool,
    diff_high: u8,
    diff_low: u8,
    diff_alarm: bool,
}

impl Evaluator {
    pub fn tick(&mut self, now_ns: u64, legs: [Snapshot; 2], diff_us: Option<(i64, i64, i64)>, t: &Thresholds) -> Verdict {
        let now_ms = now_ns / 1_000_000;
        let up = legs.map(|s| s.last_ns.is_some_and(|l| now_ns.saturating_sub(l) < t.leg_timeout_ms * 1_000_000));
        let mut lossy = false;
        let mut over = false;
        for i in 0..2 {
            let expected = legs[i].expected.saturating_sub(self.prev[i].expected);
            let lost = legs[i].lost.saturating_sub(self.prev[i].lost);
            if lost > 0 {
                lossy = true;
                over |= lost * 1000 > expected.max(1) * t.loss_alarm_per_mille;
            }
        }
        self.prev = legs;
        let state = match up {
            [false, false] => State::Down,
            [true, false] => State::SingleA,
            [false, true] => State::SingleB,
            _ if lossy => State::Degraded,
            _ => State::Protected,
        };
        // Alarm: Einzelweg sofort zählend, Degraded nur über der Verlustschwelle. „Down“ melden die vorhandenen Wege.
        let bad = matches!(state, State::SingleA | State::SingleB) || (state == State::Degraded && over);
        let mut edge = None;
        if bad {
            self.good_since = None;
            let since = *self.bad_since.get_or_insert(now_ms);
            if !self.alarm && now_ms - since >= t.alarm_hold_ms {
                self.alarm = true;
                edge = Some(Edge::Raised);
            }
        } else if state == State::Protected {
            self.bad_since = None;
            let since = *self.good_since.get_or_insert(now_ms);
            if self.alarm && now_ms - since >= t.clear_hold_ms {
                self.alarm = false;
                edge = Some(Edge::Cleared);
            }
        } else {
            self.bad_since = None;
            self.good_since = None;
        }

        let mut diff_edge = None;
        if let Some((_, min, max)) = diff_us {
            let worst = min.unsigned_abs().max(max.unsigned_abs());
            let limit = t.latency_ms * 1000 * t.diff_warn_percent / 100;
            let release = t.latency_ms * 1000 * t.diff_warn_percent.saturating_sub(10) / 100;
            self.diff_high = if worst > limit { self.diff_high.saturating_add(1) } else { 0 };
            self.diff_low = if worst < release { self.diff_low.saturating_add(1) } else { 0 };
            if !self.diff_alarm && self.diff_high >= 3 {
                self.diff_alarm = true;
                diff_edge = Some(Edge::Raised);
            } else if self.diff_alarm && self.diff_low >= 3 {
                self.diff_alarm = false;
                diff_edge = Some(Edge::Cleared);
            }
        }
        Verdict {
            state,
            up,
            ssrc_mismatch: matches!((legs[0].ssrc, legs[1].ssrc), (Some(a), Some(b)) if a != b),
            redundancy: edge,
            diff_delay: diff_edge,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn audio() -> Leg {
        Leg::new(AUDIO_WINDOWS, false, 16)
    }

    fn feed(l: &Leg, seqs: impl IntoIterator<Item = u16>) {
        for s in seqs {
            l.on_packet(s, None, 1, u64::from(s) * 1000);
        }
    }

    #[test]
    fn wrap_loss_reorder_and_duplicate() {
        let l = audio();
        feed(&l, [65534, 65535, 0, 1]);
        assert_eq!((l.snapshot().expected, l.snapshot().lost), (4, 0));
        feed(&l, [4]); // 2 und 3 fehlen
        assert_eq!(l.snapshot().lost, 2);
        feed(&l, [3]); // 3 kommt verspätet
        assert_eq!((l.snapshot().lost, l.snapshot().reordered), (1, 1));
        feed(&l, [4]); // Wiederholung drückt den Wert (RFC 3550 A.3)
        assert_eq!(l.snapshot().lost, 0);
    }

    #[test]
    fn big_jump_restarts_only_on_second_packet() {
        let l = audio();
        feed(&l, [10, 11]);
        feed(&l, [40000]);
        assert_eq!((l.snapshot().restarts, l.snapshot().expected), (0, 2));
        feed(&l, [40001]);
        assert_eq!((l.snapshot().restarts, l.snapshot().expected, l.snapshot().lost), (1, 3, 0));
        l.on_packet(40002, None, 2, 0); // neue SSRC
        assert_eq!(l.snapshot().restarts, 2);
    }

    #[test]
    fn extended_number_counts_or_falls_back() {
        let l = Leg::new(VIDEO16_WINDOWS, true, 1024);
        l.on_packet(65535, Some(0), 1, 1);
        l.on_packet(0, Some(1), 1, 2);
        assert_eq!((l.snapshot().wide, l.snapshot().expected, l.snapshot().lost), (true, 2, 0));
        let l = Leg::new(VIDEO16_WINDOWS, true, 1024);
        l.on_packet(65535, Some(0), 1, 1);
        l.on_packet(0, Some(0), 1, 2); // bleibt stehen
        assert_eq!((l.snapshot().wide, l.snapshot().expected, l.snapshot().lost), (false, 2, 0));
    }

    #[test]
    fn rtp_header_with_csrc_and_extension() {
        let mut d = vec![0x91, 96, 0, 7, 0, 0, 0, 0, 0, 0, 0, 9];
        d.extend([1, 2, 3, 4]); // CSRC
        d.extend([0, 0, 0, 1, 5, 5, 5, 5]); // Erweiterung, 1 Wort
        d.extend([0xab, 0xcd, 0]);
        let p = parse(&d).unwrap();
        assert_eq!((p.seq, p.ssrc, p.extended), (7, 9, Some(0xabcd)));
        assert!(parse(&[0u8; 12]).is_none());
    }

    #[test]
    fn delay_pairs_equal_numbers() {
        let (a, b) = (audio(), audio());
        for s in 0..64u16 {
            let t = 1_000_000_000 + u64::from(s) * 1_000_000;
            a.on_packet(s, None, 1, t);
            b.on_packet(s, None, 1, t + 20_000_000);
        }
        assert_eq!(diff_delay_us(&a, &b, 0), Some((20_000, 20_000, 20_000)));
        assert_eq!(diff_delay_us(&a, &b, u64::MAX), None);
    }

    const S: u64 = 1_000_000_000;

    fn snap(expected: u64, lost: u64, last_s: u64) -> Snapshot {
        Snapshot { packets: expected - lost, expected, lost, last_ns: Some(last_s * S), ssrc: Some(1), ..Default::default() }
    }

    #[test]
    fn alarm_after_hold_and_clear_after_hold() {
        let t = Thresholds::default();
        let mut e = Evaluator::default();
        assert_eq!(e.tick(10 * S, [snap(100, 0, 10), snap(100, 0, 10)], None, &t).state, State::Protected);
        let v = e.tick(11 * S, [snap(100, 0, 9), snap(200, 0, 11)], None, &t);
        assert_eq!((v.state, v.redundancy), (State::SingleB, None));
        assert_eq!(e.tick(13 * S, [snap(100, 0, 9), snap(400, 0, 13)], None, &t).redundancy, Some(Edge::Raised));
        assert_eq!(e.tick(14 * S, [snap(200, 0, 14), snap(500, 0, 14)], None, &t).redundancy, None);
        assert_eq!(e.tick(17 * S, [snap(500, 0, 17), snap(800, 0, 17)], None, &t).redundancy, Some(Edge::Cleared));
    }

    #[test]
    fn loss_below_threshold_is_degraded_without_alarm_and_diff_has_hysteresis() {
        let t = Thresholds::default();
        let mut e = Evaluator::default();
        e.tick(S, [snap(10_000, 0, 1), snap(10_000, 0, 1)], None, &t);
        for i in 2..6u64 {
            let v = e.tick(i * S, [snap(10_000 * i, i - 1, i), snap(10_000 * i, 0, i)], None, &t);
            assert_eq!((v.state, v.redundancy), (State::Degraded, None));
        }
        let legs = [snap(1, 0, 9), snap(1, 0, 9)];
        let high = Some((120_000, 110_000, 130_000));
        let edges: Vec<_> = (0..3).map(|_| e.tick(9 * S, legs, high, &t).diff_delay).collect();
        assert_eq!(edges, [None, None, Some(Edge::Raised)]);
        assert_eq!(e.tick(9 * S, legs, Some((90_000, 90_000, 90_000)), &t).diff_delay, None); // zwischen 40 und 50 %
        let edges: Vec<_> = (0..3).map(|_| e.tick(9 * S, legs, Some((1000, 1000, 1000)), &t).diff_delay).collect();
        assert_eq!(edges, [None, None, Some(Edge::Cleared)]);
    }
}
