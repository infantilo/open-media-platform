//! Resource Server nach AMWA IS-10 v1.0 (BCP-003-02): prüft Bearer-Tokens (JWT, RS512) für die NMOS-APIs des Nodes
//! (`/x-nmos/…` und IS-12). Eingeschaltet, sobald `OMP_AUTH_ISSUERS` gesetzt ist.
//!
//! * `OMP_AUTH_ISSUERS`: vertrauenswürdige Autorisierungsserver (Issuer-URLs, Komma-getrennt). Nur von ihnen werden Schlüssel
//!   geholt — nie von einer Adresse, die bloß in einem Token steht.
//! * `OMP_AUTH_AUDIENCE`: Namen, unter denen der Node angesprochen wird (Komma-getrennt); Voreinstellung `OMP_HOST` und der
//!   Rechnername. Ein `aud` mit `*.domäne` oder `*` passt nach RFC 4592.
//! * `OMP_AUTH_CA_FILE`: PEM mit dem Vertrauensanker für die Server (z. B. interne CA).
//!
//! Das Node-Token (`crate::nodeauth`) bleibt daneben gültig: so rufen Orchestrator und Nodes einander auf.

use std::sync::{Mutex, OnceLock};
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use serde_json::Value;

/// Uhren dürfen so weit auseinanderliegen (`iat`/`nbf` in der Zukunft).
const LEEWAY: u64 = 30;
/// IS-10: Schlüssel mindestens stündlich holen (plus 0–60 s Zufall).
const REFRESH: Duration = Duration::from_secs(3600);
/// Höchstens so oft wird wegen eines unbekannten Schlüssels nachgeholt.
const MIN_REFETCH: Duration = Duration::from_secs(10);
const MAX_TOKEN: usize = 8192;

#[derive(Clone, Debug, PartialEq)]
pub struct PublicKey {
    kid: Option<String>,
    n: Vec<u8>,
    e: Vec<u8>,
}

#[derive(Default)]
struct IssuerKeys {
    keys: Vec<PublicKey>,
    attempted: Option<Instant>,
    fetching: bool,
}

pub struct Verifier {
    issuers: Vec<String>,
    audience: Vec<String>,
    ca_pem: Option<Vec<u8>>,
    keys: Mutex<Vec<IssuerKeys>>,
}

#[derive(Debug, PartialEq)]
pub enum AuthError {
    /// 401 ohne Fehlercode.
    Missing,
    /// 401 `invalid_token`.
    Invalid,
    /// 403 `insufficient_scope`.
    Forbidden,
    /// 503: der Schlüssel wird gerade geholt.
    Unavailable,
}

impl AuthError {
    pub fn status(&self) -> u16 {
        match self {
            AuthError::Missing | AuthError::Invalid => 401,
            AuthError::Forbidden => 403,
            AuthError::Unavailable => 503,
        }
    }

    /// Antwort-Header (`WWW-Authenticate` bzw. `Retry-After`).
    pub fn header(&self) -> (&'static str, &'static str) {
        match self {
            AuthError::Missing => ("WWW-Authenticate", "Bearer realm=\"nmos\""),
            AuthError::Invalid => ("WWW-Authenticate", "Bearer realm=\"nmos\",error=invalid_token"),
            AuthError::Forbidden => ("WWW-Authenticate", "Bearer realm=\"nmos\",error=insufficient_scope"),
            AuthError::Unavailable => ("Retry-After", "2"),
        }
    }
}

/// Geprüfte Claims eines Tokens.
#[derive(Debug, Clone)]
pub struct Claims(Value);

impl Claims {
    pub fn expires(&self) -> u64 {
        self.0.get("exp").and_then(Value::as_f64).map_or(0, |v| v as u64)
    }

    fn scope_has(&self, api: &str) -> bool {
        self.0.get("scope").and_then(Value::as_str).is_some_and(|s| s.split_whitespace().any(|w| w == api))
    }

    fn claim(&self, api: &str) -> Option<&Value> {
        self.0.get(format!("x-nmos-{api}"))
    }

    fn permits(&self, api: &str, access: &str, path: &str) -> bool {
        self.claim(api)
            .and_then(|c| c.get(access))
            .and_then(Value::as_array)
            .is_some_and(|list| list.iter().filter_map(Value::as_str).any(|p| wildcard(p, path)))
    }

