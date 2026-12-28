//! Ton-Seite des Nodes: jedes Sample kommt genau `reserve` Samples nach seinem Eintreffen heraus — mit Plugins, ohne
//! Plugins und während eines Worker-Neustarts. `shift()` = `reserve`, der Ausgang behält so den Ursprungsindex.
//!
//! Weg eines Blocks: an den Worker abgeben, das Ergebnis des `ahead` Blöcke älteren abholen (so viel Zeit hat der
//! Worker, höchstens `MAX_AHEAD` Blöcke), dann um `reserve − ahead·480 − Plugin-Latenz` verzögern. Kommt nichts
//! rechtzeitig, rückt an dieselbe Stelle der unbearbeitete Ton.

use std::collections::VecDeque;
use std::sync::Arc;
use std::sync::atomic::{AtomicU64, Ordering::Relaxed};
use std::time::Duration;

use omp_mediaio::rawproc::{BlockProc, InBlock};
use omp_plugin_ipc::BLOCK;
use omp_plugin_ipc::shm::Shm;

/// Längstes Warten auf ein Ergebnis innerhalb eines 10-ms-Blocks.
const WAIT: Duration = Duration::from_millis(8);
/// Mehr Vorlauf holt der Worker nicht auf (er verwirft Blöcke, die weiter zurückliegen).
const MAX_AHEAD: usize = 3;
/// Überblendung 5 ms.
const RAMP: f32 = 1.0 / 240.0;

#[derive(Default)]
pub struct Stats {
    pub processed: AtomicU64,
    pub misses: AtomicU64,
    pub bad_values: AtomicU64,
}

pub struct PluginProc {
    reserve: usize,
    channels: usize,
    /// Ringspeicher des Eingangs je Kanal.
    history: Vec<Vec<f32>>,
    /// Anzahl der bisher aufgenommenen Samples.
    written: u64,
    link: Option<Link>,
    bypass: bool,
    mix: f32,
    wait: Duration,
    stats: Arc<Stats>,
    input: Vec<Vec<f32>>,
    wet: Vec<Vec<f32>>,
}

struct Link {
    shm: Arc<Shm>,
    latency: usize,
    /// Blöcke zwischen Abgabe und Abholen.
    ahead: u32,
    seq: u32,
    line: Vec<VecDeque<f32>>,
    /// Samples, die die Plugins nach dem Zuschalten erst füllen (ihre Latenz): solange gilt der Ersatzton.
    warm: usize,
    /// 0 = Ersatzton, 1 = Ergebnis des Workers.
    fade: f32,
}

impl PluginProc {
    pub fn new(reserve: usize, channels: usize, stats: Arc<Stats>) -> Self {
        let size = reserve + 4 * BLOCK;
        Self {
            reserve,
            channels,
            history: vec![vec![0.0; size]; channels],
            written: 0,
            link: None,
            bypass: false,
            mix: 1.0,
            wait: WAIT,
            stats,
            input: vec![vec![0.0; BLOCK]; channels],
            wet: vec![vec![0.0; BLOCK]; channels],
        }
    }

    /// Nur für Prüfungen, die schneller als Echtzeit rechnen.
    pub fn set_wait(&mut self, wait: Duration) {
        self.wait = wait;
    }

    /// Größte Plugin-Latenz, die in diese Reserve passt.
    pub fn room(reserve: usize) -> usize {
        reserve.saturating_sub(BLOCK)
    }

    /// Sample `n` des laufenden Blocks, um `delay` verzögert.
    fn delayed(&self, channel: usize, n: usize, delay: usize) -> f32 {
        let at = self.written - BLOCK as u64 + n as u64;
        if at < delay as u64 {
            return 0.0;
        }
        let ring = &self.history[channel];
        ring[((at - delay as u64) % ring.len() as u64) as usize]
    }

