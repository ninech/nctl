package application

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestShortDuration(t *testing.T) {
	t.Parallel()

	for d, want := range map[time.Duration]string{
		30 * time.Second:           "30s",
		time.Minute:                "1m",
		90 * time.Second:           "1m30s",
		30 * time.Minute:           "30m",
		time.Hour:                  "1h",
		90 * time.Minute:           "1h30m",
		time.Hour + 30*time.Second: "1h0m30s",
		1500 * time.Millisecond:    "1.5s",
	} {
		t.Run(want, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, want, shortDuration(d))
		})
	}
}
