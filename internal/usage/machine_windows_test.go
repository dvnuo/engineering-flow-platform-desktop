package usage

import "testing"

// Every Windows computer has a MachineGuid: the id is derived, never random.
func TestThisWindowsComputerHasAnID(t *testing.T) {
	computer, account := machineID(), accountID()
	if computer == "" || account == "" {
		t.Fatalf("computer %q, account %q", computer, account)
	}
	if id := derivedInstallation(computer, account); !uuidRule.MatchString(id) || id[14] != '8' {
		t.Fatalf("derived %q", id)
	}
}
