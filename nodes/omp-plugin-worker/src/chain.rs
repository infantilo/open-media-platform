//! Die Plugin-Kette: je Platz eine oder mehrere Instanzen (Kanalzuordnung), Verzögerung des umgangenen Wegs um die
//! gemeldete Latenz, damit Umgehen nie den Zeitbezug verschiebt.

use std::collections::VecDeque;
use std::sync::Arc;
use std::sync::atomic::Ordering;

use base64::Engine as _;
use base64::engine::general_purpose::STANDARD;
use omp_plugin_ipc::BLOCK;
use omp_plugin_ipc::proto::{ParamInfo, SlotInfo, SlotPoll, SlotSpec};

use crate::format::{self, Flags, Module, ParamEvent, Plugin};

pub struct Slot {
    pub instances: Vec<(Box<dyn Plugin>, Vec<usize>)>,
    pub flags: Arc<Flags>,
    pub params: Vec<ParamInfo>,
    pub info: SlotInfo,
    pub bypass: bool,
    pub pending: Vec<ParamEvent>,
    delay: Vec<VecDeque<f32>>,
    mix: f32,
    started: bool,
    _library: Option<Box<dyn Module>>,
}

impl Drop for Slot {
    fn drop(&mut self) {
        // Instanzen vor der Bibliothek abbauen.
        self.instances.clear();
    }
}

/// Kanalzuordnung für ein Plugin mit `plugin` Kanälen in einer Kette mit `chain` Kanälen.
pub fn mapping(chain: usize, plugin: usize) -> Result<(&'static str, Vec<Vec<usize>>), String> {
    if plugin == chain {
        return Ok(("direct", vec![(0..chain).collect()]));
    }
    match plugin {
        // LFE (Index 3 ab 5.1) bleibt unbearbeitet.
        1 => Ok(("perChannel", (0..chain).filter(|&c| chain < 6 || c != 3).map(|c| vec![c]).collect())),
        2 if chain == 1 => Ok(("pairs", vec![vec![0]])),
        2 => {
            let mut pairs = vec![vec![0, 1]];
            if chain >= 6 {
                pairs.push(vec![2]); // Mitte einzeln
                pairs.extend((4..chain).step_by(2).map(|c| vec![c, c + 1]));
            }
            Ok(("pairs", pairs))
        }
        _ => Err(format!("Plugin hat {plugin} Kanäle, die Kette {chain}")),
    }
}

impl Slot {
    pub fn load(spec: &SlotSpec, channels: usize) -> Self {
        let flags = Arc::new(Flags::default());
        let mut slot = Slot {
            instances: Vec::new(),
            flags: flags.clone(),
            params: Vec::new(),
            info: SlotInfo { mode: "bypass".into(), ..Default::default() },
            bypass: spec.bypass,
            pending: Vec::new(),
            delay: vec![VecDeque::new(); channels],
            mix: if spec.bypass { 0.0 } else { 1.0 },
            started: false,
            _library: None,
        };
        if spec.path.is_empty() {
            return slot;
        }
        if let Err(e) = slot.try_load(spec, channels) {
            slot.instances.clear();
            slot.info.error = e;
            slot.info.loaded = false;
        }
        slot
    }

    fn try_load(&mut self, spec: &SlotSpec, channels: usize) -> Result<(), String> {
        let library = format::open(&spec.path)?;
        let (first, found) = library.create(&spec.id, channels, self.flags.clone())?;
        let (mode, maps) = mapping(channels, first.channels())?;
        let first_channels = first.channels();
        let mut created = Some(first);
        let blob = spec.blob.as_ref().map(|b| STANDARD.decode(b).map_err(|_| "Zustand nicht lesbar".to_string())).transpose()?;
        let pending: Vec<ParamEvent> = spec.params.iter().map(|(&id, &value)| ParamEvent { id, value }).collect();
        for map in maps {
            let mut instance = match created.take() {
                Some(i) => i,
                None => library.create(&spec.id, first_channels, self.flags.clone())?.0,
            };
            match &blob {
                Some(b) => {
                    instance.load(b)?;
                    instance.flush(&pending);
                }
                None => instance.flush(&pending),
            }
            instance.activate()?;
            self.instances.push((instance, map));
        }
        // Ohne `params.flush` kämen die Werte erst mit dem ersten Block an.
        self.pending = pending;
        let first = &self.instances[0].0;
        let latency = first.latency();
        self.params = first.param_infos();
        self.info = SlotInfo { loaded: true, error: String::new(), name: found.name, version: found.version, latency, mode: mode.into(), params: self.params.clone(), presets: first.presets() };
        self.delay = vec![std::iter::repeat_n(0.0, latency as usize).collect(); channels];
        self._library = Some(library);
        // Wünsche aus dem Laden selbst sind erfüllt; sonst lädt ein Plugin, das dabei seine Latenz meldet, endlos neu.
        self.flags.restart.store(false, Ordering::Release);
        // Das Laden selbst gilt nicht als Änderung.
        self.flags.dirty.store(spec.blob.is_none(), Ordering::Release);
        Ok(())
    }

