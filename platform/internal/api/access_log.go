package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/accesslog"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const (
	accessPageSize    = 50
	accessMaxPageSize = 100
	accessMaxWho      = 20
	// accessRecent is what a question with no time reads.
	accessRecent = 7 * 24 * time.Hour
	// accessDeniedKept is how long a denial is kept after it last
	// occurred (ADR-0473 decision 16).
	accessDeniedKept = 90 * 24 * time.Hour
	// accessHeldRead bounds the held names read before the ones the
	// reader may not read are left out.
	accessHeldRead = 1000
)

// changeKinds are the kinds org_changes holds; a document, a task and a
// chat are in the log as refusals alone.
var changeKinds = []string{
	accesslog.KindMembers, accesslog.KindTeams, accesslog.KindProjects, accesslog.KindRules, accesslog.KindSeats,
	accesslog.KindBots, accesslog.KindSkills, accesslog.KindConnectors, accesslog.KindApps, accesslog.KindClusters,
	accesslog.KindProducts, accesslog.KindOrganization, accesslog.KindMail,
}

// AccessLog is what an organization's access log is read from.
type AccessLog struct {
	// Store reads the platform's lines and Records the policy service's.
	Store   accesslog.Store
	Records policyrelay.AccessReader
	// Key answers the key an organization's page tokens are sealed by.
	Key func(ctx context.Context, org grn.GRN) (*seal.Page, error)
}

// WithAccessLog serves an organization's access log. Without it the
// route answers unavailable.
func (s *Server) WithAccessLog(a AccessLog) *Server {
	s.accessLog = &a
	return s
}

// accessAsk is a question of the log, as its parameters say it.
type accessAsk struct {
	Who       []string   `json:"w"`
	WhoKind   string     `json:"wk"`
	Kinds     []string   `json:"k"`
	Result    string     `json:"r"`
	From      *time.Time `json:"f"`
	To        *time.Time `json:"t"`
	Q         string     `json:"q"`
	Automatic bool       `json:"a"`

	size int
}

func (a accessAsk) asks(kind string) bool {
	return len(a.Kinds) == 0 || slices.Contains(a.Kinds, kind)
}

func (a accessAsk) digest() ([]byte, error) {
	encoded, err := json.Marshal(a)
	if err != nil {
		return nil, errorx.Wrap(err, "encode the conditions", errorx.KindInternal)
	}
	sum := sha256.Sum256(encoded)
	return sum[:], nil
}

func accessAskOf(p apigen.ListAccessLogParams) (accessAsk, error) {
	invalid := func(what string) (accessAsk, error) {
		return accessAsk{}, errorx.New(errorx.KindInvalidArgument, what)
	}
	a := accessAsk{size: accessPageSize}
	if p.Who != nil {
		a.Who = slices.Clone(*p.Who)
		if len(a.Who) > accessMaxWho {
			return invalid("who names too many")
		}
		for _, w := range a.Who {
			if _, err := grn.Parse(w); err != nil {
				return invalid("who is not a GRN")
			}
		}
		slices.Sort(a.Who)
		a.Who = slices.Compact(a.Who)
	}
	if p.WhoKind != nil {
		a.WhoKind = string(*p.WhoKind)
		if a.WhoKind != "person" && a.WhoKind != "bot" {
			return invalid("whoKind is not known")
		}
	}
	if p.Kind != nil {
		for _, k := range *p.Kind {
			if !k.Valid() {
				return invalid("kind is not known")
			}
			a.Kinds = append(a.Kinds, string(k))
		}
		slices.Sort(a.Kinds)
		a.Kinds = slices.Compact(a.Kinds)
	}
	if p.Result != nil {
		if !p.Result.Valid() {
			return invalid("result is not known")
		}
		a.Result = string(*p.Result)
	}
	a.From, a.To = p.From, p.To
	if a.From != nil && a.To != nil && a.From.After(*a.To) {
		return invalid("from is after to")
	}
	if p.Q != nil && *p.Q != "" {
		a.Q = *p.Q
		if n := utf8.RuneCountInString(a.Q); n < 2 || n > 100 {
			return invalid("q is not 2 to 100 characters")
		}
		if strings.ContainsRune(a.Q, 0) {
			return invalid("q holds a NUL character")
		}
	}
	a.Automatic = p.Automatic != nil && *p.Automatic
	if p.PageSize != nil {
		switch size := int(*p.PageSize); {
		case size < 0:
			return invalid("pageSize is below 0")
		case size > 0:
			a.size = min(size, accessMaxPageSize)
		}
	}
	return a, nil
}

