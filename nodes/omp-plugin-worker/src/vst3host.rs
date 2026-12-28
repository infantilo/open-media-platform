//! VST3-Seite (Bindings aus den MIT-lizenzierten Headern, Crate `vst3`). Ein Ordner `*.vst3` ist eine „Datei“.
//! Thread-Regeln: Steuerung (`IEditController`) und Zustand im Haupt-Thread, `process` im Ton-Thread; die Kette liegt
//! hinter einem Mutex, gleichzeitig läuft nie beides.

use std::cell::{Cell, RefCell};
use std::collections::HashMap;
use std::ffi::{CStr, CString, c_char, c_void};
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};

use omp_plugin_ipc::proto::{Found, ParamInfo};
use omp_plugin_ipc::{BLOCK, RATE};
use vst3::Steinberg::Vst::*;
use vst3::Steinberg::*;
use vst3::{Class, ComPtr, ComWrapper, Interface};

use crate::format::{Flags, MAX_PARAMS, MAX_PRESETS, MAX_STATE, Module, ParamEvent, Plugin};

const BLOB_MAGIC: &[u8; 4] = b"OVS1";

fn wide(s: &str, out: &mut [u16]) {
    let n = out.len() - 1;
    for (i, o) in out.iter_mut().enumerate() {
        *o = 0;
        if i < n
            && let Some(c) = s.encode_utf16().nth(i)
        {
            *o = c;
        }
    }
}

fn narrow(s: &[u16]) -> String {
    String::from_utf16_lossy(&s[..s.iter().position(|&c| c == 0).unwrap_or(s.len())])
}

fn narrow8(s: &[c_char]) -> String {
    let bytes: Vec<u8> = s.iter().take_while(|&&c| c != 0).map(|&c| c as u8).collect();
    String::from_utf8_lossy(&bytes).into_owned()
}

fn hex(id: &TUID) -> String {
    id.iter().map(|&b| format!("{:02X}", b as u8)).collect()
}

fn parse_hex(s: &str) -> Option<TUID> {
    if s.len() != 32 || !s.is_ascii() {
        return None;
    }
    let mut id: TUID = [0; 16];
    for (i, o) in id.iter_mut().enumerate() {
        *o = u8::from_str_radix(&s[i * 2..i * 2 + 2], 16).ok()? as c_char;
    }
    Some(id)
}

// ---- Objekte, die der Host dem Plugin gibt ------------------------------------------------------------------------------

struct HostApp;

impl Class for HostApp {
    type Interfaces = (IHostApplication,);
}

impl IHostApplicationTrait for HostApp {
    unsafe fn getName(&self, name: *mut String128) -> tresult {
        unsafe { wide("OpenMediaPlatform", &mut *name) };
        kResultOk
    }

    unsafe fn createInstance(&self, cid: *mut TUID, _iid: *mut TUID, obj: *mut *mut c_void) -> tresult {
        unsafe {
            let class: Vec<u8> = (*cid).iter().map(|&b| b as u8).collect();
            let ptr = if class == IMessage::IID {
                ComWrapper::new(Message::default()).to_com_ptr::<IMessage>().map(|p| p.into_raw().cast::<c_void>())
            } else if class == IAttributeList::IID {
                ComWrapper::new(Attributes::default()).to_com_ptr::<IAttributeList>().map(|p| p.into_raw().cast::<c_void>())
            } else {
                None
            };
            match ptr {
                Some(p) => {
                    *obj = p;
                    kResultOk
                }
                None => kNoInterface,
            }
        }
    }
}

enum Attribute {
    Int(i64),
    Float(f64),
    Text(Vec<u16>),
    Binary(Vec<u8>),
}

#[derive(Default)]
struct Attributes {
    map: RefCell<HashMap<CString, Attribute>>,
}

impl Attributes {
    unsafe fn put(&self, id: *const c_char, value: Attribute) -> tresult {
        if id.is_null() {
            return kInvalidArgument;
        }
        let mut map = self.map.borrow_mut();
        // Ein gleichnamiger Eintrag wird ersetzt; vorher ausgegebene Zeiger werden damit ungültig (so erlaubt).
        map.insert(unsafe { CStr::from_ptr(id) }.into(), value);
        kResultOk
    }

    unsafe fn with<R>(&self, id: *const c_char, f: impl FnOnce(&Attribute) -> Option<R>) -> Option<R> {
        if id.is_null() {
            return None;
        }
        self.map.borrow().get(unsafe { CStr::from_ptr(id) }).and_then(f)
    }
}

impl Class for Attributes {
    type Interfaces = (IAttributeList,);
}

impl IAttributeListTrait for Attributes {
    unsafe fn setInt(&self, id: IAttributeList_::AttrID, value: i64) -> tresult {
        unsafe { self.put(id, Attribute::Int(value)) }
    }

    unsafe fn getInt(&self, id: IAttributeList_::AttrID, value: *mut i64) -> tresult {
        unsafe {
            match self.with(id, |a| if let Attribute::Int(v) = a { Some(*v) } else { None }) {
                Some(v) => {
                    *value = v;
                    kResultOk
                }
                None => kResultFalse,
            }
        }
    }

