//! Generischer IS-05-Sender-Connection-Endpoint (`staged`/`active`/
//! `transportfile`) für genau einen Sender pro Instanz — Rust-Pendant zu
//! `nodes/mock/internal/connection` (Go), das dort bewusst nur
//! Receiver-seitig implementiert ist ("Sender-seitige
//! Connection-Endpoints ... für B1 nicht nötig", `docs/decisions.md`).
//! Genau diese Lücke füllt `UMSETZUNG.md` C3. Feldnamen geprüft gegen
//! AMWA-TV/is-05 (Branch v1.1.x, `sender-stage-schema.json`,
//! `sender_transport_params_rtp.json`, `ConnectionAPI.raml` für die
//! `/transportfile`-Route).
//!
//! Seit `UMSETZUNG.md` D9 zusätzlich die Basis-Discovery-Subresourcen
//! (Wurzel-Listing pro Resource, `constraints/`, `transporttype/`) —
//! ohne die brach AMWA IS-05-01 vor D9 mit 0 ausgeführten Tests ab
//! (docs/decisions.md 2026-07-13). Kein `/x-nmos/connection/v1.1/`-
//! Wurzel-/`single/`-Listing hier (das ist node-global, nicht pro
//! Sender/Receiver — jeder Node verdrahtet das selbst über
//! `ParamStore::extra_route`, ein Beispiel folgt in `nodes/mock`-Pendant-
//! Form für den ersten Node, der D9 tatsächlich nutzt).
//!
//! Kennt kein HTTP — der Node verdrahtet die Pfade selbst über
//! `ParamStore::extra_route` (`server::RawResponse`), damit dieses Modul
//! transportunabhängig bleibt.
//!
//! Bedient seit Nachtrag 189 sowohl `/x-nmos/connection/v1.1/` als auch
//! `/x-nmos/connection/v1.2/` (s. [`API_VERSIONS`]) — v1.2.0 ist
//! wire-kompatibel zu v1.1.x, daher dieselben Handler für beide
//! Versionspfade statt einer zweiten Implementierung.

use std::sync::{Arc, Mutex};
use std::time::{Duration, SystemTime, UNIX_EPOCH};

use serde::{Deserialize, Serialize};
use serde_json::Value;

use crate::is04::TRANSPORT_MXL;

/// Baut die IS-05-`constraints/`-Antwort für genau ein Leg (kein Node
/// dieses Projekts kennt 2022-7-Redundanz) — Feldnamen exakt aus dem
/// AMWA-Beispiel `receiver-constraints-get-200.json` (RTP-Leg), gilt
/// gleichermaßen für Sender (`sender-constraints-get-200.json` hat
/// dieselben Feldnamen). Alle Werte `{}` (= unconstrained), da kein
/// OMP-Node `transport_params` tatsächlich einschränkt.
fn unconstrained_rtp_leg() -> Value {
    serde_json::json!({
        "source_ip": {},
        "multicast_ip": {},
        "interface_ip": {},
        "destination_port": {},
        "fec_enabled": {},
        "fec_destination_ip": {},
        "fec_mode": {},
        "fec1D_destination_port": {},
        "fec2D_destination_port": {},
        "rtcp_enabled": {},
        "rtcp_destination_ip": {},
        "rtcp_destination_port": {},
        "rtp_enabled": {},
    })
}

/// s. [`unconstrained_rtp_leg`] — MXL-Pendant. Feldnamen exakt aus AMWA
/// BCP-007-03 v1.0.0, `sender_transport_params_mxl.json`/
/// `receiver_transport_params_mxl.json` (identische Property-Namen für
/// beide Richtungen). `{}` = unconstrained, da kein OMP-Node eine engere
/// Domain-/Flow-ID-Auswahl anbietet als "alles erlaubt".
fn unconstrained_mxl_leg() -> Value {
    serde_json::json!({
        "mxl_domain_id": {},
        "mxl_flow_id": {},
    })
}

/// Ob `s` eine MXL-UUID nach BCP-007-03 ist (`docs/bcp-007-03/*.schema.json`, "MXL UUID"): kleingeschrieben, kanonisch,
/// Versionsnibble 1–f, Variante 8/9/a/b.
pub fn is_mxl_uuid(s: &str) -> bool {
    let b = s.as_bytes();
    if b.len() != 36 {
        return false;
    }
    for (i, c) in b.iter().enumerate() {
        let ok = match i {
            8 | 13 | 18 | 23 => *c == b'-',
            14 => matches!(*c, b'1'..=b'9' | b'a'..=b'f'),
            19 => matches!(*c, b'8' | b'9' | b'a' | b'b'),
            _ => matches!(*c, b'0'..=b'9' | b'a'..=b'f'),
        };
        if !ok {
            return false;
        }
    }
    true
}

/// Die MXL-Domain-ID dieses Nodes für `mxl_domain_id` (Kap. 103): `OMP_MXL_DOMAIN_ID` (vom Launcher aus dem Domainnamen
/// abgeleitete UUID). Ein SENDER einer Domain-Brücke schreibt in die Zieldomain (`OMP_MXL_TARGET_DOMAIN_ID`). Ohne gültige
/// Umgebungsvariable `None` — dann bleibt es beim Literal `auto` (Einzel-Domain-Fall der Norm).
fn node_domain_id(is_sender: bool) -> Option<String> {
    // Maßgeblich ist die Datei im Domain-Verzeichnis (BCP-007-03 „MXL Domain definition“); die Umgebungsvariable ist
    // nur der Rückfall, wenn kein Verzeichnis bekannt oder beschreibbar ist.
    let dir = is_sender
        .then(|| std::env::var("OMP_MXL_TARGET_DOMAIN").ok())
        .flatten()
        .filter(|d| !d.is_empty())
        .or_else(|| std::env::var("OMP_MXL_DOMAIN").ok().filter(|d| !d.is_empty()));
    dir.and_then(|d| domain_definition_id(std::path::Path::new(&d)))
        .or_else(|| domain_id_from(is_sender, |k| std::env::var(k).ok()))
}

/// ID aus `<dir>/domain_def.json`. Fehlt die Datei, wird sie angelegt: eine neue UUID je Verzeichnis, damit gleich
/// benannte Domains auf verschiedenen Rechnern verschiedene Identitäten haben. Gleichzeitige Starts: der erste gewinnt.
pub fn domain_definition_id(dir: &std::path::Path) -> Option<String> {
    let path = dir.join("domain_def.json");
    let read = || -> Option<String> {
        let def: Value = serde_json::from_slice(&std::fs::read(&path).ok()?).ok()?;
        def.get("id")?.as_str().filter(|v| is_mxl_uuid(v)).map(str::to_string)
    };
    if let Some(id) = read() {
        return Some(id);
    }
    if path.exists() || !dir.is_dir() {
        return None; // vorhandene, unlesbare Datei nie überschreiben
    }
    let id = crate::idgen::new_v4();
    let label = dir.file_name().map_or_else(|| "mxl".to_string(), |n| n.to_string_lossy().into_owned());
    let def = serde_json::json!({"id": id, "label": label, "description": "", "tags": {}});
    let tmp = dir.join(format!(".domain_def.{id}.tmp"));
    std::fs::write(&tmp, serde_json::to_vec(&def).ok()?).ok()?;
    let _ = std::fs::hard_link(&tmp, &path); // scheitert, wenn schon jemand anders angelegt hat
    let _ = std::fs::remove_file(&tmp);
    read()
}

/// Flow je MXL-Sender, damit `/active` `auto` auflösen kann.
static SENDER_FLOWS: std::sync::Mutex<Vec<(String, String)>> = std::sync::Mutex::new(Vec::new());

pub fn note_sender_flow(sender_id: &str, flow_id: Option<&str>) {
    let mut v = SENDER_FLOWS.lock().expect("lock poisoned");
    v.retain(|(id, _)| id != sender_id);
    if let Some(f) = flow_id {
        v.push((sender_id.to_string(), f.to_string()));
    }
}

/// `/active` darf kein `auto` enthalten (BCP-007-03): durch den echten Wert ersetzen, sonst `null`.
fn resolve_active(mut resource: Value, flow: Option<String>, is_sender: bool) -> Vec<u8> {
    if let Some(leg) = resource.pointer_mut("/transport_params/0").and_then(Value::as_object_mut) {
        for (key, real) in [("mxl_domain_id", node_domain_id(is_sender)), ("mxl_flow_id", flow)] {
            if leg.get(key).and_then(Value::as_str) == Some("auto") {
                leg.insert(key.to_string(), real.map(Value::String).unwrap_or(Value::Null));
            }
        }
    }
    serde_json::to_vec(&resource).unwrap_or_default()
}

fn domain_id_from(is_sender: bool, env: impl Fn(&str) -> Option<String>) -> Option<String> {
    let get = |k: &str| env(k).filter(|v| is_mxl_uuid(v));
    if is_sender && let Some(t) = get("OMP_MXL_TARGET_DOMAIN_ID") {
        return Some(t);
    }
    get("OMP_MXL_DOMAIN_ID")
}

/// Die Property-Namen des einen Legs, die ein PATCH auf `transport_params`
/// für `transport_urn` übernehmen darf — alles andere im PATCH-Body wird
/// ignoriert (kein `additionalProperties`-Fehler, nur stilles Weglassen,
/// gleiche Großzügigkeit wie beim bisherigen RTP-Pfad). MXL-Feldnamen aus
/// BCP-007-03 v1.0.0 (s. [`unconstrained_mxl_leg`]-Doc).
fn known_leg_keys(transport_urn: &str) -> &'static [&'static str] {
    if transport_urn == TRANSPORT_MXL {
        &["mxl_domain_id", "mxl_flow_id"]
    } else {
        &["destination_ip", "destination_port", "rtp_enabled"]
    }
}

fn constraints_response(transport_urn: &str, is_sender: bool) -> Vec<u8> {
    let leg = if transport_urn == TRANSPORT_MXL {
        // BCP-007-03: der Constraints-Endpunkt listet die erlaubten Domain-IDs (nie `auto`).
        match node_domain_id(is_sender) {
            Some(id) => serde_json::json!({"mxl_domain_id": {"enum": [id]}, "mxl_flow_id": {}}),
            None => unconstrained_mxl_leg(),
        }
    } else {
        unconstrained_rtp_leg()
    };
    serde_json::to_vec(&vec![leg]).unwrap_or_default()
}

/// Default-Leg für ein neues [`SenderConnection`]/[`ReceiverConnection`]
/// mit `transport_urn`, ersetzt bei jedem `with_transport`-Aufruf den
/// vorherigen Default (s. dortige Doku). MXL: `"auto"` ist hier kein
/// Platzhalter, sondern die von BCP-007-03 selbst vorgesehene Bedeutung
/// ("Sender kann den Flow ohne Controller-Vorgabe auflösen, z. B. wenn
/// nur ein MXL-Flow zutrifft") — genau der Fall bei jedem OMP-Sender, der
/// fest einem einzigen MXL-Flow zugeordnet ist. Für Receiver ist `"auto"`
/// laut Spec NUR für `mxl_domain_id` erlaubt, `mxl_flow_id` MUSS bis zu
/// einer echten Verbindung `null` bleiben (`receiver_transport_params_mxl.
/// json`, "The literal auto is not used for this parameter").
fn default_leg(transport_urn: &str, is_sender: bool) -> Value {
    if transport_urn == TRANSPORT_MXL {
        let domain = node_domain_id(is_sender).map(Value::String).unwrap_or_else(|| Value::String("auto".to_string()));
        if is_sender {
            serde_json::json!({"mxl_domain_id": domain, "mxl_flow_id": "auto"})
        } else {
            serde_json::json!({"mxl_domain_id": domain, "mxl_flow_id": Value::Null})
        }
    } else if is_sender {
        serde_json::to_value(TransportParams::default()).unwrap_or_default()
    } else {
        Value::Object(serde_json::Map::new())
    }
}

