import { render } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { KeepThread } from "@/app/console/orgs/[org]/chat/_components/keep-thread";

describe("KeepThread", () => {
  it("shows a partial redraw for a newer message alone", () => {
    const view = render(
      <KeepThread drawn="whole" view="" latest="1">
        first
      </KeepThread>,
    );
    view.rerender(
      <KeepThread drawn="partial" view="" latest="1">
        nameless
      </KeepThread>,
    );
    expect(view.container).toHaveTextContent("first");

    view.rerender(
      <KeepThread drawn="partial" view="" latest="2">
        nameless, newer
      </KeepThread>,
    );
    expect(view.container).toHaveTextContent("nameless, newer");
  });

  it("says that another page of the conversation was not read", () => {
    const view = render(
      <KeepThread drawn="whole" view="" latest="2">
        the latest
      </KeepThread>,
    );
    view.rerender(
      <KeepThread drawn="failed" view="41" latest="">
        cannot reach
      </KeepThread>,
    );
    expect(view.container).toHaveTextContent("cannot reach");

    // Back on the page that is held, which an outage does not take.
    view.rerender(
      <KeepThread drawn="failed" view="" latest="">
        cannot reach
      </KeepThread>,
    );
    expect(view.container).toHaveTextContent("the latest");
  });
});
