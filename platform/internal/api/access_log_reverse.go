package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strconv"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/accesslog"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// reversal is the operation that does the reverse of a line of the
// platform's tables (ADR-0473 decision 10, garam ADR-0480 decision 16).
type reversal struct {
	method string
	// path is below the organization's, each part of it unescaped.
	path []string
	body map[string]any
	// action and on are what a line asks of its reader to be offered.
	// The operation asks all it asks when it is pressed.
	action string
	on     grn.GRN
	// overMember and ofOwner are what a line of a member above the
	// member role takes besides: an administrator's evidence, and the
	// action over owners.
	overMember, ofOwner bool
	// turnsOn is the bot the reverse would have start given work again.
	turnsOn grn.GRN
}

// reversalOf is the reverse of ch, false where garam has none: where the
// operation has no reverse, or the line does not hold all it would need.
func reversalOf(organization grn.GRN, ch accesslog.Change) (reversal, bool) {
	item, member := parsed(ch.Item), parsed(ch.Member)
	before, after := ch.Before, ch.After
	of := func(method, action string, on grn.GRN, body map[string]any, path ...string) (reversal, bool) {
		for _, part := range path {
			if part == "" {
				return reversal{}, false
			}
		}
		return reversal{method: method, path: path, body: body, action: action, on: on}, true
	}
	none := func() (reversal, bool) { return reversal{}, false }
	switch ch.Operation {
	case "updateOrg":
		body, ok := settingsBefore(ch, map[string]string{
			"name": "name", "coworkDefaultRole": "documentsDefaultRole", "errands": "errands",
		})
		if !ok {
			return none()
		}
		return of(http.MethodPatch, org.ActionOrgEdit, organization, body)
	case "updateGroup":
		body, ok := settingsBefore(ch, map[string]string{"name": "name", "contact": "contact"})
		if !ok {
			return none()
		}
		return of(http.MethodPatch, org.ActionGroupUpdate, item, body, "groups", item.Identifier)
	case "updateProject":
		body, ok := settingsBefore(ch, map[string]string{"name": "name"})
		if !ok {
			return none()
		}
		return of(http.MethodPatch, org.ActionProjectUpdate, item, body, "projects", item.Identifier)
	case "renameBot":
		body, ok := settingsBefore(ch, map[string]string{"name": "name"})
		if !ok {
			return none()
		}
		return of(http.MethodPatch, org.ActionBotRename, item, body, "bots", item.Identifier)
	case "updateOrgBotWork":
		if before == nil || before.BotWorkStopped == nil {
			return none()
		}
		return of(http.MethodPut, org.ActionOrgEdit, organization,
			map[string]any{"stopped": *before.BotWorkStopped}, "bot-work")
	case "updateBotWork":
		// A bot nobody switched starts given work.
		var on bool
		switch {
		case before != nil && before.On != nil:
			on = *before.On
		case before == nil && after != nil && after.On != nil && !*after.On:
			on = true
		default:
			return none()
		}
		out, ok := of(http.MethodPatch, org.ActionBotConfigure, item,
			map[string]any{"startsItself": on}, "bots", item.Identifier, "work")
		if on {
			out.turnsOn = item
		}
		return out, ok
	case "updateOrgMember":
		if ch.Event != "member_role_changed" || before == nil || before.Role == "" {
			return none()
		}
		out, ok := of(http.MethodPatch, org.ActionOrgMemberRole, organization,
			map[string]any{"role": before.Role}, "members", ch.Item)
		return out.above(before, after), ok
	case "suspendOrgMember":
		if ch.Event != "member_suspended" {
			return none()
		}
		out, ok := of(http.MethodDelete, org.ActionOrgMemberSuspend, organization, nil, "members", ch.Item, "suspension")
		return out.above(before, after), ok
	case "resumeOrgMember":
		if ch.Event != "member_resumed" {
			return none()
		}
		out, ok := of(http.MethodPut, org.ActionOrgMemberSuspend, organization, nil, "members", ch.Item, "suspension")
		return out.above(before, after), ok
	case "addGroupMember":
		return of(http.MethodDelete, org.ActionGroupMemberRemove, item, nil,
			"groups", item.Identifier, "members", ch.Member)
	case "removeGroupMember":
		if member.IsZero() {
			return none()
		}
		return of(http.MethodPost, org.ActionGroupMemberAdd, item,
			map[string]any{"memberGrn": ch.Member}, "groups", item.Identifier, "members")
	case "addProjectMember":
		return of(http.MethodDelete, org.ActionProjectMemberRemove, item, nil,
			"projects", item.Identifier, "members", ch.Member)
	case "removeProjectMember":
		if member.IsZero() {
			return none()
		}
		return of(http.MethodPost, org.ActionProjectMemberAdd, item,
			map[string]any{"memberGrn": ch.Member}, "projects", item.Identifier, "members")
	case "putGroupGrant", "deleteGroupGrant":
		switch {
		case before != nil && before.Role != "" && before.Place != "":
			return of(http.MethodPut, org.ActionGroupGrant, organization,
				map[string]any{"resourceGrn": before.Place, "role": before.Role}, "groups", item.Identifier, "grants")
		case ch.Operation == "putGroupGrant" && before == nil && after != nil && after.Place != "":
			return of(http.MethodDelete, org.ActionGroupGrant, organization, nil,
				"groups", item.Identifier, "grants", after.Place)
		}
		return none()
	case "switchOffBot":
		return of(http.MethodDelete, org.ActionBotRegister, item, nil, "bots", item.Identifier, "switch-off")
	case "switchOnBot":
		return of(http.MethodPut, org.ActionBotRegister, item, nil, "bots", item.Identifier, "switch-off")
	case "createInvitation":
		if before != nil || after == nil {
			return none()
		}
		return of(http.MethodDelete, org.ActionOrgInvitationManage, organization, nil, "invitations", ch.Item)
	case "publishProduct":
		if before == nil || before.Published == nil {
			return none()
		}
		return of(http.MethodPut, org.ActionProductManage, organization,
			map[string]any{"published": *before.Published}, "products", ch.Item, "publication")
	}
	return none()
}

