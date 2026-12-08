package conversation

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"sync"
	"time"

	"github.com/dlisin/tg-fuel-tracker-bot/internal/infrastructure/cache"
)

var (
	ErrFlowAlreadyRegistered = errors.New("conversation flow already registered")
	ErrFlowNotFound          = errors.New("conversation flow not found")
	ErrSessionNotFound       = errors.New("conversation session not found")
)

const actionCancel = "cancel"

type Manager struct {
	logger *slog.Logger
	cache  cache.Cache
	flows  map[FlowName]Flow
	locks  [64]sync.Mutex
	now    func() time.Time
}

func NewManager(logger *slog.Logger, stateCache cache.Cache) *Manager {
	return &Manager{
		logger: logger.With(slog.String("component", "ConversationManager")),
		cache:  stateCache,
		flows:  make(map[FlowName]Flow),
		now:    time.Now,
	}
}

func (m *Manager) Register(flow Flow) error {
	if flow == nil || flow.Name() == "" {
		return fmt.Errorf("register conversation flow: %w", ErrFlowNotFound)
	}

	if _, exists := m.flows[flow.Name()]; exists {
		return fmt.Errorf("register %q: %w", flow.Name(), ErrFlowAlreadyRegistered)
	}

	m.flows[flow.Name()] = flow
	return nil
}

func (m *Manager) Start(ctx context.Context, flowName FlowName, event Event) error {
	flow, exists := m.flows[flowName]
	if !exists {
		return fmt.Errorf("start %q: %w", flowName, ErrFlowNotFound)
	}

	lock := m.lockFor(event.Key)
	lock.Lock()
	defer lock.Unlock()

	now := m.now()
	session := &Session{
		Flow:      flowName,
		State:     flow.InitialState(),
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := m.save(ctx, event.Key, session); err != nil {
		return err
	}

	flowCtx := &Context{manager: m, key: event.Key, session: session}
	if err := flow.Start(ctx, flowCtx, event); err != nil {
		deleteErr := m.delete(ctx, event.Key)
		return errors.Join(fmt.Errorf("start conversation flow %q: %w", flowName, err), deleteErr)
	}

	return nil
}

func (m *Manager) Handle(ctx context.Context, event Event) (bool, error) {
	lock := m.lockFor(event.Key)
	lock.Lock()
	defer lock.Unlock()

	session, err := m.load(ctx, event.Key)
	if err != nil {
		return false, err
	}
	if session == nil {
		return false, nil
	}

	if event.Flow != "" && event.Flow != session.Flow {
		return false, nil
	}

	flow, exists := m.flows[session.Flow]
	if !exists {
		return false, fmt.Errorf("handle %q: %w", session.Flow, ErrFlowNotFound)
	}

	flowCtx := &Context{manager: m, key: event.Key, session: session}
	if event.Action == actionCancel {
		cancelErr := flow.Cancel(ctx, flowCtx, event)
		deleteErr := m.delete(ctx, event.Key)
		return true, errors.Join(cancelErr, deleteErr)
	}

	if err := flow.Handle(ctx, flowCtx, event); err != nil {
		return true, fmt.Errorf("handle conversation flow %q: %w", session.Flow, err)
	}

	return true, nil
}

func (m *Manager) Cancel(ctx context.Context, event Event) (bool, error) {
	event.Action = actionCancel
	return m.Handle(ctx, event)
}

// Finish removes an active session without invoking the flow cancellation
// handler. It is used when another command replaces the current conversation.
func (m *Manager) Finish(ctx context.Context, key SessionKey) error {
	lock := m.lockFor(key)
	lock.Lock()
	defer lock.Unlock()

	return m.delete(ctx, key)
}

func (m *Manager) Get(ctx context.Context, key SessionKey) (*Session, error) {
	lock := m.lockFor(key)
	lock.Lock()
	defer lock.Unlock()

	return m.load(ctx, key)
}

func (m *Manager) transition(ctx context.Context, key SessionKey, session *Session, state State, data any) (*Session, error) {
	if session == nil {
		return nil, ErrSessionNotFound
	}
	if state == "" {
		return nil, fmt.Errorf("conversation state must not be empty")
	}

	encodedData, err := encodeData(data)
	if err != nil {
		return nil, err
	}

	session.State = state
	session.Data = encodedData
	session.UpdatedAt = m.now()
	if err := m.save(ctx, key, session); err != nil {
		return nil, err
	}

	return session, nil
}

func (m *Manager) load(ctx context.Context, key SessionKey) (*Session, error) {
	var session Session
	found, err := m.cache.Get(ctx, key.String(), &session)
	if err != nil {
		return nil, fmt.Errorf("load conversation session: %w", err)
	}
	if !found {
		return nil, nil
	}

	return &session, nil
}

func (m *Manager) save(ctx context.Context, key SessionKey, session *Session) error {
	if err := m.cache.Set(ctx, key.String(), session); err != nil {
		return fmt.Errorf("save conversation session: %w", err)
	}

	return nil
}

func (m *Manager) delete(ctx context.Context, key SessionKey) error {
	if err := m.cache.Delete(ctx, key.String()); err != nil {
		return fmt.Errorf("delete conversation session: %w", err)
	}

	return nil
}

func (m *Manager) lockFor(key SessionKey) *sync.Mutex {
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(key.String()))

	return &m.locks[hash.Sum32()%uint32(len(m.locks))]
}
