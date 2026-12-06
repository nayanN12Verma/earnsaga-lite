package httpkit

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func decodeNothing(context.Context, *http.Request) (any, error) { return nil, nil }

func serve(t *testing.T, h http.Handler) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	return rec
}

func TestPlainResponseIsJSON200(t *testing.T) {
	h := Handler("test", func(context.Context, any) (any, error) {
		return map[string]string{"hello": "world"}, nil
	}, decodeNothing)
	rec := serve(t, h)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"hello":"world"`) {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("content type = %q", rec.Header().Get("Content-Type"))
	}
}

func TestResponseControlsStatusAndHeaders(t *testing.T) {
	h := Handler("test", func(context.Context, any) (any, error) {
		header := http.Header{}
		header.Add("Set-Cookie", "a=b")
		return Response{Status: http.StatusAccepted, Header: header, Body: map[string]string{"status": "accepted"}}, nil
	}, decodeNothing)
	rec := serve(t, h)
	if rec.Code != http.StatusAccepted || rec.Header().Get("Set-Cookie") != "a=b" {
		t.Fatalf("got %d, cookie=%q", rec.Code, rec.Header().Get("Set-Cookie"))
	}
}

func TestTypedErrorKeepsStatusAndMessage(t *testing.T) {
	h := Handler("test", func(context.Context, any) (any, error) {
		return nil, NewError(http.StatusConflict, "already started")
	}, decodeNothing)
	rec := serve(t, h)
	if rec.Code != http.StatusConflict || strings.TrimSpace(rec.Body.String()) != `{"error":"already started"}` {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
}

func TestUnknownErrorHidesDetails(t *testing.T) {
	h := Handler("test", func(context.Context, any) (any, error) {
		return nil, errors.New("password=secret db exploded")
	}, decodeNothing)
	rec := serve(t, h)
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
}

func TestDecodeErrorIsReturnedAsJSON(t *testing.T) {
	h := Handler("test", func(context.Context, any) (any, error) {
		t.Fatal("endpoint must not run when decoding fails")
		return nil, nil
	}, func(context.Context, *http.Request) (any, error) {
		return nil, NewError(http.StatusBadRequest, "bad input")
	})
	rec := serve(t, h)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "bad input") {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
}
