package offers

import (
	"testing"

	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/pubscale"
)

func TestOfferIsActive(t *testing.T) {
	tests := []struct {
		name   string
		offer  pubscale.Offer
		active bool
	}{
		{
			name: "tracking url and goal without cap",
			offer: pubscale.Offer{
				TrackingURL: "https://example.com/track",
				Goals:       []pubscale.Goal{{ID: "goal-1"}},
			},
			active: true,
		},
		{
			name: "missing tracking url",
			offer: pubscale.Offer{
				Goals: []pubscale.Goal{{ID: "goal-1"}},
			},
			active: false,
		},
		{
			name: "missing goals",
			offer: pubscale.Offer{
				TrackingURL: "https://example.com/track",
			},
			active: false,
		},
		{
			name: "exhausted conversion cap",
			offer: pubscale.Offer{
				TrackingURL:   "https://example.com/track",
				Goals:         []pubscale.Goal{{ID: "goal-1"}},
				ConversionCap: &pubscale.Cap{Limit: 0},
			},
			active: false,
		},
		{
			name: "available conversion cap",
			offer: pubscale.Offer{
				TrackingURL:   "https://example.com/track",
				Goals:         []pubscale.Goal{{ID: "goal-1"}},
				ConversionCap: &pubscale.Cap{Limit: 1},
			},
			active: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := offerIsActive(test.offer); got != test.active {
				t.Fatalf("offerIsActive() = %v, want %v", got, test.active)
			}
		})
	}
}
