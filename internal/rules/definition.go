// Package rules evaluates conditions on the weather of locations and
// tracks, per rule and location, whether they hold: triggered when they do
// (for long enough), resolved when they stop (past a hysteresis margin),
// unknown when the data to decide is missing. Missing data never counts as
// a condition being false.
package rules

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/aurimasniekis/go-x/apperr"

	"github.com/aurimasniekis/go-cirrus/internal/weather"
)

// Condition sources.
const (
	SourceCurrent  = "current"  // current conditions (measured or modeled)
	SourceForecast = "forecast" // the hourly forecast over a window
	SourceDaily    = "daily"    // a day of the daily forecast
	SourceAlerts   = "alerts"   // official warnings in force
)

// Operators.
const (
	OpGT      = "gt"
	OpGTE     = "gte"
	OpLT      = "lt"
	OpLTE     = "lte"
	OpEQ      = "eq"
	OpNEQ     = "neq"
	OpBetween = "between"
	OpOutside = "outside"
)

// Aggregations over a forecast window.
const (
	AggMax  = "max"
	AggMin  = "min"
	AggSum  = "sum"
	AggMean = "mean"
	// AggAny holds when any hour of the window meets the operator.
	AggAny = "any"
)

// Condition is one test.
type Condition struct {
	Source string         `json:"source" enum:"current,forecast,daily,alerts"`
	Metric weather.Metric `json:"metric,omitempty" doc:"Metric tested (current, forecast, daily)"`
	// Operator and values; Value2 bounds between and outside.
	Operator string   `json:"operator,omitempty" enum:"gt,gte,lt,lte,eq,neq,between,outside"`
	Value    float64  `json:"value,omitempty"`
	Value2   *float64 `json:"value2,omitempty"`
	// Unit of Value, Value2 and Hysteresis; empty: the canonical unit
	// (°C, m/s, mm, cm, hPa, m, %).
	Unit weather.Unit `json:"unit,omitempty" doc:"Unit of the values, such as fahrenheit or kmh; empty: canonical (°C, m/s, mm, cm, hPa)"`
	// Aggregation and window of forecast conditions.
	Aggregation string `json:"aggregation,omitempty" enum:"max,min,sum,mean,any"`
	WindowHours int    `json:"window_hours,omitempty" minimum:"0" maximum:"240" doc:"Forecast: the next N hours"`
	// DayOffset picks the day of daily conditions: 0 today, 1 tomorrow.
	DayOffset int `json:"day_offset,omitempty" minimum:"0" maximum:"9"`
	// Hysteresis is how far past the threshold the value must go back
	// before an active rule resolves, so it does not flap.
	Hysteresis float64 `json:"hysteresis,omitempty" minimum:"0" doc:"Margin the value must cross back before the rule resolves"`
	// Conditions (weather condition codes): current or forecast condition
	// is one of these.
	Conditions []weather.Condition `json:"conditions,omitempty" doc:"Holds when the weather condition is one of these (instead of a metric)"`
	// Alerts: minimum severity and optional awareness types.
	MinSeverity string   `json:"min_severity,omitempty" enum:"minor,moderate,severe,extreme"`
	AlertTypes  []string `json:"alert_types,omitempty" doc:"Warning types, such as wind or snow-ice; empty: any"`
}

// Definition is what a rule tests.
type Definition struct {
	// Match all conditions or any.
	Match      string      `json:"match" enum:"all,any"`
	Conditions []Condition `json:"conditions" minItems:"1" maxItems:"10"`
	// ForMinutes is how long the conditions must hold before triggering.
	ForMinutes int `json:"for_minutes,omitempty" minimum:"0" maximum:"10080" doc:"Conditions must hold this long before the rule triggers"`
	// CooldownMinutes is the least time between two triggers.
	CooldownMinutes int `json:"cooldown_minutes,omitempty" minimum:"0" maximum:"10080" doc:"Least time between two triggers of one location"`
	// MaxAgeMinutes rejects current data older than this (unknown instead).
	MaxAgeMinutes int `json:"max_age_minutes,omitempty" minimum:"0" maximum:"1440" doc:"Current data older than this makes the result unknown; 0: data must not be expired"`
}

//nolint:gochecknoglobals // read-only table
var severityRank = map[string]int{"minor": 1, "moderate": 2, "severe": 3, "extreme": 4}

