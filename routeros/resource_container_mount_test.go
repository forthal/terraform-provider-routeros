package routeros

import "testing"

func TestContainerMountEqual(t *testing.T) {
	for _, c := range []struct {
		old, new string
		equal    bool
	}{
		{"/a:/x:rw", "/a:/x", true},     // a state from before, a configuration without a mode
		{"/a:/x:ro", "/a:/x", true},     // the mode the router keeps
		{"/a:/x", "/a:/x:rw", true},     // either side
		{"/a:/x:rw", "/a:/x:ro", false}, // a real change
		{"/a:/x:rw", "/a:/y", false},
		{"/a:/x", "/a:/x", true},
	} {
		if got := containerMountEqual(c.old, c.new); got != c.equal {
			t.Errorf("%q %q: %v", c.old, c.new, got)
		}
	}
	set := func(m ...string) []interface{} {
		out := make([]interface{}, len(m))
		for i, v := range m {
			out[i] = v
		}
		return out
	}
	for _, c := range []struct {
		old, new []interface{}
		equal    bool
	}{
		{set("/a:/x:rw", "/b:/y:ro"), set("/b:/y", "/a:/x"), true},
		{set("/a:/x:rw", "/b:/y:ro"), set("/a:/x:ro", "/b:/y"), false},
		{set("/a:/x:rw"), set("/a:/x", "/b:/y"), false},
		{set("/a:/x:rw", "/a:/y:rw"), set("/a:/x", "/a:/x:rw"), false}, // one to one
	} {
		if got := containerSetsEqual(c.old, c.new, containerMountEqual); got != c.equal {
			t.Errorf("%v %v: %v", c.old, c.new, got)
		}
	}
	for m, want := range map[string]string{"/a:/x:ro": "/a:/x", "/a:/x:rw": "/a:/x", "/a:/x": "", "/a:/x:z": ""} {
		got, ok := containerMountMode(m)
		if ok != (want != "") || (ok && got != want) {
			t.Errorf("%s: %q %v", m, got, ok)
		}
	}
}

func TestContainerRootDirForm(t *testing.T) {
	// As RouterOS 7.24.8 and 7.26rc2 read them back.
	for in, want := range map[string]string{"t012y1/": "/t012y1", "t012y2//sub/": "/t012y2/sub", "//t012x2": "/t012x2",
		"/t012x3": "/t012x3", "usb1/app": "/usb1/app", "": ""} {
		if got := containerRootDirForm(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
