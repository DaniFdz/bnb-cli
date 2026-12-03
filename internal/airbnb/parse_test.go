package airbnb

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/DaniFdz/bnb-cli/internal/httpcache"
)

func deferredHTML(value string) []byte {
	return []byte(`<!DOCTYPE html><html><head><script src="/static/app.js" type="application/json" nonce="n0nce" id="data-deferred-state-0" data-deferred-state-owner="niobe">{"niobeClientData":[["Key:1",` + value + `],"$undefined"]}</script></head><body><div id="root">Airbnb</div></body></html>`)
}

func withBaseURL(t *testing.T, server string) {
	t.Helper()
	previous := baseURL
	baseURL = server
	t.Cleanup(func() { baseURL = previous })
}

const searchResultsValue = `{"data":{"presentation":{"staysSearch":{"results":{
  "filters":{
    "filterPanel":{"resultCount":42},
    "filterState":[
      {"key":"query","valueType":"STRING","value":{"stringValue":"Madrid, Spain"}},
      {"key":"amenities","valueType":"INTEGER_ARRAY","value":{"integerValues":[4]}},
      {"key":"price_min","valueType":"INTEGER","value":{"integerValue":100}},
      {"key":"room_types","valueType":"STRING_ARRAY","value":{"stringValues":["Entire home/apt"]}},
      {"key":"superhost","valueType":"BOOLEAN","value":{"boolValue":true}},
      {"key":"pets","valueType":"BOOLEAN","value":{"boolValue":false}},
      {"key":"checkin","valueType":"DATE","value":{"dateValue":"2026-01-10"}},
      {"key":"place_id","valueType":"STRING","value":null},
      {"key":"unset","valueType":"STRING","value":{"stringValue":null}}
    ]
  },
  "sectionConfiguration":{"pageTitleSections":{"sections":[
    {"sectionData":{}},
    {"sectionData":{"structuredTitle":"Madrid · 10–13 Jan"}}
  ]}},
  "paginationInfo":{"pageCursors":["cursor-page-1","cursor-page-2"]},
  "searchResults":[
    {
      "demandStayListing":{
        "id":"RGVtYW5kU3RheUxpc3Rpbmc6MTY0NDk2MDE=",
        "description":{
          "name":{"localizedStringWithTranslationPreference":"Loft in Malasaña"},
          "subtitle":"Entire rental unit in Madrid"
        },
        "location":{"coordinate":{"latitude":40.4262,"longitude":-3.7038}},
        "avgRatingLocalized":"4.74 (1,177)"
      },
      "title":"Loft in Malasaña",
      "eyebrowLocation":"Madrid, Spain",
      "avgRatingLocalized":"4.74 (1,177)",
      "badges":[{"loggingContext":{"badgeType":"SUPERHOST"}},{"loggingContext":{"badgeType":"GUEST_FAVORITE"}}],
      "structuredContent":{
        "primaryLine":[{"body":"Entire rental unit"}],
        "secondaryLine":[{"body":"2 beds · 1 bath"}],
        "tertiaryLine":[{"body":"Free cancellation"}]
      },
      "structuredDisplayPrice":{
        "primaryLine":{"accessibilityLabel":"€283 total, originally €462","discountedPrice":"€283","price":"€462"},
        "explanationData":{"priceDetails":[{"items":[{"description":"2 nights x €141.50"}]}]}
      },
      "contextualPictures":[
        {"picture":"https://a0.muscache.com/im/pictures/1.jpg"},
        {"picture":"https://a0.muscache.com/im/pictures/2.jpg"}
      ]
    },
    {
      "demandStayListing":{
        "id":"RGVtYW5kU3RheUxpc3Rpbmc6OTg3NjU0",
        "description":{"name":{"localizedStringWithTranslationPreference":"Cabin in the woods"}}
      },
      "title":"Cabin in the woods",
      "eyebrowLocation":"Asturias, Spain",
      "avgRatingLocalized":"New",
      "structuredDisplayPrice":{
        "primaryLine":{"accessibilityLabel":"$982 total"},
        "explanationData":{"priceDetails":[{"items":[{"description":"7 nights x $140.28"}]}]}
      }
    },
    {
      "demandStayListing":{"id":"RGVtYW5kU3RheUxpc3Rpbmc6NTU1MDAw"},
      "title":"Room with a view",
      "eyebrowLocation":"Lisbon, Portugal",
      "structuredDisplayPrice":{"primaryLine":{"accessibilityLabel":"€150 per night","price":"€150"}}
    }
  ]
}}}}}`

const zeroResultsValue = `{"data":{"presentation":{"staysSearch":{"results":{
  "filters":{"filterPanel":{"resultCount":0},"filterState":[]},
  "searchResults":[]
}}}}}`

