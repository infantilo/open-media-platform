//! Editor für 3D-Sets (Kap. 198.2/198.3): Splat-Datei (`.ply`) oder glTF-Set (`.glb`) ansehen, Boden und Standort anklicken, als Bildebenen speichern. Gerechnet
//! wird in einem eigenen Thread mit niedriger Priorität; das Programmbild hat Vorrang.

use std::io::BufReader;
use std::path::{Component, Path, PathBuf};
use std::sync::mpsc::{Receiver, Sender, TryRecvError, channel};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use gstreamer as gst;
use gstreamer::prelude::*;
use gstreamer_app::{AppSink, AppSrc};
use serde_json::{Value, json};

use crate::engine::Shared;
use crate::mesh::Mesh;
use crate::splat::{Camera, Cloud, Picture, Rendered, Split, view};

/// Vorschau im Bedienfeld.
const PREVIEW: (usize, usize) = (640, 360);
const MAX_PLY: u64 = 2 << 30;
const MAX_GLB: u64 = 1 << 30;
const MAX_REQUEST: usize = 4096;
/// So lange ohne Auftrag bleibt eine geladene Szene im Speicher.
const KEEP: Duration = Duration::from_secs(600);

/// Die geladene 3D-Quelle.
enum Model {
    Splats(Cloud),
    Mesh(Mesh),
}

impl Model {
    fn render(&self, cam: &Camera, width: usize, height: usize, margin: f32, split: Split, threads: usize) -> Result<Rendered, String> {
        match self {
            Model::Splats(c) => c.render(cam, width, height, margin, split, threads),
            Model::Mesh(m) => m.render(cam, width, height, margin, split, threads),
        }
    }
}

pub struct Editor {
    tx: Sender<Value>,
    state: Arc<Mutex<State>>,
    media: PathBuf,
}

#[derive(Default)]
struct State {
    /// Letzte erledigte Auftragsnummer.
    seq: u64,
    busy: bool,
    error: String,
    info: Value,
    pick: Value,
    recipe: Value,
    saved: String,
    preview: Arc<Vec<u8>>,
}

impl Editor {
    pub fn start(shared: Arc<Shared>) -> Editor {
        let (tx, rx) = channel();
        let state: Arc<Mutex<State>> = Default::default();
        let media = shared.cfg.media_dir.clone();
        let (s, m) = (state.clone(), media.clone());
        std::thread::Builder::new().name("set3d".into()).spawn(move || Worker { shared, state: s, media: m, model: None, last: None }.run(rx)).expect("Thread");
        Editor { tx, state, media }
    }

    /// Nimmt einen Auftrag (JSON) an; das Ergebnis steht später in [`Editor::status`] unter derselben Nummer.
    pub fn request(&self, text: &str) -> Result<(), String> {
        if text.len() > MAX_REQUEST {
            return Err("Auftrag zu groß".into());
        }
        let v: Value = serde_json::from_str(text).map_err(|e| format!("Auftrag unlesbar: {e}"))?;
        if !v["seq"].is_u64() || !v["action"].is_string() {
            return Err("seq und action erwartet".into());
        }
        self.state.lock().expect("lock poisoned").busy = true;
        self.tx.send(v).map_err(|_| "Editor beendet".into())
    }

    pub fn status(&self) -> Value {
        let (mut files, mut sets) = (Vec::new(), Vec::new());
        walk(&self.media, &self.media, 0, &mut files, &mut sets);
        files.sort();
        sets.sort();
        let s = self.state.lock().expect("lock poisoned");
        json!({"seq": s.seq, "busy": s.busy, "error": s.error, "info": s.info, "pick": s.pick, "recipe": s.recipe, "saved": s.saved, "files": files, "sets": sets})
    }

    pub fn preview(&self) -> Arc<Vec<u8>> {
        self.state.lock().expect("lock poisoned").preview.clone()
    }
}

/// Splat-Dateien und gespeicherte Sets im Medienordner (bis drei Ebenen, höchstens 200 je Art).
fn walk(root: &Path, dir: &Path, depth: usize, ply: &mut Vec<String>, sets: &mut Vec<String>) {
    let Ok(entries) = std::fs::read_dir(dir) else { return };
    for e in entries.flatten() {
        let (p, Ok(t)) = (e.path(), e.file_type()) else { continue };
        let name = e.file_name().to_string_lossy().into_owned();
        if name.starts_with('.') {
            continue;
        }
        if t.is_dir() && depth < 3 {
            walk(root, &p, depth + 1, ply, sets);
        } else if let Ok(rel) = p.strip_prefix(root) {
            let rel = rel.to_string_lossy().into_owned();
            let lower = name.to_ascii_lowercase();
            let list = if lower.ends_with(".ply") || lower.ends_with(".glb") { &mut *ply } else if name.ends_with(".set3d.json") { &mut *sets } else { continue };
            if list.len() < 200 {
                list.push(rel);
            }
        }
    }
}

