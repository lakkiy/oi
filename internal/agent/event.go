// Package agent runs a conversation in the caller's process.
package agent

import (
	"time"

	"github.com/lakkiy/oi/internal/provider"
)

type Event struct {
	Kind, Text   string
	Usage        provider.Usage
	Checkpoint   int
	ToolDuration time.Duration
}
