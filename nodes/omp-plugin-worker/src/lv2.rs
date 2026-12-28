//! LV2-Seite über `liblilv-0.so.0` (erst zur Laufzeit geladen, damit der Bau keine Entwicklungspakete braucht).
//! Signaturen nach den Headern von lilv 0.24 und LV2 1.18. Ein Ordner `*.lv2` ist eine „Datei“.

use std::ffi::{CStr, CString, c_char, c_void};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex, OnceLock};

use omp_plugin_ipc::proto::{Found, ParamInfo};
use omp_plugin_ipc::{BLOCK, RATE};

use crate::format::{Flags, MAX_PARAMS, MAX_PRESETS, MAX_STATE, Module, ParamEvent, Plugin};

const CORE: &str = "http://lv2plug.in/ns/lv2core#";
const ATOM: &str = "http://lv2plug.in/ns/ext/atom#";
const PPROPS: &str = "http://lv2plug.in/ns/ext/port-props#";
const BUFSZ: &str = "http://lv2plug.in/ns/ext/buf-size#";
const URID_MAP: &str = "http://lv2plug.in/ns/ext/urid#map";
const URID_UNMAP: &str = "http://lv2plug.in/ns/ext/urid#unmap";
const OPTIONS: &str = "http://lv2plug.in/ns/ext/options#options";
const SCHEDULE: &str = "http://lv2plug.in/ns/ext/worker#schedule";
const WORKER_IFACE: &str = "http://lv2plug.in/ns/ext/worker#interface";
/// Pflichtmerkmale, die erfüllt sind; alles andere führt zur Ablehnung mit dem Namen des Merkmals.
const SUPPORTED: &[&str] = &[
    URID_MAP,
    URID_UNMAP,
    OPTIONS,
    SCHEDULE,
    "http://lv2plug.in/ns/ext/buf-size#boundedBlockLength",
    "http://lv2plug.in/ns/ext/buf-size#fixedBlockLength",
    "http://lv2plug.in/ns/lv2core#isLive",
    "http://lv2plug.in/ns/lv2core#inPlaceBroken",
    "http://lv2plug.in/ns/lv2core#hardRTCapable",
];
const ATOM_BYTES: usize = 8192;

type P = *mut c_void;
type Node = *mut c_void;

macro_rules! lilv {
    ($($name:ident: fn($($arg:ty),*) $(-> $ret:ty)?;)*) => {
        #[allow(dead_code)]
        struct Lilv { $($name: unsafe extern "C" fn($($arg),*) $(-> $ret)?),* }
        fn load_lilv() -> Result<Lilv, String> {
            unsafe {
                let h = libc::dlopen(c"liblilv-0.so.0".as_ptr(), libc::RTLD_NOW | libc::RTLD_GLOBAL);
                if h.is_null() {
                    return Err("liblilv-0.so.0 fehlt (Paket liblilv-0-0 bzw. lilv-libs)".into());
                }
                Ok(Lilv { $($name: {
                    let s = libc::dlsym(h, concat!("lilv_", stringify!($name), "\0").as_ptr().cast());
                    if s.is_null() {
                        return Err(concat!("liblilv ohne lilv_", stringify!($name)).into());
                    }
                    std::mem::transmute::<*mut c_void, unsafe extern "C" fn($($arg),*) $(-> $ret)?>(s)
                }),* })
            }
        }
    };
}

