import { Paperclip } from "lucide-react";

import type { OrderFile } from "@/features/orgs";
import { sizeText } from "@/lib/file-size";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

/**
 * The files of an order, each a download. `base` is the path whose
 * `/{file}` serves one, which sits behind the session.
 */
export async function OrderFiles({
  base,
  files,
}: {
  base: string;
  files: readonly OrderFile[];
}) {
  const t = translator(await readLocale());
  return (
    <ul className="flex flex-col gap-1">
      {files.map((file) => (
        <li key={file.id}>
          <a
            href={`${base}/${encodeURIComponent(file.id)}`}
            download
            aria-label={t("store.order.download", { name: file.name })}
            className="inline-flex items-center gap-2 underline-offset-4 hover:underline"
          >
            <Paperclip aria-hidden className="size-4" />
            <span className="wrap-anywhere">{file.name}</span>
            <span className="text-muted-foreground">
              {sizeText(t, file.size)}
            </span>
          </a>
        </li>
      ))}
    </ul>
  );
}
