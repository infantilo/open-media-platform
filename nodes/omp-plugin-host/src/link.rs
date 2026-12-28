//! Worker-Prozess starten (abgeschottet mit bubblewrap) und über den Steuerkanal ansprechen.

use std::io::{BufRead, BufReader, Read, Write};
use std::os::fd::AsRawFd;
use std::os::unix::net::UnixStream;
use std::os::unix::process::CommandExt;
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};
use std::sync::Arc;
use std::time::{Duration, Instant};

use omp_plugin_ipc::proto::{Found, Request, Response};
use omp_plugin_ipc::shm::Shm;
use omp_plugin_ipc::{CONTROL_FD, SHM_FD};

/// Wie der Worker gestartet wird.
#[derive(Clone, Debug)]
pub struct Launch {
    pub worker: PathBuf,
    /// `false` nur auf ausdrücklichen Wunsch des Administrators (`OMP_PLUGIN_SANDBOX=none`).
    pub sandbox: bool,
}

/// bubblewrap-Aufruf: kein Netz, keine Umgebung, keine Rechte, `/usr` und die Plugin-Ordner nur lesbar, sonst nichts
/// vom Rechner (kein `$HOME`, keine MXL-Domain, kein `/etc` außer dem Bibliotheks-Cache).
pub fn bwrap_args(worker: &Path, plugin_dirs: &[PathBuf]) -> Vec<String> {
    let mut a: Vec<String> =
        ["--unshare-all", "--die-with-parent", "--new-session", "--cap-drop", "ALL", "--clearenv", "--setenv", "HOME", "/tmp", "--ro-bind", "/usr", "/usr"].map(String::from).to_vec();
    for d in ["/bin", "/sbin", "/lib", "/lib64"] {
        match std::fs::read_link(d) {
            Ok(target) => a.extend(["--symlink".into(), target.to_string_lossy().into_owned(), d.into()]),
            Err(_) if Path::new(d).is_dir() => a.extend(["--ro-bind".into(), d.into(), d.into()]),
            Err(_) => {}
        }
    }
    for f in ["/etc/ld.so.cache", "/etc/ld.so.conf", "/etc/ld.so.conf.d", "/etc/alternatives"] {
        a.extend(["--ro-bind-try".into(), f.into(), f.into()]);
    }
    a.extend(["--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp"].map(String::from));
    let worker = worker.to_string_lossy().into_owned();
    a.extend(["--ro-bind".into(), worker.clone(), worker.clone()]);
    let mut dirs: Vec<&PathBuf> = plugin_dirs.iter().collect();
    dirs.sort();
    dirs.dedup();
    for d in dirs {
        let d = d.to_string_lossy().into_owned();
        a.extend(["--ro-bind-try".into(), d.clone(), d]);
    }
    a.push("--".into());
    a.push(worker);
    a
}

fn command(launch: &Launch, plugin_dirs: &[PathBuf]) -> Command {
    if launch.sandbox {
        let mut c = Command::new("bwrap");
        c.args(bwrap_args(&launch.worker, plugin_dirs));
        c
    } else {
        let mut c = Command::new(&launch.worker);
        c.env_clear();
        c
    }
}

pub struct Worker {
    child: Child,
    control: BufReader<UnixStream>,
    pub shm: Arc<Shm>,
}

impl Worker {
    /// Der aufrufende Thread muss so lange leben wie der Worker (`--die-with-parent` hängt am Thread).
    pub fn spawn(launch: &Launch, plugin_dirs: &[PathBuf], channels: usize) -> Result<Self, String> {
        let shm = Shm::create(channels).map_err(|e| format!("gemeinsamer Speicher: {e}"))?;
        let (ours, theirs) = UnixStream::pair().map_err(|e| e.to_string())?;
        let (shm_fd, sock_fd) = (shm.raw_fd(), theirs.as_raw_fd());
        let mut cmd = command(launch, plugin_dirs);
        cmd.stdin(Stdio::null());
        // SAFETY: nur fcntl/dup2 zwischen fork und exec.
        unsafe {
            cmd.pre_exec(move || {
                let a = libc::fcntl(shm_fd, libc::F_DUPFD_CLOEXEC, 100);
                let b = libc::fcntl(sock_fd, libc::F_DUPFD_CLOEXEC, 100);
                if a < 0 || b < 0 || libc::dup2(a, SHM_FD) < 0 || libc::dup2(b, CONTROL_FD) < 0 {
                    return Err(std::io::Error::last_os_error());
                }
                Ok(())
            });
        }
        let child = cmd.spawn().map_err(|e| {
            if launch.sandbox && e.kind() == std::io::ErrorKind::NotFound {
                "bubblewrap (bwrap) fehlt; ohne Abschottung wird kein Plugin geladen".to_string()
            } else {
                format!("Worker-Start: {e}")
            }
        })?;
        drop(theirs);
        Ok(Self { child, control: BufReader::new(ours), shm: Arc::new(shm) })
    }

