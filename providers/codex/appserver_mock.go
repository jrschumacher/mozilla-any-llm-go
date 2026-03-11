package codex

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/mozilla-ai/any-llm-go/providers/codex/jsonrpc"
)

// MockAppServer is a mock implementation of AppServer for testing.
type MockAppServer struct {
	mu sync.Mutex

	running       bool
	initialized   bool
	notifications chan *jsonrpc.Notification

	OnStart      func(ctx context.Context) error
	OnStop       func() error
	OnInitialize func(ctx context.Context) error
	OnStartThread func(ctx context.Context) (string, error)
	OnStartTurn  func(ctx context.Context, threadID string, input []jsonrpc.Input, policy jsonrpc.ApprovalPolicy) error
}

var _ AppServer = &MockAppServer{}

// NewMockAppServer creates a new mock app-server.
func NewMockAppServer() *MockAppServer {
	return &MockAppServer{
		notifications: make(chan *jsonrpc.Notification, 100),
	}
}

// Start implements AppServer.Start.
func (m *MockAppServer) Start(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.OnStart != nil {
		if err := m.OnStart(ctx); err != nil {
			return err
		}
	}

	m.running = true
	return nil
}

// Stop implements AppServer.Stop.
func (m *MockAppServer) Stop() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.OnStop != nil {
		if err := m.OnStop(); err != nil {
			return err
		}
	}

	m.running = false
	m.initialized = false
	return nil
}

// Initialize implements AppServer.Initialize.
func (m *MockAppServer) Initialize(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.OnInitialize != nil {
		if err := m.OnInitialize(ctx); err != nil {
			return err
		}
	}

	m.initialized = true
	return nil
}

// StartThread implements AppServer.StartThread.
func (m *MockAppServer) StartThread(ctx context.Context) (string, error) {
	if m.OnStartThread != nil {
		return m.OnStartThread(ctx)
	}
	return "mock-thread-id", nil
}

// StartTurn implements AppServer.StartTurn.
func (m *MockAppServer) StartTurn(ctx context.Context, threadID string, input []jsonrpc.Input, policy jsonrpc.ApprovalPolicy) error {
	if m.OnStartTurn != nil {
		return m.OnStartTurn(ctx, threadID, input, policy)
	}
	return nil
}

// Notifications implements AppServer.Notifications.
func (m *MockAppServer) Notifications() <-chan *jsonrpc.Notification {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.notifications
}

// IsRunning implements AppServer.IsRunning.
func (m *MockAppServer) IsRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running
}

// Client implements AppServer.Client.
func (m *MockAppServer) Client() *jsonrpc.Client {
	return nil
}

// SendNotification sends a mock notification.
func (m *MockAppServer) SendNotification(method string, params any) {
	m.mu.Lock()
	defer m.mu.Unlock()

	var rawParams []byte
	switch p := params.(type) {
	case []byte:
		rawParams = p
	default:
		var err error
		rawParams, err = json.Marshal(params)
		if err != nil {
			return
		}
	}

	m.notifications <- &jsonrpc.Notification{
		JSONRPC: "2.0",
		Method:  method,
		Params:  rawParams,
	}
}

// CloseNotifications closes the notifications channel, signaling end of stream.
func (m *MockAppServer) CloseNotifications() {
	m.mu.Lock()
	defer m.mu.Unlock()
	close(m.notifications)
}
