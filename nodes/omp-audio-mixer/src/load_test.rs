//! Lastmessung der echten Tonmischer-Pipeline (nur auf Zuruf): CPU je Betriebsfall und Thread-Gruppe, dazu die Kontrolle des
//! Programmtons Sample für Sample. Quellen und Kontrolle laufen in einem eigenen Prozess (diese Testdatei startet sich selbst
//! mit `OMP_LOAD_ROLE=peer`), damit `/proc/self` nur den Mischer zählt. Eigene MXL-Domäne unter /dev/shm.
//!   source deploy/dev/mxl.env && nice cargo test --release -p omp-audio-mixer load_cases -- --ignored --nocapture
//! `OMP_LOAD_CHANNELS=16`, `OMP_LOAD_CASES=flat,proc,aux`, `OMP_LOAD_SECS=6`.
//!
//! Alle Quellen liefern denselben Sinus: am Programmausgang muss wieder ein reiner Sinus stehen. Jede Abweichung von der
//! Schwingungsgleichung `x[n] = 2·cos(ω)·x[n−1] − x[n−2]` ist ein Knackser (Lücke, Sprung, Doppelblock).

use std::collections::BTreeMap;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::time::{Duration, Instant};

use gst::prelude::*;
use gstreamer as gst;
use omp_mediaio::Output;
use omp_mediaio::mxl::{MxlAudioInput, MxlAudioOutput, MxlContext};

use crate::{dsp, pipeline};

const FREQ: f64 = 997.0;

fn env(name: &str, default: &str) -> String {
    std::env::var(name).unwrap_or_else(|_| default.into())
}

fn make(name: &str) -> gst::Element {
    gst::ElementFactory::make(name).build().unwrap()
}

