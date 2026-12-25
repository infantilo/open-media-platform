//! Lückenliste zur Aufnahme: was beim Lesen der Quellen fehlte, steht als `<Datei>.gaps.json` neben der Aufnahme.
//! Ohne Lücke entsteht keine Datei.

use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::time::Instant;

use omp_portstat::PortStat;

/// Danach wird nur noch die Summe geführt.
const MAX_ENTRIES: usize = 10_000;

struct Input {
    name: String,
    port: Arc<PortStat>,
    seen: (u64, u64),
}

pub struct GapLog {
    path: PathBuf,
    started: Instant,
    inputs: Vec<Input>,
    /// (ms seit Aufnahmebeginn, Eingang, "missed"|"rejected", Anzahl)
    entries: Vec<(u64, usize, &'static str, u64)>,
    total: u64,
}

impl GapLog {
    /// `inputs`: (Name, Flow-ID). Der Stand zu Beginn zählt nicht.
    pub fn new(target: &Path, inputs: &[(String, &str)]) -> Self {
        let inputs = inputs
            .iter()
            .map(|(name, flow)| {
                let port = omp_portstat::register("in", flow);
                let seen = port.losses();
                Input { name: name.clone(), port, seen }
            })
            .collect();
        let mut path = target.as_os_str().to_owned();
        path.push(".gaps.json");
        GapLog { path: path.into(), started: Instant::now(), inputs, entries: Vec::new(), total: 0 }
    }

    pub fn poll(&mut self) {
        let at = self.started.elapsed().as_millis() as u64;
        for (i, input) in self.inputs.iter_mut().enumerate() {
            let now = input.port.losses();
            for (kind, n) in [("missed", now.0.saturating_sub(input.seen.0)), ("rejected", now.1.saturating_sub(input.seen.1))] {
                if n == 0 {
                    continue;
                }
                self.total += n;
                // Zusammenhängender Ausfall = ein Eintrag.
                let room = self.entries.len() < MAX_ENTRIES;
                match self.entries.iter_mut().rev().find(|e| e.1 == i && e.2 == kind) {
                    Some(e) if at.saturating_sub(e.0) < 1000 => e.3 += n,
                    _ if room => self.entries.push((at, i, kind, n)),
                    _ => {}
                }
            }
            input.seen = now;
        }
    }

    /// Schreibt die Liste; `Some(Hinweis)`, wenn es Lücken gab.
    pub fn finish(mut self) -> Option<String> {
        self.poll();
        if self.total == 0 {
            return None;
        }
        let list: Vec<_> = self
            .entries
            .iter()
            .map(|e| serde_json::json!({"atMs": e.0, "input": self.inputs[e.1].name, "kind": e.2, "units": e.3}))
            .collect();
        let body = serde_json::json!({"gaps": list, "totalUnits": self.total});
        let written = std::fs::write(&self.path, body.to_string());
        let hint = format!("Aufnahme hat {} Lücke(n), {} Bilder/Tonblöcke fehlen", list.len(), self.total);
        Some(match written {
            Ok(()) => format!("{hint} — Liste in {}", self.path.display()),
            Err(e) => format!("{hint}; Liste nicht schreibbar ({}): {e}", self.path.display()),
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn writes_one_entry_per_outage_and_nothing_without_gaps() {
        let dir = std::env::temp_dir().join(format!("omp-gaps-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let clean = GapLog::new(&dir.join("ok.mkv"), &[("Bild".into(), "g-ok")]);
        assert!(clean.finish().is_none());
        let port = omp_portstat::register("in", "g-bad");
        port.unit(1, 1, false);
        let mut log = GapLog::new(&dir.join("a.mkv"), &[("Bild".into(), "g-bad")]);
        port.unit(12, 1, false);
        log.poll();
        port.unit(20, 1, false);
        assert!(log.finish().unwrap().contains("1 Lücke(n), 17"));
        let body: serde_json::Value = serde_json::from_str(&std::fs::read_to_string(dir.join("a.mkv.gaps.json")).unwrap()).unwrap();
        assert_eq!(body["gaps"][0]["units"], 17);
        std::fs::remove_dir_all(dir).unwrap();
    }
}
