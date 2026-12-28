//! Node-Seite + echter Worker + Prüf-Plugins: Zeitbezug, Umgehung, Absturz, Hänger, ungültige Werte, Zustand, Abschottung.

use std::path::PathBuf;
use std::process::Command;
use std::sync::atomic::Ordering::Relaxed;
use std::sync::{Arc, Once};
use std::time::Duration;

use omp_mediaio::rawproc::{BlockProc, InBlock};
use omp_plugin_host::catalog::Policy;
use omp_plugin_host::link::{Launch, Worker, bwrap_args, scan};
use omp_plugin_host::proc::{PluginProc, Stats};
use omp_plugin_ipc::BLOCK;
use omp_plugin_ipc::proto::{Request, Response, SlotSpec};

const RESERVE: usize = 2400;
const WAIT: Duration = Duration::from_secs(20);

/// Profilordner (`target/debug` bzw. `target/release`). Wo darunter das Testprogramm liegt, hängt von der Cargo-Version ab
/// (`deps/` oder `build/<paket>/<hash>/out/`), deshalb wird nach oben gesucht statt Ebenen zu zählen.
fn target() -> PathBuf {
    let exe = std::env::current_exe().unwrap();
    exe.ancestors().find(|p| p.file_name().is_some_and(|n| n == "debug" || n == "release")).expect("Profilordner").to_path_buf()
}

/// Worker und Prüf-Plugin bauen (eigene Pakete, `cargo test` baut sie nicht von selbst) und als `.clap` ablegen.
fn artifacts() -> (PathBuf, PathBuf) {
    static BUILD: Once = Once::new();
    let dir = target().join("clap-test");
    let plugin = dir.join("omp-test.clap");
    BUILD.call_once(|| {
        let mut build = Command::new(env!("CARGO"));
        build.args(["build", "-p", "omp-plugin-worker", "-p", "omp-clap-testplugin"]);
        if target().ends_with("release") {
            build.arg("--release");
        }
        assert!(build.status().unwrap().success());
        std::fs::create_dir_all(&dir).unwrap();
        let tmp = dir.join(format!("new-{}", std::process::id()));
        std::fs::copy(target().join("libomp_clap_testplugin.so"), &tmp).unwrap();
        std::fs::rename(&tmp, &plugin).unwrap();
    });
    (target().join("omp-plugin-worker"), plugin)
}

fn bwrap_works() -> bool {
    Command::new("bwrap").args(["--unshare-all", "--ro-bind", "/", "/", "true"]).output().is_ok_and(|o| o.status.success())
}

fn launch() -> Launch {
    let sandbox = bwrap_works();
    if !sandbox {
        eprintln!("bubblewrap nicht nutzbar: Prüfung ohne Abschottung");
    }
    Launch { worker: artifacts().0, sandbox }
}

fn slot(id: &str, params: &[(u32, f64)]) -> SlotSpec {
    SlotSpec { path: artifacts().1.to_string_lossy().into_owned(), id: id.into(), params: params.iter().copied().collect(), ..Default::default() }
}

fn start(channels: usize, slots: Vec<SlotSpec>) -> (Worker, Response) {
    let plugin = artifacts().1;
    let mut w = Worker::spawn(&launch(), &[plugin.parent().unwrap().to_path_buf()], channels).unwrap();
    let r = w.request(&Request::Load { slots }, WAIT).unwrap();
    assert!(r.error.is_empty(), "{}", r.error);
    (w, r)
}

fn link(w: &Worker, r: &Response) -> Option<(Arc<omp_plugin_ipc::shm::Shm>, usize)> {
    Some((w.shm.clone(), r.slots.iter().map(|s| s.latency as usize).sum()))
}

fn signal(channel: usize, i: u64) -> f32 {
    ((i + 37 * channel as u64) % 1000) as f32 / 2048.0 + 1.0 / 4096.0
}

struct Rig {
    proc: PluginProc,
    stats: Arc<Stats>,
    pos: u64,
    channels: usize,
}

impl Rig {
    fn new(channels: usize) -> Self {
        let stats = Arc::new(Stats::default());
        let mut proc = PluginProc::new(RESERVE, channels, stats.clone());
        proc.set_wait(Duration::from_secs(2));
        Rig { proc, stats, pos: 0, channels }
    }

