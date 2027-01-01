package handlers

import (
	"testing"
	"time"

	"github.com/dimitris-taskou/cost-calculator/internal/models"
)

func day(s string) time.Time {
	t, _ := time.Parse("2006-01-02", s)
	return t
}

func ptr[T any](v T) *T { return &v }

func TestReconcileBalance(t *testing.T) {
	prevUnpaid := models.Bill{ID: "nov", Amount: 76.91, DueDate: day("2026-11-04"), IssuedDate: ptr(day("2026-09-04")), Status: "pending"}
	older := models.Bill{ID: "sep", Amount: 70, DueDate: day("2026-09-04"), Status: "overdue"}
	paidEarly := models.Bill{ID: "nov", Amount: 76.91, DueDate: day("2026-11-04"), Status: "paid", PaidAt: ptr(day("2026-10-20"))}
	paidLate := models.Bill{ID: "nov", Amount: 76.91, DueDate: day("2026-11-04"), Status: "paid", PaidAt: ptr(day("2027-01-01"))}
	cur := models.Bill{ID: "jan", Amount: 80, DueDate: day("2027-01-04"), IssuedDate: ptr(day("2026-11-05"))}

	t.Run("no balance printed says nothing", func(t *testing.T) {
		o := reconcileBalance([]models.Bill{prevUnpaid}, cur, nil)
		if len(o.Settle) != 0 || o.Unpaid != nil || o.NotSeen != nil || o.Unknown {
			t.Fatalf("got %+v", o)
		}
	})
	t.Run("zero balance settles every earlier unpaid bill", func(t *testing.T) {
		o := reconcileBalance([]models.Bill{prevUnpaid, older, cur}, cur, ptr(0.0))
		if len(o.Settle) != 2 {
			t.Fatalf("settle = %d, want 2", len(o.Settle))
		}
	})
	t.Run("zero balance leaves the same period alone", func(t *testing.T) {
		same := models.Bill{ID: "dup", Amount: 80, DueDate: day("2026-12-28"), Status: "pending"}
		o := reconcileBalance([]models.Bill{same}, cur, ptr(0.0))
		if len(o.Settle) != 0 {
			t.Fatalf("settled a bill of the same period: %+v", o.Settle)
		}
	})
	t.Run("balance equal to the last bill means it is unpaid", func(t *testing.T) {
		o := reconcileBalance([]models.Bill{older, prevUnpaid}, cur, ptr(76.91))
		if o.Unpaid == nil || o.Unpaid.ID != "nov" {
			t.Fatalf("got %+v", o)
		}
	})
	t.Run("paid well before issue but still owed: payment not seen", func(t *testing.T) {
		o := reconcileBalance([]models.Bill{paidEarly}, cur, ptr(76.91))
		if o.NotSeen == nil {
			t.Fatalf("got %+v", o)
		}
	})
	t.Run("paid after the bill was issued: balance is expected", func(t *testing.T) {
		o := reconcileBalance([]models.Bill{paidLate}, cur, ptr(76.91))
		if o.NotSeen != nil || o.Unpaid != nil {
			t.Fatalf("got %+v", o)
		}
	})
	t.Run("balance with no earlier bill in the app", func(t *testing.T) {
		o := reconcileBalance(nil, cur, ptr(12.5))
		if !o.Unknown {
			t.Fatalf("got %+v", o)
		}
	})
}

func TestPickPaidBill(t *testing.T) {
	now := day("2027-01-10")
	a := models.Bill{ID: "a", Amount: 50, DueDate: day("2026-12-01"), Status: "overdue", PaymentCode: "RF111"}
	b := models.Bill{ID: "b", Amount: 50, DueDate: day("2027-01-05"), Status: "pending", PaymentCode: "RF222"}

	if m, _ := pickPaidBill([]models.Bill{a, b}, 50, "", now); m == nil || m.ID != "a" {
		t.Fatalf("without RF want the oldest, got %+v", m)
	}
	if m, _ := pickPaidBill([]models.Bill{a, b}, 50, "RF 222", now); m == nil || m.ID != "b" {
		t.Fatalf("with RF want b, got %+v", m)
	}
	partly := models.Bill{ID: "p", Amount: 100, PaidAmount: 40, DueDate: day("2027-01-05"), Status: "pending"}
	if m, _ := pickPaidBill([]models.Bill{partly}, 60, "", now); m == nil || m.ID != "p" {
		t.Fatalf("want the rest of a partly paid bill, got %+v", m)
	}
	done := models.Bill{ID: "d", Amount: 50, DueDate: day("2027-01-05"), Status: "paid", PaidAt: ptr(day("2027-01-05"))}
	if m, already := pickPaidBill([]models.Bill{done}, 50, "", now); m != nil || !already {
		t.Fatalf("a repeat receipt should be ignored, got %+v %v", m, already)
	}
	if m, already := pickPaidBill([]models.Bill{done}, 33, "", now); m != nil || already {
		t.Fatalf("an unknown amount should go to review, got %+v %v", m, already)
	}
}
