//! Zwei Pipeline-Formen, je nach `Direction` (`UMSETZUNG.md` D4,
//! `ARCHITECTURE.md` §6: "Cloud-Gateway-Node bridged ST 2110 ⇄
//! SRT/RIST"). Beide bauen auf `omp_mediaio::st2110` auf, statt die
//! RTP/2110-Payload-Logik zu duplizieren:
//!
//! - **Uplink** (LAN → WAN): `St2110VideoInput` (liest einen echten
//!   ST-2110-Strom aus dem LAN) liefert `tail` (rohes Videosignal); von
//!   dort baut dieses Modul selbst weiter zu `rtpvrawpay ! srtsink` —
//!   derselbe RTP-Payload wie auf der LAN-Seite, nur über SRT statt UDP
//!   transportiert (RTP-über-SRT ist ein reales, in der
//!   Rundfunk-Branche übliches Contribution-Muster, keine Erfindung
//!   dieses Projekts).
//! - **Downlink** (WAN → LAN): `srtsrc ! rtpjitterbuffer ! rtpvrawdepay`
//!   liefert das letzte Element als `upstream` an
//!   `St2110VideoOutput::new` — reine Wiederverwendung, keine eigene
//!   Sender-Logik.
//!
//! **Bewusst nicht Teil dieser Stufe** (dokumentierter Scope, siehe
//! `docs/decisions.md` D4): dynamische IS-05-Verbindungsverwaltung für
//! die 2110-Seite (Ziel/Quelle sind Prozess-Start-Konfiguration statt
//! Laufzeit-PATCH, analog zur bewussten Vereinfachung in
//! `omp-switcher`, C7, "0 Receiver in v0") — Operator konfiguriert
//! Host/Port/SRT-URI beim Start, kein Drag&Drop auf die WAN-Seite.

use std::sync::Arc;
use std::sync::atomic::{AtomicU64, Ordering};

use gst::prelude::*;
use gstreamer as gst;
use omp_mediaio::MediaFlow;
use omp_mediaio::Output;
use omp_mediaio::st2110::{St2110VideoInput, St2110VideoOutput};

use crate::autobridge::AutoBridge;
use crate::codec::{self, Codec, EncodeParams, Raster};

/// Vorgaben, wenn nichts konfiguriert ist (bisheriges Verhalten). Jede andere Auflösung und Rate ist per
/// `OMP_SRT_GATEWAY_WIDTH/HEIGHT/FPS` möglich.
pub const DEFAULT_WIDTH: i32 = 640;
pub const DEFAULT_HEIGHT: i32 = 480;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Direction {
    /// LAN (ST 2110) → WAN (SRT).
    Uplink,
    /// WAN (SRT) → LAN (ST 2110).
    Downlink,
}

pub enum Event {
    Error(String),
}

/// Konfiguration eines Gateway-Laufs — welche Richtung, welche
/// Endpunkte. `st2110_port` ist beim Uplink der lokale Empfangsport, beim
/// Downlink der Zielport für den erzeugten 2110-Strom.
pub struct Config {
    pub direction: Direction,
    pub st2110_host: String,
    pub st2110_port: u16,
    pub srt_uri: String,
    /// Zweiter, unabhängiger SRT-Weg (`OMP_SRT_GATEWAY_SRT_URI_2`), auf beiden Seiten zu setzen: derselbe RTP-Strom geht
    /// über beide Wege, der Empfänger verwirft Doppelte im Jitterbuffer. Komprimiertes Video wird dafür in RTP verpackt.
    pub srt_uri2: Option<String>,
    /// Bildraster des ST-2110-Stroms und des SRT-Videos (beliebig, s. `codec::Raster`).
    pub raster: Raster,
    /// `raw` = RTP-Rohvideo über SRT, sonst komprimiert als MPEG-TS über SRT (s. `codec`).
    pub codec: Codec,
    /// Zieldatenrate komprimierter Ströme in kbit/s; 0 = automatisch aus dem Raster.
    pub bitrate_kbps: u32,
    /// 10 Bit (nur komprimiert: H.264 High 10 / HEVC Main 10).
    pub ten_bit: bool,
    /// Raster automatisch aus dem ankommenden Strom (nur Downlink + komprimiert, `OMP_SRT_GATEWAY_RASTER=auto`).
    pub auto_raster: bool,
}

