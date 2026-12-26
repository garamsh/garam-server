import Link from "next/link";

import { LegalPage, Part } from "../../_components/legal-page";
import { EFFECTIVE_DATE } from "../../_components/legal-dates";

/**
 * The text served until `EFFECTIVE_DATE`, word for word: at the page's
 * own address until then, and at `/previous` below it afterwards.
 */
export function OldTerms({ at }: { at: "" | "/previous" }) {
  return (
    <LegalPage
      lang="en"
      title="Terms"
      other={{ href: `/terms/ko${at}`, label: "한국어", lang: "ko" }}
      home="Back to the home page"
    >
      {at === "/previous" ? (
        <p>
          This is the previous version.{" "}
          <Link className="underline" href="/terms">
            See the current version
          </Link>
        </p>
      ) : (
        <p>
          A new version takes effect on {EFFECTIVE_DATE}.{" "}
          <Link className="underline" href="/terms/upcoming">
            See the new version
          </Link>
        </p>
      )}
      <p>
        garam is where you make bots on your PC and work together with them in
        an organization.
      </p>

      <Part title="Accounts">
        <p>
          Anyone may create an account with a username and password. Where
          sign-in with Google or Apple is offered, your first sign-in with it
          creates your account.
        </p>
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
          Bots run on a PC or cluster your organization connects, never on
          garam&rsquo;s servers. The model API keys they use are registered
          there.
        </p>
      </Part>

      <Part title="garam.run">
        <p>
          garam.run serves what users and bots publish. Report abuse on it at{" "}
          <Link className="underline" href="/abuse">
            Report abuse
          </Link>
          .
        </p>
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
