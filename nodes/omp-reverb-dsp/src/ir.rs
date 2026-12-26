//! Impulsantwort-Dateien (§5.2) und gemeinsame Aufbereitung für Dateien und gerechnete Räume.

use std::io::Read;

use realfft::RealFftPlanner;

use crate::RATE;

pub const MAX_SECONDS: f32 = 10.0;
pub const MAX_CHANNELS: usize = 24;
pub const MAX_BYTES: u64 = 100 * 1024 * 1024;

/// Kanäle gleicher Länge bei [`RATE`].
pub struct Ir {
    pub channels: Vec<Vec<f32>>,
    /// Die Datei war länger als [`MAX_SECONDS`].
    pub truncated: bool,
}

pub fn load_wav(path: &std::path::Path) -> Result<Ir, String> {
    let size = std::fs::metadata(path).map_err(|e| format!("Datei nicht lesbar: {e}"))?.len();
    if size > MAX_BYTES {
        return Err("Datei größer als 100 MB".into());
    }
    read_wav(std::io::BufReader::new(std::fs::File::open(path).map_err(|e| format!("Datei nicht lesbar: {e}"))?))
}

pub fn read_wav(reader: impl Read) -> Result<Ir, String> {
    let mut wav = hound::WavReader::new(reader).map_err(|e| format!("kein lesbares WAV: {e}"))?;
    let spec = wav.spec();
    let n = spec.channels as usize;
    if n == 0 || n > MAX_CHANNELS {
        return Err(format!("1 bis {MAX_CHANNELS} Kanäle erlaubt"));
    }
    if !(8_000..=192_000).contains(&spec.sample_rate) {
        return Err("Abtastrate 8 bis 192 kHz erlaubt".into());
    }
    let limit = (MAX_SECONDS * spec.sample_rate as f32) as usize * n;
    let samples: Result<Vec<f32>, _> = match (spec.sample_format, spec.bits_per_sample) {
        (hound::SampleFormat::Float, 32) => wav.samples::<f32>().take(limit + 1).collect(),
        (hound::SampleFormat::Int, bits @ (16 | 24 | 32)) => {
            let scale = 1.0 / (1u64 << (bits - 1)) as f32;
            wav.samples::<i32>().take(limit + 1).map(|s| s.map(|v| v as f32 * scale)).collect()
        }
        _ => return Err("nur PCM 16/24/32 Bit und float32".into()),
    };
    let mut samples = samples.map_err(|e| format!("WAV beschädigt: {e}"))?;
    let truncated = samples.len() > limit;
    samples.truncate(limit);
    if samples.len() < n {
        return Err("Datei enthält keine Samples".into());
    }
    if samples.iter().any(|v| !v.is_finite()) {
        return Err("Datei enthält nicht endliche Werte".into());
    }
    if samples.iter().all(|v| *v == 0.0) {
        return Err("Datei enthält nur Stille".into());
    }
    let frames = samples.len() / n;
    let mut channels: Vec<Vec<f32>> = (0..n).map(|c| (0..frames).map(|f| samples[f * n + c]).collect()).collect();
    if spec.sample_rate != RATE {
        channels = channels.iter().map(|c| resample(c, spec.sample_rate, RATE)).collect();
    }
    Ok(Ir { channels, truncated })
}

/// Umrechnung mit gefenstertem Sinc (nicht zeitkritisch, nur beim Laden).
fn resample(x: &[f32], from: u32, to: u32) -> Vec<f32> {
    const HALF: isize = 32;
    let step = from as f64 / to as f64;
    let cutoff = (to as f64 / from as f64).min(1.0) * 0.95;
    let len = (x.len() as f64 / step).ceil() as usize;
    (0..len)
        .map(|n| {
            let t = n as f64 * step;
            let centre = t.floor() as isize;
            let reach = (HALF as f64 / cutoff).ceil() as isize;
            let mut sum = 0.0;
            for k in centre - reach..=centre + reach {
                let Some(v) = usize::try_from(k).ok().and_then(|k| x.get(k)) else { continue };
                let d = t - k as f64;
                let a = d * cutoff * std::f64::consts::PI;
                let sinc = if a.abs() < 1e-9 { 1.0 } else { a.sin() / a };
                let w = d / reach as f64;
                if w.abs() < 1.0 {
                    sum += *v as f64 * cutoff * sinc * (0.5 + 0.5 * (std::f64::consts::PI * w).cos());
                }
            }
            sum as f32
        })
        .collect()
}

/// Vorlauf bis zum Einsatz abschneiden (−40 dB unter dem Maximum), gemeinsam für alle Kanäle,
/// damit die Laufzeiten zwischen den Kanälen erhalten bleiben.
pub fn trim_onset(channels: &mut [Vec<f32>]) {
    let peak = peak(channels);
    let first = channels.iter().filter_map(|c| c.iter().position(|v| v.abs() > peak * 0.01)).min().unwrap_or(0);
    channels.iter_mut().for_each(|c| {
        c.drain(..first.min(c.len().saturating_sub(1)));
    });
}

/// Ende unter −90 dB gegen das Maximum kürzen und auf `max_seconds` begrenzen (50 ms Ausblendung,
/// wenn dabei Signal wegfällt).
pub fn trim_tail(channels: &mut [Vec<f32>], max_seconds: f32) {
    let floor = peak(channels) * 3.16e-5;
    let audible = channels.iter().filter_map(|c| c.iter().rposition(|v| v.abs() > floor)).max().map_or(1, |i| i + 1);
    let limit = ((max_seconds * RATE as f32) as usize).max(1);
    let cut = limit < audible;
    let len = audible.min(limit);
    for c in channels.iter_mut() {
        c.resize(len, 0.0);
        if cut {
            let fade = (RATE as usize / 20).min(len);
            for (i, v) in c[len - fade..].iter_mut().enumerate() {
                *v *= 1.0 - (i + 1) as f32 / fade as f32;
            }
        }
    }
}

