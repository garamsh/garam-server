package integration_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/botlook"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	"github.com/garamsh/garam-server/platform/internal/contact"
	contactpg "github.com/garamsh/garam-server/platform/internal/contact/postgres"
)

// TestDeclaredBotLook_IsAnsweredWithTheBot keeps a declared bot's look
// beside its declaration (ADR-0438) and reads it back from the lists
// that show the bot and a seat's bot. A deleted declaration has no place
// to set one on.
func TestDeclaredBotLook_IsAnsweredWithTheBot(t *testing.T) {
	ctx := context.Background()
	w := newMailWorld(t, "botlook")
	s := botpg.New(w.pool, keySpace(t, w.pool))
	look := botlook.Look{Color: "mint", Tool: "wrench"}

	place, err := s.PlaceOfDeclaredBot(ctx, w.org, w.declared)
	require.NoError(t, err)
	_, err = s.PlaceOfDeclaredBot(ctx, grnOf("org", "botlook-other"), w.declared)
	assert.ErrorIs(t, err, bot.ErrDeclarationNotFound, "another organization's")
	require.NoError(t, s.SetDeclaredBotLook(ctx, w.org, w.declared, botlook.Look{Color: "coral"}))
	require.NoError(t, s.SetDeclaredBotLook(ctx, w.org, w.declared, look), "it replaces the one kept")
	w.exec(t, `UPDATE registered_bots SET look = '{"color":"sky"}' WHERE grn = $1`, w.registered.String())

	entries, err := contactpg.New(w.pool, keySpace(t, w.pool)).Entries(ctx, w.org, contact.Selection{Every: true})
	require.NoError(t, err)
	all := byID(entries)
	assert.Equal(t, look, all[w.declared.String()].Look)
	assert.Equal(t, botlook.Look{Color: "sky"}, all[w.seatOf(w.registered).String()].Look)
	assert.True(t, all[w.second.String()].Look.IsZero())

	bots, err := chatpg.New(w.pool, keySpace(t, w.pool)).Bots(ctx, w.org)
	require.NoError(t, err)
	drawn := map[string]botlook.Look{}
	for _, b := range bots {
		drawn[b.GRN] = b.Look
	}
	assert.Equal(t, look, drawn[w.declared.String()])

	_, err = s.Tombstone(ctx, place, w.declared.Identifier)
	require.NoError(t, err)
	_, err = s.PlaceOfDeclaredBot(ctx, w.org, w.declared)
	assert.ErrorIs(t, err, bot.ErrDeclarationNotFound)
}
