package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func newTestServer() *Server {
	s := NewServer(0)
	s.AddHandler("echo", "Says it back", ToolParameters(map[string]map[string]interface{}{"word": StringParam("A word", nil)}),
		func(ctx context.Context, args map[string]interface{}) (interface{}, error) {
			if args["word"] == nil {
				return nil, fmt.Errorf("say something")
			}
			return args, nil
		})
	return s
}

// post sends a request and returns the HTTP status and the reply as JSON.
func post(t *testing.T, s *Server, body string, headers ...string) (int, map[string]interface{}) {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "http://localhost:8765/mcp", strings.NewReader(body))
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	r.Header.Set("Authorization", "Bearer local-test")
	s.handler("local-test").ServeHTTP(w, r)
	var reply map[string]interface{}
	if w.Body.Len() > 0 && strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
			t.Fatal(err)
		}
		if reply["jsonrpc"] != "2.0" {
			t.Errorf("no jsonrpc in %v", reply)
		}
	}
	return w.Code, reply
}

func code(reply map[string]interface{}) float64 {
	e, _ := reply["error"].(map[string]interface{})
	n, _ := e["code"].(float64)
	return n
}

func modern(method, params string) (string, []string) {
	body := fmt.Sprintf(`{"jsonrpc":"2.0","id":"x","method":%q,"params":{%s"_meta":{%q:%q,%q:{}}}}`,
		method, params, metaVersion, modernVersion, metaCapabilities)
	return body, []string{"MCP-Protocol-Version", modernVersion, "Mcp-Method", method}
}

func TestLegacyProtocol(t *testing.T) {
	s := newTestServer()
	for asked, want := range map[string]string{"2025-06-18": "2025-06-18", "2025-11-25": "2025-11-25", "2024-11-05": newestLegacy, modernVersion: newestLegacy} {
		_, reply := post(t, s, fmt.Sprintf(`{"jsonrpc":"2.0","id":7,"method":"initialize","params":{"protocolVersion":%q}}`, asked))
		result, _ := reply["result"].(map[string]interface{})
		if reply["id"] != 7.0 || result["protocolVersion"] != want {
			t.Errorf("initialize %s: %v", asked, reply)
		}
	}
	if status, reply := post(t, s, `{"jsonrpc":"2.0","method":"notifications/initialized"}`); status != http.StatusAccepted || reply != nil {
		t.Errorf("notification: %d %v", status, reply)
	}
	if _, reply := post(t, s, `{"jsonrpc":"2.0","id":1,"method":"ping"}`); reply["result"] == nil {
		t.Errorf("ping: %v", reply)
	}
	_, reply := post(t, s, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, "MCP-Protocol-Version", "2025-11-25")
	tool := reply["result"].(map[string]interface{})["tools"].([]interface{})[0].(map[string]interface{})
	if schema, _ := tool["inputSchema"].(map[string]interface{}); schema["type"] != "object" {
		t.Errorf("tool without input schema: %v", tool)
	}
	if status, reply := post(t, s, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, "MCP-Protocol-Version", "1999-01-01"); status != 400 || code(reply) != codeUnsupportedVersion {
		t.Errorf("unknown version: %d %v", status, reply)
	}
}

func TestRequestBudget(t *testing.T) {
	s := newTestServer()
	const request = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	for range cap(s.slots) {
		if !s.admit() {
			t.Fatal("request denied early")
		}
	}
	if status, _ := post(t, s, request); status != http.StatusTooManyRequests {
		t.Fatal(status)
	}
	for range cap(s.slots) {
		<-s.slots
	}
	s.requests = requestsPerSecond
	s.window = time.Now()
	if status, _ := post(t, s, request); status != http.StatusTooManyRequests {
		t.Fatal(status)
	}
	s.window = time.Now().Add(-time.Second)
	if status, _ := post(t, s, request); status != http.StatusOK || len(s.slots) != 0 {
		t.Fatal("budget did not recover")
	}
}

