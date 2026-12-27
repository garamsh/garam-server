package identity

import (
	"context"
	"net/http"

	"github.com/garamsh/garam-server/platform/internal/dpop"
)

// AppSessionPath is where garam's own app signs in, beneath the issuer.
const AppSessionPath = "/v1/auth/app/session"

// SignsInApp reports whether the registered client id names may sign a
// person in from its own screens (ADR-0452).
func (i *Issuer) SignsInApp(id string) bool {
	c, ok := i.client(id)
	return ok && c.InApp && c.Kind == ClientNative
}

// DeviceName trims what an app says it runs on and reports whether it
// is one.
func DeviceName(sent string) (string, bool) { return cleanDeviceName(sent) }

// ProveApp verifies the proof of an app's sign-in and answers the
// thumbprint of the key that signed it, with the errors of a token
// request's proof.
func (i *Issuer) ProveApp(ctx context.Context, proof string) (string, error) {
	if i.proofs == nil {
		return "", dpop.ErrProofInvalid
	}
	return i.proofs.Verify(ctx, proof,
		dpop.Request{Method: http.MethodPost, URL: i.issuer + AppSessionPath, Nonce: true})
}
