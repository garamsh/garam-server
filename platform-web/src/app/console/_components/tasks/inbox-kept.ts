/**
 * What each person's Inbox read last, in memory alone, so that coming
 * back to it shows the lists at once while they are read again.
 */
export const kept = new Map<string, { tasks?: unknown; notices?: unknown }>();
