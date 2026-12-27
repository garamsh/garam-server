import {
  ArrowUpIcon,
  BookOpenIcon,
  BotIcon,
  ChevronLeftIcon,
  ChevronsUpDownIcon,
  CircleArrowRightIcon,
  CircleCheckIcon,
  FileIcon,
  InboxIcon,
  MessageCircleIcon,
  NotebookTextIcon,
  PlusIcon,
  SearchIcon,
  UsersIcon,
  type LucideIcon,
} from "lucide-react";
import Image from "next/image";
import type { ReactNode } from "react";

import type { AppWords } from "./words";

type Bot = "loa" | "jin" | "kai";

function Face({ bot, online }: { bot: Bot; online?: boolean }) {
  return (
    <span className="face">
      <Image
        src={`/landing/${bot}.webp`}
        alt=""
        width={144}
        height={144}
        unoptimized
      />
      {online && <i />}
    </span>
  );
}

function Row({ icon: Icon, label }: { icon: LucideIcon; label: string }) {
  return (
    <div className="nav">
      <Icon />
      {label}
    </div>
  );
}

/**
 * The desktop app as HTML, at the moment `t` of the sample work, a number
 * from 0 (nothing said yet) to 4 (the result written up): each part is
 * drawn from the time it first stands. It is decoration to a screen
 * reader and nothing in it takes focus.
 */
export function AppWindow({ words: w, t }: { words: AppWords; t: number }) {
  // A part opens at `from`; one of an earlier step is marked old, which a
  // phone's stacked picture of one step leaves out.
  const part = (from: number, children: ReactNode) => (
    <div
      className={`grow${t >= from ? " v" : ""}${from < Math.floor(t) ? " old" : ""}`}
    >
      <div>{children}</div>
    </div>
  );
  const fade = (name: string, shown: boolean) =>
    `fade ${name}${shown ? " v" : ""}`;
  const done = t >= 2;
  const task = (index: 0 | 1, bot: Bot) => (
    <div className="task">
      <div>
        {done ? <CircleCheckIcon /> : <CircleArrowRightIcon />}
        <b>{w.tasks[index]}</b>
        <small>{done ? w.done : w.delivered}</small>
      </div>
      <div>
        <Face bot={bot} />
        {w.assigned[index]}
      </div>
    </div>
  );
  return (
    <div className="win" aria-hidden="true">
      <div className="side">
        <div className="org">
          <i>{w.organization[0]}</i>
          {w.organization}
          <ChevronsUpDownIcon />
        </div>
        <div className="find">
          <SearchIcon />
          {w.find}
        </div>
        <div className="heading">{w.mine}</div>
        <div className="nav current">
          <MessageCircleIcon />
          {w.chat}
        </div>
        {(["loa", "jin", "kai"] as const).map((bot) => (
          <div key={bot} className={`bot${bot === "loa" ? " on" : ""}`}>
            <Face bot={bot} online />
            <div>
              <b>{w[bot]}</b>
              <small>{bot === "loa" ? w.myBot : w.devTeam}</small>
            </div>
          </div>
        ))}
        <Row icon={InboxIcon} label={w.inbox} />
        <Row icon={BotIcon} label={w.myBots} />
        <Row icon={FileIcon} label={w.documents} />
        <Row icon={BookOpenIcon} label={w.skills} />
        <div className="rule-line" />
        <div className="heading">{w.organizationMenu}</div>
        <Row icon={UsersIcon} label={w.teams} />
        <Row icon={NotebookTextIcon} label="Cowork" />
        <div className="me">
          <i>{w.me[0]}</i>
          {w.me}
        </div>
      </div>
      <div className="main">
        <div className="top">
          <Face bot="loa" online />
          <div>
            <b>{w.loa}</b>
            <small>{w.myBot}</small>
          </div>
        </div>
        <div className="log">
          <div>
            {part(
              0.42,
              <div className="turn mine">
                <div>{w.ask}</div>
              </div>,
            )}
            {part(0.74, <div className="turn">{w.handOver}</div>)}
            {part(
              1.08,
              <div className="turn tasks">
                {task(0, "jin")}
                {task(1, "kai")}
              </div>,
            )}
            {part(2.05, <div className="turn">{w.report}</div>)}
            {part(
              2.3,
              <div className="turn">
                <div className="ask">
                  <b>{w.question}</b>
                  <div>
                    <span className={t >= 2.72 ? "picked" : undefined}>
                      {w.choices[0]}
                    </span>
                    <span>{w.choices[1]}</span>
                    <span>{w.writeOwn}</span>
                  </div>
                </div>
              </div>,
            )}
            {part(3.05, <div className="turn">{w.result}</div>)}
          </div>
        </div>
        <div className="composer">
          <div className="line">
            <span className={fade("ph", t < 0.12)}>{w.placeholder}</span>
            <span className={fade("typed", t >= 0.12 && t < 0.42)}>
              {w.ask}
            </span>
            <span className={fade("ph", t >= 0.42)}>{w.placeholder}</span>
          </div>
          <div className="bar">
            <PlusIcon />
            <span>
              <ArrowUpIcon />
            </span>
          </div>
        </div>
      </div>
      <div className={`panel${t >= 3.3 ? " v" : ""}`}>
        <div>
          {t >= 3.6 ? (
            <>
              <div className="panel-head">
                <ChevronLeftIcon />
                <span className="title">{w.document}</span>
                <span className="button">{w.openDocument}</span>
              </div>
              <div className="page">
                <h4>{w.document}</h4>
                <small>{w.byline}</small>
                <p>{w.summary}</p>
                <dl>
                  {w.facts.map(([name, value]) => (
                    <div key={name}>
                      <dt>{name}</dt>
                      <dd>{value}</dd>
                    </div>
                  ))}
                </dl>
              </div>
            </>
          ) : (
            <>
              <div className="panel-head">
                <span className="title">{w.thisChat}</span>
              </div>
              <div className="made">
                <small>{w.madeHere}</small>
                <div>
                  <FileIcon />
                  <span className="title">{w.document}</span>
                </div>
              </div>
            </>
          )}
        </div>
      </div>
    </div>
  );
}
