//! Replay-Wiedergabe: mehrere Clips nahtlos nacheinander, Geschwindigkeit −200…200 % zur Laufzeit (negativ =
//! rückwärts), bildweiser Vor- und Rücklauf (Jog) im Standbild.
//!
//! Der Ausgang läuft in festem Bildraster weiter; die **Quellposition** rückt je Ausgabebild um `Raster × Tempo` vor.
//! Bei 50 % erscheint so jedes Quellbild zweimal, bei 0 % steht das Bild (Ausgabe läuft weiter), bei 200 % entfällt
//! jedes zweite. Es wird nicht zwischen Bildern interpoliert. Ton gibt es nur bei genau 100 %: ein Clip, dessen Tempo
//! einmal abweicht, bleibt bis zu seinem Ende stumm.

use crate::decode::decode_audio;
use crate::frames::{Frames, Lookup};
use crate::lane::{self, Control, Course, Emit, Fetched, GapMode, Sink, Stats};
use gstreamer as gst;
use omp_mediaio::timebase::tai_now_ns;
use omp_tams::client::Client;
use std::collections::HashMap;
use std::sync::atomic::{AtomicI32, AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};
use std::sync::mpsc::{Receiver, RecvTimeoutError, SyncSender};
use std::time::Duration;

pub const MAX_PERCENT: i32 = 200;
/// Vorlauf des ersten Bildes bzw. nach einem Stocken (ns).
const LEAD_NS: u64 = 100_000_000;
/// So weit läuft die Ausgabe der Uhr höchstens voraus (= Reaktionszeit auf Bedienung).
const VIDEO_AHEAD_NS: u64 = 80_000_000;
const AUDIO_AHEAD_NS: u64 = 150_000_000;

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
    percent: AtomicI32,
    jog: AtomicI32,
    last: Mutex<Option<(usize, i128)>>,
}