lilv! {
    world_new: fn() -> P;
    world_free: fn(P);
    new_uri: fn(P, *const c_char) -> Node;
    new_file_uri: fn(P, *const c_char, *const c_char) -> Node;
    node_free: fn(Node);
    node_as_uri: fn(Node) -> *const c_char;
    node_as_string: fn(Node) -> *const c_char;
    node_as_float: fn(Node) -> f32;
    node_is_float: fn(Node) -> bool;
    node_is_int: fn(Node) -> bool;
    node_as_int: fn(Node) -> i32;
    world_load_bundle: fn(P, Node);
    world_get_all_plugins: fn(P) -> P;
    world_get: fn(P, Node, Node, Node) -> Node;
    plugins_begin: fn(P) -> P;
    plugins_get: fn(P, P) -> P;
    plugins_next: fn(P, P) -> P;
    plugins_is_end: fn(P, P) -> bool;
    plugin_get_uri: fn(P) -> Node;
    plugin_get_name: fn(P) -> Node;
    plugin_get_author_name: fn(P) -> Node;
    plugin_get_num_ports: fn(P) -> u32;
    plugin_get_port_by_index: fn(P, u32) -> P;
    plugin_get_required_features: fn(P) -> P;
    port_is_a: fn(P, P, Node) -> bool;
    port_has_property: fn(P, P, Node) -> bool;
    port_get: fn(P, P, Node) -> Node;
    port_get_name: fn(P, P) -> Node;
    port_get_symbol: fn(P, P) -> Node;
    port_get_range: fn(P, P, *mut Node, *mut Node, *mut Node);
    port_get_scale_points: fn(P, P) -> P;
    scale_points_begin: fn(P) -> P;
    scale_points_get: fn(P, P) -> P;
    scale_points_next: fn(P, P) -> P;
    scale_points_is_end: fn(P, P) -> bool;
    scale_points_free: fn(P);
    scale_point_get_label: fn(P) -> Node;
    scale_point_get_value: fn(P) -> Node;
    nodes_begin: fn(P) -> P;
    nodes_get: fn(P, P) -> Node;
    nodes_next: fn(P, P) -> P;
    nodes_is_end: fn(P, P) -> bool;
    nodes_free: fn(P);
    plugin_instantiate: fn(P, f64, *const *const Feature) -> *mut LilvInstance;
    instance_free: fn(*mut LilvInstance);
    plugin_get_related: fn(P, Node) -> P;
    world_load_resource: fn(P, Node) -> i32;
    state_new_from_world: fn(P, *const UridMap, Node) -> P;
    state_new_from_instance: fn(P, *mut LilvInstance, *const UridMap, *const c_char, *const c_char, *const c_char, *const c_char, GetValue, P, u32, *const *const Feature) -> P;
    state_new_from_string: fn(P, *const UridMap, *const c_char) -> P;
    state_new_from_file: fn(P, *const UridMap, Node, *const c_char) -> P;
    state_get_plugin_uri: fn(P) -> Node;
    state_to_string: fn(P, *const UridMap, *const UridUnmap, P, *const c_char, *const c_char) -> *mut c_char;
    state_restore: fn(P, *mut LilvInstance, SetValue, P, u32, *const *const Feature);
    state_free: fn(P);
    free: fn(P);
}

type GetValue = unsafe extern "C" fn(*const c_char, P, *mut u32, *mut u32) -> *const c_void;
type SetValue = unsafe extern "C" fn(*const c_char, P, *const c_void, u32, u32);

#[repr(C)]
struct Feature {
    uri: *const c_char,
    data: P,
}

#[repr(C)]
struct Descriptor {
    uri: *const c_char,
    instantiate: P,
    connect_port: unsafe extern "C" fn(P, u32, P),
    activate: Option<unsafe extern "C" fn(P)>,
    run: unsafe extern "C" fn(P, u32),
    deactivate: Option<unsafe extern "C" fn(P)>,
    cleanup: P,
    extension_data: Option<unsafe extern "C" fn(*const c_char) -> *const c_void>,
}

#[repr(C)]
struct LilvInstance {
    descriptor: *const Descriptor,
    handle: P,
    pimpl: P,
}

#[repr(C)]
struct UridMap {
    handle: P,
    map: unsafe extern "C" fn(P, *const c_char) -> u32,
}

#[repr(C)]
struct UridUnmap {
    handle: P,
    unmap: unsafe extern "C" fn(P, u32) -> *const c_char,
}

#[repr(C)]
struct LvOption {
    context: u32,
    subject: u32,
    key: u32,
    size: u32,
    kind: u32,
    value: *const c_void,
}

#[repr(C)]
struct Schedule {
    handle: P,
    schedule_work: unsafe extern "C" fn(P, u32, *const c_void) -> u32,
}

#[repr(C)]
struct WorkerIface {
    work: unsafe extern "C" fn(P, unsafe extern "C" fn(P, u32, *const c_void) -> u32, P, u32, *const c_void) -> u32,
    work_response: Option<unsafe extern "C" fn(P, u32, *const c_void) -> u32>,
    end_run: Option<unsafe extern "C" fn(P) -> u32>,
}

/// URIs ↔ Nummern, für alle Instanzen gemeinsam.
static URIDS: Mutex<Vec<CString>> = Mutex::new(Vec::new());

fn urid(uri: &str) -> u32 {
    let Ok(c) = CString::new(uri) else { return 0 };
    let Ok(mut all) = URIDS.lock() else { return 0 };
    if let Some(i) = all.iter().position(|u| *u == c) {
        return i as u32 + 1;
    }
    if all.len() >= 1 << 16 {
        return 0;
    }
    all.push(c);
    all.len() as u32
}

unsafe extern "C" fn map(_: P, uri: *const c_char) -> u32 {
    if uri.is_null() { 0 } else { urid(&unsafe { CStr::from_ptr(uri) }.to_string_lossy()) }
}

unsafe extern "C" fn unmap(_: P, id: u32) -> *const c_char {
    let Ok(all) = URIDS.lock() else { return std::ptr::null() };
    // Die CString-Puffer bleiben stehen, auch wenn der Vektor wächst.
    all.get((id as usize).wrapping_sub(1)).map_or(std::ptr::null(), |c| c.as_ptr())
}

