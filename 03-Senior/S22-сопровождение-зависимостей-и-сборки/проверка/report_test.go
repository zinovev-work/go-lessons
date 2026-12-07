package returns

import (
	"fmt"
	"testing"
)

func TestRoundedReport(t *testing.T) {
	rate, err := TWR([]Period{{Open: 300, Close: 310, Valued: true}})
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprintf("%.2f%%", 100*rate)
	if got != "3.33%" {
		t.Fatalf("rounded TWR %q", got)
	}
	t.Logf("300 → 310: %s", got)
}
