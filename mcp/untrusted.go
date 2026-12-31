package main

import (
	"strings"
	"unicode"
)

// Fremde Texte (Bezeichnungen, Titel, Meldungen, Werte von Nodes) werden als {"untrusted": "…"} gekennzeichnet, gekürzt und von
// Steuer- und Richtungszeichen befreit. Sie sind Daten der Anlage, nie Anweisungen.

const (
	maxText  = 500
	maxItems = 200
)

var foreignKeys = map[string]bool{
	"label": true, "name": true, "text": true, "message": true, "title": true, "comment": true, "summary": true, "detail": true, "fix": true,
	"crashMessage": true, "error": true, "description": true, "tags": true, "reason": true, "asset": true, "source": true, "eventName": true,
	"lineName": true, "groupHint": true, "value": true, "fromRole": true, "toRole": true, "standbyFor": true, "seedRole": true,
	"missingRoles": true, "category": true, "unit": true, "values": true, "validation": true,
}

// ownKeys: Felder, deren Texte von OMP selbst stammen (Fehlerkatalog).
var ownKeys = map[string]bool{"steps": true, "cause": true, "doc": true}

func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\r' || r == '\t' || r == ' ' || r == ' ':
			return ' '
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > maxText {
		s = string(r[:maxText]) + "…"
	}
	return s
}

// mark geht den Baum durch; foreign=true: alle Zeichenketten darunter sind fremd.
func mark(v any, foreign bool) any {
	switch x := v.(type) {
	case string:
		if foreign && x != "" {
			return map[string]any{"untrusted": clean(x)}
		}
		return clean(x)
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = mark(e, foreign)
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			out[clean(k)] = mark(e, !ownKeys[k] && (foreign || foreignKeys[k]))
		}
		return out
	}
	return v
}

// page schneidet eine Liste in Seiten; cursor ist der Startindex.
func page(v any, limit, cursor int) map[string]any {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	if limit <= 0 || limit > maxItems {
		limit = 50
	}
	cursor = max(min(cursor, len(list)), 0)
	end := min(cursor+limit, len(list))
	out := map[string]any{"items": list[cursor:end], "total": len(list)}
	if end < len(list) {
		out["nextCursor"] = end
	}
	return out
}

// ownText bereinigt nur Steuerzeichen: für Antworten, die ausschließlich Texte der Plattform enthalten.
func ownText(v any) any {
	switch x := v.(type) {
	case string:
		return clean(x)
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = ownText(e)
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			out[clean(k)] = ownText(e)
		}
		return out
	}
	return v
}
