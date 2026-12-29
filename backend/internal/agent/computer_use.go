// Package agent implements the AI payment automation using chromedp + Gemini Vision.
package agent

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

// StoredCookie is a serialisable browser cookie for session reuse.
type StoredCookie struct {
	Name     string  `json:"name"`
	Value    string  `json:"value"`
	Domain   string  `json:"domain"`
	Path     string  `json:"path"`
	Expires  float64 `json:"expires"`
	HTTPOnly bool    `json:"http_only"`
	Secure   bool    `json:"secure"`
	SameSite string  `json:"same_site"`
}

const (
	geminiModel   = "gemini-3.5-flash-lite"
	maxIterations = 50
	viewportW     = 1280
	viewportH     = 800
)

// Event is a progress update streamed back to the frontend.
type Event struct {
	Type    string         `json:"type"`
	JobID   string         `json:"job_id,omitempty"`
	Message string         `json:"message,omitempty"`
	Action  string         `json:"action,omitempty"`
	Ref     string         `json:"reference,omitempty"`
	Cookies []StoredCookie `json:"cookies,omitempty"`
}

// JobConfig holds everything the agent needs for a payment.
type JobConfig struct {
	JobID         string
	APIKey        string // Gemini API key
	ProviderName  string
	Amount        float64
	PaymentCode   string
	PaymentURL    string
	StartURL      string
	CredLabel     string
	CredUser      string
	CredPass      string
	CardNumber    string
	CardExpiry    string
	CardCVV       string
	CardHolder    string
	OTPCh         chan string
	StoredCookies []StoredCookie
}

