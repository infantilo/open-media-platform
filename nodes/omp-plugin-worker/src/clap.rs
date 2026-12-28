//! CLAP-Seite (github.com/free-audio/clap, Header 1.2): Bibliothek laden, Instanzen erzeugen, die für Ton nötigen
//! Erweiterungen (audio-ports, params, state, latency) bedienen. Thread-Regeln der Spezifikation: alles außer
//! `start_processing`/`process`/`stop_processing` im Haupt-Thread.

use std::ffi::{CStr, CString, c_char, c_void};
use std::sync::atomic::{AtomicBool, Ordering};

use clap_sys::audio_buffer::clap_audio_buffer;
use clap_sys::entry::clap_plugin_entry;
use clap_sys::events::{CLAP_CORE_EVENT_SPACE_ID, CLAP_EVENT_PARAM_VALUE, clap_event_header, clap_event_param_value, clap_input_events, clap_output_events};
use clap_sys::ext::audio_ports::{CLAP_AUDIO_PORT_IS_MAIN, CLAP_EXT_AUDIO_PORTS, clap_audio_port_info, clap_plugin_audio_ports};
use clap_sys::ext::latency::{CLAP_EXT_LATENCY, clap_host_latency, clap_plugin_latency};
use clap_sys::ext::preset_load::{CLAP_EXT_PRESET_LOAD, clap_plugin_preset_load};
use clap_sys::ext::params::{CLAP_EXT_PARAMS, CLAP_PARAM_IS_HIDDEN, CLAP_PARAM_IS_READONLY, CLAP_PARAM_IS_STEPPED, clap_host_params, clap_param_info, clap_plugin_params};
use clap_sys::ext::state::{CLAP_EXT_STATE, clap_host_state, clap_plugin_state};
use clap_sys::ext::thread_check::{CLAP_EXT_THREAD_CHECK, clap_host_thread_check};
use clap_sys::factory::preset_discovery::CLAP_PRESET_DISCOVERY_LOCATION_FILE;
use clap_sys::factory::plugin_factory::{CLAP_PLUGIN_FACTORY_ID, clap_plugin_factory};
use clap_sys::host::clap_host;
use clap_sys::plugin::{clap_plugin, clap_plugin_descriptor};
use clap_sys::process::{CLAP_PROCESS_ERROR, clap_process};
use clap_sys::stream::{clap_istream, clap_ostream};
use clap_sys::version::CLAP_VERSION;
use omp_plugin_ipc::proto::{Found, ParamInfo};
use omp_plugin_ipc::{BLOCK, RATE};

use crate::presets::{self, Preset};
use crate::format::{Flags, MAX_PARAMS, MAX_STATE, Module, ParamEvent, Plugin};

thread_local! {
    static AUDIO_THREAD: std::cell::Cell<bool> = const { std::cell::Cell::new(false) };
}

pub fn mark_audio_thread() {
    AUDIO_THREAD.with(|a| a.set(true));
}

/// Die Zeiger wandern nur gemeinsam mit den Instanzen (hinter dem Mutex der Kette).
unsafe impl Send for Library {}

pub struct Library {
    entry: *const clap_plugin_entry,
    factory: *const clap_plugin_factory,
    handle: *mut c_void,
}

impl Library {
    pub fn open(path: &str) -> Result<Self, String> {
        let cpath = CString::new(path).map_err(|_| "Pfad ungültig".to_string())?;
        unsafe {
            let handle = libc::dlopen(cpath.as_ptr(), libc::RTLD_NOW | libc::RTLD_LOCAL);
            if handle.is_null() {
                let e = libc::dlerror();
                return Err(if e.is_null() { "nicht ladbar".into() } else { CStr::from_ptr(e).to_string_lossy().into_owned() });
            }
            let entry = libc::dlsym(handle, c"clap_entry".as_ptr()).cast::<clap_plugin_entry>();
            if entry.is_null() {
                libc::dlclose(handle);
                return Err("kein CLAP-Plugin (clap_entry fehlt)".into());
            }
            if !(*entry).init.is_some_and(|f| f(cpath.as_ptr())) {
                libc::dlclose(handle);
                return Err("clap_entry.init abgelehnt".into());
            }
            let factory = (*entry).get_factory.map_or(std::ptr::null(), |f| f(CLAP_PLUGIN_FACTORY_ID.as_ptr())).cast::<clap_plugin_factory>();
            let lib = Self { entry, factory, handle };
            if factory.is_null() {
                return Err("keine Plugin-Fabrik".into());
            }
            Ok(lib)
        }
    }

}

