package mqtt

// HA autodiscovery struct definitions and device class constants.

const (
	dcTamper          = "tamper"
	dcBattery         = "battery"
	dcVoltage         = "voltage"
	dcBatteryCharging = "battery_charging"
	dcPlug            = "plug"
)

type haDevice struct {
	Name         string   `json:"name"`
	Manufacturer string   `json:"manufacturer"`
	Model        string   `json:"model"`
	HWVersion    string   `json:"hw_version"`
	SWVersion    string   `json:"sw_version"`
	Identifiers  []string `json:"identifiers"`
}

type haBase struct {
	AvailabilityTopic string    `json:"availability_topic"`
	PayloadOn         string    `json:"payload_on"`
	PayloadOff        string    `json:"payload_off"`
	ValueTemplate     string    `json:"value_template"`
	UniqueID          string    `json:"unique_id"`
	Name              string    `json:"name"`
	StateTopic        string    `json:"state_topic"`
	Device            *haDevice `json:"device"`
}

type haBinarySensor struct {
	haBase
	DeviceClass string `json:"device_class"`
}

type haSwitch struct {
	haBase
	StateOn      string `json:"state_on"`
	StateOff     string `json:"state_off"`
	CommandTopic string `json:"command_topic"`
	ForceUpdate  bool   `json:"force_update"`
}

type haSensor struct {
	haBase
	DeviceClass       string `json:"device_class"`
	UnitOfMeasurement string `json:"unit_of_measurement"`
}
