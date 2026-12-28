//! WebRTC-Ingest (Smartphone-Kamera → MXL), Nachtrag 240/241.
//!
//! Aufbau: EINE dauerhafte Pipeline mit den MXL-Ausgängen (Video + Audio)
//! und je einem `identity` als festem Andockpunkt davor. Jede WHIP-Sitzung
//! fügt ihr eigenes `webrtcbin` samt Depayloader/Decoder zur laufenden
//! Pipeline hinzu und entfernt es beim Beenden wieder — die MXL-Flows
//! bleiben dabei bestehen (kein Flow-Neuaufbau bei jedem Handy-Reconnect;
//! Mixer/Viewer, die den Flow schon kennen, sehen nur eine Pause).
//!
//! Codec: Video H.264 (Handys kodieren hardwarebeschleunigt), Audio Opus.
//! Die WHIP-Signalisierung (POST SDP-Offer → SDP-Answer) ist selbst
//! gebaut, weil die gst-plugins-rs-Elemente (`whipserversrc`) hier nicht
//! installiert sind. Nicht-Trickle: die Antwort enthält alle lokalen
//! ICE-Kandidaten (im LAN nach Millisekunden fertig).

use std::collections::VecDeque;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex, mpsc};
use std::time::{Duration, Instant};

use gstreamer as gst;
use gstreamer_sdp as gst_sdp;
use gstreamer_video as gst_video;
use gstreamer_video::prelude::*;
use gstreamer_webrtc as gst_webrtc;
use omp_mediaio::Output;
use omp_mediaio::preview;
use omp_mediaio::mxl::{MxlAudioOutput, MxlContext, MxlVideoOutput};
use tokio::sync::mpsc::UnboundedSender;

pub enum Event {
    Error(String),
}

pub struct Config {
    pub domain: String,
    pub flow_id: String,
    pub audio_flow_id: String,
    pub label: String,
    pub width: u32,
    pub height: u32,
    pub fps_num: u32,
    pub fps_den: u32,
    pub sample_rate: u32,
    pub channels: u32,
    /// webrtcbin-Jitterbuffer in ms — der eigentliche Latenz-Regler
    /// (Default von webrtcbin: 200 ms, für LAN zu viel).
    pub latency_ms: u32,
}

// ---------------------------------------------------------------------
// Latenzmessung (Schritt 2): Zeitstempel-Streifen im Bild
// ---------------------------------------------------------------------

use omp_mediaio::camtest::EdgeTimer;
use omp_mediaio::tsstrip::decode_luma8 as decode_timestamp_strip;

const LATENCY_WINDOW: usize = 50;
/// Ohne neue Messung länger als so lange → Wert gilt als veraltet (`null`).
const LATENCY_STALE: Duration = Duration::from_secs(3);

/// Gleitendes Fenster der zuletzt gemessenen Glas-zu-Glas-Latenzen (ms).
#[derive(Default)]
pub struct LatencyStats {
    inner: Mutex<LatencyInner>,
}

#[derive(Default)]
struct LatencyInner {
    window: VecDeque<f64>,
    last_at: Option<Instant>,
}

impl LatencyStats {
    fn record(&self, ms: f64) {
        let mut g = self.inner.lock().expect("lock poisoned");
        if g.window.len() == LATENCY_WINDOW {
            g.window.pop_front();
        }
        g.window.push_back(ms);
        g.last_at = Some(Instant::now());
    }

    /// (Mittel, Letzter, Maximum) über das Fenster; `None`, wenn keine
    /// frische Messung vorliegt.
    pub fn snapshot(&self) -> Option<(f64, f64, f64)> {
        let g = self.inner.lock().expect("lock poisoned");
        if g.last_at?.elapsed() > LATENCY_STALE || g.window.is_empty() {
            return None;
        }
        let avg = g.window.iter().sum::<f64>() / g.window.len() as f64;
        let max = g.window.iter().cloned().fold(f64::MIN, f64::max);
        Some((avg, *g.window.back()?, max))
    }
}

/// Vorschaubild wie bei den anderen Quellen: klein und langsam, nur zum Erkennen.
const PREVIEW_WIDTH: u32 = 320;
const PREVIEW_HEIGHT: u32 = 180;
const PREVIEW_FPS: i32 = 5;
const PREVIEW_JPEG_QUALITY: i32 = 70;

