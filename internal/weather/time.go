package weather

import (
	"fmt"
	"math"
	"time"
)

// DateLayout is the layout of local dates.
const DateLayout = "2006-01-02"

// LoadZone loads an IANA zone, refusing names Go would read as files.
func LoadZone(name string) (*time.Location, error) {
	if name == "" || name == "Local" {
		return nil, fmt.Errorf("%q is not an IANA time zone", name)
	}
	return time.LoadLocation(name)
}

// ZoneOr loads a zone, falling back to UTC.
func ZoneOr(name string) *time.Location {
	if loc, err := LoadZone(name); err == nil {
		return loc
	}
	return time.UTC
}

// DayBounds returns the start and end of a local calendar day in UTC. The
// day is not assumed to be 24 hours: DST days have 23 or 25.
func DayBounds(date string, loc *time.Location) (time.Time, time.Time, error) {
	d, err := time.ParseInLocation(DateLayout, date, loc)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	start := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc)
	end := time.Date(d.Year(), d.Month(), d.Day()+1, 0, 0, 0, 0, loc)
	return start.UTC(), end.UTC(), nil
}

// LocalDate is the local date of t.
func LocalDate(t time.Time, loc *time.Location) string { return t.In(loc).Format(DateLayout) }

// Dates lists the local dates from from to to, inclusive.
func Dates(from, to string, loc *time.Location) ([]string, error) {
	a, err := time.ParseInLocation(DateLayout, from, loc)
	if err != nil {
		return nil, err
	}
	b, err := time.ParseInLocation(DateLayout, to, loc)
	if err != nil {
		return nil, err
	}
	var out []string
	for d := a; !d.After(b); d = time.Date(d.Year(), d.Month(), d.Day()+1, 0, 0, 0, 0, loc) {
		out = append(out, d.Format(DateLayout))
		if len(out) > 40000 {
			return nil, fmt.Errorf("date range too long")
		}
	}
	return out, nil
}

// --- geography ---

// Distance is the great-circle distance between two points in meters.
func Distance(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371008.8
	rad := math.Pi / 180
	dlat, dlon := (lat2-lat1)*rad, (lon2-lon1)*rad
	a := math.Sin(dlat/2)*math.Sin(dlat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dlon/2)*math.Sin(dlon/2)
	return 2 * r * math.Asin(math.Min(1, math.Sqrt(a)))
}

// InPolygon reports whether a point lies inside a ring of [lat, lon] pairs
// (ray casting; adequate for warning areas, which do not cross the
// antimeridian in Europe).
func InPolygon(lat, lon float64, ring [][2]float64) bool {
	in := false
	for i, j := 0, len(ring)-1; i < len(ring); j, i = i, i+1 {
		yi, xi := ring[i][0], ring[i][1]
		yj, xj := ring[j][0], ring[j][1]
		if (yi > lat) != (yj > lat) && lon < (xj-xi)*(lat-yi)/(yj-yi)+xi {
			in = !in
		}
	}
	return in
}

// ValidCoordinates checks a latitude and longitude.
func ValidCoordinates(lat, lon float64) bool {
	return !math.IsNaN(lat) && !math.IsNaN(lon) && lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180
}

// --- sun ---

// SunTimes are the sunrise and sunset of one local day. Both are nil during
// polar day or night; Polar says which.
type SunTimes struct {
	Date     string     `json:"date"`
	Sunrise  *time.Time `json:"sunrise,omitempty"`
	Sunset   *time.Time `json:"sunset,omitempty"`
	Daylight float64    `json:"daylight_seconds"`
	Polar    string     `json:"polar,omitempty" enum:"day,night"`
	// SolarNoon is when the sun is highest.
	SolarNoon time.Time `json:"solar_noon"`
}

// Sun computes sunrise and sunset for a local date with the NOAA solar
// position equations (accurate to about a minute below polar latitudes).
func Sun(date string, lat, lon float64, loc *time.Location) (SunTimes, error) {
	start, _, err := DayBounds(date, loc)
	if err != nil {
		return SunTimes{}, err
	}
	// Julian day at local noon.
	noon := start.Add(12 * time.Hour)
	jd := float64(noon.Unix())/86400 + 2440587.5
	n := math.Round(jd - 2451545.0 + 0.0008)
	jstar := n - lon/360
	m := math.Mod(357.5291+0.98560028*jstar, 360)
	mr := m * math.Pi / 180
	c := 1.9148*math.Sin(mr) + 0.0200*math.Sin(2*mr) + 0.0003*math.Sin(3*mr)
	lambda := math.Mod(m+c+180+102.9372, 360) * math.Pi / 180
	jtransit := 2451545.0 + jstar + 0.0053*math.Sin(mr) - 0.0069*math.Sin(2*lambda)
	decl := math.Asin(math.Sin(lambda) * math.Sin(23.4397*math.Pi/180))
	latr := lat * math.Pi / 180
	cosw := (math.Sin(-0.833*math.Pi/180) - math.Sin(latr)*math.Sin(decl)) / (math.Cos(latr) * math.Cos(decl))
	toTime := func(j float64) time.Time {
		return time.Unix(int64(math.Round((j-2440587.5)*86400)), 0).UTC()
	}
	st := SunTimes{Date: date, SolarNoon: toTime(jtransit)}
	switch {
	case cosw < -1:
		st.Polar, st.Daylight = "day", 86400
		return st, nil
	case cosw > 1:
		st.Polar = "night"
		return st, nil
	}
	w := math.Acos(cosw) * 180 / math.Pi
	rise, set := toTime(jtransit-w/360), toTime(jtransit+w/360)
	st.Sunrise, st.Sunset, st.Daylight = &rise, &set, set.Sub(rise).Seconds()
	return st, nil
}

// IsDaylight reports whether the sun is up at t.
func IsDaylight(t time.Time, lat, lon float64, loc *time.Location) bool {
	st, err := Sun(LocalDate(t, loc), lat, lon, loc)
	if err != nil {
		return false
	}
	if st.Polar != "" {
		return st.Polar == "day"
	}
	return !t.Before(*st.Sunrise) && t.Before(*st.Sunset)
}
