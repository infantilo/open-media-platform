//! TURN-Zugangsdaten für Browser-Sitzungen (Kap. 136, K6).
//!
//! Der TURN-Server (z. B. coturn mit `use-auth-secret`) und der Node teilen ein Geheimnis; je Sitzung entsteht daraus ein
//! befristeter Benutzer: `username = <Ablauf Unix-Sekunden>:<Name>`, `credential = base64(HMAC-SHA1(Geheimnis, username))`
//! (draft-uberti-behave-turn-rest-00, kein RFC). In die Seite wird nie ein festes Passwort geschrieben.
//!
//! - `OMP_TURN_URLS`: Komma-Liste, z. B. `turns:turn.example.org:443?transport=tcp`
//! - `OMP_TURN_SECRET`: das gemeinsame Geheimnis
//! - `OMP_TURN_TTL_SECS`: Gültigkeit, Standard 28800 (8 h)

use std::time::{SystemTime, UNIX_EPOCH};

use base64::Engine as _;
use ring::hmac;
use serde_json::{Value, json};

fn env(key: &str) -> Option<String> {
    std::env::var(key).ok().filter(|v| !v.trim().is_empty())
}

fn urls() -> Vec<String> {
    env("OMP_TURN_URLS")
        .map(|v| v.split(',').map(str::trim).filter(|u| u.starts_with("turn:") || u.starts_with("turns:")).map(str::to_string).collect())
        .unwrap_or_default()
}

fn credential(secret: &str, username: &str) -> String {
    let key = hmac::Key::new(hmac::HMAC_SHA1_FOR_LEGACY_USE_ONLY, secret.as_bytes());
    base64::engine::general_purpose::STANDARD.encode(hmac::sign(&key, username.as_bytes()).as_ref())
}

fn session(label: &str) -> Option<(Vec<String>, String, String)> {
    let (urls, secret) = (urls(), env("OMP_TURN_SECRET")?);
    if urls.is_empty() {
        return None;
    }
    let ttl = env("OMP_TURN_TTL_SECS").and_then(|v| v.parse::<u64>().ok()).unwrap_or(28_800);
    let now = SystemTime::now().duration_since(UNIX_EPOCH).map(|d| d.as_secs()).unwrap_or(0);
    let username = format!("{}:{label}", now + ttl);
    let pass = credential(&secret, &username);
    Some((urls, username, pass))
}

/// `{"iceServers": […]}` für `new RTCPeerConnection`; leere Liste ohne TURN-Einrichtung.
pub fn ice_servers(label: &str) -> Value {
    match session(label) {
        Some((urls, username, credential)) => json!({"iceServers": [{"urls": urls, "username": username, "credential": credential}]}),
        None => json!({"iceServers": []}),
    }
}

/// Dasselbe in der Schreibweise von `webrtcbin` (`add-turn-server`): `turn(s)://benutzer:passwort@host:port`.
/// Nötig nur, wenn der Node selbst hinter einem NAT ohne Portweiterleitung steht.
pub fn gst_turn_servers(label: &str) -> Vec<String> {
    let Some((urls, username, credential)) = session(label) else { return Vec::new() };
    let enc = |s: &str| s.replace('%', "%25").replace(':', "%3A").replace('@', "%40").replace('/', "%2F").replace('+', "%2B").replace('=', "%3D");
    urls.iter()
        .filter_map(|u| {
            let (scheme, rest) = u.split_once(':')?;
            Some(format!("{scheme}://{}:{}@{}", enc(&username), enc(&credential), rest.trim_start_matches("//")))
        })
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn zugangsdaten_folgen_hmac_sha1() {
        // RFC 2202, Testfall 2 (Schlüssel „Jefe“).
        assert_eq!(credential("Jefe", "what do ya want for nothing?"), "7/zfauXrL6LSdBbV8YTfnCWafHk=");
    }
}
