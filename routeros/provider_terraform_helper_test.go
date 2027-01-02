package routeros

import (
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"testing"

	tfjson "github.com/hashicorp/terraform-json"
)

// recordingTB takes the errors of a check that has to fail.
type recordingTB struct {
	testing.TB
	errors []string
}

func (r *recordingTB) Helper() {}
func (r *recordingTB) Errorf(format string, args ...any) {
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}
func (r *recordingTB) Fatalf(format string, args ...any) { r.Errorf(format, args...); runtime.Goexit() }
func (r *recordingTB) Fatal(args ...any)                 { r.Fatalf("%s", fmt.Sprint(args...)) }

// errorsOf runs a check, and returns what it found wrong.
func errorsOf(check func(testing.TB)) string {
	r, done := &recordingTB{}, make(chan struct{})
	go func() {
		defer close(done)
		check(r)
	}()
	<-done
	return strings.Join(r.errors, "\n")
}

const (
	messageUpdate  = `{"@level":"info","@message":"m","type":"planned_change","change":{"resource":{"addr":"a.b"},"action":"update"}}` + "\n"
	messageReplace = `{"@level":"info","@message":"m","type":"planned_change","change":{"resource":{"addr":"a.b"},"action":"replace","reason":"cannot_update"}}` + "\n"
	messageRead    = `{"@level":"info","@message":"m","type":"planned_change","change":{"resource":{"addr":"data.a.b"},"action":"read"}}` + "\n"
	messageApplied = `{"@level":"info","@message":"m","type":"apply_start","hook":{"resource":{"addr":"a.b"},"action":"update"}}` + "\n" +
		`{"@level":"info","@message":"m","type":"apply_complete","hook":{"resource":{"addr":"a.b"},"action":"update"}}` + "\n"
	messageWarning = `{"@level":"warn","@message":"m","type":"diagnostic","diagnostic":{"severity":"warning","summary":"Goes\n off","detail":"d","address":"a.b"}}` + "\n"
	messageError   = `{"@level":"error","@message":"m","type":"diagnostic","diagnostic":{"severity":"error","summary":"Fails","detail":"d","address":"a.b"}}` + "\n"
)

func messageSummary(operation string, add, change, remove int) string {
	return fmt.Sprintf(`{"@level":"info","@message":"m","type":"change_summary","changes":{"add":%d,"change":%d,"import":0,"remove":%d,"operation":%q}}`+"\n", add, change, remove, operation)
}

