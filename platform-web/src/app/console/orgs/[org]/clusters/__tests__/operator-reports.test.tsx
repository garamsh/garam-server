import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import OperatorPage from "@/app/console/orgs/[org]/clusters/[operator]/page";
import OperatorsPage from "@/app/console/orgs/[org]/clusters/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { CONTROL_UNAVAILABLE } from "@/lib/control-refusal-copy";
import { en } from "@/lib/messages/en";
import {
  API_URL,
  answerPermissionChecks,
  fieldOne,
} from "@/testing/mocks/handlers";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  usePathname: () => "/console/orgs/acme/clusters/field-one",
  useRouter: () => ({ refresh: () => {} }),
}));

// The authority is minted by a Server Action; what the pages do with
// the control service's answer is the subject here.
vi.mock(import("@/features/orgs/actions"), async (original) => ({
  ...(await original()),
  mintOperationAuthority: async () => ({
    status: "ok" as const,
    authority: "test-authority",
  }),
}));

const DIGEST = `sha256:${"ab".repeat(32)}`;

/** A control service as Acme registered it, and the grant it holds. */
type Service = {
  identifier: string;
  name: string;
  endpoint: string;
  operations: string[];
  controllers: string[];
  answer: () => Response | Promise<Response>;
};

const fieldTwo = {
  ...fieldOne,
  grn: "grn:acme/iam/operator/field-two",
  name: "Field cluster two",
};
const fieldThree = {
  ...fieldOne,
  grn: "grn:acme/iam/operator/field-three",
  name: "Field cluster three",
};

function service(
  overrides: Partial<Service> & { answer: Service["answer"] },
): Service {
  return {
    identifier: "hosted",
    name: "Hosted control",
    endpoint: "https://control.example.test/garam",
    operations: ["iam:operator.read"],
    controllers: [fieldOne.grn],
    ...overrides,
  };
}

/**
 * Acme holding `controllers` beside `services`, each with its grant and
 * its control service answering the reports read; answers what each
 * service was asked, counted by identifier.
 */
function acme(services: Service[], controllers: object[] = [fieldOne]) {
  const asked: Record<string, number> = {};
  server.use(
    http.get(`${API_URL}/v1/orgs/acme/operators`, () =>
      HttpResponse.json([
        ...controllers,
        ...services.map((s) => ({
          ...fieldOne,
          grn: `grn:acme/iam/operator/${s.identifier}`,
          name: s.name,
          controlEndpoint: s.endpoint,
        })),
      ]),
    ),
    http.get(`${API_URL}/v1/orgs/acme/operators/field-one/delegation`, () =>
      problem(404, "not_found", "none"),
    ),
    ...services.flatMap((s) => [
      http.get(
        `${API_URL}/v1/orgs/acme/operators/${s.identifier}/delegation`,
        () =>
          HttpResponse.json({
            grantId: `g-${s.identifier}`,
            operatorGrn: `grn:acme/iam/operator/${s.identifier}`,
            controllers: s.controllers,
            operations: s.operations,
            expiresAt: "2099-01-01T00:00:00Z",
            grantedBy: "grn:root/iam/user/alice",
            grantedAt: "2026-10-14T00:00:00Z",
          }),
      ),
      http.get(`${s.endpoint}/v1/orgs/acme/operators`, () => {
        asked[s.identifier] = (asked[s.identifier] ?? 0) + 1;
        return s.answer();
      }),
    ]),
  );
  return asked;
}

function answering(...operators: object[]) {
  return () => HttpResponse.json({ operators });
}

/** A report from `grn`: two images, one with a digest. */
function reportFrom(grn: string, overrides: object = {}) {
  return {
    grn,
    images: [
      {
        name: "manager",
        ref: "ghcr.io/garamsh/operator:v0.4.0",
        digest: DIGEST,
      },
      { name: "agent", ref: "ghcr.io/garamsh/gagent:v1.2.0" },
    ],
    reportedAt: "2026-10-14T08:00:00Z",
    lastContactAt: "2026-10-15T09:30:00Z",
    ...overrides,
  };
}

function renderOperator() {
  return renderServerComponent(
    OperatorPage({
      params: Promise.resolve({ org: "acme", operator: "field-one" }),
      searchParams: Promise.resolve({}),
    }),
    { wrapper: TooltipProvider },
  );
}

