package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/DaniFdz/bnb-cli/internal/airbnb"
)

func runCLI(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	var out, errOut bytes.Buffer
	err = run(context.Background(), args, &out, &errOut)
	return out.String(), errOut.String(), err
}

func TestCLIVersion(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--version"}, "bnb " + version + "\n"},
		{[]string{"-v"}, "bnb " + version + "\n"},
		{[]string{"version"}, "bnb " + version + "\n"},
		{[]string{"--json", "--version"}, `"version":"` + version + `"`},
		{[]string{"version", "--json"}, `"version":"` + version + `"`},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			out, stderr, err := runCLI(t, tc.args...)
			if err != nil || stderr != "" {
				t.Fatalf("run = %v, stderr = %q", err, stderr)
			}
			if !strings.Contains(out, tc.want) {
				t.Fatalf("stdout = %q, want it to contain %q", out, tc.want)
			}
			if strings.HasPrefix(tc.want, `"version"`) {
				var payload map[string]string
				if err := json.Unmarshal([]byte(out), &payload); err != nil || payload["version"] != version {
					t.Fatalf("want a JSON version object, got %q", out)
				}
			}
		})
	}
}

func TestCLISkillMatchesCanonicalFile(t *testing.T) {
	want, err := os.ReadFile("../../skills/bnb/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	out, stderr, err := runCLI(t, "--json", "skill")
	if err != nil || stderr != "" {
		t.Fatalf("run = %v, stderr = %q", err, stderr)
	}
	if out != string(want) {
		t.Fatalf("skill output differs from skills/bnb/SKILL.md: %d bytes, want %d", len(out), len(want))
	}
}

func TestCLIAmenities(t *testing.T) {
	out, stderr, err := runCLI(t, "amenities", "--json")
	if err != nil || stderr != "" {
		t.Fatalf("run = %v, stderr = %q", err, stderr)
	}
	var known []struct {
		Name string `json:"name"`
		ID   int    `json:"id"`
	}
	if err := json.Unmarshal([]byte(out), &known); err != nil {
		t.Fatalf("want a JSON amenity list, got %q", out)
	}
	if len(known) < 10 {
		t.Fatalf("want the built-in amenity catalog, got %d entries", len(known))
	}
	seen := map[string]int{}
	for _, amenity := range known {
		seen[amenity.Name] = amenity.ID
	}
	if seen["wifi"] == 0 {
		t.Fatalf("want wifi in the catalog, got %q", out)
	}

	out, _, err = runCLI(t, "amenities")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "NAME") || !strings.Contains(out, "wifi") || !strings.Contains(out, "--amenity") {
		t.Fatalf("want a table with a usage note, got %q", out)
	}
}

func TestCLIFlagPlacement(t *testing.T) {
	for _, tc := range []struct {
		args   []string
		reason string
	}{
		{[]string{"search", "Barcelona", "--pages", "9", "--json"}, "--pages must be between 1 and 3"},
		{[]string{"--pages", "9", "search", "Barcelona", "--json"}, "--pages must be between 1 and 3"},
		{[]string{"--json", "search", "Barcelona", "--sort", "bogus"}, "--sort must be relevance, price, or rating"},
		{[]string{"search", "--json", "Barcelona", "--amenity", "no-such-amenity"}, `unknown amenity "no-such-amenity"`},
		{[]string{"search", "Barcelona", "--json", "--bounds", "1,2,3"}, "bounds must be sw_lat,sw_lng,ne_lat,ne_lng"},
		{[]string{"search", "Barcelona", "--bounds", "1,2,3", "--json"}, "bounds must be sw_lat,sw_lng,ne_lat,ne_lng"},
		{[]string{"show", "--checkin", "bad", "--checkout", "2026-06-05", "16449601", "--json"}, "invalid --checkin"},
		{[]string{"show", "16449601", "--checkin", "bad", "--checkout", "2026-06-05", "--json"}, "invalid --checkin"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			out, stderr, err := runCLI(t, tc.args...)
			if err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("want failure containing %q, got %v", tc.reason, err)
			}
			if stderr != "" {
				t.Fatalf("JSON mode wrote to stderr: %q", stderr)
			}
			var payload map[string]string
			if err := json.Unmarshal([]byte(out), &payload); err != nil || len(payload) != 1 || !strings.Contains(payload["error"], tc.reason) {
				t.Fatalf("want one JSON error on stdout containing %q, got %q", tc.reason, out)
			}
		})
	}
}

