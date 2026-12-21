// The words of an organization's Chat screen (ADR-0274), in English. The
// desktop's Chat says the same things in the same words
// (garam-desktop `messages.chat.en.ts`). Merged into `en` in en.ts.
export const chatEn = {
  "chat.title": "Chat",
  "chat.pageTitle": "Chat — garam",
  "chat.subject": "this organization's chat",
  "chat.list": "Chat list",
  "chat.groups": "Groups",
  "chat.direct": "Direct",
  "chat.new": "New chat",
  "chat.newTo": "Chat with",
  "chat.nobody": "No bot to chat with yet.",
  "chat.choose": "Choose a chat from the list.",
  "chat.noMessages": "No messages yet.",
  "chat.group": "Group",
  "chat.messageTo": "Message {name}",
  "chat.send": "Send",
  "chat.sending": "Sending…",
  "chat.refused": "Couldn't send. Check what you wrote.",
  "chat.unread": "{count} unread",
  "chat.messages": "Messages",
  "chat.you": "You",
  "chat.older": "Show earlier messages",
  "chat.latest": "Back to the latest",
  "chat.moreChats": "More chats",
  "chat.listUnavailable": "Couldn't read the chats.",
  "chat.moreFailed": "Couldn't read more chats.",
  "chat.closed":
    "{name} is no longer here. You can read this chat, but not write to it.",
  "chat.botsOnly":
    "A chat is with a bot. You can read this one, but not write to it: write to members by mail.",
} as const;
