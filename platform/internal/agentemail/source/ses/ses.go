// Package ses is the source of email over Amazon SES, which puts the raw
// text in a bucket and announces it on a queue (ADR-0476 decision 6).
// garam opens no address for it and dials out alone.
package ses

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"

	"github.com/garamsh/garam-server/platform/internal/agentemail/source"
	"github.com/garamsh/garam/lib/errorx"
)

// Queue is the two calls garam makes of the queue.
type Queue interface {
	ReceiveMessage(ctx context.Context, in *sqs.ReceiveMessageInput, opts ...func(*sqs.Options)) (*sqs.ReceiveMessageOutput, error)
	DeleteMessage(ctx context.Context, in *sqs.DeleteMessageInput, opts ...func(*sqs.Options)) (*sqs.DeleteMessageOutput, error)
	ChangeMessageVisibility(ctx context.Context, in *sqs.ChangeMessageVisibilityInput,
		opts ...func(*sqs.Options)) (*sqs.ChangeMessageVisibilityOutput, error)
}

// Objects is what garam does with the bucket, over the S3 adapter there
// is. A name is the object's key below the prefix.
type Objects interface {
	Size(ctx context.Context, name string) (int64, error)
	Stream(ctx context.Context, name string, limit int64) (io.ReadCloser, error)
	Delete(ctx context.Context, names []string) error
}

// Announcements checks that an announcement is the service's own.
type Announcements interface {
	Notification(ctx context.Context, raw []byte) (string, error)
}

// Config is what a Source reads.
type Config struct {
	Queue         Queue
	QueueURL      string
	Objects       Objects
	Announcements Announcements
	// Bucket and Prefix are the ones an announced object has to be in.
	// Objects is over the same two.
	Bucket, Prefix string
	// Hidden is how long a taken email is hidden from others, and Wait
	// how long a take waits for one.
	Hidden, Wait time.Duration
	// Unfit counts an announcement that does not fit what is set, which
	// stays in the queue.
	Unfit  func()
	Logger *slog.Logger
}

// Source implements source.Source.
type Source struct{ cfg Config }

var _ source.Source = (*Source)(nil)

// New answers a Source for cfg.
func New(cfg Config) (*Source, error) {
	if cfg.Queue == nil || cfg.QueueURL == "" || cfg.Objects == nil || cfg.Announcements == nil || cfg.Bucket == "" {
		return nil, errorx.New(errorx.KindInvalidArgument, "ses: a queue, a bucket and the announcements' topic are required")
	}
	// The prefix is a folder, as the store's is.
	if cfg.Prefix != "" && !strings.HasSuffix(cfg.Prefix, "/") {
		cfg.Prefix += "/"
	}
	if cfg.Unfit == nil {
		cfg.Unfit = func() {}
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	return &Source{cfg: cfg}, nil
}

// received is the part of SES's announcement garam reads. Nothing of the
// message's headers is read from it.
type received struct {
	NotificationType string `json:"notificationType"`
	Mail             struct {
		MessageID string `json:"messageId"`
	} `json:"mail"`
	Receipt struct {
		Timestamp    time.Time `json:"timestamp"`
		Recipients   []string  `json:"recipients"`
		SpamVerdict  verdict   `json:"spamVerdict"`
		VirusVerdict verdict   `json:"virusVerdict"`
		DMARCVerdict verdict   `json:"dmarcVerdict"`
		DMARCPolicy  string    `json:"dmarcPolicy"`
		Action       struct {
			Type       string `json:"type"`
			BucketName string `json:"bucketName"`
			ObjectKey  string `json:"objectKey"`
		} `json:"action"`
	} `json:"receipt"`
}

type verdict struct {
	Status string `json:"status"`
}

// judged is what a verdict says. A check that was not made, or that
// answers neither way, is not known.
func (v verdict) judged() source.Judged {
	switch v.Status {
	case "PASS":
		return source.Passed
	case "FAIL":
		return source.Failed
	}
	return source.NotKnown
}

func asks(policy string) source.Asks {
	switch a := source.Asks(strings.ToLower(policy)); a {
	case source.AsksNone, source.AsksQuarantine, source.AsksReject:
		return a
	}
	return source.AsksNotKnown
}

// unfitHidden is how long an announcement that does not fit is left.
const unfitHidden = time.Hour

// Take implements source.Source. An announcement that does not fit what
// is set is left in the queue, logged and counted, and ErrNone answered:
// a setting written wrong loses no email. One of an object that is gone
// is deleted, and one that cannot be checked now comes again.
func (s *Source) Take(ctx context.Context) (source.Taken, error) {
	out, err := s.cfg.Queue.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
		QueueUrl:            aws.String(s.cfg.QueueURL),
		MaxNumberOfMessages: 1,
		VisibilityTimeout:   int32(s.cfg.Hidden / time.Second),
		WaitTimeSeconds:     int32(s.cfg.Wait / time.Second),
		MessageSystemAttributeNames: []types.MessageSystemAttributeName{
			types.MessageSystemAttributeNameApproximateReceiveCount,
		},
	})
	if err != nil {
		return source.Taken{}, errorx.Wrap(err, "ses: receive", errorx.KindUnavailable)
	}
	if len(out.Messages) == 0 {
		return source.Taken{}, source.ErrNone
	}
	handle := aws.ToString(out.Messages[0].ReceiptHandle)
	message, err := s.cfg.Announcements.Notification(ctx, []byte(aws.ToString(out.Messages[0].Body)))
	if errorx.IsKind(err, errorx.KindUnavailable) {
		return source.Taken{}, err
	}
	if err != nil {
		return source.Taken{}, s.unfit(ctx, handle, err.Error())
	}
	var r received
	if err := json.Unmarshal([]byte(message), &r); err != nil || r.NotificationType != "Received" {
		return source.Taken{}, s.unfit(ctx, handle, "not the announcement of a received email")
	}
	action := r.Receipt.Action
	name, under := strings.CutPrefix(action.ObjectKey, s.cfg.Prefix)
	if action.Type != "S3" || action.BucketName != s.cfg.Bucket || !under || name == "" || r.Mail.MessageID == "" {
		return source.Taken{}, s.unfit(ctx, handle, "announces no object of the bucket and prefix set")
	}
	size, err := s.cfg.Objects.Size(ctx, name)
	if errorx.IsKind(err, errorx.KindNotFound) {
		// It was done with already: an announcement can come twice.
		if err := s.delete(ctx, handle); err != nil {
			return source.Taken{}, err
		}
		return source.Taken{}, source.ErrNone
	}
	if err != nil {
		return source.Taken{}, err
	}
	tries, err := strconv.Atoi(out.Messages[0].Attributes[string(types.MessageSystemAttributeNameApproximateReceiveCount)])
	if err != nil {
		tries = 1
	}
	return source.Taken{
		Tries: tries,
		ID:    r.Mail.MessageID, To: r.Receipt.Recipients, ReceivedAt: r.Receipt.Timestamp, Size: size,
		Spam: r.Receipt.SpamVerdict.judged(), Virus: r.Receipt.VirusVerdict.judged(),
		DMARC: r.Receipt.DMARCVerdict.judged(), Asks: asks(r.Receipt.DMARCPolicy),
		// A name holds no line break, so the handle is what follows one.
		Receipt: name + "\n" + handle,
	}, nil
}

