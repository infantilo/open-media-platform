//! Verbindet Bedienung und Bildtakt: [`Shared`] hält Einstellungen, Ebenen und Messwerte, [`Engine`] rechnet je Bild. Bilder laden
//! und Kameradaten empfangen passiert in eigenen Threads; der Bildtakt wartet nie darauf.

use std::collections::VecDeque;
use std::path::PathBuf;
use std::sync::atomic::{AtomicBool, AtomicU8, AtomicU32, AtomicU64, Ordering};
use std::sync::mpsc::{Sender, SyncSender, sync_channel};
use std::sync::{Arc, Condvar, Mutex};
use std::time::{Duration, Instant};

use gstreamer as gst;
use gstreamer::prelude::*;
use gstreamer_app as gst_app;
use omp_mediaio::preview::Broadcaster;
use serde_json::{Value, json};

use crate::image;
use crate::key::{KeyColor, Plate};
use crate::person::Person;
use crate::render::{Look, Mode, Renderer, View};
use crate::scene::{Layer, Pose};
use crate::screen::{Picture, SCREENS, Screen};
use crate::settings::{Presets, Settings};
use crate::track::{Follow, Receiver, Sample};

/// Bilder für die Wandaufnahme (Rauschen mitteln).
const PLATE_FRAMES: u32 = 8;
/// Ansichten des Kontrollbilds.
const VIEWS: [&str; 4] = ["program", "source", "matte", "backdrop"];
/// Takt des Kontrollbilds.
const PREVIEW_EVERY: Duration = Duration::from_millis(120);
/// So lange ohne Leser am Ausgang, bis der Node nur noch jedes [`IDLE_STEP`]-te Bild rechnet.
const IDLE_AFTER: Duration = Duration::from_secs(10);
const READ_FRESH: Duration = Duration::from_secs(3);
const IDLE_STEP: u64 = 5;
/// Kameradaten gelten als ausgefallen, wenn so lange kein Paket kam.
const TRACKING_FRESH: Duration = Duration::from_millis(500);

type Reply = Sender<Result<(), String>>;

enum Job {
    Pick(f32, f32, Reply),
    Auto(Reply),
    Plate(Vec<KeyColor>, u32, Reply),
}

pub struct Config {
    pub width: usize,
    pub height: usize,
    pub fps: f32,
    pub media_dir: PathBuf,
    pub model: PathBuf,
    /// Ohne Leser am Ausgang sparen.
    pub idle_save: bool,
}

pub struct Shared {
    pub cfg: Config,
    settings: Mutex<Settings>,
    presets: Mutex<Presets>,
    /// (Einstellungen geändert, Bildliste geändert)
    dirty: Mutex<bool>,
    wake: Condvar,
    look: Mutex<Option<Arc<Look>>>,
    jobs: Mutex<VecDeque<Job>>,
    view: AtomicU8,
    receiver: Mutex<Option<Receiver>>,
    reference: Mutex<Option<Sample>>,
    /// Hinweise zu Ebenen und Kameradaten.
    notice: Mutex<Vec<String>>,
    /// Warum Bild, Ton bzw. ein Monitor-Eingang gerade nicht angenommen werden (leer: alles in Ordnung). Das Bedienfeld zeigt es an.
    pub input_error: Mutex<[String; 2 + SCREENS]>,
    /// Die Kamera, wie sie VISCA-Steuerungen sehen (s. [`crate::ptz_in`]).
    pub ptz: Mutex<omp_ptz::sim::SimCam>,
    /// Adresse des VISCA-Empfängers (leer: nicht aktiv).
    pub ptz_address: std::sync::OnceLock<String>,
    ptz_driving: AtomicBool,
    /// Kameraschätzung aus dem Bild: passende Stellen (0 = verloren) und Wunsch nach neuer Nullstellung.
    image_points: AtomicU32,
    image_reset: AtomicBool,
    model_ok: bool,
    /// Monitor-Eingänge: letztes Bild je Fläche und die dafür sinnvolle Breite.
    pub pictures: [Mutex<Option<Arc<Picture>>>; SCREENS],
    pub picture_width: [AtomicU32; SCREENS],
    /// Ecken der gefundenen Flächen (Anzeige).
    screen_quads: Mutex<[Option<crate::screen::Quad>; SCREENS]>,
    pub preview: Arc<Broadcaster>,
    pub frames: Arc<AtomicU64>,
    pub dropped: AtomicU64,
    /// Mittlere Rechenzeit je Bild und letzte Erkennung (Mikrosekunden).
    frame_us: AtomicU32,
    infer_us: AtomicU32,
    pub idle: AtomicBool,
    stop: AtomicBool,
}

impl Shared {
    pub fn new(cfg: Config, preview: Arc<Broadcaster>) -> Arc<Shared> {
        let model_ok = match Person::load(&cfg.model) {
            Ok(_) => true,
            Err(e) => {
                eprintln!("omp-virtual-studio: Personenerkennung nicht verfügbar: {e}");
                false
            }
        };
        let s = Arc::new(Shared {
            input_error: Default::default(),
            ptz: Mutex::new(crate::ptz_in::camera()),
            ptz_address: Default::default(),
            ptz_driving: AtomicBool::new(false),
            image_points: AtomicU32::new(0),
            image_reset: AtomicBool::new(false),
            cfg,
            settings: Mutex::default(),
            presets: Mutex::default(),
            dirty: Mutex::new(true),
            wake: Condvar::new(),
            look: Mutex::new(None),
            jobs: Mutex::default(),
            view: AtomicU8::new(0),
            receiver: Mutex::new(None),
            reference: Mutex::new(None),
            notice: Mutex::default(),
            model_ok,
            pictures: Default::default(),
            picture_width: Default::default(),
            screen_quads: Default::default(),
            preview,
            frames: Arc::default(),
            dropped: AtomicU64::new(0),
            frame_us: AtomicU32::new(0),
            infer_us: AtomicU32::new(0),
            idle: AtomicBool::new(false),
            stop: AtomicBool::new(false),
        });
        let t = s.clone();
        std::thread::Builder::new().name("ebenen".into()).spawn(move || t.loader()).expect("Thread");
        s
    }