// What the helper reads from the messages, and which of them it does not take. want is a part of the error, or "" for none.
func TestTerraformMessages(t *testing.T) {
	updated := func(r terraformResult) { r.does("update a.b") }
	nothing := func(r terraformResult) { r.does().quiet() }
	for name, tt := range map[string]struct {
		out    string
		failed bool
		check  func(terraformResult)
		want   string
	}{
		"an update":                         {out: messageUpdate + messageSummary("plan", 0, 1, 0), check: updated},
		"no change":                         {out: messageSummary("plan", 0, 0, 0), check: nothing},
		"a data source":                     {out: messageRead + messageSummary("plan", 0, 0, 0), check: nothing},
		"a replacement":                     {out: messageReplace + messageSummary("plan", 1, 0, 1), check: func(r terraformResult) { r.does("replace a.b").because("a.b", "cannot_update") }},
		"an apply":                          {out: messageUpdate + messageSummary("plan", 0, 1, 0) + messageApplied + messageSummary("apply", 0, 1, 0), check: updated},
		"an apply that did not do its plan": {out: messageUpdate + messageSummary("plan", 0, 1, 0) + messageSummary("apply", 0, 0, 0), check: updated, want: `does [], want ["update a.b"]`},
		"no output":                         {check: nothing, want: "the summary of Terraform is <nil>"},
		"no summary":                        {out: messageUpdate, check: updated, want: "the summary of Terraform is <nil>"},
		"no summary after an error":         {out: messageWarning, failed: true, check: func(r terraformResult) { r.does().warns("a.b", "Goes off") }},
		"another name of a message":         {out: strings.Replace(messageUpdate, "planned_change", "planned_change_v2", 1) + messageSummary("plan", 0, 1, 0), check: nothing, want: "the summary of Terraform is &{Add:0 Change:1 Remove:0}"},
		"no JSON":                           {out: "No changes.\n", check: nothing, want: "in No changes."},
		"a warning":                         {out: messageWarning + messageSummary("plan", 0, 0, 0), check: nothing, want: "want nothing"},
		"a warning twice":                   {out: messageWarning + messageWarning + messageSummary("plan", 0, 0, 0), check: func(r terraformResult) { r.warns("a.b", "Goes off") }},
		"a warning about another one":       {out: messageWarning + messageSummary("plan", 0, 0, 0), check: func(r terraformResult) { r.warns("a.c", "Goes off") }, want: "want one warning about a.c"},
		"a warning with another text":       {out: messageWarning + messageSummary("plan", 0, 0, 0), check: func(r terraformResult) { r.warns("a.b", "stays") }, want: `has no "stays"`},
		"a warning that is an error":        {out: messageWarning + messageSummary("plan", 0, 0, 0), check: func(r terraformResult) { r.refuses("a.b", "Goes off") }, want: "want one error"},
		"omits":                             {out: messageWarning + messageSummary("plan", 0, 0, 0), check: func(r terraformResult) { r.omits("Goes off") }, want: `has "Goes off"`},
		"about":                             {out: messageUpdate + messageSummary("plan", 0, 1, 0), check: func(r terraformResult) { r.about("a.b").quiet() }},
		"about an unknown address":          {out: messageUpdate + messageSummary("plan", 0, 1, 0), check: func(r terraformResult) { r.about("a.c").quiet() }, want: "says nothing of a.c"},
		"because of an unknown address":     {out: messageUpdate + messageSummary("plan", 0, 1, 0), check: func(r terraformResult) { r.because("a.c", "") }, want: "the reason for a.c"},
		"another reason":                    {out: messageReplace + messageSummary("plan", 1, 0, 1), check: func(r terraformResult) { r.because("a.b", "tainted") }, want: `want "tainted"`},
		"about one of two":                  {out: messageWarning + strings.ReplaceAll(messageWarning, "a.b", "a.c") + messageSummary("plan", 0, 0, 0), check: func(r terraformResult) { r.about("a.b").warns("a.b", "Goes off") }},
		"only errors":                       {out: messageWarning + messageError, failed: true, check: func(r terraformResult) { r.errors().refuses("a.b", "Fails") }},
		"errors, and there is none":         {out: messageWarning + messageSummary("plan", 0, 0, 0), check: func(r terraformResult) { r.errors().quiet() }},
		"fewer warnings than split":         {out: messageWarning + messageSummary("plan", 0, 0, 0), check: func(r terraformResult) { r.split(2) }, want: "want 2 of them"},
	} {
		t.Run(name, func(t *testing.T) {
			got := errorsOf(func(tb testing.TB) { tt.check(newTerraformResult(tb, []byte(tt.out), !tt.failed)) })
			if (got == "") != (tt.want == "") || !strings.Contains(got, tt.want) {
				t.Errorf("the helper says %q, want %q", got, tt.want)
			}
		})
	}
}

