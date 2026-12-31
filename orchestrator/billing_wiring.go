package main

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/hosts"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/jobrun"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/launcher"
	billingmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/billing"
	mcrmod "github.com/infantilo/openmediaplatform/orchestrator/internal/modules/mcr"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/placement"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/process"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/workflows"
)

// billingSource legt Launcher, Workflows, Hosts und Prozesse hinter die Sicht der Abrechnung.
type billingSource struct {
	launcher  *launcher.Launcher
	workflows *workflows.Service
	events    *mcrmod.Module
	processes *process.Store
	hosts     interface{ ListHosts() ([]hosts.Host, error) }
	db        *sql.DB
	jobs      *jobrun.Dispatcher
	// localAgent: Host-ID eines Agents auf dem Orchestrator-Rechner ("" = keiner). Er zählt als derselbe Rechner.
	localAgent func() string
	metrics    interface {
		Get(string) (hosts.Metrics, bool)
	}
}

// owner: der Verursacher eines Workflows — ein MCR-Event (Haupt- und Überwachungs-Workflow) oder der Workflow selbst.
func (s billingSource) owner(wf workflows.Workflow, events map[string]string) billingmod.Subject {
	d := wf.Definition.Description
	id := ""
	if rest, ok := strings.CutPrefix(d, mcrmod.MonPrefix); ok {
		id, _, _ = strings.Cut(rest, ":")
		id, _, _ = strings.Cut(id, "/")
	} else if rest, ok := strings.CutPrefix(d, mcrmod.DescriptionPrefix); ok {
		id = rest
	}
	if name, ok := events[id]; ok && id != "" {
		return billingmod.Subject{Type: billingmod.SubjectEvent, ID: id, Name: name}
	}
	return billingmod.Subject{Type: billingmod.SubjectWorkflow, ID: wf.ID, Name: wf.Name}
}

func (s billingSource) Snapshot(ctx context.Context) ([]billingmod.Running, map[string]billingmod.Host, error) {
	wfs, err := s.workflows.List()
	if err != nil {
		return nil, nil, err
	}
	events, err := s.events.EventNames(ctx)
	if err != nil {
		return nil, nil, err
	}
	owners := map[string]billingmod.Subject{}
	chains := map[string][]string{}
	runCC := map[string]string{}
	for _, wf := range wfs {
		sub := s.owner(wf, events)
		for _, rt := range wf.Runtime {
			if rt.InstanceID != "" {
				owners[rt.InstanceID] = sub
				runCC[rt.InstanceID] = wf.RunCostCenterID
				if sub.Type == billingmod.SubjectEvent {
					chains[rt.InstanceID] = []string{"event:" + sub.ID, "workflow:" + wf.ID}
				}
			}
		}
	}
	hostsOut := map[string]billingmod.Host{}
	if lh := s.launcher.LocalHost(); lh != nil && lh.Sensors != nil {
		hostsOut[""] = billingmod.Host{Name: "Orchestrator", PowerW: lh.Sensors.PowerW, BusyCores: lh.CPUPercent / 100 * float64(runtime.NumCPU())}
	}
	remote := map[string]float64{} // Instanz → belegte Kerne (vom Host-Agent gemeldet)
	all, err := s.hosts.ListHosts()
	if err != nil {
		return nil, nil, err
	}
	agent := s.agentID()
	for _, h := range all {
		m, ok := s.metrics.Get(h.ID)
		if !ok || m.Goodbye || time.Since(m.ReceivedAt) >= placement.HostOnlineThreshold {
			continue
		}
		for _, in := range m.Instances {
			remote[in.InstanceID] = in.CPUPercent / 100
		}
		if m.Sensors != nil && h.ID != agent {
			var caps struct {
				NumCPU int `json:"numCPU"`
			}
			_ = json.Unmarshal(h.Capabilities, &caps)
			hostsOut[h.ID] = billingmod.Host{Name: h.Label, PowerW: m.Sensors.PowerW, BusyCores: m.CPUPercent / 100 * float64(caps.NumCPU)}
		}
	}
	// Aufnahme-Nodes haben je Auftrag eine neue ID: Verursacher ist der Aufnahme-Zeitplan.
	if err := s.query(ctx, "ingest_jobs", `SELECT instance_id, id, schedule_id, name, COALESCE(metadata->>'mcrEvent','') FROM ingest_jobs WHERE instance_id<>'' AND updated_at > now() - interval '2 days'`, nil, func(r *sql.Rows) error {
		var inst, job, schedule, name, event string
		if err := r.Scan(&inst, &job, &schedule, &name, &event); err != nil {
			return err
		}
		id := cmp.Or(schedule, job)
		owners[inst] = billingmod.Subject{Type: billingmod.SubjectIngest, ID: id, Name: name}
		chains[inst] = ingestChain(id, event)
		return nil
	}); err != nil {
		return nil, nil, err
	}
	var out []billingmod.Running
	for _, in := range s.launcher.List() {
		if in.Crashed {
			continue // läuft nicht, kostet nichts
		}
		sub, ok := owners[in.ID]
		if !ok {
			sub = billingmod.Subject{Type: billingmod.SubjectInstance, ID: in.ID, Name: in.Label}
		}
		r := billingmod.Running{Subject: sub, HostID: s.hostKey(in.HostID, agent), CostCenter: runCC[in.ID], Chain: chains[in.ID]}
		if c, ok := remote[in.ID]; ok {
			r.Cores = &c
		} else if in.CPUPercent != nil {
			c := *in.CPUPercent / 100
			r.Cores = &c
		}
		out = append(out, r)
	}
	return out, hostsOut, nil
}

