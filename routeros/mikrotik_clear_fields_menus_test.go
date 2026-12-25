package routeros

// clearedMenus are the arguments that RouterOS does not say it can unset, and those of
// unsetIsNotNew, on items of
// the menus as in unsettableMenus. After the bar is what clears each one on 7.25.3:
//
//   - unset (some of the menus with settings take it, but do not list it), empty, or
//     the value that means none or is the default;
//   - action: nothing while the action needs the argument, and with another one
//     RouterOS does not report it any more;
//   - required: the item, or one of this type or mode, cannot be without it: RouterOS
//     refuses an empty value, or keeps the old one (neededWith, and
//     TestAccClearNeededFields for the other types);
//   - never: nothing, whatever the rest of the item is;
//   - 0 before 7.25, unset: the first on older releases only;
//   - ?: not measured, or RouterOS never reports it. The test logs what it finds,
//     and the rule, if there is one, is in assumedWays, or in clearingWays for a
//     field of fromTraffic.
//
// clearingWays has the same for the provider: TestClearingRules compares them.
var clearedMenus = append([]clearedMenu{
	{path: "/ip/pool", item: MikrotikItem{"name": "t070", "ranges": "192.0.2.1-192.0.2.2"}, fields: `next-pool=dhcp | none`},
	{path: "/radius", item: MikrotikItem{"address": "192.0.2.1", "service": "ppp", "disabled": "yes"}, fields: `
		src-address=192.0.2.2 | 0.0.0.0
		called-id=t070 | empty
		domain=t070 | empty
		realm=t070 | empty
		secret=t070 | empty
		service=hotspot | empty`},
	{path: "/interface/wifi/capsman", needs: []unsettableNeed{{"/certificate", MikrotikItem{"name": "t070", "common-name": "t070", "key-size": "prime256v1"}}}, fields: `
		ca-certificate=t070 | unset
		certificate=t070 | unset
		interfaces=ether4 | unset
		require-peer-certificate=yes | unset
		package-path=/t070 | unset
		upgrade-policy=require-same-version | unset`},
	{path: "/interface/wifi/cap", needs: []unsettableNeed{{"/certificate", MikrotikItem{"name": "t070", "common-name": "t070", "key-size": "prime256v1"}}, {"/interface/wifi/datapath", MikrotikItem{"name": "t070"}}}, fields: `
		caps-man-addresses=192.0.2.1 | unset
		caps-man-certificate-common-names=t070 | unset
		caps-man-names=t070 | unset
		certificate=t070 | unset
		discovery-interfaces=ether4 | unset
		lock-to-caps-man=yes certificate=t070 | unset
		mld-datapath=t070 | unset
		mld-static=yes | unset
		slaves-datapath=t070 | unset
		slaves-static=yes | unset`},
	{path: "/ip/firewall/filter", item: MikrotikItem{"chain": "t070", "action": "accept", "disabled": "yes"}, fields: `
		address-list=t070 action=add-src-to-address-list | empty
		jump-target=t070 action=jump | empty
		log-prefix=t070 | empty
		reject-with=icmp-admin-prohibited action=reject | action`},
	{path: "/ip/firewall/mangle", needs: []unsettableNeed{{"/routing/table", MikrotikItem{"name": "t070", "fib": ""}}},
		item: MikrotikItem{"chain": "prerouting", "action": "accept", "disabled": "yes"}, fields: `
		address-list=t070 action=add-src-to-address-list | empty
		jump-target=t070 action=jump | empty
		log-prefix=t070 | empty
		new-connection-mark=t070 action=mark-connection | empty
		new-mss=1300 action=change-mss protocol=tcp tcp-flags=syn | action
		new-packet-mark=t070 action=mark-packet | empty
		new-priority=1 action=set-priority | action
		new-routing-mark=t070 action=mark-routing | action
		new-ttl=set:5 action=change-ttl | action
		route-dst=192.0.2.1 action=route | action`},
	{path: "/ip/firewall/nat", item: MikrotikItem{"chain": "t070", "action": "accept", "disabled": "yes"}, fields: `
		address-list=t070 action=add-src-to-address-list | empty
		jump-target=t070 action=jump | empty
		log-prefix=t070 | empty
		same-not-by-dst=yes action=same to-addresses=192.0.2.0/24 | action`},
	{path: "/ip/firewall/raw", item: MikrotikItem{"chain": "t070", "action": "accept", "disabled": "yes"}, fields: `
		address-list=t070 action=add-src-to-address-list | empty
		jump-target=t070 action=jump | empty
		log-prefix=t070 | empty`},
	{path: "/ipv6/firewall/filter", item: MikrotikItem{"chain": "t070", "action": "accept", "disabled": "yes"}, fields: `
		address-list=t070 action=add-src-to-address-list | empty
		jump-target=t070 action=jump | empty
		log-prefix=t070 | empty
		reject-with=icmp-admin-prohibited action=reject | action`},
	{path: "/ipv6/firewall/mangle", needs: []unsettableNeed{{"/routing/table", MikrotikItem{"name": "t070", "fib": ""}}},
		item: MikrotikItem{"chain": "prerouting", "action": "accept", "disabled": "yes"}, fields: `
		address-list=t070 action=add-src-to-address-list | empty
		log-prefix=t070 | empty
		new-connection-mark=t070 action=mark-connection | empty
		new-dscp=5 action=change-dscp | action
		new-hop-limit=set:5 action=change-hop-limit | action
		new-mss=1300 action=change-mss protocol=tcp tcp-flags=syn | action
		new-packet-mark=t070 action=mark-packet | empty
		new-priority=1 action=set-priority | action
		new-routing-mark=t070 action=mark-routing | action`},
	{path: "/ipv6/firewall/nat", item: MikrotikItem{"chain": "t070", "action": "accept", "disabled": "yes"}, fields: `
		address-list=t070 action=add-src-to-address-list | empty
		jump-target=t070 action=jump | empty
		log-prefix=t070 | empty`},
	{path: "/interface/bridge/filter", item: MikrotikItem{"chain": "t070", "action": "accept", "disabled": "yes"}, fields: `
		jump-target=t070 action=jump | empty
		log-prefix=t070 | empty
		new-packet-mark=t070 action=mark-packet | empty
		passthrough=no action=set-priority new-priority=1 | ?`},
	{path: "/ip/dhcp-server", needs: []unsettableNeed{
		{"/ip/dhcp-server/option", MikrotikItem{"name": "t070", "code": "60", "value": "'x'"}},
		{"/ip/dhcp-server/option/sets", MikrotikItem{"name": "t070", "options": "t070"}},
		{"/queue/simple", MikrotikItem{"name": "t070", "target": "192.0.2.1/32", "disabled": "yes"}},
	}, item: MikrotikItem{"name": "t070", "interface": "ether4", "disabled": "yes"}, fields: `
		add-arp=yes | no
		allow-dual-stack-queue=no | yes
		always-broadcast=yes | no
		conflict-detection=no | yes
		delay-threshold=5s | empty
		dhcp-option-set=t070 | none
		insert-queue-before=bottom | first
		lease-script=t070 | empty
		parent-queue=t070 | none
		relay=192.0.2.1 | 0.0.0.0
		server-address=192.0.2.1 | 0.0.0.0
		use-framed-as-classless=no | yes
		support-broadband-tr101=yes | no
		use-reconfigure=yes | no`},
	{path: "/ip/dhcp-server/lease", needs: []unsettableNeed{
		{"/ip/dhcp-server/option", MikrotikItem{"name": "t070", "code": "60", "value": "'x'"}},
		{"/ip/dhcp-server/option/sets", MikrotikItem{"name": "t070", "options": "t070"}},
		{"/ip/dhcp-server", MikrotikItem{"name": "t070", "interface": "ether4", "disabled": "yes"}},
	}, item: MikrotikItem{"address": "192.0.2.9", "mac-address": "02:00:00:00:01:03"}, fields: `
		address-lists=t070 | empty
		always-broadcast=yes | no
		client-id=1:2:0:0:0:1:3 | empty
		dhcp-option=t070 | empty
		dhcp-option-set=t070 | unset
		rate-limit=1M/1M | empty
		server=t070 | all
		use-src-mac=yes | no`},
	{path: "/ip/dhcp-server/network", needs: []unsettableNeed{
		{"/ip/dhcp-server/option", MikrotikItem{"name": "t070", "code": "60", "value": "'x'"}},
		{"/ip/dhcp-server/option/sets", MikrotikItem{"name": "t070", "options": "t070"}},
	}, item: MikrotikItem{"address": "192.0.2.0/24"}, fields: `
		boot-file-name=t070 | empty
		caps-manager=192.0.2.1 | empty
		dhcp-option=t070 | empty
		dhcp-option-set=t070 | none
		dns-none=yes | no
		dns-server=192.0.2.1 | empty
		domain=t070 | empty
		ntp-none=yes | no
		ntp-server=192.0.2.1 | empty
		wins-server=192.0.2.1 | empty`},
	{path: "/ip/dns", fields: `
		allow-remote-requests=yes | no
		verify-doh-cert=yes | no
		servers=192.0.2.53 | empty
		use-doh-server=https://192.0.2.53/dns-query | empty`},
	{path: "/ip/dns/static", item: MikrotikItem{"name": "t070.example", "address": "192.0.2.1", "disabled": "yes"}, fields: `
		address=192.0.2.2 | required
		address-list=t070 | empty
		cname=t070.example type=CNAME | required
		forward-to=192.0.2.3 type=FWD | required
		match-subdomain=yes | no
		mx-exchange=t070.example type=MX mx-preference=1 | required
		ns=t070.example type=NS | required
		srv-target=t070.example type=SRV | required
		text=t070 type=TXT | empty`},
	{path: "/ip/dns/forwarders", item: MikrotikItem{"name": "t070", "dns-servers": "192.0.2.1", "disabled": "yes"}, fields: `
		dns-servers=192.0.2.2 | required
		doh-servers=https://192.0.2.1/dns-query | empty
		verify-doh-cert=no | yes`},
	{path: "/ip/hotspot", item: MikrotikItem{"name": "t070", "interface": "ether4", "disabled": "yes"}, fields: `address-pool=dhcp | none`},
	{path: "/ip/hotspot/ip-binding", item: MikrotikItem{"address": "192.0.2.1", "disabled": "yes"}, fields: `
		mac-address=02:00:00:00:01:01 | 00:00:00:00:00:00
		to-address=192.0.2.2 | 0.0.0.0
		type=blocked | regular`},
	{path: "/ip/hotspot/ip-binding", note: "by MAC", item: MikrotikItem{"mac-address": "02:00:00:00:01:01", "disabled": "yes"}, fields: `address=192.0.2.1 | 0.0.0.0`},
	{path: "/ip/hotspot/profile", item: MikrotikItem{"name": "t070"}, fields: `
		dns-name=t070.example | empty
		html-directory-override=t070 | empty
		mac-auth-password=t070 login-by=mac | empty
		radius-default-domain=t070 use-radius=yes | empty
		radius-location-name=t070 use-radius=yes | empty
		rate-limit=2M/2M | ?
		split-user-domain=yes | no
		use-radius=yes | no`},
	{path: "/ip/hotspot/user", item: MikrotikItem{"name": "t070", "disabled": "yes"}, fields: `
		email=t070@example.com | empty
		limit-bytes-in=1000 | 0
		limit-bytes-out=1000 | 0
		limit-bytes-total=1000 | 0
		password=t070 | empty
		routes=192.0.2.0/24 | empty`},
	{path: "/ip/hotspot/user/profile", item: MikrotikItem{"name": "t070"}, fields: `
		idle-timeout=10s | none
		keepalive-timeout=10s | 2m
		add-mac-cookie=no | yes
		address-list=t070 | empty
		address-pool=dhcp | none
		advertise=yes advertise-url=http://t070.example transparent-proxy=yes | no
		incoming-filter=t070 | empty
		incoming-packet-mark=t070 | empty
		on-login=t070 | empty
		on-logout=t070 | empty
		outgoing-filter=t070 | empty
		outgoing-packet-mark=t070 | empty
		rate-limit=1M/1M | empty`},
	{path: "/ip/hotspot/walled-garden/ip", item: MikrotikItem{"action": "accept", "disabled": "yes"}, fields: `dst-host=t070.example | empty`},
	{path: "/ip/ipsec/identity", needs: []unsettableNeed{
		{"/ip/ipsec/peer", MikrotikItem{"name": "t070", "address": "192.0.2.1/32", "exchange-mode": "ike2", "disabled": "yes"}},
	}, item: MikrotikItem{"peer": "t070", "secret": "t070", "disabled": "yes"}, fields: `
		certificate=ssl auth-method=digital-signature | required
		notrack-chain=t070 | empty
		password=t070 auth-method=eap eap-methods=eap-mschapv2 username=t070 | empty
		remote-certificate=ssl auth-method=digital-signature certificate=ssl | none
		secret=t070t070 | required
		username=t070 auth-method=eap eap-methods=eap-mschapv2 password=t070 | required`},
	{path: "/ip/ipsec/mode-config", item: MikrotikItem{"name": "t070", "responder": "yes"}, fields: `
		address=192.0.2.5 | 0.0.0.0
		address-pool=dhcp | none
		split-dns=t070.example | empty
		split-include=192.0.2.0/24 | empty
		src-address-list=t070 responder=no | empty
		static-dns=192.0.2.53 system-dns=no | empty`},
	{path: "/ip/ipsec/peer", item: MikrotikItem{"name": "t070", "address": "192.0.2.1/32", "exchange-mode": "ike2", "disabled": "yes"}, fields: `
		address=192.0.2.2/32 | empty
		local-address=192.0.2.2 | 0.0.0.0`},
	{path: "/ip/ipsec/policy", needs: []unsettableNeed{
		{"/ip/ipsec/peer", MikrotikItem{"name": "t070", "address": "192.0.2.1/32", "exchange-mode": "ike2", "disabled": "yes"}},
		{"/ip/ipsec/peer", MikrotikItem{"name": "t070b", "address": "192.0.2.2/32", "exchange-mode": "ike2", "disabled": "yes"}},
	}, item: MikrotikItem{"peer": "t070", "src-address": "192.0.2.0/24", "dst-address": "198.51.100.0/24", "tunnel": "yes", "disabled": "yes"},
		fields: `peer=t070b | never`},
	{path: "/ip/ipsec/profile", item: MikrotikItem{"name": "t070"}, fields: `
		lifebytes=1000 | 0
		prf-algorithm=sha256 | auto`},
	{path: "/ip/traffic-flow", fields: `
		packet-sampling=yes | no
		sampling-interval=5 | 0
		sampling-space=5 | 0`},
	{path: "/ip/traffic-flow/target", item: MikrotikItem{"dst-address": "192.0.2.1", "disabled": "yes"}, fields: `version=5 | 9`},
	{path: "/ipv6/address", needs: []unsettableNeed{
		{"/ipv6/pool", MikrotikItem{"name": "t070", "prefix": "2001:db8:47::/48", "prefix-length": "64"}},
	}, item: MikrotikItem{"address": "2001:db8:70::1/64", "interface": "ether4", "disabled": "yes"}, fields: `
		advertise=no | yes
		from-pool=t070 | empty
		no-dad=yes | no
		eui-64=yes | no`},
	{path: "/ipv6/pool", needs: []unsettableNeed{
		{"/ipv6/pool", MikrotikItem{"name": "t070a", "prefix": "2001:db8:47::/48", "prefix-length": "56"}},
	}, item: MikrotikItem{"name": "t070", "prefix": "2001:db8:48::/48", "prefix-length": "64"}, fields: `from-pool=t070a | empty`},
	{path: "/ipv6/dhcp-client", item: MikrotikItem{"interface": "ether4", "request": "prefix", "pool-name": "t070", "disabled": "yes"}, fields: `
		pool-name=t070b | required
		rapid-commit=no | yes
		script=t070 | empty
		use-interface-duid=yes | no`},
	{path: "/ipv6/dhcp-server", needs: []unsettableNeed{
		{"/ipv6/pool", MikrotikItem{"name": "t070", "prefix": "2001:db8:47::/48", "prefix-length": "64"}},
		{"/ipv6/dhcp-server/option", MikrotikItem{"name": "t070", "code": "60", "value": "'x'"}},
		{"/queue/simple", MikrotikItem{"name": "t070", "target": "192.0.2.1/32", "disabled": "yes"}},
	}, item: MikrotikItem{"name": "t070", "interface": "ether4", "disabled": "yes"}, fields: `
		address-lists=t070 | empty
		address-pool=t070 | empty
		allow-dual-stack-queue=no | yes
		binding-script=t070 | empty
		dhcp-option=t070 | empty
		parent-queue=t070 | none
		prefix-pool=t070 | empty
		ignore-ia-na-bindings=yes | no
		use-reconfigure=yes | no`},
	{path: "/queue/simple", item: MikrotikItem{"name": "t070", "target": "192.0.2.1/32", "disabled": "yes"}, fields: `
		packet-marks=t070 | empty
		total-burst-limit=3M total-max-limit=2M total-burst-threshold=1M total-burst-time=5s | 0
		total-burst-threshold=1M | 0
		total-limit-at=1M total-max-limit=2M | 0
		total-max-limit=1M | 0
		total-priority=5 | 8
		total-queue=default | default-small`},
	{path: "/queue/tree", item: MikrotikItem{"name": "t070", "parent": "global", "disabled": "yes"}, fields: `packet-mark=t070 | empty`},
	{path: "/queue/type", item: MikrotikItem{"name": "t070", "kind": "cake"}, fields: `
		cake-autorate-ingress=yes | no
		cake-memlimit=4000000 | 0
		cake-nat=yes | no
		cake-overhead-scheme=ethernet | empty
		cake-wash=yes | no`},
	{path: "/queue/type", note: "codel", item: MikrotikItem{"name": "t070", "kind": "codel"}, fields: `codel-ecn=yes | no`},
	{path: "/interface/bonding", item: MikrotikItem{"name": "t070", "slaves": "ether3,ether4", "disabled": "yes"}, fields: `
		arp-ip-targets=192.0.2.1 | empty
		lacp-user-key=5 mode=802.3ad | 0
		min-links=1 mode=802.3ad | 0
		mlag-id=5 mode=802.3ad | 0`},
	{path: "/interface/bridge", item: MikrotikItem{"name": "t070"}, fields: `
		dhcp-snooping=yes | no
		multicast-querier=yes igmp-snooping=yes | no
		region-name=t070 protocol-mode=mstp vlan-filtering=yes | empty
		region-revision=5 protocol-mode=mstp vlan-filtering=yes | 0`},
	{path: "/interface/bridge/vlan", item: MikrotikItem{"bridge": "bridge", "vlan-ids": "70"}, fields: `
		tagged=bridge | empty
		untagged=bridge | empty`},
	{path: "/interface/dot1x/client", item: MikrotikItem{"interface": "ether4", "eap-methods": "eap-peap", "identity": "t", "disabled": "yes"}, fields: `
		anon-identity=t070 | empty
		password=t070 | empty`},
	{path: "/interface/ethernet/switch/rule", item: MikrotikItem{"switch": "switch1", "ports": "ether3", "disabled": "yes"}, fields: `
		copy-to-cpu=yes | no
		mirror=yes | no
		redirect-to-cpu=yes | no
		dscp=5 | unset
		dst-address=192.0.2.0/24 | unset
		dst-address6=2001:db8::/32 | unset
		dst-mac-address=02:00:00:00:01:01/FF:FF:FF:FF:FF:FF | unset
		flow-label=5 | unset
		mac-protocol=arp | unset
		new-dst-ports=ether3 | unset
		protocol=tcp | unset
		src-address=192.0.2.0/24 | unset
		src-address6=2001:db8::/32 | unset
		src-mac-address=02:00:00:00:01:01/FF:FF:FF:FF:FF:FF | unset
		traffic-class=5 | unset
		vlan-header=present | unset
		vlan-priority=5 | unset`},
	{path: "/interface/l2tp-client", item: MikrotikItem{"name": "t070", "connect-to": "192.0.2.1", "user": "u", "disabled": "yes"}, fields: `
		default-route-distance=5 add-default-route=yes | 1
		ipsec-secret=t070 use-ipsec=yes allow-fast-path=no | empty
		l2tpv3-circuit-id=t070 l2tp-proto-version=l2tpv3-udp | required
		password=t070 | empty
		src-address=192.0.2.2 | 0.0.0.0
		add-default-route=yes | no
		dial-on-demand=yes | no
		use-ipsec=yes allow-fast-path=no | no`},
	{path: "/interface/list", item: MikrotikItem{"name": "t070"}, fields: `
		exclude=list | empty
		include=list | empty`},
	{path: "/interface/lte/apn", item: MikrotikItem{"name": "t070", "apn": "t"}, fields: `ipv6-interface=ether4 | none`},
	{path: "/interface/ovpn-client", item: MikrotikItem{"name": "t070", "connect-to": "192.0.2.1", "user": "u", "disabled": "yes"}, fields: `password=t070 | empty`},
	{path: "/interface/pppoe-server/server", item: MikrotikItem{"interface": "ether4", "service-name": "t070", "disabled": "yes"}, fields: `
		pppoe-over-vlan-range=5-6 accept-untagged=no | empty
		service-name=t070b | empty`},
	{path: "/interface/veth", item: MikrotikItem{"name": "t070", "address": "192.0.2.9/24"}, fields: `
		address=192.0.2.10/24 | empty
		gateway=192.0.2.1 | empty`},
	{path: "/interface/veth", note: "IPv6", item: MikrotikItem{"name": "t070", "address": "2001:db8::9/64"}, fields: `gateway6=2001:db8::1 | empty`},
	// RouterOS uses the remote address only with the sync, and does not report it without.
	{path: "/interface/vrrp", item: MikrotikItem{"name": "t070", "interface": "ether4", "vrid": "70", "sync-connection-tracking": "no", "disabled": "yes"}, fields: `
		on-backup=t070 | empty
		on-fail=t070 | empty
		on-master=t070 | empty
		password=t070 authentication=simple version=2 | empty
		remote-address=192.0.2.1 sync-connection-tracking=yes | 0.0.0.0
		sync-connection-tracking=yes | no`},
	{path: "/interface/wireguard/peers", needs: []unsettableNeed{{"/interface/wireguard", MikrotikItem{"name": "t070", "disabled": "yes"}}},
		item: MikrotikItem{"interface": "t070", "public-key": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAHA=", "allowed-address": "192.0.2.1/32", "disabled": "yes"}, fields: `
		client-address=192.0.2.2/32 | empty
		client-allowed-address=192.0.2.0/24 | empty
		client-dns=192.0.2.53 | empty
		client-listen-port=1 | 0 before 7.25, unset`},
	{path: "/interface/eoip", item: MikrotikItem{"name": "t070", "remote-address": "192.0.2.1", "tunnel-id": "70", "allow-fast-path": "no", "disabled": "yes"},
		fields: `keepalive=20s | 10s,10`},
	{path: "/interface/gre", item: MikrotikItem{"name": "t070", "remote-address": "192.0.2.1", "allow-fast-path": "no", "disabled": "yes"},
		fields: `keepalive=20s | 10s,10`},
	{path: "/interface/gre6", item: MikrotikItem{"name": "t070", "remote-address": "2001:db8::1", "disabled": "yes"}, fields: `keepalive=20s | 10s,10`},
	{path: "/interface/ipip", item: MikrotikItem{"name": "t070", "remote-address": "192.0.2.1", "allow-fast-path": "no", "disabled": "yes"},
		fields: `keepalive=20s | 10s,10`},
	{path: "/routing/ospf/interface", needs: []unsettableNeed{
		{"/routing/ospf/instance", MikrotikItem{"name": "t070", "version": "2", "disabled": "yes"}},
		{"/routing/ospf/area", MikrotikItem{"name": "t070", "instance": "t070"}},
	}, item: MikrotikItem{"area": "t070", "type": "virtual-link", "disabled": "yes"}, fields: `instance-id=1 | 0`},
	{path: "/interface/wifi/provisioning", item: MikrotikItem{"action": "none", "disabled": "yes"}, fields: `name-format=t070 | empty`},
	{path: "/interface/wifi/configuration", note: "no profiles", item: MikrotikItem{"name": "t070", "disabled": "yes"}, fields: `
		aaa= | ?
		channel= | ?
		datapath= | ?
		interworking= | ?
		security= | ?
		steering= | ?`},
	{path: "/interface/wifi/configuration", note: "one profile", needs: []unsettableNeed{
		{"/interface/wifi/aaa", MikrotikItem{"name": "t070"}},
		{"/interface/wifi/channel", MikrotikItem{"name": "t070"}},
		{"/interface/wifi/datapath", MikrotikItem{"name": "t070"}},
		{"/interface/wifi/interworking", MikrotikItem{"name": "t070"}},
		{"/interface/wifi/security", MikrotikItem{"name": "t070"}},
		{"/interface/wifi/steering", MikrotikItem{"name": "t070"}},
	}, item: MikrotikItem{"name": "t070", "disabled": "yes"}, fields: `
		aaa=t070 | unset
		channel=t070 | unset
		datapath=t070 | unset
		interworking=t070 | unset
		security=t070 | unset
		steering=t070 | unset`},
	{path: "/interface/wifi/configuration", note: "two profiles", needs: []unsettableNeed{
		{"/interface/wifi/aaa", MikrotikItem{"name": "t070"}},
		{"/interface/wifi/aaa", MikrotikItem{"name": "t070b"}},
		{"/interface/wifi/channel", MikrotikItem{"name": "t070"}},
		{"/interface/wifi/channel", MikrotikItem{"name": "t070b"}},
		{"/interface/wifi/datapath", MikrotikItem{"name": "t070"}},
		{"/interface/wifi/datapath", MikrotikItem{"name": "t070b"}},
		{"/interface/wifi/interworking", MikrotikItem{"name": "t070"}},
		{"/interface/wifi/interworking", MikrotikItem{"name": "t070b"}},
		{"/interface/wifi/security", MikrotikItem{"name": "t070"}},
		{"/interface/wifi/security", MikrotikItem{"name": "t070b"}},
		{"/interface/wifi/steering", MikrotikItem{"name": "t070"}},
		{"/interface/wifi/steering", MikrotikItem{"name": "t070b"}},
	}, item: MikrotikItem{"name": "t070", "disabled": "yes"}, fields: `
		aaa=t070 | unset
		channel=t070 | unset
		datapath=t070 | unset
		interworking=t070 | unset
		security=t070 | unset
		steering=t070 | unset`},
	{path: "/ip/dhcp-client", item: MikrotikItem{"interface": "ether4", "disabled": "yes"}, fields: `
		dhcp-options=clientid | hostname,clientid
		script=t070 | empty`},
	{path: "/ip/dhcp-client/option", item: MikrotikItem{"name": "t070", "code": "60", "value": "'x'"}, fields: `value='y' | empty`},
	{path: "/ipv6/dhcp-client/option", item: MikrotikItem{"name": "t070", "code": "60", "value": "'x'"}, fields: `value='y' | empty`},
	{path: "/ipv6/dhcp-server/option", item: MikrotikItem{"name": "t070", "code": "60", "value": "'x'"}, fields: `value='y' | empty`},
	{path: "/ipv6/dhcp-server/option/sets", needs: []unsettableNeed{
		{"/ipv6/dhcp-server/option", MikrotikItem{"name": "t070", "code": "60", "value": "'x'"}},
		{"/ipv6/dhcp-server/option", MikrotikItem{"name": "t070b", "code": "61", "value": "'x'"}},
	}, item: MikrotikItem{"name": "t070", "options": "t070"}, fields: `options=t070b | empty`},
	{path: "/ppp/profile", needs: []unsettableNeed{
		{"/ipv6/pool", MikrotikItem{"name": "t070", "prefix": "2001:db8:47::/48", "prefix-length": "64"}},
	}, item: MikrotikItem{"name": "t070"}, fields: `
		address-list=t070 | empty
		dhcpv6-pd-pool=t070 | empty
		on-down=t070 | empty
		on-up=t070 | empty
		remote-ipv6-prefix-pool=t070 | empty`},
	{path: "/ppp/secret", item: MikrotikItem{"name": "t070", "disabled": "yes"}, fields: `
		caller-id=t070 | empty
		ipv6-routes=2001:db8::/32 | empty
		password=t070 | empty
		routes=192.0.2.0/24 | empty`},
	{path: "/routing/igmp-proxy/interface", item: MikrotikItem{"interface": "ether4", "disabled": "yes"}, fields: `
		alternative-subnets=192.0.2.0/24 | empty
		upstream=yes | no`},
	{path: "/snmp", fields: `
		contact=t070 | empty
		engine-id-suffix=70 | empty
		location=t070 | empty
		src-address=192.0.2.1 | ::
		trap-interfaces=ether4 | empty
		trap-target=192.0.2.1 | empty`},
	{path: "/snmp/community", item: MikrotikItem{"name": "t070", "disabled": "yes"}, fields: `
		authentication-password=t070t070 | empty
		encryption-password=t070t070 | empty
		name=t070b | empty
		write-access=yes | no`},
	{path: "/system/logging", item: MikrotikItem{"topics": "calc", "action": "memory", "disabled": "yes"}, fields: `
		regex=t070 | empty
		topics=dhcp | empty`},
	{path: "/system/logging/action", needs: []unsettableNeed{{"/system/script", MikrotikItem{"name": "t070", "source": "#"}}}, item: MikrotikItem{"name": "t070", "target": "memory"}, fields: `
		disk-stop-on-full=yes target=disk | no
		email-cc=t070@example.com target=email | empty
		email-start-tls=yes target=email | no
		email-to=t070@example.com target=email | empty
		memory-stop-on-full=yes | no
		remember=no target=echo | yes
		script=t070 target=script | required`},
	{path: "/system/script", item: MikrotikItem{"name": "t070", "source": "#"}, fields: `
		dont-require-permissions=yes | no`},
	{path: "/system/ntp/server", fields: `broadcast-addresses=192.0.2.255 | empty`},
	{path: "/tool/bandwidth-server", fields: `
		allowed-addresses4=192.0.2.0/24 | empty
		allowed-addresses6=2001:db8::/32 | empty`},
	{path: "/tool/e-mail", fields: `
		password=t070 | empty
		user=t070 | empty`},
	{path: "/tool/sniffer", fields: `
		filter-dst-ip-address=192.0.2.0/24 | empty
		filter-dst-ipv6-address=2001:db8::/32 | empty
		filter-dst-mac-address=02:00:00:00:01:01/FF:FF:FF:FF:FF:FF | empty
		filter-dst-port=80 | empty
		filter-interface=ether4 | empty
		filter-ipv6-address=2001:db8::/32 | empty
		filter-src-ip-address=192.0.2.0/24 | empty
		filter-src-ipv6-address=2001:db8::/32 | empty
		filter-src-mac-address=02:00:00:00:01:01/FF:FF:FF:FF:FF:FF | empty
		filter-src-port=80 | empty
		only-headers=yes | no
		streaming-enabled=yes | no
		file-name=t070 | empty
		filter-cpu=1 | empty
		filter-ip-address=192.0.2.0/24 | empty
		filter-ip-protocol=tcp | empty
		filter-mac-address=02:00:00:00:01:01/FF:FF:FF:FF:FF:FF | empty
		filter-mac-protocol=arp | empty
		filter-port=80 | empty
		filter-size=100-200 | empty
		filter-vlan=5 | empty`},
	{path: "/user-manager/advanced", fields: `
		paypal-password=t070 | empty
		paypal-signature=t070 | empty
		paypal-user=t070 | empty
		web-private-password=t070 | empty
		web-private-username=t070 | empty`},
	{path: "/user", item: MikrotikItem{"name": "t070", "group": "read", "password": "t070-Probe-only-9x", "disabled": "yes"},
		fields: `address=192.0.2.0/24 | empty`},
	{path: "/user/aaa", fields: `exclude-groups=read | empty`},
	{path: "/user-manager/router", item: MikrotikItem{"name": "t070", "address": "192.0.2.1", "shared-secret": "t070", "disabled": "yes"}, fields: `shared-secret=t070b | empty`},
	{path: "/user-manager/user", item: MikrotikItem{"name": "t070", "disabled": "yes"}, fields: `
		attributes=Framed-IP-Address:192.0.2.1 | empty
		caller-id=02:00:00:00:01:01 | empty
		otp-secret=MFRGGZDF | empty
		password=t070 | empty`},
	{path: "/user-manager/user/group", item: MikrotikItem{"name": "t070"}, fields: `attributes=Framed-IP-Address:192.0.2.1 | empty`},
	{path: "/container/config", fields: `
		layer-dir=t070 | empty
		password=t070 | empty
		registry-url=https://example.com | unset
		tmpdir=t070 | empty
		username=t070 | empty`},
	{path: "/zerotier/controller", item: MikrotikItem{"name": "t070", "instance": "zt1", "network": "0000000000000070", "disabled": "yes"}, fields: `
		ip-range=192.0.2.10-192.0.2.20 | empty
		ip6-range=2001:db8::10-2001:db8::20 | empty
		routes=192.0.2.0/24 | empty`},
	{path: "/interface/vlan", item: MikrotikItem{"name": "t070", "vlan-id": "70", "interface": "ether4", "disabled": "yes"}, fields: `use-service-tag=yes | no`},
	{path: "/interface/vxlan", item: MikrotikItem{"name": "t070", "vni": "4770", "disabled": "yes"}, fields: `checksum=yes | no`},
	{path: "/ip/dhcp-server/option", item: MikrotikItem{"name": "t070", "code": "60", "value": "'x'"}, fields: `force=yes | no`},
	{path: "/ipv6/nd", item: MikrotikItem{"interface": "ether4", "disabled": "yes"}, fields: `
		managed-address-configuration=yes | no
		other-configuration=yes | no`},
	// A new ID is on and does not report disabled. After a no it reports false.
	{path: "/routing/id", item: MikrotikItem{"name": "t070", "id": "192.0.2.1"}, fields: `disabled=yes | no`, unreported: MikrotikItem{"disabled": "no"}},
	{path: "/ip/dns/adlist", item: MikrotikItem{"url": "https://192.0.2.1/a", "disabled": "yes"}, fields: `
		file=t070 | ?
		url=https://192.0.2.1/b | empty`},
	{path: "/ip/firewall/connection/tracking", fields: `liberal-tcp-tracking=yes | no`},
	{path: "/ip/firewall/layer7-protocol", item: MikrotikItem{"name": "t070", "regexp": "x"}, fields: `
		name=t070b | empty
		regexp=y | empty`},
	{path: "/ip/settings", fields: `
		accept-redirects=yes | no
		accept-source-route=yes | no
		icmp-errors-use-inbound-interface-address=yes | no`},
	{path: "/ip/ssh", fields: `strong-crypto=yes | no`},
	{path: "/ip/tftp", item: MikrotikItem{"real-filename": "t070", "req-filename": "t070", "disabled": "yes"}, fields: `allow-rollover=yes | no`},
	{path: "/ip/upnp", fields: `
		allow-disable-external-interface=yes | no
		show-dummy-rule=no | yes`},
	// Not on the test routers with a radio of their own: from a CHR with the package wireless.
	{path: "/caps-man/datapath", item: MikrotikItem{"name": "t070"}, fields: `
		arp=enabled | never
		l2mtu=1600 | never
		mtu=1500 | never`},
	{path: "/caps-man/manager", needs: []unsettableNeed{{"/certificate", MikrotikItem{"name": "t070", "common-name": "t070", "key-size": "prime256v1"}}}, fields: `
		package-path=/t070 | empty
		require-peer-certificate=yes certificate=t070 | no`},
	{path: "/caps-man/provisioning", item: MikrotikItem{"disabled": "yes"}, fields: `
		common-name-regexp=t070 | empty
		hw-supported-modes=ac | empty
		identity-regexp=t070 | empty
		ip-address-ranges=192.0.2.1-192.0.2.2 | empty
		name-prefix=t070 | empty`},
	{path: "/caps-man/provisioning", note: "with a configuration", needs: []unsettableNeed{{"/caps-man/configuration", MikrotikItem{"name": "t070"}}},
		item: MikrotikItem{"disabled": "yes"}, fields: `slave-configurations=t070 | empty`},
	{path: "/caps-man/manager/interface", item: MikrotikItem{"interface": "ether4", "disabled": "yes"}, fields: `forbid=yes | no`},
	{path: "/caps-man/security", item: MikrotikItem{"name": "t070"}, fields: `
		tls-certificate=ssl | never
		tls-mode=verify-certificate | never`},
	{path: "/interface/wireless/access-list", item: MikrotikItem{"disabled": "yes"}, fields: `
		ap-tx-limit=1000 | 0
		client-tx-limit=1000 | 0
		management-protection-key=t070t070 | empty
		private-key=0123456789 private-algo=40bit-wep | ?
		private-pre-shared-key=t070t070 | empty`},
	{path: "/interface/wireless/cap", fields: `
		caps-man-addresses=192.0.2.1 | empty
		caps-man-certificate-common-names=t070 | empty
		caps-man-names=t070 | empty
		discovery-interfaces=ether4 | empty
		lock-to-caps-man=yes | ?
		static-virtual=yes | no`},
	{path: "/interface/wireless/connect-list", item: MikrotikItem{"interface": "all", "disabled": "yes"}, fields: `
		3gpp=26001 | ?
		area-prefix=t070 | ?
		iw-authentication-types=terms-and-conditions | empty
		iw-realms=t070:not-specified | empty
		ssid=t070 | ?`},
	{path: "/interface/wireless/security-profiles", item: MikrotikItem{"name": "t070"}, fields: `
		disable-pmkid=yes | no
		management-protection-key=t070t070 | empty
		mschapv2-password=t070 | empty
		mschapv2-username=t070 | empty
		radius-eap-accounting=yes | no
		radius-mac-accounting=yes | no
		radius-mac-authentication=yes | no
		static-key-0=0123456789 static-algo-0=40bit-wep | ?
		static-sta-private-key=0123456789 static-sta-private-algo=40bit-wep | ?
		wpa-pre-shared-key=t070t070 | empty
		wpa2-pre-shared-key=t070t070 | empty`},
}, generatedClearedMenus...)
