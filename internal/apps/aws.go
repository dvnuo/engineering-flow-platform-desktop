package apps

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// The AWS connector (connector:aws) reaches far more than its name says: its
// command line calls any AWS API the member's role allows, writes included,
// and aws-auth signs in with the member's directory password. An app gets the
// part that reads: of the command line, the commands that describe, list and
// get what a fleet of instances is made of (awsServices), and of aws-auth the
// account list, how the sign-ins stand, and a sign-in, at most once in a while
// for each account. The console opens signed in through Spark's browser
// (browser.go): the app never sees the link.

// awsService is what an app may ask of one AWS service.
type awsService struct {
	reads   bool     // its describe-* and list-* commands
	also    []string // and these
	refused []string // but not these
}

// awsServices are the AWS services an app may ask, and what of each.
var awsServices = map[string]awsService{
	"autoscaling": {reads: true},
	// An instance's user data may hold what was meant for the instance alone.
	"ec2":        {reads: true, refused: []string{"describe-instance-attribute"}},
	"elb":        {reads: true},
	"elbv2":      {reads: true},
	"cloudwatch": {reads: true, also: []string{"get-metric-data", "get-metric-statistics"}},
	// Parameters (an AMI's id under /aws/service/...), never decrypted.
	"ssm": {also: []string{"describe-parameters", "get-parameter", "get-parameters", "get-parameters-by-path"}},
	"sts": {also: []string{"get-caller-identity"}},
}

// awsGlobalValued are the AWS command line's own options an app may give
// before the service, each with a value; awsGlobalPlain those with none.
var (
	awsGlobalValued = map[string]bool{"--profile": true, "--region": true, "--output": true, "--query": true, "--color": true,
		"--cli-read-timeout": true, "--cli-connect-timeout": true}
	awsGlobalPlain = map[string]bool{"--no-paginate": true, "--no-cli-pager": true, "--no-cli-auto-prompt": true}
)

// awsRefusedOptions are never given: they send the call elsewhere, weaken
// its checks, print the request (and with it the session's token), read the
// call from a file, or decrypt.
var awsRefusedOptions = map[string]bool{
	"--endpoint-url": true, "--no-verify-ssl": true, "--ca-bundle": true, "--debug": true,
	"--cli-input-json": true, "--cli-input-yaml": true, "--generate-cli-skeleton": true, "--cli-auto-prompt": true,
	"--no-sign-request": true, "--with-decryption": true, "--outfile": true,
}

// awsRefusedOption is the refused option name stands for, or "": the AWS
// command line takes the start of an option's name for the option, as long as
// no other starts so (--debu for --debug).
func awsRefusedOption(name string) string {
	if len(name) <= 2 {
		return ""
	}
	for refused := range awsRefusedOptions {
		if strings.HasPrefix(refused, name) {
			return refused
		}
	}
	return ""
}

// awsArgs checks the arguments an app gives the AWS command line, and gives
// them back as they run: with --no-cli-pager, so that nothing waits for a key.
func awsArgs(args []string) ([]string, error) {
	var words []string
	valueNext := false
	for _, arg := range args {
		lower := strings.ToLower(arg)
		for _, scheme := range []string{"file://", "fileb://", "http://", "https://"} {
			if strings.HasPrefix(lower, scheme) || strings.Contains(lower, "="+scheme) {
				return nil, fmt.Errorf("an app gives the AWS command line no %s argument: it reads no file and no address", scheme)
			}
		}
		if valueNext {
			valueNext = false
			continue
		}
		if strings.HasPrefix(arg, "--") {
			name, _, inline := strings.Cut(lower, "=")
			if refused := awsRefusedOption(name); refused != "" {
				return nil, fmt.Errorf("an app does not give the AWS command line %s", refused)
			}
			if len(words) < 2 {
				// Before the service and its command: the command line's own options only.
				switch {
				case awsGlobalValued[name]:
					valueNext = !inline
				case awsGlobalPlain[name]:
				default:
					return nil, fmt.Errorf("%s is not an option an app gives before the AWS service and its command", name)
				}
			}
			// After them, the command's own options; their values pass as they are.
			continue
		}
		if len(words) >= 2 {
			continue // a value of the command's own options
		}
		if strings.HasPrefix(arg, "-") {
			return nil, fmt.Errorf("%s is not an option of the AWS command line", arg)
		}
		words = append(words, lower)
	}
	if len(words) < 2 {
		return nil, fmt.Errorf("name an AWS service and one of its commands that read, such as: autoscaling describe-instance-refreshes")
	}
	service, command := words[0], words[1]
	s, ok := awsServices[service]
	if !ok {
		return nil, fmt.Errorf("an app asks AWS's %s of nothing; it reads from %s", service, strings.Join(awsServiceNames(), ", "))
	}
	reads := s.reads && (strings.HasPrefix(command, "describe-") || strings.HasPrefix(command, "list-"))
	if !(reads || slices.Contains(s.also, command)) || slices.Contains(s.refused, command) {
		return nil, fmt.Errorf("aws %s %s is not a command an app runs: an app only reads (describe-*, list-* and a few get-*)", service, command)
	}
	out := slices.Clone(args)
	if !slices.Contains(out, "--no-cli-pager") {
		out = append(out, "--no-cli-pager")
	}
	return out, nil
}

