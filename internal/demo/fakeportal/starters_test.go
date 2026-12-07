package fakeportal

import (
	"testing"

	"engineering-flow-platform-spark/internal/kit"
)

// Every card of the demo is one Spark can use, a form with its form.
func TestTheDemoCardsAreAllUsable(t *testing.T) {
	cards, err := kit.ParseCards([]byte(demoCards))
	if err != nil || len(cards) != 9 {
		t.Fatalf("%d cards, %v", len(cards), err)
	}
	forms := 0
	for _, c := range cards {
		if len(c.Fields) > 0 {
			forms++
		}
	}
	if forms != 5 || cards[0].Input == nil || cards[0].Input.Source != "github.pull_requests" || cards[8].Input != nil ||
		cards[7].Fields[1].Params["repo"] != "{{repo}}" {
		t.Errorf("forms %d, cards %+v", forms, cards)
	}
}
