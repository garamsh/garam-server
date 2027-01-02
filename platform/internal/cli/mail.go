package cli

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/spf13/cobra"

	agentemailpg "github.com/garamsh/garam-server/platform/internal/agentemail/postgres"
	"github.com/garamsh/garam-server/platform/internal/api"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/keyfile"
	"github.com/garamsh/garam-server/platform/internal/mail"
	mailpg "github.com/garamsh/garam-server/platform/internal/mail/postgres"
	"github.com/garamsh/garam-server/platform/internal/mail/smtp"
	"github.com/garamsh/garam-server/platform/internal/mail/sns"
	"github.com/garamsh/garam/lib/errorx"
)

// mailEnv is every variable mail reads, so one set without the host is
// refused rather than ignored.
var mailEnv = []envName{
	envMailSMTPPort, envMailSMTPUsername, envMailSMTPPassword, envMailSMTPPasswordFile,
	envMailFrom, envMailReplyTo, envMailEventTopics,
}

// consoleURL is the console's origin, which a mailed link opens and a
// webhook's address begins with, or nil where GARAM_MAIL_CONSOLE_URL is
// unset.
func consoleURL() (*url.URL, error) {
	set := envOr(envMailConsoleURL, "")
	if set == "" {
		return nil, nil
	}
	console, err := url.Parse(set)
	if err != nil || (console.Scheme != "https" && console.Scheme != "http") || console.Host == "" {
		return nil, errorx.New(errorx.KindInvalidArgument, string(envMailConsoleURL)+" is not the console's origin, such as https://garam.sh")
	}
	return console, nil
}

// mailSetup is what `serve api` mails invitations with and receives
// the mail service's events on (ADR-0359). Both are nil where
// GARAM_MAIL_SMTP_HOST is unset: no mail is sent, and an invitation is
// handed over as a link alone.
func mailSetup(pool *pgxpool.Pool, console *url.URL, email emailEvents) (*api.InvitationMail, http.Handler, error) {
	host := envOr(envMailSMTPHost, "")
	if host == "" {
		for _, e := range mailEnv {
			if envOr(e, "") != "" {
				return nil, nil, errorx.New(errorx.KindInvalidArgument, string(e)+" is set without "+string(envMailSMTPHost))
			}
		}
		events, err := eventsHandler(sns.Config{}, email)
		return nil, events, err
	}
	port, err := strconv.Atoi(envOr(envMailSMTPPort, "587"))
	if err != nil {
		return nil, nil, errorx.Wrap(err, string(envMailSMTPPort), errorx.KindInvalidArgument)
	}
	password, err := mailPassword()
	if err != nil {
		return nil, nil, err
	}
	sender, err := smtp.New(smtp.Config{
		Host:     host,
		Port:     port,
		Username: envOr(envMailSMTPUsername, ""),
		Password: password,
		From:     envOr(envMailFrom, ""),
		ReplyTo:  envOr(envMailReplyTo, ""),
	})
	if err != nil {
		return nil, nil, err
	}
	if console == nil {
		return nil, nil, errorx.New(errorx.KindInvalidArgument, string(envMailConsoleURL)+" is required with "+string(envMailSMTPHost)+": the console's origin, such as https://garam.sh")
	}
	own, err := mail.KeepFrom(sender, envOr(envMailFrom, ""), agentemailpg.New(pool).CompanysDomain)
	if err != nil {
		return nil, nil, err
	}
	store := mailpg.New(pool)
	m := &api.InvitationMail{Sender: own, Suppressions: store, Sends: store, Console: console}
	var topics []string
	for _, t := range strings.Split(envOr(envMailEventTopics, ""), ",") {
		if t = strings.TrimSpace(t); t != "" {
			topics = append(topics, t)
		}
	}
	// Without topics no event is taken: a bounce leaves its address
	// to be mailed again.
	events, err := eventsHandler(sns.Config{Topics: topics, Suppressions: store}, email)
	if err != nil {
		return nil, nil, err
	}
	return m, events, nil
}

// emailEvents is what takes the events of bots' email, and of which
// topics.
type emailEvents struct {
	topics []string
	take   func(ctx context.Context, message string) error
}

