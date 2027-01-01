package routeros

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/go-routeros/routeros/v3"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"golang.org/x/net/http/httpproxy"
)

type Client interface {
	GetExtraParams() *ExtraParams
	GetTransport() TransportType
	SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error
}

// orderedClient is a client that has a faster way to make writes one after another.
type orderedClient interface {
	SendInOrder(method crudMethod, url *URL, items []MikrotikItem) (made int, err error)
}

// sendInOrder makes the writes one after another, up to the first that fails, and returns how many were made.
func sendInOrder(c Client, method crudMethod, url *URL, items []MikrotikItem) (made int, err error) {
	if c, ok := c.(orderedClient); ok {
		return c.SendInOrder(method, url, items)
	}
	for i, item := range items {
		if err := c.SendRequest(method, url, item, nil); err != nil {
			return i, err
		}
	}
	return len(items), nil
}

type crudMethod int

const (
	crudUnknown crudMethod = iota
	crudCreate
	crudRead
	crudUpdate
	crudDelete
	crudPost
	crudImport
	crudSign
	crudSignViaScep
	crudRemove
	crudRevoke
	crudMove
	crudStart
	crudStop
	crudRun
	crudGenerateKey
	crudConnect
	crudDisconnect
)

type ExtraParams struct {
	SuppressSysODelWarn bool
}