// ListAccessLog answers one page of an organization's access log,
// merged from the platform's tables and the policy service's
// records (ADR-0473 decisions 11 to 16).
func (s *Server) ListAccessLog(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListAccessLogParams) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	c, err := s.authorizedCaller(r, orgGRN(orgSlug), orgGRN(orgSlug), u, org.ActionAuditRead)
	if err != nil {
		writeError(w, err)
		return
	}
	// What follows decides what the page shows: a reader is refused
	// nothing by being told less, so no refusal of theirs is recorded.
	r = r.WithContext(policydecision.AsProbe(r.Context()))
	ask, err := accessAskOf(params)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.accessLog == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "the access log is not configured"))
		return
	}
	page, err := s.accessPage(r, c, ask, params.PageToken)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// accessRead is one page as its sources answered it.
type accessRead struct {
	changes  []accesslog.Change
	openings []accesslog.Opening
	calls    []accesslog.Call
	staff    []accesslog.StaffRead
	policy   policyrelay.Accessed
	full     bool
	counted  int
}

// accessLine is a line before it is named: its place, and the source it
// is of.
type accessLine struct {
	position accesslog.Position
	change   *accesslog.Change
	opening  *accesslog.Opening
	call     *accesslog.Call
	staff    *accesslog.StaffRead
	record   *policyrelay.AuditRecord
}

func (s *Server) accessPage(r *http.Request, c *caller, ask accessAsk, pageToken *string) (*apigen.AccessLogPage, error) {
	ctx := r.Context()
	names := newAccessNames(s, r, c)
	key, err := s.accessLog.Key(ctx, c.org)
	if err != nil {
		return nil, errorx.Wrap(err, "read the page token key", errorx.KindUnavailable)
	}
	digest, err := ask.digest()
	if err != nil {
		return nil, err
	}

	first := pageToken == nil || *pageToken == ""
	var token accesslog.Token
	if first {
		token, err = s.firstAccessToken(ask, names, c.org)
		token.Digest = digest
	} else {
		token, err = accesslog.OpenToken(key, *pageToken)
		if err == nil && !slices.Equal(token.Digest, digest) {
			err = listfilter.ErrToken
		}
	}
	if err != nil {
		return nil, err
	}

	o, err := s.orgs.GetOrg(ctx, c.org)
	if err != nil {
		return nil, err
	}
	out := &apigen.AccessLogPage{Lines: []apigen.AccessLogLine{}, DeniedSince: o.CreatedAt}
	if kept := time.Now().Add(-accessDeniedKept); kept.After(out.DeniedSince) {
		out.DeniedSince = kept.UTC().Truncate(time.Microsecond)
	}

	openings := ask.asks(accesslog.KindOpened) && ask.Result != string(apigen.AccessLogResultDenied)
	if openings {
		may, err := s.allows(r, c, c.org, org.ActionBotRegister)
		if err != nil {
			return nil, err
		}
		openings, out.OpenedWithheld = may, !may
	}

	read, err := s.readAccess(r, c, ask, token, names, openings, first)
	if err != nil {
		return nil, err
	}

	lines := accessMerge(ask.size+1, read)
	if len(lines) > ask.size {
		lines = lines[:ask.size]
		token.After = lines[len(lines)-1].position
		next, err := token.Seal(key)
		if err != nil {
			return nil, err
		}
		out.NextPageToken = &next
	}
	if out.Lines, err = s.accessLines(r, c, names, lines); err != nil {
		return nil, err
	}

	if first {
		counted := int32(min(read.counted+read.policy.AutomaticCount, accesslog.MaxAutomatic))
		out.AutomaticCount = &counted
	}
	denied := read.policy.DeniedIncomplete
	out.DeniedIncomplete = &denied
	full := read.full
	out.OpenedIncomplete = &full
	if ask.Q != "" {
		out.QHasMore = &token.More
	}
	return out, nil
}

// firstAccessToken fixes what every page of a question reads: its time,
// and what its search found.
func (s *Server) firstAccessToken(ask accessAsk, names *accessNames, orgGRN grn.GRN) (accesslog.Token, error) {
	token := accesslog.Token{To: time.Now().UTC().Truncate(time.Microsecond)}
	switch {
	case ask.From == nil && ask.To == nil:
		token.From = token.To.Add(-accessRecent)
	case ask.From != nil:
		token.From = ask.From.UTC()
	}
	if ask.To != nil {
		token.To = ask.To.UTC()
	}
	if ask.Q == "" {
		return token, nil
	}
	found, more, err := names.named(ask.Q, accesslog.MaxFound)
	if err != nil {
		return accesslog.Token{}, err
	}
	for _, g := range found {
		token.Found = append(token.Found, tokenForm(g))
	}
	held, err := s.accessLog.Store.HeldNames(names.r.Context(), orgGRN.String(), ask.Q, accessHeldRead+1)
	if err != nil {
		return accesslog.Token{}, errorx.Wrap(err, "search the access log's names", errorx.KindUnavailable)
	}
	if len(held) > accessHeldRead {
		held, more = held[:accessHeldRead], true
	}
	items := make([]grn.GRN, 0, len(held))
	for _, h := range held {
		if g := accessItem(orgGRN, h.Kind, h.Item); !slices.Contains(found, g) {
			items = append(items, g)
		}
	}
	if err := names.read(items); err != nil {
		return accesslog.Token{}, err
	}
	for _, g := range items {
		if !names.of(g).readable {
			continue
		}
		if len(token.Found)+len(token.Held) == accesslog.MaxFound {
			more = true
			break
		}
		token.Held = append(token.Held, tokenForm(g))
	}
	token.More = more
	return token, nil
}

