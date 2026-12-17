# ADR 0256: platform-web takes its language from one cookie, then the browser, and words its screens from one catalogue

> Status: accepted
> Date: 2026-12-13

Drafted for #2779 (the organization's registered-bot screens), where the
console had to say a sentence in Korean and had nowhere to keep one.
[web-app.md](../web-app.md) §Visual system says Korean and English are
equally first-class; until now the console had no way to be either.
Moving the rest of the console onto this is #2793.

## Context

- **No language existed.** The root layout hard-coded `lang="en"`, and
  no page, component or action chose words by language. A screen that
  needed Korean could only carry its own mechanism, and the next one
  would have copied it.
- **garam-desktop already decided this for itself.** Its words are a
  record in English, Korean is a record of every English key so a
  missing word fails the type check, and the choice is `en`, `ko` or
  `system` ([desktop-app.md](../desktop-app.md) §Language). The console
  is a browser and has no account preference to read yet.

## Decision

1. **One source of the language.** The `garam-locale` cookie, where it
   holds `en` or `ko`; else the first `Accept-Language` entry naming
   Korean or English; else English. `resolveLocale` is that rule
   (`src/lib/locale.ts`) and `readLocale` reads it for a request
   (`src/lib/locale-server.ts`). The root layout sets `<html lang>` from
   it.
2. **One catalogue.** `src/lib/messages/` holds the words as flat keys in
   desktop's style (`registeredBots.title`), one file of English and one
   of Korean for each area, merged in `en.ts` and `ko.ts`. Korean is a
   `Record` of every English key, so a missing word fails the type check;
   a test fails a Korean word with no Korean in it and a slot (`{name}`)
   the English does not have. `translator(locale)` answers a word with
   its slots filled. A Server Action that words a refusal itself reads
   the language with `readLocale`; a client component reads the
   language from the `LocaleProvider` the root layout mounts
   (`useTranslator`), so a shared component words itself without each
   page passing `locale` down. A component that already receives
   `locale` as a prop may build its own `translator` from it; a
   function does not cross the server/client boundary.
3. **The person chooses in the account menu.** A language control sets
   the cookie for a year through the `setLocale` Server Action, which
   refuses a value that is not a language and redraws the console. No
   preference is kept with the account here: a person on another browser
   starts from that browser's language.
4. **A screen is worded through the catalogue or it is English.** There
   is no third mechanism. Names a person or an organization wrote are
   shown as written.

## Not decided here

- Moving the rest of the console, the shared components' own text and
  the server's refusal copy onto it: #2793. Until then a Korean page
  shows English where those speak.
- Keeping the choice with the account, as garam-desktop does
  (`preferences.language`). It needs a decision on whether the console
  and the desktop share one value.
- **Words for the server's refusals.** The SDK (`@garam/platform-sdk-ts`)
  keeps returning the server's error code and its cause and carries no
  language. The page words a refusal by that code through the catalogue,
  as garam-desktop does with `error.<code>`. The SDK's own sentences in
  `refusal-copy.ts` move to catalogue keys under #2793.
- site-web, which has its own pages and is not read here.

## Consequences

- Every request reads the cookie and `Accept-Language`, so a page is
  rendered for the request and not cached across languages. The console
  was already per-session and dynamic.
- The registered-bot screens and the account menu's language control are
  the first words in the catalogue.
- Adding a word means adding its key to the English file and the Korean
  record in one change.

## Signs the decision was wrong

- A person who chose a language on one browser asks why another browser
  does not keep it. Then the account holds the choice and the cookie is
  its first-screen copy, as in the desktop.
- Two areas of the console need the same word with different meanings
  in Korean, and the flat key space forces one wording. Then the key
  carries the area, as it already does.
