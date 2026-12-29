package sse

import (
	"context"
	"errors"
	"log/slog"
	"sync"
)

type Manager interface {
	Clients() []Client
	RegisterClient(context.Context, context.CancelFunc, Client)
	UnregisterClient(Client)
	Run(context.Context)

	// Send queues data for every client of the channel, and SendAll for every client. They never
	// wait: a client that has no room left is disconnected, so that the browser connects again and
	// loads what it missed.
	Send(clientId string, data any) error
	SendAll(data any) error
	// IsChannelConnected reports whether at least one client is currently
	// subscribed to the given channel. Used for real-time presence checks.
	IsChannelConnected(channel string) bool
}

type manager struct {
	logger     *slog.Logger
	mu         *sync.RWMutex
	clients    map[Client]context.CancelFunc
	register   chan regreq
	unregister chan regreq
	// stopped is closed when Run returns. Nothing reads register and unregister after that.
	stopped chan struct{}
}

// Send implements Manager.
func (m *manager) Send(channel string, data any) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var errs []error
	for c, disconnect := range m.clients {
		if c == nil {
			continue
		}
		if c.Channel() == channel {
			err := c.Write(Message{Data: data})
			if err != nil {
				disconnect()
				errs = append(errs, err)
			}
		}
	}

	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return nil
}

// IsChannelConnected implements Manager.
func (m *manager) IsChannelConnected(channel string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for c := range m.clients {
		if c != nil && c.Channel() == channel {
			return true
		}
	}
	return false
}

// SendAll implements Manager.
func (m *manager) SendAll(data any) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var errs []error
	for c, disconnect := range m.clients {
		if err := c.Write(Message{Data: data}); err != nil {
			disconnect()
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return nil
}

type regreq struct {
	context context.Context
	cancel  context.CancelFunc
	client  Client
	done    chan struct{}
}

func NewManager(logger *slog.Logger) Manager {
	return &manager{
		mu:         &sync.RWMutex{},
		logger:     logger,
		clients:    make(map[Client]context.CancelFunc),
		register:   make(chan regreq),
		unregister: make(chan regreq),
		stopped:    make(chan struct{}),
	}
}

// Clients returns the currently managed Clients.
func (m *manager) Clients() []Client {
	res := []Client{}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for c := range m.clients {
		res = append(res, c)
	}
	return res
}

// RegisterClient adds the Client to the Manager's store. If the Manager has stopped, it ends
// the Client's stream instead.
func (m *manager) RegisterClient(ctx context.Context, cf context.CancelFunc, c Client) {
	done := make(chan struct{})
	rr := regreq{
		context: ctx,
		cancel:  cf,
		client:  c,
		done:    done,
	}
	select {
	case m.register <- rr:
		<-done
	case <-m.stopped:
		cf()
	}
}

// UnregisterClient removes the Client from the Manager's store.
func (m *manager) UnregisterClient(c Client) {
	done := make(chan struct{})
	//nolint:exhaustruct
	rr := regreq{
		client: c,
		done:   done,
	}
	select {
	case m.unregister <- rr:
		<-done
	case <-m.stopped:
	}
}

// Run runs in its own goroutine processing (un)registration requests.
func (m *manager) Run(ctx context.Context) {
	defer close(m.stopped)

	// helper fn for cleaning up client
	cleanupClient := func(c Client) {
		cancel, ok := m.clients[c]
		if ok {
			cancel()
		}
		delete(m.clients, c)
		//nolint:errcheck
		c.Close()
	}

	for {
		select {
		case <-ctx.Done():
			m.mu.Lock()
			for c := range m.clients {
				cleanupClient(c)
			}
			m.mu.Unlock()
			return

		case rr := <-m.register:
			m.mu.Lock()
			m.clients[rr.client] = rr.cancel
			m.mu.Unlock()
			rr.done <- struct{}{}

		case rr := <-m.unregister:
			m.mu.Lock()
			if _, ok := m.clients[rr.client]; ok {
				cleanupClient(rr.client)
			}
			m.mu.Unlock()
			rr.done <- struct{}{}
		}
	}
}
