package routeros

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

const systemClockName = "routeros_system_clock"

// clockRouter is a router with a clock that runs on before every read.
type clockRouter struct {
	widenedRouter
	reads    int
	refuse   error
	failRead int // the number of the read that fails
	writes   []MikrotikItem
}

func (c *clockRouter) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	if method == crudPost {
		if c.refuse != nil {
			return c.refuse
		}
		c.writes = append(c.writes, maps.Clone(item))
	}
	if method == crudRead {
		c.reads++
		if c.reads == c.failRead {
			return errors.New("not readable")
		}
		c.item["date"], c.item["time"] = fmt.Sprintf("2027-01-%02d", c.reads), fmt.Sprintf("03:12:%02d", c.reads)
	}
	return c.widenedRouter.SendRequest(method, url, item, result)
}

// clockRun is the resource with its state, nil before it is created.
type clockRun struct {
	t      *testing.T
	router *clockRouter
	server *schema.GRPCProviderServer
	ty     cty.Type
	state  *tfprotov5.DynamicValue
}

func newClockRun(t *testing.T) *clockRun {
	staticTestSetVersion(t)
	r := &clockRun{t: t, router: &clockRouter{widenedRouter: widenedRouter{item: MikrotikItem{"time-zone-autodetect": "false",
		"time-zone-name": "UTC", "dst-active": "false", "gmt-offset": "+00:00"}}}}
	provider := Provider()
	provider.SetMeta(r.router)
	r.server = schema.NewGRPCProviderServer(provider)
	r.ty = provider.ResourcesMap[systemClockName].CoreConfigSchema().ImpliedType()
	return r
}

func (r *clockRun) decode(v *tfprotov5.DynamicValue) cty.Value {
	r.t.Helper()
	res, err := msgpack.Unmarshal(v.MsgPack, r.ty)
	if err != nil {
		r.t.Fatal(err)
	}
	return res
}

func (r *clockRun) read() {
	r.t.Helper()
	res, err := r.server.ReadResource(r.t.Context(), &tfprotov5.ReadResourceRequest{TypeName: systemClockName, CurrentState: r.state})
	if err != nil || len(res.Diagnostics) > 0 {
		r.t.Fatal(err, res.Diagnostics)
	}
	r.state = res.NewState
}

// run refreshes the state, plans the configuration and applies the plan if it
// has a change, as Terraform does. sent has the fields of all writes, nil if
// nothing was written.
func (r *clockRun) run(config map[string]string) (changed bool, sent MikrotikItem, diags []*tfprotov5.Diagnostic) {
	r.t.Helper()
	conf := testObject(r.t, systemClockName, config)
	prior, proposed := testObject(r.t, systemClockName, nil), conf
	if r.state != nil {
		r.read()
		prior = r.state
		attrs, state := r.decode(conf).AsValueMap(), r.decode(r.state).AsValueMap()
		for _, k := range []string{"id", "dst_active", "gmt_offset"} { // Terraform proposes the state for what is Computed
			attrs[k] = state[k]
		}
		b, err := msgpack.Marshal(cty.ObjectVal(attrs), r.ty)
		if err != nil {
			r.t.Fatal(err)
		}
		proposed = &tfprotov5.DynamicValue{MsgPack: b}
	}
	plan, err := r.server.PlanResourceChange(r.t.Context(), &tfprotov5.PlanResourceChangeRequest{TypeName: systemClockName,
		PriorState: prior, ProposedNewState: proposed, Config: conf})
	if err != nil || len(plan.Diagnostics) > 0 {
		r.t.Fatal(err, plan.Diagnostics)
	}
	if r.decode(plan.PlannedState).RawEquals(r.decode(prior)) {
		return false, nil, nil
	}
	r.router.writes = nil
	res, err := r.server.ApplyResourceChange(r.t.Context(), &tfprotov5.ApplyResourceChangeRequest{TypeName: systemClockName,
		PriorState: prior, PlannedState: plan.PlannedState, Config: conf, PlannedPrivate: plan.PlannedPrivate})
	if err != nil {
		r.t.Fatal(err)
	}
	r.state = res.NewState
	for _, w := range r.router.writes {
		if sent == nil {
			sent = MikrotikItem{}
		}
		maps.Copy(sent, w)
	}
	return true, sent, res.Diagnostics
}

