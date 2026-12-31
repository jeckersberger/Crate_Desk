// Package routing plans drives with openrouteservice (HeiGIT, Heidelberg).
package routing

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jeckersberger/EquipFlow/services/transport/internal/domain"
)

// DefaultBaseURL hosts address search and routing under one key.
const DefaultBaseURL = "https://api.heigit.org"

// notRoutable are the answers of openrouteservice for places without a road
// nearby (2010) and for unconnected places (2009).
var notRoutable = map[int]bool{2009: true, 2010: true}

// Client sends only the two addresses and the key, nothing about the tour.
type Client struct {
	baseURL string
	http    *http.Client
}

// New creates a client; the base URL comes from the server configuration only.
func New(baseURL string) *Client {
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), http: &http.Client{
		Timeout:       6 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Check implements domain.RoutePlanner with one harmless search.
func (c *Client) Check(ctx context.Context, key string) error {
	_, err := c.find(ctx, key, "Berlin")
	return err
}

// Plan implements domain.RoutePlanner.
func (c *Client) Plan(ctx context.Context, key, from, to string, truck bool) (*domain.Route, error) {
	// Stay below the write timeout of the server.
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	type found struct {
		place *domain.Place
		err   error
	}
	target := make(chan found, 1)
	go func() {
		place, err := c.find(ctx, key, to)
		target <- found{place, err}
	}()
	start, err := c.find(ctx, key, from)
	end := <-target
	switch {
	case err != nil:
		return nil, err
	case end.err != nil:
		return nil, end.err
	case start == nil:
		return nil, domain.ErrRouteStartUnknown
	case end.place == nil:
		return nil, domain.ErrRouteTargetUnknown
	}
	return c.drive(ctx, key, *start, *end.place, truck)
}

// find returns nil if the service does not know the address.
func (c *Client) find(ctx context.Context, key, address string) (*domain.Place, error) {
	query := url.Values{"text": {address}, "size": {"1"}, "lang": {"de"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/pelias/v1/search?"+query.Encode(), nil)
	if err != nil {
		return nil, domain.ErrRouteUnavailable
	}
	var reply struct {
		Features *[]struct {
			Geometry struct {
				Coordinates []float64 `json:"coordinates"`
			} `json:"geometry"`
			Properties struct {
				Label string `json:"label"`
				Layer string `json:"layer"`
			} `json:"properties"`
		} `json:"features"`
	}
	if status, err := c.send(req, key, &reply); err != nil || status != http.StatusOK || reply.Features == nil {
		return nil, orUnavailable(err)
	}
	if len(*reply.Features) == 0 {
		return nil, nil
	}
	hit := (*reply.Features)[0]
	if len(hit.Geometry.Coordinates) < 2 {
		return nil, domain.ErrRouteUnavailable
	}
	layer := hit.Properties.Layer
	return &domain.Place{
		Label: hit.Properties.Label, Lon: hit.Geometry.Coordinates[0], Lat: hit.Geometry.Coordinates[1],
		Exact: layer == "address" || layer == "venue" || layer == "street",
	}, nil
}

func (c *Client) drive(ctx context.Context, key string, from, to domain.Place, truck bool) (*domain.Route, error) {
	profile := "driving-car"
	if truck {
		profile = "driving-hgv"
	}
	body, err := json.Marshal(map[string]interface{}{
		"coordinates": [][2]float64{{from.Lon, from.Lat}, {to.Lon, to.Lat}}, "instructions": false, "geometry": false,
	})
	if err != nil {
		return nil, domain.ErrRouteUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/openrouteservice/v2/directions/"+profile, bytes.NewReader(body))
	if err != nil {
		return nil, domain.ErrRouteUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	var reply struct {
		Routes []struct {
			// The service omits distance and duration when both are zero.
			Summary *struct {
				Distance float64 `json:"distance"` // metres
				Duration float64 `json:"duration"` // seconds
			} `json:"summary"`
		} `json:"routes"`
		Error struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	status, err := c.send(req, key, &reply)
	switch {
	case err != nil:
		return nil, err
	case notRoutable[reply.Error.Code]:
		return nil, domain.ErrNoRoute
	case status != http.StatusOK || len(reply.Routes) == 0 || reply.Routes[0].Summary == nil:
		return nil, domain.ErrRouteUnavailable
	}
	summary := reply.Routes[0].Summary
	return &domain.Route{
		From: from, To: to, DistanceKm: math.Round(summary.Distance/100) / 10, Minutes: int(math.Ceil(summary.Duration / 60)),
	}, nil
}

// send adds the key and translates everything the user can act on.
func (c *Client) send(req *http.Request, key string, reply interface{}) (int, error) {
	req.Header.Set("Authorization", key)
	req.Header.Set("Accept", "application/json, application/geo+json")
	req.Header.Set("User-Agent", "CrateDesk")
	res, err := c.http.Do(req)
	if err != nil {
		return 0, domain.ErrRouteUnavailable
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return 0, domain.ErrRouteKeyRejected
	case http.StatusTooManyRequests:
		return 0, domain.ErrRouteLimit
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(reply) != nil {
		return 0, domain.ErrRouteUnavailable
	}
	return res.StatusCode, nil
}

func orUnavailable(err error) error {
	if err != nil {
		return err
	}
	return domain.ErrRouteUnavailable
}

var _ domain.RoutePlanner = (*Client)(nil)
