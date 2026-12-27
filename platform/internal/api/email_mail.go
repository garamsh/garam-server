package api

import (
	"bytes"
	htmltemplate "html/template"
	texttemplate "text/template"
	"time"

	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/mail"
	"github.com/garamsh/garam/lib/errorx"
)

// accountMailView is what the templates of a mail about an account fill
// in: Korean, then English, each its lines in order. Code is shown large
// and is empty where the mail holds none.
type accountMailView struct {
	Code   string
	Ko, En []string
}

// seoul is the time a mail is written in for a reader of Korean. Korea
// keeps one offset all year.
var seoul = time.FixedZone("KST", 9*60*60)

// mailTimes writes at for a reader of Korean and of English, each with
// its zone.
func mailTimes(at time.Time) (ko, en string) {
	return at.In(seoul).Format("2006-01-02 15:04") + "(한국 시각)", at.UTC().Format("2006-01-02 15:04 UTC")
}

// codeMessage writes the mail that carries code to address. The code is
// not in its subject, which a locked screen shows.
func codeMessage(address mail.Address, code authn.EmailCode, asked time.Time) (mail.Message, error) {
	ko, en := mailTimes(asked)
	digits := string(code)
	return accountMessage(address, "[garam] 확인 코드 · Your confirmation code", accountMailView{
		Code: digits[:4] + " " + digits[4:],
		Ko: []string{
			"이 코드로 계정을 만들거나 비밀번호를 바꾸거나 계정에 이 이메일을 연결합니다. 아무에게도 알려 주지 마세요. garam은 코드를 묻지 않습니다.",
			ko + "에 요청했습니다. 10분 안에 garam 화면에 입력하세요.",
			"요청하지 않았다면 이 메일을 무시하세요. 계정은 바뀌지 않습니다.",
		},
		En: []string{
			"This code makes an account, changes its password or connects this email to an account. Give it to nobody. garam never asks for it.",
			"Asked for at " + en + ". Enter it on the garam page within 10 minutes.",
			"If you did not ask for this, ignore this mail. Nothing changes.",
		},
	})
}

// passwordResetMessage writes the mail that tells address of a password
// replaced by a code.
func passwordResetMessage(address mail.Address, changed time.Time) (mail.Message, error) {
	ko, en := mailTimes(changed)
	return accountMessage(address, "[garam] 비밀번호가 바뀌었습니다 · Your password was changed", accountMailView{
		Ko: []string{
			ko + "에 비밀번호가 바뀌고 다른 기기는 모두 로그아웃되었습니다.",
			"직접 바꾸지 않았다면 로그인 화면의 \"비밀번호를 잊었나요?\"로 바로 바꾸세요.",
		},
		En: []string{
			"Your password was changed at " + en + " and every other device was signed out.",
			"If it was not you, change it now with \"Forgot your password?\" on the sign-in page.",
		},
	})
}

// signInKindWords names a way to sign in in Korean and in English.
var signInKindWords = map[authn.SignInKind][2]string{
	authn.SignInGoogle:   {"Google", "Google"},
	authn.SignInApple:    {"Apple", "Apple"},
	authn.SignInUsername: {"아이디와 비밀번호", "a username and a password"},
	authn.SignInEmail:    {"이메일과 비밀번호", "an email address and a password"},
}

// signInChangeMessage writes the mail that tells address of a way to sign
// in added to its account, or taken off.
func signInChangeMessage(address mail.Address, kind authn.SignInKind, added bool, at time.Time) (mail.Message, error) {
	ko, en := mailTimes(at)
	way := signInKindWords[kind]
	subject := "[garam] 로그인 방법의 연결을 해제했습니다 · A way to sign in was disconnected"
	view := accountMailView{
		Ko: []string{ko + "에 계정에서 로그인 방법의 연결을 해제했습니다: " + way[0] + ". 그 방법으로 들어온 로그인은 끝났습니다."},
		En: []string{"A way to sign in was disconnected from your account at " + en + ": " + way[1] + ". The sign-ins made with it were ended."},
	}
	if added {
		subject = "[garam] 로그인 방법을 연결했습니다 · A way to sign in was connected"
		view = accountMailView{
			Ko: []string{ko + "에 계정에 로그인 방법을 연결했습니다: " + way[0] + "."},
			En: []string{"A way to sign in was connected to your account at " + en + ": " + way[1] + "."},
		}
	}
	view.Ko = append(view.Ko, "직접 한 것이 아니라면 garam에 로그인해 설정의 로그인 방법과 로그인한 기기를 확인하세요.")
	view.En = append(view.En, "If it was not you, sign in to garam and check your ways to sign in and your devices in the settings.")
	return accountMessage(address, subject, view)
}

func accountMessage(address mail.Address, subject string, v accountMailView) (mail.Message, error) {
	var text, html bytes.Buffer
	if err := accountText.Execute(&text, v); err != nil {
		return mail.Message{}, errorx.Wrap(err, "account mail text", errorx.KindInternal)
	}
	if err := accountHTML.Execute(&html, v); err != nil {
		return mail.Message{}, errorx.Wrap(err, "account mail html", errorx.KindInternal)
	}
	return mail.Message{To: address, Subject: subject, Text: text.String(), HTML: html.String()}, nil
}

var accountText = texttemplate.Must(texttemplate.New("text").Parse(`{{with .Code}}확인 코드: {{.}}
{{end}}{{range .Ko}}{{.}}
{{end}}
{{with .Code}}Your code: {{.}}
{{end}}{{range .En}}{{.}}
{{end}}`))

// accountHTML is the card of the invitation's mail, with no button: a mail
// about an account holds no link.
var accountHTML = htmltemplate.Must(htmltemplate.New("html").Parse(`<!doctype html>
<html lang="ko">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>garam</title></head>
<body style="margin:0;padding:0;background:#f6f7f9;">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:#f6f7f9;">
<tr><td align="center" style="padding:32px 16px;">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:480px;background:#ffffff;border:1px solid #e5e7eb;border-radius:12px;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI','Apple SD Gothic Neo','Noto Sans KR',sans-serif;color:#111827;">
<tr><td style="padding:28px 28px 0;font-size:15px;font-weight:600;letter-spacing:-0.01em;">garam</td></tr>
{{with .Code}}<tr><td style="padding:16px 28px 0;font-size:13px;color:#4b5563;">확인 코드 · Your code</td></tr>
<tr><td style="padding:4px 28px 0;font-size:28px;font-weight:600;letter-spacing:0.08em;">{{.}}</td></tr>
{{end}}<tr><td style="padding:16px 28px 0;font-size:14px;line-height:1.6;">{{range .Ko}}<p style="margin:0 0 4px;">{{.}}</p>{{end}}</td></tr>
<tr><td style="padding:16px 28px 28px;font-size:14px;line-height:1.6;color:#4b5563;">{{range .En}}<p style="margin:0 0 4px;" lang="en">{{.}}</p>{{end}}</td></tr>
</table>
</td></tr>
</table>
</body>
</html>
`))