func TestParseSearch(t *testing.T) {
	response, err := parseSearch(deferredHTML(searchResultsValue), "")
	if err != nil {
		t.Fatalf("parseSearch: %v", err)
	}
	if response.ResultCount == nil || *response.ResultCount != 42 {
		t.Fatalf("result count = %v, want 42", response.ResultCount)
	}
	if response.Heading != "Madrid · 10–13 Jan" {
		t.Fatalf("heading = %q", response.Heading)
	}
	wantFilters := []string{"query=Madrid, Spain", "amenities=4", "price_min=100", "room_types=Entire home/apt", "superhost=true", "checkin=2026-01-10"}
	if strings.Join(response.AppliedFilters, "|") != strings.Join(wantFilters, "|") {
		t.Fatalf("applied filters = %v, want %v", response.AppliedFilters, wantFilters)
	}
	if len(response.Listings) != 3 {
		t.Fatalf("got %d listings, want 3", len(response.Listings))
	}

	loft := response.Listings[0]
	if loft.ID != "16449601" {
		t.Fatalf("id = %q, want 16449601 (base64 demand stay listing id must be decoded)", loft.ID)
	}
	if !strings.HasSuffix(loft.URL, "/rooms/16449601") {
		t.Fatalf("url = %q", loft.URL)
	}
	if loft.Name != "Loft in Malasaña" || loft.Title != "Loft in Malasaña" {
		t.Fatalf("name/title = %q/%q", loft.Name, loft.Title)
	}
	if loft.Location != "Madrid, Spain" {
		t.Fatalf("location = %q", loft.Location)
	}
	if loft.Lat == nil || *loft.Lat != 40.4262 || loft.Lon == nil || *loft.Lon != -3.7038 {
		t.Fatalf("coordinates = %v,%v", loft.Lat, loft.Lon)
	}
	if loft.Rating == nil || *loft.Rating != 4.74 {
		t.Fatalf("rating = %v", loft.Rating)
	}
	if loft.ReviewCount == nil || *loft.ReviewCount != 1177 {
		t.Fatalf("review count = %v", loft.ReviewCount)
	}
	if strings.Join(loft.Badges, ",") != "SUPERHOST,GUEST_FAVORITE" {
		t.Fatalf("badges = %v", loft.Badges)
	}
	if strings.Join(loft.Details, "|") != "Entire rental unit|2 beds · 1 bath|Free cancellation" {
		t.Fatalf("details = %v", loft.Details)
	}
	if loft.PriceTotal == nil || *loft.PriceTotal != 283 {
		t.Fatalf("price total = %v", loft.PriceTotal)
	}
	if loft.PriceOriginal == nil || *loft.PriceOriginal != 462 {
		t.Fatalf("price original = %v", loft.PriceOriginal)
	}
	if loft.PriceTotalText != "€283 total, originally €462" {
		t.Fatalf("price total text = %q", loft.PriceTotalText)
	}
	if loft.PricePerNight == nil || *loft.PricePerNight != 141.5 {
		t.Fatalf("price per night = %v", loft.PricePerNight)
	}
	if loft.Nights == nil || *loft.Nights != 2 {
		t.Fatalf("nights = %v", loft.Nights)
	}
	if loft.Currency != "EUR" {
		t.Fatalf("currency = %q", loft.Currency)
	}
	if len(loft.Photos) != 2 || loft.Photos[0] != "https://a0.muscache.com/im/pictures/1.jpg" {
		t.Fatalf("photos = %v", loft.Photos)
	}

	cabin := response.Listings[1]
	if cabin.ID != "987654" {
		t.Fatalf("cabin id = %q", cabin.ID)
	}
	if cabin.PriceTotal == nil || *cabin.PriceTotal != 982 {
		t.Fatalf("cabin price total = %v", cabin.PriceTotal)
	}
	if cabin.PriceOriginal != nil {
		t.Fatalf("cabin price original = %v, want nil", *cabin.PriceOriginal)
	}
	if cabin.PricePerNight == nil || *cabin.PricePerNight != 140.28 {
		t.Fatalf("cabin price per night = %v", cabin.PricePerNight)
	}
	if cabin.Nights == nil || *cabin.Nights != 7 {
		t.Fatalf("cabin nights = %v", cabin.Nights)
	}
	if cabin.Currency != "USD" {
		t.Fatalf("cabin currency = %q", cabin.Currency)
	}
	if cabin.Rating != nil || cabin.ReviewCount != nil {
		t.Fatalf("cabin rating = %v/%v, want nil for \"New\"", cabin.Rating, cabin.ReviewCount)
	}

	room := response.Listings[2]
	if room.PriceTotal != nil {
		t.Fatalf("room price total = %v, want nil for per-night only", *room.PriceTotal)
	}
	if room.PricePerNight == nil || *room.PricePerNight != 150 {
		t.Fatalf("room price per night = %v", room.PricePerNight)
	}
	if room.Currency != "EUR" {
		t.Fatalf("room currency = %q", room.Currency)
	}
}

func cursorValue(cursors string) string {
	return `{"data":{"presentation":{"staysSearch":{"results":{"filters":{"filterPanel":{"resultCount":1}},"paginationInfo":{"pageCursors":[` + cursors + `]},"searchResults":[]}}}}}`
}

func TestParseSearchCursor(t *testing.T) {
	first, err := parseSearch(deferredHTML(cursorValue(`"cursor-page-1","cursor-page-2"`)), "")
	if err != nil {
		t.Fatal(err)
	}
	if first.NextCursor != "cursor-page-2" {
		t.Fatalf("first cursor = %q, want the second entry of pageCursors", first.NextCursor)
	}
	second, err := parseSearch(deferredHTML(cursorValue(`"cursor-page-2","cursor-page-3"`)), "cursor-page-2")
	if err != nil {
		t.Fatal(err)
	}
	if second.NextCursor != "cursor-page-3" {
		t.Fatalf("second cursor = %q", second.NextCursor)
	}
	last, err := parseSearch(deferredHTML(cursorValue(`"cursor-page-3"`)), "cursor-page-3")
	if err != nil {
		t.Fatal(err)
	}
	if last.NextCursor != "" {
		t.Fatalf("last cursor = %q, want empty", last.NextCursor)
	}
	only, err := parseSearch(deferredHTML(cursorValue(`"cursor-page-1"`)), "")
	if err != nil {
		t.Fatal(err)
	}
	if only.NextCursor != "" {
		t.Fatalf("single cursor = %q, want empty (pageCursors[0] is the current page)", only.NextCursor)
	}
}

func TestParseSearchStringEncodedIsland(t *testing.T) {
	encoded, err := json.Marshal(searchResultsValue)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(`<html><head><script id="data-deferred-state-0">{"niobeClientData":[["Key:1",` + string(encoded) + `]]}</script></head></html>`)
	response, err := parseSearch(body, "")
	if err != nil {
		t.Fatalf("parseSearch: %v", err)
	}
	if len(response.Listings) != 3 {
		t.Fatalf("listings = %d, want 3", len(response.Listings))
	}
}

func TestParseSearchZeroResultsIsNotBlocked(t *testing.T) {
	response, err := parseSearch(deferredHTML(`{"data":{"presentation":{"staysSearch":{"results":{"searchResults":[]}}}}}`), "")
	if err != nil {
		t.Fatalf("explicit empty searchResults must parse: %v", err)
	}
	if len(response.Listings) != 0 || response.ResultCount != nil {
		t.Fatalf("empty array should be zero listings: %v", response.Listings)
	}
	response, err = parseSearch(deferredHTML(zeroResultsValue), "")
	if err != nil {
		t.Fatalf("zero results must not be reported as a block: %v", err)
	}
	if response.ResultCount == nil || *response.ResultCount != 0 {
		t.Fatalf("result count = %v", response.ResultCount)
	}
	if len(response.Listings) != 0 {
		t.Fatalf("listings = %v, want none", response.Listings)
	}
}

