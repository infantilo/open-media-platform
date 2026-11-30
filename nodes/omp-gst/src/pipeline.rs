//! Laufzeit der Art `source`: Vorlagen-Pipeline → MXL-Video-/Audio-Flow (110.2).
//!
//! ```text
//! … ─► omp_vout ─► identity sync=true ─► queue ─► tee ─┬─► queue ─► MxlVideoOutput (skaliert/ratet auf das Flow-Format)
//!                                                      └─► MJPEG-Vorschau
//! … ─► omp_aout ─► queue ─► identity sync=true ─► MxlAudioOutput
//! ```
//!
//! Fehler, Stream-Ende oder Stillstand bauen die **ganze** Pipeline mit denselben Flow-IDs neu auf (Muster `omp-hls-source`).
//! Ein verbotenes Element beendet den Node: das ist kein Netzfehler, den ein neuer Versuch heilt.

use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use gstreamer as gst;
use gstreamer::prelude::*;
use omp_gst::template::{Checked, Setting};
use omp_gst::{Allowlist, build};
use omp_mediaio::Output;
use omp_mediaio::mxl::{MxlAudioOutput, MxlContext, MxlVideoOutput};
use omp_mediaio::preview;
use tokio::sync::mpsc::UnboundedSender;
use tokio::sync::oneshot;

pub const SAMPLE_RATE: u32 = 48000;
pub const CHANNELS: u32 = 2;

const MIN_BACKOFF: Duration = Duration::from_secs(2);
const MAX_BACKOFF: Duration = Duration::from_secs(30);
/// Bis zu den ersten Daten darf eine Quelle länger brauchen als ein Stillstand im Betrieb.
const FIRST_DATA_GRACE: Duration = Duration::from_secs(30);

pub struct Config {
    pub checked: Checked,
    pub settings: Vec<Setting>,
    pub allow: Allowlist,
    pub domain: String,
    pub video_flow_id: String,
    pub audio_flow_id: String,
    pub label: String,
    pub width: u32,
    pub height: u32,
    pub framerate_numerator: u32,
    pub framerate_denominator: u32,
    /// Sekunden ohne Daten, nach denen neu aufgebaut wird (0 = nie).
    pub stall_secs: u64,
    pub preview_broadcaster: Arc<preview::Broadcaster>,
}

pub enum Event {
    Fps(f64),
    Error(String),
}

/// Zähler und Zustand, die Wiederaufbauten überleben.
#[derive(Clone, Default)]
pub struct Shared {
    pub video_total: Arc<AtomicU64>,
    pub audio_total: Arc<AtomicU64>,
    pub restarts: Arc<AtomicU64>,
    pub state: Arc<Mutex<String>>,
    pub last_error: Arc<Mutex<String>>,
}

impl Shared {
    fn set_state(&self, s: &str) {
        *self.state.lock().expect("lock poisoned") = s.to_string();
    }
    fn set_error(&self, s: &str) {
        *self.last_error.lock().expect("lock poisoned") = s.to_string();
    }
}

struct Running {
    pipeline: gst::Pipeline,
    violation: build::Violation,
    _video: Option<MxlVideoOutput>,
    _audio: Option<MxlAudioOutput>,
    _preview: Vec<gst::Element>,
}

impl Drop for Running {
    fn drop(&mut self) {
        let _ = self.pipeline.set_state(gst::State::Null);
    }
}

fn make(factory: &str) -> Result<gst::Element, String> {
    gst::ElementFactory::make(factory)
        .build()
        .map_err(|e| format!("{factory}: {e}"))
}

/// Hängt an einen Ausgangs-Anker `identity sync=true` (gibt Daten zu ihrer Zeit weiter, auch bei Quellen ohne eigenen Takt)
/// und eine `queue`, zählt die Puffer und liefert das letzte Element.
fn tail(
    pipeline: &gst::Pipeline,
    anchor: &str,
    counter: &Arc<AtomicU64>,
) -> Result<gst::Element, String> {
    let anchor_el = pipeline
        .by_name(anchor)
        .ok_or_else(|| format!("Anker {anchor} fehlt"))?;
    let sync = make("identity")?;
    sync.set_property("sync", true);
    let queue = make("queue")?;
    pipeline
        .add_many([&sync, &queue])
        .map_err(|e| format!("add: {e}"))?;
    gst::Element::link_many([&anchor_el, &sync, &queue])
        .map_err(|e| format!("link {anchor}: {e}"))?;
    let counter = counter.clone();
    sync.static_pad("src")
        .ok_or("identity ohne src-Pad")?
        .add_probe(gst::PadProbeType::BUFFER, move |_, _| {
            counter.fetch_add(1, Ordering::Relaxed);
            gst::PadProbeReturn::Ok
        });
    Ok(queue)
}

