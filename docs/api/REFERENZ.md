# Alle Routen des Orchestrators

Erzeugt aus der Routentabelle — nicht von Hand ändern (`go test ./internal/httpapi -run Reference -update-api`).
**Zugang:** `offen`, `Anmeldung` oder das nötige Recht. **Dienst:** Freigabe eines Dienstzugangs; leer = gesperrt.
**Stufe:** nur `stable` hat eine Zusage ([README](README.md)); Beschreibung der Felder: [openapi.json](openapi.json) und `GET /api/v1/openapi.json`.

## access-rules

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/access-rules` | configure |  | internal |
| POST | `/api/v1/access-rules` | configure |  | internal |
| GET | `/api/v1/access-rules/effective` | configure |  | internal |
| DELETE | `/api/v1/access-rules/{id}` | configure |  | internal |
| PUT | `/api/v1/access-rules/{id}` | configure |  | internal |

## admin

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/admin/agent-access` | eigene Prüfung |  | internal |
| GET | `/api/v1/admin/agent-access/settings` | eigene Prüfung |  | internal |
| PUT | `/api/v1/admin/agent-access/settings` | eigene Prüfung |  | internal |
| DELETE | `/api/v1/admin/agent-access/{id}` | eigene Prüfung |  | internal |
| GET | `/api/v1/admin/audit-log` | admin |  | internal |
| POST | `/api/v1/admin/auth/rotate-signing-key` | admin |  | internal |
| POST | `/api/v1/admin/backup` | admin |  | internal |
| GET | `/api/v1/admin/backups` | admin |  | internal |
| POST | `/api/v1/admin/backups/upload` | admin |  | internal |
| GET | `/api/v1/admin/backups/{name}` | admin |  | internal |
| GET | `/api/v1/admin/clients` | admin |  | internal |
| POST | `/api/v1/admin/clients/{id}/disconnect` | admin |  | internal |
| GET | `/api/v1/admin/cluster-rollout` | admin |  | internal |
| POST | `/api/v1/admin/cluster-rollout` | admin |  | internal |
| POST | `/api/v1/admin/cluster-rollout/cancel` | admin |  | internal |
| POST | `/api/v1/admin/cluster-rollout/resume` | admin |  | internal |
| GET | `/api/v1/admin/db-health` | admin |  | internal |
| GET | `/api/v1/admin/feature-grants` | admin |  | internal |
| POST | `/api/v1/admin/feature-grants` | admin |  | internal |
| DELETE | `/api/v1/admin/feature-grants/{id}` | admin |  | internal |
| POST | `/api/v1/admin/hosts/bootstrap-tokens` | admin |  | internal |
| DELETE | `/api/v1/admin/hosts/{id}` | admin |  | internal |
| DELETE | `/api/v1/admin/hosts/{id}/maintenance` | admin |  | internal |
| POST | `/api/v1/admin/hosts/{id}/maintenance` | admin |  | internal |
| POST | `/api/v1/admin/hosts/{id}/rotate-key` | admin |  | internal |
| GET | `/api/v1/admin/is10` | admin |  | internal |
| DELETE | `/api/v1/admin/is10/clients/{id}` | admin |  | internal |
| POST | `/api/v1/admin/is10/initial-tokens` | admin |  | internal |
| POST | `/api/v1/admin/is10/rotate-key` | admin |  | internal |
| GET | `/api/v1/admin/media-versions` | admin |  | internal |
| GET | `/api/v1/admin/mxl/domains` | admin |  | internal |
| POST | `/api/v1/admin/mxl/domains` | admin |  | internal |
| DELETE | `/api/v1/admin/mxl/domains/{name}` | admin |  | internal |
| GET | `/api/v1/admin/mxl/flows` | admin |  | internal |
| GET | `/api/v1/admin/node-versions` | admin |  | internal |
| POST | `/api/v1/admin/node-versions/rescan` | admin |  | internal |
| PUT | `/api/v1/admin/node-versions/{name}/productive` | admin |  | internal |
| GET | `/api/v1/admin/node-versions/{name}/rollout` | admin |  | internal |
| POST | `/api/v1/admin/node-versions/{name}/rollout` | admin |  | internal |
| DELETE | `/api/v1/admin/node-versions/{name}/{id}` | admin |  | internal |
| GET | `/api/v1/admin/profile` | admin |  | internal |
| GET | `/api/v1/admin/restart` | admin |  | internal |
| POST | `/api/v1/admin/restart` | admin |  | internal |
| GET | `/api/v1/admin/restart/plan` | admin |  | internal |
| POST | `/api/v1/admin/restore` | admin |  | internal |
| GET | `/api/v1/admin/role-bindings` | admin |  | internal |
| POST | `/api/v1/admin/role-bindings` | admin |  | internal |
| DELETE | `/api/v1/admin/role-bindings/{id}` | admin |  | internal |
| GET | `/api/v1/admin/selftest` | admin |  | internal |
| GET | `/api/v1/admin/service-access` | eigene Prüfung |  | internal |
| POST | `/api/v1/admin/service-access` | eigene Prüfung |  | internal |
| DELETE | `/api/v1/admin/service-access/{id}` | eigene Prüfung |  | internal |
| POST | `/api/v1/admin/service-access/{id}/rotate` | eigene Prüfung |  | internal |
| DELETE | `/api/v1/admin/settings/alert-mail` | admin |  | internal |
| GET | `/api/v1/admin/settings/alert-mail` | admin |  | internal |
| PUT | `/api/v1/admin/settings/alert-mail` | admin |  | internal |
| POST | `/api/v1/admin/settings/alert-mail/status-preview` | admin |  | internal |
| POST | `/api/v1/admin/settings/alert-mail/test` | admin |  | internal |
| POST | `/api/v1/admin/settings/check-path` | admin |  | internal |
| GET | `/api/v1/admin/settings/nodes` | admin |  | internal |
| PUT | `/api/v1/admin/settings/nodes/{type}/{key}` | admin |  | internal |
| GET | `/api/v1/admin/settings/system` | admin |  | internal |
| PUT | `/api/v1/admin/settings/system/{key}` | admin |  | internal |
| GET | `/api/v1/admin/storage-locations` | admin |  | internal |
| POST | `/api/v1/admin/storage-locations` | admin |  | internal |
| DELETE | `/api/v1/admin/storage-locations/{id}` | admin |  | internal |
| PUT | `/api/v1/admin/storage-locations/{id}` | admin |  | internal |
| GET | `/api/v1/admin/support-access` | admin |  | internal |
| POST | `/api/v1/admin/support-access` | admin |  | internal |
| DELETE | `/api/v1/admin/support-access/{id}` | admin |  | internal |
| GET | `/api/v1/admin/support-bundle` | admin |  | internal |
| POST | `/api/v1/admin/support/analyze` | admin |  | internal |
| GET | `/api/v1/admin/trends` | admin |  | internal |
| GET | `/api/v1/admin/updates` | admin |  | internal |
| POST | `/api/v1/admin/updates/restart-outdated` | admin |  | internal |
| POST | `/api/v1/admin/updates/upload` | admin |  | internal |
| DELETE | `/api/v1/admin/updates/{id}` | admin |  | internal |
| POST | `/api/v1/admin/updates/{id}/apply` | admin |  | internal |
| POST | `/api/v1/admin/updates/{id}/distribute` | admin |  | internal |

