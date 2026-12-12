import { cleanup, screen, waitFor } from "@testing-library/react";
import { HttpResponse, http, type JsonBodyType } from "msw";
import { describe, expect, it, vi } from "vitest";

import DocumentPage from "@/app/console/orgs/[org]/documents/[document]/page";
import DocumentsLayout from "@/app/console/orgs/[org]/documents/layout";
import DocumentsPage from "@/app/console/orgs/[org]/documents/page";
import { useShellFolders } from "@/app/console/_components/shell-folders";
import { API_URL, answerPermissionChecks } from "@/testing/mocks/handlers";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

const language = vi.hoisted(() => ({ value: "en" as "en" | "ko" }));
vi.mock("@/lib/locale-server", () => ({
  readLocale: async () => language.value,
}));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  useRouter: () => ({ refresh: () => {} }),
  usePathname: () => "/console/orgs/acme/documents",
}));

const ALICE = "grn:root/iam/user/alice";

const summary = (id: string, title: string, format = "md") => ({
  id,
  title,
  description: "",
  format,
  access: "edit",
  author: ALICE,
  editor: ALICE,
  version: 1,
  createdAt: "2026-12-13T09:00:00Z",
  changedAt: "2026-12-13T09:00:00Z",
});

const denied = () =>
  HttpResponse.json(
    { kind: "permission_denied", message: "no" },
    { status: 403 },
  );

/** The document reads of one organization. */
function answer(
  folders: JsonBodyType | "denied",
  documents: JsonBodyType | "denied",
  seen: URL[] = [],
) {
  server.use(
    http.get(`${API_URL}/orgs/acme/document-folders`, () =>
      folders === "denied" ? denied() : HttpResponse.json(folders),
    ),
    http.get(`${API_URL}/orgs/acme/documents`, ({ request }) => {
      seen.push(new URL(request.url));
      return documents === "denied" ? denied() : HttpResponse.json(documents);
    }),
    http.get(`${API_URL}/orgs/acme/registered-bots`, () =>
      HttpResponse.json({ bots: [] }),
    ),
  );
}

const render = (query: { folder?: string; before?: string } = {}) =>
  renderServerComponent(
    DocumentsPage({
      params: Promise.resolve({ org: "acme" }),
      searchParams: Promise.resolve(query),
    }),
  );

describe("the organization's Documents", () => {
  it("tells a first visitor where to begin", async () => {
    language.value = "en";
    answer({ folders: [], top: 0 }, { documents: [] });
    await render();

    expect(
      screen.getByRole("heading", { name: /^Documents/ }),
    ).toBeInTheDocument();
    expect(
      screen.getByText("No document here yet. Start one with New document."),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "New document" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "New folder" }),
    ).toBeInTheDocument();
  });

  it("lists the documents with their format and author, and draws no folder column of its own", async () => {
    answer(
      { folders: [{ id: "f1", name: "Plans", documents: 2 }], top: 1 },
      {
        documents: [
          summary("d1", "Roadmap"),
          summary("d2", "Sketch", "canvas"),
        ],
      },
    );
    await render();

    expect(screen.getByRole("link", { name: "Roadmap" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/documents/d1",
    );
    expect(screen.getByText("Canvas")).toBeInTheDocument();
    expect(screen.getAllByText(/alice/i).length).toBeGreaterThan(0);
    expect(
      screen.queryByRole("navigation", { name: "Folders" }),
    ).not.toBeInTheDocument();
  });

  it("names the open folder and says how many it holds, not how many the page lists", async () => {
    answer(
      { folders: [{ id: "f1", name: "Plans", documents: 120 }], top: 1 },
      { documents: [summary("d1", "Roadmap")], next: "n2" },
    );
    await render({ folder: "f1" });

    expect(
      screen.getByRole("heading", { name: /^Plans\s*120$/ }),
    ).toBeInTheDocument();
  });

  it("offers Move mine here in a folder and at the top, and not on the list of all", async () => {
    answer(
      { folders: [{ id: "f1", name: "Plans", documents: 1 }], top: 1 },
      { documents: [summary("d1", "Roadmap")] },
    );
    await render({ folder: "f1" });
    expect(
      screen.getByRole("button", { name: "Move mine here" }),
    ).toBeInTheDocument();
    cleanup();

    await render({ folder: "top" });
    expect(
      screen.getByRole("button", { name: "Move mine here" }),
    ).toBeInTheDocument();
    cleanup();

    await render();
    expect(
      screen.queryByRole("button", { name: "Move mine here" }),
    ).not.toBeInTheDocument();
  });

  it("offers no Move mine here to one who may not write", async () => {
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:document.write" ? "deny" : "allow",
      ),
    );
    answer(
      { folders: [{ id: "f1", name: "Plans", documents: 1 }], top: 0 },
      { documents: [summary("d1", "Roadmap")] },
    );
    await render({ folder: "f1" });

    expect(
      screen.queryByRole("button", { name: "Move mine here" }),
    ).not.toBeInTheDocument();
  });

  it("asks the platform for the folder and the page named", async () => {
    const seen: URL[] = [];
    answer({ folders: [], top: 0 }, { documents: [], next: "n2" }, seen);
    await render({ folder: "f1", before: "n1" });

    expect(seen[0].searchParams.get("folder")).toBe("f1");
    expect(seen[0].searchParams.get("before")).toBe("n1");
    expect(
      screen.getByRole("link", { name: "Older documents" }),
    ).toHaveAttribute(
      "href",
      "/console/orgs/acme/documents?folder=f1&before=n2",
    );
    expect(
      screen.getByRole("link", { name: "Back to the latest" }),
    ).toBeInTheDocument();
  });

  it("says a refused read, not an empty list", async () => {
    answer("denied", "denied");
    await render();

    expect(screen.queryByText(/No document here yet/)).not.toBeInTheDocument();
    expect(screen.getByRole("status")).toHaveTextContent(/can't view/);
  });

  it("hides the writing actions from one who may not write", async () => {
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:document.write" ? "deny" : "allow",
      ),
    );
    answer({ folders: [], top: 0 }, { documents: [summary("d1", "Roadmap")] });
    await render();

    expect(
      screen.queryByRole("button", { name: "New document" }),
    ).not.toBeInTheDocument();
  });

  it("speaks Korean", async () => {
    language.value = "ko";
    answer({ folders: [], top: 0 }, { documents: [] });
    await render();
    language.value = "en";

    expect(screen.getByRole("heading", { name: /^문서/ })).toBeInTheDocument();
  });
});