// tokenForm is a thing as a page token holds it: its GRN, or for the
// types no manifest declares, whose GRN does not parse, the type and
// the identifier.
func tokenForm(g grn.GRN) string {
	if bareType(g.ServiceType) {
		return g.ServiceType + ":" + g.Identifier
	}
	return g.String()
}

// thingOf is the thing of org that tokenForm wrote s of.
func thingOf(orgGRN grn.GRN, s string) (grn.GRN, error) {
	if serviceType, id, ok := strings.Cut(s, ":"); ok && bareType(serviceType) {
		return grn.New(orgGRN.Identifier, serviceType, id), nil
	}
	return grn.Parse(s)
}

func bareType(serviceType string) bool {
	switch serviceType {
	case accessInvitation, accessProduct, accessConnection, accessMail, accessReference:
		return true
	}
	return false
}

// stillReadable is the things of a token the reader may still read:
// what a token holds is checked again on every page.
func stillReadable(names *accessNames, held []string) ([]grn.GRN, error) {
	grns := make([]grn.GRN, 0, len(held))
	for _, h := range held {
		g, err := thingOf(names.c.org, h)
		if err != nil {
			return nil, listfilter.ErrToken
		}
		grns = append(grns, g)
	}
	if err := names.read(grns); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(grns, func(g grn.GRN) bool { return !names.of(g).readable }), nil
}

// asHeld is the forms org_changes holds things in: a GRN, or for some
// kinds the bare identifier.
func asHeld(grns []grn.GRN) []string {
	out := make([]string, 0, len(grns))
	for _, g := range grns {
		out = append(out, g.String())
		switch g.ServiceType {
		case accessInvitation, accessProduct, accessConnection, accessMail, accessReference, serviceTypeDocument:
			out = append(out, g.Identifier)
		}
	}
	return out
}

// accessItem is the GRN of what a change holds as its item.
func accessItem(orgGRN grn.GRN, kind, item string) grn.GRN {
	if g, err := grn.Parse(item); err == nil {
		return g
	}
	serviceType := accessReference
	switch kind {
	case accesslog.KindMembers:
		serviceType = accessInvitation
	case accesslog.KindProducts:
		serviceType = accessProduct
	case accesslog.KindConnectors:
		serviceType = accessConnection
	case accesslog.KindSkills:
		serviceType = serviceTypeDocument
	case accesslog.KindMail:
		serviceType = accessMail
	}
	return grn.New(orgGRN.Identifier, serviceType, item)
}

// readAccess asks the sources a page needs, at once.
func (s *Server) readAccess(r *http.Request, c *caller, ask accessAsk, token accesslog.Token, names *accessNames, openings, first bool) (accessRead, error) {
	var read accessRead
	denied := ask.Result == string(apigen.AccessLogResultDenied)

	conditions := accesslog.Conditions{Org: c.org.String(), From: token.From, To: token.To, Who: ask.Who, WhoKind: ask.WhoKind, Automatic: ask.Automatic, Result: ask.Result}
	var found []grn.GRN
	if ask.Q != "" {
		var held []grn.GRN
		var err error
		if found, err = stillReadable(names, token.Found); err != nil {
			return read, err
		}
		if held, err = stillReadable(names, token.Held); err != nil {
			return read, err
		}
		conditions.Search = &accesslog.Search{Found: asHeld(found), Held: asHeld(held), Text: ask.Q,
			Connections: identifiersOf(found, accessConnection)}
	}
	if !denied {
		for _, k := range changeKinds {
			if ask.asks(k) {
				conditions.Kinds = append(conditions.Kinds, k)
			}
		}
	}

	query, err := s.accessQuery(r, c, ask, token, found)
	if err != nil {
		return read, err
	}
	query.CountAutomatic = first

	after := func(source accesslog.Source) accesslog.Bound {
		if first {
			return accesslog.Bound{At: token.To}
		}
		return token.After.Bound(source)
	}

	ctx := r.Context()
	var (
		reads  sync.WaitGroup
		mu     sync.Mutex
		failed []error
	)
	asking := func(what string, f func() error) {
		reads.Go(func() {
			if err := f(); err != nil {
				mu.Lock()
				defer mu.Unlock()
				failed = append(failed, errorx.Wrap(err, what, errorx.KindUnavailable))
			}
		})
	}
	if len(conditions.Kinds) > 0 {
		asking("read the changes", func() (err error) {
			read.changes, err = s.accessLog.Store.Changes(ctx, conditions, after(accesslog.Changes), ask.size+1)
			return err
		})
		if first {
			asking("count the changes", func() (err error) {
				read.counted, err = s.accessLog.Store.CountAutomatic(ctx, conditions)
				return err
			})
		}
	}
	// A call is its bot's act, so a person's own acts hold none.
	if ask.asks(accesslog.KindConnectors) && ask.WhoKind != "person" {
		asking("read the calls", func() (err error) {
			read.calls, err = s.accessLog.Store.Calls(ctx, conditions, after(accesslog.Calls), ask.size+1)
			return err
		})
	}
	// What garam's staff read is nobody's act of the organization, so no
	// name or kind of who acted finds it.
	if ask.asks(accesslog.KindStaff) && !denied && len(ask.Who) == 0 && ask.WhoKind == "" {
		asking("read what garam's staff read", func() (err error) {
			read.staff, err = s.accessLog.Store.StaffReads(ctx, conditions, after(accesslog.Staff), ask.size+1)
			return err
		})
	}
	if openings {
		asking("read the openings", func() (err error) {
			read.openings, err = s.accessLog.Store.Openings(ctx, conditions, after(accesslog.Openings), ask.size+1)
			return err
		})
		asking("read the access records", func() (err error) {
			read.full, err = s.accessLog.Store.OpeningsFull(ctx, conditions)
			return err
		})
	}
	if query.Writes || query.Denials {
		asking("read the rules' records", func() (err error) {
			read.policy, err = s.accessLog.Records.ListAccess(ctx, query)
			return err
		})
	}
	reads.Wait()
	if len(failed) > 0 {
		return read, failed[0]
	}
	return read, nil
}

