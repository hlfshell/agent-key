package main

import (
	"time"

	"agentkey/internal/attention"
)

// Dashboard colors are 0xRRGGBB. Adjust the NeoPixel separately in firmware/key_lights.py.
const (
	background = 0xf0f3f9
	surface    = 0xffffff
	ink        = 0x17243c
	muted      = 0x56657f
	accent     = 0x3253dc

	buttonBackground = 0xe8eefc
	buttonInk        = 0x264d9d
	focusRing        = 0x6e96ef
	selectedSurface  = 0xe1eaff

	redLight       = 0xe5484d
	blueLight      = 0x3e63dd
	attentionLight = 0xf5a524
)

func statusLight(state attention.State) (color uint32, intensity float64) {
	now := time.Now().UnixMilli()
	switch state {
	case attention.Waiting:
		if now%1600 < 880 {
			return attentionLight, 1
		}
		return attentionLight, .26
	case attention.Working:
		return blueLight, 1
	case attention.Finished:
		phase := now % 3000
		return blueLight, .34 + float64(min(phase, 3000-phase))*.66/1500
	case attention.Idle:
		return redLight, 1
	default:
		if now%2200 < 1210 {
			return redLight, 1
		}
		return redLight, .20
	}
}
