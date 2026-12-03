//! ST 2022-7 je Empfangsweg: Parameter, Zähler, Alarme und Health-Feld (ARCHITECTURE §39.3). Gemessen wird in
//! `omp_mediaio::st2022_7`; hier wird einmal je Takt ausgewertet. Alle Schwellen sind OMP-Vorgaben, keine Normwerte.

use omp_mediaio::legstats::{Edge, Snapshot, State, Thresholds};
use omp_mediaio::st2022_7::{RedundancyStats, Report};
use omp_node_sdk::{ParamSpec, ParamType};
use serde_json::{json, Value};
use std::sync::{Arc, Mutex};
use std::time::Duration;

const ESSENCES: [&str; 2] = ["video", "audio"];
const LEG: [&str; 2] = ["legA", "legB"];
const LEG_NAME: [&str; 2] = ["A", "B"];

#[derive(Debug, Clone)]
pub struct Alert {
    pub kind: &'static str,
    pub state: &'static str,
    pub severity: &'static str,
    pub message: String,
}

#[derive(Default)]
pub struct Outcome {
    /// Je Essenz (Video, Audio) die Meldung für `connectionStatus = PartiallyHealthy`, wenn ein Weg fehlt oder verliert.
    pub degraded: [Option<String>; 2],
    pub alerts: Vec<Alert>,
    pub health: Option<Value>,
    /// IS-04 `clocks`, wenn sie sich geändert haben (PTP).
    pub clocks: Option<Vec<Value>>,
}

#[derive(Default)]
struct Essence {
    last: Option<Report>,
    base_lost: [u64; 2],
    /// Welche Alarme dieser Essenz gerade anstehen (Redundanz, Laufzeitunterschied).
    raised: [bool; 2],
}

struct Inner {
    essences: [Essence; 2],
    thresholds: Thresholds,
}

pub struct Redundancy {
    stats: [Option<Arc<RedundancyStats>>; 2],
    inner: Mutex<Inner>,
}

impl Redundancy {
    pub fn new(video: Option<Arc<RedundancyStats>>, audio: Option<Arc<RedundancyStats>>) -> Self {
        Redundancy { stats: [video, audio], inner: Mutex::new(Inner { essences: Default::default(), thresholds: Thresholds::default() }) }
    }

    pub fn has_video(&self) -> bool {
        self.stats[0].is_some()
    }

    pub fn has_audio(&self) -> bool {
        self.stats[1].is_some()
    }

    pub fn tick(&self, clear_hold: Duration) -> Outcome {
        let mut inner = self.inner.lock().expect("lock poisoned");
        inner.thresholds.clear_hold_ms = clear_hold.as_millis() as u64;
        let thresholds = inner.thresholds;
        let reports = [0, 1].map(|i| self.stats[i].as_ref().and_then(|s| s.tick(&thresholds)));
        evaluate(&mut inner.essences, reports)
    }

    pub fn reset_counters(&self) {
        for e in &mut self.inner.lock().expect("lock poisoned").essences {
            e.base_lost = e.last.map_or([0, 0], |r| r.legs.map(|l| l.lost));
        }
    }

    /// Zusätzliche Einträge für `GetLostPacketCounters` (BCP-008-01).
    pub fn lost_counters(&self) -> Vec<(String, String, i64)> {
        let inner = self.inner.lock().expect("lock poisoned");
        let mut out = Vec::new();
        for (i, e) in inner.essences.iter().enumerate() {
            let Some(r) = e.last else { continue };
            for leg in 0..2 {
                let prefix = if i == 0 { "" } else { "audio-" };
                let name = if i == 0 { "Video" } else { "Audio" };
                out.push((
                    format!("{prefix}{}-lost", LEG[leg]),
                    format!("RTP-Pakete ({name}), auf Weg {} nicht angekommen (ST 2022-7)", LEG_NAME[leg]),
                    r.legs[leg].lost.saturating_sub(e.base_lost[leg]) as i64,
                ));
            }
        }
        out
    }