/// Der jeweils eine 2110-Endpunkt, den diese Richtung tatsächlich betreibt
/// (Uplink liest 2110, Downlink schreibt 2110) — gehalten, damit sein
/// `has_flowed()` (`omp_mediaio::MediaFlow`) nach Prozess-Start weiter
/// abfragbar bleibt (ARCHITECTURE.md §5 Punkt 6, UMSETZUNG.md D5-prep-2);
/// würde sonst mit dem Rückgabewert von `build_uplink`/`build_downlink`
/// verworfen, obwohl die zugehörigen Pipeline-Elemente weiterlaufen.
/// Trägt zusätzlich die `srtsink`/`srtsrc`-Elemente (+ bei Downlink den
/// separaten `rtpjitterbuffer`) für den BCP-008-Monitor-Tick (`main.rs`,
/// `docs/decisions.md` BCP-008-Nachtrag) — echte SRT-/RTP-Statistiken
/// statt erfundener Werte.
enum ActiveEndpoint {
    Uplink { input: St2110VideoInput, srtsink: gst::Element },
    Downlink { output: DownlinkOutput, srtsrc: gst::Element, jitterbuffer: Option<gst::Element> },
}

/// Der 2110-Ausgang des Downlinks: fest gebaut oder (Raster automatisch) erst beim ersten Bild.
enum DownlinkOutput {
    Fixed(St2110VideoOutput),
    Auto(Arc<AutoBridge>),
}

impl DownlinkOutput {
    fn has_flowed(&self) -> bool {
        match self {
            DownlinkOutput::Fixed(o) => o.has_flowed(),
            DownlinkOutput::Auto(b) => b.has_flowed(),
        }
    }
}

impl ActiveEndpoint {
    fn has_flowed(&self) -> bool {
        match self {
            ActiveEndpoint::Uplink { input, .. } => input.has_flowed(),
            ActiveEndpoint::Downlink { output, .. } => output.has_flowed(),
        }
    }
}

pub struct PipelineHandle {
    pipeline: gst::Pipeline,
    endpoint: ActiveEndpoint,
}

fn u64_field(structure: &gst::Structure, name: &str) -> u64 {
    structure.get::<u64>(name).unwrap_or(0)
}

fn i32_field(structure: &gst::Structure, name: &str) -> i32 {
    structure.get::<i32>(name).unwrap_or(0)
}

impl PipelineHandle {
    pub fn shutdown(&self) {
        let _ = self.pipeline.set_state(gst::State::Null);
        if let ActiveEndpoint::Downlink { output: DownlinkOutput::Auto(b), .. } = &self.endpoint {
            b.shutdown();
        }
    }

    /// Bei automatischem Raster: das zuletzt erkannte Raster als Text (z. B. "1920x1080@25/1"), sonst `None`.
    pub fn detected_raster(&self) -> Option<String> {
        match &self.endpoint {
            ActiveEndpoint::Downlink { output: DownlinkOutput::Auto(b), .. } => b.current().map(|(w, h, n, d)| format!("{w}x{h}@{n}/{d}")),
            _ => None,
        }
    }

    /// "media-ready" (ARCHITECTURE.md §5 Punkt 6): ob der 2110-Endpunkt
    /// dieser Richtung bereits mindestens einen echten Buffer
    /// gesendet/empfangen hat.
    pub fn media_ready(&self) -> bool {
        self.endpoint.has_flowed()
    }