// RunLoop runs the browser automation + Gemini Vision loop.
func RunLoop(ctx context.Context, cfg JobConfig, out chan<- Event) {
	emit := func(t, msg string) {
		select {
		case out <- Event{Type: t, JobID: cfg.JobID, Message: msg}:
		default:
		}
	}

	emit("started", fmt.Sprintf("Ξεκινώ πληρωμή %s — %.2f€", cfg.ProviderName, cfg.Amount))

	// Build opts from scratch to avoid conflicting --headless flags.
	// DefaultExecAllocatorOptions includes Headless (--headless=true); adding
	// Flag("headless","new") on top causes Chrome to crash with duplicate flags.
	opts := []chromedp.ExecAllocatorOption{
		chromedp.NoFirstRun,
		chromedp.NoDefaultBrowserCheck,
		chromedp.Flag("headless", "new"), // new headless mode: harder to bot-detect
		chromedp.Flag("hide-scrollbars", true),
		chromedp.Flag("mute-audio", true),
		chromedp.Flag("no-sandbox", true),
		chromedp.Flag("disable-dev-shm-usage", true),
		chromedp.Flag("disable-gpu", true),
		chromedp.Flag("disable-extensions", true),
		chromedp.Flag("disable-background-networking", true),
		chromedp.Flag("disable-sync", true),
		chromedp.WindowSize(viewportW, viewportH),
		// Stealth: avoid bot detection
		chromedp.Flag("disable-blink-features", "AutomationControlled"),
		chromedp.Flag("disable-infobars", true),
		chromedp.Flag("lang", "el-GR,el;q=0.9,en;q=0.8"),
		chromedp.UserAgent("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"),
	}
	if chromeBin := os.Getenv("CHROME_BIN"); chromeBin != "" {
		opts = append(opts, chromedp.ExecPath(chromeBin))
	}
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(ctx, opts...)
	defer cancelAlloc()

	chromeCtx, cancelChrome := chromedp.NewContext(allocCtx)
	defer cancelChrome()

	// Remove webdriver navigator property (bot detection bypass)
	_, _ = chromedp.Run(chromeCtx, chromedp.Evaluate[any](
		`Object.defineProperty(navigator, 'webdriver', {get: () => undefined})`,
	))

	// Inject stored session cookies before navigation
	if len(cfg.StoredCookies) > 0 {
		if err := injectCookies(chromeCtx, cfg.StoredCookies); err == nil {
			emit("info", "Φορτώνω αποθηκευμένη session...")
		}
	}

	startURL := cfg.StartURL
	if startURL == "" {
		startURL = InferURL(cfg.ProviderName)
	}

	emit("navigating", "Ανοίγω "+startURL)
	_, err := chromedp.Run(chromeCtx, chromedp.Navigate(startURL))
	if err != nil {
		emit("error", "Αδύνατη η πλοήγηση: "+err.Error())
		return
	}
	time.Sleep(4 * time.Second) // Allow JS challenges (Cloudflare etc.) to complete

	systemPrompt := buildSystemPrompt(cfg)

	ss, err := takeScreenshot(chromeCtx)
	if err != nil {
		emit("error", "Screenshot απέτυχε: "+err.Error())
		return
	}

	// Gemini conversation: list of {role, parts}
	var history []geminiContent
	history = append(history, geminiContent{
		Role: "user",
		Parts: []geminiPart{
			{Text: "Ξεκίνα την πληρωμή. Τρέχουσα σελίδα:"},
			{InlineData: &geminiInlineData{MimeType: "image/jpeg", Data: ss}},
		},
	})

	lastAction, repeats := "", 0
	for i := 0; i < maxIterations; i++ {
		select {
		case <-ctx.Done():
			emit("error", "Ακυρώθηκε.")
			return
		default:
		}

		var respText string
		var aiErr error
		retryDelays := []int{5, 15, 30}
		for attempt := 0; attempt <= len(retryDelays); attempt++ {
			if attempt > 0 {
				d := retryDelays[attempt-1]
				emit("info", fmt.Sprintf("AI API υπερφορτωμένο — νέα προσπάθεια σε %ds...", d))
				select {
				case <-time.After(time.Duration(d) * time.Second):
				case <-ctx.Done():
					emit("error", "Ακυρώθηκε.")
					return
				}
			}
			respText, aiErr = callAI(cfg.APIKey, systemPrompt, history)
			if aiErr == nil {
				break
			}
			errStr := aiErr.Error()
			isRetryable := strings.Contains(errStr, "503") ||
				strings.Contains(errStr, "429") ||
				strings.Contains(errStr, "timeout") ||
				strings.Contains(errStr, "deadline") ||
				strings.Contains(errStr, "Client.Timeout")
			if !isRetryable {
				break
			}
		}
		if aiErr != nil {
			emit("error", "AI API: "+aiErr.Error())
			return
		}

		emit("agent_message", cleanTextForDisplay(respText))

		// Append model response to history
		history = append(history, geminiContent{
			Role:  "model",
			Parts: []geminiPart{{Text: respText}},
		})

		// Check terminal states
		if strings.Contains(respText, "OTP_REQUIRED") {
			out <- Event{Type: "otp_required", JobID: cfg.JobID, Message: "Εισάγετε τον OTP που λάβατε στο κινητό"}
			select {
			case answer := <-cfg.OTPCh:
				emit("otp_received", "Απάντηση λήφθηκε, συνεχίζω...")
				fillScript := fmt.Sprintf(
					`(function(){var el=document.querySelector('input[type="number"],input[type="text"],input[type="tel"]');if(el){el.value=%q;el.dispatchEvent(new Event('input',{bubbles:true}));}})()`,
					answer,
				)
				_, _ = chromedp.Run(chromeCtx, chromedp.Evaluate[any](fillScript))
				_, _ = chromedp.Run(chromeCtx, chromedp.KeyEvent("\r"))
				time.Sleep(2 * time.Second)
			case <-time.After(3 * time.Minute):
				emit("error", "Timeout: δεν ελήφθη απάντηση εντός 3 λεπτών.")
				return
			case <-ctx.Done():
				return
			}
		}

		if idx := strings.Index(respText, "USER_INPUT_REQUIRED:"); idx >= 0 {
			rest := strings.SplitN(respText[idx:], "USER_INPUT_REQUIRED:", 2)[1]
			prompt := strings.TrimSpace(strings.SplitN(rest, "\n", 2)[0])
			// Never let a completion marker ride along with a question
			if i := strings.Index(prompt, "PAYMENT_COMPLETE"); i >= 0 {
				prompt = strings.TrimSpace(prompt[:i])
			}
			// The model gave up and is telling the user to pay manually:
			// end the job honestly instead of waiting for an answer.
			if isManualHandoff(prompt) {
				emit("error", "Η αυτόματη πληρωμή δεν ήταν δυνατή σε αυτή τη σελίδα. Πλήρωσε με το κουμπί «Πλήρωσε» (αντιγραφή RF + e-banking).")
				return
			}
			out <- Event{Type: "user_input_required", JobID: cfg.JobID, Message: prompt}
			select {
			case answer := <-cfg.OTPCh:
				emit("otp_received", "Απάντηση λήφθηκε, συνεχίζω...")
				history = append(history, geminiContent{
					Role:  "user",
					Parts: []geminiPart{{Text: "Χρήστης απάντησε: " + answer}},
				})
				continue
			case <-time.After(3 * time.Minute):
				emit("error", "Timeout.")
				return
			case <-ctx.Done():
				return
			}
		}

		if isCompletion(respText) {
			ref := strings.TrimSpace(strings.SplitN(respText, "PAYMENT_COMPLETE", 2)[1])
			ref = strings.SplitN(ref, "\n", 2)[0]
			// Extract and emit session cookies for future reuse
			if cookies, err := extractCookies(chromeCtx); err == nil && len(cookies) > 0 {
				out <- Event{Type: "cookies", JobID: cfg.JobID, Cookies: cookies}
			}
			out <- Event{Type: "success", JobID: cfg.JobID, Message: "Η πληρωμή ολοκληρώθηκε! ✓", Ref: strings.TrimSpace(ref)}
			return
		}
		if strings.Contains(respText, "CAPTCHA_BLOCKED") {
			out <- Event{Type: "captcha_required", JobID: cfg.JobID,
				Message: "CAPTCHA εντοπίστηκε — απαιτείται χειροκίνητη σύνδεση.",
				Ref:     startURL}
			return
		}
		if strings.Contains(respText, "AMOUNT_MISMATCH") {
			emit("error", respText)
			return
		}
		if idx := strings.Index(respText, "CARD_DECLINED:"); idx >= 0 {
			reason := strings.TrimSpace(strings.SplitN(respText[idx:], "CARD_DECLINED:", 2)[1])
			reason = strings.SplitN(reason, "\n", 2)[0]
			emit("error", "Η κάρτα απορρίφθηκε: "+reason)
			return
		}

		// Extract and execute action
		action := extractAction(respText)
		if action == nil {
			emit("info", "Δεν βρέθηκε ενέργεια — τερματισμός.")
			break
		}

		desc := describeAction(action)
		if desc == lastAction {
			repeats++
		} else {
			lastAction, repeats = desc, 0
		}
		if repeats >= 4 {
			emit("error", "Το agent κόλλησε: επανέλαβε την ίδια ενέργεια χωρίς αποτέλεσμα. Ολοκλήρωσε την πληρωμή χειροκίνητα.")
			return
		}

		emit("action", desc)
		ss, err = executeAction(chromeCtx, action)
		if err != nil {
			emit("info", "Action error: "+err.Error())
		}

		// Trim old screenshots from history to keep payload small.
		// Keep only the last 3 user turns with images; older ones become text-only.
		if len(history) > 6 {
			for j := range history {
				if history[j].Role == "user" {
					newParts := make([]geminiPart, 0, len(history[j].Parts))
					for _, p := range history[j].Parts {
						if p.InlineData != nil {
							newParts = append(newParts, geminiPart{Text: "[screenshot αφαιρέθηκε για εξοικονόμηση χώρου]"})
						} else {
							newParts = append(newParts, p)
						}
					}
					history[j].Parts = newParts
					break
				}
			}
		}

		// Add result to history; warn the model when it is repeating itself
		note := fmt.Sprintf("Εκτέλεσα: %s. Νέα σελίδα:", desc)
		if repeats >= 1 {
			note = fmt.Sprintf("Εκτέλεσα ξανά: %s, αλλά η σελίδα ΔΕΝ άλλαξε. Μην το επαναλάβεις: δοκίμασε άλλο στοιχείο, scroll ή πληκτρολόγηση, ή γράψε USER_INPUT_REQUIRED: <τι χρειάζεσαι>. Νέα σελίδα:", desc)
		}
		history = append(history, geminiContent{
			Role: "user",
			Parts: []geminiPart{
				{Text: note},
				{InlineData: &geminiInlineData{MimeType: "image/jpeg", Data: ss}},
			},
		})
	}

	emit("error", "Agent έφτασε τον μέγιστο αριθμό ενεργειών χωρίς επιβεβαίωση.")
}

