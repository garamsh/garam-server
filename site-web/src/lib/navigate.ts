/**
 * Takes the browser to `to` as a page load. A form whose action signed
 * someone in lands here rather than on `redirect()`: the server renders
 * a same-host redirect target as a page, and the landing may be the
 * issuer's authorization request, an endpoint that answers with a
 * redirect to the console, which the client router cannot follow.
 */
export function navigate(to: string): void {
  window.location.assign(to);
}
