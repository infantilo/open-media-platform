//! Laufzeit aller drei Arten (110.2/110.3).
//!
//! ```text
//! source:    … ─► omp_vout ─► identity sync=true ─► queue ─► Flow-Format ─► tee ─┬─► queue ─► MxlVideoOutput
//!                                                                                └─► Vorschau
//! processor: MxlVideoInput ─► queue ─► omp_vin ─► … ─► omp_vout ─► queue ─► Flow-Format ─► tee ─► (wie oben)
//! sink:      MxlVideoInput ─► queue ─► omp_vin ─► …
//! ```
//! Ton ebenso (`omp_ain`/`omp_aout`), ohne Format- und Vorschaustufe. `processor` und `sink` laufen erst, wenn **jeder** Eingang
//! der Vorlage verbunden ist; ein Quellwechsel baut die Pipeline neu auf, die Ausgangs-Flow-IDs bleiben. Bei `processor` tragen die
//! Ausgangs-Grains den Ursprungs-Index des Eingangs (Meta der MXL-Eingänge), sofern die Elemente der Vorlage sie weiterreichen.
//!
//! Fehler, Stream-Ende oder Stillstand bauen die **ganze** Pipeline neu auf (Muster `omp-hls-source`). Ein verbotenes Element
//! beendet den Medienfluss ganz: das ist kein Netzfehler, den ein neuer Versuch heilt.

use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::mpsc::{Receiver, RecvTimeoutError};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use gstreamer as gst;
use gstreamer::prelude::*;
use omp_gst::live::Live;
use omp_gst::template::Checked;
use omp_gst::{Allowlist, Kind, build};
use omp_mediaio::Output;
use omp_mediaio::mxl::{MxlAudioInput, MxlAudioOutput, MxlContext, MxlVideoInput, MxlVideoOutput};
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
    /// Parameterwerte; sie überleben jeden Neuaufbau und werden auch an die laufende Pipeline gegeben.
    pub live: Arc<Live>,
    pub allow: Allowlist,
    pub domain: String,
    pub video_flow_id: String,
    pub audio_flow_id: String,
    /// Nur bei Vorlagen mit `key`.
    pub key_flow_id: Option<String>,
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
/// Verbundene Eingänge (MXL-Flow-IDs).
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Inputs {
    pub video: Option<String>,
    pub audio: Option<String>,
}

impl Inputs {
    /// Hat die Vorlage alle Eingänge, die sie braucht? (`source` braucht keine.)
    pub fn complete(&self, kind: Kind, video: bool, audio: bool) -> bool {
        kind == Kind::Source
            || ((!video || self.video.is_some()) && (!audio || self.audio.is_some()))
    }
}

/// IS-05-Verbindung eines Eingangs; `None` = getrennt.
pub enum Command {
    Video(Option<String>),
    Audio(Option<String>),
    /// Ein Parameter lässt sich nicht im laufenden Betrieb setzen.
    Rebuild,
}

fn update(inputs: &mut Inputs, command: Command) -> bool {
    let (slot, value) = match command {
        Command::Video(v) => (&mut inputs.video, v),
        Command::Audio(v) => (&mut inputs.audio, v),
        Command::Rebuild => return true,
    };
    let changed = *slot != value;
    *slot = value;
    changed
}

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
    live: Arc<Live>,
    _video: Option<MxlVideoOutput>,
    _audio: Option<MxlAudioOutput>,
    _key: Option<crate::key::KeyBranch>,
    _video_in: Option<MxlVideoInput>,
    _audio_in: Option<MxlAudioInput>,
    _preview: Vec<gst::Element>,
}

impl Drop for Running {
    fn drop(&mut self) {
        self.live.retire();
        let _ = self.pipeline.set_state(gst::State::Null);
    }
}

fn make(factory: &str) -> Result<gst::Element, String> {
    gst::ElementFactory::make(factory)
        .build()
        .map_err(|e| format!("{factory}: {e}"))
}

fn count(element: &gst::Element, counter: &Arc<AtomicU64>) -> Result<(), String> {
    let counter = counter.clone();
    element
        .static_pad("src")
        .ok_or("Element ohne src-Pad")?
        .add_probe(gst::PadProbeType::BUFFER, move |_, _| {
            counter.fetch_add(1, Ordering::Relaxed);
            gst::PadProbeReturn::Ok
        });
    Ok(())
}

fn anchor(pipeline: &gst::Pipeline, name: &str) -> Result<gst::Element, String> {
    pipeline
        .by_name(name)
        .ok_or_else(|| format!("Anker {name} fehlt"))
}

