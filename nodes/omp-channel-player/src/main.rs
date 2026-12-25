//! omp-channel-player (Kapitel 6 Teil 6, `docs/decisions.md` neuer
//! Nachtrag): einzweigiger, Isel-freier "Kanal"-Player — gedacht als EINE
//! von zwei physischen Quellen am Video-Mixer-Crosspoint für echten
//! Crossfade (`docs/END-GOAL-FEATURES.md:1203-1211`). Genau EIN
//! Video-Sender + EIN Audio-Sender (gleicher Kontrakt wie jeder andere
//! Player-Node), `load()` ersetzt den aktuellen Inhalt sofort — kein
//! Cue/Take, keine A/B-Slots, s. `pipeline.rs`-Moduldoku für die
//! ausführliche Begründung und die Live-Diagnose, die zu diesem Node
//! führte (`omp-player`s Active-Pad-Freeze).
//!
//! **Noch NICHT in `omp-playout-automation` verdrahtet** — dieser Schritt
//! baut/verifiziert nur den Node selbst (Teil 6). Automation-Retargeting
//! auf zwei physische Kanäle ist Teil 7 (s. `docs/END-GOAL-FEATURES.md`
//! §6.5).
mod audio;
mod discovery;
#[cfg(test)]
mod leak_test;
mod pipeline;
mod tc;

use std::path::{Path, PathBuf};
use std::sync::Arc;

use omp_node_sdk::is04::RegistryClient;
use omp_node_sdk::{
    Descriptor, InvokeError, MethodArg, MethodSpec, NodeConfig, ParamSpec, ParamStore, ParamType, SenderSpec, SetError,
};
use pipeline::PipelineHandle;
use serde_json::Value;
use std::sync::Mutex;

/// S. `omp-mxf-player-direct::probe_duration_ms` — wortgleich übernommen
/// (eigener Thread + `gst_pbutils::Discoverer`, damit ein `gst::init()`
/// hier keine Kollision mit dem bereits laufenden Pipeline-Thread
/// riskiert).
fn probe_duration_ms(path: &Path) -> Option<u64> {
    let path = path.to_path_buf();
    let (tx, rx) = std::sync::mpsc::channel();
    std::thread::spawn(move || {
        let _ = gstreamer::init();
        let result = (|| -> Option<u64> {
            let uri = gstreamer::glib::filename_to_uri(&path, None).ok()?;
            let discoverer = gstreamer_pbutils::Discoverer::new(gstreamer::ClockTime::from_seconds(5)).ok()?;
            let info = discoverer.discover_uri(uri.as_str()).ok()?;
            info.duration().map(|d| d.mseconds())
        })();
        let _ = tx.send(result);
    });
    rx.recv_timeout(std::time::Duration::from_secs(8)).ok().flatten()
}

/// S. `omp-mxf-player-direct::resolve_media_path` — identische
/// Traversal-Absicherung.
fn resolve_media_path(media_dir: &Path, rel_or_abs: &str) -> Result<PathBuf, String> {
    let candidate = Path::new(rel_or_abs);
    if candidate.is_absolute() {
        return candidate.canonicalize().map_err(|e| format!("Datei {rel_or_abs:?} nicht lesbar: {e}"));
    }
    let joined = media_dir.join(rel_or_abs);
    let canonical = joined.canonicalize().map_err(|e| format!("Datei {rel_or_abs:?} (unter {media_dir:?}) nicht lesbar: {e}"))?;
    let canonical_dir = media_dir.canonicalize().map_err(|e| format!("OMP_MEDIA_DIR {media_dir:?} nicht lesbar: {e}"))?;
    if !canonical.starts_with(&canonical_dir) {
        return Err(format!("Datei {rel_or_abs:?} liegt außerhalb von OMP_MEDIA_DIR"));
    }
    Ok(canonical)
}