    pub fn param_specs(&self) -> Vec<ParamSpec> {
        let spec = |name: String, kind: ParamType, readonly: bool| ParamSpec { name, kind, unit: None, range: None, readonly };
        let mut out = Vec::new();
        for (i, essence) in ESSENCES.iter().enumerate() {
            out.push(spec(format!("redundancy.{essence}.state"), ParamType::String, true));
            if self.stats[i].is_none() {
                continue;
            }
            out.push(spec(format!("redundancy.{essence}.seqMode"), ParamType::String, true));
            for f in ["diffDelayUs", "diffDelayMinUs", "diffDelayMaxUs"] {
                out.push(spec(format!("redundancy.{essence}.{f}"), ParamType::Number, true));
            }
            out.push(spec(format!("redundancy.{essence}.ssrcMismatch"), ParamType::Boolean, true));
            for leg in LEG {
                out.push(spec(format!("redundancy.{essence}.{leg}.up"), ParamType::Boolean, true));
                for f in ["packets", "lost", "reordered", "restarts", "lastPacketAgeMs"] {
                    out.push(spec(format!("redundancy.{essence}.{leg}.{f}"), ParamType::Number, true));
                }
            }
        }
        if self.has_video() || self.has_audio() {
            for f in ["legTimeoutMs", "alarmHoldMs", "diffWarnPercent", "lossAlarmPerMille"] {
                out.push(spec(format!("redundancy.{f}"), ParamType::Number, false));
            }
        }
        out
    }

    pub fn get(&self, name: &str) -> Option<Value> {
        let rest = name.strip_prefix("redundancy.")?;
        let inner = self.inner.lock().expect("lock poisoned");
        let t = inner.thresholds;
        match rest {
            "legTimeoutMs" => return Some(json!(t.leg_timeout_ms)),
            "alarmHoldMs" => return Some(json!(t.alarm_hold_ms)),
            "diffWarnPercent" => return Some(json!(t.diff_warn_percent)),
            "lossAlarmPerMille" => return Some(json!(t.loss_alarm_per_mille)),
            _ => {}
        }
        let (essence, field) = rest.split_once('.')?;
        let i = ESSENCES.iter().position(|e| *e == essence)?;
        if self.stats[i].is_none() {
            return (field == "state").then(|| json!("NotConfigured"));
        }
        let e = &inner.essences[i];
        let Some(r) = e.last else { return Some(if field == "state" { json!("Unknown") } else { Value::Null }) };
        Some(match field {
            "state" => json!(r.verdict.state.name()),
            "seqMode" => json!(seq_mode(&r)),
            "diffDelayUs" => json!(r.diff_us.map(|d| d.0)),
            "diffDelayMinUs" => json!(r.diff_us.map(|d| d.1)),
            "diffDelayMaxUs" => json!(r.diff_us.map(|d| d.2)),
            "ssrcMismatch" => json!(r.verdict.ssrc_mismatch),
            _ => {
                let (leg, field) = field.split_once('.')?;
                let l = LEG.iter().position(|x| *x == leg)?;
                let s: Snapshot = r.legs[l];
                match field {
                    "up" => json!(r.verdict.up[l]),
                    "packets" => json!(s.packets),
                    "lost" => json!(s.lost.saturating_sub(e.base_lost[l])),
                    "reordered" => json!(s.reordered),
                    "restarts" => json!(s.restarts),
                    "lastPacketAgeMs" => json!(r.age_ms[l]),
                    _ => return None,
                }
            }
        })
    }

    pub fn set(&self, name: &str, value: &Value) -> bool {
        let Some(v) = value.as_u64() else { return false };
        let mut inner = self.inner.lock().expect("lock poisoned");
        let t = &mut inner.thresholds;
        let (field, range) = match name {
            "redundancy.legTimeoutMs" => (&mut t.leg_timeout_ms, 100..=60_000),
            "redundancy.alarmHoldMs" => (&mut t.alarm_hold_ms, 0..=600_000),
            "redundancy.diffWarnPercent" => (&mut t.diff_warn_percent, 11..=100),
            "redundancy.lossAlarmPerMille" => (&mut t.loss_alarm_per_mille, 0..=1000),
            _ => return false,
        };
        let ok = range.contains(&v);
        if ok {
            *field = v;
        }
        ok
    }
}

/// `16`: reine RTP-Nummer; `32`: mit erweiterter Nummer (gilt erst nach dem ersten Überlauf als belegt).
fn seq_mode(r: &Report) -> &'static str {
    if r.legs.iter().any(|l| l.wide) {
        "32"
    } else {
        "16"
    }
}

fn describe(essence: &str, r: &Report) -> String {
    match r.verdict.state {
        State::SingleA | State::SingleB => {
            let dead = if r.verdict.state == State::SingleA { 1 } else { 0 };
            match r.age_ms[dead] {
                Some(ms) => format!("{essence}: Weg {} liefert seit {} s nichts", LEG_NAME[dead], ms / 1000),
                None => format!("{essence}: Weg {} hat noch nichts geliefert", LEG_NAME[dead]),
            }
        }
        State::Degraded => format!("{essence}: mindestens ein Weg verliert Pakete (Weg A {}, Weg B {} verloren)", r.legs[0].lost, r.legs[1].lost),
        State::Down => format!("{essence}: kein Weg liefert"),
        State::Protected => format!("{essence}: beide Wege liefern wieder"),
    }
}

