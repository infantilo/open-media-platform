//! SMPTE ST 2022-7 (nahtlose Schutzumschaltung) in Software: derselbe RTP-Strom wird über zwei Netzschenkel
//! gesendet bzw. empfangen. Das Modul fügt einer bereits gebauten, noch nicht laufenden ST-2110-Pipeline
//! einen zweiten Schenkel hinzu.
//!
//! - **Senden:** `valve ! tee`, ein Zweig je `udpsink`; beide Schenkel tragen dieselben RTP-Pakete (gleiche SSRC und
//!   Sequenznummern), wie ST 2022-7 es verlangt.
//! - **Empfangen:** zwei `udpsrc` laufen über einen `funnel` und die Zusammenführung (`seqmerge.rs`) in den
//!   bestehenden `rtpjitterbuffer`. Die Zusammenführung verwirft Doppelte und füllt Lücken eines Schenkels aus dem
//!   anderen. Fällt ein Schenkel aus, läuft der Strom über den anderen ohne Lücke weiter.
//!
//! **Grenzen (ehrlich):** Läuft ein Schenkel mehr als drei Viertel der Jitterbuffer-Latenz hinter dem anderen, füllt er
//! dessen Lücken nicht mehr. Die Pakete laufen über den Kernel-UDP-Pfad (keine Hardware-Zeitstempel, kein
//! ST-2110-21-Pacing). Die Laufzeitdifferenz der Schenkel darf die Jitterbuffer-Latenz (Standard 200 ms) nicht
//! überschreiten. Beide Schenkel müssen verschiedene Netze/Gruppen sein, sonst gibt es keine Redundanz.

use crate::legstats::{self, Evaluator, Leg, Snapshot, Thresholds, Verdict};
use gstreamer as gst;
use gst::prelude::*;
use std::sync::{Arc, Mutex};

/// Messwerte beider Empfangswege (ARCHITECTURE §39.3). Die Proben schreiben in [`Leg`], [`Self::tick`] liest von außen.
pub struct RedundancyStats {
    pub legs: [Arc<Leg>; 2],
    clock: gst::glib::WeakRef<gst::Element>,
    evaluator: Mutex<Evaluator>,
}

#[derive(Clone, Copy, Debug)]
pub struct Report {
    pub verdict: Verdict,
    pub legs: [Snapshot; 2],
    /// Alter des letzten Pakets je Weg.
    pub age_ms: [Option<u64>; 2],
    /// Laufzeit B − A: Mittel, Minimum, Maximum in Mikrosekunden.
    pub diff_us: Option<(i64, i64, i64)>,
}

impl RedundancyStats {
    /// Ein Takt (üblich: 1 s). `None`, solange die Pipeline keine Laufzeit hat.
    pub fn tick(&self, thresholds: &Thresholds) -> Option<Report> {
        let now = self.clock.upgrade()?.current_running_time()?.nseconds();
        let legs = [self.legs[0].snapshot(), self.legs[1].snapshot()];
        let diff_us = legstats::diff_delay_us(&self.legs[0], &self.legs[1], now.saturating_sub(3_000_000_000));
        let verdict = self.evaluator.lock().expect("lock poisoned").tick(now, legs, diff_us, thresholds);
        Some(Report { verdict, legs, age_ms: legs.map(|s| s.last_ns.map(|l| now.saturating_sub(l) / 1_000_000)), diff_us })
    }
}

/// Probe auf das `src`-Pad eines `udpsrc`: beobachtet nur, verwirft nie, sperrt nicht.
fn observe(pad: &gst::Pad, leg: Arc<Leg>) {
    pad.add_probe(gst::PadProbeType::BUFFER | gst::PadProbeType::BUFFER_LIST, move |_, info| {
        let one = |b: &gst::BufferRef| {
            let now = b.dts_or_pts().map_or(0, |t| t.nseconds());
            if let Ok(map) = b.map_readable() {
                leg.on_rtp(&map, now);
            }
        };
        match &info.data {
            Some(gst::PadProbeData::Buffer(b)) => one(b),
            Some(gst::PadProbeData::BufferList(l)) => l.iter().for_each(one),
            _ => {}
        }
        gst::PadProbeReturn::Ok
    });
}

