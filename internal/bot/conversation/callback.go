package conversation

import (
	"fmt"
	"strings"
)

const callbackPrefix = "conversation:"

func CallbackData(flow FlowName, action, payload string) string {
	value := callbackPrefix + string(flow) + ":" + action
	if payload != "" {
		value += ":" + payload
	}

	return value
}

func ParseCallbackData(value string) (FlowName, string, string, error) {
	if !strings.HasPrefix(value, callbackPrefix) {
		return "", "", "", fmt.Errorf("invalid conversation callback prefix")
	}

	parts := strings.SplitN(strings.TrimPrefix(value, callbackPrefix), ":", 3)
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return "", "", "", fmt.Errorf("invalid conversation callback data")
	}

	payload := ""
	if len(parts) == 3 {
		payload = parts[2]
	}

	return FlowName(parts[0]), parts[1], payload, nil
}

func CallbackPrefix() string {
	return callbackPrefix
}
