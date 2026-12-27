// Package core is a small MCP server: JSON-RPC over the Streamable HTTP
// transport, for programs on this computer only.
//
// It speaks revision 2026-07-28 of the protocol, in which every request stands
// on its own, and the earlier ones that begin with an "initialize" request.
// See https://modelcontextprotocol.io/specification
package core

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	BearerChallenge   = `Bearer realm="Kairos"`
	modernVersion     = "2026-07-28"
	newestLegacy      = "2025-11-25"
	serverName        = "kairos-mcp"
	serverVersion     = "1.1.0"
	maxRequestSize    = 1 << 20
	requestsPerSecond = 60

	// toolsTTL is how long a client may keep the list of tools, which never
	// changes while the server runs.
	toolsTTL = time.Hour

	metaVersion      = "io.modelcontextprotocol/protocolVersion"
	metaCapabilities = "io.modelcontextprotocol/clientCapabilities"
	metaServerInfo   = "io.modelcontextprotocol/serverInfo"
)

// supportedVersions has the newest first.
var supportedVersions = []string{modernVersion, newestLegacy, "2025-06-18"}

// Error codes from JSON-RPC and MCP.
const (
	codeParse              = -32700
	codeInvalidRequest     = -32600
	codeMethodNotFound     = -32601
	codeInvalidParams      = -32602
	codeInternal           = -32603
	codeHeaderMismatch     = -32020
	codeUnsupportedVersion = -32022
)

// Handler runs a tool. An error is reported to the assistant as the tool's result.
type Handler func(ctx context.Context, args map[string]interface{}) (interface{}, error)

// Server represents a reusable MCP server
type Server struct {
	Port         int
	ToolRegistry *ToolRegistry
	Hooks        map[string][]Handler

	httpServer *http.Server
	running    bool
	mu         sync.Mutex
	slots      chan struct{}
	budgetMu   sync.Mutex
	window     time.Time
	requests   int
}

// ToolRegistry holds all available MCP tools
type ToolRegistry struct {
	tools map[string]Tool
}

// Tool represents an MCP tool
type Tool struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Parameters  map[string]interface{} `json:"inputSchema"`
}

// NewServer creates a new reusable MCP server
func NewServer(port int) *Server {
	return &Server{
		Port:         port,
		ToolRegistry: NewToolRegistry(),
		Hooks:        make(map[string][]Handler),
		slots:        make(chan struct{}, 4),
	}
}

func NewToolRegistry() *ToolRegistry {
	return &ToolRegistry{
		tools: make(map[string]Tool),
	}
}

// Register adds a tool to the registry
func (r *ToolRegistry) Register(name, description string, parameters map[string]interface{}) {
	r.tools[name] = Tool{
		Name:        name,
		Description: description,
		Parameters:  parameters,
	}
}

// Get returns a tool by name
func (r *ToolRegistry) Get(name string) (Tool, bool) {
	t, ok := r.tools[name]
	return t, ok
}

// List returns all registered tools, by name
func (r *ToolRegistry) List() []Tool {
	list := make([]Tool, 0, len(r.tools))
	for _, t := range r.tools {
		list = append(list, t)
	}
	slices.SortFunc(list, func(a, b Tool) int { return strings.Compare(a.Name, b.Name) })
	return list
}

// AddHandler adds a handler for a tool
func (s *Server) AddHandler(name, description string, parameters map[string]interface{}, handler Handler) {
	s.ToolRegistry.Register(name, description, parameters)
	s.Hooks[name] = append(s.Hooks[name], handler)
}

// Start serves authenticated requests on loopback until ctx is done.
func (s *Server) Start(ctx context.Context, token string) error {
	if token == "" {
		return errors.New("MCP requires a bearer token")
	}
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return fmt.Errorf("server already running")
	}
	listeners, err := listenLocal(s.Port, net.Listen)
	if err != nil {
		s.mu.Unlock()
		return fmt.Errorf("can't start the MCP server: %w", err)
	}
	s.running = true
	s.httpServer = &http.Server{Handler: s.handler(token), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second}
	s.mu.Unlock()

	failed := make(chan error, len(listeners))
	for _, l := range listeners {
		go func(l net.Listener) {
			if err := s.httpServer.Serve(l); !errors.Is(err, http.ErrServerClosed) {
				failed <- err
			}
		}(l)
	}

	select {
	case err := <-failed:
		return errors.Join(err, s.Stop())
	case <-ctx.Done():
		return s.Stop()
	}
}

