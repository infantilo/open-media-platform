//! Impulsantwort bauen (nicht im Echtzeit-Thread): Werksraum, eigener Raum oder Datei →
//! fertiger Faltungsrechner.

use std::path::{Path as FsPath, PathBuf};

use omp_reverb_dsp::conv::{Convolver, Path};
use omp_reverb_dsp::layout::{Layout, routes};
use omp_reverb_dsp::room::{Room, presets, render};
use omp_reverb_dsp::{BLOCK, RATE, ir};
use serde_json::{Value, json};

/// Größte erlaubte Last (Wege × Partitionen, §8).
pub const DEFAULT_MAX_WORK: usize = 9600;

pub enum Source {
    Room(Box<Room>),
    File(PathBuf),
}

pub struct Built {
    pub conv: Box<Convolver>,
    pub paths: usize,
    pub seconds: f32,
    /// Hüllkurve in dB (80 Stützstellen) für die Vorschau.
    pub envelope: Vec<f32>,
    pub truncated: bool,
}

pub fn preset(id: &str) -> Option<Room> {
    presets().into_iter().find(|(i, _)| *i == id).map(|(_, r)| r)
}

/// Nur `[A-Za-z0-9_-]`: keine Pfade aus Parametern.
pub fn valid_id(id: &str) -> bool {
    !id.is_empty() && id.len() <= 64 && id.chars().all(|c| c.is_ascii_alphanumeric() || c == '-' || c == '_')
}

/// Werksräume und eigene Dateien.
pub fn list(dir: &FsPath) -> Vec<Value> {
    let mut all: Vec<Value> = presets()
        .into_iter()
        .map(|(id, r)| json!({"id": id, "source": "room", "room": r}))
        .collect();
    let mut files: Vec<String> = std::fs::read_dir(dir)
        .into_iter()
        .flatten()
        .flatten()
        .filter_map(|e| {
            let p = e.path();
            let wav = p.extension().is_some_and(|x| x.eq_ignore_ascii_case("wav"));
            let id = p.file_stem()?.to_str()?.to_string();
            (wav && valid_id(&id)).then_some(id)
        })
        .collect();
    files.sort();
    for id in files {
        let meta: Value = std::fs::read(dir.join(format!("{id}.json"))).ok().and_then(|b| serde_json::from_slice(&b).ok()).unwrap_or(Value::Null);
        all.push(json!({"id": id, "source": "file", "name": meta.get("name"), "category": meta.get("category"), "license": meta.get("license"), "author": meta.get("author"), "origin": meta.get("source")}));
    }
    all
}

pub fn file_path(dir: &FsPath, id: &str) -> Result<PathBuf, String> {
    if !valid_id(id) {
        return Err("ungültige ID".into());
    }
    std::fs::read_dir(dir)
        .into_iter()
        .flatten()
        .flatten()
        .map(|e| e.path())
        .find(|p| p.extension().is_some_and(|x| x.eq_ignore_ascii_case("wav")) && p.file_stem().is_some_and(|s| s == id))
        .ok_or_else(|| format!("Datei „{id}“ nicht gefunden"))
}

pub fn build(source: &Source, input: Layout, output: Layout, max_seconds: f32, max_work: usize) -> Result<Built, String> {
    let ins = input.reverb_channels().len();
    let (mut channels, routes, truncated) = match source {
        Source::Room(room) => {
            // Stereo- und 5.1-Eingänge: linke und rechte Quelle; 5.1→5.1 verhallt jeden Kanal für sich.
            let sources = if input == Layout::Mono { 1 } else { 2 };
            let channels = render(room, sources, output)?;
            let outs = output.reverb_channels();
            let n = outs.len();
            let routes = match (input, output) {
                (Layout::Surround51, Layout::Surround51) => input.reverb_channels().iter().enumerate().map(|(c, &i)| (i, i, c)).collect::<Vec<_>>(),
                (Layout::Surround51, _) => return Err("5.1-Eingang braucht 5.1-Ausgang".into()),
                _ => input.reverb_channels().iter().enumerate().flat_map(|(s, &i)| (0..n).map(move |c| (i, outs[c], s * n + c))).collect(),
            };
            (channels, routes, false)
        }
        Source::File(path) => {
            let file = ir::load_wav(path)?;
            let routes = routes(file.channels.len(), input, output)?.into_iter().map(|r| (r.input, r.output, r.ir_channel)).collect::<Vec<_>>();
            let mut channels = file.channels;
            ir::trim_onset(&mut channels);
            (channels, routes, file.truncated)
        }
    };
    ir::trim_tail(&mut channels, max_seconds);
    let used: Vec<usize> = routes.iter().map(|r| r.2).collect();
    // Gerechnete Räume sind physikalisch skaliert; gleiche Lautheit macht sie vergleichbar.
    let gain = ir::normalising_gain(&channels, &used, ins);
    let partitions = channels.first().map_or(0, |c| c.len().div_ceil(BLOCK));
    let work = routes.len() * partitions;
    if work > max_work {
        let fits = (max_work / routes.len().max(1)) as f32 * BLOCK as f32 / RATE as f32;
        return Err(format!("zu lang für {} Wege: Impulsantwort auf {fits:.1} s kürzen (irLengthS)", routes.len()));
    }
    let paths: Vec<Path> = routes.iter().map(|&(i, o, c)| Path { input: i, output: o, ir: channels[c].clone(), gain }).collect();
    let conv = Convolver::new(input.channels(), output.channels(), &paths)?;
    let len = channels.first().map_or(0, Vec::len);
    let step = (len / 80).max(1);
    let envelope = (0..80)
        .filter_map(|i| {
            let part = channels.first()?.get(i * step..((i + 1) * step).min(len))?;
            let rms = (part.iter().map(|v| v * v).sum::<f32>() / part.len().max(1) as f32).sqrt();
            Some((20.0 * (rms * gain).max(1e-6).log10() * 10.0).round() / 10.0)
        })
        .collect();
    Ok(Built { conv: Box::new(conv), paths: paths.len(), seconds: len as f32 / RATE as f32, envelope, truncated })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn every_preset_builds_for_every_supported_layout() {
        use Layout::*;
        let studio = preset("studio").unwrap();
        for (i, o, paths) in [(Mono, Mono, 1), (Mono, Stereo, 2), (Stereo, Stereo, 4), (Mono, Surround51, 5), (Stereo, Surround51, 10), (Surround51, Surround51, 5)] {
            let b = build(&Source::Room(Box::new(studio.clone())), i, o, 10.0, DEFAULT_MAX_WORK).unwrap();
            assert_eq!(b.paths, paths, "{i:?}→{o:?}");
        }
        for (id, room) in presets() {
            assert!(build(&Source::Room(Box::new(room)), Mono, Stereo, 10.0, DEFAULT_MAX_WORK).is_ok(), "{id}");
        }
        let long = preset("church").unwrap();
        let err = build(&Source::Room(Box::new(long.clone())), Stereo, Surround51, 10.0, 3200).err().unwrap();
        assert!(err.contains("irLengthS"), "{err}");
        assert!(build(&Source::Room(Box::new(long)), Stereo, Surround51, 3.0, 3200).is_ok());
    }

    #[test]
    fn ids_cannot_leave_the_folder() {
        assert!(!valid_id("../x") && !valid_id("a/b") && !valid_id("") && valid_id("kirche_Nord-2"));
    }
}