## agent-access

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/agent-access` | eigene Prüfung |  | internal |
| POST | `/api/v1/agent-access` | eigene Prüfung |  | internal |
| DELETE | `/api/v1/agent-access/{id}` | eigene Prüfung |  | internal |

## agent-actions

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/agent-actions` | eigene Prüfung |  | internal |
| POST | `/api/v1/agent-actions` | eigene Prüfung |  | internal |
| POST | `/api/v1/agent-actions/{id}/approve` | eigene Prüfung |  | internal |
| POST | `/api/v1/agent-actions/{id}/reject` | eigene Prüfung |  | internal |

## agent-proposals

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/agent-proposals` | eigene Prüfung |  | internal |
| POST | `/api/v1/agent-proposals` | eigene Prüfung |  | internal |
| POST | `/api/v1/agent-proposals/validate` | eigene Prüfung |  | internal |
| GET | `/api/v1/agent-proposals/{id}` | eigene Prüfung |  | internal |
| POST | `/api/v1/agent-proposals/{id}/accept` | eigene Prüfung |  | internal |
| POST | `/api/v1/agent-proposals/{id}/discard` | eigene Prüfung |  | internal |

## alarms

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| DELETE | `/api/v1/alarms/acks` | operate |  | internal |
| GET | `/api/v1/alarms/acks` | Anmeldung |  | internal |
| PUT | `/api/v1/alarms/acks` | operate |  | internal |

## asset-fields

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/asset-fields` | Anmeldung |  | internal |
| POST | `/api/v1/asset-fields` | admin |  | internal |
| DELETE | `/api/v1/asset-fields/{id}` | admin |  | internal |
| PUT | `/api/v1/asset-fields/{id}` | admin |  | internal |

## asset-lifecycle

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/asset-lifecycle` | Anmeldung |  | internal |

## asset-links

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| DELETE | `/api/v1/asset-links/{id}` | operate |  | internal |

## asset-relationships

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| POST | `/api/v1/asset-relationships` | operate |  | internal |
| DELETE | `/api/v1/asset-relationships/{id}` | operate |  | internal |

## asset-versions

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/asset-versions/{id}` | Anmeldung |  | internal |
| POST | `/api/v1/asset-versions/{id}/archive` | configure |  | internal |
| GET | `/api/v1/asset-versions/{id}/links` | Anmeldung |  | internal |
| POST | `/api/v1/asset-versions/{id}/publish` | configure |  | internal |
| GET | `/api/v1/asset-versions/{id}/representations` | Anmeldung |  | internal |
| POST | `/api/v1/asset-versions/{id}/representations` | configure |  | internal |
| POST | `/api/v1/asset-versions/{id}/upload-url` | configure |  | internal |

## assets

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/assets` | Anmeldung |  | stable |
| POST | `/api/v1/assets` | configure |  | stable |
| POST | `/api/v1/assets/purge-deleted` | admin |  | internal |
| GET | `/api/v1/assets/search` | Anmeldung |  | internal |
| GET | `/api/v1/assets/{id}` | Anmeldung |  | stable |
| GET | `/api/v1/assets/{id}/ebucore` | Anmeldung |  | internal |
| POST | `/api/v1/assets/{id}/ebucore` | operate |  | internal |
| PUT | `/api/v1/assets/{id}/metadata` | operate |  | internal |
| GET | `/api/v1/assets/{id}/relationships` | Anmeldung |  | internal |
| POST | `/api/v1/assets/{id}/status` | operate |  | internal |
| GET | `/api/v1/assets/{id}/versions` | Anmeldung |  | internal |
| POST | `/api/v1/assets/{id}/versions` | configure |  | internal |

## audio-rules

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/audio-rules` | Anmeldung |  | internal |
| PUT | `/api/v1/audio-rules` | admin |  | internal |
| DELETE | `/api/v1/audio-rules/channel/{id}` | admin |  | internal |
| GET | `/api/v1/audio-rules/channel/{id}` | Anmeldung |  | internal |
| PUT | `/api/v1/audio-rules/channel/{id}` | admin |  | internal |
| POST | `/api/v1/audio-rules/channel/{id}/targets` | nur die an den Channel gebundene Automation |  | internal |
| GET | `/api/v1/audio-rules/default` | Anmeldung |  | internal |
| POST | `/api/v1/audio-rules/simulate` | jeder Angemeldete; keine weitere Prüfung (rechnet nur) |  | internal |

## auth

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/auth/directory` | admin |  | internal |
| PUT | `/api/v1/auth/directory` | admin |  | internal |
| DELETE | `/api/v1/auth/directory/mappings` | admin |  | internal |
| GET | `/api/v1/auth/directory/mappings` | admin |  | internal |
| POST | `/api/v1/auth/directory/mappings` | admin |  | internal |
| POST | `/api/v1/auth/directory/test` | admin |  | internal |
| POST | `/api/v1/auth/login` | eigene Prüfung |  | stable |
| POST | `/api/v1/auth/logout` | eigene Prüfung |  | internal |
| POST | `/api/v1/auth/session` | eigene Prüfung |  | internal |
| POST | `/api/v1/auth/support-login` | eigene Prüfung |  | internal |
| GET | `/api/v1/auth/users` | admin |  | internal |
| POST | `/api/v1/auth/users` | admin |  | internal |
| DELETE | `/api/v1/auth/users/{name}` | admin |  | internal |
| PUT | `/api/v1/auth/users/{name}/org` | admin |  | internal |
| PUT | `/api/v1/auth/users/{name}/password` | admin |  | internal |
| POST | `/api/v1/auth/users/{name}/revoke-sessions` | admin |  | internal |
| GET | `/api/v1/auth/whoami` | eigene Prüfung |  | internal |

## außerhalb von /api/v1

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| ANY | `/` | eigene Prüfung |  | internal |
| POST | `/federation/v1/hello` | offen |  | internal |
| GET | `/federation/v1/material/{id}` | offen |  | internal |
| POST | `/federation/v1/media` | offen |  | internal |
| POST | `/federation/v1/pair` | offen |  | internal |
| POST | `/federation/v1/sync` | offen |  | internal |
| GET | `/healthz` | eigene Prüfung |  | internal |
| GET | `/metrics` | eigene Prüfung |  | internal |

## billing

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/billing/assignments` | admin |  | internal |
| PUT | `/api/v1/billing/assignments` | admin |  | internal |
| GET | `/api/v1/billing/closings` | admin |  | internal |
| POST | `/api/v1/billing/closings` | admin |  | internal |
| DELETE | `/api/v1/billing/closings/{month}` | admin |  | internal |
| GET | `/api/v1/billing/cost-centers` | Anmeldung |  | internal |
| POST | `/api/v1/billing/cost-centers` | admin |  | internal |
| DELETE | `/api/v1/billing/cost-centers/{id}` | admin |  | internal |
| PUT | `/api/v1/billing/cost-centers/{id}` | admin |  | internal |
| GET | `/api/v1/billing/items` | admin |  | internal |
| POST | `/api/v1/billing/items` | admin |  | internal |
| DELETE | `/api/v1/billing/items/{id}` | admin |  | internal |
| PUT | `/api/v1/billing/items/{id}` | admin |  | internal |
| PUT | `/api/v1/billing/rates` | admin |  | internal |
| POST | `/api/v1/billing/rebook` | admin |  | internal |
| GET | `/api/v1/billing/report` | admin |  | internal |
| GET | `/api/v1/billing/report.csv` | admin |  | internal |
| GET | `/api/v1/billing/subjects` | admin |  | internal |
| GET | `/api/v1/billing/tariffs` | admin |  | internal |
| PUT | `/api/v1/billing/tariffs` | admin |  | internal |
| GET | `/api/v1/billing/tariffs/versions` | admin |  | internal |
| DELETE | `/api/v1/billing/tariffs/versions/{validFrom}` | admin |  | internal |