/// Merged die bekannten Keys von `patch` (falls vorhanden) in `leg` — s.
/// [`known_leg_keys`]. Gibt `Err(())` zurück, wenn der PATCH gegen eine
/// normative BCP-007-03-Regel verstößt (aktuell: MXL-Receiver darf
/// `mxl_flow_id` nie auf `"auto"` setzen), damit der Aufrufer mit 400
/// statt stillem Akzeptieren reagieren kann.
fn merge_leg(
    leg: &mut Value,
    patch: &Value,
    transport_urn: &str,
    is_sender: bool,
) -> Result<(), ()> {
    let Some(patch_obj) = patch.as_object() else {
        return Ok(());
    };
    // Nur `null`, `auto` oder eine UUID (Schema der MXL-Transportparameter).
    if transport_urn == TRANSPORT_MXL
        && ["mxl_domain_id", "mxl_flow_id"]
            .iter()
            .filter_map(|k| patch_obj.get(*k))
            .any(|v| !(v.is_null() || v.as_str().is_some_and(|s| s == "auto" || is_mxl_uuid(s))))
    {
        return Err(());
    }
    if transport_urn == TRANSPORT_MXL
        && !is_sender
        && patch_obj.get("mxl_flow_id").and_then(Value::as_str) == Some("auto")
    {
        return Err(());
    }
    // Eine konkrete Domain-ID, die nicht die dieses Nodes ist, verletzt die Constraints (IS-05: 400); `auto` und `null` bleiben erlaubt.
    if transport_urn == TRANSPORT_MXL
        && let Some(requested) = patch_obj.get("mxl_domain_id").and_then(Value::as_str)
        && requested != "auto"
        && let Some(own) = node_domain_id(is_sender)
        && requested != own
    {
        return Err(());
    }
    let Some(leg_obj) = leg.as_object_mut() else {
        return Ok(());
    };
    for key in known_leg_keys(transport_urn) {
        if let Some(v) = patch_obj.get(*key) {
            leg_obj.insert((*key).to_string(), v.clone());
        }
    }
    Ok(())
}

fn to_value<T: Serialize>(resource: &T) -> Value {
    serde_json::to_value(resource).unwrap_or_default()
}

/// Neuer Standard-Leg nach einem Wechsel des Transports (nur beim Aufbau, vor jeder Anfrage).
fn reset_leg(stage: &Arc<Mutex<Stage>>, leg: Value) {
    let mut s = stage.lock().expect("lock poisoned");
    s.staged["transport_params"] = Value::Array(vec![leg.clone()]);
    s.active["transport_params"] = Value::Array(vec![leg]);
}

fn transport_type_response(transport_urn: &str) -> Vec<u8> {
    serde_json::to_vec(transport_urn).unwrap_or_default()
}

// ---- Standard-Sender-Endpunkte (IS-05) für Nodes ohne eigene Sender-Connection-API --------------------------------------
//
// Ein MXL-Sender hat nichts zu "verbinden": der Flow wird geschrieben, sobald der Node läuft. Trotzdem fragt der
// Orchestrator beim Verbinden IS-05 am SENDER an (`PatchSenderStaged`, graph.Service.Connect) und meldete bei Nodes ohne
// diese Endpunkte jedes Mal eine Warnung "[OMP-4001] … 404". Statt jeden Node einzeln auszustatten, liefert das SDK für
// alle beim Start (und über `add_sender`) registrierten MXL-Sender Standard-Endpunkte, WENN der Node die Anfrage nicht
// selbst beantwortet (Fallback in `server.rs`, nach `extra_route`). Zustand: staged = active, `master_enable` wie gepatcht,
// Transportparameter mit der Domain-ID (BCP-007-03), `mxl_flow_id` = `auto`.

/// Reicht `master_enable` und `mxl_flow_id` an den Schreiber weiter (`omp_portstat::flowctl`, BCP-007-03 „Senders“).
struct DefaultSenderControl {
    sender_id: String,
}

impl SenderControl for DefaultSenderControl {
    fn apply(&self, resource: &SenderResource) {
        let Some(own) = sender_flow(&self.sender_id) else { return };
        let target = resource
            .transport_params
            .first()
            .and_then(|leg| leg.get("mxl_flow_id"))
            .and_then(Value::as_str)
            .filter(|id| is_mxl_uuid(id) && *id != own);
        omp_portstat::flowctl::handle(&own).set(resource.master_enable, target);
    }
}

fn sender_flow(sender_id: &str) -> Option<String> {
    SENDER_FLOWS.lock().expect("lock poisoned").iter().find(|(id, _)| id == sender_id).map(|(_, f)| f.clone())
}

/// Eine vorgegebene Flow-ID, unter der in der Domain schon ein fremder Fluss liegt, ist nicht ausführbar (BCP-007-03: mit 400
/// ablehnen) — der Schreiber würde sonst in den Fluss eines anderen schreiben.
fn flow_id_taken(sender_id: &str, body: &[u8], domain: Option<&str>) -> bool {
    let Some(requested) = serde_json::from_slice::<Value>(body)
        .ok()
        .and_then(|v| v.pointer("/transport_params/0/mxl_flow_id").and_then(Value::as_str).map(str::to_string))
        .filter(|id| is_mxl_uuid(id))
    else {
        return false;
    };
    let own = sender_flow(sender_id);
    let written = own.as_deref().and_then(|own| omp_portstat::flowctl::handle(own).target());
    if Some(&requested) == own.as_ref() || Some(&requested) == written.as_ref() {
        return false;
    }
    domain.is_some_and(|d| std::path::Path::new(d).join(format!("{requested}.mxl-flow")).exists())
}

struct DefaultSenderSdp;
impl SenderSdp for DefaultSenderSdp {
    fn sdp(&self, _resource: &SenderResource) -> String {
        String::new()
    }
}

type DefaultSender = SenderConnection<DefaultSenderControl, DefaultSenderSdp>;

static DEFAULT_SENDERS: std::sync::Mutex<Vec<(String, std::sync::Arc<DefaultSender>)>> = std::sync::Mutex::new(Vec::new());

/// Meldet einen MXL-Sender für die Standard-Endpunkte an (idempotent). Andere Transporte werden nicht bedient (sie
/// brauchen eine echte SDP und damit eine eigene Implementierung).
pub fn register_default_sender(sender_id: &str, transport_urn: Option<&str>) {
    if transport_urn.is_some_and(|t| t != TRANSPORT_MXL) {
        return;
    }
    let mut v = DEFAULT_SENDERS.lock().expect("lock poisoned");
    if v.iter().any(|(id, _)| id == sender_id) {
        return;
    }
    let connection = SenderConnection::new(sender_id, DefaultSenderControl { sender_id: sender_id.to_string() }, DefaultSenderSdp);
    // Der Node schreibt ab dem Start: so muss es auch `/active` sagen (IS-05 `master_enable`).
    connection.set_initially_enabled();
    v.push((sender_id.to_string(), std::sync::Arc::new(connection)));
}

/// Gegenstück zu [`register_default_sender`] (Sender zur Laufzeit entfernt).
pub fn unregister_default_sender(sender_id: &str) {
    if let Some(own) = sender_flow(sender_id) {
        omp_portstat::flowctl::handle(&own).set(true, None);
    }
    DEFAULT_SENDERS.lock().expect("lock poisoned").retain(|(id, _)| id != sender_id);
}

/// Fallback-Route, wenn der Node den Pfad nicht selbst beantwortet: Auffindbarkeit, Listen, Sammel-Endpunkte und die
/// Endpunkte der angemeldeten Standard-Sender. `dispatch` reicht einen PATCH eines Sammelaufrufs durch alle Routen des Nodes.
/// `None`, wenn der Node weder Sender noch Empfänger führt oder der Pfad nicht passt.
pub fn default_route(method: &str, path: &str, body: &[u8], dispatch: &dyn Fn(&str, &[u8]) -> Option<u16>) -> Option<(u16, &'static str, Vec<u8>)> {
    let senders: Vec<(String, Arc<DefaultSender>)> = DEFAULT_SENDERS.lock().expect("lock poisoned").clone();
    let receivers: Vec<String> = RECEIVER_ACTIVE.lock().expect("lock poisoned").iter().map(|(id, _)| id.clone()).collect();
    if senders.is_empty() && receivers.is_empty() {
        return None;
    }
    let sender_ids: Vec<&str> = senders.iter().map(|(id, _)| id.as_str()).collect();
    let receiver_ids: Vec<&str> = receivers.iter().map(String::as_str).collect();
    root_discovery(method, path)
        .or_else(|| list_ids(method, path, "senders", &sender_ids))
        .or_else(|| list_ids(method, path, "receivers", &receiver_ids))
        .or_else(|| bulk_discovery(method, path))
        .or_else(|| {
            ["senders", "receivers"].into_iter().find_map(|kind| {
                let version = API_VERSIONS.into_iter().find(|v| path == format!("/x-nmos/connection/{v}/bulk/{kind}"))?;
                bulk_patch(method, path, kind, body, |id, params| dispatch(&format!("/x-nmos/connection/{version}/single/{kind}/{id}/staged"), params))
            })
        })
        .or_else(|| senders.iter().find_map(|(_, c)| c.handle(method, path, body)))
}

/// Pfade der Connection-API mit und ohne Schrägstrich am Ende gleich behandeln (IS-05 verlangt beides). Die Routen
/// erwarten ihn — außer `bulk/{senders,receivers}`.
pub fn canonical_path(path: &str) -> std::borrow::Cow<'_, str> {
    let bare = path.split('?').next().unwrap_or(path);
    if bare != "/x-nmos/connection" && !bare.starts_with("/x-nmos/connection/") {
        return path.into();
    }
    let trimmed = bare.trim_end_matches('/');
    if trimmed.ends_with("/bulk/senders") || trimmed.ends_with("/bulk/receivers") {
        trimmed.to_string().into()
    } else {
        format!("{trimmed}/").into()
    }
}

/// IS-05-Connection-API-Versionen, die [`SenderConnection`] und
/// [`ReceiverConnection`] parallel bedienen (Nachtrag 189, Go-Pendant:
/// `nodes/mock/internal/connection::apiVersions`). v1.2.0 ist
/// wire-kompatibel zu v1.1.x (einzige inhaltliche Änderung: weitere
/// Transport-Typen ab v1.2 über das NMOS-"Transports"-Parameter-Register
/// statt fest in der Spec definiert) — deshalb dieselben Handler für
/// beide Versionspfade statt einer zweiten Implementierung.
const API_VERSIONS: [&str; 2] = ["v1.1", "v1.2"];

