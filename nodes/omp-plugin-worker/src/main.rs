//! omp-plugin-worker: lädt die Plugins **einer** Kette in einem eigenen Prozess (vom Node in bubblewrap gestartet) —
//! stürzt fremder Code ab, trifft es nur diesen Prozess. `--scan <datei>` listet die Plugins einer Datei als JSON.
//! Sonst: gemeinsamer Speicher auf Deskriptor 3, Steuerkanal auf Deskriptor 4.

mod chain;
mod clap;
mod format;
mod lv2;
mod presets;
mod vst3host;

use std::io::{BufRead, BufReader, Write};
use std::os::fd::{FromRawFd, OwnedFd};
use std::os::unix::net::UnixStream;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use base64::Engine as _;
use base64::engine::general_purpose::STANDARD;
use omp_plugin_ipc::proto::{Request, Response};
use omp_plugin_ipc::shm::Shm;
use omp_plugin_ipc::{BLOCK, CONTROL_FD, MAX_CHAIN, SHM_FD};

use chain::Slot;

type Chain = Arc<Mutex<Vec<Slot>>>;

fn main() {
    let args: Vec<String> = std::env::args().collect();
    if args.get(1).map(String::as_str) == Some("--scan") {
        let path = args.get(2).cloned().unwrap_or_default();
        match format::open(&path) {
            Ok(lib) => println!("{}", serde_json::to_string(&lib.list()).unwrap_or_default()),
            Err(e) => {
                eprintln!("{e}");
                std::process::exit(1);
            }
        }
        return;
    }
    if let Err(e) = run() {
        eprintln!("omp-plugin-worker: {e}");
        std::process::exit(1);
    }
}

fn limits() {
    // Speichergrenze für das Plugin; Endlosschleifen mit Echtzeitpriorität beendet der Kernel nach 200 ms.
    let memory = libc::rlimit { rlim_cur: 4 << 30, rlim_max: 4 << 30 };
    let rt = libc::rlimit { rlim_cur: 200_000, rlim_max: 200_000 };
    // Kein Speicherabbild: es verzögert den Neustart nach einem Absturz um Sekunden.
    let core = libc::rlimit { rlim_cur: 0, rlim_max: 0 };
    unsafe {
        libc::setrlimit(libc::RLIMIT_CORE, &core);
        libc::setrlimit(libc::RLIMIT_AS, &memory);
        libc::setrlimit(libc::RLIMIT_RTTIME, &rt);
    }
}

fn audio_thread_setup() {
    clap::mark_audio_thread();
    let param = libc::sched_param { sched_priority: 5 };
    // Ohne Recht bleibt es bei normaler Priorität.
    unsafe { libc::sched_setscheduler(0, libc::SCHED_FIFO, &param) };
    // Denormalzahlen auf null (sonst können ausklingende Filter die Rechenzeit vervielfachen).
    #[cfg(target_arch = "x86_64")]
    unsafe {
        let mut csr: u32 = 0;
        std::arch::asm!("stmxcsr [{}]", in(reg) &mut csr);
        csr |= 0x8040;
        std::arch::asm!("ldmxcsr [{}]", in(reg) &csr);
    }
}

