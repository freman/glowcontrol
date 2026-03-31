package config

import (
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/spf13/viper"
)

type Logging struct {
	Human bool
	Level string
}

type MQTT struct {
	ClientName  string
	Brokers     []string
	Username    string
	Password    string
	KeepAlive   time.Duration
	PingTimeout time.Duration
}

type HTTP struct {
	Listen string
}

type Hardware struct {
	TamperPin           int
	TamperPollHz        int
	TamperInvert        bool     // true = normally-open switch (invert active-low logic)
	RelayLabels         []string // optional display labels for relays 1-4
	RelayAddress        uint16
	PiSugarAddress      uint16
	PiSugarPollInterval time.Duration
	PiSugarEnabled      bool
}

type Chrony struct {
	Enabled      bool
	PollInterval time.Duration
}

type Config struct {
	Logging  Logging
	MQTT     MQTT
	HTTP     HTTP
	Hardware Hardware
	Chrony   Chrony
}

func Load() (*Config, error) {
	v := viper.New()
	v.SetConfigName("config")
	v.SetConfigType("toml")
	v.AddConfigPath(".")

	if home, err := os.UserHomeDir(); err == nil {
		v.AddConfigPath(home + "/.glowcontrol/")
	}

	v.AddConfigPath("/etc/glowcontrol/")

	setDefaults(v)

	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	if err := v.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return nil, err
		}

		slog.Info("no config file found, using defaults")
	} else {
		slog.Info("loaded config", "file", v.ConfigFileUsed())
	}

	return &Config{
		Logging: Logging{
			Human: v.GetBool("Logging.Human"),
			Level: v.GetString("Logging.Level"),
		},
		MQTT: MQTT{
			ClientName:  v.GetString("MQTT.ClientName"),
			Brokers:     toStringSlice(v.Get("MQTT.Brokers")),
			Username:    v.GetString("MQTT.Username"),
			Password:    v.GetString("MQTT.Password"),
			KeepAlive:   v.GetDuration("MQTT.KeepAlive"),
			PingTimeout: v.GetDuration("MQTT.PingTimeout"),
		},
		HTTP: HTTP{
			Listen: v.GetString("HTTP.Listen"),
		},
		Hardware: Hardware{
			TamperPin:           v.GetInt("Hardware.TamperPin"),
			TamperPollHz:        v.GetInt("Hardware.TamperPollHz"),
			TamperInvert:        v.GetBool("Hardware.TamperInvert"),
			RelayLabels:         toStringSlice(v.Get("Hardware.RelayLabels")),
			RelayAddress:        uint16(v.GetInt("Hardware.RelayAddress")),
			PiSugarAddress:      uint16(v.GetInt("Hardware.PiSugarAddress")),
			PiSugarPollInterval: v.GetDuration("Hardware.PiSugarPollInterval"),
			PiSugarEnabled:      v.GetBool("Hardware.PiSugarEnabled"),
		},
		Chrony: Chrony{
			Enabled:      v.GetBool("Chrony.Enabled"),
			PollInterval: v.GetDuration("Chrony.PollInterval"),
		},
	}, nil
}

// toStringSlice converts whatever go-toml v2 hands back for a TOML array into
// a plain []string. GetStringSlice relies on cast which doesn't always handle
// the []interface{} that go-toml v2 produces.
func toStringSlice(raw any) []string {
	switch val := raw.(type) {
	case []string:
		return val
	case []interface{}:
		out := make([]string, len(val))
		for i, item := range val {
			out[i] = fmt.Sprintf("%v", item)
		}

		return out
	}

	return nil
}

func setDefaults(v *viper.Viper) {
	v.SetDefault("Logging.Human", false)
	v.SetDefault("Logging.Level", "info")
	v.SetDefault("MQTT.ClientName", "glowcontrol")
	v.SetDefault("MQTT.Brokers", []string{"tcp://localhost:1883"})
	v.SetDefault("MQTT.Username", "")
	v.SetDefault("MQTT.Password", "")
	v.SetDefault("MQTT.KeepAlive", "60s")
	v.SetDefault("MQTT.PingTimeout", "1s")
	v.SetDefault("HTTP.Listen", ":8080")
	v.SetDefault("Hardware.TamperPin", 17)
	v.SetDefault("Hardware.TamperPollHz", 50)
	v.SetDefault("Hardware.TamperInvert", false)
	v.SetDefault("Hardware.RelayAddress", 16)
	v.SetDefault("Hardware.PiSugarAddress", 87)
	v.SetDefault("Hardware.PiSugarPollInterval", "30s")
	v.SetDefault("Hardware.PiSugarEnabled", true)
	v.SetDefault("Chrony.Enabled", false)
	v.SetDefault("Chrony.PollInterval", "10s")
}
