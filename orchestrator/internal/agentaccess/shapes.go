package agentaccess

// Feldlisten der für KI-Zugänge freigegebenen Antworten (ARCHITECTURE.md §41.10). Ein neues Feld in einer Antwort erscheint
// erst, wenn es hier steht.

var buildShape = Obj{"version": ID, "commit": ID, "builtAt": ID, "contract": Num}

var portShape = Obj{"id": ID, "label": Label, "format": ID, "transport": ID, "groupHint": Label, "flowId": ID}

var senderShape = Obj{"id": ID, "label": Label, "flow_id": ID, "transport": ID, "format": ID, "device_id": ID, "group_hint": Label}

// NodesShape: GET /api/v1/nodes.
var NodesShape = List(Obj{
	"id": ID, "label": Label, "online": Num, "instance_id": ID, "build": buildShape,
	"devices": List(Obj{"id": ID, "label": Label}), "senders": List(senderShape), "receivers": List(senderShape),
})

var paramShape = Obj{"name": ID, "type": ID, "unit": Label, "readonly": Num, "effect": ID, "range": Obj{"min": Num, "max": Num, "values": List(ID)}}

var latencyShape = MapOf(ruleFunc(func(v any, c *Ctx, d int) (any, bool) {
	if scalar(v) {
		return v, true
	}
	if m, ok := v.(map[string]any); ok {
		return Obj{"min": Num, "typ": Num, "max": Num, "unit": ID}.apply(m, c, d)
	}
	return ID.apply(v, c, d)
}))

// DescriptorShape: GET /api/v1/nodes/{id}/descriptor.
var DescriptorShape = Obj{
	"parameters": List(paramShape),
	"methods":    List(Obj{"name": ID, "effect": ID, "args": List(Obj{"name": ID, "type": ID})}),
	"latency":    latencyShape,
}

// ParamShape: GET /api/v1/nodes/{id}/params/{name}.
var ParamShape = Obj{"value": Value}

// StateShape: GET /api/v1/nodes/{id}/state.
var StateShape = MapOf(Value)

var instanceShape = Obj{
	"id": ID, "type": ID, "label": Label, "version": ID, "nodeVersion": ID, "hostId": ID, "crashed": Num,
	"crashMessage": Text(TextLogs), "restartCount": Num, "outdated": Num, "cpuPercent": Num, "rssBytes": Num,
}

// InstancesShape: GET /api/v1/instances.
var InstancesShape = List(instanceShape)

// GraphShape: GET /api/v1/graph.
var GraphShape = Obj{
	"nodes": List(Obj{"id": ID, "label": Label, "health": ID, "instanceId": ID, "inputs": List(portShape), "outputs": List(portShape)}),
	"edges": List(Obj{"id": ID, "fromSender": ID, "toReceiver": ID, "state": ID, "media": Obj{
		"state": ID, "reason": ID, "since": ID, "witness": List(ID), "rate": Obj{"nominal": Num, "effective": Num, "basis": ID},
	}}),
}

var runtimeShape = MapOf(Obj{"instanceId": ID, "nodeId": ID, "hostId": ID, "standbyActive": Num, "seedRole": Label, "migratingTo": ID})

var workflowShape = Obj{
	"id": ID, "name": Label, "status": ID, "error": Text(TextLogs), "createdAt": ID, "updatedAt": ID, "missingRoles": List(Label), "ownDomain": ID,
	"runtime": runtimeShape,
	"definition": Obj{
		"roles":       List(Obj{"name": Label, "nodeType": ID, "hostId": ID, "format": ID, "mixerLevels": Num, "standbyFor": Label, "standbyLive": Num, "domain": ID}),
		"connections": List(Obj{"fromRole": Label, "toRole": Label, "fromSender": Label, "toReceiver": Label}),
		"settings":    Obj{"programFormat": ID, "domain": ID, "isolated": Num, "confirmStop": Num, "targetLatencyFrames": Num},
		"schedules":   List(Obj{"id": ID, "kind": ID, "action": ID, "at": ID, "timeOfDay": ID, "weekday": Num, "lastFiredAt": ID}),
		"title":       Label, "category": Label,
		"description": Text(TextTitles), "tags": List(Text(TextTitles)),
	},
}

