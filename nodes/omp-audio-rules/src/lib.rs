//! Dynamische Audio-Zuordnung und Regel-Engine (docs/entwuerfe/ENTWURF-AUDIO-REGELN.md).
//!
//! Ein Event beschreibt, welche Quellspuren in welche Zielgruppe gehen
//! ([`Mapping`]); fehlt etwas, greifen die [`Rule`]s (Ersatzspur, Up-/Downmix,
//! Verarbeitung, Stille). Ergebnis ist ein [`AudioPlan`] mit Matrizen je Gruppe.

#[cfg(feature = "client")]
pub mod client;
pub mod defaults;
#[cfg(feature = "dsp")]
pub mod loudness;
#[cfg(feature = "dsp")]
pub mod meter;
pub mod model;
pub mod processors;
pub mod resolve;
pub mod tagexpr;

pub use model::*;
pub use resolve::{resolve, select_schema, validate};
