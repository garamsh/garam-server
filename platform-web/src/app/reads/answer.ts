/** What a read a browser polls answers: private, and never kept. */
export function answer(body: unknown, status = 200): Response {
  return Response.json(body, {
    status,
    headers: {
      "cache-control": "no-store, private",
      "x-content-type-options": "nosniff",
    },
  });
}

/** Whether another site started the request. */
export function fromElsewhere(request: Request): boolean {
  const from = request.headers.get("sec-fetch-site");
  return from !== null && from !== "same-origin" && from !== "none";
}
