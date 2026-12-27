//! Lastmessung der echten Mischer-Pipeline (nur auf Zuruf): CPU je Betriebsfall und je Thread-Gruppe, Seitenfehler, dazu die
//! Kontrolle jedes Ausgangsbildes. Quellen und Bildkontrolle laufen in einem eigenen Prozess (diese Testdatei startet sich
//! selbst mit `OMP_LOAD_ROLE=peer`), damit `/proc/self` nur den Mischer zählt. Eigene MXL-Domäne unter /dev/shm.
//!   source deploy/dev/mxl.env && nice cargo test --release -p omp-video-mixer-me load_ -- --ignored --nocapture --test-threads=1
//! `OMP_LOAD_SIZE=1920x1080`, `OMP_LOAD_CASES=idle,pgm,…` (Standard: alle), `OMP_LOAD_SECS=6`,
//! `OMP_LOAD_SOURCE_SIZE=1920x1080` (Quellen in anderer Größe als das Programm), `OMP_LOAD_COLORS=1` (vorkommende Farbwerte).
//!
//! Die Quellbilder tragen ihre Nummer: Helligkeit = Grain-Index mod 16, Farbe = Quelle. So sind im Ausgang doppelte, fehlende
//! und schwarze Bilder sowie der Zeitpunkt eines Umschnitts bildgenau erkennbar.

use std::collections::BTreeMap;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use gstreamer as gst;
use omp_mediaio::mxl::MxlContext;

use crate::pip::PipPose;
use crate::pipeline::{self, Config, DiscoveredInput, DiscoveredKeyFill, DveBox};

const SOURCES: usize = 4;
const RATE: (u32, u32) = (pipeline::FRAMERATE_NUMERATOR, pipeline::FRAMERATE_DENOMINATOR);
/// Farbwerte (Cb, Cr; 10 Bit) je Quelle: alle weit von Schwarz (512, 512) entfernt.
const CHROMA: [(u32, u32); SOURCES] = [(300, 700), (700, 300), (300, 300), (700, 700)];

fn size_from(var: &str) -> Option<(u32, u32)> {
    let s = std::env::var(var).ok()?;
    let (w, h) = s.split_once('x').unwrap_or_else(|| panic!("{var}=BxH"));
    Some((w.parse().unwrap(), h.parse().unwrap()))
}

fn size() -> (u32, u32) {
    size_from("OMP_LOAD_SIZE").unwrap_or((1280, 720))
}

fn v210_words(y: u32, cb: u32, cr: u32) -> [u8; 16] {
    let w = [cb | y << 10 | cr << 20, y | cb << 10 | y << 20, cr | y << 10 | cb << 20, y | cr << 10 | y << 20];
    let mut out = [0u8; 16];
    for (o, v) in out.chunks_exact_mut(4).zip(w) {
        o.copy_from_slice(&v.to_le_bytes());
    }
    out
}