/// Hängt eine `queue` an einen Ausgangs-Anker und zählt die Puffer. Eine `source` bekommt davor `identity sync=true`: sie gibt
/// Daten zu ihrer Zeit weiter, auch wenn die Vorlage keinen eigenen Takt hat. `processor` folgt dem Takt seines Eingangs.
fn tail(
    pipeline: &gst::Pipeline,
    name: &str,
    pace: bool,
    counter: &Arc<AtomicU64>,
) -> Result<gst::Element, String> {
    let mut last = anchor(pipeline, name)?;
    if pace {
        let sync = make("identity")?;
        sync.set_property("sync", true);
        pipeline.add(&sync).map_err(|e| format!("add: {e}"))?;
        last.link(&sync).map_err(|e| format!("link {name}: {e}"))?;
        last = sync;
    }
    let queue = make("queue")?;
    pipeline.add(&queue).map_err(|e| format!("add: {e}"))?;
    last.link(&queue).map_err(|e| format!("link {name}: {e}"))?;
    count(&queue, counter)?;
    Ok(queue)
}

/// MXL-Eingang → `queue` → Eingangs-Anker.
fn feed(pipeline: &gst::Pipeline, from: &gst::Element, name: &str) -> Result<(), String> {
    let queue = make("queue")?;
    pipeline.add(&queue).map_err(|e| format!("add: {e}"))?;
    gst::Element::link_many([from, &queue, &anchor(pipeline, name)?])
        .map_err(|e| format!("link {name}: {e}"))
}