    unsafe fn setFloat(&self, id: IAttributeList_::AttrID, value: f64) -> tresult {
        unsafe { self.put(id, Attribute::Float(value)) }
    }

    unsafe fn getFloat(&self, id: IAttributeList_::AttrID, value: *mut f64) -> tresult {
        unsafe {
            match self.with(id, |a| if let Attribute::Float(v) = a { Some(*v) } else { None }) {
                Some(v) => {
                    *value = v;
                    kResultOk
                }
                None => kResultFalse,
            }
        }
    }

    unsafe fn setString(&self, id: IAttributeList_::AttrID, string: *const TChar) -> tresult {
        unsafe {
            if string.is_null() {
                return kInvalidArgument;
            }
            let mut n = 0;
            while n < 1 << 20 && *string.add(n) != 0 {
                n += 1;
            }
            self.put(id, Attribute::Text(std::slice::from_raw_parts(string, n).to_vec()))
        }
    }

    unsafe fn getString(&self, id: IAttributeList_::AttrID, string: *mut TChar, size: u32) -> tresult {
        unsafe {
            let max = size as usize / 2;
            let done = self.with(id, |a| {
                let Attribute::Text(t) = a else { return None };
                if max == 0 {
                    return None;
                }
                let n = t.len().min(max - 1);
                std::ptr::copy_nonoverlapping(t.as_ptr(), string, n);
                *string.add(n) = 0;
                Some(())
            });
            if done.is_some() { kResultOk } else { kResultFalse }
        }
    }

    unsafe fn setBinary(&self, id: IAttributeList_::AttrID, data: *const c_void, size: u32) -> tresult {
        unsafe {
            if data.is_null() || size as usize > MAX_STATE {
                return kInvalidArgument;
            }
            self.put(id, Attribute::Binary(std::slice::from_raw_parts(data.cast::<u8>(), size as usize).to_vec()))
        }
    }

    unsafe fn getBinary(&self, id: IAttributeList_::AttrID, data: *mut *const c_void, size: *mut u32) -> tresult {
        unsafe {
            match self.with(id, |a| if let Attribute::Binary(v) = a { Some((v.as_ptr(), v.len())) } else { None }) {
                Some((p, n)) => {
                    *data = p.cast();
                    *size = n as u32;
                    kResultOk
                }
                None => kResultFalse,
            }
        }
    }
}

#[derive(Default)]
struct Message {
    id: RefCell<CString>,
    attributes: RefCell<Option<ComWrapper<Attributes>>>,
}

impl Class for Message {
    type Interfaces = (IMessage,);
}

impl IMessageTrait for Message {
    unsafe fn getMessageID(&self) -> FIDString {
        self.id.borrow().as_ptr()
    }

    unsafe fn setMessageID(&self, id: FIDString) {
        if !id.is_null() {
            *self.id.borrow_mut() = unsafe { CStr::from_ptr(id) }.into();
        }
    }

    unsafe fn getAttributes(&self) -> *mut IAttributeList {
        let mut slot = self.attributes.borrow_mut();
        let list = slot.get_or_insert_with(|| ComWrapper::new(Attributes::default()));
        // Die Referenz bleibt bei der Nachricht.
        list.as_com_ref::<IAttributeList>().map_or(std::ptr::null_mut(), |r| r.as_ptr())
    }
}

struct Stream {
    data: RefCell<Vec<u8>>,
    pos: Cell<usize>,
}

impl Stream {
    fn new(data: Vec<u8>) -> ComWrapper<Stream> {
        ComWrapper::new(Stream { data: RefCell::new(data), pos: Cell::new(0) })
    }
}

impl Class for Stream {
    type Interfaces = (IBStream,);
}

impl IBStreamTrait for Stream {
    unsafe fn read(&self, buffer: *mut c_void, bytes: i32, done: *mut i32) -> tresult {
        let data = self.data.borrow();
        let pos = self.pos.get().min(data.len());
        let n = (bytes.max(0) as usize).min(data.len() - pos);
        unsafe {
            std::ptr::copy_nonoverlapping(data[pos..].as_ptr(), buffer.cast::<u8>(), n);
            if !done.is_null() {
                *done = n as i32;
            }
        }
        self.pos.set(pos + n);
        kResultOk
    }

    unsafe fn write(&self, buffer: *mut c_void, bytes: i32, done: *mut i32) -> tresult {
        let mut data = self.data.borrow_mut();
        let n = bytes.max(0) as usize;
        let pos = self.pos.get();
        if pos.saturating_add(n) > MAX_STATE {
            return kOutOfMemory;
        }
        if data.len() < pos + n {
            data.resize(pos + n, 0);
        }
        unsafe {
            std::ptr::copy_nonoverlapping(buffer.cast::<u8>(), data[pos..].as_mut_ptr(), n);
            if !done.is_null() {
                *done = n as i32;
            }
        }
        self.pos.set(pos + n);
        kResultOk
    }

    unsafe fn seek(&self, pos: i64, mode: i32, result: *mut i64) -> tresult {
        let base = match mode {
            0 => 0,
            1 => self.pos.get() as i64,
            2 => self.data.borrow().len() as i64,
            _ => return kInvalidArgument,
        };
        let new = base.saturating_add(pos).clamp(0, MAX_STATE as i64);
        self.pos.set(new as usize);
        if !result.is_null() {
            unsafe { *result = new };
        }
        kResultOk
    }

