//! Echtzeit-Rahmen „Index rein = Index raus“ für Ton (docs/entwuerfe/ENTWURF-RAUMHALL.md §3.1): liest mehrere Eingangs-Flows nach
//! Sample-Index, ruft je 10-ms-Block einen [`BlockProc`] und schreibt an **denselben** Index (bzw. um dessen Inhaltsverschiebung
//! zurück). Die Ursprungszeit jedes Samples bleibt damit erhalten.
//!
//! Gewartet wird nicht fest: Sobald alle liefernden Eingänge den Block haben, wird gerechnet. Fehlt einer, höchstens so lange,
//! wie er bisher im schlechtesten Fall zurücklag (Obergrenze 500 ms). Alles Gelesene kommt sofort in einen eigenen Puffer, weil
//! der MXL-Ring nur kurz zurückreicht.

use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::mpsc::{Receiver, Sender, channel};
use std::sync::{Arc, Mutex};
use std::thread::{self, JoinHandle};
use std::time::{Duration, Instant};

use crate::mxl::{MxlContext, TimeNote, TimeOrigin};
use crate::mxlsamples::{ReadBlock, WriteBlock};
use crate::rawcopy::check_split_source;

pub const BLOCK: usize = 480;
pub(crate) const B: u64 = BLOCK as u64;
/// Eigener Puffer je Eingang (1 s).
const SLOTS: usize = 100;
/// Längster Rückstand, auf den gewartet wird (500 ms bei 48 kHz).
pub(crate) const MAX_MARGIN: u64 = 50 * B;
/// Ein Eingang gilt als liefernd, wenn zuletzt so kurz ein Block kam.
const LIVE: Duration = Duration::from_millis(500);
const REOPEN: Duration = Duration::from_secs(3);
const RETRY: Duration = Duration::from_secs(2);
pub const MAX_CHANNELS: u32 = 12;

/// Ein Eingangsblock: planar, je Kanal [`BLOCK`] Samples.
#[derive(Default)]
pub struct InBlock {
    /// `false`: nichts verbunden bzw. der Block kam nicht.
    pub present: bool,
    pub channels: Vec<Vec<f32>>,
}

pub trait BlockProc: Send + 'static {
    /// Samples, um die der Inhalt des Ergebnisses hinter dem Eingangsblock liegt (Hall: 0).
    fn shift(&self) -> usize {
        0
    }
    /// Kein Speicher anfordern. `outputs`: je Ausgangskanal [`BLOCK`] Samples.
    fn process(&mut self, inputs: &[InBlock], outputs: &mut [Vec<f32>]);
    /// Nach einem Sprung der Zeitachse: Zustände leeren.
    fn reset(&mut self);
}

#[derive(Clone, Debug, Default, PartialEq)]
pub struct InputStatus {
    pub connected: bool,
    pub live: bool,
    pub channels: u32,
    /// Größter gemessener Rückstand (Ankunft − Blockende) seit dem Verbinden.
    pub lag_ms: f32,
}

#[derive(Default)]
pub struct Shared {
    pub flowed: AtomicBool,
    pub inputs: Mutex<Vec<InputStatus>>,
    /// Schreibzeitpunkt − Anfang des Blocks, zuletzt.
    pub latency_ms: Mutex<f32>,
    pub margin_ms: Mutex<f32>,
    /// Mittlere Rechenzeit je Block der letzten Sekunde in Prozent der Blockdauer.
    pub load_percent: Mutex<f32>,
    pub time_jumps: std::sync::atomic::AtomicU64,
}

pub struct Output {
    pub flow_id: String,
    pub flow_def: String,
    pub channels: usize,
    pub sample_rate: u32,
}

enum Cmd<P> {
    Connect { input: usize, flow_id: Option<String>, reply: Sender<Result<(), String>> },
    With(Box<dyn FnOnce(&mut P) + Send>),
}

