//! NMOS-Steuerung nach AMWA **IS-12 v1.0.1** (Control Protocol, WebSocket) und **IS-14 v1.0.0** (Device Configuration,
//! REST) über dem Objektmodell von **MS-05-02 v1.0.0** (Control Framework) samt Feature Set „Device configuration“
//! (`NcBulkPropertiesManager`).
//!
//! **Das native Format bleibt die Quelle der Wahrheit.** Aus dem `Descriptor` (Parameter + Methoden, `descriptor.rs`) und den
//! `ParamStore`-Zugriffen des Nodes wird bei jeder Anfrage das Gerätemodell erzeugt; es gibt kein zweites Modell, das
//! auseinanderlaufen könnte. Orchestrator, Oberfläche und Stream Deck sprechen weiter das native HTTP-Format.
//!
//! Objektbaum (feste OIDs, Rollen ändern sich nie, MS-05-01):
//!
//! | OID | Rolle | Klasse |
//! |---|---|---|
//! | 1 | `root` | `NcBlock` `[1,1]` |
//! | 2 | `DeviceManager` | `NcDeviceManager` `[1,3,1]` |
//! | 3 | `ClassManager` | `NcClassManager` `[1,3,2]` |
//! | 4 | `BulkPropertiesManager` | `NcBulkPropertiesManager` `[1,3,3]` |
//! | 5 | `node` | `OmpNodeWorker` `[1,2,0,1]` (eigene Klasse von `NcWorker`, Autorenschlüssel 0 = ohne Organisations-ID) |
//!
//! Abbildung (Mapping-Dokument: `docs/entwicklung/IS12-IS14-MAPPING.md`): jeder Descriptor-Parameter wird Eigenschaft
//! `3pN` von `OmpNodeWorker` (N = Reihenfolge im Descriptor ab 1), jede Methode `3mN`. Wertebereiche werden zu
//! `NcParameterConstraintsNumber`, Aufzählungen zu einem erzeugten `NcDatatypeDescriptorEnum`.

use std::collections::BTreeMap;
use std::sync::{Arc, Mutex, OnceLock};

use serde_json::{Map, Value, json};

use crate::descriptor::{Descriptor, ParamSpec, ParamType, Range};
use crate::server::{InvokeError, ParamStore, SetError};

pub const OID_ROOT: u32 = 1;
pub const OID_DEVICE_MANAGER: u32 = 2;
pub const OID_CLASS_MANAGER: u32 = 3;
pub const OID_BULK_MANAGER: u32 = 4;
pub const OID_WORKER: u32 = 5;
const ALL_OIDS: [u32; 5] = [OID_ROOT, OID_DEVICE_MANAGER, OID_CLASS_MANAGER, OID_BULK_MANAGER, OID_WORKER];

pub const CONTROL_TYPE_NCP: &str = "urn:x-nmos:control:ncp/v1.0";
pub const CONTROL_TYPE_CONFIG: &str = "urn:x-nmos:control:configuration/v1.0";
pub const WS_PATH: &str = "/x-nmos/ncp/v1.0";
pub const CONFIG_BASE: &str = "/x-nmos/configuration/v1.0";

/// Status nach `NcMethodStatus` (MS-05-02, Framework).
pub mod st {
    pub const OK: u16 = 200;
    pub const BAD_COMMAND: u16 = 400;
    pub const UNAUTHORIZED: u16 = 401;
    pub const BAD_OID: u16 = 404;
    pub const READONLY: u16 = 405;
    pub const INVALID_REQUEST: u16 = 406;
    pub const INDEX_OUT_OF_BOUNDS: u16 = 414;
    pub const PARAMETER_ERROR: u16 = 417;
    pub const DEVICE_ERROR: u16 = 500;
    pub const METHOD_NOT_IMPLEMENTED: u16 = 501;
    pub const PROPERTY_NOT_IMPLEMENTED: u16 = 502;
}

/// IS-12/IS-14 an? `OMP_NCP=0` schaltet beides ab (Standard: an).
pub fn enabled() -> bool {
    !matches!(std::env::var("OMP_NCP").as_deref(), Ok("0") | Ok("off") | Ok("false"))
}

type Id = (u16, u16);
type Fail = (u16, String);

fn id_json(id: Id) -> Value {
    json!({"level": id.0, "index": id.1})
}

fn parse_id(v: &Value) -> Option<Id> {
    Some((u16::try_from(v.get("level")?.as_u64()?).ok()?, u16::try_from(v.get("index")?.as_u64()?).ok()?))
}

fn ok() -> Value {
    json!({"status": st::OK})
}

fn ok_value(v: Value) -> Value {
    json!({"status": st::OK, "value": v})
}

fn err(status: u16, msg: impl Into<String>) -> Value {
    json!({"status": status, "errorMessage": msg.into()})
}

fn fail_to_result((status, msg): Fail) -> Value {
    err(status, msg)
}

// ---------------------------------------------------------------------------------------------------------------------
// Zustand, den das native Format nicht kennt (vom Controller schreibbar, nur im Speicher)
// ---------------------------------------------------------------------------------------------------------------------

#[derive(Default)]
struct State {
    user_labels: BTreeMap<u32, String>,
    enabled: BTreeMap<u32, bool>,
    inventory_code: Option<String>,
    device_name: Option<String>,
    device_role: Option<String>,
}

fn state() -> std::sync::MutexGuard<'static, State> {
    static S: OnceLock<Mutex<State>> = OnceLock::new();
    S.get_or_init(Default::default).lock().unwrap_or_else(|e| e.into_inner())
}

// ---------------------------------------------------------------------------------------------------------------------
// Klassen- und Datentypbeschreibungen
// ---------------------------------------------------------------------------------------------------------------------

struct PropDef {
    id: Id,
    name: String,
    ty: String,
    ro: bool,
    nullable: bool,
    seq: bool,
    constraints: Value,
}

impl PropDef {
    fn descriptor(&self) -> Value {
        json!({"description": null, "id": id_json(self.id), "name": self.name, "typeName": self.ty, "isReadOnly": self.ro,
               "isNullable": self.nullable, "isSequence": self.seq, "isDeprecated": false, "constraints": self.constraints})
    }
}

fn pd(level: u16, index: u16, name: &str, ty: &str, ro: bool, nullable: bool, seq: bool) -> PropDef {
    PropDef { id: (level, index), name: name.into(), ty: ty.into(), ro, nullable, seq, constraints: Value::Null }
}

struct MethodDef {
    id: Id,
    name: String,
    result: String,
    /// (Name, Typ, nullable)
    params: Vec<(String, String, bool)>,
}

impl MethodDef {
    fn descriptor(&self) -> Value {
        let params: Vec<Value> = self
            .params
            .iter()
            // Leerer Typ = `any` (Set/Add…-Werte): ohne Typnamen und nullable (MS-05-02, NcObject).
            .map(|(n, t, nl)| json!({"description": null, "name": n, "typeName": if t.is_empty() { Value::Null } else { json!(t) }, "isNullable": *nl || t.is_empty(), "isSequence": false, "constraints": null}))
            .collect();
        json!({"description": null, "id": id_json(self.id), "name": self.name, "resultDatatype": self.result, "parameters": params, "isDeprecated": false})
    }
}

fn md(level: u16, index: u16, name: &str, result: &str, params: &[(&str, &str)]) -> MethodDef {
    MethodDef { id: (level, index), name: name.into(), result: result.into(), params: params.iter().map(|(n, t)| (n.to_string(), t.to_string(), false)).collect() }
}

struct ClassDef {
    id: Vec<i32>,
    name: String,
    fixed_role: Option<&'static str>,
    props: Vec<PropDef>,
    methods: Vec<MethodDef>,
    /// (Id, Name, Datentyp)
    events: Vec<(Id, &'static str, &'static str)>,
}

/// Die Elternklasse: letztes Feld weg; ein davorstehender Autorenschlüssel (≤ 0) mit.
fn parent_of(id: &[i32]) -> Option<Vec<i32>> {
    if id.len() <= 1 {
        return None;
    }
    let mut p = id[..id.len() - 1].to_vec();
    if p.last().is_some_and(|k| *k <= 0) {
        p.pop();
    }
    if p.is_empty() { None } else { Some(p) }
}

/// Name → erlaubte NcName-Zeichen (Buchstaben, Ziffern, Unterstrich).
fn sanitize(name: &str) -> String {
    let s: String = name.chars().map(|c| if c.is_ascii_alphanumeric() || c == '_' { c } else { '_' }).collect();
    if s.is_empty() || s.chars().next().is_some_and(|c| c.is_ascii_digit()) { format!("p_{s}") } else { s }
}

/// Eindeutige, gültige Namen für eine Liste nativer Namen.
fn unique_names(names: impl Iterator<Item = String>) -> Vec<String> {
    let mut seen: BTreeMap<String, usize> = BTreeMap::new();
    names
        .map(|n| {
            let base = sanitize(&n);
            let c = seen.entry(base.clone()).or_insert(0);
            *c += 1;
            if *c == 1 { base } else { format!("{base}_{c}") }
        })
        .collect()
}

fn enum_type_name(prop: &str) -> String {
    format!("OmpEnum_{prop}")
}

fn type_name(kind: ParamType, prop: &str) -> String {
    match kind {
        ParamType::Number => "NcFloat64".into(),
        ParamType::Boolean => "NcBoolean".into(),
        ParamType::String => "NcString".into(),
        ParamType::Enum => enum_type_name(prop),
    }
}

fn worker_props(desc: &Descriptor) -> Vec<PropDef> {
    let names = unique_names(desc.parameters.iter().map(|p| p.name.clone()));
    desc.parameters
        .iter()
        .zip(names)
        .enumerate()
        .map(|(i, (p, n))| {
            let mut def = pd(3, (i + 1) as u16, &n, &type_name(p.kind, &n), p.readonly, false, false);
            if let (ParamType::Number, Some(Range::Number { min, max })) = (p.kind, &p.range) {
                def.constraints = json!({"defaultValue": null, "minimum": min, "maximum": max, "step": null});
            }
            def
        })
        .collect()
}

fn worker_methods(desc: &Descriptor) -> Vec<MethodDef> {
    let names = unique_names(desc.methods.iter().map(|m| m.name.clone()));
    desc.methods
        .iter()
        .zip(names)
        .enumerate()
        .map(|(i, (m, n))| {
            let arg_names = unique_names(m.args.iter().map(|a| a.name.clone()));
            let params = m.args.iter().zip(arg_names).map(|(a, an)| (an.clone(), type_name(a.kind, &format!("{n}_{an}")), false)).collect();
            MethodDef { id: (3, (i + 1) as u16), name: n, result: "NcMethodResult".into(), params }
        })
        .collect()
}

/// Eigenschaften der BCP-008-Monitorklassen (Feature Set „Monitoring“): (Id, Name, Typ, schreibgeschützt, nullable).
/// Stufe 3 = `NcStatusMonitor`, Stufe 4 = `NcReceiverMonitor`/`NcSenderMonitor`.
fn monitor_props(sender: bool) -> Vec<(Id, &'static str, &'static str, bool, bool)> {
    let (act, act_ty, content, content_ty) = if sender {
        ("transmissionStatus", "NcTransmissionStatus", "essenceStatus", "NcEssenceStatus")
    } else {
        ("connectionStatus", "NcConnectionStatus", "streamStatus", "NcStreamStatus")
    };
    let names: Vec<(&'static str, &'static str, bool, bool)> = vec![
        ("linkStatus", "NcLinkStatus", true, false),
        ("linkStatusMessage", "NcString", true, true),
        ("linkStatusTransitionCounter", "NcUint64", true, false),
        (act, act_ty, true, false),
        (leak(format!("{act}Message")), "NcString", true, true),
        (leak(format!("{act}TransitionCounter")), "NcUint64", true, false),
        ("externalSynchronizationStatus", "NcSynchronizationStatus", true, false),
        ("externalSynchronizationStatusMessage", "NcString", true, true),
        ("externalSynchronizationStatusTransitionCounter", "NcUint64", true, false),
        ("synchronizationSourceId", "NcString", true, true),
        (content, content_ty, true, false),
        (leak(format!("{content}Message")), "NcString", true, true),
        (leak(format!("{content}TransitionCounter")), "NcUint64", true, false),
        ("autoResetCountersAndMessages", "NcBoolean", false, false),
    ];
    let mut v = vec![
        ((3, 1), "overallStatus", "NcOverallStatus", true, false),
        ((3, 2), "overallStatusMessage", "NcString", true, true),
        ((3, 3), "statusReportingDelay", "NcUint32", false, false),
    ];
    v.extend(names.into_iter().enumerate().map(|(i, (n, t, ro, nl))| ((4, (i + 1) as u16), n, t, ro, nl)));
    v
}

/// Namen aus einer festen Menge (je Art nur zweimal erzeugt) als `'static`.
fn leak(s: String) -> &'static str {
    static NAMES: OnceLock<Mutex<BTreeMap<String, &'static str>>> = OnceLock::new();
    let mut m = NAMES.get_or_init(Default::default).lock().unwrap_or_else(|e| e.into_inner());
    m.entry(s.clone()).or_insert_with(|| Box::leak(s.into_boxed_str()))
}

