package mail_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/mail"
)

type sent []mail.Message

func (s *sent) Send(_ context.Context, m mail.Message) error {
	*s = append(*s, m)
	return nil
}

func TestKeepFrom_SendsNothingFromACompanysDomain(t *testing.T) {
	var out sent
	theirs, failed := false, error(nil)
	sender, err := mail.KeepFrom(&out, "garam <noreply@Garam.example>", func(_ context.Context, domain string) (bool, error) {
		assert.Equal(t, "garam.example", domain)
		return theirs, failed
	})
	require.NoError(t, err)
	require.NoError(t, sender.Send(t.Context(), mail.Message{}))
	theirs = true
	assert.ErrorIs(t, sender.Send(t.Context(), mail.Message{}), mail.ErrNotOwnFrom)
	theirs, failed = false, errors.New("the database is away")
	assert.ErrorIs(t, sender.Send(t.Context(), mail.Message{}), failed)
	assert.Len(t, out, 1)

	_, err = mail.KeepFrom(&out, "nobody", nil)
	assert.Error(t, err)
}
