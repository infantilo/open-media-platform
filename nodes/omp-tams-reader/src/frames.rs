//! Bildspeicher für das Replay: dekodiert ganze Segmente in den Arbeitsspeicher, damit jedes Bild in beliebiger
//! Reihenfolge erreichbar ist (rückwärts, bildweise). Ein Lade-Thread hält das gebrauchte Segment und das nächste in
//! Laufrichtung bereit; höchstens [`KEEP`] Segmente bleiben liegen (1080p25, 2-s-Segmente: rund 160 MB je Segment).

use crate::decode::decode_video;
use crate::lane::{self, Control, Stats};
use crate::plan;
use crate::replay::Clip;
use gstreamer as gst;
use omp_mediaio::timebase::tai_now_ns;
use omp_tams::client::Client;
use omp_tams::types::Segment;
use std::collections::HashMap;
use std::sync::atomic::Ordering;
use std::sync::{Arc, Condvar, Mutex};
use std::thread::JoinHandle;
use std::time::{Duration, Instant};

const KEEP: usize = 3;
/// So oft wird nach neuen Segmenten einer noch laufenden Aufnahme gefragt.
const RELIST: Duration = Duration::from_millis(400);
/// So lange nach dem Clipende wird noch auf späte Segmente gewartet.
const END_GRACE_NS: i128 = 5_000_000_000;

struct Decoded {
    frames: Vec<(i128, gst::Buffer)>,
    caps: gst::Caps,
}

/// (Clip, Anfang des Segments)
type Key = (usize, i128);

struct Job {
    key: Key,
    end_ns: i128,
    segment: Segment,
}

#[derive(Default)]
struct State {
    /// Gebraucht, in Reihenfolge der Dringlichkeit
    wanted: Vec<Job>,
    /// Fertig geladen, neuestes hinten (`None` = nicht ladbar)
    ready: Vec<(Key, Option<Arc<Decoded>>)>,
    quit: bool,
}

type Shared = Arc<(Mutex<State>, Condvar)>;

pub struct Picture {
    /// Aufnahmezeit des gezeigten Bildes
    pub time: i128,
    pub buffer: gst::Buffer,
    pub caps: gst::Caps,
    /// An der gefragten Stelle fehlt Aufnahme; gezeigt wird das letzte Bild davor.
    pub hole: bool,
}

pub enum Lookup {
    Picture(Picture),
    /// Noch nicht geladen bzw. noch nicht aufgenommen.
    Wait,
    /// Die Aufnahme endet hier (Ende des letzten Segments) und wird nicht weiter wachsen.
    Past(i128),
}

struct Listing {
    segments: Vec<(i128, i128, Segment)>,
    at: Instant,
}

pub struct Frames {
    client: Arc<Client>,
    clips: Vec<Clip>,
    period_ns: i128,
    stats: Arc<Stats>,
    listings: HashMap<usize, Listing>,
    shared: Shared,
    loader: Option<JoinHandle<()>>,
}

fn decode(data: Vec<u8>, base_ns: i128, start: i128, end: i128, period_ns: i128) -> Result<Option<Decoded>, String> {
    let mut frames = Vec::new();
    let mut caps = None;
    decode_video(data, |sample, rel| {
        let t = plan::frame_time_ns(base_ns, rel);
        if plan::within(t + period_ns / 4, Some(start), Some(end))
            && let (Some(b), Some(c)) = (sample.buffer_owned(), sample.caps_owned())
        {
            frames.push((t, b));
            caps = Some(c);
        }
        true
    })?;
    Ok(caps.map(|caps| Decoded { frames, caps }))
}

fn load(shared: Shared, client: Arc<Client>, period_ns: i128, ctl: Arc<Control>, stats: Arc<Stats>) {
    let mut inits = HashMap::new();
    let (state, changed) = &*shared;
    loop {
        let (key, end, segment) = {
            let mut s = state.lock().expect("lock poisoned");
            loop {
                if s.quit {
                    return;
                }
                if let Some(j) = s.wanted.iter().find(|j| !s.ready.iter().any(|(k, _)| *k == j.key)) {
                    break (j.key, j.end_ns, j.segment.clone());
                }
                s = changed.wait(s).expect("lock poisoned");
            }
        };
        let decoded = lane::load_segment(&client, &segment, &mut inits, &ctl, &stats).and_then(|(base, data)| {
            stats.segments_fetched.fetch_add(1, Ordering::Relaxed);
            decode(data, base, key.1, end, period_ns).unwrap_or_else(|e| {
                stats.error(format!("Video dekodieren: {e}"));
                None
            })
        });
        let mut s = state.lock().expect("lock poisoned");
        s.ready.push((key, decoded.map(Arc::new)));
        while s.ready.len() > KEEP {
            let Some(i) = s.ready.iter().position(|(k, _)| !s.wanted.iter().any(|j| j.key == *k)) else { break };
            s.ready.remove(i);
        }
        changed.notify_all();
    }
}

