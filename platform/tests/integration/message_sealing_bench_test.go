package integration_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/chat"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/registration"
)

// BenchmarkMessageReads measures a page of 200 chat messages of a
// kilobyte, half of them quoting the one before, and as many letters of
// a bot's as one read answers, sealed and in plaintext:
//
//	go test -run '^$' -bench MessageReads -benchtime 0.3s \
//	  ./tests/integration
func BenchmarkMessageReads(b *testing.B) {
	const page = 200
	ctx := context.Background()
	w := newRegistrationWorld(b, "messagebench")
	docs := documentpg.New(w.pool, yjsEngine(b), spaceKeys(b))
	chats := chatpg.New(w.pool, docs)
	ada := w.owner.String()
	says := func(i int) string { return fmt.Sprintf("%d ", i) + strings.Repeat("Ship it on Friday. ", 53) }
	bot, err := w.store.Request(ctx, w.org, w.owner, offer)
	require.NoError(b, err)
	_, err = w.store.Approve(ctx, bot.GRN, bot.SoulVersion)
	require.NoError(b, err)
	last := ""
	for i := range page {
		d := chat.Draft{To: bot.GRN.String(), Body: says(i)}
		if i%2 == 1 {
			d.RepliedTo = last
		}
		m, err := chats.Post(ctx, w.org, ada, false, d)
		require.NoError(b, err)
		last = m.ID
	}
	for i := range registration.MaxMail {
		_, err := w.store.Send(ctx, bot.GRN, w.sender, says(i))
		require.NoError(b, err)
	}
	measure := func(state string) {
		_, err := w.pool.Exec(ctx, `VACUUM ANALYZE org_messages, registered_bot_mail`)
		require.NoError(b, err)
		b.Run(state+"/a page of a chat", func(b *testing.B) {
			for b.Loop() {
				got, err := chats.Messages(ctx, w.org, ada, bot.GRN.String(), false, listfilter.Page{Size: page})
				require.NoError(b, err)
				require.Len(b, got.Messages, page)
			}
		})
		b.Run(state+"/a bot's mail", func(b *testing.B) {
			for b.Loop() {
				got, err := w.store.Waiting(ctx, bot.GRN, listfilter.Filter{Limit: registration.MaxMail})
				require.NoError(b, err)
				require.Len(b, got, registration.MaxMail)
			}
		})
	}
	// Taken in turns, so what else the machine does falls on both.
	for range 3 {
		measure("sealed")
		require.NoError(b, docs.Unseal(ctx))
		measure("plaintext")
		require.NoError(b, docs.Seal(ctx))
	}
}
