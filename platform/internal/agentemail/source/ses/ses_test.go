package ses_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail/source"
	"github.com/garamsh/garam-server/platform/internal/agentemail/source/ses"
	"github.com/garamsh/garam-server/platform/internal/agentemail/source/sourcetest"
	"github.com/garamsh/garam-server/platform/internal/blob"
	"github.com/garamsh/garam/lib/errorx"
)

// queue hides what it gave for the time asked, as the service does.
type queue struct {
	mu       sync.Mutex
	now      time.Time
	next     int
	messages []*message
}

type message struct {
	body, handle string
	until        time.Time
	received     int
}

func (q *queue) put(body string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.next++
	q.messages = append(q.messages, &message{body: body, handle: strconv.Itoa(q.next)})
}

func (q *queue) ReceiveMessage(_ context.Context, in *sqs.ReceiveMessageInput, _ ...func(*sqs.Options)) (*sqs.ReceiveMessageOutput, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, m := range q.messages {
		if q.now.Before(m.until) {
			continue
		}
		m.until = q.now.Add(time.Duration(in.VisibilityTimeout) * time.Second)
		m.received++
		out := types.Message{Body: aws.String(m.body), ReceiptHandle: aws.String(m.handle)}
		// The service answers an attribute only where it is asked for.
		if slices.Contains(in.MessageSystemAttributeNames, types.MessageSystemAttributeNameApproximateReceiveCount) {
			out.Attributes = map[string]string{"ApproximateReceiveCount": strconv.Itoa(m.received)}
		}
		return &sqs.ReceiveMessageOutput{Messages: []types.Message{out}}, nil
	}
	return &sqs.ReceiveMessageOutput{}, nil
}

func (q *queue) DeleteMessage(_ context.Context, in *sqs.DeleteMessageInput, _ ...func(*sqs.Options)) (*sqs.DeleteMessageOutput, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for i, m := range q.messages {
		if m.handle == aws.ToString(in.ReceiptHandle) {
			q.messages = append(q.messages[:i], q.messages[i+1:]...)
			break
		}
	}
	return &sqs.DeleteMessageOutput{}, nil
}

func (q *queue) ChangeMessageVisibility(_ context.Context, in *sqs.ChangeMessageVisibilityInput,
	_ ...func(*sqs.Options)) (*sqs.ChangeMessageVisibilityOutput, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, m := range q.messages {
		if m.handle == aws.ToString(in.ReceiptHandle) {
			m.until = q.now.Add(time.Duration(in.VisibilityTimeout) * time.Second)
		}
	}
	return &sqs.ChangeMessageVisibilityOutput{}, nil
}

// unsigned stands for the check of a signature, which is package sns's
// and tested there: it takes what is marked as the service's.
type unsigned struct{ away bool }

func (u *unsigned) Notification(_ context.Context, raw []byte) (string, error) {
	if u.away {
		return "", errorx.New(errorx.KindUnavailable, "no certificate now")
	}
	var body struct {
		Signed  bool
		Message string
	}
	if json.Unmarshal(raw, &body) != nil || !body.Signed {
		return "", errorx.New(errorx.KindPermissionDenied, "not signed")
	}
	return body.Message, nil
}

const bucket, prefix = "mail", "in/"

// objects holds what SES put, which may be larger than what garam puts
// in a store.
type objects map[string][]byte

func (o objects) Size(_ context.Context, name string) (int64, error) {
	data, ok := o[name]
	if !ok {
		return 0, blob.ErrNotFound
	}
	return int64(len(data)), nil
}

func (o objects) Stream(_ context.Context, name string, limit int64) (io.ReadCloser, error) {
	data, ok := o[name]
	if !ok {
		return nil, blob.ErrNotFound
	}
	return blob.Limit(io.NopCloser(bytes.NewReader(data)), limit), nil
}

func (o objects) Delete(_ context.Context, names []string) error {
	for _, name := range names {
		delete(o, name)
	}
	return nil
}

type service struct {
	queue   *queue
	objects objects
	signed  *unsigned
	source  *ses.Source
	unfit   int
}

