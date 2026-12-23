package routeros

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Temporary: logs what RouterOS 7.26 makes of the old fields of a User Manager
// group. It fails on purpose, as only the output of a failed test is shown.
func TestAccMeasureUserManagerGroup(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("needs a router")
	}
	testRequireTestRouter(t)
	if !testCheckMinVersion(t, "7.26") && os.Getenv("MEASURE") == "" {
		t.Skip("needs 7.26")
	}
	const path = "/user-manager/user/group"
	testSetTransportEnv(t, "REST")
	base := strings.TrimSuffix(os.Getenv("ROS_HOSTURL"), "/") + "/rest"
	client := &http.Client{Timeout: 30 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	call := func(method, url string, body MikrotikItem) string {
		var b []byte
		if body != nil {
			b, _ = json.Marshal(body)
		}
		req, err := http.NewRequest(method, base+url, bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		req.SetBasicAuth(os.Getenv("ROS_USERNAME"), os.Getenv("ROS_PASSWORD"))
		req.Header.Set("Content-Type", "application/json")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out bytes.Buffer
		_, _ = out.ReadFrom(res.Body)
		return strings.TrimSpace(out.String())
	}
	const allInner, allOuter = "ttls-pap,ttls-chap,ttls-mschap1,ttls-mschap2,peap-mschap2",
		"pap,chap,mschap1,mschap2,eap-tls,eap-ttls,eap-peap,eap-mschap2"
	short := func(s string) string {
		return strings.NewReplacer(allInner, "ALLIN", allOuter, "ALLOUT", strings.ReplaceAll(allInner, ",", ";"), "ALLIN",
			strings.ReplaceAll(allOuter, ",", ";"), "ALLOUT", "allowed-auth-methods", "AAM", "offered-eap-methods", "OEM", "inner-auths", "INNER",
			"outer-auths", "OUTER", `"attributes":"",`, "", `"attributes":[],`, "", `"default":"false",`, "", `"default-name":"",`, "",
			`"name":"t035m"`, "").Replace(s)
	}
	show := func(what string) {
		item := call("GET", path+"?name=t035m", nil)
		export := call("POST", "/execute", MikrotikItem{"as-string": "", "script": `:put ("i=" . [:tostr [` + path + `/get [find name=t035m] inner-auths]] . ` +
			`" o=" . [:tostr [` + path + `/get [find name=t035m] outer-auths]]); ` + path + `/export terse where name=t035m`})
		var ret struct{ Ret string }
		_ = json.Unmarshal([]byte(export), &ret)
		var lines []string
		for _, line := range strings.Split(ret.Ret, "\r\n") {
			if line = strings.TrimSpace(line); line != "" && line[0] != '#' {
				lines = append(lines, strings.TrimPrefix(line, "/user-manager user group add "))
			}
		}
		export = strings.Join(lines, " | ")
		t.Errorf("%s -> %s || %s", what, short(item), short(export))
	}
	remove := func() {
		call("POST", "/execute", MikrotikItem{"as-string": "", "script": path + "/remove [find name=t035m]"})
	}
	t.Cleanup(remove)

	t.Errorf("groups: %s", short(call("GET", path, nil)))
	for _, item := range []MikrotikItem{
		{},
		{"inner-auths": "ttls-pap", "outer-auths": "eap-ttls"},
		{"inner-auths": allInner, "outer-auths": allOuter},
		{"outer-auths": "pap,chap"},
		{"outer-auths": "eap-tls,eap-mschap2"},
		{"outer-auths": "eap-ttls"},
		{"inner-auths": "ttls-chap"},
		{"inner-auths": "peap-mschap2", "outer-auths": "eap-peap"},
		{"allowed-auth-methods": "eap-ttls-pap,pap,pap", "offered-eap-methods": "ttls,tls,ttls"},
		{"allowed-auth-methods": "eap-ttls-pap"},
		{"offered-eap-methods": "ttls"},
		{"allowed-auth-methods": "pap", "outer-auths": "chap"},
	} {
		what, _ := json.Marshal(item)
		item["name"] = "t035m"
		if res := call("PUT", path, item); strings.Contains(res, `"error"`) {
			t.Errorf("add %s -> %s", short(string(what)), res)
		} else {
			show("add " + short(string(what)))
		}
		remove()
	}
	var item struct {
		ID string `json:".id"`
	}
	_ = json.Unmarshal([]byte(call("PUT", path, MikrotikItem{"name": "t035m", "allowed-auth-methods": "pap", "offered-eap-methods": "tls"})), &item)
	for _, change := range []MikrotikItem{
		{"outer-auths": "chap,eap-ttls"}, {"inner-auths": "ttls-chap"}, {"outer-auths": ""}, {"inner-auths": ""},
		{"!allowed-auth-methods": ""}, {"allowed-auth-methods": ""}, {"offered-eap-methods": ""}, {"comment": "c"},
	} {
		what, _ := json.Marshal(change)
		if res := call("PATCH", path+"/"+item.ID, change); strings.Contains(res, `"error"`) {
			t.Errorf("set %s -> %s", short(string(what)), res)
		} else {
			show("set " + short(string(what)))
		}
	}
	remove()

	testSetTransportEnv(t, "API")
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	defer closeClient()
	res, err := CreateItem(context.Background(), MikrotikItem{"name": "t035m", "inner-auths": "ttls-pap", "outer-auths": "eap-ttls,pap"}, path, c)
	t.Errorf("API add: %v %v", res, err)
	show("API")
}
