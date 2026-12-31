package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// syntaxOf parses one line of a syntax dump.
func syntaxOf(t *testing.T, line string) argSyntax {
	t.Helper()
	var a argSyntax
	if err := json.Unmarshal([]byte(line), &a); err != nil {
		t.Fatal(err)
	}
	return a
}

// Lines of the 7.25.3 dump.
const (
	synDisabled    = `{"cmd":"set","syntax":[[0,"d","",""]],"completion":{"arg":["no","yes"]}}`
	synLeaseTime   = `{"cmd":"set","syntax":[[0,"e","LeaseTime","1s..7101w3d6h28m15s    (time interval)"]]}`
	synMtu         = `{"cmd":"set","syntax":[[0,"d","Mtu","Num"],[1,"d","Num","0..65536    (integer number)"]]}`
	synAllowedAddr = `{"cmd":"set","syntax":[[0,"e","AllowedAddress","Address[/Prefix]"],[1,"d","Address","IPv4 | IPv6"],[2,"e","IPv4","IPv4 address"],[2,"e","IPv6","IPv6 address"],[1,"e","Prefix","integer value"]]}`
	synTrustStore  = `{"cmd":"set","syntax":[[0,"d","TrustStore","All | Component"],[1,"d","All",""],[2,"d","","all"],[1,"d","Component","ipsec|wpa-eap|fetch[,Component*]"]]}`
	synProtocol    = `{"cmd":"set","syntax":[[0,"d","Protocol","[!]Protocol"],[1,"d","Protocol","IpProtocol"],[2,"d","IpProtocol","dccp | ddp | ..."],[3,"e","dccp","datagram congestion control protocol"],[3,"e","ddp","datagram delivery protocol"],[2,"d","","0..255    (integer number)"]]}`
	synBridgeIf    = `{"cmd":"set","syntax":[[0,"d","Interface","Interface | InterfaceList"],[1,"d","Interface","BridgeIface"],[2,"d",""," | ..."],[2,"d","BridgeIface","ether1 | ether2 | ..."],[1,"d","InterfaceList",""],[2,"d","","all | none | dynamic | static | list"],[3,"e","all","contains all interfaces"]]}`
	synMaxLimit    = `{"cmd":"set","syntax":[[0,"d","UploadMaxLimit","Num"],[1,"d","Num","0..18446744073709551615    (integer number)"]]}`
	synPorts       = `{"cmd":"set","syntax":[[0,"d","Port","Num"],[1,"d","Num","0..65535    (integer number)"]]}`
	synMemoryHigh  = `{"cmd":"set","syntax":[[0,"d","",""]],"completion":{"arg":["unlimited"]}}`
	synBlackhole   = `{"cmd":"set","syntax":[[0,"d","",""]]}`
	synIgmpVersion = `{"cmd":"set","syntax":[[0,"d","IgmpVersion","2 | 3"]]}`
	synPortRange   = `{"cmd":"set","syntax":[[0,"d","Port","[!]Port"],[1,"d","Port","Range[,Port]    (max 15 times)"],[2,"d","Range","Start[-End]"],[3,"d","Start","0..65535"],[3,"d","End","0..65535"]]}`
	synCacheSize   = `{"cmd":"set","syntax":[[0,"d","CacheSize","Num[KiB]"],[1,"d","Num","64..4294967295    (integer number)"]]}`
	synPriority    = `{"cmd":"set","syntax":[[0,"d","Priority","Num"],[1,"d","Num","0..FFFF    (integer number)"]]}`
)

