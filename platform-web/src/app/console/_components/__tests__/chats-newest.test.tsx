import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { forgetOrgShells, ReportOrgShell, useMyChats } from "../org-shell";

const chats = (now: number) =>
  ({ rows: [], missed: [], read: { now } }) as unknown as NonNullable<
    Parameters<typeof ReportOrgShell>[0]["chats"]
  >;

const report = (org: string, now: number) => (
  <ReportOrgShell
    org={org}
    name={org}
    user={null}
    role={null}
    hidden={[]}
    chats={chats(now)}
  />
);

function Drawn({ org }: { org: string | null }) {
  return <p>{`read at ${useMyChats(org)?.read.now}`}</p>;
}

afterEach(() => {
  cleanup();
  forgetOrgShells();
});

describe("the chats of every organization", () => {
  it("are the newest read, not the one reported last", async () => {
    render(
      <>
        {report("acme", 2)}
        {report("globex", 1)}
        <Drawn org={null} />
      </>,
    );
    expect(await screen.findByText("read at 2")).toBeInTheDocument();
  });

  it("are the newest read over an organization's earlier report", async () => {
    render(
      <>
        {report("acme", 1)}
        {report("globex", 2)}
        <Drawn org="acme" />
      </>,
    );
    expect(await screen.findByText("read at 2")).toBeInTheDocument();
  });
});
