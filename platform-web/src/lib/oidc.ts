import "server-only";

import {
  createHash,
  createPublicKey,
  randomBytes,
  timingSafeEqual,
  verify,
} from "node:crypto";

import type { NextRequest } from "next/server";
import { z } from "zod";

import { env } from "@/env";
import { CALLBACK_PATH } from "@/lib/sign-in-path";

/**
 * The console as the issuer's public web client (garam ADR-0340): the
 * authorization code with PKCE, a state and a nonce held in a short
 * cookie of this host, and the code redeemed by this server. The
 * issuer is this deployment's backend, so its discovery document, its
 * token endpoint and its key set are read at `GARAM_API_URL`, the
 * address this server already calls it at (ADR-0009); only the
 * authorization endpoint is the browser's.
 */

/** The client the deployment registers the console as. */
export const CLIENT_ID = "console";

/** The cookie a sign-in in flight is held in, sent to the callback alone. */
export const FLOW_COOKIE = "garam_sign_in";

/** How long a sign-in may take, from the redirect to the callback. */
export const FLOW_MAX_AGE = 10 * 60;

/** The clock skew an ID token's expiry is read with, in seconds. */
const ID_TOKEN_LEEWAY = 60;

/** The redirect URI the deployment registered for the console. */
export function redirectUri(): string {
  return new URL(CALLBACK_PATH, env.GARAM_CONSOLE_URL).toString();
}

const Discovery = z.object({
  issuer: z.string().min(1),
  authorization_endpoint: z.url(),
});

/** What the console reads of the issuer's discovery document. */
export type Issuer = z.infer<typeof Discovery>;

/**
 * The issuer's discovery document. Its authorization endpoint is under
 * its identity, as garam's is, or the document is refused rather than
 * followed elsewhere.
 */
export async function discover(): Promise<Issuer> {
  const response = await fetch(
    `${env.GARAM_API_URL}/.well-known/openid-configuration`,
    { cache: "no-store" },
  );
  if (!response.ok) {
    throw new Error(`the issuer's discovery answered ${response.status}`);
  }
  const issuer = Discovery.parse(await response.json());
  if (!issuer.authorization_endpoint.startsWith(`${issuer.issuer}/`)) {
    throw new Error("the issuer's authorization endpoint is not under it");
  }
  return issuer;
}

/** 32 random bytes, base64url: a verifier, a state or a nonce. */
export function randomToken(): string {
  return randomBytes(32).toString("base64url");
}

/** RFC 7636's S256 challenge of `verifier`. */
export function challengeOf(verifier: string): string {
  return createHash("sha256").update(verifier).digest("base64url");
}

const Flow = z.object({
  state: z.string().min(43),
  nonce: z.string().min(43),
  verifier: z.string().min(43),
  next: z.string(),
});

/** A sign-in in flight: what the callback checks the answer by. */
export type Flow = z.infer<typeof Flow>;

/** `flow` as the flow cookie's value. */
export function sealFlow(flow: Flow): string {
  return Buffer.from(JSON.stringify(flow)).toString("base64url");
}

/** The flow a cookie's value holds, or null where it holds none. */
export function openFlow(value: string | undefined): Flow | null {
  if (value === undefined) return null;
  try {
    const parsed = Flow.safeParse(
      JSON.parse(Buffer.from(value, "base64url").toString()),
    );
    return parsed.success ? parsed.data : null;
  } catch {
    return null;
  }
}

/** Whether `a` and `b` are equal, compared in constant time. */
export function sameSecret(a: string, b: string): boolean {
  const left = Buffer.from(a);
  const right = Buffer.from(b);
  return left.length === right.length && timingSafeEqual(left, right);
}

const Tokens = z.object({
  access_token: z.string().min(1),
  expires_in: z.number().int().positive(),
  id_token: z.string().min(1),
});

/** What redeeming a code answers the console. */
export type Tokens = z.infer<typeof Tokens>;

/**
 * Redeems `code` with `verifier` at the issuer's token endpoint, or
 * answers null where the issuer refuses it: lapsed, spent, or not this
 * browser's.
 */
export async function redeemCode(
  code: string,
  verifier: string,
): Promise<Tokens | null> {
  const response = await fetch(`${env.GARAM_API_URL}/oauth/token`, {
    method: "POST",
    headers: { "content-type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams({
      grant_type: "authorization_code",
      client_id: CLIENT_ID,
      code,
      redirect_uri: redirectUri(),
      code_verifier: verifier,
    }),
    cache: "no-store",
  });
  if (response.status === 400) return null;
  if (!response.ok) {
    throw new Error(`the issuer's token endpoint answered ${response.status}`);
  }
  return Tokens.parse(await response.json());
}

const Header = z.object({ alg: z.literal("RS256"), kid: z.string() });

const Claims = z.object({
  iss: z.string(),
  aud: z.union([z.string(), z.array(z.string())]),
  exp: z.number(),
  nonce: z.string().optional(),
});

const KeySet = z.object({
  keys: z.array(z.looseObject({ kid: z.string(), kty: z.literal("RSA") })),
});

/**
 * Whether `idToken` holds for this sign-in: an RS256 JWT a key of the
 * issuer's set signed, of `issuer`, for the console, not expired at
 * `now`, and carrying `nonce`.
 */
export async function idTokenHolds(
  idToken: string,
  issuer: string,
  nonce: string,
  now: number = Date.now(),
): Promise<boolean> {
  const parts = idToken.split(".");
  if (parts.length !== 3) return false;
  const [encodedHeader, encodedClaims, signature] = parts;
  const header = Header.safeParse(decodeSegment(encodedHeader));
  const claims = Claims.safeParse(decodeSegment(encodedClaims));
  if (!header.success || !claims.success) return false;
  const response = await fetch(`${env.GARAM_API_URL}/oauth/jwks`, {
    cache: "no-store",
  });
  if (!response.ok) {
    throw new Error(`the issuer's key set answered ${response.status}`);
  }
  const jwk = KeySet.parse(await response.json()).keys.find(
    (key) => key.kid === header.data.kid,
  );
  if (jwk === undefined) return false;
  const signed = verify(
    "RSA-SHA256",
    Buffer.from(`${encodedHeader}.${encodedClaims}`),
    createPublicKey({ key: jwk, format: "jwk" }),
    Buffer.from(signature, "base64url"),
  );
  const { iss, aud, exp } = claims.data;
  const audiences = typeof aud === "string" ? [aud] : aud;
  return (
    signed &&
    iss === issuer &&
    audiences.includes(CLIENT_ID) &&
    exp + ID_TOKEN_LEEWAY > now / 1000 &&
    claims.data.nonce !== undefined &&
    sameSecret(claims.data.nonce, nonce)
  );
}

/** A JWT segment's JSON, or null where it is none. */
function decodeSegment(segment: string): unknown {
  try {
    return JSON.parse(Buffer.from(segment, "base64url").toString());
  } catch {
    return null;
  }
}

/**
 * Whether the browser reached this host over TLS. The ingress in front
 * of a deployment terminates it and says so in `x-forwarded-proto`; the
 * local stack serves plain HTTP, where a `Secure` cookie would never
 * come back.
 */
export function servedOverTls(request: NextRequest): boolean {
  const forwarded = request.headers.get("x-forwarded-proto");
  return (forwarded ?? request.nextUrl.protocol.replace(":", "")) === "https";
}
