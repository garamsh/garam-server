package api

import (
	"context"
	"net/http"
	"net/url"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	"github.com/garamsh/garam-server/platform/internal/slackapp"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// slackLinkPage is the console's page of linking an account, which the
// result of a try is told on.
const slackLinkPage = "/console/slack-link"

var errLinkByBrowser = errorx.New(errorx.KindPermissionDenied,
	"a Slack account is linked from a browser signed in to garam")

// WithSlackLinks links members to their own accounts in Slack by l. Without
// it no organization has a workspace.
func (s *Server) WithSlackLinks(l *slackapp.Links) *Server {
	s.slackLinks = l
	return s
}

// slackMember is who asks of their own link in the organization, who is a
// person and a member of it.
func (s *Server) slackMember(r *http.Request, orgSlug apigen.Org) (signedIn, error) {
	current, err := s.currentSession(r)
	if err != nil {
		return signedIn{}, err
	}
	if !current.user.InPerson() {
		return signedIn{}, errNotAPerson
	}
	return current, s.authorize(r, orgGRN(orgSlug), current.user, org.ActionOrgRead)
}

// GetMySlackLink answers the caller's own account in the workspace.
func (s *Server) GetMySlackLink(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	current, err := s.slackMember(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.slackLinks == nil {
		writeJSON(w, http.StatusOK, apigen.SlackLink{})
		return
	}
	mine, err := s.slackLinks.Mine(r.Context(), orgGRN(orgSlug), current.user.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.SlackLink{Connected: mine.Connected}
	if l := mine.Linked; l != nil {
		out.Linked = &apigen.SlackLinked{Name: l.Name, At: l.At.UTC().Truncate(time.Microsecond)}
	}
	if t := mine.LastTry; t != nil {
		try := apigen.SlackLinkTry{Id: t.ID, StartedAt: t.StartedAt.UTC().Truncate(time.Microsecond), State: apigen.SlackLinkWaiting}
		switch t.Ended {
		case "":
		case slackapp.ReasonLinked:
			try.State = apigen.SlackLinkLinked
		default:
			try.State, try.Reason = apigen.SlackLinkFailed, &t.Ended
		}
		out.LastTry = &try
	}
	writeJSON(w, http.StatusOK, out)
}

// StartSlackLink answers where the member signs in to Slack. It takes a
// browser's own session alone: an address it gave any other client could be
// handed to somebody else, whose account would then be the member's.
func (s *Server) StartSlackLink(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	if _, bearer, _ := presentedSession(r); bearer {
		writeError(w, errLinkByBrowser)
		return
	}
	current, err := s.slackMember(r, orgSlug)
	if err == nil && current.session.Kind != authn.SessionBrowser {
		err = errLinkByBrowser
	}
	if err == nil && s.slackLinks == nil {
		err = slackapp.ErrNotConnected
	}
	if err != nil {
		writeError(w, err)
		return
	}
	address, err := s.slackLinks.Start(r.Context(), orgGRN(orgSlug), current.user.GRN, current.session.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.SlackLinkStart{AuthorizationUrl: address})
}

// EndSlackLink ends the caller's own link.
func (s *Server) EndSlackLink(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	current, err := s.slackMember(r, orgSlug)
	if err == nil && s.slackLinks != nil {
		err = s.slackLinks.Unlink(r.Context(), orgGRN(orgSlug), current.user.GRN)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// CompleteSlackLink takes Slack's redirect back: it spends the try the state
// names in this browser's session, and sends the browser to the console's
// page with how it ended. The page is named by garam alone, and so is the
// organization, which is the try's.
func (s *Server) CompleteSlackLink(w http.ResponseWriter, r *http.Request, params apigen.CompleteSlackLinkParams) {
	// RecordChanges passes a GET by, and this one links.
	r = r.WithContext(orgchange.With(r.Context(), orgchange.Act{}))
	current, err := s.currentSession(r)
	if err != nil {
		writeError(w, err)
		return
	}
	back := slackapp.Return{State: params.State, Refused: params.Error != nil}
	if params.Code != nil {
		back.Code = *params.Code
	}
	var of grn.GRN
	err = slackapp.ErrLinkExpired
	if s.slackLinks != nil {
		of, err = s.slackLinks.Finish(r.Context(), current.session.ID, back, func(ctx context.Context, t slackapp.Try) error {
			return s.mayLink(r.WithContext(ctx), t, current.user)
		})
	}
	result := "linked"
	if err != nil {
		reason, told := slackapp.WhyNot(err)
		if !told {
			writeError(w, err)
			return
		}
		result = reason
	}
	q := url.Values{"result": {result}}
	if !of.IsZero() {
		q.Set("org", of.Identifier)
	}
	http.Redirect(w, r, slackLinkPage+"?"+q.Encode(), http.StatusFound)
}

// mayLink holds who came back to who began t, and to the organization.
func (s *Server) mayLink(r *http.Request, t slackapp.Try, u *user.User) error {
	if !u.InPerson() || u.GRN != t.User {
		return slackapp.ErrLinkExpired
	}
	return s.authorizeOn(r, t.Org, t.Org, u, org.ActionOrgRead)
}