struct PlayerStore {
    audio: Arc<audio::AudioCtx>,
    pipeline: PipelineHandle,
    media_dir: PathBuf,
    registry: RegistryClient,
    /// Tonbetrieb (Radio): Live-Quellen ohne Bild auflösen
    audio_only: bool,
    // `discovery::discover` ist blockierend (eigener Registry-Roundtrip)
    // — im periodischen Poll-Loop statt bei jedem `GET availableSources`
    // ausgeführt, gleiches Muster wie `omp-player`.
    available_sources: Arc<Mutex<Vec<discovery::DiscoveredSource>>>,
    preview_url: Option<String>,
    /// Beliebiger Merker des letzten `load` (`tag`), beim Stoppen leer: daran erkennt eine neu gestartete Automation, was hier läuft.
    load_tag: Mutex<String>,
}

impl ParamStore for PlayerStore {
    fn descriptor(&self) -> Descriptor {
        let parameters = vec![
            ParamSpec { name: "previewUrl".to_string(), kind: ParamType::String, unit: None, range: None, readonly: true },
            ParamSpec { name: "currentLabel".to_string(), kind: ParamType::String, unit: None, range: None, readonly: true },
            ParamSpec { name: "mediaType".to_string(), kind: ParamType::String, unit: None, range: None, readonly: true },
            ParamSpec {
                name: "positionMs".to_string(),
                kind: ParamType::Number,
                unit: Some("ms".to_string()),
                range: None,
                readonly: true,
            },
            ParamSpec {
                name: "durationMs".to_string(),
                kind: ParamType::Number,
                unit: Some("ms".to_string()),
                range: None,
                readonly: true,
            },
            // Merker, den der letzte `load` mitgab (leer = keiner oder gestoppt).
            ParamSpec { name: "loadTag".to_string(), kind: ParamType::String, unit: None, range: None, readonly: true },
            // Zustand der MXL-Synchronization-Group der Live-Eingänge.
            ParamSpec { name: "syncGate".to_string(), kind: ParamType::String, unit: None, range: None, readonly: true },
            // Leselatenz des Live-Eingangs (0 = keiner).
            ParamSpec { name: "liveDelayMs".to_string(), kind: ParamType::Number, unit: Some("ms".to_string()), range: None, readonly: true },
            // JSON-Array [string] — Dateinamen direkt unter OMP_MEDIA_DIR.
            ParamSpec { name: "mediaLibrary".to_string(), kind: ParamType::String, unit: None, range: None, readonly: true },
            // JSON-Array [{senderId,label}] — Live-Kandidaten, s.
            // `discovery::discover`.
            ParamSpec { name: "availableSources".to_string(), kind: ParamType::String, unit: None, range: None, readonly: true },
            // JSON: zuletzt aufgelöster Audio-Plan (Matrizen je Zielgruppe, Ersatzregeln, Warnungen), `null` ohne Item.
            ParamSpec { name: "audioPlan".to_string(), kind: ParamType::String, unit: None, range: None, readonly: true },
            // JSON-Array [{id,label,channels}] — die Zielgruppen (je Gruppe ein Audio-Sender).
            ParamSpec { name: "audioGroups".to_string(), kind: ParamType::String, unit: None, range: None, readonly: true },
            // JSON-Array [{id,label}] — wählbare Zuordnungsvorlagen für `load(audioMapping)`.
            ParamSpec { name: "audioMappings".to_string(), kind: ParamType::String, unit: None, range: None, readonly: true },
        ];

        let methods = vec![
            MethodSpec {
                name: "load".to_string(),
                args: vec![
                    MethodArg { name: "label".to_string(), kind: ParamType::String },
                    MethodArg { name: "pattern".to_string(), kind: ParamType::String },
                    MethodArg { name: "file".to_string(), kind: ParamType::String },
                    MethodArg { name: "senderId".to_string(), kind: ParamType::String },
                    // Ton einer Live-Quelle von einem anderen Sender (z. B. dem Tonmischer zum Bildmischer).
                    MethodArg { name: "audioSenderId".to_string(), kind: ParamType::String },
                    MethodArg { name: "toneFrequency".to_string(), kind: ParamType::Number },
                    MethodArg { name: "durationMs".to_string(), kind: ParamType::Number },
                    // Kapitel 27 / P2b: "image" = `file` ist ein Standbild.
                    MethodArg { name: "mediaType".to_string(), kind: ParamType::String },
                    // ID einer Audio-Zuordnungsvorlage (s. `audioMappings`); leer = Standard.
                    MethodArg { name: "audioMapping".to_string(), kind: ParamType::String },
                    MethodArg { name: "aspect".to_string(), kind: ParamType::String },
                    MethodArg { name: "tag".to_string(), kind: ParamType::String },
                ],
            },
            // Kap. 31.5: gehaltenes Item (`load` mit `hold`) auf den TAI-Zeitpunkt `takeAt` (ns) freigeben.
            MethodSpec { name: "playAt".to_string(), args: vec![] },
            MethodSpec { name: "stop".to_string(), args: vec![] },
        ];

        Descriptor { parameters, methods, latency: None }
    }