func TestLargeToolResultSentOnce(t *testing.T) {
	word := strings.Repeat("x", 33<<10)
	_, reply := post(t, newTestServer(), `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"echo","arguments":{"word":"`+word+`"}}}`)
	result := reply["result"].(map[string]any)
	data, err := json.Marshal(result)
	if err != nil || result["structuredContent"] != nil || strings.Count(string(data), word) != 1 {
		t.Fatal("expected one complete copy of the large result")
	}
}

func TestToolCalls(t *testing.T) {
	s := newTestServer()
	_, reply := post(t, s, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"echo","arguments":{"word":"hi"}}}`)
	content := reply["result"].(map[string]interface{})["content"].([]interface{})[0].(map[string]interface{})
	if content["text"] != `{"word":"hi"}` {
		t.Errorf("the text must be a string: %v", content)
	}
	_, reply = post(t, s, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"echo"}}`)
	if result, _ := reply["result"].(map[string]interface{}); result["isError"] != true {
		t.Errorf("a tool's error: %v", reply)
	}
	if _, reply = post(t, s, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"nope"}}`); code(reply) != codeInvalidParams {
		t.Errorf("unknown tool: %v", reply)
	}
}

func TestModernProtocol(t *testing.T) {
	s := newTestServer()
	for _, method := range []string{"server/discover", "tools/list"} {
		body, headers := modern(method, "")
		status, reply := post(t, s, body, headers...)
		result, _ := reply["result"].(map[string]interface{})
		if status != 200 || result["resultType"] != "complete" || result["ttlMs"] == nil || result["cacheScope"] == nil {
			t.Errorf("%s: %d %v", method, status, reply)
		}
	}
	body, headers := modern("tools/call", `"name":"echo","arguments":{"word":"hi"},`)
	if status, reply := post(t, s, body, append(headers, "Mcp-Name", "=?base64?ZWNobw==?=")...); status != 200 || reply["result"] == nil {
		t.Errorf("call: %d %v", status, reply)
	}
	if status, reply := post(t, s, body, append(headers, "Mcp-Name", "other")...); status != 400 || code(reply) != codeHeaderMismatch {
		t.Errorf("wrong name in the header: %d %v", status, reply)
	}
	if status, reply := post(t, s, body); status != 400 || code(reply) != codeHeaderMismatch {
		t.Errorf("no headers: %d %v", status, reply)
	}
	body, headers = modern("ping", "")
	if status, reply := post(t, s, body, headers...); status != 404 || code(reply) != codeMethodNotFound {
		t.Errorf("unknown method: %d %v", status, reply)
	}
	body = strings.ReplaceAll(body, modernVersion, "2031-01-01")
	if status, reply := post(t, s, body, "MCP-Protocol-Version", "2031-01-01", "Mcp-Method", "ping"); status != 400 || code(reply) != codeUnsupportedVersion {
		t.Errorf("version from the future: %d %v", status, reply)
	}
}

func TestInvalidRequests(t *testing.T) {
	s := newTestServer()
	for body, want := range map[string]float64{
		`{`:                              codeParse,
		`[]`:                             codeInvalidRequest,
		`{"method":"tools/list","id":1}`: codeInvalidRequest,
		`{"jsonrpc":"2.0","id":1}`:       codeInvalidRequest,
		`{"jsonrpc":"2.0","id":null,"method":"ping"}`: codeInvalidRequest,
		`{"jsonrpc":"2.0","id":{},"method":"ping"}`:   codeInvalidRequest,
	} {
		if status, reply := post(t, s, body); status != 400 || code(reply) != want {
			t.Errorf("%s: %d %v", body, status, reply)
		}
	}
}

func TestOnlyThisComputer(t *testing.T) {
	s := newTestServer()
	for _, c := range []struct {
		host, origin string
		want         int
	}{
		{"localhost:8765", "", 200},
		{"127.0.0.1:8765", "http://localhost:6274", 200},
		{"[::1]:8765", "", 200},
		{"localhost:8765", "https://example.com", 403},
		{"localhost:8765", "https://localhost.example.com", 403},
		{"localhost:8765", "null", 403},
		{"example.com:8765", "", 403},
	} {
		r := httptest.NewRequest(http.MethodGet, "http://localhost/health", nil)
		r.Host = c.host
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		w := httptest.NewRecorder()
		r.Header.Set("Authorization", "Bearer local-test")
		s.handler("local-test").ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("host %q, origin %q: %d, want %d", c.host, c.origin, w.Code, c.want)
		}
	}

	listeners, err := listenLocal(0, net.Listen)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range listeners {
		defer l.Close()
		if !l.Addr().(*net.TCPAddr).IP.IsLoopback() {
			t.Errorf("listens on %s", l.Addr())
		}
	}
	// A port in use is an error, not a server that nobody can reach.
	s.Port = listeners[0].Addr().(*net.TCPAddr).Port
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := s.Start(ctx, "local-test"); err == nil {
		t.Error("started on a port in use")
	}
}

func TestMCPRejectsIPv6Conflict(t *testing.T) {
	other, err := net.Listen("tcp6", "[::1]:0")
	if ipv6Unavailable(err) {
		t.Skipf("IPv6 loopback unavailable: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	port := other.Addr().(*net.TCPAddr).Port
	listeners, err := listenLocal(port, net.Listen)
	other.Close()
	for _, l := range listeners {
		defer l.Close()
	}
	var cause *net.OpError
	if !errors.As(err, &cause) || cause.Net != "tcp6" || len(listeners) != 0 {
		t.Fatalf("expected an IPv6 bind error and no listeners, got %v and %d listeners", err, len(listeners))
	}

	both, err := listenLocal(port, net.Listen)
	if err != nil {
		t.Fatalf("failed startup did not release the port: %v", err)
	}
	for _, l := range both {
		defer l.Close()
	}
	if len(both) != 2 || both[0].Addr().String() != fmt.Sprintf("127.0.0.1:%d", port) || both[1].Addr().String() != fmt.Sprintf("[::1]:%d", port) {
		t.Fatal("MCP did not reclaim both loopback addresses on the same port")
	}
}

func TestMCPIPv6Fallback(t *testing.T) {
	for _, tc := range []struct {
		name     string
		cause    error
		fallback bool
	}{
		{"no address family", familyUnsupported, true},
		{"no protocol", protocolUnsupported, true},
		{"no loopback address", addressUnavailable, true},
		{"access denied", os.ErrPermission, false},
		{"other error", errors.New("unexpected failure"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			listeners, err := listenLocal(0, func(network, addr string) (net.Listener, error) {
				if network == "tcp4" {
					return net.Listen(network, addr)
				}
				return nil, &net.OpError{Op: "listen", Net: network, Err: os.NewSyscallError("bind", tc.cause)}
			})
			for _, l := range listeners {
				defer l.Close()
			}
			if tc.fallback {
				if err != nil || len(listeners) != 1 || !listeners[0].Addr().(*net.TCPAddr).IP.Equal(net.IPv4(127, 0, 0, 1)) {
					t.Fatalf("expected IPv4 only: %v", err)
				}
			} else if !errors.Is(err, tc.cause) || len(listeners) != 0 {
				t.Fatalf("bind failure was lost: %v", err)
			}
		})
	}
}

func TestMCPRequiresOneLocalToken(t *testing.T) {
	s := newTestServer()
	if err := s.Start(context.Background(), ""); err == nil {
		t.Fatal("started without a token")
	}
	for _, path := range []string{"/mcp", "/health"} {
		for _, headers := range [][]string{nil, {"Bearer wrong"}, {"Basic local-test"}, {"Bearer local-test", "Bearer local-test"}} {
			r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1"+path, nil)
			for _, h := range headers {
				r.Header.Add("Authorization", h)
			}
			w := httptest.NewRecorder()
			s.handler("local-test").ServeHTTP(w, r)
			if w.Code != http.StatusUnauthorized || w.Header().Get("WWW-Authenticate") != BearerChallenge || strings.Contains(w.Body.String(), "local-test") {
				t.Fatalf("%s returned %d for %v", path, w.Code, headers)
			}
		}
	}
}
