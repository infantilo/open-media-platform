//! Prüf-Plugins für den Plugin-Host (kein Produktbestandteil): Pegel, Verzögerung mit gemeldeter Latenz und Störfälle.
//! Ein Stereo-Eingang, ein Stereo-Ausgang; `…mono` mit je einem Kanal. Parameter 0 ist Pegel bzw. Verzögerung bzw. Auslöser.

use std::ffi::{CStr, c_char, c_void};

use clap_sys::entry::clap_plugin_entry;
use clap_sys::events::{CLAP_EVENT_PARAM_VALUE, clap_event_header, clap_event_param_value};
use clap_sys::ext::audio_ports::{CLAP_AUDIO_PORT_IS_MAIN, CLAP_EXT_AUDIO_PORTS, clap_audio_port_info, clap_plugin_audio_ports};
use clap_sys::ext::latency::{CLAP_EXT_LATENCY, clap_plugin_latency};
use clap_sys::ext::params::{CLAP_EXT_PARAMS, CLAP_PARAM_IS_STEPPED, clap_param_info, clap_plugin_params};
use clap_sys::ext::state::{CLAP_EXT_STATE, clap_plugin_state};
use clap_sys::ext::preset_load::{CLAP_EXT_PRESET_LOAD, clap_plugin_preset_load};
use clap_sys::factory::preset_discovery::*;
use clap_sys::universal_plugin_id::clap_universal_plugin_id;
use clap_sys::factory::plugin_factory::{CLAP_PLUGIN_FACTORY_ID, clap_plugin_factory};
use clap_sys::host::clap_host;
use clap_sys::id::clap_id;
use clap_sys::plugin::{clap_plugin, clap_plugin_descriptor};
use clap_sys::process::{CLAP_PROCESS_CONTINUE, clap_process, clap_process_status};
use clap_sys::stream::{clap_istream, clap_ostream};
use clap_sys::version::CLAP_VERSION;

#[derive(Clone, Copy, PartialEq)]
enum Kind {
    Gain,
    Mono,
    Delay,
    Fault,
}

const KINDS: [Kind; 4] = [Kind::Gain, Kind::Mono, Kind::Delay, Kind::Fault];

struct Features([*const c_char; 2]);
unsafe impl Sync for Features {}
static FEATURES: Features = Features([c"audio-effect".as_ptr(), std::ptr::null()]);

const fn descriptor(id: &'static CStr, name: &'static CStr) -> clap_plugin_descriptor {
    clap_plugin_descriptor {
        clap_version: CLAP_VERSION,
        id: id.as_ptr(),
        name: name.as_ptr(),
        vendor: c"OMP".as_ptr(),
        url: c"".as_ptr(),
        manual_url: c"".as_ptr(),
        support_url: c"".as_ptr(),
        version: c"1.0".as_ptr(),
        description: c"Test plugin".as_ptr(),
        features: FEATURES.0.as_ptr(),
    }
}

static DESCRIPTORS: [clap_plugin_descriptor; 4] = [
    descriptor(c"omp.test.gain", c"OMP Test Gain"),
    descriptor(c"omp.test.mono", c"OMP Test Gain Mono"),
    descriptor(c"omp.test.delay", c"OMP Test Delay"),
    descriptor(c"omp.test.fault", c"OMP Test Fault"),
];

struct State {
    kind: Kind,
    value: f64,
    /// Bei Aktivierung eingefrorene Verzögerung in Samples.
    latency: u32,
    lines: [Vec<f32>; 2],
    pos: usize,
    host: *const clap_host,
}

unsafe fn state<'a>(p: *const clap_plugin) -> &'a mut State {
    unsafe { &mut *(*p).plugin_data.cast::<State>() }
}

unsafe extern "C" fn init(_: *const clap_plugin) -> bool {
    true
}
unsafe extern "C" fn destroy(p: *const clap_plugin) {
    unsafe {
        drop(Box::from_raw((*p).plugin_data.cast::<State>()));
        drop(Box::from_raw(p.cast_mut()));
    }
}
unsafe extern "C" fn activate(p: *const clap_plugin, _: f64, _: u32, _: u32) -> bool {
    let s = unsafe { state(p) };
    s.latency = if s.kind == Kind::Delay { s.value.max(0.0) as u32 } else { 0 };
    s.lines = [vec![0.0; s.latency as usize], vec![0.0; s.latency as usize]];
    s.pos = 0;
    true
}
unsafe extern "C" fn deactivate(_: *const clap_plugin) {}
unsafe extern "C" fn start(_: *const clap_plugin) -> bool {
    true
}
unsafe extern "C" fn stop(_: *const clap_plugin) {}
unsafe extern "C" fn reset(_: *const clap_plugin) {}
unsafe extern "C" fn on_main_thread(_: *const clap_plugin) {}

