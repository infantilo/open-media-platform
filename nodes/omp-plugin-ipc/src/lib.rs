//! Prozessgrenze zwischen `omp-plugin-host` (Node, ohne fremden Code) und `omp-plugin-worker` (lädt Plugins):
//! Tonblöcke über gemeinsamen Speicher (memfd) mit Futex-Weckruf, Steuerung als JSON-Zeilen über ein Socket-Paar.
//! Der Node traut dem Speicher nicht: Folgenummern werden geprüft, Samples als Bitmuster gelesen und bereinigt.

pub mod proto;
pub mod shm;

/// Abtastwerte je Block (10 ms bei 48 kHz), wie `omp_mediaio::rawproc::BLOCK`.
pub const BLOCK: usize = 480;
pub const MAX_CHANNELS: usize = 12;
pub const RATE: u32 = 48_000;
pub const MAX_CHAIN: usize = 8;
/// Feste Dateideskriptoren des Workers.
pub const SHM_FD: i32 = 3;
pub const CONTROL_FD: i32 = 4;