    unsafe fn tell(&self, pos: *mut i64) -> tresult {
        unsafe { *pos = self.pos.get() as i64 };
        kResultOk
    }
}

struct Handler {
    flags: Arc<Flags>,
}

impl Class for Handler {
    type Interfaces = (IComponentHandler,);
}

impl IComponentHandlerTrait for Handler {
    unsafe fn beginEdit(&self, _: ParamID) -> tresult {
        kResultOk
    }

    unsafe fn performEdit(&self, _: ParamID, _: ParamValue) -> tresult {
        self.flags.dirty.store(true, Ordering::Release);
        kResultOk
    }

    unsafe fn endEdit(&self, _: ParamID) -> tresult {
        kResultOk
    }

    unsafe fn restartComponent(&self, flags: i32) -> tresult {
        // kReloadComponent = 1, kLatencyChanged = 8, kParamValuesChanged = 4.
        if flags & (1 | 8) != 0 {
            self.flags.restart.store(true, Ordering::Release);
        }
        if flags & 4 != 0 {
            self.flags.dirty.store(true, Ordering::Release);
        }
        kResultOk
    }
}

/// Ein Parameterwert für den Prozessor (ein Punkt am Blockanfang).
#[derive(Default)]
struct Queue {
    id: Cell<u32>,
    value: Cell<f64>,
}

impl Class for Queue {
    type Interfaces = (IParamValueQueue,);
}

impl IParamValueQueueTrait for Queue {
    unsafe fn getParameterId(&self) -> ParamID {
        self.id.get()
    }

    unsafe fn getPointCount(&self) -> i32 {
        1
    }

    unsafe fn getPoint(&self, index: i32, offset: *mut i32, value: *mut ParamValue) -> tresult {
        if index != 0 {
            return kResultFalse;
        }
        unsafe {
            *offset = 0;
            *value = self.value.get();
        }
        kResultOk
    }

    unsafe fn addPoint(&self, _: i32, value: ParamValue, index: *mut i32) -> tresult {
        self.value.set(value);
        if !index.is_null() {
            unsafe { *index = 0 };
        }
        kResultOk
    }
}

#[derive(Default)]
struct Changes {
    queues: RefCell<Vec<ComWrapper<Queue>>>,
    count: Cell<usize>,
}

impl Changes {
    fn set(&self, events: &[ParamEvent]) {
        let mut queues = self.queues.borrow_mut();
        let n = events.len().min(MAX_PARAMS);
        while queues.len() < n {
            queues.push(ComWrapper::new(Queue::default()));
        }
        for (q, e) in queues.iter().zip(events) {
            q.id.set(e.id);
            q.value.set(e.value.clamp(0.0, 1.0));
        }
        self.count.set(n);
    }
}

impl Class for Changes {
    type Interfaces = (IParameterChanges,);
}

impl IParameterChangesTrait for Changes {
    unsafe fn getParameterCount(&self) -> i32 {
        self.count.get() as i32
    }

    unsafe fn getParameterData(&self, index: i32) -> *mut IParamValueQueue {
        let queues = self.queues.borrow();
        if index < 0 || index as usize >= self.count.get() {
            return std::ptr::null_mut();
        }
        queues[index as usize].as_com_ref::<IParamValueQueue>().map_or(std::ptr::null_mut(), |r| r.as_ptr())
    }

    unsafe fn addParameterData(&self, _: *const ParamID, _: *mut i32) -> *mut IParamValueQueue {
        std::ptr::null_mut()
    }
}

/// Ziel für Ausgangsparameter (Anzeigewerte). Sie werden nicht ausgewertet, manche Plugins verlangen aber ein Ziel.
struct Sink {
    queue: ComWrapper<Queue>,
}

impl Class for Sink {
    type Interfaces = (IParameterChanges,);
}

impl IParameterChangesTrait for Sink {
    unsafe fn getParameterCount(&self) -> i32 {
        0
    }

    unsafe fn getParameterData(&self, _: i32) -> *mut IParamValueQueue {
        std::ptr::null_mut()
    }

    unsafe fn addParameterData(&self, id: *const ParamID, index: *mut i32) -> *mut IParamValueQueue {
        unsafe {
            if !id.is_null() {
                self.queue.id.set(*id);
            }
            if !index.is_null() {
                *index = 0;
            }
        }
        self.queue.as_com_ref::<IParamValueQueue>().map_or(std::ptr::null_mut(), |r| r.as_ptr())
    }
}

// ---- Bibliothek ----------------------------------------------------------------------------------------------------------

type ModuleEntry = unsafe extern "C" fn(*mut c_void) -> bool;
type ModuleExit = unsafe extern "C" fn() -> bool;
type GetFactory = unsafe extern "C" fn() -> *mut IPluginFactory;

struct Lib {
    factory: Option<ComPtr<IPluginFactory>>,
    handle: *mut c_void,
}

