/** What a chat's screen is held under: the conversation and its page. */
export function chatAbout(
  org: string,
  open?: string | null,
  page?: string | null,
) {
  return { org, screen: "chat", id: JSON.stringify([open ?? "", page ?? ""]) };
}
