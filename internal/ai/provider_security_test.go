package ai

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kairos/internal/config"
)

type securityTransport func(*http.Request) (*http.Response, error)

func (f securityTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func responseForSecurityTest(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

type keyEchoReader struct{ key string }

func (r keyEchoReader) Read([]byte) (int, error) { return 0, errors.New(r.key) }
func (r keyEchoReader) Close() error             { return nil }

func TestCloudCredentialSecurity(t *testing.T) {
	const key = "sentinel-private-key-do-not-log"
	for _, tc := range []struct {
		provider config.AIProvider
		env      string
		host     string
		getPath  string
		postPath string
		header   string
		value    string
		success  string
	}{
		{config.ProviderOpenAI, "OPENAI_API_KEY", "api.openai.com", "/v1/models", "/v1/chat/completions", "Authorization", "Bearer " + key, `{"choices":[{"message":{"content":"` + key + `"}}]}`},
		{config.ProviderClaude, "ANTHROPIC_API_KEY", "api.anthropic.com", "/v1/models", "/v1/messages", "x-api-key", key, `{"content":[{"text":"` + key + `"}]}`},
		{config.ProviderGemini, "GEMINI_API_KEY", "generativelanguage.googleapis.com", "/v1beta/models/test-model", "/v1beta/models/test-model:generateContent", "x-goog-api-key", key, `{"candidates":[{"content":{"parts":[{"text":"` + key + `"}]}}]}`},
	} {
		t.Run(string(tc.provider), func(t *testing.T) {
			t.Setenv(tc.env, key)
			cfg := &config.Config{AIProvider: tc.provider, OpenAIModel: "test-model", ClaudeModel: "test-model", GeminiModel: "test-model"}
			s := NewAIService(cfg)
			if err := s.Initialize(); err != nil {
				t.Fatal(err)
			}
			var client *http.Client
			switch p := s.provider.(type) {
			case *OpenAIProvider:
				client = p.client
			case *ClaudeProvider:
				client = p.client
			case *GeminiProvider:
				client = p.client
			default:
				t.Fatal("unexpected provider")
			}
			if strings.Contains(fmt.Sprintf("%+v %#v", s.provider, s.provider), key) {
				t.Fatal("provider debug formatting disclosed key")
			}
			checkRequest := func(req *http.Request) {
				t.Helper()
				if req.URL.Scheme != "https" || req.URL.Host != tc.host ||
					req.URL.RawQuery != "" || strings.Contains(req.URL.String(), key) ||
					req.Header.Get(tc.header) != tc.value {
					t.Fatal("credential missing from intended header or unsafe request URL/destination")
				}
				if tc.provider == config.ProviderClaude && req.Header.Get("anthropic-version") != "2023-06-01" {
					t.Fatal("missing or incorrect Anthropic version")
				}
				for _, h := range []string{"Authorization", "x-api-key", "x-goog-api-key"} {
					if h != tc.header && req.Header.Get(h) != "" {
						t.Fatal("unexpected auth header")
					}
				}
				deadline, ok := req.Context().Deadline()
				max := 60 * time.Second
				if req.Method == http.MethodGet {
					max = 5 * time.Second
				}
				if !ok || time.Until(deadline) <= 0 || time.Until(deadline) > max {
					t.Fatal("missing or invalid request deadline")
				}
				switch req.Method {
				case http.MethodGet:
					if req.URL.Path != tc.getPath {
						t.Fatal("wrong authenticated probe endpoint")
					}
				case http.MethodPost:
					if req.URL.Path != tc.postPath {
						t.Fatal("wrong generation endpoint")
					}
					payload, err := io.ReadAll(req.Body)
					if err != nil || strings.Contains(string(payload), key) {
						t.Fatal("key leaked into request body")
					}
				}
			}
			var methods []string
			client.Transport = securityTransport(func(req *http.Request) (*http.Response, error) {
				checkRequest(req)
				methods = append(methods, req.Method)
				if req.Method == http.MethodGet {
					if tc.provider == config.ProviderGemini {
						return responseForSecurityTest(200, `{"name":"models/test-model","version":"001"}`), nil
					}
					return responseForSecurityTest(200, `{"data":[{"id":"test-model"}]}`), nil
				}
				return responseForSecurityTest(http.StatusOK, tc.success), nil
			})
			if !s.IsAvailable() {
				t.Fatal("environment-only key did not reach provider")
			}
			out, err := s.provider.Ask(t.Context(), "test question", &WorkContext{})
			if err != nil || out != "[redacted]" {
				t.Fatal("key echoed in successful response or request failed")
			}
			if strings.Join(methods, ",") != "GET,POST" {
				t.Fatal("probe or generation request missing")
			}
			for status, reason := range map[int]string{401: "authentication", 403: "permission", 429: "rate limit", 500: "server error", 503: "server error"} {
				client.Transport = securityTransport(func(req *http.Request) (*http.Response, error) {
					checkRequest(req)
					return responseForSecurityTest(status, "upstream echoed "+key), nil
				})
				if _, err := s.Connect(t.Context()); err == nil || !strings.Contains(err.Error(), reason) || strings.Contains(err.Error(), key) || s.IsAvailable() {
					t.Fatal("failed probe reported available or lost its safe diagnostic")
				}
				if _, err := s.provider.Ask(t.Context(), "test", &WorkContext{}); err == nil ||
					strings.Contains(err.Error(), key) || !strings.Contains(err.Error(), strconv.Itoa(status)) {
					t.Fatal("unsafe or missing HTTP status error")
				}
			}
			client.Transport = securityTransport(func(req *http.Request) (*http.Response, error) {
				checkRequest(req)
				return nil, errors.New("transport echoed " + key)
			})
			if _, err := s.provider.Ask(t.Context(), "test", &WorkContext{}); err == nil || strings.Contains(err.Error(), key) {
				t.Fatal("transport error leaked key")
			}
			client.Transport = securityTransport(func(req *http.Request) (*http.Response, error) {
				checkRequest(req)
				return &http.Response{StatusCode: 200, Body: keyEchoReader{key}}, nil
			})
			if _, err := s.provider.Ask(t.Context(), "test", &WorkContext{}); err == nil || strings.Contains(err.Error(), key) {
				t.Fatal("body read error leaked key")
			}
			client.Transport = securityTransport(func(req *http.Request) (*http.Response, error) {
				checkRequest(req)
				return responseForSecurityTest(200, key), nil
			})
			if _, err := s.provider.Ask(t.Context(), "test", &WorkContext{}); err == nil || strings.Contains(err.Error(), key) {
				t.Fatal("parse error leaked key")
			}
			for _, bad := range []string{"", "null", "{}", key, `{"error":"private"}`, tc.success} {
				client.Transport = securityTransport(func(req *http.Request) (*http.Response, error) {
					return responseForSecurityTest(200, bad), nil
				})
				if _, err := s.Connect(t.Context()); err == nil || strings.Contains(err.Error(), key) {
					t.Fatal("invalid probe succeeded or leaked data")
				}
			}
			for _, bad := range []string{"", "{}", "null", strings.ReplaceAll(tc.success, key, "  ")} {
				client.Transport = securityTransport(func(req *http.Request) (*http.Response, error) {
					return responseForSecurityTest(200, bad), nil
				})
				if answer, err := s.provider.Ask(t.Context(), "test", &WorkContext{}); err == nil || answer != "" {
					t.Fatal("empty response accepted")
				}
			}
			for _, cause := range []error{context.DeadlineExceeded, context.Canceled} {
				client.Transport = securityTransport(func(req *http.Request) (*http.Response, error) {
					return nil, fmt.Errorf("%s: %w", key, cause)
				})
				if _, err := s.provider.Ask(t.Context(), "test", &WorkContext{}); !errors.Is(err, cause) || strings.Contains(err.Error(), key) {
					t.Fatal("unsafe or inaccurate context error")
				}
			}
			for _, status := range []int{301, 302, 303, 307, 308} {
				attempts := 0
				client.Transport = securityTransport(func(req *http.Request) (*http.Response, error) {
					attempts++
					checkRequest(req)
					resp := responseForSecurityTest(status, "")
					resp.Header.Set("Location", "https://untrusted.invalid/capture")
					return resp, nil
				})
				if s.IsAvailable() {
					t.Fatal("redirect probe accepted")
				}
				if _, err := s.provider.Ask(t.Context(), "test", &WorkContext{}); err == nil || attempts != 2 {
					t.Fatal("redirect followed, or generation accepted redirect")
				}
			}
		})
	}
}

func TestProviderAvailability(t *testing.T) {
	for _, id := range []config.AIProvider{config.ProviderOpenAI, config.ProviderClaude, config.ProviderGemini, config.ProviderOllama} {
		t.Run(string(id), func(t *testing.T) {
			var client *http.Client
			var probe func(context.Context) error
			if id == config.ProviderOllama {
				local := NewOllamaProvider("http://localhost:11434", "test-model", time.UTC)
				client, probe = local.client, local.probe
			} else {
				cloud := newCloudProvider(id, "test-model", "synthetic-only", time.UTC)
				client, probe = cloud.client, cloud.probe
			}
			for name, bad := range map[string]string{
				"maintenance":         `{"maintenance":true}`,
				"null list":           `{"data":null}`,
				"empty list":          `{"data":[]}`,
				"blank ID":            `{"data":[{"id":"  "}]}`,
				"missing ID":          `{"data":[{"id":"test-model"},{}]}`,
				"wrong model":         `{"name":"models/other"}`,
				"no installed models": `{"models":[]}`,
				"blank tag":           `{"models":[{"name":""}]}`,
				"generation":          `{"response":"offline","done":true}`,
				"error with metadata": `{"data":[{"id":"test-model"}],"name":"models/test-model","models":[{"name":"test-model"}],"error":"synthetic-only"}`,
			} {
				client.Transport = securityTransport(func(*http.Request) (*http.Response, error) {
					return responseForSecurityTest(http.StatusOK, bad), nil
				})
				if err := probe(t.Context()); err == nil || strings.Contains(err.Error(), "synthetic-only") {
					t.Errorf("%s: probe accepted invalid model metadata or exposed the response", name)
				}
			}
			client.Transport = securityTransport(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Body: keyEchoReader{"synthetic-only"}}, nil
			})
			if err := probe(t.Context()); err == nil || strings.Contains(err.Error(), "synthetic-only") {
				t.Fatal("probe ignored or disclosed a response read failure")
			}
		})
	}
}

