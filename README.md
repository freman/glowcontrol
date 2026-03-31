# GlowControl

A Linux daemon that runs on a Raspberry Pi to control garden lights, Christmas lights, and a Christmas FM transmitter - integrating cleanly with Home Assistant and surviving power outages gracefully.

> This is a personal project built around specific hardware I have on my desk. The chances of you having the exact same Pi, relay board, PiSugar, and GPS module in a weatherproof enclosure outside your house are slim - but if you're building something similar, hopefully this serves as a useful example of wiring together I2C hardware, MQTT autodiscovery, SSE, and Home Assistant in Go.

## Why does this exist?

This Pi already lives outside serving a more serious purpose - it's a GPS-disciplined NTP server, keeping accurate time for the local network using a GPS module on GPIO18 (PPS). The PiSugar3 Plus battery backup is there to ride out power outages without losing the NTP service, not just for the lights.

Since the hardware was already in a weatherproof outdoor enclosure with a UPS and spare I2C pins, adding a relay board to control the Christmas setup was the obvious next step. Every year the setup gets a little more elaborate - garden lights, string lights, a low-power FM transmitter broadcasting a Christmas playlist to anyone tuned to the right frequency nearby. All of it needs to turn on at dusk, off at a reasonable hour, and behave sensibly when the power flickers. Doing this with smart plugs and cloud services means the lights go dark whenever the internet has a bad moment. The relay board wired into the same enclosure handles it locally.

The tamper switch is there because the enclosure lives outside and it's useful to know if someone has opened it.

## Hardware

| Component | Interface | Purpose |
|-----------|-----------|---------|
| Raspberry Pi (ARMv7/ARM64) | - | Host |
| GPS module | GPIO 18 (PPS) | Discipline source for NTP server |
| GeeKPi 4-Channel Relay Expansion Board (EP-0099) | I2C (0x10) | Switches for lights and transmitter |
| PiSugar3 Plus UPS | I2C (0x57) | Battery backup - keeps NTP and lights running through outages |
| Tamper switch | GPIO 17 | Detects enclosure opening |

Both I2C devices share the same bus - the EP-0099 at address `0x10` and the PiSugar3 Plus at `0x57`.

## Features

- 4 relay channels controllable via MQTT, REST API, or the web dashboard
- Home Assistant autodiscovery - relays, tamper sensor, and battery all appear automatically
- Battery monitoring - percentage, voltage, temperature, charging state
- Tamper detection with configurable NO/NC switch polarity
- Live web dashboard with SSE - no polling, no page refresh
- Relay state survives daemon restarts - hardware is read on startup, not reset
- Local-first - works without internet, without Home Assistant, without anything except the Pi

## Dashboard

![GlowControl web dashboard](image.jpg)

## Configuration

Copy `config.toml.example` to one of (searched in this order, first match wins):
- `./config.toml`
- `~/.glowcontrol/config.toml`
- `/etc/glowcontrol/config.toml`

Key settings:

```toml
[Hardware]
RelayLabels  = ["Garden Lights", "Christmas Lights", "FM TX", ""]
TamperInvert = false  # true if your switch is normally-open
PiSugarEnabled = true

[Chrony]
Enabled = true  # exposes NTP stats in the dashboard and Home Assistant
```

All keys can also be set via environment variables using `_` as separator (e.g. `MQTT_USERNAME`).

## MQTT Topics

All topics are prefixed with the client name (default: `glowcontrol`).

| Topic | Direction | Description |
|-------|-----------|-------------|
| `glowcontrol/availability` | publish | `online` or `offline` |
| `glowcontrol/switch/{n}/state` | publish | `on` or `off`, n = 1-4 |
| `glowcontrol/switch/{n}/cmd` | subscribe | `on` or `off` |
| `glowcontrol/tamper` | publish | `on` or `off` |
| `glowcontrol/tamper/cmd` | subscribe | `reset` to clear tamper flag |
| `glowcontrol/battery/percentage` | publish | e.g. `87` |
| `glowcontrol/battery/voltage` | publish | e.g. `4.031` |
| `glowcontrol/battery/charging` | publish | `on` or `off` |
| `glowcontrol/battery/power` | publish | `on` or `off` |
| `glowcontrol/refresh` | subscribe | re-publishes all discovery and state |
| `glowcontrol/ntp/reference` | publish | reference source name, e.g. `PPS` |
| `glowcontrol/ntp/stratum` | publish | stratum level, e.g. `1` |
| `glowcontrol/ntp/offset` | publish | system time offset in ms |
| `glowcontrol/ntp/rms_offset` | publish | RMS offset in ms |
| `glowcontrol/ntp/frequency` | publish | frequency error in ppm |
| `glowcontrol/ntp/leap_status` | publish | e.g. `Normal` |

## REST API

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/api/state` | Full state snapshot |
| `GET` | `/api/relay/:n` | Single relay state |
| `POST` | `/api/relay/:n` | Set relay, body `{"on": true}` |
| `POST` | `/api/tamper/reset` | Clear tamper flag |
| `GET` | `/events` | SSE stream |

## Building

Requires Go 1.26.

```bash
# Run tests
make test

# Build for the local machine
make build

# Cross-compile for Raspberry Pi (ARMv7)
make cross
```

The `Makefile` also has `fix` (applies Go 1.26 modernizations) and `lint` targets.

## Running

```bash
./glowcontrol-arm7
```

The daemon expects I2C to be enabled on the Pi (`sudo raspi-config` - Interface Options - I2C) and the running user to have access to `/dev/i2c-*` and `/dev/gpiochip0` (typically via the `i2c` and `gpio` groups).

## Credits

Once again, I borrowed the aid of [Claude](https://claude.ai) (Anthropic) for a bit of the refactoring and 100% of the UI