func TestClassify(t *testing.T) {
	tests := []struct {
		arg, line string
		want      rosType
	}{
		{"disabled", synDisabled, rosType{Bool: true, Open: true, Words: []string{"no", "yes"}}},
		{"lease-time", synLeaseTime, rosType{Time: true, Times: []string{"1s", "7101w3d6h28m15s"}}},
		{"mtu", synMtu, rosType{Ints: []intRange{{0, 65536}}}},
		// Parts of a compound value are not values of their own.
		{"allowed-address", synAllowedAddr, rosType{Other: true}},
		{"trust-store", synTrustStore, rosType{List: true,
			Words: []string{"all", "fetch", "ipsec", "wpa-eap"}}},
		// A list cut short: the words shown are values, not all of them.
		{"protocol", synProtocol, rosType{Open: true, Ints: []intRange{{0, 255}}, Words: []string{"dccp", "ddp"}}},
		// Names of items: a reference, not an enum.
		{"interface", synBridgeIf, rosType{Open: true, Other: true, Names: true, ItemNames: []string{"ether1", "ether2", "list"},
			Words: []string{"all", "dynamic", "none", "static"}}},
		// The syntax describes the upload half of upload/download.
		{"max-limit", synMaxLimit, rosType{Part: true, Ints: []intRange{{0, 1<<63 - 1}}}},
		{"ports", synPorts, rosType{Plural: true, Ints: []intRange{{0, 65535}}}},
		{"memory-high", synMemoryHigh, rosType{Open: true, Words: []string{"unlimited"}}},
		{"blackhole", synBlackhole, rosType{Unknown: true}},
		{"igmp-version", synIgmpVersion, rosType{Ints: []intRange{{2, 2}, {3, 3}}}},
		{"port", synPortRange, rosType{List: true, Other: true}},
		{"cache-size", synCacheSize, rosType{Ints: []intRange{{64, 4294967295}}}},
		{"priority", synPriority, rosType{Hex: true, Ints: []intRange{{0, 0xffff}}}},
	}
	for _, tt := range tests {
		got := classify(tt.arg, syntaxOf(t, tt.line))
		if len(got.Words) == 0 {
			got.Words = nil
		}
		got.Top = ""
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", tt.arg, got, tt.want)
		}
	}
}

func kinds(p []typeProblem) string {
	var k []string
	for _, x := range p {
		k = append(k, x.Kind)
	}
	return strings.Join(k, ",")
}

// lineArgs names the argument of each line.
var lineArgs = map[string]string{
	synDisabled: "disabled", synLeaseTime: "lease-time", synMtu: "mtu", synProtocol: "protocol",
	synTrustStore: "trust-store", synMaxLimit: "max-limit", synPorts: "ports", synBlackhole: "blackhole",
	synPriority: "priority",
}

