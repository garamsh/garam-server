import { render, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { TrustedSigners } from "@/app/console/orgs/[org]/connectors/clusters/_components/trusted-signers";
import type { TrustPolicyView } from "@/features/orgs";
import { enter } from "@/testing/enter";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

// `revalidatePath` needs a request scope the test does not run in.
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

const operators = {
  requireSignature: true,
  cosign: {
    identities: [
      {
        issuer: "https://token.actions.githubusercontent.com",
        subjectRegExp: "^https://github.com/ops/",
      },
    ],
  },
};

describe("trusted signers", () => {
  it("shows a reading cluster's policy as its operator's and offers no edit", () => {
    const view: TrustPolicyView = {
      trustPolicy: null,
      editable: false,
      instances: [
        {
          instance: "grn:garam:acme:instance:edge",
          name: "edge",
          access: "read",
          trustPolicy: operators,
        },
      ],
    };
    const { container } = render(
      <TrustedSigners org="acme" view={view} canWrite={true} />,
    );
    const page = within(container);
    expect(page.getByText("edge")).toBeInTheDocument();
    expect(page.getByText("Set by the cluster operator")).toBeInTheDocument();
    // Presence: the identity is shown inside its line with its issuer.
    expect(page.getByText(/\^https:\/\/github.com\/ops\//)).toBeInTheDocument();
    expect(page.queryByRole("button")).not.toBeInTheDocument();
    expect(page.queryByLabelText("Trusted signers")).not.toBeInTheDocument();
  });

  it("offers no edit to a reader even where a cluster lets garam write", () => {
    const view: TrustPolicyView = {
      trustPolicy: null,
      editable: true,
      instances: [
        {
          instance: "grn:garam:acme:instance:main",
          name: "main",
          access: "write",
        },
      ],
    };
    const { container } = render(
      <TrustedSigners org="acme" view={view} canWrite={false} />,
    );
    expect(within(container).queryByRole("button")).not.toBeInTheDocument();
  });

  it("sends the organization's policy where a cluster lets garam write it", async () => {
    const sent: unknown[] = [];
    server.use(
      http.put(`${API_URL}/v1/orgs/acme/trust-policy`, async ({ request }) => {
        const policy = await request.json();
        sent.push(policy);
        return HttpResponse.json({
          trustPolicy: policy,
          editable: true,
          instances: [],
        });
      }),
    );
    const view: TrustPolicyView = {
      trustPolicy: null,
      editable: true,
      instances: [
        {
          instance: "grn:garam:acme:instance:main",
          name: "main",
          access: "write",
        },
      ],
    };
    const user = userEvent.setup();
    const { container } = render(
      <TrustedSigners org="acme" view={view} canWrite={true} />,
    );
    const form = within(container);
    expect(form.getByText("Managed by garam")).toBeInTheDocument();
    await enter(
      user,
      form.getByLabelText("Trusted signers"),
      JSON.stringify(operators),
    );
    await user.click(form.getByRole("button", { name: "Save" }));

    expect(await form.findByRole("status")).toHaveTextContent("Saved.");
    expect(sent).toEqual([operators]);
  });

  it("refuses what is not a TrustPolicy spec before sending it", async () => {
    const view: TrustPolicyView = {
      trustPolicy: null,
      editable: true,
      instances: [],
    };
    const user = userEvent.setup();
    const { container } = render(
      <TrustedSigners org="acme" view={view} canWrite={true} />,
    );
    const form = within(container);
    await enter(user, form.getByLabelText("Trusted signers"), "not json");
    await user.click(form.getByRole("button", { name: "Save" }));

    // Presence: the refusal goes on to name the spec's members.
    expect(await form.findByText(/not a TrustPolicy spec/)).toBeInTheDocument();
  });
});
