//! WebRTC-Monitor (MXL → Smartphone), Nachtrag 240/243, Richtung `monitor`.
//!
//! Aufbau: EINE dauerhafte Pipeline. Die per IS-05 gewählten MXL-Quellen
//! (`MxlVideoInput`/`MxlAudioInput`) hängen an je einem festen `identity`
//! (`*_mid`) → `tee` → Dummy-Zweig (`fakesink`, hält die Pipeline auch
//! ohne Zuschauer am Laufen und den Quell-Reader nie im `not-linked`).
//! Eine IS-05-Umschaltung tauscht nur die Quelle chirurgisch aus
//! (Muster `omp-switcher`), eine WHEP-Sitzung hängt ihren eigenen Zweig
//! (gemeinsamer Video-Encoder → RTP-Payloader → `webrtcbin`, Ton je
//! Sitzung) an und baut ihn beim Beenden wieder ab. Beides ist unabhängig: Quellwechsel unterbrechen die
//! Sitzung nicht, ein neuer Zuschauer braucht keinen Quellwechsel.
//!
//! Codec: Video H.264 (`x264enc`, zerolatency, keine B-Frames), Audio Opus
//! (10-ms-Frames). WHEP-Signalisierung wie WHIP in `pipeline.rs` selbst
//! gebaut (Nicht-Trickle), siehe dortige Moduldoku.

use std::collections::VecDeque;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex, mpsc};
use std::time::{Duration, Instant};

use gstreamer as gst;
use gstreamer::prelude::*;
use gstreamer_video::prelude::*;
use gstreamer_sdp as gst_sdp;
use gstreamer_webrtc as gst_webrtc;
use omp_mediaio::mxl::{MxlAudioInput, MxlContext, MxlVideoInput};
use omp_mediaio::tsstrip::{LatencyWindow, decode_luma8, draw_luma8, epoch_ms};
use tokio::sync::mpsc::UnboundedSender;

use crate::pipeline::Event;

pub struct Config {
    pub domain: String,
    pub width: u32,
    pub height: u32,
    pub fps_num: u32,
    pub fps_den: u32,
    pub sample_rate: u32,
    pub channels: u32,
    pub bitrate_kbps: u32,
}

/// Elemente einer WHEP-Sitzung samt angeforderten `tee`-Pads (zum
/// sauberen Abbau).
struct Session {
    id: u64,
    /// Einladungs-Token, mit dem die Sitzung geöffnet wurde (Widerruf beendet genau diese Sitzungen).
    token: String,
    webrtcbin: gst::Element,
    elements: Vec<gst::Element>,
    tee_pads: Vec<(gst::Element, gst::Pad)>,
    /// Verbindungszustand dieser Sitzung (`new`, `connecting`, `connected`, `failed` …).
    state: Arc<Mutex<String>>,
    /// x264enc dieser Sitzung (für die Keyframe-Anforderung bei `connected`).
    enc: Arc<Mutex<Option<gst::Element>>>,
    /// Die Sitzung nimmt das Bild (und hält damit den gemeinsamen Encoder am Leben).
    video: bool,
}

/// Anteile der Verzögerung, die nur der Server kennt (Zeitstempel-Streifen im Bild, [`omp_mediaio::tsstrip`]).
#[derive(Default)]
struct StageLatency {
    /// Alter des Bilds beim Eintritt in den Encoder (Quelle → MXL → Gateway, mit Wandlung).
    input: LatencyWindow,
    /// Dauer im Encoder; nur für Bilder mit Streifen, also während gemessen wird.
    encode: LatencyWindow,
}

/// Zeichnet während des Einmessens den Zeitstempel in jedes Bild, das noch keinen trägt.
fn draw_strip_while_measuring(enc: &gst::Element, until: Arc<AtomicU64>) {
    let Some(sink) = enc.static_pad("sink") else { return };
    sink.add_probe(gst::PadProbeType::BUFFER, move |pad, info| {
        if until.load(Ordering::Relaxed) > epoch_ms()
            && let Some(caps) = pad.current_caps()
            && let Ok(vinfo) = gstreamer_video::VideoInfo::from_caps(&caps)
            && let Some(buffer) = info.buffer_mut()
            && let Ok(mut frame) = gstreamer_video::VideoFrameRef::from_buffer_ref_writable(buffer.make_mut(), &vinfo)
        {
            let stride = frame.plane_stride()[0] as usize;
            let (width, height) = (vinfo.width() as usize, vinfo.height() as usize);
            let drawn = frame.plane_data_mut(0).is_ok_and(|luma| decode_luma8(luma, stride, width, height).is_none() && draw_luma8(luma, stride, width, height, epoch_ms()));
            if drawn {
                // Farbe im Streifen neutral (I420), sonst verfälscht das Bild darunter die Zellen beim Lesen.
                for plane in [1, 2] {
                    let bytes = frame.plane_stride()[plane] as usize * (omp_mediaio::tsstrip::rows(height) / 2);
                    if let Ok(chroma) = frame.plane_data_mut(plane as u32) {
                        let n = bytes.min(chroma.len());
                        chroma[..n].fill(128);
                    }
                }
            }
        }
        gst::PadProbeReturn::Ok
    });
}

/// Messpunkte vor und hinter dem Encoder. `zerolatency` ohne B-Frames gibt je Bild eines aus, deshalb genügt eine Schlange
/// (die PTS taugen nicht zum Zuordnen: `x264enc` versetzt sie).
fn probe_encoder(enc: &gst::Element, stats: Arc<Mutex<StageLatency>>) {
    let (Some(sink), Some(src)) = (enc.static_pad("sink"), enc.static_pad("src")) else { return };
    let inside: Arc<Mutex<VecDeque<Option<u64>>>> = Arc::default();
    let (queue, window) = (inside.clone(), stats.clone());
    sink.add_probe(gst::PadProbeType::BUFFER, move |pad, info| {
        if let Some(buffer) = info.buffer()
            && let Some(caps) = pad.current_caps()
            && let Ok(vinfo) = gstreamer_video::VideoInfo::from_caps(&caps)
            && let Ok(frame) = gstreamer_video::VideoFrameRef::from_buffer_ref_readable(buffer, &vinfo)
            && let Ok(luma) = frame.plane_data(0)
        {
            let ts = decode_luma8(luma, frame.plane_stride()[0] as usize, vinfo.width() as usize, vinfo.height() as usize);
            if let Some(ts) = ts {
                window.lock().expect("lock poisoned").input.observe(ts);
            }
            queue.lock().expect("lock poisoned").push_back(ts.map(|_| epoch_ms()));
        }
        gst::PadProbeReturn::Ok
    });
    src.add_probe(gst::PadProbeType::BUFFER, move |_, _| {
        if let Some(Some(entered)) = inside.lock().expect("lock poisoned").pop_front() {
            stats.lock().expect("lock poisoned").encode.observe(entered);
        }
        gst::PadProbeReturn::Ok
    });
}

