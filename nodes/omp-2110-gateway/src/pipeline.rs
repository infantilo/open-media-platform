//! GStreamer-Pipelines von `omp-2110-gateway` (Kapitel 19 Teil 1,
//! `docs/END-GOAL-FEATURES.md` §19.3a Punkt 4/§19.4) — zwei Richtungen,
//! **anders als `omp-srt-gateway`** (reines Protokoll-zu-Protokoll-
//! Gateway, kein MXL-Bezug) berührt hier genau eine Seite den
//! OMP-internen Fabric:
//!
//! - **Ingest** (2110-Multicast → MXL-Flow): `St2110VideoInput !
//!   MxlVideoOutput`. Fix beim Prozessstart konfiguriert, kein Cue/Take
//!   (gleiche "einmal konfiguriert, dauerhaft aktiv"-Philosophie wie
//!   `omp-srt-gateway`, `main.rs`-Moduldoku dort) — ein 2110-Gateway ist
//!   wie ein Hardware-Gateway modelliert, nicht wie eine per Flow-Editor
//!   umschaltbare Quelle.
//! - **Output** (MXL-Flow → 2110-Multicast): `MxlVideoInput !
//!   St2110VideoOutput`, Quellwahl per echtem IS-05-Receiver-PATCH
//!   (gleiches Rebuild-bei-Connect-Muster wie `omp-viewer::pipeline`,
//!   nicht `omp-srt-gateway`s feste Env-Var-Konfiguration — hier ist die
//!   MXL-Seite die variable, per Flow-Editor drag&drop wählbare Seite).
//!   Ziel-Endpunkt (2110-Netzwerkadresse) bleibt fix (Env-Var), nur die
//!   MXL-Quelle ist dynamisch.
//!
//! **Audio-Ingest/-Output (D21, `UMSETZUNG.md`):** war bis dahin
//! komplett ausgeklammert ("Video-only... folgt als eigener Schritt,
//! sobald ein konkreter Bedarf für synchronisierten Video+Audio-
//! Gateway-Betrieb besteht") — der Bedarf ist jetzt AMWA IS-08 auf
//! diesem Node. Zwei unterschiedliche Kopplungsgrade, bewusst je nach
//! Richtung verschieden gewählt:
//!
//! - **Ingest:** Video- UND Audio-Zweig teilen sich EIN `gst::Pipeline`-
//!   Objekt (wie `omp-capture-card::pipeline::run_ingest`s Video+Audio-
//!   Branches) — beide sind "einmal konfiguriert, dauerhaft aktiv" (kein
//!   Reconnect-Unterschied zwischen den Essenzen), ein gemeinsamer PTP-
//!   Clock-Apply auf dieselbe Pipeline ist ohnehin die korrekte Semantik
//!   für "synchronisiert".
//! - **Output:** Video (bestehend, unverändert) und Audio (neu) bleiben
//!   ZWEI unabhängige `gst::Pipeline`-Objekte mit eigenem Connect/
//!   Disconnect-Lebenszyklus (wie `omp-aes67-gateway::pipeline::
//!   run_source`) — anders als bei `omp-capture-card` (eine einzelne SDI-
//!   Ausgangskarte kann physisch nicht "nur Ton, kein Bild" senden) ist
//!   ein ST2110-Netzwerkausgang genau das ein reales, unabhängiges
//!   Deployment-Szenario (z. B. ein reiner Audio-Embedder/-De-Embedder);
//!   "Video als Anker-Verbindung" (`omp-capture-card`s Modell) würde hier
//!   eine Hardware-Beschränkung erfinden, die es nicht gibt.
//!
//! IS-08 (`omp_node_sdk::channelmapping`, `UMSETZUNG.md` D17/D18) sitzt
//! in beiden Fällen als `audiomixmatrix` zwischen dem Audio-Eingang und
//! dessen MXL-/2110-Ausgang, exakt wie bei `omp-aes67-gateway`/
//! `omp-capture-card` (`main.rs` verdrahtet die Aktivierung).

use std::collections::BTreeMap;
use std::sync::mpsc::{Receiver, Sender};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use gst::prelude::*;
use gstreamer as gst;
use omp_mediaio::st2022_7::RedundancyStats;
use omp_mediaio::Output;
use omp_mediaio::mxl::{MxlAudioInput, MxlAudioOutput, MxlContext, MxlVideoInput, MxlVideoOutput};
use omp_mediaio::st2110::{St2110AudioInput, St2110AudioOutput, St2110VideoInput, St2110VideoOutput};
use omp_node_sdk::channelmapping::MapEntry;
use tokio::sync::mpsc::UnboundedSender;
use tokio::sync::oneshot;

pub enum Event {
    Error(String),
}

/// `channels`-große Diagonalmatrix — s. `omp-aes67-gateway::pipeline::
/// identity_matrix_value`-Doku (identische Begründung/Implementierung,
/// bewusst dupliziert statt geteilt, gleiches Prinzip wie überall sonst
/// zwischen diesen unabhängigen Gateway-Nodes).
fn identity_matrix_value(channels: i32) -> gst::Array {
    gst::Array::new((0..channels).map(|out_ch| {
        gst::Array::new((0..channels).map(move |in_ch| if in_ch == out_ch { 1.0_f64 } else { 0.0_f64 }))
    }))
}

/// S. `omp-aes67-gateway::pipeline::matrix_value_from_map`-Doku
/// (identisch: genau ein Input pro Richtung, `ChannelMapping::
/// post_activation` erzwingt das bereits serverseitig).
fn matrix_value_from_map(channels: i32, map: &BTreeMap<u32, MapEntry>) -> gst::Array {
    gst::Array::new((0..channels as u32).map(|out_ch| {
        let source_channel = map.get(&out_ch).and_then(|e| if e.input.is_some() { e.channel_index } else { None });
        gst::Array::new(
            (0..channels as u32).map(move |in_ch| if Some(in_ch) == source_channel { 1.0_f64 } else { 0.0_f64 }),
        )
    }))
}

