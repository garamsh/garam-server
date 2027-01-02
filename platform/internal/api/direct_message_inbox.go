package api

import (
	"net/http"
	"strings"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/directmessage"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The rows of the Inbox that are messages one of the organization sent
// the reader (garam ADR-0498 decision 8). A row holds no word of its
// message: its title is read from it as the list is.

// receivedMessages are what the rows of a page are of, and what their
// reader may answer.
type receivedMessages struct {
	direct map[string]directmessage.Received
	// answers is whether the reader may send a person a message, and
	// mail whether they may send the bot at an address one.
	answers bool
	mail    map[string]bool
}

// receivedIn reads the messages the rows of groups are of, and whether
// their reader may send one now.
func (s *Server) receivedIn(r *http.Request, c *caller, groups []task.InboxGroup) (receivedMessages, error) {
	var none receivedMessages
	var ids []string
	for _, g := range groups {
		for _, row := range g.Rows {
			if row.OfType == task.OfDirect {
				ids = append(ids, row.OfID)
			}
		}
	}
	if len(ids) == 0 || s.directMessages == nil {
		return none, nil
	}
	found, err := s.directMessages.Received(r.Context(), c.org, c.user.GRN, ids)
	if err != nil {
		return none, err
	}
	out := receivedMessages{direct: found, mail: map[string]bool{}}
	probe := r.WithContext(policydecision.AsProbe(r.Context()))
	bots := map[string]directmessage.Other{}
	for id, m := range found {
		from, err := grn.Parse(m.From)
		if err != nil {
			return none, errorx.Wrap(err, "stored sender", errorx.KindInternal)
		}
		if from.ServiceType == user.ServiceType {
			continue
		}
		sender, known := bots[m.From]
		if !known {
			if sender, out.mail[m.From], err = s.botSender(probe, c, from); err != nil {
				return none, err
			}
			bots[m.From] = sender
		}
		m.Sender = sender
		found[id] = m
	}
	// A question nobody acts on, so a refusal is no attempt.
	out.answers, err = s.allows(probe, c, c.org, message.ActionSend)
	return out, err
}

// botSender is the bot at address as a row names it, and whether the
// reader may answer it. One the reader may read no more is not named.
func (s *Server) botSender(r *http.Request, c *caller, address grn.GRN) (directmessage.Other, bool, error) {
	with, canSend, err := s.botWith(r, c, address)
	if err != nil {
		return directmessage.Other{}, false, err
	}
	out := directmessage.Other{Member: true}
	if with.Name != nil {
		out.Name = *with.Name
	}
	return out, canSend, nil
}

// received is a row of a message, drawn for its recipient.
func (v inboxViewing) received(g task.InboxGroup, row task.InboxRow) inboxDrawn {
	out := apigen.InboxRow{
		Id: row.ID, Org: &v.org, OrgName: &v.orgName, At: row.At, Kind: apigen.InboxMail,
		Link: g.Link + "#message=" + row.OfID,
		Of:   apigen.InboxSubject{Type: apigen.InboxOfMail, Id: row.OfID},
		Turn: apigen.InboxTurnNone, Reply: apigen.InboxReplyNone, Preview: apigen.LinkPreviewHidden,
		Read: row.Read, Done: row.Done, Later: row.Later,
	}
	m, found := v.direct[row.OfID]
	if !found {
		return inboxDrawn{InboxRow: out, untold: true}
	}
	standing := apigen.InboxSenderOutOfOrg
	if m.Sender.Member {
		standing = apigen.InboxSenderInOrg
	}
	out.From = &apigen.InboxSender{Id: m.From, Name: m.Sender.Name, Standing: standing}
	if m.Sender.Deleted {
		out.From.Name, out.From.Deleted = "", &m.Sender.Deleted
	}
	answerable := v.mail[m.From]
	if strings.HasPrefix(m.From, personPrefix) {
		answerable = v.answers && m.Sender.Reachable()
	}
	if answerable {
		out.Reply = apigen.InboxReplyMail
	}
	// No kept body is empty, so this one did not open.
	if m.Body == "" {
		out.Preview = apigen.LinkPreviewUnavailable
		return inboxDrawn{InboxRow: out, untold: true}
	}
	title := firstSentence(m.Body)
	out.Preview, out.Title = apigen.LinkPreviewRead, &title
	return inboxDrawn{InboxRow: out, outside: m.Outside}
}

// firstSentence is words up to the end of their first sentence or line,
// as far as a row holds.
func firstSentence(words string) string {
	line := inboxLine(words)
	for i, r := range line {
		switch r {
		case '。', '！', '？':
			return line[:i+len(string(r))]
		case '.', '!', '?':
			// A mark inside a word, as in 1.5, ends nothing.
			if strings.HasPrefix(line[i+1:], " ") {
				return line[:i+1]
			}
		}
	}
	return line
}