// WorkflowsShape / WorkflowShape: GET /api/v1/workflows[/{id}].
var (
	WorkflowsShape = List(workflowShape)
	WorkflowShape  = Rule(workflowShape)
)

var metricsShape = Obj{"cpuPercent": Num, "memUsedBytes": Num, "memTotalBytes": Num, "receivedAt": ID, "runningInstanceIds": List(ID)}

// HostsShape: GET /api/v1/hosts. Bezeichnung und Rechnername werden ersetzt.
var HostsShape = List(Obj{
	"id": ID, "label": Addr, "hostname": Addr, "registeredAt": ID, "metrics": metricsShape,
	"ioPorts":     List(Obj{"portId": ID, "cardType": ID, "direction": ID}),
	"maintenance": Obj{"since": ID, "state": ID, "total": Num, "moved": Num},
})

// AlarmAcksShape: GET /api/v1/alarms/acks.
var AlarmAcksShape = List(Obj{"key": ID, "mode": ID, "comment": Text(TextLogs), "username": Person, "createdAt": ID, "expiresAt": ID})

// McrAlarmsShape: GET /api/v1/mcr/alarms/history.
var McrAlarmsShape = List(Obj{
	"id": ID, "eventId": ID, "eventName": Text(TextTitles), "lineId": ID, "lineName": Label, "kind": ID, "severity": ID,
	"text": Text(TextLogs), "nodeId": ID, "startedAt": ID, "endedAt": ID, "ackedBy": Person, "ackedAt": ID, "durationSec": Num,
})

var logShape = Obj{"id": Num, "occurredAt": ID, "level": ID, "message": Text(TextLogs), "traceId": ID, "spanId": ID, "nodeId": ID, "hostId": ID, "source": ID, "code": ID}

// LogsShape: GET /api/v1/logs.
var LogsShape = List(logShape)

// AsRunShape: GET /api/v1/playout/channels/{id}/as-run.
var AsRunShape = List(Obj{
	"id": Num, "channelId": ID, "kind": ID, "recordedAt": ID, "eventId": ID, "childId": ID, "label": Text(TextTitles), "asset": Text(TextTitles),
	"source": Text(TextTitles), "plannedStart": ID, "actualStart": ID, "plannedDurationMs": Num, "actualEnd": ID, "status": ID,
	"reason": Text(TextLogs), "mode": ID, "operator": Person, "action": ID, "correlationId": ID,
})

// DiagnosisShape: GET /api/v1/nodes/{id}/diagnosis. Die Schranke entfernt die Logs ohne das Recht `agent.logs`.
var DiagnosisShape = Obj{
	"generatedAt": ID, "level": ID, "summary": Text(TextLogs),
	"node":     Obj{"id": ID, "label": Label, "known": Num, "online": Num, "instanceId": ID, "type": ID, "hostId": ID, "version": ID},
	"instance": instanceShape,
	"process":  MapOf(Num),
	"media":    Obj{"ready": Num, "everReady": Num, "observedSeconds": Num, "videoFps": Obj{"last": Num, "avg": Num}},
	"findings": List(Obj{"id": ID, "group": ID, "level": ID, "code": ID, "title": Text(TextLogs), "detail": Text(TextLogs), "fix": Text(TextLogs)}),
	"timeline": List(Obj{"id": ID, "at": ID, "source": ID, "kind": ID, "severity": ID, "subject": ID, "actor": Person}),
	"logs":     List(logShape),
}

// whyShape: Antwort auf „Warum?“ — Sätze der Plattform, in denen Node-Namen vorkommen.
var whyShape = Obj{
	"rule": ID, "severity": ID, "confidence": ID, "headline": Text(TextLogs), "cause": Text(TextLogs), "root": ID, "since": ID,
	"evidence": List(Text(TextLogs)), "hints": List(Text(TextLogs)), "steps": List(Obj{"text": Text(TextLogs), "node": ID}),
	"chain": List(Obj{"nodeId": ID, "label": Label, "in": ID}), "changes": List(Obj{"at": ID, "kind": ID, "actor": Person}),
}