/// Gegenstelle: schreibt alle Quellen (und das Fill+Key-Paar) und protokolliert jedes Ausgangsbild.
#[test]
#[ignore = "Hilfsprozess von load_cases"]
fn load_peer() {
    if std::env::var("OMP_LOAD_ROLE").as_deref() != Ok("peer") {
        return;
    }
    let (w, h) = size();
    let ctx = MxlContext::new(&std::env::var("OMP_LOAD_DOMAIN").unwrap()).expect("MxlContext");
    let flows: Vec<String> = std::env::var("OMP_LOAD_FLOWS").unwrap().split(',').map(String::from).collect();
    let (out_flow, sources) = flows.split_last().unwrap();
    let inst = ctx.instance();
    let source_size = size_from("OMP_LOAD_SOURCE_SIZE").unwrap_or((w, h));
    let writers: Vec<_> = sources
        .iter()
        .map(|f| {
            let def = omp_mediaio::mxl::video_flow_def(f, "load", source_size.0, source_size.1, RATE.0, RATE.1, false);
            inst.create_flow_writer(&def, None).expect("writer").0.to_grain_writer().expect("grain writer")
        })
        .collect();
    let index_now = || ctx.ns_to_index(ctx.now_ns(), RATE.0, RATE.1).unwrap();
    let mut log = std::io::BufWriter::new(std::fs::File::create(std::env::var("OMP_LOAD_LOG").unwrap()).unwrap());
    let mut reader = None;
    let (mut wrote, mut read) = (vec![index_now(); writers.len()], 0u64);
    let mut last_seen = Instant::now();
    let stop = std::env::var("OMP_LOAD_STOP").unwrap();
    let center = (h as usize / 2) * (w as usize).div_ceil(48) * 128 + (w as usize / 2 / 6) * 16;
    let parent = std::os::unix::process::parent_id();
    // Stürzt der Mischer ab, endet auch die Gegenstelle.
    while !std::path::Path::new(&stop).exists() && std::os::unix::process::parent_id() == parent {
        let now = index_now();
        let key_paused = std::path::Path::new(&format!("{stop}.key")).exists();
        for (i, gw) in writers.iter().enumerate() {
            // `Rig::source`: Schreibverzug in Bildern und erstes Bild (ein gehaltener Clip liefert vorher nichts).
            let (delay, from) = std::fs::read_to_string(format!("{stop}.s{i}"))
                .ok()
                .and_then(|t| t.split_once(' ').and_then(|(d, f)| Some((d.parse::<u64>().ok()?, f.parse::<u64>().ok()?))))
                .unwrap_or((0, 0));
            while wrote[i] + delay < now {
                wrote[i] += 1;
                let n = wrote[i];
                if (i >= SOURCES && key_paused) || n < from {
                    continue;
                }
                let words = match i {
                    // Fill: weiß; Key: halbdeckend
                    i if i == SOURCES => v210_words(940, 512, 512),
                    i if i > SOURCES => v210_words(502, 512, 512),
                    _ => v210_words(100 + (n % 16) as u32 * 48, CHROMA[i].0, CHROMA[i].1),
                };
                let mut g = gw.open_grain(n).expect("open_grain");
                g.payload_mut().chunks_exact_mut(16).for_each(|c| c.copy_from_slice(&words));
                let n = g.total_slices();
                g.commit(n).expect("commit");
            }
        }
        if reader.is_none() || last_seen.elapsed() > Duration::from_secs(2) {
            drop(reader.take());
            last_seen = Instant::now();
            reader = inst.create_flow_reader(out_flow).and_then(|r| r.to_grain_reader()).ok();
            read = index_now().saturating_sub(1);
        }
        if let Some(r) = &reader
            && let Ok(info) = r.get_runtime_info()
        {
            while read < info.headIndex {
                read += 1;
                let Ok(g) = r.get_grain_non_blocking(read) else { continue };
                if g.index != read {
                    continue;
                }
                last_seen = Instant::now();
                let word = |i: usize| u32::from_le_bytes(g.payload[center + i * 4..center + i * 4 + 4].try_into().unwrap());
                let (cb, y, cr) = (word(0) & 0x3ff, word(0) >> 10 & 0x3ff, word(0) >> 20 & 0x3ff);
                use std::io::Write;
                let late = (ctx.now_ns() as i64 - ctx.index_to_ns(read, RATE.0, RATE.1).unwrap() as i64) / 1_000_000;
                writeln!(log, "{read} {y} {cb} {cr} {late}").unwrap();
                log.flush().unwrap();
            }
        }
        std::thread::sleep(Duration::from_millis(2));
    }
}

#[derive(Default, Clone)]
struct Usage {
    ticks: BTreeMap<String, u64>,
    total: u64,
    faults: u64,
    threads: usize,
}