/// Nur vorhandene Dateien innerhalb des Medienordners.
fn resolve(media: &Path, name: &str, suffix: &str) -> Result<PathBuf, String> {
    let rel = Path::new(name);
    if !name.to_ascii_lowercase().ends_with(suffix) || rel.components().any(|c| !matches!(c, Component::Normal(_))) {
        return Err(format!("„{name}“ ist kein zulässiger Dateiname"));
    }
    match (media.canonicalize(), media.join(rel).canonicalize()) {
        (Ok(root), Ok(p)) if p.starts_with(&root) => Ok(p),
        _ => Err(format!("„{name}“ fehlt im Medienordner")),
    }
}

/// Name eines Sets: Buchstaben, Ziffern, Leerzeichen, `-` und `_`.
fn set_name(v: &Value) -> Result<&str, String> {
    v.as_str()
        .map(str::trim)
        .filter(|n| !n.is_empty() && n.chars().count() <= 60 && n.chars().all(|c| c.is_alphanumeric() || " -_".contains(c)))
        .ok_or_else(|| "Name: Buchstaben, Ziffern, Leerzeichen, - und _ (höchstens 60 Zeichen)".into())
}

fn vec3(v: &Value) -> Option<[f32; 3]> {
    let a = v.as_array().filter(|a| a.len() == 3)?;
    let mut out = [0.0; 3];
    for (o, v) in out.iter_mut().zip(a) {
        *o = v.as_f64().filter(|x| x.is_finite() && x.abs() < 1e7)? as f32;
    }
    Some(out)
}

fn camera(v: &Value) -> Result<Camera, String> {
    let get = |n: &str| vec3(&v[n]).ok_or_else(|| format!("camera.{n}: drei Zahlen erwartet"));
    let num = |n: &str, d: f64| v[n].as_f64().filter(|x| x.is_finite()).unwrap_or(d) as f32;
    Ok(Camera { eye: get("eye")?, target: get("target")?, up: get("up")?, fov: num("fov", 60.0), near: num("near", 0.0), far: num("far", 1e9) })
}

/// Vordergrundtrennung zum Standort der Person; ohne Standort liegt alles dahinter. Zweiter Wert: Bodenlinie des Nodes in %.
fn split(cam: &Camera, person: &Value) -> Result<(Split, Option<f64>), String> {
    let Some(p) = vec3(person) else { return Ok((Split::default(), None)) };
    let (basis, focal) = view(cam, 1600)?;
    let rel: [f32; 3] = std::array::from_fn(|i| p[i] - cam.eye[i]);
    let [_, down, depth] = basis.map(|b| (0..3).map(|i| b[i] * rel[i]).sum::<f32>());
    if depth <= 0.0 {
        return Ok((Split::default(), None));
    }
    let floor = (0.5 + down / depth * focal / 900.0) as f64 * 100.0;
    Ok((Split { depth, floor: Some((p, 0.03 * depth)) }, Some(floor.clamp(10.0, 100.0).round())))
}

struct Worker {
    shared: Arc<Shared>,
    state: Arc<Mutex<State>>,
    media: PathBuf,
    model: Option<(String, Model)>,
    /// Kamera und Tiefenwerte der letzten Vorschau, für das Anklicken.
    last: Option<(Camera, Vec<f32>)>,
}