// InferURL maps a provider name to its payment/login URL.
func InferURL(name string) string {
	n := strings.ToLower(name)
	mapping := map[string]string{
		"taxisnet": "https://www.aade.gr/myaade",
		"aade":     "https://www.aade.gr/myaade",
		"εφορία":   "https://www.aade.gr/myaade",
		"εφορια":   "https://www.aade.gr/myaade",
		"deh":      "https://www.dei.gr/",
		"δεη":      "https://www.dei.gr/",
		"vodafone": "https://www.vodafone.gr/my-vodafone/",
		"cosmote":  "https://www.cosmote.gr/cs/mycosmote/",
		"telekom":  "https://go.telekom.gr/openBills",
		"nova":     "https://www.nova.gr/my-nova/",
		"wind":     "https://www.wind.gr/my-wind/",
		"eydap":    "https://www.eydap.gr/CustomerService/ElectronicServices/",
		"ευδαπ":    "https://www.eydap.gr/CustomerService/ElectronicServices/",
		"elta":     "https://www.elta.gr/",
	}
	for k, url := range mapping {
		if strings.Contains(n, k) {
			return url
		}
	}
	return "https://www.google.com/search?q=" + name + "+πληρωμή+λογαριασμού+online"
}

func buildSystemPrompt(cfg JobConfig) string {
	credPart := "Δεν υπάρχουν αποθηκευμένοι κωδικοί — ψάξε για πληρωμή επισκέπτη.\n"
	if cfg.CredUser != "" {
		credPart = fmt.Sprintf("Username/email: %s\nPassword: %s\n", cfg.CredUser, cfg.CredPass)
	}
	cardPart := "Δεν υπάρχει κάρτα — χρησιμοποίησε RF/IRIS αν υπάρχει.\n"
	if cfg.CardNumber != "" {
		cardPart = fmt.Sprintf("Αριθμός κάρτας: %s\nExpiry: %s\nCVV: %s\nΌνομα: %s\n",
			cfg.CardNumber, cfg.CardExpiry, cfg.CardCVV, cfg.CardHolder)
	}
	rfPart := ""
	if cfg.PaymentCode != "" {
		rfPart = fmt.Sprintf("RF/Κωδικός πληρωμής: %s\n", cfg.PaymentCode)
	}

	return fmt.Sprintf(`Είσαι AI agent πληρωμών για την εφαρμογή BillTracker. Πρέπει να πληρώσεις:

Πάροχος: %s
Ποσό: %.2f EUR
%s
Κωδικοί σύνδεσης:
%s
Στοιχεία κάρτας:
%s
ΟΔΗΓΙΕΣ ΠΛΗΡΩΜΗΣ:
1. Πλοήγησε στη σελίδα πληρωμής του παρόχου.
2. ΠΡΩΤΑ ψάξε αν υπάρχει επιλογή χωρίς login: "πληρωμή ως επισκέπτης", "guest payment", ή εισαγωγή RF κωδικού/αριθμού λογαριασμού. Αν υπάρχει, χρησιμοποίησε αυτή αντί για login.
3. Αν απαιτείται login, συνδέσου με τους παρεχόμενους κωδικούς.
4. Βρες την ενότητα πληρωμής λογαριασμού. Ψάξε για το ποσό %.2f€ ή τον κωδικό RF.
5. Αν χρειαστεί OTP via SMS για login ή πληρωμή, πες ακριβώς: "OTP_REQUIRED" και περίμενε.
6. Αν η σελίδα εμφανίζει 500/502/503 server error ή "προσωρινά μη διαθέσιμο", κάνε ΑΥΤΟΜΑΤΑ reload με {"action":"key","key":"F5"} και περίμενε. Μην ρωτάς τον χρήστη.
7. Αν χρειάζεσαι οποιαδήποτε άλλη πληροφορία από τον χρήστη (π.χ. αριθμός κινητού, PIN, κωδικός), πες:
   "USER_INPUT_REQUIRED: [ερώτηση προς τον χρήστη]"
7. Εισάγαγε τα στοιχεία κάρτας όταν ζητηθούν.
8. Ολοκλήρωσε. ΜΟΝΟ όταν βλέπεις στην οθόνη σελίδα επιβεβαίωσης με αριθμό συναλλαγής, γράψε σε δική του γραμμή: "PAYMENT_COMPLETE <αριθμός συναλλαγής>". ΠΟΤΕ μην το γράψεις αν δεν έχεις δει επιβεβαίωση, αν ζητάς κάτι από τον χρήστη ή αν τον παραπέμπεις να πληρώσει μόνος του.

ΚΑΝΟΝΕΣ:
- Πλήρωσε ΜΟΝΟ το ακριβές ποσό: %.2f EUR
- ΜΗΝ αποδεχτείς επιπλέον χρεώσεις
- CAPTCHA_BLOCKED μόνο αν: (α) η σελίδα εμφανίζει CAPTCHA/challenge ΠΡΙΝ από οποιοδήποτε περιεχόμενο ΚΑΙ (β) δεν υπάρχει κανένα κουμπί/σύνδεσμος που να μπορείς να πατήσεις. Αν βλέπεις οποιοδήποτε κουμπί ή λινκ στη σελίδα, δοκίμασέ το πρώτα.
- Αν ποσό ΔΕΝ ταιριάζει, πες: "AMOUNT_MISMATCH: [ποσό που εμφανίζεται]"
- Αν η κάρτα απορριφθεί, πες: "CARD_DECLINED: [λόγος]"

ΟΔΗΓΙΕΣ ΕΝΕΡΓΕΙΩΝ BROWSER:
Για να αλληλεπιδράσεις με τον browser, γράψε ΑΚΡΙΒΩΣ ένα JSON block στην απάντησή σου:
- Click: {"action":"left_click","coordinate":[x,y]}
- Πληκτρολόγηση: {"action":"type","text":"κείμενο"}
- Enter/Tab/Escape: {"action":"key","key":"Return"}
- Scroll: {"action":"scroll","coordinate":[x,y],"direction":"down"}
Μετά από κάθε ενέργεια θα λάβεις νέο screenshot. Γράψε ΕΝΑ action per απάντηση.
Χρησιμοποίησε τις ακριβείς συντεταγμένες που βλέπεις στην εικόνα (1280x800 pixels).`,
		cfg.ProviderName, cfg.Amount, rfPart, credPart, cardPart,
		cfg.Amount, cfg.Amount)
}

