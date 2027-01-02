package r2

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

var ErrNotConfigured = shared.ErrNotConfigured

type CloudflareR2Config struct {
	Endpoint, Bucket, AccessKeyID, SecretAccessKey string
	SessionToken                                   string // set only for temporary credentials
	Region                                         string
	Timeout                                        time.Duration
	// CompleteTimeout은 조각 합치기의 제한 시간이다. 조각이 많으면 기본 제한 시간을 넘을 수 있다. 기본값은 5분이다.
	CompleteTimeout time.Duration
	// IdleTimeout은 흘려 읽는 중에 다음 바이트를 기다리는 시간이다. 기본값은 30초이다.
	IdleTimeout time.Duration
	// Client에 Timeout을 지정하면 흘려 읽는 전체 시간에도 적용되므로 지정하지 않는다.
	Client *http.Client
}

func (cfg CloudflareR2Config) Validate() error {
	if !shared.HTTPURL(cfg.Endpoint) || cfg.Bucket == "" || cfg.AccessKeyID == "" || cfg.SecretAccessKey == "" {
		return ErrNotConfigured
	}
	return nil
}

type CloudflareR2Adapter struct {
	bucket          string
	timeout         time.Duration
	completeTimeout time.Duration
	idleTimeout     time.Duration
	client          *s3.Client
	presign         *s3.PresignClient
	now             func() time.Time
}

var _ ports.StoragePort = (*CloudflareR2Adapter)(nil)

func NewCloudflareR2Adapter(cfg CloudflareR2Config) (*CloudflareR2Adapter, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	httpCfg := (shared.HTTP{Client: cfg.Client, Timeout: cfg.Timeout}).WithDefault(cfg.Endpoint)
	region := cfg.Region
	if region == "" {
		region = "auto"
	}
	client := s3.New(s3.Options{
		BaseEndpoint: aws.String(httpCfg.BaseURL), UsePathStyle: true, Region: region,
		Credentials: credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretAccessKey, cfg.SessionToken),
		HTTPClient:  httpCfg.Client, Retryer: aws.NopRetryer{},
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	})
	adapter := &CloudflareR2Adapter{bucket: cfg.Bucket, timeout: httpCfg.Timeout, completeTimeout: cfg.CompleteTimeout, idleTimeout: cfg.IdleTimeout,
		client: client, presign: s3.NewPresignClient(client), now: time.Now}
	if adapter.completeTimeout <= 0 {
		adapter.completeTimeout = defaultCompleteTimeout
	}
	if adapter.idleTimeout <= 0 {
		adapter.idleTimeout = defaultIdleTimeout
	}
	return adapter, nil
}

func (a *CloudflareR2Adapter) PresignUpload(ctx context.Context, request ports.ObjectUpload) (ports.SignedURL, error) {
	if request.Key == "" || request.MIMEType == "" || request.ByteSize < 0 || !validTTL(request.TTL) {
		return ports.SignedURL{}, domain.ErrValidation
	}
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	input := &s3.PutObjectInput{Bucket: &a.bucket, Key: &request.Key, ContentType: &request.MIMEType, ContentLength: &request.ByteSize, Metadata: maps.Clone(request.Metadata)}
	if request.SHA256Hex != "" {
		hash, err := hex.DecodeString(request.SHA256Hex)
		if err != nil || len(hash) != 32 {
			return ports.SignedURL{}, domain.ErrValidation
		}
		// R2 does not support SHA-256 as a full-object checksum for PUT.
		if input.Metadata == nil {
			input.Metadata = make(map[string]string, 1)
		}
		input.Metadata["sha256"] = hex.EncodeToString(hash)
	}
	expiresAt := time.Now().UTC().Truncate(time.Second).Add(request.TTL)
	signed, err := a.presign.PresignPutObject(ctx, input, func(o *s3.PresignOptions) { o.Expires = request.TTL })
	if err != nil {
		return ports.SignedURL{}, storageError(ctx, err)
	}
	return signedURL(signed.URL, signed.SignedHeader, expiresAt), nil
}

func (a *CloudflareR2Adapter) PresignDownload(ctx context.Context, key string, ttl time.Duration) (ports.SignedURL, error) {
	if key == "" || !validTTL(ttl) {
		return ports.SignedURL{}, domain.ErrValidation
	}
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	expiresAt := time.Now().UTC().Truncate(time.Second).Add(ttl)
	signed, err := a.presign.PresignGetObject(ctx, &s3.GetObjectInput{Bucket: &a.bucket, Key: &key}, func(o *s3.PresignOptions) { o.Expires = ttl })
	if err != nil {
		return ports.SignedURL{}, storageError(ctx, err)
	}
	return signedURL(signed.URL, signed.SignedHeader, expiresAt), nil
}

