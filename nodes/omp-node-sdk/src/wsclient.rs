//! Schlanker WebSocket-Client (RFC 6455), `ws` und `wss`: Text-Nachrichten, Ping/Pong, Close. Gegenstück zu `wsserver.rs`
//! (gleicher Rahmen-Code), blockierend mit Lese-Takt, ein Thread je Verbindung. Erster Nutzer: Anbindung externer
//! Tonpulte (Kap. 143).

use std::io::{self, Read, Write};
use std::net::{TcpStream, ToSocketAddrs};
use std::sync::Arc;
use std::time::{Duration, Instant};

use tokio_rustls::rustls::{self, pki_types::CertificateDer, pki_types::ServerName, pki_types::pem::PemObject};

use crate::wsserver::{Parsed, accept_key, base64, encode_frame, parse_frame};

/// Größte angenommene Nachricht (ein vollständiger Gerätebaum passt hinein).
pub const MAX_MESSAGE: usize = 8 << 20;

#[derive(Clone, Debug)]
pub struct Options {
    pub connect_timeout: Duration,
    /// So lange wartet `poll` höchstens.
    pub tick: Duration,
    /// Nach so langer Sendepause geht ein Ping hinaus; bleibt danach dreimal so lange alles still, gilt die Verbindung als tot.
    pub keepalive: Duration,
    /// Zusätzliche Vertrauensanker (PEM) für `wss`, etwa die Haus-CA; die des Systems gelten immer.
    pub ca_pem: Option<Vec<u8>>,
}

impl Default for Options {
    fn default() -> Self {
        Options { connect_timeout: Duration::from_secs(5), tick: Duration::from_millis(100), keepalive: Duration::from_secs(20), ca_pem: None }
    }
}

#[derive(Debug, PartialEq)]
pub enum Event {
    Text(String),
    /// Ein Takt ohne vollständige Nachricht.
    Idle,
    /// Die Gegenstelle hat geschlossen (Close-Code; 1005 ohne Code).
    Closed(u16),
}

#[derive(Debug)]
pub enum ConnectError {
    Url,
    Io(io::Error),
    Tls(String),
    /// Antwort auf den Upgrade war nicht 101 (Statuszeile).
    Rejected(String),
}

impl std::fmt::Display for ConnectError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            ConnectError::Url => write!(f, "invalid WebSocket URL"),
            ConnectError::Io(e) => write!(f, "{e}"),
            ConnectError::Tls(e) => write!(f, "TLS: {e}"),
            ConnectError::Rejected(s) => write!(f, "upgrade rejected: {s}"),
        }
    }
}

impl std::error::Error for ConnectError {}

impl From<io::Error> for ConnectError {
    fn from(e: io::Error) -> Self {
        ConnectError::Io(e)
    }
}

trait Transport: Read + Write + Send {}
impl<T: Read + Write + Send> Transport for T {}

struct Url {
    tls: bool,
    host: String,
    port: u16,
    path: String,
}

fn parse_url(url: &str) -> Option<Url> {
    let (tls, rest) = match url.split_once("://")? {
        ("ws", r) => (false, r),
        ("wss", r) => (true, r),
        _ => return None,
    };
    let (authority, path) = match rest.find('/') {
        Some(i) => (&rest[..i], &rest[i..]),
        None => (rest, "/"),
    };
    let default = if tls { 443 } else { 80 };
    let (host, port) = if let Some(v6) = authority.strip_prefix('[') {
        let (host, tail) = v6.split_once(']')?;
        (host, if tail.is_empty() { default } else { tail.strip_prefix(':')?.parse().ok()? })
    } else {
        match authority.rsplit_once(':') {
            Some((h, p)) => (h, p.parse().ok()?),
            None => (authority, default),
        }
    };
    let clean = |s: &str| !s.bytes().any(|b| b <= 0x20 || b == 0x7F);
    (!host.is_empty() && !host.contains(['@', '/']) && clean(host) && clean(path))
        .then(|| Url { tls, host: host.to_string(), port, path: path.to_string() })
}

