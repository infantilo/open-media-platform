//! Lastmessung des Studio-Mischers ohne NMOS (`#[ignore]`): echte MXL-Quellen aus einem eigenen Prozess, CPU je Thread,
//! Unterläufe und Taktfehler. `OMP_LOAD_CASES=leer,quellen`, `OMP_LOAD_SECS=6`; Blockgröße usw. über die üblichen `OMP_LL_*`.

use super::*;
use std::collections::BTreeMap;

fn threads() -> BTreeMap<String, (u64, u64)> {
    let mut all: BTreeMap<String, (u64, u64)> = BTreeMap::new();
    for t in std::fs::read_dir("/proc/self/task").unwrap().flatten() {
        let read = |f: &str| std::fs::read_to_string(t.path().join(f)).unwrap_or_default();
        let (stat, status) = (read("stat"), read("status"));
        let Some((_, rest)) = stat.rsplit_once(')') else { continue };
        let f: Vec<u64> = rest.split_whitespace().map(|v| v.parse().unwrap_or(0)).collect();
        let wakes = status.lines().find_map(|l| l.strip_prefix("voluntary_ctxt_switches:")).and_then(|v| v.trim().parse().ok()).unwrap_or(0);
        let e = all.entry(read("comm").trim().to_string()).or_default();
        *e = (e.0 + f[11] + f[12], e.1 + wakes);
    }
    all
}

/// Hilfsprozess: schreibt je Flow einen Ton in Blöcken von `OMP_LOAD_SRC_BLOCK` Rahmen, bis der Elternprozess endet.
#[test]
#[ignore = "Hilfsprozess von load_cases"]
fn load_peer() {
    let Ok(flows) = std::env::var("OMP_LOAD_FLOWS") else { return };
    let block = env_num("OMP_LOAD_SRC_BLOCK", 48usize);
    let ctx = MxlContext::new(&env_or("OMP_LOAD_DOMAIN", "")).unwrap();
    let mut outs: Vec<_> = flows.split(',').map(|f| mxl_io::MxlOut::new(&ctx, f, "load", block).unwrap()).collect();
    let parent = std::os::unix::process::parent_id();
    let start = Instant::now();
    let mut k = 0u64;
    while std::os::unix::process::parent_id() == parent {
        let s: Vec<f32> = (0..block as u64).map(|i| ((k * block as u64 + i) as f64 * 0.13).sin() as f32 * 0.05).collect();
        outs.iter_mut().for_each(|o| o.write(&ctx, &s, &s));
        k += 1;
        std::thread::sleep((start + Duration::from_nanos(k * block as u64 * 1_000_000_000 / RATE as u64)).saturating_duration_since(Instant::now()));
    }
}

