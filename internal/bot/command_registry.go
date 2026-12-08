package bot

import (
	"context"
	"log/slog"

	"github.com/dlisin/tg-fuel-tracker-bot/internal/bot/command"
	"github.com/dlisin/tg-fuel-tracker-bot/internal/bot/conversation"
	"github.com/dlisin/tg-fuel-tracker-bot/internal/bot/flow/refuelstats"
	"github.com/dlisin/tg-fuel-tracker-bot/internal/service"
	telegram "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type Command interface {
	Process(ctx context.Context, msg *models.Message) error
}

type CommandRegistry struct {
	logger       *slog.Logger
	service      service.BotService
	conversation *conversation.Manager
}

func NewCommandRegistry(logger *slog.Logger, service service.BotService, conversationManager *conversation.Manager) *CommandRegistry {
	return &CommandRegistry{
		logger: logger.With(
			slog.String("component", "CommandRegistry"),
		),
		service:      service,
		conversation: conversationManager,
	}
}

func (r *CommandRegistry) Register(botAPI *telegram.Bot) error {
	if err := r.conversation.Register(refuelstats.New(botAPI, r.service)); err != nil {
		return err
	}

	r.registerCommand(botAPI, "start", command.NewStartCommand(botAPI, r.service))
	r.registerCommand(botAPI, "cancel", command.NewCancelCommand(botAPI, r.service, r.conversation))
	// r.registerCommand(botAPI, "car_add", command.NewCarAddCommand(botAPI, r.service)
	r.registerCommand(botAPI, "refuel_add", command.NewRefuelAddCommand(botAPI, r.service))
	r.registerCommand(botAPI, "refuel_delete", command.NewRefuelDeleteCommand(botAPI, r.service))
	r.registerCommand(botAPI, "refuel_list", command.NewRefuelListCommand(botAPI, r.service))
	r.registerCommand(botAPI, "refuel_stats", command.NewRefuelStatsCommand(botAPI, r.service, r.conversation))

	return nil
}

func (r *CommandRegistry) registerCommand(botAPI *telegram.Bot, commandName string, handler Command) {
	botAPI.RegisterHandler(
		telegram.HandlerTypeMessageText,
		commandName,
		telegram.MatchTypeCommandStartOnly,
		r.commandHandler(commandName, handler),
	)
}

func (r *CommandRegistry) commandHandler(commandName string, handler Command) telegram.HandlerFunc {
	return func(ctx context.Context, _ *telegram.Bot, update *models.Update) {
		msg := update.Message
		if msg == nil || msg.From == nil {
			return
		}

		logger := r.logger.With(
			slog.String("operation", "ProcessCommand"),
			slog.String("command", commandName),
			slog.Int64("chatId", msg.Chat.ID),
			slog.Int64("userId", msg.From.ID),
		)

		logger.InfoContext(ctx, "operation started")

		if commandName != "cancel" {
			if err := r.conversation.Finish(ctx, conversation.SessionKey{
				ChatID: msg.Chat.ID,
				UserID: msg.From.ID,
			}); err != nil {
				logger.ErrorContext(ctx, "unable to finish active conversation", slog.Any("error", err))
				return
			}
		}

		if err := handler.Process(ctx, msg); err != nil {
			logger.ErrorContext(ctx, "operation failed", slog.Any("error", err))
			return
		}

		logger.InfoContext(ctx, "operation completed")
	}
}
