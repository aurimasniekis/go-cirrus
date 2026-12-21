// Command geocodes turns MeteoAlarm's EMMA_ID geocodes GeoJSON into the
// compact, simplified file Cirrus embeds to tell which warning areas contain
// a location:
//
//	base=https://gitlab.com/meteoalarm-pm-group/documents/-/raw/master
//	curl -LO $base/MeteoAlarm_Geocodes_2026_11_13.json
//	curl -LO $base/MeteoAlarm_Geocodes-Aliases_2026_11_13.csv
//	go run ./scripts/geocodes -in MeteoAlarm_Geocodes_2026_11_13.json \
//	  -aliases MeteoAlarm_Geocodes-Aliases_2026_11_13.csv \
//	  -out internal/provider/meteoalarm/geocodes.json.gz
//
// The file names carry MeteoAlarm's release date; take the newest ones linked
// from the Redistribution Hub (meteoalarm.org). Polygons are simplified with
// Douglas–Peucker to the tolerance given (degrees; 0.003 is about 300 m).
//
// The aliases file (CODE, ALIAS_CODE, ALIAS_TYPE) says which NUTS2, NUTS3 and
// FIPS code each EMMA_ID area also carries: several countries (BE, BG, FR, HU,
// IE, ...) issue warnings by those codes, not by EMMA_ID. Other alias types
// are left out. The output is the same bytes for the same inputs.
//
// -source names the release the file records; it defaults to the base names of
// the -in and -aliases files, so the example above records
// "MeteoAlarm_Geocodes_2026_11_13.json + MeteoAlarm_Geocodes-Aliases_2026_11_13.csv".
package main

