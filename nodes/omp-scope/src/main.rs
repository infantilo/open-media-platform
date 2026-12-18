//! omp-scope: Messgerät-Node für Video-/Audio-/Metadaten-Analyse
//! (Nutzerauftrag 2026-09-14, zweiter Teil von "ein modernstes und
//! kreatives intuitives Messgerät ... um Video, Audio und Daten
//! messtechnisch zu analysieren", nach dem BCP-008-Fleet-Dashboard im
//! selben Auftrag). Passiver Tap (kein Sender, s. `AskUserQuestion`-
//! Entscheidung "Passiver Tap/Monitor-Node") auf ZWEI unabhängige,
//! optionale IS-05-Receiver — ein Video- und ein Audio-Flow, beide wie
//! bei `omp-viewer` per Drag & Drop im Flow-Editor verbindbar.
//!
//! **Video:** Waveform (Luma-Dichtehistogramm) + Vektorskop
//! (Cb/Cr-Streudiagramm) als ein kombiniertes Bild, über dieselbe
//! JPEG-über-HTTP-Infrastruktur wie `omp-viewer`s Vorschau gestreamt
//! (`video_pipeline.rs`, Pixel-Mathematik in `scope_image.rs`).
//!
//! **Audio:** Peak/RMS-Pegel (`level`-Element, exakt `omp-viewer::
//! audio_meters`s bewährtes Muster) + echte EBU-R128-Lautheit
//! (Momentary/Short-term/Integrated/Range über die `ebur128`-Bibliothek,
//! `audio_pipeline.rs`).
//!
//! **Daten:** gemessene (nicht geratene) technische Ist-Werte aus den
//! tatsächlich verhandelten GStreamer-Caps bzw. Bus-Messages — Auflösung/
//! Framerate/gemessene fps für Video, Abtastrate/Kanalzahl für Audio.
//!
//! **Bewusst nicht Teil dieser Runde** (s. `docs/decisions.md`-Eintrag):
//! kein AMWA-BCP-008-Monitor (dieser Node ist ein reiner Analyse-Tap,
//! kein Sender/Receiver im eigentlichen Signalweg-Sinn); kein rotiertes
//! SMPTE-Vektorskop-Graticule mit R/G/B/Cy/Mg/Ye-Zielboxen (reines
//! unrotiertes Cb/Cr-Streudiagramm, s. `scope_image.rs`-Moduldoku);
//! keine gegatete Integrated-Loudness-Sonderbehandlung über die von
//! `ebur128` bereits gelieferte hinaus.

mod anc;
mod audio_pipeline;
mod flowmeta;
mod loudness;
mod gamut;
mod monitor;
mod qc;
mod scope_image;
mod timing;
mod uibundle;
mod video_pipeline;

use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex};

use omp_mediaio::levels;
use omp_mediaio::mxl::MxlContext;
use omp_mediaio::preview;
use omp_node_sdk::connection::{ReceiverConnection, ReceiverControl, ReceiverResource};
use omp_node_sdk::is04::{RegistryClient, TRANSPORT_MXL};
use omp_node_sdk::{Descriptor, InvokeError, MethodArg, MethodSpec, NodeConfig, ParamSpec, ParamStore, ParamType, RawResponse, SetError};
use serde_json::Value;

/// Stand der Markermessung am Inhalt.
#[derive(Default)]
struct AvMarker {
    state: &'static str,
    offset_ms: Option<f64>,
    samples: usize,
    /// Gemessene Flows: das Ergebnis gilt nur, solange genau diese verbunden sind.
    video_flow: String,
    audio_flow: String,
}

/// Zähler nur zeigen, wenn überhaupt Zeitstempel gelesen wurden.
fn strip_count(q: video_pipeline::Quality, pick: fn(&omp_mediaio::tsstrip::Continuity) -> u64) -> Value {
    if q.continuity.frames == 0 { Value::Null } else { serde_json::json!(pick(&q.continuity)) }
}

struct VideoControl {
    registry: RegistryClient,
    pipeline: video_pipeline::PipelineHandle,
    connected_flow_id: Arc<Mutex<String>>,
    connected_label: Arc<Mutex<String>>,
}

impl ReceiverControl for VideoControl {
    fn apply(&self, resource: &ReceiverResource) {
        match (&resource.sender_id, resource.master_enable) {
            (Some(sender_id), true) => match self.registry.get_sender(sender_id) {
                Ok(sender) => match sender.flow_id {
                    Some(flow_id) => {
                        *self.connected_flow_id.lock().expect("lock poisoned") = flow_id.clone();
                        *self.connected_label.lock().expect("lock poisoned") = sender.label.clone();
                        self.pipeline.connect(flow_id, sender.label);
                    }
                    None => eprintln!("omp-scope: video sender {sender_id} has no flow_id"),
                },
                Err(e) => eprintln!("omp-scope: resolve video sender {sender_id} failed: {e}"),
            },
            _ => {
                *self.connected_flow_id.lock().expect("lock poisoned") = String::new();
                *self.connected_label.lock().expect("lock poisoned") = String::new();
                self.pipeline.disconnect();
            }
        }
    }
}

struct AudioControl {
    registry: RegistryClient,
    handle: audio_pipeline::AudioHandle,
    connected_flow_id: Arc<Mutex<String>>,
    connected_label: Arc<Mutex<String>>,
}

impl ReceiverControl for AudioControl {
    fn apply(&self, resource: &ReceiverResource) {
        match (&resource.sender_id, resource.master_enable) {
            (Some(sender_id), true) => match self.registry.get_sender(sender_id) {
                Ok(sender) => match sender.flow_id {
                    Some(flow_id) => {
                        *self.connected_flow_id.lock().expect("lock poisoned") = flow_id.clone();
                        *self.connected_label.lock().expect("lock poisoned") = sender.label.clone();
                        self.handle.connect(flow_id);
                    }
                    None => eprintln!("omp-scope: audio sender {sender_id} has no flow_id"),
                },
                Err(e) => eprintln!("omp-scope: resolve audio sender {sender_id} failed: {e}"),
            },
            _ => {
                *self.connected_flow_id.lock().expect("lock poisoned") = String::new();
                *self.connected_label.lock().expect("lock poisoned") = String::new();
                self.handle.disconnect();
            }
        }
    }
}

struct AncControl {
    registry: RegistryClient,
    context: Arc<MxlContext>,
    analyzer: Arc<anc::AncAnalyzer>,
}

impl ReceiverControl for AncControl {
    fn apply(&self, resource: &ReceiverResource) {
        match (&resource.sender_id, resource.master_enable) {
            (Some(sender_id), true) => match self.registry.get_sender(sender_id) {
                Ok(sender) => match sender.flow_id {
                    Some(flow_id) => {
                        if let Err(e) = self.analyzer.connect(self.context.clone(), &flow_id) {
                            eprintln!("omp-scope: ANC-Eingang {flow_id}: {e}");
                        }
                    }
                    None => eprintln!("omp-scope: anc sender {sender_id} has no flow_id"),
                },
                Err(e) => eprintln!("omp-scope: resolve anc sender {sender_id} failed: {e}"),
            },
            _ => self.analyzer.disconnect(),
        }
    }
}

