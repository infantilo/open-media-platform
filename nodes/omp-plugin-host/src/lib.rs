//! Bausteine von `omp-plugin-host`, ohne Node-Anteil testbar: Verzögerungsweg ([`proc`]), Worker-Prozess samt
//! Abschottung ([`link`]), Suche und Freigabe ([`catalog`]), gespeicherter Zustand ([`settings`]).

pub mod catalog;
pub mod link;
pub mod proc;
pub mod settings;