var jsonActionRe = regexp.MustCompile(`\{[^{}]*"action"\s*:[^{}]*\}`)

// extractAction parses the first JSON action block from the model's text response.
func extractAction(text string) map[string]any {
	// Try code-fenced block first
	for _, marker := range []string{"```json", "```"} {
		if idx := strings.Index(text, marker); idx >= 0 {
			rest := text[idx+len(marker):]
			if end := strings.Index(rest, "```"); end >= 0 {
				candidate := strings.TrimSpace(rest[:end])
				var m map[string]any
				if json.Unmarshal([]byte(candidate), &m) == nil {
					if _, ok := m["action"]; ok {
						return m
					}
				}
			}
		}
	}
	// Fall back to inline JSON regex
	match := jsonActionRe.FindString(text)
	if match != "" {
		var m map[string]any
		if json.Unmarshal([]byte(match), &m) == nil {
			return m
		}
	}
	return nil
}

func cleanTextForDisplay(text string) string {
	// Remove JSON action blocks from agent messages shown to the user
	text = jsonActionRe.ReplaceAllString(text, "")
	text = regexp.MustCompile("```[a-z]*\n?").ReplaceAllString(text, "")
	text = strings.TrimSpace(text)
	if len(text) > 300 {
		text = text[:300] + "…"
	}
	return text
}