impl Drop for Lib {
    fn drop(&mut self) {
        self.factory = None;
        unsafe {
            let exit = libc::dlsym(self.handle, c"ModuleExit".as_ptr());
            if !exit.is_null() {
                std::mem::transmute::<*mut c_void, ModuleExit>(exit)();
            }
            libc::dlclose(self.handle);
        }
    }
}

impl Lib {
    fn factory(&self) -> &ComPtr<IPluginFactory> {
        self.factory.as_ref().expect("Fabrik lebt bis zum Abbau")
    }

    unsafe fn instance<I: Interface>(&self, class: &TUID) -> Option<ComPtr<I>> {
        let mut obj = std::ptr::null_mut();
        unsafe {
            let result = self.factory().createInstance(class.as_ptr(), I::IID.as_ptr().cast(), &mut obj);
            if result != kResultOk {
                return None;
            }
            ComPtr::from_raw(obj.cast::<I>())
        }
    }
}

pub struct Bundle {
    lib: Arc<Lib>,
}

unsafe impl Send for Bundle {}

impl Bundle {
    pub fn open(path: &str) -> Result<Self, String> {
        let dir = std::path::Path::new(path);
        let stem = dir.file_stem().and_then(|s| s.to_str()).ok_or("Pfad ungültig")?;
        let so = dir.join("Contents").join(format!("{}-linux", std::env::consts::ARCH)).join(format!("{stem}.so"));
        let cpath = CString::new(so.to_string_lossy().into_owned()).map_err(|_| "Pfad ungültig".to_string())?;
        unsafe {
            let handle = libc::dlopen(cpath.as_ptr(), libc::RTLD_NOW | libc::RTLD_LOCAL);
            if handle.is_null() {
                let e = libc::dlerror();
                return Err(if e.is_null() { "nicht ladbar".into() } else { CStr::from_ptr(e).to_string_lossy().into_owned() });
            }
            let entry = libc::dlsym(handle, c"ModuleEntry".as_ptr());
            let get = libc::dlsym(handle, c"GetPluginFactory".as_ptr());
            if entry.is_null() || get.is_null() || !std::mem::transmute::<*mut c_void, ModuleEntry>(entry)(handle) {
                libc::dlclose(handle);
                return Err("kein VST3-Plugin (ModuleEntry/GetPluginFactory)".into());
            }
            let factory = ComPtr::from_raw(std::mem::transmute::<*mut c_void, GetFactory>(get)());
            let lib = Lib { factory, handle };
            if lib.factory.is_none() {
                return Err("keine Plugin-Fabrik".into());
            }
            Ok(Self { lib: Arc::new(lib) })
        }
    }

    fn classes(&self) -> Vec<(TUID, Found)> {
        let factory = self.lib.factory();
        let mut out = Vec::new();
        unsafe {
            let mut info: PFactoryInfo = std::mem::zeroed();
            let vendor = if factory.getFactoryInfo(&mut info) == kResultOk { narrow8(&info.vendor) } else { String::new() };
            let second = factory.cast::<IPluginFactory2>();
            for i in 0..factory.countClasses().min(1024) {
                let mut c: PClassInfo = std::mem::zeroed();
                if factory.getClassInfo(i, &mut c) != kResultOk || narrow8(&c.category) != "Audio Module Class" {
                    continue;
                }
                let mut found = Found { id: hex(&c.cid), name: narrow8(&c.name), vendor: vendor.clone(), ..Default::default() };
                let mut c2: PClassInfo2 = std::mem::zeroed();
                if second.as_ref().is_some_and(|f| f.getClassInfo2(i, &mut c2) == kResultOk) {
                    found.version = narrow8(&c2.version);
                    found.description = narrow8(&c2.subCategories);
                    if !narrow8(&c2.vendor).is_empty() {
                        found.vendor = narrow8(&c2.vendor);
                    }
                }
                out.push((c.cid, found));
            }
        }
        out
    }
}

impl Module for Bundle {
    fn list(&self) -> Vec<Found> {
        self.classes().into_iter().map(|c| c.1).collect()
    }

    fn create(&self, id: &str, channels: usize, flags: Arc<Flags>) -> Result<(Box<dyn Plugin>, Found), String> {
        let cid = parse_hex(id).ok_or("ID ungültig")?;
        let found = self.classes().into_iter().find(|c| c.0 == cid).ok_or_else(|| format!("Plugin {id} gibt es in der Datei nicht"))?.1;
        let instance = Instance::new(self.lib.clone(), &cid, channels, flags)?;
        Ok((Box::new(instance), found))
    }
}

fn arrangement(channels: usize) -> SpeakerArrangement {
    match channels {
        1 => SpeakerArr::kMono,
        2 => SpeakerArr::kStereo,
        6 => SpeakerArr::k51,
        8 => SpeakerArr::k71Music,
        10 => SpeakerArr::k51_4,
        12 => SpeakerArr::k71_4,
        n => (1u64 << n) - 1,
    }
}

/// Puffer aller Ton-Busse einer Richtung.
struct Buses {
    data: Vec<Vec<Vec<f32>>>,
    _pointers: Vec<Vec<*mut f32>>,
    buffers: Vec<AudioBusBuffers>,
}

