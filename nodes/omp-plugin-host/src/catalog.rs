//! Suche und Freigabe. Freigegeben wird eine **Datei** über ihre Prüfsumme, je Rechner, in einer Datei, die nur auf dem
//! Rechner selbst geändert wird (`omp-plugin-host approve`). Ein ausgetauschtes Plugin gilt als neu.

use std::collections::BTreeMap;
use std::io::Read as _;
use std::path::{Path, PathBuf};
use std::time::Duration;

use serde::Serialize;
use sha2::{Digest, Sha256};

use crate::link::{Launch, scan};

#[derive(Clone, Debug, Default, Serialize)]
pub struct Entry {
    pub file: String,
    pub id: String,
    pub name: String,
    pub vendor: String,
    pub version: String,
    pub approved: bool,
    pub error: String,
}

#[derive(Clone, Debug)]
pub struct Policy {
    pub dirs: Vec<PathBuf>,
    pub approvals: PathBuf,
    /// `false` nur mit `OMP_PLUGIN_APPROVAL=off`.
    pub required: bool,
}

pub fn sha256(path: &Path) -> std::io::Result<String> {
    let mut file = std::fs::File::open(path)?;
    let mut hash = Sha256::new();
    let mut buf = vec![0u8; 64 << 10];
    loop {
        let n = file.read(&mut buf)?;
        if n == 0 {
            break;
        }
        hash.update(&buf[..n]);
    }
    Ok(hash.finalize().iter().map(|b| format!("{b:02x}")).collect())
}

impl Policy {
    /// Prüfsumme → Pfad bei der Freigabe.
    pub fn approved(&self) -> BTreeMap<String, String> {
        std::fs::read(&self.approvals).ok().and_then(|b| serde_json::from_slice(&b).ok()).unwrap_or_default()
    }

    fn store(&self, map: &BTreeMap<String, String>) -> Result<(), String> {
        if let Some(dir) = self.approvals.parent() {
            std::fs::create_dir_all(dir).map_err(|e| e.to_string())?;
        }
        let tmp = self.approvals.with_extension("tmp");
        std::fs::write(&tmp, serde_json::to_vec_pretty(map).map_err(|e| e.to_string())?).map_err(|e| e.to_string())?;
        std::fs::rename(&tmp, &self.approvals).map_err(|e| e.to_string())
    }

    pub fn approve(&self, file: &Path) -> Result<String, String> {
        let hash = sha256(file).map_err(|e| format!("{}: {e}", file.display()))?;
        let mut map = self.approved();
        let path = file.to_string_lossy().into_owned();
        map.retain(|_, p| *p != path);
        map.insert(hash.clone(), path);
        self.store(&map)?;
        Ok(hash)
    }

    pub fn revoke(&self, file: &Path) -> Result<(), String> {
        let path = file.to_string_lossy().into_owned();
        let mut map = self.approved();
        map.retain(|_, p| *p != path);
        self.store(&map)
    }

    /// Darf diese Datei geladen werden? Fehler: Grund in Klartext.
    pub fn check(&self, file: &str) -> Result<(), String> {
        let path = Path::new(file);
        if !path.is_absolute() {
            return Err("Plugin-Pfad muss absolut sein".into());
        }
        if !self.dirs.iter().any(|d| path.starts_with(d)) || path.components().any(|c| c.as_os_str() == "..") {
            return Err(format!("{file} liegt in keinem Plugin-Ordner"));
        }
        let hash = sha256(path).map_err(|_| format!("Plugin-Datei fehlt: {file}"))?;
        if self.required && !self.approved().contains_key(&hash) {
            return Err(format!("nicht freigegeben (Administrator: omp-plugin-host approve {file})"));
        }
        Ok(())
    }

    /// Alle `*.clap` in den Plugin-Ordnern (höchstens drei Ebenen).
    pub fn files(&self) -> Vec<PathBuf> {
        fn walk(dir: &Path, depth: u32, out: &mut Vec<PathBuf>) {
            let Ok(entries) = std::fs::read_dir(dir) else { return };
            for e in entries.flatten() {
                let path = e.path();
                if path.extension().is_some_and(|x| x == "clap") && path.is_file() {
                    out.push(path);
                } else if depth < 2 && path.is_dir() {
                    walk(&path, depth + 1, out);
                }
                if out.len() >= 512 {
                    return;
                }
            }
        }
        let mut out = Vec::new();
        self.dirs.iter().for_each(|d| walk(d, 0, &mut out));
        out.sort();
        out.dedup();
        out
    }

    /// Nur freigegebene Dateien werden zum Auflisten geladen; die übrigen erscheinen mit Dateinamen.
    pub fn scan_all(&self, launch: &Launch) -> Vec<Entry> {
        let mut out = Vec::new();
        for file in self.files() {
            let path = file.to_string_lossy().into_owned();
            let name = file.file_stem().map(|n| n.to_string_lossy().into_owned()).unwrap_or_default();
            if let Err(e) = self.check(&path) {
                out.push(Entry { file: path, name, error: e, ..Default::default() });
                continue;
            }
            match scan(launch, &file, Duration::from_secs(20)) {
                Ok(found) => out.extend(found.into_iter().map(|f| Entry { file: path.clone(), id: f.id, name: f.name, vendor: f.vendor, version: f.version, approved: true, error: String::new() })),
                Err(e) => out.push(Entry { file: path, name, approved: true, error: e, ..Default::default() }),
            }
        }
        out
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn approval_is_bound_to_the_file_content() {
        let dir = std::env::temp_dir().join(format!("omp-plugin-catalog-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let file = dir.join("a.clap");
        std::fs::write(&file, b"one").unwrap();
        let policy = Policy { dirs: vec![dir.clone()], approvals: dir.join("approved.json"), required: true };
        let path = file.to_string_lossy().into_owned();
        assert!(policy.check(&path).is_err());
        policy.approve(&file).unwrap();
        policy.check(&path).unwrap();
        std::fs::write(&file, b"two").unwrap();
        assert!(policy.check(&path).unwrap_err().contains("freigegeben"));
        assert!(policy.check("/usr/lib/x.clap").is_err());
        assert!(policy.check(&format!("{}/../a.clap", dir.display())).is_err());
        std::fs::remove_dir_all(&dir).unwrap();
    }
}
