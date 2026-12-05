//go:build !windows && !darwin

package lorica

import "context"

// runConsole is the hidden console of the Windows build and the hidden
// terminal of the Mac build. Lorica runs on those two; elsewhere (the tests
// on a Linux build agent) the call goes through pipes like any other.
func (c *Client) runConsole(ctx context.Context, args []string, _ func(context.Context) bool) (string, error) {
	out, err := c.Output(ctx, args...)
	return plain(out), err
}
