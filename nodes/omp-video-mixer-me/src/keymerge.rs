//! Fill und Key eines externen Keyers zu einem AYUV-Bild mit Alpha verbinden, gepaart nach **Ursprungszeit**.
//!
//! `alphacombine` paart nach Reihenfolge: beginnt einer der beiden Leser ein Bild später oder verwirft er eines, bleibt die
//! Key-Ebene dauerhaft gegen den Fill versetzt. Hier wartet ein Bild auf sein Gegenstück; hat es keines, entfällt es.
//!
//! Pausiert die Grafikquelle (Grafik AUS, Schreiber angehalten), wird das letzte Bild im Takt wiederholt (nur eine Referenz):
//! ein stummes Pad ließe den `compositor` bei jedem Bild bis zu seinem Timeout warten.

use gstreamer as gst;
use gstreamer::prelude::*;
use std::collections::VecDeque;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

/// Höchstens so viele Bilder warten auf ihr Gegenstück.
const MAX_WAITING: usize = 8;

#[derive(Default)]
struct Pairs {
    fill: VecDeque<gst::Buffer>,
    key: VecDeque<gst::Buffer>,
    last: Option<gst::Buffer>,
    /// Abstand zwischen Zeitstempel und Ankunft des letzten echten Paars.
    lag: u64,
}

fn pts(b: &gst::Buffer) -> u64 {
    b.pts().map_or(0, |t| t.nseconds())
}

/// Woran Fill und Key sich erkennen: die Ursprungszeit aus dem MXL-Index. Jeder der beiden Leser bestimmt seine Latenz selbst;
/// unterscheiden sie sich um ganze Bilder, trägt dasselbe Bild zwei verschiedene Zeitstempel und der Key liefe dauerhaft
/// versetzt (am 2027-01-01 nach einer Pause der Grafik gemessen: 1 bis 2 Bilder). Ohne Stempel zählt der Zeitstempel.
fn identity(b: &gst::Buffer) -> u64 {
    crate::pipeline::origin_tai(b).unwrap_or_else(|| pts(b))
}

/// Wie viele Bilder nach dem Zeitstempel `last` überfällig sind; eine halbe Bilddauer Verspätung ist erlaubt.
fn overdue(now: u64, last: u64, lag: u64, period: u64) -> u64 {
    now.saturating_sub(last + lag + period / 2) / period
}

impl Pairs {
    /// Nimmt ein Bild an; liefert das jüngste fertige Paar. `period`: Bilddauer in ns.
    fn add(&mut self, key: bool, buffer: gst::Buffer, period: u64) -> Vec<(gst::Buffer, gst::Buffer)> {
        let side = if key { &mut self.key } else { &mut self.fill };
        side.push_back(buffer);
        if side.len() > MAX_WAITING {
            side.pop_front();
        }
        let mut out = Vec::new();
        while let (Some(f), Some(k)) = (self.fill.front().map(identity), self.key.front().map(identity)) {
            if f.abs_diff(k) < period / 2 {
                out.extend(self.fill.pop_front().zip(self.key.pop_front()));
            } else if f < k {
                self.fill.pop_front();
            } else {
                self.key.pop_front();
            }
        }
        out
    }
}

/// Schreibt den Key als Alpha in das AYUV-Fill-Bild. Passt die Größe nicht zusammen, wird das Bild durchsichtig.
fn merge(mut fill: gst::Buffer, key: &gst::Buffer, width: usize) -> Option<gst::Buffer> {
    let alpha = key.map_readable().ok()?;
    let mut pixels = fill.make_mut().map_writable().ok()?;
    omp_mediaio::v210::set_alpha(&mut pixels, &alpha, width);
    drop(pixels);
    Some(fill)
}

/// Lebt mit der Pipeline; `Drop` beendet den Wiederhol-Thread.
pub struct KeyMerge {
    stop: Arc<AtomicBool>,
}

impl Drop for KeyMerge {
    fn drop(&mut self) {
        self.stop.store(true, Ordering::Relaxed);
    }
}

