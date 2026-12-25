package routeros

import (
	"bufio"
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/go-routeros/routeros/v3/proto"
	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	tfstate "github.com/hashicorp/terraform-plugin-testing/terraform"
)

// errCutOff makes signRouter close the connection instead of an answer.
var errCutOff = errors.New("cut off")

const neverSigned = 1 << 30

// signRouter is /certificate of a router that answers a sign before the certificate is signed. As on RouterOS,
// the certificate gets its fingerprint with the signature, and until then nothing takes it as a CA. It answers over
// REST and over the API.
type signRouter struct {
	mu          sync.Mutex
	certs       map[string]MikrotikItem
	last        int
	reads       map[string]int     // of a certificate since its sign
	signedAt    int                // the read that finds it signed, 0 for a sign that answers when it is done
	readErrors  map[int]error      // the answer to such a read
	gone        bool               // no read after the sign gets an answer
	signTakes   time.Duration      // before the answer to a sign
	signErr     error              // the answer to a sign that the router carries out all the same
	signFor     time.Duration      // how long it signs after the answer
	busy        error              // the answer to a read while it signs
	hang        time.Duration      // before the answer to a read while it signs
	busyAfter   int                // how many reads after the one that finds it signed get the answer busy
	onSet       func()             // called for each change of the certificate, before the answer
	vanish      bool               // the router is gone after the sign
	stop        func()             // closes its port and connections
	done        time.Time          // the end of signFor
	goneRevoked bool               // another client removes the CA with a certificate that is revoked
	refuse      map[string][]error // the answers to the next commands of a kind, which it does not carry out
	log         []string           // the writes
}

