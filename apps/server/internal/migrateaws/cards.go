package migrateaws

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

func cardCategory(r record) string {
	switch r.text("category") {
	case "1", "transport", "transit":
		return "transit"
	case "2", "meal", "dining":
		return "dining"
	case "7", "accommodation", "lodging":
		return "lodging"
	default:
		return "schedule"
	}
}

func (c *conversion) card(table string, r record) error {
	trip, day, err := c.tripAndDay(r)
	if err != nil {
		return err
	}
	category := cardCategory(r)
	status := "planned"
	title := r.text("title", "activity", "placeName")
	switch table {
	case "meals":
		category = "dining"
		// A legacy meal can have a slot without a restaurant name.
		title = first(r.text("restaurantName", "restaurant", "title"), mealSlot(r))
	case "accommodations":
		category = "lodging"
		title = r.text("name", "title")
	case "favorite-places":
		category, status, day = "visit_candidate", "candidate", nil
		title = r.text("name", "title", "placeName")
	}
	if r.flag("isCompleted", "is_completed") {
		status = "completed"
	}
	return c.createCard(table, r, trip, day, category, status, title)
}

func (c *conversion) createCard(table string, r record, trip, day row, category, status, title string) error {
	id := c.ids[table][r.id()]
	if id == "" || title == "" {
		return fmt.Errorf("missing card ID or title")
	}
	if day == nil && (category == "lodging" || category == "transit") {
		return fmt.Errorf("category requires a day")
	}
	author, editor, err := c.authors(r, trip)
	if err != nil {
		return err
	}
	zone := first(r.text("timezone"), trip["timezone"].(string))
	location, err := time.LoadLocation(zone)
	if err != nil {
		return fmt.Errorf("invalid card timezone")
	}
	var date string
	if day != nil {
		date = day["travel_date"].(string)
	}
	start, err := optionalTimestamp(r.text("startTime", "start_at", "time", "reservedAt"), location, date)
	if err != nil {
		return fmt.Errorf("invalid card start time")
	}
	end, err := optionalTimestamp(r.text("endTime", "end_at"), location, date)
	if err != nil {
		return fmt.Errorf("invalid card end time")
	}
	geom, err := geo(r)
	if err != nil {
		return err
	}
	details, err := cardDetails(r, category)
	if err != nil {
		return err
	}
	amount := r.text("costAmount", "costVal", "cost", "actualCost", "plannedCost")
	currency := r.text("costCurrency", "costCur", "currency")
	if amount != "" {
		if _, err := exactAmount(amount); err != nil {
			return err
		}
	}
	sortOrder := 1000.0
	if order := r.text("order", "sortOrder", "sort_order"); order != "" {
		sortOrder, err = parsedOrder(order)
		if err != nil {
			return err
		}
	}
	providerID := r.text("googlePlaceId", "google_place_id", "externalPlaceId")
	provider := r.text("externalProvider")
	if provider == "" && providerID != "" {
		provider = "google"
	}
	created := timestamp(r.text("createdAt", "created_at"), trip["created_at"].(time.Time))
	value := row{
		"id": id, "trip_id": trip["id"], "day_id": rowID(day), "category": category, "status": status,
		"title": title, "start_at": start, "end_at": end, "timezone": zone, "sort_order": sortOrder,
		"place_name": nullText(r.text("placeName", "restaurantName", "restaurant", "name", "vendor")),
		"address":    nullText(r.text("address")), "geom": geom,
		"external_provider": nullText(provider), "external_place_id": nullText(providerID),
		"cost_amount": nullText(amount), "cost_currency": nullText(currency),
		"booking_ref": nullText(r.text("confirmNumber", "confirmation_number", "bookingRef", "reservationId")),
		"notes":       nullText(r.text("notes", "memo", "review", "transportDetail")),
		"details":     detailJSON(details), "created_at": created,
		"updated_at": timestamp(r.text("updatedAt", "updated_at"), created),
		"created_by": author, "updated_by": editor,
	}
	if value["place_name"] == nil {
		value["place_name"] = nullText(r.text("location"))
	}
	c.cards[table+"\x00"+r.id()] = value
	c.p.add(table, "plan_cards", value)
	return nil
}

