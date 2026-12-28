//! Minimaler WebSocket-Server (RFC 6455) für IS-12 (`ncp.rs`): Handshake, Text-Nachrichten, Ping/Pong, Close.
//!
//! Warum eigener Code statt Crate (Minimal-Dependency-Regel, `UMSETZUNG.md` §0 Regel 5): gebraucht wird nur die Serverseite
//! mit JSON-Text-Nachrichten, rund 200 Zeilen. Eine WebSocket-Bibliothek brächte einen zweiten Async-/Framing-Stack neben
//! `tiny_http`. Für den SHA-1 des Handshakes dient `ring` — bereits im Baum über rustls, kein neuer Code von außen.
//!
//! Betrieb: ein Thread je Verbindung. Der Lese-Timeout (`TICK`) taktet zugleich die Abfrage auf Änderungen, die als
//! Benachrichtigungen hinausgehen (IS-12 „Notification“) — Lesen, Schreiben und Takt laufen so in einem Thread, ohne
//! geteilte Zustände.

use std::io::{Read, Write};
use std::net::{TcpListener, TcpStream};
use std::time::Duration;

const GUID: &str = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11";
/// Größte angenommene Nachricht (IS-12-Befehle sind klein).
const MAX_MESSAGE: usize = 1 << 20;
/// Abstand der Änderungsabfrage.
pub const TICK: Duration = Duration::from_millis(200);
/// Höchstzahl gleichzeitiger Verbindungen (Schutz gegen Thread-Flut).
const MAX_CONNECTIONS: usize = 32;

static CONNECTIONS: std::sync::atomic::AtomicUsize = std::sync::atomic::AtomicUsize::new(0);

pub(crate) fn base64(data: &[u8]) -> String {
    const T: &[u8; 64] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    let mut out = String::new();
    for chunk in data.chunks(3) {
        let n = (u32::from(chunk[0]) << 16) | (u32::from(*chunk.get(1).unwrap_or(&0)) << 8) | u32::from(*chunk.get(2).unwrap_or(&0));
        out.push(T[(n >> 18) as usize & 63] as char);
        out.push(T[(n >> 12) as usize & 63] as char);
        out.push(if chunk.len() > 1 { T[(n >> 6) as usize & 63] as char } else { '=' });
        out.push(if chunk.len() > 2 { T[n as usize & 63] as char } else { '=' });
    }
    out
}

/// `Sec-WebSocket-Accept` zu einem `Sec-WebSocket-Key` (RFC 6455 §4.2.2).
pub fn accept_key(key: &str) -> String {
    let digest = ring::digest::digest(&ring::digest::SHA1_FOR_LEGACY_USE_ONLY, format!("{key}{GUID}").as_bytes());
    base64(digest.as_ref())
}

/// Angaben aus dem Upgrade-Request.
pub struct Request {
    pub path: String,
    /// Header-Namen klein geschrieben.
    pub headers: Vec<(String, String)>,
}

fn read_request(stream: &mut TcpStream) -> Option<Request> {
    stream.set_read_timeout(Some(Duration::from_secs(5))).ok()?;
    let mut buf = Vec::new();
    let mut tmp = [0u8; 1024];
    while !buf.windows(4).any(|w| w == b"\r\n\r\n") {
        if buf.len() > 16 * 1024 {
            return None;
        }
        let n = stream.read(&mut tmp).ok()?;
        if n == 0 {
            return None;
        }
        buf.extend_from_slice(&tmp[..n]);
    }
    let text = String::from_utf8_lossy(&buf).to_string();
    let mut lines = text.split("\r\n");
    let mut first = lines.next()?.split(' ');
    if first.next()? != "GET" {
        return None;
    }
    let path = first.next()?.to_string();
    let headers = lines
        .take_while(|l| !l.is_empty())
        .filter_map(|l| l.split_once(':').map(|(k, v)| (k.trim().to_ascii_lowercase(), v.trim().to_string())))
        .collect();
    Some(Request { path, headers })
}

fn http_error(stream: &mut TcpStream, status: &str) {
    let _ = stream.write_all(format!("HTTP/1.1 {status}\r\nContent-Length: 0\r\nConnection: close\r\n\r\n").as_bytes());
}