// unfit leaves an announcement garam does not take. It names no address
// in the log.
func (s *Source) unfit(ctx context.Context, handle, why string) error {
	s.cfg.Logger.WarnContext(ctx, "an email announcement does not fit what is set", slog.String("why", why))
	s.cfg.Unfit()
	if err := s.hide(ctx, handle, unfitHidden); err != nil {
		return err
	}
	return source.ErrNone
}

func (s *Source) hide(ctx context.Context, handle string, after time.Duration) error {
	_, err := s.cfg.Queue.ChangeMessageVisibility(ctx, &sqs.ChangeMessageVisibilityInput{
		QueueUrl: aws.String(s.cfg.QueueURL), ReceiptHandle: aws.String(handle),
		VisibilityTimeout: int32(after / time.Second),
	})
	if err != nil {
		return errorx.Wrap(err, "ses: hide in the queue", errorx.KindUnavailable)
	}
	return nil
}

// Later implements source.Source.
func (s *Source) Later(ctx context.Context, t source.Taken, after time.Duration) error {
	_, handle, _ := strings.Cut(t.Receipt, "\n")
	return s.hide(ctx, handle, after)
}

// Open implements source.Source.
func (s *Source) Open(ctx context.Context, t source.Taken) (io.ReadCloser, error) {
	if t.Size > source.MaxRaw {
		return nil, source.ErrTooLarge
	}
	name, _, _ := strings.Cut(t.Receipt, "\n")
	return s.cfg.Objects.Stream(ctx, name, source.MaxRaw)
}

// Done implements source.Source. The text goes first, so that one that
// fails leaves the announcement to come again.
func (s *Source) Done(ctx context.Context, t source.Taken) error {
	name, handle, _ := strings.Cut(t.Receipt, "\n")
	if err := s.cfg.Objects.Delete(ctx, []string{name}); err != nil {
		return err
	}
	return s.delete(ctx, handle)
}

func (s *Source) delete(ctx context.Context, handle string) error {
	_, err := s.cfg.Queue.DeleteMessage(ctx, &sqs.DeleteMessageInput{
		QueueUrl: aws.String(s.cfg.QueueURL), ReceiptHandle: aws.String(handle),
	})
	if err != nil {
		return errorx.Wrap(err, "ses: delete from the queue", errorx.KindUnavailable)
	}
	return nil
}