impl Worker {
    fn run(mut self, rx: Receiver<Value>) {
        // Nur dieser Thread und die von ihm gestarteten Rechen-Threads treten zurück.
        // SAFETY: setzt allein die Priorität des eigenen Threads.
        unsafe { libc::setpriority(libc::PRIO_PROCESS, 0, 10) };
        let mut next = None;
        loop {
            let mut job: Value = match next.take() {
                Some(j) => j,
                None => match rx.recv_timeout(KEEP) {
                    Ok(j) => j,
                    Err(std::sync::mpsc::RecvTimeoutError::Timeout) => {
                        (self.model, self.last) = (None, None);
                        continue;
                    }
                    Err(_) => return,
                },
            };
            // Beim Ziehen zählt nur die jüngste Ansicht.
            while job["action"] == "view" {
                match rx.try_recv() {
                    Ok(j) if j["action"] == "view" => job = j,
                    Ok(j) => {
                        next = Some(j);
                        break;
                    }
                    Err(TryRecvError::Empty | TryRecvError::Disconnected) => break,
                }
            }
            // Ein Fehler beim Rechnen darf den Editor nicht dauerhaft beenden.
            let result = std::panic::catch_unwind(std::panic::AssertUnwindSafe(|| self.handle(&job))).unwrap_or_else(|_| Err("Rechenfehler".into()));
            let mut s = self.state.lock().expect("lock poisoned");
            s.seq = job["seq"].as_u64().unwrap_or(0);
            s.busy = next.is_some();
            s.error = result.err().unwrap_or_default();
        }
    }

    fn handle(&mut self, job: &Value) -> Result<(), String> {
        match job["action"].as_str().unwrap_or_default() {
            "open" => self.open(job["file"].as_str().unwrap_or_default()),
            "load" => {
                let path = resolve(&self.media, job["name"].as_str().unwrap_or_default(), ".set3d.json")?;
                let text = std::fs::read(path).map_err(|e| e.to_string())?;
                let recipe: Value = serde_json::from_slice(text.get(..MAX_REQUEST).unwrap_or(&text)).map_err(|e| format!("Set unlesbar: {e}"))?;
                self.open(recipe["file"].as_str().unwrap_or_default())?;
                self.state.lock().expect("lock poisoned").recipe = recipe;
                Ok(())
            }
            "view" => self.view(job),
            "pick" => self.pick(job),
            "save" => self.save(job),
            "close" => {
                (self.model, self.last) = (None, None);
                Ok(())
            }
            other => Err(format!("unbekannter Auftrag „{other}“")),
        }
    }

    fn open(&mut self, file: &str) -> Result<(), String> {
        let mesh = file.to_ascii_lowercase().ends_with(".glb");
        let path = resolve(&self.media, file, if mesh { ".glb" } else { ".ply" })?;
        let (limit, size) = (if mesh { MAX_GLB } else { MAX_PLY }, std::fs::metadata(&path).map_err(|e| e.to_string())?.len());
        if size > limit {
            return Err(format!("Datei ist größer als {} GiB", limit >> 30));
        }
        (self.model, self.last) = (None, None);
        let t = Instant::now();
        // „up“ und die vorgeschlagene Kamera hängen vom Dateiformat ab: glTF hat y oben, Aufnahmen y unten.
        let (model, count, (center, radius), up, camera) = if mesh {
            let m = Mesh::read_glb(&std::fs::read(path).map_err(|e| e.to_string())?)?;
            let camera = m.camera.map(|(eye, target, up, fov)| json!({"eye": eye, "target": target, "up": up, "fov": fov}));
            let (count, extent) = (m.len(), m.extent());
            (Model::Mesh(m), count, extent, [0.0, 1.0, 0.0], camera)
        } else {
            let c = Cloud::read_ply(BufReader::with_capacity(1 << 20, std::fs::File::open(path).map_err(|e| e.to_string())?))?;
            let (count, extent) = (c.splats.len(), c.extent());
            (Model::Splats(c), count, extent, [0.0, -1.0, 0.0], None)
        };
        let mut s = self.state.lock().expect("lock poisoned");
        s.info = json!({"file": file, "points": count, "mesh": mesh, "center": center, "radius": radius, "up": up, "camera": camera, "loadMs": t.elapsed().as_millis() as u64});
        (s.recipe, s.pick, s.saved) = (Value::Null, Value::Null, String::new());
        drop(s);
        self.model = Some((file.to_string(), model));
        Ok(())
    }

    /// Lädt bei Bedarf neu (die Szene kann nach längerer Pause verworfen sein).
    fn model(&mut self, job: &Value) -> Result<&Model, String> {
        let file = job["file"].as_str().unwrap_or_default();
        if self.model.as_ref().is_none_or(|c| c.0 != file) {
            let info = self.state.lock().expect("lock poisoned").recipe.clone();
            self.open(file)?;
            self.state.lock().expect("lock poisoned").recipe = info;
        }
        Ok(&self.model.as_ref().expect("geladen").1)
    }

