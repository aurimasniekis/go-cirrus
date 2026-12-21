package httpapi

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/aurimasniekis/go-x/apperr"

	"github.com/aurimasniekis/go-cirrus/internal/identity"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
	"github.com/aurimasniekis/go-cirrus/internal/wxview"
)

// ExportPath is the path of the history export, below Prefix.
const ExportPath = Prefix + "/locations/{id}/export"

// Export serves a location's history as CSV or JSON:
// ?from=2026-05-01&to=2026-05-31 (default: the last seven days)&resolution=daily|hourly&format=csv|json
// &units=metric&metrics=a,b&provider=slug. Missing values are empty cells
// (CSV) or absent keys (JSON), never zero. The CSV ends with the
// attribution of every source as comment lines.
func Export(w Weather) http.Handler {
	return Can(identity.WeatherRead).Guard(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		q := r.URL.Query()
		l, err := w.Catalog.Location(ctx, r.PathValue("id"))
		if err != nil {
			_ = apperr.WriteProblem(rw, r, err)
			return
		}
		res := q.Get("resolution")
		if res == "" {
			res = "daily"
		}
		format := q.Get("format")
		if format == "" {
			format = "csv"
		}
		if format != "csv" && format != "json" {
			_ = apperr.WriteProblem(rw, r, apperr.New(apperr.CodeInvalid, "format is csv or json"))
			return
		}
		var names []string
		if m := q.Get("metrics"); m != "" {
			names = strings.Split(m, ",")
		}
		ms, err := parseMetrics(names, weather.ScopePoint, weather.ScopeDaily)
		if err != nil {
			_ = apperr.WriteProblem(rw, r, err)
			return
		}
		units := w.View.Units(ctx)
		if p, ok := weather.Preset(q.Get("units")); ok {
			units = p
		}
		// Default: the last seven local days, today included.
		to := q.Get("to")
		if to == "" {
			to = weather.LocalDate(time.Now(), l.Zone())
		}
		from := q.Get("from")
		if from == "" {
			start, _, _ := weather.DayBounds(to, l.Zone())
			from = weather.LocalDate(start.AddDate(0, 0, -6), l.Zone())
		}
		if dates, err := weather.Dates(from, to, l.Zone()); err != nil || res == "hourly" && len(dates) > 366 || len(dates) > 36600 {
			_ = apperr.WriteProblem(rw, r, apperr.New(apperr.CodeInvalid, "from and to are local dates; hourly exports cover at most a year"))
			return
		}
		h, err := w.View.History(ctx, l, wxview.HistoryOptions{From: from, To: to, Resolution: res, Provider: q.Get("provider"),
			Metrics: ms, Units: units})
		if err != nil {
			_ = apperr.WriteProblem(rw, r, err)
			return
		}
		name := fmt.Sprintf("%s-%s-%s-%s.%s", l.Slug, res, h.From, h.To, format)
		rw.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
		if format == "json" {
			rw.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(rw).Encode(h)
			return
		}
		rw.Header().Set("Content-Type", "text/csv; charset=utf-8")
		cols := ms
		if len(cols) == 0 {
			seen := map[weather.Metric]bool{}
			for _, row := range h.Rows {
				for m := range row.Values {
					seen[m] = true
				}
			}
			for m := range seen {
				cols = append(cols, m)
			}
			slices.Sort(cols)
		}
		cw := csv.NewWriter(rw)
		head := []string{"time", "provider", "classification", "station", "condition"}
		if res == "daily" {
			head[0] = "date"
			head = append(head, "coverage")
		}
		for _, m := range cols {
			u := h.Units[m]
			if u == "" {
				u = weather.Symbol(units.For(weather.MustInfo(m).Quantity))
			}
			head = append(head, fmt.Sprintf("%s (%s)", m, u))
		}
		_ = cw.Write(head)
		for _, row := range h.Rows {
			rec := []string{row.Date, row.Provider, string(row.Classification), row.Station, string(row.Condition)}
			if row.Time != nil {
				rec[0] = row.Time.In(l.Zone()).Format(time.RFC3339)
			}
			if res == "daily" {
				cov := ""
				if row.Coverage != nil {
					cov = strconv.FormatFloat(*row.Coverage, 'f', 3, 64)
				}
				rec = append(rec, cov)
			}
			for _, m := range cols {
				if v, ok := row.Values[m]; ok {
					rec = append(rec, strconv.FormatFloat(v, 'f', -1, 64))
				} else {
					rec = append(rec, "")
				}
			}
			_ = cw.Write(rec)
		}
		cw.Flush()
		for _, s := range h.Sources {
			if s.Used && s.Attribution != "" {
				_, _ = fmt.Fprintf(rw, "# %s\n", strings.ReplaceAll(s.Attribution, "\n", " "))
			}
		}
	}))
}
