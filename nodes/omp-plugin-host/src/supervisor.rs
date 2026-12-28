//! Ein Thread, der den Worker-Prozess führt: starten, Kette laden, abfragen, nach Absturz oder Hänger neu starten.
//! Während dessen läuft der Ton unbearbeitet und zeitrichtig weiter.

use std::collections::BTreeMap;
use std::path::PathBuf;
use std::sync::atomic::Ordering::Relaxed;
use std::sync::mpsc::{Receiver, RecvTimeoutError};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use omp_mediaio::rawproc::RawProc;
use omp_plugin_host::catalog::Policy;
use omp_plugin_host::link::{Launch, Worker};
use omp_plugin_host::proc::{PluginProc, Stats};
use omp_plugin_host::settings::{Settings, channel_names};
use omp_plugin_ipc::proto::{Request, SlotInfo};
use tokio::sync::mpsc::UnboundedSender;

pub type Engine = Arc<Mutex<Option<Arc<RawProc<PluginProc>>>>>;

pub enum Cmd {
    /// Kette, Layout oder Reserve geändert: Worker neu aufbauen.
    Rebuild,
    Set { uid: u64, param: u32, value: f64 },
    Bypass { uid: u64, on: bool },
    /// Nach wiederholten Abstürzen wieder zulassen.
    Release,
    /// Preset in ein geladenes Plugin.
    Preset { uid: u64, source: PresetSource, reply: std::sync::mpsc::Sender<Result<(), String>> },
}

pub enum PresetSource {
    /// Presetdatei, Base64.
    File { name: String, data: String },
    /// Stelle in den Werkspresets des Plugins.
    Factory(usize),
}

#[derive(Clone, Default)]
pub struct SlotRuntime {
    pub uid: u64,
    pub info: SlotInfo,
    pub values: BTreeMap<u32, (f64, String)>,
}

#[derive(Default)]
pub struct Runtime {
    /// `empty`, `starting`, `running`, `crashed`, `held`, `error`.
    pub phase: &'static str,
    pub error: String,
    pub slots: Vec<SlotRuntime>,
    pub latency: u32,
    pub crashes: u64,
}

pub struct Supervisor {
    pub launch: Launch,
    pub policy: Policy,
    pub settings: Arc<Mutex<Settings>>,
    pub runtime: Arc<Mutex<Runtime>>,
    pub engine: Engine,
    pub stats: Arc<Stats>,
    pub alerts: UnboundedSender<String>,
}

const LOAD_TIMEOUT: Duration = Duration::from_secs(20);
const ASK_TIMEOUT: Duration = Duration::from_secs(3);
/// Nach so vielen Abstürzen in zehn Minuten bleibt die Kette umgangen.
const MAX_CRASHES: usize = 5;

struct Active {
    worker: Worker,
    /// Plätze in Reihenfolge des Workers.
    uids: Vec<u64>,
}

