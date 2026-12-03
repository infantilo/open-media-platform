package workflows

import "github.com/infantilo/openmediaplatform/orchestrator/internal/mxlflows"

// Weiche Größengrenze der eigenen Domain (Kap. 103 Teil 6): /dev/shm ist ein gemeinsames tmpfs, eine harte Grenze je
// Domain bräuchte einen eigenen Mount (Root). Hier wird deshalb nur gemessen und gemeldet. Gemessen wird nur auf dem
// Orchestrator-Rechner; Flows auf entfernten Hosts zählen nicht.

// DomainOverLimit beschreibt einen laufenden Workflow, dessen Domain größer ist als erlaubt.
type DomainOverLimit struct {
	WorkflowID, Workflow, Domain string
	UsedMB, LimitMB              uint64
}

// DomainsOverLimit prüft alle gestarteten Workflows mit Größengrenze.
func (s *Service) DomainsOverLimit() ([]DomainOverLimit, error) {
	if s.domains == nil {
		return nil, nil
	}
	list, err := s.store.List()
	if err != nil {
		return nil, err
	}
	var out []DomainOverLimit
	for _, wf := range list {
		limit := uint64(wf.Definition.Settings.DomainLimitMB)
		if wf.Status != StatusStarted || !wf.Definition.Settings.Isolated || limit == 0 {
			continue
		}
		name := OwnDomainName(wf.ID)
		path, err := s.domains.Resolve(name)
		if err != nil {
			continue
		}
		if used := domainBytes(path) >> 20; used > limit {
			out = append(out, DomainOverLimit{WorkflowID: wf.ID, Workflow: wf.Name, Domain: name, UsedMB: used, LimitMB: limit})
		}
	}
	return out, nil
}

func domainBytes(path string) (sum uint64) {
	flows, err := mxlflows.Scan(path, mxlflows.Options{})
	if err != nil {
		return 0
	}
	for _, f := range flows {
		if f.SizeBytes > 0 {
			sum += uint64(f.SizeBytes)
		}
	}
	return sum
}
