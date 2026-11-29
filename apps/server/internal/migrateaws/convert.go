package migrateaws

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
)

var targets = map[string]string{
	"trips": "trips", "days": "trip_days", "trip-tags": "trips.tags", "tags": "trips.tags",
	"schedules": "plan_cards", "accommodations": "plan_cards", "meals": "plan_cards",
	"reservations": "plan_cards", "favorite-places": "plan_cards", "notes": "trip_days/plan_cards",
	"expenses": "expenses", "receipts": "media_items/expenses", "checklists": "checklists",
	"media": "media_items", "templates": "trips", "api-cache": "backup",
	"companions": "backup", "companions-v2": "backup", "shares": "backup",
}

type conversion struct {
	p        *plan
	ids      map[string]map[string]string
	users    map[string]string
	trips    map[string]row
	days     map[string]row
	cards    map[string]row
	media    map[string]row
	expenses map[string]row
}

func convert(s snapshot, inventory []object, users map[string]string) *plan {
	c := conversion{
		p: newPlan(), ids: make(map[string]map[string]string), users: users,
		trips: make(map[string]row), days: make(map[string]row), cards: make(map[string]row),
		media: make(map[string]row), expenses: make(map[string]row),
	}
	for _, table := range keys(s.tables) {
		entries := s.tables[table]
		slices.SortStableFunc(entries, func(a, b record) int {
			return cmp.Or(cmp.Compare(a.text("PK"), b.text("PK")), cmp.Compare(a.text("SK"), b.text("SK")), cmp.Compare(a.id(), b.id()))
		})
		target := targets[table]
		count := tableCount{input: len(entries), target: first(target, "unmapped")}
		if target == "backup" {
			count.backup = len(entries)
		}
		c.p.counts[table] = count
		if target == "" && len(entries) > 0 {
			c.p.issue(table, "unmapped nonempty table")
		}
		c.ids[table] = make(map[string]string)
		for _, entry := range entries {
			if id := entry.id(); id != "" {
				c.ids[table][id] = mappedID(table, id, entry.created())
			}
		}
	}
	c.convertRows("trips", s.tables["trips"], c.trip)
	c.convertDays(s)
	for _, table := range []string{"schedules", "accommodations", "meals", "favorite-places"} {
		c.convertRows(table, s.tables[table], func(r record) error {
			dayID := r.dayID()
			if (table == "schedules" || table == "meals") && dayID != "" && c.ids["days"][dayID] == "" {
				c.p.exclude("missing-day", table, r)
				return nil
			}
			return c.card(table, r)
		})
	}
	c.convertRows("reservations", s.tables["reservations"], c.reservation)
	c.convertRows("notes", s.tables["notes"], c.note)
	c.convertRows("expenses", s.tables["expenses"], c.expense)
	c.convertRows("checklists", s.tables["checklists"], c.checklist)
	c.mergeTags(s.tables["tags"], s.tables["trip-tags"])
	c.convertMedia(s, inventory)
	c.convertRows("templates", s.tables["templates"], c.template)
	c.checkUniqueRows()
	return c.p
}

func (c *conversion) convertDays(s snapshot) {
	type tripDate struct{ trip, date string }
	group := func(r record) tripDate {
		return tripDate{r.foreign("tripId", "TRIP"), r.text("date", "travelDate", "travel_date")}
	}
	populated := make(map[tripDate]bool)
	for _, r := range s.tables["days"] {
		key := group(r)
		if key.trip != "" && key.date != "" && dayHasContent(r) {
			populated[key] = true
		}
	}
	referenced := make(map[string]bool)
	for _, table := range []string{"schedules", "meals", "accommodations", "media", "expenses"} {
		for _, r := range s.tables[table] {
			if id := r.dayID(); id != "" {
				referenced[id] = true
			}
		}
	}
	c.convertRows("days", s.tables["days"], func(r record) error {
		if populated[group(r)] && !dayHasContent(r) && !referenced[r.id()] {
			c.p.exclude("empty-duplicate-day", "days", r)
			return nil
		}
		return c.day(r)
	})
}

func dayHasContent(r record) bool {
	for _, field := range []string{"title", "region", "regionLabel", "dailyNote", "daily_note", "dailySummary", "weather", "accommodation"} {
		if strings.TrimSpace(r.text(field)) != "" {
			return true
		}
	}
	if cost := r.text("accommodationCost", "accommodation_cost"); cost != "" {
		amount, err := exactAmount(cost)
		return err != nil || amount.Sign() != 0
	}
	return false
}

