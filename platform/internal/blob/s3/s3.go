// Package s3 keeps objects in an S3-compatible store (ADR-0385). It uses
// PutObject, GetObject, DeleteObjects and ListObjectsV2 alone, and
// relies on no versioning, lifecycle rule, multipart upload or
// server-side encryption of the bucket.
package s3

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/credentials"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"

	"github.com/garamsh/garam-server/platform/internal/blob"
	"github.com/garamsh/garam/lib/errorx"
)

// deleteBatch is the most names one DeleteObjects request takes.
const deleteBatch = 1000

// Config names a bucket and the credential that reaches it.
type Config struct {
	Endpoint string
	Region   string
	Bucket   string
	// Prefix is the folder every name is in: a "/" is put after one
	// that ends in none, so "prod" holds nothing of "prod-backup/".
	Prefix    string
	AccessKey string
	SecretKey string
	// Timeout limits one call, its retries included. Zero is
	// blob.CallLimit.
	Timeout time.Duration
}

// Store is a blob.Store over one bucket and prefix.
type Store struct {
	client  *awss3.Client
	bucket  string
	prefix  string
	timeout time.Duration
}

var _ blob.Store = (*Store)(nil)

// New returns a store over cfg's bucket. It reaches nothing: a store
// that is down fails the calls and not this.
func New(cfg Config) (*Store, error) {
	// The URL is not quoted in the refusal, since one written with a
	// credential in it would be logged with it.
	u, err := url.Parse(cfg.Endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errorx.New(errorx.KindInvalidArgument, "s3: the endpoint is an http or https URL with a host and no credential, query or fragment")
	}
	timeout := cfg.Timeout
	if timeout == 0 {
		timeout = blob.CallLimit
	}
	// The options are written here rather than loaded, so no AWS_*
	// variable or shared file of the host moves where objects go. A
	// checksum is sent and checked only where an operation requires
	// one: other S3 implementations may refuse the SDK's default.
	client := awss3.New(awss3.Options{
		Region:                     cfg.Region,
		BaseEndpoint:               aws.String(cfg.Endpoint),
		UsePathStyle:               true,
		Credentials:                credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, ""),
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	})
	prefix := cfg.Prefix
	if prefix != "" && !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	return &Store{client: client, bucket: cfg.Bucket, prefix: prefix, timeout: timeout}, nil
}

// Put stores data under name.
func (s *Store) Put(ctx context.Context, name string, data []byte) error {
	if len(data) > blob.MaxObjectSize {
		return errorx.New(errorx.KindInvalidArgument, "s3: put: the object is larger than the store holds")
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	_, err := s.client.PutObject(ctx, &awss3.PutObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(s.prefix + name),
		Body:   bytes.NewReader(data),
	})
	if err != nil {
		return failed("put", err)
	}
	return nil
}

// Get returns what name holds, refusing an object larger than the store
// is given.
func (s *Store) Get(ctx context.Context, name string) (data []byte, err error) {
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	out, err := s.client.GetObject(ctx, &awss3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(s.prefix + name),
	})
	if err != nil {
		var missing *types.NoSuchKey
		if errors.As(err, &missing) {
			return nil, blob.ErrNotFound
		}
		return nil, failed("get", err)
	}
	defer func() {
		if closing := out.Body.Close(); closing != nil && err == nil {
			data, err = nil, failed("get", closing)
		}
	}()
	data, err = io.ReadAll(io.LimitReader(out.Body, blob.MaxObjectSize+1))
	if err != nil {
		return nil, failed("get", err)
	}
	if len(data) > blob.MaxObjectSize {
		return nil, errorx.New(errorx.KindDataLoss, "s3: get: the object is larger than any that was stored")
	}
	return data, nil
}

// Stream reads what name holds as it arrives. The time limit is on the
// answer and on each read, not on the whole: what the caller does between
// two reads is not the store's time.
func (s *Store) Stream(ctx context.Context, name string, limit int64) (io.ReadCloser, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	stall := time.AfterFunc(s.timeout, func() { cancel(context.DeadlineExceeded) })
	out, err := s.client.GetObject(ctx, &awss3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(s.prefix + name),
	})
	stall.Stop()
	if err != nil {
		defer cancel(nil)
		var missing *types.NoSuchKey
		if errors.As(err, &missing) {
			return nil, blob.ErrNotFound
		}
		return nil, failed("stream", errors.Join(context.Cause(ctx), err))
	}
	body := &stream{ctx: ctx, cancel: cancel, stall: stall, timeout: s.timeout, body: out.Body}
	return blob.Limit(body, limit), nil
}

