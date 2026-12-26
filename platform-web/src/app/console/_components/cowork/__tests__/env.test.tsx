import { CoworkProvider, PersonChip } from "@garam/design/cowork/env/env.tsx";
import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { useCoworkEnv } from "@/app/console/_components/cowork/env";
import type { CoworkPerson } from "@/features/orgs";
import { coworkEn as en } from "@/lib/messages/cowork.en";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { peopleEn as people } from "@/lib/messages/people.en";

const BOB = "grn:root/iam/user/bob";
const LEFT = "grn:root/iam/user/u-left";
const BOT = "grn:root/iam/bot/decl-1";
const NONE: never[] = [];
const MEMBERS: CoworkPerson[] = [
  { id: BOB, name: "Bob", bot: false, you: true, owner: false },
];

function Named({
  id,
  people,
  extra,
}: {
  id: string;
  people: CoworkPerson[];
  extra?: { everyMember: boolean };
}) {
  return (
    <CoworkProvider env={useCoworkEnv(people, NONE, undefined, extra)}>
      <PersonChip id={id} />
    </CoworkProvider>
  );
}

const draw = (props: Parameters<typeof Named>[0]) =>
  render(
    <LocaleProvider locale="en">
      <Named {...props} />
    </LocaleProvider>,
  );

describe("the names on a page of Cowork", () => {
  it("names a member", () => {
    draw({ id: BOB, people: MEMBERS });
    expect(screen.getByText("Bob")).toBeInTheDocument();
  });

  it("says a person who left as that", () => {
    draw({ id: LEFT, people: MEMBERS });
    expect(screen.getByText(en["cowork.w.formerMember"])).toBeInTheDocument();
    expect(screen.queryByText(LEFT)).toBeNull();
  });

  it("names a bot that is named and never offered", () => {
    const bot = { id: BOT, name: "Loa", bot: true, you: false, owner: false };
    draw({ id: BOT, people: [...MEMBERS, { ...bot, unlisted: true }] });
    expect(screen.getByText("Loa")).toBeInTheDocument();
  });

  it("says a bot no list holds as removed", () => {
    draw({ id: BOT, people: MEMBERS });
    expect(screen.getByText(people["people.removedBot"])).toBeInTheDocument();
    expect(screen.queryByText(BOT)).toBeNull();
  });

  it("never says a member with no nickname as their GRN", () => {
    draw({ id: BOB, people: [{ ...MEMBERS[0]!, name: "" }] });
    expect(screen.getByText(people["people.noName"])).toBeInTheDocument();
  });

  it("says nobody left where the members were not read", () => {
    draw({ id: LEFT, people: NONE });
    expect(screen.queryByText(en["cowork.w.formerMember"])).toBeNull();
  });

  it("says nobody left where the people are not the members", () => {
    draw({ id: LEFT, people: MEMBERS, extra: { everyMember: false } });
    expect(screen.queryByText(en["cowork.w.formerMember"])).toBeNull();
  });
});
