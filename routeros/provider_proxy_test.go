package routeros

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// With proxy_from_environment the REST client goes through the proxy in
// HTTPS_PROXY. The provider connects to router.invalid, a name only the test
// proxy knows: it sends it to the test router. Without the attribute the
// client does not use the proxy, and the name does not resolve. (The test
// router listens on a loopback address, which never goes through a proxy.)
func TestAccProviderProxyFromEnvironment(t *testing.T) {
	router, err := url.Parse(os.Getenv("ROS_HOSTURL"))
	if err != nil || router.Scheme != "https" || router.Port() == "" {
		t.Skipf("needs an https:// ROS_HOSTURL with a port, have %q", os.Getenv("ROS_HOSTURL"))
	}
	if os.Getenv("ROS_CA_CERTIFICATE") != "" || os.Getenv("MIKROTIK_CA_CERTIFICATE") != "" {
		// router.invalid matches no certificate, and insecure, which the
		// test needs for it, cannot be set together with a CA certificate.
		t.Skip("connects to router.invalid with insecure, which a CA certificate rules out")
	}

	var connects atomic.Int32
	proxy := testConnectProxy(t, "router.invalid:"+router.Port(), router.Host, &connects)
	setProxyEnv(t, "http://"+proxy)

	config := func(proxyFromEnvironment bool) string {
		return fmt.Sprintf(`
provider "routeros" {
  hosturl                = "https://router.invalid:%s"
  insecure               = true
  proxy_from_environment = %v
}

data "routeros_system_resource" "test" {}
`, router.Port(), proxyFromEnvironment)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV5ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("data.routeros_system_resource.test", "version"),
					func(*terraform.State) error {
						if connects.Load() == 0 {
							return fmt.Errorf("no request went through the proxy")
						}
						return nil
					},
				),
			},
			{
				Config:      config(false),
				ExpectError: regexp.MustCompile(`router\.invalid`),
			},
		},
	})
}

// testConnectProxy starts an HTTP CONNECT proxy on a loopback address that
// takes tunnels to name only, sends them to target and counts them.
func testConnectProxy(t *testing.T, name, target string, connects *atomic.Int32) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })

	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				req, err := http.ReadRequest(bufio.NewReader(conn))
				if err != nil {
					return
				}
				if req.Method != http.MethodConnect || req.Host != name {
					fmt.Fprint(conn, "HTTP/1.1 403 Forbidden\r\n\r\n")
					return
				}
				upstream, err := net.Dial("tcp", target)
				if err != nil {
					fmt.Fprint(conn, "HTTP/1.1 502 Bad Gateway\r\n\r\n")
					return
				}
				defer upstream.Close()
				connects.Add(1)
				fmt.Fprint(conn, "HTTP/1.1 200 Connection established\r\n\r\n")
				go io.Copy(upstream, conn)
				io.Copy(conn, upstream)
			}()
		}
	}()
	return l.Addr().String()
}
