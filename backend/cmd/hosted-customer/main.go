package main

import (
	"context"
	"errors"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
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
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/security"
	"github.com/janaiegeonu/PaySplit/backend/internal/salaryaccounts"
	"github.com/janaiegeonu/PaySplit/backend/internal/salarypayments"
	"github.com/janaiegeonu/PaySplit/backend/internal/salaryschedule"
	"github.com/janaiegeonu/PaySplit/backend/internal/splitrules"
	"github.com/janaiegeonu/PaySplit/backend/internal/transactions"
	"github.com/janaiegeonu/PaySplit/backend/internal/txmail"
	"github.com/janaiegeonu/PaySplit/backend/internal/users"
	"github.com/janaiegeonu/PaySplit/backend/internal/wallets"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	if os.Getenv("APP_ENV") != "hosted_customer" {
		log.Fatal("APP_ENV must be hosted_customer")
	}
	origin, e := httpsOrigin(os.Getenv("APP_BASE_URL"))
	if e != nil {
		log.Fatal(e)
	}
	emails, e := registrationEmails(os.Getenv("ASSESSMENT_OPEN_REGISTRATION"), os.Getenv("ASSESSMENT_ALLOWED_EMAILS"))
	if e != nil {
		log.Fatal(e)
	}
	uri, e := normalizeURI(os.Getenv("HOSTED_CUSTOMER_DATABASE_URL"))
	if e != nil {
		log.Fatal("Invalid assessment database URI")
	}
	cfg, e := pgxpool.ParseConfig(uri)
	if e != nil {
		log.Fatal("Invalid assessment database config")
	}
	c := cfg.ConnConfig
	if c.Database != assessmentDB || !neonHost.MatchString(c.Host) || c.Port != 5432 || c.TLSConfig == nil || c.TLSConfig.InsecureSkipVerify || c.TLSConfig.ServerName != c.Host || len(c.Fallbacks) != 0 {
		log.Fatal("Assessment database TLS configuration refused")
	}
	cfg.MaxConns = 5
	c.ConnectTimeout = 5 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		log.Fatal("Database pool unavailable")
	}
	defer pool.Close()
	check := func(ctx context.Context) error {
		var name string
		var version int64
		e := pool.QueryRow(ctx, `SELECT current_database(), COALESCE(MAX(version_id),0) FROM public.goose_db_version WHERE is_applied`).Scan(&name, &version)
		if e != nil || name != assessmentDB || version != assessmentVersion {
			return errors.New("Assessment schema unavailable")
		}
		return nil
	}
	if check(ctx) != nil {
		log.Fatal("Assessment schema check failed")
	}
	mailer, e := brevo.NewHTTPSender(os.Getenv("BREVO_API_KEY"), os.Getenv("BREVO_SENDER_EMAIL"), os.Getenv("BREVO_SENDER_NAME"), origin)
	if e != nil {
		log.Fatal(e)
	}
	router := chi.NewRouter()
	h := auth.NewHandler(auth.NewService(pool), mailer, auth.CookieConfig{Name: "__Host-paysplit_session", Secure: true})
	h.RegisterRoutes(router)
	googleEnabled, e := hostedFlag(os.Getenv("ENABLE_HOSTED_GOOGLE_AUTH"))
	if e != nil {
		log.Print("Hosted Google disabled: ENABLE_HOSTED_GOOGLE_AUTH must be 0 or 1")
		googleEnabled = false
	}
	googleConfig := auth.GoogleConfig{Enabled: googleEnabled, AppEnv: "hosted_customer", ClientID: os.Getenv("GOOGLE_CLIENT_ID"), ClientSecret: os.Getenv("GOOGLE_CLIENT_SECRET"), RedirectURL: os.Getenv("GOOGLE_REDIRECT_URL"), HostedOrigin: origin, EmailPermitted: func(email string) bool { return emailPermitted(emails, email) }}
	if e = h.RegisterGoogleRoutes(router, googleConfig); e != nil {
		// RegisterGoogleRoutes validates before registering any enabled route.
		// Fail closed for Google without taking unrelated services offline.
		log.Printf("Hosted Google disabled: %v", e)
		googleEnabled = false
		googleConfig.Enabled = false
		if e = h.RegisterGoogleRoutes(router, googleConfig); e != nil {
			log.Fatal("Unable to register disabled Google status route")
		}
	}
	log.Printf("Hosted Google startup configuration: enabled=%t", googleEnabled)
	adminEnabled, e := hostedFlag(os.Getenv("ENABLE_HOSTED_ADMIN"))
	if e != nil {
		log.Fatal("Invalid hosted admin flag")
	}
	adminEmail := os.Getenv("HOSTED_ADMIN_EMAIL")
	adminRecovery, recoveryFlagErr := hostedFlag(os.Getenv("ENABLE_HOSTED_ADMIN_RECOVERY"))
	if recoveryFlagErr != nil {
		log.Print("Hosted administrator recovery disabled: invalid flag")
		adminRecovery = false
	}
	if adminEnabled {
		if e = admin.RegisterHostedRoutes(router, pool, "hosted_customer", adminEmail); e != nil {
			log.Fatal("Hosted admin configuration invalid")
		}
	}
	if e = h.RegisterHostedRecoveryRoutes(router, "hosted_customer", origin, func(email string) bool { return emailPermitted(emails, email) }, mailer); e != nil {
		log.Fatal("Hosted recovery routes unavailable")
	}
	requireApproved := func(next http.Handler) http.Handler {
		return h.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u, ok := auth.UserFromContext(r.Context())
			if !ok || !emailPermitted(emails, u.Email) {
				http.Error(w, "Assessment access restricted", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		}))
	}
	if e = h.RegisterHostedAccountManagementRoutes(router, "hosted_customer", origin, requireApproved); e != nil {
		log.Fatal("Hosted account controls unavailable")
	}
	if e = emailprefs.RegisterHostedRoutes(router, pool, "hosted_customer", origin, requireApproved); e != nil {
		log.Fatal("Hosted email preferences unavailable")
	}
	if e = notifications.RegisterHostedPreferenceRoutes(router, pool, "hosted_customer", origin, requireApproved); e != nil {
		log.Fatal("Hosted notification preferences unavailable")
	}
	users.NewHandler(users.NewService(pool)).RegisterRoutes(router, requireApproved)
	if e = wallets.RegisterRoutes(router, pool, requireApproved); e != nil {
		log.Fatal("Wallet routes unavailable")
	}
	if e = transactions.RegisterHostedReadRoutes(router, pool, "hosted_customer", requireApproved); e != nil {
		log.Fatal("Hosted transaction routes unavailable")
	}
	if e = salarypayments.RegisterHostedReadRoutes(router, pool, "hosted_customer", requireApproved); e != nil {
		log.Fatal("Hosted salary history unavailable")
	}
	if e = salarypayments.RegisterHostedSplitReadRoutes(router, pool, "hosted_customer", requireApproved); e != nil {
		log.Fatal("Hosted split history unavailable")
	}
	if e = notifications.RegisterHostedReadRoutes(router, pool, "hosted_customer", requireApproved); e != nil {
		log.Fatal("Hosted notification history unavailable")
	}
	if e = salaryschedule.RegisterRoutes(router, pool, requireApproved); e != nil {
		log.Fatal("Hosted salary schedule unavailable")
	}
	kycEnabled, e := hostedKYCEnabled(os.Getenv("ENABLE_HOSTED_BYTID_KYC"))
	if e != nil {
		log.Fatal(e)
	}
	if kycEnabled {
		client, err := bytid.NewClient(bytid.Config{Environment: os.Getenv("BYTID_ENV"), BaseURL: os.Getenv("BYTID_BASE_URL"), APIKey: os.Getenv("BYTID_API_KEY")})
		if err != nil {
			log.Fatal("Hosted Bytid sandbox configuration invalid")
		}
		enc, err := security.NewEncryptor(os.Getenv("KYC_LINK_ENCRYPTION_KEY"))
		if err != nil {
			log.Fatal("Hosted KYC encryption configuration invalid")
		}
		svc, err := kyc.NewHostedAssessmentSessionService(pool, client, enc, origin)
		if err != nil {
			log.Fatal("Hosted KYC database configuration invalid")
		}
		kyc.NewHandler(kyc.NewService(pool)).RegisterRoutes(router, requireApproved)
		kyc.NewSessionHandler(svc).RegisterRoutes(router, requireApproved)
	}
	configEnabled, e := financialConfigEnabled(os.Getenv("ENABLE_HOSTED_FINANCIAL_CONFIG"), kycEnabled)
	if e != nil {
		log.Fatal(e)
	}
	executionEnabled, payoutCap, e := executionConfig(os.Getenv("ENABLE_HOSTED_FLUTTERWAVE_INCOMING"), os.Getenv("ENABLE_HOSTED_FLUTTERWAVE_PAYOUTS"), os.Getenv("FLUTTERWAVE_FEE_POLICY"), os.Getenv("FLUTTERWAVE_PAYOUT_FEE_CAP_KOBO"), configEnabled)
	if e != nil {
		log.Fatal(e)
	}
	manualEnabled, e := hostedFlag(os.Getenv("ENABLE_HOSTED_MANUAL_SPLIT"))
	if e != nil || (manualEnabled && !executionEnabled) {
		log.Fatal("Hosted manual split requires hosted execution")
	}
	adminPayins, e := hostedFlag(os.Getenv("ENABLE_HOSTED_ADMIN_PAYIN"))
	if e != nil || (adminPayins && (!adminEnabled || !executionEnabled)) {
		log.Fatal("Hosted admin pay-ins require hosted admin and execution")
	}
	if adminEnabled {
		if e = admin.RegisterHostedWorkspaceRoutes(router, pool, "hosted_customer", adminEmail, origin, adminRecovery, adminPayins, executionEnabled, payoutCap > 0, mailer); e != nil {
			log.Fatal("Hosted administrator workspace configuration invalid")
		}
	}
	workerCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	recipients, since, err := txmail.HostedDeliveryConfig(os.Getenv("ENABLE_HOSTED_TRANSACTIONAL_EMAIL"), os.Getenv("HOSTED_TRANSACTIONAL_EMAIL_RECIPIENTS"), os.Getenv("HOSTED_TRANSACTIONAL_EMAIL_SINCE"), time.Now())
	if err != nil {
		log.Fatal("Hosted transactional email configuration invalid")
	}
	for _, recipient := range recipients {
		if !emailPermitted(emails, recipient) {
			log.Fatal("Hosted transactional recipient is not permitted")
		}
	}
	var hostedMail *txmail.HostedWorker
	if len(recipients) > 0 {
		mailWorker, err := txmail.NewHostedWorker(pool, "hosted_customer", mailer, recipients, since)
		if err != nil {
			log.Fatal("Hosted transactional email worker refused")
		}
		hostedMail = mailWorker
	}
	if configEnabled {
		flw, err := flutterwavesandbox.New(os.Getenv("FLUTTERWAVE_SECRET_KEY"))
		if err != nil {
			log.Fatal("Hosted Flutterwave test key required")
		}
		ps, err := paystack.NewClient(paystack.Config{SecretKey: os.Getenv("PAYSTACK_SECRET_KEY")})
		if err != nil {
			log.Fatal("Hosted Paystack test key required")
		}
		salaryKey := os.Getenv("SALARY_ACCOUNT_ENCRYPTION_KEY")
		enc, err := security.NewEncryptor(salaryKey)
		if err != nil {
			log.Fatal("Hosted salary encryption key invalid")
		}
		benEnc, err := security.NewEncryptor(os.Getenv("BENEFICIARY_ENCRYPTION_KEY"))
		if err != nil {
			log.Fatal("Hosted beneficiary encryption key invalid")
		}
		svc, err := salaryaccounts.NewHostedFlutterwaveService(pool, enc, "hosted_customer", salaryKey, flw)
		if err != nil {
			log.Fatal("Hosted salary account configuration refused")
		}
		salaryaccounts.NewHandler(svc).RegisterRoutes(router, requireApproved)
		if err = beneficiaries.RegisterRoutes(router, pool, benEnc, ps, "hosted_customer", requireApproved, flw); err != nil {
			log.Fatal("Hosted beneficiary configuration refused")
		}
		if err = splitrules.RegisterRoutes(router, pool, "hosted_customer", requireApproved); err != nil {
			log.Fatal("Hosted split rule configuration refused")
		}
		if executionEnabled {
			flow, err := salarypayments.NewHostedFlutterwaveFlow(pool, flw, enc, os.Getenv("FLUTTERWAVE_WEBHOOK_SECRET"), "hosted_customer", benEnc, payoutCap)
			if err != nil {
				log.Fatal("Hosted Flutterwave execution configuration refused")
			}
			flow.HostedManual = manualEnabled
			if manualEnabled {
				if err = flow.RegisterHostedManualRoutes(router, "hosted_customer", origin, requireApproved); err != nil {
					log.Fatal("Hosted manual split unavailable")
				}
			}
			if adminEnabled {
				if err = admin.RegisterHostedFlutterwaveRoutes(router, flow, "hosted_customer", adminEmail, adminPayins); err != nil {
					log.Fatal("Hosted administrator pay-in configuration unavailable")
				}
			}
			router.Post("/webhooks/flutterwave", flow.Webhook)
			go flow.Run(workerCtx)
		}
	}
	log.Printf("Hosted financial configuration=%t; verified sandbox receipt processing=%t; sandbox payouts=%t", configEnabled, executionEnabled, payoutCap > 0)
	port, e := listenPort(os.Getenv("PORT"))
	if e != nil {
		log.Fatal(e)
	}
	srv := &http.Server{Addr: "0.0.0.0:" + port, Handler: gate(router, hostedHandler(check), map[string]bool{origin: true}, emails, kycEnabled, configEnabled, executionEnabled, manualEnabled, adminEnabled, googleEnabled), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 75 * time.Second, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 16384}
	log.Printf("Hosted customer API: open registration=%t; sandbox KYC=%t; manual=%t; admin=%t; admin test pay-ins=%t; Google=%t; no live money", emails["*"], kycEnabled, manualEnabled, adminEnabled, adminPayins, googleEnabled)
	go func() {
		<-workerCtx.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()
	if hostedMail != nil {
		go hostedMail.Run(workerCtx)
		log.Print("Hosted transactional email worker enabled for configured verified testers")
	}
	if e = srv.ListenAndServe(); e != nil && !errors.Is(e, http.ErrServerClosed) {
		log.Fatal("Server stopped")
	}
}