## catalog

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/catalog` | Anmeldung |  | stable |
| POST | `/api/v1/catalog` | admin |  | internal |
| GET | `/api/v1/catalog/distribution` | Anmeldung |  | internal |
| DELETE | `/api/v1/catalog/{type}` | admin |  | internal |
| DELETE | `/api/v1/catalog/{type}/hosts` | admin |  | internal |
| POST | `/api/v1/catalog/{type}/hosts` | admin |  | internal |
| POST | `/api/v1/catalog/{type}/hosts/retry` | admin |  | internal |

## cleanup

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/cleanup/logs` | admin |  | internal |
| POST | `/api/v1/cleanup/logs/rotate` | admin |  | internal |
| GET | `/api/v1/cleanup/overview` | admin |  | internal |
| GET | `/api/v1/cleanup/retention` | admin |  | internal |
| POST | `/api/v1/cleanup/retention/run` | admin |  | internal |
| PUT | `/api/v1/cleanup/settings/{key}` | admin |  | internal |

## clients

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| PUT | `/api/v1/clients/devices` | jeder Angemeldete, wirkt nur auf die eigene Verbindung |  | internal |

## cloud

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/cloud/costs` | Anmeldung |  | internal |
| POST | `/api/v1/cloud/estimate` | jeder Angemeldete; keine weitere Prüfung (rechnet nur) |  | internal |
| GET | `/api/v1/cloud/hosts` | Anmeldung |  | internal |
| POST | `/api/v1/cloud/hosts/{id}/release` | admin |  | internal |
| GET | `/api/v1/cloud/policies` | Anmeldung |  | internal |
| PUT | `/api/v1/cloud/policies/{pool}` | admin |  | internal |
| GET | `/api/v1/cloud/pricing` | Anmeldung |  | internal |
| GET | `/api/v1/cloud/reservations` | Anmeldung |  | internal |
| POST | `/api/v1/cloud/reservations` | admin |  | internal |
| DELETE | `/api/v1/cloud/reservations/{id}` | admin |  | internal |
| GET | `/api/v1/cloud/suggestions` | Anmeldung |  | internal |
| DELETE | `/api/v1/cloud/suggestions/{id}` | admin |  | internal |
| POST | `/api/v1/cloud/suggestions/{id}/accept` | admin |  | internal |

## cluster

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| DELETE | `/api/v1/cluster/emergency-solo` | admin |  | internal |
| POST | `/api/v1/cluster/emergency-solo` | admin |  | internal |
| POST | `/api/v1/cluster/join` | admin |  | internal |
| DELETE | `/api/v1/cluster/members/{id}` | admin |  | internal |
| GET | `/api/v1/cluster/status` | Anmeldung |  | internal |

## collections

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/collections` | Anmeldung |  | internal |
| POST | `/api/v1/collections` | configure |  | internal |
| DELETE | `/api/v1/collections/{id}` | configure |  | internal |
| GET | `/api/v1/collections/{id}` | Anmeldung |  | internal |
| PUT | `/api/v1/collections/{id}` | configure |  | internal |
| GET | `/api/v1/collections/{id}/members` | Anmeldung |  | internal |
| POST | `/api/v1/collections/{id}/members` | operate |  | internal |
| DELETE | `/api/v1/collections/{id}/members/{assetId}` | operate |  | internal |

## diag

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/diag/fit` | view |  | internal |
| GET | `/api/v1/diag/flows` | admin |  | internal |
| POST | `/api/v1/diag/linetest` | operate |  | internal |
| GET | `/api/v1/diag/probes` | view |  | internal |
| POST | `/api/v1/diag/probes` | operate |  | internal |
| DELETE | `/api/v1/diag/probes/{id}` | operate |  | internal |
| GET | `/api/v1/diag/series` | admin |  | internal |

## directory

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/directory` | Anmeldung |  | internal |

## domain-audit-log

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/domain-audit-log` | admin |  | internal |

## errorcodes

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/errorcodes` | Anmeldung |  | internal |

## event-catalog

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/event-catalog` | Anmeldung |  | internal |
| POST | `/api/v1/event-catalog/test-filter` | jeder Angemeldete; keine weitere Prüfung (rechnet nur) |  | internal |

## events

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/events` | Anmeldung |  | stable |

## ext

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/ext` | Anmeldung |  | internal |
| GET | `/api/v1/ext/{svc}/_m/{token}/{name...}` | offen |  | internal |
| POST | `/api/v1/ext/{svc}/_media-url` | Funktionsrecht laut Manifest des Dienstes |  | internal |
| GET | `/api/v1/ext/{svc}/_ui/{file...}` | offen |  | internal |
| DELETE | `/api/v1/ext/{svc}/{rest...}` | Funktionsrecht laut Manifest des Dienstes |  | internal |
| GET | `/api/v1/ext/{svc}/{rest...}` | Anmeldung |  | internal |
| PATCH | `/api/v1/ext/{svc}/{rest...}` | Funktionsrecht laut Manifest des Dienstes |  | internal |
| POST | `/api/v1/ext/{svc}/{rest...}` | Funktionsrecht laut Manifest des Dienstes |  | internal |
| PUT | `/api/v1/ext/{svc}/{rest...}` | Funktionsrecht laut Manifest des Dienstes |  | internal |

## features

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/features` | Anmeldung |  | internal |

