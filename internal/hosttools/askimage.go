package hosttools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// An app's question about a picture (the model permission, docs/APPS.md) is
// answered by the Image analysis connector's tool, inspect-image, with the
// member's own AI Platform account: the one model Spark reaches from this
// computer rather than from an assistant's sandbox.

// ImageQuestion is an app's question about one picture.
type ImageQuestion struct {
	App     string        // the app's name, for the log
	Image   string        // the picture, a file the app may read
	Prompt  string        // what to look for
	Timeout time.Duration // 3 minutes when zero
}

// ImageAnswer is the model's answer.
type ImageAnswer struct {
	// Answer is the answer in words, or as JSON text when the model gave it as
	// an object; Result is everything the model returned.
	Answer string          `json:"answer"`
	Result json.RawMessage `json:"result,omitempty"`
	Model  string          `json:"model"`
}

// AskImage has the Image analysis connector's model look at one picture. The
// picture and the question stay on this computer until inspect-image sends
// them; the question goes in a file of the run's own, so no text is read as a
// path.
func (m *Manager) AskImage(ctx context.Context, q ImageQuestion) (ImageAnswer, error) {
	if strings.TrimSpace(q.Prompt) == "" {
		return ImageAnswer{}, errors.New("the question is empty")
	}
	if info, err := os.Stat(q.Image); err != nil || !info.Mode().IsRegular() {
		return ImageAnswer{}, errors.New("the picture is not there")
	}
	launch, err := m.Lookup(inspectImageTool)
	if err != nil {
		return ImageAnswer{}, err
	}
	if launch.Cleanup != nil {
		defer launch.Cleanup()
	}
	if err := os.MkdirAll(m.dir("ask"), 0o700); err != nil {
		return ImageAnswer{}, err
	}
	dir, err := os.MkdirTemp(m.dir("ask"), "q-")
	if err != nil {
		return ImageAnswer{}, err
	}
	defer os.RemoveAll(dir)
	prompt := filepath.Join(dir, "question.txt")
	if err := os.WriteFile(prompt, []byte(q.Prompt), 0o600); err != nil {
		return ImageAnswer{}, err
	}
	timeout := q.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Minute
	}
	args := []string{"inspect", "--image", q.Image, "--prompt-file", prompt, "--json"}
	rec := Record{Time: time.Now(), Agent: "app:" + q.App, Tool: inspectImageTool,
		Args: []string{"inspect", "--image", filepath.Base(q.Image), "--prompt-file", "question.txt", "--json"}, Dir: dir, hide: launch.Hide}
	started := time.Now()
	defer func() {
		rec.Millis = time.Since(started).Milliseconds()
		m.Log(rec)
	}()
	res, err := captured(ctx, launch, inspectImageTool, args, dir, "", timeout, 1<<20, &rec)
	if err != nil {
		return ImageAnswer{}, err
	}
	switch res.Exit {
	case ExitCancelled:
		return ImageAnswer{}, errors.New("the question was given up: the app was closed")
	case ExitTimedOut:
		return ImageAnswer{}, fmt.Errorf("the model did not answer within %s", timeout)
	}
	return readImageAnswer(res.Out, res.Err)
}

// readImageAnswer reads inspect-image's envelope.
func readImageAnswer(out, errOut string) (ImageAnswer, error) {
	var env struct {
		OK   bool `json:"ok"`
		Data struct {
			Model  string          `json:"model"`
			Result json.RawMessage `json:"result"`
		} `json:"data"`
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			Hint    string `json:"hint"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &env); err != nil {
		said := strings.TrimSpace(errOut)
		if said == "" {
			said = "it printed nothing Spark could read"
		}
		return ImageAnswer{}, fmt.Errorf("the Image analysis tool did not answer: %s", firstLine(said))
	}
	if !env.OK {
		msg := strings.TrimSpace(env.Error.Message)
		if msg == "" {
			msg = env.Error.Code
		}
		if env.Error.Hint != "" {
			msg += " " + strings.TrimSpace(env.Error.Hint)
		}
		return ImageAnswer{}, errors.New(msg)
	}
	answer := ImageAnswer{Model: env.Data.Model, Result: env.Data.Result}
	var result struct {
		Answer json.RawMessage `json:"answer"`
		Model  string          `json:"model"`
	}
	if json.Unmarshal(env.Data.Result, &result) == nil && len(result.Answer) > 0 {
		var text string
		if json.Unmarshal(result.Answer, &text) == nil {
			answer.Answer = text
		} else {
			answer.Answer = string(result.Answer)
		}
		if answer.Model == "" {
			answer.Model = result.Model
		}
	} else {
		var text string
		if json.Unmarshal(env.Data.Result, &text) == nil {
			answer.Answer = text
		} else {
			answer.Answer = string(env.Data.Result)
		}
	}
	return answer, nil
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(line)
}
