package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/DaniFdz/bnb-cli/internal/airbnb"
	"github.com/DaniFdz/bnb-cli/internal/httpcache"
)

var version = "dev"

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout, os.Stderr); err != nil {
		os.Exit(1)
	}
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `bnb: search Airbnb stays and read listing details over plain HTTP

Usage:
  bnb [flags] <command> [flags] [arguments...]

Commands:
  search      Search stays by location or map bounds, with dates and filters
  show        Show one listing: amenities, rules, host, capacity, and ratings
  amenities   List built-in amenity names and Airbnb amenity ids
  skill       Print the embedded agent skill as Markdown
  update      Replace this binary with the latest GitHub release (see: update --check)
  version     Print the version (also --version and -v)

Run bnb <command> --help for flags, defaults, and examples.

Common flags:
  --json        Output JSON; a failure returns {"error": "..."} on stdout and exits 1
  --no-cache    Bypass the disk cache

--min-price and --max-price filter nightly rates. Stay totals only come from
bnb search with --checkin and --checkout, never from bnb show.

bnb update downloads bnb_<version>_<os>_<arch>.tar.gz from the latest release,
checks its sha256 against that release's checksums.txt, and replaces this binary
in place. It refuses to run for a build with no version (go build, go install)
unless --force is given.
`)
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func runSearch(ctx context.Context, opts *options, args []string, stdout, _ io.Writer) error {
	query, err := buildSearchQuery(opts, strings.Join(args, " "))
	if err != nil {
		return err
	}
	response, err := airbnb.Search(ctx, httpcache.New(opts.noCache), query)
	if err != nil {
		return airbnbHint(err)
	}
	sortListings(response.Listings, opts.sortBy)
	if opts.limit > 0 {
		response.Listings = response.Listings[:min(opts.limit, len(response.Listings))]
	}
	if opts.asJSON {
		return writeJSON(stdout, response)
	}
	return renderSearch(stdout, response)
}

func buildSearchQuery(opts *options, location string) (airbnb.SearchQuery, error) {
	query := airbnb.SearchQuery{
		Location:       strings.TrimSpace(location),
		Checkin:        opts.checkin,
		Checkout:       opts.checkout,
		Currency:       strings.ToUpper(strings.TrimSpace(opts.currency)),
		Bounds:         opts.bounds,
		Cursor:         opts.cursor,
		Adults:         opts.adults,
		Children:       opts.children,
		Infants:        opts.infants,
		Pets:           opts.pets,
		MinPrice:       opts.minPrice,
		MaxPrice:       opts.maxPrice,
		MinBedrooms:    opts.minBedrooms,
		MinBeds:        opts.minBeds,
		MinBaths:       opts.minBaths,
		Pages:          opts.pages,
		RoomTypes:      opts.roomTypes,
		Amenities:      opts.amenities,
		Superhost:      opts.superhost,
		GuestFavorite:  opts.guestFavorite,
		InstantBook:    opts.instantBook,
		FlexibleCancel: opts.flexibleCancel,
	}
	if query.Location == "" && strings.TrimSpace(query.Bounds) == "" {
		return query, fmt.Errorf("a location or --bounds is required")
	}
	if query.Currency == "" {
		query.Currency = "EUR"
	}
	if query.Adults < 1 {
		return query, fmt.Errorf("--adults must be at least 1 (got %d)", query.Adults)
	}
	if query.Children < 0 || query.Infants < 0 || query.Pets < 0 {
		return query, fmt.Errorf("--children, --infants, and --pets must be zero or positive")
	}
	if query.MinPrice < 0 || query.MaxPrice < 0 {
		return query, fmt.Errorf("--min-price and --max-price must be zero or positive")
	}
	if query.MinPrice > 0 && query.MaxPrice > 0 && query.MinPrice > query.MaxPrice {
		return query, fmt.Errorf("--min-price (%d) is above --max-price (%d)", query.MinPrice, query.MaxPrice)
	}
	if query.MinBedrooms < 0 || query.MinBeds < 0 || query.MinBaths < 0 {
		return query, fmt.Errorf("--bedrooms, --beds, and --baths must be zero or positive")
	}
	if query.Pages < 1 || query.Pages > 3 {
		return query, fmt.Errorf("--pages must be between 1 and 3 (got %d)", query.Pages)
	}
	if opts.limit < 0 {
		return query, fmt.Errorf("--limit must be zero or positive")
	}
	switch strings.ToLower(strings.TrimSpace(opts.sortBy)) {
	case "", "relevance", "price", "rating":
	default:
		return query, fmt.Errorf("--sort must be relevance, price, or rating (got %q)", opts.sortBy)
	}
	return query, validateDates(query.Checkin, query.Checkout)
}