    /// Nur bei `Direction::Uplink` `Some` — echte SRT-Sendestatistik aus
    /// `srtsink`s `stats`-Property (`bytes_sent_total`,
    /// `packets_sent_lost`, `packets_retransmitted`; live per
    /// `gst-inspect-1.0`/Testpipeline geprüfte Feldnamen des GStreamer-
    /// SRT-Plugins, nicht geraten — die einzelnen Caller-Substrukturen
    /// (`callers`-`GValueArray`, nur bei `srtsrc` im Listener-Modus
    /// relevant) bleiben bewusst unberücksichtigt, s. `main.rs`s
    /// Monitor-Tick-Doku zur Kosten/Nutzen-Abwägung).
    pub fn srt_send_stats(&self) -> Option<(u64, i32, i32)> {
        match &self.endpoint {
            ActiveEndpoint::Uplink { srtsink, .. } => {
                let stats = srtsink.property::<gst::Structure>("stats");
                Some((
                    u64_field(&stats, "bytes-sent-total"),
                    i32_field(&stats, "packets-sent-lost"),
                    i32_field(&stats, "packets-retransmitted"),
                ))
            }
            ActiveEndpoint::Downlink { .. } => None,
        }
    }

    /// Nur bei `Direction::Downlink` `Some` — `bytes-received-total` aus
    /// `srtsrc`s `stats`-Property (Top-Level-Feld, s. `srt_send_stats`-
    /// Doku zur bewusst ausgeklammerten Caller-Liste).
    pub fn srt_receive_bytes_total(&self) -> Option<u64> {
        match &self.endpoint {
            ActiveEndpoint::Downlink { srtsrc, .. } => {
                let stats = srtsrc.property::<gst::Structure>("stats");
                Some(u64_field(&stats, "bytes-received-total"))
            }
            ActiveEndpoint::Uplink { .. } => None,
        }
    }

    /// Der lokal (nicht über SRT) inspizierbare RTP-Jitterbuffer dieser
    /// Richtung: bei Uplink der von `St2110VideoInput` (LAN-Empfang, vor
    /// dem SRT-Versand — BCP-008 `essenceStatus`), bei Downlink der
    /// separate, zwischen `srtsrc` und dem Depayloader sitzende (nach
    /// dem SRT-Empfang, vor der lokalen 2110-Ausgabe — `connectionStatus`).
    pub fn local_jitterbuffer_stats(&self) -> (u64, u64) {
        match &self.endpoint {
            ActiveEndpoint::Uplink { input, .. } => input.jitterbuffer_stats(),
            ActiveEndpoint::Downlink { jitterbuffer: Some(jb), .. } => {
                let stats = jb.property::<gst::Structure>("stats");
                (u64_field(&stats, "num-lost"), u64_field(&stats, "num-late"))
            }
            // komprimiert (MPEG-TS): kein RTP-Jitterbuffer; Verluste meldet die SRT-Statistik
            ActiveEndpoint::Downlink { jitterbuffer: None, .. } => (0, 0),
        }
    }
}

/// Baut und startet die Pipeline für `cfg.direction`, meldet
/// Bus-Fehler über `events` (gleiches Muster wie `omp-source`/`playout`:
/// ein Hintergrund-Thread beobachtet den GStreamer-Bus, damit ein
/// Pipeline-Fehler als NATS-Alarm sichtbar wird statt den Prozess still
/// hängen zu lassen).
pub fn build(
    cfg: &Config,
    events: tokio::sync::mpsc::UnboundedSender<Event>,
    heartbeat: Arc<AtomicU64>,
) -> Result<PipelineHandle, String> {
    gst::init().map_err(|e| format!("gst::init: {e}"))?;
    let pipeline = gst::Pipeline::new();

    let endpoint = match cfg.direction {
        Direction::Uplink => {
            let (input, srtsink) = build_uplink(&pipeline, cfg)?;
            ActiveEndpoint::Uplink { input, srtsink }
        }
        Direction::Downlink => {
            let (output, srtsrc, jitterbuffer) = build_downlink(&pipeline, cfg)?;
            ActiveEndpoint::Downlink { output, srtsrc, jitterbuffer }
        }
    };

    let bus = pipeline.bus().expect("pipeline always has a bus");
    let pipeline_weak = pipeline.downgrade();
    std::thread::spawn(move || {
        // Umgestellt von `bus.iter_timed(ClockTime::NONE)` (blockiert
        // unbegrenzt bis zur nächsten Nachricht) auf eine 1s-Poll-
        // Schleife — omp_node_sdk::liveness::LivenessMonitor
        // (docs/decisions.md Nachtrag 130/131) braucht einen Tick auch
        // während einer ruhigen, gesunden Pipeline ohne Bus-Traffic;
        // dieselbe `timed_pop`-Poll-Kadenz wie z. B. `omp-source::
        // pipeline::poll_error`, funktional unverändert (Error/Eos wie
        // zuvor behandelt, nur ohne unbegrenztes Blockieren dazwischen).
        loop {
            heartbeat.fetch_add(1, Ordering::Relaxed);
            if let Some(msg) = bus.timed_pop(gst::ClockTime::from_seconds(1)) {
                use gst::MessageView;
                match msg.view() {
                    MessageView::Error(err) => {
                        let _ = events.send(Event::Error(format!(
                            "{} ({})",
                            err.error(),
                            err.debug().unwrap_or_default()
                        )));
                    }
                    MessageView::Eos(_) => break,
                    _ => {}
                }
            }
            if pipeline_weak.upgrade().is_none() {
                break;
            }
        }
    });

    pipeline
        .set_state(gst::State::Playing)
        .map_err(|e| format!("pipeline playing: {e}"))?;

    Ok(PipelineHandle { pipeline, endpoint })
}

