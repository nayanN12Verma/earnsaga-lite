package pubscale

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const offersEndpoint = "https://api-ow.pubscale.com/v1/offer/api"

type Money struct {
	Currency string  `json:"cur"`
	Amount   float64 `json:"amt"`
}

type Creative struct {
	IconURL string `json:"ic_url"`
}

type Description struct {
	Raw string `json:"raw"`
}

type GeoTargeting struct {
	Include []string `json:"include"`
	Exclude []string `json:"exclude"`
}

type Cap struct {
	Duration string `json:"dur"`
	Limit    int    `json:"lim"`
}

type Goal struct {
	ID           string `json:"id"`
	GoalValue    string `json:"gl_val"`
	Title        string `json:"ttl"`
	Instructions string `json:"instr"`
	Payout       Money  `json:"pyt"`
	InAppPayout  Money  `json:"inapp_pyt"`
	Order        int    `json:"ord"`
}

type Offer struct {
	ID            string       `json:"id"`
	UpdatedUnix   int64        `json:"upd_ts"`
	OfferType     string       `json:"off_type"`
	PackageID     string       `json:"s_id"`
	Name          string       `json:"name"`
	LandingURL    string       `json:"lp_url"`
	Payout        Money        `json:"pyt"`
	InAppPayout   Money        `json:"inapp_pyt"`
	Creatives     Creative     `json:"crtvs"`
	Description   Description  `json:"desc"`
	Categories    []string     `json:"ctg"`
	Goals         []Goal       `json:"gls"`
	TrackingURL   string       `json:"trk_url"`
	TrackingBase  string       `json:"trk_url_base"`
	GeoTargeting  GeoTargeting `json:"geo_tgt"`
	OS            string       `json:"os"`
	ConversionCap *Cap         `json:"conversion_cap"`
	ClickCap      *Cap         `json:"click_cap"`
	// Sandbox is set by our client for offers fetched with {"sandbox": true}.
	Sandbox bool `json:"-"`
	raw     json.RawMessage
}

func (o Offer) RawJSON() []byte {
	return o.raw
}

type offersResponse struct {
	Offers []Offer `json:"offers"`
	Total  int     `json:"total"`
}

type Client struct {
	httpClient *http.Client
	appID      string
	pubKey     string
	endpoint   string
	pageSize   int
}

func NewClient(appID, pubKey string) *Client {
	return &Client{
		httpClient: &http.Client{Timeout: 30 * time.Second},
		appID:      appID,
		pubKey:     pubKey,
		endpoint:   offersEndpoint,
		pageSize:   1000,
	}
}

// WithEndpoint points the client at another URL (used by tests with a fake server).
func (c *Client) WithEndpoint(endpoint string) *Client {
	c.endpoint = endpoint
	return c
}

// FetchAll returns the normal (live) offer inventory.
func (c *Client) FetchAll(ctx context.Context) ([]Offer, error) {
	return c.fetch(ctx, false)
}

// FetchSandbox returns PubScale's sandbox test offers. Their tracking links
// carry sandbox=true, so clicks and callbacks can be tested end to end.
func (c *Client) FetchSandbox(ctx context.Context) ([]Offer, error) {
	return c.fetch(ctx, true)
}

func (c *Client) fetch(ctx context.Context, sandbox bool) ([]Offer, error) {
	if c.appID == "" || c.pubKey == "" {
		return nil, fmt.Errorf("PubScale App ID and Pub-Key are required")
	}

	var all []Offer
	for page := 1; ; page++ {
		offers, err := c.fetchPage(ctx, page, sandbox)
		if err != nil {
			return nil, err
		}
		if len(offers) == 0 {
			break
		}
		all = append(all, offers...)
		if len(offers) < c.pageSize {
			break
		}
	}
	return all, nil
}

func (c *Client) fetchPage(ctx context.Context, page int, sandbox bool) ([]Offer, error) {
	payload := map[string]any{"page": page, "size": c.pageSize}
	if sandbox {
		payload["sandbox"] = true
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode PubScale request: %w", err)
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create PubScale request: %w", err)
	}
	request.Header.Set("App-Id", c.appID)
	request.Header.Set("Pub-Key", c.pubKey)
	request.Header.Set("Content-Type", "application/json")

	response, err := c.httpClient.Do(request)
	if err != nil {
		return nil, fmt.Errorf("call PubScale offers API page %d: %w", page, err)
	}
	defer response.Body.Close()

	responseBody, err := io.ReadAll(io.LimitReader(response.Body, 20<<20))
	if err != nil {
		return nil, fmt.Errorf("read PubScale response page %d: %w", page, err)
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("PubScale offers API page %d returned HTTP %s: %s", page, response.Status, string(responseBody))
	}

	var result offersResponse
	if err := json.Unmarshal(responseBody, &result); err != nil {
		return nil, fmt.Errorf("decode PubScale response page %d: %w", page, err)
	}
	for index := range result.Offers {
		rawOffer, err := json.Marshal(result.Offers[index])
		if err != nil {
			return nil, fmt.Errorf("encode PubScale offer page %d: %w", page, err)
		}
		result.Offers[index].Sandbox = sandbox
		result.Offers[index].raw = rawOffer
	}
	return result.Offers, nil
}

func UnixTime(value int64) *time.Time {
	if value <= 0 {
		return nil
	}
	timestamp := time.Unix(value, 0).UTC()
	return &timestamp
}
