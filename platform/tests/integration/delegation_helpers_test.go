package integration_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam/lib/grn"
)

const delegatedIdentifier = "https://garam.test/api"

// delegatedKey is the key the case's issuer signs tokens with.
func delegatedKey(t *testing.T) *signer.Key {
	t.Helper()
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(private)
	require.NoError(t, err)
	key, err := signer.ParseKey(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	require.NoError(t, err)
	return key
}

// deskSessionID is that session, by a UUID as garam names each.
const deskSessionID = "5e551011-0000-4000-8000-000000000001"

// deskSessions holds the one session a desktop's delegated tokens
// stand behind.
type deskSessions struct{ owner grn.GRN }

func (deskSessions) Get(context.Context, string) (*authn.Session, error) {
	return nil, authn.ErrSessionNotFound
}

func (s deskSessions) GetByID(_ context.Context, id string) (*authn.Session, error) {
	if id != deskSessionID {
		return nil, authn.ErrSessionNotFound
	}
	return &authn.Session{User: s.owner, ID: id, Kind: authn.SessionCLI, Key: "device-key", ExpiresAt: time.Now().Add(time.Hour)}, nil
}

// deskOrStored is a desktop's one session, and those the store holds.
type deskOrStored struct {
	deskSessions
	stored *authnpg.SessionStore
}

func (s deskOrStored) Get(ctx context.Context, token string) (*authn.Session, error) {
	return s.stored.Get(ctx, token)
}

func (s deskOrStored) GetByID(ctx context.Context, id string) (*authn.Session, error) {
	if id == deskSessionID {
		return s.deskSessions.GetByID(ctx, id)
	}
	return s.stored.GetByID(ctx, id)
}
