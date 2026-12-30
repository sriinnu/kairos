package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/kairos/internal/config"
	"github.com/kairos/internal/tracker"
	"github.com/kairos/internal/work"
)

type Provider interface {
	probe(context.Context) error
	Ask(parent context.Context, question string, ctx *WorkContext) (string, error)
	Predict(parent context.Context, weekProgress *tracker.WeekProgress) (string, error)
	Analyze(parent context.Context, dq *DataQuerier) (string, error)
}

type AIService struct {
	provider Provider
	once     sync.Once
	initErr  error
	cfg      *config.Config
}

func (s *AIService) now() time.Time {
	if s.cfg != nil {
		return s.cfg.Now()
	}
	return time.Now()
}

func NewAIService(cfg *config.Config) *AIService {
	return &AIService{cfg: cfg}
}

// Resolve credentials once, on first use. MCP can issue concurrent requests.
func (s *AIService) Initialize() error {
	s.once.Do(func() {
		cfg := s.cfg
		loc := cfg.GetLocation()
		switch cfg.AIProvider {
		case config.ProviderOllama:
			s.provider = NewOllamaProvider(cfg.OllamaURL, cfg.OllamaModel, loc)
		case config.ProviderOpenAI:
			s.provider = NewOpenAIProvider(cfg.OpenAIModel, cfg.GetAPIKey(), loc)
		case config.ProviderClaude:
			s.provider = NewClaudeProvider(cfg.ClaudeModel, cfg.GetAPIKey(), loc)
		case config.ProviderGemini:
			s.provider = NewGeminiProvider(cfg.GeminiModel, cfg.GetAPIKey(), loc)
		default:
			s.initErr = fmt.Errorf("unknown AI provider")
		}
	})
	return s.initErr
}

// Connect probes once and keeps the sanitized reason for CLI callers.
func (s *AIService) Connect(ctx context.Context) (Provider, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.Initialize(); err != nil {
		return nil, err
	}
	if err := s.provider.probe(ctx); err != nil {
		return nil, err
	}
	return s.provider, nil
}

func (s *AIService) IsAvailable() bool {
	_, err := s.Connect(context.Background())
	return err == nil
}

// Only Gemini looks up one specific model. A list endpoint can return
// a partial page and does not establish access to a particular model.
func validModelResponse(provider config.AIProvider, model string, data []byte) bool {
	var response struct {
		Error  json.RawMessage
		Name   string
		Data   []struct{ ID string }
		Models []struct{ Name string }
	}
	if json.Unmarshal(data, &response) != nil || response.Error != nil {
		return false
	}
	switch provider {
	case config.ProviderGemini:
		return response.Name == "models/"+model
	case config.ProviderOpenAI, config.ProviderClaude:
		for _, item := range response.Data {
			if strings.TrimSpace(item.ID) == "" {
				return false
			}
		}
		return len(response.Data) > 0
	case config.ProviderOllama:
		for _, item := range response.Models {
			if strings.TrimSpace(item.Name) == "" {
				return false
			}
		}
		return len(response.Models) > 0
	default:
		return false
	}
}

// Ask sends a question to the AI
func (s *AIService) Ask(question string, ctx *WorkContext) (string, error) {
	if !s.IsAvailable() {
		return s.offlineAsk(question, ctx), nil
	}

	return s.provider.Ask(context.Background(), question, ctx)
}

// Predict generates predictions
func (s *AIService) Predict(weekProgress *tracker.WeekProgress) (string, error) {
	if !s.IsAvailable() {
		return s.offlinePredict(weekProgress), nil
	}
	return s.provider.Predict(context.Background(), weekProgress)
}

// Analyze provides work pattern analysis
func (s *AIService) Analyze(dq *DataQuerier) (string, error) {
	if !s.IsAvailable() {
		return s.offlineAnalyze(dq), nil
	}
	return s.provider.Analyze(context.Background(), dq)
}

