//! Virtuelles Studio ohne Grafikkarte: Chroma-Key bzw. Personenerkennung, Bildebenen mit Parallaxe, alles auf einem CPU-Kern.
//! Aufbau und Messwerte: `docs/entwuerfe/ENTWURF-VIRTUELLES-STUDIO.md`.

pub mod engine;
pub mod image;
pub mod key;
pub mod motion;
pub mod person;
pub mod ptz_in;
pub mod render;
pub mod rows;
pub mod scene;
pub mod screen;
pub mod settings;
pub mod tflite;
pub mod track;
