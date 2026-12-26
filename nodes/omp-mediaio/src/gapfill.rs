//! **Jeder Index wird geschrieben.** Ein Fluss verspricht seine Rate (`grain_rate`/`sample_rate`); lässt der Schreiber Indizes
//! aus (Ratenwandler verwirft ein Duplikat, ausgefallenes Bild, Uhrensprung, verworfener Block), bekommt ein Leser dort ein
//! ungültiges Grain bzw. bei Ton alte Reste aus dem Ring. Deshalb füllt jeder Schreiber kurze Lücken, **bevor** er den nächsten
//! Index schreibt: Bild und Daten wiederholen das vorige Grain, Ton bekommt Stille. Lange Lücken (echter Ausfall) bleiben offen,
//! damit ein stehender Schreiber weiter als stehend erkannt wird. Die Etiketten (Ursprungsindex) ändern sich nicht.

use crate::mxlsamples::WriteBlock;

/// So viele Grains werden höchstens nachgeschrieben.
pub const MAX_GRAIN_FILL: u64 = 8;
/// So viele Samples Stille höchstens (0,5 s bei 48 kHz).
pub const MAX_SAMPLE_FILL: u64 = 24_000;
const SILENCE_BLOCK: u64 = 480;

/// Die auszufüllenden Indizes vor `next`, wenn zuletzt bis einschließlich `end - 1` geschrieben wurde.
fn missing(end: Option<u64>, next: u64, max: u64) -> std::ops::Range<u64> {
    match end {
        Some(end) if next > end && next - end <= max => end..next,
        _ => next..next,
    }
}

/// Lückenfüller eines Grain-Schreibers. Gehört genau zu **einem** Schreiber und lebt nicht länger als dieser.
#[derive(Default)]
pub struct GrainGaps {
    /// Index und Ringplatz des zuletzt geschriebenen Grains.
    last: Option<(u64, *const u8, usize)>,
    /// Beim letzten [`GrainGaps::write`] nachgeschriebene Grains.
    pub filled: u64,
}

// SAFETY: Der Zeiger zeigt in den gemeinsamen Speicher des Flusses, der an den Schreiber gebunden ist; beide wandern gemeinsam
// in den Schreib-Thread, und nur dieser greift zu.
unsafe impl Send for GrainGaps {}

impl GrainGaps {
    /// Schreibt Grain `index`: erst die kurze Lücke davor (mit dem vorigen Grain), dann `render` in das neue. Gibt `render`
    /// `false` zurück, wird `index` nicht geschrieben (`Ok(false)`).
    pub fn write(&mut self, writer: &mxl::GrainWriter, index: u64, render: impl FnOnce(&mut [u8]) -> bool) -> mxl::Result<bool> {
        self.filled = 0;
        if let Some((last, previous, len)) = self.last {
            for gap in missing(Some(last + 1), index, MAX_GRAIN_FILL) {
                let mut access = writer.open_grain(gap)?;
                let payload = access.payload_mut();
                let n = payload.len().min(len);
                let target = payload.as_mut_ptr();
                // SAFETY: `previous` ist der Platz eines früheren Grains desselben Schreibers; der Ring ist länger als die
                // größte Lücke, beide Plätze sind also verschieden.
                unsafe { std::ptr::copy(previous, target, n) };
                let total = access.total_slices();
                access.commit(total)?;
                self.last = Some((gap, target, n));
                self.filled += 1;
            }
        }
        let mut access = writer.open_grain(index)?;
        let payload = access.payload_mut();
        let (slot, len) = (payload.as_ptr(), payload.len());
        if !render(payload) {
            return Ok(false);
        }
        let total = access.total_slices();
        access.commit(total)?;
        self.last = Some((index, slot, len));
        Ok(true)
    }
}

/// Lückenfüller eines Sample-Schreibers.
#[derive(Default)]
pub struct SampleGaps {
    /// Erster noch nicht geschriebener Index.
    end: Option<u64>,
}