    pub fn stop(&self) {
        self.stop.store(true, Ordering::Relaxed);
        self.touch();
    }

    fn touch(&self) {
        *self.dirty.lock().expect("lock poisoned") = true;
        self.wake.notify_all();
    }

    // ── Einstellungen ───────────────────────────────────────────────────────────────────────────────────────────────────

    pub fn get(&self, name: &str) -> Option<Value> {
        self.settings.lock().expect("lock poisoned").get(name).cloned()
    }

    pub fn set(&self, name: &str, value: &Value) -> Result<(), String> {
        if name == "mode" && value == "person" && !self.model_ok {
            return Err("Personenerkennung nicht verfügbar: Modelldatei fehlt".into());
        }
        let mut s = self.settings.lock().expect("lock poisoned");
        if s.set(name, value)? {
            // Ecken gehören zum Bild und zur Farbe, für die sie gesetzt wurden.
            if name == "background.image" {
                (1..=SCREENS).for_each(|i| _ = s.set(&format!("screen{i}.corners"), &json!("")));
            } else if let Some(screen) = name.strip_suffix(".color")
                && screen.starts_with("screen")
                && matches!(value.as_str(), Some("green" | "blue"))
            {
                _ = s.set(&format!("{screen}.corners"), &json!(""));
            }
            if matches!(name, "key.y" | "key.cb" | "key.cr") {
                s.plate = None; // Die Wandaufnahme gehört zur alten Farbe.
            }
            drop(s);
            self.touch();
        }
        Ok(())
    }

    pub fn set_pose(&self, pose: [(&str, Option<f64>); 3]) -> Result<(), String> {
        let mut s = self.settings.lock().expect("lock poisoned");
        let mut next = s.clone();
        for (n, v) in pose {
            if let Some(v) = v {
                next.set(n, &json!(v))?;
            }
        }
        *s = next;
        drop(s);
        self.touch();
        Ok(())
    }

    pub fn stopped(&self) -> bool {
        self.stop.load(Ordering::Relaxed)
    }
    pub fn camera_pose(&self) -> (f64, f64, f64) {
        let s = self.settings.lock().expect("lock poisoned");
        (s.num("camera.x") as f64, s.num("camera.y") as f64, s.num("camera.zoom") as f64)
    }
    /// Eine PTZ-Steuerung fährt: Position übernehmen, Kamerabewegung auf „von Hand“.
    pub fn drive_camera(&self, (x, y, zoom): (f64, f64, f64)) {
        let manual = self.settings.lock().expect("lock poisoned").set("camera.source", &json!("manual"));
        let pose = self.set_pose([("camera.x", Some(x)), ("camera.y", Some(y)), ("camera.zoom", Some(zoom))]);
        if let Err(e) = manual.map(|_| ()).and(pose) {
            eprintln!("omp-virtual-studio: PTZ-Fahrt nicht übernommen: {e}");
        }
    }
    pub fn set_ptz_driving(&self, on: bool) {
        self.ptz_driving.store(on, Ordering::Relaxed);
    }

    pub fn save_preset(&self, name: &str) -> Result<(), String> {
        let s = self.settings.lock().expect("lock poisoned").clone();
        self.presets.lock().expect("lock poisoned").save(name, &s)
    }
    pub fn recall_preset(&self, name: &str) -> Result<(), String> {
        let v = self.presets.lock().expect("lock poisoned").0.get(name).cloned().ok_or("Voreinstellung nicht gefunden")?;
        if v["mode"] == "person" && !self.model_ok {
            return Err("Voreinstellung nutzt die Personenerkennung, deren Modelldatei fehlt".into());
        }
        self.settings.lock().expect("lock poisoned").merge(&v);
        self.touch();
        Ok(())
    }
    pub fn delete_preset(&self, name: &str) -> Result<(), String> {
        self.presets.lock().expect("lock poisoned").0.remove(name).map(|_| ()).ok_or("Voreinstellung nicht gefunden".into())
    }

    pub fn state(&self) -> Value {
        let r = *self.reference.lock().expect("lock poisoned");
        json!({
            "settings": self.settings.lock().expect("lock poisoned").to_json(),
            "presets": self.presets.lock().expect("lock poisoned").0,
            "reference": r.map(|r| json!([r.pan, r.tilt, r.x, r.y, r.height, r.zoom])),
            "ptzPresets": self.ptz.lock().expect("lock poisoned").presets.iter().enumerate()
                .filter_map(|(n, p)| p.map(|(pan, tilt, zoom)| json!([n, pan, tilt, zoom]))).collect::<Vec<_>>(),
        })
    }
    pub fn restore(&self, v: &Value) {
        self.settings.lock().expect("lock poisoned").merge(&v["settings"]);
        if v["presets"].is_object() {
            *self.presets.lock().expect("lock poisoned") = Presets::from_json(&v["presets"]);
        }
        if let Some(a) = v["reference"].as_array().filter(|a| a.len() == 6) {
            let f = |i: usize| a[i].as_f64().unwrap_or(0.0) as f32;
            *self.reference.lock().expect("lock poisoned") = Some(Sample { pan: f(0), tilt: f(1), x: f(2), y: f(3), height: f(4), zoom: f(5) as u32 });
        }
        if let Some(list) = v["ptzPresets"].as_array() {
            let mut cam = self.ptz.lock().expect("lock poisoned");
            cam.presets = [None; 64];
            for p in list {
                let at = |i: usize| p[i].as_i64().unwrap_or(0);
                if let Some(slot) = cam.presets.get_mut(at(0) as usize) {
                    *slot = Some((at(1) as i16, at(2) as i16, at(3) as u16));
                }
            }
        }
        self.touch();
    }