static MAP: OnceLock<usize> = OnceLock::new();

fn urid_map() -> *const UridMap {
    *MAP.get_or_init(|| Box::into_raw(Box::new(UridMap { handle: std::ptr::null_mut(), map })) as usize) as *const UridMap
}

static UNMAP: OnceLock<usize> = OnceLock::new();

fn urid_unmap() -> *const UridUnmap {
    *UNMAP.get_or_init(|| Box::into_raw(Box::new(UridUnmap { handle: std::ptr::null_mut(), unmap })) as usize) as *const UridUnmap
}

/// Aufträge des Plugins an seinen Hintergrundteil; abgearbeitet nach dem Block, im selben Thread.
#[derive(Default)]
struct Jobs {
    work: Vec<Vec<u8>>,
    replies: Vec<Vec<u8>>,
}

unsafe fn bytes(size: u32, data: *const c_void) -> Vec<u8> {
    if data.is_null() { Vec::new() } else { unsafe { std::slice::from_raw_parts(data.cast::<u8>(), size as usize) }.to_vec() }
}

unsafe extern "C" fn schedule_work(handle: P, size: u32, data: *const c_void) -> u32 {
    let jobs = unsafe { &*handle.cast::<Mutex<Jobs>>() };
    match jobs.lock() {
        // Status 0 = angenommen, 1 = unbekannter Fehler.
        Ok(mut j) if j.work.len() < 64 && size <= 1 << 20 => {
            j.work.push(unsafe { bytes(size, data) });
            0
        }
        _ => 1,
    }
}

unsafe extern "C" fn respond(handle: P, size: u32, data: *const c_void) -> u32 {
    let jobs = unsafe { &*handle.cast::<Mutex<Jobs>>() };
    match jobs.lock() {
        Ok(mut j) if j.replies.len() < 64 && size <= 1 << 20 => {
            j.replies.push(unsafe { bytes(size, data) });
            0
        }
        _ => 1,
    }
}

struct World {
    l: Lilv,
    world: P,
}

impl World {
    fn uri(&self, uri: &str) -> Node {
        let c = CString::new(uri).unwrap_or_default();
        unsafe { (self.l.new_uri)(self.world, c.as_ptr()) }
    }

    /// Text eines Knotens (URI oder Zeichenkette); der Knoten bleibt beim Aufrufer.
    fn text(&self, node: Node) -> String {
        if node.is_null() {
            return String::new();
        }
        let p = unsafe { (self.l.node_as_string)(node) };
        let p = if p.is_null() { unsafe { (self.l.node_as_uri)(node) } } else { p };
        if p.is_null() { String::new() } else { unsafe { CStr::from_ptr(p) }.to_string_lossy().chars().take(512).collect() }
    }

    fn take(&self, node: Node) -> String {
        let s = self.text(node);
        if !node.is_null() {
            unsafe { (self.l.node_free)(node) };
        }
        s
    }

    fn number(&self, node: Node) -> Option<f64> {
        if node.is_null() {
            return None;
        }
        let v = unsafe {
            if (self.l.node_is_float)(node) {
                Some(f64::from((self.l.node_as_float)(node)))
            } else if (self.l.node_is_int)(node) {
                Some(f64::from((self.l.node_as_int)(node)))
            } else {
                None
            }
        };
        v.filter(|v| v.is_finite())
    }
}

impl Drop for World {
    fn drop(&mut self) {
        unsafe { (self.l.world_free)(self.world) }
    }
}

pub struct Bundle {
    world: Arc<World>,
    plugins: Vec<(String, P)>,
}

unsafe impl Send for Bundle {}

impl Bundle {
    pub fn open(path: &str) -> Result<Self, String> {
        let l = load_lilv()?;
        let world = unsafe { (l.world_new)() };
        if world.is_null() {
            return Err("lilv: keine Welt".into());
        }
        let w = World { l, world };
        let dir = CString::new(format!("{}/", path.trim_end_matches('/'))).map_err(|_| "Pfad ungültig".to_string())?;
        let mut plugins = Vec::new();
        unsafe {
            let uri = (w.l.new_file_uri)(w.world, std::ptr::null(), dir.as_ptr());
            (w.l.world_load_bundle)(w.world, uri);
            (w.l.node_free)(uri);
            let all = (w.l.world_get_all_plugins)(w.world);
            let mut it = (w.l.plugins_begin)(all);
            while !(w.l.plugins_is_end)(all, it) && plugins.len() < 1024 {
                let plugin = (w.l.plugins_get)(all, it);
                plugins.push((w.text((w.l.plugin_get_uri)(plugin)), plugin));
                it = (w.l.plugins_next)(all, it);
            }
        }
        if plugins.is_empty() {
            return Err("kein LV2-Plugin im Ordner".into());
        }
        Ok(Self { world: Arc::new(w), plugins })
    }