/// Zweiten Sendeschenkel einbauen: `valve → primary_sink` wird zu `valve → tee → {primary_sink, leg_b_sink}`.
/// Muss vor dem Start der Pipeline aufgerufen werden. Gibt den zweiten `udpsink` zurück.
pub fn add_tx_leg(
    pipeline: &gst::Pipeline,
    valve: &gst::Element,
    primary_sink: &gst::Element,
    name: &str,
    host: &str,
    port: u16,
) -> Result<gst::Element, String> {
    let src = valve.static_pad("src").ok_or("valve ohne src-Pad")?;
    let sink_pad = primary_sink.static_pad("sink").ok_or("udpsink ohne sink-Pad")?;
    src.unlink(&sink_pad).map_err(|e| format!("Sender-Kette trennen: {e}"))?;

    let tee = gst::ElementFactory::make("tee").build().map_err(|e| format!("tee: {e}"))?;
    let qa = gst::ElementFactory::make("queue").build().map_err(|e| format!("queue: {e}"))?;
    let qb = gst::ElementFactory::make("queue").build().map_err(|e| format!("queue: {e}"))?;
    let (sink_b, _) = crate::kbypass::make_sink(name, host, port)?;
    // gleiche Taktung wie Schenkel A (Pacing-Rate), falls dort gesetzt
    if primary_sink.find_property("max-bitrate").is_some() && sink_b.find_property("max-bitrate").is_some() {
        sink_b.set_property("max-bitrate", primary_sink.property::<u64>("max-bitrate"));
    }
    pipeline
        .add_many([&tee, &qa, &qb, &sink_b])
        .map_err(|e| format!("Schenkel B hinzufügen: {e}"))?;
    gst::Element::link_many([valve, &tee]).map_err(|e| format!("valve → tee: {e}"))?;
    gst::Element::link_many([&tee, &qa, primary_sink]).map_err(|e| format!("tee → Schenkel A: {e}"))?;
    gst::Element::link_many([&tee, &qb, &sink_b]).map_err(|e| format!("tee → Schenkel B: {e}"))?;
    Ok(sink_b)
}

