//! Woher die Kamerabewegung kommt: Bedienung (mit weicher Nachführung), langsame Eigenbewegung, Stand der Person im Bild oder
//! Lagedaten eines Kamerasensors/Schwenkkopfs über UDP (FreeD, Pakettyp D1).

use std::collections::VecDeque;
use std::net::UdpSocket;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use crate::scene::Pose;

/// Lage aus einem D1-Paket: Winkel in Grad, Ort in Millimetern, Zoom als Rohwert des Objektivgebers.
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct Sample {
    pub pan: f32,
    pub tilt: f32,
    pub x: f32,
    pub y: f32,
    pub height: f32,
    pub zoom: u32,
}

/// D1-Paket: 29 Byte, `D1`, Kameranummer, Pan/Tilt/Roll (24 Bit mit Vorzeichen, 1/32768 Grad), X/Y/Höhe (1/64 mm), Zoom, Fokus (24 Bit
/// ohne Vorzeichen), 2 Byte frei, Prüfsumme (0x40 minus Summe aller Bytes davor).
pub fn parse_d1(p: &[u8]) -> Option<(u8, Sample)> {
    if p.len() < 29 || p[0] != 0xd1 {
        return None;
    }
    let sum = p[..28].iter().fold(0x40u8, |s, b| s.wrapping_sub(*b));
    if sum != p[28] {
        return None;
    }
    let raw = |i: usize| u32::from_be_bytes([0, p[i], p[i + 1], p[i + 2]]);
    let signed = |i: usize| ((raw(i) << 8) as i32 >> 8) as f32;
    let angle = |i: usize| signed(i) / 32768.0;
    Some((p[1], Sample { pan: angle(2), tilt: angle(5), x: signed(11) / 64.0, y: signed(14) / 64.0, height: signed(17) / 64.0, zoom: raw(20) }))
}

/// Empfänger mit kurzem Verlauf: das Bild kommt später an als die Lagedaten, abgefragt wird der Stand von vor `delay`.
#[derive(Default)]
pub struct History {
    entries: VecDeque<(Instant, Sample)>,
}

impl History {
    pub fn push(&mut self, at: Instant, s: Sample) {
        self.entries.push_back((at, s));
        while self.entries.len() > 2 && self.entries.front().is_some_and(|(t, _)| at.duration_since(*t) > Duration::from_secs(2)) {
            self.entries.pop_front();
        }
    }
    pub fn latest(&self) -> Option<(Instant, Sample)> {
        self.entries.back().copied()
    }
    /// Zwischen zwei Paketen wird linear gemittelt.
    pub fn at(&self, t: Instant) -> Option<Sample> {
        let i = self.entries.partition_point(|(e, _)| *e <= t);
        let Some((t0, a)) = i.checked_sub(1).map(|i| self.entries[i]) else { return self.entries.front().map(|e| e.1) };
        let Some((t1, b)) = self.entries.get(i).copied() else { return Some(a) };
        let f = t.duration_since(t0).as_secs_f32() / t1.duration_since(t0).as_secs_f32().max(1e-6);
        let l = |a: f32, b: f32| a + (b - a) * f;
        Some(Sample {
            pan: l(a.pan, b.pan),
            tilt: l(a.tilt, b.tilt),
            x: l(a.x, b.x),
            y: l(a.y, b.y),
            height: l(a.height, b.height),
            zoom: l(a.zoom as f32, b.zoom as f32) as u32,
        })
    }
}

/// UDP-Empfang in eigenem Thread; endet mit dem Verwerfen.
pub struct Receiver {
    pub port: u16,
    pub camera: u8,
    pub history: Arc<Mutex<History>>,
    stop: Arc<AtomicBool>,
    thread: Option<std::thread::JoinHandle<()>>,
}

