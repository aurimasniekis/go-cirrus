package weather

import (
	"fmt"
	"math"
)

// Unit is a presentation unit, such as "fahrenheit" or "kmh".
type Unit string

// Units Cirrus converts to and from. The first unit of each quantity is its
// canonical, stored unit.
const (
	Celsius    Unit = "celsius"
	Fahrenheit Unit = "fahrenheit"

	MetersPerSecond Unit = "ms"
	KmPerHour       Unit = "kmh"
	MilesPerHour    Unit = "mph"
	Knots           Unit = "kn"

	Millimeters Unit = "mm"
	Inches      Unit = "in"
	Centimeters Unit = "cm"

	Hectopascal  Unit = "hpa"
	InchesHg     Unit = "inhg"
	MillimeterHg Unit = "mmhg"

	Meters     Unit = "m"
	Kilometers Unit = "km"
	Miles      Unit = "mi"

	Percent                 Unit = "percent"
	Degrees                 Unit = "degrees"
	IndexUnit               Unit = "index"
	MicrogramsPerCubicMeter Unit = "ugm3"
	GrainsPerCubicMeter     Unit = "grains_m3"
	Seconds                 Unit = "s"
	Hours                   Unit = "h"
	WattsPerSquareMeter     Unit = "wm2"
	BooleanUnit             Unit = "boolean"
	RatioUnit               Unit = "ratio"
)

// Canonical is the stored unit of each quantity.
//
//nolint:gochecknoglobals // read-only table
var Canonical = map[Quantity]Unit{
	QTemperature: Celsius, QSpeed: MetersPerSecond, QDirection: Degrees, QPrecipitation: Millimeters, QSnow: Centimeters,
	QPressure: Hectopascal, QDistance: Meters, QPercent: Percent, QIndex: IndexUnit, QConcentration: MicrogramsPerCubicMeter,
	QPollen: GrainsPerCubicMeter, QDuration: Seconds, QIrradiance: WattsPerSquareMeter, QBoolean: BooleanUnit,
	QLevel: Centimeters, QRatio: RatioUnit,
}

// Allowed lists the presentation units of each quantity.
//
//nolint:gochecknoglobals // read-only table
var Allowed = map[Quantity][]Unit{
	QTemperature:   {Celsius, Fahrenheit},
	QSpeed:         {MetersPerSecond, KmPerHour, MilesPerHour, Knots},
	QPrecipitation: {Millimeters, Inches},
	QSnow:          {Centimeters, Inches},
	QPressure:      {Hectopascal, InchesHg, MillimeterHg},
	QDistance:      {Meters, Kilometers, Miles},
	QDuration:      {Seconds, Hours},
	QLevel:         {Centimeters, Inches},
}

// Symbol is a short label for a unit.
func Symbol(u Unit) string {
	switch u {
	case Celsius:
		return "°C"
	case Fahrenheit:
		return "°F"
	case MetersPerSecond:
		return "m/s"
	case KmPerHour:
		return "km/h"
	case MilesPerHour:
		return "mph"
	case Knots:
		return "kn"
	case Millimeters:
		return "mm"
	case Inches:
		return "in"
	case Centimeters:
		return "cm"
	case Hectopascal:
		return "hPa"
	case InchesHg:
		return "inHg"
	case MillimeterHg:
		return "mmHg"
	case Meters:
		return "m"
	case Kilometers:
		return "km"
	case Miles:
		return "mi"
	case Percent:
		return "%"
	case Degrees:
		return "°"
	case MicrogramsPerCubicMeter:
		return "µg/m³"
	case GrainsPerCubicMeter:
		return "grains/m³"
	case Seconds:
		return "s"
	case Hours:
		return "h"
	case WattsPerSquareMeter:
		return "W/m²"
	}
	return ""
}

// UnitPrefs are the presentation units a reader wants, by quantity. A
// missing quantity uses its canonical unit.
type UnitPrefs struct {
	Temperature   Unit `json:"temperature" enum:"celsius,fahrenheit"`
	WindSpeed     Unit `json:"wind_speed" enum:"ms,kmh,mph,kn"`
	Precipitation Unit `json:"precipitation" enum:"mm,in"`
	Snow          Unit `json:"snow" enum:"cm,in"`
	Pressure      Unit `json:"pressure" enum:"hpa,inhg,mmhg"`
	Distance      Unit `json:"distance" enum:"m,km,mi"`
}

// Metric presets.
//
//nolint:gochecknoglobals // read-only presets
var (
	MetricUnits   = UnitPrefs{Celsius, MetersPerSecond, Millimeters, Centimeters, Hectopascal, Kilometers}
	ImperialUnits = UnitPrefs{Fahrenheit, MilesPerHour, Inches, Inches, InchesHg, Miles}
	// CanonicalUnits are the stored units: what rules and comparisons use.
	CanonicalUnits = UnitPrefs{Celsius, MetersPerSecond, Millimeters, Centimeters, Hectopascal, Meters}
)

// Preset returns named unit preferences: metric, imperial or canonical.
func Preset(name string) (UnitPrefs, bool) {
	switch name {
	case "metric":
		return MetricUnits, true
	case "imperial":
		return ImperialUnits, true
	case "canonical", "si":
		return CanonicalUnits, true
	}
	return UnitPrefs{}, false
}