// step checks what run does. sent is the date and the time that are written.
func (r *clockRun) step(name string, config map[string]string, wantChange bool, wantSent, wantWarning string) {
	r.t.Helper()
	changed, item, diags := r.run(config)
	var sent []string
	for _, k := range []string{"date", "time"} {
		if v, ok := item[k]; ok {
			sent = append(sent, v)
		}
	}
	if got := strings.Join(sent, " "); changed != wantChange || got != wantSent {
		r.t.Errorf("%s: change %v, sent %q; want %v, %q", name, changed, got, wantChange, wantSent)
	}
	warning := ""
	for _, d := range diags {
		if d.Severity != tfprotov5.DiagnosticSeverityWarning {
			r.t.Fatalf("%s: %s", name, d.Summary)
		}
		warning += d.Summary
	}
	if (warning == "") != (wantWarning == "") || !strings.Contains(warning, wantWarning) {
		r.t.Errorf("%s: warning %q, want %q", name, warning, wantWarning)
	}
	if again, item, _ := r.run(config); again || item != nil {
		r.t.Errorf("%s: the next plan has a change, sent %v", name, item)
	}
}

func (r *clockRun) get(attribute string) string {
	return textOf(r.decode(r.state).GetAttr(attribute))
}

type clockConfig = map[string]string

// The date and the time are written when the resource is created and when they
// change in the configuration, and no plan after an apply has a change.
func TestSystemClockWrites(t *testing.T) {
	r := newClockRun(t)
	r.step("create", clockConfig{"date": "2026-12-24", "time": "17:58:11"}, true, "2026-12-24 17:58:11", "")
	r.step("time zone", clockConfig{"date": "2026-12-24", "time": "17:58:11", "time_zone_name": "EST"}, true, "", "")
	if got := r.router.item["time-zone-name"]; got != "EST" {
		t.Errorf("the time zone on the router is %q", got)
	}
	r.step("another time", clockConfig{"date": "2026-12-24", "time": "18:00:00", "time_zone_name": "EST"}, true, "18:00:00", "")
	r.step("another date", clockConfig{"date": "2026-12-25", "time": "18:00:00", "time_zone_name": "EST"}, true, "2026-12-25", "")
	r.step("left out", clockConfig{"time_zone_name": "EST"}, false, "", "")
	r.step("time zone without them", clockConfig{"time_zone_name": "UTC"}, true, "", "")
	for k, want := range (clockConfig{"date": "2026-12-25", "time": "18:00:00"}) {
		if got := r.get(k); got != want {
			t.Errorf("%s left out is %q in the state, want the applied %q", k, got, want)
		}
	}

	r = newClockRun(t)
	r.step("create without them", clockConfig{"time_zone_name": "EST"}, true, "", "")
	r.step("a first time", clockConfig{"time_zone_name": "EST", "time": "18:00:00"}, true, "18:00:00", "")
}

// RouterOS takes the date and the time in the time zone from before the write, so
// the zone is written first.
func TestSystemClockZoneFirst(t *testing.T) {
	r := newClockRun(t)
	for _, config := range []clockConfig{ // the first one creates
		{"date": "2026-12-24", "time": "17:58:11", "time_zone_name": "EST"},
		{"date": "2026-12-25", "time": "18:00:00", "time_zone_name": "UTC"},
	} {
		r.run(config)
		if len(r.router.writes) != 2 || r.router.writes[0]["time-zone-name"] != config["time_zone_name"] ||
			!maps.Equal(r.router.writes[1], MikrotikItem{"date": config["date"], "time": config["time"]}) {
			t.Errorf("%v: written %v", config, r.router.writes)
		}
	}
}

