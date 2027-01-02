//! GStreamer-Pipeline von `omp-ograf` (K5-Teil-1, `docs/END-GOAL-
//! FEATURES.md` §5.3/§5.4): `wpesrc` (Variante A, Go-Entscheidung aus
//! K5-Teil-0, `docs/decisions.md` 2026-07-15) rendert die Harness-Seite
//! (`ui/harness.html`, von `templates.rs` ausgeliefert), die Ausgangs-Brücke
//! (`spawn_output_bridge`, Wandlung in `v210.rs`) speist zwei MXL-Ausgänge:
//!
//! - **Fill** (`video/v210`): das eigentliche Bild, gerade Alpha.
//! - **Key** (ebenfalls `video/v210`): die Alpha-Ebene als Helligkeit (Begründung
//!   der getrennten Fill+Key-Flows statt `video/v210a`: s. `spawn_output_bridge`).
//!
//! Steuerung (`show`/`hide`) läuft über `wpesrc`s `run-javascript`-Action
//! ins geladene `window.omp` (s. `ui/harness.html`) — fire-and-forget,
//! kein Rückkanal von der Seite in die Pipeline nötig für Teil 1.

use std::sync::Arc;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::thread;
use std::time::Duration;

use gst::prelude::*;
use gstreamer as gst;
use gstreamer_app as gst_app;
use omp_mediaio::Output;
use omp_mediaio::mxl::{MxlContext, MxlVideoOutput};
use serde_json::Value;
use tokio::sync::mpsc::UnboundedSender;
use tokio::sync::oneshot;

// 1280×720 statt der sonst im Projekt üblichen 640×480 (K1-K4-Testnodes):
// Grafik-Templates sind für reale HD-Broadcast-Auflösungen gestaltet
// (die 5 im K5-Teil-0-Spike getesteten Templates nennen `renderRequirements.
// resolution.ideal` 1920×1080) — 1280×720 als Kompromiss zwischen
// Lesbarkeit/Text-Rendering-Treue und CPU-Last des Software-Renderers auf
// der Dev-Maschine, volle HD folgt bei Bedarf über einen künftigen
// `OMP_OGRAF_WIDTH`/`_HEIGHT`-Override (Teil 1 hält es bewusst fest
// verdrahtet, wie `omp-source`s `WIDTH`/`HEIGHT`).
pub const WIDTH: u32 = 1280;
pub const HEIGHT: u32 = 720;
/// Breite/Höhe der Grafik: `OMP_WIDTH`/`OMP_HEIGHT` (Workflow-Einstellung „Programmformat“, durch 8 teilbar,
/// höchstens 3840×2160), sonst 1280×720. So passt die Grafik zur Mischer-Auflösung und muss nicht skaliert werden.
pub fn width() -> u32 {
    env_dim("OMP_WIDTH", WIDTH, 3840)
}
pub fn height() -> u32 {
    env_dim("OMP_HEIGHT", HEIGHT, 2160)
}
fn env_dim(key: &str, default: u32, max: u32) -> u32 {
    std::env::var(key).ok().and_then(|v| v.trim().parse::<u32>().ok()).filter(|v| *v >= 64 && *v <= max && v % 8 == 0).unwrap_or(default)
}
pub const FRAMERATE_NUMERATOR: u32 = 25;
pub const FRAMERATE_DENOMINATOR: u32 = 1;

pub struct Config {
    pub domain: String,
    pub fill_flow_id: String,
    pub key_flow_id: String,
    pub label: String,
    pub harness_url: String,
    /// Setzt der Harness-Server, sobald die Seite `POST /ograf-ready` schickt (`window.omp` existiert).
    pub script_ready: Arc<AtomicBool>,
    pub width: u32,
    pub height: u32,
}

/// So lange wird nach dem ersten Bild höchstens auf die Meldung der Seite gewartet; danach gehen Befehle trotzdem raus
/// (mit Warnung), damit eine ausbleibende Meldung den Node nicht stumm legt.
const SCRIPT_READY_TIMEOUT: Duration = Duration::from_secs(20);

/// Lebenszeichen der Seite: alle `PING_EVERY` führt sie einen kleinen Aufruf aus, dessen Antwort `script_ready` wieder setzt.
/// Bleiben `MAX_MISSED_PINGS` Antworten hintereinander aus, führt der Renderer keine Befehle mehr aus (am 2027-01-01 nach einem
/// Rollen-Neustart beobachtet: Bilder liefen mit 25/s weiter, jedes Einblenden blieb wirkungslos).
const PING_EVERY: Duration = Duration::from_secs(3);
const MAX_MISSED_PINGS: u32 = 10;
/// Ab so vielen ausgebliebenen Antworten steht eine Warnung im Log. Beendet wird erst bei `MAX_MISSED_PINGS`: mit 3 (9 s)
/// endete der Node im Betrieb zweimal (2027-01-02), ohne dass ein Hänger belegt war.
const WARN_MISSED_PINGS: u32 = 3;
const PING_JS: &str = "fetch('/ograf-ready', { method: 'POST' }).catch(() => {})";
/// Während gerendert wird, antwortet die Seite erst aus dem Bildtakt heraus: bleibt der stehen, laufen Skript und Befehle
/// weiter, die Grafik friert aber ein (am 2027-01-02 mitten in einer PIP-Rückfahrt: Fenster blieb groß). Im Leerlauf
/// (Pipeline angehalten) gibt es keinen Bildtakt, dort gilt `PING_JS`.
const FRAME_PING_JS: &str = "requestAnimationFrame(() => { fetch('/ograf-ready', { method: 'POST' }).catch(() => {}) })";
/// Beim Rendern früher beenden: ein stehendes Bild ist auf Sendung sichtbar.
const MAX_MISSED_FRAME_PINGS: u32 = 5;

/// Zahl der hintereinander ausgebliebenen Antworten nach einer Runde.
fn missed_pings(missed: u32, answered: bool) -> u32 {
    if answered { 0 } else { missed + 1 }
}

/// Darf `run-javascript` aufgerufen werden? `first_frame` allein genügt nicht: `wpesrc` kann (leere) Bilder liefern,
/// bevor das Modul-Skript der Seite lief — ein Befehl dann geht ohne Fehlermeldung verloren.
fn page_accepts_commands(first_frame: bool, script_ready: bool, since_first_frame: Duration) -> bool {
    first_frame && (script_ready || since_first_frame >= SCRIPT_READY_TIMEOUT)
}

