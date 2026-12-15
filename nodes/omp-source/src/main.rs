//! omp-source: Test-Videoquelle → MXL (`UMSETZUNG.md` C5). Erster der drei
//! MXL-Demo-Services (`docs/decisions.md`, 2026-07-09): publiziert ein
//! wählbares GStreamer-Testbild als MXL-Flow, mehrfach instanziierbar
//! (`OMP_LABEL`/`OMP_PORT` wie beim Mock-Node). Kein Playlist-, kein
//! IS-05-Sender-Connection-Kram — reine Live-Quelle.

mod pipeline;

use std::collections::HashMap;
use std::sync::Arc;
use std::sync::Mutex;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};

use omp_mediaio::preview;
use omp_node_sdk::is04::TRANSPORT_MXL;
use omp_node_sdk::node::FlowSpec;
use omp_node_sdk::{
    Descriptor, InvokeError, LatencyInfo, LatencyRange, NodeConfig, ParamSpec,
    ParamStore, ParamType, Range, SenderSpec, SetError,
};
use pipeline::SAMPLE_RATE;
use serde_json::Value;

/// Kuratierte Teilmenge von GStreamers `videotestsrc`-Pattern-Nicknames —
/// dieselben Namen, die auch `tools/mxl-gst/testsrc.cpp`s `--pattern`
/// akzeptiert (dort 1:1 auf `videotestsrc`s `pattern`-GEnum abgebildet,
/// siehe `docs/decisions.md` 2026-07-09) — kein eigenes Namensschema.
const PATTERNS: &[&str] = &[
    "smpte",
    "snow",
    "black",
    "white",
    "red",
    "green",
    "blue",
    "ball",
    "checkers-1",
    "circular",
    "gradient",
    "colors",
];
const DEFAULT_PATTERN: &str = "smpte";

struct SourceStore {
    fps: Arc<Mutex<f64>>,
    flow_id: String,
    pattern: Arc<Mutex<String>>,
    pipeline: pipeline::PipelineHandle,
    /// Bugliste 2026-09-25 #6: volle URL des `preview::spawn()`-Servers
    /// (eigener Port) — dieselbe generische `/api/v1/nodes/{id}/stream/
    /// previewUrl`-Orchestrator-Proxy-Route wie bei `omp-viewer` holt
    /// sich diesen Wert und reicht ihn durch, kein `extra_route` hier
    /// nötig.
    preview_url: String,
}

