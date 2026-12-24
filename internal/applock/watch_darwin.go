package applock

import "context"

// watchScreen: not on macOS yet (needs the system's notification center); idle and manual locking still work.
func watchScreen(ctx context.Context, _ func()) { <-ctx.Done() }