fn now_epoch_ms() -> u64 {
    std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|d| d.as_millis() as u64)
        .unwrap_or(0)
}

/// Server-Uhrzeit für die Uhrenabgleich-Route der Sendeseite.
pub fn server_epoch_ms() -> u64 {
    now_epoch_ms()
}

/// Messung einer gefilmten Prüftafel (`testsignal.html`, `omp_mediaio::camtest`).
#[derive(Default)]
pub struct CamTest {
    video: Mutex<EdgeTimer>,
    audio: Mutex<EdgeTimer>,
}

impl CamTest {
    /// (Bild, Ton) in ms; `None`, solange keine Prüftafel erkannt wird.
    pub fn latencies(&self) -> (Option<f64>, Option<f64>) {
        let now = now_epoch_ms();
        (self.video.lock().expect("lock poisoned").latency_ms(now), self.audio.lock().expect("lock poisoned").latency_ms(now))
    }
}

/// Mittlere Helligkeit (jedes 8. Pixel jeder 8. Zeile) hinter dem Video-Decoder.
fn install_cam_video_probe(decoder_src: &gst::Pad, test: Arc<CamTest>) {
    decoder_src.add_probe(gst::PadProbeType::BUFFER, move |pad, info| {
        let now = now_epoch_ms();
        if let Some(buffer) = info.buffer()
            && let Some(vinfo) = pad.current_caps().and_then(|c| gst_video::VideoInfo::from_caps(&c).ok())
            && let Ok(frame) = gst_video::VideoFrameRef::from_buffer_ref_readable(buffer, &vinfo)
            && let Ok(luma) = frame.plane_data(0)
        {
            let (width, stride) = (vinfo.width() as usize, frame.plane_stride()[0] as usize);
            let (mut sum, mut n) = (0u64, 0u64);
            for row in luma.chunks(stride.max(1)).take(vinfo.height() as usize).step_by(8) {
                for px in row.iter().take(width).step_by(8) {
                    sum += u64::from(*px);
                    n += 1;
                }
            }
            test.video.lock().expect("lock poisoned").feed(now, sum as f64 / n.max(1) as f64, 60.0);
        }
        gst::PadProbeReturn::Ok
    });
}

/// Spitzenpegel hinter dem Opus-Decoder (S16LE); der Zeitpunkt wird auf das erste laute Sample im Puffer gelegt.
fn install_cam_audio_probe(decoder_src: &gst::Pad, test: Arc<CamTest>) {
    decoder_src.add_probe(gst::PadProbeType::BUFFER, move |pad, info| {
        let now = now_epoch_ms();
        if let Some(buffer) = info.buffer()
            && let Some(caps) = pad.current_caps()
            && let Some(s) = caps.structure(0)
            && s.get::<&str>("format").is_ok_and(|f| f == "S16LE")
            && let (Ok(channels), Ok(rate)) = (s.get::<i32>("channels"), s.get::<i32>("rate"))
            && let Ok(map) = buffer.map_readable()
        {
            let samples: Vec<i32> = map.chunks_exact(2).map(|b| i32::from(i16::from_le_bytes([b[0], b[1]])).abs()).collect();
            let peak = samples.iter().copied().max().unwrap_or(0);
            let first = samples.iter().position(|v| *v > peak / 2).unwrap_or(0) / channels.max(1) as usize;
            let at = now + (first as u64 * 1000 / rate.max(1) as u64);
            test.audio.lock().expect("lock poisoned").feed(at, f64::from(peak), 3000.0);
        }
        gst::PadProbeReturn::Ok
    });
}

fn install_latency_probe(decoder_src: &gst::Pad, stats: Arc<LatencyStats>) {
    decoder_src.add_probe(gst::PadProbeType::BUFFER, move |pad, info| {
        let Some(buffer) = info.buffer() else {
            return gst::PadProbeReturn::Ok;
        };
        let Some(caps) = pad.current_caps() else {
            return gst::PadProbeReturn::Ok;
        };
        let Ok(vinfo) = gst_video::VideoInfo::from_caps(&caps) else {
            return gst::PadProbeReturn::Ok;
        };
        if let Ok(frame) = gst_video::VideoFrameRef::from_buffer_ref_readable(buffer, &vinfo)
            && let Ok(luma) = frame.plane_data(0)
            && let Some(ts) = decode_timestamp_strip(
                luma,
                frame.plane_stride()[0] as usize,
                vinfo.width() as usize,
                vinfo.height() as usize,
            )
        {
            let lat = now_epoch_ms() as f64 - ts as f64;
            if lat.abs() < 60_000.0 {
                stats.record(lat);
            }
        }
        gst::PadProbeReturn::Ok
    });
}