struct ScopeStore {
    av_marker: Arc<Mutex<AvMarker>>,
    domain: String,
    anc_connection: Arc<ReceiverConnection<AncControl>>,
    anc: Arc<anc::AncAnalyzer>,
    preview_url: String,
    levels_url: String,
    video_connection: Arc<ReceiverConnection<VideoControl>>,
    audio_connection: Arc<ReceiverConnection<AudioControl>>,
    video_connected_flow_id: Arc<Mutex<String>>,
    video_connected_label: Arc<Mutex<String>>,
    audio_connected_flow_id: Arc<Mutex<String>>,
    audio_connected_label: Arc<Mutex<String>>,
    video_format: Arc<Mutex<Option<video_pipeline::Event>>>,
    video_measured_fps: Arc<Mutex<f64>>,
    audio_handle: audio_pipeline::AudioHandle,
    video_measurements: video_pipeline::Measurements,
    audio_measurements: audio_pipeline::Measurements,
}

impl ScopeStore {
    /// Markermessung der gerade verbundenen Flows: `(Zustand, Versatz, Marker)`. Nach Umstecken verfällt sie.
    fn marker(&self) -> (&'static str, Option<f64>, usize) {
        let video = self.video_connected_flow_id.lock().expect("lock poisoned").clone();
        let audio = self.audio_connected_flow_id.lock().expect("lock poisoned").clone();
        let m = self.av_marker.lock().expect("lock poisoned");
        if m.video_flow == video && m.audio_flow == audio { (m.state, m.offset_ms, m.samples) } else { ("", None, 0) }
    }

    /// Transportversatz: Differenz der geglätteten Transportlatenzen (s. `timing`-Moduldoku), **kein**
    /// Lipsync-Wert. `None`, solange nicht BEIDE Flows fließen.
    fn av_offset_ms(&self) -> Option<f64> {
        timing::av_offset_ms(&self.video_measurements.timing(), &self.audio_measurements.timing())
    }
}

impl ParamStore for ScopeStore {
    fn descriptor(&self) -> Descriptor {
        let readonly_string = |name: &str| ParamSpec {
            name: name.to_string(),
            kind: ParamType::String,
            unit: None,
            range: None,
            readonly: true,
        };
        let readonly_number = |name: &str, unit: Option<&str>| ParamSpec {
            name: name.to_string(),
            kind: ParamType::Number,
            unit: unit.map(str::to_string),
            range: None,
            readonly: true,
        };
        let readonly_bool = |name: &str| ParamSpec {
            name: name.to_string(),
            kind: ParamType::Boolean,
            unit: None,
            range: None,
            readonly: true,
        };
        // Pro getapptem Flow dieselben acht Zeitmessgrößen — als
        // Schleife statt 16-mal ausgeschrieben, damit eine spätere
        // neunte nicht an einer der beiden Stellen vergessen wird.
        let timing_params = |prefix: &str| -> Vec<ParamSpec> {
            let ms = |suffix: &str| readonly_number(&format!("{prefix}{suffix}"), Some("ms"));
            vec![
                ms("TransportLatencyMs"),
                ms("TransportLatencyAvgMs"),
                ms("TransportLatencyMinMs"),
                ms("TransportLatencyMaxMs"),
                ms("LatencyJitterMs"),
                ms("GrainCadenceMs"),
                ms("GrainCadenceNominalMs"),
                readonly_number(&format!("{prefix}GrainsSeen"), None),
                readonly_number(&format!("{prefix}GrainsDropped"), None),
                readonly_number(&format!("{prefix}Discontinuities"), None),
            ]
        };
        let mut parameters = vec![
            readonly_string("previewUrl"),
            readonly_string("levelsUrl"),
            readonly_string("videoConnectedFlowId"),
            readonly_string("videoSourceLabel"),
            readonly_number("videoWidth", Some("px")),
            readonly_number("videoHeight", Some("px")),
            readonly_string("videoFramerate"),
            readonly_number("videoMeasuredFps", Some("fps")),
            readonly_string("audioConnectedFlowId"),
            readonly_string("audioSourceLabel"),
            readonly_number("audioSampleRate", Some("Hz")),
            readonly_number("audioChannels", None),
            readonly_number("loudnessMomentaryLufs", Some("LUFS")),
            readonly_number("loudnessShortTermLufs", Some("LUFS")),
            readonly_number("loudnessIntegratedLufs", Some("LUFS")),
            readonly_number("loudnessRangeLu", Some("LU")),
            readonly_number("loudnessTruePeakDbtp", Some("dBTP")),
            readonly_number("audioBlockPeakDbfs", Some("dBFS")),
            readonly_string("loudnessR128Verdict"),
            // Zielprofil, Messfenster (Start/Pause/Zurücksetzen) und Verlauf der Lautheit (loudness.rs)
            ParamSpec {
                name: "loudnessProfile".to_string(),
                kind: ParamType::Enum,
                unit: None,
                range: Some(omp_node_sdk::Range::Enum { values: loudness::PROFILES.iter().map(|p| p.id.to_string()).collect() }),
                readonly: false,
            },
            readonly_string("loudnessProfileName"),
            readonly_number("loudnessTargetLufs", Some("LUFS")),
            readonly_number("loudnessToleranceLu", Some("LU")),
            readonly_number("loudnessTruePeakLimitDbtp", Some("dBTP")),
            readonly_string("loudnessWindowState"),
            readonly_number("loudnessElapsedSeconds", Some("s")),
            // --- A/V-Timing (Lipsync) ---
            readonly_number("avOffsetMs", Some("ms")),
            readonly_number("avOffsetFrames", Some("Bilder")),
            readonly_string("avSyncVerdict"),
            readonly_string("avSourceGroupMatch"),
            // Latenz aus dem Zeitstempel im Bild (omp-source „testSignalTimestamp“, Handy-Sendeseite „Latenz messen“)
            readonly_number("testSignalLatencyMs", Some("ms")),
            readonly_number("testSignalLatencyMaxMs", Some("ms")),
            // Bildqualität aus den Prüfsignalen (Zeitstempel: Bildfolge; Pegeltreppe: 8-Bit-Werte)
            readonly_number("testSignalFrames", None),
            readonly_number("testSignalRepeatedFrames", None),
            readonly_number("testSignalMissingFrames", None),
            readonly_number("testSignalBlackLevel", None),
            readonly_number("testSignalLevel2", None),
            readonly_number("testSignalLevel3", None),
            readonly_number("testSignalLevel4", None),
            readonly_number("testSignalLevel5", None),
            readonly_number("testSignalWhiteLevel", None),
            readonly_number("testSignalLevelErrorMax", None),
            // A/V-Versatz am Inhalt (Methode avMarker.measure)
            readonly_string("avMarkerState"),
            readonly_number("avMarkerOffsetMs", Some("ms")),
            readonly_number("avMarkerSamples", None),
            // --- MXL-Flow-Deklaration (Video) ---
            readonly_string("videoFlowMediaType"),
            readonly_string("videoFlowGrainRate"),
            readonly_string("videoFlowColorspace"),
            // SDR, HLG oder PQ (NMOS IS-04 v1.3); HDR-Flows werden gekennzeichnet, OMP wandelt sie nicht
            readonly_string("videoFlowTransfer"),
            readonly_string("videoFlowInterlaceMode"),
            readonly_number("videoFlowBitDepth", Some("bit")),
            readonly_number("videoFlowGrainBytes", Some("B")),
            readonly_number("videoFlowBitrateMbps", Some("Mbit/s")),
            readonly_string("videoFlowGroupHint"),
            // --- MXL-Flow-Deklaration (Audio) ---
            readonly_string("audioFlowMediaType"),
            readonly_number("audioFlowSampleRate", Some("Hz")),
            readonly_number("audioFlowChannelCount", None),
            readonly_number("audioFlowBitrateMbps", Some("Mbit/s")),
            readonly_string("audioFlowGroupHint"),
            // --- ANC / SCTE ---
            readonly_string("ancConnectedFlowId"),
            readonly_number("ancFrames", None),
            readonly_number("ancPackets", None),
            readonly_number("ancScteMessages", None),
            readonly_number("ancErrors", None),
            readonly_string("ancReport"),
            // Schreibbar: SCTE-35-Abschnitt (Hex oder Base64) zur Einzelprüfung; das Ergebnis steht im ancReport (Ablauf „SCTE-35 (manuell)“)
            ParamSpec { name: "scte35Input".to_string(), kind: ParamType::String, unit: None, range: None, readonly: false },
            // --- QC-Alarme ---
            readonly_bool("videoBlackDetected"),
            readonly_number("videoBlackSeconds", Some("s")),
            readonly_bool("videoFreezeDetected"),
            readonly_number("videoFreezeSeconds", Some("s")),
            readonly_number("videoMeanLumaPercent", Some("%")),
            // EBU R 103 v3.0: Gamut-Fehler (R, G, B, Y außerhalb 5…246 bei 8 Bit), Alarm ab 1 % der Fläche
            readonly_bool("videoGamutAlarm"),
            readonly_number("videoGamutSeconds", Some("s")),
            readonly_number("videoGamutAreaPercent", Some("%")),
            readonly_number("videoGamutHighPercent", Some("%")),
            readonly_number("videoGamutLowPercent", Some("%")),
            readonly_number("videoFrameDifference", None),
            readonly_bool("audioSilenceDetected"),
            readonly_number("audioSilenceSeconds", Some("s")),
        ];
        // --- Überwachung (106.13c): Profil, erwartetes Format, je Prüfung einstellbar ---
        let rw = |name: String, kind: ParamType, unit: Option<&str>| ParamSpec { name, kind, unit: unit.map(str::to_string), range: None, readonly: false };
        parameters.push(rw("qc.profile".into(), ParamType::String, None));
        parameters.push(rw("qc.line".into(), ParamType::String, None));
        parameters.push(rw("qc.expectedFormat".into(), ParamType::String, None));
        parameters.push(readonly_string("qc.status"));
        for c in monitor::CHECKS {
            parameters.push(rw(format!("qc.{c}.enabled"), ParamType::Boolean, None));
            parameters.push(rw(format!("qc.{c}.threshold"), ParamType::Number, None));
            parameters.push(rw(format!("qc.{c}.holdSeconds"), ParamType::Number, Some("s")));
            parameters.push(rw(format!("qc.{c}.severity"), ParamType::String, None));
        }
        parameters.extend(timing_params("video"));
        parameters.extend(timing_params("audio"));
        Descriptor {
            latency: None,
            parameters,
            methods: vec![
                MethodSpec { name: "avMarker.measure".to_string(), args: vec![MethodArg { name: "seconds".to_string(), kind: ParamType::Number }] },
                MethodSpec { name: "loudness.reset".to_string(), args: vec![] },
                MethodSpec { name: "loudness.pause".to_string(), args: vec![] },
                MethodSpec { name: "loudness.resume".to_string(), args: vec![] },
            ],
        }
    }