/// Schneidet `/x-nmos/connection/{version}/single/{kind}/{id}/` von `path`
/// ab, sofern `path` mit einer der [`API_VERSIONS`] beginnt — sonst
/// `None`. Ein abschließendes "/" im Rest wird zusätzlich entfernt (s.
/// [`SenderConnection::handle`]-Doc zum Trailing-Slash-Normalisieren).
fn strip_versioned_prefix<'a>(path: &'a str, kind: &str, id: &str) -> Option<&'a str> {
    for version in API_VERSIONS {
        let prefix = format!("/x-nmos/connection/{version}/single/{kind}/{id}/");
        if let Some(sub) = path.strip_prefix(&prefix) {
            return Some(sub.strip_suffix('/').unwrap_or(sub));
        }
    }
    None
}

/// Bedient die node-globalen Wurzel-Discovery-Pfade der IS-05-
/// Connection-API: `/x-nmos/connection/` (Versionsliste) sowie je
/// [`API_VERSIONS`]-Eintrag `.../v1.x/` (`["bulk/","single/"]`, exakt
/// gegen `connectionapi-base.json`/`examples/base-get-200.json`
/// geprüft — live an AMWA-`auto_connection_3` gefunden, Nachtrag 194:
/// `["single/"]` allein erfüllt das Schema nicht, `minItems: 2`) und
/// `.../v1.x/single/` (`["senders/","receivers/"]`, immer beide,
/// unabhängig davon ob dieser Node tatsächlich Sender+Receiver hat —
/// dieselbe RAML-Vorgabe, der auch das Go-Pendant folgt,
/// `nodes/mock/internal/connection/handler.go`). Anders als die
/// Sub-Ressourcen pro Sender/Receiver ([`SenderConnection::handle`]/
/// [`ReceiverConnection::handle`]) ist das node-global, nicht pro
/// Instanz, daher eine freie Funktion statt einer Methode — jeder Node
/// mit echten IS-05-Connections ruft sie zusätzlich in seinem
/// `extra_route` auf (Nachtrag 190: vorher fehlte dieser Pfad für ALLE
/// Rust-Nodes komplett, nicht erst seit v1.2 — der Go-Mock-Node hatte
/// nur die versionierten Wurzeln, nicht den nackten `/x-nmos/connection/`
/// selbst, s. docs/decisions.md). Kein Rust-Node implementiert die
/// `bulk/`-Endpoints selbst (nur der Go-Mock-Node, Nachtrag 193) — die
/// Discovery-Antwort muss trotzdem `bulk/` listen (RAML-Vorgabe), das
/// ist ein separater, hier nicht behobener Gap.
pub fn root_discovery(method: &str, path: &str) -> Option<(u16, &'static str, Vec<u8>)> {
    if method != "GET" {
        return None;
    }
    if path == "/x-nmos/connection/" {
        return Some((200, "application/json", br#"["v1.1/","v1.2/"]"#.to_vec()));
    }
    for version in API_VERSIONS {
        if path == format!("/x-nmos/connection/{version}/") {
            return Some((200, "application/json", br#"["bulk/","single/"]"#.to_vec()));
        }
        if path == format!("/x-nmos/connection/{version}/single/") {
            return Some((
                200,
                "application/json",
                br#"["senders/","receivers/"]"#.to_vec(),
            ));
        }
    }
    None
}

/// Bedient `GET /x-nmos/connection/{version}/single/{kind}/` — die
/// ID-Auflistung, die die RAML (`ConnectionAPI.raml`) getrennt vom
/// `single/`-Wurzel-Listing ([`root_discovery`]) vorsieht (Nachtrag 192:
/// vorher hatte KEIN Rust-Node das, nur der Go-Mock-Node
/// `nodes/mock/internal/connection/handler.go`). Node-global wie
/// [`root_discovery`], aber braucht die tatsächlichen IDs — deshalb eine
/// eigene Funktion statt Teil davon, jeder Node reicht seine eigene(n)
/// ID(s) durch (meist eine, bei Video+Audio-Receiver-Paaren wie
/// `omp-recorder`/`omp-capture-card`/`omp-pipeline-controller` zwei). Ein
/// leeres `ids` (z. B. `playout` ohne konfigurierten Sender) liefert
/// korrekt `[]`, nicht 404 — derselbe Node hat den Pfad ja, nur (noch)
/// keine Ressource darunter.
pub fn list_ids(
    method: &str,
    path: &str,
    kind: &str,
    ids: &[&str],
) -> Option<(u16, &'static str, Vec<u8>)> {
    if method != "GET" {
        return None;
    }
    for version in API_VERSIONS {
        if path == format!("/x-nmos/connection/{version}/single/{kind}/") {
            let listing: Vec<String> = ids.iter().map(|id| format!("{id}/")).collect();
            return Some((
                200,
                "application/json",
                serde_json::to_vec(&listing).unwrap_or_default(),
            ));
        }
    }
    None
}

/// Bedient `GET /x-nmos/connection/{version}/bulk/` (`["senders/",
/// "receivers/"]`, immer beide — dieselbe RAML-Vorgabe wie bei
/// `single/`) und `GET .../bulk/{senders,receivers}` (405, RAML:
/// "The API should actively return an HTTP 405 if a GET is called on
/// the endpoint"). Nachtrag 197: [`root_discovery`] listet `"bulk/"`
/// bereits seit Nachtrag 194 in der Versions-Wurzel, aber KEIN
/// Rust-Node implementierte `bulk/` bisher tatsächlich — eine echte
/// Diskrepanz zwischen Discovery-Antwort und Wirklichkeit, die dieser
/// Nachtrag schließt.
pub fn bulk_discovery(method: &str, path: &str) -> Option<(u16, &'static str, Vec<u8>)> {
    if method != "GET" {
        return None;
    }
    for version in API_VERSIONS {
        if path == format!("/x-nmos/connection/{version}/bulk/") {
            return Some((
                200,
                "application/json",
                br#"["senders/","receivers/"]"#.to_vec(),
            ));
        }
        for kind in ["senders", "receivers"] {
            if path == format!("/x-nmos/connection/{version}/bulk/{kind}") {
                return Some((
                    405,
                    "application/json",
                    br#"{"code":405,"error":"GET not allowed on bulk resources","debug":null}"#
                        .to_vec(),
                ));
            }
        }
    }
    None
}

/// CORS-Preflight für `bulk/{kind}` — s. [`SenderConnection::cors_methods`]
/// für die Begründung (live an AMWA-`auto_connection_5`/`6` gefunden, am
/// Go-Mock-Node-Pendant). `bulk/{kind}` erlaubt laut RAML nur `POST`.
pub fn bulk_cors_methods(path: &str, kind: &str) -> Option<Vec<&'static str>> {
    for version in API_VERSIONS {
        if path == format!("/x-nmos/connection/{version}/bulk/{kind}") {
            return Some(vec!["POST"]);
        }
    }
    None
}

/// Bedient `POST /x-nmos/connection/{version}/bulk/{kind}` — jeder
/// Rust-Node hat nur 1-2 eigene Sender-/Receiver-Instanzen, kein
/// dynamisches Repository wie der Go-Mock-Node (`nodes/mock/internal/
/// connection`), daher generisch über `patch_one` statt eines eigenen
/// Stores: `patch_one(id, params)` liefert `Some(status)`, wenn `id` zu
/// einer der eigenen Connections dieses Nodes gehört (ruft dann deren
/// `patch_staged` auf), sonst `None` (→ 404 für diesen Bulk-Eintrag,
/// dieselbe "kein Fehler, nur keine Ressource" Semantik wie
/// [`list_ids`] bei einem leeren `ids`). `error`/`debug` in der
/// `bulk-response-schema.json`-Antwort sind laut Schema optional
/// (`omitempty`-Äquivalent) — hier bewusst weggelassen, `id`+`code`
/// reichen zur Validierung.
pub fn bulk_patch(
    method: &str,
    path: &str,
    kind: &str,
    body: &[u8],
    patch_one: impl Fn(&str, &[u8]) -> Option<u16>,
) -> Option<(u16, &'static str, Vec<u8>)> {
    if method != "POST" {
        return None;
    }
    if !API_VERSIONS
        .iter()
        .any(|version| path == format!("/x-nmos/connection/{version}/bulk/{kind}"))
    {
        return None;
    }

    #[derive(Deserialize)]
    struct BulkItem {
        id: String,
        params: Value,
    }
    #[derive(Serialize)]
    struct BulkResult {
        id: String,
        code: u16,
    }

    let items: Vec<BulkItem> = match serde_json::from_slice(body) {
        Ok(v) => v,
        Err(_) => {
            return Some((
                400,
                "application/json",
                br#"{"code":400,"error":"invalid JSON body","debug":null}"#.to_vec(),
            ));
        }
    };

    let results: Vec<BulkResult> = items
        .into_iter()
        .map(|item| {
            let params = serde_json::to_vec(&item.params).unwrap_or_default();
            let code = patch_one(&item.id, &params).unwrap_or(404);
            BulkResult { id: item.id, code }
        })
        .collect();
    Some((
        200,
        "application/json",
        serde_json::to_vec(&results).unwrap_or_default(),
    ))
}

/// Eine Transport-Parameter-"Leg" eines Senders (`sender_transport_params_
/// rtp.json`) — hier immer genau ein Element (keine 2022-7-Redundanz).
#[derive(Debug, Clone, Serialize, Deserialize, Default)]
pub struct TransportParams {
    pub destination_ip: Option<String>,
    pub destination_port: Option<u16>,
    pub rtp_enabled: bool,
}

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
pub struct Activation {
    pub mode: Option<String>,
    pub requested_time: Option<String>,
    #[serde(default)]
    pub activation_time: Option<String>,
}

/// `staged`/`active`-Repräsentation eines Senders
/// (`sender-stage-schema.json`). `transport_params` ist seit BCP-007-03
/// generisches JSON (wie schon immer bei [`ReceiverResource`]) statt des
/// früher fest RTP-geformten [`TransportParams`] — das Leg-Format hängt
/// vom gewählten Transport ab (RTP vs. MXL, s. [`default_leg`]), ein
/// einzelner Rust-Typ könnte das nicht beide korrekt abbilden.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct SenderResource {
    pub receiver_id: Option<String>,
    pub master_enable: bool,
    pub activation: Activation,
    pub transport_params: Vec<Value>,
}

// ---- Staging und Aktivierung (IS-05), gemeinsam für Sender und Empfänger ----

/// `staged` und `active` eines Senders oder Receivers als JSON; `generation` entwertet eine abgebrochene geplante Aktivierung.
struct Stage {
    staged: Value,
    active: Value,
    generation: u64,
    pending: bool,
}

impl Stage {
    fn new(resource: Value) -> Arc<Mutex<Stage>> {
        Arc::new(Mutex::new(Stage { staged: resource.clone(), active: resource, generation: 0, pending: false }))
    }
}

/// Was nach dem Übernehmen nach `active` mit der neuen Ressource passiert (Node-Steuerung).
type ApplyFn = Arc<dyn Fn(&Value) + Send + Sync>;

struct PatchRules {
    transport_urn: &'static str,
    is_sender: bool,
}

fn reply(status: u16, body: &Value) -> (u16, &'static str, Vec<u8>) {
    (status, "application/json", serde_json::to_vec(body).unwrap_or_default())
}

fn nmos_error(status: u16, message: &str) -> (u16, &'static str, Vec<u8>) {
    reply(status, &serde_json::json!({"code": status, "error": message, "debug": null}))
}

/// Jetzt als TAI-Zeit (`Sekunden:Nanosekunden`, IS-05): UTC + 37 Schaltsekunden.
fn tai_now() -> Duration {
    SystemTime::now().duration_since(UNIX_EPOCH).unwrap_or_default() + Duration::from_secs(37)
}

fn tai_text(t: Duration) -> String {
    format!("{}:{}", t.as_secs(), t.subsec_nanos())
}

fn parse_tai(s: &str) -> Option<Duration> {
    let (secs, nanos) = s.split_once(':')?;
    let nanos: u32 = nanos.parse().ok()?;
    (nanos < 1_000_000_000).then_some(())?;
    Some(Duration::new(secs.parse().ok()?, nanos))
}

fn no_activation() -> Value {
    serde_json::json!({"mode": null, "requested_time": null, "activation_time": null})
}

/// Erlaubte Namen in einem Transport-Leg; alles andere weist ein PATCH mit 400 ab.
fn leg_key_allowed(transport_urn: &str, key: &str) -> bool {
    if transport_urn == TRANSPORT_MXL {
        return key == "mxl_domain_id" || key == "mxl_flow_id";
    }
    key.starts_with("ext_")
        || ["destination_ip", "source_port"].contains(&key)
        || unconstrained_rtp_leg().get(key).is_some()
}

/// Prüft den PATCH-Body gegen die Struktur aus IS-05 und übernimmt ihn in eine Kopie von `staged`.
fn merged(staged: &Value, patch: &Value, rules: &PatchRules) -> Result<Value, &'static str> {
    let body = patch.as_object().ok_or("body must be an object")?;
    let peer = if rules.is_sender { "receiver_id" } else { "sender_id" };
    let mut next = staged.clone();
    for (key, value) in body {
        match key.as_str() {
            k if k == peer => {
                if !(value.is_null() || value.is_string()) {
                    return Err("id must be a string or null");
                }
                next[k] = value.clone();
            }
            "master_enable" => {
                if !value.is_boolean() {
                    return Err("master_enable must be a boolean");
                }
                next["master_enable"] = value.clone();
            }
            "activation" => {
                let a = value.as_object().ok_or("activation must be an object")?;
                if a.keys().any(|k| !["mode", "requested_time", "activation_time"].contains(&k.as_str())) {
                    return Err("unknown field in activation");
                }
            }
            "transport_file" if !rules.is_sender => {
                let f = value.as_object().ok_or("transport_file must be an object")?;
                if f.iter().any(|(k, v)| !["data", "type"].contains(&k.as_str()) || !(v.is_null() || v.is_string())) {
                    return Err("invalid transport_file");
                }
                for (k, v) in f {
                    next["transport_file"][k] = v.clone();
                }
            }
            "transport_params" => {
                let legs = value.as_array().ok_or("transport_params must be an array")?;
                if legs.len() > 1 {
                    return Err("this resource has one leg");
                }
                if let Some(first) = legs.first() {
                    let fields = first.as_object().ok_or("leg must be an object")?;
                    if fields.keys().any(|k| !leg_key_allowed(rules.transport_urn, k)) {
                        return Err("unknown transport parameter");
                    }
                    if let Some(leg) = next.pointer_mut("/transport_params/0") {
                        merge_leg(leg, first, rules.transport_urn, rules.is_sender).map_err(|()| "invalid transport_params for this transport")?;
                    }
                }
            }
            _ => return Err("unknown field"),
        }
    }
    Ok(next)
}

/// `staged` nach `active` übernehmen und der Node-Steuerung melden.
fn activate(stage: &mut Stage, mode: &str, requested: Value, apply: &ApplyFn) -> Value {
    let done = serde_json::json!({"mode": mode, "requested_time": requested, "activation_time": tai_text(tai_now())});
    stage.pending = false;
    stage.staged["activation"] = no_activation();
    stage.active = stage.staged.clone();
    stage.active["activation"] = done;
    apply(&stage.active);
    stage.active.clone()
}

/// PATCH auf `.../staged`: ohne Aktivierung nur vormerken, sofort (200) oder geplant (202, bis dahin gesperrt).
fn patch_stage(stage: &Arc<Mutex<Stage>>, body: &[u8], rules: PatchRules, apply: ApplyFn) -> (u16, &'static str, Vec<u8>) {
    let Ok(patch) = serde_json::from_slice::<Value>(body) else {
        return nmos_error(400, "invalid JSON body");
    };
    let mut s = stage.lock().expect("lock poisoned");
    let activation = patch.get("activation");
    let cancels = activation.and_then(|a| a.get("mode")).is_some_and(Value::is_null);
    if s.pending && !cancels {
        return nmos_error(423, "a scheduled activation is pending");
    }
    let mode = match activation.and_then(|a| a.get("mode")) {
        None | Some(Value::Null) => None,
        Some(Value::String(m)) if ["activate_immediate", "activate_scheduled_relative", "activate_scheduled_absolute"].contains(&m.as_str()) => Some(m.clone()),
        Some(_) => return nmos_error(400, "unknown activation mode"),
    };
    let requested = activation.and_then(|a| a.get("requested_time")).and_then(Value::as_str);
    let offset = match mode.as_deref() {
        Some("activate_immediate") | None => None,
        Some(_) => match requested.and_then(parse_tai) {
            Some(t) => Some(t),
            None => return nmos_error(400, "requested_time must be seconds:nanoseconds"),
        },
    };
    let next = match merged(&s.staged, &patch, &rules) {
        Ok(next) => next,
        Err(message) => return nmos_error(400, message),
    };
    s.staged = next;
    if cancels {
        s.generation += 1;
        s.pending = false;
        s.staged["activation"] = no_activation();
    }
    match mode.as_deref() {
        None => reply(200, &s.staged),
        Some("activate_immediate") => {
            let active = activate(&mut s, "activate_immediate", Value::Null, &apply);
            reply(200, &active)
        }
        Some(mode) => {
            let at = offset.unwrap_or_default();
            let relative = mode == "activate_scheduled_relative";
            let target = if relative { tai_now() + at } else { at };
            s.generation += 1;
            s.pending = true;
            s.staged["activation"] = serde_json::json!({"mode": mode, "requested_time": requested, "activation_time": tai_text(target)});
            let (generation, mode, requested) = (s.generation, mode.to_string(), requested.map(str::to_string));
            let response = s.staged.clone();
            drop(s);
            let stage = stage.clone();
            std::thread::spawn(move || {
                std::thread::sleep(target.saturating_sub(tai_now()));
                let mut s = stage.lock().expect("lock poisoned");
                if s.pending && s.generation == generation {
                    activate(&mut s, &mode, requested.map(Value::String).unwrap_or(Value::Null), &apply);
                }
            });
            reply(202, &response)
        }
    }
}

/// Reagiert auf Zustandsänderungen einer IS-05-Sender-Connection (z. B.
/// die RTP-Ausgabe des Playout-Node über `omp-mediaio`). Node-spezifisch,
/// eine Implementierung pro Sender.
pub trait SenderControl: Send + Sync + 'static {
    fn apply(&self, resource: &SenderResource);
}