## federation

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/federation/bookings` | eigene Prüfung |  | internal |
| POST | `/api/v1/federation/bookings` | eigene Prüfung |  | internal |
| DELETE | `/api/v1/federation/bookings/{partner}/{id}` | eigene Prüfung |  | internal |
| POST | `/api/v1/federation/bookings/{partner}/{id}/decide` | eigene Prüfung |  | internal |
| PUT | `/api/v1/federation/bookings/{partner}/{id}/return` | eigene Prüfung |  | internal |
| GET | `/api/v1/federation/identity` | eigene Prüfung |  | internal |
| PUT | `/api/v1/federation/identity` | eigene Prüfung |  | internal |
| POST | `/api/v1/federation/identity/reset` | eigene Prüfung |  | internal |
| POST | `/api/v1/federation/invites` | eigene Prüfung |  | internal |
| GET | `/api/v1/federation/material` | eigene Prüfung |  | internal |
| POST | `/api/v1/federation/material` | eigene Prüfung |  | internal |
| DELETE | `/api/v1/federation/material/{partner}/{id}` | eigene Prüfung |  | internal |
| POST | `/api/v1/federation/material/{partner}/{id}/fetch` | eigene Prüfung |  | internal |
| GET | `/api/v1/federation/offers` | eigene Prüfung |  | internal |
| POST | `/api/v1/federation/offers` | eigene Prüfung |  | internal |
| DELETE | `/api/v1/federation/offers/{id}` | eigene Prüfung |  | internal |
| PUT | `/api/v1/federation/offers/{id}` | eigene Prüfung |  | internal |
| GET | `/api/v1/federation/outputs` | eigene Prüfung |  | internal |
| GET | `/api/v1/federation/partners` | eigene Prüfung |  | internal |
| POST | `/api/v1/federation/partners` | eigene Prüfung |  | internal |
| DELETE | `/api/v1/federation/partners/{id}` | eigene Prüfung |  | internal |
| POST | `/api/v1/federation/partners/{id}/accept-state` | eigene Prüfung |  | internal |
| POST | `/api/v1/federation/partners/{id}/confirm` | eigene Prüfung |  | internal |
| PUT | `/api/v1/federation/partners/{id}/level` | eigene Prüfung |  | internal |
| GET | `/api/v1/federation/returns/sources` | eigene Prüfung |  | internal |

## files

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/files/asset-states` | Anmeldung |  | internal |
| POST | `/api/v1/files/assets` | eigene Prüfung |  | internal |
| GET | `/api/v1/files/assets/{id}` | Anmeldung |  | internal |
| POST | `/api/v1/files/assets/{id}/attach` | eigene Prüfung |  | internal |
| POST | `/api/v1/files/check` | eigene Prüfung |  | internal |
| GET | `/api/v1/files/cleanup/meta` | eigene Prüfung |  | internal |
| POST | `/api/v1/files/cleanup/preview` | eigene Prüfung |  | internal |
| GET | `/api/v1/files/cleanup/rules` | eigene Prüfung |  | internal |
| POST | `/api/v1/files/cleanup/rules` | eigene Prüfung |  | internal |
| DELETE | `/api/v1/files/cleanup/rules/{id}` | eigene Prüfung |  | internal |
| PUT | `/api/v1/files/cleanup/rules/{id}` | eigene Prüfung |  | internal |
| POST | `/api/v1/files/cleanup/rules/{id}/run` | eigene Prüfung |  | internal |
| GET | `/api/v1/files/cleanup/runs` | eigene Prüfung |  | internal |
| GET | `/api/v1/files/config` | eigene Prüfung |  | internal |
| PUT | `/api/v1/files/config` | eigene Prüfung |  | internal |
| POST | `/api/v1/files/delete` | eigene Prüfung |  | internal |
| POST | `/api/v1/files/delete/preview` | eigene Prüfung |  | internal |
| GET | `/api/v1/files/list` | eigene Prüfung |  | internal |
| GET | `/api/v1/files/orphans` | eigene Prüfung |  | internal |
| GET | `/api/v1/files/roots` | eigene Prüfung |  | internal |
| POST | `/api/v1/files/roots` | eigene Prüfung |  | internal |
| DELETE | `/api/v1/files/roots/{id}` | eigene Prüfung |  | internal |
| PUT | `/api/v1/files/roots/{id}` | eigene Prüfung |  | internal |
| POST | `/api/v1/files/transfer` | eigene Prüfung |  | internal |
| POST | `/api/v1/files/transfer/preview` | eigene Prüfung |  | internal |
| GET | `/api/v1/files/transfers` | eigene Prüfung |  | internal |
| POST | `/api/v1/files/transfers/{id}/cancel` | eigene Prüfung |  | internal |
| GET | `/api/v1/files/trash` | eigene Prüfung |  | internal |
| POST | `/api/v1/files/trash/purge` | eigene Prüfung |  | internal |
| POST | `/api/v1/files/trash/restore` | eigene Prüfung |  | internal |
| POST | `/api/v1/files/upload` | eigene Prüfung |  | internal |

## freezes

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/freezes` | admin |  | internal |
| POST | `/api/v1/freezes` | operate |  | internal |
| DELETE | `/api/v1/freezes/{id}` | admin |  | internal |
| GET | `/api/v1/freezes/{id}/analysis` | admin |  | internal |
| GET | `/api/v1/freezes/{id}/download` | admin |  | internal |

## function-directory

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/function-directory` | admin |  | internal |
| POST | `/api/v1/function-directory/imports` | admin |  | internal |
| POST | `/api/v1/function-directory/sources` | admin |  | internal |
| DELETE | `/api/v1/function-directory/sources/{id}` | admin |  | internal |
| POST | `/api/v1/function-directory/sources/{id}/refresh` | admin |  | internal |

## graph

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/graph` | Anmeldung |  | stable |
| POST | `/api/v1/graph/domain-bridges` | admin |  | internal |
| POST | `/api/v1/graph/edges` | eigene Prüfung |  | stable |
| DELETE | `/api/v1/graph/edges/{id}` | eigene Prüfung |  | internal |
| GET | `/api/v1/graph/network` | Anmeldung |  | internal |

## groups

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/groups` | admin |  | internal |
| POST | `/api/v1/groups` | admin |  | internal |
| DELETE | `/api/v1/groups/{id}` | admin |  | internal |
| GET | `/api/v1/groups/{id}` | admin |  | internal |
| PUT | `/api/v1/groups/{id}` | admin |  | internal |
| GET | `/api/v1/groups/{id}/members` | admin |  | internal |
| POST | `/api/v1/groups/{id}/members` | admin |  | internal |
| DELETE | `/api/v1/groups/{id}/members/{username}` | admin |  | internal |

## host-catalog

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/host-catalog/{id}` | eigene Prüfung |  | internal |

## host-updates

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/host-updates/{id}` | eigene Prüfung |  | internal |

## hosts

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/hosts` | Anmeldung |  | stable |
| GET | `/api/v1/hosts/local` | Anmeldung |  | internal |
| POST | `/api/v1/hosts/register` | eigene Prüfung |  | internal |
| GET | `/api/v1/hosts/software` | Anmeldung |  | internal |
| GET | `/api/v1/hosts/{id}/cards` | Anmeldung |  | internal |
| POST | `/api/v1/hosts/{id}/cards/manual` | admin |  | internal |
| DELETE | `/api/v1/hosts/{id}/cards/manual/{device}` | admin |  | internal |
| GET | `/api/v1/hosts/{id}/metrics/history` | Anmeldung |  | internal |

## human-tasks

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/human-tasks` | Anmeldung |  | internal |
| GET | `/api/v1/human-tasks/{id}` | Anmeldung |  | internal |
| POST | `/api/v1/human-tasks/{id}/assign` | eigene Prüfung |  | internal |
| POST | `/api/v1/human-tasks/{id}/complete` | eigene Prüfung |  | internal |

## incidents

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/incidents` | view |  | internal |
| POST | `/api/v1/incidents/{id}/{action}` | operate |  | internal |

## info

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/info` | offen |  | stable |

## ingest

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| POST | `/api/v1/ingest/adhoc` | eigene Prüfung |  | internal |
| GET | `/api/v1/ingest/capacity` | Anmeldung |  | internal |
| GET | `/api/v1/ingest/config` | Anmeldung |  | internal |
| PUT | `/api/v1/ingest/config` | admin |  | internal |
| GET | `/api/v1/ingest/jobs` | Anmeldung |  | internal |
| GET | `/api/v1/ingest/jobs/{id}` | Anmeldung |  | internal |
| POST | `/api/v1/ingest/jobs/{id}/cancel` | eigene Prüfung |  | internal |
| POST | `/api/v1/ingest/jobs/{id}/readmit` | eigene Prüfung |  | internal |
| POST | `/api/v1/ingest/jobs/{id}/reschedule` | eigene Prüfung |  | internal |
| POST | `/api/v1/ingest/plan` | jeder Angemeldete; keine weitere Prüfung (rechnet nur) |  | internal |
| GET | `/api/v1/ingest/schedules` | Anmeldung |  | internal |
| POST | `/api/v1/ingest/schedules` | eigene Prüfung |  | internal |
| DELETE | `/api/v1/ingest/schedules/{id}` | eigene Prüfung |  | internal |
| GET | `/api/v1/ingest/schedules/{id}` | Anmeldung |  | internal |
| PUT | `/api/v1/ingest/schedules/{id}` | eigene Prüfung |  | internal |
| GET | `/api/v1/ingest/schedules/{id}/preview` | Anmeldung |  | internal |
| GET | `/api/v1/ingest/sources` | Anmeldung |  | internal |

