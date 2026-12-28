//! CLAP-Werkspresets über `clap.preset-discovery-factory`: die Anbieter nennen Fundorte, je Fundort liefern sie Name und
//! Ladeschlüssel. Dateifundorte außerhalb von `/usr` und den Plugin-Ordnern sieht der abgeschottete Prozess nicht.

use std::ffi::{CStr, CString, c_char, c_void};
use std::path::{Path, PathBuf};

use clap_sys::factory::preset_discovery::*;
use clap_sys::universal_plugin_id::clap_universal_plugin_id;
use clap_sys::version::CLAP_VERSION;

use crate::format::MAX_PRESETS;

/// Höchstzahl durchsuchter Dateien je Plugin.
const MAX_FILES: usize = 2000;

pub struct Preset {
    pub name: String,
    pub kind: u32,
    pub location: Option<CString>,
    pub load_key: Option<CString>,
}

#[derive(Default)]
struct Index {
    extensions: Vec<String>,
    locations: Vec<(u32, Option<CString>)>,
}

unsafe fn owned(p: *const c_char) -> Option<CString> {
    (!p.is_null()).then(|| unsafe { CStr::from_ptr(p) }.to_owned())
}

unsafe extern "C" fn declare_filetype(indexer: *const clap_preset_discovery_indexer, filetype: *const clap_preset_discovery_filetype) -> bool {
    unsafe {
        let index = &mut *(*indexer).indexer_data.cast::<Index>();
        if let Some(t) = filetype.as_ref()
            && index.extensions.len() < 64
        {
            index.extensions.push(owned(t.file_extension).map_or_else(String::new, |e| e.to_string_lossy().into_owned()));
        }
    }
    true
}

unsafe extern "C" fn declare_location(indexer: *const clap_preset_discovery_indexer, location: *const clap_preset_discovery_location) -> bool {
    unsafe {
        let index = &mut *(*indexer).indexer_data.cast::<Index>();
        if let Some(l) = location.as_ref()
            && index.locations.len() < 64
        {
            index.locations.push((l.kind, owned(l.location)));
        }
    }
    true
}

unsafe extern "C" fn declare_soundpack(_: *const clap_preset_discovery_indexer, _: *const clap_preset_discovery_soundpack) -> bool {
    true
}

unsafe extern "C" fn no_extension(_: *const clap_preset_discovery_indexer, _: *const c_char) -> *const c_void {
    std::ptr::null()
}

/// Sammelt die Presets eines Fundorts, die zum gesuchten Plugin gehören.
struct Receiver<'a> {
    plugin: &'a str,
    kind: u32,
    location: Option<CString>,
    current: Option<(Preset, bool)>,
    out: &'a mut Vec<Preset>,
}

impl Receiver<'_> {
    fn finish(&mut self) {
        if let Some((preset, true)) = self.current.take()
            && self.out.len() < MAX_PRESETS
        {
            self.out.push(preset);
        }
    }
}

unsafe fn receiver<'a>(r: *const clap_preset_discovery_metadata_receiver) -> &'a mut Receiver<'a> {
    unsafe { &mut *(*r).receiver_data.cast::<Receiver<'a>>() }
}

unsafe extern "C" fn begin_preset(r: *const clap_preset_discovery_metadata_receiver, name: *const c_char, load_key: *const c_char) -> bool {
    unsafe {
        let me = receiver(r);
        me.finish();
        let name = owned(name).map(|n| n.to_string_lossy().chars().take(200).collect::<String>()).unwrap_or_default();
        // Ohne Namen (ein Preset je Datei) gilt der Dateiname.
        let name = if name.is_empty() {
            me.location.as_ref().and_then(|l| Path::new(&*l.to_string_lossy()).file_stem().map(|s| s.to_string_lossy().into_owned())).unwrap_or_default()
        } else {
            name
        };
        me.current = Some((Preset { name, kind: me.kind, location: me.location.clone(), load_key: owned(load_key) }, false));
        me.out.len() < MAX_PRESETS
    }
}

unsafe extern "C" fn add_plugin_id(r: *const clap_preset_discovery_metadata_receiver, id: *const clap_universal_plugin_id) {
    unsafe {
        let me = receiver(r);
        let wanted = me.plugin;
        if let (Some((_, matches)), Some(id)) = (&mut me.current, id.as_ref())
            && owned(id.abi).is_some_and(|a| a.as_bytes() == b"clap")
            && owned(id.id).is_some_and(|i| i.to_bytes() == wanted.as_bytes())
        {
            *matches = true;
        }
    }
}