func TestParseSearchSoftBlock(t *testing.T) {
	cases := map[string][]byte{
		"no data island":      []byte(`<!DOCTYPE html><html><body><h1>Oops</h1><p>Something went wrong.</p></body></html>`),
		"invalid json island": deferredHTML(`{"data":{"presentation":`),
		"empty island":        deferredHTML(`"$undefined"`),
		"decoy mentioning staysSearch": deferredHTML(
			`{"data":{"presentation":{"error":{"message":"staysSearch is unavailable","staysSearchFallback":null}}}}`),
		"pdp island on a search page": deferredHTML(
			`{"data":{"node":{"id":"1","title":"Loft"}}}`),
	}
	for name, body := range cases {
		if _, err := parseSearch(body, ""); !errors.Is(err, ErrBlocked) {
			t.Fatalf("%s: got %v, want ErrBlocked", name, err)
		}
	}
}

func TestDecodeStayListingID(t *testing.T) {
	cases := map[string]string{
		"RGVtYW5kU3RheUxpc3Rpbmc6MTY0NDk2MDE=": "16449601",
		"RGVtYW5kU3RheUxpc3Rpbmc6OTg3NjU0":     "987654",
		"16449601":                             "16449601",
		"":                                     "",
		"not-base64-at-all":                    "",
	}
	for raw, want := range cases {
		if got := decodeStayListingID(raw); got != want {
			t.Fatalf("decodeStayListingID(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestParseRatingSummary(t *testing.T) {
	cases := []struct {
		in     string
		rating float64
		count  int
		ok     bool
	}{
		{"4.74 (1177)", 4.74, 1177, true},
		{"4.8 (2,401)", 4.8, 2401, true},
		{"4,9 (12)", 4.9, 12, true},
		{"New", 0, 0, false},
		{"", 0, 0, false},
	}
	for _, tc := range cases {
		rating, count := parseRatingSummary(tc.in)
		if !tc.ok {
			if rating != nil {
				t.Fatalf("%q: rating = %v, want nil", tc.in, *rating)
			}
			continue
		}
		if rating == nil || *rating != tc.rating {
			t.Fatalf("%q: rating = %v, want %v", tc.in, rating, tc.rating)
		}
		if count == nil || *count != tc.count {
			t.Fatalf("%q: count = %v, want %d", tc.in, count, tc.count)
		}
	}
}

const roomValue = `{"data":{"node":{
  "id":"16449601",
  "title":"Cozy loft in Malasaña",
  "overviewTitle":"Entire loft hosted by Lucía",
  "overviewItems":[{"title":"4 guests"},{"title":"2 beds"},{"body":"1 bath"}],
  "propertyType":"Entire loft",
  "spaceType":"Entire home",
  "location":{"coordinate":{"latitude":40.4262,"longitude":-3.7038},"countryCode":"ES"},
  "htmlDescription":{"htmlText":"<p>Bright loft &amp; terrace.</p><b>Walk everywhere.</b>"},
  "personCapacity":4,
  "ratingAverage":4.88,
  "ratingCount":213,
  "categoryRatings":[
    {"localizedCategoryName":"Cleanliness","rating":4.9},
    {"localizedCategoryName":"Location","rating":5}
  ],
  "ratingDistribution":[{"rating":5,"count":180},{"rating":4,"count":22}],
  "isGuestFavorite":true,
  "hostInfo":{"name":"Lucía","isSuperhost":true,"stats":["1,234 Reviews","4.9 Rating","8 Years hosting"]},
  "petPolicy":{"allowed":true,"maxPets":1},
  "seeAllAmenitiesGroups":[
    {"title":"Bathroom","amenities":[{"title":"Hair dryer","available":true},{"title":"Bathtub","available":false}]},
    {"title":"Internet","amenities":[{"title":"Wifi"}]}
  ],
  "rules":{"groupItems":[{"title":"Check-in after 3 pm","items":[{"title":"No parties"}]}]},
  "heroMedia":[
    {"image":{"uri":"https://a0.muscache.com/im/pictures/hero1.jpg"}},
    {"picture":"https://a0.muscache.com/im/pictures/hero2.jpg"}
  ],
  "sharingConfig":{"shareUrl":"https://www.airbnb.com/rooms/16449601?check_in=2026-01-10"}
}}}`

func TestParseRoomDetail(t *testing.T) {
	room, err := parseRoom(deferredHTML(roomValue), "16449601", "https://www.airbnb.com/rooms/16449601")
	if err != nil {
		t.Fatalf("parseRoom: %v", err)
	}
	if room.ID != "16449601" {
		t.Fatalf("id = %q", room.ID)
	}
	if room.Title != "Cozy loft in Malasaña" {
		t.Fatalf("title = %q", room.Title)
	}
	if room.OverviewTitle != "Entire loft hosted by Lucía" {
		t.Fatalf("overview title = %q", room.OverviewTitle)
	}
	if strings.Join(room.OverviewItems, "|") != "4 guests|2 beds|1 bath" {
		t.Fatalf("overview items = %v", room.OverviewItems)
	}
	if room.PropertyType != "Entire loft" || room.SpaceType != "Entire home" {
		t.Fatalf("property/space = %q/%q", room.PropertyType, room.SpaceType)
	}
	if room.CountryCode != "ES" {
		t.Fatalf("country = %q", room.CountryCode)
	}
	if room.Description != "Bright loft & terrace. Walk everywhere." {
		t.Fatalf("description = %q", room.Description)
	}
	if room.PersonCapacity == nil || *room.PersonCapacity != 4 {
		t.Fatalf("capacity = %v", room.PersonCapacity)
	}
	if room.Lat == nil || *room.Lat != 40.4262 || room.Lon == nil || *room.Lon != -3.7038 {
		t.Fatalf("coordinates = %v,%v", room.Lat, room.Lon)
	}
	if room.Rating == nil || *room.Rating != 4.88 || room.ReviewCount == nil || *room.ReviewCount != 213 {
		t.Fatalf("rating = %v/%v", room.Rating, room.ReviewCount)
	}
	if room.CategoryRatings["Cleanliness"] != "4.9" || room.CategoryRatings["Location"] != "5" {
		t.Fatalf("category ratings = %v", room.CategoryRatings)
	}
	if room.RatingDistribution["5"] != "180" || room.RatingDistribution["4"] != "22" {
		t.Fatalf("rating distribution = %v", room.RatingDistribution)
	}
	if !room.IsGuestFavorite {
		t.Fatal("guest favorite not detected")
	}
	if room.Host.Name != "Lucía" || !room.Host.IsSuperhost {
		t.Fatalf("host = %+v", room.Host)
	}
	if room.Host.ReviewCount != "1,234" || room.Host.Rating != "4.9" || room.Host.YearsHosting != "8" {
		t.Fatalf("host stats = %+v", room.Host)
	}
	if room.PetPolicy == nil || !room.PetPolicy.Allowed || room.PetPolicy.MaxPets != 1 {
		t.Fatalf("pet policy = %+v", room.PetPolicy)
	}
	if len(room.AmenityGroups) != 2 {
		t.Fatalf("amenity groups = %+v", room.AmenityGroups)
	}
	if room.AmenityGroups[0].Title != "Bathroom" || strings.Join(room.AmenityGroups[0].Amenities, ",") != "Hair dryer" {
		t.Fatalf("bathroom amenities = %+v", room.AmenityGroups[0])
	}
	if strings.Join(room.Rules, "|") != "Check-in after 3 pm|No parties" {
		t.Fatalf("rules = %v", room.Rules)
	}
	if len(room.Photos) != 2 || room.Photos[0] != "https://a0.muscache.com/im/pictures/hero1.jpg" {
		t.Fatalf("photos = %v", room.Photos)
	}
	if room.URL != "https://www.airbnb.com/rooms/16449601?check_in=2026-01-10" {
		t.Fatalf("url = %q", room.URL)
	}
	if room.PriceNote != priceNote {
		t.Fatalf("price note = %q", room.PriceNote)
	}
}

func TestParseRoomJSONLDFallback(t *testing.T) {
	body := []byte(`<!DOCTYPE html><html><head>
<script type="application/ld+json">{"@context":"https://schema.org","@graph":[{"@type":["VacationRental"],"name":"Casa Azul","description":"Sea views &amp; a pool","url":"https://www.airbnb.com/rooms/999","image":["https://img/1.jpg","https://img/2.jpg"],"latitude":36.5,"longitude":-4.9,"address":{"addressCountry":"ES"},"aggregateRating":{"@type":"AggregateRating","ratingValue":4.7,"reviewCount":88},"containsPlace":{"occupancy":{"value":1}}}]}</script>
</head><body><h1>Casa Azul</h1></body></html>`)
	room, err := parseRoom(body, "999", "https://www.airbnb.com/rooms/999")
	if err != nil {
		t.Fatalf("parseRoom: %v", err)
	}
	if room.Title != "Casa Azul" {
		t.Fatalf("title = %q", room.Title)
	}
	if room.Description != "Sea views & a pool" {
		t.Fatalf("description = %q", room.Description)
	}
	if len(room.Photos) != 2 || room.Photos[1] != "https://img/2.jpg" {
		t.Fatalf("photos = %v", room.Photos)
	}
	if room.Lat == nil || *room.Lat != 36.5 || room.Lon == nil || *room.Lon != -4.9 {
		t.Fatalf("coordinates = %v,%v", room.Lat, room.Lon)
	}
	if room.CountryCode != "ES" {
		t.Fatalf("country = %q", room.CountryCode)
	}
	if room.Rating == nil || *room.Rating != 4.7 || room.ReviewCount == nil || *room.ReviewCount != 88 {
		t.Fatalf("rating = %v/%v", room.Rating, room.ReviewCount)
	}
	if room.PersonCapacity != nil {
		t.Fatalf("capacity = %v, want nil: JSON-LD containsPlace.occupancy is not the guest capacity", *room.PersonCapacity)
	}
	if room.PriceNote != priceNote {
		t.Fatalf("price note = %q", room.PriceNote)
	}
}

func TestParseRoomSoftBlock(t *testing.T) {
	body := []byte(`<!DOCTYPE html><html><body><h1>Sorry, this listing is unavailable.</h1></body></html>`)
	if _, err := parseRoom(body, "1", "https://www.airbnb.com/rooms/1"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("got %v, want ErrBlocked", err)
	}
	islandOnly := deferredHTML(`{"data":{"error":{"code":404,"message":"listing removed"}}}`)
	if _, err := parseRoom(islandOnly, "1", "https://www.airbnb.com/rooms/1"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("island without node: got %v, want ErrBlocked", err)
	}
	seoDecoy := deferredHTML(`{"data":{"seo":{"node":{"title":"Sorry, this listing is unavailable"}}}}`)
	if _, err := parseRoom(seoDecoy, "1", "https://www.airbnb.com/rooms/1"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("seo decoy: got %v, want ErrBlocked", err)
	}
	maxPetsOnly := deferredHTML(`{"data":{"node":{"id":"1","title":"Tiny studio","personCapacity":2,"petPolicy":{"maxPetCount":2}}}}`)
	room, err := parseRoom(maxPetsOnly, "1", "https://www.airbnb.com/rooms/1")
	if err != nil {
		t.Fatalf("max pets only: %v", err)
	}
	if room.PetPolicy != nil {
		t.Fatalf("pet policy = %+v, want nil when Airbnb states no allowed flag", room.PetPolicy)
	}
}

func TestGetRoomMapsGoneToNotFound(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("check_in") != "2026-01-10" || r.URL.Query().Get("check_out") != "2026-01-13" {
			t.Errorf("expected check_in/check_out underscores in %q", r.URL.RawQuery)
		}
		w.WriteHeader(http.StatusGone)
		_, _ = w.Write([]byte("<html>gone</html>"))
	}))
	defer server.Close()
	withBaseURL(t, server.URL)

	_, err := GetRoom(context.Background(), httpcache.New(true), "https://www.airbnb.com/rooms/16449601?check_in=2026-01-10&check_out=2026-01-13", "2026-01-10", "2026-01-13", 2, "EUR")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}

	notFound := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer notFound.Close()
	withBaseURL(t, notFound.URL)
	if _, err := GetRoom(context.Background(), httpcache.New(true), "16449601", "", "", 0, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("404: got %v, want ErrNotFound", err)
	}
}

func TestGetRoomParsesServedPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rooms/16449601" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		_, _ = w.Write(deferredHTML(roomValue))
	}))
	defer server.Close()
	withBaseURL(t, server.URL)
	room, err := GetRoom(context.Background(), httpcache.New(true), "16449601", "", "", 2, "EUR")
	if err != nil {
		t.Fatalf("GetRoom: %v", err)
	}
	if room.Title != "Cozy loft in Malasaña" {
		t.Fatalf("title = %q", room.Title)
	}
	if room.URL != "https://www.airbnb.com/rooms/16449601?check_in=2026-01-10" {
		t.Fatalf("url = %q", room.URL)
	}
}

func TestParseRoomURLFallback(t *testing.T) {
	body := deferredHTML(`{"data":{"node":{"id":"123","title":"Tiny studio","personCapacity":2}}}`)
	room, err := parseRoom(body, "123", "https://www.airbnb.com/rooms/123")
	if err != nil {
		t.Fatalf("parseRoom: %v", err)
	}
	if room.URL != "https://www.airbnb.com/rooms/123" {
		t.Fatalf("url = %q", room.URL)
	}

	minimal := deferredHTML(`{"data":{"node":{"id":"123","title":"Tiny studio"}}}`)
	sparse, err := parseRoom(minimal, "123", "https://www.airbnb.com/rooms/123")
	if err != nil {
		t.Fatalf("sparse node at data.node must not count as a block: %v", err)
	}
	if sparse.Title != "Tiny studio" {
		t.Fatalf("title = %q", sparse.Title)
	}
}

