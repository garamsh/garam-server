import {
  declineSeat,
  declineSeatTerms,
  readSeatApplications,
  readSeatLetters,
  type SeatLetter,
} from "@/features/orgs/actions";

/** What of the caller's seats waits for their answer, thrown where not read. */
export async function seatLetters() {
  const answer = await readSeatLetters();
  if (!answer.ok) throw new Error(answer.message);
  return answer.data;
}

// Which organizations' seats the caller keeps, as far as it was asked.
let keeps: Record<string, boolean> = {};

/** The applications that wait for the caller, thrown where not read. */
export async function seatApplications() {
  const answer = await readSeatApplications(keeps);
  if (!answer.ok) throw new Error(answer.message);
  keeps = answer.data.keeps;
  return answer.data;
}

/** Declines what a letter asks of the caller, thrown where refused. */
export async function declineLetter(
  org: string,
  {
    seat,
    request,
    version,
  }: Pick<SeatLetter, "request" | "version"> & {
    seat: string;
  },
) {
  const answer = await (request
    ? declineSeat(org, request, version)
    : declineSeatTerms(org, seat, version));
  if (!answer.ok) throw new Error(answer.message);
}
