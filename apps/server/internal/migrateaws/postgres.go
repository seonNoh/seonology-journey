package migrateaws

import (
	"context"
	"fmt"
	"math/big"
	"strings"

	"github.com/jackc/pgx/v5"
)

var tableOrder = []string{"trips", "trip_days", "plan_cards", "media_items", "expenses", "checklists", "outbox_jobs"}

type mismatchCounts map[string]int

func (m mismatchCounts) add(reason string) {
	m[reason]++
}

func (m mismatchCounts) total() int {
	var count int
	for _, n := range m {
		count += n
	}
	return count
}

func verifySourceCoverage(snap snapshot, p *plan, mismatches mismatchCounts) {
	exclusions := make(map[string]int)
	for _, item := range p.exclusions {
		exclusions[item.table]++
	}
	for table, items := range snap.tables {
		count := p.counts[table]
		backup := 0
		if targets[table] == "backup" {
			backup = len(items)
		}
		if unexplained := len(items) - count.output - exclusions[table] - backup; unexplained != 0 {
			mismatches[table+" source accounting"] += max(unexplained, -unexplained)
		}
	}
}

func checkUsers(ctx context.Context, tx pgx.Tx, p *plan) error {
	subs := make(map[string]bool)
	for _, rows := range p.rows {
		for _, row := range rows {
			for _, column := range []string{"created_by", "updated_by", "uploader_sub"} {
				if sub, ok := row[column].(string); ok {
					subs[sub] = true
				}
			}
		}
	}
	var missing int
	for _, sub := range keys(subs) {
		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM users WHERE sub = $1)", sub).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			missing++
		}
	}
	if missing != 0 {
		return fmt.Errorf("%d mapped subjects are absent from users", missing)
	}
	return nil
}

func upsertRows(ctx context.Context, tx pgx.Tx, p *plan) error {
	for _, table := range tableOrder {
		for i, row := range p.rows[table] {
			if err := upsert(ctx, tx, table, row); err != nil {
				return fmt.Errorf("%s row %d: %w", table, i+1, err)
			}
		}
	}
	return nil
}

func upsert(ctx context.Context, tx pgx.Tx, table string, value row) error {
	columns := keys(value)
	args := make([]any, 0, len(columns))
	params := make([]string, 0, len(columns))
	updates := make([]string, 0, len(columns)-1)
	for i, column := range columns {
		args = append(args, value[column])
		param := fmt.Sprintf("$%d", i+1)
		switch column {
		case "id", "trip_id", "day_id", "card_id", "cover_media_id", "receipt_media_id":
			param += "::text::uuid"
		case "cost_amount", "amount":
			param += "::text::numeric"
		case "start_date", "end_date", "travel_date":
			param += "::text::date"
		case "details", "exif_raw", "payload":
			param += "::text::jsonb"
		case "geom":
			param = "ST_GeogFromText(" + param + "::text)"
		}
		params = append(params, param)
		if column != "id" {
			updates = append(updates, column+" = EXCLUDED."+column)
		}
	}
	// The table and column names come from the migration's target schema.
	query := "INSERT INTO " + table + " (" + strings.Join(columns, ", ") + ") VALUES (" +
		strings.Join(params, ", ") + ") ON CONFLICT (id) DO UPDATE SET " + strings.Join(updates, ", ")
	_, err := tx.Exec(ctx, query, args...)
	return err
}

func verifyRows(ctx context.Context, tx pgx.Tx, p *plan, mismatches mismatchCounts) error {
	for _, table := range tableOrder {
		expected := make(map[string]bool)
		for _, value := range p.rows[table] {
			expected[value["id"].(string)] = true
		}
		// Only the fixed target table list is interpolated.
		result, err := tx.Query(ctx, "SELECT id::text FROM "+table)
		if err != nil {
			return err
		}
		actual, err := pgx.CollectRows(result, pgx.RowTo[string])
		if err != nil {
			return err
		}
		if len(actual) != len(expected) {
			mismatches.add(table + " row count")
		}
		for _, id := range actual {
			if !expected[id] {
				mismatches.add(table + " unexpected ID")
			}
			delete(expected, id)
		}
		mismatches[table+" missing ID"] += len(expected)
	}
	if err := verifyAmounts(ctx, tx, p.rows["expenses"], mismatches); err != nil {
		return err
	}
	if err := verifyReceiptLinks(ctx, tx, p.rows["expenses"], mismatches); err != nil {
		return err
	}
	return verifyMediaMetadata(ctx, tx, p.rows["media_items"], mismatches)
}

func verifyReceiptLinks(ctx context.Context, tx pgx.Tx, expenses []row, mismatches mismatchCounts) error {
	expected := make(map[string]string, len(expenses))
	for _, expense := range expenses {
		receipt, _ := expense["receipt_media_id"].(string)
		expected[expense["id"].(string)] = receipt
	}
	rows, err := tx.Query(ctx, "SELECT id::text, coalesce(receipt_media_id::text, '') FROM expenses")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, receipt string
		if err := rows.Scan(&id, &receipt); err != nil {
			return err
		}
		if want, ok := expected[id]; ok && receipt != want {
			mismatches.add("expense receipt link")
		}
	}
	return rows.Err()
}

func verifyAmounts(ctx context.Context, tx pgx.Tx, expenses []row, mismatches mismatchCounts) error {
	type group struct{ trip, currency string }
	expected := make(map[group]*big.Rat)
	for _, r := range expenses {
		k := group{r["trip_id"].(string), r["currency"].(string)}
		amount, err := exactAmount(r["amount"].(string))
		if err != nil {
			return err
		}
		if sum := expected[k]; sum != nil {
			sum.Add(sum, amount)
		} else {
			expected[k] = amount
		}
	}
	rows, err := tx.Query(ctx, "SELECT trip_id::text, currency, sum(amount)::text FROM expenses GROUP BY trip_id, currency")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var k group
		var amount string
		if err := rows.Scan(&k.trip, &k.currency, &amount); err != nil {
			return err
		}
		got, ok := new(big.Rat).SetString(amount)
		if want := expected[k]; !ok || want == nil || got.Cmp(want) != 0 {
			mismatches.add("expense trip/currency total")
		}
		delete(expected, k)
	}
	mismatches["expense trip/currency total missing"] += len(expected)
	return rows.Err()
}

func verifyMediaMetadata(ctx context.Context, tx pgx.Tx, items []row, mismatches mismatchCounts) error {
	expected := make(map[string]row)
	for _, item := range items {
		expected[item["id"].(string)] = item
	}
	rows, err := tx.Query(ctx, "SELECT id::text, r2_original_key, sha256_hex, byte_size FROM media_items")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, key, hash string
		var size int64
		if err := rows.Scan(&id, &key, &hash, &size); err != nil {
			return err
		}
		if r := expected[id]; r == nil || r["r2_original_key"] != key || r["sha256_hex"] != hash || r["byte_size"] != size {
			mismatches.add("media_items key, size or SHA-256")
		}
	}
	return rows.Err()
}