impl Running {
    fn start(config: &Config, shared: &Shared) -> Result<Self, String> {
        let (pipeline, violation) = build::build(&config.checked, &config.settings, &config.allow)?;
        {
            let diag = pipeline.clone();
            omp_node_sdk::diag::register(
                "main",
                Arc::new(move || omp_mediaio::diag::snapshot(&diag)),
            );
        }
        let context =
            Arc::new(MxlContext::new(&config.domain).map_err(|e| format!("MxlContext::new: {e}"))?);
        let mut preview_elements = Vec::new();
        let video = if config.checked.template.video {
            let last = tail(&pipeline, "omp_vout", &shared.video_total)?;
            // Flow-Format **vor** der Verzweigung festlegen: sonst handelt die Vorschau (5 Bilder/s, klein) das Format der
            // Quelle aus und der MXL-Zweig füllt nur noch mit Wiederholungen auf (live gefunden 2026-11-30).
            let rate = make("videorate")?;
            let scale = make("videoscale")?;
            let format = make("capsfilter")?;
            format.set_property(
                "caps",
                gst::Caps::builder("video/x-raw")
                    .field("width", config.width as i32)
                    .field("height", config.height as i32)
                    .field(
                        "framerate",
                        gst::Fraction::new(
                            config.framerate_numerator as i32,
                            config.framerate_denominator as i32,
                        ),
                    )
                    .build(),
            );
            pipeline
                .add_many([&rate, &scale, &format])
                .map_err(|e| format!("add: {e}"))?;
            let tee = make("tee")?;
            let mxl_queue = make("queue")?;
            pipeline
                .add_many([&tee, &mxl_queue])
                .map_err(|e| format!("add: {e}"))?;
            gst::Element::link_many([&last, &rate, &scale, &format, &tee, &mxl_queue])
                .map_err(|e| format!("link video: {e}"))?;
            preview_elements = preview::build_mjpeg_branch(
                &pipeline,
                &tee,
                &config.preview_broadcaster,
                320,
                180,
                5,
                70,
            )?;
            let output = MxlVideoOutput::new(
                &pipeline,
                &mxl_queue,
                context.clone(),
                &config.video_flow_id,
                &config.label,
                config.width,
                config.height,
                config.framerate_numerator,
                config.framerate_denominator,
                Arc::new(AtomicU64::new(0)),
            )?;
            output.set_active(true);
            Some(output)
        } else {
            None
        };
        let audio = if config.checked.template.audio {
            let last = tail(&pipeline, "omp_aout", &shared.audio_total)?;
            let output = MxlAudioOutput::new(
                &pipeline,
                &last,
                context,
                &config.audio_flow_id,
                &config.label,
                SAMPLE_RATE,
                CHANNELS,
            )?;
            output.set_active(true);
            Some(output)
        } else {
            None
        };
        let running = Running {
            pipeline,
            violation,
            _video: video,
            _audio: audio,
            _preview: preview_elements,
        };
        running
            .pipeline
            .set_state(gst::State::Playing)
            .map_err(|e| running.bus_error().unwrap_or_else(|| format!("start: {e}")))?;
        Ok(running)
    }

    fn bus_error(&self) -> Option<String> {
        let msg = self
            .pipeline
            .bus()?
            .pop_filtered(&[gst::MessageType::Error])?;
        match msg.view() {
            gst::MessageView::Error(e) => {
                Some(format!("{} ({})", e.error(), e.debug().unwrap_or_default()))
            }
            _ => None,
        }
    }

    /// Fehler oder Ende des Stroms innerhalb von `timeout`.
    fn poll_problem(&self, timeout: Duration) -> Option<String> {
        let msg = self.pipeline.bus()?.timed_pop_filtered(
            gst::ClockTime::from_mseconds(timeout.as_millis() as u64),
            &[gst::MessageType::Error, gst::MessageType::Eos],
        )?;
        match msg.view() {
            gst::MessageView::Error(e) => {
                Some(format!("{} ({})", e.error(), e.debug().unwrap_or_default()))
            }
            gst::MessageView::Eos(_) => Some("Strom beendet (EOS)".to_string()),
            _ => None,
        }
    }
}

/// 2 s, 4 s, 8 s … höchstens 30 s.
pub fn backoff(attempt: u32) -> Duration {
    MIN_BACKOFF
        .saturating_mul(1u32 << attempt.min(8))
        .min(MAX_BACKOFF)
}