impl ParamStore for SourceStore {
    fn descriptor(&self) -> Descriptor {
        Descriptor {
            // D8 Teil 3 (ARCHITECTURE.md §15.1 Punkt 1/2, live gefundene
            // Lücke bei der Verifikation): eine Quelle OHNE deklarierte
            // Video-Latenz macht jeden Pfad, der sie enthält, für
            // checkLatencyBudget zu "unbekannt" (§15.2 "hoch annehmen" als
            // ehrliche Ablehnung) — praktisch jeden real budgetierten
            // Workflow, da fast jeder Pfad bei einer Quelle beginnt.
            // Bewusst 0/0 statt eines Kopf-Index/Wallclock-Skew-Werts wie
            // bei omp-scaler/omp-video-mixer-me (D8 Teil 1): eine reine
            // Testquelle setzt per Definition den Ursprung selbst (ihr
            // erster geschriebener Grain IST der Origin-Index, s.
            // ARCHITECTURE.md §15.1 Punkt 4) — es gibt keinen Eingang, zu
            // dem eine zusätzliche Latenz messbar wäre.
            latency: Some(LatencyInfo {
                video: Some(LatencyRange { min_latency_frames: 0, max_latency_frames: 0 }),
                audio: None,
                data: None,
                supports_delay_compensation: false,
            }),
            parameters: vec![
                ParamSpec {
                    name: "pattern".to_string(),
                    kind: ParamType::Enum,
                    unit: None,
                    range: Some(Range::Enum {
                        values: PATTERNS.iter().map(|p| p.to_string()).collect(),
                    }),
                    readonly: false,
                },
                // Prüfsignale: Zeitstempel (Latenzmessung) und A/V-Marker (Versatzmessung).
                ParamSpec { name: "testSignalTimestamp".to_string(), kind: ParamType::Boolean, unit: None, range: None, readonly: false },
                ParamSpec { name: "testSignalLevels".to_string(), kind: ParamType::Boolean, unit: None, range: None, readonly: false },
                ParamSpec { name: "testSignalAvMarker".to_string(), kind: ParamType::Boolean, unit: None, range: None, readonly: false },
                // Prüfton: Wellenform, Grundfrequenz (Mehrkanal: Kanal k = Grundfrequenz · k) und Pegel, zur Laufzeit änderbar.
                ParamSpec {
                    name: "toneWave".to_string(),
                    kind: ParamType::Enum,
                    unit: None,
                    range: Some(Range::Enum { values: pipeline::TONE_WAVES.iter().map(|w| w.to_string()).collect() }),
                    readonly: false,
                },
                ParamSpec {
                    name: "toneFreq".to_string(),
                    kind: ParamType::Number,
                    unit: Some("Hz".to_string()),
                    range: Some(Range::Number { min: pipeline::TONE_FREQ_MIN, max: pipeline::TONE_FREQ_MAX }),
                    readonly: false,
                },
                ParamSpec {
                    name: "toneVolume".to_string(),
                    kind: ParamType::Number,
                    unit: None,
                    range: Some(Range::Number { min: 0.0, max: 1.0 }),
                    readonly: false,
                },
                ParamSpec {
                    name: "fps".to_string(),
                    kind: ParamType::Number,
                    unit: None,
                    range: None,
                    readonly: true,
                },
                ParamSpec {
                    name: "flowId".to_string(),
                    kind: ParamType::String,
                    unit: None,
                    range: None,
                    readonly: true,
                },
                // Bugliste 2026-09-25 #6: gleiches Muster/gleicher Name
                // wie `omp-viewer`s `previewUrl` — `ui/shell/node-
                // preview.ts`/das Switcher-UI-Bundle prüfen generisch auf
                // diesen Parameternamen.
                ParamSpec {
                    name: "previewUrl".to_string(),
                    kind: ParamType::String,
                    unit: None,
                    range: None,
                    readonly: true,
                },
            ],
            methods: vec![],
        }
    }

    fn get(&self, name: &str) -> Option<Value> {
        match name {
            "fps" => Some(serde_json::json!(*self.fps.lock().expect("lock poisoned"))),
            "flowId" => Some(serde_json::json!(self.flow_id)),
            "testSignalTimestamp" => Some(serde_json::json!(self.pipeline.signals.timestamp.load(Ordering::Relaxed))),
            "testSignalLevels" => Some(serde_json::json!(self.pipeline.signals.levels.load(Ordering::Relaxed))),
            "testSignalAvMarker" => Some(serde_json::json!(self.pipeline.signals.av_marker.load(Ordering::Relaxed))),
            "previewUrl" => Some(serde_json::json!(self.preview_url)),
            "toneWave" => Some(serde_json::json!(self.pipeline.tone().wave)),
            "toneFreq" => Some(serde_json::json!(self.pipeline.tone().freq)),
            "toneVolume" => Some(serde_json::json!(self.pipeline.tone().volume)),
            "pattern" => Some(serde_json::json!(
                *self.pattern.lock().expect("lock poisoned")
            )),
            _ => None,
        }
    }

    fn set(&self, name: &str, value: Value) -> Result<(), SetError> {
        if matches!(name, "testSignalTimestamp" | "testSignalAvMarker" | "testSignalLevels") {
            let Some(on) = value.as_bool() else {
                return Err(SetError::Unknown);
            };
            if name == "testSignalTimestamp" {
                self.pipeline.signals.timestamp.store(on, Ordering::Relaxed);
            } else if name == "testSignalLevels" {
                self.pipeline.signals.levels.store(on, Ordering::Relaxed);
            } else {
                self.pipeline.set_av_marker(on);
            }
            return Ok(());
        }
        match name {
            "toneWave" => {
                return match value.as_str() {
                    Some(w) if self.pipeline.set_tone_wave(w) => Ok(()),
                    _ => Err(SetError::Unknown),
                };
            }
            "toneFreq" => {
                return match value.as_f64() {
                    Some(v) if self.pipeline.set_tone_freq(v) => Ok(()),
                    _ => Err(SetError::Unknown),
                };
            }
            "toneVolume" => {
                return match value.as_f64() {
                    Some(v) if self.pipeline.set_tone_volume(v) => Ok(()),
                    _ => Err(SetError::Unknown),
                };
            }
            _ => {}
        }
        if name != "pattern" {
            return Err(SetError::Unknown);
        }
        let Some(pattern) = value.as_str() else {
            return Err(SetError::Unknown);
        };
        if !PATTERNS.contains(&pattern) {
            return Err(SetError::Unknown);
        }
        self.pipeline.set_pattern(pattern);
        *self.pattern.lock().expect("lock poisoned") = pattern.to_string();
        Ok(())
    }

