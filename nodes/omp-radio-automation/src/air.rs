//! Zeitachse des Programms und Meldungen auf Sendung (Kapitel 127): was `Run` beim Auslösen, Beenden und bei Ausfällen tut. Die Zeit kommt als
//! Argument, Fernaufrufe macht der Aufrufer.

use omp_playout_core::backtime;
use omp_playout_core::segue::Config;
use serde_json::json;

use crate::breaks::{self, Active, LEAD_MS, MS, Mode, Pending, Preset, Return};
use crate::runner::{self, Log};
use crate::{Run, tai_now_ns, tai_offset_ns};

/// Meldungen mit festem Zeitpunkt werden so lange vorher verschickt.
const COMMIT_NS: u64 = 3_000 * MS;
/// Eine geplante Meldung, die so lange nicht drankam, entfällt.
const STALE_NS: u64 = 600_000 * MS;
/// Selbsttätige Meldungen erscheinen so lange vorher in der Warteliste (absagbar).
const AUTO_AHEAD_MS: i64 = 600_000;
const AS_RUN_MAX: usize = 2_000;

impl Run {
    pub fn log_event(&mut self, mut v: serde_json::Value) {
        // Uhrzeit für Timeline, Rückblick und das Protokoll im Orchestrator (die Ereignisse tragen TAI).
        let unix_ms = |tai: u64| (tai as i128 - tai_offset_ns()) as i64 / MS as i64;
        if let Some(at) = v["startTaiNs"].as_u64().or_else(|| v["taiNs"].as_u64()) {
            v["atUnixMs"] = json!(unix_ms(at));
        }
        if let Some(end) = v["endTaiNs"].as_u64() {
            v["endUnixMs"] = json!(unix_ms(end));
        }
        self.outbox.push_back(v.clone());
        while self.outbox.len() > AS_RUN_MAX {
            self.outbox.pop_front();
        }
        self.as_run.push(v);
        if self.as_run.len() > AS_RUN_MAX {
            let n = self.as_run.len() - AS_RUN_MAX;
            self.as_run.drain(..n);
        }
    }

    pub fn note(&mut self, event: &str, text: String) {
        self.log_event(json!({"event": event, "text": text, "taiNs": tai_now_ns()}));
    }

    /// Neue Generation: Stimmen, die ab jetzt geschickt werden, sind für den Player andere als die bisherigen.
    pub fn next_gen(&mut self) {
        self.epoch = (tai_now_ns() / MS).max(self.epoch + 1);
        self.sent.clear();
    }

    /// Stelle im Programm in ms ab Logbeginn; steht während einer Unterbrechung still.
    pub fn elapsed_ms(&self, now: u64) -> Option<i64> {
        if self.start_tai_ns == 0 {
            return None;
        }
        Some(self.hold_ms.unwrap_or_else(|| ((now.max(self.floor_tai_ns) as i128 - self.start_tai_ns as i128).div_euclid(MS as i128)) as i64))
    }

    pub fn program_end_ms(&self) -> i64 {
        self.placed.last().map_or(0, |p| p.end_ms)
    }

    pub fn running(&self, now: u64) -> bool {
        self.elapsed_ms(now).is_some_and(|e| e < self.program_end_ms())
    }

    fn tai_of(&self, ms: i64) -> u64 {
        (self.start_tai_ns as i128 + ms as i128 * MS as i128).max(0) as u64
    }

    /// Das Programm geht zum Zeitpunkt `at` an der Stelle `ms` weiter. Harte Marken danach werden neu eingerechnet.
    pub fn retime(&mut self, ms: i64, at: u64) {
        self.start_tai_ns = (at as i128 - ms as i128 * MS as i128).max(1) as u64;
        self.floor_tai_ns = at;
        self.hold_ms = None;
        self.next_gen();
        // Das laufende (oder als Nächstes einsetzende) Element bleibt, alles danach darf angepasst werden.
        let Some(first) = self.placed.iter().position(|p| p.start_ms > ms) else { return };
        let Some(log) = self.log.clone() else { return };
        let tail_unix = ((self.tai_of(self.placed[first].start_ms) as i128 - tai_offset_ns()) / MS as i128) as i64;
        let mut tail = Log { items: log.items[first..].to_vec(), ..log.clone() };
        // Marke auf dem ersten Element des Rests: davor ist nichts mehr zu verschieben.
        let head_fix = tail.items[0].fix_at_unix_ms.take();
        if !tail.items.iter().any(|i| i.fix_at_unix_ms.is_some()) {
            return;
        }
        let fitted = runner::apply_fixtimes(&tail, tail_unix, &Config::default(), &backtime::Params::default()).and_then(|(mut adj, notes, residual)| {
            adj.items[0].fix_at_unix_ms = head_fix;
            let items = log.items[..first].iter().cloned().chain(adj.items).collect();
            let new = Log { items, fillers: adj.fillers, ..log.clone() };
            Ok((runner::plan(&new, &Config::default())?, new, notes, residual))
        });
        match fitted {
            Ok((placed, new, notes, residual)) => {
                self.placed = placed;
                self.log = Some(new);
                for n in notes {
                    self.note("backtiming", n);
                }
                self.log_event(json!({"event": "backtiming-result", "residualMs": residual, "taiNs": tai_now_ns()}));
            }
            Err(e) => self.note("backtiming", format!("Marken nach der Unterbrechung nicht erreichbar: {e}")),
        }
    }

