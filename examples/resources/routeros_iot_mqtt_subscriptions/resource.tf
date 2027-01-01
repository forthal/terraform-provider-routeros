resource "routeros_iot_mqtt_brokers" "home" {
  name         = "home"
  address      = "mqtt.example.com"
  auto_connect = true
}

resource "routeros_iot_mqtt_subscriptions" "light" {
  broker     = routeros_iot_mqtt_brokers.home.name
  topic      = "home/light"
  on_message = ":log info $msgData"
}
