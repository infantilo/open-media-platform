package checker

import (
	"os"
	"path/filepath"
	"runtime"
)

// DefaultSchemaPath findet docs/descriptor-v0.schema.json (s. findDoc) — für `go run ./tools/contract-check` ebenso wie
// für den Orchestrator, der dieses Paket für die C9-Konformitätsprüfung beim Katalog-Import einbindet.
func DefaultSchemaPath() string { return findDoc("descriptor-v0.schema.json") }

// DefaultMxlSenderTransportSchemaPath/DefaultMxlReceiverTransportSchemaPath finden die byte-genau von specs.amwa.tv
// geladenen BCP-007-03-v1.0.0-Schemas (docs/bcp-007-03/, docs/decisions.md Nachtrag 229 Punkt 2) — kein
// AMWA-nmos-testing-Suite existiert dafür (Stand 2026-09), diese Dateien sind der eigene Ersatz.
func DefaultMxlSenderTransportSchemaPath() string {
	return findDoc(filepath.Join("bcp-007-03", "sender_transport_params_mxl.schema.json"))
}

func DefaultMxlReceiverTransportSchemaPath() string {
	return findDoc(filepath.Join("bcp-007-03", "receiver_transport_params_mxl.schema.json"))
}

// findDoc liefert den Pfad einer Datei unter docs/. Der Quellpfad aus runtime.Caller gilt nur auf dem Rechner, auf dem
// gebaut wurde; ein fertiges Programm (Offline-Paket, Update-Paket) muss die Datei in seiner Installation finden:
// neben dem Programm (<Wurzel>/bin/…) bzw. vom Arbeitsverzeichnis aus aufwärts.
func findDoc(rel string) string {
	var roots []string
	if _, thisFile, _, ok := runtime.Caller(0); ok && filepath.IsAbs(thisFile) {
		// tools/contract-check/checker/schema.go -> Repo-Wurzel: drei Ebenen hoch
		roots = append(roots, filepath.Join(filepath.Dir(thisFile), "..", "..", ".."))
	}
	if exe, err := os.Executable(); err == nil {
		roots = appendWithParents(roots, filepath.Dir(exe))
	}
	if wd, err := os.Getwd(); err == nil {
		roots = appendWithParents(roots, wd)
	}
	return firstDoc(roots, rel)
}

func appendWithParents(roots []string, dir string) []string {
	for i := 0; i < 4; i++ {
		roots = append(roots, dir)
		dir = filepath.Dir(dir)
	}
	return roots
}

// firstDoc: erster vorhandener <Wurzel>/docs/<rel>; sonst der relative Pfad (die Fehlermeldung nennt dann die Datei).
func firstDoc(roots []string, rel string) string {
	for _, r := range roots {
		p := filepath.Join(r, "docs", rel)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return filepath.Join("docs", rel)
}
