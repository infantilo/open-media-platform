# Adding your own media function as a container node

Guide for administrators and authors: how a function that does **not** speak our node contract (for example one from [mxl-stack](MXL-STACK-FUNKTIONEN.md)) runs in OpenMediaPlatform. The function itself is not modified.

**The easiest way is the function directory:** authors describe the function in one file
([guide](../../deploy/function-directory/CONTRIBUTING.md)), administrators import it under **Administration › Function directory**
([MANUAL §9.5](../MANUAL.md)). The manual way described below remains for experiments and special cases.

German version: [EIGENE-FUNKTION-EINBINDEN.md](EIGENE-FUNKTION-EINBINDEN.md).

Building your own node instead (with or without AI)? See [NODE-TUTORIAL.md](../entwicklung/NODE-TUTORIAL.md) (German).

## What the function must provide

- An NMOS node that registers with an IS-04 registry given by env vars (`NMOS_REGISTRY_ADDRESS`/`_PORT`). Its receivers accept IS-05 connections with
  `mxl_domain_id` and `mxl_flow_id` as transport params.
- Web port, NMOS port, advertised host address and label are set by env vars, so each instance gets its own ports.
- The MXL domain is read and written at a path given by env (`MXL_OUTPUT_DOMAIN_DIR`), and the domain id comes from env (`MXL_OUTPUT_DOMAIN_ID`),
  so several functions can share one domain.
- A normal container that can start rootless (`--userns=keep-id`), with one data directory for its settings.
- Optional: `GET /widgets` and `GET /widget/<id>` (embedded UI), `GET /api/v1/config/export` and `POST /api/v1/config/import` (save state).

## Steps

1. **Get the image.** The import only checks that it exists locally; otherwise it answers 422. Offline: load an archive with `podman load -i <file>.tar`.
   ```
   podman pull ghcr.io/leeo86/mxl-color-corrector:1.2.3
   ```
2. **Write a catalog entry** (JSON, template below). Values in `env` may contain placeholders that OMP fills in per instance: `{{port}}` (web port),
   `{{extraPort}}` (NMOS port), `{{hostIP}}`, `{{registryHost}}`, `{{registryPort}}`, `{{instance}}`, `{{label}}`, `{{mxlDomain}}`, `{{domainID}}`, `{{uiOrigins}}`.
   They are replaced only in the catalog's `env`, never in options or start data.
3. **Import it** as administrator, with the entry saved as `entry.json`:
   ```
   TOKEN=$(curl -s -X POST http://<omp-host>:8000/api/v1/auth/login \
     -H 'Content-Type: application/json' \
     -d '{"username":"<admin>","password":"<password>"}' | jq -r .token)
   curl -X POST http://<omp-host>:8000/api/v1/catalog \
     -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' -d @entry.json
   ```
   Alternatively point `OMP_CATALOG_PATH` at a catalog file. To remove an entry: `DELETE /api/v1/catalog/<type>`.
4. **Start an instance** from the node catalog in the UI (Start dialog) or with `POST /api/v1/instances`. The function appears in the Flow Editor, registers its
   NMOS node and can be connected with IS-05. If it serves widgets, they show up in the property panel and the operator view.

## Template

```json
{
  "type": "my-function",
  "label": "My Function",
  "runner": "podman",
  "image": "ghcr.io/me/my-function:1.0.0",
  "foreign": true,
  "vendor": "Example Author",
  "softwareVersion": "1.0.0",
  "license": "Apache-2.0",
  "env": {
    "NMOS_REGISTRY_ADDRESS": "{{registryHost}}",
    "NMOS_REGISTRY_PORT": "{{registryPort}}",
    "NMOS_QUERY_ADDRESS": "{{registryHost}}",
    "NMOS_QUERY_PORT": "{{registryPort}}",
    "NMOS_DNS_SD": "false",
    "NMOS_HOST_ADDRESS": "{{hostIP}}",
    "NMOS_SEED": "omp-{{instance}}",
    "NMOS_LABEL": "{{label}}",
    "NMOS_TAGS": "{\"urn:x-omp:instance\":[\"{{instance}}\"]}",
    "WEB_PORT": "{{port}}",
    "NMOS_PORT": "{{extraPort}}",
    "MXL_OUTPUT_DOMAIN_DIR": "{{mxlDomain}}",
    "MXL_OUTPUT_DOMAIN_ID": "{{domainID}}",
    "WIDGET_FRAME_ANCESTORS": "{{uiOrigins}}"
  },
  "mxlAccess": true,
  "mxlMountPath": "/Volumes/mxl",
  "hostNetwork": true,
  "extraPort": true,
  "keepId": true,
  "dataDir": "/config",
  "foreignState": false
}
```

| Field | Effect |
| --- | --- |
| `vendor`, `softwareVersion`, `license` | where the function comes from. **Required** for every third-party entry; the import is rejected without them |
| `foreign` | the import skips the check against our node contract |
| `mxlAccess`, `mxlMountPath` | the shared MXL domain appears in the container at the path the function expects |
| `hostNetwork` | container runs on the host network |
| `extraPort` | reserves the NMOS port (`{{extraPort}}`) |
| `version` | needed to distribute the function to other hosts (letters, digits, `.`, `_`, `-`) |
| `keepId` | lets rootless Podman write to the domain |
| `gpu` | optional: `"nvidia"` (all NVIDIA cards via CDI, needs the NVIDIA Container Toolkit on the machine) or `"dri"` (Intel/AMD, render nodes under `/dev/dri`). Placement does not take into account whether a host has a GPU. NVIDIA is untested for lack of hardware |
| `dataDir` | persistent data directory for settings |
| `foreignState` | `true`: save/restore state through `config/export`/`import` (only if the function's import is stable) |
| `NMOS_TAGS` | the tag `urn:x-omp:instance` ties the NMOS node to the instance that was started |

Complete examples: `deploy/mxl-stack/catalog.json`.

## Troubleshooting

- Start fails with "domain_def.json … does not match": the entry lacks `MXL_OUTPUT_DOMAIN_ID={{domainID}}`.
- Some functions refuse the NMOS address `127.0.0.1`: use `{{hostIP}}` (`OMP_HOST_IP` overrides it).
- After changing an entry, delete it, import it again and restart the instance; existing instances keep the old environment.
- The receiver stays "waiting": its IS-05 `active` must show `mxl_flow_id`. OMP sends it from the sender when connecting; see "Verbindungen und gespeicherter Zustand" in [MXL-STACK-FUNKTIONEN.md](MXL-STACK-FUNKTIONEN.md).
- A widget shows "content blocked" (the property panel says so itself, with a "Reload page" button): the page's security policy only knows the ports that were running when it loaded; reload the OMP page once after starting a new function instance.
- After manual tests `/dev/shm/omp-mxl/domain_def.json` may be left over and break the next start: delete it.

## Limits

On remote hosts the fields work as they do locally; the requirements are listed under "Grenzen" in MXL-STACK-FUNKTIONEN.md (German). The web interfaces of the functions have no OMP login. Details and decisions:
[MXL-STACK-FUNKTIONEN.md](MXL-STACK-FUNKTIONEN.md), `docs/decisions.md` (2026-12-09).