pub enum Command {
    Show {
        layer_id: String,
        template_id: String,
        dir: String,
        main: String,
        data: Value,
    },
    /// Live-Änderung der Daten einer sichtbaren Ebene (vollständiger Datensatz).
    Update {
        layer_id: String,
        data: Value,
    },
    /// Nächster Schritt einer mehrstufigen Ebene (Zielschritt, 0-basiert).
    Continue {
        layer_id: String,
        step: u32,
    },
    /// Benutzerdefinierte Aktion einer Ebene (OGraf `customAction`), z. B. „Hervorheben“.
    Action {
        layer_id: String,
        action_id: String,
        payload: Value,
    },
    /// Eine Ebene (Some) oder alle (None) ausblenden.
    Hide {
        layer_id: Option<String>,
    },
    /// Befehl erst zum angegebenen Zeitpunkt (UTC, ms) ausführen — bildgenaue Ein-/Ausblendung: der Automator
    /// schickt den Befehl mit Vorlauf, die Pipeline wartet auf die Millisekunde (`OMP_OGRAF_RENDER_LATENCY_MS`
    /// zieht die Render-Latenz der Seite bis zum ersten sichtbaren Bild ab).
    At {
        at_utc_ms: i64,
        inner: Box<Command>,
    },
}

/// Vorlauf (ms), um den ein zeitgenauer Befehl früher abgeschickt wird.
// Standard 110 ms: gemessen 2026-10-29 (Dev-Rechner, 720p/25, Vorlage „subtitle“): das erste sichtbare Bild folgt dem Befehl ca. 118 ms
// später; mit diesem Abzug lag es bei −20…+31 ms um die Sollzeit (`tools/ograf-frame-e2e`). Je Rechner nachmessen.
fn render_latency_ms() -> i64 {
    std::env::var("OMP_OGRAF_RENDER_LATENCY_MS").ok().and_then(|v| v.parse().ok()).unwrap_or(110)
}

fn utc_now_ms() -> i64 {
    std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).map_or(0, |d| d.as_millis() as i64)
}

/// Ein Zeitstempel darf höchstens so weit in der Zukunft liegen (falsche Uhr beim Absender).
const MAX_LEAD_MS: i64 = 5000;

/// Anstehende Befehle nach Fälligkeit. Ein vorgemerkter Befehl hält andere Ebenen nicht auf; innerhalb einer Ebene bleibt die
/// Reihenfolge erhalten. Ein sofortiges Ausblenden verwirft, was für die Ebene noch ansteht (sonst blitzte sie kurz auf).
#[derive(Default)]
struct Schedule {
    list: Vec<(i64, Command)>,
}

impl Command {
    /// Ebene des Befehls; `None` = alle.
    fn layer(&self) -> Option<&str> {
        match self {
            Command::Show { layer_id, .. } | Command::Update { layer_id, .. } | Command::Continue { layer_id, .. } | Command::Action { layer_id, .. } => Some(layer_id),
            Command::Hide { layer_id } => layer_id.as_deref(),
            Command::At { inner, .. } => inner.layer(),
        }
    }
}

impl Schedule {
    fn add(&mut self, command: Command, now: i64, latency: i64) {
        let (due, command) = match command {
            Command::At { at_utc_ms, inner } => ((at_utc_ms - latency).clamp(now, now + MAX_LEAD_MS), *inner),
            other => (now, other),
        };
        let layer = command.layer().map(str::to_string);
        let touches = |c: &Command| layer.is_none() || c.layer().is_none() || c.layer() == layer.as_deref();
        if matches!(command, Command::Hide { .. }) && due <= now {
            self.list.retain(|(_, c)| !touches(c));
        }
        let due = self.list.iter().filter(|(_, c)| touches(c)).map(|(d, _)| *d).fold(due, i64::max);
        self.list.push((due, command));
    }

    fn next_due(&self) -> Option<i64> {
        self.list.iter().map(|(d, _)| *d).min()
    }

    fn take_due(&mut self, now: i64) -> Option<Command> {
        let due = self.next_due().filter(|d| *d <= now)?;
        let i = self.list.iter().position(|(d, _)| *d == due)?;
        Some(self.list.remove(i).1)
    }

    fn has_show(&self) -> bool {
        self.list.iter().any(|(_, c)| matches!(c, Command::Show { .. }))
    }
}

/// PID des WebKit-Prozesses dieses Nodes (Kindprozess `WPEWebProcess`).
fn renderer_pid() -> Option<u32> {
    let me = std::process::id().to_string();
    std::fs::read_dir("/proc").ok()?.flatten().find_map(|e| {
        let pid: u32 = e.file_name().to_str()?.parse().ok()?;
        let stat = std::fs::read_to_string(format!("/proc/{pid}/stat")).ok()?;
        let (head, rest) = stat.rsplit_once(')')?;
        (head.ends_with("(WPEWebProcess") && rest.split_whitespace().nth(1) == Some(me.as_str())).then_some(pid)
    })
}

/// Lebt der Prozess noch (kein Zombie)?
fn process_alive(pid: u32) -> bool {
    std::fs::read_to_string(format!("/proc/{pid}/stat"))
        .ok()
        .and_then(|s| s.rsplit_once(')').map(|(_, r)| !matches!(r.trim_start().chars().next(), Some('Z' | 'X') | None)))
        .unwrap_or(false)
}

pub enum Event {
    Error(String),
    /// Ohne Neustart geht es nicht weiter (Renderer abgestürzt, Pipeline-Fehler): `main` beendet den Prozess, der Launcher
    /// startet ihn neu und spielt den Zustand samt stehender Grafiken zurück.
    Fatal(String),
}

#[derive(Debug)]
struct PipelineError(String);

impl std::fmt::Display for PipelineError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "{}", self.0)
    }
}

