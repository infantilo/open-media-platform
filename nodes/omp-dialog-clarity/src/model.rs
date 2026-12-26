//! Verbindung zum Rechenprozess `omp-dialog-worker` (Entwurf §6). Die Antwort auf einen Block wird erst beim nächsten
//! abgeholt (ein Block Reserve), sodass der Tonweg normalerweise nicht wartet, höchstens [`DEADLINE`]; fehlt sie dann noch,
//! läuft der Block ohne Modell. Ist das Modell wiederholt zu spät, ruht es eine Bewährungszeit lang
//! (ein Neustart hülfe bei Überlast nicht); hängt der Prozess oder endet er, wird er neu gestartet.

use std::collections::VecDeque;
use std::io::{Read, Write};
use std::path::PathBuf;
use std::process::{Child, Command, Stdio};
use std::sync::mpsc::{Receiver, RecvTimeoutError, SyncSender, TrySendError, sync_channel};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

const HOP: usize = 480;
/// So weit liegt die Schätzung hinter dem gerade gesendeten Block: drei Blöcke Modell, einer Reserve (40 ms).
pub const DELAY: usize = 4 * HOP;
const DEADLINE: Duration = Duration::from_millis(12);
const BACKOFF: [u64; 3] = [1, 5, 30];
const PROBATION: Duration = Duration::from_secs(10);
/// So viele verspätete Blöcke in einer Sekunde (10 %): Überlast, nicht nur ein Aussetzer.
const MANY: usize = 10;
/// So lange ohne jede Antwort: der Prozess hängt.
const HANG: Duration = Duration::from_secs(2);
/// Nach so langer Zeit ohne Neustart zählen frühere Ausfälle nicht mehr.
const FORGET: Duration = Duration::from_secs(300);

#[derive(Debug, Clone, Default)]
pub struct Status {
    /// `loading`, `ready`, `recovering`.
    pub state: &'static str,
    pub late: u64,
}

#[derive(Clone)]
pub struct ModelFiles {
    pub worker: PathBuf,
    pub model: PathBuf,
}

impl ModelFiles {
    /// `None`, wenn Modell oder Rechenprozess fehlen: dann arbeitet der Node ohne Modell (und ohne dessen Verzögerung).
    pub fn find(model: PathBuf) -> Option<Self> {
        let worker = std::env::current_exe().ok()?.with_file_name("omp-dialog-worker");
        (worker.is_file() && model.is_file()).then_some(Self { worker, model })
    }
}

struct Link {
    child: Child,
    requests: SyncSender<Vec<u8>>,
    replies: Receiver<(u64, Vec<f32>)>,
    ready_since: Option<Instant>,
    /// Folgenummer des letzten, noch nicht abgeholten Blocks.
    pending: Option<u64>,
}

impl Drop for Link {
    fn drop(&mut self) {
        let _ = self.child.kill();
        let _ = self.child.wait();
    }
}

fn spawn(files: &ModelFiles) -> std::io::Result<Link> {
    let mut child = Command::new(&files.worker).arg(&files.model).stdin(Stdio::piped()).stdout(Stdio::piped()).spawn()?;
    let (mut stdin, mut stdout) = (child.stdin.take().expect("piped"), child.stdout.take().expect("piped"));
    // Eigener Schreib-Thread: ein hängender Prozess darf den Tonweg nicht an einer vollen Leitung festhalten.
    let (requests, pending) = sync_channel::<Vec<u8>>(4);
    std::thread::spawn(move || {
        while let Ok(msg) = pending.recv() {
            if stdin.write_all(&msg).and_then(|_| stdin.flush()).is_err() {
                break;
            }
        }
    });
    let (sender, replies) = sync_channel(8);
    std::thread::spawn(move || {
        let mut msg = vec![0u8; 8 + HOP * 4];
        while stdout.read_exact(&mut msg).is_ok() {
            let seq = u64::from_le_bytes(msg[..8].try_into().expect("8"));
            let samples = msg[8..].chunks_exact(4).map(|b| f32::from_le_bytes(b.try_into().expect("4"))).collect();
            if sender.send((seq, samples)).is_err() {
                break;
            }
        }
    });
    Ok(Link { child, requests, replies, ready_since: None, pending: None })
}

