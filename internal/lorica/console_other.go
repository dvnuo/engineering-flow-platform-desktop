//go:build !windows

package lorica

import "context"

// runConsole is the pseudo console of the Windows build. Lorica runs on
// Windows only; elsewhere (the tests on a Linux build agent) the call goes
// through pipes like any other.
func (c *Client) runConsole(ctx context.Context, args []string, _ func(context.Context) bool) (string, error) {
	out, err := c.Output(ctx, args...)
	return plain(out), err
}