/// Ein Video-Encoder für alle Zuschauer: `video_tee → queue → Wandlung → x264enc → h264parse → tee`; je Sitzung hängt
/// nur noch `queue → rtph264pay → webrtcbin` daran.
struct SharedEncoder {
    elements: Vec<gst::Element>,
    source_pad: gst::Pad,
    tee: gst::Element,
    enc: gst::Element,
}

pub struct Monitor {
    venc: Mutex<Option<SharedEncoder>>,
    /// Bis wann (Unix-ms) der Zeitstempel-Streifen zum Einmessen ins Bild gezeichnet wird.
    strip_until: Arc<AtomicU64>,
    stages: Arc<Mutex<StageLatency>>,
    pipeline: gst::Pipeline,
    context: Arc<MxlContext>,
    video_mid: gst::Element,
    audio_mid: gst::Element,
    video_tee: gst::Element,
    audio_tee: gst::Element,
    video_input: Mutex<Option<MxlVideoInput>>,
    audio_input: Mutex<Option<MxlAudioInput>>,
    video_flowed: Arc<AtomicBool>,
    audio_flowed: Arc<AtomicBool>,
    /// Alle offenen WHEP-Sitzungen (mehrere Zuschauer gleichzeitig; alle teilen sich den Video-Encoder).
    sessions: Mutex<Vec<Session>>,
    next_session: AtomicU64,
    /// Höchstzahl gleichzeitiger Zuschauer (`OMP_WEBRTC_GATEWAY_MAX_VIEWERS`, Standard 4): der Video-Encoder ist gemeinsam, die Grenze ist die Leitung.
    max_viewers: usize,
    config: Config,
    pub heartbeat: Arc<AtomicU64>,
    shutdown: Arc<AtomicBool>,
}

/// Feste Stream-Kennung je Sitzung und Art. Sie steht so auch dann in der SDP-Antwort, wenn beim Aushandeln noch kein Bild
/// anliegt (Quelle wird erst später aufgelegt). Ohne `a=ssrc` dekodierte der Browser zwar, zeigte aber nichts an.
fn ssrc(sid: u64, kind: u32) -> u32 {
    (std::process::id() << 12).wrapping_add((sid as u32) << 1) + kind
}

/// Verbindung endgültig ausgefallen (Seite neu geladen, Tab geschlossen).
fn dead(s: &Session) -> bool {
    matches!(s.state.lock().expect("lock poisoned").as_str(), "failed" | "closed")
}

/// Gesamtzustand aus den Zuständen aller Zuschauer-Sitzungen.
fn aggregate_state(states: &[String]) -> String {
    if states.is_empty() {
        "none".to_string()
    } else if states.iter().any(|s| s == "connected") {
        "connected".to_string()
    } else {
        states.last().cloned().unwrap_or_else(|| "none".to_string())
    }
}

fn make(name: &str) -> Result<gst::Element, String> {
    gst::ElementFactory::make(name)
        .build()
        .map_err(|e| format!("{name}: {e}"))
}

/// `tee → queue(leaky) → fakesink` — permanenter Abschluss, s. Moduldoku.
fn add_dummy_branch(pipeline: &gst::Pipeline, tee: &gst::Element) -> Result<(), String> {
    let queue = gst::ElementFactory::make("queue")
        .property_from_str("leaky", "downstream")
        .property("max-size-buffers", 2u32)
        .build()
        .map_err(|e| format!("queue: {e}"))?;
    // async=false: sonst hängt der Zustandswechsel der Pipeline ohne
    // Preroll-Daten (s. pipeline.rs / Nachtrag 241).
    let sink = gst::ElementFactory::make("fakesink")
        .property("sync", false)
        .property("async", false)
        .build()
        .map_err(|e| format!("fakesink: {e}"))?;
    pipeline
        .add_many([&queue, &sink])
        .map_err(|e| format!("add dummy: {e}"))?;
    let pad = tee.request_pad_simple("src_%u").ok_or("tee request pad")?;
    pad.link(&queue.static_pad("sink").ok_or("queue sink")?)
        .map_err(|e| format!("link dummy: {e:?}"))?;
    queue
        .link(&sink)
        .map_err(|e| format!("link dummy sink: {e}"))?;
    Ok(())
}

/// Fordert vom Encoder sofort einen IDR-Frame (mit SPS/PPS) an.
fn request_keyframe(enc: &gst::Element) {
    // Höchstens alle 250 ms (Browser fragen bei Verlust in dichter Folge). Nicht über `min-force-key-unit-interval`:
    // damit unterblieb live jedes angeforderte Bild (x264enc verschiebt die Zeitstempel um 1000 h).
    static LAST_MS: AtomicU64 = AtomicU64::new(0);
    let now = omp_mediaio::tsstrip::epoch_ms();
    let last = LAST_MS.load(Ordering::Relaxed);
    if now.saturating_sub(last) < 250 || LAST_MS.compare_exchange(last, now, Ordering::Relaxed, Ordering::Relaxed).is_err() {
        return;
    }
    if let Some(pad) = enc.static_pad("src") {
        let ev = gstreamer_video::UpstreamForceKeyUnitEvent::builder()
            .all_headers(true)
            .build();
        pad.send_event(ev);
    }
}

