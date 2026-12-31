"use client";

import { ProfileSettings } from "@garam/design/settings/profile.tsx";
import { renameMe } from "@/features/auth/actions";
import type { Session, SignInWay } from "@/features/auth";
import { leaveFromProfile } from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { signOut } from "../../../_components/sign-out";
import { SessionDevices } from "./session-devices";
import { SignInWays } from "../../../_components/account/sign-in-ways";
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
  shown,
  photo,
  photoUploads = false,
  closing,
}: {
  name?: string;
  organizations?: {
    id: string;
    name: string;
    role?: "owner" | "admin" | "member";
  }[];
  /** How the person signs in; null where garam did not say. */
  ways: SignInWay[] | null;
  providers: string[];
  /** The site's page the ways are changed on. */
  methods: string;
  /** Null where garam did not answer them. */
  sessions: Session[] | null;
  hasPassword: boolean;
  /** The account the screen is drawn for. */
  shown?: string;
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
        organizations: organizations?.map(({ id, name, role }) => ({
          id,
          name,
          role: role && t(`shared.role.${role}`),
          // The owner hands it on before leaving.
          leave:
            role && role !== "owner"
              ? async () => {
                  const refused = await leaveFromProfile(id);
                  if (refused) throw new Error(refused.message);
                }
              : undefined,
        })),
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
            shown={shown}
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
