package slackapp

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/lib/grn"
)

// Each part of ADR-0478 decision 7, in its order.
func TestCallee(t *testing.T) {
	bot := func(id, name string) ChannelBot {
		return ChannelBot{Bot: grn.New("acme", "bot", id), Face: Face{Name: name}, Connected: true}
	}
	roa, roaMail, juno, summary := bot("1", "Roa"), bot("2", "Roa Mail"), bot("3", "juno"), bot("4", "요약")
	picked, off, apart, twin := juno, roaMail, roaMail, bot("5", "ROA")
	picked.Picked, off.Off, apart.Connected = true, true, false
	offPicked := picked
	offPicked.Off = true
	all := []ChannelBot{roa, roaMail, picked, summary}
	for name, c := range map[string]struct {
		text string
		bots []ChannelBot
		was  ChannelBot
		want ChannelBot
		fits []ChannelBot
	}{
		"the name after the mention":                 {"<@UBOT> Roa what is left?", all, juno, roa, nil},
		"whatever its case":                          {"<@UBOT> JUNO, what is left?", all, roa, juno, nil},
		"by its longest match":                       {"<@UBOT> roa mail what is left?", all, juno, roaMail, nil},
		"the mention is later in the text":           {"hello <@UBOT|garam>: roa?", all, juno, roa, nil},
		"a name written on to, as Korean is":         {"<@UBOT> 요약아 뭐 남았어?", all, juno, summary, nil},
		"a word that only begins as a name does":     {"<@UBOT> roaming costs?", all, summary, summary, nil},
		"a name with a number behind it":             {"<@UBOT> juno2?", all, summary, summary, nil},
		"a name that is not the first word":          {"<@UBOT> ask roa", all, summary, summary, nil},
		"no name, in a thread of a bot":              {"<@UBOT> what is left?", all, roa, roa, nil},
		"no name and no bot called there before":     {"<@UBOT> what is left?", all, ChannelBot{}, juno, nil},
		"the thread's bot is off":                    {"<@UBOT> what is left?", []ChannelBot{roa, off, picked}, roaMail, juno, nil},
		"the thread's bot has the channel no more":   {"<@UBOT> what is left?", []ChannelBot{roa, picked}, roaMail, juno, nil},
		"no name and none picked":                    {"<@UBOT> what is left?", []ChannelBot{roa, roaMail}, ChannelBot{}, ChannelBot{}, nil},
		"no name and the one there is":               {"<@UBOT> what is left?", []ChannelBot{roa}, ChannelBot{}, roa, nil},
		"the channel's own is off":                   {"<@UBOT> what is left?", []ChannelBot{roa, offPicked}, ChannelBot{}, ChannelBot{}, nil},
		"the name of one that is off":                {"<@UBOT> roa mail?", []ChannelBot{roa, off}, ChannelBot{}, roa, nil},
		"the name of one without the connection":     {"<@UBOT> roa mail?", []ChannelBot{apart, picked}, ChannelBot{}, juno, nil},
		"two whose name fits":                        {"<@UBOT> roa?", []ChannelBot{roa, twin, picked}, juno, ChannelBot{}, []ChannelBot{roa, twin}},
		"a name that Slack writes otherwise":         {"<@UBOT> Q&amp;A hi", []ChannelBot{bot("6", "Q&A"), picked}, ChannelBot{}, bot("6", "Q&A"), nil},
		"a bot without a name is called by no words": {"<@UBOT> hi", []ChannelBot{bot("7", ""), picked}, ChannelBot{}, juno, nil},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, Callee{Bot: c.want.Bot, Fits: c.fits}, callee(c.text, "UBOT", c.bots, c.was.Bot))
		})
	}
}

// What Slack attaches is never among what is kept, which says that it was
// there.
func TestHeard(t *testing.T) {
	for name, c := range map[string]struct {
		event   string
		leftOut bool
	}{
		"what was typed":             {`{"text":"hello","ts":"1700000000.000100","blocks":[{"type":"rich_text"}]}`, false},
		"with a message of somebody": {`{"text":"hello","ts":"1700000000.000100","attachments":[{"text":"THEIRS"}]}`, true},
		"with a file":                {`{"text":"hello","ts":"1700000000.000100","files":[{"name":"THEIRS"}]}`, true},
		"with empty lists":           {`{"text":"hello","ts":"1700000000.000100","files":[],"attachments":null}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			var e Event
			require.NoError(t, json.Unmarshal([]byte(c.event), &e))
			h, ok := heard(e, Workspace{}, grn.GRN{})
			require.True(t, ok)
			assert.Equal(t, Heard{Thread: "1700000000.000100", TS: "1700000000.000100", Said: "hello", LeftOut: c.leftOut,
				WrittenAt: time.Unix(1_700_000_000, 0)}, h)
		})
	}
	_, ok := heard(Event{TS: "yesterday"}, Workspace{}, grn.GRN{})
	assert.False(t, ok, "a message of no time has no time to go")
}
