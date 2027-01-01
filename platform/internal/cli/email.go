package cli

import (
	"context"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/spf13/cobra"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	smtpoutbox "github.com/garamsh/garam-server/platform/internal/agentemail/outbox/smtp"
	agentemailpg "github.com/garamsh/garam-server/platform/internal/agentemail/postgres"
	"github.com/garamsh/garam-server/platform/internal/agentemail/source/ses"
	"github.com/garamsh/garam-server/platform/internal/blob/s3"
	"github.com/garamsh/garam-server/platform/internal/document"
	mailsmtp "github.com/garamsh/garam-server/platform/internal/mail/smtp"
	"github.com/garamsh/garam-server/platform/internal/mail/sns"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const (
	// An email taken is hidden from the other takers this long, which is
	// past what reading and keeping one takes.
	emailHidden = 5 * time.Minute
	emailWait   = 20 * time.Second
	// emailIdle is how long a replica waits after a take that found none
	// or failed.
	emailIdle         = 5 * time.Second
	emailClearedEvery = 10 * time.Minute
	// emailLookup bounds the lookup of one signature's key.
	emailLookup = 3 * time.Second
	// emailTakers is how many emails a replica takes at once.
	emailTakers = 4
)

// incomingEmailEnv is what a garam that receives bots' email sets whole.
var incomingEmailEnv = []envName{
	envEmailInQueueURL, envEmailInRegion, envEmailInTopic, envEmailInS3Endpoint,
	envEmailInBucket, envEmailInPrefix, envEmailInAccessKeyFile, envEmailInSecretKeyFile,
}

type incomingEmail struct {
	// source is nil where this garam receives no email.
	source *ses.Source
	// unfit counts the announcements that do not fit what is set.
	unfit          prometheus.Counter
	limits         agentemail.Limits
	storagePercent int
}

// incomingEmailSettings reads where bots' email comes from (ADR-0476
// decision 6) and its bounds (decision 8).
func incomingEmailSettings() (incomingEmail, error) {
	out := incomingEmail{unfit: prometheus.NewCounter(prometheus.CounterOpts{
		Name: "garam_email_unfit_announcements_total",
		Help: "Announcements of email that do not fit what is set, which stay in the queue.",
	})}
	var err error
	if out.limits.PerAddress, err = positive(envEmailInAddressHourly, 200); err != nil {
		return out, err
	}
	if out.limits.PerOrg, err = positive(envEmailInOrgHourly, 1000); err != nil {
		return out, err
	}
	if out.storagePercent, err = positive(envEmailStoragePercent, 20); err != nil {
		return out, err
	}
	if out.storagePercent > 100 {
		return out, errorx.New(errorx.KindInvalidArgument, string(envEmailStoragePercent)+" is at most 100")
	}
	var set, unset []string
	for _, e := range incomingEmailEnv {
		if envOr(e, "") == "" {
			unset = append(unset, string(e))
		} else {
			set = append(set, string(e))
		}
	}
	if len(set) == 0 {
		return out, nil
	}
	if len(unset) > 0 {
		return out, errorx.New(errorx.KindInvalidArgument,
			"bots' email is set in part: "+strings.Join(unset, ", ")+" missing beside "+strings.Join(set, ", "))
	}
	accessKey, err := credentialFile(envEmailInAccessKeyFile)
	if err != nil {
		return out, err
	}
	secretKey, err := credentialFile(envEmailInSecretKeyFile)
	if err != nil {
		return out, err
	}
	bucket, prefix, region := envOr(envEmailInBucket, ""), envOr(envEmailInPrefix, ""), envOr(envEmailInRegion, "")
	objects, err := s3.New(s3.Config{
		Endpoint: envOr(envEmailInS3Endpoint, ""), Region: region, Bucket: bucket, Prefix: prefix,
		AccessKey: accessKey, SecretKey: secretKey,
	})
	if err != nil {
		return out, errorx.Wrap(err, string(envEmailInS3Endpoint))
	}
	announcements, err := sns.NewVerifier([]string{envOr(envEmailInTopic, "")}, nil)
	if err != nil {
		return out, errorx.Wrap(err, string(envEmailInTopic))
	}
	// The options are written here rather than loaded, as the store's are.
	queue := sqs.New(sqs.Options{
		Region:      region,
		Credentials: aws.NewCredentialsCache(credentials.NewStaticCredentialsProvider(accessKey, secretKey, "")),
	})
	out.source, err = ses.New(ses.Config{
		Queue: queue, QueueURL: envOr(envEmailInQueueURL, ""), Objects: objects, Announcements: announcements,
		Bucket: bucket, Prefix: prefix, Hidden: emailHidden, Wait: emailWait,
		Unfit: out.unfit.Inc,
	})
	return out, err
}

// outgoingEmailEnv is what is read of sending beside the host, so one
// set without it is refused rather than ignored.
var outgoingEmailEnv = []envName{
	envEmailOutSMTPPort, envEmailOutSMTPUsername, envEmailOutSMTPPasswordFile, envEmailOutHeaders,
	envEmailOutTagHeader, envEmailOutDivisionHeader, envEmailSendBotDaily, envEmailSendOrgDaily, envEmailSendDaily,
	envEmailOutEventTopics, envEmailStopReturns, envEmailStopReports,
}

type outgoingEmail struct {
	// outbox is nil where this garam sends no email of bots'.
	outbox agentemail.Outbox
	limits agentemail.SendLimits
	// eventTopics are those the mail service tells what came back on, and
	// stopAt the counts an organization is stopped at.
	eventTopics []string
	stopAt      agentemail.StopThresholds
}

// outgoingEmailSettings reads where what bots send is submitted, apart
// from garam's own mail, and the limits (ADR-0476 decisions 16 and 17).
func outgoingEmailSettings() (outgoingEmail, error) {
	var out outgoingEmail
	host := envOr(envEmailOutSMTPHost, "")
	if host == "" {
		for _, e := range outgoingEmailEnv {
			if envOr(e, "") != "" {
				return out, errorx.New(errorx.KindInvalidArgument,
					string(e)+" is set without "+string(envEmailOutSMTPHost))
			}
		}
		return out, nil
	}
	port, err := positive(envEmailOutSMTPPort, 587)
	if err != nil {
		return out, err
	}
	if out.limits.Bot, err = positive(envEmailSendBotDaily, agentemail.DefaultBotSendLimit); err != nil {
		return out, err
	}
	if out.limits.Org, err = positive(envEmailSendOrgDaily, agentemail.DefaultOrgSendLimit); err != nil {
		return out, err
	}
	// What the mail service allows the deployment is not assumed.
	if envOr(envEmailSendDaily, "") == "" {
		return out, errorx.New(errorx.KindInvalidArgument,
			string(envEmailSendDaily)+" is required with "+string(envEmailOutSMTPHost))
	}
	if out.limits.Deployment, err = positive(envEmailSendDaily, 0); err != nil {
		return out, err
	}
	if out.stopAt.Returns, err = positive(envEmailStopReturns, agentemail.DefaultStopReturns); err != nil {
		return out, err
	}
	if out.stopAt.Reports, err = positive(envEmailStopReports, agentemail.DefaultStopReports); err != nil {
		return out, err
	}
	for _, t := range strings.Split(envOr(envEmailOutEventTopics, ""), ",") {
		if t = strings.TrimSpace(t); t != "" {
			out.eventTopics = append(out.eventTopics, t)
		}
	}
	var password string
	if envOr(envEmailOutSMTPPasswordFile, "") != "" {
		if password, err = credentialFile(envEmailOutSMTPPasswordFile); err != nil {
			return out, err
		}
	}
	cfg := smtpoutbox.Config{
		Server: mailsmtp.Server{
			Host: host, Port: port, Username: envOr(envEmailOutSMTPUsername, ""), Password: password,
		},
		TagHeader: envOr(envEmailOutTagHeader, ""), DivisionHeader: envOr(envEmailOutDivisionHeader, ""),
	}
	for _, h := range strings.Split(envOr(envEmailOutHeaders, ""), "\n") {
		if h = strings.TrimSpace(h); h != "" {
			cfg.Headers = append(cfg.Headers, h)
		}
	}
	out.outbox, err = smtpoutbox.New(cfg)
	return out, err
}

// countReturns counts what came back of bots' email, by kind and by
// whether it named anything sent.
func countReturns(registry prometheus.Registerer) (func(agentemail.ReturnKind, bool), error) {
	returns := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "garam_email_returns_total",
		Help: "Bounces and complaints of bots' email, by kind and by whether one named anything sent.",
	}, []string{"kind", "taken"})
	if err := registry.Register(returns); err != nil {
		return nil, errorx.Wrap(err, "register the email returns counter", errorx.KindInternal)
	}
	return func(kind agentemail.ReturnKind, taken bool) {
		returns.WithLabelValues(string(kind), strconv.FormatBool(taken)).Inc()
	}, nil
}

