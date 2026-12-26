//! **IS-05 am MXL-Sender → Schreiber** (AMWA BCP-007-03 v1.0, „Senders“: `master_enable` `false` MUSS das Schreiben stoppen,
//! `true` starten; `mxl_flow_id` kann vorgegeben werden). Das Node-SDK setzt hier den Wunsch je Flow, die Schreiber in
//! `omp-mediaio` fragen ihn vor jedem Schreiben ab. Schlüssel ist immer die **eigene** Flow-ID des Ausgangs, auch wenn er
//! gerade auf eine vorgegebene ID schreibt. Liegt in diesem Crate, weil beide Seiten es schon einbinden.

use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};

pub struct FlowCtl {
    enabled: AtomicBool,
    target: Mutex<Option<String>>,
    /// Steigt bei jedem Wechsel des Ziels: der Schreiber vergleicht nur diese Zahl.
    generation: AtomicU64,
}

impl FlowCtl {
    pub fn enabled(&self) -> bool {
        self.enabled.load(Ordering::Relaxed)
    }

    /// Vorgegebene Flow-ID, `None` = die eigene.
    pub fn target(&self) -> Option<String> {
        self.target.lock().expect("lock poisoned").clone()
    }

    pub fn generation(&self) -> u64 {
        self.generation.load(Ordering::Acquire)
    }

    pub fn set(&self, enabled: bool, target: Option<&str>) {
        self.enabled.store(enabled, Ordering::Relaxed);
        let mut current = self.target.lock().expect("lock poisoned");
        if current.as_deref() != target {
            *current = target.map(str::to_string);
            self.generation.fetch_add(1, Ordering::Release);
        }
    }
}

static REGISTRY: Mutex<Vec<(String, Arc<FlowCtl>)>> = Mutex::new(Vec::new());

/// Steuerung des Flusses `flow_id` (legt sie an: läuft, eigene ID).
pub fn handle(flow_id: &str) -> Arc<FlowCtl> {
    let mut registry = REGISTRY.lock().expect("lock poisoned");
    if let Some((_, ctl)) = registry.iter().find(|(id, _)| id == flow_id) {
        return ctl.clone();
    }
    let ctl = Arc::new(FlowCtl { enabled: AtomicBool::new(true), target: Mutex::new(None), generation: AtomicU64::new(0) });
    registry.push((flow_id.to_string(), ctl.clone()));
    ctl
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn same_flow_shares_state_and_target_changes_are_counted() {
        let a = handle("flowctl-test");
        assert!(a.enabled() && a.target().is_none());
        handle("flowctl-test").set(false, Some("x"));
        assert!(!a.enabled());
        assert_eq!(a.target().as_deref(), Some("x"));
        let generation = a.generation();
        a.set(true, Some("x"));
        assert_eq!(a.generation(), generation, "gleiches Ziel zählt nicht");
        a.set(true, None);
        assert_eq!(a.generation(), generation + 1);
    }
}
