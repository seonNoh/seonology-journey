package r2

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"

	shared "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	// stableWindow는 같은 조회 주소를 유지하는 시간이다.
	stableWindow = 6 * time.Hour
	// maxParts는 R2와 S3가 허용하는 조각 수이다.
	maxParts = 10_000

	defaultCompleteTimeout = 5 * time.Minute
	defaultIdleTimeout     = 30 * time.Second
)

var errStreamIdle = errors.New("object stream stalled")

var _ ports.MediaStoragePort = (*CloudflareR2Adapter)(nil)

// signedAt은 SDK가 정한 시각 대신 지정한 시각으로 서명한다. 주소의 만료 시각도 이 시각부터 계산된다.
type signedAt struct {
	signer s3.HTTPPresignerV4
	at     time.Time
}

func (s signedAt) PresignHTTP(ctx context.Context, credentials aws.Credentials, r *http.Request, payloadHash, service, region string,
	_ time.Time, options ...func(*v4.SignerOptions)) (string, http.Header, error) {
	return s.signer.PresignHTTP(ctx, credentials, r, payloadHash, service, region, s.at, options...)
}

func (a *CloudflareR2Adapter) PresignObject(ctx context.Context, request ports.ObjectDownload) (ports.SignedURL, error) {
	if request.Key == "" || !validTTL(request.TTL) || request.Stable && request.TTL <= stableWindow {
		return ports.SignedURL{}, domain.ErrValidation
	}
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	at := a.now().UTC().Truncate(time.Second)
	if request.Stable {
		at = at.Truncate(stableWindow)
	}
	input := &s3.GetObjectInput{Bucket: &a.bucket, Key: &request.Key}
	if request.FileName != "" {
		disposition := mime.FormatMediaType("attachment", map[string]string{"filename": request.FileName})
		if disposition == "" {
			return ports.SignedURL{}, domain.ErrValidation
		}
		input.ResponseContentDisposition = &disposition
	}
	signed, err := a.presign.PresignGetObject(ctx, input, func(o *s3.PresignOptions) {
		o.Expires, o.Presigner = request.TTL, signedAt{o.Presigner, at}
	})
	if err != nil {
		return ports.SignedURL{}, storageError(ctx, err)
	}
	return signedURL(signed.URL, signed.SignedHeader, at.Add(request.TTL)), nil
}

func (a *CloudflareR2Adapter) HeadObject(ctx context.Context, key string) (ports.ObjectInfo, error) {
	if key == "" {
		return ports.ObjectInfo{}, domain.ErrValidation
	}
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	out, err := a.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: &a.bucket, Key: &key})
	if err != nil {
		return ports.ObjectInfo{}, storageError(ctx, err)
	}
	return ports.ObjectInfo{ByteSize: aws.ToInt64(out.ContentLength), MIMEType: aws.ToString(out.ContentType), Metadata: out.Metadata}, nil
}

func (a *CloudflareR2Adapter) OpenObject(ctx context.Context, key string, byteRange *ports.ByteRange) (ports.ObjectStream, error) {
	if key == "" {
		return ports.ObjectStream{}, domain.ErrValidation
	}
	input := &s3.GetObjectInput{Bucket: &a.bucket, Key: &key}
	if byteRange != nil {
		if byteRange.Start < 0 || byteRange.End < byteRange.Start {
			return ports.ObjectStream{}, domain.ErrValidation
		}
		input.Range = aws.String(fmt.Sprintf("bytes=%d-%d", byteRange.Start, byteRange.End))
	}
	// 전체 시간은 제한하지 않는다. 응답이 시작되지 않거나 읽는 중에 멈추면 타이머가 연결을 끊는다.
	ctx, cancel := context.WithCancelCause(ctx)
	timer := time.AfterFunc(a.timeout, func() { cancel(errStreamIdle) })
	out, err := a.client.GetObject(ctx, input)
	if !timer.Stop() && err == nil {
		_ = out.Body.Close()
		err = errStreamIdle
	}
	if err != nil {
		defer cancel(nil)
		return ports.ObjectStream{}, streamError(ctx, err)
	}
	return ports.ObjectStream{
		ObjectInfo: ports.ObjectInfo{ByteSize: aws.ToInt64(out.ContentLength), MIMEType: aws.ToString(out.ContentType), Metadata: out.Metadata},
		ReadCloser: &streamBody{ctx: ctx, cancel: cancel, body: out.Body, timer: timer, idle: a.idleTimeout},
	}, nil
}

