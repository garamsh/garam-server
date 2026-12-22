import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ThreadScroll } from "@/app/console/orgs/[org]/chat/_components/thread-scroll";

// jsdom lays nothing out, so the box's heights are given here. A box
// laid out from its end counts from 0 there down to a negative top.
const height = { all: 1000 };
beforeEach(() => {
  height.all = 1000;
  vi.spyOn(Element.prototype, "scrollHeight", "get").mockImplementation(
    () => height.all,
  );
  vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(200);
});

const thread = (latest: string, mine = false) => (
  <ThreadScroll latest={latest} mine={mine}>
    <p>{latest}</p>
  </ThreadScroll>
);

function open() {
  const view = render(thread("1"));
  const box = screen.getByRole("log", { name: "Messages" });
  return {
    box,
    readUp: (to: number) => {
      box.scrollTop = to;
      fireEvent.scroll(box);
    },
    arrive: (latest: string, mine = false) => {
      height.all += 100;
      view.rerender(thread(latest, mine));
    },
  };
}

describe("a conversation's scrolling", () => {
  it("stays at the end as more is said", () => {
    const { box, arrive } = open();
    expect(box.scrollTop).toBe(0);
    arrive("2");
    expect(box.scrollTop).toBe(0);
  });

  it("leaves somebody reading further up where they are", () => {
    const { box, readUp, arrive } = open();
    readUp(-500);
    arrive("2");
    // 300 from the top before, and 300 from it now.
    expect(box.scrollTop + height.all - 200).toBe(300);
  });

  it("returns to the end for what the reader says", () => {
    const { box, readUp, arrive } = open();
    readUp(-500);
    arrive("2", true);
    expect(box.scrollTop).toBe(0);
  });
});