impl Speed {
    pub fn start(&self, percent: i32) {
        self.set(percent);
        self.jog.store(0, Ordering::Relaxed);
    }
    /// Negativ = rückwärts.
    pub fn set(&self, percent: i32) {
        self.percent.store(percent.clamp(-MAX_PERCENT, MAX_PERCENT), Ordering::Relaxed);
    }
    pub fn percent(&self) -> i32 {
        self.percent.load(Ordering::Relaxed)
    }
    /// Im Standbild um `frames` Bilder vor (positiv) oder zurück.
    pub fn jog(&self, frames: i32) {
        self.jog.fetch_add(frames, Ordering::Relaxed);
    }
    fn take_jog(&self) -> i32 {
        self.jog.swap(0, Ordering::Relaxed)
    }
    fn remember(&self, clip: usize, position: i128) {
        *self.last.lock().expect("lock poisoned") = Some((clip, position));
    }
    /// Zuletzt gezeigte Stelle (Clip, Aufnahmezeit).
    pub fn last_position(&self) -> Option<(usize, i128)> {
        *self.last.lock().expect("lock poisoned")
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
        self.shift.lock().expect("lock poisoned").entry(clip).or_insert(shift);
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

/// Bildspur: wahlfrei über den Bildspeicher ([`crate::frames`]), dadurch vorwärts, rückwärts und bildweise. `resume`
/// (Clip, Aufnahmezeit) setzt an einer früheren Stelle an (Jog nach dem Ende einer Wiedergabe).
#[allow(clippy::too_many_arguments)]
pub fn play_video(sink: &Sink, client: Arc<Client>, clips: &[Clip], period_ns: i128, gap: GapMode, speed: &Speed, map: &ClipMap, resume: Option<(usize, i128)>) {
    let mut source = Frames::new(client, clips.to_vec(), period_ns, sink.ctl.clone(), sink.stats.clone());
    let tol = period_ns / 4;
    let entry = |clip: usize, backwards: bool| if backwards { clips[clip].end_ns - period_ns / 2 } else { clips[clip].start_ns };
    let backwards = speed.percent() < 0;
    let first = if backwards { clips.len() - 1 } else { 0 };
    let resume = resume.filter(|(c, _)| *c < clips.len());
    let (mut clip, mut position) = resume.unwrap_or_else(|| (first, entry(first, backwards)));
    let mut entered = false;
    let mut caps_set: Option<gst::Caps> = None;
    let mut out: Option<u64> = None;
    let mut black: Option<gst::Buffer> = None;
    while !sink.ctl.stop.load(Ordering::Relaxed) {
        // knapp vor der Uhr bleiben, damit Tempowechsel und Jog sofort sichtbar werden
        if out.is_some_and(|t| t > tai_now_ns() + VIDEO_AHEAD_NS) {
            std::thread::sleep(Duration::from_millis(5));
            continue;
        }
        let percent = speed.percent();
        if percent == 0 && entered {
            position += i128::from(speed.take_jog()) * period_ns;
        }
        let (start, end) = (clips[clip].start_ns, clips[clip].end_ns);
        if position + tol >= end {
            if clip + 1 < clips.len() {
                clip += 1;
                position = entry(clip, false);
                entered = false;
            } else if percent > 0 {
                break;
            } else {
                position = end - period_ns / 2;
            }
            continue;
        }
        if position + tol < start {
            if clip > 0 {
                clip -= 1;
                position = entry(clip, true);
                entered = false;
            } else if percent < 0 {
                break;
            } else {
                position = start;
            }
            continue;
        }
        let picture = match source.at(clip, position, percent < 0) {
            Lookup::Picture(p) => p,
            Lookup::Wait => {
                std::thread::sleep(Duration::from_millis(20));
                continue;
            }
            // Die Aufnahme endet vor dem Ende des Clips
            Lookup::Past(last_end) => {
                if percent > 0 {
                    position = end;
                } else if last_end - period_ns / 2 + tol >= start {
                    position = last_end - period_ns / 2;
                } else {
                    position = start - period_ns; // nichts von diesem Clip vorhanden
                }
                continue;
            }
        };
        let at = next_out(out, tai_now_ns());
        if !entered {
            entered = true;
            position = picture.time;
            map.begin(clip, (percent == 100).then(|| at as i128 - position));
            if percent < 0 {
                // rückwärts in Zeitlupe soll auch das erste (oberste) Bild so lange stehen wie alle anderen
                position += (period_ns * i128::from(100 + percent.max(-100)) / 100).min(period_ns / 2);
            }
        }
        // im Standbild steht die Position genau auf dem gezeigten Bild (Jog zählt von dort)
        if percent == 0 && !picture.hole {
            position = picture.time;
        }
        if percent != 100 {
            map.mute(clip);
        }
        speed.remember(clip, position);
        // Lücke in der Aufnahme: letztes bzw. schwarzes Bild
        let frame = if picture.hole && gap == GapMode::Black {
            if black.is_none() {
                black = lane::black_i420(&picture.caps);
            }
            black.clone().unwrap_or(picture.buffer)
        } else {
            picture.buffer
        };
        match sink.emit(&mut caps_set, frame, &picture.caps, at as i128, period_ns) {
            Emit::Stopped => break,
            Emit::Pushed => {
                sink.stats.frames_out.fetch_add(1, Ordering::Relaxed);
            }
            Emit::Late => {}
        }
        out = Some(at + period_ns as u64);
        position += period_ns * i128::from(percent) / 100;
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
            // erst kurz vor der Ausgabe übergeben: nach Standbild/Tempowechsel soll kein Ton nachlaufen
            while (t + shift) > (tai_now_ns() + AUDIO_AHEAD_NS) as i128 {
                if sink.ctl.stop.load(Ordering::Relaxed) {
                    stopped = true;
                    return false;
                }
                std::thread::sleep(Duration::from_millis(5));
            }
            if map.get(number) != Some(Some(shift)) {
                return true;
            }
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
    fn speed_is_limited_in_both_directions_and_jog_adds_up() {
        let s = Speed::default();
        s.start(500);
        assert_eq!(s.percent(), MAX_PERCENT);
        s.set(-500);
        assert_eq!(s.percent(), -MAX_PERCENT);
        s.jog(3);
        s.jog(-5);
        assert_eq!(s.take_jog(), -2);
        assert_eq!(s.take_jog(), 0);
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
