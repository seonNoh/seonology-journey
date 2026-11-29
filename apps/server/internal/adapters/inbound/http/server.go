package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

type API struct {
	Service *application.Service
	Ready   func(context.Context) error
}

var _ gen.StrictServerInterface = (*API)(nil)

func (a *API) Handler() http.Handler {
	badRequest := func(w http.ResponseWriter, r *http.Request, err error) { WriteError(w, r, requestError(err)) }
	strict := gen.NewStrictHandlerWithOptions(a, []gen.StrictMiddlewareFunc{validateIDs}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: badRequest, ResponseErrorHandlerFunc: WriteError,
	})
	handler := gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{ErrorHandlerFunc: badRequest})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v1/") && !strings.HasSuffix(r.URL.Path, "/vouchers:parse") &&
			(r.Method == http.MethodPost || r.Method == http.MethodPatch) {
			if err := validateJSONBody(r); err != nil {
				WriteError(w, r, err)
				return
			}
		}
		handler.ServeHTTP(w, r)
	})
}

var idType = reflect.TypeFor[gen.ID]()

func invalidID(value reflect.Value) bool {
	if !value.IsValid() {
		return false
	}
	if value.Type() == idType {
		return !domain.ID(value.Interface().(gen.ID)).Valid()
	}
	switch value.Kind() {
	case reflect.Pointer:
		return !value.IsNil() && invalidID(value.Elem())
	case reflect.Struct:
		for i := range value.NumField() {
			field := value.Field(i)
			if field.CanInterface() && invalidID(field) {
				return true
			}
		}
	case reflect.Map:
		if value.Type().Elem() != idType {
			return false
		}
		for iter := value.MapRange(); iter.Next(); {
			if iter.Key().Kind() == reflect.Bool && iter.Key().Bool() && invalidID(iter.Value()) {
				return true
			}
		}
	case reflect.Slice:
		for i := range value.Len() {
			if invalidID(value.Index(i)) {
				return true
			}
		}
	}
	return false
}

type requestInfo struct{ operation string }
type requestInfoKey struct{}

func validateIDs(next gen.StrictHandlerFunc, operation string) gen.StrictHandlerFunc {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
		if info, ok := ctx.Value(requestInfoKey{}).(*requestInfo); ok {
			info.operation = operation
		}
		if invalidID(reflect.ValueOf(request)) {
			return nil, domain.ErrValidation
		}
		return next(ctx, w, r, request)
	}
}

var errBodyLimit = errors.New("request body exceeds limit")

func requestError(err error) error {
	var large *http.MaxBytesError
	if errors.As(err, &large) {
		return errBodyLimit
	}
	return domain.ErrValidation
}

type traceKey struct{}

func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	status, code, message := errorResponse(err)
	trace, _ := r.Context().Value(traceKey{}).(string)
	conflict := domain.VersionConflictError{}
	var result gen.Error
	result.Error.Code, result.Error.TraceId, result.Error.Message = gen.ErrorCode(code), trace, message
	if errors.As(err, &conflict) {
		version := int32(conflict.CurrentVersion)
		result.Error.CurrentVersion = &version
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(result)
}

func errorResponse(err error) (int, string, string) {
	switch {
	case errors.Is(err, domain.ErrForbidden):
		return 403, "FORBIDDEN", "접근 권한이 없습니다."
	case errors.Is(err, domain.ErrNotFound):
		return 404, "NOT_FOUND", "대상을 찾을 수 없습니다."
	case errors.Is(err, domain.ErrVersionConflict):
		return 409, "VERSION_CONFLICT", "다른 기기에서 먼저 수정했습니다."
	case errors.Is(err, errBodyLimit):
		return 413, "VALIDATION_FAILED", "요청 본문이 너무 큽니다."
	case errors.Is(err, domain.ErrValidation), errors.Is(err, domain.ErrAlreadyExists):
		return 400, "VALIDATION_FAILED", "요청 값이 올바르지 않습니다."
	case errors.Is(err, domain.ErrRateLimited):
		return 429, "RATE_LIMITED", "요청 한도를 초과했습니다."
	case errors.Is(err, domain.ErrProviderUnavailable), errors.Is(err, context.DeadlineExceeded):
		return 503, "PROVIDER_UNAVAILABLE", "서비스를 사용할 수 없습니다."
	default:
		return 500, "INTERNAL", "서버 오류가 발생했습니다."
	}
}

