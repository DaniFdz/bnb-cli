![bnb — search Airbnb stays and read listing details from the terminal: nightly prices, ratings, amenities and house rules over plain HTTP](assets/hero.png)

# bnb

Read-only Go CLI to search Airbnb stays and inspect listing details over plain HTTP. No browser, no API key, no third-party Go dependencies.

## Install

From a checkout:

```sh
sh scripts/install.sh
```

The installer downloads the latest release for linux or darwin on amd64 or arm64, verifies the SHA-256 against `checksums.txt`, and puts `bnb` in `~/.local/bin`. Set `BNB_INSTALL_DIR` to change the target directory. Set `GH_TOKEN` or `GITHUB_TOKEN` to download while the repository is private; unauthenticated installs work once it is public.

With the Go toolchain:

```sh
go install github.com/DaniFdz/bnb-cli/cmd/bnb@latest
```

Or build the checkout:

```sh
go build -o bnb ./cmd/bnb
```

## Update

```sh
bnb update            # install the latest release over this binary
bnb update --check    # only report: up to date, or which release is newer
bnb update --force    # reinstall the current release (or replace a local build)
```

`update` reads the latest GitHub release, downloads `bnb_<version>_<os>_<arch>.tar.gz`, verifies its SHA-256 against that release's `checksums.txt`, and replaces the running binary atomically. A checksum mismatch installs nothing.

It refuses to touch a binary that was not built from a release (`go build` and `go install` leave the version at `dev`) unless you pass `--force`, because that build is yours and overwriting it loses it; `--check` still reports the latest release in that case. The new binary is written next to the old one, so an install under `/usr/local/bin` needs the permissions to match.

## Commands

```sh
bnb search "Barcelona" --checkin 2026-06-01 --checkout 2026-06-05
bnb search "Lisbon, Portugal" --max-price 120 --bedrooms 1 --superhost --json
bnb search --bounds 41.36,2.10,41.42,2.20 --checkin 2026-06-01 --checkout 2026-06-05
bnb show 16449601
bnb show https://www.airbnb.com/rooms/16449601 --checkin 2026-06-01 --checkout 2026-06-05
bnb amenities
bnb skill
bnb update --check
bnb --version
```

`search` takes a location or a `--bounds sw_lat,sw_lng,ne_lat,ne_lng` rectangle, plus stay filters (`--checkin`, `--checkout`, `--adults`, `--children`, `--infants`, `--pets`, `--bedrooms`, `--beds`, `--baths`), nightly price bounds (`--min-price`, `--max-price`, `--currency`), quality filters (`--room-type`, `--amenity`, `--superhost`, `--guest-favorite`, `--instant-book`, `--flexible-cancel`), and output controls (`--pages`, `--cursor`, `--sort`, `--limit`).

`show` accepts a numeric room id or a full Airbnb room URL and returns amenities, house rules, host details, capacity, rating breakdowns, and photos.

`amenities` lists the amenity names and Airbnb ids this build knows about, for use with `--amenity`. `skill` prints the embedded agent skill as Markdown. `--version` or `-v` prints the build version.

Run `bnb <command> --help` for every flag and an example.

## JSON output

Add `--json` before or after the subcommand:

```sh
bnb --json search "Barcelona" --checkin 2026-06-01 --checkout 2026-06-05
bnb search "Barcelona" --max-price 150 --json
```

In JSON mode a failure writes one `{"error": "..."}` object to stdout and exits non-zero. Without it, errors go to stderr.

## Safeguards

- Responses are cached on disk, so a repeated query costs one request. `--no-cache` bypasses the cache; leave it off when Airbnb is already challenging requests.
- Requests to the same host are spaced at least 2 seconds apart, and cache writes are atomic.
- When Airbnb soft blocks a request, the CLI reports `blocked by Airbnb bot protection` instead of returning an empty search. It does not retry in a loop.
- `--min-price` and `--max-price` filter nightly rates, never stay totals. A missing rating or price means Airbnb did not report it, not zero.
- `bnb show` never returns live prices. Use `bnb search` with dates and match the listing by id or URL.
- The tool is read only. It never books, holds dates, or signs in. Booking happens on airbnb.com.

## Contributing

See [AGENTS.md](AGENTS.md) for the package layout, the data quirks, and how to build, test, and release.