// run carries out a command as the API writes it, such as /certificate/print.
func (r *signRouter) run(command string, args MikrotikItem, query map[string]string) (rows []MikrotikItem, err error) {
	if strings.HasSuffix(command, "/sign") {
		time.Sleep(r.signTakes)
	}
	if r.hang > 0 && strings.HasSuffix(command, "/print") {
		r.mu.Lock()
		signing := time.Now().Before(r.done)
		r.mu.Unlock()
		if signing {
			time.Sleep(r.hang)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	menu, command, _ := strings.Cut(strings.TrimPrefix(command, "/"), "/")
	if menu == "system" {
		return []MikrotikItem{{"version": "7.25.3 (stable)"}}, nil
	}
	if menu != "certificate" {
		return nil, fmt.Errorf("no such command: %s", menu)
	}
	if command != "print" {
		r.log = append(r.log, command)
	}
	if errs := r.refuse[command]; len(errs) > 0 {
		r.refuse[command] = errs[1:]
		if errs[0] != nil {
			return nil, errs[0]
		}
	}
	switch command {
	case "print":
		for id, cert := range r.certs {
			if q, ok := query[".id"]; ok && q != id {
				continue
			}
			if q, ok := query["name"]; ok && q != cert["name"] {
				continue
			}
			if n, ok := r.reads[id]; ok && cert["fingerprint"] == "" {
				r.reads[id] = n + 1
				if r.gone {
					return nil, errCutOff
				}
				if err := r.readErrors[n+1]; err != nil {
					return nil, err
				}
				if signing := time.Now().Before(r.done); signing && r.busy != nil {
					return nil, r.busy
				} else if !signing && n+1 >= r.signedAt {
					cert["fingerprint"] = "f" + id[1:]
				}
			} else if ok && r.busyAfter > 0 { // another one is being signed
				r.busyAfter--
				return nil, r.busy
			}
			row := maps.Clone(cert)
			if args[".proplist"] != "" && row["revoked"] != "" {
				row["revoked"] = "2026-12-25 09:56:52" // as RouterOS shows it then
			}
			if list := args[".proplist"]; list != "" { // only these fields
				fields := strings.Split(list, ",")
				maps.DeleteFunc(row, func(k, _ string) bool { return !slices.Contains(fields, k) })
			}
			rows = append(rows, row)
		}
		return rows, nil
	case "add":
		for _, cert := range r.certs {
			if cert["name"] == args["name"] {
				return nil, errors.New("failure: Name exists, please choose another!")
			}
		}
		r.last++
		id := fmt.Sprintf("*%d", r.last)
		cert := maps.Clone(args)
		cert[".id"] = id
		r.certs[id] = cert
		return []MikrotikItem{maps.Clone(cert)}, nil
	case "set": // REST has the id in the path
		if r.onSet != nil {
			r.onSet()
		}
		cert, ok := r.certs[args[".id"]]
		if !ok {
			return nil, errors.New("no such item")
		}
		if _, signing := r.reads[args[".id"]]; signing && cert["fingerprint"] == "" {
			return nil, errors.New("failure: Template being used!")
		}
		for id, other := range r.certs {
			if id != args[".id"] && other["name"] == args["name"] {
				return nil, errors.New("failure: Name exists, please choose another!")
			}
		}
		maps.Copy(cert, args)
		return []MikrotikItem{maps.Clone(cert)}, nil
	case "sign":
		cert, ok := r.certs[args["number"]]
		if !ok {
			return nil, errors.New("no such item")
		}
		if ca := args["ca"]; ca != "" {
			found := false
			for _, c := range r.certs {
				found = found || c["name"] == ca && c["fingerprint"] != ""
			}
			if !found {
				return nil, errors.New("input does not match any value of ca")
			}
			cert["ca"] = ca
		}
		r.reads[cert[".id"]] = 0
		r.done = time.Now().Add(r.signFor)
		if r.vanish {
			go r.stop()
		}
		if r.signedAt == 0 && r.signFor == 0 {
			cert["fingerprint"] = "f" + cert[".id"][1:]
		}
		cert["serial-number"] = "5E" + cert[".id"][1:]
		return nil, r.signErr
	case "add-scep":
		for _, cert := range r.certs {
			if cert["name"] == args["template"] {
				cert["scep-url"], cert["status"] = args["scep-url"], "requesting-ca-capabilities"
				return nil, nil
			}
		}
		return nil, errors.New("no such item")
	case "issued-revoke": // it stays on the router
		cert, ok := r.certs[args["numbers"]]
		if !ok {
			return nil, errors.New("no such item")
		}
		if cert["ca"] == "" {
			return nil, errors.New("failure: Not an issued certificate!")
		}
		if r.goneRevoked {
			delete(r.certs, args["numbers"])
		} else if cert["keep"] == "" {
			cert["revoked"] = "true"
		}
		return nil, nil
	case "remove": // a CA with the certificates it issued
		ca, ok := r.certs[args["numbers"]]
		if !ok {
			return nil, errors.New("no such item")
		}
		delete(r.certs, args["numbers"])
		maps.DeleteFunc(r.certs, func(_ string, cert MikrotikItem) bool { return cert["ca"] != "" && cert["ca"] == ca["name"] })
		return nil, nil
	}
	return nil, fmt.Errorf("no such command: %s", command)
}

func (r *signRouter) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	command, args, query := strings.TrimPrefix(req.URL.Path, "/rest"), MikrotikItem{}, map[string]string{}
	switch req.Method {
	case http.MethodGet:
		command += "/print"
		for k := range req.URL.Query() {
			query[k] = req.URL.Query().Get(k)
		}
	case http.MethodPut:
		command += "/add"
	case http.MethodPatch: // /certificate/*1
		menu, id, _ := strings.Cut(strings.TrimPrefix(command, "/"), "/")
		command, args[".id"] = "/"+menu+"/set", id
	}
	if req.Method != http.MethodGet {
		if err := json.NewDecoder(req.Body).Decode(&args); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	rows, err := r.run(command, args, query)
	if errors.Is(err, errCutOff) {
		panic(http.ErrAbortHandler)
	}
	w.Header().Set("Content-Type", "application/json")
	var reply any = rows
	switch {
	case err != nil:
		w.WriteHeader(http.StatusBadRequest)
		reply = map[string]any{"error": http.StatusBadRequest, "message": "Bad Request", "detail": err.Error()}
	case rows == nil:
		reply = []MikrotikItem{}
	case req.Method == http.MethodPut, req.Method == http.MethodPatch:
		reply = rows[0]
	}
	_ = json.NewEncoder(w).Encode(reply)
}

func (r *signRouter) serveAPI(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	in, out := bufio.NewReader(conn), proto.NewWriter(conn)
	send := func(word string, values MikrotikItem) {
		out.BeginSentence()
		out.WriteWord(word)
		for k, v := range values {
			out.WriteWord("=" + k + "=" + v)
		}
		_ = out.EndSentence()
	}
	for {
		words, err := readAPISentence(in)
		if err != nil {
			return
		}
		if words[0] == "/login" {
			send("!done", nil)
			continue
		}
		args, query := MikrotikItem{}, map[string]string{}
		for _, word := range words[1:] {
			k, v, _ := strings.Cut(word[1:], "=")
			if word[0] == '?' {
				query[k] = v
			} else {
				args[k] = v
			}
		}
		rows, err := r.run(words[0], args, query)
		switch {
		case errors.Is(err, errCutOff):
			return
		case err != nil:
			send("!trap", MikrotikItem{"message": err.Error()})
			send("!done", nil)
		case strings.HasSuffix(words[0], "/add"):
			send("!done", MikrotikItem{"ret": rows[0][".id"]})
		case strings.HasSuffix(words[0], "/set"):
			send("!done", nil)
		default:
			for _, row := range rows {
				send("!re", row)
			}
			send("!done", nil)
		}
	}
}

// readAPISentence reads what a client sends. The reader of the library takes only what a router sends, without the
// words of a query.
func readAPISentence(in *bufio.Reader) (words []string, err error) {
	for {
		length, err := in.ReadByte()
		if err != nil {
			return nil, err
		}
		n := int(length)
		if n >= 0x80 { // two bytes, enough for these tests
			low, err := in.ReadByte()
			if err != nil {
				return nil, err
			}
			n = (n&0x3f)<<8 | int(low)
		}
		if n == 0 {
			if len(words) == 0 {
				continue
			}
			return words, nil
		}
		word := make([]byte, n)
		if _, err := io.ReadFull(in, word); err != nil {
			return nil, err
		}
		words = append(words, string(word))
	}
}

// start serves the router over the transport and has the provider use it.
func (r *signRouter) start(t *testing.T, transport TransportType) {
	r.certs, r.reads = map[string]MikrotikItem{}, map[string]int{}
	// The settings of a test router must not get to this one.
	for _, v := range os.Environ() {
		if name, _, _ := strings.Cut(v, "="); strings.HasPrefix(name, "ROS_") || strings.HasPrefix(name, "MIKROTIK_") {
			t.Setenv(name, "") // restored after the test
			_ = os.Unsetenv(name)
		}
	}
	setTestRouterOSVersion(t, "7.25.3")
	t.Setenv("ROS_USERNAME", "u")
	t.Setenv("ROS_PASSWORD", "p")
	t.Setenv("ROS_INSECURE", "true")
	if transport == TransportREST {
		server := httptest.NewTLSServer(r)
		t.Cleanup(server.Close)
		// On a connection that was used before, net/http sends a GET again by itself.
		server.Config.SetKeepAlivesEnabled(false)
		t.Setenv("ROS_HOSTURL", server.URL)
		r.stop = func() { _ = server.Listener.Close(); server.CloseClientConnections() }
		return
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	t.Setenv("ROS_HOSTURL", "api://"+l.Addr().String())
	var mu sync.Mutex
	var conns []net.Conn
	r.stop = func() {
		_ = l.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, conn := range conns {
			_ = conn.Close()
		}
	}
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, conn)
			mu.Unlock()
			go r.serveAPI(conn)
		}
	}()
}