unsafe fn events(s: &mut State, list: *const clap_sys::events::clap_input_events) {
    unsafe {
        let Some(list) = list.as_ref() else { return };
        let (Some(size), Some(get)) = (list.size, list.get) else { return };
        for i in 0..size(list) {
            let h: *const clap_event_header = get(list, i);
            if !h.is_null() && (*h).type_ == CLAP_EVENT_PARAM_VALUE {
                let e = &*h.cast::<clap_event_param_value>();
                if e.param_id == 0 {
                    s.value = e.value;
                }
            }
        }
    }
}

unsafe extern "C" fn process(p: *const clap_plugin, data: *const clap_process) -> clap_process_status {
    unsafe {
        let s = state(p);
        let d = &*data;
        events(s, d.in_events);
        // Geänderte Verzögerung gilt erst nach einem Neustart: beim Host anmelden.
        if s.kind == Kind::Delay
            && s.value.max(0.0) as u32 != s.latency
            && let Some(restart) = s.host.as_ref().and_then(|h| h.request_restart)
        {
            restart(s.host);
        }
        // Störfälle: 1 = Absturz, 2 = Hänger, 3 = ungültige Werte.
        if s.kind == Kind::Fault {
            match s.value as i32 {
                1 => std::process::abort(),
                2 => loop {
                    std::thread::sleep(std::time::Duration::from_secs(1));
                },
                _ => {}
            }
        }
        let gain = match s.kind {
            Kind::Gain | Kind::Mono => 10f64.powf(s.value / 20.0) as f32,
            _ => 1.0,
        };
        let (input, output) = (&*d.audio_inputs, &mut *d.audio_outputs);
        let len = s.latency as usize;
        for n in 0..d.frames_count as usize {
            for c in 0..(input.channel_count as usize).min(2) {
                let mut x = *(*input.data32.add(c)).add(n);
                if len > 0 {
                    std::mem::swap(&mut x, &mut s.lines[c][s.pos]);
                }
                if s.kind == Kind::Fault && s.value as i32 == 3 {
                    x = f32::NAN;
                }
                *(*output.data32.add(c)).add(n) = if gain == 1.0 { x } else { x * gain };
            }
            if len > 0 {
                s.pos = (s.pos + 1) % len;
            }
        }
        CLAP_PROCESS_CONTINUE
    }
}

unsafe extern "C" fn port_count(_: *const clap_plugin, _: bool) -> u32 {
    1
}
unsafe extern "C" fn port_get(p: *const clap_plugin, index: u32, _: bool, info: *mut clap_audio_port_info) -> bool {
    if index != 0 {
        return false;
    }
    unsafe {
        std::ptr::write_bytes(info, 0, 1);
        (*info).flags = CLAP_AUDIO_PORT_IS_MAIN;
        (*info).channel_count = if state(p).kind == Kind::Mono { 1 } else { 2 };
        (*info).in_place_pair = u32::MAX;
    }
    true
}
static PORTS: clap_plugin_audio_ports = clap_plugin_audio_ports { count: Some(port_count), get: Some(port_get) };

unsafe extern "C" fn latency(p: *const clap_plugin) -> u32 {
    unsafe { state(p).latency }
}
static LATENCY: clap_plugin_latency = clap_plugin_latency { get: Some(latency) };

fn copy_name(dst: &mut [c_char], s: &str) {
    for (d, b) in dst.iter_mut().zip(s.bytes().chain(std::iter::once(0))) {
        *d = b as c_char;
    }
}

