package bot

import (
	"context"
	"fmt"
	"log/slog"

	telegram "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/dlisin/tg-fuel-tracker-bot/internal/bot/conversation"
	"github.com/dlisin/tg-fuel-tracker-bot/internal/config"
	"github.com/dlisin/tg-fuel-tracker-bot/internal/infrastructure/cache"
	"github.com/dlisin/tg-fuel-tracker-bot/internal/infrastructure/scheduler"
	"github.com/dlisin/tg-fuel-tracker-bot/internal/service"
)

type Bot struct {
	logger          *slog.Logger
	cfg             config.BotConfig
	commandRegistry *CommandRegistry
	taskRegistry    *TaskRegistry
	conversation    *conversation.Manager
}

func New(logger *slog.Logger, cfg config.BotConfig, service service.BotService, stateCache cache.Cache, scheduler scheduler.Scheduler) *Bot {
	conversationManager := conversation.NewManager(logger, stateCache)

	return &Bot{
		logger:          logger,
		cfg:             cfg,
		commandRegistry: NewCommandRegistry(logger, service, conversationManager),
		taskRegistry:    NewTaskRegistry(logger, cfg.Tasks, service, scheduler),
		conversation:    conversationManager,
	}
}

func (b *Bot) Run(ctx context.Context) error {
	botAPI, err := telegram.New(
		b.cfg.Token,
		telegram.WithDebug(),
		telegram.WithDefaultHandler(b.defaultHandler),
	)
	if err != nil {
		return fmt.Errorf("unable to create bot API: %w", err)
	}

	if err := b.commandRegistry.Register(botAPI); err != nil {
		return fmt.Errorf("unable to register commands: %w", err)
	}

	botAPI.RegisterHandler(
		telegram.HandlerTypeCallbackQueryData,
		conversation.CallbackPrefix(),
		telegram.MatchTypePrefix,
		b.callbackHandler,
	)

	if err := b.taskRegistry.Register(botAPI); err != nil {
		return fmt.Errorf("unable to register tasks: %w", err)
	}

	botAPI.Start(ctx)

	return nil
}

func (b *Bot) defaultHandler(ctx context.Context, _ *telegram.Bot, update *models.Update) {
	if update.Message == nil || update.Message.From == nil || update.Message.Text == "" {
		return
	}

	event := conversation.Event{
		Type: conversation.EventTypeMessage,
		Key: conversation.SessionKey{
			ChatID: update.Message.Chat.ID,
			UserID: update.Message.From.ID,
		},
		Text:      update.Message.Text,
		MessageID: update.Message.ID,
	}

	if _, err := b.conversation.Handle(ctx, event); err != nil {
		b.logger.ErrorContext(ctx, "unable to handle conversation message", slog.Any("error", err))
	}
}

func (b *Bot) callbackHandler(ctx context.Context, botAPI *telegram.Bot, update *models.Update) {
	query := update.CallbackQuery
	if query == nil {
		return
	}

	_, _ = botAPI.AnswerCallbackQuery(ctx, &telegram.AnswerCallbackQueryParams{
		CallbackQueryID: query.ID,
	})

	flow, action, payload, err := conversation.ParseCallbackData(query.Data)
	if err != nil {
		b.logger.WarnContext(ctx, "invalid conversation callback", slog.Any("error", err))
		return
	}

	chatID, messageID, ok := callbackMessage(query)
	if !ok {
		return
	}

	handled, err := b.conversation.Handle(ctx, conversation.Event{
		Type: conversation.EventTypeCallback,
		Key: conversation.SessionKey{
			ChatID: chatID,
			UserID: query.From.ID,
		},
		Flow:      flow,
		Action:    action,
		Payload:   payload,
		MessageID: messageID,
	})
	if err != nil {
		b.logger.ErrorContext(ctx, "unable to handle conversation callback", slog.Any("error", err))
		return
	}

	if handled {
		if _, err := botAPI.EditMessageReplyMarkup(ctx, &telegram.EditMessageReplyMarkupParams{
			ChatID:    chatID,
			MessageID: messageID,
		}); err != nil {
			b.logger.WarnContext(ctx, "unable to remove conversation keyboard", slog.Any("error", err))
		}

		return
	}

	_, err = botAPI.SendMessage(ctx, &telegram.SendMessageParams{
		ChatID: chatID,
		Text:   "⚠️ Этот сценарий уже завершён или устарел. Запустите команду заново.",
	})
	if err != nil {
		b.logger.ErrorContext(ctx, "unable to send stale conversation message", slog.Any("error", err))
	}
}

func callbackMessage(query *models.CallbackQuery) (int64, int, bool) {
	if query.Message.Message != nil {
		return query.Message.Message.Chat.ID, query.Message.Message.ID, true
	}
	if query.Message.InaccessibleMessage != nil {
		return query.Message.InaccessibleMessage.Chat.ID, query.Message.InaccessibleMessage.MessageID, true
	}

	return 0, 0, false
}
