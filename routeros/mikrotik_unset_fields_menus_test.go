package routeros

// unsettableNeed is an item of another menu that has to be there first.
type unsettableNeed struct {
	path string
	item MikrotikItem
}

// unsettableMenu is an item to try the fields of unsettableFields on, and a value
// of each: "field=value", then the fields it needs set with it. %20 is a space.
type unsettableMenu struct {
	needs  []unsettableNeed
	item   MikrotikItem
	fields string
}

// The matchers of the firewall menus. A menu has some of them.
const firewallFields = `
	connection-bytes=1
	connection-limit=100,32 protocol=tcp
	connection-mark=no-mark
	connection-nat-state=dstnat
	connection-rate=0-1000
	connection-state=established
	connection-type=ftp
	content=none
	dscp=1
	dst-address=192.0.2.1
	dst-address-list=none
	dst-address-type=blackhole
	dst-limit=10,5,dst-address/1m
	dst-port=80 protocol=tcp
	fragment=no
	hotspot=auth
	icmp-options=8:0 protocol=icmp
	in-bridge-port=all-ethernet
	in-bridge-port-list=all
	in-interface=all-ethernet
	in-interface-list=all
	ingress-priority=1
	ipsec-policy=in,ipsec
	ipv4-options=any
	layer7-protocol=t047
	limit=10,5:packet
	nth=2,1
	out-bridge-port=all-ethernet
	out-bridge-port-list=all
	out-interface=all-ethernet
	out-interface-list=all
	packet-mark=no-mark
	packet-size=100-200
	per-connection-classifier=both-addresses:2/0
	port=80 protocol=tcp
	priority=1
	protocol=dccp
	psd=21,3s,3,1 protocol=tcp
	random=1
	routing-mark=main
	src-address=192.0.2.1
	src-address-list=none
	src-address-type=blackhole
	src-mac-address=02:00:00:00:01:01
	src-port=80 protocol=tcp
	tcp-flags=syn protocol=tcp
	tcp-mss=100-200 protocol=tcp
	time=1h-2h,mon
	tls-host=example.com protocol=tcp dst-port=443
	to-addresses=192.0.2.1
	to-ports=8080 protocol=tcp
	ttl=equal:5
`

const firewall6Fields = `
	connection-bytes=1
	connection-limit=100,64 protocol=tcp
	connection-mark=no-mark
	connection-nat-state=dstnat
	connection-rate=0-1000
	connection-state=established
	connection-type=ftp
	content=none
	dscp=1
	dst-address=2001:db8:1::/64
	dst-address-list=none
	dst-address-type=anycast
	dst-limit=10,5,dst-address/1m
	dst-port=80 protocol=tcp
	headers=ah
	hop-limit=equal:5
	icmp-options=128:0 protocol=icmpv6
	in-bridge-port=all-ethernet
	in-bridge-port-list=all
	in-interface=all-ethernet
	in-interface-list=all
	ingress-priority=1
	ipsec-policy=in,ipsec
	limit=10,5:packet
	nth=2,1
	out-bridge-port=all-ethernet
	out-bridge-port-list=all
	out-interface=all-ethernet
	out-interface-list=all
	packet-mark=no-mark
	packet-size=100-200
	per-connection-classifier=both-addresses:2/0
	port=80 protocol=tcp
	priority=1
	protocol=dccp
	random=1
	routing-mark=main
	src-address=2001:db8:1::/64
	src-address-list=none
	src-address-type=anycast
	src-mac-address=02:00:00:00:01:01
	src-port=80 protocol=tcp
	tcp-flags=syn protocol=tcp
	tcp-mss=100-200 protocol=tcp
	time=1h-2h,mon
	tls-host=example.com protocol=tcp dst-port=443
	to-address=2001:db8:1::/64
	to-ports=8080 protocol=tcp
`

