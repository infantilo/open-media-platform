# Third-party notices

OpenMediaPlatform itself is licensed under the Apache License 2.0 (`LICENSE`). The components below are **not part
of this repository's source**; they are fetched at install/build time or loaded at run time and keep their own licenses.

## avvideofilter (optional GStreamer plugin)

| | |
|---|---|
| What | GStreamer element `avvideofilter`: applies a libavfilter graph (here: FFmpeg's `framerate` filter) — used for the frame-rate conversion mode **blend** (`OMP_FRAMERATE_CONVERSION=blend`, currently in `omp-scaler`) |
| Author | **emcodem** — <https://github.com/emcodem/avvideofilter> |
| License | LGPL-2.1-or-later (plugin and the bundled FFmpeg); license texts ship inside the release archive (`COPYING`, `avvideofilter-ffmpeg/`) and are installed with it |
| Version used | pinned in `deploy/dev/avvideofilter.version` (release archive, SHA256-verified by `deploy/dev/install-avvideofilter.sh`) |
| How it is used | Not linked into OMP. Loaded at run time through GStreamer if present; without it OMP falls back to `videorate`. Installed by `./install.sh --media`, by `deploy/dev/install-avvideofilter.sh`, or from the offline package (`docs/betrieb/OFFLINE-INSTALLATION.md`) |
| Credit | The plugin, its FFmpeg integration and the first integration into PIPELINE CONTROLLER (pipeline-controller issue #2) are emcodem's work; OMP reuses the plugin and the idea of the optional, fall-back-safe `blend` mode |

## Pigo (face detection in `omp-vfa-vision`)

| | |
|---|---|
| Project | [github.com/esimov/pigo](https://github.com/esimov/pigo) (Endre Simo), MIT License |
| Use | Pure-Go Pico cascade classifier (library) and the pre-trained `facefinder` cascade, embedded in the binary (`nodes/omp-vfa-vision/cascade/facefinder`); the test image `testdata/sample.jpg` is the library's own sample |

## MXL and libfabric

Vendored under `third_party/` at build time by `deploy/dev/install-mxl.sh` (never committed); upstream licenses apply
(see the respective source trees).

## Person detection in `omp-virtual-studio` (selfie segmenter model)

| | |
|---|---|
| Model | **MediaPipe Selfie Segmentation, landscape** (`selfie_segmenter_landscape.tflite`, 250,177 bytes, SHA-256 `490e9ea734313e0de10fa0cd9e3c6133e36ea4db2b7a49bde9ef019f72796b8e`) — Google, Apache License 2.0; <https://huggingface.co/litert-community/MediaPipe-ImageSegmenter-Selfie-Landscape>, revision `f04c07a5598479d0b03c796c0806329e9fab4082` |
| How it is used | Read at runtime as an unmodified data file by the node's own small interpreter; no third-party inference library is linked. Fetched by `deploy/virtual-studio/fetch-model.sh` (never committed), included in the offline package |
| Obligation | Apache-2.0 requires the license text to accompany copies: same text as `LICENSE` in this repository |
| Note | "MediaPipe" and "Google" are names of the model's authors; OMP implies no endorsement |

## Clear speech in `omp-dialog-clarity` (DeepFilterNet 3)

| | |
|---|---|
| Code | Runtime part of **DeepFilterNet** (`libDF`), Hendrik Schröter, MIT or Apache-2.0, vendored with licence files in `nodes/omp-deep-filter` (`HERKUNFT.md` lists the changes); inference library **tract** (MIT or Apache-2.0) |
| Model | `DeepFilterNet3_onnx.tar.gz`, 7,983,136 bytes, SHA-256 `c94d91f70911001c946e0fabb4aa9adc37045f45a03b56008cb0c8244cb63616`, same repository and licences, revision `7b14b895fe7fc42cab72b4a4c1e49c982bd6404b` |
| How it is used | Separate process `omp-dialog-worker`, unmodified model file fetched by `deploy/dialog-clarity/fetch-model.sh` (never committed), included in the offline package |
| Note | Training data of the model are recordings under mixed licences; whether that implies duties for the weights is legally unclarified |

## Speech recognition in `omp-subtitle-asr` (whisper.cpp and Whisper models)

| | |
|---|---|
| Engine | **whisper.cpp** / ggml — <https://github.com/ggml-org/whisper.cpp>, Copyright (c) 2023-2026 The ggml authors, MIT License |
| Models | **Whisper** model weights (`ggml-small.bin`, `ggml-base.bin`, converted for whisper.cpp) — <https://github.com/openai/whisper>, Copyright (c) 2022 OpenAI, released under the MIT License (code and model weights) |
| How it is used | The engine runs as a separate process (`whisper-server`) inside the node and is reached over local HTTP; it is not linked into OMP. Engine binary, libraries and models are fetched at build time by `tools/asr-engine/install.sh` (never committed) and shipped inside the node's container image |
| Obligation | MIT requires the copyright and permission notice to accompany copies: the image carries both license texts under `/usr/share/licenses/omp-subtitle-asr/` (source: `deploy/subtitle-asr/licenses/`) |
| Note | "Whisper" and "OpenAI" are names of the model's authors; OMP uses no logo and implies no endorsement |

## Speaker detection for subtitle files (chapter 77, optional, operator-installed)

| | |
|---|---|
| Runtime | **sherpa-onnx** — <https://github.com/k2-fsa/sherpa-onnx>, Apache License 2.0; downloaded by `tools/asr-engine/install-diarization.sh` into `data/asr-engine/diarization` (never committed, not part of the container image) |
| Segmentation model | **pyannote-segmentation-3-0** (ONNX export), MIT License (CNRS), license text verified in the downloaded archive |
| Embedding model | **3D-Speaker CAM++** (speaker embedding). **License not verified** — the upstream project states that each model has its own license. Check it before commercial use; alternative embedding models can be set in the script |
| Not used | WhisperX (BSD-2-Clause) and pyannote.audio (MIT) are not used; the pyannote "community-1" pipeline is gated on Hugging Face and cannot be redistributed. Reverb diarization models are non-commercial and are not used |

## Capture hardware, network cards and their vendor software (chapter 76)

OMP **contains, links and ships none of the software below**. Every item is installed by the operator from the vendor,
under the operator's own agreement with the vendor, and is only reached at run time through GStreamer plugins that are
discovered on the host (`gst-inspect`) or through files the operator provides. Without them OMP falls back to its
standard path or stops the affected instance with a clear message.

| Product | Relationship | Operator's obligation |
|---|---|---|
| **Intel Media Transport Library** (`mtl_st20p_tx/rx`) | open-source plugin (BSD-3-Clause upstream), not included | install it yourself; keep upstream's licence notices with any copy you distribute |
| **AJA** NTV2 / GStreamer `aja` plugin | vendor SDK and plugin, not included | install from the vendor; follow the vendor's licence |
| **Matrox** SDK | proprietary SDK, not included; OMP has no Matrox code and no Matrox plugin — a plugin built by the operator on the Matrox SDK can be attached via `OMP_CARD_ELEMENTS` | the operator's SDK agreement governs building and using such a plugin |
| **Magewell** Pro Capture / USB Capture drivers, **Elgato** Cam Link | vendor drivers expose standard V4L2/ALSA; OMP uses only those kernel interfaces | install the vendor driver under its licence |
| **NVIDIA Mellanox / Intel** network cards | detected from `/sys` (driver name, link, PTP clock); no vendor code | none |

Product and company names (AJA, Elgato, Intel, Magewell, Matrox, Mellanox, NVIDIA, Blackmagic Design,
DeckLink) are trademarks of their respective owners. They are used only to say which hardware OMP can work with
(nominative use); OMP is not affiliated with, endorsed by or certified by any of them, and the interoperability
statements in the documentation are not vendor certifications. Hardware-dependent paths are marked "not verified on
hardware" until they have been run on the real device.

This file is a technical inventory, not legal advice. Before commercial distribution, have the vendor agreements
reviewed by counsel.

## Audio plugins (`omp-plugin-host`, chapter 139)

The host implements three plugin interfaces:

- **CLAP** (https://github.com/free-audio/clap, MIT) through the Rust crate `clap-sys` (MIT OR Apache-2.0).
- **LV2** (https://lv2plug.in, ISC) through the system library `lilv` (ISC), loaded at run time; not linked at build time.
- **VST3** through the Rust crate `vst3` (MIT OR Apache-2.0), generated from the VST 3 interface headers, which Steinberg
  publishes under the MIT licence since SDK 3.8. VST is a registered trademark of Steinberg Media Technologies GmbH.

`bubblewrap` (LGPL-2.0-or-later) is called as an external program. No third-party plugins are shipped; each plugin file has
its own licence, which the operator has to check before approving it.

## Container images, system packages

NATS, NMOS registry, etcd, PostgreSQL/Patroni, Caddy, step-ca, SeaweedFS (S3), GStreamer, FFmpeg, Podman and the other system
packages are pulled from their upstream sources (or shipped unmodified in the offline package) under their own licenses.

## MCP Go SDK (only in `omp-mcp`, the AI access server)

| | |
|---|---|
| Project | [github.com/modelcontextprotocol/go-sdk](https://github.com/modelcontextprotocol/go-sdk) v1.9.1 |
| License | Transition from MIT to Apache-2.0: new contributions Apache-2.0, older contributions without relicensing consent MIT (see the project's `LICENSE`) |
| Use | Linked into the separate program `omp-mcp` (module `mcp/`) only; the orchestrator does not depend on it |
| Transitive | `google/jsonschema-go`, `segmentio/encoding`, `segmentio/asm` (MIT); `yosida95/uritemplate`, `golang.org/x/{oauth2,sync,sys,time}` (BSD-3-Clause) |