func TestSearchPaginatesAndDedupes(t *testing.T) {
	page1 := deferredHTML(`{"data":{"presentation":{"staysSearch":{"results":{
		"filters":{"filterPanel":{"resultCount":3}},
		"paginationInfo":{"pageCursors":["cursor-1","cursor-2"]},
		"searchResults":[
			{"demandStayListing":{"id":"RGVtYW5kU3RheUxpc3Rpbmc6MTY0NDk2MDE="},"title":"A"},
			{"demandStayListing":{"id":"RGVtYW5kU3RheUxpc3Rpbmc6OTg3NjU0"},"title":"B"}
		]}}}}}`)
	page2 := deferredHTML(`{"data":{"presentation":{"staysSearch":{"results":{
		"filters":{"filterPanel":{"resultCount":3}},
		"searchResults":[
			{"demandStayListing":{"id":"RGVtYW5kU3RheUxpc3Rpbmc6OTg3NjU0"},"title":"B again"},
			{"demandStayListing":{"id":"RGVtYW5kU3RheUxpc3Rpbmc6NTU1MDAw"},"title":"C"}
		]}}}}}`)
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.Query().Get("cursor"))
		if r.URL.Query().Get("cursor") == "" {
			_, _ = w.Write(page1)
			return
		}
		_, _ = w.Write(page2)
	}))
	defer server.Close()
	withBaseURL(t, server.URL)

	response, err := Search(context.Background(), httpcache.New(true), SearchQuery{Location: "Madrid", Pages: 3})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(requests) != 2 {
		t.Fatalf("requests = %v, want 2 pages", requests)
	}
	if requests[1] != "cursor-2" {
		t.Fatalf("second request cursor = %q", requests[1])
	}
	if response.PagesFetched != 2 {
		t.Fatalf("pages fetched = %d", response.PagesFetched)
	}
	if len(response.Listings) != 3 {
		t.Fatalf("listings = %d, want 3 after dedupe", len(response.Listings))
	}
	ids := []string{response.Listings[0].ID, response.Listings[1].ID, response.Listings[2].ID}
	if strings.Join(ids, ",") != "16449601,987654,555000" {
		t.Fatalf("ids = %v", ids)
	}
	if response.ResultCount == nil || *response.ResultCount != 3 {
		t.Fatalf("result count = %v", response.ResultCount)
	}
	firstPage, err := Search(context.Background(), httpcache.New(true), SearchQuery{Location: "Madrid", Pages: 1})
	if err != nil {
		t.Fatalf("single page search: %v", err)
	}
	if firstPage.NextCursor != "cursor-2" {
		t.Fatalf("next cursor = %q, want cursor-2 for --cursor continuation", firstPage.NextCursor)
	}
	if !strings.Contains(response.SearchURL, "/s/homes?") || !strings.Contains(response.SearchURL, "query=Madrid") {
		t.Fatalf("search url = %q", response.SearchURL)
	}
}

