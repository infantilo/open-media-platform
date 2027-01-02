//! `src/shm_guard.rs`: das Symbol muss aus dem Binary heraus sichtbar sein, sonst nimmt das nachgeladene wpe-Plugin die
//! Funktion der Bibliothek.
fn main() {
    println!("cargo:rustc-link-arg-bins=-Wl,--export-dynamic-symbol=wl_shm_buffer_get_data");
    println!("cargo:rerun-if-changed=build.rs");
}
