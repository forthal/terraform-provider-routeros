#The ID can be found via API or the terminal
#The command for the terminal is -> /ip/arp/print show-ids
terraform import routeros_ip_arp.printer "*1"
#Or you can import a resource using one of its attributes
terraform import routeros_ip_arp.printer "address=192.168.88.20"
