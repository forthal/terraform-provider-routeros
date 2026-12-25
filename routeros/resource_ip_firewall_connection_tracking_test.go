package routeros

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testIPConnectionTracking = "routeros_ip_firewall_connection_tracking.data"

func TestAccIPConnectionTrackingTest_basic(t *testing.T) {
	testRestoreItem(t, "/ip/firewall/connection/tracking", nil, "enabled", "generic-timeout", "icmp-timeout",
		"loose-tcp-tracking", "tcp-close-timeout", "tcp-close-wait-timeout", "tcp-established-timeout",
		"tcp-fin-wait-timeout", "tcp-last-ack-timeout", "tcp-max-retrans-timeout", "tcp-syn-received-timeout",
		"tcp-syn-sent-timeout", "tcp-time-wait-timeout", "tcp-unacked-timeout", "udp-stream-timeout", "udp-timeout")
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{

				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					// we can set all fields to non default
					{
						Config: testAccIPConnectionTrackingFullConfig(),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testIPConnectionTracking, "active_ipv4", "true"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "active_ipv6", "true"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "enabled", "yes"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "generic_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "icmp_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "loose_tcp_tracking", "false"),
							// resource.TestCheckResourceAttr(testIPConnectionTracking, "max_entries", "419840"), ROS 7.16 - 337920
							resource.TestCheckResourceAttr(testIPConnectionTracking, "tcp_close_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "tcp_close_wait_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "tcp_established_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "tcp_fin_wait_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "tcp_last_ack_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "tcp_max_retrans_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "tcp_syn_received_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "tcp_syn_sent_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "tcp_time_wait_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "tcp_unacked_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "udp_stream_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "udp_timeout", "3m"),
						),
					},

					// Empty resource don't override the settings
					{
						Config: testAccIPConnectionTrackingEmptyConfig(),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testIPConnectionTracking, "active_ipv4", "true"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "active_ipv6", "true"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "enabled", "yes"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "generic_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "icmp_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "loose_tcp_tracking", "false"),
							// resource.TestCheckResourceAttr(testIPConnectionTracking, "max_entries", "419840"), ROS 7.16 - 337920
							resource.TestCheckResourceAttr(testIPConnectionTracking, "tcp_close_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "tcp_close_wait_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "tcp_established_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "tcp_fin_wait_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "tcp_last_ack_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "tcp_max_retrans_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "tcp_syn_received_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "tcp_syn_sent_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "tcp_time_wait_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "tcp_unacked_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "udp_stream_timeout", "3m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "udp_timeout", "3m"),
						),
					},
					{
						Config: strings.Replace(testAccIPConnectionTrackingFullConfig(), "loose_tcp_tracking = false",
							"loose_tcp_tracking = true", 1),
						Check: resource.TestCheckResourceAttr(testIPConnectionTracking, "loose_tcp_tracking", "true"),
					},
					// Left out while another setting changes: the router keeps it.
					{
						Config: strings.NewReplacer("loose_tcp_tracking = false", "", `udp_timeout = "3m"`, `udp_timeout = "4m"`).
							Replace(testAccIPConnectionTrackingFullConfig()),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testIPConnectionTracking, "udp_timeout", "4m"),
							resource.TestCheckResourceAttr(testIPConnectionTracking, "loose_tcp_tracking", "true"),
						),
					},
					{
						Config: testAccIPConnectionTrackingFullConfig(),
						Check:  resource.TestCheckResourceAttr(testIPConnectionTracking, "loose_tcp_tracking", "false"),
					},
				},
			})
		})
	}
}

func testAccIPConnectionTrackingEmptyConfig() string {
	return providerConfig + `
resource "routeros_ip_firewall_connection_tracking" "data" {
	
}

`
}

func testAccIPConnectionTrackingFullConfig() string {
	return providerConfig + `
resource "routeros_ip_firewall_connection_tracking" "data" {
    enabled = "yes"
    generic_timeout = "3m"
    icmp_timeout = "3m"
    loose_tcp_tracking = false
    tcp_close_timeout = "3m"
    tcp_close_wait_timeout = "3m"
    tcp_established_timeout = "3m"
    tcp_fin_wait_timeout = "3m"
    tcp_last_ack_timeout = "3m"
    tcp_max_retrans_timeout = "3m"
    tcp_syn_received_timeout = "3m"
    tcp_syn_sent_timeout = "3m"
    tcp_time_wait_timeout = "3m"
    tcp_unacked_timeout = "3m"
    udp_stream_timeout = "3m"
    udp_timeout = "3m"
}

`
}
