package routeros

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// bindingBroken is a router that hangs once at the next write of a binding after what breaks it.
type bindingBroken struct {
	bindingSimulated
	mu     sync.Mutex
	breaks func(bindingOp) bool
}

func (s *bindingBroken) send(o bindingOp, id string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, err := s.bindingSimulated.send(o, id)
	if s.breaks != nil && err == nil {
		s.broken = s.breaks(o)
	}
	if err != nil && strings.Contains(err.Error(), "action timed out") {
		err = fmt.Errorf("%w: %w", errBindingHung, err)
	}
	return id, err
}

func TestBindingAsk(t *testing.T) {
	ask := func(breaks func(bindingOp) bool, cases []bindingShort) map[string]string {
		res := map[string]string{}
		for _, c := range cases {
			s := &bindingBroken{bindingSimulated: bindingSimulated{items: map[string]bindingOp{}}, breaks: breaks}
			rounds, hung := bindingAsk(s, c, 0, time.Now().Add(time.Minute), t.Logf)
			res[c.name] = fmt.Sprintf("%d of %d", hung, rounds)
		}
		return res
	}
	t.Run("a cleared field", func(t *testing.T) {
		fields := append(append([]string{}, bindingFieldsA...), bindingFieldsB...)
		_, _, _, leftOut, _ := bindingParts()
		if len(fields) != len(leftOut[0].item)-2 {
			t.Errorf("%d fields, and the step sends %d, two of them as they are", len(fields), len(leftOut[0].item))
		}
		got := ask(func(o bindingOp) bool { v, ok := o.item["rate-limit"]; return ok && v == "" }, bindingClears(fields...))
		for name, hung := range got {
			want := "0 of 10"
			if name == "all of the step at once" || name == `only rate-limit=""` {
				want = "2 of 2"
			}
			if hung != want {
				t.Errorf("%s: %s, want %s", name, hung, want)
			}
		}
	})
	t.Run("a server before its binding", func(t *testing.T) {
		got := ask(nil, bindingRemoves())
		for name, want := range map[string]string{
			"left out, the binding removed before the servers":                           "0 of 10",
			"left out, the binding removed after the servers":                            "2 of 2",
			"nothing left out, the binding removed before its server, as Terraform does": "0 of 10",
			"a new binding of all servers without an address, all removed at once":       "0 of 10",
		} {
			if got[name] != want {
				t.Errorf("%s: %q, want %s", name, got[name], want)
			}
		}
	})
}

func TestBindingQuick(t *testing.T) {
	answers := map[string]func(w http.ResponseWriter, r *http.Request){
		"hangs": func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() },
		"gives up": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"detail":"action timed out - try again","error":500}`))
		},
		"refuses": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadRequest) },
		"takes":   func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{".id":"*7"}`)) },
	}
	for name, answer := range answers {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// The server sees that the client has gone only after it has read the request.
			_, _ = http.MaxBytesReader(w, r.Body, 1<<20).Read(make([]byte, 1<<10))
			answer(w, r)
		}))
		host, port, _ := strings.Cut(strings.TrimPrefix(srv.URL, "https://"), ":")
		t.Setenv("ROS_TEST_REST_PORT", port)
		r := newBindingQuick(nil, "https://"+host, 300*time.Millisecond)
		began := time.Now()
		id, err := r.send(bindingShows()[0], "")
		if hung := errors.Is(err, errBindingHung); hung != (name == "hangs" || name == "gives up") || (err == nil) != (name == "takes") || time.Since(began) > 5*time.Second {
			t.Errorf("%s: %q, %v after %s", name, id, err, time.Since(began))
		}
		srv.Close()
	}
}

func TestBindingTestOnce(t *testing.T) {
	const env = "ROS_TEST_BINDING_HELPER"
	switch os.Getenv(env) {
	case "hangs":
		_ = os.WriteFile(os.Getenv("ROS_TEST_REST_LOG"), []byte("#1 "+restHangUnanswered+" for 8 s: PATCH /rest/x\n"), 0o600)
		time.Sleep(time.Minute)
		return
	case "passes":
		return
	case "fails":
		t.Fatal("on purpose")
	}
	q := &questions{t: t, start: time.Now()}
	for _, does := range []string{"hangs", "passes", "fails"} {
		t.Setenv(env, does)
		began := time.Now()
		hung, failed := q.bindingTestOnce("https://127.0.0.1", "^TestBindingTestOnce$")
		if (hung != "") != (does == "hangs") || (failed != "") != (does == "fails") || time.Since(began) > 20*time.Second {
			t.Errorf("%s: hung %q, failed %q after %s", does, hung, failed, time.Since(began))
		}
	}
}