## instances

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/instances` | Anmeldung |  | stable |
| POST | `/api/v1/instances` | admin |  | internal |
| DELETE | `/api/v1/instances/{id}` | admin |  | internal |
| PATCH | `/api/v1/instances/{id}` | admin |  | internal |
| POST | `/api/v1/instances/{id}/domain` | admin |  | internal |
| POST | `/api/v1/instances/{id}/migrate` | admin |  | internal |
| GET | `/api/v1/instances/{id}/migrate-preview` | admin |  | internal |
| POST | `/api/v1/instances/{id}/restart` | admin |  | internal |
| POST | `/api/v1/instances/{id}/service-token` | eigene Prüfung |  | internal |

## jobs

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/jobs` | eigene Prüfung |  | internal |
| POST | `/api/v1/jobs` | eigene Prüfung |  | internal |
| GET | `/api/v1/jobs/calibration` | eigene Prüfung |  | internal |
| POST | `/api/v1/jobs/calibration/apply` | eigene Prüfung |  | internal |
| GET | `/api/v1/jobs/config` | eigene Prüfung |  | internal |
| PUT | `/api/v1/jobs/config` | eigene Prüfung |  | internal |
| POST | `/api/v1/jobs/filtercheck` | eigene Prüfung |  | internal |
| POST | `/api/v1/jobs/frame` | eigene Prüfung |  | internal |
| GET | `/api/v1/jobs/hosts` | eigene Prüfung |  | internal |
| POST | `/api/v1/jobs/preview` | eigene Prüfung |  | internal |
| DELETE | `/api/v1/jobs/{id}` | eigene Prüfung |  | internal |
| GET | `/api/v1/jobs/{id}` | eigene Prüfung |  | internal |

## kpi

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/kpi/media` | Anmeldung |  | internal |

## layouts

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/layouts/{name}` | Anmeldung |  | internal |
| PUT | `/api/v1/layouts/{name}` | configure |  | internal |

## logs

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/logs` | admin |  | internal |
| GET | `/api/v1/logs/summary` | admin |  | internal |

## mcr

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/mcr/alarms/history` | Anmeldung |  | internal |
| GET | `/api/v1/mcr/events` | Anmeldung |  | internal |
| POST | `/api/v1/mcr/events` | eigene Prüfung |  | internal |
| DELETE | `/api/v1/mcr/events/{id}` | MCR-Recht „bearbeiten“: Verwaltung oder Leitung des Events |  | internal |
| GET | `/api/v1/mcr/events/{id}` | Anmeldung |  | internal |
| PUT | `/api/v1/mcr/events/{id}` | MCR-Recht „bearbeiten“: Verwaltung oder Leitung des Events |  | internal |
| POST | `/api/v1/mcr/events/{id}/alarm-pip` | MCR-Recht „testen“: Verwaltung, Live-Recht oder Leitung/Technik des Events |  | internal |
| GET | `/api/v1/mcr/events/{id}/alarms` | Anmeldung |  | internal |
| POST | `/api/v1/mcr/events/{id}/alarms/{alarmId}/ack` | MCR-Recht „testen“: Verwaltung, Live-Recht oder Leitung/Technik des Events |  | internal |
| POST | `/api/v1/mcr/events/{id}/duplicate` | eigene Prüfung |  | internal |
| PUT | `/api/v1/mcr/events/{id}/lines/{lineId}/avsync` | MCR-Recht „testen“: Verwaltung, Live-Recht oder Leitung/Technik des Events |  | internal |
| POST | `/api/v1/mcr/events/{id}/lines/{lineId}/measure` | MCR-Recht „testen“: Verwaltung, Live-Recht oder Leitung/Technik des Events |  | internal |
| POST | `/api/v1/mcr/events/{id}/lines/{lineId}/monitor` | MCR-Recht „testen“: Verwaltung, Live-Recht oder Leitung/Technik des Events |  | internal |
| PUT | `/api/v1/mcr/events/{id}/members` | eigene Prüfung |  | internal |
| GET | `/api/v1/mcr/events/{id}/precheck` | Anmeldung |  | internal |
| GET | `/api/v1/mcr/events/{id}/report` | Anmeldung |  | internal |
| POST | `/api/v1/mcr/events/{id}/restart` | MCR-Recht „testen“: Verwaltung, Live-Recht oder Leitung/Technik des Events |  | internal |
| GET | `/api/v1/mcr/events/{id}/status` | Anmeldung |  | internal |
| POST | `/api/v1/mcr/events/{id}/template` | eigene Prüfung |  | internal |
| POST | `/api/v1/mcr/events/{id}/transition` | nach Zielzustand: Test ↔ Geplant „testen“, sonst Leitung bzw. Live-Recht |  | internal |
| GET | `/api/v1/mcr/intercom/options` | Anmeldung |  | internal |
| GET | `/api/v1/mcr/monitor` | Anmeldung |  | internal |
| GET | `/api/v1/mcr/settings` | Anmeldung |  | internal |
| PUT | `/api/v1/mcr/settings` | admin |  | internal |
| GET | `/api/v1/mcr/station` | Anmeldung |  | internal |
| POST | `/api/v1/mcr/station/keepalive` | jede angemeldete Person (verlängert nur die Nutzung der belegten Station) |  | internal |
| DELETE | `/api/v1/mcr/station/{action}` | wer belegt hat, sonst MCR-Recht „testen“ am belegenden Event |  | internal |
| GET | `/api/v1/mcr/templates` | Anmeldung |  | internal |
| POST | `/api/v1/mcr/templates` | eigene Prüfung |  | internal |
| DELETE | `/api/v1/mcr/templates/{id}` | eigene Prüfung |  | internal |
| PUT | `/api/v1/mcr/templates/{id}` | eigene Prüfung |  | internal |

## me

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/me/consoles` | Anmeldung |  | internal |
| GET | `/api/v1/me/features` | Anmeldung |  | internal |
| GET | `/api/v1/me/processes` | Anmeldung |  | internal |
| POST | `/api/v1/me/processes/{id}/start` | eigene Organisation und Operator-Freigabe des Prozesses |  | internal |
| GET | `/api/v1/me/tasks` | Anmeldung |  | internal |
| GET | `/api/v1/me/upcoming` | Anmeldung |  | internal |

## media

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/media/external/{mediaId}` | view | media.write | internal |
| PUT | `/api/v1/media/external/{mediaId}` | operate | media.write | internal |

## modules

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/modules` | Anmeldung |  | internal |

## net

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/net/flows` | admin |  | internal |
| GET | `/api/v1/net/ptp` | Anmeldung |  | internal |
| GET | `/api/v1/net/redundancy` | Anmeldung |  | internal |

