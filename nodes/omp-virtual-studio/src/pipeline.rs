//! Medienweg des virtuellen Studios: liest das Kamerabild (`video/v210`) aus MXL, lässt [`Engine`] jedes Bild rechnen und schreibt es
//! unter **demselben Grain-Index** wieder hinaus. Der Ton läuft unverändert mit gleichem Sample-Index durch: Bild und Ton bleiben
//! lippensynchron, egal wie lange das Rechnen dauert. Es wird nicht gewandelt; passt das Format nicht, wird die Verbindung mit klarer
//! Meldung abgelehnt.

use std::sync::Arc;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::mpsc::{Receiver, Sender};
use std::time::Duration;

use omp_mediaio::domainwatch::DomainWatch;
use omp_mediaio::mxl::{MxlContext, ReadWatch};
use omp_mediaio::rawcopy::{
    AudioFormat, AvDelay, RawAudioCopy, RawVideoCopy, VideoFormat, VideoTransform, check_audio_passthrough, check_passthrough,
};
use omp_virtual_studio::engine::{Engine, Shared};
use omp_virtual_studio::screen::{Picture, SCREENS};
use tokio::sync::mpsc::UnboundedSender;
use tokio::sync::oneshot;

pub const SAMPLE_RATE: u32 = 48_000;

pub struct Config {
    pub domain: String,
    pub video_flow_id: String,
    pub audio_flow_id: String,
    pub label: String,
    pub width: u32,
    pub height: u32,
    pub framerate_numerator: u32,
    pub framerate_denominator: u32,
    pub audio_channels: u32,
    /// Nur für den Latenzausgleich (`setOutputDelay`).
    pub delay: Arc<AvDelay>,
    pub shared: Arc<Shared>,
}

pub enum Event {
    /// Bild (Index 0), Ton (1) bzw. Monitor-Eingang (2…) wird gerade nicht angenommen (`Some`) oder wieder angenommen (`None`).
    Input(usize, Option<String>),
    Error(String),
    /// Beginn (`Some`) oder Ende (`None`) dauerhafter Überlast.
    Overload(Option<String>),
}

enum Command {
    /// Im Domain-Verzeichnis wurde ein Flow angelegt oder entfernt (inotify) — offene Verbindungen erneut versuchen.
    DomainChanged,
    /// Ein Kopierer hat seine Quelle verloren (kein Grain seit 3 s) — Zweig neu aufbauen.
    SourceLost,
    ConnectVideo(String),
    DisconnectVideo,
    ConnectAudio(String),
    DisconnectAudio,
    ConnectScreen(usize, String),
    DisconnectScreen(usize),
}

#[derive(Clone)]
pub struct PipelineHandle {
    commands: Sender<Command>,
    video_flowed: Arc<AtomicBool>,
    audio_flowed: Arc<AtomicBool>,
    /// "aktiv" oder "abgelehnt: <Grund>" — nur Anzeige.
    video_mode: Arc<std::sync::Mutex<String>>,
    audio_mode: Arc<std::sync::Mutex<String>>,
}

impl PipelineHandle {
    pub fn connect_video(&self, flow_id: String) {
        self.video_flowed.store(false, Ordering::Relaxed);
        let _ = self.commands.send(Command::ConnectVideo(flow_id));
    }
    pub fn disconnect_video(&self) {
        self.video_flowed.store(false, Ordering::Relaxed);
        let _ = self.commands.send(Command::DisconnectVideo);
    }
    pub fn connect_audio(&self, flow_id: String) {
        self.audio_flowed.store(false, Ordering::Relaxed);
        let _ = self.commands.send(Command::ConnectAudio(flow_id));
    }
    pub fn disconnect_audio(&self) {
        self.audio_flowed.store(false, Ordering::Relaxed);
        let _ = self.commands.send(Command::DisconnectAudio);
    }
    /// Monitor-Eingang `slot` (0-basiert) verbinden bzw. trennen.
    pub fn connect_screen(&self, slot: usize, flow_id: String) {
        let _ = self.commands.send(Command::ConnectScreen(slot, flow_id));
    }
    pub fn disconnect_screen(&self, slot: usize) {
        let _ = self.commands.send(Command::DisconnectScreen(slot));
    }
    /// Ob in der verbundenen Quelle mindestens ein Bild floss (media-ready).
    pub fn media_ready(&self) -> bool {
        self.video_flowed.load(Ordering::Relaxed)
    }
    pub fn audio_flowed(&self) -> bool {
        self.audio_flowed.load(Ordering::Relaxed)
    }
    pub fn video_mode(&self) -> String {
        self.video_mode.lock().expect("lock poisoned").clone()
    }
    pub fn audio_mode(&self) -> String {
        self.audio_mode.lock().expect("lock poisoned").clone()
    }
}