impl Module for Library {
    fn create(&self, id: &str, _channels: usize, flags: std::sync::Arc<Flags>) -> Result<(Box<dyn Plugin>, Found), String> {
        let (mut instance, found) = Instance::create(self, id, flags)?;
        // Die Suche lohnt nur, wenn das Plugin ein gefundenes Preset auch laden kann.
        if instance.preset_load().is_some() {
            instance.presets = unsafe { presets::discover((*self.entry).get_factory, id) };
        }
        Ok((Box::new(instance), found))
    }

    fn list(&self) -> Vec<Found> {
        let mut out = Vec::new();
        unsafe {
            let f = &*self.factory;
            let (Some(count), Some(get)) = (f.get_plugin_count, f.get_plugin_descriptor) else { return out };
            for i in 0..count(self.factory).min(1024) {
                if let Some(d) = get(self.factory, i).as_ref() {
                    out.push(found(d));
                }
            }
        }
        out
    }
}

impl Drop for Library {
    fn drop(&mut self) {
        unsafe {
            if let Some(f) = (*self.entry).deinit {
                f();
            }
            libc::dlclose(self.handle);
        }
    }
}

unsafe fn text(p: *const c_char) -> String {
    if p.is_null() { String::new() } else { unsafe { CStr::from_ptr(p) }.to_string_lossy().chars().take(512).collect() }
}

fn array_text(a: &[c_char]) -> String {
    let bytes: Vec<u8> = a.iter().take_while(|&&c| c != 0).map(|&c| c as u8).collect();
    String::from_utf8_lossy(&bytes).into_owned()
}

unsafe fn found(d: &clap_plugin_descriptor) -> Found {
    unsafe { Found { id: text(d.id), name: text(d.name), vendor: text(d.vendor), version: text(d.version), description: text(d.description) } }
}

struct HostData {
    flags: std::sync::Arc<Flags>,
}

unsafe fn flags<'a>(host: *const clap_host) -> &'a Flags {
    unsafe { &(*(*host).host_data.cast::<HostData>()).flags }
}

unsafe extern "C" fn host_restart(h: *const clap_host) {
    unsafe { flags(h) }.restart.store(true, Ordering::Release);
}
unsafe extern "C" fn host_process(_: *const clap_host) {}
unsafe extern "C" fn host_callback(h: *const clap_host) {
    unsafe { flags(h) }.callback.store(true, Ordering::Release);
}
unsafe extern "C" fn latency_changed(h: *const clap_host) {
    unsafe { flags(h) }.restart.store(true, Ordering::Release);
}
unsafe extern "C" fn mark_dirty(h: *const clap_host) {
    unsafe { flags(h) }.dirty.store(true, Ordering::Release);
}
unsafe extern "C" fn rescan(h: *const clap_host, _: u32) {
    unsafe { flags(h) }.dirty.store(true, Ordering::Release);
}
unsafe extern "C" fn clear(_: *const clap_host, _: u32, _: u32) {}
unsafe extern "C" fn request_flush(_: *const clap_host) {}
unsafe extern "C" fn is_main(_: *const clap_host) -> bool {
    !AUDIO_THREAD.with(std::cell::Cell::get)
}
unsafe extern "C" fn is_audio(_: *const clap_host) -> bool {
    AUDIO_THREAD.with(std::cell::Cell::get)
}

static HOST_LATENCY: clap_host_latency = clap_host_latency { changed: Some(latency_changed) };
static HOST_STATE: clap_host_state = clap_host_state { mark_dirty: Some(mark_dirty) };
static HOST_PARAMS: clap_host_params = clap_host_params { rescan: Some(rescan), clear: Some(clear), request_flush: Some(request_flush) };
static HOST_THREADS: clap_host_thread_check = clap_host_thread_check { is_main_thread: Some(is_main), is_audio_thread: Some(is_audio) };