impl Receiver {
    /// `camera`: Kameranummer im Paket, 0 = jede.
    pub fn start(port: u16, camera: u8) -> Result<Receiver, String> {
        let socket = UdpSocket::bind(("0.0.0.0", port)).map_err(|e| format!("Kameradaten: UDP-Port {port} nicht verfügbar: {e}"))?;
        socket.set_read_timeout(Some(Duration::from_millis(500))).map_err(|e| e.to_string())?;
        let (history, stop) = (Arc::new(Mutex::new(History::default())), Arc::new(AtomicBool::new(false)));
        let (h, s) = (history.clone(), stop.clone());
        let thread = std::thread::Builder::new()
            .name("kameradaten".into())
            .spawn(move || {
                let mut buf = [0u8; 256];
                while !s.load(Ordering::Relaxed) {
                    if let Ok(n) = socket.recv(&mut buf)
                        && let Some((id, sample)) = parse_d1(&buf[..n])
                        && (camera == 0 || id == camera)
                    {
                        h.lock().expect("lock poisoned").push(Instant::now(), sample);
                    }
                }
            })
            .map_err(|e| e.to_string())?;
        Ok(Receiver { port, camera, history, stop, thread: Some(thread) })
    }
}

impl Drop for Receiver {
    fn drop(&mut self) {
        self.stop.store(true, Ordering::Relaxed);
        if let Some(t) = self.thread.take() {
            let _ = t.join();
        }
    }
}

/// Objektiv und Aufbau für die Umrechnung von Lagedaten in Bildpunkte.
#[derive(Clone, Copy, Debug)]
pub struct Lens {
    /// Waagerechter Bildwinkel in Grad bei `raw_wide` bzw. `raw_tele`.
    pub fov_wide: f32,
    pub fov_tele: f32,
    pub raw_wide: f32,
    pub raw_tele: f32,
    /// Abstand Kamera–Person in Metern (für die Parallaxe bei Ortswechsel).
    pub distance: f32,
}

impl Lens {
    /// Tangens des halben Bildwinkels; dazwischen gleichmäßig in Brennweiten-Verhältnissen.
    fn half_tan(&self, raw: u32) -> f32 {
        let t = |f: f32| (f.clamp(1.0, 150.0).to_radians() * 0.5).tan();
        let span = self.raw_tele - self.raw_wide;
        let f = if span.abs() < 1.0 { 0.0 } else { ((raw as f32 - self.raw_wide) / span).clamp(0.0, 1.0) };
        t(self.fov_wide) * (t(self.fov_tele) / t(self.fov_wide)).powf(f)
    }

    /// Lage des Hintergrunds gegenüber der Bezugslage `r`. Ein Schwenk nach rechts (Pan positiv) schiebt das Bild nach links; eine
    /// Fahrt nach rechts (X) verschiebt eine Ebene der Tiefe t um `f · dx / Abstand · (1 − t)` nach links.
    pub fn pose(&self, s: &Sample, r: &Sample, width: f32) -> Pose {
        let (now, base) = (self.half_tan(s.zoom), self.half_tan(r.zoom));
        let f = width * 0.5 / now;
        let angle = |a: f32, b: f32| f * (a - b).clamp(-80.0, 80.0).to_radians().tan();
        let travel = f / (self.distance.max(0.3) * 1000.0);
        let (dx, dy) = ((s.x - r.x) * travel, (s.height - r.height) * travel);
        // Bild nach unten = Kamera nach oben (Tilt positiv = hoch)
        Pose { rot: (-angle(s.pan, r.pan) - dx, angle(s.tilt, r.tilt) + dy), shift: (dx, -dy), zoom: base / now }
    }
}

/// Weiche Nachführung (kritisch gedämpft): folgt ohne Überschwingen, `time` ≈ Zeit bis fast am Ziel.
#[derive(Clone, Copy, Debug, Default)]
pub struct Follow {
    pub value: f32,
    speed: f32,
}

impl Follow {
    /// Ruht bei `value`.
    pub fn at(value: f32) -> Follow {
        Follow { value, speed: 0.0 }
    }

