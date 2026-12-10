package desktop

import "errors"

// A proposed change to a connector is answered once: a save goes to the
// Portal in a few calls and can take minutes, and its card can be shown in
// two windows, or again in one, while it does.

// errProposalAnswering refuses a save or a decline of a proposal that is
// being saved or declined already.
var errProposalAnswering = errors.New("that proposal is being saved or declined already")

// answerProposal claims a proposal for one save or decline at a time: false
// while another holds it. release ends the claim.
func (a *App) answerProposal(id string) (release func(), ok bool) {
	if _, taken := a.answering.LoadOrStore(id, true); taken {
		return nil, false
	}
	return func() { a.answering.Delete(id) }, true
}
