// Package httpkit holds the go-kit transport helpers shared by every module.
//
// Each module follows the go-kit layering:
//
//	Service   - business logic (SQL, wallet, signature checks), no HTTP types
//	Endpoint  - func(ctx, request) (response, error) wrapping one service call
//	Transport - decode the HTTP request, encode the response or error as JSON
//
// This package provides the transport pieces that are identical everywhere:
// the JSON response/error encoders, a typed HTTP error, endpoint middleware
// for logging, and a constructor that wires an endpoint into an http.Handler.
package httpkit

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/go-kit/kit/endpoint"
	kithttp "github.com/go-kit/kit/transport/http"
	"github.com/go-kit/log"
)

var (
	loggerMu sync.RWMutex
	logger   log.Logger = log.NewNopLogger()
)

// SetLogger sets the go-kit logger used by the Logging endpoint middleware.
func SetLogger(l log.Logger) {
	loggerMu.Lock()
	defer loggerMu.Unlock()
	logger = l
}

func currentLogger() log.Logger {
	loggerMu.RLock()
	defer loggerMu.RUnlock()
	return logger
}

// Error is an error that knows which HTTP status and JSON message to send.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

// NewError creates an Error with the given HTTP status and public message.
func NewError(status int, message string) *Error {
	return &Error{Status: status, Message: message}
}

// Response lets an endpoint control the status code and headers (for example
// Set-Cookie). Endpoints that return any other value get HTTP 200.
type Response struct {
	Status int
	Body   any
	Header http.Header
}

// StatusCode implements go-kit's kithttp.StatusCoder.
func (r Response) StatusCode() int {
	if r.Status == 0 {
		return http.StatusOK
	}
	return r.Status
}

// Headers implements go-kit's kithttp.Headerer.
func (r Response) Headers() http.Header { return r.Header }

// EncodeResponse writes an endpoint response as JSON.
func EncodeResponse(_ context.Context, w http.ResponseWriter, response any) error {
	status := http.StatusOK
	body := response
	if r, ok := response.(Response); ok {
		status = r.StatusCode()
		body = r.Body
		for key, values := range r.Header {
			for _, value := range values {
				w.Header().Add(key, value)
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(body)
}

// EncodeError writes an endpoint or decode error as {"error": "..."}.
func EncodeError(_ context.Context, err error, w http.ResponseWriter) {
	status := http.StatusInternalServerError
	message := "internal server error"
	var httpErr *Error
	if errors.As(err, &httpErr) {
		status = httpErr.Status
		message = httpErr.Message
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

// Logging is endpoint middleware that logs the endpoint name, duration and
// error using the go-kit logger.
func Logging(name string) endpoint.Middleware {
	return func(next endpoint.Endpoint) endpoint.Endpoint {
		return func(ctx context.Context, request any) (any, error) {
			start := time.Now()
			response, err := next(ctx, request)
			keyvals := []any{"endpoint", name, "took", time.Since(start).String()}
			if err != nil {
				keyvals = append(keyvals, "err", err.Error())
			}
			_ = currentLogger().Log(keyvals...)
			return response, err
		}
	}
}

// Handler wires an endpoint into an http.Handler using go-kit's HTTP server.
func Handler(name string, e endpoint.Endpoint, decode kithttp.DecodeRequestFunc) http.Handler {
	return kithttp.NewServer(
		Logging(name)(e),
		decode,
		EncodeResponse,
		kithttp.ServerErrorEncoder(EncodeError),
	)
}