/// Präfix permanenter Fehler (Format passt nicht): kein erneuter Versuch, bis die Verbindung geändert wird.
const FORMAT_ERR: &str = "FORMAT: ";

fn connect_video(
    ctx: &Arc<MxlContext>,
    source_flow_id: &str,
    config: &Config,
    flowed: Arc<AtomicBool>,
    mode: &Arc<std::sync::Mutex<String>>,
    wake: &Arc<dyn Fn() + Send + Sync>,
) -> Result<RawVideoCopy, String> {
    let target = VideoFormat {
        width: config.width,
        height: config.height,
        rate_num: config.framerate_numerator,
        rate_den: config.framerate_denominator,
    };
    let set_mode = |m: String| *mode.lock().expect("lock poisoned") = m;
    // Fehlt der Quell-Flow noch (Start-Reihenfolge), ist das kein Formatfehler: Fehler ohne Präfix wird bei der nächsten
    // Änderung der Domain erneut versucht.
    let source_def = ctx.flow_def(source_flow_id).map_err(|e| format!("Quelle {source_flow_id}: {e}"))?;
    let def = match check_passthrough(&source_def, target) {
        Ok(def) => def,
        Err(why) => {
            set_mode(format!("abgelehnt: {why}"));
            return Err(format!(
                "{FORMAT_ERR}Kamerabild passt nicht zum virtuellen Studio ({why}): einen Scaler/Normalizer \
                 davor schalten oder das Format des Nodes (OMP_WIDTH/OMP_HEIGHT/OMP_FRAMERATE_NUM/DEN) an die Quelle anpassen."
            ));
        }
    };
    let mut watch: Option<ReadWatch> = None;
    let (watch_ctx, watch_id) = (ctx.clone(), config.video_flow_id.clone());
    let mut engine = Engine::new(
        config.shared.clone(),
        Box::new(move || {
            if watch.is_none() {
                watch = ReadWatch::new(watch_ctx.clone(), &watch_id).ok();
            }
            watch.as_ref()?.since_read()
        }),
    );
    let transform: VideoTransform = Box::new(move |index, src, dst| engine.frame(index, src, dst));
    let rc = RawVideoCopy::start_transformed(
        ctx.clone(),
        ctx.clone(),
        source_flow_id,
        def,
        &config.video_flow_id,
        &config.label,
        target,
        flowed,
        wake.clone(),
        Some(config.delay.clone()),
        Some(transform),
        omp_mediaio::rawcopy::StallPolicy::Reopen,
    )
    .map_err(|e| format!("Kopierer: {e}"))?;
    set_mode("aktiv".to_string());
    Ok(rc)
}

fn connect_audio(
    ctx: &Arc<MxlContext>,
    source_flow_id: &str,
    config: &Config,
    flowed: Arc<AtomicBool>,
    mode: &Arc<std::sync::Mutex<String>>,
    wake: &Arc<dyn Fn() + Send + Sync>,
) -> Result<RawAudioCopy, String> {
    let target = AudioFormat { sample_rate: SAMPLE_RATE, channels: config.audio_channels };
    let set_mode = |m: String| *mode.lock().expect("lock poisoned") = m;
    let source_def = ctx.flow_def(source_flow_id).map_err(|e| format!("Quelle {source_flow_id}: {e}"))?;
    let def = match check_audio_passthrough(&source_def, target) {
        Ok(def) => def,
        Err(why) => {
            set_mode(format!("abgelehnt: {why}"));
            return Err(format!(
                "{FORMAT_ERR}Ton-Quelle passt nicht zum virtuellen Studio ({why}). Die Quelle auf {SAMPLE_RATE} Hz / {} Kanäle bringen \
                 oder OMP_AUDIO_CHANNELS des Nodes anpassen.",
                config.audio_channels
            ));
        }
    };
    let rc = RawAudioCopy::start_delayed(
        ctx.clone(),
        ctx.clone(),
        source_flow_id,
        def,
        &config.audio_flow_id,
        &config.label,
        target,
        flowed,
        wake.clone(),
        Some(config.delay.clone()),
        omp_mediaio::rawcopy::StallPolicy::Reopen,
    )
    .map_err(|e| format!("Kopierer: {e}"))?;
    set_mode("aktiv".to_string());
    Ok(rc)
}