fn peak(channels: &[Vec<f32>]) -> f32 {
    channels.iter().flatten().fold(0.0f32, |m, v| m.max(v.abs()))
}

/// Gemeinsamer Faktor, mit dem rosa Rauschen am Eingang am Hallausgang dieselbe K-bewertete
/// Energie hat (K-Bewertung: ITU-R BS.1770, Koeffizienten für 48 kHz). `inputs` = Zahl der
/// Eingänge, auf die sich die Wege verteilen; `used` = IR-Kanal je Weg.
pub fn normalising_gain(channels: &[Vec<f32>], used: &[usize], inputs: usize) -> f32 {
    let longest = channels.iter().map(Vec::len).max().unwrap_or(0).max(1);
    let size = (longest * 2).next_power_of_two().max(8192);
    let mut planner = RealFftPlanner::<f32>::new();
    let fft = planner.plan_fft_forward(size);
    // Gewicht je Frequenz: |K(f)|² / f (rosa).
    let weight: Vec<f64> = (0..=size / 2)
        .map(|i| {
            let f = i as f64 * RATE as f64 / size as f64;
            if !(20.0..=20_000.0).contains(&f) {
                return 0.0;
            }
            let z = std::f64::consts::TAU * f / RATE as f64;
            let biquad = |b: [f64; 3], a: [f64; 2]| {
                let part = |c0: f64, c1: f64, c2: f64| {
                    let re = c0 + c1 * z.cos() + c2 * (2.0 * z).cos();
                    let im = -(c1 * z.sin() + c2 * (2.0 * z).sin());
                    re * re + im * im
                };
                part(b[0], b[1], b[2]) / part(1.0, a[0], a[1])
            };
            let shelf = biquad([1.535_124_859_586_97, -2.691_696_189_406_38, 1.198_392_810_852_85], [-1.690_659_293_182_41, 0.732_480_774_215_85]);
            let highpass = biquad([1.0, -2.0, 1.0], [-1.990_047_454_833_98, 0.990_072_250_366_21]);
            shelf * highpass / f
        })
        .collect();
    let reference: f64 = weight.iter().sum();
    let mut time = vec![0.0f32; size];
    let mut spectrum = fft.make_output_vec();
    let mut energy = 0.0f64;
    for &ch in used {
        let Some(c) = channels.get(ch) else { continue };
        time.fill(0.0);
        time[..c.len()].copy_from_slice(c);
        if fft.process(&mut time, &mut spectrum).is_err() {
            continue;
        }
        energy += spectrum.iter().zip(&weight).map(|(s, w)| s.norm_sqr() as f64 * w).sum::<f64>();
    }
    let energy = energy / inputs.max(1) as f64;
    if energy > 0.0 { (reference / energy).sqrt() as f32 } else { 1.0 }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn wav(rate: u32, bits: u16, channels: u16, frames: &[i32]) -> Vec<u8> {
        let mut buf = std::io::Cursor::new(Vec::new());
        let spec = hound::WavSpec { channels, sample_rate: rate, bits_per_sample: bits, sample_format: hound::SampleFormat::Int };
        let mut w = hound::WavWriter::new(&mut buf, spec).unwrap();
        for v in frames {
            w.write_sample(*v).unwrap();
        }
        w.finalize().unwrap();
        buf.into_inner()
    }

    #[test]
    fn resampled_impulse_lands_at_the_right_time() {
        let mut x = vec![0; 44_100];
        x[4410] = 30_000; // 100 ms
        let ir = read_wav(&wav(44_100, 16, 1, &x)[..]).unwrap();
        let at = ir.channels[0].iter().enumerate().max_by(|a, b| a.1.abs().total_cmp(&b.1.abs())).unwrap().0;
        assert!((at as i64 - 4800).abs() <= 1, "{at}");
    }

    #[test]
    fn bad_files_are_rejected() {
        assert!(read_wav(&b"nicht wav"[..]).is_err());
        assert!(read_wav(&wav(48_000, 16, 1, &[])[..]).is_err());
        assert!(read_wav(&wav(48_000, 16, 1, &[0; 100])[..]).is_err());
        assert!(read_wav(&wav(48_000, 8, 1, &[5; 100])[..]).is_err());
        let long = read_wav(&wav(8_000, 16, 1, &vec![100; 8_000 * 11])[..]).unwrap();
        assert!(long.truncated);
        assert_eq!(long.channels[0].len(), 480_000);
    }

    #[test]
    fn trimming() {
        let mut c = vec![vec![0.0; 1000]];
        c[0][100] = 1.0;
        c[0][300] = 0.5;
        trim_onset(&mut c);
        assert_eq!(c[0][0], 1.0);
        trim_tail(&mut c, 10.0);
        assert_eq!(c[0].len(), 201);
    }

    #[test]
    fn unit_impulse_needs_no_gain() {
        let mut c = vec![vec![0.0; 100]];
        c[0][0] = 1.0;
        assert!((normalising_gain(&c, &[0], 1) - 1.0).abs() < 1e-3);
        c[0][0] = 4.0;
        assert!((normalising_gain(&c, &[0], 1) - 0.25).abs() < 1e-3);
    }
}
