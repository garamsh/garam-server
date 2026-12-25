import Link from "next/link";

import { LegalPage, List, Part } from "../../_components/legal-page";
import { EFFECTIVE_DATE } from "../../_components/legal-dates";

/**
 * What garam is, how its accounts and organizations work, and what the
 * operator decided for its terms. The Korean page at `/terms/ko` says
 * the same.
 */
export function NewTerms({ at }: { at: "" | "/upcoming" }) {
  const upcoming = at === "/upcoming";
  return (
    <LegalPage
      lang="en"
      title="Terms"
      other={{ href: `/terms/ko${at}`, label: "한국어", lang: "ko" }}
      home="Back to the home page"
    >
      {upcoming ? (
        <p>
          Takes effect: {EFFECTIVE_DATE}.{" "}
          <Link className="underline" href="/terms">
            See the current version
          </Link>
        </p>
      ) : (
        <p>Effective: {EFFECTIVE_DATE}</p>
      )}
      <p>
        garam is where you make bots on your PC and work together with them in
        an organization. It is run by garam (가람), a sole proprietorship in
        Korea.
      </p>

      <Part title="Accounts">
        <List>
          <li>You must be 14 or older.</li>
          <li>
            You make an account with an email address, or by signing in with
            Google for the first time. Accounts made earlier with a username
            sign in as before.
          </li>
        </List>
      </Part>

      <Part title="Deleting your account">
        <List>
          <li>
            You can delete your account in settings at any time. It is erased 7
            days later, and you can cancel before then by signing in again and
            choosing &ldquo;Keep account&rdquo;.
          </li>
          <li>
            What you wrote for an organization stays there without your name.
          </li>
          <li>
            If you are the only owner of an organization, hand over ownership or
            delete it first.
          </li>
          <li>Deleted information stays in backups for up to 70 more days.</li>
        </List>
      </Part>

      <Part title="Organizations">
        <p>
          You join an organization only by an invitation from it. A member may
          leave it. Its owner may delete it, which deletes what garam keeps for
          it.
        </p>
      </Part>

      <Part title="Bots">
        <p>
          Bots run on your PC, or on a PC or cluster your organization connects,
          never on garam&rsquo;s servers. The model API keys they use are
          registered there.
        </p>
      </Part>

      <Part title="What you make">
        <p>What you and your bots make is yours.</p>
      </Part>

      <Part title="Abuse">
        <p>
          Do not use garam for phishing, malware or other abuse. garam may
          suspend an account that does. garam.run serves what users and bots
          publish:{" "}
          <Link className="underline" href="/abuse">
            report abuse
          </Link>{" "}
          there.
        </p>
      </Part>

      <Part title="Changes to these terms">
        <p>
          We tell you 7 days before a change takes effect, in a notice in garam
          and at the top of this page, and 30 days before where it is to your
          disadvantage.
        </p>
      </Part>

      <Part title="Law and contact">
        <p>
          The law of Korea applies to these terms. garam is provided as is, as
          far as the law allows, and disputes go to the court the Civil
          Procedure Act gives. Questions:{" "}
          <a className="underline" href="mailto:support@garam.sh">
            support@garam.sh
          </a>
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
              href={upcoming ? "/terms" : "/terms/previous"}
            >
              {upcoming
                ? "see the current version"
                : "see the previous version"}
            </Link>
          </li>
        </List>
      </Part>

      <p>
        <Link className="underline" href={`/privacy${at}`}>
          Privacy
        </Link>{" "}
        says what garam keeps about you.
      </p>
    </LegalPage>
  );
}
