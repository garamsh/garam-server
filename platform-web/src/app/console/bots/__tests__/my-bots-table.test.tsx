import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test } from "vitest";

import { MyBotsTable } from "../_components/my-bots-table";

afterEach(cleanup);

const createdAt = "2026-12-01T00:00:00Z";

const cells = (name: string) =>
  Array.from(screen.getByText(name).closest("tr")!.cells).map(
    (cell) => cell.textContent,
  );

test("a bot of one's own says how it is and which PC it is of", () => {
  render(
    <MyBotsTable
      bots={[
        {
          grn: "grn:root/iam/bot/1",
          name: "loa",
          createdAt,
          status: "online",
          pcName: "desk",
        },
        {
          grn: "grn:root/iam/bot/2",
          name: "rex",
          createdAt,
          status: "online",
          switchedOffAt: createdAt,
        },
      ]}
    />,
  );
  expect(cells("loa")).toEqual(["loa", "Online", "desk"]);
  expect(cells("rex")).toEqual(["rex", "Switched off", "My PC"]);
});
