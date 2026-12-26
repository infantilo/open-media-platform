//! MXL-Schreiber anlegen und freigeben, prozessweit nacheinander.
//!
//! Der letzte Schreiber eines Flusses löscht ihn beim Freigeben. Baut ein Node seinen Ausgang neu auf (Sendekanal beim Laden eines
//! Beitrags), endet der alte Schreiber in seinem eigenen Thread — trifft das Löschen zwischen Finden und Sperren des neuen, scheitert
//! das Anlegen („Flow file not found“) oder der neue schreibt in einen gelöschten Fluss, den kein Leser mehr findet (gemessen
//! 2026-12-25: 2,6 s Schwarz auf Sendung). Ist der neue zuerst da, bleibt der Fluss bestehen; sonst wird er sauber neu angelegt.

use std::mem::ManuallyDrop;
use std::ops::Deref;
use std::sync::{Arc, Mutex};
use std::time::Duration;

use omp_portstat::flowctl::FlowCtl;

static GATE: Mutex<()> = Mutex::new(());

/// Ein Schreiber, dessen Freigabe nie in das Anlegen eines anderen fällt.
pub struct Gated<T>(ManuallyDrop<T>);

impl<T> Deref for Gated<T> {
    type Target = T;
    fn deref(&self) -> &T {
        &self.0
    }
}

impl<T> Drop for Gated<T> {
    fn drop(&mut self) {
        let _gate = GATE.lock().unwrap_or_else(|e| e.into_inner());
        // SAFETY: `drop` läuft genau einmal, danach greift niemand mehr auf den Inhalt zu.
        unsafe { ManuallyDrop::drop(&mut self.0) };
    }
}

/// Der Schreiber eines Ausgangs, steuerbar über IS-05 (`omp_portstat::flowctl`): angehalten liefert [`Switch::writer`] nichts, bei
/// vorgegebener Flow-ID wird der Fluss dorthin verlegt (gleiche Beschreibung, andere `id`).
pub struct Switch<T> {
    /// `None` nur, wenn das Neuöffnen gescheitert ist.
    writer: Option<Gated<T>>,
    ctl: Arc<FlowCtl>,
    generation: u64,
    instance: mxl::MxlInstance,
    def: String,
    convert: fn(mxl::FlowWriter) -> mxl::Result<T>,
}

impl<T> Switch<T> {
    /// Vor jedem Schreiben aufrufen. `None` = angehalten. Der zweite Wert ist `true`, wenn der Schreiber neu ist: dann muss der
    /// Aufrufer seinen Lückenfüller zurücksetzen (er zeigt in den alten Speicher).
    pub fn writer(&mut self) -> Option<(&T, bool)> {
        if !self.ctl.enabled() {
            return None;
        }
        let mut replaced = false;
        let generation = self.ctl.generation();
        if generation != self.generation {
            self.generation = generation;
            replaced = true;
            // Erst freigeben: der alte Fluss verschwindet, bevor der neue entsteht.
            self.writer = None;
            let def = match self.ctl.target() {
                Some(id) => with_id(&self.def, &id),
                None => self.def.clone(),
            };
            match open_gated(&self.instance, &def, self.convert) {
                Ok((writer, _)) => self.writer = Some(writer),
                Err(e) => eprintln!("omp-mediaio(mxl): Fluss nach IS-05-Vorgabe nicht zu öffnen: {e}"),
            }
        }
        self.writer.as_ref().map(|w| (&**w, replaced))
    }
}

fn with_id(def: &str, id: &str) -> String {
    match serde_json::from_str::<serde_json::Value>(def) {
        Ok(mut v) => {
            v["id"] = id.into();
            v.to_string()
        }
        Err(_) => def.to_string(),
    }
}

/// Fluss öffnen oder anlegen; der zweite Wert sagt, ob er neu ist. Bei einem Fehler noch vier Versuche: ein anderer Prozess (alte
/// Instanz beim Neustart) kann denselben Fluss gerade freigeben.
pub fn open<T>(instance: &mxl::MxlInstance, def: &str, convert: fn(mxl::FlowWriter) -> mxl::Result<T>) -> mxl::Result<(Switch<T>, bool)> {
    let own = serde_json::from_str::<serde_json::Value>(def).ok().and_then(|v| v["id"].as_str().map(str::to_string)).unwrap_or_default();
    let ctl = omp_portstat::flowctl::handle(&own);
    // Ein schon vorgegebenes Ziel (Ausgang wird neu aufgebaut) gilt auch für den neuen Schreiber.
    let generation = ctl.generation();
    let target = ctl.target().map(|id| with_id(def, &id));
    let (writer, created) = open_gated(instance, target.as_deref().unwrap_or(def), convert)?;
    Ok((Switch { writer: Some(writer), ctl, generation, instance: instance.clone(), def: def.to_string(), convert }, created))
}

fn open_gated<T>(instance: &mxl::MxlInstance, def: &str, convert: fn(mxl::FlowWriter) -> mxl::Result<T>) -> mxl::Result<(Gated<T>, bool)> {
    let mut tries = 0;
    loop {
        let result = {
            let _gate = GATE.lock().unwrap_or_else(|e| e.into_inner());
            instance.create_flow_writer(def, None).and_then(|(writer, _, created)| Ok((Gated(ManuallyDrop::new(convert(writer)?)), created)))
        };
        match result {
            Err(_) if tries < 4 => tries += 1,
            r => return r,
        }
        std::thread::sleep(Duration::from_millis(20));
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Alter Schreiber endet, während der neue öffnet: der neue Fluss muss danach da sein.
    #[test]
    #[ignore = "braucht libmxl (deploy/dev/mxl.env)"]
    fn ein_endender_schreiber_nimmt_dem_neuen_den_fluss_nicht() {
        let domain = format!("/dev/shm/omp-gatetest-{}", std::process::id());
        std::fs::create_dir_all(&domain).unwrap();
        // Jede Pipeline hat ihre eigene MXL-Instanz; nur innerhalb einer schützt die Bibliothek selbst.
        let ctx = [crate::mxl::MxlContext::new(&domain).unwrap(), crate::mxl::MxlContext::new(&domain).unwrap()];
        let id = "6f0c1d9e-0000-4000-8000-000000000001";
        let def = crate::mxl::audio_flow_def(id, "gate", 48_000, 2);
        let path = format!("{domain}/{id}.mxl-flow/data");
        let mut lost = 0;
        let mut old = open(ctx[1].instance(), &def, |w| w.to_samples_writer()).unwrap().0;
        for i in 0..2_000u64 {
            let t = std::thread::spawn(move || {
                std::thread::sleep(Duration::from_micros(i % 97 * 3));
                drop(old);
            });
            std::thread::sleep(Duration::from_micros(i % 89 * 3));
            match open(ctx[(i % 2) as usize].instance(), &def, |w| w.to_samples_writer()) {
                Ok((w, _)) => old = w,
                Err(e) => panic!("Runde {i}: {e}"),
            }
            t.join().unwrap();
            lost += u32::from(!std::path::Path::new(&path).exists());
        }
        drop(old);
        let _ = std::fs::remove_dir_all(&domain);
        assert_eq!(lost, 0, "so oft fehlte der Fluss, obwohl ein Schreiber offen war");
    }
}
