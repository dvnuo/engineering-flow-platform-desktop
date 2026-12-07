//go:build !windows && !darwin

package sysproxy

// Elsewhere the environment is where a proxy is set, and the tools read it themselves.
func readSysProxy() sysProxy { return sysProxy{} }

func scriptProxy(sysProxy, string) (string, bool) { return "", false }