    fn threads() -> usize {
        std::thread::available_parallelism().map_or(1, |n| n.get() / 2).max(1)
    }

    fn view(&mut self, job: &Value) -> Result<(), String> {
        let cam = camera(&job["camera"])?;
        let (split, _) = split(&cam, &job["person"])?;
        let only_front = job["frontOnly"] == true;
        let t = Instant::now();
        let mut r = self.model(job)?.render(&cam, PREVIEW.0, PREVIEW.1, 0.0, split, Self::threads())?;
        let ms = t.elapsed().as_millis() as u64;
        // Vorschau: Vordergrund über dem Hintergrund; allein gezeigt auf Grau, damit man sieht, was vor die Person kommt.
        if only_front {
            r.back.rgba.chunks_exact_mut(4).for_each(|p| p[..3].fill(70));
        }
        if let Some(f) = &r.front {
            for (b, f) in r.back.rgba.chunks_exact_mut(4).zip(f.rgba.chunks_exact(4)) {
                let a = f[3] as u32;
                (0..3).for_each(|c| b[c] = ((f[c] as u32 * a + b[c] as u32 * (255 - a)) / 255) as u8);
            }
        }
        let jpeg = encode(&r.back, "jpegenc")?;
        self.last = Some((cam, r.depth));
        let mut s = self.state.lock().expect("lock poisoned");
        s.preview = Arc::new(jpeg);
        s.info["renderMs"] = json!(ms);
        s.info["holes"] = json!((r.holes * 100.0).round());
        s.info["front"] = json!(r.front.is_some());
        Ok(())
    }

    /// Punkt im Raum unter einem Klick in die Vorschau (`x`, `y` als Anteil 0…1).
    fn pick(&mut self, job: &Value) -> Result<(), String> {
        let part = |n: &str| job[n].as_f64().filter(|v| (0.0..=1.0).contains(v)).ok_or_else(|| format!("{n}: Anteil 0 bis 1 erwartet"));
        let (x, y) = (part("x")?, part("y")?);
        let (cam, depth) = self.last.as_ref().ok_or("zuerst eine Ansicht rechnen")?;
        let (w, h) = PREVIEW;
        let (px, py) = (((x * w as f64) as usize).min(w - 1), ((y * h as f64) as usize).min(h - 1));
        // Kleine Lücken überbrücken: der mittlere Abstand der Umgebung.
        let mut near: Vec<f32> = (py.saturating_sub(3)..(py + 4).min(h))
            .flat_map(|y| (px.saturating_sub(3)..(px + 4).min(w)).map(move |x| depth[y * w + x]))
            .filter(|z| *z > 0.0)
            .collect();
        if near.is_empty() {
            return Err("An dieser Stelle ist nichts — einen Punkt auf einer Fläche wählen".into());
        }
        near.sort_by(f32::total_cmp);
        let z = near[near.len() / 2];
        let (basis, focal) = view(cam, w)?;
        let u = (x as f32 - 0.5) * w as f32 / focal * z;
        let v = (y as f32 - 0.5) * h as f32 / focal * z;
        let point: [f32; 3] = std::array::from_fn(|i| cam.eye[i] + basis[0][i] * u + basis[1][i] * v + basis[2][i] * z);
        self.state.lock().expect("lock poisoned").pick = json!({"seq": job["seq"], "point": point});
        Ok(())
    }