type Middleware struct {
	Origins        map[string]bool
	JSONLimit      int64
	MultipartLimit int64
	Log            *slog.Logger
	Requests       *prometheus.CounterVec
	Latency        *prometheus.HistogramVec
}

type responseStatus struct {
	http.ResponseWriter
	status int
}

func (w *responseStatus) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
		w.ResponseWriter.WriteHeader(code)
	}
}
func (w *responseStatus) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(body)
}
func (w *responseStatus) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (m Middleware) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		id, err := uuid.NewV7()
		if err != nil {
			id = uuid.Nil
		}
		trace := id.String()
		info := new(requestInfo)
		ctx := context.WithValue(r.Context(), traceKey{}, trace)
		r = r.WithContext(context.WithValue(ctx, requestInfoKey{}, info))
		w.Header().Set("X-Request-ID", trace)
		out := &responseStatus{ResponseWriter: w}
		defer func() {
			if recovered := recover(); recovered != nil {
				if out.status == 0 {
					WriteError(out, r, errors.New("handler panic"))
				}
				m.Log.Error("handler panic", "trace_id", trace)
			}
			status := out.status
			if status == 0 && strings.HasPrefix(r.URL.Path, "/ws/v1/") {
				status = http.StatusSwitchingProtocols
			}
			if status == 0 {
				status = http.StatusOK
			}
			route := info.operation
			if route == "" {
				route = r.Pattern
			}
			if route == "" {
				route = "unmatched"
			}
			method := r.Method
			switch method {
			case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPatch, http.MethodDelete, http.MethodOptions:
			default:
				method = "OTHER"
			}
			elapsed := time.Since(start)
			m.Requests.WithLabelValues(method, route, strconv.Itoa(status)).Inc()
			if status != http.StatusSwitchingProtocols {
				m.Latency.WithLabelValues(method, route).Observe(elapsed.Seconds())
			}
			m.Log.Info("request", "trace_id", trace, "method", r.Method, "route", route, "status", status, "duration_ms", elapsed.Milliseconds())
		}()
		if m.cors(out, r) {
			return
		}
		limit := m.JSONLimit
		voucher := strings.HasSuffix(r.URL.Path, "/vouchers:parse")
		if voucher {
			limit = m.MultipartLimit
		}
		if r.ContentLength > limit {
			WriteError(out, r, errBodyLimit)
			return
		}
		r.Body = http.MaxBytesReader(out, r.Body, limit)

		next.ServeHTTP(out, r)
	})
}

func (m Middleware) cors(w http.ResponseWriter, r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	w.Header().Add("Vary", "Origin")
	if !m.Origins[origin] {
		if r.Method == http.MethodOptions {
			WriteError(w, r, domain.ErrForbidden)
			return true
		}
		return false
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Access-Control-Expose-Headers", "X-Request-ID")
	if r.Method != http.MethodOptions {
		return false
	}
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Accept-Language")
	w.Header().Set("Access-Control-Max-Age", "600")
	w.WriteHeader(http.StatusNoContent)
	return true
}

func validateJSONBody(r *http.Request) error {
	raw, err := io.ReadAll(r.Body)
	_ = r.Body.Close()
	if err != nil {
		return requestError(err)
	}
	data := bytes.TrimSpace(raw)
	if len(data) > 0 && (data[0] != '{' || !json.Valid(data)) {
		return domain.ErrValidation
	}
	r.Body = io.NopCloser(bytes.NewReader(data))
	return nil
}
