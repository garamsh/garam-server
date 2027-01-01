import { domainToUnicode } from "node:url";

// The label bots' mail is suggested under, so that the company's own
// mail stays where it is.
const SUGGESTED = "agents.";

/** The name of a domain as a person reads it; garam keeps the ASCII form. */
export const readable = (name: string): string => domainToUnicode(name) || name;

/**
 * What a domain is managed under: the domain the suggested label was put
 * before, or the name itself where it has another.
 */
export const parentOf = (name: string): string =>
  name.startsWith(SUGGESTED) ? name.slice(SUGGESTED.length) : name;

// Where anybody gets a mailbox: an address there names no company.
const PUBLIC = new Set([
  "daum.net",
  "gmail.com",
  "googlemail.com",
  "hanmail.net",
  "hotmail.com",
  "icloud.com",
  "kakao.com",
  "live.com",
  "me.com",
  "nate.com",
  "naver.com",
  "outlook.com",
  "privaterelay.appleid.com",
  "proton.me",
  "yahoo.com",
]);

/**
 * The domain to offer first for bots' mail, out of the address a person
 * signed in with; undefined where it names no company.
 */
export function offeredDomain(address: string | null): string | undefined {
  const company = address?.split("@").at(-1)?.trim().toLowerCase();
  if (!company || !company.includes(".") || PUBLIC.has(company)) {
    return undefined;
  }
  return `${SUGGESTED}${company}`;
}
