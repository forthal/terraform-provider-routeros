package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// deleteMqttBroker removes a broker after a connection that is refused.
//
// RouterOS does not finish the removal of one that it has never tried to connect to, or whose address does not answer
// (7.24.8, 7.25.3 and 7.26rc4): action timed out, or no answer at all, and then /iot/mqtt/brokers does not answer any more
// until the router starts again. After a connection that was refused the removal works. So the broker first gets an address
// where nothing listens, the port 9 of the router itself, and the router tries to connect there. That is how it went on all
// three releases, with a broker that was never connected, one whose address was silent, and one that was connected.
func deleteMqttBroker(s map[string]*schema.Schema) schema.DeleteContextFunc {
	path := s[MetaResourcePath].Default.(string)
	return removeAfter(s, func(id *ItemId, c Client) error {
		items, err := ReadItems(id, path, c)
		if err != nil {
			return err
		}
		if len(*items) == 0 {
			return errorNoLongerExists
		}
		broker := MikrotikItem{"broker": (*items)[0]["name"]}
		if BoolFromMikrotikJSON((*items)[0]["connected"]) {
			if err := mqttCommand(crudDisconnect, broker, c); err != nil {
				return err
			}
		}
		if _, err := UpdateItem(id, path, MikrotikItem{"address": "127.0.0.1", "port": "9", "ssl": "no", "auto-connect": "no"}, c); err != nil {
			return err
		}
		// This has to fail: failure: Connection failed.
		_ = mqttCommand(crudConnect, broker, c)
		return nil
	})
}

// mqttCommand runs /iot/mqtt/connect or /iot/mqtt/disconnect.
func mqttCommand(command crudMethod, broker MikrotikItem, c Client) error {
	path := "/iot/mqtt"
	if c.GetTransport() == TransportREST {
		path += apiMethodName[command]
	}
	return c.SendRequest(command, &URL{Path: path}, broker, nil)
}