fn tls_config(ca_pem: Option<&[u8]>) -> Result<Arc<rustls::ClientConfig>, ConnectError> {
    let mut roots = rustls::RootCertStore::empty();
    roots.add_parsable_certificates(rustls_native_certs::load_native_certs().certs);
    if let Some(pem) = ca_pem {
        for cert in CertificateDer::pem_slice_iter(pem) {
            let cert = cert.map_err(|e| ConnectError::Tls(format!("CA file: {e}")))?;
            roots.add(cert).map_err(|e| ConnectError::Tls(format!("CA file: {e}")))?;
        }
    }
    let provider = Arc::new(rustls::crypto::ring::default_provider());
    let config = rustls::ClientConfig::builder_with_provider(provider)
        .with_safe_default_protocol_versions()
        .map_err(|e| ConnectError::Tls(e.to_string()))?
        .with_root_certificates(roots)
        .with_no_client_auth();
    Ok(Arc::new(config))
}

pub struct WsClient {
    stream: Box<dyn Transport>,
    buf: Vec<u8>,
    message: Vec<u8>,
    tick: Duration,
    keepalive: Duration,
    last_tx: Instant,
    last_rx: Instant,
}

pub fn connect(url: &str, options: &Options) -> Result<WsClient, ConnectError> {
    let url = parse_url(url).ok_or(ConnectError::Url)?;
    let addrs = (url.host.as_str(), url.port).to_socket_addrs()?;
    let mut last = io::Error::new(io::ErrorKind::NotFound, "host not found");
    let mut tcp = None;
    for addr in addrs {
        match TcpStream::connect_timeout(&addr, options.connect_timeout) {
            Ok(s) => {
                tcp = Some(s);
                break;
            }
            Err(e) => last = e,
        }
    }
    let Some(tcp) = tcp else { return Err(last.into()) };
    tcp.set_nodelay(true)?;
    tcp.set_read_timeout(Some(options.connect_timeout))?;
    tcp.set_write_timeout(Some(options.connect_timeout))?;
    let socket = tcp.try_clone()?;
    let mut stream: Box<dyn Transport> = if url.tls {
        let name = ServerName::try_from(url.host.clone()).map_err(|_| ConnectError::Url)?;
        let conn = rustls::ClientConnection::new(tls_config(options.ca_pem.as_deref())?, name).map_err(|e| ConnectError::Tls(e.to_string()))?;
        Box::new(rustls::StreamOwned::new(conn, tcp))
    } else {
        Box::new(tcp)
    };

    let mut nonce = [0u8; 16];
    getrandom::fill(&mut nonce).map_err(|e| ConnectError::Io(io::Error::other(e.to_string())))?;
    let key = base64(&nonce);
    let host = if url.host.contains(':') { format!("[{}]", url.host) } else { url.host.clone() };
    let request = format!(
        "GET {} HTTP/1.1\r\nHost: {host}:{}\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: {key}\r\nSec-WebSocket-Version: 13\r\n\r\n",
        url.path, url.port
    );
    let as_tls = |e: io::Error| if e.kind() == io::ErrorKind::InvalidData { ConnectError::Tls(e.to_string()) } else { ConnectError::Io(e) };
    stream.write_all(request.as_bytes()).map_err(as_tls)?;
    stream.flush().map_err(as_tls)?;

    let deadline = Instant::now() + options.connect_timeout;
    let mut buf = Vec::new();
    let mut tmp = [0u8; 4096];
    let end = loop {
        if let Some(i) = buf.windows(4).position(|w| w == b"\r\n\r\n") {
            break i + 4;
        }
        if buf.len() > 16 * 1024 || Instant::now() >= deadline {
            return Err(ConnectError::Rejected("no complete response".into()));
        }
        let n = stream.read(&mut tmp).map_err(as_tls)?;
        if n == 0 {
            return Err(ConnectError::Rejected("connection closed".into()));
        }
        buf.extend_from_slice(&tmp[..n]);
    };
    let head = String::from_utf8_lossy(&buf[..end]).to_string();
    let status = head.lines().next().unwrap_or_default();
    let accepted = head.lines().filter_map(|l| l.split_once(':')).any(|(k, v)| k.eq_ignore_ascii_case("sec-websocket-accept") && v.trim() == accept_key(&key));
    if status.split(' ').nth(1) != Some("101") || !accepted {
        return Err(ConnectError::Rejected(status.to_string()));
    }
    buf.drain(..end);
    socket.set_read_timeout(Some(options.tick))?;
    let now = Instant::now();
    Ok(WsClient { stream, buf, message: Vec::new(), tick: options.tick, keepalive: options.keepalive, last_tx: now, last_rx: now })
}