/// CPU-Ticks (utime+stime) je Thread-Gruppe; Zähler am Ende des Namens entfallen (`input-1-fg0:src` → `input--fg:src`).
fn usage() -> Usage {
    let fields = |p: &str| -> Option<(u64, u64)> {
        let s = std::fs::read_to_string(p).ok()?;
        let f: Vec<u64> = s.rsplit_once(')')?.1.split_whitespace().map(|v| v.parse().unwrap_or(0)).collect();
        Some((f[11] + f[12], f[7]))
    };
    let (total, faults) = fields("/proc/self/stat").unwrap();
    let mut u = Usage { total, faults, ..Default::default() };
    for t in std::fs::read_dir("/proc/self/task").unwrap().flatten() {
        let p = t.path();
        let Ok(name) = std::fs::read_to_string(p.join("comm")) else { continue };
        let Some((ticks, _)) = fields(p.join("stat").to_str().unwrap()) else { continue };
        u.threads += 1;
        *u.ticks.entry(name.trim().chars().filter(|c| !c.is_ascii_digit()).collect()).or_default() += ticks;
    }
    u
}

/// Ausgangsbilder ab Grain `from`: Index, Y, Cb, Cr, Verzug in ms.
fn rows(log: &str, from: u64) -> Vec<[i64; 5]> {
    std::fs::read_to_string(log)
        .unwrap_or_default()
        .lines()
        .filter_map(|l| <[i64; 5]>::try_from(l.split(' ').filter_map(|v| v.parse().ok()).collect::<Vec<i64>>()).ok())
        .filter(|r| r[0] as u64 >= from)
        .collect()
}

/// Auswertung der Bildkontrolle ab `from`: (Bilder, wiederholte, übersprungene, schwarze, fehlende Indizes, mittlere Verspätung ms).
fn check(log: &str, from: u64) -> (usize, usize, usize, usize, u64, i64) {
    let rows = rows(log, from);
    let (mut dup, mut skip, mut gaps) = (0, 0, 0u64);
    let num = |r: &[i64; 5]| ((r[1] - 100 + 24).max(0) / 48) % 16;
    for p in rows.windows(2) {
        gaps += (p[1][0] - p[0][0] - 1).max(0) as u64;
        match (num(&p[1]) - num(&p[0])).rem_euclid(16) {
            1 => {}
            0 => dup += 1,
            _ => skip += 1,
        }
    }
    let black = rows.iter().filter(|r| r[1] < 80).count();
    let late = rows.iter().map(|r| r[4]).sum::<i64>() / rows.len().max(1) as i64;
    (rows.len(), dup, skip, black, gaps, late)
}

struct Rig {
    h: pipeline::PipelineHandle,
    ctx: MxlContext,
    log: String,
    domain: String,
    stop: String,
    peer: std::process::Child,
    shutdown: Arc<AtomicBool>,
    thread: Option<std::thread::JoinHandle<()>>,
}

