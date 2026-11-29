package migrateaws

import (
	"bytes"
	"context"
	"net"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/jackc/pgx/v5"
)

// Use fresh, loopback-bound DynamoDB Local and MinIO instances and a fresh PostgreSQL
// database with all server migrations applied. Endpoints and credentials use the CLI environment.
func TestMigrationIntegration(t *testing.T) {
	if os.Getenv("JOURNEY_MIGRATE_INTEGRATION") != "1" {
		t.Skip("set JOURNEY_MIGRATE_INTEGRATION=1 to run the local service test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	env := environment(os.Getenv)
	for _, name := range []string{"JOURNEY_MIGRATE_AWS_DYNAMODB_ENDPOINT", "JOURNEY_MIGRATE_AWS_S3_ENDPOINT",
		"JOURNEY_MIGRATE_R2_ENDPOINT", "JOURNEY_MIGRATE_DATABASE_URL"} {
		u, err := url.Parse(env(name))
		if err != nil || !net.ParseIP(u.Hostname()).IsLoopback() {
			t.Fatalf("%s must be a loopback URL", name)
		}
	}
	cfgAWS, err := env.cloud("AWS", "ap-northeast-1")
	if err != nil {
		t.Fatal(err)
	}
	ddb := dynamodb.NewFromConfig(cfgAWS, func(o *dynamodb.Options) {
		o.BaseEndpoint = aws.String(env("JOURNEY_MIGRATE_AWS_DYNAMODB_ENDPOINT"))
	})
	source, err := makeS3(cfgAWS, env("JOURNEY_MIGRATE_AWS_S3_ENDPOINT"))
	if err != nil {
		t.Fatal(err)
	}
	dest, err := destination(env)
	if err != nil {
		t.Fatal(err)
	}
	dbConfig, err := pgx.ParseConfig(env("JOURNEY_MIGRATE_DATABASE_URL"))
	if err != nil || !net.ParseIP(dbConfig.Host).IsLoopback() {
		t.Fatal("PostgreSQL must resolve to a loopback connection configuration")
	}
	for _, fallback := range dbConfig.Fallbacks {
		if !net.ParseIP(fallback.Host).IsLoopback() {
			t.Fatal("PostgreSQL fallback must be a loopback address")
		}
	}
	db, err := pgx.ConnectConfig(ctx, dbConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close(context.WithoutCancel(ctx)) }()
	requireFreshServices(t, ctx, ddb, source, dest, db)
	seedIntegrationFixture(t, ctx, ddb, source, dest, db)

	run := func(command, expected string) {
		t.Helper()
		var out, stderr bytes.Buffer
		err := Run(ctx, []string{command, "--source", "aws", "--user-map", "legacy-owner=fixture-sub"}, env, &out, &stderr)
		if expected != "" {
			if err == nil || !strings.Contains(err.Error()+"\n"+stderr.String(), expected) {
				t.Fatalf("%s: %v\n%s\n%s, want error with %q", command, err, out.String(), stderr.String(), expected)
			}
			return
		}
		if err != nil {
			t.Fatalf("%s: %v\n%s\n%s", command, err, out.String(), stderr.String())
		}
		t.Logf("%s", strings.TrimSpace(out.String()))
		if command == "plan" {
			for _, want := range []string{"excluded empty-duplicate-day: 1", "excluded missing-day: 2", "receipt-links: 1",
				`days "empty-day"`, `schedules "missing-schedule"`, `meals "missing-meal"`} {
				if !strings.Contains(out.String(), want) {
					t.Errorf("plan missing %q", want)
				}
			}
		}
		if command == "migrate" || command == "verify" {
			if want := "rows=25 objects=6 mismatches=0 source_items=23 migrated_items=19 excluded_items=3 backup_only_items=1 receipt_links=1"; !strings.Contains(out.String(), want) {
				t.Errorf("%s missing %q", command, want)
			}
		}
	}
	run("plan", "")
	run("migrate", "snapshot must match")
	if got := integrationCounts(t, ctx, db); got != [7]int{} {
		t.Fatalf("rows written before backup: %v", got)
	}
	run("backup", "")
	run("migrate", "")
	run("verify", "")
	before := integrationCounts(t, ctx, db)
	run("migrate", "")
	run("verify", "")
	if after := integrationCounts(t, ctx, db); after != before || after != [7]int{2, 2, 10, 4, 2, 1, 4} {
		t.Fatalf("unexpected first or second migration counts: %v -> %v", before, after)
	}
	requireIntegrationValue(t, ctx, db, "SELECT string_agg(currency || ':' || amount::text, ',' ORDER BY currency) FROM expenses", "JPY:1500.50,KRW:2500.20")
	requireIntegrationValue(t, ctx, db, "SELECT count(*)::text FROM plan_cards WHERE booking_ref='Fixture Ref'", "2")
	requireIntegrationValue(t, ctx, db, "SELECT count(*)::text FROM plan_cards WHERE geom IS NOT NULL", "4")
	requireIntegrationValue(t, ctx, db, "SELECT count(*)::text FROM expenses WHERE receipt_media_id IS NOT NULL AND notes LIKE '%Receipt OCR%'", "1")
	requireIntegrationValue(t, ctx, db, "SELECT count(*)::text FROM trips WHERE 'Fixture tag'=ANY(tags) OR 'template'=ANY(tags)", "2")
	requireIntegrationValue(t, ctx, db, "SELECT count(*)::text FROM trip_days WHERE daily_note LIKE '%Extra day note%' AND day_number = 1", "2")
	requireIntegrationValue(t, ctx, db, "SELECT count(*)::text FROM plan_cards WHERE notes LIKE '%Extra schedule note%'", "2")
	requireIntegrationValue(t, ctx, db, "SELECT count(*)::text FROM outbox_jobs WHERE status='queued'", "4")

	var key string
	if err := db.QueryRow(ctx, "SELECT m.r2_original_key FROM expenses e JOIN media_items m ON m.id=e.receipt_media_id WHERE e.currency='KRW' AND m.media_type='photo'").Scan(&key); err != nil {
		t.Fatal(err)
	}
	putIntegrationObject(t, ctx, dest, mediaBucket, key, "image/jpeg", bytes.Repeat([]byte("X"), len(fixturePhoto)))
	run("verify", "S3/R2 size or SHA-256: 1")
	putIntegrationObject(t, ctx, dest, mediaBucket, key, "image/jpeg", []byte(fixturePhoto))

	if _, err := db.Exec(ctx, "UPDATE expenses SET receipt_media_id=NULL WHERE currency='KRW'"); err != nil {
		t.Fatal(err)
	}
	run("verify", "expense receipt link: 1")
	if _, err := db.Exec(ctx, "UPDATE expenses SET amount=amount+0.01 WHERE currency='JPY'"); err != nil {
		t.Fatal(err)
	}
	run("verify", "expense trip/currency total: 1")
	run("migrate", "")
	run("verify", "")
}

func requireFreshServices(t *testing.T, ctx context.Context, ddb *dynamodb.Client, source, dest *s3.Client, db *pgx.Conn) {
	t.Helper()
	tables, err := ddb.ListTables(ctx, &dynamodb.ListTablesInput{})
	if err != nil {
		t.Fatal(err)
	}
	if len(tables.TableNames) != 0 {
		t.Fatal("DynamoDB Local must have no tables")
	}
	for _, store := range []*s3.Client{source, dest} {
		buckets, err := store.ListBuckets(ctx, &s3.ListBucketsInput{})
		if err != nil {
			t.Fatal(err)
		}
		if len(buckets.Buckets) != 0 {
			t.Fatal("both MinIO instances must have no buckets")
		}
	}
	requireIntegrationValue(t, ctx, db, "SELECT count(*)::text FROM users", "0")
	if got := integrationCounts(t, ctx, db); got != [7]int{} {
		t.Fatalf("database must have no migration rows: %v", got)
	}
}

func integrationCounts(t *testing.T, ctx context.Context, db *pgx.Conn) [7]int {
	t.Helper()
	var out [7]int
	if err := db.QueryRow(ctx, `SELECT (SELECT count(*) FROM trips), (SELECT count(*) FROM trip_days),
		(SELECT count(*) FROM plan_cards), (SELECT count(*) FROM media_items), (SELECT count(*) FROM expenses),
		(SELECT count(*) FROM checklists), (SELECT count(*) FROM outbox_jobs)`).Scan(&out[0], &out[1], &out[2], &out[3], &out[4], &out[5], &out[6]); err != nil {
		t.Fatal(err)
	}
	return out
}

func requireIntegrationValue(t *testing.T, ctx context.Context, db *pgx.Conn, query, want string) {
	t.Helper()
	var got string
	if err := db.QueryRow(ctx, query).Scan(&got); err != nil || got != want {
		t.Fatalf("query %q returned %q, %v, want %q", query, got, err, want)
	}
}

const fixturePhoto = "fixture-image-content"

func putIntegrationObject(t *testing.T, ctx context.Context, store *s3.Client, bucket, key, contentType string, data []byte) {
	t.Helper()
	if _, err := store.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucket), Key: aws.String(key), ContentType: aws.String(contentType), Body: bytes.NewReader(data),
	}); err != nil {
		t.Fatal(err)
	}
}