    // ── Aufträge an den Bildtakt ────────────────────────────────────────────────────────────────────────────────────────

    fn job(&self, make: impl FnOnce(Reply) -> Job) -> Result<(), String> {
        let (tx, rx) = std::sync::mpsc::channel();
        self.jobs.lock().expect("lock poisoned").push_back(make(tx));
        rx.recv_timeout(Duration::from_secs(4)).unwrap_or_else(|_| {
            self.jobs.lock().expect("lock poisoned").clear();
            Err("kein Bild von der Kamera".into())
        })
    }
    pub fn pick(&self, x: f64, y: f64) -> Result<(), String> {
        self.job(|r| Job::Pick(x as f32, y as f32, r))
    }
    pub fn auto_color(&self) -> Result<(), String> {
        self.job(Job::Auto)
    }
    pub fn capture_plate(&self) -> Result<(), String> {
        self.job(|r| Job::Plate(Vec::new(), 0, r))
    }
    pub fn clear_plate(&self) {
        self.settings.lock().expect("lock poisoned").plate = None;
        self.touch();
    }

    // ── Kameradaten ─────────────────────────────────────────────────────────────────────────────────────────────────────

    fn latest_sample(&self) -> Option<(Instant, Sample)> {
        self.receiver.lock().expect("lock poisoned").as_ref().and_then(|r| r.history.lock().expect("lock poisoned").latest())
    }
    pub fn set_reference(&self) -> Result<(), String> {
        if self.settings.lock().expect("lock poisoned").text("camera.source") == "image" {
            self.image_reset.store(true, Ordering::Relaxed);
            return Ok(());
        }
        let (_, s) = self.latest_sample().filter(|(t, _)| t.elapsed() < TRACKING_FRESH).ok_or("keine Kameradaten")?;
        *self.reference.lock().expect("lock poisoned") = Some(s);
        Ok(())
    }

    // ── Anzeige ─────────────────────────────────────────────────────────────────────────────────────────────────────────