unsafe extern "C" fn host_extension(_: *const clap_host, id: *const c_char) -> *const c_void {
    let id = unsafe { CStr::from_ptr(id) };
    if id == CLAP_EXT_LATENCY {
        std::ptr::from_ref(&HOST_LATENCY).cast()
    } else if id == CLAP_EXT_STATE {
        std::ptr::from_ref(&HOST_STATE).cast()
    } else if id == CLAP_EXT_PARAMS {
        std::ptr::from_ref(&HOST_PARAMS).cast()
    } else if id == CLAP_EXT_THREAD_CHECK {
        std::ptr::from_ref(&HOST_THREADS).cast()
    } else {
        std::ptr::null()
    }
}

unsafe extern "C" fn in_size(list: *const clap_input_events) -> u32 {
    unsafe { (*(*list).ctx.cast::<Vec<clap_event_param_value>>()).len() as u32 }
}
unsafe extern "C" fn in_get(list: *const clap_input_events, index: u32) -> *const clap_event_header {
    unsafe { (&(*(*list).ctx.cast::<Vec<clap_event_param_value>>())).get(index as usize).map_or(std::ptr::null(), |e| &e.header) }
}
unsafe extern "C" fn out_push(list: *const clap_output_events, event: *const clap_event_header) -> bool {
    unsafe {
        if !event.is_null() && (*event).type_ == CLAP_EVENT_PARAM_VALUE {
            (*(*list).ctx.cast::<AtomicBool>()).store(true, Ordering::Release);
        }
    }
    true
}

fn param_event(e: ParamEvent) -> clap_event_param_value {
    clap_event_param_value {
        header: clap_event_header { size: size_of::<clap_event_param_value>() as u32, time: 0, space_id: CLAP_CORE_EVENT_SPACE_ID, type_: CLAP_EVENT_PARAM_VALUE, flags: 0 },
        param_id: e.id,
        cookie: std::ptr::null_mut(),
        note_id: -1,
        port_index: -1,
        channel: -1,
        key: -1,
        value: e.value,
    }
}

/// Eine aktivierbare Plugin-Instanz. Der Host-Block liegt fest im Speicher, solange das Plugin lebt.
pub struct Instance {
    plugin: *const clap_plugin,
    _host: Box<clap_host>,
    _data: Box<HostData>,
    params: *const clap_plugin_params,
    state: *const clap_plugin_state,
    channels: usize,
    latency: u32,
    active: bool,
    /// Kanalzahl je Ton-Port (Ein- bzw. Ausgang) und der Hauptport.
    inputs: Ports,
    outputs: Ports,
    events: Vec<clap_event_param_value>,
    steady: i64,
    presets: Vec<Preset>,
}

/// Puffer aller Ton-Ports; nur der Hauptport trägt Ton, die übrigen bekommen Stille bzw. werden verworfen.
struct Ports {
    main: usize,
    data: Vec<Vec<Vec<f32>>>,
    pointers: Vec<Vec<*mut f32>>,
    buffers: Vec<clap_audio_buffer>,
}

impl Ports {
    fn new(counts: &[usize], main: usize) -> Self {
        let mut data: Vec<Vec<Vec<f32>>> = counts.iter().map(|&n| vec![vec![0.0; BLOCK]; n]).collect();
        let mut pointers: Vec<Vec<*mut f32>> = data.iter_mut().map(|p| p.iter_mut().map(|c| c.as_mut_ptr()).collect()).collect();
        let buffers = pointers
            .iter_mut()
            .map(|p| clap_audio_buffer { data32: p.as_mut_ptr(), data64: std::ptr::null_mut(), channel_count: p.len() as u32, latency: 0, constant_mask: 0 })
            .collect();
        Self { main, data, pointers, buffers }
    }
}

unsafe impl Send for Instance {}