// eventsHandler is the one route SNS delivers to, or nil where no topic
// is named for either kind of mail.
func eventsHandler(cfg sns.Config, email emailEvents) (http.Handler, error) {
	cfg.EmailTopics, cfg.EmailEvent = email.topics, email.take
	if len(cfg.Topics)+len(cfg.EmailTopics) == 0 {
		return nil, nil
	}
	return sns.New(cfg)
}

// emailSignUp is what `serve api` signs people up with an address by
// (garam ADR-0421), or nil where GARAM_EMAIL_SIGN_UP is not true. It
// needs mail, and the proxies in front of the process: without them every
// client is one, and one person's codes would be everybody's.
func emailSignUp(pool *pgxpool.Pool, m *api.InvitationMail, proxies api.Proxies, registry prometheus.Registerer) (*api.EmailSignUp, error) {
	on, err := envBool(envEmailSignUp, "false")
	if err != nil || !on {
		return nil, err
	}
	if m == nil {
		return nil, errorx.New(errorx.KindInvalidArgument, string(envEmailSignUp)+" is set without "+string(envMailSMTPHost))
	}
	if len(proxies.Own) == 0 {
		return nil, errorx.New(errorx.KindInvalidArgument, string(envEmailSignUp)+" is set without "+string(envAPITrustedProxies)+": every client would be counted as one")
	}
	asked := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "garam_email_codes_total",
		Help: "Codes asked for to prove an email address, by what became of each.",
	}, []string{"result"})
	if err := registry.Register(asked); err != nil {
		return nil, errorx.Wrap(err, "register the email codes counter", errorx.KindInternal)
	}
	return &api.EmailSignUp{
		Codes: authnpg.NewEmailCodeStore(pool), Sender: m.Sender, Suppressions: m.Suppressions,
		Asked: func(r api.EmailCodeResult) { asked.WithLabelValues(string(r)).Inc() },
	}, nil
}

// newMailCommand constructs `garam mail`, what an operator does about the
// addresses garam mails.
func newMailCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "mail", Short: "Manage the addresses garam mails"}
	cmd.AddCommand(&cobra.Command{
		Use:   "allow",
		Short: "Mail to an address again that bounced or reported garam's mail",
		Long: "Mail to an address again that bounced or reported garam's mail as " +
			"spam, once the person who holds it asked. The mail service may keep " +
			"a list of its own, which this does not change.\n\n" +
			"The address is read from the first line of standard input and is " +
			"never an argument, so it reaches neither a process list nor a shell history.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			typed, err := readLine(cmd.InOrStdin(), "address")
			if err != nil {
				return err
			}
			pool, err := openPool(cmd.Context())
			if err != nil {
				return err
			}
			defer pool.Close()
			said, err := allowAddress(cmd.Context(), mailpg.New(pool), typed)
			if err != nil {
				return err
			}
			cmd.Println(said)
			return nil
		},
	})
	return cmd
}

// allowAddress lets the address typed be mailed to again and answers what
// to tell the operator, which does not name it.
func allowAddress(ctx context.Context, suppressions mail.SuppressionStore, typed string) (string, error) {
	address, err := mail.ParseAddress(typed)
	if err != nil {
		return "", err
	}
	lifted, err := suppressions.Allow(ctx, mail.HashOf(address))
	if err != nil {
		return "", err
	}
	if !lifted {
		return "garam already mails to this address; nothing was changed", nil
	}
	return "garam mails to this address again", nil
}

// mailPassword reads the SMTP password from the variable or from the
// file one names, never both. The file is read under the key file rule
// (ADR-0015).
func mailPassword() (string, error) {
	value, file := envOr(envMailSMTPPassword, ""), envOr(envMailSMTPPasswordFile, "")
	if value != "" && file != "" {
		return "", errorx.New(errorx.KindInvalidArgument, string(envMailSMTPPassword)+" and "+string(envMailSMTPPasswordFile)+" are not both set")
	}
	if file == "" {
		return value, nil
	}
	b, err := keyfile.Read(file)
	if err != nil {
		return "", errorx.Wrap(err, string(envMailSMTPPasswordFile))
	}
	return strings.TrimRight(string(b), "\r\n"), nil
}
