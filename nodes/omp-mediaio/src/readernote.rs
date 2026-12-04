//! Reserve und Verspätungen je Leser (ENTWURF-SYNCHRONISATION S3). Reserve = eingestellte Leser-Latenz − Alter des Grains beim
//! Lesen; negativ = zu spät für seinen Ausgabezeitpunkt. Abgelegt neben der MXL-Domain (`.omp-read/<Flow>.<PID>-<Nr>[-<Instanz>]`),
//! die Ansicht „MXL-Flows“ zeigt sie. Reine Diagnose: Fehler beim Schreiben bleiben ohne Folgen.

use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU32, Ordering};
use std::time::{Duration, Instant};

/// Abstand der Meldungen; der gemeldete Kleinstwert gilt für diesen Zeitraum.
const EVERY: Duration = Duration::from_secs(2);

pub struct ReaderNote {
    path: PathBuf,
    /// `OMP_INSTANCE_ID`: im Container passt die eigene PID nicht zum Host (dort meist 1).
    instance: Option<String>,
    min_ns: Option<i64>,
    late: u64,
    dropped: u64,
    since: Instant,
    written: bool,
}

impl ReaderNote {
    pub fn new(domain: &str, flow_id: &str) -> Self {
        static N: AtomicU32 = AtomicU32::new(0);
        let dir = Path::new(domain).join(".omp-read");
        sweep(&dir, Path::new(domain));
        let instance = instance_id(std::env::var("OMP_INSTANCE_ID").ok());
        // Die Instanz im Namen: zwei Container mit gleicher PID überschrieben sich sonst gegenseitig.
        let suffix = instance.as_ref().map(|i| format!("-{i}")).unwrap_or_default();
        let path = dir.join(format!("{flow_id}.{}-{}{suffix}", std::process::id(), N.fetch_add(1, Ordering::Relaxed)));
        ReaderNote { path, instance, min_ns: None, late: 0, dropped: 0, since: Instant::now(), written: false }
    }

    /// Ein ausgegebenes Grain/Block mit dieser Reserve.
    pub fn observe(&mut self, reserve_ns: i64) {
        self.min_ns = Some(self.min_ns.map_or(reserve_ns, |m| m.min(reserve_ns)));
        if reserve_ns < 0 {
            self.late += 1;
        }
        self.flush_if_due();
    }

    /// Aus dem Ringpuffer gefallen: nicht mehr lesbar gewesen.
    pub fn dropped(&mut self) {
        self.dropped += 1;
        self.flush_if_due();
    }

    fn flush_if_due(&mut self) {
        if self.since.elapsed() >= EVERY || !self.written {
            self.flush();
        }
    }

    fn flush(&mut self) {
        let Some(min) = self.min_ns.take() else { return };
        self.since = Instant::now();
        self.written = true;
        if let Some(dir) = self.path.parent() {
            let _ = std::fs::create_dir_all(dir);
        }
        let instance = self.instance.as_ref().map(|i| format!(",\"instance\":\"{i}\"")).unwrap_or_default();
        let _ = std::fs::write(&self.path, format!("{{\"reserveMs\":{},\"late\":{},\"dropped\":{}{instance}}}", min / 1_000_000, self.late, self.dropped));
    }
}

/// Nur Zeichen, die in Dateiname und JSON unverändert bleiben (kein Punkt: er trennt Flow und Leser).
fn instance_id(raw: Option<String>) -> Option<String> {
    raw.filter(|v| !v.is_empty() && v.len() <= 64 && v.chars().all(|c| c.is_ascii_alphanumeric() || c == '-' || c == '_'))
}

/// Einträge zu Flows, die es nicht mehr gibt (Nodes enden oft ohne `Drop`).
fn sweep(dir: &Path, domain: &Path) {
    let Ok(entries) = std::fs::read_dir(dir) else { return };
    for e in entries.flatten() {
        let name = e.file_name().to_string_lossy().into_owned();
        let flow = name.split('.').next().unwrap_or_default();
        if !domain.join(format!("{flow}.mxl-flow")).exists() {
            let _ = std::fs::remove_file(e.path());
        }
    }
}

impl Drop for ReaderNote {
    fn drop(&mut self) {
        if self.written {
            let _ = std::fs::remove_file(&self.path);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn meldet_kleinste_reserve_und_zaehlt_zu_spaet() {
        let domain = std::env::temp_dir().join(format!("omp-read-test-{}", std::process::id()));
        let _ = std::fs::create_dir_all(&domain);
        let mut n = ReaderNote::new(domain.to_str().expect("utf8"), "flow");
        n.instance = None; // unabhängig von der Umgebung des Testlaufs
        n.observe(30_000_000);
        let path = n.path.clone();
        assert_eq!(std::fs::read_to_string(&path).expect("datei"), r#"{"reserveMs":30,"late":0,"dropped":0}"#);
        n.observe(-5_000_000);
        n.observe(10_000_000);
        n.dropped();
        n.flush();
        assert_eq!(std::fs::read_to_string(&path).expect("datei"), r#"{"reserveMs":-5,"late":1,"dropped":1}"#);
        drop(n);
        assert!(!path.exists());
        assert_eq!(instance_id(Some("ab12-cd".into())).as_deref(), Some("ab12-cd"));
        assert_eq!((instance_id(None), instance_id(Some("a.b".into())), instance_id(Some("a\"b".into()))), (None, None, None));
        let _ = std::fs::remove_dir_all(domain);
    }
}