// above is rev with what the roles a line holds of its member take.
func (rev reversal) above(held ...*accesslog.Values) reversal {
	for _, v := range held {
		if v != nil && v.Role != "" {
			rev.overMember = rev.overMember || v.Role != string(org.RoleMember)
			rev.ofOwner = rev.ofOwner || v.Role == string(org.RoleOwner)
		}
	}
	return rev
}

// settingsBefore is the body that puts back what an update changed,
// where the line holds every field it may have changed. fields names,
// for each field of the request that is kept, what a line calls it.
func settingsBefore(ch accesslog.Change, fields map[string]string) (map[string]any, bool) {
	before, after := valuesByName(ch.Before), valuesByName(ch.After)
	out := map[string]any{}
	for _, field := range ch.Changed {
		kept, ok := fields[field]
		if !ok {
			// A field no line keeps may have changed with the rest.
			return nil, false
		}
		was, had := before[kept]
		_, has := after[kept]
		if had != has {
			return nil, false
		}
		if had {
			out[field] = was
		}
	}
	return out, len(out) > 0 && len(out) == len(before) && len(out) == len(after)
}

func valuesByName(v *accesslog.Values) map[string]any {
	out := map[string]any{}
	if v == nil {
		return out
	}
	// Values is strings, numbers and switches, which encode.
	encoded, err := json.Marshal(v)
	if err != nil {
		return out
	}
	_ = json.Unmarshal(encoded, &out)
	return out
}

// undoingKey is the key of the undoing a request's writes are of.
type undoingKey struct{}

type undoing struct {
	line    int64
	request string
}

// UndoThrough gives the server its own routes, which an undoing asks
// for the reverse as a person's client would: with all that the
// operation asks and refuses.
func (s *Server) UndoThrough(routes http.Handler) { s.routes = routes }