// sendStates are all a send can be in, so that a state none is in is
// scraped as zero rather than as a series that went away.
var sendStates = []agentemail.SendState{
	agentemail.SendWaiting, agentemail.SendDelayed, agentemail.SendSending, agentemail.SendSent,
	agentemail.SendReturned, agentemail.SendRefused, agentemail.SendLapsed, agentemail.SendFailed,
	agentemail.SendUnclear, agentemail.SendEnded,
}

const sendsScrapeTimeout = 5 * time.Second

type sendCounts interface {
	CountByState(context.Context) (map[agentemail.SendState]int64, error)
}

type sendsByState struct {
	sends sendCounts
	desc  *prometheus.Desc
}

func countSends(registry prometheus.Registerer, sends sendCounts) error {
	collector := sendsByState{sends: sends, desc: prometheus.NewDesc("garam_email_sends",
		"Bots' sends, by the state each stands in.", []string{"state"}, nil)}
	if err := registry.Register(collector); err != nil {
		return errorx.Wrap(err, "register the email sends collector", errorx.KindInternal)
	}
	return nil
}

// Describe implements prometheus.Collector.
func (c sendsByState) Describe(ch chan<- *prometheus.Desc) { ch <- c.desc }

// Collect implements prometheus.Collector. A read that fails is sent as
// the scrape's error, so it does not read as no sends.
func (c sendsByState) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), sendsScrapeTimeout)
	defer cancel()
	counts, err := c.sends.CountByState(ctx)
	if err != nil {
		ch <- prometheus.NewInvalidMetric(c.desc, err)
		return
	}
	for _, state := range sendStates {
		ch <- prometheus.MustNewConstMetric(c.desc, prometheus.GaugeValue, float64(counts[state]), string(state))
	}
}

