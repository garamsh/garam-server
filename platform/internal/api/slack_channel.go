package api

import (
	"context"
	"strings"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/slackapp"
	"github.com/garamsh/garam/lib/grn"
)

// slackChannelArgument is the argument of a post that names its channel, by
// garam's own ID of it.
const slackChannelArgument = "channel"

// WithSlackChannels names the channels of garam's Slack app by c, for who
// reads. Without it a call that names one is shown with its ID.
func (s *Server) WithSlackChannels(c *slackapp.Channels) *Server {
	s.slackChannels = c
	return s
}

// channelArgument is the one argument that names a post's channel. Where
// another is written nearly so, none is told as the channel.
func channelArgument(arguments []apigen.ConnectionCallArgument) *apigen.ConnectionCallArgument {
	var out *apigen.ConnectionCallArgument
	for i := range arguments {
		if !strings.EqualFold(arguments[i].Name, slackChannelArgument) {
			continue
		}
		if out != nil || arguments[i].Name != slackChannelArgument {
			return nil
		}
		out = &arguments[i]
	}
	return out
}

// nameSlackChannels says of each channel that calls ask to post in what
// reader may see of it. One that is there no more is a private one.
func (s *Server) nameSlackChannels(ctx context.Context, org, reader grn.GRN, calls ...*apigen.ConnectionCall) error {
	if s.slackChannels == nil {
		return nil
	}
	named := map[uuid.UUID][]*apigen.ConnectionCallArgument{}
	var ids []uuid.UUID
	for _, c := range calls {
		if c == nil || c.Asked == nil || c.Provider == nil || !s.connections.OfSlackApp(*c.Provider) {
			continue
		}
		argument := channelArgument(c.Asked.Arguments)
		if argument == nil {
			continue
		}
		id, err := uuid.Parse(argument.Text)
		if err != nil {
			continue
		}
		if named[id] == nil {
			ids = append(ids, id)
		}
		named[id] = append(named[id], argument)
	}
	labels, err := s.slackChannels.LabelsFor(ctx, org, reader, ids)
	if err != nil {
		return err
	}
	for id, arguments := range named {
		label, there := labels[id]
		if !there {
			label.Private = true
		}
		for _, a := range arguments {
			a.SlackChannel = &apigen.SlackChannelLabel{Private: label.Private, Name: optional(label.Name)}
		}
	}
	return nil
}