impl Supervisor {
    pub fn run(self, rx: Receiver<Cmd>) {
        let mut active: Option<Active> = None;
        let mut crashes: Vec<Instant> = Vec::new();
        let mut retry: Option<Instant> = None;
        let mut held = false;
        let mut last_poll = Instant::now();
        let mut window = (Instant::now(), 0u64);
        // Beim Zusammenfassen mehrerer Neuaufbauten zurückgestellter Befehl.
        let mut held_back: Option<Cmd> = None;
        loop {
            let mut cmd = match held_back.take() {
                Some(c) => Some(c),
                None => match rx.recv_timeout(Duration::from_millis(100)) {
                    Ok(c) => Some(c),
                    Err(RecvTimeoutError::Timeout) => None,
                    Err(RecvTimeoutError::Disconnected) => return,
                },
            };
            // Mehrere Änderungen kurz hintereinander: nur einmal neu aufbauen.
            while matches!(cmd, Some(Cmd::Rebuild)) {
                match rx.try_recv() {
                    Ok(Cmd::Rebuild) => {}
                    Ok(other) => {
                        held_back = Some(other);
                        break;
                    }
                    Err(_) => break,
                }
                cmd = Some(Cmd::Rebuild);
            }
            let mut rebuild = false;
            match cmd {
                Some(Cmd::Rebuild) => rebuild = true,
                Some(Cmd::Release) => {
                    crashes.clear();
                    held = false;
                    rebuild = true;
                }
                Some(Cmd::Set { uid, param, value }) => {
                    if let Some(a) = &mut active
                        && let Some(slot) = a.uids.iter().position(|&u| u == uid)
                    {
                        self.remember(uid, param, value);
                        if let Err(e) = a.worker.request(&Request::Set { slot, param, value }, ASK_TIMEOUT) {
                            eprintln!("omp-plugin-host: {e}");
                        }
                    }
                }
                Some(Cmd::Preset { uid, source, reply }) => {
                    let result = match &mut active {
                        Some(a) => match a.uids.iter().position(|&u| u == uid) {
                            Some(slot) => {
                                let request = match source {
                                    PresetSource::File { name, data } => Request::Import { slot, name, data },
                                    PresetSource::Factory(index) => Request::Preset { slot, index },
                                };
                                a.worker.request(&request, LOAD_TIMEOUT).and_then(|r| if r.error.is_empty() { Ok(()) } else { Err(r.error) })
                            }
                            None => Err("Plugin ist nicht geladen".into()),
                        },
                        None => Err("Plugin-Prozess läuft nicht".into()),
                    };
                    if result.is_ok() {
                        // Das Preset ersetzt alle vorher eingestellten Werte.
                        if let Some(e) = self.settings.lock().expect("lock poisoned").chain.iter_mut().find(|e| e.uid == uid) {
                            e.params.clear();
                            e.unsaved.clear();
                        }
                    }
                    let _ = reply.send(result);
                }
                Some(Cmd::Bypass { uid, on }) => {
                    if let Some(a) = &mut active
                        && let Some(slot) = a.uids.iter().position(|&u| u == uid)
                    {
                        let _ = a.worker.request(&Request::Bypass { slot, on }, ASK_TIMEOUT);
                    }
                }
                None => {}
            }

            if rebuild {
                // Letzte Änderungen abholen, bevor der alte Worker geht.
                if let Some(a) = &mut active {
                    let _ = self.poll(a);
                }
                self.detach();
                active = None;
                retry = None;
                if !held {
                    active = self.start(&mut retry, &mut crashes, &mut held);
                    window = (Instant::now(), self.stats.misses.load(Relaxed));
                }
                continue;
            }

            if retry.is_some_and(|t| Instant::now() >= t) {
                retry = None;
                active = self.start(&mut retry, &mut crashes, &mut held);
                window = (Instant::now(), self.stats.misses.load(Relaxed));
            }

            let Some(a) = &mut active else { continue };
            let mut failure = a.worker.exited().map(|s| format!("Plugin-Prozess beendet ({s})"));
            // Hänger: viele verpasste Blöcke in Folge (der Ton läuft dabei unbearbeitet weiter).
            let misses = self.stats.misses.load(Relaxed);
            if window.0.elapsed() >= Duration::from_secs(2) {
                if failure.is_none() && misses.saturating_sub(window.1) > 100 {
                    failure = Some("Plugin-Prozess rechnet nicht mehr rechtzeitig".into());
                }
                window = (Instant::now(), misses);
            }
            if failure.is_none() && last_poll.elapsed() >= Duration::from_millis(500) {
                last_poll = Instant::now();
                match self.poll(a) {
                    Ok(true) => {
                        self.detach();
                        active = self.start(&mut retry, &mut crashes, &mut held);
                        continue;
                    }
                    Ok(false) => {}
                    Err(e) => failure = Some(e),
                }
            }
            if let Some(reason) = failure {
                self.detach();
                active = None;
                self.crashed(&reason, &mut retry, &mut crashes, &mut held);
            }
        }
    }

    fn detach(&self) {
        if let Some(e) = self.engine.lock().expect("lock poisoned").clone() {
            e.with(|p| p.set_link(None));
        }
    }

    fn crashed(&self, reason: &str, retry: &mut Option<Instant>, crashes: &mut Vec<Instant>, held: &mut bool) {
        eprintln!("omp-plugin-host: {reason}");
        crashes.retain(|t| t.elapsed() < Duration::from_secs(600));
        crashes.push(Instant::now());
        let mut r = self.runtime.lock().expect("lock poisoned");
        r.crashes += 1;
        if crashes.len() >= MAX_CRASHES {
            *held = true;
            r.phase = "held";
            r.error = format!("{reason}; nach {MAX_CRASHES} Ausfällen angehalten — Ton läuft unbearbeitet");
        } else {
            let wait = Duration::from_secs(1 << (crashes.len() - 1).min(3));
            *retry = Some(Instant::now() + wait);
            r.phase = "crashed";
            r.error = format!("{reason}; Neustart in {} s", wait.as_secs());
        }
        let _ = self.alerts.send(r.error.clone());
    }