/// Liest die Bilder eines Monitor-Eingangs (beliebige Größe und Bildrate) und legt das neueste verkleinert ab.
struct ScreenReader {
    running: Arc<AtomicBool>,
    dead: Arc<AtomicBool>,
    handle: Option<std::thread::JoinHandle<()>>,
}

impl ScreenReader {
    fn start(ctx: &Arc<MxlContext>, flow_id: &str, shared: Arc<Shared>, slot: usize, wake: Arc<dyn Fn() + Send + Sync>) -> Result<Self, String> {
        let def: serde_json::Value = serde_json::from_str(&ctx.flow_def(flow_id).map_err(|e| format!("Quelle {flow_id}: {e}"))?)
            .map_err(|e| format!("Quelle {flow_id}: {e}"))?;
        let n = |v: &serde_json::Value| v.as_u64().unwrap_or(0);
        let interlace = def["interlace_mode"].as_str().unwrap_or("progressive");
        if def["media_type"] != "video/v210" || interlace != "progressive" {
            return Err(format!("{FORMAT_ERR}Monitor-Eingang braucht progressives Bild (video/v210)"));
        }
        let (w, h) = (n(&def["frame_width"]) as usize, n(&def["frame_height"]) as usize);
        let (num, den) = (n(&def["grain_rate"]["numerator"]) as u32, n(&def["grain_rate"]["denominator"]).max(1) as u32);
        if !(16..=8192).contains(&w) || !(16..=8192).contains(&h) || num == 0 {
            return Err(format!("{FORMAT_ERR}Monitor-Eingang: Bildformat {w}×{h} nicht unterstützt"));
        }
        let reader = ctx
            .instance()
            .create_flow_reader(flow_id)
            .and_then(|r| r.to_grain_reader())
            .map_err(|e| format!("create_flow_reader({flow_id}): {e}"))?;
        let running = Arc::new(AtomicBool::new(true));
        let dead = Arc::new(AtomicBool::new(false));
        let (run, gone, ctx) = (running.clone(), dead.clone(), ctx.clone());
        let handle = std::thread::Builder::new()
            .name("monitorbild".into())
            .spawn(move || {
                let now = || ctx.ns_to_index(ctx.now_ns(), num, den).unwrap_or(0);
                let mut index = now().saturating_sub(2);
                let mut last_ok = std::time::Instant::now();
                let mut taken: Option<std::time::Instant> = None;
                while run.load(Ordering::Relaxed) {
                    match reader.get_complete_grain(index, Duration::from_millis(200)) {
                        Ok(g) if g.index == index => {
                            let width = shared.picture_width[slot].load(Ordering::Relaxed);
                            // Ohne Fläche nichts rechnen, ohne Zuschauer nur ein Bild je Sekunde. Das Kontrollbild im
                            // Bedienfeld zählt als Zuschauer, auch wenn am Ausgang niemand liest.
                            let watched = !shared.idle.load(Ordering::Relaxed) || shared.preview.requested_within(Duration::from_secs(3));
                            if width > 0 && (watched || taken.is_none_or(|t| t.elapsed() >= Duration::from_secs(1)))
                                && let Some(p) = Picture::from_v210(&g.payload, w, h, width)
                            {
                                *shared.pictures[slot].lock().expect("lock poisoned") = Some(Arc::new(p));
                                taken = Some(std::time::Instant::now());
                            }
                            last_ok = std::time::Instant::now();
                            // Immer das neueste Bild: nie hinter der Uhr herlaufen.
                            index = (index + 1).max(now().saturating_sub(2));
                        }
                        Ok(g) if g.index > index => index = now().saturating_sub(1),
                        Ok(_) => {}
                        Err(_) => {
                            std::thread::sleep(Duration::from_millis(5));
                            index = index.max(now().saturating_sub(2));
                        }
                    }
                    if last_ok.elapsed() > Duration::from_secs(3) {
                        *shared.pictures[slot].lock().expect("lock poisoned") = None;
                        gone.store(true, Ordering::Relaxed);
                        wake();
                        break;
                    }
                }
                *shared.pictures[slot].lock().expect("lock poisoned") = None;
            })
            .map_err(|e| format!("thread: {e}"))?;
        Ok(ScreenReader { running, dead, handle: Some(handle) })
    }
}

