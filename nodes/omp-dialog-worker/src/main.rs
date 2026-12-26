//! Rechenprozess von „Klare Sprache“ (Entwurf §6): führt das Sprachmodell aus, getrennt vom Tonweg, damit Absturz oder Hänger
//! dort nichts anrichten. Aufruf `omp-dialog-worker <Modelldatei>`.
//!
//! Protokoll (stdin → stdout), je Block: `u64` Folgenummer + 480 `f32` (alles little endian). Die Antwort trägt dieselbe
//! Nummer; ihr Inhalt liegt [`DELAY`] Samples hinter dem gesendeten Block. Nach dem Laden kommt einmal ein Block mit
//! Nummer `u64::MAX`.

use std::io::{Read, Write};

use df::tract::{DfParams, DfTract, ReduceMask, RuntimeParams};
use ndarray::Array2;
use sha2::{Digest, Sha256};

const HOP: usize = 480;
/// Feste Fassung des Modells (`deploy/dialog-clarity/fetch-model.sh`).
const SHA256: &str = "c94d91f70911001c946e0fabb4aa9adc37045f45a03b56008cb0c8244cb63616";
/// Verzögerung des Modells: Fenster − Schritt + 2 Schritte Vorausschau.
const DELAY: usize = 1440;

fn run() -> Result<(), String> {
    let path = std::env::args().nth(1).ok_or("Modelldatei fehlt (Aufruf: omp-dialog-worker <Datei>)")?;
    let bytes = std::fs::read(&path).map_err(|e| format!("{path}: {e}"))?;
    let sum: String = Sha256::digest(&bytes).iter().map(|b| format!("{b:02x}")).collect();
    if sum != SHA256 {
        return Err(format!("{path}: falsche Prüfsumme; neu laden mit sh deploy/dialog-clarity/fetch-model.sh"));
    }
    let params = DfParams::from_bytes(&bytes).map_err(|e| format!("Modell: {e}"))?;
    // Werte wie im Referenzprogramm `deep-filter`.
    let runtime = RuntimeParams::new(1, 0.0, 100.0, -15.0, 35.0, 35.0, ReduceMask::MEAN);
    let mut model = DfTract::new(params, &runtime).map_err(|e| format!("Modell: {e}"))?;
    let delay = model.fft_size - model.hop_size + model.lookahead * model.hop_size;
    if model.sr != 48_000 || model.hop_size != HOP || delay != DELAY {
        return Err(format!("Modell passt nicht: {} Hz, Schritt {}, Verzögerung {delay}", model.sr, model.hop_size));
    }

    let mut noisy = Array2::<f32>::zeros((1, HOP));
    let mut enhanced = Array2::<f32>::zeros((1, HOP));
    let mut input = std::io::stdin().lock();
    let mut output = std::io::stdout().lock();
    let mut reply = vec![0u8; 8 + HOP * 4];
    reply[..8].copy_from_slice(&u64::MAX.to_le_bytes());
    output.write_all(&reply).and_then(|_| output.flush()).map_err(|e| e.to_string())?;
    let mut request = vec![0u8; 8 + HOP * 4];
    loop {
        if input.read_exact(&mut request).is_err() {
            return Ok(()); // Node beendet
        }
        for (v, b) in noisy.iter_mut().zip(request[8..].chunks_exact(4)) {
            *v = f32::from_le_bytes([b[0], b[1], b[2], b[3]]);
        }
        model.process(noisy.view(), enhanced.view_mut()).map_err(|e| format!("Rechnen: {e}"))?;
        reply[..8].copy_from_slice(&request[..8]);
        for (b, v) in reply[8..].chunks_exact_mut(4).zip(enhanced.iter()) {
            b.copy_from_slice(&v.to_le_bytes());
        }
        output.write_all(&reply).and_then(|_| output.flush()).map_err(|e| e.to_string())?;
    }
}

fn main() {
    if let Err(e) = run() {
        eprintln!("omp-dialog-worker: {e}");
        std::process::exit(1);
    }
}