impl Instance {
    fn create(lib: &Library, id: &str, flags: std::sync::Arc<Flags>) -> Result<(Self, Found), String> {
        let cid = CString::new(id).map_err(|_| "ID ungültig".to_string())?;
        let data = Box::new(HostData { flags });
        let host = Box::new(clap_host {
            clap_version: CLAP_VERSION,
            host_data: std::ptr::from_ref(data.as_ref()).cast_mut().cast(),
            name: c"OpenMediaPlatform".as_ptr(),
            vendor: c"OpenMediaPlatform".as_ptr(),
            url: c"".as_ptr(),
            version: c"1".as_ptr(),
            get_extension: Some(host_extension),
            request_restart: Some(host_restart),
            request_process: Some(host_process),
            request_callback: Some(host_callback),
        });
        unsafe {
            let create = (*lib.factory).create_plugin.ok_or("Fabrik ohne create_plugin")?;
            let plugin = create(lib.factory, host.as_ref(), cid.as_ptr());
            if plugin.is_null() {
                return Err(format!("Plugin {id} gibt es in der Datei nicht"));
            }
            let p = &*plugin;
            if !p.init.is_some_and(|f| f(plugin)) {
                if let Some(d) = p.destroy {
                    d(plugin);
                }
                return Err("Plugin-Start (init) abgelehnt".into());
            }
            let ext = |name: &CStr| p.get_extension.map_or(std::ptr::null(), |f| f(plugin, name.as_ptr()));
            let descriptor = p.desc.as_ref().map(|d| found(d)).unwrap_or_default();
            let mut instance = Instance {
                plugin,
                _host: host,
                _data: data,
                params: ext(CLAP_EXT_PARAMS).cast(),
                state: ext(CLAP_EXT_STATE).cast(),
                channels: 0,
                latency: 0,
                active: false,
                inputs: Ports::new(&[], 0),
                outputs: Ports::new(&[], 0),
                events: Vec::with_capacity(256),
                steady: 0,
                presets: Vec::new(),
            };
            let ports = ext(CLAP_EXT_AUDIO_PORTS).cast::<clap_plugin_audio_ports>();
            let (ins, in_main) = port_layout(plugin, ports, true)?;
            let (outs, out_main) = port_layout(plugin, ports, false)?;
            if ins[in_main] != outs[out_main] {
                return Err(format!("{} Eingangs-, aber {} Ausgangskanäle", ins[in_main], outs[out_main]));
            }
            instance.channels = ins[in_main];
            instance.inputs = Ports::new(&ins, in_main);
            instance.outputs = Ports::new(&outs, out_main);
            Ok((instance, descriptor))
        }
    }
}

impl Instance {
    fn preset_load(&self) -> Option<unsafe extern "C" fn(*const clap_plugin, u32, *const c_char, *const c_char) -> bool> {
        unsafe {
            let ext = (*self.plugin).get_extension.map_or(std::ptr::null(), |f| f(self.plugin, CLAP_EXT_PRESET_LOAD.as_ptr())).cast::<clap_plugin_preset_load>();
            ext.as_ref().and_then(|e| e.from_location)
        }
    }
}

impl Plugin for Instance {
    fn presets(&self) -> Vec<String> {
        self.presets.iter().map(|p| p.name.clone()).collect()
    }

    fn select_preset(&mut self, index: usize) -> Result<(), String> {
        let load = self.preset_load().ok_or("keine Werkspresets")?;
        let p = self.presets.get(index).ok_or("Preset gibt es nicht")?;
        let pointer = |s: &Option<CString>| s.as_ref().map_or(std::ptr::null(), |s| s.as_ptr());
        if unsafe { load(self.plugin, p.kind, pointer(&p.location), pointer(&p.load_key)) } { Ok(()) } else { Err("Preset vom Plugin abgelehnt".into()) }
    }

    fn channels(&self) -> usize {
        self.channels
    }

    fn latency(&self) -> u32 {
        self.latency
    }

    /// Haupt-Thread, nach dem Laden des Zustands. Die Latenz gilt ab hier bis zum Abbau.
    fn activate(&mut self) -> Result<(), String> {
        unsafe {
            let p = &*self.plugin;
            if !p.activate.is_some_and(|f| f(self.plugin, RATE as f64, BLOCK as u32, BLOCK as u32)) {
                return Err("Aktivierung abgelehnt".into());
            }
            self.active = true;
            let latency = p.get_extension.map_or(std::ptr::null(), |f| f(self.plugin, CLAP_EXT_LATENCY.as_ptr())).cast::<clap_plugin_latency>();
            self.latency = latency.as_ref().and_then(|l| l.get).map_or(0, |f| f(self.plugin));
        }
        Ok(())
    }

    /// Ton-Thread.
    fn start(&mut self) {
        unsafe {
            if let Some(f) = (*self.plugin).start_processing {
                f(self.plugin);
            }
        }
    }

