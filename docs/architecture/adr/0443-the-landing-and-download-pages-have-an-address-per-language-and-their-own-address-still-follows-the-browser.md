# ADR 0443: The landing and download pages have an address per language, and their own address still follows the browser

> Status: accepted
> Date: 2026-12-27

It amends
[ADR-0361](./0361-a-screens-one-filled-button-takes-no-colour-and-the-site-speaks-the-browsers-language.md)
in how the landing and download pages are addressed (decision 2).

## Context

- ADR-0361 serves `/` and `/download` in the browser's language, one
  address for both languages.
- Google's page on locale-adaptive pages says its crawler sends no
  `Accept-Language` and recommends an address per language, and its page
  on localized versions asks each to name itself and the others in
  `hreflang`. The Korean landing and download pages had no address the
  crawler could read.
- The privacy page and the terms already had an address per language.

## Decision

1. **`/en`, `/ko`, `/en/download` and `/ko/download` are added.** Each
   is served in the language it names, whatever the browser asks for.
   `/` and `/download` go on following the browser. No request is sent
   to another language's address for the browser's language.
2. **The three addresses of a page name each other and themselves in
   `hreflang`, and the unprefixed one is `x-default`.** The privacy
   page and the terms name both languages the same way, `/previous` and
   `/upcoming` each among its own version, with the English address as
   `x-default`.
3. **Every address is its own canonical, `/` among them.** Google's
   page on consolidating duplicate URLs asks a page with `hreflang` for
   a canonical in the same language, and `/` has no one language: it
   answers Korean to a Korean browser. A canonical from `/` to `/en`
   would call the `x-default` address a duplicate of the English one.
   The documents read for this do not state the case of an `x-default`
   that follows the browser; this is inferred from them.
4. **The public header carries one link to the page in the other
   language, and links within the public pages keep the language the
   address names.** It loads the page anew, since a navigation inside
   the app keeps the header and `<html lang>` it leaves.
5. **Sign-in, registration and `/abuse` keep one address.** `sitemap.xml`
   lists every address with its `hreflang` set.

## Consequences

- Sign-in and registration follow the browser, so a person who chose
  the other language on the landing meets the browser's there.
- A page added with an address per language is added to
  `LANGUAGE_PAGES` (`site-web/src/lib/locale.ts`).

## Signs the decision was wrong

- Search Console reports `/en` as the canonical it chose for `/`, or
  drops the `hreflang` set.
- A person who chose a language reports sign-in answering in the other.

## Rejected alternatives

- **`/` as the English page, `/ko` alone added.** A Korean browser
  asking for `/` would read English or be sent elsewhere.
- **A canonical from `/` to `/en`.** Decision 3.
- **A `[lang]` route segment.** ADR-0361 rejected it, and the sitemap
  takes no dynamic segment.
- **A language cookie or query on sign-in.** The site holds no language
  setting of a person (ADR-0361).
