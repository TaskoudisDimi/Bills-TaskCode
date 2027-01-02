package handlers

import (
	"testing"

	"github.com/dimitris-taskou/cost-calculator/internal/enablebanking"
	"github.com/dimitris-taskou/cost-calculator/internal/models"
)

func tx(amount, ind, creditor string, remit ...string) enablebanking.Transaction {
	t := enablebanking.Transaction{
		TransactionAmount:    enablebanking.Amount{Amount: amount, Currency: "EUR"},
		CreditDebitIndicator: ind,
		Status:               "BOOK",
		BookingDate:          "2027-01-05",
		RemittanceInfo:       remit,
	}
	if creditor != "" {
		t.Creditor = &enablebanking.Party{Name: creditor}
	}
	return t
}

func TestTxAmount(t *testing.T) {
	if v, debit := txAmount(tx("76.91", "DBIT", "")); v != 76.91 || !debit {
		t.Fatalf("got %v %v", v, debit)
	}
	if _, debit := txAmount(tx("1500.00", "CRDT", "")); debit {
		t.Fatal("a credit is not a debit")
	}
	if v, debit := txAmount(tx("-12.50", "", "")); v != 12.5 || !debit {
		t.Fatalf("a negative amount without indicator is a debit, got %v %v", v, debit)
	}
}

func TestMatchBill(t *testing.T) {
	eyath := models.Bill{ID: "e", Amount: 76.91, PaymentCode: "RF12345678901234",
		UserProvider: models.UserProvider{Provider: models.Provider{Name: "ΕΥΑΘ"}}}
	dei := models.Bill{ID: "d", Amount: 76.91,
		UserProvider: models.UserProvider{Provider: models.Provider{Name: "ΔΕΗ"}}}
	bills := []models.Bill{dei, eyath}

	if i := matchBill(bills, 76.91, "ΠΛΗΡΩΜΗ RF12 3456 7890 1234"); i != 1 {
		t.Fatalf("RF with spaces should match ΕΥΑΘ, got %d", i)
	}
	if i := matchBill(bills, 76.91, "ΠΛΗΡΩΜΗ ΛΟΓ/ΣΜΟΥ ΔΕΗ Α.Ε."); i != 0 {
		t.Fatalf("name should match ΔΕΗ, got %d", i)
	}
	if i := matchBill(bills, 50, "ΔΕΗ"); i != -1 {
		t.Fatalf("a different amount must not match, got %d", i)
	}
	if i := matchBill(bills, 76.91, "SKLAVENITIS"); i != -1 {
		t.Fatalf("an unrelated payee must not match, got %d", i)
	}
	two := []models.Bill{dei, {ID: "d2", Amount: 76.91, UserProvider: dei.UserProvider}}
	if i := matchBill(two, 76.91, "ΔΕΗ"); i != -1 {
		t.Fatalf("two equal bills of one provider are ambiguous, got %d", i)
	}
	partly := models.Bill{ID: "p", Amount: 100, PaidAmount: 40, UserProvider: dei.UserProvider}
	if i := matchBill([]models.Bill{partly}, 60, "ΔΕΗ"); i != 0 {
		t.Fatalf("the rest of a partly paid bill should match, got %d", i)
	}
}

func TestPurchase(t *testing.T) {
	card := tx("23.40", "DBIT", "SKLAVENITIS 102")
	card.MerchantCategoryCode = "5411"
	if name, cat, ok := purchase(card); !ok || name != "SKLAVENITIS 102" || cat != "food" {
		t.Fatalf("got %q %q %v", name, cat, ok)
	}
	if _, cat, ok := purchase(tx("9.99", "DBIT", "NETFLIX.COM")); !ok || cat != "entertainment" {
		t.Fatalf("netflix without MCC: got %q %v", cat, ok)
	}
	if _, _, ok := purchase(tx("200", "DBIT", "Γιάννης Παπαδόπουλος", "ΜΕΤΑΦΟΡΑ ΣΕ ΤΡΙΤΟ")); ok {
		t.Fatal("a transfer is not a purchase")
	}
	if _, _, ok := purchase(tx("50", "DBIT", "", "ΑΝΑΛΗΨΗ ATM")); ok {
		t.Fatal("a cash withdrawal is not a purchase")
	}
	if _, _, ok := purchase(tx("5", "DBIT", "")); ok {
		t.Fatal("no payee, nothing to log")
	}
}

func TestTxKeyStable(t *testing.T) {
	a := tx("10.00", "DBIT", "SHOP")
	a.EntryReference = "abc"
	b := a
	b.Note = "changed later"
	if txKey("u", "acc", a) != txKey("u", "acc", b) {
		t.Fatal("same entry reference should give the same key")
	}
	if txKey("u", "acc", a) == txKey("u", "acc2", a) {
		t.Fatal("different accounts should give different keys")
	}
}

func TestMaskIBAN(t *testing.T) {
	if got := maskIBAN("GR16 0110 1250 0000 0001 2300 695"); got != "GR•• ••0695" {
		t.Fatalf("got %q", got)
	}
}

// Eurobank sends no creditor: the merchant is only in the description.
func TestPurchaseFromDescription(t *testing.T) {
	cases := map[string]string{
		"SPOTIFY * 12345 SE":     "SPOTIFY",
		"CAFE CENTRAL ATHINA GR": "CAFE CENTRAL ATHINA",
		"KIOSK 101":              "KIOSK 101",
	}
	for in, want := range cases {
		if name, _, ok := purchase(tx("10", "DBIT", "", in)); !ok || name != want {
			t.Errorf("%q: got %q %v, want %q", in, name, ok, want)
		}
	}
	for _, in := range []string{"ΠΛΗΡΩΜΗ ΔΕΗ-RF18000000000000123", "IRIS PAPADOPOULOS GIORGOS"} {
		if _, _, ok := purchase(tx("10", "DBIT", "", in)); ok {
			t.Errorf("%q is not a purchase", in)
		}
	}
	// An RF payment still settles a bill with that code.
	b := models.Bill{ID: "t", Amount: 120, PaymentCode: "RF18000000000000123"}
	if i := matchBill([]models.Bill{b}, 120, "ΠΛΗΡΩΜΗ ΔΕΗ-RF18000000000000123"); i != 0 {
		t.Fatalf("RF payment should match, got %d", i)
	}
}

func TestAccountName(t *testing.T) {
	card := enablebanking.Account{CashAccountType: "CARD"}
	cur := enablebanking.Account{CashAccountType: "CACC"}
	named := enablebanking.Account{Name: "Μισθοδοσία", CashAccountType: "CACC"}
	if accountName(card) != "Κάρτα" || accountName(cur) != "Τρεχούμενος" || accountName(named) != "Μισθοδοσία" {
		t.Fatal("wrong account names")
	}
}
