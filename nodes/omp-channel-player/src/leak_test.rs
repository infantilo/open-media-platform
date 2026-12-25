//! Speicher über viele Ladevorgänge (Kap. 127): ein Sendekanal lädt tausende Beiträge ohne Neustart.
//! `OMP_LEAK_FILE=/pfad/datei.mxf cargo test --release -p omp-channel-player leak -- --ignored --nocapture`

use std::sync::{Arc, Mutex};

use gstreamer as gst;
use gstreamer::prelude::*;

use crate::{audio, pipeline, tc};

/// Jede gebaute Pipeline; lebt sie nach dem Abbau weiter, hält sie ein Referenzkreis.
pub static BUILT: Mutex<Vec<gst::glib::WeakRef<gst::Pipeline>>> = Mutex::new(Vec::new());

unsafe extern "C" {
    fn malloc_trim(pad: usize) -> i32;
}

fn rss_mb() -> u64 {
    let s = std::fs::read_to_string("/proc/self/status").unwrap();
    s.lines().find(|l| l.starts_with("VmRSS")).and_then(|l| l.split_whitespace().nth(1)).and_then(|v| v.parse::<u64>().ok()).unwrap() / 1024
}

fn count(dir: &str) -> usize {
    std::fs::read_dir(dir).unwrap().count()
}

#[test]
#[ignore = "echte Pipeline, braucht libmxl und eine Datei (OMP_LEAK_FILE)"]
fn leak_over_many_loads() {
    let file = std::env::var("OMP_LEAK_FILE").expect("OMP_LEAK_FILE");
    let rounds: usize = std::env::var("OMP_LEAK_ROUNDS").ok().and_then(|v| v.parse().ok()).unwrap_or(12);
    let domain = format!("/dev/shm/omp-leaktest-{}", std::process::id());
    std::fs::create_dir_all(&domain).unwrap();
    let config = pipeline::Config {
        preview: Some(Arc::new(omp_mediaio::preview::Broadcaster::new())),
        domain: domain.clone(),
        video_flow_id: omp_node_sdk::idgen::new_v4(),
        audio: Arc::new(audio::AudioCtx::new(audio::load_settings("http://127.0.0.1:1", None, ""), omp_node_sdk::idgen::new_v4)),
        label: "leak".into(),
        audio_only: false,
        width: 640,
        height: 360,
        tc_frame: Arc::new(tc::TcSource::new()),
    };
    let (tx, _rx) = tokio::sync::mpsc::unbounded_channel();
    let (ready_tx, ready_rx) = tokio::sync::oneshot::channel();
    std::thread::spawn(move || pipeline::run(config, tx, ready_tx));
    let handle = ready_rx.blocking_recv().unwrap().unwrap();
    let load = |source: pipeline::ItemSource, hold: bool| {
        handle.load(pipeline::Item { source, timing: pipeline::Timing { hold, ..Default::default() }, ..pipeline::empty_item() });
        if hold {
            handle.play_at(0);
        }
        std::thread::sleep(std::time::Duration::from_millis(1200));
    };
    let mut stats = Vec::new();
    for i in 0..=rounds {
        load(pipeline::ItemSource::File { path: file.clone() }, i % 2 == 0);
        if i % 3 == 0 {
            let alive = BUILT.lock().unwrap().iter().filter(|w| w.upgrade().is_some()).count();
            stats.push((rss_mb(), count("/proc/self/task"), count("/proc/self/fd"), alive));
            println!("nach {i:3} Ladungen: {:?} (MB, Threads, Deskriptoren, lebende Pipelines)", stats.last().unwrap());
        }
    }
    load(pipeline::ItemSource::TestPattern { pattern: "black".into(), tone_freq: 0.0 }, false);
    let before = rss_mb();
    unsafe { malloc_trim(0) };
    println!("leeres Bild: {before} MB, nach malloc_trim {} MB", rss_mb());
    let _ = std::fs::remove_dir_all(&domain);
    let (first, last) = (stats[1], *stats.last().unwrap());
    assert!(last.3 <= 2, "Pipelines bleiben am Leben: {last:?}");
    assert!(last.1 <= first.1 + 3 && last.2 <= first.2 + 6, "Threads oder Deskriptoren bleiben: {first:?} → {last:?}");
    assert!(last.0 <= first.0 + 60, "Speicher wächst: {first:?} → {last:?}");
}