// A client using localhost may send its bearer token to either loopback address.
// Claim both before serving unless this host has no IPv6 loopback.
func listenLocal(port int, listen func(string, string) (net.Listener, error)) ([]net.Listener, error) {
	first, err := listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	port = first.Addr().(*net.TCPAddr).Port
	second, err := listen("tcp6", net.JoinHostPort("::1", strconv.Itoa(port)))
	if err == nil {
		return []net.Listener{first, second}, nil
	}
	if ipv6Unavailable(err) {
		return []net.Listener{first}, nil
	}
	first.Close()
	return nil, fmt.Errorf("cannot listen on IPv6 loopback: %w", err)
}

func ipv6Unavailable(err error) bool {
	return errors.Is(err, familyUnsupported) || errors.Is(err, protocolUnsupported) || errors.Is(err, addressUnavailable)
}

// Stop gracefully shuts down the server
func (s *Server) Stop() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.running {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	s.running = false

	return s.httpServer.Shutdown(ctx)
}

func (s *Server) handler(token string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", s.handleMCP)
	mux.HandleFunc("/health", s.healthHandler)
	return localOnly(mux, token)
}

// localOnly refuses requests that a website sends through the person's browser.
// Such a page has its own address as the origin, or as the host if it makes its
// name point to this computer.
func localOnly(next http.Handler, token string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLocal("http://" + r.Host) {
			http.Error(w, "only for programs on this computer", http.StatusForbidden)
			return
		}
		for _, origin := range r.Header.Values("Origin") {
			if !isLocal(origin) {
				http.Error(w, "not for websites", http.StatusForbidden)
				return
			}
		}
		headers := r.Header.Values("Authorization")
		if token == "" || len(headers) != 1 || subtle.ConstantTimeCompare([]byte(headers[0]), []byte("Bearer "+token)) != 1 {
			w.Header().Set("WWW-Authenticate", BearerChallenge)
			http.Error(w, "Kairos MCP token required", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isLocal(address string) bool {
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

// MCPRequest is a JSON-RPC request, or a notification if it has no ID.
type MCPRequest struct {
	JSONRPC string                 `json:"jsonrpc"`
	ID      json.RawMessage        `json:"id"`
	Method  string                 `json:"method"`
	Params  map[string]interface{} `json:"params"`
}

// MCPResponse is a JSON-RPC response with either a result or an error.
type MCPResponse struct {
	JSONRPC string                 `json:"jsonrpc"`
	ID      json.RawMessage        `json:"id,omitempty"`
	Result  map[string]interface{} `json:"result,omitempty"`
	Error   *MCPError              `json:"error,omitempty"`

	status int
}

// MCPError is a JSON-RPC error.
type MCPError struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
}

func success(result map[string]interface{}) MCPResponse {
	return MCPResponse{Result: result, status: http.StatusOK}
}

func failure(status, code int, format string, args ...interface{}) MCPResponse {
	return MCPResponse{Error: &MCPError{Code: code, Message: fmt.Sprintf(format, args...)}, status: status}
}

// All local clients share one bearer token and one request budget.
func (s *Server) admit() bool {
	s.budgetMu.Lock()
	defer s.budgetMu.Unlock()
	if time.Since(s.window) >= time.Second {
		s.window = time.Now()
		s.requests = 0
	}
	if s.requests >= requestsPerSecond {
		return false
	}
	select {
	case s.slots <- struct{}{}:
		s.requests++
		return true
	default:
		return false
	}
}

func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if !s.admit() {
		w.Header().Set("Retry-After", "1")
		http.Error(w, "too many MCP requests", http.StatusTooManyRequests)
		return
	}
	defer func() { <-s.slots }()
	var body json.RawMessage
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestSize)).Decode(&body); err != nil {
		send(w, nil, failure(http.StatusBadRequest, codeParse, "the request is not valid JSON"))
		return
	}
	var req MCPRequest
	if err := json.Unmarshal(body, &req); err != nil || req.JSONRPC != "2.0" || req.Method == "" {
		send(w, nil, failure(http.StatusBadRequest, codeInvalidRequest, "expected one JSON-RPC 2.0 request"))
		return
	}
	if req.ID == nil {
		w.WriteHeader(http.StatusAccepted) // no notification needs anything done
		return
	}
	if !validID(req.ID) {
		send(w, nil, failure(http.StatusBadRequest, codeInvalidRequest, "the id must be a string or a number"))
		return
	}
	send(w, req.ID, s.handleRequest(r.Context(), req, r.Header))
}

