// Package call is a call of a bot from Slack once it is kept: what garam
// writes in its thread while the bot is at work, and the bot's answer
// (ADR-0478 decisions 8 and 10).
package call

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/slackapp"
)

// Saying is what garam's own line in the thread of a call says, of no bot's
// words and of no one's (garam ADR-0485 decision 10).
type Saying string

// The sayings. Empty is no line.
const (
	SaysNothing  Saying = ""
	SaysWorking  Saying = "working"
	SaysLater    Saying = "later"
	SaysAsked    Saying = "asked"
	SaysRefused  Saying = "refused"
	SaysLost     Saying = "lost"
	SaysStopped  Saying = "stopped"
	SaysGone     Saying = "gone"
	SaysExpired  Saying = "expired"
	SaysUnposted Saying = "unposted"
	SaysWithheld Saying = "withheld"
	SaysUnclear  Saying = "unclear"
	SaysSilent   Saying = "silent"
)

// sayings are their words, in both of garam's languages: an organization
// has none of its own.
var sayings = map[Saying]string{
	SaysWorking:  "봇이 일하고 있습니다. The bot is working on it.",
	SaysLater:    "봇이 아직 시작하지 못했습니다. 시작할 수 있을 때 이 일을 합니다. The bot could not start yet. It does this once it can.",
	SaysAsked:    "담당자의 확인을 기다립니다. Waiting for someone to approve.",
	SaysRefused:  "이 봇에게 일을 맡길 수 없습니다. 가람에서 확인해 주세요. You cannot give this bot work. See garam.",
	SaysLost:     "이 봇은 이제 이 채널에서 부를 수 없습니다. This bot can no longer be called in this channel.",
	SaysStopped:  "봇이 일을 마치지 못했습니다. 가람에서 확인해 주세요. The bot did not finish. See garam.",
	SaysGone:     "부른 글이 지워져 일을 멈췄습니다. The message was deleted, so the bot stopped.",
	SaysExpired:  "사흘이 지나 일을 멈췄습니다. 다시 하려면 새로 불러 주세요. Three days have passed, so the bot stopped. Call it again to have it done.",
	SaysWithheld: "봇의 답을 올리지 못했습니다. The bot's answer could not be posted.",
	SaysUnposted: "봇의 답을 올리지 않았습니다. 가람에서 확인해 주세요. The bot's answer was not posted. See garam.",
	SaysUnclear:  "봇의 답이 올라갔는지 알 수 없어 다시 올리지 않습니다. Whether the bot's answer was posted is not known, so it is not posted again.",
	SaysSilent:   "봇이 답 없이 일을 마쳤습니다. The bot finished with no answer.",
}

// Words are what a line that says s reads.
func Words(s Saying) string { return sayings[s] }

// Closed is why a call starts nothing any more, empty while it may.
type Closed string

// The reasons: its caller may give the bot no work, the bot has the channel
// or the connection no more, and its row was put aside.
const (
	ClosedCaller  Closed = "caller"
	ClosedChannel Closed = "channel"
	ClosedAside   Closed = "aside"
)

// Line is garam's line about a call, and how the work of that call stands.
type Line struct {
	Call      uuid.UUID
	Workspace slackapp.Workspace
	Channel   slackapp.Channel
	Thread    string
	// Says is what it says, and TS its time in Slack: empty where there is
	// no line there, and where nobody knows whether it was posted.
	Says Saying
	TS   string

	CalledAt time.Time
	// Starts is how often the call was started.
	Starts int
	Closed Closed
	// Words is that what was said is kept still, and Deleted that it was
	// deleted or changed in Slack.
	Words, Deleted bool
	// Run is that a run was started for it, Begun that the bot's process
	// began that, and Ended how it ended, empty while it runs.
	Run, Begun bool
	Ended      botrun.Ending
	// Answering is that the bot's last words wait to be handed over, Made
	// what became of the call of the connection they were made, which is
	// Over or not, and Silent and Withheld that they were made none, as
	// there were none or as they were refused.
	Answering        bool
	Made             connection.CallState
	Over             bool
	Silent, Withheld bool
}

// startsWithin is how long a call may wait for its bot before its thread
// says so.
const startsWithin = 10 * time.Second

