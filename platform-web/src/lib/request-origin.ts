/**
 * Whether a page of another origin made the request. A browser that
 * sends no `Sec-Fetch-Site` is judged by the host its `Origin` names
 * against the host it asked (ADR-0435).
 */
export function fromElsewhere(request: Request): boolean {
  const site = request.headers.get("sec-fetch-site");
  if (site !== null) return site !== "same-origin" && site !== "none";
  const origin = request.headers.get("origin");
  if (origin === null) return false;
  return (
    !URL.canParse(origin) ||
    new URL(origin).host !== request.headers.get("host")
  );
}
