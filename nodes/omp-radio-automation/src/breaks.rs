//! Meldungen und Unterbrechungen (Kapitel 127): Verkehrsmeldung, Gefahrenmeldung, Nachrichten. Reine Rechnung ohne Netz und Uhr —
//! aus Vorlage, bekannten Dateilängen und Zeitpunkt entstehen die Befehle an den Segue-Player.
//!
//! Alles mit bekannter Länge wird beim Auslösen vollständig mit absoluten Zeiten verschickt, auch die Rückkehr des Programms. Fällt die
//! Automation währenddessen aus, läuft die Meldung trotzdem zu Ende und das Programm kommt wieder.

use std::collections::{BTreeMap, HashSet};

use serde::{Deserialize, Serialize};
use serde_json::{Value, json};

pub const MS: u64 = 1_000_000;
/// Zeit zwischen Tastendruck und Einsatz: reicht für die Fernaufrufe, damit alles bildgenau zusammen beginnt.
pub const LEAD_MS: u64 = 300;
const STUMM_DB: f64 = -90.0;

#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum Mode {
    /// Programm verstummt.
    Interrupt,
    /// Programm läuft leiser darunter weiter.
    Duck,
}

/// Wie das Programm nach einer Unterbrechung zurückkehrt.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum Return {
    /// An der Stelle weiter, an der unterbrochen wurde (alles Folgende verschiebt sich).
    Resume,
    /// Dort, wo das Programm nach der Uhr jetzt wäre.
    Clock,
    /// Mit dem nächsten Element.
    Next,
}

fn d_fade() -> u64 {
    300
}
fn d_duck() -> f64 {
    -14.0
}
fn d_max() -> u64 {
    180_000
}

/// Vorbereitete Meldung (Taste).
#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct Preset {
    pub id: String,
    pub label: String,
    /// `danger` · `traffic` · `news` · `other` (Aussehen der Taste).
    #[serde(default)]
    pub kind: String,
    pub mode: Mode,
    #[serde(rename = "return")]
    pub ret: Return,
    #[serde(default)]
    pub jingle_in: String,
    #[serde(default)]
    pub body: String,
    #[serde(default)]
    pub jingle_out: String,
    #[serde(default)]
    pub gain_db: f64,
    #[serde(default = "d_duck")]
    pub duck_db: f64,
    #[serde(default = "d_fade")]
    pub fade_ms: u64,
    /// Offenes Ende: läuft (live gesprochen), bis „Ende“ gedrückt wird, höchstens `max_ms`.
    #[serde(default)]
    pub open: bool,
    #[serde(default = "d_max")]
    pub max_ms: u64,
    /// Text für die Moderation.
    #[serde(default)]
    pub text: String,
    /// Minuten der Stunde, zu denen die Meldung von selbst kommt (leer = nur auf Tastendruck).
    #[serde(default)]
    pub auto_minutes: Vec<u8>,
}

/// Grundbestand: sofort brauchbar, ohne dass eine Datei hinterlegt ist (live gesprochen, „Ende“ bringt das Programm zurück).
pub fn defaults() -> Vec<Preset> {
    let p = |id: &str, label: &str, kind: &str, mode, ret, text: &str| Preset {
        id: id.into(), label: label.into(), kind: kind.into(), mode, ret, jingle_in: String::new(), body: String::new(), jingle_out: String::new(),
        gain_db: 0.0, duck_db: d_duck(), fade_ms: d_fade(), open: true, max_ms: d_max(), text: text.into(), auto_minutes: vec![],
    };
    vec![
        p("danger", "Geisterfahrer", "danger", Mode::Interrupt, Return::Resume, "Achtung, Autofahrer! Auf der … zwischen … und … kommt Ihnen ein Fahrzeug entgegen. Fahren Sie äußerst rechts, überholen Sie nicht."),
        p("traffic", "Verkehrsmeldung", "traffic", Mode::Duck, Return::Clock, ""),
        p("news", "Nachrichten", "news", Mode::Interrupt, Return::Next, ""),
    ]
}

