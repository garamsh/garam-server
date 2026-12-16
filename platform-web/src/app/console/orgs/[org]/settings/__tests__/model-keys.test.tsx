import { render, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { ModelKeys } from "@/app/console/orgs/[org]/settings/_components/model-keys";
import { enter } from "@/testing/enter";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

// `revalidatePath` needs a request scope the test does not run in.
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

const claude = {
  name: "claude",
  cluster: "default",
  provider: "anthropic" as const,
  allowedModels: ["claude-sonnet-4-5"],
  limits: { requestsPerMinute: 30, tokensPerDay: 0 },
  binding: "mk-0123456789abcdef0123456789abcdef01234567",
  keyId: "k",
  createdAt: "2026-12-14T00:00:00Z",
  updatedAt: "2026-12-14T00:00:00Z",
};

describe("model keys", () => {
  it("lists a key without its value and offers no write to a reader", () => {
    const { container } = render(
      <ModelKeys org="acme" keys={[claude]} canWrite={false} />,
    );
    const view = within(container);
    expect(view.getByText("claude")).toBeInTheDocument();
    expect(view.getByText(/claude-sonnet-4-5/)).toBeInTheDocument();
    expect(view.queryByRole("button")).not.toBeInTheDocument();
    expect(view.getByText(/set a spending limit/)).toBeInTheDocument();
  });

  it("sends the key for the default cluster once and shows only its name", async () => {
    const sent: unknown[] = [];
    server.use(
      http.put(
        `${API_URL}/v1/orgs/acme/model-keys/claude`,
        async ({ request }) => {
          sent.push(await request.json());
          return HttpResponse.json(claude, { status: 201 });
        },
      ),
    );
    const user = userEvent.setup();
    const { container } = render(
      <ModelKeys org="acme" keys={[]} canWrite={true} />,
    );
    const form = within(container);
    await enter(user, form.getByLabelText("Name"), "claude");
    const value = form.getByLabelText("API key");
    expect(value).toHaveAttribute("type", "password");
    await enter(user, value, "sk-ant-secret");
    await enter(
      user,
      form.getByLabelText("Allowed models"),
      "claude-sonnet-4-5",
    );
    await user.click(form.getByRole("button", { name: "Save key" }));

    expect(await form.findByRole("status")).toHaveTextContent(
      "claude is sealed for the default cluster",
    );
    expect(sent).toEqual([
      {
        cluster: "default",
        value: "sk-ant-secret",
        provider: "anthropic",
        allowedModels: ["claude-sonnet-4-5"],
        limits: { requestsPerMinute: 0, tokensPerDay: 0 },
      },
    ]);
    expect(container).not.toHaveTextContent("sk-ant-secret");
  });
});