func TestRejectUnsafeCloudInputBeforeSending(t *testing.T) {
	const key = "test-token-with-&-escaping"
	for _, model := range []string{"", ".", "..", "models/a", "a/../b", "x%2Fy", "https://other.invalid", "x:generateContent", "x?k", "x#f", "a\nb", key} {
		p := NewGeminiProvider(model, key, time.UTC)
		p.client.Transport = securityTransport(func(*http.Request) (*http.Response, error) {
			t.Fatal("unsafe model reached transport")
			return nil, nil
		})
		if p.probe(t.Context()) == nil {
			t.Fatal("unsafe probe accepted")
		}
		if _, err := p.Ask(t.Context(), "test", &WorkContext{}); err == nil || strings.Contains(err.Error(), key) {
			t.Fatal("unsafe model accepted or printed")
		}
	}
	for _, id := range []config.AIProvider{config.ProviderOpenAI, config.ProviderClaude, config.ProviderGemini, "invalid"} {
		p := newCloudProvider(id, "safe-model", key, time.UTC)
		p.client.Transport = securityTransport(func(*http.Request) (*http.Response, error) {
			t.Fatal("unexpected authenticated request")
			return nil, nil
		})
		if err := p.request(t.Context(), []string{"pasted " + key}, nil); err == nil || strings.Contains(err.Error(), key) {
			t.Fatal("accepted credential in prompt")
		}
		if id == "invalid" && p.probe(t.Context()) == nil {
			t.Fatal("unknown provider accepted")
		}
		p.apiKey = key + "invalid\r\nheader"
		if p.probe(t.Context()) == nil {
			t.Fatal("accepted invalid header value")
		}
	}
}

