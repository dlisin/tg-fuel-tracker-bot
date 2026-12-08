package command

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestParseListCommandArgsCustomPeriodIncludesWholeEndDate(t *testing.T) {
	args, err := parseListCommandArgs("2026-11-01 2026-11-30")
	require.NoError(t, err)

	require.Equal(t, time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC), args.From)
	require.Equal(t, time.Date(2026, time.November, 30, 23, 59, 59, int(time.Second-time.Nanosecond), time.UTC), args.To)
}