func (s billingSource) agentID() string {
	if s.localAgent == nil {
		return ""
	}
	return s.localAgent()
}

// hostKey: "" ist der Orchestrator-Rechner, auch wenn ein Job "local" oder dessen Host-Agent nennt.
func (billingSource) hostKey(id, agent string) string {
	if id == jobrun.LocalHostID || (agent != "" && id == agent) {
		return ""
	}
	return id
}

// query ruft `row` je Zeile; Tabellen abgeschalteter Module fehlen und gelten als leer.
func (s billingSource) query(ctx context.Context, table, q string, args []any, row func(*sql.Rows) error) error {
	var exists bool
	if err := s.db.QueryRowContext(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&exists); err != nil || !exists {
		return err
	}
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := row(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func ingestChain(id, event string) []string {
	chain := []string{"ingest:" + id}
	if event != "" {
		chain = append(chain, "event:"+event)
	}
	return chain
}

// assetChain: Asset → Sammlungen (älteste Mitgliedschaft zuerst) → Aufnahme, aus der es stammt.
func (s billingSource) assetChain(ctx context.Context, asset string) ([]string, error) {
	chain := []string{"asset:" + asset}
	if err := s.query(ctx, "collection_members", `SELECT collection_id FROM collection_members WHERE asset_id=$1 ORDER BY added_at, collection_id`, []any{asset}, func(r *sql.Rows) error {
		var id string
		err := r.Scan(&id)
		chain = append(chain, "collection:"+id)
		return err
	}); err != nil {
		return nil, err
	}
	err := s.query(ctx, "ingest_jobs", `SELECT id, schedule_id, COALESCE(metadata->>'mcrEvent','') FROM ingest_jobs WHERE asset_id=$1 ORDER BY created_at LIMIT 1`, []any{asset}, func(r *sql.Rows) error {
		var job, schedule, event string
		err := r.Scan(&job, &schedule, &event)
		chain = append(chain, ingestChain(cmp.Or(schedule, job), event)...)
		return err
	})
	return chain, err
}

// assetByPath findet das Asset einer Datei.
func (s billingSource) assetByPath(ctx context.Context, paths []string) (id, title string, err error) {
	for _, p := range paths {
		err = s.db.QueryRowContext(ctx, `SELECT a.id, a.title FROM representations r JOIN asset_versions v ON v.id=r.asset_version_id JOIN assets a ON a.id=v.asset_id
			WHERE r.storage_provider='filesystem' AND r.uri=$1 LIMIT 1`, p).Scan(&id, &title)
		if !errors.Is(err, sql.ErrNoRows) {
			return id, title, err
		}
	}
	return "", "", nil
}

var jobKinds = map[string]string{"qc": "Qualitätsprüfung", "proxy": "Vorschaubilder/Proxy", "convert": "Konvertierung", "script": "ffmpeg im Prozess",
	"transfer": "Dateiübertragung", "subtitle": "Transkription", "preview": "Probebild/Filterprüfung", "manual": "ffmpeg von Hand"}

func (s billingSource) executionProcess(ctx context.Context, execution string) (def, costCenter string, err error) {
	if execution == "" {
		return "", "", nil
	}
	err = s.db.QueryRowContext(ctx, `SELECT process_definition_id, cost_center_id FROM process_executions WHERE id=$1`, execution).Scan(&def, &costCenter)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return def, costCenter, err
}

// Jobs: laufende aus dem Dispatcher, beendete aus der Tabelle (der Speicher hält nur die letzten).
func (s billingSource) Jobs(ctx context.Context, since time.Time) ([]billingmod.Job, error) {
	var list []jobrun.Job
	if s.jobs != nil {
		list = s.jobs.List(jobrun.StateRunning)
	}
	if err := s.query(ctx, "jobrun_jobs", `SELECT data FROM jobrun_jobs WHERE state NOT IN ('queued','running') AND updated_at >= $1`, []any{since}, func(r *sql.Rows) error {
		var raw []byte
		var j jobrun.Job
		if err := r.Scan(&raw); err != nil {
			return err
		}
		if json.Unmarshal(raw, &j) == nil {
			list = append(list, j)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	agent := s.agentID()
	var out []billingmod.Job
	for _, j := range list {
		if j.WallSeconds == 0 && j.CPUSeconds == 0 {
			continue
		}
		caller := j.Spec.Caller
		name := cmp.Or(jobKinds[caller], caller)
		sub := billingmod.Subject{Type: billingmod.SubjectJob, ID: caller, Name: name}
		var chain []string
		// Kurze Hilfsaufrufe (ffprobe, Probebild) nur nach Art zusammenfassen.
		if j.Spec.Tool == "ffmpeg" && caller != "preview" {
			asset, title, err := s.assetByPath(ctx, append(slices.Clone(j.Spec.Inputs), j.Spec.Outputs...))
			if err != nil {
				return nil, err
			}
			if asset != "" {
				if chain, err = s.assetChain(ctx, asset); err != nil {
					return nil, err
				}
				sub.ID, sub.Name = caller+":asset:"+asset, name+" · "+title
			}
		}
		def, cc, err := s.executionProcess(ctx, j.Spec.ExecutionID)
		if err != nil {
			return nil, err
		}
		if def != "" {
			chain = append(chain, "process:"+def)
		}
		out = append(out, billingmod.Job{ID: j.ID, Subject: sub, Chain: append(chain, "jobkind:"+caller), CostCenter: cmp.Or(j.Spec.CostCenterID, cc),
			HostID: s.hostKey(j.Host, agent), WallSeconds: j.WallSeconds, CPUSeconds: j.CPUSeconds,
			Done: j.State != jobrun.StateRunning && j.State != jobrun.StateQueued})
	}
	return out, nil
}

// Bookings: beendete Prozessläufe, Übertragungen und Transkriptionen.
func (s billingSource) Bookings(ctx context.Context, since time.Time) ([]billingmod.Booking, error) {
	defs, err := s.processes.ListDefinitions()
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, d := range defs {
		names[d.ID] = d.Name
	}
	list, err := s.processes.ListExecutions(process.ExecutionFilter{CompletedSince: since})
	if err != nil {
		return nil, err
	}
	var out []billingmod.Booking
	for _, e := range list {
		if e.CompletedAt == nil {
			continue
		}
		out = append(out, billingmod.Booking{Key: "run:" + e.ID, At: *e.CompletedAt, Seconds: e.CompletedAt.Sub(e.StartedAt).Seconds(), Runs: 1, CostCenter: e.CostCenterID,
			Subject: billingmod.Subject{Type: billingmod.SubjectProcess, ID: e.ProcessDefinitionID, Name: names[e.ProcessDefinitionID]}})
	}
	transfers, err := s.transfers(ctx, since)
	if err != nil {
		return nil, err
	}
	out = append(out, transfers...)
	err = s.query(ctx, "review_subtitles", `SELECT t.id, t.asset_id, COALESCE(a.title,''), t.duration_s, t.updated_at FROM review_subtitles t LEFT JOIN assets a ON a.id=t.asset_id
		WHERE t.state='done' AND t.updated_at >= $1`, []any{since}, func(r *sql.Rows) error {
		var id, asset, title string
		var seconds float64
		var at time.Time
		if err := r.Scan(&id, &asset, &title, &seconds, &at); err != nil {
			return err
		}
		chain, err := s.assetChain(ctx, asset)
		if err != nil {
			return err
		}
		out = append(out, billingmod.Booking{Key: "subtitle:" + id, At: at, MediaSeconds: seconds, Runs: 1, Chain: append(chain, "jobkind:subtitle"),
			Subject: billingmod.Subject{Type: billingmod.SubjectSubtitle, ID: "asset:" + asset, Name: "Transkription · " + title}})
		return nil
	})
	return out, err
}

// transfers: je Übertragung eine Buchung mit eigener Nummer, sonst auf die Assets der Dateien verteilt.
func (s billingSource) transfers(ctx context.Context, since time.Time) ([]billingmod.Booking, error) {
	type transfer struct {
		id, ref, items, src, dst, mode string
		bytes                          float64
		at                             time.Time
	}
	var all []transfer
	if err := s.query(ctx, "file_transfers", `SELECT id, ref_key, items_json, src_root_id, dst_root_id, mode, done_bytes, finished_at FROM file_transfers WHERE finished_at >= $1`, []any{since}, func(r *sql.Rows) error {
		var t transfer
		err := r.Scan(&t.id, &t.ref, &t.items, &t.src, &t.dst, &t.mode, &t.bytes, &t.at)
		// Verschieben innerhalb eines Ortes transportiert nichts.
		if err == nil && t.bytes > 0 && !(t.mode == "move" && t.src == t.dst) {
			all = append(all, t)
		}
		return err
	}); err != nil {
		return nil, err
	}
	var out []billingmod.Booking
	for _, t := range all {
		execution, _, _ := strings.Cut(t.ref, ":")
		def, cc, err := s.executionProcess(ctx, execution)
		if err != nil {
			return nil, err
		}
		var tail []string
		if def != "" {
			tail = append(tail, "process:"+def)
		}
		tail = append(tail, "jobkind:transfer")
		var items []struct {
			Rel    string  `json:"rel"`
			DstRel string  `json:"dstRel"`
			Size   float64 `json:"size"`
		}
		_ = json.Unmarshal([]byte(t.items), &items)
		var total float64
		for _, i := range items {
			total += i.Size
		}
		bytesBy := map[string]float64{} // Asset ("" = ohne) → Anteil
		titles := map[string]string{}
		for _, i := range items {
			if total <= 0 || i.Size <= 0 {
				continue
			}
			var asset, title string
			err := s.db.QueryRowContext(ctx, `SELECT a.id, a.title FROM representations r JOIN asset_versions v ON v.id=r.asset_version_id JOIN assets a ON a.id=v.asset_id
				WHERE r.storage_provider='filesystem' AND (right(r.uri, length($1)+1) = '/' || $1 OR right(r.uri, length($2)+1) = '/' || $2) LIMIT 1`, i.Rel, i.DstRel).Scan(&asset, &title)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
			bytesBy[asset] += t.bytes * i.Size / total
			titles[asset] = title
		}
		if len(bytesBy) == 0 {
			bytesBy[""] = t.bytes
		}
		for asset, bytes := range bytesBy {
			chain := []string{"transfer:" + t.id}
			sub := billingmod.Subject{Type: billingmod.SubjectTransfer, ID: "other", Name: "Dateiübertragungen"}
			if asset != "" {
				assets, err := s.assetChain(ctx, asset)
				if err != nil {
					return nil, err
				}
				chain = append(chain, assets...)
				sub.ID, sub.Name = "asset:"+asset, "Übertragung · "+titles[asset]
			}
			out = append(out, billingmod.Booking{Key: "transfer:" + t.id + ":" + asset, At: t.at, Bytes: bytes, Runs: 1, CostCenter: cc, Chain: append(chain, tail...), Subject: sub})
		}
	}
	return out, nil
}

// Storage: jede Datei einmal, je Speicherort.
func (s billingSource) Storage(ctx context.Context) ([]billingmod.Stored, error) {
	health := `LEFT JOIN representation_health h ON h.representation_id=r.id`
	cols := `COALESCE(h.size_bytes, r.size_bytes, 0), COALESCE(NULLIF(h.root_id,''), r.storage_backend_id, ''), COALESCE(h.state,'')`
	var haveHealth bool
	if err := s.db.QueryRowContext(ctx, `SELECT to_regclass('representation_health') IS NOT NULL`).Scan(&haveHealth); err != nil {
		return nil, err
	}
	if !haveHealth {
		health, cols = "", `COALESCE(r.size_bytes, 0), COALESCE(r.storage_backend_id, ''), ''`
	}
	places := map[string]string{}
	if err := s.query(ctx, "storage_locations", `SELECT id, name FROM storage_locations UNION ALL SELECT id, id FROM storage_backends`, nil, func(r *sql.Rows) error {
		var id, name string
		err := r.Scan(&id, &name)
		places[id] = name
		return err
	}); err != nil {
		return nil, err
	}
	type file struct {
		asset, root string
		bytes       float64
	}
	var files []file
	if err := s.query(ctx, "representations", `SELECT DISTINCT ON (r.uri) a.id, `+cols+` FROM representations r JOIN asset_versions v ON v.id=r.asset_version_id
		JOIN assets a ON a.id=v.asset_id `+health+` WHERE a.status<>'deleted' ORDER BY r.uri, r.created_at`, nil, func(r *sql.Rows) error {
		var f file
		var state string
		err := r.Scan(&f.asset, &f.bytes, &f.root, &state)
		if err == nil && f.bytes > 0 && state != "missing" {
			files = append(files, f)
		}
		return err
	}); err != nil {
		return nil, err
	}
	chains := map[string][]string{}
	var out []billingmod.Stored
	for _, f := range files {
		if chains[f.asset] == nil {
			c, err := s.assetChain(ctx, f.asset)
			if err != nil {
				return nil, err
			}
			chains[f.asset] = c
		}
		name := cmp.Or(places[f.root], "ohne Ort")
		out = append(out, billingmod.Stored{Bytes: f.bytes, Chain: append(slices.Clone(chains[f.asset]), "storage:"+f.root),
			Subject: billingmod.Subject{Type: billingmod.SubjectStorage, ID: f.root, Name: "Speicher · " + name}})
	}
	return out, nil
}

// Parents: wovon ein Träger erbt (für die Anzeige).
func (s billingSource) Parents(ctx context.Context, subjectType, id string) []string {
	if subjectType != billingmod.SubjectAsset {
		return nil
	}
	chain, err := s.assetChain(ctx, id)
	if err != nil || len(chain) == 0 {
		return nil
	}
	return chain[1:]
}

func (s billingSource) Subjects(ctx context.Context) ([]billingmod.Subject, error) {
	events, err := s.events.EventNames(ctx)
	if err != nil {
		return nil, err
	}
	var out []billingmod.Subject
	for id, name := range events {
		out = append(out, billingmod.Subject{Type: billingmod.SubjectEvent, ID: id, Name: name})
	}
	wfs, err := s.workflows.List()
	if err != nil {
		return nil, err
	}
	inWorkflow := map[string]bool{}
	for _, wf := range wfs {
		for _, rt := range wf.Runtime {
			inWorkflow[rt.InstanceID] = true
		}
		if s.owner(wf, events).Type == billingmod.SubjectWorkflow {
			out = append(out, billingmod.Subject{Type: billingmod.SubjectWorkflow, ID: wf.ID, Name: wf.Name})
		}
	}
	defs, err := s.processes.ListDefinitions()
	if err != nil {
		return nil, err
	}
	for _, d := range defs {
		out = append(out, billingmod.Subject{Type: billingmod.SubjectProcess, ID: d.ID, Name: d.Name})
	}
	for _, in := range s.launcher.List() {
		if !inWorkflow[in.ID] {
			out = append(out, billingmod.Subject{Type: billingmod.SubjectInstance, ID: in.ID, Name: in.Label})
		}
	}
	add := func(typ, table, q string) error {
		return s.query(ctx, table, q, nil, func(r *sql.Rows) error {
			sub := billingmod.Subject{Type: typ}
			err := r.Scan(&sub.ID, &sub.Name)
			out = append(out, sub)
			return err
		})
	}
	if err := add(billingmod.SubjectCollection, "collections", `SELECT id, title FROM collections`); err != nil {
		return nil, err
	}
	if err := add(billingmod.SubjectStorage, "storage_locations", `SELECT id, name FROM storage_locations`); err != nil {
		return nil, err
	}
	if err := add(billingmod.SubjectIngest, "ingest_schedules", `SELECT id, name FROM ingest_schedules`); err != nil {
		return nil, err
	}
	for id, name := range jobKinds {
		out = append(out, billingmod.Subject{Type: billingmod.SubjectJobKind, ID: id, Name: name})
	}
	// Leerlauf je Rechner lässt sich ebenfalls einer Kostenstelle (z. B. Allgemeinkosten) zuordnen.
	out = append(out, billingmod.Subject{Type: billingmod.SubjectIdle, ID: "", Name: "Orchestrator"})
	hs, err := s.hosts.ListHosts()
	if err != nil {
		return nil, err
	}
	for _, h := range hs {
		out = append(out, billingmod.Subject{Type: billingmod.SubjectIdle, ID: h.ID, Name: h.Label})
	}
	slices.SortFunc(out, func(a, b billingmod.Subject) int {
		return cmp.Or(cmp.Compare(a.Type, b.Type), cmp.Compare(a.Name, b.Name))
	})
	return out, nil
}