fn evaluate(essences: &mut [Essence; 2], reports: [Option<Report>; 2]) -> Outcome {
    let mut out = Outcome::default();
    let mut health = serde_json::Map::new();
    for (i, report) in reports.into_iter().enumerate() {
        let Some(r) = report else { continue };
        let name = if i == 0 { "Video" } else { "Audio" };
        essences[i].last = Some(r);
        if matches!(r.verdict.state, State::Degraded | State::SingleA | State::SingleB) {
            out.degraded[i] = Some(describe(name, &r));
        }
        for (k, (edge, kind)) in [(r.verdict.redundancy, "net-redundancy-lost"), (r.verdict.diff_delay, "net-diffdelay-high")].into_iter().enumerate() {
            let Some(edge) = edge else { continue };
            essences[i].raised[k] = edge == Edge::Raised;
            let message = match (k, edge) {
                (0, _) => describe(name, &r),
                (_, Edge::Raised) => format!("{name}: Laufzeitunterschied der Wege zu groß (bis {} ms)", r.diff_us.map_or(0, |d| d.1.abs().max(d.2.abs()) / 1000)),
                (_, Edge::Cleared) => format!("{name}: Laufzeitunterschied der Wege wieder im Rahmen"),
            };
            // Eine Art gilt für beide Essenzen: beendet wird erst, wenn keine sie mehr hält.
            if edge == Edge::Raised {
                out.alerts.push(Alert { kind, state: "raised", severity: "warning", message });
            } else if !essences[1 - i].raised[k] {
                out.alerts.push(Alert { kind, state: "cleared", severity: "warning", message });
            }
        }
        let leg = |l: usize| json!({"up": r.verdict.up[l], "packets": r.legs[l].packets, "lost": r.legs[l].lost, "reordered": r.legs[l].reordered, "restarts": r.legs[l].restarts});
        health.insert(
            ESSENCES[i].to_string(),
            json!({"state": r.verdict.state.name(), "ssrcMismatch": r.verdict.ssrc_mismatch, "diffDelayUs": r.diff_us.map(|d| d.0),
                   "diffDelayMinUs": r.diff_us.map(|d| d.1), "diffDelayMaxUs": r.diff_us.map(|d| d.2), "legA": leg(0), "legB": leg(1)}),
        );
    }
    out.health = (!health.is_empty()).then(|| json!({"redundancy": health}));
    out
}

#[cfg(test)]
mod tests {
    use super::*;
    use omp_mediaio::legstats::Verdict;

    fn report(state: State, edge: Option<Edge>) -> Report {
        let up = [state != State::SingleB, state != State::SingleA];
        Report {
            verdict: Verdict { state, up, ssrc_mismatch: false, redundancy: edge, diff_delay: None },
            legs: Default::default(),
            age_ms: [Some(0), Some(4200)],
            diff_us: None,
        }
    }

    #[test]
    fn state_maps_to_degraded_message_and_alarm_sequence() {
        let mut e: [Essence; 2] = Default::default();
        let o = evaluate(&mut e, [Some(report(State::SingleA, Some(Edge::Raised))), Some(report(State::Protected, None))]);
        assert_eq!(o.degraded[0].as_deref(), Some("Video: Weg B liefert seit 4 s nichts"));
        assert_eq!((o.alerts.len(), o.alerts[0].kind, o.alerts[0].state), (1, "net-redundancy-lost", "raised"));
        assert_eq!(o.health.unwrap()["redundancy"]["video"]["state"], "SingleA");
        // Audio fällt auch aus und erholt sich, Video fehlt weiter: kein „cleared“
        evaluate(&mut e, [None, Some(report(State::SingleA, Some(Edge::Raised)))]);
        let o = evaluate(&mut e, [None, Some(report(State::Protected, Some(Edge::Cleared)))]);
        assert!(o.alerts.is_empty() && o.degraded == [None, None]);
        let o = evaluate(&mut e, [Some(report(State::Protected, Some(Edge::Cleared))), None]);
        assert_eq!(o.alerts[0].state, "cleared");
    }

    #[test]
    fn without_second_leg_only_state_and_no_settings() {
        let r = Redundancy::new(None, None);
        assert_eq!(r.param_specs().len(), 2);
        assert_eq!(r.get("redundancy.video.state"), Some(json!("NotConfigured")));
        assert_eq!(r.get("redundancy.video.legA.up"), None);
        assert!(!r.set("redundancy.legTimeoutMs", &json!(5)));
        assert!(r.set("redundancy.legTimeoutMs", &json!(500)));
        assert_eq!(r.get("redundancy.legTimeoutMs"), Some(json!(500)));
    }
}
