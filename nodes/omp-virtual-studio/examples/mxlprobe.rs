//! Prüflauf mit echtem MXL: speist ein Rohbild und Ton in eine eigene Domain und misst am Ausgang des laufenden Nodes.
//!
//! `mxlprobe quelle DOMAIN BREITE HÖHE BILDRATE BILD.v210 SEKUNDEN` schreibt Bild (…0a0) und Ton (…0a1). Die ersten vier Byte jedes
//! Bildes tragen den Index, jedes Tonsample seine Blocknummer.
//! `mxlprobe messen DOMAIN BILDRATE BILDFLOW TONFLOW SEKUNDEN [AUS.v210]` misst Ankunft, Lücken und den Zeitbezug Bild/Ton.

use std::sync::Arc;
use std::time::{Duration, Instant};

use omp_mediaio::mxlsamples::{ReadBlock,WriteBlock};
use omp_mediaio::mxl::{MxlContext, audio_flow_def, video_flow_def};

const VIDEO: &str = "00000000-0000-4000-8000-0000000000a0";
const AUDIO: &str = "00000000-0000-4000-8000-0000000000a1";
const BATCH: u64 = 480;

fn tone(index: u64) -> f32 {
    ((index / BATCH) % 4096) as f32 / 8192.0
}

fn main() {
    let a: Vec<String> = std::env::args().skip(1).collect();
    let ctx = Arc::new(MxlContext::new(&a[1]).unwrap());
    let inst = ctx.instance();
    if a[0] == "quelle" {
        let (w, h, fps): (u32, u32, u32) = (a[2].parse().unwrap(), a[3].parse().unwrap(), a[4].parse().unwrap());
        let mut pic = std::fs::read(&a[5]).unwrap();
        let v = inst.create_flow_writer(&video_flow_def(VIDEO, "Kamera", w, h, fps, 1, false), None).unwrap().0.to_grain_writer().unwrap();
        let s = inst.create_flow_writer(&audio_flow_def(AUDIO, "Ton", 48000, 2), None).unwrap().0.to_samples_writer().unwrap();
        let now = |n: u32| ctx.ns_to_index(ctx.now_ns(), n, 1).unwrap();
        let (mut vi, mut ai) = (now(fps), now(48000) / BATCH * BATCH);
        let end = Instant::now() + Duration::from_secs(a[6].parse().unwrap());
        while Instant::now() < end {
            while ctx.now_ns() >= ctx.index_to_ns(vi, fps, 1).unwrap() {
                pic[..4].copy_from_slice(&((vi as u32) & 0x3fff_ffff).to_le_bytes());
                let mut g = v.open_grain(vi).unwrap();
                let n = pic.len().min(g.payload_mut().len());
                g.payload_mut()[..n].copy_from_slice(&pic[..n]);
                let t = g.total_slices();
                g.commit(t).unwrap();
                vi += 1;
            }
            while now(48000) >= ai + BATCH {
                let mut b = s.open_block(ai, BATCH as usize).unwrap();
                for ch in 0..2 {
                    let (x, y) = b.channel_data_mut(ch).unwrap();
                    x.chunks_exact_mut(4).chain(y.chunks_exact_mut(4)).for_each(|c| c.copy_from_slice(&tone(ai).to_le_bytes()));
                }
                b.commit().unwrap();
                ai += BATCH;
            }
            std::thread::sleep(Duration::from_millis(1));
        }
        return;
    }
    let fps: u32 = a[2].parse().unwrap();
    let r = inst.create_flow_reader(&a[3]).unwrap().to_grain_reader().unwrap();
    let ar = inst.create_flow_reader(&a[4]).unwrap().to_samples_reader().unwrap();
    let end = Instant::now() + Duration::from_secs(a[5].parse().unwrap());
    let mut i = ctx.ns_to_index(ctx.now_ns(), fps, 1).unwrap();
    let (mut late, mut missed, mut stamped, mut last) = (Vec::new(), 0u32, 0u32, None::<u64>);
    while Instant::now() < end {
        let read = r.get_complete_grain(i, Duration::from_millis(400)).ok().map(|g| {
            stamped += (u32::from_le_bytes(g.payload[..4].try_into().unwrap()) == (i as u32) & 0x3fff_ffff) as u32;
            if let Some(f) = a.get(6).filter(|_| late.len() == 50) {
                std::fs::write(f, g.payload).unwrap();
            }
        });
        if read.is_some() {
            late.push((ctx.now_ns() as i64 - ctx.index_to_ns(i, fps, 1).unwrap() as i64) as f64 / 1e6);
            if let Some(l) = last {
                missed += (i - l - 1) as u32;
            }
            last = Some(i);
            i += 1;
        } else {
            i = (i + 1).max(ctx.ns_to_index(ctx.now_ns(), fps, 1).unwrap());
        }
    }
    // Ton: Wert = Blocknummer; stimmt er am selben Index, ist der Zeitbezug zum Bild unverändert.
    let at = ctx.ns_to_index(ctx.now_ns(), 48000, 1).unwrap() / BATCH * BATCH - 10 * BATCH;
    let audio = ar.read_block(at, BATCH as usize, Duration::from_millis(500)).map(|d| {
        let (x, y) = d.channel_data(0).unwrap();
        x.chunks_exact(4).chain(y.chunks_exact(4)).all(|c| f32::from_le_bytes(c.try_into().unwrap()) == tone(at))
    });
    late.sort_by(f64::total_cmp);
    let n = late.len().max(1);
    println!(
        "{} Bilder, {missed} fehlen; fertig nach Bildbeginn: Median {:.1} ms, 95 % {:.1} ms, höchstens {:.1} ms; Bildstempel = Index: {stamped}; Ton am selben Index: {audio:?}",
        late.len(), late[n / 2], late[n * 95 / 100], late[n - 1]
    );
}