    /// Ton-Thread: Kette `block` durch diesen Platz führen.
    pub fn process(&mut self, block: &mut [Vec<f32>], scratch: &mut [Vec<f32>]) {
        if self.instances.is_empty() {
            return;
        }
        if !self.started {
            self.started = true;
            for (i, _) in &mut self.instances {
                i.start();
            }
        }
        for (s, b) in scratch.iter_mut().zip(block.iter()) {
            s.copy_from_slice(b);
        }
        // Umgangen und ausgeblendet: das Plugin rechnet nicht (ein abstürzendes lässt sich so stilllegen).
        if !self.bypass || self.mix > 0.0 {
            for (instance, map) in &mut self.instances {
                instance.process(block, map, scratch, &self.pending, &self.flags.dirty);
            }
            self.pending.clear();
        }
        let target = if self.bypass { 0.0 } else { 1.0 };
        for (c, ch) in block.iter_mut().enumerate() {
            let mut mix = self.mix;
            for (n, x) in ch.iter_mut().enumerate() {
                self.delay[c].push_back(*x);
                let dry = self.delay[c].pop_front().unwrap_or(0.0);
                mix = step(mix, target);
                let wet = scratch[c][n];
                // Ganz an oder ganz aus ohne Rechnung, damit unbearbeiteter Ton bitgleich bleibt.
                // Kanäle ohne Instanz (LFE) laufen ebenfalls über den verzögerten Weg.
                *x = if !self.instances.iter().any(|(_, m)| m.contains(&c)) || mix == 0.0 {
                    dry
                } else if mix == 1.0 {
                    wet
                } else {
                    dry + mix * (wet - dry)
                };
            }
        }
        let n = BLOCK as f32 / 240.0;
        self.mix = if target > self.mix { (self.mix + n).min(target) } else { (self.mix - n).max(target) };
    }

    /// Umgangene Plugins bekommen keine Blöcke: Werte direkt übergeben (`params.flush`).
    pub fn apply_if_idle(&mut self) {
        if self.bypass && self.mix == 0.0 {
            for (instance, _) in &mut self.instances {
                instance.flush(&self.pending);
            }
            self.pending.clear();
        }
    }

    /// Presetdatei in alle Instanzen laden; danach gilt der Platz als geändert.
    pub fn import(&mut self, name: &str, data: &[u8]) -> Result<(), String> {
        if self.instances.is_empty() {
            return Err("Plugin ist nicht geladen".into());
        }
        for (instance, _) in &mut self.instances {
            instance.import(name, data)?;
        }
        self.pending.clear();
        self.flags.dirty.store(true, Ordering::Release);
        Ok(())
    }

    /// Werkspreset in alle Instanzen laden; danach gilt der Platz als geändert.
    pub fn select_preset(&mut self, index: usize) -> Result<(), String> {
        if self.instances.is_empty() {
            return Err("Plugin ist nicht geladen".into());
        }
        for (instance, _) in &mut self.instances {
            instance.select_preset(index)?;
            // Sofort anwenden, auch wenn gerade kein Ton läuft (sonst stünde der alte Zustand in der Sicherung).
            instance.flush(&[]);
        }
        self.pending.clear();
        self.flags.dirty.store(true, Ordering::Release);
        Ok(())
    }

    pub fn poll(&mut self) -> SlotPoll {
        let mut out = SlotPoll::default();
        let Some((first, _)) = self.instances.first_mut() else { return out };
        for p in &self.params {
            if let Some(v) = first.value(p.id) {
                out.values.insert(p.id, v);
            }
        }
        if self.flags.dirty.swap(false, Ordering::AcqRel) {
            out.changed = true;
            match first.save() {
                Ok(data) => out.blob = data.map(|d| STANDARD.encode(d)),
                Err(e) => eprintln!("omp-plugin-worker: {}: {e}", self.info.name),
            }
        }
        out
    }
}

fn step(mix: f32, target: f32) -> f32 {
    const STEP: f32 = 1.0 / 240.0;
    if target > mix { (mix + STEP).min(target) } else { (mix - STEP).max(target) }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn channel_mapping() {
        assert_eq!(mapping(2, 2).unwrap().0, "direct");
        assert_eq!(mapping(6, 1).unwrap().1, vec![vec![0], vec![1], vec![2], vec![4], vec![5]]);
        assert_eq!(mapping(6, 2).unwrap().1, vec![vec![0, 1], vec![2], vec![4, 5]]);
        assert_eq!(mapping(12, 2).unwrap().1.len(), 6);
        assert!(mapping(2, 6).is_err());
    }
}
