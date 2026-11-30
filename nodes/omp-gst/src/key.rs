//! Key-Zweig: aus dem BGRA-Bild wird das Alpha-Byte jedes Pixels als Graubild in einen zweiten MXL-Flow geschrieben
//! (Fill + Key als zwei `video/v210`-Flows, wie bei `omp-ograf`; ein gemeinsamer `video/v210a`-Flow ist nicht erzeugbar).
//! Fill und Key werden getrennt etikettiert; ein Versatz um einzelne Bilder ist deshalb nicht ausgeschlossen.
//!
//! Gelesen wird in einem eigenen Thread (nicht per Appsink-Rückruf: das hat bei `omp-ograf` den Anlauf blockiert).

use std::sync::Arc;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};

use gstreamer as gst;
use gstreamer::prelude::*;
use gstreamer_app as gst_app;
use omp_mediaio::Output;
use omp_mediaio::mxl::{MxlContext, MxlVideoOutput};

use crate::pipeline::Config;

pub struct KeyBranch {
    running: Arc<AtomicBool>,
    _output: MxlVideoOutput,
}

impl Drop for KeyBranch {
    fn drop(&mut self) {
        self.running.store(false, Ordering::Relaxed);
    }
}

/// Alpha-Bytes eines BGRA-Bildes.
fn alpha_plane(bgra: &[u8]) -> Vec<u8> {
    bgra.chunks_exact(4).map(|px| px[3]).collect()
}

impl KeyBranch {
    pub fn new(
        pipeline: &gst::Pipeline,
        tee: &gst::Element,
        context: Arc<MxlContext>,
        flow_id: &str,
        config: &Config,
    ) -> Result<Self, String> {
        // Graubild-Zeilen sind nur bei durch 4 teilbarer Breite ohne Auffüllung.
        if !config.width.is_multiple_of(4) {
            return Err(format!(
                "Key: Breite {} ist nicht durch 4 teilbar",
                config.width
            ));
        }
        let make = |factory: &str| {
            gst::ElementFactory::make(factory)
                .build()
                .map_err(|e| format!("{factory} (Key): {e}"))
        };
        let queue = make("queue")?;
        let sink = gst_app::AppSink::builder()
            .sync(false)
            .async_(false)
            .max_buffers(2)
            .drop(true)
            .build();
        let caps = gst::Caps::builder("video/x-raw")
            .field("format", "GRAY8")
            .field("width", config.width as i32)
            .field("height", config.height as i32)
            .field(
                "framerate",
                gst::Fraction::new(
                    config.framerate_numerator as i32,
                    config.framerate_denominator as i32,
                ),
            )
            .build();
        // Nicht „live“: sonst kann der Sink dahinter nicht anlaufen.
        let source = gst_app::AppSrc::builder()
            .format(gst::Format::Time)
            .caps(&caps)
            .build();
        let convert = make("videoconvert")?;
        pipeline
            .add_many([&queue, sink.upcast_ref(), source.upcast_ref(), &convert])
            .map_err(|e| format!("add (Key): {e}"))?;
        gst::Element::link_many([tee, &queue, sink.upcast_ref()])
            .map_err(|e| format!("link (Key): {e}"))?;
        source
            .link(&convert)
            .map_err(|e| format!("link (Key): {e}"))?;
        let output = MxlVideoOutput::new(
            pipeline,
            &convert,
            context,
            flow_id,
            &format!("{} Key", config.label),
            config.width,
            config.height,
            config.framerate_numerator,
            config.framerate_denominator,
            Arc::new(AtomicU64::new(0)),
        )?;
        output.set_active(true);

        let running = Arc::new(AtomicBool::new(true));
        let alive = running.clone();
        let pixels = config.width as usize * config.height as usize;
        std::thread::spawn(move || {
            while alive.load(Ordering::Relaxed) {
                let Some(sample) = sink.try_pull_sample(gst::ClockTime::from_mseconds(200)) else {
                    continue;
                };
                let Some(buffer) = sample.buffer() else {
                    continue;
                };
                let Ok(map) = buffer.map_readable() else {
                    continue;
                };
                if map.len() < pixels * 4 {
                    continue;
                }
                let mut out = gst::Buffer::from_mut_slice(alpha_plane(&map[..pixels * 4]));
                if let Some(o) = out.get_mut() {
                    o.set_pts(buffer.pts());
                    o.set_duration(buffer.duration());
                }
                let _ = source.push_buffer(out);
            }
        });
        Ok(KeyBranch {
            running,
            _output: output,
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn alpha_is_the_fourth_byte() {
        assert_eq!(alpha_plane(&[1, 2, 3, 200, 4, 5, 6, 0]), vec![200, 0]);
    }
}
