package mqtt

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	pahomqtt "github.com/eclipse/paho.mqtt.golang"

	"github.com/fremnet/glowcontrol/internal/config"
	"github.com/fremnet/glowcontrol/internal/state"
)

// Hardware is the minimal interface the MQTT client needs to drive relays.
type Hardware interface {
	SetRelay(n int, on bool) error
}

// Client connects to an MQTT broker, publishes HA autodiscovery, and
// mirrors AppState changes to their corresponding topics.
type Client struct {
	cfg            *config.MQTT
	appstate       *state.AppState
	hw             Hardware
	piSugarEnabled bool
	chronyEnabled  bool
	client         pahomqtt.Client
}

// New creates a Client. Call Run to connect and start the event loop.
// piSugarEnabled controls whether battery entities are included in HA autodiscovery.
// chronyEnabled controls whether NTP entities are included in HA autodiscovery.
func New(cfg *config.MQTT, appstate *state.AppState, hw Hardware, piSugarEnabled, chronyEnabled bool) *Client {
	return &Client{cfg: cfg, appstate: appstate, hw: hw, piSugarEnabled: piSugarEnabled, chronyEnabled: chronyEnabled}
}

// Run connects to the broker and blocks until ctx is cancelled.
func (c *Client) Run(ctx context.Context) error {
	pahomqtt.ERROR = &pahoLogger{level: slog.LevelError}
	pahomqtt.CRITICAL = &pahoLogger{level: slog.LevelError}
	pahomqtt.WARN = &pahoLogger{level: slog.LevelDebug}
	pahomqtt.DEBUG = &pahoLogger{level: slog.LevelDebug}

	opts := pahomqtt.NewClientOptions()

	for _, broker := range c.cfg.Brokers {
		opts.AddBroker(broker)
	}

	opts.SetClientID(c.cfg.ClientName)
	opts.SetUsername(c.cfg.Username)
	opts.SetPassword(c.cfg.Password)
	opts.SetKeepAlive(c.cfg.KeepAlive)
	opts.SetPingTimeout(c.cfg.PingTimeout)
	opts.SetWill(c.topic("availability"), "offline", 0, true)
	opts.SetOnConnectHandler(func(client pahomqtt.Client) {
		c.onConnect(client)
	})

	c.client = pahomqtt.NewClient(opts)

	token := c.client.Connect()
	token.Wait()

	if err := token.Error(); err != nil {
		return fmt.Errorf("mqtt connect: %w", err)
	}

	sub := c.appstate.Subscribe()
	defer c.appstate.Unsubscribe(sub)

	for {
		select {
		case <-ctx.Done():
			c.client.Publish(c.topic("availability"), 0, true, "offline")
			c.client.Disconnect(250)

			return nil

		case u, ok := <-sub:
			if !ok {
				return nil
			}

			c.publishUpdate(u)
		}
	}
}

func (c *Client) onConnect(client pahomqtt.Client) {
	c.publishDiscovery(client)
	client.Publish(c.topic("availability"), 0, true, "online")
	c.publishAllState(client)
	client.Subscribe(c.topic("switch/+/cmd"), 0, c.handleRelayCmd)
	client.Subscribe(c.topic("tamper/cmd"), 0, c.handleTamperCmd)
	client.Subscribe(c.topic("refresh"), 0, c.handleRefresh)
}

func (c *Client) publishAllState(client pahomqtt.Client) {
	for i := 1; i <= 4; i++ {
		client.Publish(fmt.Sprintf("%s/switch/%d/state", c.cfg.ClientName, i), 0, true, boolPayload(c.appstate.Relay(i).On))
	}

	client.Publish(c.topic("tamper"), 0, true, boolPayload(c.appstate.Tamper().Triggered))

	bat := c.appstate.Battery()
	if bat.Available {
		c.publishBatteryState(client, bat)
	}

	ch := c.appstate.Chrony()
	if ch.Available {
		c.publishChronyState(client, ch)
	}
}