import (
	"compress/gzip"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// aliasTypes are the alias types embedded, besides the EMMA_ID itself.
var aliasTypes = map[string]bool{"NUTS2": true, "NUTS3": true, "FIPS": true}

type feature struct {
	Properties struct {
		Code    string `json:"code"`
		Country string `json:"country"`
		Name    string `json:"name"`
		Type    string `json:"type"`
	} `json:"properties"`
	Geometry struct {
		Type        string          `json:"type"`
		Coordinates json.RawMessage `json:"coordinates"`
	} `json:"geometry"`
}

// Area is one warning area as embedded: rings of [lat, lon] in 1e-4 degrees.
type Area struct {
	Code    string `json:"c"`
	Country string `json:"k"`
	Name    string `json:"n"`
	// Aliases are the [type, code] pairs (NUTS2, NUTS3, FIPS) the area is
	// also known by, sorted.
	Aliases [][2]string  `json:"a,omitempty"`
	BBox    [4]int32     `json:"b"`
	Rings   [][][2]int32 `json:"r"`
}

func main() {
	in := flag.String("in", "", "MeteoAlarm geocodes GeoJSON")
	out := flag.String("out", "geocodes.json.gz", "output file")
	tol := flag.Float64("tolerance", 0.003, "simplification tolerance in degrees")
	aliases := flag.String("aliases", "", "MeteoAlarm geocode aliases CSV (NUTS2, NUTS3 and FIPS codes of the areas)")
	source := flag.String("source", "", "name of the source release, recorded in the file (default: the base names of the -in and -aliases files)")
	flag.Parse()
	if err := run(*in, *aliases, *out, *tol, sourceName(*source, *in, *aliases)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(in, aliasesIn, out string, tol float64, source string) error {
	raw, err := os.ReadFile(in)
	if err != nil {
		return err
	}
	aliases := map[string][][2]string{}
	if aliasesIn != "" {
		if aliases, err = readAliases(aliasesIn); err != nil {
			return err
		}
	}
	var fc struct {
		Features []feature `json:"features"`
	}
	if err := json.Unmarshal(raw, &fc); err != nil {
		return err
	}
	var areas []Area
	points := 0
	for _, f := range fc.Features {
		if f.Properties.Type != "" && f.Properties.Type != "EMMA_ID" {
			continue
		}
		var polys [][][][2]float64
		switch f.Geometry.Type {
		case "Polygon":
			var p [][][2]float64
			if err := json.Unmarshal(f.Geometry.Coordinates, &p); err != nil {
				return fmt.Errorf("%s: %w", f.Properties.Code, err)
			}
			polys = [][][][2]float64{p}
		case "MultiPolygon":
			if err := json.Unmarshal(f.Geometry.Coordinates, &polys); err != nil {
				return fmt.Errorf("%s: %w", f.Properties.Code, err)
			}
		default:
			continue
		}
		a := Area{Code: f.Properties.Code, Country: f.Properties.Country, Name: f.Properties.Name, Aliases: aliases[f.Properties.Code],
			BBox: [4]int32{math.MaxInt32, math.MaxInt32, math.MinInt32, math.MinInt32}}
		for _, poly := range polys {
			// Outer rings only: holes in warning areas are rare and a point
			// in a hole of one area lies in another.
			if len(poly) == 0 {
				continue
			}
			ring := simplify(poly[0], tol)
			if len(ring) < 4 {
				continue
			}
			var r [][2]int32
			for _, p := range ring {
				lat, lon := int32(math.Round(p[1]*1e4)), int32(math.Round(p[0]*1e4))
				r = append(r, [2]int32{lat, lon})
				a.BBox[0], a.BBox[1] = min(a.BBox[0], lat), min(a.BBox[1], lon)
				a.BBox[2], a.BBox[3] = max(a.BBox[2], lat), max(a.BBox[3], lon)
			}
			points += len(r)
			a.Rings = append(a.Rings, r)
		}
		if len(a.Rings) > 0 {
			areas = append(areas, a)
		}
	}
	sort.Slice(areas, func(i, j int) bool { return areas[i].Code < areas[j].Code })
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	gz, _ := gzip.NewWriterLevel(f, gzip.BestCompression)
	if err := json.NewEncoder(gz).Encode(map[string]any{"source": source, "areas": areas}); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	fmt.Printf("%d areas, %d points\n", len(areas), points)
	return f.Close()
}

// sourceName is the release name to record: -source, or else the base names
// of the input files.
func sourceName(source, in, aliases string) string {
	if source != "" {
		return source
	}
	if aliases != "" {
		return filepath.Base(in) + " + " + filepath.Base(aliases)
	}
	return filepath.Base(in)
}

// readAliases reads the aliases CSV into the sorted NUTS2, NUTS3 and FIPS
// [type, code] pairs of each EMMA_ID.
func readAliases(path string) (map[string][][2]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = 3
	head, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if strings.TrimSpace(head[0]) != "CODE" || strings.TrimSpace(head[1]) != "ALIAS_CODE" || strings.TrimSpace(head[2]) != "ALIAS_TYPE" {
		return nil, fmt.Errorf("%s: want the header CODE,ALIAS_CODE,ALIAS_TYPE, got %v", path, head)
	}
	out := map[string][][2]string{}
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		code, alias, typ := strings.TrimSpace(rec[0]), strings.TrimSpace(rec[1]), strings.TrimSpace(rec[2])
		if code == "" || alias == "" || !aliasTypes[typ] {
			continue
		}
		out[code] = append(out[code], [2]string{typ, alias})
	}
	for _, list := range out {
		sort.Slice(list, func(i, j int) bool {
			if list[i][0] != list[j][0] {
				return list[i][0] < list[j][0]
			}
			return list[i][1] < list[j][1]
		})
	}
	return out, nil
}

// simplify is Douglas–Peucker on a ring of [lon, lat].
func simplify(pts [][2]float64, tol float64) [][2]float64 {
	if len(pts) < 3 {
		return pts
	}
	keep := make([]bool, len(pts))
	keep[0], keep[len(pts)-1] = true, true
	var rec func(a, b int)
	rec = func(a, b int) {
		maxD, idx := 0.0, -1
		for i := a + 1; i < b; i++ {
			if d := segDist(pts[i], pts[a], pts[b]); d > maxD {
				maxD, idx = d, i
			}
		}
		if idx >= 0 && maxD > tol {
			keep[idx] = true
			rec(a, idx)
			rec(idx, b)
		}
	}
	rec(0, len(pts)-1)
	var out [][2]float64
	for i, p := range pts {
		if keep[i] {
			out = append(out, p)
		}
	}
	return out
}

func segDist(p, a, b [2]float64) float64 {
	dx, dy := b[0]-a[0], b[1]-a[1]
	if dx == 0 && dy == 0 {
		return math.Hypot(p[0]-a[0], p[1]-a[1])
	}
	t := ((p[0]-a[0])*dx + (p[1]-a[1])*dy) / (dx*dx + dy*dy)
	t = math.Max(0, math.Min(1, t))
	return math.Hypot(p[0]-(a[0]+t*dx), p[1]-(a[1]+t*dy))
}
