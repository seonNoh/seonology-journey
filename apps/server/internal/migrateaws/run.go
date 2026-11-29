package migrateaws

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/jackc/pgx/v5"
)

const pgLock = "hashtextextended('journey-migrate-aws', 0)"

type settings struct {
	action string
	dump   string
	users  map[string]string
}

func parseArgs(args []string, stderr io.Writer) (settings, error) {
	var opts settings
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		opts.action, args = args[0], args[1:]
	}
	flags := flag.NewFlagSet("journey-migrate-aws", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		_, _ = fmt.Fprintln(stderr, "Usage: journey-migrate-aws [plan|backup|migrate|verify] --source aws|dump=<dir> [--user-map <old>=<new>] [--dry-run]")
		flags.PrintDefaults()
	}
	var source string
	var dryRun bool
	flags.StringVar(&source, "source", "aws", "DynamoDB and S3 source: aws or dump=<dir>")
	flags.BoolVar(&dryRun, "dry-run", false, "Print the read-only migration plan")
	flags.Func("user-map", "Legacy owner to an existing users.sub; repeat for each owner", func(value string) error {
		old, sub, ok := strings.Cut(value, "=")
		if !ok || strings.TrimSpace(old) == "" || strings.TrimSpace(sub) == "" {
			return fmt.Errorf("expected nonempty old and new subjects")
		}
		if opts.users == nil {
			opts.users = make(map[string]string)
		}
		if existing, duplicate := opts.users[old]; duplicate && existing != sub {
			return fmt.Errorf("conflicting mappings for a legacy owner")
		}
		opts.users[old] = sub
		return nil
	})
	if err := flags.Parse(args); err != nil {
		return opts, err
	}
	if flags.NArg() != 0 {
		return opts, fmt.Errorf("unexpected positional arguments")
	}
	switch opts.action {
	case "plan", "backup", "migrate", "verify":
	case "":
		if !dryRun {
			flags.Usage()
			return opts, fmt.Errorf("a command is required")
		}
	default:
		return opts, fmt.Errorf("unknown command")
	}
	if dryRun {
		opts.action = "plan"
	}
	if source != "aws" {
		opts.dump = strings.TrimPrefix(source, "dump=")
		if opts.dump == source || opts.dump == "" {
			return opts, fmt.Errorf("--source must be aws or dump=<dir>")
		}
	}
	if opts.users == nil && (opts.action == "migrate" || opts.action == "verify") {
		opts.users = make(map[string]string)
	}
	return opts, nil
}

type environment func(string) string

func (get environment) cloud(service, fallbackRegion string) (aws.Config, error) {
	prefix := "JOURNEY_MIGRATE_" + service + "_"
	id, secret := get(prefix+"ACCESS_KEY_ID"), get(prefix+"SECRET_ACCESS_KEY")
	if id == "" || secret == "" {
		return aws.Config{}, fmt.Errorf("%sACCESS_KEY_ID and %sSECRET_ACCESS_KEY are required", prefix, prefix)
	}
	return aws.Config{
		Region:                     first(get(prefix+"REGION"), fallbackRegion),
		Credentials:                credentials.NewStaticCredentialsProvider(id, secret, get(prefix+"SESSION_TOKEN")),
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	}, nil
}

func makeS3(config aws.Config, endpoint string) (*s3.Client, error) {
	if err := checkEndpoint(endpoint); err != nil {
		return nil, err
	}
	return s3.NewFromConfig(config, func(o *s3.Options) {
		if endpoint != "" {
			o.BaseEndpoint = aws.String(endpoint)
			o.UsePathStyle = true
		}
	}), nil
}

func checkEndpoint(endpoint string) error {
	if endpoint == "" {
		return nil
	}
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("invalid service endpoint")
	}
	return nil
}