    /// Rechnet `blocks` Blöcke und zählt Samples, die von `gain(Kanal) × Eingang vor RESERVE` abweichen.
    fn run(&mut self, blocks: usize, gain: impl Fn(usize) -> f32) -> usize {
        let mut wrong = 0;
        let mut out = vec![vec![0.0f32; BLOCK]; self.channels];
        for _ in 0..blocks {
            let channels = (0..self.channels).map(|c| (0..BLOCK as u64).map(|n| signal(c, self.pos + n)).collect()).collect();
            self.proc.process(&[InBlock { present: true, channels }], &mut out);
            for (c, ch) in out.iter().enumerate() {
                for (n, &v) in ch.iter().enumerate() {
                    let at = (self.pos + n as u64).checked_sub(RESERVE as u64);
                    let want = at.map_or(0.0, |i| signal(c, i) * gain(c));
                    if (v - want).abs() > if gain(c) == 1.0 { 0.0 } else { 1e-6 } {
                        wrong += 1;
                    }
                }
            }
            self.pos += BLOCK as u64;
        }
        wrong
    }
}

#[test]
fn every_sample_stays_in_place_for_any_latency() {
    for latency in [0u32, 64, 1000, (RESERVE - BLOCK) as u32] {
        let (w, r) = start(2, vec![slot("omp.test.delay", &[(0, latency as f64)]), slot("omp.test.gain", &[])]);
        assert_eq!(r.slots[0].latency, latency);
        let mut rig = Rig::new(2);
        rig.proc.set_link(link(&w, &r));
        assert_eq!(rig.run(60, |_| 1.0), 0, "Latenz {latency}");
        assert_eq!(rig.stats.misses.load(Relaxed), 0, "Latenz {latency}");
    }
}

#[test]
fn worker_can_come_and_go_without_a_time_jump() {
    let (w, r) = start(2, vec![slot("omp.test.delay", &[(0, 300.0)])]);
    let mut rig = Rig::new(2);
    assert_eq!(rig.run(10, |_| 1.0), 0, "ohne Worker");
    rig.proc.set_link(link(&w, &r));
    assert_eq!(rig.run(20, |_| 1.0), 0, "Worker zugeschaltet");
    drop(w);
    assert_eq!(rig.run(5, |_| 1.0), 0, "Worker weg, Verbindung noch da");
    rig.proc.set_link(None);
    assert_eq!(rig.run(20, |_| 1.0), 0, "Verbindung abgebaut");
}

#[test]
fn crash_and_hang_leave_the_dry_signal_in_time() {
    for fault in [1.0, 2.0] {
        let (mut w, r) = start(2, vec![slot("omp.test.fault", &[])]);
        let mut rig = Rig::new(2);
        rig.proc.set_link(link(&w, &r));
        assert_eq!(rig.run(20, |_| 1.0), 0);
        rig.proc.set_wait(Duration::from_millis(8));
        w.request(&Request::Set { slot: 0, param: 0, value: fault }, WAIT).unwrap();
        let started = std::time::Instant::now();
        assert_eq!(rig.run(20, |_| 1.0), 0, "Störfall {fault}");
        assert!(started.elapsed() < Duration::from_millis(20 * 10 + 200), "Aufrufer blockiert: {:?}", started.elapsed());
        assert!(rig.stats.misses.load(Relaxed) >= 15);
        if fault == 1.0 {
            // bwrap reicht das Ende erst nach dem Aufräumen weiter.
            let until = std::time::Instant::now() + Duration::from_secs(5);
            while w.exited().is_none() {
                assert!(std::time::Instant::now() < until, "Absturz nicht bemerkt");
                std::thread::sleep(Duration::from_millis(20));
            }
        }
    }
}

#[test]
fn invalid_values_become_silence() {
    let (w, r) = start(2, vec![slot("omp.test.fault", &[(0, 3.0)])]);
    let mut rig = Rig::new(2);
    rig.proc.set_link(link(&w, &r));
    rig.run(RESERVE / BLOCK + 2, |_| 1.0);
    assert_eq!(rig.run(10, |_| 0.0), 0);
    assert!(rig.stats.bad_values.load(Relaxed) > 0);
}

