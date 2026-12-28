//! Gemeinsame Schnittstelle der Plugin-Formate. Thread-Regel für alle: `start`/`process` im Ton-Thread, alles andere im
//! Haupt-Thread, nie gleichzeitig (Mutex der Kette).

use std::sync::Arc;
use std::sync::atomic::AtomicBool;

use omp_plugin_ipc::proto::{Found, ParamInfo};

/// Größter angenommener Zustand (der Orchestrator sichert bis 16 MiB je Rolle, Base64 eingeschlossen).
pub const MAX_STATE: usize = 8 << 20;

/// Höchstzahl angebotener Werkspresets je Plugin.
pub const MAX_PRESETS: usize = 512;

/// Höchstzahl angezeigter Parameter je Plugin.
pub const MAX_PARAMS: usize = 2000;

/// Wünsche, die ein Plugin an den Host richtet.
#[derive(Default)]
pub struct Flags {
    pub dirty: AtomicBool,
    pub restart: AtomicBool,
    pub callback: AtomicBool,
}

#[derive(Clone, Copy)]
pub struct ParamEvent {
    pub id: u32,
    pub value: f64,
}

/// Eine geladene Plugin-Datei bzw. ein Plugin-Ordner.
pub trait Module: Send {
    fn list(&self) -> Vec<Found>;
    /// `channels`: gewünschte Kanalzahl; Formate mit aushandelbaren Anschlüssen (VST3) versuchen sie.
    fn create(&self, id: &str, channels: usize, flags: Arc<Flags>) -> Result<(Box<dyn Plugin>, Found), String>;
}

pub trait Plugin: Send {
    /// Kanäle des Hauptanschlusses (Ein- und Ausgang gleich viele).
    fn channels(&self) -> usize;
    /// Samples; gültig ab `activate`.
    fn latency(&self) -> u32;
    /// Nach dem Laden des Zustands.
    fn activate(&mut self) -> Result<(), String>;
    fn start(&mut self);
    /// Ein Block; `map[i]` = Kanal der Kette für Plugin-Kanal `i`.
    fn process(&mut self, block: &[Vec<f32>], map: &[usize], out: &mut [Vec<f32>], pending: &[ParamEvent], dirty: &AtomicBool);
    fn param_infos(&self) -> Vec<ParamInfo>;
    /// Wert und Anzeigetext des Plugins.
    fn value(&self, id: u32) -> Option<(f64, String)>;
    fn save(&mut self) -> Result<Option<Vec<u8>>, String>;
    fn load(&mut self, data: &[u8]) -> Result<(), String>;
    /// Werte übernehmen, ohne Ton zu rechnen.
    fn flush(&mut self, pending: &[ParamEvent]);
    /// Vom Nutzer hochgeladene Presetdatei.
    fn import(&mut self, name: &str, data: &[u8]) -> Result<(), String>;
    fn on_main_thread(&mut self) {}
    /// Namen der Werkspresets (nach `create` fest).
    fn presets(&self) -> Vec<String> {
        Vec::new()
    }
    /// Werkspreset an der Stelle aus `presets` laden.
    fn select_preset(&mut self, _index: usize) -> Result<(), String> {
        Err("keine Werkspresets".into())
    }
    /// Haupt-Thread: ein Wert steht an (Formate mit getrennter Steuerung ziehen ihre Anzeige nach).
    fn notify(&mut self, _event: ParamEvent) {}
}

/// Format aus der Endung: `.clap`, `.lv2` (Ordner), `.vst3` (Ordner).
pub fn open(path: &str) -> Result<Box<dyn Module>, String> {
    match std::path::Path::new(path).extension().and_then(|x| x.to_str()) {
        Some("clap") => Ok(Box::new(crate::clap::Library::open(path)?)),
        Some("lv2") => Ok(Box::new(crate::lv2::Bundle::open(path)?)),
        Some("vst3") => Ok(Box::new(crate::vst3host::Bundle::open(path)?)),
        _ => Err("unbekanntes Plugin-Format".into()),
    }
}

/// Zieldatei im (abgeschotteten) `/tmp` für Schnittstellen, die nur Dateien lesen.
pub fn temp_file(name: &str, data: &[u8]) -> Result<std::path::PathBuf, String> {
    let ext = std::path::Path::new(name).extension().and_then(|x| x.to_str()).filter(|x| x.len() <= 12 && x.chars().all(|c| c.is_ascii_alphanumeric()));
    let file = std::env::temp_dir().join(format!("omp-preset-{}.{}", std::process::id(), ext.unwrap_or("bin")));
    std::fs::write(&file, data).map_err(|e| e.to_string())?;
    Ok(file)
}
