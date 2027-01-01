package routeros

import (
	"context"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// RouterOS does not finish the removal of a broker without a connection that was refused before it.
func TestDeleteMqttBroker(t *testing.T) {
	r := ResourceIotMqttBrokers()
	const away, stay = " address=127.0.0.1 port=9 ssl=no", " auto-connect=no"
	for _, tt := range []struct {
		name      string
		transport TransportType
		item      MikrotikItem
		refuse    string
		want      []string
		fails     bool
	}{
		{"never connected", TransportAPI, MikrotikItem{"name": "a"}, "connect",
			[]string{"set /iot/mqtt/brokers" + stay, "set /iot/mqtt/brokers" + away, "connect /iot/mqtt broker=a", "remove /iot/mqtt/brokers"}, false},
		{"connected", TransportAPI, MikrotikItem{"name": "a", "connected": "true"}, "connect",
			[]string{"set /iot/mqtt/brokers" + stay, "disconnect /iot/mqtt broker=a", "set /iot/mqtt/brokers" + away, "connect /iot/mqtt broker=a", "remove /iot/mqtt/brokers"}, false},
		{"over REST", TransportREST, MikrotikItem{"name": "a", "connected": "true"}, "connect",
			[]string{"set /iot/mqtt/brokers/*1" + stay, "disconnect /iot/mqtt/disconnect broker=a", "set /iot/mqtt/brokers/*1" + away, "connect /iot/mqtt/connect broker=a", "remove /iot/mqtt/brokers/*1"}, false},
		{"not disconnected", TransportAPI, MikrotikItem{"name": "a", "connected": "true"}, "disconnect",
			[]string{"set /iot/mqtt/brokers" + stay, "disconnect /iot/mqtt broker=a"}, true},
	} {
		tt.item[".id"] = "*1"
		c := &removalClient{transport: tt.transport, item: tt.item, refuse: tt.refuse}
		d := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{"name": "a", "address": "192.0.2.1"})
		d.SetId("*1")
		diags := r.DeleteContext(context.Background(), d, c)
		if diags.HasError() != tt.fails || !slices.Equal(c.did, tt.want) {
			t.Errorf("%s: did %q, says %v, want %q", tt.name, c.did, diags, tt.want)
		}
	}
}

// RouterOS shows "Will message enabled", which is no argument, and strict tests take a field without an attribute for a mistake.
func TestMqttBrokerWillMessageEnabled(t *testing.T) {
	r := ResourceIotMqttBrokers()
	d := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{})
	item := MikrotikItem{".id": "*1", "name": "a", "address": "192.0.2.1", "Will message enabled": "true", "will-message": "gone"}
	if diags := MikrotikResourceDataToTerraform(item, r.Schema, d); len(diags) > 0 || d.Get("will_message") != "gone" {
		t.Errorf("%v, will_message = %q", diags, d.Get("will_message"))
	}
}
