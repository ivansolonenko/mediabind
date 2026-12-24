package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
)

// The demo front-end has no server, so it carries a copy of the defaults. This
// fails when that copy no longer matches.
func TestDemoNamingMatchesTheServer(t *testing.T) {
	const file = "../web/src/demo/mock-data.json"
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var demo struct {
		Formats    Formats             `json:"formats"`
		Qualities  []string            `json:"qualities"`
		IDPrefixes map[string][]string `json:"idPrefixes"`
		Sample     struct {
			Show  json.RawMessage `json:"show"`
			Movie json.RawMessage `json:"movie"`
		} `json:"sample"`
		Preview map[string]map[string]string `json:"preview"`
	}
	if err := json.Unmarshal(raw, &demo); err != nil {
		t.Fatal(err)
	}
	same := func(what string, got, want any) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %s has %+v, the server has %+v", what, file, got, want)
		}
	}
	same("formats", demo.Formats, defaultFormats())
	same("qualities", demo.Qualities, qualities)
	same("idPrefixes", demo.IDPrefixes, map[string][]string{"show": showIDPrefixes, "movie": movieIDPrefixes})

	body, err := json.Marshal(map[string]any{
		"formats": defaultFormats(), "show": demo.Sample.Show, "movie": demo.Sample.Movie,
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	newTestApp(t, t.TempDir()).handlePreview(rec, httptest.NewRequest("POST", "/api/preview", bytes.NewReader(body)))
	var parts map[string]map[string]previewPart
	if err := json.Unmarshal(rec.Body.Bytes(), &parts); err != nil {
		t.Fatalf("%d %s: %v", rec.Code, rec.Body, err)
	}
	names := map[string]map[string]string{}
	for group, list := range parts {
		names[group] = map[string]string{}
		for key, p := range list {
			names[group][key] = p.Value + p.Error
		}
	}
	same("preview", demo.Preview, names)
}