impl Rig {
    fn start() -> Rig {
        gst::init().unwrap();
        let (width, height) = size();
        // OMP_LOAD_FLOOR_MS: Vorhaltezeit wie im Playout (`setInputLatency`).
        pipeline::set_input_latency_ms(std::env::var("OMP_LOAD_FLOOR_MS").ok().and_then(|v| v.parse().ok()).unwrap_or(0));
        let domain = format!("/dev/shm/omp-load-{}", std::process::id());
        std::fs::create_dir_all(&domain).unwrap();
        let (log, stop) = (format!("{domain}.log"), format!("{domain}.stop"));
        let flows: Vec<String> = (0..SOURCES + 3).map(|_| omp_node_sdk::idgen::new_v4()).collect();
        let peer = std::process::Command::new(std::env::current_exe().unwrap())
            .args(["load_test::load_peer", "--exact", "--ignored"])
            .env("OMP_LOAD_ROLE", "peer")
            .env("OMP_LOAD_DOMAIN", &domain)
            .env("OMP_LOAD_FLOWS", flows.join(","))
            .env("OMP_LOAD_LOG", &log)
            .env("OMP_LOAD_STOP", &stop)
            .stdout(std::process::Stdio::null())
            .spawn()
            .unwrap();
        std::thread::sleep(Duration::from_millis(700));
        let config = Config {
            domain: domain.clone(),
            flow_ids: vec![flows[SOURCES + 2].clone()],
            pst_flow_ids: Vec::new(),
            label: "load".into(),
            width,
            height,
            hwaccel: omp_mediaio::hwaccel::HwAccel::default(),
            stills: Arc::new(Mutex::new(Default::default())),
            pip_slots: 4,
            pip_2d_slots: 2,
        };
        let (tx, mut rx) = tokio::sync::mpsc::unbounded_channel();
        let shutdown = Arc::new(AtomicBool::new(false));
        let (ready_tx, ready_rx) = tokio::sync::oneshot::channel();
        let monitor = Arc::new(omp_node_sdk::Monitor::new(omp_node_sdk::MonitorKind::Receiver));
        let sd = shutdown.clone();
        let thread = std::thread::spawn(move || pipeline::run(config, tx, sd, ready_tx, Arc::new(AtomicU64::new(0)), monitor));
        let h = ready_rx.blocking_recv().expect("ready").expect("pipeline");
        std::thread::spawn(move || {
            while let Some(ev) = rx.blocking_recv() {
                if let pipeline::Event::Error(e) = ev {
                    println!("  FEHLER {e}");
                }
            }
        });
        h.set_inputs(
            (0..SOURCES)
                .map(|i| DiscoveredInput { sender_id: format!("s{i}"), label: format!("s{i}"), flow_id: flows[i].clone(), device_id: String::new(), format: None })
                .collect(),
        );
        h.set_keyfill_inputs(vec![DiscoveredKeyFill {
            device_id: "k".into(),
            label: "k".into(),
            fill_sender_id: "kf".into(),
            fill_flow_id: flows[SOURCES].clone(),
            key_sender_id: "kk".into(),
            key_flow_id: flows[SOURCES + 1].clone(),
        }]);
        let ctx = MxlContext::new(&domain).unwrap();
        Rig { h, ctx, log, domain, stop, peer, shutdown, thread: Some(thread) }
    }

    fn index(&self) -> u64 {
        self.ctx.ns_to_index(self.ctx.now_ns(), RATE.0, RATE.1).unwrap()
    }

    /// Quelle `i` schreibt ab jetzt mit `delay` Bildern Verzug und erst ab Bild `from`.
    fn source(&self, i: usize, delay: u64, from: u64) {
        let file = format!("{}.s{i}", self.stop);
        std::fs::write(format!("{file}.neu"), format!("{delay} {from}")).unwrap();
        std::fs::rename(format!("{file}.neu"), file).unwrap();
    }
}

impl Drop for Rig {
    fn drop(&mut self) {
        self.shutdown.store(true, Ordering::Relaxed);
        let _ = self.thread.take().unwrap().join();
        let _ = std::fs::write(&self.stop, "");
        std::thread::sleep(Duration::from_millis(100));
        let _ = self.peer.kill();
        let _ = self.peer.wait();
        for f in [&self.log, &self.stop, &format!("{}.key", self.stop)] {
            let _ = std::fs::remove_file(f);
        }
        for i in 0..SOURCES {
            let _ = std::fs::remove_file(format!("{}.s{i}", self.stop));
        }
        let _ = std::fs::remove_dir_all(&self.domain);
    }
}

