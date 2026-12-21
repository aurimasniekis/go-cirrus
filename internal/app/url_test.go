package app

import "testing"

func TestLoopbackURL(t *testing.T) {
	for u, want := range map[string]bool{
		"http://localhost:5173": true, "http://127.0.0.1:8090": true, "http://[::1]:8090": true,
		"http://192.0.2.10:5190": false, "https://weather.example.com": false, "::bad": false,
	} {
		if got := loopbackURL(u); got != want {
			t.Errorf("%s: %v", u, got)
		}
	}
}
