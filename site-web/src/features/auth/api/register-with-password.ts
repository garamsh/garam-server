"use server";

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
import { registeredLandingOf } from "@/lib/sign-in-target";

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
  invitationToken: z.string().trim(),
  username: z.string(),
  password: z.string(),
});

/**
 * Creates the account an invitation names, signs it in, and lands in
 * the organization the invitation joined it to, or on the authorization
 * request of another app the form continues to, as
 * `registeredLandingOf` decides. There is no
 * registration without an invitation: organizations grow by invitation
 * rather than by signup (ADR-0006), and the token is what authorizes
 * the account (ADR-0041). The password travels in this request's body
 * and nowhere else.
 */
export async function registerWithPassword(
  _state: RegisterWithPasswordState,
  formData: FormData,
): Promise<RegisterWithPasswordState> {
  const parsed = Schema.safeParse({
    invitationToken: formData.get("invitationToken"),
    username: formData.get("username"),
    password: formData.get("password"),
  });
  if (!parsed.success) {
    return { status: "error", message: "The form did not arrive complete." };
  }
  if (parsed.data.invitationToken === "") {
    return {
      status: "error",
      message: "Paste the invitation token you were sent.",
      field: "invitationToken",
    };
  }
  const username = parseUsername(parsed.data.username);
  if (username.status === "error") return { ...username, field: "username" };
  const password = parsePassword(parsed.data.password);
  if (password.status === "error") return { ...password, field: "password" };

  // Read before registering: registering uses the invitation up, and a
  // spent one names no organization to land in.
  const joined = await joinedOrgPath(parsed.data.invitationToken);

  try {
    const response = await garamRequest("/auth/password/register", {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({
        invitationToken: parsed.data.invitationToken,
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