func TestBuildSearchURL(t *testing.T) {
	q := SearchQuery{
		Location:       "Madrid",
		Checkin:        "2026-01-10",
		Checkout:       "2026-01-13",
		Currency:       "EUR",
		Adults:         2,
		Children:       1,
		Pets:           1,
		MinPrice:       100,
		MaxPrice:       250,
		MinBedrooms:    2,
		MinBeds:        1,
		MinBaths:       1,
		RoomTypes:      []string{"entire", "private", "Unique stay"},
		Amenities:      []string{"wifi", "25"},
		Superhost:      true,
		GuestFavorite:  true,
		InstantBook:    true,
		FlexibleCancel: true,
		Cursor:         "abc123==",
	}
	raw, err := BuildSearchURL(q)
	if err != nil {
		t.Fatalf("BuildSearchURL: %v", err)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Path != "/s/homes" {
		t.Fatalf("path = %q", parsed.Path)
	}
	values := parsed.Query()
	for key, want := range map[string]string{
		"query":                 "Madrid",
		"checkin":               "2026-01-10",
		"checkout":              "2026-01-13",
		"currency":              "EUR",
		"adults":                "2",
		"children":              "1",
		"pets":                  "1",
		"price_min":             "100",
		"price_max":             "250",
		"min_bedrooms":          "2",
		"min_beds":              "1",
		"min_bathrooms":         "1",
		"superhost":             "true",
		"guest_favorite":        "true",
		"ib":                    "true",
		"flexible_cancellation": "true",
		"cursor":                "abc123==",
	} {
		if got := values.Get(key); got != want {
			t.Fatalf("%s = %q, want %q (url %s)", key, got, want, raw)
		}
	}
	if got := values["room_types[]"]; strings.Join(got, "|") != "Entire home/apt|Private room|Unique stay" {
		t.Fatalf("room_types[] = %v", got)
	}
	if got := values["amenities[]"]; strings.Join(got, "|") != "4|25" {
		t.Fatalf("amenities[] = %v", got)
	}
	for _, key := range []string{"superhost", "guest_favorite", "ib", "flexible_cancellation"} {
		if values.Get(key) == "1" {
			t.Fatalf("%s must be true, not 1", key)
		}
	}
	if strings.Contains(raw, "search_by_map") {
		t.Fatalf("unexpected map search: %s", raw)
	}
}

func TestBuildSearchURLWithBounds(t *testing.T) {
	raw, err := BuildSearchURL(SearchQuery{Bounds: "40.40,-3.75,40.45,-3.68"})
	if err != nil {
		t.Fatalf("BuildSearchURL: %v", err)
	}
	values, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	q := values.Query()
	if q.Get("search_by_map") != "true" {
		t.Fatalf("search_by_map = %q", q.Get("search_by_map"))
	}
	if q.Get("sw_lat") != "40.40" || q.Get("sw_lng") != "-3.75" || q.Get("ne_lat") != "40.45" || q.Get("ne_lng") != "-3.68" {
		t.Fatalf("bounds = %v", q)
	}
	if q.Get("query") != "" {
		t.Fatalf("query should be empty for a pure map search: %q", q.Get("query"))
	}

	if _, err := BuildSearchURL(SearchQuery{Bounds: "40.40,-3.75,40.45"}); err == nil {
		t.Fatal("expected an error for malformed bounds")
	}
	if _, err := BuildSearchURL(SearchQuery{Bounds: "a,b,c,d"}); err == nil {
		t.Fatal("expected an error for non-numeric bounds")
	}
	if _, err := BuildSearchURL(SearchQuery{Amenities: []string{"teleporter"}}); err == nil {
		t.Fatal("expected an error for an unknown amenity")
	}
}

func TestExtractRoomID(t *testing.T) {
	cases := map[string]string{
		"16449601": "16449601",
		"https://www.airbnb.com/rooms/16449601?check_in=2026-01-10": "16449601",
		"https://www.airbnb.com/rooms/16449601/?source=share":       "16449601",
		"www.airbnb.com/room/16449601":                              "16449601",
		" https://airbnb.com/rooms/16449601 ":                       "16449601",
	}
	for input, want := range cases {
		got, err := ExtractRoomID(input)
		if err != nil {
			t.Fatalf("ExtractRoomID(%q): %v", input, err)
		}
		if got != want {
			t.Fatalf("ExtractRoomID(%q) = %q, want %q", input, got, want)
		}
	}
	for _, input := range []string{"", "   ", "https://www.airbnb.com/s/homes?query=Madrid", "loft-123"} {
		if _, err := ExtractRoomID(input); err == nil {
			t.Fatalf("ExtractRoomID(%q) should fail", input)
		}
	}
}

func TestResolveAmenityID(t *testing.T) {
	cases := map[string]int{
		"4":                4,
		"WIFI":             4,
		"Wi-Fi":            4,
		"air conditioning": 5,
		"ac":               5,
		"Hot-Tub":          25,
		"hot tub":          25,
		"ev charger":       97,
		"self check-in":    51,
		"crib":             286,
		"washer":           33,
	}
	for input, want := range cases {
		got, err := ResolveAmenityID(input)
		if err != nil {
			t.Fatalf("ResolveAmenityID(%q): %v", input, err)
		}
		if got != want {
			t.Fatalf("ResolveAmenityID(%q) = %d, want %d", input, got, want)
		}
	}
	for _, input := range []string{"", "0", "-3", "teleporter"} {
		if _, err := ResolveAmenityID(input); err == nil {
			t.Fatalf("ResolveAmenityID(%q) should fail", input)
		}
	}
}

func TestKnownAmenities(t *testing.T) {
	listed := KnownAmenities()
	if len(listed) < 18 {
		t.Fatalf("only %d amenities", len(listed))
	}
	byID := map[int]Amenity{}
	for _, amenity := range listed {
		byID[amenity.ID] = amenity
	}
	for id, name := range map[int]string{4: "wifi", 5: "ac", 7: "pool", 8: "kitchen", 9: "parking", 15: "gym", 25: "hot tub", 27: "fireplace", 30: "heating", 33: "washer", 34: "dryer", 47: "workspace", 51: "self check-in", 53: "dishwasher", 58: "tv", 92: "ski-in/out", 97: "ev charger", 286: "crib"} {
		if byID[id].Name != name {
			t.Fatalf("amenity %d = %q, want %q", id, byID[id].Name, name)
		}
	}
	listed[0].Name = "mutated"
	if KnownAmenities()[0].Name == "mutated" {
		t.Fatal("KnownAmenities must return a copy")
	}
}

func TestStripHTML(t *testing.T) {
	cases := map[string]string{
		"<p>Bright loft &amp; terrace.</p><b>Great</b>": "Bright loft & terrace. Great",
		"  plain   text  ": "plain text",
		"":                 "",
		"a <br/> b":        "a b",
	}
	for input, want := range cases {
		if got := stripHTML(input); got != want {
			t.Fatalf("stripHTML(%q) = %q, want %q", input, got, want)
		}
	}
}

const pdpNestedValue = `{"data":{"node":{
  "id":"16449601",
  "propertyType":"SERVICED_APARTMENT",
  "spaceType":"ENTIRE_HOME",
  "personCapacity":4,
  "location":{"countryCode":"ES","coordinate":{"latitude":40.4262,"longitude":-3.7038}},
  "petPolicy":{"isAllowed":true,"maxPetCount":2},
  "listingRatingStats":{"overallRatingStats":{"ratingCount":"57","ratingAverage":4.6}},
  "pdpPresentation":{
    "title":{"content":{"localizedStringWithTranslationPreference":"Nested loft in Malasaña"}},
    "overview":{"title":"Entire loft in Madrid, Spain","items":["4 guests","2 beds"]},
    "descriptions":{
      "longDescriptionHtml":{"localizedStringWithTranslationPreference":"<p>Nested description &amp; terrace.</p>"},
      "shortDescriptionHtml":{"content":{"localizedStringWithTranslationPreference":"<p>Short.</p>"}}
    },
    "amenities":{"seeAllAmenitiesGroups":[
      {"title":"Bedroom","amenities":[{"title":"Essential linens","available":true},{"title":"Hangers","available":false}]},
      {"title":"Not included","amenities":[{"title":"Air conditioning","available":false}]}
    ]},
    "rules":{"groupItems":[
      {"title":"Standard house rules","items":[{"title":"No smoking"},{"title":"No parties"}]}
    ]},
    "heroMedia":{"edges":[
      {"node":{"image":{"uri":"https://img/hero.jpg"}}},
      {"node":{"image":{"uri":"https://img/hero2.jpg"}}}
    ]},
    "quality":{
      "isGuestFavorite":true,
      "categoryRatings":[
        {"categoryType":"CLEANLINESS","label":"Cleanliness","localizedRating":"4.8"},
        {"categoryType":"ACCURACY","label":"Accuracy","localizedRating":"4.7"}
      ],
      "ratingDistribution":[{"label":"5","localizedRating":"79%"},{"label":"4","localizedRating":"17%"}],
      "hostRatingCount":"3616"
    },
    "hostInfo":{"passportData":{
      "name":"Lucía",
      "isSuperhost":true,
      "ratingAverage":4.78,
      "ratingCount":3616,
      "stats":[
        {"label":"Reviews","value":"3616","type":"REVIEW_COUNT"},
        {"label":"Rating","value":"4.78","type":"RATING"},
        {"label":"Years hosting","value":"10","type":"YEARS_HOSTING"}
      ]
    }},
    "sharingConfig":{"propertyType":"Entire serviced apartment","shareUrl":"https://www.airbnb.com/rooms/16449601"}
  }
}}}`

func TestParseRoomUnderPDPPresentation(t *testing.T) {
	room, err := parseRoom(deferredHTML(pdpNestedValue), "16449601", "https://www.airbnb.com/rooms/16449601")
	if err != nil {
		t.Fatalf("parseRoom: %v", err)
	}
	if room.Title != "Nested loft in Malasaña" {
		t.Fatalf("title = %q", room.Title)
	}
	if room.OverviewTitle != "Entire loft in Madrid, Spain" || strings.Join(room.OverviewItems, "|") != "4 guests|2 beds" {
		t.Fatalf("overview = %q / %v", room.OverviewTitle, room.OverviewItems)
	}
	if room.PropertyType != "Entire serviced apartment" || room.SpaceType != "ENTIRE_HOME" {
		t.Fatalf("types = %q / %q", room.PropertyType, room.SpaceType)
	}
	if room.Description != "Nested description & terrace." {
		t.Fatalf("description = %q", room.Description)
	}
	if room.PersonCapacity == nil || *room.PersonCapacity != 4 {
		t.Fatalf("capacity = %v", room.PersonCapacity)
	}
	if room.CountryCode != "ES" || room.Lat == nil || *room.Lat != 40.4262 {
		t.Fatalf("location = %q / %v", room.CountryCode, room.Lat)
	}
	if room.Rating == nil || *room.Rating != 4.6 || room.ReviewCount == nil || *room.ReviewCount != 57 {
		t.Fatalf("rating = %v/%v, want the listing rating from listingRatingStats not the host passport stats", room.Rating, room.ReviewCount)
	}
	if room.CategoryRatings["Cleanliness"] != "4.8" || room.CategoryRatings["Accuracy"] != "4.7" {
		t.Fatalf("category ratings = %v", room.CategoryRatings)
	}
	if room.RatingDistribution["5"] != "79%" || room.RatingDistribution["4"] != "17%" {
		t.Fatalf("rating distribution = %v", room.RatingDistribution)
	}
	if !room.IsGuestFavorite || room.Host.Name != "Lucía" || !room.Host.IsSuperhost {
		t.Fatalf("flags/host = %v / %+v", room.IsGuestFavorite, room.Host)
	}
	if room.Host.ReviewCount != "3616" || room.Host.Rating != "4.78" || room.Host.YearsHosting != "10" {
		t.Fatalf("passport stats = %+v", room.Host)
	}
	if room.PetPolicy == nil || !room.PetPolicy.Allowed || room.PetPolicy.MaxPets != 2 {
		t.Fatalf("pet policy = %+v", room.PetPolicy)
	}
	if len(room.AmenityGroups) != 1 || strings.Join(room.AmenityGroups[0].Amenities, ",") != "Essential linens" {
		t.Fatalf("amenities = %+v", room.AmenityGroups)
	}
	if strings.Join(room.Rules, "|") != "Standard house rules|No smoking|No parties" {
		t.Fatalf("rules = %v", room.Rules)
	}
	if len(room.Photos) != 2 || room.Photos[1] != "https://img/hero2.jpg" {
		t.Fatalf("photos = %v", room.Photos)
	}
}

func TestCurrencyDetection(t *testing.T) {
	cases := map[string]string{
		"€283 total, originally €462": "EUR",
		"$982 total":                  "USD",
		"CA$982 total":                "CAD",
		"A$120 total":                 "AUD",
		"£90 total":                   "GBP",
		"no amount here":              "",
	}
	for label, want := range cases {
		if got := detectCurrency(label); got != want {
			t.Fatalf("detectCurrency(%q) = %q, want %q", label, got, want)
		}
	}
}

func TestSearchExplicitCurrencyWins(t *testing.T) {
	body := deferredHTML(`{"data":{"presentation":{"staysSearch":{"results":{"searchResults":[
		{"demandStayListing":{"id":"RGVtYW5kU3RheUxpc3Rpbmc6MTY0NDk2MDE="},"structuredDisplayPrice":{"primaryLine":{"accessibilityLabel":"$982 total"}}}
	]}}}}}`)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer server.Close()
	withBaseURL(t, server.URL)

	response, err := Search(context.Background(), httpcache.New(true), SearchQuery{Location: "CDMX", Currency: "MXN"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(response.Listings) != 1 || response.Listings[0].Currency != "MXN" {
		t.Fatalf("currency = %q, want the requested MXN over the ambiguous $ symbol", response.Listings[0].Currency)
	}
}

func TestBlockedPageIsNotCached(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	good := deferredHTML(`{"data":{"presentation":{"staysSearch":{"results":{"filters":{"filterPanel":{"resultCount":0}},"searchResults":[]}}}}}`)
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			_, _ = w.Write([]byte("<html><body>Bot or not? Please prove you are human.</body></html>"))
			return
		}
		_, _ = w.Write(good)
	}))
	defer server.Close()
	withBaseURL(t, server.URL)

	client := httpcache.New(false)
	if _, err := Search(context.Background(), client, SearchQuery{Location: "Madrid"}); !errors.Is(err, ErrBlocked) {
		t.Fatalf("first search: %v, want ErrBlocked", err)
	}
	response, err := Search(context.Background(), client, SearchQuery{Location: "Madrid"})
	if err != nil {
		t.Fatalf("second search after the block lifted: %v", err)
	}
	if response.ResultCount == nil || *response.ResultCount != 0 {
		t.Fatalf("result count = %v", response.ResultCount)
	}
	if hits.Load() != 2 {
		t.Fatalf("server hits = %d, want 2: the block page must not stay cached", hits.Load())
	}
}