func (c *conversion) convertRows(table string, entries []record, convert func(record) error) {
	for _, r := range entries {
		if err := convert(r); err != nil {
			c.p.block(table, err.Error())
		}
	}
}

func (c *conversion) audit(r record, trip row, fields ...string) (string, error) {
	old := r.text(fields...)
	if old == "" && trip != nil {
		return trip["created_by"].(string), nil
	}
	if old == "" {
		old = r.foreign("userId", "USER")
	}
	if old == "" {
		return "", fmt.Errorf("missing owner")
	}
	if c.users == nil {
		// Read-only planning can count rows before the administrator supplies the subjects.
		return old, nil
	}
	if sub := c.users[old]; sub != "" {
		return sub, nil
	}
	return "", fmt.Errorf("missing user mapping")
}

func auditFields() []string {
	return []string{"createdBy", "created_by", "ownerId", "userId", "owner_id", "user_id"}
}

func (c *conversion) authors(r record, trip row) (string, string, error) {
	author, err := c.audit(r, trip, auditFields()...)
	if err != nil {
		return "", "", err
	}
	editor := author
	if r.text("updatedBy", "updated_by") != "" {
		editor, err = c.audit(r, trip, "updatedBy", "updated_by")
	}
	return author, editor, err
}

func (c *conversion) trip(r record) error {
	id := c.ids["trips"][r.id()]
	title := r.text("title", "name")
	start, end := r.text("startDate", "start_date"), r.text("endDate", "end_date")
	startDate, startErr := time.Parse(time.DateOnly, start)
	endDate, endErr := time.Parse(time.DateOnly, end)
	if id == "" || startErr != nil || endErr != nil || endDate.Before(startDate) || title == "" {
		return fmt.Errorf("missing or invalid trip ID, dates or title")
	}
	status := enum(r.text("status"), map[string]string{"1": "planning", "2": "ongoing", "3": "completed"}, "planning", "ongoing", "completed")
	if status == "" {
		return fmt.Errorf("invalid trip status")
	}
	author, editor, err := c.authors(r, nil)
	if err != nil {
		return err
	}
	zone := first(r.text("timezone"), tripTimezone)
	if _, err := time.LoadLocation(zone); err != nil {
		return fmt.Errorf("invalid trip timezone")
	}
	countries := textList(r["countries"])
	if len(countries) == 0 {
		countries = []string{first(r.text("countryCode", "country"), "JP")}
	}
	regions := textList(r["regions"])
	if len(regions) == 0 && r.text("destination", "region") != "" {
		regions = []string{r.text("destination", "region")}
	}
	value := row{
		"id": id, "title": title, "summary": nullText(r.text("description", "summary")),
		"start_date": start, "end_date": end, "timezone": zone, "status": status,
		"countries": countries, "regions": regions, "tags": textList(r["tags"]),
		"live_share_on": r.flag("liveShareOn", "live_share_on"),
		"created_at":    timestamp(r.text("createdAt", "created_at"), startDate),
		"updated_at":    timestamp(r.text("updatedAt", "updated_at"), timestamp(r.text("createdAt", "created_at"), startDate)),
		"created_by":    author, "updated_by": editor, "cover_media_id": nil,
	}
	for _, currency := range []string{"krw", "jpy"} {
		value["budget_"+currency] = nil
	}
	budget := r.text("budgetAmount", "totalBudget")
	if m, ok := r["totalBudget"].(map[string]any); ok {
		budget = record(m).text("amount")
		r = cloneRecord(r, "budgetCurrency", record(m).text("currency"))
	}
	for _, currency := range []string{"krw", "jpy"} {
		explicit := r.text("budget_"+currency, "budget"+strings.ToUpper(currency))
		if explicit == "" && strings.EqualFold(r.text("budgetCurrency", "currency"), currency) {
			explicit = budget
		}
		if explicit != "" {
			amount, err := strconv.ParseInt(explicit, 10, 64)
			if err != nil {
				return fmt.Errorf("invalid trip budget")
			}
			value["budget_"+currency] = amount
		}
	}
	if budget != "" && value["budget_krw"] == nil && value["budget_jpy"] == nil && budget != "0" {
		return fmt.Errorf("trip budget missing supported currency")
	}
	c.trips[r.id()] = value
	c.p.add("trips", "trips", value)
	return nil
}

