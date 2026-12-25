//! Einheitliche Zähler je Ein-/Ausgang: was durchging, was fehlte, was abgewiesen wurde. Die Medienwege (`omp-mediaio`)
//! zählen, das Node-SDK sendet den Stand im Health-Ereignis — kein Node muss dafür etwas tun. Nur Atomics auf dem
//! Medienpfad; Zähler laufen seit Prozessstart, ausgewertet wird der Zuwachs.

use std::sync::atomic::{AtomicU64, Ordering::Relaxed};
use std::sync::{Arc, Mutex, OnceLock};
use std::time::Instant;

#[derive(Debug)]
pub struct PortStat {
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
    }

    /// Schreiben oder Weitergeben ist gescheitert.
    pub fn rejected(&self) {
        self.rejected.fetch_add(1, Relaxed);
    }

    /// `n` Einheiten bewusst übersprungen, weil die Bearbeitung nicht nachkam. Die folgende Lücke zählt nicht doppelt.
    pub fn overrun(&self, n: u64) {
        self.overrun.fetch_add(n, Relaxed);
        self.next.store(0, Relaxed);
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