    pub fn view(&self) -> &'static str {
        VIEWS[self.view.load(Ordering::Relaxed) as usize]
    }
    pub fn set_view(&self, v: &str) -> bool {
        let i = VIEWS.iter().position(|n| *n == v);
        i.inspect(|i| self.view.store(*i as u8, Ordering::Relaxed)).is_some()
    }

    /// Ordner der eigenen Bilder (absolut): das Bedienfeld sucht darüber den passenden Ort im Dateispeicher.
    pub fn media_dir(&self) -> String {
        std::path::absolute(&self.cfg.media_dir).unwrap_or_else(|_| self.cfg.media_dir.clone()).to_string_lossy().into_owned()
    }

    pub fn images(&self) -> Value {
        let files = image::list(&self.cfg.media_dir);
        let with = |b: &[&str]| b.iter().map(|s| s.to_string()).chain(files.iter().cloned()).collect::<Vec<_>>();
        let mut back = with(&image::BUILTIN_BACK);
        back.insert(0, crate::render::LIVE_BLUR.into());
        json!({"background": back, "set": with(&image::BUILTIN_MIDDLE), "front": with(&image::BUILTIN_FRONT)})
    }

    pub fn status(&self) -> Value {
        let s = self.settings.lock().expect("lock poisoned").clone();
        let mut settings = s.to_json();
        settings.as_object_mut().expect("Objekt").remove("plate");
        let (ms, budget) = (self.frame_us.load(Ordering::Relaxed) as f32 / 1000.0, 1000.0 / self.cfg.fps);
        let round = |v: f32| (v as f64 * 10.0).round() / 10.0;
        let latest = self.latest_sample();
        let presets: Vec<String> = self.presets.lock().expect("lock poisoned").0.keys().cloned().collect();
        json!({
            "settings": settings,
            "plate": s.plate.is_some(),
            "presets": presets,
            "personAvailable": self.model_ok,
            "view": self.view(),
            "notice": *self.notice.lock().expect("lock poisoned"),
            "inputError": self.input_error.lock().expect("lock poisoned").iter().filter(|e| !e.is_empty()).cloned().collect::<Vec<_>>().join(" "),
            "stats": {
                "frameMs": round(ms), "budgetMs": round(budget), "corePercent": round(ms / budget * 100.0),
                "inferMs": round(self.infer_us.load(Ordering::Relaxed) as f32 / 1000.0),
                "dropped": self.dropped.load(Ordering::Relaxed), "idle": self.idle.load(Ordering::Relaxed),
            },
            "screens": self.screen_quads.lock().expect("lock poisoned").iter().zip(&self.pictures).map(|(q, p)| json!({
                "corners": q,
                "input": p.lock().expect("lock poisoned").is_some(),
            })).collect::<Vec<_>>(),
            "ptzAddress": self.ptz_address.get(),
            "imagePoints": self.image_points.load(Ordering::Relaxed),
            "tracking": {
                "active": latest.is_some_and(|(t, _)| t.elapsed() < TRACKING_FRESH),
                "reference": self.reference.lock().expect("lock poisoned").is_some(),
                "sample": latest.map(|(_, s)| json!({"pan": s.pan, "tilt": s.tilt, "x": s.x, "y": s.y, "height": s.height, "zoom": s.zoom})),
            },
        })
    }

    // ── Ebenen laden ────────────────────────────────────────────────────────────────────────────────────────────────────

    fn loader(&self) {
        // Der letzte Teil ist der Stand der Bilddatei: überschrieben oder gelöscht heißt neu laden.
        type Key = (String, bool, u32, u32, String, image::Stamp);
        type Loaded = (Arc<Layer>, [Option<Arc<Screen>>; SCREENS]);
        let mut cache: Vec<(Key, Option<Loaded>)> = Vec::new();
        let mut version = 0u64;
        while !self.stop.load(Ordering::Relaxed) {
            {
                let d = self.dirty.lock().expect("lock poisoned");
                // Alle zwei Sekunden: fehlt eine Datei, ist sie inzwischen vielleicht da.
                let (mut d, _) = self.wake.wait_timeout_while(d, Duration::from_secs(2), |d| !*d).expect("lock poisoned");
                if !std::mem::take(&mut *d) && cache.iter().all(|c| c.1.is_some() && image::stamp(&self.cfg.media_dir, &c.0.0) == c.0.5) {
                    continue;
                }
            }
            let s = self.settings.lock().expect("lock poisoned").clone();
            let mut notice = Vec::new();
            self.tracking_socket(&s, &mut notice);
            let margin = s.num("scene.margin") / 100.0;
            let specs = s.screens();
            // Die Flächen stecken im Hintergrundbild: ändern sie sich, wird es neu gebaut.
            let spec_key = if specs.iter().any(Option::is_some) { format!("{specs:?}") } else { String::new() };
            let key = |name: &str, alpha: bool, blur: f32| {
                (name.to_string(), alpha, (blur * 1000.0) as u32, (margin * 1000.0) as u32, if alpha { String::new() } else { spec_key.clone() }, image::stamp(&self.cfg.media_dir, name))
            };
            let publish = |mut look: Look, version: &mut u64| {
                let mut slot = self.look.lock().expect("lock poisoned");
                let same = |a: &Option<crate::scene::Placed>, b: &Option<crate::scene::Placed>| match (a, b) {
                    (None, None) => true,
                    (Some(a), Some(b)) => Arc::ptr_eq(&a.layer, &b.layer) && a.depth == b.depth && a.floor == b.floor,
                    _ => false,
                };
                if !slot.as_ref().is_some_and(|o| same(&o.back, &look.back) && same(&o.middle, &look.middle) && o.live_blur == look.live_blur) {
                    *version += 1;
                }
                look.version = *version;
                *slot = Some(Arc::new(look));
            };
            // Erst alles, was ohne Laden geht: Regler sollen sofort greifen. Fehlende Ebenen zeigen solange das vorige Bild.
            let before = self.look.lock().expect("lock poisoned").clone();
            let mut missing = false;
            let mut slot = 0;
            let quick = Look::from_settings(&s, &mut |name, alpha, blur| {
                let old = before.as_ref().and_then(|l| if !alpha { l.back.clone() } else if slot == 0 && name == s.text("set.image") { l.middle.clone() } else { l.front.clone() });
                slot += alpha as usize;
                match cache.iter().find(|c| c.0 == key(name, alpha, blur)) {
                    Some((_, Some(l))) => Some(l.0.clone()),
                    _ => {
                        missing = true;
                        old.map(|p| p.layer)
                    }
                }
            });
            // Flächen zum gerade gezeigten Hintergrund (beim Laden noch die bisherigen).
            let screens_of = |cache: &[(Key, Option<Loaded>)], look: &Look, before: Option<&Arc<Look>>| {
                let Some(back) = &look.back else { return Default::default() };
                cache
                    .iter()
                    .find_map(|c| c.1.as_ref().filter(|l| Arc::ptr_eq(&l.0, &back.layer)).map(|l| l.1.clone()))
                    .or_else(|| before.map(|b| b.screens.clone()))
                    .unwrap_or_default()
            };
            let mut quick = quick;
            quick.screens = screens_of(&cache, &quick, before.as_ref());
            if !missing || before.is_some() {
                publish(quick, &mut version);
            }
            if missing {
                let look = Look::from_settings(&s, &mut |name, alpha, blur| {
                    let k = key(name, alpha, blur);
                    if let Some((_, Some(l))) = cache.iter().find(|c| c.0 == k) {
                        return Some(l.0.clone());
                    }
                    let none = Default::default();
                    let wanted = if alpha { &none } else { &specs };
                    let l = match image::load_with_screens(&self.cfg.media_dir, name, self.cfg.width, self.cfg.height, margin, alpha, blur, wanted) {
                        Ok((l, screens)) => Some((Arc::new(l), screens.map(|s| s.map(Arc::new)))),
                        Err(e) => {
                            notice.push(format!("Bild {name}: {e}"));
                            None
                        }
                    };
                    cache.retain(|c| c.0 != k);
                    cache.push((k, l.clone()));
                    l.map(|l| l.0)
                });
                let mut look = look;
                look.screens = screens_of(&cache, &look, None);
                publish(look, &mut version);
            }
            // Nur die gerade benutzten Ebenen behalten (je ein Bild in voller Größe).
            let used: Vec<Key> = {
                let mut v = Vec::new();
                Look::from_settings(&s, &mut |n, a, b| {
                    v.push(key(n, a, b));
                    None
                });
                v
            };
            cache.retain(|c| used.contains(&c.0));
            let shown = self.look.lock().expect("lock poisoned").as_ref().map(|l| l.screens.clone()).unwrap_or_default();
            for (i, (screen, spec)) in shown.iter().zip(&specs).enumerate() {
                self.picture_width[i].store(screen.as_ref().map_or(0, |s| s.want_width), Ordering::Relaxed);
                if let Some(spec) = spec
                    && screen.is_none()
                {
                    let what = match spec.color {
                        crate::screen::Color::Green => "keine grüne Fläche",
                        crate::screen::Color::Blue => "keine blaue Fläche",
                        crate::screen::Color::Free => "keine nutzbare Fläche",
                    };
                    let what = if s.text("background.image") == crate::render::LIVE_BLUR { "braucht ein Hintergrundbild".into() } else { format!("{what} im Hintergrundbild") };
                    notice.push(format!("Monitorfläche {}: {what}", i + 1));
                }
            }
            *self.screen_quads.lock().expect("lock poisoned") = shown.map(|s| s.map(|s| s.quad));
            if s.text("mode") == "person" && !self.model_ok {
                notice.push("Personenerkennung nicht verfügbar: Modelldatei fehlt. Es wird nur der Hintergrund gezeigt.".into());
            }
            let mut n = self.notice.lock().expect("lock poisoned");
            if *n != notice {
                notice.iter().for_each(|m| eprintln!("omp-virtual-studio: {m}"));
                *n = notice;
            }
        }
    }

    fn tracking_socket(&self, s: &Settings, notice: &mut Vec<String>) {
        let want = (s.text("camera.source") == "tracking").then(|| (s.num("tracking.port") as u16, s.num("tracking.camera") as u8));
        let old = {
            let mut r = self.receiver.lock().expect("lock poisoned");
            if r.as_ref().map(|r| (r.port, r.camera)) == want {
                return;
            }
            r.take()
        };
        // Port zuerst freigeben. Das Beenden wartet auf den Empfänger: außerhalb der Sperre, der Bildtakt liest mit.
        drop(old);
        let Some((port, camera)) = want else { return };
        match Receiver::start(port, camera) {
            Ok(n) => *self.receiver.lock().expect("lock poisoned") = Some(n),
            Err(e) => notice.push(e),
        }
    }
}