fn classes(desc: &Descriptor) -> Vec<ClassDef> {
    let object = ClassDef {
        id: vec![1],
        name: "NcObject".into(),
        fixed_role: None,
        props: vec![
            pd(1, 1, "classId", "NcClassId", true, false, false),
            pd(1, 2, "oid", "NcOid", true, false, false),
            pd(1, 3, "constantOid", "NcBoolean", true, false, false),
            pd(1, 4, "owner", "NcOid", true, true, false),
            pd(1, 5, "role", "NcString", true, false, false),
            pd(1, 6, "userLabel", "NcString", false, true, false),
            pd(1, 7, "touchpoints", "NcTouchpoint", true, true, true),
            pd(1, 8, "runtimePropertyConstraints", "NcPropertyConstraints", true, true, true),
        ],
        methods: vec![
            md(1, 1, "Get", "NcMethodResultPropertyValue", &[("id", "NcPropertyId")]),
            md(1, 2, "Set", "NcMethodResult", &[("id", "NcPropertyId"), ("value", "")]),
            md(1, 3, "GetSequenceItem", "NcMethodResultPropertyValue", &[("id", "NcPropertyId"), ("index", "NcId")]),
            md(1, 4, "SetSequenceItem", "NcMethodResult", &[("id", "NcPropertyId"), ("index", "NcId"), ("value", "")]),
            md(1, 5, "AddSequenceItem", "NcMethodResultId", &[("id", "NcPropertyId"), ("value", "")]),
            md(1, 6, "RemoveSequenceItem", "NcMethodResult", &[("id", "NcPropertyId"), ("index", "NcId")]),
            md(1, 7, "GetSequenceLength", "NcMethodResultLength", &[("id", "NcPropertyId")]),
        ],
        events: vec![((1, 1), "PropertyChanged", "NcPropertyChangedEventData")],
    };
    let block = ClassDef {
        id: vec![1, 1],
        name: "NcBlock".into(),
        fixed_role: None,
        props: vec![pd(2, 1, "enabled", "NcBoolean", true, false, false), pd(2, 2, "members", "NcBlockMemberDescriptor", true, false, true)],
        methods: vec![
            md(2, 1, "GetMemberDescriptors", "NcMethodResultBlockMemberDescriptors", &[("recurse", "NcBoolean")]),
            md(2, 2, "FindMembersByPath", "NcMethodResultBlockMemberDescriptors", &[("path", "NcRolePath")]),
            md(2, 3, "FindMembersByRole", "NcMethodResultBlockMemberDescriptors", &[("role", "NcString"), ("caseSensitive", "NcBoolean"), ("matchWholeString", "NcBoolean"), ("recurse", "NcBoolean")]),
            md(2, 4, "FindMembersByClassId", "NcMethodResultBlockMemberDescriptors", &[("classId", "NcClassId"), ("includeDerived", "NcBoolean"), ("recurse", "NcBoolean")]),
        ],
        events: vec![],
    };
    let worker = ClassDef { id: vec![1, 2], name: "NcWorker".into(), fixed_role: None, props: vec![pd(2, 1, "enabled", "NcBoolean", false, false, false)], methods: vec![], events: vec![] };
    let manager = ClassDef { id: vec![1, 3], name: "NcManager".into(), fixed_role: None, props: vec![], methods: vec![], events: vec![] };
    let device_manager = ClassDef {
        id: vec![1, 3, 1],
        name: "NcDeviceManager".into(),
        fixed_role: Some("DeviceManager"),
        props: vec![
            pd(3, 1, "ncVersion", "NcVersionCode", true, false, false),
            pd(3, 2, "manufacturer", "NcManufacturer", true, false, false),
            pd(3, 3, "product", "NcProduct", true, false, false),
            pd(3, 4, "serialNumber", "NcString", true, false, false),
            pd(3, 5, "userInventoryCode", "NcString", false, true, false),
            pd(3, 6, "deviceName", "NcString", false, true, false),
            pd(3, 7, "deviceRole", "NcString", false, true, false),
            pd(3, 8, "operationalState", "NcDeviceOperationalState", true, false, false),
            pd(3, 9, "resetCause", "NcResetCause", true, false, false),
            pd(3, 10, "message", "NcString", true, true, false),
        ],
        methods: vec![],
        events: vec![],
    };
    let class_manager = ClassDef {
        id: vec![1, 3, 2],
        name: "NcClassManager".into(),
        fixed_role: Some("ClassManager"),
        props: vec![pd(3, 1, "controlClasses", "NcClassDescriptor", true, false, true), pd(3, 2, "datatypes", "NcDatatypeDescriptor", true, false, true)],
        methods: vec![
            md(3, 1, "GetControlClass", "NcMethodResultClassDescriptor", &[("classId", "NcClassId"), ("includeInherited", "NcBoolean")]),
            md(3, 2, "GetDatatype", "NcMethodResultDatatypeDescriptor", &[("name", "NcName"), ("includeInherited", "NcBoolean")]),
        ],
        events: vec![],
    };
    let bulk = ClassDef {
        id: vec![1, 3, 3],
        name: "NcBulkPropertiesManager".into(),
        fixed_role: Some("BulkPropertiesManager"),
        props: vec![],
        methods: vec![
            md(3, 1, "GetPropertiesByPath", "NcMethodResultBulkPropertiesHolder", &[("path", "NcRolePath"), ("recurse", "NcBoolean"), ("includeDescriptors", "NcBoolean")]),
            md(3, 2, "ValidateSetPropertiesByPath", "NcMethodResultObjectPropertiesSetValidation", &[("dataSet", "NcBulkPropertiesHolder"), ("path", "NcRolePath"), ("recurse", "NcBoolean"), ("restoreMode", "NcRestoreMode")]),
            md(3, 3, "SetPropertiesByPath", "NcMethodResultObjectPropertiesSetValidation", &[("dataSet", "NcBulkPropertiesHolder"), ("path", "NcRolePath"), ("recurse", "NcBoolean"), ("restoreMode", "NcRestoreMode")]),
        ],
        events: vec![],
    };
    let omp = ClassDef { id: vec![1, 2, 0, 1], name: "OmpNodeWorker".into(), fixed_role: None, props: worker_props(desc), methods: worker_methods(desc), events: vec![] };
    let to_defs = |sender: bool, level: u16| -> Vec<PropDef> {
        monitor_props(sender).into_iter().filter(|(id, ..)| id.0 == level).map(|(id, n, t, ro, nl)| pd(id.0, id.1, n, t, ro, nl, false)).collect()
    };
    let status_monitor = ClassDef { id: vec![1, 2, 2], name: "NcStatusMonitor".into(), fixed_role: None, props: to_defs(false, 3), methods: vec![], events: vec![] };
    let receiver_monitor = ClassDef {
        id: vec![1, 2, 2, 1],
        name: "NcReceiverMonitor".into(),
        fixed_role: None,
        props: to_defs(false, 4),
        methods: vec![
            md(4, 1, "GetLostPacketCounters", "NcMethodResultCounters", &[]),
            md(4, 2, "GetLatePacketCounters", "NcMethodResultCounters", &[]),
            md(4, 3, "ResetCountersAndMessages", "NcMethodResult", &[]),
        ],
        events: vec![],
    };
    let sender_monitor = ClassDef {
        id: vec![1, 2, 2, 2],
        name: "NcSenderMonitor".into(),
        fixed_role: None,
        props: to_defs(true, 4),
        methods: vec![md(4, 1, "GetTransmissionErrorCounters", "NcMethodResultCounters", &[]), md(4, 2, "ResetCountersAndMessages", "NcMethodResult", &[])],
        events: vec![],
    };
    vec![object, block, worker, manager, device_manager, class_manager, bulk, omp, status_monitor, receiver_monitor, sender_monitor]
}

fn find_class<'a>(all: &'a [ClassDef], id: &[i32]) -> Option<&'a ClassDef> {
    all.iter().find(|c| c.id == id)
}

/// Klassenbeschreibung; mit `inherited` zusätzlich die Elemente der Vorfahren.
fn class_descriptor(all: &[ClassDef], class: &ClassDef, inherited: bool) -> Value {
    let (mut props, mut methods, mut events) = (vec![], vec![], vec![]);
    let mut chain = vec![class];
    if inherited {
        let mut cur = class.id.clone();
        while let Some(p) = parent_of(&cur) {
            if let Some(c) = find_class(all, &p) {
                chain.push(c);
            }
            cur = p;
        }
        chain.reverse();
    }
    for c in chain {
        props.extend(c.props.iter().map(PropDef::descriptor));
        methods.extend(c.methods.iter().map(MethodDef::descriptor));
        events.extend(c.events.iter().map(|(id, n, t)| json!({"description": null, "id": id_json(*id), "name": n, "eventDatatype": t, "isDeprecated": false})));
    }
    json!({"description": null, "classId": class.id, "name": class.name, "fixedRole": class.fixed_role, "properties": props, "methods": methods, "events": events})
}

/// Alle Eigenschaften einer Klasse samt Vorfahren, für Werte und Suche.
fn class_props<'a>(all: &'a [ClassDef], id: &[i32]) -> Vec<&'a PropDef> {
    let mut chain = vec![];
    let mut cur = id.to_vec();
    loop {
        if let Some(c) = find_class(all, &cur) {
            chain.push(c);
        }
        match parent_of(&cur) {
            Some(p) => cur = p,
            None => break,
        }
    }
    chain.reverse();
    chain.into_iter().flat_map(|c| c.props.iter()).collect()
}

fn class_methods<'a>(all: &'a [ClassDef], id: &[i32]) -> Vec<&'a MethodDef> {
    let mut chain = vec![];
    let mut cur = id.to_vec();
    loop {
        if let Some(c) = find_class(all, &cur) {
            chain.push(c);
        }
        match parent_of(&cur) {
            Some(p) => cur = p,
            None => break,
        }
    }
    chain.reverse();
    chain.into_iter().flat_map(|c| c.methods.iter()).collect()
}

/// Ein BCP-008-Monitor (`NcReceiverMonitor`/`NcSenderMonitor`), erkannt an den Parametern `<Präfix>.overallStatus` usw.
/// (`bcp008.rs`). OIDs ab 6, in der Reihenfolge des Descriptors.
#[derive(Clone)]
struct Mon {
    oid: u32,
    prefix: String,
    role: String,
    sender: bool,
}

fn find_monitors(desc: &Descriptor) -> Vec<Mon> {
    let reserved = ["root", "DeviceManager", "ClassManager", "BulkPropertiesManager", "node"];
    let mut out: Vec<Mon> = vec![];
    for p in &desc.parameters {
        let Some(prefix) = p.name.strip_suffix(".overallStatus") else { continue };
        let has = |n: &str| desc.parameters.iter().any(|q| q.name == format!("{prefix}.{n}"));
        let sender = has("essenceStatus");
        if !sender && !has("streamStatus") {
            continue;
        }
        let base = sanitize(prefix);
        let mut role = base.clone();
        let mut n = 1;
        while reserved.contains(&role.as_str()) || out.iter().any(|m| m.role == role) {
            n += 1;
            role = format!("{base}_{n}");
        }
        out.push(Mon { oid: 6 + out.len() as u32, prefix: prefix.to_string(), role, sender });
    }
    out
}

/// Namen der Monitor-Parameter, die nicht als Eigenschaft des Arbeiters erscheinen (sie gehören dem Monitor-Objekt).
fn is_monitor_name(mons: &[Mon], name: &str) -> bool {
    mons.iter().any(|m| name.strip_prefix(m.prefix.as_str()).is_some_and(|r| r.starts_with('.')))
}

// --- Touchpoints (IS-04-Ressourcen, die ein Monitor beschreibt) ---------------------------------------------------------

#[derive(Default)]
struct Resources {
    senders: Vec<String>,
    receivers: Vec<String>,
    explicit: BTreeMap<String, (String, String)>,
}

fn resources() -> std::sync::MutexGuard<'static, Resources> {
    static R: OnceLock<Mutex<Resources>> = OnceLock::new();
    R.get_or_init(Default::default).lock().unwrap_or_else(|e| e.into_inner())
}

/// Meldet die IS-04-Sender und -Empfänger dieses Nodes (für die Touchpoints der Monitor-Objekte). Hat ein Node genau einen
/// Sender (bei Sender-Monitoren) bzw. Empfänger, gehört der Monitor dazu; sonst bleibt der Touchpoint leer, bis der Node
/// [`set_touchpoint`] aufruft.
pub fn set_resources(senders: Vec<String>, receivers: Vec<String>) {
    let mut r = resources();
    r.senders = senders;
    r.receivers = receivers;
}

pub fn add_resource(sender: bool, id: &str) {
    let mut r = resources();
    let list = if sender { &mut r.senders } else { &mut r.receivers };
    if !list.iter().any(|i| i == id) {
        list.push(id.to_string());
    }
}

pub fn remove_resource(id: &str) {
    let mut r = resources();
    r.senders.retain(|i| i != id);
    r.receivers.retain(|i| i != id);
}

/// Ordnet den Monitor mit dem Parameter-Präfix `prefix` (z. B. `"monitor"`) einer IS-04-Ressource zu
/// (`resource_type` `"sender"` oder `"receiver"`).
pub fn set_touchpoint(prefix: &str, resource_type: &str, id: &str) {
    resources().explicit.insert(prefix.to_string(), (resource_type.to_string(), id.to_string()));
}

fn touchpoints_of(m: &Mon) -> Value {
    let r = resources();
    let want = if m.sender { "sender" } else { "receiver" };
    let found = r.explicit.get(&m.prefix).cloned().or_else(|| {
        let list = if m.sender { &r.senders } else { &r.receivers };
        (list.len() == 1).then(|| (want.to_string(), list[0].clone()))
    });
    match found {
        Some((ty, id)) => json!([{"contextNamespace": "x-nmos", "resource": {"resourceType": ty, "id": id}}]),
        None => Value::Null,
    }
}

// --- Datentypen -----------------------------------------------------------------------------------------------------

fn prim(name: &str) -> Value {
    json!({"description": null, "name": name, "type": 0, "constraints": null})
}

fn typedef(name: &str, parent: &str, seq: bool) -> Value {
    json!({"description": null, "name": name, "type": 1, "constraints": null, "parentType": parent, "isSequence": seq})
}

fn enum_t(name: &str, items: &[(&str, u16)]) -> Value {
    let items: Vec<Value> = items.iter().map(|(n, v)| json!({"description": null, "name": n, "value": v})).collect();
    json!({"description": null, "name": name, "type": 3, "constraints": null, "items": items})
}

/// Feld: (Name, Typ, nullable, Folge)
fn struct_t(name: &str, parent: Option<&str>, fields: &[(&str, &str, bool, bool)]) -> Value {
    let f: Vec<Value> = fields
        .iter()
        .map(|(n, t, nl, sq)| json!({"description": null, "name": n, "typeName": if t.is_empty() { Value::Null } else { json!(t) }, "isNullable": nl, "isSequence": sq, "constraints": null}))
        .collect();
    json!({"description": null, "name": name, "type": 2, "constraints": null, "fields": f, "parentType": parent})
}