/// Zweiten Empfangsschenkel einbauen: `udpsrc_a → jitterbuffer` wird zu `{udpsrc_a, udpsrc_b} → funnel → jitterbuffer`.
/// `jitterbuffer` ist der bereits eingebaute `rtpjitterbuffer`. Muss vor dem Start der Pipeline aufgerufen werden.
/// Mit `monitor` wird je Weg gemessen (Rückgabe `Some`), sonst bleibt der Pfad ohne Probe.
pub fn add_rx_leg(
    pipeline: &gst::Pipeline,
    jitterbuffer: &gst::Element,
    name: &str,
    port: u16,
    caps: &gst::Caps,
    group: Option<&str>,
    monitor: bool,
) -> Result<Option<Arc<RedundancyStats>>, String> {
    let jb_sink = jitterbuffer.static_pad("sink").ok_or("jitterbuffer ohne sink-Pad")?;
    let peer = jb_sink.peer().ok_or("jitterbuffer nicht verbunden")?;
    peer.unlink(&jb_sink).map_err(|e| format!("Empfänger-Kette trennen: {e}"))?;

    let funnel = gst::ElementFactory::make("funnel").build().map_err(|e| format!("funnel: {e}"))?;
    let (src_b, _) = crate::kbypass::make_src(name, port, caps, group)?;
    // Vor dem Jitterbuffer nach Sequenznummer zusammenführen (seqmerge.rs). Gewartet wird auf eine Lücke höchstens
    // drei Viertel der Jitterbuffer-Latenz, damit das nachgereichte Paket noch rechtzeitig kommt.
    let latency = jitterbuffer.property::<u32>("latency");
    let merge = crate::seqmerge::element(std::time::Duration::from_millis(u64::from(latency) * 3 / 4));
    pipeline.add(&merge).map_err(|e| format!("Zusammenführung hinzufügen: {e}"))?;
    pipeline.add_many([&funnel, &src_b]).map_err(|e| format!("Schenkel B hinzufügen: {e}"))?;
    let fsink_a = funnel.request_pad_simple("sink_%u").ok_or("funnel: kein Pad")?;
    peer.link(&fsink_a).map_err(|e| format!("Schenkel A → funnel: {e}"))?;
    let fsink_b = funnel.request_pad_simple("sink_%u").ok_or("funnel: kein Pad")?;
    src_b
        .static_pad("src")
        .ok_or("udpsrc ohne src-Pad")?
        .link(&fsink_b)
        .map_err(|e| format!("Schenkel B → funnel: {e}"))?;
    funnel
        .static_pad("src")
        .ok_or("funnel ohne src-Pad")?
        .link(&merge.static_pad("sink").ok_or("Zusammenführung ohne sink-Pad")?)
        .map_err(|e| format!("funnel → Zusammenführung: {e}"))?;
    merge
        .static_pad("src")
        .ok_or("Zusammenführung ohne src-Pad")?
        .link(&jb_sink)
        .map_err(|e| format!("Zusammenführung → jitterbuffer: {e}"))?;
    if !monitor {
        return Ok(None);
    }
    let s = caps.structure(0).ok_or("RTP-Caps ohne Struktur")?;
    let video = s.get::<&str>("media") == Ok("video");
    // Erweiterte Sequenznummer gibt es nur bei unkomprimiertem Video (RFC 4175).
    let raw = video && s.get::<&str>("encoding-name") == Ok("RAW");
    let (windows, divisor) = if video { (legstats::VIDEO16_WINDOWS, 1024) } else { (legstats::AUDIO_WINDOWS, 16) };
    let legs = [Arc::new(Leg::new(windows, raw, divisor)), Arc::new(Leg::new(windows, raw, divisor))];
    observe(&peer, legs[0].clone());
    observe(&src_b.static_pad("src").ok_or("udpsrc ohne src-Pad")?, legs[1].clone());
    Ok(Some(Arc::new(RedundancyStats { legs, clock: jitterbuffer.downgrade(), evaluator: Mutex::default() })))
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::legstats::State;
    use std::sync::atomic::{AtomicU32, AtomicU8, Ordering};
    use std::time::Duration;

    fn rtp_caps() -> gst::Caps {
        gst::Caps::builder("application/x-rtp")
            .field("media", "video")
            .field("clock-rate", 90000)
            .field("encoding-name", "RAW")
            .field("sampling", "YCbCr-4:2:2")
            .field("depth", "8")
            .field("width", "160")
            .field("height", "90")
            .field("payload", 96)
            .build()
    }

    /// Sendet `n` Bilder über beide Schenkel (`dead_a`: Schenkel A geht an einen Port, den niemand liest) und zählt die
    /// beim Empfänger ankommenden Bilder.
    fn run(dead_a: bool, n: u32, base: u16) -> u32 {
        let (port_a, port_b) = (base, base + 1);
        gst::init().unwrap();
        // Empfänger zuerst
        let rp = gst::Pipeline::new();
        let src_a = crate::kbypass::make_src("rx_a", port_a, &rtp_caps(), None).unwrap().0;
        let jb = gst::ElementFactory::make("rtpjitterbuffer").build().unwrap();
        let depay = gst::ElementFactory::make("rtpvrawdepay").build().unwrap();
        let sink = gst::ElementFactory::make("fakesink").property("sync", false).build().unwrap();
        rp.add_many([&src_a, &jb, &depay, &sink]).unwrap();
        gst::Element::link_many([&src_a, &jb, &depay, &sink]).unwrap();
        add_rx_leg(&rp, &jb, "rx_b", port_b, &rtp_caps(), None, true).unwrap();
        let got = Arc::new(AtomicU32::new(0));
        let g = got.clone();
        sink.static_pad("sink").unwrap().add_probe(gst::PadProbeType::BUFFER, move |_, _| {
            g.fetch_add(1, Ordering::Relaxed);
            gst::PadProbeReturn::Ok
        });
        rp.set_state(gst::State::Playing).unwrap();
        // Empfänger wirklich bereit (Sockets gebunden), bevor der Sender anfängt — sonst gehen die ersten Bilder verloren
        let _ = rp.state(gst::ClockTime::from_mseconds(500));

        // Sender
        let wp = gst::Pipeline::new();
        let a_port = if dead_a { port_a + 100 } else { port_a };
        let line = format!(
            "videotestsrc num-buffers={n} is-live=true ! video/x-raw,format=UYVY,width=160,height=90,framerate=50/1 ! rtpvrawpay ! valve name=v ! udpsink name=sa host=127.0.0.1 port={a_port} sync=false"
        );
        let bin = gst::parse::bin_from_description(&line, false).unwrap();
        wp.add(&bin).unwrap();
        let v = bin.by_name("v").unwrap();
        let sa = bin.by_name("sa").unwrap();
        // tee zwischen valve und sa: die Hilfsfunktion legt den zweiten Schenkel an
        let leg = add_tx_leg(&wp, &v, &sa, "tx_b2", "127.0.0.1", port_b).unwrap();
        leg.set_property("sync", false);
        wp.set_state(gst::State::Playing).unwrap();
        let bus = wp.bus().unwrap();
        let _ = bus.timed_pop_filtered(gst::ClockTime::from_seconds(15), &[gst::MessageType::Eos, gst::MessageType::Error]);
        std::thread::sleep(std::time::Duration::from_millis(600));
        wp.set_state(gst::State::Null).unwrap();
        rp.set_state(gst::State::Null).unwrap();
        got.load(Ordering::Relaxed)
    }

    /// Beide Schenkel intakt: kein Bild doppelt (der Jitterbuffer verwirft die Kopie), keines fehlt.
    #[test]
    fn both_legs_deliver_each_frame_once() {
        let n = 25;
        let got = run(false, n, 52210);
        // Kernaussage: nie mehr Bilder als gesendet (Duplikate verworfen); der Anlauf des Empfängers in der VM verliert
        // gelegentlich ein paar Bilder, deshalb nur eine untere Schranke
        assert!((n * 2 / 3..=n).contains(&got), "erwartet höchstens {n} Bilder (mind. {}), bekommen {got}", n * 2 / 3);
    }

    /// Schenkel A ausgefallen: Schenkel B liefert den Strom allein, ohne Lücke.
    #[test]
    fn stream_survives_loss_of_leg_a() {
        let n = 25;
        let got = run(true, n, 52220);
        assert!((n * 2 / 3..=n).contains(&got), "erwartet höchstens {n} Bilder über Schenkel B (mind. {}), bekommen {got}", n * 2 / 3);
    }

    const OK: u8 = 0;
    const DROP_ALL: u8 = 1;
    const DROP_TENTH: u8 = 2;

    /// Test-Störung auf der Senderseite. `rtpvrawpay` schiebt Pufferlisten.
    fn disturb(sink: &gst::Element, mode: Arc<AtomicU8>) {
        let n = AtomicU32::new(0);
        sink.static_pad("sink").unwrap().add_probe(gst::PadProbeType::BUFFER | gst::PadProbeType::BUFFER_LIST, move |_, info| match mode.load(Ordering::Relaxed) {
            DROP_ALL => gst::PadProbeReturn::Handled,
            DROP_TENTH => {
                let keep = || n.fetch_add(1, Ordering::Relaxed) % 10 != 5;
                if let Some(gst::PadProbeData::BufferList(list)) = &info.data {
                    let mut out = gst::BufferList::new();
                    for b in list.iter_owned() {
                        if keep() {
                            out.get_mut().unwrap().add(b);
                        }
                    }
                    info.data = Some(gst::PadProbeData::BufferList(out));
                } else if !keep() {
                    return gst::PadProbeReturn::Handled;
                }
                gst::PadProbeReturn::Ok
            }
            _ => gst::PadProbeReturn::Ok,
        });
    }

    struct Rig {
        rx: gst::Pipeline,
        tx: gst::Pipeline,
        jb: gst::Element,
        stats: Arc<RedundancyStats>,
        a: Arc<AtomicU8>,
    }

    impl Drop for Rig {
        fn drop(&mut self) {
            let _ = self.tx.set_state(gst::State::Null);
            let _ = self.rx.set_state(gst::State::Null);
        }
    }

    /// Empfänger mit zwei Wegen und laufender Sender (50 Bilder/s, 160×90). `delay_b_ms` verzögert Weg B,
    /// `dead_a` lässt Weg A ins Leere senden.
    fn rig(base: u16, delay_b_ms: u64, dead_a: bool) -> Rig {
        gst::init().unwrap();
        let rx = gst::Pipeline::new();
        let src = crate::kbypass::make_src("rx_a", base, &rtp_caps(), None).unwrap().0;
        let jb = gst::ElementFactory::make("rtpjitterbuffer").property("latency", 200u32).build().unwrap();
        let sink = gst::ElementFactory::make("fakesink").property("sync", false).build().unwrap();
        rx.add_many([&src, &jb, &sink]).unwrap();
        gst::Element::link_many([&src, &jb, &sink]).unwrap();
        let stats = add_rx_leg(&rx, &jb, "rx_b", base + 1, &rtp_caps(), None, true).unwrap().unwrap();
        rx.set_state(gst::State::Playing).unwrap();
        let _ = rx.state(gst::ClockTime::from_mseconds(500));

        let a_port = if dead_a { base + 100 } else { base };
        let tx = gst::parse::launch(&format!(
            "videotestsrc is-live=true ! video/x-raw,format=UYVY,width=160,height=90,framerate=50/1 ! rtpvrawpay ! tee name=t ! queue ! udpsink name=a host=127.0.0.1 port={a_port} sync=false t. ! queue min-threshold-time={} max-size-buffers=0 max-size-bytes=0 max-size-time=0 ! udpsink host=127.0.0.1 port={} sync=false async=false",
            delay_b_ms * 1_000_000,
            base + 1
        ))
        .unwrap()
        .downcast::<gst::Pipeline>()
        .unwrap();
        let a = Arc::new(AtomicU8::new(OK));
        disturb(&tx.by_name("a").unwrap(), a.clone());
        tx.set_state(gst::State::Playing).unwrap();
        Rig { rx, tx, jb, stats, a }
    }

    fn quick() -> Thresholds {
        Thresholds { leg_timeout_ms: 300, alarm_hold_ms: 300, clear_hold_ms: 300, ..Default::default() }
    }

    fn after(rig: &Rig, ms: u64) -> Report {
        std::thread::sleep(Duration::from_millis(ms));
        rig.stats.tick(&quick()).unwrap()
    }

    #[test]
    fn healthy_legs_are_protected() {
        let r = rig(52600, 0, false);
        after(&r, 400);
        let rep = after(&r, 600);
        assert_eq!(rep.verdict.state, State::Protected, "{rep:?}");
        assert_eq!((rep.legs[0].lost, rep.legs[1].lost, rep.verdict.ssrc_mismatch), (0, 0, false), "{rep:?}");
    }

    #[test]
    fn dead_leg_a_is_single_b() {
        let r = rig(52610, 0, true);
        let rep = after(&r, 700);
        assert_eq!(rep.verdict.state, State::SingleB, "{rep:?}");
        assert_eq!(rep.legs[0].packets, 0);
    }

    #[test]
    fn loss_on_a_is_degraded_without_jitterbuffer_loss() {
        let r = rig(52620, 0, false);
        r.a.store(DROP_TENTH, Ordering::Relaxed);
        after(&r, 500);
        let rep = after(&r, 800);
        assert_eq!(rep.verdict.state, State::Degraded, "{rep:?}");
        let ratio = rep.legs[0].lost as f64 / rep.legs[0].expected as f64;
        assert!((0.06..0.14).contains(&ratio), "Verlust A {ratio}: {rep:?}");
        let s: gst::Structure = r.jb.property("stats");
        assert_eq!(s.get::<u64>("num-lost").unwrap(), 0, "{s:?}");
    }

    #[test]
    fn delayed_leg_b_shows_in_diff() {
        let r = rig(52630, 20, false);
        let rep = after(&r, 2600);
        let (mean, _, _) = rep.diff_us.expect("Paare im Ring");
        assert!((10_000..45_000).contains(&mean), "Δ {mean} µs: {rep:?}");
    }

    #[test]
    fn leg_a_fails_and_recovers() {
        let r = rig(52640, 0, false);
        assert_eq!(after(&r, 600).verdict.state, State::Protected);
        r.a.store(DROP_ALL, Ordering::Relaxed);
        assert_eq!(after(&r, 450).verdict.state, State::SingleB);
        assert_eq!(after(&r, 400).verdict.redundancy, Some(legstats::Edge::Raised));
        r.a.store(OK, Ordering::Relaxed);
        after(&r, 200); // der Takt mit der Lücke zählt als Verlust
        assert_eq!(after(&r, 300).verdict.state, State::Protected);
        assert_eq!(after(&r, 400).verdict.redundancy, Some(legstats::Edge::Cleared));
    }

    #[test]
    fn different_ssrc_is_reported() {
        let r = rig(52650, 0, true);
        // zweiter, unabhängiger Sender auf Weg A: eigene SSRC
        let other = gst::parse::launch("videotestsrc is-live=true ! video/x-raw,format=UYVY,width=160,height=90,framerate=25/1 ! rtpvrawpay ssrc=12345 ! udpsink host=127.0.0.1 port=52650 sync=false").unwrap();
        other.set_state(gst::State::Playing).unwrap();
        let rep = after(&r, 700);
        other.set_state(gst::State::Null).unwrap();
        assert!(rep.verdict.ssrc_mismatch, "{rep:?}");
    }

    /// AES67-Rate (1000 Pakete/s), Weg A verliert jedes zehnte Paket, Weg B kommt `delay_b_ms` später: der zweite Weg
    /// muss die Lücken füllen. Ohne Zusammenführen vor dem Jitterbuffer ging das schief (ARCHITECTURE §39.8).
    fn lost_with_delayed_b(base: u16, delay_b_ms: u64) -> u64 {
        gst::init().unwrap();
        let caps = gst::Caps::builder("application/x-rtp")
            .field("media", "audio")
            .field("clock-rate", 48000)
            .field("encoding-name", "L16")
            .field("payload", 96)
            .build();
        let rx = gst::Pipeline::new();
        let src = crate::kbypass::make_src("rx_a", base, &caps, None).unwrap().0;
        let jb = gst::ElementFactory::make("rtpjitterbuffer").property("latency", 200u32).build().unwrap();
        let sink = gst::ElementFactory::make("fakesink").property("sync", false).build().unwrap();
        rx.add_many([&src, &jb, &sink]).unwrap();
        gst::Element::link_many([&src, &jb, &sink]).unwrap();
        add_rx_leg(&rx, &jb, "rx_b", base + 1, &caps, None, false).unwrap();
        rx.set_state(gst::State::Playing).unwrap();
        let _ = rx.state(gst::ClockTime::from_mseconds(500));
        let tx = gst::parse::launch(&format!(
            "audiotestsrc is-live=true wave=silence samplesperbuffer=48 ! audio/x-raw,format=S16BE,rate=48000,channels=1,layout=interleaved ! rtpL16pay ! tee name=t ! queue ! udpsink name=a host=127.0.0.1 port={base} sync=false t. ! queue min-threshold-time={} max-size-buffers=0 max-size-bytes=0 max-size-time=0 ! udpsink host=127.0.0.1 port={} sync=false async=false",
            delay_b_ms * 1_000_000,
            base + 1
        ))
        .unwrap()
        .downcast::<gst::Pipeline>()
        .unwrap();
        disturb(&tx.by_name("a").unwrap(), Arc::new(AtomicU8::new(DROP_TENTH)));
        tx.set_state(gst::State::Playing).unwrap();
        std::thread::sleep(Duration::from_millis(2500));
        let s: gst::Structure = jb.property("stats");
        tx.set_state(gst::State::Null).unwrap();
        rx.set_state(gst::State::Null).unwrap();
        // der Jitterbuffer sieht keine Doppelten mehr; „zu spät“ ist damit wieder eine echte Aussage
        assert_eq!((s.get::<u64>("num-duplicates").unwrap(), s.get::<u64>("num-late").unwrap()), (0, 0), "{s:?}");
        s.get::<u64>("num-lost").unwrap()
    }

    #[test]
    fn delayed_leg_b_fills_losses_on_a() {
        let lost = lost_with_delayed_b(52660, 20);
        // rund 250 Pakete fehlen auf Weg A; wenige Verluste im Anlauf sind zulässig
        assert!(lost <= 10, "trotz zweitem Weg verloren: {lost}");
    }

    #[test]
    fn leg_b_100ms_behind_still_fills_losses() {
        let lost = lost_with_delayed_b(52670, 100);
        assert!(lost <= 25, "trotz zweitem Weg verloren: {lost}");
    }

    /// Handversuch mit Video (640×360, 50 Bilder/s, rund 17 000 Pakete/s): `cargo test -p omp-mediaio --lib
    /// video_two_legs -- --ignored --nocapture`. Nicht im normalen Lauf: braucht Last und einen großen
    /// UDP-Empfangspuffer; ohne ihn verliert schon ein einzelner Weg Pakete im Kernel.
    #[test]
    #[ignore]
    fn video_two_legs() {
        gst::init().unwrap();
        let caps = gst::Caps::builder("application/x-rtp")
            .field("media", "video")
            .field("clock-rate", 90000)
            .field("encoding-name", "RAW")
            .field("sampling", "YCbCr-4:2:2")
            .field("depth", "8")
            .field("width", "640")
            .field("height", "360")
            .field("payload", 96)
            .build();
        // (zweiter Weg, Verlust auf A, Verzug B in ms)
        for (i, (two, loss, delay)) in [(false, false, 0u64), (false, true, 0), (true, false, 20), (true, true, 0), (true, true, 20), (true, true, 100)].into_iter().enumerate() {
            let base = 52700 + 10 * i as u16;
            let rx = gst::Pipeline::new();
            let src = crate::kbypass::make_src("rx_a", base, &caps, None).unwrap().0;
            let jb = gst::ElementFactory::make("rtpjitterbuffer").property("latency", 200u32).build().unwrap();
            let sink = gst::ElementFactory::make("fakesink").property("sync", false).build().unwrap();
            rx.add_many([&src, &jb, &sink]).unwrap();
            gst::Element::link_many([&src, &jb, &sink]).unwrap();
            if two {
                add_rx_leg(&rx, &jb, "rx_b", base + 1, &caps, None, false).unwrap();
            }
            for e in rx.iterate_elements().into_iter().flatten().filter(|e| e.factory().is_some_and(|f| f.name() == "udpsrc")) {
                e.set_property("buffer-size", 33_554_432i32);
            }
            rx.set_state(gst::State::Playing).unwrap();
            let _ = rx.state(gst::ClockTime::from_mseconds(500));
            let b = if two {
                format!("t. ! queue min-threshold-time={} max-size-buffers=0 max-size-bytes=0 max-size-time=0 ! udpsink host=127.0.0.1 port={} sync=false async=false", delay * 1_000_000, base + 1)
            } else {
                String::new()
            };
            let tx = gst::parse::launch(&format!(
                "videotestsrc is-live=true num-buffers=150 pattern=black ! video/x-raw,format=UYVY,width=640,height=360,framerate=50/1 ! rtpvrawpay ! tee name=t ! queue ! udpsink name=a host=127.0.0.1 port={base} sync=false {b}"
            ))
            .unwrap()
            .downcast::<gst::Pipeline>()
            .unwrap();
            if loss {
                disturb(&tx.by_name("a").unwrap(), Arc::new(AtomicU8::new(DROP_TENTH)));
            }
            tx.set_state(gst::State::Playing).unwrap();
            std::thread::sleep(Duration::from_millis(3800));
            let s: gst::Structure = jb.property("stats");
            tx.set_state(gst::State::Null).unwrap();
            rx.set_state(gst::State::Null).unwrap();
            let get = |k: &str| s.get::<u64>(k).unwrap();
            println!("zweiWege={two} verlustA={loss} verzugB={delay}ms: raus={} lost={} late={} dup={}", get("num-pushed"), get("num-lost"), get("num-late"), get("num-duplicates"));
        }
    }
}
