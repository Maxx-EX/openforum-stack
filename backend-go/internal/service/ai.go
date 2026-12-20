package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/openforum/openforum/backend-go/internal/config"
)

// AIClient talks to the Python AI service. Every call degrades gracefully: when
// the service is down the platform keeps working with dictionary-only
// moderation and SQL-only search.
type AIClient struct {
	cfg     config.AIConfig
	client  *http.Client
	healthy atomic.Bool
	mu      sync.Mutex
	downAt  time.Time
}

// AIResult is the moderation verdict returned by the AI service.
type AIResult struct {
	Action string   `json:"action"`
	Score  float64  `json:"score"`
	Labels []string `json:"labels"`
	Reason string   `json:"reason"`
}

// NewAIClient builds a client.
func NewAIClient(cfg config.AIConfig) *AIClient {
	c := &AIClient{cfg: cfg, client: &http.Client{Timeout: cfg.Timeout}}
	c.healthy.Store(true)
	return c
}

// Enabled reports whether AI features are switched on.
func (c *AIClient) Enabled() bool { return c != nil && c.cfg.Enabled }

// Healthy reports the circuit breaker state.
func (c *AIClient) Healthy() bool { return c != nil && c.healthy.Load() }

func (c *AIClient) post(ctx context.Context, path string, in, out interface{}) error {
	if c == nil || !c.cfg.Enabled {
		return fmt.Errorf("%w: ai service disabled", ErrNotConfigured)
	}
	// Circuit breaker: skip calls for 30s after a connection failure.
	c.mu.Lock()
	if !c.downAt.IsZero() && time.Since(c.downAt) < 30*time.Second {
		c.mu.Unlock()
		return fmt.Errorf("%w: ai service unavailable", ErrNotConfigured)
	}
	c.mu.Unlock()

	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.cfg.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.Token)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		c.trip()
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 500 {
		c.trip()
		return fmt.Errorf("ai service error: %s", resp.Status)
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("ai service rejected request: %s: %s", resp.Status, truncate(string(raw), 200))
	}
	c.reset()
	return json.Unmarshal(raw, out)
}

func (c *AIClient) trip() {
	c.healthy.Store(false)
	c.mu.Lock()
	c.downAt = time.Now()
	c.mu.Unlock()
}

func (c *AIClient) reset() {
	c.healthy.Store(true)
	c.mu.Lock()
	c.downAt = time.Time{}
	c.mu.Unlock()
}

// Moderate classifies a piece of text or media description.
func (c *AIClient) Moderate(ctx context.Context, kind, text string) (AIResult, error) {
	var out AIResult
	err := c.post(ctx, "/v1/moderate", map[string]interface{}{
		"kind": kind, "text": truncate(text, 8000),
	}, &out)
	if err != nil {
		return AIResult{}, err
	}
	return out, nil
}

// Embed returns sentence embeddings for the given texts.
func (c *AIClient) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	var out struct {
		Vectors [][]float32 `json:"vectors"`
	}
	err := c.post(ctx, "/v1/embed", map[string]interface{}{"texts": texts}, &out)
	if err != nil {
		return nil, err
	}
	return out.Vectors, nil
}

// SemanticSearch ranks candidate documents against a query.
func (c *AIClient) SemanticSearch(ctx context.Context, query string, docs []string, topK int) ([]int, []float32, error) {
	var out struct {
		Indices []int     `json:"indices"`
		Scores  []float32 `json:"scores"`
	}
	err := c.post(ctx, "/v1/search", map[string]interface{}{
		"query": query, "documents": docs, "top_k": topK,
	}, &out)
	if err != nil {
		return nil, nil, err
	}
	return out.Indices, out.Scores, nil
}

// Health probes the AI service.
func (c *AIClient) Health(ctx context.Context) error {
	if c == nil || !c.cfg.Enabled {
		return fmt.Errorf("ai service disabled")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.BaseURL+"/healthz", nil)
	if err != nil {
		return err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		c.trip()
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		c.trip()
		return fmt.Errorf("ai service unhealthy: %s", resp.Status)
	}
	c.reset()
	return nil
}