/// Ein laufender WHIP-Peer: sein `webrtcbin` plus alle für ihn zur
/// Pipeline hinzugefügten Elemente (zum sauberen Entfernen).
struct Session {
    webrtcbin: gst::Element,
    elements: Arc<Mutex<Vec<gst::Element>>>,
}

pub struct Gateway {
    pipeline: gst::Pipeline,
    video_tail: gst::Element,
    audio_tail: gst::Element,
    preview: Arc<preview::Broadcaster>,
    _video_out: MxlVideoOutput,
    _audio_out: MxlAudioOutput,
    session: Mutex<Option<Session>>,
    connection_state: Arc<Mutex<String>>,
    latency_ms: u32,
    pub heartbeat: Arc<AtomicU64>,
    shutdown: Arc<AtomicBool>,
    latency: Arc<LatencyStats>,
    cam_test: Arc<CamTest>,
    /// Anzahl der bisher am Video-Ausgang angekommenen Bilder (für den BCP-008-Sender-Monitor).
    frames: Arc<AtomicU64>,
}

impl Gateway {
    pub fn new(config: Config, preview: Arc<preview::Broadcaster>, tx: UnboundedSender<Event>) -> Result<Arc<Self>, String> {
        gst::init().map_err(|e| format!("gst init failed: {e}"))?;
        let context = Arc::new(MxlContext::new(&config.domain)?);
        let pipeline = gst::Pipeline::new();

        let make = |name: &str| {
            gst::ElementFactory::make(name)
                .build()
                .map_err(|e| format!("{name}: {e}"))
        };
        let video_tail = make("identity")?;
        let audio_tail = make("identity")?;
        pipeline
            .add_many([&video_tail, &audio_tail])
            .map_err(|e| format!("pipeline add: {e}"))?;

        // Seitenverhältnis erhalten: ohne festes Pixel-Seitenverhältnis 1:1 verzerrt `videoscale` ein Hochformat-Bild auf das
        // Querformat des Flows, statt Balken zu setzen (MXL kennt kein Pixel-Seitenverhältnis).
        let video_fit = make("videoscale")?;
        let video_square = gst::ElementFactory::make("capsfilter")
            .property(
                "caps",
                gst::Caps::builder("video/x-raw")
                    .field("width", config.width as i32)
                    .field("height", config.height as i32)
                    .field("pixel-aspect-ratio", gst::Fraction::new(1, 1))
                    .build(),
            )
            .build()
            .map_err(|e| format!("capsfilter: {e}"))?;
        pipeline.add_many([&video_fit, &video_square]).map_err(|e| format!("pipeline add: {e}"))?;
        gst::Element::link_many([&video_tail, &video_fit, &video_square]).map_err(|e| format!("link video fit: {e}"))?;
        // MXL-Ausgang und Vorschaubild (`previewUrl`, z. B. die Bus-Tasten des Bildmischers) teilen sich das Bild.
        let video_tee = make("tee")?;
        let mxl_queue = make("queue")?;
        pipeline.add_many([&video_tee, &mxl_queue]).map_err(|e| format!("pipeline add: {e}"))?;
        gst::Element::link_many([&video_square, &video_tee, &mxl_queue]).map_err(|e| format!("link video tee: {e}"))?;
        // Das Handybild hat keine feste Bildrate, der Vorschauzweig (`videorate drop-only`) braucht eine: eigene Ratenwandlung
        // davor. Die verwerfende Queue hält eine langsame Vorschau vom Programmweg fern.
        let preview_queue = gst::ElementFactory::make("queue")
            .property_from_str("leaky", "downstream")
            .property("max-size-buffers", 2u32)
            .build()
            .map_err(|e| format!("queue (preview): {e}"))?;
        let preview_rate = make("videorate")?;
        let preview_fixed = gst::ElementFactory::make("capsfilter")
            .property("caps", gst::Caps::builder("video/x-raw").field("framerate", gst::Fraction::new(PREVIEW_FPS, 1)).build())
            .build()
            .map_err(|e| format!("capsfilter (preview): {e}"))?;
        pipeline.add_many([&preview_queue, &preview_rate, &preview_fixed]).map_err(|e| format!("pipeline add: {e}"))?;
        gst::Element::link_many([&video_tee, &preview_queue, &preview_rate, &preview_fixed]).map_err(|e| format!("link preview: {e}"))?;
        preview::build_mjpeg_branch(&pipeline, &preview_fixed, &preview, PREVIEW_WIDTH, PREVIEW_HEIGHT, PREVIEW_FPS, PREVIEW_JPEG_QUALITY)?;
        let video_out = MxlVideoOutput::new(
            &pipeline,
            &mxl_queue,
            context.clone(),
            &config.flow_id,
            &config.label,
            config.width,
            config.height,
            config.fps_num,
            config.fps_den,
            Arc::new(AtomicU64::new(0)),
        )?;
        video_out.set_active(true);
        let audio_out = MxlAudioOutput::new(
            &pipeline,
            &audio_tail,
            context,
            &config.audio_flow_id,
            &format!("{} Audio", config.label),
            config.sample_rate,
            config.channels,
        )?;
        audio_out.set_active(true);

        // Ohne eingehende Daten prerollen die MXL-Appsinks nie (der
        // Audio-Appsink in omp-mediaio ist bewusst `async`) — die Pipeline
        // bliebe bei einem ASYNC-Zustandswechsel in READY hängen, bekäme
        // keine Clock, und der webrtcbin-Jitterbuffer gäbe nie ein Bild
        // aus (live gefunden, Nachtrag 241). Deshalb hier (nicht in der
        // gemeinsamen Bibliothek) alle Appsinks auf `async=false`.
        for el in pipeline.iterate_elements().into_iter().flatten() {
            if el.factory().is_some_and(|f| f.name() == "appsink") {
                el.set_property("async", false);
            }
        }
        pipeline
            .set_state(gst::State::Playing)
            .map_err(|e| format!("set state playing: {e}"))?;

        let frames = Arc::new(AtomicU64::new(0));
        if let Some(pad) = video_tail.static_pad("src") {
            let frames = frames.clone();
            pad.add_probe(gst::PadProbeType::BUFFER, move |_, _| {
                frames.fetch_add(1, Ordering::Relaxed);
                gst::PadProbeReturn::Ok
            });
        }

        let shutdown = Arc::new(AtomicBool::new(false));
        let heartbeat = Arc::new(AtomicU64::new(0));

        // Bus-Wächter ohne GLib-MainLoop: meldet Pipeline-Fehler und tickt
        // den Liveness-Heartbeat.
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
            pipeline,
            video_tail,
            audio_tail,
            preview,
            _video_out: video_out,
            _audio_out: audio_out,
            session: Mutex::new(None),
            connection_state: Arc::new(Mutex::new("none".to_string())),
            latency_ms: config.latency_ms,
            heartbeat,
            cam_test: Arc::default(),
            shutdown,
            latency: Arc::new(LatencyStats::default()),
            frames,
        }))
    }

    pub fn frames(&self) -> u64 {
        self.frames.load(Ordering::Relaxed)
    }

    pub fn media_ready(&self) -> bool {
        self._video_out.flowed_handle().load(Ordering::Relaxed)
    }

    pub fn connection_state(&self) -> String {
        self.connection_state.lock().expect("lock poisoned").clone()
    }

    pub fn latency_stats(&self) -> Option<(f64, f64, f64)> {
        self.latency.snapshot()
    }

    pub fn cam_test(&self) -> (Option<f64>, Option<f64>) {
        self.cam_test.latencies()
    }

    pub fn latency_ms(&self) -> u32 {
        self.latency_ms
    }

    /// Beendet die laufende Sitzung (falls vorhanden). Die MXL-Flows
    /// bleiben bestehen.
    pub fn teardown(&self) {
        let Some(session) = self.session.lock().expect("lock poisoned").take() else {
            return;
        };
        // Ohne Handy kein stehengebliebenes Vorschaubild.
        self.preview.reset();
        let _ = session.webrtcbin.set_state(gst::State::Null);
        for el in session.elements.lock().expect("lock poisoned").drain(..) {
            let _ = el.set_state(gst::State::Null);
            let _ = self.pipeline.remove(&el);
        }
        let _ = self.pipeline.remove(&session.webrtcbin);
        *self.connection_state.lock().expect("lock poisoned") = "none".to_string();
    }

    /// WHIP: nimmt ein SDP-Offer an und liefert das SDP-Answer. Eine
    /// bereits laufende Sitzung wird ersetzt (eine Kamera je Node).
    pub fn whip_offer(&self, offer_sdp: &str) -> Result<String, String> {
        self.teardown();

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
            .property("latency", self.latency_ms)
            .build()
            .map_err(|e| format!("webrtcbin: {e}"))?;
        let elements: Arc<Mutex<Vec<gst::Element>>> = Arc::new(Mutex::new(Vec::new()));

        {
            let pipeline = self.pipeline.clone();
            let video_tail = self.video_tail.clone();
            let audio_tail = self.audio_tail.clone();
            let elements = elements.clone();
            let latency = self.latency.clone();
            let cam_test = self.cam_test.clone();
            webrtcbin.connect_pad_added(move |_, pad| {
                if pad.direction() != gst::PadDirection::Src {
                    return;
                }
                if let Err(e) = attach_receive_chain(
                    &pipeline,
                    pad,
                    &video_tail,
                    &audio_tail,
                    &elements,
                    &latency,
                    &cam_test,
                ) {
                    eprintln!("omp-webrtc-gateway: receive chain failed: {e}");
                }
            });
        }
        {
            let state = self.connection_state.clone();
            webrtcbin.connect_notify(Some("connection-state"), move |el, _| {
                let s = el.property::<gst_webrtc::WebRTCPeerConnectionState>("connection-state");
                *state.lock().expect("lock poisoned") = format!("{s:?}").to_lowercase();
            });
        }

        crate::ice::configure(&webrtcbin);
        self.pipeline
            .add(&webrtcbin)
            .map_err(|e| format!("pipeline add webrtcbin: {e}"))?;
        webrtcbin
            .sync_state_with_parent()
            .map_err(|e| format!("webrtcbin sync state: {e}"))?;
        *self.session.lock().expect("lock poisoned") = Some(Session {
            webrtcbin: webrtcbin.clone(),
            elements,
        });

        let result = negotiate(&webrtcbin, offer, &media_kinds)
            .map(|sdp| crate::ice::rewrite_candidates(&sdp));
        if result.is_err() {
            self.teardown();
        }
        result
    }
}