/// Baut die SDP für `.../transportfile` aus dem aktuellen Zustand.
pub trait SenderSdp: Send + Sync + 'static {
    fn sdp(&self, resource: &SenderResource) -> String;
}

/// Verbindet einen `SenderControl` (wirkt die PATCHes tatsächlich aus)
/// mit einem `SenderSdp` (beschreibt den aktuellen Zustand als SDP) und
/// verwaltet den staged/active-Zustand dazwischen.
pub struct SenderConnection<C, S> {
    sender_id: String,
    control: Arc<C>,
    sdp: S,
    state: Arc<Mutex<Stage>>,
    /// `transporttype/`-Antwort — Default MXL (die meisten Sender dieses
    /// Projekts sind Zero-Copy-MXL-Sender), per [`Self::with_transport`]
    /// überschreibbar für die wenigen echten RTP-Sender (z. B. `playout`,
    /// `UMSETZUNG.md` C3).
    transport_urn: &'static str,
}

impl<C: SenderControl, S: SenderSdp> SenderConnection<C, S> {
    pub fn new(sender_id: impl Into<String>, control: C, sdp: S) -> Self {
        let transport_urn = TRANSPORT_MXL;
        SenderConnection {
            sender_id: sender_id.into(),
            control: Arc::new(control),
            sdp,
            state: Stage::new(to_value(&SenderResource {
                receiver_id: None,
                master_enable: false,
                activation: Activation::default(),
                transport_params: vec![default_leg(transport_urn, true)],
            })),
            transport_urn,
        }
    }

    /// Für Sender, die schon beim Anlegen senden: `master_enable` in `staged` und `active` auf `true`.
    fn set_initially_enabled(&self) {
        let mut stage = self.state.lock().expect("lock poisoned");
        stage.staged["master_enable"] = Value::Bool(true);
        stage.active["master_enable"] = Value::Bool(true);
    }

    /// Die Sender-ID — für `single/senders/`-Listing (Nachtrag 192,
    /// [`list_ids`]), das node-global ist und deshalb nicht selbst auf
    /// `sender_id` zugreifen kann.
    pub fn id(&self) -> &str {
        &self.sender_id
    }

    /// Überschreibt die `transporttype/`-Antwort (Default: MXL, s.
    /// [`Self::transport_urn`]-Doc) — für Sender, deren tatsächlicher
    /// Transport nicht MXL ist (z. B. `is04::TRANSPORT_RTP`). Prüft gegen
    /// [`crate::transports::TRANSPORTS`] (Nachtrag 190) — ein Tippfehler
    /// hier fällt so beim Node-Start auf, nicht erst beim nächsten
    /// AMWA-Testlauf.
    pub fn with_transport(mut self, transport_urn: &'static str) -> Self {
        assert!(
            crate::transports::is_known_transport(transport_urn),
            "unbekannter Transport-Typ: {transport_urn}"
        );
        self.transport_urn = transport_urn;
        // Der Default-Leg hängt vom Transport ab (RTP- vs. MXL-Feldnamen,
        // s. `default_leg`-Doc) — ohne diesen Reset behielte ein
        // `with_transport`-Aufruf nach `new()` (Default MXL) fälschlich
        // den MXL-Leg, obwohl `transporttype/` schon RTP meldet (oder
        // umgekehrt).
        reset_leg(&self.state, default_leg(transport_urn, true));
        self
    }

