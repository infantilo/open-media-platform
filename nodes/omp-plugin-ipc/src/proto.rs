//! Steuerprotokoll: eine Anfrage je Zeile, eine Antwort je Zeile.

use std::collections::BTreeMap;

use serde::{Deserialize, Serialize};

/// Ein Platz der Kette, wie der Worker ihn laden soll.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
pub struct SlotSpec {
    /// Leer: Platz bleibt durchgeschaltet (fehlendes oder nicht freigegebenes Plugin).
    pub path: String,
    pub id: String,
    #[serde(default)]
    pub bypass: bool,
    /// Zustand des Plugins, Base64.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub blob: Option<String>,
    /// Nach dem Zustand zu setzende Werte (Parameter-ID → Wert).
    #[serde(default)]
    pub params: BTreeMap<u32, f64>,
}

#[derive(Debug, Serialize, Deserialize)]
// Außen getaggt: innen getaggte Enums lesen Zahlenschlüssel (Parameter-IDs) nicht.
#[serde(rename_all = "camelCase")]
pub enum Request {
    Load { slots: Vec<SlotSpec> },
    Set { slot: usize, param: u32, value: f64 },
    Bypass { slot: usize, on: bool },
    /// Presetdatei (Base64) in einen Platz laden.
    Import { slot: usize, name: String, data: String },
    /// Werkspreset eines Platzes (Stelle in `SlotInfo::presets`).
    Preset { slot: usize, index: usize },
    /// Werte, geänderte Zustände und Wünsche der Plugins.
    Poll,
}

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
pub struct ParamInfo {
    pub id: u32,
    pub name: String,
    pub group: String,
    pub min: f64,
    pub max: f64,
    pub default: f64,
    pub stepped: bool,
    pub readonly: bool,
}

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
pub struct SlotInfo {
    pub loaded: bool,
    pub error: String,
    pub name: String,
    pub version: String,
    /// Samples.
    pub latency: u32,
    /// `direct`, `perChannel`, `pairs` oder `bypass`.
    pub mode: String,
    pub params: Vec<ParamInfo>,
    /// Namen der Werkspresets.
    #[serde(default)]
    pub presets: Vec<String>,
}

#[derive(Clone, Debug, Default, Serialize, Deserialize)]
pub struct SlotPoll {
    /// Parameter-ID → (Wert, Anzeigetext des Plugins).
    pub values: BTreeMap<u32, (f64, String)>,
    /// Seit der letzten Abfrage geändert (dann auch `blob`, falls das Plugin einen Zustand hat).
    #[serde(default)]
    pub changed: bool,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub blob: Option<String>,
}

#[derive(Debug, Default, Serialize, Deserialize)]
pub struct Response {
    pub error: String,
    #[serde(default)]
    pub slots: Vec<SlotInfo>,
    #[serde(default)]
    pub poll: Vec<SlotPoll>,
    /// Ein Plugin verlangt einen Neustart (z. B. geänderte Latenz).
    #[serde(default)]
    pub restart: bool,
}

/// Ergebnis von `omp-plugin-worker --scan <datei>`.
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
pub struct Found {
    pub id: String,
    pub name: String,
    pub vendor: String,
    pub version: String,
    pub description: String,
}