    fn get(&self, name: &str) -> Option<Value> {
        match name {
            "previewUrl" => self.preview_url.as_ref().map(|u| serde_json::json!(u)),
            "currentLabel" => Some(serde_json::json!(self.pipeline.current_label())),
            "loadTag" => Some(serde_json::json!(*self.load_tag.lock().expect("lock poisoned"))),
            "mediaType" => Some(serde_json::json!(self.pipeline.media_type())),
            "syncGate" => Some(serde_json::json!(self.pipeline.sync_gate())),
            "liveDelayMs" => Some(serde_json::json!(self.pipeline.live_delay_ms())),
            "positionMs" => Some(serde_json::json!(self.pipeline.position_ms() as f64)),
            "durationMs" => Some(serde_json::json!(self.pipeline.duration_ms() as f64)),
            "audioPlan" => Some(self.pipeline.audio_plan_json()),
            "audioGroups" => Some(serde_json::json!(
                self.audio.groups.iter().map(|g| serde_json::json!({"id": g.id, "label": g.label, "channels": g.channels})).collect::<Vec<_>>()
            )),
            "audioMappings" => Some(serde_json::json!(
                self.audio.current().mappings.iter().map(|m| serde_json::json!({"id": m.id, "label": m.label})).collect::<Vec<_>>()
            )),
            "mediaLibrary" => {
                let mut files: Vec<String> = std::fs::read_dir(&self.media_dir)
                    .into_iter()
                    .flatten()
                    .filter_map(|entry| entry.ok())
                    .filter(|entry| entry.file_type().map(|t| t.is_file()).unwrap_or(false))
                    .filter_map(|entry| entry.file_name().into_string().ok())
                    .collect();
                files.sort();
                Some(serde_json::json!(files))
            }
            "availableSources" => {
                let sources = self.available_sources.lock().expect("lock poisoned");
                Some(serde_json::json!(
                    sources.iter().map(|s| serde_json::json!({"senderId": s.sender_id, "label": s.label})).collect::<Vec<_>>()
                ))
            }
            _ => None,
        }
    }

    fn set(&self, _name: &str, _value: Value) -> Result<(), SetError> {
        Err(SetError::ReadOnly)
    }

    fn invoke(&self, name: &str, args: &serde_json::Map<String, Value>) -> Result<(), InvokeError> {
        let result = self.invoke_inner(name, args);
        if result.is_ok() && matches!(name, "load" | "stop") {
            *self.load_tag.lock().expect("lock poisoned") = args.get("tag").and_then(Value::as_str).filter(|_| name == "load").unwrap_or("").to_string();
        }
        result
    }
}