impl WsClient {
    fn send(&mut self, opcode: u8, payload: &[u8]) -> io::Result<()> {
        let mut mask = [0u8; 4];
        getrandom::fill(&mut mask).map_err(|e| io::Error::other(e.to_string()))?;
        self.stream.write_all(&encode_frame(opcode, payload, Some(mask)))?;
        self.stream.flush()?;
        self.last_tx = Instant::now();
        Ok(())
    }

    /// Ein Schreibfehler (auch Zeitgrenze) macht die Verbindung unbrauchbar.
    pub fn send_text(&mut self, text: &str) -> io::Result<()> {
        self.send(1, text.as_bytes())
    }

    pub fn ping(&mut self) -> io::Result<()> {
        self.send(9, b"")
    }

    pub fn close(&mut self) {
        let _ = self.send(8, &1000u16.to_be_bytes());
    }

    fn fail(&mut self, code: u16) -> io::Error {
        let _ = self.send(8, &code.to_be_bytes());
        io::Error::new(io::ErrorKind::InvalidData, format!("WebSocket protocol error {code}"))
    }

    /// Liefert die nächste Nachricht oder nach höchstens `tick` `Idle`; beantwortet Pings und hält die Verbindung wach.
    pub fn poll(&mut self) -> io::Result<Event> {
        let deadline = Instant::now() + self.tick;
        let mut tmp = [0u8; 16 * 1024];
        loop {
            match parse_frame(&self.buf, false, MAX_MESSAGE) {
                Parsed::Bad(code) => return Err(self.fail(code)),
                Parsed::Frame(f, used) => {
                    self.buf.drain(..used);
                    match f.opcode {
                        0 | 1 => {
                            if self.message.len() + f.payload.len() > MAX_MESSAGE {
                                return Err(self.fail(1009));
                            }
                            self.message.extend_from_slice(&f.payload);
                            if f.fin {
                                return match String::from_utf8(std::mem::take(&mut self.message)) {
                                    Ok(text) => Ok(Event::Text(text)),
                                    Err(_) => Err(self.fail(1007)),
                                };
                            }
                        }
                        8 => {
                            let _ = self.send(8, &f.payload);
                            return Ok(Event::Closed(f.payload.get(..2).map_or(1005, |c| u16::from_be_bytes([c[0], c[1]]))));
                        }
                        9 => self.send(10, &f.payload)?,
                        10 => {}
                        _ => return Err(self.fail(1002)),
                    }
                    continue;
                }
                Parsed::Incomplete => {}
            }
            if self.last_tx.elapsed() >= self.keepalive {
                self.ping()?;
            }
            if self.last_rx.elapsed() >= self.keepalive * 4 {
                return Err(io::Error::new(io::ErrorKind::TimedOut, "no data from peer"));
            }
            if Instant::now() >= deadline {
                return Ok(Event::Idle);
            }
            match self.stream.read(&mut tmp) {
                Ok(0) => return Err(io::Error::new(io::ErrorKind::UnexpectedEof, "connection lost")),
                Ok(n) => {
                    self.buf.extend_from_slice(&tmp[..n]);
                    self.last_rx = Instant::now();
                }
                Err(e) if matches!(e.kind(), io::ErrorKind::WouldBlock | io::ErrorKind::TimedOut | io::ErrorKind::Interrupted) => {}
                Err(e) => return Err(e),
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::wsserver;
    use std::net::TcpListener;

    fn fast() -> Options {
        Options { tick: Duration::from_millis(20), keepalive: Duration::from_millis(150), ..Options::default() }
    }

    fn next_text(c: &mut WsClient) -> String {
        for _ in 0..500 {
            if let Event::Text(t) = c.poll().unwrap() {
                return t;
            }
        }
        panic!("keine Nachricht");
    }

    fn echo_server() -> u16 {
        wsserver::spawn("127.0.0.1:0", |s| wsserver::serve_connection(s, &|_| true, |t| vec![t.to_string()], Vec::new)).unwrap()
    }

    #[test]
    fn urls() {
        let u = parse_url("wss://[fd00::1]:8443/api/ws").unwrap();
        assert!(u.tls && u.host == "fd00::1" && u.port == 8443 && u.path == "/api/ws");
        let u = parse_url("ws://desk").unwrap();
        assert!(!u.tls && u.port == 80 && u.path == "/");
        for bad in ["http://x", "ws://", "ws://a b/", "ws://u@h/", "ws://h:x/", "ws://h/\r\nX: y"] {
            assert!(parse_url(bad).is_none(), "{bad:?}");
        }
    }

    #[test]
    fn one_mebibyte_roundtrip_and_keepalive() {
        let port = echo_server();
        let mut c = connect(&format!("ws://127.0.0.1:{port}/api/ws"), &fast()).unwrap();
        let big = "x".repeat(1 << 20);
        c.send_text(&big).unwrap();
        assert_eq!(next_text(&mut c), big);
        // Länger still als das vierfache Keepalive: die Pings halten die Verbindung.
        let start = Instant::now();
        while start.elapsed() < Duration::from_millis(900) {
            assert_eq!(c.poll().unwrap(), Event::Idle);
        }
        c.send_text("noch da").unwrap();
        assert_eq!(next_text(&mut c), "noch da");
    }

    /// Server, der nach dem Upgrade genau die gegebenen Bytes schickt und auflegt.
    fn raw_server(bytes: Vec<u8>, wait_for_client: bool) -> u16 {
        let listener = TcpListener::bind("127.0.0.1:0").unwrap();
        let port = listener.local_addr().unwrap().port();
        std::thread::spawn(move || {
            let (mut s, _) = listener.accept().unwrap();
            let mut head = Vec::new();
            let mut b = [0u8; 1];
            while !head.ends_with(b"\r\n\r\n") && s.read(&mut b).unwrap() == 1 {
                head.push(b[0]);
            }
            let head = String::from_utf8(head).unwrap();
            let key = head.lines().find_map(|l| l.strip_prefix("Sec-WebSocket-Key: ")).unwrap();
            let mut out = format!("HTTP/1.1 101 Switching Protocols\r\nSec-WebSocket-Accept: {}\r\n\r\n", accept_key(key)).into_bytes();
            out.extend(bytes);
            s.write_all(&out).unwrap();
            if wait_for_client {
                let mut sink = [0u8; 256];
                let _ = s.read(&mut sink);
            }
        });
        port
    }

    #[test]
    fn fragments_with_ping_in_between_then_abrupt_end() {
        let mut bytes = Vec::new();
        let mut first = encode_frame(1, b"Hal", None);
        first[0] &= 0x7F; // nicht letzter Teil
        bytes.extend(first);
        bytes.extend(encode_frame(9, b"p", None));
        bytes.extend(encode_frame(0, b"lo", None));
        let port = raw_server(bytes, true);
        let mut c = connect(&format!("ws://127.0.0.1:{port}"), &fast()).unwrap();
        assert_eq!(next_text(&mut c), "Hallo");
        let error = (0..100).find_map(|_| c.poll().err()).expect("Abbruch muss als Fehler ankommen");
        assert!(matches!(error.kind(), io::ErrorKind::UnexpectedEof | io::ErrorKind::ConnectionReset | io::ErrorKind::BrokenPipe), "{error}");
    }

    #[test]
    fn close_masked_server_frame_oversize_and_rejection() {
        let port = raw_server(encode_frame(8, &1001u16.to_be_bytes(), None), true);
        let mut c = connect(&format!("ws://127.0.0.1:{port}"), &fast()).unwrap();
        assert_eq!(c.poll().unwrap(), Event::Closed(1001));

        for bad in [encode_frame(1, b"x", Some([1, 2, 3, 4])), {
            let mut huge = vec![0x81, 127];
            huge.extend_from_slice(&u64::MAX.to_be_bytes());
            huge
        }] {
            let port = raw_server(bad, true);
            let mut c = connect(&format!("ws://127.0.0.1:{port}"), &fast()).unwrap();
            let error = (0..100).find_map(|_| c.poll().err()).expect("Protokollfehler");
            assert_eq!(error.kind(), io::ErrorKind::InvalidData, "{error}");
        }

        let port = wsserver::spawn("127.0.0.1:0", |s| wsserver::serve_connection(s, &|_| false, |_| vec![], Vec::new)).unwrap();
        assert!(matches!(connect(&format!("ws://127.0.0.1:{port}"), &fast()), Err(ConnectError::Rejected(s)) if s.contains("401")));
    }

    #[test]
    fn silent_peer_times_out() {
        let port = raw_server(Vec::new(), true);
        let mut c = connect(&format!("ws://127.0.0.1:{port}"), &Options { tick: Duration::from_millis(20), keepalive: Duration::from_millis(60), ..Options::default() }).unwrap();
        let error = (0..100).find_map(|_| c.poll().err()).expect("Zeitgrenze");
        assert!(matches!(error.kind(), io::ErrorKind::TimedOut | io::ErrorKind::UnexpectedEof | io::ErrorKind::ConnectionReset | io::ErrorKind::BrokenPipe), "{error}");
    }

    #[test]
    fn wss_with_house_ca_and_untrusted_certificate() {
        let dir = std::env::temp_dir().join(format!("omp-wsclient-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let (crt, key) = (dir.join("c.pem"), dir.join("k.pem"));
        let made = std::process::Command::new("openssl")
            .args(["req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1", "-subj", "/CN=127.0.0.1", "-addext", "subjectAltName=IP:127.0.0.1", "-addext", "basicConstraints=critical,CA:FALSE", "-keyout"])
            .arg(&key)
            .arg("-out")
            .arg(&crt)
            .output()
            .is_ok_and(|o| o.status.success());
        if !made {
            eprintln!("openssl nicht verfügbar — Test übersprungen");
            return;
        }
        let (cert, key) = (std::fs::read(crt).unwrap(), std::fs::read(key).unwrap());
        let (port, _h) = crate::tlsproxy::spawn("127.0.0.1:0", echo_server(), &cert, &key).unwrap();
        let url = format!("wss://127.0.0.1:{port}");
        assert!(matches!(connect(&url, &fast()), Err(ConnectError::Tls(_))), "selbst signiert ohne CA-Datei muss scheitern");
        let mut c = connect(&url, &Options { ca_pem: Some(cert), ..fast() }).unwrap();
        c.send_text("über TLS").unwrap();
        assert_eq!(next_text(&mut c), "über TLS");
        let _ = std::fs::remove_dir_all(&dir);
    }
}
