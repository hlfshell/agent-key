// Package lights defines desktop preferences and converts display RGB to NeoPixel PWM.
package lights

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"agentkey/internal/attention"
)

type Style struct {
	RGB        string `json:"rgb"`
	Effect     string `json:"effect"`
	Period     int    `json:"period_ms"`
	Brightness int    `json:"brightness"`
	Press      string `json:"press"`
}

type Config struct {
	States map[attention.State]Style `json:"states"`
	Gamma  float64                   `json:"gamma"`
	Gain   [3]float64                `json:"gain"`
}

func Defaults() Config {
	return Config{Gamma: 2.6, Gain: [3]float64{1, 1, 1}, States: map[attention.State]Style{
		attention.Disconnected: {"#E5484D", "blink", 2200, 60, "dashboard"},
		attention.Idle:         {"#E5484D", "solid", 2200, 45, "priority"},
		attention.Working:      {"#3E63DD", "solid", 2200, 70, "priority"},
		attention.Waiting:      {"#F5A524", "blink", 1600, 100, "priority"},
		attention.Finished:     {"#3E63DD", "pulse", 3000, 85, "priority"},
	}}
}

func (c Config) Validate() error {
	if !(c.Gamma >= 1 && c.Gamma <= 4) {
		return fmt.Errorf("gamma must be between 1 and 4")
	}
	for _, gain := range c.Gain {
		if !(gain >= 0.1 && gain <= 2) {
			return fmt.Errorf("each channel gain must be between 0.1 and 2")
		}
	}
	if len(c.States) != len(Defaults().States) {
		return fmt.Errorf("expected five light states")
	}
	for state := range Defaults().States {
		style := c.States[state]
		if _, ok := rgb(style.RGB); !ok {
			return fmt.Errorf("%s requires a six-digit RGB color", state)
		}
		if style.Period < 400 || style.Period > 6000 || style.Period%100 != 0 || style.Brightness < 5 || style.Brightness > 100 {
			return fmt.Errorf("%s has an invalid cycle length or brightness", state)
		}
		switch style.Effect {
		case "solid", "blink", "pulse", "double", "off":
		default:
			return fmt.Errorf("%s has an unknown effect", state)
		}
		switch style.Press {
		case "dashboard", "priority", "all", "waiting", "finished", "none":
		default:
			return fmt.Errorf("%s has an unknown press action", state)
		}
	}
	return nil
}

func rgb(value string) (uint32, bool) {
	if len(value) != 7 || !strings.HasPrefix(value, "#") {
		return 0, false
	}
	n, err := strconv.ParseUint(value[1:], 16, 24)
	return uint32(n), err == nil
}

// Frame uses the Adafruit gamma8 convention with adjustable per-channel gain.
// The NeoPixel's own brightness is left at 1 to avoid compounding dimming.
func (c Config) Frame(style Style) string {
	desired, _ := rgb(style.RGB)
	var pwm uint32
	for i, shift := range []uint{16, 8, 0} {
		channel := float64(desired>>shift&255) * float64(style.Brightness) / 25500
		value := math.Round(255 * math.Pow(channel, c.Gamma) * c.Gain[i])
		pwm |= uint32(min(255, value)) << shift
	}
	return fmt.Sprintf("rgb %06X %s %d", pwm, style.Effect, style.Period)
}