fn build_channel_matrix(pipeline: &gst::Pipeline, upstream: &gst::Element, channels: i32) -> Result<gst::Element, String> {
    let mixmatrix = gst::ElementFactory::make("audiomixmatrix")
        .property("in-channels", channels as u32)
        .property("out-channels", channels as u32)
        .property("matrix", identity_matrix_value(channels))
        .build()
        .map_err(|e| format!("audiomixmatrix: {e}"))?;
    pipeline.add(&mixmatrix).map_err(|e| format!("add audiomixmatrix: {e}"))?;
    upstream.link(&mixmatrix).map_err(|e| format!("link to audiomixmatrix: {e}"))?;
    Ok(mixmatrix)
}

// ---------------------------------------------------------------------
// Ingest: 2110-Multicast → MXL-Flow
// ---------------------------------------------------------------------

pub struct IngestConfig {
    pub domain: String,
    pub flow_id: String,
    pub label: String,
    pub listen_port: u16,
    pub multicast_group: Option<String>,
    pub width: i32,
    pub height: i32,
    pub framerate_numerator: i32,
    pub framerate_denominator: i32,
    /// Kapitel 19 Teil 2 (opt-in, `OMP_PTP_DOMAIN`) — `None` heißt
    /// unverändertes Free-Run-Verhalten wie bisher.
    pub ptp_domain: Option<u32>,
    /// D21 (Audio-Ingest, s. Moduldoku oben).
    pub audio_flow_id: String,
    pub audio_listen_port: u16,
    pub audio_multicast_group: Option<String>,
    pub audio_sample_rate: i32,
    pub audio_channels: i32,
    /// Bittiefe des ankommenden ST-2110-20-Stroms (8 oder 10).
    pub depth: u8,
    /// Abtasttiefe des ankommenden ST-2110-30-Stroms (16 oder 24).
    pub audio_bits: u8,
    /// Halbbildstrom (oberes Halbbild zuerst): SDP-Token `interlace` bzw. `OMP_2110_GATEWAY_INTERLACED`.
    pub interlaced: bool,
}

/// Halbbild (TFF) auf dem Draht für den Ausgang und für den Ingest ohne SDP: `OMP_2110_GATEWAY_INTERLACED=1`.
/// Die Bildrate (`OMP_2110_GATEWAY_FPS_NUM/DEN`) ist dann die BILDrate (1080i50 = 25/1).
pub fn wire_interlaced() -> bool {
    std::env::var("OMP_2110_GATEWAY_INTERLACED").is_ok_and(|v| matches!(v.trim(), "1" | "true" | "yes"))
}

/// Audio auf dem Draht (Ausgang und Ingest ohne SDP): `OMP_2110_GATEWAY_AUDIO_BITS` (16|24, Standard 24) und
/// `OMP_2110_GATEWAY_AUDIO_PTIME_US` (125|250|333|1000|4000, Standard 1000 = AES67-Stufe A). Gibt `(Bits, Paketzeit µs)` zurück.
pub fn audio_wire() -> Result<(u8, u32), String> {
    let bits = match std::env::var("OMP_2110_GATEWAY_AUDIO_BITS") {
        Err(_) => 24,
        Ok(v) => match v.trim() {
            "16" => 16,
            "24" | "" => 24,
            o => return Err(format!("OMP_2110_GATEWAY_AUDIO_BITS={o:?} ungültig (16 oder 24)")),
        },
    };
    let ptime = match std::env::var("OMP_2110_GATEWAY_AUDIO_PTIME_US") {
        Err(_) => 1000,
        Ok(v) if v.trim().is_empty() => 1000,
        Ok(v) => {
            let n: u32 = v.trim().parse().map_err(|e| format!("OMP_2110_GATEWAY_AUDIO_PTIME_US: {e}"))?;
            if !omp_mediaio::st2110::AUDIO_PTIMES_US.contains(&n) {
                return Err(format!("OMP_2110_GATEWAY_AUDIO_PTIME_US={n} ungültig ({:?})", omp_mediaio::st2110::AUDIO_PTIMES_US));
            }
            n
        }
    };
    Ok((bits, ptime))
}

/// Bittiefe auf dem Draht für den Ausgang und für den Ingest ohne SDP: `OMP_2110_GATEWAY_DEPTH` (8 oder 10),
/// Standard **10** (Broadcast-Regel; 8 Bit nur für Gegenstellen, die nichts anderes annehmen).
pub fn wire_depth() -> Result<u8, String> {
    match std::env::var("OMP_2110_GATEWAY_DEPTH") {
        Err(_) => Ok(10),
        Ok(v) => match v.trim() {
            "8" => Ok(8),
            "10" | "" => Ok(10),
            other => Err(format!("OMP_2110_GATEWAY_DEPTH={other:?} ungültig (8 oder 10)")),
        },
    }
}

/// ST 2022-7 Empfang: zweiter Schenkel aus `<prefix>_B_PORT` und optional `<prefix>_B_GROUP` (z. B. Präfix
/// `OMP_2110_GATEWAY_LISTEN`, `OMP_2110_GATEWAY_AUDIO_LISTEN`). `None` = kein zweiter Schenkel.
/// `<prefix>_IFACE` (Weg A) und `<prefix>_B_IFACE` (Weg B) auf die Empfänger setzen; liefert die genannten Karten.
fn receive_ifaces(pipeline: &gst::Pipeline, prefix: &str, port: u16) -> Result<Vec<String>, String> {
    let mut out = Vec::new();
    let b_port = redundant_rx(prefix)?.map(|(p, _)| p);
    for (var, port) in [(format!("{prefix}_IFACE"), Some(port)), (format!("{prefix}_B_IFACE"), b_port)] {
        let Some(iface) = std::env::var(&var).ok().map(|v| v.trim().to_string()).filter(|v| !v.is_empty()) else { continue };
        let port = port.ok_or_else(|| format!("{var} ohne {prefix}_B_PORT"))?;
        omp_mediaio::netif::set_receive_iface(pipeline, port, &iface)?;
        out.push(iface);
    }
    Ok(out)
}

fn redundancy_monitor() -> bool {
    !matches!(std::env::var("OMP_2110_GATEWAY_REDUNDANCY_MONITOR").as_deref(), Ok("off" | "0" | "false"))
}

