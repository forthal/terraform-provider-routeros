package routeros

import (
	"testing"
	"time"
)

// Only a number without a unit depends on the base unit: the last part of
// hh:mm:ss is seconds. RouterOS 7.25.3 reads 00:00:05 of codel-interval as 5s.
func TestParseDurationBaseUnits(t *testing.T) {
	for _, units := range []time.Duration{time.Nanosecond, time.Millisecond, time.Second} {
		for s, want := range map[string]time.Duration{
			"5":          5 * units,
			"0":          0,
			"5ms":        5 * time.Millisecond,
			"1000us":     time.Millisecond,
			"1ms500us":   1500 * time.Microsecond,
			"00:00:05":   5 * time.Second,
			"1d12:00:00": 36 * time.Hour,
			// As RouterOS 7.25.3 reads them for codel-interval.
			"00:00:05m":     5 * time.Minute,
			"01:02:05m":     time.Hour + 7*time.Minute,
			"00:00:05m3s":   5*time.Minute + 3*time.Second,
			"01:02:05ms":    time.Hour + 2*time.Minute + 5*time.Millisecond,
			"00:00:05s":     5 * time.Second,
			"00:00:1.5m":    90 * time.Second,
			"00:00:.5":      500 * time.Millisecond,
			"00:00:5.":      5 * time.Second,
			"00:00:01.5":    1500 * time.Millisecond,
			"1:30":          90 * time.Minute,
			"01:30":         90 * time.Minute,
			"1:30s":         time.Hour + 30*time.Second,
			"1:30.5":        time.Hour + 30*time.Minute + 30*time.Second,
			"1:":            time.Hour,
			"1:99":          159 * time.Minute,
			"1d1:30":        25*time.Hour + 30*time.Minute,
			"1w 1:30":       7*24*time.Hour + 90*time.Minute,
			"01:02:03":      time.Hour + 2*time.Minute + 3*time.Second,
			"1d 00:00:05":   24*time.Hour + 5*time.Second,
			"1w1d 00:01:00": 8*24*time.Hour + time.Minute,
		} {
			if got, err := ParseDuration(s, units); err != nil || got != want {
				t.Errorf("%q with base unit %v: %v, %v, want %v", s, units, got, err, want)
			}
		}
	}
}

func TestParseDurationErrors(t *testing.T) {
	for _, s := range []string{"", "abc", "10q", "00:00:05x", ":30", "1:30x", "00:00:-5", "00m:00:05"} {
		if d, err := ParseDuration(s, time.Millisecond); err == nil {
			t.Errorf("%q: %v, want an error", s, d)
		}
	}
}

func TestParseDuration(t *testing.T) {
	type args struct {
		s string
	}
	tests := []struct {
		name    string
		args    args
		want    time.Duration
		wantErr bool
	}{
		{name: "300ms", args: args{"300ms"}, want: time.Duration(300 * time.Millisecond), wantErr: false},
		{name: "300", args: args{"300"}, want: time.Duration(300 * time.Second), wantErr: false},
		{name: "300s", args: args{"300s"}, want: time.Duration(300 * time.Second), wantErr: false},
		{name: "00:00:10", args: args{"00:00:10"}, want: time.Duration(10 * time.Second), wantErr: false},
		{name: "2h45m", args: args{"2h45m"}, want: time.Duration(2*time.Hour + 45*time.Minute), wantErr: false},
		{name: "163w4d9h", args: args{"163w4d9h"}, want: time.Duration(98960400 * time.Second), wantErr: false},
		{name: "27489h", args: args{"27489h"}, want: time.Duration(98960400 * time.Second), wantErr: false},
		{name: "120ms", args: args{"0.12"}, want: time.Duration(120 * time.Millisecond), wantErr: false},
		{name: "1d 00:00:00", args: args{"1d 00:00:00"}, want: time.Duration(24 * time.Hour), wantErr: false},
		{name: "2w 1d 00:00:00", args: args{"2w 1d 00:00:00"}, want: time.Duration(24 * 15 * time.Hour), wantErr: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseDuration(tt.args.s, time.Second)
			if (err != nil) != tt.wantErr {
				t.Errorf("ParseDuration() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if got != tt.want {
				t.Errorf("ParseDuration() got = %v, want %v", got, tt.want)
			}
		})
	}
}
