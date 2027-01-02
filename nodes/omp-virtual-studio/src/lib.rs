//! Virtuelles Studio ohne Grafikkarte: Chroma-Key bzw. Personenerkennung, Bildebenen mit Parallaxe, auf der CPU, das Bild auf mehrere Kerne verteilt.
//! Aufbau und Messwerte: `docs/entwuerfe/ENTWURF-VIRTUELLES-STUDIO.md`.

pub mod bands;
pub mod engine;
pub mod image;
pub mod key;
pub mod mesh;
pub mod motion;
pub mod person;
pub mod ptz_in;
pub mod render;
pub mod rows;
pub mod scene;
pub mod screen;
pub mod set3d;
pub mod settings;
pub mod splat;
pub mod tflite;
pub mod track;