fn datatypes(desc: &Descriptor) -> Vec<Value> {
    let mut v: Vec<Value> = [
        "NcBoolean", "NcInt16", "NcInt32", "NcInt64", "NcUint16", "NcUint32", "NcUint64", "NcFloat32", "NcFloat64", "NcString",
    ]
    .iter()
    .map(|n| prim(n))
    .collect();
    v.extend([
        typedef("NcId", "NcUint32", false),
        typedef("NcOid", "NcUint32", false),
        typedef("NcName", "NcString", false),
        typedef("NcRegex", "NcString", false),
        typedef("NcUri", "NcString", false),
        typedef("NcUuid", "NcString", false),
        typedef("NcVersionCode", "NcString", false),
        typedef("NcTimeInterval", "NcInt64", false),
        typedef("NcOrganizationId", "NcInt32", false),
        typedef("NcRolePath", "NcString", true),
        typedef("NcClassId", "NcInt32", true),
        enum_t("NcDatatypeType", &[("Primitive", 0), ("Typedef", 1), ("Struct", 2), ("Enum", 3)]),
        enum_t("NcDeviceGenericState", &[("Unknown", 0), ("NormalOperation", 1), ("Initializing", 2), ("Updating", 3), ("LicensingError", 4), ("InternalError", 5)]),
        enum_t("NcResetCause", &[("Unknown", 0), ("PowerOn", 1), ("InternalError", 2), ("Upgrade", 3), ("ControllerRequest", 4), ("ManualReset", 5)]),
        enum_t("NcPropertyChangeType", &[("ValueChanged", 0), ("SequenceItemAdded", 1), ("SequenceItemChanged", 2), ("SequenceItemRemoved", 3)]),
        enum_t("NcOverallStatus", &[("Inactive", 0), ("Healthy", 1), ("PartiallyHealthy", 2), ("Unhealthy", 3)]),
        enum_t("NcLinkStatus", &[("AllUp", 1), ("SomeDown", 2), ("AllDown", 3)]),
        enum_t("NcConnectionStatus", &[("Inactive", 0), ("Healthy", 1), ("PartiallyHealthy", 2), ("Unhealthy", 3)]),
        enum_t("NcTransmissionStatus", &[("Inactive", 0), ("Healthy", 1), ("PartiallyHealthy", 2), ("Unhealthy", 3)]),
        enum_t("NcStreamStatus", &[("Inactive", 0), ("Healthy", 1), ("PartiallyHealthy", 2), ("Unhealthy", 3)]),
        enum_t("NcEssenceStatus", &[("Inactive", 0), ("Healthy", 1), ("PartiallyHealthy", 2), ("Unhealthy", 3)]),
        enum_t("NcSynchronizationStatus", &[("NotUsed", 0), ("Healthy", 1), ("PartiallyHealthy", 2), ("Unhealthy", 3)]),
        enum_t("NcRestoreMode", &[("Modify", 0), ("Rebuild", 1)]),
        enum_t("NcRestoreValidationStatus", &[("Ok", 200), ("Failed", 400), ("NotFound", 404), ("DeviceError", 500)]),
        enum_t("NcPropertyRestoreNoticeType", &[("Warning", 300), ("Error", 400)]),
        enum_t(
            "NcMethodStatus",
            &[("Ok", 200), ("PropertyDeprecated", 298), ("MethodDeprecated", 299), ("BadCommandFormat", 400), ("Unauthorized", 401), ("BadOid", 404), ("Readonly", 405), ("InvalidRequest", 406), ("Conflict", 409), ("BufferOverflow", 413), ("IndexOutOfBounds", 414), ("ParameterError", 417), ("Locked", 423), ("DeviceError", 500), ("MethodNotImplemented", 501), ("PropertyNotImplemented", 502), ("NotReady", 503), ("Timeout", 504)],
        ),
        struct_t("NcElementId", None, &[("level", "NcUint16", false, false), ("index", "NcUint16", false, false)]),
        struct_t("NcPropertyId", Some("NcElementId"), &[]),
        struct_t("NcMethodId", Some("NcElementId"), &[]),
        struct_t("NcEventId", Some("NcElementId"), &[]),
        struct_t("NcDescriptor", None, &[("description", "NcString", true, false)]),
        struct_t("NcBlockMemberDescriptor", Some("NcDescriptor"), &[("role", "NcString", false, false), ("oid", "NcOid", false, false), ("constantOid", "NcBoolean", false, false), ("classId", "NcClassId", false, false), ("userLabel", "NcString", true, false), ("owner", "NcOid", false, false)]),
        struct_t("NcClassDescriptor", Some("NcDescriptor"), &[("classId", "NcClassId", false, false), ("name", "NcName", false, false), ("fixedRole", "NcString", true, false), ("properties", "NcPropertyDescriptor", false, true), ("methods", "NcMethodDescriptor", false, true), ("events", "NcEventDescriptor", false, true)]),
        struct_t("NcPropertyDescriptor", Some("NcDescriptor"), &[("id", "NcPropertyId", false, false), ("name", "NcName", false, false), ("typeName", "NcName", true, false), ("isReadOnly", "NcBoolean", false, false), ("isNullable", "NcBoolean", false, false), ("isSequence", "NcBoolean", false, false), ("isDeprecated", "NcBoolean", false, false), ("constraints", "NcParameterConstraints", true, false)]),
        struct_t("NcMethodDescriptor", Some("NcDescriptor"), &[("id", "NcMethodId", false, false), ("name", "NcName", false, false), ("resultDatatype", "NcName", false, false), ("parameters", "NcParameterDescriptor", false, true), ("isDeprecated", "NcBoolean", false, false)]),
        struct_t("NcParameterDescriptor", Some("NcDescriptor"), &[("name", "NcName", false, false), ("typeName", "NcName", true, false), ("isNullable", "NcBoolean", false, false), ("isSequence", "NcBoolean", false, false), ("constraints", "NcParameterConstraints", true, false)]),
        struct_t("NcEventDescriptor", Some("NcDescriptor"), &[("id", "NcEventId", false, false), ("name", "NcName", false, false), ("eventDatatype", "NcName", false, false), ("isDeprecated", "NcBoolean", false, false)]),
        struct_t("NcFieldDescriptor", Some("NcDescriptor"), &[("name", "NcName", false, false), ("typeName", "NcName", true, false), ("isNullable", "NcBoolean", false, false), ("isSequence", "NcBoolean", false, false), ("constraints", "NcParameterConstraints", true, false)]),
        struct_t("NcEnumItemDescriptor", Some("NcDescriptor"), &[("name", "NcName", false, false), ("value", "NcUint16", false, false)]),
        struct_t("NcDatatypeDescriptor", Some("NcDescriptor"), &[("name", "NcName", false, false), ("type", "NcDatatypeType", false, false), ("constraints", "NcParameterConstraints", true, false)]),
        struct_t("NcParameterConstraints", None, &[("defaultValue", "", true, false)]),
        struct_t("NcParameterConstraintsNumber", Some("NcParameterConstraints"), &[("maximum", "", true, false), ("minimum", "", true, false), ("step", "", true, false)]),
        struct_t("NcParameterConstraintsString", Some("NcParameterConstraints"), &[("maxCharacters", "NcUint32", true, false), ("pattern", "NcRegex", true, false)]),
        struct_t("NcDatatypeDescriptorPrimitive", Some("NcDatatypeDescriptor"), &[]),
        struct_t("NcDatatypeDescriptorTypeDef", Some("NcDatatypeDescriptor"), &[("parentType", "NcName", false, false), ("isSequence", "NcBoolean", false, false)]),
        struct_t("NcDatatypeDescriptorEnum", Some("NcDatatypeDescriptor"), &[("items", "NcEnumItemDescriptor", false, true)]),
        struct_t("NcDatatypeDescriptorStruct", Some("NcDatatypeDescriptor"), &[("fields", "NcFieldDescriptor", false, true), ("parentType", "NcName", true, false)]),
        struct_t("NcPropertyConstraintsNumber", Some("NcPropertyConstraints"), &[("maximum", "", true, false), ("minimum", "", true, false), ("step", "", true, false)]),
        struct_t("NcPropertyConstraintsString", Some("NcPropertyConstraints"), &[("maxCharacters", "NcUint32", true, false), ("pattern", "NcRegex", true, false)]),
        struct_t("NcTouchpointResourceNmosChannelMapping", Some("NcTouchpointResourceNmos"), &[("ioId", "NcString", false, false)]),
        struct_t("NcTouchpointNmosChannelMapping", Some("NcTouchpoint"), &[("resource", "NcTouchpointResourceNmosChannelMapping", false, false)]),
        struct_t("NcPropertyConstraints", None, &[("propertyId", "NcPropertyId", false, false), ("defaultValue", "", true, false)]),
        struct_t("NcTouchpoint", None, &[("contextNamespace", "NcString", false, false)]),
        struct_t("NcTouchpointResource", None, &[("resourceType", "NcString", false, false)]),
        struct_t("NcTouchpointResourceNmos", Some("NcTouchpointResource"), &[("id", "NcUuid", false, false)]),
        struct_t("NcTouchpointNmos", Some("NcTouchpoint"), &[("resource", "NcTouchpointResourceNmos", false, false)]),
        struct_t("NcCounter", None, &[("name", "NcString", false, false), ("value", "NcUint64", false, false), ("description", "NcString", true, false)]),
        struct_t("NcMethodResultCounters", Some("NcMethodResult"), &[("value", "NcCounter", false, true)]),
        struct_t("NcManufacturer", None, &[("name", "NcString", false, false), ("organizationId", "NcOrganizationId", true, false), ("website", "NcUri", true, false)]),
        struct_t("NcProduct", None, &[("name", "NcString", false, false), ("key", "NcString", false, false), ("revisionLevel", "NcString", false, false), ("brandName", "NcString", true, false), ("uuid", "NcUuid", true, false), ("description", "NcString", true, false)]),
        struct_t("NcDeviceOperationalState", None, &[("generic", "NcDeviceGenericState", false, false), ("deviceSpecificDetails", "NcString", true, false)]),
        struct_t("NcPropertyChangedEventData", None, &[("propertyId", "NcPropertyId", false, false), ("changeType", "NcPropertyChangeType", false, false), ("value", "", true, false), ("sequenceItemIndex", "NcId", true, false)]),
        struct_t("NcMethodResult", None, &[("status", "NcMethodStatus", false, false)]),
        struct_t("NcMethodResultError", Some("NcMethodResult"), &[("errorMessage", "NcString", false, false)]),
        struct_t("NcMethodResultId", Some("NcMethodResult"), &[("value", "NcId", false, false)]),
        struct_t("NcMethodResultLength", Some("NcMethodResult"), &[("value", "NcUint32", true, false)]),
        struct_t("NcMethodResultPropertyValue", Some("NcMethodResult"), &[("value", "", true, false)]),
        struct_t("NcMethodResultBlockMemberDescriptors", Some("NcMethodResult"), &[("value", "NcBlockMemberDescriptor", false, true)]),
        struct_t("NcMethodResultClassDescriptor", Some("NcMethodResult"), &[("value", "NcClassDescriptor", false, false)]),
        struct_t("NcMethodResultDatatypeDescriptor", Some("NcMethodResult"), &[("value", "NcDatatypeDescriptor", false, false)]),
        struct_t("NcPropertyHolder", None, &[("id", "NcPropertyId", false, false), ("descriptor", "NcPropertyDescriptor", true, false), ("value", "", true, false)]),
        struct_t("NcObjectPropertiesHolder", None, &[("path", "NcRolePath", false, false), ("dependencyPaths", "NcRolePath", false, true), ("allowedMembersClasses", "NcClassId", false, true), ("values", "NcPropertyHolder", false, true), ("isRebuildable", "NcBoolean", false, false)]),
        struct_t("NcBulkPropertiesHolder", None, &[("validationFingerprint", "NcString", true, false), ("values", "NcObjectPropertiesHolder", false, true)]),
        struct_t("NcPropertyRestoreNotice", None, &[("id", "NcPropertyId", false, false), ("name", "NcName", false, false), ("noticeType", "NcPropertyRestoreNoticeType", false, false), ("noticeMessage", "NcString", false, false)]),
        struct_t("NcObjectPropertiesSetValidation", None, &[("path", "NcRolePath", false, false), ("status", "NcRestoreValidationStatus", false, false), ("notices", "NcPropertyRestoreNotice", false, true), ("statusMessage", "NcString", true, false)]),
        struct_t("NcMethodResultBulkPropertiesHolder", Some("NcMethodResult"), &[("value", "NcBulkPropertiesHolder", false, false)]),
        struct_t("NcMethodResultObjectPropertiesSetValidation", Some("NcMethodResult"), &[("value", "NcObjectPropertiesSetValidation", false, true)]),
    ]);
    // Aufzählungen aus dem nativen Format: Werte werden zu fortlaufenden Zahlen.
    let names = unique_names(desc.parameters.iter().map(|p| p.name.clone()));
    for (p, n) in desc.parameters.iter().zip(&names) {
        if let (ParamType::Enum, Some(Range::Enum { values })) = (p.kind, &p.range) {
            let items: Vec<(&str, u16)> = values.iter().enumerate().map(|(i, s)| (s.as_str(), i as u16)).collect();
            v.push(enum_t(&enum_type_name(n), &items));
        }
    }
    for (m, mn) in desc.methods.iter().zip(unique_names(desc.methods.iter().map(|m| m.name.clone()))) {
        let arg_names = unique_names(m.args.iter().map(|a| a.name.clone()));
        for (a, an) in m.args.iter().zip(arg_names) {
            if a.kind == ParamType::Enum {
                // Argument-Aufzählungen kennen im nativen Format keine Werteliste: als Zeichenkette führen.
                let _ = (&mn, an);
            }
        }
    }
    v
}

fn datatype_by_name(all: &[Value], name: &str, inherited: bool) -> Option<Value> {
    let mut found = all.iter().find(|d| d["name"] == name)?.clone();
    if inherited && found["type"] == 2 {
        let mut fields: Vec<Value> = vec![];
        let mut chain = vec![found.clone()];
        let mut cur = found.clone();
        while let Some(pn) = cur["parentType"].as_str().map(str::to_string) {
            let Some(p) = all.iter().find(|d| d["name"] == pn.as_str()) else { break };
            chain.push(p.clone());
            cur = p.clone();
        }
        for d in chain.iter().rev() {
            fields.extend(d["fields"].as_array().cloned().unwrap_or_default());
        }
        found["fields"] = Value::Array(fields);
    }
    Some(found)
}

// ---------------------------------------------------------------------------------------------------------------------
// Wertumwandlung nativ ↔ MS-05-02
// ---------------------------------------------------------------------------------------------------------------------

fn to_wire(spec: &ParamSpec, native: &Value) -> Value {
    if let (ParamType::Enum, Some(Range::Enum { values }), Some(s)) = (spec.kind, &spec.range, native.as_str()) {
        return values.iter().position(|v| v == s).map_or(Value::Null, |i| json!(i));
    }
    native.clone()
}