/// Takt, in dem `wpesrc` Bilder vom Renderer abholt; Vorgabe ist die Ausgabebildrate. Mit 50/s kommen bewegte Inhalte
/// gleichmäßiger an (bei 25/s etwa 20 verschiedene Bilder je Sekunde, gemessen 2027-01-01), ohne Grafikkarte kostet das
/// aber CPU, die auf kleinen Rechnern dem Steuerteil fehlt. `OMP_OGRAF_RENDER_FPS` ändert den Wert (25…60).
fn render_fps() -> i32 {
    std::env::var("OMP_OGRAF_RENDER_FPS").ok().and_then(|v| v.trim().parse::<i32>().ok()).filter(|v| (25..=60).contains(v)).unwrap_or(25)
}

fn bgra_caps(width: u32, height: u32) -> gst::Caps {
    gst::Caps::builder("video/x-raw")
        .field("format", "BGRA")
        .field("width", width as i32)
        .field("height", height as i32)
        .field(
            "framerate",
            gst::Fraction::new(FRAMERATE_NUMERATOR as i32, FRAMERATE_DENOMINATOR as i32),
        )
        .build()
}

fn v210_caps(width: u32, height: u32) -> gst::Caps {
    gst::Caps::builder("video/x-raw")
        .field("format", "v210")
        .field("width", width as i32)
        .field("height", height as i32)
        .field("framerate", gst::Fraction::new(FRAMERATE_NUMERATOR as i32, FRAMERATE_DENOMINATOR as i32))
        .build()
}

/// Was die Ausgangs-Brücke über das zuletzt ausgelieferte Bild weiß (Pausieren nach `hide`, Anzeige im Panel).
pub struct RenderStats {
    /// Unmittelbar aufeinanderfolgende vollständig durchsichtige Bilder (0 = etwas ist zu sehen). Startet mit 1: vor dem ersten Bild ist nichts zu sehen.
    blank_run: AtomicU64,
    /// Bilder je Sekunde vom Renderer bzw. davon mit geändertem Inhalt (Zehntel, letzte volle Sekunde).
    fps10: AtomicU64,
    changed10: AtomicU64,
    /// Läuft die Pipeline (false = pausiert, nichts auf Sendung)?
    active: AtomicBool,
}

impl Default for RenderStats {
    fn default() -> Self {
        RenderStats { blank_run: AtomicU64::new(1), fps10: AtomicU64::new(0), changed10: AtomicU64::new(0), active: AtomicBool::new(true) }
    }
}

impl RenderStats {
    pub fn to_json(&self) -> Value {
        let active = self.active.load(Ordering::Relaxed); // `visible`: im Ausgangsbild ist mindestens ein Bildpunkt zu sehen
        let rate = |v: &AtomicU64| if active { v.load(Ordering::Relaxed) as f64 / 10.0 } else { 0.0 };
        serde_json::json!({ "active": active, "fps": rate(&self.fps10), "changedFps": rate(&self.changed10), "visible": active && self.blank_run.load(Ordering::SeqCst) == 0 })
    }
}

/// Ausgangs-Brücke: holt das gerenderte Bild (BGRA) ab, wandelt es in **einem** Durchgang in Fill und Key (`v210.rs`, nur
/// geänderte Zeilen) und speist beide als v210 in je ein `appsrc`. Beide Ausgänge stammen dadurch immer aus demselben Bild.
///
/// **Warum nicht nativ `video/v210a`:** `third_party/mxl/lib/internal/src/FlowParser.cpp` kodiert `v210a` als zwei Rohbyte-
/// Ebenen in einem Grain (Fill v210-gepackt + Key mit 10 Bit/Pixel, 3 Pixel je 32-Bit-Wort). Zwei normale `video/v210`-Flows
/// entsprechen klassischem Fill/Key; der Mischer setzt beide zusammen (`docs/decisions.md` 2026-07-15 K5-Teil-0).
///
/// Zwei Live-Funde (`docs/decisions.md` 2026-07-16), die hier weiter gelten:
/// - `appsink` mit `async=false`, abgeholt per `try_pull_sample` aus einem eigenen Thread: ein `new_sample`-Callback auf dem
///   Streaming-Thread ließ alle Senken dauerhaft in `gst_base_sink_wait_preroll()` hängen.
/// - `appsrc` mit `is-live=false`: eine „live“-Quelle liefert in PAUSED nichts, der Sink dahinter erreicht nie PLAYING.
fn spawn_output_bridge(
    pipeline: &gst::Pipeline,
    upstream: &gst::Element,
    (width, height): (u32, u32),
    running: Arc<AtomicBool>,
    heartbeat: Arc<AtomicU64>,
    page_ready: Arc<AtomicBool>,
    stats: Arc<RenderStats>,
) -> Result<[gst::Element; 2], PipelineError> {
    let appsink = gst::ElementFactory::make("appsink")
        .property("sync", false)
        .property("async", false)
        .property("max-buffers", 2u32)
        .property("drop", true)
        .property("caps", bgra_caps(width, height))
        .build()
        .map_err(|e| PipelineError(format!("appsink (bridge): {e}")))?;
    let make_src = |name: &str| {
        gst::ElementFactory::make("appsrc")
            .property("format", gst::Format::Time)
            .property("caps", v210_caps(width, height))
            .build()
            .map_err(|e| PipelineError(format!("appsrc ({name}): {e}")))
    };
    let (fill, key) = (make_src("fill")?, make_src("key")?);
    pipeline
        .add_many([&appsink, &fill, &key])
        .map_err(|e| PipelineError(format!("add bridge elements: {e}")))?;
    upstream.link(&appsink).map_err(|e| PipelineError(format!("link bridge: {e}")))?;

    let app_sink: gst_app::AppSink = appsink
        .dynamic_cast()
        .map_err(|_| PipelineError("appsink (bridge): cast to AppSink failed".to_string()))?;
    let cast = |e: &gst::Element| {
        e.clone().dynamic_cast::<gst_app::AppSrc>().map_err(|_| PipelineError("appsrc (bridge): cast to AppSrc failed".to_string()))
    };
    let (fill_src, key_src) = (cast(&fill)?, cast(&key)?);

    thread::Builder::new()
        .name("ograf-output".into())
        .spawn(move || {
            let mut converter = crate::v210::Converter::new(width, height);
            let (mut since, mut frames, mut changed) = (std::time::Instant::now(), 0u64, 0u64);
            while running.load(Ordering::Relaxed) {
                // omp_node_sdk::liveness::LivenessMonitor (docs/decisions.md Nachtrag 130/131).
                heartbeat.fetch_add(1, Ordering::Relaxed);
                let Some(sample) = app_sink.try_pull_sample(gst::ClockTime::from_mseconds(200)) else { continue };
                // Erstes Bild: `wpesrc` liefert (Grundlage für `media_ready`). Es beweist NICHT, dass das Skript der Seite
                // schon lief — darauf wartet `run()` gesondert (`page_accepts_commands`).
                page_ready.store(true, Ordering::Relaxed);
                let Some(buffer) = sample.buffer_owned() else { continue };
                let Some(mut frame) = converter.convert(&buffer) else { continue };
                for out in [&mut frame.fill, &mut frame.key] {
                    let out = out.make_mut();
                    out.set_pts(buffer.pts());
                    out.set_duration(buffer.duration());
                }
                let _ = fill_src.push_buffer(frame.fill);
                let _ = key_src.push_buffer(frame.key);
                if frame.blank {
                    stats.blank_run.fetch_add(1, Ordering::SeqCst);
                } else {
                    stats.blank_run.store(0, Ordering::SeqCst);
                }
                frames += 1;
                changed += u64::from(frame.rows > 0);
                let secs = since.elapsed().as_secs_f64();
                if secs >= 1.0 {
                    stats.fps10.store((frames as f64 * 10.0 / secs).round() as u64, Ordering::Relaxed);
                    stats.changed10.store((changed as f64 * 10.0 / secs).round() as u64, Ordering::Relaxed);
                    (since, frames, changed) = (std::time::Instant::now(), 0, 0);
                }
            }
        })
        .map_err(|e| PipelineError(format!("bridge thread: {e}")))?;
    Ok([fill, key])
}