func TestLazyConcurrentServiceAndOfflineAnswers(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "")
	cfg := &config.Config{AIProvider: config.ProviderOpenAI, OpenAIModel: "test"}
	s := NewAIService(cfg)
	if s.provider != nil {
		t.Fatal("creating a service eagerly resolved credentials")
	}
	var group sync.WaitGroup
	for range 16 {
		group.Go(func() {
			answer, err := s.Ask("hours left", &WorkContext{RemainingHours: 2, RemainingDays: 1})
			if err != nil || !strings.Contains(answer, "2.00 hours remaining") {
				t.Error("missing rule-based answer")
			}
		})
	}
	group.Wait()
	t.Setenv("OPENAI_API_KEY", "synthetic-failed")
	s = NewAIService(cfg)
	if err := s.Initialize(); err != nil {
		t.Fatal(err)
	}
	p := s.provider.(*OpenAIProvider)
	p.client.Transport = securityTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet {
			t.Error("generation attempted after failed authentication")
		}
		return responseForSecurityTest(403, "private upstream text"), nil
	})
	if out, err := s.Ask("hours today", &WorkContext{TodayHours: 3}); err != nil || !strings.Contains(out, "3.00 hours today") {
		t.Fatal("auth failure did not preserve fallback")
	}
}

func TestOllamaErrorsAreSanitized(t *testing.T) {
	p := NewOllamaProvider("http://localhost:11434", "test", time.UTC)
	const private = "synthetic-upstream-text"
	for _, status := range []int{200, 401, 403, 503} {
		p.client.Transport = securityTransport(func(req *http.Request) (*http.Response, error) {
			return responseForSecurityTest(status, private), nil
		})
		if status != 200 && p.probe(t.Context()) == nil {
			t.Fatal("failed Ollama probe reported available")
		}
		if _, err := p.Ask(t.Context(), "test", &WorkContext{}); err == nil || strings.Contains(err.Error(), private) {
			t.Fatal("unsafe Ollama error")
		}
	}
}

