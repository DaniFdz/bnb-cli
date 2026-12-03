package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/DaniFdz/bnb-cli/skills/bnb"
)

type options struct {
	checkin, checkout, currency, bounds, cursor, sortBy string
	adults, children, infants, pets                     int
	minPrice, maxPrice                                  int
	minBedrooms, minBeds, minBaths                      int
	pages, limit                                        int
	roomTypes, amenities                                multi
	superhost, guestFavorite                            bool
	instantBook, flexibleCancel                         bool
	noCache, asJSON                                     bool
	updateCheck, updateForce                            bool
}

type multi []string

func (m *multi) String() string { return strings.Join(*m, ",") }

func (m *multi) Set(v string) error {
	for _, part := range strings.Split(v, ",") {
		if p := strings.TrimSpace(part); p != "" {
			*m = append(*m, p)
		}
	}
	return nil
}

type command struct {
	flags   *flag.FlagSet
	usage   string
	example string
	run     func(context.Context, *options, []string, io.Writer, io.Writer) error
}

func commandSet(opts *options) map[string]command {
	commands := make(map[string]command)
	add := func(name, usage, example string, run func(context.Context, *options, []string, io.Writer, io.Writer) error) *flag.FlagSet {
		fs := flag.NewFlagSet(name, flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		commands[name] = command{flags: fs, usage: usage, example: example, run: run}
		return fs
	}
	common := func(fs *flag.FlagSet) *flag.FlagSet {
		fs.BoolVar(&opts.noCache, "no-cache", false, "Bypass the disk cache (default: use cache)")
		fs.BoolVar(&opts.asJSON, "json", false, "Output JSON (default: text)")
		return fs
	}

	search := common(add("search", "[flags] <location>", `search "Barcelona" --checkin 2026-06-01 --checkout 2026-06-05 --max-price 150 --json`, runSearch))
	search.StringVar(&opts.checkin, "checkin", "", "Check-in date YYYY-MM-DD (give with --checkout to get prices)")
	search.StringVar(&opts.checkout, "checkout", "", "Check-out date YYYY-MM-DD (give with --checkin to get prices)")
	search.IntVar(&opts.adults, "adults", 2, "Number of adults")
	search.IntVar(&opts.children, "children", 0, "Number of children")
	search.IntVar(&opts.infants, "infants", 0, "Number of infants")
	search.IntVar(&opts.pets, "pets", 0, "Number of pets")
	search.IntVar(&opts.minPrice, "min-price", 0, "Minimum nightly price (not a stay total; 0 means no minimum)")
	search.IntVar(&opts.maxPrice, "max-price", 0, "Maximum nightly price (not a stay total; 0 means no maximum)")
	search.StringVar(&opts.currency, "currency", "EUR", "ISO currency code for prices (e.g. EUR, USD, GBP)")
	search.IntVar(&opts.minBedrooms, "bedrooms", 0, "Minimum bedrooms (0 means no minimum)")
	search.IntVar(&opts.minBeds, "beds", 0, "Minimum beds (0 means no minimum)")
	search.IntVar(&opts.minBaths, "baths", 0, "Minimum bathrooms (0 means no minimum)")
	search.Var(&opts.roomTypes, "room-type", "Room type, comma separated or repeated (e.g. \"Entire home/apt\",\"Private room\")")
	search.Var(&opts.amenities, "amenity", "Amenity name or id, comma separated or repeated (see: bnb amenities)")
	search.BoolVar(&opts.superhost, "superhost", false, "Only Superhost listings")
	search.BoolVar(&opts.guestFavorite, "guest-favorite", false, "Only Guest Favorite listings")
	search.BoolVar(&opts.instantBook, "instant-book", false, "Only instant-book listings")
	search.BoolVar(&opts.flexibleCancel, "flexible-cancel", false, "Only listings with flexible cancellation")
	search.StringVar(&opts.bounds, "bounds", "", "Map rectangle sw_lat,sw_lng,ne_lat,ne_lng (alternative to a location)")
	search.IntVar(&opts.pages, "pages", 1, "Result pages to fetch (1-3)")
	search.StringVar(&opts.cursor, "cursor", "", "Continue from a previous run's next cursor")
	search.StringVar(&opts.sortBy, "sort", "relevance", "Sort order: relevance, price, rating")
	search.IntVar(&opts.limit, "limit", 0, "Rows to print (0 means every fetched listing)")

	show := common(add("show", "[flags] <room-id-or-url>", "show 16449601 --checkin 2026-06-01 --checkout 2026-06-05", runShow))
	show.StringVar(&opts.checkin, "checkin", "", "Check-in date YYYY-MM-DD (shapes the request; detail has no live prices)")
	show.StringVar(&opts.checkout, "checkout", "", "Check-out date YYYY-MM-DD (shapes the request; detail has no live prices)")
	show.IntVar(&opts.adults, "adults", 2, "Number of adults")
	show.StringVar(&opts.currency, "currency", "EUR", "ISO currency code (e.g. EUR, USD, GBP)")

	amenities := add("amenities", "[flags]", "amenities --json", runAmenities)
	amenities.BoolVar(&opts.asJSON, "json", false, "Output JSON (default: table)")

	skill := add("skill", "[flags]", "skill", runSkill)
	skill.BoolVar(&opts.asJSON, "json", false, "Output JSON for errors only (default: text errors)")

	versionCmd := add("version", "[flags]", "version --json", runVersion)
	versionCmd.BoolVar(&opts.asJSON, "json", false, "Output JSON (default: text)")

	updateCmd := add("update", "[flags]", "update --check", runUpdate)
	updateCmd.BoolVar(&opts.updateCheck, "check", false, "Only report whether a newer release exists")
	updateCmd.BoolVar(&opts.updateForce, "force", false, "Reinstall even when this version is current or was built from source")
	updateCmd.BoolVar(&opts.asJSON, "json", false, "Output JSON (default: text)")

	return commands
}

func (c command) printHelp(w io.Writer) {
	fmt.Fprintf(w, "Usage: bnb %s %s\n\nFlags:\n", c.flags.Name(), c.usage)
	c.flags.SetOutput(w)
	c.flags.PrintDefaults()
	fmt.Fprintf(w, "\nExample:\n  bnb %s\n", c.example)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	var opts options
	commands := commandSet(&opts)
	flags, positional, asJSON := splitArgs(args, commands)

	if versionFlag(args) {
		return reportError(writeVersion(stdout, asJSON), asJSON, stdout, stderr)
	}

	var err error
	if len(positional) == 0 || positional[0] == "help" {
		root := flag.NewFlagSet("bnb", flag.ContinueOnError)
		root.SetOutput(io.Discard)
		root.Bool("json", false, "Output JSON")
		err = root.Parse(flags)
		if err == flag.ErrHelp || err == nil && len(positional) > 0 {
			printUsage(stdout)
			return nil
		}
		if err == nil {
			err = fmt.Errorf("missing command")
		}
	} else if cmd, ok := commands[positional[0]]; !ok {
		err = fmt.Errorf("unknown command %q", positional[0])
	} else {
		err = cmd.flags.Parse(flags)
		if err == flag.ErrHelp {
			cmd.printHelp(stdout)
			return nil
		}
		if err == nil {
			err = cmd.run(ctx, &opts, positional[1:], stdout, stderr)
		} else if !asJSON {
			cmd.printHelp(stderr)
		}
		return reportError(err, asJSON, stdout, stderr)
	}
	if !asJSON {
		printUsage(stderr)
	}
	return reportError(err, asJSON, stdout, stderr)
}

func reportError(err error, asJSON bool, stdout, stderr io.Writer) error {
	if err != nil {
		if asJSON {
			json.NewEncoder(stdout).Encode(map[string]string{"error": err.Error()})
		} else {
			fmt.Fprintf(stderr, "error: %v\n", err)
		}
	}
	return err
}

func splitArgs(args []string, commands map[string]command) (flags, positional []string, asJSON bool) {
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		if len(arg) < 2 || arg[0] != '-' {
			positional = append(positional, arg)
			continue
		}
		if arg == "--" {
			return flags, append(positional, args...), asJSON
		}
		flags = append(flags, arg)
		name, value, hasValue := strings.Cut(strings.TrimPrefix(arg[1:], "-"), "=")
		if name == "json" {
			if !hasValue {
				asJSON = true
			} else if b, err := strconv.ParseBool(value); err == nil {
				asJSON = b
			}
		}
		if !hasValue && len(args) > 0 && takesValue(lookupFlag(commands, positional, name)) {
			flags, args = append(flags, args[0]), args[1:]
		}
	}
	return flags, positional, asJSON
}