func seedIntegrationFixture(t *testing.T, ctx context.Context, ddb *dynamodb.Client, source, dest *s3.Client, db *pgx.Conn) {
	t.Helper()
	fixture := integrationFixture()
	for _, table := range keys(targets) {
		name := aws.String(resourcePrefix + table)
		_, err := ddb.CreateTable(ctx, &dynamodb.CreateTableInput{
			TableName: name, BillingMode: types.BillingModePayPerRequest,
			KeySchema: []types.KeySchemaElement{
				{AttributeName: aws.String("PK"), KeyType: types.KeyTypeHash},
				{AttributeName: aws.String("SK"), KeyType: types.KeyTypeRange},
			},
			AttributeDefinitions: []types.AttributeDefinition{
				{AttributeName: aws.String("PK"), AttributeType: types.ScalarAttributeTypeS},
				{AttributeName: aws.String("SK"), AttributeType: types.ScalarAttributeTypeS},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range fixture[table] {
			value, err := attributevalue.MarshalMap(item)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ddb.PutItem(ctx, &dynamodb.PutItemInput{TableName: name, Item: value}); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, pair := range []struct {
		store  *s3.Client
		bucket string
	}{{source, mediaBucket}, {source, legacyBucket}, {dest, mediaBucket}} {
		if _, err := pair.store.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(pair.bucket)}); err != nil {
			t.Fatal(err)
		}
	}
	putIntegrationObject(t, ctx, source, mediaBucket, "photos/receipt.jpg", "image/jpeg", []byte(fixturePhoto))
	putIntegrationObject(t, ctx, source, mediaBucket, "photos/large.jpg", "image/jpeg", bytes.Repeat([]byte{42}, 17*1024*1024))
	putIntegrationObject(t, ctx, source, mediaBucket, "receipts/voucher.pdf", "application/pdf", []byte("fixture receipt"))
	putIntegrationObject(t, ctx, source, mediaBucket, "reservations/attachment.pdf", "application/pdf", []byte("fixture reservation"))
	putIntegrationObject(t, ctx, source, mediaBucket, "orphans/unlisted.jpg", "image/jpeg", []byte("fixture orphan"))
	putIntegrationObject(t, ctx, source, legacyBucket, "snapshot.bin", "application/octet-stream", []byte("fixture backup"))
	if _, err := db.Exec(ctx, "INSERT INTO users (sub,username,display_name) VALUES ('fixture-sub','seon','Fixture')"); err != nil {
		t.Fatal(err)
	}
}

func integrationFixture() map[string][]record {
	item := func(pk, sk string, fields record) record {
		fields["PK"], fields["SK"] = pk, sk
		return fields
	}
	const created, date = "2025-01-02T03:04:05Z", "2025-01-03"
	return map[string][]record{
		"trips": {item("USER#legacy-owner", "TRIP#trip", record{
			"title": "Fixture Trip", "startDate": date, "endDate": "2025-01-04", "status": 1,
			"createdAt": created, "budgetAmount": 3000, "budgetCurrency": "JPY",
		})},
		"days": {
			item("TRIP#trip", "DAY#day", record{"date": date, "dayNumber": 1, "title": "Day", "dailySummary": "Day summary", "region": "Town"}),
			item("TRIP#trip", "DAY#empty-day", record{"date": date, "dayNumber": 2, "accommodationCost": 0}),
		},
		"schedules": {
			item("DAY#day", "SCHEDULE#schedule", record{
				"title": "Fixture Railway", "placeName": "Railway", "category": 1, "transport": 3,
				"latitude": 35.5, "longitude": 139.5, "startTime": "09:30", "notes": "Schedule note", "createdAt": created,
			}),
			item("DAY#missing", "SCHEDULE#missing-schedule", record{"title": "Old schedule"}),
		},
		"meals": {
			item("DAY#day", "MEAL#dinner", record{"restaurantName": "Fixture Dinner", "mealType": 3, "menu": "Noodles", "rating": 4}),
			item("DAY#missing", "MEAL#missing-meal", record{"restaurantName": "Old restaurant"}),
		},
		"accommodations": {item("DAY#day", "ACCOMMODATION#hotel", record{
			"name": "Fixture Hotel", "checkIn": "15:00", "checkOut": "10:00", "roomType": "Double", "onsenHours": "07:00", "type": "hotel",
		})},
		"favorite-places": {item("USER#legacy-owner", "FAVORITE#museum", record{
			"tripId": "trip", "name": "Museum", "lat": 35.4, "lng": 139.1, "memo": "Visit",
		})},
		"reservations": {
			item("TRIP#trip", "RESERVATION#merged", record{
				"dayId": "day", "vendor": "Fixture Dinner", "confirmNumber": "Fixture Ref", "attachmentS3Key": "reservations/attachment.pdf",
			}),
			item("TRIP#trip", "RESERVATION#standalone", record{"vendor": "Independent booking", "type": 3}),
		},
		"notes": {
			item("TRIP#trip", "NOTE#card", record{"scheduleId": "schedule", "content": "Extra schedule note"}),
			item("TRIP#trip", "NOTE#day", record{"dayId": "day", "content": "Extra day note"}),
		},
		"media": {
			item("TRIP#trip", "MEDIA#photo", record{
				"dayId": "day", "scheduleId": "expense-krw", "mediaType": "photo", "s3Key": "photos/receipt.jpg", "createdAt": created,
			}),
			item("TRIP#trip", "MEDIA#large", record{"mediaType": "photo", "s3Key": "photos/large.jpg", "createdAt": created}),
		},
		"expenses": {
			item("TRIP#trip", "EXPENSE#expense-jpy", record{
				"dayId": "day", "scheduleId": "schedule", "amount": "1500.50", "currency": "JPY", "merchantName": "Rail",
				"category": 1, "paymentMethod": 2, "createdAt": created,
			}),
			item("TRIP#trip", "EXPENSE#expense-krw", record{
				"dayId": "day", "amount": "2500.20", "currency": "KRW", "description": "Dinner", "category": "food", "paymentMethod": "cash",
			}),
		},
		"receipts":      {item("EXPENSE#expense-jpy", "RECEIPT#receipt", record{"s3Key": "receipts/voucher.pdf", "ocrText": "Receipt OCR"})},
		"checklists":    {item("TRIP#trip", "CHECKLIST#check", record{"item": "Passport", "category": 1, "isChecked": true})},
		"tags":          {item("USER#legacy-owner", "TAG#tag", record{"name": "Fixture tag"})},
		"trip-tags":     {item("TRIP#trip", "TAG#tag", record{"tagId": "tag"})},
		"templates":     {item("USER#legacy-owner", "TEMPLATE#template", record{"name": "Fixture Template", "sourceTripId": "trip"})},
		"companions-v2": {item("TRIP#trip", "COMPANION#legacy", record{"memberId": "fixture-member"})},
	}
}
