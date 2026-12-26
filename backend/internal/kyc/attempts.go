package kyc

import (
	"context"
	"errors"
	"log"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/janaiegeonu/PaySplit/backend/integrations/bytid"
	"github.com/janaiegeonu/PaySplit/backend/internal/platform/security"
	"github.com/janaiegeonu/PaySplit/backend/internal/users"
)

var (
	ErrProfileIncomplete = errors.New(
		"Complete your profile before starting identity verification",
	)

	ErrVerificationAlreadyApproved = errors.New(
		"Your identity verification is already approved",
	)

	ErrActiveAttempt = errors.New(
		"An identity verification attempt is already active",
	)

	ErrReconciliationRequired = errors.New(
		"Your existing verification attempt requires reconciliation",
	)

	ErrVerificationUnavailable = errors.New(
		"Identity verification is temporarily unavailable",
	)
)

// SessionService manages hosted KYC verification attempts.
type SessionService struct {
	pool             *pgxpool.Pool
	provider         HostedProvider
	encryptor        *security.Encryptor
	hostedAssessment bool
	redirectURL      string
}

// HostedSession contains the information required
// to open or resume a hosted verification.
type HostedSession struct {
	AttemptID       uuid.UUID    `json:"attemptId"`
	IdentityType    IdentityType `json:"identityType"`
	Status          string       `json:"status"`
	VerificationURL string       `json:"verificationUrl"`
	ExpiresAt       time.Time    `json:"expiresAt"`
	Resumed         bool         `json:"resumed"`
}

// reservation represents an internally reserved attempt.
type reservation struct {
	ID        uuid.UUID
	Reference string
	Type      IdentityType
	Existing  *HostedSession
}

func NewSessionService(
	pool *pgxpool.Pool,
	provider HostedProvider,
	encryptor *security.Encryptor,
) *SessionService {

	return &SessionService{
		pool:      pool,
		provider:  provider,
		encryptor: encryptor,
	}
}

// linkContext binds an encrypted hosted URL to
// the user and verification attempt that own it.
func linkContext(
	userID uuid.UUID,
	attemptID uuid.UUID,
) []byte {

	return []byte(
		"paysplit:kyc-link:v1:" +
			userID.String() + ":" +
			attemptID.String(),
	)
}

// Only exact provider hosts are accepted. Do not permit arbitrary hosts or
// relax this allowlist merely because a provider request failed.
func validHostedURL(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil ||
		parsed.Opaque != "" || parsed.Hostname() == "" ||
		(parsed.Port() != "" && parsed.Port() != "443") {
		return false
	}
	switch strings.ToLower(parsed.Hostname()) {
	case "verify.elasto.ng", "www.bytid.com", "bytid.com":
	default:
		return false
	}
	// Bytid documents /kyc/<provider UUID>#<private token>.
	id, err := uuid.Parse(strings.TrimPrefix(parsed.Path, "/kyc/"))
	return strings.HasPrefix(parsed.Path, "/kyc/") && err == nil &&
		id != uuid.Nil && parsed.Fragment != "" && parsed.RawPath == ""
}

// In addition to the host, bind the link to the actual provider request ID.
func hostedURLMatchesProvider(value string, providerID uuid.UUID) bool {
	if !validHostedURL(value) || providerID == uuid.Nil {
		return false
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return false
	}
	id, err := uuid.Parse(strings.TrimPrefix(parsed.Path, "/kyc/"))
	return err == nil && id == providerID
}

// Validate correlation before trusting or persisting provider identifiers.
func matchesCreation(result *bytid.VerificationRequest, attempt *reservation) bool {
	return result != nil && attempt != nil && result.Environment == "test" &&
		result.Reference == attempt.Reference && result.Status == "pending" &&
		len(result.IDTypes) == 1 && result.IDTypes[0] == string(attempt.Type)
}

