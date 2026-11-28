# Localization

The engine has three initial catalog IDs: en (English), bn (Bengali), ar (Arabic). Catalogs are in internal/content/locales.json, and the bounded registry in locales.go defines canonical ordering. These are development fixtures, not a complete set of translated portfolio pages.

- Explicit canonical locale paths /en/, /bn/, /ar/ and their blog/search/article routes take precedence over Accept-Language. Unknown locales and missing article translations return 404, including scheduled translations outside their windows.
- Root and /blog negotiate via golang.org/x/text language matching. Confident regional matches such as bn-BD and ar-SA select the matching catalog; unsupported, malformed or absent input falls back to en. An explicit ?lang=en|bn|ar on these entry points wins; an unknown explicit code returns 400. English root remains the original SSG fixture; other negotiated languages redirect to localized landing pages. Localized landings are currently SSR. Redirects are no-store, preserve privacy namespace and a valid view parameter, and do not copy arbitrary query strings. Accept-Language is included in Vary on negotiated entry points.
- Localized navigation, footer preferences, search labels, empty results, article counts and landing content. Language links lead to localized blog listings, not speculative translated article URLs. Privacy links preserve the locale but intentionally navigate to the locale landing. English-only SSR/hybrid demos and status remain English. Article metadata/source translations are authored independently, not machine-translated.
- HTML lang and dir attributes, native bidirectional text handling, logical CSS, isolated language labels and LTR code/math CSS in RTL documents. No JavaScript or downloaded font dependency. Firefox screenshot captured but visual RTL, accessibility and old-client support need further qualification.
- x/text CLDR cardinal plural rules and localized integer formatting, with translated result-count templates. Gregorian publication dates in UTC use catalog month names and localized digits; no inferred visitor timezone. Date formatting is not a general CLDR calendar/timezone service.
- Search uses NFC, Unicode case folding, common Bengali/Arabic/Persian decimal digits mapped to ASCII, and Arabic-only removal of selected diacritics/tatweel. Bengali vowel marks retained. Build and query use the same locale-aware tokenization. Exact-word AND search now ranks results by the number of distinct matching normalized title terms; canonical entry order breaks ties. No stemming, dictionary segmentation or fuzzy matching.
- Full translation coverage, additional catalogs, message-level fallback/validation, locale-aware advanced component strings, localized static landings, canonical/hreflang publication-aware links and feeds remain pending. New locale requires adding catalog, registry code and actual translated content. Bundle version 5 requires regeneration.

## Catalog validation and search (milestone 32)

Catalog startup validation now rejects unknown/duplicate JSON fields,
missing supported locales or required labels, invalid directions,
missing/empty months and invalid plural categories/patterns. Existing
English/Bengali/Arabic catalog bytes and normal translations are unchanged.
This is validation of the current required catalog, not full per-message
fallback or automatic translation.

Search intersects the shortest sorted posting list with the remaining
distinct query terms. Existing publication, indexability and locale
checks run before ranking. A derived title posting index is built once
at bundle load, without changing the on-disk package format; old packages
remain readable. Bounded score buckets return at most 50 results with
title matches first and stable original order within each score.
No title term means a body-only match; no partial AND relaxation.
Title ranking adds an in-memory derived index whose low-resource cost
has not been separately requalified. API and HTML use the same search.

## Translation publishing and preview (milestones 40–41)

A translation may now be independently held as draft/preview, with
release inheriting the article's global state and effective window.
The separate authenticated development preview provides localized
en/bn/ar notices and correct language/direction. See
[PUBLISHING.md](PUBLISHING.md). This does not add catalogs, full
component localization or message fallback.
