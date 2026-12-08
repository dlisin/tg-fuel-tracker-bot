package refuelstats

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/CloudyKit/jet/v6"
	telegram "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/dlisin/tg-fuel-tracker-bot/internal/bot/conversation"
	"github.com/dlisin/tg-fuel-tracker-bot/internal/bot/template"
	"github.com/dlisin/tg-fuel-tracker-bot/internal/domain"
	"github.com/dlisin/tg-fuel-tracker-bot/internal/service"
)

const (
	Name conversation.FlowName = "refuel_stats"

	StateSelectCar    conversation.State = "select_car"
	StateSelectPeriod conversation.State = "select_period"
	StateEnterFrom    conversation.State = "enter_from"
	StateEnterTo      conversation.State = "enter_to"

	actionCar    = "car"
	actionPeriod = "period"
	actionCancel = "cancel"

	periodMonth  = "month"
	periodAll    = "all"
	periodCustom = "custom"
)

type Service interface {
	GetUserCars(ctx context.Context, userID domain.TelegramID) ([]domain.Car, error)
	GetRefuelStatsForPeriod(ctx context.Context, userID domain.TelegramID, params service.GetRefuelsForPeriodParams) (*service.RefuelStats, error)
}

type MessageSender interface {
	SendMessage(ctx context.Context, params *telegram.SendMessageParams) (*models.Message, error)
}

type Data struct {
	CarID     domain.CarID     `json:"carId"`
	RegNumber domain.RegNumber `json:"regNumber"`
	From      time.Time        `json:"from,omitempty"`
}

type Flow struct {
	botAPI  MessageSender
	service Service
	now     func() time.Time
}

func New(botAPI MessageSender, botService Service) *Flow {
	return &Flow{
		botAPI:  botAPI,
		service: botService,
		now:     time.Now,
	}
}

func (f *Flow) Name() conversation.FlowName {
	return Name
}

func (f *Flow) InitialState() conversation.State {
	return StateSelectCar
}

func (f *Flow) Start(ctx context.Context, flowCtx *conversation.Context, event conversation.Event) error {
	cars, err := f.service.GetUserCars(ctx, domain.TelegramID(event.Key.UserID))
	if err != nil {
		return f.sendErrorAndComplete(ctx, flowCtx, event.Key.ChatID, err)
	}

	switch len(cars) {
	case 0:
		if err := f.sendMessage(ctx, event.Key.ChatID, "⚠️ Сначала добавьте автомобиль", nil); err != nil {
			return err
		}

		return flowCtx.Complete(ctx)

	case 1:
		return f.selectCar(ctx, flowCtx, event.Key.ChatID, cars[0])

	default:
		return f.sendMessage(ctx, event.Key.ChatID, "Выберите автомобиль:", carKeyboard(cars))
	}
}

func (f *Flow) Handle(ctx context.Context, flowCtx *conversation.Context, event conversation.Event) error {
	switch flowCtx.Session().State {
	case StateSelectCar:
		return f.handleCar(ctx, flowCtx, event)
	case StateSelectPeriod:
		return f.handlePeriod(ctx, flowCtx, event)
	case StateEnterFrom:
		return f.handleFrom(ctx, flowCtx, event)
	case StateEnterTo:
		return f.handleTo(ctx, flowCtx, event)
	default:
		return fmt.Errorf("unsupported refuel stats state %q", flowCtx.Session().State)
	}
}

func (f *Flow) Cancel(ctx context.Context, _ *conversation.Context, event conversation.Event) error {
	return f.sendMessage(ctx, event.Key.ChatID, "❌ Действие отменено", nil)
}

