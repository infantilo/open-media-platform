//! Einheitliche Zähler je Ein-/Ausgang: was durchging, was fehlte, was abgewiesen wurde. Die Medienwege (`omp-mediaio`)
//! zählen, das Node-SDK sendet den Stand im Health-Ereignis — kein Node muss dafür etwas tun. Nur Atomics auf dem
//! Medienpfad; Zähler laufen seit Prozessstart, ausgewertet wird der Zuwachs.

use std::sync::atomic::{AtomicU64, Ordering::Relaxed};
use std::collections::VecDeque;
use std::sync::{Arc, Mutex, OnceLock};
use std::time::{Instant, SystemTime, UNIX_EPOCH};

/// Flugschreiber je Anschluss: so lange werden einzelne Einheiten festgehalten.
const RING_US: u64 = 60_000_000;
const RING_MAX: usize = 6000;

/// Ausgang einer Einheit im Flugschreiber.
const OK: u8 = 0;
const SKIPPED: u8 = 1;
const REJECTED: u8 = 2;

#[derive(Debug)]
pub struct PortStat {
    /// (Index, Ankunft in µs seit 1970, Länge, Ausgang). Die Sperre wird auf dem Medienweg nie abgewartet.
    ring: Mutex<VecDeque<(u64, u64, u32, u8)>>,
    dir: &'static str,
    flow: String,
    units: AtomicU64,
    missed: AtomicU64,
    rejected: AtomicU64,
    overrun: AtomicU64,
    skipped_ok: AtomicU64,
    /// Nächster erwarteter Index (0 = noch keiner).
    next: AtomicU64,
    /// Letzte Einheit, in ms seit Prozessstart, plus 1 (0 = nie).
    last_ms: AtomicU64,
}

fn start() -> Instant {
    static START: OnceLock<Instant> = OnceLock::new();
    *START.get_or_init(Instant::now)
}

fn ports() -> &'static Mutex<Vec<std::sync::Weak<PortStat>>> {
    static PORTS: OnceLock<Mutex<Vec<std::sync::Weak<PortStat>>>> = OnceLock::new();
    PORTS.get_or_init(Default::default)
}

/// Zähler für einen Flow (`dir`: "in" oder "out"). Solange einer lebt, teilen sich alle denselben; er verschwindet, wenn
/// niemand ihn mehr hält.
pub fn register(dir: &'static str, flow: &str) -> Arc<PortStat> {
    let mut list = ports().lock().unwrap_or_else(|p| p.into_inner());
    list.retain(|w| w.strong_count() > 0);
    if let Some(p) = list.iter().filter_map(std::sync::Weak::upgrade).find(|p| p.dir == dir && p.flow == flow) {
        return p;
    }
    let p = Arc::new(PortStat {
        ring: Default::default(),
        dir,
        flow: flow.to_string(),
        units: AtomicU64::new(0),
        missed: AtomicU64::new(0),
        rejected: AtomicU64::new(0),
        overrun: AtomicU64::new(0),
        skipped_ok: AtomicU64::new(0),
        next: AtomicU64::new(0),
        last_ms: AtomicU64::new(0),
    });
    list.push(Arc::downgrade(&p));
    p
}

impl PortStat {
    /// Eine Einheit (Bild: `len` 1, Ton: `len` Samples) am Index `index` ist durch. Eine Lücke davor zählt als verpasst,
    /// bei absichtlich geparktem Ausgang (`parked`) als erlaubt ausgelassen.
    pub fn unit(&self, index: u64, len: u64, parked: bool) {
        let len = len.max(1);
        let next = self.next.swap(index + len, Relaxed);
        if next != 0 && index > next {
            let gap = (index - next).div_ceil(len);
            if parked { &self.skipped_ok } else { &self.missed }.fetch_add(gap, Relaxed);
        }
        self.record(index, len, if parked { SKIPPED } else { OK });
        self.units.fetch_add(1, Relaxed);
        self.last_ms.store(start().elapsed().as_millis() as u64 + 1, Relaxed);
    }

    /// Eine Einheit, die bewusst nicht weitergegeben wird (gedrosselte Vorschau, nicht gebraucht, von der Quelle
    /// ausgelassen und dort schon gezählt): kein Verlust an dieser Stelle.
    pub fn skip(&self, index: u64, len: u64) {
        let next = self.next.load(Relaxed);
        if next != 0 {
            self.next.store(next.max(index + len.max(1)), Relaxed);
        }
        self.skipped_ok.fetch_add(1, Relaxed);
        self.record(index, len, SKIPPED);
    }

    /// Schreiben oder Weitergeben ist gescheitert.
    pub fn rejected(&self, index: u64, len: u64) {
        let next = self.next.load(Relaxed);
        if next != 0 {
            // Sonst zählte dieselbe Einheit beim nächsten Erfolg noch einmal als verpasst.
            self.next.store(next.max(index + len.max(1)), Relaxed);
        }
        self.rejected.fetch_add(1, Relaxed);
        self.record(index, len, REJECTED);
    }

