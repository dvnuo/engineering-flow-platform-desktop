package store

import (
	"slices"
	"time"
)

// States of an errand.
const (
	ErrandStarting = "starting" // its assistant is being started, or the work is on its way to it
	ErrandWorking  = "working"  // the assistant works on it
	ErrandWaiting  = "waiting"  // the assistant asks the member something
	ErrandDone     = "done"     // it replied
	ErrandFailed   = "failed"   // it could not be sent, or the turn failed
	ErrandStopped  = "stopped"  // the turn was stopped before it replied
)

// maxErrands is how many errands are kept: the ones that are over go first,
// the oldest of them.
const maxErrands = 200

// Errand is a piece of work the main assistant handed to another assistant:
// a conversation of that assistant's which Spark follows, to give its reply
// back to the main assistant in its own conversation.
type Errand struct {
	ID      string    `json:"id"`
	From    string    `json:"from"`    // the main assistant that handed it over
	Agent   string    `json:"agent"`   // the assistant that works on it
	Session string    `json:"session"` // its conversation with that assistant; empty until it is made
	Title   string    `json:"title"`
	Started time.Time `json:"started"`
	Sent    time.Time `json:"sent"`  // when work was last sent into it: the brief, or a follow-up
	Turns   int       `json:"turns"` // how many times work was sent into it
	State   string    `json:"state"`
	Error   string    `json:"error,omitempty"` // why it failed
	Reply   string    `json:"reply,omitempty"` // the assistant's reply, as the main assistant is given it
	Ended   time.Time `json:"ended,omitzero"`
	// Told says the main assistant was given the outcome, or has no need of
	// it (it stopped the errand itself).
	Told bool `json:"told"`
	// Run is the scheduled run whose turn last sent work into it; empty when
	// the turn was the member's. That run waits for the errand and stops it
	// at its limit, and no other does.
	Run string `json:"run,omitempty"`
}

// Over says the errand's turn has ended, one way or another.
func (e Errand) Over() bool {
	return e.State == ErrandDone || e.State == ErrandFailed || e.State == ErrandStopped
}

func (s *Store) errandsLocked() []Errand {
	list := []Errand{}
	_ = s.read("errands.json", &list)
	return list
}

// Errands returns the errands in the order they were handed over.
func (s *Store) Errands() []Errand {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.errandsLocked()
}

// Errand finds one errand.
func (s *Store) Errand(id string) (Errand, bool) {
	for _, e := range s.Errands() {
		if e.ID == id {
			return e, true
		}
	}
	return Errand{}, false
}

// PutErrand adds an errand or replaces the one with the same id. Past
// maxErrands, the oldest errands that are over and told are dropped.
func (s *Store) PutErrand(e Errand) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.errandsLocked()
	for i := range list {
		if list[i].ID == e.ID {
			list[i] = e
			return s.write("errands.json", list)
		}
	}
	list = append(list, e)
	for i := 0; len(list) > maxErrands && i < len(list); {
		if list[i].Over() && list[i].Told {
			list = slices.Delete(list, i, i+1)
			continue
		}
		i++
	}
	return s.write("errands.json", list)
}

// UpdateErrand changes one errand in place, in one step with reading it, and
// returns it as stored; ok is false when there is none. change may say it
// changed nothing, and nothing is written.
func (s *Store) UpdateErrand(id string, change func(*Errand) bool) (e Errand, ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.errandsLocked()
	for i := range list {
		if list[i].ID == id {
			if !change(&list[i]) {
				return list[i], true, nil
			}
			return list[i], true, s.write("errands.json", list)
		}
	}
	return Errand{}, false, nil
}

// SetMain makes one agent the main assistant, with the conversation that is
// its one from now on ("" for one made with its first message), and no other;
// an empty name leaves none. ok is false when there is no agent of that name.
func (s *Store) SetMain(name, session string) (ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	agents := []Agent{}
	_ = s.read("agents.json", &agents)
	found := name == ""
	for i := range agents {
		if agents[i].Name == name {
			found = true
		}
	}
	if !found {
		return false, nil
	}
	for i := range agents {
		if agents[i].Name == name {
			agents[i].Main, agents[i].MainSession = true, session
		} else {
			// The conversation stays the agent's, and its list shows it again.
			agents[i].Main, agents[i].MainSession = false, ""
		}
	}
	return true, s.write("agents.json", agents)
}

// Main is the main assistant; ok is false when there is none.
func (s *Store) Main() (Agent, bool) {
	for _, a := range s.Agents() {
		if a.Main {
			return a, true
		}
	}
	return Agent{}, false
}