fn build_uplink(pipeline: &gst::Pipeline, cfg: &Config) -> Result<(St2110VideoInput, gst::Element), String> {
    let r = cfg.raster;
    let input = St2110VideoInput::new(pipeline, cfg.st2110_port, r.width, r.height, r.fps_n, r.fps_d, None)?;

    let tail = if cfg.codec == Codec::Raw {
        let payloader = gst::ElementFactory::make("rtpvrawpay")
            .build()
            .map_err(|e| format!("rtpvrawpay: {e}"))?;
        pipeline.add(&payloader).map_err(|e| format!("add uplink elements: {e}"))?;
        input.tail.link(&payloader).map_err(|e| format!("link uplink chain: {e}"))?;
        payloader
    } else {
        let bitrate = if cfg.bitrate_kbps > 0 { cfg.bitrate_kbps } else { r.auto_bitrate_kbps(cfg.codec) };
        let chain = codec::encode_chain(cfg.codec, EncodeParams { bitrate_kbps: bitrate, ten_bit: cfg.ten_bit, fps: r.fps().round() as i32 })?;
        pipeline.add_many(chain.iter()).map_err(|e| format!("add encode chain: {e}"))?;
        let mut all: Vec<&gst::Element> = vec![&input.tail];
        all.extend(chain.iter());
        gst::Element::link_many(all).map_err(|e| format!("link uplink chain: {e}"))?;
        chain.last().cloned().ok_or("leere Encoderkette")?
    };
    let srtsink = link_srt_sinks(pipeline, &tail, cfg)?;
    Ok((input, srtsink))
}