    fn get(&self, name: &str) -> Option<Value> {
        if let Some(v) = monitor_get(name) {
            return Some(v);
        }
        match name {
            "previewUrl" => Some(serde_json::json!(self.preview_url)),
            "levelsUrl" => Some(serde_json::json!(self.levels_url)),
            "videoConnectedFlowId" => Some(serde_json::json!(*self.video_connected_flow_id.lock().expect("lock poisoned"))),
            "videoSourceLabel" => Some(serde_json::json!(*self.video_connected_label.lock().expect("lock poisoned"))),
            // `Option<Value>::None` bedeutet für `ParamStore::get`
            // (`omp_node_sdk::server`) "kein Parameter mit diesem Namen"
            // (→ HTTP 404 "unknown parameter") — NICHT "Wert noch nicht
            // gemessen". Live gefunden (echter GET gegen einen laufenden
            // Node, bevor das erste Analyse-Frame durch war): alle drei
            // Video-Format-Parameter lieferten "unknown parameter" statt
            // eines vorläufigen `null`, obwohl sie im Descriptor gelistet
            // sind. Fix: für noch fehlende Messwerte `Some(Value::Null)`
            // statt `None` — `videoConnectedFlowId`/`videoSourceLabel`
            // (leerer String als Default) waren davon nicht betroffen,
            // s. `ViewerStore::get` in `omp-viewer` für dasselbe Muster.
            "videoWidth" => Some(video_format_field(&self.video_format, |f| serde_json::json!(f.0))),
            "videoHeight" => Some(video_format_field(&self.video_format, |f| serde_json::json!(f.1))),
            "videoFramerate" => Some(video_format_field(&self.video_format, |f| serde_json::json!(format!("{}/{}", f.2.0, f.2.1)))),
            "videoMeasuredFps" => Some(serde_json::json!(*self.video_measured_fps.lock().expect("lock poisoned"))),
            "audioConnectedFlowId" => Some(serde_json::json!(*self.audio_connected_flow_id.lock().expect("lock poisoned"))),
            "audioSourceLabel" => Some(serde_json::json!(*self.audio_connected_label.lock().expect("lock poisoned"))),
            "audioSampleRate" => Some(opt_u32_json(self.audio_handle.loudness().sample_rate)),
            "audioChannels" => Some(opt_u32_json(self.audio_handle.loudness().channels)),
            "loudnessMomentaryLufs" => Some(opt_f64_json(self.audio_handle.loudness().momentary_lufs)),
            "loudnessShortTermLufs" => Some(opt_f64_json(self.audio_handle.loudness().short_term_lufs)),
            "loudnessIntegratedLufs" => Some(opt_f64_json(self.audio_handle.loudness().integrated_lufs)),
            "loudnessRangeLu" => Some(opt_f64_json(self.audio_handle.loudness().range_lu)),
            "loudnessTruePeakDbtp" => Some(opt_f64_json(self.audio_handle.loudness().true_peak_dbtp)),
            "audioBlockPeakDbfs" => Some(opt_f64_json(self.audio_handle.loudness().block_peak_dbfs)),
            "loudnessProfile" => Some(serde_json::json!(self.audio_measurements.loud.lock().expect("lock poisoned").profile)),
            "loudnessProfileName" => Some(serde_json::json!(loudness::profile(self.audio_measurements.loud.lock().expect("lock poisoned").profile).name)),
            "loudnessTargetLufs" => Some(serde_json::json!(loudness::profile(self.audio_measurements.loud.lock().expect("lock poisoned").profile).target_lufs)),
            "loudnessToleranceLu" => Some(serde_json::json!(loudness::profile(self.audio_measurements.loud.lock().expect("lock poisoned").profile).tolerance_lu)),
            "loudnessTruePeakLimitDbtp" => Some(serde_json::json!(loudness::profile(self.audio_measurements.loud.lock().expect("lock poisoned").profile).true_peak_dbtp)),
            "loudnessWindowState" => Some(serde_json::json!(if self.audio_measurements.loud.lock().expect("lock poisoned").paused { "pausiert" } else { "läuft" })),
            "loudnessElapsedSeconds" => Some(serde_json::json!(self.audio_measurements.loud.lock().expect("lock poisoned").elapsed_s)),
            "loudnessR128Verdict" => {
                let loudness = self.audio_handle.loudness();
                let p = loudness::profile(self.audio_measurements.loud.lock().expect("lock poisoned").profile);
                Some(serde_json::json!(loudness::verdict(p, loudness.integrated_lufs, loudness.true_peak_dbtp)))
            }

            // --- A/V-Timing (Lipsync) ---
            "avOffsetMs" => Some(opt_f64_json(self.av_offset_ms())),
            "avOffsetFrames" => Some(opt_f64_json(timing::av_offset_frames(
                self.av_offset_ms(),
                self.video_measurements.timing().nominal_cadence_ms,
            ))),
            "avSyncVerdict" => Some(serde_json::json!(timing::sync_verdict(self.marker().1).as_str())),
            "avSourceGroupMatch" => Some(serde_json::json!(
                match flowmeta::same_group(&self.video_measurements.flow(), &self.audio_measurements.flow()) {
                    Some(true) => "dieselbe Quelle",
                    Some(false) => "verschiedene Quellen",
                    None => "unbekannt",
                }
            )),

            "testSignalLatencyMs" => Some(opt_f64_json(self.video_measurements.strip_latency().map(|l| l.0))),
            "testSignalLatencyMaxMs" => Some(opt_f64_json(self.video_measurements.strip_latency().map(|l| l.2))),

            "testSignalFrames" => Some(strip_count(self.video_measurements.quality(), |c| c.frames)),
            "testSignalRepeatedFrames" => Some(strip_count(self.video_measurements.quality(), |c| c.repeated)),
            "testSignalMissingFrames" => Some(strip_count(self.video_measurements.quality(), |c| c.missing)),
            "testSignalBlackLevel" => Some(opt_f64_json(self.video_measurements.quality().levels().map(|l| l[0]))),
            "testSignalLevel2" => Some(opt_f64_json(self.video_measurements.quality().levels().map(|l| l[1]))),
            "testSignalLevel3" => Some(opt_f64_json(self.video_measurements.quality().levels().map(|l| l[2]))),
            "testSignalLevel4" => Some(opt_f64_json(self.video_measurements.quality().levels().map(|l| l[3]))),
            "testSignalLevel5" => Some(opt_f64_json(self.video_measurements.quality().levels().map(|l| l[4]))),
            "testSignalWhiteLevel" => Some(opt_f64_json(self.video_measurements.quality().levels().map(|l| l[5]))),
            "testSignalLevelErrorMax" => Some(opt_f64_json(self.video_measurements.quality().levels().map(|l| {
                l.iter().zip(omp_mediaio::tsstrip::LEVELS).map(|(got, want)| (got - f64::from(want)).abs()).fold(0.0, f64::max)
            }))),
            "avMarkerState" => Some(serde_json::json!(self.marker().0)),
            "avMarkerOffsetMs" => Some(opt_f64_json(self.marker().1)),
            "avMarkerSamples" => Some(serde_json::json!(self.marker().2)),

            // --- MXL-Flow-Deklaration ---
            "videoFlowMediaType" => Some(opt_string_json(self.video_measurements.flow().media_type)),
            "videoFlowGrainRate" => {
                Some(opt_string_json(self.video_measurements.flow().grain_rate.map(|(n, d)| format!("{n}/{d}"))))
            }
            "videoFlowColorspace" => Some(opt_string_json(self.video_measurements.flow().colorspace)),
            "videoFlowTransfer" => Some(opt_string_json(Some(self.video_measurements.flow().transfer.unwrap_or_else(|| "SDR".to_string())))),
            "videoFlowInterlaceMode" => Some(opt_string_json(self.video_measurements.flow().interlace_mode)),
            "videoFlowBitDepth" => Some(opt_u64_json(self.video_measurements.flow().bit_depth)),
            "videoFlowGrainBytes" => Some(opt_u64_json(self.video_measurements.flow().grain_bytes)),
            "videoFlowBitrateMbps" => Some(opt_f64_json(flowmeta::video_bitrate_mbps(&self.video_measurements.flow()))),
            "videoFlowGroupHint" => Some(opt_string_json(self.video_measurements.flow().grouphint)),
            "audioFlowMediaType" => Some(opt_string_json(self.audio_measurements.flow().media_type)),
            "audioFlowSampleRate" => Some(opt_u64_json(self.audio_measurements.flow().sample_rate)),
            "audioFlowChannelCount" => Some(opt_u64_json(self.audio_measurements.flow().channel_count)),
            "audioFlowBitrateMbps" => Some(opt_f64_json(flowmeta::audio_bitrate_mbps(&self.audio_measurements.flow()))),
            "audioFlowGroupHint" => Some(opt_string_json(self.audio_measurements.flow().grouphint)),

            // --- ANC / SCTE ---
            "ancConnectedFlowId" => Some(serde_json::json!(self.anc.flow_id())),
            "ancFrames" => Some(serde_json::json!(self.anc.counters().0)),
            "ancPackets" => Some(serde_json::json!(self.anc.counters().1)),
            "ancScteMessages" => Some(serde_json::json!(self.anc.counters().2)),
            "ancErrors" => Some(serde_json::json!(self.anc.counters().3)),
            "ancReport" => Some(serde_json::json!(self.anc.snapshot().to_string())),
            "scte35Input" => Some(serde_json::json!("")),

            // --- QC-Alarme ---
            "videoBlackDetected" => Some(serde_json::json!(self.video_measurements.qc().black)),
            "videoBlackSeconds" => Some(opt_f64_json(self.video_measurements.qc().black_seconds)),
            "videoFreezeDetected" => Some(serde_json::json!(self.video_measurements.qc().freeze)),
            "videoFreezeSeconds" => Some(opt_f64_json(self.video_measurements.qc().freeze_seconds)),
            "videoGamutAlarm" => Some(serde_json::json!(self.video_measurements.qc().gamut_alarm)),
            "videoGamutSeconds" => Some(opt_f64_json(self.video_measurements.qc().gamut_seconds)),
            "videoGamutAreaPercent" => Some(opt_f64_json(self.video_measurements.qc().gamut.map(|g| g.area_percent))),
            "videoGamutHighPercent" => Some(opt_f64_json(self.video_measurements.qc().gamut.map(|g| g.high_percent))),
            "videoGamutLowPercent" => Some(opt_f64_json(self.video_measurements.qc().gamut.map(|g| g.low_percent))),
            "videoMeanLumaPercent" => Some(opt_f64_json(self.video_measurements.qc().mean_luma_percent)),
            "videoFrameDifference" => Some(opt_f64_json(self.video_measurements.qc().frame_diff)),
            "audioSilenceDetected" => Some(serde_json::json!(self.audio_measurements.qc().silence)),
            "audioSilenceSeconds" => Some(opt_f64_json(self.audio_measurements.qc().silence_seconds)),

            // Die pro Flow identischen Zeitmessgrößen (`video…`/`audio…`)
            // werden aus EINER Tabelle bedient — s. `timing_params` im
            // Descriptor, das dieselbe Namensliste erzeugt.
            _ => timing_field(name, "video", &self.video_measurements.timing())
                .or_else(|| timing_field(name, "audio", &self.audio_measurements.timing())),
        }
    }