impl Drop for ScreenReader {
    fn drop(&mut self) {
        self.running.store(false, Ordering::Relaxed);
        if let Some(h) = self.handle.take() {
            let _ = h.join();
        }
    }
}

/// Ein Monitor-Eingang: gewählte Quelle und laufender Leser.
#[derive(Default)]
struct ScreenInput {
    wanted: Option<String>,
    reader: Option<ScreenReader>,
}

impl ScreenInput {
    /// Baut den Leser (neu) auf, wenn eine Quelle gewählt ist und keiner läuft. `Some(Meldung)`, wenn das Ergebnis neu ist.
    fn open(&mut self, ctx: &Arc<MxlContext>, shared: &Arc<Shared>, slot: usize, wake: &Arc<dyn Fn() + Send + Sync>) -> Option<Option<String>> {
        if self.reader.as_ref().is_some_and(|r| r.dead.load(Ordering::Relaxed)) {
            self.reader = None;
        }
        let id = self.wanted.clone()?;
        if self.reader.is_some() {
            return None;
        }
        match ScreenReader::start(ctx, &id, shared.clone(), slot, wake.clone()) {
            Ok(r) => {
                self.reader = Some(r);
                Some(None)
            }
            Err(e) => {
                if e.starts_with(FORMAT_ERR) {
                    self.wanted = None;
                }
                Some(Some(e.trim_start_matches(FORMAT_ERR).to_string()))
            }
        }
    }
}

