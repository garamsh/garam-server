import Link from "next/link";

import {
  CookieTable,
  LegalPage,
  List,
  Part,
} from "../../_components/legal-page";
import { EFFECTIVE_DATE } from "../../_components/legal-dates";

/**
 * What garam keeps about a person and an organization: what the server
 * stores (no email address, no model key), what runs
 * it, and what deleting an account erases (garam ADR-0420, ADR-0421).
 * The Korean page at `/privacy/ko` says the same.
 */
export function NewPrivacy({ at }: { at: "" | "/upcoming" }) {
  const upcoming = at === "/upcoming";
  return (
    <LegalPage
      lang="en"
      title="Privacy"
      other={{ href: `/privacy/ko${at}`, label: "한국어", lang: "ko" }}
      home="Back to the home page"
    >
      {upcoming ? (
        <p>
          Takes effect: {EFFECTIVE_DATE}.{" "}
          <Link className="underline" href="/privacy">
            See the current version
          </Link>
        </p>
      ) : (
        <p>Effective: {EFFECTIVE_DATE}</p>
      )}
      <p>
        garam is run by garam (가람), a sole proprietorship in Korea. This page
        says what garam keeps about you, why, and how it is deleted. It covers
        garam.sh, the console, the chat screen and garam&rsquo;s server. garam
        keeps only what its purposes need. garam is for people aged 14 and over.
        Signing up asks you to confirm that you are, and does not ask your date
        of birth.
      </p>

      <Part title="What garam keeps, why, and on what basis">
        <p>
          To make and perform its contract with you (Personal Information
          Protection Act, Article 15(1)4):
        </p>
        <List>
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
            To show garam your way: your language and notification settings
            (chats, work handed to you, bot problems, and email as well).
          </li>
          <li>
            Your profile photo, if you add one: garam keeps a 512×512 picture
            made from the part you choose. Your browser or the app makes it
            before uploading, so the original file, and information in it such
            as where it was taken, is not sent to garam. It is shown beside your
            name to members of your organizations.
          </li>
          <li>
            To run your organization&rsquo;s work: what is listed under
            Organizations and bots.
          </li>
          <li>To send mail: what is listed under Email.</li>
          <li>
            To let your PC, phone and browser talk with each other, if you use
            it: each device&rsquo;s name, kind and public keys; your list of
            devices and its approvals, as your devices signed them; which device
            sends to which, when and how much; what they send, encrypted on the
            sending device, and garam&rsquo;s server has no key that opens it;
            when a device was last connected; and, where a phone app asks for
            notices, its push token and language.
          </li>
        </List>
        <p>
          For its legitimate interest in protecting accounts and running the
          service (Article 15(1)6):
        </p>
        <List>
          <li>
            To stop guessing at accounts and floods of requests: asking for a
            confirmation code keeps a hash of the address and your IP address;
            trying a password keeps a hash of the name and your IP address;
            trying to sign up keeps your IP address; a browser or phone app that
            has signed in keeps a hash of a random value held in a cookie or in
            the app.
          </li>
          <li>
            To run the service and fix problems: a server log line for each
            request, with the time, what was asked, the result, your account
            identifier and a trace number, and no name or email address. The
            gateway&rsquo;s access log holds the time, method, path, status,
            time taken and service, and no IP address and nothing after the
            question mark of an address. While requests are passed on and
            counted to see whether there are too many, IP addresses are in the
            server&rsquo;s memory, and are gone when it restarts.
          </li>
        </List>
      </Part>

      <Part title="What garam receives from someone other than you">
        <p>
          If you choose to sign in with Google, garam receives your name, email
          address and Google account ID from Google, to make and perform its
          contract with you (Article 15(1)4).
        </p>
        <p>
          It keeps your Google account ID, to know you again, and your name, as
          your nickname. Where Google gives no name, your nickname is
          &ldquo;User&rdquo; until you change it. Your photo is not read.
        </p>
        <p>
          If you choose to sign in with Apple, garam receives your Apple account
          ID and email address (which may be Apple&rsquo;s private relay
          address) from Apple, and your name the first time you allow it, to
          make and perform its contract with you (Article 15(1)4).
        </p>
        <p>
          It keeps an ID made from your Apple account ID, to know you again, and
          your name, as your nickname. Where it receives no name, your nickname
          is &ldquo;User&rdquo; until you change it. If you withdraw your
          consent or delete your Apple Account, Apple tells garam, and garam
          ends the sign-ins made with Apple.
        </p>
      </Part>

      <Part title="Email">
        <p>
          garam mails you an invitation to an organization, a confirmation code,
          and a notice that your password was changed with a code. A mail
          service delivers them. garam keeps a hash of an address, never the
          address.
        </p>
        <p>
          When you sign in with Google or Apple, garam also keeps a hash of the
          email address they verified, so that an invitation sent to another
          address can&rsquo;t be accepted by your account, to tell someone who
          has proven that address how the accounts with it sign in, and to check
          that an account is yours when you add a way to sign in. An Apple
          private relay address is kept as a hash too, and is not used to judge
          invitations.
        </p>
        <p>
          If mail to an address bounces for good, or it is marked as spam, garam
          keeps the hash so it sends that address nothing more.
        </p>
      </Part>

      <Part title="Organizations and bots">
        <p>
          For each organization, garam keeps the following and shows it to the
          members and bots that have access:
        </p>
        <List>
          <li>
            Members and their roles, invitations, teams, projects, and who is
            online.
          </li>
          <li>
            Bot seats&rsquo; names, roles and instructions, bots&rsquo; records
            (state and model usage), and the steps of a bot&rsquo;s work.
          </li>
          <li>
            Chats and messages, mail to bots and teams, and mail to every
            member.
          </li>
          <li>
            Cowork pages and their earlier versions, files, comments, tasks,
            questions and answers, schedules, to-dos, meetings and chat room
            messages.
          </li>
          <li>
            Products, store orders and their attached files, connected apps,
            connected PCs and clusters, and the audit log.
          </li>
        </List>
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
            Sign-ins: on the web and the chat screen, 7 days from signing in. In
            the desktop and phone apps, until unused for 90 days; on the command
            line, for 30 days.
          </li>
          <li>
            A confirmation code request, with its address hash and IP address:
            one day. A tried password&rsquo;s name hash and IP address, and the
            IP address of a try at signing up: 10 minutes. All are deleted
            within 10 minutes after that.
          </li>
          <li>A browser or phone app that has signed in: 180 days.</li>
          <li>The gateway&rsquo;s access log: 7 days.</li>
          <li>
            Server logs: no set number of days. They are removed by size, the
            oldest first, at about 50 MB for each server process, and when the
            process is replaced.
          </li>
          <li>
            A deleted Cowork file: removed from the store 7 days later, and from
            its backup copy up to 30 days after that.
          </li>
          <li>
            Your profile photo: when you delete it or replace it, the earlier
            picture stops being shown right away and is removed from the store
            within a day. It is deleted with your account. It is removed from
            its backup copy up to 30 days after that.
          </li>
          <li>
            Your devices: the list, with its record of removed devices, until
            you delete your account or begin a new list. Something sent to a
            device: until that device has taken it, 7 days at most (what cannot
            wait, 2 minutes), and what says who sent it to whom and when, 30
            days after it ends. The latest state of a PC: until the next one
            replaces it or the device is removed. A push token: until the phone
            stops asking for notices, the device is removed, or Apple or Google
            answers that it no longer knows the token.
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
            can no longer reach garam. To cancel the deletion, sign in again
            within 7 days and choose &ldquo;Keep account&rdquo;. Signing in
            alone does not cancel it.
          </li>
          <li>
            After 7 days garam permanently deletes your name, profile photo,
            settings, sign-in details, your bots&rsquo; registrations, your
            chats with bots (also in organizations you have left), your notices,
            the copies of personal documents you shared, and your device list
            with what your devices sent each other.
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
            A record of what was sent between two organizations stays until both
            are deleted. garam also keeps the identifier and when the account
            was deleted, to delete it again if a backup is restored. For an
            account made earlier, that identifier was made from its Google
            account ID or username.
          </li>
          <li>
            garam cannot delete the bots, their memory or the documents on your
            PC. Delete them in the app.
          </li>
          <li>
            If you are the only owner of an organization, you cannot delete your
            account, even if it has no other member. Hand over ownership or
            delete the organization first. If you become the only owner of one
            within the 7 days, your account is not erased until it has another
            owner or is deleted, and until then you can cancel.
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
          <li>
            Destroying it means deleting the database records and the stored
            files.
          </li>
        </List>
      </Part>

      <Part title="Who handles data for garam">
        <p>
          garam does not provide your personal information to third parties
          except where the law requires it. Below are those it entrusts with
          processing to run the service.
        </p>
        <List>
          <li>
            Cloudflare answers for the address of garam.sh (DNS). Normally your
            requests do not pass through Cloudflare and go straight to the
            server. Only while an attack has to be blocked does it carry the
            traffic, and then it handles your IP address and what is sent and
            received.
          </li>
          <li>
            Amazon Web Services, in its Seoul region, holds backup copies of the
            database, of Cowork&rsquo;s files and of profile photos, and sends
            garam&rsquo;s mail.
          </li>
          <li>
            If you choose to sign in with Google or Apple, the one you choose
            handles that sign-in.
          </li>
          <li>
            Apple (iPhone) and Google (Android): where the phone app asks for
            notices, they deliver them to the phone. garam sends them the push
            token and one fixed sentence, and nothing of a chat. On Android the
            Firebase messaging in the app also sends Google an installation
            identifier and the like (see below).
          </li>
        </List>
      </Part>

      <Part title="Where it is, and transfer abroad">
        <p>
          garam&rsquo;s servers and database are in the Republic of Korea, and
          garam runs them itself, without a hosting provider. Backup copies are
          in Seoul. Normally requests go straight to the server in Korea. Only
          while the service has to be protected from an attack do requests reach
          the server through Cloudflare&rsquo;s network around the world. The
          HTTPS connection is then decrypted at Cloudflare, so your sign-in
          session and what is sent and received pass through it, and information
          is transferred abroad:
        </p>
        <List>
          <li>
            Basis: Personal Information Protection Act, Article 28-8(1)3
            (outsourced processing or storage abroad needed to perform the
            contract).
          </li>
          <li>
            What: your IP address and what your requests carry, your sign-in
            session included.
          </li>
          <li>To whom: Cloudflare, Inc. (privacyquestions@cloudflare.com).</li>
          <li>
            Countries: Cloudflare says it mainly stores information in the
            United States and the European Economic Area, and may transfer and
            access it from around the world. The countries its documents name
            are the United States, the European Economic Area (with subsidiaries
            in Germany, Portugal, France, the Netherlands and Sweden), the
            United Kingdom, Switzerland, Canada, Mexico, Japan, Singapore,
            Malaysia, India, Australia and the United Arab Emirates (
            <a
              className="underline"
              href="https://www.cloudflare.com/privacypolicy/"
            >
              privacy policy
            </a>
            ,{" "}
            <a
              className="underline"
              href="https://www.cloudflare.com/gdpr/subprocessors/cloudflare-services/"
            >
              sub-processor list
            </a>
            ).
          </li>
          <li>
            When and how: over the network, each time you use garam while it
            goes through Cloudflare to block an attack.
          </li>
          <li>
            Why and how long: to block attacks and carry the traffic, for as
            long as Cloudflare&rsquo;s terms say.
          </li>
          <li>
            To refuse: do not use garam while it goes through Cloudflare. All
            its web traffic goes this way then.
          </li>
        </List>
        <p>
          If you receive garam&rsquo;s notices on a phone, they pass through
          Apple (iPhone) or Google (Android), and this is transferred abroad:
        </p>
        <List>
          <li>
            Basis: Personal Information Protection Act, Article 28-8(1)3
            (outsourced processing or storage abroad needed to perform the
            contract).
          </li>
          <li>
            What: the push token and one fixed sentence (&ldquo;새 메시지&rdquo;
            or &ldquo;New message&rdquo;). On Android the Firebase messaging in
            the app also sends Google: a Firebase installation identifier (a
            value made for each installation), the app&rsquo;s version, the
            operating system&rsquo;s version, the device&rsquo;s name, model,
            brand and form factor, where the app was installed from, and the
            Firebase libraries it uses with their versions.
          </li>
          <li>
            To whom: Apple Inc. (
            <a
              className="underline"
              href="https://www.apple.com/legal/privacy/contact/"
            >
              privacy contact
            </a>
            ) and Google LLC (
            <a
              className="underline"
              href="https://firebase.google.com/support/troubleshooter/contact"
            >
              Firebase support
            </a>
            ).
          </li>
          <li>
            Countries: Apple says it generally stores information in the United
            States and that its affiliates around the world may process it (
            <a
              className="underline"
              href="https://www.apple.com/legal/privacy/en-ww/"
            >
              privacy policy
            </a>
            ). Google says it may process it wherever Google or its
            sub-processors have facilities. The countries with Google data
            centres are the United States, Belgium, Chile, Denmark, Finland,
            Germany, Ireland, Japan, Malaysia, the Netherlands, Norway,
            Singapore, Taiwan and the United Kingdom (those with a centre in
            operation, checked on 2026-12-28) (
            <a
              className="underline"
              href="https://firebase.google.com/support/privacy"
            >
              privacy at Firebase
            </a>
            ,{" "}
            <a
              className="underline"
              href="https://datacenters.google/locations/"
            >
              data centres
            </a>
            ).
          </li>
          <li>When and how: over the network, each time a notice is sent.</li>
          <li>
            Why and how long: to deliver notices. An unused Android registration
            token expires after 270 days. An Android notice that cannot be
            delivered is dropped after a day, and Apple says it may keep an
            iPhone notice for 30 days at most. A Firebase installation
            identifier whose deletion is asked for is removed within 180 days.
            Google also deletes one that has been unused for 270 days, and does
            not say how long it then takes to leave its systems. Apple does not
            say how long it keeps a push token, nor Google how long it keeps the
            app&rsquo;s version and the device details (checked on 2026-12-28).
          </li>
          <li>
            To refuse: do not allow garam&rsquo;s notices on your phone. All but
            the notices stays usable.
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
              "garam_sign_in, garam_oauth_state, garam_oauth_verifier, garam_oauth_nickname",
              "Finish one sign-in",
              "10 minutes",
            ],
            [
              "__Host-garam_held_sign_in",
              "Holds a proven sign-in while you go on with it",
              "10 minutes",
            ],
            [
              "garam_sign_in_address",
              "Fills in the email address you signed in with, and mails changes to it",
              "10 minutes",
            ],
            [
              "__Host-garam_chat",
              "Keeps you signed in to the chat screen",
              "7 days at most",
            ],
            [
              "__Host-garam_chat_flow",
              "Finishes one sign-in to the chat screen",
              "10 minutes",
            ],
            ["garam_preview", "Shows a preview of a bot\u2019s work", "1 hour"],
            ["garam_org", "The organization you opened last", "1 year"],
            ["garam-locale", "The language you chose", "1 year"],
            ["garam-tz", "Your time zone, to show times", "1 year"],
            [
              "garam-terms-closed",
              "Keeps a terms notice you closed from showing again",
              "1 year",
            ],
            [
              "garam-sign-in-changes-closed",
              "Keeps a sign-in change notice you closed from showing again",
              "60 days",
            ],
          ]}
        />
        <p>
          You can block or delete cookies in your browser&rsquo;s settings.
          Without them you cannot stay signed in. The console also keeps screen
          settings and unsent writing in your browser&rsquo;s own storage. The
          chat screen keeps this browser&rsquo;s keys, a copy of your device
          list and a count of wrong numbers typed there; signing out in this
          browser deletes them.
        </p>
        <p>
          The phone app keeps your sign-in details and the key they are bound to
          in the phone&rsquo;s secure storage, and signing out deletes them. A
          value that knows a phone that has signed in stays after signing out,
          and is deleted when the app is opened for the first time after being
          installed again. The screen lock setting is kept on the phone too. If
          your devices talk with each other, it also keeps the keys for that and
          a copy of your device list, and signing out or asking to delete your
          account deletes them. The camera is used only to read a QR code, and
          what it sees is neither kept nor sent.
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
            The text of chats and mail, and what you write in Cowork (titles,
            bodies, comments, chat room messages and files), and your profile
            photo, are stored encrypted.
          </li>
          <li>
            Access is controlled: what an organization keeps is shown only to
            those it lets see it.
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
          Infringement Report Center (118), the Personal Information Dispute
          Mediation Committee (1833-6972) or the National Police Agency (182,
          ecrm.police.go.kr).
        </p>
      </Part>

      <Part title="Changes to this page">
        <p>
          We tell you 7 days before a change takes effect, in a notice in garam
          and at the top of this page, and 30 days before where it is to your
          disadvantage.
        </p>
      </Part>

      <Part title="History">
        <List>
          <li>
            {EFFECTIVE_DATE}:{" "}
            {upcoming ? "the version to come." : "the current version."}
          </li>
          <li>
            {upcoming ? "Until then: " : "Before that: "}
            <Link
              className="underline"
              href={upcoming ? "/privacy" : "/privacy/previous"}
            >
              {upcoming
                ? "see the current version"
                : "see the previous version"}
            </Link>
          </li>
        </List>
      </Part>

      <p>
        The{" "}
        <Link className="underline" href={`/terms${at}`}>
          terms
        </Link>{" "}
        say how garam may be used.
      </p>
    </LegalPage>
  );
}
