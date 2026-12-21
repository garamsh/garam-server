"use server";

import { headers } from "next/headers";
import { redirect } from "next/navigation";
import { z } from "zod";

import { env } from "@/env";
import { joinedOrgPath } from "@/features/invitations";
import { GaramApiError, garamRequest, refusal } from "@/lib/garam";
import {
  parsePassword,
  parseUsername,
} from "@garam/platform-sdk-ts/password-credentials";
import type { components } from "@garam/platform-sdk-ts/api";
import {
  CONTINUE_PARAM,
  safeContinuePath,
} from "@garam/platform-sdk-ts/return-path";

import { keepSessionCookie } from "@garam/platform-sdk-ts/session-cookie";
import { readLocale } from "@/lib/locale-server";
import { registeredLandingOf } from "@/lib/sign-in-target";

import { FORM_INCOMPLETE, refusalIn } from "../refusal-words";

/** A field of the register form a refusal can be about. */
export type RegisterField = "invitationToken" | "username" | "password";

/**
 * What the register form has to show: nothing yet, or a refusal, with
 * the field it is about where it is about one.
 */
export type RegisterWithPasswordState =
  | { status: "idle" }
  | { status: "error"; message: string; field?: RegisterField }
  // Registered and signed in: the form takes the visitor to `to` itself.
  | { status: "redirect"; to: string };

const Schema = z.object({
  // Present where the person registers from an invitation link; the
  // form carries it hidden and never asks for it.
  invitationToken: z.string().trim().nullable(),
  username: z.string(),
  password: z.string(),
});

/**
 * Creates a password account, signs it in, and lands in the
 * organization its invitation joined it to — the console's front page
 * where it presented none — or on the authorization request of another
 * app the form continues to, as `registeredLandingOf` decides. Anyone
 * may register; joining an organization stays by invitation (ADR-0353,
 * ADR-0006). The password travels in this request's body and nowhere
 * else.
 */
export async function registerWithPassword(
  state: RegisterWithPasswordState,
  formData: FormData,
): Promise<RegisterWithPasswordState> {
  const next = await register(state, formData);
  // A refusal is said in the language the page is served in (ADR-0361).
  return next.status === "error"
    ? { ...next, message: refusalIn(await readLocale(), next.message) }
    : next;
}

async function register(
  _state: RegisterWithPasswordState,
  formData: FormData,
): Promise<RegisterWithPasswordState> {
  const parsed = Schema.safeParse({
    invitationToken: formData.get("invitationToken"),
    username: formData.get("username"),
    password: formData.get("password"),
  });
  if (!parsed.success) {
    return { status: "error", message: FORM_INCOMPLETE };
  }
  const username = parseUsername(parsed.data.username);
  if (username.status === "error") return { ...username, field: "username" };
  const password = parsePassword(parsed.data.password);
  if (password.status === "error") return { ...password, field: "password" };

  // An empty token is no invitation: the form sends one only from an
  // invitation link.
  const invitationToken = parsed.data.invitationToken || null;
  // Read before registering: registering uses the invitation up, and a
  // spent one names no organization to land in.
  const joined =
    invitationToken === null
      ? "/console"
      : await joinedOrgPath(invitationToken);

  try {
    // The api bounds a sign-up per visitor's address (ADR-0353). This
    // action calls it from the server, so the chain the proxy in front
    // of the site wrote is carried on; the api reads it only because
    // it lists the site among the proxies it trusts.
    const forwarded = (await headers()).get("x-forwarded-for");
    const response = await garamRequest("/auth/password/register", {
      method: "POST",
      headers: {
        "content-type": "application/json",
        ...(forwarded === null ? {} : { "x-forwarded-for": forwarded }),
      },
      body: JSON.stringify({
        ...(invitationToken === null ? {} : { invitationToken }),
        username: username.value,
        password: password.value,
      } satisfies components["schemas"]["PasswordRegistration"]),
    });
    await keepSessionCookie(response);
  } catch (error) {
    // An unreachable API is a state the form renders, not a throw: the
    // boundary would replace the form and lose what was typed into it.
    return {
      ...refusal(error, "registerPassword"),
      field: refusedField(error),
    };
  }

  const landing = registeredLandingOf(
    {
      continueTo: safeContinuePath(formData.get(CONTINUE_PARAM)),
      returnPath: null,
    },
    joined,
  );
  // The console is another origin (ADR-0131), so this redirect is a page
  // load. It is a redirect and not a state the form acts on because the
  // register page, once the session is planted, sends a signed-in visitor
  // to the console's front page, and only a redirect outranks that.
  if (landing.startsWith("/console")) {
    redirect(new URL(landing, env.GARAM_CONSOLE_URL).href);
  }
  return { status: "redirect", to: landing };
}

/**
 * The field a refused registration is about: a taken username, or an
 * invitation garam does not know or will no longer accept. Any other
 * refusal is about the form as a whole.
 */
function refusedField(error: unknown): RegisterField | undefined {
  if (!(error instanceof GaramApiError)) return undefined;
  if (error.status === 409 && error.kind === "already_exists") {
    return "username";
  }
  if (
    error.status === 404 ||
    (error.status === 409 && error.kind === "failed_precondition")
  ) {
    return "invitationToken";
  }
  return undefined;
}