const full = (over: Record<string, unknown> = {}) => ({
  ...summary("d1", "Roadmap"),
  content: "# Plan\n<b>raw</b>",
  canEdit: true,
  canShare: true,
  ...over,
});

const open = (document: JsonBodyType | "denied" | "missing") => {
  server.use(
    http.get(`${API_URL}/orgs/acme/documents/d1`, () =>
      document === "denied"
        ? denied()
        : document === "missing"
          ? HttpResponse.json(
              { kind: "not_found", message: "no" },
              { status: 404 },
            )
          : HttpResponse.json(document),
    ),
    http.get(`${API_URL}/orgs/acme/registered-bots`, () =>
      HttpResponse.json({ bots: [] }),
    ),
  );
  return renderServerComponent(
    DocumentPage({
      params: Promise.resolve({ org: "acme", document: "d1" }),
    }),
  );
};

describe("one document", () => {
  it("shows the text as written and offers what the caller may do", async () => {
    await open(full());

    expect(
      screen.getByRole("heading", { name: "Roadmap" }),
    ).toBeInTheDocument();
    expect(screen.getByText(/<b>raw<\/b>/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Edit" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Share" })).toBeInTheDocument();
  });

  it("says HTML is not run", async () => {
    await open(full({ format: "html" }));

    expect(
      screen.getByText("HTML is shown as text and is not run."),
    ).toBeInTheDocument();
  });

  it("offers no edit on a view-only document", async () => {
    await open(full({ canEdit: false, canShare: false, access: "view" }));

    expect(
      screen.queryByRole("button", { name: "Edit" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Share" }),
    ).not.toBeInTheDocument();
  });

  it("draws a canvas and offers no text edit", async () => {
    const content =
      'garam-canvas 1\n# {"id":"p1","name":"Main"}\n{"id":"a","type":"rectangle","x":0,"y":0,"width":40,"height":20}\n';
    await open(full({ format: "canvas", content }));

    expect(screen.getByText(/Main/)).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Edit" }),
    ).not.toBeInTheDocument();
  });

  it("is not found where the platform does not know it", async () => {
    await expect(open("missing")).rejects.toThrow("NEXT_NOT_FOUND");
  });

  it("says a refused read", async () => {
    await open("denied");

    expect(screen.getByRole("status")).toHaveTextContent(/can't view/);
  });
});

describe("the Documents layout", () => {
  function Probe() {
    const shell = useShellFolders();
    return (
      <p data-testid="probe">
        {shell
          ? shell.folders.map((f) => `${f.name}:${f.documents}`).join(",") +
            `|top:${shell.top}`
          : "none"}
      </p>
    );
  }

  it("reports the folders to the list column for every page under it", async () => {
    answer(
      { folders: [{ id: "f1", name: "Plans", documents: 2 }], top: 1 },
      {
        documents: [],
      },
    );
    await renderServerComponent(
      DocumentsLayout({
        children: <Probe />,
        params: Promise.resolve({ org: "acme" }),
      }),
    );

    await waitFor(() =>
      expect(screen.getByTestId("probe")).toHaveTextContent("Plans:2|top:1"),
    );
  });

  it("reports none where the read was refused", async () => {
    answer("denied", "denied");
    await renderServerComponent(
      DocumentsLayout({
        children: <Probe />,
        params: Promise.resolve({ org: "acme" }),
      }),
    );

    expect(screen.getByTestId("probe")).toHaveTextContent("none");
  });
});