fn redundant_rx(prefix: &str) -> Result<Option<(u16, Option<String>)>, String> {
    let Ok(port) = std::env::var(format!("{prefix}_B_PORT")) else { return Ok(None) };
    let port = port.trim().parse::<u16>().map_err(|e| format!("{prefix}_B_PORT: {e}"))?;
    let group = std::env::var(format!("{prefix}_B_GROUP")).ok().filter(|g| !g.trim().is_empty());
    Ok(Some((port, group)))
}

/// ST 2022-7 Senden: zweites Ziel aus `<prefix>_B_HOST` + `<prefix>_B_PORT` (Präfix `OMP_2110_GATEWAY_DEST`,
/// `OMP_2110_GATEWAY_AUDIO_DEST`). Nur `HOST` ohne `PORT` (oder umgekehrt) ist ein Fehler.
pub(crate) fn redundant_tx(prefix: &str) -> Result<Option<(String, u16)>, String> {
    match (std::env::var(format!("{prefix}_B_HOST")), std::env::var(format!("{prefix}_B_PORT"))) {
        (Ok(h), Ok(p)) => Ok(Some((h, p.trim().parse::<u16>().map_err(|e| format!("{prefix}_B_PORT: {e}"))?))),
        (Err(_), Err(_)) => Ok(None),
        _ => Err(format!("{prefix}_B_HOST und {prefix}_B_PORT müssen zusammen gesetzt sein")),
    }
}

/// RTP-Zeitstempel nach ST 2059-1 an die PTP-Zeit binden (nur mit synchroner PTP-Clock); sonst bleibt der
/// zufällige Ursprung und die Logzeile sagt es.
fn align_st2059(pipeline: &gst::Pipeline, clock: Option<&gstreamer_net::PtpClock>, audio_rate: u32) {
    let Some(clock) = clock else { return };
    match omp_mediaio::ptp::align_rtp_to_st2059(pipeline, clock, audio_rate) {
        Ok(true) => eprintln!("omp-2110-gateway: RTP-Zeitstempel an PTP-Zeit gebunden (ST 2059-1)"),
        Ok(false) => eprintln!("omp-2110-gateway: PTP nicht synchron — RTP-Zeitstempel ohne ST-2059-Bezug"),
        Err(e) => eprintln!("omp-2110-gateway: ST-2059-Ausrichtung: {e}"),
    }
}

/// Griff auf die laufende Ingest-Pipeline — hält `pipeline`/`_input`/
/// `_output` am Leben (gleiche Drop-Reihenfolge-Überlegung wie
/// `omp-viewer::pipeline::ActivePipeline`: Pipeline zuerst auf Null,
/// die MXL-/2110-Objekte räumen sich danach selbst auf) und liefert das
/// "media-ready"-Flag nach außen.
pub struct IngestHandle {
    pipeline: gst::Pipeline,
    input: St2110VideoInput,
    _output: MxlVideoOutput,
    flowed: Arc<AtomicBool>,
    ptp_clock: Option<gstreamer_net::PtpClock>,
    /// D21: eigener Audio-Zweig in DERSELBEN Pipeline (Moduldoku oben).
    audio_input: St2110AudioInput,
    _audio_output: MxlAudioOutput,
    audio_flowed: Arc<AtomicBool>,
    audio_mixmatrix: gst::Element,
    audio_channels: i32,
    /// 106.8: Etiketten aus RTP-Zeitstempeln (Bild, Ton) und Name der benutzten Uhr (`ptp`, `system` = Ersatz zum Testen, `none`).
    pub video_labels: Arc<omp_mediaio::rtplabel::RtpLabels>,
    pub audio_labels: Arc<omp_mediaio::rtplabel::RtpLabels>,
    pub label_clock: &'static str,
    /// ST 2022-7: Messung je Empfangsweg; `None` ohne zweiten Weg oder bei abgeschalteter Messung.
    pub video_redundancy: Option<Arc<RedundancyStats>>,
    pub audio_redundancy: Option<Arc<RedundancyStats>>,
    /// Eingestellte Netzkarten je Essenz (Video, Audio), für BCP-008 `linkStatus`.
    pub interfaces: [Vec<String>; 2],
}

impl IngestHandle {
    pub fn media_ready(&self) -> bool {
        self.flowed.load(Ordering::Relaxed)
    }

    /// S. `media_ready`-Doku — Audio-Pendant, eigene Probe (s.
    /// `run_ingest`), unabhängig vom Video-Zweig.
    pub fn audio_media_ready(&self) -> bool {
        self.audio_flowed.load(Ordering::Relaxed)
    }

    /// `None`, wenn keine PTP-Domain konfiguriert ist (Free-Run) —
    /// sonst der echte, abfragbare Sync-Zustand statt einer
    /// stillschweigenden Annahme (gleiches Prinzip wie `media_ready`).
    pub fn ptp_synced(&self) -> Option<bool> {
        self.ptp_clock.as_ref().map(|c| c.is_synced())
    }

    /// S. `St2110VideoInput::jitterbuffer_stats`-Doku — echte, kumulative
    /// Paketverlust-/Verspätungszähler für den BCP-008-Monitor-Tick
    /// (`main.rs`).
    pub fn jitterbuffer_stats(&self) -> (u64, u64) {
        self.input.jitterbuffer_stats()
    }

    /// Audio-Pendant zu `jitterbuffer_stats` — eigener, unabhängiger
    /// RTP-Jitterbuffer (separater 2110-30/AES67-Strom, eigener Port).
    pub fn audio_jitterbuffer_stats(&self) -> (u64, u64) {
        self.audio_input.jitterbuffer_stats()
    }

    /// NMOS IS-08 (`UMSETZUNG.md` D17/D18/D21) — s.
    /// `omp-aes67-gateway::pipeline::SinkHandle::set_channel_map`-Doku
    /// (identisches Muster: live `g_object_set` während `PLAYING`, kein
    /// Rebuild nötig).
    pub fn set_channel_map(&self, map: &BTreeMap<u32, MapEntry>) {
        self.audio_mixmatrix.set_property("matrix", matrix_value_from_map(self.audio_channels, map));
    }
}

impl Drop for IngestHandle {
    fn drop(&mut self) {
        let _ = self.pipeline.set_state(gst::State::Null);
    }
}