/// Hängt an `tail` den SRT-Versand: ein Weg direkt, zwei Wege über `tee` (komprimiert: zuvor MPEG-TS in RTP, RFC 2250).
/// Rückgabe: der Sender des ersten Wegs (für die Statistik).
pub(crate) fn link_srt_sinks(pipeline: &gst::Pipeline, tail: &gst::Element, cfg: &Config) -> Result<gst::Element, String> {
    let sink = |uri: &str| {
        gst::ElementFactory::make("srtsink").property("uri", uri).build().map_err(|e| format!("srtsink: {e}"))
    };
    let first = sink(&cfg.srt_uri)?;
    pipeline.add(&first).map_err(|e| format!("add srtsink: {e}"))?;
    let Some(uri2) = cfg.srt_uri2.as_deref() else {
        tail.link(&first).map_err(|e| format!("link uplink chain: {e}"))?;
        return Ok(first);
    };
    let second = sink(uri2)?;
    pipeline.add(&second).map_err(|e| format!("add srtsink 2: {e}"))?;
    let mut head = tail.clone();
    if cfg.codec != Codec::Raw {
        let pay = gst::ElementFactory::make("rtpmp2tpay").build().map_err(|e| format!("rtpmp2tpay: {e}"))?;
        pipeline.add(&pay).map_err(|e| format!("add rtpmp2tpay: {e}"))?;
        head.link(&pay).map_err(|e| format!("link rtpmp2tpay: {e}"))?;
        head = pay;
    }
    let tee = gst::ElementFactory::make("tee").build().map_err(|e| format!("tee: {e}"))?;
    pipeline.add(&tee).map_err(|e| format!("add tee: {e}"))?;
    head.link(&tee).map_err(|e| format!("link tee: {e}"))?;
    for s in [&first, &second] {
        // Ein Weg ohne Gegenstelle darf den anderen nicht anhalten.
        s.set_property("wait-for-connection", false);
        s.set_property("async", false);
        let queue = gst::ElementFactory::make("queue")
            .property_from_str("leaky", "downstream")
            .property("max-size-time", 200_000_000u64)
            .property("max-size-buffers", 0u32)
            .property("max-size-bytes", 0u32)
            .build()
            .map_err(|e| format!("queue: {e}"))?;
        pipeline.add(&queue).map_err(|e| format!("add queue: {e}"))?;
        gst::Element::link_many([&tee, &queue, s]).map_err(|e| format!("link uplink path: {e}"))?;
    }
    Ok(first)
}

/// Empfang: ein Weg liefert den Strom direkt, zwei Wege laufen in einem `funnel` zusammen. Rückgabe: (Quelle des ersten
/// Wegs für die Statistik, Element, an das weitergebaut wird).
pub(crate) fn srt_sources(pipeline: &gst::Pipeline, cfg: &Config) -> Result<(gst::Element, gst::Element), String> {
    let src = |uri: &str| {
        gst::ElementFactory::make("srtsrc").property("uri", uri).build().map_err(|e| format!("srtsrc: {e}"))
    };
    let first = src(&cfg.srt_uri)?;
    pipeline.add(&first).map_err(|e| format!("add srtsrc: {e}"))?;
    let Some(uri2) = cfg.srt_uri2.as_deref() else {
        return Ok((first.clone(), first));
    };
    let second = src(uri2)?;
    let funnel = gst::ElementFactory::make("funnel").build().map_err(|e| format!("funnel: {e}"))?;
    pipeline.add(&second).and_then(|()| pipeline.add(&funnel)).map_err(|e| format!("add second path: {e}"))?;
    first.link(&funnel).map_err(|e| format!("link path 1: {e}"))?;
    second.link(&funnel).map_err(|e| format!("link path 2: {e}"))?;
    Ok((first, funnel))
}

