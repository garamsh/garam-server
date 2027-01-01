// Package picture draws a bot for a place that draws nothing itself, as the
// screens' kit does (`lib/design` of garamsh/garam, BotAvatar): the same
// parts on the same canvas, and the same character for a bot nobody
// decorated. The files of kit are copies of that kit's.
package picture

import (
	"bytes"
	"embed"
	"image"
	"image/png"
	"slices"

	"golang.org/x/image/draw"
	"golang.org/x/image/webp"

	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam/lib/errorx"
)

//go:embed kit/*.webp
var kit embed.FS

// side is the picture's width and height: twice what Slack shows it at.
const side = 192

// The names the kit has a part for, in the order its own lists have them.
var (
	colors = []string{"indigo", "amber", "teal", "orange", "rose", "lime"}
	heads  = []string{"headset", "hardhat", "cap", "beanie", "antenna"}
	faces  = []string{"glasses"}
	tools  = []string{"clipboard", "magnifier", "wrench", "pencil"}
)

// characters are the ready-made looks in the kit's order, which a bot's ID
// picks from.
var characters = []botlook.Look{
	{Color: "indigo", Head: "headset"},
	{Color: "amber", Face: "glasses", Tool: "clipboard"},
	{Color: "teal", Head: "antenna", Tool: "magnifier"},
	{Color: "orange", Head: "hardhat", Tool: "wrench"},
	{Color: "rose", Head: "beanie", Tool: "pencil"},
	{Color: "lime", Head: "cap"},
}

// Of is the look a screen draws the bot with: saved, with each part the kit
// does not hold taken from the character the bot's ID picks, and that
// character where nothing was saved.
func Of(saved botlook.Look, botID string) botlook.Look {
	// 32-bit FNV-1a, of characters that are all ASCII.
	hash := uint32(0x811c9dc5)
	for i := range len(botID) {
		hash = (hash ^ uint32(botID[i])) * 0x01000193
	}
	own := characters[hash%uint32(len(characters))] //nolint:gosec // six
	if saved.IsZero() {
		return own
	}
	held := func(part string, parts []string, otherwise string) string {
		if part == "" || slices.Contains(parts, part) {
			return part
		}
		return otherwise
	}
	out := botlook.Look{Color: own.Color, Head: held(saved.Head, heads, own.Head), Face: held(saved.Face, faces, own.Face),
		Tool: held(saved.Tool, tools, own.Tool)}
	if slices.Contains(colors, saved.Color) {
		out.Color = saved.Color
	}
	return out
}

// Draw draws look, which Of answered, as a PNG on nothing.
func Draw(look botlook.Look) ([]byte, error) {
	to := image.NewRGBA(image.Rect(0, 0, side, side))
	// In the order they are stacked, the body at the bottom.
	for _, layer := range []struct{ slot, part string }{
		{"body", look.Color}, {"face", look.Face}, {"head", look.Head}, {"hand", look.Tool},
	} {
		if layer.part == "" {
			continue
		}
		file, err := kit.ReadFile("kit/" + layer.slot + "-" + layer.part + ".webp")
		if err != nil {
			return nil, errorx.Wrap(err, "a bot's look names a part the kit does not hold", errorx.KindInternal)
		}
		from, err := webp.Decode(bytes.NewReader(file))
		if err != nil {
			return nil, errorx.Wrap(err, "read a part of a bot's picture", errorx.KindInternal)
		}
		draw.BiLinear.Scale(to, to.Bounds(), from, from.Bounds(), draw.Over, nil)
	}
	var out bytes.Buffer
	if err := png.Encode(&out, to); err != nil {
		return nil, errorx.Wrap(err, "write a bot's picture", errorx.KindInternal)
	}
	return out.Bytes(), nil
}