func NewClient(ctx context.Context, d *schema.ResourceData) (interface{}, diag.Diagnostics) {

	tlsConf := tls.Config{
		InsecureSkipVerify: d.Get("insecure").(bool),
	}

	caCertificate := d.Get("ca_certificate").(string)
	if tlsConf.InsecureSkipVerify && caCertificate != "" {
		return nil, diag.Errorf("You have selected mutually exclusive options: " +
			"ca_certificate and insecure connection. Please check the ENV variables and TF files.")
	}

	fingerprint, pinned, err := tlsFingerprint(d)
	if err != nil {
		return nil, diag.FromErr(err)
	}
	if pinned {
		if tlsConf.InsecureSkipVerify || caCertificate != "" {
			return nil, diag.Errorf("You have selected mutually exclusive options: " +
				"tls_fingerprint and ca_certificate or insecure. Please check the ENV variables and TF files.")
		}
		if err := pinCertificate(&tlsConf, fingerprint); err != nil {
			return nil, diag.FromErr(err)
		}
	}

	if caCertificate != "" {
		if _, err := os.Stat(caCertificate); err != nil {
			ColorizedDebug(ctx, "Failed to read CA file '"+caCertificate+"', error: "+err.Error())
			return nil, diag.FromErr(err)
		}

		certPool := x509.NewCertPool()
		file, err := os.ReadFile(caCertificate)
		if err != nil {
			ColorizedDebug(ctx, "Failed to read CA file '"+caCertificate+"', error: "+err.Error())
			return nil, diag.Errorf("Failed to read CA file '%s', %v", caCertificate, err)
		}
		if !certPool.AppendCertsFromPEM(file) {
			return nil, diag.Errorf("The CA file '%s' (ca_certificate) has no certificate in PEM format", caCertificate)
		}
		tlsConf.RootCAs = certPool
	}

	routerUrl, err := parseHostURL(d.Get("hosturl").(string))
	if err != nil {
		hostURL := d.Get("hosturl").(string)
		if strings.Contains(hostURL, "@") { // it may have a password
			hostURL = maskedValue
		}
		return nil, diag.Diagnostics{
			{
				Severity: diag.Error,
				Summary:  err.Error(),
				Detail:   "Error while parsing the router URL: '" + hostURL + "'",
			},
		}
	}
	routerUrl.Path = strings.TrimSuffix(routerUrl.Path, "/")

	if pinned && (routerUrl.Scheme == "http" || routerUrl.Scheme == "api") {
		return nil, diag.Errorf("tls_fingerprint needs a connection with TLS, and the hosturl has %s://: use %ss://",
			routerUrl.Scheme, routerUrl.Scheme)
	}

	// "" is a hosturl that is not known yet, see parseHostURL.
	if d.Get("safe_mode").(bool) && strings.HasPrefix(routerUrl.Scheme, "http") && routerUrl.Host != "" {
		return nil, diag.Errorf("safe_mode needs a connection over the API, and the hosturl has %s:// (REST), which is "+
			"also what a hosturl without a scheme means: use apis://, or api:// without TLS", routerUrl.Scheme)
	}

	var useTLS = true
	var transport = TransportREST

	// Parse URL.
	switch routerUrl.Scheme {
	case "http":
	case "https":
	case "apis":
		routerUrl.Scheme = ""
		if routerUrl.Port() == "" {
			routerUrl.Host += ":8729"
		}
		transport = TransportAPI
	case "api":
		routerUrl.Scheme = ""
		if routerUrl.Port() == "" {
			routerUrl.Host += ":8728"
		}
		useTLS = false
		transport = TransportAPI
	}

	RouterOSVersion, routerOSVersionSet = "", false
	if v := d.Get("routeros_version").(string); v != "" {
		RouterOSVersion, routerOSVersionSet = numericRouterOSVersion(v), true
		if _, err := parseRouterOSVersion(RouterOSVersion); err != nil { // also 0.0
			return nil, diag.Errorf("routeros_version (or ROS_VERSION) is %q, which is not a RouterOS version: "+
				"use one such as 7.26, 7.25.3 or 7.26rc2, or leave it out to use the version of the router", v)
		}
		ColorizedMessage(ctx, INFO, "RouterOS from env: "+RouterOSVersion)
	}

	if transport == TransportAPI {
		api := &ApiClient{
			ctx:       ctx,
			HostURL:   routerUrl.Host,
			Username:  d.Get("username").(string),
			Password:  d.Get("password").(string),
			Transport: TransportAPI,
			extra: &ExtraParams{
				SuppressSysODelWarn: d.Get("suppress_syso_del_warn").(bool),
			},
		}

		api.timeout = time.Duration(d.Get("rest_timeout").(int)) * time.Second
		api.useTLS, api.tlsConf = useTLS, &tlsConf
		if err = api.connect(); err != nil {
			return nil, diag.FromErr(err)
		}

		if RouterOSVersion == "" {
			ros, diags := GetRouterOSVersion(api)
			if diags != nil {
				return nil, diags
			}

			RouterOSVersion = ros
			ColorizedMessage(ctx, INFO, "RouterOS: "+RouterOSVersion)
		}

		return clientFor(ctx, d, api), nil
	}

	rest := &RestClient{
		ctx:       ctx,
		HostURL:   routerUrl.String(),
		Username:  d.Get("username").(string),
		Password:  d.Get("password").(string),
		Transport: TransportREST,
		extra: &ExtraParams{
			SuppressSysODelWarn: d.Get("suppress_syso_del_warn").(bool),
		},
	}

	rest.Client = &http.Client{
		// ... By default, CreateContext has a 20 minute timeout ...
		// but MT REST API timeout is in 60 seconds for any operation.
		// Make the timeout smaller so that the lifetime of the context is less than the lifetime of the session.
		Timeout:   time.Duration(d.Get("rest_timeout").(int)) * time.Second,
		Transport: restTransport(&tlsConf, d.Get("proxy_from_environment").(bool)),
		// SendRequest makes an error of a redirect. Following one turns a write into a GET (301, 302, 303),
		// and may send the login to another port or without TLS.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	if RouterOSVersion == "" {
		ros, diags := GetRouterOSVersion(rest)
		if diags != nil {
			return nil, diags
		}

		RouterOSVersion = ros
		ColorizedMessage(ctx, INFO, "RouterOS: "+RouterOSVersion)
	}

	return clientFor(ctx, d, rest), nil
}

// clientFor returns the client the resources use: c itself unless safe_mode or bulk_read_refresh is set.
func clientFor(ctx context.Context, d *schema.ResourceData, c Client) Client {
	if api, ok := c.(*ApiClient); ok && d.Get("safe_mode").(bool) {
		c = newSafeModeClient(api, time.Duration(d.Get("safe_mode_timeout").(int))*time.Second)
	}
	if d.Get("bulk_read_refresh").(bool) {
		return newBulkReadClient(ctx, c)
	}
	return c
}

// reTLSFingerprint matches a SHA-256 fingerprint as RouterOS shows it, and as openssl does, with colons.
var reTLSFingerprint = regexp.MustCompile(`^([0-9A-Fa-f]{64}|[0-9A-Fa-f]{2}(:[0-9A-Fa-f]{2}){31})$`)

