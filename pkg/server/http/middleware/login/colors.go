package login

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Colors of the embedded login page as #rgb or #rrggbb. Everything left empty
// keeps its default; the hover, text and link shades of a primary color are
// derived from it.
type Colors struct {
	Light Palette `cfg:"light"`
	// Dark uses the primary color of Light when it has none.
	Dark Palette `cfg:"dark"`
}

type Palette struct {
	Primary      string `cfg:"primary"`
	PrimaryHover string `cfg:"primary_hover"`
	// PrimaryText is the text color on top of Primary.
	PrimaryText string `cfg:"primary_text"`
	Link        string `cfg:"link"`

	// Background is the page, Surface the card and Field the inputs.
	Background string `cfg:"background"`
	Surface    string `cfg:"surface"`
	Field      string `cfg:"field"`
	Hover      string `cfg:"hover"`
	Border     string `cfg:"border"`
	// Divider defaults to Border when only that is set.
	Divider string `cfg:"divider"`
	Text    string `cfg:"text"`
	Muted   string `cfg:"muted"`
}

type rgb [3]float64

var errColor = errors.New("use #rgb or #rrggbb")

var (
	white = rgb{255, 255, 255}
	black = rgb{0, 0, 0}
	// darkInk is the default text color of the light theme.
	darkInk = rgb{17, 24, 39}
	// darkSurface is the default card color of the dark theme.
	darkSurface = rgb{18, 18, 21}
)

func parseColor(value string) (rgb, error) {
	hex, ok := strings.CutPrefix(strings.TrimSpace(value), "#")
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}

	number, err := strconv.ParseUint(hex, 16, 32)
	if !ok || len(hex) != 6 || err != nil {
		return rgb{}, fmt.Errorf("invalid color %q: %w", value, errColor)
	}

	return rgb{float64(number >> 16), float64(number >> 8 & 0xff), float64(number & 0xff)}, nil
}

// String is the space-separated triplet the page's CSS variables expect.
func (c rgb) String() string {
	return fmt.Sprintf("%.0f %.0f %.0f", c[0], c[1], c[2])
}

func (c rgb) mix(other rgb, ratio float64) rgb {
	for i := range c {
		c[i] += (other[i] - c[i]) * ratio
	}

	return c
}

// luminance is the WCAG relative luminance.
func (c rgb) luminance() float64 {
	linear := func(v float64) float64 {
		v /= 255
		if v <= 0.04045 {
			return v / 12.92
		}

		return math.Pow((v+0.055)/1.055, 2.4)
	}

	return 0.2126*linear(c[0]) + 0.7152*linear(c[1]) + 0.0722*linear(c[2])
}

func (c rgb) contrast(other rgb) float64 {
	a, b := c.luminance(), other.luminance()

	return (math.Max(a, b) + 0.05) / (math.Min(a, b) + 0.05)
}

// readableOn moves the color toward target until it reaches the WCAG AA
// contrast for text on the surface.
func (c rgb) readableOn(surface, target rgb) rgb {
	for ratio := 0.0; ratio < 1; ratio += 0.05 {
		if mixed := c.mix(target, ratio); mixed.contrast(surface) >= 4.5 {
			return mixed
		}
	}

	return target
}

// tokens returns the CSS declarations of the light and dark themes.
func (c Colors) tokens() (string, string, error) {
	light, err := c.Light.tokens(white, black)
	if err != nil {
		return "", "", fmt.Errorf("ui.colors.light.%w", err)
	}

	dark := c.Dark
	if dark.Primary == "" {
		dark.Primary = c.Light.Primary
	}

	darkTokens, err := dark.tokens(darkSurface, white)
	if err != nil {
		return "", "", fmt.Errorf("ui.colors.dark.%w", err)
	}

	return light, darkTokens, nil
}

// tokens takes the default surface of the theme and the color its derived
// shades move to.
func (p Palette) tokens(surface, target rgb) (string, error) {
	fields := []struct {
		name  string
		token string
		value string
	}{
		{"primary", "brand", p.Primary},
		{"primary_hover", "brand-hover", p.PrimaryHover},
		{"primary_text", "brand-on", p.PrimaryText},
		{"link", "brand-link", p.Link},
		{"background", "canvas", p.Background},
		{"surface", "surface", p.Surface},
		{"field", "field", p.Field},
		{"hover", "hover", p.Hover},
		{"border", "line", p.Border},
		{"divider", "divider", p.Divider},
		{"text", "ink", p.Text},
		{"muted", "muted", p.Muted},
	}

	colors := make(map[string]rgb, len(fields))
	for _, field := range fields {
		if field.value == "" {
			continue
		}

		color, err := parseColor(field.value)
		if err != nil {
			return "", fmt.Errorf("%s: %w", field.name, err)
		}

		colors[field.token] = color
	}

	derive := func(token string, color rgb) {
		if _, ok := colors[token]; !ok {
			colors[token] = color
		}
	}

	if border, ok := colors["line"]; ok {
		derive("divider", border)
	}

	if primary, ok := colors["brand"]; ok {
		if configured, ok := colors["surface"]; ok {
			surface = configured
		}

		on := white
		if primary.contrast(darkInk) > primary.contrast(white) {
			on = darkInk
		}

		derive("brand-hover", primary.mix(target, 0.12))
		derive("brand-on", on)
		derive("brand-link", primary.readableOn(surface, target))
	}

	var css strings.Builder
	for _, field := range fields {
		if color, ok := colors[field.token]; ok {
			css.WriteString("--" + field.token + ":" + color.String() + ";")
		}
	}

	return css.String(), nil
}
