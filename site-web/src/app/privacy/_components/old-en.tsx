import Link from "next/link";

import { CookieTable, LegalPage, Part } from "../../_components/legal-page";
import { EFFECTIVE_DATE } from "../../_components/legal-dates";

/**
 * The text served until `EFFECTIVE_DATE`, word for word: at the page's
 * own address until then, and at `/previous` below it afterwards.
 */
export function OldPrivacy({ at }: { at: "" | "/previous" }) {
  return (
    <LegalPage
      lang="en"
      title="Privacy"
      other={{ href: `/privacy/ko${at}`, label: "한국어", lang: "ko" }}
      home="Back to the home page"
    >
      {at === "/previous" ? (
        <p>
          This is the previous version.{" "}
          <Link className="underline" href="/privacy">
            See the current version
          </Link>
        </p>
      ) : (
        <p>
          A new version takes effect on {EFFECTIVE_DATE}.{" "}
          <Link className="underline" href="/privacy/upcoming">
            See the new version
          </Link>
        </p>
      )}
      <p>
        What garam keeps about you, why, and how it is deleted. This covers
        garam.sh, the console and garam&rsquo;s server.
      </p>

      <Part title="Your account">
        <ul className="flex list-disc flex-col gap-2 pl-5">
          <li>
            Signing in with Google, garam asks Google for your name and email
            address. It keeps your Google account ID, to know you again, and
            your name, as your nickname. Where Google gives no name, your email
            address becomes the nickname instead. Your photo is not read.
          </li>
          <li>
            Signing in with Apple, garam keeps an ID made from your Apple
            account ID, and your email address as your nickname unless it is
            Apple&rsquo;s private relay address.
          </li>
          <li>
            A password account keeps your username, and your password only as an
            Argon2id hash.
          </li>
          <li>
            Your nickname, language and notification settings are kept on your
            account. You change them in garam&rsquo;s settings.
          </li>
        </ul>
      </Part>

      <Part title="Your organizations and bots">
        <p>
          For each organization, garam keeps what is made in it, such as its
          members and their roles, groups, bots&rsquo; records, chats and
          messages, Cowork pages, files, schedules and to-dos. It keeps them in
          its database to show them to the organization&rsquo;s members and
          bots.
        </p>
        <p>
          Bots run on a PC or cluster your organization connects, never on
          garam&rsquo;s servers.
        </p>
      </Part>

      <Part title="Invitations by email">
        <p>
          When an organization&rsquo;s administrator invites you by email, garam
          hands the invitation to its mail service to deliver, and keeps only a
          hash of your address, never the address.
        </p>
        <p>
          When you sign in with Google or Apple, garam keeps a hash of the email
          address they verified for you, and not the address, so that an
          invitation sent to another address can&rsquo;t be accepted by your
          account. An Apple private relay address is not kept. Signing in again
          replaces the hash.
        </p>
        <p>
          If mail to your address bounces for good, or you mark it as spam, the
          mail service tells garam, and garam keeps the hash so it sends that
          address nothing more.
        </p>
      </Part>

      <Part title="Keys">
        <p>
          garam does not receive your model API keys. They are registered on
          your organization&rsquo;s cluster, and garam knows each only by its
          name and state.
        </p>
        <p>
          An app connection&rsquo;s tokens and a private plugin registry&rsquo;s
          sign-in are kept encrypted. garam opens them only to let a bot the
          connection allows use the app, or to read the registry.
        </p>
      </Part>

      <Part title="Logs">
        <p>
          An organization&rsquo;s audit log records who joined or left and role
          changes, the credentials garam issued to its clusters and bots, its
          app connections, and who sent each message to whom, never what it
          said. Members it is shared with read it, and it is kept until the
          organization is deleted.
        </p>
        <p>
          A password sign-up without an invitation records the address it came
          from, to limit sign-ups. The record lapses after 10 minutes and the
          next sign-up deletes it.
        </p>
      </Part>

      <Part title="Cookies">
        <p>garam sets no advertising or analytics cookies.</p>
        <CookieTable
          head={["Cookie", "For", "Kept"]}
          rows={[
            [
              "garam_session",
              "Keeps you signed in",
              "Until you sign out or it expires",
            ],
            [
              "garam_sign_in, garam_oauth_state, garam_oauth_verifier, garam_oauth_nickname",
              "Finish one sign-in",
              "10 minutes",
            ],
            ["garam-locale", "The language you chose", "1 year"],
            ["garam-tz", "Your time zone, to show times", "1 year"],
          ]}
        />
      </Part>

      <Part title="Deleting">
        <ul className="flex list-disc flex-col gap-2 pl-5">
          <li>Signing out deletes your session.</li>
          <li>
            Leaving an organization, or being removed, deletes your membership.
          </li>
          <li>
            An owner deleting an organization deletes everything garam keeps for
            it, its audit log included.
          </li>
          <li>Your browser deletes the cookies when you clear them.</li>
        </ul>
      </Part>

      <p>
        The{" "}
        <Link className="underline" href={`/terms${at}`}>
          terms
        </Link>{" "}
        say what garam is.
      </p>
    </LegalPage>
  );
}