var unsettableMenus = withGenerated(map[string]unsettableMenu{
	"/caps-man/access-list": {
		item: MikrotikItem{},
		fields: `
			action=accept
			allow-signal-out-of-range=always
			ap-tx-limit=1
			client-to-client-forwarding=yes
			client-tx-limit=1
			interface=all
			mac-address=02:00:00:00:01:01
			mac-address-mask=FF:FF:FF:00:00:00
			private-passphrase=t047t047
			radius-accounting=yes
			signal-range=-100..100
			ssid-regexp=t047
			time=1h-2h,mon
			vlan-id=1
			vlan-mode=use-tag
		`,
	},
	"/caps-man/channel": {
		item: MikrotikItem{"name": "t047"},
		fields: `
			band=2ghz-b
			control-channel-width=20mhz
			extension-channel=Ce
			frequency=2412
			reselect-interval=1h
			save-selected=yes
			secondary-frequency=disabled
			skip-dfs-channels=yes
			tx-power=1
		`,
	},
	"/caps-man/configuration": {
		needs: []unsettableNeed{
			{"/caps-man/channel", MikrotikItem{"name": "t047"}},
			{"/caps-man/datapath", MikrotikItem{"name": "t047"}},
			{"/caps-man/rates", MikrotikItem{"name": "t047"}},
			{"/caps-man/security", MikrotikItem{"name": "t047"}},
		},
		item: MikrotikItem{"name": "t047"},
		fields: `
			channel=t047
			country=no_country_set
			datapath=t047
			disconnect-timeout=3s
			distance=indoors
			frame-lifetime=1s
			guard-interval=long
			hide-ssid=yes
			hw-protection-mode=rts-cts
			hw-retries=1
			installation=indoor
			keepalive-frames=enabled
			load-balancing-group=t047
			max-sta-count=1
			mode=ap
			multicast-helper=full
			rates=t047
			rx-chains=1
			security=t047
			ssid=t047
			tx-chains=1
		`,
	},
	"/caps-man/datapath": {
		needs: []unsettableNeed{
			{"/interface/bridge", MikrotikItem{"name": "t047"}},
		},
		item: MikrotikItem{"name": "t047"},
		fields: `
			bridge=t047
			bridge-cost=1
			bridge-horizon=1
			client-to-client-forwarding=yes
			interface-list=all
			local-forwarding=yes
			vlan-id=1
			vlan-mode=use-tag
		`,
	},
	"/caps-man/interface": {
		needs: []unsettableNeed{
			{"/caps-man/channel", MikrotikItem{"name": "t047"}},
			{"/caps-man/configuration", MikrotikItem{"name": "t047"}},
			{"/caps-man/datapath", MikrotikItem{"name": "t047"}},
			{"/caps-man/rates", MikrotikItem{"name": "t047"}},
			{"/caps-man/security", MikrotikItem{"name": "t047"}},
		},
		item: MikrotikItem{"name": "t047", "disabled": "yes"},
		fields: `
			channel=t047
			configuration=t047
			datapath=t047
			rates=t047
			security=t047
		`,
	},
	"/caps-man/manager/interface": {
		item: MikrotikItem{"interface": "ether4", "disabled": "yes"},
	},
	"/caps-man/provisioning": {
		item: MikrotikItem{"disabled": "yes"},
	},
	"/caps-man/rates": {
		item: MikrotikItem{"name": "t047"},
		fields: `
			basic=6Mbps
			ht-basic-mcs=mcs-0
			ht-supported-mcs=mcs-0
			supported=6Mbps
			vht-basic-mcs=mcs0-7
			vht-supported-mcs=mcs0-7
		`,
	},
	"/caps-man/security": {
		item: MikrotikItem{"name": "t047"},
		fields: `
			authentication-types=wpa2-psk
			disable-pmkid=yes
			eap-methods=eap-tls
			eap-radius-accounting=yes
			encryption=aes-ccm
			group-encryption=aes-ccm
			passphrase=t047t047
		`,
	},
	"/container": {
		needs: []unsettableNeed{
			{"/interface/veth", MikrotikItem{"name": "t047", "address": "192.0.2.20/24"}},
		},
		item: MikrotikItem{"interface": "t047", "root-dir": "t047"},
		fields: `
			cmd=true
			dns=192.0.2.53
			entrypoint=/bin/sh
			healthcheck-cmd=true
			healthcheck-interval=30s
			healthcheck-retries=3
			healthcheck-start-interval=5s
			healthcheck-start-period=5s
			healthcheck-timeout=30s
			shell=/bin/sh
			stop-signal=9-SIGKILL
			user=nobody
			workdir=/tmp
		`,
	},
	"/container/envs": {
		item: MikrotikItem{"list": "t047", "key": "A", "value": "b"},
	},
	"/container/mounts": {
		item: MikrotikItem{"list": "t047", "dst": "/d"},
	},
	"/interface/6to4": {
		item: MikrotikItem{"name": "t047", "remote-address": "192.0.2.1", "disabled": "yes"},
		fields: `
			ipsec-secret=none
			keepalive=10s
		`,
	},
	"/interface/bonding": {
		item: MikrotikItem{"name": "t047", "slaves": "ether3,ether4", "disabled": "yes"},
		fields: `
			forced-mac-address=02:00:00:00:01:01
		`,
	},
	"/interface/bridge": {
		item: MikrotikItem{"name": "t047"},
		fields: `
			dhcp-agent-circuit-id=none
			dhcp-agent-remote-id=none
			dhcpv6-agent-circuit-id=none
			dhcpv6-agent-remote-id=none
		`,
	},
	"/interface/bridge/filter": {
		item: MikrotikItem{"chain": "t047", "action": "accept", "disabled": "yes"},
		fields: `
			arp-dst-mac-address=02:00:00:00:01:01/FF:FF:FF:FF:FF:FF mac-protocol=arp
			arp-gratuitous=yes mac-protocol=arp
			arp-hardware-type=1 mac-protocol=arp
			arp-opcode=arp-nak mac-protocol=arp
			arp-packet-type=0x800 mac-protocol=arp
			arp-src-address=192.0.2.1/32 mac-protocol=arp
			arp-src-mac-address=02:00:00:00:01:01/FF:FF:FF:FF:FF:FF mac-protocol=arp
			dst-address=192.0.2.1/32 mac-protocol=ip
			dst-mac-address=02:00:00:00:01:01/FF:FF:FF:FF:FF:FF
			dst-port=80 mac-protocol=ip ip-protocol=tcp
			in-bridge=bridge
			in-bridge-list=all
			in-interface=ether2
			in-interface-list=all
			ingress-priority=1
			ip-protocol=dccp mac-protocol=ip
			limit=10,5
			mac-protocol=802.2
			out-bridge=bridge
			out-bridge-list=all
			out-interface=ether2
			out-interface-list=all
			packet-mark=no-mark
			packet-type=broadcast
			src-address=192.0.2.1/32 mac-protocol=ip
			src-mac-address=02:00:00:00:01:01/FF:FF:FF:FF:FF:FF
			src-port=80 mac-protocol=ip ip-protocol=tcp
			stp-flags=topology-change mac-protocol=length dst-mac-address=01:80:C2:00:00:00/FF:FF:FF:FF:FF:FF
			stp-forward-delay=5 mac-protocol=length dst-mac-address=01:80:C2:00:00:00/FF:FF:FF:FF:FF:FF
			stp-hello-time=5 mac-protocol=length dst-mac-address=01:80:C2:00:00:00/FF:FF:FF:FF:FF:FF
			stp-max-age=5 mac-protocol=length dst-mac-address=01:80:C2:00:00:00/FF:FF:FF:FF:FF:FF
			stp-port=5 mac-protocol=length dst-mac-address=01:80:C2:00:00:00/FF:FF:FF:FF:FF:FF
			stp-root-address=02:00:00:00:01:01/FF:FF:FF:FF:FF:FF mac-protocol=length dst-mac-address=01:80:C2:00:00:00/FF:FF:FF:FF:FF:FF
			stp-root-cost=5 mac-protocol=length dst-mac-address=01:80:C2:00:00:00/FF:FF:FF:FF:FF:FF
			stp-root-priority=5 mac-protocol=length dst-mac-address=01:80:C2:00:00:00/FF:FF:FF:FF:FF:FF
			stp-sender-address=02:00:00:00:01:01/FF:FF:FF:FF:FF:FF mac-protocol=length dst-mac-address=01:80:C2:00:00:00/FF:FF:FF:FF:FF:FF
			stp-sender-priority=5 mac-protocol=length dst-mac-address=01:80:C2:00:00:00/FF:FF:FF:FF:FF:FF
			stp-type=config mac-protocol=length dst-mac-address=01:80:C2:00:00:00/FF:FF:FF:FF:FF:FF
			tls-host=example.com mac-protocol=ip ip-protocol=tcp dst-port=443
			vlan-encap=ip mac-protocol=vlan
			vlan-id=5 mac-protocol=vlan
			vlan-priority=1 mac-protocol=vlan
		`,
	},
	"/interface/bridge/host": {
		item: MikrotikItem{"bridge": "bridge", "interface": "ether4", "mac-address": "02:00:00:00:01:03"},
		fields: `
			vid=1
		`,
	},
	"/interface/bridge/msti": {
		needs: []unsettableNeed{
			{"/interface/bridge", MikrotikItem{"name": "t047m", "protocol-mode": "mstp", "vlan-filtering": "yes"}},
		},
		item: MikrotikItem{"bridge": "t047m", "identifier": "1", "vlan-mapping": "10"},
	},
	"/interface/bridge/port": {
		item: MikrotikItem{"bridge": "bridge", "interface": "ether4", "disabled": "yes"},
		fields: `
			internal-path-cost=1
			path-cost=1
		`,
	},
	"/interface/bridge/port/mst-override": {
		needs: []unsettableNeed{
			{"/interface/bridge", MikrotikItem{"name": "t047m", "protocol-mode": "mstp", "vlan-filtering": "yes"}},
			{"/interface/bridge/msti", MikrotikItem{"bridge": "t047m", "identifier": "1", "vlan-mapping": "10"}},
			{"/interface/bridge/port", MikrotikItem{"bridge": "t047m", "interface": "ether4"}},
		},
		item: MikrotikItem{"interface": "ether4", "identifier": "1"},
		fields: `
			internal-path-cost=1
		`,
	},
	"/interface/bridge/vlan": {
		item: MikrotikItem{"bridge": "bridge", "vlan-ids": "47"},
	},
	"/interface/dot1x/client": {
		item: MikrotikItem{"interface": "ether4", "eap-methods": "eap-peap", "identity": "t", "disabled": "yes"},
	},
	"/interface/dot1x/server": {
		item: MikrotikItem{"interface": "ether4", "disabled": "yes"},
		fields: `
			guest-vlan-id=1
			reauth-period=1m
			reject-vlan-id=1
			server-fail-vlan-id=1
		`,
	},
	"/interface/eoip": {
		item: MikrotikItem{"name": "t047", "remote-address": "192.0.2.1", "tunnel-id": "47", "allow-fast-path": "no", "disabled": "yes"},
		fields: `
			ipsec-secret=none
			keepalive=10s
		`,
	},
	"/interface/gre": {
		item: MikrotikItem{"name": "t047", "remote-address": "192.0.2.1", "allow-fast-path": "no", "disabled": "yes"},
		fields: `
			ipsec-secret=none
			keepalive=10s
		`,
	},
	"/interface/gre6": {
		item: MikrotikItem{"name": "t047", "remote-address": "2001:db8::1", "disabled": "yes"},
		fields: `
			ipsec-secret=none
			keepalive=10s
		`,
	},
	"/interface/ipip": {
		item: MikrotikItem{"name": "t047", "remote-address": "192.0.2.1", "allow-fast-path": "no", "disabled": "yes"},
		fields: `
			ipsec-secret=none
			keepalive=10s
		`,
	},
	"/interface/ipipv6": {
		item: MikrotikItem{"name": "t047", "remote-address": "2001:db8::1", "disabled": "yes"},
		fields: `
			ipsec-secret=none
			keepalive=10s
		`,
	},
	"/interface/l2tp-client": {
		item: MikrotikItem{"name": "t047", "connect-to": "192.0.2.1", "user": "u", "disabled": "yes"},
	},
	"/interface/l2tp-ether": {
		item: MikrotikItem{"name": "t047", "connect-to": "192.0.2.1", "circuit-id": "t047", "disabled": "yes"},
		fields: `
			mac-address=02:00:00:00:01:01
		`,
	},
	"/interface/list": {
		item: MikrotikItem{"name": "t047"},
	},
	"/interface/list/member": {
		item: MikrotikItem{"list": "list", "interface": "ether4"},
	},
	"/interface/lte/apn": {
		item: MikrotikItem{"name": "t047", "apn": "t"},
	},
	"/interface/macvlan": {
		item: MikrotikItem{"name": "t047", "interface": "ether4", "disabled": "yes"},
	},
	"/interface/ovpn-client": {
		item: MikrotikItem{"name": "t047", "connect-to": "192.0.2.1", "user": "u", "disabled": "yes"},
	},
	"/interface/ovpn-server": {
		item: MikrotikItem{"name": "t047", "user": "u", "disabled": "yes"},
	},
	"/interface/ovpn-server/server": {
		item: MikrotikItem{"name": "t047", "certificate": "ssl", "port": "11947", "disabled": "yes"},
	},
	"/interface/pppoe-client": {
		item: MikrotikItem{"name": "t047", "interface": "ether4", "disabled": "yes"},
		fields: `
			host-uniq=00FF
		`,
	},
	"/interface/pppoe-server": {
		item: MikrotikItem{"name": "t047", "user": "u", "service": "", "disabled": "yes"},
	},
	"/interface/pppoe-server/server": {
		item: MikrotikItem{"interface": "ether4", "service-name": "t047", "disabled": "yes"},
	},
	"/interface/sstp-client": {
		item: MikrotikItem{"name": "t047", "connect-to": "192.0.2.1", "user": "u", "disabled": "yes"},
	},
	"/interface/veth": {
		item: MikrotikItem{"name": "t047", "address": "192.0.2.9/24"},
	},
	"/interface/vlan": {
		item: MikrotikItem{"name": "t047", "vlan-id": "47", "interface": "ether4", "disabled": "yes"},
		fields: `
			forced-mac-address=02:00:00:00:01:01
		`,
	},
	"/interface/vrrp": {
		item: MikrotikItem{"name": "t047", "interface": "ether4", "vrid": "47", "disabled": "yes"},
	},
	"/interface/vxlan": {
		item: MikrotikItem{"name": "t047", "vni": "4711", "disabled": "yes"},
		fields: `
			bridge=bridge
			group=239.0.0.1 interface=ether4
			interface=ether4 group=239.0.0.1
			local-address=192.0.2.1
		`,
	},
	"/interface/vxlan/vteps": {
		needs: []unsettableNeed{
			{"/interface/vxlan", MikrotikItem{"name": "t047v", "vni": "4712", "disabled": "yes"}},
		},
		item: MikrotikItem{"interface": "t047v", "remote-ip": "192.0.2.1"},
	},
	"/interface/wifi": {
		needs: []unsettableNeed{
			{"/interface/wifi/aaa", MikrotikItem{"name": "t047"}},
			{"/interface/wifi/channel", MikrotikItem{"name": "t047"}},
			{"/interface/wifi/datapath", MikrotikItem{"name": "t047"}},
			{"/interface/wifi/interworking", MikrotikItem{"name": "t047"}},
			{"/interface/wifi/security", MikrotikItem{"name": "t047"}},
			{"/interface/wifi/steering", MikrotikItem{"name": "t047"}},
			{"/interface/wifi/configuration", MikrotikItem{"name": "t047"}},
		},
		item: MikrotikItem{"name": "t047", "master-interface": "wifi1", "disabled": "yes"},
		fields: `
			aaa=t047
			arp=disabled
			channel=t047
			configuration=t047
			datapath=t047
			disable-running-check=yes
			interworking=t047
			l2mtu=1560
			mtu=1400
			security=t047
			steering=t047
		`,
	},
	"/interface/wifi/aaa": {
		item: MikrotikItem{"name": "t047", "disabled": "yes"},
		fields: `
			called-format=none
			calling-format=none
			interim-update=disabled
			mac-caching=disabled
			nas-identifier=none
			password-format=none
			username-format=none
		`,
	},
	"/interface/wifi/access-list": {
		item: MikrotikItem{"disabled": "yes"},
		fields: `
			action=accept
			allow-signal-out-of-range=always
			client-isolation=yes
			interface=all
			mac-address=02:00:00:00:01:01
			mac-address-mask=02:00:00:00:01:01
			passphrase=none
			radius-accounting=yes
			signal-range=1
			ssid-regexp=none
			time=1h-2h
			vlan-id=1
		`,
	},
	"/interface/wifi/channel": {
		item: MikrotikItem{"name": "t047", "disabled": "yes"},
		fields: `
			band=2ghz-ax
			deprioritize-unii-3-4=yes
			frequency=2412
			reselect-interval=10s
			reselect-time=01:00:00..01:30:00
			secondary-frequency=1
			skip-dfs-channels=10min-cac
			width=1/2/4/8mhz
		`,
	},
	"/interface/wifi/configuration": {
		needs: []unsettableNeed{
			{"/interface/wifi/aaa", MikrotikItem{"name": "t047"}},
			{"/interface/wifi/channel", MikrotikItem{"name": "t047"}},
			{"/interface/wifi/datapath", MikrotikItem{"name": "t047"}},
			{"/interface/wifi/interworking", MikrotikItem{"name": "t047"}},
			{"/interface/wifi/security", MikrotikItem{"name": "t047"}},
			{"/interface/wifi/steering", MikrotikItem{"name": "t047"}},
		},
		item: MikrotikItem{"name": "t047", "disabled": "yes"},
		fields: `
			aaa=t047
			antenna-gain=1
			beacon-interval=1
			chains=1
			channel=t047
			country=Afghanistan
			datapath=t047
			dtim-period=1
			hide-ssid=yes
			interworking=t047
			manager=capsman
			mode=ap
			multicast-enhance=disabled
			qos-classifier=dscp-high-3-bits
			security=t047
			ssid=none
			steering=t047
			tx-chains=1
			tx-power=1
		`,
	},
	"/interface/wifi/datapath": {
		item: MikrotikItem{"name": "t047", "disabled": "yes"},
		fields: `
			bridge=none
			bridge-cost=1
			bridge-horizon=none
			client-isolation=yes
			interface-list=all
			traffic-processing=on-cap
			vlan-id=1
		`,
	},
	"/interface/wifi/interworking": {
		item: MikrotikItem{"name": "t047", "disabled": "yes"},
		fields: `
			3gpp-info=260/01
			authentication-types=dns-redirection
			connection-capabilities=1
			domain-names=t012a
			esr=yes
			hessid=02:00:00:00:01:01
			hotspot20=yes
			hotspot20-dgaf=yes
			internet=yes
			ipv4-availability=double-nated
			ipv6-availability=available
			network-type=emergency-only
			operational-classes=1
			operator-names=t012a
			realms=t012a
			3gpp-info-raw=0102030400
			realms-raw=00045465737401020d00
			roaming-ois=t012a
			uesa=yes
			venue=assembly-amphitheater
			venue-names=t012a
			wan-at-capacity=yes
			wan-downlink=1
			wan-downlink-load=1
			wan-measurement-duration=1
			wan-status=down
			wan-symmetric=yes
			wan-uplink=1
			wan-uplink-load=1
		`,
	},
	"/interface/wifi/provisioning": {
		needs: []unsettableNeed{
			{"/interface/wifi/configuration", MikrotikItem{"name": "t047"}},
		},
		item: MikrotikItem{"action": "none", "disabled": "yes"},
		fields: `
			address-ranges=192.0.2.1-192.0.2.10
			common-name-regexp=none
			identity-regexp=none
			master-configuration=t047
			radio-mac=02:00:00:00:01:01
			slave-configurations=t047
			supported-bands=2ghz-ax
		`,
	},
	"/interface/wifi/security": {
		item: MikrotikItem{"name": "t047", "disabled": "yes"},
		fields: `
			authentication-types=owe
			connect-group=none
			connect-priority=1
			dh-groups=19
			disable-pmkid=yes
			eap-accounting=yes
			eap-anonymous-identity=none
			eap-certificate-mode=dont-verify-certificate
			eap-methods=peap
			eap-password=none
			eap-tls-certificate=ssl
			eap-username=none
			encryption=ccmp
			ft=yes
			ft-mobility-domain=0
			ft-nas-identifier=none
			ft-over-ds=yes
			ft-preserve-vlanid=yes
			ft-r0-key-lifetime=1m
			ft-reassociation-deadline=0s
			group-encryption=ccmp
			group-key-update=1m
			management-encryption=cmac
			management-protection=allowed
			multi-passphrase-group=none
			owe-transition-interface=auto
			passphrase=none
			sae-anti-clogging-threshold=disabled
			sae-max-failure-rate=disabled
			sae-pwe=both
			wps=disable
		`,
	},
	"/interface/wifi/security/multi-passphrase": {
		item: MikrotikItem{"group": "t047", "passphrase": "t047-probe-secret", "disabled": "yes"},
		fields: `
			expires=2030-01-01%2000:00:00
			isolation=yes
			vlan-id=1
		`,
	},
	"/interface/wifi/steering": {
		item: MikrotikItem{"name": "t047", "disabled": "yes"},
		fields: `
			neighbor-group=t012a
			rrm=yes
			wnm=yes
		`,
	},
	"/interface/wireguard": {
		item: MikrotikItem{"name": "t047", "disabled": "yes"},
	},
	"/interface/wireguard/peers": {
		item: MikrotikItem{"interface": "wg1", "public-key": "yGXQ7Y0p9ny/nrfx4z8dQ7S0mUHkV79+oF5yCkuGSQ4=", "allowed-address": "192.0.2.0/24", "disabled": "yes"},
		fields: `
			client-address=192.0.2.2/32
			client-allowed-address=192.0.2.0/24
			client-dns=192.0.2.53
			client-listen-port=1
		`,
	},
	"/interface/wireless/access-list": {
		item: MikrotikItem{"disabled": "yes"},
		fields: `
			time=1h-2h,mon
		`,
	},
	"/interface/wireless/security-profiles": {
		item: MikrotikItem{"name": "t047"},
	},
	"/ip/address": {
		item: MikrotikItem{"address": "192.0.2.1/24", "interface": "ether4", "disabled": "yes"},
	},
	"/ip/arp": {
		item: MikrotikItem{"address": "192.0.2.1", "interface": "ether4", "disabled": "yes"},
	},
	"/ip/dhcp-client": {
		item: MikrotikItem{"interface": "ether4", "disabled": "yes"},
		fields: `
			dhcp-options=clientid
		`,
	},
	"/ip/dhcp-client/option": {
		item: MikrotikItem{"name": "t047", "code": "60", "value": "'x'"},
	},
	"/ip/dhcp-relay": {
		item: MikrotikItem{"name": "t047", "interface": "ether4", "dhcp-server": "192.0.2.1", "disabled": "yes"},
	},
	"/ip/dhcp-server": {
		item: MikrotikItem{"name": "t047", "interface": "ether4", "disabled": "yes"},
	},
	"/ip/dhcp-server/lease": {
		item: MikrotikItem{"address": "192.0.2.9", "mac-address": "02:00:00:00:01:03"},
		fields: `
			allow-dual-stack-queue=yes
			insert-queue-before=bottom
			parent-queue=none
			queue-type=default-small
		`,
	},
	"/ip/dhcp-server/matcher": {
		needs: []unsettableNeed{
			{"/ip/pool", MikrotikItem{"name": "t047p", "ranges": "192.0.2.1-192.0.2.2"}},
		},
		item: MikrotikItem{"name": "t047", "server": "all", "code": "60", "value": "x", "matching-type": "exact", "address-pool": "t047p", "disabled": "yes"},
	},
	"/ip/dhcp-server/network": {
		item: MikrotikItem{"address": "192.0.2.0/24"},
		fields: `
			next-server=192.0.2.1
		`,
	},
	"/ip/dhcp-server/option": {
		item: MikrotikItem{"name": "t047", "code": "60", "value": "'x'"},
	},
	"/ip/dhcp-server/option/sets": {
		needs: []unsettableNeed{
			{"/ip/dhcp-server/option", MikrotikItem{"name": "t047o", "code": "60", "value": "'x'"}},
		},
		item: MikrotikItem{"name": "t047", "options": "t047o"},
	},
	"/ip/dns/adlist": {
		item: MikrotikItem{"url": "http://192.0.2.1/x", "ssl-verify": "no", "disabled": "yes"},
	},
	"/ip/dns/forwarders": {
		item: MikrotikItem{"name": "t047", "dns-servers": "192.0.2.1", "disabled": "yes"},
	},
	"/ip/dns/static": {
		item: MikrotikItem{"name": "t047.example", "address": "192.0.2.1", "disabled": "yes"},
	},
	"/ip/firewall/address-list": {
		item: MikrotikItem{"list": "t047", "address": "192.0.2.1", "disabled": "yes"},
	},
	"/ip/firewall/filter": {
		needs: []unsettableNeed{
			{"/ip/firewall/layer7-protocol", MikrotikItem{"name": "t047", "regexp": "t047"}},
		},
		item:   MikrotikItem{"chain": "t047", "action": "accept", "disabled": "yes"},
		fields: firewallFields,
	},
	"/ip/firewall/layer7-protocol": {
		item: MikrotikItem{"name": "t047", "regexp": "x"},
	},
	"/ip/firewall/mangle": {
		needs: []unsettableNeed{
			{"/ip/firewall/layer7-protocol", MikrotikItem{"name": "t047", "regexp": "t047"}},
		},
		item:   MikrotikItem{"chain": "t047", "action": "accept", "disabled": "yes"},
		fields: firewallFields,
	},
	"/ip/firewall/nat": {
		needs: []unsettableNeed{
			{"/ip/firewall/layer7-protocol", MikrotikItem{"name": "t047", "regexp": "t047"}},
		},
		item:   MikrotikItem{"chain": "t047", "action": "accept", "disabled": "yes"},
		fields: firewallFields,
	},
	"/ip/firewall/raw": {
		item:   MikrotikItem{"chain": "t047", "action": "accept", "disabled": "yes"},
		fields: firewallFields,
	},
	"/ip/hotspot/ip-binding": {
		item: MikrotikItem{"address": "192.0.2.1", "disabled": "yes"},
	},
	"/ip/hotspot/user": {
		item: MikrotikItem{"name": "t047", "disabled": "yes"},
	},
	"/ip/hotspot/user/profile": {
		item: MikrotikItem{"name": "t047"},
		fields: `
			idle-timeout=none
			insert-queue-before=bottom
			keepalive-timeout=none
			parent-queue=none
			queue-type=default-small
		`,
	},
	"/ip/hotspot/walled-garden": {
		needs: []unsettableNeed{
			{"/ip/hotspot", MikrotikItem{"name": "t047", "interface": "ether4", "disabled": "yes"}},
		},
		item: MikrotikItem{"disabled": "yes"},
		fields: `
			dst-host=none
			dst-port=1
			method=CONNECT
			path=::
			server=t047
			src-address=192.0.2.1
		`,
	},
	"/ip/hotspot/walled-garden/ip": {
		needs: []unsettableNeed{
			{"/ip/hotspot", MikrotikItem{"name": "t047", "interface": "ether4", "disabled": "yes"}},
		},
		item: MikrotikItem{"disabled": "yes"},
		fields: `
			dst-address=192.0.2.1
			dst-address-list=none
			dst-port=80 protocol=tcp
			protocol=dccp
			server=t047
			src-address=192.0.2.1
			src-address-list=none
		`,
	},
	"/ip/ipsec/identity": {
		needs: []unsettableNeed{
			{"/ip/ipsec/peer", MikrotikItem{"name": "t047", "address": "192.0.2.1/32", "exchange-mode": "ike2", "disabled": "yes"}},
		},
		item: MikrotikItem{"peer": "t047", "secret": "t047secret", "disabled": "yes"},
	},
	"/ip/ipsec/peer": {
		item: MikrotikItem{"name": "t047", "address": "192.0.2.1/32", "exchange-mode": "ike2", "disabled": "yes"},
	},
	"/ip/ipsec/policy": {
		needs: []unsettableNeed{
			{"/ip/ipsec/peer", MikrotikItem{"name": "t047", "address": "192.0.2.1/32", "exchange-mode": "ike2", "disabled": "yes"}},
		},
		item: MikrotikItem{"peer": "t047", "tunnel": "yes", "src-address": "192.0.2.0/24", "dst-address": "198.51.100.0/24", "disabled": "yes"},
	},
	"/ip/ipsec/proposal": {
		item: MikrotikItem{"name": "t047", "disabled": "yes"},
	},
	"/ip/nat-pmp/interfaces": {
		item: MikrotikItem{"interface": "ether4", "type": "internal", "disabled": "yes"},
		fields: `
			forced-ip=192.0.2.1
		`,
	},
	"/ip/pool": {
		item: MikrotikItem{"name": "t047", "ranges": "192.0.2.1-192.0.2.2"},
	},
	"/ip/route": {
		item: MikrotikItem{"dst-address": "198.51.100.0/24", "gateway": "192.0.2.1", "disabled": "yes"},
		fields: `
			blackhole=yes
			check-gateway=arp
			distance=1
			gateway=bridge
			pref-src=192.0.2.1
			scope=1
			target-scope=1
			vrf-interface=bridge
		`,
	},
	"/ip/tftp": {
		item: MikrotikItem{"req-filename": "t047", "disabled": "yes"},
	},
	"/ip/upnp/interfaces": {
		item: MikrotikItem{"interface": "ether4", "type": "internal", "disabled": "yes"},
		fields: `
			forced-ip=192.0.2.1
		`,
	},
	"/ip/vrf": {
		item: MikrotikItem{"name": "t047", "interfaces": "ether4", "disabled": "yes"},
	},
	"/ipv6/address": {
		item: MikrotikItem{"address": "2001:db8:47::1/64", "interface": "ether4", "advertise": "no", "disabled": "yes"},
	},
	"/ipv6/dhcp-client": {
		item: MikrotikItem{"interface": "ether4", "request": "prefix", "pool-name": "t047", "disabled": "yes"},
		fields: `
			custom-iana-id=1
			custom-iapd-id=1
			pool-prefix-length=64
		`,
	},
	"/ipv6/dhcp-client/option": {
		item: MikrotikItem{"name": "t047", "code": "60", "value": "'x'"},
	},
	"/ipv6/dhcp-server": {
		item: MikrotikItem{"name": "t047", "interface": "ether4", "disabled": "yes"},
	},
	"/ipv6/dhcp-server/option": {
		item: MikrotikItem{"name": "t047", "code": "60", "value": "'x'"},
	},
	"/ipv6/dhcp-server/option/sets": {
		needs: []unsettableNeed{
			{"/ipv6/dhcp-server/option", MikrotikItem{"name": "t047o", "code": "60", "value": "'x'"}},
		},
		item: MikrotikItem{"name": "t047", "options": "t047o"},
	},
	"/ipv6/firewall/address-list": {
		item: MikrotikItem{"list": "t047", "address": "2001:db8::1", "disabled": "yes"},
	},
	"/ipv6/firewall/filter": {
		item:   MikrotikItem{"chain": "t047", "action": "accept", "disabled": "yes"},
		fields: firewall6Fields,
	},
	"/ipv6/firewall/mangle": {
		item:   MikrotikItem{"chain": "t047", "action": "accept", "disabled": "yes"},
		fields: firewall6Fields,
	},
	"/ipv6/firewall/nat": {
		item:   MikrotikItem{"chain": "t047", "action": "accept", "disabled": "yes"},
		fields: firewall6Fields,
	},
	"/ipv6/nd": {
		item: MikrotikItem{"interface": "ether4", "disabled": "yes"},
		fields: `
			dns=2001:db8::1
			pref64=2001:db8:1::/64
		`,
	},
	"/ipv6/nd/prefix": {
		item: MikrotikItem{"prefix": "2001:db8:47::/64", "interface": "ether4", "disabled": "yes"},
	},
	"/ipv6/pool": {
		item: MikrotikItem{"name": "t047", "prefix": "2001:db8:47::/48", "prefix-length": "64"},
	},
	"/ipv6/route": {
		item: MikrotikItem{"dst-address": "2001:db8:47::/64", "gateway": "2001:db8::1", "disabled": "yes"},
		fields: `
			blackhole=yes
			check-gateway=arp
			distance=1
			gateway=bridge
			pref-src=2001:db8::1
			scope=1
			target-scope=1
			vrf-interface=bridge
		`,
	},
	"/ppp/profile": {
		item: MikrotikItem{"name": "t047"},
		fields: `
			bridge=bridge
			bridge-horizon=1
			bridge-path-cost=1
			bridge-port-priority=0x80
			dhcpv6-lease-time=0s
			dhcpv6-use-radius=yes
			dns-server=192.0.2.1
			idle-timeout=0s
			incoming-filter=forward
			insert-queue-before=bottom
			interface-list=all
			local-address=dhcp
			outgoing-filter=forward
			parent-queue=none
			queue-type=default-small
			rate-limit=none
			remote-address=dhcp
			remote-ipv6-prefix-reuse=yes
			session-timeout=0s
			wins-server=192.0.2.1
		`,
	},
	"/ppp/secret": {
		item: MikrotikItem{"name": "t047", "disabled": "yes"},
		fields: `
			local-address=192.0.2.1
			remote-address=192.0.2.1
			remote-ipv6-prefix=2001:db8:1::/64
		`,
	},
	"/queue/simple": {
		item: MikrotikItem{"name": "t047", "target": "192.0.2.1/32", "disabled": "yes"},
		fields: `
			dst=bridge
			target=bridge
			time=1h-2h,mon
		`,
	},
	"/queue/tree": {
		item: MikrotikItem{"name": "t047", "parent": "global", "disabled": "yes"},
	},
	"/radius": {
		item: MikrotikItem{"address": "192.0.2.1", "service": "login", "disabled": "yes"},
	},
	"/routing/bfd/configuration": {
		item: MikrotikItem{"disabled": "yes"},
		fields: `
			address-list=none
			addresses=2001:db8:1::/64
			forbid-bfd=yes
			interfaces=all
			min-rx=1m
			min-tx=1m
			multiplier=1
			vrf=main
		`,
	},
	"/routing/bgp/connection": {
		needs: []unsettableNeed{
			{"/routing/bgp/instance", MikrotikItem{"name": "t047", "as": "65000", "disabled": "yes"}},
		},
		item: MikrotikItem{"name": "t047", "instance": "t047", "local.role": "ebgp", "remote.address": "192.0.2.1", "disabled": "yes"},
		fields: `
			afi=evpn
			as=1
			cisco-vpls-nlri-len-fmt=auto-bits
			hold-time=infinity
			input.accept-communities=none
			keepalive-time=1m
			local.address=bridge
			multihop=yes
			nexthop-choice=force-self
			output.add-path=ip
			remote.address=bridge
			routing-table=main
			save-to=none
			tcp-md5-key=none
			templates=default
			use-bfd=yes
			vrf=main
		`,
	},
	"/routing/bgp/evpn": {
		needs: []unsettableNeed{
			{"/routing/bgp/instance", MikrotikItem{"name": "t047", "as": "65000", "disabled": "yes"}},
		},
		item: MikrotikItem{"name": "t047", "instance": "t047", "disabled": "yes"},
		fields: `
			export.route-targets=65000:1
			import.route-targets=65000:1
			name=none
			rd=65000:1
			vni=1
			vrf=main
		`,
	},
	"/routing/bgp/instance": {
		item: MikrotikItem{"name": "t047", "as": "65000", "disabled": "yes"},
		fields: `
			always-compare-med=yes
			as=1
			cluster-id=192.0.2.1
			ignore-as-path-len=yes
			multipath=1
			router-id=main
			routing-table=main
			vrf=main
		`,
	},
	"/routing/bgp/template": {
		item: MikrotikItem{"name": "t047", "as": "65000"},
		fields: `
			afi=evpn
			as=1
			cisco-vpls-nlri-len-fmt=auto-bits
			hold-time=infinity
			input.accept-communities=none
			keepalive-time=1m
			multihop=yes
			nexthop-choice=force-self
			output.add-path=ip
			routing-table=main
			save-to=none
			templates=default
			use-bfd=yes
			vrf=main
		`,
	},
	"/routing/bgp/vpn": {
		needs: []unsettableNeed{
			{"/routing/bgp/instance", MikrotikItem{"name": "t047", "as": "65000", "disabled": "yes"}},
			{"/ip/vrf", MikrotikItem{"name": "t047", "interfaces": "ether4", "disabled": "yes"}},
		},
		item: MikrotikItem{"name": "t047", "instance": "t047", "route-distinguisher": "65000:1", "label-allocation-policy": "per-vrf", "vrf": "t047", "disabled": "yes"},
		fields: `
			export.filter-chain=none
			import.filter-chain=none
			name=none
		`,
	},
	"/routing/filter/rule": {
		item: MikrotikItem{"chain": "t047", "rule": "accept", "disabled": "yes"},
	},
	"/routing/id": {
		item: MikrotikItem{"name": "t047", "disabled": "yes"},
		fields: `
			id=192.0.2.1
			select-dynamic-id=any
			select-from-vrf=main
		`,
	},
	"/routing/igmp-proxy/interface": {
		item: MikrotikItem{"interface": "ether4", "disabled": "yes"},
	},
	"/routing/ospf/area": {
		needs: []unsettableNeed{
			{"/routing/ospf/instance", MikrotikItem{"name": "t047", "version": "2", "disabled": "yes"}},
		},
		item: MikrotikItem{"name": "t047", "instance": "t047", "disabled": "yes"},
		fields: `
			default-cost=1
			no-summaries=yes
			nssa-translator=candidate
		`,
	},
	"/routing/ospf/area/range": {
		needs: []unsettableNeed{
			{"/routing/ospf/instance", MikrotikItem{"name": "t047", "version": "2", "disabled": "yes"}},
			{"/routing/ospf/area", MikrotikItem{"name": "t047", "instance": "t047"}},
		},
		item: MikrotikItem{"area": "t047", "prefix": "192.0.2.0/24", "disabled": "yes"},
		fields: `
			cost=1
		`,
	},
	"/routing/ospf/instance": {
		item: MikrotikItem{"name": "t047", "version": "2", "disabled": "yes"},
		fields: `
			domain-id=65000:1
			domain-tag=1
			in-filter-chain=none
			mpls-te-address=2001:db8::1
			mpls-te-area=192.0.2.1
			originate-default=always
			out-filter-chain=none
			out-filter-select=none
			redistribute=bgp
			routing-table=main
			use-dn=no
		`,
	},
	"/routing/ospf/interface": {
		needs: []unsettableNeed{
			{"/routing/ospf/instance", MikrotikItem{"name": "t047", "version": "2", "disabled": "yes"}},
			{"/routing/ospf/area", MikrotikItem{"name": "t047", "instance": "t047"}},
		},
		item: MikrotikItem{"area": "t047", "type": "virtual-link", "disabled": "yes"},
		fields: `
			vlink-transit-area=t047
			address=bridge
			auth=md5
			auth-id=1
			auth-key=none
			instance-id=1
			interface=bridge
			passive=yes
			use-bfd=yes
			vlink-neighbor-id=192.0.2.1
		`,
	},
	"/routing/ospf/interface-template": {
		needs: []unsettableNeed{
			{"/routing/ospf/instance", MikrotikItem{"name": "t047", "version": "2", "disabled": "yes"}},
			{"/routing/ospf/area", MikrotikItem{"name": "t047", "instance": "t047"}},
		},
		item: MikrotikItem{"area": "t047", "disabled": "yes"},
		fields: `
			auth=md5
			auth-id=1
			auth-key=none
			interfaces=all
			networks=192.0.2.0/24
			passive=yes
			prefix-list=none
			use-bfd=yes
		`,
	},
	"/routing/rule": {
		item: MikrotikItem{"action": "lookup", "table": "main", "disabled": "yes"},
		fields: `
			chain=mangle
			dst-address=bridge
			interface=bridge
			min-prefix=1
			realm=1
			routing-mark=main
			src-address=bridge
		`,
	},
	"/routing/table": {
		item: MikrotikItem{"name": "t047", "disabled": "yes"},
	},
	"/snmp/community": {
		item: MikrotikItem{"name": "t047", "disabled": "yes"},
	},
	"/system/logging": {
		item: MikrotikItem{"topics": "calc", "action": "memory", "disabled": "yes"},
	},
	"/system/logging/action": {
		item: MikrotikItem{"name": "t047", "target": "memory"},
	},
	"/system/scheduler": {
		item: MikrotikItem{"name": "t047", "on-event": "#", "disabled": "yes"},
	},
	"/system/script": {
		item: MikrotikItem{"name": "t047", "source": "#"},
		fields: `
			policy=ftp
		`,
	},
	"/tool/netwatch": {
		item: MikrotikItem{"host": "192.0.2.1", "type": "simple", "disabled": "yes"},
		fields: `
			accept-icmp-time-exceeded=yes
			certificate=none
			check-certificate=yes
			dns-server=192.0.2.53 type=dns host=example.com
			down-script=none
			early-failure-detection=yes
			early-success-detection=yes
			http-codes=200
			http-host=example.com
			http-path=/a
			ignore-initial-down=yes
			ignore-initial-up=yes
			interval=1m
			packet-count=1
			packet-interval=1m
			packet-size=65535
			port=1
			record-type=A
			sni=example.com
			src-address=192.0.2.5
			start-delay=1m
			startup-delay=0s
			test-script=none
			thr-avg=1m
			thr-fail-count=1
			thr-http-time=1m
			thr-jitter=1m
			thr-loss-count=1
			thr-loss-percent=1
			thr-max=1m
			thr-resolve-time=1m
			thr-stdev=1m
			thr-tcp-conn-time=0
			timeout=1
			ttl=1
			up-script=none
		`,
	},
	"/tool/romon/port": {
		item: MikrotikItem{"interface": "ether4", "disabled": "yes"},
	},
	"/user": {
		item: MikrotikItem{"name": "t047", "group": "read", "password": "t047-Probe-only-9x", "disabled": "yes"},
	},
	"/user-manager/limitation": {
		item: MikrotikItem{"name": "t047"},
	},
	"/user-manager/profile": {
		item: MikrotikItem{"name": "t047", "validity": "unlimited"},
	},
	"/user-manager/profile-limitation": {
		needs: []unsettableNeed{
			{"/user-manager/limitation", MikrotikItem{"name": "t047"}},
			{"/user-manager/profile", MikrotikItem{"name": "t047", "validity": "unlimited"}},
		},
		item: MikrotikItem{"limitation": "t047", "profile": "t047"},
	},
	"/user-manager/router": {
		item: MikrotikItem{"name": "t047", "address": "192.0.2.47", "shared-secret": "t047", "disabled": "yes"},
	},
	"/user-manager/user": {
		item: MikrotikItem{"name": "t047", "disabled": "yes"},
	},
	"/user-manager/user/group": {
		item: MikrotikItem{"name": "t047"},
	},
	"/user/group": {
		item: MikrotikItem{"name": "t047", "policy": "read"},
	},
	"/zerotier": {
		item: MikrotikItem{"name": "t047", "port": "9995", "disabled": "yes"},
	},
	"/zerotier/controller": {
		item: MikrotikItem{"name": "t047", "instance": "zt1", "network": "0000000000000047", "disabled": "yes"},
	},
	"/zerotier/interface": {
		item: MikrotikItem{"name": "t047", "instance": "zt1", "network": "0000000000000001", "disabled": "yes"},
	},
}, generatedUnsettableMenus)