// answer keeps what an operation answered.
type answer struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (a *answer) Header() http.Header { return a.header }

func (a *answer) WriteHeader(status int) {
	if a.status == 0 {
		a.status = status
	}
}

func (a *answer) Write(p []byte) (int, error) {
	a.WriteHeader(http.StatusOK)
	return a.body.Write(p)
}

// ask runs the reverse as r's sender.
func (s *Server) ask(r *http.Request, orgSlug apigen.Org, rev reversal, u undoing) (*answer, error) {
	path := "/v1/orgs/" + url.PathEscape(string(orgSlug))
	for _, part := range rev.path {
		path += "/" + url.PathEscape(part)
	}
	to, err := url.Parse(path)
	if err != nil {
		return nil, errorx.Wrap(err, "address the reverse", errorx.KindInternal)
	}
	again := r.Clone(context.WithValue(r.Context(), undoingKey{}, u))
	again.Method, again.URL, again.RequestURI, again.Pattern = rev.method, to, "", ""
	again.Header.Del("Content-Type")
	again.Body, again.ContentLength = http.NoBody, 0
	if rev.body != nil {
		body, err := json.Marshal(rev.body)
		if err != nil {
			return nil, errorx.Wrap(err, "encode the reverse", errorx.KindInternal)
		}
		again.Header.Set("Content-Type", "application/json")
		again.Body, again.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
	}
	out := &answer{header: http.Header{}}
	s.routes.ServeHTTP(out, again)
	return out, nil
}

// undoChange does the reverse of a line of the platform's tables.
func (s *Server) undoChange(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, c *caller, id string) {
	line, err := strconv.ParseInt(id, 10, 64)
	if err != nil || line <= 0 {
		writeError(w, errNoSuchLine)
		return
	}
	if s.accessLog == nil || s.routes == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "the access log is not configured"))
		return
	}
	rows, err := s.accessLog.Store.Get(r.Context(), c.org.String(), []int64{line})
	if err == nil && len(rows) == 0 {
		err = errNoSuchLine
	}
	if err != nil {
		writeError(w, err)
		return
	}
	ch := rows[0]
	tied, err := s.accessLog.Store.Tied(r.Context(), c.org.String(), []int64{line}, []int64{ch.UndoneBy})
	if err != nil {
		writeError(w, err)
		return
	}
	rev, reversible := reversalOf(c.org, ch)
	for _, t := range tied {
		// A line an undoing made is not undone.
		reversible = reversible && t.UndoneBy != line
	}
	switch {
	case ch.UndoneBy != 0:
		s.refuseBy(w, r, c, errUndoNone, ch.UndoneBy)
		return
	case !reversible:
		writeError(w, errUndoNone)
		return
	case ch.ChangedBy != 0:
		s.refuseBy(w, r, c, errUndoChanged, ch.ChangedBy)
		return
	}
	request, err := randomHex(16)
	if err != nil {
		writeError(w, err)
		return
	}
	done, err := s.ask(r, orgSlug, rev, undoing{line: line, request: request})
	if err != nil {
		writeError(w, err)
		return
	}
	succeeded := done.status >= 200 && done.status < 300
	// A reverse may be stored and answered as a failure, as one the
	// policy service has not applied yet is.
	by, err := s.accessLog.Store.UndoneByRequest(r.Context(), c.org.String(), line)
	if err != nil {
		writeError(w, err)
		return
	}
	if by == request {
		if succeeded {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		done.relay(w)
		return
	}
	// Another may have come first while the reverse was asked.
	rows, err = s.accessLog.Store.Get(r.Context(), c.org.String(), []int64{line})
	switch {
	case err != nil:
		writeError(w, err)
	case len(rows) == 0:
		writeError(w, errNoSuchLine)
	case rows[0].UndoneBy != 0:
		s.refuseBy(w, r, c, errUndoNone, rows[0].UndoneBy)
	case rows[0].ChangedBy != 0:
		s.refuseBy(w, r, c, errUndoChanged, rows[0].ChangedBy)
	case succeeded:
		// The reverse found nothing to change.
		writeError(w, errUndoChanged)
	default:
		done.relay(w)
	}
}