    /// Bearbeitet eine Anfrage, falls `path` zu diesem Sender gehört —
    /// `None`, wenn `path` keinen der Endpunkte dieses Senders trifft
    /// (Aufrufer versucht dann andere Routen/liefert 404).
    pub fn handle(
        &self,
        method: &str,
        path: &str,
        body: &[u8],
    ) -> Option<(u16, &'static str, Vec<u8>)> {
        // Leaf-Ressourcen (staged/active/constraints/transporttype/
        // transportfile) sind sowohl mit als auch ohne abschließendes "/"
        // erreichbar — das AMWA-IS-05-01-Testing-Tool ruft beide Formen ab
        // (am echten Tool-Lauf beobachtet, `UMSETZUNG.md` D9). Ohne dieses
        // Normalisieren würde ein trailing "/" hier nicht matchen und
        // stattdessen `None` liefern (Aufrufer würde dann fälschlich 404
        // liefern) — anders als beim Go-Pendant (`nodes/mock`, dessen
        // `net/http`-Mux ein "/"-Teilbaummuster hätte, das denselben Fehler
        // aber in die andere Richtung machte: falscher Treffer statt keinem,
        // dort separat gefixt, docs/decisions.md D9). Prüft seit Nachtrag
        // 189 alle `API_VERSIONS`, nicht mehr nur v1.1.
        let sub = strip_versioned_prefix(path, "senders", &self.sender_id)?;

        match (method, sub) {
            ("GET", "active") if self.transport_urn == TRANSPORT_MXL => {
                let resource = self.state.lock().expect("lock poisoned").active.clone();
                let flow = SENDER_FLOWS.lock().expect("lock poisoned").iter().find(|(id, _)| *id == self.sender_id).map(|(_, f)| f.clone());
                Some((200, "application/json", resolve_active(resource, flow, true)))
            }
            ("GET", "staged") => Some(reply(200, &self.state.lock().expect("lock poisoned").staged)),
            ("GET", "active") => Some(reply(200, &self.state.lock().expect("lock poisoned").active)),
            ("PATCH", "staged") => Some(self.patch_staged(body)),
            ("GET", "transportfile") if self.transport_urn == TRANSPORT_MXL => {
                Some((404, "application/json", br#"{"code":404,"error":"MXL senders have no transport file","debug":null}"#.to_vec()))
            }
            ("GET", "transportfile") => {
                let active = self.state.lock().expect("lock poisoned").active.clone();
                let resource: SenderResource = serde_json::from_value(active).ok()?;
                Some((200, "application/sdp", self.sdp.sdp(&resource).into_bytes()))
            }
            ("GET", "") => Some((
                200,
                "application/json",
                br#"["constraints/","staged/","active/","transportfile/","transporttype/"]"#
                    .to_vec(),
            )),
            ("GET", "constraints") => Some((
                200,
                "application/json",
                constraints_response(self.transport_urn, true),
            )),
            ("GET", "transporttype") => Some((
                200,
                "application/json",
                transport_type_response(self.transport_urn),
            )),
            _ => None,
        }
    }

    /// CORS-Preflight für `.../staged` — Nachtrag 197: live an
    /// AMWA-`auto_connection_20` gefunden (am Go-Mock-Node-Pendant,
    /// Nachtrag 194), derselbe Bugtyp gilt hier: ohne expliziten
    /// OPTIONS-Handler liefert ein nur-GET/PATCH-Pfad automatisch 405
    /// statt der von der RAML geforderten 200/403. `None`, wenn `path`
    /// nicht zu diesem Sender gehört.
    pub fn cors_methods(&self, path: &str) -> Option<Vec<&'static str>> {
        let sub = strip_versioned_prefix(path, "senders", &self.sender_id)?;
        (sub == "staged").then(|| vec!["GET", "PATCH"])
    }

    /// Wendet einen PATCH-Body auf `staged` an — `pub` seit Nachtrag 197
    /// (vorher privat, nur von [`Self::handle`] genutzt), damit
    /// `bulk_patch` denselben Codepfad für `POST .../bulk/senders`
    /// wiederverwenden kann statt einer zweiten PATCH-Implementierung.
    pub fn patch_staged(&self, body: &[u8]) -> (u16, &'static str, Vec<u8>) {
        if self.transport_urn == TRANSPORT_MXL && flow_id_taken(&self.sender_id, body, std::env::var("OMP_MXL_DOMAIN").ok().as_deref()) {
            return nmos_error(400, "mxl_flow_id is already used by another flow in this domain");
        }
        let control = self.control.clone();
        let apply: ApplyFn = Arc::new(move |active| {
            if let Ok(resource) = serde_json::from_value::<SenderResource>(active.clone()) {
                control.apply(&resource);
            }
        });
        patch_stage(&self.state, body, PatchRules { transport_urn: self.transport_urn, is_sender: true }, apply)
    }
}

/// `transport_file` eines Receivers (`receiver-response-schema.json`) —
/// OMP-Nodes routen keine echten Transport-Files, daher immer `null`/`null`
/// (gleiche Vereinfachung wie im Go-Pendant, `nodes/mock/internal/
/// connection/receiver.go`).
#[derive(Debug, Clone, Serialize, Deserialize, Default)]
pub struct ReceiverTransportFile {
    pub data: Option<String>,
    #[serde(rename = "type")]
    pub media_type: Option<String>,
}

/// `staged`/`active`-Repräsentation eines Receivers
/// (`receiver-stage-schema.json`). Wie bei [`SenderResource`] keine
/// getrennte staged/active-Zustandsführung (`UMSETZUNG.md` C6) — der
/// Flow-Editor (B3) PATCHt ohnehin immer mit
/// `activation.mode=activate_immediate` (`orchestrator/internal/is05/
/// client.go`), eine Staging-Zwischenstufe hätte keinen Aufrufer.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ReceiverResource {
    pub sender_id: Option<String>,
    pub master_enable: bool,
    pub activation: Activation,
    pub transport_file: ReceiverTransportFile,
    pub transport_params: Vec<Value>,
}

impl ReceiverResource {
    /// MXL-Flow-ID aus den IS-05-Transportparametern (BCP-007-03 `mxl_flow_id`). Maßgeblich für das Öffnen des Flows: die
    /// NMOS-Flow-ID des Senders (IS-04) muss bei fremden Nodes nicht mit der MXL-Flow-ID übereinstimmen. `None`, wenn nichts
    /// Brauchbares drinsteht (leer, `null`, `auto`); dann bleibt nur die NMOS-Flow-ID des Senders als Ersatz.
    pub fn mxl_flow_id(&self) -> Option<String> {
        self.transport_params
            .iter()
            .filter_map(|p| p.get("mxl_flow_id").and_then(Value::as_str))
            .map(str::trim)
            .find(|id| !id.is_empty() && *id != "auto")
            .map(str::to_string)
    }
}

/// Reagiert auf Zustandsänderungen einer IS-05-Receiver-Connection (z. B.
/// `omp-viewer`s Quellwahl, `UMSETZUNG.md` C6: `sender_id` auflösen und die
/// Pipeline neu aufbauen). Node-spezifisch, eine Implementierung pro
/// Receiver.
pub trait ReceiverControl: Send + Sync + 'static {
    fn apply(&self, resource: &ReceiverResource);
}

/// Rust-Pendant zu `nodes/mock/internal/connection.ReceiverStore`+`Handler`
/// (Go) für genau einen Receiver pro Instanz — analog zu
/// [`SenderConnection`], aber ohne SDP-Endpoint (Receiver haben keinen
/// `/transportfile`).
pub struct ReceiverConnection<C> {
    receiver_id: String,
    control: Arc<C>,
    state: Arc<Mutex<Stage>>,
    /// s. `SenderConnection::transport_urn`-Doc — identisches Default/
    /// Override-Muster.
    transport_urn: &'static str,
}

/// Aktivzustand aller `ReceiverConnection`s dieses Prozesses (Receiver-ID → hat Quelle und ist eingeschaltet).
static RECEIVER_ACTIVE: std::sync::Mutex<Vec<(String, bool)>> = std::sync::Mutex::new(Vec::new());

fn note_receiver_active(id: &str, active: bool) {
    let mut v = RECEIVER_ACTIVE.lock().expect("lock poisoned");
    match v.iter_mut().find(|(i, _)| i == id) {
        Some(e) => e.1 = active,
        None => v.push((id.to_string(), active)),
    }
}

/// Ob dieser Prozess IS-05-Receiver führt und keiner davon eine Quelle hat. Ein reiner Empfänger (z. B. Viewer, Monitor,
/// Recorder) ohne Verbindung hat nichts zu liefern — „Bereitschaft“ ist dann kein Fehlzustand (`node::heartbeat_loop`).
pub fn receivers_all_idle() -> bool {
    let v = RECEIVER_ACTIVE.lock().expect("lock poisoned");
    !v.is_empty() && v.iter().all(|(_, active)| !active)
}

impl<C: ReceiverControl> ReceiverConnection<C> {
    pub fn new(receiver_id: impl Into<String>, control: C) -> Self {
        let transport_urn = TRANSPORT_MXL;
        let receiver_id = receiver_id.into();
        note_receiver_active(&receiver_id, false);
        ReceiverConnection {
            receiver_id,
            control: Arc::new(control),
            state: Stage::new(to_value(&ReceiverResource {
                sender_id: None,
                master_enable: false,
                activation: Activation::default(),
                transport_file: ReceiverTransportFile::default(),
                transport_params: vec![default_leg(transport_urn, false)],
            })),
            transport_urn,
        }
    }

    /// Die Receiver-ID — für `single/receivers/`-Listing (Nachtrag 192,
    /// [`list_ids`]), das node-global ist und deshalb nicht selbst auf
    /// `receiver_id` zugreifen kann.
    pub fn id(&self) -> &str {
        &self.receiver_id
    }

    /// s. [`SenderConnection::with_transport`].
    pub fn with_transport(mut self, transport_urn: &'static str) -> Self {
        assert!(
            crate::transports::is_known_transport(transport_urn),
            "unbekannter Transport-Typ: {transport_urn}"
        );
        self.transport_urn = transport_urn;
        reset_leg(&self.state, default_leg(transport_urn, false));
        self
    }

    /// Bearbeitet eine Anfrage, falls `path` zu diesem Receiver gehört —
    /// `None`, wenn `path` keinen der Endpunkte dieses Receivers trifft.
    pub fn handle(
        &self,
        method: &str,
        path: &str,
        body: &[u8],
    ) -> Option<(u16, &'static str, Vec<u8>)> {
        // Leaf-Ressourcen (staged/active/constraints/transporttype/
        // transportfile) sind sowohl mit als auch ohne abschließendes "/"
        // erreichbar — das AMWA-IS-05-01-Testing-Tool ruft beide Formen ab
        // (am echten Tool-Lauf beobachtet, `UMSETZUNG.md` D9). Ohne dieses
        // Normalisieren würde ein trailing "/" hier nicht matchen und
        // stattdessen `None` liefern (Aufrufer würde dann fälschlich 404
        // liefern) — anders als beim Go-Pendant (`nodes/mock`, dessen
        // `net/http`-Mux ein "/"-Teilbaummuster hätte, das denselben Fehler
        // aber in die andere Richtung machte: falscher Treffer statt keinem,
        // dort separat gefixt, docs/decisions.md D9). Prüft seit Nachtrag
        // 189 alle `API_VERSIONS`, nicht mehr nur v1.1.
        let sub = strip_versioned_prefix(path, "receivers", &self.receiver_id)?;

        match (method, sub) {
            ("GET", "active") if self.transport_urn == TRANSPORT_MXL => {
                let resource = self.state.lock().expect("lock poisoned").active.clone();
                let flow = None;
                Some((200, "application/json", resolve_active(resource, flow, false)))
            }
            ("GET", "staged") => Some(reply(200, &self.state.lock().expect("lock poisoned").staged)),
            ("GET", "active") => Some(reply(200, &self.state.lock().expect("lock poisoned").active)),
            ("PATCH", "staged") => Some(self.patch_staged(body)),
            ("GET", "") => Some((
                200,
                "application/json",
                br#"["constraints/","staged/","active/","transporttype/"]"#.to_vec(),
            )),
            ("GET", "constraints") => Some((
                200,
                "application/json",
                constraints_response(self.transport_urn, false),
            )),
            ("GET", "transporttype") => Some((
                200,
                "application/json",
                transport_type_response(self.transport_urn),
            )),
            _ => None,
        }
    }

