package conversation

import (
	"encoding/json"
	"fmt"
	"time"
)

type Session struct {
	Flow  FlowName        `json:"flow"`
	State State           `json:"state"`
	Data  json.RawMessage `json:"data,omitempty"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func encodeData(data any) (json.RawMessage, error) {
	if data == nil {
		return nil, nil
	}

	value, err := json.Marshal(data)
	if err != nil {
		return nil, fmt.Errorf("unable to marshal conversation data: %w", err)
	}

	return value, nil
}

func DecodeData[T any](session *Session) (T, error) {
	var result T
	if session == nil || len(session.Data) == 0 {
		return result, nil
	}

	if err := json.Unmarshal(session.Data, &result); err != nil {
		return result, fmt.Errorf("unable to unmarshal conversation data: %w", err)
	}

	return result, nil
}