func TestCLIJSONErrors(t *testing.T) {
	for _, tc := range []struct {
		args   []string
		reason string
	}{
		{[]string{"search", "--json"}, "a location or --bounds is required"},
		{[]string{"search", "Barcelona", "--checkin", "2026-06-01", "--json"}, "must be given together"},
		{[]string{"search", "Barcelona", "--checkin", "bad", "--checkout", "2026-06-05", "--json"}, "invalid --checkin"},
		{[]string{"search", "Barcelona", "--checkin", "2026-06-05", "--checkout", "2026-06-01", "--json"}, "must be after --checkin"},
		{[]string{"search", "Barcelona", "--adults", "0", "--json"}, "--adults must be at least 1"},
		{[]string{"search", "Barcelona", "--max-price", "-5", "--json"}, "must be zero or positive"},
		{[]string{"search", "Barcelona", "--min-price", "200", "--max-price", "100", "--json"}, "is above --max-price"},
		{[]string{"search", "--json", "Barcelona", "--pages"}, "flag needs an argument"},
		{[]string{"show", "--json"}, "a room id or URL is required"},
		{[]string{"show", "16449601", "16449602", "--json"}, "show takes one room id or URL"},
		{[]string{"show", "not-a-room", "--json"}, "cannot extract Airbnb room id"},
		{[]string{"show", "16449601", "--adults", "0", "--json"}, "--adults must be at least 1"},
		{[]string{"amenities", "extra", "--json"}, "amenities takes no operands"},
		{[]string{"skill", "extra", "--json"}, "skill takes no operands"},
		{[]string{"version", "extra", "--json"}, "version takes no operands"},
		{[]string{"typo", "--json"}, "unknown command"},
		{[]string{"--bogus", "--json"}, "flag provided but not defined"},
		{[]string{"search", "Barcelona", "--bogus", "--json"}, "flag provided but not defined"},
		{[]string{"search", "Barcelona", "--json=bogus", "--json=true"}, "invalid boolean value"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			out, stderr, err := runCLI(t, tc.args...)
			if err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("want failure containing %q, got %v", tc.reason, err)
			}
			var payload map[string]string
			if err := json.Unmarshal([]byte(out), &payload); err != nil || len(payload) != 1 || !strings.Contains(payload["error"], tc.reason) {
				t.Fatalf("want one JSON error on stdout containing %q, got %q", tc.reason, out)
			}
			if stderr != "" {
				t.Fatalf("JSON mode wrote to stderr: %q", stderr)
			}
		})
	}
}

func TestCLITextErrorsKeepStdoutClean(t *testing.T) {
	for _, args := range [][]string{
		{"typo"},
		{"search", "Barcelona", "--pages", "9"},
		{"show"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			out, stderr, err := runCLI(t, args...)
			if err == nil {
				t.Fatal("want a failure")
			}
			if out != "" || !strings.Contains(stderr, "error:") {
				t.Fatalf("want a text error on stderr, stdout = %q, stderr = %q", out, stderr)
			}
		})
	}
}

