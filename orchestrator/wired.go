package main

import (
	"log/slog"
	"os"
	"reflect"
)

// Felder von app, die je nach Einrichtung leer bleiben dürfen. Alles andere muss vor dem Betrieb gesetzt sein.
var optionalAppFields = map[string]bool{
	"closers": true, "profileFindings": true, "startupSkipped": true,
	"nc": true, "processJS": true, "launcherNATS": true, // ohne NATS nur lokaler Betrieb
	"rotateSigningKey":  true,                              // bei fest vorgegebenem Geheimnis
	"secretBox":         true,                              // ohne Schlüsseldatei liegen die Geheimnisse unverschlüsselt
	"storageBackendSvc": true, "storageBackendStore": true, // ohne OMP_STORAGE_SECRET_KEY
	"alertSink": true, "alertStatusFn": true, "alertMailStore": true, // ohne eingerichtete Alarmierung
	"uiIso": true, // ohne OMP_UI_ORIGIN_LISTEN
}

// missing nennt die nicht gesetzten Pflichtfelder und fehlenden Verdrahtungen der Dienste.
func (a *app) missing() []string {
	var out []string
	v := reflect.ValueOf(a).Elem()
	for i := range v.NumField() {
		name, f := v.Type().Field(i).Name, v.Field(i)
		if optionalAppFields[name] {
			continue
		}
		switch f.Kind() {
		case reflect.Pointer, reflect.Interface, reflect.Func, reflect.Map, reflect.Slice, reflect.Chan, reflect.String:
			if f.IsZero() {
				out = append(out, name)
			}
		}
	}
	add := func(prefix string, names []string) {
		for _, n := range names {
			out = append(out, prefix+"."+n)
		}
	}
	if a.launcherSvc != nil {
		add("launcherSvc", a.launcherSvc.Unwired())
	}
	if a.workflowSvc != nil {
		add("workflowSvc", a.workflowSvc.Unwired())
	}
	if a.placementEngine != nil {
		add("placementEngine", a.placementEngine.Unwired())
	}
	return out
}

// requireWired beendet den Start, statt mit still abgeschalteten Funktionen zu laufen (AP12, Kap. 158).
func (a *app) requireWired() {
	if m := a.missing(); len(m) > 0 {
		slog.Error("orchestrator start refused: required services are not wired", "missing", m)
		a.close()
		os.Exit(1)
	}
}
