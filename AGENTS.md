# AGENTS.md

Contributor guide for agents working in DaniFdz/bnb-cli.

## Package layout

| Path | What it does |
| --- | --- |
| `cmd/bnb` | Entry point, flag parsing, text and table output |
| `internal/httpcache` | HTTP client with disk cache, per-host pacing, status errors |
| `internal/airbnb` | URL building, HTML to JSON extraction for search and room pages |
| `skills/bnb` | Embedded skill text that `bnb skill` prints |
| `e2e` | Opt-in live smoke test against Airbnb |
| `scripts/install.sh` | Release installer |
| `assets/` | Committed repo artwork: README banner, GitHub social preview, square icon (`assets/build/README.md` explains regeneration) |
| `.github/workflows` | CI and release |

## Hard constraints

- The CLI never launches a browser. Every field comes from a plain HTTP response.
- Zero third-party Go dependencies. `go.mod` stays bare and there is no `go.sum`.
- Keep per-host spacing at 2 seconds or more, and write cache files atomically (temp file, then rename).
- Never retry in a loop when Airbnb blocks a request. Return `ErrBlocked` and stop.
- If a change touches commands, flags, output fields, or the data traps below, update `skills/bnb/SKILL.md` and `README.md` in the same change. The skill is compiled into the binary, so a stale skill ships inside the release.

## Data invariants and Airbnb quirks

- The page state lives in `<script id="data-deferred-state-0">`. That attribute is not always in the same place in the tag, and a page can carry several matching tags, so scan every match and take the first one whose `niobeClientData` yields entries.
- A soft block returns HTTP 200 with a decoy page: no state island, or an island without `staysSearch`. Report that as `ErrBlocked`. Never treat it as a search with zero results.
- HTTP 410 or 404 on a room URL means the listing is gone. Wrap it as `ErrNotFound`.
- `demandStayListing.id` is base64 and can carry a prefix such as `Room:123456`. Decode standard and URL-safe base64, then keep the numeric tail. Plain numeric ids pass through.
- `price_min` and `price_max` filter nightly rates. Stay totals only come from search with dates, and the quote window can differ from the requested dates.
- Boolean query parameters are written as `=true` (`superhost=true`, `ib=true`), never as bare flags.
- Search URLs use `checkin` and `checkout`. Room URLs use `check_in` and `check_out`.
- A room page has no live pricing over plain HTTP. `RoomDetail.PriceNote` carries that message, and search is the only source of prices.

## Build and test

```sh
go build -o bnb ./cmd/bnb
gofmt -l .
go vet ./...
go test -race -count=1 ./...
sh -n scripts/install.sh
```

The live smoke test is opt-in and needs network access. It searches Barcelona for a 3-night window about 10 days out, reads the first listing, and checks that a fake room id returns `ErrNotFound`:

```sh
BNB_E2E=1 go test -v ./e2e
```

## Release

```sh
git tag v0.2.0
git push origin v0.2.0
```

The tag runs the tests, cross-compiles `CGO_ENABLED=0` binaries for linux and darwin on amd64 and arm64, writes `checksums.txt`, and publishes the GitHub release. To republish an existing tag, run the release workflow manually with `release_tag` set; it uploads with `--clobber`.
