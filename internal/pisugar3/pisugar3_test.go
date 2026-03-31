package pisugar3_test

import (
	"errors"
	"testing"

	"periph.io/x/conn/v3/physic"

	"github.com/fremnet/glowcontrol/internal/pisugar3"
)

// mockBus is a minimal i2c.Bus that returns bytes from a register map.
type mockBus struct {
	regs map[byte]byte
	err  error
}

func (m *mockBus) String() string { return "mock" }

func (m *mockBus) SetSpeed(_ physic.Frequency) error { return nil }

func (m *mockBus) Tx(_ uint16, w, r []byte) error {
	if m.err != nil {
		return m.err
	}

	if len(w) > 0 && len(r) > 0 {
		r[0] = m.regs[w[0]]
	}

	return nil
}

func newDev(regs map[byte]byte) *pisugar3.Dev {
	return pisugar3.New(&mockBus{regs: regs}, 0x57)
}

func newErrDev() *pisugar3.Dev {
	return pisugar3.New(&mockBus{err: errors.New("i2c error")}, 0x57)
}

func baseRegs() map[byte]byte {
	return map[byte]byte{
		0x2A: 0x00,
		0x22: 0x00,
		0x23: 0x00,
		0x02: 0x00,
		0x04: 0x28, // 40 + 0 = 0°C baseline
	}
}

func TestPercentage(t *testing.T) {
	regs := baseRegs()
	regs[0x2A] = 0x57 // 87

	r, err := newDev(regs).ReadAll()
	if err != nil {
		t.Fatal(err)
	}

	if r.Percentage != 87 {
		t.Errorf("Percentage = %d, want 87", r.Percentage)
	}
}

func TestVoltage(t *testing.T) {
	regs := baseRegs()
	regs[0x22] = 0x0F
	regs[0x23] = 0xA0 // 0x0FA0 = 4000 -> 4.000 V

	r, err := newDev(regs).ReadAll()
	if err != nil {
		t.Fatal(err)
	}

	if r.Voltage < 3.999 || r.Voltage > 4.001 {
		t.Errorf("Voltage = %f, want ~4.000", r.Voltage)
	}
}

func TestTemperature(t *testing.T) {
	regs := baseRegs()
	regs[0x04] = 0x44 // 68 - 40 = 28°C

	r, err := newDev(regs).ReadAll()
	if err != nil {
		t.Fatal(err)
	}

	if r.Temperature != 28.0 {
		t.Errorf("Temperature = %f, want 28.0", r.Temperature)
	}
}

func TestChargingTrue(t *testing.T) {
	regs := baseRegs()
	regs[0x02] = 0x80 // power input bit set
	regs[0x2A] = 0x50 // 80% - not full

	r, err := newDev(regs).ReadAll()
	if err != nil {
		t.Fatal(err)
	}

	if !r.PowerConnected {
		t.Error("PowerConnected = false, want true")
	}

	if !r.Charging {
		t.Error("Charging = false, want true")
	}
}

func TestChargingFalseWhenFull(t *testing.T) {
	regs := baseRegs()
	regs[0x02] = 0x80 // power input bit set
	regs[0x2A] = 0x64 // 100% - full

	r, err := newDev(regs).ReadAll()
	if err != nil {
		t.Fatal(err)
	}

	if !r.PowerConnected {
		t.Error("PowerConnected = false, want true")
	}

	if r.Charging {
		t.Error("Charging = true, want false (battery full)")
	}
}

func TestOnBattery(t *testing.T) {
	regs := baseRegs()
	regs[0x02] = 0x00 // power input bit clear

	r, err := newDev(regs).ReadAll()
	if err != nil {
		t.Fatal(err)
	}

	if r.PowerConnected {
		t.Error("PowerConnected = true, want false")
	}

	if r.Charging {
		t.Error("Charging = true, want false")
	}
}

func TestIOError(t *testing.T) {
	_, err := newErrDev().ReadAll()
	if err == nil {
		t.Error("expected error from mock bus, got nil")
	}
}
