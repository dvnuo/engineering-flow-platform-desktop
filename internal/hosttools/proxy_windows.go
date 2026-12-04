//go:build windows

package hosttools

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows keeps the proxy of the signed-in user where Internet Options shows
// it; WinHTTP reads it and runs the configuration script. Go's own client
// looks only at environment variables, so the app asks WinHTTP.
var (
	winhttp                  = windows.NewLazySystemDLL("winhttp.dll")
	procIEProxyConfig        = winhttp.NewProc("WinHttpGetIEProxyConfigForCurrentUser")
	procWinHTTPOpen          = winhttp.NewProc("WinHttpOpen")
	procWinHTTPClose         = winhttp.NewProc("WinHttpCloseHandle")
	procProxyForURL          = winhttp.NewProc("WinHttpGetProxyForUrl")
	procGlobalFree           = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalFree")
	winhttpNoProxy    uint32 = 1 // WINHTTP_ACCESS_TYPE_NO_PROXY
	winhttpNamed      uint32 = 3 // WINHTTP_ACCESS_TYPE_NAMED_PROXY
)

// WINHTTP_CURRENT_USER_IE_PROXY_CONFIG
type ieProxyConfig struct {
	autoDetect int32
	scriptURL  *uint16
	proxy      *uint16
	bypass     *uint16
}

// WINHTTP_AUTOPROXY_OPTIONS
type autoProxyOptions struct {
	flags           uint32
	autoDetectFlags uint32
	scriptURL       *uint16
	reserved1       uintptr
	reserved2       uint32
	autoLogon       int32
}

// WINHTTP_PROXY_INFO
type winhttpProxyInfo struct {
	accessType uint32
	proxy      *uint16
	bypass     *uint16
}

// take reads a string WinHTTP allocated and frees it.
func take(p *uint16) string {
	if p == nil {
		return ""
	}
	s := windows.UTF16PtrToString(p)
	_, _, _ = procGlobalFree.Call(uintptr(unsafe.Pointer(p)))
	return s
}

func readWinProxy() winProxy {
	if procIEProxyConfig.Find() != nil {
		return winProxy{}
	}
	var cfg ieProxyConfig
	if ok, _, _ := procIEProxyConfig.Call(uintptr(unsafe.Pointer(&cfg))); ok == 0 {
		return winProxy{}
	}
	return winProxy{AutoDetect: cfg.autoDetect != 0, ScriptURL: take(cfg.scriptURL), Static: take(cfg.proxy), Bypass: take(cfg.bypass)}
}

// scriptProxy asks the configuration script, or the automatic detection, for
// one address. Detection that finds nothing can take seconds, so the wait is
// bounded; an answer that comes too late counts as none.
func scriptProxy(cfg winProxy, target string) (string, bool) {
	type answer struct {
		proxy string
		ok    bool
	}
	done := make(chan answer, 1)
	go func() {
		proxy, ok := askWinHTTP(cfg, target)
		done <- answer{proxy, ok}
	}()
	select {
	case a := <-done:
		return a.proxy, a.ok
	case <-time.After(8 * time.Second):
		return "", false
	}
}

func askWinHTTP(cfg winProxy, target string) (string, bool) {
	if procWinHTTPOpen.Find() != nil || procProxyForURL.Find() != nil {
		return "", false
	}
	agent, _ := windows.UTF16PtrFromString("EFP Desktop")
	session, _, _ := procWinHTTPOpen.Call(uintptr(unsafe.Pointer(agent)), uintptr(winhttpNoProxy), 0, 0, 0)
	if session == 0 {
		return "", false
	}
	defer procWinHTTPClose.Call(session)
	address, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return "", false
	}

	var options autoProxyOptions
	if cfg.ScriptURL != "" {
		options.flags |= 2 // WINHTTP_AUTOPROXY_CONFIG_URL
		if options.scriptURL, err = windows.UTF16PtrFromString(cfg.ScriptURL); err != nil {
			return "", false
		}
	}
	if cfg.AutoDetect {
		options.flags |= 1          // WINHTTP_AUTOPROXY_AUTO_DETECT
		options.autoDetectFlags = 3 // by DHCP and by DNS
	}
	// First without the member's Windows sign-in, as Microsoft advises; a
	// script that sits behind one is fetched with it on the second try.
	for _, logon := range []int32{0, 1} {
		options.autoLogon = logon
		var info winhttpProxyInfo
		ok, _, _ := procProxyForURL.Call(session, uintptr(unsafe.Pointer(address)), uintptr(unsafe.Pointer(&options)), uintptr(unsafe.Pointer(&info)))
		if ok == 0 {
			continue
		}
		proxy := take(info.proxy)
		_ = take(info.bypass)
		if info.accessType != winhttpNamed {
			return "", true
		}
		return proxy, true
	}
	return "", false
}