/// Gibt an, wie lange der Ausgang nicht mehr gelesen wurde.
pub type SinceRead = Box<dyn FnMut() -> Option<Duration> + Send>;

pub struct Engine {
    shared: Arc<Shared>,
    r: Renderer,
    /// Threads ohne und mit Personenerkennung.
    threads: (usize, usize),
    person: Option<Person>,
    follow: Option<[Follow; 3]>,
    walk: f32,
    /// Nur solange die Bewegung aus dem Bild kommt.
    motion: Option<crate::motion::Tracker>,
    last: Option<u64>,
    jpeg: SyncSender<(usize, usize, Vec<u8>)>,
    previewed: Instant,
    since_read: SinceRead,
    read_checked: Instant,
    unread_since: Option<Instant>,
}

impl Engine {
    pub fn new(shared: Arc<Shared>, since_read: SinceRead) -> Engine {
        let (tx, rx) = sync_channel::<(usize, usize, Vec<u8>)>(1);
        let out = shared.preview.clone();
        std::thread::Builder::new()
            .name("kontrollbild".into())
            .spawn(move || {
                let mut enc: Option<Jpeg> = None;
                while let Ok((w, h, i420)) = rx.recv() {
                    if enc.is_none() {
                        enc = Jpeg::new(w, h).map_err(|e| eprintln!("omp-virtual-studio: Kontrollbild: {e}")).ok();
                    }
                    if let Some(j) = enc.as_ref().and_then(|e| e.encode(i420)) {
                        out.publish(&j);
                    }
                }
            })
            .expect("Thread");
        let mut r = Renderer::new(shared.cfg.width, shared.cfg.height);
        let cores = std::thread::available_parallelism().map_or(1, |n| n.get());
        let threads = crate::bands::threads(std::env::var("OMP_STUDIO_THREADS").ok().as_deref(), cores);
        eprintln!("omp-virtual-studio: Bildberechnung auf {} von {cores} Kernen, mit Personenerkennung auf {}", threads.0, threads.1);
        r.set_threads(threads.0);
        Engine {
            r,
            threads,
            shared,
            person: None,
            follow: None,
            walk: 0.0,
            motion: None,
            last: None,
            jpeg: tx,
            previewed: Instant::now(),
            since_read,
            read_checked: Instant::now(),
            unread_since: None,
        }
    }

    /// Ein Bild; `false` = nicht ausgeben (Ebenen noch nicht geladen oder Sparbetrieb ohne Zuschauer).
    pub fn frame(&mut self, index: u64, src: &[u8], dst: &mut [u8]) -> bool {
        let shared = self.shared.clone();
        let gap = self.last.map_or(1, |l| index.saturating_sub(l)).clamp(1, 250);
        self.last = Some(index);
        shared.dropped.fetch_add(gap - 1, Ordering::Relaxed);
        // Dauer statt CPU-Zeit dieses Threads: die Arbeit verteilt sich auf mehrere.
        let t = Instant::now();
        self.jobs(src);
        let Some(look) = shared.look.lock().expect("lock poisoned").clone() else { return false };
        if self.unwatched() && !index.is_multiple_of(IDLE_STEP) {
            return false;
        }
        let dt = gap as f32 / shared.cfg.fps;
        let mut pose = self.pose(index, dt);
        self.follow_image(src, &mut pose);
        let mut look = (*look).clone();
        if look.mode == Mode::Person {
            if look.person_every == 0 {
                look.person_every = if shared.cfg.fps > 31.0 { 2 } else { 1 };
            }
            if self.person.is_none() {
                self.person = Person::load(&shared.cfg.model).ok();
            }
        } else if self.person.is_some() {
            self.person = None;
        }
        self.r.pictures = std::array::from_fn(|i| shared.pictures[i].lock().expect("lock poisoned").clone());
        self.r.set_threads(if look.mode == Mode::Person { self.threads.1 } else { self.threads.0 });
        self.r.frame(src, dst, &look, &pose, self.person.as_mut());
        if look.mode != Mode::Bypass
            && let Some((cx, _, area)) = self.r.matte.centroid()
            && area > 0.01
        {
            self.walk = (cx - 0.5) * 2.0;
        }
        let us = t.elapsed().as_secs_f32() * 1e6;
        let old = shared.frame_us.load(Ordering::Relaxed) as f32;
        shared.frame_us.store(if old == 0.0 { us } else { old + (us - old) * 0.05 } as u32, Ordering::Relaxed);
        shared.infer_us.store(self.person.as_ref().map_or(0.0, |p| p.infer_ms * 1000.0) as u32, Ordering::Relaxed);
        shared.frames.fetch_add(1, Ordering::Relaxed);
        if self.previewed.elapsed() >= PREVIEW_EVERY && shared.preview.requested_within(Duration::from_secs(3)) {
            self.previewed = Instant::now();
            let view = match shared.view() {
                "source" => View::Source,
                "matte" => View::Matte,
                "backdrop" => View::Backdrop,
                _ => View::Program,
            };
            let p = match view {
                View::Backdrop => self.r.preview_backdrop(&look),
                View::Source => self.r.preview(src, view),
                _ => self.r.preview(dst, view),
            };
            let _ = self.jpeg.try_send(p);
        }
        true
    }