/// Gegenstelle: schreibt alle Quellen und schreibt je 100 ms Programmton eine Zeile `Samples Knackser Spitze` ins Protokoll.
#[test]
#[ignore = "Hilfsprozess von load_cases"]
fn load_peer() {
    if env("OMP_LOAD_ROLE", "") != "peer" {
        return;
    }
    gst::init().unwrap();
    let ctx = Arc::new(MxlContext::new(&env("OMP_LOAD_DOMAIN", "")).unwrap());
    let flows = env("OMP_LOAD_FLOWS", "");
    let flows: Vec<&str> = flows.split(',').collect();
    let (out_flow, sources) = flows.split_last().unwrap();
    // Gegenprobe ohne Mischer: `OMP_LOAD_DIRECT=1` prüft die erste Quelle selbst.
    let out_flow = if env("OMP_LOAD_DIRECT", "") == "1" { &flows[0] } else { out_flow };
    let p = gst::Pipeline::new();
    let src = gst::ElementFactory::make("audiotestsrc")
        .property("is-live", true)
        .property("samplesperbuffer", 480i32)
        .property("freq", FREQ)
        .property("volume", 0.5 / sources.len() as f64)
        .build()
        .unwrap();
    let caps = gst::ElementFactory::make("capsfilter").property("caps", pipeline::bus_caps(2)).build().unwrap();
    let tee = make("tee");
    p.add_many([&src, &caps, &tee]).unwrap();
    gst::Element::link_many([&src, &caps, &tee]).unwrap();
    let outputs: Vec<MxlAudioOutput> = sources
        .iter()
        .map(|f| {
            let q = make("queue");
            p.add(&q).unwrap();
            tee.link(&q).unwrap();
            let o = MxlAudioOutput::new(&p, &q, ctx.clone(), f, "load", 48000, 2).unwrap();
            o.set_active(true);
            o
        })
        .collect();
    p.set_state(gst::State::Playing).unwrap();

    let stop = env("OMP_LOAD_STOP", "");
    let parent = std::os::unix::process::parent_id();
    let ended = || std::path::Path::new(&stop).exists() || std::os::unix::process::parent_id() != parent;
    let q = gst::Pipeline::new();
    let input = loop {
        // Die Kontrolle selbst darf nicht nachregeln (ein verworfener Block sähe wie ein Knackser aus).
        let tolerance = omp_mediaio::timebase::Tolerance { min_latency_ns: 0, slack_ns: 900_000_000 };
        match MxlAudioInput::new_unsynced_tolerant(&q, ctx.clone(), out_flow, tolerance) {
            Ok(i) => break i,
            Err(_) if ended() => return,
            Err(_) => std::thread::sleep(Duration::from_millis(200)),
        }
    };
    let caps = gst::ElementFactory::make("capsfilter").property("caps", pipeline::bus_caps(2)).build().unwrap();
    let sink = gst::ElementFactory::make("fakesink").property("sync", false).build().unwrap();
    q.add_many([&caps, &sink]).unwrap();
    gst::Element::link_many([&input.tail, &caps, &sink]).unwrap();
    let k = 2.0 * (2.0 * std::f64::consts::PI * FREQ / 48000.0).cos();
    let log = std::fs::File::create(env("OMP_LOAD_LOG", "")).unwrap();
    // (x[n−2], x[n−1]) und (Samples, Knackser, Sperrzeit, Spitze) der laufenden 100 ms
    let state = std::sync::Mutex::new(((0f64, 0f64), (0u32, 0u32, 0u32, 0f64), log));
    caps.static_pad("src").unwrap().add_probe(gst::PadProbeType::BUFFER, move |_, info| {
        let mut state = state.lock().unwrap();
        let ((a, b), (n, clicks, quiet, peak), log) = &mut *state;
        let map = info.buffer().unwrap().map_readable().unwrap();
        for f in map.chunks_exact(8) {
            let x = f32::from_le_bytes(f[..4].try_into().unwrap()) as f64;
            // Ein Sprung stört zwei aufeinanderfolgende Werte und zählt einmal.
            if (x - (k * *b - *a)).abs() > 0.003 && *quiet == 0 {
                *clicks += 1;
                *quiet = 48;
            }
            *quiet = quiet.saturating_sub(1);
            (*a, *b) = (*b, x);
            *peak = peak.max(x.abs());
            *n += 1;
            if *n == 4800 {
                use std::io::Write;
                let _ = writeln!(log, "{n} {clicks} {peak}");
                (*n, *clicks, *peak) = (0, 0, 0.0);
            }
        }
        gst::PadProbeReturn::Ok
    });
    q.set_state(gst::State::Playing).unwrap();
    // `OMP_LOAD_SILENT=1`: nach 3 s Ton digitale Stille auf allen Quellen (die Filter klingen dann erst aus)
    let (silent, start) = (env("OMP_LOAD_SILENT", "") == "1", Instant::now());
    while !ended() {
        if silent && start.elapsed() > Duration::from_secs(3) {
            src.set_property("volume", 0.0);
        }
        std::thread::sleep(Duration::from_millis(50));
    }
    let _ = q.set_state(gst::State::Null);
    let _ = p.set_state(gst::State::Null);
    drop(outputs);
}

/// CPU-Ticks je Thread-Gruppe (Ziffern entfallen) und Zahl der Threads.
fn usage() -> (BTreeMap<String, u64>, usize) {
    let (mut ticks, mut threads) = (BTreeMap::new(), 0);
    for t in std::fs::read_dir("/proc/self/task").unwrap().flatten() {
        let p = t.path();
        let (Ok(stat), Ok(comm)) = (std::fs::read_to_string(p.join("stat")), std::fs::read_to_string(p.join("comm"))) else { continue };
        let f: Vec<u64> = stat.rsplit_once(')').unwrap().1.split_whitespace().map(|v| v.parse().unwrap_or(0)).collect();
        let name: String = comm.trim().chars().filter(|c| !c.is_ascii_digit()).collect();
        *ticks.entry(name).or_default() += f[11] + f[12];
        threads += 1;
    }
    (ticks, threads)
}

