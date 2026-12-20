//go:build !linux && !darwin

package terminal

// Windows Terminal supplies WT_SESSION. Other terminals can opt in via OI_SHELL_ID.
func parentIdentity() string { return "" }