    fn set(&self, name: &str, value: Value) -> Result<(), SetError> {
        if name.starts_with("qc.") {
            return monitor_set(name, &value);
        }
        if name == "loudnessProfile" {
            let id = value.as_str().ok_or(SetError::Unknown)?;
            let p = loudness::PROFILES.iter().find(|p| p.id == id).ok_or(SetError::Unknown)?;
            self.audio_measurements.loud.lock().expect("lock poisoned").profile = p.id;
            return Ok(());
        }
        if name != "scte35Input" {
            return Err(SetError::ReadOnly);
        }
        let text = value.as_str().ok_or(SetError::Unknown)?;
        match omp_mediaio::scte_decode::parse_section_text(text) {
            Some(bytes) => {
                self.anc.add_scte35(&bytes, "SCTE-35 (manuell)");
                Ok(())
            }
            None => Err(SetError::Unknown),
        }
    }

    fn invoke(&self, name: &str, args: &serde_json::Map<String, Value>) -> Result<(), InvokeError> {
        if let Some(action) = name.strip_prefix("loudness.") {
            let mut st = self.audio_measurements.loud.lock().expect("lock poisoned");
            match action {
                "reset" => {
                    st.reset_requested = true;
                    st.paused = false;
                }
                "pause" => st.paused = true,
                "resume" => st.paused = false,
                _ => return Err(InvokeError::Unknown),
            }
            return Ok(());
        }
        if name != "avMarker.measure" {
            return Err(InvokeError::Unknown);
        }
        let seconds = args.get("seconds").and_then(Value::as_f64).unwrap_or(10.0).clamp(3.0, 60.0);
        let video = self.video_connected_flow_id.lock().expect("lock poisoned").clone();
        let audio = self.audio_connected_flow_id.lock().expect("lock poisoned").clone();
        {
            let mut state = self.av_marker.lock().expect("lock poisoned");
            if state.state == "läuft" {
                return Err(InvokeError::Unknown);
            }
            *state = AvMarker { state: if video.is_empty() || audio.is_empty() { "Bild und Ton verbinden" } else { "läuft" }, video_flow: video.clone(), audio_flow: audio.clone(), ..Default::default() };
            if state.state != "läuft" {
                return Ok(());
            }
        }
        let (state, domain) = (self.av_marker.clone(), self.domain.clone());
        // Eigener Thread mit eigener MXL-Instanz (wie im Normalizer), damit der Aufruf sofort zurückkehrt.
        std::thread::spawn(move || {
            let result = MxlContext::new(&domain).and_then(|ctx| {
                omp_mediaio::avmarker::measure(ctx.instance(), &video, &audio, seconds, 500.0, &std::sync::atomic::AtomicBool::new(false))
            });
            let mut state = state.lock().expect("lock poisoned");
            let measured = match result {
                Ok(m) if !m.offsets_ms.is_empty() => {
                    let mut d = m.offsets_ms;
                    d.sort_by(f64::total_cmp);
                    AvMarker { state: "gemessen", offset_ms: Some(d[d.len() / 2]), samples: d.len(), ..Default::default() }
                }
                Ok(_) => AvMarker { state: "kein Marker erkannt", ..Default::default() },
                Err(e) => {
                    eprintln!("omp-scope: avMarker.measure: {e}");
                    AvMarker { state: "Messung fehlgeschlagen", ..Default::default() }
                }
            };
            *state = AvMarker { video_flow: video, audio_flow: audio, ..measured };
        });
        Ok(())
    }