// Logs only short machine identifiers, never arbitrary provider payloads.
var diagnosticTokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}$`)
var diagnosticHostPattern = regexp.MustCompile(`^[A-Za-z0-9.-]{1,253}$`)
var decodeFieldPattern = regexp.MustCompile(`field="([A-Za-z0-9_.]{1,100})"`)

func diagnosticToken(value string) string {
	if diagnosticTokenPattern.MatchString(value) {
		return value
	}
	return "unavailable"
}

func logCreationError(attemptID uuid.UUID, stage string, err error) {
	var apiErr *bytid.APIError
	var dbErr *pgconn.PgError
	switch {
	case errors.As(err, &apiErr):
		log.Printf("[KYC] %s: attempt=%s http_status=%d code=%s request_id=%s",
			stage, attemptID, apiErr.HTTPStatus, diagnosticToken(apiErr.Code), diagnosticToken(apiErr.RequestID))
	case errors.As(err, &dbErr):
		log.Printf("[KYC] %s: attempt=%s sqlstate=%s constraint=%s",
			stage, attemptID, diagnosticToken(dbErr.Code), diagnosticToken(dbErr.ConstraintName))
	case errors.Is(err, context.DeadlineExceeded):
		log.Printf("[KYC] %s: attempt=%s reason=deadline_exceeded", stage, attemptID)
	case errors.Is(err, context.Canceled):
		log.Printf("[KYC] %s: attempt=%s reason=context_canceled", stage, attemptID)
	case errors.Is(err, bytid.ErrInvalidProviderResponse):
		log.Printf("[KYC] %s: attempt=%s reason=invalid_provider_response", stage, attemptID)
	case errors.Is(err, bytid.ErrUnexpectedEnvironment):
		log.Printf("[KYC] %s: attempt=%s reason=unexpected_environment", stage, attemptID)
	case errors.Is(err, bytid.ErrInvalidVerificationInput):
		log.Printf("[KYC] %s: attempt=%s reason=invalid_verification_input", stage, attemptID)
	default:
		// The client's decoding errors include no raw JSON, but arbitrary
		// transport errors can contain URLs. Log only a known safe category.
		reason := "unclassified_error"
		if strings.HasPrefix(err.Error(), "unexpected Bytid response structure") ||
			err.Error() == "Bytid response could not be decoded" {
			reason = "response_decode_failed"
			if match := decodeFieldPattern.FindStringSubmatch(err.Error()); len(match) == 2 {
				log.Printf("[KYC] Provider response decoding failed: attempt=%s field=%s", attemptID, match[1])
			}
		}
		log.Printf("[KYC] %s: attempt=%s reason=%s error_type=%T", stage, attemptID, reason, err)
		// Inspect wrapped error types without exposing
		// sensitive provider payloads or request URLs.
		for cause := errors.Unwrap(err); cause != nil; cause = errors.Unwrap(cause) {

			log.Printf(
				"[KYC] Underlying error: attempt=%s type=%T",
				attemptID,
				cause,
			)
		}
	}
}

// Start creates a new sandbox verification or resumes a saved pending one.
func (s *SessionService) Start(ctx context.Context, userID uuid.UUID, identityType string) (*HostedSession, error) {
	if s == nil || s.pool == nil || s.provider == nil || s.encryptor == nil {
		return nil, ErrVerificationUnavailable
	}
	if userID == uuid.Nil {
		return nil, ErrUserUnavailable
	}

	attempt, err := s.reserveAttempt(ctx, userID, identityType)
	if err != nil {
		return nil, err
	}
	if attempt.Existing != nil {
		return attempt.Existing, nil
	}

	// The reservation has already committed. Never retry a POST automatically.
	result, err := s.provider.CreateVerification(ctx, bytid.CreateVerificationInput{
		Reference:   attempt.Reference,
		IDTypes:     []string{string(attempt.Type)},
		RedirectURL: s.redirectURL,
	})
	if err != nil {
		logCreationError(attempt.ID, "Provider creation failed", err)
		s.markCreationUnknown(ctx, userID, attempt.ID)
		return nil, ErrVerificationUnavailable
	}
	if !matchesCreation(result, attempt) {
		if result == nil {
			log.Printf("[KYC] Empty provider response: attempt=%s", attempt.ID)
		} else {
			log.Printf("[KYC] Provider response correlation failed: attempt=%s test_environment=%t pending_status=%t reference_matches=%t identity_type_count=%d", attempt.ID, result.Environment == "test", result.Status == "pending", result.Reference == attempt.Reference, len(result.IDTypes))
		}
		s.markCreationUnknown(ctx, userID, attempt.ID)
		return nil, ErrVerificationUnavailable
	}

	providerID, err := uuid.Parse(result.ID)
	if err != nil || providerID == uuid.Nil {
		log.Printf("[KYC] Invalid provider verification ID: attempt=%s", attempt.ID)
		s.markCreationUnknown(ctx, userID, attempt.ID)
		return nil, ErrVerificationUnavailable
	}

	// Once correlated, retain the provider ID even if a later step fails.
	// A missing expiry may be recovered with a read-only GET, never another POST.
	expiry, expiryErr := time.Parse(time.RFC3339Nano, result.ExpiresAt)
	if result.ExpiresAt == "" {
		log.Printf("[KYC] Creation expiry missing; fetching session: attempt=%s provider_id=%s", attempt.ID, providerID)
		details, getErr := s.provider.GetVerification(ctx, providerID.String())
		if getErr != nil {
			logCreationError(attempt.ID, "Provider expiry retrieval failed", getErr)
		} else if matchesCreation(details, attempt) {
			returnedID, parseErr := uuid.Parse(details.ID)
			if parseErr == nil && returnedID == providerID {
				expiry, expiryErr = time.Parse(time.RFC3339Nano, details.ExpiresAt)
			}
		}
	}
	var knownExpiry *time.Time
	if expiryErr == nil {
		knownExpiry = &expiry
	}
	fail := func() (*HostedSession, error) {
		s.recordCreationUnknown(ctx, userID, attempt.ID, providerID.String(), knownExpiry)
		return nil, ErrVerificationUnavailable
	}
	if expiryErr != nil || !expiry.After(time.Now()) {
		log.Printf("[KYC] Invalid verification expiration: attempt=%s provider_id=%s parse_failed=%t", attempt.ID, providerID, expiryErr != nil)
		return fail()
	}

	if !hostedURLMatchesProvider(result.URL, providerID) {
		// Do not log the path, query or fragment: they can contain credentials.
		host, scheme, pathOK, hasFragment := "unavailable", "unavailable", false, false
		if parsed, parseErr := url.Parse(result.URL); parseErr == nil {
			if diagnosticHostPattern.MatchString(parsed.Hostname()) {
				host = parsed.Hostname()
			}
			if parsed.Scheme == "https" || parsed.Scheme == "http" {
				scheme = parsed.Scheme
			}
			pathOK = strings.HasPrefix(parsed.Path, "/kyc/")
			hasFragment = parsed.Fragment != ""
		}
		log.Printf("[KYC] Hosted URL rejected: attempt=%s provider_id=%s scheme=%s host=%s kyc_path=%t fragment_present=%t", attempt.ID, providerID, scheme, host, pathOK, hasFragment)
		return fail()
	}

	ciphertext, err := s.encryptor.Encrypt([]byte(result.URL), linkContext(userID, attempt.ID))
	if err != nil {
		logCreationError(attempt.ID, "Hosted URL encryption failed", err)
		return fail()
	}

	// Persist the original link even if the browser disconnected.
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	err = s.saveCreatedSession(saveCtx, userID, attempt.ID, providerID.String(), ciphertext, expiry)
	if err != nil {
		logCreationError(attempt.ID, "Failed to persist provider session", err)
		return fail()
	}
	log.Printf("[KYC] Hosted verification session created: attempt=%s provider_id=%s", attempt.ID, providerID)
	return &HostedSession{
		AttemptID: attempt.ID, IdentityType: attempt.Type, Status: "pending",
		VerificationURL: result.URL, ExpiresAt: expiry, Resumed: false,
	}, nil
}

// Roll back with a bounded context even after the caller disconnects.
func rollbackKYCTx(tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = tx.Rollback(ctx)
}

// reserveAttempt atomically reserves an attempt in PostgreSQL.
//
// The database transaction is committed before the
// external provider request is made.
func (s *SessionService) reserveAttempt(
	ctx context.Context,
	userID uuid.UUID,
	selectedType string,
) (*reservation, error) {

	opts := pgx.TxOptions{}
	// The quota read after the advisory lock must see committed reservations.
	if s.hostedAssessment {
		opts.IsoLevel = pgx.ReadCommitted
	}
	tx, err := s.pool.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	defer rollbackKYCTx(tx)

	var countryCode *string
	var phoneNumber *string

	// Lock the user row so concurrent KYC start requests
	// for the same user are serialized.
	err = tx.QueryRow(ctx, `
		SELECT
			p.country_code::TEXT,
			p.phone_number
		FROM users AS u
		LEFT JOIN user_profiles AS p
			ON p.user_id = u.id
		WHERE u.id = $1
		  AND u.account_status = 'active'
		  AND u.email_verified_at IS NOT NULL
		FOR UPDATE OF u
	`,
		userID,
	).Scan(
		&countryCode,
		&phoneNumber,
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUserUnavailable
	}

	if err != nil {
		return nil, err
	}

	if countryCode == nil || phoneNumber == nil {
		return nil, ErrProfileIncomplete
	}

	normalizedCountry, _, err := users.ValidateProfile(
		*countryCode,
		*phoneNumber,
	)

	if err != nil {
		return nil, ErrProfileIncomplete
	}

	identityType, err := ValidateIdentityType(
		normalizedCountry,
		selectedType,
	)

	if err != nil {
		return nil, err
	}

	// Create the user's current KYC case if it does not exist.
	_, err = tx.Exec(ctx, `
		INSERT INTO kyc_cases (
			user_id,
			country_code
		)
		VALUES ($1, $2)
		ON CONFLICT (user_id) DO NOTHING
	`,
		userID,
		normalizedCountry,
	)

	if err != nil {
		return nil, err
	}

	var caseStatus Status
	var currentAttemptID *string
	var currentProviderReference *string

	err = tx.QueryRow(ctx, `
		SELECT
			status,
			current_attempt_id::TEXT,
			provider_reference
		FROM kyc_cases
		WHERE user_id = $1
		FOR UPDATE
	`,
		userID,
	).Scan(
		&caseStatus,
		&currentAttemptID,
		&currentProviderReference,
	)

	if err != nil {
		return nil, err
	}

	if caseStatus == StatusApproved {
		return nil, ErrVerificationAlreadyApproved
	}

	// Check for an existing active verification attempt.
	var existingID uuid.UUID
	var existingType IdentityType
	var existingStatus string
	var existingCountry string
	var existingProvider string
	var existingEnvironment string
	var existingProviderID *string
	var encryptedURL []byte
	var existingExpiry *time.Time

	err = tx.QueryRow(ctx, `
		SELECT
			id,
			identity_type,
			status,
			country_code::TEXT,
			provider,
			environment,
			provider_request_id,
			hosted_url_ciphertext,
			expires_at
		FROM kyc_attempts
		WHERE user_id = $1
		  AND status IN (
			'creating',
			'creation_unknown',
			'pending'
		  )
		FOR UPDATE
	`,
		userID,
	).Scan(
		&existingID,
		&existingType,
		&existingStatus,
		&existingCountry,
		&existingProvider,
		&existingEnvironment,
		&existingProviderID,
		&encryptedURL,
		&existingExpiry,
	)

	if err == nil {

		if caseStatus != StatusInProgress || currentAttemptID == nil ||
			*currentAttemptID != existingID.String() ||
			existingCountry != normalizedCountry ||
			existingProvider != "bytid" ||
			existingEnvironment != "test" {

			return nil, ErrReconciliationRequired
		}

		if existingStatus == "creating" ||
			existingStatus == "creation_unknown" {

			return nil, ErrReconciliationRequired
		}

		if existingType != identityType {
			return nil, ErrActiveAttempt
		}

		if existingExpiry == nil ||
			!existingExpiry.After(time.Now()) ||
			len(encryptedURL) == 0 {

			return nil, ErrReconciliationRequired
		}

		plaintext, err := s.encryptor.Decrypt(
			encryptedURL,
			linkContext(userID, existingID),
		)

		if err != nil {
			return nil, ErrReconciliationRequired
		}

		if existingProviderID == nil || currentProviderReference == nil || *existingProviderID != *currentProviderReference {
			return nil, ErrReconciliationRequired
		}
		providerID, parseErr := uuid.Parse(*existingProviderID)
		if parseErr != nil || !hostedURLMatchesProvider(string(plaintext), providerID) {
			return nil, ErrReconciliationRequired
		}

		if err := tx.Commit(ctx); err != nil {
			return nil, err
		}

		return &reservation{
			Existing: &HostedSession{
				AttemptID:       existingID,
				IdentityType:    existingType,
				Status:          existingStatus,
				VerificationURL: string(plaintext),
				ExpiresAt:       *existingExpiry,
				Resumed:         true,
			},
		}, nil
	}

	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	// Only eligible case states can initiate a new attempt.
	switch caseStatus {

	case StatusNotStarted,
		StatusRejected,
		StatusActionRequired,
		StatusReverificationRequired:

		// A new attempt is permitted.

	default:
		return nil, ErrReconciliationRequired
	}

	// Limit NEW provider sessions, not resuming a previously issued link.
	// The transaction-scoped advisory lock serializes quota reservation across instances.
	if s.hostedAssessment {
		if err := reserveHostedAttemptBudget(ctx, tx, userID); err != nil {
			return nil, err
		}
	}
	attemptID := uuid.New()

	reference := "paysplit-kyc-" + attemptID.String()

	_, err = tx.Exec(ctx, `
		INSERT INTO kyc_attempts (
			id,
			user_id,
			country_code,
			identity_type,
			provider,
			environment,
			reference,
			status
		)
		VALUES (
			$1, $2, $3, $4,
			'bytid', 'test', $5, 'creating'
		)
	`,
		attemptID,
		userID,
		normalizedCountry,
		string(identityType),
		reference,
	)

	if err != nil {
		return nil, err
	}

	// Update the current KYC case to reference the new attempt.
	_, err = tx.Exec(ctx, `
		UPDATE kyc_cases
		SET
			country_code = $2,
			identity_type = $3,
			provider = 'bytid',
			provider_reference = NULL,
			masked_identifier = NULL,
			status = 'in_progress',
			liveness_status = 'not_started',
			current_attempt_id = $4,
			submitted_at = NULL,
			reviewed_at = NULL,
			updated_at = NOW()
		WHERE user_id = $1
	`,
		userID,
		normalizedCountry,
		string(identityType),
		attemptID,
	)

	if err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	return &reservation{
		ID:        attemptID,
		Reference: reference,
		Type:      identityType,
	}, nil
}

// saveCreatedSession atomically saves the provider session
// and updates the current KYC case.
func (s *SessionService) saveCreatedSession(
	ctx context.Context,
	userID uuid.UUID,
	attemptID uuid.UUID,
	providerID string,
	ciphertext []byte,
	expiresAt time.Time,
) error {

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer rollbackKYCTx(tx)

	// Confirm that the attempt is still the user's current case.
	tag, err := tx.Exec(ctx, `
		UPDATE kyc_cases
		SET
			provider_reference = $3,
			liveness_status = 'pending',
			submitted_at = NOW(),
			updated_at = NOW()
		WHERE user_id = $1
		  AND current_attempt_id = $2
		  AND status = 'in_progress'
	`,
		userID,
		attemptID,
		providerID,
	)

	if err != nil {
		return err
	}

	if tag.RowsAffected() != 1 {
		return ErrReconciliationRequired
	}

	tag, err = tx.Exec(ctx, `
		UPDATE kyc_attempts
		SET
			provider_request_id = $3,
			provider_status = 'pending',
			status = 'pending',
			liveness_status = 'pending',
			hosted_url_ciphertext = $4,
			expires_at = $5,
			last_checked_at = NOW(),
			updated_at = NOW()
		WHERE user_id = $1
		  AND id = $2
		  AND status = 'creating'
		  AND provider = 'bytid'
		  AND environment = 'test'
		  AND (provider_request_id IS NULL OR provider_request_id = $3)
	`,
		userID,
		attemptID,
		providerID,
		ciphertext,
		expiresAt,
	)

	if err != nil {
		return err
	}

	if tag.RowsAffected() != 1 {
		return ErrReconciliationRequired
	}

	return tx.Commit(ctx)
}

// markCreationUnknown is used when no trustworthy provider ID is available.
func (s *SessionService) markCreationUnknown(ctx context.Context, userID, attemptID uuid.UUID) {
	s.recordCreationUnknown(ctx, userID, attemptID, "", nil)
}

// Keep correlation metadata when known, without approving KYC or releasing the
// active-attempt lock. A completed save is never overwritten after an uncertain commit.
func (s *SessionService) recordCreationUnknown(ctx context.Context, userID, attemptID uuid.UUID, providerID string, expiresAt *time.Time) {
	updateCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	tag, err := s.pool.Exec(updateCtx, `
        UPDATE kyc_attempts
        SET status = 'creation_unknown',
            provider_request_id = COALESCE(provider_request_id, NULLIF($3::text, '')),
            provider_status = CASE WHEN $3::text <> '' THEN 'pending' ELSE provider_status END,
            expires_at = COALESCE(expires_at, $4::timestamptz),
            updated_at = NOW()
        WHERE user_id = $1 AND id = $2 AND status = 'creating'
          AND provider = 'bytid' AND environment = 'test'
          AND ($3::text = '' OR provider_request_id IS NULL OR provider_request_id = $3::text)
    `, userID, attemptID, providerID, expiresAt)
	if err != nil {
		logCreationError(attemptID, "Failed to record uncertain creation", err)
		return
	}
	if tag.RowsAffected() == 0 {
		log.Printf("[KYC] Uncertain creation update skipped; attempt no longer creating: attempt=%s", attemptID)
		return
	}
	log.Printf("[KYC] Attempt requires reconciliation: attempt=%s provider_id_known=%t", attemptID, providerID != "")
}
