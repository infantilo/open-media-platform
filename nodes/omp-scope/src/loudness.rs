//! Lautheitsmessung über R 128 hinaus: Zielprofile, Messfenster (Start/Pause/Zurücksetzen) und Verlauf.
//!
//! - **Profile:** R 128 (±0,5 LU), R 128 für Live-Programme (±1,0 LU), ATSC A/85 und ARIB TR-B32. Die Werte sind die
//!   in den Normen genannten Zielwerte, Toleranzen und True-Peak-Grenzen; vor einer Abnahme gegen die jeweils gültige
//!   Fassung der Norm prüfen (die Plattform behauptet keine Konformität).
//! - **Messfenster:** Das Fenster beginnt mit der Verbindung. *Zurücksetzen* beginnt neu (Integrated, Range, True Peak),
//!   *Pause* friert die Messung ein (das Programmstück wird nicht weiter gemessen), *Weiter* setzt fort.
//! - **Verlauf:** je Sekunde Messzeit ein Punkt (Momentary, Short-term, Integrated), höchstens eine Stunde.

use std::collections::VecDeque;

#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Profile {
    pub id: &'static str,
    pub name: &'static str,
    pub target_lufs: f64,
    pub tolerance_lu: f64,
    pub true_peak_dbtp: f64,
}

pub const PROFILES: [Profile; 4] = [
    Profile { id: "r128", name: "EBU R 128", target_lufs: -23.0, tolerance_lu: 0.5, true_peak_dbtp: -1.0 },
    Profile { id: "r128-live", name: "EBU R 128 (Live)", target_lufs: -23.0, tolerance_lu: 1.0, true_peak_dbtp: -1.0 },
    Profile { id: "a85", name: "ATSC A/85", target_lufs: -24.0, tolerance_lu: 2.0, true_peak_dbtp: -2.0 },
    Profile { id: "arib", name: "ARIB TR-B32", target_lufs: -24.0, tolerance_lu: 1.0, true_peak_dbtp: -1.0 },
];

pub fn profile(id: &str) -> Profile {
    PROFILES.iter().copied().find(|p| p.id == id).unwrap_or(PROFILES[0])
}

fn num(v: f64) -> String {
    let s = format!("{v}").replace('.', ",");
    s
}

/// Urteil als deutscher Text. Für R 128 (±0,5) bleiben die bisherigen Texte (Alarme, Übersetzung der Oberfläche).
pub fn verdict(p: Profile, integrated: Option<f64>, true_peak: Option<f64>) -> String {
    let Some(i) = integrated.filter(|v| v.is_finite()) else { return "unbekannt".into() };
    let std = p.id == "r128";
    if (i - p.target_lufs).abs() > p.tolerance_lu + 1e-9 {
        return if std { "Lautheit außerhalb −23 ±0,5 LUFS".into() } else { format!("Lautheit außerhalb {} ±{} LUFS", num(p.target_lufs).replace('-', "−"), num(p.tolerance_lu)) };
    }
    if true_peak.is_some_and(|tp| tp.is_finite() && tp > p.true_peak_dbtp) {
        return format!("True Peak über {} dBTP", num(p.true_peak_dbtp).replace('-', "−"));
    }
    if std { "R 128 erfüllt".into() } else { format!("{} erfüllt", p.name) }
}

#[derive(Clone, Copy, Debug)]
pub struct Point {
    pub t: f64,
    pub m: Option<f64>,
    pub s: Option<f64>,
    pub i: Option<f64>,
}

const MAX_POINTS: usize = 3600;

pub struct LoudState {
    pub profile: &'static str,
    pub paused: bool,
    /// Der Messzweig setzt beim nächsten Block zurück (und löscht den Verlauf).
    pub reset_requested: bool,
    /// Gemessene Zeit seit Fensterbeginn in Sekunden (nicht Wanduhr: bei Pause steht sie).
    pub elapsed_s: f64,
    next_point_s: f64,
    pub points: VecDeque<Point>,
}

impl Default for LoudState {
    fn default() -> Self {
        Self { profile: "r128", paused: false, reset_requested: false, elapsed_s: 0.0, next_point_s: 1.0, points: VecDeque::new() }
    }
}