#[test]
#[ignore = "Lastmessung mit echter Pipeline (braucht libmxl)"]
fn load_cases() {
    let secs: u64 = std::env::var("OMP_LOAD_SECS").ok().and_then(|v| v.parse().ok()).unwrap_or(6);
    let cases = std::env::var("OMP_LOAD_CASES").unwrap_or_else(|_| "idle,pgm,mix,pip,pip2d,pip2daus,keyoff,keyon,keypause".into());
    let (w, h) = size();
    let rig = Rig::start();
    let box_ = |x: i32, y: i32| PipPose::from_box(&DveBox { x, y, width: w as i32 / 4, height: h as i32 / 4 });
    println!("{w}x{h}, {SOURCES} Eingänge, 1 Ebene, 4 PIP-Slots (2 mit 2D), {secs} s je Fall");
    for case in cases.split(',') {
        match case {
            "idle" => {}
            "pgm" => rig.h.take(0, Some("s0".into())),
            "mix" => {
                rig.h.take(0, Some("s0".into()));
                rig.h.select_preset(0, Some("s1".into()));
                std::thread::sleep(Duration::from_millis(300));
                rig.h.set_transition_position(0, 0.5);
            }
            "pip" => {
                rig.h.set_transition_position(0, 0.0);
                rig.h.take(0, Some("s0".into()));
                rig.h.set_pip_source(0, 2, Some("s2".into()));
                rig.h.set_dve_box(0, 2, box_(20, 20));
                rig.h.set_pip_enabled(0, 2, true);
            }
            "pip2d" => {
                rig.h.set_pip_enabled(0, 2, false);
                rig.h.set_pip_source(0, 2, None);
                rig.h.set_pip_source(0, 0, Some("s2".into()));
                rig.h.set_dve_box(0, 0, box_(20, 20).rotated(20.0));
                rig.h.set_pip_enabled(0, 0, true);
            }
            // Der Verzug muss wieder dem Fall pgm entsprechen: ein einmal benutztes, jetzt stummes Pad darf nicht bremsen.
            "pip2daus" => rig.h.set_pip_enabled(0, 0, false),
            "keyoff" => {
                rig.h.set_pip_enabled(0, 0, false);
                rig.h.set_pip_source(0, 0, None);
                rig.h.take(0, Some("s0".into()));
                rig.h.set_keyer_source(0, Some("kf".into()));
            }
            "keyon" => {
                rig.h.set_keyer_source(0, Some("kf".into()));
                rig.h.set_keyer_enabled(0, true);
            }
            // Grafikquelle schreibt nichts mehr (Grafik AUS): das letzte Bild bleibt stehen, das Programm läuft unverändert weiter.
            "keypause" => std::fs::write(format!("{}.key", rig.stop), "").unwrap(),
            other => panic!("unbekannter Fall {other}"),
        }
        // Einschwingen (auch das 2-s-Nachlaufen der Eingangs-Gates)
        std::thread::sleep(Duration::from_millis(3500));
        let (a, t, from) = (usage(), Instant::now(), rig.index());
        std::thread::sleep(Duration::from_secs(secs));
        let (b, el) = (usage(), t.elapsed().as_secs_f64());
        let pct = |ticks: u64| ticks as f64 / el; // 100 Ticks/s = 100 %
        let (n, dup, skip, black, gaps, late) = check(&rig.log, from);
        println!(
            "{case:7} {:6.1} % CPU  {:5.0} Seitenfehler/Bild  {} Threads | {n} Bilder, doppelt {dup}, Sprung {skip}, schwarz {black}, fehlend {gaps}, Verzug {late} ms",
            pct(b.total - a.total),
            (b.faults - a.faults) as f64 / (el * RATE.0 as f64 / RATE.1 as f64),
            b.threads
        );
        if std::env::var("OMP_LOAD_COLORS").is_ok() {
            let colors: std::collections::BTreeSet<[i64; 3]> = rows(&rig.log, from).iter().map(|r| [r[1], r[2], r[3]]).collect();
            println!("        Y/Cb/Cr {colors:?}");
        }
        let mut per: Vec<(f64, &String)> = b.ticks.iter().map(|(k, v)| (pct(v.saturating_sub(a.ticks.get(k).copied().unwrap_or(0))), k)).collect();
        per.sort_by(|x, y| y.0.total_cmp(&x.0));
        println!("        {}", per.iter().take(9).filter(|p| p.0 >= 0.3).map(|(p, k)| format!("{k} {p:.1}")).collect::<Vec<_>>().join("  "));
    }
}

