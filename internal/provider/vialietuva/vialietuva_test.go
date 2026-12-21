package vialietuva

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/provider/providertest"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
)

// recorded answers with three stations of the live feed (2026-12-21): a wet
// one with warnings, a dry one, and one whose precipitation and visibility
// sensors reported nothing.
func recorded(t *testing.T) provider.Client {
	return providertest.Open(t, Adapter{}, provider.Config{}, "", func(r *http.Request) (int, string) {
		if r.URL.Path == path {
			return 200, providertest.Fixture(t, "weather-conditions.json")
		}
		return 404, "not found"
	})
}

func TestSensors(t *testing.T) {
	list, err := recorded(t).(provider.SensorLister).Sensors(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("%d sensors", len(list))
	}
	want := weather.Sensor{Code: "511", Kind: weather.RoadSensor, Name: "Galvė A19 2,78", Detail: "A19 Vilniaus pietinis aplinkkelis, km 2.78",
		Latitude: 54.632776, Longitude: 25.152007}
	if list[0] != want {
		t.Errorf("got %+v", list[0])
	}
}

func TestReadings(t *testing.T) {
	list, err := recorded(t).(provider.ReadingReader).Readings(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("%d readings", len(list))
	}
	wet := list[0]
	if want := time.Unix(1797849648, 0).UTC(); !wet.Time.Equal(want) {
		t.Errorf("time %v", wet.Time)
	}
	for m, want := range map[weather.Metric]float64{weather.Temperature: 5.5, weather.RoadSurfaceTemperature: 5.3, weather.DewPoint: 4.3,
		weather.RoadFriction: 0.81, weather.Visibility: 20000, weather.WindSpeed: 2.8, weather.WindGust: 6.8, weather.WindDirection: 135} {
		if got, ok := wet.Values[m]; !ok || got != want {
			t.Errorf("%s = %v (%v), want %v", m, got, ok, want)
		}
	}
	if _, ok := wet.Values[weather.RoadFreezingPoint]; ok {
		t.Error("a freezing point the station did not report must stay unknown, not zero")
	}
	if s := wet.States["road_surface"]; s.Code != weather.SurfaceWet || s.Text != "Šlapia" {
		t.Errorf("surface %+v", s)
	}
	if s := wet.States["precipitation"]; s.Code != "drizzle" || s.Text != "Dulksna, silpna" {
		t.Errorf("precipitation %+v", s)
	}
	if len(wet.Notices) != 3 || wet.Notices[0] != (weather.Notice{Code: "KR001", Text: "Rain: light precipitation"}) {
		t.Errorf("notices %+v", wet.Notices)
	}

	if s := list[1].States["precipitation"]; s.Code != "none" {
		t.Errorf("dry station's precipitation %+v", s)
	}
	gap := list[2]
	for _, m := range []weather.Metric{weather.Visibility, weather.WindSpeed, weather.WindDirection} {
		if _, ok := gap.Values[m]; ok {
			t.Errorf("%s: a null reading must stay unknown", m)
		}
	}
	if _, ok := gap.States["precipitation"]; ok {
		t.Error("no precipitation state was reported")
	}
}

func TestUnknownTextsKeepTheProvidersWords(t *testing.T) {
	odd, surface := "Kažkas naujo", "Neįprasta"
	r, ok := reading(station{ID: "1", MeasuredAt: "1797849648", Precip: &odd, Surface: &surface,
		Warnings: []struct {
			Code string `json:"kodas"`
			Text string `json:"pavadinimas"`
		}{{Code: "X9", Text: "Naujas perspėjimas"}}})
	if !ok {
		t.Fatal("not read")
	}
	if s := r.States["precipitation"]; s.Code != "" || s.Text != odd {
		t.Errorf("precipitation %+v", s)
	}
	if s := r.States["road_surface"]; s.Code != "" || s.Text != surface {
		t.Errorf("surface %+v", s)
	}
	if r.Notices[0].Text != "Naujas perspėjimas" {
		t.Errorf("notice %+v", r.Notices[0])
	}
	if _, ok := reading(station{ID: "1", MeasuredAt: ""}); ok {
		t.Error("a reading without a time is no reading")
	}
}

func TestLive(t *testing.T) {
	c := providertest.Live(t, Adapter{}, provider.Config{})
	list, err := c.(provider.ReadingReader).Readings(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) < 50 {
		t.Fatalf("only %d readings", len(list))
	}
	t.Logf("%d stations; first %+v", len(list), list[0])
}