func takeScreenshot(ctx context.Context) (string, error) {
	buf, err := chromedp.Run(ctx, chromedp.CaptureScreenshot())
	if err != nil {
		return "", err
	}
	// Compress PNG → JPEG to reduce payload size (helps avoid Gemini 503s)
	img, _, decodeErr := image.Decode(bytes.NewReader(buf))
	if decodeErr == nil {
		var jpegBuf bytes.Buffer
		if encErr := jpeg.Encode(&jpegBuf, img, &jpeg.Options{Quality: 75}); encErr == nil {
			return base64.StdEncoding.EncodeToString(jpegBuf.Bytes()), nil
		}
	}
	// Fallback to raw PNG if JPEG encoding fails
	return base64.StdEncoding.EncodeToString(buf), nil
}

func executeAction(ctx context.Context, input map[string]any) (string, error) {
	action, _ := input["action"].(string)

	var runErr error
	switch action {
	case "left_click":
		coord, ok := input["coordinate"].([]any)
		if ok && len(coord) >= 2 {
			x, y := toFloat(coord[0]), toFloat(coord[1])
			_, runErr = chromedp.Run(ctx, chromedp.MouseClickXY(x, y))
			time.Sleep(500 * time.Millisecond)
		}

	case "double_click":
		coord, ok := input["coordinate"].([]any)
		if ok && len(coord) >= 2 {
			x, y := toFloat(coord[0]), toFloat(coord[1])
			_, runErr = chromedp.Run(ctx, chromedp.MouseClickXY(x, y))
			if runErr == nil {
				_, runErr = chromedp.Run(ctx, chromedp.MouseClickXY(x, y))
			}
			time.Sleep(500 * time.Millisecond)
		}

	case "type":
		text, _ := input["text"].(string)
		_, runErr = chromedp.Run(ctx, chromedp.KeyEvent(text))
		time.Sleep(300 * time.Millisecond)

	case "key":
		key, _ := input["key"].(string)
		_, runErr = chromedp.Run(ctx, chromedp.KeyEvent(key))
		time.Sleep(500 * time.Millisecond)

	case "scroll":
		coord, ok := input["coordinate"].([]any)
		if ok && len(coord) >= 2 {
			y := toFloat(coord[1])
			_ = y
			dir, _ := input["direction"].(string)
			delta := 300.0
			if dir == "up" {
				delta = -300
			}
			script := fmt.Sprintf("window.scrollBy(0, %v)", delta)
			_, runErr = chromedp.Run(ctx, chromedp.Evaluate[any](script))
		}
		time.Sleep(300 * time.Millisecond)
	}

	ss, ssErr := takeScreenshot(ctx)
	if runErr != nil && ssErr != nil {
		return "", ssErr
	}
	return ss, nil
}

