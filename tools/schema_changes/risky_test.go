package main

import (
	"context"
	"regexp"
	"strings"
	"testing"
)

// Every field of the list is in a dump: a typo would leave it open.
func TestRiskyFields(t *testing.T) {
	dumps, err := loadSyntaxDumps("syntax")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range riskyFields {
		if r.why == "" {
			t.Errorf("%s %s: no reason", r.menu, r.attribute)
		}
		menus := regexp.MustCompile(r.menu)
		found := false
		for _, dump := range dumps {
			for key := range dump {
				menu, arg, _ := strings.Cut(key, " ")
				found = found || snake(arg) == r.attribute && menus.MatchString(menu)
			}
		}
		if !found {
			t.Errorf("no dump has %s %s", r.menu, r.attribute)
		}
	}
}

// The probe does not write them, with an own part or without.
func TestRiskyRouter(t *testing.T) {
	const menu = "/system/watchdog"
	for name, own := range map[string]map[string]map[string]ownCareful{
		"without an own part":       nil,
		"with one of another field": {menu: {"ping_timeout": {Only: []string{"1m"}, Why: "."}}},
	} {
		t.Run(name, func(t *testing.T) {
			careful, err := allCareful(own, []string{menu, "/system/health/settings", "/ip/firewall/filter", "/ip/dns"})
			if err != nil {
				t.Fatal(err)
			}
			f := &clearRouter{settings: map[string]string{"watch-address": "none"}}
			c := &carefulRouter{probeRouter: f, careful: careful}
			for sentence, ok := range map[string]bool{
				menu + "/set =watch-address=127.0.0.1":                    true,
				menu + "/set =watch-address=192.0.2.1":                    false,
				"/system/health/settings/set =cpu-overtemp-threshold=100": false,
				"/ip/firewall/filter/add =chain=input =disabled=no":       false,
				"/ip/firewall/filter/add =chain=input":                    false,
			} {
				_, _, err := c.run(context.Background(), strings.Fields(sentence)...)
				if refused := err != nil && strings.Contains(err.Error(), "the probe does not write"); refused == ok {
					t.Errorf("%s: %v", sentence, err)
				}
			}
			if len(careful["/ip/dns"]) > 0 {
				t.Error("nothing is risky in /ip/dns")
			}
		})
	}
	_, err := allCareful(map[string]map[string]ownCareful{menu: {"watch_address": {Only: []string{"none", "192.0.2.1"}, Why: "."}}}, nil)
	if err == nil || !strings.Contains(err.Error(), "not 192.0.2.1") {
		t.Errorf("an own part that allows more: %v", err)
	}
}