fn build_downlink(pipeline: &gst::Pipeline, cfg: &Config) -> Result<(DownlinkOutput, gst::Element, Option<gst::Element>), String> {
    let r = cfg.raster;
    let (srtsrc, head) = srt_sources(pipeline, cfg)?;

    let (upstream, jitterbuffer) = if cfg.codec == Codec::Raw {
        // RTP-Rohvideo: die Empfangskaps (RFC 4175) müssen zum Sender passen, deshalb aus dem Raster.
        let rtp_caps = gst::Caps::builder("application/x-rtp")
            .field("media", "video")
            .field("clock-rate", 90000i32)
            .field("encoding-name", "RAW")
            .field("sampling", "YCbCr-4:2:2")
            .field("depth", "8")
            .field("width", r.width.to_string())
            .field("height", r.height.to_string())
            .field("colorimetry", "BT709-2")
            .build();
        // `srtsrc` hat keine caps-Eigenschaft (liefert „ANY“): die RTP-Kaps setzt ein Filter dahinter.
        let rtp_filter = gst::ElementFactory::make("capsfilter").property("caps", &rtp_caps).build().map_err(|e| format!("capsfilter(rtp): {e}"))?;
        pipeline.add(&rtp_filter).map_err(|e| format!("add rtp caps filter: {e}"))?;
        let jitterbuffer = gst::ElementFactory::make("rtpjitterbuffer").build().map_err(|e| format!("rtpjitterbuffer: {e}"))?;
        let depayloader = gst::ElementFactory::make("rtpvrawdepay").build().map_err(|e| format!("rtpvrawdepay: {e}"))?;
        pipeline.add(&jitterbuffer).and_then(|()| pipeline.add(&depayloader)).map_err(|e| format!("add downlink elements: {e}"))?;
        gst::Element::link_many([&head, &rtp_filter, &jitterbuffer, &depayloader]).map_err(|e| format!("link downlink chain: {e}"))?;
        (depayloader, Some(jitterbuffer))
    } else {
        let (first, last) = codec::decode_chain(cfg.codec, pipeline)?;
        let jitterbuffer = if cfg.srt_uri2.is_some() {
            let caps = gst::Caps::builder("application/x-rtp").field("media", "video").field("clock-rate", 90000i32).field("encoding-name", "MP2T").build();
            let filter = gst::ElementFactory::make("capsfilter").property("caps", &caps).build().map_err(|e| format!("capsfilter(mp2t): {e}"))?;
            let jb = gst::ElementFactory::make("rtpjitterbuffer").build().map_err(|e| format!("rtpjitterbuffer: {e}"))?;
            let depay = gst::ElementFactory::make("rtpmp2tdepay").build().map_err(|e| format!("rtpmp2tdepay: {e}"))?;
            pipeline.add_many([&filter, &jb, &depay]).map_err(|e| format!("add downlink elements: {e}"))?;
            gst::Element::link_many([&head, &filter, &jb, &depay, &first]).map_err(|e| format!("link downlink chain: {e}"))?;
            Some(jb)
        } else {
            head.link(&first).map_err(|e| format!("link downlink chain: {e}"))?;
            None
        };
        (last, jitterbuffer)
    };

    if cfg.auto_raster {
        if cfg.codec == Codec::Raw {
            return Err("Automatisches Raster gilt nur für komprimiertes Video (h264/hevc); bei Rohvideo steht das Raster im RTP-Strom nicht fest".to_string());
        }
        let bridge = AutoBridge::new(&cfg.st2110_host, cfg.st2110_port, (r.fps_n, r.fps_d));
        bridge.attach(pipeline, &upstream)?;
        return Ok((DownlinkOutput::Auto(bridge), srtsrc, jitterbuffer));
    }
    let output = St2110VideoOutput::new(pipeline, &upstream, &cfg.st2110_host, cfg.st2110_port, r.width, r.height, r.fps_n, r.fps_d)?;
    output.set_active(true);
    Ok((DownlinkOutput::Fixed(output), srtsrc, jitterbuffer))
}

#[cfg(test)]
mod dual_path_tests {
    use super::*;
    use std::sync::atomic::AtomicUsize;

    fn cfg(uri: String, uri2: String, direction: Direction) -> Config {
        Config { direction, st2110_host: String::new(), st2110_port: 0, srt_uri: uri, srt_uri2: Some(uri2), raster: Raster { width: 64, height: 64, fps_n: 25, fps_d: 1 }, codec: Codec::Raw, bitrate_kbps: 0, ten_bit: false, auto_raster: false }
    }

