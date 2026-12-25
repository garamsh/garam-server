import type { SeatsEnv } from "@garam/design/seats/env.tsx";
import type { SeatsPort } from "@garam/design/seats/port.ts";

import {
  applyForSeat,
  approveSeatApplication,
  askForSeatBot,
  changeSeatTerms,
  endSeat,
  mailSeatBot,
  makeSeat,
  mayKeepSeats,
  readSeatMembers,
  readSeatRights,
  readSeats,
  readSeatTeams,
  readSeatTerms,
  refuseSeatApplication,
  removeSeatBot,
  setSeatTeams,
  showSeatInstructions,
  takeBackSeatRequest,
  withdrawSeatApplication,
  type SeatAnswer,
} from "@/features/orgs/actions";
import type { Translate } from "@/lib/messages";

async function taken<T>(answer: Promise<SeatAnswer<T>>): Promise<T> {
  const found = await answer;
  if (found.ok) return found.data;
  throw new Error(found.message);
}

/** The console's answers to the seats' screens. */
export const seatsPort: SeatsPort = {
  seats: (org) => taken(readSeats(org)),
  terms: (org, seat) => taken(readSeatTerms(org, seat)),
  rights: (org, seat) => taken(readSeatRights(org, seat)),
  members: (org) => taken(readSeatMembers(org)),
  teams: (org) => taken(readSeatTeams(org)),
  mayKeep: (org) => mayKeepSeats(org),
  create: (org, draft) => taken(makeSeat(org, draft)),
  setTeams: (org, seat, teams) => taken(setSeatTeams(org, seat, teams)),
  apply: (org, of) => taken(applyForSeat(org, of)),
  withdraw: (org, request, version) =>
    taken(withdrawSeatApplication(org, request, version)),
  changeTerms: (org, seat, version, terms) =>
    taken(changeSeatTerms(org, seat, version, terms)),
  setShown: (org, seat, shown) => taken(showSeatInstructions(org, seat, shown)),
  ask: (org, seat, member, version, rights) =>
    taken(askForSeatBot(org, seat, member, version, rights)),
  takeBack: (org, request, version) =>
    taken(takeBackSeatRequest(org, request, version)),
  approve: (org, request, version, rights) =>
    taken(approveSeatApplication(org, request, version, rights)),
  refuse: (org, request, version) =>
    taken(refuseSeatApplication(org, request, version)),
  removeBot: (org, seat, bot) => taken(removeSeatBot(org, seat, bot)),
  mail: (org, seat, body) => taken(mailSeatBot(org, seat, body)),
  deleteSeat: (org, seat, version, bot) =>
    taken(endSeat(org, seat, version, bot)),
};

/** The words of the seats' screens, in the console's catalogue. */
export function seatsEnv(translate: Translate): SeatsEnv {
  return {
    t: (word, values) => translate(word, values),
    why: (error) => (error instanceof Error ? error.message : String(error)),
  };
}
