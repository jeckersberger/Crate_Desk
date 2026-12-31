package language

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func use(t *testing.T, texts map[string]string) catalog {
	t.Helper()
	return build(texts)
}

func TestTranslateFillsInValues(t *testing.T) {
	texts := use(t, map[string]string{
		"Das Projekt fehlt.": "The project is missing.",
		"Die Notiz":          "The note",
		"%s darf höchstens %d Zeichen lang sein": "%s may be at most %d characters long",
		"%s ist %s": "%[2]s is %[1]s",
		"Der Rabatt muss zwischen 0 und 100 % liegen": "The discount must be between 0 and 100 %",
		"Höchstens %d %% Rabatt":                      "At most %d %% discount",
	})
	for message, want := range map[string]string{
		"Das Projekt fehlt.":                            "The project is missing.",
		"Die Notiz darf höchstens 50 Zeichen lang sein": "The note may be at most 50 characters long",
		"A ist B": "B is A",
		"Der Rabatt muss zwischen 0 und 100 % liegen": "The discount must be between 0 and 100 %",
		"Höchstens 30 % Rabatt":                       "At most 30 % discount",
		"Unbekannter Text":                            "Unbekannter Text",
		"":                                            "",
	} {
		if got := translate(texts, message, 2); got != want {
			t.Errorf("%q became %q, want %q", message, got, want)
		}
	}
}

func TestMiddlewareReachesWrappedWriters(t *testing.T) {
	for header, want := range map[string]string{"": "de", "de": "de", "en": "en", "en-GB,en;q=0.9": "en", "en;q=0.5": "en", "fr, en": "de", "../x": "de"} {
		handler := Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if got := Of(wrapped{w}); got != want || From(r) != want {
				t.Errorf("%q: language %q, want %q", header, got, want)
			}
			w.(http.Flusher).Flush()
		}))
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.Header.Set("Accept-Language", header)
		handler.ServeHTTP(httptest.NewRecorder(), request)
	}
}

type wrapped struct{ http.ResponseWriter }

func (w wrapped) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func TestTranslateAssembledTexts(t *testing.T) {
	for source, want := range map[string]string{
		"Staffel ab 3 Tagen: 4 Tage × 8,00 € = 32,00 €":                        "Tier from 3 days: 4 days × 8,00 € = 32,00 €",
		"Fester Preis ab 3 Tagen: 20,00 € + 2 weitere Tage × 5,00 € = 30,00 €": "Fixed price from 3 days: 20,00 € + 2 further days × 5,00 € = 30,00 €",
		"1 Woche × 50,00 € + 1 Tag × 9,00 € = 59,00 €":                         "1 week × 50,00 € + 1 day × 9,00 € = 59,00 €",
		"Saisonzuschlag 10 % für 2 von 5 Tagen":                                "Seasonal surcharge 10 % for 2 of 5 days",
		"Muster GmbH hat das Angebot angenommen. Nachricht: Danke.":            "Muster GmbH has accepted the quote. Message: Danke.",
		"Angebot AN-7 abgelehnt":                                               "Quote AN-7 declined",
	} {
		if got := Translate("en", source); got != want {
			t.Errorf("%q: got %q", source, got)
		}
	}
}

func TestLocalizeOnlyTouchesMarkedFields(t *testing.T) {
	type line struct {
		Name string   `json:"name"`
		Why  []string `json:"why" translate:"true"`
	}
	type answer struct {
		Total int64   `json:"total"`
		Lines []*line `json:"lines"`
	}
	const message = "Der Eintrag wurde nicht gefunden."
	data := answer{Total: 9007199254740993, Lines: []*line{{Name: message, Why: []string{message, "Freitext"}}}}
	raw, err := json.Marshal(Localize("en", data))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"lines":[{"name":"` + message + `","why":["` + Translate("en", message) + `","Freitext"]}],"total":9007199254740993}`
	if string(raw) != want || Translate("en", message) == message {
		t.Errorf("got %s", raw)
	}
	if data.Lines[0].Why[0] != message {
		t.Error("the original data must stay unchanged")
	}
	if got, ok := Localize("de", data).(answer); !ok || got.Total != data.Total {
		t.Error("German answers are passed through")
	}
}
