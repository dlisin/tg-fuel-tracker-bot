package conversation

import "fmt"

type FlowName string

type State string

type EventType string

const (
	EventTypeStart    EventType = "start"
	EventTypeMessage  EventType = "message"
	EventTypeCallback EventType = "callback"
)

type SessionKey struct {
	ChatID int64
	UserID int64
}

func (k SessionKey) String() string {
	return fmt.Sprintf("conversation:%d:%d", k.ChatID, k.UserID)
}

type Event struct {
	Type EventType
	Key  SessionKey
	Flow FlowName

	Text      string
	Action    string
	Payload   string
	MessageID int
}