// The state of release 2.14.0 has what the clock showed, and an import does not
// know what was written: the values go into the state, and the clock is not set
// back. The plans after that see every change.
func TestSystemClockNotKnown(t *testing.T) {
	const warning = "The clock was not set: date and time only went into the state"
	config := clockConfig{"date": "2026-12-24", "time": "17:58:11", "time_zone_name": "UTC"}
	starts := map[string]func(r *clockRun){
		"2.14.0": func(r *clockRun) {
			res, err := r.server.UpgradeResourceState(t.Context(), &tfprotov5.UpgradeResourceStateRequest{TypeName: systemClockName,
				RawState: &tfprotov5.RawState{JSON: []byte(`{"id":"system.clock","date":"2026-12-24","dst_active":false,` +
					`"gmt_offset":"+00:00","time":"17:58:12","time_zone_autodetect":false,"time_zone_name":"UTC"}`)}})
			if err != nil || len(res.Diagnostics) > 0 {
				t.Fatal(err, res.Diagnostics)
			}
			r.state = res.UpgradedState
		},
		"import": func(r *clockRun) {
			res, err := r.server.ImportResourceState(t.Context(), &tfprotov5.ImportResourceStateRequest{TypeName: systemClockName, ID: "."})
			if err != nil || len(res.Diagnostics) > 0 || len(res.ImportedResources) != 1 {
				t.Fatal(err, res.Diagnostics)
			}
			r.state = res.ImportedResources[0].State
		},
	}
	for name, start := range starts {
		t.Run(name, func(t *testing.T) {
			r := newClockRun(t)
			start(r)
			r.step("without them", clockConfig{"time_zone_name": "UTC"}, false, "", "")
			r.step("the same", config, true, "", warning)
			for k, want := range config {
				if got := r.get(k); got != want {
					t.Errorf("%s in the state is %q, want %q", k, got, want)
				}
			}
			r.step("another time", with(config, "time", "18:00:00"), true, "18:00:00", "")

			// Without anything else in the configuration there is nothing to write.
			r = newClockRun(t)
			start(r)
			if _, sent, _ := r.run(clockConfig{"date": "2026-12-24", "time": "17:58:11"}); sent != nil {
				t.Errorf("sent %v", sent)
			}

			// An update of something else is the first apply: from then on a date is a change.
			r = newClockRun(t)
			start(r)
			r.step("time zone", clockConfig{"time_zone_name": "EST"}, true, "", "")
			r.step("a first date", clockConfig{"time_zone_name": "EST", "date": "2026-12-24"}, true, "2026-12-24", "")
		})
	}
}

// The warning comes also when the read after the apply fails: the state has the
// values, and no later plan shows that they were not written.
func TestSystemClockNotKnownNotRead(t *testing.T) {
	r := newClockRun(t)
	res, err := r.server.ImportResourceState(t.Context(), &tfprotov5.ImportResourceStateRequest{TypeName: systemClockName, ID: "."})
	if err != nil || len(res.Diagnostics) > 0 || len(res.ImportedResources) != 1 {
		t.Fatal(err, res.Diagnostics)
	}
	r.state = res.ImportedResources[0].State
	config := clockConfig{"time": "17:58:11", "time_zone_name": "EST"}
	r.router.failRead = r.router.reads + 2 // after the refresh
	_, sent, diags := r.run(config)
	if _, ok := sent["time"]; ok || sent["time-zone-name"] != "EST" {
		t.Errorf("sent %v", sent)
	}
	var got []string
	for _, d := range diags {
		got = append(got, d.Severity.String()+" "+d.Summary)
	}
	if want := []string{"ERROR not readable", "WARNING The clock was not set: time only went into the state"}; !slices.Equal(got, want) {
		t.Errorf("diagnostics %q, want %q", got, want)
	}
	r.step("the next one", config, false, "", "")
}

// A value the router refuses stays a change.
func TestSystemClockRefused(t *testing.T) {
	r := newClockRun(t)
	r.step("create", clockConfig{"time": "17:58:11"}, true, "17:58:11", "")
	r.router.refuse = errors.New("refused")
	if _, _, diags := r.run(clockConfig{"time": "18:00:00"}); len(diags) == 0 {
		t.Fatal("no error")
	}
	r.router.refuse = nil
	r.step("again", clockConfig{"time": "18:00:00"}, true, "18:00:00", "")
}