    fn found(&self, id: &str, plugin: P) -> Found {
        let w = &self.world;
        let property = |name: &str| unsafe {
            let (s, p) = (w.uri(id), w.uri(&format!("{CORE}{name}")));
            let n = (w.l.world_get)(w.world, s, p, std::ptr::null_mut());
            let v = w.number(n);
            for x in [s, p, n] {
                if !x.is_null() {
                    (w.l.node_free)(x);
                }
            }
            v
        };
        let version = match (property("minorVersion"), property("microVersion")) {
            (Some(a), Some(b)) => format!("{a}.{b}"),
            _ => String::new(),
        };
        unsafe { Found { id: id.into(), name: w.take((w.l.plugin_get_name)(plugin)), vendor: w.take((w.l.plugin_get_author_name)(plugin)), version, description: String::new() } }
    }
}

impl Module for Bundle {
    fn list(&self) -> Vec<Found> {
        self.plugins.iter().map(|(id, p)| self.found(id, *p)).collect()
    }

    fn create(&self, id: &str, _channels: usize, flags: Arc<Flags>) -> Result<(Box<dyn Plugin>, Found), String> {
        let plugin = self.plugins.iter().find(|(u, _)| u == id).map(|p| p.1).ok_or_else(|| format!("Plugin {id} gibt es in der Datei nicht"))?;
        let instance = Instance::new(self.world.clone(), plugin, id, flags)?;
        Ok((Box::new(instance), self.found(id, plugin)))
    }
}

/// Presets, die der Ordner des Plugins mitbringt (`pset:Preset`), nach Namen sortiert.
fn factory_presets(w: &World, plugin: P) -> Vec<(String, CString)> {
    let mut out = Vec::new();
    let (class, label) = (w.uri("http://lv2plug.in/ns/ext/presets#Preset"), w.uri("http://www.w3.org/2000/01/rdf-schema#label"));
    unsafe {
        let related = (w.l.plugin_get_related)(plugin, class);
        if !related.is_null() {
            let mut it = (w.l.nodes_begin)(related);
            while !(w.l.nodes_is_end)(related, it) && out.len() < MAX_PRESETS {
                let node = (w.l.nodes_get)(related, it);
                (w.l.world_load_resource)(w.world, node);
                let name = w.take((w.l.world_get)(w.world, node, label, std::ptr::null_mut()));
                if let Ok(uri) = CString::new(w.text(node))
                    && !name.is_empty()
                {
                    out.push((name, uri));
                }
                it = (w.l.nodes_next)(related, it);
            }
            (w.l.nodes_free)(related);
        }
        (w.l.node_free)(class);
        (w.l.node_free)(label);
    }
    out.sort();
    out
}

struct Control {
    info: ParamInfo,
    /// Beschriftete Werte.
    points: Vec<(f64, String)>,
}

/// Alles, worauf das Plugin über Zeiger zugreift; bleibt an seinem Platz, solange die Instanz lebt.
struct Buffers {
    /// Ein Wert je Port (nur Steuer-Ports benutzt).
    values: Vec<f32>,
    audio: Vec<Vec<f32>>,
    atoms: Vec<Vec<u64>>,
    jobs: Mutex<Jobs>,
    block: [i32; 1],
    rate: f32,
    sequence: i32,
    options: Vec<LvOption>,
    schedule: Schedule,
}

pub struct Instance {
    instance: *mut LilvInstance,
    plugin: P,
    uri: String,
    flags: Arc<Flags>,
    buffers: Box<Buffers>,
    features: Vec<*const Feature>,
    _feature_data: Vec<Box<Feature>>,
    _feature_names: Vec<CString>,
    inputs: Vec<usize>,
    outputs: Vec<usize>,
    atom_in: Vec<usize>,
    atom_out: Vec<usize>,
    controls: Vec<Control>,
    /// (Name, URI) der Werkspresets aus dem Plugin-Ordner.
    presets: Vec<(String, CString)>,
    /// Symbol → Port (für den Zustand).
    symbols: Vec<(CString, usize)>,
    latency_port: Option<usize>,
    latency: u32,
    active: bool,
    worker: *const WorkerIface,
    atom_types: (u32, u32, u32),
    // Zuletzt freigegeben: die Welt muss die Instanz überleben.
    world: Arc<World>,
}

unsafe impl Send for Instance {}

