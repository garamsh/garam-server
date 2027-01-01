package cli

import (
	"context"
	"errors"
	"log/slog"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/agentemail/nameserver"
	agentemailpg "github.com/garamsh/garam-server/platform/internal/agentemail/postgres"
	"github.com/garamsh/garam-server/platform/internal/agentemail/ses"
	"github.com/garamsh/garam/lib/errorx"
)

const (
	// emailDomainsEvery is how often the domains due a look are asked
	// for. When each is due is the domain's own.
	emailDomainsEvery = time.Minute
	// defaultEmailDomainsPending is how many domains of all
	// organizations wait for their records at once, each of which takes
	// one of the names the mail service allows.
	defaultEmailDomainsPending = 100
	// resolvConf names the name servers of the host.
	resolvConf = "/etc/resolv.conf"
)

// emailDomainsEnv is what a garam that connects domains sets whole.
var emailDomainsEnv = []envName{envEmailDomainsRegion, envEmailDomainsAccessKeyFile, envEmailDomainsSecretKeyFile}

// emailDomainsService connects domains and looks at them.
type emailDomainsService struct {
	Service *agentemail.Service
	looking func(context.Context, func(context.Context) error) error
}

// emailDomains reads the mail service that is told of organizations'
// domains (ADR-0476 decision 3) and answers what connects them, or nil
// where this garam has none.
func emailDomains(pool *pgxpool.Pool) (*emailDomainsService, error) {
	var set, unset []string
	for _, e := range emailDomainsEnv {
		if envOr(e, "") == "" {
			unset = append(unset, string(e))
		} else {
			set = append(set, string(e))
		}
	}
	if len(set) == 0 {
		if envOr(envEmailDomainsMaxPending, "") != "" {
			return nil, errorx.New(errorx.KindInvalidArgument,
				string(envEmailDomainsMaxPending)+" is set without "+string(envEmailDomainsRegion))
		}
		return nil, nil
	}
	if len(unset) > 0 {
		return nil, errorx.New(errorx.KindInvalidArgument,
			"email domains are set in part: "+strings.Join(unset, ", ")+" missing beside "+strings.Join(set, ", "))
	}
	maxPending, err := strconv.Atoi(envOr(envEmailDomainsMaxPending, strconv.Itoa(defaultEmailDomainsPending)))
	if err != nil || maxPending < 1 {
		return nil, errorx.New(errorx.KindInvalidArgument,
			string(envEmailDomainsMaxPending)+" is a whole number of at least 1")
	}
	accessKey, err := credentialFile(envEmailDomainsAccessKeyFile)
	if err != nil {
		return nil, err
	}
	secretKey, err := credentialFile(envEmailDomainsSecretKeyFile)
	if err != nil {
		return nil, err
	}
	// The name garam's own email comes from is nobody's to connect.
	own := ""
	if from := envOr(envMailFrom, ""); from != "" {
		address, err := mail.ParseAddress(from)
		if err != nil {
			return nil, errorx.Wrap(err, string(envMailFrom), errorx.KindInvalidArgument)
		}
		_, own, _ = strings.Cut(address.Address, "@")
	}
	domains, err := ses.New(ses.Config{Region: envOr(envEmailDomainsRegion, ""), AccessKey: accessKey, SecretKey: secretKey})
	if err != nil {
		return nil, errorx.Wrap(err, string(envEmailDomainsRegion))
	}
	resolver, err := nameserver.System(resolvConf)
	if err != nil {
		return nil, errorx.Wrap(err, "read the name servers")
	}
	store := agentemailpg.New(pool)
	return &emailDomainsService{
		Service: agentemail.NewService(store, domains, resolver,
			agentemail.Config{Own: own, MaxPending: maxPending}, time.Now),
		looking: store.Looking,
	}, nil
}

// emailDomainMetrics are how many of the deployment's pending places are
// taken, of how many.
type emailDomainMetrics struct{ taken, most prometheus.Gauge }

func newEmailDomainMetrics(registry prometheus.Registerer) (emailDomainMetrics, error) {
	m := emailDomainMetrics{
		taken: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "garam_email_domains_pending",
			Help: "Email domains that wait for their records or are being connected.",
		}),
		most: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "garam_email_domains_pending_limit",
			Help: "The most email domains that may wait at once.",
		}),
	}
	err := errors.Join(registry.Register(m.taken), registry.Register(m.most))
	if err != nil {
		return emailDomainMetrics{}, errorx.Wrap(err, "register the email domain gauges", errorx.KindInternal)
	}
	return m, nil
}

// lookAtEmailDomains looks at the domains that are due until ctx ends.
func lookAtEmailDomains(
	ctx context.Context, domains *emailDomainsService, metrics emailDomainMetrics, logger *slog.Logger,
) {
	tick := time.NewTicker(emailDomainsEvery)
	defer tick.Stop()
	for {
		if err := domains.looking(ctx, domains.Service.Sweep); err != nil && ctx.Err() == nil {
			logger.Warn("email domains were not all looked at", slog.String("error", err.Error()))
		}
		if taken, most, err := domains.Service.Occupied(ctx); err == nil {
			metrics.taken.Set(float64(taken))
			metrics.most.Set(float64(most))
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
