package routeros

import (
	"errors"
	"testing"
)

// What nobody has measured: what the settings show when the bridge that they name is removed,
// and which disk they take, on a router whose only spare disk is in its memory.
func TestAccAppSettingsQuestions(t *testing.T) {
	testRequireCHR(t, "it changes the disk and the bridge of the apps")
	const path = "/app/settings"
	testWithClients(t, func(t *testing.T, c Client) {
		url := path
		if c.GetTransport() == TransportREST {
			url += "/set"
		}
		set := func(field, value string) error {
			return c.SendRequest(crudPost, &URL{Path: url}, MikrotikItem{field: value}, nil)
		}
		shows := func(t *testing.T, field string) string {
			t.Helper()
			item, err := testReadItem(path, nil)
			if err != nil {
				t.Fatal(err)
			}
			if v, ok := item[field]; ok {
				return v
			}
			return "nothing"
		}
		// add adds an item, and removes it at the end if it is still there.
		add := func(t *testing.T, path string, item MikrotikItem) (*ItemId, error) {
			t.Helper()
			res, err := CreateItem(t.Context(), item, path, c)
			if err != nil {
				return nil, err
			}
			id := &ItemId{Id, res.GetID(Id)}
			t.Cleanup(func() {
				if items, err := ReadItems(id, path, c); errors.Is(err, errorNoLongerExists) || err == nil && len(*items) == 0 {
					return
				}
				if err := DeleteItem(id, path, c); err != nil {
					t.Errorf("removing %s: %v", path, err)
				}
			})
			return id, nil
		}

		t.Run("bridge in use", func(t *testing.T) {
			id, err := add(t, "/interface/bridge", MikrotikItem{"name": "t068-used"})
			if err != nil {
				t.Fatal(err)
			}
			testRestoreItem(t, path, nil, "!lan-bridge")
			if err := set("lan-bridge", "t068-used"); err != nil {
				t.Fatal(err)
			}
			was := shows(t, "lan-bridge")
			err = DeleteItem(id, "/interface/bridge", c)
			testAnswer(t, "lan-bridge shows %q; removing the bridge: %v; then it shows %q", was, err, shows(t, "lan-bridge"))
		})
		t.Run("disk", func(t *testing.T) {
			if _, err := add(t, "/disk", MikrotikItem{"type": "tmpfs", "tmpfs-max-size": "67108864", "slot": "t068"}); err != nil {
				testAnswer(t, "no disk in the memory: %v", err)
				return
			}
			testRestoreItem(t, path, nil, "disk")
			was := shows(t, "disk")
			setErr := set("disk", "t068")
			with := shows(t, "disk")
			clearErr := set("disk", "none")
			testAnswer(t, "disk shows %q; written: %v, then it shows %q; none: %v, then it shows %q", was, setErr, with, clearErr, shows(t, "disk"))
		})
	})
}
