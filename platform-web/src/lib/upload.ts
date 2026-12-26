import "server-only";

import { z } from "zod";

import {
  GaramApiError,
  GaramUnreachableError,
  garamFetch,
  refusal,
} from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { fromElsewhere } from "@/lib/request-origin";
import { MAX_FILE_BYTES } from "@/lib/upload-limits";

/**
 * Carries a file the browser sent to the platform path `path`, which
 * takes it as `application/octet-stream` named by `?name=`. A Server
 * Action reads a body of at most 1 MB by default, and a file is up to
 * the platform's limit, so files travel through a Route Handler, which
 * has no such limit. The answer is the platform's JSON on success, and
 * on a refusal `{status: "error", message}` with the status the
 * platform gave (413 for a file over the limit, 415 for one of a type
 * it does not take). The platform call made here carries none of what
 * says where the browser's request came from, so a request from
 * another origin is answered 403 first.
 */
export async function forwardUpload(
  request: Request,
  path: (name: string) => string,
): Promise<Response> {
  if (fromElsewhere(request)) return new Response(null, { status: 403 });
  const t = translator(await readLocale());
  const refused = (
    key: "shared.upload.tooLarge" | "shared.upload.nameless",
  ) => ({
    status: "error" as const,
    message: t(key),
  });
  const name = new URL(request.url).searchParams.get("name");
  if (name === null || name === "") {
    return Response.json(refused("shared.upload.nameless"), { status: 400 });
  }
  const declared = Number(request.headers.get("content-length"));
  if (Number.isFinite(declared) && declared > MAX_FILE_BYTES) {
    return Response.json(refused("shared.upload.tooLarge"), { status: 413 });
  }
  const data = await request.arrayBuffer();
  if (data.byteLength === 0) {
    return Response.json(refused("shared.upload.nameless"), { status: 400 });
  }
  if (data.byteLength > MAX_FILE_BYTES) {
    return Response.json(refused("shared.upload.tooLarge"), { status: 413 });
  }
  try {
    const kept = await garamFetch(path(name), z.unknown(), {
      method: "POST",
      headers: { "content-type": "application/octet-stream" },
      body: data,
    });
    return Response.json(kept, { status: 201 });
  } catch (error) {
    const status =
      error instanceof GaramApiError
        ? error.status
        : error instanceof GaramUnreachableError
          ? 503
          : 502;
    return Response.json(refusal(error), { status });
  }
}