    fn extra_route(&self, method: &str, path: &str, body: &[u8]) -> Option<RawResponse> {
        // Sammel-Endpunkt für das eigene UI-Panel. Grund: dieser Node
        // hat über 50 Messparameter, und ein Panel, das sie einzeln per
        // `GET /params/<name>` durch den Orchestrator-Proxy holt,
        // erzeugt pro Sekunde über 50 HTTP-Anfragen — für eine Anzeige,
        // die ein Mensch abliest, absurd. Die Einzelparameter bleiben
        // dabei unangetastet (IS-12/IS-14-Selbstbeschreibung, Workflow-
        // Snapshots und jeder fremde Controller nutzen weiter den
        // Standardweg); dieser Endpunkt ist reine Transport-Ökonomie,
        // KEIN zweiter Wahrheitsort: er wird unten aus genau denselben
        // `descriptor()`/`get()`-Aufrufen erzeugt, kann also gar nicht
        // von den Einzelwerten abweichen.
        //
        // **Kein atomarer Schnappschuss:** jeder `get()` nimmt sein Lock
        // einzeln, zwei Werte im selben Objekt können also aus
        // Messzeitpunkten wenige Mikrosekunden auseinander stammen. Für
        // eine Ableseanzeige irrelevant; für eine spätere Messwert-
        // AUFZEICHNUNG wäre es das nicht — dann bräuchte es einen
        // gemeinsamen Schnappschuss unter einem Lock.
        if method == "GET" && path.split('?').next() == Some("/measurements") {
            let mut values = serde_json::Map::new();
            for spec in self.descriptor().parameters {
                if let Some(value) = self.get(&spec.name) {
                    values.insert(spec.name, value);
                }
            }
            return Some(RawResponse {
                status: 200,
                content_type: "application/json",
                body: serde_json::to_vec(&Value::Object(values)).unwrap_or_else(|_| b"{}".to_vec()),
            });
        }
        if method == "GET" && path.split('?').next() == Some("/loudness/history") {
            let body = serde_json::to_vec(&self.audio_measurements.loud.lock().expect("lock poisoned").json()).unwrap_or_default();
            return Some(RawResponse { status: 200, content_type: "application/json", body });
        }
        if method == "GET" && path.split('?').next() == Some("/loudness.csv") {
            let body = self.audio_measurements.loud.lock().expect("lock poisoned").csv().into_bytes();
            return Some(RawResponse { status: 200, content_type: "text/csv; charset=utf-8", body });
        }
        if method == "GET" && path.split('?').next() == Some("/anc") {
            return Some(RawResponse {
                status: 200,
                content_type: "application/json",
                body: serde_json::to_vec(&self.anc.snapshot()).unwrap_or_else(|_| b"{}".to_vec()),
            });
        }
        // Einen SCTE-35-Abschnitt von Hand prüfen: Body = Hex (auch mit Leerzeichen/0x) oder Base64.
        if method == "POST" && path.split('?').next() == Some("/scte35/decode") {
            let text = String::from_utf8_lossy(body).to_string();
            return Some(match omp_mediaio::scte_decode::parse_section_text(&text) {
                Some(bytes) => {
                    let d = self.anc.add_scte35(&bytes, "SCTE-35 (manuell)");
                    RawResponse { status: 200, content_type: "application/json", body: serde_json::to_vec(&anc::decoded_to_json(&d)).unwrap_or_default() }
                }
                None => RawResponse { status: 400, content_type: "text/plain", body: b"weder Hex noch Base64".to_vec() },
            });
        }
        if let Some((status, content_type, body)) = self.anc_connection.handle(method, path, body) {
            return Some(RawResponse { status, content_type, body });
        }
        if let Some((status, content_type, body)) = self.video_connection.handle(method, path, body) {
            return Some(RawResponse { status, content_type, body });
        }
        if let Some((status, content_type, body)) = self.audio_connection.handle(method, path, body) {
            return Some(RawResponse { status, content_type, body });
        }
        uibundle::route(method, path)
    }
}