func positive(name envName, fallback int) (int, error) {
	raw := envOr(name, "")
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0, errorx.New(errorx.KindInvalidArgument, string(name)+" is a positive whole number")
	}
	return n, nil
}

// emailRoom answers an organization's storage as Cowork counts it.
type emailRoom struct{ files document.FileStore }

// Room implements agentemail.Room.
func (r emailRoom) Room(ctx context.Context, org grn.GRN) (int64, int64, error) {
	u, err := r.files.FilesUsage(ctx, org)
	if err != nil {
		return 0, 0, err
	}
	return u.Left(), u.Limit, nil
}

// receiveEmail clears what email left in the store, and takes email where
// this garam receives it.
func receiveEmail(ctx context.Context, in incomingEmail, inbox *agentemailpg.Inbox, obs *observability) error {
	go func() {
		tick := time.NewTicker(emailClearedEvery)
		defer tick.Stop()
		for {
			if err := inbox.ClearObjects(ctx); err != nil && ctx.Err() == nil {
				obs.logger.Warn("attachments of deleted email were not removed", slog.String("error", err.Error()))
			}
			if err := inbox.ForgetOldFailures(ctx, time.Now()); err != nil && ctx.Err() == nil {
				obs.logger.Warn("old counts of unread email were not removed", slog.String("error", err.Error()))
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	if in.source == nil {
		return nil
	}
	unaddressed := prometheus.NewCounter(prometheus.CounterOpts{
		Name: "garam_email_unaddressed_total", Help: "Email to an address no bot had, which was deleted.",
	})
	setAside := prometheus.NewCounter(prometheus.CounterOpts{
		Name: "garam_email_set_aside_total", Help: "Email that could not be read and is tried no more.",
	})
	for _, c := range []prometheus.Collector{unaddressed, setAside, in.unfit} {
		if err := obs.registry.Register(c); err != nil {
			return errorx.Wrap(err, "register an email counter", errorx.KindInternal)
		}
	}
	taker := newTaker(ctx, net.DefaultResolver.LookupTXT)
	taker.Source, taker.Inbox, taker.Limits, taker.Logger = in.source, inbox, in.limits, obs.logger
	taker.Unaddressed, taker.SetAside = unaddressed.Inc, setAside.Inc
	go taker.Run(ctx, emailIdle, func(err error) {
		obs.logger.Warn("an email was not taken", slog.String("kind", errorx.KindOf(err).String()))
	})
	return nil
}

// newTaker is the taker as a replica runs it, which asks for a key
// through resolve for emailLookup at the most.
func newTaker(ctx context.Context, resolve func(context.Context, string) ([]string, error)) *agentemail.Taker {
	return &agentemail.Taker{
		Now: time.Now, Takers: emailTakers,
		Lookup: func(name string) ([]string, error) {
			bounded, cancel := context.WithTimeout(ctx, emailLookup)
			defer cancel()
			return resolve(bounded, name)
		},
	}
}

// newEmailCommand constructs `garam email`, what an operator does about
// bots' email.
func newEmailCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "email", Short: "Manage bots' email"}
	cmd.AddCommand(&cobra.Command{
		Use:   "retry",
		Short: "Read again the email that was set aside",
		Long: "Try again every email that could not be read and was set aside, " +
			"which still waits at the mail service as long as its queue keeps it.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			pool, err := openPool(cmd.Context())
			if err != nil {
				return err
			}
			defer pool.Close()
			n, err := agentemailpg.NewInbox(pool, nil, nil, nil, 0).Retry(cmd.Context())
			if err != nil {
				return err
			}
			cmd.Printf("%d set aside are tried again\n", n)
			return nil
		},
	})
	cmd.AddCommand(
		sendingCommand("status", "Say whether an organization is stopped from sending",
			func(cmd *cobra.Command, sends agentemail.Standing, org grn.GRN) error {
				got, err := sends.Status(cmd.Context(), org)
				if err != nil {
					return err
				}
				state := "sending"
				if got.Stopped {
					state = "stopped since " + got.StoppedAt.UTC().Format(time.RFC3339)
				}
				cmd.Printf("%s; of what it last sent, %d came back and %d reported\n", state, got.Returns, got.Reports)
				return nil
			}),
		sendingCommand("stop", "Stop an organization's bots from sending",
			func(cmd *cobra.Command, sends agentemail.Standing, org grn.GRN) error {
				return sends.Stop(cmd.Context(), org)
			}),
		sendingCommand("resume", "Let a stopped organization send again",
			func(cmd *cobra.Command, sends agentemail.Standing, org grn.GRN) error {
				return sends.Resume(cmd.Context(), org)
			}),
	)
	return cmd
}

// sendingCommand is a command about one organization's sending, named by
// its slug.
func sendingCommand(name, short string,
	run func(*cobra.Command, agentemail.Standing, grn.GRN) error,
) *cobra.Command {
	return &cobra.Command{
		Use: name + " <organization>", Short: short, Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			org, err := grn.Parse("grn:root/iam/org/" + args[0])
			if err != nil {
				return err
			}
			pool, err := openPool(cmd.Context())
			if err != nil {
				return err
			}
			defer pool.Close()
			// None of these sends or reads sealed text.
			return run(cmd, agentemailpg.NewSends(pool, nil, agentemail.SendLimits{},
				agentemail.StopThresholds{}, time.Now), org)
		},
	}
}
