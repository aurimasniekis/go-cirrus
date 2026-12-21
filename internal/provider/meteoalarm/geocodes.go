package meteoalarm

import (
	"bytes"
	"compress/gzip"
	"context"
	_ "embed"
	"encoding/json"
	"slices"
	"strings"
	"sync"

	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
)

// geocodes holds MeteoAlarm's EMMA_ID areas, simplified by scripts/geocodes
// from MeteoAlarm's published GeoJSON (see NOTICE).
//
//go:embed geocodes.json.gz
var geocodes []byte

type area struct {
	Code    string       `json:"c"`
	Country string       `json:"k"`
	Name    string       `json:"n"`
	Aliases [][2]string  `json:"a,omitempty"` // [type, code]: NUTS2, NUTS3, FIPS
	BBox    [4]int32     `json:"b"`
	Rings   [][][2]int32 `json:"r"`
}

//nolint:gochecknoglobals // parsed once on first use
var areas = sync.OnceValues(func() ([]area, string) {
	gz, err := gzip.NewReader(bytes.NewReader(geocodes))
	if err != nil {
		return nil, ""
	}
	var f struct {
		Source string `json:"source"`
		Areas  []area `json:"areas"`
	}
	if json.NewDecoder(gz).Decode(&f) != nil {
		return nil, ""
	}
	return f.Areas, f.Source
})

// GeocodesSource names the MeteoAlarm release the embedded areas come from.
func GeocodesSource() string {
	_, s := areas()
	return s
}

// Locate returns the warning areas that contain a point, smallest last as
// listed by MeteoAlarm (counties before municipalities). Each area comes as
// its EMMA_ID and then once per NUTS2, NUTS3 or FIPS code it is also known
// by, because warnings of many countries carry only those.
func Locate(lat, lon float64) []provider.Region {
	list, _ := areas()
	la, lo := int32(lat*1e4), int32(lon*1e4)
	var out []provider.Region
	for _, a := range list {
		if la < a.BBox[0] || la > a.BBox[2] || lo < a.BBox[1] || lo > a.BBox[3] {
			continue
		}
		for _, r := range a.Rings {
			ring := make([][2]float64, len(r))
			for i, p := range r {
				ring[i] = [2]float64{float64(p[0]) / 1e4, float64(p[1]) / 1e4}
			}
			if weather.InPolygon(lat, lon, ring) {
				out = append(out, provider.Region{Type: provider.PrimaryRegionType, Code: a.Code, Name: a.Name, Country: a.Country})
				for _, al := range a.Aliases {
					out = append(out, provider.Region{Type: al[0], Code: al[1], Name: a.Name, Country: a.Country})
				}
				break
			}
		}
	}
	return out
}

// Regions implements provider.RegionLister.
func (c *Client) Regions(_ context.Context, country string) ([]provider.Region, error) {
	list, _ := areas()
	var out []provider.Region
	for _, a := range list {
		if strings.EqualFold(a.Country, country) {
			out = append(out, provider.Region{Type: provider.PrimaryRegionType, Code: a.Code, Name: a.Name, Country: a.Country})
		}
	}
	slices.SortFunc(out, func(a, b provider.Region) int { return strings.Compare(a.Code, b.Code) })
	return out, nil
}

// Locate implements provider.RegionLocator.
func (c *Client) Locate(lat, lon float64) []provider.Region { return Locate(lat, lon) }