func validateDates(checkin, checkout string) error {
	if checkin == "" && checkout == "" {
		return nil
	}
	if checkin == "" || checkout == "" {
		return fmt.Errorf("--checkin and --checkout must be given together (YYYY-MM-DD)")
	}
	in, err := time.Parse("2006-01-02", checkin)
	if err != nil {
		return fmt.Errorf("invalid --checkin date %q: expected YYYY-MM-DD", checkin)
	}
	out, err := time.Parse("2006-01-02", checkout)
	if err != nil {
		return fmt.Errorf("invalid --checkout date %q: expected YYYY-MM-DD", checkout)
	}
	if !out.After(in) {
		return fmt.Errorf("--checkout (%s) must be after --checkin (%s)", checkout, checkin)
	}
	return nil
}

func sortListings(listings []airbnb.Listing, order string) {
	switch strings.ToLower(strings.TrimSpace(order)) {
	case "price":
		sort.SliceStable(listings, func(i, j int) bool {
			return sortValue(listings[i].PriceTotal, math.MaxFloat64) < sortValue(listings[j].PriceTotal, math.MaxFloat64)
		})
	case "rating":
		sort.SliceStable(listings, func(i, j int) bool {
			return sortValue(listings[i].Rating, -1) > sortValue(listings[j].Rating, -1)
		})
	}
}

func sortValue(value *float64, missing float64) float64 {
	if value == nil {
		return missing
	}
	return *value
}

func renderSearch(w io.Writer, response *airbnb.SearchResponse) error {
	if response.Heading != "" {
		fmt.Fprintf(w, "%s\n\n", response.Heading)
	}
	if len(response.Listings) == 0 {
		_, err := fmt.Fprintln(w, "No listings matched. Widen the dates, raise --max-price, or drop a filter.")
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tNAME\tTOTAL\tNIGHTLY\tRATING\tBADGES\tURL")
	for _, listing := range response.Listings {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			listing.ID,
			truncate(listingName(listing), 42),
			formatPrice(listing.PriceTotalText, listing.PriceTotal, listing.Currency),
			formatPrice(listing.PricePerNightText, listing.PricePerNight, listing.Currency),
			formatRating(listing.Rating, listing.ReviewCount),
			truncate(strings.Join(listing.Badges, ", "), 44),
			listing.URL,
		)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(w, "\n%d listings", len(response.Listings))
	if response.ResultCount != nil {
		fmt.Fprintf(w, " of %d", *response.ResultCount)
	}
	if response.Currency != "" {
		fmt.Fprintf(w, " · currency %s", response.Currency)
	}
	if response.PagesFetched > 1 {
		fmt.Fprintf(w, " · %d pages", response.PagesFetched)
	}
	if response.NextCursor != "" {
		fmt.Fprintf(w, " · next cursor %s", response.NextCursor)
	}
	_, err := fmt.Fprintln(w, "\nTOTAL is Airbnb's quoted stay total for each listing (see nights and details in --json), NIGHTLY is per night. --min-price/--max-price filter nightly rates.")
	return err
}

func listingName(listing airbnb.Listing) string {
	if listing.Name != "" {
		return listing.Name
	}
	return listing.Title
}

func formatPrice(text string, value *float64, currency string) string {
	if text = strings.TrimSpace(text); text != "" {
		return text
	}
	if value == nil {
		return "—"
	}
	if currency != "" {
		return fmt.Sprintf("%.0f %s", *value, currency)
	}
	return fmt.Sprintf("%.0f", *value)
}

func formatRating(rating *float64, reviews *int) string {
	if rating == nil {
		return "—"
	}
	if reviews != nil {
		return fmt.Sprintf("%.2f (%d)", *rating, *reviews)
	}
	return fmt.Sprintf("%.2f", *rating)
}

func truncate(s string, limit int) string {
	if s == "" {
		return "—"
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit-1]) + "…"
}

func runShow(ctx context.Context, opts *options, args []string, stdout, _ io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("a room id or URL is required")
	}
	if len(args) > 1 {
		return fmt.Errorf("show takes one room id or URL (got %d arguments)", len(args))
	}
	if err := validateDates(opts.checkin, opts.checkout); err != nil {
		return err
	}
	if opts.adults < 1 {
		return fmt.Errorf("--adults must be at least 1 (got %d)", opts.adults)
	}
	currency := strings.ToUpper(strings.TrimSpace(opts.currency))
	if currency == "" {
		currency = "EUR"
	}
	room, err := airbnb.GetRoom(ctx, httpcache.New(opts.noCache), args[0], opts.checkin, opts.checkout, opts.adults, currency)
	if err != nil {
		return airbnbHint(err)
	}
	if opts.asJSON {
		return writeJSON(stdout, room)
	}
	renderRoom(stdout, room)
	return nil
}

