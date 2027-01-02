//! Schutz gegen einen Absturz in `wpesrc` (GStreamer 1.22, `gstwpethreadedview.cpp::handleExportedBuffer`): ohne
//! Grafikkarte reicht das Element den gemeinsamen Speicher (`wl_shm`) des Renderers unkopiert weiter, ohne dessen Pool
//! festzuhalten. Gibt WebKit den Puffer frei, bevor `wpesrc` ihn in `create()` kopiert hat, ist der Speicher weg
//! (Signal 11 in `gst_buffer_copy_deep`, nachgestellt 2027-01-02).
//!
//! Abhilfe: dieses Binary stellt `wl_shm_buffer_get_data` selbst bereit (`build.rs` exportiert das Symbol, damit es auch für
//! das nachgeladene Plugin gilt) und gibt statt des fremden Speichers eine eigene Kopie heraus, gezogen unmittelbar beim
//! Export. Kosten: eine Bildkopie je gerendertem Bild.
//!
//! Die Kopien liegen in einem Ring. `wpesrc` hält höchstens zwei exportierte Bilder (wartend und übernommen) und lässt
//! den Renderer erst nach dem Abholen weiterzeichnen, `SLOTS` lässt reichlich Abstand.

use std::ffi::{c_char, c_int, c_void};
use std::sync::{Mutex, OnceLock};

const SLOTS: usize = 8;

type GetData = unsafe extern "C" fn(*mut c_void) -> *mut c_void;
type GetInt = unsafe extern "C" fn(*mut c_void) -> i32;

unsafe extern "C" {
    fn dlopen(file: *const c_char, mode: c_int) -> *mut c_void;
    fn dlsym(handle: *mut c_void, name: *const c_char) -> *mut c_void;
}
const RTLD_NOW: c_int = 2;

struct Real {
    data: GetData,
    stride: GetInt,
    height: GetInt,
}

/// Die echten Funktionen aus der Bibliothek selbst (über das Handle, sonst fände sich wieder die eigene).
fn real() -> Option<&'static Real> {
    static REAL: OnceLock<Option<Real>> = OnceLock::new();
    REAL.get_or_init(|| {
        // SAFETY: feste, nullterminierte Namen; die Signaturen entsprechen `wayland-server-core.h`.
        unsafe {
            let lib = dlopen(c"libwayland-server.so.0".as_ptr(), RTLD_NOW);
            if lib.is_null() {
                return None;
            }
            let sym = |name: &std::ffi::CStr| Some(dlsym(lib, name.as_ptr())).filter(|p| !p.is_null());
            Some(Real {
                data: std::mem::transmute::<*mut c_void, GetData>(sym(c"wl_shm_buffer_get_data")?),
                stride: std::mem::transmute::<*mut c_void, GetInt>(sym(c"wl_shm_buffer_get_stride")?),
                height: std::mem::transmute::<*mut c_void, GetInt>(sym(c"wl_shm_buffer_get_height")?),
            })
        }
    })
    .as_ref()
}

#[derive(Default)]
struct Ring {
    slots: [Vec<u8>; SLOTS],
    next: usize,
}

impl Ring {
    /// Kopiert `data` in den nächsten Platz und gibt dessen Anfang heraus.
    fn keep(&mut self, data: &[u8]) -> *mut u8 {
        let slot = &mut self.slots[self.next];
        self.next = (self.next + 1) % SLOTS;
        slot.clear();
        slot.extend_from_slice(data);
        slot.as_mut_ptr()
    }
}

/// Ersetzt die gleichnamige Funktion von `libwayland-server` in diesem Prozess.
///
/// # Safety
/// `buffer` muss ein gültiger `wl_shm_buffer` sein (Vertrag der ersetzten Funktion).
#[unsafe(no_mangle)]
pub unsafe extern "C" fn wl_shm_buffer_get_data(buffer: *mut c_void) -> *mut c_void {
    static RING: Mutex<Option<Ring>> = Mutex::new(None);
    let Some(real) = real() else { return std::ptr::null_mut() };
    // SAFETY: `buffer` gilt laut Vertrag; Größe und Zeiger stammen von demselben Puffer.
    unsafe {
        let data = (real.data)(buffer);
        let len = usize::try_from((real.stride)(buffer)).unwrap_or(0) * usize::try_from((real.height)(buffer)).unwrap_or(0);
        if data.is_null() || len == 0 {
            return data;
        }
        let mut ring = RING.lock().unwrap_or_else(std::sync::PoisonError::into_inner);
        ring.get_or_insert_with(Ring::default).keep(std::slice::from_raw_parts(data.cast::<u8>(), len)).cast()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_kept_picture_survives_the_following_exports() {
        let mut ring = Ring::default();
        let first = ring.keep(&[7; 64]);
        for _ in 0..SLOTS - 1 {
            assert_ne!(ring.keep(&[1; 64]), first);
        }
        // SAFETY: der Platz wurde seither nicht neu beschrieben.
        assert_eq!(unsafe { std::slice::from_raw_parts(first, 64) }, &[7; 64]);
        assert_eq!(ring.keep(&[2; 64]), first, "danach reihum");
    }
}