    /// Ton-Thread: ein Block; `map[i]` = Kanal der Kette für Plugin-Kanal `i`.
    fn process(&mut self, block: &[Vec<f32>], map: &[usize], out: &mut [Vec<f32>], pending: &[ParamEvent], dirty: &AtomicBool) {
        self.events.clear();
        self.events.extend(pending.iter().take(256).copied().map(param_event));
        for (i, dst) in self.inputs.data[self.inputs.main].iter_mut().enumerate() {
            let source = map.get(i).or_else(|| map.first()).copied().unwrap_or(0);
            dst.copy_from_slice(&block[source]);
        }
        let in_events = clap_input_events { ctx: std::ptr::from_mut(&mut self.events).cast(), size: Some(in_size), get: Some(in_get) };
        let out_events = clap_output_events { ctx: std::ptr::from_ref(dirty).cast_mut().cast(), try_push: Some(out_push) };
        let data = clap_process {
            steady_time: self.steady,
            frames_count: BLOCK as u32,
            transport: std::ptr::null(),
            audio_inputs: self.inputs.buffers.as_ptr(),
            audio_outputs: self.outputs.buffers.as_mut_ptr(),
            audio_inputs_count: self.inputs.buffers.len() as u32,
            audio_outputs_count: self.outputs.buffers.len() as u32,
            in_events: &in_events,
            out_events: &out_events,
        };
        self.steady += BLOCK as i64;
        let ok = unsafe { (*self.plugin).process.is_some_and(|f| f(self.plugin, &data) != CLAP_PROCESS_ERROR) };
        if ok {
            // Nur die Kanäle zurückschreiben, die wirklich aus der Kette kommen (Mono in ein Stereo-Plugin: nur links).
            for (i, &target) in map.iter().enumerate() {
                out[target].copy_from_slice(&self.outputs.data[self.outputs.main][i]);
            }
        }
        let _ = &self.outputs.pointers;
    }

    fn param_infos(&self) -> Vec<ParamInfo> {
        let mut out = Vec::new();
        unsafe {
            let Some(p) = self.params.as_ref() else { return out };
            let (Some(count), Some(get)) = (p.count, p.get_info) else { return out };
            for i in 0..count(self.plugin).min(MAX_PARAMS as u32) {
                let mut info: clap_param_info = std::mem::zeroed();
                if !get(self.plugin, i, &mut info) || info.flags & CLAP_PARAM_IS_HIDDEN != 0 {
                    continue;
                }
                out.push(ParamInfo {
                    id: info.id,
                    name: array_text(&info.name),
                    group: array_text(&info.module),
                    min: info.min_value,
                    max: info.max_value,
                    default: info.default_value,
                    stepped: info.flags & CLAP_PARAM_IS_STEPPED != 0,
                    readonly: info.flags & CLAP_PARAM_IS_READONLY != 0,
                });
            }
        }
        out
    }

    fn value(&self, id: u32) -> Option<(f64, String)> {
        unsafe {
            let p = self.params.as_ref()?;
            let mut v = 0.0;
            if !p.get_value?(self.plugin, id, &mut v) || !v.is_finite() {
                return None;
            }
            let mut buf = [0 as c_char; 128];
            let text = match p.value_to_text {
                Some(f) if f(self.plugin, id, v, buf.as_mut_ptr(), buf.len() as u32) => array_text(&buf),
                _ => format!("{v:.2}"),
            };
            Some((v, text))
        }
    }

    fn save(&mut self) -> Result<Option<Vec<u8>>, String> {
        unsafe {
            let Some(save) = self.state.as_ref().and_then(|s| s.save) else { return Ok(None) };
            let mut buf: Vec<u8> = Vec::new();
            let stream = clap_ostream { ctx: std::ptr::from_mut(&mut buf).cast(), write: Some(stream_write) };
            if !save(self.plugin, &stream) {
                return Err("Zustand nicht sicherbar (zu groß oder vom Plugin abgelehnt)".into());
            }
            Ok(Some(buf))
        }
    }

    fn load(&mut self, data: &[u8]) -> Result<(), String> {
        unsafe {
            let load = self.state.as_ref().and_then(|s| s.load).ok_or("Plugin lädt keinen Zustand")?;
            let mut reader = (data, 0usize);
            let stream = clap_istream { ctx: std::ptr::from_mut(&mut reader).cast(), read: Some(stream_read) };
            if load(self.plugin, &stream) { Ok(()) } else { Err("Zustand vom Plugin abgelehnt".into()) }
        }
    }

