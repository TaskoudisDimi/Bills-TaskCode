package router

import (
	"context"
	"os"

	"cloud.google.com/go/firestore"
	firebasesdk "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/auth"
	"github.com/dimitris-taskou/cost-calculator/internal/email"
	"github.com/dimitris-taskou/cost-calculator/internal/enablebanking"
	"github.com/dimitris-taskou/cost-calculator/internal/handlers"
	"github.com/dimitris-taskou/cost-calculator/internal/middleware"
	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

func New(fs *firestore.Client, authClient *auth.Client, app *firebasesdk.App, anthropicKey, schedulerSecret string, bank *enablebanking.Client, bankRedirectURL string, resendAPIKey, resendFromEmail, adminUIDs string) *gin.Engine {
	r := gin.Default()

	r.Use(cors.New(cors.Config{
		AllowAllOrigins: true,
		AllowMethods:    []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowHeaders:    []string{"Origin", "Content-Type", "Authorization", "X-Scheduler-Secret"},
	}))

	cardsH := handlers.NewCardsHandler(fs)
	providersH := handlers.NewProvidersHandler(fs)
	templatesH := handlers.NewProviderTemplatesHandler(fs)
	pusher := handlers.NewPusher(fs, app)
	billsH := handlers.NewBillsHandler(fs, pusher)
	expensesH := handlers.NewExpensesHandler(fs)
	incomeH := handlers.NewIncomeHandler(fs)
	scanH := handlers.NewScanHandler(os.Getenv("GEMINI_API_KEY"), fs)
	var emailClient *email.Client
	if resendAPIKey != "" {
		emailClient = email.NewClient(resendAPIKey, resendFromEmail)
	}
	notifyH := handlers.NewNotifyHandler(fs, app, schedulerSecret, emailClient)
	settingsH := handlers.NewSettingsHandler(fs)
	bankH := handlers.NewBankHandler(fs, bank, pusher, bankRedirectURL)
	membersH := handlers.NewMembersHandler(fs)
	agentH := handlers.NewAgentHandler(fs, app)
	adminH := handlers.NewAdminHandler(fs, authClient)
	dataH := handlers.NewDataHandler(fs, authClient)
	sharingH := handlers.NewSharingHandler(fs)
	settlementsH := handlers.NewSettlementsHandler(fs)

	// Daily bill reminders run in-process (replaces Cloud Scheduler). Only in
	// release mode, so a local dev server never pushes to real users.
	if gin.Mode() == gin.ReleaseMode && os.Getenv("DAILY_REMINDERS") != "off" {
		notifyH.StartDailyReminders(context.Background())
		bankH.StartDailySync(context.Background())
	}

	authMW := middleware.Auth(authClient)
	rateMW := middleware.RateLimit()
	agentRateMW := middleware.AgentRateLimit()
	adminMW := middleware.Admin(adminUIDs)

	api := r.Group("/api")

	// Health check — unauthenticated, used for warmup ping
	api.GET("/health", func(c *gin.Context) { c.JSON(200, gin.H{"ok": true}) })

	// Scheduler-called endpoint (authenticated via X-Scheduler-Secret header)
	api.POST("/notify/send-reminders", notifyH.SendReminders)

	// Forwarded email from the Cloudflare Email Worker (X-Inbound-Secret header)
	inboundH := handlers.NewInboundHandler(fs, pusher)
	api.POST("/inbound/email", inboundH.ReceiveEmail)

	protected := api.Group("/")
	protected.Use(authMW, rateMW)
	{
		protected.GET("/providers", providersH.ListProviders)
		protected.GET("/user/providers", providersH.ListUserProviders)
		protected.POST("/user/providers", providersH.AddUserProvider)
		protected.PUT("/user/providers/:id", providersH.UpdateUserProvider)
		protected.DELETE("/user/providers/:id", providersH.DeleteUserProvider)

		protected.GET("/user/provider-templates", templatesH.List)
		protected.POST("/user/provider-templates", templatesH.Create)
		protected.DELETE("/user/provider-templates/:id", templatesH.Delete)

		protected.GET("/bills", billsH.ListBills)
		protected.POST("/bills", billsH.CreateBill)
		protected.PUT("/bills/:id", billsH.UpdateBill)
		protected.DELETE("/bills/:id", billsH.DeleteBill)
		protected.DELETE("/bills", billsH.BulkDeleteBills)
		protected.PATCH("/bills/:id/pay", billsH.MarkPaid)
		protected.PATCH("/bills/:id/pay-partial", billsH.MarkPartialPaid)
		protected.PATCH("/bills/:id/unpay", billsH.MarkUnpaid)
		protected.PATCH("/bills/:id/standing-order", billsH.SetStandingOrder)

		protected.GET("/inbound/address", inboundH.GetAddress)
		protected.POST("/inbound/address/rotate", inboundH.RotateAddress)
		protected.GET("/inbound/items", inboundH.ListItems)
		protected.POST("/inbound/items/:id/resolve", inboundH.ResolveItem)
		protected.POST("/bills/copy-month", billsH.CopyMonth)
		protected.POST("/bills/scan", scanH.ScanBill)
		protected.POST("/bills/parse-email", scanH.ParseEmail)
		protected.POST("/bills/scan-emails", scanH.ScanEmails)

		protected.GET("/cards", cardsH.List)
		protected.POST("/cards", cardsH.Create)
		protected.PUT("/cards/:id", cardsH.Update)
		protected.DELETE("/cards/:id", cardsH.Delete)
		protected.POST("/cards/:id/secure", cardsH.StoreSecure)
		protected.DELETE("/cards/:id/secure", cardsH.ClearSecure)

		protected.GET("/expenses", expensesH.List)
		protected.POST("/expenses", expensesH.Create)
		protected.PUT("/expenses/:id", expensesH.Update)
		protected.PATCH("/expenses/:id/buy", expensesH.MarkBought)
		protected.DELETE("/expenses/:id", expensesH.Delete)

		protected.GET("/income", incomeH.List)
		protected.POST("/income", incomeH.Create)
		protected.PUT("/income/:id", incomeH.Update)
		protected.DELETE("/income/:id", incomeH.Delete)
		protected.DELETE("/income", incomeH.BulkDelete)

		protected.GET("/dashboard", billsH.Dashboard)
		protected.GET("/analytics", billsH.Analytics)

		protected.POST("/notify/register", notifyH.RegisterToken)

		protected.GET("/settings", settingsH.GetSettings)
		protected.PUT("/settings", settingsH.UpdateSettings)
		protected.DELETE("/account", settingsH.DeleteAccount)

		protected.GET("/bank/institutions", bankH.ListInstitutions)
		protected.POST("/bank/connect", bankH.Connect)
		protected.POST("/bank/callback", bankH.Callback)
		protected.GET("/bank/status", bankH.Status)
		protected.POST("/bank/sync", bankH.Sync)
		protected.DELETE("/bank/disconnect", bankH.Disconnect)

		protected.GET("/members", membersH.List)
		protected.POST("/members", membersH.Create)
		protected.PUT("/members/:id", membersH.Update)
		protected.DELETE("/members/:id", membersH.Delete)

		protected.GET("/settlements", settlementsH.List)
		protected.POST("/settlements", settlementsH.Create)
		protected.DELETE("/settlements/:id", settlementsH.Delete)

		// Agent routes — stricter rate limit
		agent := protected.Group("/agent")
		agent.Use(agentRateMW)
		{
			agent.POST("/pay/:billId", agentH.Pay)
			agent.POST("/otp/:jobId", agentH.SubmitOTP)
			agent.GET("/credentials", agentH.GetCredentials)
			agent.GET("/jobs", agentH.ListJobs)
		}

		// Sharing routes
		protected.GET("/sharing", sharingH.ListShares)
		protected.POST("/sharing/invite", sharingH.GenerateInvite)
		protected.POST("/sharing/accept", sharingH.AcceptInvite)
		protected.DELETE("/sharing/:id", sharingH.RevokeAccess)

		// Data export / import / transfer (all authenticated users)
		protected.GET("/data/export/bills", dataH.ExportBills)
		protected.GET("/data/export/expenses", dataH.ExportExpenses)
		protected.POST("/data/import/bills", dataH.ImportBills)
		protected.POST("/data/import/expenses", dataH.ImportExpenses)
		protected.POST("/data/transfer", dataH.Transfer)

		// Admin routes — requires admin UID
		admin := protected.Group("/admin")
		admin.Use(adminMW)
		{
			admin.GET("/stats", adminH.GetStats)
			admin.GET("/users", adminH.ListUsers)
			admin.GET("/agent-jobs", adminH.ListAgentJobs)
			admin.GET("/data/export/bills", dataH.AdminExportBills)
			admin.GET("/data/export/expenses", dataH.AdminExportExpenses)
			admin.POST("/data/transfer", dataH.AdminTransfer)
		}
	}

	return r
}