#[test]
fn gain_bypass_and_state() {
    let gain = 10f32.powf(-6.0 / 20.0);
    let (mut w, r) = start(2, vec![slot("omp.test.gain", &[(0, -6.0)])]);
    assert_eq!(r.slots[0].params[0].name, "Gain");
    let mut rig = Rig::new(2);
    rig.proc.set_link(link(&w, &r));
    rig.run(20, |_| gain);
    assert_eq!(rig.run(10, |_| gain), 0);
    let poll = w.request(&Request::Poll, WAIT).unwrap().poll;
    assert_eq!(poll[0].values[&0], (-6.0, "-6.0 dB".to_string()));
    w.request(&Request::Set { slot: 0, param: 0, value: 0.0 }, WAIT).unwrap();
    rig.run(10, |_| 1.0);
    let poll = w.request(&Request::Poll, WAIT).unwrap().poll;
    assert!(poll[0].changed);
    let blob = poll[0].blob.clone().unwrap();
    assert!(!w.request(&Request::Poll, WAIT).unwrap().poll[0].changed, "ohne Änderung kein neuer Zustand");

    // Zustand in einen neuen Worker: gleicher Wert ohne Parameterliste.
    let (mut again, r) = start(2, vec![SlotSpec { blob: Some(blob), ..slot("omp.test.gain", &[]) }]);
    assert!(r.slots[0].loaded);
    let mut rig = Rig::new(2);
    rig.proc.set_link(link(&again, &r));
    assert_eq!(rig.run(20, |_| 1.0), 0);
    assert_eq!(again.request(&Request::Poll, WAIT).unwrap().poll[0].values[&0].0, 0.0);

    again.request(&Request::Set { slot: 0, param: 0, value: -6.0 }, WAIT).unwrap();
    again.request(&Request::Bypass { slot: 0, on: true }, WAIT).unwrap();
    rig.run(20, |_| 1.0);
    assert_eq!(rig.run(10, |_| 1.0), 0, "Platz umgangen");
}

#[test]
fn mono_plugin_runs_per_channel_and_skips_the_lfe() {
    let gain = 10f32.powf(-6.0 / 20.0);
    let (w, r) = start(6, vec![slot("omp.test.mono", &[(0, -6.0)])]);
    assert_eq!(r.slots[0].mode, "perChannel");
    let mut rig = Rig::new(6);
    rig.proc.set_link(link(&w, &r));
    let want = move |c| if c == 3 { 1.0 } else { gain };
    rig.run(20, want);
    assert_eq!(rig.run(10, want), 0);
}

#[test]
fn latency_change_asks_for_a_restart_and_bypass_stops_a_faulty_plugin() {
    let (mut w, r) = start(2, vec![slot("omp.test.delay", &[]), slot("omp.test.fault", &[])]);
    let mut rig = Rig::new(2);
    rig.proc.set_link(link(&w, &r));
    w.request(&Request::Bypass { slot: 1, on: true }, WAIT).unwrap();
    rig.run(10, |_| 1.0);
    w.request(&Request::Set { slot: 1, param: 0, value: 1.0 }, WAIT).unwrap();
    assert_eq!(rig.run(10, |_| 1.0), 0, "umgangenes Störfall-Plugin darf nicht rechnen");
    w.request(&Request::Set { slot: 0, param: 0, value: 300.0 }, WAIT).unwrap();
    rig.run(5, |_| 1.0);
    let answer = w.request(&Request::Poll, WAIT).unwrap();
    assert!(answer.restart && w.exited().is_none());
    let blob = answer.poll[0].blob.clone();
    let (_, r) = start(2, vec![SlotSpec { blob, ..slot("omp.test.delay", &[]) }]);
    assert_eq!(r.slots[0].latency, 300);
}

#[test]
fn factory_presets_are_listed_and_loaded() {
    let (mut w, r) = start(2, vec![slot("omp.test.gain", &[]), slot("omp.test.delay", &[])]);
    assert_eq!(r.slots[0].presets, ["Leise", "Neutral"]);
    assert!(r.slots[1].presets.is_empty(), "ohne preset-load wird nichts angeboten");
    let mut rig = Rig::new(2);
    rig.proc.set_link(link(&w, &r));
    assert!(w.request(&Request::Preset { slot: 0, index: 0 }, WAIT).unwrap().error.is_empty());
    rig.run(12, |_| 0.1);
    assert_eq!(rig.run(5, |_| 0.1), 0, "Preset „Leise“ = -20 dB");
    let poll = w.request(&Request::Poll, WAIT).unwrap().poll;
    assert!(poll[0].changed && poll[0].blob.is_some());
    assert!(!w.request(&Request::Preset { slot: 0, index: 7 }, WAIT).unwrap().error.is_empty());
}