impl Buses {
    fn new(counts: &[usize]) -> Self {
        let mut data: Vec<Vec<Vec<f32>>> = counts.iter().map(|&n| vec![vec![0.0; BLOCK]; n]).collect();
        let mut pointers: Vec<Vec<*mut f32>> = data.iter_mut().map(|p| p.iter_mut().map(|c| c.as_mut_ptr()).collect()).collect();
        let buffers = pointers
            .iter_mut()
            .map(|p| AudioBusBuffers { numChannels: p.len() as i32, silenceFlags: 0, __field0: AudioBusBuffers__type0 { channelBuffers32: p.as_mut_ptr() } })
            .collect();
        Self { data, _pointers: pointers, buffers }
    }
}

pub struct Instance {
    component: ComPtr<IComponent>,
    processor: ComPtr<IAudioProcessor>,
    controller: Option<ComPtr<IEditController>>,
    /// Eigenes Steuerobjekt (nicht dasselbe wie die Komponente).
    separate: bool,
    connections: Option<(ComPtr<IConnectionPoint>, ComPtr<IConnectionPoint>)>,
    _handler: ComWrapper<Handler>,
    _host: ComWrapper<HostApp>,
    inputs: Buses,
    outputs: Buses,
    changes: ComWrapper<Changes>,
    sink: ComWrapper<Sink>,
    queued: Vec<ParamEvent>,
    /// Programmliste: Parameter-ID und Namen.
    program: Option<(u32, Vec<String>)>,
    params: Vec<(ParamInfo, String)>,
    /// Klassen-ID der Komponente (steht auch in Presetdateien).
    class: String,
    channels: usize,
    latency: u32,
    active: bool,
    processing: bool,
    steady: i64,
    // Zuletzt freigegeben: die Bibliothek muss alle Objekte überleben.
    _lib: Arc<Lib>,
}

unsafe impl Send for Instance {}

impl Instance {
    fn new(lib: Arc<Lib>, cid: &TUID, channels: usize, flags: Arc<Flags>) -> Result<Self, String> {
        let host = ComWrapper::new(HostApp);
        let handler = ComWrapper::new(Handler { flags });
        let context = host.as_com_ref::<IHostApplication>().ok_or("Host-Objekt")?.as_ptr().cast::<FUnknown>();
        unsafe {
            let component: ComPtr<IComponent> = lib.instance(cid).ok_or("Plugin lässt sich nicht erzeugen")?;
            if component.initialize(context) != kResultOk {
                return Err("Plugin-Start (initialize) abgelehnt".into());
            }
            let processor = component.cast::<IAudioProcessor>().ok_or("Plugin ohne Tonverarbeitung")?;
            let mut separate = false;
            let mut controller = component.cast::<IEditController>();
            if controller.is_none() {
                let mut class: TUID = [0; 16];
                if component.getControllerClassId(&mut class) == kResultOk {
                    controller = lib.instance::<IEditController>(&class).filter(|c| c.initialize(context) == kResultOk);
                    separate = controller.is_some();
                }
            }
            let mut connections = None;
            if let Some(c) = &controller {
                if let Some(h) = handler.as_com_ref::<IComponentHandler>() {
                    c.setComponentHandler(h.as_ptr());
                }
                if separate
                    && let (Some(a), Some(b)) = (component.cast::<IConnectionPoint>(), c.cast::<IConnectionPoint>())
                {
                    a.connect(b.as_ptr());
                    b.connect(a.as_ptr());
                    connections = Some((a, b));
                }
            }
            if processor.canProcessSampleSize(SymbolicSampleSizes_::kSample32 as i32) != kResultOk {
                return Err("Plugin rechnet nicht in 32 Bit Gleitkomma".into());
            }
            let (audio, input, output) = (MediaTypes_::kAudio as i32, BusDirections_::kInput as i32, BusDirections_::kOutput as i32);
            let count = |dir| component.getBusCount(audio, dir).clamp(0, 16);
            if count(input) == 0 || count(output) == 0 {
                return Err("Plugin ohne Ton-Anschlüsse".into());
            }
            // Gewünschte Anordnung für den Hauptbus versuchen; lehnt das Plugin ab, bleibt seine eigene.
            let arrangements = |dir| {
                (0..count(dir))
                    .map(|i| {
                        let mut a: SpeakerArrangement = 0;
                        processor.getBusArrangement(dir, i, &mut a);
                        a
                    })
                    .collect::<Vec<_>>()
            };
            let (mut ins, mut outs) = (arrangements(input), arrangements(output));
            (ins[0], outs[0]) = (arrangement(channels), arrangement(channels));
            processor.setBusArrangements(ins.as_mut_ptr(), ins.len() as i32, outs.as_mut_ptr(), outs.len() as i32);
            let widths = |dir| {
                (0..count(dir))
                    .map(|i| {
                        let mut info: BusInfo = std::mem::zeroed();
                        if component.getBusInfo(audio, dir, i, &mut info) == kResultOk { info.channelCount.clamp(0, 32) as usize } else { 0 }
                    })
                    .collect::<Vec<_>>()
            };
            let (ins, outs) = (widths(input), widths(output));
            if ins[0] == 0 || ins[0] != outs[0] {
                return Err(format!("{} Eingangs-, aber {} Ausgangskanäle", ins[0], outs[0]));
            }
            for (dir, n) in [(input, ins.len()), (output, outs.len())] {
                for i in 0..n {
                    component.activateBus(audio, dir, i as i32, u8::from(i == 0));
                }
            }
            let mut params = Vec::new();
            let mut program = None;
            if let Some(c) = &controller {
                for i in 0..c.getParameterCount().clamp(0, MAX_PARAMS as i32) {
                    let mut p: ParameterInfo = std::mem::zeroed();
                    if c.getParameterInfo(i, &mut p) != kResultOk {
                        continue;
                    }
                    let is = |flag: i32| p.flags & flag != 0;
                    if is(ParameterInfo_::ParameterFlags_::kIsProgramChange) {
                        // Werkspresets als Programmliste: je Stufe ein Name.
                        let steps = p.stepCount.clamp(0, MAX_PRESETS as i32 - 1);
                        if program.is_none() && steps > 0 && steps == p.stepCount {
                            let names = (0..=steps)
                                .map(|n| {
                                    let mut text: String128 = [0; 128];
                                    let v = f64::from(n) / f64::from(steps);
                                    if c.getParamStringByValue(p.id, v, &mut text) == kResultOk && text[0] != 0 { narrow(&text) } else { format!("{}", n + 1) }
                                })
                                .collect();
                            program = Some((p.id, names));
                        }
                        continue;
                    }
                    if is(ParameterInfo_::ParameterFlags_::kIsHidden) {
                        continue;
                    }
                    let readonly = is(ParameterInfo_::ParameterFlags_::kIsReadOnly);
                    // Werte sind normiert (0…1); Stufen sind `1 / stepCount` breit.
                    let info = ParamInfo { id: p.id, name: narrow(&p.title), group: String::new(), min: 0.0, max: 1.0, default: p.defaultNormalizedValue, stepped: p.stepCount == 1, readonly };
                    params.push((info, narrow(&p.units)));
                }
            }
            Ok(Self {
                class: hex(cid),
                inputs: Buses::new(&ins),
                outputs: Buses::new(&outs),
                channels: ins[0],
                component,
                processor,
                controller,
                separate,
                connections,
                _handler: handler,
                _host: host,
                changes: ComWrapper::new(Changes::default()),
                sink: ComWrapper::new(Sink { queue: ComWrapper::new(Queue::default()) }),
                queued: Vec::new(),
                program,
                params,
                latency: 0,
                active: false,
                processing: false,
                steady: 0,
                _lib: lib,
            })
        }
    }

