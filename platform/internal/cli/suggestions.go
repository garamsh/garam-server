package cli

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/ca"
	chatpg "github.com/garamsh/garam-server/platform/internal/chat/postgres"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam/lib/errorx"
)

// suggestionCarrier builds what carries suggestions between processes,
// sealed under a secret derived from the token signing key: the one key
// `serve api` and `serve machine` both hold already (ADR-0423).
func suggestionCarrier(pool *pgxpool.Pool) (*chatpg.Suggestions, error) {
	sealer, err := processSealer("garam chat suggestion")
	if err != nil {
		return nil, err
	}
	return chatpg.NewSuggestions(pool, sealer), nil
}

// processSealer builds what seals what one process announces to the
// others, under a secret derived for use from the token signing key: the
// one key `serve api` and `serve machine` both hold already.
func processSealer(use string) (ca.Sealer, error) {
	cfg, err := readPolicyDeliveryConfig()
	if err != nil {
		return nil, err
	}
	if cfg == nil {
		return nil, errorx.New(errorx.KindInvalidArgument, string(envPolicyAddr)+" is required")
	}
	key, err := signer.LoadKey(cfg.keyFile)
	if err != nil {
		return nil, errorx.Wrap(err, string(envPolicySigningKeyFile))
	}
	secret, err := key.Derive(use)
	if err != nil {
		return nil, err
	}
	return ca.NewAESGCMSealer(secret)
}