impl LoudState {
    pub fn clear_window(&mut self) {
        self.elapsed_s = 0.0;
        self.next_point_s = 1.0;
        self.points.clear();
    }

    /// Neue Verbindung: Fenster neu, Pause aus; das gewählte Profil bleibt.
    pub fn on_connect(&mut self) {
        self.clear_window();
        self.paused = false;
        self.reset_requested = false;
    }

    /// `secs` gemessene Sekunden dazu und, wenn eine volle Sekunde erreicht ist, einen Verlaufspunkt anhängen.
    pub fn advance(&mut self, secs: f64, m: Option<f64>, s: Option<f64>, i: Option<f64>) {
        self.elapsed_s += secs;
        if self.elapsed_s + 1e-9 >= self.next_point_s {
            let fin = |v: Option<f64>| v.filter(|x| x.is_finite());
            self.points.push_back(Point { t: self.next_point_s, m: fin(m), s: fin(s), i: fin(i) });
            self.next_point_s += 1.0;
            if self.points.len() > MAX_POINTS {
                self.points.pop_front();
            }
        }
    }

    pub fn csv(&self) -> String {
        let f = |v: Option<f64>| v.map_or(String::new(), |x| format!("{x:.1}"));
        let mut out = String::from("time_s;momentary_lufs;shortterm_lufs;integrated_lufs\n");
        for p in &self.points {
            out.push_str(&format!("{:.0};{};{};{}\n", p.t, f(p.m), f(p.s), f(p.i)));
        }
        out
    }

    pub fn json(&self) -> serde_json::Value {
        let pts: Vec<_> = self.points.iter().map(|p| serde_json::json!([p.t, p.m, p.s, p.i])).collect();
        serde_json::json!({ "elapsedSeconds": self.elapsed_s, "paused": self.paused, "profile": self.profile, "points": pts })
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn r128_urteile_bleiben_unveraendert() {
        let p = profile("r128");
        assert_eq!(verdict(p, None, None), "unbekannt");
        assert_eq!(verdict(p, Some(-23.2), Some(-3.0)), "R 128 erfüllt");
        assert_eq!(verdict(p, Some(-22.0), Some(-3.0)), "Lautheit außerhalb −23 ±0,5 LUFS");
        assert_eq!(verdict(p, Some(-23.0), Some(-0.5)), "True Peak über −1 dBTP");
    }

    #[test]
    fn profile_haben_eigene_ziele() {
        assert_eq!(verdict(profile("r128-live"), Some(-23.9), Some(-2.0)), "EBU R 128 (Live) erfüllt");
        assert_eq!(verdict(profile("r128"), Some(-23.9), Some(-2.0)), "Lautheit außerhalb −23 ±0,5 LUFS");
        assert_eq!(verdict(profile("a85"), Some(-25.5), Some(-2.5)), "ATSC A/85 erfüllt");
        assert_eq!(verdict(profile("a85"), Some(-24.0), Some(-1.5)), "True Peak über −2 dBTP");
        assert_eq!(verdict(profile("arib"), Some(-26.0), None), "Lautheit außerhalb −24 ±1 LUFS");
        assert_eq!(profile("unbekannt").id, "r128");
    }

    #[test]
    fn verlauf_je_sekunde_und_fenster() {
        let mut s = LoudState::default();
        for _ in 0..25 {
            s.advance(0.1, Some(-20.0), Some(-21.0), None);
        }
        assert_eq!(s.points.len(), 2);
        assert_eq!(s.points[1].t, 2.0);
        assert!(s.csv().starts_with("time_s;"));
        assert_eq!(s.csv().lines().count(), 3);
        s.clear_window();
        assert!(s.points.is_empty());
        assert_eq!(s.elapsed_s, 0.0);
    }

    #[test]
    fn verlauf_ist_begrenzt() {
        let mut s = LoudState::default();
        for _ in 0..(MAX_POINTS + 50) {
            s.advance(1.0, Some(-23.0), None, None);
        }
        assert_eq!(s.points.len(), MAX_POINTS);
    }
}