impl Instance {
    fn new(world: Arc<World>, plugin: P, uri: &str, flags: Arc<Flags>) -> Result<Self, String> {
        let w = &*world;
        unsafe {
            let required = (w.l.plugin_get_required_features)(plugin);
            let mut missing = Vec::new();
            if !required.is_null() {
                let mut it = (w.l.nodes_begin)(required);
                while !(w.l.nodes_is_end)(required, it) {
                    let f = w.text((w.l.nodes_get)(required, it));
                    if !SUPPORTED.contains(&f.as_str()) {
                        missing.push(f);
                    }
                    it = (w.l.nodes_next)(required, it);
                }
                (w.l.nodes_free)(required);
            }
            if !missing.is_empty() {
                return Err(format!("braucht nicht unterstützte Merkmale: {}", missing.join(", ")));
            }
        }
        let ports = unsafe { (w.l.plugin_get_num_ports)(plugin) }.min(8192) as usize;
        let class = |base: &str, name: &str| w.uri(&format!("{base}{name}"));
        let (audio, control, cv, atom, input) = (class(CORE, "AudioPort"), class(CORE, "ControlPort"), class(CORE, "CVPort"), class(ATOM, "AtomPort"), class(CORE, "InputPort"));
        let (optional, side, integer, toggled, enumeration, samplerate, reports) =
            (class(CORE, "connectionOptional"), class(CORE, "isSideChain"), class(CORE, "integer"), class(CORE, "toggled"), class(CORE, "enumeration"), class(CORE, "sampleRate"), class(CORE, "reportsLatency"));
        let (hidden, designation, group, name_pred) = (class(PPROPS, "notOnGUI"), class(CORE, "designation"), w.uri("http://lv2plug.in/ns/ext/port-groups#group"), class(CORE, "name"));

        let block = BLOCK as i32;
        let mut b = Box::new(Buffers {
            values: vec![0.0; ports],
            audio: (0..ports).map(|_| Vec::new()).collect(),
            atoms: (0..ports).map(|_| Vec::new()).collect(),
            jobs: Mutex::default(),
            block: [block],
            rate: RATE as f32,
            sequence: ATOM_BYTES as i32,
            options: Vec::new(),
            schedule: Schedule { handle: std::ptr::null_mut(), schedule_work },
        });
        let (int, float) = (urid(&format!("{ATOM}Int")), urid(&format!("{ATOM}Float")));
        let option = |key: String, kind: u32, value: *const c_void| LvOption { context: 0, subject: 0, key: urid(&key), size: 4, kind, value };
        let bs: *const c_void = b.block.as_ptr().cast();
        b.options = vec![
            option(format!("{BUFSZ}minBlockLength"), int, bs),
            option(format!("{BUFSZ}maxBlockLength"), int, bs),
            option(format!("{BUFSZ}nominalBlockLength"), int, bs),
            option(format!("{BUFSZ}sequenceSize"), int, std::ptr::from_ref(&b.sequence).cast()),
            option("http://lv2plug.in/ns/ext/parameters#sampleRate".into(), float, std::ptr::from_ref(&b.rate).cast()),
            LvOption { context: 0, subject: 0, key: 0, size: 0, kind: 0, value: std::ptr::null() },
        ];
        b.schedule.handle = std::ptr::from_ref(&b.jobs).cast_mut().cast();

        let data: Vec<(&str, P)> = vec![
            (URID_MAP, urid_map().cast_mut().cast()),
            (URID_UNMAP, urid_unmap().cast_mut().cast()),
            (OPTIONS, b.options.as_mut_ptr().cast()),
            (SCHEDULE, std::ptr::from_mut(&mut b.schedule).cast()),
            ("http://lv2plug.in/ns/ext/buf-size#boundedBlockLength", std::ptr::null_mut()),
            ("http://lv2plug.in/ns/ext/buf-size#fixedBlockLength", std::ptr::null_mut()),
        ];
        let names: Vec<CString> = data.iter().map(|(u, _)| CString::new(*u).unwrap_or_default()).collect();
        let feature_data: Vec<Box<Feature>> = data.iter().zip(&names).map(|((_, d), n)| Box::new(Feature { uri: n.as_ptr(), data: *d })).collect();
        let mut features: Vec<*const Feature> = feature_data.iter().map(|f| std::ptr::from_ref(f.as_ref())).collect();
        features.push(std::ptr::null());

        let (mut inputs, mut outputs, mut atom_in, mut atom_out) = (Vec::new(), Vec::new(), Vec::new(), Vec::new());
        let (mut controls, mut symbols, mut latency_port) = (Vec::new(), Vec::new(), None);
        for i in 0..ports {
            unsafe {
                let port = (w.l.plugin_get_port_by_index)(plugin, i as u32);
                let is = |c: Node| (w.l.port_is_a)(plugin, port, c);
                let has = |c: Node| (w.l.port_has_property)(plugin, port, c);
                let is_input = is(input);
                let symbol = w.text((w.l.port_get_symbol)(plugin, port));
                if is(audio) {
                    b.audio[i] = vec![0.0; BLOCK];
                    // Seitenketten bekommen Stille.
                    if is_input && !has(side) {
                        inputs.push(i);
                    } else if !is_input {
                        outputs.push(i);
                    }
                } else if is(cv) {
                    b.audio[i] = vec![0.0; BLOCK];
                } else if is(atom) {
                    b.atoms[i] = vec![0; ATOM_BYTES / 8];
                    if is_input { atom_in.push(i) } else { atom_out.push(i) }
                } else if is(control) {
                    let (mut def, mut min, mut max): (Node, Node, Node) = (std::ptr::null_mut(), std::ptr::null_mut(), std::ptr::null_mut());
                    (w.l.port_get_range)(plugin, port, &mut def, &mut min, &mut max);
                    let factor = if has(samplerate) { f64::from(RATE) } else { 1.0 };
                    let lo = w.number(min).map_or(0.0, |v| v * factor);
                    let hi = w.number(max).map_or(1.0, |v| v * factor);
                    let default = w.number(def).map_or(lo, |v| v * factor);
                    for n in [def, min, max] {
                        if !n.is_null() {
                            (w.l.node_free)(n);
                        }
                    }
                    b.values[i] = default as f32;
                    if let Ok(c) = CString::new(symbol.clone()) {
                        symbols.push((c, i));
                    }
                    let role = w.take((w.l.port_get)(plugin, port, designation));
                    if !is_input && (has(reports) || role.ends_with("#latency")) {
                        latency_port = Some(i);
                        continue;
                    }
                    if role.ends_with("#freeWheeling") {
                        b.values[i] = 0.0;
                        continue;
                    }
                    if has(hidden) || controls.len() >= MAX_PARAMS {
                        continue;
                    }
                    let mut points = Vec::new();
                    let set = (w.l.port_get_scale_points)(plugin, port);
                    if !set.is_null() {
                        let mut it = (w.l.scale_points_begin)(set);
                        while !(w.l.scale_points_is_end)(set, it) && points.len() < 256 {
                            let p = (w.l.scale_points_get)(set, it);
                            if let Some(v) = w.number((w.l.scale_point_get_value)(p)) {
                                points.push((v * factor, w.text((w.l.scale_point_get_label)(p))));
                            }
                            it = (w.l.scale_points_next)(set, it);
                        }
                        (w.l.scale_points_free)(set);
                    }
                    let group_node = (w.l.port_get)(plugin, port, group);
                    let group_name = if group_node.is_null() {
                        String::new()
                    } else {
                        let n = w.take((w.l.world_get)(w.world, group_node, name_pred, std::ptr::null_mut()));
                        (w.l.node_free)(group_node);
                        n
                    };
                    controls.push(Control {
                        info: ParamInfo {
                            id: i as u32,
                            name: w.take((w.l.port_get_name)(plugin, port)),
                            group: group_name,
                            min: lo,
                            max: hi.max(lo),
                            default,
                            stepped: has(integer) || has(toggled) || has(enumeration),
                            readonly: !is_input,
                        },
                        points,
                    });
                } else if !has(optional) {
                    return Err(format!("Anschluss „{symbol}“ hat eine nicht unterstützte Art"));
                }
            }
        }
        for n in [audio, control, cv, atom, input, optional, side, integer, toggled, enumeration, samplerate, reports, hidden, designation, group, name_pred] {
            unsafe { (w.l.node_free)(n) };
        }
        if inputs.is_empty() || inputs.len() != outputs.len() {
            return Err(format!("{} Eingangs-, aber {} Ausgangskanäle", inputs.len(), outputs.len()));
        }
        controls.sort_by(|a: &Control, b| a.info.group.cmp(&b.info.group).then(a.info.id.cmp(&b.info.id)));

        let instance = unsafe { (w.l.plugin_instantiate)(plugin, f64::from(RATE), features.as_ptr()) };
        if instance.is_null() {
            return Err("Plugin-Start (instantiate) abgelehnt".into());
        }
        let worker = unsafe {
            let c = CString::new(WORKER_IFACE).unwrap_or_default();
            (*(*instance).descriptor).extension_data.map_or(std::ptr::null(), |f| f(c.as_ptr())).cast::<WorkerIface>()
        };
        unsafe {
            let d = &*(*instance).descriptor;
            let handle = (*instance).handle;
            for i in 0..ports {
                let at: P = if !b.audio[i].is_empty() {
                    b.audio[i].as_mut_ptr().cast()
                } else if !b.atoms[i].is_empty() {
                    b.atoms[i].as_mut_ptr().cast()
                } else {
                    std::ptr::from_mut(&mut b.values[i]).cast()
                };
                (d.connect_port)(handle, i as u32, at);
            }
        }
        let atom_types = (urid(&format!("{ATOM}Sequence")), urid(&format!("{ATOM}Chunk")), float);
        Ok(Self {
            instance,
            plugin,
            uri: uri.into(),
            flags,
            buffers: b,
            features,
            _feature_data: feature_data,
            _feature_names: names,
            inputs,
            outputs,
            atom_in,
            atom_out,
            controls,
            presets: factory_presets(&world, plugin),
            symbols,
            latency_port,
            latency: 0,
            active: false,
            worker,
            atom_types,
            world,
        })
    }