// tlsFingerprint returns tls_fingerprint and whether it is set. The SDK gives "" for a value that is not known in the
// plan yet, and for "" in the configuration, which hides ROS_TLS_FINGERPRINT: neither may turn the check off.
func tlsFingerprint(d *schema.ResourceData) (fingerprint string, pinned bool, err error) {
	fingerprint = d.Get("tls_fingerprint").(string)
	if config := d.GetRawConfig(); fingerprint == "" && !config.IsNull() {
		value := config.GetAttr("tls_fingerprint")
		if !value.IsKnown() {
			return "", true, nil
		}
		if !value.IsNull() {
			return "", false, errors.New(`tls_fingerprint is "": set the fingerprint, or leave the attribute out (null)`)
		}
	}
	return fingerprint, fingerprint != "", nil
}

// pinCertificate makes a connection fail unless the certificate of the server has the fingerprint. That takes the
// place of the check of its issuer, name and dates. VerifyConnection also runs for a resumed session, unlike
// VerifyPeerCertificate. With "", a fingerprint that is not known yet, every connection fails.
func pinCertificate(conf *tls.Config, fingerprint string) error {
	if fingerprint == "" {
		conf.InsecureSkipVerify = true // for the error below instead of one about the issuer
		conf.VerifyConnection = func(tls.ConnectionState) error {
			return errors.New("tls_fingerprint is not known yet, so the provider does not connect: it depends on something " +
				"that this run creates. Create that first (terraform apply -target), or write the fingerprint itself")
		}
		return nil
	}
	if !reTLSFingerprint.MatchString(fingerprint) {
		return fmt.Errorf("tls_fingerprint is %q, which is not a SHA-256 fingerprint: it has 64 hexadecimal digits, "+
			"with or without colons between the bytes", fingerprint)
	}
	want := strings.ToLower(strings.ReplaceAll(fingerprint, ":", ""))
	conf.InsecureSkipVerify = true
	conf.VerifyConnection = func(state tls.ConnectionState) error {
		if len(state.PeerCertificates) == 0 {
			return errors.New("the server has no certificate to compare with tls_fingerprint")
		}
		if got := fmt.Sprintf("%x", sha256.Sum256(state.PeerCertificates[0].Raw)); got != want {
			return fmt.Errorf("the certificate of the server has the SHA-256 fingerprint %s, not the one of "+
				"tls_fingerprint, %s: the router has a new certificate, or this is not the router", got, want)
		}
		return nil
	}
	return nil
}

// parseHostURL returns the URL of the router without the login in it, if any: the login is always the one of
// username and password, and the log and the errors show the URL. An error has nothing of a login either.
func parseHostURL(hostURL string) (*url.URL, error) {
	full := hostURL
	if !strings.Contains(full, "://") {
		full = "https://" + full
	}
	u, err := url.Parse(full)
	if err == nil {
		u.User = nil
	}
	switch {
	// An @ that is left comes from a login with a character a URL does not allow, such as / or #.
	case strings.Contains(hostURL, "@") && (err != nil || u.Host == "" || strings.Contains(u.String(), "@")):
		return nil, errors.New("invalid URL: leave the login out of it, username and password have it")
	case err != nil:
		return nil, err
	// The scheme is not in the message: in admin://p4ss@router it is a part of a login.
	case !slices.Contains([]string{"https", "http", "apis", "api"}, u.Scheme):
		return nil, errors.New("invalid URL: it has to start with https:// or http:// (REST), or apis:// or api:// (API); " +
			"without any of them it is https://")
	// Empty is what the SDK gives for a value that is not known yet: the router is created in the same run,
	// and with routeros_version the plan needs no connection.
	case u.Host == "" && hostURL != "":
		return nil, errors.New("invalid URL: no host")
	}
	return u, nil
}

type URL struct {
	Path  string   // URL path without '/rest'.
	Query []string // Query values.
	quiet bool     // Only the size of the reply is logged.
}

// GetApiCmd Returns the set of commands for the API client.
func (u *URL) GetApiCmd() []string {
	res := []string{u.Path}
	//if len(u.Query) > 0 && u.Query[len(u.Query) - 1] != "?#|" {
	//	u.Query = append(u.Query, "?#|")
	//}
	return append(res, u.Query...)
}

