import type { Page } from "@garam/design/cowork/port/model.ts";
import { describe, expect, it } from "vitest";

import { withoutTasks } from "../without-tasks";

const page = (id: string, parent: string | null, assignee?: string) =>
  ({
    id,
    parent,
    values: assignee ? { assignee } : {},
  }) as unknown as Page;

describe("the pages a tree offers", () => {
  it("leaves out a task and everything under it", () => {
    const pages = {
      plain: page("plain", null),
      task: page("task", "plain", "grn:root/iam/user/alice"),
      under: page("under", "task"),
    };
    expect(Object.keys(withoutTasks(pages))).toEqual(["plain"]);
  });
});