pub fn run_ingest(
    config: IngestConfig,
    tx: UnboundedSender<Event>,
    shutdown: Arc<AtomicBool>,
    ready: oneshot::Sender<Result<IngestHandle, String>>,
    heartbeat: Arc<AtomicU64>,
) {
    if let Err(e) = gst::init() {
        let msg = format!("gst init failed: {e}");
        let _ = tx.send(Event::Error(msg.clone()));
        let _ = ready.send(Err(msg));
        return;
    }

    let context = match MxlContext::new(&config.domain) {
        Ok(c) => Arc::new(c),
        Err(e) => {
            let _ = tx.send(Event::Error(e.clone()));
            let _ = ready.send(Err(e));
            return;
        }
    };

    let pipeline = gst::Pipeline::new();

    let input = match St2110VideoInput::new_full(
        &pipeline,
        config.listen_port,
        config.width,
        config.height,
        config.framerate_numerator,
        config.framerate_denominator,
        config.multicast_group.as_deref(),
        config.depth,
        config.interlaced,
    ) {
        Ok(i) => i,
        Err(e) => {
            let _ = tx.send(Event::Error(e.clone()));
            let _ = ready.send(Err(e));
            return;
        }
    };
    let mut video_redundancy = None;
    match redundant_rx("OMP_2110_GATEWAY_LISTEN") {
        Ok(Some((port, group))) => {
            match input.add_redundant_leg(&pipeline, port, group.as_deref(), redundancy_monitor()) {
                Ok(stats) => video_redundancy = stats,
                Err(e) => {
                    let _ = tx.send(Event::Error(e.clone()));
                    let _ = ready.send(Err(e));
                    return;
                }
            }
        }
        Ok(None) => {}
        Err(e) => {
            let _ = tx.send(Event::Error(e.clone()));
            let _ = ready.send(Err(e));
            return;
        }
    }

    let new_mxl_video = if config.interlaced { MxlVideoOutput::new_interlaced_tff } else { MxlVideoOutput::new };
    let output = match new_mxl_video(
        &pipeline,
        &input.tail,
        context.clone(),
        &config.flow_id,
        &config.label,
        config.width as u32,
        config.height as u32,
        config.framerate_numerator as u32,
        config.framerate_denominator as u32,
        // D8 Teil 3: kein Delay-Bedarf für dieses Ausgangsformat.
        Arc::new(AtomicU64::new(0)),
    ) {
        Ok(o) => o,
        Err(e) => {
            let _ = tx.send(Event::Error(e.clone()));
            let _ = ready.send(Err(e));
            return;
        }
    };
    output.set_active(true);

    // "media-ready" (ARCHITECTURE.md §5 Punkt 6): echte 2110-Pakete
    // gesehen, nicht nur "Pipeline läuft" — Probe hinter dem 2110-
    // Empfänger, nicht hinter dem MXL-Schreiber (gleiche Begründung wie
    // überall sonst in diesem Crate: ein aktiver Valve/Writer allein
    // beweist noch keinen echten Dateninhalt).
    let flowed = Arc::new(AtomicBool::new(false));
    let flowed_probe = flowed.clone();
    let input_tail_src_pad = input.tail.static_pad("src").expect("tail has a src pad");
    input_tail_src_pad.add_probe(gst::PadProbeType::BUFFER, move |_pad, _info| {
        flowed_probe.store(true, Ordering::Relaxed);
        gst::PadProbeReturn::Remove
    });

    // D21 (Audio-Ingest, Moduldoku oben): eigener Zweig in DERSELBEN
    // Pipeline, eigener Port/eigener RTP-Jitterbuffer, `audiomixmatrix`
    // für IS-08 zwischen Eingang und MXL-Ausgang (identisches Muster wie
    // `omp-aes67-gateway::pipeline::run_sink`).
    let audio_input = match St2110AudioInput::new_with_bits(
        &pipeline,
        config.audio_listen_port,
        config.audio_sample_rate,
        config.audio_channels,
        config.audio_multicast_group.as_deref(),
        config.audio_bits,
    ) {
        Ok(i) => i,
        Err(e) => {
            let _ = tx.send(Event::Error(e.clone()));
            let _ = ready.send(Err(e));
            return;
        }
    };
    let mut audio_redundancy = None;
    match redundant_rx("OMP_2110_GATEWAY_AUDIO_LISTEN") {
        Ok(Some((port, group))) => {
            match audio_input.add_redundant_leg(&pipeline, port, group.as_deref(), redundancy_monitor()) {
                Ok(stats) => audio_redundancy = stats,
                Err(e) => {
                    let _ = tx.send(Event::Error(e.clone()));
                    let _ = ready.send(Err(e));
                    return;
                }
            }
        }
        Ok(None) => {}
        Err(e) => {
            let _ = tx.send(Event::Error(e.clone()));
            let _ = ready.send(Err(e));
            return;
        }
    }
    let audio_mixmatrix = match build_channel_matrix(&pipeline, &audio_input.tail, config.audio_channels) {
        Ok(e) => e,
        Err(e) => {
            let _ = tx.send(Event::Error(e.clone()));
            let _ = ready.send(Err(e));
            return;
        }
    };
    let audio_output = match MxlAudioOutput::new(
        &pipeline,
        &audio_mixmatrix,
        context,
        &config.audio_flow_id,
        &format!("{} Audio", config.label),
        config.audio_sample_rate as u32,
        config.audio_channels as u32,
    ) {
        Ok(o) => o,
        Err(e) => {
            let _ = tx.send(Event::Error(e.clone()));
            let _ = ready.send(Err(e));
            return;
        }
    };
    audio_output.set_active(true);

    let audio_flowed = Arc::new(AtomicBool::new(false));
    let audio_flowed_probe = audio_flowed.clone();
    let audio_input_tail_src_pad = audio_input.tail.static_pad("src").expect("tail has a src pad");
    audio_input_tail_src_pad.add_probe(gst::PadProbeType::BUFFER, move |_pad, _info| {
        audio_flowed_probe.store(true, Ordering::Relaxed);
        gst::PadProbeReturn::Remove
    });

    // Kapitel 19 Teil 2 (opt-in): Clock vor dem Playing-Übergang setzen,
    // sonst müsste die Pipeline für den Wechsel kurz erneut pausiert
    // werden. `wait_for_sync` blockiert bewusst (fester, kurzer
    // Timeout) statt die Pipeline unsynchronisiert sofort laufen zu
    // lassen — GStreamer schaltet danach ohnehin automatisch um, sobald
    // ein Master gefunden wird (s. `omp_mediaio::ptp`-Moduldoku), ein
    // etwas späterer Playing-Übergang beim ersten Start ist dafür ein
    // akzeptabler Kompromiss.
    let ptp_clock = match config.ptp_domain {
        Some(domain) => match omp_mediaio::ptp::apply_ptp_clock(&pipeline, domain, gst::ClockTime::from_seconds(5)) {
            Ok(clock) => Some(clock),
            Err(e) => {
                let _ = tx.send(Event::Error(format!("PTP-Domain {domain}: {e}")));
                None
            }
        },
        None => None,
    };

    // 106.8: Etiketten aus den RTP-Zeitstempeln, wenn eine gemeinsame Uhr da ist (synchrone PTP-Uhr). `OMP_2110_LABEL_CLOCK=system`
    // nimmt die Systemuhr als **Ersatz zum Testen ohne PTP-Karte** (nur sinnvoll, wenn der Sender dieselbe Uhr nutzt).
    let (label_clock_fn, label_clock): (Option<omp_mediaio::rtplabel::ClockFn>, &'static str) = match (&ptp_clock, std::env::var("OMP_2110_LABEL_CLOCK").ok().as_deref()) {
        (Some(c), _) => {
            let c = c.clone();
            (Some(Arc::new(move || if c.is_synced() { Some(c.time().nseconds()) } else { None })), "ptp")
        }
        (None, Some("system")) => {
            let c = gst::SystemClock::obtain();
            (Some(Arc::new(move || Some(c.time().nseconds()))), "system")
        }
        _ => (None, "none"),
    };
    let default_rtp = label_clock_fn.is_some() && std::env::var("OMP_2110_LABEL_SOURCE").map(|v| v != "arrival").unwrap_or(true);
    let video_labels = omp_mediaio::rtplabel::RtpLabels::new(default_rtp);
    let audio_labels = omp_mediaio::rtplabel::RtpLabels::new(default_rtp);
    if let Some(clk) = &label_clock_fn {
        let skew = 10_000_000_000u64;
        if let Err(e) = omp_mediaio::rtplabel::attach(input.jitterbuffer(), &pipeline, 90_000, video_labels.clone(), clk.clone(), skew) {
            eprintln!("omp-2110-gateway: Etiketten (Bild): {e}");
        }
        if let Err(e) = omp_mediaio::rtplabel::attach(audio_input.jitterbuffer(), &pipeline, config.audio_sample_rate as u32, audio_labels.clone(), clk.clone(), skew) {
            eprintln!("omp-2110-gateway: Etiketten (Ton): {e}");
        }
        eprintln!("omp-2110-gateway: Etiketten aus RTP-Zeitstempeln (Uhr: {label_clock})");
    }


    // Netzkarte je Weg (115.3a): ohne Angabe bleibt die Routingtabelle maßgeblich.
    let mut interfaces: [Vec<String>; 2] = Default::default();
    for (essence, prefix, port) in [(0, "OMP_2110_GATEWAY_LISTEN", config.listen_port), (1, "OMP_2110_GATEWAY_AUDIO_LISTEN", config.audio_listen_port)] {
        match receive_ifaces(&pipeline, prefix, port) {
            Ok(list) => interfaces[essence] = list,
            Err(e) => {
                let _ = tx.send(Event::Error(e.clone()));
                let _ = ready.send(Err(e));
                return;
            }
        }
    }

    if let Err(e) = pipeline.set_state(gst::State::Playing) {
        let msg = format!("set state playing: {e}");
        let _ = tx.send(Event::Error(msg.clone()));
        let _ = ready.send(Err(msg));
        return;
    }

    let _ = ready.send(Ok(IngestHandle {
        interfaces,
        video_redundancy,
        audio_redundancy,
        pipeline: pipeline.clone(),
        input,
        _output: output,
        flowed,
        ptp_clock,
        audio_input,
        _audio_output: audio_output,
        audio_flowed,
        audio_mixmatrix,
        audio_channels: config.audio_channels,
        video_labels,
        audio_labels,
        label_clock,
    }));

    // Kein Reconnect-Kommandokanal nötig (fix konfiguriert) — reine
    // Warteschleife bis zum Shutdown, gleiche Poll-Kadenz wie
    // `omp-viewer::pipeline::run`s Command-Loop.
    while !shutdown.load(Ordering::Relaxed) {
        // omp_node_sdk::liveness::LivenessMonitor (docs/decisions.md
        // Nachtrag 130/131).
        heartbeat.fetch_add(1, Ordering::Relaxed);
        std::thread::sleep(Duration::from_millis(500));
    }
}

