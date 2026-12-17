package aliasjson

import (
	"math/big"
	"time"
)

// SampleValues is a Values holding one of every alias kind, and its JSON wire form.
func SampleValues() (Values, string) {
	n, _ := new(big.Int).SetString("123456789012345678901234567890", 10)
	return Values{
		Big:        Big(*n),
		BigAgain:   BigAgain(*big.NewInt(12345)),
		Ts:         Ts(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)),
		State:      State(Status_DISABLED),
		Hue:        Hue(Color_blue),
		Plain:      "p",
		Overridden: 7,
		ByState:    map[State]string{State(Status_DISABLED): "off"},
	}, SampleWire
}

const SampleWire = `{
	"big": "123456789012345678901234567890",
	"bigAgain": "12345",
	"ts": "2026-01-02T03:04:05Z",
	"state": "DISABLED",
	"hue": "blue",
	"plain": "p",
	"overridden": 7,
	"byState": {"DISABLED": "off"}
}`
