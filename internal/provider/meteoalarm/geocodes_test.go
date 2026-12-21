package meteoalarm

import (
	"slices"
	"testing"

	"github.com/aurimasniekis/go-cirrus/internal/provider"
)

// Public city coordinates and the codes MeteoAlarm lists for their areas.
func TestLocateAndAliases(t *testing.T) {
	var c Client
	tests := []struct {
		name     string
		lat, lon float64
		want     []string // provider.RegionKey of expected regions
		not      []string
	}{
		{"Vilnius", 54.6872, 25.2797, []string{"LT010", "NUTS3:LT00A"}, []string{"NUTS3:LT010"}},
		{"Brussels", 50.8503, 4.3517, []string{"BE004", "NUTS2:BE10"}, nil},
		{"Sofia", 42.6977, 23.3219, []string{"BG017", "NUTS3:BG411"}, nil},
		{"Paris", 48.8566, 2.3522, []string{"FR101", "NUTS3:FR101"}, nil},
		{"Budapest", 47.4979, 19.0402, []string{"HU006", "NUTS2:HU10"}, nil},
		{"Dublin", 53.3498, -6.2603, []string{"IE012", "FIPS:EI07"}, nil},
	}
	for _, tt := range tests {
		var keys []string
		for _, r := range Locate(tt.lat, tt.lon) {
			keys = append(keys, r.Key())
			keys = append(keys, c.RegionAliases(r.Code)...)
		}
		for _, w := range tt.want {
			if !slices.Contains(keys, w) {
				t.Errorf("%s: %v lacks %s", tt.name, keys, w)
			}
		}
		for _, n := range tt.not {
			if slices.Contains(keys, n) {
				t.Errorf("%s: %v has %s", tt.name, keys, n)
			}
		}
	}
}

func TestRegionKey(t *testing.T) {
	if k := (provider.Region{Type: "EMMA_ID", Code: "LT010"}).Key(); k != "LT010" {
		t.Errorf("EMMA key %q", k)
	}
	if k := (provider.Region{Code: "LT010"}).Key(); k != "LT010" {
		t.Errorf("untyped key %q", k)
	}
	if k := (provider.Region{Type: "NUTS3", Code: "LT010"}).Key(); k != "NUTS3:LT010" {
		t.Errorf("NUTS3 key %q", k)
	}
}