// ---------------------------------------------------------------------
// Output: MXL-Flow → 2110-Multicast
// ---------------------------------------------------------------------

pub struct OutputConfig {
    pub domain: String,
    pub destination_host: String,
    pub destination_port: u16,
    pub width: i32,
    pub height: i32,
    pub framerate_numerator: i32,
    pub framerate_denominator: i32,
    /// S. `IngestConfig::ptp_domain`-Doku.
    pub ptp_domain: Option<u32>,
}

enum Command {
    Connect(String),
    Disconnect,
}

/// Griff für den async Node-Lifecycle (gleiches Muster wie
/// `omp-viewer::pipeline::PipelineHandle`): schickt Connect-/
/// Disconnect-Befehle an den Pipeline-Thread, der bei jedem Wechsel die
/// gesamte Pipeline neu aufbaut (kein dynamisches Pad-Relinking).
#[derive(Clone)]
pub struct OutputPipelineHandle {
    commands: Sender<Command>,
    flowed: Arc<AtomicBool>,
    /// S. `IngestHandle::ptp_synced`-Doku — hier über eine geteilte
    /// Zelle statt eines direkten Feldzugriffs, weil die Pipeline (und
    /// damit die Clock) bei jedem Connect/Disconnect komplett neu
    /// aufgebaut wird (anders als bei `IngestHandle`, die einmalig
    /// lebt), der Handle selbst aber über alle Rebuilds hinweg bestehen
    /// bleibt.
    ptp_synced: Arc<Mutex<Option<bool>>>,
}

