/** A press on the company's data that waits for a new sign-in. */
export type DataPress = { act: "prepare" } | { act: "download"; id: string };

/** The query that names the press the page goes on with. */
export const RESUME_QUERY = "resume";

/** The query that says a download did not begin. */
export const REFUSED_QUERY = "refused";

const PREPARE = "prepare";

/** The page of an organization's data, or of what one file lacks. */
export function companyDataHref(org: string, id?: string): string {
  const base = `/console/orgs/${encodeURIComponent(org)}/settings/data`;
  return id === undefined ? base : `${base}/${encodeURIComponent(id)}`;
}

/** What hands over the file of a download. */
export function companyFileHref(org: string, id: string): string {
  return `${companyDataHref(org, id)}/file`;
}

const spelled = (press: DataPress) =>
  press.act === "prepare" ? PREPARE : press.id;

/** The page as it is come back to after signing in, to go on with `press`. */
export function resumeHref(org: string, press: DataPress): string {
  const query = new URLSearchParams({ [RESUME_QUERY]: spelled(press) });
  return `${companyDataHref(org)}?${query}`;
}

/** The press an address says to go on with, or null where it says none. */
export function resumedPress(value: string | null): DataPress | null {
  if (!value) return null;
  return value === PREPARE
    ? { act: "prepare" }
    : { act: "download", id: value };
}