struct Pipeline {
    pipeline: gst::Pipeline,
    wpesrc: gst::Element,
    page_ready: Arc<AtomicBool>,
    bridge_running: Arc<AtomicBool>,
    /// S. `spawn_output_bridge` — für `PipelineHandle::bridge_heartbeat_handle` (docs/decisions.md Nachtrag 132).
    bridge_heartbeat: Arc<AtomicU64>,
    stats: Arc<RenderStats>,
    _mxl_fill: MxlVideoOutput,
    _mxl_key: MxlVideoOutput,
}

impl Pipeline {
    fn build(config: &Config) -> Result<Self, PipelineError> {
        gst::init().map_err(|e| PipelineError(format!("gst init failed: {e}")))?;

        let pipeline = gst::Pipeline::new();

        let wpesrc = gst::ElementFactory::make("wpesrc")
            .name("wpesrc")
            .property("location", &config.harness_url)
            .property("draw-background", false)
            .build()
            .map_err(|e| PipelineError(format!("wpesrc: {e}")))?;

        let fast_caps = gst::ElementFactory::make("capsfilter")
            .property(
                "caps",
                gst::Caps::builder("video/x-raw")
                    .field("width", config.width as i32)
                    .field("height", config.height as i32)
                    .field("framerate", gst::Fraction::new(render_fps(), 1))
                    .build(),
            )
            .build()
            .map_err(|e| PipelineError(format!("capsfilter (render): {e}")))?;
        let rate = gst::ElementFactory::make("videorate")
            .property("drop-only", true)
            .build()
            .map_err(|e| PipelineError(format!("videorate (render): {e}")))?;
        let convert = gst::ElementFactory::make("videoconvert")
            .build()
            .map_err(|e| PipelineError(format!("videoconvert: {e}")))?;
        let caps = gst::ElementFactory::make("capsfilter")
            .property("caps", bgra_caps(config.width, config.height))
            .build()
            .map_err(|e| PipelineError(format!("capsfilter (bgra): {e}")))?;
        pipeline
            .add_many([&wpesrc, &fast_caps, &rate, &convert, &caps])
            .map_err(|e| PipelineError(format!("add source elements: {e}")))?;
        // `wpesrc`s "video"-Pad ist "Always" verfügbar (per gst-inspect-1.0
        // im K5-Teil-0-Spike geprüft, nicht angenommen) — normales
        // `link_many` reicht, kein `pad-added`-Handling nötig.
        gst::Element::link_many([&wpesrc, &fast_caps, &rate, &convert, &caps])
            .map_err(|e| PipelineError(format!("link source chain: {e}")))?;

        let bridge_running = Arc::new(AtomicBool::new(true));
        let bridge_heartbeat = Arc::new(AtomicU64::new(0));
        let page_ready = Arc::new(AtomicBool::new(false));
        let stats = Arc::new(RenderStats::default());
        let [fill_src, key_src] = spawn_output_bridge(
            &pipeline,
            &caps,
            (config.width, config.height),
            bridge_running.clone(),
            bridge_heartbeat.clone(),
            page_ready.clone(),
            stats.clone(),
        )?;

        let mxl_context = Arc::new(
            MxlContext::new(&config.domain)
                .map_err(|e| PipelineError(format!("MxlContext::new: {e}")))?,
        );

        let mxl_fill = MxlVideoOutput::new(
            &pipeline,
            &fill_src,
            mxl_context.clone(),
            &config.fill_flow_id,
            &format!("{} Fill", config.label),
            config.width,
            config.height,
            FRAMERATE_NUMERATOR,
            FRAMERATE_DENOMINATOR,
            // D8 Teil 3: kein Delay-Bedarf für dieses Ausgangsformat.
            Arc::new(AtomicU64::new(0)),
        )
        .map_err(PipelineError)?;
        mxl_fill.set_active(true);

        let mxl_key = MxlVideoOutput::new(
            &pipeline,
            &key_src,
            mxl_context,
            &config.key_flow_id,
            &format!("{} Key", config.label),
            config.width,
            config.height,
            FRAMERATE_NUMERATOR,
            FRAMERATE_DENOMINATOR,
            // D8 Teil 3: kein Delay-Bedarf für dieses Ausgangsformat.
            Arc::new(AtomicU64::new(0)),
        )
        .map_err(PipelineError)?;
        mxl_key.set_active(true);

        // Live-Test-Fund (K5-Teil-1, docs/decisions.md 2026-07-16): ein
        // einzelner `set_state(Playing)`-Aufruf ohne begleitendes
        // `get_state()` blieb hier dauerhaft hängen — per
        // `GST_DEBUG=GST_STATES:5` nachgewiesen: `wpevideosrc0` (die
        // Live-Quelle in `wpesrc`) meldet ihren eigenen Zustandswechsel
        // als `NO_PREROLL` statt `ASYNC`/`SUCCESS` (GStreamers Vertrag für
        // Live-Quellen: "liefert im PAUSED-Zustand keine Daten, also auch
        // kein echtes Preroll"), was sich bis zu `pipeline0` selbst
        // hochpflanzt (`gst_bin_change_state_func`: "we have NO_PREROLL
        // elements SUCCESS -> NO_PREROLL"). Ohne einen expliziten
        // `get_state()`-Aufruf (der GStreamers interne Zustands-Buchhaltung
        // tatsächlich abarbeitet) blieben die drei normalen, nicht-live
        // `appsink`s der Pipeline (Fill/Key-Brücke/Key-Ausgang) trotz je
        // eines erfolgreich zugestellten ersten Puffers dauerhaft in
        // `gst_base_sink_wait_preroll()` hängen. Fix: derselbe
        // zweistufige PAUSED→(`get_state`)→PLAYING→(`get_state`)-Ablauf,
        // den `gst-launch-1.0` (per eigenem Kontroll-Testlauf gegen
        // dieselbe `wpesrc`-URL bestätigt durchgehend funktionsfähig)
        // intern selbst fährt — `NO_PREROLL` ist dabei der erwartete,
        // nicht fehlerhafte Rückgabewert für den ersten Schritt.
        pipeline
            .set_state(gst::State::Paused)
            .map_err(|e| PipelineError(format!("set state paused: {e}")))?;
        let (paused_result, _, _) = pipeline.state(gst::ClockTime::from_seconds(5));
        if let Err(e) = paused_result {
            return Err(PipelineError(format!("pipeline did not reach PAUSED: {e:?}")));
        }
        pipeline
            .set_state(gst::State::Playing)
            .map_err(|e| PipelineError(format!("set state playing: {e}")))?;
        let (playing_result, _, _) = pipeline.state(gst::ClockTime::from_seconds(5));
        if let Err(e) = playing_result {
            return Err(PipelineError(format!("pipeline did not reach PLAYING: {e:?}")));
        }

        Ok(Pipeline {
            pipeline,
            wpesrc,
            page_ready,
            bridge_running,
            bridge_heartbeat,
            stats,
            _mxl_fill: mxl_fill,
            _mxl_key: mxl_key,
        })
    }

