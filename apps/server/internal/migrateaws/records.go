package migrateaws

import (
	"fmt"
	"maps"
	"time"
)

func (c *conversion) expense(r record) error {
	trip, day, err := c.tripAndDay(r)
	if err != nil {
		return err
	}
	id := c.ids["expenses"][r.id()]
	category := r.text("category")
	if mapped := map[string]string{"1": "transport", "2": "food", "3": "lodging", "4": "activity", "5": "shopping", "99": "other"}[category]; mapped != "" {
		category = mapped
	}
	currency := r.text("currency", "amountCur")
	amount := r.text("amount", "amountVal")
	merchant := r.text("merchantName", "merchant", "description")
	if id == "" || category == "" || merchant == "" || currency == "" {
		return fmt.Errorf("missing expense ID, category, merchant or currency")
	}
	if _, err := exactAmount(amount); err != nil {
		return err
	}
	method := r.text("paymentMethod")
	if mapped := map[string]string{"1": "cash", "2": "card", "3": "transfer", "99": "other"}[method]; mapped != "" {
		method = mapped
	}
	var card row
	if id := r.text("scheduleId", "cardId"); id != "" {
		card = c.cards["schedules\x00"+id]
		if card == nil || card["trip_id"] != trip["id"] {
			return fmt.Errorf("missing expense schedule")
		}
	}
	author, err := c.audit(r, trip, auditFields()...)
	if err != nil {
		return err
	}
	location, _ := time.LoadLocation(trip["timezone"].(string))
	var date string
	if day != nil {
		date = day["travel_date"].(string)
	}
	spentAt, err := optionalTimestamp(r.text("spentAt", "spent_at"), location, date)
	if err != nil {
		return fmt.Errorf("invalid expense date")
	}
	if spentAt == nil {
		spentAt = timestamp(r.text("createdAt", "created_at"), trip["created_at"].(time.Time))
	}
	value := row{
		"id": id, "trip_id": trip["id"], "day_id": rowID(day), "card_id": rowID(card),
		"category": category, "merchant_name": merchant, "currency": currency, "amount": amount,
		"payment_method": first(method, "card"), "spent_at": spentAt,
		"notes": nullText(r.text("notes", "description")), "created_by": author, "receipt_media_id": nil,
	}
	c.expenses[r.id()] = value
	c.p.add("expenses", "expenses", value)
	return nil
}

func (c *conversion) checklist(r record) error {
	trip, _, err := c.tripAndDay(r)
	if err != nil {
		return err
	}
	id := c.ids["checklists"][r.id()]
	group := enum(r.text("groupName", "group", "category"), map[string]string{
		"1": "packing", "2": "todo", "3": "booking",
	}, "packing", "todo", "booking", "shopping")
	title := r.text("title", "item")
	if id == "" || group == "" || title == "" {
		return fmt.Errorf("missing checklist ID, group or title")
	}
	_, author, err := c.authors(r, trip)
	if err != nil {
		return err
	}
	order := 1000.0
	if raw := r.text("sortOrder", "sort_order", "order"); raw != "" {
		order, err = parsedOrder(raw)
		if err != nil {
			return err
		}
	}
	c.p.add("checklists", "checklists", row{
		"id": id, "trip_id": trip["id"], "group_name": group, "title": title,
		"is_checked": r.flag("isChecked", "checked"), "sort_order": order, "updated_by": author,
		"updated_at": timestamp(r.text("updatedAt", "updated_at"), timestamp(r.text("createdAt", "created_at"), trip["created_at"].(time.Time))),
	})
	return nil
}

func (c *conversion) template(r record) error {
	id, title := c.ids["templates"][r.id()], r.text("name", "title")
	source := c.trips[r.text("sourceTripId")]
	if id == "" || title == "" || source == nil {
		return fmt.Errorf("template needs a source trip with dates")
	}
	author, editor, err := c.authors(r, source)
	if err != nil {
		return err
	}
	draft := maps.Clone(source)
	draft["id"], draft["title"], draft["status"], draft["cover_media_id"] = id, title, "planning", nil
	draft["tags"], draft["live_share_on"] = []string{"template"}, false
	draft["created_by"], draft["updated_by"] = author, editor
	draft["created_at"] = timestamp(r.text("createdAt"), source["created_at"].(time.Time))
	draft["updated_at"] = timestamp(r.text("updatedAt"), draft["created_at"].(time.Time))
	c.p.add("templates", "trips", draft)

	dayIDs := make(map[any]string)
	for _, day := range c.p.rows["trip_days"] {
		if day["trip_id"] != source["id"] {
			continue
		}
		value := maps.Clone(day)
		newID := mappedID("template-days", id+"\x00"+day["id"].(string), draft["created_at"].(time.Time))
		dayIDs[day["id"]] = newID
		value["id"], value["trip_id"] = newID, id
		c.p.rows["trip_days"] = append(c.p.rows["trip_days"], value)
	}
	for _, card := range c.p.rows["plan_cards"] {
		if card["trip_id"] != source["id"] {
			continue
		}
		value := maps.Clone(card)
		value["id"] = mappedID("template-cards", id+"\x00"+card["id"].(string), draft["created_at"].(time.Time))
		value["trip_id"], value["day_id"] = id, nullText(dayIDs[card["day_id"]])
		value["created_by"], value["updated_by"] = author, editor
		value["created_at"], value["updated_at"] = draft["created_at"], draft["updated_at"]
		c.p.rows["plan_cards"] = append(c.p.rows["plan_cards"], value)
	}
	return nil
}