    /// Ein Aufruf von `process`; `samples == 0` übergibt nur Parameter.
    /// Werte aller beschreibbaren Parameter, wie der Bedienteil sie kennt.
    fn controller_values(&self) -> Vec<ParamEvent> {
        let Some(c) = &self.controller else { return Vec::new() };
        self.params.iter().filter(|p| !p.0.readonly).map(|p| ParamEvent { id: p.0.id, value: unsafe { c.getParamNormalized(p.0.id) } }).collect()
    }

    fn run(&mut self, samples: i32) -> bool {
        self.changes.set(&self.queued);
        self.queued.clear();
        unsafe {
            let mut context: ProcessContext = std::mem::zeroed();
            context.sampleRate = f64::from(RATE);
            context.projectTimeSamples = self.steady;
            let mut data: ProcessData = std::mem::zeroed();
            data.processMode = ProcessModes_::kRealtime as i32;
            data.symbolicSampleSize = SymbolicSampleSizes_::kSample32 as i32;
            data.numSamples = samples;
            if samples > 0 {
                data.numInputs = self.inputs.buffers.len() as i32;
                data.numOutputs = self.outputs.buffers.len() as i32;
                data.inputs = self.inputs.buffers.as_mut_ptr();
                data.outputs = self.outputs.buffers.as_mut_ptr();
            }
            data.inputParameterChanges = self.changes.as_com_ref::<IParameterChanges>().map_or(std::ptr::null_mut(), |r| r.as_ptr());
            data.outputParameterChanges = self.sink.as_com_ref::<IParameterChanges>().map_or(std::ptr::null_mut(), |r| r.as_ptr());
            data.processContext = &mut context;
            self.steady += i64::from(samples);
            self.processor.process(&mut data) == kResultOk
        }
    }

    fn states(&self, comp: &[u8], ctrl: &[u8]) -> Result<(), String> {
        unsafe {
            let stream = Stream::new(comp.to_vec());
            let ptr = stream.as_com_ref::<IBStream>().ok_or("Zustand")?.as_ptr();
            if self.component.setState(ptr) != kResultOk {
                return Err("Zustand vom Plugin abgelehnt".into());
            }
            if let Some(c) = &self.controller {
                stream.pos.set(0);
                c.setComponentState(ptr);
                if !ctrl.is_empty() {
                    let own = Stream::new(ctrl.to_vec());
                    if let Some(r) = own.as_com_ref::<IBStream>() {
                        c.setState(r.as_ptr());
                    }
                }
            }
        }
        Ok(())
    }
}