impl Monitor {
    pub fn new(config: Config, tx: UnboundedSender<Event>) -> Result<Arc<Self>, String> {
        gst::init().map_err(|e| format!("gst init failed: {e}"))?;
        let context = Arc::new(MxlContext::new_synced(&config.domain)?);
        let pipeline = gst::Pipeline::new();

        let video_mid = make("identity")?;
        let audio_mid = make("identity")?;
        let video_tee = gst::ElementFactory::make("tee")
            .property("allow-not-linked", true)
            .build()
            .map_err(|e| format!("tee: {e}"))?;
        let audio_tee = gst::ElementFactory::make("tee")
            .property("allow-not-linked", true)
            .build()
            .map_err(|e| format!("tee: {e}"))?;
        pipeline
            .add_many([&video_mid, &audio_mid, &video_tee, &audio_tee])
            .map_err(|e| format!("pipeline add: {e}"))?;
        video_mid
            .link(&video_tee)
            .map_err(|e| format!("link video: {e}"))?;
        audio_mid
            .link(&audio_tee)
            .map_err(|e| format!("link audio: {e}"))?;
        add_dummy_branch(&pipeline, &video_tee)?;
        add_dummy_branch(&pipeline, &audio_tee)?;

        // "media-ready": echte Buffer aus der gewählten Quelle gesehen.
        let video_flowed = Arc::new(AtomicBool::new(false));
        let audio_flowed = Arc::new(AtomicBool::new(false));
        for (mid, flag) in [(&video_mid, &video_flowed), (&audio_mid, &audio_flowed)] {
            let flag = flag.clone();
            mid.static_pad("src").ok_or("identity src pad")?.add_probe(
                gst::PadProbeType::BUFFER,
                move |_, _| {
                    flag.store(true, Ordering::Relaxed);
                    gst::PadProbeReturn::Ok
                },
            );
        }

        pipeline
            .set_state(gst::State::Playing)
            .map_err(|e| format!("set state playing: {e}"))?;

        let shutdown = Arc::new(AtomicBool::new(false));
        let heartbeat = Arc::new(AtomicU64::new(0));
        let bus = pipeline.bus().ok_or("pipeline has no bus")?;
        {
            let shutdown = shutdown.clone();
            let heartbeat = heartbeat.clone();
            std::thread::spawn(move || {
                while !shutdown.load(Ordering::Relaxed) {
                    heartbeat.fetch_add(1, Ordering::Relaxed);
                    if let Some(msg) = bus.timed_pop_filtered(
                        gst::ClockTime::from_mseconds(500),
                        &[gst::MessageType::Error],
                    ) && let gst::MessageView::Error(err) = msg.view()
                    {
                        let _ = tx.send(Event::Error(format!(
                            "{}: {}",
                            err.src()
                                .map(|s| s.path_string().to_string())
                                .unwrap_or_default(),
                            err.error()
                        )));
                    }
                }
            });
        }

        Ok(Arc::new(Self {
            venc: Mutex::new(None),
            strip_until: Arc::default(),
            pipeline,
            context,
            video_mid,
            audio_mid,
            video_tee,
            audio_tee,
            video_input: Mutex::new(None),
            audio_input: Mutex::new(None),
            video_flowed,
            audio_flowed,
            stages: Arc::default(),
            sessions: Mutex::new(Vec::new()),
            next_session: AtomicU64::new(1),
            max_viewers: std::env::var("OMP_WEBRTC_GATEWAY_MAX_VIEWERS").ok().and_then(|v| v.parse().ok()).filter(|n| *n >= 1).unwrap_or(8),
            config,
            heartbeat,
            shutdown,
        }))
    }

    pub fn media_ready(&self) -> bool {
        self.video_flowed.load(Ordering::Relaxed)
    }

    /// Zustand der MXL-Synchronization-Group (Lese-Tor) beider Eingänge.
    pub fn sync_gate(&self) -> String {
        let v = self.video_input.lock().expect("lock poisoned").as_ref().map(|i| i.gate_stats().summary());
        let a = self.audio_input.lock().expect("lock poisoned").as_ref().map(|i| i.gate_stats().summary());
        format!("Video: {} | Audio: {}", v.unwrap_or_else(|| "-".into()), a.unwrap_or_else(|| "-".into()))
    }

    pub fn audio_flowed(&self) -> bool {
        self.audio_flowed.load(Ordering::Relaxed)
    }

    /// Zustand über alle Zuschauer: `connected`, sobald einer verbunden ist, sonst der Zustand der jüngsten Sitzung, ohne Sitzung `none`.
    pub fn connection_state(&self) -> String {
        let sessions = self.sessions.lock().expect("lock poisoned");
        let states: Vec<String> = sessions.iter().map(|s| s.state.lock().expect("lock poisoned").clone()).collect();
        aggregate_state(&states)
    }

    /// Anzahl offener WHEP-Sitzungen.
    pub fn viewer_count(&self) -> usize {
        self.sessions.lock().expect("lock poisoned").len()
    }

    /// (Alter am Encoder-Eingang, Encoder-Dauer), Mittel in ms; `None` ohne frisches Bild mit Zeitstempel-Streifen.
    pub fn stage_latency(&self) -> (Option<f64>, Option<f64>) {
        let s = self.stages.lock().expect("lock poisoned");
        (s.input.snapshot().map(|v| v.0), s.encode.snapshot().map(|v| v.0))
    }

    /// Zeichnet 20 s lang den Zeitstempel ins Bild (Einmessen eines Kommentarplatzes). Trägt die Quelle schon einen, bleibt
    /// deren Stempel (er misst den ganzen Weg); Rückgabe: ob der Stempel erst hier entsteht.
    pub fn show_strip(&self) -> bool {
        let source_has_one = self.stages.lock().expect("lock poisoned").input.snapshot().is_some() && self.strip_until.load(Ordering::Relaxed) < epoch_ms();
        if !source_has_one {
            self.strip_until.store(epoch_ms() + 20_000, Ordering::Relaxed);
        }
        !source_has_one
    }

    pub fn bitrate_kbps(&self) -> u32 {
        self.config.bitrate_kbps
    }

    // ---- Quellwahl (IS-05) --------------------------------------------