    /// Ein Element lässt sich nicht abspielen: herausnehmen, statt eine Lücke zu senden. Liefert Stimmen, die der Player vergessen soll.
    pub fn skip_item(&mut self, i: usize, why: &str, now: u64) -> Vec<String> {
        let Some(mut log) = self.log.clone().filter(|l| i < l.items.len()) else { return vec![] };
        let gone = log.items.remove(i);
        self.last_error = format!("„{}“ übersprungen: {why}", gone.title.as_deref().unwrap_or(&gone.id));
        let text = self.last_error.clone();
        self.note("skipped", text);
        let begin = self.placed.get(i).map_or(0, |p| p.start_ms);
        let Ok(placed) = runner::plan(&log, &Config::default()) else { return vec![] };
        let late = self.hold_ms.is_none() && self.elapsed_ms(now).unwrap_or(0) + 1_000 > begin;
        let next = placed.get(i).map(|p| p.start_ms);
        self.log = Some(log);
        self.placed = placed;
        let stale: Vec<String> = self.sent.iter().filter(|(k, _)| **k >= i).map(|(_, v)| v.clone()).collect();
        if let (true, Some(ms)) = (late, next) {
            // Seine Zeit läuft schon: der Nachfolger beginnt sofort. Das Vorige klingt im Player unberührt aus.
            self.retime(ms, now + LEAD_MS * MS);
        } else {
            let keep: Vec<_> = self.sent.iter().filter(|(k, _)| **k < i).map(|(k, v)| (*k, v.clone())).collect();
            self.next_gen();
            self.sent.extend(keep);
        }
        stale
    }

    pub fn preset(&self, id: &str) -> Option<&Preset> {
        self.presets.iter().find(|p| p.id == id)
    }

    /// Einsatz einer wartenden Meldung, soweit schon bestimmt.
    pub fn due_at(&self, p: &Pending, now: u64) -> u64 {
        let soon = now + LEAD_MS * MS;
        if let Some(t) = p.at_tai_ns {
            return t;
        }
        if !self.running(now) || self.hold_ms.is_some() {
            return soon;
        }
        self.placed.iter().map(|x| self.tai_of(x.start_ms)).find(|t| *t > soon && *t > self.floor_tai_ns).unwrap_or_else(|| self.tai_of(self.program_end_ms())).max(soon)
    }

    pub fn enqueue(&mut self, preset_id: &str, at_tai_ns: Option<u64>, auto: bool) -> Result<(), String> {
        let p = self.preset(preset_id).ok_or("diese Meldung gibt es nicht")?;
        breaks::lengths(p, &self.files)?;
        if self.target_label.is_empty() {
            return Err("kein Ziel (Segue-Player) gewählt".into());
        }
        if self.pending.len() >= 32 {
            return Err("zu viele wartende Meldungen".into());
        }
        let uid = (tai_now_ns() / MS).max(self.last_uid + 1);
        self.last_uid = uid;
        self.pending.push(Pending { uid, preset_id: preset_id.into(), at_tai_ns, auto });
        Ok(())
    }

    /// Selbsttätige Meldungen rechtzeitig in die Warteliste stellen (jede genau einmal, auch wenn sie abgesagt wurde).
    pub fn enqueue_auto(&mut self, now_unix_ms: i64) {
        for p in self.presets.clone() {
            let from = self.auto_done.get(&p.id).copied().unwrap_or(0).max(now_unix_ms);
            let Some(t) = breaks::next_auto(&p, from).filter(|t| *t - now_unix_ms <= AUTO_AHEAD_MS) else { continue };
            self.auto_done.insert(p.id.clone(), t);
            let tai = (t as i128 * MS as i128 + tai_offset_ns()) as u64;
            if let Err(e) = self.enqueue(&p.id, Some(tai), true) {
                self.last_error = format!("Meldung zur vollen Minute nicht geplant: {e}");
                let text = self.last_error.clone();
                self.note("break-skipped", text);
            }
        }
    }

