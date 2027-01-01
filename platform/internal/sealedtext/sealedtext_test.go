package sealedtext_test

import (
	"bytes"
	"context"
	"log/slog"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/ca"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/sealedtext"
	"github.com/garamsh/garam/lib/errorx"
)

const (
	acme  = "grn:root/iam/org/acme"
	other = "grn:root/iam/org/other"
	said  = "zqsecretqz said"
)

var errGone = errorx.New(errorx.KindUnavailable, "no key")

// orgKeys are the space keys of a transaction, every version of every
// organization's but those in gone.
type orgKeys struct {
	t    *testing.T
	ring *seal.Keyring
	// wrapped are the keys made so far.
	wrapped map[seal.Owner]map[int32]string
	gone    map[string]bool
	asked   []string
}

func newOrgKeys(t *testing.T) *orgKeys {
	t.Helper()
	sealer, err := ca.NewAESGCMSealer(bytes.Repeat([]byte{7}, ca.KeySize))
	require.NoError(t, err)
	return &orgKeys{t: t, ring: seal.NewKeyring(seal.NewFileRoot(sealer)), wrapped: map[seal.Owner]map[int32]string{}, gone: map[string]bool{}}
}

func (k *orgKeys) Write(ctx context.Context, owner seal.Owner) (seal.SpaceKey, error) {
	return k.Version(ctx, owner, 1)
}

func (k *orgKeys) Version(ctx context.Context, owner seal.Owner, version int32) (seal.SpaceKey, error) {
	k.asked = append(k.asked, owner.GRN)
	if k.gone[owner.GRN] {
		return seal.SpaceKey{}, errGone
	}
	if k.wrapped[owner] == nil {
		k.wrapped[owner] = map[int32]string{}
	}
	if k.wrapped[owner][version] == "" {
		w, err := k.ring.New(ctx, owner, version)
		require.NoError(k.t, err)
		k.wrapped[owner][version] = w
	}
	return k.ring.Open(ctx, owner, version, k.wrapped[owner][version])
}

func (k *orgKeys) SealsWords() bool { return k.ring.SealsWords() }

func place() sealedtext.Place {
	return sealedtext.Place{Org: acme, ID: uuid.MustParse("c0000000-0000-4000-8000-000000000001"), Column: "letters.body", Row: "ada bob"}
}

func open(t *testing.T, keys seal.Keys, at sealedtext.Place, text sealedtext.Text) sealedtext.Opened {
	t.Helper()
	got, err := sealedtext.Open(t.Context(), keys, sealedtext.Kept{Place: at, Text: text})
	require.NoError(t, err)
	require.Len(t, got, 1)
	return got[0]
}

// TestOpen_ATextOpensOnlyWhereItWasSealed opens a text at its place,
// the control, and at every other. The log names where a text does not
// open and never what it says.
func TestOpen_ATextOpensOnlyWhereItWasSealed(t *testing.T) {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })
	keys, at := newOrgKeys(t), place()
	kept, err := sealedtext.Seal(t.Context(), keys, at, said)
	require.NoError(t, err)
	assert.Empty(t, kept.Plain)
	assert.EqualValues(t, 1, kept.Version)
	assert.NotContains(t, string(kept.Sealed), said)
	assert.Equal(t, sealedtext.Opened{Text: said}, open(t, keys, at, kept))
	require.Empty(t, log.String())

	for name, move := range map[string]func(p *sealedtext.Place, k *sealedtext.Text){
		"another organization": func(p *sealedtext.Place, _ *sealedtext.Text) { p.Org = other },
		"another row":          func(p *sealedtext.Place, _ *sealedtext.Text) { p.ID = uuid.New() },
		"another column":       func(p *sealedtext.Place, _ *sealedtext.Text) { p.Column = "letters.subject" },
		"another recipient":    func(p *sealedtext.Place, _ *sealedtext.Text) { p.Row = "ada eve" },
		"another version":      func(_ *sealedtext.Place, k *sealedtext.Text) { k.Version = 2 },
		"a changed byte": func(_ *sealedtext.Place, k *sealedtext.Text) {
			k.Sealed = bytes.Clone(k.Sealed)
			k.Sealed[len(k.Sealed)-1] ^= 1
		},
		"nothing": func(_ *sealedtext.Place, k *sealedtext.Text) { k.Sealed = nil },
	} {
		p, k := at, kept
		move(&p, &k)
		log.Reset()
		assert.Equal(t, sealedtext.Opened{Unreadable: true}, open(t, keys, p, k), name)
		assert.Contains(t, log.String(), p.ID.String(), name)
		assert.NotContains(t, log.String(), "zqsecretqz", name)
	}
}