pub fn validate(list: &[Preset]) -> Result<(), String> {
    if list.len() > 24 {
        return Err("höchstens 24 Meldungen".into());
    }
    let mut ids = HashSet::new();
    for p in list {
        let n = if p.label.trim().is_empty() { p.id.as_str() } else { p.label.as_str() };
        let bad = |t: &str| Err(format!("Meldung „{n}“: {t}"));
        if p.id.is_empty() || p.id.len() > 40 || !p.id.chars().all(|c| c.is_ascii_alphanumeric() || c == '-' || c == '_') || !ids.insert(&p.id) {
            return bad("Kennung fehlt, ist doppelt oder enthält unerlaubte Zeichen");
        }
        if p.label.trim().is_empty() || p.label.chars().count() > 60 {
            return bad("Bezeichnung fehlt oder ist zu lang");
        }
        if !p.open && p.body.trim().is_empty() {
            return bad("ohne offenes Ende braucht sie eine Datei");
        }
        if !(-60.0..=0.0).contains(&p.duck_db) || !(-60.0..=12.0).contains(&p.gain_db) {
            return bad("Pegel außerhalb des Bereichs");
        }
        if p.fade_ms > 5_000 || !(5_000..=3_600_000).contains(&p.max_ms) {
            return bad("Zeit außerhalb des Bereichs");
        }
        if p.text.chars().count() > 4_000 || p.auto_minutes.iter().any(|m| *m > 59) {
            return bad("Text zu lang oder Minute über 59");
        }
    }
    Ok(())
}

/// Bekannte Dateien: Länge in ms oder Fehler.
pub type Files = BTreeMap<String, Result<u64, String>>;

/// Längen der drei Teile. Ein fehlender Jingle hält eine Meldung nie auf (`notes`); eine fehlende Hauptdatei nur dann, wenn es ohne sie nichts
/// zu senden gibt.
#[derive(Clone, Copy, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct Lengths {
    pub jingle_in: u64,
    pub body: u64,
    pub jingle_out: u64,
}

pub fn lengths(p: &Preset, files: &Files) -> Result<(Lengths, Vec<String>), String> {
    let mut notes = Vec::new();
    let mut of = |f: &str| -> Option<u64> {
        let f = f.trim();
        if f.is_empty() {
            return Some(0);
        }
        match files.get(f) {
            Some(Ok(ms)) => Some(*ms),
            Some(Err(e)) => {
                notes.push(e.clone());
                None
            }
            None => {
                notes.push(format!("„{f}“ ist noch nicht geladen"));
                None
            }
        }
    };
    let (i, b, o) = (of(&p.jingle_in), of(&p.body), of(&p.jingle_out));
    if b.is_none() && !p.open {
        return Err(format!("„{}“ ist nicht sendebereit: {}", p.label, notes.join("; ")));
    }
    Ok((Lengths { jingle_in: i.unwrap_or(0), body: b.unwrap_or(0), jingle_out: o.unwrap_or(0) }, notes))
}

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub struct Call {
    pub method: String,
    pub args: Value,
    #[serde(default)]
    pub done: bool,
}

fn call(method: &str, args: Value) -> Call {
    Call { method: method.into(), args, done: false }
}

/// Wartende Meldung.
#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct Pending {
    pub uid: u64,
    pub preset_id: String,
    /// Einsatz (TAI); `None` = zum nächsten Musikende.
    pub at_tai_ns: Option<u64>,
    #[serde(default)]
    pub auto: bool,
}

