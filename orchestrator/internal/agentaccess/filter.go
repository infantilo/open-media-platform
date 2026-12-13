package agentaccess

import (
	"net"
	"regexp"
	"strings"
	"unicode"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/support"
)

// Der Ausgabefilter (ARCHITECTURE.md §41.10) lässt nur ausdrücklich aufgeführte Felder durch. Alles, was in keiner Feldliste
// steht, verlässt den Orchestrator nicht.

const (
	Withheld   = "[withheld]"
	Hidden     = "[hidden]"
	maxTextLen = 500
	maxDepth   = 24
)

// Ctx ist der Zustand eines Filterlaufs.
type Ctx struct {
	AccessID   string
	Settings   Settings
	Pseudonyms *Pseudonyms
	// Users/Hosts: bekannte Benutzer- und Rechnernamen, die auch in erlaubten Texten ersetzt werden.
	Users []string
	Hosts []string
}

// Rule entscheidet für einen JSON-Wert, was davon ausgegeben wird (ok=false: Feld entfällt).
type Rule interface {
	apply(v any, c *Ctx, depth int) (any, bool)
}

// Apply filtert einen dekodierten JSON-Wert.
func Apply(r Rule, v any, c *Ctx) any {
	out, ok := r.apply(v, c, 0)
	if !ok {
		return nil
	}
	return out
}

type ruleFunc func(v any, c *Ctx, depth int) (any, bool)

func (f ruleFunc) apply(v any, c *Ctx, depth int) (any, bool) {
	if depth > maxDepth {
		return nil, false
	}
	return f(v, c, depth)
}

func scalar(v any) bool {
	switch v.(type) {
	case nil, bool, float64:
		return true
	}
	return false
}

// Num: nur Zahlen, Wahrheitswerte, null.
var Num Rule = ruleFunc(func(v any, _ *Ctx, _ int) (any, bool) {
	if scalar(v) {
		return v, true
	}
	return nil, false
})

var identifierRe = regexp.MustCompile(`^[A-Za-z0-9_.:+/ -]{0,100}$`)

// ID: Kennungen, Zustände, Typnamen und Zeitstempel. Alles, was nicht wie eine Kennung aussieht, wird zurückgehalten.
var ID Rule = ruleFunc(func(v any, c *Ctx, _ int) (any, bool) {
	if scalar(v) {
		return v, true
	}
	s, ok := v.(string)
	if !ok {
		return nil, false
	}
	if !identifierRe.MatchString(s) || strings.Count(s, " ") > 1 {
		return Withheld, true
	}
	return c.Scrub(s), true
})

// Label: Bezeichnung von Nodes, Workflows, Rollen; sichtbar, sofern nicht abgeschaltet.
var Label Rule = ruleFunc(func(v any, c *Ctx, _ int) (any, bool) {
	s, ok := v.(string)
	if !ok {
		return nil, false
	}
	if s == "" {
		return "", true
	}
	if c.Settings.HideLabels {
		return Hidden, true
	}
	return c.Clean(s, 120), true
})

func pseudo(kind string) Rule {
	return ruleFunc(func(v any, c *Ctx, _ int) (any, bool) {
		s, ok := v.(string)
		if !ok {
			return nil, false
		}
		if s == "" {
			return "", true
		}
		return c.Pseudonyms.For(c.AccessID, kind, s), true
	})
}

// Person, Org, Addr: Platzhalter statt Wert.
var (
	Person = pseudo("person")
	Org    = pseudo("org")
	Addr   = pseudo("addr")
)

// Text: Freitext einer Gruppe; nur, wenn die Administration die Gruppe freigegeben hat.
func Text(group string) Rule {
	return ruleFunc(func(v any, c *Ctx, _ int) (any, bool) {
		s, ok := v.(string)
		if !ok {
			return nil, false
		}
		if s == "" {
			return "", true
		}
		if !c.Settings.Released(group) {
			return Withheld, true
		}
		return c.Clean(s, maxTextLen), true
	})
}

// statusWords: feste Zustandswörter, die auch ohne Freigabe sichtbar bleiben.
var statusWords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields("true false on off ok okay healthy unhealthy partiallyHealthy allUp someDown allDown inactive active playing stopped paused idle " +
		"running ready starting stopping error warning fault unknown online offline connected disconnected notUsed none auto manual " +
		"live hold armed recording standby primary backup main enabled disabled locked unlocked free acquiring notLocked") {
		m[strings.ToLower(w)] = true
	}
	return m
}()

// Value: Parameter- und Zustandswerte beliebiger Nodes. Zahlen und Wahrheitswerte bleiben, Zeichenketten nur als bekanntes
// Zustandswort oder nach Freigabe der Gruppe „values“.
var Value Rule = ruleFunc(func(v any, c *Ctx, depth int) (any, bool) {
	switch x := v.(type) {
	case nil, bool, float64:
		return x, true
	case string:
		if x == "" || statusWords[strings.ToLower(x)] {
			return x, true
		}
		if !c.Settings.Released(TextValues) {
			return Withheld, true
		}
		return c.Clean(x, maxTextLen), true
	case []any, map[string]any:
		if !c.Settings.Released(TextValues) {
			return Withheld, true
		}
		return c.scrubAll(x, depth), true
	}
	return nil, false
})