func (c *Client) publishUpdate(u state.Update) {
	if !c.client.IsConnected() {
		return
	}

	switch u.Kind {
	case "relay":
		c.client.Publish(fmt.Sprintf("%s/switch/%d/state", c.cfg.ClientName, u.Relay), 0, true, boolPayload(c.appstate.Relay(u.Relay).On))
	case "tamper":
		c.client.Publish(c.topic("tamper"), 0, true, boolPayload(c.appstate.Tamper().Triggered))
	case "battery":
		bat := c.appstate.Battery()
		if bat.Available {
			c.publishBatteryState(c.client, bat)
		}
	case "chrony":
		ch := c.appstate.Chrony()
		if ch.Available {
			c.publishChronyState(c.client, ch)
		}
	}
}

func (c *Client) publishBatteryState(client pahomqtt.Client, bat state.BatteryState) {
	client.Publish(c.topic("battery/percentage"), 0, true, strconv.Itoa(bat.Percentage))
	client.Publish(c.topic("battery/voltage"), 0, true, fmt.Sprintf("%.3f", bat.Voltage))
	client.Publish(c.topic("battery/charging"), 0, true, boolPayload(bat.Charging))
	client.Publish(c.topic("battery/power"), 0, true, boolPayload(bat.PowerConnected))
}

func (c *Client) publishChronyState(client pahomqtt.Client, ch state.ChronyState) {
	client.Publish(c.topic("ntp/reference"), 0, true, ch.ReferenceID)
	client.Publish(c.topic("ntp/stratum"), 0, true, strconv.Itoa(ch.Stratum))
	client.Publish(c.topic("ntp/offset"), 0, true, fmt.Sprintf("%.6f", ch.SystemOffset*1000))
	client.Publish(c.topic("ntp/rms_offset"), 0, true, fmt.Sprintf("%.6f", ch.RMSOffset*1000))
	client.Publish(c.topic("ntp/frequency"), 0, true, fmt.Sprintf("%.3f", ch.FrequencyPPM))
	client.Publish(c.topic("ntp/leap_status"), 0, true, ch.LeapStatus)
}

func (c *Client) handleRelayCmd(_ pahomqtt.Client, msg pahomqtt.Message) {
	// topic: {client}/switch/{n}/cmd
	parts := strings.Split(msg.Topic(), "/")
	if len(parts) < 3 {
		return
	}

	n, err := strconv.Atoi(parts[len(parts)-2])
	if err != nil || n < 1 || n > 4 {
		return
	}

	on := string(msg.Payload()) == "on"

	if err := c.hw.SetRelay(n, on); err != nil {
		slog.Error("set relay failed", "relay", n, "error", err)
	}
}

func (c *Client) handleTamperCmd(_ pahomqtt.Client, msg pahomqtt.Message) {
	if string(msg.Payload()) == "reset" {
		c.appstate.SetTamper(false)
	}
}

func (c *Client) handleRefresh(client pahomqtt.Client, _ pahomqtt.Message) {
	c.onConnect(client)
}

