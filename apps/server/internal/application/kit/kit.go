// Package kit은 저장 요청이 함께 쓰는 트랜잭션, 중복 없는 저장, 버전 확인, 작업 등록을 제공한다.
//
// 저장 요청은 모두 Save를 지난다. 콜백은 DB 작업만 하고, 외부 서비스는 Save를 부르기 전이나 뒤에 호출한다.
// 트랜잭션 안에서 외부 서비스를 기다리면 연결과 행 잠금을 그동안 놓지 못한다.
// 변경 순번과 journey_sync 알림은 DB 트리거가 커밋 직전에 만들므로 서버 코드에서 쓰지 않는다.
package kit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// Kit은 저장 기능이 쓰는 공통 부품이다. 같은 저장소를 가리켜야 한 트랜잭션으로 묶인다.
type Kit struct {
	Tx          ports.TxManager
	Idempotency IdempotencyStore
	Jobs        JobQueue
}

// Request는 저장 요청 하나를 구분하는 값이다.
type Request struct {
	UserSub string
	// Key는 Idempotency-Key 헤더의 값이다. nil이면 중복을 확인하지 않고 트랜잭션만 실행한다.
	Key    *domain.ID
	Method string
	// Path는 식별자가 들어 있는 실제 요청 경로이다.
	Path string
	// Hash는 RequestHash로 만든 본문의 해시이다.
	Hash []byte
}

func (r Request) validate() error {
	if !r.Key.Valid() || r.UserSub == "" || r.Method == "" || r.Path == "" || len(r.Hash) == 0 {
		return fmt.Errorf("%w: 멱등 요청", domain.ErrValidation)
	}
	return nil
}

// Response는 저장 요청의 HTTP 상태와 본문이다.
type Response[T any] struct {
	Status int
	Body   T
	// Replayed는 다시 실행하지 않고 앞 요청의 응답을 돌려준 경우이다.
	Replayed bool
}

// StoredResponse는 같은 키로 먼저 처리한 요청과 그 응답이다.
type StoredResponse struct {
	Method string
	Path   string
	Hash   []byte
	Status *int
	// Body는 응답을 저장하지 않은 요청이면 nil이다.
	Body []byte
}

// IdempotencyStore는 현재 트랜잭션 안에서 멱등 키를 읽고 쓴다.
type IdempotencyStore interface {
	// Reserve는 키를 새로 넣으면 nil을, 이미 있으면 저장된 행을 반환한다.
	// 같은 키를 넣은 트랜잭션이 끝나지 않았으면 끝날 때까지 기다린다.
	Reserve(ctx context.Context, request Request) (*StoredResponse, error)
	// Complete는 Reserve로 넣은 키에 응답을 저장한다. body가 nil이면 상태만 저장한다.
	Complete(ctx context.Context, userSub string, key domain.ID, status int, body []byte) error
}

type options[T any] struct {
	rebuild func(context.Context) (T, error)
}

// Option은 Save의 응답 처리 방법을 바꾼다.
type Option[T any] func(*options[T])

// SkipStoreResponse는 응답 본문을 저장하지 않는다. 서명 주소처럼 만료되는 값이 들어 있는 응답에 쓴다.
// 같은 키의 요청이 다시 오면 트랜잭션이 끝난 뒤 rebuild로 현재 상태를 읽어 답한다.
func SkipStoreResponse[T any](rebuild func(context.Context) (T, error)) Option[T] {
	return func(o *options[T]) { o.rebuild = rebuild }
}