    /// s. [`SenderConnection::cors_methods`].
    pub fn cors_methods(&self, path: &str) -> Option<Vec<&'static str>> {
        let sub = strip_versioned_prefix(path, "receivers", &self.receiver_id)?;
        (sub == "staged").then(|| vec!["GET", "PATCH"])
    }

    /// s. [`SenderConnection::patch_staged`].
    pub fn patch_staged(&self, body: &[u8]) -> (u16, &'static str, Vec<u8>) {
        let control = self.control.clone();
        let id = self.receiver_id.clone();
        let apply: ApplyFn = Arc::new(move |active| {
            if let Ok(resource) = serde_json::from_value::<ReceiverResource>(active.clone()) {
                note_receiver_active(&id, resource.sender_id.is_some() && resource.master_enable);
                control.apply(&resource);
            }
        });
        patch_stage(&self.state, body, PatchRules { transport_urn: self.transport_urn, is_sender: false }, apply)
    }
}

#[cfg(test)]
mod tests {
    fn route(method: &str, path: &str, body: &[u8]) -> Option<(u16, &'static str, Vec<u8>)> {
        default_route(method, path, body, &|_, _| Some(200))
    }

    struct Seen(std::sync::Arc<std::sync::Mutex<Vec<bool>>>);
    impl ReceiverControl for Seen {
        fn apply(&self, r: &ReceiverResource) {
            self.0.lock().unwrap().push(r.master_enable);
        }
    }