/// Umschnitt: wie viele Bilder nach `cut()` kommt die neue Quelle, gibt es Schwarz- oder Fremdbilder dazwischen?
#[test]
#[ignore = "Umschnitt mit echter Pipeline (braucht libmxl)"]
fn load_cut_is_clean() {
    let rig = Rig::start();
    rig.h.take(0, Some("s0".into()));
    std::thread::sleep(Duration::from_secs(4));
    let mut worst = 0;
    for i in 1..=5usize {
        let target = i % SOURCES;
        rig.h.select_preset(0, Some(format!("s{target}")));
        // Alle Gates sind beim nächsten Umschnitt zu (Nachlauf 2 s)
        std::thread::sleep(Duration::from_millis(3000));
        let at = rig.index();
        rig.h.cut_at(0, None, false);
        std::thread::sleep(Duration::from_millis(1200));
        let rows = rows(&rig.log, at);
        let near = |r: &[i64; 5], s: usize| (r[2] - CHROMA[s].0 as i64).abs() < 40 && (r[3] - CHROMA[s].1 as i64).abs() < 40;
        let first = rows.iter().position(|r| near(r, target)).expect("neue Quelle erscheint");
        let black = rows.iter().filter(|r| r[1] < 80).count();
        let old_after = rows[first..].iter().filter(|r| !near(r, target)).count();
        let num = |r: &[i64; 5]| (r[1] - 100 + 24).max(0) / 48;
        let frozen = rows.windows(2).filter(|p| num(&p[0]) == num(&p[1])).count();
        println!("Cut {i}: neue Quelle nach {first} Bildern, schwarz {black}, Rückfall {old_after}, stehende Bilder {frozen}");
        worst = worst.max(first);
        assert_eq!((black, old_after), (0, 0));
    }
    println!("längster Umschnitt: {worst} Bilder");
}

/// Geplanter Schnitt (`takeAt`) zwischen Quellen mit verschiedenem und wechselndem Schreibverzug: das Bild `takeAt` der neuen Quelle
/// ist das erste nach dem Schnitt, danach erscheint kein altes mehr (Kap. 127, F1).
#[test]
#[ignore = "geplanter Umschnitt mit echter Pipeline (braucht libmxl)"]
fn load_planned_cut_is_exact() {
    let rig = Rig::start();
    rig.h.take(0, Some("s0".into()));
    std::thread::sleep(Duration::from_secs(4));
    // (alter Verzug, neuer Verzug, neuer Verzug ändert sich 200 ms vor dem Schnitt auf, Ziel ist ein gehaltener Clip)
    let cases: [(u64, u64, u64, bool); 12] = [
        (0, 0, 0, true),
        (0, 0, 0, false),
        (8, 0, 0, true),
        (8, 0, 0, false),
        (12, 1, 1, false),
        (0, 8, 8, false),
        (0, 8, 8, true),
        (0, 1, 8, false),
        (4, 1, 6, false),
        (12, 8, 0, false),
        (12, 12, 12, false),
        (12, 0, 5, true),
    ];
    let mut bad = 0;
    let rounds: usize = std::env::var("OMP_LOAD_ROUNDS").ok().and_then(|v| v.parse().ok()).unwrap_or(1);
    for (i, (old_d, new_d, then_d, held)) in cases.iter().cycle().take(cases.len() * rounds).enumerate() {
        let (old, target) = (i % SOURCES, (i + 1) % SOURCES);
        rig.source(old, *old_d, 0);
        rig.source(target, *new_d, if *held { u64::MAX } else { 0 });
        std::thread::sleep(Duration::from_millis(2500));
        let at = rig.index() + 25;
        if *held {
            rig.source(target, *new_d, at);
        }
        rig.h.take_at(0, Some(format!("s{target}")), rig.ctx.index_to_ns(at, RATE.0, RATE.1));
        std::thread::sleep(Duration::from_millis(800));
        rig.source(target, *then_d, if *held { at } else { 0 });
        std::thread::sleep(Duration::from_millis(2400));
        let rows = rows(&rig.log, at - 20);
        let who = |r: &[i64; 5]| (0..SOURCES).find(|s| (r[2] - CHROMA[*s].0 as i64).abs() < 40 && (r[3] - CHROMA[*s].1 as i64).abs() < 40 && r[1] >= 80);
        let num = |r: &[i64; 5]| ((r[1] - 100 + 24).max(0) / 48) % 16;
        let mut runs: Vec<(Option<usize>, usize, i64)> = Vec::new();
        for r in &rows {
            match runs.last_mut() {
                Some(l) if l.0 == who(r) => l.1 += 1,
                _ => runs.push((who(r), 1, r[0] - at as i64)),
            }
        }
        let first = rows.iter().find(|r| who(r) == Some(target)).map(|r| (num(r) - (at % 16) as i64 + 8).rem_euclid(16) - 8);
        let last_old = rows.iter().rev().find(|r| who(r) == Some(old)).map(|r| (num(r) - (at % 16) as i64 + 8).rem_euclid(16) - 8);
        let gaps: i64 = rows.windows(2).map(|p| p[1][0] - p[0][0] - 1).sum();
        // Nummern der ersten neuen Bilder relativ zu `takeAt`: 0, 1, 2 … ist richtig.
        let seq: Vec<i64> = rows.iter().filter(|r| who(r) == Some(target)).take(12).map(|r| (num(r) - (at % 16) as i64 + 8).rem_euclid(16) - 8).collect();
        let clean = runs.len() == 2 && runs[1].0 == Some(target) && seq.first().is_some_and(|n| (0..=2).contains(n));
        bad += usize::from(!clean);
        println!(
            "Schnitt {i:2} Verzug {old_d}→{new_d}/{then_d} {}: {} erstes neues Bild {first:?}, letztes altes {last_old:?}, fehlend {gaps}, größter Verzug {} ms{}",
            if *held { "Clip" } else { "live" },
            if clean { "sauber," } else { "UNSAUBER," },
            rows.iter().map(|r| r[4]).max().unwrap_or(0),
            if clean { String::new() } else { format!(" {runs:?} {seq:?}") }
        );
    }
    assert_eq!(bad, 0, "Schnitte mit altem, schwarzem oder fremdem Bild");
}