// Validate checks a definition and fills defaults.
func (d *Definition) Validate() error {
	var v apperr.Validation
	if d.Match == "" {
		d.Match = "all"
	}
	v.Check(d.Match == "all" || d.Match == "any", "match", "all or any")
	v.Check(len(d.Conditions) >= 1 && len(d.Conditions) <= 10, "conditions", "1 to 10 conditions")
	for i := range d.Conditions {
		c := &d.Conditions[i]
		f := fmt.Sprintf("conditions[%d]", i)
		switch c.Source {
		case SourceCurrent, SourceForecast, SourceDaily:
			if len(c.Conditions) > 0 {
				for _, w := range c.Conditions {
					v.Check(w.Valid() && w != "", f+".conditions", "%q is not a weather condition", w)
				}
				v.Check(c.Source != SourceDaily, f+".conditions", "daily conditions test metrics")
				break
			}
			scope := weather.ScopePoint
			if c.Source == SourceDaily {
				scope = weather.ScopeDaily
			}
			v.Check(weather.Known(c.Metric, scope) || weather.Known(c.Metric, weather.ScopeAir) && c.Source == SourceCurrent,
				f+".metric", "%q is not a %s metric", c.Metric, scope)
			v.Check(slices.Contains([]string{OpGT, OpGTE, OpLT, OpLTE, OpEQ, OpNEQ, OpBetween, OpOutside}, c.Operator), f+".operator",
				"one of gt, gte, lt, lte, eq, neq, between, outside")
			v.Check((c.Operator != OpBetween && c.Operator != OpOutside) || c.Value2 != nil && *c.Value2 >= c.Value, f+".value2",
				"between and outside need value2 at least value")
			if info, ok := weather.Info(c.Metric); ok && c.Unit != "" {
				v.Check(slices.Contains(weather.Allowed[info.Quantity], c.Unit) || c.Unit == weather.Canonical[info.Quantity], f+".unit",
					"%s is not a unit of %s", c.Unit, info.Quantity)
			}
			if c.Source == SourceForecast {
				if c.Aggregation == "" {
					c.Aggregation = AggMax
				}
				if c.WindowHours == 0 {
					c.WindowHours = 24
				}
				v.Check(slices.Contains([]string{AggMax, AggMin, AggSum, AggMean, AggAny}, c.Aggregation), f+".aggregation", "max, min, sum, mean or any")
				if info, ok := weather.Info(c.Metric); ok && c.Aggregation == AggSum {
					v.Check(info.Kind == weather.Accumulation, f+".aggregation", "sum only adds up accumulations such as precipitation")
				}
			}
			v.Check(c.Hysteresis >= 0, f+".hysteresis", "must not be negative")
		case SourceAlerts:
			if c.MinSeverity == "" {
				c.MinSeverity = "minor"
			}
			_, ok := severityRank[c.MinSeverity]
			v.Check(ok, f+".min_severity", "minor, moderate, severe or extreme")
		default:
			v.Check(false, f+".source", "current, forecast, daily or alerts")
		}
	}
	return v.Err()
}

// canonical converts a value in the condition's unit to the canonical unit.
func (c Condition) canonical(x float64) float64 {
	info, ok := weather.Info(c.Metric)
	if !ok || c.Unit == "" {
		return x
	}
	return weather.ToCanonical(info.Quantity, c.Unit, x)
}

// thresholds returns the canonical thresholds and hysteresis.
func (c Condition) thresholds() (lo, hi, h float64) {
	lo = c.canonical(c.Value)
	hi = lo
	if c.Value2 != nil {
		hi = c.canonical(*c.Value2)
	}
	h = math.Abs(c.canonical(c.Value+c.Hysteresis) - lo)
	return lo, hi, h
}

// test applies the operator. resolving widens the condition by the
// hysteresis, so an active rule keeps holding until the value is clearly
// back.
func (c Condition) test(x float64, resolving bool) bool {
	lo, hi, h := c.thresholds()
	if !resolving {
		h = 0
	}
	switch c.Operator {
	case OpGT:
		return x > lo-h
	case OpGTE:
		return x >= lo-h
	case OpLT:
		return x < lo+h
	case OpLTE:
		return x <= lo+h
	case OpEQ:
		return math.Abs(x-lo) <= 1e-9+h
	case OpNEQ:
		return math.Abs(x-lo) > 1e-9-h
	case OpBetween:
		return x >= lo-h && x <= hi+h
	case OpOutside:
		return x < lo+h || x > hi-h
	}
	return false
}

// Describe renders a condition for people, in its own unit.
func (c Condition) Describe() string {
	switch c.Source {
	case SourceAlerts:
		s := "an official warning of " + c.MinSeverity + " severity or worse"
		if len(c.AlertTypes) > 0 {
			s += " (" + strings.Join(c.AlertTypes, ", ") + ")"
		}
		return s
	}
	what := string(c.Metric)
	if len(c.Conditions) > 0 {
		names := make([]string, len(c.Conditions))
		for i, w := range c.Conditions {
			names[i] = w.Label()
		}
		what = "condition is " + strings.Join(names, " or ")
	}
	switch c.Source {
	case SourceForecast:
		what = fmt.Sprintf("%s of %s in the next %dh", c.Aggregation, what, c.WindowHours)
		if len(c.Conditions) > 0 {
			what = fmt.Sprintf("forecast %s in the next %dh", what, c.WindowHours)
		}
	case SourceDaily:
		what = fmt.Sprintf("%s on day +%d", what, c.DayOffset)
	default:
		what = "current " + what
	}
	if len(c.Conditions) > 0 {
		return what
	}
	unit := ""
	if info, ok := weather.Info(c.Metric); ok {
		u := c.Unit
		if u == "" {
			u = weather.Canonical[info.Quantity]
		}
		unit = " " + weather.Symbol(u)
	}
	ops := map[string]string{OpGT: ">", OpGTE: "≥", OpLT: "<", OpLTE: "≤", OpEQ: "=", OpNEQ: "≠"}
	if op, ok := ops[c.Operator]; ok {
		return fmt.Sprintf("%s %s %g%s", what, op, c.Value, unit)
	}
	v2 := 0.0
	if c.Value2 != nil {
		v2 = *c.Value2
	}
	return fmt.Sprintf("%s %s %g–%g%s", what, c.Operator, c.Value, v2, unit)
}