/// Ein letzter (FIN-)Rahmen; Client-Rahmen tragen eine Maske (RFC 6455 §5.3).
pub(crate) fn encode_frame(opcode: u8, payload: &[u8], mask: Option<[u8; 4]>) -> Vec<u8> {
    let mut out = vec![0x80 | opcode];
    let bit = if mask.is_some() { 0x80 } else { 0 };
    match payload.len() {
        n if n < 126 => out.push(bit | n as u8),
        n if n <= 0xFFFF => {
            out.push(bit | 126);
            out.extend_from_slice(&(n as u16).to_be_bytes());
        }
        n => {
            out.push(bit | 127);
            out.extend_from_slice(&(n as u64).to_be_bytes());
        }
    }
    match mask {
        Some(mask) => {
            out.extend_from_slice(&mask);
            out.extend(payload.iter().enumerate().map(|(i, b)| b ^ mask[i % 4]));
        }
        None => out.extend_from_slice(payload),
    }
    out
}

fn frame(opcode: u8, payload: &[u8]) -> Vec<u8> {
    encode_frame(opcode, payload, None)
}

/// Ein vollständig gelesener Rahmen.
#[derive(Debug, PartialEq)]
pub(crate) struct Frame {
    pub(crate) fin: bool,
    pub(crate) opcode: u8,
    pub(crate) payload: Vec<u8>,
}

pub(crate) enum Parsed {
    Frame(Frame, usize),
    Incomplete,
    /// Protokollfehler (Close-Code).
    Bad(u16),
}

/// Liest den ersten Rahmen aus `buf`. Rahmen vom Client müssen maskiert sein, Rahmen vom Server dürfen es nicht
/// (RFC 6455 §5.1).
pub(crate) fn parse_frame(buf: &[u8], masked: bool, max: usize) -> Parsed {
    if buf.len() < 2 {
        return Parsed::Incomplete;
    }
    let fin = buf[0] & 0x80 != 0;
    if buf[0] & 0x70 != 0 {
        return Parsed::Bad(1002);
    }
    let opcode = buf[0] & 0x0F;
    if (buf[1] & 0x80 != 0) != masked {
        return Parsed::Bad(1002);
    }
    let mut len = u64::from(buf[1] & 0x7F);
    let mut pos = 2;
    if len == 126 {
        if buf.len() < 4 {
            return Parsed::Incomplete;
        }
        len = u64::from(u16::from_be_bytes([buf[2], buf[3]]));
        pos = 4;
    } else if len == 127 {
        if buf.len() < 10 {
            return Parsed::Incomplete;
        }
        len = u64::from_be_bytes(buf[2..10].try_into().expect("8 Bytes"));
        pos = 10;
    }
    if len > max as u64 {
        return Parsed::Bad(1009);
    }
    let start = pos + if masked { 4 } else { 0 };
    if buf.len() < start + len as usize {
        return Parsed::Incomplete;
    }
    let mask = if masked { [buf[pos], buf[pos + 1], buf[pos + 2], buf[pos + 3]] } else { [0; 4] };
    let payload: Vec<u8> = buf[start..start + len as usize].iter().enumerate().map(|(i, b)| b ^ mask[i % 4]).collect();
    Parsed::Frame(Frame { fin, opcode, payload }, start + len as usize)
}