    pub fn connect_video(&self, flow_id: &str) -> Result<(), String> {
        self.disconnect_video();
        // `new_unsynced()` + extern verlinken + `activate()`, NICHT das
        // einphasige `new()` (`docs/decisions.md` Nachtrag 272): dieser
        // Aufrufer verlinkt `tail` erst NACH dem Bau extern an
        // `video_mid` — mit `new()` konnte `appsrc`s eigener, durch die
        // PLAYING-Aktivierung sofort gestarteter Streaming-Task in genau
        // diesem Zeitfenster bereits zu pushen beginnen, BEVOR die
        // Verlinkung existierte ("not-linked", Task stirbt dauerhaft,
        // 0 Video-RTP am WHEP-Monitor — live reproduziert und
        // root-caused).
        let input = MxlVideoInput::new_unsynced(&self.pipeline, self.context.clone(), flow_id)?;
        // Jedes Bild sofort weiterreichen (sonst eine Bildperiode zusätzliche Verzögerung).
        input.emit_immediately();
        let cleanup = |input: &MxlVideoInput| {
            for el in &input.elements {
                let _ = el.set_state(gst::State::Null);
                let _ = self.pipeline.remove(el);
            }
        };
        if let Err(e) = input.tail.link(&self.video_mid) {
            cleanup(&input);
            return Err(format!("link video input: {e:?}"));
        }
        if let Err(e) = input.activate() {
            cleanup(&input);
            return Err(e);
        }
        self.video_flowed.store(false, Ordering::Relaxed);
        *self.video_input.lock().expect("lock poisoned") = Some(input);
        Ok(())
    }

    pub fn disconnect_video(&self) {
        if let Some(input) = self.video_input.lock().expect("lock poisoned").take() {
            // stop() vor dem Entfernen, sonst pusht der Reader-Thread noch
            // gegen ein auf Null gesetztes Element (s. omp-switcher).
            input.stop();
            std::thread::sleep(Duration::from_millis(20));
            for el in &input.elements {
                let _ = el.set_state(gst::State::Null);
                let _ = self.pipeline.remove(el);
            }
        }
        self.video_flowed.store(false, Ordering::Relaxed);
    }

    pub fn connect_audio(&self, flow_id: &str) -> Result<(), String> {
        self.disconnect_audio();
        // S. `connect_video`-Kommentar (identischer Race, Nachtrag 272).
        // Audio traf den Bug in den Live-Tests nicht reproduzierbar (viel
        // kleinere interne Kette, `appsrc`+`audioconvert`), ist aber
        // strukturell demselben Zeitfenster ausgesetzt — hier aus
        // Konsistenz mitgefixt, nicht weil live ein Fehlschlag beobachtet
        // wurde.
        let input = MxlAudioInput::new_unsynced(&self.pipeline, self.context.clone(), flow_id)?;
        let cleanup = |input: &MxlAudioInput| {
            for el in &input.elements {
                let _ = el.set_state(gst::State::Null);
                let _ = self.pipeline.remove(el);
            }
        };
        if let Err(e) = input.tail.link(&self.audio_mid) {
            cleanup(&input);
            return Err(format!("link audio input: {e:?}"));
        }
        if let Err(e) = input.activate() {
            cleanup(&input);
            return Err(e);
        }
        self.audio_flowed.store(false, Ordering::Relaxed);
        *self.audio_input.lock().expect("lock poisoned") = Some(input);
        Ok(())
    }

    pub fn disconnect_audio(&self) {
        if let Some(input) = self.audio_input.lock().expect("lock poisoned").take() {
            input.stop();
            std::thread::sleep(Duration::from_millis(20));
            for el in &input.elements {
                let _ = el.set_state(gst::State::Null);
                let _ = self.pipeline.remove(el);
            }
        }
        self.audio_flowed.store(false, Ordering::Relaxed);
    }

    // ---- WHEP-Sitzung -------------------------------------------------

    fn close(&self, session: Session) {
        // Reihenfolge zwingend: ZUERST vom `tee` abhängen. Stoppt man die Kette, solange sie noch hängt, liefert ihr Eingang
        // „flushing“, der `tee` reicht das nach oben weiter und die Videoquelle hält für immer an (danach bekam kein
        // Zuschauer mehr ein Bild). Abgehängte Pads ignoriert der `tee`.
        for (tee, pad) in &session.tee_pads {
            tee.release_request_pad(pad);
        }
        let _ = session.webrtcbin.set_state(gst::State::Null);
        for el in &session.elements {
            let _ = el.set_state(gst::State::Null);
        }
        for el in &session.elements {
            let _ = self.pipeline.remove(el);
        }
        let _ = self.pipeline.remove(&session.webrtcbin);
        self.drop_idle_encoder();
    }

    /// Baut den gemeinsamen Encoder ab, sobald keine Sitzung mehr das Bild nimmt.
    fn drop_idle_encoder(&self) {
        let mut slot = self.venc.lock().expect("lock poisoned");
        if self.sessions.lock().expect("lock poisoned").iter().any(|s| s.video) {
            return;
        }
        let Some(shared) = slot.take() else { return };
        // Erst abhängen, dann stoppen (s. `close`).
        self.video_tee.release_request_pad(&shared.source_pad);
        for el in &shared.elements {
            let _ = el.set_state(gst::State::Null);
        }
        for el in &shared.elements {
            let _ = self.pipeline.remove(el);
        }
    }

    /// Beendet alle Sitzungen (Abbau des Nodes, `DELETE /whep` ohne Sitzungsnummer).
    pub fn teardown(&self) {
        let all: Vec<Session> = self.sessions.lock().expect("lock poisoned").drain(..).collect();
        for s in all {
            self.close(s);
        }
    }

    /// Beendet eine Sitzung (`DELETE /whep/<id>`), aber nur mit dem Token, mit dem sie aufgebaut wurde — sonst könnte ein
    /// Zuschauer die fortlaufend nummerierten Sitzungen anderer beenden. `false`, wenn es keine solche gibt.
    pub fn teardown_id(&self, id: u64, token: &str) -> bool {
        self.remove_where(|s| s.id == id && s.token == token) > 0
    }

    fn remove_where(&self, gone: impl Fn(&Session) -> bool) -> usize {
        let gone: Vec<Session> = {
            let mut guard = self.sessions.lock().expect("lock poisoned");
            let (gone, keep): (Vec<Session>, Vec<Session>) = guard.drain(..).partition(|s| gone(s));
            *guard = keep;
            gone
        };
        let n = gone.len();
        for s in gone {
            self.close(s);
        }
        n
    }

