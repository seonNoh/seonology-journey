package migrateaws

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
)

const (
	tripTimezone = "Asia/Tokyo"
	mediaBucket  = resourcePrefix + "media"
	legacyBucket = resourcePrefix + "backup"
)

var amountPattern = regexp.MustCompile(`^[+-]?([0-9]+(\.[0-9]*)?|\.[0-9]+)([eE][+-]?[0-9]{1,3})?$`)

type row map[string]any

type tableCount struct {
	target                                   string
	input, output, excluded, backup, blocked int
}

type exclusion struct {
	rule, table, id string
}

type plan struct {
	rows             map[string][]row
	counts           map[string]tableCount
	issues           map[string]int
	exclusions       []exclusion
	receiptLinks     int
	objects          []objectCopy
	objectCount      int
	reservationCards map[string]string
}

func newPlan() *plan {
	return &plan{
		rows:             make(map[string][]row),
		counts:           make(map[string]tableCount),
		issues:           make(map[string]int),
		reservationCards: make(map[string]string),
	}
}

func (p *plan) issue(table, reason string) {
	p.issues[table+": "+reason]++
}

func (p *plan) add(table, target string, value row) {
	p.rows[target] = append(p.rows[target], value)
	p.converted(table)
}

func (p *plan) converted(table string) {
	c := p.counts[table]
	c.output++
	p.counts[table] = c
}

func (p *plan) block(table, reason string) {
	c := p.counts[table]
	c.blocked++
	p.counts[table] = c
	p.issue(table, reason)
}

func (p *plan) exclude(rule, table string, r record) {
	id := r.id()
	if id == "" {
		p.block(table, "excluded item has no legacy ID")
		return
	}
	p.exclusions = append(p.exclusions, exclusion{rule: rule, table: table, id: id})
	c := p.counts[table]
	c.excluded++
	p.counts[table] = c
}

func (r record) text(fields ...string) string {
	for _, field := range fields {
		switch v := r[field].(type) {
		case string:
			if v != "" {
				return v
			}
		case attributevalue.Number:
			return string(v)
		}
	}
	return ""
}

func (r record) flag(fields ...string) bool {
	for _, field := range fields {
		if value, ok := r[field].(bool); ok {
			return value
		}
	}
	return false
}

func (r record) id() string {
	return first(r.text("id"), keyID(r.text("SK")), r.text("AccommodationId", "tagId"))
}

func keyID(key string) string {
	_, id, ok := strings.Cut(key, "#")
	if ok {
		return id
	}
	return ""
}

func (r record) foreign(field, prefix string) string {
	pk := r.text("PK")
	if strings.HasPrefix(pk, prefix+"#") {
		return first(r.text(field), keyID(pk))
	}
	return r.text(field)
}

func (r record) dayID() string {
	return first(r.text("dayId", "day_id"), r.foreign("dayId", "DAY"))
}

func (r record) created() time.Time {
	t, _ := time.Parse(time.RFC3339Nano, r.text("createdAt", "created_at"))
	return t
}

func mappedID(table, old string, created time.Time) string {
	if id, err := domain.ParseID(old); err == nil {
		return id.String()
	}
	sum := sha256.Sum256([]byte("seonology-journey/migrate/aws\x00" + table + "\x00" + old))
	var id domain.ID
	copy(id[:], sum[:])
	var timestamp [8]byte
	binary.BigEndian.PutUint64(timestamp[:], uint64(max(0, created.UnixMilli())))
	copy(id[:6], timestamp[2:])
	id[6] = id[6]&0x0f | 0x70
	id[8] = id[8]&0x3f | 0x80
	return id.String()
}

func exactAmount(s string) (*big.Rat, error) {
	if !amountPattern.MatchString(s) {
		return nil, fmt.Errorf("invalid decimal amount")
	}
	v, ok := new(big.Rat).SetString(s)
	if !ok || new(big.Rat).Abs(v).Cmp(big.NewRat(10000000000, 1)) >= 0 ||
		!new(big.Rat).Mul(v, big.NewRat(100, 1)).IsInt() {
		return nil, fmt.Errorf("amount does not fit numeric(12,2)")
	}
	return v, nil
}

func first(values ...string) string {
	for _, s := range values {
		if s != "" {
			return s
		}
	}
	return ""
}

func nullText(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func textList(value any) []string {
	switch v := value.(type) {
	case []string:
		return slicesClone(v)
	case []any:
		out := make([]string, 0, len(v))
		for _, val := range v {
			if s, ok := val.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return []string{}
	}
}

func slicesClone(v []string) []string {
	return append([]string{}, v...)
}

func putText(dst map[string]any, name, value string) {
	if value != "" {
		dst[name] = value
	}
}

func appendNote(value any, addition string) any {
	if addition == "" {
		return value
	}
	if s, ok := value.(string); ok && s != "" {
		return s + "\n\n" + addition
	}
	return addition
}

func detailJSON(details map[string]any) string {
	data, _ := json.Marshal(details)
	return string(data)
}

func timestamp(value string, fallback time.Time) time.Time {
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return t
	}
	if !fallback.IsZero() {
		return fallback
	}
	return time.Unix(0, 0).UTC()
}

func optionalTimestamp(value string, loc *time.Location, date string) (any, error) {
	if value == "" {
		return nil, nil
	}
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return t, nil
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, date+" "+value, loc); err == nil {
			return t, nil
		}
	}
	return nil, fmt.Errorf("invalid timestamp")
}

func geo(r record) (any, error) {
	lat, lng := r.text("latitude", "lat"), r.text("longitude", "lng")
	if lat == "" && lng == "" {
		return nil, nil
	}
	y, ey := strconv.ParseFloat(lat, 64)
	x, ex := strconv.ParseFloat(lng, 64)
	if ey != nil || ex != nil || math.IsNaN(x) || math.IsNaN(y) || math.Abs(y) > 90 || math.Abs(x) > 180 {
		return nil, fmt.Errorf("invalid coordinates")
	}
	if x == 0 && y == 0 {
		// Legacy records serialize an unset point as zero coordinates.
		return nil, nil
	}
	return fmt.Sprintf("SRID=4326;POINT(%s %s)", lng, lat), nil
}
