//! Messwerkzeug: welcher Prüfton liegt wann auf einem MXL-Audio-Flow (Kanal 1)? Alle 50 ms eine Zeile „TAI-ms pegel…“ mit dem Pegel (dBFS)
//! je Frequenz — zum Nachmessen von Übergängen und Unterbrechungen (Kapitel 127). Frequenzen als Vielfache von 20 Hz wählen.
//!   cargo run -p omp-mediaio --features mxl --example mxl_tones -- <domain> <audio_flow> <sekunden> <hz> [<hz> …]
use omp_mediaio::mxlsamples::ReadBlock;
use std::time::{Duration, Instant};

const BLOCK: usize = 2400;

fn main() {
    let a: Vec<String> = std::env::args().collect();
    let (domain, flow) = (&a[1], &a[2]);
    let secs: u64 = a[3].parse().expect("Sekunden");
    let freqs: Vec<f64> = a[4..].iter().map(|f| f.parse().expect("Hz")).collect();
    let api = mxl::load_api("libmxl.so").expect("libmxl");
    let inst = mxl::MxlInstance::new(api, domain, "").expect("instance");
    let rate = mxl_sys::Rational { numerator: 48_000, denominator: 1 };
    let reader = inst.create_flow_reader(flow).unwrap().to_samples_reader().unwrap();
    let mut idx = inst.get_current_index(&rate) / BLOCK as u64 * BLOCK as u64;
    let t0 = Instant::now();
    while t0.elapsed() < Duration::from_secs(secs) {
        match reader.read_block_now(idx, BLOCK) {
            Ok(d) => {
                let (x, y) = d.channel_data(0).unwrap();
                let s: Vec<f64> = x.chunks_exact(4).chain(y.chunks_exact(4)).map(|c| f32::from_le_bytes(c.try_into().unwrap()) as f64).collect();
                let levels: Vec<String> = freqs
                    .iter()
                    .map(|f| {
                        let (mut re, mut im) = (0.0, 0.0);
                        for (n, v) in s.iter().enumerate() {
                            let w = std::f64::consts::TAU * f * n as f64 / 48_000.0;
                            re += v * w.cos();
                            im += v * w.sin();
                        }
                        format!("{:.1}", 20.0 * ((re * re + im * im).sqrt() * 2.0 / s.len() as f64).max(1e-5).log10())
                    })
                    .collect();
                println!("{} {}", inst.index_to_timestamp(idx, &rate).unwrap() / 1_000_000, levels.join(" "));
                idx += BLOCK as u64;
            }
            Err(mxl::Error::OutOfRangeTooLate) => {
                eprintln!("Leser zu spät, neu angesetzt");
                idx = inst.get_current_index(&rate) / BLOCK as u64 * BLOCK as u64;
            }
            Err(_) => std::thread::sleep(Duration::from_millis(5)),
        }
    }
}
