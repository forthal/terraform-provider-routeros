package routeros

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// A service of RouterOS can hang: that of DHCPv6 answered nothing for up to a minute after a change of a binding, and held
// up the requests to other menus, too. The test of the resource then ends at the first request without an answer, says
// which one it is, and leaves the router as the next test needs it.

var (
	lifecycleTimeout = 30 * time.Second // for one request
	hangEnds         = 3 * time.Minute  // for the router to answer again
	hangPause        = 2 * time.Second
)

// hangWatch sees the requests of the provider in one test.
type hangWatch struct {
	mu      sync.Mutex
	menu    string       // of the resource
	hung    string       // the first request without an answer
	path    string       // where it was to add an item
	sent    MikrotikItem // and which one
	created [][2]string  // the menu and the ID of each new item
}

// hangClient is the client of the provider in such a test.
type hangClient struct {
	Client
	watch *hangWatch
}

func (c hangClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result any) error {
	c.watch.mu.Lock()
	hung := c.watch.hung
	c.watch.mu.Unlock()
	if hung != "" {
		return fmt.Errorf("not sent, as RouterOS did not answer %s", hung)
	}
	err := c.Client.SendRequest(method, url, item, result)
	c.watch.mu.Lock()
	defer c.watch.mu.Unlock()
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() && c.watch.hung == "" {
		c.watch.hung = strings.TrimSpace(restMethodName[method] + " " + url.Path)
		if method == crudCreate {
			c.watch.path, c.watch.sent = url.Path, item
		}
	}
	if created, ok := result.(*MikrotikItem); ok && err == nil && method == crudCreate {
		for _, field := range []string{"ret", ".id"} {
			if id := (*created)[field]; id != "" {
				c.watch.created = append(c.watch.created, [2]string{url.Path, id})
				break
			}
		}
	}
	return err
}

// watchHangs has the provider of a test wait less for an answer, and only for one. The clean-up that it registers has to
// run before the others that talk to the router: call it after them.
func watchHangs(t *testing.T, menu string) (watched func(p *schema.Provider) *schema.Provider) {
	watch := &hangWatch{menu: menu}
	t.Cleanup(func() { watch.afterHang(t) })
	return func(p *schema.Provider) *schema.Provider {
		before := p.ConfigureContextFunc
		t.Cleanup(func() { p.ConfigureContextFunc = before })
		p.ConfigureContextFunc = func(ctx context.Context, d *schema.ResourceData) (any, diag.Diagnostics) {
			if err := d.Set("rest_timeout", int(lifecycleTimeout.Seconds())); err != nil {
				return nil, diag.FromErr(err)
			}
			meta, diags := NewClient(ctx, d)
			switch c := meta.(type) {
			case *bulkReadClient:
				c.Client = hangClient{c.Client, watch}
			case Client:
				meta = hangClient{c, watch}
			}
			return meta, diags
		}
		return p
	}
}

// afterHang names the request, waits until the menu answers again, and removes what the test has added.
func (w *hangWatch) afterHang(t *testing.T) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.hung == "" {
		return
	}
	t.Errorf("RouterOS has not answered %s within %s: the test ended there", w.hung, lifecycleTimeout)
	var c Client
	items := &[]MikrotikItem{}
	for start := time.Now(); ; {
		client, closeClient, err := testRouterClientWith(map[string]any{"rest_timeout": 5})
		if err == nil {
			if _, err = ReadItems(nil, w.menu, client); err == nil && w.path != "" {
				items, err = ReadItems(nil, w.path, client)
			}
			if err == nil {
				t.Logf("it answers again after another %s", time.Since(start).Round(time.Second))
				c = client
				defer closeClient()
				break
			}
			closeClient()
		}
		if time.Since(start) > hangEnds {
			t.Errorf("and it does not answer after another %s, so nothing was cleaned up: %v", hangEnds, err)
			return
		}
		time.Sleep(hangPause)
	}
	// The request without an answer can have added the item, too: one with a name or a comment of the test.
	for _, item := range *items {
		if slices.ContainsFunc([]string{KeyName, KeyComment}, func(field string) bool {
			return strings.HasPrefix(w.sent[field], "lifecycle") && item[field] == w.sent[field]
		}) {
			w.created = append(w.created, [2]string{w.path, item[".id"]})
		}
	}
	slices.Reverse(w.created)
	for i, item := range w.created {
		if slices.Contains(w.created[:i], item) {
			continue
		}
		id := &ItemId{Id, item[1]}
		found, err := ReadItems(id, item[0], c)
		if err == nil && len(*found) == 0 {
			continue // The test has removed it.
		}
		if err == nil {
			err = DeleteItem(id, item[0], c)
		}
		if err != nil {
			t.Errorf("the item %s of %s is left on the router: %v", item[1], item[0], err)
			continue
		}
		t.Logf("removed %s of %s, which the test had added", item[1], item[0])
	}
}
