//! Prüflauf ohne Plattform: rechnet ein Rohbild (`v210`, von `ffmpeg -pix_fmt yuv422p10le -c:v v210 -f rawvideo`) durch den
//! Node-Kern, schreibt das Ergebnis und misst die Dauer je Bild.
//!
//! `pruefbild BREITE HÖHE EIN.v210 AUS.v210 [name=wert …]` — Namen wie die Parameter des Nodes, dazu `auto=1` (Stanzfarbe suchen),
//! `plate=EIN.v210` (leere Wand),
//! `monitor1=EIN.v210`/`monitor2=…` (Bild für die Monitorfläche), `ansicht=hintergrund` mit `kontrolle=DATEI.yuv` (Kontrollbild I420), `bewegt=1` (Kamera fährt in jedem Bild), `modell=DATEI.tflite`, `bilder=N`, `matte=DATEI.pgm`, `media=ORDNER`, `threads=N`.

use std::sync::Arc;
use std::time::Instant;

use omp_virtual_studio::key::Plate;
use omp_virtual_studio::person::Person;
use omp_virtual_studio::render::{Look, Mode, Renderer, View};
use omp_virtual_studio::scene::Pose;
use omp_virtual_studio::settings::Settings;

fn main() {
    let a: Vec<String> = std::env::args().skip(1).collect();
    let (w, h): (usize, usize) = (a[0].parse().unwrap(), a[1].parse().unwrap());
    let src = std::fs::read(&a[2]).unwrap();
    let opt = |n: &str| a[4..].iter().find_map(|s| s.strip_prefix(&format!("{n}=")).map(str::to_string));
    let mut s = Settings::default();
    for kv in &a[4..] {
        let (k, v) = kv.split_once('=').unwrap();
        let v = v.parse::<f64>().map_or_else(|_| serde_json::json!(v), |n| serde_json::json!(n));
        if s.get(k).is_some() {
            s.set(k, &v).unwrap();
        }
    }
    let mut r = Renderer::new(w, h);
    r.set_threads(a[4..].iter().find_map(|s| s.strip_prefix("threads=")).and_then(|v| v.parse().ok()).unwrap_or(1));
    if opt("auto").is_some() {
        s.set_key_color(Plate::from_cells(&r.cells(&src), s.num("key.range")).unwrap().color);
        println!("Stanzfarbe {} {} {}", s.num("key.y"), s.num("key.cb"), s.num("key.cr"));
    }
    if let Some(p) = opt("plate") {
        s.plate = Some(Arc::new(Plate::from_cells(&r.cells(&std::fs::read(p).unwrap()), s.num("key.range")).unwrap()));
    }
    let media = opt("media").unwrap_or(".".into());
    let t = Instant::now();
    let mut screens = Default::default();
    let mut look = Look::from_settings(&s, &mut |name, alpha, blur| {
        let specs = if alpha { Default::default() } else { s.screens() };
        omp_virtual_studio::image::load_with_screens(std::path::Path::new(&media), name, w, h, s.num("scene.margin") / 100.0, alpha, blur, &specs)
            .map(|(l, found)| {
                if !alpha {
                    screens = found.map(|f| f.map(Arc::new));
                }
                Arc::new(l)
            })
            .map_err(|e| eprintln!("{name}: {e}"))
            .ok()
    });
    look.screens = screens;
    for (i, screen) in look.screens.iter().enumerate() {
        if let Some(screen) = screen {
            println!("Fläche {}: {:?}", i + 1, screen.quad);
            r.pictures[i] = opt(&format!("monitor{}", i + 1))
                .and_then(|f| omp_virtual_studio::screen::Picture::from_v210(&std::fs::read(f).unwrap(), w, h, screen.want_width))
                .map(Arc::new);
        }
    }
    println!("Ebenen geladen in {:.0} ms", t.elapsed().as_secs_f64() * 1e3);
    let mut person = opt("modell").map(|m| Person::load(m.as_ref()).unwrap());
    let mut dst = vec![0u8; src.len()];
    let n: usize = opt("bilder").and_then(|v| v.parse().ok()).unwrap_or(100);
    let half = w as f32 * s.num("scene.margin") / 200.0;
    let mut pose = Pose { shift: (-s.num("camera.x") / 100.0 * half, 0.0), zoom: s.num("camera.zoom") / 100.0, ..Default::default() };
    let mut ms = Vec::with_capacity(n);
    for i in 0..n {
        if opt("bewegt").is_some() {
            pose.shift.0 += if i % 2 == 0 { 3.3 } else { -3.1 };
        }
        let t = Instant::now();
        r.frame(&src, &mut dst, &look, &pose, person.as_mut());
        ms.push(t.elapsed().as_secs_f64() * 1e3);
    }
    if let Some(p) = &person {
        println!("Erkennung (Netz + Filter): {:.2} ms", p.infer_ms);
    }
    let first = ms[0];
    ms.sort_by(f64::total_cmp);
    println!("{w}x{h} {:?}: Mittel {:.2} ms, kleinstes {:.2} ms, Median {:.2} ms Dauer, 95 % {:.2} ms, erstes Bild {first:.2} ms → {:.0} % der Bildzeit bei 25, {:.0} % bei 50 Bildern/s", look.mode, ms.iter().sum::<f64>() / n as f64, ms[0], ms[n / 2], ms[n * 95 / 100], ms[n / 2] * 2.5, ms[n / 2] * 5.0);
    std::fs::write(&a[3], &dst).unwrap();
    if let Some(f) = opt("kontrolle") {
        let (pw, ph, p) = r.preview_backdrop(&look);
        println!("Kontrollbild {pw}x{ph}");
        std::fs::write(f, p).unwrap();
    }
    if let (Some(m), true) = (opt("matte"), look.mode != Mode::Bypass) {
        let (pw, ph, p) = r.preview(&src, View::Matte);
        let mut o = format!("P5 {pw} {ph} 255\n").into_bytes();
        o.extend(&p[..pw * ph]);
        std::fs::write(m, o).unwrap();
    }
}