pub fn run(
    config: Config,
    tx: UnboundedSender<Event>,
    shutdown: Arc<AtomicBool>,
    ready: oneshot::Sender<Result<PipelineHandle, String>>,
    heartbeat: Arc<AtomicU64>,
) {
    let ctx = match MxlContext::new(&config.domain) {
        Ok(c) => Arc::new(c),
        Err(e) => {
            let _ = tx.send(Event::Error(e.clone()));
            let _ = ready.send(Err(e));
            return;
        }
    };

    let (commands_tx, commands_rx): (Sender<Command>, Receiver<Command>) =
        std::sync::mpsc::channel();
    let video_flowed = Arc::new(AtomicBool::new(false));
    let audio_flowed = Arc::new(AtomicBool::new(false));
    let video_mode = Arc::new(std::sync::Mutex::new(String::new()));
    let audio_mode = Arc::new(std::sync::Mutex::new(String::new()));
    let _ = ready.send(Ok(PipelineHandle {
        commands: commands_tx.clone(),
        video_flowed: video_flowed.clone(),
        audio_flowed: audio_flowed.clone(),
        video_mode: video_mode.clone(),
        audio_mode: audio_mode.clone(),
    }));

    // Ereignisse statt Nachsehen im Takt: ein inotify-Beobachter weckt die Schleife, wenn im Domainverzeichnis ein Flow
    // erscheint oder verschwindet; die Kopierer wecken sie, wenn ihre Quelle verloren geht. Dazwischen schläft sie (nur ein
    // 2-s-Herzschlag für die Liveness-Überwachung des Node-SDK).
    let wake: Arc<dyn Fn() + Send + Sync> = {
        let tx = commands_tx.clone();
        let m = std::sync::Mutex::new(());
        Arc::new(move || {
            let _g = m.lock();
            let _ = tx.send(Command::SourceLost);
        })
    };
    let watcher = match DomainWatch::new(std::path::Path::new(&config.domain)) {
        Ok(w) => {
            let tx = commands_tx.clone();
            let stop = shutdown.clone();
            Some(std::thread::spawn(move || {
                while !stop.load(Ordering::Relaxed) {
                    // Blockiert im Kernel bis zu einer Änderung; die Sekunde ist nur die Stopp-Prüfung.
                    if w.wait(Some(Duration::from_secs(1))) && tx.send(Command::DomainChanged).is_err() {
                        break;
                    }
                }
            }))
        }
        Err(e) => {
            eprintln!("omp-virtual-studio: Domain {} nicht beobachtbar ({e}) — Quellen, die später erscheinen, werden nicht automatisch erkannt", config.domain);
            None
        }
    };
    let mut video: Option<RawVideoCopy> = None;
    let mut audio: Option<RawAudioCopy> = None;
    let mut last_audio: Option<String> = None;
    let mut retry_video: Option<String> = None;
    let mut last_video: Option<String> = None; // zuletzt gewählte Videoquelle (für den Neuaufbau eines gestorbenen Kopierers)
    let mut retry_audio: Option<String> = None;
    let mut load = Overload::default();
    let mut screens: [ScreenInput; SCREENS] = Default::default();
    loop {
        heartbeat.fetch_add(1, Ordering::Relaxed);
        if shutdown.load(Ordering::Relaxed) {
            break;
        }
        if let Some(m) = load.check(config.shared.frames.load(Ordering::Relaxed), config.shared.dropped.load(Ordering::Relaxed)) {
            let _ = tx.send(Event::Overload(m));
        }
        match commands_rx.recv_timeout(Duration::from_secs(2)) {
            Ok(Command::ConnectVideo(id)) => {
                last_video = Some(id.clone());
                video = None;
                match connect_video(&ctx, &id, &config, video_flowed.clone(), &video_mode, &wake) {
                    Ok(p) => {
                        video = Some(p);
                        retry_video = None;
                        let _ = tx.send(Event::Input(0, None));
                    }
                    Err(e) => {
                        let _ = tx.send(Event::Input(0, Some(e.trim_start_matches(FORMAT_ERR).to_string())));
                        // Formatfehler sind endgültig (kein Dauer-Neuversuch), alles andere wird wiederholt.
                        retry_video = (!e.starts_with(FORMAT_ERR)).then(|| id.clone());
                    }
                }
            }
            Ok(Command::DisconnectVideo) => {
                video = None;
                retry_video = None;
                last_video = None;
                let _ = tx.send(Event::Input(0, None));
                video_mode.lock().expect("lock poisoned").clear();
            }
            Ok(Command::ConnectAudio(id)) => {
                last_audio = Some(id.clone());
                audio = None;
                match connect_audio(&ctx, &id, &config, audio_flowed.clone(), &audio_mode, &wake) {
                    Ok(p) => {
                        audio = Some(p);
                        retry_audio = None;
                        let _ = tx.send(Event::Input(1, None));
                    }
                    Err(e) => {
                        let _ = tx.send(Event::Input(1, Some(e.trim_start_matches(FORMAT_ERR).to_string())));
                        retry_audio = (!e.starts_with(FORMAT_ERR)).then(|| id.clone());
                    }
                }
            }
            Ok(Command::DisconnectAudio) => {
                audio = None;
                retry_audio = None;
                last_audio = None;
                let _ = tx.send(Event::Input(1, None));
                audio_mode.lock().expect("lock poisoned").clear();
            }
            // Quelle verloren: nur den Zweig abbauen und merken. KEIN sofortiger neuer Versuch — die Flow-Datei eines beendeten
            // Schreibers bleibt liegen, ein Neuöffnen würde nach 3 s wieder scheitern (verstecktes Polling im 3-s-Takt). Der
            // nächste Versuch kommt erst, wenn sich im Domainverzeichnis etwas ändert (Flow neu angelegt/ersetzt).
            Ok(Command::SourceLost) => {
                // Ein Kopierer, dessen Quelle verschwand (neu angelegt/gestoppt), baut sich neu auf.
                if video.as_ref().is_some_and(RawVideoCopy::is_dead) {
                    eprintln!("omp-virtual-studio: Videoquelle liefert keine Bilder mehr — verbinde neu");
                    video = None;
                    video_flowed.store(false, Ordering::Relaxed);
                    retry_video = last_video.clone();
                }
                if audio.as_ref().is_some_and(RawAudioCopy::is_dead) {
                    eprintln!("omp-virtual-studio: Tonquelle liefert nichts mehr — verbinde neu");
                    audio = None;
                    audio_flowed.store(false, Ordering::Relaxed);
                    retry_audio = last_audio.clone();
                }
            }
            // Ein Flow wurde angelegt oder entfernt: offene Verbindungen erneut versuchen (inotify, kein Nachsehen im Takt).
            // Auch im 2-s-Takt: eine Pause oder ein schneller Neustart der Quelle ändert am Domain-Verzeichnis nichts mehr.
            Ok(Command::DomainChanged) | Err(std::sync::mpsc::RecvTimeoutError::Timeout) => {
                for (slot, screen) in screens.iter_mut().enumerate() {
                    if let Some(message) = screen.open(&ctx, &config.shared, slot, &wake) {
                        let _ = tx.send(Event::Input(2 + slot, message));
                    }
                }
                // Ein Kopierer, dessen Quelle verschwand (neu angelegt/gestoppt), baut sich neu auf.
                if video.as_ref().is_some_and(RawVideoCopy::is_dead) {
                    eprintln!("omp-virtual-studio: Videoquelle liefert keine Bilder mehr — verbinde neu");
                    video = None;
                    video_flowed.store(false, Ordering::Relaxed);
                    retry_video = last_video.clone();
                }
                if audio.as_ref().is_some_and(RawAudioCopy::is_dead) {
                    eprintln!("omp-virtual-studio: Tonquelle liefert nichts mehr — verbinde neu");
                    audio = None;
                    audio_flowed.store(false, Ordering::Relaxed);
                    retry_audio = last_audio.clone();
                }
                // Die Quelle erscheint evtl. erst später in der Eingangsdomain (Start-Reihenfolge) — erneut versuchen.
                if video.is_none()
                    && let Some(id) = retry_video.clone()
                    && let Ok(p) = connect_video(&ctx, &id, &config, video_flowed.clone(), &video_mode, &wake)
                {
                    video = Some(p);
                    retry_video = None;
                    let _ = tx.send(Event::Input(0, None));
                }
                if audio.is_none()
                    && let Some(id) = retry_audio.clone()
                    && let Ok(p) = connect_audio(&ctx, &id, &config, audio_flowed.clone(), &audio_mode, &wake)
                {
                    audio = Some(p);
                    retry_audio = None;
                    let _ = tx.send(Event::Input(1, None));
                }
            }
            Ok(Command::ConnectScreen(slot, id)) => {
                screens[slot] = ScreenInput { wanted: Some(id), reader: None };
                if let Some(message) = screens[slot].open(&ctx, &config.shared, slot, &wake) {
                    let _ = tx.send(Event::Input(2 + slot, message));
                }
            }
            Ok(Command::DisconnectScreen(slot)) => {
                screens[slot] = ScreenInput::default();
                let _ = tx.send(Event::Input(2 + slot, None));
            }
            Err(std::sync::mpsc::RecvTimeoutError::Disconnected) => break,
        }
    }
    drop(video);
    drop(audio);
    drop(screens);
    if let Some(w) = watcher {
        let _ = w.join();
    }
}

