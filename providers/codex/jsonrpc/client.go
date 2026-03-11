package jsonrpc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
)

// Client manages JSON-RPC 2.0 communication over stdin/stdout.
type Client struct {
	mu sync.Mutex

	writer  io.Writer
	encoder *json.Encoder

	pending       map[int64]chan *Response
	nextID        atomic.Int64
	notifications chan *Notification
	done          chan struct{}
	closed        bool
	readErr       error
}

// NewClient creates a new JSON-RPC client from a reader/writer pair.
func NewClient(r io.Reader, w io.Writer) *Client {
	c := &Client{
		writer:        w,
		encoder:       json.NewEncoder(w),
		pending:       make(map[int64]chan *Response),
		notifications: make(chan *Notification, 100),
		done:          make(chan struct{}),
	}

	go c.readPump(r)
	return c
}

func (c *Client) readPump(r io.Reader) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 10*1024*1024)

	for scanner.Scan() {
		select {
		case <-c.done:
			return
		default:
		}

		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}

		var msg Message
		if err := json.Unmarshal(line, &msg); err != nil {
			continue
		}

		if msg.IsResponse() {
			c.handleResponse(msg.AsResponse())
		} else if msg.IsNotification() {
			c.handleNotification(msg.AsNotification())
		}
	}

	if err := scanner.Err(); err != nil {
		c.mu.Lock()
		c.readErr = err
		c.mu.Unlock()
	}

	c.mu.Lock()
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
	c.mu.Unlock()

	close(c.notifications)
}

func (c *Client) handleResponse(resp *Response) {
	if resp.ID == nil {
		return
	}

	c.mu.Lock()
	ch, ok := c.pending[*resp.ID]
	if ok {
		delete(c.pending, *resp.ID)
	}
	c.mu.Unlock()

	if ok {
		ch <- resp
		close(ch)
	}
}

func (c *Client) handleNotification(notif *Notification) {
	select {
	case c.notifications <- notif:
	default:
	}
}

// Call makes a synchronous JSON-RPC call and waits for the response.
func (c *Client) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, errors.New("client is closed")
	}

	id := c.nextID.Add(1)
	req := NewRequest(id, method, params)

	respChan := make(chan *Response, 1)
	c.pending[id] = respChan
	c.mu.Unlock()

	c.mu.Lock()
	err := c.encoder.Encode(req)
	c.mu.Unlock()

	if err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, fmt.Errorf("failed to send request: %w", err)
	}

	select {
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, ctx.Err()

	case resp, ok := <-respChan:
		if !ok {
			c.mu.Lock()
			err := c.readErr
			c.mu.Unlock()
			if err != nil {
				return nil, fmt.Errorf("connection closed: %w", err)
			}
			return nil, errors.New("connection closed")
		}

		if resp.Error != nil {
			return nil, resp.Error
		}
		return resp.Result, nil
	}
}

// Notifications returns the channel for receiving server notifications.
func (c *Client) Notifications() <-chan *Notification {
	return c.notifications
}

// Close shuts down the client.
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.closed {
		return nil
	}

	c.closed = true
	close(c.done)
	return nil
}

// Err returns any error from the read pump.
func (c *Client) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.readErr
}