// Save는 멱등 키, 자료, 작업 등록을 한 트랜잭션으로 저장한다.
//
// 같은 키의 요청은 한 번만 run을 실행하고 나머지는 저장된 응답을 받는다. 내용이 다르면 ErrIdempotencyMismatch이다.
// run이 실패하면 키까지 취소되어 같은 키로 다시 보낼 수 있다. 이미 열린 트랜잭션 안에서 부르면
// 바깥 트랜잭션이 커밋을 정하므로, 가장 바깥에서 부르고 오류를 숨기지 않는다.
//
// T는 JSON으로 바꿨다가 되돌려도 값이 같아야 한다. 첫 응답도 저장할 JSON에서 되돌린 값을 반환해 다시 받은 응답과 같게 한다.
func Save[T any](ctx context.Context, k Kit, request Request, run func(context.Context) (Response[T], error), opts ...Option[T]) (Response[T], error) {
	var option options[T]
	for _, apply := range opts {
		apply(&option)
	}
	if request.Key != nil {
		if err := request.validate(); err != nil {
			return Response[T]{}, err
		}
	}
	var response Response[T]
	err := k.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if request.Key != nil {
			stored, err := k.Idempotency.Reserve(ctx, request)
			if err != nil {
				return err
			}
			if stored != nil {
				response, err = replay(request, *stored, option)
				return err
			}
		}
		var err error
		if response, err = run(ctx); err != nil {
			return err
		}
		if response.Status < 200 || response.Status > 299 {
			return fmt.Errorf("저장 응답의 상태가 올바르지 않습니다: %d", response.Status)
		}
		if request.Key == nil {
			return nil
		}
		var body []byte
		if option.rebuild == nil {
			if body, err = json.Marshal(response.Body); err != nil {
				return err
			}
			if response.Body, err = decode[T](body); err != nil {
				return err
			}
		}
		return k.Idempotency.Complete(ctx, request.UserSub, *request.Key, response.Status, body)
	})
	if err != nil {
		return Response[T]{}, err
	}
	if response.Replayed && option.rebuild != nil {
		if response.Body, err = option.rebuild(ctx); err != nil {
			return Response[T]{}, err
		}
	}
	return response, nil
}

func replay[T any](request Request, stored StoredResponse, option options[T]) (Response[T], error) {
	if stored.Method != request.Method || stored.Path != request.Path || !bytes.Equal(stored.Hash, request.Hash) {
		return Response[T]{}, domain.ErrIdempotencyMismatch
	}
	if stored.Status == nil || (stored.Body == nil && option.rebuild == nil) {
		return Response[T]{}, errors.New("멱등 키에 저장된 응답이 없습니다")
	}
	response := Response[T]{Status: *stored.Status, Replayed: true}
	if option.rebuild != nil {
		return response, nil
	}
	var err error
	response.Body, err = decode[T](stored.Body)
	return response, err
}

func decode[T any](body []byte) (T, error) {
	var value T
	err := json.Unmarshal(body, &value)
	return value, err
}

// RequestHash는 요청 본문의 SHA-256이다. 객체의 키 순서와 공백이 달라도 내용이 같으면 같은 값이다.
// 서버를 배포하는 사이에 다시 온 요청도 같은 해시가 되도록, 변환한 구조체보다 받은 본문(json.RawMessage)을 넘긴다.
func RequestHash(body any) ([]byte, error) {
	if raw, ok := body.(json.RawMessage); ok && len(raw) == 0 {
		body = nil
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("%w: 요청 본문", domain.ErrValidation)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	if raw, err = json.Marshal(value); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	return sum[:], nil
}

// CheckVersion은 읽어 온 행의 버전이 요청의 기준 버전과 같은지 확인한다.
func CheckVersion(actual, expected int) error {
	if expected < 1 {
		return fmt.Errorf("%w: 버전", domain.ErrValidation)
	}
	if actual != expected {
		return domain.VersionConflictError{CurrentVersion: actual}
	}
	return nil
}

// Job은 자료와 같은 트랜잭션에 등록하는 뒤처리 작업이다.
type Job struct {
	Type string
	// DedupKey는 "종류:번호" 형식이다. 같은 키의 작업이 남아 있으면 등록하지 않는다. 비우면 항상 등록한다.
	DedupKey string
	Payload  any
	TripID   *domain.ID
	// OwnerSub는 작업의 상태와 실패를 볼 사용자이다.
	OwnerSub *string
	// RunAt을 비우면 바로 실행할 수 있다.
	RunAt time.Time
	// MaxAttempts를 비우면 6번이다.
	MaxAttempts int
}

// JobQueue는 현재 트랜잭션에 작업을 등록한다.
type JobQueue interface {
	// EnqueueJob은 새로 등록하면 true를, 같은 키의 작업이 이미 있으면 false를 반환한다.
	EnqueueJob(ctx context.Context, job Job) (bool, error)
}
