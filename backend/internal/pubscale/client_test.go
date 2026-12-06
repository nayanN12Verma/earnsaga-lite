package pubscale

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := NewClient("app-1", "key-1")
	client.endpoint = server.URL
	return client
}

func TestFetchSandboxSendsSandboxFlagAndMarksOffers(t *testing.T) {
	var bodies []map[string]any
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("App-Id") != "app-1" || r.Header.Get("Pub-Key") != "key-1" {
			t.Errorf("missing credentials headers")
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodies = append(bodies, body)
		_, _ = w.Write([]byte(`{"offers":[{"id":"1","name":"Quiz"}],"total":1}`))
	})

	live, err := client.FetchAll(context.Background())
	if err != nil {
		t.Fatalf("FetchAll: %v", err)
	}
	sandbox, err := client.FetchSandbox(context.Background())
	if err != nil {
		t.Fatalf("FetchSandbox: %v", err)
	}

	if len(bodies) != 2 {
		t.Fatalf("requests = %d, want 2", len(bodies))
	}
	if _, present := bodies[0]["sandbox"]; present {
		t.Errorf("live request must not contain sandbox flag: %v", bodies[0])
	}
	if bodies[1]["sandbox"] != true {
		t.Errorf("sandbox request must contain sandbox=true: %v", bodies[1])
	}
	if live[0].Sandbox {
		t.Errorf("live offer must not be marked sandbox")
	}
	if !sandbox[0].Sandbox {
		t.Errorf("sandbox offer must be marked sandbox")
	}
}