unsafe extern "C" fn on_error(_: *const clap_preset_discovery_metadata_receiver, _: i32, _: *const c_char) {}
unsafe extern "C" fn text(_: *const clap_preset_discovery_metadata_receiver, _: *const c_char) {}
unsafe extern "C" fn flags(_: *const clap_preset_discovery_metadata_receiver, _: u32) {}
unsafe extern "C" fn stamps(_: *const clap_preset_discovery_metadata_receiver, _: u64, _: u64) {}
unsafe extern "C" fn extra(_: *const clap_preset_discovery_metadata_receiver, _: *const c_char, _: *const c_char) {}

/// Dateien eines Fundorts mit passender Endung (höchstens vier Ebenen).
fn files(path: &Path, extensions: &[String], depth: u32, out: &mut Vec<PathBuf>) {
    if out.len() >= MAX_FILES {
        return;
    }
    if path.is_file() {
        let ext = path.extension().and_then(|e| e.to_str()).unwrap_or_default();
        if extensions.is_empty() || extensions.iter().any(|e| e.is_empty() || e == ext) {
            out.push(path.to_path_buf());
        }
    } else if depth < 4
        && let Ok(entries) = std::fs::read_dir(path)
    {
        for e in entries.flatten() {
            files(&e.path(), extensions, depth + 1, out);
        }
    }
}

/// Alle Werkspresets des Plugins `plugin`, nach Namen sortiert.
///
/// # Safety
/// `get_factory` stammt aus dem initialisierten `clap_entry` einer geladenen Bibliothek.
pub unsafe fn discover(get_factory: Option<unsafe extern "C" fn(*const c_char) -> *const c_void>, plugin: &str) -> Vec<Preset> {
    let mut out = Vec::new();
    let Some(get_factory) = get_factory else { return out };
    unsafe {
        let mut factory = get_factory(CLAP_PRESET_DISCOVERY_FACTORY_ID.as_ptr());
        if factory.is_null() {
            factory = get_factory(CLAP_PRESET_DISCOVERY_FACTORY_ID_COMPAT.as_ptr());
        }
        let Some(f) = factory.cast::<clap_preset_discovery_factory>().as_ref() else { return out };
        let (Some(count), Some(describe), Some(create)) = (f.count, f.get_descriptor, f.create) else { return out };
        for i in 0..count(f).min(16) {
            let Some(descriptor) = describe(f, i).as_ref() else { continue };
            let mut index = Index::default();
            let indexer = clap_preset_discovery_indexer {
                clap_version: CLAP_VERSION,
                name: c"OpenMediaPlatform".as_ptr(),
                vendor: c"OpenMediaPlatform".as_ptr(),
                url: c"".as_ptr(),
                version: c"1".as_ptr(),
                indexer_data: std::ptr::from_mut(&mut index).cast(),
                declare_filetype: Some(declare_filetype),
                declare_location: Some(declare_location),
                declare_soundpack: Some(declare_soundpack),
                get_extension: Some(no_extension),
            };
            let provider = create(f, &indexer, descriptor.id);
            let Some(p) = provider.as_ref() else { continue };
            if p.init.is_some_and(|init| init(provider))
                && let Some(metadata) = p.get_metadata
            {
                for (kind, location) in &index.locations {
                    let targets: Vec<Option<CString>> = match location {
                        Some(path) if *kind == CLAP_PRESET_DISCOVERY_LOCATION_FILE => {
                            let mut found = Vec::new();
                            files(Path::new(&*path.to_string_lossy()), &index.extensions, 0, &mut found);
                            found.iter().filter_map(|f| CString::new(f.as_os_str().as_encoded_bytes()).ok()).map(Some).collect()
                        }
                        _ => vec![None],
                    };
                    for target in targets {
                        let mut state = Receiver { plugin, kind: *kind, location: target.clone(), current: None, out: &mut out };
                        let receiver = clap_preset_discovery_metadata_receiver {
                            receiver_data: std::ptr::from_mut(&mut state).cast(),
                            on_error: Some(on_error),
                            begin_preset: Some(begin_preset),
                            add_plugin_id: Some(add_plugin_id),
                            set_soundpack_id: Some(text),
                            set_flags: Some(flags),
                            add_creator: Some(text),
                            set_description: Some(text),
                            set_timestamps: Some(stamps),
                            add_feature: Some(text),
                            add_extra_info: Some(extra),
                        };
                        metadata(provider, *kind, target.as_ref().map_or(std::ptr::null(), |t| t.as_ptr()), &receiver);
                        state.finish();
                    }
                }
            }
            if let Some(destroy) = p.destroy {
                destroy(provider);
            }
        }
    }
    out.sort_by(|a, b| a.name.cmp(&b.name));
    out
}
