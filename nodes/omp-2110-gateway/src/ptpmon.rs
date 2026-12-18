//! PTP je Node (Kapitel 115.8): Parameter, Grandmaster-Wechsel, Alarme, Health-Feld und IS-04 `clocks`. Gemeinsam für das
//! 2110- und das AES67-Gateway. Die Haltezeit für „nicht synchron“ ist eine OMP-Vorgabe, kein Normwert.

use crate::redundancy::{Alert, Outcome};
use omp_mediaio::ptp::{gmid, PtpStats};
use omp_node_sdk::{HealthLevel, ParamSpec, ParamType};
use serde_json::{json, Value};
use std::sync::Mutex;
use std::time::{Duration, Instant};

const UNLOCKED_HOLD: Duration = Duration::from_secs(5);
/// Meldet der PTP-Client so lange keine Messung mehr, gilt der Master als weg. GStreamers `is_synced()` bleibt nach dem Verlust
/// des Masters wahr (Holdover), die Uhr allein verrät den Ausfall also nicht (mit dem PTP-Simulator beobachtet, 2026-12-18).
/// Großzügig, weil die Messungen an die Delay-Abfragen gebunden sind; OMP-Vorgabe, kein Normwert.
const MASTER_SILENT: Duration = Duration::from_secs(10);

#[derive(Default)]
struct State {
    synced: bool,
    stats: PtpStats,
    changed_at: Option<Instant>,
    unlocked_since: Option<Instant>,
    alarm: bool,
    clocks: Option<Vec<Value>>,
    message: String,
}

pub struct PtpMon {
    domain: Option<u32>,
    state: Mutex<State>,
}

pub struct Sync {
    /// Für BCP-008 `externalSynchronizationStatus`.
    pub level: HealthLevel,
    pub message: String,
}

impl PtpMon {
    pub fn new(domain: Option<u32>) -> Self {
        PtpMon { domain, state: Default::default() }
    }

    /// Ein Takt. `synced = None`: keine PTP-Uhr aktiv (nicht eingerichtet oder Ausgang noch nicht verbunden).
    pub fn tick(&self, synced: Option<bool>, delay: Duration, out: &mut Outcome) -> Sync {
        let stats = self.domain.map(omp_mediaio::ptp::stats).unwrap_or_default();
        self.evaluate(Instant::now(), synced, stats, delay, out)
    }

    fn evaluate(&self, now: Instant, synced: Option<bool>, stats: PtpStats, delay: Duration, out: &mut Outcome) -> Sync {
        let (Some(domain), Some(synced)) = (self.domain, synced) else {
            return Sync { level: HealthLevel::Neutral, message: "PTP nicht in Verwendung".to_string() };
        };
        let silent = stats.updated.is_some_and(|u| now.saturating_duration_since(u) > MASTER_SILENT);
        let synced = synced && !silent;
        let mut s = self.state.lock().expect("lock poisoned");
        let alert = |kind, state, severity, message: String| Alert { kind, state, severity, message };
        if let (Some(old), Some(new)) = (s.stats.grandmaster, stats.grandmaster) {
            if old != new {
                s.changed_at = Some(now);
                out.alerts.push(alert("ptp-gm-changed", "raised", "warning", format!("PTP-Domain {domain}: Grandmaster wechselte von {} zu {}", gmid(old), gmid(new))));
            }
        }
        let keep = stats.grandmaster.or(s.stats.grandmaster);
        s.stats = stats;
        s.stats.grandmaster = keep;
        s.synced = synced;
        if synced {
            s.unlocked_since = None;
            if s.alarm {
                s.alarm = false;
                out.alerts.push(alert("ptp-unlocked", "cleared", "error", format!("PTP-Domain {domain}: wieder synchron")));
            }
        } else {
            let since = *s.unlocked_since.get_or_insert(now);
            if !s.alarm && now.duration_since(since) >= UNLOCKED_HOLD {
                s.alarm = true;
                out.alerts.push(alert("ptp-unlocked", "raised", "error", format!("PTP-Domain {domain}: nicht synchron{}", if silent { " (Master meldet sich nicht mehr)" } else { "" })));
            }
        }
        let gm = s.stats.grandmaster.map(gmid);
        // IS-04 `clock_ptp`: ohne bekannten Grandmaster kein Eintrag (gmid ist Pflicht).
        let clocks = gm.as_ref().map(|g| vec![json!({"name": "clk0", "ref_type": "ptp", "version": "IEEE1588-2008", "gmid": g, "locked": synced, "traceable": false})]);
        if clocks.is_some() && clocks != s.clocks {
            s.clocks = clocks.clone();
            out.clocks = clocks;
        }
        let health = out.health.get_or_insert_with(|| json!({}));
        health["ptp"] = json!({"domain": domain, "synced": synced, "gmid": gm, "discontinuityNs": s.stats.discontinuity_ns, "meanPathDelayNs": s.stats.mean_path_delay_ns});
        let sync = if !synced {
            Sync { level: HealthLevel::Unhealthy, message: if silent { "PTP-Master meldet sich nicht mehr".to_string() } else { "PTP nicht synchronisiert".to_string() } }
        } else if s.changed_at.is_some_and(|t| now.duration_since(t) <= delay) {
            // BCP-008: nach einem Grandmaster-Wechsel vorübergehend PartiallyHealthy.
            Sync { level: HealthLevel::PartiallyHealthy, message: "PTP-Grandmaster hat gewechselt".to_string() }
        } else {
            Sync { level: HealthLevel::Healthy, message: "PTP synchron".to_string() }
        };
        s.message = sync.message.clone();
        sync
    }