    /// Laufend (1 s): ausgefallene Sitzungen und solche mit abgelaufener Einladung beenden.
    pub fn reap(&self, valid: impl Fn(&str) -> bool) {
        self.remove_where(|s| dead(s) || !valid(&s.token));
    }

    /// Beendet alle Sitzungen eines Einladungs-Tokens (Widerruf der Einladung).
    pub fn teardown_token(&self, token: &str) {
        self.remove_where(|s| s.token == token);
    }

    /// WHEP: SDP-Offer des Browsers (recvonly) → SDP-Answer (sendonly).
    /// Mehrere Zuschauer gleichzeitig; Rückgabe: Sitzungsnummer (für `Location`/`DELETE`) und SDP-Answer.
    pub fn whep_offer(&self, offer_sdp: &str, token: &str) -> Result<(u64, String), String> {
        self.remove_where(dead);
        if self.viewer_count() >= self.max_viewers {
            return Err(format!("busy: höchstens {} Zuschauer gleichzeitig", self.max_viewers));
        }
        let offer = gst_sdp::SDPMessage::parse_buffer(offer_sdp.as_bytes())
            .map_err(|_| "invalid SDP offer".to_string())?;
        let media_kinds: Vec<String> = (0..offer.medias_len())
            .map(|i| {
                offer
                    .media(i)
                    .and_then(|m| m.media())
                    .unwrap_or("")
                    .to_string()
            })
            .collect();

        let webrtcbin = gst::ElementFactory::make("webrtcbin")
            .property_from_str("bundle-policy", "max-bundle")
            .build()
            .map_err(|e| format!("webrtcbin: {e}"))?;
        crate::ice::configure(&webrtcbin);
        self.pipeline
            .add(&webrtcbin)
            .map_err(|e| format!("add webrtcbin: {e}"))?;
        webrtcbin
            .sync_state_with_parent()
            .map_err(|e| format!("webrtcbin sync: {e}"))?;
        let sid = self.next_session.fetch_add(1, Ordering::Relaxed);
        let state = Arc::new(Mutex::new("new".to_string()));
        let enc_slot: Arc<Mutex<Option<gst::Element>>> = Arc::new(Mutex::new(None));
        {
            let state = state.clone();
            let enc_slot = enc_slot.clone();
            webrtcbin.connect_notify(Some("connection-state"), move |el, _| {
                let s = el.property::<gst_webrtc::WebRTCPeerConnectionState>("connection-state");
                *state.lock().expect("lock poisoned") = format!("{s:?}").to_lowercase();
                // Der Encoder läuft schon vor dem DTLS-Handshake; der erste
                // IDR ging dann ins Leere und der Browser zeigte nur ein
                // Bild und wartete bis zum nächsten regulären Keyframe.
                // Sobald die Verbindung steht, sofort (und zur Sicherheit
                // noch zweimal) einen neuen IDR anfordern.
                if s == gst_webrtc::WebRTCPeerConnectionState::Connected
                    && let Some(enc) = enc_slot.lock().expect("lock poisoned").clone()
                {
                    std::thread::spawn(move || {
                        for delay_ms in [0u64, 400, 800] {
                            std::thread::sleep(Duration::from_millis(delay_ms));
                            request_keyframe(&enc);
                        }
                    });
                }
            });
        }
        self.sessions.lock().expect("lock poisoned").push(Session {
            id: sid,
            token: token.to_string(),
            webrtcbin: webrtcbin.clone(),
            elements: Vec::new(),
            tee_pads: Vec::new(),
            state,
            enc: enc_slot,
            video: false,
        });

        let result = self
            .negotiate(sid, &webrtcbin, offer, offer_sdp, &media_kinds)
            .map(|sdp| (sid, crate::ice::rewrite_candidates(&sdp)));
        if result.is_err() {
            self.remove_where(|s| s.id == sid);
        }
        result
    }

