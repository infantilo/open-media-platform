//! Aufräumen für Nodes, die je Beitrag eine neue Pipeline bauen (Sendekanal, Zuspieler): ohne das wächst der Prozess mit jedem
//! Ladevorgang (gemessen 2026-12-25: rund 50 MB, ein Thread und zwei Deskriptoren je Datei).

use std::time::Duration;

use gstreamer as gst;
use gstreamer::prelude::*;

/// Ruft `on_end` beim ersten Fehler (`Some(Text)`) oder am Dateiende (`None`) auf. Der Thread endet auch, wenn die Pipeline vorher
/// abgebaut wird: ein Bus im Zustand NULL liefert nichts mehr, ein Warten ohne Zeitgrenze bliebe für immer stehen.
pub fn watch_bus(pipeline: &gst::Pipeline, on_end: impl FnOnce(Option<String>) + Send + 'static) {
    let Some(bus) = pipeline.bus() else { return };
    let weak = pipeline.downgrade();
    std::thread::spawn(move || {
        while weak.upgrade().is_some() {
            let Some(msg) = bus.timed_pop_filtered(gst::ClockTime::from_mseconds(500), &[gst::MessageType::Error, gst::MessageType::Eos]) else {
                // Im Flush (Pipeline im Abbau) kehrt der Aufruf sofort zurück.
                std::thread::sleep(Duration::from_millis(50));
                continue;
            };
            return on_end(match msg.view() {
                gst::MessageView::Error(e) => Some(format!("{} ({:?})", e.error(), e.debug())),
                _ => None,
            });
        }
    });
}

/// Freien Speicher an das System zurückgeben. Bildpuffer entstehen in vielen Threads, und die C-Bibliothek behält sie nach dem Abbau
/// in deren Arenen.
pub fn release_memory() {
    #[cfg(all(target_os = "linux", target_env = "gnu"))]
    {
        unsafe extern "C" {
            fn malloc_trim(pad: usize) -> i32;
        }
        // SAFETY: gewöhnlicher glibc-Aufruf ohne Vorbedingungen, von jedem Thread aus erlaubt.
        unsafe { malloc_trim(0) };
    }
}
