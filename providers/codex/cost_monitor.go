package codex

import (
	"fmt"
	"sync"
	"time"

	"github.com/mozilla-ai/any-llm-go/providers"
)

// CostMonitor tracks token usage and enforces budget limits.
type CostMonitor struct {
	mu sync.RWMutex

	budget           int
	used             int
	inputTokens      int
	outputTokens     int
	warningThreshold float64
	warningFired     bool
	onAlert          func(CostAlert)
	startTime        time.Time
}

// CostAlert represents a notification when cost thresholds are exceeded.
type CostAlert struct {
	Used      int
	Budget    int
	Percent   float64
	Timestamp time.Time
	AlertType AlertType
}

// AlertType indicates the severity of a cost alert.
type AlertType string

const (
	AlertTypeWarning  AlertType = "warning"
	AlertTypeCritical AlertType = "critical"
)

// NewCostMonitor creates a new cost monitor with the specified token budget.
func NewCostMonitor(budget int) *CostMonitor {
	return &CostMonitor{
		budget:           budget,
		warningThreshold: 0.8,
		startTime:        time.Now(),
	}
}

// SetWarningThreshold sets the threshold for warning alerts (0.0-1.0).
func (m *CostMonitor) SetWarningThreshold(threshold float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if threshold > 0.0 && threshold < 1.0 {
		m.warningThreshold = threshold
	}
}

// SetAlertCallback sets a callback function for alerts.
func (m *CostMonitor) SetAlertCallback(callback func(CostAlert)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onAlert = callback
}

// TrackUsage records token usage and checks against budget limits.
func (m *CostMonitor) TrackUsage(usage *providers.Usage) error {
	if usage == nil {
		return nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.used += usage.TotalTokens
	m.inputTokens += usage.PromptTokens
	m.outputTokens += usage.CompletionTokens

	percent := m.percentUsed()

	if percent >= m.warningThreshold && !m.warningFired {
		m.warningFired = true
		if m.onAlert != nil {
			m.onAlert(CostAlert{
				Used:      m.used,
				Budget:    m.budget,
				Percent:   percent,
				Timestamp: time.Now(),
				AlertType: AlertTypeWarning,
			})
		}
	}

	if m.used >= m.budget {
		if m.onAlert != nil {
			m.onAlert(CostAlert{
				Used:      m.used,
				Budget:    m.budget,
				Percent:   percent,
				Timestamp: time.Now(),
				AlertType: AlertTypeCritical,
			})
		}
		return &ErrorInfo{
			Category:    CategoryQuotaExceeded,
			UserMessage: fmt.Sprintf("Token budget exceeded: used %d/%d tokens", m.used, m.budget),
		}
	}

	return nil
}

func (m *CostMonitor) percentUsed() float64 {
	if m.budget == 0 {
		return 0.0
	}
	return float64(m.used) / float64(m.budget)
}

// RemainingBudget returns the number of tokens remaining.
func (m *CostMonitor) RemainingBudget() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	remaining := m.budget - m.used
	if remaining < 0 {
		return 0
	}
	return remaining
}

// Reset resets the usage counter while keeping the budget.
func (m *CostMonitor) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.used = 0
	m.inputTokens = 0
	m.outputTokens = 0
	m.warningFired = false
	m.startTime = time.Now()
}
