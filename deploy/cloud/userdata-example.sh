#!/bin/bash
# Beispiel-Bootstrap für einen Cloud-Host (OMP_CLOUD_USERDATA_FILE). {{token}} und {{host}} ersetzt der
# Orchestrator je Host; das Token ist einmalig und eine Stunde gültig (ARCHITECTURE.md §18.3).
# Anpassen: Pfade, Orchestrator-Adresse (erreichbar aus der Cloud, z. B. über VPN), Image mit omp-host-agent.
set -euo pipefail
cat >/etc/omp-host-agent.env <<'ENV'
OMP_HOST_AGENT_LABEL={{host}}
OMP_HOST_AGENT_BOOTSTRAP_TOKEN={{token}}
OMP_ORCHESTRATOR_URL=https://orchestrator.example.internal:8000
# Ohne diese beiden sucht der Agent NATS und Registry auf dem Cloud-Host selbst und meldet sich nie an.
OMP_NATS_URL=nats://orchestrator.example.internal:4222
OMP_REGISTRY_URL=http://orchestrator.example.internal:8010
ENV
chmod 600 /etc/omp-host-agent.env
systemctl enable --now omp-host-agent