    /// Liest seit [`IDLE_AFTER`] niemand den Ausgang? Jedes fünfte Bild kommt trotzdem, daran erkennt MXL neue Leser.
    fn unwatched(&mut self) -> bool {
        if !self.shared.cfg.idle_save {
            return false;
        }
        if self.read_checked.elapsed() > Duration::from_millis(100) {
            self.read_checked = Instant::now();
            match (self.since_read)() {
                Some(d) if d > READ_FRESH => _ = self.unread_since.get_or_insert_with(Instant::now),
                _ => self.unread_since = None,
            }
        }
        let idle = self.unread_since.is_some_and(|t| t.elapsed() > IDLE_AFTER);
        if self.shared.idle.swap(idle, Ordering::Relaxed) != idle {
            eprintln!("omp-virtual-studio: {}", if idle { "kein Leser am Ausgang, rechne nur jedes 5. Bild" } else { "Leser am Ausgang, volle Bildrate" });
        }
        idle
    }

    fn jobs(&mut self, src: &[u8]) {
        let Some(job) = self.shared.jobs.lock().expect("lock poisoned").pop_front() else { return };
        let range = self.shared.settings.lock().expect("lock poisoned").num("key.range");
        let apply = |color: KeyColor, plate: Option<Arc<Plate>>| {
            let mut s = self.shared.settings.lock().expect("lock poisoned");
            s.set_key_color(color);
            s.plate = plate;
            drop(s);
            self.shared.touch();
        };
        match job {
            Job::Pick(x, y, reply) => {
                let c = self.r.pick(src, x, y);
                let ok = (c.cb - 512.0).hypot(c.cr - 512.0) >= 30.0;
                if ok {
                    apply(c, None);
                }
                let _ = reply.send(ok.then_some(()).ok_or("dort ist keine kräftige Farbe".into()));
            }
            Job::Auto(reply) => {
                let r = Plate::from_cells(&self.r.cells(src), range).map(|p| apply(p.color, None));
                let _ = reply.send(r);
            }
            Job::Plate(mut sum, n, reply) => {
                let cells = self.r.cells(src);
                if sum.is_empty() {
                    sum = cells;
                } else {
                    for (s, c) in sum.iter_mut().zip(cells) {
                        *s = KeyColor { y: s.y + c.y, cb: s.cb + c.cb, cr: s.cr + c.cr };
                    }
                }
                if n + 1 < PLATE_FRAMES {
                    self.shared.jobs.lock().expect("lock poisoned").push_front(Job::Plate(sum, n + 1, reply));
                    return;
                }
                let k = 1.0 / PLATE_FRAMES as f32;
                sum.iter_mut().for_each(|c| *c = KeyColor { y: c.y * k, cb: c.cb * k, cr: c.cr * k });
                let r = Plate::from_cells(&sum, range).map(|p| apply(p.color, Some(Arc::new(p))));
                let _ = reply.send(r);
            }
        }
    }

    /// Bewegung „aus dem Bild“: die am echten Hintergrund gemessene Verschiebung bewegt alle Ebenen gleich (wie ein Schwenk),
    /// der Zoom vergrößert sie mit. Von Hand eingestellte Lage kommt dazu.
    fn follow_image(&mut self, src: &[u8], pose: &mut Pose) {
        let (from_image, margin) = {
            let s = self.shared.settings.lock().expect("lock poisoned");
            (s.text("camera.source") == "image" && s.text("mode") != "bypass", s.num("scene.margin") / 100.0)
        };
        if !from_image {
            self.motion = None;
            self.shared.image_points.store(0, Ordering::Relaxed);
            return;
        }
        let (gray, scale) = self.r.gray(src);
        let tracker = self.motion.get_or_insert_with(Default::default);
        if self.shared.image_reset.swap(false, Ordering::Relaxed) {
            tracker.reset();
        }
        // Vor dem ersten gerechneten Bild gibt es noch keine Matte: die Nullstellung würde die Person mitmessen.
        if self.r.matte.h == 0 {
            return;
        }
        let m = tracker.update(gray);
        self.shared.image_points.store(tracker.points as u32, Ordering::Relaxed);
        pose.rot = (pose.rot.0 + m.dx * scale, pose.rot.1 + m.dy * scale);
        // Kleiner als die Ebenen reichen geht nicht (sonst bliebe der Rand leer).
        pose.zoom *= m.zoom.clamp(1.0 / (1.0 + margin), 3.0);
    }

