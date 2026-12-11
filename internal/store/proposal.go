package store

import (
	"errors"
	"slices"
	"time"
)

// States of a change to a connector that the main assistant proposed.
const (
	ProposalWaiting  = "proposed" // the member has not answered it
	ProposalSaved    = "saved"    // the member saved it
	ProposalDeclined = "declined" // the member turned it down
)

// maxProposals is how many proposed changes are kept: the answered ones go
// first, the oldest of them.
const maxProposals = 100

// MaxWaitingProposals is how many proposed changes of one assistant may wait
// for the member at a time in one conversation. Each is a card in that
// conversation that the member answers by itself, and each is told to the
// assistant again whenever it looks at the connectors.
const MaxWaitingProposals = 20

// ErrProposalsFull says that as many proposed changes of the assistant wait
// for the member in the conversation as may.
var ErrProposalsFull = errors.New("as many proposed changes wait for the member as may wait")

// ProposedField is one field of a connector's form in a proposed change.
type ProposedField struct {
	Name  string `json:"name"`
	Label string `json:"label"` // as the Portal's form names it
	Kind  string `json:"kind"`  // toggle, text, number, select, multiselect or secret
	// Was and To are how the field reads before and after, as the member
	// reads them. A credential has neither: only whether one was stored.
	Was string `json:"was"`
	To  string `json:"to"`
	// Value is what is sent to the Portal: a switch's true or false, the
	// choices of a list, else text. A credential has none: the member types
	// it on the card.
	Value any `json:"value,omitempty"`
	// Stored says a credential is stored now.
	Stored bool `json:"stored,omitempty"`
}

// ConnectorProposal is a change to one of the member's connectors that their
// main assistant proposed from the conversation. Nothing changes until the
// member saves it on its card. It is about the connector's own fields, or
// about one card of it (an instance, an account).
type ConnectorProposal struct {
	ID        string    `json:"id"`
	Agent     string    `json:"agent"`   // the main assistant that proposed it
	Session   string    `json:"session"` // the conversation it was proposed in
	Connector string    `json:"connector"`
	Title     string    `json:"title"` // the connector, as the Portal names it
	Made      time.Time `json:"made"`

	Mode   string `json:"mode,omitempty"`   // custom or system: whose settings the connector uses from now on
	Switch string `json:"switch,omitempty"` // on or off: the connector's switch on this computer
	List   string `json:"list,omitempty"`   // the kind of card, as the form names it
	Card   string `json:"card,omitempty"`   // the card's name; "" for the connector's own fields
	CardDo string `json:"cardDo,omitempty"` // add or remove; "" changes the card's fields
	// Fields are the fields that change, and Asks the credentials the member
	// types on the card.
	Fields []ProposedField `json:"fields,omitempty"`
	Asks   []ProposedField `json:"asks,omitempty"`
	// KeepsSecret says an address changes and a credential is stored with
	// it: it would be used with the new address, unless it is one of Asks and
	// the member types a new one.
	KeepsSecret bool `json:"keepsSecret,omitempty"`
	// Unusable says that, once it is saved, the card it is about (or the
	// connector, for its own fields) is switched off, or is a card left with
	// no address: the connector's tool is not given it, so it is not tested.
	// Read from the connector's form when it is proposed.
	Unusable bool `json:"unusable,omitempty"`

	State   string `json:"state"`
	Message string `json:"message,omitempty"` // what the Portal said of the save
	// Level is how the Portal said the save went: success, warning or error.
	// All three are stored: a warning or an error is about handing the change
	// to the assistants on the Portal, which Message tells. A save the Portal
	// had no part in (the switch on this computer alone) is a success.
	Level string    `json:"level,omitempty"`
	Ended time.Time `json:"ended,omitzero"`
}

func (s *Store) proposalsLocked() []ConnectorProposal {
	list := []ConnectorProposal{}
	_ = s.read("connector-proposals.json", &list)
	return list
}

// ConnectorProposals returns the proposed changes, oldest first.
func (s *Store) ConnectorProposals() []ConnectorProposal {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.proposalsLocked()
}

// ConnectorProposal finds one proposed change.
func (s *Store) ConnectorProposal(id string) (ConnectorProposal, bool) {
	for _, p := range s.ConnectorProposals() {
		if p.ID == id {
			return p, true
		}
	}
	return ConnectorProposal{}, false
}

// PutConnectorProposal adds a proposed change. One that still waits for the
// same assistant, connector and card is taken away, and returned: the new one
// is in its place. The new one is refused with ErrProposalsFull, and nothing
// is written, when MaxWaitingProposals of the assistant wait in its
// conversation besides the one it takes the place of: one that waits is
// never dropped for another of the same conversation, so nothing else bounds
// them. Those of a conversation that is no longer the main assistant's are
// not counted: the member may not see them any more. Past maxProposals the
// oldest answered ones are dropped, and should that not do, the oldest that
// wait in another conversation: one of an assistant that was the main
// assistant before, or the main assistant's conversation before this one.
func (s *Store) PutConnectorProposal(p ConnectorProposal) (replaced []ConnectorProposal, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := slices.DeleteFunc(s.proposalsLocked(), func(o ConnectorProposal) bool {
		same := o.State == ProposalWaiting && o.Agent == p.Agent && o.Connector == p.Connector && o.List == p.List && o.Card == p.Card
		if same {
			replaced = append(replaced, o)
		}
		return same
	})
	here := func(o ConnectorProposal) bool { return o.Agent == p.Agent && o.Session == p.Session }
	waiting := 0
	for _, o := range list {
		if o.State == ProposalWaiting && here(o) {
			waiting++
		}
	}
	if waiting >= MaxWaitingProposals {
		return nil, ErrProposalsFull
	}
	list = append(list, p)
	for _, drop := range []func(o ConnectorProposal) bool{
		func(o ConnectorProposal) bool { return o.State != ProposalWaiting },
		func(o ConnectorProposal) bool { return !here(o) },
	} {
		for i := 0; len(list) > maxProposals && i < len(list); {
			if drop(list[i]) {
				list = slices.Delete(list, i, i+1)
				continue
			}
			i++
		}
	}
	return replaced, s.write("connector-proposals.json", list)
}

// UpdateConnectorProposal changes one proposed change in place, in one step
// with reading it, and returns it as stored; ok is false when there is none.
// change may say it changed nothing, and nothing is written.
func (s *Store) UpdateConnectorProposal(id string, change func(*ConnectorProposal) bool) (p ConnectorProposal, ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.proposalsLocked()
	for i := range list {
		if list[i].ID == id {
			if !change(&list[i]) {
				return list[i], true, nil
			}
			return list[i], true, s.write("connector-proposals.json", list)
		}
	}
	return ConnectorProposal{}, false, nil
}
