# Node contract (summary, authoritative: ARCHITECTURE.md section 5)

1. Register with the IS-04 registry (node, device, senders, receivers), then heartbeat every 5 s (`/health/nodes/<id>`; expiry 12 s).
2. Self-description: `GET /descriptor.json` (parameters, methods), `GET`/`PATCH /params/<name>` (body `{"value": …}`), `POST /methods/<name>`.
3. Optional UI: `/ui/manifest.json` and `/ui/bundle.js` as a custom element.
4. Media I/O only via MXL (local, zero copy) or ST 2110. SDK: `omp_mediaio::mxl::{MxlVideoOutput, MxlAudioOutput}`, `SenderSpec{transport: Some(TRANSPORT_MXL), flow: Some(FlowSpec::Video{..})}`.
5. Independent process, restartable on its own. Environment: `OMP_INSTANCE_ID`, `OMP_LABEL`, `OMP_HOST`, `OMP_PORT`, `OMP_REGISTRY_URL`, `OMP_NATS_URL`, `OMP_NODE_API_TOKEN` (if set, require header `X-OMP-Node-Token`).
6. `media_ready` reports whether media actually flows. Without the SDK, publish `{"node_id","label","status","senders","receivers","media_ready"}` on NATS subject `omp.health.<node-id>` every 5 s.

Latency: declare `latency` in the descriptor; honour `setOutputDelay`.
Acceptance: `make contract NODE_URL=...` (tools/contract-check); the GUI import runs the same check.
