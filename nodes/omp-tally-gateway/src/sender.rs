//! Sendet den Anzeigenstand an die Ziele: bei jeder Änderung sofort und zyklisch als Auffrischung (UDP verliert Pakete,
//! und ein neu gestartetes Ziel braucht den Stand). Ein Thread je Ziel, damit ein totes TCP-Ziel die anderen nicht bremst.

use std::io::Write;
use std::net::{SocketAddr, TcpStream, ToSocketAddrs, UdpSocket};
use std::sync::mpsc::{Receiver, RecvTimeoutError};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use crate::config::{Lamps, Output, Transport, Version};
use crate::tsl::{self, Colour, Display};

/// Anzeige ohne Zielfarben: Adresse, Text, „auf Sendung“.
#[derive(Clone, Debug, PartialEq)]
pub struct Line {
    pub index: u16,
    pub text: String,
    pub on: bool,
}

#[derive(Clone, Default)]
pub struct Status {
    pub sent: u64,
    pub error: String,
}

pub fn display_for(line: &Line, o: &Output) -> Display {
    let pick = |wanted: bool| if line.on && wanted { Colour::Red } else { Colour::Off };
    Display {
        index: line.index,
        text: line.text.clone(),
        lh: pick(matches!(o.lamps, Lamps::All | Lamps::Lh)),
        txt: pick(matches!(o.lamps, Lamps::All | Lamps::Text)),
        rh: pick(matches!(o.lamps, Lamps::All | Lamps::Rh)),
        brightness: o.brightness,
    }
}

/// Pakete (bereits mit TCP-Rahmen, falls nötig) für ein Ziel.
pub fn packets(o: &Output, lines: &[Line]) -> Vec<Vec<u8>> {
    let displays: Vec<Display> = lines.iter().map(|l| display_for(l, o)).collect();
    match o.version {
        Version::V31 => displays.iter().filter_map(tsl::v31).collect(),
        Version::V40 => displays.iter().filter_map(tsl::v40).collect(),
        Version::V50 => {
            let p = tsl::v50(o.screen, &displays);
            match o.transport {
                Transport::Udp => p,
                Transport::Tcp => p.iter().map(|x| tsl::wrap_stream(x)).collect(),
            }
        }
    }
}

enum Link {
    Udp(UdpSocket, SocketAddr),
    Tcp(TcpStream),
}

fn resolve(o: &Output) -> Result<SocketAddr, String> {
    (o.host.as_str(), o.port).to_socket_addrs().map_err(|e| format!("{}: {e}", o.host))?.next().ok_or_else(|| format!("{}: keine Adresse", o.host))
}

fn open(o: &Output) -> Result<Link, String> {
    let addr = resolve(o)?;
    Ok(match o.transport {
        Transport::Udp => {
            let bind = if addr.is_ipv4() { "0.0.0.0:0" } else { "[::]:0" };
            Link::Udp(UdpSocket::bind(bind).map_err(|e| e.to_string())?, addr)
        }
        Transport::Tcp => {
            let s = TcpStream::connect_timeout(&addr, Duration::from_secs(1)).map_err(|e| format!("{addr}: {e}"))?;
            s.set_write_timeout(Some(Duration::from_secs(1))).map_err(|e| e.to_string())?;
            Link::Tcp(s)
        }
    })
}

/// Läuft, bis der Sender-Kanal geschlossen wird (Ziel entfernt oder geändert).
pub fn run(o: Output, rx: Receiver<Vec<Line>>, status: Arc<Mutex<Status>>, refresh: Duration) {
    let mut lines: Vec<Line> = Vec::new();
    let mut link: Option<Link> = None;
    loop {
        match rx.recv_timeout(refresh) {
            Ok(l) => lines = l,
            Err(RecvTimeoutError::Timeout) => {}
            Err(RecvTimeoutError::Disconnected) => return,
        }
        if lines.is_empty() {
            continue;
        }
        let result = (|| -> Result<u64, String> {
            if link.is_none() {
                link = Some(open(&o)?);
            }
            let mut n = 0;
            for p in packets(&o, &lines) {
                match link.as_mut().expect("gerade geöffnet") {
                    Link::Udp(s, addr) => s.send_to(&p, *addr).map(|_| ()).map_err(|e| e.to_string())?,
                    Link::Tcp(s) => s.write_all(&p).map_err(|e| e.to_string())?,
                }
                n += 1;
            }
            Ok(n)
        })();
        let mut st = status.lock().expect("lock poisoned");
        match result {
            Ok(n) => {
                st.sent += n;
                st.error.clear();
            }
            Err(e) => {
                st.error = e;
                link = None;
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::mpsc::channel;

    fn out(version: Version, port: u16, transport: Transport) -> Output {
        Output { host: "127.0.0.1".into(), port, version, transport, screen: 0, brightness: 3, lamps: Lamps::Lh }
    }

    #[test]
    fn udp_sends_one_packet_per_display_for_v31_and_refreshes() {
        let sink = UdpSocket::bind("127.0.0.1:0").unwrap();
        sink.set_read_timeout(Some(Duration::from_secs(2))).unwrap();
        let o = out(Version::V31, sink.local_addr().unwrap().port(), Transport::Udp);
        let (tx, rx) = channel();
        let st = Arc::new(Mutex::new(Status::default()));
        let st2 = st.clone();
        let t = std::thread::spawn(move || run(o, rx, st2, Duration::from_millis(50)));
        tx.send(vec![Line { index: 2, text: "A".into(), on: true }]).unwrap();
        let mut buf = [0u8; 64];
        for _ in 0..2 {
            let n = sink.recv(&mut buf).unwrap();
            assert_eq!((n, buf[0], buf[1]), (18, 0x82, 0x31));
        }
        drop(tx);
        t.join().unwrap();
        assert!(st.lock().unwrap().sent >= 2);
    }

    #[test]
    fn lamp_selection_applies() {
        let d = display_for(&Line { index: 0, text: String::new(), on: true }, &out(Version::V50, 1, Transport::Udp));
        assert_eq!((d.lh, d.txt, d.rh), (Colour::Red, Colour::Off, Colour::Off));
    }
}
