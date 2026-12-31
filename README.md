# OpenMediaPlatform

[![AMWA NMOS](https://img.shields.io/badge/AMWA%20NMOS-IS--04%20v1.3-1f6feb)](https://specs.amwa.tv/is-04/) [![AMWA NMOS](https://img.shields.io/badge/AMWA%20NMOS-IS--05%20v1.1%20%2B%20v1.2.0-1f6feb)](https://specs.amwa.tv/is-05/) [![AMWA NMOS](https://img.shields.io/badge/AMWA%20NMOS-IS--08-1f6feb)](https://specs.amwa.tv/is-08/) [![AMWA NMOS](https://img.shields.io/badge/AMWA%20NMOS-IS--10-1f6feb)](https://specs.amwa.tv/is-10/) [![AMWA NMOS](https://img.shields.io/badge/AMWA%20NMOS-IS--12-1f6feb)](https://specs.amwa.tv/is-12/) [![AMWA NMOS](https://img.shields.io/badge/AMWA%20NMOS-IS--14-1f6feb)](https://specs.amwa.tv/is-14/) [![AMWA NMOS](https://img.shields.io/badge/AMWA%20NMOS-MS--05--02-1f6feb)](https://specs.amwa.tv/ms-05-02/) [![AMWA NMOS](https://img.shields.io/badge/AMWA%20NMOS-BCP--003--01-1f6feb)](https://specs.amwa.tv/bcp-003-01/) [![AMWA NMOS](https://img.shields.io/badge/AMWA%20NMOS-BCP--008-1f6feb)](https://specs.amwa.tv/bcp-008-01/) [![AMWA NMOS](https://img.shields.io/badge/AMWA%20NMOS-BCP--002--01-1f6feb)](https://specs.amwa.tv/bcp-002-01/) [![AMWA NMOS](https://img.shields.io/badge/AMWA%20NMOS-BCP--003--02-1f6feb)](https://specs.amwa.tv/bcp-003-02/) [![AMWA NMOS](https://img.shields.io/badge/AMWA%20NMOS-BCP--007--03%20(MXL)-1f6feb)](https://specs.amwa.tv/bcp-007-03/) [![CI](https://img.shields.io/badge/AMWA%20conformance-verified%20in%20CI-2ea043)](.github/workflows/ci.yml) [![SMPTE](https://img.shields.io/badge/SMPTE-ST%202110--20%2F30-6e40c9)](https://www.smpte.org/standards) [![AES67](https://img.shields.io/badge/AES67-interoperable-6e40c9)](https://en.wikipedia.org/wiki/AES67) [![EBU](https://img.shields.io/badge/EBU-R37%20%2B%20R128%2FBS.1770-6e40c9)](https://tech.ebu.ch/loudness)

> **Standards-first:** built directly on AMWA NMOS — IS-04 v1.3 for
> discovery/registration, **IS-05 v1.1 and the current v1.2.0 release
> served side by side** (wire-compatible, same handlers) for connection
> management, self-describing nodes (own descriptor, also served as an NMOS Control Framework model over IS-12 v1.0.1 and IS-14 v1.0.0), BCP-008-01/02
> for real receiver/sender health status (link, sync, connection/
> transmission, stream/essence) on the network-facing nodes, and
> **BCP-007-03** for standardized IS-05 connection management of MXL
> flows (`urn:x-nmos:transport:mxl`, real `mxl_domain_id`/`mxl_flow_id`
> transport parameters, not a proprietary transport string).
> The official AMWA NMOS Testing Tool runs in CI against the registry and
> the Go test node (IS-05-01: 62 passing checks on both API versions).
> The Rust media nodes were checked by hand on 25 December 2026 (source
> and viewer, IS-05-01 and BCP-007-03-01, no failures; a local stand-in
> served their IS-04 Node API from the registry). That run is not in CI.

![OpenMediaPlatform Hero](docs/hero.png)

## An Open-Source Orchestrator for Broadcast – A Current Status

**The product is the orchestrator, not the set of nodes.** It is meant to run media functions from anyone: your own
microservices, community projects, or services from commercial vendors. The project does not aim to supply every mixer,
converter or colour corrector itself. The `omp-*` nodes in this repository are reference implementations: they show what
the orchestrator can coordinate end to end and give you something that works out of the box, and each one can be
replaced. A function joins either by implementing the NMOS-based node contract
([tutorial](docs/entwicklung/NODE-TUTORIAL.md), [add your own function](docs/funktionen/ADD-YOUR-OWN-FUNCTION.md)) or,
if it already is its own NMOS/MXL container, through a catalog entry
([tested with independent projects](#interoperability-with-independent-projects)). No commercial vendor's service has
been tested so far.

**The nodes here need no GPU, on purpose.** They run on the CPU, so they are easy to scale out and can run on ordinary
servers and cloud instances. That is a choice about these reference nodes, not a limit of the platform: a microservice
that uses a GPU can be connected like any other function. A catalog entry can ask for a GPU (`"gpu": "nvidia"` or
`"dri"`), on the orchestrator machine and on remote hosts; NVIDIA has not been tried on real hardware.

Most engineering effort therefore goes into the orchestrator: discovery and routing, placement and multi-host operation,
high availability (Raft cluster, clustered NATS, Patroni/etcd Postgres), auth and audit, and the tooling around it (Flow
Editor, guided host and cluster setup, workflows).

The goal is a proof of concept for a modular broadcast and streaming platform that adheres to open standards and brings modern software architectures to the broadcast world.

The focus is not on a single product, but rather on how to assemble a complete production system from independent services.

The architectural foundation is the EBU Dynamic Media Facility (DMF) model: Functions such as video mixers, audio mixers, playout, graphics, and signal sources are not conceived as monolithic applications, but as independent, loosely coupled services that can be dynamically orchestrated.

For local, high-performance media exchange, MXL (Media Exchange Layer) is used. MXL enables zero-copy exchange of audio and video data between processes on the same host, thus replacing the traditional approach of unnecessarily transporting media streams over network stacks or proprietary interfaces. When multiple hosts are involved, communication takes place either via SMPTE ST 2110 (with an SRT gateway for contribution/distribution over lossy networks) or, as a zero-copy alternative, via MXL-native Fabrics — real remote memory access (RDMA) between two MXL domains on different hosts, verified live over a software transport, with a drop-in path to real RDMA hardware.

The core of the system is an orchestrator developed in Go. It handles discovery, routing, and communication between the individual services. NATS is used as the event bus, while AMWA NMOS (IS-04 v1.3 and IS-05, both the v1.1.x line and the current v1.2.0 release) handles the automatic registration and routing of the components. This means the orchestrator doesn't have to rely on fixed device types or proprietary interfaces.

Domain functions such as playout (channels, triggers, as-run), audio output rules and cloud capacity are **modules** of the orchestrator rather than core features: each registers its routes, background jobs, metrics and UI tab through a small interface, can be switched off with `OMP_MODULES_DISABLE`, and the core does not import any of them (`docs/entwicklung/MODULE-SCHREIBEN.md`).

An essential part of the architecture is self-description: each service describes its own parameters and capabilities (our own descriptor; every SDK node additionally serves it as an MS-05-02 device model over IS-12 and IS-14, see `docs/entwicklung/IS12-IS14-MAPPING.md`). Therefore, the orchestrator doesn't need to know whether it's a video mixer, audio mixer, or a future node type. New components can be integrated without requiring any modifications to the orchestrator. This self-description capability is precisely what makes the platform scalable in the long term.

Although the project is still in its early stages, the current version is already fully functional on my Chromebook. For me, this is important proof that modern broadcast architectures can initially be developed and validated with manageable resources. The installer has also been verified on a fresh **Proxmox** server (clean Debian 13 VM, installed and started with `install.sh`), i.e. beyond the development machine.

I'm excited to see how this approach evolves and look forward to exchanging ideas with everyone involved in software-defined broadcast systems, open standards, or modern media architectures.

**Contents:** [Standards](#standards-implemented--and-how-each-one-was-checked) ·
[Quickstart](#quickstart) · [Documentation](#documentation) ·
[Screenshots](#screenshots) · [What's in the box](#whats-in-the-box)
(standard-based core, flow editor & workflows, business process engine
& asset catalog, microservices, AI access, reliability & operations) · [What
OpenMediaPlatform does not do](#what-openmediaplatform-does-not-do) ·
[Status](#status) · [License](#license) · [Related
project](#related-project)

### Where it runs: bare metal, hybrid, cloud

The platform is ordinary Linux processes (orchestrator, host agents, nodes) plus PostgreSQL, NATS and an NMOS registry, operated from a browser. Where those run is a deployment choice.

| Deployment | What it means | How far it is checked |
|---|---|---|
| **Bare metal / on-prem VM** | Everything on your own servers, one host or several | The tested path: developed on one machine, installer verified on a fresh Debian 13 VM. Multi-host behaviour is mostly checked with several agents on one machine or two VMs |
| **Hybrid** | On-prem hosts for SDI, sound desks and other hardware; rented cloud hosts for extra capacity, joined with a bootstrap token; media between sites over SRT | Built (host onboarding, cloud module with budget limits). Not yet run against a real cloud account |
| **Cloud only** | Orchestrator, hosts and nodes all on cloud instances (e.g. AWS EC2) | Possible by design, **not yet verified**. Known constraints: MXL shares memory within one host only, so instances are linked by SRT or the fabrics gateway; ST 2110 and AES67 need multicast and PTP; the orchestrator cluster needs a load balancer instead of a virtual IP; browser cameras and intercom need open UDP ports |

### How it fits together

```mermaid
flowchart TB
    ui["Browser: web UI and Stream Deck"]

    subgraph control["Control plane"]
        orch["Orchestrator (Go)<br/>one, or a Raft cluster"]
        db[("PostgreSQL")]
        bus["NATS<br/>commands, events, telemetry"]
        reg["NMOS registry"]
    end

    subgraph host["Media host (one or more)"]
        agent["Host agent"]
        nodes["Media nodes<br/>mixer, player, gateways, your own functions"]
        mxl[("MXL<br/>shared memory")]
    end

    outside["Outside world<br/>ST 2110, AES67, SRT, capture cards"]

    ui -->|"HTTP(S), live events"| orch
    orch --> db
    orch <--> bus
    orch -->|"discovery, IS-04"| reg
    orch -->|"connections (IS-05), parameters"| nodes
    bus <-->|"start, stop, status"| agent
    agent -->|"runs"| nodes
    nodes -->|"register, IS-04"| reg
    nodes -->|"health"| bus
    nodes <-->|"video, audio, data"| mxl
    nodes <--->|"via gateway nodes"| outside
```

The orchestrator controls; the media does not pass through it. Nodes exchange video, audio and data through MXL on the
same machine; between machines a bridge or gateway carries them (MXL fabrics, ST 2110, AES67 or SRT). On the
orchestrator machine itself the orchestrator starts the nodes directly, or through a local host agent.

## Standards implemented — and how each one was checked

| Standard | What it covers here | Verified by |
|---|---|---|
| AMWA NMOS IS-04 v1.3 | Discovery & registration | Official AMWA NMOS Testing Tool, in CI on every push |
| AMWA NMOS IS-05 v1.1 + v1.2.0 | Connection management, both API versions served side by side | Official AMWA NMOS Testing Tool in CI against the Go test node — 62/62 checks. Rust source and viewer node: IS-05-01 and BCP-007-03-01 without failures, run by hand on 25 December 2026 |
| AMWA NMOS IS-08 | Audio channel mapping | Real `audiomixmatrix` routing over the standard API, round-trip live-verified |
| AMWA NMOS IS-10 v1.0 / BCP-003-02 | Authorization for third-party controllers: own authorization server (client credentials, authorization code with PKCE, client registration), nodes check the tokens; **off by default** | Nodes: AMWA NMOS Testing Tool IS-12-01 and IS-14-01 with authorization on, no failures. Authorization server: own tests and an end-to-end run; **not checked with the AMWA IS-10 suite** (that suite is outdated: it still expects the password grant and old paths, not the v1.0 text) and not yet with a third-party client |
| AMWA NMOS IS-12 v1.0.1 + MS-05-02 v1.0.0 | Device control and monitoring by third-party controllers: every SDK node serves its parameters and methods as an NMOS control model over WebSocket | AMWA NMOS Testing Tool IS-12-01: 134 passed, 0 failures (run by hand, against the example node; not in CI) |
| AMWA NMOS IS-14 v1.0.0 | Device configuration: read, back up and restore node settings over HTTP (`Rebuild` not supported) | AMWA NMOS Testing Tool IS-14-01: no failures (run by hand, against the example node; not in CI) |
| AMWA BCP-002-01 | Natural grouping of senders and receivers (`grouphint`) | Unit tests |
| AMWA BCP-003-01 | Secure transport for the NMOS control plane | Registry over TLS, opt-in, same model as orchestrator↔node mTLS |
| AMWA BCP-007-03 | MXL as a standardized NMOS transport, not a proprietary one | Own schema-conformance tool against the real published JSON schemas (the AMWA testing tool gained MXL support in mid-2026; not yet run here) |
| Model Context Protocol, revisions 2026-07-28 and 2025-11-25 | Optional access for AI assistants (`omp-mcp`) | Go tests with the official Go SDK client and a live run with our own test client; **not yet run with a third-party AI client**; OAuth authorization not implemented |
| AMWA BCP-008-01/02 | Receiver/sender health status | Real signals (GStreamer jitterbuffer stats, PTP lock, SRT stats), live-verified (the capture-card signals are not tested on hardware); AMWA BCP-008-01-01 and BCP-008-02-01 pass without failures against an RTP example node (shows the SDK monitor, not a real RTP stream; nodes with MXL resources cannot be tested by these suites) |
| MXL v1.1.0 + `release/v1.1` maintenance fixes (Media eXchange Layer) | Zero-copy local media exchange | Read/write path run against MXL's own independent reference tools, both directions, down to actual pixels |
| TAMS API 8.2 (Time-addressable Media Store) + AppNotes 0002, 0005, 0008, 0010, 0019, 0024 | Record live MXL flows into a time-addressed store (MPEG-TS or fragmented MP4 with init segments), replay and time-shift, clip export, retention; client only, no store of its own | Tested against a test server that enforces the spec rules and against the specification's own mock server (requests and responses checked against its JSON schemas); end to end with real sources and `ffprobe`; playback into a real MXL domain. **Not yet run against a production store**; strict CMAF brands not checked |
| EBU R 37 / ITU-R BT.1359 (A/V timing), SRT / RIST (TR-06-1) | Main control room: contribution lines in, A/V offset measured and compensated, converted to the house format only where needed, monitored per event | Unit and live tests with software sources; no real mobile-bonding link or PTP network in the dev environment |
| SMPTE ST 2110-20/30 | Video/audio over IP | SDP written to the spec, live-verified against real RTP traffic; no third-party conformance test has been run |
| AES67 | Audio interop over IP, incl. devices that offer an AES67 mode | SAP discovery, live-verified |
| PTP (IEEE 1588) | Network timebase for the 2110 paths | Opt-in domain, verified live-synchronized across two network namespaces |
| SMPTE ST 377-4 / ST 377-41 (MXF MCA) | Multichannel audio labeling in MXF (channel / soundfield-group / group labels, controlled vocabulary) | Own parser and injector (`omp-mxf-mca`); `omp-mxf-player` reads labels into the audio rules, `omp-recorder` writes them into `.mxf` recordings; round-trip checked against ffmpeg/GStreamer demuxers (no MCA reference file available yet) |
| EBU R 37 | A/V lip-sync tolerance window | `omp-scope` scores the offset measured on the picture and sound content (A/V marker test signal) against it |
| EBU R 128 / ITU-R BS.1770 | Loudness & true peak | `omp-scope` computes both and gives a live compliance verdict |
| EBU R 103 v3.0 | Video signal tolerance (RGB/Y gamut, 1 % area rule, prescribed pre-filter) | `omp-scope` live alarm and a file-QC check; one set of test vectors in Rust and Go; file QC run on real generated files (approximation: measured on a downscaled image) |
| EBU Tech 3293 v1.10 (EBUCore) | Metadata exchange for assets, including your own dynamic fields | Export validated against the official `ebucore.xsd` 1.10.1; round trip keeps dynamic fields; import preview |
| EBU R 143 v3.0 | Cybersecurity requirements for media vendors' products | Honest control-by-control assessment in `docs/berichte/R143-KONFORMITAET.md` (8 met, 18 partly, 1 open of 28) — an assessment, not a certification |

> **Reading this table:** "verified" means the check named in the right-hand column was run. Except where the official
> AMWA test tool is named, no row is a certification or a third-party conformance statement, and OpenMediaPlatform is
> not affiliated with or endorsed by AMWA, SMPTE, EBU, the MXL and TAMS projects or any vendor. Names are trademarks of their
> owners and are used only to describe interoperability. See [`NOTICE`](NOTICE) and
> [`docs/LIZENZ-INVENTAR.md`](docs/LIZENZ-INVENTAR.md).

### Interoperability with independent projects

**[mxl-stack](https://github.com/LeeO86/mxl-stack) by LeeO86** — open-source MXL media functions with their own NMOS
nodes and web UIs, developed independently of OpenMediaPlatform. Three of them (Test Player 1.3.1, Colour Corrector
1.2.3, SRT Gateway 1.5.1) run here as unmodified container images: they start from the node catalog and register in the
same NMOS registry. Test Player and OpenMediaPlatform's own source were each connected to the Colour Corrector over
IS-05 / MXL (BCP-007-03), with the corrector reading the flow live (checked on one host, 10 December 2026; the SRT
Gateway has not been checked with a media connection in that run). On 15 December the corrector's output was then
measured against its input with the platform's own test signals and the vendor's sampling tool: bypass was bit-identical
on all eight colour-bar values, the neutral setting was identical except for the legal-range clip, saturation 0 gave
Cb = Cr = 512, and gain 100/75/50/25 followed the expected levels within half a step on all six steps of the level
staircase. Not covered: colour wheels, pedestal, brightness, moving picture and any A/V delay of the corrector itself.
The adapter lives on the OpenMediaPlatform side:
[how it works](docs/funktionen/MXL-STACK-FUNKTIONEN.md) (German) ·
[add your own function](docs/funktionen/ADD-YOUR-OWN-FUNCTION.md).

**Function directory.** Authors describe a function in one JSON file; administrators find, import and update it under Administration › Function
directory after confirming the permissions it asks for. A directory is a plain Git repository or any static HTTPS address, so nobody has to run a
server. Listed does not mean reviewed. [For authors](deploy/function-directory/CONTRIBUTING.md) ·
[publish a directory](docs/funktionen/PUBLISH-A-DIRECTORY.md).

**A third-party MXL/NMOS reference example** (Apache-2.0 producer and consumer, built on its own NMOS node library with
MXL transport) ran against this platform's registry and MXL domain on 21 December 2026. In the producer direction its
node, device and two senders (v210 video 1080p25, float32 audio 48 kHz) appeared in the registry and it wrote its flows
into the shared domain. In the consumer direction it was connected to OpenMediaPlatform's sources and read 275 video
grains and more than 560,000 audio samples, both with non-zero payload. For discovery the example was given a fixed
registry address instead of DNS-SD. The run also exposed a bug on this side (receivers now open a flow by the
`mxl_flow_id` of the IS-05 transport parameters), fixed the same day. Not covered: whether an OpenMediaPlatform receiver
actually read the example's audio, and anything across hosts or separate MXL domains (bridge, fabrics).

## Quickstart

```sh
git clone <repo-url> OpenMediaPlatform && cd OpenMediaPlatform
./install.sh --media --start   # installs prerequisites, builds everything, starts the stack
```

Then open http://localhost:8000.

**Network:** `make ports` (also printed by every start) lists the firewall openings this machine needs, including phone
cameras (TCP 9443/9444 plus a fixed `OMP_WEBRTC_ICE_PORT`). **Settings and certificates:** `deploy/dev/omp.env`, see [`docs/betrieb/ABSICHERN.md`](docs/betrieb/ABSICHERN.md).

Two functions need a word:

- **Graphics (OGraf)** is included with `--media` on Debian/Ubuntu. RHEL-like systems have no WPE plugin; use the
  container package there (`deploy/offline/ograf-container.sh`).
- **Automatic subtitles** are not part of the default build (speech engine and models are large). Add them with
  `make subtitles`, then import with the command it prints.

`./install.sh --start` (without `--media`)
installs only the core system (orchestrator, UI, database, message bus —
no video/audio nodes) in about ten minutes. Run `make preflight` at any time
to check the machine; it names the fix for every problem.

For an unattended main machine, `./install.sh --systemd` sets up
autostart at boot, and `--host-agent-service` turns an additional machine
into a host (agent as a systemd service); instances are restored under
their old ID after a restart or reboot.

## Documentation

| Topic | English | German |
|---|---|---|
| User guide for the web UI (with screenshots) | [`docs/USER-MANUAL.md`](docs/USER-MANUAL.md) | [`docs/BENUTZERHANDBUCH.md`](docs/BENUTZERHANDBUCH.md) |
| Operations, development setup, troubleshooting | [`docs/MANUAL.md`](docs/MANUAL.md) | [`docs/HANDBUCH.md`](docs/HANDBUCH.md) |
| Installation, ports and firewall | — | [`docs/INSTALLATION.md`](docs/INSTALLATION.md) |
| Machines without internet access | — | [`docs/betrieb/OFFLINE-INSTALLATION.md`](docs/betrieb/OFFLINE-INSTALLATION.md) |
| Hardening: settings and certificates | — | [`docs/betrieb/ABSICHERN.md`](docs/betrieb/ABSICHERN.md) |
| Build your own node or microservice, also with AI | — | [`docs/entwicklung/NODE-TUTORIAL.md`](docs/entwicklung/NODE-TUTORIAL.md) |
| Add a third-party media function | [`ADD-YOUR-OWN-FUNCTION.md`](docs/funktionen/ADD-YOUR-OWN-FUNCTION.md) | [`EIGENE-FUNKTION-EINBINDEN.md`](docs/funktionen/EIGENE-FUNKTION-EINBINDEN.md) |

Only TCP 8000 has to be open on a single machine. Offline machines get a ready-made package (binaries, container images,
system packages, plugin) built on a connected machine (`deploy/offline/`). An overview of all documents:
[`docs/README.md`](docs/README.md).

## Screenshots

![Administrator overview: overall state and cards for alarms, incidents, storage, hosts, productions, media functions, main control room and system](docs/screenshots/en/overview.png)

_The administrator's start page: what is going on right now — open alarms,
incidents of the last hour, storage, hosts, running productions and the next
control room events, each with a jump to the responsible view (demo
workflows and events)._

![Flow editor inside a running workflow: vision mixer, sound desk, two test cameras and a programme viewer](docs/screenshots/en/flow-editor.png)

_The flow editor inside a running workflow: drag-and-drop wiring, live
thumbnails, one tile per media function with its video, audio and data ports._

![Flow editor, domain view: a default MXL domain, two demo zones and one isolated workflow in its own domain](docs/screenshots/en/flow-domains.png)

_Domain view: each MXL domain is its own zone. A workflow marked as isolated
runs in a separate domain and cannot see the shared one._

![Workflow list with three running workflows, one of them marked isolated](docs/screenshots/en/workflows.png)

_Workflows: a whole facility function started, paused and stopped as one._

![Host zones: two hosts, a group spanning both, and an MXL connection flagged for crossing a host boundary](docs/screenshots/host-zonen.png)

_Multi-host operation made visible: each registered host gets its own
zone with live CPU/RAM; a source migrated to a second host while its
viewer stayed local — the resulting MXL connection (host-local by
design) is automatically flagged in the warning style, because that
link needs an ST 2110/SRT/Fabrics gateway to actually work across
hosts, not a same-host zero-copy MXL flow._

![Filter editor: an ffmpeg filter chain drawn as a signal flow, with templates, settings of the selected filter and a before/after preview frame](docs/screenshots/en/filter-editor.png)

_Processes: build an ffmpeg `filter_complex` as a signal flow instead of
typing it — templates, filters grouped by task, existing filter text read
back into the graph, and a before/after preview frame from real files._

![News Cut: material list, source player with in and out marks, output preview, a timeline with picture, sound and voice-over tracks, the picture at the insert point and the clip settings](docs/screenshots/en/news-cut.png)

_News Cut: rough cut in the browser across several files, also while they are
still recording — drag clip edges to trim (with the picture at the edge), set
the insert point in the ruler, record a voice-over, then render a new file,
export the timeline or append a directly playable cut list to a playout
playlist. Shown with synthetic demo material._

![Operator start page: choose one of the assigned workflows](docs/screenshots/en/operator-landing.png)

_An operator starts by choosing one of the running workflows assigned to them._

![Operator workstation: no workflow running, tools and task list](docs/screenshots/en/operator-workstation.png)

_Without a running workflow the operator's start page is the workstation: the tools their rights allow (file intake control, stream ingest, News Cut, processes) and their open tasks._

![Operator console: program viewer, vision mixer, sound desk and further node UIs as slim tiles that snap to a grid and fill the screen](docs/screenshots/en/operator-console.png)

_The operator console: the node UIs they may operate, live, as slim tiles that snap
to each other and adapt to the window size ("Arrange all" fills the screen) — no
flow editor, no catalog, nothing to misconfigure._

![Multi-channel desk with two playout channels in one overview](docs/screenshots/en/multichannel.png)

_The multi-channel desk: several playout channels in one overview, with gang
roll for several channels at once (here two empty demo channels)._

![Audio mixer "Console 2": detail view of the selected channel (input, gate/comp, draggable EQ graph, aux and routing) above a row of channel strips, group/bus strips and the master](docs/screenshots/audiomischer-konsole2.png)

_The audio mixer's dense console surface ("Console 2", switchable from the
classic view): detail of the selected channel on top — input, gate/compressor
with gain-reduction meters, an EQ graph with draggable points — and channel
strips with vertical faders below. Eight test sources shown._

![Audio mixer Console 2 in compact mode: channel strips only](docs/screenshots/audiomischer-konsole2-kompakt.png)

_Compact mode: strips only; the detail view stays one click away ("More…")._

![Audio mixer Console 2 with the curves switched on: a mini EQ response and a mini dynamics curve (gate and compressor) in every channel strip, the selected channel in detail on top](docs/screenshots/audiomischer-konsole2-kurven.png)

_"Curves" in the header adds a small EQ response and a gate/compressor
characteristic to every channel strip (grey = switched off); a tap selects the
channel. Eight test channels with different EQ and dynamics settings shown._

![Video mixer M/E: PGM and PST buses, sources, DSK, PIP scenes and the transition unit with CUT/AUTO, ramp, NEXT TRANSITION, T-bar and patterns](docs/screenshots/videomixer-konsole2.png)

_The video mixer in the same flat console look. On the right the transition
unit: **NEXT TRANSITION** (BKGD, KEY 1, DSK) chooses what CUT, AUTO and the
T-bar switch together — the background and/or the key layers, which fade in or
out with the same ramp — and **Pattern direct** starts Slide, Push and the other
patterns with one click. Shown with four test sources._

![Video mixer with preview pictures next to the graphics node: PST and PGM monitors, PIP scene, DSK with graphics fill, NEXT TRANSITION and pattern direct](docs/screenshots/bildmischer-grafik-vorschau.png)

_In live operation: the mixer with preview pictures (PST and PGM monitor, with the "PIP wall" graphic framing the three PIP windows) beside the graphics node's control and layout coupling._

![The measurement node: waveform/vectorscope, A/V timing against the EBU R 37 window, held signal alarms, EBU R 128 loudness with true peak](docs/screenshots/scope-messgeraet.png)

_The `omp-scope` measurement tap: A/V timing and transport values from the MXL
grain origin timestamps (the lip-sync verdict against EBU R 37 comes from the
A/V marker measurement on the content); held black/freeze/silence alarms; EBU R 128
loudness with ITU-R BS.1770 true peak. Further down the same panel:
per-flow transport latency, delay variation, cadence and dropped-grain
counters, next to what the writer actually declares about the flow._

### Main control room (MCR)

Contribution lines are planned as events, tested, put on air and torn down
again. The monitoring wall shows the running events with their multiviewer
picture and, for every line with a problem, what is wrong, why and what to do.
The interface is available in English and German.

![MCR event: three contribution lines (SRT, RIST) with house format and A/V offset measurement](docs/screenshots/en/mcr-event.png)

_A planned event: one card per contribution line, from planned to test, on air
and teardown (demo event)._

![MCR monitoring (German interface): an event in test with its multiviewer picture, one line showing black with its finding; next to it a planned event](docs/screenshots/mcr-ueberwachung.png)

<table>
<tr>
<td width="50%"><img src="docs/screenshots/mcr-event-dialog.png" width="420"><br><sub><b>Per event:</b> check times, reaction rules and intercom talk paths that exist only while the event runs</sub></td>
</tr>
</table>

### Support and troubleshooting

![Support self-test: a traffic light and notices with error code and what to do](docs/screenshots/en/support.png)

_Self-test: one status, and for each notice an error code, what it means and
what to do. A support package can be created from the same page._

![Timeline of faults, markers, changes and operations on one axis](docs/screenshots/en/timeline.png)

_Timeline: "what changed at 14:02?" — faults, restarts, changes and markers on
one axis._

### More screens

<table>
<tr>
<td width="33%"><img src="docs/screenshots/scope-mxl-timing.png" width="260"><br><sub><code>omp-scope</code>: per-flow MXL transport latency, delay variation, cadence and dropped-grain counters, next to the writer's own flow declaration</sub></td>
<td width="33%"><img src="docs/screenshots/scope-qc-alarme.png" width="260"><br><sub><code>omp-scope</code>: held black/freeze/silence QC alarms — debounced, not a false alarm on every cut</sub></td>
<td width="33%"><img src="docs/screenshots/hosts.png" width="260"><br><sub>Host list: CPU/RAM/network telemetry per host, online status, sparkline history</sub></td>
</tr>
<tr>
<td width="33%"><img src="docs/screenshots/host-wizard.png" width="260"><br><sub>Guided host onboarding — bare-metal, VM or AWS</sub></td>
<td width="33%"><img src="docs/screenshots/cluster.png" width="260"><br><sub>Raft cluster status, guided join/leave for growing or shrinking the orchestrator cluster</sub></td>
<td width="33%"><img src="docs/screenshots/instanzen.png" width="260"><br><sub>Running instances: CPU/RAM per process, across all hosts</sub></td>
</tr>
<tr>
<td width="33%"><img src="docs/screenshots/workflows.png" width="260"><br><sub>Workflow management — presets, snapshots, running state (German interface)</sub></td>
<td width="33%"><img src="docs/screenshots/scheduler.png" width="260"><br><sub>Scheduler with resource planning — per-host CPU/RAM/I-O timeline, bottlenecks in red, free capacity, drag to move/resize/create</sub></td>
<td width="33%"><img src="docs/screenshots/gruppen.png" width="260"><br><sub>Grouped/nested tiles in the flow editor</sub></td>
</tr>
<tr>
<td width="33%"><img src="docs/screenshots/alarme.png" width="260"><br><sub>Collected alarms across the whole fleet</sub></td>
<td width="33%"><img src="docs/screenshots/administration.png" width="260"><br><sub>Administration: users, role bindings, node catalog, audit log</sub></td>
<td width="33%"><img src="docs/screenshots/login.png" width="260"><br><sub>Login — local user/role model with audit log</sub></td>
</tr>
<tr>
<td width="33%"><img src="docs/screenshots/scheduler-woche.png" width="260"><br><sub>Scheduler, week view: recurring plans and the daily 18:00 bottleneck on one host at a glance</sub></td>
<td width="33%"><img src="docs/screenshots/scheduler-ziehen.png" width="260"><br><sub>Dragging out a new schedule — the resource strips preview the effect live</sub></td>
<td width="33%"><img src="docs/screenshots/system-update.png" width="260"><br><sub>System update: signed package upload, content review, version confirmation, automatic rollback</sub></td>
</tr>
<tr>
<td width="33%"><img src="docs/screenshots/cloud.png" width="260"><br><sub>Cloud tab: estimated costs against the budget cap, a suggestion awaiting confirmation, rented hosts, reservations, action log and the autoscaling rules (simulation provider)</sub></td>
<td width="33%"><img src="docs/screenshots/geraete-hub.png" width="260"><br><sub>Device hub: a sound card offered as an MXL source and as an output receiver, shown in the flow editor with the tile's ports</sub></td>
<td width="33%"><img src="docs/screenshots/stream-ingest.png" width="260"><br><sub>Stream ingest: planned recordings on a timeline per host, capacity per resource kind (bars = reserved use, dashed = warning threshold), job list and schedules</sub></td>
</tr>
<tr>
<td width="33%"><img src="docs/screenshots/stream-ingest-zeitplan.png" width="260"><br><sub>Stream ingest, new schedule: the live check says whether the recording would be admitted — with reasons — before anything is saved</sub></td>
<td width="33%"><img src="docs/screenshots/file-eingangskontrolle-liste.png" width="260"><br><sub>File intake control: work list of incoming files with state, QC result, assignee/due date and duration</sub></td>
<td width="33%"><img src="docs/screenshots/file-eingangskontrolle-qc.png" width="260"><br><sub>File intake control, QC report: one failure, two warnings, 17 passed — filterable by category, result and severity, exportable as JSON/CSV</sub></td>
</tr>
<tr>
<td width="33%"><img src="docs/screenshots/intercom-zuteilung.png" width="260"><br><sub>Intercom setup, assignment tab: who may talk (mic) and listen (headphones) in which channel — one table, one click per cell</sub></td>
<td width="33%"><img src="docs/screenshots/intercom-teilnehmer.png" width="260"><br><sub>Intercom setup, parties tab: list on the left, access, special rights and assigned channels on the right; panel layout folded away under "advanced"</sub></td>
<td width="33%"><img src="docs/screenshots/handy-kamera-intercom.png" width="260"><br><sub>Phone camera page with the intercom panel embedded below the picture — the page fits the screen, no scrolling</sub></td>
</tr>
</table>

<table>
<tr>
<td width="33%"><img src="docs/screenshots/pip-ograf-folgt-wand.png" width="260"><br><sub><b>Graphics follow the PIPs:</b> the video mixer's PGM monitor with the "PIP wall" OGraf template — frames and captions sit exactly on the three PIP windows (key above the PIPs)</sub></td>
<td width="33%"><img src="docs/screenshots/pip-ograf-folgt-fokus.png" width="260"><br><sub>One click on a PIP in the monitor enlarges it; the graphic's frame and caption travel with it frame-accurately, the other windows fade out, a second click returns</sub></td>
<td width="33%"><img src="docs/screenshots/radio-sendebetrieb.png" width="260"><br><sub><b>Radio automation:</b> log with intro/outro marks, countdown to the next item, two deck cards with waveform, hotkeys — plays through the segue player with cross-fades at the segue point</sub></td>
</tr>
</table>

<table>
<tr>
<td width="33%"><img src="docs/screenshots/radio-planung.png" width="260"><br><sub><b>Radio planning:</b> week plan with the shows of the day and the show form (title, time slot, presenters, release, load on air, versions)</sub></td>
<td width="33%"><img src="docs/screenshots/radio-playlist.png" width="260"><br><sub><b>Radio playlist:</b> the log as a table — intro, segue point, start in file, gain, fixed clock marks, ad block with target length and "fits" check, drag and drop</sub></td>
<td width="33%"><img src="docs/screenshots/radio-segue-editor.png" width="260"><br><sub><b>Transition editor:</b> waveforms of both items, draggable segue / fade / intro marks, fade curves, audition of the transition and a render check with the segue player's own mixer</sub></td>
</tr>
</table>

<table>
<tr>
<td width="33%"><img src="docs/screenshots/radio-uebergaenge.png" width="260"><br><sub>Transitions tab: every pair of the playlist with its blend; "Edit" opens the transition editor (also by double-clicking the time cell)</sub></td>
<td width="33%"><img src="docs/screenshots/radio-moderation.png" width="260"><br><sub>Presenter tab: cards with a reading-time estimate, attached to a playlist item or the start of the show, plus show notes; the next card appears on the on-air screen</sub></td>
<td width="33%"><img src="docs/screenshots/radio-studio-logik.png" width="260"><br><sub><b>Studio logic:</b> microphone groups with on-air lamp and cough key, studio handover at an exact time, rules editor (on-air light, speaker muting)</sub></td>
</tr>
</table>

<table>
<tr>
<td width="33%"><img src="docs/screenshots/ptz-bedienfeld.png" width="260"><br><sub><b>PTZ camera control:</b> joystick pad with speed limit, zoom, sixteen presets (recall / store / clear; empty slots dashed), position readout. Shown against the built-in simulator — not yet tried on a real camera</sub></td>
</tr>
</table>

### Support and diagnostics

Built so that a non-specialist can tell what is wrong and an expert gets
everything needed without a remote session.

<table>
<tr>
<td width="50%"><img src="docs/screenshots/support-ampel.png" width="420"><br><sub><b>Support tab:</b> one traffic light for the whole system. Only what needs attention is listed, each with a plain-language finding, an error code and a "what to do" step — disks, memory, <code>/dev/shm</code>, database, cluster majority, every host (including its clock) and every instance. One button creates the support package.</sub></td>
<td width="50%"><img src="docs/screenshots/node-diagnose.png" width="420"><br><sub><b>Node diagnosis</b> (🩺 on every tile, or right-click): findings with next steps, process and media state, and the node's <b>GStreamer pipeline as a picture</b> — element states, negotiated formats, buffer fill levels — to see where the flow stalls.</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/screenshots/signalweg-diagnose.png" width="420"><br><sub><b>"Why does nothing arrive here?"</b> Every target (viewer, recorder, gateway …) at a glance. The chain is checked backwards and the first fault <i>upstream</i> is named — here the crashed camera, not the monitor behind it.</sub></td>
<td width="50%"><img src="docs/screenshots/zeitleiste.png" width="420"><br><sub><b>Timeline:</b> faults, restarts, operations, changes and markers on one axis. Click a point in time to see what was wrong then and what changed in the five minutes before. The <b>⚑ Marker</b> button in the top bar flags "problem now" with one click.</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/screenshots/support-zugang.png" width="420"><br><sub><b>Time-limited support access:</b> an admin creates a link (1 hour to 3 days, with a note) and sends it to the support engineer — read-only, no account, no password handed out. The token is shown once and stored only as a hash; the list shows every access, how often it was used, and a <b>Revoke</b> button that takes effect immediately.</sub></td>
<td width="50%"><img src="docs/screenshots/support-zugang-lesesicht.png" width="420"><br><sub><b>What the support engineer sees:</b> the normal web UI with a yellow "read-only, valid until …" strip. Diagnosis, timeline, node diagnosis and the support package are open; users, permissions, settings and backups are not, and any attempt to write is refused and audited.</sub></td>
</tr>
<tr>
<td width="50%"><img src="docs/screenshots/diagnose-fehlercodes.png" width="420"><br><sub><b>Error codes:</b> every known error has a stable code (<code>OMP-nnnn</code>) with cause and numbered solution steps — in the Diagnose tab, support tab, node diagnosis and start dialog; API errors carry it in an <code>X-Omp-Error-Code</code> header. The full list is in <a href="docs/FEHLERCODES.md"><code>docs/FEHLERCODES.md</code></a>.</sub></td>
<td width="50%"><img src="docs/screenshots/trends.png" width="420"><br><sub><b>Baseline and trends:</b> "this is not normal for this system". The system compares each host and long-running process with its own usual behaviour at the same time of day (weekday/weekend aware) and watches memory, open files and threads for steady growth — a leak — with a projection of when the limit would be reached. Findings carry a small chart and show up in the self-test and the timeline.</sub></td>
<td width="50%"><img src="docs/screenshots/einfrieren.png" width="420"><br><sub><b>Freeze the last minutes ("flight recorder"):</b> the <b>❄ Freeze</b> button in the top bar — and automatically on a crash, lost media, a silent host or a failover — saves the last 10 minutes as a package: timeline, messages, per-node figures every 5 s (frame rate, media ready), CPU/memory per process and each node's pipeline state. Kept for 30 days; the support access can download them.</sub></td>
</tr>
</table>

**Alarm e-mails with status and signal path.** Each recipient rule can attach the state of the orchestrator, hosts (media servers) and involved workflows plus the signal path from the alarming node up to its root — as text, as an inline node graphic (PNG) or as an SVG attachment. A preview in the settings shows it without a mail server.

<img src="docs/screenshots/alarm-mail-signalweg.png" width="640"><br><sub>Example graphic from an alarm mail: the encoder (orange) fails, fed by mixer, camera and monitor.</sub>

Full walkthroughs and context for every screen above are in
[`docs/BENUTZERHANDBUCH.md`](docs/BENUTZERHANDBUCH.md).

## What's in the box

**Standard-based core**

- EBU DMF-style service decomposition — a mixer, a player, a graphics
  engine, etc. are independent, self-describing processes, not modules
  inside a monolith.
- AMWA NMOS IS-04 v1.3/IS-05 for discovery and routing; own node descriptors
  for self-described parameters and methods (also exposed over IS-12/IS-14 including the BCP-008 monitor classes; optionally protected by IS-10 authorization) — the orchestrator never has
  built-in knowledge of a specific node type. IS-05 serves both the
  v1.1.x line and the current **v1.2.0** release side by side (wire-
  compatible, same handlers) so existing v1.1 controllers keep working
  while new ones can already target v1.2. Conformance isn't just
  claimed: the official AMWA NMOS Testing Tool runs in CI on every push
  against a real running registry (IS-04-02) and a real running node,
  for both IS-05-01 API versions, with every accepted deviation
  individually named and justified in the workflow file — no silent
  skips (and as of the latest pass, zero: all IS-05-01 exceptions,
  including the ones that needed a real Sender fixture, are closed).
- MXL zero-copy shared memory for same-host media exchange, on
  **MXL v1.1.0** (GA, incl. the native Fabrics API); SMPTE ST 2110 (+ SRT gateway for lossy
  WANs) or MXL-native Fabrics (RDMA) for cross-host exchange,
  including AES67 audio (devices with an AES67 mode). Because MXL is an open
  format shared by the whole software-defined-production ecosystem
  (not an OMP-specific transport), interoperability was verified
  directly: OMP's own read/write path was run against the MXL
  project's independent reference tools on the same shared-memory
  domain — in both directions, including full pixel-level playback —
  confirming a third-party media function speaking the same open MXL
  format could exchange a flow with an OMP node with no gateway in
  between. IS-05 connection management for MXL flows now speaks the
  standardized **AMWA BCP-007-03** transport (`urn:x-nmos:transport:mxl`,
  real `mxl_domain_id`/`mxl_flow_id` parameters) instead of a proprietary
  transport string — a foreign, spec-compliant controller can address an
  OMP MXL sender/receiver as such, not just OMP's own orchestrator.
- **Separate MXL domains (optional)**: several domains on one host (e.g.
  test next to live, tenants), chosen per instance or workflow, visible in the
  Flow Editor (domain view with host tabs). Crossing a domain boundary needs an
  explicit **bridge** node that copies without converting; IS-05 carries the
  real BCP-007-03 `mxl_domain_id`. A domain can be **isolated**: its nodes run
  in an unprivileged mount namespace and see only their own domain (no root
  needed; fails closed). MXL readers wait blocking instead of polling. See
  `docs/HANDBUCH.md` §9.3a for best practice.
- **AMWA BCP-008-01/02 health monitoring**: real receiver/sender status
  (link, external sync, connection/transmission, stream/essence, plus
  an aggregated overall status) on every node that touches a real
  network or hardware boundary — `omp-2110-gateway`, `omp-capture-card`,
  `omp-aes67-gateway`, `omp-srt-gateway` — backed by actual signals
  (GStreamer `rtpjitterbuffer` packet-loss counters, PTP lock state,
  capture-card signal state (untested on hardware), real SRT connection statistics), not
  synthetic placeholders; MXL-internal nodes (`omp-video-mixer-me`,
  `omp-viewer`, `omp-recorder`) get the same status model applied to
  "is this input's MXL flow actually readable" instead of link health.
  Exposed as generic parameters (`monitor.*`), readable through the
  same self-description mechanism as everything else — no separate
  BCP-008 client needed to inspect it.
- PostgreSQL-backed state (highly available via Patroni + etcd, no
  single-node database SPOF), mTLS between orchestrator and nodes, a
  local user/role model with audit log — no external directory server
  required. The NMOS Registry (IS-04/05 Query/Registration API) can
  also be run over AMWA BCP-003-01 transport TLS (`make
  nmos-registry-tls-up`) instead of plaintext HTTP — opt-in, same as
  mTLS.
- The orchestrator itself runs as a Raft-consensus cluster (one or more
  instances, automatic leader election/failover) and the NATS event bus
  is clustered too — no single point of failure anywhere in the control
  plane. Both onboarding a new host (bare-metal, VM, or an AWS EC2
  instance) and growing the orchestrator cluster itself are guided,
  point-and-click wizards in the Administration UI — not a curl-only
  API you have to script by hand.

**Flow editor & workflows**

- Drag-and-drop canvas: nodes register automatically and appear as
  tiles; connecting two ports creates a real IS-05 connection.
- Reusable workflow objects (named role→role templates), snapshots/
  presets, grouping tiles into collapsible macro blocks (also nested inside a
  workflow), import/export.
- Folders for workflows (own folders or editable categories) and one
  **arrange** button that lays connected tiles out along the signal flow.
- Workflow cards with fixed action fields (start/stop/pause and tools stay
  in the same place however many roles a workflow has), status pills with
  counts, collapsible role/host plan. **Export** asks which role bindings
  (shown by group/user name) and alert rules go along; **import** checks
  the file first (unknown node types, invalid definition, unknown hosts and
  groups, newer orchestrator version, fields this version does not know) and,
  if a workflow of that name exists, offers **replace** (with a diff) or
  create-new; **duplicate** asks for the new name and renames the roles
  accordingly
- A scheduler tab for time-driven start/stop of whole workflows
  (day/week/month view). Drag a bar to move it, drag its edges to
  lengthen/shorten it, or drag on an empty spot of a row to create a
  new schedule.
- **Resource planning in the scheduler**: below the timeline, every host
  gets CPU, RAM and I/O-port strips over time, computed from the
  schedules and the *measured* per-node-type profiles (CPU 95th
  percentile, RAM maximum) against the host's capacity. Bottlenecks turn
  red (with the affected time range and resource), the free reserve up to
  the placement threshold is shown per host, bars that run into a
  bottleneck get a red outline, and roles without a measurement profile
  are hatched ("demand unknown", never silently zero). While dragging, the
  strips preview the change live; on drop a new bottleneck is called out.
- Multi-host operation is visible on the same canvas, not a separate
  screen: once more than one host is registered, the flow editor shows
  a zone per host (live CPU/RAM, fixed lanes, toggleable), a connection
  that crosses a host boundary while using host-local MXL is flagged
  automatically (dashed, with an explanation), zones are collapsible,
  and moving a node's tile to another zone (⇄ button, also for the
  individual role tiles of a running workflow) triggers a guided move
  after a confirmation dialog: stop, start on the target host, reconnect
  of its existing connections, and carry over the instance's own state
  (e.g. switcher source selection, mixer program) and the references
  other nodes hold to it.

- **Scheduled live recording (tab "Stream ingest")**: one-off or recurring
  recordings of MXL sources with IANA time zone and DST handling.
  Admission is checked *before* the start, per resource kind (recorders,
  converters, CPU, memory, disk throughput/space, network, MXL memory)
  over time windows, with typed reasons and the earliest possible start;
  running recordings are never interrupted, and an orchestrator restart
  mid-recording loses nothing. Finished recordings become assets. An
  optional **channel plan** maps channels of several sources (up to 8
  audio inputs) onto the output channels of the file in any order, with
  gain and silence (MXF up to 32 channels of 24-bit PCM) — checked against
  the real source channel counts, with source conflicts and limits applied
  to every source used.
- **File intake control (tab "File intake control")**: every new file gets an automatic QC
  analysis (ffprobe/ffmpeg; "QC could not run" is kept apart from "QC
  found errors"), then a person takes it, reviews it in a frame-accurate
  player on a verified proxy, sets segments ([in, out), out exclusive) and
  metadata, and submits it for approval (none / single / four-eyes). The
  original file is never modified. This is a probe plus content checks,
  not an MXF structure validation.
- **Connected clients (admin)**: Administration → Connected clients lists
  every browser currently attached to the UI — user, address, connected
  since, browser, and whether it uses a MIDI surface or Stream Deck — searchable, and can disconnect a single connection or sign the user
  out everywhere. `/metrics` exposes `omp_sse_clients_identified`,
  `omp_sse_clients_by_user` and `omp_sse_client_kicks_total`. API-only
  token calls without an open event stream are not listed.
- **Feature rights, responsibility and a workstation for operators**:
  modules declare named rights (e.g. create schedules, run QC, approve),
  granted to users or groups in Administration → Permissions (global
  *Configure* still covers everything). Recordings have a responsible
  person/group; intake files can be assigned to a person or group with a
  due date. Operators land on a workstation page with their workflows,
  the tools they may use and a task list (overdue/failed first, with a
  warning badge everywhere). Not yet: restricting a right to specific
  sources/profiles.

**Operations**

- **System update from the browser**: an admin uploads a signed update
  package (Ed25519 signature, SHA-256 per file, strict archive checks),
  reviews its content and confirms the version by typing it. The
  standalone supervisor backs up the database, stages everything next to
  its target (no downtime yet), stops the orchestrator, swaps the files
  atomically, restarts it with the finished binaries (no source build) and
  verifies health and version — **automatically rolling back** if the new
  version does not come up. Running nodes keep running and are flagged
  "outdated" until restarted (one confirmed action restarts them);
  packages can also be distributed to remote host agents, which verify
  them against their own trust anchor. See `docs/HANDBUCH.md` §5b.
- **Fault finding:** measured state on every link, a plain-language “why”
  answer, one incident per cause with hand-over to 2nd level, and an
  analysis view for the whole chain (see the user manual, section 2).
- Database backup/restore from the browser, an orchestrator cluster
  (Raft) with guided join/leave, and an audit log of all write requests.

**Main control room**

- Contribution lines (SRT, RIST, ST 2110, HLS, MXL) planned as events with
  templates, a schedule, roles per event and a planned → test → on air →
  teardown flow.
- A/V offset measured and compensated; conversion to the house format only
  where a line needs it.
- Monitoring wall with multiviewer pictures, signal alarms per line and a
  finding for each one (what, why, what to do; texts currently German).
- Intercom talk paths and return feeds that follow the event.

**Federation between installations** (module, off by default)

- Pair two independent installations (invite code, pinned certificates,
  confirmation on both sides); each side stays in charge of itself.
- Offer a workflow output, book it, approve it; the SRT link with a
  passphrase per booking is set up before the start and removed afterwards.
- Alarms, on-air tally back to the providing side, and file handover with
  resume and SHA-256.
- Return audio with mix-minus: only an audio mixer's N-1 bus, sent only while
  it is measured that the partner's sound is not in it.
- Checked with two sites on one machine only. No interface for other vendors' systems, no independent security review.

**Swappable functions (slots and providers)**

Every business function is a *slot* that the platform owns — tile, rights,
ports and a small core of settings — and that any *provider* can fill: one of
our own modules, a service behind the gateway, or a catalog node type.

- Slots today: intercom, News Cut, MCR, file QC (service slots); normalizer,
  converter, A/V delay, audio splitter, audio matrix, broadcast delay (audio),
  line monitoring and multiviewer (node slots). The admin tab "Slots and
  providers" shows who fills what, lets you choose, and renders the provider's
  settings from a schema.
- Callers state a *demand* instead of giving commands: the MCR tells the
  intercom who should talk with which programme feed (profile
  `event-links@2`, leased and renewed); the provider answers with its own
  port numbers. IDs are opaque (`internal/ref`), not integers.
- Node slots can be chosen per setting, per event and per line (the most
  specific level wins); the catalog declares what a node type provides and
  the platform checks format and colour handling before a choice is accepted.
- Written contracts in `docs/contracts/` (intercom, normalizer, audio,
  News Cut, QC) with a conformance tool and two stand-in implementations
  (`cmd/fakeintercom`, `cmd/fakeqc`) that use their own names and paths.
  A slot without a reachable provider stays on the start page as a greyed-out
  tile instead of disappearing.
- **Checked / not checked:** the admin tab and the event and line forms were
  looked at in a headless browser; the file-QC path runs in Go tests through
  the real gateway against the stand-in. Not checked: any third-party
  provider (none exists yet, so interchangeability is shown against our own
  stand-ins only), the greyed-out start-page tile in a browser, and a file-QC
  service started by the launcher. The contracts are our own — no standard
  covers an intercom control interface.

**Business process engine & asset catalog**

Deliberately a *second*, separate concept from the "workflow" objects
above (which are node-role deployment bundles, i.e. a control-room
setup) — a business-process/task-graph engine in the BPMN sense:
definitions, versions with an immutable-once-published lifecycle, and executions
that survive an orchestrator restart mid-run (crash-recovery is a
tested requirement, not an afterthought). The step vocabulary covers
task, media function (drives any self-described node method through
the same node contract the Flow Editor uses), service call,
allow-listed shell script (`ffmpeg`/`ffprobe` auto-detected on the
host, nothing else runs unless explicitly allow-listed) — with a
**guided assistant** on top rather than raw CLI flags, built entirely
from the host's *actual* installed ffmpeg (real encoder/container/
filter lists, their real options, valid ranges and defaults —
introspected live, never hand-maintained, so it can't drift out of
sync with the ffmpeg build it's actually driving): read technical
metadata, make a thumbnail, convert format/codec (parameter fields
adapt to what the chosen codec/container actually supports — a select/
checkbox/range per option, not a blind text box), extract an audio
track, concatenate clips into a "Schnittliste" (optionally as a true
stream-copy with no re-encoding, for compatible source formats), and
place timed text/image overlays (branding, credits) with a start/end
per event. A graphical routing/mixing/delay matrix maps arbitrary
source channels onto output tracks (percentage mix, millisecond
delay), and output tracks themselves are a generic, repeatable
building block — any number of independently-coded tracks with
free-form metadata, not a fixed title/language pair. A visual
drag-and-drop filter-graph builder (search a real filter, wire named
pads, adjustable pad count for filters like `amix`) compiles to the
real `-filter_complex` syntax. For anyone who needs a parameter the
guided forms don't surface yet, an expert mode exposes literally every
parameter across every installed encoder/decoder/muxer/demuxer/filter
plus the full set of global CLI flags (over a thousand, all searchable
by name or description, inserted with one click, validated inline as
you type) — raw arguments are never more than one click away — condition/
branch (a sandboxed expression language, no host access), parallel/
join, wait/timer, human task/approval (assign, claim, decide, with
optimistic-concurrency-safe state), notification, subworkflow, and
compensation. A "file transfer" step copies or moves files between storage
locations, also across hosts, with checksum verification. Schedules (daily,
weekly, interval) and domain events (e.g. an asset becoming ready) can start a
process automatically — delivered at-least-once via a Postgres
outbox written atomically with the state change, relayed through
clustered NATS JetStream, so a crashed relay never silently drops an
event. A visual, drag-and-drop step-graph editor (reusing the same
`ui/graph` pan/zoom/connect primitives as the Flow Editor and the
graphical workflow designer, on a genuine business-process graph
instead of a live NMOS wiring view) sits next to a plain HTTP API —
both produce the identical JSON. Alongside it, an asset/content domain
model (assets, versions, representations, free-form metadata
categories, an explicit ingest→…→published→archived lifecycle state
machine, plus collections and typed asset-to-asset relationships such
as `derived_from`/`version_of`) gives the process engine something
real to operate on. Storage is provider-agnostic by design and backed
by a real implementation, not just a placeholder: representations get
presigned upload/download URLs against an actual S3-compatible store
(S3: SeaweedFS in development), so media bytes move directly between client and object store,
never proxied through the orchestrator. A process execution can link
to the specific asset version it produced or consumed (a generic,
process/asset-agnostic link record, not a special case in either
domain), and every asset/process state change is additionally captured
in its own business-level audit trail, separate from the general
request audit log. Its own "Assets" tab offers search/filter, lifecycle
transitions (only those the backend state machine actually allows —
the UI reads them from the server rather than keeping its own copy), a
key/value metadata editor that keeps non-string values intact, and
versions with their technical representations; a published version is
enforced immutable on the server, not just hidden in the UI.

**Microservices** (demonstration nodes, not the focus — see the note
above) — each an independent process that self-registers via NMOS,
with its own UI and self-described parameters (full list with
functions: [`docs/HANDBUCH.md`](docs/HANDBUCH.md) §9):

- **omp-source** — test sources (color bars etc.) with a test tone whose waveform, frequency and level can be changed at runtime, plus switchable test signals (timestamp strip, A/V marker, six-step level staircase)
- **omp-hls-source** — HLS input (HTTP Live Streaming, RFC 8216): fetches a
  stream by `http(s)` address, decodes it and writes video and audio as MXL
  flows. Scales to the flow format, reconnects by itself after network errors,
  end of stream or stall; a stream without audio yields a silent audio flow.
- **omp-mxl-bridge** — copies a flow from one MXL domain into another
- **omp-avdelay** — real A/V delay: picture by whole frames, sound sample-accurate, adjustable at runtime
- **omp-audio-split** — splits a multichannel audio flow (e.g. 16 tracks) into separate output flows (1/2 programme, 3/4 IT, …), bit-exact
  (video or audio, no conversion by default; the only place where domains are
  joined on purpose).
- **omp-audio-matrix** — audio crosspoint matrix with free inputs/outputs (mono up to 64 channels, names and channel labels), changeable at runtime; bit-exact copy by default, optional gain/sum per crosspoint; splitter and combiner (e.g. several sources → one 16-channel flow) in one node, with a panel and MCR integration.
- **omp-capture-card** — SDI/IP capture card bridge for Blackmagic DeckLink,
  AJA and (via an operator-built GStreamer plugin) other vendors' SDK cards; one
  instance per card. The start wizard lists the detected cards of the
  chosen host with every input and output as free or in use; each chosen
  connector becomes an input (video + audio sender) and/or an output
  (video, audio and ANC/caption receivers, IS-05), duplex connectors
  provide both at once. The vendor is selected by `OMP_CARD_VENDOR`,
  ports by `OMP_CARD_PORTS`; video mode, device and extra properties are
  resolved by introspection and a missing plugin or unknown property is a
  clear start error. Also exposes AMWA NMOS IS-08 for the embedded SDI
  audio channels. Not verified on hardware. AJA KONA IP in ST 2110
  operation attaches over NMOS and the ST 2110 gateway instead. The
  device hub additionally recognises Magewell and Elgato capture devices;
  the host agent reports NVIDIA Mellanox/Intel NICs (PTP clock, RDMA,
  bypass options) and `OMP_2110_TRANSPORT` prepares Intel MTL for ST 2110
  (not wired yet; kernel sockets are used)
- **omp-switcher** — simple video switcher between auto-discovered
  sources (no program/preset bus)
- **omp-video-mixer-me** — video mixer (configurable number of M/E
  levels via `OMP_ME_LEVELS`, default 1; each level with its own
  program/preset bus and output, shared source pool; cut, crossfade,
  several picture-in-picture slots per level with scenes, layer order,
  rotation/trapezoid and click-to-focus in the PGM monitor, downstream keyer;
  a NEXT TRANSITION section picks background, KEY 1 and DSK to switch together,
  and an option starts slide/push/paternoster patterns with one click). Carries a frame-accurate
  SMPTE ST 12-2 timecode output per level (the timecode of the input on
  programme, measured at 0 frames offset to the picture)
- **omp-audio-mixer** — broadcast audio console: per-channel HPF + 4-band
  EQ, compressor (attack/release/knee/GR), gate/expander, delay, pan, phase;
  gain-sharing AutoMix and sidechain ducking (separate engines) with groups
  and manual override; aux/N-1 buses with pre/post sends; scenes with
  video→audio context; declarative media-player automation; derived On-Air
  state; touch-capable responsive console (full/compact/dense/grid/touch);
  master limiter, solo/PFL, audio-follow-video with a choice of which video
  mixers/tally givers it follows (global, overridable per video source);
  global “Scenes & automation” dialog for everything not tied to a channel
  (see docs/entwuerfe/AUDIOMIXER-PLAN.md)
- **omp-mxf-player** — MXF file player with program-group audio shuffle
  and MXF MCA label reading (SMPTE ST 377-4/-41; labels drive the audio rules)
  (cued playback, plus live-MXL-source and real-file playlist items)
- **omp-channel-player** — isel-free single-branch player for the
  playout automation channels (load-only, no playlist/cue-take); outputs
  the media position of the playing clip as an ST 12-2 timecode data flow
  bound to the same grain as the picture
- **omp-playout-automation** — playout automation (playlist-driven,
  Auto/Hold, Next/Next-Live/Stop, cart/interrupt assets; no pipeline of
  its own)
- **omp-scte35** — SCTE-35 / SCTE-104 marker generator for ad breaks:
  frame-accurate with pre-roll; outputs SCTE 104 as ANC (`video/smpte291`)
  in an MXL data flow (NMOS sender), a sidecar transport stream
  (UDP/SRT) and raw sections; the playout automation can mark ad breaks
  automatically from the event classification
- **omp-viewer** / **omp-multiviewer** — single-stream preview and
  auto-discovered multi-tile monitoring (with preview of every discovered
  source); as a role in a workflow the multiviewer shows only that
  workflow's sources
- **omp-intercom** — complete intercom: party-line channels, direct, group
  and all calls, IFB (programme audio that ducks while someone speaks), mute
  and forced mute, microphone lock while on air, guest links, seats for
  hot-desking. Mix-minus mixing in a dedicated 20 ms engine, browser panels
  over WebRTC/Opus (also on phones), MXL programme inputs and mix outputs
  (studio loudspeaker, recording), Stream Deck remote control, orchestrator
  module for channels, parties and rights. Audio-only guests (one click:
  return path and microphone channel, mix-minus from the audio mixer's N-1 bus).
- **omp-vfa** / **omp-vfa-vision** — video follows audio: the face
  detection service (pure Go, no CGO) reports faces per camera from the
  camera previews, and the control node cuts the video mixer to the camera
  that shows the person currently speaking. Set up in three steps with a
  one-click "Set up" per person (the person speaks, the cameras propose
  their faces). The audio mixer gained a simple "Audio follows video"
  dialog (one card per video source, channels assigned by click).
- **omp-xy-panel** — crosspoint panel (X/Y matrix) for operators: sinks
  with tags, navigation by workflows/groups, bouquets (a bundle of
  sources per media type), tag-based switching, whole-node routing
  (video+audio in one step, by tags or 1:1), 60-second undo; usable
  on a phone
- **omp-ograf** — EBU OGraf graphics overlay node (Fill+Key)
- **omp-radio-automation** — plays a radio log through the segue player
  (cross-fades at the segue point, jingles over the outro, hard fix times).
  Includes a transition editor: waveforms with draggable markers, audition,
  and a render check with the segue player's own mixer; non-destructive.
- **omp-ptz** — PTZ camera control over VISCA-over-IP (UDP 52381), one
  instance per camera: joystick, zoom, 16 presets, home, stop. Moves carry a
  hold time, so the node stops the camera by itself if the control panel
  disappears (dead-man). Includes a camera simulator; not yet verified
  against a real camera.
- **omp-virtual-studio** — virtual studio on the CPU: chroma key (green/blue
  screen) or person detection without a screen, picture layers with parallax,
  camera moves by hand, drift, presenter position or FreeD data. One thread,
  up to 1080p50; tracking not yet verified with real devices.
- **omp-sign-avatar** — sign language avatar (DGS): a software-rasterised
  avatar (no browser, no GPU) delivered as Fill+Key MXL for the mixer
  picture-in-picture. Takes the subtitle stream (text or CEA-608), prepares
  sentences by an editable rules file, signs from a lexicon that signers
  release, fingerspells unknown words and shows mostly-unknown sentences as
  text (or, by default, fingerspells them); unreleased signs never go on air
- **omp-subtitle-asr** — automatic subtitles: recognises speech from an
  audio stream locally (no cloud) and produces a live subtitle layer in the
  graphics node, a running SRT track with the real speaking times, and two
  MXL data outputs (subtitle text and CEA-608). Viewer and multiviewers take
  the subtitles as an extra input (overlay, optionally burnt into the
  multiviewer output). Ships as a complete container package (node, engine,
  models) with one-step import and uninstall. File subtitles run on a
  dedicated file node; speaker detection is optional (off by default)
- **omp-recorder** — records an MXL source (video/audio) to a Matroska
  file, or to MXF (H.264 + 24-bit PCM) when the name ends in `.mxf`, with
  optional SMPTE ST 377-4/-41 MCA labels (`record.mcaPlan`) and an
  optional channel plan across several audio inputs (`record.audioPlan`);
  MXL-only input, no capture-card dependency. Recording profile
  `record.profile` / `OMP_RECORDER_PROFILE`: besides the usual H.264,
  **AVC-Intra Class 50/100/200** (intra-only 10-bit 4:2:2, x264
  `avcintra-class`) into MXF with every audio channel as its own **mono
  track — 16 by default** (the target file format 1080/50p, Class 100).
  The MXF players follow the workflow's frame rate (`OMP_FRAMERATE_*`, no
  longer fixed to 25 fps), a built-in QC profile checks the format, and the
  audio-rules defaults know a 16-track schema. Software encoding of Class
  100 at 1080/50p needs roughly 14 cores for real time (measured: ~28 fps
  on 8); the MXF mapping is not yet checked against a third-party system
- **omp-device-hub** — detects the host's local video (V4L2) and audio
  (ALSA/USB) devices with a stable ID and capabilities; each device can be
  switched on to be offered as an MXL flow + NMOS sender (default off, the
  selection persists, a re-plugged device keeps its sender ID); audio
  outputs (sound-card playback) become an NMOS receiver that plays once
  connected
- **Cloud resources (orchestrator service)** — rent cloud hosts through a provider adapter (simulation provider and AWS, no cloud SDK), reserve capacity from–to, rule-based autoscaling (off by default; suggest or automatic) behind a hard daily/monthly budget cap, pre-calculated and accrued cost estimates; AWS launching is dry-run only until explicitly enabled (`docs/betrieb/CLOUD-AWS.md`)
- **omp-scaler** — scales/converts a connected MXL video source to a
  fixed target format (frame-rate conversion by `videorate`, or optionally
  by blending via the `avvideofilter` GStreamer plugin —
  `docs/INSTALLATION.md` §9, incl. offline machines); also one of two nodes that can absorb a
  workflow's declared output-delay compensation (see Status)
- **omp-playout-buffer** — the *output anchor* at the end of a workflow:
  holds picture and sound back by an adjustable depth (default 2.5 s) and
  writes them as its own, never-interrupted MXL flows. If the predecessor
  fails (crash, source switch, hot-standby takeover) the output keeps
  playing from the buffer, then continues with a freeze frame or black plus
  silence, so the downstream sender (SRT/WebRTC/recording) stays connected;
  timestamps are re-issued strictly monotonic and picture/sound keep their
  original relationship across the splice (measured with the marker
  source: within 1.8 ms). Memory is hard-bounded, the depth is rebuilt
  after a bridged outage, and it absorbs the workflow's delay compensation
  (`setOutputDelay`). Marked as `anchor` in the catalog: not removable in the
  workflow editor, the start preview warns if a workflow has none
- **PIP scenes with DSK and graphics, graphics that follow the PIPs** — a video-mixer PIP scene stores slots (with fly-in/out), the DSK source (by name) and an OGraf layer. The PIP-wall template follows the mixer's animations frame-accurately (absolute-clock sync with calibrated lead, partial-cover clipping, self-healing); applying/removing a scene brings graphics and PIPs in and out together. See `docs/examples/README-ograf-folgt-pips.md`.
- **Stream Deck control surface (browser, WebHID)** — a connected Stream Deck (XL, +, + XL, 15-key family) operates the node UIs of the operator
  console: top row = Home + one tab per open node, the rest belongs to the active node. Dedicated pages for the video mixer (PGM/PRE/CUT/AUTO/DSK/PIP),
  the audio mixer (mute/PFL/select, EQ/dynamics/pan with a live **EQ curve and compressor curve** across keys or the touch strip, dials on the "+" / "+ XL"),
  the graphics node (OGraf: preset keys, take / take out / continue, on-air keys in red) and the X/Y panel (take/auto/disconnect); every other node
  gets an automatic grid from its descriptor. A key press calls exactly what the on-screen button calls; key colours follow the same state. Key text wraps
  and auto-sizes. A browser simulator (`/streamdeck-sim`, screenshots in the user manual §10g) works without hardware; Linux needs a udev rule on the operator PC
  (`make streamdeck-udev`). Own nodes (also AI-built microservices) get a Stream Deck layout by a descriptor-only grid or by a `streamDeck` property on their UI element
  (`docs/entwicklung/NODE-TUTORIAL.md`, "Stream-Deck-Belegung"). Verified against the simulator and the real stack; not yet tried on the physical device

  ![Stream Deck XL (simulator): audio mixer EQ page; the top row holds the open nodes, the EQ curve runs across nine keys](docs/screenshots/en/streamdeck-xl-audio-eq.png)

  ![Stream Deck + XL (simulator): the same EQ page with the curve on the touch strip and dials D1–D6](docs/screenshots/en/streamdeck-plusxl-audio-eq.png)

  ![Stream Deck XL (simulator): nodes in the top row, the X/Y panel below with sources on the left and destinations on the right](docs/screenshots/en/streamdeck-xl-xy-panel.png)
- **MIDI control surfaces (Mackie Control, browser and gateway node)** — motorised-fader surfaces such as the iCON P1-M/V1-M with their P1-X/V1-X extenders
  operate the audio mixer: faders (motor follows the mixer, never fights a touching finger; same fader law as the on-screen faders), mute, solo (= PFL),
  select, knobs (= pan), bank/channel keys, channel names and levels on the display, REC lamp = on air, master fader on an aux bus. The right-hand section is
  configurable: function keys F1–F8 in pages (acting on the selected channel, LED = state, `{ch}` templates, calls to other nodes), fixed keys, a jog wheel with
  switchable modes (level, channel select, any parameter) and an additional profile for pads and knobs the device sends as plain MIDI. Two ways with one logic:
  **browser** (Web MIDI, USB, button "MIDI" in the app bar) and the **`omp-midi-gateway` node** (kernel USB raw devices, **RTP-MIDI** per RFC 6295 with an AppleMIDI session,
  runs without a browser on any host; unmapped keys become NATS events that can trigger workflows). A generic **profile mode** maps any MIDI controller (CC/note/pitch bend,
  absolute/toggle/relative) to node methods. Both paths have a **simulator surface**; TypeScript and Rust share their test vectors (`docs/midi/`). The Mackie protocol
  is unpublished (sources and gaps in `docs/contracts/CONTRACT-MIDI.md`) and **everything is verified with the simulator only — not yet on a physical surface**
- **omp-scope** — a passive measurement tap (taps a video and/or an
  audio flow, sends nothing itself): waveform/vectorscope, EBU R 128
  loudness with ITU-R BS.1770 true peak, held black/freeze/silence
  alarms, **transport timing derived from the MXL grain origin
  timestamps** — per-flow transport latency, delay variation, measured
  vs. nominal cadence, dropped-grain and reader-restart counters — and
  the **lip-sync offset measured on the content** (A/V marker), judged
  against EBU R 37 (see below)
- **omp-2110-gateway** / **omp-aes67-gateway** — native ST 2110 video /
  AES67 audio gateways for inter-site contribution with foreign
  equipment; `omp-2110-gateway` also carries an independent ST 2110-30
  audio ingest/output path alongside its video (its own MXL flow, own
  NMOS sender/receiver), and both nodes expose AMWA NMOS IS-08 (Audio
  Channel Mapping) so an external controller can re-route/mute their
  channels live, not just view them
- **omp-srt-gateway** — ST 2110 ⇄ SRT gateway for contribution over
  lossy WANs
- **omp-webrtc-gateway** — WebRTC (WHIP/WHEP) bridge for ordinary phone
  cameras and phone/browser monitors to join the MXL fabric with zero
  install, catalog entries for both directions
  (`omp-webrtc-gateway-camera` ingest, `omp-webrtc-gateway-monitor`
  playout; optionally served over its own HTTPS listener with a
  self-signed certificate, which phone browsers require for the camera). Connecting is invitation-only by design (a phone's browser
  is by definition on the open internet-facing side): an operator
  issues time-scoped invitation links/QR codes from the node's own UI,
  and WHIP/WHEP requests without a valid, unexpired invitation token
  are rejected outright — there is no way to join by guessing or
  scanning the endpoint URL alone.
- **omp-fabrics-gateway** — **remote memory access between hosts**:
  MXL-native Fabrics (libfabric/RDMA) instead of a network-stack hop —
  zero-copy, one-sided RDMA writes of a full MXL flow into another
  host's domain. Implemented and live-verified over the software `tcp`
  provider (no RDMA hardware required to test); `verbs`/`efa` providers
  for real RoCEv2 hardware are a drop-in config change, hardware
  procurement pending.

**Further nodes** (same contract, listed here in short):

- **omp-stream-out** — publishes video and audio as RTMP/RTMPS, HLS or MPEG-DASH (not yet tried against a real streaming platform)
- **omp-tally-gateway** — on-air tally to third-party monitors and multiviewers over TSL UMD 3.1, 4.0 and 5.0 (not yet tried with a real display)
- **omp-tams-writer** / **omp-tams-reader** / **omp-tams-janitor** — continuous recording into a TAMS media store, playback and time shift, retention
- **Replay** (the TAMS reader in replay mode) — several cameras, in/out marks, event list, forward and reverse 0–200 %, frame jog; 1080p load not measured
- **omp-newscut** — News Cut as a service node: rough cut, voice-over, graphics, render to MP4/MXF, hand-over to playout
- **omp-contribution** — contribution input over SRT and return/programme feed (SRT/RIST, three quality levels, up to 8 sound tracks); **omp-normalizer** — converts a line to the house format only where it differs
- **omp-lowlat-mixer** — low-latency block mixer (ALSA, AES67, MXL) for presenter, conference and in-ear paths; the latency target is not confirmed on real hardware
- **omp-segue-player**, **omp-audio-delay**, **omp-failover**, **omp-studio-logic**, **omp-gpio** — radio playout voices, broadcast delay, emergency changeover, microphone logic, general-purpose inputs and outputs
- **omp-multiviewer-custom** — freely laid-out multiviewer; **omp-audio-monitor** — pre-listening in the browser
- **omp-channel-desk** — one control panel for several playout channels
- **omp-gst** — your own GStreamer pipeline as a media function, described by a template
- **omp-mxf-player-direct** — diagnostic variant of the MXF player (one file, no playlist)

All components run as independent services and can be started,
stopped, or extended independently — either locally via the built-in
instance launcher, or on a separate machine via a lightweight host
agent that registers itself with the orchestrator and executes only
pre-approved node types (agent-local catalog as the trust boundary,
not a wide-open remote-exec channel). Third-party microservices can
also be imported as Podman containers straight from the GUI, subject
to an admission check against the same node contract every built-in
node has to satisfy.
Nodes can be packaged as self-contained container images
(`deploy/container/build.sh <type>`, import and uninstall scripts;
host networking and a named data volume are supported; removing the last
version also removes the image and the volume). Packages exist for
automatic subtitles, OGraf and the intercom. Instances running in
containers report their CPU and RAM like native ones.

**AI access (MCP)** — optional and **off by default**. An AI assistant connects through `omp-mcp`, a separate program
speaking the Model Context Protocol (stdio; HTTP only if you switch it on). It works on top of the normal HTTP API with
a token of its own that can never do more than the person who created it:

- **Read:** nodes, parameters, workflows, instances, alarms, diagnosis, error codes, logs. Only listed fields leave the
  system; passwords, addresses, user names and free text are removed or replaced by placeholders.
- **Propose:** drafts of workflows and playlist items. A person reviews and saves them in the normal UI.
- **Request:** a single parameter change or method call. A person sees before → new and whether it affects on air, then
  approves or rejects. Take, cut, auto, play and similar switching cannot be requested at all.
- **Control:** expiring or unlimited tokens with warning before expiry, scope limits, audit log, emergency stop.

Whatever the assistant reads goes to its language model; with a cloud model it leaves your site. Network access uses a
secret of its own, not the OAuth authorization of the MCP specification (planned). Setup:
[`docs/MANUAL.md`](docs/MANUAL.md) §12; threat model and limits (German): [`ARCHITECTURE.md`](ARCHITECTURE.md) §41.

**Skills for AI assistants** in [`skills/`](skills/): [`omp-operator`](skills/omp-operator/SKILL.md) (work with a running
installation over `omp-mcp`) and [`omp-node-builder`](skills/omp-node-builder/SKILL.md) (build a new node and check it
against the node contract).

**Reliability & operations**

- Centralized observability: every IS-05 connect/disconnect and every
  request through the generic node proxy carries a trace ID (returned
  as an `X-OMP-Trace-Id` response header, success and failure alike),
  logged into a single, Raft/JetStream-replicated log channel — no
  per-host log-scraping across a multi-host deployment. A "Diagnose"
  tab in the Flow Editor tails that log live (SSE, filterable by trace
  ID/node/level), turns a failed connection's toast into a one-click
  jump straight to its trace, and — on that same click — briefly
  highlights every graph tile touched by that trace, so an operator
  sees the blast radius of a failure, not just an error string.
- Support and diagnosis for non-specialists (Administration → Support,
  Timeline, node diagnosis, signal-path overview): a self-test traffic
  light across the orchestrator machine and every host, a one-click
  **support package** (ZIP with state, messages and system data of the
  orchestrator and each host; passwords, tokens and keys are redacted
  before packing), a **timeline** that merges faults, restarts, audit
  entries and operator markers and can replay "what was wrong at 14:02",
  a **per-node diagnosis** including the node's GStreamer pipeline
  (read-only snapshot, no probes in the data path), a **time-limited,
  read-only support access** (link with expiry, revocable at any time,
  every attempt to write refused and audited), "why does nothing
  arrive here?" for every target with the root cause named, and a
  **baseline and trend detection** (deviation from the usual for this
  time of day; steady growth = leak, with a projection), a
  **flight recorder** (a ring buffer of the last 15 minutes of per-node
  figures and per-process CPU/memory; the ❄ button or an automatic trigger
  freezes it, together with timeline, messages and pipeline state, into a
  package that outlives the buffers), and a
  catalog of **error codes** with cause and solution steps
  (`docs/FEHLERCODES.md`, generated from the catalog).
- Automatic process restart with a crash-loop brake; a metrics
  endpoint; an operations view with running instances (CPU/RAM per
  process), host resource history, and collected alarms.
- Optional hot-standby for critical roles: a mirrored instance takes
  over on crash-loop exhaustion or host-offline detection
  (break-before-make handover, operator state carried across).
- A workflow can declare a target end-to-end latency budget — the
  orchestrator hard-rejects wiring that can't meet it and automatically
  compensates paths that are too short by assigning output delay to
  capable nodes.
- A placement engine (overload alarm + target-host suggestion,
  configurable per workflow role between purely advisory, a
  confirmation window with automatic execution on expiry, or immediate
  automatic execution) plus a manual guided move in the flow editor for
  standalone nodes and workflow roles (see above). Placement is
  **network-aware**: roles joined by direct MXL connections form a
  group that is started, evacuated and moved together on one host;
  only if no host can carry the group under the load thresholds is it
  split — along the cut with the fewest connections crossing hosts
  (the traffic that would have to run over RDMA/fabrics gateways) — and
  never moved onto an overloaded host. No machine learning involved:
  the search is exact and deterministic, and every decision comes with
  a plain-language reason.
- Login-based user/role accounts (local, no external directory server
  required) gate who can wire the graph, launch instances, or
  administer hosts; every write access is captured in an audit log.
  Login attempts are rate-limited per name+address, per address and
  per name; tokens die with their account; the token secret lives in
  the database so every orchestrator of a cluster accepts the same
  sessions; on a fresh install the open bootstrap mode only answers
  the machine itself unless explicitly opened.
- Commands to host agents are **signed** (HMAC per host, replay- and
  age-checked): an agent with a key refuses unsigned, forged or
  replayed start/stop/update/job commands; keys are delivered at
  registration (or automatically to older agents) and can be rotated
  with one API call. ffmpeg job arguments are checked against `..`
  traversal and allowed roots on hosts and locally.
  Multi-organization access scoping sits on top: each user belongs to
  one organization, and workflows/process definitions/assets/
  collections carry an owner organization — a user only sees and can
  act on their own organization's objects (cross-organization access
  returns a plain not-found, not a permission error, so it doesn't even
  leak that the object exists). Node/instance infrastructure itself
  stays shared across organizations by design, same as the rest of the
  control plane — this is access scoping for a multi-team/multi-client
  install, not a hard per-tenant data silo.
- **Who may see and switch which sources and destinations.** Rules per
  user, group or everyone: allow/deny × see/route × sources/destinations,
  matched by node, endpoint, workflow, tag, media type or name pattern.
  Deny always wins; any allow rule for a kind and action turns that
  dimension into an allow list (lists of several scopes combine); routing
  requires seeing. Enforced where it counts — the source/destination lists,
  the graph (hidden ports and their edges disappear) and the switching calls
  (403 with the deciding rule) — with a per-user effect preview in the admin
  UI. Engineering accounts, node service accounts and support access are
  exempt. Not covered: direct access to a node's own UI and listings that
  enumerate nodes themselves
- **Measurement you can act on, not just monitoring.** Every MXL read
  path already carries the origin timestamp the *writer* stamped onto a
  grain (`timestamp/x-mxl-tai`). `omp-scope` reads it and turns it into
  real numbers: transport latency (`mxlGetTime()` minus grain origin,
  both from the same clock), its peak-to-peak variation, measured
  against nominal cadence, dropped grains. Across a video and an audio
  flow it also shows the difference of the two latencies, as *transport
  offset* and deliberately without a verdict: it says that one flow is
  ready later, not that picture and sound are out of sync. **Lip sync**
  is measured on the content instead: a test source puts one white frame
  and one tone pulse into every second, the scope (`avMarker.measure`)
  measures the offset between the two and judges it against EBU R 37
  (sound may lead picture by at most 40 ms and lag by at most 60 ms —
  deliberately asymmetric, because the standard is). This needs the test
  signal; on programme material there is no lip-sync verdict.

  This paid for itself on the first run. Pointed at a plain test
  source, it measured that this project's own MXL writers drifted
  against the MXL clock: video stamped its grains about four frames
  into the *future*, audio fell progressively behind. Both numbers were
  confirmed independently by MXL's own `mxl-info` tool (audio: scope
  +408 ms vs. `mxl-info` +406 ms). That was not a new bug — it was the
  first actual measurement of a simplification `MxlVideoOutput` had
  documented since day one ("index initialised once, incremented
  freely, no drift correction … a production source should switch to
  the PTS-based method *if drift is observed*"). Root-caused over the
  following two sessions to a one-way ratchet in the write-index
  calculation (a scheduling hiccup could push the index ahead of real
  time, but the guard only ever compared upward, so it could never fall
  back) and fixed by capping the ratchet and dropping a sample rather
  than ever moving the index backward (which would corrupt MXL's own
  ring buffer) — live-verified stable over a 96-second run afterward.
  Full trail: `docs/decisions.md` Nachtrag 226/236/237. Exactly the kind
  of latent defect a measuring device is supposed to catch before a
  standards-facing consumer would have been misled by it.

## What OpenMediaPlatform does **not** do

Being upfront about the current edges, not just the highlights:

- **No RDMA hardware verified.** MXL-native Fabrics is implemented and
  live-tested, but only over the software `tcp` libfabric provider;
  `verbs`/`efa` for real RoCEv2 NICs is a drop-in config change that
  hasn't been run against real hardware yet (procurement pending).
- **No NDI gateway, no proprietary audio-over-IP product.** AES67 (which many
  proprietary audio-over-IP devices also speak) is supported via `omp-aes67-gateway`; native NDI
  and proprietary control protocols are not implemented.
- **NMOS grouphint (BCP-002-01) needs an instance name.** Every node started by the launcher tags its
  senders **and receivers** with `<instance name>:<role>`, so video, audio and data of one node form one
  natural group for foreign controllers; roles are unique per resource type within the group. A node
  started by hand without `OMP_LABEL` has no instance name and falls back to the flow ID as group name
  (video and audio then do not share a group). The values are immutable per the tag register: renaming an
  instance changes the group at the node's next start. Nodes with their own roles (`high`/`low`/`audio`)
  keep them.
- **No independent security audit.** Auth, mTLS, signed host commands
  and audit logging exist and are exercised by the test suite. An
  *internal* review on 2026-10-23 (`AUDIT_2026_10_23.md`) found the
  platform to be a good proof of concept on an isolated lab network,
  **not production-ready**; several of its findings are fixed (path
  traversal in ffmpeg jobs, tokens of deleted users, open bootstrap
  mode, HTTP limits, host-command signing, login lockout, SSRF in the
  stream proxy, a platform token for the node HTTP APIs), and the file lists what is still open — notably the
  development NATS is
  unauthenticated and unencrypted unless TLS is switched on, and the
  production profile (three failure domains, quorum witness) is not
  built. Automated scanning runs on
  GitHub (CodeQL for Go and TypeScript, `govulncheck`, `cargo audit`,
  Dependabot; Secret Scanning with push protection is a repository
  setting), but there has been no external penetration test or formal
  manual security review. Scanners find known vulnerability classes and
  vulnerable dependencies, not logic flaws in auth, mTLS or the
  permission model.
- **Not production-hardened at broadcast scale.** This is a working
  proof of concept, developed on a laptop-class
  machine and installed on a Proxmox VM — it has not been run in a real multi-day,
  multi-operator broadcast production, and there is no commercial
  support offering.
- **Mobile/tablet support is partial.** The main web UI targets desktop
  operator positions and engineering workstations; touch layouts exist
  for the audio mixer, the X/Y panel and the phone-camera pages, the
  flow editor itself is not touch-optimized.
- **No single sign-on.** Besides local accounts, users can sign in against
  Active Directory / LDAP (optional, directory groups mapped to OMP groups),
  but this has only been tested against the project's own minimal test
  server, **not against a real directory**. There is no OIDC or SAML, and no
  multi-factor sign-in.

If any of these matter for your use case and you'd like to help close
the gap, contributions and issues are welcome.

## Recent additions (25 December 2026): finding faults

Tested with automated tests and fault drills on one development machine; not yet run on two real hosts, against a real
webhook receiver or in long operation.

- **Measured links:** every link on the canvas shows whether media really arrives (standing, too slow, no writer, lost
  frames, rejected by the receiver).
- **“Why is nothing arriving here?”:** one sentence, the cause, how certain it is and what to do, plus picture and sound
  hints (frozen, dark, silent).
- **One incident per cause,** with a hand-over file for 2nd level (secrets redacted) and an optional signed webhook.
- **Analysis view:** time series of the whole chain on one time axis, comparison with the usual values, the last 60 s
  frame by frame, temporary measuring points and a line test before going on air.
- **Before starting a node:** a note whether it will probably fit on the host, from measured experience.
- **AI access:** can read the “why” answer and the incidents, read-only.

## Recent additions (23 December 2026)

Tested with unit and integration tests on one development machine; not yet run on two real hosts or in long operation.

- **Virtual studio without a GPU** (`omp-virtual-studio`): chroma key or person segmentation on the CPU, layered
  backgrounds with parallax, operator panel. About 38 % of one core for 1080p50 keyed with a still camera (measured on a
  laptop CPU); without a key wall the matte is of video-conferencing quality.
  [Concept and measurements](docs/entwuerfe/ENTWURF-VIRTUELLES-STUDIO.md) (German).
- **Failover:** a silent host's standby is promoted after about 6 s; hosts that lose the control network stop their own
  output (self-fencing, on by default); importable template for a redundant send path; optional second SRT path.
- **Mixers:** lower CPU load in the video mixer and both audio mixers, fewer audio clicks under load, fixes for a black
  output after start.
- **Function directory** for third-party media functions (see above), plus a round of stability fixes in the
  orchestrator, recording and master control.

## Status

Architecture/tech stack decided (see `ARCHITECTURE.md`); implementation
follows `UMSETZUNG.md`, whose status checklist is the authoritative,
continuously updated build log — every chapter/step, what changed, how
it was verified, and the date. This section is a snapshot of where
things stand, not a second copy of that history; most of what's listed
here is already described in full under "What's in the box" above, so
this stays short on purpose.

**Foundation & high availability** — Raft-clustered orchestrator (no
control-plane SPOF), clustered NATS, Patroni/etcd-HA PostgreSQL,
placement-aware I/O-port claims, mTLS orchestrator↔node, local user/
role model with audit log and multi-organization access scoping,
guided host- and cluster-onboarding wizards, hot-standby failover for
critical roles, a workflow latency budget with automatic delay
compensation.

**Flow editor & multi-host operation** — drag-and-drop canvas with
automatic host zones once more than one host is registered (live CPU/
RAM per zone, cross-host MXL connections flagged automatically), a
guided move for standalone node tiles between hosts, a scheduler for
time-driven workflow start/stop, a placement engine (overload alarm +
target-host suggestion, configurable advisory/confirm/automatic) that
places and evacuates MXL-connected roles as one group and, when it must
split one, cuts it where the fewest connections cross hosts, a host
topology graph that routes links around intermediate hosts, a GUI
import path for third-party Podman-container microservices.

**Standards conformance** — see the table near the top of this file
for what's verified and how; in short, IS-04/IS-05 (both v1.1.x and
v1.2.0) run 62/62 in CI with zero accepted exceptions, IS-08 audio
channel mapping is live on every node with an independent audio path,
IS-12/IS-14 (MS-05-02) are served by every SDK node, IS-10 authorization
can be switched on,
BCP-008-01/02 receiver/sender health status is live on every node with
a real network/hardware boundary, the NMOS Registry can run over
BCP-003-01 transport TLS, and MXL flows use the standardized BCP-007-03
transport. SDI/IP capture cards are bridged to and from MXL by
`omp-capture-card` (**not yet verified on real card hardware**).

**Business process engine, asset catalog, ffmpeg assistant** — Kapitel
21 (definitions/versions/crash-recoverable executions, the full
BPMN-style step vocabulary, reliable domain-event triggers, a visual
step-graph editor, the asset/content domain model with collections,
typed relationships, and real S3-backed storage) and Kapitel 22/
23 (the guided ffmpeg assistant described above, generalized into a
graphical audio matrix, timed overlays, lossless-capable concatenation,
generic multi-track output mapping, and a fully searchable/validated
expert mode) — both described in full under "What's in the box".

**Local devices and cloud capacity** — Kapitel 34/35: the device hub offers a host's cameras, microphones and sound-card outputs to the MXL/NMOS world per device; the orchestrator can rent cloud hosts on demand (reservations from the scheduler, rule-based autoscaling behind a hard budget cap, cost pre-calculation). The cloud side is verified end to end with the simulation provider; the AWS adapter is built without an SDK and **has not been run against a real AWS account** (launching is dry-run only until explicitly enabled, see `docs/betrieb/CLOUD-AWS.md`). Video capture from a real camera is likewise only covered by fixtures so far.

**Control-plane load behaviour** — measured with `tools/loadtest/`: 150
stored workflows, 20 concurrent operators changing parameters through the
orchestrator, 40 open event streams and 14 read clients on one dev machine
(single host, one real node, load generator on the same machine). After the
2026-10 optimisation pass (workflow-role index instead of a full workflow
scan per permission check, short-lived auth cache, batched asynchronous audit
writes, bounded DB pool, parallel registry poll, events serialised once) the
orchestrator sustained ~670 requests/s overall (~510 parameter changes/s)
with a median latency of 33 ms for a parameter change, versus ~106 requests/s
and 376 ms before. Not covered: several real hosts, hundreds of live nodes
(the registry poll still re-reads the full inventory every 2 s), media paths.

**Observability** — a trace ID follows every IS-05 connect/disconnect
and generic-proxy request end to end into one replicated log channel, a
"Diagnose" tab in the Flow Editor tails it live and pivots a failed
connection straight to its trace, highlighting every tile it touched.

**Measurement** — `omp-scope` is a timing instrument, not just a
picture/level scope: per-flow MXL transport latency, delay variation,
cadence/dropped-grain counters from the grain origin timestamps,
lip-sync measured on an A/V marker and scored against EBU R 37, held black/freeze/silence alarms,
EBU R 128 loudness with ITU-R BS.1770 true peak. Building it paid for
itself immediately — see "What's in the box" above for the real
clock-drift defect it found (and that has since been root-caused and
fixed).

**Fixed since first reported here:** the MXL writer clock drift above.
`docs/decisions.md` Nachtrag 226/236/237 has the full three-session
investigation trail, for anyone curious how "measured → root-caused →
fixed" actually looked in practice.

**Open** (see "What OpenMediaPlatform does not do" above for the full,
qualified list): RDMA hardware integration (`verbs`/EFA providers,
pending hardware procurement), an NDI gateway, proprietary audio-over-IP
(devices in AES67 mode already run via `omp-aes67-gateway`), and — within the ffmpeg
assistant — keyframe-exact lossless concatenation with per-clip
trimming (today's lossless mode covers whole, untrimmed clips; trimming
still means re-encoding).

## License

Apache License 2.0 — see [`LICENSE`](LICENSE). Vendored third-party
components under `third_party/` (MXL, libfabric) are never committed
to this repository (fetched at build time by `deploy/dev/install-mxl.sh`
and friends) and keep their own upstream licenses (both Apache-2.0/
BSD-or-GPLv2-compatible).

Provided free of charge and "as is" — please read the
[legal notice](docs/RECHTLICHE-HINWEISE.md) (German/English: warranty, liability, patents and codecs). Third-party
attributions: [`THIRD-PARTY-NOTICES.md`](THIRD-PARTY-NOTICES.md); update packages additionally carry the license texts
of all compiled-in libraries under `ui/dist/legal/`.

The optional GStreamer plugin **`avvideofilter`** (frame-rate conversion by
blending, `docs/INSTALLATION.md` §9) is a separate project by
[emcodem](https://github.com/emcodem/avvideofilter), licensed LGPL-2.1-or-later
and shipping its own FFmpeg. It is not part of this repository and not linked
into OMP: the install scripts fetch a pinned, checksum-verified release (or take
it from the offline package) and GStreamer loads it at run time. Many thanks to
emcodem for the plugin and for the original integration proposal. Details and
the other third-party components: [`THIRD-PARTY-NOTICES.md`](THIRD-PARTY-NOTICES.md).

## Related project

For broadcast/GStreamer/playout experience, see `PIPELINE CONTROLLER`
(separate repo, see `CLAUDE.md` for details).