#[test]
fn unknown_plugin_passes_through_with_reason() {
    let (w, r) = start(2, vec![slot("nope", &[]), SlotSpec::default()]);
    assert!(!r.slots[0].loaded && !r.slots[0].error.is_empty());
    let mut rig = Rig::new(2);
    rig.proc.set_link(link(&w, &r));
    assert_eq!(rig.run(20, |_| 1.0), 0);
}

#[test]
fn scan_lists_plugins_and_survives_a_broken_file() {
    let plugin = artifacts().1;
    let found = scan(&launch(), &plugin, WAIT).unwrap();
    assert!(found.iter().any(|f| f.id == "omp.test.delay"));
    let broken = plugin.with_file_name("broken.clap");
    std::fs::write(&broken, b"not a library").unwrap();
    assert!(scan(&launch(), &broken, WAIT).is_err());
    let policy = Policy { dirs: vec![plugin.parent().unwrap().into()], approvals: plugin.with_file_name("approved.json"), required: false };
    let entries = policy.scan_all(&launch());
    assert!(entries.iter().any(|e| e.id == "omp.test.gain"));
    assert!(entries.iter().any(|e| e.name == "broken" && !e.error.is_empty()));
    std::fs::remove_file(broken).unwrap();
}

#[test]
fn sandbox_hides_home_network_and_system_files() {
    if !bwrap_works() {
        eprintln!("übersprungen: bubblewrap nicht nutzbar");
        return;
    }
    let mut args = bwrap_args(std::path::Path::new("/usr/bin/dash"), &[]);
    let script = "test -e /etc/passwd && exit 1; test -e /dev/shm/omp-mxl && exit 2; test -e /home && exit 3; \
                  touch /usr/x 2>/dev/null && exit 4; test \"$(ls /sys/class/net 2>/dev/null | grep -v '^lo$')\" && exit 5; \
                  test \"$(grep -c : /proc/net/dev)\" -le 1 || exit 6; env | grep -q OMP_ && exit 7; exit 0";
    args.extend(["-c".to_string(), script.to_string()]);
    let status = Command::new("bwrap").args(args).env("OMP_SECRET", "x").status().unwrap();
    assert_eq!(status.code(), Some(0));
}

