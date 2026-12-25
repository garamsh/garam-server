import {
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { PasswordSignInForm } from "@/features/auth/components/password-sign-in-form";
import { PASSWORD_REFUSED } from "@garam/platform-sdk-ts/password-credentials";
import { navigate } from "@/lib/navigate";
import { enter } from "@/testing/enter";
import { API_URL, alice } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { REFUSAL_COPY } from "@garam/platform-sdk-ts/refusal-copy";
import { problem } from "@/testing/mocks/problem";

vi.mock("@/lib/navigate", () => ({ navigate: vi.fn() }));

/** The password these tests sign in with; it is a fixture, not a value. */
const PASSWORD = "correct-horse-battery-staple";

/** Answers as garam does when a sign-in is refused. */
function refuses(status: number, kind: string, message: string) {
  server.use(
    http.post(`${API_URL}/v1/auth/password/login`, () =>
      problem(status, kind, message),
    ),
  );
}

/**
 * Signs in through the form and answers with what the page then shows:
 * the refusal on its own, and the whole rendered text around it. Every
 * query is scoped to this render rather than to the document.
 */
async function signIn(username: string, password: string) {
  const user = userEvent.setup();
  const { container } = render(<PasswordSignInForm locale="en" />);
  const form = within(container);

  await enter(user, form.getByLabelText("Email or username"), username);
  await enter(user, form.getByLabelText("Password"), password);
  await user.click(form.getByRole("button", { name: "Sign in" }));

  const refusal = await form.findByRole("alert");
  return { refusal: refusal.textContent, rendered: container.textContent };
}

describe("password sign-in form", () => {
  it("renders one refusal for a wrong password and for a username no account holds", async () => {
    // garam refuses the two identically (ADR-0041). These two answers
    // differ on purpose: the sentence the form renders is the
    // console's own, so what a person reads cannot come to name which
    // of the two it was.
    refuses(401, "unauthenticated", "no account holds that username");
    const unknownUsername = await signIn("mallory", PASSWORD);
    cleanup();

    refuses(401, "unauthenticated", "that password is wrong");
    const wrongPassword = await signIn("alice", "not-the-password-at-all");
    cleanup();

    expect(unknownUsername.refusal).toBe(PASSWORD_REFUSED);
    expect(unknownUsername).toEqual(wrongPassword);

    // The control: a status that refuses no credential renders the
    // sentence that status has, so the one above is one the form
    // chooses for a refused credential rather than for every refusal.
    refuses(
      429,
      "resource_exhausted",
      "too many password verifications are live",
    );
    const bounded = await signIn("alice", PASSWORD);

    expect(bounded.refusal).toBe(REFUSAL_COPY.tooManyRequests);
  });

  it("says a refused credential above the button and marks neither field", async () => {
    refuses(401, "unauthenticated", "no");
    const user = userEvent.setup();
    const form = within(render(<PasswordSignInForm locale="en" />).container);
    await enter(user, form.getByLabelText("Email or username"), "alice");
    await enter(user, form.getByLabelText("Password"), PASSWORD);
    await user.click(form.getByRole("button", { name: "Sign in" }));

    const refusal = await form.findByRole("alert");
    expect(refusal).toHaveTextContent(PASSWORD_REFUSED);
    // ADR-0041: the answer names neither field, so neither is invalid
    // and neither is described by the sentence.
    for (const label of ["Email or username", "Password"]) {
      const field = form.getByLabelText(label);
      expect(field).not.toHaveAttribute("aria-invalid");
      expect(field).not.toHaveAccessibleDescription(PASSWORD_REFUSED);
    }
    expect(
      refusal.compareDocumentPosition(
        form.getByRole("button", { name: "Sign in" }),
      ) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it("lands on the return path it was handed once signed in", async () => {
    server.use(
      http.post(`${API_URL}/v1/auth/password/login`, () =>
        HttpResponse.json(alice, {
          headers: {
            "set-cookie":
              "garam_session=s; Path=/; Max-Age=3600; HttpOnly; SameSite=Lax",
          },
        }),
      ),
    );
    const user = userEvent.setup();
    render(
      <PasswordSignInForm
        locale="en"
        next="/console/invitations/secret-token"
      />,
    );
    await enter(user, screen.getByLabelText("Email or username"), "alice");
    await enter(user, screen.getByLabelText("Password"), PASSWORD);
    await user.click(screen.getByRole("button", { name: "Sign in" }));

    await waitFor(() =>
      expect(navigate).toHaveBeenCalledWith(
        "/console/invitations/secret-token",
      ),
    );
  });

  it("asks nothing about the username before sending it", async () => {
    // A username registration would refuse on its shape is sent all the
    // same and comes back as the one refusal. A form holding that rule
    // here would answer a third way and say which of the two it had.
    const sent: unknown[] = [];
    server.use(
      http.post(`${API_URL}/v1/auth/password/login`, async ({ request }) => {
        sent.push(await request.json());
        return problem(401, "unauthenticated", "no");
      }),
    );

    const refused = await signIn("Mallory", PASSWORD);

    expect(refused.refusal).toBe(PASSWORD_REFUSED);
    expect(sent).toEqual([{ username: "Mallory", password: PASSWORD }]);
  });

  it("sends the password in the body of a POST and puts it on no page", async () => {
    const seen: { method: string; url: string }[] = [];
    server.use(
      http.post(`${API_URL}/v1/auth/password/login`, ({ request }) => {
        seen.push({ method: request.method, url: request.url });
        return problem(401, "unauthenticated", "no");
      }),
    );

    const refused = await signIn("alice", PASSWORD);

    expect(seen).toEqual([
      { method: "POST", url: `${API_URL}/v1/auth/password/login` },
    ]);
    expect(refused.rendered).not.toContain(PASSWORD);
    expect(document.body.innerHTML).not.toContain(PASSWORD);
  });

  it("keeps the typed username when the API does not answer", async () => {
    server.use(
      http.post(`${API_URL}/v1/auth/password/login`, () =>
        HttpResponse.error(),
      ),
    );

    const refused = await signIn("alice", PASSWORD);

    expect(refused.refusal).toBe(REFUSAL_COPY.unreachable);
    expect(screen.getByLabelText("Email or username")).toHaveValue("alice");
  });

  it("names both fields with a label and never with a placeholder", () => {
    render(<PasswordSignInForm locale="en" />);

    // A placeholder is gone as soon as the field is typed into, so a
    // form that named its fields that way names them only while empty.
    expect(screen.getByLabelText("Email or username")).not.toHaveAttribute(
      "placeholder",
    );
    expect(screen.getByLabelText("Password")).not.toHaveAttribute(
      "placeholder",
    );
    // The password is not on screen in the clear.
    expect(screen.getByLabelText("Password")).toHaveAttribute(
      "type",
      "password",
    );
  });

  // Hidden is the control: the same field reads as a password until
  // the button is pressed, and again once it is pressed a second time.
  it("shows the password on request and hides it again", async () => {
    const user = userEvent.setup();
    render(<PasswordSignInForm locale="en" />);
    const password = screen.getByLabelText("Password");

    await user.click(screen.getByRole("button", { name: "Show password" }));
    expect(password).toHaveAttribute("type", "text");

    await user.click(screen.getByRole("button", { name: "Hide password" }));
    expect(password).toHaveAttribute("type", "password");
  });
});