impl PlayerStore {
    fn invoke_inner(&self, name: &str, args: &serde_json::Map<String, Value>) -> Result<(), InvokeError> {
        match name {
            "load" => {
                let label = args.get("label").and_then(Value::as_str).unwrap_or("Item").to_string();
                let duration_ms_arg = args.get("durationMs").and_then(Value::as_f64).map(|v| v as i64);
                let audio_mapping = args.get("audioMapping").and_then(Value::as_str).filter(|s| !s.is_empty()).map(str::to_string);

                // Precedence senderId > file > pattern — deckungsgleich mit
                // `omp-player::invoke("append")`.
                if let Some(sender_id) = args.get("senderId").and_then(Value::as_str).filter(|s| !s.is_empty()) {
                    let (video_flow_id, audio_flow_id) = discovery::resolve(&self.registry, sender_id, !self.audio_only)
                        .ok_or_else(|| InvokeError::Message(format!("Live-Quelle {sender_id} nicht gefunden oder ohne Bild/Ton")))?;
                    let audio_flow_id = match args.get("audioSenderId").and_then(Value::as_str).filter(|s| !s.is_empty()) {
                        Some(a) => discovery::resolve(&self.registry, a, false)
                            .ok_or_else(|| InvokeError::Message(format!("Tonquelle {a} nicht gefunden")))?
                            .1,
                        None => audio_flow_id,
                    };
                    return self.pipeline.load(pipeline::Item {
                        label,
                        source: pipeline::ItemSource::Live { video_flow_id, audio_flow_id },
                        duration_hint_ms: None,
                        audio_mapping: audio_mapping.clone(),
                        timing: Default::default(),
                        aspect: Default::default(),
                    }).map_err(InvokeError::Message);
                }
                if let Some(file) = args.get("file").and_then(Value::as_str).filter(|s| !s.is_empty()) {
                    let abs = resolve_media_path(&self.media_dir, file).map_err(|e| InvokeError::Message(format!("Datei „{file}\u{201c} nicht lesbar: {e}")))?;
                    // Kapitel 27 / P2b: Standbild nur auf ausdrücklichen Wunsch
                    // (`mediaType=image`), keine Erkennung an der Dateiendung.
                    if args.get("mediaType").and_then(Value::as_str) == Some("image") {
                        return self.pipeline.load(pipeline::Item {
                            label,
                            source: pipeline::ItemSource::Image { path: abs.to_string_lossy().to_string() },
                            duration_hint_ms: duration_ms_arg,
                            audio_mapping: audio_mapping.clone(),
                            timing: pipeline::Timing { hold: args.get("hold").and_then(Value::as_bool).unwrap_or(false), ..Default::default() },
                    aspect: Default::default(),
                        }).map_err(InvokeError::Message);
                    }
                    let duration_hint_ms = duration_ms_arg.or_else(|| probe_duration_ms(&abs).map(|ms| ms as i64));
                    return self.pipeline.load(pipeline::Item {
                        label,
                        source: pipeline::ItemSource::File { path: abs.to_string_lossy().to_string() },
                        duration_hint_ms,
                        audio_mapping: audio_mapping.clone(),
                        // Kap. 31.5: `hold` hält nach dem Preroll bis `playAt`; `somMs`/`eomMs` = Start-/Endmarke.
                        timing: pipeline::Timing {
                            hold: args.get("hold").and_then(Value::as_bool).unwrap_or(false),
                            som_ms: args.get("somMs").and_then(Value::as_f64).filter(|v| *v > 0.0).map(|v| v as u64),
                            eom_ms: args.get("eomMs").and_then(Value::as_f64).filter(|v| *v > 0.0).map(|v| v as u64),
                        },
                        // Seitenverhältnis: "" | fit (Balken) | stretch | zoom.
                        aspect: pipeline::Aspect::parse(args.get("aspect").and_then(Value::as_str).unwrap_or(""))
                            .ok_or_else(|| InvokeError::Message("aspect unbekannt (fit | stretch | zoom)".to_string()))?,
                    }).map_err(InvokeError::Message);
                }
                let pattern = args.get("pattern").and_then(Value::as_str).unwrap_or(pipeline::EMPTY_PATTERN).to_string();
                let tone_freq = args.get("toneFrequency").and_then(Value::as_f64).unwrap_or(0.0);
                self.pipeline.load(pipeline::Item {
                    label,
                    source: pipeline::ItemSource::TestPattern { pattern, tone_freq },
                    duration_hint_ms: duration_ms_arg,
                    audio_mapping,
                    timing: pipeline::Timing { hold: args.get("hold").and_then(Value::as_bool).unwrap_or(false), ..Default::default() },
                    aspect: Default::default(),
                }).map_err(InvokeError::Message)
            }
            "playAt" => {
                let at = args.get("takeAt").and_then(Value::as_u64).unwrap_or(0);
                self.pipeline.play_at(at);
                Ok(())
            }
            "stop" => {
                self.pipeline.load(pipeline::empty_item()).map_err(InvokeError::Message)
            }
            _ => Err(InvokeError::Unknown),
        }
    }
}

