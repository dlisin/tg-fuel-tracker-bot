package command

import (
	"context"

	telegram "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/dlisin/tg-fuel-tracker-bot/internal/bot/conversation"
	"github.com/dlisin/tg-fuel-tracker-bot/internal/service"
)

type CancelCommand struct {
	commonCommand
	conversation *conversation.Manager
}

func NewCancelCommand(botAPI *telegram.Bot, botService service.BotService, conversationManager *conversation.Manager) *CancelCommand {
	return &CancelCommand{
		commonCommand: commonCommand{
			botAPI:  botAPI,
			service: botService,
		},
		conversation: conversationManager,
	}
}

func (h *CancelCommand) Process(ctx context.Context, msg *models.Message) error {
	handled, err := h.conversation.Cancel(ctx, conversation.Event{
		Type: conversation.EventTypeMessage,
		Key: conversation.SessionKey{
			ChatID: msg.Chat.ID,
			UserID: msg.From.ID,
		},
		Text:      msg.Text,
		MessageID: msg.ID,
	})
	if err != nil {
		return err
	}
	if handled {
		return nil
	}

	return h.sendMessage(ctx, msg.Chat.ID, "ℹ️ Нет активного действия")
}
