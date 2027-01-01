// Package ses is the mail service's names over Amazon SES (ADR-0476
// decision 3). It creates, reads and deletes a domain identity and
// makes no other call. An identity it creates is tagged, which is how
// it tells its own from one somebody else put there, so its credential
// needs those three and the tagging of an identity.
package ses

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam/lib/errorx"
)

const (
	// timeout bounds one request.
	timeout = 10 * time.Second
	// signingZone is where the service publishes the keys an identity is
	// signed with, where it names none.
	signingZone = "dkim.amazonses.com"
	// tagKey and tagValue mark an identity garam created.
	tagKey, tagValue = "made-by", "garam"
	// receivingPriority is of the one MX record.
	receivingPriority = 10
)

// Config is where the service is and who garam is to it.
type Config struct {
	Region, AccessKey, SecretKey string
	// Endpoint replaces the region's own, or is empty.
	Endpoint string
}

// Domains implements agentemail.Domains.
type Domains struct {
	client    *sesv2.Client
	receiving string
}

var _ agentemail.Domains = (*Domains)(nil)

// New answers the Domains of cfg. It dials nothing.
func New(cfg Config) (*Domains, error) {
	if !region(cfg.Region) || cfg.AccessKey == "" || cfg.SecretKey == "" {
		return nil, errorx.New(errorx.KindInvalidArgument, "ses: a region and a credential are required")
	}
	// The options are written here rather than loaded, so that nothing of
	// the host's environment or files is read.
	options := sesv2.Options{
		Region:      cfg.Region,
		Credentials: aws.NewCredentialsCache(credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, "")),
		HTTPClient:  awshttp.NewBuildableClient().WithTimeout(timeout),
	}
	if cfg.Endpoint != "" {
		options.BaseEndpoint = aws.String(cfg.Endpoint)
	}
	return &Domains{client: sesv2.New(options), receiving: "inbound-smtp." + cfg.Region + ".amazonaws.com"}, nil
}

// region reports whether given can be a region's name, which becomes
// part of a host name a person is told to point their email at.
func region(given string) bool {
	return given != "" && strings.Trim(given, "abcdefghijklmnopqrstuvwxyz0123456789-") == ""
}

// identity refuses an address: the service would take one for an
// identity of its own and write to it.
func identity(name string) (*string, error) {
	if name == "" || strings.Contains(name, "@") {
		return nil, errorx.New(errorx.KindInvalidArgument, "ses: a domain name is required")
	}
	return aws.String(name), nil
}

// Add implements agentemail.Domains.
func (d *Domains) Add(ctx context.Context, name string) (bool, error) {
	id, err := identity(name)
	if err != nil {
		return false, err
	}
	_, err = d.client.CreateEmailIdentity(ctx, &sesv2.CreateEmailIdentityInput{
		EmailIdentity: id,
		Tags:          []types.Tag{{Key: aws.String(tagKey), Value: aws.String(tagValue)}},
	})
	// It may be one garam created and did not hear of.
	if _, there := errors.AsType[*types.AlreadyExistsException](err); there {
		out, err := d.get(ctx, name)
		if err != nil {
			return false, err
		}
		return ours(out), nil
	}
	if err != nil {
		return false, errorx.Wrap(err, "ses: create the identity", errorx.KindUnavailable)
	}
	return true, nil
}

func (d *Domains) get(ctx context.Context, name string) (*sesv2.GetEmailIdentityOutput, error) {
	id, err := identity(name)
	if err != nil {
		return nil, err
	}
	out, err := d.client.GetEmailIdentity(ctx, &sesv2.GetEmailIdentityInput{EmailIdentity: id})
	if _, gone := errors.AsType[*types.NotFoundException](err); gone {
		return nil, errorx.New(errorx.KindNotFound, "the service was not told of this name")
	}
	if err != nil {
		return nil, errorx.Wrap(err, "ses: read the identity", errorx.KindUnavailable)
	}
	return out, nil
}

func ours(out *sesv2.GetEmailIdentityOutput) bool {
	return slices.ContainsFunc(out.Tags, func(t types.Tag) bool {
		return aws.ToString(t.Key) == tagKey && aws.ToString(t.Value) == tagValue
	})
}

// Records implements agentemail.Domains.
func (d *Domains) Records(ctx context.Context, name string) (agentemail.Records, error) {
	out, err := d.get(ctx, name)
	if err != nil {
		return agentemail.Records{}, err
	}
	dkim := out.DkimAttributes
	// A name with no key to publish cannot be told what to set.
	if dkim == nil || len(dkim.Tokens) == 0 {
		return agentemail.Records{}, errorx.New(errorx.KindUnavailable, "ses: the identity has no signing records")
	}
	zone := aws.ToString(dkim.SigningHostedZone)
	if zone == "" {
		zone = signingZone
	}
	records := agentemail.Records{Receiving: []agentemail.Record{{
		Type: agentemail.RecordMX, Name: name, Value: d.receiving, Priority: receivingPriority,
	}}}
	for _, token := range dkim.Tokens {
		records.Signing = append(records.Signing, agentemail.Record{
			Type: agentemail.RecordCNAME, Name: token + "._domainkey." + name, Value: token + "." + zone,
		})
	}
	return records, nil
}

// Seen implements agentemail.Domains.
func (d *Domains) Seen(ctx context.Context, name string) (agentemail.Sight, error) {
	out, err := d.get(ctx, name)
	if err != nil {
		return "", err
	}
	if out.DkimAttributes == nil {
		return agentemail.SightPending, nil
	}
	switch out.DkimAttributes.Status {
	case types.DkimStatusSuccess:
		if out.VerifiedForSendingStatus {
			return agentemail.SightSeen, nil
		}
	case types.DkimStatusFailed:
		return agentemail.SightFailed, nil
	case types.DkimStatusTemporaryFailure:
		return agentemail.SightUnsure, nil
	}
	return agentemail.SightPending, nil
}

// Remove implements agentemail.Domains.
func (d *Domains) Remove(ctx context.Context, name string) error {
	out, err := d.get(ctx, name)
	if errorx.IsKind(err, errorx.KindNotFound) {
		return nil
	}
	if err != nil || !ours(out) {
		return err
	}
	_, err = d.client.DeleteEmailIdentity(ctx, &sesv2.DeleteEmailIdentityInput{
		EmailIdentity: aws.String(name),
	})
	if _, gone := errors.AsType[*types.NotFoundException](err); gone {
		return nil
	}
	if err != nil {
		return errorx.Wrap(err, "ses: delete the identity", errorx.KindUnavailable)
	}
	return nil
}