    /// `n` Einheiten bewusst übersprungen, weil die Bearbeitung nicht nachkam. Die folgende Lücke zählt nicht doppelt.
    pub fn overrun(&self, n: u64) {
        self.overrun.fetch_add(n, Relaxed);
        self.next.store(0, Relaxed);
    }

    fn record(&self, index: u64, len: u64, outcome: u8) {
        // Liest gerade jemand den Ring, fehlt diese eine Zeile — das ist billiger als ein wartender Medienweg.
        let Ok(mut ring) = self.ring.try_lock() else { return };
        let now = SystemTime::now().duration_since(UNIX_EPOCH).map_or(0, |d| d.as_micros() as u64);
        while ring.len() >= RING_MAX || ring.front().is_some_and(|r| r.1 + RING_US < now) {
            ring.pop_front();
        }
        ring.push_back((index, now, len.min(u32::MAX as u64) as u32, outcome));
    }

    /// Stand (verpasst, abgewiesen) — für Verbraucher im selben Prozess.
    pub fn losses(&self) -> (u64, u64) {
        (self.missed.load(Relaxed), self.rejected.load(Relaxed))
    }

    fn json(&self, now_ms: u64) -> serde_json::Value {
        let mut v = serde_json::json!({
            "dir": self.dir, "flow": self.flow, "units": self.units.load(Relaxed), "missed": self.missed.load(Relaxed),
            "rejected": self.rejected.load(Relaxed), "overrun": self.overrun.load(Relaxed), "skippedOk": self.skipped_ok.load(Relaxed),
        });
        let last = self.last_ms.load(Relaxed);
        if last > 0 {
            v["lastAgoMs"] = (now_ms + 1).saturating_sub(last).into();
        }
        v
    }
}

/// Stand aller Ein-/Ausgänge dieses Prozesses (höchstens 64, damit das Health-Ereignis klein bleibt).
pub fn snapshot() -> Vec<serde_json::Value> {
    let now = start().elapsed().as_millis() as u64;
    let list = ports().lock().unwrap_or_else(|p| p.into_inner());
    list.iter().filter_map(std::sync::Weak::upgrade).take(64).map(|p| p.json(now)).collect()
}

/// Flugschreiber aller Ein-/Ausgänge: `{"ports": [{"dir","flow","frames": [[index, µs, len, ausgang]]}]}`.
pub fn rings() -> serde_json::Value {
    let list = ports().lock().unwrap_or_else(|p| p.into_inner());
    let ports: Vec<_> = list.iter().filter_map(std::sync::Weak::upgrade).take(64).collect();
    drop(list);
    let out: Vec<_> = ports
        .iter()
        .map(|p| {
            let frames: Vec<_> = p.ring.lock().unwrap_or_else(|e| e.into_inner()).iter().copied().collect();
            serde_json::json!({"dir": p.dir, "flow": p.flow, "frames": frames})
        })
        .collect();
    serde_json::json!({ "ports": out })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn gaps_are_counted_in_units_and_parked_gaps_are_allowed() {
        let p = register("in", "a");
        for i in [10, 11, 14, 15] {
            p.unit(i, 1, false);
        }
        p.unit(19, 1, true);
        // Gedrosselter Leser: ausgelassene Bilder sind kein Verlust.
        p.skip(20, 1);
        p.skip(21, 1);
        p.unit(22, 1, false);
        // Abgewiesen zählt nur einmal.
        let r = register("in", "r");
        r.unit(1, 1, false);
        r.rejected(2, 1);
        r.unit(3, 1, false);
        assert_eq!(r.losses(), (0, 1));
        // Ton: Blöcke zu 480 Samples, ein Block fehlt.
        let a = register("out", "a");
        a.unit(960, 480, false);
        a.unit(1920, 480, false);
        // Aufschließen nach Überlast zählt nur einmal.
        a.overrun(3);
        a.unit(9600, 480, false);
        let s = snapshot();
        let get = |d: &str| s.iter().find(|v| v["dir"] == d && v["flow"] == "a").unwrap().clone();
        assert_eq!((get("in")["units"].as_u64(), get("in")["missed"].as_u64(), get("in")["skippedOk"].as_u64()), (Some(6), Some(2), Some(5)));
        assert_eq!((get("out")["missed"].as_u64(), get("out")["overrun"].as_u64()), (Some(1), Some(3)));
        assert!(Arc::ptr_eq(&p, &register("in", "a")));
        drop(a);
        assert!(snapshot().iter().all(|v| !(v["dir"] == "out" && v["flow"] == "a")));
    }

    #[test]
    fn counting_is_cheap() {
        let p = register("in", "bench");
        let t = Instant::now();
        for i in 1..=100_000 {
            p.unit(i, 1, false);
        }
        assert!(t.elapsed().as_micros() < 100_000, "{:?}", t.elapsed());
    }
}

