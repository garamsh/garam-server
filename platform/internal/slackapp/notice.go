package slackapp

import "time"

// Notice is what somebody in a channel is told alone, as they called a bot
// and none could be started.
type Notice struct {
	Workspace Workspace
	// Channel and User are Slack's IDs, and Thread the thread they wrote in,
	// empty where they wrote in none.
	Channel, User, Thread string
	Says                  NoticeSays
}

// NoticeSays is what a notice says.
type NoticeSays string

// The notices (garam ADR-0485 decisions 5 and 6): link an account first, name
// a bot, a name fits several, and the channel has none.
const (
	NoticeLink NoticeSays = "link"
	NoticeName NoticeSays = "name"
	NoticeTwo  NoticeSays = "two"
	NoticeNone NoticeSays = "none"
)

// NoticeEvery is how often somebody is told something in a channel at most.
const NoticeEvery = 10 * time.Minute
