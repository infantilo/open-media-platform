//! ST 2022-7: beide Empfangswege nach RTP-Sequenznummer zusammenführen, **bevor** der `rtpjitterbuffer` sie sieht
//! (ARCHITECTURE §39.8). Doppelte werden verworfen, Lücken vom anderen Weg in der richtigen Reihenfolge gefüllt.
//! Ohne diese Stufe schätzt der Jitterbuffer die Paketrate wegen der Doppelten falsch und verwirft nachlaufende
//! Kopien als Sprung im Strom.
//!
//! Ohne Verlust läuft jedes Paket sofort durch. Nur bei einer Lücke wird gewartet, höchstens `hold`; danach gilt das
//! Paket als auf beiden Wegen verloren. Kein eigener Thread: weitergegeben wird, wenn Pakete ankommen.

use gst::glib;
use gst::prelude::*;
use gst::subclass::prelude::*;
use gstreamer as gst;
use std::time::{Duration, Instant};

const SLOTS: usize = 1 << 16;
/// Reicht der Rückstau weiter als so viele Nummern, wird die Lücke sofort aufgegeben (sonst wäre bei hohen Raten
/// „neu“ nicht mehr von „alt“ zu unterscheiden, Grenze 32 768).
const MAX_SPAN: u16 = 30_000;

/// Reine Ordnungslogik über 16-Bit-Sequenznummern.
pub struct Merger<T> {
    /// Je Nummer das wartende Paket und seine Ankunft.
    ring: Vec<Option<(T, Instant)>>,
    next: Option<u16>,
    held: usize,
    /// Kleinste zurückgehaltene Nummer, solange `next` fehlt.
    first: Option<u16>,
    last_accept: Option<Instant>,
    pub hold: Duration,
}

impl<T> Merger<T> {
    pub fn new(hold: Duration) -> Self {
        Merger { ring: (0..SLOTS).map(|_| None).collect(), next: None, held: 0, first: None, last_accept: None, hold }
    }

    /// Ein Paket aufnehmen; weiterzugebende Pakete landen in Reihenfolge in `out`.
    pub fn push(&mut self, seq: u16, item: T, now: Instant, out: &mut Vec<T>) {
        let next = *self.next.get_or_insert(seq);
        let ahead = seq.wrapping_sub(next);
        if ahead >= 0x8000 {
            // Alt oder doppelt. Kam aber länger nichts Neues mehr an, hat der Sender neu begonnen.
            if self.last_accept.is_none_or(|t| now.duration_since(t) <= self.hold) {
                return;
            }
            self.flush(out);
            self.next = Some(seq);
        }
        let slot = &mut self.ring[seq as usize];
        if slot.is_some() {
            return;
        }
        *slot = Some((item, now));
        self.held += 1;
        self.last_accept = Some(now);
        let base = self.next.unwrap_or(seq);
        if self.first.is_none_or(|f| seq.wrapping_sub(base) < f.wrapping_sub(base)) {
            self.first = Some(seq);
        }
        self.release(now, seq.wrapping_sub(base) > MAX_SPAN, out);
    }

    fn release(&mut self, now: Instant, mut force: bool, out: &mut Vec<T>) {
        while self.held > 0 {
            let Some(next) = self.next else { return };
            if let Some((item, _)) = self.ring[next as usize].take() {
                out.push(item);
                self.held -= 1;
                self.next = Some(next.wrapping_add(1));
                if self.first == Some(next) {
                    self.first = None;
                }
                continue;
            }
            let first = match self.first {
                Some(f) => f,
                None => {
                    let mut k = next;
                    while self.ring[k as usize].is_none() {
                        k = k.wrapping_add(1);
                    }
                    self.first = Some(k);
                    k
                }
            };
            // Die Frist zählt ab Ankunft des Pakets hinter der Lücke; so laufen die Fristen mehrerer Lücken gleichzeitig.
            let waited = self.ring[first as usize].as_ref().map_or(Duration::ZERO, |(_, t)| now.saturating_duration_since(*t));
            if !force && waited < self.hold {
                return;
            }
            force = false;
            self.next = Some(first);
        }
    }