unsafe extern "C" fn param_count(_: *const clap_plugin) -> u32 {
    1
}
unsafe extern "C" fn param_info(p: *const clap_plugin, index: u32, info: *mut clap_param_info) -> bool {
    if index != 0 {
        return false;
    }
    unsafe {
        std::ptr::write_bytes(info, 0, 1);
        let i = &mut *info;
        let (name, min, max, stepped) = match state(p).kind {
            Kind::Gain | Kind::Mono => ("Gain", -60.0, 12.0, false),
            Kind::Delay => ("Delay", 0.0, 24000.0, true),
            Kind::Fault => ("Fault", 0.0, 3.0, true),
        };
        copy_name(&mut i.name, name);
        i.min_value = min;
        i.max_value = max;
        i.flags = if stepped { CLAP_PARAM_IS_STEPPED } else { 0 };
    }
    true
}
unsafe extern "C" fn param_value(p: *const clap_plugin, id: clap_id, out: *mut f64) -> bool {
    if id != 0 {
        return false;
    }
    unsafe { *out = state(p).value };
    true
}
unsafe extern "C" fn param_text(p: *const clap_plugin, _: clap_id, value: f64, out: *mut c_char, cap: u32) -> bool {
    unsafe {
        let text = match state(p).kind {
            Kind::Gain | Kind::Mono => format!("{value:.1} dB"),
            Kind::Delay => format!("{value:.0} smp"),
            Kind::Fault => format!("{value:.0}"),
        };
        copy_name(std::slice::from_raw_parts_mut(out, cap as usize), &text);
    }
    true
}
unsafe extern "C" fn param_flush(p: *const clap_plugin, list: *const clap_sys::events::clap_input_events, _: *const clap_sys::events::clap_output_events) {
    unsafe { events(state(p), list) }
}
static PARAMS: clap_plugin_params = clap_plugin_params { count: Some(param_count), get_info: Some(param_info), get_value: Some(param_value), value_to_text: Some(param_text), text_to_value: None, flush: Some(param_flush) };

unsafe extern "C" fn save(p: *const clap_plugin, stream: *const clap_ostream) -> bool {
    unsafe {
        let bytes = state(p).value.to_le_bytes();
        let Some(write) = (*stream).write else { return false };
        write(stream, bytes.as_ptr().cast(), 8) == 8
    }
}
unsafe extern "C" fn load(p: *const clap_plugin, stream: *const clap_istream) -> bool {
    unsafe {
        let mut bytes = [0u8; 8];
        let Some(read) = (*stream).read else { return false };
        let mut got = 0;
        while got < 8 {
            let n = read(stream, bytes[got..].as_mut_ptr().cast(), (8 - got) as u64);
            if n <= 0 {
                return false;
            }
            got += n as usize;
        }
        state(p).value = f64::from_le_bytes(bytes);
    }
    true
}
static STATE: clap_plugin_state = clap_plugin_state { save: Some(save), load: Some(load) };

/// Werkspresets des Pegel-Plugins: Name und Ladeschlüssel (= Pegel in dB).
const PRESETS: [(&CStr, &CStr); 2] = [(c"Leise", c"-20"), (c"Neutral", c"0")];

unsafe extern "C" fn from_location(p: *const clap_plugin, kind: u32, _: *const c_char, key: *const c_char) -> bool {
    if kind != CLAP_PRESET_DISCOVERY_LOCATION_PLUGIN || key.is_null() {
        return false;
    }
    let value = unsafe { CStr::from_ptr(key) }.to_str().ok().and_then(|k| k.parse().ok());
    unsafe { value.map(|v| state(p).value = v).is_some() }
}
static PRESET_LOAD: clap_plugin_preset_load = clap_plugin_preset_load { from_location: Some(from_location) };

unsafe extern "C" fn provider_init(p: *const clap_preset_discovery_provider) -> bool {
    unsafe {
        let indexer = &*(*p).provider_data.cast::<clap_preset_discovery_indexer>();
        let location = clap_preset_discovery_location { flags: 1, name: c"Factory".as_ptr(), kind: CLAP_PRESET_DISCOVERY_LOCATION_PLUGIN, location: std::ptr::null() };
        indexer.declare_location.is_some_and(|f| f(indexer, &location))
    }
}
unsafe extern "C" fn provider_destroy(p: *const clap_preset_discovery_provider) {
    unsafe { drop(Box::from_raw(p.cast_mut())) }
}
unsafe extern "C" fn provider_metadata(_: *const clap_preset_discovery_provider, _: u32, _: *const c_char, r: *const clap_preset_discovery_metadata_receiver) -> bool {
    unsafe {
        let r_ref = &*r;
        let (Some(begin), Some(add)) = (r_ref.begin_preset, r_ref.add_plugin_id) else { return false };
        for (name, key) in PRESETS {
            begin(r, name.as_ptr(), key.as_ptr());
            add(r, &clap_universal_plugin_id { abi: c"clap".as_ptr(), id: c"omp.test.gain".as_ptr() });
        }
        // Gehört einem anderen Plugin und darf nicht angeboten werden.
        begin(r, c"Fremd".as_ptr(), c"1".as_ptr());
        add(r, &clap_universal_plugin_id { abi: c"clap".as_ptr(), id: c"omp.test.delay".as_ptr() });
    }
    true
}