/// Teile eines gesicherten Zustands: `OVS1`, Länge des Komponentenzustands, Komponente, Steuerung.
fn split_blob(data: &[u8]) -> Option<(&[u8], &[u8])> {
    let rest = data.strip_prefix(BLOB_MAGIC)?;
    let n = u32::from_le_bytes(rest.get(..4)?.try_into().ok()?) as usize;
    let rest = &rest[4..];
    (n <= rest.len()).then(|| rest.split_at(n))
}

/// Liest `.vstpreset` (Kopf `VST3`, Klassen-ID, Liste der Abschnitte): Komponenten- und Steuerungszustand.
fn split_preset<'a>(data: &'a [u8], class: &str) -> Result<(&'a [u8], &'a [u8]), String> {
    let bad = || "keine gültige .vstpreset-Datei".to_string();
    let int = |at: usize, n: usize| -> Option<u64> { data.get(at..at.checked_add(n)?).map(|b| b.iter().rev().fold(0u64, |a, &x| a << 8 | u64::from(x))) };
    if data.get(..4) != Some(b"VST3") {
        return Err(bad());
    }
    let id = data.get(8..40).ok_or_else(bad)?;
    if !id.eq_ignore_ascii_case(class.as_bytes()) {
        return Err("Preset gehört zu einem anderen Plugin".into());
    }
    let list = usize::try_from(int(40, 8).ok_or_else(bad)?).map_err(|_| bad())?;
    if data.get(list..list.saturating_add(4)) != Some(b"List") {
        return Err(bad());
    }
    let (mut comp, mut ctrl): (&[u8], &[u8]) = (&[], &[]);
    for i in 0..int(list + 4, 4).ok_or_else(bad)?.min(64) as usize {
        let at = list + 8 + i * 20;
        let name = data.get(at..at + 4).ok_or_else(bad)?;
        let offset = usize::try_from(int(at + 4, 8).ok_or_else(bad)?).map_err(|_| bad())?;
        let size = usize::try_from(int(at + 12, 8).ok_or_else(bad)?).map_err(|_| bad())?;
        let chunk = data.get(offset..offset.checked_add(size).ok_or_else(bad)?).ok_or_else(bad)?;
        match name {
            b"Comp" => comp = chunk,
            b"Cont" => ctrl = chunk,
            _ => {}
        }
    }
    if comp.is_empty() {
        return Err(bad());
    }
    Ok((comp, ctrl))
}

impl Plugin for Instance {
    fn channels(&self) -> usize {
        self.channels
    }

    fn latency(&self) -> u32 {
        self.latency
    }

    fn activate(&mut self) -> Result<(), String> {
        unsafe {
            let mut setup = ProcessSetup {
                processMode: ProcessModes_::kRealtime as i32,
                symbolicSampleSize: SymbolicSampleSizes_::kSample32 as i32,
                maxSamplesPerBlock: BLOCK as i32,
                sampleRate: f64::from(RATE),
            };
            if self.processor.setupProcessing(&mut setup) != kResultOk || self.component.setActive(1) != kResultOk {
                return Err("Aktivierung abgelehnt".into());
            }
            self.active = true;
            self.latency = self.processor.getLatencySamples();
        }
        Ok(())
    }

    fn start(&mut self) {
        unsafe { self.processor.setProcessing(1) };
        self.processing = true;
    }

    fn process(&mut self, block: &[Vec<f32>], map: &[usize], out: &mut [Vec<f32>], pending: &[ParamEvent], _dirty: &AtomicBool) {
        for e in pending {
            self.queued.retain(|q| q.id != e.id);
            self.queued.push(*e);
        }
        if let Some(main) = self.inputs.data.first_mut() {
            for (i, dst) in main.iter_mut().enumerate() {
                let source = map.get(i).or_else(|| map.first()).copied().unwrap_or(0);
                dst.copy_from_slice(&block[source]);
            }
        }
        if self.run(BLOCK as i32)
            && let Some(main) = self.outputs.data.first()
        {
            for (i, &target) in map.iter().enumerate() {
                if let Some(channel) = main.get(i) {
                    out[target].copy_from_slice(channel);
                }
            }
        }
    }

    fn param_infos(&self) -> Vec<ParamInfo> {
        self.params.iter().map(|p| p.0.clone()).collect()
    }

    fn value(&self, id: u32) -> Option<(f64, String)> {
        let c = self.controller.as_ref()?;
        unsafe {
            let v = c.getParamNormalized(id);
            if !v.is_finite() {
                return None;
            }
            let mut text: String128 = [0; 128];
            let shown = if c.getParamStringByValue(id, v, &mut text) == kResultOk { narrow(&text) } else { format!("{v:.3}") };
            let unit = self.params.iter().find(|p| p.0.id == id).map_or("", |p| p.1.as_str());
            Some((v, if unit.is_empty() || shown.ends_with(unit) { shown } else { format!("{shown} {unit}") }))
        }
    }

