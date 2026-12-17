package identity

import (
	"context"
	"crypto/rsa"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The bounds on a JWKS URL's cache. One app's URL is asked at most
// once in jwksMinInterval, whatever asks and however it answered, and
// a set is held no longer than jwksMaxAge before it is asked for again.
const (
	jwksMinInterval = time.Minute
	jwksMaxAge      = time.Hour
	jwksTimeout     = 5 * time.Second
	jwksMaxBytes    = 64 << 10
)

// publishedKID is what a published `kid` is made of: an assertion's
// header admits no other, so a key named otherwise would never verify.
var publishedKID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// JWKSURLs is where each platform app publishes its public keys as a
// JSON Web Key Set (RFC 7517), by the app's slug.
type JWKSURLs map[string]string

// ParseJWKSURLs reads a JSON object from a platform app's slug to its
// JWKS URL. A name that is not a slug, and a URL that is not an
// absolute https URL with no user information or fragment, are refused:
// whoever answers the URL decides what authenticates the app.
func ParseJWKSURLs(raw []byte) (JWKSURLs, error) {
	var urls JWKSURLs
	if err := json.Unmarshal(raw, &urls); err != nil {
		return nil, errorx.Wrap(err, "identity: JWKS URLs are a JSON object from a slug to a URL", errorx.KindInvalidArgument)
	}
	for slug, location := range urls {
		if _, err := app.AppGRN(grn.RootOwner, slug); err != nil {
			return nil, errorx.New(errorx.KindInvalidArgument, "identity: JWKS URLs name an app that is not a slug")
		}
		u, err := url.Parse(location)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" {
			return nil, errorx.New(errorx.KindInvalidArgument,
				"identity: the JWKS URL of "+slug+" is not an absolute https URL with no user information or fragment")
		}
	}
	return urls, nil
}

// parsePublishedKeys reads a published set: at most [MaxServiceKeys]
// public RSA keys of a supported size, each with a `kid` of its own, whose `alg` is RS256
// and `use` sig where it states them.
func parsePublishedKeys(raw []byte) ([]operator.Key, error) {
	var set struct {
		Keys *[]jose.JSONWebKey `json:"keys"`
	}
	if err := json.Unmarshal(raw, &set); err != nil || set.Keys == nil {
		return nil, errorx.New(errorx.KindInvalidArgument, "identity: not a JSON Web Key Set")
	}
	if len(*set.Keys) > MaxServiceKeys {
		return nil, errorx.New(errorx.KindInvalidArgument, "identity: an app holds at most two keys")
	}
	keys := make([]operator.Key, 0, len(*set.Keys))
	for _, k := range *set.Keys {
		// A private or symmetric key is another type, so it is refused too.
		public, ok := k.Key.(*rsa.PublicKey)
		if !ok {
			return nil, errorx.New(errorx.KindInvalidArgument, "identity: a published key is not a public RSA key")
		}
		if bits := public.N.BitLen(); bits < operator.MinKeyBits || bits > operator.MaxKeyBits {
			return nil, errorx.New(errorx.KindInvalidArgument, "identity: a published key is not of 2048 to 4096 bits")
		}
		if !publishedKID.MatchString(k.KeyID) ||
			slices.ContainsFunc(keys, func(held operator.Key) bool { return held.KID == k.KeyID }) {
			return nil, errorx.New(errorx.KindInvalidArgument, "identity: a published key has no base64url kid of its own")
		}
		if (k.Algorithm != "" && k.Algorithm != operator.KeyAlgorithm) || (k.Use != "" && k.Use != "sig") {
			return nil, errorx.New(errorx.KindInvalidArgument, "identity: a published key is not for RS256 signatures")
		}
		keys = append(keys, operator.Key{KID: k.KeyID, Algorithm: operator.KeyAlgorithm, Public: public})
	}
	return keys, nil
}

// JWKSConfig is what [NewJWKSKeys] is built from.
type JWKSConfig struct {
	// URLs is where each app publishes its keys.
	URLs JWKSURLs
	// Other answers an app URLs does not name; nil holds no key for it.
	Other KeySource
	// Logger takes each failed fetch with its cause.
	Logger *slog.Logger
	// Client fetches the sets; nil takes a default one. It follows no
	// redirect either way.
	Client *http.Client
	// Now supplies the time the cache is aged by; nil takes time.Now.
	Now func() time.Time
}

