//! Replay-Wiedergabe: mehrere Clips nahtlos nacheinander, Geschwindigkeit 0…200 % zur Laufzeit, Einzelbild.
//!
//! Der Ausgang läuft in festem Bildraster weiter; die **Quellposition** rückt je Ausgabebild um `Raster × Tempo` vor.
//! Bei 50 % erscheint so jedes Quellbild zweimal, bei 0 % steht das Bild (Ausgabe läuft weiter), bei 200 % entfällt
//! jedes zweite. Es wird nicht zwischen Bildern interpoliert. Ton gibt es nur bei genau 100 %: ein Clip, dessen Tempo
//! einmal abweicht, bleibt bis zu seinem Ende stumm.

use crate::decode::{decode_audio, decode_video};
use crate::lane::{self, Control, Course, Emit, Fetched, GapMode, Sink, Stats};
use crate::plan;
use gstreamer as gst;
use omp_mediaio::timebase::tai_now_ns;
use omp_tams::client::Client;
use std::collections::HashMap;
use std::sync::Mutex;
use std::sync::atomic::{AtomicU32, AtomicUsize, Ordering};
use std::sync::mpsc::{Receiver, RecvTimeoutError, SyncSender};
use std::time::Duration;

pub const MAX_PERCENT: u32 = 200;
/// Vorlauf des ersten Bildes bzw. nach einem Stocken (ns).
const LEAD_NS: u64 = 500_000_000;

/// Ein Stück der Aufnahme einer Kamera.
#[derive(Clone, Debug, PartialEq)]
pub struct Clip {
    pub video: Option<String>,
    pub audio: Option<String>,
    pub start_ns: i128,
    pub end_ns: i128,
}

#[derive(Default)]
pub struct Speed {
    percent: AtomicU32,
    steps: AtomicU32,
}

impl Speed {
    pub fn start(&self, percent: u32) {
        self.set(percent);
        self.steps.store(0, Ordering::Relaxed);
    }
    pub fn set(&self, percent: u32) {
        self.percent.store(percent.min(MAX_PERCENT), Ordering::Relaxed);
    }
    pub fn percent(&self) -> u32 {
        self.percent.load(Ordering::Relaxed)
    }
    /// Im Standbild um ein Bild weiter.
    pub fn step(&self) {
        self.steps.fetch_add(1, Ordering::Relaxed);
    }
    fn take_step(&self) -> bool {
        self.steps.fetch_update(Ordering::Relaxed, Ordering::Relaxed, |n| n.checked_sub(1)).is_ok()
    }
}

/// Von der Bildspur an die Tonspur: je Clip der Versatz „Aufnahmezeit → Ausgabezeit“ (nur solange Tempo 100 %).
#[derive(Default)]
pub struct ClipMap {
    shift: Mutex<HashMap<usize, Option<i128>>>,
    video_clip: AtomicUsize,
}

impl ClipMap {
    fn begin(&self, clip: usize, shift: Option<i128>) {
        self.shift.lock().expect("lock poisoned").insert(clip, shift);
        self.video_clip.store(clip, Ordering::Relaxed);
    }
    fn mute(&self, clip: usize) {
        self.shift.lock().expect("lock poisoned").insert(clip, None);
    }
    /// `None` = Bild noch nicht so weit; `Some(None)` = stumm.
    fn get(&self, clip: usize) -> Option<Option<i128>> {
        match self.shift.lock().expect("lock poisoned").get(&clip) {
            Some(s) => Some(*s),
            None => (self.video_clip.load(Ordering::Relaxed) > clip).then_some(None),
        }
    }
}

/// Holt die Clips nacheinander für eine Essenz; Clips ohne diese Essenz werden übersprungen.
pub fn fetch_clips(client: &Client, clips: &[Clip], video: bool, tx: &SyncSender<Fetched>, ctl: &Control, stats: &Stats) {
    for (i, clip) in clips.iter().enumerate() {
        let flow = if video { &clip.video } else { &clip.audio };
        let Some(flow) = flow else { continue };
        lane::fetch_loop(client, flow, i, Course { start_ns: clip.start_ns, end_ns: Some(clip.end_ns) }, tx, ctl, stats);
    }
}

/// Die geholten Segmente reichen über die Clipgrenzen hinaus: nur Bilder/Blöcke innerhalb des Clips ausgeben.
fn within_clip(clips: &[Clip], number: usize, t: i128) -> bool {
    clips.get(number).is_some_and(|c| t >= c.start_ns && t < c.end_ns)
}

/// Nächste Ausgabezeit: im Raster weiter, nach einem Stocken neu aufsetzen (sonst würde alles als „zu spät“ verworfen).
fn next_out(planned: Option<u64>, now: u64) -> u64 {
    match planned {
        Some(t) if t > now => t,
        _ => now + LEAD_NS,
    }
}