// WhyShape: GET /api/v1/nodes/{id}/why.
var WhyShape = whyShape

// IncidentsShape: GET /api/v1/incidents — ohne Notizen und Rückmeldungen (Freitext von Personen).
var IncidentsShape = List(Obj{
	"id": Num, "rule": ID, "state": ID, "severity": ID, "openedAt": ID, "lastSeenAt": ID, "closedAt": ID, "occurrences": Num,
	"root": ID, "rootLabel": Label, "affected": List(Label), "result": whyShape,
})

// ErrorCodesShape: GET /api/v1/errorcodes (eigener, fester Katalog der Plattform).
var ErrorCodesShape = List(Obj{"code": plain, "severity": plain, "title": plain, "cause": plain, "steps": List(plain), "doc": plain})

// plain: eigener Text der Plattform, unverändert.
var plain Rule = ruleFunc(func(v any, _ *Ctx, _ int) (any, bool) { return v, true })

// catalogText: Beschreibungstext eines Node-Typs (auch importierter Typen), bereinigt und gekürzt.
var catalogText Rule = ruleFunc(func(v any, c *Ctx, _ int) (any, bool) {
	s, ok := v.(string)
	if !ok {
		return nil, false
	}
	return c.Clean(s, 2000), true
})

// CatalogShape: GET /api/v1/catalog. Befehl, Image und Umgebung des Starts erscheinen nie.
var CatalogShape = List(Obj{"type": ID, "label": Label, "description": catalogText, "expectedResources": catalogText,
	"provides": List(Obj{"type": ID, "version": ID})})

// StaticShape: feste Inhalte der Plattform (mitgelieferte Vorlagen, Schemata) – ohne Daten aus der Anlage.
var StaticShape = plain

// Prozesse: Schritt-Konfigurationen, Ein- und Ausgaben erscheinen nie (sie können Zugangsdaten und Pfade tragen).
var (
	processDefinitionShape = Obj{"id": ID, "name": Label, "category": Label, "description": Text(TextTitles), "latestVersionStatus": ID, "createdAt": ID, "updatedAt": ID}
	processRunShape        = Obj{"id": ID, "processDefinitionId": ID, "processVersionId": ID, "status": ID, "error": Text(TextLogs), "startedAt": ID, "updatedAt": ID, "completedAt": ID}

	ProcessDefinitionsShape = List(processDefinitionShape)
	ProcessVersionsShape    = List(Obj{"id": ID, "versionNumber": Num, "status": ID, "publishedAt": ID, "definition": Obj{"startStepId": ID,
		"steps": List(Obj{"id": ID, "type": ID, "name": Label, "next": List(ID), "branches": MapOf(ID), "timeoutSeconds": Num})}})
	ProcessRunsShape  = List(processRunShape)
	ProcessRunShape   = Rule(processRunShape)
	ProcessStepsShape = List(Obj{"id": ID, "stepId": ID, "stepType": ID, "status": ID, "attempt": Num, "error": Text(TextLogs), "startedAt": ID, "completedAt": ID})

	// ChannelsShape: GET /api/v1/playout/channels (ohne Konfiguration).
	ChannelsShape = List(Obj{"id": ID, "name": Label, "timezone": ID, "group": Label, "instanceId": ID, "workflowId": ID, "role": Label})
	// PullListShape: GET /api/v1/playout/channels/{id}/pull-list.
	PullListShape = Obj{"updatedMs": Num, "events": Num, "error": Text(TextLogs), "entries": List(Obj{"kind": ID, "name": Label, "title": Label, "state": ID,
		"detail": Text(TextLogs), "firstStartMs": Num, "count": Num, "urgency": ID, "fetchable": Num, "progress": Num, "estimateSeconds": Num})}
)
