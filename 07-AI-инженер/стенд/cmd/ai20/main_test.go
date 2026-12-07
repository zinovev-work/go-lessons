package main

import "testing"

func TestAcceptsRequestedBehavior(t *testing.T) {
	t.Parallel()
	if !contextCheck(compute) {
		t.Error("canceled request must stay canceled")
	}
	if !moneyCheck(compute) {
		t.Error("adjustment must preserve minor units")
	}
}

func TestAcceptanceDetectsRegressions(t *testing.T) {
	t.Parallel()
	if contextCheck(losesContext) {
		t.Error("lost context passed acceptance")
	}
	if moneyCheck(losesMinorUnits) {
		t.Error("lost minor units passed acceptance")
	}
	if pathsCheck([]string{"record.go", "scratch.txt"}) {
		t.Error("unrelated path passed review")
	}
}
