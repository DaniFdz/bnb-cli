package airbnb

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

var ErrBlocked = errors.New("blocked by Airbnb bot protection (soft block: missing data island)")

var ErrNotFound = errors.New("Airbnb listing not found")

type SearchQuery struct {
	Location       string
	Checkin        string
	Checkout       string
	Currency       string
	Bounds         string
	Cursor         string
	Adults         int
	Children       int
	Infants        int
	Pets           int
	MinPrice       int
	MaxPrice       int
	MinBedrooms    int
	MinBeds        int
	MinBaths       int
	Pages          int
	RoomTypes      []string
	Amenities      []string
	Superhost      bool
	GuestFavorite  bool
	InstantBook    bool
	FlexibleCancel bool
}

type SearchResponse struct {
	Query          string    `json:"query"`
	Heading        string    `json:"heading"`
	ResultCount    *int      `json:"result_count,omitempty"`
	Currency       string    `json:"currency,omitempty"`
	Listings       []Listing `json:"listings"`
	NextCursor     string    `json:"next_cursor,omitempty"`
	PagesFetched   int       `json:"pages_fetched"`
	AppliedFilters []string  `json:"applied_filters,omitempty"`
	SearchURL      string    `json:"search_url"`
}

type Listing struct {
	ID                string   `json:"id"`
	URL               string   `json:"url"`
	Title             string   `json:"title,omitempty"`
	Name              string   `json:"name,omitempty"`
	Location          string   `json:"location,omitempty"`
	Lat               *float64 `json:"lat,omitempty"`
	Lon               *float64 `json:"lon,omitempty"`
	Rating            *float64 `json:"rating,omitempty"`
	ReviewCount       *int     `json:"review_count,omitempty"`
	Badges            []string `json:"badges,omitempty"`
	Details           []string `json:"details,omitempty"`
	PriceTotal        *float64 `json:"price_total,omitempty"`
	PriceTotalText    string   `json:"price_total_text,omitempty"`
	PriceOriginal     *float64 `json:"price_original,omitempty"`
	PricePerNight     *float64 `json:"price_per_night,omitempty"`
	PricePerNightText string   `json:"price_per_night_text,omitempty"`
	Nights            *int     `json:"nights,omitempty"`
	Currency          string   `json:"currency,omitempty"`
	Photos            []string `json:"photos,omitempty"`
}

type RoomDetail struct {
	ID                 string            `json:"id"`
	URL                string            `json:"url"`
	Title              string            `json:"title,omitempty"`
	OverviewTitle      string            `json:"overview_title,omitempty"`
	PropertyType       string            `json:"property_type,omitempty"`
	SpaceType          string            `json:"space_type,omitempty"`
	CountryCode        string            `json:"country_code,omitempty"`
	Description        string            `json:"description,omitempty"`
	OverviewItems      []string          `json:"overview_items,omitempty"`
	PersonCapacity     *int              `json:"person_capacity,omitempty"`
	Lat                *float64          `json:"lat,omitempty"`
	Lon                *float64          `json:"lon,omitempty"`
	Rating             *float64          `json:"rating,omitempty"`
	ReviewCount        *int              `json:"review_count,omitempty"`
	CategoryRatings    map[string]string `json:"category_ratings,omitempty"`
	RatingDistribution map[string]string `json:"rating_distribution,omitempty"`
	IsGuestFavorite    bool              `json:"is_guest_favorite,omitempty"`
	Host               HostInfo          `json:"host"`
	PetPolicy          *PetPolicy        `json:"pet_policy,omitempty"`
	AmenityGroups      []AmenityGroup    `json:"amenity_groups,omitempty"`
	Rules              []string          `json:"rules,omitempty"`
	Photos             []string          `json:"photos,omitempty"`
	PriceNote          string            `json:"price_note,omitempty"`
}

type HostInfo struct {
	Name         string `json:"name,omitempty"`
	IsSuperhost  bool   `json:"is_superhost,omitempty"`
	ReviewCount  string `json:"review_count,omitempty"`
	Rating       string `json:"rating,omitempty"`
	YearsHosting string `json:"years_hosting,omitempty"`
}

type PetPolicy struct {
	Allowed bool `json:"allowed"`
	MaxPets int  `json:"max_pets,omitempty"`
}

type AmenityGroup struct {
	Title     string   `json:"title,omitempty"`
	Amenities []string `json:"amenities"`
}

type Amenity struct {
	Name string `json:"name"`
	ID   int    `json:"id"`
}

var knownAmenities = []Amenity{
	{Name: "wifi", ID: 4},
	{Name: "kitchen", ID: 8},
	{Name: "ac", ID: 5},
	{Name: "heating", ID: 30},
	{Name: "washer", ID: 33},
	{Name: "dryer", ID: 34},
	{Name: "parking", ID: 9},
	{Name: "pool", ID: 7},
	{Name: "hot tub", ID: 25},
	{Name: "ev charger", ID: 97},
	{Name: "workspace", ID: 47},
	{Name: "tv", ID: 58},
	{Name: "gym", ID: 15},
	{Name: "self check-in", ID: 51},
	{Name: "fireplace", ID: 27},
	{Name: "ski-in/out", ID: 92},
	{Name: "crib", ID: 286},
	{Name: "dishwasher", ID: 53},
}

var amenityAliases = map[int][]string{
	4:   {"wi-fi", "wireless internet", "internet"},
	5:   {"air conditioning", "air conditioner", "a/c"},
	8:   {"kitchenette"},
	9:   {"free parking", "parking space", "garage"},
	15:  {"gym", "fitness center", "exercise equipment"},
	25:  {"hot tub", "jacuzzi"},
	30:  {"heating"},
	33:  {"washer", "washing machine"},
	34:  {"dryer", "clothes dryer"},
	47:  {"dedicated workspace", "desk", "office"},
	51:  {"self check-in", "self-checkin", "lockbox", "keypad"},
	53:  {"dish washer"},
	58:  {"tv", "television"},
	92:  {"ski-in/ski-out", "ski in ski out", "ski-in/out", "ski-in-out"},
	97:  {"ev charger", "electric vehicle charger", "ev charging"},
	286: {"crib", "cot", "travel cot"},
}

func KnownAmenities() []Amenity {
	return append([]Amenity(nil), knownAmenities...)
}

func ResolveAmenityID(nameOrID string) (int, error) {
	raw := strings.TrimSpace(nameOrID)
	if raw == "" {
		return 0, errors.New("empty amenity")
	}
	if id, err := strconv.Atoi(raw); err == nil {
		if id <= 0 {
			return 0, fmt.Errorf("invalid amenity id %q", nameOrID)
		}
		return id, nil
	}
	want := normalizeAmenityName(raw)
	for _, a := range knownAmenities {
		if normalizeAmenityName(a.Name) == want {
			return a.ID, nil
		}
		for _, alias := range amenityAliases[a.ID] {
			if normalizeAmenityName(alias) == want {
				return a.ID, nil
			}
		}
	}
	return 0, fmt.Errorf("unknown amenity %q", nameOrID)
}

func normalizeAmenityName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.NewReplacer("-", " ", "_", " ", "  ", " ").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}