impl OutputPipelineHandle {
    pub fn connect(&self, flow_id: String) {
        self.flowed.store(false, Ordering::Relaxed);
        let _ = self.commands.send(Command::Connect(flow_id));
    }

    pub fn disconnect(&self) {
        self.flowed.store(false, Ordering::Relaxed);
        let _ = self.commands.send(Command::Disconnect);
    }

    pub fn media_ready(&self) -> bool {
        self.flowed.load(Ordering::Relaxed)
    }

    pub fn ptp_synced(&self) -> Option<bool> {
        *self.ptp_synced.lock().expect("lock poisoned")
    }
}

struct ActiveOutputPipeline {
    pipeline: gst::Pipeline,
    _input: MxlVideoInput,
    _output: St2110VideoOutput,
    _ptp_clock: Option<gstreamer_net::PtpClock>,
}

impl Drop for ActiveOutputPipeline {
    fn drop(&mut self) {
        let _ = self.pipeline.set_state(gst::State::Null);
    }
}

#[allow(clippy::too_many_arguments)]
fn build_output(
    context: &Arc<MxlContext>,
    flow_id: &str,
    destination_host: &str,
    destination_port: u16,
    width: i32,
    height: i32,
    framerate_numerator: i32,
    framerate_denominator: i32,
    flowed: Arc<AtomicBool>,
    ptp_domain: Option<u32>,
    ptp_synced_cell: &Arc<Mutex<Option<bool>>>,
) -> Result<ActiveOutputPipeline, String> {
    let pipeline = gst::Pipeline::new();

    let input = MxlVideoInput::new(&pipeline, context.clone(), flow_id)?;
    let flowed_probe = flowed.clone();
    let input_tail_src_pad = input.tail.static_pad("src").expect("tail has a src pad");
    input_tail_src_pad.add_probe(gst::PadProbeType::BUFFER, move |_pad, _info| {
        flowed_probe.store(true, Ordering::Relaxed);
        gst::PadProbeReturn::Remove
    });

    let ptp_clock = match ptp_domain {
        Some(domain) => match omp_mediaio::ptp::apply_ptp_clock(&pipeline, domain, gst::ClockTime::from_seconds(5)) {
            Ok(clock) => {
                *ptp_synced_cell.lock().expect("lock poisoned") = Some(clock.is_synced());
                Some(clock)
            }
            Err(e) => {
                eprintln!("omp-2110-gateway: PTP-Domain {domain}: {e}");
                *ptp_synced_cell.lock().expect("lock poisoned") = None;
                None
            }
        },
        None => None,
    };

    let output = St2110VideoOutput::new_full(
        &pipeline,
        &input.tail,
        destination_host,
        destination_port,
        width,
        height,
        framerate_numerator,
        framerate_denominator,
        wire_depth()?,
        wire_interlaced(),
    )?;
    if let Some((host, port)) = redundant_tx("OMP_2110_GATEWAY_DEST")? {
        output.add_redundant_leg(&pipeline, &host, port)?;
    }
    output.set_active(true);
    align_st2059(&pipeline, ptp_clock.as_ref(), 48_000);

    pipeline
        .set_state(gst::State::Playing)
        .map_err(|e| format!("set state playing: {e}"))?;

    Ok(ActiveOutputPipeline {
        pipeline,
        _input: input,
        _output: output,
        _ptp_clock: ptp_clock,
    })
}

/// Läuft auf einem eigenen Thread (analog `omp-viewer::pipeline::run`):
/// baut initial keine Pipeline (noch keine Quelle gewählt), wartet auf
/// `Command`s und baut bei jedem Connect/Disconnect komplett neu.
pub fn run_output(
    config: OutputConfig,
    tx: UnboundedSender<Event>,
    shutdown: Arc<AtomicBool>,
    ready: oneshot::Sender<Result<OutputPipelineHandle, String>>,
    heartbeat: Arc<AtomicU64>,
) {
    if let Err(e) = gst::init() {
        let msg = format!("gst init failed: {e}");
        let _ = tx.send(Event::Error(msg.clone()));
        let _ = ready.send(Err(msg));
        return;
    }

    let context = match MxlContext::new(&config.domain) {
        Ok(c) => Arc::new(c),
        Err(e) => {
            let _ = tx.send(Event::Error(e.clone()));
            let _ = ready.send(Err(e));
            return;
        }
    };

    let (commands_tx, commands_rx): (Sender<Command>, Receiver<Command>) = std::sync::mpsc::channel();
    let flowed = Arc::new(AtomicBool::new(false));
    let ptp_synced = Arc::new(Mutex::new(None));
    let _ = ready.send(Ok(OutputPipelineHandle {
        commands: commands_tx,
        flowed: flowed.clone(),
        ptp_synced: ptp_synced.clone(),
    }));

    let mut active: Option<ActiveOutputPipeline> = None;
    // Root-Cause-Fund Bugliste 2026-09-25 #3 (gleiches Muster wie
    // `omp-viewer::pipeline::run`): merkt sich die zuletzt gewünschte,
    // noch nicht erfolgreich verbundene Quelle für den Timeout-Retry
    // unten.
    let mut retry_target: Option<String> = None;
    loop {
        // omp_node_sdk::liveness::LivenessMonitor (docs/decisions.md
        // Nachtrag 130/131).
        heartbeat.fetch_add(1, Ordering::Relaxed);
        if shutdown.load(Ordering::Relaxed) {
            break;
        }
        match commands_rx.recv_timeout(Duration::from_millis(500)) {
            Ok(Command::Connect(flow_id)) => {
                // Alte Pipeline zuerst abbauen (Drop stoppt den MXL-
                // Reader-Thread + setzt State Null), bevor die neue
                // denselben MxlContext für einen neuen Reader nutzt.
                active = None;
                match build_output(
                    &context,
                    &flow_id,
                    &config.destination_host,
                    config.destination_port,
                    config.width,
                    config.height,
                    config.framerate_numerator,
                    config.framerate_denominator,
                    flowed.clone(),
                    config.ptp_domain,
                    &ptp_synced,
                ) {
                    Ok(p) => {
                        active = Some(p);
                        retry_target = None;
                    }
                    Err(e) => {
                        let _ = tx.send(Event::Error(format!("connect {flow_id} failed: {e}")));
                        retry_target = Some(flow_id);
                    }
                }
            }
            Ok(Command::Disconnect) => {
                active = None;
                retry_target = None;
            }
            Err(std::sync::mpsc::RecvTimeoutError::Timeout) => {
                if active.is_none()
                    && let Some(flow_id) = retry_target.clone()
                    && let Ok(p) = build_output(
                        &context,
                        &flow_id,
                        &config.destination_host,
                        config.destination_port,
                        config.width,
                        config.height,
                        config.framerate_numerator,
                        config.framerate_denominator,
                        flowed.clone(),
                        config.ptp_domain,
                        &ptp_synced,
                    )
                {
                    active = Some(p);
                    retry_target = None;
                }
            }
            Err(std::sync::mpsc::RecvTimeoutError::Disconnected) => break,
        }
    }

    drop(active);
}