// accessQuery is the page's question of the policy service.
func (s *Server) accessQuery(r *http.Request, c *caller, ask accessAsk, token accesslog.Token, found []grn.GRN) (policyrelay.AccessQuery, error) {
	parties := partiesOf(c.user)
	query := policyrelay.AccessQuery{
		Reader: parties.Subject, Actor: parties.Actor, Org: c.org, Who: ask.Who, WhoKind: ask.WhoKind,
		From: token.From, To: token.To, Automatic: ask.Automatic, Limit: ask.size + 1,
		Writes: ask.asks(accesslog.KindRules) && ask.Result != string(apigen.AccessLogResultDenied),
	}
	if ask.Result != string(apigen.AccessLogResultAllowed) {
		if len(ask.Kinds) == 0 {
			query.Denials = true
		} else {
			for _, a := range grn.Actions() {
				if ask.asks(accesslog.KindOfAction(a.Name)) {
					query.Actions = append(query.Actions, a.Name)
				}
			}
			query.Denials = len(query.Actions) > 0
		}
	}
	if ask.Q != "" {
		search := &policyrelay.AccessSearch{}
		for _, g := range found {
			search.GRNs = append(search.GRNs, g.String())
		}
		may, err := s.allows(r, c, c.org, org.ActionPolicyRead)
		if err != nil {
			return query, err
		}
		if may {
			search.Name = ask.Q
		}
		query.Search = search
	}
	switch {
	case token.After.Source == 0:
	case token.After.Source == accesslog.Records:
		id, err := strconv.ParseInt(token.After.ID, 10, 64)
		if err != nil {
			return query, listfilter.ErrToken
		}
		query.Before = &policyrelay.AccessPosition{At: token.After.At, ID: id}
	default:
		query.Before = &policyrelay.AccessPosition{At: token.After.At, ID: math.MaxInt64}
	}
	return query, nil
}

// accessMerge answers the first max lines of what the sources answered,
// in the log's order.
func accessMerge(max int, read accessRead) []accessLine {
	changes := make([]accessLine, len(read.changes))
	for i := range read.changes {
		ch := &read.changes[i]
		changes[i] = accessLine{change: ch, position: accesslog.Position{At: ch.At, Source: accesslog.Changes, ID: strconv.FormatInt(ch.ID, 10)}}
	}
	openings := make([]accessLine, len(read.openings))
	for i := range read.openings {
		o := &read.openings[i]
		openings[i] = accessLine{opening: o, position: accesslog.Position{At: o.RecordedAt, Source: accesslog.Openings, ID: o.ID}}
	}
	records := make([]accessLine, len(read.policy.Records))
	for i := range read.policy.Records {
		rec := &read.policy.Records[i]
		records[i] = accessLine{record: rec, position: accesslog.Position{At: rec.FirstAt, Source: accesslog.Records, ID: strconv.FormatInt(rec.ID, 10)}}
	}
	calls := make([]accessLine, len(read.calls))
	for i := range read.calls {
		call := &read.calls[i]
		calls[i] = accessLine{call: call, position: accesslog.Position{At: call.At, Source: accesslog.Calls, ID: call.ID}}
	}
	staff := make([]accessLine, len(read.staff))
	for i := range read.staff {
		one := &read.staff[i]
		staff[i] = accessLine{staff: one, position: accesslog.Position{At: one.At, Source: accesslog.Staff, ID: strconv.FormatInt(one.ID, 10)}}
	}
	return accesslog.Merge(max, func(l accessLine) accesslog.Position { return l.position }, changes, openings, records, calls, staff)
}