    /// Ein Schritt: Beendetes ablegen, Überfälliges schließen, Fälliges auslösen.
    pub fn break_tick(&mut self, now: u64) {
        if let Some(a) = &self.active {
            if a.t1.is_some_and(|t| now > t + a.preset.fade_ms * MS) && a.delivered() {
                let v = json!({"event": "break-end", "label": a.preset.label, "by": a.ended_by, "taiNs": a.t1});
                self.active = None;
                self.log_event(v);
            } else if a.overdue(now) {
                self.break_finish(now, true, "max");
            }
        }
        let start = self.start_tai_ns;
        if self.hold_ms.is_none() && start > now && start - now < 2_000 * MS {
            if let Some(a) = self.active.as_mut().filter(|a| a.t_out.is_none() && a.resume_ms.is_none() && a.pauses()) {
                a.hold_start(start);
                self.next_gen();
                self.hold_ms = Some(0);
            }
        }
        let busy_until = self.active.as_ref().map(|a| a.t1.unwrap_or(u64::MAX));
        let mut i = 0;
        while i < self.pending.len() {
            let p = self.pending[i].clone();
            let at = self.due_at(&p, now);
            // Sofort Ausgelöstes verdrängt Laufendes, Geplantes wartet auf dessen Ende.
            let instant = p.at_tai_ns == Some(0);
            let at = if instant { now + LEAD_MS * MS } else { busy_until.map_or(at, |b| at.max(b)) };
            if !instant && at > now + COMMIT_NS {
                if p.at_tai_ns.is_some_and(|t| now > t.saturating_add(STALE_NS)) {
                    self.pending.remove(i);
                    self.note("break-skipped", "geplante Meldung entfallen: der Sendeplatz war zu lange belegt".into());
                    continue;
                }
                i += 1;
                continue;
            }
            // Solange noch eine Meldung aktiv ist, wird die nächste geplante erst nach deren Ende ausgelöst.
            if !instant && self.active.is_some() {
                i += 1;
                continue;
            }
            self.pending.remove(i);
            self.commit(&p, at.max(now + LEAD_MS * MS));
            return;
        }
    }

    fn commit(&mut self, p: &Pending, t0: u64) {
        let Some(preset) = self.preset(&p.preset_id).cloned() else { return };
        let (len, notes) = match breaks::lengths(&preset, &self.files) {
            Ok(x) => x,
            Err(e) => {
                self.last_error = e.clone();
                return self.note("break-skipped", e);
            }
        };
        for n in notes {
            self.note("break-note", format!("{}: {n}", preset.label));
        }
        // Steht das Programm wegen einer früheren Meldung noch still, muss es auch nach dieser dort weitergehen.
        let held = self.hold_ms.is_some() || self.floor_tai_ns > t0;
        let mut resume = None;
        // Beginnt das Programm erst nach der Meldung, bleibt sein Beginn, wie er ist; fällt er hinein, wartet es (offene Meldung: `break_tick`).
        let before = self.hold_ms.is_none() && self.elapsed_ms(t0).is_some_and(|e| e < 0);
        let harmless = preset.open || t0 + (len.jingle_in + len.body + len.jingle_out) * MS <= self.start_tai_ns;
        if before && harmless {
            // nichts zu tun
        } else if self.running(t0) && (held || (preset.mode == Mode::Interrupt && preset.ret != Return::Clock)) {
            let e = self.elapsed_ms(t0).unwrap_or(0).max(0);
            resume = Some(match preset.ret {
                Return::Next if preset.mode == Mode::Interrupt => self.placed.iter().map(|x| x.start_ms).find(|s| *s >= e).unwrap_or(e), // kein weiteres: lieber an derselben Stelle weiter als Stille
                _ => e,
            });
        }
        let mut a = Active::new(p.uid, preset, len, t0, resume);
        if let Some(old) = self.active.take() {
            let mut calls = old.silence(t0);
            calls.append(&mut a.calls);
            a.calls = calls;
            self.log_event(json!({"event": "break-end", "label": old.preset.label, "by": "replaced", "taiNs": t0}));
        }
        self.log_event(json!({"event": "break", "label": a.preset.label, "taiNs": t0, "auto": p.auto, "endTaiNs": a.t1}));
        if let Some(ms) = resume {
            self.next_gen();
            self.hold_ms = Some(ms);
            if let Some(t1) = a.t1 {
                self.retime(ms, t1);
            }
        }
        self.active = Some(a);
    }