func TestSearchFollowsCursorPastDuplicateOnlyPage(t *testing.T) {
	pageA := deferredHTML(`{"data":{"presentation":{"staysSearch":{"results":{
		"paginationInfo":{"pageCursors":["c1","c2"]},
		"searchResults":[{"demandStayListing":{"id":"111"},"title":"A"},{"demandStayListing":{"id":"222"},"title":"B"}]}}}}}`)
	pageB := deferredHTML(`{"data":{"presentation":{"staysSearch":{"results":{
		"paginationInfo":{"pageCursors":["c2","c3"]},
		"searchResults":[{"demandStayListing":{"id":"222"},"title":"B again"}]}}}}}`)
	pageC := deferredHTML(`{"data":{"presentation":{"staysSearch":{"results":{
		"searchResults":[{"demandStayListing":{"id":"333"},"title":"C"}]}}}}}`)
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cursor := r.URL.Query().Get("cursor")
		requests = append(requests, cursor)
		switch cursor {
		case "":
			_, _ = w.Write(pageA)
		case "c2":
			_, _ = w.Write(pageB)
		default:
			_, _ = w.Write(pageC)
		}
	}))
	defer server.Close()
	withBaseURL(t, server.URL)

	response, err := Search(context.Background(), httpcache.New(true), SearchQuery{Location: "Madrid", Pages: 3})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if strings.Join(requests, ",") != ",c2,c3" {
		t.Fatalf("requests = %v, want three pages: a duplicate-only page must not stop paging", requests)
	}
	if response.PagesFetched != 3 {
		t.Fatalf("pages fetched = %d", response.PagesFetched)
	}
	if len(response.Listings) != 3 {
		t.Fatalf("listings = %d, want A, B, C", len(response.Listings))
	}
	if response.NextCursor != "" {
		t.Fatalf("next cursor = %q, want empty on the last page", response.NextCursor)
	}
}

