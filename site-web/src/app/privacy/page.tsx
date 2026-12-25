import type { Metadata } from "next";
import Link from "next/link";

import { CookieTable, LegalPage, List, Part } from "../_components/legal-page";

export const metadata: Metadata = {
  title: "Privacy — garam",
  description: "What garam keeps about you, why, and how it is deleted.",
  alternates: { languages: { ko: "/privacy/ko" } },
};

/**
 * What garam keeps about a person and an organization: what the server
 * stores (no email address, no profile photo, no model key), what runs
 * it, and what deleting an account erases (garam ADR-0420, ADR-0421).
 * The Korean page at `/privacy/ko` says the same.
 */
export default function PrivacyPage() {
  return (
    <LegalPage
      lang="en"
      title="Privacy"
      other={{ href: "/privacy/ko", label: "한국어", lang: "ko" }}
      home="Back to the home page"
    >
      <p>
        garam is run by garam (가람), a sole proprietorship in Korea. This page
        says what garam keeps about you, why, and how it is deleted. It covers
        garam.sh, the console and garam&rsquo;s server. garam is for people aged
        14 and over.
      </p>

      <Part title="What garam keeps, and why">
        <List>
          <li>
            To sign you in with Google: garam asks Google for your name and
            email address. It keeps your Google account ID, to know you again,
            and your name, as your nickname. Where Google gives no name, your
            nickname is &ldquo;User&rdquo; until you change it. Your photo is
            not read.
          </li>
          <li>
            To sign you in with an email address: your nickname, a hash of your
            address and not the address, and your password only as an Argon2id
            hash.
          </li>
          <li>
            For an account made earlier with a username: the username, and the
            password only as an Argon2id hash.
          </li>
          <li>
            To show garam your way: your language and notification settings.
          </li>
          <li>
            To keep accounts from being guessed or flooded: when you ask for a
            confirmation code, a hash of the address and your IP address; when a
            password is tried, a hash of the name and your IP address; and, for
            a browser that has signed in, a hash of a random value in its
            cookie.
          </li>
          <li>
            To run and fix the service: a server log of each request, with its
            time, what was asked, the result, your account&rsquo;s identifier
            and a trace number. It holds no name and no email address.
          </li>
          <li>
            To do the work of your organizations: what is made in them, and your
            chats with bots.
          </li>
        </List>
      </Part>

      <Part title="Email">
        <p>
          garam mails you an invitation to an organization, a confirmation code,
          and a notice that your password was changed with a code. A mail
          service delivers them. garam keeps a hash of an address, never the
          address.
        </p>
        <p>
          When you sign in with Google, garam also keeps a hash of the email
          address Google verified, so that an invitation sent to another address
          can&rsquo;t be accepted by your account.
        </p>
        <p>
          If mail to an address bounces for good, or it is marked as spam, garam
          keeps the hash so it sends that address nothing more.
        </p>
      </Part>

      <Part title="Organizations and bots">
        <p>
          For each organization, garam keeps its members and their roles,
          groups, bots&rsquo; records, chats and messages, Cowork pages, files,
          schedules, to-dos and the like, to show them to its members and bots.
        </p>
        <p>
          Bots run on your PC, or on a PC or cluster your organization connects,
          never on garam&rsquo;s servers. Personal documents and folders on your
          PC are not sent to garam. An organization&rsquo;s cluster is the
          organization&rsquo;s own.
        </p>
        <p>
          garam does not receive your model API keys. A bot reaches its model
          provider with your own or your organization&rsquo;s account or key,
          and that provider is yours, not one that works for garam.
        </p>
      </Part>

      <Part title="How long it is kept">
        <List>
          <li>Your account: until you delete it.</li>
          <li>
            What belongs to an organization: until it is deleted. Its audit log,
            which records who joined or left, role changes, credentials, app
            connections and who sent a message to whom (never what it said), is
            kept until the organization is deleted. Records of refused requests
            are kept 90 days.
          </li>
          <li>
            Sign-ins: on the web, 7 days from signing in. In the desktop app,
            until it is unused for 90 days; on the command line, for 30 days.
          </li>
          <li>
            A confirmation code request, with its address hash and IP address:
            one day. A tried password&rsquo;s name hash and IP address: 10
            minutes. Both are deleted at the next request after that.
          </li>
          <li>A browser that has signed in: 180 days.</li>
          <li>
            Server logs: no set number of days. They are removed by size, the
            oldest first, at about 50 MB for each server process, and when the
            process is replaced.
          </li>
          <li>
            A deleted Cowork file: removed from the store 7 days later, and from
            its backup copy up to 30 days after that.
          </li>
          <li>Backups: see below.</li>
        </List>
      </Part>

      <Part title="Deleting your account">
        <List>
          <li>
            You can delete your account in settings at any time. You have to
            sign in again to do it.
          </li>
          <li>
            As soon as you ask, you are signed out on every device and your bots
            can no longer reach garam. Sign in again within 7 days to cancel the
            deletion.
          </li>
          <li>
            After 7 days garam permanently deletes your name, settings, sign-in
            details, your bots&rsquo; registrations, your chats with bots (also
            in organizations you have left), your notices, and the copies of
            personal documents you shared.
          </li>
          <li>
            Documents, comments and tasks you wrote for an organization, and
            your messages with other members, stay in the organization. Your
            name is removed and you show as &ldquo;Former member&rdquo;. A name
            someone else typed into their writing stays.
          </li>
          <li>
            The name and instructions of a bot you registered in an organization
            stay with its seat there, until the organization deletes the seat.
          </li>
          <li>
            Documents only you could see in an organization become visible to
            its owners.
          </li>
          <li>
            Apps you connected to an organization are disconnected as soon as
            you ask, and cancelling does not connect them again.
          </li>
          <li>
            An organization&rsquo;s audit log keeps your account&rsquo;s
            identifier without your name, and is deleted with the organization.
            garam also keeps the identifier and when the deletion was asked for
            and done. For an account made earlier, that identifier was made from
            its Google account ID or username.
          </li>
          <li>
            garam cannot delete the bots, their memory or the documents on your
            PC. Delete them in the app.
          </li>
          <li>
            If you are the only owner of an organization, you cannot delete your
            account, even if it has no other member. Hand over ownership or
            delete the organization first.
          </li>
        </List>
      </Part>

      <Part title="Other deleting">
        <List>
          <li>Signing out deletes that sign-in.</li>
          <li>
            Leaving an organization, or being removed, deletes your membership.
          </li>
          <li>
            An owner deleting an organization deletes what garam keeps for it,
            its audit log included.
          </li>
          <li>
            Deleted information stays in backups for up to 70 more days, and is
            then gone.
          </li>
        </List>
      </Part>

      <Part title="Who handles data for garam">
        <List>
          <li>
            Cloudflare carries the traffic to garam.sh, and so sees your IP
            address.
          </li>
          <li>
            Amazon Web Services, in its Seoul region, holds backup copies of the
            database and of Cowork&rsquo;s files, and sends garam&rsquo;s mail.
          </li>
          <li>
            If you choose to sign in with Google, Google handles that sign-in.
          </li>
        </List>
      </Part>

      <Part title="Where it is, and transfer abroad">
        <p>
          garam runs its servers and database itself, without a hosting
          provider. Backup copies are in Seoul. Your traffic passes through
          Cloudflare&rsquo;s network, which may be outside Korea:
        </p>
        <List>
          <li>What: your IP address and what your requests carry.</li>
          <li>
            To whom: Cloudflare, Inc. (privacyquestions@cloudflare.com).
            Cloudflare says it mainly stores information in the United States
            and the European Economic Area.
          </li>
          <li>When and how: over the network, each time you use garam.</li>
          <li>
            Why and how long: to carry and protect the traffic, for as long as
            Cloudflare&rsquo;s terms say.
          </li>
          <li>
            To refuse: do not use garam. All its web traffic goes this way.
          </li>
        </List>
      </Part>

      <Part title="Cookies">
        <p>garam sets no advertising or analytics cookies.</p>
        <CookieTable
          head={["Cookie", "For", "Kept"]}
          rows={[
            ["garam_session", "Keeps you signed in", "7 days at most"],
            [
              "garam_known",
              "Knows a browser that has signed in, to count its tries apart",
              "180 days",
            ],
            [
              "garam_sign_in, garam_oauth_state, garam_oauth_verifier",
              "Finish one sign-in",
              "10 minutes",
            ],
            ["garam_preview", "Shows a preview of a bot\u2019s work", "1 hour"],
            ["garam_org", "The organization you opened last", "1 year"],
            ["garam-locale", "The language you chose", "1 year"],
            ["garam-tz", "Your time zone, to show times", "1 year"],
          ]}
        />
        <p>
          You can block or delete cookies in your browser&rsquo;s settings.
          Without them you cannot stay signed in. The console also keeps screen
          settings and unsent writing in your browser&rsquo;s own storage.
        </p>
      </Part>

      <Part title="How it is protected">
        <List>
          <li>Your connection to garam.sh is encrypted (HTTPS).</li>
          <li>
            Passwords are kept only as Argon2id hashes, and email addresses and
            confirmation codes only as hashes.
          </li>
          <li>
            App connection tokens and private plugin registry sign-ins are kept
            encrypted.
          </li>
          <li>Tries at passwords and codes are limited.</li>
          <li>
            What an organization keeps is shown only to those it lets see it.
          </li>
        </List>
      </Part>

      <Part title="Your rights">
        <p>
          You may ask to see, correct or delete what garam keeps about you, or
          to stop its use. You may change your nickname and settings and delete
          your account yourself. For anything else, write to support@garam.sh.
          Someone you authorize may ask for you.
        </p>
      </Part>

      <Part title="Privacy contact and complaints">
        <p>
          garam&rsquo;s privacy officer (가람 개인정보 보호 담당):{" "}
          <a className="underline" href="mailto:support@garam.sh">
            support@garam.sh
          </a>
        </p>
        <p>
          In Korea you can also get help from the Personal Information
          Infringement Report Center (118) or the Personal Information Dispute
          Mediation Committee (1833-6972).
        </p>
      </Part>

      <Part title="Changes to this page">
        <p>
          We tell you 7 days before a change takes effect, and 30 days before
          where it is to your disadvantage.
        </p>
      </Part>

      <p>
        The{" "}
        <Link className="underline" href="/terms">
          terms
        </Link>{" "}
        say how garam may be used.
      </p>
    </LegalPage>
  );
}
