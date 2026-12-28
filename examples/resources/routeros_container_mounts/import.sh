terraform import routeros_container_mounts.caddyfile "name=caddy"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/container/mounts get [print show-ids]]
terraform import routeros_container_mounts.caddyfile "*1"