// accessRefs are the things a line mentions.
type accessRefs struct {
	who, owner, item, member  grn.GRN
	allowedBy                 grn.GRN
	askedBy, places, inValues []grn.GRN
}

func (a accessRefs) all() []grn.GRN {
	out := []grn.GRN{a.who, a.owner, a.item, a.member, a.allowedBy}
	return append(append(append(out, a.askedBy...), a.places...), a.inValues...)
}

// parsed is s as a GRN, zero where it is none.
func parsed(s string) grn.GRN {
	g, err := grn.Parse(s)
	if err != nil {
		return grn.GRN{}
	}
	return g
}

func parsedAll(all []string) []grn.GRN {
	var out []grn.GRN
	for _, s := range all {
		if g := parsed(s); !g.IsZero() {
			out = append(out, g)
		}
	}
	return out
}

func refsOf(orgGRN grn.GRN, l accessLine, owners map[grn.GRN]grn.GRN) accessRefs {
	var a accessRefs
	switch {
	case l.change != nil:
		ch := l.change
		a.who, a.owner, a.askedBy = parsed(ch.Actor), parsed(ch.Owner), parsedAll(ch.AskedBy)
		if ch.Item != "" {
			a.item = accessItem(orgGRN, ch.Kind, ch.Item)
			if ch.Operation == "setOrgService" {
				a.item = grn.New(orgGRN.Identifier, accessService, ch.Item)
			}
		}
		if ch.Kind == accesslog.KindTeams || ch.Kind == accesslog.KindProjects {
			a.member = parsed(ch.Member)
		}
		for _, v := range []*accesslog.Values{ch.Before, ch.After} {
			if v != nil {
				if place := parsed(v.Place); !place.IsZero() {
					a.inValues = append(a.inValues, place)
				}
				if person := parsed(v.Responsible); !person.IsZero() {
					a.inValues = append(a.inValues, person)
				}
				a.inValues = append(a.inValues, parsedAll(v.Readers)...)
			}
		}
	case l.call != nil:
		call := l.call
		a.who, a.askedBy, a.allowedBy = parsed(call.Bot), parsedAll(call.Askers), parsed(call.AllowedBy)
		a.owner = owners[a.who]
		a.item = grn.New(orgGRN.Identifier, accessConnection, call.Connection)
	case l.staff != nil:
		a.item = parsed(l.staff.Item)
	case l.opening != nil:
		o := l.opening
		a.owner, a.item = parsed(o.Owner), parsed(o.Bot)
		if !o.ByBot {
			a.who, a.owner = a.owner, grn.GRN{}
		}
	default:
		rec := l.record
		a.askedBy = parsedAll(rec.Askers)
		subject := parsed(rec.Subject)
		a.who = subject
		if actor := parsed(rec.Actor); !actor.IsZero() {
			a.who, a.owner = actor, subject
		} else if subject.ServiceType == bot.ServiceType {
			a.owner = owners[subject]
		}
		for _, t := range []*policyrelay.AuditTied{rec.Undoes, rec.UndoneBy} {
			if t != nil {
				a.inValues = append(a.inValues, parsed(t.Subject), parsed(t.Actor))
			}
		}
		a.item = parsed(rec.Resource)
		if rec.Kind == policyrelay.AuditWrite && len(rec.PolicyIDs) > 0 {
			if a.item = parsed(rec.PolicyIDs[0]); a.item.IsZero() {
				a.item = grn.New(orgGRN.Identifier, serviceTypePolicy, rec.PolicyIDs[0])
			}
		}
	}
	return a
}