    fn start(&self, retry: &mut Option<Instant>, crashes: &mut Vec<Instant>, held: &mut bool) -> Option<Active> {
        let settings = self.settings.lock().expect("lock poisoned").clone();
        let Some(engine) = self.engine.lock().expect("lock poisoned").clone() else { return None };
        let bypass = settings.bypass;
        engine.with(move |p| p.set_bypass(bypass));
        {
            let mut r = self.runtime.lock().expect("lock poisoned");
            r.phase = if settings.chain.is_empty() { "empty" } else { "starting" };
            r.error.clear();
            r.latency = 0;
            r.slots = settings.chain.iter().map(|e| SlotRuntime { uid: e.uid, ..Default::default() }).collect();
        }
        if settings.chain.is_empty() {
            return None;
        }
        let refused: Vec<Option<String>> = settings.chain.iter().map(|e| self.policy.check(&e.file).err()).collect();
        let dirs: Vec<PathBuf> = settings
            .chain
            .iter()
            .zip(&refused)
            .filter(|(_, r)| r.is_none())
            .filter_map(|(e, _)| PathBuf::from(&e.file).parent().map(PathBuf::from))
            .collect();
        let spawned = Worker::spawn(&self.launch, &dirs, channel_names(&settings.layout).len()).and_then(|mut worker| {
            let slots = settings.chain.iter().zip(&refused).map(|(e, r)| e.spec(r.is_some())).collect();
            worker.request(&Request::Load { slots }, LOAD_TIMEOUT).map(|answer| (worker, answer))
        });
        let (worker, answer) = match spawned {
            Ok(x) => x,
            Err(e) => {
                self.crashed(&e, retry, crashes, held);
                return None;
            }
        };
        let mut problems = Vec::new();
        let mut latency = 0u32;
        let mut r = self.runtime.lock().expect("lock poisoned");
        for (n, slot) in r.slots.iter_mut().enumerate() {
            slot.info = answer.slots.get(n).cloned().unwrap_or_default();
            if let Some(reason) = refused.get(n).cloned().flatten() {
                slot.info.error = reason;
            }
            if !slot.info.error.is_empty() {
                problems.push(format!("{}: {}", settings.chain[n].name, slot.info.error));
            }
            latency = latency.saturating_add(slot.info.latency);
        }
        r.latency = latency;
        let room = PluginProc::room(settings.reserve as usize) as u32;
        if latency > room {
            r.phase = "error";
            r.error = format!("Reserve zu klein: die Plugins brauchen {latency} Samples, möglich sind {room}. Reserve auf mindestens {} erhöhen.", latency + omp_plugin_ipc::BLOCK as u32);
            let _ = self.alerts.send(r.error.clone());
        } else {
            r.phase = "running";
            r.error = problems.join("; ");
            if !r.error.is_empty() {
                let _ = self.alerts.send(r.error.clone());
            }
            let shm = worker.shm.clone();
            engine.with(move |p| p.set_link(Some((shm, latency as usize))));
        }
        drop(r);
        Some(Active { worker, uids: settings.chain.iter().map(|e| e.uid).collect() })
    }

    fn remember(&self, uid: u64, param: u32, value: f64) {
        let mut s = self.settings.lock().expect("lock poisoned");
        if let Some(e) = s.chain.iter_mut().find(|e| e.uid == uid) {
            e.params.insert(param, value);
            e.unsaved.insert(param, value);
        }
    }

    /// Werte und geänderte Zustände übernehmen. `Ok(true)`: ein Plugin will neu gestartet werden.
    fn poll(&self, a: &mut Active) -> Result<bool, String> {
        let answer = a.worker.request(&Request::Poll, ASK_TIMEOUT)?;
        let mut settings = self.settings.lock().expect("lock poisoned");
        let mut runtime = self.runtime.lock().expect("lock poisoned");
        for (n, poll) in answer.poll.into_iter().enumerate() {
            let Some(&uid) = a.uids.get(n) else { break };
            if let Some(slot) = runtime.slots.iter_mut().find(|s| s.uid == uid)
                && !poll.values.is_empty()
            {
                slot.values = poll.values.clone();
            }
            if !poll.changed {
                continue;
            }
            let Some(entry) = settings.chain.iter_mut().find(|e| e.uid == uid) else { continue };
            entry.params = poll.values.iter().map(|(&k, v)| (k, v.0)).collect();
            if poll.blob.is_some() {
                entry.blob = poll.blob;
            }
            entry.unsaved.clear();
        }
        Ok(answer.restart)
    }
}
