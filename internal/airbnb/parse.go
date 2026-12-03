package airbnb

import (
	"encoding/base64"
	"encoding/json"
	"html"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type jsonObject = map[string]any

var (
	deferredStateRe = regexp.MustCompile(`(?s)<script[^>]*\bid=["']data-deferred-state-0["'][^>]*>(.*?)</script>`)
	jsonLDRe        = regexp.MustCompile(`(?s)<script[^>]*type=["']application/ld\+json["'][^>]*>(.*?)</script>`)
	tagRe           = regexp.MustCompile(`(?s)<[^>]*>`)
	spaceRe         = regexp.MustCompile(`\s+`)
	numberTokenRe   = regexp.MustCompile(`\d[\d.,\x{00a0}\x{202f} ]*`)
	ratingRe        = regexp.MustCompile(`^\s*([0-9]+(?:[.,][0-9]+)?)\s*(?:\(([0-9.,]+)\))?`)
	nightsFirstRe   = regexp.MustCompile(`(?i)(\d+)\s*nights?\s*[x×]\s*(.+)`)
	priceFirstRe    = regexp.MustCompile(`(?i)([^\d]{0,4}\d[\d.,]*)\s*[x×]\s*(\d+)\s*nights?`)
	leadingNumberRe = regexp.MustCompile(`^\s*([0-9][0-9.,]*)`)
)

func asObject(v any) jsonObject {
	if o, ok := v.(map[string]any); ok {
		return o
	}
	return nil
}

func asArray(v any) []any {
	if a, ok := v.([]any); ok {
		return a
	}
	return nil
}

func asString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case bool:
		if t {
			return "true"
		}
		return "false"
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case json.Number:
		return t.String()
	}
	return ""
}

func asFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(t), ",", "."), 64)
		if err != nil {
			return 0, false
		}
		return f, true
	}
	return 0, false
}

func asInt(v any) (int, bool) {
	switch t := v.(type) {
	case float64:
		return int(t), true
	case json.Number:
		n, err := t.Int64()
		return int(n), err == nil
	case string:
		n, err := strconv.Atoi(strings.NewReplacer(",", "", ".", "").Replace(strings.TrimSpace(t)))
		return n, err == nil
	}
	return 0, false
}

func asBool(v any) (bool, bool) {
	switch t := v.(type) {
	case bool:
		return t, true
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "true":
			return true, true
		case "false":
			return false, true
		}
	}
	return false, false
}

func firstString(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func firstNonNil(values ...any) any {
	for _, v := range values {
		if v != nil {
			return v
		}
	}
	return nil
}

func dig(v any, keys ...string) any {
	for _, key := range keys {
		o := asObject(v)
		if o == nil {
			return nil
		}
		v = o[key]
	}
	return v
}

func walkJSON(root any, visit func(jsonObject) bool) bool {
	queue := []any{root}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		switch t := current.(type) {
		case map[string]any:
			if visit(t) {
				return true
			}
			keys := make([]string, 0, len(t))
			for key := range t {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				queue = append(queue, t[key])
			}
		case []any:
			queue = append(queue, t...)
		}
	}
	return false
}

func stripHTML(s string) string {
	if s == "" {
		return ""
	}
	if strings.Contains(s, "<") {
		s = tagRe.ReplaceAllString(s, " ")
	}
	s = html.UnescapeString(s)
	return strings.TrimSpace(spaceRe.ReplaceAllString(s, " "))
}

func deferredState(body []byte) ([]any, bool) {
	var entries []any
	for _, match := range deferredStateRe.FindAllSubmatch(body, -1) {
		if island, ok := islandEntries(match[1]); ok {
			entries = append(entries, island...)
		}
	}
	if len(entries) == 0 {
		return nil, false
	}
	return entries, true
}

func islandEntries(script []byte) ([]any, bool) {
	var root any
	if err := json.Unmarshal(script, &root); err != nil {
		return nil, false
	}
	var entries []any
	for _, entry := range asArray(dig(root, "niobeClientData")) {
		pair := asArray(entry)
		if len(pair) < 2 {
			continue
		}
		entries = append(entries, decodeEmbeddedJSON(pair[1]))
	}
	if len(entries) == 0 {
		return nil, false
	}
	return entries, true
}