    /// Für IS-12: Verbindungsaufbau braucht ein Leserecht auf `ncp`, Ändern ein Schreibrecht.
    pub fn ncp(&self) -> Option<bool> {
        let has = |a: &str| self.claim("ncp").and_then(|c| c.get(a)).and_then(Value::as_array).is_some_and(|l| !l.is_empty());
        has("read").then(|| has("write"))
    }

    /// Darf diese Anfrage (IS-10, Verhalten der Resource Server)? `path` ohne Query.
    pub fn allows(&self, method: &str, path: &str) -> bool {
        let Some(rest) = path.strip_prefix("/x-nmos/") else { return false };
        let read = matches!(method, "GET" | "HEAD");
        let mut parts = rest.splitn(3, '/');
        let api = parts.next().unwrap_or("");
        let _version = parts.next();
        match parts.next() {
            // Basis-Ressourcen einer API: Claim oder Scope genügt, nur lesend.
            None | Some("") => read && (self.claim(api).is_some() || self.scope_has(api)),
            Some(sub) => self.permits(api, if read { "read" } else { "write" }, sub),
        }
    }
}

/// `*` steht für beliebig viele Zeichen, auch `/`.
fn wildcard(pattern: &str, text: &str) -> bool {
    let (p, t) = (pattern.as_bytes(), text.as_bytes());
    let (mut i, mut j) = (0, 0);
    let mut star: Option<(usize, usize)> = None;
    while j < t.len() {
        if i < p.len() && p[i] == b'*' {
            star = Some((i, j));
            i += 1;
        } else if i < p.len() && p[i] == t[j] {
            i += 1;
            j += 1;
        } else if let Some((si, sj)) = star {
            i = si + 1;
            j = sj + 1;
            star = Some((si, sj + 1));
        } else {
            return false;
        }
    }
    p[i..].iter().all(|c| *c == b'*')
}

/// `aud`-Eintrag (mit oder ohne Schema) gegen einen Namen des Nodes.
fn audience_matches(aud: &str, name: &str) -> bool {
    let host = aud.split_once("://").map_or(aud, |(_, h)| h).to_ascii_lowercase();
    let name = name.to_ascii_lowercase();
    if host == "*" {
        return true;
    }
    match host.strip_prefix("*.") {
        Some(suffix) => name.strip_suffix(suffix).is_some_and(|head| head.ends_with('.') && head.len() > 1),
        None => host == name,
    }
}

fn b64url(s: &str) -> Option<Vec<u8>> {
    let mut out = Vec::with_capacity(s.len() * 3 / 4);
    let (mut acc, mut bits) = (0u32, 0u32);
    for c in s.trim_end_matches('=').bytes() {
        let v = match c {
            b'A'..=b'Z' => c - b'A',
            b'a'..=b'z' => c - b'a' + 26,
            b'0'..=b'9' => c - b'0' + 52,
            b'-' => 62,
            b'_' => 63,
            _ => return None,
        };
        acc = (acc << 6) | u32::from(v);
        bits += 6;
        if bits >= 8 {
            bits -= 8;
            out.push((acc >> bits) as u8);
        }
    }
    Some(out)
}

fn parse_jwks(v: &Value) -> Vec<PublicKey> {
    v.get("keys")
        .and_then(Value::as_array)
        .map(|keys| {
            keys.iter()
                .filter(|k| k.get("kty").and_then(Value::as_str) == Some("RSA"))
                .filter_map(|k| {
                    Some(PublicKey {
                        kid: k.get("kid").and_then(Value::as_str).map(str::to_string),
                        n: b64url(k.get("n")?.as_str()?)?,
                        e: b64url(k.get("e")?.as_str()?)?,
                    })
                })
                .collect()
        })
        .unwrap_or_default()
}

/// Metadaten-Adresse nach RFC 8414 §3: `.well-known` kommt zwischen Host und Pfad des Issuers.
fn metadata_url(issuer: &str) -> Option<String> {
    let issuer = issuer.trim_end_matches('/');
    let (scheme, rest) = issuer.split_once("://")?;
    let (host, path) = rest.find('/').map_or((rest, ""), |i| rest.split_at(i));
    Some(format!("{scheme}://{host}/.well-known/oauth-authorization-server{path}"))
}

fn list(var: &str) -> Vec<String> {
    std::env::var(var).unwrap_or_default().split(',').map(str::trim).filter(|s| !s.is_empty()).map(str::to_string).collect()
}

