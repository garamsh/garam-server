/** What a chat's screen is held under: the conversation and its page. */
export function chatAbout(
  org: string,
  open?: string | null,
  page?: string | null,
) {
  return { org, screen: "chat", id: JSON.stringify([open ?? "", page ?? ""]) };
}

/** What the Inbox's screen is held under: the page of older mail. */
export function inboxAbout(
  org: string,
  page?: string | null,
  only?: string | null,
) {
  return { org, screen: "inbox", id: JSON.stringify([page ?? "", only ?? ""]) };
}

/** What the mail listed under the notices is held under. */
export function mailAbout(
  org: string,
  page?: string | null,
  only?: string | null,
) {
  return { org, screen: "mail", id: JSON.stringify([page ?? "", only ?? ""]) };
}