    pub fn request(&mut self, request: &Request, timeout: Duration) -> Result<Response, String> {
        let mut line = serde_json::to_vec(request).map_err(|e| e.to_string())?;
        line.push(b'\n');
        let socket = self.control.get_mut();
        socket.set_write_timeout(Some(timeout)).map_err(|e| e.to_string())?;
        socket.set_read_timeout(Some(timeout)).map_err(|e| e.to_string())?;
        socket.write_all(&line).map_err(|e| format!("Worker nicht erreichbar: {e}"))?;
        let mut answer = String::new();
        // Die Antwort kommt aus einem Prozess mit fremdem Code: Größe begrenzen.
        match (&mut self.control).take(128 << 20).read_line(&mut answer) {
            Ok(0) => Err("Worker beendet".into()),
            Ok(_) => serde_json::from_str(&answer).map_err(|e| format!("Antwort des Workers: {e}")),
            Err(e) => Err(format!("Worker antwortet nicht: {e}")),
        }
    }

    pub fn exited(&mut self) -> Option<String> {
        self.child.try_wait().ok().flatten().map(|s| s.to_string())
    }
}

impl Drop for Worker {
    fn drop(&mut self) {
        let _ = self.child.kill();
        let _ = self.child.wait();
    }
}

/// Plugins einer Datei in einem Wegwerf-Prozess auflisten; ein Absturz trifft nur diese Datei.
pub fn scan(launch: &Launch, file: &Path, timeout: Duration) -> Result<Vec<Found>, String> {
    let dirs: Vec<PathBuf> = file.parent().map(Path::to_path_buf).into_iter().collect();
    let mut cmd = command(launch, &dirs);
    let mut child = cmd.arg("--scan").arg(file).stdin(Stdio::null()).stdout(Stdio::piped()).stderr(Stdio::piped()).spawn().map_err(|e| format!("Worker-Start: {e}"))?;
    let drain = |r: Option<Box<dyn Read + Send>>| {
        std::thread::spawn(move || {
            let mut s = Vec::new();
            if let Some(r) = r {
                let _ = r.take(1 << 20).read_to_end(&mut s);
            }
            String::from_utf8_lossy(&s).into_owned()
        })
    };
    let out = drain(child.stdout.take().map(|s| Box::new(s) as Box<dyn Read + Send>));
    let err = drain(child.stderr.take().map(|s| Box::new(s) as Box<dyn Read + Send>));
    let until = Instant::now() + timeout;
    let status = loop {
        if let Some(s) = child.try_wait().map_err(|e| e.to_string())? {
            break s;
        }
        if Instant::now() > until {
            let _ = child.kill();
            let _ = child.wait();
            return Err("Suche: Zeitgrenze überschritten".into());
        }
        std::thread::sleep(Duration::from_millis(10));
    };
    let (out, err) = (out.join().unwrap_or_default(), err.join().unwrap_or_default());
    if !status.success() {
        let reason = err.trim().lines().last().unwrap_or_default();
        return Err(if reason.is_empty() { format!("Suche abgebrochen ({status})") } else { reason.to_string() });
    }
    // Plugins schreiben beim Laden gern auf die Standardausgabe: die letzte Zeile zählt.
    serde_json::from_str(out.lines().last().unwrap_or_default()).map_err(|e| format!("Suche: {e}"))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn sandbox_has_no_network_and_nothing_writable() {
        let a = bwrap_args(Path::new("/opt/omp/worker"), &["/home/x/.clap".into(), "/home/x/.clap".into()]);
        assert!(a.contains(&"--unshare-all".to_string()) && !a.contains(&"--share-net".to_string()));
        assert!(!a.contains(&"--bind".to_string()));
        assert_eq!(a.iter().filter(|x| *x == "/home/x/.clap").count(), 2);
    }
}