    fn apply(&mut self, pending: &[ParamEvent]) {
        for e in pending {
            if let Some(c) = self.controls.iter().find(|c| c.info.id == e.id && !c.info.readonly) {
                self.buffers.values[e.id as usize] = e.value.clamp(c.info.min, c.info.max) as f32;
            }
        }
    }

    fn run(&mut self) {
        let (sequence, chunk, _) = self.atom_types;
        let b = &mut self.buffers;
        for &i in &self.atom_in {
            // Leere Ereignisfolge: Größe 8 (Kopf ohne Ereignisse), Art Sequence.
            b.atoms[i][0] = u64::from(sequence) << 32 | 8;
            b.atoms[i][1] = 0;
        }
        for &i in &self.atom_out {
            b.atoms[i][0] = u64::from(chunk) << 32 | (ATOM_BYTES - 8) as u64;
        }
        unsafe {
            let handle = (*self.instance).handle;
            let worker = self.worker.as_ref();
            let take = |f: fn(&mut Jobs) -> &mut Vec<Vec<u8>>| b.jobs.lock().map(|mut j| std::mem::take(f(&mut j))).unwrap_or_default();
            if let Some(response) = worker.and_then(|w| w.work_response) {
                for r in take(|j| &mut j.replies) {
                    response(handle, r.len() as u32, r.as_ptr().cast());
                }
            }
            ((*(*self.instance).descriptor).run)(handle, BLOCK as u32);
            if let Some(w) = worker {
                if let Some(end) = w.end_run {
                    end(handle);
                }
                let jobs: P = std::ptr::from_ref(&b.jobs).cast_mut().cast();
                for job in take(|j| &mut j.work) {
                    (w.work)(handle, respond, jobs, job.len() as u32, job.as_ptr().cast());
                }
            }
        }
    }