pub fn play_video(sink: &Sink, clips: &[Clip], rx: Receiver<Fetched>, period_ns: i128, gap: GapMode, speed: &Speed, map: &ClipMap) {
    let mut caps_set: Option<gst::Caps> = None;
    let mut out: Option<u64> = None;
    let mut clip = usize::MAX;
    let mut position = 0i128;
    let mut black: Option<gst::Buffer> = None;
    let mut stopped = false;
    while !stopped && !sink.ctl.stop.load(Ordering::Relaxed) {
        let seg = match rx.recv_timeout(Duration::from_millis(200)) {
            Ok(s) => s,
            Err(RecvTimeoutError::Timeout) => continue,
            Err(RecvTimeoutError::Disconnected) => break,
        };
        let (number, start, end) = (seg.clip, seg.start_ns, seg.end_ns);
        let result = decode_video(seg.data, |sample, rel| {
            let t = plan::frame_time_ns(seg.base_ns, rel);
            let tt = t + period_ns / 4;
            if !plan::within(tt, Some(start), Some(end)) || !within_clip(clips, number, tt) {
                return true;
            }
            let (Some(buf), Some(caps)) = (sample.buffer_owned(), sample.caps_owned()) else { return true };
            if clip != number {
                clip = number;
                position = t;
                let at = next_out(out, tai_now_ns());
                out = Some(at);
                map.begin(number, (speed.percent() == 100).then(|| at as i128 - t));
            }
            while position < t + period_ns * 3 / 4 {
                if sink.ctl.stop.load(Ordering::Relaxed) {
                    stopped = true;
                    return false;
                }
                let percent = speed.percent();
                if percent != 100 {
                    map.mute(number);
                }
                if percent == 0 && speed.take_step() {
                    position += period_ns;
                    if position >= t + period_ns * 3 / 4 {
                        break;
                    }
                }
                // Lücke in der Aufnahme: letztes bzw. schwarzes Bild, bis die Position aufgeholt hat
                let hole = gap == GapMode::Black && t - position > period_ns * 3 / 2;
                let picture = if hole {
                    if black.is_none() {
                        black = lane::black_i420(&caps);
                    }
                    black.clone().unwrap_or_else(|| buf.clone())
                } else {
                    buf.clone()
                };
                let at = next_out(out, tai_now_ns());
                match sink.emit(&mut caps_set, picture, &caps, at as i128, period_ns) {
                    Emit::Stopped => {
                        stopped = true;
                        return false;
                    }
                    Emit::Pushed => {
                        sink.stats.frames_out.fetch_add(1, Ordering::Relaxed);
                    }
                    Emit::Late => {}
                }
                out = Some(at + period_ns as u64);
                position += period_ns * percent as i128 / 100;
            }
            true
        });
        if let Err(e) = result
            && !sink.ctl.stop.load(Ordering::Relaxed)
        {
            sink.stats.error(format!("Video dekodieren: {e}"));
        }
    }
    // gibt die Tonspur frei, falls sie noch auf spätere Clips wartet
    map.video_clip.store(usize::MAX, Ordering::Relaxed);
    sink.stats.lanes_done.fetch_add(1, Ordering::Relaxed);
}

pub fn play_audio(sink: &Sink, clips: &[Clip], rx: Receiver<Fetched>, rate: u32, channels: u32, map: &ClipMap) {
    let mut caps_set: Option<gst::Caps> = None;
    let ns_of = |samples: u64| (samples as i128 * 1_000_000_000) / rate.max(1) as i128;
    let mut stopped = false;
    while !stopped && !sink.ctl.stop.load(Ordering::Relaxed) {
        let seg = match rx.recv_timeout(Duration::from_millis(200)) {
            Ok(s) => s,
            Err(RecvTimeoutError::Timeout) => continue,
            Err(RecvTimeoutError::Disconnected) => break,
        };
        let (number, start, end) = (seg.clip, seg.start_ns, seg.end_ns);
        let result = decode_audio(seg.data, rate, channels, |sample, first| {
            let (Some(buf), Some(caps)) = (sample.buffer_owned(), sample.caps_owned()) else { return true };
            let t = seg.base_ns + ns_of(first);
            let tt = t + 2_000_000;
            if tt < start || tt >= end || !within_clip(clips, number, tt) {
                return true;
            }
            let shift = loop {
                if sink.ctl.stop.load(Ordering::Relaxed) {
                    stopped = true;
                    return false;
                }
                if let Some(s) = map.get(number) {
                    break s;
                }
                std::thread::sleep(Duration::from_millis(10));
            };
            let Some(shift) = shift else { return true };
            let n = buf.size() as u64 / (4 * channels.max(1) as u64);
            match sink.emit(&mut caps_set, buf, &caps, t + shift, ns_of(n)) {
                Emit::Stopped => {
                    stopped = true;
                    false
                }
                Emit::Pushed => {
                    sink.stats.blocks_out.fetch_add(1, Ordering::Relaxed);
                    true
                }
                Emit::Late => true,
            }
        });
        if let Err(e) = result
            && !sink.ctl.stop.load(Ordering::Relaxed)
        {
            sink.stats.error(format!("Ton dekodieren: {e}"));
        }
    }
    sink.stats.lanes_done.fetch_add(1, Ordering::Relaxed);
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn speed_is_limited_and_steps_are_consumed_once() {
        let s = Speed::default();
        s.start(500);
        assert_eq!(s.percent(), MAX_PERCENT);
        assert!(!s.take_step());
        s.step();
        assert!(s.take_step());
        assert!(!s.take_step());
    }

    #[test]
    fn output_time_stays_on_grid_and_recovers_after_a_stall() {
        assert_eq!(next_out(None, 1000), 1000 + LEAD_NS);
        assert_eq!(next_out(Some(2000), 1000), 2000);
        assert_eq!(next_out(Some(900), 1000), 1000 + LEAD_NS);
    }

    #[test]
    fn audio_follows_video_per_clip() {
        let m = ClipMap::default();
        assert_eq!(m.get(0), None, "Bild noch nicht da");
        m.begin(0, Some(5));
        assert_eq!(m.get(0), Some(Some(5)));
        m.mute(0);
        assert_eq!(m.get(0), Some(None));
        m.begin(2, Some(9));
        assert_eq!(m.get(1), Some(None), "vom Bild übersprungener Clip blockiert den Ton nicht");
    }
}