func newService(t *testing.T) *service {
	t.Helper()
	s := &service{queue: &queue{now: time.Now()}, objects: objects{}, signed: &unsigned{}}
	var err error
	s.source, err = ses.New(ses.Config{
		Queue: s.queue, QueueURL: "https://queue.test/1", Objects: s.objects, Announcements: s.signed,
		Bucket: bucket, Prefix: prefix, Hidden: time.Minute, Logger: slog.New(slog.DiscardHandler),
		Unfit: func() { s.unfit++ },
	})
	require.NoError(t, err)
	return s
}

var spoken = map[source.Judged]string{source.Passed: "PASS", source.Failed: "FAIL", source.NotKnown: "GRAY"}

// announce writes what SES writes of t.
func announce(t source.Taken, inBucket, key string) map[string]any {
	return map[string]any{
		"notificationType": "Received",
		"mail":             map[string]any{"messageId": t.ID},
		"receipt": map[string]any{
			"timestamp": t.ReceivedAt, "recipients": t.To,
			"spamVerdict":  map[string]any{"status": spoken[t.Spam]},
			"virusVerdict": map[string]any{"status": spoken[t.Virus]},
			"dmarcVerdict": map[string]any{"status": spoken[t.DMARC]},
			"dmarcPolicy":  string(t.Asks),
			"action":       map[string]any{"type": "S3", "bucketName": inBucket, "objectKey": key},
		},
	}
}

func (s *service) publish(t *testing.T, signed bool, announced map[string]any) {
	t.Helper()
	message, err := json.Marshal(announced)
	require.NoError(t, err)
	body, err := json.Marshal(map[string]any{"Signed": signed, "Message": string(message)})
	require.NoError(t, err)
	s.queue.put(string(body))
}

func TestSource_KeepsTheContract(t *testing.T) {
	sourcetest.Run(t, func(t *testing.T) sourcetest.Harness {
		s := newService(t)
		return sourcetest.Harness{
			Source: s.source,
			Deliver: func(taken source.Taken, raw []byte) {
				s.objects[taken.ID] = raw
				s.publish(t, true, announce(taken, bucket, prefix+taken.ID))
			},
			Elapse: func() { s.queue.now = s.queue.now.Add(time.Minute) },
			Pass:   func(d time.Duration) { s.queue.now = s.queue.now.Add(d) },
		}
	})
}

func TestSource_LeavesAnAnnouncementThatDoesNotFitWhatIsSet(t *testing.T) {
	ctx := context.Background()
	email := source.Taken{ID: "one", To: []string{"a@mail.acme.test"}, ReceivedAt: time.Now()}
	setup := announce(email, bucket, prefix+"one")
	setup["notificationType"] = "AmazonSnsSubscriptionSucceeded"
	for name, one := range map[string]struct {
		signed    bool
		announced map[string]any
	}{
		"not the service's":    {false, announce(email, bucket, prefix+"one")},
		"of another bucket":    {true, announce(email, "other", prefix+"one")},
		"outside the prefix":   {true, announce(email, bucket, "elsewhere/one")},
		"of no received email": {true, setup},
	} {
		s := newService(t)
		s.objects["one"] = []byte("raw")
		s.publish(t, one.signed, one.announced)

		_, err := s.source.Take(ctx)

		assert.ErrorIs(t, err, source.ErrNone, name)
		assert.Len(t, s.queue.messages, 1, name)
		assert.Equal(t, 1, s.unfit, name)
		assert.Contains(t, s.objects, "one", name)
		s.queue.now = s.queue.now.Add(time.Minute)
		_, err = s.source.Take(ctx)
		assert.ErrorIs(t, err, source.ErrNone, name)
		assert.Equal(t, 1, s.unfit, "left for an hour: %s", name)
	}
}

func TestSource_DeletesTheAnnouncementOfAnObjectThatIsGone(t *testing.T) {
	s := newService(t)
	s.publish(t, true, announce(source.Taken{ID: "one"}, bucket, prefix+"gone"))

	_, err := s.source.Take(context.Background())

	assert.ErrorIs(t, err, source.ErrNone)
	assert.Empty(t, s.queue.messages)
	assert.Zero(t, s.unfit)
}

func TestSource_AnAnnouncementThatCannotBeCheckedNowComesAgain(t *testing.T) {
	s := newService(t)
	s.publish(t, true, announce(source.Taken{ID: "one"}, bucket, prefix+"one"))
	s.signed.away = true

	_, err := s.source.Take(context.Background())

	assert.Equal(t, errorx.KindUnavailable, errorx.KindOf(err))
	assert.Len(t, s.queue.messages, 1)
}
