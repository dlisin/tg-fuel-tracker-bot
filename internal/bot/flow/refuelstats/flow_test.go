package refuelstats

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	telegram "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/stretchr/testify/require"

	"github.com/dlisin/tg-fuel-tracker-bot/internal/bot/conversation"
	"github.com/dlisin/tg-fuel-tracker-bot/internal/config"
	"github.com/dlisin/tg-fuel-tracker-bot/internal/domain"
	"github.com/dlisin/tg-fuel-tracker-bot/internal/infrastructure/cache/memory"
	"github.com/dlisin/tg-fuel-tracker-bot/internal/service"
)

type fakeService struct {
	cars        []domain.Car
	stats       *service.RefuelStats
	statsParams service.GetRefuelsForPeriodParams
	statsCalls  int
}

func (s *fakeService) GetUserCars(context.Context, domain.TelegramID) ([]domain.Car, error) {
	return s.cars, nil
}

func (s *fakeService) GetRefuelStatsForPeriod(_ context.Context, _ domain.TelegramID, params service.GetRefuelsForPeriodParams) (*service.RefuelStats, error) {
	s.statsParams = params
	s.statsCalls++
	return s.stats, nil
}

type fakeSender struct {
	messages []*telegram.SendMessageParams
}

func (s *fakeSender) SendMessage(_ context.Context, params *telegram.SendMessageParams) (*models.Message, error) {
	s.messages = append(s.messages, params)
	return &models.Message{}, nil
}

func TestFlowSelectCarAndLastMonth(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, time.December, 8, 12, 0, 0, 0, time.FixedZone("MSK", 3*60*60))
	botService := &fakeService{
		cars: []domain.Car{
			{ID: 1, RegNumber: domain.RegNumber("A111AA77")},
			{ID: 2, RegNumber: domain.RegNumber("B222BB77")},
		},
		stats: &service.RefuelStats{Entries: 2},
	}
	sender := &fakeSender{}
	flow := New(sender, botService)
	flow.now = func() time.Time { return now }
	manager := newManager(t, flow)
	key := conversation.SessionKey{ChatID: 10, UserID: 20}

	require.NoError(t, manager.Start(ctx, Name, conversation.Event{Type: conversation.EventTypeStart, Key: key}))
	session := requireSession(t, manager, key, StateSelectCar)
	require.Empty(t, session.Data)
	require.Len(t, sender.messages, 1)
	require.Len(t, sender.messages[0].ReplyMarkup.(*models.InlineKeyboardMarkup).InlineKeyboard, 3)

	handled, err := manager.Handle(ctx, conversation.Event{
		Type:    conversation.EventTypeCallback,
		Key:     key,
		Flow:    Name,
		Action:  actionCar,
		Payload: "2",
	})
	require.NoError(t, err)
	require.True(t, handled)
	session = requireSession(t, manager, key, StateSelectPeriod)
	data, err := conversation.DecodeData[Data](session)
	require.NoError(t, err)
	require.Equal(t, domain.CarID(2), data.CarID)

	handled, err = manager.Handle(ctx, conversation.Event{
		Type:    conversation.EventTypeCallback,
		Key:     key,
		Flow:    Name,
		Action:  actionPeriod,
		Payload: periodMonth,
	})
	require.NoError(t, err)
	require.True(t, handled)
	require.Equal(t, 1, botService.statsCalls)
	require.Equal(t, now.AddDate(0, -1, 0), botService.statsParams.From)
	require.Equal(t, now, botService.statsParams.To)
	require.Equal(t, domain.RegNumber("B222BB77"), botService.statsParams.RegNumber)

	session, err = manager.Get(ctx, key)
	require.NoError(t, err)
	require.Nil(t, session)
}

func TestFlowCustomPeriodValidation(t *testing.T) {
	ctx := context.Background()
	location := time.FixedZone("MSK", 3*60*60)
	botService := &fakeService{
		cars:  []domain.Car{{ID: 1, RegNumber: domain.RegNumber("A111AA77")}},
		stats: &service.RefuelStats{Entries: 2},
	}
	sender := &fakeSender{}
	flow := New(sender, botService)
	flow.now = func() time.Time {
		return time.Date(2026, time.December, 8, 12, 0, 0, 0, location)
	}
	manager := newManager(t, flow)
	key := conversation.SessionKey{ChatID: 10, UserID: 20}

	require.NoError(t, manager.Start(ctx, Name, conversation.Event{Type: conversation.EventTypeStart, Key: key}))
	requireSession(t, manager, key, StateSelectPeriod)

	_, err := manager.Handle(ctx, conversation.Event{
		Type:    conversation.EventTypeCallback,
		Key:     key,
		Flow:    Name,
		Action:  actionPeriod,
		Payload: periodCustom,
	})
	require.NoError(t, err)
	requireSession(t, manager, key, StateEnterFrom)

	_, err = manager.Handle(ctx, conversation.Event{Type: conversation.EventTypeMessage, Key: key, Text: "08.11.2026"})
	require.NoError(t, err)
	requireSession(t, manager, key, StateEnterFrom)

	_, err = manager.Handle(ctx, conversation.Event{Type: conversation.EventTypeMessage, Key: key, Text: "2026-11-01"})
	require.NoError(t, err)
	requireSession(t, manager, key, StateEnterTo)

	_, err = manager.Handle(ctx, conversation.Event{Type: conversation.EventTypeMessage, Key: key, Text: "2026-10-31"})
	require.NoError(t, err)
	requireSession(t, manager, key, StateEnterTo)

	_, err = manager.Handle(ctx, conversation.Event{Type: conversation.EventTypeMessage, Key: key, Text: "2026-11-30"})
	require.NoError(t, err)
	require.Equal(t, 1, botService.statsCalls)
	require.True(t, time.Date(2026, time.November, 1, 0, 0, 0, 0, location).Equal(botService.statsParams.From))
	require.True(t, time.Date(2026, time.November, 30, 23, 59, 59, int(time.Second-time.Nanosecond), location).Equal(botService.statsParams.To))

	session, err := manager.Get(ctx, key)
	require.NoError(t, err)
	require.Nil(t, session)
}

func newManager(t *testing.T, flow *Flow) *conversation.Manager {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	stateCache := memory.New(logger, config.CacheConfig{TTL: time.Hour})
	manager := conversation.NewManager(logger, stateCache)
	require.NoError(t, manager.Register(flow))
	return manager
}

func requireSession(t *testing.T, manager *conversation.Manager, key conversation.SessionKey, state conversation.State) *conversation.Session {
	t.Helper()
	session, err := manager.Get(context.Background(), key)
	require.NoError(t, err)
	require.NotNil(t, session)
	require.Equal(t, state, session.State)
	return session
}
