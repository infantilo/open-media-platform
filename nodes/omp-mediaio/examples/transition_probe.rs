//! Messung von Clip-Übergängen im Playout (Kap. 116.2): protokolliert jedes Bild (Y und Cb in Bildmitte) und je 1 ms
//! den Tonpegel eines MXL-Flow-Paars mit TAI-Zeit. Fehlende Grains/Samples werden als solche notiert.
//!   cargo run --release -p omp-mediaio --features mxl --example transition_probe -- <domain> <video_flow> <audio_flow> <sekunden> <breite> <höhe>
//! Ausgabezeilen: `V <tai_ns> <y> <cb>` | `A <tai_ns> <spitze>` | `R <tai_ns>`
use omp_mediaio::mxlsamples::ReadBlock;
use std::io::Write;
use std::time::{Duration, Instant};

fn main() {
    let a: Vec<String> = std::env::args().collect();
    let (domain, vflow, aflow) = (&a[1], &a[2], &a[3]);
    let secs: u64 = a[4].parse().unwrap();
    let (width, height): (usize, usize) = (a[5].parse().unwrap(), a[6].parse().unwrap());
    let api = mxl::load_api("libmxl.so").expect("libmxl");
    let inst = mxl::MxlInstance::new(api, domain, "").expect("instance");
    let rate = |flow: &str, key: &str| {
        let d: serde_json::Value = serde_json::from_str(&inst.get_flow_def(flow).unwrap()).unwrap();
        mxl_sys::Rational { numerator: d[key]["numerator"].as_i64().unwrap(), denominator: d[key]["denominator"].as_i64().unwrap_or(1) }
    };
    let (vrate, arate) = (rate(vflow, "grain_rate"), rate(aflow, "sample_rate"));
    // Der Player legt den Flow bei jedem Neuaufbau neu an: Reader samt eigener Instanz neu öffnen.
    let open = |flow: &str| {
        let i = mxl::MxlInstance::new(mxl::load_api("libmxl.so").ok()?, domain, "").ok()?;
        let r = i.create_flow_reader(flow).ok()?;
        Some((i, r))
    };
    let video = || open(vflow).and_then(|(i, r)| Some((r.to_grain_reader().ok()?, i)));
    let audio = || open(aflow).and_then(|(i, r)| Some((r.to_samples_reader().ok()?, i)));
    let (mut vr, mut ar) = (video(), audio());
    let inode = |flow: &str| {
        use std::os::unix::fs::MetadataExt;
        std::fs::metadata(format!("{domain}/{flow}.mxl-flow/data")).map(|m| m.ino()).unwrap_or(0)
    };
    let (mut vino, mut aino) = (inode(vflow), inode(aflow));
    // v210: 6 Pixel je 16 Byte, Zeilen auf 128 Byte (48 Pixel) aufgerundet.
    let offset = (height / 2) * width.div_ceil(48) * 128 + (width / 2 / 6) * 16;
    const BLOCK: u64 = 48;
    // Gelesen wird bis zum Schreibkopf des Flows (nicht bis zur Uhrzeit). Lücken erkennt die Auswertung an
    // fehlenden TAI-Zeiten; `R <tai>` meldet, dass der Flow neu angelegt wurde.
    let (mut vidx, mut aidx) = (0u64, 0u64);
    let mut out = std::io::BufWriter::new(std::io::stdout().lock());
    let t0 = Instant::now();
    while t0.elapsed() < Duration::from_secs(secs) {
        let mut idle = true;
        let (vn, an) = (inode(vflow), inode(aflow));
        if vn != vino {
            drop(vr.take());
            vr = video();
            if vr.is_some() {
                vino = vn;
                vidx = 0;
                writeln!(out, "R {}", inst.get_time()).unwrap();
            }
        }
        if an != aino {
            drop(ar.take());
            ar = audio();
            if ar.is_some() {
                aino = an;
                aidx = 0;
            }
        }
        if let Some((r, _)) = &vr
            && let Ok(info) = r.get_runtime_info()
        {
            let head = info.headIndex;
            if vidx == 0 || head.saturating_sub(vidx) > 12 {
                vidx = head.saturating_sub(4);
            }
            while head > 0 && vidx <= head {
                match r.get_grain_non_blocking(vidx) {
                    // Vom Schreiber ausgelassen: die Nutzdaten sind alt, ein Leser überspringt sie.
                    Ok(g) if g.flags & mxl_sys::MXL_GRAIN_FLAG_INVALID != 0 => {}
                    Ok(g) if g.index == vidx && g.payload.len() >= offset + 4 => {
                        let w = u32::from_le_bytes(g.payload[offset..offset + 4].try_into().unwrap());
                        let ts = inst.index_to_timestamp(vidx, &vrate).unwrap();
                        // Letzte Spalte: so spät nach seinem Zeitstempel lag das Bild bereit (ms).
                        let late = (inst.get_time() as i64 - ts as i64) / 1_000_000;
                        writeln!(out, "V {ts} {} {} {late}", ((w >> 10) & 0x3ff) / 4, (w & 0x3ff) / 4).unwrap();
                    }
                    Err(mxl::Error::OutOfRangeTooEarly) => break,
                    _ => {}
                }
                vidx += 1;
                idle = false;
            }
        }
        if let Some((r, _)) = &ar
            && let Ok(info) = r.get_runtime_info()
        {
            let head = info.headIndex;
            if aidx == 0 || head.saturating_sub(aidx) > 9_600 {
                aidx = head.saturating_sub(1_920);
            }
            while aidx + BLOCK <= head {
                let Ok(d) = r.read_block_now(aidx, BLOCK as usize) else { break };
                if let Ok((d1, d2)) = d.channel_data(0) {
                    let peak = d1.chunks_exact(4).chain(d2.chunks_exact(4)).map(|c| f32::from_le_bytes(c.try_into().unwrap()).abs()).fold(0.0f32, f32::max);
                    writeln!(out, "A {} {peak:.4}", inst.index_to_timestamp(aidx, &arate).unwrap()).unwrap();
                }
                aidx += BLOCK;
                idle = false;
            }
        }
        if idle {
            std::thread::sleep(Duration::from_millis(1));
        }
    }
}
