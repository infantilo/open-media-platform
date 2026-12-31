package main

import (
	"errors"
	"strings"
)

// filterNodeTypes filtert den Katalog nach Suchwort und Fachfunktion; unbekannte Formen bleiben unverändert.
func filterNodeTypes(v any, query, provides string) any {
	list, ok := v.([]any)
	if !ok {
		return v
	}
	query = strings.ToLower(query)
	out := []any{}
	for _, e := range list {
		m, ok := e.(map[string]any)
		if !ok {
			continue
		}
		text := strings.ToLower(str(m["type"]) + " " + str(m["label"]) + " " + str(m["description"]))
		if query != "" && !strings.Contains(text, query) {
			continue
		}
		if provides != "" {
			found := false
			ps, _ := m["provides"].([]any)
			for _, p := range ps {
				pm, _ := p.(map[string]any)
				found = found || str(pm["type"]) == provides
			}
			if !found {
				continue
			}
		}
		out = append(out, m)
	}
	return out
}

// templates liefert ohne id nur die Übersicht, mit id die ganze Vorlage.
func templates(v any, id string) (any, error) {
	list, ok := v.([]any)
	if !ok {
		return v, nil
	}
	out := []any{}
	for _, e := range list {
		m, ok := e.(map[string]any)
		if !ok {
			continue
		}
		if id == "" {
			out = append(out, map[string]any{"id": m["id"], "text": m["text"]})
		} else if str(m["id"]) == id {
			return m, nil
		}
	}
	if id != "" {
		return nil, errors.New("unknown template id")
	}
	return out, nil
}

func str(v any) string {
	s, _ := v.(string)
	return s
}
