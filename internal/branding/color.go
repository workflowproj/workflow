package branding

import (
	"fmt"
	"math"
	"strconv"
)

// A brand colour is used as chosen where it is readable, and moved towards black or white
// just far enough where it is not: 4.5:1 against the surface it sits on, which is also what
// white (or, in dark mode, near-black) text on a button of that colour then has. The UI does
// the same sums in web/src/lib/brand.ts; keep the two alike.

const (
	lightSurface = "#ffffff"
	darkSurface  = "#171a20"
	minContrast  = 4.5
)

type rgb struct{ r, g, b float64 }

func parse(hex string) rgb {
	v, _ := strconv.ParseUint(hex[1:], 16, 32)
	return rgb{float64(v >> 16 & 0xff), float64(v >> 8 & 0xff), float64(v & 0xff)}
}

func (c rgb) hex() string {
	return fmt.Sprintf("#%02x%02x%02x", int(math.Round(c.r)), int(math.Round(c.g)), int(math.Round(c.b)))
}

func (c rgb) luminance() float64 {
	f := func(v float64) float64 {
		v /= 255
		if v <= 0.03928 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*f(c.r) + 0.7152*f(c.g) + 0.0722*f(c.b)
}

func contrast(a, b rgb) float64 {
	la, lb := a.luminance(), b.luminance()
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func mix(a, b rgb, t float64) rgb {
	return rgb{a.r + (b.r-a.r)*t, a.g + (b.g-a.g)*t, a.b + (b.b-a.b)*t}
}

// toward moves a colour towards a target until it contrasts enough with a surface.
func toward(c, target, surface rgb) rgb {
	for t := 0.0; t <= 1.0; t += 0.02 {
		if m := mix(c, target, t); contrast(m, surface) >= minContrast {
			return m
		}
	}
	return target
}

// OnLight is a colour made readable on a light surface (and under white text).
func OnLight(hex string) string {
	return toward(parse(hex), rgb{0, 0, 0}, parse(lightSurface)).hex()
}

// OnDark is a colour made readable on a dark surface (and under near-black text).
func OnDark(hex string) string {
	return toward(parse(hex), rgb{255, 255, 255}, parse(darkSurface)).hex()
}
