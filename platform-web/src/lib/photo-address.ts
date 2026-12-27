/**
 * Where the browser reads a person's photo: the path the API names it
 * by, below the console's own `/api` (proxy.ts).
 */
export const photoAddress = (path: string | undefined): string | undefined =>
  path ? `/api${path}` : undefined;
