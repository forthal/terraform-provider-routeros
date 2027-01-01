package routeros

import (
	"testing"
	"time"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

func TestValidationDurationAtLeast(t *testing.T) {
	const minDuration = time.Minute
	cases := []struct {
		arg      string
		hasError bool
	}{
		{"1s", true},
		{"59", true},
		{"1m", false},
		{"1m1s", false},
		{"00:01:01", false},
		{"", true},
		{"invalid", true},
	}
	validator := ValidationDurationAtLeast(minDuration)
	for _, c := range cases {
		result := validator(c.arg, *new(cty.Path))
		hasError := result.HasError()
		if hasError != c.hasError {
			t.Errorf("ValidationDurationAtLeast(%v)(%q, ...).hasError() == %t, want %t. Diagnostics: %v.", minDuration, c.arg, hasError, c.hasError, result)
		}
	}
}

func TestValidationMultiValInSlice(t *testing.T) {
	type args struct {
		valid            []string
		ignoreCase       bool
		mikrotikNegative bool
		value            string
	}
	tests := []struct {
		name string
		args args
		want int
	}{
		{
			"Positive #1",
			args{[]string{"a", "b", "c", "d"}, false, false, "a, b,   c"},
			0,
		},
		{
			"Positive #2",
			args{[]string{"a", "b", "c", "d"}, false, false, "a,b"},
			0,
		},
		{
			"Positive #3",
			args{[]string{"a", "b", "c", "d"}, false, false, "d"},
			0,
		},
		{
			"Positive #4",
			args{[]string{"a", "b", "c", "d"}, false, true, "a,!d"},
			0,
		},
		{
			"Negative #1",
			args{[]string{"a", "b", "c", "d"}, false, false, "a,e"},
			1,
		},
		{
			"Negative #2",
			args{[]string{"a", "b", "c", "d"}, false, false, "a,e,f,g"},
			3,
		},
		{
			"Negative #3",
			args{[]string{"a", "b", "c", "d"}, false, false, "a,b,,,"},
			3,
		},
		{
			"Positive #4",
			args{[]string{"a", "b", "c", "d"}, false, false, "a,!d"},
			1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := ValidationMultiValInSlice(tt.args.valid, tt.args.ignoreCase, tt.args.mikrotikNegative)
			if got := f(tt.args.value, *new(cty.Path)); len(got) != tt.want {
				t.Errorf("ValidationMultiValInSlice() diag length = %v, want %v, diags: %v", len(got), tt.want, got)
			}
		})
	}
}

func TestValidationValInSlice(t *testing.T) {
	type args struct {
		valid            []string
		ignoreCase       bool
		mikrotikNegative bool
		value            string
	}
	tests := []struct {
		name string
		args args
		want int
	}{
		{
			"Positive #1",
			args{[]string{"a", "b", "c", "d"}, false, false, " a "},
			0,
		},
		{
			"Positive #2",
			args{[]string{"a", "b", "c", "d"}, false, false, "b"},
			0,
		},
		{
			"Positive #3",
			args{[]string{"a", "b", "c", "d"}, false, false, "d"},
			0,
		},
		{
			"Positive #4",
			args{[]string{"a", "b", "c", "d"}, false, true, "!d"},
			0,
		},
		{
			"Positive #5",
			args{[]string{"a", "b", "c", "d"}, true, true, "!D"},
			0,
		},
		{
			"Negative #1",
			args{[]string{"a", "b", "c", "d"}, false, false, "e"},
			1,
		},
		{
			"Negative #2",
			args{[]string{"a", "b", "c", "d"}, false, false, "!a"},
			1,
		},
		{
			"Positive #3",
			args{[]string{"a", "b", "c", "d"}, false, false, "A"},
			1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := ValidationValInSlice(tt.args.valid, tt.args.ignoreCase, tt.args.mikrotikNegative)
			if got := f(tt.args.value, *new(cty.Path)); len(got) != tt.want {
				t.Errorf("ValidationValInSlice() diag length = %v, want %v, diags: %v", len(got), tt.want, got)
			}
		})
	}
}

