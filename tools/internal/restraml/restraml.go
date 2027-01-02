// Package restraml says where tikoci/restraml publishes the command tree of each
// RouterOS release, for tools/schema_changes and tools/ci.
package restraml

// Tree is the command tree of a release on one architecture.
type Tree struct {
	Arch string
	URL  string // with %s for the version
}

// Trees are all that a release has when it is published. They come hours or days after the
// release, and for some releases never.
var Trees = []Tree{
	{"x86", "https://tikoci.dev/restraml/%s/extra/inspect.json"},
	{"arm64", "https://tikoci.dev/restraml/%s/extra/deep-inspect.arm64.json"},
}