    fn negotiate(
        &self,
        sid: u64,
        webrtcbin: &gst::Element,
        offer: gst_sdp::SDPMessage,
        offer_text: &str,
        kinds: &[String],
    ) -> Result<String, String> {
        // Generische Sende-Transceiver je m-Line (H.264 bzw. Opus ohne
        // Profil-Einschränkung) VOR set-remote-description. Die Pads der
        // Encoder-Zweige (unten) werden MIT Caps angefordert und docken so
        // an den unassoziierten Transceiver der gleichen Art an. Nur
        // Pads mit Caps zu fordern (ohne add-transceiver) machte die
        // Video-m-Line `inactive`: das Profil des x264-Encoders passte
        // nicht zu den Offer-Profilen des Browsers.
        for kind in kinds {
            let caps = match kind.as_str() {
                "video" => gst::Caps::builder("application/x-rtp")
                    .field("media", "video")
                    .field("encoding-name", "H264")
                    .field("clock-rate", 90000i32)
                    .field("ssrc", ssrc(sid, 0))
                    .build(),
                "audio" => gst::Caps::builder("application/x-rtp")
                    .field("media", "audio")
                    .field("encoding-name", "OPUS")
                    .field("clock-rate", 48000i32)
                    .field("ssrc", ssrc(sid, 1))
                    .build(),
                other => return Err(format!("unsupported media in offer: {other}")),
            };
            let tr = webrtcbin.emit_by_name::<gst_webrtc::WebRTCRTPTransceiver>(
                "add-transceiver",
                &[&gst_webrtc::WebRTCRTPTransceiverDirection::Sendonly, &caps],
            );
            // Verlorene Videopakete noch einmal schicken (RFC 4585 NACK): bei kurzer Umlaufzeit billiger als ein neues Bild.
            if kind == "video" {
                tr.set_property("do-nack", true);
            }
        }

        // Encoder-Zweige VOR der Aushandlung an die (jetzt vorhandenen)
        // Transceiver hängen: der Payload-Type kommt aus dem Offer (der
        // Browser bestimmt ihn; der erste passende Codec wird auch von
        // webrtcbin gewählt, das wird unten gegen die Antwort geprüft).
        // Live gefunden: Zweige NACH set-local-description anzuhängen ließ
        // jeden Zweig nach dem ersten Buffer im webrtcbin hängen.
        let video_pt = payload_type(offer_text, "H264");
        let audio_pt = payload_type(offer_text, "opus");
        for (mline, kind) in kinds.iter().enumerate() {
            match kind.as_str() {
                "video" => self.attach_video_branch(sid, webrtcbin, video_pt.unwrap_or(102), mline)?,
                "audio" => self.attach_audio_branch(sid, webrtcbin, audio_pt.unwrap_or(111), mline)?,
                _ => {}
            }
        }

        let offer_desc =
            gst_webrtc::WebRTCSessionDescription::new(gst_webrtc::WebRTCSDPType::Offer, offer);
        wait_promise(webrtcbin, "set-remote-description", &offer_desc)?;

        let (tx, rx) = mpsc::channel();
        let promise = gst::Promise::with_change_func(move |reply| {
            let answer = reply
                .ok()
                .flatten()
                .and_then(|s| s.get::<gst_webrtc::WebRTCSessionDescription>("answer").ok());
            let _ = tx.send(answer);
        });
        webrtcbin.emit_by_name::<()>("create-answer", &[&None::<gst::Structure>, &promise]);
        let answer = rx
            .recv_timeout(Duration::from_secs(5))
            .map_err(|_| "create-answer timed out".to_string())?
            .ok_or("create-answer returned no answer (no common codec? need H.264 + Opus)")?;
        let answer_text = answer
            .sdp()
            .as_text()
            .map_err(|e| format!("sdp as_text: {e}"))?;
        wait_promise(webrtcbin, "set-local-description", &answer)?;

        // Kontrolle: der vom Browser gewählte Payload-Type muss dem
        // entsprechen, mit dem die Zweige vorab gebaut wurden.
        for (name, pt) in [("H264", video_pt), ("opus", audio_pt)] {
            if let (Some(pt), Some(answered)) = (pt, payload_type(&answer_text, name))
                && pt != answered
            {
                return Err(format!(
                    "payload type mismatch for {name}: built {pt}, answered {answered}"
                ));
            }
        }

        let deadline = Instant::now() + Duration::from_secs(5);
        while webrtcbin.property::<gst_webrtc::WebRTCICEGatheringState>("ice-gathering-state")
            != gst_webrtc::WebRTCICEGatheringState::Complete
        {
            if Instant::now() > deadline {
                return Err("ICE gathering timed out".to_string());
            }
            std::thread::sleep(Duration::from_millis(25));
        }
        webrtcbin
            .property::<Option<gst_webrtc::WebRTCSessionDescription>>("local-description")
            .ok_or("no local description")?
            .sdp()
            .as_text()
            .map_err(|e| format!("sdp as_text: {e}"))
    }

    /// Hängt Elemente in die Pipeline, verkettet sie und hebt sie auf deren
    /// Zustand; merkt sie sich für den Abbau.
    fn add_chain(
        &self,
        sid: u64,
        chain: &[gst::Element],
        tee: &gst::Element,
        payloader_to: &gst::Element,
        rtp_caps: &gst::Caps,
        mline: usize,
    ) -> Result<(), String> {
        let tee_pad = tee.request_pad_simple("src_%u").ok_or("tee request pad")?;
        // BLOCKEN, bevor der Pad überhaupt verlinkt wird (live gefunden,
        // Nachtrag 250 — GStreamers dokumentiertes Muster für
        // "Dynamically Changing the Pipeline"): der tee schiebt Puffer auf
        // seinem eigenen Streaming-Thread, sobald der Pad verlinkt ist —
        // ohne diesen Block kann das passieren, WÄHREND die neue Kette
        // unten noch von NULL nach PLAYING wechselt. Die ersten (oder
        // alle) Puffer laufen dann gegen noch nicht bereite Elemente ins
        // Leere, ohne GStreamer-Fehler: ICE/DTLS verhandeln normal
        // (`connected`), aber es fließt dauerhaft kein einziges RTP-Paket
        // — reproduzierbar speziell mit echten Browsern (andere
        // SDP-Form/Timing als das schlanke Test-Chromium), nicht mit
        // headless Chromium alleine.
        let block_id = tee_pad
            .add_probe(
                gst::PadProbeType::BLOCK
                    | gst::PadProbeType::BUFFER
                    | gst::PadProbeType::BUFFER_LIST,
                |_, _| gst::PadProbeReturn::Ok,
            )
            .ok_or("tee pad block probe")?;

        let refs: Vec<&gst::Element> = chain.iter().collect();
        self.pipeline
            .add_many(refs.iter().copied())
            .map_err(|e| format!("add chain: {e}"))?;
        gst::Element::link_many(refs.iter().copied()).map_err(|e| format!("link chain: {e}"))?;
        tee_pad
            .link(&chain[0].static_pad("sink").ok_or("chain sink pad")?)
            .map_err(|e| format!("link tee: {e:?}"))?;
        // Pad MIT Caps anfordern: das legt den (Sende-)Transceiver der
        // passenden Art an, den `set-remote-description` danach mit der
        // m-Line des Offers zusammenführt. Mit `add-transceiver` +
        // `request_pad_simple` entstanden dagegen zusätzliche, nie
        // ausgehandelte Transceiver (mline -1) und die Pads blieben
        // für immer geblockt (live gefunden, Nachtrag 243).
        let tmpl = payloader_to
            .pad_template("sink_%u")
            .ok_or("webrtcbin sink template")?;
        let web_pad = payloader_to
            .request_pad(&tmpl, Some(&format!("sink_{mline}")), Some(rtp_caps))
            .ok_or("webrtcbin request sink pad")?;
        chain
            .last()
            .and_then(|p| p.static_pad("src"))
            .ok_or("payloader src pad")?
            .link(&web_pad)
            .map_err(|e| format!("link webrtcbin: {e:?}"))?;
        for el in chain {
            el.sync_state_with_parent()
                .map_err(|e| format!("sync chain: {e}"))?;
        }
        tee_pad.remove_probe(block_id);
        let mut guard = self.sessions.lock().expect("lock poisoned");
        let session = guard.iter_mut().find(|x| x.id == sid).ok_or("session vanished")?;
        session.elements.extend(chain.iter().cloned());
        session.tee_pads.push((tee.clone(), tee_pad));
        Ok(())
    }

