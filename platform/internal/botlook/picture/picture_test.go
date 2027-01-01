package picture_test

import (
	"bytes"
	"image/png"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/botlook/picture"
)

// The screens pick the same one: these are of `defaultBotLook` in lib/design
// of garamsh/garam.
func TestOf_PicksTheCharacterTheScreensPick(t *testing.T) {
	for id, want := range map[string]botlook.Look{
		"grn:acme/iam/bot/a":     {Color: "teal", Head: "antenna", Tool: "magnifier"},
		"grn:acme/iam/bot/b":     {Color: "orange", Head: "hardhat", Tool: "wrench"},
		"grn:acme/iam/bot/reg-1": {Color: "lime", Head: "cap"},
		"grn:globex/iam/bot/0193a5c2-77aa-7000-8000-000000000001": {Color: "indigo", Head: "headset"},
		"grn:acme/iam/bot/f": {Color: "amber", Face: "glasses", Tool: "clipboard"},
	} {
		assert.Equal(t, want, picture.Of(botlook.Look{}, id), id)
	}
}

func TestOf_TakesFromTheCharacterWhatTheKitDoesNotHold(t *testing.T) {
	const id = "grn:acme/iam/bot/a"
	own := picture.Of(botlook.Look{}, id)
	assert.Equal(t, botlook.Look{Color: "rose"}, picture.Of(botlook.Look{Color: "rose"}, id), "an empty slot stays empty")
	assert.Equal(t, botlook.Look{Color: own.Color, Head: own.Head, Face: own.Face, Tool: own.Tool},
		picture.Of(botlook.Look{Color: "mint", Head: "beret", Face: "monocle", Tool: "sword"}, id))
}

func TestDraw_DrawsEveryPartOnNothing(t *testing.T) {
	plain, err := picture.Draw(botlook.Look{Color: "indigo"})
	require.NoError(t, err)
	drawn, err := png.Decode(bytes.NewReader(plain))
	require.NoError(t, err)
	assert.Equal(t, 192, drawn.Bounds().Dx())
	assert.Equal(t, 192, drawn.Bounds().Dy())
	_, _, _, alpha := drawn.At(0, 0).RGBA()
	assert.Zero(t, alpha, "nothing is behind the bot")
	seen := map[string]bool{string(plain): true}
	for _, l := range []botlook.Look{{Color: "amber"}, {Color: "teal"}, {Color: "orange"}, {Color: "rose"}, {Color: "lime"},
		{Color: "indigo", Head: "headset"}, {Color: "indigo", Head: "hardhat"}, {Color: "indigo", Head: "cap"},
		{Color: "indigo", Head: "beanie"}, {Color: "indigo", Head: "antenna"}, {Color: "indigo", Face: "glasses"},
		{Color: "indigo", Tool: "clipboard"}, {Color: "indigo", Tool: "magnifier"}, {Color: "indigo", Tool: "wrench"},
		{Color: "indigo", Tool: "pencil"}} {
		b, err := picture.Draw(l)
		require.NoError(t, err, "%+v", l)
		assert.False(t, seen[string(b)], "%+v is drawn", l)
		seen[string(b)] = true
	}
	_, err = picture.Draw(botlook.Look{Color: "../kit"})
	assert.Error(t, err)
}
