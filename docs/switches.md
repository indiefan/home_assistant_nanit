# Switches

App exposes cam controls by accepting MQTT commands and publishing state updates. See `NANIT_MQTT_*` variables in the [.env.sample](../.env.sample) file for configuration.

## Command Topics

The app subscribes to the following command topics to control camera functions:

- `nanit/babies/{baby_uid}/night_light/switch` - turn night light on/off (payload: `true` or `false`)
- `nanit/babies/{baby_uid}/standby/switch` - enable/disable standby mode (payload: `true` or `false`)

## State Topics

The app publishes the current state to these topics:

- `nanit/babies/{baby_uid}/night_light` - current night light state (bool)
- `nanit/babies/{baby_uid}/standby` - current standby state (bool)

## Example Usage

Turn on night light:
```bash
mosquitto_pub -h your-broker -t "nanit/babies/your-baby-uid/night_light/switch" -m "true"
```

Turn off night light:
```bash
mosquitto_pub -h your-broker -t "nanit/babies/your-baby-uid/night_light/switch" -m "false"
```

## Home Assistant Integration

You can configure these switches in your [Home Assistant setup](./home-assistant.md) using MQTT switches:

```yaml
mqtt:
  switch:
    - name: "Baby Monitor Night Light"
      state_topic: "nanit/babies/your-baby-uid/night_light"
      command_topic: "nanit/babies/your-baby-uid/night_light/switch"
      payload_on: "true"
      payload_off: "false"
      state_on: "true"
      state_off: "false"
      
    - name: "Baby Monitor Standby"
      state_topic: "nanit/babies/your-baby-uid/standby"
      command_topic: "nanit/babies/your-baby-uid/standby/switch"
      payload_on: "true"
      payload_off: "false"
      state_on: "true"
      state_off: "false"
```

## Troubleshooting

In case you run into trouble and need to see what is going on, you can try using [MQTT Explorer](http://mqtt-explorer.com/) to monitor both the command and state topics.

**Note**: Make sure to replace `your-baby-uid` with your actual baby UID, which you can find in the application logs or MQTT state topics. 