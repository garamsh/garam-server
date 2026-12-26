import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { Component, type ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";

import { CreatePolicyForm } from "@/app/console/orgs/[org]/permissions/new/_components/create-policy-form";
import NewPolicyPage from "@/app/console/orgs/[org]/permissions/new/page";
import {
  API_URL,
  CREATED_POLICY_ID,
  answerPermissionChecks,
} from "@/testing/mocks/handlers";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

vi.mock("next/navigation", () => ({
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  usePathname: () => "/console/orgs/acme/permissions/new",
}));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock(
  "@/app/console/orgs/[org]/permissions/_components/editor/code-mirror",
  () => import("@/testing/mocks/code-mirror"),
);

const NAMES = {
  org: { grn: "grn:acme/iam/org/acme", name: "Acme" },
  members: [],
  teams: [],
  bots: [],
  projects: [],
  actions: [],
  catalogue: [],
};

const CEDAR = "forbid (principal, action, resource);";
const OPENED = `/console/orgs/acme/permissions/${CREATED_POLICY_ID}`;

/**
 * Stands where Next's router stands: a created policy is the page the
 * action redirects to, so a redirect is shown as the page it opens.
 */
class Router extends Component<
  { children: ReactNode },
  { opened: string | null }
> {
  state = { opened: null as string | null };
  static getDerivedStateFromError(error: Error) {
    return { opened: error.message.replace("NEXT_REDIRECT:", "") };
  }
  render() {
    return this.state.opened === null ? (
      this.props.children
    ) : (
      <p>Opened {this.state.opened}</p>
    );
  }
}

function renderNewPolicy() {
  return renderServerComponent(
    NewPolicyPage({ params: Promise.resolve({ org: "acme" }) }),
  );
}

/** The form for the kinds the create page offers. */
function renderForm() {
  return render(
    <Router>
      <CreatePolicyForm
        org="acme"
        offered={["guardrail", "permit"]}
        names={NAMES}
      />
    </Router>,
  );
}

describe("new policy page", () => {
  it("offers the form for the kinds the server does not deny", async () => {
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:permit.write" ? "deny" : "allow",
      ),
    );

    await renderNewPolicy();

    expect(screen.getByRole("radio", { name: /Guardrail/ })).toBeChecked();
    // The control: the kind denied is the only one withdrawn.
    expect(
      screen.queryByRole("radio", { name: /Permit/ }),
    ).not.toBeInTheDocument();
  });

  it("asks iam:policy.create and iam:permit.write on the organization, and no role link's action", async () => {
    const asked: unknown[] = [];
    server.use(
      http.post(
        `${API_URL}/v1/orgs/acme/permission-checks`,
        async ({ request }) => {
          const { checks } = (await request.json()) as {
            checks: { action: string; resource?: unknown }[];
          };
          asked.push(...checks);
          return HttpResponse.json({
            results: checks.map((check) => ({ ...check, decision: "allow" })),
          });
        },
      ),
    );

    await renderNewPolicy();

    expect(asked).toEqual(
      expect.arrayContaining([
        { action: "iam:policy.create" },
        { action: "iam:permit.write" },
      ]),
    );
    expect(asked).not.toContainEqual({ action: "iam:policy.attach" });
  });

  it("offers no role link and points to the groups, whose pages give a role (ADR-0363)", async () => {
    await renderNewPolicy();

    expect(
      screen.queryByRole("radio", { name: /Role link/ }),
    ).not.toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Open teams" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/teams",
    );
    // The control: the kinds the page writes are offered.
    expect(screen.getByRole("radio", { name: /Guardrail/ })).toBeVisible();
    expect(screen.getByRole("radio", { name: /Permit/ })).toBeVisible();
  });

  it("says a caller denied every kind cannot create a policy instead of a form", async () => {
    // The control: a caller denied nothing is offered the form.
    const allowed = await renderNewPolicy();
    expect(screen.getByLabelText("Name")).toBeInTheDocument();
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    allowed.unmount();

    server.use(answerPermissionChecks(() => "deny"));
    await renderNewPolicy();

    expect(screen.getByRole("status")).toHaveTextContent(
      "No policy lets you create policies",
    );
    expect(screen.queryByLabelText("Name")).not.toBeInTheDocument();
  });

  it("offers every kind when the check could not be asked", async () => {
    server.use(
      http.post(`${API_URL}/v1/orgs/acme/permission-checks`, () =>
        HttpResponse.error(),
      ),
    );

    await renderNewPolicy();

    expect(screen.getByRole("radio", { name: /Guardrail/ })).toBeVisible();
    expect(screen.getByRole("radio", { name: /Permit/ })).toBeVisible();
  });
});

describe("create policy form, the Cedar editor", () => {
  it("says the service's message at the editor, keeps the text, and opens the policy once the text parses", async () => {
    const user = userEvent.setup();
    renderForm();
    await user.type(screen.getByLabelText("Name"), "Broken");
    const text = await screen.findByLabelText("Cedar text");
    await user.type(text, "not cedar");

    await user.click(screen.getByRole("button", { name: "Create policy" }));

    await waitFor(() => expect(text).toHaveAttribute("aria-invalid", "true"));
    expect(text).toHaveAccessibleDescription(
      expect.stringContaining("unexpected token at line 1"),
    );
    expect(text).toHaveValue("not cedar");
    expect(screen.getByLabelText("Name")).toHaveValue("Broken");

    // The control: Cedar the service parses is stored.
    await user.clear(text);
    await user.type(text, CEDAR);
    await user.click(screen.getByRole("button", { name: "Create policy" }));
    expect(await screen.findByText(`Opened ${OPENED}`)).toBeVisible();
  });

  it("names the missing name at the name field, and opens the policy once it is named", async () => {
    const user = userEvent.setup();
    renderForm();
    await user.type(await screen.findByLabelText("Cedar text"), CEDAR);
    const name = screen.getByLabelText("Name");
    await user.type(name, "   ");

    // The browser's own `required` holds back an empty name; whitespace
    // reaches the action, which names it.
    await user.click(screen.getByRole("button", { name: "Create policy" }));

    await waitFor(() => expect(name).toHaveAttribute("aria-invalid", "true"));
    expect(name).toHaveAccessibleDescription("Name the policy.");

    // The control: a name is accepted.
    await user.type(name, "Deny all");
    await user.click(screen.getByRole("button", { name: "Create policy" }));
    expect(await screen.findByText(`Opened ${OPENED}`)).toBeVisible();
  });
});