func (c *Client) publishDiscovery(client pahomqtt.Client) {
	prefix := c.cfg.ClientName

	// Tamper binary sensor
	c.publishConfig(client, "binary_sensor", prefix+"_tamper", haBinarySensor{
		haBase:      c.base(prefix+"_tamper", "Tamper", c.topic("tamper")),
		DeviceClass: dcTamper,
	})

	// Switches 1-4
	for i := 1; i <= 4; i++ {
		uid := fmt.Sprintf("%s_switch_%d", prefix, i)
		c.publishConfig(client, "switch", uid, haSwitch{
			haBase:       c.base(uid, fmt.Sprintf("Switch %d", i), fmt.Sprintf("%s/switch/%d/state", prefix, i)),
			StateOn:      "on",
			StateOff:     "off",
			CommandTopic: fmt.Sprintf("%s/switch/%d/cmd", prefix, i),
			ForceUpdate:  false,
		})
	}

	if c.chronyEnabled {
		c.publishConfig(client, "sensor", prefix+"_ntp_reference", haSensor{
			haBase: c.base(prefix+"_ntp_reference", "NTP Reference", c.topic("ntp/reference")),
		})

		c.publishConfig(client, "sensor", prefix+"_ntp_stratum", haSensor{
			haBase: c.base(prefix+"_ntp_stratum", "NTP Stratum", c.topic("ntp/stratum")),
		})

		c.publishConfig(client, "sensor", prefix+"_ntp_offset", haSensor{
			haBase:            c.base(prefix+"_ntp_offset", "NTP Offset", c.topic("ntp/offset")),
			UnitOfMeasurement: "ms",
		})

		c.publishConfig(client, "sensor", prefix+"_ntp_rms_offset", haSensor{
			haBase:            c.base(prefix+"_ntp_rms_offset", "NTP RMS Offset", c.topic("ntp/rms_offset")),
			UnitOfMeasurement: "ms",
		})

		c.publishConfig(client, "sensor", prefix+"_ntp_frequency", haSensor{
			haBase:            c.base(prefix+"_ntp_frequency", "NTP Frequency", c.topic("ntp/frequency")),
			UnitOfMeasurement: "ppm",
		})

		c.publishConfig(client, "sensor", prefix+"_ntp_leap", haSensor{
			haBase: c.base(prefix+"_ntp_leap", "NTP Leap Status", c.topic("ntp/leap_status")),
		})

	}

	if !c.piSugarEnabled {
		return
	}

	// Battery sensor - percentage
	c.publishConfig(client, "sensor", prefix+"_battery_pct", haSensor{
		haBase:            c.base(prefix+"_battery_pct", "Battery", c.topic("battery/percentage")),
		DeviceClass:       dcBattery,
		UnitOfMeasurement: "%",
	})

	// Battery sensor - voltage
	c.publishConfig(client, "sensor", prefix+"_battery_voltage", haSensor{
		haBase:            c.base(prefix+"_battery_voltage", "Battery Voltage", c.topic("battery/voltage")),
		DeviceClass:       dcVoltage,
		UnitOfMeasurement: "V",
	})

	// Charging binary sensor
	c.publishConfig(client, "binary_sensor", prefix+"_battery_charging", haBinarySensor{
		haBase:      c.base(prefix+"_battery_charging", "Charging", c.topic("battery/charging")),
		DeviceClass: dcBatteryCharging,
	})

	// Power input binary sensor
	c.publishConfig(client, "binary_sensor", prefix+"_power_input", haBinarySensor{
		haBase:      c.base(prefix+"_power_input", "Power Input", c.topic("battery/power")),
		DeviceClass: dcPlug,
	})
}

func (c *Client) publishConfig(client pahomqtt.Client, component, uniqueID string, payload any) {
	topic := fmt.Sprintf("homeassistant/%s/GlowControl/%s/config", component, uniqueID)

	data, err := json.Marshal(payload)
	if err != nil {
		slog.Error("marshal HA discovery payload", "uid", uniqueID, "error", err)

		return
	}

	client.Publish(topic, 0, true, data)
}

func (c *Client) base(uniqueID, name, stateTopic string) haBase {
	return haBase{
		AvailabilityTopic: c.topic("availability"),
		PayloadOn:         "on",
		PayloadOff:        "off",
		ValueTemplate:     "{{ value }}",
		UniqueID:          uniqueID,
		Name:              name,
		StateTopic:        stateTopic,
		Device:            c.device(),
	}
}

func (c *Client) device() *haDevice {
	return &haDevice{
		Name:         "GlowControl",
		Manufacturer: "Fremnet",
		Model:        "OneAndOnly",
		HWVersion:    "1.0",
		SWVersion:    "1.0",
		Identifiers:  []string{c.cfg.ClientName},
	}
}

func (c *Client) topic(suffix string) string {
	return c.cfg.ClientName + "/" + suffix
}

func boolPayload(on bool) string {
	if on {
		return "on"
	}

	return "off"
}

// pahoLogger bridges paho's Logger interface to slog.
type pahoLogger struct {
	level slog.Level
}

func (l *pahoLogger) Println(v ...any) {
	slog.Log(context.Background(), l.level, fmt.Sprint(v...))
}

func (l *pahoLogger) Printf(format string, v ...any) {
	slog.Log(context.Background(), l.level, fmt.Sprintf(format, v...))
}
