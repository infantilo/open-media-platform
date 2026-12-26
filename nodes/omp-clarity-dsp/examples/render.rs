//! Rechnet WAV-Dateien offline durch den Regler (Hörproben): `render <aus.wav> <auto|classic> <programm.wav>
//! [<sprache.wav> <hintergrund.wav>]`, alles 48 kHz stereo.

use omp_clarity_dsp::{BLOCK, Clarity, Layout, Mode, Params, SHIFT};

fn read(path: &str) -> Vec<Vec<f32>> {
    let mut wav = hound::WavReader::open(path).expect(path);
    let spec = wav.spec();
    assert!(spec.sample_rate == 48_000 && spec.channels == 2 && spec.bits_per_sample == 16, "{path}: 48 kHz, stereo, 16 Bit");
    let all: Vec<f32> = wav.samples::<i16>().map(|s| s.expect(path) as f32 / 32768.0).collect();
    (0..2).map(|c| all.iter().skip(c).step_by(2).copied().collect()).collect()
}

fn main() {
    let args: Vec<String> = std::env::args().skip(1).collect();
    let mode = if args[1] == "classic" { Mode::Classic } else { Mode::Auto };
    let inputs: Vec<Vec<Vec<f32>>> = args[2..].iter().map(|p| read(p)).collect();
    let len = inputs.iter().map(|i| i[0].len()).min().expect("Eingang");
    let mut core = Clarity::new(Layout::Stereo, Layout::Stereo, Params { mode, ..Params::default() });
    let spec = hound::WavSpec { channels: 2, sample_rate: 48_000, bits_per_sample: 16, sample_format: hound::SampleFormat::Int };
    let mut out = hound::WavWriter::create(&args[0], spec).expect("Ausgabe");
    let mut skip = SHIFT;
    for start in (0..len / BLOCK).map(|b| b * BLOCK) {
        let block: Vec<Vec<Vec<f32>>> = inputs.iter().map(|i| i.iter().map(|c| c[start..start + BLOCK].to_vec()).collect()).collect();
        let mut y = vec![vec![0.0; BLOCK]; 2];
        core.process(Some(&block[0]), block.get(1).map(Vec::as_slice), block.get(2).map(Vec::as_slice), None, &mut y);
        for (l, r) in y[0].iter().zip(&y[1]) {
            if skip > 0 {
                skip -= 1;
                continue;
            }
            for v in [l, r] {
                out.write_sample((v.clamp(-1.0, 1.0) * 32767.0) as i16).expect("schreiben");
            }
        }
    }
    out.finalize().expect("schreiben");
}
