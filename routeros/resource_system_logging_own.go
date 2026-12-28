package routeros

// validTopics are the topics that the provider takes, also as !topic.
var validTopics = []string{
	"account", "acme-client", "amt", "async", "backup", "bfd", "bgp", "bridge", "calc", "caps", "certificate",
	"clock", "cmr", "cmrclnt", "container", "critical", "ddns", "debug", "dhcp", "discover", "disk", "dns", "dot1x",
	"dude", "e-mail", "error", "event", "evpn", "fetch", "firewall", "gps", "gsm", "health", "hotspot", "igmp-proxy",
	"info", "interface", "ipsec", "iscsi", "isdn", "isis", "kvm", "l2tp", "ldp", "lora", "lte", "manager", "mme",
	"mpls", "mqtt", "mvrp", "natpmp", "netinstall", "netwatch", "ntp", "ospf", "ovpn", "packet", "pim", "poe-in",
	"poe-out", "pon", "ppp", "pppoe", "pptp", "ptp", "queue", "radius", "radvd", "raw", "read", "rip", "route",
	"rpki", "rproxy", "rsvp", "script", "sertcp", "simulator", "smb", "snmp", "socksify", "ssh", "ssld", "sstp",
	"state", "store", "stp", "synce", "system", "telephony", "tftp", "timer", "tr069", "update", "upnp", "ups", "usb",
	"vpls", "vrrp", "warning", "watchdog", "web-proxy", "wiliot", "wireguard", "wireless", "write", "zerotier",
}
