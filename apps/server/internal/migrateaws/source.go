package migrateaws

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const resourcePrefix = "seonology-journey-"

type record map[string]any

type snapshot struct {
	tables map[string][]record
	jsonl  map[string][]byte
}

func newSnapshot() snapshot {
	return snapshot{tables: make(map[string][]record), jsonl: make(map[string][]byte)}
}

func (s snapshot) addTable(table string, items []map[string]types.AttributeValue) error {
	name := strings.TrimPrefix(table, resourcePrefix)
	rows := make([]record, 0, len(items))
	lines := make([][]byte, 0, len(items))
	for i, item := range items {
		normalizeSets(item)
		var row record
		err := attributevalue.UnmarshalMapWithOptions(item, &row, func(o *attributevalue.DecoderOptions) {
			o.UseNumber = true
		})
		if err != nil {
			return fmt.Errorf("%s item %d: %w", table, i+1, err)
		}
		rows = append(rows, row)

		data, err := attributevalue.MarshalMapJSON(item)
		if err != nil {
			return fmt.Errorf("%s item %d: %w", table, i+1, err)
		}
		// The SDK emits map keys in iteration order. Canonical JSON makes independent scans comparable.
		var canonical map[string]any
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.UseNumber()
		if err := decoder.Decode(&canonical); err != nil {
			return err
		}
		data, err = json.Marshal(canonical)
		if err != nil {
			return err
		}
		lines = append(lines, data)
	}
	slices.SortFunc(lines, bytes.Compare)
	var data bytes.Buffer
	for _, line := range lines {
		data.Write(line)
		data.WriteByte('\n')
	}
	s.tables[name] = rows
	s.jsonl[table] = data.Bytes()
	return nil
}

func normalizeSets(item map[string]types.AttributeValue) {
	for _, value := range item {
		normalizeSetsIn(value)
	}
}

func normalizeSetsIn(value types.AttributeValue) {
	switch v := value.(type) {
	case *types.AttributeValueMemberSS:
		slices.Sort(v.Value)
	case *types.AttributeValueMemberNS:
		slices.Sort(v.Value)
	case *types.AttributeValueMemberBS:
		slices.SortFunc(v.Value, bytes.Compare)
	case *types.AttributeValueMemberM:
		normalizeSets(v.Value)
	case *types.AttributeValueMemberL:
		for _, child := range v.Value {
			normalizeSetsIn(child)
		}
	}
}

func readDump(dir string) (snapshot, error) {
	out := newSnapshot()
	files, err := filepath.Glob(filepath.Join(dir, resourcePrefix+"*.jsonl"))
	if err != nil {
		return out, err
	}
	if len(files) == 0 {
		return out, fmt.Errorf("no Journey JSONL tables found in the dump directory")
	}
	for _, name := range files {
		table := strings.TrimSuffix(filepath.Base(name), ".jsonl")
		items, err := readTable(name)
		if err != nil {
			return out, err
		}
		if err := out.addTable(table, items); err != nil {
			return out, err
		}
	}
	return out, nil
}

func readTable(file string) ([]map[string]types.AttributeValue, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var items []map[string]types.AttributeValue
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for line := 1; scanner.Scan(); line++ {
		item, err := attributevalue.UnmarshalMapJSON(scanner.Bytes())
		if err != nil || len(item) == 0 {
			return nil, fmt.Errorf("%s line %d: invalid DynamoDB JSON item", filepath.Base(file), line)
		}
		items = append(items, item)
	}
	return items, scanner.Err()
}

func readAWS(ctx context.Context, db *dynamodb.Client) (snapshot, error) {
	out := newSnapshot()
	tables := dynamodb.NewListTablesPaginator(db, &dynamodb.ListTablesInput{})
	for tables.HasMorePages() {
		page, err := tables.NextPage(ctx)
		if err != nil {
			return out, err
		}
		for _, table := range page.TableNames {
			if !strings.HasPrefix(table, resourcePrefix) {
				continue
			}
			if err := scanTable(ctx, db, out, table); err != nil {
				return out, fmt.Errorf("scan %s: %w", table, err)
			}
		}
	}
	if len(out.tables) == 0 {
		return out, fmt.Errorf("no Journey tables found in DynamoDB")
	}
	return out, nil
}

func scanTable(ctx context.Context, db *dynamodb.Client, out snapshot, table string) error {
	scan := dynamodb.NewScanPaginator(db, &dynamodb.ScanInput{TableName: aws.String(table), ConsistentRead: aws.Bool(true)})
	var items []map[string]types.AttributeValue
	for scan.HasMorePages() {
		page, err := scan.NextPage(ctx)
		if err != nil {
			return err
		}
		items = append(items, page.Items...)
	}
	return out.addTable(table, items)
}

func keys[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
}
