import { render, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { PluginRegistries } from "@/app/console/orgs/[org]/connectors/clusters/_components/plugin-registries";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { enter } from "@/testing/enter";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

// `revalidatePath` needs a request scope the test does not run in.
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

const registries = [
  { host: "ghcr.io", set: true },
  { host: "registry.example.com:5000", set: false },
];

describe("plugin registry credentials", () => {
  it("lists each host and whether a credential is set, and offers no write to a reader", () => {
    const { container } = render(
      <PluginRegistries org="acme" registries={registries} canWrite={false} />,
    );
    const view = within(container);
    const rows = view.getAllByRole("listitem");
    expect(rows[0]).toHaveTextContent("ghcr.io");
    expect(rows[0]).toHaveTextContent("Credential set");
    expect(rows[1]).toHaveTextContent("registry.example.com:5000");
    expect(rows[1]).toHaveTextContent("Read anonymously");
    expect(view.queryByRole("button")).not.toBeInTheDocument();
    expect(view.queryByLabelText("Password or token")).not.toBeInTheDocument();
  });

  it("offers removing only a credential that is set", () => {
    const { container } = render(
      <PluginRegistries org="acme" registries={registries} canWrite={true} />,
    );
    const view = within(container);
    expect(
      view.getByRole("button", { name: "Remove the credential for ghcr.io" }),
    ).toBeInTheDocument();
    expect(
      view.queryByRole("button", {
        name: "Remove the credential for registry.example.com:5000",
      }),
    ).not.toBeInTheDocument();
  });

  it("sends the credential once, shows only its host and keeps nothing typed", async () => {
    const sent: unknown[] = [];
    server.use(
      http.put(
        `${API_URL}/v1/orgs/acme/plugin-registry-credentials/registry.example.com%3A5000`,
        async ({ request }) => {
          sent.push(await request.json());
          return HttpResponse.json(
            { host: "registry.example.com:5000", set: true },
            { status: 201 },
          );
        },
      ),
    );
    const user = userEvent.setup();
    const { container } = render(
      <PluginRegistries org="acme" registries={registries} canWrite={true} />,
    );
    const form = within(container);
    await enter(
      user,
      form.getByLabelText("Registry host"),
      "registry.example.com:5000",
    );
    await enter(user, form.getByLabelText("User name"), "robot");
    const password = form.getByLabelText("Password or token");
    expect(password).toHaveAttribute("type", "password");
    await enter(user, password, "s3cret-token");
    await user.click(form.getByRole("button", { name: "Save credential" }));

    expect(await form.findByRole("status")).toHaveTextContent(
      "The credential for registry.example.com:5000 is sealed.",
    );
    expect(sent).toEqual([{ username: "robot", password: "s3cret-token" }]);
    expect(form.getByLabelText("Password or token")).toHaveValue("");
    expect(form.getByLabelText("User name")).toHaveValue("");
    expect(container).not.toHaveTextContent("s3cret-token");
  });

  it("refuses a host that is not one and sends nothing", async () => {
    const user = userEvent.setup();
    const { container } = render(
      <PluginRegistries org="acme" registries={[]} canWrite={true} />,
    );
    const form = within(container);
    expect(form.getByText("No registry yet.")).toBeInTheDocument();
    await enter(
      user,
      form.getByLabelText("Registry host"),
      "https://ghcr.io/x",
    );
    await enter(user, form.getByLabelText("User name"), "robot");
    await enter(user, form.getByLabelText("Password or token"), "t");
    await user.click(form.getByRole("button", { name: "Save credential" }));

    expect(
      await form.findByText(/Give the registry's host, with its port/),
    ).toBeInTheDocument();
  });

  it("removes a credential and says a refusal beside the host", async () => {
    const removed: string[] = [];
    server.use(
      http.delete(
        `${API_URL}/v1/orgs/acme/plugin-registry-credentials/ghcr.io`,
        ({ request }) => {
          removed.push(new URL(request.url).pathname);
          return problem(503, "unavailable", "no key for registry credentials");
        },
      ),
    );
    const user = userEvent.setup();
    const { container } = render(
      <PluginRegistries org="acme" registries={registries} canWrite={true} />,
    );
    await user.click(
      within(container).getByRole("button", {
        name: "Remove the credential for ghcr.io",
      }),
    );
    expect(await within(container).findByRole("alert")).toBeInTheDocument();
    expect(removed).toEqual([
      "/v1/orgs/acme/plugin-registry-credentials/ghcr.io",
    ]);
  });

  it("words the section in Korean", () => {
    const { container } = render(
      <LocaleProvider locale="ko">
        <PluginRegistries org="acme" registries={registries} canWrite={true} />
      </LocaleProvider>,
    );
    const view = within(container);
    expect(view.getByText("자격 증명 있음")).toBeInTheDocument();
    expect(view.getByLabelText("비밀번호 또는 토큰")).toBeInTheDocument();
  });
});