pub struct RawProc<P: BlockProc> {
    tx: Sender<Cmd<P>>,
    running: Arc<AtomicBool>,
    handle: Mutex<Option<JoinHandle<()>>>,
    pub shared: Arc<Shared>,
}

impl<P: BlockProc> RawProc<P> {
    /// Legt den Ausgangs-Flow an und startet den Thread. `work_name` erscheint in der Lastanzeige.
    pub fn start(ctx: Arc<MxlContext>, inputs: usize, output: Output, proc: P, work_name: &'static str) -> Result<Self, String> {
        let (writer, _created) =
            crate::flowwriter::open(ctx.instance(), &output.flow_def, |w| w.to_samples_writer()).map_err(|e| format!("Ausgang: {e}"))?;
        let (tx, rx) = channel();
        let running = Arc::new(AtomicBool::new(true));
        let shared = Arc::new(Shared { inputs: Mutex::new(vec![InputStatus::default(); inputs]), ..Default::default() });
        let (run, sh) = (running.clone(), shared.clone());
        let handle = thread::Builder::new()
            .name("mxl-rawproc".into())
            .spawn(move || engine(ctx, inputs, output, writer, proc, rx, run, sh, work_name))
            .map_err(|e| e.to_string())?;
        Ok(Self { tx, running, handle: Mutex::new(Some(handle)), shared })
    }

    /// Verbindet einen Eingang (`None` trennt ihn). Nur float32 mit der Abtastrate des Ausgangs.
    pub fn connect_input(&self, input: usize, flow_id: Option<String>) -> Result<(), String> {
        let (reply, rx) = channel();
        self.tx.send(Cmd::Connect { input, flow_id, reply }).map_err(|_| "Ton-Thread beendet".to_string())?;
        rx.recv_timeout(Duration::from_secs(5)).map_err(|_| "Ton-Thread antwortet nicht".to_string())?
    }

    /// Führt `f` zwischen zwei Blöcken im Echtzeit-Thread aus; nur Fertiges übergeben.
    pub fn with(&self, f: impl FnOnce(&mut P) + Send + 'static) {
        let _ = self.tx.send(Cmd::With(Box::new(f)));
    }

    pub fn flowing(&self) -> bool {
        self.shared.flowed.load(Ordering::Relaxed)
    }
}

impl<P: BlockProc> Drop for RawProc<P> {
    fn drop(&mut self) {
        self.running.store(false, Ordering::Relaxed);
        if let Ok(mut h) = self.handle.lock()
            && let Some(h) = h.take()
        {
            let _ = h.join();
        }
    }
}

/// Eingang mit eigenem Puffer: holt Blöcke, sobald sie da sind, damit auf späte Eingänge gewartet werden kann
/// (genutzt auch von [`crate::rawmatrix`]).
pub(crate) struct Input {
    pub(crate) flow_id: String,
    reader: Option<mxl::SamplesReader>,
    since: Instant,
    last_ok: Option<Instant>,
    /// Nächster zu holender Block (erster Index).
    fetch: u64,
    /// Einmal „zu früh“ gesehen: ab dann zählt der Rückstand.
    caught_up: bool,
    pub(crate) max_lag: u64,
    tags: Vec<u64>,
    /// `SLOTS × Kanäle × BLOCK`.
    data: Vec<f32>,
    pub(crate) channels: usize,
}

fn slot(first: u64) -> usize {
    ((first / B) % SLOTS as u64) as usize
}

fn copy_f32(src: (&[u8], &[u8]), dst: &mut [f32]) {
    let samples = src.0.chunks_exact(4).chain(src.1.chunks_exact(4));
    for (d, b) in dst.iter_mut().zip(samples) {
        *d = f32::from_le_bytes([b[0], b[1], b[2], b[3]]);
    }
}