// relay answers w what the operation answered.
func (a *answer) relay(w http.ResponseWriter) {
	maps.Copy(w.Header(), a.header)
	w.WriteHeader(a.status)
	_, _ = w.Write(a.body.Bytes())
}

// refuseBy refuses with who made the row by and when.
func (s *Server) refuseBy(w http.ResponseWriter, r *http.Request, c *caller, refusal error, by int64) {
	rows, err := s.accessLog.Store.Get(r.Context(), c.org.String(), []int64{by})
	if err != nil {
		writeError(w, err)
		return
	}
	var done policyrelay.Undone
	if len(rows) > 0 {
		done.Actor, done.At = rows[0].Actor, rows[0].At
	}
	s.writeUndoRefused(w, r, c, refusal, done)
}

// offered answers which of a page's changes their reader may be offered
// to undo, each question asked once.
type offered struct {
	s     *Server
	r     *http.Request
	c     *caller
	asked map[string]bool
	// pending are the invitations of the page nobody took yet.
	pending map[string]bool
}

func (s *Server) offers(r *http.Request, c *caller, page []accesslog.Change) (*offered, error) {
	var invited []string
	for _, ch := range page {
		if ch.Operation == "createInvitation" {
			invited = append(invited, ch.Item)
		}
	}
	pending := map[string]bool{}
	if len(invited) > 0 {
		ids, err := s.accessLog.Store.Pending(r.Context(), c.org.String(), invited)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			pending[id] = true
		}
	}
	// What the reader may do is no refusal of theirs to record.
	return &offered{s: s, r: r.WithContext(policydecision.AsProbe(r.Context())), c: c,
		asked: map[string]bool{}, pending: pending}, nil
}

func (o *offered) offer(ch accesslog.Change) (bool, error) {
	rev, ok := reversalOf(o.c.org, ch)
	if !ok || ch.UndoneBy != 0 || ch.ChangedBy != 0 || rev.on.IsZero() {
		return false, nil
	}
	if ch.Operation == "createInvitation" && !o.pending[ch.Item] {
		return false, nil
	}
	if !rev.turnsOn.IsZero() {
		// A bot's declaration is read once a page.
		subscribed, err := o.ask("subscription "+rev.turnsOn.String(), func() (bool, error) {
			return o.s.onSubscription(o.r, rev.turnsOn), nil
		})
		if err != nil || subscribed {
			return false, err
		}
	}
	may, err := o.ask(rev.action+" "+rev.on.String(), func() (bool, error) {
		return o.s.allows(o.r, o.c, rev.on, rev.action)
	})
	if err != nil || !may {
		return false, err
	}
	if rev.overMember {
		may, err = o.ask("over member", func() (bool, error) {
			err := o.s.authorizeOverMember(o.r, o.c.org, o.c.user)
			if errors.Is(err, errInsufficientRole) {
				return false, nil
			}
			return err == nil, err
		})
		if err != nil || !may {
			return false, err
		}
	}
	if rev.ofOwner {
		return o.ask("of owner", func() (bool, error) {
			return o.s.allows(o.r, o.c, o.c.org, org.ActionOwnerManage)
		})
	}
	return true, nil
}

// ask is the answer to one question of a page.
func (o *offered) ask(key string, question func() (bool, error)) (bool, error) {
	may, asked := o.asked[key]
	if asked {
		return may, nil
	}
	may, err := question()
	if err != nil {
		return false, err
	}
	o.asked[key] = may
	return may, nil
}

// onSubscription is whether the bot may not be turned on by its line:
// one on a subscription, and one that cannot be read.
func (s *Server) onSubscription(r *http.Request, g grn.GRN) bool {
	b, err := s.clusterBotOf(r, apigen.Org(g.Organization), apigen.BotSlug(g.Identifier))
	return err != nil || b.subscription
}