fn hostname() -> Option<String> {
    std::fs::read_to_string("/proc/sys/kernel/hostname").ok().map(|h| h.trim().to_string()).filter(|h| !h.is_empty())
}

fn now() -> u64 {
    SystemTime::now().duration_since(UNIX_EPOCH).map_or(0, |d| d.as_secs())
}

/// Der Prüfer dieses Prozesses; `None`, wenn IS-10 nicht eingeschaltet ist. Beim ersten Aufruf beginnt das Holen der Schlüssel.
pub fn verifier() -> Option<&'static Verifier> {
    static V: OnceLock<Option<Verifier>> = OnceLock::new();
    static STARTED: OnceLock<()> = OnceLock::new();
    let v = V
        .get_or_init(|| {
            let issuers = list("OMP_AUTH_ISSUERS");
            if issuers.is_empty() {
                return None;
            }
            let mut audience = list("OMP_AUTH_AUDIENCE");
            if audience.is_empty() {
                audience = [std::env::var("OMP_HOST").ok(), hostname()].into_iter().flatten().collect();
            }
            let ca_pem = std::env::var("OMP_AUTH_CA_FILE").ok().filter(|p| !p.is_empty()).and_then(|p| match std::fs::read(&p) {
                Ok(pem) => Some(pem),
                Err(e) => {
                    eprintln!("omp-node-sdk: OMP_AUTH_CA_FILE {p}: {e}");
                    None
                }
            });
            eprintln!("omp-node-sdk: IS-10 aktiv, Autorisierungsserver: {}", issuers.join(", "));
            Some(Verifier::new(issuers, audience, ca_pem))
        })
        .as_ref()?;
    STARTED.get_or_init(|| {
        for i in 0..v.issuers.len() {
            v.spawn_fetch(i);
        }
        std::thread::spawn(move || {
            let mut backoff = Duration::from_secs(1);
            loop {
                let mut jitter = [0u8; 1];
                let _ = getrandom::fill(&mut jitter);
                // Solange von einem Server noch nie Schlüssel kamen: mit zufälligem, wachsendem Abstand wiederholen (IS-10).
                let wait = if v.lock().iter().any(|e| e.keys.is_empty()) {
                    backoff = (backoff * 2).min(Duration::from_secs(60));
                    backoff + Duration::from_millis(u64::from(jitter[0]) * 4)
                } else {
                    REFRESH + Duration::from_secs(u64::from(jitter[0] % 61))
                };
                std::thread::sleep(wait);
                for i in 0..v.issuers.len() {
                    v.spawn_fetch(i);
                }
            }
        });
    });
    Some(v)
}

impl Verifier {
    pub fn new(issuers: Vec<String>, audience: Vec<String>, ca_pem: Option<Vec<u8>>) -> Self {
        let keys = issuers.iter().map(|_| IssuerKeys::default()).collect();
        Verifier { issuers, audience, ca_pem, keys: Mutex::new(keys) }
    }