    fn run_javascript(&self, code: &str) {
        self.wpesrc.emit_by_name::<()>("run-javascript", &[&code]);
    }

    fn shutdown(&self) {
        self.bridge_running.store(false, Ordering::Relaxed);
        let _ = self.pipeline.set_state(gst::State::Null);
    }
}

/// Griff für den async Node-Lifecycle (`main.rs`): `media_ready`
/// (`ARCHITECTURE.md` §5 Punkt 6) meldet "bereit", sobald die
/// Harness-Seite nachweislich mindestens einen Frame gerendert hat —
/// unabhängig davon, ob schon ein Template sichtbar ist (die Pipeline
/// selbst produziert bereits gültige, wenn auch leere/transparente
/// MXL-Frames, das ist der relevante Medien-Fluss-Nachweis).
#[derive(Clone)]
pub struct PipelineHandle {
    commands: std::sync::mpsc::Sender<Command>,
    page_ready: Arc<AtomicBool>,
    bridge_heartbeat: Arc<AtomicU64>,
    stats: Arc<RenderStats>,
    main_loop_heartbeat: Arc<AtomicU64>,
}

impl PipelineHandle {
    pub fn send(&self, command: Command) {
        let _ = self.commands.send(command);
    }

    pub fn media_ready(&self) -> bool {
        self.page_ready.load(Ordering::Relaxed)
    }

    /// S. `omp_mediaio::mxl::MxlVideoOutput::heartbeat_handle` — für
    /// `omp_node_sdk::NodeHandle::register_worker` (docs/decisions.md
    /// Nachtrag 130-132).
    pub fn bridge_heartbeat_handle(&self) -> Arc<AtomicU64> {
        self.bridge_heartbeat.clone()
    }

    /// Bildrate des Renderers für das Panel (Parameter `render`).
    pub fn render_json(&self) -> Value {
        self.stats.to_json()
    }

    /// S. `bridge_heartbeat_handle`.
    pub fn main_loop_heartbeat_handle(&self) -> Arc<AtomicU64> {
        self.main_loop_heartbeat.clone()
    }

}

/// Nutzerauftrag "ograf burns cpu": `wpesrc`+`tee`+alle drei Branches
/// (Fill/Key) rendern/verteilen bislang UNBEDINGT mit voller
/// Auflösung bei 25fps weiter, auch wenn nichts sichtbar ist (`show`/
/// `hide` schalten bisher nur CSS auf der Seite um, s. Moduldoku)
/// — live gemessen: dominiert von GStreamers eigenen `tee`/`queue`-
/// Streaming-Threads, nicht von Node-eigenem Rust-Code. Fix: dieselbe
/// zweistufige `set_state`+`state()`-Choreografie wie beim initialen
/// Aufbau (s. `Pipeline::build`s ausführliche Doku zum `NO_PREROLL`-
/// Fund) — `NO_PREROLL` ist für den live `wpesrc` bei JEDEM Übergang
/// nach PAUSED der erwartete, korrekte `state()`-Erfolgswert, deshalb
/// hier bewusst NUR `result.is_err()` geprüft, kein zusätzlicher
/// `state == target`-Vergleich (der bei `NO_PREROLL` fälschlich
/// anschlagen könnte).
fn transition_pipeline(pipeline: &gst::Pipeline, target: gst::State, timeout_secs: u64) -> Result<(), String> {
    pipeline.set_state(target).map_err(|e| format!("set_state({target:?}): {e}"))?;
    let (result, _state, _pending) = pipeline.state(gst::ClockTime::from_seconds(timeout_secs));
    if result.is_err() {
        return Err(format!("Pipeline erreichte {target:?} nicht innerhalb {timeout_secs}s"));
    }
    Ok(())
}

fn js_str(s: &str) -> String {
    serde_json::to_string(s).unwrap_or_else(|_| "\"\"".to_string())
}

