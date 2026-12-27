// The calls of the page, each to its own origin, which is the only one
// its policy lets it reach. The chat server holds the session in a
// cookie no script reads.

/** Who the chat's session is of. */
export type Me = { nickname: string };

/** me answers the signed-in person, or null where no session is. */
export async function me(): Promise<Me | null> {
  const response = await fetch("/v1/me", { cache: "no-store" });
  if (response.status === 401) return null;
  if (!response.ok) throw new Error(`GET /v1/me: ${response.status}`);
  return (await response.json()) as Me;
}

/** signOut ends the sign-in. A session that had ended already is out. */
export async function signOut(): Promise<void> {
  const response = await fetch("/v1/auth/logout", { method: "POST" });
  if (!response.ok && response.status !== 401) {
    throw new Error(`POST /v1/auth/logout: ${response.status}`);
  }
}