// offlineAsk provides rule-based responses when AI is unavailable
func (s *AIService) offlineAsk(question string, ctx *WorkContext) string {
	question = strings.ToLower(question)

	// Check for common questions and provide helpful responses
	if strings.Contains(question, "leave") || strings.Contains(question, "done") || strings.Contains(question, "go home") {
		if ctx.RemainingHours > 0 {
			return fmt.Sprintf("You need %.2f more hours to reach your weekly goal. At your current pace, plan to work about %.2f hours per remaining day.", ctx.RemainingHours, ctx.DailyTarget)
		}
		return "You've exceeded your weekly goal! You're done for the week. Great work!"
	}

	if strings.Contains(question, "hours today") || strings.Contains(question, "worked today") {
		return fmt.Sprintf("You've worked %.2f hours today.", ctx.TodayHours)
	}

	if strings.Contains(question, "hours left") || strings.Contains(question, "remaining") {
		if ctx.RemainingHours > 0 {
			return fmt.Sprintf("You have %.2f hours remaining to reach your weekly goal (%.2f hours/day over %d days).", ctx.RemainingHours, ctx.DailyTarget, ctx.RemainingDays)
		}
		return "You've reached your weekly goal! No more hours needed."
	}

	if strings.Contains(question, "behind") || strings.Contains(question, "track") {
		if ctx.RemainingDays > 0 && ctx.DailyTarget > 0 {
			return fmt.Sprintf("You need %.2f hours/day to hit your goal. You have %d days left.", ctx.DailyTarget, ctx.RemainingDays)
		}
		return "You're on track or ahead of schedule!"
	}

	// Default helpful response
	return fmt.Sprintf("Current status: %.2f/%.2f hours this week (%.2f remaining). You need %.2f hours/day over %d days. AI is unavailable - install Ollama for smart insights!", ctx.WeekHours, ctx.WeeklyGoal, ctx.RemainingHours, ctx.DailyTarget, ctx.RemainingDays)
}

// offlinePredict provides rule-based predictions
func (s *AIService) offlinePredict(weekProgress *tracker.WeekProgress) string {
	remainingDays := weekProgress.RemainingWorkDays(s.now())
	goal := weeklyGoalFromProgress(weekProgress)

	if weekProgress.RemainingHours <= 0 {
		return "You've already reached your weekly goal! Well done!"
	}

	if remainingDays <= 0 {
		return fmt.Sprintf("No work days left this week. You're %.2f hours short of your goal.", weekProgress.RemainingHours)
	}

	dailyTarget := weekProgress.RemainingHours / float64(remainingDays)

	return fmt.Sprintf("Prediction: You need %.2f more hours to reach your %.2fh weekly goal. That's %.2f hours/day over %d remaining work days. AI unavailable - install Ollama for detailed analysis!", weekProgress.RemainingHours, goal, dailyTarget, remainingDays)
}

// offlineAnalyze provides basic analysis without AI
func (s *AIService) offlineAnalyze(dq *DataQuerier) string {
	// Get basic stats
	progress, err := dq.tracker.GetWeeklyProgress()
	if err != nil {
		return "Your work hours could not be read: " + err.Error()
	}
	week := progress.TotalHours
	goal := dq.weeklyGoal()

	if progress.RemainingHours <= 0 {
		return "You've already hit your weekly goal! Great consistency this week."
	}

	remaining := progress.RemainingHours
	daysLeft := progress.RemainingWorkDays(s.now())

	if daysLeft > 0 {
		daily := remaining / float64(daysLeft)
		return fmt.Sprintf("Analysis: %.2f/%.2f hours this week (%.2f remaining). At %.2fh/day over %d days, you can still reach your goal.", week, goal, remaining, daily, daysLeft)
	}

	return fmt.Sprintf("Analysis: You've logged %.2f/%.2f hours this week with no days left. Install Ollama for smarter insights!", week, goal)
}

