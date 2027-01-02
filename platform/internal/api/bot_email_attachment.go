package api

import (
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// errNoAttachment is a page or file that is not there to who asks for it.
var errNoAttachment = errorx.New(errorx.KindNotFound, "no such page or file")

// emailCopies reads what a bot asks to send with an email: pages and
// files of this organization that the bot, and who it acts for, may read,
// as they are now. A page goes as Markdown, a file as it is. garam
// fetches no address. The bot is the one emailSender admitted: the proof
// of a token is taken once, so a second look at it refuses the request.
func (s *Server) emailCopies(r *http.Request, orgSlug apigen.Org, bot *user.User, asked []string) ([]agentemail.OutFile, error) {
	admitted := func(*http.Request) (*user.User, error) { return bot, nil }
	var out []agentemail.OutFile
	left := agentemail.MaxSendBytes
	for _, link := range asked {
		g, err := grn.Parse(link)
		if err != nil || g.ServiceType != serviceTypeDocument || strings.Contains(link, "#") ||
			g != docOf(orgGRN(orgSlug), g.Identifier) {
			return nil, agentemail.ErrAttachment
		}
		c, err := s.coworkOn(r, orgSlug, org.ActionDocumentRead, g.Identifier, admitted)
		if errorx.IsKind(err, errorx.KindPermissionDenied) || errorx.IsKind(err, errorx.KindNotFound) {
			return nil, errNoAttachment
		}
		if err != nil {
			return nil, err
		}
		one, err := s.emailCopy(r, c, g.Identifier, left)
		if err != nil {
			return nil, err
		}
		left -= len(one.Content)
		out = append(out, one)
	}
	return out, nil
}

// emailCopy reads one page or file, of most bytes at the most.
func (s *Server) emailCopy(r *http.Request, c *caller, id string, most int) (agentemail.OutFile, error) {
	var none agentemail.OutFile
	n, err := s.cowork.Node(r.Context(), c.org, id)
	if err != nil {
		return none, err
	}
	if n.TrashedAt != nil {
		return none, errNoAttachment
	}
	if n.Kind != document.NodeFile {
		if err := document.Shareable(n.Kind, false, false); err != nil {
			return none, agentemail.ErrAttachment
		}
		text, err := s.asText(r.Context(), c.org, n.ID, n.Body)
		if err != nil {
			return none, err
		}
		data, media, name, err := document.Export(n.Title, text, document.ExportMarkdown)
		if err != nil {
			return none, err
		}
		if len(data) > most {
			return none, agentemail.ErrTooLarge
		}
		return agentemail.OutFile{Name: name, Type: media, Content: data}, nil
	}
	f, err := s.cowork.File(r.Context(), c.org, n.ID, "", 0)
	if err != nil {
		return none, err
	}
	if f.Size > int64(most) {
		return none, agentemail.ErrTooLarge
	}
	data := make([]byte, 0, f.Size)
	if f.Size > 0 {
		for piece, err := range f.Read(r.Context(), 0, f.Size-1) {
			if err != nil {
				return none, err
			}
			data = append(data, piece...)
		}
	}
	// A file that went while it was read is not sent cut short.
	if int64(len(data)) != f.Size {
		return none, errNoAttachment
	}
	return agentemail.OutFile{Name: f.Name, Type: f.MediaType, Content: data}, nil
}

// GetBotEmailSendAttachment answers the copy a send goes with, as a
// download that is never drawn or run, to who may read the bot's email.
func (s *Server) GetBotEmailSendAttachment(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org,
	slug apigen.BotSlug, send apigen.EmailSendId, attachment apigen.EmailAttachmentId) {
	o, bot := orgGRN(orgSlug), registration.NewBotGRN(orgGRN(orgSlug), slug)
	if err := s.emailSendReader(r, o, bot); err != nil {
		writeError(w, err)
		return
	}
	id, err := uuid.Parse(send)
	number, numberErr := strconv.Atoi(attachment)
	if err != nil || numberErr != nil {
		writeError(w, agentemail.ErrSendNotFound)
		return
	}
	f, err := s.emailOutbound.Sends.File(r.Context(), o, bot, id, number)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.givenOne(r, true); err != nil {
		writeError(w, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(f.Content)
}
