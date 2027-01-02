## [3.0.0](https://github.com/forthal/terraform-provider-routeros/compare/v2.24.0...v3.0.0) (2027-01-02)

### ⚠ BREAKING CHANGES

* **provider:** When you remove the line `disabled = true`, the apply now turns the item on, as a new item is. The plan shows `disabled = true -> false` and warns. Before, the plan said `No changes`, and the item stayed off. The note about removed lines in this release says that `disabled` stays on the router everywhere: that is no longer so. **Lines that you removed while you used release 2.24 take effect with the first plan after the update, although you change nothing now.** So look at that plan for each warning `goes on`: a firewall rule that accepts, a user such as `admin`, a PPP account, a VPN peer, a tunnel or a wireless network works again, and can let somebody in. To keep an item off, put `disabled = true` back before you apply. **Some items go off instead**, as a new one is off there, when you remove `disabled = false`: `routeros_interface_pppoe_client`, `routeros_interface_l2tp_client`, `routeros_interface_pptp_client`, `routeros_interface_sstp_client`, `routeros_interface_l2tp_ether`, `routeros_pppoe_server`, `routeros_ip_hotspot`, `routeros_ip_dhcp_relay`, `routeros_ip_dhcp_server_alert`, `routeros_ip_socksify`, `routeros_capsman_manager_interface` and `routeros_app`. A router that reaches the internet through its PPPoE client loses it. Here, too, a line that you removed with release 2.24 counts: put `disabled = false` back to keep the item on. **Nothing changes** if no apply has created or changed the resource with this line in it since release 2.24, if somebody has switched the item by hand, with `ignore_changes`, for an item that RouterOS marks as its own (`default`, `dynamic`), and for these resources, where `disabled` still stays on the router: `routeros_interface_ethernet`, `routeros_interface_ethernet_switch_crs_egress_vlan_tag`, `routeros_interface_ethernet_switch_crs_egress_vlan_translation`, `routeros_interface_ethernet_switch_crs_ingress_vlan_translation`, `routeros_interface_ethernet_switch_crs_vlan`, `routeros_interface_ethernet_switch_rule`, `routeros_interface_ethernet_switch_vlan`, `routeros_interface_lte`, `routeros_interface_w60g`, `routeros_interface_w60g_station`, `routeros_interface_wireless`, `routeros_interface_wireless_connect_list`, `routeros_ip_firewall_service_port`, `routeros_ip_hotspot_service_port`, `routeros_ip_service`, `routeros_system_led`, `routeros_wifi`, `routeros_zerotier` and `routeros_zerotier_interface`. Safe Mode helps only where the provider itself loses the router. The guide "Removing a line" has all of this, with tables.
* **provider:** Three attributes have new names: `3gpp_info` and `3gpp_info_raw` of `routeros_wifi_interworking` are `three_gpp_info` and `three_gpp_info_raw`, and `6to4_interface` of `routeros_ipv6_nd_prefix` is `six_to_four_interface`. The old names could only be used in `.tf.json` files, as HCL takes no name that begins with a digit. Such a file now gets the error `No argument or block type is named "6to4_interface"`: write the new name there. The state needs no change, the next plan reads the value under the new name.
* **snmp_community:** `addresses = []` of `routeros_snmp_community` is an error in the plan now. RouterOS turned the empty list into `::/0`, so that everybody could use the community. Write who may ask, for example `addresses = ["192.0.2.10", "2001:db8::/64"]`, or `addresses = ["::/0"]` if everybody may.
* **ip_hotspot:** `keepalive_timeout` of `routeros_ip_hotspot` now reaches the router. Until now the provider never sent it, and the plan said nothing. Who has the line sees one change in the first plan, and the apply sets the value. To keep what the router has, remove the line or write the value of the router.
* **provider:** This note sums up the others about removed lines. When you remove a line from the configuration, the plan now sets the attribute back to what a new item has, and shows it; before, it said `No changes` and the router kept the value. To keep a value, keep its line. **Which resources:** `routeros_interface_bridge`, `routeros_interface_bridge_port`, `routeros_interface_vlan`, `routeros_interface_macvlan`, `routeros_interface_vxlan`, `routeros_interface_vpls`, the tunnels `routeros_interface_6to4`, `routeros_interface_eoip`, `routeros_interface_eoipv6`, `routeros_interface_gre`, `routeros_interface_gre6` and `routeros_interface_ipip`, `routeros_interface_dot1x_client`, `routeros_container_mounts`, `routeros_ip_settings`, `routeros_ipv6_settings`, `routeros_ip_neighbor_discovery_settings`, `routeros_ip_firewall_connection_tracking`, `routeros_ip_traffic_flow_ipfix`, `routeros_system_logging`, `routeros_tool_graphing` and `routeros_tool_netwatch`. The older names `routeros_bridge`, `routeros_bridge_port`, `routeros_gre`, `routeros_ipip` and `routeros_vlan` change in the same way. **Lines that you removed while you used release 2.24** take effect with the first plan after the update, for all of these resources, although you change nothing now. Read that plan before you apply it, and put the line back where the value has to stay. If no apply has created or changed a resource since release 2.24, its plan shows nothing and the router keeps the value. **What stays on the router** when its line goes: `disabled` everywhere, `name` of netwatch, `max_neighbor_entries` and `ipv4_high_fragment_thresh` of `routeros_ip_settings`, `max_neighbor_entries`, `min_neighbor_entries` and `soft_max_neighbor_entries` of `routeros_ipv6_settings`, `lldp_dcbx` and `lldp_poe_power` of the neighbor discovery, and each attribute whose description says "Removing the line changes nothing on the router." A description that says nothing about it means that the attribute goes back to no value, `false` or `0`. Some lines protect the router or its clients, such as `vlan_filtering`, `bpdu_guard`, `hw = false`, `ip_forward = false` and `ipsec_secret`. The guide "Removing a line" lists all of them: look for them in the first plan.
* **provider:** An encrypted `routeros_interface_gre`, `routeros_interface_eoip` or `routeros_interface_ipip` whose `allow_fast_path = false` was removed while release 2.24 was in use has an error in the first plan after the update, although nobody changed the configuration. RouterOS does not take a secret together with the fast path, which a new tunnel has on. Put `allow_fast_path = false` back.
* **provider:** These lines now take effect when they are removed: the plan shows that the attribute goes back to what a new item has, and the apply sets it. Before, the plan said `No changes`. It is so for `mtu` and `arp_accept` of VLAN, macvlan and VXLAN, `arp_accept` of EoIP, `keepalive` and `arp_timeout` of EoIPv6, `arp_timeout` of VPLS, `page_refresh` of `routeros_tool_graphing`, the attributes of `routeros_tool_netwatch`, `action` of `routeros_system_logging`, `mode` of `routeros_container_mounts` and `check_certificate` of `routeros_interface_dot1x_client`. To keep a value, keep its line. RouterOS refuses the 1500 of a macvlan on an interface with a smaller MTU: write an `mtu` that fits.
* **provider:** Read the first plan after the update, also if you change nothing. Release 2.24 wrote down which lines a resource had, and still said `No changes` when one was gone. Such a line takes effect now: the plan shows that the attribute goes back to what a new item has, for the bridges, VLANs, tunnels and settings of the other notes. Where the value has to stay, put the line back.
* **provider:** A line `enabled = true` that you removed while you used release 2.24, where the plan said `No changes`, counts as removed, too: the first plan after the update shows `enabled = true -> false` and warns, and the apply turns the service off. Look at that plan before you apply it, above all where a pipeline applies without a question. To keep the service on, put `enabled = true` back.
* **provider:** Removing a line from `routeros_ip_settings`, `routeros_ipv6_settings`, `routeros_ip_neighbor_discovery_settings`, `routeros_ip_firewall_connection_tracking`, `routeros_ip_traffic_flow_ipfix` or `routeros_tool_netwatch` now sets the attribute back to what a new router or a new item has, and the plan shows it. Before, the router kept the value. For example, without `rp_filter = "strict"` the router no longer checks the source of packets, and without `ip_forward = false` it forwards again. The description of each attribute says which value comes back. If no apply has created or changed the resource since release 2.24, the plan shows nothing and the router keeps the value.
* **provider:** Removing the line `ipsec_secret` from `routeros_interface_eoip`, `routeros_interface_gre` or `routeros_interface_ipip` now takes the secret off the router, and the tunnel goes on without encryption. Before, the router kept the secret. The plan shows the change and warns. To keep the tunnel encrypted, keep the line. If no apply has created or changed the resource since release 2.24, the plan shows nothing and the router keeps the secret.
* **provider:** Removing a line now sets the attribute back to what a new item has, for the interfaces `routeros_interface_6to4`, `routeros_interface_eoip`, `routeros_interface_gre`, `routeros_interface_gre6`, `routeros_interface_ipip`, `routeros_interface_macvlan`, `routeros_interface_vlan` and `routeros_interface_vxlan`: among others `arp`, `arp_timeout`, `loop_protect`, `allow_fast_path`, `clamp_tcp_mss`, `dont_fragment`, `keepalive`, `local_address`, `mvrp`, `port` and `learning`. In `routeros_interface_6to4` and `routeros_interface_gre6` this includes `ipsec_secret`: without it the tunnel is no longer encrypted. The plan shows each change. To keep a value, keep the line. If no apply has created or changed the resource since release 2.24, the plan shows nothing and the router keeps the value.
* **provider:** Removing a line now sets the attribute back to what a new item has, for 18 attributes of `routeros_interface_bridge` (such as `vlan_filtering`, `igmp_snooping`, `protocol_mode` and `priority`), 27 of `routeros_interface_bridge_port` (such as `pvid`, `frame_types`, `ingress_filtering` and `trusted`), `action` of `routeros_system_logging`, `mode` of `routeros_container_mounts` and `check_certificate` of `routeros_interface_dot1x_client`. The plan shows each change, such as `vlan_filtering = true -> false`, and the page of the resource says which value comes back. To keep a value, keep the line. If no apply has created or changed the resource since release 2.24, the plan shows nothing and the router keeps the value.
* **provider:** Removing the line `enabled = true` now turns the service off in `routeros_capsman_manager`, `routeros_interface_l2tp_server`, `routeros_interface_sstp_server`, `routeros_ip_nat_pmp`, `routeros_ip_traffic_flow`, `routeros_ip_upnp`, `routeros_ovpn_server`, `routeros_snmp`, `routeros_system_ntp_client`, `routeros_system_ntp_server`, `routeros_tool_romon`, `routeros_user_manager_settings`, `routeros_wifi_cap` and `routeros_wifi_capsman`. The plan shows `enabled = true -> false` and warns. To keep the service on, keep the line. If no apply has created or changed the resource since release 2.24, the plan shows nothing and the service stays on: write `enabled = false` to turn it off.

### Features

* **certificate_crl:** add the resource ([14a83e2](https://github.com/forthal/terraform-provider-routeros/commit/14a83e2aeef8a20cc5f504dc0185ac4eefb5c67f))
* **certificate_scep_server_ra:** add the resource ([cb8c2ae](https://github.com/forthal/terraform-provider-routeros/commit/cb8c2ae35cfab49e0d5dc226b0190c0a55d7e911))
* **console_settings:** add the resource ([b5cd92c](https://github.com/forthal/terraform-provider-routeros/commit/b5cd92c82180639c690d4b4fe5372a800e0fdd12))
* **disk:** add the resource ([7e9b5c9](https://github.com/forthal/terraform-provider-routeros/commit/7e9b5c9a25720ea75a04d8d163b44c0fc67491c2))
* **file_sync, file_rsync_daemon:** add the resources ([cac29c1](https://github.com/forthal/terraform-provider-routeros/commit/cac29c19990aa6e12428e7c9cf634a93af0f9c34))
* **interface_pptp_client:** add the resource ([f29d4fc](https://github.com/forthal/terraform-provider-routeros/commit/f29d4fc618f476a69d59f233b8ba8df888e24802))
* **interface_pptp_server_binding:** add the resource ([0d3b786](https://github.com/forthal/terraform-provider-routeros/commit/0d3b78660ae37d362d9c0f44e96ac47d3e92cad7))
* **interface_pptp_server:** add the resource ([63d1853](https://github.com/forthal/terraform-provider-routeros/commit/63d18536117f6e61ab41a0f2dab4fbc380444b85))
* **iot_mqtt_brokers:** add the resource ([a2efe47](https://github.com/forthal/terraform-provider-routeros/commit/a2efe47e952a45d2b17ed98a3b33bdd1680f15da))
* **iot_mqtt_subscriptions:** add the resource ([ab0aef8](https://github.com/forthal/terraform-provider-routeros/commit/ab0aef8027016509b1e19741f0c9a4a6d91744ea))
* **ip_media_settings:** add the resource ([95ec05b](https://github.com/forthal/terraform-provider-routeros/commit/95ec05b68cedf4e6db9816b6ad8029bbb3e3de5b))
* **ip_media:** add the resource ([e6784b6](https://github.com/forthal/terraform-provider-routeros/commit/e6784b6848ebe20419c547a15e2ae81e62aae3a9))
* **mpls:** show whether RouterOS made the entry of an MPLS interface ([1ec3f0f](https://github.com/forthal/terraform-provider-routeros/commit/1ec3f0f81b17bf60a79c0072661a09d907a6dedd))
* **provider:** set the attributes of a bridge back when their lines are removed ([6dea982](https://github.com/forthal/terraform-provider-routeros/commit/6dea98277e0dea6e37f3c73babe6dcb943feb32c))
* **provider:** set the attributes of VLANs and tunnels back when their lines are removed ([bf2afa4](https://github.com/forthal/terraform-provider-routeros/commit/bf2afa4619a8d609a789625dc1503265baea6a9f))
* **provider:** set the IP settings and the attributes of netwatch back when their lines are removed ([16daeef](https://github.com/forthal/terraform-provider-routeros/commit/16daeef1944c85e8ecfb9184ec302bb10a57a1f7))
* **provider:** set the MTU of VLANs and more attributes of tunnels back when their lines are removed ([d96ab5a](https://github.com/forthal/terraform-provider-routeros/commit/d96ab5a10f39730b2221269365e8b5f21c704641))
* **provider:** turn an item on when its line disabled = true is removed ([0cebe2f](https://github.com/forthal/terraform-provider-routeros/commit/0cebe2f895171da454aa3fbbc4023a1702d79765))
* **provider:** warn when a removed line turns off the IPsec of an L2TP client or a file sync ([b66f834](https://github.com/forthal/terraform-provider-routeros/commit/b66f83423ee3e08b64673632f018c0e1f908ca07))
* **provider:** warn when a removed line turns the encryption of a tunnel off ([bdd1d34](https://github.com/forthal/terraform-provider-routeros/commit/bdd1d34b41a0d3b1d5902bfff7ee43cab9df4b46))
* **provider:** warn when the secret of a tunnel is empty, and say for each attribute what a removed line does ([cf5ed66](https://github.com/forthal/terraform-provider-routeros/commit/cf5ed66bf66fece32c584735d4d7528ffe3e6e6a))
* **routing_igmp_proxy:** add the resource ([4fabf32](https://github.com/forthal/terraform-provider-routeros/commit/4fabf32f7acd414d780f7cf7161a745aa28ba982))
* **routing_settings:** add the resource ([99fa500](https://github.com/forthal/terraform-provider-routeros/commit/99fa500c1ffc32a1dc6779c857b7b712449d5bea))
* **system_clock_manual:** add the resource ([66d88cd](https://github.com/forthal/terraform-provider-routeros/commit/66d88cd293ae62a84308c8c33cc2d2032d837aac))
* **system_package_update:** add the resource ([216655a](https://github.com/forthal/terraform-provider-routeros/commit/216655a383911fb221fbd818059f7b282144d7f3))
* **system_watchdog:** add the resource ([3ec312a](https://github.com/forthal/terraform-provider-routeros/commit/3ec312a45179d6ddf8242fa405d57208c3d7fe40))
* **tr069_client:** add the resource ([3750bba](https://github.com/forthal/terraform-provider-routeros/commit/3750bbaebe0cba8f54420110606409c6358da4d9))

### Bug Fixes

* **firewall:** take a negated dscp, priority and ingress_priority ([9be8edc](https://github.com/forthal/terraform-provider-routeros/commit/9be8edc0cd18997f429d852c5c85a0517b42e822))
* **import:** read the name of a switch port and of a hotspot service port ([8663a14](https://github.com/forthal/terraform-provider-routeros/commit/8663a1492d5712b900ebdaf617bc01de5a023b60))
* **interface_ethernet_switch:** clear the ports of a rule when the line is removed ([ed696b0](https://github.com/forthal/terraform-provider-routeros/commit/ed696b0cbad571171f928ef99571eadfaece169e))
* **interface_vxlan:** ask for group and interface together in the plan ([4b0b633](https://github.com/forthal/terraform-provider-routeros/commit/4b0b63389e564f20282f6329fc719c95d8f5cb54))
* **interface_vxlan:** take the address of a multicast group ([1fc4fae](https://github.com/forthal/terraform-provider-routeros/commit/1fc4fae27590b56bd56f84b194f2c63d86675df4))
* **ip_hotspot:** send keepalive_timeout ([54309e9](https://github.com/forthal/terraform-provider-routeros/commit/54309e9f2585a1d641fc1c99777e64419b4d4a44))
* **provider:** keep a new routing table or file when the answer of REST is cut off ([1361ecf](https://github.com/forthal/terraform-provider-routeros/commit/1361ecf3effcab65c9c76ac78dbd42dd3a8c43d0))
* **provider:** read a number field without a value ([b5818c8](https://github.com/forthal/terraform-provider-routeros/commit/b5818c8e63c4bec9dd9095a5af5fe0efbd1f80cd))
* **provider:** rename the attributes that begin with a digit ([969e6b1](https://github.com/forthal/terraform-provider-routeros/commit/969e6b1e07e9129592d5e7645725cae5963b3d49))
* **provider:** replace an entry of an address list when its timeout is removed ([de53de6](https://github.com/forthal/terraform-provider-routeros/commit/de53de6de6500e119430eee1dbd46467ef661034))
* **provider:** take an empty timeout of an address list entry as none ([3d58466](https://github.com/forthal/terraform-provider-routeros/commit/3d584664c442a70821aec5df49ae32153f51226d))
* **provider:** take networks for BFD and IPv6 networks for the graphs ([c8bfefc](https://github.com/forthal/terraform-provider-routeros/commit/c8bfefc4367fc48cb40355d8b344c23240e329e2))
* **provider:** turn a service off when its `enabled = true` is removed ([45109a4](https://github.com/forthal/terraform-provider-routeros/commit/45109a4cd234c464e9768d768020eb9bc846c61a))
* **routing:** keep the rules of a filter chain that the routing settings use ([391a839](https://github.com/forthal/terraform-provider-routeros/commit/391a8397760ba27bc01cad75c5dd7c9a089f3a9a))
* **snmp_community:** refuse an empty list of addresses ([a06519d](https://github.com/forthal/terraform-provider-routeros/commit/a06519d918d30a6a1d41d7d8ca1a44c8e5af07be))
* **snmp_community:** take an address without a length ([bc9d16f](https://github.com/forthal/terraform-provider-routeros/commit/bc9d16ffdbb338b3abd44f1708ec39be30382b3f))
* **wifi:** take names of managers, and refuse an interim update shorter than 1s in the plan ([b6a917c](https://github.com/forthal/terraform-provider-routeros/commit/b6a917c0b657af33f2c33206d4c163d2b67909e8))

### Documentation

* **provider:** list the lines that protect the router in the guide about removed lines ([40c0a5c](https://github.com/forthal/terraform-provider-routeros/commit/40c0a5c207c077edf12a488c93a401b1ef1e31d2))
* **provider:** say that an update sets back what was removed with 2.24 ([3dfade0](https://github.com/forthal/terraform-provider-routeros/commit/3dfade075da6a76d03e3151a9fc0d75fdd9e38eb))
* **provider:** say that an update turns off a service whose line was removed with 2.24 ([dc38e76](https://github.com/forthal/terraform-provider-routeros/commit/dc38e765d60d5874ccd75d88fd1296bebcee47b4))

## [2.24.0](https://github.com/forthal/terraform-provider-routeros/compare/v2.23.0...v2.24.0) (2027-01-01)

### Features

* **interface_vpls:** add VPLS interfaces ([22e7abc](https://github.com/forthal/terraform-provider-routeros/commit/22e7abc5181f517fc0f26cd09a76034d9afdb3c3))
* **move_items:** place the items before or after another one, and check the order ([b6e5c8b](https://github.com/forthal/terraform-provider-routeros/commit/b6e5c8b5da45588462e0d83a924a19741ecd3c51))
* **mpls_interface:** add the MPLS settings of an interface ([662e53a](https://github.com/forthal/terraform-provider-routeros/commit/662e53a884b8a4b30789560e846d57218bf3c347))
* **mpls_ldp_accept_filter:** add the filter of the labels that come from the neighbors ([f056d59](https://github.com/forthal/terraform-provider-routeros/commit/f056d592130c8f1955eaea463fd1d03c08652fd3))
* **mpls_ldp_advertise_filter:** add the filter of the labels that the neighbors get ([d33fd1e](https://github.com/forthal/terraform-provider-routeros/commit/d33fd1e5b3aa53389397dddc500461d8aefda37d))
* **mpls_ldp_interface:** add the interfaces of LDP ([fcaa359](https://github.com/forthal/terraform-provider-routeros/commit/fcaa35916fa813e1714d7e08e325d9eede1e772c))
* **mpls_ldp_local_mapping:** add fixed labels of the router ([a05ca18](https://github.com/forthal/terraform-provider-routeros/commit/a05ca186da523eda46325c713658f9cb109b5ef0))
* **mpls_ldp_neighbor:** add neighbors of LDP with a key of their own ([7fea7bc](https://github.com/forthal/terraform-provider-routeros/commit/7fea7bc28a8862e4d0ffb1baa153d9a930016596))
* **mpls_ldp_remote_mapping:** add fixed labels of the neighbors ([6ab644c](https://github.com/forthal/terraform-provider-routeros/commit/6ab644c4de8e34842eb70330bcc40d3dd810e32f))
* **mpls_ldp:** add instances of LDP ([284aa53](https://github.com/forthal/terraform-provider-routeros/commit/284aa534afd47269b758af8a04b4d8defb242ef6))
* **mpls_mangle:** add the rules for the EXP bits ([4dee847](https://github.com/forthal/terraform-provider-routeros/commit/4dee8478b7dc983a9abe6670a165c42699b4e70a))
* **mpls_settings:** add the labels, the TTL and the fast path of MPLS ([0e47010](https://github.com/forthal/terraform-provider-routeros/commit/0e470106c75f12eb4ee462efe0c39e150d494002))
* **mpls_traffic_eng_interface:** add the interfaces of traffic engineering ([e1c6f65](https://github.com/forthal/terraform-provider-routeros/commit/e1c6f6593fd7157e3175cba94cf76a65954f7a21))
* **mpls_traffic_eng_path:** add the paths of tunnels ([8a18e57](https://github.com/forthal/terraform-provider-routeros/commit/8a18e5724e44759f816b73bbff483d01166daf8b))
* **mpls_traffic_eng_tunnel:** add tunnels with a bandwidth of their own ([9373b1d](https://github.com/forthal/terraform-provider-routeros/commit/9373b1dac2d1497cbba099a1d3b4fdb4ec233851))
* **provider:** remember which attributes the configuration had, for all of them ([ca9c756](https://github.com/forthal/terraform-provider-routeros/commit/ca9c756ace3b7bb2e23fb866aee334ed9566006a))
* **routing_bgp_vpls:** add VPLS that BGP finds the other routers of ([406e692](https://github.com/forthal/terraform-provider-routeros/commit/406e692459a51bd353759d8b8d09a174f87e40dd))
* **wifi:** add the missing fields, routeros_wifi_network and routeros_wifi_network_radio ([82e2de2](https://github.com/forthal/terraform-provider-routeros/commit/82e2de2c775515d42cab8802c7e34e7b21355383))

### Bug Fixes

* **provider:** plan no change where RouterOS shows an interface word as empty ([16abce6](https://github.com/forthal/terraform-provider-routeros/commit/16abce67ab2df6f43ca58f0f8879f48eb26d968b))
* **safe_mode:** say whether the order of a menu is back after an undo ([eb3e68b](https://github.com/forthal/terraform-provider-routeros/commit/eb3e68bbb313e85382537dde46461e4abccc9b5c))

## [2.23.0](https://github.com/forthal/terraform-provider-routeros/compare/v2.22.0...v2.23.0) (2026-12-28)

### ⚠ BREAKING CHANGES

* **system_script:** `routeros_system_script` with `launch_trigger` runs the script only when the value of `launch_trigger` changes. Over REST it ran with every update of the resource. If the script has to run when its source changes, put a hash of the source into `launch_trigger`, such as `sha256(local.source)`. Over the API the script never ran: a value that is in the state already does not run it after the upgrade either, so change the value. A script that ends with an error now fails the apply, and so does one that does not end in time: within `rest_timeout`, over REST within 60 seconds at most, and with `safe_mode` within `safe_mode_timeout` minus 16.5 seconds. The next apply runs it again. Start work that takes longer, or that restarts the router, in the background with `:execute`.

### Features

* **interface_bridge_mdb:** add static multicast entries of a bridge ([3f37239](https://github.com/forthal/terraform-provider-routeros/commit/3f3723944f3ac12562f67f399b36fab019445cf7))
* **interface_eoipv6:** add Ethernet tunnels over IPv6 ([6b21f64](https://github.com/forthal/terraform-provider-routeros/commit/6b21f64e2894680883751dad69ad0622fcf3064a))
* **interface_l2tp_server_binding:** add fixed interfaces for the users of the L2TP server ([1a64bfd](https://github.com/forthal/terraform-provider-routeros/commit/1a64bfd22004f6dda9dab973f227d56a59463b09))
* **interface_list_members:** add the data source ([d60ea3d](https://github.com/forthal/terraform-provider-routeros/commit/d60ea3def00b8108c080b1a75a821e2f5857e4e1))
* **interface_lists:** add the data source ([71d9b82](https://github.com/forthal/terraform-provider-routeros/commit/71d9b822c99240b4549d15366f6cdbd13cbe8b31))
* **interface_macsec_profile:** add the profiles of MACsec ([af90656](https://github.com/forthal/terraform-provider-routeros/commit/af9065687b7ebd010635727429201b098dd606ef))
* **interface_macsec:** add MACsec interfaces ([d949504](https://github.com/forthal/terraform-provider-routeros/commit/d9495046f0442181d93458d902b5e113309e034e))
* **interface_sstp_server_binding:** add fixed interfaces for the users of the SSTP server ([f5ff2ed](https://github.com/forthal/terraform-provider-routeros/commit/f5ff2edb55492c00bf7dec6e7c854f46d0ff2de0))
* **interface_xfrm:** add interfaces for IPsec by routes ([39a046a](https://github.com/forthal/terraform-provider-routeros/commit/39a046a784acaa65d382f370e82f8718d5149914))
* **ip_dhcp_server_options:** add the data source ([6142764](https://github.com/forthal/terraform-provider-routeros/commit/6142764f07651009ad96c0c1e6cc445e3a8bb2dc))
* **ip_dns_forwarders:** add the data source ([b83d8c4](https://github.com/forthal/terraform-provider-routeros/commit/b83d8c46d5f5a9e3f65fb9554740b474f6c82129))
* **ip_ipsec_key_psk:** add long shared keys for IPsec peers ([660869e](https://github.com/forthal/terraform-provider-routeros/commit/660869e0b2a527479dde9769d922fa98af215f60))
* **ip_ipsec_policy_group:** add interface, which binds the policies of a group to an xfrm interface ([76c2f7a](https://github.com/forthal/terraform-provider-routeros/commit/76c2f7a7af18c5e1861db1e8ac7bc3f8a6d4073d))
* **ip_ipsec_policy:** add active_interface ([47ec6ba](https://github.com/forthal/terraform-provider-routeros/commit/47ec6ba2f868e357c5e92c584e6b872c874b9567))
* **ip_kid_control_device:** add the devices of Kid Control ([f583439](https://github.com/forthal/terraform-provider-routeros/commit/f5834394c6dcfad88f16b586c01c1711000887f3))
* **ip_kid_control:** add the profiles of Kid Control ([e0e1c7b](https://github.com/forthal/terraform-provider-routeros/commit/e0e1c7b0520fcca4a4f0de2a96f94c712114db62))
* **ip_pools:** add the data source ([5d23e8b](https://github.com/forthal/terraform-provider-routeros/commit/5d23e8be48357f63790b93fb9f2c357e6ed3bf8c))
* **ip_proxy_access:** add the access rules of the web proxy ([84f967c](https://github.com/forthal/terraform-provider-routeros/commit/84f967c4be976b993a9774ca857ab319c1f395de))
* **ip_proxy_cache:** add the cache rules of the web proxy ([40d83fa](https://github.com/forthal/terraform-provider-routeros/commit/40d83fa4d18242a7d91eca5b90a559667247e1f7))
* **ip_proxy_direct:** add the rules for requests that go past the parent proxy ([29fe1f1](https://github.com/forthal/terraform-provider-routeros/commit/29fe1f1d03fd965376cb74488caa9df3f3e42a3e))
* **ip_proxy:** add the settings of the web proxy ([a950fce](https://github.com/forthal/terraform-provider-routeros/commit/a950fcec1808195c0121ce9948f55adf1a006cbf))
* **ip_socksify:** add services that send connections to a SOCKS5 server ([4e5ccdd](https://github.com/forthal/terraform-provider-routeros/commit/4e5ccdd1685052875a68afb966c48cb42b39cde3))
* **ip_ssh_known_hosts:** add the SSH servers that the router trusts ([2899381](https://github.com/forthal/terraform-provider-routeros/commit/28993810f7a2ae8244575c1b617f4593d19a6ee6))
* **ip_vrfs:** add the data source ([488c1df](https://github.com/forthal/terraform-provider-routeros/commit/488c1dfa3e8d3db7bd343a5a6c4cbd8bd7a0f758))
* **ipv6_neighbor:** add static entries of the IPv6 neighbor table ([0758af4](https://github.com/forthal/terraform-provider-routeros/commit/0758af4211fbcdd7b4602bd36b7f14996785c6d3))
* **ipv6_routes:** add the data source ([a73b46f](https://github.com/forthal/terraform-provider-routeros/commit/a73b46f71c827064a7da30d18fb45effdf3d5b24))
* **ppp_l2tp_secret:** add the secrets of L2TP tunnels ([2fe89f1](https://github.com/forthal/terraform-provider-routeros/commit/2fe89f1945b438b79c23a5006875caa8f4ad527f))
* **ppp_secrets:** add the data source ([bdc3032](https://github.com/forthal/terraform-provider-routeros/commit/bdc3032a1e28c732694d87d5cfc3d7eb8a5b34b3))
* **routing_filter_community_ext_list:** add lists of extended BGP communities ([e97f2b5](https://github.com/forthal/terraform-provider-routeros/commit/e97f2b52996cff5d4c1a9d1394abe80594d29c14))
* **routing_filter_community_ext_list:** refuse numbers that have no place in a community ([07a564d](https://github.com/forthal/terraform-provider-routeros/commit/07a564d1d7e801cd7410d80ab98b8035e316f74a))
* **routing_filter_community_large_list:** add lists of large BGP communities ([69c104c](https://github.com/forthal/terraform-provider-routeros/commit/69c104c4b5bed26732b72b52b13259e3659605c3))
* **routing_filter_community_list:** add lists of BGP communities ([c9361c2](https://github.com/forthal/terraform-provider-routeros/commit/c9361c2e252364bec88097515b9b675720d5bf7b))
* **routing_filter_num_list:** add lists of numbers for the routing filters ([4484aa5](https://github.com/forthal/terraform-provider-routeros/commit/4484aa5a7cfc0f04a8c3b55e27fe9ec8ede5a310))
* **routing_filter_select_rule:** add the rules that select routes for BGP ([564e383](https://github.com/forthal/terraform-provider-routeros/commit/564e383bbb011722a730c37b03299e6b4e744337))
* **routing_gmp:** add multicast groups that the router joins ([058eb89](https://github.com/forthal/terraform-provider-routeros/commit/058eb89a65bcd2cc0d249e3843268a3ca1651349))
* **routing_igmp_proxy_mfc:** add fixed rules of the IGMP proxy ([e2fd5cd](https://github.com/forthal/terraform-provider-routeros/commit/e2fd5cdc99afb7d69d70e67ec8db328ee7ad197e))
* **routing_isis_instance:** add instances of IS-IS ([aeeaffd](https://github.com/forthal/terraform-provider-routeros/commit/aeeaffdce68df44d4a11c3eefac660c97e1cf856))
* **routing_isis_interface_template:** add the interfaces of IS-IS ([a52faff](https://github.com/forthal/terraform-provider-routeros/commit/a52faff1034532322ca946b05387d73f4e9a623d))
* **routing_ospf_areas:** add the data source ([f4eb527](https://github.com/forthal/terraform-provider-routeros/commit/f4eb5279552cc086ee88f4415a70befd0bb96631))
* **routing_pimsm_bsr_candidate:** add candidates for the bootstrap router of PIM-SM ([92df674](https://github.com/forthal/terraform-provider-routeros/commit/92df67437f572a21d6c3b13e676d9485a0c6bd5d))
* **routing_pimsm_bsr_rp_candidate:** add candidates for the rendezvous point of PIM-SM ([618e447](https://github.com/forthal/terraform-provider-routeros/commit/618e447f9170256a006b50e292b5010818222861))
* **routing_pimsm_igmp_interface_template:** add the interfaces where PIM-SM asks the hosts ([7df6ab4](https://github.com/forthal/terraform-provider-routeros/commit/7df6ab42c872dcf54596e20ab6afe98c46ea0f4c))
* **routing_pimsm_instance:** add instances of PIM-SM ([d34f5c5](https://github.com/forthal/terraform-provider-routeros/commit/d34f5c51c5468cdd3ebd555b08cbdd106aaf77a2))
* **routing_pimsm_interface_template:** add the interfaces of PIM-SM ([1d8696a](https://github.com/forthal/terraform-provider-routeros/commit/1d8696ab00aaf1d8c5e4ff1f32d57d9ab0370571))
* **routing_pimsm_static_rp:** add fixed rendezvous points of PIM-SM ([c7ccdc6](https://github.com/forthal/terraform-provider-routeros/commit/c7ccdc63852cfe1b4269ae11680af283bfde2b5d))
* **routing_rip_instance:** add instances of RIP ([0da572c](https://github.com/forthal/terraform-provider-routeros/commit/0da572c1deff70547889cb28d019795a2321e745))
* **routing_rip_interface_template:** add the interfaces of RIP ([40a793a](https://github.com/forthal/terraform-provider-routeros/commit/40a793a27c8b0684aeaea164d2df2f6a38e34157))
* **routing_rip_keys:** add the keys that sign the updates of RIP ([b0385ae](https://github.com/forthal/terraform-provider-routeros/commit/b0385ae4cfa9f6b46149a618326f205b84ff293e))
* **routing_rip_static_neighbor:** add neighbors of RIP without multicast ([5511869](https://github.com/forthal/terraform-provider-routeros/commit/551186988ea61a43e4bbbce2134db23130a070a4))
* **routing_rpki:** add the servers that check the origin of a route ([7111901](https://github.com/forthal/terraform-provider-routeros/commit/71119013ab648162b5e42846f4d1a1f1acd08508))
* **routing_tables:** add the data source ([07f3c81](https://github.com/forthal/terraform-provider-routeros/commit/07f3c81da8a28a9551d750b93c988d799b3ef373))
* **tool_traffic_monitor:** add scripts that run at a rate of traffic ([db84e5b](https://github.com/forthal/terraform-provider-routeros/commit/db84e5b5e2a5b432112513e50be6b5cfa1e44e97))

### Bug Fixes

* **ip_firewall_nat:** take the name of a service in socksify_service ([cd09c69](https://github.com/forthal/terraform-provider-routeros/commit/cd09c69085d31617de2edb46b06f39dc7d2e23f9))
* **ip_ipsec_key:** rename a key in place ([68af963](https://github.com/forthal/terraform-provider-routeros/commit/68af96325c97505281399076e51769103ad4db35))
* **ip_routes:** leave out a disabled blackhole route where blackhole is false ([cf66d7f](https://github.com/forthal/terraform-provider-routeros/commit/cf66d7f7bdf6432696f44eefd355a5fffbc66024))
* **ip_vrf:** free the old name of a VRF that is renamed and disabled in one apply ([291fe2c](https://github.com/forthal/terraform-provider-routeros/commit/291fe2c7e09b406e8ec464bae242f1b1b72f75b2))
* **move_items:** find the menu of a resource whose path has a hyphen ([f020f06](https://github.com/forthal/terraform-provider-routeros/commit/f020f06a96f292bf3eaa9124b56f651db453d0e5))
* **move_items:** refuse a resource without a menu, and name the menu in an error ([174a079](https://github.com/forthal/terraform-provider-routeros/commit/174a07981e23ee5015a477792e0f93c77c3cb090))
* **move_items:** take the path of a menu with a hyphen ([4099c24](https://github.com/forthal/terraform-provider-routeros/commit/4099c24516e4e2efc830e1f3be052e6fb6acb424))
* **system_script:** run the script when launch_trigger changes, over the API, too ([0ea5ef8](https://github.com/forthal/terraform-provider-routeros/commit/0ea5ef84c3c6432b9d6697e2d2cec5530ac45a43))

## [2.22.0](https://github.com/forthal/terraform-provider-routeros/compare/v2.21.0...v2.22.0) (2026-12-27)

### Features

* **app_settings:** add the settings of the apps ([c6c8735](https://github.com/forthal/terraform-provider-routeros/commit/c6c8735f7c1c94f39ca956c89cd58ef669b16897))
* **app:** add the apps of one's own ([1861bf7](https://github.com/forthal/terraform-provider-routeros/commit/1861bf7a3fb0c1ff60112a51540dc6cb81900b46))
* **interface_lte_settings:** add the settings for all LTE modems ([5a19842](https://github.com/forthal/terraform-provider-routeros/commit/5a198421f532d984b12356a60bbfaf7ed99de54c))
* **ip_reverse_proxy:** add the rules of the reverse proxy ([1f18a59](https://github.com/forthal/terraform-provider-routeros/commit/1f18a5923385fc11f97345d295cbbad0345c871b))
* **ip_service_webserver:** add what the web server of the router offers ([255ecec](https://github.com/forthal/terraform-provider-routeros/commit/255ececa33d5dc07ddddd83e07bcc3786dff7c9c))
* **tool_sms:** add the settings for SMS ([3188750](https://github.com/forthal/terraform-provider-routeros/commit/318875059eff7e5913b8041d71e5c0611927577b))

### Bug Fixes

* **firewall:** stop showing a change in every plan for an address_list_timeout of 0 ([62b6773](https://github.com/forthal/terraform-provider-routeros/commit/62b677376153c29c4934b0916dc6a798972217b4))
* **firewall:** write icmp_options without a code over a rule that kept its old code ([a658db9](https://github.com/forthal/terraform-provider-routeros/commit/a658db99b546d4c668677ec9adb52517cebce654))
* **interface_lte:** do not send the PIN of the SIM card again when another attribute changes ([6ca0268](https://github.com/forthal/terraform-provider-routeros/commit/6ca02689e94bde8a89d91d0c3d615a456d460813))
* **ip_dhcp_server_alert:** stop showing a change in every plan for an alert_timeout of 0 ([11bdc73](https://github.com/forthal/terraform-provider-routeros/commit/11bdc73a6a7fe06dbecaed8402e65a821a13d50f))
* **ip_dhcp_server_config:** stop showing a change in every plan for store_leases_disk = "0" ([e2f8d38](https://github.com/forthal/terraform-provider-routeros/commit/e2f8d38082c81d7892aec3461e5c919514da49da))

## [2.21.0](https://github.com/forthal/terraform-provider-routeros/compare/v2.20.0...v2.21.0) (2026-12-26)

### Features

* **ip_smb_shares:** add the shares of the SMB server ([04db6c7](https://github.com/forthal/terraform-provider-routeros/commit/04db6c7700cff13128f583864c239d62f7325d99))
* **ip_smb_users:** add the users of the SMB server ([f03d65a](https://github.com/forthal/terraform-provider-routeros/commit/f03d65aca38fa13cf6fea2ed1e11547ed57ebc34))
* **ip_socks_access:** add the access rules of the SOCKS server ([ceb23ac](https://github.com/forthal/terraform-provider-routeros/commit/ceb23accac7e7f484ab933266d91992331c37ab0))
* **ip_socks_users:** add the users of the SOCKS server ([4b3d938](https://github.com/forthal/terraform-provider-routeros/commit/4b3d938462a0f4855c17cbfa6f86c3e873095933))
* **ip_socks:** add the SOCKS server ([3ac01d6](https://github.com/forthal/terraform-provider-routeros/commit/3ac01d681d16d4791721f04b888230e1cd56eaab))
* **ipv6_dhcp_relay_option:** add the options of the DHCPv6 relay ([cb3d370](https://github.com/forthal/terraform-provider-routeros/commit/cb3d37008bf7f628c954264ace08a6c7a014a937))
* **ipv6_dhcp_relay:** add the DHCPv6 relay ([df43bf0](https://github.com/forthal/terraform-provider-routeros/commit/df43bf0a443180bab270715811b12aca082c38b6))
* **ipv6_nd_prefix_default:** add the defaults of the advertised prefixes ([53afae7](https://github.com/forthal/terraform-provider-routeros/commit/53afae7510e2dceb595de691ec84d1447047bffc))
* **ipv6_nd_proxy:** add the proxy for Neighbor Discovery ([1426e40](https://github.com/forthal/terraform-provider-routeros/commit/1426e407c42910b61b607aab00950ebd63a2c9c6))
* **ipv6_nd_settings:** add the settings for received router advertisements ([bbcaef9](https://github.com/forthal/terraform-provider-routeros/commit/bbcaef9a4746bdcf55b88251bcb64295c020ce53))
* **queue_interface:** add the queue of an interface ([4b218af](https://github.com/forthal/terraform-provider-routeros/commit/4b218afe923172761c68cab758553ae2c74c5bbb))
* **routing_ospf_static_neighbor:** add the static neighbors of OSPF ([d3712e7](https://github.com/forthal/terraform-provider-routeros/commit/d3712e7887511f02567ceea3971c719ac68e2909))
* **tool_graphing:** add the settings for all graphs ([015de48](https://github.com/forthal/terraform-provider-routeros/commit/015de48622f73b9953c81d1452fadec9db58347d))

### Bug Fixes

* **firewall:** turn logging off when `log` is removed from a rule ([4a47abe](https://github.com/forthal/terraform-provider-routeros/commit/4a47abe0266f68366137322dc509c423a3aaff07))
* **provider:** name the item that RouterOS does not have ([2aa796f](https://github.com/forthal/terraform-provider-routeros/commit/2aa796fae76ed3d76889efd301fa8e896d51b1cf))
* **provider:** show no change in every plan for a time of 0 that RouterOS turns into a word ([ceebfa8](https://github.com/forthal/terraform-provider-routeros/commit/ceebfa84afe0bc1dafeab13c5ebda59975836dcc))
* **user_manager:** show no change in every plan for the vendor 0 and the start time 0 ([ec6653f](https://github.com/forthal/terraform-provider-routeros/commit/ec6653f088afbf0f09a92cf470d6671c37b950c0))

## [2.20.0](https://github.com/forthal/terraform-provider-routeros/compare/v2.19.0...v2.20.0) (2026-12-26)

### Features

* **interface_bridge_nat:** add the NAT rules of a bridge ([4a25f26](https://github.com/forthal/terraform-provider-routeros/commit/4a25f26d1fbda534a6a8879211f8bf1c56202485))
* **ip_dhcp_server_alert:** add the alerts about unknown DHCP servers ([e41a428](https://github.com/forthal/terraform-provider-routeros/commit/e41a428623f71e566689e2e1d67499e09c7fba47))
* **ipv6_firewall_raw:** add the raw table of the IPv6 firewall ([c0ec674](https://github.com/forthal/terraform-provider-routeros/commit/c0ec674b9cf74a85c438522129e7f5b69e8dd34d))
* **system_ntp_client_servers:** add the servers of the NTP client ([a5d01f6](https://github.com/forthal/terraform-provider-routeros/commit/a5d01f64765dac3fc88df0f7139d897c4a8aff1f))
* **system_ntp_key:** add the keys of the NTP client and server ([2a395b0](https://github.com/forthal/terraform-provider-routeros/commit/2a395b037bbe3a977f891d2e683fd3fcbf972a81))
* **system_ntp_server:** use an NTP key that the same apply has just added ([76c6d57](https://github.com/forthal/terraform-provider-routeros/commit/76c6d5746b2824b40b8a7c47291eea205b784d05))

### Bug Fixes

* **interface_bridge_filter:** refuse in the plan the addresses that RouterOS refuses, and take a netmask ([17ef987](https://github.com/forthal/terraform-provider-routeros/commit/17ef987f27639bc6e5e34791087a54fdef0328cd))
* **interface_wireguard:** show no change for the same private key in another form ([9f0b371](https://github.com/forthal/terraform-provider-routeros/commit/9f0b37165b0df282b18965d4836b25e04d948b44))
* **ipv6_firewall_raw:** show no change for an address in another form ([ca7950b](https://github.com/forthal/terraform-provider-routeros/commit/ca7950b724a266b23f82fc4112b15900e72691e1))
* **provider:** count the changes of a `safe_mode` check without long answers ([1b4a31a](https://github.com/forthal/terraform-provider-routeros/commit/1b4a31abe1e4201f8fb29b65606396feb4afb472))
* **provider:** name the matchers of a provisioning rule first when they are cleared ([988f65f](https://github.com/forthal/terraform-provider-routeros/commit/988f65ffac2df184a5962e65485ae2d0fae2a46e))
* **provider:** undo all changes made together, with `safe_mode` ([b8f97c1](https://github.com/forthal/terraform-provider-routeros/commit/b8f97c1e8f2ca266d66dded3eac654dba0430d08))

## [2.19.0](https://github.com/forthal/terraform-provider-routeros/compare/v2.18.0...v2.19.0) (2026-12-25)

### Features

* **provider:** undo a change that cuts the provider off, with `safe_mode` ([953321d](https://github.com/forthal/terraform-provider-routeros/commit/953321d916f47cd4ba2a1590f9423994c3d02bc1))

## [2.18.0](https://github.com/forthal/terraform-provider-routeros/compare/v2.17.0...v2.18.0) (2026-12-25)

### ⚠ BREAKING CHANGES

* **bridge_filter:** check `passthrough` of `routeros_interface_bridge_filter` in the first plan after the update. A `false` that was added to an existing rule was never sent, and now it is: with `action = "set-priority"`, the rules after this one do not see the packet any more. Write `true` if they should. Removing the line now sets it to `true`; before, a `false` stayed on the router. The first apply after an import or an update from 2.17 or older does the same with a `false` that the state has and the configuration does not, and warns: write the line into the configuration to keep it. With `action = "mark-packet"` RouterOS ignores a `false`, so nothing changes for the traffic, but there is a warning until you remove the line. An import of such a rule does not show the value, and the first apply does not clear it: write `passthrough = true` before you change the action, or a `no` that was set by hand takes effect.
* **datasource:** `dscp`, `ingress_priority` and `priority` of the rules in `routeros_ip_firewall`, `routeros_firewall` and `routeros_ipv6_firewall` are text. Only `priority` of the `mangle` rules in the first two already was. This matters for expressions that use them:

- `rule.dscp == 3` is always false now, without an error. Write `rule.dscp == "3"`.
- `rule.dscp != 3` is always true now, also without an error. Write `rule.dscp != "3"`.
- A rule without a value has `""` and no longer `0`, so write `rule.dscp == ""` instead of `rule.dscp == 0`. A rule for the number 0 has `"0"`.
- `rule.dscp > 10` and `tonumber(rule.dscp)` fail for `""` and for `"!3"`. Say with `try` what such a rule counts as.

```terraform
data "routeros_ip_firewall" "fw" {
  rules {}
}

locals {
  # Before: rule.dscp == 46
  voice = [for rule in data.routeros_ip_firewall.fw.rules : rule.id if rule.dscp == "46"]

  # Before: rule.dscp > 10
  high = [for rule in data.routeros_ip_firewall.fw.rules : rule.id if try(tonumber(rule.dscp), 0) > 10]
}
```

A `filter` with one of them does not change.
* **provider:** the first plan after an import or an update from 2.17 or older
can show `false -> null` or `0 -> null` for an attribute that is not in the
configuration, and its apply clears it on the router: `conflict_detection` of a
DHCP server goes back to `yes`, and so does `advertise` of an IPv6 address with a
prefix length of 64. Write the line into the configuration before to keep the
value.
* **provider:** the first apply after the update of the provider, or after an import, clears on the router the values that only the router has and the configuration does not. This includes what protects the router or its clients, also where older releases kept it, such as `mac_address` and `type` of `routeros_ip_hotspot_ip_binding`, `remote_certificate` of `routeros_ip_ipsec_identity`, and `management_protection` of `routeros_wifi_security`. Check the first plan before you apply it: it shows them with `-> null`, and a warning names them, first those that protect something; an attribute with a default of the provider shows as a change to it, without a warning, such as `security` of `routeros_snmp_community` to `none`. Write every value that should stay into the configuration. The plan can also show a `false`, `0`, `""` or `[]` of the configuration as new, which 2.17.0 never sent: the apply writes it. `pin` and `band` of `routeros_interface_lte` are not cleared, as nobody measured how: the modem keeps them, but Terraform manages them only with a line in the configuration, so write them there, too.
* **provider:** a reference to an attribute that is not in the configuration, such as `routeros_ip_pool.lan.comment`, is `null` after the first apply that changes the resource. Before, it was the value of the router. Write the value into the configuration, or read it with a data source. This is not so for attributes that always have a value, such as `igmp_snooping` of a bridge: they keep the value of the router. Nested blocks, and `blackhole` of a route, are cleared on the router when they are left out, as before, and an attribute with a default of the provider, such as `distance` of a route, is set to it.
* **provider:** removing an attribute that RouterOS cannot clear, or that the provider does not clear, is an error in the plan, such as `mtu` of `routeros_capsman_datapath`, `leds` of `routeros_system_led` or `password` of `routeros_system_user`. Put the line back, or do what else the error says. A `terraform destroy` of a resource with such a removal needs `-refresh=false`.
* **datasource:** a `filter` with `false` can return more items than before, and other ones for `blackhole = false` of `routeros_ip_routes`. Check the configurations that use the result, above all in `for_each`, `count` or an index such as `routes[0]`: the plan shows what they would add or change. This one returned no rule, and now returns every rule of the chain that is not disabled:

```terraform
data "routeros_ip_firewall" "input" {
  rules {
    filter = {
      chain    = "input"
      disabled = false
    }
  }
}
```

To get fewer items, add another condition. In `routeros_ip_services`, `services` is now empty with `dynamic = true`, and `dynamic_services` with `dynamic = false`: remove `dynamic` from the `filter` to get both lists as before.

### Features

* **datasource:** look for one of several values with `match` ([dbab21f](https://github.com/forthal/terraform-provider-routeros/commit/dbab21f0adcc97a15423bb98d6eb89269228ea3c))

### Bug Fixes

* **bridge_filter:** send `passthrough` when it is added or removed ([5ff219a](https://github.com/forthal/terraform-provider-routeros/commit/5ff219a436a73f0f92981ee08990f592a1fb24aa))
* **datasource:** `false` in `filter` finds items whose flag RouterOS leaves out ([5ecfd8b](https://github.com/forthal/terraform-provider-routeros/commit/5ecfd8b19bfd7597af444b6bbd740923b7b420fd))
* **datasource:** find items by `id`, and services by `address`, in `filter` ([b91f603](https://github.com/forthal/terraform-provider-routeros/commit/b91f6039b9831c05ec7f6aa608607b24b49ef526))
* **datasource:** read `mangle` and `nat` in `routeros_ipv6_firewall` ([ac6803a](https://github.com/forthal/terraform-provider-routeros/commit/ac6803a85ed4983705d553d2142f01efd6de6d49))
* **datasource:** read a firewall rule with a negated DSCP or priority ([ad95eda](https://github.com/forthal/terraform-provider-routeros/commit/ad95eda087e17bb2df7b6685d0a1b0dd66c12f37))
* **datasource:** show `comment` of an ARP entry, and the missing fields of bridge filter rules ([070a2f5](https://github.com/forthal/terraform-provider-routeros/commit/070a2f5eebf4eebfb4d7614c79713bb4be6f885b))
* **provider:** clear a false or a 0 that only the router has, where it has another value without it ([4c0b68c](https://github.com/forthal/terraform-provider-routeros/commit/4c0b68cf6a2030c0271ba5af338554a8250ee917))
* **provider:** clear advertise of an IPv6 address to the default for its prefix length ([cfa037e](https://github.com/forthal/terraform-provider-routeros/commit/cfa037e79108018615e646c26b95124b63724aa8))
* **provider:** clear an attribute that is removed from the configuration, and leave alone one that never was in it ([abe2289](https://github.com/forthal/terraform-provider-routeros/commit/abe2289cba1397bb9791432299a53756c7f9222f))
* **provider:** keep a resource in the state if the REST answer to its read is cut off ([bff5247](https://github.com/forthal/terraform-provider-routeros/commit/bff5247178b7dd3d909c7093b6bd766b826b44fe))
* **provider:** leave a routing ID on when disabled is removed from the configuration ([f412f15](https://github.com/forthal/terraform-provider-routeros/commit/f412f158fa4972e90a25a103f35a4581be9e9d96))
* **provider:** warn when the first apply sets an attribute to a default of the provider ([21a292c](https://github.com/forthal/terraform-provider-routeros/commit/21a292c047319750eab4d19099f7c24838242c7a))
* **system_certificate:** replace a certificate of a CA under the same name ([eea3597](https://github.com/forthal/terraform-provider-routeros/commit/eea3597bc37aafab5149468c798ab85099ff1a7d))
* **system_certificate:** say what to do if a revoked certificate has the name of a new one ([1695820](https://github.com/forthal/terraform-provider-routeros/commit/1695820e4fbd231cefa9d5f980b317d6ae536094))
* **system_certificate:** wait for a signature that takes longer than a request may ([61c0c3f](https://github.com/forthal/terraform-provider-routeros/commit/61c0c3f84915b2203565b8df793bd514368ef939))
* **system_certificate:** wait until the certificate is signed, with a `timeouts` block ([6ccb23d](https://github.com/forthal/terraform-provider-routeros/commit/6ccb23d09a9a1664623d85b036e2a4ca27f2f485))

## [2.17.0](https://github.com/forthal/terraform-provider-routeros/compare/v2.16.0...v2.17.0) (2026-12-25)

### ⚠ BREAKING CHANGES

* **ppp_profile:** `use_encryption`, `use_ipv6` and `use_mpls` of `routeros_ppp_profile` no longer take `require`. Write `required` instead: RouterOS stores that word for both, so the plan shows no change.
* **system_certificate:** an import with `cert_file_content` is an error if one of the certificates in it is indented, damaged or commented out, or starts with `BEGIN TRUSTED CERTIFICATE` or `BEGIN X509 CERTIFICATE`, also if another one is correct. RouterOS skips such a certificate. Correct its PEM text, or remove it from the file. `openssl x509` writes one with the right header. In a heredoc, `<<-EOT` removes the indentation. A certificate that is imported already is not affected until it is replaced.
* **interface_wireguard_peer:** `private_key` of `routeros_interface_wireguard_peer` takes only a key of 32 bytes in base64 (44 characters, as `wg genkey` writes it), `auto`, `none` or an empty value. Any other value is an error in the plan. RouterOS did not use such a value as written, and every plan showed a change: set the correct key, or remove the attribute.
* **tool_sniffer:** an apply or a destroy of `routeros_tool_sniffer` that has to start or stop the sniffer fails if the login of the provider does not have both policies `sniff` and `test`. Before, it ended without an error, and did not start or stop the sniffer. Add both policies to the group of the login, or set `enabled = false` if the sniffer is not running.

### Features

* **ppp_profile:** refuse `require`, for which RouterOS has the word `required` ([941ef73](https://github.com/forthal/terraform-provider-routeros/commit/941ef73a5f6369c196683ce573747143707cbe99))

### Bug Fixes

* **interface_wireguard_peer:** refuse a `private_key` that is not a key ([bbb41f6](https://github.com/forthal/terraform-provider-routeros/commit/bbb41f61cbd287187e8f8185ca96adbb477f2749))
* **system_certificate:** refuse a `cert_file_content` with an indented or damaged certificate ([8ef3c5a](https://github.com/forthal/terraform-provider-routeros/commit/8ef3c5a14553eb1e9df826d8f85821667f87945a))
* **tool_sniffer:** fail the apply when RouterOS does not start or stop the sniffer ([fbd53e2](https://github.com/forthal/terraform-provider-routeros/commit/fbd53e293fdd3708c86efb6315e74285e8c34d45))

## [2.16.0](https://github.com/forthal/terraform-provider-routeros/compare/v2.15.0...v2.16.0) (2026-12-24)

### Features

* **ip_dhcp_server_leases:** add `lease_time`, `rate_limit`, `routes`, the relay agent IDs and 11 more fields ([fe3c6b9](https://github.com/forthal/terraform-provider-routeros/commit/fe3c6b91f6e70ea97e0b4fcb10b5c0e9912b7187))
* **provider:** bulk_read_refresh reads many resources of one kind at once ([4809562](https://github.com/forthal/terraform-provider-routeros/commit/4809562672aac0bc773b229f4481cd5cfb9bb9a4))
* **user_manager_settings:** add `radsec_certificate` ([e18011d](https://github.com/forthal/terraform-provider-routeros/commit/e18011d7b4b20b68f28e2294efb7236feb23439f))

### Bug Fixes

* **user_manager_user_profile:** replace the item when the user or the profile changes ([f132e38](https://github.com/forthal/terraform-provider-routeros/commit/f132e3891bcd85b1a86b2bededc8b0c5304a4ae9))
* **wifi_security:** accept every text of 2 to 96 bytes in `ft_nas_identifier` ([fac1929](https://github.com/forthal/terraform-provider-routeros/commit/fac1929b62c354453d56d38ca7a46d6030a8b736))

## [2.15.0](https://github.com/forthal/terraform-provider-routeros/compare/v2.14.0...v2.15.0) (2026-12-24)

### ⚠ BREAKING CHANGES

* **system_certificate:** these imports worked with 2.14.0, and are now errors when
routeros_system_certificate creates the certificate. Certificates in the
state are not affected until they are replaced.
- The router already has a certificate with the name, and RouterOS imports
nothing: it has the same certificate already, under this or another name, or
cannot use the file. 2.14.0 took the certificate with that name into the
state, and a destroy deleted it. If the file is damaged or its PEM text is
indented, correct it and choose a free name. If the router has the same
certificate, another name does not help. If the resource is not in the state,
remove it from the configuration and use the certificate by its name on the
router. If it is in the state, keep it: removing it from the configuration
deletes the certificate on the router. Before you delete a certificate on the
router yourself, check that no service, such as www-ssl, api-ssl or a VPN,
uses it.
- cert_file_content has a chain, and the router has its certificate already,
but not an issuer. 2.14.0 imported the issuer in its place, with the name of
the resource. Do the same as for a certificate that the router has, and
import the issuer with its own resource.
- cert_file_content has several certificates, and the provider cannot read one
of them. Leave only the certificate of the resource in it.
- RouterOS skipped the private key, because the passphrase is wrong, the key
belongs to another certificate, or its PEM text is damaged or indented.
2.14.0 left the certificate without a key. Correct the passphrase or the key,
or remove key_file_content or key_file_name if the certificate needs no key.
The same goes for a private key in cert_file_content. For a certificate in the
state, this replaces it.
- RouterOS imported no certificate from the file of the certificate, because it
cannot use the file or has that certificate already, but a new one from the
file of the key, and 2.14.0 took that one. Put the certificate of the resource
in cert_file_content or cert_file_name, and only the key in the file of the key.

Co-authored-by: Anton Petryk <TohaUA@users.noreply.github.com>
* **system_clock:** `date` and `time` of `routeros_system_clock` have the value that was applied, and no longer what the clock shows. The first plan after the upgrade from a release up to 2.14.0, or after an import, shows them once as a change if they are in the configuration; the apply puts them into the state with a warning and does not touch the clock. A value that is changed together with the upgrade is not written either: use `terraform apply -replace` to write it. An attribute that the configuration leaves out no longer has the current reading, so change outputs and references that use it as the current date or time. A release up to 2.14.0 cannot read the new state.

Co-authored-by: Anton Petryk <TohaUA@users.noreply.github.com>
* **client:** two configurations of the provider that did not work as written are now errors.

`hosturl` has to be the address at which the router itself answers over REST. Until now the provider followed redirects, for example from a reverse proxy that sends `http://` to `https://`: reads worked, and most writes were lost without an error. If the error says that a request was redirected, set `hosturl` to the target:

```terraform
// before
provider "routeros" {
  hosturl = "http://router.example"
}

// after
provider "routeros" {
  hosturl = "https://router.example"
}
```

Before the first apply with the new `hosturl`, read the plan. Every write that went through a redirect with 301, 302 or 303 was lost, and the state may be wrong (307 and 308 keep the write):

- A resource that was created may have the `id` of another item of the router in the state, the first one of its menu. The plan then shows a change or a replacement of that other item, and an apply would overwrite or delete it. A destroy, or taking the resource out of the configuration, would delete it, too. Compare the `id` with the router. Remove such a resource from the state with `terraform state rm`, and then let Terraform create it, or import the right item.
- An object that was destroyed, also for a replacement, is still on the router, and no plan shows it. Delete it by hand.
- A change of an item or of a setting shows up in the plan again, and an apply makes it. A value that RouterOS does not return, such as the password of a `routeros_system_user`, or most passwords and keys for a login without the policy `sensitive`, does not show up: the router still has the old one. Set it on the router, or change it in the configuration once more.

`ca_certificate` has to name a file with at least one certificate in PEM format, also where the connection does not use it, as with `http://` and `api://`. Convert a file in DER format with `openssl x509 -inform der -in ca.der -out ca.pem`, or remove the attribute if it is not needed.

Co-authored-by: Anton Petryk <TohaUA@users.noreply.github.com>
* **container:** `routeros_container` is replaced when `layer_dir` in the configuration is another directory than the container has. Before, RouterOS ignored or refused the new directory, and the container stayed. With the old container RouterOS deletes its `root_dir` and whatever the container wrote there. Review the first plan after the upgrade: if it replaces a container for `layer_dir`, remove `layer_dir` from the configuration to keep the container. A container that was added without `layer_dir` has none of its own: any directory, also the one of `/container/config`, replaces it. For one that was added with `layer_dir`, the directory it has works, too. Keep persistent data on a `mount`, and block a replacement with `prevent_destroy`:

```terraform
resource "routeros_container" "app" {
  # ...
  root_dir  = "usb1/app/root"
  layer_dir = "usb1/layers"               # the directory the container was added with
  mount     = ["/usb1/app/data:/data:rw"] # stays when the container is replaced

  lifecycle {
    prevent_destroy = true # a plan that replaces the container fails
  }
}
```

### Features

* **provider:** add `tls_fingerprint` to pin the certificate of the router ([02e208e](https://github.com/forthal/terraform-provider-routeros/commit/02e208e36dabc54d9ac20896fb1b54b28f96f9c9))
* **routing_bgp:** take the AS number of a connection from its template or instance when as is left out ([94dec16](https://github.com/forthal/terraform-provider-routeros/commit/94dec1609eab2180280fb1b06b4e72e74f56cd56))

### Bug Fixes

* **client:** refuse a redirect over REST and a `ca_certificate` file without a certificate ([aeecace](https://github.com/forthal/terraform-provider-routeros/commit/aeecace311ce13e72b81e9c0b7fb21c87c1972ed))
* **client:** return an error for a `hosturl` with an unknown scheme ([ca468cc](https://github.com/forthal/terraform-provider-routeros/commit/ca468cc8d9d8b28e314df09f7730b05d454cb09f))
* **container:** compare directories as RouterOS reads them, and replace a container for a new layer_dir ([27294cf](https://github.com/forthal/terraform-provider-routeros/commit/27294cf3f63af4c967c0cc3996c6066450ca68c5))
* **container:** show no change for the same time written in another way ([1b5cb47](https://github.com/forthal/terraform-provider-routeros/commit/1b5cb47762ed3843b5c0616c738f2385bb0eecaa))
* **ip_service:** accept the service `reverse-proxy` ([4e720bc](https://github.com/forthal/terraform-provider-routeros/commit/4e720bce80a58789485b454e55889b50319e31cd))
* **queue_type:** check the words of `cake_overhead_scheme` ([ef9416b](https://github.com/forthal/terraform-provider-routeros/commit/ef9416bc33e4f2421c793ee12e413d66838a89da))
* refuse a time a fraction of a second too long at plan ([9d20208](https://github.com/forthal/terraform-provider-routeros/commit/9d202082b3071602347d71cb76f40ce02ab68efd))
* **system_certificate:** remove the key file of a failed import, and set trust_store and trusted ([719a22d](https://github.com/forthal/terraform-provider-routeros/commit/719a22d74cee44c789ce5b07e66048bcc4d0f69c))
* **system_clock:** write date and time only when they change ([ab7acda](https://github.com/forthal/terraform-provider-routeros/commit/ab7acdae5dc1b2fb6d27babec7ddfc289479fd2c))
* **system_routerboard_settings:** refuse reformat times out of range at plan ([c2d5ed6](https://github.com/forthal/terraform-provider-routeros/commit/c2d5ed616d2c3718e0802af969cf28db415e112d))
* **wifi_easy_connect:** accept the type `WPA` ([6ec7bef](https://github.com/forthal/terraform-provider-routeros/commit/6ec7befabe740f30360cf4dd97c0d60bd88acf27))
* **wireguard_peer:** drop white space around `public_key` ([1f19c29](https://github.com/forthal/terraform-provider-routeros/commit/1f19c29edbad398a4acee54128654152fe35c036))
* **wireguard:** drop white space around `private_key` ([e4914ff](https://github.com/forthal/terraform-provider-routeros/commit/e4914ffffc54296e69e432d2a047f52f6d7a4d38))

## [2.14.0](https://github.com/forthal/terraform-provider-routeros/compare/v2.13.0...v2.14.0) (2026-12-24)

### ⚠ BREAKING CHANGES

* **wireguard_peer:** on RouterOS before 7.25 the plan refuses `private_key = "auto"` together with `public_key` in `routeros_interface_wireguard_peer` and `routeros_wireguard_peer` in the same cases as on 7.25 and later, so also for a new peer. The note on these resources that names fewer cases for releases before 7.25 no longer applies. Remove `public_key`; the keys on the router stay, and the attribute has the calculated key.
* **wireguard_peer:** on RouterOS 7.25 and later the plan refuses `private_key = "auto"` together with `public_key` in `routeros_interface_wireguard_peer` and `routeros_wireguard_peer`. RouterOS ignored that `public_key` and calculated one from the key it generated, so every plan showed a change, and every apply made new keys. Remove `public_key`; the keys on the router stay, also with a login without the policy `sensitive`, and the attribute has the calculated key:

```terraform
// before
resource "routeros_interface_wireguard_peer" "x" {
  interface       = "wg1"
  allowed_address = ["192.0.2.2/32"]
  private_key     = "auto"
  public_key      = "yGXQ7Y0p9ny/nrfx4z8dQ7S0mUHkV79+oF5yCkuGSQ4="
}

// after
resource "routeros_interface_wireguard_peer" "x" {
  interface       = "wg1"
  allowed_address = ["192.0.2.2/32"]
  private_key     = "auto"
}
```

On releases before 7.25 the plan refuses only a `public_key` that differs from the one of the router, next to a key that is generated already. Remove `public_key` there, too.

`private_key = "auto"` and `preshared_key = "auto"` no longer make a new key with each apply. To change a key, use `terraform apply -replace=ADDRESS` or set a key.

A `preshared_key` that is removed from the configuration stays on the router, as `private_key` does. To remove it, set `preshared_key = "none"`.
* **capsman:** the first plan after the upgrade can show values that somebody removed on the router long ago, in the `routeros_capsman_*` resources and in `time` of `routeros_interface_wireless_access_list`. An apply puts them back, so read the plan before an automatic apply. To leave the router as it is, remove the attribute from the configuration.

Three attributes of `routeros_capsman_access_list` have a default of the provider: `allow_signal_out_of_range` (`10s`), `signal_range` (`-120..120`) and `time` (the whole week). When such a value was removed on the router, the plan shows the default even if the configuration does not have the attribute. To leave the router as it is, use `ignore_changes`:

```terraform
resource "routeros_capsman_access_list" "x" {
  action = "accept"

  lifecycle {
    ignore_changes = [allow_signal_out_of_range, signal_range, time]
  }
}
```
* **interface_bridge_filter:** `arp_hardware_type`, `ingress_priority`, `vlan_id` and `vlan_priority` of `routeros_interface_bridge_filter` are text in the state now. A configuration with a number stays valid, and the state is converted on the first run. Three things to check, the first two of which **change what the rule matches**:

  * Up to 2.13.0 a `0` that was added to an existing rule, such as `ingress_priority = 0`, never reached the router, and no plan showed it. The first plan shows it now, as `+ ingress_priority = "0"`, and the apply narrows the rule to priority 0 (or VLAN 0 for `vlan_id`). Remove the attribute to keep the rule as it is.
  * Up to 2.12.0 the provider wrote `0` when one of them was removed from the configuration, and the rule then matched only `0`. The first plan shows it now, as `ingress_priority = "0" -> null`, and the apply removes the matcher, so the rule matches every value. Set the attribute to `0` to keep the rule as it is. The notes of 2.13.0 say that Terraform cannot show such a rule: that no longer holds.
  * A comparison with a number is always false now, without an error. Compare with text:

```terraform
// before
routeros_interface_bridge_filter.x.vlan_id == 10

// after
routeros_interface_bridge_filter.x.vlan_id == "10"
```
* the plan refuses an abbreviated RouterOS keyword, such as `no` for `none`, and the message lists the full words. RouterOS completed it, so the apply worked, but every later plan showed a change. Write the full word; nothing changes on the router:

```terraform
// before
resource "routeros_interface_bridge_port" "x" {
  bridge    = "bridge"
  interface = "ether2"
  horizon   = "no"
}

// after
resource "routeros_interface_bridge_port" "x" {
  bridge    = "bridge"
  interface = "ether2"
  horizon   = "none"
}
```

The same holds for the values of maps, such as `security = { wps = "dis" }` of `routeros_wifi`, which has to be `"disable"`, for a number that is the start of a word, such as `stop_signal = "9"` of `routeros_container`, which has to be `"9-SIGKILL"`, or `channel_width = "5"` of `routeros_interface_wireless`, which has to be `"5mhz"`, and for a word before a number, such as `ttl = "eq:64"` of a firewall rule, which has to be `"equal:64"`. `terraform validate` reports every such value.
* a password or key of exactly five asterisks (*****) is
refused, as it cannot be told from one that RouterOS hides. If the
configuration has the asterisks because an older release showed them, write
the secret itself. A password that really is ***** has to be changed.

If Terraform used a login without the policy sensitive, an older release
may have changed secrets on the router that are not in the configuration.
Up to 2.11.0, and with the upstream provider, any update of a resource
replaced some of them with the asterisks, which are easy to guess, such as
ipsec_secret of tunnels, and no plan showed it. 2.12.0 and 2.13.0 did where
the asterisks were the value of the attribute, for example with
ignore_changes. Up to 2.13.0, and with the upstream provider, most others,
such as passwords of PPP secrets and secret of RADIUS, had "-> null" in the
plan, and the apply sent an empty value, which removes the secret if
RouterOS takes it. No plan shows either after the update of the provider,
so:

1. See whether the group of the login has the policy sensitive, with
   "/user print" and "/user group print". If it always had it, as the group
   full does, there is nothing to do.
2. As a user with sensitive, run "/export terse show-sensitive" and search
   for *****. Without the policy every secret looks like that. The output
   has all passwords, so do not share it. Set each secret you find to a new
   value.
3. Set again every secret for which a plan with "-> null" was applied. The
   export shows no asterisks for these; if you do not remember which, look
   at these secrets on the router as a user with sensitive. The same goes
   for private_key of a WireGuard peer, which RouterOS removes when it gets
   the asterisks.

The page of the provider has the commands and more of the attributes.
Leaving an attribute out keeps what the router has.

### Features

* **ip_hotspot_user:** add `otp_secret`, the secret of the one-time password ([bee7c90](https://github.com/forthal/terraform-provider-routeros/commit/bee7c900a8e0cc06a638dde1996cee98bbd9dad3))
* **ppp_profile:** warn about `require` in `use_encryption`, `use_ipv6` and `use_mpls`: write `required`, as a later release will refuse `require` ([56ff752](https://github.com/forthal/terraform-provider-routeros/commit/56ff75290cbdce7703b63f9ad09a0d3283e27630))
* **tool_sniffer:** take a MAC address behind `!` in `filter_mac_address`, `filter_src_mac_address` and `filter_dst_mac_address` ([18ad6e9](https://github.com/forthal/terraform-provider-routeros/commit/18ad6e99128d81823a1cf25a50933d1de70d234b))
* **wireguard_peer:** generate a key once with `auto`, take `none` as no key, and make `public_key` optional ([c0e254a](https://github.com/forthal/terraform-provider-routeros/commit/c0e254a0da181cb330f05bce58d120dffb0884a5))

### Bug Fixes

* **capsman_configuration, interface_wireless:** accept `multicast_helper = "dhcp"` ([6a906de](https://github.com/forthal/terraform-provider-routeros/commit/6a906de913fa5d74302766f3f49bd871c1b5323b))
* **deps:** build with Go 1.27.5, which fixes 14 standard library vulnerabilities the provider can reach ([758c06f](https://github.com/forthal/terraform-provider-routeros/commit/758c06f227a645452552bca51c1dfb97c9c9918f))
* **interface_bridge_filter:** show a change when only `0` is added to a number matcher, or removed ([a3029e6](https://github.com/forthal/terraform-provider-routeros/commit/a3029e6eb25704accaa6b037f99c138e7835f946))
* **ip_routes:** show `blackhole = true` for a blackhole route in the data source ([486456d](https://github.com/forthal/terraform-provider-routeros/commit/486456dd66ad1b28df5eed0f205fc43c16926932))
* keep secrets in the state when the login may not read them ([fb00131](https://github.com/forthal/terraform-provider-routeros/commit/fb001316497e2cbc0a0b707f8c3cac08940dff8e))
* refuse the start of a RouterOS keyword at plan, and name the full words ([420db0a](https://github.com/forthal/terraform-provider-routeros/commit/420db0ab7806f0c281a8c406dd81cf5d2a0958dc))
* show in the plan a value removed on the router outside Terraform for the old CAPsMAN, and `time` of the old wireless access list ([b66e688](https://github.com/forthal/terraform-provider-routeros/commit/b66e6886d2579f9415eadd3d6066f19c71764eb8))
* **system_certificate:** name the certificate in the errors after an import ([fd33072](https://github.com/forthal/terraform-provider-routeros/commit/fd33072a24840516e6058f4b757db08e00e6acb7))
* take a MAC address in three more forms of RouterOS, such as `2:0:0:0:1:a` ([1d7b95b](https://github.com/forthal/terraform-provider-routeros/commit/1d7b95bd64fd2852ad48f6009e16eb22cacfd23b))
* take a MAC address with a dot after every byte, such as `02.00.00.00.01.0a`, as RouterOS does ([deb1ac9](https://github.com/forthal/terraform-provider-routeros/commit/deb1ac99928680fc69154828688fbfb95bafe71a))
* **wireguard_peer:** an update keeps a private key that is on the router and not in the configuration ([6718abe](https://github.com/forthal/terraform-provider-routeros/commit/6718abe4a97abc2ca7521c7e0efe57f39b8c3932))
* **wireguard_peer:** refuse `private_key = "auto"` next to `public_key` on RouterOS before 7.25, too ([d3a31b7](https://github.com/forthal/terraform-provider-routeros/commit/d3a31b762b3fe2b2ae453ad76f745f7a1cb42741))

### Documentation

* **capsman:** say what a plan shows after a value of the old CAPsMAN or wireless access list was removed on the router ([a15e03e](https://github.com/forthal/terraform-provider-routeros/commit/a15e03e416972e17ec0a52ad1a7c1842b4ff78cc))

## [2.13.0](https://github.com/forthal/terraform-provider-routeros/compare/v2.12.0...v2.13.0) (2026-12-23)

### ⚠ BREAKING CHANGES

* **guide:** **`terraform plan -refresh=false` shows an update once for
every resource with an attribute that became sensitive in this release** (the
entry on hidden passwords and keys lists them), without a changed value. The
state of the release before does not mark them as sensitive yet, and only a
plan with a refresh, the default, adds that: it does not show these updates.
Nothing is sent to the router. After the next `terraform apply`, also one
without changes, the plan with `-refresh=false` is empty again. A check with
`terraform plan -refresh=false -detailed-exitcode` reports a change until then.
* **interface_bridge_filter:** a rule of `routeros_interface_bridge_filter` that has `vlan_id` on the router and not in the configuration shows `vlan_id = 10 -> null` in the first plan, and the apply removes the matcher. Add `vlan_id` to the configuration to keep it. A rule in which an earlier removal of `arp_hardware_type`, `ingress_priority` or `vlan_priority` left `0` keeps matching `0`, and Terraform cannot show it: check such rules on the router, or set the attribute to another value, apply, and remove it again.
* **interface_bridge_filter:** `arp_gratuitous` of `routeros_interface_bridge_filter` now does what the configuration says. Check the rules that have it before the first apply:

  * `arp_gratuitous = false` matches only ARP packets that are not gratuitous. Until now the provider created the rule without this matcher, so it matched gratuitous packets as well. The first plan shows the change; to keep the rule as it is, remove the attribute.
  * A rule with `no` on the router was read as `true`, so a configuration written after an import can have `true` for it. The first plan then shows `"false" -> "true"`, and the apply would reverse the rule. Write `false` to keep it.

In the state the attribute is now text. A configuration with `true` or `false` stays valid, and the state is converted on the first run. A comparison with a bool is always false now, without an error:

```terraform
// before
routeros_interface_bridge_filter.x.arp_gratuitous == true

// after
routeros_interface_bridge_filter.x.arp_gratuitous == "true"
```
* **ip_route, ipv6_route:** `blackhole = false` of `routeros_ip_route` and `routeros_ipv6_route` now means that the route is not a blackhole. Until now it made the route one, as `true` did, and removing the attribute changed nothing. The first plan shows the blackhole routes on the router whose configuration has `false` or no `blackhole`, and the apply makes them normal routes, which send packets to their gateway. Set `blackhole = true` for the ones that should stay blackhole routes.
* Terraform now treats these attributes as sensitive:

- `private_passphrase` of `routeros_capsman_access_list`
- `security` of `routeros_capsman_configuration`, `routeros_capsman_interface`,
  `routeros_wifi` and `routeros_wifi_configuration` (the whole map, as it may
  have a `passphrase`)
- `env` and `env_current` of `routeros_container`
- `value` of `routeros_container_envs`
- `contents` of `routeros_file`
- `peer_cookie` and `send_cookie` of `routeros_interface_l2tp_ether`
- `ipsec_secret` of `routeros_interface_l2tp_server`
- `pin` of `routeros_interface_lte`
- `password` of `routeros_interface_lte_apn`
- `private_key` of `routeros_interface_wireguard_peer` and
  `routeros_wireguard_peer`
- `management_protection_key`, `private_key` and `private_pre_shared_key` of
  `routeros_interface_wireless_access_list`
- `mschapv2_password` of `routeros_interface_wireless_security_profiles`
- `raw_value` of `routeros_dhcp_client_option`,
  `routeros_ip_dhcp_client_option`, `routeros_ip_dhcp_server_option`,
  `routeros_ipv6_dhcp_client_option` and `routeros_ipv6_dhcp_server_option`
  (it repeats `value`, which stays visible)
- `name` of `routeros_snmp_community` (the password of SNMP v1 and v2c)
- `import.cert_file_content` and `import.key_file_content` of
  `routeros_system_certificate`, and its computed `scep_url` (it repeats the
  one of `sign_via_scep`, which stays visible)
- `paypal_password`, `paypal_signature` and `web_private_password` of
  `routeros_user_manager_advanced`
- `attributes` and `password` of `routeros_user_manager_user`
- `attributes` of `routeros_user_manager_user_group`
- `passphrase` of `routeros_wifi_access_list`
- `eap_password` of `routeros_wifi_security`
- `identity` of `routeros_zerotier` (it has the private key)
- `result` of the data source `routeros_api_command` (the whole answer)
- `files` of the data source `routeros_files` (the whole list, as it has the
  contents)
- `qr_code` of the data source `routeros_wifi_easy_connect` (it has the
  password)
- `data` of the data source `routeros_x509` (the text may also have the private
  key; `pem` has only the certificate and stays visible)

A root `output` that uses one of them stops the plan with "Output refers to
sensitive values" until it has `sensitive = true`:

```terraform
output "peer_private_key" {
  value     = routeros_interface_wireguard_peer.example.private_key
  sensitive = true
}
```

`for_each` does not take a sensitive value. Where the value is no secret,
such as the names of the files, `nonsensitive` makes it usable there and in
an `output`:

```terraform
for_each = toset(nonsensitive(data.routeros_files.example.files[*].name))
```

**A resource that uses one of these values in another attribute shows an update
once**, for example an address pool named after a `result`. The plan says "this
attribute value will be marked as sensitive" and "The value is unchanged".
Nothing is sent to the router, and the plan after the apply is empty. A check
with `terraform plan -detailed-exitcode` reports a change until then.

**`terraform plan -generate-config-out` writes these attributes as
`null # sensitive`.** Fill them in before the apply: left like that, the plan
removes, for example, `name` of a `routeros_snmp_community`, and `attributes`
and `password` of a `routeros_user_manager_user`.

The `id` of the data source `routeros_wifi_easy_connect` changes once.
* **routing_bgp:** `routeros_routing_bgp_connection` and `routeros_routing_bgp_template` no longer set `keepalive_time` to `3m` when it is left out. A new connection takes the interval from its template, and without one there RouterOS uses a third of the hold time. To get 3 minutes, set `keepalive_time = "3m"`. Existing connections and templates keep the `3m` they have, and the plan shows no change; to clear it, apply `keepalive_time = ""` once and then remove the attribute.

### Bug Fixes

* accept a negated src_mac_address in the NAT and mangle rules ([6c00530](https://github.com/forthal/terraform-provider-routeros/commit/6c00530cf2a09e32a814cd5bb3e7b018373719a2))
* accept MAC addresses with dashes or small letters in the firewall, WiFi and CAPsMAN resources ([0823ef9](https://github.com/forthal/terraform-provider-routeros/commit/0823ef92c9d6c8e1d268f19b6d0edb31ff38c436))
* hide the remaining passwords and keys in the plan ([cf4042d](https://github.com/forthal/terraform-provider-routeros/commit/cf4042d82c18e32cd381f718839ff10fcaf8d46a))
* **interface_bridge_filter:** clear a number matcher that is removed from the configuration ([d5bac86](https://github.com/forthal/terraform-provider-routeros/commit/d5bac86e926df7076bbc326491c1e971f003a25f))
* **interface_bridge_filter:** make `arp_gratuitous` reach the router ([f614490](https://github.com/forthal/terraform-provider-routeros/commit/f614490bec4853ffadd20562701d083830896386))
* **interface_bridge_filter:** take a mask in the MAC address matchers, as RouterOS needs one ([bd6feb1](https://github.com/forthal/terraform-provider-routeros/commit/bd6feb17577d9f499773c1ac6d319e794219e820))
* **ip_route, ipv6_route:** show no change for `blackhole = true`, and take `false` as not a blackhole ([db2d282](https://github.com/forthal/terraform-provider-routeros/commit/db2d282b42dce65d58cb24b40465a63a0a8528dc))
* **routing_bgp:** do not give new BGP connections and templates a keepalive time of 3m ([7ee08e9](https://github.com/forthal/terraform-provider-routeros/commit/7ee08e9ecc7a5b7a2df6713d40fa2a2c00ef8991))
* **routing_table:** keep the right `fib` in the state after a create over REST and after a change ([92f8877](https://github.com/forthal/terraform-provider-routeros/commit/92f88779de70e109c4aeb69e1a0192d8eee0c9db))

### Documentation

* **guide:** say what a plan without a refresh shows after an upgrade ([4f7dca2](https://github.com/forthal/terraform-provider-routeros/commit/4f7dca20148606656ce69fd8b4702baa9407b0a9))

## [2.12.0](https://github.com/forthal/terraform-provider-routeros/compare/v2.11.0...v2.12.0) (2026-12-23)

### ⚠ BREAKING CHANGES

* **user_manager_user_group:** on RouterOS 7.26, the next apply clears the methods of a
routeros_user_manager_user_group that were set outside Terraform, for each
of inner_auths and outer_auths that is not in the configuration, unless
allowed_auth_methods or offered_eap_methods is configured. With only
inner_auths configured, a pap that was added on the router goes, too.
RouterOS before 7.26 already does this. To keep the methods, configure
allowed_auth_methods and offered_eap_methods. After an import block the
first plan does not show it, the second one does; after terraform import
the first plan shows it.
* **user_manager_user_group:** on RouterOS 7.26, methods that were set outside Terraform
on a routeros_user_manager_user_group are cleared by the next apply when
its configuration has none of inner_auths, outer_auths,
allowed_auth_methods and offered_eap_methods. Earlier releases already do
this. To keep them, add allowed_auth_methods and offered_eap_methods. The
first plan after an import does not show it, the second one does.
* **user_manager:** a comment that was set outside Terraform on a
`routeros_user_manager_limitation`, `routeros_user_manager_profile`,
`routeros_user_manager_profile_limitation`, `routeros_user_manager_router` or
`routeros_user_manager_user_group` is removed by the next apply. Write it into
`comment` to keep it.
* **user_manager_user:** `otp_secret` of `routeros_user_manager_user` is sensitive. A root
`output` that uses it stops the plan with "Output refers to sensitive values" until
it has `sensitive = true`:

```terraform
output "otp_secret" {
  value     = routeros_user_manager_user.example.otp_secret
  sensitive = true
}
```
* removing `total_bucket_size` of `routeros_queue_simple` from the
configuration keeps the value of the router. Before, it sent `0`. Write the value
you want.
* six settings that were only true or false are text, as they
take a third value: `use_ipsec` of `routeros_interface_l2tp_server`, `pfs` of
`routeros_interface_sstp_server` and `routeros_interface_sstp_client`,
`use_peer_dns` of `routeros_interface_ovpn_client`, `use_radius` of
`routeros_ipv6_dhcp_server` and `advertise_dns` of
`routeros_ipv6_neighbor_discovery`. `pfs = true` keeps working, and the state is
converted on the first run. A comparison with a bool is always false now, without
an error:

```terraform
# before
routeros_interface_sstp_client.x.pfs == true

# after
routeros_interface_sstp_client.x.pfs == "true"
```

Used directly as a condition (`x.pfs ? 1 : 0`), such an attribute works for true
and false, and fails for the third value.

**Removing `use_radius` of `routeros_ipv6_dhcp_server` from the configuration
keeps the value of the router.** Before, it turned RADIUS off. Write
`use_radius = false` to turn it off. The other settings kept their value before,
too, and `advertise_dns` goes back to `true`.
* attributes that were a number are text, as they also take a
word, a range, a netmask or a time. A number in the configuration keeps working,
and the state is converted on the first run. An expression that compares one
with a number needs a change: it is always false now, without an error.

```terraform
routeros_ip_dhcp_server_option.x.code == 60

tonumber(routeros_ip_dhcp_server_option.x.code) == 60
```

The attributes: `code` of `routeros_ip_dhcp_client_option`,
`routeros_ip_dhcp_server_option` and `routeros_ip_dhcp_server_option_matcher`,
`client_mac_limit` of `routeros_ip_dhcp_server`, `netmask` of
`routeros_ip_dhcp_server_network` and `routeros_ovpn_server`, `new_dscp` of
`routeros_ip_firewall_mangle`, `new_priority` and the `stp_*` matchers for the
times, the port, the root cost and the priorities of
`routeros_interface_bridge_filter`, `dst_port` and `src_port` of
`routeros_interface_ethernet_switch_rule`, `keepalive_timeout` of
`routeros_interface_l2tp_client`, `operator` of `routeros_interface_lte`,
`hop_limit` and `mtu` of `routeros_ipv6_neighbor_discovery`, `total_burst_time`
of `routeros_queue_simple`, `codel_ce_threshold`, `fq_codel_ce_threshold`,
`pcq_dst_address_mask` and `pcq_src_address_mask` of `routeros_queue_type`,
`limit_uptime` of `routeros_ip_hotspot_user`, `bridge_horizon` of
`routeros_capsman_datapath`, `tdma_period_size` of `routeros_interface_wireless`
and `baud_rate` of `routeros_system_routerboard_settings`. The same goes for the
other names of these resources: `routeros_dhcp_client_option`,
`routeros_dhcp_server`, `routeros_dhcp_server_network` and
`routeros_firewall_mangle`. In the data sources `routeros_ip_firewall` and
`routeros_firewall`, `new_dscp` of the `mangle` rules is text, too.

**Removing one of the following from the configuration keeps the value of the
router now:** `client_mac_limit`, `new_dscp`, `new_priority`, `hop_limit` and
`mtu` of IPv6 neighbor discovery, `operator` and `bridge_horizon`. Before, it
sent `0`. Write the value you want, such as `client_mac_limit = "unlimited"`.
Both `netmask` attributes go back to their default, as before.

**The first plan can remove a matcher that is `0`**, such as
`stp_port = "0" -> null`. When a `stp_*` matcher of
`routeros_interface_bridge_filter`, or `dst_port` or `src_port` of
`routeros_interface_ethernet_switch_rule`, was removed from the configuration,
an earlier version left it on the router as `0`. Without it the rule matches
more traffic, so look at a rule that drops before you apply. To keep the match,
write `stp_port = 0`.

### Features

* **ip_dhcp_server_lease:** add the agent IDs as text and the reconfigure status ([fbd0da7](https://github.com/forthal/terraform-provider-routeros/commit/fbd0da77eae87497bc479c2d67fa18aea0ac0513))
* **ip_tftp_settings:** add vrf ([75562ad](https://github.com/forthal/terraform-provider-routeros/commit/75562adb22f311b2ec91dcc260e6725dd99f4dbe))
* take a word, a range or a time where only a number was accepted ([c38c75f](https://github.com/forthal/terraform-provider-routeros/commit/c38c75fcc0725f9d16a5265f6f8bcf05da025333))
* take fractions for the frequency of a CAPsMAN channel and a bucket size ([2740451](https://github.com/forthal/terraform-provider-routeros/commit/27404517736170f90a7b062e77a8b08db84b523f))
* take the third value of settings that were only true or false ([dfa7532](https://github.com/forthal/terraform-provider-routeros/commit/dfa75326802cb62d3e99cb304db1dd346625f1c6))
* **user_manager_router:** add protocol ([31e4fed](https://github.com/forthal/terraform-provider-routeros/commit/31e4fed3ccfb8f26f6102edbd90ea0506c2554c0))
* **user_manager_user_group:** add allowed_auth_methods and offered_eap_methods ([df18f84](https://github.com/forthal/terraform-provider-routeros/commit/df18f84be3d6b7bd42ee5958a2bf8766e42dee7a))
* **user_manager:** add comment to the limitation, profile, profile limitation, router and user group ([f2ae31e](https://github.com/forthal/terraform-provider-routeros/commit/f2ae31e37d30a8cc0415c509064cadce5d423c1f))

### Bug Fixes

* a MAC address with dashes or in lower case no longer shows as a change ([ba66ccc](https://github.com/forthal/terraform-provider-routeros/commit/ba66ccc82accb2154306e39d9b9d71ad6693797e))
* **ip_firewall:** read a mangle rule with the DSCP from-priority ([c8888a2](https://github.com/forthal/terraform-provider-routeros/commit/c8888a2324980e645c51dd91cdbf27e79be70da4))
* **ipv6_neighbor_discovery:** notice a reachable_time or retransmit_interval that was set back on the router ([c563dbd](https://github.com/forthal/terraform-provider-routeros/commit/c563dbde236cc232fdfdfb529426697a9e6c79ad))
* notice a value that was set back on the router to one that RouterOS does not show ([b78f745](https://github.com/forthal/terraform-provider-routeros/commit/b78f745ccfda47e98726f86b4bcc094d57599b11))
* stop writing defaults that are not in the configuration with an update ([376cbf8](https://github.com/forthal/terraform-provider-routeros/commit/376cbf8d04c2c133f2d7398a1ca0aa73aa023338))
* stop writing values that are not in the configuration with an update ([2411484](https://github.com/forthal/terraform-provider-routeros/commit/2411484ee8321c391366ad1ba2bfbbf2822599a1))
* **user_manager_user_group:** keep inner_auths and outer_auths working on RouterOS 7.26 ([ab64be4](https://github.com/forthal/terraform-provider-routeros/commit/ab64be4f6fab6e5c9f61dc0301591153db7fc773))
* **user_manager_user:** do not show otp_secret in the plan ([a0add75](https://github.com/forthal/terraform-provider-routeros/commit/a0add75a07a7e2f39f94ba970aca83bfa268ee77))
* **vxlan_vteps, ip_traffic_flow_target:** a long form of an IPv6 address no longer shows as a change ([c174a5c](https://github.com/forthal/terraform-provider-routeros/commit/c174a5cb14f5a14c8fa716c10f62481a8e131304))

### Documentation

* **user_manager_user_group:** say which methods an apply clears on RouterOS 7.26 ([de22053](https://github.com/forthal/terraform-provider-routeros/commit/de22053ed47a463d8e8a3a5fc67951cba0ede4b7))

### Miscellaneous Chores

* **user_manager_user_group:** clear a removed inner_auths or outer_auths on RouterOS 7.26, too ([3b6c592](https://github.com/forthal/terraform-provider-routeros/commit/3b6c592cbccd6229bae0a46558084e8130c154bf))

## [2.11.0](https://github.com/forthal/terraform-provider-routeros/compare/v2.10.0...v2.11.0) (2026-12-23)

### ⚠ BREAKING CHANGES

* **ip_address:** `address` of `routeros_ip_address` without a prefix length is
refused when the router has another one than `/32`. Before, every plan showed a
change that no apply could remove. Now the plan stops with an error until the
prefix length is written, also for a disabled address. Correct the configuration
before you upgrade the provider of an automated run:

```terraform
resource "routeros_ip_address" "example" {
  interface = "bridge"
  address   = "192.0.2.1/24" # before: "192.0.2.1"
}
```
* `hold_time = "10s"` of the `routeros_system_routerboard_button_*`
resources is `10s..1m` now. Before, the router kept the longest time it had. Write
the range, such as `10s..30s`, to keep another one.
* **zerotier:** `port` of `routeros_zerotier` left out keeps the port of the
router. Before, Terraform set another port back to 9993, also when the
configuration never had `port`. Write `port = 9993` for that.
* **ip_address:** `network` of `routeros_ip_address` follows the address when it
is left out. An address that was changed with an earlier version may still have
the network of the old one, such as `192.0.2.2/32` with the network `192.0.2.1`.
That looks like the remote end of a point-to-point link and stays. Write
`network` once to correct it:

```terraform
resource "routeros_ip_address" "example" {
  interface = "bridge"
  address   = "192.0.2.2/32"
  network   = "192.0.2.2"
}
```
* a value of two parts that is written without the second one
sets that one to its default now. Before, the router kept what it had, and every
plan showed a change. With `max_limit = "10M"` and `10M/5M` on the router, the
next apply removes the download limit. Write both values to keep them:

```terraform
resource "routeros_queue_simple" "example" {
  name      = "example"
  target    = ["192.0.2.0/24"]
  max_limit = "10M/5M" # "10M" is "10M/0" now
}
```

| Attribute | Second value when it is left out |
|---|---|
| `max_limit`, `limit_at`, `burst_limit` and `burst_threshold` of `routeros_queue_simple` | `0` |
| `burst_time` of `routeros_queue_simple` | `0s` |
| `priority` of `routeros_queue_simple` | `8` |
| `bucket_size` of `routeros_queue_simple` | `0.1` |
| `queue` of `routeros_queue_simple` | `default-small` |
| `queue_type` of `routeros_ppp_profile` | `default-small` |
| `bandwidth` of `routeros_interface_ethernet` | `unlimited` |
| `http_proxy` of `routeros_ip_hotspot_profile` | port `0` |
| `streaming_server` of `routeros_tool_sniffer` | port `37008` |
| `filter_mac_address`, `filter_src_mac_address` and `filter_dst_mac_address` of `routeros_tool_sniffer`, each address | `/FF:FF:FF:FF:FF:FF` |

An attribute that is left out as a whole keeps the value of the router. Only a
filter of the sniffer is cleared then, as before.

### Bug Fixes

* **dhcp_server:** keep the lease time that is left out of the configuration ([768344f](https://github.com/forthal/terraform-provider-routeros/commit/768344fc7baa6e7d4f1d8a9896d88e15d6ff2cb7))
* do not crash when an update has every attribute configured ([c00d5ac](https://github.com/forthal/terraform-provider-routeros/commit/c00d5acbd9c964bb2321f6dc3c3d9eeacf7813af))
* **ip_address:** change the network together with the address ([fd7fcc8](https://github.com/forthal/terraform-provider-routeros/commit/fd7fcc8ffbd2cea76bb8ee9a51aed6781bf36d61))
* **ip_address:** refuse an address without a prefix length when the router has another one than /32 ([c94254e](https://github.com/forthal/terraform-provider-routeros/commit/c94254e9963af4edf3b3a7f8eec3a102b8eb5932))
* **ip_address:** refuse an empty address in the plan ([4321f88](https://github.com/forthal/terraform-provider-routeros/commit/4321f88b81c2f02649d4a37a6ce654c26d28439d))
* listen_port, the action of a logging rule, simple_queue and the ZeroTier network may be left out ([36daca8](https://github.com/forthal/terraform-provider-routeros/commit/36daca88b1bb242e9cdc41768a844a34ffd88d4f))
* **queue_type:** remove an old cake_overhead_scheme when the kind changes to cake ([ccd5a11](https://github.com/forthal/terraform-provider-routeros/commit/ccd5a1184687bbe907c187f6c034b0845174e905))
* refuse a hold_time of a button over 1m in the plan ([691585f](https://github.com/forthal/terraform-provider-routeros/commit/691585fdbedb511659a572012b77b188cb7f7d06))
* set the longest hold_time of a button to 1m when it is left out ([8270615](https://github.com/forthal/terraform-provider-routeros/commit/8270615b69845b564fd4d18410289ff33f4c215b))
* set the second value of a pair to its default when it is left out ([57a1cda](https://github.com/forthal/terraform-provider-routeros/commit/57a1cda4032a00c16ab7e3912bb3ee704cc500e3))
* show no change for a value RouterOS writes in another form ([f4a1cd4](https://github.com/forthal/terraform-provider-routeros/commit/f4a1cd4a811966fb27eaf8c12d17067d62b7d247))
* **tool_graphing_interface:** replace the rule when the interface changes ([caed4e2](https://github.com/forthal/terraform-provider-routeros/commit/caed4e240f2cc585b6cffaa8a1a7008da3a5c529))
* **tool_graphing_queue:** replace the rule when the queue changes ([351ced5](https://github.com/forthal/terraform-provider-routeros/commit/351ced5972a5700a54a68e6874ff0202d325c234))
* **tool_sniffer:** use the full mask for a filter address that is written without one ([7ded3a4](https://github.com/forthal/terraform-provider-routeros/commit/7ded3a478008143d3bd4bd05acb69d914df2f67d))
* treat an empty value like one that is left out where RouterOS picks it ([dfbccf5](https://github.com/forthal/terraform-provider-routeros/commit/dfbccf58d3b2978e7392948321d2f8fe3f9940be))
* **zerotier:** let RouterOS pick the port that is left out ([993fcb1](https://github.com/forthal/terraform-provider-routeros/commit/993fcb11a7f393227479cff532c596b34d71934f))

## [2.10.0](https://github.com/forthal/terraform-provider-routeros/compare/v2.9.0...v2.10.0) (2026-12-23)

### ⚠ BREAKING CHANGES

* **queue_type:** more about the values of this release.

**The plan also refuses numbers that RouterOS takes and stores as another one.**
Such a configuration applied before, and every plan showed a change: `-1`, `-2`
and numbers that are too large in the rates of `routeros_queue_tree` (above
9223372036854775807), in `ip_protocol` of `routeros_interface_bridge_filter` and
`socksify_service` of `routeros_ip_firewall_nat` (above 2147483647), and `as`
above 4294967295 in the BGP resources. Write the number you want.

**A confederation (`as = "43/34"`) is refused in `routeros_routing_bgp_template`
and in `as` of `routeros_routing_bgp_connection`**, where RouterOS refuses it
too. Write it in `as` of `routeros_routing_bgp_instance`, or in `as` of the
`remote` block of a connection.

**`cake_mpu` and `fq_codel_ecn` of `routeros_queue_type` keep the value of the
router when they are left out.** Before, removing them from the configuration set
them to `0` and `false`. RouterOS turns `fq_codel_ecn` on for a new queue type,
so write it if it matters:

```terraform
resource "routeros_queue_type" "example" {
  name         = "example"
  kind         = "fq-codel"
  fq_codel_ecn = false
}
```
* the first plan after the upgrade can show values that
somebody removed on the router long ago, such as `connection_state` of a
firewall rule. An apply puts them back, so look at the plan before an
automatic apply. To keep what the router has, remove the attribute from the
configuration.

Some attributes have a default of the provider. When the field was unset on
the router, the plan shows that default even if the configuration does not
have the attribute: `distance`, `scope` and `target_scope` of routes,
`keepalive_time` and `nexthop_choice` of BGP connections and templates, and
`stop_signal` of a container. In a BGP connection with a template, the apply
then overrides the value of the template. To keep that value, write it into
the configuration, or use `ignore_changes` for `keepalive_time`.

A removed `false` of a yes/no attribute or `0` of a number still shows
nothing.
* three changes to values may need a change of your
configuration.

**A number without a unit is seconds** in `codel_interval`, `codel_target`,
`fq_codel_interval`, `fq_codel_target` and `cake_rtt` of `routeros_queue_type`,
as RouterOS reads it. `"100"` showed no change next to 100 milliseconds on the
router; now it shows one, and applying it sets 100 seconds.

```terraform
# before
codel_interval = "100"

# after
codel_interval = "100ms"
```

**Seven attributes are text**, as they also take a word or a hexadecimal number:
`vlan_id` of `routeros_wifi_access_list`, `routeros_wifi_datapath` and
`routeros_wifi_security_multi_passphrase`, `arp_packet_type` and `vlan_encap` of
`routeros_interface_bridge_filter`, `bridge_port_priority` of
`routeros_ppp_profile`, and `l2tpv3_cookie_length` of
`routeros_interface_l2tp_client`. `vlan_id = 10` keeps working. A comparison
with a number is always false now, without an error:

```terraform
# before
routeros_wifi_datapath.x.vlan_id == 10
contains([10, 20], routeros_wifi_datapath.x.vlan_id)

# after
tonumber(routeros_wifi_datapath.x.vlan_id) == 10
contains(["10", "20"], routeros_wifi_datapath.x.vlan_id)
```

**The plan refuses values that RouterOS refuses**, which failed at apply before:
text or a number out of range where RouterOS takes a number (ports, costs,
`"10Mbps"` as a rate of `routeros_queue_tree`), and unknown keywords, such as
`rarp-reply` (it is `drarp-reply`), `ipv6` as an IP protocol (`ipv6-encap`) and
`IPFIX` (`ipfix`).

### Features

* **wifi:** accept none for vlan_id ([98fcdea](https://github.com/forthal/terraform-provider-routeros/commit/98fcdeaed5bc326bed12a66a9280d4951dad5977))

### Bug Fixes

* accept every value RouterOS takes, and refuse text where it takes a number ([8647ef6](https://github.com/forthal/terraform-provider-routeros/commit/8647ef6ed0ad6a585c4f634dcacfa548c9829888))
* **container:** import environment variables and mounts by name ([eb7d4aa](https://github.com/forthal/terraform-provider-routeros/commit/eb7d4aa219a0748f72c395afb9c9b70766a49da9))
* **container:** start a container again when RouterOS refuses its update ([714b330](https://github.com/forthal/terraform-provider-routeros/commit/714b33096c85a3ad46f73a02ae9fe5f1fb2f65b3))
* **file:** do not replace an imported file when the configuration has no contents ([93dba5f](https://github.com/forthal/terraform-provider-routeros/commit/93dba5f12715c39bc44c6b498e1a12c8b062fc03))
* **firewall:** do not crash on an address list timeout that is no time ([4d0f7cf](https://github.com/forthal/terraform-provider-routeros/commit/4d0f7cf65af96621fdf1b33922154520c4ed436e))
* hide a password in an invalid hosturl and in more import errors ([d0e6b60](https://github.com/forthal/terraform-provider-routeros/commit/d0e6b606ae46503ab1e596c7bc4c63a1c11bb4ca))
* hide more secrets in the debug log and in errors, and restart a container after a slow stop ([fe340c1](https://github.com/forthal/terraform-provider-routeros/commit/fe340c1596c92b8e15e6a79e3aa9b6638915772c))
* hide passwords and keys in the debug log ([65aaeb3](https://github.com/forthal/terraform-provider-routeros/commit/65aaeb333d2deeae36e4847d630704966ee37191))
* hide secrets in error messages and warnings ([8d08e33](https://github.com/forthal/terraform-provider-routeros/commit/8d08e337c8e70cf0650818c9da94b678158cf753))
* import the settings of TFTP, neighbor discovery and the wireless CAP with "." ([6c34d12](https://github.com/forthal/terraform-provider-routeros/commit/6c34d12d25e16b2ddc01eba70f87579dd0f862e8))
* **interface_bridge_filter:** show no change for mac_protocol 1, which is length ([59f3839](https://github.com/forthal/terraform-provider-routeros/commit/59f3839b54192412360a452e4443d591a9f4ff05))
* **interface_l2tp_client:** accept a value for l2tpv3_cookie_length ([5904643](https://github.com/forthal/terraform-provider-routeros/commit/59046435a15f8fe4114c33276f1f7aaf345bf3ec))
* **interface_pppoe_client:** show no change for a host_uniq written as 0x0a1b ([3f41296](https://github.com/forthal/terraform-provider-routeros/commit/3f41296e7793e7a608b1e700d8acd195601b008d))
* **interface_wireguard_peer:** keep client_listen_port on the router when another attribute changes ([b43bdc8](https://github.com/forthal/terraform-provider-routeros/commit/b43bdc8d445c3a7774661a8cf22ccceffb950d9d))
* **interface:** warn when an item to destroy is no longer on the router ([83ea926](https://github.com/forthal/terraform-provider-routeros/commit/83ea92699fe1d6d876fd5014542b4bd4b61969d8))
* plan again with a hosturl that is not known yet ([1870ec6](https://github.com/forthal/terraform-provider-routeros/commit/1870ec6e10e134ca5216389caba04e14b14fac07))
* **queue_type:** apply cake_rtt at once when the kind changes back to cake ([75a817a](https://github.com/forthal/terraform-provider-routeros/commit/75a817addba5a53a104615270025046740265e79))
* **queue_type:** compare a bare number of the CoDel and CAKE times as seconds ([348dcf8](https://github.com/forthal/terraform-provider-routeros/commit/348dcf866ca01930f78d28379d0c06ad65e9ffc6))
* **queue_type:** follow the scheme or the kind when it changes the other values ([66346f1](https://github.com/forthal/terraform-provider-routeros/commit/66346f1403c77b889926dd1d4281fd3d4090f4cd))
* **queue_type:** leave cake_atm, cake_rtt_scheme and cake_mpu out without an error ([c2d86dc](https://github.com/forthal/terraform-provider-routeros/commit/c2d86dcef08e92408e36ec1e269e1871756b408e))
* **queue_type:** let other resources use a value that a scheme or a kind sets ([5c45e0b](https://github.com/forthal/terraform-provider-routeros/commit/5c45e0b40d20bad1eb6f979961a10d033c20ebd4))
* **queue_type:** show no change when fq_codel_ecn is left out ([706c09f](https://github.com/forthal/terraform-provider-routeros/commit/706c09f6c5272a7f43d9f1804567400044cbd5a1))
* **queue_type:** show the change from 5ms to 00:00:05 ([fdd0b9c](https://github.com/forthal/terraform-provider-routeros/commit/fdd0b9cea358084839f4d78d2d92ef6b1342f289))
* read a unit after hh:mm:ss in a time as RouterOS does ([d2b9950](https://github.com/forthal/terraform-provider-routeros/commit/d2b995081eef03f79b650cef19835b4707de7a71))
* read hexadecimal numbers of a bridge filter rule and a PPP profile ([675e0e1](https://github.com/forthal/terraform-provider-routeros/commit/675e0e10826bc26e842829c60290cf9b5df3a95d))
* refuse at plan 1k as a VLAN or a port priority, and 1E as a rate ([bd00e73](https://github.com/forthal/terraform-provider-routeros/commit/bd00e73f996d37603871d37ba7b2aed21d95ca65))
* refuse at plan a number that RouterOS stores as another one ([e36d11b](https://github.com/forthal/terraform-provider-routeros/commit/e36d11b6842ce4ecbee38bd590bfde43c4ff1a14))
* refuse at plan only numbers that RouterOS refuses too ([8fc7b20](https://github.com/forthal/terraform-provider-routeros/commit/8fc7b2022afd530848abf816a3e91658c7972d7a))
* **routing_bgp_template:** read a disabled template without a warning ([c2b99d4](https://github.com/forthal/terraform-provider-routeros/commit/c2b99d474370791eeb3a5a2a19ba27c8194506aa))
* **routing_bgp:** show no change for an AS number written as 1.10 ([ac07fb9](https://github.com/forthal/terraform-provider-routeros/commit/ac07fb94e729d6a22e08deae7c762100b1e2c05b))
* show in the plan a value somebody removed on the router outside Terraform ([33dfa21](https://github.com/forthal/terraform-provider-routeros/commit/33dfa2114715c6d747161e9bb6ed40de03bb8d1d))
* show no change for a rate of a queue written as 1.5M or 0x10 ([76cd6bc](https://github.com/forthal/terraform-provider-routeros/commit/76cd6bc9933ff21065fef8999cc4dccade9ae099))
* show no change for a time written as 1:30 or a number as 010 ([f7fc182](https://github.com/forthal/terraform-provider-routeros/commit/f7fc182b05450f732d9a783a97ba3277137e9188))
* show no change for the same time written in another way ([c827813](https://github.com/forthal/terraform-provider-routeros/commit/c82781322320d6b8bedf815876481549844cf2fa))
* show no change for the same time written in microseconds ([f88f428](https://github.com/forthal/terraform-provider-routeros/commit/f88f42868ae829d12d2e85a4680a02db751d39a9))
* show removed 7.26 settings of netwatch and WireGuard peers in the plan ([db11984](https://github.com/forthal/terraform-provider-routeros/commit/db11984c0f5dc68c7ba07f876d555d40e6f1a5d5))

### Documentation

* say what a plan shows after a value was removed on the router ([ad9549d](https://github.com/forthal/terraform-provider-routeros/commit/ad9549de69cb35e5ddf0c645a94e64eaeaca2d71))

## [2.9.0](https://github.com/forthal/terraform-provider-routeros/compare/v2.8.0...v2.9.0) (2026-12-22)

### Features

* **interface_bridge:** add routeros_interface_bridge_host ([76887bf](https://github.com/forthal/terraform-provider-routeros/commit/76887bfbc46b07e8f309c0104af1d617a739cd43))
* **interface_bridge:** add the MST instances of a bridge and of its ports ([9b9d5ea](https://github.com/forthal/terraform-provider-routeros/commit/9b9d5eae30db0a2372e6964a0336846f884650c9))
* **interface_ipipv6:** add routeros_interface_ipipv6 ([fd01f56](https://github.com/forthal/terraform-provider-routeros/commit/fd01f56e5f21d573f8e7f4c5fda9a5bb8600e8e8))
* **interface_l2tp_ether:** add routeros_interface_l2tp_ether ([88e8946](https://github.com/forthal/terraform-provider-routeros/commit/88e8946f191ee32b6e57dbfe8cd817c8057bc5d1))

### Bug Fixes

* **interface_l2tp_ether:** say when RouterOS shows local_address ([309e105](https://github.com/forthal/terraform-provider-routeros/commit/309e10559bcc9b1c27fdb95dc95ac0199c4569df))
* **interface:** compare and check the values of the new interface resources ([464deb0](https://github.com/forthal/terraform-provider-routeros/commit/464deb043988b353b67784baf5916fd5adbfc091))
* **interface:** no permanent change for a keepalive of 10s ([9f3e34f](https://github.com/forthal/terraform-provider-routeros/commit/9f3e34f36abf920cbfa0cb0918920c7d35b2e226))
* **interface:** read the new resources again after a change ([8adbeed](https://github.com/forthal/terraform-provider-routeros/commit/8adbeed5d855be185812d87ec7e0a0bfcaa0e9a2))
* **interface:** replace an L2TPv3 interface also from a DNS name to an address ([0be034b](https://github.com/forthal/terraform-provider-routeros/commit/0be034b6063e4c307f7cb8a927c399db42e82f9d))
* **interface:** show values unset on the router, import only static entries ([9b73b08](https://github.com/forthal/terraform-provider-routeros/commit/9b73b087546a3a7003adacb47e27ae2fa683709c))
* **ip_arp:** do not take a dynamic item for the one Terraform added ([00498f8](https://github.com/forthal/terraform-provider-routeros/commit/00498f85083f411f5b08faa3bb69c020334750d5))

## [2.8.0](https://github.com/forthal/terraform-provider-routeros/compare/v2.7.0...v2.8.0) (2026-12-22)

### ⚠ BREAKING CHANGES

* **provider:** with a `routeros_version` (or `ROS_VERSION`) lower than the
release of the router, the plan refuses new values for attributes that need
a newer release, such as `arp_accept` with `routeros_version = "7.24"`. New
are also all values of a resource that is replaced (tainted, with `-replace`,
or by a new `name` where that replaces it), and a value that was changed on
the router. Values a resource already has are not refused. Set
`routeros_version` to the release of the router, or remove it to use the
version the router reports.
* **guides:** firewall matchers are lists.
Write each value as an element, and an empty string as `[]`. A `!` is on
every value, except in `hotspot`, where each `!` stays where it is.

```terraform
# before
connection_state = "!established,related"
dst_port         = "80,443"
time             = "8h-16h,mon,tue"
headers          = "hop,dst:contains"
hotspot          = "!auth,from-client"

# after
connection_state = ["!established", "!related"]
dst_port         = ["80", "443"]
time             = ["8h-16h", "mon", "tue"]
headers          = ["hop", "dst:contains"]
hotspot          = ["!auth", "from-client"]
```

A variable for one of them becomes a `set(string)`, or a `list(string)` for
`headers`. The data sources still return text.

See [Upgrading to 2.8](https://registry.terraform.io/providers/forthal/routeros/latest/docs/guides/upgrade_2_8) for
every resource and attribute, how to convert a text, and the values that are
refused now.
* some attributes are required. A configuration that leaves
one out, of an imported item for example, needs the value the item has;
the upgrade guide says where to find it.

```terraform
# before
resource "routeros_interface_vlan" "guests" {
  name      = "guests"
  interface = "bridge"
}

# after
resource "routeros_interface_vlan" "guests" {
  name      = "guests"
  interface = "bridge"
  vlan_id   = 20
}
```

- `routeros_interface_eoip`, `_gre`, `_gre6`, `_ipip`: `remote_address`
- `routeros_interface_ethernet_switch_vlan`, `routeros_interface_vlan`: `vlan_id`
- `routeros_interface_l2tp_client`: `connect_to`, `user`
- `routeros_interface_lte_apn`: `apn`
- `routeros_interface_ovpn_server`: `user`
- `routeros_interface_pppoe_server`: `service`, `user`
- `routeros_interface_vxlan`: `vni`
- `routeros_interface_vxlan_vteps`: `remote_ip`
- `routeros_ip_dhcp_server_option_matcher`: `matching_type`, `server`, `value`
- `routeros_ip_nat_pmp_interfaces`, `routeros_ip_upnp_interfaces`: `type`
- `routeros_ip_traffic_flow_target`: `dst_address`
- `routeros_routing_bgp_vpn`: `instance`, `label_allocation_policy`, `vrf`
- `routeros_routing_ospf_area_range`: `prefix`
- `routeros_wifi_security_multi_passphrase`: `passphrase`

See [Upgrading to 2.8](https://registry.terraform.io/providers/forthal/routeros/latest/docs/guides/upgrade_2_8).
* yes/no attributes are bools. Write `true` or `false`
instead of `"yes"` or `"no"`, and remove an attribute set to `""`.
`"true"` and `"false"` keep working. A comparison with a text, such as
`update_time == "true"`, is false now: use the attribute itself.

```terraform
# before
resource "routeros_ip_cloud" "cloud" {
  update_time = "no"
}

# after
resource "routeros_ip_cloud" "cloud" {
  update_time = false
}
```

The attributes: all of `routeros_ip_traffic_flow_ipfix`, `update_time` of
`routeros_ip_cloud`, `loose_tcp_tracking` of
`routeros_ip_firewall_connection_tracking`, `pcp_propagation` and
`sa_learning` of
`routeros_interface_ethernet_switch_crs_ingress_vlan_translation`, and
`pcp_propagation` of
`routeros_interface_ethernet_switch_crs_egress_vlan_translation`.

See [Upgrading to 2.8](https://registry.terraform.io/providers/forthal/routeros/latest/docs/guides/upgrade_2_8).

### Features

* attributes RouterOS cannot do without are required ([cac8f86](https://github.com/forthal/terraform-provider-routeros/commit/cac8f86ecddeb00229d23b942254dc8e1790fa8c))
* check every attribute that RouterOS 7.24 or 7.25 lacks ([14cc2ae](https://github.com/forthal/terraform-provider-routeros/commit/14cc2aeb180e785c63017e85a938a293b8a68f6a))
* **firewall:** check ports and take every keyword of RouterOS ([668ce58](https://github.com/forthal/terraform-provider-routeros/commit/668ce5848dbefa5d3dc70b8f21120950ee6e4eb3))
* **firewall:** lists of matchers, with "!" on every value ([1168845](https://github.com/forthal/terraform-provider-routeros/commit/11688455d44e9042e8db188ddd07effb5a39dced))
* **firewall:** time and headers that RouterOS refuses fail at plan ([c95db6b](https://github.com/forthal/terraform-provider-routeros/commit/c95db6b7d19849a060b20ce2385cf8f97bc3b3e9))
* **firewall:** warn about headers without a mode, and complete upgrade notes ([f9d9f90](https://github.com/forthal/terraform-provider-routeros/commit/f9d9f909984099c1f241251f50cb105120cb0eb7))
* **ip_arp:** add routeros_ip_arp ([d919495](https://github.com/forthal/terraform-provider-routeros/commit/d919495186a844cd33548a31b5ffec7c5967e80e)), closes [#994](https://github.com/forthal/terraform-provider-routeros/issues/994)
* **ip_firewall:** add routeros_ip_firewall_service_port ([7d0ab7b](https://github.com/forthal/terraform-provider-routeros/commit/7d0ab7b4bf283dad13a92f02401f1d5b07c98e8c))
* one rule for attributes that need a newer RouterOS ([dcd2bef](https://github.com/forthal/terraform-provider-routeros/commit/dcd2bef8c8d6b8c2866d15b1fdc5314d1decb37b))
* **routing_ospf:** add routeros_routing_ospf_interface ([035700b](https://github.com/forthal/terraform-provider-routeros/commit/035700b6a7e4d0082fdc9f7a3bf038de8bfdbf64))
* **system_certificate:** add routeros_system_certificate_settings ([fa62a90](https://github.com/forthal/terraform-provider-routeros/commit/fa62a90b84f2c071649c417a10db231fdd7f6762))
* **system_keymat_provider:** add routeros_system_keymat_provider ([b335fd3](https://github.com/forthal/terraform-provider-routeros/commit/b335fd3d219edc10061fc1c1e8632a01387d5ff4))
* **tool_netwatch:** add the settings of RouterOS 7.26 ([96b1622](https://github.com/forthal/terraform-provider-routeros/commit/96b1622ee4ae4c7e9b596d7ffe89cf13d0e8df55))
* **tool_romon:** add routeros_tool_romon and routeros_tool_romon_port ([52bb093](https://github.com/forthal/terraform-provider-routeros/commit/52bb09382317934b3b7826126b3b63ad13951969))
* yes/no attributes are bools ([1c30004](https://github.com/forthal/terraform-provider-routeros/commit/1c300043b8acafd1ee822a6e47eb66a8d06b640d))

### Bug Fixes

* a mistyped remote_address of a tunnel is no DNS name ([1de8d5d](https://github.com/forthal/terraform-provider-routeros/commit/1de8d5d2c60818b50b633750fdbb2742e5d8c157))
* **bridge:** mlag_init_delay takes the time in any spelling ([82d900a](https://github.com/forthal/terraform-provider-routeros/commit/82d900a4c532c4a73dce8c20af8ab6fa5b63a86c))
* **eoip:** refuse arp_accept at plan before RouterOS 7.25 ([3f8541e](https://github.com/forthal/terraform-provider-routeros/commit/3f8541ea550aee7d14997f97ad217e5aa94ca4fd))
* **firewall:** no advice for headers that is refused ([f3772d8](https://github.com/forthal/terraform-provider-routeros/commit/f3772d8d0e90414025a4d676e6043af5f2f27d0c))
* **ip_firewall_service_port:** plan refused and removed ports again ([b35a2eb](https://github.com/forthal/terraform-provider-routeros/commit/b35a2eb72fe08bddade0f103987717a3c7543505))
* **provider:** an old routeros_version does not block what the router has ([d471ba5](https://github.com/forthal/terraform-provider-routeros/commit/d471ba507f41894222a83f8854491ebf4a55f675))
* **provider:** read a routeros_version such as 7.26rc2 ([431d4cf](https://github.com/forthal/terraform-provider-routeros/commit/431d4cfcff0c51e392bfc44fdb3dee43b53b31b0))
* **provider:** refuse only values that change on an older routeros_version ([5035fc9](https://github.com/forthal/terraform-provider-routeros/commit/5035fc9fb979440e3c55085014d97804ea67a441))
* remote_address of a GRE6 tunnel takes an interface, and vlan_id of a switch 4095 ([e2b31c6](https://github.com/forthal/terraform-provider-routeros/commit/e2b31c6a2716e5aa4ee6b3bbb2274fed2b7098b0))
* remote_address of a tunnel takes what RouterOS keeps ([9d90f63](https://github.com/forthal/terraform-provider-routeros/commit/9d90f6355ee6161b94fe3ffe598a5973f886ad9c))
* **routing_ospf:** keep a hidden auth_key, and read again after a change ([7a4a1dc](https://github.com/forthal/terraform-provider-routeros/commit/7a4a1dc5bcaacbc6c7ef460ada7d1107c50e10f4))
* **routing_ospf:** keep a secret RouterOS hides ([688a4c5](https://github.com/forthal/terraform-provider-routeros/commit/688a4c5de34485ac3742fec2ab49cc90ebf5125e))
* **routing_ospf:** show a use_bfd unset on the router ([2a7ba1c](https://github.com/forthal/terraform-provider-routeros/commit/2a7ba1cdc83112ec9c076b9d41bffb69cf99fdba))
* **routing_ospf:** show values unset on the router in the plan ([abd5014](https://github.com/forthal/terraform-provider-routeros/commit/abd50142a3e832d69042b9cd36e89c0dd7834d34))
* **system_certificate:** read current_defaults after a change of the trust store ([2931b58](https://github.com/forthal/terraform-provider-routeros/commit/2931b58ec5ed1737a7e2cb147b91f7fd14868ee1))
* **system_keymat_provider:** refuse a key size of 0 ([b312aec](https://github.com/forthal/terraform-provider-routeros/commit/b312aec362e35d3a40561591ce8fe3eed74053f5))
* **system:** refuse values RouterOS does not take ([26dd068](https://github.com/forthal/terraform-provider-routeros/commit/26dd06828d2d5a185075b3a8d275d12189aa40d1))
* **tool_romon_port:** take disabled from the configuration for the entry all ([b1ef111](https://github.com/forthal/terraform-provider-routeros/commit/b1ef1112e855a5294217e49f4d694d8a23a03978))
* **tool_romon:** plan a refused change of a hidden secret again ([5627e86](https://github.com/forthal/terraform-provider-routeros/commit/5627e8641aa2fa76cf4727b0571190be193cebea))
* **tool_romon:** refuse an empty secret and take over the entry for all ([f37184d](https://github.com/forthal/terraform-provider-routeros/commit/f37184d81dee08bf98b915e7df06f81a52c61de6))

### Documentation

* **guides:** a guide for upgrading to 2.8 ([d95c963](https://github.com/forthal/terraform-provider-routeros/commit/d95c96359f1f6ecc4dfb9d9829a15c2a8925e86d))

## [2.7.0](https://github.com/forthal/terraform-provider-routeros/compare/v2.6.0...v2.7.0) (2026-12-22)

### ⚠ BREAKING CHANGES

* three sets are lists now, two lists are sets, and some lists
cannot be empty. What to check when upgrading from 2.6.0:

1. mounts of routeros_container, and dns_server and wins_server of
routeros_ppp_profile, are lists, because their order means something. Release
2.6.0 wrote them in an order of its own, so the first plan can show an update
to the order of your configuration. For mounts, that update restarts the
container once. Write the values in the order the router has to avoid it.

A for_each over one of them needs toset():

  # before
  for_each = routeros_ppp_profile.vpn.dns_server

  # after
  for_each = toset(routeros_ppp_profile.vpn.dns_server)

2. request of routeros_ipv6_dhcp_client and policy of
routeros_system_scheduler are sets, so an element has no index. Use
contains(), or one() when there is a single value. tolist(...)[0] works too,
but sorts the values by name and can give another one than before:

  # before
  value = routeros_ipv6_dhcp_client.wan.request[0]

  # after
  value  = one(routeros_ipv6_dhcp_client.wan.request)
  prefix = contains(routeros_ipv6_dhcp_client.wan.request, "prefix")

3. An empty string of 2.6.0 becomes [], except for the attributes below. They
refuse [], because RouterOS does not store an empty value. Leave the
attribute out to keep what the router has, or give it a value:

- routeros_interface_sstp_client, routeros_interface_sstp_server: ciphers
- routeros_ip_dhcp_server: dynamic_lease_identifiers
- routeros_ip_ssh_server: ciphers
- routeros_ip_traffic_flow: interfaces
- routeros_system_certificate: trust_store (["all"] for all components)

These are required and need at least one value: interface of routeros_container
and routeros_interface_pppoe_client, dhcp_server of routeros_ip_dhcp_relay,
request of routeros_ipv6_dhcp_client. policy of routeros_system_scheduler can
be left out, but not empty.
* the upgrade can change the router for the attributes below.
The earlier messages of this branch say it does not.

These sets are lists now, because their order means something:

- routeros_container: mounts (a mount hides the earlier ones at or below its
  destination)
- routeros_ppp_profile: dns_server, wins_server (primary and secondary)

2.6.0 wrote them in an order of its own, so the first plan can show an update
that puts them in the order of the configuration. For mounts that update
restarts the container, once. To avoid it, write the values in the order the
router has.

These lists are sets now, because RouterOS sorts them:

- routeros_ipv6_dhcp_client: request
- routeros_system_scheduler: policy

An element has no index any more: request[0] fails, use
tolist(...request)[0] or contains(...request, "prefix").

  # before
  value = routeros_ipv6_dhcp_client.wan.request[0]

  # after
  value = tolist(routeros_ipv6_dhcp_client.wan.request)[0]

gateway of routeros_ip_dhcp_server_network has no default any more. 2.6.0
wrote 0.0.0.0, which the DHCP server sent to its clients as their router. A
new network without gateway sends them no router. An existing one keeps
0.0.0.0 until gateway is set: write [] to send none.
* write the attributes below as lists, "a,b" as ["a", "b"] and
"" as []. The state is upgraded without a change on the router.

  # before
  resource "routeros_ip_dhcp_server_network" "lan" {
    address = "192.0.2.0/24"
    gateway = "192.0.2.1"
  }
  resource "routeros_routing_bgp_connection" "peer" {
    address_families = "ip,ipv6"
    output {
      redistribute = "connected,static"
    }
  }

  # after
  resource "routeros_ip_dhcp_server_network" "lan" {
    address = "192.0.2.0/24"
    gateway = ["192.0.2.1"]
  }
  resource "routeros_routing_bgp_connection" "peer" {
    address_families = ["ip", "ipv6"]
    output {
      redistribute = ["connected", "static"]
    }
  }

Attributes that were strings:

- routeros_capsman_rates: vht_basic_mcs, vht_supported_mcs
- routeros_capsman_security: eap_methods
- routeros_container: cpu_list, default_dns, dns, entrypoint, envlist,
  hosts, interface, labels, shell, tmpfs
- routeros_interface_bonding: arp_ip_targets
- routeros_interface_ethernet: advertise
- routeros_interface_ethernet_switch_crs_vlan: ports
- routeros_interface_ethernet_switch_port_isolation: forwarding_override
- routeros_interface_list: exclude, include
- routeros_interface_lte: apn_profiles
- routeros_interface_pppoe_client: interface
- routeros_interface_sstp_client: ciphers
- routeros_interface_sstp_server: ciphers
- routeros_interface_wireless: scan_list, supported_rates_ag,
  supported_rates_b
- routeros_interface_wireless_connect_list: iw_authentication_types,
  iw_connection_capabilities, iw_realms, iw_roaming_ois
- routeros_interface_wireless_security_profiles: eap_methods, group_ciphers,
  unicast_ciphers
- routeros_ip_dhcp_client: dhcp_options
- routeros_ip_dhcp_relay: dhcp_server
- routeros_ip_dhcp_server: dynamic_lease_identifiers
- routeros_ip_dhcp_server_lease: address_lists, dhcp_option, routes
- routeros_ip_dhcp_server_network: gateway
- routeros_ip_hotspot_user_profile: address_list
- routeros_ip_ipsec_identity: certificate, eap_methods
- routeros_ip_ipsec_mode_config: static_dns
- routeros_ip_ssh_server: ciphers, known_hosts_trusted_subnets
- routeros_ip_traffic_flow: interfaces
- routeros_ipv6_neighbor_discovery: dns
- routeros_ipv6_pool: address_lists
- routeros_ppp_profile: address_list
- routeros_pppoe_server: pppoe_over_vlan_range
- routeros_routing_bgp_connection: address_families, input.add_path,
  output.add_path, output.redistribute
- routeros_routing_bgp_template: address_families, input.add_path,
  output.add_path, output.redistribute
- routeros_routing_bgp_vpn: export.redistribute
- routeros_routing_id: select_dynamic_id
- routeros_snmp: trap_generators, trap_interfaces
- routeros_snmp_community: denied_oids
- routeros_system_certificate: subject_alt_name, trust_store
- routeros_system_ntp_server: broadcast_addresses
- routeros_system_user: address
- routeros_tool_netwatch: http_codes
- routeros_tool_sniffer: filter_cpu, filter_size
- routeros_zerotier: backup_priorities

Three defaults are gone: dhcp_options of routeros_ip_dhcp_client
("hostname,clientid"), gateway of routeros_ip_dhcp_server_network ("0.0.0.0")
and address_families of routeros_routing_bgp_connection and _template ("ip").
Left out, they keep what the router has, and a new connection takes the
families of its template.
* **wireguard,ip_service:** write these attributes as lists. The state is upgraded
without a change on the router.

  # before
  resource "routeros_interface_wireguard_peer" "phone" {
    client_address         = "10.0.0.2/32,2001:db8::2/128"
    client_allowed_address = "0.0.0.0/0,::/0"
    client_dns             = "10.0.0.1"
  }
  resource "routeros_ip_service" "ssh" {
    address = "192.0.2.0/24,2001:db8::/32"
  }

  # after
  resource "routeros_interface_wireguard_peer" "phone" {
    client_address         = ["10.0.0.2/32", "2001:db8::2/128"]
    client_allowed_address = ["0.0.0.0/0", "::/0"]
    client_dns             = ["10.0.0.1"]
  }
  resource "routeros_ip_service" "ssh" {
    address = ["192.0.2.0/24", "2001:db8::/32"]
  }

An empty string becomes []. address of routeros_ip_service left out no
longer clears the addresses on the router: write address = [] for that.

Co-authored-by: Jonas Van Malder <jonas.vanmalder@openanalytics.eu>

### Features

* every other list attribute outside the firewall is a list ([5c24492](https://github.com/forthal/terraform-provider-routeros/commit/5c244924397f986442db80cf88aa4d5521d274a8))
* five sets stay sets, and an inherited list is not written back ([9651a96](https://github.com/forthal/terraform-provider-routeros/commit/9651a963ee5b4eb59bb1e631dce36ef48a44863e))
* **interface_dot1x_client:** add check_certificate (RouterOS 7.26+) ([667ffc7](https://github.com/forthal/terraform-provider-routeros/commit/667ffc764410e7f8ac0562c4d452c61ddb413955))
* **wireguard,ip_service:** lists of addresses instead of comma-separated strings ([97bb5d4](https://github.com/forthal/terraform-provider-routeros/commit/97bb5d4203d38f363feaf2431b9ccc753c1bd1e2))

### Bug Fixes

* **interface_dot1x_client:** say how to get past the check_certificate error ([b8d1838](https://github.com/forthal/terraform-provider-routeros/commit/b8d18380ba476410442a332ae1dd95175d3140ec))

### Tests

* a left-out list survives an update, and complete upgrade notes ([a53b8e8](https://github.com/forthal/terraform-provider-routeros/commit/a53b8e8f9daed2e754cc6f0428b1aeb5797ddb35))

## [2.6.0](https://github.com/forthal/terraform-provider-routeros/compare/v2.5.0...v2.6.0) (2026-12-22)

### ⚠ BREAKING CHANGES

* **datasource:** an import ID with two or more = is read as field=value,
split at the first =. For an object with the name `a=b=c`, write
`name=a=b=c`; `a=b=c` alone looks for the field `a`.
* **rest:** over REST, the values of data source filters and of
import IDs are sent as they are written. Replace percent codes written to
get around the missing escaping with the characters themselves, for
example `{ comment = "R%26D" }` with `{ comment = "R&D" }`; a `%26` left in
place now looks for those three characters.
* **rest:** over REST, a comma in the filter of a data source is part
of the value, as it always was over the binary API. A filter such as
`{ name = "ether1,ether2" }` found both interfaces and now finds the one
with that name: use a data source for each value, or filter the result in
the configuration. A filter for a list, such as
`{ connection_state = "established,related" }`, now finds the rules with
exactly that list.

### Bug Fixes

* **import:** take a value with = in an import by field ([fcb51c4](https://github.com/forthal/terraform-provider-routeros/commit/fcb51c467f5982a1c2d6ce8498f62da6d732b911))
* **rest:** a lookup by comment rejects an object without one ([6c65d20](https://github.com/forthal/terraform-provider-routeros/commit/6c65d208e0161e609249db90d7d31574d883bc1a))
* **rest:** a lookup in a settings menu is not another object ([9ee8e26](https://github.com/forthal/terraform-provider-routeros/commit/9ee8e26f2f912dc871b58f5563cc61e2fccc9aca))
* **rest:** escape the values of a lookup in the URL ([fcaed28](https://github.com/forthal/terraform-provider-routeros/commit/fcaed288b59af32f6d6b195fc65c77a3488f9db9))
* **rest:** say that the value of a filter is taken literally ([a36db40](https://github.com/forthal/terraform-provider-routeros/commit/a36db4042eae9b3b045176f2cd67fe5dc9b15ed4))

### Documentation

* **datasource:** say what the keys and values of a filter are ([425b6bd](https://github.com/forthal/terraform-provider-routeros/commit/425b6bdecfbce3fae0585ce65e223d9b0ec1327a))

## [2.5.0](https://github.com/forthal/terraform-provider-routeros/compare/v2.4.0...v2.5.0) (2026-12-22)

### ⚠ BREAKING CHANGES

* **interface_wireless:** routeros_interface_wireless secondary_frequency is a
list. Change `secondary_frequency = "5775"` to
`secondary_frequency = ["5775"]`; an empty list, or leaving it out,
disables 80+80 MHz. The state is upgraded on its own.
* **ip_hotspot_user_profile:** routeros_ip_hotspot_user_profile advertise_interval is a
list, not a set. The old provider wrote the set in hash order, which the
router keeps, so a configuration in another order, such as
["10s", "20s"], shows one change after the upgrade, which writes the
order configured. for_each over the attribute no longer works; use a
toset() of it.
* **system_led:** routeros_system_led interface is a list. Change
`interface = "ether1"` to `interface = ["ether1"]`, and
`interface = "a,b"` to `interface = ["a", "b"]`. The state is upgraded on
its own.

### Features

* **interface_wireless:** secondary_frequency is a list of channels ([5e2f21c](https://github.com/forthal/terraform-provider-routeros/commit/5e2f21c94ff2e05cf169fcb9c06d4a8e253f6a13))
* **ip_hotspot_user_profile:** advertise_interval keeps its order ([33423c9](https://github.com/forthal/terraform-provider-routeros/commit/33423c98ffaec981070fa47957e8c0e809c0c266))
* **ip_hotspot_user_profile:** advertise_interval keeps its order ([48d61b1](https://github.com/forthal/terraform-provider-routeros/commit/48d61b18a944e6c5902a8212e504018e750c4a9b))
* **system_led:** interface is a list ([3fcb9d2](https://github.com/forthal/terraform-provider-routeros/commit/3fcb9d20b9648444e21e0b360a358aab17cfb11f))

### Bug Fixes

* **container:** a new file or root directory replaces the container ([74158df](https://github.com/forthal/terraform-provider-routeros/commit/74158df557f16e50dfe0a4835b378c26ccdf4b8e))
* **container:** root_dir and mounts compared as RouterOS reads them ([2aa44da](https://github.com/forthal/terraform-provider-routeros/commit/2aa44da81b119b8f4e9306ec7043f178cdfb4440))
* deprecation warnings no longer promise a major release ([89635d9](https://github.com/forthal/terraform-provider-routeros/commit/89635d9e8d36c7d75e29e66427b3a1a833616f8e))
* **file:** compare file names as RouterOS stores them ([7fb05c6](https://github.com/forthal/terraform-provider-routeros/commit/7fb05c6b278f6b24ba27e276cb0e1403467317e8))
* **file:** find a renamed file by its exact name ([2b4b633](https://github.com/forthal/terraform-provider-routeros/commit/2b4b633e2ed10697ad425e23bfc0be6a4d19d944))
* **file:** keep the file after a rename ([99c9918](https://github.com/forthal/terraform-provider-routeros/commit/99c99187d30b25268d5b120588ca0914768890d8))
* **file:** keep the state when a rename fails ([a36c9e6](https://github.com/forthal/terraform-provider-routeros/commit/a36c9e65f3f0cadac44429d15c2fc73ff29a84a5))
* **interface_wireless:** an empty secondary_frequency unsets it ([34ab41a](https://github.com/forthal/terraform-provider-routeros/commit/34ab41ac18ae1b7441b2cbe73ad97dbaaff88987))

## [2.4.0](https://github.com/forthal/terraform-provider-routeros/compare/v2.3.0...v2.4.0) (2026-12-21)

### Features

* **switch:** vlan_id of a switch host takes auto ([c00755a](https://github.com/forthal/terraform-provider-routeros/commit/c00755a774b4670bc2a9dc2d585fa13bed85cfb3))

### Bug Fixes

* **switch:** check the VLAN ID of a switch port and host the same way ([2806a13](https://github.com/forthal/terraform-provider-routeros/commit/2806a136a7d9440baed29f26cb0e4934cfc28736))

## [2.3.0](https://github.com/forthal/terraform-provider-routeros/compare/v2.2.0...v2.3.0) (2026-12-21)

### Features

* add comment to resources that lacked it ([677238a](https://github.com/forthal/terraform-provider-routeros/commit/677238ab69d8e995e6ee2346c7d800a2065a04d1))
* **interface_pppoe_client:** accept disabled for keepalive_timeout ([317225d](https://github.com/forthal/terraform-provider-routeros/commit/317225d091a20051b84a6ccac43098d61c822a85)), closes [#1039](https://github.com/forthal/terraform-provider-routeros/issues/1039)
* **interface_vlan:** add forced_mac_address and l3_hw_offloading ([bc23cae](https://github.com/forthal/terraform-provider-routeros/commit/bc23caeb677d0e03f8c516742ccb66fcca49edcf)), closes [#1021](https://github.com/forthal/terraform-provider-routeros/issues/1021)
* **interface_vxlan:** add bridge and bridge_pvid, make ttl settable ([38bdb36](https://github.com/forthal/terraform-provider-routeros/commit/38bdb36c3d45f596ccdd7e5afd95d77891cb98ac)), closes [#990](https://github.com/forthal/terraform-provider-routeros/issues/990)
* **interface_wireguard_peer:** add client_mtu (RouterOS 7.25+) ([bfdcec5](https://github.com/forthal/terraform-provider-routeros/commit/bfdcec595583fd7b3895c93183f598b1e772062c))
* **interface_wireguard:** add vrf ([8f4104a](https://github.com/forthal/terraform-provider-routeros/commit/8f4104aa7e61e8bf00532daac49727a404dfb840))
* **ip_dhcp_server_lease:** add routes, queues, age and reconfigure fields ([fe35095](https://github.com/forthal/terraform-provider-routeros/commit/fe350954099677edcf7726f3476d5e84ef482f4d)), closes [#981](https://github.com/forthal/terraform-provider-routeros/issues/981)
* **ip_dhcp_server:** add ipv6_only_preferred (RouterOS 7.25+) ([9ee9ac8](https://github.com/forthal/terraform-provider-routeros/commit/9ee9ac8efe866c083cd54d4ed567067b40a30074))
* **ipv6_dhcp_client:** add custom_duid ([1954f75](https://github.com/forthal/terraform-provider-routeros/commit/1954f75438578ff63750efa3df2ec87d8574bb56))
* **ipv6_dhcp_server:** add add_dns_entries (RouterOS 7.25+) ([d2594e2](https://github.com/forthal/terraform-provider-routeros/commit/d2594e201385d9df4e47b6527d632e96f1978697))
* **routing_bgp:** add always_compare_med, input.attr_error_handling and output.network_blackhole ([49d190b](https://github.com/forthal/terraform-provider-routeros/commit/49d190b423839c7f0a934117c9d99131b03e71ae))
* **routing_igmp_proxy_interface:** add querier state and query settings ([2d1967d](https://github.com/forthal/terraform-provider-routeros/commit/2d1967d3a40323053b46f1a3465ad5d870f21628)), closes [#907](https://github.com/forthal/terraform-provider-routeros/issues/907)
* **routing_ospf_instance:** add use_dn ([0eb452b](https://github.com/forthal/terraform-provider-routeros/commit/0eb452bf6c4e508bdafa5a25596b1e956850168d))
* **tool_netwatch:** add certificate, check_certificate and ignore_initial_up/down ([2e4624e](https://github.com/forthal/terraform-provider-routeros/commit/2e4624ed2098728195001193ec644676069dc78b))
* **user_manager_user:** accept unlimited for shared_users ([11e6b53](https://github.com/forthal/terraform-provider-routeros/commit/11e6b5342e2c9cfd728daf5adcbd02dab7333957))

### Bug Fixes

* **interface_wireguard_peer:** leave the client_mtu range to RouterOS ([832c2e8](https://github.com/forthal/terraform-provider-routeros/commit/832c2e87eea7f4526521640155adb5b8398760af))
* **ip_dhcp_server_lease:** allow clearing the agent IDs and keep fields set outside Terraform ([02e8f37](https://github.com/forthal/terraform-provider-routeros/commit/02e8f372e11f93bc07eda315557673b70ef733e5))
* **ipv6_dhcp_client:** allow clearing custom_duid with an empty value ([1337299](https://github.com/forthal/terraform-provider-routeros/commit/133729960d41f349eba7f68b0997f911a59f2ed9))
* **routing_bgp:** name the replacements of the deprecated BGP attributes ([df0603f](https://github.com/forthal/terraform-provider-routeros/commit/df0603fa17f0380fc938e32c5230c6601fab98ab))
* **routing_igmp_proxy_interface:** limit robustness to 1..7 as RouterOS does ([495403f](https://github.com/forthal/terraform-provider-routeros/commit/495403f9ac574a138b39fa8fc816df61aaa7af3b))
* **routing_ospf_instance:** give use_dn the three states of RouterOS ([5172abf](https://github.com/forthal/terraform-provider-routeros/commit/5172abf3e55c84f343c4f76c96a0f671c20ce208))
* **tool_netwatch:** keep a certificate set outside Terraform ([60721da](https://github.com/forthal/terraform-provider-routeros/commit/60721da2d36d309d018a55dd6dc58141e613fbbb))
* warn instead of failing on numbers RouterOS stores as another value ([bc46909](https://github.com/forthal/terraform-provider-routeros/commit/bc46909c93eef79ce5bd496ba334ce9ad608334b))

## [2.2.0](https://github.com/forthal/terraform-provider-routeros/compare/v2.1.0...v2.2.0) (2026-12-21)

### Features

* **api_command:** add the routeros_api_command data source ([aee3b34](https://github.com/forthal/terraform-provider-routeros/commit/aee3b342b95ba8d3f505da18f6a56e9220b92f09))
* **provider:** add proxy_from_environment for REST ([b148f1f](https://github.com/forthal/terraform-provider-routeros/commit/b148f1f5afa0e034635b670820702036ec302a39))

### Bug Fixes

* **bgp:** converge add_path_out without an output block ([e790e93](https://github.com/forthal/terraform-provider-routeros/commit/e790e9367e879f12bcac88d4816059f471a1d17e))
* **firewall:** unset dscp = 0 and fragment = false removed from a rule ([a8a2835](https://github.com/forthal/terraform-provider-routeros/commit/a8a2835b702a3f925266b0730feede82173b7116))
* **firewall:** unset every matcher removed from a rule ([3df9d61](https://github.com/forthal/terraform-provider-routeros/commit/3df9d61d5b87411789ea8b412e941c59b2e4d3d5))
* **firewall:** unset ports and IPv6 addresses removed from a rule ([8c6563b](https://github.com/forthal/terraform-provider-routeros/commit/8c6563b9f1cb9efa1c6c13aac50d931d1bdee53b)), closes [#995](https://github.com/forthal/terraform-provider-routeros/issues/995)
* **firewall:** unset protocol, interfaces and NAT targets removed from a rule ([3a07b87](https://github.com/forthal/terraform-provider-routeros/commit/3a07b87d2db4c87024ab04af136d55e5f7440791)), closes [#995](https://github.com/forthal/terraform-provider-routeros/issues/995)
* **helpers:** accept a lowercase kilo suffix in bit values ([d310c5b](https://github.com/forthal/terraform-provider-routeros/commit/d310c5b6bd80fc51cd137cf82eafd8ed2117f779)), closes [terraform-routeros/terraform-provider-routeros#1014](https://github.com/terraform-routeros/terraform-provider-routeros/issues/1014)
* **helpers:** do not panic in diff suppressors on unparseable values ([571bfff](https://github.com/forthal/terraform-provider-routeros/commit/571bfffae7d7a29d227d38b34f2d4975bd3db7e3)), closes [terraform-routeros/terraform-provider-routeros#1013](https://github.com/terraform-routeros/terraform-provider-routeros/issues/1013)
* **interface_bridge_port:** empty last_topology_change on read ([42a8c92](https://github.com/forthal/terraform-provider-routeros/commit/42a8c9294c576a9932db1ed71305d347e9dd04ef))
* **interface_bridge_port:** stop reading last_topology_change ([f027164](https://github.com/forthal/terraform-provider-routeros/commit/f027164f611b3dfbedcf9df0b336d420b35058a1)), closes [#1006](https://github.com/forthal/terraform-provider-routeros/issues/1006)
* **interface_bridge_vlan:** sort current_tagged and current_untagged ([977f63c](https://github.com/forthal/terraform-provider-routeros/commit/977f63c287dce5016ece6488ed8b9472c4bacd83)), closes [#1006](https://github.com/forthal/terraform-provider-routeros/issues/1006)
* **interface_ethernet:** accept a MAC address in power_cycle_ping_address ([b078bac](https://github.com/forthal/terraform-provider-routeros/commit/b078bac4a99e55d887cd22d2949da9baa1a14089))
* **interface_ethernet:** accept only the AA:BB:CC:DD:EE:FF form of a MAC address ([976646b](https://github.com/forthal/terraform-provider-routeros/commit/976646b110465f7b29c2391aa1c95908449ecdef))
* **interface_ethernet:** compare power_cycle_ping_address without case ([de1adf5](https://github.com/forthal/terraform-provider-routeros/commit/de1adf55fadfe39414a6cc8e7c74b48db7874f77))
* **interface_ethernet:** skip the switch chip counters ([ed9c7e2](https://github.com/forthal/terraform-provider-routeros/commit/ed9c7e25d316eff720c406eedde0b43a48ad712d)), closes [#906](https://github.com/forthal/terraform-provider-routeros/issues/906)
* **interface_ethernet:** skip tx-queue counters in the answer to an update ([262d7cf](https://github.com/forthal/terraform-provider-routeros/commit/262d7cf27bc848bbcacc7cbbfab50988b582e82c))
* **interface_ethernet:** skip tx-queue counters through a copy of the schema ([eefdf9e](https://github.com/forthal/terraform-provider-routeros/commit/eefdf9efafc74314ecf5c91757357a9614c56768))
* **ip_ipsec_mode_config:** take DNS names in split_dns ([adabb54](https://github.com/forthal/terraform-provider-routeros/commit/adabb54304e007ebf9b7218d831010aaa7a54831))
* **ip_service:** accept one service in numbers and replace on change ([1b6d634](https://github.com/forthal/terraform-provider-routeros/commit/1b6d634554462b82a10353b338a9d3c27e33a895))
* **ip_service:** compare address as a set of prefixes ([c8f52ff](https://github.com/forthal/terraform-provider-routeros/commit/c8f52ff93a30184ff47949e2d7a453dd32ca438b))
* **ip_service:** keep host bits when comparing address ([872f0e9](https://github.com/forthal/terraform-provider-routeros/commit/872f0e944b334f126730ffd7edec2df7f9f43138))
* **ip_service:** map renamed fields and escape values on import ([93f9ade](https://github.com/forthal/terraform-provider-routeros/commit/93f9ade6004e11451efd3f7db7f3f3530f7cb176))
* **ip_service:** read and import the static service row only ([7ed3a87](https://github.com/forthal/terraform-provider-routeros/commit/7ed3a8736dfe94551399e7aa8ef25d4cdd99b20f))
* **ip_service:** read the static row after create and update ([4678beb](https://github.com/forthal/terraform-provider-routeros/commit/4678beb15595555845e57538fdbd41df7b47be61))
* **ipv6_firewall_filter:** add address_list, keep place_before out of updates ([410db50](https://github.com/forthal/terraform-provider-routeros/commit/410db5067bad8d87bad87ce14a960a374fca5414)), closes [#1002](https://github.com/forthal/terraform-provider-routeros/issues/1002) [#1003](https://github.com/forthal/terraform-provider-routeros/issues/1003)
* **ipv6_firewall_filter:** skip place_before on update without changing the shared schema ([b1b819b](https://github.com/forthal/terraform-provider-routeros/commit/b1b819bb63dcee527dabecb3c1556bdbe718afab))
* **move_items:** do not panic on a sequence with fewer than two elements ([d427516](https://github.com/forthal/terraform-provider-routeros/commit/d4275167a31370971fddc8010849ac989e417a6e))
* **move_items:** send the move to the menu path over the API ([f3aeb5e](https://github.com/forthal/terraform-provider-routeros/commit/f3aeb5e60ff78da373f8d520301ce09ea38611f1))
* **ppp_profile:** accept required in use_ipv6 and use_mpls ([206cb82](https://github.com/forthal/terraform-provider-routeros/commit/206cb8295cebb5331b21ac30eea4a604bd21dc28))
* **ppp_profile:** accept use_encryption = "required" ([c5f35da](https://github.com/forthal/terraform-provider-routeros/commit/c5f35daf94e4b2d8fc8657f1f1ad89fb62ca553e)), closes [#997](https://github.com/forthal/terraform-provider-routeros/issues/997)
* **provider:** read the proxy variables when the provider is configured ([c2a681d](https://github.com/forthal/terraform-provider-routeros/commit/c2a681dbdab4a1a6665e78f14c0e6731bc6fe502))
* **provider:** use the proxy environment variables over REST ([ce4522b](https://github.com/forthal/terraform-provider-routeros/commit/ce4522b00ac546a805bb202ad11ab8540d835604))
* **routing_bgp:** accept the vpnv6 and evpn address families ([cb6f93a](https://github.com/forthal/terraform-provider-routeros/commit/cb6f93a62b0de82d2d21009c8c08c7b8ad3c64a9)), closes [#991](https://github.com/forthal/terraform-provider-routeros/issues/991)
* **serialize:** do not panic on an empty or removed nested block ([a10fa8c](https://github.com/forthal/terraform-provider-routeros/commit/a10fa8cebd07c912f642dcacaa8b25985bf96d17)), closes [terraform-routeros/terraform-provider-routeros#1037](https://github.com/terraform-routeros/terraform-provider-routeros/issues/1037)
* skip place_before on update through a copy of the schema ([019e22a](https://github.com/forthal/terraform-provider-routeros/commit/019e22ae1088d1eb4834724ae1f526e49f0182e3))
* **snmp_community:** accept SHA256, SHA384 and SHA512 ([73b5eba](https://github.com/forthal/terraform-provider-routeros/commit/73b5ebaebc14d74493af841c6f952694702023dd))
* **state migration:** drop empty parts when splitting a string into a list ([941906c](https://github.com/forthal/terraform-provider-routeros/commit/941906cd6e7b6dae05d226b3dce7b438120d6423))
* **state migration:** keep the value when converting a scalar to a list ([5f23061](https://github.com/forthal/terraform-provider-routeros/commit/5f230610f3ed804da172749727f7e9eee274721a))
* **state migration:** migrate an unset number or bool to an empty list ([0bd9022](https://github.com/forthal/terraform-provider-routeros/commit/0bd90229ffef88bab0b6729f90d4b39c7f3939db))
* **system_user_sshkeys:** reject an info that differs from the key's comment ([24f2df5](https://github.com/forthal/terraform-provider-routeros/commit/24f2df5de0507a704ad304109ee48d54a2bf4dc0))
* **system_user_sshkeys:** replace the key when user or comment changes ([a7bcbee](https://github.com/forthal/terraform-provider-routeros/commit/a7bcbee3400c2b619c6fcd4ce215fc03444a7443))
* **system_user:** drop a user or SSH key whose ID RouterOS gave to another ([c1fd832](https://github.com/forthal/terraform-provider-routeros/commit/c1fd832284ed264d3b09d14ec6f67903fc17e567))
* **system_user:** fail the refresh of a user found under another name ([52622ac](https://github.com/forthal/terraform-provider-routeros/commit/52622ac8537c6170c1992ab91b9ab4be60c536f7))
* **system_user:** keep the state when an update of a user fails ([0713bc4](https://github.com/forthal/terraform-provider-routeros/commit/0713bc4204f16aa62e8de8a3869415e46529d966))
* **tool_netwatch:** accept the dns and https-get probe types ([1b52433](https://github.com/forthal/terraform-provider-routeros/commit/1b52433a339e87875c359814e0db635afb4eb34f))

## [2.1.0](https://github.com/forthal/terraform-provider-routeros/compare/v2.0.0...v2.1.0) (2026-12-20)

### Features

* **interface_bridge:** add dhcp_snooping_option82_policy (RouterOS 7.26) ([70c3606](https://github.com/forthal/terraform-provider-routeros/commit/70c3606631f59ec91d270fc7290f81f530e6fb11))

## [2.0.0](https://github.com/forthal/terraform-provider-routeros/compare/v1.99.1...v2.0.0) (2026-12-20)

### ⚠ BREAKING CHANGES

* the provider source is forthal/routeros. Change source
in required_providers and move existing state with
terraform state replace-provider terraform-routeros/routeros forthal/routeros.
* routeros_interface_ethernet no longer has full_duplex,
and hw_offloaded can no longer be set on routeros_interface_vlan.
* configurations that use the old names or the removed
attributes must be changed; see the list above.
* routeros_container_mounts is imported by .id instead of
name, and a mount in state under its name is recreated.
* routeros_interface_pppoe_server no longer has
authentication, default_profile, keepalive_timeout, max_mru, max_mtu,
max_sessions, mrru, one_session_per_host, pppoe_over_vlan_range and
service_name; configure the server with routeros_pppoe_server.
* RouterOS older than the current long-term release is no
longer supported.

### Features

* add fields RouterOS reports on hardware and in 7.25 ([cb4f564](https://github.com/forthal/terraform-provider-routeros/commit/cb4f564b021d4d0faeedcdf35c0cdab483235dc3))
* add routeros_pppoe_server for the PPPoE server settings ([916026e](https://github.com/forthal/terraform-provider-routeros/commit/916026ec31c52201dd0a19200b0fb62147e7f254))
* Add routeros_routing_id resource with schema and example usage ([d8d90b5](https://github.com/forthal/terraform-provider-routeros/commit/d8d90b53c3cbfb5c339d0d1431f3fb1befb81d5d))
* add settings of RouterOS 7.22 to routing rule, LED, logging, IPv6 pool and CAP ([132fac0](https://github.com/forthal/terraform-provider-routeros/commit/132fac0f77aaa62dfd90ec0416eb9bf7fb374c31))
* add the fields RouterOS 7.26 reports ([57058dd](https://github.com/forthal/terraform-provider-routeros/commit/57058dd2c9c72660e685424359ed3c4cb9a17636))
* **bridge_mlag:** deprecate routeros_bridge_mlag, gone since RouterOS 7.22 ([162bf2c](https://github.com/forthal/terraform-provider-routeros/commit/162bf2c296844e99920d387b326637918396afa6))
* **container_envs:** add comment and disabled ([ed2f605](https://github.com/forthal/terraform-provider-routeros/commit/ed2f605260f51726c44e8f589827170cced66de1))
* Implement resource_interface_l2tp_server ([decbbd5](https://github.com/forthal/terraform-provider-routeros/commit/decbbd5f450320b6357d9dd4c59cff4893370184)), closes [#952](https://github.com/forthal/terraform-provider-routeros/issues/952)
* **interface_bridge:** add DHCP snooping agent IDs, ARP inspection and IP source guard ([14bfd25](https://github.com/forthal/terraform-provider-routeros/commit/14bfd255de10e0c3cb1ec00df0795a216a64cf0e))
* **ipv6_address:** add from_pool_policy ([8c63d1b](https://github.com/forthal/terraform-provider-routeros/commit/8c63d1bb2eb7cebade069f13c03dc65adaf2b532))
* **ipv6_dhcp_server:** add dns_none of RouterOS 7.26 ([dcc76c7](https://github.com/forthal/terraform-provider-routeros/commit/dcc76c7104b8286c7249bb4eaaca02f2a8b10540))
* **routing_bgp:** add input.add_path, output.add_path and instance multipath ([ed7c8b4](https://github.com/forthal/terraform-provider-routeros/commit/ed7c8b4bae9776a2a9388b4725e486c5cf6fb300))
* **system_logging_action:** add add_topics_string, check_certificate, email_cc, script and comment ([70e671d](https://github.com/forthal/terraform-provider-routeros/commit/70e671d5be14944c139397edec08d049e77dd8dd))
* **testenv:** enable device-mode features with DEVICE_MODE ([e090c21](https://github.com/forthal/terraform-provider-routeros/commit/e090c2132d654d5b72dfd681ce6c812293f258ce))
* **testenv:** install extra packages, container by default ([74cf52e](https://github.com/forthal/terraform-provider-routeros/commit/74cf52ecc751c2f9f2df3361f3dda4934ee18b46))
* **testenv:** local RouterOS CHR test environment (ADR-0001) ([#1](https://github.com/forthal/terraform-provider-routeros/issues/1)) ([82f3a53](https://github.com/forthal/terraform-provider-routeros/commit/82f3a53e42bcc6048c5e80e0d2de3711e7381c85))
* **testenv:** take packages from the all_packages zip ([0cf4648](https://github.com/forthal/terraform-provider-routeros/commit/0cf4648eca17fb98a191b43cf3dfb4cf05725a64))
* **tools:** check against the arm64 schema too and fail on stale known entries ([f19cc76](https://github.com/forthal/terraform-provider-routeros/commit/f19cc764b70380c39877f7f942dbf73ec5209d13))
* **tools:** check the provider against the RouterOS schema of every channel ([76d8461](https://github.com/forthal/terraform-provider-routeros/commit/76d84610a7876ee4c30d29c735a00bf4bd23528e))
* **tools:** check the provider against the schemas of real devices too ([ad8bd58](https://github.com/forthal/terraform-provider-routeros/commit/ad8bd5857e42e75c4bccb18da7f38463b4bb5e8b))
* **tools:** read the device schemas from RouterOS 7.25.3 ([44f0db2](https://github.com/forthal/terraform-provider-routeros/commit/44f0db24eb91e413fd10e085de5ce223a6315878))

### Bug Fixes

* accept 5.5Mbps in wireless b rates, make netwatch name optional ([866561d](https://github.com/forthal/terraform-provider-routeros/commit/866561d96e4ee2b09d98e165db1b9f276c9f3e2d))
* accept disabled as a time value in the diff check ([9d53ad6](https://github.com/forthal/terraform-provider-routeros/commit/9d53ad6515dc147d03c294f981500d04c307f017))
* Add attributes to ipv6_address and ip_ssh_server [7.21] ([5698c77](https://github.com/forthal/terraform-provider-routeros/commit/5698c77e97555ebe3f29cbcec304f178738d2e35)), closes [#935](https://github.com/forthal/terraform-provider-routeros/issues/935)
* add fields RouterOS 7.25 reports and map two renames ([719ae73](https://github.com/forthal/terraform-provider-routeros/commit/719ae738981a06301fc6457973643a53466ae858))
* add fields RouterOS 7.25 reports for bridge, VLAN and DHCP server ([a585453](https://github.com/forthal/terraform-provider-routeros/commit/a58545378709de2b9e473f5855b6dc5070ac13b3))
* add four more fields RouterOS 7.24 and 7.25 report ([9e6f184](https://github.com/forthal/terraform-provider-routeros/commit/9e6f184a0dd9fa31d47cb6029ae7eb174ab6f8fd))
* add password_authentication to the SSH server; map BGP add-path on refresh ([62ac14a](https://github.com/forthal/terraform-provider-routeros/commit/62ac14ac8f42fe7203a102a4faf6b14c9da9e81b))
* add zerotier backup_priorities and keep an unset ip cloud ddns_enabled ([b1c8a19](https://github.com/forthal/terraform-provider-routeros/commit/b1c8a19919c9198f1cdac3ed567bcbf00da7c001))
* always-allow-password-login rename [7.21] ([bc06c3f](https://github.com/forthal/terraform-provider-routeros/commit/bc06c3f227fc13795c2c480458222044ef7f9bfd))
* **container_mounts:** take over mounts kept in state under their name ([ef3a3cd](https://github.com/forthal/terraform-provider-routeros/commit/ef3a3cdc74be65d4f8dd4cd74b9a6b215ab54fde))
* **container:** add the settings of RouterOS 7.21 and read the state flags ([a878cde](https://github.com/forthal/terraform-provider-routeros/commit/a878cde2937d70f829ac4c12d60788bf05c13770))
* convert parameters RouterOS 7.17-7.25 removed or changed ([8bbc9e3](https://github.com/forthal/terraform-provider-routeros/commit/8bbc9e32911d7a603bf32beeb1f9cbe7959d87df))
* drop interface ethernet full_duplex, make interface vlan hw_offloaded read-only ([52d1ca0](https://github.com/forthal/terraform-provider-routeros/commit/52d1ca07b70dddd8fdb6c0987e16186ff03a53a9))
* drop or rename provider attributes RouterOS does not take ([3f21808](https://github.com/forthal/terraform-provider-routeros/commit/3f2180840e0683e958dd3682cd25965cc34e19fd))
* **file:** treat a file RouterOS already removed as deleted ([246a8d9](https://github.com/forthal/terraform-provider-routeros/commit/246a8d9f7508c98ea92e7ff58b9b090204f4e1d7))
* Fix continual +/32 diffs, where ROS reads back without ([aed2eb4](https://github.com/forthal/terraform-provider-routeros/commit/aed2eb4a917284118728ffe74cd690eea260da5c)), closes [#916](https://github.com/forthal/terraform-provider-routeros/issues/916)
* **importer:** require forthal/routeros 2.x ([94cabea](https://github.com/forthal/terraform-provider-routeros/commit/94cabea38dd6a870cdcd1136fad48c2a0a404f6e))
* **interface_dot1x_server:** read reauth_timeout back from reauth-period ([e1f7ffa](https://github.com/forthal/terraform-provider-routeros/commit/e1f7ffadfa80dfe610ba966905b5092ce83f8fe9))
* **interface_ethernet_switch_port:** Add the hw offloading attribute ([2892320](https://github.com/forthal/terraform-provider-routeros/commit/2892320bf1748319b1b810cfc928f488b353d836)), closes [#895](https://github.com/forthal/terraform-provider-routeros/issues/895)
* **ip_ipsec_key:** use /ip/ipsec/key/rsa on RouterOS 7.20+ ([b965658](https://github.com/forthal/terraform-provider-routeros/commit/b96565864408dea774b7b2a20bfd71cad1537156))
* manage container mounts as mount lists on RouterOS 7.20+ ([b1b8d25](https://github.com/forthal/terraform-provider-routeros/commit/b1b8d25235ab6993b834d8fbd8c4907379be9c02))
* **ovpn_server:** manage a server instance on RouterOS 7.17+ ([93a9599](https://github.com/forthal/terraform-provider-routeros/commit/93a95995059686ee36bda691bddff614fc07a1b4))
* **queue_tree:** Fix the resource "routeros_queue_tree" crashes when refreshing state ([15869a0](https://github.com/forthal/terraform-provider-routeros/commit/15869a040a5d4327beebedd4045b05bb1164bc36)), closes [#925](https://github.com/forthal/terraform-provider-routeros/issues/925)
* reach the API connection only through the request lock ([d3c83d6](https://github.com/forthal/terraform-provider-routeros/commit/d3c83d65dfc57cbfb911a369fdfb24604c3418e9))
* reconnect the API after a request leaves the connection mid-reply ([eef0fce](https://github.com/forthal/terraform-provider-routeros/commit/eef0fce80180662b7e1475a79aaa4e1482c860a5))
* rename the OVPN server instead of adding a second one ([8e19ee7](https://github.com/forthal/terraform-provider-routeros/commit/8e19ee761658298ceca235b5127b86762802e6f5))
* **routing_bgp_connections:** Unable to unset bgp connection keepalive time ([d2d3a82](https://github.com/forthal/terraform-provider-routeros/commit/d2d3a8260c9e4070bde01fa76c73cec67a9c8cce)), closes [#904](https://github.com/forthal/terraform-provider-routeros/issues/904)
* **routing_bgp:** clear output.add_path when it is removed from the output block ([7c8a691](https://github.com/forthal/terraform-provider-routeros/commit/7c8a69179a75765c0c6bef63cd00a00171f9ac63))
* send API requests one at a time in sync mode ([1a3a800](https://github.com/forthal/terraform-provider-routeros/commit/1a3a80085bdf63680c922cbdc9baff7d7ec895f7))
* **serialize:** send only the configured keys of map attributes ([1bf1bba](https://github.com/forthal/terraform-provider-routeros/commit/1bf1bba921b3ffb6d87cdbce90258b32feab68e9))
* suppress diffs from values RouterOS 7.25 reports on its own ([4490a41](https://github.com/forthal/terraform-provider-routeros/commit/4490a415dd405e5409ef1afb05aa35b86be95233))
* **system_routerboard:** Field 'disable_pci' not found in the schema (7.20.6) ([45a8f99](https://github.com/forthal/terraform-provider-routeros/commit/45a8f992756356d45206682d442a4d5fc8d18d06)), closes [#902](https://github.com/forthal/terraform-provider-routeros/issues/902)
* **testenv:** accept "Session closed" as the sign of a pending device-mode update ([40027f1](https://github.com/forthal/terraform-provider-routeros/commit/40027f1910b676f711ddd9d87103ab0aa61433fc))
* **testenv:** boot arm64 without the NIC boot ROM and retry package fetches ([fe42256](https://github.com/forthal/terraform-provider-routeros/commit/fe422563712c1f44b288410351927d11c123510b))
* **testenv:** power-cycle right after the device-mode update starts ([c26004d](https://github.com/forthal/terraform-provider-routeros/commit/c26004d4cb205a337f64a63053ba89984374df21))
* **testenv:** retry a device-mode update that did not take ([7820697](https://github.com/forthal/terraform-provider-routeros/commit/7820697834cfdef07cf3b9a2f156e829861ef4ce))
* **testenv:** serve router ports through a connection-serialising proxy ([d8b3b34](https://github.com/forthal/terraform-provider-routeros/commit/d8b3b342561b4c4cb348549fe93a2545aefa3711))
* time out an API request, not an idle API connection ([bea01f8](https://github.com/forthal/terraform-provider-routeros/commit/bea01f8def0e339dcf6af05fae2f17949e7a5aa4))
* time out API requests like REST requests ([f407234](https://github.com/forthal/terraform-provider-routeros/commit/f40723481008a075eb2bec4f23e9414ef19ceafb))
* **tool_sniffer:** routeros_tool_sniffer filter_ip_address field must support CIDR ([9d57561](https://github.com/forthal/terraform-provider-routeros/commit/9d57561c0cbfddeb7196661636478592f4329bcc)), closes [#938](https://github.com/forthal/terraform-provider-routeros/issues/938)
* **traffic_flow:** Add the missing `enable` attribute ([e97e918](https://github.com/forthal/terraform-provider-routeros/commit/e97e9187fbdab147a8602313f6b39f8146af7993)), closes [#890](https://github.com/forthal/terraform-provider-routeros/issues/890)
* **wifi_security:** mark passphrase as sensitive ([4e156b9](https://github.com/forthal/terraform-provider-routeros/commit/4e156b9848c935bbd37edaa9e270b543871e5c8e))

### Code Refactoring

* support only the current long-term RouterOS and newer ([21dfa2a](https://github.com/forthal/terraform-provider-routeros/commit/21dfa2acc39f30928b1ddb1375da74ff3cda0f2b))

### Build System

* publish the provider as forthal/routeros ([880568a](https://github.com/forthal/terraform-provider-routeros/commit/880568a1e1857f80e69591d382d642822f60ac9d))

## [2.0.0-devel.1](https://github.com/forthal/terraform-provider-routeros/compare/v1.99.1...v2.0.0-devel.1) (2026-12-20)

### ⚠ BREAKING CHANGES

* the provider source is forthal/routeros. Change source
in required_providers and move existing state with
terraform state replace-provider terraform-routeros/routeros forthal/routeros.
* routeros_interface_ethernet no longer has full_duplex,
and hw_offloaded can no longer be set on routeros_interface_vlan.
* configurations that use the old names or the removed
attributes must be changed; see the list above.
* routeros_container_mounts is imported by .id instead of
name, and a mount in state under its name is recreated.
* routeros_interface_pppoe_server no longer has
authentication, default_profile, keepalive_timeout, max_mru, max_mtu,
max_sessions, mrru, one_session_per_host, pppoe_over_vlan_range and
service_name; configure the server with routeros_pppoe_server.
* RouterOS older than the current long-term release is no
longer supported.

### Features

* add routeros_pppoe_server for the PPPoE server settings ([916026e](https://github.com/forthal/terraform-provider-routeros/commit/916026ec31c52201dd0a19200b0fb62147e7f254))
* Add routeros_routing_id resource with schema and example usage ([d8d90b5](https://github.com/forthal/terraform-provider-routeros/commit/d8d90b53c3cbfb5c339d0d1431f3fb1befb81d5d))
* add the fields RouterOS 7.26 reports ([57058dd](https://github.com/forthal/terraform-provider-routeros/commit/57058dd2c9c72660e685424359ed3c4cb9a17636))
* Implement resource_interface_l2tp_server ([decbbd5](https://github.com/forthal/terraform-provider-routeros/commit/decbbd5f450320b6357d9dd4c59cff4893370184)), closes [#952](https://github.com/forthal/terraform-provider-routeros/issues/952)
* **ipv6_dhcp_server:** add dns_none of RouterOS 7.26 ([dcc76c7](https://github.com/forthal/terraform-provider-routeros/commit/dcc76c7104b8286c7249bb4eaaca02f2a8b10540))
* **testenv:** install extra packages, container by default ([74cf52e](https://github.com/forthal/terraform-provider-routeros/commit/74cf52ecc751c2f9f2df3361f3dda4934ee18b46))
* **testenv:** local RouterOS CHR test environment (ADR-0001) ([#1](https://github.com/forthal/terraform-provider-routeros/issues/1)) ([82f3a53](https://github.com/forthal/terraform-provider-routeros/commit/82f3a53e42bcc6048c5e80e0d2de3711e7381c85))
* **testenv:** take packages from the all_packages zip ([0cf4648](https://github.com/forthal/terraform-provider-routeros/commit/0cf4648eca17fb98a191b43cf3dfb4cf05725a64))
* **tools:** check against the arm64 schema too and fail on stale known entries ([f19cc76](https://github.com/forthal/terraform-provider-routeros/commit/f19cc764b70380c39877f7f942dbf73ec5209d13))
* **tools:** check the provider against the RouterOS schema of every channel ([76d8461](https://github.com/forthal/terraform-provider-routeros/commit/76d84610a7876ee4c30d29c735a00bf4bd23528e))
* **tools:** check the provider against the schemas of real devices too ([ad8bd58](https://github.com/forthal/terraform-provider-routeros/commit/ad8bd5857e42e75c4bccb18da7f38463b4bb5e8b))
* **tools:** read the device schemas from RouterOS 7.25.3 ([44f0db2](https://github.com/forthal/terraform-provider-routeros/commit/44f0db24eb91e413fd10e085de5ce223a6315878))

### Bug Fixes

* accept disabled as a time value in the diff check ([9d53ad6](https://github.com/forthal/terraform-provider-routeros/commit/9d53ad6515dc147d03c294f981500d04c307f017))
* Add attributes to ipv6_address and ip_ssh_server [7.21] ([5698c77](https://github.com/forthal/terraform-provider-routeros/commit/5698c77e97555ebe3f29cbcec304f178738d2e35)), closes [#935](https://github.com/forthal/terraform-provider-routeros/issues/935)
* add fields RouterOS 7.25 reports and map two renames ([719ae73](https://github.com/forthal/terraform-provider-routeros/commit/719ae738981a06301fc6457973643a53466ae858))
* add fields RouterOS 7.25 reports for bridge, VLAN and DHCP server ([a585453](https://github.com/forthal/terraform-provider-routeros/commit/a58545378709de2b9e473f5855b6dc5070ac13b3))
* add four more fields RouterOS 7.24 and 7.25 report ([9e6f184](https://github.com/forthal/terraform-provider-routeros/commit/9e6f184a0dd9fa31d47cb6029ae7eb174ab6f8fd))
* add password_authentication to the SSH server; map BGP add-path on refresh ([62ac14a](https://github.com/forthal/terraform-provider-routeros/commit/62ac14ac8f42fe7203a102a4faf6b14c9da9e81b))
* add zerotier backup_priorities and keep an unset ip cloud ddns_enabled ([b1c8a19](https://github.com/forthal/terraform-provider-routeros/commit/b1c8a19919c9198f1cdac3ed567bcbf00da7c001))
* always-allow-password-login rename [7.21] ([bc06c3f](https://github.com/forthal/terraform-provider-routeros/commit/bc06c3f227fc13795c2c480458222044ef7f9bfd))
* **container_mounts:** take over mounts kept in state under their name ([ef3a3cd](https://github.com/forthal/terraform-provider-routeros/commit/ef3a3cdc74be65d4f8dd4cd74b9a6b215ab54fde))
* convert parameters RouterOS 7.17-7.25 removed or changed ([8bbc9e3](https://github.com/forthal/terraform-provider-routeros/commit/8bbc9e32911d7a603bf32beeb1f9cbe7959d87df))
* drop interface ethernet full_duplex, make interface vlan hw_offloaded read-only ([52d1ca0](https://github.com/forthal/terraform-provider-routeros/commit/52d1ca07b70dddd8fdb6c0987e16186ff03a53a9))
* drop or rename provider attributes RouterOS does not take ([3f21808](https://github.com/forthal/terraform-provider-routeros/commit/3f2180840e0683e958dd3682cd25965cc34e19fd))
* **file:** treat a file RouterOS already removed as deleted ([246a8d9](https://github.com/forthal/terraform-provider-routeros/commit/246a8d9f7508c98ea92e7ff58b9b090204f4e1d7))
* Fix continual +/32 diffs, where ROS reads back without ([aed2eb4](https://github.com/forthal/terraform-provider-routeros/commit/aed2eb4a917284118728ffe74cd690eea260da5c)), closes [#916](https://github.com/forthal/terraform-provider-routeros/issues/916)
* **importer:** require forthal/routeros 2.x ([94cabea](https://github.com/forthal/terraform-provider-routeros/commit/94cabea38dd6a870cdcd1136fad48c2a0a404f6e))
* **interface_ethernet_switch_port:** Add the hw offloading attribute ([2892320](https://github.com/forthal/terraform-provider-routeros/commit/2892320bf1748319b1b810cfc928f488b353d836)), closes [#895](https://github.com/forthal/terraform-provider-routeros/issues/895)
* **ip_ipsec_key:** use /ip/ipsec/key/rsa on RouterOS 7.20+ ([b965658](https://github.com/forthal/terraform-provider-routeros/commit/b96565864408dea774b7b2a20bfd71cad1537156))
* manage container mounts as mount lists on RouterOS 7.20+ ([b1b8d25](https://github.com/forthal/terraform-provider-routeros/commit/b1b8d25235ab6993b834d8fbd8c4907379be9c02))
* **ovpn_server:** manage a server instance on RouterOS 7.17+ ([93a9599](https://github.com/forthal/terraform-provider-routeros/commit/93a95995059686ee36bda691bddff614fc07a1b4))
* **queue_tree:** Fix the resource "routeros_queue_tree" crashes when refreshing state ([15869a0](https://github.com/forthal/terraform-provider-routeros/commit/15869a040a5d4327beebedd4045b05bb1164bc36)), closes [#925](https://github.com/forthal/terraform-provider-routeros/issues/925)
* reach the API connection only through the request lock ([d3c83d6](https://github.com/forthal/terraform-provider-routeros/commit/d3c83d65dfc57cbfb911a369fdfb24604c3418e9))
* reconnect the API after a request leaves the connection mid-reply ([eef0fce](https://github.com/forthal/terraform-provider-routeros/commit/eef0fce80180662b7e1475a79aaa4e1482c860a5))
* rename the OVPN server instead of adding a second one ([8e19ee7](https://github.com/forthal/terraform-provider-routeros/commit/8e19ee761658298ceca235b5127b86762802e6f5))
* **routing_bgp_connections:** Unable to unset bgp connection keepalive time ([d2d3a82](https://github.com/forthal/terraform-provider-routeros/commit/d2d3a8260c9e4070bde01fa76c73cec67a9c8cce)), closes [#904](https://github.com/forthal/terraform-provider-routeros/issues/904)
* send API requests one at a time in sync mode ([1a3a800](https://github.com/forthal/terraform-provider-routeros/commit/1a3a80085bdf63680c922cbdc9baff7d7ec895f7))
* suppress diffs from values RouterOS 7.25 reports on its own ([4490a41](https://github.com/forthal/terraform-provider-routeros/commit/4490a415dd405e5409ef1afb05aa35b86be95233))
* **system_routerboard:** Field 'disable_pci' not found in the schema (7.20.6) ([45a8f99](https://github.com/forthal/terraform-provider-routeros/commit/45a8f992756356d45206682d442a4d5fc8d18d06)), closes [#902](https://github.com/forthal/terraform-provider-routeros/issues/902)
* **testenv:** boot arm64 without the NIC boot ROM and retry package fetches ([fe42256](https://github.com/forthal/terraform-provider-routeros/commit/fe422563712c1f44b288410351927d11c123510b))
* **testenv:** serve router ports through a connection-serialising proxy ([d8b3b34](https://github.com/forthal/terraform-provider-routeros/commit/d8b3b342561b4c4cb348549fe93a2545aefa3711))
* time out an API request, not an idle API connection ([bea01f8](https://github.com/forthal/terraform-provider-routeros/commit/bea01f8def0e339dcf6af05fae2f17949e7a5aa4))
* time out API requests like REST requests ([f407234](https://github.com/forthal/terraform-provider-routeros/commit/f40723481008a075eb2bec4f23e9414ef19ceafb))
* **tool_sniffer:** routeros_tool_sniffer filter_ip_address field must support CIDR ([9d57561](https://github.com/forthal/terraform-provider-routeros/commit/9d57561c0cbfddeb7196661636478592f4329bcc)), closes [#938](https://github.com/forthal/terraform-provider-routeros/issues/938)
* **traffic_flow:** Add the missing `enable` attribute ([e97e918](https://github.com/forthal/terraform-provider-routeros/commit/e97e9187fbdab147a8602313f6b39f8146af7993)), closes [#890](https://github.com/forthal/terraform-provider-routeros/issues/890)

### Code Refactoring

* support only the current long-term RouterOS and newer ([21dfa2a](https://github.com/forthal/terraform-provider-routeros/commit/21dfa2acc39f30928b1ddb1375da74ff3cda0f2b))

### Build System

* publish the provider as forthal/routeros ([880568a](https://github.com/forthal/terraform-provider-routeros/commit/880568a1e1857f80e69591d382d642822f60ac9d))

## [1.100.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.99.1...v1.100.0) (2026-03-13)

### Features

* **routing-id:** Add new resource `routeros_routing_id`

## [1.99.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.99.0...v1.99.1) (2026-03-08)

### Bug Fixes

* **ipsec:** add IPSec missing algorithms ([3600b74](https://github.com/terraform-routeros/terraform-provider-routeros/commit/3600b744274239c8a19434f3538a04130bf79a38))

## [1.99.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.98.0...v1.99.0) (2026-01-21)

### Features

* **helpers:** Add a helper to compare values specified in bytes ([5f711f4](https://github.com/terraform-routeros/terraform-provider-routeros/commit/5f711f48173f8fef9f9709462ff76af881778681))

### Bug Fixes

* **container-config:** Add drift to the `ram_high` attribute ([f5cd755](https://github.com/terraform-routeros/terraform-provider-routeros/commit/f5cd7555fa11165f317172725d1cafe530c7fb10))
* **timeEqual:** Correct verification parameters ([e2f9696](https://github.com/terraform-routeros/terraform-provider-routeros/commit/e2f969686e89ac4e8fdb51c99d07d9c78341d5f9))

## [1.98.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.97.0...v1.98.0) (2025-12-08)

### Features

* **traffic-flow:** Add new resources around traffic flow ([07b839e](https://github.com/terraform-routeros/terraform-provider-routeros/commit/07b839e95b72f6d6c47206688ab9e882488d6ecd)), closes [#890](https://github.com/terraform-routeros/terraform-provider-routeros/issues/890)

## [1.97.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.96.0...v1.97.0) (2025-12-03)

### Features

* **import:** Add import by resource identity ([bb91838](https://github.com/terraform-routeros/terraform-provider-routeros/commit/bb9183896be818adf467e29cdf839173a39a590f)), closes [#751](https://github.com/terraform-routeros/terraform-provider-routeros/issues/751) [#887](https://github.com/terraform-routeros/terraform-provider-routeros/issues/887)

## [1.96.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.95.0...v1.96.0) (2025-12-02)

### Features

* **bgp-vpn:** Add new resource `routeros_routing_bgp_vpn` ([97a8755](https://github.com/terraform-routeros/terraform-provider-routeros/commit/97a8755cd4b7a70e440c12f07d80ff973370d2da)), closes [#884](https://github.com/terraform-routeros/terraform-provider-routeros/issues/884)

### Bug Fixes

* **CRS:** Add lost attributes ([ce50482](https://github.com/terraform-routeros/terraform-provider-routeros/commit/ce50482e0ddeb8d7ff62215bf77cfd7ee7b66b60))

## [1.95.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.94.0...v1.95.0) (2025-12-01)

### Features

* **CRS:** Add new resource `routeros_interface_ethernet_switch_crs_vlan` ([83672bb](https://github.com/terraform-routeros/terraform-provider-routeros/commit/83672bba634efb90e74f4cac7cf643b2dfa7aded)), closes [#873](https://github.com/terraform-routeros/terraform-provider-routeros/issues/873)

### Bug Fixes

* **ip-cloud:** Fix the names of skipped attributes ([863f474](https://github.com/terraform-routeros/terraform-provider-routeros/commit/863f4746052be622e360ec6a20ee8cbd65dbf1bd)), closes [#879](https://github.com/terraform-routeros/terraform-provider-routeros/issues/879)

## [1.94.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.93.0...v1.94.0) (2025-11-28)

### Features

* **CRS:** Add resources to support the switch in CRS1xx and CRS2xx series devices ([5b1cd8e](https://github.com/terraform-routeros/terraform-provider-routeros/commit/5b1cd8e57741f802b8685924846b6948539c6c1c))

### Bug Fixes

* **CRS:** Add missing attribute ([c5ebaf5](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c5ebaf5b6a84a6a46b2aeb2fc22c1b8b13c02705))

## [1.93.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.92.1...v1.93.0) (2025-11-27)

### Features

* **tools:** Add a router configuration importer ([5c10e4a](https://github.com/terraform-routeros/terraform-provider-routeros/commit/5c10e4a2b4db62af848db4ee8e19784c503a84db))

### Bug Fixes

* **file:** Permission denied for existing files ([f08077c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/f08077cc31dfdbed6d16f3d621a0cb69caf26944)), closes [#812](https://github.com/terraform-routeros/terraform-provider-routeros/issues/812)
* Missing attribute from various places ([badf405](https://github.com/terraform-routeros/terraform-provider-routeros/commit/badf405f161305006a62a2684ac4899e2fdee646)), closes [#860](https://github.com/terraform-routeros/terraform-provider-routeros/issues/860)

## [1.92.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.92.0...v1.92.1) (2025-11-18)

### Bug Fixes

* routeros_interface_macvlan add missing attributes ([#865](https://github.com/terraform-routeros/terraform-provider-routeros/issues/865)) ([5b21944](https://github.com/terraform-routeros/terraform-provider-routeros/commit/5b21944a2ff183e8029b63ef468493bbcf1fa0ad))

## [1.92.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.91.0...v1.92.0) (2025-11-18)

### Features

* Add attributes to resouce ip_dhcp_server,interface_vlan … ([#861](https://github.com/terraform-routeros/terraform-provider-routeros/issues/861)) ([a88d0e1](https://github.com/terraform-routeros/terraform-provider-routeros/commit/a88d0e1ce67ca8ca3594fdacb1b710f5f01a64ed))

## [1.91.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.90.0...v1.91.0) (2025-11-10)

### Features

* **devcontainer:** add initial setup ([b4f9922](https://github.com/terraform-routeros/terraform-provider-routeros/commit/b4f992205736fee359f057b357f9c66cee3aa23f))

## [1.90.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.89.0...v1.90.0) (2025-11-01)

### Features

* **ip nat-pmp:** add examples ([174f0d1](https://github.com/terraform-routeros/terraform-provider-routeros/commit/174f0d158ec28ade47069ffe4fefad5198f5ba8f))
* **ip nat-pmp:** add resources ([3eaf59b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/3eaf59b41dd56a20e2c09c0fa27d3083b95a4fff))
* **ospf area range:** Add new resource `routeros_routing_ospf_area_range` ([a336bd3](https://github.com/terraform-routeros/terraform-provider-routeros/commit/a336bd373908ac9f977a5462245470660f085cfa)), closes [#841](https://github.com/terraform-routeros/terraform-provider-routeros/issues/841)
* update routeros_interface_ethernet to ROS 7.20 ([87dcd1f](https://github.com/terraform-routeros/terraform-provider-routeros/commit/87dcd1fb7b079f42908fe5d84320fce3aa538263))
* update routeros_ip_firewall_connection_tracking to ROS 7.20 ([d2bc43c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/d2bc43c74b8bf6b5375cceedd8fb4b53e8a86e1c))
* update routeros_system_user_sshkeys to ROS 7.20 ([2f28d7b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/2f28d7b5f94aa6b634db1d717e6c38ea4cb4dc27))

### Bug Fixes

* **container:** Add missing attributes ([9b78f48](https://github.com/terraform-routeros/terraform-provider-routeros/commit/9b78f48e12a4d681b3e114568a873742caa31aed)), closes [#839](https://github.com/terraform-routeros/terraform-provider-routeros/issues/839)
* **contaner envs:** Change attribute `name` to `list` ([e004f90](https://github.com/terraform-routeros/terraform-provider-routeros/commit/e004f90339deeeb691b7c5cdbf41f64689652cdb)), closes [#856](https://github.com/terraform-routeros/terraform-provider-routeros/issues/856)
* **interface l2tp client:** Add a new attribute `random_source_port` ([fc1c511](https://github.com/terraform-routeros/terraform-provider-routeros/commit/fc1c5119dcbb3335b5b329ef273d2b84b240367f)), closes [#836](https://github.com/terraform-routeros/terraform-provider-routeros/issues/836)
* **ip nat-pmp interfaces:** fix property name ([46f95cf](https://github.com/terraform-routeros/terraform-provider-routeros/commit/46f95cf80d07679b5193d4dcc83b61a9cd0a1e19))
* **ip nat-pmp:** set min version for tests ([fa74e8a](https://github.com/terraform-routeros/terraform-provider-routeros/commit/fa74e8a5dbb3a4560f2e0f2b3d76d8bbba0e5dcf))
* **ip upnp:** typos ([fca8ff7](https://github.com/terraform-routeros/terraform-provider-routeros/commit/fca8ff7c8687513df7cf35db37df1121a1204348))
* **ospf interface template:** Add a new attribute `use-bfd` ([5a9b850](https://github.com/terraform-routeros/terraform-provider-routeros/commit/5a9b850b3dba817603356691d84e0af4972e9b0c)), closes [#837](https://github.com/terraform-routeros/terraform-provider-routeros/issues/837)
* **pppoe client:** Add a new attribute `host-uniq` ([01379db](https://github.com/terraform-routeros/terraform-provider-routeros/commit/01379dbb56740dfcfd4a16b13e418008bc72b00f)), closes [#846](https://github.com/terraform-routeros/terraform-provider-routeros/issues/846)

## [1.89.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.88.1...v1.89.0) (2025-10-15)

### Features

* Add support for EVPN-related resources ([bc250cb](https://github.com/terraform-routeros/terraform-provider-routeros/commit/bc250cbcc50eb1bcfcf49e587dbf0ccf7054a55c)), closes [#825](https://github.com/terraform-routeros/terraform-provider-routeros/issues/825)
* **bfd:** Add new resource `routeros_routing_bfd_configuration` ([2d88357](https://github.com/terraform-routeros/terraform-provider-routeros/commit/2d88357667e8898cd2d5bba45b4d4abd4e77e061)), closes [#829](https://github.com/terraform-routeros/terraform-provider-routeros/issues/829)
* Update `routeros_container` to ROS 7.20 ([8f10b7e](https://github.com/terraform-routeros/terraform-provider-routeros/commit/8f10b7ec13a01538bb85ac8549cd6d5dcebf41fa))
* Update `routeros_dhcp_server_network` to ROS 7.20 ([489e7e0](https://github.com/terraform-routeros/terraform-provider-routeros/commit/489e7e04f35681ab748e48b75fee21bd9514ec0d))
* Update `routeros_interface_veth` to ROS 7.20 ([d90e281](https://github.com/terraform-routeros/terraform-provider-routeros/commit/d90e28154a9518b2f6ce6752be531b0cd7e20de9)), closes [#826](https://github.com/terraform-routeros/terraform-provider-routeros/issues/826)
* Update `routeros_interface_vrrp` to ROS 7.20 ([0065b69](https://github.com/terraform-routeros/terraform-provider-routeros/commit/0065b69ef3b141abcd7b0766971621f141da30b5))
* Update `routeros_interface_vxlan` to ROS 7.20 ([638e781](https://github.com/terraform-routeros/terraform-provider-routeros/commit/638e781630ed41e977e931e309e04253c28f8903))
* Update `routeros_ip_dhcp_client` to ROS 7.20 ([8e2f838](https://github.com/terraform-routeros/terraform-provider-routeros/commit/8e2f8381837934961a9646b67ca51bed56f407f8))
* Update `routeros_ip_firewall_connection_tracking` to ROS 7.20 ([1b3c77d](https://github.com/terraform-routeros/terraform-provider-routeros/commit/1b3c77d8181ad5746af1202b51a04a849c150194))
* Update `routeros_ip_firewall_nat` to ROS 7.20 ([ce43460](https://github.com/terraform-routeros/terraform-provider-routeros/commit/ce43460b5e13aeb0b2ae3709e4c5fbeffcf03bdf))
* Update `routeros_ipv6_dhcp_client` to ROS 7.20 ([f91acba](https://github.com/terraform-routeros/terraform-provider-routeros/commit/f91acba91e82e3ef57fd2eaf23f4cc1936405d0e))
* Update `routeros_ipv6_dhcp_server` to ROS 7.20 ([f11a08b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/f11a08b2258043877db8c0c4bfd3291e1272a57a))
* Update `routeros_ppp_profile` to ROS 7.20 ([bacdbfe](https://github.com/terraform-routeros/terraform-provider-routeros/commit/bacdbfe4eb44f96bde84ef24d318137dc85f5e4c))
* Update `routeros_radius` to ROS 7.20 ([42a8c7e](https://github.com/terraform-routeros/terraform-provider-routeros/commit/42a8c7e1b523e6dbea404bff38b8255785c9ce38))
* Update `routeros_system_logging_action` to ROS 7.20 ([8d4543f](https://github.com/terraform-routeros/terraform-provider-routeros/commit/8d4543fd78edf4fae2cf411d91ad384f885171dc))
* Update `routeros_tool_netwatch` to ROS 7.20 ([837ebab](https://github.com/terraform-routeros/terraform-provider-routeros/commit/837ebab5a5ae206a3c46b920423b0b17a389cf40))
* Update `routeros_wifi_channel` to ROS 7.20 ([11ef93c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/11ef93c8587aaf65bdb59296e7fd081f6d6a88e9))
* Update `routeros_wifi_configuration` to ROS 7.20 ([0a1614f](https://github.com/terraform-routeros/terraform-provider-routeros/commit/0a1614ff664f209cb882fd6507b783f544014770))
* Update `routeros_wifi` to ROS 7.20 ([61e821f](https://github.com/terraform-routeros/terraform-provider-routeros/commit/61e821f87dea7e4d5d3b403825551f1a30028b6e))

### Bug Fixes

* **capsman_interface:** Added processing of the `configuration.config` parameter and an extended resource import function ([e18ca7a](https://github.com/terraform-routeros/terraform-provider-routeros/commit/e18ca7a6bf25e8808897b54f8b801792da484c4b)), closes [#828](https://github.com/terraform-routeros/terraform-provider-routeros/issues/828)

## [1.88.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.88.0...v1.88.1) (2025-10-14)

### Bug Fixes

* **cloud:** Missing fields at the `routeros_ip_cloud resource` ([ada8ea0](https://github.com/terraform-routeros/terraform-provider-routeros/commit/ada8ea0a750366dbfc2f0a98a8ffcef9dcb476c4)), closes [#820](https://github.com/terraform-routeros/terraform-provider-routeros/issues/820)

## [1.88.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.87.0...v1.88.0) (2025-09-26)

### Features

* **firewall:** Add new resource `routeros_ip_firewall_layer7_protocol` ([6e49323](https://github.com/terraform-routeros/terraform-provider-routeros/commit/6e49323b5c9fe12f164e7d8e45873a6e4aab6cc0)), closes [#817](https://github.com/terraform-routeros/terraform-provider-routeros/issues/817)

## [1.87.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.86.3...v1.87.0) (2025-09-25)

### Features

* **detect-internet:** Add new resource `routeros_interface_detect_internet` ([92aaa08](https://github.com/terraform-routeros/terraform-provider-routeros/commit/92aaa0832a95a55cc4d3b9fb9dfcc410d09d4b95)), closes [#808](https://github.com/terraform-routeros/terraform-provider-routeros/issues/808)

### Bug Fixes

* **ipv6-firewall:** Wrong allowed values for `reject_with` field ([392ea04](https://github.com/terraform-routeros/terraform-provider-routeros/commit/392ea04e6e4894d105e043c54d9e8e4272c306ba)), closes [#810](https://github.com/terraform-routeros/terraform-provider-routeros/issues/810)

## [1.87.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.86.3...v1.87.0) (2025-09-25)

### Features

* **detect-internet:** Add new resource `routeros_interface_detect_internet` ([92aaa08](https://github.com/terraform-routeros/terraform-provider-routeros/commit/92aaa0832a95a55cc4d3b9fb9dfcc410d09d4b95)), closes [#808](https://github.com/terraform-routeros/terraform-provider-routeros/issues/808)

### Bug Fixes

* **ipv6-firewall:** Wrong allowed values for `reject_with` field ([392ea04](https://github.com/terraform-routeros/terraform-provider-routeros/commit/392ea04e6e4894d105e043c54d9e8e4272c306ba)), closes [#810](https://github.com/terraform-routeros/terraform-provider-routeros/issues/810)

## [1.86.3](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.86.2...v1.86.3) (2025-08-26)

### Bug Fixes

* **interface_veth:** Add support for multiple addresses on the interface ([c6a656f](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c6a656facc05a34f4cbbbb2fbba320e465cdfdd0)), closes [#804](https://github.com/terraform-routeros/terraform-provider-routeros/issues/804)
* **wireless:** Support 2ghz-g/n band specification ([1647d25](https://github.com/terraform-routeros/terraform-provider-routeros/commit/1647d2574b8bfaf02598dde26ab470233409c8f0))

## [1.86.2](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.86.1...v1.86.2) (2025-08-04)

### Bug Fixes

* **container:** Remove mutually exclusive attributes ([d879a0c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/d879a0c69b415a2e0ecc01071224f57555dba0de)), closes [#793](https://github.com/terraform-routeros/terraform-provider-routeros/issues/793)

## [1.86.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.86.0...v1.86.1) (2025-08-01)

### Bug Fixes

* **container:** Add a reaction to the start/stop of a container from outside TF ([c46d5e6](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c46d5e61a40234a72e57f16e992078cd33ed10d5)), closes [#793](https://github.com/terraform-routeros/terraform-provider-routeros/issues/793)

## [1.86.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.85.4...v1.86.0) (2025-07-27)

### Features

* implement RouterOS DHCP server option matcher resource ([d459e68](https://github.com/terraform-routeros/terraform-provider-routeros/commit/d459e6891e325f320975213af72ae4971ec1f765))
* implement RouterOS TFTP resource ([2b98b84](https://github.com/terraform-routeros/terraform-provider-routeros/commit/2b98b8451f7fd5ebe3e03b4fcf338138182c52a5))
* implement RouterOS TFTP settings resource ([4533151](https://github.com/terraform-routeros/terraform-provider-routeros/commit/4533151c59044db366f8afe4bbc2d17da4fdb5c2))
* **ip_dns_forwarders:** Add new resource `routeros_ip_dns_forwarders` ([48be482](https://github.com/terraform-routeros/terraform-provider-routeros/commit/48be482cb6f562ae156404f8755c3f8aa4fb3778)), closes [#778](https://github.com/terraform-routeros/terraform-provider-routeros/issues/778)
* **routing_igmp_proxy_interface:** Add support for IGMP Proxy ([4db8ffa](https://github.com/terraform-routeros/terraform-provider-routeros/commit/4db8ffad0d8233241cfad4b9321838c811b6e3a7)), closes [#773](https://github.com/terraform-routeros/terraform-provider-routeros/issues/773)

### Bug Fixes

* `last_modified` missing on `routeros_files` datasource ([ffa72d3](https://github.com/terraform-routeros/terraform-provider-routeros/commit/ffa72d354291d50baef5ea5cf1ba0a0b70a6773e)), closes [#790](https://github.com/terraform-routeros/terraform-provider-routeros/issues/790)
* **system:** Add missing default_mount_point_template attribute ([5e5bc6e](https://github.com/terraform-routeros/terraform-provider-routeros/commit/5e5bc6ee37efb8e0fedfa25a5940841cd0a4fdeb))
* **tool_email:** Add new fields ([c15047a](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c15047a3d57d60a3de891d8ad7fdaeb9f1164ee0)), closes [#779](https://github.com/terraform-routeros/terraform-provider-routeros/issues/779)

## [1.85.4](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.85.3...v1.85.4) (2025-07-25)

### Bug Fixes

* **address-list:** "context deadline exceeded" when working with firewall address-lists ([b450160](https://github.com/terraform-routeros/terraform-provider-routeros/commit/b450160ba65275aaad91815e71a5030ca29b61f6)), closes [#772](https://github.com/terraform-routeros/terraform-provider-routeros/issues/772)
* routeros_ipv6_nd_prefix data source schema is missing "invalid" field ([e76a987](https://github.com/terraform-routeros/terraform-provider-routeros/commit/e76a98774da428aa27bb968c674b0de41983264f))

## [1.85.3](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.85.2...v1.85.3) (2025-06-06)

### Bug Fixes

* **bgp:** Add new filtering attributes ([bb8878d](https://github.com/terraform-routeros/terraform-provider-routeros/commit/bb8878d02ed043ebd1980bff125782ca2bd4999b))
* **interface-bonding:** Add a `lacp_mode` attribute ([684e81b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/684e81ba2e2f1e44b04d49297a6edcd5b5aeb5f7))
* **interface-gre6:** Correct local IPv6 address validation ([30da790](https://github.com/terraform-routeros/terraform-provider-routeros/commit/30da790bfc372dc5258853ecd3c281e68a08e13e)), closes [#764](https://github.com/terraform-routeros/terraform-provider-routeros/issues/764)
* **ip-dhcp-client:** Correct the `default_route_tables` attribute type to TypeSet ([93fe11c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/93fe11c04a4ba27e0b50c45aec42c721aa293ff3))
* **ip-dhcp-server:** Add an `use_reconfigure` attribute ([db9bc30](https://github.com/terraform-routeros/terraform-provider-routeros/commit/db9bc308886e7cba71dbd037bda2bcf9c3c0db25)), closes [#749](https://github.com/terraform-routeros/terraform-provider-routeros/issues/749)
* **ipv6-dhcp-client:** Add new attributes ([b8a1ff8](https://github.com/terraform-routeros/terraform-provider-routeros/commit/b8a1ff8b097b99cd0e5ed1ee738bde42563862fd))
* **tool-sniffer:** Add a `max_packet_size` attribute ([c0d06e0](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c0d06e07c518342724ebfc668862e974e90d868f))
* **wifi-channel:** Add a `reselect-time` attribute ([28184c9](https://github.com/terraform-routeros/terraform-provider-routeros/commit/28184c91be5c50c9f9256d34f0c6858145c6c507))
* **wifi-datapath:** Add a `traffic_processing` attribute ([1de9d37](https://github.com/terraform-routeros/terraform-provider-routeros/commit/1de9d378b20bcd25adfcb3a32921a4407aa496f4))

## [1.85.2](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.85.1...v1.85.2) (2025-06-04)

### Bug Fixes

* **bridge_port:** Add new attributes (ROS 7.19) ([98c0dbf](https://github.com/terraform-routeros/terraform-provider-routeros/commit/98c0dbf479398a6f94c56530ddc05953d1123ba1))
* **bridge_port:** Skip counters ([3839756](https://github.com/terraform-routeros/terraform-provider-routeros/commit/38397561413974fc5616053ba8bc3de31fc50201))
* **bridge-mlag:** Add missing attributes to routeros_bridge_mlag ([47e1d26](https://github.com/terraform-routeros/terraform-provider-routeros/commit/47e1d267227a45bbda5ff666da30944e40737a85)), closes [#755](https://github.com/terraform-routeros/terraform-provider-routeros/issues/755)
* **ip-service:** routeros_ip_service lead to Warning: Field 'proto' not found in the schema, Warning: Field 'dynamic' not found in the schema ([85dff9b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/85dff9b58859a518d556ec2e015c613e5d2593c1)), closes [#756](https://github.com/terraform-routeros/terraform-provider-routeros/issues/756)

## [1.85.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.85.0...v1.85.1) (2025-05-27)

### Bug Fixes

* **dhcp-client:** Add new attributes ([#753](https://github.com/terraform-routeros/terraform-provider-routeros/issues/753)) ([b2b8db0](https://github.com/terraform-routeros/terraform-provider-routeros/commit/b2b8db0b74fc1bc42a241fc7a6bc05137048bdb4)), closes [#749](https://github.com/terraform-routeros/terraform-provider-routeros/issues/749)
* **firewall-v4:** Add Set/Unset attributes ([9886d39](https://github.com/terraform-routeros/terraform-provider-routeros/commit/9886d39b400b83521244f976b20fd2eb2da1844d)), closes [#748](https://github.com/terraform-routeros/terraform-provider-routeros/issues/748)
* **wg-peers:** Fix drift attributes ([ba95824](https://github.com/terraform-routeros/terraform-provider-routeros/commit/ba95824334b192768be33c5337be9e8ff104f04c)), closes [#750](https://github.com/terraform-routeros/terraform-provider-routeros/issues/750)

## [1.85.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.84.0...v1.85.0) (2025-05-15)

### Features

* **GRE v6:** Add new resource `routeros_interface_gre6` ([034cd10](https://github.com/terraform-routeros/terraform-provider-routeros/commit/034cd10e11cc6bb2f7ac5b2ff1158b8dfec55e60)), closes [#737](https://github.com/terraform-routeros/terraform-provider-routeros/issues/737)

### Bug Fixes

* Fix IPSec resource input validation ([72063f5](https://github.com/terraform-routeros/terraform-provider-routeros/commit/72063f53af6a8108719d8137ab3284439d6e3beb))
* **logging_action changed:**  Update for ROS 7.18 ([129f5fe](https://github.com/terraform-routeros/terraform-provider-routeros/commit/129f5feef2c349938cc09da5c952dca354aaf923)), closes [#735](https://github.com/terraform-routeros/terraform-provider-routeros/issues/735)

## [1.84.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.83.1...v1.84.0) (2025-05-06)

### Features

* Implement duration check ([bf1a21d](https://github.com/terraform-routeros/terraform-provider-routeros/commit/bf1a21d89a98389a040bf296a3f261bfc365aae4))
* **ipv6:** Add new resource `routeros_ipv6_nd_prefix` ([476a70b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/476a70bf59079c5c79582704ed648f40b9c10c9e)), closes [#730](https://github.com/terraform-routeros/terraform-provider-routeros/issues/730)

## [1.83.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.83.0...v1.83.1) (2025-04-28)

### Bug Fixes

* **radius:** Remove server IP address validator ([6c486dd](https://github.com/terraform-routeros/terraform-provider-routeros/commit/6c486ddfaf71ee36271445d3b90adf3a6c8acafa)), closes [#726](https://github.com/terraform-routeros/terraform-provider-routeros/issues/726)
* **sshkey:** Add `ForceNew` for the `key` attribute ([23f7c82](https://github.com/terraform-routeros/terraform-provider-routeros/commit/23f7c824b8069ce7fe13844aa0dab48fe7b1bb3c)), closes [#725](https://github.com/terraform-routeros/terraform-provider-routeros/issues/725)

## [1.83.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.82.0...v1.83.0) (2025-04-16)

### Features

* **script:** Add a script start attribute ([e379996](https://github.com/terraform-routeros/terraform-provider-routeros/commit/e3799964205e4fd1623f7576604b7232ec454708))

## [1.82.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.81.2...v1.82.0) (2025-04-15)

### Features

* **queue:** Add new resource `routeros_queue_tree` ([54fe8a2](https://github.com/terraform-routeros/terraform-provider-routeros/commit/54fe8a274be5ea3ab89d28c6d1dbd624af85650a))

## [1.81.2](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.81.1...v1.81.2) (2025-04-12)

### Bug Fixes

* **ospf_area:** NSSA Translator/Translate Schema Error ([1348d32](https://github.com/terraform-routeros/terraform-provider-routeros/commit/1348d32589d3b508faa8e433ad3d925bb11cc012)), closes [#718](https://github.com/terraform-routeros/terraform-provider-routeros/issues/718)
* routeros_interfaces data source schema is missing "inactive" field ([aeb11b4](https://github.com/terraform-routeros/terraform-provider-routeros/commit/aeb11b4d599a78c2837016bca943fd92a126e93a))

## [1.81.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.81.0...v1.81.1) (2025-04-07)

### Bug Fixes

* Resource `routeros_ip_route` schema is missing 2 fields ([c01edad](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c01edad8a49130f154b1c9d5431bbe53415378f8)), closes [#712](https://github.com/terraform-routeros/terraform-provider-routeros/issues/712)

## [1.81.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.80.0...v1.81.0) (2025-03-30)

### Features

* **ipv6_firewall_filter:** add action fasttrack-connection ([e0ca80c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/e0ca80c93cedf8475f3816b3c52496d4ac3293f5))

## [1.80.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.79.0...v1.80.0) (2025-03-21)

### Features

* **ip-settings:** Add new resource `routeros_ip_settings` ([390f577](https://github.com/terraform-routeros/terraform-provider-routeros/commit/390f5775059a77eb7eea3e9b778251cffcf68275)), closes [#704](https://github.com/terraform-routeros/terraform-provider-routeros/issues/704)

### Bug Fixes

* routeros_ip_hotspot_walled_garden_ip action validation may be incorrect ([3529224](https://github.com/terraform-routeros/terraform-provider-routeros/commit/3529224f637dcdaf713fa55529df2b84d7467a8d)), closes [#708](https://github.com/terraform-routeros/terraform-provider-routeros/issues/708)

## [1.79.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.78.0...v1.79.0) (2025-03-18)

### Features

* **ip:** Add /ip/smb resource ([d05f4c0](https://github.com/terraform-routeros/terraform-provider-routeros/commit/d05f4c0a2c0b35e17ccca041047d5f0ce10d0b28))
* **system:** Add `/disk/settings` resource ([#697](https://github.com/terraform-routeros/terraform-provider-routeros/issues/697)) ([4193991](https://github.com/terraform-routeros/terraform-provider-routeros/commit/4193991203e54079d1dd8e0d1874965313163cc5))
* **tool:** Add /tool/graphing resources ([722108d](https://github.com/terraform-routeros/terraform-provider-routeros/commit/722108d2e16cab7e0cbcef7898899310c15f4113))
* **tool:** Add /tool/mac-server/ping resource ([31f9c50](https://github.com/terraform-routeros/terraform-provider-routeros/commit/31f9c509cfea8bf18dd852521c7f8f1297ef3c46))

### Bug Fixes

* **hotspot:** Add "radius_location_id" attribute to routeros_ip_hotspot_profile resource ([6d2dcbc](https://github.com/terraform-routeros/terraform-provider-routeros/commit/6d2dcbc768b09d68f0deb858cb39eba38cbdbcc4)), closes [#701](https://github.com/terraform-routeros/terraform-provider-routeros/issues/701)

## [1.78.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.77.3...v1.78.0) (2025-03-17)

### Features

* **system:** Add /system/note resource ([6e588b3](https://github.com/terraform-routeros/terraform-provider-routeros/commit/6e588b319ecea978178cfc3fdc10af2dd74f7b1f))

## [1.77.3](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.77.2...v1.77.3) (2025-03-12)

### Bug Fixes

* **ethernet:** Ethernet `advertise` do not allow multiple values ([73823e5](https://github.com/terraform-routeros/terraform-provider-routeros/commit/73823e50db10cab5570d5dfac7d7fe1da7bee5d5)), closes [#692](https://github.com/terraform-routeros/terraform-provider-routeros/issues/692)
* **ipv6-settings:** Add new attributes (ROS 7.18) ([32c8820](https://github.com/terraform-routeros/terraform-provider-routeros/commit/32c882048e875745e7f2c7105618933ce0d1b7f0))
* **ipv6-settings:** Skip metrics ([a8b3b33](https://github.com/terraform-routeros/terraform-provider-routeros/commit/a8b3b3388176de5189206a681516d96be28d1a3c))

## [1.77.2](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.77.1...v1.77.2) (2025-03-05)

### Bug Fixes

* **ip-cloud:** IP Cloud ddns_enabled 7.17 and newer ([d341c29](https://github.com/terraform-routeros/terraform-provider-routeros/commit/d341c29a2f400319b5dfc6891e8acbd46a0d312f)), closes [#686](https://github.com/terraform-routeros/terraform-provider-routeros/issues/686)
* **ipv6-dhcp-client:** Add a new attribute (ROS 7.18) ([bcbd262](https://github.com/terraform-routeros/terraform-provider-routeros/commit/bcbd26240fbaf461d51e33bd57d8f889c23fe2e5))
* **ipv6-dhcp-client:** replace Default parameter with DiffSuppressFunc: AlwaysPresentNotUserProvided ([d5aad3b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/d5aad3b66b03c01340295b151ca76ce927e5b26d))

## [1.77.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.77.0...v1.77.1) (2025-03-04)

### Bug Fixes

* **bandwidth-server:** Add new attributes (ROS 7.18) ([83d4bda](https://github.com/terraform-routeros/terraform-provider-routeros/commit/83d4bda0f738d404af67d92ee565e7826a08b77e)), closes [#683](https://github.com/terraform-routeros/terraform-provider-routeros/issues/683)
* **dhcp-client:** Add a new attribute (ROS 7.18) ([253483c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/253483cadea0cb9f7781e3c5727777d46792aa3a)), closes [#684](https://github.com/terraform-routeros/terraform-provider-routeros/issues/684)

## [1.77.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.76.7...v1.77.0) (2025-03-02)

### Features

* **system:** Add user ssh-keys resource ([7c15569](https://github.com/terraform-routeros/terraform-provider-routeros/commit/7c15569b364162a1b1f37a7212ae29aa73a5c3d3))

### Bug Fixes

* **container:** Importing containers and container mounts (inconsistency and force recreate) ([af2585a](https://github.com/terraform-routeros/terraform-provider-routeros/commit/af2585a427479967aaf183980667f656455149ef)), closes [#652](https://github.com/terraform-routeros/terraform-provider-routeros/issues/652)
* **dhcp-server:** 'Bad Request', details: 'unknown parameter src-address' ([3eb7c44](https://github.com/terraform-routeros/terraform-provider-routeros/commit/3eb7c44b07576a09bf4a164b7c46909c237c8dc1)), closes [#679](https://github.com/terraform-routeros/terraform-provider-routeros/issues/679)
* minutes short name is lower m ([0379a1a](https://github.com/terraform-routeros/terraform-provider-routeros/commit/0379a1ac2c491683d0401ef1ac8d4241807c178f))

## [1.76.7](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.76.6...v1.76.7) (2025-02-28)

### Bug Fixes

* **bridge:** Add a `dynamic` attribute (ROS 7.18) ([cccee12](https://github.com/terraform-routeros/terraform-provider-routeros/commit/cccee12d85df6dae22e5d671d7a13c14acbb3025)), closes [#671](https://github.com/terraform-routeros/terraform-provider-routeros/issues/671)
* **ip-pool:** Ignore new computed attributes (ROS 7.18) ([060d96e](https://github.com/terraform-routeros/terraform-provider-routeros/commit/060d96ecb71344797a8b0ee05a37f325bcfb7c99)), closes [#673](https://github.com/terraform-routeros/terraform-provider-routeros/issues/673)
* **ipv6:** Add a `auto_link_local` attribute (ROS 7.18) ([c162cb0](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c162cb0627f4d8487d33eb9169d85b489336e8a2)), closes [#672](https://github.com/terraform-routeros/terraform-provider-routeros/issues/672)
* **logging:** Add new attributes (ROS 7.18) ([337bd74](https://github.com/terraform-routeros/terraform-provider-routeros/commit/337bd741f22d3494289471d9d4c6b1e4cd5f0224)), closes [#674](https://github.com/terraform-routeros/terraform-provider-routeros/issues/674)
* **neighbor-discovery:** Add a `lldp_dcbx` attribute. ([0f3ea69](https://github.com/terraform-routeros/terraform-provider-routeros/commit/0f3ea6902e4e27882bf590a21e00b94b35023a7a)), closes [#670](https://github.com/terraform-routeros/terraform-provider-routeros/issues/670)

## [1.76.6](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.76.5...v1.76.6) (2025-02-19)

### Bug Fixes

* Importing certificate and key without `routeros_file` resource ([8d3374e](https://github.com/terraform-routeros/terraform-provider-routeros/commit/8d3374e74fb2e25983fa58d4ef80dedda823396b)), closes [#660](https://github.com/terraform-routeros/terraform-provider-routeros/issues/660)

## [1.76.5](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.76.4...v1.76.5) (2025-02-17)

### Bug Fixes

* **API:** Error: unknown RouterOS reply word: `!empty` (ROS 7.18) ([e1660aa](https://github.com/terraform-routeros/terraform-provider-routeros/commit/e1660aa3efdaebef3b1526b2af084adc8c75f515)), closes [#661](https://github.com/terraform-routeros/terraform-provider-routeros/issues/661)

## [1.76.4](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.76.3...v1.76.4) (2025-02-16)

### Bug Fixes

* **wifi_security:** ft_mobility_domain is a (hex) string, not an integer ([497e430](https://github.com/terraform-routeros/terraform-provider-routeros/commit/497e4304192979d5f6d25b7220457e16dc3e1344)), closes [#662](https://github.com/terraform-routeros/terraform-provider-routeros/issues/662)

## [1.76.3](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.76.2...v1.76.3) (2025-02-13)

### Bug Fixes

* Modify regex for RouterOS version ([b61d1db](https://github.com/terraform-routeros/terraform-provider-routeros/commit/b61d1db79433895027ae63002311ba062099c251))
* **routeros_version:** Rename the attribute ([51a4c7c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/51a4c7cbb6b198c53742b382741f74547d67866d)), closes [#658](https://github.com/terraform-routeros/terraform-provider-routeros/issues/658)

## [1.76.2](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.76.1...v1.76.2) (2025-02-12)

### Bug Fixes

* Fix the typo ([fa85c7b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/fa85c7b624735dc618333bb251249d34e8bc5404))
* **queue:** Fix byte attribute comparison error ([9437e77](https://github.com/terraform-routeros/terraform-provider-routeros/commit/9437e77e8ada48393357a60ddcce4c7f064e6826)), closes [#643](https://github.com/terraform-routeros/terraform-provider-routeros/issues/643)

## [1.76.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.76.0...v1.76.1) (2025-02-11)

### Bug Fixes

* **provider:** Add attribute drift handling between ROS versions ([32141a6](https://github.com/terraform-routeros/terraform-provider-routeros/commit/32141a622f24e903fa3e8601a16498714ac9573d)), closes [#654](https://github.com/terraform-routeros/terraform-provider-routeros/issues/654)

## [1.76.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.75.0...v1.76.0) (2025-02-04)

### Features

* **queue:** Add new resource `routeros_queue_simple` ([b63640c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/b63640ca0dea66e8d7863652508d6fa065f1ef64)), closes [#643](https://github.com/terraform-routeros/terraform-provider-routeros/issues/643)
* **queue:** Add new resource `routeros_queue_type` ([45aadfb](https://github.com/terraform-routeros/terraform-provider-routeros/commit/45aadfbf6ab6cffc6c960399c9bf584e975e9466)), closes [#643](https://github.com/terraform-routeros/terraform-provider-routeros/issues/643)

### Bug Fixes

* **dhcp:** Update for ROS 7.17 ([9b6a238](https://github.com/terraform-routeros/terraform-provider-routeros/commit/9b6a238b5bb9ceae1dbaeb45215a1fe804f005b8)), closes [#644](https://github.com/terraform-routeros/terraform-provider-routeros/issues/644)
* Missing fields in the schema with version 7.17.1 ([8199e43](https://github.com/terraform-routeros/terraform-provider-routeros/commit/8199e4339f7e5917c25d28c7028f940a16d52df8)), closes [#650](https://github.com/terraform-routeros/terraform-provider-routeros/issues/650)
* **w60:** Fix bugs after the first testing ([b1264e7](https://github.com/terraform-routeros/terraform-provider-routeros/commit/b1264e73cdd48d75d4a98e755fe38817eac4d6c9)), closes [#618](https://github.com/terraform-routeros/terraform-provider-routeros/issues/618)

## [1.75.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.74.0...v1.75.0) (2025-01-17)

### Features

* add `resource_interface_sstp_*` resources ([219153c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/219153c1b36a268af396d122c66cde75096ce8ff))

### Bug Fixes

* datasource routeros_interface_bridge_filter ([00c3ad3](https://github.com/terraform-routeros/terraform-provider-routeros/commit/00c3ad3fc59a6e25917d59a958db01e1d83d822d))
* **ip_dhcp_server_lease:** class_id should be computed ([c11c3c4](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c11c3c462f10ad308f27afb020c49a7f616e68b8))
* **ipv6_firewall_net:** ipv6_firewall_nat has to_address not to_addresses ([c77d027](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c77d027ff196a8a72e0fee26a8b9b14ebd0089b0))
* Remove DiffSuppress for `multi_passphrase_group` ([367d5e4](https://github.com/terraform-routeros/terraform-provider-routeros/commit/367d5e47e3e9b1aedfa63b6e5fafc0eb440734ba)), closes [#630](https://github.com/terraform-routeros/terraform-provider-routeros/issues/630)

## [1.74.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.73.0...v1.74.0) (2025-01-03)

### Features

* **l2tp:** Add new resource `routeros_interface_l2tp_client` ([f2d3f9c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/f2d3f9c372774c69f6edb9e55df5699a3117390f)), closes [#629](https://github.com/terraform-routeros/terraform-provider-routeros/issues/629)

### Bug Fixes

* use DiffSuppressFunc: AlwaysPresentNotUserProvided ([931752c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/931752c20b9b5caaec92391457150dbc001786c0))

## [1.73.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.72.0...v1.73.0) (2024-12-30)

### Features

* **wifi:** Add new resource `routeros_wifi_security_multi_passphrase` ([4ef710a](https://github.com/terraform-routeros/terraform-provider-routeros/commit/4ef710a25713aa9b5b6faa15eb164f8f9e152205)), closes [#621](https://github.com/terraform-routeros/terraform-provider-routeros/issues/621)
* **wifi:** Add new resources `routeros_interface_w60g`, `routeros_interface_w60g_station` ([746a223](https://github.com/terraform-routeros/terraform-provider-routeros/commit/746a2235ed90b76eab38f0a8f8ef375d96cde5c9)), closes [#618](https://github.com/terraform-routeros/terraform-provider-routeros/issues/618)

### Bug Fixes

* **bridge_filter:** Missing field in interface_bridge_filter ([63474c8](https://github.com/terraform-routeros/terraform-provider-routeros/commit/63474c834b520591602299e13ae0f7c783367dc8)), closes [#620](https://github.com/terraform-routeros/terraform-provider-routeros/issues/620)
* **ip_dhcp_relay:** Field 'dhcp_server_vrf' not found in the schema ([f2f12b0](https://github.com/terraform-routeros/terraform-provider-routeros/commit/f2f12b0603685795097b32aa9c4bb4344e44f200)), closes [#622](https://github.com/terraform-routeros/terraform-provider-routeros/issues/622)
* **wifi:** Using `5ghz-an` for `routeros_wifi_channel` returns status code `400` ([d603682](https://github.com/terraform-routeros/terraform-provider-routeros/commit/d603682702b60e56f079092b0cb98c1f008f38ea)), closes [#619](https://github.com/terraform-routeros/terraform-provider-routeros/issues/619)

## [1.72.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.71.0...v1.72.0) (2024-12-22)

### Features

* **ipv6:** new resource routeros_ipv6_firewall_mangle ([e6a0c1e](https://github.com/terraform-routeros/terraform-provider-routeros/commit/e6a0c1e663f6a6e0ed447e6d2d46167562afe9a0))
* **ipv6:** new resource routeros_ipv6_firewall_nat ([03c2587](https://github.com/terraform-routeros/terraform-provider-routeros/commit/03c2587c8be7583ff122fafeb96edfe6be489d35))
* **pppoe:** Add new resource `routeros_interface_pppoe_server` ([f04afd1](https://github.com/terraform-routeros/terraform-provider-routeros/commit/f04afd1993c22a0010f60d2cd1dbd7150d854f84)), closes [#617](https://github.com/terraform-routeros/terraform-provider-routeros/issues/617)

### Bug Fixes

* **ipv6_dhcp_server_option:** Add Hotspot 2.0 fields ([1d64d8c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/1d64d8c04adf9204bb554da2ec8bec9521203db0)), closes [#605](https://github.com/terraform-routeros/terraform-provider-routeros/issues/605)

## [1.71.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.70.0...v1.71.0) (2024-12-02)

### Features

* Add interface bridge filter ([#608](https://github.com/terraform-routeros/terraform-provider-routeros/issues/608)) ([441f11c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/441f11cc21f0637096f68bc1c22c90afb01dfb08))

### Bug Fixes

* routeros_ipv6_dhcp_client prefix_hint validation issue ([#611](https://github.com/terraform-routeros/terraform-provider-routeros/issues/611)) ([fb51382](https://github.com/terraform-routeros/terraform-provider-routeros/commit/fb51382092de81ad6846c980403a314cc479fbf7)), closes [#609](https://github.com/terraform-routeros/terraform-provider-routeros/issues/609)

## [1.70.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.69.2...v1.70.0) (2024-11-24)

### Features

* **wave2:** Add new resource `routeros_interface_wireless_connect_list` ([10078df](https://github.com/terraform-routeros/terraform-provider-routeros/commit/10078df6c341d20e2d7e94344bafbff224312828)), closes [#605](https://github.com/terraform-routeros/terraform-provider-routeros/issues/605)

## [1.69.2](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.69.1...v1.69.2) (2024-11-21)

### Bug Fixes

* **ds:** warning  Field 'revision' not found in the schema in routeros_system_routerboard datasource ([1b6f86b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/1b6f86b28b5d566dbda32e6f0ed3cf95cacd251c)), closes [#602](https://github.com/terraform-routeros/terraform-provider-routeros/issues/602)

## [1.69.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.69.0...v1.69.1) (2024-11-18)

### Bug Fixes

* **ospf:** Change the “network” attribute ([f057f18](https://github.com/terraform-routeros/terraform-provider-routeros/commit/f057f184608e9de9c08e2f5b773e0ed4f4f740af)), closes [#598](https://github.com/terraform-routeros/terraform-provider-routeros/issues/598)

## [1.69.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.68.0...v1.69.0) (2024-11-14)

### Features

* **ipv6:** Add new resource `routeros_ipv6_settings` ([4410ddc](https://github.com/terraform-routeros/terraform-provider-routeros/commit/4410ddc9941257e9ff58b40d434d7b59b6ea886b)), closes [#596](https://github.com/terraform-routeros/terraform-provider-routeros/issues/596)

## [1.68.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.67.0...v1.68.0) (2024-11-13)

### Features

* **ipv6:** Add new resource `routeros_interface_6to4` ([742e6bd](https://github.com/terraform-routeros/terraform-provider-routeros/commit/742e6bd55fd4682e952bd35a7acece9968951978)), closes [#593](https://github.com/terraform-routeros/terraform-provider-routeros/issues/593)

### Bug Fixes

* **helpers:** Fix PropKeepaliveRw ([32ee5bc](https://github.com/terraform-routeros/terraform-provider-routeros/commit/32ee5bceffdd4c4ed66461ddfc7e469b95068de8))
* **helpers:** Fix the plan was not empty ([31d420f](https://github.com/terraform-routeros/terraform-provider-routeros/commit/31d420f4f60998830bc860ba1e0f38025cd241d1))
* **mangle-connection-state:** typo in `established` value ([#595](https://github.com/terraform-routeros/terraform-provider-routeros/issues/595)) ([19c6c97](https://github.com/terraform-routeros/terraform-provider-routeros/commit/19c6c974a9f03f3848e5662ccb73401a72d0f4cf))

## [1.67.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.66.0...v1.67.0) (2024-11-10)

### Features

* **ds:** Add new datasource `routeros_system_routerboard` ([2f78e94](https://github.com/terraform-routeros/terraform-provider-routeros/commit/2f78e94ceaf4c484376a5909159675371f3da90b)), closes [#588](https://github.com/terraform-routeros/terraform-provider-routeros/issues/588)
* **vxlan:** Add new resource `routeros_interface_vxlan_vteps` ([1e72222](https://github.com/terraform-routeros/terraform-provider-routeros/commit/1e72222b890de8ef8a72d2adad7d46138835a0c8)), closes [#590](https://github.com/terraform-routeros/terraform-provider-routeros/issues/590)
* **vxlan:** Add new resource `routeros_interface_vxlan` ([7ccb49f](https://github.com/terraform-routeros/terraform-provider-routeros/commit/7ccb49f5418b545afda724f933993e94f134324b))

## [1.66.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.65.1...v1.66.0) (2024-10-11)

### Features

* **ipv6:** Add new resource `routeros_ipv6_dhcp_server_option` ([c224bb1](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c224bb192b090ac553cf67aade61e81aab9db93a))
* **ipv6:** Add new resource `routeros_ipv6_dhcp_server` ([23ec941](https://github.com/terraform-routeros/terraform-provider-routeros/commit/23ec9414b9c17a6acf483a602ad741135104b012))
* **ipv6:** Add new resource `routeros_ipv6_pool` ([96d1c48](https://github.com/terraform-routeros/terraform-provider-routeros/commit/96d1c48ed30efe0ff0d36e716bbac84282431e33))
* **ipv6:** New resource `routeros_ipv6_dhcp_server_option_sets` ([b92458b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/b92458bf79cc9e987beb137df85e40d2b76c436b))

## [1.65.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.65.0...v1.65.1) (2024-10-09)

### Bug Fixes

* **ipsec:** Fix `auth_method` attribute validation ([#582](https://github.com/terraform-routeros/terraform-provider-routeros/issues/582)) ([98516b0](https://github.com/terraform-routeros/terraform-provider-routeros/commit/98516b07f1dbf99b9fa444f95b4a04ed61b5dcec)), closes [#581](https://github.com/terraform-routeros/terraform-provider-routeros/issues/581)

## [1.65.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.64.2...v1.65.0) (2024-10-07)

### Features

* Disable warning output on system resources ([c799f29](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c799f299629fd82c3004dd1903487d694aeffbbf))
* **ipsec:** Add new resource `routeros_ip_ipsec_identity` ([afdbadb](https://github.com/terraform-routeros/terraform-provider-routeros/commit/afdbadb7297560dc97d07cbd0abe8d1f7fa0fb9f))
* **ipsec:** Add new resource `routeros_ip_ipsec_key` ([14865b9](https://github.com/terraform-routeros/terraform-provider-routeros/commit/14865b9fa989e79a07a9e46857399cf560208f61))
* **ipsec:** Add new resource `routeros_ip_ipsec_mode_config` ([ca88a77](https://github.com/terraform-routeros/terraform-provider-routeros/commit/ca88a77f14bd5177938d20930da4ccd515e647fa))
* **ipsec:** Add new resource `routeros_ip_ipsec_policy_group` ([d4c0817](https://github.com/terraform-routeros/terraform-provider-routeros/commit/d4c0817f6af31a3b5d1fa766bf9c4c415b43aefd))
* **ipsec:** Add new resource `routeros_ip_ipsec_policy` ([9ba2bf9](https://github.com/terraform-routeros/terraform-provider-routeros/commit/9ba2bf961a0d7dafaf5d778a10f0a2e153f0d666))
* **ipsec:** Add new resource `routeros_ip_ipsec_profile` ([66aa2f8](https://github.com/terraform-routeros/terraform-provider-routeros/commit/66aa2f8c830a4cfe925a315c36114ded9842264d))
* **ipsec:** Add new resource `routeros_ip_ipsec_proposal` ([9fee803](https://github.com/terraform-routeros/terraform-provider-routeros/commit/9fee803c5a19ad244d63ff8f052dc6c9de90c47f))
* **ipsec:** Add new resource `routeros_ip_ipsec_settings` ([7388cae](https://github.com/terraform-routeros/terraform-provider-routeros/commit/7388cae3a5753ef9c0dfbf5c2423497ee9eba838))
* **ipsec:** New resource `routeros_ip_ipsec_peer` ([7600d45](https://github.com/terraform-routeros/terraform-provider-routeros/commit/7600d457e5e4245c9c743f2f28d42194c2a0f0e8))

### Bug Fixes

* Adding fields to skip for rx and tx on resource_interface_ethernet.go ([#573](https://github.com/terraform-routeros/terraform-provider-routeros/issues/573)) ([1a905f5](https://github.com/terraform-routeros/terraform-provider-routeros/commit/1a905f5e26afbd782bbd9f67c18e49abe6937ea1))
* **file:** Field 'last_modified' not found in the schema ([#580](https://github.com/terraform-routeros/terraform-provider-routeros/issues/580)) ([cb4635a](https://github.com/terraform-routeros/terraform-provider-routeros/commit/cb4635a97b50b1e33c82622ee3f3a3defe1e6b69)), closes [#579](https://github.com/terraform-routeros/terraform-provider-routeros/issues/579)
* **ipsec:** Add the lost attributes ([6f61879](https://github.com/terraform-routeros/terraform-provider-routeros/commit/6f61879ef8e84254fbf0a602ec8a09b714bc58be))
* validation for routeros_wifi_security.wps ([#578](https://github.com/terraform-routeros/terraform-provider-routeros/issues/578)) ([770bfe3](https://github.com/terraform-routeros/terraform-provider-routeros/commit/770bfe37c5708227daa3a891581d86f09c9c4b54))
* **wireless:** Delete required parameters ([616049e](https://github.com/terraform-routeros/terraform-provider-routeros/commit/616049e04bd351111c7515e801b3e9e229dc3da8))
* **wireless:** Delete required parameters ([33793fd](https://github.com/terraform-routeros/terraform-provider-routeros/commit/33793fd70aef7580862b577cd6f001cf9d954306))

## [1.64.2](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.64.1...v1.64.2) (2024-09-29)

### Bug Fixes

* Unable to remove routeros_interface_wireless from config ([#571](https://github.com/terraform-routeros/terraform-provider-routeros/issues/571)) ([8990eb0](https://github.com/terraform-routeros/terraform-provider-routeros/commit/8990eb05c63859b0d58be996d7d2a886868ab13a)), closes [#570](https://github.com/terraform-routeros/terraform-provider-routeros/issues/570)

## [1.64.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.64.0...v1.64.1) (2024-09-28)

### Bug Fixes

* **no-release:** Update resource_ipv6_address.go ([#568](https://github.com/terraform-routeros/terraform-provider-routeros/issues/568)) ([587f527](https://github.com/terraform-routeros/terraform-provider-routeros/commit/587f527c532ffabfe404508512ab5b9185f68695))
* Update resource_ip_address.go ([#569](https://github.com/terraform-routeros/terraform-provider-routeros/issues/569)) ([25a6496](https://github.com/terraform-routeros/terraform-provider-routeros/commit/25a64968c0bb8279f599859af371309fcbca1871))

## [1.64.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.63.1...v1.64.0) (2024-09-27)

### Features

* **wireless:** Add new resource `routeros_interface_wireless_access_list` ([cd82592](https://github.com/terraform-routeros/terraform-provider-routeros/commit/cd825923390b489e41463b71e6ea253286f28c25))
* **wireless:** Add new resource `routeros_interface_wireless_security_profiles` ([ef40fd2](https://github.com/terraform-routeros/terraform-provider-routeros/commit/ef40fd25f448c3ae1d92d2c2a60fcdde782f5df4))
* **wireless:** Add new resource `routeros_interface_wireless` ([15c2650](https://github.com/terraform-routeros/terraform-provider-routeros/commit/15c265088c024a5b770fda1990ea3713c724d253))

### Bug Fixes

* **serialize:** Fix `PropTransformSet` ([8baebae](https://github.com/terraform-routeros/terraform-provider-routeros/commit/8baebae070e047a3dad3f86aa72cf502f053d781))
* **serialize:** Fix the transformation of attribute names. ([9796820](https://github.com/terraform-routeros/terraform-provider-routeros/commit/9796820aa413ad6f45731b613a1cfa88fc124e0a))
* **tool_sniffer:** Add resource state control ([eb53e45](https://github.com/terraform-routeros/terraform-provider-routeros/commit/eb53e456ffce679464bb9023df59056663b9c6e9))
* **wireless_security_profile:** Add `Sensitive` flag to attributes ([909b4c7](https://github.com/terraform-routeros/terraform-provider-routeros/commit/909b4c792e169eec5c60619156be8bd10dfab7df))
* **wireless:** Add missing field ([c112740](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c112740a660362528f9d53037e97e59c7138441f))

## [1.63.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.63.0...v1.63.1) (2024-09-26)

### Features

* **no-release:** Add QR code generation for WiFi ([#564](https://github.com/terraform-routeros/terraform-provider-routeros/issues/564)) ([9c39ae2](https://github.com/terraform-routeros/terraform-provider-routeros/commit/9c39ae2b52e62dfc7b3451887ee726a137b1c64c))

### Bug Fixes

* Missing fields in `routeros_system_user ` (introduced in 7.16) ([3ae2e10](https://github.com/terraform-routeros/terraform-provider-routeros/commit/3ae2e1030a7e30e935da4cdc316028c2abd3c91b)), closes [#560](https://github.com/terraform-routeros/terraform-provider-routeros/issues/560)
* **no-release:** Add field introduced in 7.16 `routeros_ip_address` ([de72d8e](https://github.com/terraform-routeros/terraform-provider-routeros/commit/de72d8e6c421dc4c4dee36c0a45d207a8d232c9c))
* **no-release:** Update `datasource_ipv6_addresses.go` ROS 7.16 ([0c0306b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/0c0306b975c6be0314ea773b6ccc6f4acbfbe04d))
* **no-release:** Update `resource_system_logging.go` ROS 7.16 ([884addc](https://github.com/terraform-routeros/terraform-provider-routeros/commit/884addca655d60e91b74bd9cc507bb17cc55e6ca))

## [1.63.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.62.0...v1.63.0) (2024-09-24)


### Features

* Add new resource `routeros_tool_sniffer` ([f046966](https://github.com/terraform-routeros/terraform-provider-routeros/commit/f0469663fe7ea395825dc92c6a246e09dcd0f81c))
* **hotspot:** Add new resource `routeros_ip_hotspot_ip_binding` ([f2e27b4](https://github.com/terraform-routeros/terraform-provider-routeros/commit/f2e27b4732f863400c6f6c7f8341315019623f47))
* **hotspot:** Add new resource `routeros_ip_hotspot_profile` ([06b974b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/06b974bdfbd6508a3f32a6b52456f0c8a6ba10b0))
* **hotspot:** Add new resource `routeros_ip_hotspot_service_port` ([153bf68](https://github.com/terraform-routeros/terraform-provider-routeros/commit/153bf68723a1def279431593ed5f5cc2bf2f1ddc))
* **hotspot:** Add new resource `routeros_ip_hotspot_user_profile` ([4de2db9](https://github.com/terraform-routeros/terraform-provider-routeros/commit/4de2db943c82de89e2081b8b32ffed8621f42ab9))
* **hotspot:** Add new resource `routeros_ip_hotspot_user` ([b897532](https://github.com/terraform-routeros/terraform-provider-routeros/commit/b897532232c12245b4c92f27ca129ebe8f6c8d31))
* **hotspot:** Add new resource `routeros_ip_hotspot_walled_garden_ip` ([92778ff](https://github.com/terraform-routeros/terraform-provider-routeros/commit/92778ff184124ce8d2d7dc0dfc266b29b6f306ef))
* **hotspot:** Add new resource `routeros_ip_hotspot_walled_garden` ([9c111ee](https://github.com/terraform-routeros/terraform-provider-routeros/commit/9c111eeefa0ce90e0bc2f02c9c2d9a4794487cbe))
* **hotspot:** Add new resource `routeros_ip_hotspot` ([1da8f3d](https://github.com/terraform-routeros/terraform-provider-routeros/commit/1da8f3d755ec0a35836b67037d57e40d27d3453f))


### Bug Fixes

* **dns_adlist:** Change an invalid resource name. ([e77bcbf](https://github.com/terraform-routeros/terraform-provider-routeros/commit/e77bcbf6f3bccfc3271269a4ad1fbff00038cfaf)), closes [#554](https://github.com/terraform-routeros/terraform-provider-routeros/issues/554)

## [1.62.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.61.2...v1.62.0) (2024-09-19)


### Features

* **resource_dns_adlist:** Add dns ad list support ([b1ca164](https://github.com/terraform-routeros/terraform-provider-routeros/commit/b1ca164c8e1b2b5f6e9ecca90abe62f84c5a488c)), closes [#554](https://github.com/terraform-routeros/terraform-provider-routeros/issues/554)

## [1.61.2](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.61.1...v1.61.2) (2024-09-02)


### Bug Fixes

* Add a validator for map name keys. ([059de30](https://github.com/terraform-routeros/terraform-provider-routeros/commit/059de305bcc829fb9be16c49c9903049f074cb13)), closes [#552](https://github.com/terraform-routeros/terraform-provider-routeros/issues/552)
* **data.routeros_interfaces:** Fix the schema ([f9489a2](https://github.com/terraform-routeros/terraform-provider-routeros/commit/f9489a23148c4bb96a1b8db76cc409a4a9bda00a)), closes [#550](https://github.com/terraform-routeros/terraform-provider-routeros/issues/550)
* **routeros_capsman_provisioning :** Change attributes type ([b9967d9](https://github.com/terraform-routeros/terraform-provider-routeros/commit/b9967d9c65f20da871cd6bc60597b49bd9d99d14)), closes [#551](https://github.com/terraform-routeros/terraform-provider-routeros/issues/551) [#551](https://github.com/terraform-routeros/terraform-provider-routeros/issues/551)
* **system_user_group:** Fix `policy` validator ([6a0a0bd](https://github.com/terraform-routeros/terraform-provider-routeros/commit/6a0a0bdd370680b0ac19172ff40bc555a08c82cc))

## [1.61.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.61.0...v1.61.1) (2024-08-27)


### Bug Fixes

* **routeros_system_user_group:** Fix change detection in sets with `SetUnset` values ([#547](https://github.com/terraform-routeros/terraform-provider-routeros/issues/547)) ([d51c4c2](https://github.com/terraform-routeros/terraform-provider-routeros/commit/d51c4c207e9f5df3979c0b090a34f24ad713c062)), closes [#544](https://github.com/terraform-routeros/terraform-provider-routeros/issues/544)

## [1.61.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.60.0...v1.61.0) (2024-08-23)


### Features

* Add `class_id` property support to the `routeros_ip_dhcp_server_lease` resource ([90033af](https://github.com/terraform-routeros/terraform-provider-routeros/commit/90033afb96247b4f9f70ea5974259cdcc16d9a08))
* Add `discover_interval` property support to the `routeros_ip_neighbor_discovery_settings` resource ([8233ace](https://github.com/terraform-routeros/terraform-provider-routeros/commit/8233ace372ea9dd9bbb0b9ad83dfbaf58c27a912))
* Add `forward_reserved_addresses` property support to the `routeros_interface_bridge` resource ([600e2af](https://github.com/terraform-routeros/terraform-provider-routeros/commit/600e2af88f0a8e6ed9c4fe0e8e3c0a73a7359f0b))
* Add `lldp_vlan_info` property support to the `routeros_ip_neighbor_discovery_settings` resource ([c2b07af](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c2b07aff724758326f5551aa1d7efa87b72d16fa))
* Add `max_learned_entries` property support to the `routeros_interface_bridge` resource ([a8b4191](https://github.com/terraform-routeros/terraform-provider-routeros/commit/a8b4191e67ad2e399f18729352244898caebdbf3))
* Add `max_sessions` property support to the `routeros_ip_service` resource ([9007755](https://github.com/terraform-routeros/terraform-provider-routeros/commit/9007755b50236cb8676e191c9af4e6db8629f976))
* Add `mdns_repeat_ifaces` property support to the `routeros_ip_dns` resource ([fb71ff7](https://github.com/terraform-routeros/terraform-provider-routeros/commit/fb71ff71ad7392088f4ee21434e9b0fc833ed252))
* Add `slave_name_format` property support to the `routeros_wifi_provisioning` resource ([2ad0de6](https://github.com/terraform-routeros/terraform-provider-routeros/commit/2ad0de6ac0e10f431000022badec0c6595c8938c))
* Add the `comment` property support to the DHCP resources ([0d326e9](https://github.com/terraform-routeros/terraform-provider-routeros/commit/0d326e93ea28e4f7bf2d71a0399a116d759033e0))


### Bug Fixes

* Remove the default value for the `radio_mac` property in the `routeros_wifi_provisioning` resource ([a35d307](https://github.com/terraform-routeros/terraform-provider-routeros/commit/a35d307c659d973c5a7ab0e48f70a38d0e70d17e))
* **routeros_system_resource:** Add `bad_blocks` attribute to the ignored ones ([7b03141](https://github.com/terraform-routeros/terraform-provider-routeros/commit/7b03141f5fbbcbf56301149610dea93d1debdd82)), closes [#541](https://github.com/terraform-routeros/terraform-provider-routeros/issues/541)
* supress hw offload writable ([6c358eb](https://github.com/terraform-routeros/terraform-provider-routeros/commit/6c358eba75de36baf5653f79da653cd10ab26982)), closes [#540](https://github.com/terraform-routeros/terraform-provider-routeros/issues/540)

## [1.60.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.59.4...v1.60.0) (2024-08-19)


### Features

* Add the `routeros_system_led_settings` resource to manage the LED settings ([82434f8](https://github.com/terraform-routeros/terraform-provider-routeros/commit/82434f8c3d7f266dbd6624860d23019f29907975))
* Add the `routeros_system_led` resource to manage LEDs ([5131156](https://github.com/terraform-routeros/terraform-provider-routeros/commit/5131156a03608b531813cb7f340a1e5201d56187))
* Add the `routeros_system_routerboard_button_mode` resource to manage the mode button ([243dd9d](https://github.com/terraform-routeros/terraform-provider-routeros/commit/243dd9d0686643b1e02ba15699897228cc08fa7f))
* Add the `routeros_system_routerboard_button_reset` resource to manage the reset button ([358f640](https://github.com/terraform-routeros/terraform-provider-routeros/commit/358f640dd1f246c8a67af35fc5f1bdd01a8d7230))
* Add the `routeros_system_routerboard_button_wps` resource to manage the WPS button ([85db3b5](https://github.com/terraform-routeros/terraform-provider-routeros/commit/85db3b566a8641ac0256344e554a79ddb2fb39d0))
* Add the `routeros_system_routerboard_settings` resource to manage the RouterBOARD settings ([39a7e39](https://github.com/terraform-routeros/terraform-provider-routeros/commit/39a7e3957b46e47e4fd0c83da252eb7039c84f34))
* Add the `routeros_system_routerboard_usb` resource to manage the USB port ([4251b6a](https://github.com/terraform-routeros/terraform-provider-routeros/commit/4251b6a6552bd8a07edebab046f5f97a0d85300a))

## [1.59.4](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.59.3...v1.59.4) (2024-08-13)


### Bug Fixes

* **datasources:** Datasource int overflow ([#507](https://github.com/terraform-routeros/terraform-provider-routeros/issues/507)) ([aea6028](https://github.com/terraform-routeros/terraform-provider-routeros/commit/aea60289833ae74e15740447d36020d4485f72b2))

## [1.59.3](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.59.2...v1.59.3) (2024-08-12)


### Bug Fixes

* Add missing attributes, add fields to ignore. Fix wrong `new_dst_ports` type ([c570002](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c570002b40171054b85b62a1e59b2dc907791100)), closes [#538](https://github.com/terraform-routeros/terraform-provider-routeros/issues/538)
* **netwatch:** Add `http_codes` attribute to skip fields. ([e7d0356](https://github.com/terraform-routeros/terraform-provider-routeros/commit/e7d03563143c4a70e7052cb8652513f375e4bfb3))

## [1.59.2](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.59.1...v1.59.2) (2024-08-07)


### Bug Fixes

* Can not set rtt parameters in `routeros_tool_netwatch` ([afa971e](https://github.com/terraform-routeros/terraform-provider-routeros/commit/afa971e337f6141c4dfa717c791807a52ffc0692)), closes [#535](https://github.com/terraform-routeros/terraform-provider-routeros/issues/535)

## [1.59.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.59.0...v1.59.1) (2024-08-07)


### Bug Fixes

* **bridge_port:** Fix the `priority` attribute type. ([4f342fb](https://github.com/terraform-routeros/terraform-provider-routeros/commit/4f342fb0fcedce97f0dbff806f0c60a6ed072b8b)), closes [#528](https://github.com/terraform-routeros/terraform-provider-routeros/issues/528)
* **firewall_raw:** "no track" action in routeros_ip_firewall_raw needs tweaking ([9d46a55](https://github.com/terraform-routeros/terraform-provider-routeros/commit/9d46a5503163b60534d63f414ddfd1b1a50ea631)), closes [#529](https://github.com/terraform-routeros/terraform-provider-routeros/issues/529)
* **wireguard_peer:** Need new filed 'is-responder' in resource 'routeros_interface_wireguard_peer' ([a31a394](https://github.com/terraform-routeros/terraform-provider-routeros/commit/a31a394e3abd8bcab3af06d6ab35d4b4f0abc89a)), closes [#530](https://github.com/terraform-routeros/terraform-provider-routeros/issues/530)

## [1.59.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.58.2...v1.59.0) (2024-08-05)


### Features

* Add `routeros_routing_rule` resource ([a263193](https://github.com/terraform-routeros/terraform-provider-routeros/commit/a26319308ae96b41fd0ffe291fb62073459378f7)), closes [#524](https://github.com/terraform-routeros/terraform-provider-routeros/issues/524)
* Add `routeros_tool_netwatch` resource ([2150241](https://github.com/terraform-routeros/terraform-provider-routeros/commit/215024137033233ab13a22ae731ef8a72f4a3612)), closes [#487](https://github.com/terraform-routeros/terraform-provider-routeros/issues/487)

## [1.58.2](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.58.1...v1.58.2) (2024-08-04)


### Bug Fixes

* **interface_lte:** Add missing attributes ([f67e8d9](https://github.com/terraform-routeros/terraform-provider-routeros/commit/f67e8d90242b0b1e0f9c630cf0ffd37a819bd049)), closes [#522](https://github.com/terraform-routeros/terraform-provider-routeros/issues/522)
* **ip_firewall:** Deleting routeros_ip_firewall_filter.in_interface tries to PATCH ([2189054](https://github.com/terraform-routeros/terraform-provider-routeros/commit/21890540901501e7f8da61eb23a452ad52791f44)), closes [#521](https://github.com/terraform-routeros/terraform-provider-routeros/issues/521)
* **ipv4_nat:** Need new filed 'randomise_ports' in action 'endpoint-independent-nat' ([51e161d](https://github.com/terraform-routeros/terraform-provider-routeros/commit/51e161d5b090762fed7bd6f638d36f9d31564ddc)), closes [#520](https://github.com/terraform-routeros/terraform-provider-routeros/issues/520)

## [1.58.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.58.0...v1.58.1) (2024-08-02)


### Bug Fixes

* resource_system_logging missing topics and excluding Fixes [#518](https://github.com/terraform-routeros/terraform-provider-routeros/issues/518) ([2805dc3](https://github.com/terraform-routeros/terraform-provider-routeros/commit/2805dc35453f8b8051bb9b612814d5fef34a31df))
* routeros_system_logging_action and default settings ([1a5d02c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/1a5d02ce5a8b27bdb97ba38f241db24627621882)), closes [#517](https://github.com/terraform-routeros/terraform-provider-routeros/issues/517)

## [1.58.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.57.2...v1.58.0) (2024-07-31)


### Features

* **lte:** Add LTE resources ([fcaf349](https://github.com/terraform-routeros/terraform-provider-routeros/commit/fcaf3495a50f3cabed77c240de9604d4d5347b3e)), closes [#464](https://github.com/terraform-routeros/terraform-provider-routeros/issues/464)


### Bug Fixes

* **ethernet:** Schema Error on SFP Ports ([01e4c11](https://github.com/terraform-routeros/terraform-provider-routeros/commit/01e4c119d86ade3cfaf040e3deb68749f14282b5)), closes [#514](https://github.com/terraform-routeros/terraform-provider-routeros/issues/514)
* **firewall_nat:** add NAT firewall action "endpoint-independent-nat" ([d55b30d](https://github.com/terraform-routeros/terraform-provider-routeros/commit/d55b30d07ef8f9c2d7c3b53088c8224e819907d9)), closes [#516](https://github.com/terraform-routeros/terraform-provider-routeros/issues/516)
* **system_logging:** Bugfix in routeros_system_logging ([aa1d376](https://github.com/terraform-routeros/terraform-provider-routeros/commit/aa1d3762000006aac00d13a7ae74ee5330c0245f)), closes [#515](https://github.com/terraform-routeros/terraform-provider-routeros/issues/515)

## [1.57.2](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.57.1...v1.57.2) (2024-07-30)


### Bug Fixes

* **certificate:** Certificate import ambiguous value of file-name ([01f4294](https://github.com/terraform-routeros/terraform-provider-routeros/commit/01f4294a2898ecdceb4772db048dd620fa9a221e)), closes [#511](https://github.com/terraform-routeros/terraform-provider-routeros/issues/511)

## [1.57.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.57.0...v1.57.1) (2024-07-30)


### Bug Fixes

* **ospf_interface_template:** RouterOS 7.x & OSPF Interface Template Auth Key ([995ba46](https://github.com/terraform-routeros/terraform-provider-routeros/commit/995ba46e8d8f8fc11c9d47a300f36879876c285f)), closes [#510](https://github.com/terraform-routeros/terraform-provider-routeros/issues/510)

## [1.57.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.56.0...v1.57.0) (2024-07-23)


### Features

* Update the `routeros_ovpn_server` resource to support multiple values ([668ef09](https://github.com/terraform-routeros/terraform-provider-routeros/commit/668ef0986404bea864150b64509b86f43e5b4494))


### Bug Fixes

* **ipv6_neighbor_discovery:** Change the schema attributes ([9688bab](https://github.com/terraform-routeros/terraform-provider-routeros/commit/9688babe485e51b2acc981b6e8a8bb8edd26e98a)), closes [#509](https://github.com/terraform-routeros/terraform-provider-routeros/issues/509)
* Update the `routeros_ovpn_server` resource to handle default values correctly ([f377a26](https://github.com/terraform-routeros/terraform-provider-routeros/commit/f377a2615219baed70ffc779f9be0fe022e42712))

## [1.56.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.55.0...v1.56.0) (2024-07-04)


### Features

* Add `enable_ipv6_accounting` introduced in 7.15 to the `routeros_ppp_aaa` resource ([4c792c7](https://github.com/terraform-routeros/terraform-provider-routeros/commit/4c792c74a4d5e5de43fc5c62176ea6f74925336c))
* Add `require_message_auth` introduced in 7.15 to the `routeros_radius` resource ([6946d95](https://github.com/terraform-routeros/terraform-provider-routeros/commit/6946d95654b504dbc214d046dbab0723dbdb4e0d))
* Add `require_message_auth` introduced in 7.15 to the `routeros_user_manager_settings` resource ([91b41b7](https://github.com/terraform-routeros/terraform-provider-routeros/commit/91b41b7b3c184ec1f0c2cede4e61fadc437171a2))
* Add `reselect_interval` introduced in 7.15 to the `routeros_wifi_channel` resource ([77186c0](https://github.com/terraform-routeros/terraform-provider-routeros/commit/77186c0fbc478c2e8c4a06bc1b5e330e5db402ac))
* Add `sfp_ignore_rx_los` introduced in 7.15 to the `routeros_interface_ethernet` resource ([a361715](https://github.com/terraform-routeros/terraform-provider-routeros/commit/a36171577d57a5af9050cf8e57639f962c5f4ae8))
* Add current CAPsMAN identity computed properties introduced in 7.15 to the `routeros_wifi_cap` resource ([f0fae7b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/f0fae7baf1771b6f65665269794bc68a25b40e23))


### Bug Fixes

* Fix the `AlwaysPresentNotUserProvided` helper to ignore stored empty values as RouterOS started returning such in 7.15 ([c22e017](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c22e017534a6024a35d530d8da689a69ce07f360))

## [1.55.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.54.3...v1.55.0) (2024-07-02)


### Features

* Add state migrator helper to convert scalar values to lists ([858ecab](https://github.com/terraform-routeros/terraform-provider-routeros/commit/858ecab2b52c8933051c2ae992d272969b90c6be))
* Update properties in `routeros_interface_dot1x_client` and `routeros_interface_dot1x_server` to support multiple values ([66ab1d2](https://github.com/terraform-routeros/terraform-provider-routeros/commit/66ab1d2cec80d8c677190315d258b47ca9fe50fa))
* Update properties in `routeros_ip_dhcp_server_network` to support multiple values ([bc1cf68](https://github.com/terraform-routeros/terraform-provider-routeros/commit/bc1cf68b5f3126f0f19bd3f4b4288cc269f25f67))
* Update the `servers` property in `routeros_dns` to support multiple values ([ea25f00](https://github.com/terraform-routeros/terraform-provider-routeros/commit/ea25f0088d2da7dfaa001fab0b06c0bc67bbc847))
* Update the `service` property in `routeros_radius` to support multiple values ([a1becca](https://github.com/terraform-routeros/terraform-provider-routeros/commit/a1beccacd612960abb27b4c66c4941e0e3f0cf4c))
* Update the `vlan_ids` property in `routeros_interface_bridge_vlan` to support multiple values ([3ec3d34](https://github.com/terraform-routeros/terraform-provider-routeros/commit/3ec3d343d9ed0bf501624fae89aae5840da8fa8e))
* Update the frequency properties in `routeros_capsman_channel` to support multiple values ([14a6e4e](https://github.com/terraform-routeros/terraform-provider-routeros/commit/14a6e4e45a91be4f4811f97a7696c25460e1313b))


### Bug Fixes

* Add state migrator to `routeros_snmp_community` to fix backward compatibility ([27c8588](https://github.com/terraform-routeros/terraform-provider-routeros/commit/27c858806bdf9f79bf96a4cd5e85746abc2b2e99))
* Fix `tagged` and `untagged` properties in `routeros_interface_bridge_vlan` to ignore values order ([eb8ff28](https://github.com/terraform-routeros/terraform-provider-routeros/commit/eb8ff28b6c125f20c45ebb783ed248a28f72b935))
* Fix `topics` property type in `routeros_system_logging` to ignore values order ([0e3c29f](https://github.com/terraform-routeros/terraform-provider-routeros/commit/0e3c29f62f587db7b340fee8299c6ec0a3622898))

## [1.54.3](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.54.2...v1.54.3) (2024-06-27)


### Features

* **no-release:** Added ipv6 filter data ([#496](https://github.com/terraform-routeros/terraform-provider-routeros/issues/496)) ([6d45e88](https://github.com/terraform-routeros/terraform-provider-routeros/commit/6d45e88d0af4e99fd552754835d865a034bb54ac))
* **no-release:** Support Multiple VLAN Registration protocol (MVRP). ([#497](https://github.com/terraform-routeros/terraform-provider-routeros/issues/497)) ([0dc994a](https://github.com/terraform-routeros/terraform-provider-routeros/commit/0dc994aed90ed6453dbe422b0ede093b1fae08c7)), closes [#492](https://github.com/terraform-routeros/terraform-provider-routeros/issues/492) [#493](https://github.com/terraform-routeros/terraform-provider-routeros/issues/493)


### Bug Fixes

* Field 'vrf' not found in the schema (introduced in 7.15) ([563401b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/563401bc8c8b8b980afdbd2ad36c424ad8134ebb)), closes [#490](https://github.com/terraform-routeros/terraform-provider-routeros/issues/490)
* **no-release:** Allow a set of `addresses` ([#498](https://github.com/terraform-routeros/terraform-provider-routeros/issues/498)) ([bcf417f](https://github.com/terraform-routeros/terraform-provider-routeros/commit/bcf417f491090bad60cb4f2a9fe313c146259d19)), closes [#495](https://github.com/terraform-routeros/terraform-provider-routeros/issues/495)
* **no-release:** nil resources ([#486](https://github.com/terraform-routeros/terraform-provider-routeros/issues/486)) ([8571dea](https://github.com/terraform-routeros/terraform-provider-routeros/commit/8571dea493a5a22d167c083e65e744f97a50c05b))
* **routeros_interface_wireguard_peer:** Field 'name' not found in the schema (introduced in 7.15) ([9fb13ad](https://github.com/terraform-routeros/terraform-provider-routeros/commit/9fb13ad7523be815ae41cd5b35c5d7e889e02a9e)), closes [#494](https://github.com/terraform-routeros/terraform-provider-routeros/issues/494)
* **routeros_ip_neighbor_discovery_settings:** Multiple fields not found in schema (introduced in 7.15) ([7f44443](https://github.com/terraform-routeros/terraform-provider-routeros/commit/7f44443784cfe5b4372c7af7aee1da94acc0d1c1)), closes [#491](https://github.com/terraform-routeros/terraform-provider-routeros/issues/491)

## [1.54.2](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.54.1...v1.54.2) (2024-06-04)


### Bug Fixes

* **fw-mangle:** Fix `dst_address_list` validation ([0eb25c9](https://github.com/terraform-routeros/terraform-provider-routeros/commit/0eb25c973c2022704a1f85670f125fb5c772388b)), closes [#480](https://github.com/terraform-routeros/terraform-provider-routeros/issues/480)

## [1.54.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.54.0...v1.54.1) (2024-05-30)


### Bug Fixes

* **vrrp:** Add `group-authority` attribute handling to the `group-master` replacement ([58cf139](https://github.com/terraform-routeros/terraform-provider-routeros/commit/58cf139015490181973170d97d1e3931919b1af0)), closes [#446](https://github.com/terraform-routeros/terraform-provider-routeros/issues/446)

## [1.54.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.53.0...v1.54.0) (2024-05-29)


### Features

* Add bandwidth server resource ([#475](https://github.com/terraform-routeros/terraform-provider-routeros/issues/475)) ([d98ce0f](https://github.com/terraform-routeros/terraform-provider-routeros/commit/d98ce0f3aeb918ca02cbfc42eef6b9ba98ef7382)), closes [#474](https://github.com/terraform-routeros/terraform-provider-routeros/issues/474)

## [1.53.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.52.1...v1.53.0) (2024-05-29)


### Features

* **logging-action:** Support for logging actions setup ([f8b9824](https://github.com/terraform-routeros/terraform-provider-routeros/commit/f8b9824a1f00ee456ab3a87793900922942daf42)), closes [#477](https://github.com/terraform-routeros/terraform-provider-routeros/issues/477)


### Bug Fixes

* **certificate-scep-server:** Rename the resource from "routeros_certificate_scep_server" to "routeros_system_certificate_scep_server" ([a9a8138](https://github.com/terraform-routeros/terraform-provider-routeros/commit/a9a81385f2280fa1485d142b7c1e1d9dde541aff)), closes [#473](https://github.com/terraform-routeros/terraform-provider-routeros/issues/473)

## [1.52.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.52.0...v1.52.1) (2024-05-28)


### Bug Fixes

* **firewall-raw:** Fix resource name ([e956f9f](https://github.com/terraform-routeros/terraform-provider-routeros/commit/e956f9ff5d72478f65e4db3e86808f689d0b3a40))

## [1.52.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.51.0...v1.52.0) (2024-05-28)


### Features

* **firewall/raw:** Add new resource ([90eb2fa](https://github.com/terraform-routeros/terraform-provider-routeros/commit/90eb2fa762a92e61bdb408095f7c2ef5a1c03e8e)), closes [#462](https://github.com/terraform-routeros/terraform-provider-routeros/issues/462)


### Bug Fixes

* **dhcp-server:** Remove default values ([#470](https://github.com/terraform-routeros/terraform-provider-routeros/issues/470)) ([884e464](https://github.com/terraform-routeros/terraform-provider-routeros/commit/884e464d7f16f016b99c12371c2cbfca84a149fb)), closes [#466](https://github.com/terraform-routeros/terraform-provider-routeros/issues/466)

## [1.51.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.50.0...v1.51.0) (2024-05-21)


### Features

* **x509:** Datasource for PEM data normalization and common_name extraction ([5f29176](https://github.com/terraform-routeros/terraform-provider-routeros/commit/5f29176d8109379bea87eeb65e8b49cbbc0ceffb))
* **x509:** Import certificates ([5a3bf8e](https://github.com/terraform-routeros/terraform-provider-routeros/commit/5a3bf8ed177e984a7b52322bd70a25431bfb42cd)), closes [#448](https://github.com/terraform-routeros/terraform-provider-routeros/issues/448)

## [1.50.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.49.0...v1.50.0) (2024-05-17)


### Features

* **ovpn:** Add routeros_interface_ovpn_client ([85fd6be](https://github.com/terraform-routeros/terraform-provider-routeros/commit/85fd6be76bfb5a474f419ff226a969a40bc90c92)), closes [#452](https://github.com/terraform-routeros/terraform-provider-routeros/issues/452)

## [1.49.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.48.3...v1.49.0) (2024-05-17)


### Features

* **clock:** Add routeros_system_clock ([e7b3131](https://github.com/terraform-routeros/terraform-provider-routeros/commit/e7b3131606bb1fb6e957c3e4ed68f352f674fa23)), closes [#453](https://github.com/terraform-routeros/terraform-provider-routeros/issues/453)


### Bug Fixes

* **vrf:** Change import method ([915df28](https://github.com/terraform-routeros/terraform-provider-routeros/commit/915df28f7489e35b97c401f1ff4b8fbe1a223826))
* Warnings ([7fe815b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/7fe815b91311a4b62ca0f42940b8cbdca938fbea))

## [1.48.3](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.48.2...v1.48.3) (2024-05-14)


### Bug Fixes

* Add comment to routeros_wifi resource ([#455](https://github.com/terraform-routeros/terraform-provider-routeros/issues/455)) ([5a2782c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/5a2782c30e01ce2e7fa17944058a68eed03e9a2b))

## [1.48.2](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.48.1...v1.48.2) (2024-05-13)


### Bug Fixes

* **veth:** Remove deprecated options ([8565c5b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/8565c5b5325c5b6fd61bcf8a2e76aa53e586f4fa))

## [1.48.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.48.0...v1.48.1) (2024-05-09)


### Bug Fixes

* **dns-record:** resource "routeros_ip_dns_record" keeps updating ([a755ab0](https://github.com/terraform-routeros/terraform-provider-routeros/commit/a755ab090746e1456b1bb1b4060f240d4420de5e)), closes [#445](https://github.com/terraform-routeros/terraform-provider-routeros/issues/445)
* **TimeEquall:** Crash when using store_leases_disk in routeros_ip_dhcp_server_config ([ba8c5a9](https://github.com/terraform-routeros/terraform-provider-routeros/commit/ba8c5a92b31e25a134d369e400b2a883e774d692)), closes [#447](https://github.com/terraform-routeros/terraform-provider-routeros/issues/447)

## [1.48.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.47.0...v1.48.0) (2024-05-07)


### Features

* **vrf:** Added routeros_ip_vrf resource ([#443](https://github.com/terraform-routeros/terraform-provider-routeros/issues/443)) ([a091b7d](https://github.com/terraform-routeros/terraform-provider-routeros/commit/a091b7da83aa9a70d04e9c50c8e81c2b6286e8d3))

## [1.47.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.46.3...v1.47.0) (2024-05-04)


### Features

* add ability to sign certificates with scep ([1dce5af](https://github.com/terraform-routeros/terraform-provider-routeros/commit/1dce5af9a010463974df011e8d530a792e29f8f2))


### Bug Fixes

* add challenge_password parameter for system_certificate resource ([d933589](https://github.com/terraform-routeros/terraform-provider-routeros/commit/d933589a186f86afad0ba609c05101ce26111149))
* fix changing sign data in routeros_system_certificate resource ([83848f9](https://github.com/terraform-routeros/terraform-provider-routeros/commit/83848f9dac2247c8b60ace492f62d448b85950cb))

## [1.46.3](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.46.2...v1.46.3) (2024-04-27)


### Bug Fixes

* properly unset firewall filter rule `protocol` field when removed ([#435](https://github.com/terraform-routeros/terraform-provider-routeros/issues/435)) ([03a017d](https://github.com/terraform-routeros/terraform-provider-routeros/commit/03a017d40e59f7ba94b6ad1e8b0f5f3236f28f9b))

## [1.46.2](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.46.1...v1.46.2) (2024-04-26)


### Bug Fixes

* **bridge_port:** [Backward compatibility] routeros_interface_bridge_port  ([#436](https://github.com/terraform-routeros/terraform-provider-routeros/issues/436)) ([ad64040](https://github.com/terraform-routeros/terraform-provider-routeros/commit/ad64040358e5da70e326ab70d353008f263eb7fc)), closes [#419](https://github.com/terraform-routeros/terraform-provider-routeros/issues/419) [#419](https://github.com/terraform-routeros/terraform-provider-routeros/issues/419)

## [1.46.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.46.0...v1.46.1) (2024-04-21)


### Bug Fixes

* **nat:** [Backward compatibility] resource "routeros_ip_firewall_nat" ([ee8f992](https://github.com/terraform-routeros/terraform-provider-routeros/commit/ee8f992098efb9bfdc636b81a4912b302046c839)), closes [#431](https://github.com/terraform-routeros/terraform-provider-routeros/issues/431)
* **wg_peer:** Invalid syntax for 'client_keepalive' field ([df24de2](https://github.com/terraform-routeros/terraform-provider-routeros/commit/df24de28b406a1e431056266f6d5b429447d9f62)), closes [#432](https://github.com/terraform-routeros/terraform-provider-routeros/issues/432)

## [1.46.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.45.0...v1.46.0) (2024-04-16)


### Features

* add routeros_certificate_scep_server resource ([#420](https://github.com/terraform-routeros/terraform-provider-routeros/issues/420)) ([b80b52d](https://github.com/terraform-routeros/terraform-provider-routeros/commit/b80b52d9ef5f8ce8d4b1396092ba1dc816765489))


### Bug Fixes

* **no-release:** [Backward compatibility] routeros_interface_bridge NOT WORKING as expected ([dd46e95](https://github.com/terraform-routeros/terraform-provider-routeros/commit/dd46e95ac82b18d3ff2f7ef5a2c1cba30dc6f2f1)), closes [#417](https://github.com/terraform-routeros/terraform-provider-routeros/issues/417)
* **no-release:** [Backward compatibility] routeros_interface_bridge_port ([dca44bc](https://github.com/terraform-routeros/terraform-provider-routeros/commit/dca44bc1c23246fc63d2310f8f2a7d9f15ec5519)), closes [#419](https://github.com/terraform-routeros/terraform-provider-routeros/issues/419)
* **no-release:** [Backward compatibility] routeros_ip_firewall_filter NOT WORKING AS EXPECTED ([6cc2072](https://github.com/terraform-routeros/terraform-provider-routeros/commit/6cc2072110ca5d67501a65ce5cd69cbb25e4fe12)), closes [#418](https://github.com/terraform-routeros/terraform-provider-routeros/issues/418)
* **no-release:** Field 'tx_carrier_sense_error' not found in the schema ([c3d2eb2](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c3d2eb2343e6593f673d57e2bbe80bd32fc863a9)), closes [#416](https://github.com/terraform-routeros/terraform-provider-routeros/issues/416)
* **no-release:** Fix comparison of time & hex not provided by user ([4f85ccf](https://github.com/terraform-routeros/terraform-provider-routeros/commit/4f85ccf3303e6b91e6c0aee6dc0b4602d04604a3))

## [1.45.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.44.3...v1.45.0) (2024-04-09)


### Features

* **dhcp-relay:** Add DHCP Relay support ([6eb5901](https://github.com/terraform-routeros/terraform-provider-routeros/commit/6eb590183e2c67dc5f797bbfbe545d502f39a04c)), closes [#413](https://github.com/terraform-routeros/terraform-provider-routeros/issues/413)
* **upnp:** Add UPNP & UPNP Interfaces ([8fd3da6](https://github.com/terraform-routeros/terraform-provider-routeros/commit/8fd3da66a671e1e3e6e62a38749fa0b58f3c1595)), closes [#412](https://github.com/terraform-routeros/terraform-provider-routeros/issues/412)


### Bug Fixes

* Export/import certificates ([205a221](https://github.com/terraform-routeros/terraform-provider-routeros/commit/205a22110a712a123a6225ae0f71d9f763043c02)), closes [#404](https://github.com/terraform-routeros/terraform-provider-routeros/issues/404)
* **upnp:** Fix "unknown parameter forced-external-ip" ([74333f2](https://github.com/terraform-routeros/terraform-provider-routeros/commit/74333f2ec7eeba08ff018084cf75003d102fac32))

## [1.44.3](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.44.2...v1.44.3) (2024-04-09)


### Bug Fixes

* **Importer:** Add extended resource import function ([713d9ee](https://github.com/terraform-routeros/terraform-provider-routeros/commit/713d9ee6318b0f71dea33207687b5062af605859)), closes [#403](https://github.com/terraform-routeros/terraform-provider-routeros/issues/403)

## [1.44.2](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.44.1...v1.44.2) (2024-04-04)


### Bug Fixes

* Fix for release ([3c54e07](https://github.com/terraform-routeros/terraform-provider-routeros/commit/3c54e076d86ef551223c1d83b5fa72a0c5742db8))

## [1.44.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.44.0...v1.44.1) (2024-04-04)


### Bug Fixes

* routeros_ip_service  not working ([c896837](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c8968373e42e60bc1d0d53d23031ac8231086d7f)), closes [#407](https://github.com/terraform-routeros/terraform-provider-routeros/issues/407)

## [1.44.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.43.0...v1.44.0) (2024-04-04)


### Features

* Add `routeros_capsman_interface` resource to manage CAPsMAN interfaces ([65b9717](https://github.com/terraform-routeros/terraform-provider-routeros/commit/65b9717b8afa7d218012f613af88c53fe0a21063))


### Bug Fixes

* Fix inline configuration properties not to update when untouched in `routeros_capsman_configuration` resources ([e2a5b55](https://github.com/terraform-routeros/terraform-provider-routeros/commit/e2a5b5527a77a99a84f35e8381a59add6ab63d11))

## [1.43.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.42.0...v1.43.0) (2024-04-01)


### Features

*  Add NTP client resource ([0a678cf](https://github.com/terraform-routeros/terraform-provider-routeros/commit/0a678cf09c3ff350857c89c7d86cfc8a6de7cf00)), closes [#386](https://github.com/terraform-routeros/terraform-provider-routeros/issues/386)
* Add IP neighbor discovery resource ([706bccb](https://github.com/terraform-routeros/terraform-provider-routeros/commit/706bccbec25c25f5be162f941664954769fe4cfd)), closes [#388](https://github.com/terraform-routeros/terraform-provider-routeros/issues/388)
* Add SSH Server resource ([99883e4](https://github.com/terraform-routeros/terraform-provider-routeros/commit/99883e49dcd05ad9eca46c2042c2996c1225c938)), closes [#389](https://github.com/terraform-routeros/terraform-provider-routeros/issues/389)
* Add tool/mac-server support ([13b565c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/13b565c40f3178e57b475bdd85880d52c7f5eb3b)), closes [#387](https://github.com/terraform-routeros/terraform-provider-routeros/issues/387)


### Bug Fixes

* Fix `isEmpty` function for Lists with ObjectType ([dbbb710](https://github.com/terraform-routeros/terraform-provider-routeros/commit/dbbb710f1ef97e3fed2ef7477e73a78e91104901))
* Set "AlwaysPresentNotUserProvided" for PropVrfRw ([fd58ea1](https://github.com/terraform-routeros/terraform-provider-routeros/commit/fd58ea19ae18b6fd2fbd1d1945b45c0936f1f0b9))
* **v7.12.2:** Change `routeros_interface_wireguard_peer` schema ([3f937c1](https://github.com/terraform-routeros/terraform-provider-routeros/commit/3f937c1b44d4661212b8aad93ebef326d52dbb55))
* **v7.12.2:** Change `routeros_ipv6_neighbor_discovery` schema ([598319a](https://github.com/terraform-routeros/terraform-provider-routeros/commit/598319adc29a02a34f6e4c52a87a979cc36a4a0b))
* **v7.12.2:** Change `routeros_routing_bgp_connection` schema ([205e43d](https://github.com/terraform-routeros/terraform-provider-routeros/commit/205e43dac4600fdf2e632380f9cd687c55cc06b4))

## [1.42.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.41.0...v1.42.0) (2024-03-29)


### Features

* Add `http` scheme support for the REST API ([c326052](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c3260525afad9dad0e92b37ed6bb409a13e32d2e))

## [1.41.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.40.0...v1.41.0) (2024-03-27)


### Features

* Add function to create skip metadata based on slices ([ac54292](https://github.com/terraform-routeros/terraform-provider-routeros/commit/ac54292f53b6384efa5b7e4f2e1ce0761ce47b3e))


### Bug Fixes

* Fix fields in new commits ([205919f](https://github.com/terraform-routeros/terraform-provider-routeros/commit/205919f49fdb522357db562def3518194c3b81e4))
* Simplify the procedure for generating field conversion lists. ([a67b772](https://github.com/terraform-routeros/terraform-provider-routeros/commit/a67b772da55e9590390b92eb0e16b83041977058))

## [1.40.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.39.0...v1.40.0) (2024-03-26)


### Features

* Add `routeros_zerotier_controller` resource to manage ZeroTier controller ([68cb99a](https://github.com/terraform-routeros/terraform-provider-routeros/commit/68cb99a350261e5350f5bba987b5a42e8b6a637c))
* Add `routeros_zerotier_interface` resource to manage ZeroTier interface ([481709c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/481709cee5b3a4fe3122173909e3ae19e43ccc18))
* Add `routeros_zerotier` resource to manage ZeroTier instances ([f182f0c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/f182f0c93ab0ada397db2305eacd868e4a9b837a))

## [1.39.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.38.0...v1.39.0) (2024-03-26)


### Features

* Add `routeros_interface_wireless_cap` resource to manage CAPsMAN client ([b1558f9](https://github.com/terraform-routeros/terraform-provider-routeros/commit/b1558f92722ab69ccfe9cba86dc509f5ca591819))
* Add `routeros_ip_cloud_advanced` resource to manage advanced cloud settings ([405827d](https://github.com/terraform-routeros/terraform-provider-routeros/commit/405827d0d843431abe71fb303a65105ae29e86b0))
* Add `routeros_ppp_aaa` resource to manage authentication and accounting ([87f06c0](https://github.com/terraform-routeros/terraform-provider-routeros/commit/87f06c01c2a5b1b33bada1e4d6c69bcc559a38d3))

## [1.38.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.37.2...v1.38.0) (2024-03-23)


### Features

* Add support for interface macvlan ([24d940b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/24d940b53e9b87487a19f7e7c44f7fe3a27e3c3f))


### Bug Fixes

* **no-release:** Resolve warnings due to some missing properties ([#381](https://github.com/terraform-routeros/terraform-provider-routeros/issues/381)) ([864ed27](https://github.com/terraform-routeros/terraform-provider-routeros/commit/864ed278e304e6789cb4401d4ef8ea33ca2e7bd2))

## [1.37.2](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.37.1...v1.37.2) (2024-03-18)


### Bug Fixes

* **dhcp-server:** Add a missing DHCP server option attribute ([c375754](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c375754f0651196cbdb3ec986149d60f16fa6847)), closes [#376](https://github.com/terraform-routeros/terraform-provider-routeros/issues/376)

## [1.37.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.37.0...v1.37.1) (2024-03-18)


### Bug Fixes

* Enable importing ethernet interfaces ([#379](https://github.com/terraform-routeros/terraform-provider-routeros/issues/379)) ([3676f3f](https://github.com/terraform-routeros/terraform-provider-routeros/commit/3676f3f210acaa51e6f0632369d8ba5f35f56b5e))

## [1.37.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.36.1...v1.37.0) (2024-03-18)


### Features

* Add `routeros_wifi` resource to manage WiFi interfaces ([5f234c4](https://github.com/terraform-routeros/terraform-provider-routeros/commit/5f234c456ca8c790e214d5b3e2dd8a8b1ab69b88))


### Bug Fixes

* Add reusable L2MTU property ([93a7495](https://github.com/terraform-routeros/terraform-provider-routeros/commit/93a749559aaf7df3235c8d9512cc7c5a1e417cea))
* Fix the `routeros_wifi_configuration` resource to suppress pristine inline parameters ([77d807c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/77d807c2fd1e8bfe8d67de011c2b3b4851477d41))
* Refactor `AlwaysPresentNotUserProvided` helper to self-contain empty value check ([669fd68](https://github.com/terraform-routeros/terraform-provider-routeros/commit/669fd689008aba4673205fcfca1252c5b1a7f795))
* Refactor `AlwaysPresentNotUserProvided` helper to support map type ([038fe7c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/038fe7c192ba87c46f1ed13334183f33d1cc6717))

## [1.36.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.36.0...v1.36.1) (2024-03-18)


### Bug Fixes

* stop using Int32MaxValue as upper bound for validation ([fcae1bd](https://github.com/terraform-routeros/terraform-provider-routeros/commit/fcae1bdfb8ef0b3622133eab4b04822b122ed405))

## [1.36.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.35.1...v1.36.0) (2024-03-17)


### Features

* Add routeros_system_script ([bf72b32](https://github.com/terraform-routeros/terraform-provider-routeros/commit/bf72b327d25605216ba8a5a44cb2aed43775dd6f)), closes [#373](https://github.com/terraform-routeros/terraform-provider-routeros/issues/373)

## [1.35.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.35.0...v1.35.1) (2024-02-28)


### Bug Fixes

* **no-release:** Fix max value for MTU - Fix Main ([#365](https://github.com/terraform-routeros/terraform-provider-routeros/issues/365)) ([b2c57de](https://github.com/terraform-routeros/terraform-provider-routeros/commit/b2c57de6967d92dfc1dd445566f711544913483e))
* Undo commit "Change l2mtu property " ([#367](https://github.com/terraform-routeros/terraform-provider-routeros/issues/367)) ([8657054](https://github.com/terraform-routeros/terraform-provider-routeros/commit/86570540ecf5a3cdcd1a7391074e6626bbef8bc0)), closes [#326](https://github.com/terraform-routeros/terraform-provider-routeros/issues/326)

## [1.35.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.34.0...v1.35.0) (2024-02-22)


### Features

* Add resource routeros_ipv6_neighbor_discovery ([#362](https://github.com/terraform-routeros/terraform-provider-routeros/issues/362)) ([13fb7b7](https://github.com/terraform-routeros/terraform-provider-routeros/commit/13fb7b75ba398b97551b58ff7cd8f99e26a15e12))


### Bug Fixes

* **no-release:** Add gateway6 field to /interface/veth ([#358](https://github.com/terraform-routeros/terraform-provider-routeros/issues/358)) ([b0385f6](https://github.com/terraform-routeros/terraform-provider-routeros/commit/b0385f66815ac1205606d64c3df80fcd9b315d08))

## [1.34.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.33.1...v1.34.0) (2024-02-15)


### Features

* **ipv6:** Add support for /ipv6/dhcp-client/option ([df43330](https://github.com/terraform-routeros/terraform-provider-routeros/commit/df43330ca7bed7e15d8a7f18d76adcacd3289fc0))

## [1.33.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.33.0...v1.33.1) (2024-02-14)


### Features

* **no-release:** Add support for /container ([#356](https://github.com/terraform-routeros/terraform-provider-routeros/issues/356)) ([afacc8f](https://github.com/terraform-routeros/terraform-provider-routeros/commit/afacc8fa8d382cf1db23336d448f141f8cabea56))


### Bug Fixes

* **ipv6:** Add fields for /ipv6/dhcp-client ([#357](https://github.com/terraform-routeros/terraform-provider-routeros/issues/357)) ([17a26d9](https://github.com/terraform-routeros/terraform-provider-routeros/commit/17a26d9a5c2f6a92415da688a64074f7bf97e9ce))
* **no-release:** Add missing ethernet interface fields to SkipFields ([#359](https://github.com/terraform-routeros/terraform-provider-routeros/issues/359)) ([55409c4](https://github.com/terraform-routeros/terraform-provider-routeros/commit/55409c4f762d2664da7b5cef7169e36013e2f203))

## [1.33.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.32.6...v1.33.0) (2024-02-13)


### Features

* **file:** Add support for /file ([#355](https://github.com/terraform-routeros/terraform-provider-routeros/issues/355)) ([2a1d9fd](https://github.com/terraform-routeros/terraform-provider-routeros/commit/2a1d9fd7f866b427fcbff4589b6b19d42c9267a1))


### Bug Fixes

* **no-release:** Change the Name property for the ipip resource ([4899cf1](https://github.com/terraform-routeros/terraform-provider-routeros/commit/4899cf18fae8dd85a3df64ac7b75d0d7752f4c52))

## [1.32.6](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.32.5...v1.32.6) (2024-02-06)


### Features

* **no-release:** add interface/ipip ([#346](https://github.com/terraform-routeros/terraform-provider-routeros/issues/346)) ([e7bd8dd](https://github.com/terraform-routeros/terraform-provider-routeros/commit/e7bd8ddaaf66ad101bd901d1c9045d52f69ab45b))


### Bug Fixes

* dhcp client add script string parameter ([#348](https://github.com/terraform-routeros/terraform-provider-routeros/issues/348)) ([3df2b69](https://github.com/terraform-routeros/terraform-provider-routeros/commit/3df2b69b155368383af121ac51a86f0d7b9a2896))
* **no-release:** Mandatory use of ID as ipip resource identifier ([55f8a62](https://github.com/terraform-routeros/terraform-provider-routeros/commit/55f8a629297512a8d6397de6786b9b6fb3320a6c)), closes [#346](https://github.com/terraform-routeros/terraform-provider-routeros/issues/346)

## [1.32.5](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.32.4...v1.32.5) (2024-01-25)


### Bug Fixes

* Change l2mtu property ([9260354](https://github.com/terraform-routeros/terraform-provider-routeros/commit/92603541fd6b3f11dcbfd1ff2c1904f6687062a9)), closes [#326](https://github.com/terraform-routeros/terraform-provider-routeros/issues/326)
* **cloud:** Add missing field ([235e3b0](https://github.com/terraform-routeros/terraform-provider-routeros/commit/235e3b07de33ca0b1edb82f728c0e3d241256a26)), closes [#331](https://github.com/terraform-routeros/terraform-provider-routeros/issues/331)
* **no-release:** Fix Delete. Not an system object ([#343](https://github.com/terraform-routeros/terraform-provider-routeros/issues/343)) ([89ee0ea](https://github.com/terraform-routeros/terraform-provider-routeros/commit/89ee0ea2934f923dbf99744bd7d455bbf95910d2))
* **no-release:** Fix Delete. Not an Systemresource ([#342](https://github.com/terraform-routeros/terraform-provider-routeros/issues/342)) ([e560128](https://github.com/terraform-routeros/terraform-provider-routeros/commit/e560128554dd157b8b9a3399724baa2e5def521e))
* **wg peer:** Add missing fields ([48018c4](https://github.com/terraform-routeros/terraform-provider-routeros/commit/48018c4d525319b48e77923d57b4816ceb53cd30)), closes [#332](https://github.com/terraform-routeros/terraform-provider-routeros/issues/332)

## [1.32.4](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.32.3...v1.32.4) (2024-01-24)


### Bug Fixes

* Removed all default values ([546764e](https://github.com/terraform-routeros/terraform-provider-routeros/commit/546764e1a14795936cd6890aad6530942b104c3e)), closes [#326](https://github.com/terraform-routeros/terraform-provider-routeros/issues/326)

## [1.32.3](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.32.2...v1.32.3) (2024-01-19)


### Bug Fixes

* **switch:** Correct schema errors ([c4b3421](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c4b3421fc39b2b1984aeab00b36c475844c4edf4)), closes [#325](https://github.com/terraform-routeros/terraform-provider-routeros/issues/325)

## [1.32.2](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.32.1...v1.32.2) (2024-01-16)


### Bug Fixes

* **switch:** Incorrect procedure for deleting the resource ([1e2327c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/1e2327c43d934da59fc2a6a36a485b4caf18db4d)), closes [#325](https://github.com/terraform-routeros/terraform-provider-routeros/issues/325)

## [1.32.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.32.0...v1.32.1) (2024-01-16)


### Bug Fixes

* Add missing `default` property in `routeros_routing_bgp_template` ([0a2863f](https://github.com/terraform-routeros/terraform-provider-routeros/commit/0a2863ff01cfc26a904dab246716b4c9a7610f81))
* Add missing generated certificate properties in `routeros_capsman_manager` ([e4378af](https://github.com/terraform-routeros/terraform-provider-routeros/commit/e4378af30e5da4b1f4e6cb18cad5cb4b3ce61c2a))
* Add new `port_cost_mode` property to `routeros_interface_bridge` ([cab4fb6](https://github.com/terraform-routeros/terraform-provider-routeros/commit/cab4fb67e768b2e0b59c3ceac0edba07a1ba1138))
* Fix validator of the `address` property in `routeros_user_manager_router` ([1c7a46b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/1c7a46b1bea703cafc5e1dd4782fce299d3383c6))
* Fix validator of the `advertise` property in `routeros_interface_ethernet` ([6c98bb7](https://github.com/terraform-routeros/terraform-provider-routeros/commit/6c98bb7360cbcaabbe3ef6d4688a0683577ef211))

## [1.32.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.31.0...v1.32.0) (2024-01-15)


### Features

* **switch:** Add support for /interface/ethernet/switch/host ([c267e5d](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c267e5dbeab24578f3a7dbfcd9f5150b790391ba)), closes [#325](https://github.com/terraform-routeros/terraform-provider-routeros/issues/325)
* **switch:** Add support for /interface/ethernet/switch/port ([a3e7921](https://github.com/terraform-routeros/terraform-provider-routeros/commit/a3e7921a1c59a6e4d79965ec3ec8bc1cf3f0ce09)), closes [#325](https://github.com/terraform-routeros/terraform-provider-routeros/issues/325)
* **switch:** Add support for /interface/ethernet/switch/vlan ([2690373](https://github.com/terraform-routeros/terraform-provider-routeros/commit/2690373800ca29672b3c279fda4e99128e9f0860)), closes [#325](https://github.com/terraform-routeros/terraform-provider-routeros/issues/325)
* **switch:** Add support for interface/ethernet/switch/rule ([163ebbe](https://github.com/terraform-routeros/terraform-provider-routeros/commit/163ebbe4d54e5a2d7444d015306ab0cdd4565055)), closes [#325](https://github.com/terraform-routeros/terraform-provider-routeros/issues/325)

## [1.31.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.30.0...v1.31.0) (2024-01-15)


### Features

* Add WiFi access list resource ([e5a213a](https://github.com/terraform-routeros/terraform-provider-routeros/commit/e5a213abc3e10586471ddce5c0806a010997bcaa))
* Add Wifi accounting and authentication resource ([edd8299](https://github.com/terraform-routeros/terraform-provider-routeros/commit/edd8299edbad5b6c866d25659b262966d71fe09d))
* Add WiFi CAP resource ([d68fc6c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/d68fc6c5c3d4207464446ee87451df00e4a885b1))
* Add WiFi CAPsMAN resource ([00197cf](https://github.com/terraform-routeros/terraform-provider-routeros/commit/00197cfc130d8316a43c351a66c1c757aaeb3c2b))
* Add WiFi channel resource ([3fd1f34](https://github.com/terraform-routeros/terraform-provider-routeros/commit/3fd1f34b040ee1e1eacce246a221a092315b8aea))
* Add WiFi configuration resource ([1505bff](https://github.com/terraform-routeros/terraform-provider-routeros/commit/1505bffb0d19c27553f7614b352dfc1a087c9806))
* Add WiFi datapath resource ([4193151](https://github.com/terraform-routeros/terraform-provider-routeros/commit/4193151e790ebe4b4b0074b3dd8e0cf5a4878ad8))
* Add WiFi interworking resource ([f748368](https://github.com/terraform-routeros/terraform-provider-routeros/commit/f748368c3ec2262eea531a51ec34706a30842f24))
* Add WiFi provisioning resource ([7a80781](https://github.com/terraform-routeros/terraform-provider-routeros/commit/7a80781f6bfe6bd1818c26a1f0f094317581fddc))
* Add WiFi security resource ([0c7e3af](https://github.com/terraform-routeros/terraform-provider-routeros/commit/0c7e3af28d23b27eff730331f0589484eef88b6d))
* Add WiFi steering resource ([3794b0f](https://github.com/terraform-routeros/terraform-provider-routeros/commit/3794b0fbf8bbd847deea81e5fc0554ffb010355f))

## [1.30.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.29.1...v1.30.0) (2024-01-12)


### Features

* **routing:** Manage Route Filters ([0c29e53](https://github.com/terraform-routeros/terraform-provider-routeros/commit/0c29e531be76e8c322062babd4c082d7e685ff7f)), closes [#330](https://github.com/terraform-routeros/terraform-provider-routeros/issues/330)

## [1.29.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.29.0...v1.29.1) (2024-01-11)


### Bug Fixes

* **helpers:** Fix the style of writing filter parameters ([adf342f](https://github.com/terraform-routeros/terraform-provider-routeros/commit/adf342ff668cde440265fb34461d0d105602fc9f))

## [1.29.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.28.1...v1.29.0) (2024-01-05)


### Features

* Add system user authentication and accounting settings resource ([1899983](https://github.com/terraform-routeros/terraform-provider-routeros/commit/18999832de2ff864008b1f84cc0801fdfc9697c5))
* Add system user group resource ([c7cc658](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c7cc658b69c5e75033c4eddfebc42f928bccd4e2))
* Add system user settings resource ([f889b7b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/f889b7bd95bf4f559888edcfb32640b8d4fd731a))


### Bug Fixes

* Change the validator ([0b1881f](https://github.com/terraform-routeros/terraform-provider-routeros/commit/0b1881ff69cd3bc56a30d9fd2e239e08ee480b0d))
* Fix the growth of the 'valid' slice ([206cfc2](https://github.com/terraform-routeros/terraform-provider-routeros/commit/206cfc277a1ce5caaa9842d5b33503ee861745b1))

## [1.28.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.28.0...v1.28.1) (2023-12-25)


### Bug Fixes

* **firewall:** Fix the error of deleting field-lists ([3f2f7b1](https://github.com/terraform-routeros/terraform-provider-routeros/commit/3f2f7b1f6d335f99e3ff73e82f147a678325d4cf))

## [1.28.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.27.2...v1.28.0) (2023-12-15)


### Features

* Data source to list DHCP leases ([71f9571](https://github.com/terraform-routeros/terraform-provider-routeros/commit/71f95712255dcb1c1420c243c5a4426ba5328afd)), closes [#316](https://github.com/terraform-routeros/terraform-provider-routeros/issues/316)


### Bug Fixes

* Comparison of MAC addresses in different character cases ([9acc3cc](https://github.com/terraform-routeros/terraform-provider-routeros/commit/9acc3cc705dd13a6e75d1487c1088eb7fea04609))

## [1.27.2](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.27.1...v1.27.2) (2023-12-06)


### Bug Fixes

* Firewall filter rules order ([#314](https://github.com/terraform-routeros/terraform-provider-routeros/issues/314)) ([3d32136](https://github.com/terraform-routeros/terraform-provider-routeros/commit/3d321362445fcfd401317f9829b1a206326dbae9)), closes [#293](https://github.com/terraform-routeros/terraform-provider-routeros/issues/293)

## [1.27.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.27.0...v1.27.1) (2023-12-06)


### Bug Fixes

* Add 2.5Gbps to validation set ([#313](https://github.com/terraform-routeros/terraform-provider-routeros/issues/313)) ([47d6781](https://github.com/terraform-routeros/terraform-provider-routeros/commit/47d67811bc70776b9aea58f4f8ec0dc0166eed42)), closes [#311](https://github.com/terraform-routeros/terraform-provider-routeros/issues/311)

## [1.27.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.26.0...v1.27.0) (2023-12-02)


### Features

* Add float type support ([4cc485b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/4cc485b316747c59dee7e7efc3ddda32ee1c83b9))
* Add user manager advanced settings resource ([287db08](https://github.com/terraform-routeros/terraform-provider-routeros/commit/287db0886c31dfb1a91a7193ea944ffccc30747a))
* Add user manager attribute resource ([fa7dd30](https://github.com/terraform-routeros/terraform-provider-routeros/commit/fa7dd302356bafcb912d95eb41ec3ea339c4b78c))
* Add user manager database resource ([ca4e490](https://github.com/terraform-routeros/terraform-provider-routeros/commit/ca4e490fe75c85f41023d16f5316adef06c5cc37))
* Add user manager limitation resource ([a97bc45](https://github.com/terraform-routeros/terraform-provider-routeros/commit/a97bc45c75c99a525875046a01c2940069b624ba))
* Add user manager profile limitation resource ([733932c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/733932c5bbca367fb5f461f3508b485ed428fb14))
* Add user manager profile resource ([d95bed1](https://github.com/terraform-routeros/terraform-provider-routeros/commit/d95bed153373122ef958d96a606b9199fa3f01f5))
* Add user manager router resource ([162e01e](https://github.com/terraform-routeros/terraform-provider-routeros/commit/162e01e556d9d92e0833ce470ff6486f645a0d34))
* Add user manager settings resource ([23761cf](https://github.com/terraform-routeros/terraform-provider-routeros/commit/23761cf5d2b13b28f93c6d2f2bc064f7156d58ca))
* Add user manager user group resource ([fff1568](https://github.com/terraform-routeros/terraform-provider-routeros/commit/fff156866c8f2a47edb52e407a4d129ad54a2185))
* Add user manager user profile resource ([9500635](https://github.com/terraform-routeros/terraform-provider-routeros/commit/95006359d071dc3c4ef2c3c19bf5847ab6f3dbbe))
* Add user manager user resource ([727cd9b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/727cd9b196680d3649cccd506a7f88530aa735a4))


### Bug Fixes

* Fix the `AlwaysPresentNotUserProvided` helper to handle lists and sets correctly ([7c68003](https://github.com/terraform-routeros/terraform-provider-routeros/commit/7c68003df94e4fb3755101996e4418a41bb306b4))

## [1.26.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.25.1...v1.26.0) (2023-11-29)


### Features

* **/system/ntp/server:** Add NTP Server resource ([f7851ca](https://github.com/terraform-routeros/terraform-provider-routeros/commit/f7851ca3af4d26c3ebff5677153213b44b2d4657)), closes [#306](https://github.com/terraform-routeros/terraform-provider-routeros/issues/306)

## [1.25.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.25.0...v1.25.1) (2023-11-27)


### Bug Fixes

* Add missing schema fields ([#303](https://github.com/terraform-routeros/terraform-provider-routeros/issues/303)) ([bd245b9](https://github.com/terraform-routeros/terraform-provider-routeros/commit/bd245b91820bc3920b38cdc984c7332c36ce03d0))
* **no-release:** Fix incorrect addition of skip fields ([9ee6d70](https://github.com/terraform-routeros/terraform-provider-routeros/commit/9ee6d70170d4c290609742ae27bac48228edaf7c))

## [1.25.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.24.0...v1.25.0) (2023-11-15)


### Features

* Add RADIUS incoming resource ([6fb0a23](https://github.com/terraform-routeros/terraform-provider-routeros/commit/6fb0a23a98f6089493a35031d9722b978110bb41))
* Add RADIUS resource ([eb0b5c3](https://github.com/terraform-routeros/terraform-provider-routeros/commit/eb0b5c38c0758efc866441fe630fc529f84af195))


### Bug Fixes

* Add compatibility layer for the VRF property in RADIUS incoming resource ([96a5354](https://github.com/terraform-routeros/terraform-provider-routeros/commit/96a5354b95f4f94d5198b55f0d017b8477c8f0b0))
* **no-release:** Skip computed stat fields ([#299](https://github.com/terraform-routeros/terraform-provider-routeros/issues/299)) ([579f0a0](https://github.com/terraform-routeros/terraform-provider-routeros/commit/579f0a0ea9cc73ab4c038b8bf9a2721ce6a9f99f))

## [1.24.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.23.0...v1.24.0) (2023-11-13)


### Features

* **ds:** Add /ip/arp datasource ([6ecd622](https://github.com/terraform-routeros/terraform-provider-routeros/commit/6ecd622973facf7296fd0009304c0249f1e3e369))
* **ds:** Add /system/resource datasource ([79a599e](https://github.com/terraform-routeros/terraform-provider-routeros/commit/79a599eb980bd73b677098d0cc54505b66b6069e))


### Bug Fixes

* **REST:** Return possible error on JSON parsing ([7134eac](https://github.com/terraform-routeros/terraform-provider-routeros/commit/7134eac723886d14214ef60de0faaa532387483c))

## [1.23.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.22.1...v1.23.0) (2023-11-10)


### Features

* Add 802.1X client resource ([db76369](https://github.com/terraform-routeros/terraform-provider-routeros/commit/db763696e4003399b76cb474ea32614a4e8028db))
* Add 802.1X server resource ([05894af](https://github.com/terraform-routeros/terraform-provider-routeros/commit/05894afc3145a8af232b3eb517c95ac224f2cfe4))


### Bug Fixes

* Bump Go version from 1.19 to 1.21 ([#297](https://github.com/terraform-routeros/terraform-provider-routeros/issues/297)) ([1a56503](https://github.com/terraform-routeros/terraform-provider-routeros/commit/1a565038228d408d55d405423288a54f006e967c))

## [1.23.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.22.1...v1.23.0) (2023-11-10)


### Features

* Add 802.1X client resource ([db76369](https://github.com/terraform-routeros/terraform-provider-routeros/commit/db763696e4003399b76cb474ea32614a4e8028db))
* Add 802.1X server resource ([05894af](https://github.com/terraform-routeros/terraform-provider-routeros/commit/05894afc3145a8af232b3eb517c95ac224f2cfe4))

## [1.22.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.22.0...v1.22.1) (2023-11-09)


### Bug Fixes

* Unexpected value: aes256 for RouterOS v7.7 ([#294](https://github.com/terraform-routeros/terraform-provider-routeros/issues/294)) ([6fc8149](https://github.com/terraform-routeros/terraform-provider-routeros/commit/6fc8149e77d45a53312e7d9c9b50b451d4791460)), closes [#291](https://github.com/terraform-routeros/terraform-provider-routeros/issues/291)

## [1.22.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.21.0...v1.22.0) (2023-11-07)


### Features

* Add DHCP server config resource ([#288](https://github.com/terraform-routeros/terraform-provider-routeros/issues/288)) ([0e9fbbf](https://github.com/terraform-routeros/terraform-provider-routeros/commit/0e9fbbf52484962789bd28b2caaab9be238bff86))

## [1.21.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.20.1...v1.21.0) (2023-11-06)


### Features

* Add ethernet switch settings ([162c1da](https://github.com/terraform-routeros/terraform-provider-routeros/commit/162c1da0233e2e909d98dd02f011e89513233c9a)), closes [#285](https://github.com/terraform-routeros/terraform-provider-routeros/issues/285) [#282](https://github.com/terraform-routeros/terraform-provider-routeros/issues/282)
* Add MLAG settings ([6b8cfd2](https://github.com/terraform-routeros/terraform-provider-routeros/commit/6b8cfd246d893abefc88ee3933e039f7cf1de508)), closes [#268](https://github.com/terraform-routeros/terraform-provider-routeros/issues/268)


### Bug Fixes

* **bridge:** Add Name-Id migration ([84a7f3c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/84a7f3c7cafeb700fe7fef8f367208b6d4ba2dc5))
* **CAPsMAN:** Add Name-Id migration ([5d0effa](https://github.com/terraform-routeros/terraform-provider-routeros/commit/5d0effa4d24365671dcbf268da66460b4483c25f))
* **dhcp_server:** Add Name-Id migration ([c8c9ff8](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c8c9ff89d6b81253c7e8e8f020aba7cc47e03159))
* **eoip:** Add Name-Id migration ([fdbd68f](https://github.com/terraform-routeros/terraform-provider-routeros/commit/fdbd68f21f2ef5284b0e8529095a4cb5a3a76067))
* **eoip:** Fix the resource ID type ([7916c30](https://github.com/terraform-routeros/terraform-provider-routeros/commit/7916c30fcf36899631dfb25a362c378dc3ebbac4))
* **gre:** Add Name-Id migration ([6e811c3](https://github.com/terraform-routeros/terraform-provider-routeros/commit/6e811c3c3aa054f0c91d554cc9814ed3ff032b62))
* **interface_list:** Add Name-Id migration ([6b326c0](https://github.com/terraform-routeros/terraform-provider-routeros/commit/6b326c0dd62241e7b70307ac6400421f44ff94b1))
* **ip_pool:** Add Name-Id migration ([98c17c2](https://github.com/terraform-routeros/terraform-provider-routeros/commit/98c17c2130e798092a86e2e724b99c7a90980f15))
* **scheduler:** Add Name-Id migration ([c34b994](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c34b99483f96eb9d1b49552326883fe9190c3c93))
* **vlan:** Add Name-Id migration ([7592f2f](https://github.com/terraform-routeros/terraform-provider-routeros/commit/7592f2f2fba7ea7d3a7875906b71a75126fd0f90))
* **vrrp:** Add Name-Id migration ([30c8f37](https://github.com/terraform-routeros/terraform-provider-routeros/commit/30c8f37a004c0b3b67dce85965535a0836b57af7))
* **wg:** Add Name-Id migration ([d676b8b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/d676b8b26c64e114caeb108191ed911319c0f4ab))

## [1.20.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.20.0...v1.20.1) (2023-11-02)


### Bug Fixes

* Fix empty value check to handle default numeric values correctly ([#286](https://github.com/terraform-routeros/terraform-provider-routeros/issues/286)) ([661e49c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/661e49ccbd0ca87eec024187e0e9ad6c2cb9890b))
* **no-release:** Some boolean params can't be reset and the provider does not understand the value ([#269](https://github.com/terraform-routeros/terraform-provider-routeros/issues/269)) ([678c9a4](https://github.com/terraform-routeros/terraform-provider-routeros/commit/678c9a4c67d2553e3bc72dc6a29d14d415520fa6)), closes [#253](https://github.com/terraform-routeros/terraform-provider-routeros/issues/253)

## [1.20.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.19.0...v1.20.0) (2023-10-31)


### Features

* Add EoIP tunnel support ([#283](https://github.com/terraform-routeros/terraform-provider-routeros/issues/283)) ([bcab0fb](https://github.com/terraform-routeros/terraform-provider-routeros/commit/bcab0fb38634a992250ff92271543c5f0dd309cc))

## [1.19.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.18.4...v1.19.0) (2023-10-29)


### Features

* Add CAPsMAN access-list resource ([#281](https://github.com/terraform-routeros/terraform-provider-routeros/issues/281)) ([a0379c9](https://github.com/terraform-routeros/terraform-provider-routeros/commit/a0379c9b22edff87dc5dbedb1f74d8b30d010f09))

## [1.18.4](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.18.3...v1.18.4) (2023-10-26)


### Bug Fixes

* Fix enumerated values in CAPsMAN resources ([978576a](https://github.com/terraform-routeros/terraform-provider-routeros/commit/978576a59768e79369e1ba0fdff00044113260cd))

## [1.18.3](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.18.2...v1.18.3) (2023-10-09)


### Bug Fixes

* Fix double slash at the end of a hostname ([d33aa79](https://github.com/terraform-routeros/terraform-provider-routeros/commit/d33aa79a78d4932d2c8f89c854d0aa8940e6642c)), closes [#275](https://github.com/terraform-routeros/terraform-provider-routeros/issues/275)

## [1.18.2](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.18.1...v1.18.2) (2023-10-01)


### Bug Fixes

* Improvements on the resource routeros_interface_ethernet ([#266](https://github.com/terraform-routeros/terraform-provider-routeros/issues/266)) ([099185b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/099185beff487b514379a8472c0c208bdb6a6215))

## [1.18.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.18.0...v1.18.1) (2023-09-27)


### Bug Fixes

* Move WG  keys from datasource to resource ([#265](https://github.com/terraform-routeros/terraform-provider-routeros/issues/265)) ([a4eaf8c](https://github.com/terraform-routeros/terraform-provider-routeros/commit/a4eaf8c5fd00e56f7d69ddac5bfa575e8487ff60))

## [1.18.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.17.0...v1.18.0) (2023-09-24)


### Features

* Creating key sets for WireGuard tunnels ([e2d28a3](https://github.com/terraform-routeros/terraform-provider-routeros/commit/e2d28a3d8d1184ab2fb4118cb7b44147cb8fbbc3))

## [1.17.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.16.0...v1.17.0) (2023-09-22)


### Features

* Ip firewall connection tracking ([#260](https://github.com/terraform-routeros/terraform-provider-routeros/issues/260)) ([9d39bf8](https://github.com/terraform-routeros/terraform-provider-routeros/commit/9d39bf82ebbff621888bb6535fe57148488f0215))

## [1.16.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.15.0...v1.16.0) (2023-09-21)


### Features

* Implement routeros_system_logging resource ([#261](https://github.com/terraform-routeros/terraform-provider-routeros/issues/261)) ([f8c89aa](https://github.com/terraform-routeros/terraform-provider-routeros/commit/f8c89aa7a197ae765fbbaf3138dda06b1a8787e4))

## [1.15.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.14.0...v1.15.0) (2023-09-20)


### Features

* Add routeros_ip_dhcp_server_option and routeros_ip_dhcp_server_option_set ([#259](https://github.com/terraform-routeros/terraform-provider-routeros/issues/259)) ([3722afb](https://github.com/terraform-routeros/terraform-provider-routeros/commit/3722afb8574250a7a7e3211f2e40f3b4acfdc56f))

## [1.14.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.13.3...v1.14.0) (2023-09-19)


### Features

* Implementation of routeos_interface_ethernet ([#256](https://github.com/terraform-routeros/terraform-provider-routeros/issues/256))([#255](https://github.com/terraform-routeros/terraform-provider-routeros/issues/255)) ([0d848bf](https://github.com/terraform-routeros/terraform-provider-routeros/commit/0d848bf4b3d12b438bc9cbb137c91dca616b9d6a))

## [1.13.3](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.13.2...v1.13.3) (2023-09-18)


### Bug Fixes

* ip_service drift + failure ([#257](https://github.com/terraform-routeros/terraform-provider-routeros/issues/257)) ([b53b31b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/b53b31bc4ada26245c272a3e597c3ff4e4ed5d6c)), closes [#254](https://github.com/terraform-routeros/terraform-provider-routeros/issues/254)

## [1.13.2](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.13.1...v1.13.2) (2023-07-20)


### Bug Fixes

* Add SNMP Settings ([#242](https://github.com/terraform-routeros/terraform-provider-routeros/issues/242)) ([e3a0d36](https://github.com/terraform-routeros/terraform-provider-routeros/commit/e3a0d36acb60c98088a298a21220746db0259dc4)), closes [#232](https://github.com/terraform-routeros/terraform-provider-routeros/issues/232)

## [1.13.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.13.0...v1.13.1) (2023-07-19)


### Bug Fixes

* no updates when modifying the cod ([23d175b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/23d175bf6ea2361330900628696f9c31641aebdb)), closes [#240](https://github.com/terraform-routeros/terraform-provider-routeros/issues/240)

## [1.13.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.12.1...v1.13.0) (2023-07-13)


### Features

* Add an SNMP resource ([43c1ec9](https://github.com/terraform-routeros/terraform-provider-routeros/commit/43c1ec9f53a40b96f9bc47d7446e86c6c724f3e2)), closes [#232](https://github.com/terraform-routeros/terraform-provider-routeros/issues/232)
* Add SNMP community resource ([eeea040](https://github.com/terraform-routeros/terraform-provider-routeros/commit/eeea04099b6431f508eb68cdd4d924653a7d17ff))

## [1.12.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.12.0...v1.12.1) (2023-07-12)


### Bug Fixes

* Fix the ParseDuration function ([1995d9e](https://github.com/terraform-routeros/terraform-provider-routeros/commit/1995d9ef8b8eac2808a34f3e433a24bd978e3bbc))
* Resource firewall filter ([fa04b82](https://github.com/terraform-routeros/terraform-provider-routeros/commit/fa04b820b7754d2e7cfdbab0d1064075415bf31d)), closes [#237](https://github.com/terraform-routeros/terraform-provider-routeros/issues/237)

## [1.12.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.11.0...v1.12.0) (2023-06-19)


### Features

* Add IP Cloud ([#234](https://github.com/terraform-routeros/terraform-provider-routeros/issues/234)) ([675e9f3](https://github.com/terraform-routeros/terraform-provider-routeros/commit/675e9f3b57735ca035af34b43a0568fe2ee71c28)), closes [#231](https://github.com/terraform-routeros/terraform-provider-routeros/issues/231)

## [1.11.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.10.4...v1.11.0) (2023-06-19)


### Features

* New OSPF resource ([4d473ea](https://github.com/terraform-routeros/terraform-provider-routeros/commit/4d473ea2e958a52f6544742cf47f0a1190e36508))


### Bug Fixes

* Add a helper for the attribute 'inactive' ([adca988](https://github.com/terraform-routeros/terraform-provider-routeros/commit/adca988ca08d36d6cab9a839fbad891827e72a81))
* Fix for error "no-summaries only valid for stubby areas" ([f222f71](https://github.com/terraform-routeros/terraform-provider-routeros/commit/f222f71691fd6e67b9967d66ef541e9d88376cea))

## [1.10.4](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.10.3...v1.10.4) (2023-05-30)


### Bug Fixes

* Patching firewall rules with place_before ([#224](https://github.com/terraform-routeros/terraform-provider-routeros/issues/224)) ([5ef738e](https://github.com/terraform-routeros/terraform-provider-routeros/commit/5ef738e1d530bb0c2aeb0abdeb8fd71f535150b7)), closes [#223](https://github.com/terraform-routeros/terraform-provider-routeros/issues/223)

## [1.10.3](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.10.2...v1.10.3) (2023-05-27)


### Bug Fixes

* ci fix expired token ([#220](https://github.com/terraform-routeros/terraform-provider-routeros/issues/220)) ([e6a8585](https://github.com/terraform-routeros/terraform-provider-routeros/commit/e6a85853e60c4fafd49d59a7e702a9bae53f4678))
* **docs:** Update release.yml ([#221](https://github.com/terraform-routeros/terraform-provider-routeros/issues/221)) ([44ba77d](https://github.com/terraform-routeros/terraform-provider-routeros/commit/44ba77d1ffe8b9863a3e01a16379dea23406c8ee)), closes [#219](https://github.com/terraform-routeros/terraform-provider-routeros/issues/219)
* Wrong field names in example files ([#219](https://github.com/terraform-routeros/terraform-provider-routeros/issues/219)) ([b0105ef](https://github.com/terraform-routeros/terraform-provider-routeros/commit/b0105ef1b295f7468debab14735e557e12eb01f3)), closes [#218](https://github.com/terraform-routeros/terraform-provider-routeros/issues/218)

## [1.10.2](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.10.1...v1.10.2) (2023-05-23)


### Bug Fixes

* Remove extra space after passthrough in validation ([#217](https://github.com/terraform-routeros/terraform-provider-routeros/issues/217)) ([3061910](https://github.com/terraform-routeros/terraform-provider-routeros/commit/306191072d3ceb57acc4e0533ed878e1f6a18646))

## [1.10.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.10.0...v1.10.1) (2023-05-19)


### Bug Fixes

* ipv6 addr-list addr w/o netmask adds /128 netmask [#216](https://github.com/terraform-routeros/terraform-provider-routeros/issues/216)  ([d6f7fad](https://github.com/terraform-routeros/terraform-provider-routeros/commit/d6f7fadfed9bac3e9bcc60640d935c08499053d2))

## [1.10.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.9.1...v1.10.0) (2023-05-17)


### Features

* Add support for /interface/pppoe-client ([#215](https://github.com/terraform-routeros/terraform-provider-routeros/issues/215)) ([a8cbe7d](https://github.com/terraform-routeros/terraform-provider-routeros/commit/a8cbe7d78ec868752f11184131c09b662e561a4c)), closes [#202](https://github.com/terraform-routeros/terraform-provider-routeros/issues/202)

## [1.9.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.9.0...v1.9.1) (2023-05-17)


### Bug Fixes

* Field 'comment' not found in the schema ([#214](https://github.com/terraform-routeros/terraform-provider-routeros/issues/214)) ([01a7f10](https://github.com/terraform-routeros/terraform-provider-routeros/commit/01a7f101ade024981f8c59a56775aa1f4bdae442)), closes [#213](https://github.com/terraform-routeros/terraform-provider-routeros/issues/213)

## [1.9.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.8.0...v1.9.0) (2023-05-17)


### Features

* Support ipv6 firewall address lists ([878fbf7](https://github.com/terraform-routeros/terraform-provider-routeros/commit/878fbf70d8e78c8993105da01f41a8ce8b9df4cb)), closes [#212](https://github.com/terraform-routeros/terraform-provider-routeros/issues/212)

## [1.8.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.7.2...v1.8.0) (2023-05-16)


### Features

* Support bridge settings ([0bea447](https://github.com/terraform-routeros/terraform-provider-routeros/commit/0bea447ceed39579b565cd9041fdb98769e21f46)), closes [#209](https://github.com/terraform-routeros/terraform-provider-routeros/issues/209)

## [1.7.2](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.7.1...v1.7.2) (2023-05-15)


### Bug Fixes

* nil pointer on bgp ([93cf45e](https://github.com/terraform-routeros/terraform-provider-routeros/commit/93cf45e45352b09cf24e82273d6905e10c0b1f13)), closes [#207](https://github.com/terraform-routeros/terraform-provider-routeros/issues/207)

## [1.7.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.7.0...v1.7.1) (2023-05-15)


### Bug Fixes

* Fix resource names [#183](https://github.com/terraform-routeros/terraform-provider-routeros/issues/183) ([a4314d0](https://github.com/terraform-routeros/terraform-provider-routeros/commit/a4314d0c2765f7d6eea1cc672bf8c5dc633e9941))
* Fix the gateway field (veth) ([97b933b](https://github.com/terraform-routeros/terraform-provider-routeros/commit/97b933b2221005433cf249403086bce6d970c202))

## [1.7.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.6.0...v1.7.0) (2023-05-14)


### Features

* BGP connection ([3874d90](https://github.com/terraform-routeros/terraform-provider-routeros/commit/3874d909ff245e5493368a4e3d472e45cdcad65c)), closes [#183](https://github.com/terraform-routeros/terraform-provider-routeros/issues/183)
* BGP templates ([7984574](https://github.com/terraform-routeros/terraform-provider-routeros/commit/7984574c9282019894e02b3f4b3fab04461c80a5)), closes [#183](https://github.com/terraform-routeros/terraform-provider-routeros/issues/183)
* Processing nested fields in a list ([23928a0](https://github.com/terraform-routeros/terraform-provider-routeros/commit/23928a02c724d40b533ef16ec07deb2551497fb2))
* Support for /interface/bonding [#203](https://github.com/terraform-routeros/terraform-provider-routeros/issues/203) ([a7de21f](https://github.com/terraform-routeros/terraform-provider-routeros/commit/a7de21fd630450590a08be5b94449f82c33e6bbf))
* Support for veth interfaces [#206](https://github.com/terraform-routeros/terraform-provider-routeros/issues/206) ([a6fdcf8](https://github.com/terraform-routeros/terraform-provider-routeros/commit/a6fdcf80a2af0d2b14b66683fb578160e7555a99))


### Bug Fixes

* Changing the signature isEmpty + fixing the result for boolean values ([aedc90e](https://github.com/terraform-routeros/terraform-provider-routeros/commit/aedc90e5efbc6cc98adb558893cc17f727adeda9))
* Correct the logic of isEmpty ([18f4bf1](https://github.com/terraform-routeros/terraform-provider-routeros/commit/18f4bf19c58b4a5a8139e86946c254d7310ba013))
* Use helpers to process data for TypeMap ([280c994](https://github.com/terraform-routeros/terraform-provider-routeros/commit/280c994d060af676620cd592d26bcd988cc90405))

## [1.6.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.5.0...v1.6.0) (2023-05-05)


### Features

* Support creating users [#200](https://github.com/terraform-routeros/terraform-provider-routeros/issues/200) ([#201](https://github.com/terraform-routeros/terraform-provider-routeros/issues/201)) ([78191e2](https://github.com/terraform-routeros/terraform-provider-routeros/commit/78191e2038607af5081d06dfaabc208010f6d667))

## [1.5.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.4.0...v1.5.0) (2023-05-04)


### Features

* Add OpenVPN Server support ([6477fcd](https://github.com/terraform-routeros/terraform-provider-routeros/commit/6477fcdc61d5769a685fb32e551b41609f6f6aa6))


### Bug Fixes

* Rename the PropNameRw property and add a new one without forced re-creation ([a37f926](https://github.com/terraform-routeros/terraform-provider-routeros/commit/a37f926d2a1d8ffbddfbf5e75c5a28591f33e44c))

## [1.4.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.3.9...v1.4.0) (2023-05-01)


### Features

* Support for ip/services ([#195](https://github.com/terraform-routeros/terraform-provider-routeros/issues/195)) ([591096d](https://github.com/terraform-routeros/terraform-provider-routeros/commit/591096d4a249acb6f4484bc16a5aec691577453c)), closes [#182](https://github.com/terraform-routeros/terraform-provider-routeros/issues/182)

## [1.3.9](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.3.8...v1.3.9) (2023-05-01)


### Bug Fixes

* Fix the creation of resources when renaming them ([c229d27](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c229d27e27802507901381218585f27131db6c2a)), closes [#192](https://github.com/terraform-routeros/terraform-provider-routeros/issues/192)

## [1.3.8](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.3.7...v1.3.8) (2023-04-26)


### Bug Fixes

* Warnings for primary_ntp and secondary_ntp when using routeros_ip_dhcp_client ([#190](https://github.com/terraform-routeros/terraform-provider-routeros/issues/190)) ([a7fc49f](https://github.com/terraform-routeros/terraform-provider-routeros/commit/a7fc49f1899f441fabbc63148a1b5c075cbaf27c)), closes [#189](https://github.com/terraform-routeros/terraform-provider-routeros/issues/189)

## [1.3.7](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.3.6...v1.3.7) (2023-04-23)


### Bug Fixes

* Add `check_gateway` field to `routeros_ip_route` ([#187](https://github.com/terraform-routeros/terraform-provider-routeros/issues/187)) ([20b84ae](https://github.com/terraform-routeros/terraform-provider-routeros/commit/20b84aea4b4ce3af725ebd0f5165cca010f5692a)), closes [#186](https://github.com/terraform-routeros/terraform-provider-routeros/issues/186)

## [1.3.6](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.3.5...v1.3.6) (2023-04-22)


### Bug Fixes

* ip/route dst_address should not be mandatory ([#185](https://github.com/terraform-routeros/terraform-provider-routeros/issues/185)) ([9cf42c7](https://github.com/terraform-routeros/terraform-provider-routeros/commit/9cf42c7ced6b813a9c0cf8465d1814ab1a5bce98)), closes [#184](https://github.com/terraform-routeros/terraform-provider-routeros/issues/184)

## [1.3.5](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.3.4...v1.3.5) (2023-04-20)


### Bug Fixes

* Ability to set clamp-tcp-mss on mangle rule ([3226a91](https://github.com/terraform-routeros/terraform-provider-routeros/commit/3226a91963be950ba4111fd133b5e4f104a4fbbe)), closes [#178](https://github.com/terraform-routeros/terraform-provider-routeros/issues/178)
* disabled mangle not seen ([ffb53d6](https://github.com/terraform-routeros/terraform-provider-routeros/commit/ffb53d66cb4edf8b7952f890c1d8e14f6f11b60b)), closes [#175](https://github.com/terraform-routeros/terraform-provider-routeros/issues/175)

## [1.3.4](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.3.3...v1.3.4) (2023-04-20)


### Bug Fixes

* dns servers cannot be removed ([#179](https://github.com/terraform-routeros/terraform-provider-routeros/issues/179)) ([3db9080](https://github.com/terraform-routeros/terraform-provider-routeros/commit/3db9080137431e5031de9f27d53e8f022154f40a)), closes [#174](https://github.com/terraform-routeros/terraform-provider-routeros/issues/174)

## [1.3.3](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.3.2...v1.3.3) (2023-04-19)


### Bug Fixes

* dns servers cannot be removed ([#177](https://github.com/terraform-routeros/terraform-provider-routeros/issues/177)) ([34a73be](https://github.com/terraform-routeros/terraform-provider-routeros/commit/34a73bed579e84568bfc24a3ead4bf8c1c62bbe9)), closes [#174](https://github.com/terraform-routeros/terraform-provider-routeros/issues/174)

## [1.3.2](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.3.1...v1.3.2) (2023-04-18)


### Bug Fixes

* dns servers cannot be removed ([#176](https://github.com/terraform-routeros/terraform-provider-routeros/issues/176)) ([1ebc4d9](https://github.com/terraform-routeros/terraform-provider-routeros/commit/1ebc4d98072c86499bb972081ba1649e2af52ef0)), closes [#174](https://github.com/terraform-routeros/terraform-provider-routeros/issues/174)

## [1.3.1](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.3.0...v1.3.1) (2023-04-12)


### Bug Fixes

* Remove default for VRRP interface group ([0cd9b5d](https://github.com/terraform-routeros/terraform-provider-routeros/commit/0cd9b5d41e10932ba631ae4d00b05c0ef948bbf0))

## [1.3.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.2.0...v1.3.0) (2023-04-10)


### Features

* Add support for a "certificate" resource ([898d2ad](https://github.com/terraform-routeros/terraform-provider-routeros/commit/898d2adf540ddcc04d4e535a36aee91fa3558fcd))

## [1.2.0](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.1.11...v1.2.0) (2023-04-03)


### Features

* Add support for CAPsMAN resources ([514b51f](https://github.com/terraform-routeros/terraform-provider-routeros/commit/514b51fd39250569e4c4112f7d349f98f885d743))
* Add support for composite types (TypeMap), TypeList.Int, TypeSet.Int, TypeSet.String ([8698a18](https://github.com/terraform-routeros/terraform-provider-routeros/commit/8698a18aa3179b281156c4fc311ba0ed5f5692a8))
* Add support for transforming the composite fields of Mikrotik. ([47d9ad3](https://github.com/terraform-routeros/terraform-provider-routeros/commit/47d9ad388753ff22eaee2bc83158920c37b60fd7))
* Add the default actions for system resources ([b3fb513](https://github.com/terraform-routeros/terraform-provider-routeros/commit/b3fb5138177b42e8dfb35a6d489f807fa8032be8))


### Bug Fixes

* Fix the import path ([a195c45](https://github.com/terraform-routeros/terraform-provider-routeros/commit/a195c45c1599b2e3f920c43cbc4e6dbabf8c895d))
* The 'disabled' property must be Computed (read-only) ([c4b85f6](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c4b85f6ae3580f557acc4eaa14cacc371638ebda))

## [1.1.11](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.1.10...v1.1.11) (2023-03-23)


### Bug Fixes

* routeros_ip_dns - new fields in 7.8 ([#170](https://github.com/terraform-routeros/terraform-provider-routeros/issues/170)) ([c3d3eb3](https://github.com/terraform-routeros/terraform-provider-routeros/commit/c3d3eb3bdb9ac21bded109717bdba5075a1720ee)), closes [#169](https://github.com/terraform-routeros/terraform-provider-routeros/issues/169)

## [1.1.10](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.1.9...v1.1.10) (2023-03-21)


### Bug Fixes

* Fix the order of document generation in CI ([3793cde](https://github.com/terraform-routeros/terraform-provider-routeros/commit/3793cde6785344aa9c5a092ed9142263a340949e))

## [1.1.9](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.1.8...v1.1.9) (2023-03-21)


### Bug Fixes

* Fix [#165](https://github.com/terraform-routeros/terraform-provider-routeros/issues/165) for REST responses containing escape sequences  ([#167](https://github.com/terraform-routeros/terraform-provider-routeros/issues/167)) ([646ba4f](https://github.com/terraform-routeros/terraform-provider-routeros/commit/646ba4f6843904ec0122eb89285044104b051aa2))

## [1.1.8](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.1.7...v1.1.8) (2023-03-12)


### Bug Fixes

* routeros_dns_record does not change resource type and data correctly after [#158](https://github.com/terraform-routeros/terraform-provider-routeros/issues/158) ([4d95e80](https://github.com/terraform-routeros/terraform-provider-routeros/commit/4d95e80e73f8f494be7d3ea5fca382cc4e3f2fc5)), closes [#159](https://github.com/terraform-routeros/terraform-provider-routeros/issues/159)

## [1.1.7](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.1.6...v1.1.7) (2023-03-11)


### Bug Fixes

* /ip/dns/static errors when trying to change the resource type ([0a935cd](https://github.com/terraform-routeros/terraform-provider-routeros/commit/0a935cd4affd9effdd8c0e8190415d055e4aafa9)), closes [#156](https://github.com/terraform-routeros/terraform-provider-routeros/issues/156)

## [1.1.6](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.1.5...v1.1.6) (2023-03-10)


### Bug Fixes

* /ip/route - field disabled missing ([0baf464](https://github.com/terraform-routeros/terraform-provider-routeros/commit/0baf464ff8064fa38cf4458e4c56d3a0733f9865)), closes [#149](https://github.com/terraform-routeros/terraform-provider-routeros/issues/149)

## [1.1.5](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.1.4...v1.1.5) (2023-03-10)


### Bug Fixes

* /ip/dns/record - field type is missing ([2072d14](https://github.com/terraform-routeros/terraform-provider-routeros/commit/2072d1486c2c1ded8259a628dc2e447a519a2a92)), closes [#150](https://github.com/terraform-routeros/terraform-provider-routeros/issues/150)

## [1.1.4](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.1.3...v1.1.4) (2023-03-04)


### Bug Fixes

* Fix "post-test destroy" error ([38e79a4](https://github.com/terraform-routeros/terraform-provider-routeros/commit/38e79a497b1ff364ffc5c3b3a6e0d11c958d3616))
* Fix /ip/dhcp-server/network required field ([e9c69be](https://github.com/terraform-routeros/terraform-provider-routeros/commit/e9c69be9eca4b6791157c2a00bae0fdc436fec74))

## [1.1.3](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.1.2...v1.1.3) (2023-02-24)

## [1.1.2](https://github.com/terraform-routeros/terraform-provider-routeros/compare/v1.1.1...v1.1.2) (2023-02-24)

## [1.1.1](https://github.com/GNewbury1/terraform-provider-routeros/compare/v1.1.0...v1.1.1) (2023-02-23)


### Bug Fixes

* Set key correctly ([a299647](https://github.com/GNewbury1/terraform-provider-routeros/commit/a299647b7a23891bf6574bfe503bfa3b6d397cbd))

# [1.1.0](https://github.com/GNewbury1/terraform-provider-routeros/compare/v1.0.13...v1.1.0) (2023-02-23)


### Features

* Add new signing key for new org ([7c0364a](https://github.com/GNewbury1/terraform-provider-routeros/commit/7c0364aa3bdfe3905cc7f588f9a114e98cbc76c8))

## [1.0.13](https://github.com/GNewbury1/terraform-provider-routeros/compare/v1.0.12...v1.0.13) (2023-02-22)


### Bug Fixes

* **#122:** Add missing fields to interface list member ([3debe19](https://github.com/GNewbury1/terraform-provider-routeros/commit/3debe192f123463e85a00f0318f92f7996d06906)), closes [#122](https://github.com/GNewbury1/terraform-provider-routeros/issues/122)

## [1.0.12](https://github.com/GNewbury1/terraform-provider-routeros/compare/v1.0.11...v1.0.12) (2023-02-22)


### Bug Fixes

* **#106:** "root_path_cost" not found. ([4d568f5](https://github.com/GNewbury1/terraform-provider-routeros/commit/4d568f54db78297f3b71f4b1403f65214585c4ac)), closes [#106](https://github.com/GNewbury1/terraform-provider-routeros/issues/106)

## [1.0.11](https://github.com/GNewbury1/terraform-provider-routeros/compare/v1.0.10...v1.0.11) (2023-02-20)


### Bug Fixes

* **#106:** Fix internal validation (for release). ([fa3bb93](https://github.com/GNewbury1/terraform-provider-routeros/commit/fa3bb93f22b22dbb6c50296cf6b12f030920f8d6))

## [1.0.9](https://github.com/GNewbury1/terraform-provider-routeros/compare/v1.0.8...v1.0.9) (2023-02-20)


### Bug Fixes

* **#106:** Added "multicast_router" field. ([128efe1](https://github.com/GNewbury1/terraform-provider-routeros/commit/128efe12b91fd2bf6a16536bd618047d4d6200b8)), closes [#106](https://github.com/GNewbury1/terraform-provider-routeros/issues/106)
* **#110:** "host_name" set to Computed. ([d8c80dc](https://github.com/GNewbury1/terraform-provider-routeros/commit/d8c80dcc50dcee15f88aaa4a54574c4f5889a856)), closes [#110](https://github.com/GNewbury1/terraform-provider-routeros/issues/110)

## [1.0.8](https://github.com/GNewbury1/terraform-provider-routeros/compare/v1.0.7...v1.0.8) (2023-02-19)


### Bug Fixes

* **#110:** Typo in hostname field for dhcp lease ([1113a36](https://github.com/GNewbury1/terraform-provider-routeros/commit/1113a3641e44fed551245415f387f1db34690d52)), closes [#110](https://github.com/GNewbury1/terraform-provider-routeros/issues/110)

## [1.0.7](https://github.com/GNewbury1/terraform-provider-routeros/compare/v1.0.6...v1.0.7) (2023-02-17)


### Bug Fixes

* [#106](https://github.com/GNewbury1/terraform-provider-routeros/issues/106) /interface/bridge resource schema (IGMP snooping). ([dd9baaa](https://github.com/GNewbury1/terraform-provider-routeros/commit/dd9baaa9f81571c596c73f649919b6f475f6a327))
* [#109](https://github.com/GNewbury1/terraform-provider-routeros/issues/109) /interface/bridge/port resource schema (STP). ([182b067](https://github.com/GNewbury1/terraform-provider-routeros/commit/182b0679e0f9ec9996aff2cce170906c7cf5bf51))
* /ip/dhcp-server/lease resource schema. ([68a67d4](https://github.com/GNewbury1/terraform-provider-routeros/commit/68a67d48763e7bc8f7f5e9bd141044c5782637f4))

## [1.0.7](https://github.com/GNewbury1/terraform-provider-routeros/compare/v1.0.6...v1.0.7) (2023-02-17)


### Bug Fixes

* [#106](https://github.com/GNewbury1/terraform-provider-routeros/issues/106) /interface/bridge resource schema (IGMP snooping). ([dd9baaa](https://github.com/GNewbury1/terraform-provider-routeros/commit/dd9baaa9f81571c596c73f649919b6f475f6a327))
* [#109](https://github.com/GNewbury1/terraform-provider-routeros/issues/109) /interface/bridge/port resource schema (STP). ([182b067](https://github.com/GNewbury1/terraform-provider-routeros/commit/182b0679e0f9ec9996aff2cce170906c7cf5bf51))
* /ip/dhcp-server/lease resource schema. ([68a67d4](https://github.com/GNewbury1/terraform-provider-routeros/commit/68a67d48763e7bc8f7f5e9bd141044c5782637f4))

## [1.0.6](https://github.com/GNewbury1/terraform-provider-routeros/compare/v1.0.5...v1.0.6) (2023-02-17)


### Bug Fixes

* **#110:** Add missing fields to DhcpServerLease ([100af8f](https://github.com/GNewbury1/terraform-provider-routeros/commit/100af8f7da96ff38a879536f1894118fd9bc858d)), closes [#110](https://github.com/GNewbury1/terraform-provider-routeros/issues/110)

## [1.0.6](https://github.com/GNewbury1/terraform-provider-routeros/compare/v1.0.5...v1.0.6) (2023-02-17)


### Bug Fixes

* **#110:** Add missing fields to DhcpServerLease ([100af8f](https://github.com/GNewbury1/terraform-provider-routeros/commit/100af8f7da96ff38a879536f1894118fd9bc858d)), closes [#110](https://github.com/GNewbury1/terraform-provider-routeros/issues/110)

## [1.0.5](https://github.com/GNewbury1/terraform-provider-routeros/compare/v1.0.4...v1.0.5) (2023-02-17)


### Bug Fixes

* Spaces in resource names ([#102](https://github.com/GNewbury1/terraform-provider-routeros/issues/102) - [#104](https://github.com/GNewbury1/terraform-provider-routeros/issues/104)). ([6dafa4b](https://github.com/GNewbury1/terraform-provider-routeros/commit/6dafa4bd26ea406c5f4e481f201da1f16dd9b747))

## [1.0.4](https://github.com/GNewbury1/terraform-provider-routeros/compare/v1.0.3...v1.0.4) (2023-02-16)


### Bug Fixes

* Add gpg fingerprint to CI ([b315e13](https://github.com/GNewbury1/terraform-provider-routeros/commit/b315e130d338de82a1347c8f91cd4ba442d8d7c3))

## [1.0.2](https://github.com/GNewbury1/terraform-provider-routeros/compare/v1.0.1...v1.0.2) (2023-02-15)


### Bug Fixes

* Create multiple names for the same resource to aid compatibility ([5ed67a7](https://github.com/GNewbury1/terraform-provider-routeros/commit/5ed67a7e78cbf167320e2092c7c276e7410041bd))
* Interface child items had incorrect reference ([be14cb6](https://github.com/GNewbury1/terraform-provider-routeros/commit/be14cb6a2feec52cf5c34cc51924c1df09c90023))

## [1.0.1](https://github.com/GNewbury1/terraform-provider-routeros/compare/v1.0.0...v1.0.1) (2023-02-14)


### Bug Fixes

* IP validation fix ([12c1a23](https://github.com/GNewbury1/terraform-provider-routeros/commit/12c1a230aac5636b80636bd060c4024167d67f64))