#[test]
#[ignore = "Lastmessung mit echter Pipeline (braucht libmxl)"]
fn load_cases() {
    gst::init().unwrap();
    let channels: usize = env("OMP_LOAD_CHANNELS", "16").parse().unwrap();
    let secs: f64 = env("OMP_LOAD_SECS", "6").parse().unwrap();
    let domain = format!("/dev/shm/omp-load-{}", std::process::id());
    std::fs::create_dir_all(&domain).unwrap();
    let (log, stop) = (format!("{domain}.log"), format!("{domain}.stop"));
    let flows: Vec<String> = (0..channels + 3).map(|_| omp_node_sdk::idgen::new_v4()).collect();
    // Kontrolliert wird der Programmausgang, mit `OMP_LOAD_CHECK=aux` bzw. `monitor` der jeweilige andere.
    let checked = channels + match env("OMP_LOAD_CHECK", "").as_str() { "monitor" => 1, "aux" => 2, _ => 0 };
    let mut peer = std::process::Command::new(env("OMP_LOAD_PEER_EXE", &std::env::current_exe().unwrap().to_string_lossy()))
        .args(["load_test::load_peer", "--exact", "--ignored"])
        .env("OMP_LOAD_ROLE", "peer")
        .env("OMP_LOAD_DOMAIN", &domain)
        .env("OMP_LOAD_FLOWS", [&flows[..channels], &flows[checked..=checked]].concat().join(","))
        .env("OMP_LOAD_LOG", &log)
        .env("OMP_LOAD_STOP", &stop)
        .stdout(std::process::Stdio::null())
        .spawn()
        .unwrap();
    std::thread::sleep(Duration::from_millis(1000));
    let config = pipeline::Config {
        domain: domain.clone(),
        flow_id: flows[channels].clone(),
        label: "load".into(),
        monitor_flow_id: flows[channels + 1].clone(),
        aux_slots: vec![("aux1".into(), flows[channels + 2].clone(), "aux1".into())],
    };
    let (tx, mut rx) = tokio::sync::mpsc::unbounded_channel();
    let shutdown = Arc::new(AtomicBool::new(false));
    let (ready_tx, ready_rx) = tokio::sync::oneshot::channel();
    let sd = shutdown.clone();
    let thread = std::thread::spawn(move || pipeline::run(config, tx, sd, ready_tx, Arc::new(AtomicU64::new(0))));
    let h = ready_rx.blocking_recv().unwrap().expect("pipeline");
    std::thread::spawn(move || {
        while let Some(ev) = rx.blocking_recv() {
            if let pipeline::Event::Error(e) = ev {
                println!("  FEHLER {e}");
            }
        }
    });
    let id = |i: usize| format!("c{i}");
    for (i, f) in flows[..channels].iter().enumerate() {
        h.add_channel(id(i), pipeline::ChannelSource::External { flow_id: f.clone() });
    }
    println!("{channels} Stereo-Kanäle, {secs} s je Fall");
    for case in env("OMP_LOAD_CASES", "flat,proc,aux").split(',') {
        match case {
            "flat" => {}
            // Bearbeitung in allen Kanälen, Schwellen so, dass der Ton unverändert durchläuft
            "proc" => {
                for i in 0..channels {
                    let mut p = dsp::ProcParams::default();
                    p.eq.hp_enabled = true;
                    p.eq.bands.iter_mut().for_each(|b| b.gain_db = 1.0);
                    p.comp.enabled = true;
                    p.comp.threshold_db = 0.0;
                    p.gate.enabled = true;
                    p.gate.threshold_db = -90.0;
                    h.set_proc(id(i), p);
                }
            }
            "aux" => {
                h.set_aux_active("aux1".into(), true, 2);
                (0..channels).for_each(|i| h.set_send(id(i), "aux1".into(), true, 0.0, true));
            }
            other => panic!("unbekannter Fall {other}"),
        }
        std::thread::sleep(Duration::from_millis(4000));
        let lines = || -> Vec<Vec<f64>> {
            let t = std::fs::read_to_string(&log).unwrap_or_default();
            t.lines().map(|l| l.split(' ').filter_map(|v| v.parse().ok()).collect()).filter(|l: &Vec<f64>| l.len() == 3).collect()
        };
        let (from, a, t) = (lines().len(), usage(), Instant::now());
        // Wie spät weckt der Rechner einen Thread? Knackser bei >30 ms liegen an der Last des Rechners, nicht am Mischer.
        let mut overslept: Vec<f64> = Vec::new();
        while t.elapsed().as_secs_f64() < secs {
            let s = Instant::now();
            std::thread::sleep(Duration::from_millis(5));
            overslept.push(s.elapsed().as_secs_f64() * 1e3 - 5.0);
        }
        overslept.sort_by(f64::total_cmp);
        println!("        Weckverzug: 99 % {:.1} ms, größter {:.1} ms", overslept[overslept.len() * 99 / 100], overslept.last().unwrap());
        let (b, el) = (usage(), t.elapsed().as_secs_f64());
        let rows = lines().split_off(from);
        let mut per: Vec<(f64, &String)> = b.0.iter().map(|(k, v)| (v.saturating_sub(*a.0.get(k).unwrap_or(&0)) as f64 / el, k)).collect();
        per.sort_by(|x, y| y.0.total_cmp(&x.0));
        println!(
            "{case:6} {:6.1} % CPU  {} Threads | {:.2} s Ton, Knackser {}, Spitze {:.3}",
            per.iter().map(|p| p.0).sum::<f64>(),
            b.1,
            rows.len() as f64 / 10.0,
            rows.iter().map(|r| r[1]).sum::<f64>(),
            rows.iter().map(|r| r[2]).fold(0.0, f64::max)
        );
        let at: Vec<String> = rows.iter().enumerate().filter(|(_, r)| r[1] > 0.0).map(|(i, r)| format!("{:.1} s: {}", i as f64 / 10.0, r[1])).collect();
        if !at.is_empty() {
            println!("        Knackser bei {}", at.join(", "));
        }
        println!("        {}", per.iter().take(9).filter(|p| p.0 >= 0.3).map(|(p, k)| format!("{k} {p:.1}")).collect::<Vec<_>>().join("  "));
    }
    shutdown.store(true, Ordering::Relaxed);
    let _ = thread.join();
    let _ = std::fs::write(&stop, "");
    std::thread::sleep(Duration::from_millis(300));
    let _ = peer.kill();
    let _ = peer.wait();
    let _ = std::fs::remove_file(&log);
    let _ = std::fs::remove_file(&stop);
    let _ = std::fs::remove_dir_all(&domain);
}

