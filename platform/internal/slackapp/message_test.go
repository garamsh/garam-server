package slackapp

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/lib/grn"
)

const memberCall = `{"type":"app_mention","channel":"C1","team":"T1","user":"U1","text":"<@UBOT> what is left?","ts":"1700000000.000100","thread_ts":"1700000000.000100"}`

func member(t *testing.T) grn.GRN {
	t.Helper()
	return grn.New(grn.RootOwner, "user", "ada")
}

func eventOf(t *testing.T, fields map[string]any) Event {
	t.Helper()
	raw, err := json.Marshal(fields)
	require.NoError(t, err)
	var e Event
	require.NoError(t, json.Unmarshal(raw, &e))
	if shared, ok := fields["shared"].(bool); ok {
		e.SharedOutside = &shared
	}
	return e
}

func callFields(t *testing.T) map[string]any {
	t.Helper()
	fields := map[string]any{}
	require.NoError(t, json.Unmarshal([]byte(memberCall), &fields))
	fields["shared"] = false
	return fields
}

// Each line of ADR-0478 decision 6, in its order.
// changed is a message told of as changed from was into now.
func changed(now, was map[string]any) map[string]any {
	return map[string]any{"subtype": "message_changed", "message": now, "previous_message": was}
}

func TestSortMessage(t *testing.T) {
	rows := Rows{Team: "T1", BotUser: "UBOT", Member: member(t)}
	nobody := Rows{Team: "T1", BotUser: "UBOT"}
	for name, c := range map[string]struct {
		change map[string]any
		rows   Rows
		want   Sort
		gone   string
	}{
		"a linked member's mention":                {nil, rows, MemberCall, ""},
		"the same as the channel's message":        {map[string]any{"type": "message"}, rows, MemberCall, ""},
		"with a file":                              {map[string]any{"subtype": "file_share"}, rows, MemberCall, ""},
		"with the app's name beside its ID":        {map[string]any{"text": "<@UBOT|garam> hello"}, rows, MemberCall, ""},
		"one who linked no account":                {nil, nobody, OtherCall, ""},
		"a person of another company":              {map[string]any{"team": "T2"}, rows, OtherCall, ""},
		"in a channel shared with another company": {map[string]any{"shared": true}, rows, OtherCall, ""},
		"where Slack does not say whether it is":   {map[string]any{"shared": nil}, rows, OtherCall, ""},
		"a message that mentions nobody":           {map[string]any{"type": "message", "text": "hello"}, rows, Nothing, ""},
		"a mention of somebody else":               {map[string]any{"text": "<@UBOT2> hello"}, rows, Nothing, ""},
		"a linked member's answer in a thread":     {map[string]any{"type": "message", "text": "hello", "thread_ts": "1.0"}, rows, MemberWords, ""},
		"somebody else's answer in a thread":       {map[string]any{"type": "message", "text": "hello", "thread_ts": "1.0"}, nobody, OtherWords, ""},
		"another company's answer in a thread":     {map[string]any{"type": "message", "text": "hello", "thread_ts": "1.0", "team": "T2"}, rows, OtherWords, ""},
		"an answer where another company reads":    {map[string]any{"type": "message", "text": "hello", "thread_ts": "1.0", "shared": true}, rows, OtherWords, ""},
		"a call in a thread":                       {map[string]any{"thread_ts": "1.0"}, rows, MemberCall, ""},
		"an app's message":                         {map[string]any{"bot_id": "B1"}, rows, Nothing, ""},
		"an app's message by its app":              {map[string]any{"app_id": "A2"}, rows, Nothing, ""},
		"garam's own post":                         {map[string]any{"user": "UBOT"}, rows, Nothing, ""},
		"a notice of the channel":                  {map[string]any{"subtype": "channel_topic"}, rows, Nothing, ""},
		"a message that was deleted":               {map[string]any{"subtype": "message_deleted", "deleted_ts": "1.1"}, rows, Deletion, "1.1"},
		"a deleted message's mark in its place":    {map[string]any{"subtype": "message_changed", "message": map[string]any{"subtype": "tombstone", "ts": "1.2"}}, rows, Deletion, "1.2"},
		"a message changed to mention the app":     {map[string]any{"subtype": "message_changed", "message": map[string]any{"ts": "1.3", "text": "<@UBOT> now"}}, rows, Deletion, "1.3"},
		"an edit sent as a mention":                {map[string]any{"edited": map[string]any{"user": "U1", "ts": "2.0"}}, rows, Deletion, "1700000000.000100"},
		"a preview put under a message": {changed(map[string]any{"ts": "1.4", "text": "hi", "attachments": []any{map[string]any{}}},
			map[string]any{"ts": "1.4", "text": "hi"}), rows, Nothing, ""},
		"an answer to a message": {changed(map[string]any{"ts": "1.4", "text": "hi", "thread_ts": "1.4", "reply_count": 1},
			map[string]any{"ts": "1.4", "text": "hi"}), rows, Nothing, ""},
		"an answer to a message that was edited before": {changed(map[string]any{"ts": "1.4", "text": "hi", "edited": map[string]any{"ts": "2.0"}, "reply_count": 1},
			map[string]any{"ts": "1.4", "text": "hi", "edited": map[string]any{"ts": "2.0"}}), rows, Nothing, ""},
		"other words": {changed(map[string]any{"ts": "1.4", "text": "ho"}, map[string]any{"ts": "1.4", "text": "hi"}), rows, Deletion, "1.4"},
		"an edit that came back to the same words": {changed(map[string]any{"ts": "1.4", "text": "hi", "edited": map[string]any{"ts": "3.0"}},
			map[string]any{"ts": "1.4", "text": "hi", "edited": map[string]any{"ts": "2.0"}}), rows, Deletion, "1.4"},
		"a tombstone in the place of the same words": {changed(map[string]any{"ts": "1.4", "text": "hi", "subtype": "tombstone"},
			map[string]any{"ts": "1.4", "text": "hi"}), rows, Deletion, "1.4"},
		"a change that says of which message it is not": {map[string]any{"subtype": "message_changed"}, rows, Nothing, ""},
		"a deletion that says of none":                  {map[string]any{"subtype": "message_deleted"}, rows, Nothing, ""},
	} {
		t.Run(name, func(t *testing.T) {
			fields := callFields(t)
			for field, value := range c.change {
				fields[field] = value
			}
			got, gone := sortMessage(eventOf(t, fields), c.rows)
			assert.Equal(t, c.want, got)
			assert.Equal(t, c.gone, gone)
		})
	}
}