impl Drop for Gateway {
    fn drop(&mut self) {
        self.shutdown.store(true, Ordering::Relaxed);
        self.teardown();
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

fn negotiate(
    webrtcbin: &gst::Element,
    offer: gst_sdp::SDPMessage,
    media_kinds: &[String],
) -> Result<String, String> {
    // Empfangs-Transceiver je m-Line VOR set-remote-description anlegen
    // (webrtcbin 1.22 legt sonst erst beim Answer welche an, ein
    // Codec-Wunsch griffe ins Leere): genau H.264 bzw. Opus, damit nichts
    // anderes ausgehandelt wird. Reihenfolge = m-Line-Reihenfolge.
    for kind in media_kinds {
        let caps = match kind.as_str() {
            "video" => gst::Caps::builder("application/x-rtp")
                .field("media", "video")
                .field("encoding-name", "H264")
                .field("clock-rate", 90000i32)
                .build(),
            "audio" => gst::Caps::builder("application/x-rtp")
                .field("media", "audio")
                .field("encoding-name", "OPUS")
                .field("clock-rate", 48000i32)
                .build(),
            other => return Err(format!("unsupported media in offer: {other}")),
        };
        let transceiver = webrtcbin.emit_by_name::<gst_webrtc::WebRTCRTPTransceiver>(
            "add-transceiver",
            &[&gst_webrtc::WebRTCRTPTransceiverDirection::Recvonly, &caps],
        );
        // Verlorene Bildpakete neu anfordern (sonst rechnet der Decoder mit Lücken weiter).
        if kind == "video" {
            transceiver.set_property("do-nack", true);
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
    wait_promise(webrtcbin, "set-local-description", &answer)?;

    // Nicht-Trickle: auf abgeschlossenes ICE-Gathering warten.
    let deadline = Instant::now() + Duration::from_secs(5);
    while webrtcbin.property::<gst_webrtc::WebRTCICEGatheringState>("ice-gathering-state")
        != gst_webrtc::WebRTCICEGatheringState::Complete
    {
        if Instant::now() > deadline {
            return Err("ICE gathering timed out".to_string());
        }
        std::thread::sleep(Duration::from_millis(25));
    }

    let local = webrtcbin
        .property::<Option<gst_webrtc::WebRTCSessionDescription>>("local-description")
        .ok_or("no local description")?;
    local
        .sdp()
        .as_text()
        .map_err(|e| format!("sdp as_text: {e}"))
}

/// Hängt an einen neuen webrtcbin-Src-Pad die passende Empfangskette
/// (Depayloader → [Parser →] Decoder) und verbindet sie mit dem festen
/// Andockpunkt der MXL-Ausgänge.
fn attach_receive_chain(
    pipeline: &gst::Pipeline,
    pad: &gst::Pad,
    video_tail: &gst::Element,
    audio_tail: &gst::Element,
    elements: &Arc<Mutex<Vec<gst::Element>>>,
    latency: &Arc<LatencyStats>,
    cam_test: &Arc<CamTest>,
) -> Result<(), String> {
    let caps = pad.current_caps().unwrap_or_else(|| pad.query_caps(None));
    let structure = caps.structure(0).ok_or("pad without caps")?;
    let media = structure
        .get::<&str>("media")
        .map_err(|e| format!("media: {e}"))?;

    let make = |name: &str| -> Result<gst::Element, String> {
        gst::ElementFactory::make(name)
            .build()
            .map_err(|e| format!("{name}: {e}"))
    };

    let (chain, tail): (Vec<gst::Element>, &gst::Element) = match media {
        "video" => (
            vec![
                // Bei Paketverlust ein neues Schlüsselbild anfordern und bis dahin das letzte gute Bild stehen lassen; ohne
                // das zeigte der Decoder graue Kantenbilder, bis irgendwann von selbst ein Schlüsselbild kam.
                gst::ElementFactory::make("rtph264depay")
                    .property("request-keyframe", true)
                    .property("wait-for-keyframe", true)
                    .build()
                    .map_err(|e| format!("rtph264depay: {e}"))?,
                make("h264parse")?,
                // max-threads=1: Frame-Threading würde mehrere Bilder
                // Latenz einbauen.
                gst::ElementFactory::make("avdec_h264")
                    .property("max-threads", 1i32)
                    .build()
                    .map_err(|e| format!("avdec_h264: {e}"))?,
                // Thread-Grenze: Decode läuft auf dem Jitterbuffer-Thread,
                // Skalieren + v210-Wandlung (MxlVideoOutput) auf eigenem
                // Thread statt alles seriell auf einem Kern (~60 %).
                gst::ElementFactory::make("queue")
                    .property("max-size-buffers", 3u32)
                    .property("max-size-bytes", 0u32)
                    .property("max-size-time", 0u64)
                    .build()
                    .map_err(|e| format!("queue: {e}"))?,
            ],
            video_tail,
        ),
        "audio" => (vec![make("rtpopusdepay")?, make("opusdec")?], audio_tail),
        other => return Err(format!("unsupported media {other}")),
    };

    let refs: Vec<&gst::Element> = chain.iter().collect();
    pipeline
        .add_many(refs.iter().copied())
        .map_err(|e| format!("add chain: {e}"))?;
    gst::Element::link_many(refs.iter().copied()).map_err(|e| format!("link chain: {e}"))?;
    chain
        .last()
        .expect("non-empty")
        .link(tail)
        .map_err(|e| format!("link tail: {e}"))?;
    for el in &chain {
        el.sync_state_with_parent()
            .map_err(|e| format!("sync chain: {e}"))?;
    }
    let first_sink = chain[0]
        .static_pad("sink")
        .ok_or("depay without sink pad")?;
    pad.link(&first_sink)
        .map_err(|e| format!("link pad: {e:?}"))?;
    if media == "video"
        && let Some(src) = chain
            .len()
            .checked_sub(2)
            .and_then(|i| chain[i].static_pad("src"))
    {
        install_latency_probe(&src, latency.clone());
        install_cam_video_probe(&src, cam_test.clone());
    }
    if media == "audio"
        && let Some(src) = chain.last().and_then(|el| el.static_pad("src"))
    {
        install_cam_audio_probe(&src, cam_test.clone());
    }
    elements.lock().expect("lock poisoned").extend(chain);
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn stats_window_reports_avg_last_max() {
        let s = LatencyStats::default();
        assert!(s.snapshot().is_none());
        for v in [10.0, 20.0, 30.0] {
            s.record(v);
        }
        assert_eq!(s.snapshot(), Some((20.0, 30.0, 30.0)));
    }
}
