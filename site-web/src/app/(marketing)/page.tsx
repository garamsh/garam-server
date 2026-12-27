import type { Metadata } from "next";
import Image from "next/image";
import Link from "next/link";

import { languageAddress } from "@/lib/locale";
import { readAddressLocale, readLocale } from "@/lib/locale-server";
import { pageMetadata } from "@/lib/page-metadata";
import { PITCH } from "@/lib/pitch";

import { DownloadButton } from "./_components/download-button";
import { LandingTour } from "./_components/landing/tour";
import { WORDS } from "./_components/landing/words";

/** Head metadata in the visitor's language; Next.js reads it by name. */
export async function generateMetadata(): Promise<Metadata> {
  const locale = await readLocale();
  return pageMetadata({
    path: languageAddress("/", await readAddressLocale()),
    locale,
    title: "garam",
    description: PITCH[locale],
  });
}

const WRAP = "mx-auto w-(--site-wrap)";
const SECTION_TITLE =
  "font-heading leading-[1.16] tracking-[-0.035em] text-balance";
const CARD_TITLE =
  "text-[clamp(21px,1.5vw,27px)] font-semibold tracking-[-0.02em]";

/**
 * The public front door (ADR-0454): the sentence and the download, the
 * work done in the desktop app step by step, where everything is kept,
 * and the download again. A first-time visitor starts by installing the
 * desktop app, which is where a bot is made (ADR-0358).
 */
export default async function LandingPage() {
  const [locale, address] = await Promise.all([
    readLocale(),
    readAddressLocale(),
  ]);
  const words = WORDS[locale];
  const download = languageAddress("/download", address);
  const { company, last } = words;
  return (
    <div className="text-[17px] leading-[1.6] break-keep">
      <LandingTour words={words} href={download} />
      <section className="bg-(--landing-deep) py-[clamp(80px,10vw,170px)] text-(--landing-on-deep)">
        <div className={WRAP}>
          <div className="grid grid-cols-2 items-end gap-x-16 gap-y-6 max-[1000px]:grid-cols-1">
            <h2
              className={`${SECTION_TITLE} text-[clamp(32px,3.5vw,64px)] font-[670]`}
            >
              {company.title}
            </h2>
            <p className="max-w-[34em] text-(--landing-on-deep-muted)">
              {company.lead}
            </p>
          </div>
          <div className="mt-[clamp(48px,5.5vw,100px)] grid grid-cols-[minmax(0,1fr)_minmax(0,1.15fr)_minmax(0,1fr)] max-[1000px]:grid-cols-1 max-[1000px]:gap-y-11">
            {company.places.map((place) => (
              <section
                key={place.name}
                className="px-[clamp(20px,3vw,56px)] first:pl-0 last:pr-0 not-first:border-l not-first:border-white/22 max-[1000px]:px-0 max-[1000px]:not-first:border-0"
              >
                <h3 className={`${CARD_TITLE} mb-[22px]`}>{place.name}</h3>
                <ul>
                  {place.items.map((item) => (
                    <li
                      key={item}
                      className="border-t border-white/16 py-[13px] text-[17.5px]"
                    >
                      {item}
                    </li>
                  ))}
                </ul>
                <p className="mt-5 text-base text-(--landing-on-deep-muted)">
                  {place.note}
                </p>
                {place.name === "garam.sh" && (
                  <Link
                    href={company.details.href}
                    className="mt-2.5 inline-block rounded-md py-1 text-base underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-current"
                  >
                    {company.details.label}
                  </Link>
                )}
              </section>
            ))}
          </div>
          <div className="mt-[clamp(56px,6vw,110px)] grid grid-cols-2 gap-x-16 gap-y-8 border-t border-white/22 pt-[clamp(36px,3.5vw,60px)] max-[1000px]:grid-cols-1">
            {company.rules.map((rule) => (
              <div key={rule.title}>
                <h3 className={CARD_TITLE}>{rule.title}</h3>
                <p className="mt-2 max-w-[34em] text-(--landing-on-deep-muted)">
                  {rule.body}
                </p>
              </div>
            ))}
          </div>
        </div>
      </section>
      <section className="py-[clamp(80px,9vw,150px)] text-center">
        <div className={WRAP}>
          {["jin", "loa", "kai"].map((bot) => (
            <Image
              key={bot}
              src={`/landing/${bot}.webp`}
              alt=""
              width={92}
              height={92}
              unoptimized
              className="-mx-1 inline-block align-bottom"
            />
          ))}
          <h2
            className={`${SECTION_TITLE} mt-[26px] text-[clamp(34px,3.5vw,64px)] font-[680]`}
          >
            {last.title}
          </h2>
          <p className="mx-auto mt-3.5 mb-[30px] max-w-[36em] text-muted-foreground">
            {last.body}
          </p>
          <DownloadButton
            href={download}
            label={words.download}
            className="max-[1000px]:w-full"
          />
        </div>
      </section>
    </div>
  );
}
