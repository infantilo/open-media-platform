//! JSON-Nachrichten der Steuerschnittstelle (WebSocket, `/api/ws`): Anfragen bauen, Antworten lesen. Die Herstellerdoku
//! widerspricht sich an einigen Stellen (`success` mal Text, mal Wahrheitswert) — gelesen wird tolerant.

use serde_json::{Value, json};

pub const PATH: &str = "/api/ws";

/// Fehlercodes, die der Node unterscheidet.
pub const CODE_UNAUTHORIZED: i64 = 1280;
pub const CODE_INVALID_TOKEN: i64 = 1281;
pub const CODE_PATH_NOT_FOUND: i64 = 1203;
pub const CODE_TOO_MANY_CONNECTIONS: i64 = 1290;

pub fn auth(id: u64, token: &str) -> String {
    json!({"msgID": id, "method": "auth", "token": token}).to_string()
}

pub fn get(id: u64, path: &str) -> String {
    json!({"msgID": id, "method": "get", "path": path}).to_string()
}

pub fn set(id: u64, path: &str, value: &Value) -> String {
    json!({"msgID": id, "method": "set", "path": path, "payload": value}).to_string()
}

pub fn subscribe(id: u64, path: &str) -> String {
    json!({"msgID": id, "method": "subscribe", "path": path}).to_string()
}

pub fn unsubscribe(id: u64, path: &str) -> String {
    json!({"msgID": id, "method": "unsubscribe", "path": path}).to_string()
}

pub fn rpc(id: u64, method: &str, params: Value) -> String {
    json!({"msgID": id, "method": "rpc", "payload": {"method": method, "params": params}}).to_string()
}

#[derive(Clone, Debug, PartialEq)]
pub struct ApiError {
    pub code: i64,
    pub message: String,
}

#[derive(Debug, PartialEq)]
pub enum Incoming {
    Response { id: Option<u64>, method: String, path: Option<String>, payload: Value, error: Option<ApiError> },
    /// Änderungen von der Wurzel aus.
    Update(Value),
    /// Ereignis (z. B. externe Tastenliste).
    Event(Value),
}

fn api_error(doc: &Value) -> Option<ApiError> {
    let e = doc.get("error")?;
    Some(ApiError { code: e.get("code").and_then(Value::as_i64).unwrap_or(0), message: e.get("message").and_then(Value::as_str).unwrap_or_default().to_string() })
}

/// Fehler einzelner Felder bei einem `set` mehrerer Werte: `"attmax": ["error", {…}]`.
fn field_error(payload: &Value) -> Option<ApiError> {
    payload.as_object()?.iter().find_map(|(name, v)| match v.as_array()?.as_slice() {
        [tag, e] if tag == "error" => Some(ApiError { code: e.get("code").and_then(Value::as_i64).unwrap_or(0), message: format!("{name}: {}", e.get("message").and_then(Value::as_str).unwrap_or_default()) }),
        _ => None,
    })
}

pub fn parse(text: &str) -> Option<Incoming> {
    let mut doc: Value = serde_json::from_str(text).ok()?;
    let method = doc.get("method").and_then(Value::as_str).unwrap_or_default().to_string();
    let payload = doc.get_mut("payload").map(Value::take).unwrap_or(Value::Null);
    match method.as_str() {
        "update" => return Some(Incoming::Update(payload)),
        "event" => return Some(Incoming::Event(payload)),
        _ => {}
    }
    let failed = match doc.get("success") {
        Some(Value::Bool(b)) => !b,
        Some(Value::String(s)) => !s.eq_ignore_ascii_case("true"),
        _ => doc.get("error").is_some(),
    };
    let error = failed.then(|| api_error(&doc).or_else(|| field_error(&payload)).unwrap_or(ApiError { code: 0, message: "request failed".into() }));
    // Fehler ohne `method` (z. B. Verbindungsgrenze) zählen auch.
    if method.is_empty() && error.is_none() {
        return None;
    }
    Some(Incoming::Response {
        id: doc.get("msgID").and_then(|v| v.as_u64().or_else(|| v.as_str()?.parse().ok())),
        method,
        path: doc.get("path").and_then(Value::as_str).map(str::to_string),
        payload,
        error,
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    fn response(text: &str) -> (Option<u64>, Value, Option<ApiError>) {
        match parse(text) {
            Some(Incoming::Response { id, payload, error, .. }) => (id, payload, error),
            other => panic!("{other:?}"),
        }
    }

    /// Beispiele nach der Herstellerdoku (Stand 2026-12-28), einschließlich der Widersprüche.
    #[test]
    fn documented_messages() {
        assert_eq!(response(r#"{"msgID":1, "method":"auth", "token":"XYZ", "success": "true"}"#).2, None);
        let failed = response(r#"{"msgID":1,"method":"auth","token":"XYZ","success":"false","error":{"code":1281,"message":"invalid token"}}"#).2.unwrap();
        assert_eq!(failed.code, CODE_INVALID_TOKEN);
        let (id, payload, error) = response(r#"{"msgID":"12","method":"get","path":"/audio/mixers/0/automix/1/","payload":{"hold":0},"success":true}"#);
        assert_eq!((id, payload["hold"].as_i64(), error), (Some(12), Some(0), None));
        let partial = response(r#"{"msgID":1,"method":"set","path":"/audio/mixers/0/automix/1/","payload":{"attmax":["error",{"code":-32602,"message":"invalid params"}],"hold":20},"success":false}"#).2.unwrap();
        assert_eq!(partial, ApiError { code: -32602, message: "attmax: invalid params".into() });
        assert_eq!(parse(r#"{"method":"update","payload":{"audio":{"levels":{"0":{"_left":-14.2}}}}}"#), Some(Incoming::Update(json!({"audio":{"levels":{"0":{"_left":-14.2}}}}))));
        assert!(matches!(parse(r#"{"method":"event","payload":{"params":{"entry":0,"list":1,"on":1},"type":"extlistnotified"}}"#), Some(Incoming::Event(_))));
        assert_eq!(response(r#"{"error":{"code":1290,"message":"max connections"},"success":false}"#).2.unwrap().code, CODE_TOO_MANY_CONNECTIONS);
        assert_eq!(parse("kein JSON"), None);
        assert_eq!(parse(r#"{"hallo":1}"#), None);
    }

    #[test]
    fn requests() {
        assert_eq!(serde_json::from_str::<Value>(&set(3, "/a/b", &json!(-3.5))).unwrap(), json!({"msgID":3,"method":"set","path":"/a/b","payload":-3.5}));
        assert_eq!(serde_json::from_str::<Value>(&rpc(4, "loadsnapshot", json!({"id":"default"}))).unwrap()["payload"], json!({"method":"loadsnapshot","params":{"id":"default"}}));
    }
}