/// Klassen des Rechenzeit-Histogramms: 0,1 ms bis rund 1 s, je Klasse Faktor 4^(1/5) (≈ 1,32).
const BUCKETS: usize = 34;

fn bucket_upper_ms(i: usize) -> f64 {
    0.1 * 2f64.powf(i as f64 * 0.4)
}

/// Rechenzeit eines Arbeitsschritts je Bild gegen sein Budget. Ein Histogramm statt Einzelwerten; jedes `work_snapshot`
/// beginnt von vorn, die Werte gelten also für den Zeitraum seit der letzten Meldung.
#[derive(Debug)]
pub struct WorkStat {
    name: &'static str,
    budget_ms: f64,
    counts: [AtomicU64; BUCKETS],
    max_us: AtomicU64,
}

fn works() -> &'static Mutex<Vec<std::sync::Weak<WorkStat>>> {
    static WORKS: OnceLock<Mutex<Vec<std::sync::Weak<WorkStat>>>> = OnceLock::new();
    WORKS.get_or_init(Default::default)
}

pub fn register_work(name: &'static str, budget_ms: f64) -> Arc<WorkStat> {
    let w = Arc::new(WorkStat { name, budget_ms, counts: std::array::from_fn(|_| AtomicU64::new(0)), max_us: AtomicU64::new(0) });
    let mut list = works().lock().unwrap_or_else(|p| p.into_inner());
    list.retain(|w| w.strong_count() > 0);
    list.push(Arc::downgrade(&w));
    w
}

impl WorkStat {
    pub fn record(&self, took: std::time::Duration) {
        let ms = took.as_secs_f64() * 1000.0;
        let i = if ms <= 0.1 { 0 } else { (((ms / 0.1).log2() / 0.4).ceil() as usize).min(BUCKETS - 1) };
        self.counts[i].fetch_add(1, Relaxed);
        self.max_us.fetch_max(took.as_micros() as u64, Relaxed);
    }

    fn take(&self) -> Option<serde_json::Value> {
        let counts: Vec<u64> = self.counts.iter().map(|c| c.swap(0, Relaxed)).collect();
        let max = self.max_us.swap(0, Relaxed) as f64 / 1000.0;
        let total: u64 = counts.iter().sum();
        if total == 0 {
            return None;
        }
        // Perzentil = Obergrenze der Klasse, nie über dem gemessenen Höchstwert.
        let pct = |q: f64| {
            let want = (total as f64 * q).ceil() as u64;
            let mut seen = 0;
            let i = counts.iter().position(|c| {
                seen += c;
                seen >= want
            });
            (bucket_upper_ms(i.unwrap_or(BUCKETS - 1)).min(max) * 10.0).round() / 10.0
        };
        Some(serde_json::json!({"name": self.name, "budgetMs": self.budget_ms, "wallP50": pct(0.5), "wallP99": pct(0.99), "wallMax": (max * 10.0).round() / 10.0}))
    }
}

pub fn work_snapshot() -> Vec<serde_json::Value> {
    let list = works().lock().unwrap_or_else(|p| p.into_inner());
    list.iter().filter_map(std::sync::Weak::upgrade).filter_map(|w| w.take()).collect()
}

#[cfg(test)]
mod work_tests {
    use super::*;
    use std::time::Duration;

    #[test]
    fn percentiles_follow_the_distribution_and_reset() {
        let w = register_work("t", 40.0);
        for _ in 0..98 {
            w.record(Duration::from_millis(10));
        }
        w.record(Duration::from_millis(90));
        w.record(Duration::from_millis(90));
        let v = work_snapshot().into_iter().find(|v| v["name"] == "t").unwrap();
        let get = |k: &str| v[k].as_f64().unwrap();
        assert!((10.0..14.0).contains(&get("wallP50")), "{v}");
        assert!((70.0..=90.0).contains(&get("wallP99")), "{v}");
        assert_eq!(get("wallMax"), 90.0);
        assert!(work_snapshot().iter().all(|v| v["name"] != "t"));
    }

    #[test]
    fn ring_keeps_index_and_outcome() {
        let p = register("in", "ring");
        p.unit(5, 1, false);
        p.skip(6, 1);
        p.rejected(7, 1);
        let v = rings();
        let port = v["ports"].as_array().unwrap().iter().find(|p| p["flow"] == "ring").unwrap().clone();
        let f: Vec<(u64, u64)> = port["frames"].as_array().unwrap().iter().map(|r| (r[0].as_u64().unwrap(), r[3].as_u64().unwrap())).collect();
        assert_eq!(f, [(5, 0), (6, 1), (7, 2)]);
    }
}