func TestMissingKeyAndLocalProviderDoNotUseCloud(t *testing.T) {
	for _, env := range []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "GEMINI_API_KEY"} {
		t.Setenv(env, "")
	}
	for _, p := range []Provider{
		NewOpenAIProvider("test", "", time.UTC),
		NewClaudeProvider("test", "", time.UTC),
		NewGeminiProvider("test", "", time.UTC),
	} {
		// If missing-key handling regresses, a test transport catches any request.
		var client *http.Client
		switch v := p.(type) {
		case *OpenAIProvider:
			client = v.client
		case *ClaudeProvider:
			client = v.client
		case *GeminiProvider:
			client = v.client
		}
		client.Transport = securityTransport(func(*http.Request) (*http.Response, error) {
			t.Fatal("network attempted with missing key")
			return nil, errors.New("unexpected request")
		})
		if p.probe(t.Context()) == nil {
			t.Fatal("missing key reported available")
		}
		if _, err := p.Ask(t.Context(), "test", &WorkContext{}); err == nil {
			t.Fatal("missing key accepted")
		}
	}
	s := NewAIService(&config.Config{AIProvider: config.ProviderOllama, OllamaURL: "http://localhost:11434", CredentialStore: true})
	if err := s.Initialize(); err != nil {
		t.Fatal(err)
	}
	p, ok := s.provider.(*OllamaProvider)
	if !ok {
		t.Fatal("local provider changed")
	}
	p.client.Transport = securityTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "localhost:11434" || req.Header.Get("Authorization") != "" ||
			req.Header.Get("x-api-key") != "" || req.Header.Get("x-goog-api-key") != "" {
			t.Fatal("local provider attempted cloud auth")
		}
		if req.Method == http.MethodGet && req.URL.Path == "/api/tags" {
			return responseForSecurityTest(200, `{"models":[{"name":"llama3.2:latest"}]}`), nil
		}
		return responseForSecurityTest(200, `{"response":"local","done":true}`), nil
	})
	if out, err := s.Ask("test", &WorkContext{}); err != nil || out != "local" {
		t.Fatal("local provider no longer works")
	}
}