impl SampleGaps {
    /// Vor dem Schreiben eines Blocks ab `first` aufrufen: füllt eine kurze Lücke davor mit Stille.
    pub fn fill(&mut self, writer: &mxl::SamplesWriter, first: u64) {
        let mut gap = missing(self.end, first, MAX_SAMPLE_FILL);
        while !gap.is_empty() {
            let count = (gap.end - gap.start).min(SILENCE_BLOCK);
            let Ok(mut access) = writer.open_block(gap.start, count as usize) else { return };
            for channel in 0..access.channels() {
                if let Ok((a, b)) = access.channel_data_mut(channel) {
                    a.fill(0);
                    b.fill(0);
                }
            }
            if access.commit().is_err() {
                return;
            }
            gap.start += count;
            self.end = Some(gap.start);
        }
    }

    /// Nach dem Schreiben eines Blocks.
    pub fn wrote(&mut self, first: u64, count: usize) {
        self.end = Some(first + count as u64);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn only_short_gaps_are_filled() {
        assert_eq!(missing(Some(11), 11, 8), 11..11);
        assert_eq!(missing(Some(11), 12, 8), 11..12, "ein verworfenes Duplikat");
        assert_eq!(missing(Some(11), 19, 8), 11..19);
        assert!(missing(Some(11), 20, 8).is_empty(), "Ausfall bleibt sichtbar");
        assert!(missing(Some(11), 9, 8).is_empty(), "nie rückwärts");
        assert!(missing(None, 500, 8).is_empty());
    }

    /// Jeder zweite Index wird ausgelassen (25 → 50): danach ist jeder Index gültig und trägt das vorige Bild bzw. Stille.
    #[test]
    #[ignore = "braucht libmxl (deploy/dev/mxl.env)"]
    fn live_every_index_is_readable_after_gaps() {
        use crate::mxlsamples::ReadBlock;
        use std::time::Duration;
        let dir = format!("/dev/shm/omp-gap-test-{}", std::process::id());
        let _ = std::fs::remove_dir_all(&dir);
        std::fs::create_dir_all(&dir).unwrap();
        let ctx = crate::mxl::MxlContext::new(&dir).unwrap();
        let (vid, aud) = ("00000000-0000-4000-8000-0000000000f1", "00000000-0000-4000-8000-0000000000f2");
        let video = crate::mxl::data_flow_def(vid, "v", "Test", 50, 1);
        let (w, _, _) = ctx.instance().create_flow_writer(&video, None).unwrap();
        let grains = w.to_grain_writer().unwrap();
        let mut gaps = GrainGaps::default();
        let rate = mxl_sys::Rational { numerator: 50, denominator: 1 };
        let start = ctx.instance().get_current_index(&rate) - 20;
        for k in 0..5u64 {
            assert!(gaps.write(&grains, start + 2 * k, |p| { p[0] = k as u8 + 1; true }).unwrap());
        }
        let reader = ctx.instance().create_flow_reader(vid).unwrap().to_grain_reader().unwrap();
        for i in 0..9u64 {
            let g = reader.get_complete_grain(start + i, Duration::from_millis(100)).unwrap();
            assert!(!crate::mxl::grain_invalid(g.flags), "Index {i} ungültig");
            assert_eq!(g.payload[0], (i / 2) as u8 + 1, "Index {i}");
        }

        let (w, _, _) = ctx.instance().create_flow_writer(&crate::mxl::audio_flow_def(aud, "a", 48000, 1), None).unwrap();
        let samples = w.to_samples_writer().unwrap();
        let mut gaps = SampleGaps::default();
        let start = ctx.ns_to_index(ctx.now_ns(), 48000, 1).unwrap() - 4800;
        for first in [start, start + 960] {
            gaps.fill(&samples, first);
            let mut a = samples.open_block(first, 480).unwrap();
            let (x, y) = a.channel_data_mut(0).unwrap();
            x.iter_mut().chain(y.iter_mut()).for_each(|b| *b = 0x3f);
            a.commit().unwrap();
            gaps.wrote(first, 480);
        }
        let r = ctx.instance().create_flow_reader(aud).unwrap().to_samples_reader().unwrap();
        let d = r.read_block(start, 1440, Duration::from_millis(100)).unwrap();
        let (x, y) = d.channel_data(0).unwrap();
        let bytes: Vec<u8> = x.iter().chain(y).copied().collect();
        assert!(bytes[..1920].iter().all(|&b| b == 0x3f) && bytes[1920..3840].iter().all(|&b| b == 0) && bytes[3840..].iter().all(|&b| b == 0x3f));
        let _ = std::fs::remove_dir_all(&dir);
    }
}
