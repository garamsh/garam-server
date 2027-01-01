"use client";

import { useRouter } from "next/navigation";

import type { ProfilePhotoPort } from "@garam/design/settings/photo.tsx";

import { photoAddress } from "@/lib/photo-address";

/**
 * The signed-in person's photo as the profile changes it. The browser
 * sends the square itself: it is more than a Server Action takes.
 * Where the deployment takes no photo, one that is there can be taken
 * away, and nothing else is offered.
 */
export function usePhoto(
  uploads: boolean,
  path: string | undefined,
): ProfilePhotoPort | undefined {
  const router = useRouter();
  const url = photoAddress(path);
  if (!uploads && !url) return undefined;
  const send = async (init: RequestInit) => {
    const answer = await fetch("/api/v1/me/photo", init);
    if (!answer.ok) throw new Error(`the photo: ${answer.status}`);
    // The page and the menu's face are read again.
    router.refresh();
  };
  return {
    url,
    save: uploads
      ? (square) =>
          send({
            method: "PUT",
            headers: { "content-type": square.type },
            body: square,
          })
      : undefined,
    remove: () => send({ method: "DELETE" }),
  };
}
