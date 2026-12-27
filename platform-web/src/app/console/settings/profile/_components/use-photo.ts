"use client";

import { useRouter } from "next/navigation";

import type { ProfilePhotoPort } from "@garam/design/settings/photo.tsx";

import { photoAddress } from "@/lib/photo-address";

/**
 * The signed-in person's photo as the profile changes it. The browser
 * sends the square itself: it is more than a Server Action takes.
 * Nothing is offered where the deployment takes no photo.
 */
export function usePhoto(
  uploads: boolean,
  path: string | undefined,
): ProfilePhotoPort | undefined {
  const router = useRouter();
  if (!uploads) return undefined;
  const send = async (init: RequestInit) => {
    const answer = await fetch("/api/v1/me/photo", init);
    if (!answer.ok) throw new Error(`the photo: ${answer.status}`);
    // The page and the menu's face are read again.
    router.refresh();
  };
  return {
    url: photoAddress(path),
    save: (square) =>
      send({
        method: "PUT",
        headers: { "content-type": square.type },
        body: square,
      }),
    remove: () => send({ method: "DELETE" }),
  };
}
