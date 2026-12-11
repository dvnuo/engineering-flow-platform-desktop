package mocktool

import (
	"encoding/json"
	"strings"
	"testing"
)

// The demo's tools say which proxy they were handed, never its sign-in.
func TestTheStandInSaysWhichProxyItWasHanded(t *testing.T) {
	pass := strings.Join([]string{"p%40ss", "w%3Ard"}, "")
	t.Setenv("EFP_CONFIG", "")
	t.Setenv("AWS_CA_BUNDLE", "")
	t.Setenv("HTTPS_PROXY", "http://corp%5Cme:"+pass+"@proxy.test:3128")
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1,.corp.example")
	data, _ := json.Marshal(handed())
	if got := string(data); got != `{"config":"none","no_proxy":"localhost,127.0.0.1,::1,.corp.example","proxy":"http://proxy.test:3128","proxy_signs_in":true}` {
		t.Fatal(got)
	}

	t.Setenv("HTTPS_PROXY", "")
	t.Setenv("NO_PROXY", "*")
	if data, _ := json.Marshal(handed()); string(data) != `{"config":"none","no_proxy":"*"}` {
		t.Fatal(string(data))
	}
}