## nodes

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/nodes` | Anmeldung |  | stable |
| POST | `/api/v1/nodes/{id}/console-access` | configure |  | internal |
| GET | `/api/v1/nodes/{id}/descriptor` | Anmeldung |  | internal |
| GET | `/api/v1/nodes/{id}/diag/frames` | view |  | internal |
| GET | `/api/v1/nodes/{id}/diag/pipelines` | view |  | internal |
| GET | `/api/v1/nodes/{id}/diagnosis` | view |  | internal |
| GET | `/api/v1/nodes/{id}/foreign-ui` | Anmeldung |  | internal |
| GET | `/api/v1/nodes/{id}/https-info` | Anmeldung |  | internal |
| DELETE | `/api/v1/nodes/{id}/invites` | operate |  | internal |
| GET | `/api/v1/nodes/{id}/invites` | operate |  | internal |
| POST | `/api/v1/nodes/{id}/invites` | operate |  | internal |
| GET | `/api/v1/nodes/{id}/invites/qr` | operate |  | internal |
| GET | `/api/v1/nodes/{id}/layouts` | Anmeldung |  | internal |
| POST | `/api/v1/nodes/{id}/layouts` | operate |  | internal |
| DELETE | `/api/v1/nodes/{id}/layouts/{name}` | operate |  | internal |
| POST | `/api/v1/nodes/{id}/layouts/{name}/apply` | operate |  | internal |
| GET | `/api/v1/nodes/{id}/loudness.csv` | Anmeldung |  | internal |
| GET | `/api/v1/nodes/{id}/loudness/history` | Anmeldung |  | internal |
| GET | `/api/v1/nodes/{id}/measurements` | Anmeldung |  | internal |
| POST | `/api/v1/nodes/{id}/methods/{name}` | operate |  | internal |
| GET | `/api/v1/nodes/{id}/params/{name}` | Anmeldung |  | internal |
| PATCH | `/api/v1/nodes/{id}/params/{name}` | operate |  | internal |
| GET | `/api/v1/nodes/{id}/plugin-approvals` | admin |  | internal |
| POST | `/api/v1/nodes/{id}/plugin-approvals` | admin |  | internal |
| GET | `/api/v1/nodes/{id}/plugins` | Anmeldung |  | internal |
| PATCH | `/api/v1/nodes/{id}/plugins/{name}` | operate |  | internal |
| GET | `/api/v1/nodes/{id}/segue/audio` | operate |  | internal |
| GET | `/api/v1/nodes/{id}/segue/peaks` | operate |  | internal |
| POST | `/api/v1/nodes/{id}/segue/plan` | operate |  | internal |
| POST | `/api/v1/nodes/{id}/segue/render` | operate |  | internal |
| GET | `/api/v1/nodes/{id}/state` | Anmeldung |  | internal |
| POST | `/api/v1/nodes/{id}/state` | operate |  | internal |
| GET | `/api/v1/nodes/{id}/stream/{name}` | Anmeldung |  | internal |
| GET | `/api/v1/nodes/{id}/stream/{name}/ws` | Anmeldung |  | internal |
| GET | `/api/v1/nodes/{id}/timeline/window` | Anmeldung |  | internal |
| POST | `/api/v1/nodes/{id}/ui-grant` | jeder Angemeldete; der Schein trägt nur die eigenen Rechte |  | internal |
| GET | `/api/v1/nodes/{id}/ui/asrun-timeline.js` | Anmeldung |  | internal |
| GET | `/api/v1/nodes/{id}/ui/bundle.js` | Anmeldung |  | internal |
| GET | `/api/v1/nodes/{id}/ui/manifest.json` | Anmeldung |  | internal |
| GET | `/api/v1/nodes/{id}/ui/segue-editor.js` | Anmeldung |  | internal |
| GET | `/api/v1/nodes/{id}/variables/catalog` | Anmeldung |  | internal |
| GET | `/api/v1/nodes/{id}/variables/preview` | Anmeldung |  | internal |
| GET | `/api/v1/nodes/{id}/why` | view |  | internal |

## openapi.json

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/openapi.json` | Anmeldung |  | internal |

## organizations

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/organizations` | admin |  | internal |
| POST | `/api/v1/organizations` | admin |  | internal |
| DELETE | `/api/v1/organizations/{id}` | admin |  | internal |
| GET | `/api/v1/organizations/{id}` | admin |  | internal |

## placement

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/placement/advice` | Anmeldung |  | internal |
| GET | `/api/v1/placement/migrations` | Anmeldung |  | internal |
| POST | `/api/v1/placement/migrations/{workflowId}/{role}/cancel` | admin |  | internal |
| POST | `/api/v1/placement/migrations/{workflowId}/{role}/confirm` | admin |  | internal |

## playout

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/playout/channels` | Anmeldung |  | internal |
| POST | `/api/v1/playout/channels` | configure |  | internal |
| DELETE | `/api/v1/playout/channels/{id}` | configure |  | internal |
| GET | `/api/v1/playout/channels/{id}` | Anmeldung | schedule.read | internal |
| PUT | `/api/v1/playout/channels/{id}` | configure |  | internal |
| GET | `/api/v1/playout/channels/{id}/as-run` | view | asrun.read | internal |
| POST | `/api/v1/playout/channels/{id}/as-run` | an den Channel gebundene Instanz oder operate (global) |  | internal |
| POST | `/api/v1/playout/channels/{id}/executions` | an den Channel gebundene Instanz oder operate (global) |  | internal |
| GET | `/api/v1/playout/channels/{id}/feed/blocks` | view | ads.write | internal |
| DELETE | `/api/v1/playout/channels/{id}/feed/blocks/{key}/replacement` | operate | ads.write | internal |
| PUT | `/api/v1/playout/channels/{id}/feed/blocks/{key}/replacement` | operate | ads.write | internal |
| DELETE | `/api/v1/playout/channels/{id}/feed/events/{key}/replacement` | operate | ads.write | internal |
| PUT | `/api/v1/playout/channels/{id}/feed/events/{key}/replacement` | operate | ads.write | internal |
| GET | `/api/v1/playout/channels/{id}/feed/parts` | view | schedule.read | internal |
| DELETE | `/api/v1/playout/channels/{id}/feed/parts/{part}` | operate | schedule.write | internal |
| GET | `/api/v1/playout/channels/{id}/feed/parts/{part}` | view | schedule.read | internal |
| PUT | `/api/v1/playout/channels/{id}/feed/parts/{part}` | operate | schedule.write | internal |
| POST | `/api/v1/playout/channels/{id}/materialize` | an den Channel gebundene Instanz oder operate (global) |  | internal |
| POST | `/api/v1/playout/channels/{id}/preflight` | an den Channel gebundene Instanz oder operate (global) |  | internal |
| GET | `/api/v1/playout/channels/{id}/pull-list` | view | asrun.read | internal |
| GET | `/api/v1/playout/channels/{id}/state` | Anmeldung |  | internal |
| PUT | `/api/v1/playout/channels/{id}/state` | an den Channel gebundene Instanz oder operate (global) |  | internal |
| POST | `/api/v1/playout/channels/{id}/trigger-ack` | an den Channel gebundene Instanz oder operate (global) |  | internal |
| POST | `/api/v1/playout/channels/{id}/triggers` | an den Channel gebundene Instanz oder operate (global); je Ziel erneut geprüft |  | internal |
| GET | `/api/v1/playout/trigger-rules` | view |  | internal |
| POST | `/api/v1/playout/trigger-rules` | configure |  | internal |
| DELETE | `/api/v1/playout/trigger-rules/{id}` | configure |  | internal |
| GET | `/api/v1/playout/triggers` | view |  | internal |

## process-capabilities

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/process-capabilities` | Anmeldung |  | internal |

