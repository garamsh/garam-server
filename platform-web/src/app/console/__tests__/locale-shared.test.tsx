import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

import { ActionDialog } from "@/app/console/_components/action-dialog";
import { RefusedRead } from "@/app/console/_components/refused-read";
import { TypedConfirm } from "@/app/console/_components/typed-confirm";
import { CopyId } from "@/components/copy-id";
import { SecretReveal } from "@/components/secret-reveal";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { Button } from "@garam/design/ui/button";

type State = { status: "idle" } | { status: "error"; message: string };

describe("TypedConfirm", () => {
  it("puts the phrase inside the sentence of each language", () => {
    const { rerender } = render(
      <TypedConfirm phrase="acme" onMatch={() => {}} />,
    );
    expect(screen.getByText(/^Type/)).toHaveTextContent("Type acme to confirm");

    rerender(
      <LocaleProvider locale="ko">
        <TypedConfirm phrase="acme" onMatch={() => {}} />
      </LocaleProvider>,
    );
    expect(screen.getByText(/확인하려면/)).toHaveTextContent(
      "확인하려면 acme을(를) 입력하세요",
    );
  });

  it("keeps no control character in its source", () => {
    const source = readFileSync(
      "src/app/console/_components/typed-confirm.tsx",
      "utf8",
    );

    expect(source).not.toContain("\u0000");
  });
});

describe("shared components in Korean", () => {
  it("words an action dialog's cancel button and unsent notice", async () => {
    const user = userEvent.setup();
    render(
      <LocaleProvider locale="ko">
        <ActionDialog<State>
          trigger={<Button>열기</Button>}
          title="제목"
          description={<p>설명</p>}
          action={() => Promise.reject(new Error("An unexpected response."))}
          initialState={{ status: "idle" }}
          fields={{}}
          confirmLabel="실행"
          pendingLabel="실행 중…"
          done={() => false}
        />
      </LocaleProvider>,
    );

    await user.click(screen.getByRole("button", { name: "열기" }));
    expect(screen.getByRole("button", { name: "취소" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "실행" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "garam이 응답하지 않아",
    );
  });

  it("words a refused read and a copied identifier", () => {
    render(
      <LocaleProvider locale="ko">
        <RefusedRead subject="그룹" />
        <CopyId label="acme" value="grn:acme" />
      </LocaleProvider>,
    );

    expect(screen.getByText("그룹을(를) 볼 수 없습니다")).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "acme의 식별자 복사: grn:acme" }),
    ).toBeInTheDocument();
  });

  it("words a secret's controls", () => {
    render(
      <LocaleProvider locale="ko">
        <SecretReveal
          open
          title="키"
          description="한 번만 표시됩니다"
          secret="s3cret"
          noun="키"
          onDone={() => {}}
        />
      </LocaleProvider>,
    );

    expect(screen.getByRole("button", { name: "복사" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "완료" })).toBeDisabled();
  });
});