/// Führt eine Verbindung: Handshake, dann Schleife. `auth` prüft den Upgrade-Request (false → 401).
/// `on_text` bekommt jede Text-Nachricht und liefert die Antworten; `on_tick` alle `TICK` (und nach jeder Nachricht)
/// die fälligen Benachrichtigungen.
pub fn serve_connection(
    mut stream: TcpStream,
    auth: &dyn Fn(&Request) -> bool,
    mut on_text: impl FnMut(&str) -> Vec<String>,
    mut on_tick: impl FnMut() -> Vec<String>,
) {
    let Some(req) = read_request(&mut stream) else {
        http_error(&mut stream, "400 Bad Request");
        return;
    };
    let header = |n: &str| req.headers.iter().find(|(k, _)| k == n).map(|(_, v)| v.as_str());
    let upgrade_ok = header("upgrade").is_some_and(|v| v.eq_ignore_ascii_case("websocket"))
        && header("connection").is_some_and(|v| v.to_ascii_lowercase().contains("upgrade"));
    let Some(key) = header("sec-websocket-key").filter(|_| upgrade_ok) else {
        http_error(&mut stream, "400 Bad Request");
        return;
    };
    if header("sec-websocket-version") != Some("13") {
        let _ = stream.write_all(b"HTTP/1.1 426 Upgrade Required\r\nSec-WebSocket-Version: 13\r\nContent-Length: 0\r\nConnection: close\r\n\r\n");
        return;
    }
    if !auth(&req) {
        http_error(&mut stream, "401 Unauthorized");
        return;
    }
    let reply = format!("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: {}\r\n\r\n", accept_key(key));
    if stream.write_all(reply.as_bytes()).is_err() {
        return;
    }
    let _ = stream.set_read_timeout(Some(TICK));
    let _ = stream.set_nodelay(true);

    let send = |stream: &mut TcpStream, msgs: Vec<String>| -> bool { msgs.iter().all(|m| stream.write_all(&frame(1, m.as_bytes())).is_ok()) };
    let mut buf: Vec<u8> = Vec::new();
    let mut message: Vec<u8> = Vec::new();
    let mut tmp = [0u8; 4096];
    loop {
        match stream.read(&mut tmp) {
            Ok(0) => return,
            Ok(n) => buf.extend_from_slice(&tmp[..n]),
            Err(e) if matches!(e.kind(), std::io::ErrorKind::WouldBlock | std::io::ErrorKind::TimedOut) => {}
            Err(_) => return,
        }
        loop {
            match parse_frame(&buf, true, MAX_MESSAGE) {
                Parsed::Incomplete => break,
                Parsed::Bad(code) => {
                    let _ = stream.write_all(&frame(8, &code.to_be_bytes()));
                    return;
                }
                Parsed::Frame(f, used) => {
                    buf.drain(..used);
                    match f.opcode {
                        // Fortsetzung / Text: Nachricht sammeln.
                        0 | 1 => {
                            message.extend_from_slice(&f.payload);
                            if message.len() > MAX_MESSAGE {
                                let _ = stream.write_all(&frame(8, &1009u16.to_be_bytes()));
                                return;
                            }
                            if f.fin {
                                let Ok(text) = String::from_utf8(std::mem::take(&mut message)) else {
                                    let _ = stream.write_all(&frame(8, &1007u16.to_be_bytes()));
                                    return;
                                };
                                if !send(&mut stream, on_text(&text)) {
                                    return;
                                }
                            }
                        }
                        // Binär wird nicht gesprochen (IS-12: JSON-Text).
                        2 => {
                            let _ = stream.write_all(&frame(8, &1003u16.to_be_bytes()));
                            return;
                        }
                        8 => {
                            let _ = stream.write_all(&frame(8, &f.payload));
                            return;
                        }
                        9 => {
                            if stream.write_all(&frame(10, &f.payload)).is_err() {
                                return;
                            }
                        }
                        10 => {}
                        _ => {
                            let _ = stream.write_all(&frame(8, &1002u16.to_be_bytes()));
                            return;
                        }
                    }
                }
            }
        }
        if !send(&mut stream, on_tick()) {
            return;
        }
    }
}

/// Bindet `addr` und nimmt Verbindungen an; `handle` läuft je Verbindung in einem eigenen Thread.
/// Liefert den gebundenen Port.
pub fn spawn(addr: &str, handle: impl Fn(TcpStream) + Send + Sync + 'static) -> std::io::Result<u16> {
    let listener = TcpListener::bind(addr)?;
    let port = listener.local_addr()?.port();
    let handle = std::sync::Arc::new(handle);
    std::thread::Builder::new().name("omp-ws-accept".into()).spawn(move || {
        for stream in listener.incoming().flatten() {
            use std::sync::atomic::Ordering::SeqCst;
            if CONNECTIONS.fetch_add(1, SeqCst) >= MAX_CONNECTIONS {
                CONNECTIONS.fetch_sub(1, SeqCst);
                continue;
            }
            let handle = handle.clone();
            let spawned = std::thread::Builder::new().name("omp-ws-conn".into()).spawn(move || {
                struct Slot;
                impl Drop for Slot {
                    fn drop(&mut self) {
                        CONNECTIONS.fetch_sub(1, std::sync::atomic::Ordering::SeqCst);
                    }
                }
                let _slot = Slot;
                handle(stream);
            });
            if spawned.is_err() {
                CONNECTIONS.fetch_sub(1, SeqCst);
            }
        }
    })?;
    Ok(port)
}

#[cfg(test)]
pub(crate) mod testclient {
    use super::*;

    /// Maskierter Client-Rahmen (nur für Tests).
    pub fn client_frame(opcode: u8, payload: &[u8]) -> Vec<u8> {
        let mask = [1u8, 2, 3, 4];
        let mut out = vec![0x80 | opcode];
        match payload.len() {
            n if n < 126 => out.push(0x80 | n as u8),
            n => {
                out.push(0x80 | 126);
                out.extend_from_slice(&(n as u16).to_be_bytes());
            }
        }
        out.extend_from_slice(&mask);
        out.extend(payload.iter().enumerate().map(|(i, b)| b ^ mask[i % 4]));
        out
    }