func (a *CloudflareR2Adapter) GetObjectBytes(ctx context.Context, key string, byteRange *ports.ByteRange) ([]byte, error) {
	content, err := a.getObject(ctx, key, byteRange, 0)
	return content.Bytes, err
}

func (a *CloudflareR2Adapter) GetObjectContent(ctx context.Context, key string, byteRange *ports.ByteRange, maxBytes int64) (ports.ObjectContent, error) {
	if maxBytes < 1 {
		return ports.ObjectContent{}, domain.ErrValidation
	}
	return a.getObject(ctx, key, byteRange, maxBytes)
}

func (a *CloudflareR2Adapter) getObject(ctx context.Context, key string, byteRange *ports.ByteRange, maxBytes int64) (ports.ObjectContent, error) {
	if key == "" {
		return ports.ObjectContent{}, domain.ErrValidation
	}
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	input := &s3.GetObjectInput{Bucket: &a.bucket, Key: &key}
	if byteRange != nil {
		if byteRange.Start < 0 || byteRange.End < byteRange.Start {
			return ports.ObjectContent{}, domain.ErrValidation
		}
		input.Range = aws.String(fmt.Sprintf("bytes=%d-%d", byteRange.Start, byteRange.End))
	}
	out, err := a.client.GetObject(ctx, input)
	if err != nil {
		return ports.ObjectContent{}, storageError(ctx, err)
	}
	defer func() { _ = out.Body.Close() }()
	var reader io.Reader = out.Body
	if maxBytes > 0 {
		if aws.ToInt64(out.ContentLength) > maxBytes {
			return ports.ObjectContent{}, domain.ErrValidation
		}
		reader = io.LimitReader(reader, maxBytes+1)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return ports.ObjectContent{}, storageError(ctx, err)
	}
	if maxBytes > 0 && int64(len(data)) > maxBytes {
		return ports.ObjectContent{}, domain.ErrValidation
	}
	return ports.ObjectContent{Bytes: data, MIMEType: aws.ToString(out.ContentType), Metadata: out.Metadata}, nil
}

func (a *CloudflareR2Adapter) PutObject(ctx context.Context, key, mimeType string, body io.Reader) error {
	if key == "" || body == nil {
		return domain.ErrValidation
	}
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	var length *int64
	if _, seekable := body.(io.ReadSeeker); !seekable {
		file, err := os.CreateTemp("", "journey-r2-*")
		if err != nil {
			return storageError(ctx, err)
		}
		defer func() {
			_ = file.Close()
			_ = os.Remove(file.Name())
		}()
		size, err := io.Copy(file, contextReader{ctx, body})
		if err != nil {
			return storageError(ctx, err)
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return storageError(ctx, err)
		}
		body, length = file, &size
	}
	_, err := a.client.PutObject(ctx, &s3.PutObjectInput{Bucket: &a.bucket, Key: &key, ContentType: shared.Text(mimeType), Body: body, ContentLength: length})
	return storageError(ctx, err)
}

type contextReader struct {
	ctx  context.Context
	body io.Reader
}

func (r contextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.body.Read(buffer)
}

func (a *CloudflareR2Adapter) DeleteObject(ctx context.Context, key string) error {
	if key == "" {
		return domain.ErrValidation
	}
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	_, err := a.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &a.bucket, Key: &key})
	return storageError(ctx, err)
}

func validTTL(ttl time.Duration) bool {
	return ttl >= time.Second && ttl <= 7*24*time.Hour && ttl%time.Second == 0
}

func signedURL(endpoint string, headers http.Header, expiresAt time.Time) ports.SignedURL {
	out := ports.SignedURL{URL: endpoint, Headers: make(map[string]string), ExpiresAt: expiresAt}
	for name, values := range headers {
		if !strings.EqualFold(name, "Host") {
			out.Headers[name] = strings.Join(values, ",")
		}
	}
	return out
}

func storageError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	var api smithy.APIError
	if errors.As(err, &api) {
		switch api.ErrorCode() {
		case "NoSuchKey", "NotFound":
			return domain.ErrNotFound
		case "NoSuchUpload":
			return ports.ErrNoSuchUpload
		case "InvalidPart", "InvalidPartOrder", "EntityTooSmall":
			return domain.ErrValidation
		case "SlowDown", "Throttling", "TooManyRequests":
			return shared.ErrRateLimited
		}
	}
	var status interface{ HTTPStatusCode() int }
	if errors.As(err, &status) && status.HTTPStatusCode() == http.StatusTooManyRequests {
		return shared.ErrRateLimited
	}
	return shared.TransportError(ctx)
}
