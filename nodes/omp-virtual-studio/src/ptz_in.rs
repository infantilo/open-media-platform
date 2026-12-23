//! Das Studio als PTZ-Kamera: nimmt VISCA über IP an (UDP), damit `omp-ptz`, Stream Deck oder ein Hardware-Bedienpult die
//! virtuelle Kamera fahren wie eine echte. Schwenk → `camera.x`, Neigung → `camera.y`, Zoom → `camera.zoom`; die 64
//! Kamera-Voreinstellungen liegen im Zustand des Nodes. VISCA kennt keine Anmeldung: gebunden wird nur an die Node-Adresse.

use std::net::UdpSocket;
use std::sync::Arc;
use std::time::{Duration, Instant};

use omp_ptz::sim::{PAN_RANGE, SimCam, TILT_MAX, ZOOM_MAX};

use crate::engine::Shared;

/// Kamera mit symmetrischem Neigebereich (das Bild soll sich nach unten so weit verschieben lassen wie nach oben).
pub fn camera() -> SimCam {
    let mut cam = SimCam::new(Instant::now());
    cam.tilt_min = -TILT_MAX;
    cam
}

/// (camera.x, camera.y, camera.zoom) → Kameraposition.
pub fn to_camera(cam: &mut SimCam, (x, y, zoom): (f64, f64, f64)) {
    cam.pan = x / 100.0 * PAN_RANGE as f64;
    cam.tilt = y / 100.0 * TILT_MAX as f64;
    cam.zoom = (zoom - 100.0) / 200.0 * ZOOM_MAX as f64;
}

/// Kameraposition → (camera.x, camera.y, camera.zoom).
pub fn from_camera(cam: &SimCam) -> (f64, f64, f64) {
    let round = |v: f64| (v * 100.0).round() / 100.0;
    (round(cam.pan / PAN_RANGE as f64 * 100.0), round(cam.tilt / TILT_MAX as f64 * 100.0), round(100.0 + cam.zoom / ZOOM_MAX as f64 * 200.0))
}

/// Bindet den ersten freien Port ab `first` (mehrere Instanzen auf einem Rechner) und startet den Empfänger.
pub fn spawn(shared: Arc<Shared>, host: &str, first: u16) -> std::io::Result<u16> {
    let sock = (first..first.saturating_add(16))
        .find_map(|p| UdpSocket::bind((host, p)).ok())
        .ok_or_else(|| std::io::Error::other("kein freier UDP-Port"))?;
    sock.set_read_timeout(Some(Duration::from_millis(20)))?;
    let port = sock.local_addr()?.port();
    std::thread::spawn(move || {
        let mut buf = [0u8; 64];
        let mut moved_at: Option<Instant> = None;
        while !shared.stopped() {
            let received = sock.recv_from(&mut buf).ok();
            let now = Instant::now();
            let mut cam = shared.ptz.lock().expect("lock poisoned");
            cam.commands.clear(); // nur der Simulator-Test wertet das Protokoll aus
            let mut moved = cam.moving();
            if !moved {
                // Bedienfeld, Voreinstellung oder Kameradaten haben Vorrang: die Position folgt dem Bild.
                to_camera(&mut cam, shared.camera_pose());
            }
            cam.advance(now);
            if let Some((n, from)) = received {
                let before = (cam.pan, cam.tilt, cam.zoom);
                let replies = cam.datagram(now, &buf[..n]);
                moved |= cam.moving() || before != (cam.pan, cam.tilt, cam.zoom);
                for r in replies {
                    let _ = sock.send_to(&r, from);
                }
            }
            if moved {
                shared.drive_camera(from_camera(&cam));
                moved_at = Some(now);
            }
            drop(cam);
            shared.set_ptz_driving(moved_at.is_some_and(|t| t.elapsed() < Duration::from_millis(500)));
        }
    });
    Ok(port)
}

#[cfg(test)]
mod tests {
    use super::*;
    use omp_ptz::visca::{self, PanDir, TiltDir};

    #[test]
    fn fahrbefehl_bewegt_die_virtuelle_kamera_in_bildeinheiten() {
        let mut cam = camera();
        to_camera(&mut cam, (0.0, 0.0, 100.0));
        assert_eq!(from_camera(&cam), (0.0, 0.0, 100.0));
        let t0 = Instant::now();
        cam.advance(t0);
        cam.handle(t0, &visca::pan_tilt_drive(0x18, 0x14, PanDir::Right, TiltDir::Down));
        cam.advance(t0 + Duration::from_secs(1));
        let (x, y, _) = from_camera(&cam);
        assert!(x > 30.0 && y < -50.0, "rechts und deutlich nach unten: {x} {y}");
    }
}
