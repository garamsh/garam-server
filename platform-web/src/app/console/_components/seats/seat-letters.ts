import { readSeatLetters } from "@/features/orgs/actions";

/** What of the caller's seats waits for their answer, thrown where not read. */
export async function seatLetters() {
  const answer = await readSeatLetters();
  if (!answer.ok) throw new Error(answer.message);
  return answer.data;
}
