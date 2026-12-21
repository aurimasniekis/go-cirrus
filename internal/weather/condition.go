package weather

// Condition is Cirrus's normalized weather condition. Providers' own codes
// are mapped to it and kept alongside (Observation.ConditionCode); a code
// Cirrus does not know maps to unknown rather than a guess.
type Condition string

// Conditions, roughly from fair to severe.
const (
	ConditionClear        Condition = "clear"
	ConditionMostlyClear  Condition = "mostly_clear"
	ConditionPartlyCloudy Condition = "partly_cloudy"
	ConditionCloudy       Condition = "cloudy"
	ConditionOvercast     Condition = "overcast"
	ConditionFog          Condition = "fog"
	ConditionDrizzle      Condition = "drizzle"
	ConditionRain         Condition = "rain"
	ConditionHeavyRain    Condition = "heavy_rain"
	ConditionFreezingRain Condition = "freezing_rain"
	ConditionSleet        Condition = "sleet"
	ConditionSnow         Condition = "snow"
	ConditionHeavySnow    Condition = "heavy_snow"
	ConditionThunderstorm Condition = "thunderstorm"
	ConditionHail         Condition = "hail"
	ConditionUnknown      Condition = "unknown"
)

// Conditions lists every condition, from fair to severe.
//
//nolint:gochecknoglobals // read-only list
var Conditions = []Condition{
	ConditionClear, ConditionMostlyClear, ConditionPartlyCloudy, ConditionCloudy, ConditionOvercast, ConditionFog,
	ConditionDrizzle, ConditionRain, ConditionHeavyRain, ConditionFreezingRain, ConditionSleet, ConditionSnow,
	ConditionHeavySnow, ConditionThunderstorm, ConditionHail, ConditionUnknown,
}

// Label is a condition for people.
func (c Condition) Label() string {
	switch c {
	case ConditionClear:
		return "Clear"
	case ConditionMostlyClear:
		return "Mostly clear"
	case ConditionPartlyCloudy:
		return "Partly cloudy"
	case ConditionCloudy:
		return "Cloudy"
	case ConditionOvercast:
		return "Overcast"
	case ConditionFog:
		return "Fog"
	case ConditionDrizzle:
		return "Drizzle"
	case ConditionRain:
		return "Rain"
	case ConditionHeavyRain:
		return "Heavy rain"
	case ConditionFreezingRain:
		return "Freezing rain"
	case ConditionSleet:
		return "Sleet"
	case ConditionSnow:
		return "Snow"
	case ConditionHeavySnow:
		return "Heavy snow"
	case ConditionThunderstorm:
		return "Thunderstorm"
	case ConditionHail:
		return "Hail"
	}
	return "Unknown"
}

// Severity orders conditions so the worst of a period can be chosen (the
// representative condition of a day derived from hours).
func (c Condition) Severity() int {
	for i, x := range Conditions {
		if x == c {
			if c == ConditionUnknown {
				return -1
			}
			return i
		}
	}
	return -1
}

// Wet reports whether a condition involves precipitation.
func (c Condition) Wet() bool {
	switch c {
	case ConditionDrizzle, ConditionRain, ConditionHeavyRain, ConditionFreezingRain, ConditionSleet, ConditionSnow,
		ConditionHeavySnow, ConditionThunderstorm, ConditionHail:
		return true
	}
	return false
}

// Valid reports whether c is a known condition.
func (c Condition) Valid() bool { return c.Severity() >= 0 || c == ConditionUnknown }

// WMO maps a WMO 4677 "present weather" code as Open-Meteo uses it.
func WMO(code int) Condition {
	switch code {
	case 0:
		return ConditionClear
	case 1:
		return ConditionMostlyClear
	case 2:
		return ConditionPartlyCloudy
	case 3:
		return ConditionOvercast
	case 45, 48:
		return ConditionFog
	case 51, 53, 55:
		return ConditionDrizzle
	case 56, 57, 66, 67:
		return ConditionFreezingRain
	case 61, 63, 80, 81:
		return ConditionRain
	case 65, 82:
		return ConditionHeavyRain
	case 71, 73, 77, 85:
		return ConditionSnow
	case 75, 86:
		return ConditionHeavySnow
	case 95, 97: // 97 (heavy thunderstorm) is WMO 4677's, which Open-Meteo does not document but some models send
		return ConditionThunderstorm
	case 96, 99:
		return ConditionHail
	}
	return ConditionUnknown
}

// WMOText describes a WMO code as Open-Meteo documents it.
func WMOText(code int) string {
	switch code {
	case 0:
		return "Clear sky"
	case 1:
		return "Mainly clear"
	case 2:
		return "Partly cloudy"
	case 3:
		return "Overcast"
	case 45:
		return "Fog"
	case 48:
		return "Depositing rime fog"
	case 51:
		return "Light drizzle"
	case 53:
		return "Moderate drizzle"
	case 55:
		return "Dense drizzle"
	case 56:
		return "Light freezing drizzle"
	case 57:
		return "Dense freezing drizzle"
	case 61:
		return "Slight rain"
	case 63:
		return "Moderate rain"
	case 65:
		return "Heavy rain"
	case 66:
		return "Light freezing rain"
	case 67:
		return "Heavy freezing rain"
	case 71:
		return "Slight snow fall"
	case 73:
		return "Moderate snow fall"
	case 75:
		return "Heavy snow fall"
	case 77:
		return "Snow grains"
	case 80:
		return "Slight rain showers"
	case 81:
		return "Moderate rain showers"
	case 82:
		return "Violent rain showers"
	case 85:
		return "Slight snow showers"
	case 86:
		return "Heavy snow showers"
	case 95:
		return "Thunderstorm"
	case 96:
		return "Thunderstorm with slight hail"
	case 97:
		return "Heavy thunderstorm"
	case 99:
		return "Thunderstorm with heavy hail"
	}
	return ""
}