func cloneRecord(r record, key string, value any) record {
	cloned := make(record, len(r)+1)
	for k, v := range r {
		cloned[k] = v
	}
	cloned[key] = value
	return cloned
}

func (c *conversion) day(r record) error {
	id := c.ids["days"][r.id()]
	trip := c.trips[r.foreign("tripId", "TRIP")]
	index, err := strconv.ParseInt(r.text("dayNumber", "day_number"), 10, 32)
	date := r.text("date", "travelDate", "travel_date")
	_, dateErr := time.Parse(time.DateOnly, date)
	if id == "" || trip == nil || err != nil || index < 1 || dateErr != nil {
		return fmt.Errorf("missing or invalid day ID, trip, number or date")
	}
	value := row{
		"id": id, "trip_id": trip["id"], "day_number": int32(index), "travel_date": date,
		"region_label": nullText(r.text("region", "regionLabel")),
		"daily_note":   nullText(r.text("dailyNote", "daily_note", "dailySummary")),
	}
	c.days[r.id()] = value
	c.p.add("days", "trip_days", value)
	return nil
}

func (c *conversion) tripAndDay(r record) (row, row, error) {
	trip := c.trips[r.foreign("tripId", "TRIP")]
	dayID := r.dayID()
	day := c.days[dayID]
	if dayID != "" && day == nil {
		return nil, nil, fmt.Errorf("missing day")
	}
	if day != nil {
		if trip != nil && trip["id"] != day["trip_id"] {
			return nil, nil, fmt.Errorf("day belongs to a different trip")
		}
		if r.foreign("tripId", "TRIP") == "" {
			for _, found := range c.trips {
				if found["id"] == day["trip_id"] {
					trip = found
					break
				}
			}
		}
	}
	if trip == nil {
		return nil, nil, fmt.Errorf("missing trip")
	}
	return trip, day, nil
}

func rowID(r row) any {
	return r["id"]
}

func enum(raw string, legacy map[string]string, allowed ...string) string {
	if slices.Contains(allowed, raw) {
		return raw
	}
	return legacy[raw]
}

func (c *conversion) checkUniqueRows() {
	for _, table := range keys(c.p.rows) {
		ids := make(map[any]bool)
		for _, r := range c.p.rows[table] {
			id := r["id"]
			if ids[id] {
				c.p.issue(table, "duplicate target ID")
			}
			ids[id] = true
		}
	}
	dates := make(map[[2]any]bool)
	numbers := make(map[[2]any]bool)
	for _, d := range c.p.rows["trip_days"] {
		date, number := [2]any{d["trip_id"], d["travel_date"]}, [2]any{d["trip_id"], d["day_number"]}
		if dates[date] {
			c.p.issues["duplicate trip/date"]++
		}
		if numbers[number] {
			c.p.issues["duplicate trip/day number"]++
		}
		dates[date], numbers[number] = true, true
	}
}

func (c *conversion) mergeTags(tags, links []record) {
	names := make(map[string]string)
	for _, r := range tags {
		if r.id() != "" && r.text("name") != "" {
			names[r.id()] = r.text("name")
		}
	}
	used := make(map[string]bool)
	for _, r := range links {
		tagID := first(r.text("tagId"), r.id())
		name := first(r.text("name"), names[tagID])
		trip := c.trips[r.foreign("tripId", "TRIP")]
		if trip == nil || name == "" {
			c.p.block("trip-tags", "missing trip or tag")
			continue
		}
		addTag(trip, name)
		used[tagID] = true
		c.p.converted("trip-tags")
	}
	for _, r := range tags {
		name := r.text("name")
		if trip := c.trips[r.foreign("tripId", "TRIP")]; trip != nil && name != "" {
			addTag(trip, name)
			c.p.converted("tags")
		} else if used[r.id()] {
			c.p.converted("tags")
		} else {
			c.p.block("tags", "tag has no trip association")
		}
	}
	for _, trip := range c.trips {
		tags := trip["tags"].([]string)
		slices.Sort(tags)
		trip["tags"] = slices.Compact(tags)
	}
}

func addTag(trip row, tag string) {
	trip["tags"] = append(trip["tags"].([]string), tag)
}