// For returns the unit preferred for a quantity.
func (p UnitPrefs) For(q Quantity) Unit {
	var u Unit
	switch q {
	case QTemperature:
		u = p.Temperature
	case QSpeed:
		u = p.WindSpeed
	case QPrecipitation:
		u = p.Precipitation
	case QSnow, QLevel: // a water level is shown in the unit of snow depth: cm or inches
		u = p.Snow
	case QPressure:
		u = p.Pressure
	case QDistance:
		u = p.Distance
	}
	if u == "" {
		return Canonical[q]
	}
	return u
}

// Validate checks every unit is one its quantity allows.
func (p UnitPrefs) Validate() error {
	for q, u := range map[Quantity]Unit{QTemperature: p.Temperature, QSpeed: p.WindSpeed, QPrecipitation: p.Precipitation, QSnow: p.Snow,
		QPressure: p.Pressure, QDistance: p.Distance} {
		if u != "" && !allowed(q, u) {
			return fmt.Errorf("%s: unit %q is not one of %v", q, u, Allowed[q])
		}
	}
	return nil
}

func allowed(q Quantity, u Unit) bool {
	if u == Canonical[q] {
		return true
	}
	for _, a := range Allowed[q] {
		if a == u {
			return true
		}
	}
	return false
}

// Units maps each metric of a set to its presentation unit symbol.
func (p UnitPrefs) Units(ms []Metric) map[Metric]Unit {
	out := make(map[Metric]Unit, len(ms))
	for _, m := range ms {
		if i, ok := Info(m); ok {
			out[m] = p.For(i.Quantity)
		}
	}
	return out
}

// FromCanonical converts a canonical value to unit u of quantity q.
func FromCanonical(q Quantity, u Unit, v float64) float64 {
	switch {
	case u == "" || u == Canonical[q]:
		return v
	case u == Fahrenheit:
		return v*9/5 + 32
	case u == KmPerHour:
		return v * 3.6
	case u == MilesPerHour:
		return v * 3600 / 1609.344
	case u == Knots:
		return v * 3600 / 1852
	case u == Inches && q == QPrecipitation:
		return v / 25.4
	case u == Inches && (q == QSnow || q == QLevel):
		return v / 2.54
	case u == InchesHg:
		return v / 33.8639
	case u == MillimeterHg:
		return v / 1.333224
	case u == Kilometers:
		return v / 1000
	case u == Miles:
		return v / 1609.344
	case u == Hours:
		return v / 3600
	}
	return v
}

// ToCanonical converts a value in unit u of quantity q to the canonical unit.
func ToCanonical(q Quantity, u Unit, v float64) float64 {
	switch {
	case u == "" || u == Canonical[q]:
		return v
	case u == Fahrenheit:
		return (v - 32) * 5 / 9
	case u == KmPerHour:
		return v / 3.6
	case u == MilesPerHour:
		return v * 1609.344 / 3600
	case u == Knots:
		return v * 1852 / 3600
	case u == Inches && q == QPrecipitation:
		return v * 25.4
	case u == Inches && (q == QSnow || q == QLevel):
		return v * 2.54
	case u == InchesHg:
		return v * 33.8639
	case u == MillimeterHg:
		return v * 1.333224
	case u == Kilometers:
		return v * 1000
	case u == Miles:
		return v * 1609.344
	case u == Hours:
		return v * 3600
	}
	return v
}

// ConvertDelta converts a difference (not an absolute value) from the
// canonical unit, as used for thresholds of change and errors: a 1 °C change
// is a 1.8 °F change, not 33.8 °F.
func ConvertDelta(q Quantity, u Unit, d float64) float64 {
	if u == Fahrenheit {
		return d * 9 / 5
	}
	return FromCanonical(q, u, d)
}

// Convert returns the values in the preferred units, rounded for display.
func (p UnitPrefs) Convert(v Values) Values {
	out := make(Values, len(v))
	for m, x := range v {
		i, ok := Info(m)
		if !ok {
			continue
		}
		out[m] = Round(FromCanonical(i.Quantity, p.For(i.Quantity), x), Decimals(i.Quantity, p.For(i.Quantity)))
	}
	return out
}

// Value converts one canonical value of a metric.
func (p UnitPrefs) Value(m Metric, x float64) float64 {
	i, ok := Info(m)
	if !ok {
		return x
	}
	u := p.For(i.Quantity)
	return Round(FromCanonical(i.Quantity, u, x), Decimals(i.Quantity, u))
}

// Decimals is the precision values of a quantity are shown with.
func Decimals(q Quantity, u Unit) int {
	switch q {
	case QPercent, QDirection, QBoolean, QDuration:
		if u == Hours {
			return 1
		}
		return 0
	case QPressure:
		if u == InchesHg {
			return 2
		}
		return 1
	case QPrecipitation:
		if u == Inches {
			return 2
		}
		return 1
	case QDistance:
		if u == Meters {
			return 0
		}
		return 1
	case QIndex:
		return 1
	case QRatio:
		return 2
	}
	return 1
}

// Round rounds x to n decimals.
func Round(x float64, n int) float64 {
	p := math.Pow(10, float64(n))
	return math.Round(x*p) / p
}