func awsServiceNames() []string {
	names := make([]string, 0, len(awsServices))
	for name := range awsServices {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// awsAuthCall is what an app asks of aws-auth.
type awsAuthCall struct {
	login   bool
	account string // the account a sign-in is for; "*" for every one (--all)
}

// awsAuthArgs checks the arguments an app gives aws-auth: account list,
// status [--account <a>] [--verify], or login --account <a> | --all, with
// --json, --verbose and --format.
func awsAuthArgs(args []string) (awsAuthCall, error) {
	var words []string
	flags := map[string]string{}
	valued := map[string]bool{"--account": true, "--format": true}
	plain := map[string]bool{"--json": true, "--verbose": true, "--verify": true, "--all": true}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			words = append(words, strings.ToLower(arg))
			continue
		}
		name, value, inline := strings.Cut(arg, "=")
		switch {
		case valued[name] && inline:
			flags[name] = value
		case valued[name]:
			if i+1 >= len(args) {
				return awsAuthCall{}, fmt.Errorf("%s needs a value", name)
			}
			i++
			flags[name] = args[i]
		case plain[name] && !inline:
			flags[name] = ""
		default:
			return awsAuthCall{}, fmt.Errorf("an app does not give aws-auth %s", name)
		}
	}
	has := func(name string) bool { _, ok := flags[name]; return ok }
	if f, ok := flags["--format"]; ok && f != "json" && f != "table" {
		return awsAuthCall{}, fmt.Errorf("--format is json or table")
	}
	switch strings.Join(words, " ") {
	case "account list":
		if has("--account") || has("--all") || has("--verify") {
			return awsAuthCall{}, fmt.Errorf("aws-auth account list takes no account")
		}
		return awsAuthCall{}, nil
	case "status":
		if has("--all") {
			return awsAuthCall{}, fmt.Errorf("aws-auth status takes --account, or nothing for every account")
		}
		return awsAuthCall{}, nil
	case "login":
		account := strings.TrimSpace(flags["--account"])
		switch {
		case has("--all") == (account != "") || has("--verify"):
			return awsAuthCall{}, fmt.Errorf("aws-auth login takes --account <name>, or --all")
		case has("--all"):
			account = "*"
		}
		return awsAuthCall{login: true, account: strings.ToLower(account)}, nil
	}
	return awsAuthCall{}, fmt.Errorf("an app runs aws-auth account list, aws-auth status or aws-auth login, not aws-auth %s", strings.Join(words, " "))
}

// loginEvery is how often an app may sign in to one account: a sign-in
// lasts an hour or more, and one that keeps failing would lock the member's
// directory account.
const loginEvery = 10 * time.Minute

// logins are the sign-ins apps asked for lately: app + account -> when.
type logins struct {
	mu   sync.Mutex
	last map[string]time.Time
}

// allow says why an app's sign-in must wait, or records it and says "".
func (l *logins) allow(app, account string, now time.Time) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.last == nil {
		l.last = map[string]time.Time{}
	}
	keys := []string{app + "\x00" + account}
	if account == "*" {
		for key := range l.last {
			if strings.HasPrefix(key, app+"\x00") {
				keys = append(keys, key)
			}
		}
	} else {
		keys = append(keys, app+"\x00*")
	}
	for _, key := range keys {
		if at, ok := l.last[key]; ok && now.Sub(at) < loginEvery {
			wait := (loginEvery - now.Sub(at)).Round(time.Minute)
			return fmt.Sprintf("this app signed in to that account %s ago; it may again in %s (aws-auth status says how the sign-in stands)",
				now.Sub(at).Round(time.Second), max(wait, time.Minute))
		}
	}
	l.last[app+"\x00"+account] = now
	return ""
}
