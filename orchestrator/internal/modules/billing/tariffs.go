package billing

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/module"
)

// Tariffs sind die Preise je Einheit; 0 = diese Einheit kostet nichts.
type Tariffs struct {
	Currency      string  `json:"currency"`
	PerKWh        float64 `json:"perKWh"`
	PerRunHour    float64 `json:"perRunHour"`  // je Stunde eines Events, Workflows, Nodes oder einer Aufnahme
	PerCoreHour   float64 `json:"perCoreHour"` // je belegter CPU-Kern-Stunde
	PerProcessRun float64 `json:"perProcessRun"`
	WattsPerCore  float64 `json:"wattsPerCore"` // Schätzwert für Rechner ohne Leistungsmessung

	PerJobHour        float64 `json:"perJobHour"`        // je Laufstunde eines ffmpeg-Jobs
	PerTranscriptHour float64 `json:"perTranscriptHour"` // je Stunde transkribierten Materials
	PerGBTransfer     float64 `json:"perGBTransfer"`
	PerGBMonth        float64 `json:"perGBMonth"` // Speicherplatz
	SpreadIdle        bool    `json:"spreadIdle"` // Leerlauf ohne eigene Nummer nach CPU-Stunden umlegen
}

// TariffVersion gilt ab einem Tag.
type TariffVersion struct {
	ValidFrom string  `json:"validFrom"`
	Tariffs   Tariffs `json:"tariffs"`
}

// firstDay: "gilt schon immer".
const firstDay = "2000-01-01"

const tariffKey = "billing.tariffs"

func (t Tariffs) validate() error {
	for name, v := range map[string]float64{"perKWh": t.PerKWh, "perRunHour": t.PerRunHour, "perCoreHour": t.PerCoreHour, "perProcessRun": t.PerProcessRun, "wattsPerCore": t.WattsPerCore,
		"perJobHour": t.PerJobHour, "perTranscriptHour": t.PerTranscriptHour, "perGBTransfer": t.PerGBTransfer, "perGBMonth": t.PerGBMonth} {
		if v < 0 || v > 1e6 {
			return fmt.Errorf("%s liegt zwischen 0 und 1000000", name)
		}
	}
	if len(t.Currency) > 8 {
		return errors.New("currency ist länger als 8 Zeichen")
	}
	return nil
}

// tariffsOn: der an `day` geltende Stand (`all` aufsteigend).
func tariffsOn(all []TariffVersion, day string) Tariffs {
	t := Tariffs{Currency: "EUR"}
	for _, v := range all {
		if v.ValidFrom <= day {
			t = v.Tariffs
		}
	}
	return t
}

// legacyTariffs: der Einstellungswert der ersten Stufe, nil wenn es keinen gibt.
func (m *Module) legacyTariffs() (*Tariffs, error) {
	if m.settings == nil {
		return nil, nil
	}
	b, err := m.settings.Get(tariffKey)
	if errors.Is(err, module.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var t Tariffs
	return &t, json.Unmarshal(b, &t)
}
