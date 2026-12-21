package material

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/asset"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/modules/review"
)

// Ausgabe (Fachdienste N4): Ein Schnittdienst legt sein Ergebnis als Asset mit **Herkunftsliste** an. Der eingebaute News Cut und
// ein fremder Dienst gehen denselben Weg (`RegisterResult`); der Eingang nimmt das Asset von dort in QC und Freigabe.

// AssetWriter ist, was die Registrierung vom Asset-Speicher braucht (*asset.Store).
type AssetWriter interface {
	CreateAsset(assetType, title, description, createdBy, ownerOrgID string) (asset.Asset, error)
	CreateVersion(assetID, parentVersionID, changeReason, createdBy string) (asset.AssetVersion, error)
	CreateRepresentation(r asset.Representation) (asset.Representation, error)
	GetAsset(id string) (asset.Asset, error)
	UpdateAssetMetadata(id string, expectedRowVersion int, metadata asset.Metadata, updatedBy string) (asset.Asset, error)
	PublishVersion(id string) (asset.AssetVersion, error)
	UpdateAssetStatus(id string, expectedRowVersion int, newStatus, updatedBy string) (asset.Asset, error)
}

// ResultSource: ein Stück Quellmaterial im Ergebnis (Herkunft).
type ResultSource struct {
	Ref   string `json:"ref"`
	Title string `json:"title,omitempty"`
	Track string `json:"track,omitempty"`
	In    int64  `json:"in"`
	Out   int64  `json:"out"`
	At    int64  `json:"at"`
}

// ResultInput beschreibt ein fertiges Ergebnis.
type ResultInput struct {
	Title string
	// Producer: wer es erzeugt hat („News Cut“, Name des Dienstes); steht als Änderungsgrund und in den Metadaten.
	Producer string
	// Actor: die Person, in deren Namen es entsteht.
	Actor   string
	Path    string
	Rate    review.Rate
	Sources []ResultSource
	// Extra: zusätzliche Systemmetadaten des Erzeugers (z. B. Projekt und Revision); die Schlüssel `sources`, `rate` und
	// `producer` sind reserviert.
	Extra map[string]any
}

// RegisterResult legt Asset, Version, Darstellung und Metadaten an, veröffentlicht die Version und setzt den Status
// „registriert“. Liefert die Asset-Kennung.
func RegisterResult(w AssetWriter, in ResultInput) (string, error) {
	if w == nil {
		return "", nil
	}
	a, err := w.CreateAsset("video", in.Title, in.Producer, in.Actor, "")
	if err != nil {
		return "", err
	}
	v, err := w.CreateVersion(a.ID, "", in.Producer, in.Actor)
	if err != nil {
		return "", err
	}
	rep := asset.Representation{AssetVersionID: v.ID, Type: "rendered", Storage: asset.StorageLocation{Provider: "filesystem", URI: in.Path},
		Container: strings.TrimPrefix(filepath.Ext(in.Path), ".")}
	if st, e := os.Stat(in.Path); e == nil {
		size := st.Size()
		rep.SizeBytes = &size
	}
	if _, err := w.CreateRepresentation(rep); err != nil {
		return "", err
	}
	from := make([]map[string]any, 0, len(in.Sources))
	for _, c := range in.Sources {
		from = append(from, map[string]any{"ref": c.Ref, "title": c.Title, "track": c.Track, "in": c.In, "out": c.Out, "at": c.At})
	}
	cur, err := w.GetAsset(a.ID)
	if err != nil {
		return "", err
	}
	sys := map[string]any{}
	for k, v := range in.Extra {
		sys[k] = v
	}
	sys["rate"], sys["sources"], sys["producer"] = in.Rate, from, in.Producer
	if _, err := w.UpdateAssetMetadata(a.ID, cur.RowVersion, asset.Metadata{System: sys}, in.Actor); err != nil {
		return "", err
	}
	if _, err := w.PublishVersion(v.ID); err != nil {
		return "", err
	}
	if cur, err = w.GetAsset(a.ID); err == nil {
		_, err = w.UpdateAssetStatus(a.ID, cur.RowVersion, asset.StatusRegistered, in.Actor)
	}
	return a.ID, err
}

// ErrOutsideResultDir: die Datei liegt nicht im Ausgabeverzeichnis für Ergebnisse.
var ErrOutsideResultDir = errors.New("Datei liegt nicht im Ausgabeverzeichnis für Ergebnisse")

// CheckResultPath prüft, dass `path` eine vorhandene reguläre Datei **innerhalb** von `root` ist (Symlinks aufgelöst). Ohne diese
// Prüfung könnte ein Dienst jede lesbare Datei des Rechners als Asset anmelden und über die Vorschau auslesen.
func CheckResultPath(root, path string) (string, error) {
	if root == "" || path == "" || !filepath.IsAbs(path) {
		return "", fmt.Errorf("%w: absoluter Pfad erforderlich", ErrOutsideResultDir)
	}
	absRoot, err := filepath.Abs(root) // der Standard ist relativ (data/material-out)
	if err != nil {
		return "", err
	}
	r, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", fmt.Errorf("Ausgabeverzeichnis nicht lesbar: %w", err)
	}
	p, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("%w: Datei nicht lesbar", ErrOutsideResultDir)
	}
	if rel, err := filepath.Rel(r, p); err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return "", ErrOutsideResultDir
	}
	if st, err := os.Stat(p); err != nil || !st.Mode().IsRegular() {
		return "", fmt.Errorf("%w: keine reguläre Datei", ErrOutsideResultDir)
	}
	return p, nil
}
