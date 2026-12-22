package routeros

import (
	"reflect"
	"testing"
)

func TestContainerMountsAsConfigured(t *testing.T) {
	for _, c := range []struct {
		name             string
		configured, read []string
		want             []string
	}{
		{"no mode given: any mode read back as given",
			[]string{"/a:/x", "/b:/y"}, []string{"/a:/x:rw", "/b:/y:ro"}, []string{"/a:/x", "/b:/y"}},
		{"mode given: read back as it is",
			[]string{"/a:/x:rw"}, []string{"/a:/x:rw"}, []string{"/a:/x:rw"}},
		{"mode given, another one read back: a change",
			[]string{"/a:/x:ro"}, []string{"/a:/x:rw"}, []string{"/a:/x:rw"}},
		{"a mount not configured stays as read",
			[]string{"/a:/x"}, []string{"/a:/x:rw", "/c:/z:rw"}, []string{"/a:/x", "/c:/z:rw"}},
		{"no configuration (import): as read",
			nil, []string{"/a:/x:rw"}, []string{"/a:/x:rw"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			read := make([]interface{}, len(c.read))
			for i, r := range c.read {
				read[i] = r
			}
			if got := containerMountsAsConfigured(c.configured, read); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
	for m, want := range map[string]string{"/a:/x:ro": "/a:/x", "/a:/x:rw": "/a:/x", "/a:/x": "", "/a:/x:z": ""} {
		got, ok := containerMountMode(m)
		if ok != (want != "") || (ok && got != want) {
			t.Errorf("%s: %q %v", m, got, ok)
		}
	}
}
