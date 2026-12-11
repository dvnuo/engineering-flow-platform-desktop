package hosttools

// The AWS console, signed in. The AWS connector's aws-auth makes a link that
// opens the console signed in as one of the member's AWS accounts, with the
// role its command line uses (aws-auth console): Spark's browser opens it, for
// the assistant (efp browser open --aws) and for apps. The link is a
// credential. aws-auth writes it to a file of Spark's alone, only on a run
// Spark set EFP_AWS_CONSOLE_SIGNIN for; an agent's request for it is refused,
// and so are the AWS command lines that print the account's keys.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	awsConnector = "aws"
	awsAuthTool  = "aws-auth"
	awsTool      = "aws"
	// consoleSignIn is what tells aws-auth that Spark itself asks for the link.
	consoleSignIn = "EFP_AWS_CONSOLE_SIGNIN=1"
	consoleTime   = time.Minute
	// ConsoleAgent is who asked for a console sign-in, in the log: Spark's browser.
	ConsoleAgent = "spark:browser"
)

// ConsoleSignIn is a link that opens the AWS console signed in as account, at
// destination ("" for the console's home), in region ("" for the account's
// first). An error says why there is none, in words for the member.
func (m *Manager) ConsoleSignIn(ctx context.Context, account, region, destination string) (string, error) {
	if !m.connectorOffers(awsConnector, awsAuthTool) {
		return "", errors.New("the AWS connector is not switched on under Connectors")
	}
	for _, value := range []string{account, region, destination} {
		if len(value) > 2000 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
			return "", errors.New("the AWS account, region or page is not one Spark can pass on")
		}
	}
	if account == "" {
		return "", errors.New("name one of the AWS accounts")
	}
	launch, err := m.Lookup(awsAuthTool)
	if err != nil {
		return "", err
	}
	if launch.Cleanup != nil {
		defer launch.Cleanup()
	}
	dir := m.dir("console")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	name := make([]byte, 12)
	_, _ = rand.Read(name)
	out := filepath.Join(dir, "link-"+hex.EncodeToString(name)+".url")
	defer os.Remove(out)

	// Each value goes with its flag in one argument, so none is read as an option.
	args := []string{"--json", "console", "--account=" + account}
	if region != "" {
		args = append(args, "--region="+region)
	}
	if destination != "" {
		args = append(args, "--destination="+destination)
	}
	launch.Env = append(slices.Clone(launch.Env), consoleSignIn)
	rec := Record{Time: time.Now(), Agent: ConsoleAgent, Tool: awsAuthTool, Args: clip(args), Dir: dir, hide: launch.Hide}
	started := time.Now()
	defer func() {
		rec.Millis = time.Since(started).Milliseconds()
		m.Log(rec)
	}()
	ran, err := captured(ctx, launch, awsAuthTool, append(args, "--output="+out), dir, "", consoleTime, 64<<10, &rec)
	if err != nil {
		return "", err
	}
	switch ran.Exit {
	case ExitTimedOut:
		return "", fmt.Errorf("aws-auth had no sign-in for the AWS console within %s", consoleTime)
	case ExitCancelled:
		return "", errors.New("the sign-in to the AWS console was stopped")
	}
	env, ok := readEnvelope(ran.Out)
	if !ok {
		env, ok = readEnvelope(ran.Err)
	}
	if !ok || !env.OK || ran.Exit != 0 {
		why := fmt.Sprintf("aws-auth ended with exit code %d", ran.Exit)
		switch {
		case ok && env.Error != nil && env.Error.Code == "console_not_here":
			why = "the AWS connector's tools are too old to sign in to the console; switch the AWS connector off and on to download them again"
		case ok && env.Error != nil && env.Error.Message != "":
			why = env.Error.Message
			if env.Error.Hint != "" {
				why += ". " + env.Error.Hint
			}
		case lastLine(ran.Err) != "":
			why = lastLine(ran.Err)
		}
		return "", fmt.Errorf("the AWS console could not be signed in to: %s", why)
	}
	link, err := os.ReadFile(out)
	if err != nil || strings.TrimSpace(string(link)) == "" {
		return "", errors.New("aws-auth gave no sign-in for the AWS console")
	}
	return strings.TrimSpace(string(link)), nil
}

// awsAuthRefused says why aws-auth is not run for an agent with these
// arguments: its console link signs in to the AWS console, so it goes to
// Spark's browser alone.
func awsAuthRefused(args []string) string {
	for _, arg := range args {
		if strings.EqualFold(strings.TrimSpace(arg), "console") {
			return "aws-auth console is not run for an assistant: its link signs in to the AWS console and goes only to Spark's browser. " +
				"Open the console there with efp browser open --aws <account>"
		}
	}
	return ""
}

// awsRefused says why the AWS command line is not run for an agent with these
// arguments: the ones that print the account's keys, which never go into the
// sandbox.
func awsRefused(args []string) string {
	words := map[string]bool{}
	for _, arg := range args {
		words[strings.ToLower(strings.TrimSpace(arg))] = true
	}
	if words["configure"] && (words["export-credentials"] || words["get"]) {
		return "aws configure export-credentials and aws configure get are not run for an assistant: they print the account's keys, " +
			"which stay on the member's computer. aws configure list shows the profile without them"
	}
	return ""
}