// GetRestURL Returns the URL for the REST client. The query is percent-encoded
// here and only here: callers pass keys and values as they are.
func (u *URL) GetRestURL() string {
	if len(u.Query) == 0 {
		return u.Path
	}

	q := make([]string, len(u.Query))
	for i, word := range u.Query {
		// ReadItems writes '?key=value', which is also a query word of the API.
		key, value, hasValue := strings.Cut(strings.TrimPrefix(word, "?"), "=")
		q[i] = escapeRestQuery(key)
		if hasValue {
			q[i] += "=" + escapeRestQuery(value)
		}
	}
	return u.Path + "?" + strings.Join(q, "&")
}

// escapeRestQuery percent-encodes a key or a value of a REST query. RouterOS
// decodes %XX in a value, but takes '+' for a plus and not for a space, and a
// bare comma for "or": name=a,b finds a and b, name=a%2Cb the item "a,b".
func escapeRestQuery(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

// EscapeChars peterGo https://groups.google.com/g/golang-nuts/c/NiQiAahnl5E/m/U60Sm1of-_YJ
func EscapeChars(data []byte) []byte {
	var u = []byte(`\u0000`)
	//var u = []byte(`U+0000`)
	var res = make([]byte, 0, len(data))

	for i, ch := range data {
		if ch < 0x20 {
			res = append(res, u...)
			hex.Encode(res[len(res)-2:], data[i:i+1])
			continue
		}
		res = append(res, ch)
	}
	return res
}

// Obtain a version of RouterOS to automatically customize resource schemas.
func GetRouterOSVersion(m interface{}) (string, diag.Diagnostics) {
	res, err := ReadItems(nil, "/system/resource", m.(Client))
	if err != nil {
		return "", diag.FromErr(err)
	}

	// Resource not found.
	if len(*res) == 0 {
		return "", diag.Errorf("RouterOS version not found")
	}

	version, ok := (*res)[0]["version"]
	if !ok {
		return "", diag.Errorf("RouterOS version not found")
	}

	version = numericRouterOSVersion(version)
	if version == "" {
		return "", diag.Errorf("RouterOS version not found")
	}

	return version, nil
}

var reNumericVersion = regexp.MustCompile(`^(\d+\.){1,2}\d+|^\d+$`) // d.d | d.d.d | d

// numericRouterOSVersion returns the numeric part of a RouterOS version (7.26
// of 7.26rc2 and of "7.26 (stable)"), the form RouterOSVersion has. It returns
// "" for a text that does not start with a version.
func numericRouterOSVersion(version string) string {
	return reNumericVersion.FindString(version)
}

// dialAPI connects and logs in over the API within timeout. It returns the
// client and the connection under it, for the deadline of each request.
func dialAPI(address, username, password string, useTLS bool, tlsConf *tls.Config,
	timeout time.Duration) (*routeros.Client, net.Conn, error) {
	dialer := &net.Dialer{Timeout: timeout}
	var conn net.Conn
	var err error
	if useTLS {
		conn, err = tls.DialWithDialer(dialer, "tcp", address, tlsConf)
	} else {
		conn, err = dialer.Dial("tcp", address)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("could not connect to router os: %w", err)
	}
	if timeout > 0 {
		_ = conn.SetDeadline(time.Now().Add(timeout))
	}
	c, err := routeros.NewClient(conn)
	if err != nil {
		conn.Close()
		return nil, nil, fmt.Errorf("could not connect to router os: %w", err)
	}
	if err := c.Login(username, password); err != nil {
		c.Close()
		return nil, nil, fmt.Errorf("could not login: %w", err)
	}
	_ = conn.SetDeadline(time.Time{})
	return c, conn, nil
}

// restTransport builds the transport of the REST client. A custom transport
// does not have the proxy of http.DefaultTransport: the proxy environment
// variables apply only when proxy_from_environment asks for them. They are
// read when the provider is configured; http.ProxyFromEnvironment reads them
// once per process. Loopback addresses never go through the proxy.
func restTransport(tlsConf *tls.Config, proxyFromEnvironment bool) *http.Transport {
	tr := &http.Transport{TLSClientConfig: tlsConf}
	if proxyFromEnvironment {
		proxy := httpproxy.FromEnvironment().ProxyFunc()
		tr.Proxy = func(r *http.Request) (*url.URL, error) {
			return proxy(r.URL)
		}
	}
	return tr
}
