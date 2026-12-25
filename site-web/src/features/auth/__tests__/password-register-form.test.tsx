import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { PasswordRegisterForm } from "@/features/auth/components/password-register-form";
import { PASSWORD_MIN_LENGTH } from "@garam/platform-sdk-ts/password-credentials";
import { enter } from "@/testing/enter";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { REFUSAL_COPY } from "@garam/platform-sdk-ts/refusal-copy";
import { problem } from "@/testing/mocks/problem";

vi.mock("@/lib/navigate", () => ({ navigate: vi.fn() }));

/** The password these tests register with; it is a fixture, not a value. */
const PASSWORD = "correct-horse-battery-staple";

const TOKEN = "invitation-token-nobody-guesses";

/**
 * Registers through the form and answers with what it then shows, and
 * with queries scoped to this render rather than to the document.
 */
async function register(
  token: string | null,
  username: string,
  password: string,
) {
  const user = userEvent.setup();
  const form = within(
    render(
      <PasswordRegisterForm ageConfirmed locale="en" invitationToken={token} />,
    ).container,
  );

  await enter(user, form.getByLabelText("Username"), username);
  await enter(user, form.getByLabelText("Password"), password);
  await user.click(form.getByRole("button", { name: "Create account" }));

  return { refusal: (await form.findByRole("alert")).textContent, form };
}

describe("password register form", () => {
  it("sends the credential in the body of a POST, and the password in no URL", async () => {
    const seen: { method: string; url: string; body: unknown }[] = [];
    server.use(
      http.post(`${API_URL}/v1/auth/password/register`, async ({ request }) => {
        seen.push({
          method: request.method,
          url: request.url,
          body: await request.json(),
        });
        return problem(409, "already_exists", "user: already exists");
      }),
    );

    const { refusal } = await register(null, "alice", PASSWORD);

    // Opened without an invitation, the request names none.
    expect(seen).toEqual([
      {
        method: "POST",
        url: `${API_URL}/v1/auth/password/register`,
        body: { username: "alice", password: PASSWORD, ageConfirmed: true },
      },
    ]);
    expect(refusal).toBe("That username is taken. Choose another one.");
    expect(document.body.innerHTML).not.toContain(PASSWORD);
  });

  it("sends the invitation it was opened from with the credential", async () => {
    const seen: unknown[] = [];
    server.use(
      http.post(`${API_URL}/v1/auth/password/register`, async ({ request }) => {
        seen.push(await request.json());
        return problem(404, "not_found", "invitation not found");
      }),
    );

    await register(TOKEN, "alice", PASSWORD);

    expect(seen).toEqual([
      {
        invitationToken: TOKEN,
        username: "alice",
        password: PASSWORD,
        ageConfirmed: true,
      },
    ]);
  });

  it("asks for no invitation token", () => {
    render(<PasswordRegisterForm ageConfirmed locale="en" />);

    expect(screen.queryByLabelText("Invitation token")).toBeNull();
  });

  it("puts each refusal under the field it is about", async () => {
    server.use(
      http.post(`${API_URL}/v1/auth/password/register`, () =>
        problem(409, "already_exists", "user: already exists"),
      ),
    );

    const taken = await register(null, "alice", PASSWORD);

    expect(taken.form.getByLabelText("Username")).toHaveAttribute(
      "aria-invalid",
      "true",
    );
    expect(taken.form.getByLabelText("Username")).toHaveAccessibleDescription(
      /That username is taken\. Choose another one\./,
    );
    // The control: the other field is not marked, so the mark is the
    // refusal's field and not every field the form holds.
    expect(taken.form.getByLabelText("Password")).not.toHaveAttribute(
      "aria-invalid",
    );
  });

  it("says an invitation refusal above the button when the token field is hidden", async () => {
    server.use(
      http.post(`${API_URL}/v1/auth/password/register`, () =>
        problem(404, "not_found", "invitation not found"),
      ),
    );
    const user = userEvent.setup();
    const form = within(
      render(
        <PasswordRegisterForm
          ageConfirmed
          locale="en"
          invitationToken={TOKEN}
        />,
      ).container,
    );
    expect(form.queryByLabelText("Invitation token")).toBeNull();
    await enter(user, form.getByLabelText("Username"), "alice");
    await enter(user, form.getByLabelText("Password"), PASSWORD);
    await user.click(form.getByRole("button", { name: "Create account" }));

    expect(await form.findByRole("alert")).toHaveTextContent(
      REFUSAL_COPY.invitationNotFound,
    );
    // The control: the shown fields are not blamed for the invitation.
    for (const label of ["Username", "Password"]) {
      expect(form.getByLabelText(label)).not.toHaveAttribute("aria-invalid");
    }
  });

  it("keeps the username when the API refuses", async () => {
    server.use(
      http.post(`${API_URL}/v1/auth/password/register`, () =>
        problem(409, "already_exists", "user: already exists"),
      ),
    );

    const { form } = await register(null, "alice", PASSWORD);

    expect(form.getByLabelText("Username")).toHaveValue("alice");
  });

  it("states the bounds the action holds, so they are read before a submission", () => {
    render(<PasswordRegisterForm ageConfirmed locale="en" />);

    expect(
      screen.getByText(
        "Lowercase letters, digits, hyphens. Cannot be changed.",
      ),
    ).toBeInTheDocument();
    expect(
      screen.getByText(`At least ${PASSWORD_MIN_LENGTH} characters.`),
    ).toBeInTheDocument();
  });

  it("names every field with a label and never with a placeholder", () => {
    render(<PasswordRegisterForm ageConfirmed locale="en" />);

    for (const name of ["Username", "Password"]) {
      expect(screen.getByLabelText(name)).not.toHaveAttribute("placeholder");
    }
    expect(screen.getByLabelText("Password")).toHaveAttribute(
      "type",
      "password",
    );
  });
});