    fn save(&mut self) -> Result<Option<Vec<u8>>, String> {
        unsafe {
            let read = |f: &dyn Fn(*mut IBStream) -> tresult| {
                let stream = Stream::new(Vec::new());
                let ptr = stream.as_com_ref::<IBStream>()?.as_ptr();
                (f(ptr) == kResultOk).then(|| stream.data.borrow().clone())
            };
            let comp = read(&|s| self.component.getState(s)).ok_or("Zustand nicht sicherbar")?;
            let ctrl = self.controller.as_ref().and_then(|c| read(&|s| c.getState(s))).unwrap_or_default();
            if comp.len() + ctrl.len() > MAX_STATE - 8 {
                return Err("Zustand zu groß".into());
            }
            let mut out = BLOB_MAGIC.to_vec();
            out.extend_from_slice(&(comp.len() as u32).to_le_bytes());
            out.extend(comp);
            out.extend(ctrl);
            Ok(Some(out))
        }
    }

    fn load(&mut self, data: &[u8]) -> Result<(), String> {
        let (comp, ctrl) = split_blob(data).ok_or("Zustand nicht lesbar")?;
        self.states(comp, ctrl)
    }

    fn flush(&mut self, pending: &[ParamEvent]) {
        if let Some(c) = &self.controller {
            for e in pending {
                unsafe { c.setParamNormalized(e.id, e.value.clamp(0.0, 1.0)) };
            }
        }
        for e in pending {
            self.queued.retain(|q| q.id != e.id);
            self.queued.push(*e);
        }
        // Ohne Samples übernehmen manche Plugins nichts: einen Block Stille rechnen, Ausgang verwerfen.
        if self.active && !self.queued.is_empty() {
            for channel in self.inputs.data.iter_mut().flatten() {
                channel.fill(0.0);
            }
            self.run(BLOCK as i32);
        }
    }

    fn notify(&mut self, event: ParamEvent) {
        if let Some(c) = &self.controller {
            unsafe { c.setParamNormalized(event.id, event.value.clamp(0.0, 1.0)) };
        }
    }

    fn presets(&self) -> Vec<String> {
        self.program.as_ref().map(|p| p.1.clone()).unwrap_or_default()
    }

    fn select_preset(&mut self, index: usize) -> Result<(), String> {
        let (id, count) = self.program.as_ref().map(|p| (p.0, p.1.len())).filter(|p| index < p.1).ok_or("Preset gibt es nicht")?;
        let value = index as f64 / (count - 1) as f64;
        let before = self.controller_values();
        if let Some(c) = &self.controller {
            unsafe { c.setParamNormalized(id, value) };
        }
        self.flush(&[ParamEvent { id, value }]);
        // Manche Plugins laden das Programm nur im Bedienteil: was sich dort geändert hat, an den Ton-Teil weitergeben.
        let changed: Vec<ParamEvent> = self
            .controller_values()
            .into_iter()
            .zip(before)
            .filter(|(now, old)| (now.value - old.value).abs() > 1e-9)
            .map(|(now, _)| now)
            .collect();
        self.flush(&changed);
        Ok(())
    }

    fn import(&mut self, _name: &str, data: &[u8]) -> Result<(), String> {
        let (comp, ctrl) = split_preset(data, &self.class)?;
        self.states(comp, ctrl)
    }
}

impl Drop for Instance {
    fn drop(&mut self) {
        unsafe {
            if self.processing {
                self.processor.setProcessing(0);
            }
            if self.active {
                self.component.setActive(0);
            }
            if let Some((a, b)) = self.connections.take() {
                a.disconnect(b.as_ptr());
                b.disconnect(a.as_ptr());
            }
            if let Some(c) = self.controller.take() {
                c.setComponentHandler(std::ptr::null_mut());
                if self.separate {
                    c.terminate();
                }
            }
            self.component.terminate();
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn preset(class: &str) -> Vec<u8> {
        let mut d = b"VST3".to_vec();
        d.extend(1i32.to_le_bytes());
        d.extend(class.as_bytes());
        d.extend(0i64.to_le_bytes());
        d.extend(b"compXXctl");
        let list = d.len() as i64;
        d[40..48].copy_from_slice(&list.to_le_bytes());
        d.extend(b"List");
        d.extend(2i32.to_le_bytes());
        for (name, at, n) in [(b"Comp", 48i64, 6i64), (b"Cont", 54, 3)] {
            d.extend(name);
            d.extend(at.to_le_bytes());
            d.extend(n.to_le_bytes());
        }
        d
    }

    #[test]
    fn preset_file_is_read_and_checked() {
        let id = "0123456789ABCDEF0123456789ABCDEF";
        let file = preset(id);
        assert_eq!(split_preset(&file, id).unwrap(), (&b"compXX"[..], &b"ctl"[..]));
        assert!(split_preset(&file, &"0".repeat(32)).is_err());
        for n in 0..file.len() {
            assert!(split_preset(&file[..n], id).is_err());
        }
        let mut evil = file.clone();
        evil[40..48].copy_from_slice(&u64::MAX.to_le_bytes());
        assert!(split_preset(&evil, id).is_err());
    }

    #[test]
    fn blob_round_trip_parts() {
        assert_eq!(split_blob(b"OVS1\x02\0\0\0abc").unwrap(), (&b"ab"[..], &b"c"[..]));
        assert!(split_blob(b"OVS1\xff\0\0\0abc").is_none());
    }
}
