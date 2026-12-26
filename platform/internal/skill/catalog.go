package skill

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/skilltext"
)

// garam's list of public skills (ADR-0431 decision 6), as this process
// last read it. It is held in memory alone, so a list published before
// the one held is refused until the process ends.

const (
	// CatalogEvery is how often the list is read again.
	CatalogEvery = time.Hour
	// catalogFormat is the one format of the list this release reads.
	catalogFormat = 1
	// maxCatalogBytes is the most bytes the list holds.
	maxCatalogBytes = 4 << 20
	// catalogWait is how long a read of the list takes at most.
	catalogWait = 20 * time.Second
	// catalogTrusted is how old a read is at most where a skill is added
	// from it.
	catalogTrusted = 24 * time.Hour
	// maxPublicID is the most characters an entry's ID holds.
	maxPublicID = 64
)

var (
	publicID     = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	publicCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

var (
	// ErrListUnread is a list never read, or one read too long ago to
	// add from.
	ErrListUnread = errorx.New(errorx.KindUnavailable, "the list of public skills has not been read")
	// ErrNotListed is a skill the list does not hold.
	ErrNotListed = errorx.New(errorx.KindNotFound, "the skill is not in the list of public skills")

	errCatalog = errorx.New(errorx.KindUnavailable, "the list of public skills was not read")
	errBehind  = errorx.New(errorx.KindUnavailable, "the list of public skills that was read is older than the one held")
)

// Words is a line of an entry in both languages of the apps.
type Words struct {
	Ko string `json:"ko"`
	En string `json:"en"`
}

// PublicSource is where an entry's text is taken from.
type PublicSource struct {
	Author     string `json:"author"`
	Repository string `json:"repository"`
	Path       string `json:"path"`
	Commit     string `json:"commit"`
}

// License is the licence a text is given on under, in full.
type License struct {
	SPDX string `json:"spdx"`
	Text string `json:"text"`
}

// PublicSkill is one entry of the list.
type PublicSkill struct {
	ID         string   `json:"id"`
	Version    int      `json:"version"`
	Name       Words    `json:"name"`
	Summary    Words    `json:"summary"`
	Categories []string `json:"categories"`
	Body       string   `json:"body"`
	SHA256     string   `json:"sha256"`
	// Left counts the files of the source's folder that are not taken.
	Left    int          `json:"left"`
	Source  PublicSource `json:"source"`
	License License      `json:"license"`
}

// Catalog is the list at one address, which the deployment names and no
// caller does.
type Catalog struct {
	address string
	client  *http.Client
	now     func() time.Time

	mu    sync.Mutex
	items []PublicSkill
	// sequence is the held list's, and zero where it names none.
	sequence int64
	readAt   time.Time
}

// NewCatalog returns the list at address, not read yet. now is the
// clock.
func NewCatalog(address string, now func() time.Time) *Catalog {
	return &Catalog{
		address: address,
		client: &http.Client{
			// The list is where it is named and nowhere else.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		now: now,
	}
}

// Run reads the list now and every CatalogEvery until ctx ends. failed
// is told a read that left the list as it was.
func (c *Catalog) Run(ctx context.Context, failed func(error)) {
	tick := time.NewTicker(CatalogEvery)
	defer tick.Stop()
	for {
		if err := c.Read(ctx); err != nil && ctx.Err() == nil {
			failed(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Listed answers the entries of the list as last read and when that was,
// ErrListUnread where it never was.
func (c *Catalog) Listed() ([]PublicSkill, time.Time, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.readAt.IsZero() {
		return nil, time.Time{}, ErrListUnread
	}
	return slices.Clone(c.items), c.readAt, nil
}

// Addable answers the entry id of a list a skill can be added from.
func (c *Catalog) Addable(id string) (PublicSkill, error) {
	items, readAt, err := c.Listed()
	if err != nil {
		return PublicSkill{}, err
	}
	if c.now().Sub(readAt) > catalogTrusted {
		return PublicSkill{}, ErrListUnread
	}
	i := slices.IndexFunc(items, func(one PublicSkill) bool { return one.ID == id })
	if i < 0 {
		return PublicSkill{}, ErrNotListed
	}
	return items[i], nil
}

// Read reads the list again. A read that fails, and one that answers a
// list published before the one held, leaves the last one in place.
func (c *Catalog) Read(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, catalogWait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.address, nil)
	if err != nil {
		return errorx.Wrap(errCatalog, err.Error())
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return errorx.Wrap(errCatalog, err.Error())
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return errorx.Wrap(errCatalog, "it answered "+resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxCatalogBytes+1))
	if err != nil {
		return errorx.Wrap(errCatalog, err.Error())
	}
	if len(raw) > maxCatalogBytes {
		return errorx.Wrap(errCatalog, "it is too long")
	}
	items, sequence, err := parseCatalog(raw)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// Else what was taken off the list could be put back by serving an
	// earlier file again.
	if sequence < c.sequence {
		return errBehind
	}
	c.items, c.sequence, c.readAt = items, sequence, c.now()
	return nil
}

// parseCatalog answers the entries of a list that are as the list says,
// and the list's sequence, zero where it names none. No error and no log
// of it holds an entry's words.
func parseCatalog(raw []byte) ([]PublicSkill, int64, error) {
	var form struct {
		Format int `json:"format"`
	}
	if err := json.Unmarshal(raw, &form); err != nil {
		return nil, 0, errorx.Wrap(errCatalog, "it is not JSON")
	}
	// Before the entries: a later format may hold them otherwise.
	if form.Format != catalogFormat {
		return nil, 0, errorx.Wrap(errCatalog, "it is of another format")
	}
	var list struct {
		Sequence int64             `json:"sequence"`
		Items    []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, 0, errorx.Wrap(errCatalog, "it is not a list")
	}
	items := []PublicSkill{}
	seen := map[string]bool{}
	for _, one := range list.Items {
		var item PublicSkill
		if err := json.Unmarshal(one, &item); err != nil || seen[item.ID] || !item.holds() {
			id := ""
			if len(item.ID) <= maxPublicID && publicID.MatchString(item.ID) {
				id = item.ID
			}
			slog.Warn("an entry of the list of public skills is left out", slog.String("id", id))
			continue
		}
		seen[item.ID] = true
		items = append(items, item)
	}
	return items, list.Sequence, nil
}

// holds says whether the entry is as it says and as a skill is to be.
func (p PublicSkill) holds() bool {
	if len(p.ID) > maxPublicID || !publicID.MatchString(p.ID) || p.Version < 1 || p.Left < 0 ||
		p.SHA256 != skilltext.Sum(p.Body) || !strings.HasPrefix(p.Source.Repository, "https://") ||
		!publicCommit.MatchString(p.Source.Commit) {
		return false
	}
	// A carriage return is dropped where a page is written, so that
	// another text than the shown one would be kept.
	if strings.Contains(p.Body, "\r") || strings.TrimSpace(p.License.Text) == "" ||
		!skilltext.Visible(p.License.Text) {
		return false
	}
	lines := append([]string{p.Source.Author, p.Source.Repository, p.Source.Path, p.License.SPDX}, p.Categories...)
	if slices.ContainsFunc(lines, func(line string) bool { return !skilltext.Plain(line) }) {
		return false
	}
	return skilltext.Check(skilltext.Text{Name: p.Name.Ko, Summary: p.Summary.Ko, Body: p.Body}) == nil &&
		skilltext.Check(skilltext.Text{Name: p.Name.En, Summary: p.Summary.En, Body: p.Body}) == nil
}
