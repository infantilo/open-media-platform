//! Rechenzeit je 10-ms-Block (§8). Messung, kein Grenzwerttest: `cargo test --release -p omp-reverb-dsp --test load -- --ignored --nocapture`.

use std::time::{Duration, Instant};

use omp_reverb_dsp::BLOCK;
use omp_reverb_dsp::conv::{Convolver, Path};

#[test]
#[ignore = "Messung, von Hand starten"]
fn block_times() {
    omp_reverb_dsp::flush_denormals_to_zero();
    for (name, paths, seconds) in [("Studio stereo", 4usize, 0.5f32), ("Kirche stereo", 4, 4.35), ("Kirche 5.1", 10, 4.35)] {
        let ir: Vec<f32> = (0..(seconds * 48_000.0) as usize).map(|n| ((n * 31 % 997) as f32 / 997.0 - 0.5) * 0.01).collect();
        let list: Vec<Path> = (0..paths).map(|i| Path { input: i % 2, output: i % (paths.max(2) / 2), ir: ir.clone(), gain: 1.0 }).collect();
        let mut conv = Convolver::new(2, paths / 2, &list).unwrap();
        let x = vec![0.25f32; BLOCK];
        let mut out = vec![vec![0.0; BLOCK]; paths / 2];
        for paced in [false, true] {
            let mut times: Vec<Duration> = (0..300)
                .map(|_| {
                    if paced {
                        std::thread::sleep(Duration::from_millis(9));
                    }
                    let t = Instant::now();
                    conv.process(&[Some(&x), Some(&x)], &mut out, 1.0, 1.0);
                    t.elapsed()
                })
                .collect();
            times.sort();
            println!("{name}, {}: Median {:?}, p99 {:?}, Höchstwert {:?}", if paced { "im 10-ms-Takt" } else { "am Stück" }, times[150], times[297], times[299]);
        }
    }
}