// JWKSKeys is a [KeySource] that reads an app's keys from the URL the
// app publishes them at. A set is cached for the `max-age` of the
// answer's Cache-Control, between one minute and one hour, and asked
// for again sooner where an assertion names a `kid` it does not hold.
// The URL is asked at most once a minute. A fetch that fails keeps the
// last set that was read; with none read yet the app's keys are
// unavailable. Nothing is fetched before an app is first asked for.
type JWKSKeys struct {
	other  KeySource
	logger *slog.Logger
	client *http.Client
	now    func() time.Time
	apps   map[string]*publishedSet
}

// publishedSet is one app's cache. Its lock is held across a fetch, so
// concurrent authentications wait for the one fetch.
type publishedSet struct {
	url string

	mu      sync.Mutex
	keys    []operator.Key
	held    bool
	expires time.Time
	asked   time.Time
}

// NewJWKSKeys builds the source.
func NewJWKSKeys(cfg JWKSConfig) *JWKSKeys {
	client := http.Client{}
	if cfg.Client != nil {
		client = *cfg.Client
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client.Timeout = jwksTimeout
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	apps := make(map[string]*publishedSet, len(cfg.URLs))
	for slug, location := range cfg.URLs {
		apps[slug] = &publishedSet{url: location}
	}
	return &JWKSKeys{other: cfg.Other, logger: cfg.Logger, client: &client, now: now, apps: apps}
}

// Keys answers slug's published keys, fetching them where the cache has
// expired or holds no key named kid.
func (j *JWKSKeys) Keys(ctx context.Context, slug, kid string) ([]operator.Key, error) {
	set, named := j.apps[slug]
	if !named {
		if j.other == nil {
			return nil, nil
		}
		return j.other.Keys(ctx, slug, kid)
	}
	set.mu.Lock()
	defer set.mu.Unlock()

	now := j.now()
	stale := !set.held || !now.Before(set.expires) ||
		!slices.ContainsFunc(set.keys, func(k operator.Key) bool { return k.KID == kid })
	if stale && (set.asked.IsZero() || now.Sub(set.asked) >= jwksMinInterval) {
		set.asked = now
		// A caller that goes away must not spend the minute's one fetch.
		keys, age, err := j.fetch(context.WithoutCancel(ctx), set.url)
		if err != nil {
			j.logger.WarnContext(ctx, "JWKS fetch failed",
				slog.String("app", slug), slog.Bool("last_set_kept", set.held), slog.String("error", err.Error()))
		} else {
			set.keys, set.held, set.expires = keys, true, now.Add(age)
		}
	}
	if !set.held {
		return nil, errorx.New(errorx.KindUnavailable, "identity: the published keys of "+slug+" have not been read")
	}
	return set.keys, nil
}

func (j *JWKSKeys) fetch(ctx context.Context, location string) ([]operator.Key, time.Duration, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	if err != nil {
		return nil, 0, errorx.Wrap(err, "identity: JWKS request", errorx.KindInternal)
	}
	response, err := j.client.Do(request)
	if err != nil {
		return nil, 0, errorx.Wrap(err, "identity: JWKS request", errorx.KindUnavailable)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return nil, 0, errorx.New(errorx.KindUnavailable, "identity: JWKS answered "+strconv.Itoa(response.StatusCode))
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, jwksMaxBytes+1))
	if err != nil {
		return nil, 0, errorx.Wrap(err, "identity: JWKS body", errorx.KindUnavailable)
	}
	if len(raw) > jwksMaxBytes {
		return nil, 0, errorx.New(errorx.KindUnavailable, "identity: JWKS body is too large")
	}
	keys, err := parsePublishedKeys(raw)
	if err != nil {
		return nil, 0, err
	}
	return keys, cacheAge(response.Header.Values("Cache-Control")), nil
}

// cacheAge is the `max-age` of the Cache-Control values, held between
// the cache's bounds. No max-age, no-cache and no-store are the lower
// bound.
func cacheAge(values []string) time.Duration {
	age := jwksMinInterval
	for _, directive := range strings.Split(strings.ToLower(strings.Join(values, ",")), ",") {
		name, value, _ := strings.Cut(strings.TrimSpace(directive), "=")
		switch name {
		case "no-cache", "no-store":
			return jwksMinInterval
		case "max-age":
			seconds, err := strconv.ParseUint(value, 10, 32)
			if err == nil {
				age = min(max(time.Duration(seconds)*time.Second, jwksMinInterval), jwksMaxAge)
			}
		}
	}
	return age
}