// scrubAll bereinigt eine freigegebene Struktur; geheimnisverdächtige Schlüssel entfallen ganz.
func (c *Ctx) scrubAll(v any, depth int) any {
	if depth > maxDepth {
		return nil
	}
	switch x := v.(type) {
	case string:
		return c.Clean(x, maxTextLen)
	case []any:
		out := make([]any, 0, len(x))
		for _, e := range x {
			out = append(out, c.scrubAll(e, depth+1))
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			if secretName.MatchString(k) {
				continue
			}
			out[c.Clean(k, 80)] = c.scrubAll(e, depth+1)
		}
		return out
	}
	return v
}

var secretName = regexp.MustCompile(`(?i)(password|passwort|passwd|passphrase|secret|token|apikey|api_key|private|credential|authorization|cookie|key$|dsn|extraenv|env$|sdp|invite)`)

// Obj: nur die genannten Felder.
type Obj map[string]Rule

func (o Obj) apply(v any, c *Ctx, depth int) (any, bool) {
	m, ok := v.(map[string]any)
	if !ok || depth > maxDepth {
		return nil, false
	}
	out := map[string]any{}
	for k, r := range o {
		val, present := m[k]
		if !present {
			continue
		}
		if val == nil {
			out[k] = nil
			continue
		}
		if f, ok := r.apply(val, c, depth+1); ok {
			out[k] = f
		}
	}
	return out, true
}

// List wendet eine Regel auf jedes Element an.
func List(r Rule) Rule {
	return ruleFunc(func(v any, c *Ctx, depth int) (any, bool) {
		a, ok := v.([]any)
		if !ok {
			return nil, false
		}
		out := make([]any, 0, len(a))
		for _, e := range a {
			if f, ok := r.apply(e, c, depth+1); ok {
				out = append(out, f)
			}
		}
		return out, true
	})
}

var keyRe = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,80}$`)

// MapOf: Abbildung mit beliebigen Schlüsseln (nur Kennungen), Werte nach r.
func MapOf(r Rule) Rule {
	return ruleFunc(func(v any, c *Ctx, depth int) (any, bool) {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, false
		}
		out := map[string]any{}
		for k, e := range m {
			if !keyRe.MatchString(k) || secretName.MatchString(k) {
				continue
			}
			if f, ok := r.apply(e, c, depth+1); ok {
				out[c.Scrub(k)] = f
			}
		}
		return out, true
	})
}

var (
	reURL   = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s"'<>\]\)]+`)
	reEmail = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	reMAC   = regexp.MustCompile(`\b(?:[0-9A-Fa-f]{2}[:-]){5}[0-9A-Fa-f]{2}\b`)
	reIPv4  = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}(?::\d{1,5})?\b`)
	reIPv6  = regexp.MustCompile(`(?:[0-9A-Fa-f]{0,4}:){2,7}[0-9A-Fa-f]{0,4}`)
	rePath  = regexp.MustCompile(`(^|[\s="'(])((?:/[A-Za-z0-9._~+-]+){2,}/?|[A-Za-z]:\\[^\s"']+)`)
	rePhone = regexp.MustCompile(`(^|\s)\+\d[\d /()-]{6,}\d`)
)

// Scrub ersetzt Zugangsdaten, Adressen, Pfade, E-Mail, Telefonnummern sowie bekannte Benutzer- und Rechnernamen.
func (c *Ctx) Scrub(s string) string {
	if s == "" {
		return s
	}
	s = support.RedactText(s)
	ph := func(kind string) func(string) string {
		return func(m string) string { return c.Pseudonyms.For(c.AccessID, kind, m) }
	}
	s = reURL.ReplaceAllStringFunc(s, ph("addr"))
	s = reEmail.ReplaceAllStringFunc(s, ph("person"))
	s = reMAC.ReplaceAllStringFunc(s, ph("addr"))
	s = reIPv4.ReplaceAllStringFunc(s, ph("addr"))
	s = reIPv6.ReplaceAllStringFunc(s, func(m string) string {
		if net.ParseIP(m) == nil {
			return m // z. B. Uhrzeit
		}
		return c.Pseudonyms.For(c.AccessID, "addr", m)
	})
	s = rePath.ReplaceAllStringFunc(s, func(m string) string {
		g := rePath.FindStringSubmatch(m)
		return g[1] + c.Pseudonyms.For(c.AccessID, "addr", g[2])
	})
	s = rePhone.ReplaceAllStringFunc(s, func(m string) string {
		g := rePhone.FindStringSubmatch(m)
		return g[1] + c.Pseudonyms.For(c.AccessID, "person", strings.TrimSpace(m))
	})
	s = c.replaceNames(s, c.Users, "person")
	s = c.replaceNames(s, c.Hosts, "addr")
	return s
}

func (c *Ctx) replaceNames(s string, names []string, kind string) string {
	for _, n := range names {
		if len(n) < 3 || !strings.Contains(strings.ToLower(s), strings.ToLower(n)) {
			continue
		}
		re, err := regexp.Compile(`(?i)(^|[^A-Za-z0-9])` + regexp.QuoteMeta(n) + `($|[^A-Za-z0-9])`)
		if err != nil {
			continue
		}
		ph := c.Pseudonyms.For(c.AccessID, kind, n)
		s = re.ReplaceAllString(s, "${1}"+ph+"${2}")
	}
	return s
}

// Clean bereinigt fremden Text: Scrub, Steuer- und Richtungszeichen entfernen, Leerraum normalisieren, kürzen.
func (c *Ctx) Clean(s string, limit int) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			return ' '
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == ' ' || r == ' ':
			return -1
		}
		return r
	}, s)
	s = c.Scrub(strings.TrimSpace(s))
	if r := []rune(s); len(r) > limit {
		s = string(r[:limit]) + "…"
	}
	return s
}
