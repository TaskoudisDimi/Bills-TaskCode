package handlers

import (
	"strings"
	"testing"
)

func TestBuildHeadsUp(t *testing.T) {
	title, body := buildHeadsUp([]headsUpItem{{name: "ΔΕΗ", amount: 84, average: 60}})
	if title != "Αύριο χρεώνεται πάγια εντολή" {
		t.Fatalf("title: %q", title)
	}
	if !strings.Contains(body, "ΔΕΗ: €84.00") || !strings.Contains(body, "40% πάνω από το συνηθισμένο") {
		t.Fatalf("body: %q", body)
	}

	_, body = buildHeadsUp([]headsUpItem{{name: "ΕΥΔΑΠ", amount: 30, average: 29}})
	if strings.Contains(body, "⚠") {
		t.Fatalf("no warning expected for a usual amount: %q", body)
	}

	title, body = buildHeadsUp([]headsUpItem{{name: "ΔΕΗ", amount: 80}, {name: "Cosmote", amount: 40}})
	if title != "Αύριο χρεώνονται 2 πάγιες · €120.00" || !strings.Contains(body, "Cosmote €40.00") {
		t.Fatalf("multi: %q / %q", title, body)
	}
}
