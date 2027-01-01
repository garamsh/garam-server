import { LegalPage, List, Part } from "../../_components/legal-page";

import { MAC } from "./mac";
import { Topic } from "./topic";

/** `/help`. The app opens it at a heading, so an id is not renamed. */
export function HelpEn() {
  return (
    <LegalPage
      lang="en"
      title="Help"
      other={{ href: "/help/ko", label: "한국어", lang: "ko" }}
      home="Back to the home page"
    >
      <p>What to try when something in garam doesn’t work.</p>
      <nav aria-label="On this page">
        <List>
          <li>
            <a className="underline" href="#ai-download">
              {MAC
                ? "When an AI won’t download"
                : "When an AI program is missing or out of date"}
            </a>
          </li>
          <li>
            <a className="underline" href="#ai-sign-in">
              When you can’t sign in to an AI
            </a>
          </li>
          <li>
            <a className="underline" href="#bot-not-answering">
              When a bot doesn’t answer
            </a>
          </li>
          <li>
            <a className="underline" href="#contact">
              Contact us
            </a>
          </li>
        </List>
      </nav>
      <Part
        id="ai-download"
        title={
          MAC
            ? "When an AI won’t download"
            : "When an AI program is missing or out of date"
        }
      >
        <p>
          Bots work with an AI program such as Claude Code or Codex. They can’t
          work if it’s missing from your computer or out of date.
        </p>
        <Topic id="ai-download-missing">
          “Claude Code isn’t installed on this PC”
        </Topic>
        <p>
          On Linux, copy the command the app shows, run it in a terminal, then
          choose <strong className="font-semibold">Check again</strong> in the
          app. Codex works the same way. You can also find the command in{" "}
          <strong className="font-semibold">Settings</strong> under{" "}
          <strong className="font-semibold">AI accounts</strong>.
        </p>
        <Topic id="ai-download-old">“Claude Code needs an update”</Topic>
        <p>
          If you see this in a chat, run{" "}
          <code className="font-mono">claude update</code> in a terminal. When
          it finishes, the bot goes on with its answer.
        </p>
        {MAC && (
          <>
            <Topic id="ai-download-offline">
              “There’s no internet connection”
            </Topic>
            <p>
              Check that your Mac is online, then choose{" "}
              <strong className="font-semibold">Try again</strong>. If other
              sites open but the download doesn’t start, your work or school
              network may be blocking it. Try another network.
            </p>
            <Topic id="ai-download-room">
              “Your disk doesn’t have enough free room”
            </Topic>
            <p>
              Free up as much room as the app says, then choose{" "}
              <strong className="font-semibold">Try again</strong>.
            </p>
            <Topic id="ai-download-unverified">
              “We couldn’t verify the download”
            </Topic>
            <p>
              garam checks that each download matches what its maker published.
              If it doesn’t, garam deletes it without using it. This can also
              happen when a file is damaged on the way. Choose{" "}
              <strong className="font-semibold">Try again</strong>. If it
              happens again, try another network. If that doesn’t help,{" "}
              <a className="underline" href="#contact">
                contact us
              </a>
              .
            </p>
          </>
        )}
      </Part>
      <Part id="ai-sign-in" title="When you can’t sign in to an AI">
        <p>
          You sign in to an AI in{" "}
          <strong className="font-semibold">Settings</strong> under{" "}
          <strong className="font-semibold">AI accounts</strong>. This is your
          Claude or ChatGPT account, not your garam account.
        </p>
        <Topic id="ai-sign-in-browser">The browser doesn’t open</Topic>
        <p>
          Choose{" "}
          <strong className="font-semibold">Open the browser again</strong>{" "}
          where you started the sign-in. When you’re making a bot, it may say{" "}
          <strong className="font-semibold">Open the sign-in page again</strong>
          .
        </p>
        <Topic id="ai-sign-in-code">“That code did not work”</Topic>
        <p>
          Claude shows a code after you sign in in the browser. Choose{" "}
          <strong className="font-semibold">Open the browser again</strong> or{" "}
          <strong className="font-semibold">Open the sign-in page again</strong>{" "}
          to get a new code, copy all of it, and paste it into the app. After 10
          minutes, you’ll need to start the sign-in over.
        </p>
        <Topic id="ai-sign-in-codex">Codex sign-in doesn’t finish</Topic>
        <p>
          If you’ve signed in in the browser but the app hasn’t changed, choose{" "}
          <strong className="font-semibold">Use a code instead</strong>.
        </p>
        <Topic id="ai-sign-in-again">The app asks you to sign in again</Topic>
        <p>
          Your sign-in has expired. In{" "}
          <strong className="font-semibold">Settings</strong> under{" "}
          <strong className="font-semibold">AI accounts</strong>, choose{" "}
          <strong className="font-semibold">Sign in</strong> for that account.
        </p>
      </Part>
      <Part id="bot-not-answering" title="When a bot doesn’t answer">
        <p>
          Your bots work on your computer. First check that it’s on and
          connected to the internet. Then look at the bot’s state in{" "}
          <strong className="font-semibold">My bots</strong>.
        </p>
        <Topic id="bot-service-off">“The bot service on this PC is off”</Topic>
        <p>
          Choose <strong className="font-semibold">Turn it back on</strong>.
          Messages you’ve sent aren’t lost. They wait until it’s on.
        </p>
        <Topic id="bot-paused">“Paused”</Topic>
        <p>
          In <strong className="font-semibold">My bots</strong>, choose{" "}
          <strong className="font-semibold">…</strong> next to the bot, then{" "}
          <strong className="font-semibold">Start</strong>. The bot then reads
          the messages you sent in chat while it was paused.
        </p>
        <Topic id="bot-limit">“Usage limit reached”</Topic>
        <p>
          Your AI account has no usage left for now. The bot goes back to work
          at the time the app shows. If you’ve already added another account,
          you can switch to it in{" "}
          <strong className="font-semibold">Settings</strong> under{" "}
          <strong className="font-semibold">AI accounts</strong>.
        </p>
        <Topic id="bot-sign-in">The app says the bot needs a sign-in</Topic>
        <p>
          See{" "}
          <a className="underline" href="#ai-sign-in">
            When you can’t sign in to an AI
          </a>
          .
        </p>
        <Topic id="bot-failed-answer">“Couldn’t answer this”</Topic>
        <p>
          Choose <strong className="font-semibold">Send again</strong> on that
          message. If you don’t see it, send a new message.
        </p>
        <Topic id="bot-stuck">“Not responding” or “Failed to start”</Topic>
        <p>
          If you restart the bot, it starts its current task over, and anything
          it hasn’t saved is lost. If that’s all right, choose{" "}
          <strong className="font-semibold">Restart…</strong> in the bot’s
          settings. If it still doesn’t work,{" "}
          <a className="underline" href="#contact">
            contact us
          </a>
          .
        </p>
        <Topic id="bot-organization">
          An organization’s bot doesn’t answer
        </Topic>
        <p>
          An organization’s bots work on the computer of the member who runs
          them, or on the organization’s servers. Tell that member or an
          administrator of the organization.
        </p>
      </Part>
      <Part id="contact" title="Contact us">
        <p>
          If nothing here helps, email{" "}
          <a className="underline" href="mailto:support@garam.sh">
            support@garam.sh
          </a>
          . These details help us find the problem sooner:
        </p>
        <List>
          <li>What you were trying to do, and what happened</li>
          <li>The exact words on the screen, or a screenshot</li>
          <li>Your computer’s operating system and version</li>
          <li>
            Your garam version, if{" "}
            <strong className="font-semibold">Settings</strong> shows it under{" "}
            <strong className="font-semibold">This computer</strong>
          </li>
        </List>
        <p>
          Don’t send passwords, sign-in codes or API keys. If a screenshot shows
          one, cover it.
        </p>
      </Part>
    </LegalPage>
  );
}
