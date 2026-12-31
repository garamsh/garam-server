import { screen } from "@testing-library/react";
import { http } from "msw";
import { afterEach, describe, expect, it, vi } from "vitest";

import { dropPorts } from "@/app/console/_components/cowork/ports";
import CoworkNodePage from "@/app/console/orgs/[org]/cowork/[node]/page";
import { answerCowork, coworkPage } from "@/testing/mocks/cowork";
import { answerPermissionChecks } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", async () => ({
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  useRouter: () => ({ refresh: () => {}, push: () => {} }),
  usePathname: () => "/console/orgs/acme/cowork/p-plan",
}));

/** Opens a page of this role for one the organization lets write nothing. */
async function open(role: "edit" | "comment") {
  answerCowork([
    coworkPage({
      id: "p-plan",
      title: "Launch plan",
      access: { role, own: false },
    }),
  ]);
  server.use(
    answerPermissionChecks(() => "deny"),
    // Comments are not served here: the screen would otherwise read them,
    // and an answer after the file's last test sets state with no document.
    http.get("*/nodes/:id/comments", () => problem(404, "not_found", "no")),
  );
  await renderServerComponent(
    CoworkNodePage({
      params: Promise.resolve({ org: "acme", node: "p-plan" }),
      searchParams: Promise.resolve({}),
    }),
  );
  await screen.findByRole("textbox", { name: "Title" });
}

const title = () => screen.getByRole("textbox", { name: "Title" });

afterEach(() => dropPorts());

describe("a page's own role", () => {
  it("writes a page given to edit", async () => {
    await open("edit");

    expect(title()).toHaveAttribute("contenteditable", "true");
  });

  it("does not write a page given to comment on", async () => {
    await open("comment");

    expect(title()).not.toHaveAttribute("contenteditable", "true");
  });
});