/// `oldUntil`: ab diesem Bild zeigt der Ausgang nichts Neues mehr von der alten Quelle, auch wenn der Schnitt später kommt. Dazu dicht
/// aufeinanderfolgende geplante Schnitte (jeder muss ankommen).
#[test]
#[ignore = "geplanter Umschnitt mit echter Pipeline (braucht libmxl)"]
fn load_old_source_stops_in_time() {
    let rig = Rig::start();
    rig.h.take(0, Some("s0".into()));
    std::thread::sleep(Duration::from_secs(4));
    let who = |r: &[i64; 5]| (0..SOURCES).find(|s| (r[2] - CHROMA[*s].0 as i64).abs() < 40 && (r[3] - CHROMA[*s].1 as i64).abs() < 40 && r[1] >= 80);
    let num = |r: &[i64; 5]| ((r[1] - 100 + 24).max(0) / 48) % 16;
    let ns = |i: u64| rig.ctx.index_to_ns(i, RATE.0, RATE.1);
    for (i, delay) in [0u64, 8, 0, 8].into_iter().enumerate() {
        let (old, target) = (i % SOURCES, (i + 1) % SOURCES);
        rig.source(old, 0, 0);
        rig.source(target, delay, 0);
        std::thread::sleep(Duration::from_millis(2500));
        let at = rig.index() + 25;
        let until = at - 4;
        rig.h.hold_old(0, ns(until).unwrap());
        rig.h.take_at(0, Some(format!("s{target}")), ns(at));
        std::thread::sleep(Duration::from_millis(3200));
        let rows = rows(&rig.log, at - 12);
        let last_old = rows.iter().rev().find(|r| who(r) == Some(old)).map(|r| (num(r) - (until % 16) as i64 + 8).rem_euclid(16) - 8);
        let first = rows.iter().find(|r| who(r) == Some(target)).map(|r| (num(r) - (at % 16) as i64 + 8).rem_euclid(16) - 8);
        println!("oldUntil, Verzug {delay}: letztes altes Bild {last_old:?} (erlaubt -1), erstes neues {first:?}");
        assert!(last_old.is_some_and(|n| n < 0), "{last_old:?}");
        assert!(matches!(first, Some(0..=2)), "{first:?}");
    }
    for i in 0..SOURCES {
        rig.source(i, 0, 0);
    }
    std::thread::sleep(Duration::from_millis(2500));
    let start = rig.index() + 20;
    // 0,8 s Abstand: der Vordergrund ist beim nächsten Schnitt womöglich noch nicht nachgezogen.
    let cuts: Vec<(u64, usize)> = (0..8).map(|k| (start + k * 20, (k as usize + 1) % SOURCES)).collect();
    for (at, target) in &cuts {
        while rig.index() + 11 < *at {
            std::thread::sleep(Duration::from_millis(5));
        }
        rig.h.take_at(0, Some(format!("s{target}")), ns(*at));
    }
    std::thread::sleep(Duration::from_millis(2500));
    let rows = rows(&rig.log, start);
    let mut runs: Vec<(Option<usize>, i64)> = Vec::new();
    for r in &rows {
        if runs.last().is_none_or(|l| l.0 != who(r)) {
            runs.push((who(r), r[0] - start as i64));
        }
    }
    println!("dichte Schnitte: {runs:?}");
    let want: Vec<Option<usize>> = cuts.iter().map(|c| Some(c.1)).collect();
    let got: Vec<Option<usize>> = runs.iter().map(|r| r.0).skip_while(|r| *r != want[0]).collect();
    assert_eq!(got, want);
}