    fn lock(&self) -> std::sync::MutexGuard<'_, Vec<IssuerKeys>> {
        self.keys.lock().unwrap_or_else(|e| e.into_inner())
    }

    fn agent(&self) -> ureq::Agent {
        let mut cfg = ureq::Agent::config_builder().timeout_global(Some(Duration::from_secs(5))).max_redirects(0);
        if let Some(pem) = &self.ca_pem {
            let certs: Vec<ureq::tls::Certificate<'static>> = ureq::tls::parse_pem(pem)
                .filter_map(|item| match item {
                    Ok(ureq::tls::PemItem::Certificate(c)) => Some(c),
                    _ => None,
                })
                .collect();
            cfg = cfg.tls_config(ureq::tls::TlsConfig::builder().root_certs(ureq::tls::RootCerts::new_with_certs(&certs)).build());
        }
        cfg.build().into()
    }

    fn fetch(&self, issuer: &str) -> Result<Vec<PublicKey>, String> {
        let agent = self.agent();
        let get = |url: &str| -> Result<Value, String> {
            agent.get(url).call().map_err(|e| format!("{url}: {e}"))?.body_mut().read_json().map_err(|e| format!("{url}: {e}"))
        };
        let meta = get(&metadata_url(issuer).ok_or("Issuer ist keine URL")?)?;
        if meta.get("issuer").and_then(Value::as_str).map(|s| s.trim_end_matches('/')) != Some(issuer.trim_end_matches('/')) {
            return Err("Metadaten nennen einen anderen Issuer".into());
        }
        let jwks = meta.get("jwks_uri").and_then(Value::as_str).ok_or("jwks_uri fehlt")?;
        Ok(parse_jwks(&get(jwks)?))
    }

    fn spawn_fetch(&'static self, i: usize) {
        {
            let mut keys = self.lock();
            if keys[i].fetching {
                return;
            }
            keys[i].fetching = true;
            keys[i].attempted = Some(Instant::now());
        }
        std::thread::spawn(move || {
            let result = self.fetch(&self.issuers[i]);
            let mut keys = self.lock();
            keys[i].fetching = false;
            match result {
                Ok(k) => keys[i].keys = k,
                // Server nicht erreichbar: die vorhandenen Schlüssel gelten weiter (IS-10).
                Err(e) => eprintln!("omp-node-sdk: IS-10-Schlüssel nicht geholt: {e}"),
            }
        });
    }

    /// Setzt die Schlüssel eines Issuers direkt (Tests).
    #[cfg(test)]
    pub(crate) fn set_keys(&self, i: usize, jwks: &Value) {
        let mut keys = self.lock();
        keys[i].keys = parse_jwks(jwks);
        keys[i].attempted = Some(Instant::now());
    }

    /// Prüft Signatur und Registered Claims. `refetch(i)` holt bei unbekanntem Schlüssel nach.
    fn verify_with(&self, token: &str, mut refetch: impl FnMut(usize)) -> Result<Claims, AuthError> {
        if token.len() > MAX_TOKEN {
            return Err(AuthError::Invalid);
        }
        let mut parts = token.split('.');
        let (Some(h), Some(p), Some(s), None) = (parts.next(), parts.next(), parts.next(), parts.next()) else { return Err(AuthError::Invalid) };
        let decode = |x: &str| b64url(x).and_then(|b| serde_json::from_slice::<Value>(&b).ok()).ok_or(AuthError::Invalid);
        let (head, claims) = (decode(h)?, decode(p)?);
        let signature = b64url(s).ok_or(AuthError::Invalid)?;
        if head.get("alg").and_then(Value::as_str) != Some("RS512") {
            return Err(AuthError::Invalid);
        }
        let str_claim = |n: &str| claims.get(n).and_then(Value::as_str).filter(|v| !v.is_empty());
        let iss = str_claim("iss").ok_or(AuthError::Invalid)?;
        let i = self.issuers.iter().position(|x| x.trim_end_matches('/') == iss.trim_end_matches('/')).ok_or(AuthError::Invalid)?;
        let time = |n: &str| claims.get(n).and_then(Value::as_f64).map(|v| v as u64);
        let t = now();
        if time("exp").is_none_or(|exp| exp <= t)
            || time("iat").is_some_and(|v| v > t + LEEWAY)
            || time("nbf").is_some_and(|v| v > t + LEEWAY)
            || str_claim("sub").is_none()
            || (str_claim("client_id").is_none() && str_claim("azp").is_none())
        {
            return Err(AuthError::Invalid);
        }
        let auds: Vec<&str> = match claims.get("aud") {
            Some(Value::String(a)) => vec![a.as_str()],
            Some(Value::Array(a)) => a.iter().filter_map(Value::as_str).collect(),
            _ => vec![],
        };
        let kid = head.get("kid").and_then(Value::as_str);
        let message = &token[..h.len() + 1 + p.len()];
        let (candidates, stale): (Vec<PublicKey>, bool) = {
            let keys = self.lock();
            let entry = &keys[i];
            let c = entry.keys.iter().filter(|k| kid.is_none() || k.kid.is_none() || k.kid.as_deref() == kid).cloned().collect();
            // Noch nie Schlüssel bekommen: immer „gleich noch einmal“, nicht „Signatur falsch“.
            (c, entry.keys.is_empty() || entry.fetching || entry.attempted.is_none_or(|a| a.elapsed() >= MIN_REFETCH))
        };
        let valid = candidates.iter().any(|k| {
            ring::signature::RsaPublicKeyComponents { n: &k.n, e: &k.e }
                .verify(&ring::signature::RSA_PKCS1_2048_8192_SHA512, message.as_bytes(), &signature)
                .is_ok()
        });
        if valid {
            // Echt, aber für jemand anderen ausgestellt: 403.
            if !auds.iter().any(|a| a.split_once("://").map_or(*a, |x| x.1) == "*" || self.audience.iter().any(|n| audience_matches(a, n))) {
                return Err(AuthError::Forbidden);
            }
            return Ok(Claims(claims));
        }
        // Unbekannter Schlüssel: nachholen und den Aufrufer vertrösten. Sonst ist die Signatur schlicht falsch.
        if candidates.is_empty() && stale {
            refetch(i);
            return Err(AuthError::Unavailable);
        }
        Err(AuthError::Invalid)
    }

    pub fn verify(&'static self, token: &str) -> Result<Claims, AuthError> {
        self.verify_with(token, |i| self.spawn_fetch(i))
    }

    /// Wie [`Verifier::verify`], holt einen fehlenden Schlüssel aber sofort und wartet darauf: ein WebSocket-Handshake
    /// kennt kein „bitte gleich noch einmal“. Nur aus einem eigenen Thread je Verbindung aufrufen.
    pub fn verify_waiting(&'static self, token: &str) -> Result<Claims, AuthError> {
        let mut wanted = None;
        match self.verify_with(token, |i| wanted = Some(i)) {
            Err(AuthError::Unavailable) => {}
            other => return other,
        }
        let i = wanted.ok_or(AuthError::Unavailable)?;
        {
            let mut keys = self.lock();
            keys[i].attempted = Some(Instant::now());
        }
        let fetched = self.fetch(&self.issuers[i]).map_err(|e| {
            eprintln!("omp-node-sdk: IS-10-Schlüssel nicht geholt: {e}");
            AuthError::Unavailable
        })?;
        self.lock()[i].keys = fetched;
        self.verify_with(token, |_| {})
    }

    /// Prüft eine HTTP-Anfrage anhand des `Authorization`-Werts.
    pub fn check(&'static self, authorization: Option<&str>, method: &str, path: &str) -> Result<(), AuthError> {
        let token = authorization.and_then(bearer).ok_or(AuthError::Missing)?;
        let claims = self.verify(token)?;
        if claims.allows(method, path) { Ok(()) } else { Err(AuthError::Forbidden) }
    }
}