// Run executes the CLI using the supplied process environment and output streams.
func Run(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) error {
	opts, err := parseArgs(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	env := environment(getenv)
	snap, err := readSource(ctx, opts, env)
	if err != nil {
		return fmt.Errorf("read DynamoDB source: %w", err)
	}
	if opts.action == "backup" {
		dest, err := destination(env)
		if err != nil {
			return err
		}
		if err := ensureBackup(ctx, dest, snap, true); err != nil {
			return err
		}
		var count int
		for _, rows := range snap.tables {
			count += len(rows)
		}
		_, err = fmt.Fprintf(stdout, "backup: tables=%d items=%d\n", len(snap.tables), count)
		return err
	}

	inventory, source, err := readInventory(ctx, opts, env)
	if err != nil {
		return fmt.Errorf("read S3 inventory: %w", err)
	}
	p := convert(snap, inventory, opts.users)
	if opts.action == "plan" {
		if err := printPlan(stdout, p); err != nil {
			return err
		}
	}
	if len(p.issues) > 0 {
		issues := mismatchCounts(p.issues)
		printMismatches(stderr, issues)
		return fmt.Errorf("conversion blocked: %d source conflicts", issues.total())
	}
	if opts.action == "plan" {
		return nil
	}
	result, err := applyOrVerify(ctx, opts, env, snap, source, p)
	if err != nil {
		return err
	}
	if result.total() != 0 {
		printMismatches(stderr, result)
		return fmt.Errorf("%s: mismatches=%d", opts.action, result.total())
	}
	var count tableCount
	for _, c := range p.counts {
		count.input += c.input
		count.output += c.output
		count.excluded += c.excluded
		count.backup += c.backup
	}
	_, err = fmt.Fprintf(stdout, "%s: rows=%d objects=%d mismatches=0 source_items=%d migrated_items=%d excluded_items=%d backup_only_items=%d receipt_links=%d\n",
		opts.action, plannedRows(p), len(p.objects), count.input, count.output, count.excluded, count.backup, p.receiptLinks)
	return err
}

func readSource(ctx context.Context, opts settings, env environment) (snapshot, error) {
	if opts.dump != "" {
		return readDump(opts.dump)
	}
	cfg, err := env.cloud("AWS", "ap-northeast-1")
	if err != nil {
		return snapshot{}, err
	}
	endpoint := env("JOURNEY_MIGRATE_AWS_DYNAMODB_ENDPOINT")
	if err := checkEndpoint(endpoint); err != nil {
		return snapshot{}, err
	}
	client := dynamodb.NewFromConfig(cfg, func(o *dynamodb.Options) {
		if endpoint != "" {
			o.BaseEndpoint = aws.String(endpoint)
		}
	})
	return readAWS(ctx, client)
}

func readInventory(ctx context.Context, opts settings, env environment) ([]object, *s3.Client, error) {
	if opts.action == "plan" && opts.dump != "" {
		objects, err := dumpObjects(opts.dump)
		return objects, nil, err
	}
	cfg, err := env.cloud("AWS", "ap-northeast-1")
	if err != nil {
		return nil, nil, err
	}
	source, err := makeS3(cfg, env("JOURNEY_MIGRATE_AWS_S3_ENDPOINT"))
	if err != nil {
		return nil, nil, err
	}
	if opts.dump != "" {
		objects, err := dumpObjects(opts.dump)
		if err != nil {
			return nil, nil, err
		}
		live, err := sourceObjects(ctx, source)
		if err != nil {
			return nil, nil, err
		}
		if !sameInventory(objects, live) {
			return nil, nil, fmt.Errorf("live S3 inventory differs from the dump")
		}
		return live, source, nil
	}
	objects, err := sourceObjects(ctx, source)
	return objects, source, err
}

func sameInventory(dump, live []object) bool {
	if len(dump) != len(live) {
		return false
	}
	byKey := make(map[string]object, len(live))
	for _, o := range live {
		byKey[objectID(o.Bucket, o.Key)] = o
	}
	for _, o := range dump {
		actual, ok := byKey[objectID(o.Bucket, o.Key)]
		if !ok || actual.Size != o.Size || (o.ETag != "" && strings.Trim(o.ETag, `"`) != strings.Trim(actual.ETag, `"`)) {
			return false
		}
		delete(byKey, objectID(o.Bucket, o.Key))
	}
	return len(byKey) == 0
}

func destination(env environment) (*s3.Client, error) {
	endpoint := env("JOURNEY_MIGRATE_R2_ENDPOINT")
	if endpoint == "" {
		return nil, fmt.Errorf("JOURNEY_MIGRATE_R2_ENDPOINT is required")
	}
	cfg, err := env.cloud("R2", "auto")
	if err != nil {
		return nil, err
	}
	return makeS3(cfg, endpoint)
}

func applyOrVerify(ctx context.Context, opts settings, env environment, snap snapshot, source *s3.Client, p *plan) (mismatchCounts, error) {
	dest, err := destination(env)
	if err != nil {
		return nil, err
	}
	dsn := env("JOURNEY_MIGRATE_DATABASE_URL")
	if dsn == "" {
		return nil, fmt.Errorf("JOURNEY_MIGRATE_DATABASE_URL is required")
	}
	databaseURL, err := url.Parse(dsn)
	if err != nil || (databaseURL.Scheme != "postgres" && databaseURL.Scheme != "postgresql") ||
		databaseURL.User == nil || databaseURL.User.Username() == "" || databaseURL.Host == "" {
		return nil, fmt.Errorf("invalid JOURNEY_MIGRATE_DATABASE_URL")
	}
	config, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("invalid JOURNEY_MIGRATE_DATABASE_URL")
	}
	config.User = databaseURL.User.Username()
	config.Password, _ = databaseURL.User.Password()
	conn, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("connect to PostgreSQL using JOURNEY_MIGRATE_DATABASE_URL: %w", err)
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	migrate := opts.action == "migrate"
	txOptions := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	lock := "SELECT pg_advisory_lock_shared(" + pgLock + ")"
	if migrate {
		txOptions = pgx.TxOptions{}
		lock = "SELECT pg_advisory_lock(" + pgLock + ")"
	}
	if _, err := conn.Exec(ctx, lock); err != nil {
		return nil, err
	}
	result := make(mismatchCounts)
	err = pgx.BeginTxFunc(ctx, conn, txOptions, func(tx pgx.Tx) error {
		if err := ensureBackup(ctx, dest, snap, false); err != nil {
			return fmt.Errorf("snapshot must match before %s: %w", opts.action, err)
		}
		verifySourceCoverage(snap, p, result)
		if migrate {
			if result.total() > 0 {
				return errRollbackMismatches
			}
			if err := checkUsers(ctx, tx, p); err != nil {
				return err
			}
			if err := copyMedia(ctx, source, dest, p); err != nil {
				return err
			}
			if err := upsertRows(ctx, tx, p); err != nil {
				return err
			}
		} else if err := checkObjectHashes(ctx, source, dest, p, result); err != nil {
			return err
		}
		if err := verifyObjectList(ctx, dest, p, result); err != nil {
			return err
		}
		if err := verifyRows(ctx, tx, p, result); err != nil {
			return err
		}
		if migrate && result.total() > 0 {
			return errRollbackMismatches
		}
		return nil
	})
	if errors.Is(err, errRollbackMismatches) {
		return result, nil
	}
	return result, err
}