func validID(id json.RawMessage) bool {
	var value interface{}
	if json.Unmarshal(id, &value) != nil {
		return false
	}
	switch value.(type) {
	case string, float64:
		return true
	}
	return false
}

func send(w http.ResponseWriter, id json.RawMessage, response MCPResponse) {
	response.JSONRPC, response.ID = "2.0", id
	data, err := json.Marshal(response)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(response.status)
	w.Write(data)
}

func (s *Server) handleRequest(ctx context.Context, req MCPRequest, header http.Header) MCPResponse {
	meta, _ := req.Params["_meta"].(map[string]interface{})
	version, declared := meta[metaVersion].(string)
	inHeader := header.Get("MCP-Protocol-Version")

	if req.Method == "initialize" {
		return s.initialize(req)
	}
	if !declared && inHeader != modernVersion && req.Method != "server/discover" {
		if inHeader != "" && !slices.Contains(supportedVersions, inHeader) {
			return unsupported(inHeader)
		}
		return s.handleLegacy(ctx, req)
	}
	if problem := checkModern(req, meta, version, header); problem != nil {
		return *problem
	}

	var response MCPResponse
	switch req.Method {
	case "server/discover":
		response = success(map[string]interface{}{
			"supportedVersions": supportedVersions,
			"capabilities":      capabilities(),
		})
	case "tools/list":
		response = s.listTools()
	case "tools/call":
		response = s.callTool(ctx, req.Params)
	default:
		return failure(http.StatusNotFound, codeMethodNotFound, "unknown method: %s", req.Method)
	}
	if response.Result != nil {
		response.Result["resultType"] = "complete"
		response.Result["_meta"] = map[string]interface{}{metaServerInfo: serverInfo()}
		if req.Method != "tools/call" {
			response.Result["ttlMs"] = toolsTTL.Milliseconds()
			response.Result["cacheScope"] = "public"
		}
	}
	return response
}

// checkModern makes sure that a request says which protocol it speaks and that
// its headers repeat what is in it.
func checkModern(req MCPRequest, meta map[string]interface{}, version string, header http.Header) *MCPResponse {
	mismatch := func(name, got, want string) *MCPResponse {
		r := failure(http.StatusBadRequest, codeHeaderMismatch, "header mismatch: %s is %q, but the body has %q", name, got, want)
		return &r
	}
	if version == "" {
		r := failure(http.StatusBadRequest, codeInvalidParams, "_meta needs %s", metaVersion)
		return &r
	}
	if got := header.Get("MCP-Protocol-Version"); got != version {
		return mismatch("MCP-Protocol-Version", got, version)
	}
	if version != modernVersion {
		r := unsupported(version)
		return &r
	}
	if _, ok := meta[metaCapabilities].(map[string]interface{}); !ok {
		r := failure(http.StatusBadRequest, codeInvalidParams, "_meta needs %s", metaCapabilities)
		return &r
	}
	if got := header.Get("Mcp-Method"); got != req.Method {
		return mismatch("Mcp-Method", got, req.Method)
	}
	if req.Method == "tools/call" {
		name, _ := req.Params["name"].(string)
		if got := decodeHeader(header.Get("Mcp-Name")); got != name {
			return mismatch("Mcp-Name", got, name)
		}
	}
	return nil
}