/// Wert vom Controller → natives Format, geprüft gegen Typ und Bereich.
fn from_wire(spec: &ParamSpec, wire: &Value) -> Result<Value, String> {
    match spec.kind {
        ParamType::Number => {
            let n = wire.as_f64().ok_or("Zahl erwartet")?;
            if let Some(Range::Number { min, max }) = &spec.range
                && (n < *min || n > *max)
            {
                return Err(format!("Wert {n} außerhalb von {min}..{max}"));
            }
            Ok(wire.clone())
        }
        ParamType::Boolean => wire.as_bool().map(Value::Bool).ok_or_else(|| "Wahrheitswert erwartet".into()),
        ParamType::String => wire.as_str().map(|s| json!(s)).ok_or_else(|| "Zeichenkette erwartet".into()),
        ParamType::Enum => {
            let i = wire.as_u64().ok_or("Aufzählungswert (Zahl) erwartet")?;
            match &spec.range {
                Some(Range::Enum { values }) => values.get(i as usize).map(|s| json!(s)).ok_or_else(|| format!("Aufzählungswert {i} unbekannt")),
                _ => wire.as_str().map(|s| json!(s)).ok_or_else(|| "Zeichenkette erwartet".into()),
            }
        }
    }
}

// ---------------------------------------------------------------------------------------------------------------------
// Gerätemodell
// ---------------------------------------------------------------------------------------------------------------------

/// Gerätemodell zu einem Node: wird je Anfrage aus dem Descriptor erzeugt.
pub struct Model<'a> {
    store: &'a dyn ParamStore,
    /// Descriptor des Arbeiters `node` (ohne die Parameter der Monitor-Objekte).
    desc: Descriptor,
    /// Vollständiger Descriptor des Nodes.
    full: Descriptor,
    mons: Vec<Mon>,
    classes: Vec<ClassDef>,
}


fn env_nonempty(key: &str) -> Option<String> {
    std::env::var(key).ok().filter(|v| !v.is_empty())
}

impl<'a> Model<'a> {
    pub fn new(store: &'a dyn ParamStore) -> Self {
        let full = store.descriptor();
        let mons = find_monitors(&full);
        let mut desc = full.clone();
        desc.parameters.retain(|p| !is_monitor_name(&mons, &p.name));
        desc.methods.retain(|m| !is_monitor_name(&mons, &m.name));
        let classes = classes(&desc);
        Self { store, desc, full, mons, classes }
    }

    fn mon(&self, oid: u32) -> Option<&Mon> {
        self.mons.iter().find(|m| m.oid == oid)
    }

    fn oids(&self) -> Vec<u32> {
        ALL_OIDS.iter().copied().chain(self.mons.iter().map(|m| m.oid)).collect()
    }

    fn class_id_of(&self, oid: u32) -> Option<Vec<i32>> {
        if let Some(m) = self.mon(oid) {
            return Some(if m.sender { vec![1, 2, 2, 2] } else { vec![1, 2, 2, 1] });
        }
        Some(match oid {
            OID_ROOT => vec![1, 1],
            OID_DEVICE_MANAGER => vec![1, 3, 1],
            OID_CLASS_MANAGER => vec![1, 3, 2],
            OID_BULK_MANAGER => vec![1, 3, 3],
            OID_WORKER => vec![1, 2, 0, 1],
            _ => return None,
        })
    }

    fn role_of(&self, oid: u32) -> String {
        if let Some(m) = self.mon(oid) {
            return m.role.clone();
        }
        match oid {
            OID_ROOT => "root",
            OID_DEVICE_MANAGER => "DeviceManager",
            OID_CLASS_MANAGER => "ClassManager",
            OID_BULK_MANAGER => "BulkPropertiesManager",
            _ => "node",
        }
        .to_string()
    }

    fn oid_of_role(&self, role: &str) -> Option<u32> {
        self.oids().into_iter().find(|o| self.role_of(*o) == role)
    }

    fn member_descriptor(&self, oid: u32) -> Value {
        let label = state().user_labels.get(&oid).cloned();
        json!({"description": null, "role": self.role_of(oid), "oid": oid, "constantOid": true, "classId": self.class_id_of(oid), "userLabel": label, "owner": OID_ROOT})
    }

    /// Monitor-Objekt: Wert einer Eigenschaft aus den nativen `<Präfix>.…`-Parametern.
    fn monitor_values(&self, m: &Mon) -> Vec<(Id, Value)> {
        let native = |suffix: &str| -> Value {
            let name = format!("{}.{suffix}", m.prefix);
            let v = self.store.get(&name).unwrap_or(Value::Null);
            match self.full.parameters.iter().find(|p| p.name == name) {
                Some(spec) => to_wire(spec, &v),
                None => v,
            }
        };
        let mut out = vec![];
        for (id, name, _ty, _ro, _nl) in monitor_props(m.sender) {
            let v = match name {
                // Native Liste beginnt bei `AllUp` = 0; NcLinkStatus zählt ab 1.
                "linkStatus" => native(name).as_u64().map_or(Value::Null, |i| json!(i + 1)),
                // BCP-008: Sekunden (NcUint32); nativ Millisekunden.
                "statusReportingDelay" => native(name).as_f64().map_or(Value::Null, |ms| json!((ms / 1000.0).round() as u64)),
                _ => native(name),
            };
            out.push((id, v));
        }
        out
    }

    fn counters(&self, m: &Mon, native: &str) -> Value {
        let v = self.store.get(&format!("{}.{native}", m.prefix)).unwrap_or_else(|| json!([]));
        let items: Vec<Value> = v
            .as_array()
            .map(|a| a.iter().map(|c| json!({"name": c["name"], "description": c.get("description").cloned().unwrap_or(Value::Null), "value": c["value"].as_u64().unwrap_or(0)})).collect())
            .unwrap_or_default();
        ok_value(Value::Array(items))
    }

    fn worker_params(&self) -> Vec<&ParamSpec> {
        self.desc.parameters.iter().collect()
    }

    /// Alle Werte eines Objekts (Eigenschafts-Id → Wert).
    fn values(&self, oid: u32) -> Option<Vec<(Id, Value)>> {
        let cid = self.class_id_of(oid)?;
        let st = state();
        let mut v: Vec<(Id, Value)> = vec![
            ((1, 1), json!(cid)),
            ((1, 2), json!(oid)),
            ((1, 3), json!(true)),
            ((1, 4), if oid == OID_ROOT { Value::Null } else { json!(OID_ROOT) }),
            ((1, 5), json!(self.role_of(oid))),
            ((1, 6), st.user_labels.get(&oid).map_or(Value::Null, |s| json!(s))),
            ((1, 7), self.mon(oid).map_or(Value::Null, touchpoints_of)),
            ((1, 8), Value::Null),
        ];
        match oid {
            OID_ROOT => {
                // `member_descriptor` sperrt den Zustand selbst (std-Mutex, nicht wiedereintrittsfähig).
                drop(st);
                v.push(((2, 1), json!(true)));
                v.push(((2, 2), Value::Array(self.members(oid))));
            }
            OID_DEVICE_MANAGER => {
                let label = env_nonempty("OMP_LABEL").unwrap_or_else(|| "omp-node".into());
                let key = std::env::current_exe().ok().and_then(|p| p.file_name().map(|n| n.to_string_lossy().to_string())).unwrap_or_else(|| "omp-node".into());
                v.push(((3, 1), json!("v1.0.0")));
                v.push(((3, 2), json!({"name": "OpenMediaPlatform", "organizationId": null, "website": null})));
                v.push(((3, 3), json!({"name": "OMP Node", "key": key, "revisionLevel": crate::buildinfo::VERSION, "brandName": null, "uuid": null, "description": null})));
                v.push(((3, 4), json!(env_nonempty("OMP_INSTANCE_ID").unwrap_or_else(|| "0".into()))));
                v.push(((3, 5), st.inventory_code.as_ref().map_or(Value::Null, |s| json!(s))));
                v.push(((3, 6), json!(st.device_name.clone().unwrap_or(label))));
                v.push(((3, 7), st.device_role.as_ref().map_or(Value::Null, |s| json!(s))));
                v.push(((3, 8), json!({"generic": 1, "deviceSpecificDetails": null})));
                v.push(((3, 9), json!(1)));
                v.push(((3, 10), Value::Null));
            }
            OID_CLASS_MANAGER => {
                drop(st);
                v.push(((3, 1), Value::Array(self.classes.iter().map(|c| class_descriptor(&self.classes, c, false)).collect())));
                v.push(((3, 2), Value::Array(datatypes(&self.desc))));
                return Some(v);
            }
            OID_BULK_MANAGER => {}
            o if self.mon(o).is_some() => {
                v.push(((2, 1), json!(st.enabled.get(&oid).copied().unwrap_or(true))));
                drop(st);
                v.extend(self.monitor_values(&self.mons.iter().find(|m| m.oid == o).cloned().expect("Monitor")));
                return Some(v);
            }
            _ => {
                v.push(((2, 1), json!(st.enabled.get(&oid).copied().unwrap_or(true))));
                drop(st);
                for (i, spec) in self.worker_params().into_iter().enumerate() {
                    let native = self.store.get(&spec.name).unwrap_or(Value::Null);
                    v.push(((3, (i + 1) as u16), to_wire(spec, &native)));
                }
                return Some(v);
            }
        }
        Some(v)
    }

    fn props(&self, oid: u32) -> Vec<&PropDef> {
        self.class_id_of(oid).map(|c| class_props(&self.classes, &c)).unwrap_or_default()
    }

    fn get(&self, oid: u32, id: Id) -> Result<Value, Fail> {
        let values = self.values(oid).ok_or((st::BAD_OID, format!("OID {oid} unbekannt")))?;
        values.into_iter().find(|(i, _)| *i == id).map(|(_, v)| v).ok_or((st::PROPERTY_NOT_IMPLEMENTED, format!("Eigenschaft {}p{} unbekannt", id.0, id.1)))
    }

    fn set(&self, oid: u32, id: Id, value: &Value) -> Result<(), Fail> {
        self.class_id_of(oid).ok_or((st::BAD_OID, format!("OID {oid} unbekannt")))?;
        let def = self.props(oid).into_iter().find(|p| p.id == id).ok_or((st::PROPERTY_NOT_IMPLEMENTED, format!("Eigenschaft {}p{} unbekannt", id.0, id.1)))?;
        let text = |v: &Value| -> Result<Option<String>, Fail> {
            match v {
                Value::Null => Ok(None),
                Value::String(s) => Ok(Some(s.clone())),
                _ => Err((st::PARAMETER_ERROR, "Zeichenkette erwartet".into())),
            }
        };
        if id == (1, 6) {
            let t = text(value)?;
            let mut s = state();
            match t {
                Some(t) => s.user_labels.insert(oid, t),
                None => s.user_labels.remove(&oid),
            };
            return Ok(());
        }
        match (oid, id) {
            (o, (2, 1)) if o == OID_WORKER || self.mon(o).is_some() => {
                state().enabled.insert(o, value.as_bool().ok_or((st::PARAMETER_ERROR, "Wahrheitswert erwartet".into()))?);
                return Ok(());
            }
            (o, (3, 3)) if self.mon(o).is_some() => {
                let secs = value.as_u64().ok_or((st::PARAMETER_ERROR, "ganze Sekunden erwartet".into()))?;
                let prefix = self.mon(o).expect("Monitor").prefix.clone();
                return self.store.set(&format!("{prefix}.statusReportingDelay"), json!(secs * 1000)).map_err(|_| (st::PARAMETER_ERROR, "Wert abgelehnt".into()));
            }
            (o, (4, 14)) if self.mon(o).is_some() => {
                let b = value.as_bool().ok_or((st::PARAMETER_ERROR, "Wahrheitswert erwartet".into()))?;
                let prefix = self.mon(o).expect("Monitor").prefix.clone();
                return self.store.set(&format!("{prefix}.autoResetCountersAndMessages"), json!(b)).map_err(|_| (st::PARAMETER_ERROR, "Wert abgelehnt".into()));
            }
            (OID_DEVICE_MANAGER, (3, 5)) => {
                state().inventory_code = text(value)?;
                return Ok(());
            }
            (OID_DEVICE_MANAGER, (3, 6)) => {
                state().device_name = text(value)?;
                return Ok(());
            }
            (OID_DEVICE_MANAGER, (3, 7)) => {
                state().device_role = text(value)?;
                return Ok(());
            }
            _ => {}
        }
        if def.ro {
            return Err((st::READONLY, format!("Eigenschaft {} ist schreibgeschützt", def.name)));
        }
        if oid == OID_WORKER && id.0 == 3 {
            let spec = self.worker_params().get(id.1 as usize - 1).copied().ok_or((st::PROPERTY_NOT_IMPLEMENTED, "Eigenschaft unbekannt".into()))?;
            let native = from_wire(spec, value).map_err(|m| (st::PARAMETER_ERROR, m))?;
            return match self.store.set(&spec.name, native) {
                Ok(()) => Ok(()),
                Err(SetError::ReadOnly) => Err((st::READONLY, format!("{} ist schreibgeschützt", spec.name))),
                Err(SetError::Invalid) => Err((st::PARAMETER_ERROR, format!("Wert für {} abgelehnt", spec.name))),
                Err(SetError::Rejected(reason)) => Err((st::PARAMETER_ERROR, reason)),
                Err(SetError::Unknown) => Err((st::PROPERTY_NOT_IMPLEMENTED, format!("{} unbekannt", spec.name))),
            };
        }
        Err((st::READONLY, "schreibgeschützt".into()))
    }

    // --- Block-Suche -------------------------------------------------------------------------------------------------

    fn members(&self, oid: u32) -> Vec<Value> {
        if oid == OID_ROOT { self.oids().into_iter().filter(|o| *o != OID_ROOT).map(|o| self.member_descriptor(o)).collect() } else { vec![] }
    }