// ---------------------------------------------------------------------
// Audio-Output: MXL-Flow → 2110/AES67-Multicast (D21) — bewusst EIGENE,
// vom Video-Ausgang unabhängige Pipeline/Verbindung, s. Moduldoku oben
// ("Video als Anker-Verbindung" passt hier nicht, anders als bei
// `omp-capture-card`). Struktur exakt nach dem Vorbild von
// `omp-aes67-gateway::pipeline::{SourceConfig, SourcePipelineHandle,
// ActiveSourcePipeline, build_source, run_source}` — bewusst dupliziert
// statt geteilt (jeder Gateway-Node bleibt ein unabhängiges Binary,
// gleiches Prinzip wie `is_multicast` in `main.rs`).
// ---------------------------------------------------------------------

pub struct AudioOutputConfig {
    pub domain: String,
    pub destination_host: String,
    pub destination_port: u16,
    pub sample_rate: i32,
    pub channels: i32,
    /// S. `OutputConfig::ptp_domain`-Doku.
    pub ptp_domain: Option<u32>,
}

enum AudioCommand {
    Connect(String),
    Disconnect,
}

#[derive(Clone)]
pub struct AudioOutputPipelineHandle {
    commands: Sender<AudioCommand>,
    flowed: Arc<AtomicBool>,
    ptp_synced: Arc<Mutex<Option<bool>>>,
    channels: i32,
    /// S. `omp-aes67-gateway::pipeline::SourcePipelineHandle::
    /// desired_map`-Doku — dieselbe Rebuild-bei-Connect-Problematik
    /// (unabhängige Pipeline pro Connect/Disconnect).
    desired_map: Arc<Mutex<BTreeMap<u32, MapEntry>>>,
    mixmatrix: Arc<Mutex<Option<gst::Element>>>,
}

impl AudioOutputPipelineHandle {
    pub fn connect(&self, flow_id: String) {
        self.flowed.store(false, Ordering::Relaxed);
        let _ = self.commands.send(AudioCommand::Connect(flow_id));
    }

    pub fn disconnect(&self) {
        self.flowed.store(false, Ordering::Relaxed);
        let _ = self.commands.send(AudioCommand::Disconnect);
    }

    pub fn media_ready(&self) -> bool {
        self.flowed.load(Ordering::Relaxed)
    }

    pub fn ptp_synced(&self) -> Option<bool> {
        *self.ptp_synced.lock().expect("lock poisoned")
    }

    /// S. `IngestHandle::set_channel_map`-Doku — hier zusätzlich über
    /// Connect/Disconnect hinweg gemerkt (`desired_map`), weil die
    /// Pipeline bei jedem Connect/Disconnect komplett neu gebaut wird.
    pub fn set_channel_map(&self, map: BTreeMap<u32, MapEntry>) {
        if let Some(element) = &*self.mixmatrix.lock().expect("lock poisoned") {
            element.set_property("matrix", matrix_value_from_map(self.channels, &map));
        }
        *self.desired_map.lock().expect("lock poisoned") = map;
    }
}

struct ActiveAudioOutputPipeline {
    pipeline: gst::Pipeline,
    _input: MxlAudioInput,
    _output: St2110AudioOutput,
    _ptp_clock: Option<gstreamer_net::PtpClock>,
    mixmatrix_cell: Arc<Mutex<Option<gst::Element>>>,
}

impl Drop for ActiveAudioOutputPipeline {
    fn drop(&mut self) {
        *self.mixmatrix_cell.lock().expect("lock poisoned") = None;
        let _ = self.pipeline.set_state(gst::State::Null);
    }
}

#[allow(clippy::too_many_arguments)]
fn build_audio_output(
    context: &Arc<MxlContext>,
    flow_id: &str,
    destination_host: &str,
    destination_port: u16,
    sample_rate: i32,
    channels: i32,
    flowed: Arc<AtomicBool>,
    ptp_domain: Option<u32>,
    ptp_synced_cell: &Arc<Mutex<Option<bool>>>,
    desired_map: &Arc<Mutex<BTreeMap<u32, MapEntry>>>,
    mixmatrix_cell: &Arc<Mutex<Option<gst::Element>>>,
) -> Result<ActiveAudioOutputPipeline, String> {
    let pipeline = gst::Pipeline::new();

    let input = MxlAudioInput::new(&pipeline, context.clone(), flow_id)?;
    let flowed_probe = flowed.clone();
    let input_tail_src_pad = input.tail.static_pad("src").expect("tail has a src pad");
    input_tail_src_pad.add_probe(gst::PadProbeType::BUFFER, move |_pad, _info| {
        flowed_probe.store(true, Ordering::Relaxed);
        gst::PadProbeReturn::Remove
    });

    let ptp_clock = match ptp_domain {
        Some(domain) => match omp_mediaio::ptp::apply_ptp_clock(&pipeline, domain, gst::ClockTime::from_seconds(5)) {
            Ok(clock) => {
                *ptp_synced_cell.lock().expect("lock poisoned") = Some(clock.is_synced());
                Some(clock)
            }
            Err(e) => {
                eprintln!("omp-2110-gateway: audio PTP-Domain {domain}: {e}");
                *ptp_synced_cell.lock().expect("lock poisoned") = None;
                None
            }
        },
        None => None,
    };

    let mixmatrix = build_channel_matrix(&pipeline, &input.tail, channels)?;
    {
        let desired = desired_map.lock().expect("lock poisoned");
        if !desired.is_empty() {
            mixmatrix.set_property("matrix", matrix_value_from_map(channels, &desired));
        }
    }
    *mixmatrix_cell.lock().expect("lock poisoned") = Some(mixmatrix.clone());

    let output =
        {
            let (bits, ptime_us) = audio_wire()?;
            St2110AudioOutput::new_with_format(&pipeline, &mixmatrix, destination_host, destination_port, sample_rate, channels, bits, ptime_us)?
        };
    if let Some((host, port)) = redundant_tx("OMP_2110_GATEWAY_AUDIO_DEST")? {
        output.add_redundant_leg(&pipeline, &host, port)?;
    }
    output.set_active(true);
    align_st2059(&pipeline, ptp_clock.as_ref(), sample_rate as u32);

    pipeline.set_state(gst::State::Playing).map_err(|e| format!("set state playing: {e}"))?;

    Ok(ActiveAudioOutputPipeline {
        pipeline,
        _input: input,
        _output: output,
        _ptp_clock: ptp_clock,
        mixmatrix_cell: mixmatrix_cell.clone(),
    })
}

