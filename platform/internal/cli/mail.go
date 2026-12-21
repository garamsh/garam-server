package cli

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/keyfile"
	mailpg "github.com/garamsh/garam-server/platform/internal/mail/postgres"
	"github.com/garamsh/garam-server/platform/internal/mail/smtp"
	"github.com/garamsh/garam-server/platform/internal/mail/sns"
	"github.com/garamsh/garam/lib/errorx"
)

// mailEnv is every variable mail reads, so one set without the host is
// refused rather than ignored.
var mailEnv = []envName{
	envMailSMTPPort, envMailSMTPUsername, envMailSMTPPassword, envMailSMTPPasswordFile,
	envMailFrom, envMailReplyTo, envMailConsoleURL, envMailEventTopics,
}

// mailSetup is what `serve api` mails invitations with and receives
// the mail service's events on (ADR-0359). Both are nil where
// GARAM_MAIL_SMTP_HOST is unset: no mail is sent, and an invitation is
// handed over as a link alone.
func mailSetup(pool *pgxpool.Pool) (*api.InvitationMail, http.Handler, error) {
	host := envOr(envMailSMTPHost, "")
	if host == "" {
		for _, e := range mailEnv {
			if envOr(e, "") != "" {
				return nil, nil, errorx.New(errorx.KindInvalidArgument, string(e)+" is set without "+string(envMailSMTPHost))
			}
		}
		return nil, nil, nil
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
	console, err := url.Parse(envOr(envMailConsoleURL, ""))
	if err != nil || (console.Scheme != "https" && console.Scheme != "http") || console.Host == "" {
		return nil, nil, errorx.New(errorx.KindInvalidArgument, string(envMailConsoleURL)+" is required with "+string(envMailSMTPHost)+": the console's origin, such as https://garam.sh")
	}
	store := mailpg.New(pool)
	m := &api.InvitationMail{Sender: sender, Suppressions: store, Sends: store, Console: console}
	var topics []string
	for _, t := range strings.Split(envOr(envMailEventTopics, ""), ",") {
		if t = strings.TrimSpace(t); t != "" {
			topics = append(topics, t)
		}
	}
	// Without topics no event is taken: a bounce leaves its address
	// to be mailed again.
	if len(topics) == 0 {
		return m, nil, nil
	}
	events, err := sns.New(sns.Config{Topics: topics, Suppressions: store})
	if err != nil {
		return nil, nil, err
	}
	return m, events, nil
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