    fn block_method(&self, oid: u32, index: u16, args: &Value) -> Value {
        if oid != OID_ROOT {
            return err(st::METHOD_NOT_IMPLEMENTED, "kein Block");
        }
        let members = self.members(oid);
        let flag = |k: &str, d: bool| args.get(k).and_then(Value::as_bool).unwrap_or(d);
        match index {
            1 => ok_value(Value::Array(members)),
            2 => {
                let Some(path) = args.get("path").and_then(Value::as_array) else { return err(st::BAD_COMMAND, "path fehlt") };
                // Relativ zum Block: genau ein Segment (die Blätter liegen direkt unter root).
                let want: Vec<&str> = path.iter().filter_map(Value::as_str).collect();
                if want.len() == 1 { ok_value(Value::Array(members.into_iter().filter(|m| m["role"] == want[0]).collect())) } else { ok_value(json!([])) }
            }
            3 => {
                let Some(role) = args.get("role").and_then(Value::as_str) else { return err(st::BAD_COMMAND, "role fehlt") };
                let (cs, whole) = (flag("caseSensitive", true), flag("matchWholeString", true));
                let norm = |s: &str| if cs { s.to_string() } else { s.to_lowercase() };
                let needle = norm(role);
                ok_value(Value::Array(
                    members
                        .into_iter()
                        .filter(|m| {
                            let r = norm(m["role"].as_str().unwrap_or(""));
                            if whole { r == needle } else { r.contains(&needle) }
                        })
                        .collect(),
                ))
            }
            4 => {
                let Some(cid) = args.get("classId").and_then(Value::as_array) else { return err(st::BAD_COMMAND, "classId fehlt") };
                let cid: Vec<i64> = cid.iter().filter_map(Value::as_i64).collect();
                let derived = flag("includeDerived", false);
                ok_value(Value::Array(
                    members
                        .into_iter()
                        .filter(|m| {
                            let mc: Vec<i64> = m["classId"].as_array().map(|a| a.iter().filter_map(Value::as_i64).collect()).unwrap_or_default();
                            mc == cid || (derived && mc.starts_with(&cid))
                        })
                        .collect(),
                ))
            }
            _ => err(st::METHOD_NOT_IMPLEMENTED, "Methode unbekannt"),
        }
    }

    // --- Ausführen ---------------------------------------------------------------------------------------------------

    /// Führt eine Methode aus; Ergebnis ist das `result`-Objekt der CommandResponse (IS-12) bzw. der Antwortkörper (IS-14).
    pub fn exec(&self, oid: u32, method: Id, args: &Value) -> Value {
        let Some(cid) = self.class_id_of(oid) else { return err(st::BAD_OID, format!("OID {oid} unbekannt")) };
        if !class_methods(&self.classes, &cid).iter().any(|m| m.id == method) {
            return err(st::METHOD_NOT_IMPLEMENTED, format!("Methode {}m{} nicht implementiert", method.0, method.1));
        }
        let prop_id = || args.get("id").and_then(parse_id);
        match method {
            (1, 1) => match prop_id() {
                Some(id) => self.get(oid, id).map(ok_value).unwrap_or_else(fail_to_result),
                None => err(st::BAD_COMMAND, "id fehlt oder ungültig"),
            },
            (1, 2) => match (prop_id(), args.get("value")) {
                (Some(id), Some(v)) => self.set(oid, id, v).map(|()| ok()).unwrap_or_else(fail_to_result),
                _ => err(st::BAD_COMMAND, "id oder value fehlt"),
            },
            (1, 3) | (1, 7) => {
                let Some(id) = prop_id() else { return err(st::BAD_COMMAND, "id fehlt oder ungültig") };
                let Some(def) = self.props(oid).into_iter().find(|p| p.id == id) else { return err(st::PROPERTY_NOT_IMPLEMENTED, "Eigenschaft unbekannt") };
                if !def.seq {
                    return err(st::INVALID_REQUEST, "Eigenschaft ist keine Folge");
                }
                let value = match self.get(oid, id) {
                    Ok(v) => v,
                    Err(f) => return fail_to_result(f),
                };
                let items = value.as_array().cloned();
                if method.1 == 7 {
                    return json!({"status": st::OK, "value": items.map(|a| a.len())});
                }
                let Some(index) = args.get("index").and_then(Value::as_u64) else { return err(st::BAD_COMMAND, "index fehlt") };
                match items.and_then(|a| a.get(index as usize).cloned()) {
                    Some(v) => ok_value(v),
                    None => err(st::INDEX_OUT_OF_BOUNDS, "Index außerhalb"),
                }
            }
            (1, 4) | (1, 5) | (1, 6) => {
                let Some(id) = prop_id() else { return err(st::BAD_COMMAND, "id fehlt oder ungültig") };
                match self.props(oid).into_iter().find(|p| p.id == id) {
                    None => err(st::PROPERTY_NOT_IMPLEMENTED, "Eigenschaft unbekannt"),
                    Some(d) if !d.seq => err(st::INVALID_REQUEST, "Eigenschaft ist keine Folge"),
                    Some(_) => err(st::READONLY, "Folge ist schreibgeschützt"),
                }
            }
            (2, i) if oid == OID_ROOT => self.block_method(oid, i, args),
            (3, 1) if oid == OID_CLASS_MANAGER => {
                let Some(cid) = args.get("classId").and_then(Value::as_array).map(|a| a.iter().filter_map(Value::as_i64).map(|n| n as i32).collect::<Vec<_>>()) else { return err(st::BAD_COMMAND, "classId fehlt") };
                match find_class(&self.classes, &cid) {
                    Some(c) => ok_value(class_descriptor(&self.classes, c, args.get("includeInherited").and_then(Value::as_bool).unwrap_or(false))),
                    None => err(st::PARAMETER_ERROR, "Klasse unbekannt"),
                }
            }
            (3, 2) if oid == OID_CLASS_MANAGER => {
                let Some(name) = args.get("name").and_then(Value::as_str) else { return err(st::BAD_COMMAND, "name fehlt") };
                match datatype_by_name(&datatypes(&self.desc), name, args.get("includeInherited").and_then(Value::as_bool).unwrap_or(false)) {
                    Some(d) => ok_value(d),
                    None => err(st::PARAMETER_ERROR, "Datentyp unbekannt"),
                }
            }
            (3, i) if oid == OID_BULK_MANAGER => self.bulk_method(i, args),
            (3, i) if oid == OID_WORKER => self.invoke_worker(i, args),
            (4, i) if self.mon(oid).is_some() => {
                let m = self.mon(oid).expect("Monitor").clone();
                match (m.sender, i) {
                    (false, 1) => self.counters(&m, "lostPacketCounters"),
                    (false, 2) => self.counters(&m, "latePacketCounters"),
                    (true, 1) => self.counters(&m, "transmissionErrorCounters"),
                    (false, 3) | (true, 2) => match self.store.invoke(&format!("{}.resetCountersAndMessages", m.prefix), &Map::new()) {
                        Ok(()) => ok(),
                        Err(InvokeError::Message(e)) => err(st::DEVICE_ERROR, e),
                        Err(InvokeError::Unknown) => err(st::METHOD_NOT_IMPLEMENTED, "nicht vorhanden"),
                    },
                    _ => err(st::METHOD_NOT_IMPLEMENTED, "Methode unbekannt"),
                }
            }
            _ => err(st::METHOD_NOT_IMPLEMENTED, "Methode nicht implementiert"),
        }
    }

    fn invoke_worker(&self, index: u16, args: &Value) -> Value {
        let Some(spec) = self.desc.methods.get(index as usize - 1) else { return err(st::METHOD_NOT_IMPLEMENTED, "Methode unbekannt") };
        let arg_names = unique_names(spec.args.iter().map(|a| a.name.clone()));
        let mut map = Map::new();
        for (a, an) in spec.args.iter().zip(&arg_names) {
            let Some(w) = args.get(an) else { return err(st::BAD_COMMAND, format!("Argument {an} fehlt")) };
            // Argumente mit Aufzählung oder Wertebereich kennt das native Format nicht — nur der Typ wird geprüft.
            let probe = ParamSpec { name: a.name.clone(), kind: a.kind, unit: None, range: None, readonly: false };
            let native = match a.kind {
                ParamType::Enum => w.clone(),
                _ => match from_wire(&probe, w) {
                    Ok(n) => n,
                    Err(m) => return err(st::PARAMETER_ERROR, format!("Argument {an}: {m}")),
                },
            };
            map.insert(a.name.clone(), native);
        }
        match self.store.invoke(&spec.name, &map) {
            Ok(()) => ok(),
            Err(InvokeError::Unknown) => err(st::METHOD_NOT_IMPLEMENTED, format!("Methode {} nicht bekannt", spec.name)),
            Err(InvokeError::Message(m)) => err(st::DEVICE_ERROR, m),
        }
    }

    // --- Bulk-Eigenschaften (IS-14 / NcBulkPropertiesManager) --------------------------------------------------------

    /// Alle Eigenschaften eines Objekts mit Wert: eine Sicherung umfasst sie vollständig (IS-14, „full backup“); beim
    /// Wiederherstellen werden schreibgeschützte übersprungen und gemeldet.
    fn config_props(&self, oid: u32) -> Vec<(Id, Value, &PropDef)> {
        let values = self.values(oid).unwrap_or_default();
        self.props(oid).into_iter().filter_map(|p| values.iter().find(|(i, _)| *i == p.id).map(|(_, v)| (p.id, v.clone(), p))).collect()
    }

    fn path_of(&self, oid: u32) -> Vec<String> {
        if oid == OID_ROOT { vec!["root".into()] } else { vec!["root".into(), self.role_of(oid)] }
    }

    fn oid_by_path(&self, path: &[String]) -> Option<u32> {
        match path {
            [r] if r == "root" => Some(OID_ROOT),
            [r, role] if r == "root" => self.oid_of_role(role).filter(|o| *o != OID_ROOT),
            _ => None,
        }
    }

    fn oids_under(&self, path: &[String], recurse: bool) -> Vec<u32> {
        let Some(base) = self.oid_by_path(path) else { return vec![] };
        if recurse && base == OID_ROOT { self.oids() } else { vec![base] }
    }

    pub fn bulk_get(&self, path: &[String], recurse: bool, descriptors: bool) -> Result<Value, Fail> {
        let oids = self.oids_under(path, recurse);
        if oids.is_empty() {
            return Err((st::PARAMETER_ERROR, format!("Rollenpfad {} unbekannt", path.join("."))));
        }
        let holders: Vec<Value> = oids
            .into_iter()
            .filter(|oid| descriptors || *oid != OID_CLASS_MANAGER)
            .map(|oid| {
                let values: Vec<Value> = self
                    .config_props(oid)
                    .into_iter()
                    .map(|(id, v, def)| json!({"id": id_json(id), "descriptor": if descriptors { def.descriptor() } else { Value::Null }, "value": v}))
                    .collect();
                json!({"path": self.path_of(oid), "dependencyPaths": [], "allowedMembersClasses": [], "values": values, "isRebuildable": false})
            })
            .collect();
        Ok(json!({"validationFingerprint": null, "values": holders}))
    }

    /// Prüft (und setzt mit `apply`) einen Datensatz. Rückgabe: Liste `NcObjectPropertiesSetValidation`.
    pub fn bulk_set(&self, path: &[String], recurse: bool, _restore_mode: u64, data_set: &Value, apply: bool) -> Result<Value, Fail> {
        let scope = self.oids_under(path, recurse);
        if scope.is_empty() {
            return Err((st::PARAMETER_ERROR, format!("Rollenpfad {} unbekannt", path.join("."))));
        }
        let Some(holders) = data_set.get("values").and_then(Value::as_array) else { return Err((st::BAD_COMMAND, "dataSet.values fehlt".into())) };
        let mut results = vec![];
        for h in holders {
            let hpath: Vec<String> = h.get("path").and_then(Value::as_array).map(|a| a.iter().filter_map(|s| s.as_str().map(str::to_string)).collect()).unwrap_or_default();
            let mut notices: Vec<Value> = vec![];
            let notice = |id: Id, name: &str, ty: u16, msg: String| json!({"id": id_json(id), "name": name, "noticeType": ty, "noticeMessage": msg});
            let oid = self.oid_by_path(&hpath).filter(|o| scope.contains(o));
            let Some(oid) = oid else {
                // Außerhalb des Wiederherstellungsbereichs (Ziel + Unterpfade ∩ Datensatz): nicht Teil der Antwort.
                if self.oid_by_path(&hpath).is_none() {
                    results.push(json!({"path": hpath, "status": 404, "notices": [], "statusMessage": "Rollenpfad nicht gefunden"}));
                }
                continue;
            };
            // Rebuild: Dieses Modell ist nicht umbaubar (isRebuildable=false). Schreibbare Eigenschaften werden gesetzt,
            // alles andere wird als Hinweis gemeldet (IS-14, Backup & restore).
            let defs = self.props(oid);
            let mut todo: Vec<(Id, Value)> = vec![];
            for pv in h.get("values").and_then(Value::as_array).cloned().unwrap_or_default() {
                let Some(id) = pv.get("id").and_then(parse_id) else {
                    notices.push(notice((0, 0), "", 400, "Eigenschafts-Id fehlt".into()));
                    continue;
                };
                let Some(def) = defs.iter().find(|d| d.id == id) else {
                    notices.push(notice(id, "", 400, "Eigenschaft unbekannt".into()));
                    continue;
                };
                let value = pv.get("value").cloned().unwrap_or(Value::Null);
                if def.ro {
                    // Gesicherte, aber nicht schreibbare Eigenschaft: nur melden, wenn sie abweicht.
                    let current = self.values(oid).unwrap_or_default().into_iter().find(|(i, _)| *i == id).map(|(_, v)| v);
                    if current.as_ref() != Some(&value) {
                        notices.push(notice(id, &def.name, 300, "schreibgeschützt, übersprungen".into()));
                    }
                    continue;
                }
                if let Err(m) = check_type(def, &value) {
                    notices.push(notice(id, &def.name, 400, m));
                    continue;
                }
                if oid == OID_WORKER
                    && id.0 == 3
                    && let Some(spec) = self.worker_params().get(id.1 as usize - 1)
                    && let Err(m) = from_wire(spec, &value)
                {
                    notices.push(notice(id, &def.name, 400, m));
                    continue;
                }
                todo.push((id, value));
            }
            let failed = notices.iter().any(|n| n["noticeType"] == 400);
            if apply && !failed {
                for (id, value) in &todo {
                    if let Err((_, m)) = self.set(oid, *id, value) {
                        notices.push(notice(*id, "", 400, m));
                    }
                }
            }
            let failed = notices.iter().any(|n| n["noticeType"] == 400);
            results.push(json!({"path": hpath, "status": if failed { 400 } else { 200 }, "notices": notices, "statusMessage": null}));
        }
        Ok(Value::Array(results))
    }