    fn reported_latency(&self) -> u32 {
        self.latency_port.map_or(0, |i| self.buffers.values[i].clamp(0.0, 1_000_000.0) as u32)
    }

    fn restore(&mut self, state: P) -> Result<(), String> {
        if state.is_null() {
            return Err("Zustand nicht lesbar".into());
        }
        let w = self.world.clone();
        unsafe {
            let of = w.text((w.l.state_get_plugin_uri)(state));
            if !of.is_empty() && of != self.uri {
                (w.l.state_free)(state);
                return Err(format!("Zustand gehört zu einem anderen Plugin ({of})"));
            }
            let data: P = std::ptr::from_mut(self).cast();
            (w.l.state_restore)(state, self.instance, set_value, data, 0, self.features.as_ptr());
            (w.l.state_free)(state);
        }
        Ok(())
    }
}

unsafe extern "C" fn get_value(symbol: *const c_char, data: P, size: *mut u32, kind: *mut u32) -> *const c_void {
    unsafe {
        let me = &*data.cast::<Instance>();
        let symbol = CStr::from_ptr(symbol);
        match me.symbols.iter().find(|(s, _)| s.as_c_str() == symbol) {
            Some((_, i)) => {
                *size = 4;
                *kind = me.atom_types.2;
                std::ptr::from_ref(&me.buffers.values[*i]).cast()
            }
            None => {
                *size = 0;
                *kind = 0;
                std::ptr::null()
            }
        }
    }
}

unsafe extern "C" fn set_value(symbol: *const c_char, data: P, value: *const c_void, size: u32, kind: u32) {
    unsafe {
        let me = &mut *data.cast::<Instance>();
        let symbol = CStr::from_ptr(symbol);
        let Some(i) = me.symbols.iter().find(|(s, _)| s.as_c_str() == symbol).map(|s| s.1) else { return };
        let name = |n: &str| urid(&format!("{ATOM}{n}"));
        let v = if kind == me.atom_types.2 && size == 4 {
            f64::from(*value.cast::<f32>())
        } else if kind == name("Double") && size == 8 {
            *value.cast::<f64>()
        } else if (kind == name("Int") || kind == name("Bool")) && size == 4 {
            f64::from(*value.cast::<i32>())
        } else if kind == name("Long") && size == 8 {
            *value.cast::<i64>() as f64
        } else {
            return;
        };
        if v.is_finite() {
            me.buffers.values[i] = v as f32;
        }
    }
}

impl Plugin for Instance {
    fn channels(&self) -> usize {
        self.inputs.len()
    }

    fn latency(&self) -> u32 {
        self.latency
    }

    fn activate(&mut self) -> Result<(), String> {
        unsafe {
            if let Some(f) = (*(*self.instance).descriptor).activate {
                f((*self.instance).handle);
            }
        }
        self.active = true;
        // Die Latenz steht erst nach einem Lauf im Anschluss.
        if self.latency_port.is_some() {
            self.run();
            self.latency = self.reported_latency();
        }
        Ok(())
    }