    /// Laufende Meldung beenden; `jingle` = mit Schlussjingle.
    pub fn break_finish(&mut self, now: u64, jingle: bool, by: &str) -> bool {
        let Some(a) = self.active.as_mut() else { return false };
        if !a.finish(now, jingle, by) {
            return false;
        }
        if let (Some(ms), Some(t1)) = (a.resume_ms, a.t1) {
            self.retime(ms, t1);
        }
        true
    }

    /// Alles beenden („Stoppen“).
    pub fn stop_all(&mut self, fade_ms: u64) {
        self.start_tai_ns = 0;
        self.floor_tai_ns = 0;
        self.hold_ms = None;
        self.active = None;
        self.sent.clear();
        self.stop_pending = Some(fade_ms);
        self.log_event(json!({"event": "stop", "taiNs": tai_now_ns()}));
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::load_log;

    const S: u64 = 1_000 * MS;
    const T: u64 = 1_000_000 * S;

    fn run() -> Run {
        let items: Vec<_> = ["a", "b", "c"].iter().map(|id| json!({"id": id, "kind": "song", "file": format!("{id}.wav"), "durationMs": 200_000, "outroMs": 195_000})).collect();
        let mut r = Run { target_label: "p".into(), lookahead_ms: 30_000, presets: breaks::defaults(), ..Run::default() };
        r.files.insert("n.wav".into(), Ok(60_000));
        load_log(&mut r, serde_json::from_value(json!({"logId": "l", "items": items})).unwrap()).unwrap();
        r.start_tai_ns = T;
        r
    }
    fn due(r: &Run, now: u64) -> Vec<runner::PlayCall> {
        let Some(log) = r.log.as_ref().filter(|_| r.hold_ms.is_none()) else { return vec![] };
        runner::due(log, &r.placed, r.start_tai_ns, r.floor_tai_ns, now, r.lookahead_ms, r.epoch, &r.sent)
    }

    #[test]
    fn open_interruption_holds_the_program_and_resumes_at_the_same_place() {
        let mut r = run();
        r.enqueue("danger", Some(0), false).unwrap();
        r.break_tick(T + 50 * S);
        let e = r.elapsed_ms(T + 90 * S).unwrap();
        assert_eq!(e, 50_000 + LEAD_MS as i64);
        assert!(due(&r, T + 90 * S).is_empty(), "während der Meldung kein Programm");
        assert!(r.break_finish(T + 100 * S, true, "operator"));
        let t1 = r.active.as_ref().unwrap().t1.unwrap();
        let d = due(&r, T + 100 * S);
        assert_eq!((d[0].start_at_tai_ns, d[0].placed.offset_ms, d[0].index), (t1, e, 0));
        assert_eq!(r.elapsed_ms(t1 + S), Some(e + 1_000));
    }

    #[test]
    fn known_length_news_return_with_the_next_element() {
        let mut r = run();
        r.presets[2].open = false;
        r.presets[2].body = "n.wav".into();
        r.enqueue("news", None, false).unwrap();
        let now = T + 100 * S;
        r.break_tick(now);
        assert!(r.active.is_none(), "wartet auf das Musikende");
        let now = T + 193 * S;
        r.break_tick(now);
        let a = r.active.clone().unwrap();
        assert_eq!(a.t0, T + 195 * S);
        assert_eq!(a.t1, Some(T + 255 * S));
        let d = due(&r, T + 230 * S);
        assert_eq!((d.len(), d[0].index, d[0].placed.offset_ms, d[0].start_at_tai_ns), (1, 1, 0, T + 255 * S));
        r.active.as_mut().unwrap().calls.iter_mut().for_each(|c| c.done = true);
        r.break_tick(T + 256 * S);
        assert!(r.active.is_none());
    }

    #[test]
    fn an_urgent_break_replaces_news_and_the_program_still_returns() {
        let mut r = run();
        r.presets[2].open = false;
        r.presets[2].body = "n.wav".into();
        r.enqueue("news", Some(0), false).unwrap();
        r.break_tick(T + 50 * S);
        r.enqueue("traffic", Some(0), false).unwrap();
        r.break_tick(T + 60 * S);
        let a = r.active.clone().unwrap();
        assert_eq!(a.preset.id, "traffic");
        assert!(a.calls.iter().any(|c| c.method == "stop"));
        assert_eq!(a.resume_ms, Some(195_000), "die Nachrichten sollten mit dem nächsten Element enden");
        assert!(due(&r, T + 200 * S).is_empty());
        r.break_finish(T + 90 * S, false, "abort");
        assert_eq!(due(&r, T + 90 * S)[0].index, 1);
    }

    #[test]
    fn ducking_leaves_the_timeline_alone_and_works_without_a_program() {
        let mut r = run();
        r.enqueue("traffic", Some(0), false).unwrap();
        r.break_tick(T + 50 * S);
        assert_eq!((r.start_tai_ns, r.hold_ms), (T, None));
        let mut r = run();
        r.start_tai_ns = 0;
        r.enqueue("danger", Some(0), false).unwrap();
        r.break_tick(T);
        assert!(r.active.is_some() && r.hold_ms.is_none());
        assert!(r.break_finish(T + 5 * S, true, "operator"));
        assert_eq!(r.start_tai_ns, 0);
    }

    #[test]
    fn a_break_before_the_start_only_delays_the_program_if_it_has_to() {
        let mut r = run();
        r.enqueue("danger", Some(0), false).unwrap();
        r.break_tick(T - 20 * S);
        assert!(r.break_finish(T - 10 * S, false, "abort"));
        assert_eq!((r.start_tai_ns, r.hold_ms), (T, None));
        let mut r = run();
        r.enqueue("danger", Some(0), false).unwrap();
        r.break_tick(T - 20 * S);
        r.break_tick(T - S);
        assert_eq!(r.hold_ms, Some(0));
        assert!(r.break_finish(T + 10 * S, false, "abort"));
        assert_eq!(due(&r, T + 10 * S)[0].start_at_tai_ns, T + 10 * S + LEAD_MS * MS);
    }

    #[test]
    fn unplayable_items_are_skipped_without_a_gap() {
        let mut r = run();
        r.sent.insert(0, "v0".into());
        r.sent.insert(1, "v1".into());
        let stale = r.skip_item(1, "nicht lesbar", T + 170 * S);
        assert_eq!(stale, ["v1"]);
        let d = due(&r, T + 170 * S);
        assert_eq!((d.len(), d[0].item_id.as_str(), d[0].start_at_tai_ns), (1, "c", T + 195 * S));
        // Zu spät bemerkt: der Nachfolger setzt sofort ein.
        let mut r = run();
        r.skip_item(1, "nicht lesbar", T + 200 * S);
        let d = due(&r, T + 200 * S);
        assert_eq!((d[0].item_id.as_str(), d[0].start_at_tai_ns), ("c", T + 200 * S + LEAD_MS * MS));
    }

    #[test]
    fn hard_marks_after_a_break_are_met_again() {
        let mut r = run();
        let off = tai_offset_ns();
        let mut log = r.log.clone().unwrap();
        log.items[1].optional = true;
        log.items[2].fix_at_unix_ms = Some(((T as i128 + 390 * S as i128 - off) / MS as i128) as i64);
        r.placed = runner::plan(&log, &Config::default()).unwrap();
        r.log = Some(log);
        r.retime(100_000, T + 295 * S);
        // 195 s später als geplant: „b“ entfällt, „c“ trifft die Marke.
        assert_eq!(r.log.as_ref().unwrap().items.iter().map(|i| i.id.as_str()).collect::<Vec<_>>(), ["a", "c"]);
        assert_eq!(r.tai_of(r.placed[1].start_ms), T + 390 * S);
    }

    #[test]
    fn auto_breaks_are_queued_once() {
        let mut r = run();
        r.presets[1].auto_minutes = vec![30];
        r.enqueue_auto(25 * 60_000);
        r.enqueue_auto(26 * 60_000);
        assert_eq!(r.pending.len(), 1);
        r.pending.clear();
        r.enqueue_auto(27 * 60_000);
        assert!(r.pending.is_empty(), "abgesagt bleibt abgesagt");
    }

    #[test]
    fn restarting_the_same_log_uses_new_voices() {
        let mut r = run();
        r.next_gen();
        let a = due(&r, T)[0].voice_id.clone();
        r.stop_all(0);
        r.start_tai_ns = T;
        r.next_gen();
        assert_ne!(a, due(&r, T)[0].voice_id);
    }
}