// now is what the line is to say, and whether that is the last of it.
func (l Line) now(at time.Time) (Saying, bool) {
	done := l.Ended == botrun.EndedDone
	switch {
	case !l.Words && !done && l.Deleted:
		return SaysGone, true
	case !l.Words && !done && at.Sub(l.CalledAt) >= slackapp.WordsKept:
		return SaysExpired, true
	case !l.Words && !done, l.Closed == ClosedAside:
		return SaysStopped, true
	case l.Closed == ClosedCaller:
		return SaysRefused, true
	case l.Closed == ClosedChannel:
		return SaysLost, true
	case done:
		return l.answered()
	case l.Run && l.Ended != "" && l.Ended != botrun.EndedNotBegun:
		return SaysStopped, true
	case l.Run && l.Begun && l.Ended == "":
		return SaysWorking, false
	case at.Sub(l.CalledAt) > startsWithin:
		return SaysLater, false
	}
	return l.Says, false
}

// answered is now of a call whose bot is done.
func (l Line) answered() (Saying, bool) {
	switch l.Made {
	case connection.CallWaiting:
		return SaysAsked, false
	case connection.CallHanding:
		return l.Says, false
	case connection.CallDid:
		return SaysNothing, true
	case connection.CallUnclear:
		return SaysUnclear, l.Over
	case connection.CallFailed, connection.CallDenied, connection.CallCanceled, connection.CallLapsed, connection.CallEnded:
		return SaysUnposted, l.Over
	}
	switch {
	case l.Silent:
		return SaysSilent, true
	case l.Withheld:
		return SaysWithheld, true
	case l.Answering:
		return l.Says, false
	}
	// Its answer is a call of the connection that is kept no more.
	return SaysNothing, true
}

// notices are the words of each, in both languages too.
var notices = map[slackapp.NoticeSays]string{
	slackapp.NoticeLink: "가람에서 내 Slack 계정을 연결하면 봇을 부를 수 있습니다. Link your Slack account in garam to call a bot.",
	slackapp.NoticeName: "부를 봇의 이름을 함께 적어 주세요. Name the bot you want to call.",
	slackapp.NoticeTwo:  "그 이름의 봇이 둘 이상입니다. 부를 봇의 이름을 끝까지 적어 주세요. More than one bot has that name. Write the whole name of the one you want to call.",
	slackapp.NoticeNone: "이 채널에서 부를 수 있는 봇이 없습니다. No bot can be called in this channel.",
}

// NoticeWords are what a notice that says s reads, before the bots' names.
func NoticeWords(s slackapp.NoticeSays) string { return notices[s] }

// LineStore keeps garam's lines and notices.
type LineStore interface {
	Turns
	// NextLine answers one of the turn t to look at, or false where there is
	// none or t was taken by another since.
	NextLine(ctx context.Context, t Turn) (Line, bool, error)
	// KeepLine keeps what the line of a call says, by its time in Slack, and
	// looks at it again after after.
	KeepLine(ctx context.Context, call uuid.UUID, says Saying, ts string, after time.Duration) error
	// EndLine forgets the line l, unless its call was started again since l
	// was read.
	EndLine(ctx context.Context, l Line) error
	// Notices takes the notices to send. One that was taken is sent once or
	// not at all.
	Notices(ctx context.Context) ([]slackapp.Notice, error)
	// NoticeBots answers the names of the bots that can be called in the
	// channel.
	NoticeBots(ctx context.Context, w slackapp.Workspace, channel string) ([]string, error)
}

// LineMethods are the addresses of Slack's methods that garam's own lines
// are written with.
type LineMethods struct{ Post, Update, Delete, Alone string }

// SlackLineMethods are Slack's (docs.slack.dev/reference/methods/chat.postMessage,
// /chat.update, /chat.delete and /chat.postEphemeral, read 2027-01-02).
var SlackLineMethods = LineMethods{
	Post:   "https://slack.com/api/chat.postMessage",
	Update: "https://slack.com/api/chat.update",
	Delete: "https://slack.com/api/chat.delete",
	Alone:  "https://slack.com/api/chat.postEphemeral",
}

// LinesEvery is how often a replica looks for a line to write.
const LinesEvery = time.Second

// Lines writes garam's own lines in the threads of calls.
type Lines struct {
	store    LineStore
	channels *slackapp.Channels
	methods  LineMethods
	logger   *slog.Logger
}

// NewLines makes Lines, which asks Slack as channels does.
func NewLines(store LineStore, channels *slackapp.Channels, methods LineMethods, logger *slog.Logger) *Lines {
	return &Lines{store: store, channels: channels, methods: methods, logger: logger}
}

// Run writes what there is every every until ctx is done. A failure is
// handed to warn.
func (l *Lines) Run(ctx context.Context, every time.Duration, warn func(error)) {
	repeat(ctx, every, l.Write, warn)
}

