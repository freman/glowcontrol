package pisugar3

import (
	"fmt"

	"periph.io/x/conn/v3/i2c"
)

const (
	regPercentage  = byte(0x2A)
	regVoltageHi   = byte(0x22)
	regVoltageLo   = byte(0x23)
	regControl     = byte(0x02)
	regTemperature = byte(0x04)

	bitPowerInput = byte(0x80) // bit 7 of control register
)

// Reading holds a full battery status snapshot.
type Reading struct {
	Percentage     int
	Voltage        float64
	Charging       bool
	PowerConnected bool
	Temperature    float64
}

// Dev is a PiSugar3 device on an I2C bus.
type Dev struct {
	dev *i2c.Dev
}

// New creates a Dev for the PiSugar3 at addr on bus.
func New(bus i2c.Bus, addr uint16) *Dev {
	return &Dev{dev: &i2c.Dev{Bus: bus, Addr: addr}}
}

func (d *Dev) readByte(reg byte) (byte, error) {
	buf := [1]byte{}
	if err := d.dev.Tx([]byte{reg}, buf[:]); err != nil {
		return 0, fmt.Errorf("read register 0x%02X: %w", reg, err)
	}

	return buf[0], nil
}

// ReadAll reads all monitored registers and returns a Reading.
func (d *Dev) ReadAll() (*Reading, error) {
	pct, err := d.readByte(regPercentage)
	if err != nil {
		return nil, err
	}

	vhi, err := d.readByte(regVoltageHi)
	if err != nil {
		return nil, err
	}

	vlo, err := d.readByte(regVoltageLo)
	if err != nil {
		return nil, err
	}

	ctrl, err := d.readByte(regControl)
	if err != nil {
		return nil, err
	}

	temp, err := d.readByte(regTemperature)
	if err != nil {
		return nil, err
	}

	voltage := float64(uint16(vhi)<<8|uint16(vlo)) / 1000.0
	powerConnected := ctrl&bitPowerInput != 0
	percentage := int(pct)

	return &Reading{
		Percentage:     percentage,
		Voltage:        voltage,
		Charging:       powerConnected && percentage < 100,
		PowerConnected: powerConnected,
		Temperature:    float64(temp) - 40,
	}, nil
}
