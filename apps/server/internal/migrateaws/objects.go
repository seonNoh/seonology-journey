package migrateaws

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
)

const backupPrefix = "_legacy_backup/dynamodb-2026/"

func dumpObjects(dir string) ([]object, error) {
	var inventory []object
	for _, bucket := range []string{mediaBucket, legacyBucket} {
		data, err := os.ReadFile(filepath.Join(dir, "s3-"+bucket+".objects.json"))
		if errors.Is(err, os.ErrNotExist) && bucket == legacyBucket {
			continue
		}
		if err != nil {
			return nil, err
		}
		var entries []struct {
			Key  string `json:"k"`
			Size *int64 `json:"s"`
			ETag string `json:"e"`
		}
		if err := json.Unmarshal(data, &entries); err != nil {
			return nil, err
		}
		for _, o := range entries {
			if o.Key == "" || o.Size == nil || *o.Size < 0 {
				return nil, fmt.Errorf("invalid object inventory for %s", bucket)
			}
			inventory = append(inventory, object{Bucket: bucket, Key: o.Key, Size: *o.Size, ETag: o.ETag})
		}
	}
	return inventory, nil
}

func listObjects(ctx context.Context, client *s3.Client, bucket string) ([]object, error) {
	pages := s3.NewListObjectsV2Paginator(client, &s3.ListObjectsV2Input{Bucket: aws.String(bucket)})
	var inventory []object
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		for _, item := range page.Contents {
			if item.Key == nil || item.Size == nil || *item.Size < 0 {
				return nil, fmt.Errorf("invalid S3 object list from %s", bucket)
			}
			inventory = append(inventory, object{Bucket: bucket, Key: *item.Key, Size: *item.Size, ETag: aws.ToString(item.ETag)})
		}
	}
	return inventory, nil
}

func sourceObjects(ctx context.Context, client *s3.Client) ([]object, error) {
	media, err := listObjects(ctx, client, mediaBucket)
	if err != nil {
		return nil, err
	}
	backup, err := listObjects(ctx, client, legacyBucket)
	if err != nil && !s3Error(err, "NoSuchBucket") {
		return nil, err
	}
	return append(media, backup...), nil
}

func ensureBackup(ctx context.Context, dest *s3.Client, snap snapshot, write bool) error {
	for _, table := range keys(snap.jsonl) {
		data := snap.jsonl[table]
		key := backupPrefix + table + ".jsonl"
		want := sha256.Sum256(data)
		got, size, err := objectHash(ctx, dest, object{Bucket: mediaBucket, Key: key})
		if missingObject(err) && write {
			_, err = dest.PutObject(ctx, &s3.PutObjectInput{
				Bucket: aws.String(mediaBucket), Key: aws.String(key), IfNoneMatch: aws.String("*"),
				Body: bytes.NewReader(data), ContentType: aws.String("application/x-ndjson"),
			})
			if err != nil && !s3Error(err, "PreconditionFailed") {
				return fmt.Errorf("write snapshot %s: %w", table, err)
			}
			got, size, err = objectHash(ctx, dest, object{Bucket: mediaBucket, Key: key})
		}
		if err != nil {
			return fmt.Errorf("read snapshot %s: %w", table, err)
		}
		if size != int64(len(data)) || got != hex.EncodeToString(want[:]) {
			return fmt.Errorf("snapshot %s differs from the source", table)
		}
	}
	return nil
}

func s3Error(err error, codes ...string) bool {
	var apiError smithy.APIError
	if errors.As(err, &apiError) {
		for _, code := range codes {
			if apiError.ErrorCode() == code {
				return true
			}
		}
	}
	return false
}

func missingObject(err error) bool {
	return s3Error(err, "NoSuchKey", "NotFound")
}

func openObject(ctx context.Context, client *s3.Client, o object) (*s3.GetObjectOutput, error) {
	in := &s3.GetObjectInput{Bucket: aws.String(o.Bucket), Key: aws.String(o.Key)}
	if o.ETag != "" {
		in.IfMatch = aws.String(`"` + strings.Trim(o.ETag, `"`) + `"`)
	}
	return client.GetObject(ctx, in)
}

func objectHash(ctx context.Context, client *s3.Client, o object) (string, int64, error) {
	resp, err := openObject(ctx, client, o)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	digest := sha256.New()
	size, err := io.Copy(digest, resp.Body)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(digest.Sum(nil)), size, nil
}

