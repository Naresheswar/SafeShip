package day5

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
)

var ErrNoData = errors.New("prometheus returned no data")

type Client struct {
	BaseURL string
	HTTP    *http.Client
}

type response struct {
	Data struct {
		Result []struct {
			Value [2]any `json:"value"`
		} `json:"result"`
	} `json:"data"`
}

func (c Client) Query(ctx context.Context, promQL string) (float64, error) {
	endpoint := c.BaseURL + "/api/v1/query?query=" + url.QueryEscape(promQL)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, fmt.Errorf("building request: %w", err)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, fmt.Errorf("querying prometheus: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("prometheus returned %s", resp.Status)
	}
	var body response
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return 0, fmt.Errorf("decoding response: %w", err)
	}
	if len(body.Data.Result) == 0 {
		return 0, ErrNoData
	}
	text, ok := body.Data.Result[0].Value[1].(string)
	if !ok {
		return 0, errors.New("prometheus value is not a string")
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return 0, fmt.Errorf("parsing value: %w", err)
	}
	if math.IsNaN(value) {
		return 0, ErrNoData
	}
	return value, nil
}
