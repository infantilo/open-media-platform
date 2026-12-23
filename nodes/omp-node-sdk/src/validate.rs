//! Gemeinsame Eingabeprüfungen für schreibbare Parameter (UMSETZUNG Kap. 126). Fehlertexte sind für die Anzeige am
//! Eingabefeld bestimmt: sie nennen, was erwartet wird, und wiederholen keine möglichen Zugangsdaten.

use std::net::{Ipv4Addr, Ipv6Addr};

/// Hostname (RFC 1123), IPv4 oder geklammerte IPv6-Adresse (`[::1]`). Leer ist **nicht** erlaubt.
pub fn host(h: &str) -> Result<(), String> {
    if h.is_empty() {
        return Err("Servername fehlt".into());
    }
    if let Some(v6) = h.strip_prefix('[').and_then(|r| r.strip_suffix(']')) {
        return v6.parse::<Ipv6Addr>().map(|_| ()).map_err(|_| format!("ungültige IPv6-Adresse „{v6}“"));
    }
    if h.len() > 253 {
        return Err("Servername zu lang".into());
    }
    // Nur Ziffern und Punkte: muss dann eine vollständige IPv4-Adresse sein (sonst ginge „194.1.2“ als Name durch).
    if h.chars().all(|c| c.is_ascii_digit() || c == '.') {
        return h.parse::<Ipv4Addr>().map(|_| ()).map_err(|_| format!("ungültige IPv4-Adresse „{h}“"));
    }
    let label_ok = |l: &str| {
        !l.is_empty() && l.len() <= 63 && !l.starts_with('-') && !l.ends_with('-') && l.chars().all(|c| c.is_ascii_alphanumeric() || c == '-' || c == '_')
    };
    if h.strip_suffix('.').unwrap_or(h).split('.').all(label_ok) { Ok(()) } else { Err(format!("ungültiger Servername „{h}“")) }
}

/// Portnummer 1…65535.
pub fn port(p: &str) -> Result<u16, String> {
    match p.parse::<u16>() {
        Ok(n) if n > 0 && p.chars().all(|c| c.is_ascii_digit()) => Ok(n),
        _ => Err(format!("ungültiger Port „{p}“ (1…65535)")),
    }
}

/// `host:port`. Mit `allow_empty_host` ist auch `:port` erlaubt (Listener).
pub fn host_port(s: &str, allow_empty_host: bool) -> Result<(String, u16), String> {
    let (h, p) = s.rsplit_once(':').ok_or("Port fehlt (Form: server:port)")?;
    if !(h.is_empty() && allow_empty_host) {
        host(h)?;
    }
    Ok((h.to_string(), port(p)?))
}

/// Adresse `schema://[zugang@]host[:port][/pfad]` mit einem der genannten Schemata, ohne Leer- und Steuerzeichen.
pub fn url(u: &str, schemes: &[&str]) -> Result<(), String> {
    let expected = || format!("Adresse muss mit {} beginnen", schemes.iter().map(|s| format!("{s}://")).collect::<Vec<_>>().join(" oder "));
    if u.chars().any(|c| c.is_whitespace() || c.is_control()) {
        return Err("Adresse enthält Leer- oder Steuerzeichen".into());
    }
    let (scheme, rest) = u.split_once("://").ok_or_else(expected)?;
    if !schemes.iter().any(|s| s.eq_ignore_ascii_case(scheme)) {
        return Err(expected());
    }
    let authority = rest.split(['/', '?', '#']).next().unwrap_or("");
    let hostport = authority.rsplit_once('@').map_or(authority, |(_, h)| h);
    if hostport.starts_with('[') {
        let end = hostport.find(']').ok_or("IPv6-Adresse ohne „]“")?;
        host(&hostport[..=end])?;
        return match &hostport[end + 1..] {
            "" => Ok(()),
            p => p.strip_prefix(':').ok_or_else(|| "nach „]“ nur „:port“ erlaubt".to_string()).and_then(|p| port(p).map(|_| ())),
        };
    }
    match hostport.split_once(':') {
        Some((h, p)) => host(h).and_then(|_| port(p).map(|_| ())),
        None => host(hostport),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn hosts() {
        for ok in ["localhost", "srv-1.example.org", "194.1.2.3", "[::1]", "my_host"] {
            assert!(host(ok).is_ok(), "{ok}");
        }
        for bad in ["", ":194.1.2.3", "194.1.2", "194.1.2.300", "a b", "-x", "x..y", "::1", "[zz]"] {
            assert!(host(bad).is_err(), "{bad}");
        }
    }

    #[test]
    fn ports_and_urls() {
        assert!(host_port(":9000", true).is_ok());
        assert!(host_port(":9000", false).is_err());
        assert!(host_port(":194.1.2.3:10340", true).is_err());
        assert!(host_port("h:0", false).is_err());
        assert!(url("https://h:8443/a/b.m3u8?x=1", &["http", "https"]).is_ok());
        assert!(url("rtmp://[::1]:1935/live", &["rtmp"]).is_ok());
        for bad in ["http//h", "http://", "http://:80/x", "http://h:abc", "ftp://h", "http://h /x"] {
            assert!(url(bad, &["http", "https"]).is_err(), "{bad}");
        }
    }
}