    fn pose(&mut self, index: u64, dt: f32) -> Pose {
        let s = self.shared.settings.lock().expect("lock poisoned");
        let (w, h) = (self.shared.cfg.width as f32, self.shared.cfg.height as f32);
        let half = s.num("scene.margin") / 200.0;
        let (mut x, y, zoom) = (s.num("camera.x") / 100.0, s.num("camera.y") / 100.0, s.num("camera.zoom") / 100.0);
        let (amount, time) = (s.num("camera.amount") / 100.0, s.num("camera.time"));
        let source = s.text("camera.source");
        match source {
            "drift" => {
                let t = index as f64 / self.shared.cfg.fps as f64 / s.num("camera.period") as f64;
                x += amount * (t.fract() * std::f64::consts::TAU).sin() as f32;
            }
            "person" => x += amount * self.walk,
            _ => {}
        }
        // Die Eigenbewegung ist schon weich; nachgeführt würde sie nur kleiner und später.
        // Eine PTZ-Fahrt hat ihre Geschwindigkeit selbst: nachgeführt würde sie träge dem Joystick folgen.
        let ease = if source == "drift" || self.shared.ptz_driving.load(Ordering::Relaxed) { 0.0 } else { time };
        let target = [(x.clamp(-1.0, 1.0), ease), (y.clamp(-1.0, 1.0), time), (zoom, time)];
        let f = self.follow.get_or_insert_with(|| target.map(|(v, _)| Follow::at(v)));
        let [x, y, zoom] = std::array::from_fn(|i| f[i].step(target[i].0, target[i].1, dt));
        // Kamera nach rechts = Bild nach links; nach oben = Bild nach unten.
        let mut pose = Pose { rot: (0.0, 0.0), shift: (-x * half * w, y * half * h), zoom };
        if source == "tracking" {
            let delay = Duration::from_secs_f32(s.num("tracking.delayMs") / 1000.0);
            let now = Instant::now();
            let r = self.shared.receiver.lock().expect("lock poisoned");
            if let Some(sample) = r.as_ref().and_then(|r| r.history.lock().expect("lock poisoned").at(now.checked_sub(delay).unwrap_or(now))) {
                let reference = *self.shared.reference.lock().expect("lock poisoned").get_or_insert(sample);
                let p = s.lens().pose(&sample, &reference, w);
                pose = Pose { rot: p.rot, shift: (p.shift.0 + pose.shift.0, p.shift.1 + pose.shift.1), zoom: p.zoom * pose.zoom };
            }
        }
        pose
    }
}

/// Kleiner JPEG-Kodierer für das Kontrollbild.
struct Jpeg {
    pipe: gst::Pipeline,
    src: gst_app::AppSrc,
    sink: gst_app::AppSink,
}

impl Jpeg {
    fn new(w: usize, h: usize) -> Result<Jpeg, String> {
        let desc = format!(
            "appsrc name=src format=time caps=video/x-raw,format=I420,width={w},height={h},framerate=0/1,colorimetry=bt709 \
             ! videoconvert n-threads=1 ! video/x-raw,format=I420,colorimetry=1:4:0:0 ! jpegenc quality=75 ! appsink name=sink sync=false"
        );
        let e = |e: &dyn std::fmt::Display| e.to_string();
        let pipe = gst::parse::launch(&desc).map_err(|x| e(&x))?.downcast::<gst::Pipeline>().map_err(|_| "keine Pipeline")?;
        let src = pipe.by_name("src").and_then(|s| s.downcast().ok()).ok_or("appsrc")?;
        let sink = pipe.by_name("sink").and_then(|s| s.downcast().ok()).ok_or("appsink")?;
        pipe.set_state(gst::State::Playing).map_err(|x| e(&x))?;
        Ok(Jpeg { pipe, src, sink })
    }

    fn encode(&self, i420: Vec<u8>) -> Option<Vec<u8>> {
        let mut b = gst::Buffer::from_mut_slice(i420);
        b.get_mut()?.set_pts(gst::ClockTime::ZERO);
        self.src.push_buffer(b).ok()?;
        let s = self.sink.try_pull_sample(gst::ClockTime::from_seconds(2))?;
        Some(s.buffer()?.map_readable().ok()?.to_vec())
    }
}

