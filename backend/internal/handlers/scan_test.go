package handlers

import "testing"

func TestParseScanJSON(t *testing.T) {
	r, err := parseScanJSON("```json\n{\"provider_name\":\"ΔΕΗ\",\"amount\":84.5,\"due_date\":\"2027-01-20\",\"payment_code\":\"RF12 3456 7890\"}\n```")
	if err != nil {
		t.Fatal(err)
	}
	if r.ProviderName != "ΔΕΗ" || r.Amount == nil || *r.Amount != 84.5 || r.DueDate != "2027-01-20" {
		t.Fatalf("unexpected result: %+v", r)
	}
	if r.PaymentCode != "RF1234567890" {
		t.Fatalf("payment code not normalised: %q", r.PaymentCode)
	}

	r, err = parseScanJSON(`{"provider_name":null,"amount":null}`)
	if err != nil || r.Amount != nil {
		t.Fatalf("nulls should parse: %+v %v", r, err)
	}

	if _, err := parseScanJSON("not json"); err == nil {
		t.Fatal("expected an error for non-JSON text")
	}
}