func (f *Flow) handleCar(ctx context.Context, flowCtx *conversation.Context, event conversation.Event) error {
	if event.Type != conversation.EventTypeCallback || event.Action != actionCar {
		return f.sendMessage(ctx, event.Key.ChatID, "Выберите автомобиль с помощью кнопок.", nil)
	}

	carID, err := strconv.ParseUint(event.Payload, 10, 64)
	if err != nil {
		return fmt.Errorf("parse car id: %w", err)
	}

	cars, err := f.service.GetUserCars(ctx, domain.TelegramID(event.Key.UserID))
	if err != nil {
		return f.sendErrorAndComplete(ctx, flowCtx, event.Key.ChatID, err)
	}

	for _, car := range cars {
		if car.ID == domain.CarID(carID) {
			return f.selectCar(ctx, flowCtx, event.Key.ChatID, car)
		}
	}

	if err := f.sendMessage(ctx, event.Key.ChatID, "⚠️ Автомобиль больше недоступен. Запустите команду заново.", nil); err != nil {
		return err
	}

	return flowCtx.Complete(ctx)
}

func (f *Flow) selectCar(ctx context.Context, flowCtx *conversation.Context, chatID int64, car domain.Car) error {
	data := Data{
		CarID:     car.ID,
		RegNumber: car.RegNumber,
	}
	if err := f.sendMessage(
		ctx,
		chatID,
		fmt.Sprintf("Автомобиль: %s\nВыберите период:", car.RegNumber),
		periodKeyboard(),
	); err != nil {
		return err
	}

	return flowCtx.Transition(ctx, StateSelectPeriod, data)
}

func (f *Flow) handlePeriod(ctx context.Context, flowCtx *conversation.Context, event conversation.Event) error {
	if event.Type != conversation.EventTypeCallback || event.Action != actionPeriod {
		return f.sendMessage(ctx, event.Key.ChatID, "Выберите период с помощью кнопок.", nil)
	}

	data, err := conversation.DecodeData[Data](flowCtx.Session())
	if err != nil {
		return err
	}

	switch event.Payload {
	case periodMonth:
		now := f.now()
		return f.showStats(ctx, flowCtx, event, data, period{
			Label: "за последний месяц",
			From:  now.AddDate(0, -1, 0),
			To:    now,
		})

	case periodAll:
		return f.showStats(ctx, flowCtx, event, data, period{Label: "за всё время"})

	case periodCustom:
		if err := f.sendMessage(ctx, event.Key.ChatID, "Введите дату начала периода в формате ГГГГ-ММ-ДД:", cancelKeyboard()); err != nil {
			return err
		}

		return flowCtx.Transition(ctx, StateEnterFrom, data)

	default:
		return fmt.Errorf("unsupported refuel stats period %q", event.Payload)
	}
}

func (f *Flow) handleFrom(ctx context.Context, flowCtx *conversation.Context, event conversation.Event) error {
	if event.Type != conversation.EventTypeMessage {
		return f.sendMessage(ctx, event.Key.ChatID, "Введите дату начала периода сообщением в формате ГГГГ-ММ-ДД.", cancelKeyboard())
	}

	from, err := time.ParseInLocation(time.DateOnly, event.Text, f.now().Location())
	if err != nil {
		return f.sendMessage(ctx, event.Key.ChatID, "⚠️ Неверный формат даты. Введите дату в формате ГГГГ-ММ-ДД.", cancelKeyboard())
	}

	data, err := conversation.DecodeData[Data](flowCtx.Session())
	if err != nil {
		return err
	}
	data.From = from

	if err := f.sendMessage(ctx, event.Key.ChatID, "Введите дату окончания периода в формате ГГГГ-ММ-ДД:", cancelKeyboard()); err != nil {
		return err
	}

	return flowCtx.Transition(ctx, StateEnterTo, data)
}

func (f *Flow) handleTo(ctx context.Context, flowCtx *conversation.Context, event conversation.Event) error {
	if event.Type != conversation.EventTypeMessage {
		return f.sendMessage(ctx, event.Key.ChatID, "Введите дату окончания периода сообщением в формате ГГГГ-ММ-ДД.", cancelKeyboard())
	}

	to, err := time.ParseInLocation(time.DateOnly, event.Text, f.now().Location())
	if err != nil {
		return f.sendMessage(ctx, event.Key.ChatID, "⚠️ Неверный формат даты. Введите дату в формате ГГГГ-ММ-ДД.", cancelKeyboard())
	}

	data, err := conversation.DecodeData[Data](flowCtx.Session())
	if err != nil {
		return err
	}
	if to.Before(data.From) {
		return f.sendMessage(ctx, event.Key.ChatID, "⚠️ Дата окончания не может быть раньше даты начала.", cancelKeyboard())
	}

	return f.showStats(ctx, flowCtx, event, data, period{
		Label: fmt.Sprintf("за период с %s по %s", data.From.Format(time.DateOnly), to.Format(time.DateOnly)),
		From:  data.From,
		To:    endOfDay(to),
	})
}