## process-definitions

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/process-definitions` | Anmeldung |  | internal |
| POST | `/api/v1/process-definitions` | configure |  | internal |
| DELETE | `/api/v1/process-definitions/{id}` | eigene Prüfung |  | internal |
| GET | `/api/v1/process-definitions/{id}` | Anmeldung |  | internal |
| PUT | `/api/v1/process-definitions/{id}` | eigene Prüfung |  | internal |
| PUT | `/api/v1/process-definitions/{id}/operator-access` | eigene Prüfung |  | internal |
| GET | `/api/v1/process-definitions/{id}/versions` | Anmeldung |  | internal |
| POST | `/api/v1/process-definitions/{id}/versions` | eigene Prüfung |  | internal |

## process-executions

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/process-executions` | Anmeldung |  | internal |
| POST | `/api/v1/process-executions` | eigene Prüfung |  | internal |
| GET | `/api/v1/process-executions/{id}` | Anmeldung |  | internal |
| GET | `/api/v1/process-executions/{id}/asset-links` | Anmeldung |  | internal |
| POST | `/api/v1/process-executions/{id}/asset-links` | operate |  | internal |
| POST | `/api/v1/process-executions/{id}/cancel` | eigene Prüfung |  | internal |
| GET | `/api/v1/process-executions/{id}/human-tasks` | Anmeldung |  | internal |
| POST | `/api/v1/process-executions/{id}/pause` | eigene Prüfung |  | internal |
| POST | `/api/v1/process-executions/{id}/resume` | eigene Prüfung |  | internal |
| GET | `/api/v1/process-executions/{id}/steps` | Anmeldung |  | internal |

## process-versions

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| DELETE | `/api/v1/process-versions/{id}` | eigene Prüfung |  | internal |
| GET | `/api/v1/process-versions/{id}` | Anmeldung |  | internal |
| POST | `/api/v1/process-versions/{id}/archive` | eigene Prüfung |  | internal |
| POST | `/api/v1/process-versions/{id}/deprecate` | eigene Prüfung |  | internal |
| POST | `/api/v1/process-versions/{id}/publish` | eigene Prüfung |  | internal |

## profiles

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/profiles` | Anmeldung |  | internal |

## radio

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| POST | `/api/v1/radio/as-run` | nur eine Instanz der Radio-Automation |  | internal |
| GET | `/api/v1/radio/shows` | Anmeldung |  | internal |
| POST | `/api/v1/radio/shows` | eigene Prüfung |  | internal |
| GET | `/api/v1/radio/shows/current` | Anmeldung |  | internal |
| DELETE | `/api/v1/radio/shows/{id}` | eigene Prüfung |  | internal |
| GET | `/api/v1/radio/shows/{id}` | Anmeldung |  | internal |
| PUT | `/api/v1/radio/shows/{id}` | eigene Prüfung |  | internal |
| POST | `/api/v1/radio/shows/{id}/duplicate` | eigene Prüfung |  | internal |
| DELETE | `/api/v1/radio/shows/{id}/lock` | eigene Prüfung |  | internal |
| GET | `/api/v1/radio/shows/{id}/lock` | Anmeldung |  | internal |
| POST | `/api/v1/radio/shows/{id}/lock` | eigene Prüfung |  | internal |
| POST | `/api/v1/radio/shows/{id}/status` | eigene Prüfung |  | internal |
| GET | `/api/v1/radio/shows/{id}/versions` | Anmeldung |  | internal |
| GET | `/api/v1/radio/shows/{id}/versions/{version}` | Anmeldung |  | internal |
| POST | `/api/v1/radio/shows/{id}/versions/{version}/restore` | eigene Prüfung |  | internal |

## representations

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| DELETE | `/api/v1/representations/{id}` | configure |  | internal |
| GET | `/api/v1/representations/{id}` | Anmeldung |  | internal |
| GET | `/api/v1/representations/{id}/download-url` | Anmeldung |  | internal |

## review

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/review/clip-info` | Anmeldung |  | internal |
| GET | `/api/v1/review/config` | Anmeldung |  | internal |
| PUT | `/api/v1/review/config` | admin |  | internal |
| POST | `/api/v1/review/import` | eigene Prüfung |  | internal |
| GET | `/api/v1/review/import/files` | eigene Prüfung |  | internal |
| GET | `/api/v1/review/items` | Anmeldung |  | internal |
| POST | `/api/v1/review/items/remove` | admin |  | internal |
| GET | `/api/v1/review/items/{id}` | Anmeldung |  | internal |
| POST | `/api/v1/review/items/{id}/approve` | eigene Prüfung |  | internal |
| POST | `/api/v1/review/items/{id}/archive` | eigene Prüfung |  | internal |
| POST | `/api/v1/review/items/{id}/assign` | eigene Prüfung |  | internal |
| POST | `/api/v1/review/items/{id}/claim` | eigene Prüfung |  | internal |
| POST | `/api/v1/review/items/{id}/compare` | eigene Prüfung |  | internal |
| GET | `/api/v1/review/items/{id}/conform` | Anmeldung |  | internal |
| PUT | `/api/v1/review/items/{id}/conform` | eigene Prüfung |  | internal |
| GET | `/api/v1/review/items/{id}/conforms` | Anmeldung |  | internal |
| POST | `/api/v1/review/items/{id}/force-release` | eigene Prüfung |  | internal |
| GET | `/api/v1/review/items/{id}/history` | Anmeldung |  | internal |
| GET | `/api/v1/review/items/{id}/proxy` | Anmeldung |  | internal |
| POST | `/api/v1/review/items/{id}/proxy` | eigene Prüfung |  | internal |
| POST | `/api/v1/review/items/{id}/qc` | eigene Prüfung |  | internal |
| POST | `/api/v1/review/items/{id}/qc/cancel` | eigene Prüfung |  | internal |
| GET | `/api/v1/review/items/{id}/qc/jobs` | Anmeldung |  | internal |
| GET | `/api/v1/review/items/{id}/qc/reports` | Anmeldung |  | internal |
| POST | `/api/v1/review/items/{id}/reassign` | eigene Prüfung |  | internal |
| POST | `/api/v1/review/items/{id}/reject` | eigene Prüfung |  | internal |
| POST | `/api/v1/review/items/{id}/release` | eigene Prüfung |  | internal |
| POST | `/api/v1/review/items/{id}/revise` | eigene Prüfung |  | internal |
| POST | `/api/v1/review/items/{id}/submit` | eigene Prüfung |  | internal |
| GET | `/api/v1/review/items/{id}/subtitles` | Anmeldung |  | internal |
| POST | `/api/v1/review/items/{id}/subtitles` | eigene Prüfung |  | internal |
| GET | `/api/v1/review/items/{id}/timecode` | Anmeldung |  | internal |
| POST | `/api/v1/review/items/{id}/unarchive` | eigene Prüfung |  | internal |
| POST | `/api/v1/review/items/{id}/withdraw` | eigene Prüfung |  | internal |
| GET | `/api/v1/review/media/{id}/audio/{track}/{block}` | Anmeldung |  | internal |
| GET | `/api/v1/review/media/{id}/frame/{n}` | Anmeldung |  | internal |
| GET | `/api/v1/review/media/{id}/peaks/{track}` | Anmeldung |  | internal |
| GET | `/api/v1/review/media/{id}/proxy` | Anmeldung |  | internal |
| GET | `/api/v1/review/qc-profiles` | Anmeldung |  | internal |
| POST | `/api/v1/review/qc-profiles/default` | admin |  | internal |
| DELETE | `/api/v1/review/qc-profiles/{id}` | admin |  | internal |
| PUT | `/api/v1/review/qc-profiles/{id}` | admin |  | internal |
| GET | `/api/v1/review/qc/reports/{rid}` | Anmeldung |  | internal |
| GET | `/api/v1/review/qc/reports/{rid}/export` | Anmeldung |  | internal |
| POST | `/api/v1/review/register` | eigene Prüfung |  | internal |
| DELETE | `/api/v1/review/subtitles/{sid}` | eigene Prüfung |  | internal |
| POST | `/api/v1/review/subtitles/{sid}/cancel` | eigene Prüfung |  | internal |
| GET | `/api/v1/review/subtitles/{sid}/srt` | Anmeldung |  | internal |

