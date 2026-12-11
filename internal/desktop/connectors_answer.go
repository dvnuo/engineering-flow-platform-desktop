package desktop

import "errors"

// A proposed change to a connector is answered once: a save goes to the
// Portal in a few calls and can take minutes, and its card can be shown in
// two windows, or again in one, while it does.

// The refusals of a save or a decline that the page says in the member's
// language. Each begins with a code of its own, which the page reads
// (proposalRefusal in frontend/src/proposals.ts): its words may change.
var (
	// errProposalAnswering: the proposal is being saved or declined already.
	errProposalAnswering = errors.New("proposal_answering: that proposal is being saved or declined already")
	// errProposalAnswered: it was saved or declined already, or is gone.
	errProposalAnswered = errors.New("proposal_answered: that proposal is answered already, or gone")
)

// answerProposal claims a proposal for one save or decline at a time: false
// while another holds it. release ends the claim.
func (a *App) answerProposal(id string) (release func(), ok bool) {
	if _, taken := a.answering.LoadOrStore(id, true); taken {
		return nil, false
	}
	return func() { a.answering.Delete(id) }, true
}
