package e2e

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/DaniFdz/bnb-cli/internal/airbnb"
	"github.com/DaniFdz/bnb-cli/internal/httpcache"
)

func TestLiveSearchAndRoom(t *testing.T) {
	if os.Getenv("BNB_E2E") != "1" {
		t.Skip("set BNB_E2E=1 to run live Airbnb smoke tests")
	}

	ctx := context.Background()
	client := httpcache.New(true)
	checkin := time.Now().AddDate(0, 0, 10).Format("2006-01-02")
	checkout := time.Now().AddDate(0, 0, 13).Format("2006-01-02")

	search, err := airbnb.Search(ctx, client, airbnb.SearchQuery{
		Location: "Barcelona, Spain",
		Checkin:  checkin,
		Checkout: checkout,
		Adults:   2,
		Currency: "EUR",
		Pages:    1,
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(search.Listings) == 0 {
		t.Fatalf("search returned no listings for %s to %s", checkin, checkout)
	}
	first := search.Listings[0]
	if first.ID == "" || first.URL == "" || first.PriceTotalText == "" {
		t.Fatalf("first listing is missing id, url, or price_total_text: %+v", first)
	}

	room, err := airbnb.GetRoom(ctx, client, first.ID, checkin, checkout, 2, "EUR")
	if err != nil {
		t.Fatalf("get room %s: %v", first.ID, err)
	}
	if room.Title == "" {
		t.Errorf("room %s has no title", first.ID)
	}
	if room.PersonCapacity == nil {
		t.Errorf("room %s has no person capacity", first.ID)
	}
	if len(room.AmenityGroups) == 0 {
		t.Errorf("room %s has no amenity groups", first.ID)
	}

	if _, err := airbnb.GetRoom(ctx, client, "999999999999999999", "", "", 2, "EUR"); !errors.Is(err, airbnb.ErrNotFound) {
		t.Fatalf("missing room: got %v, want ErrNotFound", err)
	}
}
