package provider

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Bound catalog reads so that even an unresponsive gateway cannot keep
// the picker waiting indefinitely.
func ListModels(ctx context.Context, cfg Config) ([]string, error) {
	url, err := endpoint(cfg.BaseURL, "/models")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, errors.New("invalid model catalog URL")
	}
	if key := strings.TrimSpace(cfg.APIKey); key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	r.Header.Set("Accept", "application/json")
	resp, err := client.Do(r)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("model catalog unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("model catalog unavailable")
	}
	var catalog struct{ Data []struct{ ID string } }
	const limit = 4 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(body) > limit || json.Unmarshal(body, &catalog) != nil {
		return nil, errors.New("invalid model catalog")
	}
	var ids []string
	for _, entry := range catalog.Data {
		id := entry.ID
		if len(id) > 256 || strings.IndexFunc(id, unicode.IsControl) >= 0 {
			continue
		}
		if _, err := ParseModel("provider/" + id); err == nil {
			ids = append(ids, id)
		}
		if len(ids) == 4096 {
			break
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids), nil
}
