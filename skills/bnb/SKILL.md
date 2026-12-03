---
name: bnb
description: >
  Use when the user asks about Airbnb stays, apartments, houses, short term
  rentals, nightly or total stay prices, guest ratings and reviews, amenities,
  house rules, host details, or pet and family capacity, or when they give an
  Airbnb room id or airbnb.com/rooms URL to inspect.
---

# bnb CLI

`bnb` searches Airbnb stays and reads listing details over plain HTTP with local disk caching. It is read only: it never books, holds dates, or signs in.

## Installing and running

Verify that `bnb` is installed and available (`bnb --version`). If it is not, install it from `github.com/DaniFdz/bnb-cli`. A release build updates itself with `bnb update`, and `bnb update --check` reports whether a newer release exists without touching the binary.

`bnb skill` prints this file from the binary, so it works offline and in any directory.

## Use `--json` in agent workflows

Add `--json` when you parse, rank, or summarize results, and omit it for formatted tables and cards. It works before or after the subcommand:

```sh
bnb --json search "Barcelona" --checkin 2026-06-01 --checkout 2026-06-05
bnb search "Barcelona" --max-price 150 --json
```

In JSON mode a failure writes one `{"error": "..."}` object to stdout and exits non-zero. That includes a bad flag, an unknown command, a missing location, a listing that does not exist, and a blocked request. Without `--json`, errors go to stderr.

## Where flags go

Flags are accepted before the subcommand and after the positional arguments:

```sh
bnb --no-cache show 16449601
bnb search Barcelona --max-price 150 --superhost --json
```

A flag that takes a value consumes exactly one following argument unless you write `=` (`--max-price=150`). Write boolean flags as `--superhost`, `--superhost=true`, or `--superhost=false`, not `--superhost false`. The last setting wins. A standalone `--` ends flag parsing.

`--room-type` and `--amenity` take comma separated values and can also be repeated: `--amenity wifi,kitchen --amenity pool`.

## Commands

Run `bnb --help` for the command list, and `bnb <command> --help` for its flags, defaults, and an example.

### 1. Search stays

```sh
bnb search "Barcelona" --checkin 2026-06-01 --checkout 2026-06-05 --json
bnb search "Lisbon, Portugal" --max-price 120 --bedrooms 1 --superhost --json
bnb search --bounds 41.36,2.10,41.42,2.20 --checkin 2026-06-01 --checkout 2026-06-05 --json
bnb search "Barcelona" --amenity wifi,kitchen --room-type "Entire home/apt" --pages 2 --json
```

Give a location, or a `--bounds sw_lat,sw_lng,ne_lat,ne_lng` map rectangle instead. Stay filters: `--checkin`, `--checkout`, `--adults` (default 2), `--children`, `--infants`, `--pets`, `--bedrooms`, `--beds`, `--baths`. Price filters: `--min-price`, `--max-price` (nightly), `--currency` (default `EUR`). Quality filters: `--room-type`, `--amenity`, `--superhost`, `--guest-favorite`, `--instant-book`, `--flexible-cancel`.

`--pages` (1 to 3, default 1) sets how many result pages to fetch, `--cursor` continues from a previous run's next cursor, `--sort` takes `relevance` (default), `price`, or `rating`, and `--limit` caps the rows returned (0 means every fetched listing).

The pretty table prints ID, NAME, TOTAL, NIGHTLY, RATING, BADGES, and URL, then a footer with the result count, currency, and next cursor. JSON mode returns the request it sent, the heading, the result count, the currency, the listings, the next cursor, how many pages were fetched, the applied filters, and the search URL.

### 2. Inspect one listing

```sh
bnb show 16449601 --json
bnb show https://www.airbnb.com/rooms/16449601 --checkin 2026-06-01 --checkout 2026-06-05 --currency USD
```

Accepts a numeric room id or a full Airbnb room URL. Returns the title, overview, property and space type, description, overview items, person capacity, coordinates, rating with category and star breakdowns, guest-favorite flag, host details, pet policy, amenity groups, house rules, photos, and any price note. The request-shaping flags are `--checkin`, `--checkout`, `--adults` (default 2), and `--currency` (default `EUR`).

### 3. List built-in amenities

```sh
bnb amenities --json
bnb amenities
```

Prints every amenity name and Airbnb amenity id this build knows about. Use those names or ids with `bnb search --amenity`.

### 4. Print this skill

```sh
bnb skill
```

Prints this file as Markdown.

### 5. Version

```sh
bnb --version
bnb version --json
```

Prints `bnb <version>`, or `{"version": "..."}` in JSON mode, so you can check whether the CLI is already installed.

### 6. Update the binary

```sh
bnb update --check
bnb update
```

`--check` prints whether a newer release exists and changes nothing. `update` downloads the latest release archive for this OS and architecture, verifies its SHA-256 against the release `checksums.txt`, and replaces this binary. It refuses to run on a build with no release version (`dev` from `go build` or `go install`) unless `--force` is given, and it never installs anything whose checksum does not match. Both modes accept `--json`.

## How to read the output (mandatory rules)

1. **Price filters are nightly, and check quoted nights.**
   `--min-price` and `--max-price` filter on the nightly rate. Each result carries a stay total, a per-night figure, and the number of nights quoted. When dates are omitted or invalid/past, Airbnb falls back to its own per-listing date window, so always report `nights` alongside `price_total`. Never compare a stay total against a nightly filter.

2. **`bnb show` has no live prices.**
   Listing detail returns amenities, house rules, host, capacity, and rating breakdowns, not current availability or prices. When the user needs prices, run `bnb search` with dates and match the listing by id or URL. Treat the detail `price_note` as context, not a quote.

3. **Missing means not reported, never zero.**
   New listings often have no rating, no review count, and no price until dates are chosen. A `null` or absent field is not a bad rating and not a free stay. Say "not reported" instead of quoting `0`, and avoid ranking a listing with no rating as if it scored badly.

4. **A bot check or soft block is not a transient network error.**
   When Airbnb challenges the request, the error says so, or the response is a challenge page instead of listings. Do not retry in a tight loop: repeated attempts deepen the block. Keep the disk cache on (drop `--no-cache`), reduce `--pages`, wait before trying again, and report the block to the user instead of guessing prices.

5. **This tool is read only.**
   Always give the user the canonical `url` (`https://www.airbnb.com/rooms/<id>`) so they book on Airbnb itself. Never claim a listing is available, bookable, or held: availability is decided at booking time.

## Recommended workflows

- **"Find a place in <city> for <dates> for <n> people."**
  Run `bnb search "<city>" --checkin <in> --checkout <out> --adults <n> --json`. Rank by the per-night and stay-total fields, show the top three with rating, review count, the quoted nights, badges, and the canonical URL.
- **"Which of these is best for <budget>?"**
  Re-run `bnb search` with the same dates and add `--min-price`/`--max-price` as nightly bounds, then `--sort price` or `--sort rating`. Report what each filter changed.
- **"Does this listing take pets / fit six / have parking?"**
  Run `bnb show <id-or-url> --json` and answer from `person_capacity`, `pet_policy`, `amenity_groups`, and `rules`. Do not infer a pet policy from a missing field.
- **"Keep paging for more results."**
  Pass the previous run's next cursor with `--cursor` and the same filters, or raise `--pages` up to 3. If Airbnb rejects the cursor, restart the search with the same filters instead of editing it by hand.