## scheduler

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/scheduler/resources` | Anmeldung |  | internal |

## schemas

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/schemas/{kind}` | Anmeldung |  | internal |

## sinks

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/sinks` | Anmeldung |  | internal |
| PUT | `/api/v1/sinks/{receiverId}/tags` | configure |  | internal |

## slot

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| DELETE | `/api/v1/slot/{type}/{rest...}` | Funktionsrecht laut Manifest des gewählten Dienstes |  | internal |
| GET | `/api/v1/slot/{type}/{rest...}` | Anmeldung |  | internal |
| PATCH | `/api/v1/slot/{type}/{rest...}` | Funktionsrecht laut Manifest des gewählten Dienstes |  | internal |
| POST | `/api/v1/slot/{type}/{rest...}` | Funktionsrecht laut Manifest des gewählten Dienstes |  | internal |
| PUT | `/api/v1/slot/{type}/{rest...}` | Funktionsrecht laut Manifest des gewählten Dienstes |  | internal |

## slots

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/slots` | Anmeldung |  | stable |
| PUT | `/api/v1/slots/{type}/binding` | admin |  | internal |
| GET | `/api/v1/slots/{type}/settings` | Anmeldung |  | internal |
| PUT | `/api/v1/slots/{type}/settings` | admin |  | internal |

## snapshots

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/snapshots` | Anmeldung |  | internal |
| POST | `/api/v1/snapshots` | configure |  | internal |
| DELETE | `/api/v1/snapshots/{id}` | configure |  | internal |
| POST | `/api/v1/snapshots/{id}/apply` | configure |  | internal |

## sources

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/sources` | Anmeldung |  | internal |
| PUT | `/api/v1/sources/{senderId}/tags` | configure |  | internal |

## storage-backends

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/storage-backends` | admin |  | internal |
| POST | `/api/v1/storage-backends` | admin |  | internal |
| POST | `/api/v1/storage-backends/test` | admin |  | internal |
| DELETE | `/api/v1/storage-backends/{id}` | admin |  | internal |
| GET | `/api/v1/storage-backends/{id}` | admin |  | internal |
| PUT | `/api/v1/storage-backends/{id}` | admin |  | internal |
| POST | `/api/v1/storage-backends/{id}/deprecate` | admin |  | internal |
| POST | `/api/v1/storage-backends/{id}/reactivate` | admin |  | internal |

## timeline

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/timeline` | admin |  | internal |
| GET | `/api/v1/timeline/around` | admin |  | internal |
| POST | `/api/v1/timeline/marker` | operate |  | internal |

## tools

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/tools/ffmpeg/capabilities` | Anmeldung |  | internal |
| GET | `/api/v1/tools/ffmpeg/decoders` | Anmeldung |  | internal |
| GET | `/api/v1/tools/ffmpeg/encoders` | Anmeldung |  | internal |
| GET | `/api/v1/tools/ffmpeg/filters` | Anmeldung |  | internal |
| GET | `/api/v1/tools/ffmpeg/formats` | Anmeldung |  | internal |
| GET | `/api/v1/tools/ffmpeg/global-options` | Anmeldung |  | internal |
| GET | `/api/v1/tools/ffmpeg/pix-fmts` | Anmeldung |  | internal |
| GET | `/api/v1/tools/ffmpeg/{kind}/{name}` | Anmeldung |  | internal |

## ui-origin

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/ui-origin` | Anmeldung |  | internal |

## version

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/version` | offen |  | stable |

## workflow-categories

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/workflow-categories` | Anmeldung |  | internal |
| PUT | `/api/v1/workflow-categories` | configure |  | internal |

## workflow-folders

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| PUT | `/api/v1/workflow-folders` | configure |  | internal |

## workflows

| Methode | Pfad | Zugang | Dienst | Stufe |
|---|---|---|---|---|
| GET | `/api/v1/workflows` | Anmeldung |  | stable |
| POST | `/api/v1/workflows` | configure |  | stable |
| GET | `/api/v1/workflows/energy` | Anmeldung |  | internal |
| POST | `/api/v1/workflows/import` | configure |  | internal |
| POST | `/api/v1/workflows/import/preview` | configure |  | internal |
| GET | `/api/v1/workflows/runs` | Anmeldung |  | internal |
| GET | `/api/v1/workflows/templates` | configure |  | internal |
| DELETE | `/api/v1/workflows/{id}` | configure |  | stable |
| GET | `/api/v1/workflows/{id}` | Anmeldung |  | stable |
| PUT | `/api/v1/workflows/{id}` | configure |  | stable |
| GET | `/api/v1/workflows/{id}/drift` | Anmeldung |  | internal |
| GET | `/api/v1/workflows/{id}/export` | configure |  | internal |
| GET | `/api/v1/workflows/{id}/interface` | Anmeldung |  | internal |
| POST | `/api/v1/workflows/{id}/interface/inputs/{name}/connect` | operate |  | internal |
| POST | `/api/v1/workflows/{id}/interface/inputs/{name}/disconnect` | operate |  | internal |
| GET | `/api/v1/workflows/{id}/operations` | Anmeldung |  | internal |
| POST | `/api/v1/workflows/{id}/pause` | admin |  | internal |
| GET | `/api/v1/workflows/{id}/plan` | Anmeldung |  | internal |
| POST | `/api/v1/workflows/{id}/rename-roles` | configure |  | internal |
| POST | `/api/v1/workflows/{id}/roles/{role}/migrate` | admin |  | internal |
| POST | `/api/v1/workflows/{id}/roles/{role}/rearm-standby` | admin |  | internal |
| POST | `/api/v1/workflows/{id}/roles/{role}/restart` | admin |  | internal |
| POST | `/api/v1/workflows/{id}/roles/{role}/state-hold` | admin |  | internal |
| POST | `/api/v1/workflows/{id}/runtime-roles` | admin |  | internal |
| POST | `/api/v1/workflows/{id}/start` | admin |  | stable |
| GET | `/api/v1/workflows/{id}/state-holds` | Anmeldung |  | internal |
| POST | `/api/v1/workflows/{id}/stop` | admin |  | stable |
