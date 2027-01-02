package routeros

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/go-routeros/routeros/v3"
)

type ApiClient struct {
	ctx       context.Context
	HostURL   string
	Username  string
	Password  string
	Transport TransportType
	extra     *ExtraParams
	// timeout of one request (rest_timeout), as for REST
	timeout time.Duration
	// The client runs in sync mode, one request at a time: its async mode
	// registers a request's tag only after sending it, and drops a reply
	// that arrives first, so the request waits forever (go-routeros v3.0.1).
	mu   sync.Mutex
	conn net.Conn // under the client, for the deadline of a request
	// broken is the error that left the connection mid-reply; the next
	// request connects again.
	broken error
	// single: the client does not connect again. Its session has a meaning of its own (safeModeSession).
	single  bool
	useTLS  bool
	tlsConf *tls.Config
	// client is reached only through run, never directly.
	client *routeros.Client
}

var (
	apiMethodName = map[crudMethod]string{
		crudCreate:      "/add",
		crudRead:        "/print",
		crudUpdate:      "/set",
		crudDelete:      "/remove",
		crudPost:        "/set",
		crudImport:      "/import",
		crudSign:        "/sign",
		crudSignViaScep: "/add-scep",
		crudRemove:      "/remove",
		crudRevoke:      "/issued-revoke",
		crudMove:        "/move",
		crudStart:       "/start",
		crudStop:        "/stop",
		crudRun:         "/run",
		crudGenerateKey: "/generate-key",
		crudConnect:     "/connect",
		crudDisconnect:  "/disconnect",
	}
)

func (c *ApiClient) GetExtraParams() *ExtraParams {
	return c.extra
}

func (c *ApiClient) GetTransport() TransportType {
	return c.Transport
}

func (c *ApiClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {

	item = withoutPlaceholder(item)
	// https://help.mikrotik.com/docs/display/ROS/API
	// /interface/vlan/print + '?.id=*39' + '?type=vlan'
	cmd := url.GetApiCmd()
	// The first element is the Path
	cmd[0] += apiMethodName[method]

	// Marshal
	for fieldName, fieldValue := range item {
		cmd = append(cmd, fmt.Sprintf("=%s=%s", fieldName, fieldValue))
	}
	debugBody(c.ctx, "request body:  ", func() string { return strings.Join(maskWords(url.Path, cmd), " ") })

	resp, err := c.run(cmd)
	if err != nil {
		return maskError(url.Path, item, err)
	}

	debugBody(c.ctx, "response body: ", func() string {
		if url.quiet {
			return fmt.Sprintf("%d items", len(resp.Re))
		}
		return maskReply(url.Path, resp)
	})

	if result == nil {
		return nil
	}

	// Unmarshal

	switch r := result.(type) {
	case *MikrotikItem:
		// Only ID returned.
		// !done @ [{`ret` `*7F`}]
		if len(resp.Re) == 0 {
			for k, v := range resp.Done.Map {
				(*r)[k] = v
			}
			break
		}

		// Fill in only one item.
		for k, v := range resp.Re[0].Map {
			(*r)[k] = v
		}
	case *[]MikrotikItem:
		// !re
		for _, sentence := range resp.Re {
			m := MikrotikItem{}
			for k, v := range sentence.Map {
				m[k] = v
			}
			*r = append(*r, m)
		}

		// A print that answers with one value instead of rows ('count-only')
		// sends it in !done: !done @ [{`ret` `7`}]. REST answers {"ret":"7"},
		// which it turns into one row, so this does the same. A print with no
		// rows ends with an empty !done and gives no row.
		if len(resp.Re) == 0 && resp.Done != nil && len(resp.Done.Map) > 0 {
			m := MikrotikItem{}
			for k, v := range resp.Done.Map {
				m[k] = v
			}
			*r = append(*r, m)
		}
	default:
		panic("[SendRequest] type " + reflect.TypeOf(result).String() + " is not supported for API response unmarshaling.")
	}

	return nil
}

// connect dials the router and logs in.
func (c *ApiClient) connect() error {
	client, conn, err := dialAPI(c.HostURL, c.Username, c.Password, c.useTLS, c.tlsConf, c.timeout)
	if err != nil {
		return err
	}
	c.client, c.conn = client, conn
	return nil
}

// run sends one request and reads its reply. A request the router does not
// answer within timeout fails, as over REST. An error other than one the
// router reports (!trap) can leave part of the reply unread, so the next
// request opens a new connection.
func (c *ApiClient) run(cmd []string) (*routeros.Reply, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.broken != nil && c.single {
		return nil, fmt.Errorf("the connection has ended: %w", c.broken)
	}
	if c.broken != nil {
		c.client.Close()
		if err := c.connect(); err != nil {
			return nil, fmt.Errorf("reconnecting to the API after %v: %w", c.broken, err)
		}
		c.broken = nil
	}
	if c.conn != nil && c.timeout > 0 {
		if err := c.conn.SetDeadline(time.Now().Add(c.timeout)); err != nil {
			return nil, err
		}
		defer c.conn.SetDeadline(time.Time{})
	}
	resp, err := c.client.RunArgs(cmd)
	var deviceErr *routeros.DeviceError
	if err != nil && !errors.As(err, &deviceErr) {
		c.broken = err
	}
	return resp, err
}

// Close closes the connection to the router.
func (c *ApiClient) Close() error {
	return c.client.Close()
}