function renderList() {
  return renderServerComponent(
    OperatorsPage({
      params: Promise.resolve({ org: "acme" }),
      searchParams: Promise.resolve({}),
    }),
    { wrapper: TooltipProvider },
  );
}

function deciding(decision: "deny" | "unknown") {
  server.use(
    answerPermissionChecks((action) =>
      action === "iam:operator.read" ? decision : "allow",
    ),
  );
}

/** The value a fact of the overview's description list holds. */
function fact(term: string) {
  const dt = screen.getByText(term, { selector: "dt" });
  return dt.nextElementSibling as HTMLElement;
}

/** The status cell of the clusters row naming `operator`. */
function status(operator: string) {
  const table = screen.getByRole("table", { name: "Clusters" });
  const headers = within(table)
    .getAllByRole("columnheader")
    .map((header) => header.textContent);
  const row = within(table)
    .getAllByRole("row")
    .find((r) => within(r).queryByRole("link", { name: operator }));
  if (row === undefined) throw new Error(`no row for ${operator}`);
  return within(row).getAllByRole("cell")[headers.indexOf("Status")]!;
}

/** The time `operator`'s row says it last made contact. */
function contactOf(operator: string) {
  return within(status(operator)).getByRole("time").getAttribute("datetime");
}

describe("an operator's page: its reported images and last contact", () => {
  it("shows each image by name and reference, its digest shortened and copied whole, when they were reported, and the last contact", async () => {
    acme([service({ answer: answering(reportFrom(fieldOne.grn)) })]);
    const user = userEvent.setup();

    const { container } = await renderOperator();

    const images = fact("Images");
    expect(
      await within(images).findByText("ghcr.io/garamsh/operator:v0.4.0"),
    ).toBeInTheDocument();
    expect(images).toHaveTextContent("ghcr.io/garamsh/gagent:v1.2.0");
    expect(images).toHaveTextContent(`sha256:${"ab".repeat(6)}…`);
    expect(images).not.toHaveTextContent(DIGEST);
    // Only the image that gave a digest shows one.
    expect(
      within(images).getAllByRole("button", { name: /digest$/ }),
    ).toHaveLength(1);
    await user.click(
      within(images).getByRole("button", {
        name: "Copy the manager image's digest",
      }),
    );
    expect(await navigator.clipboard.readText()).toBe(DIGEST);
    await user.click(
      within(images).getByRole("button", {
        name: "Copy the agent image's reference",
      }),
    );
    expect(await navigator.clipboard.readText()).toBe(
      "ghcr.io/garamsh/gagent:v1.2.0",
    );
    // Presence: the word is followed by the time it names.
    const when = within(images).getByText(/^Reported/);
    expect(within(when).getByRole("time")).toHaveAttribute(
      "datetime",
      "2026-10-14T08:00:00.000Z",
    );
    expect(within(fact("Last contact")).getByRole("time")).toHaveAttribute(
      "datetime",
      "2026-10-15T09:30:00.000Z",
    );
    expect(container.textContent).not.toMatch(/\d{4}-\d{2}-\d{2}T/);
    expect(container.textContent).not.toContain("grn:");
  });

  it("says when the images were reported only where the report says", async () => {
    // The control is the test above, whose report carries the time.
    acme([
      service({
        answer: answering(reportFrom(fieldOne.grn, { reportedAt: undefined })),
      }),
    ]);

    await renderOperator();

    const images = fact("Images");
    expect(
      await within(images).findByText("ghcr.io/garamsh/gagent:v1.2.0"),
    ).toBeInTheDocument();
    expect(within(images).queryByText(/^Reported/)).not.toBeInTheDocument();
  });

  it("says checking while the read is out, and the report once it answers", async () => {
    let release: () => void = () => {};
    const held = new Promise<void>((resolve) => {
      release = resolve;
    });
    acme([
      service({
        answer: async () => {
          await held;
          return HttpResponse.json({ operators: [reportFrom(fieldOne.grn)] });
        },
      }),
    ]);

    await renderOperator();

    expect(
      await within(fact("Images")).findByText("Checking…"),
    ).toBeInTheDocument();
    expect(fact("Last contact")).toHaveTextContent("Checking…");
    // The control: the same read, answered, shows the report.
    release();
    expect(
      await within(fact("Images")).findByText("ghcr.io/garamsh/gagent:v1.2.0"),
    ).toBeInTheDocument();
  });

  it("says not reported, never an empty list, where the service that serves it holds no report or no image", async () => {
    acme([service({ answer: answering() })]);
    const absent = await renderOperator();
    expect(
      await within(fact("Images")).findByText("Not reported"),
    ).toBeInTheDocument();
    expect(fact("Last contact")).toHaveTextContent("No contact recorded");
    absent.unmount();

    acme([
      service({
        answer: answering({
          grn: fieldOne.grn,
          images: [],
          lastContactAt: "2026-10-15T09:30:00Z",
        }),
      }),
    ]);
    await renderOperator();
    expect(
      await within(fact("Images")).findByText("Not reported"),
    ).toBeInTheDocument();
    expect(within(fact("Last contact")).getByRole("time")).toBeInTheDocument();
    expect(within(fact("Images")).queryByRole("list")).not.toBeInTheDocument();
  });

  it("says not checked, in the console's words, where the control service refuses the read", async () => {
    acme([
      service({
        answer: () =>
          HttpResponse.json(
            { message: "iam:operator.read is not delegated to you" },
            { status: 403 },
          ),
      }),
    ]);

    const { container } = await renderOperator();

    expect(
      await screen.findByText(
        "The control service refused this for you: garam no longer authorizes it, or the operator's delegation no longer covers it. Reload the page to see what you can do now.",
      ),
    ).toBeInTheDocument();
    expect(fact("Images")).toHaveTextContent("Not checked");
    expect(fact("Last contact")).toHaveTextContent("Not checked");
    expect(container.textContent).not.toContain("not delegated to you");
  });

  it("says not checked, and why, where no grant carries iam:operator.read, and asks no control service", async () => {
    const asked = acme([
      service({
        operations: ["iam:bot-template.read"],
        answer: answering(reportFrom(fieldOne.grn)),
      }),
    ]);

    await renderOperator();

    expect(
      screen.getByText(
        "Hosted control's delegation does not include “Read operator status”.",
      ),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "Open the cluster" }),
    ).toHaveAttribute("href", "/console/orgs/acme/clusters/hosted");
    expect(fact("Images")).toHaveTextContent("Not checked");
    expect(asked).toEqual({});
  });

  it("says not checked, and why, where garam does not answer for the operators that host a control service", async () => {
    acme([service({ answer: answering(reportFrom(fieldOne.grn)) })]);
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/operators`, () => HttpResponse.error()),
    );

    await renderOperator();

    expect(
      screen.getByText(
        "garam did not answer for this organization's operators, so no control service is reachable from here.",
      ),
    ).toBeInTheDocument();
    expect(fact("Images")).toHaveTextContent("Not checked");
    expect(fact("Last contact")).toHaveTextContent("Not checked");
  });

  it("leaves the facts out and asks nothing only where the server denies iam:operator.read, and shows them where it cannot say", async () => {
    const asked = acme([
      service({ answer: answering(reportFrom(fieldOne.grn)) }),
    ]);
    deciding("deny");
    const denied = await renderOperator();
    expect(
      screen.queryByText("Images", { selector: "dt" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByText("Last contact", { selector: "dt" }),
    ).not.toBeInTheDocument();
    // The control: the rest of the overview is there.
    expect(fact("Description")).toHaveTextContent("Runs the batch agents.");
    expect(asked).toEqual({});
    denied.unmount();

    deciding("unknown");
    await renderOperator();
    expect(
      await within(fact("Images")).findByText("ghcr.io/garamsh/gagent:v1.2.0"),
    ).toBeInTheDocument();
    expect(asked).toEqual({ hosted: 1 });
  });
});

describe("the clusters list: each cluster's last contact", () => {
  it("asks every service whose grant carries iam:operator.read and shows each cluster's contact from the service that serves it", async () => {
    const asked = acme(
      [
        service({ answer: answering(reportFrom(fieldOne.grn)) }),
        service({
          identifier: "hosted-two",
          name: "Second control",
          endpoint: "https://second.example.test",
          controllers: [fieldTwo.grn],
          answer: answering(
            reportFrom(fieldTwo.grn, {
              lastContactAt: "2026-10-12T00:00:00Z",
            }),
          ),
        }),
      ],
      [fieldOne, fieldTwo],
    );

    await renderList();

    await vi.waitFor(() =>
      expect(contactOf("Field cluster two")).toBe("2026-10-12T00:00:00.000Z"),
    );
    expect(contactOf("Field cluster one")).toBe("2026-10-15T09:30:00.000Z");
    expect(asked).toEqual({ hosted: 1, "hosted-two": 1 });
  });

  it("says no contact for a cluster none was read of, and a control service as itself", async () => {
    acme(
      [
        service({
          controllers: [fieldOne.grn, fieldTwo.grn],
          answer: answering(reportFrom(fieldOne.grn)),
        }),
        service({
          identifier: "hosted-two",
          name: "Second control",
          endpoint: "https://second.example.test",
          controllers: [fieldThree.grn],
          answer: () => new HttpResponse(null, { status: 503 }),
        }),
      ],
      [fieldOne, fieldTwo, fieldThree],
    );

    await renderList();

    // The control: the cluster the answering service reported on.
    await vi.waitFor(() =>
      expect(contactOf("Field cluster one")).toBe("2026-10-15T09:30:00.000Z"),
    );
    // Neither was heard from, and neither has a control service naming
    // it; the one whose service did not answer claims nothing.
    expect(status("Field cluster two")).toHaveTextContent("Not connected");
    expect(status("Field cluster three")).toHaveTextContent("Not checked");
    expect(status("Hosted control")).toHaveTextContent("Control service");
    expect(
      screen.getByText(
        "Second control's control service did not answer, so what it reports of the operators it serves was not checked.",
      ),
    ).toBeInTheDocument();
    expect(screen.queryByText(en[CONTROL_UNAVAILABLE])).not.toBeInTheDocument();
  });

  it("says a connected cluster with no recorded contact has no report yet", async () => {
    acme([service({ answer: answering() })]);
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/operators`, () =>
        HttpResponse.json([
          fieldOne,
          {
            ...fieldOne,
            grn: "grn:acme/iam/operator/hosted",
            name: "Hosted control",
            controlEndpoint: "https://control.example.test/garam",
            manager: fieldOne.grn,
          },
        ]),
      ),
    );

    await renderList();

    await vi.waitFor(() =>
      expect(status("Field cluster one")).toHaveTextContent(
        "No report yet· no contact is recorded",
      ),
    );
  });

  it("keeps the report heard from later where two services hold one", async () => {
    acme([
      service({
        answer: answering(
          reportFrom(fieldOne.grn, {
            lastContactAt: "2026-10-01T00:00:00Z",
          }),
        ),
      }),
      service({
        identifier: "hosted-two",
        name: "Second control",
        endpoint: "https://second.example.test",
        answer: answering(reportFrom(fieldOne.grn)),
      }),
    ]);

    await renderList();

    await vi.waitFor(() =>
      expect(contactOf("Field cluster one")).toBe("2026-10-15T09:30:00.000Z"),
    );
  });

  it("with no control service registered, shows no notice and says each cluster is not connected", async () => {
    acme([]);

    await renderList();

    expect(status("Field cluster one")).toHaveTextContent(
      "Not connected· its control service has not connected yet",
    );
    expect(
      screen.queryByText("The control service can't be used here"),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: "Open clusters" }),
    ).not.toBeInTheDocument();
  });

  it("asks no service where every operator is a control service, and asks once there is a controller", async () => {
    const asked = acme([service({ controllers: [], answer: answering() })], []);
    const alone = await renderList();
    expect(status("Hosted control")).toHaveTextContent("Control service");
    expect(asked).toEqual({});
    alone.unmount();

    // The control: the same service, with a controller to report on.
    const again = acme([service({ answer: answering() })]);
    await renderList();
    await vi.waitFor(() =>
      expect(status("Field cluster one")).toHaveTextContent("Not connected"),
    );
    expect(again).toEqual({ hosted: 1 });
  });

  it("shows no contact and asks nothing only where the server denies iam:operator.read", async () => {
    const asked = acme([
      service({ answer: answering(reportFrom(fieldOne.grn)) }),
    ]);
    deciding("deny");
    const denied = await renderList();
    expect(status("Field cluster one")).toHaveTextContent("Not connected");
    expect(asked).toEqual({});
    denied.unmount();

    deciding("unknown");
    await renderList();
    await vi.waitFor(() =>
      expect(contactOf("Field cluster one")).toBe("2026-10-15T09:30:00.000Z"),
    );
  });
});
