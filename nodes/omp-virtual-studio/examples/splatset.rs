//! Rechnet aus einer Splat-Datei (`.ply`) ein Set für den Node (Kap. 198.1): Hintergrund, Vordergrund und Werte.
//! Braucht `ffmpeg` zum Schreiben der PNG-Bilder.
//!
//! `splatset SZENE.ply out=data/media/studio name=büro [size=1280x720] [eye=x,y,z] [target=x,y,z] [up=0,-1,0]
//!  [fov=60] [person=x,y,z | split=ABSTAND] [margin=20]`
//!
//! Ohne `eye`/`target` steht die Kamera vor der Mitte der Szene; die Werte werden ausgegeben. `person`: Standort der
//! Füße; was näher an der Kamera und über dem Boden ist, kommt in den Vordergrund (`split` trennt nur nach Abstand).

use std::io::{BufReader, Write};
use std::path::Path;
use std::process::{Command, Stdio};

use omp_virtual_studio::splat::{Camera, Cloud, Picture, Rendered, Split, view};

fn png(p: &Picture, path: &Path) -> Result<(), String> {
    let mut c = Command::new("ffmpeg")
        .args(["-loglevel", "error", "-y", "-f", "rawvideo", "-pix_fmt", "rgba", "-s", &format!("{}x{}", p.w, p.h), "-i", "-", "-frames:v", "1"])
        .arg(path)
        .stdin(Stdio::piped())
        .spawn()
        .map_err(|e| format!("ffmpeg: {e}"))?;
    c.stdin.take().expect("Eingabe").write_all(&p.rgba).map_err(|e| e.to_string())?;
    if c.wait().map_err(|e| e.to_string())?.success() { Ok(()) } else { Err(format!("ffmpeg konnte {} nicht schreiben", path.display())) }
}

fn run() -> Result<(), String> {
    let a: Vec<String> = std::env::args().skip(1).collect();
    let file = a.first().ok_or("Aufruf: splatset SZENE.ply out=ORDNER name=NAME […]")?;
    let opt = |n: &str| a.iter().find_map(|s| s.strip_prefix(&format!("{n}=")));
    let num = |n: &str, d: f32| opt(n).map_or(Ok(d), |v| v.parse().map_err(|_| format!("{n}: Zahl erwartet")));
    let vec3 = |n: &str, d: [f32; 3]| {
        opt(n).map_or(Ok(d), |v| {
            let v: Vec<f32> = v.split(',').filter_map(|x| x.parse().ok()).collect();
            <[f32; 3]>::try_from(v).map_err(|_| format!("{n}: drei Zahlen mit Komma erwartet"))
        })
    };
    let (w, h) = opt("size").unwrap_or("1280x720").split_once('x').and_then(|(w, h)| Some((w.parse().ok()?, h.parse().ok()?))).ok_or("size: BREITExHÖHE")?;
    let out = Path::new(opt("out").ok_or("out=ORDNER fehlt")?);
    let name = opt("name").filter(|n| !n.is_empty() && !n.contains(['/', '\\']) && !n.starts_with('.')).ok_or("name=NAME fehlt")?;

    let cloud = Cloud::read_ply(BufReader::new(std::fs::File::open(file).map_err(|e| format!("{file}: {e}"))?))?;
    let (mid, radius) = cloud.extent();
    let cam = Camera {
        eye: vec3("eye", [mid[0], mid[1], mid[2] - radius])?,
        target: vec3("target", mid)?,
        up: vec3("up", [0.0, -1.0, 0.0])?,
        fov: num("fov", 60.0)?,
        near: 0.0,
        far: f32::MAX,
    };
    let split = match opt("person") {
        Some(_) => {
            let p = vec3("person", mid)?;
            let (basis, _) = view(&cam, 2)?;
            let rel: [f32; 3] = std::array::from_fn(|i| p[i] - cam.eye[i]);
            let depth: f32 = (0..3).map(|i| basis[2][i] * rel[i]).sum();
            Split { depth, floor: Some((p, 0.03 * depth)) }
        }
        None => Split { depth: num("split", 0.0)?, floor: None },
    };
    println!("{} Punkte, Mitte {mid:?}, Halbmesser {radius:.2}; Kamera {:?} → {:?}", cloud.splats.len(), cam.eye, cam.target);
    let margin = num("margin", 20.0)?.clamp(0.0, 50.0);
    let threads = std::thread::available_parallelism().map_or(1, |n| n.get() / 2).max(1);
    let t = std::time::Instant::now();
    let Rendered { back, holes, front, .. } = cloud.render(&cam, w, h, margin / 100.0, split, threads)?;
    println!("gerechnet in {:.2} s; ohne Bild: {:.1} %", t.elapsed().as_secs_f32(), holes * 100.0);

    std::fs::create_dir_all(out).map_err(|e| e.to_string())?;
    // Der Node nennt Bilder relativ zum Medienordner; im Unterordner „studio“ heißen sie dort „studio/…“.
    let prefix = if out.file_name().is_some_and(|n| n == "studio") { "studio/" } else { "" };
    let mut info = serde_json::json!({"scene.margin": margin, "front.depth": 0, "background.image": format!("{prefix}{name}-hintergrund.png"), "front.image": ""});
    png(&back, &out.join(format!("{name}-hintergrund.png")))?;
    if let Some(front) = front {
        png(&front, &out.join(format!("{name}-vordergrund.png")))?;
        info["front.image"] = format!("{prefix}{name}-vordergrund.png").into();
    }
    std::fs::write(out.join(format!("{name}.json")), format!("{info:#}")).map_err(|e| e.to_string())?;
    Ok(())
}

fn main() {
    if let Err(e) = run() {
        eprintln!("splatset: {e}");
        std::process::exit(1);
    }
}
