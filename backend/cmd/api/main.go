package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/joho/godotenv"

	"github.com/janaiegeonu/PaySplit/backend/integrations/brevo"
	"github.com/janaiegeonu/PaySplit/backend/integrations/bytid"
	"github.com/janaiegeonu/PaySplit/backend/integrations/paystack"
	"github.com/janaiegeonu/PaySplit/backend/internal/admin"
	"github.com/janaiegeonu/PaySplit/backend/internal/auth"
	"github.com/janaiegeonu/PaySplit/backend/internal/beneficiaries"
	"github.com/janaiegeonu/PaySplit/backend/internal/emailprefs"
	"github.com/janaiegeonu/PaySplit/backend/internal/flutterwavesandbox"
	"github.com/janaiegeonu/PaySplit/backend/internal/kyc"
	"github.com/janaiegeonu/PaySplit/backend/internal/notifications"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/database"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/security"
	"github.com/janaiegeonu/PaySplit/backend/internal/salaryaccounts"
	"github.com/janaiegeonu/PaySplit/backend/internal/salarypayments"
	"github.com/janaiegeonu/PaySplit/backend/internal/salaryschedule"
	"github.com/janaiegeonu/PaySplit/backend/internal/splitrules"
	"github.com/janaiegeonu/PaySplit/backend/internal/transactions"
	"github.com/janaiegeonu/PaySplit/backend/internal/users"
	"github.com/janaiegeonu/PaySplit/backend/internal/wallets"
)

