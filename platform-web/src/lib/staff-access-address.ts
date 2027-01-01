/** The query that says to go on with a draft that waited for a sign-in. */
export const RESUME_QUERY = "resume";

/** Where the list of what was read goes on: a page's token, and since when it is read. */
export const AFTER_QUERY = "after";
export const UNTIL_QUERY = "until";

/** The page where an owner lets garam's staff read. */
export function staffAccessHref(org: string): string {
  return `/console/orgs/${encodeURIComponent(org)}/settings/staff`;
}

/** The page as it is come back to after signing in, to go on with the draft. */
export function resumeStaffAccessHref(org: string): string {
  return `${staffAccessHref(org)}?${new URLSearchParams({ [RESUME_QUERY]: "1" })}`;
}