// extractCookies captures browser cookies for the current page from the chromedp session.
func extractCookies(ctx context.Context) ([]StoredCookie, error) {
	result, err := chromedp.Run(ctx, chromedp.Action[network.GetCookiesResult](
		func(ctx context.Context, t *chromedp.Target) (network.GetCookiesResult, error) {
			return cdp.Call(ctx, t, network.GetCookies, network.GetCookiesParams{})
		},
	))
	if err != nil {
		return nil, err
	}
	now := float64(time.Now().Unix())
	out := make([]StoredCookie, 0, len(result.Cookies))
	for _, c := range result.Cookies {
		if c.Expires > 0 && c.Expires < now {
			continue
		}
		out = append(out, StoredCookie{
			Name:     c.Name,
			Value:    c.Value,
			Domain:   c.Domain,
			Path:     c.Path,
			Expires:  c.Expires,
			HTTPOnly: c.HTTPOnly,
			Secure:   c.Secure,
			SameSite: string(c.SameSite),
		})
	}
	return out, nil
}

// injectCookies loads stored cookies into the current chromedp session.
func injectCookies(ctx context.Context, cookies []StoredCookie) error {
	now := float64(time.Now().Unix())
	params := make([]*network.CookieParam, 0, len(cookies))
	for _, c := range cookies {
		if c.Expires > 0 && c.Expires < now {
			continue
		}
		params = append(params, &network.CookieParam{
			Name:     c.Name,
			Value:    c.Value,
			Domain:   c.Domain,
			Path:     c.Path,
			HTTPOnly: c.HTTPOnly,
			Secure:   c.Secure,
			SameSite: network.CookieSameSite(c.SameSite),
			Expires:  cdp.TimeSinceEpoch(c.Expires),
		})
	}
	if len(params) == 0 {
		return nil
	}
	_, err := chromedp.Run(ctx, chromedp.Action[cdp.Empty](
		func(ctx context.Context, t *chromedp.Target) (cdp.Empty, error) {
			return cdp.Call(ctx, t, network.SetCookies, network.SetCookiesParams{Cookies: params})
		},
	))
	return err
}

func toFloat(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	}
	return 0
}

func describeAction(input map[string]any) string {
	action, _ := input["action"].(string)
	switch action {
	case "left_click", "right_click", "double_click":
		coord, _ := input["coordinate"].([]any)
		return fmt.Sprintf("Click %v", coord)
	case "type":
		text, _ := input["text"].(string)
		if len(text) >= 13 {
			digits := 0
			for _, c := range text {
				if c >= '0' && c <= '9' {
					digits++
				}
			}
			if digits >= 13 {
				return "Type: [card number]"
			}
		}
		if len(text) > 30 {
			return "Type: " + text[:30] + "..."
		}
		return "Type: " + text
	case "key":
		return "Key: " + fmt.Sprint(input["key"])
	case "scroll":
		return fmt.Sprintf("Scroll %v", input["direction"])
	}
	return action
}