/// Lesen der Überwachungs-Parameter (`qc.*`); `None`, wenn der Name keiner davon ist.
fn monitor_get(name: &str) -> Option<Value> {
    let rt = monitor::rt();
    let st = rt.settings.lock().expect("lock poisoned").clone();
    match name {
        "qc.profile" => return Some(serde_json::json!(st.profile)),
        "qc.line" => return Some(serde_json::json!(st.line)),
        "qc.expectedFormat" => return Some(serde_json::json!(st.expected_format)),
        "qc.status" => return Some(serde_json::json!(serde_json::to_string(&rt.status(0)).unwrap_or_default())),
        _ => {}
    }
    let rest = name.strip_prefix("qc.")?;
    let (check, field) = rest.split_once('.')?;
    if !monitor::CHECKS.contains(&check) {
        return None;
    }
    let c = st.cfg(check);
    match field {
        "enabled" => Some(serde_json::json!(c.enabled)),
        "threshold" => Some(serde_json::json!(c.threshold)),
        "holdSeconds" => Some(serde_json::json!(c.hold_seconds)),
        "severity" => Some(serde_json::json!(c.severity)),
        _ => None,
    }
}

fn monitor_set(name: &str, value: &Value) -> Result<(), SetError> {
    let rt = monitor::rt();
    let mut st = rt.settings.lock().expect("lock poisoned");
    match name {
        "qc.profile" => return st.set_profile(value.as_str().ok_or(SetError::Unknown)?).map_err(|_| SetError::Unknown),
        "qc.line" => {
            st.line = value.as_str().ok_or(SetError::Unknown)?.to_string();
            return Ok(());
        }
        "qc.expectedFormat" => {
            let text = value.as_str().ok_or(SetError::Unknown)?;
            if !text.trim().is_empty() && serde_json::from_str::<Value>(text).is_err() {
                return Err(SetError::Unknown);
            }
            st.expected_format = text.to_string();
            return Ok(());
        }
        _ => {}
    }
    let rest = name.strip_prefix("qc.").ok_or(SetError::Unknown)?;
    let (check, field) = rest.split_once('.').ok_or(SetError::Unknown)?;
    st.set_field(check, field, value).map_err(|_| SetError::Unknown)
}

fn opt_u32_json(v: Option<u32>) -> Value {
    v.map(|v| serde_json::json!(v)).unwrap_or(Value::Null)
}

fn opt_u64_json(v: Option<u64>) -> Value {
    v.map(|v| serde_json::json!(v)).unwrap_or(Value::Null)
}

fn opt_string_json(v: Option<String>) -> Value {
    v.map(|v| serde_json::json!(v)).unwrap_or(Value::Null)
}

/// Bedient `<prefix>TransportLatencyMs` & Co. aus einem
/// `TimingSnapshot`. `None` heißt hier "dieser Name gehört nicht zu
/// diesem Präfix" (der Aufrufer probiert dann das andere) — NICHT "Wert
/// fehlt"; fehlende Messwerte kommen als `Some(Value::Null)` zurück,
/// s. die `ParamStore::get`-Konvention weiter oben.
fn timing_field(name: &str, prefix: &str, snapshot: &timing::TimingSnapshot) -> Option<Value> {
    let suffix = name.strip_prefix(prefix)?;
    Some(match suffix {
        "TransportLatencyMs" => opt_f64_json(snapshot.latency_ms),
        "TransportLatencyAvgMs" => opt_f64_json(snapshot.latency_avg_ms),
        "TransportLatencyMinMs" => opt_f64_json(snapshot.latency_min_ms),
        "TransportLatencyMaxMs" => opt_f64_json(snapshot.latency_max_ms),
        "LatencyJitterMs" => opt_f64_json(snapshot.jitter_ms),
        "GrainCadenceMs" => opt_f64_json(snapshot.cadence_ms),
        "GrainCadenceNominalMs" => opt_f64_json(snapshot.nominal_cadence_ms),
        "GrainsSeen" => serde_json::json!(snapshot.grains),
        "GrainsDropped" => serde_json::json!(snapshot.dropped),
        "Discontinuities" => serde_json::json!(snapshot.discontinuities),
        _ => return None,
    })
}

/// `serde_json::json!` würde ein NaN/Infinity (z. B. -inf LUFS bei
/// digitaler Stille) mangels gültiger JSON-Zahl zu `null` verstümmeln
/// UND das für die eigentliche Absenz eines Messwerts genutzte `null`
/// wäre davon nicht mehr unterscheidbar — explizit behandelt statt
/// zufällig gleich auszusehen.
fn opt_f64_json(v: Option<f64>) -> Value {
    match v {
        Some(v) if v.is_finite() => serde_json::json!(v),
        _ => Value::Null,
    }
}