func renderRoom(w io.Writer, room *airbnb.RoomDetail) {
	if room.Title != "" {
		fmt.Fprintln(w, room.Title)
	}
	if room.OverviewTitle != "" && room.OverviewTitle != room.Title {
		fmt.Fprintln(w, room.OverviewTitle)
	}
	for _, item := range room.OverviewItems {
		fmt.Fprintf(w, "  %s\n", item)
	}
	if room.URL != "" {
		fmt.Fprintln(w, room.URL)
	}
	var meta []string
	for _, part := range []string{room.PropertyType, room.SpaceType, room.CountryCode} {
		if part != "" {
			meta = append(meta, part)
		}
	}
	if len(meta) > 0 {
		fmt.Fprintln(w, strings.Join(meta, " · "))
	}

	if room.PersonCapacity != nil {
		fmt.Fprintf(w, "\nCapacity: %d guests\n", *room.PersonCapacity)
	}
	fmt.Fprintf(w, "Rating: %s\n", ratingSummary(room.Rating, room.ReviewCount))
	if room.IsGuestFavorite {
		fmt.Fprintln(w, "Guest favorite: yes")
	}
	writeMap(w, "  ", room.CategoryRatings)
	writeMap(w, "  ", room.RatingDistribution)

	if room.Host.Name != "" || room.Host.IsSuperhost {
		host := room.Host.Name
		if room.Host.IsSuperhost {
			host = strings.TrimSpace(host + " (superhost)")
		}
		fmt.Fprintf(w, "Host: %s\n", host)
		var details []string
		if room.Host.ReviewCount != "" {
			details = append(details, room.Host.ReviewCount+" reviews")
		}
		if room.Host.Rating != "" {
			details = append(details, room.Host.Rating+" rating")
		}
		if room.Host.YearsHosting != "" {
			details = append(details, room.Host.YearsHosting+" years hosting")
		}
		if len(details) > 0 {
			fmt.Fprintf(w, "  %s\n", strings.Join(details, " · "))
		}
	}

	if room.PetPolicy != nil {
		switch {
		case !room.PetPolicy.Allowed:
			fmt.Fprintln(w, "Pet policy: pets not allowed")
		case room.PetPolicy.MaxPets > 0:
			fmt.Fprintf(w, "Pet policy: pets allowed, up to %d\n", room.PetPolicy.MaxPets)
		default:
			fmt.Fprintln(w, "Pet policy: pets allowed")
		}
	}

	if len(room.AmenityGroups) > 0 {
		fmt.Fprintf(w, "Amenities (%d groups):\n", len(room.AmenityGroups))
		for _, group := range room.AmenityGroups {
			if group.Title == "" {
				fmt.Fprintf(w, "  %s\n", strings.Join(group.Amenities, ", "))
				continue
			}
			fmt.Fprintf(w, "  %s: %s\n", group.Title, strings.Join(group.Amenities, ", "))
		}
	}

	if len(room.Rules) > 0 {
		fmt.Fprintln(w, "House rules:")
		for _, rule := range room.Rules {
			fmt.Fprintf(w, "  - %s\n", rule)
		}
	}

	if room.Description != "" {
		fmt.Fprintf(w, "\nDescription:\n%s\n", room.Description)
	}
	if room.Lat != nil && room.Lon != nil {
		fmt.Fprintf(w, "\nCoordinates: %.5f, %.5f\n", *room.Lat, *room.Lon)
	}
	if len(room.Photos) > 0 {
		fmt.Fprintf(w, "Photos: %d (open the URL for the gallery)\n", len(room.Photos))
	}
	if room.PriceNote != "" {
		fmt.Fprintf(w, "Price note: %s\n", room.PriceNote)
	}
}

func ratingSummary(rating *float64, reviews *int) string {
	if rating == nil {
		if reviews != nil {
			return fmt.Sprintf("not reported (%d reviews)", *reviews)
		}
		return "not reported"
	}
	if reviews != nil {
		return fmt.Sprintf("%.2f (%d reviews)", *rating, *reviews)
	}
	return fmt.Sprintf("%.2f", *rating)
}

func writeMap(w io.Writer, prefix string, values map[string]string) {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		fmt.Fprintf(w, "%s%s: %s\n", prefix, key, values[key])
	}
}

func runAmenities(_ context.Context, opts *options, args []string, stdout, _ io.Writer) error {
	if len(args) > 0 {
		return fmt.Errorf("amenities takes no operands")
	}
	known := airbnb.KnownAmenities()
	if opts.asJSON {
		return writeJSON(stdout, known)
	}
	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tID")
	for _, amenity := range known {
		fmt.Fprintf(tw, "%s\t%d\n", amenity.Name, amenity.ID)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	_, err := fmt.Fprintln(stdout, "\nUse a name or id with: bnb search \"<location>\" --amenity <name-or-id>")
	return err
}

func airbnbHint(err error) error {
	if errors.Is(err, airbnb.ErrBlocked) {
		return fmt.Errorf("%w; wait before retrying and keep the disk cache on (drop --no-cache)", err)
	}
	return err
}
