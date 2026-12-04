//go:build !windows

package hosttools

// Elsewhere the environment is where a proxy is set, and the tools read it themselves.
func readWinProxy() winProxy { return winProxy{} }

func scriptProxy(winProxy, string) (string, bool) { return "", false }
