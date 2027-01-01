package cli

import (
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"

	policyv1 "github.com/garamsh/garam-server/lib/policy-sdk-go/gen/garam/policy/v1"
	"github.com/garamsh/garam-server/platform/internal/asking"
	"github.com/garamsh/garam-server/platform/internal/orgfence"
	orgfencepg "github.com/garamsh/garam-server/platform/internal/orgfence/postgres"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	policydecisiongrpc "github.com/garamsh/garam-server/platform/internal/policydecision/grpc"
	policyfeedgrpc "github.com/garamsh/garam-server/platform/internal/policyfeed/grpc"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	policyrelaygrpc "github.com/garamsh/garam-server/platform/internal/policyrelay/grpc"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam/lib/errorx"
)

// dialPolicyDecisions connects the decision client a send is asked
// through, over the address and credentials the feed delivers with
// (ADR-0168). Unlike the feed, a send has no deployment without a
// policy service: nothing else decides it, so an unset address is
// refused here, by name, rather than every send failing later. The
// returned function closes the connection.
func dialPolicyDecisions() (policydecision.Service, func(), error) {
	conn, err := dialPolicyConn()
	if err != nil {
		return nil, nil, err
	}
	return asking.Service(policydecisiongrpc.New(policyv1.NewPolicyServiceClient(conn))),
		func() { _ = conn.Close() }, nil
}

// dialPolicyClients connects, over one connection, the decision client
// and the client that relays an organization's role links, guardrails
// and permits to the policy service (ADR-0169). The returned function
// closes the connection.
func dialPolicyClients() (policydecision.Service, *policyrelaygrpc.Client, func(), error) {
	conn, err := dialPolicyConn()
	if err != nil {
		return nil, nil, nil, err
	}
	client := policyv1.NewPolicyServiceClient(conn)
	return asking.Service(policydecisiongrpc.New(client)), policyrelaygrpc.New(client),
		func() { _ = conn.Close() }, nil
}

// countedRelay is relay with every write counted in pool (ADR-0473).
func countedRelay(relay policyrelay.Service, pool *pgxpool.Pool) policyrelay.Service {
	return orgfence.Counted(relay, newOrgFences(pool))
}

// newOrgFences keeps how often each organization was changed. A write of
// the policy service that was not answered by its deadline is waited for
// a little longer: the service may have made it.
func newOrgFences(pool *pgxpool.Pool) *orgfencepg.Store {
	return orgfencepg.New(pool, policyfeedgrpc.CallTimeout+5*time.Second)
}

func dialPolicyConn() (*grpc.ClientConn, error) {
	cfg, err := readPolicyDeliveryConfig()
	if err != nil {
		return nil, err
	}
	if cfg == nil {
		return nil, errorx.New(errorx.KindInvalidArgument,
			string(envPolicyAddr)+" is required: the policy service decides every send and every policy write")
	}
	key, err := signer.LoadKey(cfg.keyFile)
	if err != nil {
		return nil, errorx.Wrap(err, string(envPolicySigningKeyFile))
	}
	return policyfeedgrpc.Dial(cfg.addr, cfg.caFile, cfg.issuer, key)
}