/// Laufende Meldung.
#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct Active {
    pub uid: u64,
    pub preset: Preset,
    pub t0: u64,
    pub len: Lengths,
    /// Beginn des Schlussjingles; `None` = offen.
    pub t_out: Option<u64>,
    /// Rückkehr des Programms.
    pub t1: Option<u64>,
    /// Stelle im Programm (ms ab Logbeginn), an der es weitergeht; `None` = Programm läuft (stumm oder leiser) weiter bzw. keins da.
    pub resume_ms: Option<i64>,
    /// Zählt neu geplante Schlussjingles (jede Stimme braucht eine eigene Kennung).
    #[serde(default)]
    pub outs: u32,
    #[serde(default)]
    pub ended_by: String,
    #[serde(default)]
    pub calls: Vec<Call>,
}

impl Active {
    pub fn new(uid: u64, preset: Preset, len: Lengths, t0: u64, resume_ms: Option<i64>) -> Active {
        let t_out = (!preset.open).then(|| t0 + (len.jingle_in + len.body) * MS);
        let mut a = Active { uid, t_out, t1: t_out.map(|t| t + len.jingle_out * MS), preset, t0, len, resume_ms, outs: 0, ended_by: String::new(), calls: vec![] };
        let fade = a.preset.fade_ms;
        if a.resume_ms.is_some() {
            a.clear_program(t0);
        }
        let db = if a.resume_ms.is_some() || a.preset.mode == Mode::Interrupt { STUMM_DB } else { a.preset.duck_db };
        a.calls.push(call("busFade", json!({"bus": "program", "gainDb": db, "ms": fade, "atTai": t0})));
        if len.jingle_in > 0 {
            a.voice("in", a.preset.jingle_in.clone(), t0);
        }
        if len.body > 0 {
            a.voice("body", a.preset.body.clone(), t0 + len.jingle_in * MS);
        }
        a.closing();
        a
    }

    /// Programmstimmen beenden; was ab `at` beginnen soll, entfällt.
    fn clear_program(&mut self, at: u64) {
        // 1 ms früher: eine Stimme, die genau dann beginnen soll, gehört schon zur Zeit nach der Meldung
        self.calls.push(call("stopAll", json!({"bus": "program", "atTai": at - MS, "fadeMs": self.preset.fade_ms})));
    }

    /// Das Programm hätte während dieser offenen Meldung begonnen: es wartet auf ihr Ende.
    pub fn hold_start(&mut self, start: u64) {
        self.resume_ms = Some(0);
        self.clear_program(start);
    }

    /// Hält diese Meldung das Programm an (statt es nur zu überdecken)?
    pub fn pauses(&self) -> bool {
        self.preset.mode == Mode::Interrupt && self.preset.ret != Return::Clock
    }

    fn voice_id(&self, part: &str) -> String {
        if part == "out" { format!("brk-{}-out{}", self.uid, self.outs) } else { format!("brk-{}-{part}", self.uid) }
    }

    fn voice(&mut self, part: &str, file: String, at: u64) {
        let c = call("play", json!({"voiceId": self.voice_id(part), "file": file.trim(), "startAt": at, "gainDb": self.preset.gain_db, "label": self.preset.label, "bus": "insert", "catchUp": true}));
        self.calls.push(c);
    }

    /// Schlussjingle und Rückkehr des Programms, sobald das Ende feststeht.
    fn closing(&mut self) {
        let (Some(o), Some(t1)) = (self.t_out, self.t1) else { return };
        if t1 > o {
            self.voice("out", self.preset.jingle_out.clone(), o);
        }
        self.calls.push(call("busFade", json!({"bus": "program", "gainDb": 0, "ms": self.preset.fade_ms, "atTai": t1})));
    }

    /// Befehle, die alle noch laufenden oder geplanten Teile beenden.
    pub fn silence(&self, at: u64) -> Vec<Call> {
        let mut parts = Vec::new();
        if self.len.jingle_in > 0 {
            parts.push("in");
        }
        if self.len.body > 0 {
            parts.push("body");
        }
        if self.t1.is_some() && self.t1 > self.t_out {
            parts.push("out");
        }
        parts.into_iter().map(|p| call("stop", json!({"voiceId": self.voice_id(p), "atTai": at, "fadeMs": 150, "optional": true}))).collect()
    }