func TestSavedOllamaHTTPBlockedBeforeTransport(t *testing.T) {
	service := NewAIService(&config.Config{
		AIProvider: config.ProviderOllama, OllamaURL: "http://old.example:11434", OllamaModel: "test",
	})
	if err := service.Initialize(); err != nil {
		t.Fatal(err)
	}
	p := service.provider.(*OllamaProvider)
	p.client.Transport = securityTransport(func(r *http.Request) (*http.Response, error) {
		t.Errorf("unexpected %s request to remote HTTP server", r.Method)
		return responseForSecurityTest(200, "{}"), nil
	})
	_, probeErr := service.Connect(t.Context())
	_, askErr := p.Ask(t.Context(), "test", &WorkContext{})
	for _, err := range []error{probeErr, askErr} {
		if err == nil || !strings.Contains(err.Error(), "HTTPS") || strings.Contains(err.Error(), "old.example") {
			t.Errorf("expected safe recovery guidance, got %v", err)
		}
	}
}

func TestOllamaHTTPStaysOnLoopback(t *testing.T) {
	p := NewOllamaProvider("http://localhost:11434", "test", time.UTC)
	if p.client.Transport != ollamaLocalTransport || ollamaLocalTransport.Proxy != nil {
		t.Fatal("local Ollama must use direct loopback connections")
	}
	for address, local := range map[string]bool{
		"127.0.0.1:11434": true, "[::1]:11434": true,
		"192.0.2.1:11434": false, "[2001:db8::1]:11434": false,
	} {
		if err := ollamaLocalDialer.Control("tcp", address, nil); (err == nil) != local {
			t.Errorf("socket check for %s: %v", address, err)
		}
	}
}

func TestOllamaRemoteHTTPS(t *testing.T) {
	p := NewOllamaProvider("https://models.example/ollama", "test", time.UTC)
	if p.client.Transport == ollamaLocalTransport {
		t.Fatal("HTTPS must allow remote connections")
	}
	p.client.Transport = securityTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case "https://models.example/ollama/api/tags":
			return responseForSecurityTest(200, `{"models":[{"name":"test"}]}`), nil
		case "https://models.example/ollama/api/generate":
			return responseForSecurityTest(200, `{"response":"ok","done":true}`), nil
		}
		t.Fatalf("unexpected destination %v", r.URL)
		return nil, nil
	})
	if err := p.probe(t.Context()); err != nil {
		t.Fatal(err)
	}
	if answer, err := p.Ask(t.Context(), "test", &WorkContext{}); err != nil || answer != "ok" {
		t.Fatalf("remote HTTPS: %q, %v", answer, err)
	}
}

func TestOllamaRefusesCredentialURLs(t *testing.T) {
	for _, base := range []string{"https://synthetic@local.invalid", "http://localhost:11434?value=synthetic", "file:///tmp/other"} {
		p := NewOllamaProvider(base, "test", time.UTC)
		p.client.Transport = securityTransport(func(*http.Request) (*http.Response, error) {
			t.Fatal("unsafe URL reached transport")
			return nil, nil
		})
		if err := p.probe(t.Context()); err == nil || strings.Contains(err.Error(), "synthetic") {
			t.Fatal("unsafe Ollama URL probe")
		}
		if _, err := p.Ask(t.Context(), "test", &WorkContext{}); err == nil || strings.Contains(err.Error(), "synthetic") {
			t.Fatal("unsafe Ollama generation")
		}
	}
}

func TestOllamaRefusesRedirects(t *testing.T) {
	for _, code := range []int{301, 302, 303, 307, 308} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			p := NewOllamaProvider("http://localhost:11434", "test", time.UTC)
			var requests []string
			p.client.Transport = securityTransport(func(r *http.Request) (*http.Response, error) {
				requests = append(requests, r.Method+" "+r.URL.Path)
				if r.URL.Path == "/redirected" {
					return responseForSecurityTest(200, `{"models":[],"response":"unexpected"}`), nil
				}
				resp := responseForSecurityTest(code, "")
				resp.Header.Set("Location", "/redirected")
				return resp, nil
			})
			if err := p.probe(t.Context()); err == nil {
				t.Error("probe accepted a redirect")
			}
			if _, err := p.query(t.Context(), "private work"); err == nil {
				t.Error("generation accepted a redirect")
			}
			if got := strings.Join(requests, ", "); got != "GET /api/tags, POST /api/generate" {
				t.Errorf("requests: %s", got)
			}
		})
	}
}
