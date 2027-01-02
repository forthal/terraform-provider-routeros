package restraml

import (
	"strings"
	"testing"
)

func TestEarlier(t *testing.T) {
	for v, want := range map[string]string{
		"7.26rc2":   "7.26rc1 7.26beta10 7.26beta9",
		"7.26beta3": "7.26beta2 7.26beta1",
		"7.26":      "7.26rc10 7.26rc9",
		"7.26.2":    "7.26.1 7.26 7.26rc10",
		"7.26beta1": "",
		"nonsense":  "",
	} {
		got := strings.Join(Earlier(v), " ")
		if !strings.HasPrefix(got, want) || want == "" && got != "" {
			t.Errorf("%s: %s, want %s", v, got, want)
		}
	}
	if n := len(Earlier("7.26")); n != 2*MaxPreRelease {
		t.Errorf("%d versions for a final release", n)
	}
}

func TestBefore(t *testing.T) {
	for v, want := range map[string]string{
		"7.26rc2":   "7.26rc1 7.26beta10",  // then the betas
		"7.26beta1": "7.25.15 7.25.14",     // the first of its series
		"7.26":      "7.25.15 7.25.14",     // no candidate: a stable router had none
		"7.26.2":    "7.26.1 7.26 7.25.15", // the same
		"7.1":       "7.0.15 7.0.14",       // no series before 7.0
		"7.26; id":  "",
		"6.49":      "",
	} {
		got := strings.Join(Before(v), " ")
		if !strings.HasPrefix(got, want) || want == "" && got != "" {
			t.Errorf("%s: %s, want %s", v, got, want)
		}
	}
	if got := Before("7.26"); got[len(got)-1] != "7.24" {
		t.Errorf("the last one is %s", got[len(got)-1])
	}
	if IsVersion("7.26x") || !IsVersion("7.26rc4") {
		t.Error("IsVersion")
	}
}