/// Das Token aus `Bearer <token>`.
pub fn bearer(value: &str) -> Option<&str> {
    let (scheme, token) = value.split_once(' ')?;
    scheme.eq_ignore_ascii_case("bearer").then(|| token.trim()).filter(|t| !t.is_empty())
}

#[cfg(test)]
mod tests {
    use super::*;
    use ring::signature::RsaKeyPair;
    use serde_json::json;

    /// Nur für Tests erzeugter Schlüssel (`openssl genrsa`), schützt nichts.
    const KEY_DER_B64: &str = include_str!("testdata/is10-test-key.b64");

    fn enc(b: &[u8]) -> String {
        const T: &[u8] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_";
        let mut out = String::new();
        for chunk in b.chunks(3) {
            let v = chunk.iter().enumerate().fold(0u32, |a, (i, c)| a | (u32::from(*c) << (16 - 8 * i)));
            for i in 0..=chunk.len() {
                out.push(T[(v >> (18 - 6 * i) & 63) as usize] as char);
            }
        }
        out
    }

    fn key() -> RsaKeyPair {
        let std_b64: String = KEY_DER_B64.split_whitespace().collect::<String>().replace('+', "-").replace('/', "_");
        RsaKeyPair::from_der(&b64url(&std_b64).unwrap()).unwrap()
    }

    fn token(kid: &str, claims: Value) -> String {
        let k = key();
        let msg = format!("{}.{}", enc(json!({"alg":"RS512","typ":"JWT","kid":kid}).to_string().as_bytes()), enc(claims.to_string().as_bytes()));
        let mut sig = vec![0; k.public().modulus_len()];
        k.sign(&ring::signature::RSA_PKCS1_SHA512, &ring::rand::SystemRandom::new(), msg.as_bytes(), &mut sig).unwrap();
        format!("{msg}.{}", enc(&sig))
    }

    fn verifier() -> Verifier {
        let v = Verifier::new(vec!["https://auth.example".into()], vec!["node-1.example.com".into()], None);
        let k = key();
        let public = ring::signature::RsaPublicKeyComponents::<Vec<u8>>::from(k.public());
        v.set_keys(0, &json!({"keys":[{"kty":"RSA","kid":"a","n": enc(&public.n), "e": enc(&public.e)}]}));
        v
    }