// Write writes the lines and sends the notices that there are now. One that
// fails leaves the others theirs.
func (l *Lines) Write(ctx context.Context) error {
	failed := []error{inTurns(ctx, l.store, SortLines, l.writeIn)}
	notices, err := l.store.Notices(ctx)
	failed = append(failed, err)
	for _, n := range notices {
		if err := l.tell(ctx, n); err != nil {
			failed = append(failed, fmt.Errorf("garam's notice in slack: %w", err))
		}
	}
	return errors.Join(failed...)
}

func (l *Lines) writeIn(ctx context.Context, t Turn) error {
	var failed []error
	for {
		line, found, err := l.store.NextLine(ctx, t)
		if err != nil || !found {
			return errors.Join(append(failed, err)...)
		}
		if err := l.write(ctx, line); err != nil {
			failed = append(failed, fmt.Errorf("garam's line about a slack call: %w", err))
		}
	}
}

// LineLease is how long the line a replica took is left to it.
const LineLease = 30 * time.Second

// How soon a line is looked at again: one whose call is new, and another.
const (
	lineSoon  = 2 * time.Second
	lineLater = 20 * time.Second
	lineNew   = 15 * time.Minute
)

func (l *Lines) write(ctx context.Context, line Line) error {
	now := time.Now()
	says, over := line.now(now)
	if says != line.Says {
		ts, said, err := l.say(ctx, line, says)
		if err != nil {
			return err
		}
		if !said {
			// Another post has this second, and the line the next look's.
			return l.store.KeepLine(ctx, line.Call, line.Says, line.TS, LinesEvery)
		}
		line.TS = ts
	}
	if over {
		return l.store.EndLine(ctx, line)
	}
	after := lineSoon
	if now.Sub(line.CalledAt) > lineNew {
		after = lineLater
	}
	return l.store.KeepLine(ctx, line.Call, says, line.TS, after)
}

// say has the line say says, and answers its time in Slack, or false where
// the channel takes no post now. One that Slack refuses is not there, and
// is not tried again.
func (l *Lines) say(ctx context.Context, line Line, says Saying) (ts string, said bool, err error) {
	form := url.Values{"channel": {line.Channel.Slack}}
	switch {
	case line.TS != "" && says == SaysNothing:
		form.Set("ts", line.TS)
		return "", true, l.call(ctx, line.Workspace, l.methods.Delete, form, nil)
	case line.TS != "":
		form.Set("ts", line.TS)
		form.Set("text", sayings[says])
		return line.TS, true, l.call(ctx, line.Workspace, l.methods.Update, form, nil)
	case says == SaysNothing:
		return "", true, nil
	}
	if _, ok, err := l.channels.TakeTurn(ctx, line.Channel.ID, 0); err != nil || !ok {
		return "", false, err
	}
	// What it is about to say is kept first, so that a line that may have
	// been posted is not posted again.
	if err := l.store.KeepLine(ctx, line.Call, says, "", LineLease); err != nil {
		return "", false, err
	}
	form.Set("thread_ts", line.Thread)
	form.Set("text", sayings[says])
	form.Set("unfurl_links", "false")
	form.Set("unfurl_media", "false")
	var posted struct {
		TS string `json:"ts"`
	}
	err = l.call(ctx, line.Workspace, l.methods.Post, form, &posted)
	return posted.TS, true, err
}

func (l *Lines) tell(ctx context.Context, n slackapp.Notice) error {
	text := notices[n.Says]
	if n.Says == slackapp.NoticeName || n.Says == slackapp.NoticeTwo {
		names, err := l.store.NoticeBots(ctx, n.Workspace, n.Channel)
		if err != nil {
			return err
		}
		if len(names) > 0 {
			text += "\n" + asLetters.Replace(strings.Join(names, ", "))
		}
	}
	form := url.Values{"channel": {n.Channel}, "user": {n.User}, "text": {text}, "parse": {"none"}}
	if n.Thread != "" {
		form.Set("thread_ts", n.Thread)
	}
	return l.call(ctx, n.Workspace, l.methods.Alone, form, nil)
}

// asLetters writes the three characters Slack reads as markup as themselves.
var asLetters = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// call asks Slack's method. What Slack refuses is not done, and nothing
// rests on it, so it is no error.
func (l *Lines) call(ctx context.Context, w slackapp.Workspace, method string, form url.Values, out any) error {
	if out == nil {
		out = &struct{}{}
	}
	refused, err := l.channels.Ask(ctx, w, method, form, out)
	if err == nil && refused != "" {
		l.logger.WarnContext(ctx, "Slack refused garam's own line",
			slog.String("org", w.Org.String()), slog.String("code", slackapp.Word(refused)))
	}
	return err
}
