//! `omp-gst`: eigene GStreamer-Pipeline als Medienfunktion (UMSETZUNG.md Kapitel 110, ARCHITECTURE.md §35).
//!
//! Stand 110.2: Vorlagenformat, Prüfung, Aufbau mit Bewachung ([`build`]) und der Node für die Art `source`. Eine Vorlage ist Konfiguration des Administrators,
//! eine Pipeline ist aber Codeausführung auf dem Host. Deshalb:
//!
//! * die Beschreibung wird von einem **eigenen, engen Parser** gelesen ([`launch`]) und nur in kanonischer Form weitergegeben,
//! * jedes Element muss auf der **Positivliste** stehen ([`allow`]); Datei- und Prozess-Elemente sind nie erlaubt,
//! * Parameterwerte werden **nie in den Pipeline-Text eingesetzt**, sondern als Element-Eigenschaft gesetzt ([`template`]).

pub mod allow;
pub mod build;
pub mod launch;
pub mod template;

pub use allow::Allowlist;
pub use template::{Kind, Template};