impl Running {
    fn start(
        config: &Config,
        inputs: &Inputs,
        context: &Arc<MxlContext>,
        shared: &Shared,
    ) -> Result<Self, String> {
        let (pipeline, violation) = config.live.start(&config.allow)?;
        {
            let diag = pipeline.clone();
            omp_node_sdk::diag::register(
                "main",
                Arc::new(move || omp_mediaio::diag::snapshot(&diag)),
            );
        }
        let t = &config.checked.template;
        let (reads, writes) = (t.kind != Kind::Source, t.kind != Kind::Sink);
        let mut running = Running {
            pipeline: pipeline.clone(),
            violation,
            live: config.live.clone(),
            _video: None,
            _audio: None,
            _key: None,
            _video_in: None,
            _audio_in: None,
            _preview: Vec::new(),
        };
        if reads && t.video {
            let flow = inputs
                .video
                .as_deref()
                .ok_or("Bildeingang nicht verbunden")?;
            let input = MxlVideoInput::new(&pipeline, context.clone(), flow)?;
            feed(&pipeline, &input.tail, "omp_vin")?;
            if !writes {
                count(&anchor(&pipeline, "omp_vin")?, &shared.video_total)?;
            }
            running._video_in = Some(input);
        }
        if reads && t.audio {
            let flow = inputs
                .audio
                .as_deref()
                .ok_or("Toneingang nicht verbunden")?;
            let input = MxlAudioInput::new(&pipeline, context.clone(), flow)?;
            feed(&pipeline, &input.tail, "omp_ain")?;
            if !writes {
                count(&anchor(&pipeline, "omp_ain")?, &shared.audio_total)?;
            }
            running._audio_in = Some(input);
        }
        if writes && t.video {
            let last = tail(&pipeline, "omp_vout", !reads, &shared.video_total)?;
            // Flow-Format **vor** der Verzweigung festlegen: sonst handelt die Vorschau (5 Bilder/s, klein) das Format der
            // Quelle aus und der MXL-Zweig füllt nur noch mit Wiederholungen auf (live gefunden 2026-11-30).
            let rate = make("videorate")?;
            let scale = make("videoscale")?;
            let format = make("capsfilter")?;
            let mut caps = gst::Caps::builder("video/x-raw")
                .field("width", config.width as i32)
                .field("height", config.height as i32)
                .field(
                    "framerate",
                    gst::Fraction::new(
                        config.framerate_numerator as i32,
                        config.framerate_denominator as i32,
                    ),
                );
            if config.key_flow_id.is_some() {
                // Transparenz muss bis hinter die Verzweigung erhalten bleiben.
                caps = caps.field("format", "BGRA");
            }
            format.set_property("caps", caps.build());
            let tee = make("tee")?;
            let mxl_queue = make("queue")?;
            pipeline
                .add_many([&rate, &scale, &format, &tee, &mxl_queue])
                .map_err(|e| format!("add: {e}"))?;
            gst::Element::link_many([&last, &rate, &scale, &format, &tee, &mxl_queue])
                .map_err(|e| format!("link video: {e}"))?;
            // Die Vorschau kodiert JPEG und nimmt kein BGRA: mit Key vorher umwandeln.
            let preview_source = if config.key_flow_id.is_some() {
                let queue = make("queue")?;
                let convert = make("videoconvert")?;
                pipeline
                    .add_many([&queue, &convert])
                    .map_err(|e| format!("add: {e}"))?;
                gst::Element::link_many([&tee, &queue, &convert])
                    .map_err(|e| format!("link preview: {e}"))?;
                convert
            } else {
                tee.clone()
            };
            running._preview = preview::build_mjpeg_branch(
                &pipeline,
                &preview_source,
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
            running._video = Some(output);
            if let Some(key_flow_id) = &config.key_flow_id {
                // Fill mit gerader Alpha ausgeben, wie sie der Keyer erwartet (s. `omp_mediaio::alpha`); die Vorschau bleibt.
                omp_mediaio::alpha::unpremultiply_on_pad(&mxl_queue.static_pad("src").ok_or("queue (Fill) ohne src-Pad")?);
                running._key = Some(crate::key::KeyBranch::new(
                    &pipeline,
                    &tee,
                    context.clone(),
                    key_flow_id,
                    config,
                )?);
            }
        }
        if writes && t.audio {
            let last = tail(&pipeline, "omp_aout", !reads, &shared.audio_total)?;
            let output = MxlAudioOutput::new(
                &pipeline,
                &last,
                context.clone(),
                &config.audio_flow_id,
                &config.label,
                SAMPLE_RATE,
                CHANNELS,
            )?;
            output.set_active(true);
            running._audio = Some(output);
        }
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

/// Wartezeit vor dem nächsten Aufbau. Wer liest, wartet höchstens 4 s: meist fehlt nur noch der Flow der Quelle (z. B. ein
/// `processor`, dessen Ausgang erst mit seinem Eingang entsteht), und der soll nicht eine halbe Minute ungenutzt dastehen.
pub fn retry_wait(kind: Kind, attempt: u32) -> Duration {
    let wait = backoff(attempt);
    if kind == Kind::Source {
        wait
    } else {
        wait.min(Duration::from_secs(4))
    }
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

/// Warum die laufende Pipeline endet.
enum Stop {
    Shutdown,
    /// Anderer Eingang verbunden oder getrennt.
    Rewire,
    Problem(String),
    /// Verbotenes Element: kein neuer Versuch.
    Blocked(String),
}

/// Überwacht die laufende Pipeline: Fehler, Verstöße, Stillstand, Eingangswechsel.
#[allow(clippy::too_many_arguments)]
fn watch(
    running: &Running,
    config: &Config,
    inputs: &mut Inputs,
    commands: &Receiver<Command>,
    shared: &Shared,
    tx: &UnboundedSender<Event>,
    shutdown: &AtomicBool,
    heartbeat: &AtomicU64,
    attempt: &mut u32,
) -> Stop {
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
            return Stop::Shutdown;
        }
        // Alle wartenden Befehle übernehmen (kein `any()`: das bräche beim ersten Treffer ab).
        let mut rewired = false;
        for c in commands.try_iter() {
            rewired |= update(inputs, c);
        }
        if rewired {
            return Stop::Rewire;
        }
        let bus = running.poll_problem(Duration::from_millis(500));
        let violation = running.violation.lock().expect("lock poisoned").clone();
        if let Some(v) = violation {
            return Stop::Blocked(v);
        }
        if let Some(p) = bus {
            return Stop::Problem(p);
        }
        let now = totals();
        for i in 0..2 {
            if now[i] != last[i] {
                changed[i] = Instant::now();
                seen[i] = true;
            } else if now[i].is_some()
                && is_stalled(config.stall_secs, changed[i].elapsed(), seen[i])
            {
                return Stop::Problem(format!(
                    "{}: keine Daten seit {} s",
                    ["Bild", "Ton"][i],
                    changed[i].elapsed().as_secs()
                ));
            }
        }
        if now != last && (0..2).all(|i| now[i].is_none() || seen[i]) {
            shared.set_state("playing");
            shared.set_error("");
            *attempt = 0;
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

/// Läuft im eigenen Thread. `ready` meldet bei einer `source`, ob der erste Aufbau gelang (sonst sofort Erfolg, sobald die
/// MXL-Domain offen ist). Ein Verstoß gegen die Positivliste beendet die Schleife.
pub fn run(
    config: Config,
    shared: Shared,
    tx: UnboundedSender<Event>,
    commands: Receiver<Command>,
    shutdown: Arc<AtomicBool>,
    ready: oneshot::Sender<Result<(), String>>,
    heartbeat: Arc<AtomicU64>,
) {
    let context = match MxlContext::new(&config.domain) {
        Ok(c) => Arc::new(c),
        Err(e) => {
            let _ = ready.send(Err(format!("MxlContext::new: {e}")));
            return;
        }
    };
    let (kind, video, audio) = (
        config.checked.template.kind,
        config.checked.template.video,
        config.checked.template.audio,
    );
    let mut ready = Some(ready);
    if kind != Kind::Source
        && let Some(r) = ready.take()
    {
        let _ = r.send(Ok(()));
    }
    let mut inputs = Inputs::default();
    let mut attempt: u32 = 0;
    while !shutdown.load(Ordering::Relaxed) {
        heartbeat.fetch_add(1, Ordering::Relaxed);
        if !inputs.complete(kind, video, audio) {
            shared.set_state("waiting");
            shared.set_error("");
            match commands.recv_timeout(Duration::from_millis(500)) {
                Ok(c) => {
                    update(&mut inputs, c);
                    attempt = 0;
                }
                Err(RecvTimeoutError::Timeout) => {}
                Err(RecvTimeoutError::Disconnected) => break,
            }
            continue;
        }
        shared.set_state(if attempt == 0 {
            "starting"
        } else {
            "restarting"
        });
        let stop = match Running::start(&config, &inputs, &context, &shared) {
            Err(e) => {
                if let Some(r) = ready.take() {
                    let _ = r.send(Err(e));
                    return;
                }
                Stop::Problem(e)
            }
            Ok(running) => {
                if let Some(r) = ready.take() {
                    let _ = r.send(Ok(()));
                }
                watch(
                    &running,
                    &config,
                    &mut inputs,
                    &commands,
                    &shared,
                    &tx,
                    &shutdown,
                    &heartbeat,
                    &mut attempt,
                )
            }
        };
        let problem = match stop {
            Stop::Shutdown => break,
            Stop::Rewire => {
                attempt = 0;
                continue;
            }
            Stop::Blocked(v) => {
                shared.set_state("blocked");
                shared.set_error(&v);
                let _ = tx.send(Event::Error(v));
                return;
            }
            Stop::Problem(p) => p,
        };
        shared.restarts.fetch_add(1, Ordering::Relaxed);
        shared.set_error(&problem);
        shared.set_state("restarting");
        let wait = retry_wait(kind, attempt);
        let _ = tx.send(Event::Error(format!(
            "{problem} — neuer Aufbau in {} s",
            wait.as_secs()
        )));
        attempt = attempt.saturating_add(1);
        // Wartezeit; ein Eingangswechsel beendet sie sofort.
        let end = Instant::now() + wait;
        while Instant::now() < end && !shutdown.load(Ordering::Relaxed) {
            heartbeat.fetch_add(1, Ordering::Relaxed);
            if let Ok(c) = commands.recv_timeout(Duration::from_millis(250))
                && update(&mut inputs, c)
            {
                attempt = 0;
                break;
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn backoff_and_stall_rules() {
        assert_eq!(backoff(0), Duration::from_secs(2));
        assert_eq!(backoff(50), Duration::from_secs(30));
        assert_eq!(retry_wait(Kind::Source, 50), Duration::from_secs(30));
        assert_eq!(retry_wait(Kind::Sink, 50), Duration::from_secs(4));
        assert!(!is_stalled(0, Duration::from_secs(999), true));
        assert!(is_stalled(10, Duration::from_secs(11), true));
        assert!(!is_stalled(10, Duration::from_secs(29), false));
    }

    #[test]
    fn inputs_must_be_complete_before_a_processor_runs() {
        let mut i = Inputs::default();
        assert!(i.complete(Kind::Source, true, true));
        assert!(!i.complete(Kind::Processor, true, true));
        assert!(update(&mut i, Command::Video(Some("v".into()))));
        assert!(
            !update(&mut i, Command::Video(Some("v".into()))),
            "gleiche Quelle: kein Neuaufbau"
        );
        assert!(!i.complete(Kind::Processor, true, true));
        assert!(i.complete(Kind::Sink, true, false));
        assert!(update(&mut i, Command::Audio(Some("a".into()))));
        assert!(i.complete(Kind::Processor, true, true));
        assert!(update(&mut i, Command::Video(None)) && !i.complete(Kind::Processor, true, true));
    }
}