    /// Vorzeitig beenden: mit Schlussjingle („Ende“) oder ohne („Abbruch“). `false`, wenn das Programm ohnehin schon zurückkehrt.
    pub fn finish(&mut self, now: u64, jingle: bool, by: &str) -> bool {
        let t = (now + LEAD_MS * MS).max(self.t0);
        if self.t1.is_some_and(|x| x <= t) || (jingle && self.t_out.is_some_and(|x| x <= t)) {
            return false;
        }
        let mut calls = self.silence(t);
        if self.resume_ms.is_some() {
            calls.push(call("stopAll", json!({"bus": "program", "atTai": t - MS, "fadeMs": 20})));
        }
        self.outs += 1;
        self.t_out = Some(t);
        self.t1 = Some(t + if jingle { self.len.jingle_out * MS } else { 0 });
        self.ended_by = by.into();
        // Die Teile der alten Planung gelten nicht mehr (die Absenkung schon).
        self.calls.retain(|c| c.method != "play");
        self.calls.extend(calls);
        self.closing();
        true
    }

    /// Offene Meldung über ihrer Höchstdauer?
    pub fn overdue(&self, now: u64) -> bool {
        self.t_out.is_none() && now > self.t0 + (self.len.jingle_in + self.preset.max_ms) * MS
    }

    pub fn delivered(&self) -> bool {
        self.calls.iter().all(|c| c.done)
    }

    /// Der Segue-Player ist neu gestartet: Pegel und Stimmen noch einmal schicken; seine alten Programmstimmen gibt es nicht mehr.
    pub fn redeliver(&mut self) {
        self.calls.retain(|c| c.method != "stopAll" && c.method != "stop");
        self.calls.iter_mut().for_each(|c| c.done = false);
    }

    /// Voice-Kennungen, die der Player gerade kennen muss.
    pub fn voices(&self) -> Vec<&str> {
        self.calls.iter().filter(|c| c.done && c.method == "play").filter_map(|c| c.args["voiceId"].as_str()).collect()
    }

    pub fn phase(&self, now: u64) -> &'static str {
        let body = self.t0 + self.len.jingle_in * MS;
        if now < self.t0 {
            "armed"
        } else if self.t1.is_some_and(|t| now >= t) {
            "return"
        } else if self.t_out.is_some_and(|t| now >= t) {
            "jingleOut"
        } else if now < body {
            "jingleIn"
        } else if now < body + self.len.body * MS {
            "body"
        } else {
            "live"
        }
    }
}

/// Nächster selbsttätiger Einsatz einer Vorlage nach `after_unix_ms` (Minute der Stunde; gilt für Zeitzonen mit ganzen Stunden).
pub fn next_auto(p: &Preset, after_unix_ms: i64) -> Option<i64> {
    let hour = after_unix_ms.div_euclid(3_600_000) * 3_600_000;
    p.auto_minutes.iter().flat_map(|m| [hour, hour + 3_600_000].map(|h| h + *m as i64 * 60_000)).filter(|t| *t > after_unix_ms).min()
}

#[cfg(test)]
mod tests {
    use super::*;

    const S: u64 = 1_000 * MS;

    fn files() -> Files {
        [("in.wav", 2_000u64), ("n.wav", 60_000), ("out.wav", 1_000)].iter().map(|(f, d)| (f.to_string(), Ok(*d))).collect()
    }
    fn news() -> Preset {
        Preset { jingle_in: "in.wav".into(), body: "n.wav".into(), jingle_out: "out.wav".into(), open: false, ..defaults()[2].clone() }
    }
    fn methods(a: &Active) -> Vec<&str> {
        a.calls.iter().map(|c| c.method.as_str()).collect()
    }

