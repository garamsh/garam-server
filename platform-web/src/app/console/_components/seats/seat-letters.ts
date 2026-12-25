import {
  declineSeat,
  declineSeatTerms,
  readSeatApplications,
  readSeatLetters,
  type SeatApplicationLetter,
  type SeatLetter,
} from "@/features/orgs/actions";

/** What of the caller's seats waits for their answer, thrown where not read. */
export async function seatLetters() {
  const answer = await readSeatLetters();
  if (!answer.ok) throw new Error(answer.message);
  return answer.data;
}

/**
 * A reader of the applications that wait for the caller, thrown where
 * not read. An organization whose seats could not be read keeps the
 * lines it answered last, so that they are not taken for answered. Each
 * reader holds its own lines, which are dropped with it.
 */
export function applicationsReader() {
  let last: SeatApplicationLetter[] = [];
  return async () => {
    const answer = await readSeatApplications();
    if (!answer.ok) throw new Error(answer.message);
    const { list, failed, failure } = answer.data;
    last = [...list, ...last.filter((one) => failed.includes(one.org))];
    return { list: last, failure };
  };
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