// streamBody는 닫을 때 연결을 끊는다. 타이머는 읽는 동안에만 흐르므로 받는 쪽이 느린 것은 세지 않는다.
type streamBody struct {
	ctx    context.Context
	cancel context.CancelCauseFunc
	body   io.ReadCloser
	timer  *time.Timer
	idle   time.Duration
}

func (b *streamBody) Read(buffer []byte) (int, error) {
	b.timer.Reset(b.idle)
	n, err := b.body.Read(buffer)
	b.timer.Stop()
	if err != nil && !errors.Is(err, io.EOF) {
		err = streamError(b.ctx, err)
	}
	return n, err
}

// streamError는 타이머가 끊은 연결을 요청 취소와 구분한다. 취소로 보이면 작업 처리기가 다시 시도하지 않을 수 있다.
func streamError(ctx context.Context, err error) error {
	if errors.Is(context.Cause(ctx), errStreamIdle) {
		return shared.ErrUnavailable
	}
	return storageError(ctx, err)
}

func (b *streamBody) Close() error {
	b.timer.Stop()
	// 먼저 끊어야 다 읽지 않은 큰 파일의 나머지를 받지 않는다.
	b.cancel(nil)
	_ = b.body.Close()
	return nil
}

func (a *CloudflareR2Adapter) CreateMultipart(ctx context.Context, key, mimeType string) (string, error) {
	if key == "" || mimeType == "" {
		return "", domain.ErrValidation
	}
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	out, err := a.client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{Bucket: &a.bucket, Key: &key, ContentType: &mimeType})
	if err != nil {
		return "", storageError(ctx, err)
	}
	return aws.ToString(out.UploadId), nil
}

func (a *CloudflareR2Adapter) PresignPart(ctx context.Context, request ports.PartUpload) (ports.SignedURL, error) {
	if request.Key == "" || request.UploadID == "" || request.Number < 1 || request.Number > maxParts || request.ByteSize < 1 || !validTTL(request.TTL) {
		return ports.SignedURL{}, domain.ErrValidation
	}
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	at := a.now().UTC().Truncate(time.Second)
	signed, err := a.presign.PresignUploadPart(ctx, &s3.UploadPartInput{Bucket: &a.bucket, Key: &request.Key, UploadId: &request.UploadID,
		PartNumber: aws.Int32(int32(request.Number)), ContentLength: &request.ByteSize}, func(o *s3.PresignOptions) {
		o.Expires, o.Presigner = request.TTL, signedAt{o.Presigner, at}
	})
	if err != nil {
		return ports.SignedURL{}, storageError(ctx, err)
	}
	return signedURL(signed.URL, signed.SignedHeader, at.Add(request.TTL)), nil
}

func (a *CloudflareR2Adapter) ListParts(ctx context.Context, key, uploadID string) ([]ports.ObjectPart, error) {
	if key == "" || uploadID == "" {
		return nil, domain.ErrValidation
	}
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	var parts []ports.ObjectPart
	pages := s3.NewListPartsPaginator(a.client, &s3.ListPartsInput{Bucket: &a.bucket, Key: &key, UploadId: &uploadID})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, storageError(ctx, err)
		}
		for _, part := range page.Parts {
			parts = append(parts, ports.ObjectPart{Number: int(aws.ToInt32(part.PartNumber)), ETag: aws.ToString(part.ETag), ByteSize: aws.ToInt64(part.Size)})
		}
	}
	return parts, nil
}

func (a *CloudflareR2Adapter) CompleteMultipart(ctx context.Context, key, uploadID string, parts []ports.ObjectPart) error {
	if key == "" || uploadID == "" || len(parts) == 0 || len(parts) > maxParts {
		return domain.ErrValidation
	}
	completed := make([]types.CompletedPart, len(parts))
	for i, part := range parts {
		if part.Number != i+1 || part.ETag == "" {
			return domain.ErrValidation
		}
		completed[i] = types.CompletedPart{PartNumber: aws.Int32(int32(part.Number)), ETag: aws.String(part.ETag)}
	}
	ctx, cancel := context.WithTimeout(ctx, a.completeTimeout)
	defer cancel()
	_, err := a.client.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{Bucket: &a.bucket, Key: &key, UploadId: &uploadID,
		MultipartUpload: &types.CompletedMultipartUpload{Parts: completed}})
	return storageError(ctx, err)
}

func (a *CloudflareR2Adapter) AbortMultipart(ctx context.Context, key, uploadID string) error {
	if key == "" || uploadID == "" {
		return domain.ErrValidation
	}
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	_, err := a.client.AbortMultipartUpload(ctx, &s3.AbortMultipartUploadInput{Bucket: &a.bucket, Key: &key, UploadId: &uploadID})
	return storageError(ctx, err)
}