pub fn is_stalled(stall_secs: u64, since_data: Duration, seen: bool) -> bool {
    if stall_secs == 0 {
        return false;
    }
    let limit = Duration::from_secs(stall_secs);
    since_data
        > if seen {
            limit
        } else {
            limit.max(FIRST_DATA_GRACE)
        }
}

/// Läuft im eigenen Thread. `ready` meldet, ob der erste Aufbau gelang; ein Verstoß gegen die Positivliste beendet die Schleife.
pub fn run(
    config: Config,
    shared: Shared,
    tx: UnboundedSender<Event>,
    shutdown: Arc<AtomicBool>,
    ready: oneshot::Sender<Result<(), String>>,
    heartbeat: Arc<AtomicU64>,
) {
    let mut ready = Some(ready);
    let mut attempt: u32 = 0;
    while !shutdown.load(Ordering::Relaxed) {
        shared.set_state(if attempt == 0 {
            "starting"
        } else {
            "restarting"
        });
        let problem = match Running::start(&config, &shared) {
            Err(e) => {
                if let Some(r) = ready.take() {
                    let _ = r.send(Err(e));
                    return;
                }
                e
            }
            Ok(running) => {
                if let Some(r) = ready.take() {
                    let _ = r.send(Ok(()));
                }
                // Bei Bild und Ton zählt der Zweig, der stehen bleibt.
                let totals = || {
                    let t = &config.checked.template;
                    [
                        t.video.then(|| shared.video_total.load(Ordering::Relaxed)),
                        t.audio.then(|| shared.audio_total.load(Ordering::Relaxed)),
                    ]
                };
                let mut last = totals();
                let mut changed = [Instant::now(); 2];
                let mut seen = [false; 2];
                let mut fps = (Instant::now(), shared.video_total.load(Ordering::Relaxed));
                loop {
                    heartbeat.fetch_add(1, Ordering::Relaxed);
                    if shutdown.load(Ordering::Relaxed) {
                        return;
                    }
                    let bus = running.poll_problem(Duration::from_secs(1));
                    let violation = running.violation.lock().expect("lock poisoned").clone();
                    if let Some(v) = violation {
                        shared.set_state("blocked");
                        shared.set_error(&v);
                        drop(running);
                        let _ = tx.send(Event::Error(v));
                        return;
                    }
                    if let Some(p) = bus {
                        break p;
                    }
                    let now = totals();
                    let mut stalled = None;
                    for i in 0..2 {
                        if now[i] != last[i] {
                            changed[i] = Instant::now();
                            seen[i] = true;
                        } else if now[i].is_some()
                            && is_stalled(config.stall_secs, changed[i].elapsed(), seen[i])
                        {
                            stalled = Some(format!(
                                "{}: keine Daten seit {} s",
                                ["Bild", "Ton"][i],
                                changed[i].elapsed().as_secs()
                            ));
                        }
                    }
                    if let Some(s) = stalled {
                        break s;
                    }
                    if now != last && (0..2).all(|i| now[i].is_none() || seen[i]) {
                        shared.set_state("playing");
                        shared.set_error("");
                        attempt = 0;
                    }
                    last = now;
                    let dt = fps.0.elapsed();
                    if dt >= Duration::from_millis(900) {
                        let total = shared.video_total.load(Ordering::Relaxed);
                        let _ = tx.send(Event::Fps((total - fps.1) as f64 / dt.as_secs_f64()));
                        fps = (Instant::now(), total);
                    }
                }
            }
        };
        shared.restarts.fetch_add(1, Ordering::Relaxed);
        shared.set_error(&problem);
        shared.set_state("restarting");
        let wait = backoff(attempt);
        let _ = tx.send(Event::Error(format!(
            "{problem} — neuer Aufbau in {} s",
            wait.as_secs()
        )));
        let end = Instant::now() + wait;
        while Instant::now() < end && !shutdown.load(Ordering::Relaxed) {
            heartbeat.fetch_add(1, Ordering::Relaxed);
            std::thread::sleep(Duration::from_millis(250));
        }
        attempt = attempt.saturating_add(1);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn backoff_and_stall_rules() {
        assert_eq!(backoff(0), Duration::from_secs(2));
        assert_eq!(backoff(50), Duration::from_secs(30));
        assert!(!is_stalled(0, Duration::from_secs(999), true));
        assert!(is_stalled(10, Duration::from_secs(11), true));
        assert!(!is_stalled(10, Duration::from_secs(29), false));
    }
}