/// Ein früherer Schnitt, der nach einem späteren bestellt wird, verdrängt diesen — auch wenn jener schon scharf ist. Zwei Schnitte
/// nacheinander über das Preset kommen beide, jeder mit seinem Ziel.
#[test]
#[ignore = "geplanter Umschnitt mit echter Pipeline (braucht libmxl)"]
fn load_superseded_cut_never_shows() {
    let rig = Rig::start();
    rig.h.take(0, Some("s0".into()));
    std::thread::sleep(Duration::from_secs(4));
    let who = |r: &[i64; 5]| (0..SOURCES).find(|s| (r[2] - CHROMA[*s].0 as i64).abs() < 40 && (r[3] - CHROMA[*s].1 as i64).abs() < 40 && r[1] >= 80);
    let ns = |i: u64| rig.ctx.index_to_ns(i, RATE.0, RATE.1);
    let seen = |from: u64| {
        let mut runs: Vec<Option<usize>> = rows(&rig.log, from).iter().map(who).collect();
        runs.dedup();
        runs
    };
    // Vorlauf des überholten Schnitts: 40 Bilder (nur vorgemerkt) und 9 Bilder (schon scharf).
    for (lead, wait_ms) in [(40u64, 200u64), (12, 160)] {
        std::thread::sleep(Duration::from_millis(1500));
        let start = rig.index();
        rig.h.select_preset(0, Some("s1".into()));
        rig.h.cut_at(0, ns(start + lead), true);
        std::thread::sleep(Duration::from_millis(wait_ms));
        rig.h.select_preset(0, Some("s2".into()));
        rig.h.cut_at(0, ns(start + lead - 1), true);
        std::thread::sleep(Duration::from_millis(3000));
        let runs = seen(start);
        println!("überholt mit {lead} Bildern Vorlauf: {runs:?}");
        assert_eq!(runs, [Some(0), Some(2)]);
        rig.h.take(0, Some("s0".into()));
    }
    std::thread::sleep(Duration::from_millis(1500));
    let start = rig.index();
    rig.h.select_preset(0, Some("s1".into()));
    rig.h.cut_at(0, ns(start + 30), true);
    rig.h.select_preset(0, Some("s2".into()));
    rig.h.cut_at(0, ns(start + 60), true);
    std::thread::sleep(Duration::from_millis(4000));
    let runs = seen(start);
    println!("zwei nacheinander: {runs:?}");
    assert_eq!(runs, [Some(0), Some(1), Some(2)]);
}