// The same for the values of a plan.
func TestTerraformPlanValues(t *testing.T) {
	type object = map[string]any
	type list = []any
	change := &tfjson.Change{
		Before:       object{"name": "a", "gone": "x", "same": 1, "none": nil, "block": list{object{"k": "v"}}, "whole": "old"},
		After:        object{"name": "b", "gone": nil, "same": 1, "none": nil, "block": list{object{"k": "v"}}},
		AfterUnknown: object{"whole": true, "name": false, "block": list{object{"deep": true}}, "fresh": list{object{"id": true}}, "known": list{object{}}},
		ReplacePaths: list{list{"name"}, list{"block", 0, "k"}},
	}
	all := planned{"name": {"a", "b"}, "gone": {"x", nil}, "whole": {"old", unknownValue},
		"block": {list{object{"k": "v"}}, list{object{"k": "v", "deep": unknownValue}}}, "fresh": {nil, list{object{"id": unknownValue}}}}
	for name, tt := range map[string]struct {
		check func(terraformResult)
		want  string
	}{
		"all":                             {func(r terraformResult) { r.changes("a.b", all) }, ""},
		"one is missing":                  {func(r terraformResult) { r.changes("a.b", planned{"name": {"a", "b"}}) }, "the plan changes"},
		"an unknown address":              {func(r terraformResult) { r.changes("a.c", planned{}) }, "the plan has no a.c"},
		"some":                            {func(r terraformResult) { r.includes("a.b", planned{"name": {"a", "b"}, "same": {}, "none": {}}) }, ""},
		"another value":                   {func(r terraformResult) { r.includes("a.b", planned{"name": {"a", "c"}}) }, "the plan changes name"},
		"one that stays, and it does not": {func(r terraformResult) { r.includes("a.b", planned{"gone": {}}) }, "the plan changes gone"},
		"a wrong name":                    {func(r terraformResult) { r.includes("a.b", planned{"nmae": {}}) }, "a.b has no attribute nmae"},
		"some of an unknown address":      {func(r terraformResult) { r.includes("a.c", planned{}) }, "the plan has no a.c"},
		"a deep unknown is a change": {func(r terraformResult) { r.includes("a.b", planned{"block": {}}) },
			"the plan changes block"},
		"forced by":               {func(r terraformResult) { r.forcedBy("a.b", "name", "block.0.k") }, ""},
		"forced by another one":   {func(r terraformResult) { r.forcedBy("a.b", "gone") }, `want ["gone"]`},
		"forced, unknown address": {func(r terraformResult) { r.forcedBy("a.c") }, "the plan has no a.c"},
		"no plan":                 {func(r terraformResult) { r.plan = nil; r.changes("a.b", planned{}) }, "only a plan that worked"},
		"no drift":                {func(r terraformResult) { r.refresh = true; r.changes("a.b", planned{}) }, "the plan has no a.b"},
	} {
		t.Run(name, func(t *testing.T) {
			got := errorsOf(func(tb testing.TB) {
				plan := &tfjson.Plan{ResourceChanges: []*tfjson.ResourceChange{{Address: "a.b", Change: change}}}
				tt.check(terraformResult{t: tb, plan: func() *tfjson.Plan { return plan }})
			})
			if (got == "") != (tt.want == "") || !strings.Contains(got, tt.want) {
				t.Errorf("the helper says %q, want %q", got, tt.want)
			}
		})
	}
}

// Where a plan shows a secret, and where it has the mark for it.
func TestTerraformShownSecret(t *testing.T) {
	type object = map[string]any
	type list = []any
	for name, tt := range map[string]struct {
		v, marks any
		want     string
	}{
		"marked":                 {object{"pin": "1234567"}, object{"pin": true}, ""},
		"all marked":             {object{"pin": "1234567"}, true, ""},
		"not marked":             {object{"pin": "a 1234567"}, object{}, ".pin "},
		"marked as no secret":    {object{"pin": "1234567"}, object{"pin": false}, ".pin "},
		"a number":               {object{"pin": json.Number("1234567")}, object{}, ".pin "},
		"a marked number":        {object{"pin": json.Number("1234567")}, object{"pin": true}, ""},
		"a key":                  {object{"tags": object{"1234567": "a"}}, object{"tags": object{}}, ".tags, in a key"},
		"a key of a marked map":  {object{"tags": object{"1234567": "a"}}, object{"tags": true}, ""},
		"in a list":              {object{"l": list{"a", object{"pin": "1234567"}}}, object{"l": list{false, object{}}}, ".l[1].pin "},
		"marked in a list":       {object{"l": list{"a", object{"pin": "1234567"}}}, object{"l": list{false, object{"pin": true}}}, ""},
		"fewer marks than items": {object{"l": list{"a", "1234567"}}, object{"l": list{}}, ".l[1] "},
		"another value":          {object{"pin": "7654321", "on": true, "none": nil}, object{}, ""},
	} {
		if got := shownSecret(tt.v, tt.marks, "1234567"); got != tt.want {
			t.Errorf("%s: %q, want %q", name, got, tt.want)
		}
	}
}

// Each of the secrets is looked for in what Terraform says, and one that the JSON writes in another way is refused.
func TestTerraformSaysSecret(t *testing.T) {
	for name, tt := range map[string]struct {
		secrets   []string
		out, want string
	}{
		"none":           {[]string{"1234567", "hunter22"}, "another text", ""},
		"the first":      {[]string{"1234567", "hunter22"}, "a 1234567", "says the secret 1234567"},
		"the last":       {[]string{"1234567", "hunter22"}, `{"a":"hunter22"}`, "says the secret hunter22"},
		"with a quote":   {[]string{"1234567", `a"b`}, "", "in another way"},
		"with a bracket": {[]string{"<abc>"}, "", "in another way"},
	} {
		got := errorsOf(func(tb testing.TB) { terraformCLI{t: tb}.hiding(tt.secrets...).saysNoSecret(tt.out) })
		if (got == "") != (tt.want == "") || !strings.Contains(got, tt.want) {
			t.Errorf("%s: the helper says %q, want %q", name, got, tt.want)
		}
	}
}