impl Input {
    pub(crate) fn open(ctx: &MxlContext, flow_id: &str, channels: usize, now: u64) -> Option<Self> {
        Some(Input {
            flow_id: flow_id.to_string(),
            reader: Some(open(ctx, flow_id)?),
            since: Instant::now(),
            last_ok: None,
            fetch: (now / B).saturating_sub(10) * B,
            caught_up: false,
            max_lag: 0,
            tags: vec![u64::MAX; SLOTS],
            data: vec![0.0; SLOTS * channels * BLOCK],
            channels,
        })
    }

    /// Ein Leser überlebt die Neuanlage seines Flows nicht: den alten freigeben und neu öffnen.
    pub(crate) fn reopen_if_stale(&mut self, ctx: &MxlContext, index: u64) {
        if self.since.elapsed() > if self.reader.is_some() { REOPEN } else { RETRY } {
            self.reader = None;
            self.reader = open(ctx, &self.flow_id);
            self.since = Instant::now();
            self.caught_up = false;
            self.fetch = index;
        }
    }

    /// Nach einem Zeitsprung: Puffer und gemessener Rückstand gelten nicht mehr.
    pub(crate) fn restart(&mut self, index: u64) {
        self.fetch = index.saturating_sub(10 * B);
        self.caught_up = false;
        self.max_lag = 0;
        self.tags.fill(u64::MAX);
    }

    pub(crate) fn has(&self, index: u64) -> bool {
        self.tags[slot(index)] == index
    }

    /// Samples eines Kanals im Block ab `index` (vorher [`Self::has`] prüfen).
    pub(crate) fn channel(&self, index: u64, channel: usize) -> &[f32] {
        let base = slot(index) * self.channels * BLOCK + channel * BLOCK;
        &self.data[base..base + BLOCK]
    }

    pub(crate) fn fetch(&mut self, now: u64, levels: Option<&omp_portstat::PortStat>) {
        let Some(reader) = &self.reader else { return };
        for _ in 0..SLOTS {
            match reader.read_block_now(self.fetch, BLOCK) {
                Ok(d) => {
                    if let Some(p) = levels {
                        crate::rawcopy::measure_audio(&d, &[], &[p]);
                    }
                    let base = slot(self.fetch) * self.channels * BLOCK;
                    for c in 0..self.channels {
                        let dst = &mut self.data[base + c * BLOCK..base + (c + 1) * BLOCK];
                        match d.channel_data(c) {
                            Ok(src) => copy_f32(src, dst),
                            Err(_) => dst.fill(0.0),
                        }
                    }
                    self.tags[slot(self.fetch)] = self.fetch;
                    if self.caught_up {
                        self.max_lag = self.max_lag.max(now.saturating_sub(self.fetch + B));
                    }
                    self.since = Instant::now();
                    self.last_ok = Some(Instant::now());
                    self.fetch += B;
                }
                Err(mxl::Error::OutOfRangeTooLate) => {
                    // Überholt: wieder kurz vor „jetzt“ ansetzen.
                    let next = (now / B).saturating_sub(10) * B;
                    self.fetch = if next > self.fetch { next } else { self.fetch + B };
                }
                Err(mxl::Error::OutOfRangeTooEarly) => {
                    self.caught_up = true;
                    break;
                }
                Err(_) => break,
            }
        }
    }

    pub(crate) fn live(&self) -> bool {
        self.last_ok.is_some_and(|t| t.elapsed() < LIVE)
    }
}

fn open(ctx: &MxlContext, flow_id: &str) -> Option<mxl::SamplesReader> {
    ctx.instance().create_flow_reader(flow_id).and_then(|r| r.to_samples_reader()).ok()
}