static PROVIDER: clap_preset_discovery_provider_descriptor = clap_preset_discovery_provider_descriptor { clap_version: CLAP_VERSION, id: c"omp.test.presets".as_ptr(), name: c"Test presets".as_ptr(), vendor: c"OMP".as_ptr() };
unsafe extern "C" fn provider_count(_: *const clap_preset_discovery_factory) -> u32 {
    1
}
unsafe extern "C" fn provider_descriptor(_: *const clap_preset_discovery_factory, index: u32) -> *const clap_preset_discovery_provider_descriptor {
    if index == 0 { std::ptr::from_ref(&PROVIDER) } else { std::ptr::null() }
}
unsafe extern "C" fn provider_create(_: *const clap_preset_discovery_factory, indexer: *const clap_preset_discovery_indexer, _: *const c_char) -> *const clap_preset_discovery_provider {
    Box::into_raw(Box::new(clap_preset_discovery_provider {
        desc: &PROVIDER,
        provider_data: indexer.cast_mut().cast(),
        init: Some(provider_init),
        destroy: Some(provider_destroy),
        get_metadata: Some(provider_metadata),
        get_extension: None,
    }))
}
static DISCOVERY: clap_preset_discovery_factory = clap_preset_discovery_factory { count: Some(provider_count), get_descriptor: Some(provider_descriptor), create: Some(provider_create) };

unsafe extern "C" fn extension(p: *const clap_plugin, id: *const c_char) -> *const c_void {
    let id = unsafe { CStr::from_ptr(id) };
    if id == CLAP_EXT_AUDIO_PORTS {
        std::ptr::from_ref(&PORTS).cast()
    } else if id == CLAP_EXT_PARAMS {
        std::ptr::from_ref(&PARAMS).cast()
    } else if id == CLAP_EXT_STATE {
        std::ptr::from_ref(&STATE).cast()
    } else if id == CLAP_EXT_LATENCY {
        std::ptr::from_ref(&LATENCY).cast()
    } else if id == CLAP_EXT_PRESET_LOAD && unsafe { state(p).kind } == Kind::Gain {
        std::ptr::from_ref(&PRESET_LOAD).cast()
    } else {
        std::ptr::null()
    }
}

unsafe extern "C" fn count(_: *const clap_plugin_factory) -> u32 {
    KINDS.len() as u32
}
unsafe extern "C" fn get_descriptor(_: *const clap_plugin_factory, index: u32) -> *const clap_plugin_descriptor {
    DESCRIPTORS.get(index as usize).map_or(std::ptr::null(), std::ptr::from_ref)
}
unsafe extern "C" fn create(_: *const clap_plugin_factory, host: *const clap_host, id: *const c_char) -> *const clap_plugin {
    let id = unsafe { CStr::from_ptr(id) };
    let Some(n) = DESCRIPTORS.iter().position(|d| unsafe { CStr::from_ptr(d.id) } == id) else { return std::ptr::null() };
    let state = Box::new(State { kind: KINDS[n], value: 0.0, latency: 0, lines: Default::default(), pos: 0, host });
    Box::into_raw(Box::new(clap_plugin {
        desc: &DESCRIPTORS[n],
        plugin_data: Box::into_raw(state).cast(),
        init: Some(init),
        destroy: Some(destroy),
        activate: Some(activate),
        deactivate: Some(deactivate),
        start_processing: Some(start),
        stop_processing: Some(stop),
        reset: Some(reset),
        process: Some(process),
        get_extension: Some(extension),
        on_main_thread: Some(on_main_thread),
    }))
}
static FACTORY: clap_plugin_factory = clap_plugin_factory { get_plugin_count: Some(count), get_plugin_descriptor: Some(get_descriptor), create_plugin: Some(create) };

unsafe extern "C" fn entry_init(_: *const c_char) -> bool {
    true
}
unsafe extern "C" fn entry_deinit() {}
unsafe extern "C" fn get_factory(id: *const c_char) -> *const c_void {
    let id = unsafe { CStr::from_ptr(id) };
    if id == CLAP_PLUGIN_FACTORY_ID {
        std::ptr::from_ref(&FACTORY).cast()
    } else if id == CLAP_PRESET_DISCOVERY_FACTORY_ID {
        std::ptr::from_ref(&DISCOVERY).cast()
    } else {
        std::ptr::null()
    }
}

#[unsafe(no_mangle)]
#[allow(non_upper_case_globals)]
pub static clap_entry: clap_plugin_entry = clap_plugin_entry { clap_version: CLAP_VERSION, init: Some(entry_init), deinit: Some(entry_deinit), get_factory: Some(get_factory) };