// accessLines names the lines of a page.
func (s *Server) accessLines(r *http.Request, c *caller, names *accessNames, lines []accessLine) ([]apigen.AccessLogLine, error) {
	ctx := r.Context()
	owners := map[grn.GRN]grn.GRN{}
	signIns := map[string]*apigen.AccessLogSignIn{}
	devices := map[string]string{}
	if len(lines) > 0 && s.registrations != nil {
		registered, err := s.registrations.ListAll(ctx, c.org)
		if err != nil {
			return nil, err
		}
		for _, b := range registered {
			owners[b.GRN] = b.Owner
		}
	}
	// The sign-in and the device are the reader's own to see, so only a
	// person reading has any (ADR-0473 decision 12).
	person := c.user.OnBehalfOf.IsZero() && c.user.GRN.ServiceType == user.ServiceType
	if person && slices.ContainsFunc(lines, func(l accessLine) bool {
		return l.change != nil && l.change.Session != "" && l.change.Actor == c.user.GRN.String()
	}) {
		sessions, err := s.sessions.List(ctx, c.user.GRN)
		if err != nil {
			return nil, err
		}
		for _, sess := range sessions {
			kind := apigen.AccessLogSignInKind(sess.Kind)
			if sess.Key != "" {
				kind = apigen.AccessLogSignInApp
			}
			in := &apigen.AccessLogSignIn{Kind: kind, At: sess.CreatedAt.UTC()}
			if sess.SignedInBy != "" {
				method := apigen.SignInKind(sess.SignedInBy)
				in.Method = &method
			}
			signIns[sess.ID] = in
			devices[sess.ID] = sess.DeviceName
			if sess.DeviceName == "" {
				devices[sess.ID] = sess.Name
			}
		}
	}

	// A line is offered to be undone only to who could press it.
	_, notByHand := s.byHand(r, errUndoByPerson)

	ties, err := s.changeTies(ctx, c.org, lines)
	if err != nil {
		return nil, err
	}
	var changed []accesslog.Change
	for _, l := range lines {
		if l.change != nil {
			changed = append(changed, *l.change)
		}
	}
	offers, err := s.offers(r, c, changed)
	if err != nil {
		return nil, err
	}

	refs := make([]accessRefs, len(lines))
	var all []grn.GRN
	for i, l := range lines {
		refs[i] = refsOf(c.org, l, owners)
		all = append(all, refs[i].all()...)
		if l.change != nil {
			for _, t := range ties.of(l.change) {
				all = append(all, parsed(t.Actor))
			}
		}
	}
	if err := names.read(all); err != nil {
		return nil, err
	}

	out := make([]apigen.AccessLogLine, len(lines))
	for i, l := range lines {
		a := refs[i]
		line := apigen.AccessLogLine{At: l.position.At.UTC(), Result: apigen.AccessLogResultAllowed, Who: actorOf(names, a.who)}
		if !a.owner.IsZero() {
			owner := nameOf(names, a.owner, "")
			line.Owner = &owner
		}
		var asked []apigen.AccessLogName
		for _, g := range a.askedBy {
			if names.of(g).readable {
				asked = append(asked, nameOf(names, g, ""))
			}
		}
		if len(asked) > 0 {
			line.AskedBy = &asked
		}
		if !a.member.IsZero() && names.of(a.member).readable {
			member := nameOf(names, a.member, "")
			line.Member = &member
		}
		switch {
		case l.change != nil:
			changeLine(&line, names, a, l.change)
			undone, undid := ties.sides(l.change)
			if undone != nil {
				line.UndoneBy = &apigen.AccessLogUndo{Id: idOfChange(undone.ID), At: undone.At.UTC(), Who: changeActor(names, undone)}
			}
			if undid != nil {
				readable := line.Item != nil
				line.Undoes = &apigen.AccessLogUndone{
					Id: idOfChange(undid.ID), At: undid.At.UTC(), Event: eventOf(undid),
					Before: valuesToAPI(names, undid.Before, readable),
					After:  valuesToAPI(names, undid.After, readable),
				}
			}
			if notByHand == nil && undid == nil {
				if line.Undoable, err = offers.offer(*l.change); err != nil {
					return nil, err
				}
			}
			if l.change.Actor == c.user.GRN.String() {
				if in := signIns[l.change.Session]; in != nil {
					line.SignIn = in
					if device := devices[l.change.Session]; device != "" {
						line.Device = &device
					}
				}
			}
		case l.call != nil:
			callLine(&line, names, a, l.call)
		case l.staff != nil:
			staffLine(&line, names, a, l.staff)
		case l.opening != nil:
			openingLine(&line, names, a, l.opening)
		default:
			recordLine(&line, names, a, l.record)
			line.Undoable = notByHand == nil && l.record.Undoable
		}
		out[i] = line
	}
	return out, nil
}

// actorOf is who a line is by. garam, a bot it does not tell apart and
// an unknown actor have no GRN.
func actorOf(names *accessNames, g grn.GRN) apigen.AccessLogActor {
	if g.IsZero() {
		return apigen.AccessLogActor{Kind: apigen.AccessLogActorUnknown}
	}
	kind := apigen.AccessLogActorMachine
	switch g.ServiceType {
	case user.ServiceType:
		kind = apigen.AccessLogActorPerson
	case bot.ServiceType:
		kind = apigen.AccessLogActorBot
	case operator.ServiceType, app.InstanceType, app.AppType:
	}
	named := nameOf(names, g, "")
	return apigen.AccessLogActor{Kind: kind, Grn: &named.Grn, Name: named.Name}
}

// nameOf is g with its name where the reader may be told it, held
// standing for one that is gone.
func nameOf(names *accessNames, g grn.GRN, held string) apigen.AccessLogName {
	out := apigen.AccessLogName{Grn: g.String()}
	thing := names.of(g)
	name := thing.name
	if thing.gone {
		name = held
	}
	if thing.readable && name != "" {
		out.Name = &name
	}
	return out
}

