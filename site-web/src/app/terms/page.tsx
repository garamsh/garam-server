import type { Metadata } from "next";
import Link from "next/link";

import { LegalPage, Part } from "../_components/legal-page";

export const metadata: Metadata = {
  title: "Terms — garam",
  description: "What garam is and how accounts and organizations work.",
  alternates: { languages: { ko: "/terms/ko" } },
};

/**
 * What garam is and how its accounts and organizations work, as the
 * service does it today. The Korean page at `/terms/ko` says the same.
 */
export default function TermsPage() {
  return (
    <LegalPage
      lang="en"
      title="Terms"
      other={{ href: "/terms/ko", label: "한국어", lang: "ko" }}
      home="Back to the home page"
    >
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
        <Link className="underline" href="/privacy">
          Privacy
        </Link>{" "}
        says what garam keeps about you.
      </p>
    </LegalPage>
  );
}