fn run() -> Result<(), String> {
    limits();
    let shm = Shm::attach(unsafe { OwnedFd::from_raw_fd(SHM_FD) }).map_err(|e| e.to_string())?;
    let mut control = unsafe { UnixStream::from_raw_fd(CONTROL_FD) };
    let mut lines = BufReader::new(control.try_clone().map_err(|e| e.to_string())?);
    control.set_read_timeout(Some(Duration::from_millis(50))).map_err(|e| e.to_string())?;
    let channels = shm.channels();
    let chain: Chain = Arc::default();
    let running = Arc::new(AtomicBool::new(true));
    let audio = {
        let (chain, running) = (chain.clone(), running.clone());
        std::thread::spawn(move || {
            audio_thread_setup();
            let mut block = vec![vec![0.0f32; BLOCK]; channels];
            let mut scratch = block.clone();
            let mut last = 0u32;
            while running.load(Ordering::Relaxed) {
                let Some(req) = shm.wait_request(last, Duration::from_millis(100)) else { continue };
                // Höchstens sechs Blöcke nachholen (der Node holt nie mehr als drei zurückliegende ab), ältere sind verspätet.
                let from = if req.wrapping_sub(last) > 6 { req } else { last.wrapping_add(1) };
                let mut seq = from;
                loop {
                    if shm.read_input(seq, &mut block) {
                        if let Ok(mut slots) = chain.lock() {
                            for slot in slots.iter_mut() {
                                slot.process(&mut block, &mut scratch);
                            }
                        }
                        shm.complete(seq, &block);
                    }
                    if seq == req {
                        break;
                    }
                    seq = seq.wrapping_add(1);
                }
                last = req;
            }
        })
    };

    let mut line = String::new();
    loop {
        match lines.read_line(&mut line) {
            Ok(0) => break,
            Ok(_) => {
                let response = match serde_json::from_str::<Request>(&line) {
                    Ok(r) => handle(r, &chain, channels),
                    Err(e) => Response { error: e.to_string(), ..Default::default() },
                };
                line.clear();
                let mut out = serde_json::to_vec(&response).map_err(|e| e.to_string())?;
                out.push(b'\n');
                control.write_all(&out).map_err(|e| e.to_string())?;
            }
            // Zeitgrenze: angefangene Zeile behalten und weiterlesen.
            Err(e) if matches!(e.kind(), std::io::ErrorKind::WouldBlock | std::io::ErrorKind::TimedOut) => {}
            Err(e) => return Err(e.to_string()),
        }
        if let Ok(mut slots) = chain.lock() {
            for slot in slots.iter_mut() {
                if slot.flags.callback.swap(false, Ordering::AcqRel) {
                    slot.instances.iter_mut().for_each(|(i, _)| i.on_main_thread());
                }
            }
        }
    }
    running.store(false, Ordering::Relaxed);
    let _ = audio.join();
    Ok(())
}

fn handle(request: Request, chain: &Chain, channels: usize) -> Response {
    match request {
        Request::Load { slots } => {
            let loaded: Vec<Slot> = slots.iter().take(MAX_CHAIN).map(|s| Slot::load(s, channels)).collect();
            let info = loaded.iter().map(|s| s.info.clone()).collect();
            if let Ok(mut c) = chain.lock() {
                *c = loaded;
            }
            Response { slots: info, ..Default::default() }
        }
        Request::Set { slot, param, value } => {
            if let Ok(mut c) = chain.lock()
                && let Some(s) = c.get_mut(slot)
            {
                s.pending.retain(|e| e.id != param);
                s.pending.push(format::ParamEvent { id: param, value });
                s.instances.iter_mut().for_each(|(i, _)| i.notify(format::ParamEvent { id: param, value }));
                s.apply_if_idle();
                s.flags.dirty.store(true, Ordering::Release);
            }
            Response::default()
        }
        Request::Bypass { slot, on } => {
            if let Ok(mut c) = chain.lock()
                && let Some(s) = c.get_mut(slot)
            {
                s.bypass = on;
            }
            Response::default()
        }
        Request::Import { slot, name, data } => {
            let bytes = STANDARD.decode(&data).map_err(|_| "Datei nicht lesbar".to_string());
            let error = match (bytes, chain.lock()) {
                (Ok(bytes), Ok(mut c)) => c.get_mut(slot).ok_or_else(|| "Platz gibt es nicht".to_string()).and_then(|s| s.import(&name, &bytes)).err().unwrap_or_default(),
                (Err(e), _) => e,
                _ => "Kette nicht erreichbar".into(),
            };
            Response { error, ..Default::default() }
        }
        Request::Preset { slot, index } => {
            let error = match chain.lock() {
                Ok(mut c) => c.get_mut(slot).ok_or_else(|| "Platz gibt es nicht".to_string()).and_then(|s| s.select_preset(index)).err().unwrap_or_default(),
                Err(_) => "Kette nicht erreichbar".into(),
            };
            Response { error, ..Default::default() }
        }
        Request::Poll => {
            let Ok(mut c) = chain.lock() else { return Response::default() };
            // Erst abfragen, wenn ein anstehender Wert auch angekommen ist, sonst steht der alte Stand im Zustand.
            let poll = c.iter_mut().map(|s| if s.pending.is_empty() { s.poll() } else { Default::default() }).collect();
            let restart = c.iter().any(|s| s.flags.restart.swap(false, Ordering::AcqRel));
            Response { poll, restart, ..Default::default() }
        }
    }
}