fn js_value(v: &Value) -> String {
    serde_json::to_string(v).unwrap_or_else(|_| "{}".to_string())
}

/// Leere Bilder, die nach `hide` mindestens durch Brücke und MXL-Schreiber gelaufen sein müssen (bei 25 Bildern/s 320 ms).
const BLANK_FRAMES_BEFORE_PAUSE: u64 = 8;
/// Spätestens jetzt pausieren, auch wenn noch etwas zu sehen ist (Vorlage räumt nicht auf; die Seite bricht nach 10 s selbst ab).
const PAUSE_AT_LATEST: Duration = Duration::from_secs(15);

fn may_pause(idle: Duration, blank_run: u64) -> bool {
    (idle >= Duration::from_millis(500) && blank_run >= BLANK_FRAMES_BEFORE_PAUSE) || idle >= PAUSE_AT_LATEST
}

fn show_js(layer_id: &str, template_id: &str, dir: &str, main: &str, data: &Value) -> String {
    format!(
        "window.omp.show({}, {}, {}, {}, {})",
        js_str(layer_id),
        serde_json::to_string(template_id).unwrap_or_else(|_| "\"\"".to_string()),
        serde_json::to_string(dir).unwrap_or_else(|_| "\"\"".to_string()),
        serde_json::to_string(main).unwrap_or_else(|_| "\"\"".to_string()),
        serde_json::to_string(data).unwrap_or_else(|_| "{}".to_string()),
    )
}

