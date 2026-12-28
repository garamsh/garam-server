import type { listMyTasks } from "@/features/orgs/actions";

type Read = ReturnType<typeof listMyTasks>;

// The menu's number reads the tasks as an address is opened, and the
// Inbox's list mounts after it: React holds what replaces a loading
// shape, so that read is often answered by then and would be sent again.
let made: { read: Read; at: string } | undefined;

/** Keeps the read the menu's number just made of the first page. */
export function keepMenusRead(read: Read) {
  made = { read, at: window.location.pathname };
}

/** The read the menu's number made at this address, to be used once. */
export function takeMenusRead(): Read | undefined {
  const found = made;
  made = undefined;
  return found?.at === window.location.pathname ? found.read : undefined;
}