    /// Alles Zurückgehaltene in Reihenfolge ausgeben (Strom-Ende, Neubeginn).
    pub fn flush(&mut self, out: &mut Vec<T>) {
        while self.held > 0 {
            let Some(next) = self.next else { break };
            if let Some((item, _)) = self.ring[next as usize].take() {
                out.push(item);
                self.held -= 1;
            }
            self.next = Some(next.wrapping_add(1));
        }
        self.first = None;
    }

    pub fn reset(&mut self) {
        self.flush(&mut Vec::new());
        self.next = None;
        self.last_accept = None;
    }
}

mod imp {
    use super::*;
    use std::sync::{Mutex, OnceLock};

    pub struct SeqMerge {
        pub(super) sink: gst::Pad,
        pub(super) src: gst::Pad,
        /// Wird auch während des Weitergebens gehalten: beide Empfangs-Threads dürfen sich nicht überholen.
        pub(super) merger: Mutex<Merger<gst::Buffer>>,
    }

    impl SeqMerge {
        fn forward(&self, buffers: impl Iterator<Item = gst::Buffer>) -> Result<gst::FlowSuccess, gst::FlowError> {
            let mut merger = self.merger.lock().expect("lock poisoned");
            let mut out = Vec::new();
            let now = Instant::now();
            for b in buffers {
                let mut head = [0u8; 4];
                if b.copy_to_slice(0, &mut head).is_ok() {
                    merger.push(u16::from_be_bytes([head[2], head[3]]), b, now, &mut out);
                } else {
                    out.push(b);
                }
            }
            let mut result = Ok(gst::FlowSuccess::Ok);
            for b in out {
                result = self.src.push(b);
                result?;
            }
            result
        }

        fn event(&self, pad: &gst::Pad, event: gst::Event) -> bool {
            match event.view() {
                gst::EventView::Eos(_) => {
                    let mut merger = self.merger.lock().expect("lock poisoned");
                    let mut out = Vec::new();
                    merger.flush(&mut out);
                    for b in out {
                        let _ = self.src.push(b);
                    }
                }
                gst::EventView::FlushStop(_) => self.merger.lock().expect("lock poisoned").reset(),
                _ => {}
            }
            gst::Pad::event_default(pad, Some(&*self.obj()), event)
        }
    }

    fn templates() -> &'static [gst::PadTemplate] {
        static T: OnceLock<[gst::PadTemplate; 2]> = OnceLock::new();
        T.get_or_init(|| {
            let caps = gst::Caps::new_empty_simple("application/x-rtp");
            [
                gst::PadTemplate::new("sink", gst::PadDirection::Sink, gst::PadPresence::Always, &caps).expect("sink-Vorlage"),
                gst::PadTemplate::new("src", gst::PadDirection::Src, gst::PadPresence::Always, &caps).expect("src-Vorlage"),
            ]
        })
    }

    #[glib::object_subclass]
    impl ObjectSubclass for SeqMerge {
        const NAME: &'static str = "OmpSeqMerge";
        type Type = super::SeqMerge;
        type ParentType = gst::Element;

        fn with_class(klass: &Self::Class) -> Self {
            let sink = gst::Pad::builder_from_template(&klass.pad_template("sink").expect("sink-Vorlage"))
                .chain_function(|_, parent, buffer| {
                    SeqMerge::catch_panic_pad_function(parent, || Err(gst::FlowError::Error), |m| m.forward(std::iter::once(buffer)))
                })
                .chain_list_function(|_, parent, list| {
                    SeqMerge::catch_panic_pad_function(parent, || Err(gst::FlowError::Error), |m| m.forward(list.iter_owned()))
                })
                .event_function(|pad, parent, event| SeqMerge::catch_panic_pad_function(parent, || false, |m| m.event(pad, event)))
                .flags(gst::PadFlags::PROXY_CAPS)
                .build();
            let src = gst::Pad::builder_from_template(&klass.pad_template("src").expect("src-Vorlage")).flags(gst::PadFlags::PROXY_CAPS).build();
            SeqMerge { sink, src, merger: Mutex::new(Merger::new(Duration::from_millis(150))) }
        }
    }

    impl ObjectImpl for SeqMerge {
        fn constructed(&self) {
            self.parent_constructed();
            let obj = self.obj();
            obj.add_pad(&self.sink).expect("sink-Pad");
            obj.add_pad(&self.src).expect("src-Pad");
        }
    }

    impl GstObjectImpl for SeqMerge {}

    impl ElementImpl for SeqMerge {
        fn metadata() -> Option<&'static gst::subclass::ElementMetadata> {
            static M: OnceLock<gst::subclass::ElementMetadata> = OnceLock::new();
            Some(M.get_or_init(|| {
                gst::subclass::ElementMetadata::new("ST 2022-7 Zusammenführung", "Filter/Network/RTP", "Ordnet zwei RTP-Wege nach Sequenznummer", "OpenMediaPlatform")
            }))
        }

        fn pad_templates() -> &'static [gst::PadTemplate] {
            templates()
        }

        fn change_state(&self, transition: gst::StateChange) -> Result<gst::StateChangeSuccess, gst::StateChangeError> {
            let result = self.parent_change_state(transition)?;
            if transition == gst::StateChange::PausedToReady {
                self.merger.lock().expect("lock poisoned").reset();
            }
            Ok(result)
        }
    }
}

