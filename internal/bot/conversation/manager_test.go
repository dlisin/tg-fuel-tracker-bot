package conversation

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/dlisin/tg-fuel-tracker-bot/internal/config"
	"github.com/dlisin/tg-fuel-tracker-bot/internal/infrastructure/cache/memory"
	"github.com/stretchr/testify/require"
)

const (
	testFlowName     FlowName = "test"
	testInitialState State    = "initial"
	testHandledState State    = "handled"
)

type testData struct {
	Count int `json:"count"`
}

type testFlow struct {
	cancelled bool
}

func (f *testFlow) Name() FlowName {
	return testFlowName
}

func (f *testFlow) InitialState() State {
	return testInitialState
}

func (f *testFlow) Start(ctx context.Context, flowCtx *Context, _ Event) error {
	return flowCtx.Transition(ctx, testInitialState, testData{})
}

func (f *testFlow) Handle(ctx context.Context, flowCtx *Context, _ Event) error {
	data, err := DecodeData[testData](flowCtx.Session())
	if err != nil {
		return err
	}

	data.Count++
	return flowCtx.Transition(ctx, testHandledState, data)
}

func (f *testFlow) Cancel(_ context.Context, _ *Context, _ Event) error {
	f.cancelled = true
	return nil
}

func TestManagerLifecycle(t *testing.T) {
	ctx := context.Background()
	manager := newTestManager()
	flow := &testFlow{}
	require.NoError(t, manager.Register(flow))
	require.ErrorIs(t, manager.Register(flow), ErrFlowAlreadyRegistered)

	key := SessionKey{ChatID: 100, UserID: 200}
	event := Event{Type: EventTypeStart, Key: key}
	require.NoError(t, manager.Start(ctx, testFlowName, event))

	session, err := manager.Get(ctx, key)
	require.NoError(t, err)
	require.Equal(t, testInitialState, session.State)
	data, err := DecodeData[testData](session)
	require.NoError(t, err)
	require.Zero(t, data.Count)

	handled, err := manager.Handle(ctx, Event{Type: EventTypeMessage, Key: key, Text: "next"})
	require.NoError(t, err)
	require.True(t, handled)

	session, err = manager.Get(ctx, key)
	require.NoError(t, err)
	require.Equal(t, testHandledState, session.State)
	data, err = DecodeData[testData](session)
	require.NoError(t, err)
	require.Equal(t, 1, data.Count)

	handled, err = manager.Cancel(ctx, Event{Type: EventTypeMessage, Key: key})
	require.NoError(t, err)
	require.True(t, handled)
	require.True(t, flow.cancelled)

	session, err = manager.Get(ctx, key)
	require.NoError(t, err)
	require.Nil(t, session)
}

func TestManagerRejectsStaleCallback(t *testing.T) {
	ctx := context.Background()
	manager := newTestManager()
	require.NoError(t, manager.Register(&testFlow{}))

	key := SessionKey{ChatID: 100, UserID: 200}
	require.NoError(t, manager.Start(ctx, testFlowName, Event{Type: EventTypeStart, Key: key}))

	handled, err := manager.Handle(ctx, Event{
		Type: EventTypeCallback,
		Key:  key,
		Flow: "another_flow",
	})
	require.NoError(t, err)
	require.False(t, handled)

	session, err := manager.Get(ctx, key)
	require.NoError(t, err)
	require.Equal(t, testInitialState, session.State)
}

func TestManagerSerializesEventsForSession(t *testing.T) {
	ctx := context.Background()
	manager := newTestManager()
	require.NoError(t, manager.Register(&testFlow{}))

	key := SessionKey{ChatID: 100, UserID: 200}
	require.NoError(t, manager.Start(ctx, testFlowName, Event{Type: EventTypeStart, Key: key}))

	const eventCount = 50
	var waitGroup sync.WaitGroup
	waitGroup.Add(eventCount)
	for range eventCount {
		go func() {
			defer waitGroup.Done()
			handled, err := manager.Handle(ctx, Event{Type: EventTypeMessage, Key: key})
			require.NoError(t, err)
			require.True(t, handled)
		}()
	}
	waitGroup.Wait()

	session, err := manager.Get(ctx, key)
	require.NoError(t, err)
	data, err := DecodeData[testData](session)
	require.NoError(t, err)
	require.Equal(t, eventCount, data.Count)
}

func TestCallbackData(t *testing.T) {
	value := CallbackData("refuel_stats", "period", "month")
	require.Equal(t, "conversation:refuel_stats:period:month", value)

	flow, action, payload, err := ParseCallbackData(value)
	require.NoError(t, err)
	require.Equal(t, FlowName("refuel_stats"), flow)
	require.Equal(t, "period", action)
	require.Equal(t, "month", payload)
}

func newTestManager() *Manager {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	stateCache := memory.New(logger, config.CacheConfig{TTL: time.Hour})
	return NewManager(logger, stateCache)
}