    #[test]
    fn known_length_schedules_the_return_up_front() {
        let (len, notes) = lengths(&news(), &files()).unwrap();
        assert!(notes.is_empty());
        let a = Active::new(7, news(), len, 100 * S, Some(5_000));
        assert_eq!(methods(&a), ["stopAll", "busFade", "play", "play", "play", "busFade"]);
        assert_eq!(a.t1, Some(163 * S));
        assert_eq!(a.calls[3].args["startAt"], json!(102 * S));
        assert_eq!(a.calls[5].args["gainDb"], json!(0));
        assert_eq!([99, 101, 110, 162, 163].map(|s| a.phase(s * S)), ["armed", "jingleIn", "body", "jingleOut", "return"]);
    }

    #[test]
    fn open_break_waits_for_the_end_and_missing_jingles_do_not_block() {
        let mut p = defaults()[0].clone();
        p.jingle_in = "fehlt.wav".into();
        p.jingle_out = "out.wav".into();
        let (len, notes) = lengths(&p, &files()).unwrap();
        assert_eq!(notes.len(), 1);
        let mut a = Active::new(1, p, len, 100 * S, Some(0));
        assert_eq!(methods(&a), ["stopAll", "busFade"]);
        assert_eq!((a.t1, a.phase(150 * S)), (None, "live"));
        assert!(!a.overdue(150 * S) && a.overdue(281 * S));
        assert!(a.finish(150 * S, true, "operator"));
        assert_eq!(a.t1, Some(151 * S + LEAD_MS * MS));
        assert!(!a.finish(151 * S, true, "operator"), "Schlussjingle läuft schon");
        assert!(a.finish(150 * S + 100 * MS, false, "abort"), "Abbruch geht noch");
    }

    #[test]
    fn a_break_without_its_file_is_refused() {
        let mut f = files();
        f.insert("n.wav".into(), Err("nicht lesbar".into()));
        assert!(lengths(&news(), &f).unwrap_err().contains("nicht lesbar"));
        f.remove("n.wav");
        assert!(lengths(&news(), &f).is_err());
    }

    #[test]
    fn abort_stops_every_part_and_restarted_player_gets_everything_again() {
        let (len, _) = lengths(&news(), &files()).unwrap();
        let mut a = Active::new(7, news(), len, 100 * S, Some(5_000));
        a.calls.iter_mut().for_each(|c| c.done = true);
        assert_eq!(a.voices().len(), 3);
        assert!(a.finish(110 * S, false, "abort"));
        assert_eq!(a.calls.iter().filter(|c| c.method == "stop").count(), 3);
        assert_eq!(a.t1, Some(110 * S + LEAD_MS * MS));
        a.redeliver();
        assert!(a.calls.iter().all(|c| !c.done && c.method != "stopAll"));
    }

    #[test]
    fn ducking_keeps_the_program_running() {
        let a = Active::new(1, defaults()[1].clone(), Lengths::default(), S, None);
        assert_eq!(methods(&a), ["busFade"]);
        assert_eq!(a.calls[0].args["gainDb"], json!(-14.0));
    }

    #[test]
    fn auto_minutes_find_the_next_slot() {
        let mut p = news();
        p.auto_minutes = vec![0, 30];
        let h = 3_600_000;
        assert_eq!(next_auto(&p, 10 * h + 1), Some(10 * h + 30 * 60_000));
        assert_eq!(next_auto(&p, 10 * h + 30 * 60_000), Some(11 * h));
        assert_eq!(next_auto(&news(), 0), None);
    }

    #[test]
    fn validation_names_the_break() {
        assert!(validate(&defaults()).is_ok());
        let mut l = defaults();
        l[1].id = "danger".into();
        assert!(validate(&l).unwrap_err().contains("Verkehrsmeldung"));
        let mut l = defaults();
        l[2].open = false;
        assert!(validate(&l).unwrap_err().contains("Datei"));
    }
}
