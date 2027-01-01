package api

import (
	"cmp"
	"net/http"
	"strconv"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// teamsShown is how many of the other one's teams a conversation names.
const teamsShown = 3

type chatPart struct {
	chats  []listedChat
	unread int
}

type listedChat struct {
	at    listfilter.Cursor
	sent  time.Time
	entry apigen.MyChat
}

// ListMyChats lists the caller's conversations in every organization,
// the latest first. A conversation belongs to one organization, and
// nothing told of one says of another (ADR-0395 decision 8).
func (s *Server) ListMyChats(w http.ResponseWriter, r *http.Request, params apigen.ListMyChatsParams) {
	if s.chats == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "chat is not configured"))
		return
	}
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, nil, chat.PageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.myChats(r, u, params.OnlyOrg, p.Size, params.PageToken)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) myChats(r *http.Request, u *user.User, only *string, size int, token *string) (apigen.MyChatList, error) {
	var out apigen.MyChatList
	at, err := placesOf(token)
	if err != nil {
		return out, err
	}
	for _, c := range at.held {
		if _, err := strconv.ParseInt(c.Key, 10, 64); err != nil {
			return out, listfilter.ErrToken
		}
	}
	r, cancel, orgs, err := s.listOf(r, u.GRN, only, at)
	if err != nil {
		return out, err
	}
	defer cancel()
	read, err := eachOrg(s, r, orgs, only != nil, func(r *http.Request, o ownOrg) (chatPart, error) {
		return s.chatsAfter(r, u, o, at.after(o.grn.String()), size+1)
	}, nil)
	if err != nil {
		return out, err
	}
	out.Orgs = read.orgs
	parts := make(map[string][]listedChat, len(read.values))
	for of, v := range read.values {
		parts[of] = v.chats
		out.Unread += v.unread
	}
	listed, next := mergeParts(parts, size, at, func(a, b listedChat) int {
		// A group nobody has written in has no time and comes last.
		return cmp.Or(b.sent.Compare(a.sent), cmp.Compare(a.entry.Org, b.entry.Org), cmp.Compare(a.entry.With, b.entry.With))
	}, func(c listedChat) listfilter.Cursor {
		// A conversation's place is its last message's, which no other
		// has, so the token leaves out whom it is with: a GRN is most of
		// a place. Those nobody has written in share one.
		if c.at.Key != "0" {
			return listfilter.Cursor{Key: c.at.Key}
		}
		return c.at
	})
	out.NextPageToken = next
	out.Conversations = make([]apigen.MyChat, 0, len(listed))
	for _, c := range listed {
		out.Conversations = append(out.Conversations, c.entry)
	}
	return out, nil
}

// chatsAfter answers up to max of u's conversations in o after the
// cursor. Where u may not read chat there, there are none: a refusal is
// an answer, and nothing u asked of o to be recorded against them.
func (s *Server) chatsAfter(r *http.Request, u *user.User, o ownOrg, from listfilter.Cursor, max int) (chatPart, error) {
	var out chatPart
	probe := r.WithContext(policydecision.AsProbe(r.Context()))
	err := s.authorize(probe, o.grn, u, org.ActionChatRead)
	if errorx.IsKind(err, errorx.KindPermissionDenied) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	me := u.GRN.String()
	page, err := s.chats.Conversations(r.Context(), o.grn, me, listfilter.Page{Size: max, After: from})
	if err != nil {
		return out, err
	}
	out.unread = page.Unread
	if len(page.Conversations) == 0 {
		return out, nil
	}
	with := make([]string, len(page.Conversations))
	for i, v := range page.Conversations {
		with[i] = v.With
	}
	parties, err := s.chats.Parties(r.Context(), o.grn, with)
	if err != nil {
		return out, err
	}
	teams, err := s.teamsSeen(r, u, parties)
	if err != nil {
		return out, err
	}
	works, err := s.currentWorks(r.Context(), o.grn, u.GRN, with)
	if err != nil {
		return out, err
	}
	for _, v := range page.Conversations {
		party := parties[v.With]
		item := apigen.MyChat{
			Org: o.grn.Identifier, OrgName: o.name, With: v.With, WithName: optional(party.Name),
			Group: v.IsGroup, Unread: v.Unread, Teams: []apigen.MyChatTeam{},
			Name: optional(v.Name),
		}
		if v.Archived {
			item.Archived = &v.Archived
		}
		if party.Gone {
			item.Gone = &party.Gone
		}
		for _, t := range party.Teams {
			switch {
			case !teams[t.GRN]:
			case len(item.Teams) < teamsShown:
				item.Teams = append(item.Teams, apigen.MyChatTeam{Grn: t.GRN, Name: t.Name})
			default:
				item.MoreTeams++
			}
		}
		if of := works[v.With]; len(of) > 0 {
			item.Works = &of
		}
		listed := listedChat{at: v.Place, entry: item}
		if v.Last != nil {
			last := chatMessageToAPI(*v.Last)
			listed.entry.Last, listed.sent = &last, v.Last.SentAt
		}
		out.chats = append(out.chats, listed)
	}
	var last []*apigen.ChatMessage
	for _, listed := range out.chats {
		if listed.entry.Last != nil {
			last = append(last, listed.entry.Last)
		}
	}
	return out, s.sourceMessages(r.Context(), o.grn, last)
}

// teamsSeen answers which of the parties' teams u holds iam:group.read
// on, by their GRN. The rest are neither named nor counted.
func (s *Server) teamsSeen(r *http.Request, u *user.User, parties map[string]chat.Party) (map[string]bool, error) {
	var asked []grn.GRN
	seen := map[string]bool{}
	for _, p := range parties {
		for _, t := range p.Teams {
			if seen[t.GRN] {
				continue
			}
			seen[t.GRN] = true
			g, err := grn.Parse(t.GRN)
			if err != nil {
				return nil, errorx.Wrap(err, "stored team", errorx.KindInternal)
			}
			asked = append(asked, g)
		}
	}
	may, err := visible(s, r, &caller{user: u}, org.ActionGroupRead, asked, func(g grn.GRN) grn.GRN { return g })
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(may))
	for _, g := range may {
		out[g.String()] = true
	}
	return out, nil
}