func main() {
	// Load local development environment variables.
	if err := godotenv.Load(); err != nil {
		log.Printf("No local .env file loaded: %v", err)
	}

	port := os.Getenv("PORT")

	if port == "" {
		port = "8080"
	}

	appEnv := os.Getenv("APP_ENV")

	cookieSecure := os.Getenv("COOKIE_SECURE") == "true"

	if appEnv == "production" && !cookieSecure {
		log.Fatal("COOKIE_SECURE must be true in production")
	}

	// Establish the PostgreSQL connection.
	dbCtx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)

	defer cancel()

	pool, err := database.NewPool(
		dbCtx,
		os.Getenv("DATABASE_URL"),
	)

	if err != nil {
		log.Fatalf("Database connection failed: %v", err)
	}

	defer pool.Close()

	log.Println("Successfully connected to PostgreSQL")

	// Configure the Brevo verification email sender.
	var mailer auth.VerificationMailer

	brevoHost := strings.TrimSpace(
		os.Getenv("BREVO_SMTP_HOST"),
	)

	brevoLogin := strings.TrimSpace(
		os.Getenv("BREVO_SMTP_LOGIN"),
	)

	brevoKey := os.Getenv("BREVO_SMTP_KEY")

	brevoSenderEmail := strings.TrimSpace(
		os.Getenv("BREVO_SENDER_EMAIL"),
	)

	brevoSenderName := strings.TrimSpace(
		os.Getenv("BREVO_SENDER_NAME"),
	)

	brevoPort := 587

	configuredPort := strings.TrimSpace(
		os.Getenv("BREVO_SMTP_PORT"),
	)

	if configuredPort != "" {
		brevoPort, err = strconv.Atoi(configuredPort)

		if err != nil {
			log.Fatal("BREVO_SMTP_PORT must be a valid number")
		}
	}

	// Determine whether Brevo settings have been supplied.
	brevoConfigured :=
		brevoHost != "" ||
			brevoLogin != "" ||
			brevoKey != "" ||
			brevoSenderEmail != "" ||
			brevoSenderName != "" ||
			configuredPort != ""

	if brevoConfigured {
		// Use Brevo's standard SMTP relay host if omitted.
		if brevoHost == "" {
			brevoHost = "smtp-relay.brevo.com"
		}

		sender, err := brevo.NewSender(brevo.Config{
			Host:        brevoHost,
			Port:        brevoPort,
			Login:       brevoLogin,
			Key:         brevoKey,
			SenderEmail: brevoSenderEmail,
			SenderName:  brevoSenderName,
			AppBaseURL:  os.Getenv("APP_BASE_URL"),
		})

		if err != nil {
			log.Fatalf(
				"Brevo email configuration failed: %v",
				err,
			)
		}

		mailer = sender

		log.Println("Brevo verification email sender configured")
	} else {
		log.Println(
			"Brevo SMTP is not configured; registration emails are unavailable",
		)
	}

	// Initialise authentication.
	authService := auth.NewService(pool)

	authHandler := auth.NewHandler(
		authService,
		mailer,
		auth.CookieConfig{
			Name:   "paysplit_session",
			Domain: os.Getenv("COOKIE_DOMAIN"),
			Secure: cookieSecure,
		},
	)

	// Initialise user profile management.
	profileService := users.NewService(pool)

	profileHandler := users.NewHandler(
		profileService,
	)

	// Initialise KYC management.
	kycService := kyc.NewService(pool)

	kycHandler := kyc.NewHandler(
		kycService,
	)

	// Configure the HTTP router.
	router := chi.NewRouter()

	router.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		_, err := w.Write([]byte(
			`{"status":"ok","service":"paysplit-api"}`,
		))

		if err != nil {
			log.Printf("Health response error: %v", err)
		}
	})

	router.Get("/ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(
			r.Context(),
			2*time.Second,
		)

		defer cancel()

		if err := pool.Ping(ctx); err != nil {
			w.Header().Set("Content-Type", "application/json")

			w.WriteHeader(http.StatusServiceUnavailable)

			_, writeErr := w.Write([]byte(
				`{"status":"unavailable","database":"disconnected"}`,
			))

			if writeErr != nil {
				log.Printf(
					"Readiness response error: %v",
					writeErr,
				)
			}

			return
		}

		w.Header().Set("Content-Type", "application/json")

		_, err := w.Write([]byte(
			`{"status":"ready","database":"connected"}`,
		))

		if err != nil {
			log.Printf(
				"Readiness response error: %v",
				err,
			)
		}
	})

	// Register authentication endpoints.
	authHandler.RegisterRoutes(router)

	// Phase 16.11D — Account management
	if err := authHandler.RegisterAccountManagementRoutes(
		router,
		appEnv,
	); err != nil {
		panic("Account management configuration: " + err.Error())
	}

	if err := authHandler.RegisterAccountManagementRoutes(router, appEnv); err != nil {
		panic("Account management configuration: " + err.Error())
	}

	// Email notification preferences — Phase 16.11C
	if err := emailprefs.RegisterRoutes(
		router,
		pool,
		appEnv,
		authHandler.RequireAuth,
	); err != nil {
		panic("Email preferences configuration: " + err.Error())
	}

	// ==========================================
	// GOOGLE OAUTH AUTHENTICATION
	// ==========================================

	if err := authHandler.RegisterGoogleRoutes(
		router,
		auth.GoogleConfig{
			Enabled: os.Getenv("ENABLE_GOOGLE_AUTH") == "1",

			ClientID: os.Getenv("GOOGLE_CLIENT_ID"),

			ClientSecret: os.Getenv("GOOGLE_CLIENT_SECRET"),

			RedirectURL: os.Getenv("GOOGLE_REDIRECT_URL"),

			AppEnv: appEnv,
		},
	); err != nil {
		log.Fatalf(
			"Google authentication configuration failed: %v",
			err,
		)
	}

	log.Println("PaySplit Google authentication configured")
	profileHandler.RegisterRoutes(
		router,
		authHandler.RequireAuth,
	)
	// Register KYC endpoints.
	kycHandler.RegisterRoutes(
		router,
		authHandler.RequireAuth,
	)
	kycHandler.RegisterRoutes(
		router,
		authHandler.RequireAuth,
	)

	// Configure hosted identity verification.
	if os.Getenv("KYC_PROVIDER") == "bytid" {

		// Sandbox verification must never be enabled
		// as the production verification configuration.
		if appEnv == "production" {
			log.Fatal(
				"Bytid sandbox verification cannot be used in production",
			)
		}

		bytidClient, err := bytid.NewClient(
			bytid.Config{
				Environment: os.Getenv("BYTID_ENV"),
				BaseURL:     os.Getenv("BYTID_BASE_URL"),
				APIKey:      os.Getenv("BYTID_API_KEY"),
			},
		)

		if err != nil {
			log.Fatalf(
				"Bytid configuration failed: %v",
				err,
			)
		}

		linkEncryptor, err := security.NewEncryptor(
			os.Getenv("KYC_LINK_ENCRYPTION_KEY"),
		)

		if err != nil {
			log.Fatalf(
				"KYC encryption configuration failed: %v",
				err,
			)
		}

		kycSessionService := kyc.NewSessionService(
			pool,
			bytidClient,
			linkEncryptor,
		)

		kycSessionHandler := kyc.NewSessionHandler(
			kycSessionService,
		)

		kycSessionHandler.RegisterRoutes(
			router,
			authHandler.RequireAuth,
		)

		log.Println(
			"Bytid sandbox KYC service configured",
		)

	} else {
		log.Println(
			"Hosted KYC verification is not configured",
		)
	}

	// ==========================================
	// SALARY ACCOUNT SERVICE
	// ==========================================

	var flwClient *flutterwavesandbox.Client
	var flwEncryptor *security.Encryptor
	if os.Getenv("SALARY_ACCOUNT_PROVIDER") == "local_sandbox" || os.Getenv("SALARY_ACCOUNT_PROVIDER") == "flutterwave_sandbox" {

		salaryEncryptor, err := security.NewEncryptor(
			os.Getenv("SALARY_ACCOUNT_ENCRYPTION_KEY"),
		)

		if err != nil {
			log.Fatalf(
				"Salary account encryption configuration failed: %v",
				err,
			)
		}

		salaryAccountService, err := salaryaccounts.NewService(pool, salaryEncryptor, appEnv)
		if os.Getenv("SALARY_ACCOUNT_PROVIDER") == "flutterwave_sandbox" {
			if os.Getenv("ENABLE_LOCAL_FLUTTERWAVE_FLOW") != "1" {
				log.Fatal("Explicit local Flutterwave sandbox enablement required")
			}
			flwClient, err = flutterwavesandbox.New(os.Getenv("FLUTTERWAVE_SECRET_KEY"))
			if err != nil {
				log.Fatal("Flutterwave test credentials required")
			}
			flwEncryptor = salaryEncryptor
			salaryAccountService, err = salaryaccounts.NewFlutterwaveService(pool, salaryEncryptor, appEnv, os.Getenv("SALARY_ACCOUNT_ENCRYPTION_KEY"), flwClient)
		}

		if err != nil {
			log.Fatalf(
				"Salary account configuration failed: %v",
				err,
			)
		}

		salaryAccountHandler := salaryaccounts.NewHandler(
			salaryAccountService,
		)

		salaryAccountHandler.RegisterRoutes(
			router,
			authHandler.RequireAuth,
		)

		log.Println(
			"PaySplit sandbox salary account service configured",
		)

	} else {
		log.Println(
			"Salary account provisioning is not configured",
		)
	}

	// ==========================================
	// SALARY SCHEDULE MANAGEMENT
	// ==========================================

	if err := salaryschedule.RegisterRoutes(
		router,
		pool,
		authHandler.RequireAuth,
	); err != nil {
		log.Fatalf("Failed to configure salary schedule: %v", err)
	}

	log.Println("PaySplit salary schedule service configured")

	// ==========================================
	// WALLET MANAGEMENT
	// ==========================================

	if err := wallets.RegisterRoutes(
		router,
		pool,
		authHandler.RequireAuth,
	); err != nil {
		log.Fatalf("Failed to configure wallet service: %v", err)
	}

	log.Println("PaySplit wallet management service configured")

	// ==========================================
	// BENEFICIARY MANAGEMENT
	// ==========================================

	beneficiaryClient, err := paystack.NewClient(
		paystack.Config{
			SecretKey: os.Getenv("PAYSTACK_SECRET_KEY"),
		},
	)

	if err != nil {
		log.Fatalf(
			"Failed to configure Paystack beneficiary lookup: %v",
			err,
		)
	}

	beneficiaryEncryptor, err := security.NewEncryptor(
		os.Getenv("BENEFICIARY_ENCRYPTION_KEY"),
	)

	if err != nil {
		log.Fatalf(
			"Failed to configure beneficiary encryption: %v",
			err,
		)
	}

	if err := beneficiaries.RegisterRoutes(
		router,
		pool,
		beneficiaryEncryptor,
		beneficiaryClient,
		appEnv,
		authHandler.RequireAuth,
		flwClient,
	); err != nil {
		log.Fatalf(
			"Failed to configure beneficiary management: %v",
			err,
		)
	}

	log.Println("PaySplit beneficiary management configured")

	// ==========================================
	// SALARY SPLIT-RULE MANAGEMENT
	// ==========================================

	if err := splitrules.RegisterRoutes(
		router,
		pool,
		appEnv,
		authHandler.RequireAuth,
	); err != nil {
		log.Fatalf(
			"Failed to configure split-rule management: %v",
			err,
		)
	}

	log.Println("PaySplit split-rule management configured")

	// ==========================================
	// SALARY PAYMENT MANAGEMENT
	// ==========================================

	if err := salarypayments.RegisterRoutes(
		router,
		pool,
		appEnv,
		authHandler.RequireAuth,
	); err != nil {
		log.Fatalf(
			"Failed to configure salary payment management: %v",
			err,
		)
	}

	log.Println("PaySplit salary payment management configured")

	// ==========================================
	// SALARY SPLIT EXECUTION HISTORY
	// ==========================================

	if err := salarypayments.RegisterSplitRoutes(
		router,
		pool,
		appEnv,
		authHandler.RequireAuth,
	); err != nil {
		log.Fatalf(
			"Failed to configure salary split execution routes: %v",
			err,
		)
	}

	log.Println("PaySplit salary split execution history configured")

	// ==========================================
	// TRANSACTIONS, RECEIPTS AND STATEMENTS
	// ==========================================

	if err := transactions.RegisterRoutes(
		router,
		pool,
		appEnv,
		authHandler.RequireAuth,
	); err != nil {
		log.Fatalf(
			"Failed to configure transaction management: %v",
			err,
		)
	}

	log.Println("PaySplit transaction management configured")

	// ==========================================
	// NOTIFICATION CENTRE AND PREFERENCES
	// ==========================================

	if err := notifications.RegisterRoutes(
		router,
		pool,
		appEnv,
		authHandler.RequireAuth,
	); err != nil {
		log.Fatalf(
			"Failed to configure notification management: %v",
			err,
		)
	}

	log.Println("PaySplit notification management configured")

	// ==========================================
	// ADMIN DASHBOARD MANAGEMENT
	// ==========================================

	if err := admin.RegisterRoutes(
		router,
		pool,
		appEnv,
	); err != nil {
		log.Fatalf(
			"Failed to configure admin management: %v",
			err,
		)
	}

	log.Println("PaySplit admin management configured")

	// ==========================================
	// ADMINISTRATIVE SYNTHETIC SALARY PAY-INS
	// ==========================================

	if err := admin.RegisterSecurityRoutes(router, pool, appEnv); err != nil {
		panic("Admin security configuration: " + err.Error())
	}
	if err := admin.RegisterWorkspaceRoutes(router,
		pool,
		appEnv,
		os.Getenv("ENABLE_LOCAL_ADMIN_PAYIN") == "1"); err != nil {
		panic("Admin workspace configuration: " + err.Error())
	}
	if err := admin.RegisterPayinRoutes(
		router,
		pool,
		appEnv,
		os.Getenv("ENABLE_LOCAL_ADMIN_PAYIN") == "1",
	); err != nil {
		log.Fatalf(
			"Failed to configure administrative pay-ins: %v",
			err,
		)
	}

	log.Println("PaySplit administrative pay-in routes configured")
	if flwClient != nil {
		if os.Getenv("FLUTTERWAVE_FEE_POLICY") != "deduct_provider_fee_sandbox" {
			log.Fatal("Explicit sandbox fee policy required")
		}
		flow, e := salarypayments.NewFlutterwaveFlow(pool, flwClient, flwEncryptor, os.Getenv("FLUTTERWAVE_WEBHOOK_SECRET"), appEnv)
		if e != nil {
			log.Fatal("Flutterwave flow configuration invalid")
		}
		flow.AllowIncoming = os.Getenv("ENABLE_LOCAL_FLUTTERWAVE_INCOMING") == "1"
		if os.Getenv("ENABLE_LOCAL_FLUTTERWAVE_PAYOUTS") == "1" {
			cap, e := strconv.ParseInt(os.Getenv("FLUTTERWAVE_PAYOUT_FEE_CAP_KOBO"), 10, 64)
			if e != nil || cap <= 0 || cap > 100000 {
				log.Fatal("Explicit sandbox payout fee ceiling required (1-100000 kobo)")
			}
			flow.PayoutEnc = beneficiaryEncryptor
			flow.PayoutCap = cap
		}
		router.Post("/webhooks/flutterwave", flow.Webhook)
		if e = admin.RegisterFlutterwaveRoutes(router, flow, appEnv, os.Getenv("ENABLE_LOCAL_ADMIN_PAYIN") == "1"); e != nil {
			log.Fatal("Flutterwave admin routes configuration invalid")
		}
		go flow.Run(context.Background())
	}

	server := &http.Server{
		Addr:              ":" + port,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	log.Printf(
		"PaySplit API running on http://localhost:%s",
		port,
	)

	if err := server.ListenAndServe(); err != nil &&
		!errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("API server failed: %v", err)
	}
}