/// Läuft auf einem eigenen Thread (analog `run_output`), unabhängig vom
/// Video-Ausgang — s. Moduldoku oben.
pub fn run_audio_output(
    config: AudioOutputConfig,
    tx: UnboundedSender<Event>,
    shutdown: Arc<AtomicBool>,
    ready: oneshot::Sender<Result<AudioOutputPipelineHandle, String>>,
    heartbeat: Arc<AtomicU64>,
) {
    if let Err(e) = gst::init() {
        let msg = format!("gst init failed: {e}");
        let _ = tx.send(Event::Error(msg.clone()));
        let _ = ready.send(Err(msg));
        return;
    }

    let context = match MxlContext::new(&config.domain) {
        Ok(c) => Arc::new(c),
        Err(e) => {
            let _ = tx.send(Event::Error(e.clone()));
            let _ = ready.send(Err(e));
            return;
        }
    };

    let (commands_tx, commands_rx): (Sender<AudioCommand>, Receiver<AudioCommand>) = std::sync::mpsc::channel();
    let flowed = Arc::new(AtomicBool::new(false));
    let ptp_synced = Arc::new(Mutex::new(None));
    let desired_map = Arc::new(Mutex::new(BTreeMap::new()));
    let mixmatrix_cell = Arc::new(Mutex::new(None));
    let _ = ready.send(Ok(AudioOutputPipelineHandle {
        commands: commands_tx,
        flowed: flowed.clone(),
        ptp_synced: ptp_synced.clone(),
        channels: config.channels,
        desired_map: desired_map.clone(),
        mixmatrix: mixmatrix_cell.clone(),
    }));

    let mut active: Option<ActiveAudioOutputPipeline> = None;
    // Root-Cause-Fund Bugliste 2026-09-25 #3 (gleiches Muster wie
    // `omp-viewer::pipeline::run`): merkt sich die zuletzt gewünschte,
    // noch nicht erfolgreich verbundene Quelle für den Timeout-Retry
    // unten.
    let mut retry_target: Option<String> = None;
    loop {
        // omp_node_sdk::liveness::LivenessMonitor (docs/decisions.md
        // Nachtrag 130/131).
        heartbeat.fetch_add(1, Ordering::Relaxed);
        if shutdown.load(Ordering::Relaxed) {
            break;
        }
        match commands_rx.recv_timeout(Duration::from_millis(500)) {
            Ok(AudioCommand::Connect(flow_id)) => {
                active = None;
                match build_audio_output(
                    &context,
                    &flow_id,
                    &config.destination_host,
                    config.destination_port,
                    config.sample_rate,
                    config.channels,
                    flowed.clone(),
                    config.ptp_domain,
                    &ptp_synced,
                    &desired_map,
                    &mixmatrix_cell,
                ) {
                    Ok(p) => {
                        active = Some(p);
                        retry_target = None;
                    }
                    Err(e) => {
                        let _ = tx.send(Event::Error(format!("audio connect {flow_id} failed: {e}")));
                        retry_target = Some(flow_id);
                    }
                }
            }
            Ok(AudioCommand::Disconnect) => {
                active = None;
                retry_target = None;
            }
            Err(std::sync::mpsc::RecvTimeoutError::Timeout) => {
                if active.is_none()
                    && let Some(flow_id) = retry_target.clone()
                    && let Ok(p) = build_audio_output(
                        &context,
                        &flow_id,
                        &config.destination_host,
                        config.destination_port,
                        config.sample_rate,
                        config.channels,
                        flowed.clone(),
                        config.ptp_domain,
                        &ptp_synced,
                        &desired_map,
                        &mixmatrix_cell,
                    )
                {
                    active = Some(p);
                    retry_target = None;
                }
            }
            Err(std::sync::mpsc::RecvTimeoutError::Disconnected) => break,
        }
    }

    drop(active);
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn redundant_env_parsing() {
        unsafe {
            std::env::set_var("T7_RX_B_PORT", "6001");
            std::env::set_var("T7_RX_B_GROUP", "239.9.9.2");
            std::env::set_var("T7_TX_B_HOST", "239.9.9.3");
            std::env::set_var("T7_TX_B_PORT", "6002");
            std::env::set_var("T7_BAD_B_HOST", "239.9.9.4");
        }
        assert_eq!(redundant_rx("T7_RX").unwrap(), Some((6001, Some("239.9.9.2".to_string()))));
        assert_eq!(redundant_rx("T7_NONE").unwrap(), None);
        assert_eq!(redundant_tx("T7_TX").unwrap(), Some(("239.9.9.3".to_string(), 6002)));
        assert_eq!(redundant_tx("T7_NONE").unwrap(), None);
        assert!(redundant_tx("T7_BAD").is_err());
    }
}