fn env_or(key: &str, fallback: &str) -> String {
    std::env::var(key).unwrap_or_else(|_| fallback.to_string())
}

#[tokio::main(flavor = "current_thread")]
async fn main() -> Result<(), Box<dyn std::error::Error + Send + Sync>> {
    let label = env_or("OMP_LABEL", "Channel Player");
    let host = env_or("OMP_HOST", "127.0.0.1");
    let port: u16 = env_or("OMP_PORT", "0").parse()?;
    let registry_url = env_or("OMP_REGISTRY_URL", "http://127.0.0.1:8010");
    let nats_url = env_or("OMP_NATS_URL", "nats://localhost:4222");
    let domain = env_or("OMP_MXL_DOMAIN", "/dev/shm/omp-mxl");
    let instance_id = std::env::var("OMP_INSTANCE_ID").ok();
    let width: u32 = env_or("OMP_WIDTH", "").parse().unwrap_or(pipeline::DEFAULT_WIDTH);
    let height: u32 = env_or("OMP_HEIGHT", "").parse().unwrap_or(pipeline::DEFAULT_HEIGHT);
    let media_dir = PathBuf::from(env_or("OMP_MEDIA_DIR", "data/media"));
    // Radio (Kapitel 89, RA1): `OMP_AUDIO_ONLY=1` = Tonbetrieb ohne Bild-Sender, ohne Zeitcode-Ausgang
    let audio_only = matches!(env_or("OMP_AUDIO_ONLY", "").as_str(), "1" | "true");

    let video_flow_id = omp_node_sdk::idgen::new_v4();
    let orchestrator_url = env_or("OMP_ORCHESTRATOR_URL", "http://localhost:8000");
    let launch_secret = std::env::var("OMP_LAUNCH_SECRET").unwrap_or_default();
    let audio_settings = audio::load_settings(&orchestrator_url, instance_id.as_deref(), &launch_secret);
    let audio_ctx = Arc::new(audio::AudioCtx::new(audio_settings, omp_node_sdk::idgen::new_v4));
    // Regeln/Zuordnungen im Betrieb nachladen (Änderungen im Editor „Audio-Ausgabe“ wirken beim nächsten Cue, ohne Neustart).
    {
        let ctx = audio_ctx.clone();
        let (url, iid, secret) = (orchestrator_url.clone(), instance_id.clone(), launch_secret.clone());
        std::thread::spawn(move || loop {
            std::thread::sleep(std::time::Duration::from_secs(10));
            if let Ok(fresh) = omp_audio_rules::client::fetch_settings(&url, iid.as_deref(), &secret)
                && ctx.refresh(fresh)
            {
                eprintln!("omp-channel-player: Audio-Regeln/Zuordnungen neu geladen");
            }
        });
    }
    let own_video_sender_id = omp_node_sdk::idgen::new_v4();
    let natural_group = omp_node_sdk::group::name_or(&video_flow_id);

    let (tx, mut rx) = tokio::sync::mpsc::unbounded_channel::<pipeline::Event>();
    let (ready_tx, ready_rx) = tokio::sync::oneshot::channel();

    let tc_frame = Arc::new(tc::TcSource::new());
    // Vorschaubild (wie `omp-source`): eigener HTTP-Server mit freiem Port, Adresse als `previewUrl`.
    let (preview_broadcaster, preview_url) = if audio_only {
        (None, None)
    } else {
        let broadcaster = Arc::new(omp_mediaio::preview::Broadcaster::new());
        let port = omp_mediaio::preview::spawn("0.0.0.0:0", broadcaster.clone(), Default::default())?;
        (Some(broadcaster), Some(format!("http://{host}:{port}/preview")))
    };
    let pipeline_config = pipeline::Config {
        preview: preview_broadcaster,
        domain: domain.clone(),
        video_flow_id: video_flow_id.clone(),
        audio: audio_ctx.clone(),
        label: label.clone(),
        audio_only,
        width,
        height,
        tc_frame: tc_frame.clone(),
    };
    let pipeline_thread = std::thread::spawn(move || pipeline::run(pipeline_config, tx, ready_tx));

    let pipeline_handle: PipelineHandle = match ready_rx.await {
        Ok(Ok(handle)) => handle,
        Ok(Err(e)) => {
            eprintln!("omp-channel-player: pipeline init failed: {e}");
            return Err(e.into());
        }
        Err(_) => {
            eprintln!("omp-channel-player: pipeline thread ended before reporting readiness");
            return Err("pipeline thread ended before reporting readiness".into());
        }
    };

    let mut senders = if audio_only { vec![] } else { vec![
        SenderSpec {
            id: Some(own_video_sender_id.clone()),
            transport: Some(omp_node_sdk::is04::TRANSPORT_MXL.to_string()),
            flow: Some(omp_node_sdk::node::FlowSpec::Video {
                id: Some(video_flow_id),
                frame_width: width,
                frame_height: height,
                grain_rate_numerator: pipeline::framerate().0,
                grain_rate_denominator: pipeline::framerate().1,
            }),
            label: Some(format!("{label} Sender")),
            // Natural Group (NMOS grouphint "<Gruppe>:<Rolle>"): Video und alle Audio-Gruppen dieses Players
            // gehören zur selben Quelle — der Quellen-Selektor und der Audiomischer (Audio folgt Video) fassen
            // sie so zusammen. Wie bei `omp-source`; der Gruppenname ist die Video-Flow-ID.
            tags: std::collections::HashMap::from([("urn:x-nmos:tag:grouphint/v1.0".to_string(), vec![format!("{natural_group}:high")])]),
            ..Default::default()
        },
    ] };
    // Zeitcode-Ausgang (ST 12-2) der Medienposition: MXL-Daten-Flow, ein Grain je Bild
    let tc_shutdown = Arc::new(std::sync::atomic::AtomicBool::new(false));
    let tc_flow_id = omp_node_sdk::idgen::new_v4();
    let tc_ctx = if audio_only { Err("Tonbetrieb".to_string()) } else { omp_mediaio::mxl::MxlContext::new(&domain).map(Arc::new).map_err(|e| e.to_string()) };
    match tc_ctx {
        Ok(ctx) => match omp_mediaio::mxl::MxlDataOutput::new(ctx, &tc_flow_id, &format!("{label} Zeitcode"), &label, pipeline::framerate().0, pipeline::framerate().1) {
            Ok(out) => {
                let out = Arc::new(out);
                tc_frame.attach(out.clone());
                tc::spawn(out, tc_frame.clone(), tc_shutdown.clone());
                senders.push(SenderSpec {
                    transport: Some(omp_node_sdk::is04::TRANSPORT_MXL.to_string()),
                    flow: Some(omp_node_sdk::node::FlowSpec::Data {
                        id: Some(tc_flow_id),
                        grain_rate_numerator: pipeline::framerate().0,
                        grain_rate_denominator: pipeline::framerate().1,
                        did_sdid: vec![(omp_mediaio::anc::DID_ATC, omp_mediaio::anc::SDID_ATC)],
                    }),
                    label: Some(format!("{label} Zeitcode (ANC)")),
                    ..Default::default()
                });
            }
            Err(e) => eprintln!("omp-channel-player: Zeitcode-Ausgang aus — {e}"),
        },
        Err(_) if audio_only => {}
        Err(e) => eprintln!("omp-channel-player: Zeitcode-Ausgang aus — {e}"),
    }

    // Ein Audio-Sender je Zielgruppe; der erste behält das bisherige Label "<Node> Audio".
    for (i, g) in audio_ctx.groups.iter().enumerate() {
        // Die Quell-Tags des Orchestrators heißen `domain.name` (`role.pt`); die Engine-Tags `role:pt` werden so
        // umgeschrieben, Tags ohne Domain (z. B. `bitexact`) sind dort ungültig und entfallen.
        let tags: Vec<String> = audio_ctx.settings.output_profile.groups[i]
            .tags
            .iter()
            .map(|t| t.to_ascii_lowercase().replacen(':', ".", 1))
            .filter(|t| t.contains('.'))
            .collect();
        let mut sender = SenderSpec {
            transport: Some(omp_node_sdk::is04::TRANSPORT_MXL.to_string()),
            flow: Some(omp_node_sdk::node::FlowSpec::Audio {
                id: Some(g.flow_id.clone()),
                sample_rate_numerator: pipeline::SAMPLE_RATE,
                channel_count: g.channels,
                media_type: "audio/float32".to_string(),
                bit_depth: 32,
                source_id: None,
            }),
            label: Some(if i == 0 { format!("{label} Audio") } else { format!("{label} Audio {}", g.label) }),
            ..Default::default()
        };
        if !tags.is_empty() {
            sender.tags.insert("urn:x-omp:tags".to_string(), tags);
        }
        // Erste Gruppe = Programmton → Rolle `audio` (Konvention aller Quellen); die übrigen `audio-<id>`.
        let role = if i == 0 { "audio".to_string() } else { format!("audio-{}", g.id) };
        sender.tags.insert("urn:x-nmos:tag:grouphint/v1.0".to_string(), vec![format!("{natural_group}:{role}")]);
        senders.push(sender);
    }

    let available_sources = Arc::new(Mutex::new(Vec::new()));
    let store: Arc<dyn ParamStore> = Arc::new(PlayerStore {
        audio: audio_ctx.clone(),
        pipeline: pipeline_handle.clone(),
        media_dir,
        registry: RegistryClient::new(registry_url.clone()),
        audio_only,
        available_sources: available_sources.clone(),
        preview_url,
        load_tag: Mutex::default(),
    });

    let media_ready_pipeline = pipeline_handle.clone();
    let handle = omp_node_sdk::start(
        NodeConfig {
            label,
            host,
            port,
            registry_url: registry_url.clone(),
            nats_url,
            senders,
            receivers: vec![],
            instance_id,
            media_ready: omp_node_sdk::MediaReadySource::Probe(Arc::new(move || media_ready_pipeline.media_ready())),
        },
        store,
    )
    .await?;

    let discovery = discovery::discovery_loop(registry_url, own_video_sender_id, if audio_only { omp_node_sdk::is04::FORMAT_AUDIO } else { omp_node_sdk::is04::FORMAT_VIDEO }, available_sources);

    let events = async {
        while let Some(event) = rx.recv().await {
            match event {
                pipeline::Event::Error(message) => {
                    // Fehlercode [OMP-nnnn] voranstellen, wenn die Meldung einem Katalogeintrag entspricht (Kap. 72.8)
                    let message = omp_node_sdk::errcode::tag(&message);
                    eprintln!("omp-channel-player: pipeline error: {message}");
                    handle.publish_alert(message).await;
                }
            }
        }
    };

    tokio::select! {
        _ = tokio::signal::ctrl_c() => {
            eprintln!("omp-channel-player: shutdown requested");
        }
        _ = events => {
            eprintln!("omp-channel-player: pipeline thread ended");
        }
        _ = discovery => {
            eprintln!("omp-channel-player: discovery loop ended");
        }
    }

    tc_shutdown.store(true, std::sync::atomic::Ordering::Relaxed);
    drop(pipeline_thread);
    Ok(())
}