var errRollbackMismatches = errors.New("roll back mismatched migration")

func printPlan(out io.Writer, p *plan) error {
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "source\ttarget\tinput\tconverted\texcluded\tbackup-only\tblocked")
	for _, table := range keys(p.counts) {
		c := p.counts[table]
		_, _ = fmt.Fprintf(w, "%s\t%s\t%d\t%d\t%d\t%d\t%d\n", table, c.target, c.input, c.output, c.excluded, c.backup, c.blocked)
	}
	_, _ = fmt.Fprintf(w, "objects\tR2\t%d\t%d\t0\t0\t%d\n", p.objectCount, len(p.objects), p.issues["S3: duplicate destination key"]+p.issues["S3: duplicate inventory key"]+p.issues["S3: duplicate source copy"])
	if err := w.Flush(); err != nil {
		return err
	}
	rules := make(map[string][]exclusion)
	for _, item := range p.exclusions {
		rules[item.rule] = append(rules[item.rule], item)
	}
	for _, rule := range keys(rules) {
		items := rules[rule]
		slices.SortFunc(items, func(a, b exclusion) int {
			return cmp.Or(cmp.Compare(a.table, b.table), cmp.Compare(a.id, b.id))
		})
		if _, err := fmt.Fprintf(out, "excluded %s: %d\n", rule, len(items)); err != nil {
			return err
		}
		for _, item := range items {
			if _, err := fmt.Fprintf(out, "  %s %q\n", item.table, item.id); err != nil {
				return err
			}
		}
	}
	_, err := fmt.Fprintf(out, "receipt-links: %d\n", p.receiptLinks)
	return err
}

func printMismatches(out io.Writer, result mismatchCounts) {
	for _, reason := range keys(result) {
		if n := result[reason]; n != 0 {
			_, _ = fmt.Fprintf(out, "%s: %d\n", reason, n)
		}
	}
}

func plannedRows(p *plan) int {
	var n int
	for _, rows := range p.rows {
		n += len(rows)
	}
	return n
}
