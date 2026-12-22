import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { describe, expect, it } from "vitest";

import { DataTable, type ColumnDef } from "@/components/data-table";

type Row = { id: string; name: string; state: string };

const columns: ColumnDef<Row, unknown>[] = [
  { accessorKey: "name", header: "Name" },
  { accessorKey: "state", header: "State", enableSorting: false },
];

const rows: Row[] = [
  { id: "b", name: "Beta", state: "Ready" },
  { id: "a", name: "Alpha", state: "Failed" },
  { id: "c", name: "Gamma", state: "Ready" },
];

// Enough rows to be offered a search (SEARCH_FROM).
const longer: Row[] = [
  ...rows,
  { id: "d", name: "Delta", state: "Ready" },
  { id: "e", name: "Epsilon", state: "Ready" },
  { id: "f", name: "Eta", state: "Ready" },
];

function names() {
  return screen
    .getAllByRole("row")
    .slice(1)
    .map((row) => within(row).getAllByRole("cell")[0]?.textContent);
}

describe("DataTable", () => {
  it("lists the rows under a caption naming the table", () => {
    render(
      <DataTable label="Agents" columns={columns} data={rows} empty="None" />,
    );

    expect(screen.getByRole("table", { name: "Agents" })).toBeInTheDocument();
    expect(names()).toEqual(["Beta", "Alpha", "Gamma"]);
  });

  it("sorts by a sortable column and says which way", async () => {
    const user = userEvent.setup();
    render(
      <DataTable label="Agents" columns={columns} data={rows} empty="None" />,
    );

    await user.click(screen.getByRole("button", { name: "Name" }));

    expect(names()).toEqual(["Alpha", "Beta", "Gamma"]);
    expect(screen.getByRole("columnheader", { name: "Name" })).toHaveAttribute(
      "aria-sort",
      "ascending",
    );
    // Control: a column that opts out offers no sort control.
    expect(
      screen.queryByRole("button", { name: "State" }),
    ).not.toBeInTheDocument();
  });

  it("narrows the rows to a search", async () => {
    const user = userEvent.setup();
    render(
      <DataTable
        label="Agents"
        columns={columns}
        data={longer}
        empty="None"
        search={{ placeholder: "Search agents" }}
      />,
    );

    await user.type(
      screen.getByRole("searchbox", { name: "Search agents" }),
      "fail",
    );

    expect(names()).toEqual(["Alpha"]);
  });

  it("says when a search matches nothing, rather than showing the empty state", async () => {
    const user = userEvent.setup();
    render(
      <DataTable
        label="Agents"
        columns={columns}
        data={longer}
        empty="No agents yet"
        search={{ placeholder: "Search agents" }}
      />,
    );

    await user.type(
      screen.getByRole("searchbox", { name: "Search agents" }),
      "zeta",
    );

    expect(screen.getByText("Nothing matches “zeta”.")).toBeInTheDocument();
    expect(screen.queryByText("No agents yet")).not.toBeInTheDocument();
  });

  it("offers no search over a list read at a glance", () => {
    render(
      <DataTable
        label="Agents"
        columns={columns}
        data={rows}
        empty="None"
        search={{ placeholder: "Search agents" }}
      />,
    );

    expect(screen.queryByRole("searchbox")).toBeNull();
    expect(names()).toHaveLength(3);
  });

  it("shows the empty state for a list with nothing in it", () => {
    render(
      <DataTable
        label="Agents"
        columns={columns}
        data={[]}
        empty="No agents yet"
      />,
    );

    expect(screen.getByText("No agents yet")).toBeInTheDocument();
    expect(screen.queryByRole("table")).not.toBeInTheDocument();
  });

  it("pages a list longer than a page", async () => {
    const user = userEvent.setup();
    const many = Array.from({ length: 5 }, (_, index) => ({
      id: String(index),
      name: `Agent ${index + 1}`,
      state: "Ready",
    }));
    render(
      <DataTable
        label="Agents"
        columns={columns}
        data={many}
        empty="None"
        pageSize={2}
      />,
    );

    expect(names()).toEqual(["Agent 1", "Agent 2"]);
    expect(screen.getByText("1–2 of 5")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Previous" })).toBeDisabled();

    await user.click(screen.getByRole("button", { name: "Next" }));

    expect(names()).toEqual(["Agent 3", "Agent 4"]);
    expect(screen.getByText("3–4 of 5")).toBeInTheDocument();
  });

  describe("selection", () => {
    const selection = {
      name: (row: Row) => `Select ${row.name}`,
      actions: (chosen: Row[]) => (
        <output aria-label="chosen">
          {chosen.map((row) => row.name).join(",")}
        </output>
      ),
    };
    const table = (data: Row[]) => (
      <DataTable
        label="Agents"
        columns={columns}
        data={data}
        getRowId={(row) => row.id}
        empty="None"
        search={{ placeholder: "Search agents" }}
        selection={selection}
      />
    );

    it("acts on the chosen rows the search still shows, not on those it hides", async () => {
      const user = userEvent.setup();
      render(table(longer));
      await user.click(screen.getByRole("checkbox", { name: "Select Alpha" }));
      await user.click(screen.getByRole("checkbox", { name: "Select Delta" }));

      await user.type(
        screen.getByRole("searchbox", { name: "Search agents" }),
        "delt",
      );

      expect(screen.getByRole("status", { name: "chosen" })).toHaveTextContent(
        /^Delta$/,
      );
    });

    it("drops a chosen row that has left the list, and does not take it back", async () => {
      const user = userEvent.setup();
      const { rerender } = render(table(longer));
      await user.click(screen.getByRole("checkbox", { name: "Select Alpha" }));
      await user.click(screen.getByRole("checkbox", { name: "Select Beta" }));

      rerender(table(longer.filter((row) => row.id !== "a")));
      expect(screen.getByRole("status", { name: "chosen" })).toHaveTextContent(
        /^Beta$/,
      );

      rerender(table(longer));
      expect(screen.getByRole("status", { name: "chosen" })).toHaveTextContent(
        /^Beta$/,
      );
    });

    it("marks the select-all control indeterminate while only some rows are chosen", async () => {
      const user = userEvent.setup();
      render(table(longer));
      const all = screen.getAllByRole("checkbox")[0] as HTMLInputElement;
      expect(all.indeterminate).toBe(false);

      await user.click(screen.getByRole("checkbox", { name: "Select Alpha" }));

      expect(all.indeterminate).toBe(true);
      expect(all.checked).toBe(false);
    });
  });

  it("marks the row that is open", () => {
    render(
      <DataTable
        label="Agents"
        columns={columns}
        data={rows}
        empty="None"
        isOpen={(row) => row.id === "a"}
      />,
    );

    const open = screen
      .getAllByRole("row")
      .filter((row) => row.hasAttribute("data-open"));
    expect(open).toHaveLength(1);
    expect(open[0]).toHaveTextContent("Alpha");
  });

  it("keeps what a cell holds when the columns are made again", async () => {
    // A page read again hands the table new columns, whose cells are new
    // functions, while a dialog a row opened is still on screen.
    function Opener() {
      const [open, setOpen] = useState(false);
      return (
        <button type="button" onClick={() => setOpen(true)}>
          {open ? "Open" : "Closed"}
        </button>
      );
    }
    const table = () => (
      <DataTable
        label="Agents"
        columns={[{ id: "act", header: "Act", cell: () => <Opener /> }]}
        data={rows.slice(0, 1)}
        empty="None"
      />
    );
    const { rerender } = render(table());
    await userEvent.click(screen.getByRole("button", { name: "Closed" }));

    rerender(table());

    expect(screen.getByRole("button", { name: "Open" })).toBeVisible();
  });
});
