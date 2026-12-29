package handlers

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/dimitris-taskou/cost-calculator/internal/models"
	"golang.org/x/text/encoding/charmap"
)

func TestInboundToken(t *testing.T) {
	cases := map[string]string{
		"bills+k7x2m9abcd@task-code.com":         "k7x2m9abcd",
		"Bills <BILLS+K7X2M9ABCD@task-code.com>": "k7x2m9abcd",
		"bills@task-code.com":                    "",
		"other+k7x2m9abcd@task-code.com":         "",
		"bills+ab@task-code.com":                 "",
		"bills+k7x2m9abcd../x@task-code.com":     "",
	}
	for in, want := range cases {
		if got := inboundToken(in, "bills"); got != want {
			t.Errorf("inboundToken(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseEmailGreekCharsetAndPDF(t *testing.T) {
	// Body in windows-1253 (common for Greek senders), quoted-printable.
	body, _ := charmap.Windows1253.NewEncoder().String("Ποσό πληρωμής: 84,50 €\nΛήξη: 20/01/2027")
	var qp strings.Builder
	for _, b := range []byte(body) {
		if b < 128 && b != '=' {
			qp.WriteByte(b)
		} else {
			qp.WriteString("=" + strings.ToUpper(hex2(b)))
		}
	}
	pdf := base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 fake"))
	raw := "From: =?UTF-8?B?zpTOlc6X?= <noreply@dei.gr>\r\n" +
		"Subject: =?windows-1253?Q?=CB=EF=E3=E1=F1=E9=E1=F3=EC=FC=F2?=\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=\"XX\"\r\n\r\n" +
		"--XX\r\nContent-Type: text/plain; charset=windows-1253\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n" +
		qp.String() + "\r\n" +
		"--XX\r\nContent-Type: application/pdf; name=\"bill.pdf\"\r\nContent-Transfer-Encoding: base64\r\n\r\n" +
		pdf[:8] + "\r\n" + pdf[8:] + "\r\n--XX--\r\n"

	e, err := parseEmail([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(e.From, "ΔΕΗ") {
		t.Errorf("from: %q", e.From)
	}
	if e.Subject != "Λογαριασμός" {
		t.Errorf("subject: %q", e.Subject)
	}
	if !strings.Contains(e.Text, "Ποσό πληρωμής: 84,50 €") {
		t.Errorf("text: %q", e.Text)
	}
	if string(e.PDF) != "%PDF-1.4 fake" {
		t.Errorf("pdf: %q", e.PDF)
	}
}

func TestParseEmailHTMLOnly(t *testing.T) {
	raw := "From: a@b.gr\r\nSubject: x\r\nContent-Type: text/html; charset=utf-8\r\n\r\n" +
		"<html><head><style>p{}</style></head><body><p>Οφειλή&nbsp;<b>30,00&euro;</b></p></body></html>"
	e, err := parseEmail([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(e.Text, "Οφειλή 30,00€") || strings.Contains(e.Text, "p{}") {
		t.Errorf("text: %q", e.Text)
	}
}

func TestMatchProvider(t *testing.T) {
	ups := []models.UserProvider{
		{ID: "dei", Provider: models.Provider{Name: "ΔΕΗ", PaymentURL: "https://www.dei.gr/pay"}},
		{ID: "eydap", Provider: models.Provider{Name: "ΕΥΔΑΠ"}, PaymentCode: "RF11 2222 3333"},
		{ID: "cosmote", Provider: models.Provider{Name: "Cosmote"}, Nickname: "Κινητό"},
	}
	check := func(from, name, code, want string) {
		t.Helper()
		up, ok := matchProviderIn(ups, from, name, code)
		if want == "" {
			if ok {
				t.Errorf("(%q,%q,%q) matched %s, want none", from, name, code, up.ID)
			}
			return
		}
		if !ok || up.ID != want {
			t.Errorf("(%q,%q,%q) = %s/%v, want %s", from, name, code, up.ID, ok, want)
		}
	}
	check("x@y.gr", "", "RF1122223333", "eydap")        // RF code
	check("ebill@mail.dei.gr", "", "", "dei")           // sender domain
	check("noreply@other.gr", "Δ.Ε.Η. Α.Ε.", "", "dei") // name with dots and accents
	check("noreply@other.gr", "COSMOTE Κινητή Τηλεφωνία", "", "cosmote")
	check("noreply@other.gr", "Protergia", "", "") // not one of theirs
}

func TestForwardingConfirmation(t *testing.T) {
	code, link, ok := forwardingConfirmation("Gmail Team <forwarding-noreply@google.com>",
		"(#123456789) Gmail Forwarding Confirmation",
		"Confirmation code: 123456789\nhttps://mail-settings.google.com/mail/vf-abc123")
	if !ok || code != "123456789" || link != "https://mail-settings.google.com/mail/vf-abc123" {
		t.Fatalf("got %q %q %v", code, link, ok)
	}
	if _, _, ok := forwardingConfirmation("noreply@dei.gr", "x", "y"); ok {
		t.Fatal("not a confirmation")
	}
}

func hex2(b byte) string {
	const h = "0123456789abcdef"
	return string([]byte{h[b>>4], h[b&15]})
}