func Test_toQuotedCommaSeparatedString(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{
			"Concatenates many",
			[]string{"a", "b", "c"},
			`"a","b","c"`,
		},
		{
			"Can do oney",
			[]string{"a"},
			`"a"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := toQuotedCommaSeparatedString(tt.args...)
			if got != tt.want {
				t.Errorf("toQuotedCommaSeparatedString() got = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSingleHostEqual(t *testing.T) {
	for _, c := range []struct {
		old, new string
		same     bool
	}{
		{"192.0.2.1/32", "192.0.2.1", true}, {"192.0.2.1", "192.0.2.1/32", true}, {"!192.0.2.1/32", "!192.0.2.1", true},
		{"!192.0.2.1", "!192.0.2.1/32", true}, {"2001:db8::1/128", "2001:db8::1", true}, {"2001:db8::1", "2001:db8::1/128", true},
		{"!2001:db8::1/128", "!2001:DB8:0::1", true}, {"2001:db8::1/128", "2001:db8:0:0::1/128", true},
		{"192.0.2.1/32", "!192.0.2.1", false}, {"!192.0.2.1/32", "192.0.2.1", false}, {"192.0.2.1/32", "192.0.2.2", false},
		{"192.0.2.0/24", "192.0.2.0", false}, {"192.0.2.0/24", "192.0.2.0/255.255.255.0", true},
		{"!192.0.2.0/24", "!192.0.2.0/255.255.255.0", true}, {"192.0.2.0/24", "192.0.2.0/255.255.0.0", false},
		{"192.0.2.0/24", "192.0.2.0/255.0.255.0", false}, {"192.0.2.77/24", "192.0.2.77/255.255.255.0", true},
		{"192.0.2.77/24", "192.0.2.0/24", false}, {"2001:db8::/64", "2001:db8::77/64", true}, {"!2001:db8::/64", "!2001:db8::77/64", true},
		{"2001:db8::/64", "2001:db8:0:1::77/64", false}, {"192.0.2.1", "192.0.2.1/24", false}, {"2001:db8::1/32", "2001:db8::1", false},
		{"2001:db8::/64", "2001:db8::/128", false}, {"2001:db8::/32", "2001:DB8:0::/32", true}, {"!2001:db8::/32", "!2001:DB8::/32", true},
		{"!2001:db8::/32", "2001:DB8::/32", false}, {"2001:db8::/32", "2001:DB8::/33", false}, {"fe80::1%ether1", "fe80::1%ether2", false},
		{"", "", false}, {"", "192.0.2.1", false}, {"192.0.2.1/32", "", false}, {"::/128", "", false}, {"!", "!", false},
		{"192.0.2.1-192.0.2.9", "192.0.2.1", false}, {"::ffff:192.0.2.1", "192.0.2.1", false},
	} {
		if got := singleHostEqual("", c.old, c.new, nil); got != c.same {
			t.Errorf("%q and %q: %v, want %v", c.old, c.new, got, c.same)
		}
	}
}

// The forms differ only in the network that they keep of an address with host bits.
func TestNetworkForm(t *testing.T) {
	for _, c := range []struct {
		old, new                  string
		none, first4, first6, all bool
	}{
		{"192.0.2.0/24", "192.0.2.77/24", false, true, false, true},
		{"!192.0.2.0/24", "!192.0.2.77/255.255.255.0", false, true, false, true},
		{"2001:db8::/64", "2001:DB8:0::77/64", false, false, true, true},
		{"192.0.2.1/32", "192.0.2.1", true, true, true, true},
		{"192.0.2.0/24", "!192.0.2.0/24", false, false, false, false},
		{"", "", false, false, false, false},
	} {
		for form, want := range map[networkForm]bool{{}: c.none, {first4: true}: c.first4, {first6: true}: c.first6, {first4: true, first6: true}: c.all} {
			if got := form.Equal("", c.old, c.new, nil); got != want {
				t.Errorf("%+v, %q and %q: %v, want %v", form, c.old, c.new, got, want)
			}
		}
	}
}

func TestAddressOrNetwork(t *testing.T) {
	for _, c := range []struct {
		old, new    string
		same, taken bool // taken: new is an address or a network
	}{
		{"192.0.2.1", "192.0.2.1", true, true}, {"192.0.2.1", "192.0.2.1/32", false, true}, {"192.0.2.1/32", "192.0.2.1", false, true},
		{"192.0.2.77/24", "192.0.2.77/24", true, true}, {"192.0.2.77/24", "192.0.2.0/24", false, true},
		{"2001:db8::1", "2001:DB8:0:0::1", true, true}, {"2001:db8::1", "2001:db8::1/128", false, true},
		{"2001:db8::/64", "2001:DB8:0::/64", true, true}, {"2001:db8::77/64", "2001:db8::/64", false, true},
		{"0.0.0.0/0", "::/0", false, true}, {"192.0.2.1", "::ffff:192.0.2.1", false, true},
		{"192.0.2.0/24", "192.0.2.0/255.255.255.0", false, false}, {"192.0.2.1", "!192.0.2.1", false, false},
		{"192.0.2.1", "192.0.2.1/33", false, false}, {"192.0.2.1", "192.0.2.1/", false, false}, {"", "", false, false},
		{"fe80::1%ether1", "fe80::1%ether1", false, false}, {"192.0.2.1", "router.example", false, false},
	} {
		if got := addressOrNetworkEqual("", c.old, c.new, nil); got != c.same {
			t.Errorf("%q and %q: %v, want %v", c.old, c.new, got, c.same)
		}
		if _, errs := validateAddressOrNetwork(c.new, "prefix"); (len(errs) == 0) != c.taken {
			t.Errorf("%q: %v", c.new, errs)
		}
	}
}

func TestImplicitSingleHostCIDR4(t *testing.T) {
	type args struct {
		old string
		new string
	}
	tests := []struct {
		name string
		args args
		want bool
	}{
		{
			"Single host pseudo-match",
			args{"192.168.1.2", "192.168.1.2/32"},
			true, // diff suppress
		},
		{
			"Subnet match",
			args{"172.34.45.67/24", "172.34.45.67/24"},
			false, // no diff suppress
		},
		{
			"Single host mismatch",
			args{"192.168.1.2", "192.168.3.4/32"},
			false, // no diff suppress
		},
		{
			"Subnet mismatch",
			args{"172.34.45.67/24", "10.1.2.3/24"},
			false, // no diff suppress
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ImplicitSingleHostCIDR4("", tt.args.old, tt.args.new, nil); got != tt.want {
				t.Errorf("ImplicitSingleHostCIDR4() suppress diff = %v, want %v", got, tt.want)
			}
		})
	}
}

// A diff suppressor that panics takes the whole plugin down, failing every resource in flight. Values that do not
// parse must show up as a diff instead (upstream issue #1011).
func TestDiffSuppressUnparseableValues(t *testing.T) {
	res := &schema.Resource{Schema: map[string]*schema.Schema{
		"v": {Type: schema.TypeString, Optional: true},
	}}
	d := res.Data(&terraform.InstanceState{
		ID:         "*1",
		Attributes: map[string]string{"id": "*1", "v": "old"},
		RawConfig:  rawConfigFor(res, map[string]cty.Value{"v": cty.StringVal("new")}),
	})

	tests := []struct {
		name     string
		f        schema.SchemaDiffSuppressFunc
		old, new string
		want     bool
	}{
		{"bits: unparseable old", BitsEqual, "30x", "30000000", false},
		{"bits: unparseable new", BitsEqual, "30000000", "30m", false},
		{"bits: lowercase kilo", BitsEqual, "37050000", "37050k", true},
		{"bits: equal values", BitsEqual, "30000000/10000000", "30M/10M", true},
		{"bytes: unparseable old", BytesEqual, "64x", "64M", false},
		{"bytes: unparseable new", BytesEqual, "67108864", "64.0M", false},
		{"bytes: equal values", BytesEqual, "67108864", "64M", true},
		{"time: unparseable old", TimeEqual, "10q", "10s", false},
		{"time: unparseable new", TimeEqual, "10s", "10q", false},
		{"time: equal values", TimeEqual, "1m", "60s", true},
		{"hex: unparseable old", HexEqual, "0xZZ", "1", false},
		{"hex: unparseable new", HexEqual, "0x10", "sixteen", false},
		{"hex: equal values", HexEqual, "0x10", "16", true},
		{"keepalive: no retries", PropKeepaliveRw.DiffSuppressFunc, "10s,10", "10s", true},
		{"keepalive: no retries, others on the router", PropKeepaliveRw.DiffSuppressFunc, "1m,5", "60", true},
		{"keepalive: no retries, another interval", PropKeepaliveRw.DiffSuppressFunc, "10s,10", "20s", false},
		{"keepalive: other retries", PropKeepaliveRw.DiffSuppressFunc, "10s,10", "10s,5", false},
		{"keepalive: unparseable old interval", PropKeepaliveRw.DiffSuppressFunc, "10q,10", "10s,10", false},
		{"keepalive: unparseable new interval", PropKeepaliveRw.DiffSuppressFunc, "10s,10", "10q,10", false},
		{"keepalive: equal values", PropKeepaliveRw.DiffSuppressFunc, "10,10", "10s,10", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.f("v", tt.old, tt.new, d); got != tt.want {
				t.Errorf("suppress(%q, %q) = %v, want %v", tt.old, tt.new, got, tt.want)
			}
		})
	}
}