/// Hängt an `fill` (AYUV) und `key` (GRAY8) je ein `appsink` und liefert das `appsrc` mit dem fertigen Bild.
pub fn attach(
    pipeline: &gst::Pipeline,
    fill: &gst::Element,
    key: &gst::Element,
    width: u32,
    period: Duration,
) -> Result<(gst::Element, KeyMerge), String> {
    let period_ns = period.as_nanos() as u64;
    let appsrc = gstreamer_app::AppSrc::builder().is_live(true).format(gst::Format::Time).block(false).build();
    appsrc.set_property("max-buffers", 3u64);
    appsrc.set_property("max-bytes", 0u64);
    appsrc.set_property_from_str("leaky-type", "downstream");
    pipeline.add(&appsrc).map_err(|e| format!("add keyer merge: {e}"))?;

    let pairs = Arc::new(Mutex::new(Pairs::default()));
    for (is_key, upstream) in [(false, fill), (true, key)] {
        let (pairs, out) = (pairs.clone(), appsrc.clone());
        let sink = gstreamer_app::AppSink::builder().sync(false).async_(false).max_buffers(2).build();
        // Hielte sonst ebenfalls eine Referenz auf das Bild.
        sink.set_property("enable-last-sample", false);
        sink.set_callbacks(
            gstreamer_app::AppSinkCallbacks::builder()
                .new_sample(move |sink| {
                    let sample = sink.pull_sample().map_err(|_| gst::FlowError::Eos)?;
                    if !is_key
                        && let Some(caps) = sample.caps()
                        && out.caps().as_deref() != Some(caps)
                    {
                        out.set_caps(Some(&caps.to_owned()));
                    }
                    let Some(buffer) = sample.buffer_owned() else { return Ok(gst::FlowSuccess::Ok) };
                    // Sonst hielte der `Sample` eine zweite Referenz und `merge` müsste das Bild kopieren.
                    drop(sample);
                    let mut p = pairs.lock().unwrap_or_else(|e| e.into_inner());
                    for (fill, key) in p.add(is_key, buffer, period_ns) {
                        if let Some(b) = merge(fill, &key, width as usize) {
                            p.lag = out.current_running_time().map_or(0, |n| n.nseconds().saturating_sub(pts(&b)));
                            p.last = Some(b.clone());
                            let _ = out.push_buffer(b);
                        }
                    }
                    Ok(gst::FlowSuccess::Ok)
                })
                .build(),
        );
        pipeline.add(&sink).map_err(|e| format!("add keyer merge sink: {e}"))?;
        upstream.link(&sink).map_err(|e| format!("link keyer merge sink: {e}"))?;
    }

    let stop = Arc::new(AtomicBool::new(false));
    let (stopped, out) = (stop.clone(), appsrc.clone());
    std::thread::Builder::new()
        .name("key-repeat".into())
        .spawn(move || {
            while !stopped.load(Ordering::Relaxed) {
                std::thread::sleep(period / 2);
                let Some(now) = out.current_running_time() else { continue };
                let mut p = pairs.lock().unwrap_or_else(|e| e.into_inner());
                let Some(mut b) = p.last.clone() else { continue };
                let missing = overdue(now.nseconds(), pts(&b), p.lag, period_ns);
                if missing > 0 {
                    // War dieser Thread lange nicht dran: gleich an die richtige Stelle, keinen Schwall nachliefern.
                    let next = pts(&b) + missing * period_ns;
                    b.make_mut().set_pts(gst::ClockTime::from_nseconds(next));
                    p.last = Some(b.clone());
                    let _ = out.push_buffer(b);
                }
            }
        })
        .map_err(|e| format!("Thread key-repeat: {e}"))?;
    Ok((appsrc.upcast(), KeyMerge { stop }))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn frame(n: u64, value: u8) -> gst::Buffer {
        let mut b = gst::Buffer::from_slice([value; 16]);
        b.make_mut().set_pts(gst::ClockTime::from_mseconds(n * 40));
        b
    }

    #[test]
    fn paart_nach_zeitstempel_auch_wenn_eine_seite_spaeter_beginnt() {
        gst::init().unwrap();
        let mut p = Pairs::default();
        let mut got = Vec::new();
        for n in 0..6 {
            got.extend(p.add(false, frame(n, 0), 40_000_000));
        }
        // Der Key beginnt erst mit Bild 2, Bild 4 fehlt ihm.
        for n in [2, 3, 5] {
            got.extend(p.add(true, frame(n, 0), 40_000_000));
        }
        let got: Vec<_> = got.iter().map(|(f, k)| (pts(f) / 40_000_000, pts(k) / 40_000_000)).collect();
        assert_eq!(got, [(2, 2), (3, 3), (5, 5)]);
    }

    #[test]
    fn paart_nach_ursprung_wenn_die_leser_verschiedene_latenz_haben() {
        gst::init().unwrap();
        // Bild `n` aus dem Fluss, vom Leser um `late` Bilder später gestempelt.
        let read = |n: u64, late: u64| {
            let mut b = frame(n + late, 0);
            let origin = gst::ClockTime::from_mseconds(1_000_000 + n * 40);
            gst::ReferenceTimestampMeta::add(b.make_mut(), &omp_mediaio::mxl::tai_reference_caps(), origin, gst::ClockTime::NONE);
            b
        };
        let mut p = Pairs::default();
        let mut got = Vec::new();
        for n in 0..5 {
            got.extend(p.add(false, read(n, 1), 40_000_000));
            got.extend(p.add(true, read(n, 3), 40_000_000));
        }
        assert_eq!(got.len(), 5);
        assert!(got.iter().all(|(f, k)| identity(f) == identity(k)));
    }

    #[test]
    fn eine_stumme_seite_sammelt_nicht_an() {
        gst::init().unwrap();
        let mut p = Pairs::default();
        for n in 0..100 {
            assert!(p.add(false, frame(n, 0), 40_000_000).is_empty());
        }
        assert_eq!(p.fill.len(), MAX_WAITING);
    }

    #[test]
    fn wiederholt_erst_wenn_ein_bild_ueberfaellig_ist() {
        // Letztes Bild 1000, kam mit 30 Verzug an, Bilddauer 40: das nächste wäre um 1070 da, spätestens 1090.
        assert_eq!(overdue(1070, 1000, 30, 40), 0);
        assert_eq!(overdue(1089, 1000, 30, 40), 0);
        assert_eq!(overdue(1090, 1000, 30, 40), 1);
        assert_eq!(overdue(1500, 1000, 30, 40), 11);
        assert_eq!(overdue(900, 1000, 30, 40), 0);
    }

    #[test]
    fn key_wird_alpha() {
        gst::init().unwrap();
        // 4×1 Bildpunkte
        let out = merge(frame(1, 7), &gst::Buffer::from_slice([0u8, 128, 255, 1]), 4).unwrap();
        assert_eq!(out.map_readable().unwrap().as_slice(), [0, 7, 7, 7, 128, 7, 7, 7, 255, 7, 7, 7, 1, 7, 7, 7]);
        // Andere Größe: durchsichtig
        let out = merge(frame(1, 7), &gst::Buffer::from_slice([255u8; 2]), 4).unwrap();
        assert!(out.map_readable().unwrap().chunks(4).all(|p| p == [0, 7, 7, 7]));
    }
}