func copyMedia(ctx context.Context, source, dest *s3.Client, p *plan) error {
	uploader := transfermanager.New(dest, func(o *transfermanager.Options) {
		o.Concurrency = 1
	})
	for i, entry := range p.objects {
		digest, err := copyObject(ctx, source, dest, uploader, entry)
		if err != nil {
			return fmt.Errorf("object %d/%d: %w", i+1, len(p.objects), err)
		}
		if entry.media != nil {
			entry.media["sha256_hex"] = digest
		}
	}
	return nil
}

func copyObject(ctx context.Context, source, dest *s3.Client, uploader *transfermanager.Client, entry objectCopy) (string, error) {
	target := object{Bucket: mediaBucket, Key: entry.key}
	destHash, destSize, err := objectHash(ctx, dest, target)
	if err == nil {
		return matchObject(ctx, source, entry, destHash, destSize)
	}
	if !missingObject(err) {
		return "", err
	}

	src, err := openObject(ctx, source, entry.source)
	if err != nil {
		return "", err
	}
	defer func() { _ = src.Body.Close() }()
	if src.ContentLength == nil || *src.ContentLength != entry.source.Size {
		return "", fmt.Errorf("source content length differs from inventory")
	}
	digest := sha256.New()
	contentType := src.ContentType
	if entry.media != nil {
		contentType = aws.String(entry.media["mime_type"].(string))
	}
	uploaded, err := uploader.UploadObject(ctx, &transfermanager.UploadObjectInput{
		Bucket: aws.String(mediaBucket), Key: aws.String(entry.key),
		ContentLength: src.ContentLength, ContentType: contentType, IfNoneMatch: aws.String("*"),
		Body: io.TeeReader(src.Body, digest),
	})
	if s3Error(err, "PreconditionFailed") {
		destHash, destSize, err = objectHash(ctx, dest, target)
		if err == nil {
			return matchObject(ctx, source, entry, destHash, destSize)
		}
	}
	if err != nil {
		return "", err
	}
	if uploaded.ContentLength == nil || *uploaded.ContentLength != entry.source.Size {
		return "", fmt.Errorf("uploaded content length differs from inventory")
	}
	srcHash := hex.EncodeToString(digest.Sum(nil))
	destHash, destSize, err = objectHash(ctx, dest, target)
	if err != nil {
		return "", err
	}
	if srcHash != destHash || destSize != entry.source.Size {
		return "", fmt.Errorf("R2 read-back size or SHA-256 mismatch")
	}
	return srcHash, nil
}

func matchObject(ctx context.Context, source *s3.Client, entry objectCopy, destHash string, destSize int64) (string, error) {
	srcHash, srcSize, err := objectHash(ctx, source, entry.source)
	if err != nil {
		return "", err
	}
	if srcSize != entry.source.Size || destSize != srcSize || destHash != srcHash {
		return "", fmt.Errorf("existing R2 object differs from its source")
	}
	return srcHash, nil
}

func verifyObjectList(ctx context.Context, dest *s3.Client, p *plan, mismatches mismatchCounts) error {
	inventory, err := listObjects(ctx, dest, mediaBucket)
	if err != nil {
		return err
	}
	expected := make(map[string]int64)
	for _, o := range p.objects {
		expected[o.key] = o.source.Size
	}
	actual := make(map[string]int64)
	for _, o := range inventory {
		if !strings.HasPrefix(o.Key, backupPrefix) {
			actual[o.Key] = o.Size
		}
	}
	if len(actual) != len(expected) {
		mismatches.add("R2 object count")
	}
	for key, size := range expected {
		if v, ok := actual[key]; !ok || v != size {
			mismatches.add("R2 object missing or has different size")
		}
	}
	for key := range actual {
		if _, ok := expected[key]; !ok {
			mismatches.add("unexpected R2 object")
		}
	}
	return nil
}

func checkObjectHashes(ctx context.Context, source, dest *s3.Client, p *plan, mismatches mismatchCounts) error {
	for _, entry := range p.objects {
		hash, size, err := objectHash(ctx, source, entry.source)
		if err != nil {
			return err
		}
		other, otherSize, err := objectHash(ctx, dest, object{Bucket: mediaBucket, Key: entry.key})
		if err != nil && !missingObject(err) {
			return err
		}
		if size != entry.source.Size || otherSize != size || other != hash {
			mismatches.add("S3/R2 size or SHA-256")
		}
		if entry.media != nil {
			entry.media["sha256_hex"] = hash
		}
	}
	return nil
}