// WorkContext contains all the work data for AI queries
type WorkContext struct {
	TodayHours          float64
	WeekHours           float64
	MonthHours          float64
	WeeklyGoal          float64
	RemainingHours      float64
	DaysWorked          int
	RemainingDays       int
	DailyTarget         float64
	Schedule            work.Schedule
	IsWorking           bool
	CurrentSessionStart string
	DailyBreakdown      map[string]float64
	LeaveNote           string // extra prompt line, empty without leave
}

// BuildWorkContext creates a comprehensive context from tracker data
func BuildWorkContext(t *tracker.Tracker) (*WorkContext, error) {
	dayProgress, err := t.GetTodayProgress()
	if err != nil {
		return nil, err
	}

	weekProgress, err := t.GetWeeklyProgress()
	if err != nil {
		return nil, err
	}

	monthProgress, err := t.GetMonthlyProgress()
	if err != nil {
		return nil, err
	}

	activeSession, _ := t.GetActiveSession()

	ctx := &WorkContext{
		TodayHours:     dayProgress.TotalHours,
		WeekHours:      weekProgress.TotalHours,
		MonthHours:     monthProgress.TotalHours,
		WeeklyGoal:     t.WeeklyGoal(),
		Schedule:       t.PlanOn(t.Now()),
		RemainingHours: weekProgress.RemainingHours,
		DaysWorked:     weekProgress.DaysWorkedCount,
		RemainingDays:  weekProgress.RemainingWorkDays(t.Now()),
		DailyBreakdown: weekProgress.DaysWorked,
		IsWorking:      activeSession != nil,
		LeaveNote:      leaveNote(weekProgress),
	}

	if ctx.RemainingDays > 0 && ctx.RemainingHours > 0 {
		ctx.DailyTarget = ctx.RemainingHours / float64(ctx.RemainingDays)
	}

	if activeSession != nil {
		ctx.CurrentSessionStart = activeSession.StartTime.Format("15:04")
	}

	return ctx, nil
}

// ==================== Ollama Provider ====================

type OllamaProvider struct {
	baseURL string
	model   string
	client  *http.Client
	loc     *time.Location
}

// Check the resolved socket before connecting, even if localhost was remapped.
var ollamaLocalDialer = net.Dialer{
	Control: func(_, address string, _ syscall.RawConn) error {
		dst, err := netip.ParseAddrPort(address)
		if err != nil || !dst.Addr().IsLoopback() {
			return fmt.Errorf("Ollama HTTP requires a loopback connection")
		}
		return nil
	},
}

var ollamaLocalTransport = &http.Transport{
	DialContext:     ollamaLocalDialer.DialContext,
	IdleConnTimeout: 90 * time.Second,
}

func NewOllamaProvider(baseURL, model string, loc *time.Location) *OllamaProvider {
	client := &http.Client{Timeout: 60 * time.Second, CheckRedirect: refuseRedirect}
	if u, err := url.Parse(baseURL); err == nil && u.Scheme == "http" {
		client.Transport = ollamaLocalTransport
	}
	return &OllamaProvider{baseURL: baseURL, model: model, client: client, loc: loc}
}

func refuseRedirect(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}

func (o *OllamaProvider) now() time.Time {
	if o.loc != nil {
		return time.Now().In(o.loc)
	}
	return time.Now()
}

func (o *OllamaProvider) probe(parent context.Context) error {
	if err := config.CheckOllamaURL(o.baseURL); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, "GET", o.baseURL+"/api/tags", nil)
	if err != nil {
		return requestError("Ollama", ctx, err)
	}

	resp, err := o.client.Do(req)
	if err != nil {
		return requestError("Ollama", ctx, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return statusError("Ollama", resp.StatusCode)
	}
	data, err := readResponse("Ollama", ctx, resp.Body)
	if err != nil {
		return err
	}
	if !validModelResponse(config.ProviderOllama, o.model, data) {
		return fmt.Errorf("Ollama returned an invalid response")
	}
	return nil
}