    /// `synchronizationSourceId` nach BCP-008: Grandmaster-ID, solange synchron.
    pub fn source_id(&self) -> Option<String> {
        let s = self.state.lock().expect("lock poisoned");
        s.synced.then(|| s.stats.grandmaster.map(gmid)).flatten()
    }

    pub fn param_specs(&self) -> Vec<ParamSpec> {
        if self.domain.is_none() {
            return Vec::new();
        }
        let spec = |name: &str, kind| ParamSpec { name: format!("ptp.{name}"), kind, unit: None, range: None, readonly: true };
        vec![
            spec("domain", ParamType::Number),
            spec("gmid", ParamType::String),
            spec("masterId", ParamType::String),
            spec("masterPort", ParamType::Number),
            spec("discontinuityNs", ParamType::Number),
            spec("meanPathDelayNs", ParamType::Number),
            spec("rSquared", ParamType::Number),
            spec("state", ParamType::String),
        ]
    }

    pub fn get(&self, name: &str) -> Option<Value> {
        let s = self.state.lock().expect("lock poisoned");
        Some(match name.strip_prefix("ptp.")? {
            "domain" => json!(self.domain),
            "gmid" => json!(s.stats.grandmaster.map(gmid)),
            "masterId" => json!(s.stats.master.map(gmid)),
            "masterPort" => json!(s.stats.master_port),
            "discontinuityNs" => json!(s.stats.discontinuity_ns),
            "meanPathDelayNs" => json!(s.stats.mean_path_delay_ns),
            "rSquared" => json!(s.stats.r_squared),
            "state" => json!(s.message),
            _ => return None,
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn grandmaster_change_and_unlock() {
        let m = PtpMon::new(Some(0));
        let t = Instant::now();
        let d = Duration::from_secs(3);
        let gm = |id| PtpStats { grandmaster: Some(id), ..Default::default() };
        let mut o = Outcome::default();
        assert_eq!(m.evaluate(t, Some(true), gm(1), d, &mut o).level, HealthLevel::Healthy);
        assert!(o.alerts.is_empty() && o.clocks.is_some());
        assert_eq!(o.health.as_ref().unwrap()["ptp"]["gmid"], "00-00-00-00-00-00-00-01");
        let mut o = Outcome::default();
        assert_eq!(m.evaluate(t + d, Some(true), gm(2), d, &mut o).level, HealthLevel::PartiallyHealthy);
        assert_eq!(o.alerts[0].kind, "ptp-gm-changed");
        assert_eq!(m.evaluate(t + d * 3, Some(true), gm(2), d, &mut Outcome::default()).level, HealthLevel::Healthy);
        assert_eq!(m.source_id().as_deref(), Some("00-00-00-00-00-00-00-02"));
        let mut o = Outcome::default();
        assert_eq!(m.evaluate(t + d * 4, Some(false), gm(2), d, &mut o).level, HealthLevel::Unhealthy);
        assert!(o.alerts.is_empty() && m.source_id().is_none());
        let mut o = Outcome::default();
        m.evaluate(t + d * 4 + UNLOCKED_HOLD, Some(false), gm(2), d, &mut o);
        assert_eq!((o.alerts[0].kind, o.alerts[0].state), ("ptp-unlocked", "raised"));
        let mut o = Outcome::default();
        m.evaluate(t + d * 20, Some(true), gm(2), d, &mut o);
        assert_eq!(o.alerts[0].state, "cleared");
    }

    #[test]
    fn silent_master_counts_as_unlocked_although_the_clock_says_synced() {
        let m = PtpMon::new(Some(0));
        let t = Instant::now();
        let d = Duration::from_secs(3);
        let seen = |at: Instant| PtpStats { grandmaster: Some(1), updated: Some(at), ..Default::default() };
        let mut o = Outcome::default();
        assert_eq!(m.evaluate(t, Some(true), seen(t), d, &mut o).level, HealthLevel::Healthy);
        // 9 s ohne neue Messung: noch im Toleranzbereich
        assert_eq!(m.evaluate(t + Duration::from_secs(9), Some(true), seen(t), d, &mut Outcome::default()).level, HealthLevel::Healthy);
        // 11 s: Master schweigt, obwohl die Uhr „synchron“ meldet
        let mut o = Outcome::default();
        let sync = m.evaluate(t + Duration::from_secs(11), Some(true), seen(t), d, &mut o);
        assert_eq!((sync.level, sync.message.as_str()), (HealthLevel::Unhealthy, "PTP-Master meldet sich nicht mehr"));
        assert!(o.alerts.is_empty(), "Haltezeit läuft noch");
        let mut o = Outcome::default();
        m.evaluate(t + Duration::from_secs(11) + UNLOCKED_HOLD, Some(true), seen(t), d, &mut o);
        assert_eq!((o.alerts[0].kind, o.alerts[0].state), ("ptp-unlocked", "raised"));
        assert!(o.alerts[0].message.contains("Master meldet sich nicht mehr"));
        // Messung kommt wieder: Entwarnung
        let mut o = Outcome::default();
        m.evaluate(t + Duration::from_secs(40), Some(true), seen(t + Duration::from_secs(40)), d, &mut o);
        assert_eq!(o.alerts[0].state, "cleared");
    }

    #[test]
    fn without_domain_nothing() {
        let m = PtpMon::new(None);
        let mut o = Outcome::default();
        assert_eq!(m.tick(None, Duration::from_secs(1), &mut o).level, HealthLevel::Neutral);
        assert!(m.param_specs().is_empty() && o.health.is_none());
    }
}
