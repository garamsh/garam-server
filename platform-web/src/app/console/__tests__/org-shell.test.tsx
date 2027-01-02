import { act, render, screen } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { afterEach, describe, expect, it, vi } from "vitest";

import { OrgShellRead } from "@/app/console/_components/org-shell-read";
import {
  useOrgShell,
  forgetOrgShells,
} from "@/app/console/_components/org-shell";
import { useOrgRole } from "@/app/console/_components/org-role";
import {
  API_URL,
  acme,
  aliceMembership,
  answerPermissionChecks,
} from "@/testing/mocks/handlers";
import { en } from "@/lib/messages/en";
import { server } from "@/testing/setup";

const route = vi.hoisted(() => ({ pathname: "/console/orgs/acme" }));

// Thrown in the shape Next.js gives each, digest included, which is
// what tells a redirect apart from a not-found.
// Each test reads the shell of the same organization anew.
afterEach(forgetOrgShells);

vi.mock("next/navigation", () => ({
  useSearchParams: () => new URLSearchParams(),
  usePathname: () => route.pathname,
  notFound: () => {
    throw Object.assign(new Error("NEXT_HTTP_ERROR_FALLBACK;404"), {
      digest: "NEXT_HTTP_ERROR_FALLBACK;404",
    });
  },
  redirect: (url: string) => {
    throw Object.assign(new Error("NEXT_REDIRECT"), {
      digest: `NEXT_REDIRECT;replace;${url};307;`,
    });
  },
}));

function RoleProbe() {
  const role = useOrgRole();
  return <p>{role ? en[`shared.role.${role}`] : "No role"}</p>;
}

function ShellProbe() {
  const shell = useOrgShell("acme");
  return (
    <>
      <p>Name: {shell?.name ?? "none"}</p>
      <p>Hidden: {shell?.hidden.join(", ") || "none"}</p>
    </>
  );
}

async function renderRead(pathname = "/console/orgs/acme") {
  route.pathname = pathname;
  const report = await OrgShellRead({ org: Promise.resolve("acme") });
  await act(async () => {
    render(
      <>
        {report}
        <RoleProbe />
        <ShellProbe />
      </>,
    );
  });
}

describe("the caller's role in an organization", () => {
  it("is read from the members list and handed to the shell", async () => {
    await renderRead();

    expect(
      screen.getByText(en[`shared.role.${aliceMembership.role}`]),
    ).toBeInTheDocument();
  });

  it("is not claimed for another organization's pages", async () => {
    // The report names acme; the shell is on globex.
    await renderRead("/console/orgs/globex");

    expect(screen.getByText("No role")).toBeInTheDocument();
  });

  it("is left out when the members list is refused", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/members`, () =>
        HttpResponse.json({ message: "forbidden" }, { status: 403 }),
      ),
    );

    await renderRead();

    expect(screen.getByText("No role")).toBeInTheDocument();
  });

  it("is left out when the API does not answer", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/members`, () => HttpResponse.error()),
    );

    await renderRead();

    expect(screen.getByText("No role")).toBeInTheDocument();
  });

  it("is left out when the caller is not among the members", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/members`, () =>
        HttpResponse.json([
          { ...aliceMembership, userGrn: "grn:root/iam/user/bob" },
        ]),
      ),
    );

    await renderRead();

    expect(screen.getByText("No role")).toBeInTheDocument();
  });

  it("is left out, not a failed page, when the members read errors", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/members`, () =>
        HttpResponse.json({ message: "internal" }, { status: 500 }),
      ),
    );

    await renderRead();

    expect(screen.getByText("No role")).toBeInTheDocument();
  });

  it("is left out, not a not-found page, when the members read is 404", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/members`, () =>
        HttpResponse.json({ message: "not found" }, { status: 404 }),
      ),
    );

    await renderRead();

    expect(screen.getByText("No role")).toBeInTheDocument();
  });

  it("lets the redirect to sign-in through when the session has ended", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/members`, () =>
        HttpResponse.json({ message: "unauthenticated" }, { status: 401 }),
      ),
    );

    // Control for the two above: the one failure that is not the read's
    // own still reaches Next.js.
    await expect(
      OrgShellRead({ org: Promise.resolve("acme") }),
    ).rejects.toMatchObject({
      digest: expect.stringMatching(/^NEXT_REDIRECT;/),
    });
  });
});

describe("the organization's name", () => {
  it("is read from the caller's organizations and handed to the shell", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs`, () =>
        HttpResponse.json({ organizations: [{ ...acme, name: "Acme Inc" }] }),
      ),
    );

    await renderRead();

    expect(screen.getByText("Name: Acme Inc")).toBeInTheDocument();
  });

  it("is left out when that list errors", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs`, () =>
        HttpResponse.json({ message: "internal" }, { status: 500 }),
      ),
    );

    await renderRead();

    expect(screen.getByText("Name: none")).toBeInTheDocument();
  });
});

describe("the sections the shell leaves out", () => {
  it("are those whose read the server denies, asked in one check", async () => {
    let requests = 0;
    server.use(
      // Counts and falls through to the answer below it.
      http.post(`${API_URL}/v1/orgs/acme/permission-checks`, () => {
        requests += 1;
      }),
      answerPermissionChecks((action) =>
        action === "iam:policy.read" || action === "iam:audit.read"
          ? "deny"
          : "allow",
      ),
    );

    await renderRead();

    expect(screen.getByText("Hidden: permissions, audit")).toBeInTheDocument();
    expect(requests).toBe(1);
  });

  it("keeps a section while one of its reads is allowed", async () => {
    // Places reads operators, agents and apps.
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:operator.read" ? "deny" : "allow",
      ),
    );

    await renderRead();

    expect(screen.getByText("Hidden: none")).toBeInTheDocument();
  });

  it("are none when the check is not answered", async () => {
    server.use(
      http.post(`${API_URL}/v1/orgs/acme/permission-checks`, () =>
        HttpResponse.error(),
      ),
    );

    await renderRead();

    expect(screen.getByText("Hidden: none")).toBeInTheDocument();
  });
});

describe("what the shell reads", () => {
  it("is the organizations, the role, one permission check and no object list", async () => {
    const asked: string[] = [];
    server.events.on("request:start", ({ request }) => {
      asked.push(`${request.method} ${new URL(request.url).pathname}`);
    });

    await renderRead();

    expect([...asked].sort()).toEqual([
      "GET /v1/me",
      "GET /v1/orgs",
      "GET /v1/orgs/acme/members",
      "POST /v1/orgs/acme/permission-checks",
    ]);
  });
});
