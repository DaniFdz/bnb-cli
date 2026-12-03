package airbnb

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/DaniFdz/bnb-cli/internal/httpcache"
)

const (
	searchTTL = 30 * time.Minute
	roomTTL   = 2 * time.Hour
	maxPages  = 3
	priceNote = "Airbnb room pages do not include live pricing over plain HTTP; use 'bnb search' with dates for total and nightly prices."
)

var baseURL = "https://www.airbnb.com"

var (
	numericIDRe = regexp.MustCompile(`^\d+$`)
	roomIDRe    = regexp.MustCompile(`(?i)/rooms?/(\d+)`)
)

func BuildSearchURL(q SearchQuery) (string, error) {
	u, err := url.Parse(baseURL + "/s/homes")
	if err != nil {
		return "", err
	}
	values := url.Values{}
	if location := strings.TrimSpace(q.Location); location != "" {
		values.Set("query", location)
	}
	if bounds := strings.TrimSpace(q.Bounds); bounds != "" {
		parts := strings.Split(bounds, ",")
		if len(parts) != 4 {
			return "", fmt.Errorf("bounds must be sw_lat,sw_lng,ne_lat,ne_lng: %q", q.Bounds)
		}
		names := []string{"sw_lat", "sw_lng", "ne_lat", "ne_lng"}
		for i, part := range parts {
			value := strings.TrimSpace(part)
			if _, err := strconv.ParseFloat(value, 64); err != nil {
				return "", fmt.Errorf("invalid bounds %q: %q is not a number", q.Bounds, value)
			}
			values.Set(names[i], value)
		}
		values.Set("search_by_map", "true")
	}
	setIfNotEmpty(values, "checkin", q.Checkin)
	setIfNotEmpty(values, "checkout", q.Checkout)
	setIfNotEmpty(values, "currency", q.Currency)
	setIfPositive(values, "adults", q.Adults)
	setIfPositive(values, "children", q.Children)
	setIfPositive(values, "infants", q.Infants)
	setIfPositive(values, "pets", q.Pets)
	setIfPositive(values, "price_min", q.MinPrice)
	setIfPositive(values, "price_max", q.MaxPrice)
	setIfPositive(values, "min_bedrooms", q.MinBedrooms)
	setIfPositive(values, "min_beds", q.MinBeds)
	setIfPositive(values, "min_bathrooms", q.MinBaths)
	for _, roomType := range q.RoomTypes {
		values.Add("room_types[]", roomTypeParam(roomType))
	}
	for _, amenity := range q.Amenities {
		id, err := ResolveAmenityID(amenity)
		if err != nil {
			return "", err
		}
		values.Add("amenities[]", strconv.Itoa(id))
	}
	if q.Superhost {
		values.Set("superhost", "true")
	}
	if q.GuestFavorite {
		values.Set("guest_favorite", "true")
	}
	if q.InstantBook {
		values.Set("ib", "true")
	}
	if q.FlexibleCancel {
		values.Set("flexible_cancellation", "true")
	}
	if cursor := strings.TrimSpace(q.Cursor); cursor != "" {
		values.Set("cursor", cursor)
	}
	u.RawQuery = values.Encode()
	return u.String(), nil
}

func setIfNotEmpty(values url.Values, key, value string) {
	if value = strings.TrimSpace(value); value != "" {
		values.Set(key, value)
	}
}

func setIfPositive(values url.Values, key string, value int) {
	if value > 0 {
		values.Set(key, strconv.Itoa(value))
	}
}

var roomTypeNames = map[string]string{
	"entire":  "Entire home/apt",
	"private": "Private room",
	"hotel":   "Hotel room",
	"shared":  "Shared room",
}

func roomTypeParam(value string) string {
	if name, ok := roomTypeNames[strings.ToLower(strings.TrimSpace(value))]; ok {
		return name
	}
	return value
}

func ExtractRoomID(idOrURL string) (string, error) {
	raw := strings.TrimSpace(idOrURL)
	if raw == "" {
		return "", errors.New("empty listing id or URL")
	}
	if numericIDRe.MatchString(raw) {
		return raw, nil
	}
	if match := roomIDRe.FindStringSubmatch(raw); match != nil {
		return match[1], nil
	}
	return "", fmt.Errorf("cannot extract Airbnb room id from %q", idOrURL)
}

func Search(ctx context.Context, client *httpcache.Client, q SearchQuery) (*SearchResponse, error) {
	if client == nil {
		client = httpcache.New(false)
	}
	pages := q.Pages
	if pages < 1 {
		pages = 1
	}
	if pages > maxPages {
		pages = maxPages
	}
	response := &SearchResponse{Query: q.Location, Currency: q.Currency, Listings: []Listing{}}
	seen := map[string]bool{}
	visited := map[string]bool{}
	cursor := q.Cursor
	if cursor != "" {
		visited[cursor] = true
	}
	for page := 0; page < pages; page++ {
		pageQuery := q
		pageQuery.Cursor = cursor
		searchURL, err := BuildSearchURL(pageQuery)
		if err != nil {
			return nil, err
		}
		if response.SearchURL == "" {
			response.SearchURL = searchURL
		}
		body, err := client.Get(ctx, searchURL, nil, searchTTL)
		if err != nil {
			return nil, err
		}
		parsed, err := parseSearch(body, cursor)
		if err != nil {
			if errors.Is(err, ErrBlocked) {
				client.Invalidate(searchURL, nil)
			}
			return nil, err
		}
		if response.Heading == "" {
			response.Heading = parsed.Heading
		}
		if response.ResultCount == nil {
			response.ResultCount = parsed.ResultCount
		}
		if len(response.AppliedFilters) == 0 {
			response.AppliedFilters = parsed.AppliedFilters
		}
		for _, listing := range parsed.Listings {
			if listing.ID != "" {
				if seen[listing.ID] {
					continue
				}
				seen[listing.ID] = true
			}
			if q.Currency != "" {
				listing.Currency = q.Currency
			}
			response.Listings = append(response.Listings, listing)
		}
		response.PagesFetched++
		next := parsed.NextCursor
		if next == "" {
			response.NextCursor = ""
			break
		}
		if visited[next] {
			response.NextCursor = ""
			break
		}
		visited[next] = true
		response.NextCursor = next
		cursor = next
	}
	return response, nil
}

func GetRoom(ctx context.Context, client *httpcache.Client, idOrURL, checkin, checkout string, adults int, currency string) (*RoomDetail, error) {
	if client == nil {
		client = httpcache.New(false)
	}
	id, err := ExtractRoomID(idOrURL)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	setIfNotEmpty(query, "check_in", checkin)
	setIfNotEmpty(query, "check_out", checkout)
	setIfPositive(query, "adults", adults)
	setIfNotEmpty(query, "currency", currency)
	roomURL := baseURL + "/rooms/" + id
	if len(query) > 0 {
		roomURL += "?" + query.Encode()
	}
	body, err := client.Get(ctx, roomURL, nil, roomTTL)
	if err != nil {
		var statusErr *httpcache.HTTPStatusError
		if errors.As(err, &statusErr) && (statusErr.StatusCode == http.StatusNotFound || statusErr.StatusCode == http.StatusGone) {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
		}
		return nil, err
	}
	room, err := parseRoom(body, id, baseURL+"/rooms/"+id)
	if err != nil {
		if errors.Is(err, ErrBlocked) {
			client.Invalidate(roomURL, nil)
		}
		return nil, err
	}
	return room, nil
}