func changeLine(line *apigen.AccessLogLine, names *accessNames, a accessRefs, ch *accesslog.Change) {
	line.Id = idOfChange(ch.ID)
	line.Kind = apigen.AccessLogKind(ch.Kind)
	line.Event = eventOf(ch)
	switch ch.ActorKind {
	case string(apigen.AccessLogActorGaram):
		line.Who = apigen.AccessLogActor{Kind: apigen.AccessLogActorGaram}
	case string(apigen.AccessLogActorUnknown):
		line.Who = apigen.AccessLogActor{Kind: apigen.AccessLogActorUnknown}
	default:
		line.Who.Kind = apigen.AccessLogActorKind(ch.ActorKind)
	}
	readable := !a.item.IsZero() && names.of(a.item).readable
	if readable {
		held := ch.ItemName
		for _, v := range []*accesslog.Values{ch.After, ch.Before} {
			if held == "" && v != nil {
				held = v.Name
			}
		}
		item := nameOf(names, a.item, held)
		line.Item = &item
	}
	if len(ch.Changed) > 0 {
		line.Changed = &ch.Changed
	}
	line.Before = valuesToAPI(names, ch.Before, readable)
	line.After = valuesToAPI(names, ch.After, readable)
	if ch.TurnStart != "" {
		line.Turn = &apigen.AccessLogTurn{Start: apigen.AccessLogTurnStart(ch.TurnStart), OutsideContent: ch.TurnOutside}
	}
}

func idOfChange(id int64) string { return string(lineOfChange) + strconv.FormatInt(id, 10) }

func eventOf(ch *accesslog.Change) string {
	if ch.Operation != "" {
		return ch.Operation
	}
	return ch.Event
}

// changeActor is who made a change, as its own line says.
func changeActor(names *accessNames, ch *accesslog.Change) apigen.AccessLogActor {
	switch kind := apigen.AccessLogActorKind(ch.ActorKind); kind {
	case apigen.AccessLogActorGaram, apigen.AccessLogActorUnknown:
		return apigen.AccessLogActor{Kind: kind}
	default:
		out := actorOf(names, parsed(ch.Actor))
		out.Kind = kind
		return out
	}
}

// changeTies are the other lines of the undoings a page's changes are
// of.
type changeTies []accesslog.Change

// sides are the line that undid ch and the one ch undid.
func (t changeTies) sides(ch *accesslog.Change) (undone, undid *accesslog.Change) {
	for i := range t {
		if t[i].ID == ch.UndoneBy {
			undone = &t[i]
		}
		if t[i].UndoneBy == ch.ID {
			undid = &t[i]
		}
	}
	return undone, undid
}

func (t changeTies) of(ch *accesslog.Change) []accesslog.Change {
	var out []accesslog.Change
	undone, undid := t.sides(ch)
	for _, other := range []*accesslog.Change{undone, undid} {
		if other != nil {
			out = append(out, *other)
		}
	}
	return out
}