glib::wrapper! {
    pub struct SeqMerge(ObjectSubclass<imp::SeqMerge>) @extends gst::Element, gst::Object;
}

/// Neues Element; `hold` muss unter der Latenz des nachfolgenden Jitterbuffers liegen.
pub fn element(hold: Duration) -> gst::Element {
    let e: SeqMerge = glib::Object::new();
    e.imp().merger.lock().expect("lock poisoned").hold = hold;
    e.upcast()
}

#[cfg(test)]
mod tests {
    use super::*;

    fn feed(m: &mut Merger<u16>, start: Instant, items: &[(u16, u64)]) -> Vec<u16> {
        let mut out = Vec::new();
        for &(seq, ms) in items {
            m.push(seq, seq, start + Duration::from_millis(ms), &mut out);
        }
        out
    }

    #[test]
    fn fills_gap_from_other_leg_and_drops_duplicates() {
        let mut m = Merger::new(Duration::from_millis(100));
        let out = feed(&mut m, Instant::now(), &[(65534, 0), (65535, 1), (1, 3), (65534, 4), (2, 5), (0, 20), (1, 21), (3, 22)]);
        assert_eq!(out, [65534, 65535, 0, 1, 2, 3]);
    }

    #[test]
    fn gives_up_after_hold_and_ignores_late_copy() {
        let mut m = Merger::new(Duration::from_millis(100));
        let out = feed(&mut m, Instant::now(), &[(10, 0), (12, 1), (14, 2), (15, 101), (11, 102), (16, 202)]);
        assert_eq!(out, [10, 12, 14, 15, 16]);
    }

    #[test]
    fn restarted_sender_is_accepted_after_silence() {
        let mut m = Merger::new(Duration::from_millis(100));
        let out = feed(&mut m, Instant::now(), &[(40000, 0), (40001, 1), (30000, 10), (30001, 500), (30002, 501)]);
        assert_eq!(out, [40000, 40001, 30001, 30002]);
    }

    /// Mehrere Lücken, die kein Weg füllt: die Fristen laufen gleichzeitig, nicht nacheinander.
    #[test]
    fn unfilled_gaps_do_not_add_up() {
        let mut m = Merger::new(Duration::from_millis(100));
        let out = feed(&mut m, Instant::now(), &[(0, 0), (2, 1), (4, 2), (6, 3), (7, 104)]);
        assert_eq!(out, [0, 2, 4, 6, 7]);
    }

    #[test]
    fn long_backlog_is_released_before_numbers_become_ambiguous() {
        let mut m = Merger::new(Duration::from_secs(60));
        let mut out = Vec::new();
        let now = Instant::now();
        m.push(0, 0u16, now, &mut out);
        for seq in 2..=30_003u16 {
            m.push(seq, seq, now, &mut out);
        }
        assert_eq!(out.len(), 30_003, "0 und 2..=30003 ohne die fehlende 1");
    }
}
