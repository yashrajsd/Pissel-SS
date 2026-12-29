//go:build !windows

package handoff

import (
	"context"
	"errors"
)

func List() []Destination  { return []Destination{} }
func Activate(string) bool { return false }
func submit(context.Context, Destination, string) error {
	return errors.New("Chat handoff requires Windows.")
}
