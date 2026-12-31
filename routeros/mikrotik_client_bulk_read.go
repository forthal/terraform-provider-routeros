package routeros

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"sync"
	"time"
)

var (
	// bulkReadAfter is how many items of a menu are read one by one before the menu is read as a whole. RouterOS goes
	// through the whole menu to find one item by its id, so on a hAP ax3 all items take as long as 5 to 6 single
	// ones, whatever the size of the menu. A few resources in a huge menu cost what they do without the option.
	bulkReadAfter = 5
	// bulkReadKeep is how long the items are used. Terraform reads everything within seconds or minutes; a program
	// that keeps the provider running must not get old values.
	bulkReadKeep = time.Minute
)

// bulkReadClient is the client with bulk_read_refresh. It answers the reads of single items by their id from one
// read of their menu. Everything else goes to the router: writes, searches by another field, settings of a menu and
// data sources.
//
// It never answers that an item does not exist, and never fails because of the read of the menu: an item that is not
// in it is read by its id, and so is every item after an error. Only the router's answer to that counts.
//
// The first write ends it: whatever it changes, also in another menu, every later read goes to the router. A refresh
// writes nothing, and in an apply a read follows its write, so reading menus again would take longer.
type bulkReadClient struct {
	Client
	ctx     context.Context
	mu      sync.Mutex
	written bool
	menus   map[string]*bulkReadMenu
}

func (c *bulkReadClient) under() Client { return c.Client }

type bulkReadMenu struct {
	single int  // items read one by one
	failed bool // the menu could not be read as a whole
	list   *bulkReadList
}

// bulkReadList is one read of a menu. rows and until are set before done is closed.
type bulkReadList struct {
	done  chan struct{}
	rows  map[string]MikrotikItem // by id
	until time.Time
}

func newBulkReadClient(ctx context.Context, c Client) *bulkReadClient {
	return &bulkReadClient{Client: c, ctx: ctx, menus: map[string]*bulkReadMenu{}}
}

func (c *bulkReadClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	if isWrite(method, url) {
		c.write()
	} else if id, ok := readsOneItem(method, url, item); ok {
		if items, ok := result.(*[]MikrotikItem); ok {
			if row := c.row(url.Path, id); row != nil {
				*items = append(*items, row)
				return nil
			}
		}
	}
	return c.Client.SendRequest(method, url, item, result)
}

// write ends the use of the menus that were read.
func (c *bulkReadClient) write() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.written, c.menus = true, nil
}

// SendInOrder is for the client with safe_mode under it.
func (c *bulkReadClient) SendInOrder(method crudMethod, url *URL, items []MikrotikItem) (made int, err error) {
	c.write()
	return sendInOrder(c.Client, method, url, items)
}

// isWrite tells whether a request may change something on the router. PrintItems reads with a POST over REST.
func isWrite(method crudMethod, url *URL) bool {
	return method != crudRead && (method != crudPost || !strings.HasSuffix(url.Path, apiMethodName[crudRead]))
}

// readsOneItem returns the id of the item that ReadItems looks for by its id.
func readsOneItem(method crudMethod, url *URL, item MikrotikItem) (id string, ok bool) {
	if method != crudRead || item != nil || len(url.Query) != 1 {
		return "", false
	}
	return strings.CutPrefix(url.Query[0], "?"+Id.String()+"=")
}

// row returns a copy of an item from the read of its menu, which it makes when it is time for it, or nil if the item
// has to be read by its id. Callers that come while the menu is read wait for it.
func (c *bulkReadClient) row(path, id string) MikrotikItem {
	list, read := c.menuList(path)
	if list == nil {
		return nil
	}
	if read {
		c.readMenu(path, list)
	}
	<-list.done

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.written { // since the menu was read, or while it was
		return nil
	}
	return maps.Clone(list.rows[id])
}

// menuList returns the read of a menu, and whether the caller has to make it, or nil if there is none to use.
func (c *bulkReadClient) menuList(path string) (list *bulkReadList, read bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.written {
		return nil, false
	}
	menu := c.menus[path]
	if menu == nil {
		menu = &bulkReadMenu{}
		c.menus[path] = menu
	}
	if menu.list != nil {
		select {
		case <-menu.list.done:
			if time.Now().After(menu.list.until) {
				menu.list = nil
			}
		default:
		}
	}
	switch {
	case menu.failed:
		return nil, false
	case menu.list != nil:
		return menu.list, false
	case menu.single < bulkReadAfter:
		menu.single++
		return nil, false
	}
	menu.list = &bulkReadList{done: make(chan struct{})}
	return menu.list, true
}

// readMenu reads the items of a menu into list. Without the dynamic ones, which Terraform hardly ever manages: a
// router has up to a million of them, as routes of BGP, and leaving them out takes it no longer than finding one item.
func (c *bulkReadClient) readMenu(path string, list *bulkReadList) {
	defer close(list.done)

	start := time.Now()
	items, err := PrintItems(path, []string{"dynamic=true", "#!"}, nil, quietClient{c.Client})
	rows := make(map[string]MikrotikItem, len(items))
	for _, item := range items {
		if id := item[Id.String()]; id != "" { // the settings of a menu have none
			rows[id] = item
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		// One try, so that a menu that takes longer than rest_timeout does not take it again and again.
		if menu := c.menus[path]; menu != nil {
			menu.failed = true
		}
		ColorizedMessage(c.ctx, WARN, fmt.Sprintf("bulk_read_refresh: %s is read item by item, reading it as a whole failed: %v",
			path, err))
		return
	}
	list.rows, list.until = rows, time.Now().Add(bulkReadKeep)
	ColorizedDebug(c.ctx, fmt.Sprintf("bulk_read_refresh: read %d items of %s in %v", len(rows), path, time.Since(start)))
}

// quietClient keeps the reply out of the log: it has items that Terraform does not manage.
type quietClient struct{ Client }

func (c quietClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	url.quiet = true
	return c.Client.SendRequest(method, url, item, result)
}
