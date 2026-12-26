import { render } from "@testing-library/react";
import { expect, it } from "vitest";

import { MemberMark } from "@/components/member-mark";
import { BotAvatar } from "@garam/design/components/bot-avatar";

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