func (r *signRouter) writes() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.log, " ")
}

// A certificate that another one uses, on a router that signs it a few reads after its answer.
func TestCertificateSignTerraform(t *testing.T) {
	if _, err := exec.LookPath("terraform"); err != nil {
		t.Skip("needs terraform")
	}
	config := func(timeouts string) string {
		return providerConfig + fmt.Sprintf(`
resource "routeros_system_certificate" "ca" {
  name        = "ca"
  common_name = "ca.example"
  sign {}
  %s
}

resource "routeros_system_certificate" "web" {
  name        = "web"
  common_name = "web.example"
  sign {
    ca = routeros_system_certificate.ca.name
  }
}
`, timeouts)
	}
	signed := resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttrSet("routeros_system_certificate.ca", "fingerprint"),
		resource.TestCheckResourceAttrSet("routeros_system_certificate.web", "fingerprint"),
	)
	for name, transport := range testTransports {
		t.Run("signed late/"+name, func(t *testing.T) {
			r := &signRouter{signedAt: 2}
			r.start(t, transport)
			resource.UnitTest(t, resource.TestCase{ProtoV5ProviderFactories: testAccProviderFactories, Steps: []resource.TestStep{
				{Config: config(""), Check: signed},
			}})
		})
	}
	// The certificate that was never signed stays in the state, and the next apply replaces it.
	for name, transport := range testTransports {
		t.Run("never signed/"+name, func(t *testing.T) {
			r := &signRouter{signedAt: neverSigned}
			r.start(t, transport)
			short := config(`timeouts { create = "1s" }`)
			resource.UnitTest(t, resource.TestCase{ProtoV5ProviderFactories: testAccProviderFactories, Steps: []resource.TestStep{
				{Config: short, ExpectError: regexp.MustCompile(`"ca"\s+\(id\s+\*1\)\s+is\s+on\s+the\s+router`)},
				{
					PreConfig: func() { r.signedAt = 0 },
					Config:    short,
					Check: resource.ComposeTestCheckFunc(signed, func(*tfstate.State) error {
						if got, want := r.writes(), "add sign remove add sign add sign"; got != want {
							return fmt.Errorf("writes %q, want %q", got, want)
						}
						return nil
					}),
				},
			}})
		})
	}
	// A destroy removes it, too.
	t.Run("never signed, destroy", func(t *testing.T) {
		r := &signRouter{signedAt: neverSigned}
		r.start(t, TransportREST)
		resource.UnitTest(t, resource.TestCase{ProtoV5ProviderFactories: testAccProviderFactories, Steps: []resource.TestStep{
			{Config: config(`timeouts { create = "1s" }`), ExpectError: regexp.MustCompile(`has\s+not\s+signed\s+it`)},
		}})
		if got, want := r.writes(), "add sign remove"; got != want {
			t.Errorf("writes %q, want %q", got, want)
		}
	})
}