    fn bulk_method(&self, index: u16, args: &Value) -> Value {
        let path: Vec<String> = args.get("path").and_then(Value::as_array).map(|a| a.iter().filter_map(|s| s.as_str().map(str::to_string)).collect()).unwrap_or_default();
        let flag = |k: &str| args.get(k).and_then(Value::as_bool);
        match index {
            1 => self.bulk_get(&path, flag("recurse").unwrap_or(true), flag("includeDescriptors").unwrap_or(true)).map(ok_value).unwrap_or_else(fail_to_result),
            2 | 3 => {
                let Some(ds) = args.get("dataSet") else { return err(st::BAD_COMMAND, "dataSet fehlt") };
                let mode = args.get("restoreMode").and_then(Value::as_u64).unwrap_or(0);
                self.bulk_set(&path, flag("recurse").unwrap_or(true), mode, ds, index == 3).map(ok_value).unwrap_or_else(fail_to_result)
            }
            _ => err(st::METHOD_NOT_IMPLEMENTED, "Methode unbekannt"),
        }
    }
}

// ---------------------------------------------------------------------------------------------------------------------
// IS-12: Nachrichten
// ---------------------------------------------------------------------------------------------------------------------

mod msg {
    pub const COMMAND: u64 = 0;
    pub const COMMAND_RESPONSE: u64 = 1;
    pub const NOTIFICATION: u64 = 2;
    pub const SUBSCRIPTION: u64 = 3;
    pub const SUBSCRIPTION_RESPONSE: u64 = 4;
    pub const ERROR: u64 = 5;
}

fn error_message(status: u16, text: &str) -> String {
    json!({"messageType": msg::ERROR, "status": status, "errorMessage": text}).to_string()
}

/// Eine IS-12-Sitzung (eine WebSocket-Verbindung): Abos und zuletzt gemeldete Werte.
pub struct Session {
    store: Arc<dyn ParamStore>,
    subscribed: Vec<u32>,
    last: BTreeMap<u32, Vec<(Id, Value)>>,
    access: Access,
}

/// Was eine IS-12-Verbindung darf. Ohne IS-10 bzw. mit Node-Token alles.
#[derive(Debug, Clone, Copy, Default)]
pub struct Access {
    pub read_only: bool,
    /// Ablauf des Tokens (Unix-Sekunden).
    pub expires: Option<u64>,
}

impl Access {
    fn expired(self) -> bool {
        let now = std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).map_or(0, |d| d.as_secs());
        self.expires.is_some_and(|e| e <= now)
    }
}

/// Lesende Methoden: Get/GetSequence*, Block-Suche, Klassen-/Datentypauskunft, Sicherung lesen und prüfen, Zähler holen.
fn is_read_method(oid: u32, id: Id) -> bool {
    matches!((oid, id), (_, (1, 1 | 3 | 7)) | (1, (2, _)) | (3 | 4, (3, 1 | 2)) | (6.., (4, 1 | 2)))
}

impl Session {
    pub fn new(store: Arc<dyn ParamStore>) -> Self {
        Self { store, subscribed: vec![], last: BTreeMap::new(), access: Access::default() }
    }

    pub fn set_access(&mut self, access: Access) {
        self.access = access;
    }

    /// Verarbeitet eine eingehende Text-Nachricht, liefert die Antworten.
    pub fn on_text(&mut self, text: &str) -> Vec<String> {
        let Ok(v) = serde_json::from_str::<Value>(text) else { return vec![error_message(st::BAD_COMMAND, "ungültiges JSON")] };
        let Some(mt) = v.get("messageType").and_then(Value::as_u64) else { return vec![error_message(st::BAD_COMMAND, "messageType fehlt")] };
        match mt {
            msg::COMMAND => {
                let Some(cmds) = v.get("commands").and_then(Value::as_array) else { return vec![error_message(st::BAD_COMMAND, "commands fehlt")] };
                let model = Model::new(self.store.as_ref());
                let mut responses = vec![];
                for c in cmds {
                    let handle = c.get("handle").and_then(Value::as_u64).filter(|h| (1..=65535).contains(h));
                    let oid = c.get("oid").and_then(Value::as_u64).filter(|o| *o >= 1);
                    let mid = c.get("methodId").and_then(parse_id);
                    let (Some(handle), Some(oid), Some(mid)) = (handle, oid, mid) else {
                        return vec![error_message(st::BAD_COMMAND, "handle, oid und methodId erforderlich")];
                    };
                    let args = c.get("arguments").cloned().unwrap_or_else(|| json!({}));
                    let denied = self.access.expired() || (self.access.read_only && !is_read_method(oid as u32, mid));
                    let result = if denied {
                        json!({"status": st::UNAUTHORIZED, "errorMessage": "token expired or without write access"})
                    } else {
                        model.exec(oid as u32, mid, &args)
                    };
                    responses.push(json!({"handle": handle, "result": result}));
                }
                let mut out = vec![json!({"messageType": msg::COMMAND_RESPONSE, "responses": responses}).to_string()];
                // Änderungen durch diesen Befehl sofort melden, nicht erst im nächsten Takt.
                out.extend(self.on_tick());
                out
            }
            msg::SUBSCRIPTION => {
                let Some(list) = v.get("subscriptions").and_then(Value::as_array) else { return vec![error_message(st::BAD_COMMAND, "subscriptions fehlt")] };
                let model = Model::new(self.store.as_ref());
                let known = model.oids();
                let valid: Vec<u32> = list.iter().filter_map(Value::as_u64).filter_map(|o| u32::try_from(o).ok()).filter(|o| known.contains(o)).collect();
                // Die Liste ersetzt die bisherige. Grundstand sofort merken, damit nur echte Änderungen gemeldet werden.
                self.last = valid.iter().filter_map(|o| model.values(*o).map(|vals| (*o, vals))).collect();
                self.subscribed = valid.clone();
                vec![json!({"messageType": msg::SUBSCRIPTION_RESPONSE, "subscriptions": valid}).to_string()]
            }
            _ => vec![error_message(st::BAD_COMMAND, "unerwarteter messageType")],
        }
    }

    /// Meldet Änderungen abonnierter Objekte als `PropertyChanged` (Ereignis 1e1).
    pub fn on_tick(&mut self) -> Vec<String> {
        if self.subscribed.is_empty() || self.access.expired() {
            return vec![];
        }
        let model = Model::new(self.store.as_ref());
        let mut notes = vec![];
        for oid in self.subscribed.clone() {
            let Some(now) = model.values(oid) else { continue };
            let before = self.last.get(&oid).cloned().unwrap_or_default();
            for (id, value) in &now {
                if before.iter().find(|(i, _)| i == id).is_none_or(|(_, old)| old != value) {
                    notes.push(json!({"oid": oid, "eventId": {"level": 1, "index": 1},
                        "eventData": {"propertyId": id_json(*id), "changeType": 0, "value": value, "sequenceItemIndex": null}}));
                }
            }
            self.last.insert(oid, now);
        }
        if notes.is_empty() { vec![] } else { vec![json!({"messageType": msg::NOTIFICATION, "notifications": notes}).to_string()] }
    }
}

/// Prüft den Verbindungsaufbau und merkt sich in der Sitzung, was er darf: Node-Token (Header oder `?token=`), sonst bei
/// eingeschaltetem IS-10 ein Bearer-Token (Header oder `?access_token=`, BCP-003-02) mit Recht auf `ncp`.
fn session_access(session: &Arc<Mutex<Session>>) -> impl Fn(&crate::wsserver::Request) -> bool + use<> {
    let session = session.clone();
    move |req| {
        let want = crate::nodeauth::token();
        let query = |name: &str| req.path.split_once('?').and_then(|(_, q)| q.split('&').find_map(|kv| kv.strip_prefix(name)?.strip_prefix('=')));
        // WebSocket-Clients im Browser können keine Header setzen: zusätzlich `?token=`.
        let node_token = want.is_some_and(|w| {
            crate::nodeauth::authorized(want, &req.headers) || query("token").is_some_and(|t| crate::nodeauth::ct_eq(t.as_bytes(), w.as_bytes()))
        });
        let Some(verifier) = crate::authz::verifier() else { return want.is_none() || node_token };
        if node_token {
            return true;
        }
        let header = req.headers.iter().find(|(k, _)| k == "authorization").and_then(|(_, v)| crate::authz::bearer(v));
        let Some(token) = header.or_else(|| query("access_token")) else { return false };
        let Ok(claims) = verifier.verify_waiting(token) else { return false };
        let Some(write) = claims.ncp() else { return false };
        session.lock().unwrap_or_else(|e| e.into_inner()).set_access(Access { read_only: !write, expires: Some(claims.expires()) });
        true
    }
}

/// Startet den IS-12-Listener (`addr`, Port 0 = frei). Liefert den gebundenen Port.
pub fn spawn_ws(addr: &str, store: Arc<dyn ParamStore>) -> std::io::Result<u16> {
    crate::wsserver::spawn(addr, move |stream| {
        let session = Arc::new(Mutex::new(Session::new(store.clone())));
        let (a, b) = (session.clone(), session);
        let granted = session_access(&a);
        crate::wsserver::serve_connection(
            stream,
            &|req| granted(req),
            move |t| a.lock().unwrap_or_else(|e| e.into_inner()).on_text(t),
            move || b.lock().unwrap_or_else(|e| e.into_inner()).on_tick(),
        );
    })
}

// ---------------------------------------------------------------------------------------------------------------------
// IS-14: REST
// ---------------------------------------------------------------------------------------------------------------------

fn http_status(result_status: u16) -> u16 {
    match result_status {
        200 => 200,
        404 => 404,
        400 | 405 | 406 | 414 | 417 => 400,
        _ => 500,
    }
}

fn result_to_http(result: Value) -> (u16, Value) {
    (http_status(result["status"].as_u64().unwrap_or(500) as u16), result)
}

fn parse_prop_id(s: &str) -> Option<Id> {
    let (l, i) = s.split_once('p')?;
    Some((l.parse().ok()?, i.parse().ok()?))
}

fn parse_method_id(s: &str) -> Option<Id> {
    let (l, i) = s.split_once('m')?;
    Some((l.parse().ok()?, i.parse().ok()?))
}

/// Grobe Typprüfung für Werte aus einem Datensatz (Grundtypen und Aufzählungen); Strukturen prüft die Eigenschaft selbst.
fn check_type(def: &PropDef, value: &Value) -> Result<(), String> {
    if value.is_null() {
        return if def.nullable { Ok(()) } else { Err(format!("{}: null nicht erlaubt", def.name)) };
    }
    let one = |v: &Value| match def.ty.as_str() {
        "NcString" | "NcName" | "NcUri" | "NcRegex" | "NcUuid" => v.is_string(),
        "NcBoolean" => v.is_boolean(),
        t if t.starts_with("NcInt") || t.starts_with("NcUint") || t.starts_with("OmpEnum_") => v.is_i64() || v.is_u64(),
        t if t.starts_with("NcFloat") => v.is_number(),
        _ => true,
    };
    let ok = if def.seq { value.as_array().is_some_and(|a| a.iter().all(one)) } else { one(value) };
    if ok { Ok(()) } else { Err(format!("{}: Wert hat nicht den Typ {}", def.name, def.ty)) }
}

fn query_flag(query: &str, key: &str) -> bool {
    !query.split('&').any(|kv| kv.split_once('=').is_some_and(|(k, v)| k == key && v == "false"))
}