impl Frames {
    pub fn new(client: Arc<Client>, clips: Vec<Clip>, period_ns: i128, ctl: Arc<Control>, stats: Arc<Stats>) -> Frames {
        let shared: Shared = Arc::default();
        let (s, c, st) = (shared.clone(), client.clone(), stats.clone());
        let loader = std::thread::spawn(move || load(s, c, period_ns, ctl, st));
        Frames { client, clips, period_ns, stats, listings: HashMap::new(), shared, loader: Some(loader) }
    }

    /// Segmentliste eines Clips, nachgeladen solange `position` hinter dem Bekannten liegt.
    fn listing(&mut self, clip: usize, position: i128) -> &[(i128, i128, Segment)] {
        let c = &self.clips[clip];
        let stale = match self.listings.get(&clip) {
            None => true,
            Some(l) => l.segments.last().is_none_or(|(_, end, _)| position + self.period_ns / 4 >= *end && *end < c.end_ns) && l.at.elapsed() >= RELIST,
        };
        if stale && let Some(flow) = &c.video {
            let segments = lane::list_range(&self.client, flow, c.start_ns, Some(c.end_ns)).unwrap_or_else(|e| {
                self.stats.error(e);
                Vec::new()
            });
            self.listings.insert(clip, Listing { segments, at: Instant::now() });
        }
        self.listings.get(&clip).map_or(&[], |l| &l.segments)
    }

    /// Das Bild an der Aufnahmezeit `position` im Clip. `backwards` bestimmt, welches Segment vorausgeladen wird.
    pub fn at(&mut self, clip: usize, position: i128, backwards: bool) -> Lookup {
        let (tol, period, start_ns, end_ns) = (self.period_ns / 4, self.period_ns, self.clips[clip].start_ns, self.clips[clip].end_ns);
        let segments = self.listing(clip, position);
        let closed = tai_now_ns() as i128 > end_ns + END_GRACE_NS;
        let Some(&(_, last_end, _)) = segments.last() else {
            return if closed { Lookup::Past(start_ns) } else { Lookup::Wait };
        };
        if position + tol >= last_end {
            return if closed || last_end + period >= end_ns { Lookup::Past(last_end) } else { Lookup::Wait };
        }
        let index = segments.iter().rposition(|(start, _, _)| *start <= position + tol).unwrap_or(0);
        let job = |clip: usize, (start, end, segment): &(i128, i128, Segment)| Job { key: (clip, *start), end_ns: *end, segment: segment.clone() };
        let current = job(clip, &segments[index]);
        let next = if backwards { index.checked_sub(1) } else { Some(index + 1) };
        let within = next.and_then(|i| segments.get(i)).map(|s| job(clip, s));
        let segment_end = segments[index].1;
        // am Rand des Clips schon das passende Segment des Nachbarclips laden, damit der Wechsel nicht stockt
        let ahead = within.or_else(|| {
            let other = if backwards { clip.checked_sub(1)? } else { clip + 1 };
            let c = self.clips.get(other)?;
            let at = if backwards { c.end_ns - period / 2 } else { c.start_ns };
            let list = self.listing(other, at);
            list.get(list.iter().rposition(|(start, _, _)| *start <= at + tol).unwrap_or(0)).map(|s| job(other, s))
        });
        let wanted: Vec<Job> = [Some(current), ahead].into_iter().flatten().collect();
        let key = wanted[0].key;
        let (state, changed) = &*self.shared;
        let mut s = state.lock().expect("lock poisoned");
        s.wanted = wanted;
        changed.notify_all();
        if !s.ready.iter().any(|(k, _)| *k == key) {
            s = changed.wait_timeout(s, Duration::from_millis(100)).expect("lock poisoned").0;
        }
        let Some((_, decoded)) = s.ready.iter().find(|(k, _)| *k == key) else { return Lookup::Wait };
        // nicht ladbar: wie das Ende behandeln, damit die Wiedergabe nicht hängt
        let Some(d) = decoded else { return Lookup::Past(key.1) };
        let mut i = d.frames.partition_point(|(t, _)| *t <= position + tol).saturating_sub(1);
        // nie ein Bild von vor dem Clipanfang zeigen (Segmente reichen über die Marken hinaus)
        while i + 1 < d.frames.len() && d.frames[i].0 + tol < start_ns {
            i += 1;
        }
        let Some((time, buffer)) = d.frames.get(i) else { return Lookup::Wait };
        Lookup::Picture(Picture { time: *time, buffer: buffer.clone(), caps: d.caps.clone(), hole: position + tol >= segment_end && position - *time > period * 3 / 2 })
    }
}

impl Drop for Frames {
    fn drop(&mut self) {
        let (state, changed) = &*self.shared;
        state.lock().expect("lock poisoned").quit = true;
        changed.notify_all();
        if let Some(t) = self.loader.take() {
            let _ = t.join();
        }
    }
}
