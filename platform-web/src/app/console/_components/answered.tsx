import { getSession } from "@/features/auth";

import { SeenReader } from "./loss";

/**
 * What a remembered screen answers: the view, with whom it was read
 * for. Null, for a view that could not be read, stays null.
 */
export async function answered(view: Promise<React.ReactNode>) {
  const [session, body] = await Promise.all([
    // Who it is for is left unsaid where that could not be read.
    getSession().catch(() => null),
    view,
  ]);
  if (body === null) return null;
  return (
    <>
      <SeenReader
        user={session?.status === "signed-in" ? session.user.grn : null}
      />
      {body}
    </>
  );
}
