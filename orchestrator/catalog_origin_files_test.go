package main

import (
	"encoding/json"
	"os"
	"testing"
)

// Jede mitgelieferte Fremdfunktion nennt Anbieter, Version und Lizenz.
func TestShippedForeignCatalogEntriesDeclareOrigin(t *testing.T) {
	data, err := os.ReadFile("../deploy/mxl-stack/catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	var entries []struct{ Type, Vendor, SoftwareVersion, License string }
	if err := json.Unmarshal(data, &entries); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Vendor == "" || e.SoftwareVersion == "" || e.License == "" {
			t.Errorf("%s: vendor/softwareVersion/license fehlt (%+v)", e.Type, e)
		}
	}
}