/// Meldet einmal, wenn dauerhaft Bilder ausfallen, weil das Rechnen dem Takt nicht nachkommt.
struct Overload {
    at: std::time::Instant,
    frames: u64,
    dropped: u64,
    bad: u32,
    reported: bool,
}

impl Default for Overload {
    fn default() -> Self {
        Overload { at: std::time::Instant::now(), frames: 0, dropped: 0, bad: 0, reported: false }
    }
}

impl Overload {
    /// `Some(Some(text))` beim Beginn, `Some(None)` wenn es wieder reicht. Der Text enthält keine laufenden Zahlen, sonst
    /// entstünde bei jeder Prüfung ein neuer Alarm.
    fn check(&mut self, frames: u64, dropped: u64) -> Option<Option<String>> {
        if self.at.elapsed() < Duration::from_secs(4) {
            return None;
        }
        let (f, d) = (frames - self.frames, dropped - self.dropped);
        (self.at, self.frames, self.dropped) = (std::time::Instant::now(), frames, dropped);
        self.bad = if d * 20 > f + d { self.bad + 1 } else { 0 };
        if self.bad == 3 && !self.reported {
            self.reported = true;
            return Some(Some(
                "Rechenleistung reicht nicht: Bilder werden ausgelassen. Kleineres Format, Personenerkennung nur jedes zweite Bild \
                 (person.every), stehende Kamera oder mehr Threads (OMP_STUDIO_THREADS) wählen."
                    .into(),
            ));
        }
        (self.bad == 0 && std::mem::take(&mut self.reported)).then_some(None)
    }
}