pub fn run(
    config: Config,
    tx: UnboundedSender<Event>,
    shutdown: Arc<AtomicBool>,
    ready: oneshot::Sender<Result<PipelineHandle, String>>,
    heartbeat: Arc<AtomicU64>,
) {
    let pipeline = match Pipeline::build(&config) {
        Ok(p) => p,
        Err(e) => {
            let _ = tx.send(Event::Error(e.to_string()));
            let _ = ready.send(Err(e.to_string()));
            return;
        }
    };

    // Live-Test-Fund (K5-Teil-1, per gdb/GST_DEBUG/CPU-Zeit-Vergleich
    // hart verifiziert, nicht angenommen): `wpesrc` kapselt einen eigenen
    // WebKit-Prozess (`WPEWebProcess`) und braucht eine laufende
    // `GMainLoop`, an die der Pipeline-`Bus` per `add_watch()`
    // angehängt ist — eine reine `MainLoop::run()` ohne angehängten Bus
    // reicht NICHT (ausprobiert, half nichts). Ohne diese Kombination
    // liefert `wpesrc` reproduzierbar genau eine Hand voll Puffer (das
    // initiale Setup) und geht danach messbar in Leerlauf: `WPEWebProcess`s
    // `/proc/<pid>/stat`-CPU-Zeit (utime/stime) blieb über mehrere
    // Sekunden exakt unverändert, während `gst-launch-1.0` gegen exakt
    // dieselbe Harness-URL/Topologie kontinuierlich mit ~25fps weiterlief
    // — der einzige Unterschied war `gst-launch-1.0`s eigene interne
    // GMainLoop+Bus-Verdrahtung. Kein anderer bisheriger Node brauchte
    // das (`videotestsrc`/`uridecodebin`/... sind reine GStreamer-
    // Streaming-Thread-Elemente ohne GLib-IPC-Unterbau). Ersetzt die
    // vorherige `poll_error()`-Bus-Pollschleife komplett (beide dieselbe
    // Bus-Queue zu lesen hätte sich gegenseitig Nachrichten weggeschnappt).
    let main_loop = gst::glib::MainLoop::new(None, false);
    let bus = pipeline.pipeline.bus().expect("pipeline always has a bus");
    let bus_tx = tx.clone();
    let bus_watch_guard = bus
        .add_watch(move |_bus, msg| {
            if let gst::MessageView::Error(err) = msg.view() {
                // Ein ERROR beendet den Datenfluss des Elements: die Ausgänge stünden ohne Neustart still.
                let _ = bus_tx.send(Event::Fatal(format!(
                    "{} ({})",
                    err.error(),
                    err.debug().unwrap_or_default()
                )));
            }
            gst::glib::ControlFlow::Continue
        })
        .expect("bus add_watch");
    // omp_node_sdk::liveness::LivenessMonitor (docs/decisions.md
    // Nachtrag 130-132): ein GLib-`MainLoop::run()` blockiert bis
    // `quit()`, es gibt keinen "Schleifenkopf" wie bei einer normalen
    // `while`-Schleife, den man einfach anticken könnte. Stattdessen ein
    // periodischer GLib-Timeout, VOR dem Thread-Spawn am Default-Context
    // registriert (an dem `main_loop` hängt, `MainLoop::new(None, ..)`)
    // — der Timeout wird nur dann tatsächlich ausgeführt, wenn der
    // gleich gestartete Thread den Context auch wirklich dispatcht;
    // bleibt `main_loop.run()` hängen oder stirbt der Thread, feuert der
    // Timeout nicht mehr, genau das gewünschte Liveness-Signal.
    let main_loop_heartbeat = Arc::new(AtomicU64::new(0));
    let main_loop_heartbeat_source = main_loop_heartbeat.clone();
    gst::glib::timeout_add(std::time::Duration::from_secs(1), move || {
        main_loop_heartbeat_source.fetch_add(1, Ordering::Relaxed);
        gst::glib::ControlFlow::Continue
    });

    let main_loop_thread = {
        let main_loop = main_loop.clone();
        thread::spawn(move || main_loop.run())
    };

    let (commands_tx, commands_rx) = std::sync::mpsc::channel::<Command>();
    let _ = ready.send(Ok(PipelineHandle {
        commands: commands_tx,
        page_ready: pipeline.page_ready.clone(),
        bridge_heartbeat: pipeline.bridge_heartbeat.clone(),
        stats: pipeline.stats.clone(),
        main_loop_heartbeat,
    }));

    // Ein `show()`/`hide()`, das eintrifft, bevor die Seite Befehle annimmt (z. B. sofort nach Node-Start), bleibt in
    // `schedule` liegen — `run-javascript` ist fire-and-forget, ein zu früher Aufruf ginge kommentarlos ins Leere
    // (`window.omp` existiert noch nicht).
    let mut schedule = Schedule::default();
    let latency = render_latency_ms();
    let mut first_frame_at: Option<std::time::Instant> = None;
    let mut accepts = false;
    // Nutzerauftrag "ograf burns cpu" (s. `transition_pipeline`-Doku): spiegelt den tatsächlichen Playing/Paused-Zustand.
    let mut rendering = true;
    // Seit wann nichts mehr sichtbar sein soll; `None` = mindestens eine Ebene steht.
    let mut idle_since = Some(std::time::Instant::now());
    // Aktuell sichtbare Ebenen (IDs) — Grundlage dafür, wann pausiert wird.
    let mut on_air: std::collections::HashSet<String> = std::collections::HashSet::new();
    // `OMP_OGRAF_KEEPALIVE=1`: nie pausieren — Fill/Key schreiben dann auch
    // im Leerlauf fortlaufend (leeres/transparentes Bild), Leser sehen einen
    // lebenden Flow statt eines eingefrorenen. Kostet die Leerlauf-CPU, die das
    // Pausieren spart (Standard AUS).
    let keepalive = std::env::var("OMP_OGRAF_KEEPALIVE").is_ok_and(|v| v == "1");
    let mut renderer: Option<u32> = None;
    let mut renderer_check = std::time::Instant::now();
    let (mut pinged, mut missed) = (std::time::Instant::now(), 0u32);

    loop {
        // omp_node_sdk::liveness::LivenessMonitor (docs/decisions.md
        // Nachtrag 130/131).
        heartbeat.fetch_add(1, Ordering::Relaxed);
        if shutdown.load(Ordering::Relaxed) {
            break;
        }

        // Bis zum nächsten Befehl, zur nächsten Fälligkeit oder zur nächsten Zustandsprüfung warten.
        let idle = if !accepts || (rendering && on_air.is_empty() && !keepalive) { 20 } else { 200 };
        let wait = match schedule.next_due() {
            Some(due) if accepts => (due - utc_now_ms()).clamp(0, idle),
            _ => idle,
        };
        match commands_rx.recv_timeout(Duration::from_millis(wait as u64)) {
            Ok(command) => {
                schedule.add(command, utc_now_ms(), latency);
                while let Ok(more) = commands_rx.try_recv() {
                    schedule.add(more, utc_now_ms(), latency);
                }
            }
            Err(std::sync::mpsc::RecvTimeoutError::Timeout) => {}
            Err(std::sync::mpsc::RecvTimeoutError::Disconnected) => thread::sleep(Duration::from_millis(20)),
        }

        if !accepts {
            if !pipeline.page_ready.load(Ordering::Relaxed) {
                continue;
            }
            let since = first_frame_at.get_or_insert_with(std::time::Instant::now).elapsed();
            let script_ready = config.script_ready.load(Ordering::Relaxed);
            if !page_accepts_commands(true, script_ready, since) {
                continue;
            }
            accepts = true;
            idle_since = Some(std::time::Instant::now());
            renderer = renderer_pid();
            pinged = std::time::Instant::now();
            config.script_ready.store(true, Ordering::Relaxed);
            if !script_ready {
                eprintln!("omp-ograf: Harness-Seite hat sich nicht bereit gemeldet, Befehle gehen trotzdem raus");
            }
        }

        // Stirbt der WebKit-Prozess, merkt `wpesrc` das nicht: im Leerlauf bliebe der Node scheinbar gesund und stürzte erst
        // beim nächsten Einblenden ab (live nachgestellt). Deshalb selbst nachsehen und sofort neu starten lassen.
        if renderer_check.elapsed() >= Duration::from_secs(1) {
            renderer_check = std::time::Instant::now();
            if renderer.is_some_and(|pid| !process_alive(pid)) {
                renderer = None;
                let _ = tx.send(Event::Fatal("Grafik-Renderer (WebKit) ist abgestürzt".to_string()));
                break;
            }
        }

        if pinged.elapsed() >= PING_EVERY {
            pinged = std::time::Instant::now();
            let before = missed;
            missed = missed_pings(missed, config.script_ready.swap(false, Ordering::Relaxed));
            if missed == WARN_MISSED_PINGS {
                eprintln!("omp-ograf: Seite antwortet seit {} s nicht (rendert={rendering}, Ebenen={})", (PING_EVERY * missed).as_secs(), on_air.len());
            } else if missed == 0 && before >= WARN_MISSED_PINGS {
                eprintln!("omp-ograf: Seite antwortet wieder, nach {} s", (PING_EVERY * before).as_secs());
            }
            if missed >= if rendering { MAX_MISSED_FRAME_PINGS } else { MAX_MISSED_PINGS } {
                renderer = None;
                let _ = tx.send(Event::Fatal("Grafik-Renderer (WebKit) reagiert nicht mehr".to_string()));
                break;
            }
            pipeline.run_javascript(if rendering { FRAME_PING_JS } else { PING_JS });
        }

        // Schon beim Vormerken weiterlaufen lassen: ein zeitgenaues Einblenden wartet sonst zusätzlich auf den Anlauf.
        if !rendering && schedule.has_show() {
            if let Err(e) = transition_pipeline(&pipeline.pipeline, gst::State::Playing, 5) {
                let _ = tx.send(Event::Error(format!("Playing vor Show fehlgeschlagen: {e}")));
            }
            rendering = true;
            pipeline.stats.active.store(true, Ordering::Relaxed);
            idle_since = Some(std::time::Instant::now());
        }

        while let Some(command) = schedule.take_due(utc_now_ms()) {
            match &command {
                Command::Show { layer_id, template_id, dir, main, data } => {
                    on_air.insert(layer_id.clone());
                    pipeline.run_javascript(&show_js(layer_id, template_id, dir, main, data));
                }
                Command::Update { layer_id, data } => {
                    pipeline.run_javascript(&format!("window.omp.update({}, {})", js_str(layer_id), js_value(data)));
                }
                Command::Continue { layer_id, step } => {
                    pipeline.run_javascript(&format!("window.omp.continue({}, {})", js_str(layer_id), step));
                }
                Command::Action { layer_id, action_id, payload } => {
                    pipeline.run_javascript(&format!("window.omp.action({}, {}, {})", js_str(layer_id), js_str(action_id), js_value(payload)));
                }
                Command::Hide { layer_id: Some(id) } => {
                    on_air.remove(id);
                    pipeline.run_javascript(&format!("window.omp.hide({})", js_str(id)));
                }
                Command::Hide { layer_id: None } => {
                    on_air.clear();
                    pipeline.run_javascript("window.omp.hide()");
                }
                // `Schedule::add` hat es ausgepackt; verschachteltes At gibt es nicht.
                Command::At { .. } => {}
            }
            idle_since = on_air.is_empty().then(std::time::Instant::now);
        }

        // Pausieren, wenn keine Ebene mehr steht — ohne den Befehlsweg aufzuhalten: kommt vorher ein neues `show`, läuft
        // die Pipeline einfach weiter. Gewartet wird auf durchgehend leere Bilder (sonst fröre ein Leser auf dem letzten
        // SICHTBAREN Bild ein, Nutzerfund 2026-10-13), auch bei langen Auslauf-Animationen.
        if let Some(since) = idle_since
            && !keepalive
            && rendering
            && !schedule.has_show()
            && may_pause(since.elapsed(), pipeline.stats.blank_run.load(Ordering::SeqCst))
        {
            if let Err(e) = transition_pipeline(&pipeline.pipeline, gst::State::Paused, 5) {
                let _ = tx.send(Event::Error(format!("Pausieren im Leerlauf fehlgeschlagen: {e}")));
                idle_since = Some(std::time::Instant::now());
            } else {
                rendering = false;
                pipeline.stats.active.store(false, Ordering::Relaxed);
            }
        }
    }

    // Nach einem Renderer-Absturz nicht mehr anfassen: `wpesrc` greift sonst auf die tote Seite zu; `main` beendet den Prozess.
    if renderer.is_none() && accepts && !shutdown.load(Ordering::Relaxed) {
        return;
    }
    pipeline.shutdown();
    drop(bus_watch_guard);
    main_loop.quit();
    let _ = main_loop_thread.join();
}