    /// Liefert den laufenden gemeinsamen Encoder, sonst baut er ihn.
    fn shared_encoder(&self) -> Result<(gst::Element, gst::Element), String> {
        let mut slot = self.venc.lock().expect("lock poisoned");
        if let Some(s) = slot.as_ref() {
            return Ok((s.tee.clone(), s.enc.clone()));
        }
        let c = &self.config;
        // Bewusst ohne Bildrate: `max-rate` wirft nur überzählige Bilder weg, eine feste Rate in den Caps ließe `videorate`
        // jedes Bild bis zum nächsten festhalten (oder das Bild einfrieren).
        let raw_caps = gst::Caps::builder("video/x-raw")
            .field("format", "I420")
            .field("width", c.width as i32)
            .field("height", c.height as i32)
            .build();
        let fps = (c.fps_num / c.fps_den.max(1)).max(1);
        let enc = gst::ElementFactory::make("x264enc")
            .property_from_str("tune", "zerolatency")
            .property_from_str("speed-preset", "ultrafast")
            .property("bitrate", c.bitrate_kbps)
            // Volle Bilder nur alle 10 s und auf Anforderung (neuer Zuschauer, Paketverlust): keine sekündlichen Datenspitzen.
            .property("key-int-max", fps * 10)
            .property("vbv-buf-capacity", 100u32)
            .property("bframes", 0u32)
            .build()
            .map_err(|e| format!("x264enc: {e}"))?;
        let tee = gst::ElementFactory::make("tee")
            .property("allow-not-linked", true)
            .build()
            .map_err(|e| format!("tee: {e}"))?;
        let elements = vec![
            gst::ElementFactory::make("queue")
                .property_from_str("leaky", "downstream")
                .property("max-size-buffers", 1u32)
                .build()
                .map_err(|e| format!("queue: {e}"))?,
            make("videoconvert")?,
            make("videoscale")?,
            // skip-to-first: die Quelle liefert PTS = Pipeline-Laufzeit (Minuten),
            // der Zweig beginnt aber live mit Segment 0 — ohne dies füllt
            // videorate die Lücke mit Wiederholungen des ersten Bildes
            // (Standbild ~30 s, dann Ruckeln, bis es aufgeholt hat).
            gst::ElementFactory::make("videorate")
                .property("skip-to-first", true)
                .property("max-rate", fps as i32)
                .build()
                .map_err(|e| format!("videorate: {e}"))?,
            gst::ElementFactory::make("capsfilter")
                .property("caps", &raw_caps)
                .build()
                .map_err(|e| format!("capsfilter: {e}"))?,
            enc.clone(),
            make("h264parse")?,
            tee.clone(),
        ];
        draw_strip_while_measuring(&enc, self.strip_until.clone());
        probe_encoder(&enc, self.stages.clone());
        let source_pad = self.video_tee.request_pad_simple("src_%u").ok_or("tee request pad")?;
        // Erst blocken, dann anbauen (s. `add_chain`).
        let block_id = source_pad
            .add_probe(gst::PadProbeType::BLOCK | gst::PadProbeType::BUFFER | gst::PadProbeType::BUFFER_LIST, |_, _| gst::PadProbeReturn::Ok)
            .ok_or("tee pad block probe")?;
        self.pipeline.add_many(elements.iter()).map_err(|e| format!("add encoder: {e}"))?;
        gst::Element::link_many(elements.iter()).map_err(|e| format!("link encoder: {e}"))?;
        source_pad
            .link(&elements[0].static_pad("sink").ok_or("encoder sink pad")?)
            .map_err(|e| format!("link tee: {e:?}"))?;
        for el in elements.iter().rev() {
            el.sync_state_with_parent().map_err(|e| format!("sync encoder: {e}"))?;
        }
        source_pad.remove_probe(block_id);
        *slot = Some(SharedEncoder { elements, source_pad, tee: tee.clone(), enc: enc.clone() });
        Ok((tee, enc))
    }

    fn attach_video_branch(
        &self,
        sid: u64,
        webrtcbin: &gst::Element,
        pt: u32,
        mline: usize,
    ) -> Result<(), String> {
        // Erst vormerken, dann den Encoder holen: sonst könnte ein gleichzeitiger Abbau ihn dazwischen entfernen.
        if let Some(s) = self.sessions.lock().expect("lock poisoned").iter_mut().find(|x| x.id == sid) {
            s.video = true;
        }
        let (enc_tee, enc) = self.shared_encoder()?;
        let queue = gst::ElementFactory::make("queue")
            .property_from_str("leaky", "downstream")
            .property("max-size-buffers", 5u32)
            .property("max-size-bytes", 0u32)
            .property("max-size-time", 0u64)
            .build()
            .map_err(|e| format!("queue: {e}"))?;
        // Verwirft die Warteschlange kodierte Bilder, fehlen dem Decoder Bezüge: neues volles Bild anfordern.
        {
            let enc = enc.downgrade();
            queue.connect("overrun", false, move |_| {
                if let Some(enc) = enc.upgrade() {
                    request_keyframe(&enc);
                }
                None
            });
        }
        let chain = vec![
            queue,
            gst::ElementFactory::make("rtph264pay")
                .property("pt", pt)
                .property("ssrc", ssrc(sid, 0))
                .property("config-interval", -1i32)
                .build()
                .map_err(|e| format!("rtph264pay: {e}"))?,
        ];
        // Der Payloader meldet `profile-level-id`/`sprop-parameter-sets`
        // des x264-Streams (z. B. 42c01f) in seinen Caps; webrtcbin
        // gleicht diese exakt mit den Profilen des Browser-Offers ab
        // (42e01f/42001f/...) und ließ die Video-m-Line sonst
        // unbeantwortet (Transceiver ohne Treffer, kein RTP). SPS/PPS
        // kommen ohnehin inline (`config-interval=-1`), also die Felder
        // aus dem Caps-Event streichen.
        //
        // NICHT versuchen, das x264enc-Profil per zusätzlichem Capsfilter
        // (z. B. `video/x-h264,profile=constrained-baseline`) VOR
        // rtph264pay festzulegen (live gefunden, Nachtrag 248/249): in
        // dieser Architektur wird die Kette live an eine bereits
        // PLAYING-Pipeline angehängt (`sync_state_with_parent()`, kein
        // NULL→PAUSED→PLAYING-Durchlauf von Anfang an) — der zusätzliche
        // harte Caps-Zwang blockiert dort die Caps-Aushandlung komplett:
        // die Sitzung verhandelt ICE/DTLS normal (`connected`), sendet
        // aber danach dauerhaft NULL RTP-Pakete (kein einziges
        // `inbound-rtp` in `pc.getStats()`). Isoliert per `gst-launch`
        // (statischer Pipeline-Aufbau) funktioniert derselbe Capsfilter
        // einwandfrei — das Problem ist spezifisch für den Live-Anbau.
        if let Some(pad) = chain.last().and_then(|p| p.static_pad("src")) {
            pad.add_probe(gst::PadProbeType::EVENT_DOWNSTREAM, |_, info| {
                if let Some(gst::PadProbeData::Event(ev)) = &info.data
                    && let gst::EventView::Caps(c) = ev.view()
                {
                    let mut caps = c.caps().to_owned();
                    if let Some(s) = caps.make_mut().structure_mut(0) {
                        s.remove_fields(["profile-level-id", "sprop-parameter-sets", "profile"]);
                    }
                    info.data = Some(gst::PadProbeData::Event(gst::event::Caps::new(&caps)));
                }
                gst::PadProbeReturn::Ok
            });
        }
        let rtp_caps = gst::Caps::builder("application/x-rtp")
            .field("media", "video")
            .field("encoding-name", "H264")
            .field("clock-rate", 90000i32)
            .field("payload", pt as i32)
            .field("ssrc", ssrc(sid, 0))
            .build();
        if let Some(slot) = self.sessions.lock().expect("lock poisoned").iter().find(|x| x.id == sid).map(|x| x.enc.clone()) {
            *slot.lock().expect("lock poisoned") = Some(enc);
        }
        self.add_chain(sid, &chain, &enc_tee, webrtcbin, &rtp_caps, mline)
    }

