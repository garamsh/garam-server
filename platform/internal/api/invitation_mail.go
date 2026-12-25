package api

import (
	"bytes"
	"context"
	htmltemplate "html/template"
	"log/slog"
	"net/url"
	texttemplate "text/template"
	"time"

	"github.com/garamsh/garam-server/platform/internal/mail"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/errorx"
)

// InvitationMail is what mailing an invitation needs (ADR-0359): the
// Sender the deployment configured, the addresses nothing is sent to
// again, each organization's count of sends, and the console's origin,
// which the invitation's link opens.
type InvitationMail struct {
	Sender       mail.Sender
	Suppressions mail.SuppressionStore
	Sends        mail.SendBound
	// Console is the console's origin, such as https://garam.sh.
	Console *url.URL
}

// WithMail lets an invitation be mailed (ADR-0359). Without it
// createInvitation refuses an address as 409 mail_unconfigured
// (mail.ErrUnconfigured), and an invitation is handed over as a link
// alone.
func (s *Server) WithMail(m InvitationMail) *Server {
	s.mail = &m
	return s
}

// WithSignInAddresses keeps the address each user's provider verified
// at sign-in, which an invitation mailed to another address is refused
// against (ADR-0359).
func (s *Server) WithSignInAddresses(store mail.SignInAddressStore) *Server {
	s.signInAddresses = store
	return s
}

// invitationMailTimeout bounds the mail service's part of the request
// that creates the invitation.
const invitationMailTimeout = 20 * time.Second

// Each organization mails at most invitationMailLimit invitations in
// any invitationMailWindow, so a compromised or careless admin account
// cannot turn garam's sending reputation into its own.
const (
	invitationMailLimit  = 50
	invitationMailWindow = time.Hour
)

// mailInvitation creates inv and mails it to address. An address
// garam sends nothing to, and an organization past its bound, are
// refused before anything is written; a mail the service refuses
// deletes the invitation again, since nobody else holds its token.
// Nothing logged names the address.
func (s *Server) mailInvitation(ctx context.Context, inv *org.Invitation, address mail.Address) error {
	suppressed, err := s.mail.Suppressions.Suppressed(ctx, *inv.Email)
	if err != nil {
		return err
	}
	if suppressed {
		return mail.ErrSuppressed
	}
	o, err := s.orgs.GetOrg(ctx, inv.Organization)
	if err != nil {
		return err
	}
	m, err := invitationMessage(s.mail.Console, inv, o.Name, address)
	if err != nil {
		return err
	}
	taken, err := s.mail.Sends.TakeSend(ctx, inv.Organization, invitationMailLimit, invitationMailWindow)
	if err != nil {
		return err
	}
	if !taken {
		return mail.ErrRateLimited
	}
	if err := s.orgs.CreateInvitation(ctx, inv); err != nil {
		return err
	}
	sendCtx, cancel := context.WithTimeout(ctx, invitationMailTimeout)
	defer cancel()
	if err := s.mail.Sender.Send(sendCtx, m); err != nil {
		slog.WarnContext(ctx, "invitation mail not sent",
			slog.String("org", inv.Organization.String()), slog.String("error", err.Error()))
		if err := s.orgs.RevokeInvitation(context.WithoutCancel(ctx), inv.Organization, inv.ID); err != nil {
			slog.WarnContext(ctx, "unsent invitation not deleted",
				slog.String("org", inv.Organization.String()), slog.String("error", err.Error()))
		}
		return mail.ErrFailed
	}
	return nil
}

// invitationWords are the words of one language the mail is written in.
type invitationWords struct {
	Invited string
	Expires string
	Ignore  string
}

// invitationView is what the templates fill in.
type invitationView struct {
	Org    string
	Link   string
	Button string
	Ko, En invitationWords
}

// roleWords names a role as the console does, in each language.
var roleWords = map[org.Role][2]string{
	org.RoleAdmin:  {"관리자", "an admin"},
	org.RoleMember: {"구성원", "a member"},
}

// invitationMessage writes the mail of inv: Korean, then English, and
// one button that opens the invitation in the console.
func invitationMessage(console *url.URL, inv *org.Invitation, orgName string, address mail.Address) (mail.Message, error) {
	link := console.JoinPath("console", "invitations", inv.Token).String()
	role := roleWords[inv.Role]
	until := inv.ExpiresAt.UTC().Format("2006-01-02 15:04 UTC")
	v := invitationView{
		Org:    orgName,
		Link:   link,
		Button: "초대 받기 · Accept invitation",
		Ko: invitationWords{
			Invited: orgName + "에서 garam에 " + role[0] + "(으)로 초대했습니다.",
			Expires: "링크는 " + until + "까지 한 번만 쓸 수 있습니다.",
			Ignore:  "모르는 초대라면 이 메일을 무시하세요.",
		},
		En: invitationWords{
			Invited: orgName + " invited you to join garam as " + role[1] + ".",
			Expires: "The link works once, until " + until + ".",
			Ignore:  "If you weren’t expecting this, ignore this mail.",
		},
	}
	var text, html bytes.Buffer
	if err := invitationText.Execute(&text, v); err != nil {
		return mail.Message{}, errorx.Wrap(err, "invitation mail text", errorx.KindInternal)
	}
	if err := invitationHTML.Execute(&html, v); err != nil {
		return mail.Message{}, errorx.Wrap(err, "invitation mail html", errorx.KindInternal)
	}
	return mail.Message{
		To:      address,
		Subject: "[garam] " + orgName + " 초대 · Invitation to " + orgName,
		Text:    text.String(),
		HTML:    html.String(),
	}, nil
}

var invitationText = texttemplate.Must(texttemplate.New("text").Parse(`{{.Ko.Invited}}
{{.Ko.Expires}}

{{.En.Invited}}
{{.En.Expires}}

{{.Link}}

{{.Ko.Ignore}}
{{.En.Ignore}}
`))

// invitationHTML is one card on a quiet page, with the brand indigo on
// the button alone, in the styles a mail program keeps: inline, and a
// table for the layout.
var invitationHTML = htmltemplate.Must(htmltemplate.New("html").Parse(`<!doctype html>
<html lang="ko">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>garam</title></head>
<body style="margin:0;padding:0;background:#f6f7f9;">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:#f6f7f9;">
<tr><td align="center" style="padding:32px 16px;">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:480px;background:#ffffff;border:1px solid #e5e7eb;border-radius:12px;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI','Apple SD Gothic Neo','Noto Sans KR',sans-serif;color:#111827;">
<tr><td style="padding:28px 28px 0;font-size:15px;font-weight:600;letter-spacing:-0.01em;">garam</td></tr>
<tr><td style="padding:16px 28px 0;font-size:15px;line-height:1.6;">
<p style="margin:0;">{{.Ko.Invited}}</p>
<p style="margin:4px 0 0;color:#4b5563;">{{.En.Invited}}</p>
</td></tr>
<tr><td style="padding:24px 28px;">
<a href="{{.Link}}" style="display:inline-block;background:#3567de;color:#ffffff;text-decoration:none;font-size:14px;font-weight:600;padding:10px 18px;border-radius:8px;">{{.Button}}</a>
</td></tr>
<tr><td style="padding:0 28px 28px;font-size:12px;line-height:1.6;color:#6b7280;">
<p style="margin:0;">{{.Ko.Expires}} {{.Ko.Ignore}}</p>
<p style="margin:4px 0 0;">{{.En.Expires}} {{.En.Ignore}}</p>
</td></tr>
</table>
</td></tr>
</table>
</body>
</html>
`))
