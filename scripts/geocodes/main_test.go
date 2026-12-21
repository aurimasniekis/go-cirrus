package main

import "testing"

func TestSourceName(t *testing.T) {
	tests := []struct{ source, in, want string }{
		{"", "MeteoAlarm_Geocodes_2026_11_13.json", "MeteoAlarm_Geocodes_2026_11_13.json"},
		{"", "downloads/MeteoAlarm_Geocodes_2026_11_13.json", "MeteoAlarm_Geocodes_2026_11_13.json"},
		{"release-2026-11-13", "MeteoAlarm_Geocodes_2026_11_13.json", "release-2026-11-13"},
	}
	for _, tt := range tests {
		if got := sourceName(tt.source, tt.in); got != tt.want {
			t.Errorf("sourceName(%q, %q) = %q, want %q", tt.source, tt.in, got, tt.want)
		}
	}
}