// A field left out never makes a message a member's call. Each event here
// is no member's call, and stays none without any one of its fields.
func TestSortMessage_AFieldLeftOutMakesNoMembersCall(t *testing.T) {
	rows := Rows{Team: "T1", BotUser: "UBOT", Member: member(t)}
	for name, change := range map[string]map[string]any{
		"another company's": {"team": "T2"},
		"a shared channel":  {"shared": true},
		"no mention":        {"text": "hello"},
		"a deletion":        {"subtype": "message_deleted", "deleted_ts": "1.1"},
		"a change":          {"subtype": "message_changed", "message": map[string]any{"ts": "1.3"}},
	} {
		fields := callFields(t)
		for field, value := range change {
			fields[field] = value
		}
		for left := range fields {
			if left == "subtype" {
				// What is left is an event of another kind, which Slack
				// sends of a message written.
				continue
			}
			rest := map[string]any{}
			for field, value := range fields {
				if field != left {
					rest[field] = value
				}
			}
			got, _ := sortMessage(eventOf(t, rest), rows)
			assert.NotEqual(t, MemberCall, got, "%s without %s", name, left)
		}
	}
	// Of a member's own call, only what says nothing of who wrote or where
	// may be missing.
	mayMiss := map[string]bool{"type": true, "thread_ts": true}
	whole := callFields(t)
	for left := range whole {
		rest := map[string]any{}
		for field, value := range whole {
			if field != left {
				rest[field] = value
			}
		}
		got, _ := sortMessage(eventOf(t, rest), rows)
		assert.Equal(t, mayMiss[left], got == MemberCall, "a member's call without %s", left)
	}
}
