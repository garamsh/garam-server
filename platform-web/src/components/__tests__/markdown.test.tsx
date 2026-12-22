import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { Markdown, plainText } from "@/components/markdown";
import { LocaleProvider } from "@/lib/messages/locale-context";

function draw(text: string, chip?: Parameters<typeof Markdown>[0]["chip"]) {
  return render(
    <LocaleProvider locale="en">
      <Markdown text={text} chip={chip} />
    </LocaleProvider>,
  );
}

describe("Markdown", () => {
  it("draws headings, emphasis and tables rather than their marks", () => {
    const { container } = draw(
      "# Goals\r\n\r\nShip **soon**.\r\n\r\n| Who | When |\r\n|---|---|\r\n| Ada | Monday |\r\n",
    );

    expect(
      screen.getByRole("heading", { level: 1, name: "Goals" }),
    ).toBeVisible();
    expect(screen.getByText("soon").closest("strong")).not.toBeNull();
    expect(screen.getByRole("columnheader", { name: "Who" })).toBeVisible();
    expect(screen.getByRole("cell", { name: "Monday" })).toBeVisible();
    expect(container.textContent).not.toMatch(/[#|*]|---/);
  });

  it("puts a task's box on its text's line, with no bullet", () => {
    draw("- [x] Book the room\n- [ ] Send the agenda\n");

    const list = screen.getByRole("list");
    expect(list).not.toHaveClass("list-disc");
    const done = screen.getByRole("checkbox", { name: "Book the room" });
    expect(done).toBeChecked();
    expect(
      within(done.closest("li")!).getByText("Book the room"),
    ).toBeVisible();
    expect(
      screen.getByRole("checkbox", { name: "Send the agenda" }),
    ).not.toBeChecked();
  });

  it("shows HTML as text and links only web and mail addresses", () => {
    const { container } = draw(
      "<b>bold</b> [site](https://garam.sh) [run](javascript:alert(1))",
    );

    expect(container.querySelector("b")).toBeNull();
    expect(container.textContent).toContain("<b>");
    expect(screen.getByRole("link", { name: "site" })).toHaveAttribute(
      "href",
      "https://garam.sh",
    );
    expect(screen.queryByRole("link", { name: "run" })).toBeNull();
  });

  it("hands a node or person link to the chip", () => {
    draw(
      "See [Plan](node:n-plan) with [@Ada](person:grn-ada).",
      (reference) => (
        <mark>{`${reference.kind}:${reference.id}:${reference.name}`}</mark>
      ),
    );

    expect(screen.getByText("node:n-plan:Plan")).toBeVisible();
    expect(screen.getByText("person:grn-ada:Ada")).toBeVisible();
  });
});

describe("plainText", () => {
  it("gives a message's words on one line, without its marks", () => {
    expect(
      plainText("# Done\n\n**Three** `files`\n\n- one\n- [two](https://a.b)"),
    ).toBe("Done Three files one two");
  });
});
