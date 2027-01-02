package api

import (
	"net/http"
	"strings"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/directmessage"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/task"
)

// The rows of the Inbox that are messages one of the organization sent
// the reader (garam ADR-0498 decision 8). A row holds no word of its
// message: its title is read from it as the list is.

// receivedIn reads the messages the rows of groups are of, and whether
// their reader may send one now.
func (s *Server) receivedIn(r *http.Request, c *caller, groups []task.InboxGroup) (map[string]directmessage.Received, bool, error) {
	var ids []string
	for _, g := range groups {
		for _, row := range g.Rows {
			if row.OfType == task.OfDirect {
				ids = append(ids, row.OfID)
			}
		}
	}
	if len(ids) == 0 || s.directMessages == nil {
		return nil, false, nil
	}
	found, err := s.directMessages.Received(r.Context(), c.org, c.user.GRN, ids)
	if err != nil {
		return nil, false, err
	}
	// A question nobody acts on, so a refusal is no attempt.
	answers, err := s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, c.org, message.ActionSend)
	return found, answers, err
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
	if v.answers && m.Sender.Reachable() {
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