    #[test]
    fn activation_rules_of_is05() {
        let seen = std::sync::Arc::new(std::sync::Mutex::new(Vec::new()));
        let c = ReceiverConnection::new("act-1", Seen(seen.clone()));
        let base = "/x-nmos/connection/v1.2/single/receivers/act-1";
        let patch = |body: &str| {
            let (status, _, out) = c.handle("PATCH", &format!("{base}/staged"), body.as_bytes()).unwrap();
            (status, serde_json::from_slice::<Value>(&out).unwrap())
        };
        let get = |leaf: &str| serde_json::from_slice::<Value>(&c.handle("GET", &format!("{base}/{leaf}"), b"").unwrap().2).unwrap();

        // Ohne Aktivierung wird nur vorgemerkt.
        let (status, body) = patch(r#"{"master_enable":true}"#);
        assert_eq!((status, &body["activation"]["activation_time"]), (200, &Value::Null));
        assert_eq!(get("active")["master_enable"], false);
        assert!(seen.lock().unwrap().is_empty());

        // Sofort: Antwort und active tragen die Zeit, staged ist wieder frei.
        let (status, body) = patch(r#"{"activation":{"mode":"activate_immediate"}}"#);
        assert_eq!(status, 200);
        assert!(body["activation"]["activation_time"].as_str().is_some_and(|t| t.contains(':')));
        assert_eq!(get("active")["master_enable"], true);
        assert_eq!(get("staged")["activation"]["mode"], Value::Null);

        // Geplant: 202, bis zur Zeit gesperrt, dann übernommen.
        let (status, body) = patch(r#"{"master_enable":false,"activation":{"mode":"activate_scheduled_relative","requested_time":"0:200000000"}}"#);
        assert_eq!(status, 202);
        assert!(body["activation"]["activation_time"].is_string());
        assert_eq!(patch(r#"{"master_enable":true}"#).0, 423);
        assert_eq!(get("active")["master_enable"], true);
        std::thread::sleep(std::time::Duration::from_millis(600));
        assert_eq!(get("active")["master_enable"], false);
        assert_eq!(seen.lock().unwrap().as_slice(), [true, false]);

        // Abbrechen: die geplante Aktivierung wirkt nicht mehr.
        assert_eq!(patch(r#"{"master_enable":true,"activation":{"mode":"activate_scheduled_relative","requested_time":"0:200000000"}}"#).0, 202);
        assert_eq!(patch(r#"{"activation":{"mode":null}}"#).0, 200);
        std::thread::sleep(std::time::Duration::from_millis(600));
        assert_eq!(get("active")["master_enable"], false);

        // Falsche Eingaben ändern nichts.
        for bad in [r#"{"bad":"data"}"#, r#"[]"#, r#"{"master_enable":"yes"}"#, r#"{"transport_params":[{"nope":1}]}"#, r#"{"activation":{"mode":"jetzt"}}"#, r#"{"activation":{"mode":"activate_scheduled_absolute"}}"#, "{"] {
            assert_eq!(patch(bad).0, 400, "{bad}");
        }
    }

    #[test]
    fn connection_paths_work_with_and_without_slash() {
        assert_eq!(canonical_path("/x-nmos/connection"), "/x-nmos/connection/");
        assert_eq!(canonical_path("/x-nmos/connection/v1.2/single"), "/x-nmos/connection/v1.2/single/");
        assert_eq!(canonical_path("/x-nmos/connection/v1.2/bulk/senders/"), "/x-nmos/connection/v1.2/bulk/senders");
        assert_eq!(canonical_path("/params/x"), "/params/x");
        let _c = ReceiverConnection::new("only-recv", Seen(Default::default()));
        // Reiner Empfänger-Node: Auffindbarkeit kommt aus der Standard-Route.
        assert_eq!(route("GET", "/x-nmos/connection/v1.2/", b"").unwrap().0, 200);
        assert!(String::from_utf8(route("GET", "/x-nmos/connection/v1.2/single/receivers/", b"").unwrap().2).unwrap().contains("only-recv/"));
        assert_eq!(route("GET", "/x-nmos/connection/v1.2/bulk/receivers", b"").unwrap().0, 405);
        let (status, _, body) = route("POST", "/x-nmos/connection/v1.2/bulk/receivers", br#"[{"id":"only-recv","params":{}}]"#).unwrap();
        assert_eq!((status, serde_json::from_slice::<Value>(&body).unwrap()[0]["code"].as_u64()), (200, Some(200)));
    }

    fn resource_with(params: Vec<Value>) -> ReceiverResource {
        ReceiverResource {
            sender_id: Some("s".into()),
            master_enable: true,
            activation: Activation::default(),
            transport_file: ReceiverTransportFile { data: None, media_type: None },
            transport_params: params,
        }
    }

    #[test]
    fn mxl_flow_id_comes_from_transport_params_not_nmos_flow() {
        let r = resource_with(vec![serde_json::json!({"mxl_domain_id": "d", "mxl_flow_id": " 83cd710c-d42e-5bf1-aec4-ffb92cefebea "})]);
        assert_eq!(r.mxl_flow_id().as_deref(), Some("83cd710c-d42e-5bf1-aec4-ffb92cefebea"));
        for leer in [serde_json::json!({"mxl_flow_id": null}), serde_json::json!({"mxl_flow_id": ""}), serde_json::json!({"mxl_flow_id": "auto"}), serde_json::json!({})] {
            assert_eq!(resource_with(vec![leer]).mxl_flow_id(), None, "nichts Brauchbares → Ersatz durch die NMOS-ID");
        }
        assert_eq!(resource_with(vec![]).mxl_flow_id(), None);
    }

    use super::*;
    use crate::is04::TRANSPORT_RTP;

    struct NoopSenderControl;
    impl SenderControl for NoopSenderControl {
        fn apply(&self, _resource: &SenderResource) {}
    }

    struct NoopSenderSdp;
    impl SenderSdp for NoopSenderSdp {
        fn sdp(&self, _resource: &SenderResource) -> String {
            String::new()
        }
    }

    struct NoopReceiverControl;
    impl ReceiverControl for NoopReceiverControl {
        fn apply(&self, _resource: &ReceiverResource) {}
    }

    fn body_str(resp: Option<(u16, &'static str, Vec<u8>)>) -> (u16, String) {
        let (status, _content_type, body) = resp.expect("route matched");
        (status, String::from_utf8(body).expect("valid utf-8"))
    }

    /// D9: Basis-Discovery-Pfade, an denen AMWA IS-05-01 vorher mit 0
    /// ausgeführten Tests abbrach (docs/decisions.md 2026-07-13).
    #[test]
    fn sender_base_discovery_routes() {
        let conn = SenderConnection::new("sender-1", NoopSenderControl, NoopSenderSdp)
            .with_transport(TRANSPORT_RTP);

        let (status, body) = body_str(conn.handle(
            "GET",
            "/x-nmos/connection/v1.1/single/senders/sender-1/",
            b"",
        ));
        assert_eq!(status, 200);
        assert_eq!(
            body,
            r#"["constraints/","staged/","active/","transportfile/","transporttype/"]"#
        );

        let (status, body) = body_str(conn.handle(
            "GET",
            "/x-nmos/connection/v1.1/single/senders/sender-1/transporttype",
            b"",
        ));
        assert_eq!(status, 200);
        assert_eq!(body, r#""urn:x-nmos:transport:rtp""#);

        let (status, body) = body_str(conn.handle(
            "GET",
            "/x-nmos/connection/v1.1/single/senders/sender-1/constraints",
            b"",
        ));
        assert_eq!(status, 200);
        let parsed: Vec<Value> = serde_json::from_str(&body).unwrap();
        assert_eq!(parsed.len(), 1);
        assert!(parsed[0].get("rtp_enabled").is_some());
    }

    #[test]
    fn sender_default_transport_is_mxl() {
        let conn = SenderConnection::new("sender-1", NoopSenderControl, NoopSenderSdp);
        let (_, body) = body_str(conn.handle(
            "GET",
            "/x-nmos/connection/v1.1/single/senders/sender-1/transporttype",
            b"",
        ));
        assert_eq!(body, r#""urn:x-nmos:transport:mxl""#);
    }

    /// BCP-007-03 v1.0.0: `mxl_domain_id`/`mxl_flow_id` statt der früher
    /// (fälschlich) immer RTP-geformten `transport_params` — "auto" ist
    /// hier der von der Spec vorgesehene Default für einen Sender mit
    /// genau einem fest zugeordneten Flow, kein Platzhalter.
    #[test]
    fn sender_mxl_default_transport_params_are_bcp_007_03_shaped() {
        let conn = SenderConnection::new("sender-1", NoopSenderControl, NoopSenderSdp);
        let (_, body) = body_str(conn.handle(
            "GET",
            "/x-nmos/connection/v1.1/single/senders/sender-1/staged",
            b"",
        ));
        let parsed: Value = serde_json::from_str(&body).unwrap();
        assert_eq!(
            parsed["transport_params"][0],
            serde_json::json!({"mxl_domain_id": "auto", "mxl_flow_id": "auto"})
        );
    }

    /// s. `sender_mxl_default_transport_params_are_bcp_007_03_shaped` —
    /// Constraints-Pendant, muss die MXL-Property-Namen listen statt der
    /// RTP-Legs.
    #[test]
    fn sender_mxl_constraints_are_bcp_007_03_shaped() {
        let conn = SenderConnection::new("sender-1", NoopSenderControl, NoopSenderSdp);
        let (_, body) = body_str(conn.handle(
            "GET",
            "/x-nmos/connection/v1.1/single/senders/sender-1/constraints",
            b"",
        ));
        let parsed: Vec<Value> = serde_json::from_str(&body).unwrap();
        assert_eq!(
            parsed[0],
            serde_json::json!({"mxl_domain_id": {}, "mxl_flow_id": {}})
        );
    }

    /// Ein Controller darf einem MXL-Sender einen konkreten Flow/Domain
    /// zuweisen (z. B. bei mehreren Flows pro Sender in einer künftigen
    /// Erweiterung) — der PATCH muss ankommen, nicht nur der `"auto"`-
    /// Default.
    #[test]
    fn sender_mxl_transport_params_patch_is_applied() {
        let conn = SenderConnection::new("sender-1", NoopSenderControl, NoopSenderSdp);
        let patch =
            br#"{"transport_params":[{"mxl_flow_id":"550e8400-e29b-41d4-a716-446655440000"}]}"#;
        let (status, body) = body_str(conn.handle(
            "PATCH",
            "/x-nmos/connection/v1.1/single/senders/sender-1/staged",
            patch,
        ));
        assert_eq!(status, 200);
        let parsed: Value = serde_json::from_str(&body).unwrap();
        assert_eq!(
            parsed["transport_params"][0]["mxl_flow_id"],
            "550e8400-e29b-41d4-a716-446655440000"
        );
        // mxl_domain_id blieb unberührt vom Patch (Merge, kein Replace).
        assert_eq!(parsed["transport_params"][0]["mxl_domain_id"], "auto");
    }

    #[test]
    fn receiver_base_discovery_routes() {
        let conn = ReceiverConnection::new("recv-1", NoopReceiverControl);

        let (status, body) = body_str(conn.handle(
            "GET",
            "/x-nmos/connection/v1.1/single/receivers/recv-1/",
            b"",
        ));
        assert_eq!(status, 200);
        assert_eq!(
            body,
            r#"["constraints/","staged/","active/","transporttype/"]"#
        );

        let (status, body) = body_str(conn.handle(
            "GET",
            "/x-nmos/connection/v1.1/single/receivers/recv-1/transporttype",
            b"",
        ));
        assert_eq!(status, 200);
        assert_eq!(body, r#""urn:x-nmos:transport:mxl""#);
    }

    /// Receiver-Pendant zu `sender_mxl_default_transport_params_are_bcp_
    /// 007_03_shaped` — `mxl_flow_id` bleibt hier `null` (Spec: "auto" ist
    /// für Receiver nur bei `mxl_domain_id` erlaubt, s. `default_leg`-Doc).
    #[test]
    fn receiver_mxl_default_transport_params_are_bcp_007_03_shaped() {
        let conn = ReceiverConnection::new("recv-1", NoopReceiverControl);
        let (_, body) = body_str(conn.handle(
            "GET",
            "/x-nmos/connection/v1.1/single/receivers/recv-1/staged",
            b"",
        ));
        let parsed: Value = serde_json::from_str(&body).unwrap();
        assert_eq!(
            parsed["transport_params"][0],
            serde_json::json!({"mxl_domain_id": "auto", "mxl_flow_id": Value::Null})
        );
    }

    #[test]
    fn default_sender_controls_its_writer() {
        let flow = "6f0c1d9e-0000-4000-8000-0000000000c1";
        let other = "6f0c1d9e-0000-4000-8000-0000000000c2";
        register_default_sender("ctl-sender", None);
        note_sender_flow("ctl-sender", Some(flow));
        let ctl = omp_portstat::flowctl::handle(flow);
        let base = "/x-nmos/connection/v1.2/single/senders/ctl-sender";
        let call = |method: &str, path: &str, body: &str| {
            let (status, _, out) = default_route(method, &format!("{base}/{path}"), body.as_bytes(), &|_, _| None).expect("route");
            (status, serde_json::from_slice::<Value>(&out).unwrap())
        };
        assert_eq!(call("GET", "active", "").1["master_enable"], true, "der Schreiber läuft ab dem Start");

        let now = r#""activation":{"mode":"activate_immediate"}"#;
        assert_eq!(call("PATCH", "staged", &format!(r#"{{"master_enable":false,{now}}}"#)).0, 200);
        assert!(!ctl.enabled());
        assert_eq!(call("PATCH", "staged", &format!(r#"{{"master_enable":true,"transport_params":[{{"mxl_flow_id":"{other}"}}],{now}}}"#)).0, 200);
        assert!(ctl.enabled());
        assert_eq!(ctl.target().as_deref(), Some(other));
        assert_eq!(call("GET", "active", "").1["transport_params"][0]["mxl_flow_id"], other);
        assert_eq!(call("PATCH", "staged", &format!(r#"{{"transport_params":[{{"mxl_flow_id":"auto"}}],{now}}}"#)).0, 200);
        assert_eq!(ctl.target(), None, "auto = eigene Flow-ID");

        let domain = std::env::temp_dir().join(format!("omp-flowtaken-{}", std::process::id()));
        std::fs::create_dir_all(domain.join(format!("{other}.mxl-flow"))).unwrap();
        let body = format!(r#"{{"transport_params":[{{"mxl_flow_id":"{other}"}}]}}"#);
        assert!(flow_id_taken("ctl-sender", body.as_bytes(), domain.to_str()), "fremder Fluss");
        assert!(!flow_id_taken("ctl-sender", format!(r#"{{"transport_params":[{{"mxl_flow_id":"{flow}"}}]}}"#).as_bytes(), domain.to_str()));
        std::fs::remove_dir_all(&domain).unwrap();

        unregister_default_sender("ctl-sender");
        assert!(ctl.enabled() && ctl.target().is_none());
    }

    /// Normative BCP-007-03-Regel ("The literal auto is not used for this
    /// parameter", `receiver_transport_params_mxl.json`): ein Receiver
    /// MUSS `mxl_flow_id: "auto"` ablehnen, anders als beim Sender.
    #[test]
    fn receiver_mxl_flow_id_auto_is_rejected() {
        let conn = ReceiverConnection::new("recv-1", NoopReceiverControl);
        let patch = br#"{"transport_params":[{"mxl_flow_id":"auto"}]}"#;
        let (status, _) = body_str(conn.handle(
            "PATCH",
            "/x-nmos/connection/v1.1/single/receivers/recv-1/staged",
            patch,
        ));
        assert_eq!(status, 400);
    }

    /// Ein Controller patcht `mxl_flow_id` auf eine konkrete UUID (z. B.
    /// nachdem er sie selbst über IS-04 aufgelöst hat) — muss ankommen.
    #[test]
    fn receiver_mxl_flow_id_uuid_patch_is_applied() {
        let conn = ReceiverConnection::new("recv-1", NoopReceiverControl);
        let patch =
            br#"{"transport_params":[{"mxl_flow_id":"550e8400-e29b-41d4-a716-446655440000"}]}"#;
        let (status, body) = body_str(conn.handle(
            "PATCH",
            "/x-nmos/connection/v1.1/single/receivers/recv-1/staged",
            patch,
        ));
        assert_eq!(status, 200);
        let parsed: Value = serde_json::from_str(&body).unwrap();
        assert_eq!(
            parsed["transport_params"][0]["mxl_flow_id"],
            "550e8400-e29b-41d4-a716-446655440000"
        );
    }

    #[test]
    fn unknown_path_returns_none() {
        let conn = ReceiverConnection::new("recv-1", NoopReceiverControl);
        assert!(
            conn.handle(
                "GET",
                "/x-nmos/connection/v1.1/single/receivers/recv-1/bogus",
                b""
            )
            .is_none()
        );
        assert!(
            conn.handle(
                "GET",
                "/x-nmos/connection/v1.1/single/receivers/other-id/staged",
                b""
            )
            .is_none()
        );
    }

    /// Live am echten AMWA-IS-05-01-Tool-Lauf gefunden (`UMSETZUNG.md` D9,
    /// docs/decisions.md): `test_12_02`/`test_16` riefen `.../active/` und
    /// `.../constraints/` MIT abschließendem "/" ab und erwarteten exakt
    /// dieselbe Antwort wie ohne — vor dem Fix lieferte die Slash-Variante
    /// `None` (404 beim Aufrufer), da `strip_prefix` den Slash nicht
    /// abschnitt.
    #[test]
    fn trailing_slash_leaf_paths_match_bare_paths() {
        let conn = ReceiverConnection::new("recv-1", NoopReceiverControl);
        for leaf in ["staged", "active", "constraints", "transporttype"] {
            let bare = body_str(conn.handle(
                "GET",
                &format!("/x-nmos/connection/v1.1/single/receivers/recv-1/{leaf}"),
                b"",
            ));
            let slashed = body_str(conn.handle(
                "GET",
                &format!("/x-nmos/connection/v1.1/single/receivers/recv-1/{leaf}/"),
                b"",
            ));
            assert_eq!(
                bare, slashed,
                "leaf {leaf} differs between bare/slashed path"
            );
        }
    }

    /// Nachtrag 189: v1.2.0 ist wire-kompatibel zu v1.1.x — derselbe
    /// Zustand muss über beide Versionspfade erreichbar sein (ein
    /// `Mutex<...>` pro Connection, kein zweiter Zustand pro Version).
    #[test]
    fn v12_serves_same_state_as_v11() {
        let conn = ReceiverConnection::new("recv-1", NoopReceiverControl);

        let patch = br#"{"sender_id":"sender-1","master_enable":true,"activation":{"mode":"activate_immediate"}}"#;
        let (status, _) = body_str(conn.handle(
            "PATCH",
            "/x-nmos/connection/v1.2/single/receivers/recv-1/staged",
            patch,
        ));
        assert_eq!(status, 200);

        let (_, v11_active) = body_str(conn.handle(
            "GET",
            "/x-nmos/connection/v1.1/single/receivers/recv-1/active",
            b"",
        ));
        let (_, v12_active) = body_str(conn.handle(
            "GET",
            "/x-nmos/connection/v1.2/single/receivers/recv-1/active",
            b"",
        ));
        assert_eq!(v11_active, v12_active);
    }

    /// Nachtrag 190: der node-globale Wurzel-Discovery-Pfad fehlte für
    /// ALLE Rust-Nodes komplett (nicht nur für v1.2) — dieser Test deckt
    /// die drei Ebenen ab, die `root_discovery` jetzt beantwortet.
    #[test]
    fn root_discovery_lists_versions_and_single() {
        let (status, body) = body_str(root_discovery("GET", "/x-nmos/connection/"));
        assert_eq!(status, 200);
        assert_eq!(body, r#"["v1.1/","v1.2/"]"#);

        for version in API_VERSIONS {
            let (status, body) = body_str(root_discovery(
                "GET",
                &format!("/x-nmos/connection/{version}/"),
            ));
            assert_eq!(status, 200);
            assert_eq!(body, r#"["bulk/","single/"]"#);

            let (status, body) = body_str(root_discovery(
                "GET",
                &format!("/x-nmos/connection/{version}/single/"),
            ));
            assert_eq!(status, 200);
            assert_eq!(body, r#"["senders/","receivers/"]"#);
        }
    }

    #[test]
    fn root_discovery_ignores_unrelated_paths() {
        assert!(
            root_discovery(
                "GET",
                "/x-nmos/connection/v1.1/single/receivers/recv-1/staged"
            )
            .is_none()
        );
        assert!(root_discovery("POST", "/x-nmos/connection/").is_none());
        assert!(root_discovery("GET", "/x-nmos/connection/v1.3/").is_none());
    }

    /// Nachtrag 192: `single/receivers/`-Listing fehlte für alle
    /// Rust-Nodes komplett — deckt eine ID (die Regel für die meisten
    /// Nodes) und zwei IDs ab (Video+Audio-Receiver-Paare wie
    /// `omp-recorder`/`omp-capture-card`/`omp-pipeline-controller`).
    #[test]
    fn list_ids_lists_given_ids_per_version() {
        for version in API_VERSIONS {
            let (status, body) = body_str(list_ids(
                "GET",
                &format!("/x-nmos/connection/{version}/single/receivers/"),
                "receivers",
                &["recv-a"],
            ));
            assert_eq!(status, 200);
            assert_eq!(body, r#"["recv-a/"]"#);

            let (status, body) = body_str(list_ids(
                "GET",
                &format!("/x-nmos/connection/{version}/single/receivers/"),
                "receivers",
                &["recv-a", "recv-b"],
            ));
            assert_eq!(status, 200);
            assert_eq!(body, r#"["recv-a/","recv-b/"]"#);
        }
    }

    /// Ein Node ohne (noch) konfigurierten Sender (z. B. `playout` vor
    /// dem ersten Setup) muss `[]` liefern, nicht 404 — der Pfad existiert,
    /// nur die Ressource darunter fehlt (noch).
    #[test]
    fn list_ids_empty_ids_yields_empty_array_not_404() {
        let (status, body) = body_str(list_ids(
            "GET",
            "/x-nmos/connection/v1.1/single/senders/",
            "senders",
            &[],
        ));
        assert_eq!(status, 200);
        assert_eq!(body, "[]");
    }

    #[test]
    fn list_ids_ignores_unrelated_paths() {
        assert!(
            list_ids(
                "POST",
                "/x-nmos/connection/v1.1/single/receivers/",
                "receivers",
                &["a"]
            )
            .is_none()
        );
        assert!(
            list_ids(
                "GET",
                "/x-nmos/connection/v1.1/single/receivers/x/",
                "receivers",
                &["a"]
            )
            .is_none()
        );
        assert!(
            list_ids(
                "GET",
                "/x-nmos/connection/v1.1/single/senders/",
                "receivers",
                &["a"]
            )
            .is_none()
        );
    }

    #[test]
    fn sender_and_receiver_expose_their_id() {
        let sender = SenderConnection::new("sender-42", NoopSenderControl, NoopSenderSdp);
        assert_eq!(sender.id(), "sender-42");

        let receiver = ReceiverConnection::new("recv-42", NoopReceiverControl);
        assert_eq!(receiver.id(), "recv-42");
    }

    /// Nachtrag 197: `bulk/` fehlte für alle Rust-Nodes komplett, obwohl
    /// `root_discovery` schon seit Nachtrag 194 `"bulk/"` listet.
    #[test]
    fn bulk_discovery_lists_and_rejects_get_on_kinds() {
        for version in API_VERSIONS {
            let (status, body) = body_str(bulk_discovery(
                "GET",
                &format!("/x-nmos/connection/{version}/bulk/"),
            ));
            assert_eq!(status, 200);
            assert_eq!(body, r#"["senders/","receivers/"]"#);

            for kind in ["senders", "receivers"] {
                let (status, _) = body_str(bulk_discovery(
                    "GET",
                    &format!("/x-nmos/connection/{version}/bulk/{kind}"),
                ));
                assert_eq!(status, 405, "GET on bulk/{kind} must be 405 per RAML");
            }
        }
    }

    #[test]
    fn bulk_discovery_ignores_unrelated_paths() {
        assert!(bulk_discovery("POST", "/x-nmos/connection/v1.1/bulk/").is_none());
        assert!(bulk_discovery("GET", "/x-nmos/connection/v1.1/single/senders/").is_none());
    }

    #[test]
    fn bulk_cors_methods_allows_only_post() {
        assert_eq!(
            bulk_cors_methods("/x-nmos/connection/v1.1/bulk/senders", "senders"),
            Some(vec!["POST"])
        );
        assert!(bulk_cors_methods("/x-nmos/connection/v1.1/bulk/senders", "receivers").is_none());
    }

    /// Nachtrag 197: `POST bulk/receivers` gegen eine echte
    /// `ReceiverConnection` — ein Eintrag trifft die eigene ID (wendet
    /// dieselbe `patch_staged`-Logik wie das Einzel-PATCH an), ein
    /// zweiter trifft keine bekannte ID (→ 404, kein Fehler — dieselbe
    /// "kein Fehler, nur keine Ressource"-Semantik wie bei
    /// [`list_ids`]).
    #[test]
    fn bulk_patch_applies_to_own_id_and_404s_for_others() {
        let conn = ReceiverConnection::new("recv-1", NoopReceiverControl);
        let body = br#"[
            {"id": "recv-1", "params": {"master_enable": true, "activation": {"mode": "activate_immediate"}}},
            {"id": "recv-other", "params": {"master_enable": true, "activation": {"mode": "activate_immediate"}}}
        ]"#;

        let (status, resp_body) = body_str(bulk_patch(
            "POST",
            "/x-nmos/connection/v1.1/bulk/receivers",
            "receivers",
            body,
            |id, params| (id == conn.id()).then(|| conn.patch_staged(params).0),
        ));
        assert_eq!(status, 200);
        let parsed: Vec<serde_json::Value> = serde_json::from_str(&resp_body).unwrap();
        assert_eq!(parsed[0]["id"], "recv-1");
        assert_eq!(parsed[0]["code"], 200);
        assert_eq!(parsed[1]["id"], "recv-other");
        assert_eq!(parsed[1]["code"], 404);

        let (_, active_body) = body_str(conn.handle(
            "GET",
            "/x-nmos/connection/v1.1/single/receivers/recv-1/active",
            b"",
        ));
        assert!(
            active_body.contains("\"master_enable\":true"),
            "active = {active_body}"
        );
    }

    #[test]
    fn bulk_patch_ignores_unrelated_paths() {
        assert!(
            bulk_patch(
                "GET",
                "/x-nmos/connection/v1.1/bulk/receivers",
                "receivers",
                b"[]",
                |_, _| None
            )
            .is_none()
        );
    }

    #[test]
    fn mxl_uuid_validation_follows_bcp_007_03() {
        assert!(is_mxl_uuid("6f7b3c1e-5d2a-5f8e-9a41-3c0d1e2f4b57"));
        assert!(!is_mxl_uuid("6F7B3C1E-5D2A-5F8E-9A41-3C0D1E2F4B57"), "nur kleingeschrieben");
        assert!(!is_mxl_uuid("6f7b3c1e-5d2a-0f8e-9a41-3c0d1e2f4b57"), "Version 0 nicht erlaubt");
        assert!(!is_mxl_uuid("6f7b3c1e-5d2a-5f8e-1a41-3c0d1e2f4b57"), "Variante muss 8/9/a/b sein");
        assert!(!is_mxl_uuid("auto"));
        assert!(!is_mxl_uuid(""));
    }

    #[test]
    fn domain_id_prefers_target_for_senders_only() {
        let own = "6f7b3c1e-5d2a-5f8e-9a41-3c0d1e2f4b57";
        let target = "7a7b3c1e-5d2a-5f8e-9a41-3c0d1e2f4b58";
        let env = |k: &str| match k {
            "OMP_MXL_DOMAIN_ID" => Some(own.to_string()),
            "OMP_MXL_TARGET_DOMAIN_ID" => Some(target.to_string()),
            _ => None,
        };
        assert_eq!(domain_id_from(true, env).as_deref(), Some(target));
        assert_eq!(domain_id_from(false, env).as_deref(), Some(own));
        assert_eq!(domain_id_from(true, |_| None), None);
        assert_eq!(domain_id_from(false, |k| (k == "OMP_MXL_DOMAIN_ID").then(|| "kaputt".to_string())), None);
    }
}

#[cfg(test)]
mod default_sender_tests {
    use super::*;

    #[test]
    fn default_sender_endpoints_cover_the_orchestrators_patch() {
        register_default_sender("ds-test-1", None);
        register_default_sender("ds-test-rtp", Some("urn:x-nmos:transport:rtp")); // wird nicht bedient
        register_default_sender("ds-test-1", None); // idempotent
        let base = "/x-nmos/connection/v1.2/single/senders/ds-test-1";
        // genau der Aufruf, der vorher 404 lieferte
        let (status, _, body) = default_route("PATCH", &format!("{base}/staged"), br#"{"master_enable":true,"activation":{"mode":"activate_immediate"}}"#, &|_, _| None).expect("PATCH staged");
        assert_eq!(status, 200, "{}", String::from_utf8_lossy(&body));
        assert!(String::from_utf8_lossy(&body).contains("\"master_enable\":true"));
        let (status, _, body) = default_route("GET", &format!("{base}/active"), b"", &|_, _| None).expect("GET active");
        assert_eq!(status, 200);
        assert!(String::from_utf8_lossy(&body).contains("mxl_domain_id"));
        let (_, _, list) = default_route("GET", "/x-nmos/connection/v1.1/single/senders/", b"", &|_, _| None).expect("Liste");
        let list = String::from_utf8_lossy(&list).to_string();
        assert!(list.contains("ds-test-1"), "{list}");
        assert!(!list.contains("ds-test-rtp"), "{list}");
        assert!(default_route("PATCH", "/x-nmos/connection/v1.2/single/senders/unbekannt/staged", b"{}", &|_, _| None).is_none());
        unregister_default_sender("ds-test-1");
        assert!(default_route("GET", &format!("{base}/active"), b"", &|_, _| None).is_none());
    }

    /// domain_def.json wird einmal angelegt und danach unverändert gelesen; je Verzeichnis eine eigene ID.
    #[test]
    fn domain_definition_is_created_once_and_unique_per_directory() {
        let base = std::env::temp_dir().join(format!("omp-domdef-{}", crate::idgen::new_v4()));
        let (a, b) = (base.join("a"), base.join("b"));
        std::fs::create_dir_all(&a).unwrap();
        std::fs::create_dir_all(&b).unwrap();
        let id = domain_definition_id(&a).expect("angelegt");
        assert!(is_mxl_uuid(&id));
        assert_eq!(domain_definition_id(&a).as_deref(), Some(id.as_str()));
        assert_ne!(domain_definition_id(&b), Some(id));
        std::fs::write(a.join("domain_def.json"), b"kaputt").unwrap();
        assert_eq!(domain_definition_id(&a), None);
        assert_eq!(std::fs::read(a.join("domain_def.json")).unwrap(), b"kaputt");
        std::fs::remove_dir_all(base).unwrap();
    }

    /// BCP-007-03: kein transportfile, kein `auto` in /active, nur null/auto/UUID im PATCH.
    #[test]
    fn mxl_sender_follows_bcp_007_03() {
        let flow = "550e8400-e29b-41d4-a716-446655440000";
        let id = "bcp-sender-1";
        note_sender_flow(id, Some(flow));
        let conn = SenderConnection::new(id, DefaultSenderControl { sender_id: id.to_string() }, DefaultSenderSdp);
        let base = format!("/x-nmos/connection/v1.1/single/senders/{id}");
        let (status, _, _) = conn.handle("GET", &format!("{base}/transportfile"), b"").unwrap();
        assert_eq!(status, 404);
        let (_, _, body) = conn.handle("GET", &format!("{base}/active"), b"").unwrap();
        let active: Value = serde_json::from_slice(&body).unwrap();
        assert_eq!(active["transport_params"][0]["mxl_flow_id"], flow);
        assert_ne!(active["transport_params"][0]["mxl_domain_id"], "auto");
        let (status, _, _) = conn.handle("PATCH", &format!("{base}/staged"), br#"{"transport_params":[{"mxl_flow_id":"quatsch"}]}"#).unwrap();
        assert_eq!(status, 400);
    }
}