func decodeEmbeddedJSON(v any) any {
	s, ok := v.(string)
	if !ok {
		return v
	}
	trimmed := strings.TrimSpace(s)
	if !strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "[") {
		return v
	}
	var decoded any
	if json.Unmarshal([]byte(trimmed), &decoded) != nil {
		return v
	}
	return decoded
}

func parseSearch(body []byte, usedCursor string) (*SearchResponse, error) {
	entries, ok := deferredState(body)
	if !ok {
		return nil, ErrBlocked
	}
	var search jsonObject
	for _, entry := range entries {
		walkJSON(entry, func(o jsonObject) bool {
			if stays, ok := o["staysSearch"].(map[string]any); ok {
				search = stays
				return true
			}
			return false
		})
		if search != nil {
			break
		}
	}
	if search == nil {
		return nil, ErrBlocked
	}
	results := asObject(search["results"])
	if results == nil {
		return nil, ErrBlocked
	}
	rawListings := results["searchResults"]
	listings := asArray(rawListings)
	if rawListings != nil && listings == nil {
		return nil, ErrBlocked
	}
	if rawListings == nil {
		count, ok := asInt(dig(results, "filters", "filterPanel", "resultCount"))
		if !ok || count != 0 {
			return nil, ErrBlocked
		}
	}
	response := &SearchResponse{Listings: []Listing{}}
	if count, ok := asInt(dig(results, "filters", "filterPanel", "resultCount")); ok {
		response.ResultCount = &count
	}
	response.Heading = searchHeading(results)
	response.AppliedFilters = appliedFilters(results)
	response.NextCursor = nextCursor(results, usedCursor)
	if response.NextCursor == "" {
		response.NextCursor = nextCursor(search, usedCursor)
	}
	for _, item := range listings {
		listing, ok := parseListing(asObject(item))
		if !ok {
			continue
		}
		response.Listings = append(response.Listings, listing)
	}
	return response, nil
}

func searchHeading(results jsonObject) string {
	sections := asArray(dig(results, "sectionConfiguration", "pageTitleSections", "sections"))
	for _, section := range sections {
		data := asObject(dig(section, "sectionData"))
		title := firstString(asString(data["structuredTitle"]), asString(data["title"]))
		if title != "" {
			return stripHTML(title)
		}
	}
	return ""
}

func appliedFilters(results jsonObject) []string {
	var out []string
	seen := map[string]bool{}
	add := func(s string) {
		if s = strings.TrimSpace(s); s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, item := range asArray(dig(results, "filters", "filterState")) {
		if o := asObject(item); o != nil {
			key := firstString(asString(o["key"]), asString(o["filterKey"]), asString(o["name"]), asString(o["title"]))
			value := filterValue(o)
			if value == "" {
				continue
			}
			if key == "" {
				add(value)
				continue
			}
			add(key + "=" + value)
			continue
		}
		add(asString(item))
	}
	return out
}

func filterValue(o jsonObject) string {
	if inner := asObject(o["value"]); inner != nil {
		return typedFilterValue(inner)
	}
	if value := typedFilterValue(o); value != "" {
		return value
	}
	for _, key := range []string{"value", "values", "displayValue", "label"} {
		if value := scalarText(o[key]); value != "" {
			return value
		}
	}
	return ""
}

func typedFilterValue(o jsonObject) string {
	for _, key := range []string{"stringValue", "stringValues", "integerValue", "integerValues", "dateValue", "boolValue"} {
		if value, ok := o[key]; ok && value != nil {
			if text := scalarText(value); text != "" {
				return text
			}
		}
	}
	return ""
}

func scalarText(value any) string {
	if value == nil {
		return ""
	}
	if flag, ok := value.(bool); ok {
		if !flag {
			return ""
		}
		return "true"
	}
	return valueText(value)
}

func valueText(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case []any:
		parts := make([]string, 0, len(t))
		for _, item := range t {
			if s := valueText(item); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ",")
	case map[string]any:
		return firstString(asString(t["name"]), asString(t["localizedString"]), asString(t["label"]), asString(t["title"]), asString(t["value"]))
	}
	return asString(v)
}

