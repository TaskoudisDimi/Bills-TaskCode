package config

import "os"

type Config struct {
	Port                string
	FirebaseProject     string
	CredentialsFile     string
	AnthropicAPIKey     string
	GeminiAPIKey        string
	SchedulerSecret     string
	NordigenSecretID    string
	NordigenSecretKey   string
	NordigenRedirectURL string
	ResendAPIKey        string
	ResendFromEmail     string
	AgentServiceURL     string
	AgentSecret         string
	AdminUIDs           string // comma-separated Firebase UIDs with admin access
}

func Load() *Config {
	return &Config{
		Port:                getEnv("PORT", "8080"),
		FirebaseProject:     getEnv("FIREBASE_PROJECT_ID", "billcalculator-fb2dd"),
		CredentialsFile:     getEnv("GOOGLE_APPLICATION_CREDENTIALS", ""),
		AnthropicAPIKey:     getEnv("ANTHROPIC_API_KEY", ""),
		GeminiAPIKey:        getEnv("GEMINI_API_KEY", ""),
		SchedulerSecret:     getEnv("SCHEDULER_SECRET", ""),
		NordigenSecretID:    getEnv("NORDIGEN_SECRET_ID", ""),
		NordigenSecretKey:   getEnv("NORDIGEN_SECRET_KEY", ""),
		NordigenRedirectURL: getEnv("NORDIGEN_REDIRECT_URL", "https://bills.task-code.com/bank/callback"),
		ResendAPIKey:        getEnv("RESEND_API_KEY", ""),
		ResendFromEmail:     getEnv("RESEND_FROM_EMAIL", "reminders@billtracker.app"),
		AgentServiceURL:     getEnv("AGENT_SERVICE_URL", ""),
		AgentSecret:         getEnv("AGENT_SECRET", ""),
		AdminUIDs:           getEnv("ADMIN_UIDS", ""),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
