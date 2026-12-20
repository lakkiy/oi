// Package channel contains the small message boundary shared by chat adapters.
// No session, credentials or agent implementation crosses this boundary.
package channel

import "context"

type Incoming struct {
	Source string
	ID     int64
	Chat   string
	Text   string
}

type Reply func(context.Context, string) error
type Handler func(context.Context, Incoming, Reply)