    fn invoke(
        &self,
        name: &str,
        _args: &serde_json::Map<String, Value>,
    ) -> Result<(), InvokeError> {
        match name {
            _ => Err(InvokeError::Unknown),
        }
    }
}

fn env_or(key: &str, fallback: &str) -> String {
    std::env::var(key).unwrap_or_else(|_| fallback.to_string())
}

#[tokio::main(flavor = "current_thread")]
async fn main() -> Result<(), Box<dyn std::error::Error + Send + Sync>> {
    let label = env_or("OMP_LABEL", "Source");
    let host = env_or("OMP_HOST", "127.0.0.1");
    let port: u16 = env_or("OMP_PORT", "9320").parse()?;
    let registry_url = env_or("OMP_REGISTRY_URL", "http://127.0.0.1:8010");
    let nats_url = env_or("OMP_NATS_URL", "nats://localhost:4222");
    let domain = env_or("OMP_MXL_DOMAIN", "/dev/shm/omp-mxl");
    let initial_pattern = env_or("OMP_SOURCE_PATTERN", DEFAULT_PATTERN);
    // Kapitel 15 (docs/END-GOAL-FEATURES.md §15.3c, 2026-07-17):
    // Workflow-Auflösungs-Setting landet hier als OMP_WIDTH/OMP_HEIGHT
    // (orchestrator/internal/workflows/service.go runStart) — ungültige
    // oder fehlende Werte fallen ohne Fehler auf den Node-eigenen
    // Default zurück, ein Workflow ohne Settings verhält sich exakt wie
    // vor diesem Feld.
    let width: u32 = env_or("OMP_WIDTH", "")
        .parse()
        .unwrap_or(pipeline::DEFAULT_WIDTH);
    let height: u32 = env_or("OMP_HEIGHT", "")
        .parse()
        .unwrap_or(pipeline::DEFAULT_HEIGHT);
    // Nutzerwunsch 2026-07-28 (einstellbares Standard-Format je Source-
    // Instanz statt nur Breite/Höhe): OMP_FRAMERATE_NUM/OMP_FRAMERATE_DEN,
    // gesetzt vom Orchestrator aus einer Rollen-Formatwahl
    // (orchestrator/internal/workflows/service.go runStart, formats.go) —
    // gleiche "fehlt/ungültig fällt auf Node-Default zurück"-Konvention
    // wie width/height.
    let framerate_numerator: u32 = env_or("OMP_FRAMERATE_NUM", "")
        .parse()
        .unwrap_or(pipeline::FRAMERATE_NUMERATOR);
    let framerate_denominator: u32 = env_or("OMP_FRAMERATE_DEN", "")
        .parse()
        .unwrap_or(pipeline::FRAMERATE_DENOMINATOR);
    // Für GET /params/pattern nachgehalten (Contract-Check UMSETZUNG.md
    // C9 fand den Bug: `set()` änderte bisher nur die Pipeline-Property,
    // `get()` kannte "pattern" gar nicht — PATCH schien zu funktionieren,
    // ein GET danach lieferte aber 404 statt des gesetzten Werts).
    let pattern = Arc::new(Mutex::new(initial_pattern.clone()));
    // Vom Instanz-Launcher gesetzt (`UMSETZUNG.md` C8), sonst leer bei
    // manuellem Start.
    let instance_id = std::env::var("OMP_INSTANCE_ID").ok();

    // Flow-UUID == MXL-flow-id-Konvention (`UMSETZUNG.md` C4): dieselbe ID
    // geht sowohl an `MxlVideoOutput` (tatsächlicher Flow in der Domain)
    // als auch an die IS-04-Flow-Registrierung (`SenderSpec::flow`).
    let flow_id = omp_node_sdk::idgen::new_v4();
    let audio_flow_id = omp_node_sdk::idgen::new_v4();

    let (tx, mut rx) = tokio::sync::mpsc::unbounded_channel::<pipeline::Event>();
    let shutdown = Arc::new(AtomicBool::new(false));
    let (ready_tx, ready_rx) = tokio::sync::oneshot::channel();

    // Bugliste 2026-09-25 #6: eigener MJPEG-Vorschau-HTTP-Server, exakt
    // dasselbe Muster wie `omp-viewer::main` — eigener, freier Port
    // (`OMP_SOURCE_PREVIEW_PORT`, Default 0 = vom OS vergeben, dieselbe
    // Mehrfachinstanz-Überlegung wie bei anderen Node-Ports), `preview_url`
    // trägt Host+tatsächlich gebundenen Port.
    let preview_port: u16 = env_or("OMP_SOURCE_PREVIEW_PORT", "0").parse()?;
    let preview_broadcaster = Arc::new(preview::Broadcaster::new());
    let preview_heartbeat = Arc::new(AtomicU64::new(0));
    let actual_preview_port = preview::spawn(
        &format!("0.0.0.0:{preview_port}"),
        preview_broadcaster.clone(),
        preview_heartbeat.clone(),
    )?;
    let preview_url = format!("http://{host}:{actual_preview_port}/preview");

    let pipeline_config = pipeline::Config {
        domain,
        flow_id: flow_id.clone(),
        audio_flow_id: audio_flow_id.clone(),
        label: label.clone(),
        initial_pattern,
        width,
        height,
        framerate_numerator,
        framerate_denominator,
        preview_broadcaster,
        signals: Arc::new(pipeline::TestSignals {
            timestamp: AtomicBool::new(env_or("OMP_SOURCE_TIMESTAMP_STRIP", "") == "1"),
            av_marker: AtomicBool::new(env_or("OMP_SOURCE_VIDEO_MARKER", "") == "1"),
            levels: AtomicBool::new(false),
        }),
        audio_wave: Some(env_or("OMP_SOURCE_AUDIO_WAVE", "sine")).filter(|w| pipeline::TONE_WAVES.contains(&w.as_str())).unwrap_or_else(|| "sine".to_string()),
    };
    let pipeline_shutdown = shutdown.clone();
    let pipeline_heartbeat = Arc::new(AtomicU64::new(0));
    let pipeline_heartbeat_thread = pipeline_heartbeat.clone();
    let pipeline_thread = std::thread::spawn(move || {
        pipeline::run(pipeline_config, tx, pipeline_shutdown, ready_tx, pipeline_heartbeat_thread)
    });

    let fps = Arc::new(Mutex::new(0.0));

    let pipeline_handle = match ready_rx.await {
        Ok(Ok(handle)) => handle,
        Ok(Err(e)) => {
            eprintln!("omp-source: pipeline build failed: {}", omp_node_sdk::errcode::tag(&e.to_string()));
            return Err(e.into());
        }
        Err(_) => {
            eprintln!("omp-source: pipeline thread ended before reporting readiness");
            return Err("pipeline thread ended before reporting readiness".into());
        }
    };

    let media_ready_pipeline = pipeline_handle.clone();
    let video_counter = pipeline_handle.video_counter();

    let store: Arc<dyn ParamStore> = Arc::new(SourceStore {
        fps: fps.clone(),
        flow_id: flow_id.clone(),
        pattern,
        pipeline: pipeline_handle,
        preview_url,
    });

    // Kapitel 15 Teil 2 (docs/END-GOAL-FEATURES.md §15.3b, docs/decisions.md
    // Nachtrag 37): `urn:x-nmos:tag:grouphint/v1.0` gegen die echte
    // AMWA-NMOS-Parameter-Registry verifiziertes Format
    // "<group-name>:<role-in-group>" — laut Spec ein Sender-/Receiver-Tag
    // (nicht Flow/Source). `flow_id` (Highres-Flow-UUID) als Gruppenname:
    // stabil, pro Instanz eindeutig, kein zusätzlicher Bezeichner nötig.
    let highres_group_name = omp_node_sdk::group::name_or(&flow_id);

    let handle = omp_node_sdk::start(
        NodeConfig {
            label,
            host,
            port,
            registry_url,
            nats_url,
            senders: vec![
                SenderSpec {
                    transport: Some(TRANSPORT_MXL.to_string()),
                    flow: Some(FlowSpec::Video {
                        id: Some(flow_id),
                        frame_width: width,
                        frame_height: height,
                        grain_rate_numerator: framerate_numerator,
                        grain_rate_denominator: framerate_denominator,
                    }),
                    // `urn:x-omp:tags`: frei wählbare OMP-Tags (Source-Selector der Playout-Automation).
                    // `source.live` kennzeichnet diese Quelle als Live-Quelle, damit eine Playlist sie per Tag statt
                    // per Sender-ID (neu bei jedem Start) wählen kann.
                    tags: HashMap::from([
                        (
                            "urn:x-nmos:tag:grouphint/v1.0".to_string(),
                            vec![format!("{highres_group_name}:high")],
                        ),
                        ("urn:x-omp:tags".to_string(), vec!["source.live".to_string()]),
                    ]),
                    ..Default::default()
                },
                SenderSpec {
                    transport: Some(TRANSPORT_MXL.to_string()),
                    flow: Some(FlowSpec::Audio {
                        id: Some(audio_flow_id),
                        sample_rate_numerator: SAMPLE_RATE,
                        channel_count: pipeline::channels(),
                        media_type: "audio/float32".to_string(),
                        bit_depth: 32,
                        source_id: None,
                    }),
                    // Natural Group: Audio gehört zur selben Quelle wie das
                    // Highres-Video (gleicher Gruppenname, Rolle `audio`) —
                    // der Source-Selector (ui/kit) fasst so Video+Audio
                    // zusammen. Discovery-Konsumenten (Switcher/Mixer/
                    // Multiviewer/Player) werten nur Rolle `low` an
                    // Video-Sendern aus, bleiben also unberührt.
                    tags: HashMap::from([(
                        "urn:x-nmos:tag:grouphint/v1.0".to_string(),
                        vec![format!("{highres_group_name}:audio")],
                    )]),
                    ..Default::default()
                },
            ],
            receivers: vec![],
            instance_id,
            // Erster real verdrahteter Node für das "media-ready"-Signal
            // (ARCHITECTURE.md §5 Punkt 6, UMSETZUNG.md D5-prep) — echter
            // Nachweis, dass mindestens ein Video-Buffer geflossen ist
            // (`PipelineHandle::media_ready`), kein hartkodiertes `true`.
            media_ready: omp_node_sdk::MediaReadySource::Probe(Arc::new(move || {
                media_ready_pipeline.media_ready()
            })),
        },
        store,
    )
    .await?;

    // omp_node_sdk::liveness::LivenessMonitor (docs/decisions.md
    // Nachtrag 130): meldet den Pipeline-Thread zur generischen
    // Worker-Liveness-Überwachung an — `status` wird "degraded", falls
    // der Thread seit dem letzten 5s-Heartbeat-Tick nicht mehr
    // vorankam.
    handle.register_worker("pipeline", pipeline_heartbeat);
    handle.register_worker("preview-accept", preview_heartbeat);
    // Audit M7: Bildrate als Kennzahl im Health-Ereignis (Orchestrator: Health-Tab, Mittel/Minimum).
    handle.register_rate_kpi("video_fps", video_counter);

    let events = async {
        let mut logged_fps = -1.0;
        while let Some(event) = rx.recv().await {
            match event {
                pipeline::Event::Fps(measured) => {
                    *fps.lock().expect("lock poisoned") = measured;
                    // Nur Änderungen melden, sonst füllt der Messwert alle paar Sekunden das Log.
                    if (measured - logged_fps).abs() > 0.5 {
                        logged_fps = measured;
                        eprintln!("omp-source: measured video fps ~= {measured:.1}");
                    }
                }
                pipeline::Event::Error(message) => {
                    // Fehlercode [OMP-nnnn] voranstellen, wenn die Meldung einem Katalogeintrag entspricht (Kap. 72.8)
                    let message = omp_node_sdk::errcode::tag(&message);
                    eprintln!("omp-source: pipeline error: {message}");
                    handle.publish_alert(message).await;
                }
            }
        }
    };

    tokio::select! {
        _ = tokio::signal::ctrl_c() => {
            eprintln!("omp-source: shutdown requested");
        }
        _ = events => {
            eprintln!("omp-source: pipeline thread ended");
        }
    }

    shutdown.store(true, Ordering::Relaxed);
    let _ = pipeline_thread.join();

    Ok(())
}
