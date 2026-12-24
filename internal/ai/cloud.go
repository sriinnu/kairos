package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/kairos/internal/config"
)

// Go's verbose HTTP/2 diagnostics can print custom header values, including
// API keys. Use HTTP/1.1 for authenticated traffic only.
var cloudTransport = func() *http.Transport {
	var protocols http.Protocols
	protocols.SetHTTP1(true)
	return &http.Transport{
		Protocols:           &protocols,
		Proxy:               http.ProxyFromEnvironment,
		TLSHandshakeTimeout: 10 * time.Second,
		IdleConnTimeout:     90 * time.Second,
	}
}()

type cloudProvider struct {
	id     config.AIProvider
	model  string
	apiKey string
	client *http.Client
	loc    *time.Location
}

func newCloudProvider(id config.AIProvider, model, key string, loc *time.Location) cloudProvider {
	return cloudProvider{id: id, model: model, apiKey: strings.TrimSpace(key), loc: loc,
		client: &http.Client{
			Transport: cloudTransport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (p *cloudProvider) now() time.Time {
	if p.loc != nil {
		return time.Now().In(p.loc)
	}
	return time.Now()
}

func (p cloudProvider) String() string   { return p.Name() }
func (p cloudProvider) GoString() string { return p.Name() }

func (p *cloudProvider) Name() string {
	switch p.id {
	case config.ProviderOpenAI:
		return "OpenAI"
	case config.ProviderClaude:
		return "Claude"
	case config.ProviderGemini:
		return "Gemini"
	default:
		return "unknown provider"
	}
}

func (p *cloudProvider) probe(ctx context.Context) error {
	return p.request(ctx, nil, nil)
}

// Gemini puts the ID in a single path segment on both GET and POST.
var geminiModelID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

func (p *cloudProvider) request(parent context.Context, payload, result any) error {
	name := p.Name()
	if p.apiKey == "" {
		return fmt.Errorf("%s API key unavailable; check %s or the selected source with kairos config", name, config.APIKeyEnv(p.id))
	}
	for _, ch := range p.apiKey {
		if ch < '!' || ch > '~' {
			return fmt.Errorf("%s API key has invalid characters", name)
		}
	}
	if strings.TrimSpace(p.model) == "" || strings.Contains(p.model, p.apiKey) {
		return fmt.Errorf("invalid %s model", name)
	}
	method, timeout := http.MethodGet, 5*time.Second
	var body []byte
	if payload != nil {
		method, timeout = http.MethodPost, 60*time.Second
		var err error
		body, err = json.Marshal(payload)
		// Block accidental pastes, including keys with JSON escape sequences.
		encodedKey, _ := json.Marshal(p.apiKey)
		if err != nil || bytes.Contains(body, encodedKey[1:len(encodedKey)-1]) {
			return fmt.Errorf("%s request could not be prepared; check the model and prompt", name)
		}
	}

	var endpoint string
	headers := make(http.Header)
	switch p.id {
	case config.ProviderOpenAI:
		endpoint = "https://api.openai.com/v1/models"
		if payload != nil {
			endpoint = "https://api.openai.com/v1/chat/completions"
		}
		headers.Set("Authorization", "Bearer "+p.apiKey)
	case config.ProviderClaude:
		endpoint = "https://api.anthropic.com/v1/models"
		if payload != nil {
			endpoint = "https://api.anthropic.com/v1/messages"
		}
		headers.Set("x-api-key", p.apiKey)
		headers.Set("anthropic-version", "2023-06-01")
	case config.ProviderGemini:
		if !geminiModelID.MatchString(p.model) {
			return errors.New("invalid Gemini model ID")
		}
		endpoint = "https://generativelanguage.googleapis.com/v1beta/models/" + p.model
		if payload != nil {
			endpoint += ":generateContent"
		}
		headers.Set("x-goog-api-key", p.apiKey)
	default:
		return errors.New("unknown AI provider")
	}

	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("%s request could not be prepared", name)
	}
	req.Header = headers
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return requestError(name, ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return statusError(name, resp.StatusCode)
	}
	data, err := readResponse(name, ctx, resp.Body)
	if err != nil {
		return err
	}
	if result == nil {
		if !validModelResponse(p.id, p.model, data) {
			return fmt.Errorf("%s returned an invalid response", name)
		}
		return nil
	}
	if err := json.Unmarshal(data, result); err != nil {
		return fmt.Errorf("%s returned an invalid response", name)
	}
	return nil
}

func (p *cloudProvider) answer(text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("no response from %s", p.Name())
	}
	return strings.ReplaceAll(text, p.apiKey, "[redacted]"), nil
}

// Neither transport errors nor server-supplied status strings and bodies are
// safe to wrap. Keep the error category and known context errors only.
func requestError(name string, ctx context.Context, err error) error {
	var network net.Error
	switch {
	case errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled):
		return fmt.Errorf("%s request cancelled: %w", name, context.Canceled)
	case errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) ||
		errors.As(err, &network) && network.Timeout():
		return fmt.Errorf("%s request timed out: %w", name, context.DeadlineExceeded)
	default:
		return fmt.Errorf("%s request failed; check the network connection", name)
	}
}

func statusError(name string, status int) error {
	switch {
	case status == http.StatusUnauthorized:
		return fmt.Errorf("%s authentication failed (HTTP 401); check the API key", name)
	case status == http.StatusForbidden:
		return fmt.Errorf("%s permission denied (HTTP 403); check model and account access", name)
	case status == http.StatusTooManyRequests:
		return fmt.Errorf("%s rate limit or quota reached (HTTP 429)", name)
	case status >= 500 && status < 600:
		return fmt.Errorf("%s server error (HTTP %d); try again later", name, status)
	default:
		return fmt.Errorf("%s returned HTTP %d", name, status)
	}
}

func readResponse(name string, ctx context.Context, r io.Reader) ([]byte, error) {
	const limit = 8 << 20
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, requestError(name, ctx, err)
	}
	if len(data) > limit {
		return nil, fmt.Errorf("%s response too large", name)
	}
	return data, nil
}
