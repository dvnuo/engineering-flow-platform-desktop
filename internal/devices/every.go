package devices

import (
	"context"
	"io"
	"sync"
)

// Every reaches the phones of every kind, each through its own bridge:
// Android's adb, HarmonyOS's hdc and Apple's device service. A phone's serial
// says which bridge it is reached by, as the last listing found it.
type Every struct {
	Bridges []Bridge

	mu    sync.Mutex
	owner map[string]Bridge
}

// NewEvery is Every with the member's adb and hdc and Apple's service.
func NewEvery() *Every {
	return &Every{Bridges: []Bridge{&ADB{}, &HDC{}, &IOS{}}}
}

// Phones lists the phones of every kind. A kind this computer has nothing for
// is left out; when no kind can be reached at all, the answer says what each
// needs, and when one fails otherwise and no phone is found, its problem is
// the answer.
func (e *Every) Phones(ctx context.Context) ([]Phone, error) {
	type answer struct {
		phones []Phone
		err    error
	}
	answers := make([]answer, len(e.Bridges))
	var wg sync.WaitGroup
	for i, b := range e.Bridges {
		wg.Add(1)
		go func() {
			defer wg.Done()
			phones, err := b.Phones(ctx)
			answers[i] = answer{phones, err}
		}()
	}
	wg.Wait()
	phones := []Phone{}
	owner := map[string]Bridge{}
	var problem error
	missing := 0
	for i, a := range answers {
		switch {
		case a.err == nil:
			for _, p := range a.phones {
				if _, twice := owner[p.Serial]; twice {
					continue
				}
				owner[p.Serial] = e.Bridges[i]
				phones = append(phones, p)
			}
		case missingTool(a.err):
			missing++
		case problem == nil:
			problem = a.err
		}
	}
	e.mu.Lock()
	e.owner = owner
	e.mu.Unlock()
	if len(phones) == 0 {
		if len(e.Bridges) > 0 && missing == len(e.Bridges) {
			return nil, ErrNoTools
		}
		if problem != nil {
			return nil, problem
		}
	}
	return phones, nil
}

// of is the bridge a phone is reached by: as the last listing found it, or
// as one made now.
func (e *Every) of(ctx context.Context, serial string) (Bridge, error) {
	if !ValidSerial(serial) {
		return nil, ErrNoPhone
	}
	e.mu.Lock()
	b := e.owner[serial]
	e.mu.Unlock()
	if b != nil {
		return b, nil
	}
	if _, err := e.Phones(ctx); err != nil {
		return nil, err
	}
	e.mu.Lock()
	b = e.owner[serial]
	e.mu.Unlock()
	if b == nil {
		return nil, ErrNoPhone
	}
	return b, nil
}

func (e *Every) Media(ctx context.Context, serial string) ([]Media, error) {
	b, err := e.of(ctx, serial)
	if err != nil {
		return nil, err
	}
	return b.Media(ctx, serial)
}

func (e *Every) Copy(ctx context.Context, serial, file string, to io.Writer) error {
	b, err := e.of(ctx, serial)
	if err != nil {
		return err
	}
	return b.Copy(ctx, serial, file, to)
}

func (e *Every) Remove(ctx context.Context, serial string, files []string) error {
	b, err := e.of(ctx, serial)
	if err != nil {
		return err
	}
	return b.Remove(ctx, serial, files)
}

func (e *Every) Screenshot(ctx context.Context, serial string, to io.Writer) error {
	b, err := e.of(ctx, serial)
	if err != nil {
		return err
	}
	return b.Screenshot(ctx, serial, to)
}