impl Drop for Jpeg {
    fn drop(&mut self) {
        let _ = self.pipe.set_state(gst::State::Null);
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::rows::{Row, pack};
    use omp_mediaio::v210::stride;

    const W: usize = 640;
    const H: usize = 480;

    fn shared(model: &str) -> Arc<Shared> {
        let _ = gst::init();
        let cfg = Config { width: W, height: H, fps: 25.0, media_dir: "/nonexistent".into(), model: model.into(), idle_save: true };
        Shared::new(cfg, Arc::new(Broadcaster::new()))
    }
    fn green() -> Vec<u8> {
        let mut r = Row::new(W);
        r.y.fill(450);
        r.u.fill(350);
        r.v.fill(320);
        let mut f = vec![0u8; stride(W) * H];
        f.chunks_exact_mut(stride(W)).for_each(|l| pack(&r, l, W));
        f
    }
    /// Rechnet weiter, bis `done` zutrifft (höchstens 20 s).
    fn run(e: &mut Engine, i: &mut u64, src: &[u8], dst: &mut [u8], mut done: impl FnMut(bool) -> bool) {
        let t = Instant::now();
        loop {
            *i += 1;
            if done(e.frame(*i, src, dst)) {
                return;
            }
            assert!(t.elapsed().as_secs() < 20, "kommt nicht voran");
            std::thread::sleep(Duration::from_millis(5));
        }
    }

    #[test]
    fn bewegung_aus_dem_bild_folgt_markierungen_auf_der_gruenen_wand() {
        let s = shared("/nonexistent");
        s.set("camera.source", &json!("image")).unwrap();
        let mut e = Engine::new(s.clone(), Box::new(|| Some(Duration::ZERO)));
        // Grüne Wand mit helleren und dunkleren Feldern derselben Farbe, um (dx, dy) verschoben.
        let wall = |dx: usize, dy: usize| {
            let (w, h) = (s.cfg.width as usize, s.cfg.height as usize);
            let mut f = green();
            let mut row = Row::new(w);
            for (y, line) in f.chunks_exact_mut(stride(w)).enumerate().take(h) {
                crate::rows::unpack(line, &mut row, w);
                for x in 0..w {
                    let (i, j) = (((x + 1000 - dx) / 23) as u32, ((y + 1000 - dy) / 19) as u32);
                    let cell = (i.wrapping_mul(374_761_393) ^ j.wrapping_mul(668_265_263)).wrapping_mul(1_274_126_177) >> 24;
                    row.y[x] = 350 + cell as u16;
                }
                pack(&row, line, w);
            }
            f
        };
        let mut pose = Pose::default();
        let mut out = green();
        for (i, (dx, dy)) in [(0, 0), (0, 0), (0, 0), (12, 0), (24, 8)].into_iter().enumerate() {
            let src = wall(dx, dy);
            pose = Pose::default();
            e.follow_image(&src, &mut pose);
            e.r.frame(&src, &mut out, &Look::default(), &pose, None);
            assert!(i < 2 || s.status()["imagePoints"].as_u64().unwrap() >= 8, "Bild {i}: {}", s.status()["imagePoints"]);
        }
        assert!((pose.rot.0 - 24.0).abs() < 4.0 && (pose.rot.1 - 8.0).abs() < 4.0 && (pose.zoom - 1.0).abs() < 0.02, "{:?} {}", pose.rot, pose.zoom);
        s.stop();
    }

    #[test]
    fn farbwahl_wandaufnahme_und_sicherung() {
        let s = shared("/nonexistent");
        let mut e = Engine::new(s.clone(), Box::new(|| None));
        let (src, mut dst, mut i) = (green(), vec![0u8; stride(W) * H], 0);
        run(&mut e, &mut i, &src, &mut dst, |ok| ok);
        for job in [Shared::auto_color as fn(&Shared) -> _, |s| s.pick(0.5, 0.5), Shared::capture_plate] {
            let t = std::thread::spawn({
                let s = s.clone();
                move || job(&s)
            });
            run(&mut e, &mut i, &src, &mut dst, |_| t.is_finished());
            assert_eq!(t.join().unwrap(), Ok(()));
            assert!((s.get("key.cb").unwrap().as_f64().unwrap() - 350.0).abs() < 1.0);
        }
        s.save_preset("Abend").unwrap();
        s.set("camera.x", &json!(40)).unwrap();
        let state = s.state();
        let n = shared("/nonexistent");
        n.restore(&state);
        assert_eq!(n.state(), state);
        assert!(n.status()["plate"] == true && n.get("camera.x") == Some(json!(40.0)));
        // Neue Farbe von Hand: die Aufnahme der alten Wand gilt nicht mehr.
        n.set("key.cb", &json!(300)).unwrap();
        assert_eq!(n.status()["plate"], false);
        n.recall_preset("Abend").unwrap();
        assert!(n.status()["plate"] == true && n.get("camera.x") == Some(json!(0.0)));
        assert!(n.set("mode", &json!("person")).is_err(), "ohne Modell nicht wählbar");
        n.stop();
        s.stop();
    }

    #[test]
    fn fehlendes_bild_wird_gemeldet_und_nie_die_wand_gezeigt() {
        let s = shared("/nonexistent");
        s.set("background.image", &json!("fehlt.png")).unwrap();
        s.set("set.image", &json!("")).unwrap();
        let mut e = Engine::new(s.clone(), Box::new(|| None));
        let (src, mut dst, mut i) = (green(), vec![0u8; stride(W) * H], 0);
        run(&mut e, &mut i, &src, &mut dst, |ok| ok && s.status()["notice"][0].as_str().is_some_and(|n| n.contains("fehlt.png")));
        e.frame(i + 1, &src, &mut dst);
        let mut r = Row::new(W);
        crate::rows::unpack(&dst[stride(W) * 100..], &mut r, W);
        assert!(r.y[..W].iter().all(|v| v.abs_diff(64) <= 1), "schwarz statt grün");
        s.stop();
    }

    #[test]
    fn ohne_leser_nur_jedes_fuenfte_bild() {
        let s = shared("/nonexistent");
        let unread = Arc::new(AtomicBool::new(true));
        let u = unread.clone();
        let mut e = Engine::new(s.clone(), Box::new(move || Some(if u.load(Ordering::Relaxed) { Duration::from_secs(60) } else { Duration::ZERO })));
        let (src, mut dst, mut i) = (green(), vec![0u8; stride(W) * H], 0);
        run(&mut e, &mut i, &src, &mut dst, |ok| ok);
        e.unread_since = Instant::now().checked_sub(IDLE_AFTER * 2);
        let n = (0..10).filter(|k| e.frame(1000 + k, &src, &mut dst)).count();
        assert_eq!((n, s.status()["stats"]["idle"].clone()), (2, json!(true)));
        unread.store(false, Ordering::Relaxed);
        std::thread::sleep(Duration::from_millis(120));
        assert_eq!((0..10).filter(|k| e.frame(2000 + k, &src, &mut dst)).count(), 10);
        s.stop();
    }

    #[test]
    fn kontrollbild_wird_ein_jpeg() {
        let _ = gst::init();
        let j = Jpeg::new(320, 240).unwrap();
        for _ in 0..2 {
            let d = j.encode(vec![128u8; 320 * 240 * 3 / 2]).unwrap();
            assert_eq!(d[..2], [0xff, 0xd8]);
        }
    }
}
