package channel

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNewest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/NEWESTa7.stable":
			w.Write([]byte("7.25.3 1796645366\n"))
		case "/NEWESTa7.testing":
			w.Write([]byte("::add-mask::x\n<html>" + strings.Repeat("y", 500)))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	ctx := context.Background()

	if v, err := Newest(ctx, srv.Client(), srv.URL, "stable"); err != nil || v != "7.25.3" {
		t.Errorf("stable: %q, %v", v, err)
	}
	if _, err := Newest(ctx, srv.Client(), srv.URL, "development"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("development: %v, want a 404", err)
	}
	// An answer that is not a version gives one short line: in CI a line
	// starting with :: would be a workflow command.
	_, err := Newest(ctx, srv.Client(), srv.URL, "testing")
	if err == nil || strings.Contains(err.Error(), "\n") || len(err.Error()) > 400 {
		t.Errorf("testing: %q, want one short line", err)
	}
}

func TestValidVersion(t *testing.T) {
	for v, want := range map[string]bool{"7.25.3": true, "7.26rc2": true, "7.26": true, "7.26beta8": true, "": false, "7": false, "7.25.3 x": false} {
		if got := ValidVersion(v); got != want {
			t.Errorf("ValidVersion(%q) = %v", v, got)
		}
	}
}
