import { headers } from "next/headers";

/**
 * The chain of addresses the proxy in front of the site wrote, as a
 * header for a call of the api. The api bounds sign-ups and password
 * sign-ins per visitor (ADR-0353, ADR-0415), and an action calls it from
 * the server. It reads the chain only because it lists the site among
 * the proxies it trusts.
 */
export async function forwardedChain(): Promise<Record<string, string>> {
  const forwarded = (await headers()).get("x-forwarded-for");
  return forwarded === null ? {} : { "x-forwarded-for": forwarded };
}