func (s *Server) changeTies(ctx context.Context, organization grn.GRN, lines []accessLine) (changeTies, error) {
	var ids, undoneBy []int64
	for _, l := range lines {
		if l.change == nil {
			continue
		}
		ids = append(ids, l.change.ID)
		if l.change.UndoneBy != 0 {
			undoneBy = append(undoneBy, l.change.UndoneBy)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	return s.accessLog.Store.Tied(ctx, organization.String(), ids, undoneBy)
}

// valuesToAPI is what a thing was or is. Its name goes with the
// thing's: a reader who may not read the thing is not told it.
func valuesToAPI(names *accessNames, v *accesslog.Values, readable bool) *apigen.AccessLogValues {
	if v == nil {
		return nil
	}
	out := apigen.AccessLogValues{On: v.On, Version: v.Version}
	if v.Role != "" {
		out.Role = &v.Role
	}
	if len(v.Roles) > 0 {
		out.Roles = &v.Roles
	}
	if v.State != "" {
		out.State = &v.State
	}
	if v.Value != "" {
		out.Value = &v.Value
	}
	if v.Name != "" && readable {
		out.Name = &v.Name
	}
	if place := parsed(v.Place); !place.IsZero() && names.of(place).readable {
		named := nameOf(names, place, "")
		out.Place = &named
	}
	if person := parsed(v.Responsible); !person.IsZero() {
		named := nameOf(names, person, "")
		out.Responsible = &named
	}
	if people := parsedAll(v.Readers); len(people) > 0 {
		readers := make([]apigen.AccessLogName, len(people))
		for i, person := range people {
			readers[i] = nameOf(names, person, "")
		}
		out.Readers = &readers
	}
	if out == (apigen.AccessLogValues{}) {
		return nil
	}
	return &out
}

func callLine(line *apigen.AccessLogLine, names *accessNames, a accessRefs, call *accesslog.Call) {
	line.Id = "k" + call.ID
	line.Kind = apigen.AccessLogKind(accesslog.KindConnectors)
	line.Event = "connection.call"
	if call.Denied {
		line.Result = apigen.AccessLogResultDenied
	}
	if names.of(a.item).readable {
		item := nameOf(names, a.item, call.Connection)
		line.Item = &item
	}
	line.Call = &struct {
		AllowedBy *apigen.AccessLogName `json:"allowedBy,omitempty"`

		// Reads Whether it only read; absent means it did not.
		Reads *bool `json:"reads,omitempty"`

		// State How it ended, as `ConnectionCall.state`.
		State *string `json:"state,omitempty"`

		// Tool The service's name of the tool.
		Tool string `json:"tool"`
	}{Tool: call.Tool, Reads: isTrue(call.Reads), State: &call.State}
	if !a.allowedBy.IsZero() {
		by := nameOf(names, a.allowedBy, "")
		line.Call.AllowedBy = &by
	}
}

// identifiersOf are the identifiers of those of grns of serviceType.
func identifiersOf(grns []grn.GRN, serviceType string) []string {
	var out []string
	for _, g := range grns {
		if g.ServiceType == serviceType {
			out = append(out, g.Identifier)
		}
	}
	return out
}

func openingLine(line *apigen.AccessLogLine, names *accessNames, a accessRefs, o *accesslog.Opening) {
	line.Id = "o" + o.ID
	line.Kind = apigen.AccessLogKind(accesslog.KindOpened)
	line.Event = "bot.chat-opened"
	if o.Mailbox {
		line.Event = "bot.mailbox-opened"
	}
	if o.ByBot {
		line.Who = apigen.AccessLogActor{Kind: apigen.AccessLogActorBot}
	}
	if names.of(a.item).readable {
		item := nameOf(names, a.item, o.BotName)
		line.Item = &item
	}
	opened := o.OpenedAt.UTC()
	line.OpenedAt = &opened
}

// staffLine is what garam's staff were answered. What it was is always
// said, its name to who may read it alone.
func staffLine(line *apigen.AccessLogLine, names *accessNames, a accessRefs, read *accesslog.StaffRead) {
	line.Id = "s" + strconv.FormatInt(read.ID, 10)
	line.Kind = apigen.AccessLogKindStaff
	line.Event = "staff.read"
	if read.Listed != nil {
		line.Event, line.Count = "staff.listed", read.Listed
	}
	line.Who = apigen.AccessLogActor{Kind: apigen.AccessLogActorStaff, Name: &read.Name}
	item := apigen.AccessLogName{Grn: read.Item}
	if !a.item.IsZero() {
		item = nameOf(names, a.item, "")
	}
	line.Item = &item
}

func recordLine(line *apigen.AccessLogLine, names *accessNames, a accessRefs, rec *policyrelay.AuditRecord) {
	line.Id = idOfRecord(rec.ID)
	// A write with no writer is one the service made itself.
	if rec.Subject == "" && rec.Actor == "" {
		line.Who = apigen.AccessLogActor{Kind: apigen.AccessLogActorGaram}
	}
	if !a.item.IsZero() && names.of(a.item).readable {
		item := nameOf(names, a.item, rec.NameTo)
		line.Item = &item
	}
	if rec.Kind == policyrelay.AuditDenial {
		line.Kind = apigen.AccessLogKind(accesslog.KindOfAction(rec.Action))
		line.Event, line.Result = rec.Action, apigen.AccessLogResultDenied
		count, last := rec.Count, rec.LastAt.UTC()
		line.Count, line.LastAt = &count, &last
		return
	}
	line.Kind = apigen.AccessLogKind(accesslog.KindRules)
	line.Event = ruleEvent(rec.Outcome)
	line.Before = ruleValues(line.Item != nil, rec.VersionFrom, rec.NameFrom)
	line.After = ruleValues(line.Item != nil, rec.VersionTo, rec.NameTo)
	ruleTies(line, names, rec)
}

// ruleTies is the other line of an undoing: the one that undid this
// rule's line, and the one this line undid.
func ruleTies(line *apigen.AccessLogLine, names *accessNames, rec *policyrelay.AuditRecord) {
	if by := rec.UndoneBy; by != nil {
		who := parsed(by.Actor)
		if who.IsZero() {
			who = parsed(by.Subject)
		}
		line.UndoneBy = &apigen.AccessLogUndo{Id: idOfRecord(by.ID), At: by.At.UTC(), Who: actorOf(names, who)}
	}
	if of := rec.Undoes; of != nil {
		line.Undoes = &apigen.AccessLogUndone{
			Id: idOfRecord(of.ID), At: of.At.UTC(), Event: ruleEvent(of.Outcome),
			Before: ruleValues(false, of.VersionFrom, ""),
			After:  ruleValues(false, of.VersionTo, ""),
		}
	}
}

func idOfRecord(id int64) string { return string(lineOfRecord) + strconv.FormatInt(id, 10) }

func ruleEvent(outcome string) string { return "rule." + strings.TrimPrefix(outcome, "rule.") }

// ruleValues is a rule's version and name before or after a write.
func ruleValues(readable bool, version int32, name string) *apigen.AccessLogValues {
	var out apigen.AccessLogValues
	if version != 0 {
		out.Version = &version
	}
	if name != "" && readable {
		out.Name = &name
	}
	if out == (apigen.AccessLogValues{}) {
		return nil
	}
	return &out
}