func (o *OllamaProvider) Ask(parent context.Context, question string, ctx *WorkContext) (string, error) {
	prompt := o.buildPrompt(question, ctx)
	return o.query(parent, prompt+ctx.LeaveNote)
}

func (o *OllamaProvider) Predict(parent context.Context, weekProgress *tracker.WeekProgress) (string, error) {
	remainingDays := weekProgress.RemainingWorkDays(o.now())
	dailyTarget := 0.0
	if remainingDays > 0 && weekProgress.RemainingHours > 0 {
		dailyTarget = weekProgress.RemainingHours / float64(remainingDays)
	}

	weeklyGoal := weeklyGoalFromProgress(weekProgress)
	prompt := fmt.Sprintf(`Based on the following work week data:
- Total hours worked so far: %.2f
- Weekly goal: %.2f hours
- Days worked: %d
- Remaining hours to goal: %.2f
- Remaining work days: %d
- Required daily average: %.2f hours

Predict:
1. When will I reach my weekly goal?
2. What should be my average hours per remaining day?
3. Am I on track to meet my goal?

Respond in a friendly, concise manner.`,
		weekProgress.TotalHours,
		weeklyGoal,
		weekProgress.DaysWorkedCount,
		weekProgress.RemainingHours,
		remainingDays,
		dailyTarget)

	return o.query(parent, prompt+leaveNote(weekProgress))
}

func (o *OllamaProvider) Analyze(parent context.Context, dq *DataQuerier) (string, error) {
	dataContext, err := dq.BuildDataContext()
	if err != nil {
		return "", err
	}

	prompt := fmt.Sprintf(`You are a work hours analyst. Based on this data:

%s
Provide a brief analysis of:
1. Current pace towards weekly goal
2. Any patterns you notice
3. One actionable suggestion

Keep it concise (3-4 sentences max).`, dataContext)

	return o.query(parent, prompt)
}