// Size answers how many bytes name holds, or blob.ErrNotFound.
func (s *Store) Size(ctx context.Context, name string) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	out, err := s.client.HeadObject(ctx, &awss3.HeadObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(s.prefix + name),
	})
	if err != nil {
		var missing *types.NotFound
		if errors.As(err, &missing) {
			return 0, blob.ErrNotFound
		}
		return 0, failed("size", err)
	}
	return aws.ToInt64(out.ContentLength), nil
}

// stream is the body of an object being read, each read under the time
// limit of a call.
type stream struct {
	ctx     context.Context
	cancel  context.CancelCauseFunc
	stall   *time.Timer
	timeout time.Duration
	body    io.ReadCloser
}

func (s *stream) Read(p []byte) (int, error) {
	s.stall.Reset(s.timeout)
	n, err := s.body.Read(p)
	s.stall.Stop()
	if err != nil && err != io.EOF {
		return n, errorx.Wrap(errors.Join(context.Cause(s.ctx), err), "s3: stream", errorx.KindUnavailable)
	}
	return n, err
}

func (s *stream) Close() error {
	s.stall.Stop()
	defer s.cancel(nil)
	if err := s.body.Close(); err != nil {
		return failed("stream", err)
	}
	return nil
}

// Delete removes the objects names name, a batch a request.
func (s *Store) Delete(ctx context.Context, names []string) error {
	var remain []string
	var refused error
	for batch := range slices.Chunk(names, deleteBatch) {
		err := s.deleteOnce(ctx, batch)
		var some *blob.NotDeletedError
		switch {
		case errors.As(err, &some):
			remain = append(remain, some.Names...)
			refused = some.Unwrap()
		case err != nil:
			return err
		}
	}
	if len(remain) > 0 {
		return blob.NotDeleted(remain, refused)
	}
	return nil
}

func (s *Store) deleteOnce(ctx context.Context, names []string) error {
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	ids := make([]types.ObjectIdentifier, len(names))
	for i, name := range names {
		ids[i] = types.ObjectIdentifier{Key: aws.String(s.prefix + name)}
	}
	out, err := s.client.DeleteObjects(ctx, &awss3.DeleteObjectsInput{
		Bucket: aws.String(s.bucket),
		Delete: &types.Delete{Objects: ids, Quiet: aws.Bool(true)},
	})
	if err != nil {
		return failed("delete", err)
	}
	var remain []string
	first := ""
	for _, e := range out.Errors {
		if code := aws.ToString(e.Code); code != "NoSuchKey" {
			if len(remain) == 0 {
				first = code
			}
			remain = append(remain, strings.TrimPrefix(aws.ToString(e.Key), s.prefix))
		}
	}
	if len(remain) > 0 {
		return blob.NotDeleted(remain, errorx.New(errorx.KindUnavailable, "s3: delete: the store answered "+first))
	}
	return nil
}

// List yields every object under the prefix, a page a request, with the
// prefix taken off the names.
func (s *Store) List(ctx context.Context) iter.Seq2[blob.Object, error] {
	return func(yield func(blob.Object, error) bool) {
		pages := awss3.NewListObjectsV2Paginator(s.client, &awss3.ListObjectsV2Input{
			Bucket: aws.String(s.bucket),
			Prefix: aws.String(s.prefix),
		})
		for pages.HasMorePages() {
			page, err := s.nextPage(ctx, pages)
			if err != nil {
				yield(blob.Object{}, failed("list", err))
				return
			}
			for _, o := range page.Contents {
				listed := blob.Object{
					Name:     strings.TrimPrefix(aws.ToString(o.Key), s.prefix),
					Modified: aws.ToTime(o.LastModified),
				}
				if !yield(listed, nil) {
					return
				}
			}
		}
	}
}

func (s *Store) nextPage(ctx context.Context, pages *awss3.ListObjectsV2Paginator) (*awss3.ListObjectsV2Output, error) {
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	return pages.NextPage(ctx)
}

// failed keeps of an answer of the store its status and code alone: the
// message and the body are the store's words and can repeat what a
// request carried, the access key among it.
func failed(op string, err error) error {
	var answer *awshttp.ResponseError
	// A request that got no answer is one too, of status 0.
	if !errors.As(err, &answer) || answer.HTTPStatusCode() == 0 {
		return errorx.Wrap(err, "s3: "+op, errorx.KindUnavailable)
	}
	code := ""
	var api smithy.APIError
	if errors.As(err, &api) {
		code = " " + api.ErrorCode()
	}
	return errorx.New(errorx.KindUnavailable,
		fmt.Sprintf("s3: %s: the store answered %d%s", op, answer.HTTPStatusCode(), code))
}
