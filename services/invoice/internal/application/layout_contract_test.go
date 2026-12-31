package application

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

// Die Oberfläche wird mit genau diesen Vorgaben geprüft. Nach einer gewollten Änderung:
// UPDATE_FIXTURE=1 go test ./internal/application -run LayoutFixture
const layoutFixture = "../../../../frontend/e2e/document-layout.fixture.json"

func TestLayoutFixtureMatchesBrowserTests(t *testing.T) {
	want, err := json.MarshalIndent(map[string]any{"defaults": defaultSettings(), "rules": layoutRules()}, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, '\n')
	if os.Getenv("UPDATE_FIXTURE") != "" {
		if err := os.WriteFile(layoutFixture, want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	stored, err := os.ReadFile(layoutFixture)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.ReplaceAll(stored, []byte("\r\n"), []byte("\n")), want) {
		t.Error("document-layout.fixture.json passt nicht mehr zu den Vorgaben des Dienstes")
	}
}