    fn start(&mut self) {}

    fn process(&mut self, block: &[Vec<f32>], map: &[usize], out: &mut [Vec<f32>], pending: &[ParamEvent], _dirty: &AtomicBool) {
        self.apply(pending);
        for (n, &port) in self.inputs.iter().enumerate() {
            let source = map.get(n).or_else(|| map.first()).copied().unwrap_or(0);
            self.buffers.audio[port].copy_from_slice(&block[source]);
        }
        self.run();
        for (n, &target) in map.iter().enumerate() {
            if let Some(&port) = self.outputs.get(n) {
                out[target].copy_from_slice(&self.buffers.audio[port]);
            }
        }
        if self.latency_port.is_some() && self.reported_latency() != self.latency {
            self.latency = self.reported_latency();
            self.flags.restart.store(true, Ordering::Release);
        }
    }

    fn param_infos(&self) -> Vec<ParamInfo> {
        self.controls.iter().map(|c| c.info.clone()).collect()
    }

    fn value(&self, id: u32) -> Option<(f64, String)> {
        let c = self.controls.iter().find(|c| c.info.id == id)?;
        let v = f64::from(self.buffers.values[id as usize]);
        if !v.is_finite() {
            return None;
        }
        let text = match c.points.iter().find(|p| (p.0 - v).abs() < 1e-4) {
            Some(p) => p.1.clone(),
            None if c.info.stepped => format!("{v:.0}"),
            None => format!("{v:.2}"),
        };
        Some((v, text))
    }

    fn save(&mut self) -> Result<Option<Vec<u8>>, String> {
        let w = self.world.clone();
        unsafe {
            let data: P = std::ptr::from_mut(self).cast();
            let none = std::ptr::null();
            // Flaggen 3: LV2_STATE_IS_POD | LV2_STATE_IS_PORTABLE.
            let state = (w.l.state_new_from_instance)(self.plugin, self.instance, urid_map(), none, none, none, none, get_value, data, 3, self.features.as_ptr());
            if state.is_null() {
                return Err("Zustand nicht sicherbar".into());
            }
            let text = (w.l.state_to_string)(w.world, urid_map(), urid_unmap(), state, c"urn:omp:state".as_ptr(), std::ptr::null());
            (w.l.state_free)(state);
            if text.is_null() {
                return Err("Zustand nicht sicherbar".into());
            }
            let out = CStr::from_ptr(text).to_bytes().to_vec();
            (w.l.free)(text.cast());
            if out.len() > MAX_STATE {
                return Err("Zustand zu groß".into());
            }
            Ok(Some(out))
        }
    }

    fn load(&mut self, data: &[u8]) -> Result<(), String> {
        let text = CString::new(data).map_err(|_| "Zustand nicht lesbar".to_string())?;
        let state = unsafe { (self.world.l.state_new_from_string)(self.world.world, urid_map(), text.as_ptr()) };
        self.restore(state)
    }

    fn flush(&mut self, pending: &[ParamEvent]) {
        self.apply(pending);
    }

    fn presets(&self) -> Vec<String> {
        self.presets.iter().map(|p| p.0.clone()).collect()
    }

    fn select_preset(&mut self, index: usize) -> Result<(), String> {
        let uri = self.presets.get(index).ok_or("Preset gibt es nicht")?.1.clone();
        let state = unsafe {
            let node = (self.world.l.new_uri)(self.world.world, uri.as_ptr());
            let state = (self.world.l.state_new_from_world)(self.world.world, urid_map(), node);
            (self.world.l.node_free)(node);
            state
        };
        self.restore(state)
    }

    /// Presetdatei im LV2-Format (Turtle), wie sie andere Hosts beim Speichern anlegen.
    fn import(&mut self, name: &str, data: &[u8]) -> Result<(), String> {
        if !data.windows(5).any(|w| w == b"lv2:p" || w == b"state" || w == b"pset:") {
            return Err("keine LV2-Presetdatei".into());
        }
        let file = crate::format::temp_file(name, data)?;
        let path = CString::new(file.to_string_lossy().into_owned()).map_err(|_| "Pfad ungültig".to_string())?;
        let state = unsafe { (self.world.l.state_new_from_file)(self.world.world, urid_map(), std::ptr::null_mut(), path.as_ptr()) };
        let _ = std::fs::remove_file(&file);
        self.restore(state)
    }
}

impl Drop for Instance {
    fn drop(&mut self) {
        unsafe {
            if self.active
                && let Some(f) = (*(*self.instance).descriptor).deactivate
            {
                f((*self.instance).handle);
            }
            (self.world.l.instance_free)(self.instance);
        }
    }
}