// TestOpen_AMessageAndAPageShareNoKey holds that a value sealed for a
// page of the same identifier and place opens as no message, nor the
// other way.
func TestOpen_AMessageAndAPageShareNoKey(t *testing.T) {
	keys, at := newOrgKeys(t), place()
	key, err := keys.Write(t.Context(), seal.Owner{GRN: acme})
	require.NoError(t, err)
	page, err := key.Page(at.ID.String())
	require.NoError(t, err)
	spot := seal.Place{Column: at.Column, Row: at.Row}
	ofPage, err := page.Seal(spot, []byte(said))
	require.NoError(t, err)
	opened, err := page.Open(spot, ofPage)
	require.NoError(t, err)
	require.Equal(t, said, string(opened))
	assert.True(t, open(t, keys, at, sealedtext.Text{Sealed: ofPage, Version: 1}).Unreadable)

	message, err := sealedtext.Seal(t.Context(), keys, at, said)
	require.NoError(t, err)
	_, err = page.Open(spot, message.Sealed)
	assert.ErrorIs(t, err, seal.ErrSealed)
}

// TestOpen_ATextInPlaintextAsksForNoKey reads rows of both forms, one
// of them empty, while no key can be had and while one can.
func TestOpen_ATextInPlaintextAsksForNoKey(t *testing.T) {
	keys, at := newOrgKeys(t), place()
	empty, err := sealedtext.Seal(t.Context(), keys, at, "")
	require.NoError(t, err)
	assert.Equal(t, sealedtext.Opened{}, open(t, keys, at, empty))

	keys.gone[acme], keys.asked = true, nil
	assert.Equal(t, sealedtext.Opened{Text: said}, open(t, keys, at, sealedtext.Text{Plain: said}))
	assert.Empty(t, keys.asked)
	_, err = sealedtext.Open(t.Context(), keys, sealedtext.Kept{Place: at, Text: empty})
	assert.ErrorIs(t, err, errGone, "a sealed one needs its key")
}

// TestOpen_AsksForEveryKeyBeforeItFails holds that a list over several
// organizations asks for each one's key once, a missing one first, and
// that one text that does not open keeps none of the others back.
func TestOpen_AsksForEveryKeyBeforeItFails(t *testing.T) {
	keys := newOrgKeys(t)
	var list []sealedtext.Kept
	for _, org := range []string{acme, other, acme, "grn:root/iam/org/third"} {
		at := place()
		at.Org, at.ID = org, uuid.New()
		text, err := sealedtext.Seal(t.Context(), keys, at, said+" "+org)
		require.NoError(t, err)
		list = append(list, sealedtext.Kept{Place: at, Text: text})
	}
	keys.gone[acme], keys.asked = true, nil
	_, err := sealedtext.Open(t.Context(), keys, list...)
	require.ErrorIs(t, err, errGone)
	assert.Equal(t, []string{acme, other, "grn:root/iam/org/third"}, keys.asked)

	keys.gone[acme] = false
	list[1].ID = uuid.New()
	got, err := sealedtext.Open(t.Context(), keys, list...)
	require.NoError(t, err)
	assert.Equal(t, []sealedtext.Opened{
		{Text: said + " " + acme}, {Unreadable: true}, {Text: said + " " + acme}, {Text: said + " grn:root/iam/org/third"},
	}, got)
}

// TestSeal_RefusesRatherThanKeepPlaintext holds that no error comes
// with a text: neither one without a key, nor one for what a text
// column refuses.
func TestSeal_RefusesRatherThanKeepPlaintext(t *testing.T) {
	keys, at := newOrgKeys(t), place()
	_, err := sealedtext.Seal(t.Context(), keys, at, "한글 and 🙂")
	require.NoError(t, err)
	for name, s := range map[string]string{"NUL": "a\x00b", "broken UTF-8": "a\xffb"} {
		got, err := sealedtext.Seal(t.Context(), keys, at, s)
		assert.ErrorIs(t, err, seal.ErrText, name)
		assert.Zero(t, got, name)
	}
	keys.gone[acme] = true
	got, err := sealedtext.Seal(t.Context(), keys, at, said)
	assert.ErrorIs(t, err, errGone)
	assert.Zero(t, got)
}

// TestReady_AsksForEveryKeyBeforeItFails asks once for each owner, past
// the one whose key cannot be had, which it names.
func TestReady_AsksForEveryKeyBeforeItFails(t *testing.T) {
	keys, at, theirs := newOrgKeys(t), place(), place()
	theirs.Org = other
	require.NoError(t, sealedtext.Ready(t.Context(), keys))
	keys.gone[acme] = true
	err := sealedtext.Ready(t.Context(), keys, at, at, theirs)
	require.ErrorIs(t, err, errGone)
	assert.ErrorContains(t, err, acme)
	assert.Equal(t, []string{acme, other}, keys.asked)
}
