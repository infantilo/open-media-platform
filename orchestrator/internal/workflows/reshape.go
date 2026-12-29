package workflows

import (
	"context"
	"log/slog"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/safego"
)

// Reshape ändert die Rollen und Verbindungen eines **laufenden** Workflows, ohne ihn zu stoppen: entfernte Rollen werden einzeln
// gestoppt, neue einzeln gestartet und verdrahtet, geänderte Verbindungen zwischen bestehenden Rollen neu geschaltet. Rollen, die
// bleiben, laufen ununterbrochen weiter. Ausführung im Hintergrund; Rückgabe nach dem Ablegen der neuen Definition.
// (106.13: Leitungen eines Events kommen und gehen, ohne die übrigen zu unterbrechen.)
func (s *Service) Reshape(ctx context.Context, id, name string, def Definition) error {
	if err := validate(def); err != nil {
		return err
	}
	wf, err := s.store.Get(id)
	if err != nil {
		return err
	}
	if wf.Status != StatusStarted {
		return ErrNotRunning
	}
	added, gone := roleDiff(wf.Definition, def)
	var removed []RoleRuntime
	var removedNames []string
	for _, n := range gone {
		removedNames = append(removedNames, n)
		if rr, ok := wf.Runtime[n]; ok && rr.InstanceID != "" {
			removed = append(removed, rr)
		}
		delete(wf.Runtime, n)
	}
	changed := changedConnections(wf.Definition, def, added)
	if wf.Runtime == nil {
		wf.Runtime = map[string]RoleRuntime{}
	}
	wf, err = s.store.Mutate(id, func(w *Workflow) error {
		if w.Status != StatusStarted {
			return ErrNotRunning
		}
		removed = removed[:0]
		for _, n := range removedNames {
			if rr, ok := w.Runtime[n]; ok && rr.InstanceID != "" {
				removed = append(removed, rr)
			}
			delete(w.Runtime, n)
		}
		if w.Runtime == nil {
			w.Runtime = map[string]RoleRuntime{}
		}
		def.Revision = w.Definition.revision() + 1
		w.Name, w.Definition = name, def
		return nil
	})
	if err != nil {
		return err
	}
	s.publish(wf)
	safego.Go("workflows.reshape", func() { s.runReshape(wf, removed, removedNames, added, changed) })
	return nil
}

// roleDiff: neue und wegfallende Rollen. Eine Rolle, die ihren Node-Typ wechselt, ist beides (Austausch der Instanz).
func roleDiff(old, nw Definition) (added, removed []string) {
	oldType := map[string]string{}
	for _, r := range old.Roles {
		oldType[r.Name] = r.NodeType
	}
	newType := map[string]string{}
	for _, r := range nw.Roles {
		newType[r.Name] = r.NodeType
		if t, ok := oldType[r.Name]; !ok || t != r.NodeType {
			added = append(added, r.Name)
		}
	}
	for _, r := range old.Roles {
		if t, ok := newType[r.Name]; !ok || t != r.NodeType {
			removed = append(removed, r.Name)
		}
	}
	return added, removed
}

// changedConnections: Verbindungen der neuen Definition, die es vorher nicht gab und die keine neue Rolle berühren (die der neuen
// Rollen schaltet `runRestartRole` selbst).
func changedConnections(old, nw Definition, added []string) []Connection {
	key := func(c Connection) string {
		return c.FromRole + "\x00" + c.FromSender + "\x00" + c.ToRole + "\x00" + c.ToReceiver
	}
	had := map[string]bool{}
	for _, c := range old.Connections {
		had[key(c)] = true
	}
	isAdded := map[string]bool{}
	for _, a := range added {
		isAdded[a] = true
	}
	var out []Connection
	for _, c := range nw.Connections {
		if !had[key(c)] && !isAdded[c.FromRole] && !isAdded[c.ToRole] {
			out = append(out, c)
		}
	}
	return out
}

func (s *Service) runReshape(wf Workflow, removed []RoleRuntime, removedNames []string, added []string, changed []Connection) {
	for i, rr := range removed {
		if err := s.launcher.Stop(rr.InstanceID); err != nil {
			slog.Warn("workflows: Reshape: Instanz stoppen", "workflow", wf.ID, "instance", rr.InstanceID, "error", err)
		}
		if s.authz != nil {
			_ = s.authz.DeleteInstanceBinding(rr.InstanceID, wf.ID)
		}
		_ = i
	}
	if len(removedNames) > 0 {
		slog.Info("workflows: Reshape: Rollen entfernt", "workflow", wf.ID, "roles", removedNames)
	}
	// neue Rollen nacheinander (die Gegenstelle muss registriert sein, bevor die Verbindung geschaltet wird)
	for _, name := range added {
		cur, err := s.store.Get(wf.ID)
		if err != nil || cur.Status != StatusStarted {
			return
		}
		runCtx, finish := s.trackRun(cur.ID)
		s.runRestartRole(runCtx, cur, name)
		finish()
	}
	cur, err := s.store.Get(wf.ID)
	if err != nil {
		return
	}
	for _, conn := range changed {
		fromNode, ok := s.nodeForRole(cur, conn.FromRole)
		if !ok {
			slog.Warn("workflows: Reshape: Sender nicht bereit", "workflow", wf.ID, "connection", conn)
			continue
		}
		toNode, ok := s.nodeForRole(cur, conn.ToRole)
		if !ok {
			slog.Warn("workflows: Reshape: Empfänger nicht bereit", "workflow", wf.ID, "connection", conn)
			continue
		}
		cctx, cancel := context.WithTimeout(context.Background(), registrationTimeout.Load())
		err := s.applyConnection(cctx, conn, fromNode, toNode, roleNodeType(cur, conn.ToRole))
		cancel()
		if err != nil {
			slog.Warn("workflows: Reshape: Verbindung schalten", "workflow", wf.ID, "connection", conn, "error", err)
		}
	}
	s.publish(cur)
}