func nextCursor(results jsonObject, used string) string {
	info := asObject(results["paginationInfo"])
	if info == nil {
		return ""
	}
	if cursor := firstString(asString(info["nextPageCursor"]), asString(info["nextCursor"])); cursor != "" {
		return cursor
	}
	cursors := cursorList(info["pageCursors"])
	for i, cursor := range cursors {
		if used != "" && cursor == used && i+1 < len(cursors) {
			return cursors[i+1]
		}
	}
	if used == "" {
		if len(cursors) > 1 {
			return cursors[1]
		}
		return ""
	}
	return ""
}

func cursorList(v any) []string {
	switch t := v.(type) {
	case string:
		if t = strings.TrimSpace(t); t != "" {
			return []string{t}
		}
	case []any:
		out := make([]string, 0, len(t))
		for _, item := range t {
			if s := asString(item); s != "" {
				out = append(out, s)
			}
		}
		if len(out) > 0 {
			return out
		}
	case map[string]any:
		keys := make([]string, 0, len(t))
		for key := range t {
			keys = append(keys, key)
		}
		sort.Slice(keys, func(i, j int) bool {
			a, errA := strconv.Atoi(keys[i])
			b, errB := strconv.Atoi(keys[j])
			if errA == nil && errB == nil {
				return a < b
			}
			return keys[i] < keys[j]
		})
		out := make([]string, 0, len(t))
		for _, key := range keys {
			if s := asString(t[key]); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func parseListing(item jsonObject) (Listing, bool) {
	var listing Listing
	if item == nil {
		return listing, false
	}
	stay := asObject(item["demandStayListing"])
	if stay == nil {
		stay = asObject(item["listing"])
	}
	listing.ID = decodeStayListingID(firstString(asString(stay["id"]), asString(item["id"])))
	if listing.ID == "" {
		return listing, false
	}
	listing.URL = baseURL + "/rooms/" + listing.ID
	listing.Title = stripHTML(asString(item["title"]))
	listing.Name = stripHTML(firstString(
		asString(dig(stay, "description", "name", "localizedStringWithTranslationPreference")),
		asString(dig(stay, "description", "subtitle")),
		asString(stay["name"]),
	))
	listing.Location = stripHTML(firstString(asString(item["eyebrowLocation"]), asString(dig(stay, "location", "displayLocation"))))
	listing.Lat, listing.Lon = coordinate(dig(stay, "location", "coordinate"))
	ratingText := firstString(asString(item["avgRatingLocalized"]), asString(dig(stay, "avgRatingLocalized")))
	if ratingText != "" {
		listing.Rating, listing.ReviewCount = parseRatingSummary(ratingText)
	}
	listing.Badges = badges(item)
	listing.Details = details(item)
	applyPrice(&listing, item)
	listing.Photos = photosFrom(item["contextualPictures"])
	listing.Currency = detectCurrency(firstString(listing.PriceTotalText, listing.PricePerNightText))
	return listing, true
}

func badges(item jsonObject) []string {
	var out []string
	for _, badge := range asArray(item["badges"]) {
		o := asObject(badge)
		if o == nil {
			continue
		}
		label := firstString(asString(dig(o, "loggingContext", "badgeType")), asString(o["text"]), asString(o["label"]))
		if label != "" {
			out = append(out, label)
		}
	}
	return out
}

func details(item jsonObject) []string {
	content := asObject(item["structuredContent"])
	if content == nil {
		return nil
	}
	var out []string
	for _, key := range []string{"primaryLine", "secondaryLine", "tertiaryLine"} {
		for _, line := range asArray(content[key]) {
			if o := asObject(line); o != nil {
				if body := stripHTML(asString(o["body"])); body != "" {
					out = append(out, body)
				}
				continue
			}
			if body := stripHTML(asString(line)); body != "" {
				out = append(out, body)
			}
		}
	}
	return out
}

func photosFrom(v any) []string {
	var out []string
	seen := map[string]bool{}
	add := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	items := asArray(v)
	if items == nil {
		items = asArray(dig(v, "edges"))
	}
	if items == nil {
		items = asArray(dig(v, "images"))
	}
	if items == nil && v != nil {
		items = []any{v}
	}
	for _, item := range items {
		add(urlFrom(item))
	}
	return out
}

func urlFrom(v any) string {
	switch t := v.(type) {
	case string:
		if strings.HasPrefix(t, "http") {
			return t
		}
	case map[string]any:
		for _, key := range []string{"node", "picture", "pictureUrl", "image", "url", "uri", "baseUrl", "src"} {
			if s := urlFrom(t[key]); s != "" {
				return s
			}
		}
	}
	return ""
}

func coordinate(v any) (*float64, *float64) {
	o := asObject(v)
	if o == nil {
		return nil, nil
	}
	lat, ok := asFloat(o["latitude"])
	if !ok {
		return nil, nil
	}
	lon, ok := asFloat(o["longitude"])
	if !ok {
		return nil, nil
	}
	return &lat, &lon
}

func decodeStayListingID(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if numericIDRe.MatchString(raw) {
		return raw
	}
	encodings := []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding}
	for _, encoding := range encodings {
		decoded, err := encoding.DecodeString(raw)
		if err != nil {
			continue
		}
		id := string(decoded)
		if i := strings.LastIndex(id, ":"); i >= 0 {
			id = id[i+1:]
		}
		if id = strings.TrimSpace(id); numericIDRe.MatchString(id) {
			return id
		}
	}
	return ""
}

func parseRatingSummary(text string) (*float64, *int) {
	match := ratingRe.FindStringSubmatch(text)
	if match == nil {
		return nil, nil
	}
	rating, err := strconv.ParseFloat(strings.Replace(match[1], ",", ".", 1), 64)
	if err != nil {
		return nil, nil
	}
	var count *int
	if match[2] != "" {
		if n, err := strconv.Atoi(strings.NewReplacer(",", "", ".", "").Replace(match[2])); err == nil {
			count = &n
		}
	}
	return &rating, count
}

func applyPrice(listing *Listing, item jsonObject) {
	display := asObject(item["structuredDisplayPrice"])
	if display == nil {
		return
	}
	primary := asObject(display["primaryLine"])
	label := stripHTML(asString(primary["accessibilityLabel"]))
	lower := strings.ToLower(label)
	perNight := false
	if label != "" {
		if strings.Contains(lower, "per night") || strings.Contains(lower, "/night") {
			perNight = true
			listing.PricePerNight = firstPrice(label)
			listing.PricePerNightText = label
		} else {
			listing.PriceTotal = firstPrice(label)
			listing.PriceTotalText = label
			if i := strings.Index(lower, "originally"); i >= 0 {
				listing.PriceOriginal = firstPrice(label[i:])
			}
		}
	}
	if !perNight && listing.PriceTotal == nil {
		for _, key := range []string{"discountedPrice", "price"} {
			value := asString(primary[key])
			if value == "" {
				continue
			}
			if price := firstPrice(value); price != nil {
				listing.PriceTotal = price
				if listing.PriceTotalText == "" {
					listing.PriceTotalText = value
				}
				break
			}
		}
	}
	if !perNight && listing.PriceOriginal == nil {
		if price := firstPrice(asString(primary["price"])); price != nil && (listing.PriceTotal == nil || *price > *listing.PriceTotal) {
			listing.PriceOriginal = price
		}
	}
	for _, detail := range asArray(dig(display, "explanationData", "priceDetails")) {
		for _, item := range asArray(dig(detail, "items")) {
			applyNights(listing, firstString(asString(dig(item, "description")), asString(item)))
		}
	}
}

func applyNights(listing *Listing, description string) {
	if description == "" {
		return
	}
	if match := nightsFirstRe.FindStringSubmatch(description); match != nil {
		if nights, err := strconv.Atoi(match[1]); err == nil {
			listing.Nights = &nights
			listing.PricePerNight = firstPrice(match[2])
			listing.PricePerNightText = strings.TrimSpace(match[2])
		}
		return
	}
	if match := priceFirstRe.FindStringSubmatch(description); match != nil {
		if nights, err := strconv.Atoi(match[2]); err == nil {
			listing.Nights = &nights
		}
		listing.PricePerNight = firstPrice(match[1])
		listing.PricePerNightText = strings.TrimSpace(match[1])
	}
}

func firstPrice(text string) *float64 {
	token := numberTokenRe.FindString(text)
	if token == "" {
		return nil
	}
	return parseNumeric(token)
}

func parseNumeric(token string) *float64 {
	s := strings.NewReplacer("\u00a0", "", "\u202f", "", " ", "").Replace(token)
	s = strings.TrimRight(s, ".,")
	if s == "" {
		return nil
	}
	dot := strings.LastIndex(s, ".")
	comma := strings.LastIndex(s, ",")
	switch {
	case dot >= 0 && comma >= 0:
		if dot > comma {
			s = strings.ReplaceAll(s, ",", "")
		} else {
			s = strings.ReplaceAll(s, ".", "")
			s = strings.Replace(s, ",", ".", 1)
		}
	case comma >= 0:
		if groupedNumber(s, ",") {
			s = strings.ReplaceAll(s, ",", "")
		} else {
			s = strings.Replace(s, ",", ".", 1)
		}
	case dot >= 0:
		if groupedNumber(s, ".") {
			s = strings.ReplaceAll(s, ".", "")
		}
	}
	value, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	return &value
}

func groupedNumber(s, sep string) bool {
	parts := strings.Split(s, sep)
	if len(parts) < 2 || len(parts[0]) < 1 || len(parts[0]) > 3 {
		return false
	}
	for _, part := range parts[1:] {
		if len(part) != 3 {
			return false
		}
	}
	return true
}

var currencySymbols = []struct {
	symbol string
	code   string
}{
	{"CA$", "CAD"},
	{"C$", "CAD"},
	{"A$", "AUD"},
	{"€", "EUR"},
	{"$", "USD"},
	{"£", "GBP"},
	{"¥", "JPY"},
}

func detectCurrency(text string) string {
	match := numberTokenRe.FindStringIndex(text)
	if match == nil {
		return ""
	}
	prefix := strings.TrimSpace(text[:match[0]])
	for _, currency := range currencySymbols {
		if strings.HasSuffix(prefix, currency.symbol) {
			return currency.code
		}
	}
	return ""
}

func parseRoom(body []byte, id, fallbackURL string) (*RoomDetail, error) {
	room := &RoomDetail{ID: id, URL: fallbackURL, PriceNote: priceNote}
	found := false
	if entries, ok := deferredState(body); ok {
		if node := findNode(entries); node != nil {
			fillRoom(room, node)
			found = true
		}
	}
	if !found {
		rental, ok := vacationRentalJSONLD(body)
		if !ok {
			return nil, ErrBlocked
		}
		fillRoomFromJSONLD(room, rental)
	}
	if room.ID == "" {
		room.ID = id
	}
	if room.URL == "" {
		room.URL = fallbackURL
	}
	return room, nil
}

func findNode(entries []any) jsonObject {
	for _, entry := range entries {
		if node := asObject(dig(entry, "data", "node")); node != nil && isStayNode(node) {
			return node
		}
	}
	var node jsonObject
	for _, entry := range entries {
		walkJSON(entry, func(o jsonObject) bool {
			candidate := asObject(o["node"])
			if candidate != nil && isListingNode(candidate) {
				node = candidate
				return true
			}
			return false
		})
		if node != nil {
			return node
		}
	}
	return nil
}

func isStayNode(candidate jsonObject) bool {
	if candidate["id"] != nil {
		return true
	}
	typename := asString(candidate["__typename"])
	return strings.HasPrefix(typename, "Stay") || typename == "DemandStayListing"
}

func isListingNode(candidate jsonObject) bool {
	if candidate["id"] == nil {
		return false
	}
	for _, key := range []string{"pdpPresentation", "personCapacity", "listingRatingStats", "propertyType", "spaceType", "description", "location", "sharingConfig"} {
		if candidate[key] != nil {
			return true
		}
	}
	return false
}

func fillRoom(room *RoomDetail, node jsonObject) {
	presentation := asObject(node["pdpPresentation"])
	if presentation == nil {
		presentation = jsonObject{}
	}
	overview := asObject(presentation["overview"])
	sharing := asObject(firstNonNil(presentation["sharingConfig"], node["sharingConfig"]))
	quality := asObject(presentation["quality"])
	location := asObject(node["location"])
	overall := asObject(dig(node, "listingRatingStats", "overallRatingStats"))
	if overall == nil {
		overall = asObject(node["listingRatingStats"])
	}
	room.Title = stripHTML(firstString(text(presentation["title"]), text(node["title"]), text(sharing["title"])))
	room.OverviewTitle = stripHTML(firstString(text(overview["title"]), text(node["overviewTitle"])))
	room.OverviewItems = overviewItems(overview, node)
	room.PropertyType = stripHTML(firstString(asString(sharing["propertyType"]), objectText(node["propertyType"]), objectText(presentation["propertyType"])))
	room.SpaceType = stripHTML(firstString(objectText(node["spaceType"]), objectText(presentation["spaceType"])))
	room.CountryCode = firstString(asString(location["countryCode"]), asString(dig(presentation, "location", "countryCode")), countryCodeFrom(node["address"]))
	room.Description = stripHTML(firstString(
		text(dig(presentation, "descriptions", "longDescriptionHtml")),
		text(dig(presentation, "descriptions", "shortDescriptionHtml")),
		text(dig(node, "htmlDescription", "htmlText")),
	))
	if capacity, ok := asInt(firstNonNil(node["personCapacity"], presentation["personCapacity"])); ok {
		room.PersonCapacity = &capacity
	}
	room.Lat, room.Lon = coordinate(location["coordinate"])
	if room.Lat == nil {
		room.Lat, room.Lon = coordinate(presentation["location"])
	}
	room.Rating, room.ReviewCount = ratingValues(overall, presentation, node)
	room.CategoryRatings = categoryRatings(firstNonNil(quality["categoryRatings"], node["categoryRatings"]))
	room.RatingDistribution = ratingDistribution(firstNonNil(quality["ratingDistribution"], node["ratingDistribution"]))
	if flag, ok := asBool(firstNonNil(quality["isGuestFavorite"], node["isGuestFavorite"], node["guestFavorite"])); ok {
		room.IsGuestFavorite = flag
	}
	room.Host = hostInfoFrom(asObject(firstNonNil(presentation["hostInfo"], node["hostInfo"], node["host"])))
	room.PetPolicy = petPolicyFrom(node["petPolicy"])
	room.AmenityGroups = amenityGroupsFrom(asObject(presentation["amenities"]), node)
	room.Rules = houseRulesFrom(asObject(firstNonNil(presentation["rules"], node["rules"], node["houseRules"])))
	room.Photos = roomPhotos(firstNonNil(presentation["heroMedia"], node["heroMedia"], presentation["photos"], node["photos"]))
	if share := firstString(asString(sharing["shareUrl"]), asString(node["shareUrl"])); share != "" {
		room.URL = share
	}
	if id := asString(node["id"]); id != "" && room.ID == "" {
		room.ID = id
	}
}

func objectText(v any) string {
	return stripHTML(text(v))
}

func text(v any) string {
	if s := asString(v); s != "" {
		return s
	}
	for _, path := range [][]string{
		{"content", "localizedStringWithTranslationPreference"},
		{"localizedStringWithTranslationPreference"},
		{"content", "localizedString"},
		{"localizedString"},
		{"htmlText"},
		{"content", "text"},
		{"text"},
		{"title"},
		{"name"},
	} {
		if s := asString(dig(v, path...)); s != "" {
			return s
		}
	}
	return ""
}

func overviewItems(overview jsonObject, node jsonObject) []string {
	candidates := [][]any{
		asArray(node["overviewItems"]),
		asArray(overview["items"]),
		asArray(node["overview"]),
	}
	for _, items := range candidates {
		var out []string
		for _, item := range items {
			var label string
			if o := asObject(item); o != nil {
				label = firstString(text(o["title"]), text(o["body"]), text(o["text"]), text(o["localizedTitle"]))
			} else {
				label = asString(item)
			}
			if label = stripHTML(label); label != "" {
				out = append(out, label)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

func ratingValues(overall jsonObject, presentation jsonObject, node jsonObject) (*float64, *int) {
	var rating *float64
	var count *int
	for _, source := range []jsonObject{overall, presentation, node} {
		sourceRating, sourceCount := ratingNumbers(source)
		if rating == nil {
			rating = sourceRating
		}
		if count == nil {
			count = sourceCount
		}
		if rating != nil && count != nil {
			return rating, count
		}
	}
	for _, source := range []jsonObject{presentation, node} {
		for _, key := range []string{"avgRatingLocalized", "ratingLocalized"} {
			summary := text(source[key])
			if summary == "" {
				continue
			}
			summaryRating, summaryCount := parseRatingSummary(summary)
			if rating == nil {
				rating = summaryRating
			}
			if count == nil {
				count = summaryCount
			}
		}
	}
	return rating, count
}

func ratingNumbers(source jsonObject) (*float64, *int) {
	if source == nil {
		return nil, nil
	}
	var rating *float64
	var count *int
	for _, key := range []string{"ratingAverage", "ratingValue", "overallRating", "avgRating"} {
		if value, ok := asFloat(source[key]); ok {
			rating = &value
			break
		}
	}
	for _, key := range []string{"ratingCount", "reviewCount", "reviewsCount"} {
		if value, ok := asInt(source[key]); ok {
			count = &value
			break
		}
	}
	return rating, count
}

func categoryRatings(value any) map[string]string {
	if value == nil {
		return nil
	}
	out := map[string]string{}
	if entries := asObject(value); entries != nil {
		for name, score := range entries {
			if text := asString(score); text != "" {
				out[name] = text
			}
		}
	} else {
		for _, item := range asArray(value) {
			o := asObject(item)
			if o == nil {
				continue
			}
			name := firstString(asString(o["label"]), asString(o["localizedCategoryName"]), asString(o["name"]), asString(o["category"]), asString(o["categoryType"]))
			score := firstString(asString(o["localizedRating"]), asString(o["rating"]), asString(o["score"]), asString(o["value"]))
			if name != "" && score != "" {
				out[name] = score
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func ratingDistribution(value any) map[string]string {
	out := map[string]string{}
	for _, item := range asArray(value) {
		o := asObject(item)
		if o == nil {
			continue
		}
		label := firstString(asString(o["rating"]), asString(o["label"]), asString(o["stars"]))
		count := firstString(asString(o["localizedRating"]), asString(o["count"]), asString(o["value"]), asString(o["total"]))
		if label != "" && count != "" {
			out[label] = count
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func hostInfoFrom(info jsonObject) HostInfo {
	var host HostInfo
	if info == nil {
		return host
	}
	passport := asObject(info["passportData"])
	host.Name = stripHTML(firstString(text(passport["name"]), text(info["name"]), text(info["hostName"])))
	if flag, ok := asBool(firstNonNil(passport["isSuperhost"], info["isSuperhost"])); ok {
		host.IsSuperhost = flag
	}
	host.ReviewCount = asString(firstNonNil(passport["reviewCount"], info["reviewCount"]))
	host.Rating = asString(firstNonNil(passport["rating"], info["rating"]))
	host.YearsHosting = asString(firstNonNil(passport["yearsHosting"], info["yearsHosting"]))
	for _, item := range asArray(firstNonNil(passport["stats"], info["stats"])) {
		kind, value := "", ""
		if o := asObject(item); o != nil {
			kind = firstString(asString(o["type"]), asString(o["label"]), asString(o["title"]), asString(o["name"]))
			value = firstString(text(o["value"]), text(o["text"]))
		} else {
			value = asString(item)
		}
		combined := strings.ToLower(kind + " " + value)
		number := firstString(leadingNumber(value), leadingNumber(kind))
		switch {
		case strings.Contains(combined, "review"):
			if host.ReviewCount == "" {
				host.ReviewCount = number
			}
		case strings.Contains(combined, "rating") || strings.Contains(combined, "star"):
			if host.Rating == "" {
				host.Rating = number
			}
		case strings.Contains(combined, "hosting") || strings.Contains(combined, "year"):
			if host.YearsHosting == "" {
				host.YearsHosting = number
			}
		}
	}
	return host
}

func leadingNumber(s string) string {
	if match := leadingNumberRe.FindStringSubmatch(s); match != nil {
		return strings.TrimRight(match[1], ".,")
	}
	return ""
}

func petPolicyFrom(value any) *PetPolicy {
	policy := asObject(value)
	if policy == nil {
		return nil
	}
	allowed, ok := asBool(firstNonNil(policy["isAllowed"], policy["allowed"]))
	if !ok {
		return nil
	}
	out := &PetPolicy{Allowed: allowed}
	if pets, ok := asInt(firstNonNil(policy["maxPetCount"], policy["maxPets"])); ok {
		out.MaxPets = pets
	}
	return out
}

func amenityGroupsFrom(amenities jsonObject, node jsonObject) []AmenityGroup {
	groups := asArray(dig(amenities, "seeAllAmenitiesGroups"))
	if groups == nil {
		groups = asArray(node["seeAllAmenitiesGroups"])
	}
	if groups == nil {
		groups = asArray(amenities)
	}
	var out []AmenityGroup
	for _, item := range groups {
		group := asObject(item)
		if group == nil {
			continue
		}
		title := stripHTML(firstString(text(group["title"]), text(group["name"])))
		var names []string
		for _, amenity := range asArray(firstNonNil(group["amenities"], group["items"])) {
			if o := asObject(amenity); o != nil {
				if available, ok := asBool(o["available"]); ok && !available {
					continue
				}
				if name := stripHTML(firstString(text(o["title"]), text(o["name"]))); name != "" {
					names = append(names, name)
				}
				continue
			}
			if name := stripHTML(asString(amenity)); name != "" {
				names = append(names, name)
			}
		}
		if len(names) > 0 {
			out = append(out, AmenityGroup{Title: title, Amenities: names})
		}
	}
	return out
}

func houseRulesFrom(rules jsonObject) []string {
	if rules == nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	add := func(value string) {
		if value = stripHTML(value); value != "" && !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	for _, item := range asArray(rules["groupItems"]) {
		o := asObject(item)
		if o == nil {
			add(asString(item))
			continue
		}
		add(firstString(text(o["title"]), text(o["body"]), text(o["text"])))
		for _, sub := range asArray(o["items"]) {
			if so := asObject(sub); so != nil {
				add(firstString(text(so["title"]), text(so["body"]), text(so["text"])))
				continue
			}
			add(asString(sub))
		}
	}
	return out
}

func roomPhotos(value any) []string {
	if photos := photosFrom(value); len(photos) > 0 {
		return photos
	}
	return nil
}

func vacationRentalJSONLD(body []byte) (jsonObject, bool) {
	for _, match := range jsonLDRe.FindAllSubmatch(body, -1) {
		var decoded any
		if err := json.Unmarshal(match[1], &decoded); err != nil {
			if err := json.Unmarshal([]byte(html.UnescapeString(string(match[1]))), &decoded); err != nil {
				continue
			}
		}
		var found jsonObject
		walkJSON(decoded, func(o jsonObject) bool {
			if isVacationRental(o["@type"]) {
				found = o
				return true
			}
			return false
		})
		if found != nil {
			return found, true
		}
	}
	return nil, false
}

func isVacationRental(v any) bool {
	switch t := v.(type) {
	case string:
		return strings.EqualFold(t, "VacationRental")
	case []any:
		for _, item := range t {
			if isVacationRental(item) {
				return true
			}
		}
	}
	return false
}

func fillRoomFromJSONLD(room *RoomDetail, rental jsonObject) {
	room.Title = stripHTML(firstString(asString(rental["name"]), asString(rental["headline"])))
	room.Description = stripHTML(asString(rental["description"]))
	if url := asString(rental["url"]); url != "" {
		room.URL = url
	}
	room.Photos = photosFrom(rental["image"])
	if lat, lon := coordinate(rental["geo"]); lat != nil {
		room.Lat, room.Lon = lat, lon
	} else if lat, lon := coordinate(rental); lat != nil {
		room.Lat, room.Lon = lat, lon
	}
	if rating := asObject(rental["aggregateRating"]); rating != nil {
		if value, ok := asFloat(rating["ratingValue"]); ok {
			room.Rating = &value
		}
		if count, ok := asInt(firstNonNil(rating["reviewCount"], rating["ratingCount"])); ok {
			room.ReviewCount = &count
		}
	}
	room.CountryCode = countryCodeFrom(rental["address"])
	if id := asString(rental["@id"]); room.ID == "" && id != "" {
		room.ID = id
	}
}

func countryCodeFrom(v any) string {
	address := asObject(v)
	if address == nil {
		return ""
	}
	country := address["addressCountry"]
	if o := asObject(country); o != nil {
		return firstString(asString(o["code"]), asString(o["name"]), asString(o["alternateName"]))
	}
	return asString(country)
}
