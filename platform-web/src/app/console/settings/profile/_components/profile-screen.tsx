"use client";

import { ProfileSettings } from "@garam/design/settings/profile.tsx";
import { renameMe } from "@/features/auth/actions";
import type { Session, SignInWay } from "@/features/auth";
import { useTranslator } from "@/lib/messages/locale-context";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { signOut } from "../../../_components/sign-out";
import { SessionDevices } from "./session-devices";
import { SignInWays } from "./sign-in-ways";
import { usePhoto } from "./use-photo";

async function rename(name: string) {
  const { error } = await renameMe(name);
  if (error !== undefined) throw new Error(error);
}

/**
 * The profile as the console draws it: who is signed in and how, the
 * devices signed in, the organizations, and at the end deleting the
 * account. What could not be read is said where it would stand, and the
 * rest stays.
 */
export function ProfileScreen({
  name,
  organizations,
  ways,
  providers,
  methods,
  sessions,
  hasPassword,
  photo,
  photoUploads = false,
  closing,
}: {
  name?: string;
  organizations?: { id: string; name: string }[];
  /** How the person signs in; null where garam did not say. */
  ways: SignInWay[] | null;
  providers: string[];
  /** The site's page the ways are changed on. */
  methods: string;
  /** Null where garam did not answer them. */
  sessions: Session[] | null;
  hasPassword: boolean;
  /** The path of the person's photo, where they have one. */
  photo?: string;
  photoUploads?: boolean;
  closing: React.ReactNode;
}) {
  const t = useTranslator();
  const photoPort = usePhoto(photoUploads, photo);
  return (
    <ProfileSettings
      account={{
        signedIn: true,
        name,
        rename: name === undefined ? undefined : rename,
        organizations,
        signOut,
        photo: photoPort,
      }}
      ways={
        ways !== null && (
          <SignInWays
            ways={ways}
            providers={providers}
            methods={methods}
            hasPassword={hasPassword}
          />
        )
      }
      devices={
        sessions === null ? (
          <ApiUnreachable subject={t("console.sessions.subject")} />
        ) : (
          <SessionDevices sessions={sessions} />
        )
      }
      closing={closing}
    />
  );
}