pub struct Model {
    files: ModelFiles,
    link: Option<Link>,
    seq: u64,
    misses: VecDeque<Instant>,
    failures: usize,
    restart_at: Instant,
    /// Bis dahin wird die Antwort nicht benutzt (Bewährung).
    distrust_until: Instant,
    last_reply: Instant,
    status: Arc<Mutex<Status>>,
}

impl Model {
    pub fn new(files: ModelFiles, status: Arc<Mutex<Status>>) -> Self {
        status.lock().expect("lock poisoned").state = "loading";
        Self { files, link: None, seq: 0, misses: VecDeque::new(), failures: 0, restart_at: Instant::now(), distrust_until: Instant::now(), last_reply: Instant::now(), status }
    }

    fn set_state(&self, state: &'static str) {
        if let Ok(mut s) = self.status.try_lock() {
            s.state = state;
        }
    }

    fn fail(&mut self, why: &str) {
        eprintln!("omp-dialog-clarity: Modellprozess {why}; Neustart");
        self.link = None;
        self.misses.clear();
        self.restart_at = Instant::now() + Duration::from_secs(BACKOFF[self.failures.min(BACKOFF.len() - 1)]);
        self.failures += 1;
        self.set_state("recovering");
    }

    fn miss(&mut self) {
        if let Ok(mut s) = self.status.try_lock() {
            s.late += 1;
        }
        let now = Instant::now();
        self.misses.push_back(now);
        self.misses.retain(|t| now - *t < Duration::from_secs(1));
        if self.misses.len() >= MANY {
            self.distrust_until = now + PROBATION;
            self.set_state("recovering");
        }
        if now - self.last_reply > HANG {
            self.fail("antwortet nicht");
        }
    }

    /// Das Modell wird gerade nicht gebraucht: die nächste Schätzung darf nicht von einem alten Block stammen.
    pub fn idle(&mut self) {
        if let Some(link) = &mut self.link {
            link.pending = None;
        }
        self.last_reply = Instant::now();
    }

    /// Ein Block hinein; zurück kommt die Sprachschätzung, die [`DELAY`] Samples hinter ihm liegt.
    pub fn estimate(&mut self, block: &[f32]) -> Option<Vec<f32>> {
        if self.link.is_none() {
            if Instant::now() < self.restart_at {
                return None;
            }
            match spawn(&self.files) {
                Ok(link) => self.link = Some(link),
                Err(e) => self.fail(&format!("startet nicht ({e})")),
            }
        }
        let link = self.link.as_mut()?;
        if link.ready_since.is_none() {
            match link.replies.try_recv() {
                Ok((u64::MAX, _)) => {
                    let now = Instant::now();
                    link.ready_since = Some(now);
                    self.last_reply = now;
                    // Nach einem Ausfall erst nach der Bewährungszeit wieder benutzen.
                    if self.failures > 0 {
                        self.distrust_until = now + PROBATION;
                    }
                }
                Err(std::sync::mpsc::TryRecvError::Disconnected) => self.fail("beim Laden beendet"),
                _ => {}
            }
            return None;
        }
        self.seq += 1;
        let mut msg = Vec::with_capacity(8 + HOP * 4);
        msg.extend_from_slice(&self.seq.to_le_bytes());
        msg.extend(block.iter().flat_map(|v| v.to_le_bytes()));
        match link.requests.try_send(msg) {
            Ok(()) => {}
            Err(TrySendError::Full(_)) => {
                self.miss();
                return None;
            }
            Err(TrySendError::Disconnected(_)) => {
                self.fail("beendet");
                return None;
            }
        }
        let Some(wanted) = link.pending.replace(self.seq) else {
            return None;
        };
        let until = Instant::now() + DEADLINE;
        let reply = loop {
            match link.replies.recv_timeout(until.saturating_duration_since(Instant::now())) {
                Ok((seq, samples)) if seq == wanted => break Ok(samples),
                Ok(_) => {} // veraltete Antwort
                Err(e) => break Err(e),
            }
        };
        match reply {
            Ok(samples) => {
                let now = Instant::now();
                self.last_reply = now;
                if link.ready_since.is_some_and(|t| now - t > FORGET) {
                    self.failures = 0;
                }
                if now < self.distrust_until {
                    return None;
                }
                self.set_state("ready");
                samples.iter().all(|v| v.is_finite()).then_some(samples)
            }
            Err(RecvTimeoutError::Timeout) => {
                self.miss();
                None
            }
            Err(RecvTimeoutError::Disconnected) => {
                self.fail("beendet");
                None
            }
        }
    }
}
