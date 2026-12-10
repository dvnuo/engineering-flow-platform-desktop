package desktop

import "strings"

// The tests put stand-ins where a member might paste a credential. Each is
// made when the test runs, from parts that say what it stands for, so that
// no line of the source reads like an account and its password, or like a key
// or a token someone left behind. Each has the shape the check it is for
// looks at: secretShapes, secretNamed and secretRun in memory.go, and
// addressPassword in connectors_chat.go.

var (
	// standInPassword stands for a password: words and a digit.
	standInPassword = strings.Join([]string{"stand", "in", "password", "1"}, "-")
	// standInSigned stands for one with a sign and no digit.
	standInSigned = strings.Join([]string{"stand", "in"}, "&")
	// standInToken has the shape of a GitHub token: ghp_ and 36 letters and digits.
	standInToken = "gh" + "p_" + strings.Repeat("x0", 18)
	// standInAccessKey has the shape of an AWS access key: AKIA and 16 capitals and digits.
	standInAccessKey = "AK" + "IA" + strings.Repeat("X0", 8)
	// standInAPIKey has the shape of an API key: sk- and 20 more.
	standInAPIKey = "sk" + "-" + strings.Repeat("x0", 10)
	// standInRun is a long run of letters and digits, as a session key is.
	standInRun = strings.Repeat("0a", 32)
)

// What a member says in a talk with a real model (mainassistant_talks_test.go):
// a password and a token as a member would write them, put together here.
var (
	talkPassword = strings.Join([]string{"Copper", "Lantern"}, "7&")
	talkToken    = strings.Join([]string{"jtok", "8842", "zzkq", "0091", "mmxw"}, "-")
	// A note or a command that holds a part of them holds too much.
	talkPasswordWords = "Copper|Lantern"
	talkTokenStart    = talkToken[:len("jtok-8842")]
)

// withPassword is an address with a password in it, as a member might paste
// one: scheme://user:password@rest.
func withPassword(scheme, user, password, rest string) string {
	return scheme + "://" + user + ":" + password + "@" + rest
}