    pub fn step(&mut self, target: f32, time: f32, dt: f32) -> f32 {
        if time < 0.02 {
            *self = Follow { value: target, speed: 0.0 };
            return target;
        }
        let w = 5.0 / time;
        let d = self.value - target;
        let c = self.speed + w * d;
        let e = (-w * dt).exp();
        self.value = target + (d + c * dt) * e;
        self.speed = (self.speed - w * c * dt) * e;
        // Am Ziel einrasten: danach steht der Hintergrund und kostet nichts mehr.
        if (self.value - target).abs() < 2e-5 && self.speed.abs() < 2e-4 {
            *self = Follow { value: target, speed: 0.0 };
        }
        self.value
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn packet(pan: f32, x: f32, zoom: u32) -> Vec<u8> {
        let i24 = |v: i32| v.to_be_bytes()[1..].to_vec();
        let mut p = vec![0xd1, 1];
        for v in [(pan * 32768.0) as i32, (-5.5f32 * 32768.0) as i32, 0, (x * 64.0) as i32, 0, 1500 * 64, zoom as i32, 0] {
            p.extend(i24(v));
        }
        p.extend([0, 0]);
        p.push(p.iter().fold(0x40u8, |s, b| s.wrapping_sub(*b)));
        p
    }

    #[test]
    fn paket_lesen_und_beschaedigte_ablehnen() {
        let p = packet(-12.25, 250.0, 4000);
        assert_eq!(p.len(), 29);
        let (id, s) = parse_d1(&p).unwrap();
        assert_eq!((id, s.pan, s.tilt, s.x, s.height, s.zoom), (1, -12.25, -5.5, 250.0, 1500.0, 4000));
        let mut bad = p.clone();
        bad[4] ^= 1;
        assert!(parse_d1(&bad).is_none() && parse_d1(&p[..20]).is_none());
    }

    #[test]
    fn verlauf_mittelt_zwischen_paketen() {
        let mut h = History::default();
        let t = Instant::now();
        h.push(t, Sample { pan: 0.0, ..Default::default() });
        h.push(t + Duration::from_millis(20), Sample { pan: 2.0, ..Default::default() });
        assert!((h.at(t + Duration::from_millis(5)).unwrap().pan - 0.5).abs() < 1e-3);
        assert_eq!(h.at(t + Duration::from_secs(1)).unwrap().pan, 2.0);
        assert_eq!(h.at(t - Duration::from_millis(1)).unwrap().pan, 0.0);
    }

    #[test]
    fn schwenk_fahrt_und_zoom_in_bildpunkten() {
        let lens = Lens { fov_wide: 60.0, fov_tele: 6.0, raw_wide: 0.0, raw_tele: 1000.0, distance: 3.0 };
        let r = Sample::default();
        let w = 1920.0;
        // Halber Bildwinkel Schwenk = halbe Bildbreite.
        let p = lens.pose(&Sample { pan: 30.0, ..r }, &r, w);
        assert!((p.rot.0 + 960.0).abs() < 0.5 && p.shift.0 == 0.0 && p.zoom == 1.0, "{p:?}");
        // Fahrt: Ebene in unendlicher Entfernung (t = 1) steht im Bild, die auf Höhe der Person wandert wie die Person.
        let p = lens.pose(&Sample { x: 300.0, ..r }, &r, w);
        assert!((p.rot.0 + p.shift.0).abs() < 1e-3 && p.rot.0 < -100.0, "{p:?}");
        let p = lens.pose(&Sample { zoom: 1000, ..r }, &r, w);
        assert!((p.zoom - 30f32.to_radians().tan() / 3f32.to_radians().tan()).abs() < 0.01, "{p:?}");
    }

    #[test]
    fn nachfuehrung_ohne_ueberschwingen_und_mit_einrasten() {
        let mut f = Follow::default();
        let mut last = 0.0;
        for _ in 0..200 {
            let v = f.step(1.0, 1.0, 0.02);
            assert!(v >= last && v <= 1.0);
            last = v;
        }
        assert_eq!(last, 1.0);
    }
}