    /// Haupt-Thread, Instanz noch inaktiv oder ohne laufenden Ton.
    fn flush(&mut self, pending: &[ParamEvent]) {
        let mut events: Vec<clap_event_param_value> = pending.iter().copied().map(param_event).collect();
        let dirty = AtomicBool::new(false);
        unsafe {
            let Some(flush) = self.params.as_ref().and_then(|p| p.flush) else { return };
            let in_events = clap_input_events { ctx: std::ptr::from_mut(&mut events).cast(), size: Some(in_size), get: Some(in_get) };
            let out_events = clap_output_events { ctx: std::ptr::from_ref(&dirty).cast_mut().cast(), try_push: Some(out_push) };
            flush(self.plugin, &in_events, &out_events);
        }
    }

    fn on_main_thread(&mut self) {
        unsafe {
            if let Some(f) = (*self.plugin).on_main_thread {
                f(self.plugin);
            }
        }
    }

    /// CLAP kennt kein gemeinsames Presetformat: die Datei geht an `preset-load`, falls das Plugin es hat, sonst gilt sie
    /// als sein Zustand.
    fn import(&mut self, name: &str, data: &[u8]) -> Result<(), String> {
        unsafe {
            let p = &*self.plugin;
            let ext = p.get_extension.map_or(std::ptr::null(), |f| f(self.plugin, CLAP_EXT_PRESET_LOAD.as_ptr())).cast::<clap_plugin_preset_load>();
            if let Some(load) = ext.as_ref().and_then(|e| e.from_location) {
                let file = crate::format::temp_file(name, data)?;
                let path = CString::new(file.to_string_lossy().into_owned()).map_err(|_| "Pfad ungültig".to_string())?;
                let ok = load(self.plugin, CLAP_PRESET_DISCOVERY_LOCATION_FILE, path.as_ptr(), std::ptr::null());
                let _ = std::fs::remove_file(&file);
                if ok {
                    return Ok(());
                }
            }
        }
        self.load(data).map_err(|_| "Plugin nimmt diese Datei nicht an".into())
    }
}

impl Drop for Instance {
    fn drop(&mut self) {
        unsafe {
            let p = &*self.plugin;
            if self.active
                && let Some(f) = p.deactivate
            {
                f(self.plugin);
            }
            if let Some(f) = p.destroy {
                f(self.plugin);
            }
        }
    }
}

unsafe fn port_layout(plugin: *const clap_plugin, ports: *const clap_plugin_audio_ports, input: bool) -> Result<(Vec<usize>, usize), String> {
    let side = if input { "Eingang" } else { "Ausgang" };
    unsafe {
        let p = ports.as_ref().ok_or("Plugin ohne Ton-Anschlüsse")?;
        let (Some(count), Some(get)) = (p.count, p.get) else { return Err("Plugin ohne Ton-Anschlüsse".into()) };
        let mut channels = Vec::new();
        let mut main = None;
        for i in 0..count(plugin, input).min(16) {
            let mut info: clap_audio_port_info = std::mem::zeroed();
            if !get(plugin, i, input, &mut info) {
                return Err(format!("{side}: Anschluss nicht lesbar"));
            }
            if info.flags & CLAP_AUDIO_PORT_IS_MAIN != 0 {
                main = Some(channels.len());
            }
            channels.push((info.channel_count as usize).min(32));
        }
        let main = main.unwrap_or(0);
        if channels.get(main).is_none_or(|&c| c == 0) {
            return Err(format!("Plugin ohne Ton-{side}"));
        }
        Ok((channels, main))
    }
}

unsafe extern "C" fn stream_write(stream: *const clap_ostream, buffer: *const c_void, size: u64) -> i64 {
    unsafe {
        let buf = &mut *(*stream).ctx.cast::<Vec<u8>>();
        if size as usize > MAX_STATE - buf.len() {
            return -1;
        }
        buf.extend_from_slice(std::slice::from_raw_parts(buffer.cast::<u8>(), size as usize));
        size as i64
    }
}

unsafe extern "C" fn stream_read(stream: *const clap_istream, buffer: *mut c_void, size: u64) -> i64 {
    unsafe {
        let (data, pos) = &mut *(*stream).ctx.cast::<(&[u8], usize)>();
        let n = (size as usize).min(data.len() - *pos);
        std::ptr::copy_nonoverlapping(data[*pos..].as_ptr(), buffer.cast::<u8>(), n);
        *pos += n;
        n as i64
    }
}