// ── AI dispatch ───────────────────────────────────────────────────────────────

func callAI(geminiKey, system string, history []geminiContent) (string, error) {
	return callGemini(geminiKey, system, history)
}

// ── Gemini API ────────────────────────────────────────────────────────────────

type geminiPart struct {
	Text       string            `json:"text,omitempty"`
	InlineData *geminiInlineData `json:"inline_data,omitempty"`
}

type geminiInlineData struct {
	MimeType string `json:"mime_type"`
	Data     string `json:"data"`
}

type geminiContent struct {
	Role  string       `json:"role"`
	Parts []geminiPart `json:"parts"`
}

// fallbackModels lists Gemini models to try in order when the primary is unavailable.
var fallbackModels = []string{geminiModel}

func callGemini(apiKey, system string, contents []geminiContent) (string, error) {
	body := map[string]any{
		"system_instruction": map[string]any{
			"parts": []map[string]any{{"text": system}},
		},
		"contents": contents,
		"generationConfig": map[string]any{
			"maxOutputTokens": 2048,
			"temperature":     0.1,
		},
	}

	jsonBody, err := json.Marshal(body)
	if err != nil {
		return "", err
	}

	// Try each model once — outer retry loop in RunLoop handles backoff and user feedback
	var lastErr error
	for _, model := range fallbackModels {
		result, err := doGeminiCall(apiKey, model, jsonBody)
		if err == nil {
			return result, nil
		}
		lastErr = err
		// Skip remaining models on hard errors (auth, bad request, etc.)
		if !strings.Contains(err.Error(), "503") && !strings.Contains(err.Error(), "429") {
			break
		}
	}
	return "", lastErr
}

func doGeminiCall(apiKey, model string, jsonBody []byte) (string, error) {
	// The key goes in a header, never in the URL: net/http errors include the
	// full URL, and those errors are stored in agentJobs and shown to users.
	url := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent", model)
	req, err := http.NewRequest("POST", url, bytes.NewReader(jsonBody))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", apiKey)

	client := &http.Client{Timeout: 90 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", redactSecrets(err.Error(), apiKey)
	}
	defer resp.Body.Close()

	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return "", redactSecrets(fmt.Sprintf("Gemini API %d: %s", resp.StatusCode, string(b)), apiKey)
	}

	var result struct {
		Candidates []struct {
			Content struct {
				Parts []geminiPart `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(b, &result); err != nil {
		return "", err
	}

	if len(result.Candidates) == 0 || len(result.Candidates[0].Content.Parts) == 0 {
		return "", fmt.Errorf("empty Gemini response")
	}

	var sb strings.Builder
	for _, p := range result.Candidates[0].Content.Parts {
		sb.WriteString(p.Text)
	}
	return sb.String(), nil
}

var keyParamRe = regexp.MustCompile(`([?&]key=)[^&\s"]+`)

// redactSecrets strips API keys from an error message before it can reach
// logs, Firestore or the UI.
func redactSecrets(msg, apiKey string) error {
	if apiKey != "" {
		msg = strings.ReplaceAll(msg, apiKey, "[redacted]")
	}
	return errors.New(keyParamRe.ReplaceAllString(msg, "${1}[redacted]"))
}

// isCompletion accepts PAYMENT_COMPLETE only as a standalone line in a reply
// that is not also asking the user for something or handing off to them.
func isCompletion(text string) bool {
	if strings.Contains(text, "USER_INPUT_REQUIRED") || strings.Contains(text, "OTP_REQUIRED") {
		return false
	}
	for _, line := range strings.Split(text, "\n") {
		l := strings.TrimSpace(strings.Trim(strings.TrimSpace(line), "\"`*"))
		if strings.HasPrefix(l, "PAYMENT_COMPLETE") {
			return !isManualHandoff(text)
		}
	}
	return false
}

// isManualHandoff detects replies telling the user to pay themselves.
func isManualHandoff(text string) bool {
	t := strings.ToLower(text)
	for _, k := range []string{"e-banking", "ebanking", "web banking", "χρησιμοποιήστε την εφαρμογή", "πληρώστε μόνοι", "πραγματοποιήσετε την πληρωμή"} {
		if strings.Contains(t, k) {
			return true
		}
	}
	return false
}