/// Bearbeitet eine Anfrage an die Configuration API (`/x-nmos/configuration/…`); `None` für fremde Pfade.
pub fn is14_route(method: &str, url: &str, body: &[u8], store: &dyn ParamStore) -> Option<(u16, Value)> {
    let (path, query) = url.split_once('?').unwrap_or((url, ""));
    if method == "GET" && path.trim_end_matches('/') == "/x-nmos" && enabled() {
        return Some((200, json!(["configuration/"])));
    }
    let rest = path.strip_prefix("/x-nmos/configuration")?;
    if !enabled() {
        return Some((404, json!({"status": 404, "errorMessage": "IS-14 ist abgeschaltet (OMP_NCP=0)"})));
    }
    let bad = |code: u16, m: &str| Some((code, json!({"status": code, "errorMessage": m, "code": code, "error": m, "debug": null})));
    let rest = rest.trim_matches('/');
    let segs: Vec<&str> = if rest.is_empty() { vec![] } else { rest.split('/').collect() };
    if method == "OPTIONS" {
        return Some((200, Value::Null));
    }
    let model = Model::new(store);
    match segs.as_slice() {
        [] => Some((200, json!(["v1.0/"]))),
        ["v1.0"] if method == "GET" => Some((200, json!(["rolePaths/"]))),
        ["v1.0", "rolePaths"] if method == "GET" => Some((200, json!(model.oids().iter().map(|o| format!("{}/", model.path_of(*o).join("."))).collect::<Vec<_>>()))),
        ["v1.0", "rolePaths", rp, tail @ ..] => {
            let rolepath: Vec<String> = rp.split('.').map(str::to_string).collect();
            let Some(oid) = model.oid_by_path(&rolepath) else { return bad(404, "Rollenpfad unbekannt") };
            let cid = model.class_id_of(oid)?;
            let body_json = || serde_json::from_slice::<Value>(body).map_err(|_| ());
            match (method, tail) {
                ("GET", []) => Some((200, json!(["bulkProperties/", "descriptor/", "methods/", "properties/"]))),
                ("GET", ["bulkProperties"]) => Some(match model.bulk_get(&rolepath, query_flag(query, "recurse"), query_flag(query, "includeDescriptors")) {
                    Ok(v) => (200, ok_value(v)),
                    Err(f) => result_to_http(fail_to_result(f)),
                }),
                ("PATCH" | "PUT", ["bulkProperties"]) => {
                    let Ok(b) = body_json() else { return bad(400, "ungültiges JSON") };
                    let Some(a) = b.get("arguments") else { return bad(400, "arguments fehlt") };
                    let Some(ds) = a.get("dataSet") else { return bad(400, "arguments.dataSet fehlt") };
                    let recurse = a.get("recurse").and_then(Value::as_bool).unwrap_or(true);
                    let mode = a.get("restoreMode").and_then(Value::as_u64).unwrap_or(0);
                    Some(match model.bulk_set(&rolepath, recurse, mode, ds, method == "PUT") {
                        Ok(v) => (200, ok_value(v)),
                        Err(f) => result_to_http(fail_to_result(f)),
                    })
                }
                ("GET", ["descriptor"]) => find_class(&model.classes, &cid).map(|c| (200, ok_value(class_descriptor(&model.classes, c, true)))),
                ("GET", ["methods"]) => Some((200, json!(class_methods(&model.classes, &cid).iter().map(|m| format!("{}m{}/", m.id.0, m.id.1)).collect::<Vec<_>>()))),
                ("PATCH", ["methods", mid]) => {
                    let Some(mid) = parse_method_id(mid) else { return bad(400, "methodId ungültig") };
                    let Ok(b) = body_json() else { return bad(400, "ungültiges JSON") };
                    let Some(a) = b.get("arguments") else { return bad(400, "arguments fehlt") };
                    Some(result_to_http(model.exec(oid, mid, a)))
                }
                ("GET", ["properties"]) => Some((200, json!(model.props(oid).iter().map(|p| format!("{}p{}/", p.id.0, p.id.1)).collect::<Vec<_>>()))),
                ("GET", ["properties", pid]) => parse_prop_id(pid).filter(|id| model.props(oid).iter().any(|p| p.id == *id)).map(|_| (200, json!(["descriptor/", "value/"]))).or(Some((404, json!({"status": 404, "errorMessage": "Eigenschaft unbekannt"})))),
                ("GET", ["properties", pid, "descriptor"]) => {
                    let id = parse_prop_id(pid)?;
                    match model.props(oid).into_iter().find(|p| p.id == id) {
                        // Antwortform laut Beispiel der Spezifikation: der Datentyp der Eigenschaft (NcDatatypeDescriptor)
                        Some(p) => match datatype_by_name(&datatypes(&model.desc), &p.ty, true) {
                            Some(d) => Some((200, ok_value(d))),
                            None => bad(404, "Datentyp unbekannt"),
                        },
                        None => bad(404, "Eigenschaft unbekannt"),
                    }
                }
                ("GET", ["properties", pid, "value"]) => {
                    let id = parse_prop_id(pid)?;
                    Some(result_to_http(model.get(oid, id).map(ok_value).unwrap_or_else(fail_to_result)))
                }
                ("PUT", ["properties", pid, "value"]) => {
                    let id = parse_prop_id(pid)?;
                    let Ok(b) = body_json() else { return bad(400, "ungültiges JSON") };
                    let Some(v) = b.get("value") else { return bad(400, "value fehlt") };
                    Some(result_to_http(model.set(oid, id, v).map(|()| ok()).unwrap_or_else(fail_to_result)))
                }
                _ => bad(404, "nicht gefunden"),
            }
        }
        _ => bad(404, "nicht gefunden"),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::descriptor::{MethodArg, MethodSpec};
    use std::sync::atomic::{AtomicBool, AtomicI64, Ordering};

    struct Fake {
        gain: Mutex<f64>,
        mode: Mutex<String>,
        label: Mutex<String>,
        ran: AtomicBool,
        count: AtomicI64,
    }

    impl Fake {
        fn new() -> Arc<Self> {
            Arc::new(Self { gain: Mutex::new(0.0), mode: Mutex::new("a".into()), label: Mutex::new("x".into()), ran: AtomicBool::new(false), count: AtomicI64::new(7) })
        }
    }

    impl ParamStore for Fake {
        fn descriptor(&self) -> Descriptor {
            let p = |name: &str, kind, range, readonly| ParamSpec { name: name.into(), kind, unit: None, range, readonly };
            Descriptor {
                parameters: vec![
                    p("gain", ParamType::Number, Some(Range::Number { min: -60.0, max: 12.0 }), false),
                    p("mode", ParamType::Enum, Some(Range::Enum { values: vec!["a".into(), "b".into(), "c".into()] }), false),
                    p("label", ParamType::String, None, false),
                    p("monitor.count", ParamType::Number, None, true),
                ],
                methods: vec![MethodSpec { name: "reset".into(), args: vec![] }, MethodSpec { name: "go".into(), args: vec![MethodArg { name: "frames".into(), kind: ParamType::Number }] }],
                latency: None,
            }
        }
        fn get(&self, name: &str) -> Option<Value> {
            Some(match name {
                "gain" => json!(*self.gain.lock().unwrap()),
                "mode" => json!(*self.mode.lock().unwrap()),
                "label" => json!(*self.label.lock().unwrap()),
                "monitor.count" => json!(self.count.load(Ordering::SeqCst)),
                _ => return None,
            })
        }
        fn set(&self, name: &str, value: Value) -> Result<(), SetError> {
            match name {
                "gain" => *self.gain.lock().unwrap() = value.as_f64().ok_or(SetError::Invalid)?,
                "mode" => *self.mode.lock().unwrap() = value.as_str().ok_or(SetError::Invalid)?.into(),
                "label" => *self.label.lock().unwrap() = value.as_str().ok_or(SetError::Invalid)?.into(),
                "monitor.count" => return Err(SetError::ReadOnly),
                _ => return Err(SetError::Unknown),
            }
            Ok(())
        }
        fn invoke(&self, name: &str, _args: &Map<String, Value>) -> Result<(), InvokeError> {
            match name {
                "reset" => {
                    self.ran.store(true, Ordering::SeqCst);
                    Ok(())
                }
                "go" => Err(InvokeError::Message("kaputt".into())),
                _ => Err(InvokeError::Unknown),
            }
        }
    }

    fn cmd(oid: u32, level: u16, index: u16, args: Value) -> Value {
        json!({"messageType": 0, "commands": [{"handle": 1, "oid": oid, "methodId": {"level": level, "index": index}, "arguments": args}]})
    }

    fn result(s: &mut Session, m: Value) -> Value {
        let out = s.on_text(&m.to_string());
        let v: Value = serde_json::from_str(&out[0]).unwrap();
        assert_eq!(v["messageType"], 1, "{v}");
        v["responses"][0]["result"].clone()
    }

    #[test]
    fn root_block_members_and_class_id() {
        let mut s = Session::new(Fake::new());
        let r = result(&mut s, cmd(1, 2, 1, json!({"recurse": false})));
        assert_eq!(r["status"], 200);
        let roles: Vec<&str> = r["value"].as_array().unwrap().iter().map(|m| m["role"].as_str().unwrap()).collect();
        assert_eq!(roles, ["DeviceManager", "ClassManager", "BulkPropertiesManager", "node"]);
        let r = result(&mut s, cmd(2, 1, 1, json!({"id": {"level": 1, "index": 1}})));
        assert_eq!(r["value"], json!([1, 3, 1]));
        let r = result(&mut s, cmd(1, 2, 2, json!({"path": ["node"]})));
        assert_eq!(r["value"][0]["oid"], 5);
    }

    #[test]
    fn get_set_properties_with_enum_and_range() {
        let st = Fake::new();
        let mut s = Session::new(st.clone());
        // gain = 3p1, mode = 3p2
        assert_eq!(result(&mut s, cmd(5, 1, 2, json!({"id": {"level": 3, "index": 1}, "value": -6.5})))["status"], 200);
        assert_eq!(*st.gain.lock().unwrap(), -6.5);
        assert_eq!(result(&mut s, cmd(5, 1, 2, json!({"id": {"level": 3, "index": 1}, "value": 99})))["status"], 417);
        assert_eq!(result(&mut s, cmd(5, 1, 2, json!({"id": {"level": 3, "index": 2}, "value": 2})))["status"], 200);
        assert_eq!(*st.mode.lock().unwrap(), "c");
        assert_eq!(result(&mut s, cmd(5, 1, 1, json!({"id": {"level": 3, "index": 2}})))["value"], 2);
        assert_eq!(result(&mut s, cmd(5, 1, 2, json!({"id": {"level": 3, "index": 2}, "value": 9})))["status"], 417);
        // schreibgeschützt (nativ readonly) und unbekannte Eigenschaft
        assert_eq!(result(&mut s, cmd(5, 1, 2, json!({"id": {"level": 3, "index": 4}, "value": 1})))["status"], 405);
        assert_eq!(result(&mut s, cmd(5, 1, 1, json!({"id": {"level": 3, "index": 99}})))["status"], 502);
        // unbekanntes Objekt, unbekannte Methode
        assert_eq!(result(&mut s, cmd(99, 1, 1, json!({"id": {"level": 1, "index": 1}})))["status"], 404);
        assert_eq!(result(&mut s, cmd(5, 9, 9, json!({})))["status"], 501);
    }

    #[test]
    fn methods_run_and_report_errors() {
        let st = Fake::new();
        let mut s = Session::new(st.clone());
        assert_eq!(result(&mut s, cmd(5, 3, 1, json!({})))["status"], 200);
        assert!(st.ran.load(Ordering::SeqCst));
        let r = result(&mut s, cmd(5, 3, 2, json!({"frames": 3})));
        assert_eq!((r["status"].as_u64(), r["errorMessage"].as_str()), (Some(500), Some("kaputt")));
        assert_eq!(result(&mut s, cmd(5, 3, 2, json!({})))["status"], 400);
    }

    #[test]
    fn class_and_datatype_discovery() {
        let mut s = Session::new(Fake::new());
        let r = result(&mut s, cmd(3, 3, 1, json!({"classId": [1, 2, 0, 1], "includeInherited": true})));
        assert_eq!(r["value"]["name"], "OmpNodeWorker");
        let names: Vec<&str> = r["value"]["properties"].as_array().unwrap().iter().map(|p| p["name"].as_str().unwrap()).collect();
        assert!(names.contains(&"userLabel") && names.contains(&"gain") && names.contains(&"monitor_count"), "{names:?}");
        let gain = r["value"]["properties"].as_array().unwrap().iter().find(|p| p["name"] == "gain").unwrap();
        assert_eq!(gain["constraints"]["minimum"], -60.0);
        let r = result(&mut s, cmd(3, 3, 2, json!({"name": "OmpEnum_mode", "includeInherited": false})));
        assert_eq!(r["value"]["type"], 3);
        assert_eq!(r["value"]["items"][1], json!({"description": null, "name": "b", "value": 1}));
        let r = result(&mut s, cmd(3, 3, 2, json!({"name": "NcPropertyId", "includeInherited": true})));
        assert_eq!(r["value"]["fields"].as_array().unwrap().len(), 2);
        // Jede in Eigenschaften/Methoden genannte Typ-Bezeichnung ist als Datentyp auffindbar.
        let desc = Fake::new().descriptor();
        let all = datatypes(&desc);
        for c in classes(&desc) {
            for t in c.props.iter().map(|p| p.ty.clone()).chain(c.methods.iter().flat_map(|m| m.params.iter().map(|p| p.1.clone()).chain([m.result.clone()]))) {
                if !t.is_empty() {
                    assert!(all.iter().any(|d| d["name"] == t.as_str()), "Datentyp {t} fehlt (Klasse {})", c.name);
                }
            }
        }
    }

    #[test]
    fn class_ids_follow_ms05_01_rules() {
        assert_eq!(parent_of(&[1, 2, 0, 1]), Some(vec![1, 2]));
        assert_eq!(parent_of(&[1, 3, 2]), Some(vec![1, 3]));
        assert_eq!(parent_of(&[1]), None);
        assert_eq!(unique_names(["a.b".to_string(), "a_b".to_string(), "9x".to_string()].into_iter()), ["a_b", "a_b_2", "p_9x"]);
    }

    #[test]
    fn subscription_notifies_changes_only() {
        let st = Fake::new();
        let mut s = Session::new(st.clone());
        let out = s.on_text(&json!({"messageType": 3, "subscriptions": [5, 99]}).to_string());
        let v: Value = serde_json::from_str(&out[0]).unwrap();
        assert_eq!((v["messageType"].as_u64(), v["subscriptions"].clone()), (Some(4), json!([5])));
        assert!(s.on_tick().is_empty());
        // Änderung von außen (natives Format) wird gemeldet
        *st.gain.lock().unwrap() = 1.5;
        let n: Value = serde_json::from_str(&s.on_tick()[0]).unwrap();
        assert_eq!(n["messageType"], 2);
        assert_eq!(n["notifications"][0]["oid"], 5);
        assert_eq!(n["notifications"][0]["eventId"], json!({"level": 1, "index": 1}));
        assert_eq!(n["notifications"][0]["eventData"]["propertyId"], json!({"level": 3, "index": 1}));
        assert_eq!(n["notifications"][0]["eventData"]["value"], 1.5);
        assert!(s.on_tick().is_empty());
        // Änderung per Befehl kommt in derselben Antwortrunde
        let out = s.on_text(&cmd(5, 1, 2, json!({"id": {"level": 3, "index": 3}, "value": "neu"})).to_string());
        assert_eq!(out.len(), 2);
    }

    #[test]
    fn malformed_messages_get_error_messages() {
        let mut s = Session::new(Fake::new());
        for bad in ["nicht json", "{}", r#"{"messageType":0}"#, r#"{"messageType":0,"commands":[{"handle":0,"oid":1,"methodId":{"level":1,"index":1}}]}"#, r#"{"messageType":9}"#] {
            let v: Value = serde_json::from_str(&s.on_text(bad)[0]).unwrap();
            assert_eq!((v["messageType"].as_u64(), v["status"].as_u64()), (Some(5), Some(400)), "{bad}");
        }
    }

    #[test]
    fn sequence_methods() {
        let mut s = Session::new(Fake::new());
        let r = result(&mut s, cmd(1, 1, 7, json!({"id": {"level": 2, "index": 2}})));
        assert_eq!(r["value"], 4);
        let r = result(&mut s, cmd(1, 1, 3, json!({"id": {"level": 2, "index": 2}, "index": 0})));
        assert_eq!(r["value"]["role"], "DeviceManager");
        assert_eq!(result(&mut s, cmd(1, 1, 3, json!({"id": {"level": 2, "index": 2}, "index": 40})))["status"], 414);
        assert_eq!(result(&mut s, cmd(1, 1, 5, json!({"id": {"level": 2, "index": 2}, "value": 1})))["status"], 405);
        assert_eq!(result(&mut s, cmd(1, 1, 7, json!({"id": {"level": 1, "index": 1}})))["status"], 406);
    }

    #[test]
    fn user_label_is_writable_on_every_object() {
        let mut s = Session::new(Fake::new());
        assert_eq!(result(&mut s, cmd(2, 1, 2, json!({"id": {"level": 1, "index": 6}, "value": "Pult 1"})))["status"], 200);
        assert_eq!(result(&mut s, cmd(2, 1, 1, json!({"id": {"level": 1, "index": 6}})))["value"], "Pult 1");
        assert_eq!(result(&mut s, cmd(2, 1, 2, json!({"id": {"level": 1, "index": 6}, "value": null})))["status"], 200);
    }

    fn call(method: &str, url: &str, body: Value) -> (u16, Value) {
        let st = Fake::new();
        is14_route(method, url, body.to_string().as_bytes(), st.as_ref()).unwrap()
    }

    #[test]
    fn is14_navigation_and_values() {
        let st = Fake::new();
        let go = |m: &str, u: &str, b: Value| is14_route(m, u, b.to_string().as_bytes(), st.as_ref()).unwrap();
        assert_eq!(go("GET", "/x-nmos/configuration/", Value::Null), (200, json!(["v1.0/"])));
        assert_eq!(go("GET", "/x-nmos/configuration/v1.0/", Value::Null), (200, json!(["rolePaths/"])));
        let (c, v) = go("GET", "/x-nmos/configuration/v1.0/rolePaths", Value::Null);
        assert_eq!(c, 200);
        assert!(v.as_array().unwrap().contains(&json!("root.node/")) && v.as_array().unwrap().contains(&json!("root/")));
        assert_eq!(go("GET", "/x-nmos/configuration/v1.0/rolePaths/root.node", Value::Null).1, json!(["bulkProperties/", "descriptor/", "methods/", "properties/"]));
        let (c, v) = go("GET", "/x-nmos/configuration/v1.0/rolePaths/root.node/properties/3p1/value", Value::Null);
        assert_eq!((c, v["value"].clone()), (200, json!(0.0)));
        let (c, _) = go("PUT", "/x-nmos/configuration/v1.0/rolePaths/root.node/properties/3p1/value", json!({"value": -3.0}));
        assert_eq!(c, 200);
        assert_eq!(*st.gain.lock().unwrap(), -3.0);
        assert_eq!(go("PUT", "/x-nmos/configuration/v1.0/rolePaths/root.node/properties/3p1/value", json!({"value": 500})).0, 400);
        assert_eq!(go("PUT", "/x-nmos/configuration/v1.0/rolePaths/root.node/properties/3p4/value", json!({"value": 1})).0, 400);
        assert_eq!(go("GET", "/x-nmos/configuration/v1.0/rolePaths/root.nix", Value::Null).0, 404);
        assert_eq!(go("PATCH", "/x-nmos/configuration/v1.0/rolePaths/root.node/methods/3m1", json!({"arguments": {}})).0, 200);
        assert!(st.ran.load(Ordering::SeqCst));
        let (c, v) = go("GET", "/x-nmos/configuration/v1.0/rolePaths/root.node/descriptor", Value::Null);
        assert_eq!((c, v["value"]["name"].clone()), (200, json!("OmpNodeWorker")));
        assert!(is14_route("GET", "/descriptor.json", &[], st.as_ref()).is_none());
    }

    #[test]
    fn is14_backup_and_restore_roundtrip() {
        let st = Fake::new();
        let go = |m: &str, u: &str, b: Value| is14_route(m, u, b.to_string().as_bytes(), st.as_ref()).unwrap();
        *st.gain.lock().unwrap() = -12.0;
        *st.label.lock().unwrap() = "Original".into();
        let (c, backup) = go("GET", "/x-nmos/configuration/v1.0/rolePaths/root/bulkProperties?recurse=true&includeDescriptors=false", Value::Null);
        assert_eq!(c, 200);
        let holders = backup["value"]["values"].as_array().unwrap();
        assert!(holders.iter().any(|h| h["path"] == json!(["root", "node"])));
        // Vollsicherung: auch schreibgeschützte Eigenschaften (monitor.count = 3p4); ohne Beschreibungen kein ClassManager
        let node = holders.iter().find(|h| h["path"] == json!(["root", "node"])).unwrap();
        assert!(node["values"].as_array().unwrap().iter().any(|v| v["id"] == json!({"level": 3, "index": 4})));
        assert!(holders.iter().all(|h| h["path"] != json!(["root", "ClassManager"])));
        *st.gain.lock().unwrap() = 5.0;
        *st.label.lock().unwrap() = "Verändert".into();
        // Prüfen ändert nichts
        let req = json!({"arguments": {"dataSet": backup["value"], "recurse": true, "restoreMode": 0}});
        let (c, v) = go("PATCH", "/x-nmos/configuration/v1.0/rolePaths/root/bulkProperties", req.clone());
        assert_eq!(c, 200);
        assert!(v["value"].as_array().unwrap().iter().all(|r| r["status"] == 200), "{v}");
        assert_eq!(*st.gain.lock().unwrap(), 5.0);
        // Wiederherstellen
        let (c, v) = go("PUT", "/x-nmos/configuration/v1.0/rolePaths/root/bulkProperties", req);
        assert_eq!(c, 200, "{v}");
        assert_eq!(*st.gain.lock().unwrap(), -12.0);
        assert_eq!(*st.label.lock().unwrap(), "Original");
        // Rebuild wird angenommen (nichts ist umbaubar): schreibbare Eigenschaften gehen, der Rest wird gemeldet
        let (_, v) = go("PATCH", "/x-nmos/configuration/v1.0/rolePaths/root/bulkProperties", json!({"arguments": {"dataSet": backup["value"], "recurse": true, "restoreMode": 1}}));
        assert!(v["value"].as_array().unwrap().iter().all(|r| r["status"] == 200), "{v}");
        // Falscher Typ wird gemeldet, nicht angewandt
        let wrong = json!({"validationFingerprint": null, "values": [{"path": ["root", "node"], "dependencyPaths": [], "allowedMembersClasses": [], "isRebuildable": false, "values": [{"id": {"level": 3, "index": 3}, "value": {"x": 1}}]}]});
        let (_, v) = go("PATCH", "/x-nmos/configuration/v1.0/rolePaths/root/bulkProperties", json!({"arguments": {"dataSet": wrong, "recurse": true, "restoreMode": 0}}));
        assert_eq!(v["value"][0]["status"], 400, "{v}");
        let bad = json!({"validationFingerprint": null, "values": [{"path": ["root", "node"], "dependencyPaths": [], "allowedMembersClasses": [], "isRebuildable": false, "values": [{"id": {"level": 3, "index": 1}, "value": 1000}]}]});
        let (_, v) = go("PUT", "/x-nmos/configuration/v1.0/rolePaths/root/bulkProperties", json!({"arguments": {"dataSet": bad, "recurse": true, "restoreMode": 0}}));
        assert_eq!(v["value"][0]["status"], 400);
        assert_eq!(v["value"][0]["notices"][0]["noticeType"], 400);
        assert_eq!(*st.gain.lock().unwrap(), -12.0);
        // Die Verwaltungsmethode im IS-12-Weg liefert dasselbe
        let mut s = Session::new(st.clone());
        let r = result(&mut s, cmd(4, 3, 1, json!({"path": ["root", "node"], "recurse": false, "includeDescriptors": false})));
        assert_eq!(r["status"], 200);
        assert_eq!(r["value"]["values"].as_array().unwrap().len(), 1);
    }

    #[test]
    fn is14_unknown_paths_are_404() {
        assert_eq!(call("GET", "/x-nmos/configuration/v2.0/", Value::Null).0, 404);
        assert_eq!(call("GET", "/x-nmos/configuration/v1.0/rolePaths/root.node/properties/9p9/descriptor", Value::Null).0, 404);
    }

    struct MonStore {
        monitor: crate::bcp008::Monitor,
        sender: bool,
    }

    impl ParamStore for MonStore {
        fn descriptor(&self) -> Descriptor {
            let mut parameters = self.monitor.param_specs("monitor");
            parameters.push(ParamSpec { name: "gain".into(), kind: ParamType::Number, unit: None, range: None, readonly: false });
            Descriptor { parameters, methods: self.monitor.method_specs("monitor"), latency: None }
        }
        fn get(&self, name: &str) -> Option<Value> {
            if name == "gain" {
                return Some(json!(1.0));
            }
            self.monitor.get("monitor", name, Some("clock-1"), || vec![("lost".into(), "verlorene Pakete".into(), 7)])
        }
        fn set(&self, name: &str, value: Value) -> Result<(), SetError> {
            self.monitor.set("monitor", name, &value).map(|_| ()).ok_or(SetError::ReadOnly)
        }
        fn invoke(&self, name: &str, _a: &Map<String, Value>) -> Result<(), InvokeError> {
            if self.monitor.invoke("monitor", name) { Ok(()) } else { Err(InvokeError::Unknown) }
        }
    }

    #[test]
    fn bcp008_monitor_becomes_nc_receiver_monitor() {
        let store = Arc::new(MonStore { monitor: crate::bcp008::Monitor::new(crate::bcp008::MonitorKind::Receiver), sender: false });
        let _ = store.sender;
        set_touchpoint("monitor", "receiver", "11111111-2222-3333-4444-555555555555");
        let mut s = Session::new(store.clone());
        let members = result(&mut s, cmd(1, 2, 1, json!({"recurse": false})));
        let mon = members["value"].as_array().unwrap().iter().find(|m| m["role"] == "monitor").expect("Monitor-Objekt").clone();
        assert_eq!(mon["classId"], json!([1, 2, 2, 1]));
        let oid = mon["oid"].as_u64().unwrap() as u32;
        // Die Monitor-Parameter stehen nicht mehr beim Arbeiter, `gain` schon.
        let c = result(&mut s, cmd(3, 3, 1, json!({"classId": [1, 2, 0, 1], "includeInherited": false})));
        let names: Vec<&str> = c["value"]["properties"].as_array().unwrap().iter().map(|p| p["name"].as_str().unwrap()).collect();
        assert_eq!(names, ["gain"]);
        let get = |s: &mut Session, l: u16, i: u16| result(s, cmd(oid, 1, 1, json!({"id": {"level": l, "index": i}})));
        assert_eq!(get(&mut s, 3, 1)["value"], 1, "overallStatus Healthy");
        assert_eq!(get(&mut s, 4, 1)["value"], 1, "linkStatus AllUp = 1");
        assert_eq!(get(&mut s, 4, 10)["value"], "clock-1");
        assert_eq!(get(&mut s, 3, 3)["value"], 3, "statusReportingDelay in Sekunden");
        assert_eq!(get(&mut s, 1, 7)["value"][0]["resource"], json!({"resourceType": "receiver", "id": "11111111-2222-3333-4444-555555555555"}));
        // schreibbar: Verzögerung (Sekunden) und Auto-Reset; Rest schreibgeschützt
        assert_eq!(result(&mut s, cmd(oid, 1, 2, json!({"id": {"level": 3, "index": 3}, "value": 5})))["status"], 200);
        assert_eq!(store.monitor.status_reporting_delay(), std::time::Duration::from_secs(5));
        assert_eq!(result(&mut s, cmd(oid, 1, 2, json!({"id": {"level": 4, "index": 14}, "value": false})))["status"], 200);
        assert!(!store.monitor.auto_reset_counters_and_messages());
        assert_eq!(result(&mut s, cmd(oid, 1, 2, json!({"id": {"level": 3, "index": 1}, "value": 1})))["status"], 405);
        // Methoden: Zähler und Zurücksetzen
        let r = result(&mut s, cmd(oid, 4, 1, json!({})));
        assert_eq!(r["value"], json!([{"name": "lost", "description": "verlorene Pakete", "value": 7}]));
        assert_eq!(result(&mut s, cmd(oid, 4, 3, json!({})))["status"], 200);
        // Klassenbeschreibung samt Vorfahren und Datentypen
        let c = result(&mut s, cmd(3, 3, 1, json!({"classId": [1, 2, 2, 1], "includeInherited": true})));
        assert_eq!(c["value"]["name"], "NcReceiverMonitor");
        assert!(c["value"]["properties"].as_array().unwrap().iter().any(|p| p["name"] == "overallStatus"));
        let d = result(&mut s, cmd(3, 3, 2, json!({"name": "NcLinkStatus", "includeInherited": false})));
        assert_eq!(d["value"]["items"][0]["value"], 1);
        // Meldung bei Änderung des Monitors
        let out = s.on_text(&json!({"messageType": 3, "subscriptions": [oid]}).to_string());
        assert!(out[0].contains("subscriptions"));
        store.monitor.reset_counters_and_messages();
        // IS-14: der Monitor steht in der Sicherung mit seinen schreibbaren Eigenschaften
        let (c, v) = is14_route("GET", "/x-nmos/configuration/v1.0/rolePaths/root.monitor/bulkProperties?includeDescriptors=false", &[], store.as_ref()).unwrap();
        assert_eq!(c, 200);
        assert_eq!(v["value"]["values"][0]["values"].as_array().unwrap().iter().filter(|p| p["descriptor"].is_null()).count(), v["value"]["values"][0]["values"].as_array().unwrap().len());
        assert!(v["value"]["values"][0]["values"].as_array().unwrap().len() >= 4, "userLabel, enabled, Verzögerung, Auto-Reset und die schreibgeschützten");
    }

    #[test]
    fn bcp008_sender_monitor_class() {
        let store = Arc::new(MonStore { monitor: crate::bcp008::Monitor::new(crate::bcp008::MonitorKind::Sender), sender: true });
        let mut s = Session::new(store);
        let members = result(&mut s, cmd(1, 2, 1, json!({"recurse": false})));
        let mon = members["value"].as_array().unwrap().iter().find(|m| m["role"] == "monitor").unwrap().clone();
        assert_eq!(mon["classId"], json!([1, 2, 2, 2]));
        let oid = mon["oid"].as_u64().unwrap() as u32;
        assert_eq!(result(&mut s, cmd(oid, 4, 2, json!({})))["status"], 200);
        assert_eq!(result(&mut s, cmd(oid, 4, 3, json!({})))["status"], 501);
    }

    #[test]
    fn websocket_end_to_end() {
        use crate::wsserver::testclient::*;
        use std::io::Write;
        let port = spawn_ws("127.0.0.1:0", Fake::new()).unwrap();
        let (mut s, head) = connect(port, "");
        assert!(head.starts_with("HTTP/1.1 101"), "{head}");
        s.write_all(&client_frame(1, cmd(2, 1, 1, json!({"id": {"level": 1, "index": 5}})).to_string().as_bytes())).unwrap();
        let v: Value = serde_json::from_str(&read_text(&mut s).unwrap()).unwrap();
        assert_eq!(v["responses"][0]["result"]["value"], "DeviceManager");
    }
}
