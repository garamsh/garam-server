import { render, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { ModelRoutes } from "@/app/console/orgs/[org]/connectors/clusters/_components/model-routes";
import type { ModelRoute } from "@/features/orgs";
import { translator } from "@/lib/messages";

const t = translator("en");

const claude: ModelRoute = {
  name: "claude",
  instanceGrn: "grn:acme/iam/instance/i-default",
  instanceName: "prod",
  hosts: ["api.anthropic.com"],
  provider: "anthropic",
  allowedModels: ["claude-sonnet-4-5"],
  ready: { status: "True", reason: "Accepted" },
};

describe("model routes", () => {
  it("lists each route by cluster, name and state, and takes no key", () => {
    const { container } = render(
      <ModelRoutes
        t={t}
        routes={[
          claude,
          {
            ...claude,
            name: "spare",
            ready: { status: "False", reason: "KeyMissing" },
          },
          {
            ...claude,
            name: "refused",
            ready: { status: "False", reason: "Rejected" },
          },
          { ...claude, name: "new", ready: { status: "Unknown" } },
          {
            ...claude,
            name: "odd",
            ready: {
              status: "False",
              reason: "Other",
              message: "gateway down",
            },
          },
        ]}
      />,
    );
    const view = within(container);
    // The three steps are a list of their own; the routes are the rest.
    const items = view.getAllByRole("listitem").slice(3);
    expect(items).toHaveLength(5);
    expect(items[0]).toHaveTextContent(
      /claude.*prod · anthropic · claude-sonnet-4-5.*Ready/,
    );
    expect(items[1]).toHaveTextContent(
      /key this route names is not on the cluster/,
    );
    expect(items[2]).toHaveTextContent(/cluster refused this route/);
    expect(items[3]).toHaveTextContent(/has not said whether this route works/);
    expect(items[4]).toHaveTextContent(/does not work \(gateway down\)/);
    expect(view.queryByRole("textbox")).not.toBeInTheDocument();
    expect(view.queryByRole("button")).not.toBeInTheDocument();
  });

  it("says none was reported, how to register one in three lines, and where limits are set", () => {
    const { container } = render(<ModelRoutes t={t} routes={[]} />);
    const view = within(container);
    expect(view.getByText("No model route yet.")).toBeInTheDocument();
    // The three steps stand on the screen; no link leads to a design document.
    expect(view.getAllByRole("listitem")).toHaveLength(3);
    expect(view.queryByRole("link")).not.toBeInTheDocument();
    expect(
      view.getByText(/Spending limits are set on the cluster/),
    ).toBeInTheDocument();
  });
});