type period struct {
	Label string
	From  time.Time
	To    time.Time
}

type templateParams struct {
	Label string
}

func (f *Flow) showStats(ctx context.Context, flowCtx *conversation.Context, event conversation.Event, data Data, selectedPeriod period) error {
	stats, err := f.service.GetRefuelStatsForPeriod(ctx, domain.TelegramID(event.Key.UserID), service.GetRefuelsForPeriodParams{
		RegNumber: data.RegNumber,
		From:      selectedPeriod.From,
		To:        selectedPeriod.To,
	})
	if err != nil {
		return f.sendErrorAndComplete(ctx, flowCtx, event.Key.ChatID, err)
	}

	variables := jet.VarMap{}
	variables.Set("Params", templateParams{Label: selectedPeriod.Label})
	variables.Set("Car", domain.Car{ID: data.CarID, RegNumber: data.RegNumber})
	variables.Set("Stats", stats)

	message, err := template.Render("command/refuel_stats.jet", variables)
	if err != nil {
		return err
	}
	if err := f.sendMessage(ctx, event.Key.ChatID, message, nil); err != nil {
		return err
	}

	return flowCtx.Complete(ctx)
}

func (f *Flow) sendErrorAndComplete(ctx context.Context, flowCtx *conversation.Context, chatID int64, err error) error {
	if sendErr := f.sendMessage(ctx, chatID, userError(err), nil); sendErr != nil {
		return sendErr
	}

	return flowCtx.Complete(ctx)
}

func (f *Flow) sendMessage(ctx context.Context, chatID int64, text string, keyboard *models.InlineKeyboardMarkup) error {
	_, err := f.botAPI.SendMessage(ctx, &telegram.SendMessageParams{
		ChatID:      chatID,
		Text:        text,
		ParseMode:   models.ParseModeMarkdownV1,
		ReplyMarkup: keyboard,
	})
	if err != nil {
		return fmt.Errorf("send refuel stats message: %w", err)
	}

	return nil
}

func userError(err error) string {
	switch {
	case errors.Is(err, service.ErrCarNotFound):
		return "⚠️ Автомобиль не найден"
	case errors.Is(err, service.ErrStatsNotEnoughRefuels):
		return "⚠️ Недостаточно заправок для расчета статистики"
	default:
		return "❌ Не удалось выполнить операцию. Попробуйте позже"
	}
}

func carKeyboard(cars []domain.Car) *models.InlineKeyboardMarkup {
	rows := make([][]models.InlineKeyboardButton, 0, len(cars)+1)
	for _, car := range cars {
		rows = append(rows, []models.InlineKeyboardButton{{
			Text:         car.RegNumber.String(),
			CallbackData: conversation.CallbackData(Name, actionCar, strconv.FormatUint(uint64(car.ID), 10)),
		}})
	}

	rows = append(rows, cancelKeyboard().InlineKeyboard...)
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func periodKeyboard() *models.InlineKeyboardMarkup {
	return &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		{{Text: "Последний месяц", CallbackData: conversation.CallbackData(Name, actionPeriod, periodMonth)}},
		{{Text: "Всё время", CallbackData: conversation.CallbackData(Name, actionPeriod, periodAll)}},
		{{Text: "Выбрать даты", CallbackData: conversation.CallbackData(Name, actionPeriod, periodCustom)}},
		{{Text: "Отмена", CallbackData: conversation.CallbackData(Name, actionCancel, "")}},
	}}
}

func cancelKeyboard() *models.InlineKeyboardMarkup {
	return &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
		{{Text: "Отмена", CallbackData: conversation.CallbackData(Name, actionCancel, "")}},
	}}
}

func endOfDay(value time.Time) time.Time {
	return value.AddDate(0, 0, 1).Add(-time.Nanosecond)
}