#[test]
#[ignore = "Lastmessung (braucht libmxl)"]
fn load_cases() {
    let secs = env_num("OMP_LOAD_SECS", 6.0f64);
    for case in env_or("OMP_LOAD_CASES", "leer,quellen").split(',') {
        let domain = format!("/dev/shm/omp-load-{}", std::process::id());
        std::fs::create_dir_all(&domain).unwrap();
        let cfg = Cfg::from_env();
        let ctx = Arc::new(MxlContext::new(&domain).unwrap());
        let id = |_| omp_node_sdk::idgen::new_v4();
        let sources: Vec<String> = (0..cfg.strips).map(id).collect();
        let start_peer = || {
            std::process::Command::new(std::env::current_exe().unwrap())
                .args(["load_test::load_peer", "--exact", "--ignored"])
                .env("OMP_LOAD_DOMAIN", &domain)
                .env("OMP_LOAD_FLOWS", sources.join(","))
                .stdout(std::process::Stdio::null())
                .spawn()
                .unwrap()
        };
        let mut peer = (case != "leer").then(start_peer);
        let ring = || Arc::new(Mutex::new(InRing::new(2, cfg.block, cfg.safety_frames, cfg.max_safety_frames, cfg.adaptive)));
        let rings: Vec<_> = (0..cfg.strips).map(|_| ring()).collect();
        let mxl_in = mxl_io::MxlIn::new(ctx.clone(), rings.clone(), cfg.block);
        let mxl_out = (0..cfg.buses).map(|i| mxl_io::MxlOut::new(&ctx, &id(i), "load", cfg.block).unwrap()).collect();
        let rt = Arc::new(Rt {
            cfg: cfg.clone(),
            shared: Arc::new(Shared::new(cfg.strips, cfg.buses)),
            settings: Mutex::new(Settings { strips: vec![], buses: vec![] }),
            sources: (0..cfg.strips).map(|_| AtomicU32::new(1)).collect(),
            bus_alsa_out: (0..cfg.buses).map(|_| AtomicU32::new(0)).collect(),
            rings: rings.clone(),
            mxl_in: mxl_in.clone(),
            aes_ring: None,
            aes_rx_stats: Default::default(),
            stats: Stats::default(),
            alsa_in_info: Default::default(),
            alsa_out_info: Default::default(),
            out_flows: vec![],
            tx_sdp: Default::default(),
            alsa_active: false,
        });
        let stop = Arc::new(AtomicBool::new(false));
        let mix = {
            let (rt, ctx, stop) = (rt.clone(), ctx.clone(), stop.clone());
            std::thread::Builder::new().name("ll-mix".into()).spawn(move || run_loop(rt, ctx, None, None, mxl_out, None, stop, Default::default())).unwrap()
        };
        std::thread::sleep(Duration::from_millis(1000));
        if peer.is_some() {
            sources.iter().enumerate().for_each(|(i, f)| mxl_in.connect(i, f));
        }
        std::thread::sleep(Duration::from_millis(2000));
        // Quellen enden und kommen mit denselben Flows wieder (Neustart eines Workflows)
        if case == "neustart" {
            let mut p = peer.take().unwrap();
            let _ = p.kill();
            let _ = p.wait();
            for f in &sources {
                let _ = std::fs::remove_dir_all(format!("{domain}/{f}.mxl-flow"));
            }
            std::thread::sleep(Duration::from_millis(1500));
            peer = Some(start_peer());
            std::thread::sleep(Duration::from_millis(4000));
        }
        let sum = |f: fn(&crate::ring::RingStats) -> u64| rings.iter().map(|r| f(&r.lock().unwrap().stats)).sum::<u64>();
        let (a, u0, m0, t) = (threads(), sum(|s| s.underruns), rt.stats.deadline_misses.load(Ordering::Relaxed), Instant::now());
        rt.stats.proc_us_max.store(0, Ordering::Relaxed);
        std::thread::sleep(Duration::from_secs_f64(secs));
        let (b, el) = (threads(), t.elapsed().as_secs_f64());
        let per: Vec<String> = ["ll-mix", "ll-mxl-in"]
            .iter()
            .map(|n| {
                let (x, y) = (a.get(*n).copied().unwrap_or_default(), b.get(*n).copied().unwrap_or_default());
                format!("{n} {:.1} % ({:.0} Weckungen/s)", (y.0 - x.0) as f64 / el, (y.1 - x.1) as f64 / el)
            })
            .collect();
        println!(
            "{case:8} {} | Unterläufe {}, Takt verfehlt {}, größte Rechenzeit {} µs, Füllstand {:?}",
            per.join("  "),
            sum(|s| s.underruns) - u0,
            rt.stats.deadline_misses.load(Ordering::Relaxed) - m0,
            rt.stats.proc_us_max.load(Ordering::Relaxed),
            rings.iter().take(4).map(|r| r.lock().unwrap().fill_frames()).collect::<Vec<_>>()
        );
        let errors: Vec<String> = mxl_in.slots.iter().map(|s| s.last_error.lock().unwrap().clone()).filter(|e| !e.is_empty()).collect();
        if !errors.is_empty() {
            println!("         Fehler: {errors:?}");
        }
        stop.store(true, Ordering::Relaxed);
        mix.join().unwrap();
        if let Some(p) = peer.as_mut() {
            let _ = p.kill();
            let _ = p.wait();
        }
        let _ = std::fs::remove_dir_all(&domain);
    }
}

/// Rechenzeit der Klangbearbeitung, mit Signal und bei digitaler Stille.
#[test]
#[ignore = "Lastmessung"]
fn load_dsp() {
    use crate::engine::{Engine, StripIn};
    let shared = Arc::new(Shared::new(8, 4));
    let mut p = ProcParams::default();
    p.eq.hp_enabled = true;
    p.eq.bands.iter_mut().for_each(|b| b.gain_db = 3.0);
    p.comp.enabled = true;
    p.gate.enabled = true;
    (0..8).for_each(|s| shared.set_proc(s, p));
    let mut e = Engine::new(48, shared);
    let (mut l, mut r) = (vec![vec![0f32; 48]; 4], vec![vec![0f32; 48]; 4]);
    let mut run = |tone: f64, blocks: u64| {
        let t = Instant::now();
        for k in 0..blocks {
            let s: Vec<f32> = (0..48).map(|i| (((k * 48 + i) as f64 * 0.13).sin() * tone) as f32).collect();
            let ins: Vec<StripIn> = (0..8).map(|_| StripIn { l: &s, r: &s, present: true }).collect();
            e.process(&ins, &mut l, &mut r);
        }
        t.elapsed().as_secs_f64() / (blocks as f64 / 1000.0) * 100.0
    };
    println!("8 Streifen, alles an: Signal {:.2} %, 3 s nach Signalende {:.2} %, nach 20 s Stille {:.2} % eines Kerns", run(0.3, 3000), run(0.0, 3000), {
        run(0.0, 20_000);
        run(0.0, 3000)
    });
}
