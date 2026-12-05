package offers

import (
	"net/http/httptest"
	"testing"
)

func TestPaginationDefaultsAndLimits(t *testing.T) {
	request := httptest.NewRequest("GET", "/api/offers", nil)
	page, limit, err := pagination(request)
	if err != nil {
		t.Fatal(err)
	}
	if page != 1 || limit != 12 {
		t.Fatalf("defaults = page %d, limit %d; want page 1, limit 12", page, limit)
	}

	request = httptest.NewRequest("GET", "/api/offers?page=3&limit=50", nil)
	page, limit, err = pagination(request)
	if err != nil {
		t.Fatal(err)
	}
	if page != 3 || limit != 50 {
		t.Fatalf("parsed = page %d, limit %d; want page 3, limit 50", page, limit)
	}
}

func TestPaginationRejectsInvalidValues(t *testing.T) {
	tests := []string{
		"/api/offers?page=0",
		"/api/offers?page=invalid",
		"/api/offers?limit=0",
		"/api/offers?limit=51",
		"/api/offers?limit=invalid",
	}
	for _, path := range tests {
		t.Run(path, func(t *testing.T) {
			request := httptest.NewRequest("GET", path, nil)
			if _, _, err := pagination(request); err == nil {
				t.Fatal("pagination accepted invalid query")
			}
		})
	}
}