    fn attach_audio_branch(
        &self,
        sid: u64,
        webrtcbin: &gst::Element,
        pt: u32,
        mline: usize,
    ) -> Result<(), String> {
        let raw_caps = gst::Caps::builder("audio/x-raw")
            .field("rate", self.config.sample_rate as i32)
            .field("channels", self.config.channels as i32)
            .build();
        let chain = vec![
            gst::ElementFactory::make("queue")
                .property_from_str("leaky", "downstream")
                // Zeitbasiert (300 ms) statt 8 Puffer: bei kurzer CPU-Last
                // verwarf die kleine Queue Opus-Blöcke → abgehacktes Audio.
                .property("max-size-buffers", 0u32)
                .property("max-size-bytes", 0u32)
                .property("max-size-time", 300_000_000u64)
                .build()
                .map_err(|e| format!("queue: {e}"))?,
            make("audioconvert")?,
            make("audioresample")?,
            gst::ElementFactory::make("capsfilter")
                .property("caps", &raw_caps)
                .build()
                .map_err(|e| format!("capsfilter: {e}"))?,
            gst::ElementFactory::make("opusenc")
                .property_from_str("frame-size", "10")
                .build()
                .map_err(|e| format!("opusenc: {e}"))?,
            gst::ElementFactory::make("rtpopuspay")
                .property("pt", pt)
                .property("ssrc", ssrc(sid, 1))
                .build()
                .map_err(|e| format!("rtpopuspay: {e}"))?,
        ];
        let rtp_caps = gst::Caps::builder("application/x-rtp")
            .field("media", "audio")
            .field("encoding-name", "OPUS")
            .field("clock-rate", 48000i32)
            .field("payload", pt as i32)
            .field("ssrc", ssrc(sid, 1))
            .build();
        self.add_chain(sid, &chain, &self.audio_tee, webrtcbin, &rtp_caps, mline)
    }
}

impl Drop for Monitor {
    fn drop(&mut self) {
        self.shutdown.store(true, Ordering::Relaxed);
        self.teardown();
        self.disconnect_video();
        self.disconnect_audio();
        let _ = self.pipeline.set_state(gst::State::Null);
    }
}

fn wait_promise(
    webrtcbin: &gst::Element,
    signal: &str,
    desc: &gst_webrtc::WebRTCSessionDescription,
) -> Result<(), String> {
    let (tx, rx) = mpsc::channel();
    let promise = gst::Promise::with_change_func(move |_| {
        let _ = tx.send(());
    });
    webrtcbin.emit_by_name::<()>(signal, &[desc, &promise]);
    rx.recv_timeout(Duration::from_secs(5))
        .map_err(|_| format!("{signal} timed out"))
}

/// Payload-Type des Codecs `name` (Groß-/Kleinschreibung egal) aus einem
/// SDP-Text (`a=rtpmap:<pt> <name>/<rate>`).
fn payload_type(sdp: &str, name: &str) -> Option<u32> {
    sdp.lines().find_map(|line| {
        let rest = line.trim().strip_prefix("a=rtpmap:")?;
        let (pt, codec) = rest.split_once(' ')?;
        codec
            .to_ascii_lowercase()
            .starts_with(&format!("{}/", name.to_ascii_lowercase()))
            .then(|| pt.parse().ok())?
    })
}

#[cfg(test)]
mod tests {
    use super::payload_type;

    #[test]
    fn finds_payload_types_case_insensitively() {
        let sdp = "m=audio 9 UDP/TLS/RTP/SAVPF 111\r\na=rtpmap:111 OPUS/48000/2\r\nm=video 9 X 102\r\na=rtpmap:102 H264/90000\r\n";
        assert_eq!(payload_type(sdp, "opus"), Some(111));
        assert_eq!(payload_type(sdp, "H264"), Some(102));
        assert_eq!(payload_type(sdp, "VP8"), None);
    }
}

#[cfg(test)]
mod multi_viewer_tests {
    use super::aggregate_state;

    fn st(v: &[&str]) -> Vec<String> {
        v.iter().map(|s| s.to_string()).collect()
    }

    #[test]
    fn aggregate_state_follows_any_connected_viewer() {
        assert_eq!(aggregate_state(&[]), "none");
        assert_eq!(aggregate_state(&st(&["connecting"])), "connecting");
        assert_eq!(aggregate_state(&st(&["failed", "connected", "new"])), "connected");
        assert_eq!(aggregate_state(&st(&["failed", "connecting"])), "connecting");
    }
}