func TestTypeProblems(t *testing.T) {
	str := func() *schema.Schema { return &schema.Schema{Type: schema.TypeString, Optional: true} }
	tests := []struct {
		name string
		attr *schema.Schema
		line string
		want string
	}{
		{"bool as bool", &schema.Schema{Type: schema.TypeBool}, synDisabled, ""},
		{"bool as string", str(), synDisabled, "bool"},
		{"time without TimeEqual", str(), synLeaseTime, "time"},
		{"time with TimeEqual", &schema.Schema{Type: schema.TypeString, DiffSuppressFunc: routeros.TimeEqual}, synLeaseTime, ""},
		// A number without a unit is seconds to RouterOS, not milliseconds.
		{"time with another base unit", &schema.Schema{Type: schema.TypeString,
			DiffSuppressFunc: routeros.TimeEqualU(1e6)}, synLeaseTime, "time"},
		{"time with TimeValueEqual", &schema.Schema{Type: schema.TypeString,
			DiffSuppressFunc: routeros.TimeValueEqual}, synLeaseTime, ""},
		// It hides every longer time: only right for a time RouterOS counts down.
		{"time with TimeLeftEqual", &schema.Schema{Type: schema.TypeString,
			DiffSuppressFunc: routeros.TimeLeftEqual}, synLeaseTime, "time"},
		{"time that never shows a change", &schema.Schema{Type: schema.TypeString,
			DiffSuppressFunc: func(_, _, _ string, _ *schema.ResourceData) bool { return true }}, synLeaseTime, "time"},
		{"time that only keeps the router's value", &schema.Schema{Type: schema.TypeString,
			DiffSuppressFunc: routeros.AlwaysPresentNotUserProvided}, synLeaseTime, "time"},
		{"time as number", &schema.Schema{Type: schema.TypeInt}, synLeaseTime, "int-time"},
		{"number in range", &schema.Schema{Type: schema.TypeInt, ValidateFunc: validation.IntBetween(0, 65536)}, synMtu, ""},
		{"number narrower", &schema.Schema{Type: schema.TypeInt, ValidateFunc: validation.IntBetween(0, 65535)}, synMtu, "rejects"},
		{"number as text", str(), synMtu, "not-number"},
		{"number as checked text", &schema.Schema{Type: schema.TypeString,
			ValidateFunc: validation.StringMatch(regexpDigits, "")}, synMtu, ""},
		{"number with words", &schema.Schema{Type: schema.TypeInt}, synProtocol, "int-words"},
		{"words missing", &schema.Schema{Type: schema.TypeString,
			ValidateFunc: validation.StringInSlice([]string{"dccp"}, false)}, synProtocol, "rejects"},
		{"list as text", str(), synTrustStore, "list,enum"},
		{"list as set", &schema.Schema{Type: schema.TypeSet, Elem: &schema.Schema{Type: schema.TypeString,
			ValidateFunc: validation.StringInSlice([]string{"all", "fetch", "ipsec", "wpa-eap"}, false)}}, synTrustStore, ""},
		{"compound", &schema.Schema{Type: schema.TypeInt}, synMaxLimit, ""},
		// The singular symbol (Port for ports): each item is still checked.
		{"maybe a list", str(), synPorts, "not-number"},
		{"unknown", &schema.Schema{Type: schema.TypeBool}, synBlackhole, ""},
		{"hex", &schema.Schema{Type: schema.TypeString,
			ValidateFunc: validation.StringMatch(regexpHex4, "")}, synPriority, ""},
	}
	for _, tt := range tests {
		got := kinds(typeProblems(tt.attr, classify(lineArgs[tt.line], syntaxOf(t, tt.line))))
		if got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestProbeProblems(t *testing.T) {
	str := &schema.Schema{Type: schema.TypeString}
	set := &schema.Schema{Type: schema.TypeSet, Elem: &schema.Schema{Type: schema.TypeString}}
	if got := kinds(probeProblems(str, obsList, nil)); got != "list" {
		t.Errorf("string seen as list: %q", got)
	}
	if got := kinds(probeProblems(str, obsList, []typeProblem{{Kind: "list"}})); got != "" {
		t.Errorf("list from the syntax already: %q", got)
	}
	if got := kinds(probeProblems(set, obsSingle, nil)); got != "not-list" {
		t.Errorf("set seen as one value: %q", got)
	}
	if got := kinds(probeProblems(set, obsList, nil)) + kinds(probeProblems(str, obsSingle, nil)); got != "" {
		t.Errorf("matching types: %q", got)
	}
}

func TestReportTypes(t *testing.T) {
	findings := []typeFinding{
		{Path: "/a", Attr: "x", Kind: "time", Detail: map[string]string{"7.25.3": ""}},
		{Path: "/a", Attr: "y", Kind: "rejects", Detail: map[string]string{"7.24.8": "1", "7.25.3": "1, 2"}},
		{Path: "/a", Attr: "z", Kind: "rejects", Detail: map[string]string{"7.25.3": "a b, c,d"}},
		{Path: "/a", Attr: "w", Kind: "enum", Detail: map[string]string{"7.25.3": "on, off"}},
	}
	known := filepath.Join(t.TempDir(), "known.txt")
	lines := "# c\n/a x time # (b) later\n/a gone bool # (c) fixed\n/a z rejects=a%20b,c%2Cd # ok: checked\n" +
		"/a w enum=on # (b) later\n"
	if err := os.WriteFile(known, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	k, err := loadKnownTypes(known)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if n := reportTypes(&buf, findings, k, false); n != 3 {
		t.Errorf("got %d problems, want 3 (/a y, /a w with a new value, stale /a gone):\n%s", n, buf.String())
	}
	for _, want := range []string{"/a y: the provider rejects", "[7.24.8: 1; 7.25.3: 1, 2]",
		"known_types.txt lists on, now off,on", "/a gone bool: in known_types.txt"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("no %q in:\n%s", want, buf.String())
		}
	}
	for _, bad := range []string{
		"/a x y # (b) z\n", "/a x nokind # (b) z\n", "/a x time\n",
		"/a x time # (c) wrong group\n", "/a x time # no group\n",
		"/a x rejects # (b) no values\n", "/a x time=1 # (b) values of a kind without\n",
		"/a x not-probed # (b) a group for a gap\n", "/a x not-probed # ok: a gap is never fine\n",
	} {
		if err := os.WriteFile(known, []byte(bad), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := loadKnownTypes(known); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

func TestSampleValues(t *testing.T) {
	tests := []struct {
		arg, line string
		want      []string
	}{
		{"allowed-address", synAllowedAddr, []string{"192.0.2.0/24", "198.51.100.0/24"}},
		{"mtu", synMtu, []string{"1", "2"}},
		{"trust-store", synTrustStore, []string{"all", "fetch"}},
		{"interface", `{"cmd":"set","syntax":[[0,"d","",""]],"completion":{"none":["ether1","ether2","ether3"]}}`,
			[]string{"ether2", "ether3"}},
		{"mac-address", `{"cmd":"set","syntax":[[0,"d","MacAddress","AB[:|-|.]CD[:|-|.]EF[:|-|.]GH[:|-|.]IJ[:|-|.]KL    (MAC address)"]]}`,
			[]string{"02:00:00:00:01:01", "02:00:00:00:01:02"}},
	}
	for _, tt := range tests {
		if got := sampleValues(tt.arg, syntaxOf(t, tt.line)); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.arg, got, tt.want)
		}
	}
}

func TestSyntaxDumpRoundTrip(t *testing.T) {
	d := syntaxDump{"/ip/address address": syntaxOf(t, synMtu), "/a b": syntaxOf(t, synDisabled)}
	var buf bytes.Buffer
	if err := d.write(&buf); err != nil {
		t.Fatal(err)
	}
	if strings.Count(buf.String(), "\n") != 4 {
		t.Errorf("want one line per argument:\n%s", buf.String())
	}
	var back syntaxDump
	if err := json.Unmarshal(buf.Bytes(), &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, d) {
		t.Errorf("got %+v, want %+v", back, d)
	}
}

// The dumps in the repository parse, and the provider's types match them
// apart from known_types.txt: the same as make schema-check, without the
// download of the name schemas.
func TestTypesAgainstDumps(t *testing.T) {
	t.Chdir("../..")
	dumps, err := loadSyntaxDumps(syntaxDir)
	if err != nil || len(dumps) == 0 {
		t.Fatalf("syntax dumps: %v (%d)", err, len(dumps))
	}
	lists, err := loadProbeDumps(listsDir, addedDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := addReads(lists, dumps, "tools/schema_changes"); err != nil {
		t.Fatal(err)
	}
	known, err := loadKnownTypes("tools/schema_changes/known_types.txt")
	if err != nil {
		t.Fatal(err)
	}
	docs, err := loadDocsTypes("tools/schema_changes/docs_types.txt")
	if err != nil {
		t.Fatal(err)
	}
	manual, err := loadManualVerdicts("tools/schema_changes/manual_verdicts.txt")
	if err != nil {
		t.Fatal(err)
	}
	findings, unused := allTypeFindings(dumps, lists, docs, manual)
	var buf bytes.Buffer
	buf.WriteString(strings.Join(unused, "\n"))
	if n := reportTypes(&buf, findings, known, false) + len(unused); n > 0 {
		t.Errorf("%d type problem(s): fix the provider, or known_types.txt\n%s", n, buf.String())
	}
}

var (
	regexpDigits = regexp.MustCompile(`^\d+$`)
	regexpHex4   = regexp.MustCompile(`^0x[0-9a-fA-F]{4}$`)
)

func TestParseDocsType(t *testing.T) {
	for _, c := range []struct {
		in   string
		want rosType
	}{
		{"yes|no", rosType{Bool: true, Top: "yes|no"}},
		{"0..4095|auto", rosType{Ints: []intRange{{0, 4095}}, Words: []string{"auto"}, Top: "0..4095|auto"}},
		{"list:other", rosType{List: true, Other: true, Top: "other"}},
		{"time", rosType{Time: true, Top: "time"}},
		{"auto|9600|115200", rosType{Ints: []intRange{{9600, 9600}, {115200, 115200}}, Words: []string{"auto"},
			Top: "auto|9600|115200"}},
		{"auto-on|forced-on|off", rosType{Words: []string{"auto-on", "forced-on", "off"}, Top: "auto-on|forced-on|off"}},
	} {
		got, err := parseDocsType(c.in)
		if err != nil {
			t.Errorf("%s: %v", c.in, err)
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.in, got, c.want)
		}
	}
	for _, bad := range []string{"0x0..0xff", "Num", "10..1", "a b"} {
		if _, err := parseDocsType(bad); err == nil {
			t.Errorf("%s: no error", bad)
		}
	}
}

func TestDocsTypesFile(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "docs.txt")
	url := "https://manual.mikrotik.com/docs/ethernet"
	os.WriteFile(f, []byte("# comment\n/interface/ethernet poe-out auto-on|forced-on|off auto-on "+url+"\n"), 0o644)
	d, err := loadDocsTypes(f)
	if err != nil || d["/interface/ethernet poe-out"].Default != "auto-on" {
		t.Fatalf("got %+v, %v", d, err)
	}
	for _, bad := range []string{
		"/interface/ethernet poe-out auto-on - https://example.com/\n",
		"/interface/ethernet poe-out auto-on -\n",
		"/a b yes|no - " + url + "\n/a b yes|no - " + url + "\n",
	} {
		os.WriteFile(f, []byte(bad), 0o644)
		if _, err := loadDocsTypes(f); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
	if d, err := loadDocsTypes(filepath.Join(dir, "none.txt")); err != nil || d != nil {
		t.Errorf("missing file: %v, %v", d, err)
	}
}

// A compound value (only its first part in the syntax) may be a list too, so
// only the probe can tell; free text, yes/no and a plain time need no probe.
func TestNeedsProbe(t *testing.T) {
	str := &schema.Schema{Type: schema.TypeString}
	for _, tt := range []struct {
		name string
		t    rosType
		want bool
	}{
		{"compound", rosType{Part: true, Other: true}, true},
		{"compound time", rosType{Part: true, Time: true}, true},
		{"address", rosType{Other: true}, true},
		{"singular", rosType{Plural: true, String: true}, true},
		{"free text", rosType{String: true}, false},
		{"time", rosType{Time: true}, false},
		{"yes/no", rosType{Bool: true, Part: true}, false},
		{"list in the syntax", rosType{List: true, Part: true}, false},
	} {
		if got := needsProbe(str, tt.t); got != tt.want {
			t.Errorf("%s: got %v", tt.name, got)
		}
	}
}

// The MAC addresses a router offers as completions (its radios, as labels of
// /interface/wifi) do not go into a dump; keywords that only look like one do.
func TestRedactMACs(t *testing.T) {
	a := redactMACs(argSyntax{
		Syntax:     []syntaxNode{{Text: "2ghz | 5ghz | AC:DE:48:00:00:05 | all"}},
		Completion: map[string][]string{"none": {"2ghz", "ac:de:48:00:00:06", "XX:XX:XX:XX:XX:XX"}},
	})
	if a.Syntax[0].Text != "2ghz | 5ghz | redacted-mac | all" {
		t.Errorf("syntax %q", a.Syntax[0].Text)
	}
	if got := strings.Join(a.Completion["none"], ","); got != "2ghz,redacted-mac,XX:XX:XX:XX:XX:XX" {
		t.Errorf("completion %q", got)
	}
}

// The lists and added files keep the probe's samples and the addresses the
// same on every router, not the router's own.
func TestRedactMAC(t *testing.T) {
	for in, want := range map[string]string{
		`/interface/ethernet mac-address unknown ignored # 02:00:00:00:01:01 written, "52:54:00:12:34:57" read back`: `/interface/ethernet mac-address unknown ignored # 02:00:00:00:01:01 written, "redacted-mac" read back`,
		"/interface/vrrp mac-address picked=02:5A:7C:00:12:34":                                                       "/interface/vrrp mac-address picked=redacted-mac",
		"/interface/bridge/filter dst-mac-address default=00:00:00:00:00:00/FF:FF:FF:FF:FF:FF":                       "/interface/bridge/filter dst-mac-address default=00:00:00:00:00:00/FF:FF:FF:FF:FF:FF",
		"/interface/bridge protocol-mode values=01:80:C2:00:00:00":                                                   "/interface/bridge protocol-mode values=01:80:C2:00:00:00",
	} {
		if got := redactMAC(in); got != want {
			t.Errorf("%s:\n got %s\nwant %s", in, got, want)
		}
	}
}

// Every not-probed line of known_types.txt says why with todo:, and the
// README lists it under "Attributes without a verdict", which lists nothing
// else.
func TestNotProbedDocumented(t *testing.T) {
	known, err := loadKnownTypes("known_types.txt")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	for k, v := range known {
		f := strings.Fields(k)
		if f[2] != "not-probed" {
			continue
		}
		if !strings.HasPrefix(v.Reason, "todo: ") {
			t.Errorf("%s %s: not-probed without todo: %q", f[0], f[1], v.Reason)
		}
		want[f[0]+" "+f[1]] = true
	}
	// A verdict from the manual is listed in the same section, under
	// Verdicts from the manual.
	manual, err := loadManualVerdicts("manual_verdicts.txt")
	if err != nil {
		t.Fatal(err)
	}
	for k := range manual {
		if want[k] {
			t.Errorf("%s: not-probed in known_types.txt and a verdict in manual_verdicts.txt", k)
		}
		want[k] = true
	}
	b, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(b), "\n## Attributes without a verdict\n")
	if !ok {
		t.Fatal("README.md: no section Attributes without a verdict")
	}
	section, _, _ = strings.Cut(section, "\n## ")
	got := map[string]bool{}
	for _, m := range regexp.MustCompile("`(/[a-z0-9/-]+) ([a-z0-9_]+)`").FindAllStringSubmatch(section, -1) {
		got[m[1]+" "+m[2]] = true
	}
	for k := range want {
		if !got[k] {
			t.Errorf("README.md: %s is not-probed in known_types.txt but not listed", k)
		}
	}
	for k := range got {
		if !want[k] {
			t.Errorf("README.md: %s is listed, but neither not-probed in known_types.txt nor in manual_verdicts.txt", k)
		}
	}
	if len(want) == 0 {
		t.Error("no not-probed line read")
	}
}

// A range is no word, and values that name something have no words to choose from.
func TestOpenWords(t *testing.T) {
	for _, tt := range []struct {
		t       rosType
		numbers bool
		want    string
	}{
		{rosType{Open: true, Words: []string{"ipfix"}, Ints: []intRange{{9, 9}, {1, 1}}}, true, "1 9 ipfix"},
		{rosType{Open: true, Words: []string{"ipfix"}, Ints: []intRange{{9, 9}, {1, 1}}}, false, "ipfix"},
		{rosType{Open: true, Words: []string{"any"}, Ints: []intRange{{1, 5}}}, true, "any"},
		{rosType{Open: true, Names: true, Words: []string{"any"}}, true, ""},
		{rosType{Words: []string{"any"}}, true, ""},
	} {
		if got := strings.Join(tt.t.openWords(tt.numbers), " "); got != tt.want {
			t.Errorf("%+v, numbers %t: %q, want %q", tt.t, tt.numbers, got, tt.want)
		}
	}
}

// The limits of a time, also with milliseconds, and with more seconds than an int of a 32-bit system holds.
func TestTimeValidation(t *testing.T) {
	for times, want := range map[string]struct{ validation, samples string }{
		"1m..1h":                  {"ValidationDurationBetween(60, 3600)", "1m 1h"},
		"0s..1h":                  {"ValidationDurationBetween(0, 3600)", "5s 10s"},
		"100ms..1s":               {`ValidationTimeBetween("100ms", "1s")`, "100ms 1s"},
		"10ms..1m":                {`ValidationTimeBetween("10ms", "1m")`, "5s 10s"},
		"1s..7w17h2m47s295ms":     {`ValidationTimeBetween("1s", "7w17h2m47s295ms")`, "5s 10s"},
		"30s..7101w3d6h28m15s":    {`ValidationTimeBetween("30s", "7101w3d6h28m15s")`, "30s 7101w3d6h28m15s"},
		"0s..7101w3d6h28m15s":     {"", "5s 10s"}, // every time
		"1s..7101w3d6h28m15s|off": {"", "5s 10s"},
	} {
		times, word, _ := strings.Cut(times, "|")
		typ := rosType{Time: true, Times: strings.Split(times, "..")}
		if word != "" {
			typ.Words = []string{word}
		}
		if got := typ.timeValidation(); got != want.validation {
			t.Errorf("%s %s: %s, want %s", times, word, got, want.validation)
		}
		if got := strings.Join(typ.timesWithin("5s", "10s"), " "); got != want.samples {
			t.Errorf("%s %s: samples %s, want %s", times, word, got, want.samples)
		}
	}
	// From the dumps to the attribute.
	f := testFacts(t)
	own := &ownPart{Resource: "routeros_test", Menu: "/radius", Attributes: map[string]ownAttribute{"timeout": {Description: "A test."}}}
	info, _ := f.info(own.Menu)
	a, _ := f.argument(own, info, "timeout", "timeout", "", false) // what else it asks for does not matter here
	if want := (field{"ValidateFunc", `ValidationTimeBetween("10ms", "1m")`}); !slices.Contains(a.fields, want) {
		t.Errorf("%v, want %v", a.fields, want)
	}
}
