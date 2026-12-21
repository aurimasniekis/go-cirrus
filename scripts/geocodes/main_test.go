package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSourceName(t *testing.T) {
	tests := []struct{ source, in, aliases, want string }{
		{"", "MeteoAlarm_Geocodes_2026_11_13.json", "", "MeteoAlarm_Geocodes_2026_11_13.json"},
		{"", "downloads/MeteoAlarm_Geocodes_2026_11_13.json", "", "MeteoAlarm_Geocodes_2026_11_13.json"},
		{"", "a/G.json", "b/A.csv", "G.json + A.csv"},
		{"release-2026-11-13", "MeteoAlarm_Geocodes_2026_11_13.json", "A.csv", "release-2026-11-13"},
	}
	for _, tt := range tests {
		if got := sourceName(tt.source, tt.in, tt.aliases); got != tt.want {
			t.Errorf("sourceName(%q, %q, %q) = %q, want %q", tt.source, tt.in, tt.aliases, got, tt.want)
		}
	}
}

const geo = `{"type":"FeatureCollection","features":[
 {"properties":{"code":"XX002","country":"XX","name":"East","type":"EMMA_ID"},"geometry":{"type":"Polygon","coordinates":[[[1,0],[2,0],[2,1],[1,1],[1,0]]]}},
 {"properties":{"code":"XX001","country":"XX","name":"West","type":"EMMA_ID"},"geometry":{"type":"Polygon","coordinates":[[[0,0],[1,0],[1,1],[0,1],[0,0]]]}}]}`

const aliasCSV = `CODE,ALIAS_CODE,ALIAS_TYPE
XX001,XX22,NUTS3
XX001,XX2,NUTS2
XX001,WC1,WARNCELL
XX002,XX1,FIPS
`

func generate(t *testing.T) []byte {
	t.Helper()
	dir := t.TempDir()
	in, al, out := filepath.Join(dir, "g.json"), filepath.Join(dir, "a.csv"), filepath.Join(dir, "o.json.gz")
	if err := os.WriteFile(in, []byte(geo), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(al, []byte(aliasCSV), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(in, al, out, 0.003, "test"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRunEmbedsTypedAliases(t *testing.T) {
	b := generate(t)
	gz, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Areas []Area `json:"areas"`
	}
	if err := json.NewDecoder(gz).Decode(&f); err != nil {
		t.Fatal(err)
	}
	if len(f.Areas) != 2 || f.Areas[0].Code != "XX001" {
		t.Fatalf("areas not sorted by code: %+v", f.Areas)
	}
	want := [][2]string{{"NUTS2", "XX2"}, {"NUTS3", "XX22"}}
	if got := f.Areas[0].Aliases; len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("aliases %v, want %v (WARNCELL left out)", got, want)
	}
	if got := f.Areas[1].Aliases; len(got) != 1 || got[0] != [2]string{"FIPS", "XX1"} {
		t.Errorf("aliases %v", got)
	}
}

func TestRunReproducible(t *testing.T) {
	if !bytes.Equal(generate(t), generate(t)) {
		t.Error("two runs wrote different bytes")
	}
}

func TestReadAliasesHeader(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.csv")
	if err := os.WriteFile(p, []byte("A,B,C\nx,y,z\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readAliases(p); err == nil {
		t.Error("a file with another header was accepted")
	}
}