func TestParseSearchRejectsEmptyStaysSearch(t *testing.T) {
	cases := map[string]string{
		"no results object":          `{"data":{"presentation":{"staysSearch":{}}}}`,
		"null results":               `{"data":{"presentation":{"staysSearch":{"results":null}}}}`,
		"empty results":              `{"data":{"presentation":{"staysSearch":{"results":{}}}}}`,
		"null searchResults":         `{"data":{"presentation":{"staysSearch":{"results":{"searchResults":null}}}}}`,
		"null listings with a count": `{"data":{"presentation":{"staysSearch":{"results":{"searchResults":null,"filters":{"filterPanel":{"resultCount":42}}}}}}}`,
		"object searchResults":       `{"data":{"presentation":{"staysSearch":{"results":{"searchResults":{},"filters":{"filterPanel":{"resultCount":0}}}}}}}`,
	}
	for name, value := range cases {
		if _, err := parseSearch(deferredHTML(value), ""); !errors.Is(err, ErrBlocked) {
			t.Fatalf("%s: got %v, want ErrBlocked instead of a fake empty search", name, err)
		}
	}
}

func TestDeferredStateReadsEveryIsland(t *testing.T) {
	config := `<script type="application/json" id="data-deferred-state-0" data-owner="config">{"niobeClientData":[["Config:1",{"data":{"config":{"locale":"en"}}}]]}</script>`
	search := `<script nonce="x" id="data-deferred-state-0" type="application/json">{"niobeClientData":[["Search:1",{"data":{"presentation":{"staysSearch":{"results":{"searchResults":[{"demandStayListing":{"id":"16449601"},"title":"A"}]}}}}}]]}</script>`
	response, err := parseSearch([]byte(config+search), "")
	if err != nil {
		t.Fatalf("parseSearch: %v", err)
	}
	if len(response.Listings) != 1 || response.Listings[0].ID != "16449601" {
		t.Fatalf("listings = %v", response.Listings)
	}

	room := `<script id="data-deferred-state-0" type="application/json">{"niobeClientData":[["Pdp:1",{"data":{"node":{"id":"16449601","title":"Second island loft","personCapacity":2}}}]]}</script>`
	parsed, err := parseRoom([]byte(config+room), "16449601", "https://www.airbnb.com/rooms/16449601")
	if err != nil {
		t.Fatalf("parseRoom: %v", err)
	}
	if parsed.Title != "Second island loft" {
		t.Fatalf("title = %q", parsed.Title)
	}
}