#[allow(clippy::too_many_arguments)]
fn engine<P: BlockProc>(
    ctx: Arc<MxlContext>,
    count: usize,
    output: Output,
    mut writer: crate::flowwriter::Switch<mxl::SamplesWriter>,
    mut proc: P,
    rx: Receiver<Cmd<P>>,
    running: Arc<AtomicBool>,
    shared: Arc<Shared>,
    work_name: &'static str,
) {
    let rate = output.sample_rate;
    let per_ms = rate as f32 / 1000.0;
    let now_index = || ctx.ns_to_index(ctx.now_ns(), rate, 1).unwrap_or(0);
    let mut index = (now_index() / B) * B;
    let mut inputs: Vec<Option<Input>> = (0..count).map(|_| None).collect();
    let mut blocks: Vec<InBlock> = (0..count).map(|_| InBlock::default()).collect();
    let mut out = vec![vec![0.0f32; BLOCK]; output.channels];
    // Blöcke zu 10 ms: ein einzelner verspäteter wird mit den folgenden aufgeholt.
    let work = omp_portstat::register_work_buffered(work_name, 10.0, 20.0);
    let out_port = omp_portstat::register("out", &output.flow_id);
    let mut note = TimeNote::new(ctx.domain(), &output.flow_id);
    let mut gaps = crate::gapfill::SampleGaps::default();
    let mut in_ports: Vec<Option<Arc<omp_portstat::PortStat>>> = vec![None; count];
    let mut last_status = Instant::now();
    let (mut busy, mut blocks_done, mut load_since) = (Duration::ZERO, 0u32, Instant::now());

    while running.load(Ordering::Relaxed) {
        while let Ok(cmd) = rx.try_recv() {
            match cmd {
                Cmd::With(f) => f(&mut proc),
                Cmd::Connect { input, flow_id, reply } => {
                    let result = connect(&ctx, rate, &mut inputs, &mut blocks, input, flow_id.as_deref(), now_index());
                    if result.is_ok() {
                        in_ports[input] = flow_id.map(|f| omp_portstat::register("in", &f));
                    }
                    last_status = Instant::now() - Duration::from_secs(1);
                    let _ = reply.send(result);
                }
            }
        }

        let now = now_index();
        if now.abs_diff(index) > rate as u64 {
            index = (now / B) * B;
            proc.reset();
            for i in inputs.iter_mut().flatten() {
                i.restart(index);
            }
            shared.time_jumps.fetch_add(1, Ordering::Relaxed);
        }
        for i in inputs.iter_mut().flatten() {
            i.reopen_if_stale(&ctx, index);
            i.fetch(now, None);
        }
        let margin = inputs.iter().flatten().map(|i| i.max_lag + B).max().unwrap_or(B).clamp(B, MAX_MARGIN);
        if last_status.elapsed() >= Duration::from_millis(200) {
            last_status = Instant::now();
            if let Ok(mut st) = shared.inputs.lock() {
                for (s, i) in st.iter_mut().zip(&inputs) {
                    *s = i.as_ref().map_or_else(InputStatus::default, |i| InputStatus {
                        connected: true,
                        live: i.live(),
                        channels: i.channels as u32,
                        lag_ms: i.max_lag as f32 / per_ms,
                    });
                }
            }
            if let Ok(mut m) = shared.margin_ms.lock() {
                *m = margin as f32 / per_ms;
            }
        }

        let waiting = inputs.iter().flatten().any(|i| i.live() && !i.has(index));
        // Ohne liefernden Eingang läuft der Ausgang im selben Abstand weiter (Stille bzw. Ausklingen).
        let idle = !inputs.iter().flatten().any(Input::live);
        let due = index + B + if waiting || idle { margin } else { 0 };
        if now < due {
            thread::sleep(Duration::from_millis(2));
            continue;
        }

        let started = Instant::now();
        for (n, (block, input)) in blocks.iter_mut().zip(&inputs).enumerate() {
            block.present = false;
            let Some(i) = input else { continue };
            if !i.has(index) {
                continue;
            }
            for (c, ch) in block.channels.iter_mut().enumerate() {
                ch.copy_from_slice(i.channel(index, c));
            }
            block.present = true;
            if let Some(p) = &in_ports[n] {
                p.unit(index, B, false);
            }
        }
        out.iter_mut().for_each(|c| c.fill(0.0));
        proc.process(&blocks, &mut out);
        let at = index.saturating_sub(proc.shift() as u64);
        let current = writer.writer().map(|(w, replaced)| {
            if replaced {
                gaps = Default::default();
            }
            gaps.fill(w, at);
            w
        });
        if let Some(Ok(mut access)) = current.map(|w| w.open_block(at, BLOCK)) {
            for (k, ch) in out.iter().enumerate() {
                let Ok((a, b)) = access.channel_data_mut(k) else { continue };
                for (dst, v) in a.chunks_exact_mut(4).chain(b.chunks_exact_mut(4)).zip(ch) {
                    dst.copy_from_slice(&v.to_le_bytes());
                }
            }
            if access.commit().is_ok() {
                gaps.wrote(at, BLOCK);
                out_port.unit(at, B, false);
                note.note(TimeOrigin::Origin);
                shared.flowed.store(true, Ordering::Relaxed);
                if let Ok(mut l) = shared.latency_ms.lock() {
                    *l = now_index().saturating_sub(at) as f32 / per_ms;
                }
            }
        }
        let took = started.elapsed();
        work.record(took);
        busy += took;
        blocks_done += 1;
        if load_since.elapsed() >= Duration::from_secs(1) {
            if let Ok(mut l) = shared.load_percent.lock() {
                *l = busy.as_secs_f32() / blocks_done as f32 * rate as f32 / BLOCK as f32 * 100.0;
            }
            (busy, blocks_done, load_since) = (Duration::ZERO, 0, Instant::now());
        }
        index += B;
    }
}