    /// Rechnet das Set im Format des Nodes, legt es unter `studio/` ab und stellt es ein.
    fn save(&mut self, job: &Value) -> Result<(), String> {
        let name = set_name(&job["name"])?.to_string();
        let cam = camera(&job["camera"])?;
        let (split, floor) = split(&cam, &job["person"])?;
        let margin = self.shared.get("scene.margin").and_then(|v| v.as_f64()).unwrap_or(20.0);
        let (w, h) = (self.shared.cfg.width, self.shared.cfg.height);
        let r = self.model(job)?.render(&cam, w, h, margin as f32 / 100.0, split, Self::threads())?;
        let dir = self.media.join("studio");
        let write = |file: &str, bytes: &[u8]| -> Result<(), String> {
            let tmp = dir.join(format!(".{file}.part"));
            std::fs::create_dir_all(&dir)
                .and_then(|()| std::fs::write(&tmp, bytes))
                .and_then(|()| std::fs::rename(&tmp, dir.join(file)))
                .map_err(|e| format!("Speichern in {}: {e}", dir.display()))
        };
        let (back, front) = (format!("{name}-hintergrund.png"), format!("{name}-vordergrund.png"));
        write(&back, &encode(&r.back, "pngenc")?)?;
        if let Some(f) = &r.front {
            write(&front, &encode(f, "pngenc")?)?;
        }
        let recipe = json!({"file": job["file"], "camera": job["camera"], "person": job["person"], "floor": job["floor"], "name": name});
        write(&format!("{name}.set3d.json"), format!("{recipe:#}").as_bytes())?;
        // Kulisse leer; der Vordergrund steht am Ort der Person und bewegt sich deshalb nicht gegen sie.
        let mut set = vec![
            ("background.image", json!(format!("studio/{back}"))),
            ("set.image", json!("")),
            ("front.image", json!(if r.front.is_some() { format!("studio/{front}") } else { String::new() })),
            ("front.depth", json!(0.0)),
            ("camera.x", json!(0.0)),
            ("camera.y", json!(0.0)),
        ];
        set.extend(floor.map(|f| ("background.floor", json!(f))));
        for (n, v) in set {
            self.shared.set(n, &v)?;
        }
        let mut s = self.state.lock().expect("lock poisoned");
        (s.saved, s.recipe) = (name, recipe);
        Ok(())
    }
}

/// Kodiert ein RGBA-Bild mit `jpegenc` oder `pngenc`.
fn encode(p: &Picture, encoder: &str) -> Result<Vec<u8>, String> {
    let fail = |e: &dyn std::fmt::Display| format!("Bild kodieren: {e}");
    let pipe = gst::parse::launch(&format!("appsrc name=src ! videoconvert ! {encoder} ! appsink name=sink sync=false"))
        .map_err(|e| fail(&e))?
        .downcast::<gst::Pipeline>()
        .map_err(|_| "Bild kodieren: keine Pipeline".to_string())?;
    let src = pipe.by_name("src").and_then(|e| e.downcast::<AppSrc>().ok()).ok_or("appsrc fehlt")?;
    let sink = pipe.by_name("sink").and_then(|e| e.downcast::<AppSink>().ok()).ok_or("appsink fehlt")?;
    let caps = gst::Caps::builder("video/x-raw").field("format", "RGBA").field("width", p.w as i32).field("height", p.h as i32).field("framerate", gst::Fraction::new(0, 1));
    src.set_caps(Some(&caps.build()));
    let run = || {
        pipe.set_state(gst::State::Playing).map_err(|e| fail(&e))?;
        src.push_buffer(gst::Buffer::from_slice(p.rgba.clone())).map_err(|e| fail(&e))?;
        src.end_of_stream().map_err(|e| fail(&e))?;
        let sample = sink.try_pull_sample(gst::ClockTime::from_seconds(20)).ok_or("Bild kodieren: keine Ausgabe")?;
        let map = sample.buffer().ok_or("Bild kodieren: leer")?.map_readable().map_err(|e| fail(&e))?;
        Ok(map.to_vec())
    };
    let out = run();
    let _ = pipe.set_state(gst::State::Null);
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn names_paths_and_split() {
        assert!(set_name(&json!("Büro 2")).is_ok());
        for bad in ["", "../x", "a/b", "a.b"] {
            assert!(set_name(&json!(bad)).is_err(), "{bad}");
        }
        assert!(resolve(Path::new("/tmp"), "../etc/x.ply", ".ply").is_err());
        assert!(resolve(Path::new("/tmp"), "/etc/x.ply", ".ply").is_err());
        let cam = camera(&json!({"eye": [0, 0, 0], "target": [0, 0, 1], "up": [0, -1, 0], "fov": 90})).unwrap();
        // 16:9 bei 90°: Brennweite = halbe Breite; ein Fußpunkt 1 unter der Achse in Abstand 4 liegt bei 0,5 + 0,25·8/9.
        let (s, floor) = split(&cam, &json!([0, 1, 4])).unwrap();
        assert_eq!((s.depth, floor), (4.0, Some(72.0)));
        assert_eq!(split(&cam, &Value::Null).unwrap().0.depth, 0.0);
    }

    #[test]
    fn encodes_pictures() {
        gst::init().unwrap();
        let p = Picture { w: 8, h: 6, rgba: vec![128; 8 * 6 * 4] };
        assert!(encode(&p, "pngenc").unwrap().starts_with(b"\x89PNG"));
        assert!(encode(&p, "jpegenc").unwrap().starts_with(&[0xff, 0xd8]));
    }
}
