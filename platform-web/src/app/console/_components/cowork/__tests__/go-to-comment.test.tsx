import { renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { useGoToComment } from "@/app/console/_components/cowork/comment-env";

const pushed = vi.hoisted(() => [] as string[]);
vi.mock("next/navigation", () => ({
  useRouter: () => ({ push: (url: string) => pushed.push(url) }),
}));

beforeEach(() => void (pushed.length = 0));

function going() {
  const opened: string[] = [];
  const { result } = renderHook(() =>
    useGoToComment({ org: "acme", page: "p1" }, (c) => opened.push(c)),
  );
  return { go: result.current, opened };
}

describe("going to a conversation from a page", () => {
  it("opens one on the page itself where it is", () => {
    const { go, opened } = going();

    go("p1", "c-1");

    expect(opened).toEqual(["c-1"]);
    expect(pushed).toEqual([]);
  });

  it("goes to another page's at its address", () => {
    const { go, opened } = going();

    go("p2", "c-1");

    expect(pushed).toEqual(["/console/orgs/acme/cowork/p2?comment=c-1"]);
    expect(opened).toEqual([]);
  });
});
