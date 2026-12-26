import { render } from "@testing-library/react";
import { expect, it } from "vitest";

import { MemberMark } from "@/components/member-mark";
import { BotAvatar } from "@garam/design/components/bot-avatar";
import { lookOfAnswer } from "@garam/design/lib/bot-look";

const drawn = (mark: React.ReactElement) => render(mark).container.innerHTML;

const JIN = "grn:acme/iam/bot/jin";

it("draws a bot as its GRN picks, whatever it is called", () => {
  const mark = drawn(<MemberMark kind="agent" grn={JIN} name="Jin" />);

  expect(drawn(<MemberMark kind="agent" grn={JIN} name="Renamed" />)).toBe(
    mark,
  );
  expect(mark).toBe(drawn(<BotAvatar botId={JIN} size={24} />));
  // Control: another bot of that name is another character.
  expect(
    drawn(<MemberMark kind="agent" grn="grn:acme/iam/bot/watson" name="Jin" />),
  ).not.toBe(mark);
});

it("draws a bot as its owner chose, where one was chosen", () => {
  const look = { color: "rose", head: "antenna" };
  const chosen = drawn(
    <MemberMark kind="agent" grn={JIN} name="Jin" look={look} />,
  );

  expect(chosen).toBe(
    drawn(<BotAvatar botId={JIN} look={lookOfAnswer(look, JIN)} size={24} />),
  );
  // Control: without the choice it is the character the GRN picks.
  expect(chosen).not.toBe(
    drawn(<MemberMark kind="agent" grn={JIN} name="Jin" />),
  );
});