func TestCertificateSignWaits(t *testing.T) {
	lost, settle := signLostTime, settleTime
	t.Cleanup(func() { signLostTime, settleTime = lost, settle })
	signLostTime, settleTime = time.Second, time.Second
	for _, tt := range []struct {
		name         string
		router       *signRouter
		scep         bool
		interrupt    bool
		remove       bool          // another client removes the certificate during the wait
		gone         bool          // the wait ends soon after signLostTime
		request      time.Duration // how long a request may take, the default of the provider if 0
		atLeast      time.Duration // the wait takes
		writes       string        // to the router, not checked if ""
		create       time.Duration // the create timeout, a minute if 0
		want         string        // of the error, "" for none
		detail       string        // part of the error
		noAdvice     bool          // more time would not help
		interruptSet int           // Terraform is interrupted during this change of the certificate
		noDetail     bool          // the error does not say what happens to the certificate
	}{
		{name: "signed at once", router: &signRouter{}},
		{name: "signed after some reads", router: &signRouter{signedAt: 3}},
		{name: "connection lost, then signed", router: &signRouter{signedAt: 3, readErrors: map[int]error{1: errCutOff, 2: errCutOff}}},
		{name: "busy, then signed", router: &signRouter{signedAt: 2, readErrors: map[int]error{1: errors.New("Session closed")}}},
		// Reads after 0, 0.5, 1.5 and 3.5 seconds: longer than the limit for lost ones, but not in a row.
		{name: "lost reads between others, then signed", router: &signRouter{signedAt: 4, readErrors: map[int]error{1: errCutOff, 3: errCutOff}}},
		// Signed in the pause after the second read, in which the wait ends.
		{name: "signed before the interrupt", router: &signRouter{signedAt: 3}, interrupt: true},
		{name: "signed before create ends", router: &signRouter{signedAt: 3}, create: time.Second},
		// The context ends during the request to sign, which works. The certificate of a CA must not become tainted.
		{name: "interrupted during a sign that works", router: &signRouter{signTakes: time.Second}, interrupt: true},
		{name: "create ends during a sign that works", router: &signRouter{signTakes: time.Second}, create: 500 * time.Millisecond},
		{name: "interrupted during a sign, not signed", router: &signRouter{signTakes: time.Second, signedAt: neverSigned},
			interrupt: true, want: "when Terraform was interrupted"},
		{name: "create ends during a sign, not signed", router: &signRouter{signTakes: time.Second, signedAt: neverSigned},
			create: 500 * time.Millisecond, want: "has not signed it within the create timeout of 500ms"},
		{name: "router gone", router: &signRouter{signedAt: neverSigned, gone: true},
			want: `the router stopped answering after the command to sign the certificate "web" (id *1)`},
		{name: "never signed", router: &signRouter{signedAt: neverSigned}, create: 2 * time.Second,
			want: `the certificate "web" (id *1) is on the router, but RouterOS has not signed it within the create timeout of 2s`},
		{name: "refused", router: &signRouter{signedAt: 3, readErrors: map[int]error{2: errors.New("not enough permissions (9)")}},
			want: "not enough permissions (9)"},
		{name: "interrupted", router: &signRouter{signedAt: neverSigned}, interrupt: true, want: "when Terraform was interrupted"},
		{name: "removed meanwhile", router: &signRouter{signedAt: neverSigned}, remove: true, noDetail: true,
			want: `the certificate "web" (id *1) was removed from the router before it was signed`},
		// RouterOS goes on signing without the request.
		{name: "sign cut off, then signed", router: &signRouter{signedAt: 4, signErr: errCutOff}},
		{name: "sign ended by the router, then signed", router: &signRouter{signedAt: 4, signErr: errors.New("Session closed")}},
		{name: "sign cut off, signed at once", router: &signRouter{signErr: errCutOff}},
		{name: "sign cut off, reads lost, then signed",
			router: &signRouter{signedAt: 4, signErr: errCutOff, readErrors: map[int]error{1: errCutOff, 3: errCutOff}}},
		{name: "sign cut off, never signed", router: &signRouter{signedAt: neverSigned, signErr: errCutOff}, create: 2 * time.Second,
			want: "has not signed it within the create timeout of 2s"},
		{name: "sign cut off, interrupted", router: &signRouter{signedAt: neverSigned, signErr: errCutOff}, interrupt: true,
			want: "when Terraform was interrupted"},
		{name: "sign cut off, router gone", router: &signRouter{signedAt: neverSigned, signErr: errCutOff, gone: true},
			want: "the router stopped answering after the command to sign"},
		// The router does not carry out the command: it is lost, or dropped in the queue of others.
		{name: "sign lost, sent again", router: &signRouter{refuse: map[string][]error{"sign": {errCutOff}}}, writes: "add sign set set set sign"},
		{name: "sign lost twice, sent again", router: &signRouter{refuse: map[string][]error{"sign": {errCutOff, errCutOff}}}},
		{name: "sign sent again, signed late", router: &signRouter{signFor: 2 * time.Second, refuse: map[string][]error{"sign": {errCutOff}}}},
		// Reads after 0, 0.5, 1.5 and 3.5 seconds: it does not sign at the first one, nor at the last two.
		{name: "sign sent again, only if idle in a row", atLeast: 3 * time.Second, writes: "add sign set set set set sign",
			router: &signRouter{refuse: map[string][]error{"sign": {errCutOff}, "set": {nil, errors.New("failure: Template being used!")}}}},
		{name: "sign always lost", router: &signRouter{refuse: map[string][]error{"sign": slices.Repeat([]error{errCutOff}, 9)}}, create: 4 * time.Second,
			want: "has not signed it within the create timeout of 4s", noAdvice: true,
			detail: "The router was not signing it. The provider sent the command to sign 2 time(s), and the last one failed: "},
		{name: "change always refused", create: 3 * time.Second, want: "has not signed it within the create timeout of 3s", writes: "add sign set set set",
			router: &signRouter{refuse: map[string][]error{"sign": {errCutOff}, "set": slices.Repeat([]error{errors.New("not enough permissions (9)")}, 9)}},
			detail: "because it refuses to change the certificate: "},
		// Terraform is interrupted while the router takes the change that shows that it does not sign.
		{name: "interrupted before the sign is sent again", router: &signRouter{refuse: map[string][]error{"sign": {errCutOff}}}, interruptSet: 3,
			writes: "add sign set set set", want: "when Terraform was interrupted"},
		{name: "busy after the signature", router: &signRouter{signedAt: 2, busy: errors.New("Session closed"), busyAfter: 2}},
		{name: "sign sent again, refused", router: &signRouter{refuse: map[string][]error{"sign": {errCutOff, errors.New("CA not found"), errors.New("CA not found")}}},
			want: `the router does not sign the certificate "web" (id *1): `},
		{name: "sign sent again, refused once", router: &signRouter{refuse: map[string][]error{"sign": {errCutOff, errors.New("Template is already being used!")}}}},
		// A router that signs is busy, not gone, however long it takes: longer than signLostTime.
		{name: "busy for long", router: &signRouter{signFor: 3 * time.Second, busy: errors.New("Session closed")}},
		{name: "busy for long, sign cut off", router: &signRouter{signFor: 3 * time.Second, busy: errors.New("Session closed"), signErr: errCutOff}},
		{name: "busy for long, API", router: &signRouter{signFor: 3 * time.Second, busy: errors.New("action timed out - try again, if error continues")}},
		{name: "reads time out for long", router: &signRouter{signFor: 3 * time.Second, hang: time.Second}, request: 300 * time.Millisecond},
		{name: "busy until create ends", router: &signRouter{signFor: time.Minute, busy: errors.New("Session closed")}, create: 3 * time.Second,
			want: "has not signed it within the create timeout of 3s"},
		{name: "router disappears", router: &signRouter{signFor: time.Minute, vanish: true}, gone: true,
			want: `the router stopped answering after the command to sign the certificate "web" (id *1)`},
		{name: "router disappears, sign cut off", router: &signRouter{signFor: time.Minute, vanish: true, signErr: errCutOff}, gone: true,
			want: `the router stopped answering after the command to sign the certificate "web" (id *1)`},
		// An error that the router reports is the answer, whatever the certificate does.
		{name: "sign refused", router: &signRouter{signedAt: 2, signErr: errors.New("CA not found")}, want: "CA not found", noDetail: true},
		// The server may never answer: the apply does not wait for it.
		{name: "SCEP", router: &signRouter{signedAt: neverSigned}, scep: true},
	} {
		for transportName, transport := range testTransports {
			from := tt.router
			router := &signRouter{signedAt: from.signedAt, readErrors: from.readErrors, gone: from.gone, signTakes: from.signTakes,
				signErr: from.signErr, signFor: from.signFor, busy: from.busy, busyAfter: from.busyAfter, hang: from.hang, vanish: from.vanish,
				refuse: maps.Clone(from.refuse)}
			router.start(t, transport)
			provider := Provider()
			if diags := provider.Configure(t.Context(), terraform.NewResourceConfigRaw(nil)); diags.HasError() {
				t.Fatal(diags)
			}
			t.Run(tt.name+"/"+transportName, func(t *testing.T) {
				t.Parallel() // the settings of the provider are read
				if tt.request > 0 {
					switch c := provider.Meta().(type) {
					case *RestClient:
						c.Timeout = tt.request
					case *ApiClient:
						c.timeout = tt.request
					}
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				sets := 0
				router.mu.Lock()
				router.onSet = func() {
					if sets++; sets == tt.interruptSet {
						cancel()
					}
				}
				router.mu.Unlock()
				soon := time.AfterFunc(700*time.Millisecond, func() { // after the first reads
					if tt.interrupt {
						cancel()
					}
					if tt.remove {
						router.mu.Lock()
						defer router.mu.Unlock()
						clear(router.certs)
					}
				})
				defer soon.Stop()

				r := ResourceSystemCertificate()
				block, values := "sign", map[string]cty.Value{}
				if tt.scep {
					block, values = "sign_via_scep", map[string]cty.Value{"scep_url": cty.StringVal("http://scep.example/scep/test")}
				}
				ty := r.CoreConfigSchema().ImpliedType().AttributeType(block).ElementType()
				object := map[string]cty.Value{}
				for name, ty := range ty.AttributeTypes() {
					object[name] = cty.NullVal(ty)
					if v, ok := values[name]; ok {
						object[name] = v
					}
				}
				config := map[string]cty.Value{"name": cty.StringVal("web"), "common_name": cty.StringVal("web.example"),
					block: cty.SetVal([]cty.Value{cty.ObjectVal(object)})}
				state := &terraform.InstanceState{}
				diff, err := staticTestDiff(r, state, config)
				if err != nil {
					t.Fatal(err)
				}
				timeouts := schema.ResourceTimeout{Create: schema.DefaultTimeout(cmp.Or(tt.create, time.Minute))}
				if err := timeouts.DiffEncode(diff); err != nil {
					t.Fatal(err)
				}
				diff.RawConfig = staticTestConfig(r, config)

				start := time.Now()
				state, diags := r.Apply(ctx, state, diff, provider.Meta())
				if took := time.Since(start); (tt.router.gone || tt.gone) && (took < signLostTime || took > 10*time.Second) {
					t.Errorf("gave up after %v, want soon after %v", took, signLostTime)
				}
				if took := time.Since(start); took < tt.atLeast {
					t.Errorf("took %v, want at least %v", took, tt.atLeast)
				}
				if tt.interruptSet > 0 {
					time.Sleep(300 * time.Millisecond) // the last try goes on after the apply
				}
				if got := router.writes(); tt.writes != "" && got != tt.writes {
					t.Errorf("writes %q, want %q", got, tt.writes)
				}
				if state == nil || state.ID != "*1" {
					t.Fatalf("state %v, want the certificate *1: %v", state, diags)
				}
				if tt.want == "" {
					if diags.HasError() {
						t.Fatal(diags)
					}
					if signed := state.Attributes["fingerprint"] != ""; signed == tt.scep {
						t.Errorf("fingerprint %q in the state", state.Attributes["fingerprint"])
					}
					return
				}
				if len(diags) != 1 || diags[0].Severity != diag.Error || !strings.Contains(diags[0].Summary, tt.want) {
					t.Fatalf("errors %v, want %q", diags, tt.want)
				}
				if (diags[0].Detail == "") != tt.noDetail {
					t.Errorf("detail %q", diags[0].Detail)
				}
				if !strings.Contains(diags[0].Detail, tt.detail) {
					t.Errorf("detail %q, want %q", diags[0].Detail, tt.detail)
				}
				// Only a certificate that takes too long needs more time or a smaller key.
				if advice := strings.Contains(diags[0].Detail, "elliptic curve"); advice != (tt.create > 0 && !tt.noAdvice) {
					t.Errorf("detail %q", diags[0].Detail)
				}
			})
		}
	}
}

// A request without a connection never got to the router, so the provider does not wait for its signature.
func TestCertificateSignWithoutConnection(t *testing.T) {
	for name, transport := range testTransports {
		t.Run(name, func(t *testing.T) {
			(&signRouter{}).start(t, transport)
			provider := Provider()
			if diags := provider.Configure(t.Context(), terraform.NewResourceConfigRaw(nil)); diags.HasError() {
				t.Fatal(diags)
			}
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			free := l.Addr().String()
			_ = l.Close()
			switch c := provider.Meta().(type) {
			case *RestClient:
				c.HostURL = "https://" + free
			case *ApiClient:
				c.HostURL, c.broken = free, io.EOF
			}
			err = provider.Meta().(Client).SendRequest(crudSign, &URL{Path: "/certificate"}, MikrotikItem{"number": "*1"}, nil)
			if err == nil || !dialError(err) || !noAnswer(err) {
				t.Errorf("error %v, want one of a connection that failed", err)
			}
		})
	}
	if dialError(&net.OpError{Op: "read", Err: io.EOF}) {
		t.Error("an error of a connection taken for one without a connection")
	}
}

// A certificate that was revoked keeps its name on the router. The error says what to do about it, and only then.
func TestCertificateRevokedName(t *testing.T) {
	if _, err := exec.LookPath("terraform"); err != nil {
		t.Skip("needs terraform")
	}
	const revoked = `the router has a revoked certificate with the name "web" (id *7). Rename it on the router, for example to ` +
		`"web-revoked-5E7", or choose another name for the new one`
	content := testPEM("CERTIFICATE", "a certificate")
	fingerprints, _ := readPEM(content)
	for _, tt := range []struct {
		name, block string
		cert        MikrotikItem // changes to the certificate on the router
		want        string
	}{
		{"sign", `sign {}`, nil, revoked},
		{"import", `import { cert_file_name = "web.crt" }`, nil, revoked},
		{"import, not revoked", `import { cert_file_name = "web.crt" }`, MikrotikItem{"revoked": ""},
			`the router already has a certificate with the name "web" (id *7): choose another name, or delete it`},
		{"import, the same one", "import {\n    cert_file_content = <<EOT\n" + content + "\nEOT\n  }",
			MikrotikItem{"name": "old", "fingerprint": fingerprints[0]},
			`the router already has this certificate, with the name "old" (id *7), and it is revoked: RouterOS does not import it again`},
	} {
		for name, transport := range testTransports {
			t.Run(tt.name+"/"+name, func(t *testing.T) {
				r := &signRouter{last: 7}
				r.start(t, transport)
				r.certs["*7"] = MikrotikItem{".id": "*7", "name": "web", "fingerprint": "f7", "serial-number": "5E7", "ca": "ca", "revoked": "true"}
				maps.Copy(r.certs["*7"], tt.cert)
				want := regexp.MustCompile(` +`).ReplaceAllString(regexp.QuoteMeta(tt.want), `[\s│]+`) // Terraform breaks the lines
				resource.UnitTest(t, resource.TestCase{ProtoV5ProviderFactories: testAccProviderFactories, Steps: []resource.TestStep{{
					Config: providerConfig + fmt.Sprintf(`
resource "routeros_system_certificate" "web" {
  name        = "web"
  common_name = "web.example"
  %s
}
`, tt.block),
					ExpectError: regexp.MustCompile(want),
				}}})
			})
		}
	}
}

// The name of a certificate that is not revoked is taken, too, and the answer of the router says all about it.
func TestCertificateNameTakenNotRevoked(t *testing.T) {
	r := &signRouter{}
	r.start(t, TransportREST)
	provider := Provider()
	if diags := provider.Configure(t.Context(), terraform.NewResourceConfigRaw(nil)); diags.HasError() {
		t.Fatal(diags)
	}
	r.certs["*7"] = MikrotikItem{".id": "*7", "name": "web", "serial-number": "5E7"}
	r.certs["*8"] = MikrotikItem{".id": "*8", "name": "other", "serial-number": "5E8", "revoked": "true"}
	diags := diag.Errorf("Name exists")
	explainRevokedName(diags, "web", provider.Meta().(Client))
	if len(diags) != 1 || diags[0].Detail != "" {
		t.Errorf("%v, want no word on a revoked certificate", diags)
	}
}

// A router that takes no connection for the command to sign did not get it: the apply fails at once. Over the API the
// command goes over the connection that is there.
func TestCertificateSignRefusedConnection(t *testing.T) {
	r := &signRouter{}
	r.start(t, TransportREST)
	provider := Provider()
	if diags := provider.Configure(t.Context(), terraform.NewResourceConfigRaw(nil)); diags.HasError() {
		t.Fatal(diags)
	}
	client := provider.Meta().(*RestClient)
	client.Transport = TransportREST
	client.Client.Transport = signRefused{client.Client.Transport}
	res := ResourceSystemCertificate()
	config := map[string]cty.Value{"name": cty.StringVal("web"), "common_name": cty.StringVal("web.example"),
		"sign": cty.SetVal([]cty.Value{cty.ObjectVal(map[string]cty.Value{"ca": cty.NullVal(cty.String), "ca_crl_host": cty.NullVal(cty.String)})})}
	diff, err := staticTestDiff(res, &terraform.InstanceState{}, config)
	if err != nil {
		t.Fatal(err)
	}
	diff.RawConfig = staticTestConfig(res, config)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	state, diags := res.Apply(ctx, &terraform.InstanceState{}, diff, client)
	if state == nil || state.ID != "*1" || len(diags) != 1 || !strings.Contains(diags[0].Summary, "connection refused") || diags[0].Detail != "" {
		t.Errorf("state %v, %v, want the error of the connection alone", state, diags)
	}
	if got := r.writes(); got != "add" {
		t.Errorf("writes %q, want no change of the certificate after the error", got)
	}
}

// signRefused refuses the connection for a sign.
type signRefused struct{ http.RoundTripper }

func (r signRefused) RoundTrip(req *http.Request) (*http.Response, error) {
	if strings.HasSuffix(req.URL.Path, "/sign") {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
	}
	return r.RoundTripper.RoundTrip(req)
}

// The timeout of a request has the same text with and without a connection.
func TestRESTTimeoutWithoutConnection(t *testing.T) {
	r := &signRouter{hang: time.Second, done: time.Now().Add(time.Minute)}
	r.start(t, TransportREST)
	c := &RestClient{ctx: t.Context(), HostURL: os.Getenv("ROS_HOSTURL"), Transport: TransportREST}
	for _, tt := range []struct {
		name string
		dial func(ctx context.Context, network, address string) (net.Conn, error)
		busy bool
	}{
		{"connection, no answer", nil, true},
		{"no connection", func(ctx context.Context, _, _ string) (net.Conn, error) { <-ctx.Done(); return nil, ctx.Err() }, false},
	} {
		c.Client = &http.Client{Timeout: 300 * time.Millisecond,
			Transport: &http.Transport{DialContext: tt.dial, TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
		_, err := ReadItems(nil, "/certificate", c)
		if err == nil || !noAnswer(err) || busyError(err) != tt.busy || dialError(err) == tt.busy {
			t.Errorf("%s: %v: busy %t, no connection %t", tt.name, err, busyError(err), dialError(err))
		}
	}
}

// The replacement of a certificate that a CA of the router issued revokes it. Its name goes to the new one.
func TestCertificateReplaceRevoked(t *testing.T) {
	if _, err := exec.LookPath("terraform"); err != nil {
		t.Skip("needs terraform")
	}
	config := func(commonName string) string {
		return providerConfig + fmt.Sprintf(`
resource "routeros_system_certificate" "ca" {
  name        = "ca"
  common_name = "ca.example"
  sign {}
}

resource "routeros_system_certificate" "web" {
  name        = "web"
  common_name = "%s"
  sign {
    ca = routeros_system_certificate.ca.name
  }
}
`, commonName)
	}
	for name, transport := range testTransports {
		t.Run(name, func(t *testing.T) {
			r := &signRouter{}
			r.start(t, transport)
			has := func(want map[string]string) resource.TestCheckFunc {
				return func(*tfstate.State) error {
					r.mu.Lock()
					defer r.mu.Unlock()
					got := map[string]string{}
					for id, cert := range r.certs {
						got[id] = strings.TrimSpace(cert["name"] + " " + strings.Replace(cert["revoked"], "true", "revoked", 1))
					}
					if !maps.Equal(got, want) {
						return fmt.Errorf("certificates %v, want %v", got, want)
					}
					return nil
				}
			}
			resource.UnitTest(t, resource.TestCase{ProtoV5ProviderFactories: testAccProviderFactories, Steps: []resource.TestStep{
				{Config: config("a.example"), Check: has(map[string]string{"*1": "ca", "*2": "web"})},
				{Config: config("b.example"), Check: has(map[string]string{"*1": "ca", "*2": "web-revoked-5E2 revoked", "*3": "web"})},
				{Config: config("c.example"),
					Check: has(map[string]string{"*1": "ca", "*2": "web-revoked-5E2 revoked", "*3": "web-revoked-5E3 revoked", "*4": "web"})},
			}})
			want := "add sign add sign issued-revoke set add sign issued-revoke set add sign issued-revoke set remove"
			if got := r.writes(); got != want {
				t.Errorf("writes %q, want %q", got, want)
			}
		})
	}
}

func TestCertificateRenameRevoked(t *testing.T) {
	refused := errors.New("not enough permissions (9)")
	for _, tt := range []struct {
		name    string
		cert    MikrotikItem // changes to the certificate
		refuse  map[string][]error
		gone    bool     // the certificate is not on the router any more after it was revoked
		want    string   // of the warning, "" for none
		wantErr string   // of the error: the certificate stays in the state
		newName string   // on the router
		issued  []string // names of certificates that it issued
		writes  string   // to the router, not checked if ""
	}{
		{name: "renamed", want: `Certificate "web" (id *2) is revoked, and now named "web-revoked-5E2" on the router`,
			newName: "web-revoked-5E2"},
		{name: "renamed by another client", cert: MikrotikItem{"name": "www"}, newName: "www-revoked-5E2",
			want: `Certificate "web" (id *2) is revoked, and now named "www-revoked-5E2" on the router`},
		{name: "rename refused", refuse: map[string][]error{"set": {refused}}, newName: "web",
			want: `Certificate "web" (id *2) is revoked, but could not be renamed: `},
		{name: "rename lost once", refuse: map[string][]error{"set": {errCutOff}}, newName: "web-revoked-5E2",
			want: `now named "web-revoked-5E2" on the router`},
		{name: "rename lost", refuse: map[string][]error{"set": {errCutOff, errCutOff}}, newName: "web",
			want: `Do not remove it: the CRL of its CA would no longer list it`},
		{name: "read refused", refuse: map[string][]error{"print": {refused}}, newName: "web", want: "could not be renamed"},
		{name: "no serial number", cert: MikrotikItem{"serial-number": ""}, newName: "web", want: "it has no serial number"},
		{name: "not shown as revoked", refuse: map[string][]error{}, cert: MikrotikItem{"keep": "true"}, newName: "web",
			want: "is not shown as revoked, although RouterOS reported no error. It keeps its name"},
		{name: "destroy killed after the rename", cert: MikrotikItem{"name": "web-revoked-5E2", "revoked": "true"}, newName: "web-revoked-5E2",
			want: `now named "web-revoked-5E2" on the router`, writes: "issued-revoke"},
		// They go on with the revoked CA after its replacement, and no plan shows it.
		{name: "a CA", issued: []string{"b", "a"}, newName: "web-revoked-5E2", want: `It issued "a", "b": after a replacement they keep the revoked CA`},
		{name: "a CA of many", issued: []string{"a", "b", "c", "d", "e"}, newName: "web-revoked-5E2", want: `It issued "a", "b", "c", 2 more: `},
		{name: "removed meanwhile", gone: true},
		// No rename without the answer to the revocation.
		{name: "revocation refused", refuse: map[string][]error{"issued-revoke": {refused}}, newName: "web", wantErr: "not enough permissions"},
		{name: "revocation lost", refuse: map[string][]error{"issued-revoke": {errCutOff}}, newName: "web", wantErr: "EOF"},
	} {
		for transportName, transport := range testTransports {
			t.Run(tt.name+"/"+transportName, func(t *testing.T) {
				r := &signRouter{}
				r.start(t, transport)
				provider := Provider()
				if diags := provider.Configure(t.Context(), terraform.NewResourceConfigRaw(nil)); diags.HasError() {
					t.Fatal(diags)
				}
				r.certs["*2"] = MikrotikItem{".id": "*2", "name": "web", "ca": "ca", "fingerprint": "f2", "serial-number": "5E2"}
				maps.Copy(r.certs["*2"], tt.cert)
				for i, name := range append(tt.issued, "revoked before", "of another CA") {
					cert := MikrotikItem{".id": fmt.Sprintf("*A%d", i), "name": name, "ca": "web", "fingerprint": "f"}
					switch name {
					case "revoked before":
						cert["revoked"] = "true"
					case "of another CA":
						cert["ca"] = "ca"
					}
					r.certs[cert[".id"]] = cert
				}
				r.goneRevoked = tt.gone
				r.refuse = maps.Clone(tt.refuse)

				res := ResourceSystemCertificate()
				d := res.Data(&terraform.InstanceState{ID: "*2", Attributes: map[string]string{"id": "*2", "name": "web", "ca": "ca"}})
				diags := res.DeleteContext(t.Context(), d, provider.Meta())
				if tt.wantErr != "" {
					if len(diags) != 1 || diags[0].Severity != diag.Error || !strings.Contains(diags[0].Summary, tt.wantErr) || d.Id() == "" {
						t.Errorf("id %q, %v, want the error %q", d.Id(), diags, tt.wantErr)
					}
				} else if d.Id() != "" {
					t.Errorf("still in the state: %v", diags)
				}
				switch {
				case tt.want == "":
					if tt.wantErr == "" && len(diags) > 0 {
						t.Errorf("unexpected %v", diags)
					}
				case len(diags) != 1 || diags[0].Severity != diag.Warning || !strings.Contains(diags[0].Summary+". "+diags[0].Detail, tt.want):
					t.Errorf("%v, want the warning %q", diags, tt.want)
				case tt.issued == nil && strings.Contains(diags[0].Detail, "It issued"):
					t.Errorf("the certificate issued none: %q", diags[0].Detail)
				case isRevoked(r.certs["*2"]) && !strings.Contains(diags[0].Detail, "run `terraform apply` again"):
					t.Errorf("the warning does not say how the settings get the new certificate: %q", diags[0].Detail)
				}
				if got := r.writes(); tt.writes != "" && got != tt.writes {
					t.Errorf("writes %q, want %q", got, tt.writes)
				}
				if got := r.certs["*2"]["name"]; got != tt.newName {
					t.Errorf("name %q, want %q", got, tt.newName)
				}
			})
		}
	}
}