func cardDetails(r record, category string) (map[string]any, error) {
	out := make(map[string]any)
	switch category {
	case "transit":
		putText(out, "mode", enum(r.text("mode", "transport"), map[string]string{
			"1": "walk", "2": "bus", "3": "rail", "4": "subway", "5": "taxi", "6": "flight", "7": "car", "8": "ferry",
		}, "walk", "bus", "rail", "shinkansen", "subway", "taxi", "flight", "car", "ferry"))
		putText(out, "train_or_flight_no", r.text("train_or_flight_no", "trainOrFlightNo"))
	case "dining":
		putText(out, "meal_slot", mealSlot(r))
		putText(out, "signature_menu", r.text("menu", "signature_menu"))
		putText(out, "reservation_url", r.text("reservationUrl", "reservation_url"))
		if rating := r.text("rating"); rating != "" {
			f, err := parsedOrder(rating)
			if err != nil {
				return nil, fmt.Errorf("invalid dining rating")
			}
			out["tablelog_or_naver_rating"] = f
		}
	case "lodging":
		putText(out, "hotel_type", enum(r.text("type", "hotelType", "hotel_type"), nil, "hotel", "ryokan", "pension", "airbnb"))
		putText(out, "check_in_time", r.text("checkInTime", "checkIn", "check_in_time"))
		putText(out, "check_out_time", r.text("checkOutTime", "checkOut", "check_out_time"))
		putText(out, "room_type", r.text("roomType", "room_type"))
		putText(out, "onsen_hours", r.text("onsenHours", "onsen_hours"))
		putText(out, "phone", r.text("phone"))
		putText(out, "meal_plan", enum(r.text("mealPlan", "meal_plan"), nil, "breakfast", "half_board", "none"))
		putText(out, "pin_or_access_code", r.text("pinOrAccessCode", "pin_or_access_code"))
		if nights := r.text("nights"); nights != "" {
			n, err := strconv.Atoi(nights)
			if err != nil || n < 1 {
				return nil, fmt.Errorf("invalid lodging nights")
			}
			out["nights"] = n
		}
	case "visit_candidate":
		putText(out, "reason_memo", r.text("memo", "notes"))
		putText(out, "source_url", r.text("sourceUrl", "source_url"))
	case "schedule":
		putText(out, "activity_type", r.text("activityType", "activity"))
	}
	return out, nil
}

func mealSlot(r record) string {
	return enum(r.text("mealType", "meal_slot"), map[string]string{
		"1": "breakfast", "2": "lunch", "3": "dinner",
	}, "breakfast", "lunch", "dinner", "cafe")
}

func parsedOrder(value string) (float64, error) {
	if !amountPattern.MatchString(value) {
		return 0, fmt.Errorf("invalid numeric value")
	}
	number, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid numeric value")
	}
	return number, nil
}

func (c *conversion) reservation(r record) error {
	trip, day, err := c.tripAndDay(r)
	if err != nil {
		return err
	}
	if day == nil && r.text("reservedAt") != "" {
		t, err := time.Parse(time.RFC3339Nano, r.text("reservedAt"))
		if err == nil {
			zone, _ := time.LoadLocation(trip["timezone"].(string))
			for _, d := range c.days {
				if d["trip_id"] == trip["id"] && d["travel_date"] == t.In(zone).Format(time.DateOnly) {
					if day != nil {
						return fmt.Errorf("reservation date matches multiple days")
					}
					day = d
				}
			}
		}
	}
	vendor := r.text("vendor", "placeName", "title")
	booking := r.text("confirmNumber", "bookingRef", "confirmation_number")
	var matching row
	if vendor != "" && day != nil {
		for _, candidate := range c.cards {
			name, _ := candidate["place_name"].(string)
			if rowID(day) != candidate["day_id"] ||
				(!strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(vendor)) &&
					!strings.EqualFold(strings.TrimSpace(candidate["title"].(string)), strings.TrimSpace(vendor))) {
				continue
			}
			if matching != nil {
				return fmt.Errorf("reservation matches multiple cards")
			}
			matching = candidate
		}
	}
	if matching != nil {
		if matching["booking_ref"] != nil && booking != "" && matching["booking_ref"] != booking {
			return fmt.Errorf("conflicting booking references")
		}
		if booking != "" {
			matching["booking_ref"] = booking
		}
		matching["notes"] = appendNote(matching["notes"], r.text("notes"))
		c.p.reservationCards[r.id()] = matching["id"].(string)
		c.p.converted("reservations")
		return nil
	}
	category := "etc"
	switch r.text("type") {
	case "1", "5", "flight", "transport":
		category = "transit"
	case "2", "hotel", "lodging":
		category = "lodging"
	}
	if err := c.createCard("reservations", r, trip, day, category, "confirmed", first(r.text("title"), vendor, booking)); err != nil {
		return err
	}
	c.p.reservationCards[r.id()] = c.ids["reservations"][r.id()]
	return nil
}

func (c *conversion) note(r record) error {
	content := r.text("content", "text", "notes")
	if content == "" {
		return fmt.Errorf("missing note content")
	}
	if schedule := r.text("scheduleId", "schedule_id"); schedule != "" {
		card := c.cards["schedules\x00"+schedule]
		if card == nil {
			return fmt.Errorf("missing note schedule")
		}
		card["notes"] = appendNote(card["notes"], content)
	} else {
		_, day, err := c.tripAndDay(r)
		if err != nil || day == nil {
			return fmt.Errorf("missing note day")
		}
		day["daily_note"] = appendNote(day["daily_note"], content)
	}
	c.p.converted("notes")
	return nil
}
