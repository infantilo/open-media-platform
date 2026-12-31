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
	PerRunHour    float64 `json:"perRunHour"`  // je Stunde eines Events, Workflows oder einzeln gestarteten Nodes
	PerCoreHour   float64 `json:"perCoreHour"` // je belegter CPU-Kern-Stunde
	PerProcessRun float64 `json:"perProcessRun"`
	WattsPerCore  float64 `json:"wattsPerCore"` // Schätzwert für Rechner ohne Leistungsmessung
}

const tariffKey = "billing.tariffs"

func (t Tariffs) validate() error {
	for name, v := range map[string]float64{"perKWh": t.PerKWh, "perRunHour": t.PerRunHour, "perCoreHour": t.PerCoreHour, "perProcessRun": t.PerProcessRun, "wattsPerCore": t.WattsPerCore} {
		if v < 0 || v > 1e6 {
			return fmt.Errorf("%s liegt zwischen 0 und 1000000", name)
		}
	}
	if len(t.Currency) > 8 {
		return errors.New("currency ist länger als 8 Zeichen")
	}
	return nil
}

func (m *Module) tariffs() (Tariffs, error) {
	t := Tariffs{Currency: "EUR"}
	if m.settings == nil {
		return t, nil
	}
	b, err := m.settings.Get(tariffKey)
	if errors.Is(err, module.ErrNotFound) {
		return t, nil
	}
	if err != nil {
		return t, err
	}
	err = json.Unmarshal(b, &t)
	return t, err
}