/// Prüfung mit **echten** Plugins, nur von Hand: `OMP_REAL_PLUGINS="datei|id;datei|id" cargo test -p omp-plugin-host
/// -- --ignored real_plugins`. Jeder Kanal bekommt einen eigenen Ton; er muss auf demselben Kanal wieder herauskommen.
#[test]
#[ignore = "braucht installierte Plugins (OMP_REAL_PLUGINS)"]
fn real_plugins_keep_every_channel_in_place() {
    let list = std::env::var("OMP_REAL_PLUGINS").expect("OMP_REAL_PLUGINS setzen");
    let tone = |channel: usize, i: u64| (i as f32 * std::f32::consts::TAU * (300.0 + 170.0 * channel as f32) / 48_000.0).sin() * 0.1;
    // Amplitude bei der Frequenz eines Kanals (Goertzel).
    let level = |data: &[f32], channel: usize| {
        let w = std::f64::consts::TAU * (300.0 + 170.0 * channel as f64) / 48_000.0;
        let (mut re, mut im) = (0.0f64, 0.0f64);
        for (n, &x) in data.iter().enumerate() {
            re += f64::from(x) * (w * n as f64).cos();
            im += f64::from(x) * (w * n as f64).sin();
        }
        2.0 * (re * re + im * im).sqrt() / data.len() as f64
    };
    let mut failed = Vec::new();
    for item in list.split(';').filter(|s| !s.is_empty()) {
        let (file, id) = item.split_once('|').expect("datei|id");
        for channels in [2usize, 6, 12] {
            let dirs = [PathBuf::from(file).parent().unwrap().to_path_buf()];
            let mut w = Worker::spawn(&launch(), &dirs, channels).unwrap();
            let spec = SlotSpec { path: file.into(), id: id.into(), ..Default::default() };
            let r = w.request(&Request::Load { slots: vec![spec] }, WAIT).unwrap();
            let info = &r.slots[0];
            if !info.loaded {
                failed.push(format!("{file} {channels}: {}", info.error));
                continue;
            }
            let mut proc = PluginProc::new(RESERVE, channels, Arc::new(Stats::default()));
            proc.set_wait(Duration::from_secs(2));
            proc.set_link(link(&w, &r));
            let mut out = vec![vec![0.0f32; BLOCK]; channels];
            let mut heard = vec![Vec::new(); channels];
            for block in 0..300u64 {
                let input = (0..channels).map(|c| (0..BLOCK as u64).map(|n| tone(c, block * BLOCK as u64 + n)).collect()).collect();
                proc.process(&[InBlock { present: true, channels: input }], &mut out);
                if block >= 200 {
                    heard.iter_mut().zip(&out).for_each(|(h, o)| h.extend_from_slice(o));
                }
            }
            let mut levels = Vec::new();
            for (c, h) in heard.iter().enumerate() {
                let own = level(h, c);
                let other = (0..channels).filter(|&o| o != c).map(|o| level(h, o)).fold(0.0f64, f64::max);
                levels.push((own * 1000.0).round() / 10.0);
                if !h.iter().all(|x| x.is_finite()) || own < 0.01 || own < other * 1.5 {
                    failed.push(format!("{file} {channels} Kanäle, Kanal {c}: eigener Pegel {own:.4}, fremder {other:.4}"));
                }
            }
            eprintln!("{} {channels:2} Kanäle {:10} Latenz {:5} Pegel je Kanal (% von 1): {levels:?}", PathBuf::from(file).file_name().unwrap().to_string_lossy(), info.mode, info.latency);
            assert!(w.exited().is_none());
        }
    }
    assert!(failed.is_empty(), "{failed:#?}");
}

/// Werkspresets fremder Plugins: was nach der Wahl gesichert wird, muss in einem frischen Prozess dieselben Werte ergeben.
/// Von Hand mit `OMP_REAL_PLUGINS` wie oben.
#[test]
#[ignore]
fn real_factory_presets_survive_a_reload() {
    let list = std::env::var("OMP_REAL_PLUGINS").expect("OMP_REAL_PLUGINS setzen");
    let mut failed = Vec::new();
    for item in list.split(';').filter(|s| !s.is_empty()) {
        let (file, id) = item.split_once('|').expect("datei|id");
        let name = PathBuf::from(file).file_name().unwrap().to_string_lossy().into_owned();
        let dirs = [PathBuf::from(file).parent().unwrap().to_path_buf()];
        let load = |state: Option<String>| {
            let mut w = Worker::spawn(&launch(), &dirs, 2).unwrap();
            let spec = SlotSpec { path: file.into(), id: id.into(), blob: state, ..Default::default() };
            let r = w.request(&Request::Load { slots: vec![spec] }, WAIT).unwrap();
            assert!(r.slots[0].loaded, "{name}: {}", r.slots[0].error);
            (w, r)
        };
        let (mut w, r) = load(None);
        let presets = r.slots[0].presets.clone();
        let mut differs = 0;
        for index in 0..presets.len().min(8) {
            let answer = w.request(&Request::Preset { slot: 0, index }, WAIT).unwrap();
            assert!(answer.error.is_empty(), "{name}: {}", answer.error);
            let saved = w.request(&Request::Poll, WAIT).unwrap().poll.remove(0);
            let (mut fresh, _) = load(saved.blob.clone());
            let again = fresh.request(&Request::Poll, WAIT).unwrap().poll.remove(0);
            let wrong: Vec<_> = saved.values.iter().filter(|(k, v)| again.values.get(k).is_none_or(|a| (a.0 - v.0).abs() > 1e-3)).map(|(k, v)| (*k, v.0, again.values.get(k).map(|a| a.0))).collect();
            if !wrong.is_empty() {
                differs += 1;
                failed.push(format!("{name} „{}“ (Zustand: {}): {:?}", presets[index], saved.blob.is_some(), &wrong[..wrong.len().min(4)]));
            }
        }
        eprintln!("{name}: {} Presets, abweichend nach Neuladen: {differs}", presets.len());
    }
    assert!(failed.is_empty(), "{failed:#?}");
}
