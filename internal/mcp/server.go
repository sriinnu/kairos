package mcp

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kairos/internal/ai"
	"github.com/kairos/internal/mcp/core"
	"github.com/kairos/internal/storage"
	"github.com/kairos/internal/tracker"
)

// Server wraps the core MCP server with Kairos-specific functionality
type Server struct {
	*core.Server
	db        *storage.Database
	tracker   *tracker.Tracker
	aiService *ai.AIService
	port      int
}

// NewServer creates a new Kairos MCP server
func NewServer(db *storage.Database, tr *tracker.Tracker, aiSvc *ai.AIService, port int) *Server {
	server := &Server{
		Server:    core.NewServer(port),
		db:        db,
		tracker:   tr,
		aiService: aiSvc,
		port:      port,
	}

	server.registerTools()
	return server
}

func (s *Server) registerTools() {
	t := s.tracker

	// THINK - Reasoning and analysis
	s.AddHandler(
		"think",
		"Analyze work patterns and reason about scheduling decisions",
		core.ToolParameters(map[string]map[string]interface{}{
			"question":        core.StringParam("Your question about work/schedule", nil),
			"analysis_type":   core.StringParam("Type of analysis", []string{"schedule", "productivity", "balance", "prediction"}),
			"include_history": core.BoolParam("Include historical data in analysis"),
		}),
		func(ctx context.Context, args map[string]interface{}) (interface{}, error) {
			question, _ := args["question"].(string)
			analysisType, _ := args["analysis_type"].(string)
			includeHistory, _ := args["include_history"].(bool)

			// Do not echo free-form input. The question can contain a pasted key.
			result := map[string]interface{}{"timestamp": time.Now().Format(time.RFC3339)}
			switch analysisType {
			case "schedule", "productivity", "balance", "prediction":
				result["analysis_type"] = analysisType
			}
			if includeHistory {
				weekProgress, err := t.GetWeeklyProgress()
				if err != nil {
					return nil, err
				}
				monthProgress, err := t.GetMonthlyProgress()
				if err != nil {
					return nil, err
				}
				result["week_hours"] = weekProgress.TotalHours
				result["week_leave_hours"] = weekProgress.LeaveHours
				result["month_hours"] = monthProgress.TotalHours
				result["days_worked"] = weekProgress.DaysWorkedCount
			}

			// Leave non-AI tools and server startup independent of the key store.
			if s.aiService != nil {
				if provider, err := s.aiService.Connect(ctx); err == nil {
					work, err := ai.BuildWorkContext(t)
					if err != nil {
						return nil, err
					}
					if answer, err := provider.Ask(ctx, question, work); err == nil {
						result["ai_response"] = answer
						return result, nil
					}
				}
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			result["reasoning"] = "Analysis based on your work patterns"

			return result, nil
		},
	)

	// EVOLVE - Self-improvement analysis
	s.AddHandler(
		"evolve",
		"Analyze your work patterns and suggest improvements",
		core.ToolParameters(map[string]map[string]interface{}{
			"timeframe":  core.StringParam("Time period to analyze", []string{"week", "month", "quarter"}),
			"focus_area": core.StringParam("Area to focus on", []string{"productivity", "consistency", "balance", "goals"}),
		}),
		func(ctx context.Context, args map[string]interface{}) (interface{}, error) {
			timeframe, _ := args["timeframe"].(string)
			focusArea, _ := args["focus_area"].(string)

			weekProgress, _ := t.GetWeeklyProgress()
			monthProgress, _ := t.GetMonthlyProgress()

			weeklyGoal := t.WeeklyGoal()
			progressRatio := 0.0
			if weeklyGoal > 0 {
				progressRatio = (weekProgress.TotalHours + weekProgress.CreditedLeaveHours) / weeklyGoal
			}
			consistency := float64(weekProgress.DaysWorkedCount) / 7.0

			remainingDays := 7 - weekProgress.DaysWorkedCount
			var dailyTarget float64
			if remainingDays > 0 && weekProgress.RemainingHours > 0 {
				dailyTarget = weekProgress.RemainingHours / float64(remainingDays)
			}

			return map[string]interface{}{
				"timeframe":        timeframe,
				"focus_area":       focusArea,
				"evolution_score":  (progressRatio * 0.7) + (consistency * 0.3),
				"week_hours":       weekProgress.TotalHours,
				"week_leave_hours": weekProgress.LeaveHours,
				"month_hours":      monthProgress.TotalHours,
				"days_worked":      weekProgress.DaysWorkedCount,
				"remaining_hours":  weekProgress.RemainingHours,
				"daily_target":     dailyTarget,
				"suggestions": []string{
					fmt.Sprintf("Aim for %.1f hours over %d remaining days", dailyTarget, remainingDays),
					"Try time-blocking for focused work sessions",
					"Maintain regular start/end times each day",
				},
				"timestamp": t.Now().Format(time.RFC3339),
			}, nil
		},
	)

	// CONSCIOUSNESS - Self-awareness
	s.AddHandler(
		"consciousness",
		"Provides self-awareness about your current work state and context",
		core.ToolParameters(map[string]map[string]interface{}{
			"aspect": core.StringParam("Aspect to explore", []string{"current", "history", "patterns", "goals", "all"}),
		}),
		func(ctx context.Context, args map[string]interface{}) (interface{}, error) {
			aspect, _ := args["aspect"].(string)
			if aspect == "" {
				aspect = "all"
			}

			dayProgress, _ := t.GetTodayProgress()
			weekProgress, _ := t.GetWeeklyProgress()
			activeSession, _ := t.GetActiveSession()
			weeklyGoal := t.WeeklyGoal()

			now := t.Now()
			hour := float64(now.Hour()) + float64(now.Minute())/60.0
			timeOfDay := "unknown"
			if hour < 12 {
				timeOfDay = "morning"
			} else if hour < 17 {
				timeOfDay = "afternoon"
			} else {
				timeOfDay = "evening"
			}

			progressRatio := 0.0
			if weeklyGoal > 0 {
				progressRatio = (weekProgress.TotalHours + weekProgress.CreditedLeaveHours) / weeklyGoal
			}
			consciousness := map[string]interface{}{
				"timestamp":         now.Format(time.RFC3339),
				"time_of_day":       timeOfDay,
				"is_working":        activeSession != nil,
				"today_hours":       dayProgress.TotalHours,
				"week_hours":        weekProgress.TotalHours,
				"today_leave_hours": dayProgress.LeaveHours,
				"week_leave_hours":  weekProgress.LeaveHours,
				"weekly_goal":       weeklyGoal,
				"goal_progress":     progressRatio * 100,
				"remaining_to_goal": weekProgress.RemainingHours,
			}

			if activeSession != nil {
				consciousness["started_at"] = activeSession.StartTime.Format("15:04")
			}

			if aspect == "all" || aspect == "current" {
				if weekProgress.RemainingHours > 0 {
					consciousness["recommendation"] = fmt.Sprintf("%.2f hours left to reach your weekly goal", weekProgress.RemainingHours)
				} else {
					consciousness["recommendation"] = "You've hit your weekly goal! Great work."
				}
			}

			return consciousness, nil
		},
	)

	// PERSIST - Long-term memory
	s.AddHandler(
		"persist",
		"Store and retrieve long-term memories and insights",
		core.ToolParameters(map[string]map[string]interface{}{
			"action":   core.StringParam("Action to perform", []string{"store", "retrieve", "search", "list", "update", "delete", "cleanup"}),
			"key":      core.StringParam("Memory key/identifier", nil),
			"value":    core.StringParam("Value to store", nil),
			"category": core.StringParam("Category for organization", nil),
			"tags":     core.ArrayParam("Tags for search", core.StringParam("tag", nil)),
			"query":    core.StringParam("Search query", nil),

			"limit":      {"type": "integer", "minimum": 1, "maximum": 100, "description": "Notes to examine per list or search page (default 100)"},
			"offset":     {"type": "integer", "minimum": 0, "description": "Continue from next_offset, even after an empty search page"},
			"older_than": core.StringParam("For cleanup: delete memories from before this day, YYYY-MM-DD", nil),
		}),
		func(ctx context.Context, args map[string]interface{}) (interface{}, error) {
			return handlePersist(s.db, args)
		},
	)
}

// RunServer starts the MCP server
func RunServer(db *storage.Database, tr *tracker.Tracker, aiSvc *ai.AIService, port int) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		<-sigChan
		cancel()
	}()

	server := NewServer(db, tr, aiSvc, port)
	token, err := localToken()
	if err != nil {
		return fmt.Errorf("MCP authentication: %w", err)
	}
	return server.Start(ctx, token)
}
