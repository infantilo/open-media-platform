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
    let (mut wrote, mut read) = (index_now(), 0u64);
    let mut last_seen = Instant::now();
    let stop = std::env::var("OMP_LOAD_STOP").unwrap();
    let center = (h as usize / 2) * (w as usize).div_ceil(48) * 128 + (w as usize / 2 / 6) * 16;
    let parent = std::os::unix::process::parent_id();
    // Stürzt der Mischer ab, endet auch die Gegenstelle.
    while !std::path::Path::new(&stop).exists() && std::os::unix::process::parent_id() == parent {
        let now = index_now();
        while wrote < now {
            wrote += 1;
            let key_paused = std::path::Path::new(&format!("{stop}.key")).exists();
            for (i, gw) in writers.iter().enumerate() {
                if i >= SOURCES && key_paused {
                    continue;
                }
                let words = match i {
                    // Fill: weiß; Key: halbdeckend
                    i if i == SOURCES => v210_words(940, 512, 512),
                    i if i > SOURCES => v210_words(502, 512, 512),
                    _ => v210_words(100 + (wrote % 16) as u32 * 48, CHROMA[i].0, CHROMA[i].1),
                };
                let mut g = gw.open_grain(wrote).expect("open_grain");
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