func TestCLIHelp(t *testing.T) {
	for _, tc := range []struct {
		command string
		want    []string
	}{
		{"search", []string{"Usage: bnb search [flags] <location>", "-max-price", "-pages", "(default 1)", "nightly", "Example:\n  bnb search"}},
		{"show", []string{"Usage: bnb show [flags] <room-id-or-url>", "-currency", `(default "EUR")`, "Example:\n  bnb show"}},
		{"amenities", []string{"Usage: bnb amenities [flags]", "-json", "Example:\n  bnb amenities"}},
		{"skill", []string{"Usage: bnb skill [flags]", "-json", "Example:\n  bnb skill"}},
		{"version", []string{"Usage: bnb version [flags]", "-json", "Example:\n  bnb version"}},
	} {
		t.Run(tc.command, func(t *testing.T) {
			out, stderr, err := runCLI(t, tc.command, "--json", "--help")
			if err != nil || stderr != "" {
				t.Fatalf("run = %v, stderr = %q", err, stderr)
			}
			for _, want := range tc.want {
				if !strings.Contains(out, want) {
					t.Errorf("help lacks %q:\n%s", want, out)
				}
			}
		})
	}
}

func TestCLIRootHelp(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"help"}, {"--json", "--help"}, {"--json", "help"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			out, stderr, err := runCLI(t, args...)
			if err != nil || stderr != "" {
				t.Fatalf("run = %v, stderr = %q", err, stderr)
			}
			for _, want := range []string{"Commands:", "search", "show", "amenities", "skill", "version", "--min-price"} {
				if !strings.Contains(out, want) {
					t.Errorf("root help lacks %q:\n%s", want, out)
				}
			}
		})
	}
}

func TestSearchQueryDefaults(t *testing.T) {
	opts := &options{adults: 2, pages: 1, sortBy: "relevance", roomTypes: multi{"entire"}, amenities: multi{"wifi", "parking"}}
	query, err := buildSearchQuery(opts, "  Barcelona ")
	if err != nil {
		t.Fatal(err)
	}
	if query.Location != "Barcelona" || query.Currency != "EUR" || query.Adults != 2 || query.Pages != 1 {
		t.Fatalf("unexpected defaults: %+v", query)
	}
	if strings.Join(query.RoomTypes, ",") != "entire" || strings.Join(query.Amenities, ",") != "wifi,parking" {
		t.Fatalf("multi flags did not reach the query: %+v", query)
	}
}

func TestMultiFlag(t *testing.T) {
	var m multi
	for _, value := range []string{"wifi, kitchen", "pool", "", " , "} {
		if err := m.Set(value); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(m, "|"); got != "wifi|kitchen|pool" {
		t.Fatalf("got %q", got)
	}
	if m.String() != "wifi,kitchen,pool" {
		t.Fatalf("String() = %q", m.String())
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("", 42); got != "—" {
		t.Fatalf("empty = %q", got)
	}
	if got := truncate("Casa Batlló", 42); got != "Casa Batlló" {
		t.Fatalf("short = %q", got)
	}
	long := strings.Repeat("é", 50)
	got := truncate(long, 42)
	if len([]rune(got)) != 42 || !strings.HasSuffix(got, "…") {
		t.Fatalf("truncate = %q (%d runes)", got, len([]rune(got)))
	}
}

func TestSortListings(t *testing.T) {
	ptr := func(v float64) *float64 { return &v }
	rows := []airbnb.Listing{
		{ID: "a", PriceTotal: ptr(300), Rating: ptr(4.5)},
		{ID: "b", PriceTotal: ptr(100)},
		{ID: "c", Rating: ptr(4.9)},
	}
	sortListings(rows, "price")
	if got := ids(rows); got != "b a c" {
		t.Fatalf("price sort = %q, want listings without a price last", got)
	}
	sortListings(rows, "rating")
	if got := ids(rows); got != "c a b" {
		t.Fatalf("rating sort = %q, want listings without a rating last", got)
	}
}

func ids(listings []airbnb.Listing) string {
	out := make([]string, 0, len(listings))
	for _, listing := range listings {
		out = append(out, listing.ID)
	}
	return strings.Join(out, " ")
}