    /// Verbindet, führt den Handshake aus und liefert den Strom (nur für Tests).
    pub fn connect(port: u16, extra_header: &str) -> (TcpStream, String) {
        let mut s = TcpStream::connect(("127.0.0.1", port)).unwrap();
        s.set_read_timeout(Some(Duration::from_secs(3))).unwrap();
        s.write_all(format!("GET /x-nmos/ncp/v1.0 HTTP/1.1\r\nHost: x\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n{extra_header}\r\n").as_bytes()).unwrap();
        let mut head = Vec::new();
        let mut b = [0u8; 1];
        while !head.ends_with(b"\r\n\r\n") {
            if s.read(&mut b).unwrap() == 0 {
                break;
            }
            head.push(b[0]);
        }
        (s, String::from_utf8_lossy(&head).to_string())
    }

    /// Liest eine Text-Nachricht vom Server (unmaskiert, ohne Fragmentierung).
    pub fn read_text(s: &mut TcpStream) -> Option<String> {
        let mut h = [0u8; 2];
        s.read_exact(&mut h).ok()?;
        let mut len = (h[1] & 0x7F) as usize;
        if len == 126 {
            let mut l = [0u8; 2];
            s.read_exact(&mut l).ok()?;
            len = u16::from_be_bytes(l) as usize;
        }
        let mut p = vec![0u8; len];
        s.read_exact(&mut p).ok()?;
        Some(String::from_utf8_lossy(&p).to_string())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn accept_key_matches_rfc_6455_example() {
        assert_eq!(accept_key("dGhlIHNhbXBsZSBub25jZQ=="), "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=");
    }

    #[test]
    fn base64_padding() {
        assert_eq!(base64(b"f"), "Zg==");
        assert_eq!(base64(b"fo"), "Zm8=");
        assert_eq!(base64(b"foo"), "Zm9v");
    }

    #[test]
    fn parses_masked_frame_and_rejects_unmasked() {
        let f = testclient::client_frame(1, b"hallo");
        match parse_frame(&f, true, MAX_MESSAGE) {
            Parsed::Frame(fr, used) => {
                assert_eq!(used, f.len());
                assert_eq!(fr, Frame { fin: true, opcode: 1, payload: b"hallo".to_vec() });
            }
            _ => panic!("Rahmen erwartet"),
        }
        assert!(matches!(parse_frame(&f[..3], true, MAX_MESSAGE), Parsed::Incomplete));
        assert!(matches!(parse_frame(&frame(1, b"x"), true, MAX_MESSAGE), Parsed::Bad(1002)));
    }

    #[test]
    fn echo_roundtrip_ping_and_close() {
        let port = spawn("127.0.0.1:0", |s| serve_connection(s, &|_| true, |t| vec![format!("echo:{t}")], Vec::new)).unwrap();
        let (mut s, head) = testclient::connect(port, "");
        assert!(head.starts_with("HTTP/1.1 101"), "{head}");
        assert!(head.contains("s3pPLMBiTxaQ9kYGzzhZRbK+xOo="));
        s.write_all(&testclient::client_frame(1, b"abc")).unwrap();
        assert_eq!(testclient::read_text(&mut s).as_deref(), Some("echo:abc"));
        // Ping → Pong (Opcode 10)
        s.write_all(&testclient::client_frame(9, b"p")).unwrap();
        let mut h = [0u8; 3];
        s.read_exact(&mut h).unwrap();
        assert_eq!(h, [0x8A, 1, b'p']);
        s.write_all(&testclient::client_frame(8, &1000u16.to_be_bytes())).unwrap();
        let mut h = [0u8; 4];
        s.read_exact(&mut h).unwrap();
        assert_eq!(h[0], 0x88);
    }

    #[test]
    fn auth_failure_is_401_and_plain_http_is_400() {
        let port = spawn("127.0.0.1:0", |s| serve_connection(s, &|r| r.headers.iter().any(|(k, v)| k == "x-t" && v == "ok"), |_| vec![], Vec::new)).unwrap();
        let (_s, head) = testclient::connect(port, "");
        assert!(head.starts_with("HTTP/1.1 401"), "{head}");
        let (_s, head) = testclient::connect(port, "X-T: ok\r\n");
        assert!(head.starts_with("HTTP/1.1 101"), "{head}");
        let mut s = TcpStream::connect(("127.0.0.1", port)).unwrap();
        s.write_all(b"GET / HTTP/1.1\r\nHost: x\r\n\r\n").unwrap();
        let mut out = String::new();
        s.read_to_string(&mut out).unwrap();
        assert!(out.starts_with("HTTP/1.1 400"), "{out}");
    }
}