func (o *OllamaProvider) query(parent context.Context, prompt string) (string, error) {
	if err := config.CheckOllamaURL(o.baseURL); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(parent, 60*time.Second)
	defer cancel()

	reqBody := map[string]interface{}{
		"model":  o.model,
		"prompt": prompt,
		"stream": false,
	}

	jsonBody, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("Ollama request could not be prepared")
	}
	req, err := http.NewRequestWithContext(ctx, "POST", o.baseURL+"/api/generate", bytes.NewReader(jsonBody))
	if err != nil {
		return "", fmt.Errorf("invalid Ollama address")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := o.client.Do(req)
	if err != nil {
		return "", requestError("Ollama", ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", statusError("Ollama", resp.StatusCode)
	}
	body, err := readResponse("Ollama", ctx, resp.Body)
	if err != nil {
		return "", err
	}
	var result OllamaResponse
	if err := json.Unmarshal(body, &result); err != nil || strings.TrimSpace(result.Response) == "" {
		return "", fmt.Errorf("Ollama returned an invalid response")
	}
	return result.Response, nil
}

func (o *OllamaProvider) buildPrompt(question string, ctx *WorkContext) string {
	workingStatus := "Not currently working"
	if ctx.IsWorking {
		workingStatus = fmt.Sprintf("Currently working (started at %s)", ctx.CurrentSessionStart)
	}

	return fmt.Sprintf(`You are a helpful work hours assistant with access to the user's time tracking data.

Current Status:
- %s
- Today: %.2f hours worked
- This week: %.2f hours worked (goal: %.2f hours)
- This month: %.2f hours worked
- Days worked this week: %d
- Remaining to weekly goal: %.2f hours
- Remaining work days: %d
- Required daily average: %.2f hours
- Work plan: %s

User question: "%s"

Answer based on the data above. Be concise and helpful.`,
		workingStatus,
		ctx.TodayHours,
		ctx.WeekHours,
		ctx.WeeklyGoal,
		ctx.MonthHours,
		ctx.DaysWorked,
		ctx.RemainingHours,
		ctx.RemainingDays,
		ctx.DailyTarget,
		ctx.Schedule,
		question)
}

type OllamaResponse struct {
	Response string `json:"response"`
	Done     bool   `json:"done"`
}

// ==================== OpenAI Provider ====================

type OpenAIProvider struct{ cloudProvider }

func NewOpenAIProvider(model, apiKey string, loc *time.Location) *OpenAIProvider {
	return &OpenAIProvider{newCloudProvider(config.ProviderOpenAI, model, apiKey, loc)}
}

func (o *OpenAIProvider) Ask(parent context.Context, question string, ctx *WorkContext) (string, error) {
	return o.chatCompletion(parent, o.buildMessages(question, ctx))
}

func (o *OpenAIProvider) Predict(parent context.Context, weekProgress *tracker.WeekProgress) (string, error) {
	remainingDays := weekProgress.RemainingWorkDays(o.now())
	dailyTarget := 0.0
	if remainingDays > 0 && weekProgress.RemainingHours > 0 {
		dailyTarget = weekProgress.RemainingHours / float64(remainingDays)
	}

	weeklyGoal := weeklyGoalFromProgress(weekProgress)
	systemMsg := "You are a helpful work hours assistant. Provide concise predictions."
	userMsg := fmt.Sprintf(`Based on my work data:
- Hours worked: %.2f
- Weekly goal: %.2f hours
- Days worked: %d
- Remaining: %.2f hours
- Remaining days: %d
- Daily target: %.2f hours

Predict when I'll reach my goal and if I'm on track.`,
		weekProgress.TotalHours, weeklyGoal, weekProgress.DaysWorkedCount,
		weekProgress.RemainingHours, remainingDays, dailyTarget)

	return o.chatCompletion(parent, []OpenAIMessage{
		{Role: "system", Content: systemMsg},
		{Role: "user", Content: userMsg + leaveNote(weekProgress)},
	})
}

func (o *OpenAIProvider) Analyze(parent context.Context, dq *DataQuerier) (string, error) {
	dataContext, err := dq.BuildDataContext()
	if err != nil {
		return "", err
	}

	systemMsg := "You are a work hours analyst. Keep responses concise (3-4 sentences)."
	userMsg := "Analyze my work patterns and give one actionable suggestion:\n\n" + dataContext

	return o.chatCompletion(parent, []OpenAIMessage{
		{Role: "system", Content: systemMsg},
		{Role: "user", Content: userMsg},
	})
}

func (o *OpenAIProvider) buildMessages(question string, ctx *WorkContext) []OpenAIMessage {
	status := "Not working"
	if ctx.IsWorking {
		status = fmt.Sprintf("Working since %s", ctx.CurrentSessionStart)
	}

	systemMsg := fmt.Sprintf(`You are a helpful work hours assistant. Current user data:
- Today: %.2f hours
- This week: %.2f hours (goal: %.2f hours)
- This month: %.2f hours
- Status: %s
- Days worked: %d
- Remaining: %.2f hours over %d days (%.2f h/day)`,
		ctx.TodayHours, ctx.WeekHours, ctx.WeeklyGoal,
		ctx.MonthHours, status, ctx.DaysWorked, ctx.RemainingHours, ctx.RemainingDays, ctx.DailyTarget)

	return []OpenAIMessage{
		{Role: "system", Content: systemMsg + ctx.LeaveNote},
		{Role: "user", Content: question},
	}
}

func (o *OpenAIProvider) chatCompletion(parent context.Context, messages []OpenAIMessage) (string, error) {
	reqBody := OpenAIRequest{
		Model:    o.model,
		Messages: messages,
	}

	var result OpenAIResponse
	if err := o.request(parent, reqBody, &result); err != nil {
		return "", err
	}
	if len(result.Choices) == 0 {
		return "", fmt.Errorf("no response from OpenAI")
	}

	return o.answer(result.Choices[0].Message.Content)
}

type OpenAIMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type OpenAIRequest struct {
	Model    string          `json:"model"`
	Messages []OpenAIMessage `json:"messages"`
}

type OpenAIResponse struct {
	Choices []struct {
		Message OpenAIMessage `json:"message"`
	} `json:"choices"`
}

// ==================== Claude Provider ====================

type ClaudeProvider struct{ cloudProvider }

func NewClaudeProvider(model, apiKey string, loc *time.Location) *ClaudeProvider {
	return &ClaudeProvider{newCloudProvider(config.ProviderClaude, model, apiKey, loc)}
}

func (c *ClaudeProvider) Ask(parent context.Context, question string, ctx *WorkContext) (string, error) {
	return c.claudeMessage(parent, c.buildPrompt(question, ctx)+ctx.LeaveNote)
}

func (c *ClaudeProvider) Predict(parent context.Context, weekProgress *tracker.WeekProgress) (string, error) {
	remainingDays := weekProgress.RemainingWorkDays(c.now())
	dailyTarget := 0.0
	if remainingDays > 0 && weekProgress.RemainingHours > 0 {
		dailyTarget = weekProgress.RemainingHours / float64(remainingDays)
	}

	weeklyGoal := weeklyGoalFromProgress(weekProgress)
	prompt := fmt.Sprintf(`You are a work hours assistant. Based on this data:
- Hours worked: %.2f / %.2f goal
- Days worked: %d
- Remaining: %.2f hours over %d days (%.2f h/day)

Predict when I'll reach my goal and if I'm on track. Keep response concise.`,
		weekProgress.TotalHours, weeklyGoal, weekProgress.DaysWorkedCount,
		weekProgress.RemainingHours, remainingDays, dailyTarget)

	return c.claudeMessage(parent, prompt+leaveNote(weekProgress))
}

func (c *ClaudeProvider) Analyze(parent context.Context, dq *DataQuerier) (string, error) {
	dataContext, err := dq.BuildDataContext()
	if err != nil {
		return "", err
	}

	prompt := "Analyze my work patterns and give one actionable suggestion:\n\n" + dataContext
	return c.claudeMessage(parent, prompt)
}

func (c *ClaudeProvider) buildPrompt(question string, ctx *WorkContext) string {
	status := "Not working"
	if ctx.IsWorking {
		status = fmt.Sprintf("Working since %s", ctx.CurrentSessionStart)
	}

	return fmt.Sprintf(`You are a helpful work hours assistant. Current data:
- Today: %.2f hours | Week: %.2f/%.2f | Month: %.2f hours
- Status: %s | Days: %d | Remaining: %.2fh (%d days, %.2fh/day)

Question: %s`,
		ctx.TodayHours, ctx.WeekHours, ctx.WeeklyGoal, ctx.MonthHours,
		status, ctx.DaysWorked, ctx.RemainingHours, ctx.RemainingDays, ctx.DailyTarget,
		question)
}

func (c *ClaudeProvider) claudeMessage(parent context.Context, prompt string) (string, error) {
	reqBody := ClaudeRequest{
		Model: c.model,
		Messages: []ClaudeMessage{
			{Role: "user", Content: prompt},
		},
		MaxTokens: 1024,
	}

	var result ClaudeResponse
	if err := c.request(parent, reqBody, &result); err != nil {
		return "", err
	}
	if len(result.Content) == 0 {
		return "", fmt.Errorf("no response from Claude")
	}
	return c.answer(result.Content[0].Text)
}

type ClaudeMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ClaudeRequest struct {
	Model     string          `json:"model"`
	Messages  []ClaudeMessage `json:"messages"`
	MaxTokens int             `json:"max_tokens"`
}

type ClaudeResponse struct {
	Content []struct {
		Text string `json:"text"`
	} `json:"content"`
}

// ==================== Gemini Provider ====================

type GeminiProvider struct{ cloudProvider }

func NewGeminiProvider(model, apiKey string, loc *time.Location) *GeminiProvider {
	return &GeminiProvider{newCloudProvider(config.ProviderGemini, model, apiKey, loc)}
}

func (g *GeminiProvider) Ask(parent context.Context, question string, ctx *WorkContext) (string, error) {
	return g.geminiGenerate(parent, g.buildPrompt(question, ctx)+ctx.LeaveNote)
}

func (g *GeminiProvider) Predict(parent context.Context, weekProgress *tracker.WeekProgress) (string, error) {
	remainingDays := weekProgress.RemainingWorkDays(g.now())
	weeklyGoal := weeklyGoalFromProgress(weekProgress)

	prompt := fmt.Sprintf(`Work hours prediction: %.2f/%.2f hours, %d days worked, %.2f remaining over %d days.
Predict when I'll reach my goal. Be concise.`,
		weekProgress.TotalHours, weeklyGoal, weekProgress.DaysWorkedCount,
		weekProgress.RemainingHours, remainingDays)

	return g.geminiGenerate(parent, prompt+leaveNote(weekProgress))
}

func (g *GeminiProvider) Analyze(parent context.Context, dq *DataQuerier) (string, error) {
	dataContext, err := dq.BuildDataContext()
	if err != nil {
		return "", err
	}

	prompt := "Analyze work patterns, give one suggestion:\n\n" + dataContext
	return g.geminiGenerate(parent, prompt)
}

func (g *GeminiProvider) buildPrompt(question string, ctx *WorkContext) string {
	status := "Not working"
	if ctx.IsWorking {
		status = fmt.Sprintf("Working since %s", ctx.CurrentSessionStart)
	}

	return fmt.Sprintf(`Work hours assistant. Current: Today=%.2fh, Week=%.2f/%.2f, Month=%.2f, Status=%s, Days=%d, Remaining=%.2fh/%dd@%.2fh/day. Question: %s`,
		ctx.TodayHours, ctx.WeekHours, ctx.WeeklyGoal, ctx.MonthHours,
		status, ctx.DaysWorked, ctx.RemainingHours, ctx.RemainingDays, ctx.DailyTarget,
		question)
}

func (g *GeminiProvider) geminiGenerate(parent context.Context, prompt string) (string, error) {
	reqBody := GeminiRequest{
		Contents: []GeminiContent{
			{
				Parts: []GeminiPart{
					{Text: prompt},
				},
			},
		},
	}

	var result GeminiResponse
	if err := g.request(parent, reqBody, &result); err != nil {
		return "", err
	}
	if len(result.Candidates) == 0 || len(result.Candidates[0].Content.Parts) == 0 {
		return "", fmt.Errorf("no response from Gemini")
	}

	return g.answer(result.Candidates[0].Content.Parts[0].Text)
}

type GeminiContent struct {
	Parts []GeminiPart `json:"parts"`
}

type GeminiPart struct {
	Text string `json:"text"`
}

type GeminiRequest struct {
	Contents []GeminiContent `json:"contents"`
}

type GeminiResponse struct {
	Candidates []struct {
		Content GeminiContent `json:"content"`
	} `json:"candidates"`
}

func weeklyGoalFromProgress(weekProgress *tracker.WeekProgress) float64 {
	if weekProgress == nil {
		return work.WeeklyGoalHours
	}
	goal := weekProgress.TotalHours + weekProgress.CreditedLeaveHours + weekProgress.RemainingHours
	if goal <= 0 {
		return work.WeeklyGoalHours
	}
	return goal
}

// leaveNote is added to prompts in weeks with leave. It names neither the kind
// of leave nor its notes, so a cloud provider never learns about sick days.
func leaveNote(p *tracker.WeekProgress) string {
	if p == nil || p.LeaveHours == 0 {
		return ""
	}
	return fmt.Sprintf("\n\nThis week also includes %.2f hours of leave. %.2f of them count toward the weekly goal and are already taken off the remaining hours.", p.LeaveHours, p.CreditedLeaveHours)
}
