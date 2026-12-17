import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { CopyField } from "@/components/copy-field";
import { DataTable } from "@/components/data-table";
import { LocaleProvider } from "@/lib/messages/locale-context";

describe("shared components in Korean", () => {
  it("word a copy control in the language the provider names", () => {
    render(
      <LocaleProvider locale="ko">
        <CopyField label="Endpoint" value="https://garam.example" />
      </LocaleProvider>,
    );

    expect(
      screen.getByRole("button", { name: "endpoint 복사" }),
    ).toBeInTheDocument();
  });

  it("word a table's paging in the language the provider names", () => {
    const rows = Array.from({ length: 3 }, (_, i) => ({ id: `r${i}` }));
    render(
      <LocaleProvider locale="ko">
        <DataTable
          label="Rows"
          columns={[{ accessorKey: "id", header: "id" }]}
          data={rows}
          getRowId={(row) => row.id}
          empty={null}
          pageSize={2}
        />
      </LocaleProvider>,
    );

    expect(screen.getByText("3개 중 1–2")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "다음" })).toBeEnabled();
  });

  it("stay in English with no provider", () => {
    render(<CopyField label="Endpoint" value="https://garam.example" />);

    expect(
      screen.getByRole("button", { name: "Copy endpoint" }),
    ).toBeInTheDocument();
  });
});