// decodeHeader reads a value that may be written as =?base64?...?=
func decodeHeader(value string) string {
	encoded, ok := strings.CutPrefix(value, "=?base64?")
	if !ok {
		return value
	}
	if encoded, ok = strings.CutSuffix(encoded, "?="); !ok {
		return value
	}
	text, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return value
	}
	return string(text)
}

func unsupported(version string) MCPResponse {
	r := failure(http.StatusBadRequest, codeUnsupportedVersion, "Unsupported protocol version")
	r.Error.Data = map[string]interface{}{"supported": supportedVersions, "requested": version}
	return r
}

// initialize begins the protocol for clients from before 2026-07-28.
func (s *Server) initialize(req MCPRequest) MCPResponse {
	version, _ := req.Params["protocolVersion"].(string)
	if version == modernVersion || !slices.Contains(supportedVersions, version) {
		version = newestLegacy
	}
	return success(map[string]interface{}{
		"protocolVersion": version,
		"capabilities":    capabilities(),
		"serverInfo":      serverInfo(),
	})
}

func (s *Server) handleLegacy(ctx context.Context, req MCPRequest) MCPResponse {
	switch req.Method {
	case "ping":
		// An empty result must still be there.
		return success(map[string]interface{}{"_meta": map[string]interface{}{}})
	case "tools/list":
		return s.listTools()
	case "tools/call":
		return s.callTool(ctx, req.Params)
	}
	return failure(http.StatusOK, codeMethodNotFound, "unknown method: %s", req.Method)
}

func capabilities() map[string]interface{} {
	return map[string]interface{}{"tools": map[string]interface{}{}}
}

func serverInfo() map[string]string {
	return map[string]string{"name": serverName, "version": serverVersion}
}

func (s *Server) listTools() MCPResponse {
	return success(map[string]interface{}{"tools": s.ToolRegistry.List()})
}

func (s *Server) callTool(ctx context.Context, params map[string]interface{}) MCPResponse {
	name, _ := params["name"].(string)
	handlers := s.Hooks[name]
	if len(handlers) == 0 {
		return failure(http.StatusOK, codeInvalidParams, "unknown tool: %s", name)
	}
	args := map[string]interface{}{}
	if given := params["arguments"]; given != nil {
		var ok bool
		if args, ok = given.(map[string]interface{}); !ok {
			return failure(http.StatusOK, codeInvalidParams, "the arguments must be an object")
		}
	}

	var result interface{}
	for _, handler := range handlers {
		var err error
		if result, err = handler(ctx, args); err != nil {
			return success(map[string]interface{}{"content": text(err.Error()), "isError": true})
		}
	}
	data, err := json.Marshal(result)
	if err != nil {
		return failure(http.StatusOK, codeInternal, "the result can't be sent: %v", err)
	}
	reply := map[string]any{"content": text(string(data)), "isError": false}
	if len(data) <= 32<<10 {
		reply["structuredContent"] = result
	}
	return success(reply)
}

func text(s string) []map[string]string {
	return []map[string]string{{"type": "text", "text": s}}
}

func (s *Server) healthHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"status": "ok",
		"server": serverName,
	})
}

// ToolParameters returns standard parameters for a tool
func ToolParameters(fields map[string]map[string]interface{}) map[string]interface{} {
	properties := make(map[string]interface{}, len(fields))
	for name, field := range fields {
		properties[name] = field
	}
	return map[string]interface{}{
		"type":       "object",
		"properties": properties,
	}
}

// StringParam creates a string parameter
func StringParam(description string, enum []string) map[string]interface{} {
	p := map[string]interface{}{
		"type":        "string",
		"description": description,
	}
	if enum != nil {
		p["enum"] = enum
	}
	return p
}

// BoolParam creates a boolean parameter
func BoolParam(description string) map[string]interface{} {
	return map[string]interface{}{
		"type":        "boolean",
		"description": description,
	}
}

// ArrayParam creates an array parameter
func ArrayParam(description string, items map[string]interface{}) map[string]interface{} {
	return map[string]interface{}{
		"type":        "array",
		"description": description,
		"items":       items,
	}
}