fn video_format_field(
    video_format: &Mutex<Option<video_pipeline::Event>>,
    extract: impl Fn((i32, i32, (i32, i32))) -> Value,
) -> Value {
    match video_format.lock().expect("lock poisoned").as_ref() {
        Some(video_pipeline::Event::SourceFormat { width, height, framerate }) => extract((*width, *height, *framerate)),
        _ => Value::Null,
    }
}

fn env_or(key: &str, fallback: &str) -> String {
    std::env::var(key).unwrap_or_else(|_| fallback.to_string())
}

#[tokio::main(flavor = "current_thread")]
async fn main() -> Result<(), Box<dyn std::error::Error + Send + Sync>> {
    let label = env_or("OMP_LABEL", "Scope");
    let host = env_or("OMP_HOST", "127.0.0.1");
    let port: u16 = env_or("OMP_PORT", "9360").parse()?;
    let registry_url = env_or("OMP_REGISTRY_URL", "http://127.0.0.1:8010");
    let nats_url = env_or("OMP_NATS_URL", "nats://localhost:4222");
    let domain = env_or("OMP_MXL_DOMAIN", "/dev/shm/omp-mxl");
    let preview_port: u16 = env_or("OMP_SCOPE_PREVIEW_PORT", "0").parse()?;
    let levels_port: u16 = env_or("OMP_SCOPE_LEVELS_PORT", "0").parse()?;
    let instance_id = std::env::var("OMP_INSTANCE_ID").ok();

    let video_receiver_id = omp_node_sdk::idgen::new_v4();
    let audio_receiver_id = omp_node_sdk::idgen::new_v4();

    let broadcaster = Arc::new(preview::Broadcaster::new());
    let preview_heartbeat = Arc::new(AtomicU64::new(0));
    let actual_preview_port = preview::spawn(&format!("0.0.0.0:{preview_port}"), broadcaster.clone(), preview_heartbeat.clone())?;
    let preview_url = format!("http://{host}:{actual_preview_port}/preview");

    let levels_broadcaster = Arc::new(levels::Broadcaster::new());
    let levels_heartbeat = Arc::new(AtomicU64::new(0));
    let actual_levels_port = levels::spawn(&format!("0.0.0.0:{levels_port}"), levels_broadcaster.clone(), levels_heartbeat.clone())?;
    let levels_url = format!("http://{host}:{actual_levels_port}/levels");

    // EIN `MxlContext` für den ganzen Prozess (2026-08-07-Erkenntnis aus
    // `omp-viewer::audio_meters`-Moduldoku: zwei unabhängige Pipeline-
    // Threads dürfen sich dieselbe MXL-Domain-Instanz nicht je selbst ein
    // zweites Mal öffnen).
    let mxl_context = match MxlContext::new(&domain) {
        Ok(c) => Arc::new(c),
        Err(e) => {
            eprintln!("omp-scope: MxlContext::new failed: {e}");
            return Err(e.into());
        }
    };

    let (video_tx, mut video_rx) = tokio::sync::mpsc::unbounded_channel::<video_pipeline::Event>();
    let video_shutdown = Arc::new(std::sync::atomic::AtomicBool::new(false));
    let (video_ready_tx, video_ready_rx) = tokio::sync::oneshot::channel();
    let video_heartbeat = Arc::new(AtomicU64::new(0));
    let video_heartbeat_thread = video_heartbeat.clone();
    let video_context = mxl_context.clone();
    let video_broadcaster = broadcaster.clone();
    let video_shutdown_thread = video_shutdown.clone();
    let video_measurements = video_pipeline::Measurements::default();
    let video_measurements_thread = video_measurements.clone();
    let video_measurements_alarm = video_measurements.clone();
    let video_thread = std::thread::spawn(move || {
        video_pipeline::run(
            video_context,
            video_broadcaster,
            video_tx,
            video_shutdown_thread,
            video_ready_tx,
            video_heartbeat_thread,
            video_measurements_thread,
        )
    });
    let video_handle = match video_ready_rx.await {
        Ok(Ok(h)) => h,
        Ok(Err(e)) => {
            eprintln!("omp-scope: video pipeline init failed: {e}");
            return Err(e.into());
        }
        Err(_) => return Err("video pipeline thread ended before reporting readiness".into()),
    };

    let (audio_tx, mut audio_rx) = tokio::sync::mpsc::unbounded_channel::<audio_pipeline::Event>();
    let audio_shutdown = Arc::new(std::sync::atomic::AtomicBool::new(false));
    let (audio_ready_tx, audio_ready_rx) = tokio::sync::oneshot::channel();
    let audio_heartbeat = Arc::new(AtomicU64::new(0));
    let audio_heartbeat_thread = audio_heartbeat.clone();
    let audio_context = mxl_context.clone();
    let audio_shutdown_thread = audio_shutdown.clone();
    let audio_measurements = audio_pipeline::Measurements::default();
    let audio_measurements_thread = audio_measurements.clone();
    let audio_measurements_alarm = audio_measurements.clone();
    let audio_thread = std::thread::spawn(move || {
        audio_pipeline::run(audio_context, audio_tx, audio_shutdown_thread, audio_ready_tx, audio_heartbeat_thread, audio_measurements_thread)
    });
    let audio_handle = match audio_ready_rx.await {
        Ok(Ok(h)) => h,
        Ok(Err(e)) => {
            eprintln!("omp-scope: audio pipeline init failed: {e}");
            return Err(e.into());
        }
        Err(_) => return Err("audio pipeline thread ended before reporting readiness".into()),
    };

    let video_connected_flow_id = Arc::new(Mutex::new(String::new()));
    let video_connected_label = Arc::new(Mutex::new(String::new()));
    let audio_connected_flow_id = Arc::new(Mutex::new(String::new()));
    let audio_connected_label = Arc::new(Mutex::new(String::new()));
    let video_format: Arc<Mutex<Option<video_pipeline::Event>>> = Arc::new(Mutex::new(None));
    let video_measured_fps = Arc::new(Mutex::new(0.0f64));

    tokio::spawn({
        let video_format = video_format.clone();
        let video_measured_fps = video_measured_fps.clone();
        async move {
            while let Some(event) = video_rx.recv().await {
                match event {
                    video_pipeline::Event::Error(message) => eprintln!("omp-scope: video pipeline error: {}", omp_node_sdk::errcode::tag(&message)),
                    video_pipeline::Event::MeasuredFps(fps) => *video_measured_fps.lock().expect("lock poisoned") = fps,
                    fmt @ video_pipeline::Event::SourceFormat { .. } => {
                        *video_format.lock().expect("lock poisoned") = Some(fmt);
                    }
                }
            }
        }
    });

    tokio::spawn({
        let levels_broadcaster = levels_broadcaster.clone();
        async move {
            while let Some(event) = audio_rx.recv().await {
                match event {
                    audio_pipeline::Event::LevelMeter { rms, peak } => {
                        let json = serde_json::json!({ "inputId": audio_pipeline::METER_INPUT_ID, "rms": rms, "peak": peak }).to_string();
                        levels_broadcaster.publish(&json);
                    }
                }
            }
        }
    });

    let video_connection = Arc::new(ReceiverConnection::new(
        video_receiver_id.clone(),
        VideoControl {
            registry: RegistryClient::new(registry_url.clone()),
            pipeline: video_handle.clone(),
            connected_flow_id: video_connected_flow_id.clone(),
            connected_label: video_connected_label.clone(),
        },
    ));
    let anc_receiver_id = omp_node_sdk::idgen::new_v4();
    let anc_analyzer = Arc::new(anc::AncAnalyzer::new());
    let anc_shutdown = Arc::new(std::sync::atomic::AtomicBool::new(false));
    let anc_udp_thread = match std::env::var("OMP_SCOPE_SCTE35_UDP") {
        Ok(addr) if !addr.is_empty() => match anc::spawn_scte35_udp(&addr, anc_analyzer.clone(), anc_shutdown.clone()) {
            Ok(t) => Some(t),
            Err(e) => {
                eprintln!("omp-scope: {e}");
                None
            }
        },
        _ => None,
    };
    let anc_connection = Arc::new(ReceiverConnection::new(
        anc_receiver_id.clone(),
        AncControl {
            registry: RegistryClient::new(registry_url.clone()),
            context: Arc::new(MxlContext::new(&domain)?),
            analyzer: anc_analyzer.clone(),
        },
    ));
    let audio_connection = Arc::new(ReceiverConnection::new(
        audio_receiver_id.clone(),
        AudioControl {
            registry: RegistryClient::new(registry_url.clone()),
            handle: audio_handle.clone(),
            connected_flow_id: audio_connected_flow_id.clone(),
            connected_label: audio_connected_label.clone(),
        },
    ));

    let media_ready_video = video_handle.clone();
    let media_ready_audio = audio_handle.clone();
    let media_ready_anc = anc_analyzer.clone();

    let store: Arc<dyn ParamStore> = Arc::new(ScopeStore {
        av_marker: Arc::default(),
        domain: domain.clone(),
        anc_connection,
        anc: anc_analyzer.clone(),
        preview_url,
        levels_url,
        video_connection,
        audio_connection,
        video_connected_flow_id,
        video_connected_label,
        audio_connected_flow_id,
        audio_connected_label,
        video_format,
        video_measured_fps,
        audio_handle: audio_handle.clone(),
        video_measurements,
        audio_measurements,
    });

    let handle = omp_node_sdk::start(
        NodeConfig {
            label,
            host,
            port,
            registry_url,
            nats_url,
            senders: vec![],
            receivers: vec![
                omp_node_sdk::ReceiverSpec {
                    id: Some(video_receiver_id),
                    transport: Some(TRANSPORT_MXL.to_string()),
                    media_types: Some(vec!["video/v210".to_string()]),
                    ..Default::default()
                },
                omp_node_sdk::ReceiverSpec {
                    id: Some(audio_receiver_id),
                    transport: Some(TRANSPORT_MXL.to_string()),
                    media_types: Some(vec!["audio/float32".to_string()]),
                    ..Default::default()
                },
                omp_node_sdk::ReceiverSpec {
                    id: Some(anc_receiver_id),
                    transport: Some(TRANSPORT_MXL.to_string()),
                    media_types: Some(vec!["video/smpte291".to_string()]),
                    label: Some("ANC / SCTE".to_string()),
                    ..Default::default()
                },
            ],
            instance_id,
            // "media-ready" (ARCHITECTURE.md §5 Punkt 6): bereits nützlich,
            // sobald MINDESTENS einer der beiden unabhängigen Taps ein
            // echtes Signal liefert — ein Messgerät mit nur Video ODER nur
            // Audio verbunden zeigt trotzdem sinnvolle Messwerte an.
            media_ready: omp_node_sdk::MediaReadySource::Probe(Arc::new(move || media_ready_video.media_ready() || media_ready_audio.media_ready() || media_ready_anc.flowed())),
        },
        store,
    )
    .await?;

    handle.register_worker("video-pipeline", video_heartbeat);
    handle.register_worker("audio-pipeline", audio_heartbeat);
    handle.register_worker("preview-accept", preview_heartbeat);
    handle.register_worker("levels-accept", levels_heartbeat);

    // Überwachung (106.13c): zweimal je Sekunde auswerten; Eintritt und Ende als Alarm melden.
    tokio::spawn({
        let handle = handle.clone();
        let ctx = mxl_context.clone();
        let vm = video_measurements_alarm;
        let am = audio_measurements_alarm;
        async move {
            let mut tick = tokio::time::interval(std::time::Duration::from_millis(500));
            loop {
                tick.tick().await;
                let v = vm.flow();
                let a = am.flow();
                let mut actual = serde_json::Map::new();
                if v.width.is_some() || v.grain_rate.is_some() {
                    actual.insert("video".into(), serde_json::json!({
                        "width": v.width, "height": v.height,
                        "rate": v.grain_rate.map(|(n, d)| format!("{n}/{d}")),
                    }));
                }
                if a.channel_count.is_some() || a.sample_rate.is_some() {
                    actual.insert("audio".into(), serde_json::json!({ "channels": a.channel_count, "sampleRate": a.sample_rate }));
                }
                let rt = monitor::rt();
                let line = rt.settings.lock().expect("lock poisoned").line.clone();
                for al in rt.evaluate(ctx.now_ns(), &Value::Object(actual)) {
                    let state = if al.edge == monitor::Edge::Raised { "raised" } else { "cleared" };
                    let text = if al.edge == monitor::Edge::Raised { al.text.clone() } else { format!("{} – beendet", al.text) };
                    handle.publish_alert_ex(&format!("signal-{}", al.check), state, &al.severity, &line, text).await;
                }
            }
        }
    });

    // Gleiches Muster wie `omp-viewer::main` (dort zusätzlich gegen ein
    // "Pipeline-Thread endete"-Event racend — hier bewusst vereinfacht
    // auf reines SIGINT/SIGTERM-Warten, da beide Pipeline-Threads erst
    // nach explizitem `shutdown`-Flag enden, nie von selbst).
    let _ = tokio::signal::ctrl_c().await;
    eprintln!("omp-scope: shutdown requested");
    video_shutdown.store(true, Ordering::Relaxed);
    audio_shutdown.store(true, Ordering::Relaxed);
    anc_shutdown.store(true, Ordering::Relaxed);
    if let Some(t) = anc_udp_thread {
        let _ = t.join();
    }
    let _ = video_thread.join();
    let _ = audio_thread.join();
    drop(handle);
    Ok(())
}
