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
    /// `clap`, `lv2` oder `vst3`.
    pub format: String,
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

/// Format aus der Endung des Pfads.
pub fn format_of(file: &str) -> Option<&'static str> {
    match Path::new(file).extension()?.to_str()? {
        "clap" => Some("clap"),
        "lv2" => Some("lv2"),
        "vst3" => Some("vst3"),
        _ => None,
    }
}

const MAX_BUNDLE_FILES: usize = 4000;
const MAX_BUNDLE_BYTES: u64 = 2 << 30;

/// Dateien eines Plugin-Ordners (Verweise werden verfolgt), sortiert.
fn bundle_files(dir: &Path, depth: u32, out: &mut Vec<PathBuf>) -> std::io::Result<()> {
    for e in std::fs::read_dir(dir)? {
        let path = e?.path();
        if path.is_dir() {
            if depth < 6 {
                bundle_files(&path, depth + 1, out)?;
            }
        } else if path.is_file() {
            out.push(path);
        }
        if out.len() > MAX_BUNDLE_FILES {
            return Err(std::io::Error::other("Plugin-Ordner hat zu viele Dateien"));
        }
    }
    Ok(())
}

/// Prüfsumme einer Datei bzw. eines ganzen Plugin-Ordners (Namen und Inhalte).
pub fn sha256(path: &Path) -> std::io::Result<String> {
    let mut hash = Sha256::new();
    let mut buf = vec![0u8; 64 << 10];
    let mut total = 0u64;
    let folder = path.is_dir();
    let mut files = Vec::new();
    if folder {
        bundle_files(path, 0, &mut files)?;
        files.sort();
    } else {
        files.push(path.to_path_buf());
    }
    for f in files {
        let mut file = std::fs::File::open(&f)?;
        if folder {
            let name = f.strip_prefix(path).unwrap_or(&f).as_os_str().as_encoded_bytes();
            hash.update((name.len() as u64).to_le_bytes());
            hash.update(name);
            hash.update(file.metadata()?.len().to_le_bytes());
        }
        loop {
            let n = file.read(&mut buf)?;
            if n == 0 {
                break;
            }
            total += n as u64;
            if total > MAX_BUNDLE_BYTES {
                return Err(std::io::Error::other("Plugin zu groß"));
            }
            hash.update(&buf[..n]);
        }
    }
    Ok(hash.finalize().iter().map(|b| format!("{b:02x}")).collect())
}

/// `.vstpreset`-Dateien eines VST3-Plugins in den üblichen Ordnern `<Wurzel>/<Hersteller>/<Plugin>/…`, als
/// (Name, Pfad). Hersteller und Name kommen aus dem Plugin und dürfen den Ordner nicht verlassen.
pub fn vst3_preset_files(roots: &[PathBuf], vendor: &str, plugin: &str) -> Vec<(String, PathBuf)> {
    let part = |s: &str| !s.is_empty() && s != "." && s != ".." && !s.contains(['/', '\0']);
    let mut out = Vec::new();
    if !part(vendor) || !part(plugin) {
        return out;
    }
    for root in roots {
        let base = root.join(vendor).join(plugin);
        let mut files = Vec::new();
        if bundle_files(&base, 3, &mut files).is_err() {
            continue;
        }
        for f in files.into_iter().filter(|f| f.extension().is_some_and(|x| x == "vstpreset")) {
            let name = f.strip_prefix(&base).unwrap_or(&f).with_extension("").to_string_lossy().into_owned();
            out.push((name, f));
        }
    }
    out.sort();
    out.truncate(512);
    out
}

/// Ordner mit Programmcode (reine LV2-Spezifikationsordner zählen nicht).
fn has_code(dir: &Path) -> bool {
    let mut files = Vec::new();
    bundle_files(dir, 3, &mut files).is_ok() && files.iter().any(|f| f.extension().is_some_and(|x| x == "so"))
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

    /// Alle `*.clap`-Dateien und `*.lv2`/`*.vst3`-Ordner in den Plugin-Ordnern (höchstens drei Ebenen).
    pub fn files(&self) -> Vec<PathBuf> {
        fn walk(dir: &Path, depth: u32, out: &mut Vec<PathBuf>) {
            let Ok(entries) = std::fs::read_dir(dir) else { return };
            for e in entries.flatten() {
                let path = e.path();
                let format = path.to_str().and_then(format_of);
                let plugin = match format {
                    Some("clap") => path.is_file(),
                    Some(_) => path.is_dir() && has_code(&path),
                    None => false,
                };
                if plugin {
                    out.push(path);
                } else if format.is_none() && depth < 2 && path.is_dir() {
                    walk(&path, depth + 1, out);
                }
                if out.len() >= 1024 {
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
            let format = format_of(&path).unwrap_or_default().to_string();
            if let Err(e) = self.check(&path) {
                out.push(Entry { file: path, format, name, error: e, ..Default::default() });
                continue;
            }
            match scan(launch, &file, Duration::from_secs(20)) {
                Ok(found) => out.extend(found.into_iter().map(|f| Entry { file: path.clone(), format: format.clone(), id: f.id, name: f.name, vendor: f.vendor, version: f.version, approved: true, error: String::new() })),
                Err(e) => out.push(Entry { file: path, format, name, approved: true, error: e, ..Default::default() }),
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

        // Plugin-Ordner: jede Datei darin zählt zur Prüfsumme.
        let bundle = dir.join("b.lv2");
        std::fs::create_dir_all(&bundle).unwrap();
        std::fs::write(bundle.join("b.so"), b"code").unwrap();
        std::fs::write(bundle.join("manifest.ttl"), b"one").unwrap();
        std::fs::create_dir_all(dir.join("spec.lv2")).unwrap();
        assert_eq!(policy.files(), vec![file.clone(), bundle.clone()]);
        let folder = bundle.to_string_lossy().into_owned();
        let presets = dir.join("presets/Maker/Verb");
        std::fs::create_dir_all(presets.join("Halls")).unwrap();
        std::fs::write(presets.join("Halls/Big.vstpreset"), b"x").unwrap();
        std::fs::write(presets.join("notes.txt"), b"x").unwrap();
        let found = vst3_preset_files(&[dir.join("presets")], "Maker", "Verb");
        assert_eq!(found.iter().map(|p| p.0.as_str()).collect::<Vec<_>>(), ["Halls/Big"]);
        assert!(vst3_preset_files(&[dir.join("presets")], "..", "Verb").is_empty());
        assert!(vst3_preset_files(&[dir.join("presets")], "Maker/Verb", "Halls").is_empty());

        policy.approve(&bundle).unwrap();
        policy.check(&folder).unwrap();
        std::fs::write(bundle.join("manifest.ttl"), b"two").unwrap();
        assert!(policy.check(&folder).is_err());
        std::fs::remove_dir_all(&dir).unwrap();
    }
}