    fn claims() -> Value {
        json!({"iss":"https://auth.example","sub":"c","client_id":"c","aud":["https://*.example.com"],"exp": now()+600, "iat": now(),
            "scope":"connection node", "x-nmos-connection":{"read":["*"],"write":["single/senders/*"]}})
    }

    fn check(v: &Verifier, t: &str) -> Result<Claims, AuthError> {
        v.verify_with(t, |_| {})
    }

    #[test]
    fn accepts_a_good_token_and_rejects_bad_claims() {
        let v = verifier();
        assert!(check(&v, &token("a", claims())).is_ok());
        for (name, value) in [
            ("exp", json!(now() - 1)),
            ("iat", json!(now() + 600)),
            ("nbf", json!(now() + 600)),
            ("iss", json!("https://evil.example")),
            ("sub", json!("")),
            ("client_id", Value::Null),
        ] {
            let mut c = claims();
            c[name] = value;
            assert_eq!(check(&v, &token("a", c)).err(), Some(AuthError::Invalid), "{name}");
        }
        let mut c = claims();
        c["aud"] = json!(["other.example.org"]);
        assert_eq!(check(&v, &token("a", c)).err(), Some(AuthError::Forbidden));
    }

    #[test]
    fn rejects_forged_and_unsigned_tokens() {
        let v = verifier();
        let good = token("a", claims());
        let (head, rest) = good.split_once('.').unwrap();
        let sig = rest.split_once('.').unwrap().1;
        let mut c = claims();
        c["scope"] = json!("everything");
        assert_eq!(check(&v, &format!("{head}.{}.{sig}", enc(c.to_string().as_bytes()))).err(), Some(AuthError::Invalid));
        let none = format!("{}.{}.", enc(br#"{"alg":"none"}"#), enc(claims().to_string().as_bytes()));
        assert_eq!(check(&v, &none).err(), Some(AuthError::Invalid));
        assert_eq!(check(&v, "abc").err(), Some(AuthError::Invalid));
    }

    #[test]
    fn unknown_key_is_fetched_once_and_answered_with_503() {
        let v = verifier();
        v.lock()[0].attempted = None;
        assert_eq!(check(&v, &token("b", claims())).err(), Some(AuthError::Unavailable));
        v.lock()[0].attempted = Some(Instant::now());
        assert_eq!(check(&v, &token("b", claims())).err(), Some(AuthError::Invalid));
    }

    #[test]
    fn path_permissions() {
        let c = Claims(claims());
        let base = "/x-nmos/connection/v1.1";
        assert!(c.allows("GET", "/x-nmos/connection"));
        assert!(c.allows("GET", "/x-nmos/connection/v1.1/"));
        assert!(c.allows("GET", &format!("{base}/single/receivers/x/staged")));
        assert!(c.allows("PATCH", &format!("{base}/single/senders/x/staged")));
        assert!(!c.allows("PATCH", &format!("{base}/single/receivers/x/staged")));
        assert!(!c.allows("POST", &format!("{base}/bulk/senders")));
        // Scope allein reicht nur für die Basis, nicht für Ressourcen darunter.
        assert!(c.allows("GET", "/x-nmos/node/v1.3"));
        assert!(!c.allows("GET", "/x-nmos/node/v1.3/self"));
        assert!(!c.allows("GET", "/x-nmos/configuration/v1.0"));
        assert_eq!(c.ncp(), None);
    }

    #[test]
    fn wildcards_and_audience() {
        assert!(wildcard("single/senders/*/constraints", "single/senders/a/b/constraints"));
        assert!(wildcard("*", ""));
        assert!(!wildcard("single/*", "bulk/senders"));
        assert!(audience_matches("https://*.example.com", "node-1.example.com"));
        assert!(audience_matches("node-1.example.com", "NODE-1.example.com"));
        assert!(!audience_matches("*.example.com", "example.com"));
        assert!(!audience_matches("*.example.com", "badexample.com"));
        assert_eq!(metadata_url("https://a.example:8443").unwrap(), "https://a.example:8443/.well-known/oauth-authorization-server");
        assert_eq!(metadata_url("https://a.example/x-nmos/auth/v1.0").unwrap(), "https://a.example/.well-known/oauth-authorization-server/x-nmos/auth/v1.0");
    }
}
