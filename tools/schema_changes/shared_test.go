package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
)

// Reading the dumps and the measurements took most of the time of the tests of the generator, as each test and each of its
// cases read all of them. They are read once now. A test gets maps of its own, so it can change what it likes in them, and
// what is in these is for reading only: TestMain looks whether that is so.
var (
	sharedFacts = newShared(func() (*facts, error) { return loadFacts(".") })
	// sharedMeasured are the measurements of testdata/measured.
	sharedMeasured = newShared(loadMeasured)
	// sharedMenus are the menus of all own parts, also of those in testdata.
	sharedMenus = newShared(ownMenus)
	// sharedParts are the parts in resources/ as the generator reads them.
	sharedParts = newShared(func() ([]*generated, error) {
		f, err := sharedFacts.get()
		if err != nil {
			return nil, err
		}
		return f.own().fromDir("resources")
	})
)

// shared is what is read once, when the first test asks for it.
type shared[T any] struct {
	read, get func() (T, error)
	used      atomic.Bool
}

func newShared[T any](read func() (T, error)) *shared[T] {
	s := &shared[T]{read: read}
	s.get = sync.OnceValues(func() (T, error) { s.used.Store(true); return read() })
	return s
}

// changed reads it again, and tells whether a test has changed it. A function is never equal to another one, so plain leaves
// them out.
func (s *shared[T]) changed(plain func(T) any) bool {
	if !s.used.Load() {
		return false
	}
	was, err := s.get()
	now, nowErr := s.read()
	return err == nil && nowErr == nil && !reflect.DeepEqual(plain(was), plain(now))
}

type measuredFacts struct {
	probes  map[string]probeDump
	cleared map[string]map[string]clearBehavior
}

func loadMeasured() (m measuredFacts, err error) {
	if m.probes, err = loadProbeDumps(filepath.Join(measuredDir, "lists"), filepath.Join(measuredDir, "added")); err != nil {
		return m, err
	}
	m.cleared, err = loadClearedDumps(filepath.Join(measuredDir, "cleared"))
	return m, err
}

func ownMenus() ([]string, error) {
	var menus []string
	for _, dir := range []string{"resources", examplesOfParts, filepath.Join("testdata", "reads")} {
		files, err := ownPartFiles(dir)
		if err != nil {
			return nil, err
		}
		for _, file := range files {
			b, err := os.ReadFile(file)
			if err != nil {
				return nil, err
			}
			own, err := readOwnPart(filepath.Base(file), b)
			if err != nil {
				return nil, err
			}
			menus = append(menus, own.Menu)
		}
	}
	return menus, nil
}

// own is a copy with maps of its own, for a test that changes them. The dumps of the syntax are large, and are the shared
// ones: withArgument changes them.
func (f *facts) own() *facts {
	out := *f
	out.menus, out.cleared, out.addresses, out.reads = ownMaps(f.menus), ownMaps(f.cleared), ownMaps(f.addresses), ownMaps(f.reads)
	out.samples = slices.Clone(f.samples)
	out.objects, out.shared, out.known = maps.Clone(f.objects), maps.Clone(f.shared), maps.Clone(f.known)
	out.probes = map[string]probeDump{}
	for v, p := range f.probes {
		out.probes[v] = probeDump{Args: maps.Clone(p.Args), Menus: maps.Clone(p.Menus)}
	}
	return &out
}

// withArgument adds an argument to a menu, in the dumps of all releases.
func (f *facts) withArgument(menu, arg string, syntax func(syntaxDump) argSyntax) {
	dumps, args := map[string]syntaxDump{}, map[string]map[string][]string{}
	for v, dump := range f.syntax {
		dumps[v] = maps.Clone(dump)
		dumps[v][menu+" "+arg] = syntax(dump)
		args[v] = maps.Clone(f.args[v])
		args[v][menu] = dumps[v].args(menu)
	}
	f.syntax, f.args = dumps, args
}

func ownMaps[V any](of map[string]map[string]V) map[string]map[string]V {
	out := map[string]map[string]V{}
	for k, m := range of {
		out[k] = maps.Clone(m)
	}
	return out
}

// repositoryFacts are the facts of the repository.
func repositoryFacts(t *testing.T) *facts {
	t.Helper()
	f, err := sharedFacts.get()
	if err != nil {
		t.Fatal(err)
	}
	return f.own()
}

// repositoryParts are the parts in resources/. They are for reading.
func repositoryParts(t *testing.T) []*generated {
	t.Helper()
	all, err := sharedParts.get()
	if err != nil {
		t.Fatal(err)
	}
	return slices.Clone(all)
}

func TestMain(m *testing.M) {
	code := m.Run()
	if code == 0 {
		for name, changed := range map[string]bool{
			"sharedFacts":    sharedFacts.changed(func(f *facts) any { plain := *f; plain.source = nil; return plain }),
			"sharedMeasured": sharedMeasured.changed(func(m measuredFacts) any { return m }),
			"sharedMenus":    sharedMenus.changed(func(menus []string) any { return menus }),
			"sharedParts":    sharedParts.changed(func(all []*generated) any { return all }),
		} {
			if changed {
				fmt.Fprintf(os.Stderr, "FAIL: a test has changed %s, which all tests share (shared_test.go)\n", name)
				code = 1
			}
		}
	}
	os.Exit(code)
}