fn connect(
    ctx: &MxlContext,
    rate: u32,
    inputs: &mut [Option<Input>],
    blocks: &mut [InBlock],
    input: usize,
    flow_id: Option<&str>,
    now: u64,
) -> Result<(), String> {
    if input >= inputs.len() {
        return Err("Eingang gibt es nicht".into());
    }
    let Some(flow_id) = flow_id else {
        inputs[input] = None;
        blocks[input] = InBlock::default();
        return Ok(());
    };
    let def = ctx.flow_def(flow_id).map_err(|e| format!("Quelle {flow_id}: {e}"))?;
    let (_, channels) = check_split_source(&def, rate, 1)?;
    if channels > MAX_CHANNELS {
        return Err(format!("{channels} Kanäle, höchstens {MAX_CHANNELS}"));
    }
    let channels = channels as usize;
    let new = Input::open(ctx, flow_id, channels, now).ok_or_else(|| format!("Quelle {flow_id} nicht lesbar"))?;
    blocks[input] = InBlock { present: false, channels: vec![vec![0.0; BLOCK]; channels] };
    inputs[input] = Some(new);
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Summiert die Eingänge; `shift` wie bei einem Verfahren mit Vorausschau.
    struct Sum {
        shift: usize,
        held: Vec<f32>,
    }
    impl BlockProc for Sum {
        fn shift(&self) -> usize {
            self.shift
        }
        fn process(&mut self, inputs: &[InBlock], outputs: &mut [Vec<f32>]) {
            // `held` verzögert den Inhalt um `shift`, der Schreib-Index holt das wieder auf.
            for n in 0..BLOCK {
                let v: f32 = inputs.iter().filter(|i| i.present).map(|i| i.channels[0][n]).sum();
                self.held.push(v);
                outputs[0][n] = self.held.remove(0);
            }
        }
        fn reset(&mut self) {
            self.held = vec![0.0; self.shift];
        }
    }

    const SRC: [&str; 2] = ["00000000-0000-4000-8000-0000000000a1", "00000000-0000-4000-8000-0000000000a2"];
    const OUT: &str = "00000000-0000-4000-8000-0000000000af";

    /// Schreibt je Sample `scale × (Index mod 1000)`, `late` Samples nach dessen Zeit.
    fn feed(ctx: Arc<MxlContext>, flow: &'static str, scale: f32, late: u64, stop: Arc<AtomicBool>) -> JoinHandle<()> {
        let (w, _, _) = ctx.instance().create_flow_writer(&crate::mxl::audio_flow_def(flow, "q", 48000, 1), None).unwrap();
        let writer = w.to_samples_writer().unwrap();
        thread::spawn(move || {
            let now = || ctx.ns_to_index(ctx.now_ns(), 48000, 1).unwrap();
            let mut idx = (now() / B) * B - 30 * B;
            while !stop.load(Ordering::Relaxed) {
                while idx + B + late <= now() {
                    if let Ok(mut a) = writer.open_block(idx, BLOCK) {
                        if let Ok((x, y)) = a.channel_data_mut(0) {
                            for (n, d) in x.chunks_exact_mut(4).chain(y.chunks_exact_mut(4)).enumerate() {
                                d.copy_from_slice(&(scale * ((idx + n as u64) % 1000) as f32).to_le_bytes());
                            }
                        }
                        let _ = a.commit();
                    }
                    idx += B;
                }
                thread::sleep(Duration::from_millis(2));
            }
        })
    }

    fn run(late_ms: u64, shift: usize) -> (usize, f32) {
        let dir = format!("/dev/shm/omp-rawproc-test-{}-{late_ms}-{shift}", std::process::id());
        let _ = std::fs::remove_dir_all(&dir);
        std::fs::create_dir_all(&dir).unwrap();
        let ctx = Arc::new(MxlContext::new(&dir).unwrap());
        let stop = Arc::new(AtomicBool::new(false));
        let feeds = [feed(ctx.clone(), SRC[0], 1.0, 0, stop.clone()), feed(ctx.clone(), SRC[1], 1000.0, late_ms * 48, stop.clone())];
        thread::sleep(Duration::from_millis(400));
        let output = Output { flow_id: OUT.into(), flow_def: crate::mxl::audio_flow_def(OUT, "a", 48000, 1), channels: 1, sample_rate: 48000 };
        let raw = RawProc::start(ctx.clone(), 2, output, Sum { shift, held: vec![0.0; shift] }, "test").unwrap();
        raw.connect_input(0, Some(SRC[0].into())).unwrap();
        raw.connect_input(1, Some(SRC[1].into())).unwrap();
        thread::sleep(Duration::from_millis(2500));
        // 1 s am Stück prüfen, weit genug hinter „jetzt“ geschrieben, aber noch im Ring.
        let reader = ctx.instance().create_flow_reader(OUT).and_then(|r| r.to_samples_reader()).unwrap();
        let now = ctx.ns_to_index(ctx.now_ns(), 48000, 1).unwrap();
        let mut wrong = 0;
        let mut first = (now / B) * B - (late_ms / 10 + 8) * B;
        for _ in 0..30 {
            let d = reader.read_block(first, BLOCK, Duration::from_millis(1000)).unwrap();
            let mut v = vec![0.0; BLOCK];
            copy_f32(d.channel_data(0).unwrap(), &mut v);
            wrong += v.iter().enumerate().filter(|(n, x)| **x != 1001.0 * ((first + *n as u64) % 1000) as f32).count();
            first += B;
        }
        let latency = *raw.shared.latency_ms.lock().unwrap();
        drop(raw);
        stop.store(true, Ordering::Relaxed);
        for f in feeds {
            let _ = f.join();
        }
        let _ = std::fs::remove_dir_all(&dir);
        (wrong, latency)
    }

    #[test]
    #[ignore = "braucht die MXL-Laufzeit (libmxl, siehe deploy/dev/mxl.env)"]
    fn live_index_is_preserved_with_late_inputs() {
        for (late_ms, shift) in [(0u64, 0usize), (0, 1920), (70, 0), (300, 0)] {
            let (wrong, latency) = run(late_ms, shift);
            eprintln!("Rückstand {late_ms} ms, Verschiebung {shift}: {wrong} falsche Samples, Bereitstellung {latency:.1} ms");
            assert_eq!(wrong, 0, "Rückstand {late_ms} ms, shift {shift}");
        }
    }
}