    /// `None`: ohne Worker weiterlaufen. Die Verzögerungsleitung wird aus dem Eingangsspeicher gefüllt, der Ton setzt
    /// also nicht aus.
    pub fn set_link(&mut self, link: Option<(Arc<Shm>, usize)>) {
        self.link = link.map(|(shm, latency)| {
            let latency = latency.min(Self::room(self.reserve));
            // So viel Zeit wie möglich für den Worker: was nach der Plugin-Latenz von der Reserve übrig ist.
            let ahead = ((self.reserve - latency) / BLOCK).clamp(1, MAX_AHEAD);
            let extra = self.reserve - ahead * BLOCK - latency;
            let line = self
                .history
                .iter()
                .map(|ring| {
                    (0..extra as u64)
                        .map(|i| (self.written + i).checked_sub(self.reserve as u64).map_or(0.0, |at| ring[(at % ring.len() as u64) as usize]))
                        .collect()
                })
                .collect();
            Link { shm, latency, ahead: ahead as u32, seq: 0, line, warm: latency, fade: 0.0 }
        });
    }

    pub fn set_bypass(&mut self, on: bool) {
        self.bypass = on;
    }
}

impl BlockProc for PluginProc {
    fn shift(&self) -> usize {
        self.reserve
    }

    fn process(&mut self, inputs: &[InBlock], outputs: &mut [Vec<f32>]) {
        let block = inputs.first().filter(|i| i.present);
        for c in 0..self.channels {
            let size = self.history[c].len() as u64;
            for n in 0..BLOCK {
                let v = block.and_then(|b| b.channels.get(c)).map_or(0.0, |ch| ch[n]);
                self.input[c][n] = v;
                self.history[c][((self.written + n as u64) % size) as usize] = v;
            }
        }
        self.written += BLOCK as u64;

        let mut link = self.link.take();
        if let Some(l) = &mut link {
            l.seq = l.seq.wrapping_add(1).max(1);
            l.shm.submit(l.seq, &self.input);
            let due = l.seq > l.ahead;
            let result = if due { l.shm.collect(l.seq - l.ahead, &mut self.wet, self.wait) } else { None };
            match result {
                Some(bad) => {
                    self.stats.processed.fetch_add(1, Relaxed);
                    self.stats.bad_values.fetch_add(bad as u64, Relaxed);
                }
                None if due => {
                    self.stats.misses.fetch_add(1, Relaxed);
                }
                None => {}
            }
            let start = l.fade;
            let warm = l.warm;
            for c in 0..self.channels {
                let mut fade = start;
                for n in 0..BLOCK {
                    let substitute = self.delayed(c, n, l.ahead as usize * BLOCK + l.latency);
                    let v = if result.is_some() && n >= l.warm {
                        fade = (fade + RAMP).min(1.0);
                        if fade >= 1.0 { self.wet[c][n] } else { substitute + fade * (self.wet[c][n] - substitute) }
                    } else {
                        fade = 0.0;
                        substitute
                    };
                    l.line[c].push_back(v);
                    outputs[c][n] = l.line[c].pop_front().unwrap_or(0.0);
                }
                if c + 1 == self.channels {
                    l.fade = fade;
                }
            }
            if result.is_some() {
                l.warm = warm.saturating_sub(BLOCK);
            }
        }

        // Umgehung der ganzen Kette: zum unbearbeiteten, gleich verzögerten Ton überblenden.
        let target = if self.bypass || link.is_none() { 0.0 } else { 1.0 };
        let start = if link.is_none() { 0.0 } else { self.mix };
        for (c, out) in outputs.iter_mut().enumerate().take(self.channels) {
            let mut mix = start;
            for (n, x) in out.iter_mut().enumerate() {
                mix = if target > mix { (mix + RAMP).min(target) } else { (mix - RAMP).max(target) };
                if mix < 1.0 {
                    let dry = self.delayed(c, n, self.reserve);
                    *x = if mix == 0.0 { dry } else { dry + mix * (*x - dry) };
                }
            }
            if c + 1 == self.channels {
                self.mix = mix;
            }
        }
        self.link = link;
    }

    fn reset(&mut self) {
        self.history.iter_mut().for_each(|h| h.fill(0.0));
        if let Some(l) = &mut self.link {
            l.line.iter_mut().for_each(|q| q.iter_mut().for_each(|v| *v = 0.0));
        }
    }
}
