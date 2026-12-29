package agent

import "testing"

func TestIsCompletion(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"PAYMENT_COMPLETE 12345", true},
		{"Η πληρωμή έγινε.\nPAYMENT_COMPLETE ABC-99", true},
		{"USER_INPUT_REQUIRED: Παρακαλώ χρησιμοποιήστε την εφαρμογή e-banking σας ... PAYMENT_COMPLETE: RF219077380003000165", false},
		{"Παρακαλώ πληρώστε μέσω e-banking.\nPAYMENT_COMPLETE RF2190", false},
		{"Θα γράψω PAYMENT_COMPLETE μόλις τελειώσω", false},
		{"OTP_REQUIRED", false},
	}
	for _, c := range cases {
		if got := isCompletion(c.in); got != c.want {
			t.Errorf("isCompletion(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}