/// Rechenzeit der Kanalbearbeitung je Kanal, auch bei digitaler Stille nach einem Signal (Denormale).
#[test]
#[ignore = "Messung"]
fn load_dsp() {
    let block = |on: bool, n: usize| -> Vec<f32> {
        (0..480).flat_map(|i| [if on { (((n * 480 + i) as f64) * 0.13).sin() as f32 * 0.1 } else { 0.0 }; 2]).collect()
    };
    for (name, full) in [("flach", false), ("alles an", true)] {
        let mut p = dsp::ProcParams::default();
        if full {
            p.eq.hp_enabled = true;
            p.eq.bands.iter_mut().for_each(|b| b.gain_db = 3.0);
            p.comp.enabled = true;
            p.gate.enabled = true;
        }
        let (mut s, m) = (dsp::ProcStage::new(), dsp::Meters::new());
        s.set_params(p);
        let mut run = |on: bool, blocks: usize| {
            let input = block(on, 0);
            let t = Instant::now();
            for _ in 0..blocks {
                s.process(std::hint::black_box(&mut input.clone()), &m);
            }
            t.elapsed().as_secs_f64() / blocks as f64 * 100.0 * 100.0
        };
        let signal = run(true, 2000);
        let quiet = run(false, 1000);
        run(false, 60_000);
        println!("{name:9} Signal {signal:.2} %, gerade still {quiet:.2} %, nach 10 min Stille {:.2} % eines Kerns je Kanal", run(false, 2000));
    }
}
