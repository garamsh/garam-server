// The words of garam's Slack app in Connectors and of the channels bots
// are called in (garam ADR-0485 decisions 2, 7 and 15), in English.
// Merged into `en` in en.ts.
export const slackChannelsEn = {
  "slackChannels.app": "Receives and sends messages",
  "slackChannels.sends":
    "Every message of a channel @garam is invited to is sent to garam.",
  "slackChannels.title": "Channels",
  "slackChannels.subject": "this organization's Slack channels",
  "slackChannels.empty":
    "No channels yet. Invite @garam to a channel in Slack.",
  "slackChannels.unconnected": "Connect Slack again to see its channels.",
  "slackChannels.private": "Private channel",
  "slackChannels.shared":
    "Shared with another company, so bots cannot be called here",
  "slackChannels.left": "@garam is not in this channel any more",
  "slackChannels.noAnswer": "Slack did not answer. Try again in a moment.",
  "slackChannels.closed": "It cannot be changed now",
  "slackChannels.bots": "Bots that can be called",
  "slackChannels.unnamed": "When no bot is named",
  "slackChannels.none": "None",
  "slackChannels.edit": "Edit",
  "slackChannels.editNamed": "Edit {name}",
  "slackChannels.readers":
    "Guests, and people who join later, can read what a bot writes here. A conversation in a thread lasts 3 days.",
  "slackChannels.add": "Add",
  "slackChannels.addNone":
    "No other bot of yours that runs on a server has Slack. Give it to a bot in the bot's own settings.",
  "slackChannels.removeNamed": "Remove {name}",
  "slackChannels.done": "Done",
  "slackChannels.off": "It is off",
  "slackChannels.notGiven": "It does not have Slack any more",
  "slackChannels.ownerNotIn": "Its owner is not in this channel",
  "slackChannels.unusable": "It cannot be called now",
  "slackChannels.count": "{count} channels",
  "slackChannels.countOne": "1 channel",
  "slackChannels.countNone": "No channels",
  "slackChannels.slack_channel_not_found":
    "Slack shows garam no such channel now. Check that @garam and your linked Slack account are both in it.",
  "slackChannels.slack_channel_shared":
    "Shared with another company, so bots cannot be called here",
  "slackChannels.slack_not_given":
    "This bot does not have Slack any more. Give it in the bot's own settings.",
  "slackChannels.slack_bot_on_computer":
    "This bot runs on its owner's computer, so it cannot be called from Slack yet.",
} as const;