    /// Jedes RTP-Paket kommt genau einmal an, auch wenn es über beide Wege geht und ein Weg mittendrin wegfällt.
    #[test]
    fn duplicates_are_dropped_and_one_path_may_fail() {
        gst::init().unwrap();
        if gst::ElementFactory::find("srtsink").is_none() {
            eprintln!("übersprungen: kein SRT-Plugin");
            return;
        }
        let (p1, p2) = (17411, 17413);
        let uri = |p| format!("srt://127.0.0.1:{p}?mode=caller");
        let listen = |p| format!("srt://:{p}?mode=listener");

        let rx = gst::Pipeline::new();
        let (_, head) = srt_sources(&rx, &cfg(listen(p1), listen(p2), Direction::Downlink)).unwrap();
        let caps = gst::Caps::builder("application/x-rtp").field("media", "video").field("clock-rate", 90000i32).field("encoding-name", "MP2T").build();
        let filter = gst::ElementFactory::make("capsfilter").property("caps", &caps).build().unwrap();
        let jb = gst::ElementFactory::make("rtpjitterbuffer").property("latency", 100u32).build().unwrap();
        let sink = gst::ElementFactory::make("fakesink").property("sync", false).property("async", false).build().unwrap();
        rx.add_many([&filter, &jb, &sink]).unwrap();
        gst::Element::link_many([&head, &filter, &jb, &sink]).unwrap();
        let seen = Arc::new(std::sync::Mutex::new(Vec::<u16>::new()));
        let count = Arc::new(AtomicUsize::new(0));
        let (s, c) = (seen.clone(), count.clone());
        sink.static_pad("sink").unwrap().add_probe(gst::PadProbeType::BUFFER, move |_, info| {
            if let Some(buf) = info.buffer() {
                let map = buf.map_readable().unwrap();
                s.lock().unwrap().push(u16::from_be_bytes([map[2], map[3]]));
                c.fetch_add(1, Ordering::Relaxed);
            }
            gst::PadProbeReturn::Ok
        });
        rx.set_state(gst::State::Playing).unwrap();

        let tx = gst::Pipeline::new();
        let src = gst::ElementFactory::make("audiotestsrc").property("is-live", true).property("samplesperbuffer", 160i32).build().unwrap();
        let pay = gst::ElementFactory::make("rtpL16pay").build().unwrap();
        tx.add_many([&src, &pay]).unwrap();
        src.link(&pay).unwrap();
        link_srt_sinks(&tx, &pay, &cfg(uri(p1), uri(p2), Direction::Uplink)).unwrap();
        tx.set_state(gst::State::Playing).unwrap();
        std::thread::sleep(std::time::Duration::from_secs(2));
        let before = count.load(Ordering::Relaxed);
        assert!(before > 20, "nichts empfangen: {before}");
        // zweiten Weg beim Sender abreißen
        let second = tx.iterate_sinks().into_iter().flatten().find(|e| e.property::<String>("uri").contains("17413")).unwrap();
        second.set_state(gst::State::Null).unwrap();
        // Bis zu 5 s Zeit: auf einem vollen CI-Rechner kam in genau 1 s schon einmal nichts an.
        let mut after = before;
        for _ in 0..50 {
            std::thread::sleep(std::time::Duration::from_millis(100));
            after = count.load(Ordering::Relaxed);
            if after > before + 10 {
                break;
            }
        }
        assert!(after > before + 10, "Strom steht nach Ausfall eines Wegs: {before} -> {after}");
        tx.set_state(gst::State::Null).unwrap();
        rx.set_state(gst::State::Null).unwrap();
        let mut seq = seen.lock().unwrap().clone();
        let n = seq.len();
        seq.sort_unstable();
        seq.dedup();
        assert_eq!(seq.len(), n, "doppelte Pakete durchgelassen");
    }
}

#[cfg(test)]
mod dual_compressed_build_tests {
    use super::*;

    /// Beide Richtungen lassen sich mit zwei Wegen auch komprimiert aufbauen (MPEG-TS in RTP).
    #[test]
    fn compressed_dual_path_pipelines_build() {
        gst::init().unwrap();
        if ["srtsink", "rtpmp2tpay", "x264enc", "mpegtsmux"].iter().any(|e| gst::ElementFactory::find(e).is_none()) {
            eprintln!("übersprungen: Elemente fehlen");
            return;
        }
        for (direction, port) in [(Direction::Uplink, 17421), (Direction::Downlink, 17423)] {
            let cfg = Config { direction, st2110_host: "127.0.0.1".into(), st2110_port: port + 40, srt_uri: format!("srt://:{port}?mode=listener"), srt_uri2: Some(format!("srt://:{}?mode=listener", port + 1)), raster: Raster { width: 320, height: 180, fps_n: 25, fps_d: 1 }, codec: Codec::parse("h264").unwrap(), bitrate_kbps: 500, ten_bit: false, auto_raster: false };
            let (tx, _rx) = tokio::sync::mpsc::unbounded_channel();
            build(&cfg, tx, Arc::new(AtomicU64::new(0))).unwrap().shutdown();
        }
    }
}