func lookupFlag(commands map[string]command, positional []string, name string) *flag.Flag {
	if len(positional) > 0 {
		if cmd, ok := commands[positional[0]]; ok {
			return cmd.flags.Lookup(name)
		}
	}
	for _, cmd := range commands {
		if f := cmd.flags.Lookup(name); f != nil {
			return f
		}
	}
	return nil
}

func takesValue(f *flag.Flag) bool {
	if f == nil {
		return false
	}
	b, ok := f.Value.(interface{ IsBoolFlag() bool })
	return !ok || !b.IsBoolFlag()
}

func versionFlag(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			return false
		}
		if arg == "-v" || arg == "--version" {
			return true
		}
	}
	return false
}

func writeVersion(w io.Writer, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(w).Encode(map[string]string{"version": version})
	}
	_, err := fmt.Fprintf(w, "bnb %s\n", version)
	return err
}

func runVersion(_ context.Context, opts *options, args []string, stdout, _ io.Writer) error {
	if len(args) > 0 {
		return fmt.Errorf("version takes no operands")
	}
	return writeVersion(stdout, opts.asJSON)
}

func runSkill(_ context.Context, _ *options, args []string, stdout, _ io.Writer) error {
	if len(args) > 0 {
		return fmt.Errorf("skill takes no operands")
	}
	_, err := io.WriteString(stdout, bnb.Content)
	return err
}