#[cfg(test)]
mod ready_tests {
    use super::*;

    #[test]
    fn commands_wait_for_the_page_script_with_a_fallback() {
        let early = Duration::from_secs(1);
        assert!(!page_accepts_commands(false, true, early));
        // erstes Bild allein reicht nicht: so ging das Einblenden beim Workflow-Start verloren
        assert!(!page_accepts_commands(true, false, early));
        assert!(page_accepts_commands(true, true, Duration::ZERO));
        assert!(page_accepts_commands(true, false, SCRIPT_READY_TIMEOUT));
    }

    #[test]
    fn one_answer_clears_the_missed_pings() {
        let after = |rounds: &[bool]| rounds.iter().fold(0, |m, a| missed_pings(m, *a));
        assert_eq!(after(&[false, false, true]), 0);
        assert_eq!(after(&[true, false, false, false]), WARN_MISSED_PINGS);
    }
}

#[cfg(test)]
mod schedule_tests {
    use super::*;

    fn show(l: &str) -> Command {
        Command::Show { layer_id: l.into(), template_id: l.into(), dir: l.into(), main: "m.js".into(), data: Value::Null }
    }
    fn hide(l: Option<&str>) -> Command {
        Command::Hide { layer_id: l.map(str::to_string) }
    }
    fn update(l: &str) -> Command {
        Command::Update { layer_id: l.into(), data: Value::Null }
    }
    fn at(t: i64, c: Command) -> Command {
        Command::At { at_utc_ms: t, inner: Box::new(c) }
    }
    fn name(c: &Command) -> String {
        let n = match c {
            Command::Show { .. } => "show",
            Command::Update { .. } => "update",
            Command::Hide { .. } => "hide",
            _ => "?",
        };
        format!("{n}:{}", c.layer().unwrap_or("*"))
    }
    fn drain(s: &mut Schedule, now: i64) -> Vec<String> {
        std::iter::from_fn(|| s.take_due(now)).map(|c| name(&c)).collect()
    }

    #[test]
    fn a_scheduled_command_does_not_hold_up_other_layers() {
        let mut s = Schedule::default();
        s.add(at(3000, show("a")), 1000, 100);
        s.add(show("b"), 1000, 100);
        assert_eq!(drain(&mut s, 1000), ["show:b"]);
        assert!(s.has_show());
        assert_eq!(s.next_due(), Some(2900), "Render-Vorlauf abgezogen");
        assert!(drain(&mut s, 2899).is_empty());
        assert_eq!(drain(&mut s, 2900), ["show:a"]);
    }

    #[test]
    fn order_within_a_layer_is_kept() {
        let mut s = Schedule::default();
        s.add(at(3000, show("a")), 1000, 0);
        s.add(update("a"), 1001, 0);
        assert!(drain(&mut s, 2999).is_empty(), "Update wartet auf sein Einblenden");
        assert_eq!(drain(&mut s, 3000), ["show:a", "update:a"]);
    }

    #[test]
    fn immediate_hide_drops_what_is_still_pending() {
        let mut s = Schedule::default();
        s.add(at(3000, show("a")), 1000, 0);
        s.add(at(3000, show("b")), 1000, 0);
        s.add(hide(Some("a")), 1000, 0);
        assert_eq!(drain(&mut s, 1000), ["hide:a"]);
        s.add(hide(None), 1000, 0);
        assert_eq!(drain(&mut s, 9000), ["hide:*"]);
    }

    #[test]
    fn wrong_timestamps_are_bounded() {
        let mut s = Schedule::default();
        s.add(at(i64::MAX, show("a")), 1000, 0);
        assert_eq!(s.next_due(), Some(1000 + MAX_LEAD_MS));
        s.add(at(5, show("b")), 1000, 0);
        assert_eq!(drain(&mut s, 1000), ["show:b"], "Vergangenes sofort");
    }

    #[test]
    fn pauses_only_after_blank_frames() {
        let s = Duration::from_secs;
        assert!(!may_pause(s(0), 500));
        assert!(!may_pause(s(4), 0), "lange Auslauf-Animation läuft noch");
        assert!(may_pause(s(1), BLANK_FRAMES_BEFORE_PAUSE));
        assert!(may_pause(PAUSE_AT_LATEST, 0));
    }

    #[test]
    fn process_state_is_read_from_proc() {
        assert!(process_alive(std::process::id()));
        assert!(!process_alive(u32::MAX));
    }
}
