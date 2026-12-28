//! omp-console-link (Kapitel 143): Anbindung externer Tonpulte und Audio-DSP-Cores mit JSON-Parameterbaum über WebSocket.
//! Nur Steuerung und Spiegel; der Ton läuft über die AES67-Gateways. Standard ist „nur lesen“, beim Start wird nie
//! geschrieben.

#![allow(dead_code)] // Aufbau in Schritten: Node und Treiber folgen (A3, A4).

mod protocol;
mod sim;
mod tree;

fn main() {}
