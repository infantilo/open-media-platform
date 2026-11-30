//! Transparenz im **Fill** eines Fill/Key-Paares.
//!
//! Web-Renderer (`wpesrc`) liefern BGRA **vormultipliziert** (Farbe bereits mit Alpha verrechnet). Der Keyer des Bildmischers
//! mischt dagegen mit **gerader** Alpha (`Fill × Key + Hintergrund × (1 − Key)`). Unverändert weitergereicht würde die
//! Transparenz zweimal wirken: halbdurchsichtige Flächen, weiche Kanten und Schatten kämen zu dunkel an (gemessen 2026-11-30:
//! Grün 50 % über Blau ergab (14, 69, 124) statt (0, 128, 127)). Deshalb rechnet die Quelle die Alpha vor der Ausgabe wieder
//! aus dem Fill heraus.
//!
//! Grenze: bei sehr kleiner Alpha bleiben nur wenige Farbstufen übrig (Folge der 8-Bit-Vormultiplikation im Renderer); sichtbar
//! ist das kaum, weil solche Pixel fast durchsichtig sind. Völlig durchsichtige Pixel bleiben unverändert.

use std::sync::OnceLock;

use gstreamer as gst;
use gstreamer::prelude::*;

/// `table[a << 8 | c]` = `c × 255 / a`, gerundet und auf 255 begrenzt.
fn table() -> &'static [u8] {
    static TABLE: OnceLock<Vec<u8>> = OnceLock::new();
    TABLE.get_or_init(|| {
        (0..65536u32)
            .map(|i| {
                let (a, c) = (i >> 8, i & 0xff);
                // a == 0: Wert unverändert.
                (c * 255 + a / 2).checked_div(a).map_or(c, |v| v.min(255)) as u8
            })
            .collect()
    })
}

/// BGRA (oder RGBA) von vormultipliziert nach gerade, an Ort und Stelle.
pub fn unpremultiply(pixels: &mut [u8]) {
    let table = table();
    for px in pixels.chunks_exact_mut(4) {
        let a = px[3];
        // Der häufige Fall (ganz durchsichtig oder deckend) kostet nichts.
        if a == 0 || a == 255 {
            continue;
        }
        let row = &table[usize::from(a) << 8..][..256];
        px[0] = row[usize::from(px[0])];
        px[1] = row[usize::from(px[1])];
        px[2] = row[usize::from(px[2])];
    }
}

/// Rechnet alle Bilder, die an diesem Pad ankommen, um. Der Puffer wird dabei kopiert, falls ihn noch jemand anders hält
/// (z. B. der Key-Zweig hinter demselben `tee`).
pub fn unpremultiply_on_pad(pad: &gst::Pad) {
    pad.add_probe(gst::PadProbeType::BUFFER, |_pad, info| {
        if let Some(gst::PadProbeData::Buffer(buffer)) = &mut info.data
            && let Ok(mut map) = buffer.make_mut().map_writable()
        {
            unpremultiply(map.as_mut_slice());
        }
        gst::PadProbeReturn::Ok
    });
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn restores_straight_colour_and_leaves_the_rest() {
        // BGRA: Grün 50 %, deckendes Rot, durchsichtig, Weiß 25 %, ein (ungültiger) Wert über der Alpha.
        let mut p = [0, 128, 0, 128, 0, 0, 255, 255, 0, 0, 0, 0, 64, 64, 64, 64, 200, 10, 0, 100];
        unpremultiply(&mut p);
        assert_eq!(p, [0, 255, 0, 128, 0, 0, 255, 255, 0, 0, 0, 0, 255, 255, 255, 64, 255, 26, 0, 100]);
        // Rest ohne volles Pixel bleibt unangetastet.
        let mut short = [10, 20, 30];
        unpremultiply(&mut short);
        assert_eq!(short, [10, 20, 30]);
    }

    #[test]
    fn shared_buffer_of_the_other_branch_stays_untouched() {
        gst::init().unwrap();
        let pipeline = gst::Pipeline::new();
        let identity = gst::ElementFactory::make("identity").build().unwrap();
        let sink = gst::ElementFactory::make("fakesink").build().unwrap();
        pipeline.add_many([&identity, &sink]).unwrap();
        identity.link(&sink).unwrap();
        unpremultiply_on_pad(&identity.static_pad("src").unwrap());
        let seen = std::sync::Arc::new(std::sync::Mutex::new(Vec::new()));
        let out = seen.clone();
        sink.static_pad("sink").unwrap().add_probe(gst::PadProbeType::BUFFER, move |_, info| {
            if let Some(gst::PadProbeData::Buffer(b)) = &info.data {
                *out.lock().unwrap() = b.map_readable().unwrap().to_vec();
            }
            gst::PadProbeReturn::Ok
        });
        pipeline.set_state(gst::State::Playing).unwrap();
        let mine = gst::Buffer::from_mut_slice(vec![0u8, 128, 0, 128]);
        let pad = identity.static_pad("sink").unwrap();
        pad.send_event(gst::event::StreamStart::new("t"));
        pad.send_event(gst::event::Segment::new(&gst::FormattedSegment::<gst::ClockTime>::new()));
        assert_eq!(pad.chain(mine.clone()), Ok(gst::FlowSuccess::Ok));
        assert_eq!(seen.lock().unwrap().as_slice(), [0, 255, 0, 128]);
        assert_eq!(mine.map_readable().unwrap().as_slice(), [0, 128, 0, 128], "der gehaltene Puffer bleibt");
        let _ = pipeline.set_state(gst::State::Null);
    }
}
