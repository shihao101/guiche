package auth

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/identity"
)

const (
	usernameFailureThreshold = int64(5)
	ipFailureThreshold       = int64(30)
	captchaIPThreshold       = int64(30)
	rateLimitWindow          = 10 * time.Minute
	initialOwnerLockKey      = int64(0x4755494348454F57)
)

var (
	ErrUserNotFound                = errors.New("user not found")
	ErrBootstrapAlreadyInitialized = errors.New("initial platform owner is already configured")
)

type PostgresRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresRepository(pool *pgxpool.Pool) (*PostgresRepository, error) {
	if pool == nil {
		return nil, errors.New("authentication database pool is required")
	}
	return &PostgresRepository{pool: pool}, nil
}

func (r *PostgresRepository) CreateCaptchaChallenge(
	ctx context.Context,
	id string,
	answerHash []byte,
	clientBindingHash []byte,
	imagePNG []byte,
	ipAddress string,
	ttl time.Duration,
	maxAttempts int,
) error {
	if id == "" || len(answerHash) != 32 || len(clientBindingHash) != 32 || len(imagePNG) == 0 || len(imagePNG) > 65536 {
		return errors.New("invalid CAPTCHA challenge persistence input")
	}
	if ttl <= 0 || maxAttempts < 1 || maxAttempts > 10 {
		return errors.New("invalid CAPTCHA expiry or attempt limit")
	}
	if net.ParseIP(ipAddress) == nil {
		return errors.New("valid CAPTCHA client IP address is required")
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin CAPTCHA challenge transaction: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(context.Background())
		}
	}()

	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 4815162342))", "guiche-captcha:"+ipAddress); err != nil {
		return fmt.Errorf("lock CAPTCHA rate-limit bucket: %w", err)
	}
	var recentCount int64
	if err := tx.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM auth_captcha_challenges
		WHERE ip_address = $1
		  AND created_at >= NOW() - ($2 * INTERVAL '1 second')
	`, ipAddress, int64(rateLimitWindow.Seconds())).Scan(&recentCount); err != nil {
		return fmt.Errorf("count recent CAPTCHA requests: %w", err)
	}
	if recentCount >= captchaIPThreshold {
		return ErrCaptchaRateLimited
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO auth_captcha_challenges (
			id, answer_hash, client_binding_hash, image_png, ip_address,
			expires_at, max_attempts
		)
		VALUES ($1, $2, $3, $4, $5, NOW() + ($6 * INTERVAL '1 second'), $7)
	`, id, answerHash, clientBindingHash, imagePNG, ipAddress, int64(ttl.Seconds()), maxAttempts)
	if err != nil {
		return fmt.Errorf("create CAPTCHA challenge: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit CAPTCHA challenge: %w", err)
	}
	committed = true
	return nil
}

// GetCaptchaImage exposes only a pending, unexpired challenge image.
func (r *PostgresRepository) GetCaptchaImage(ctx context.Context, id string, clientBindingHash []byte) ([]byte, error) {
	if id == "" || len(clientBindingHash) != 32 {
		return nil, errors.New("CAPTCHA challenge ID is required")
	}
	var imagePNG []byte
	err := r.pool.QueryRow(ctx, `
		SELECT image_png
		FROM auth_captcha_challenges
		WHERE id = $1
		  AND client_binding_hash = $2
		  AND consumed_at IS NULL
		  AND attempts < max_attempts
		  AND expires_at > NOW()
	`, id, clientBindingHash).Scan(&imagePNG)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load CAPTCHA image: %w", err)
	}
	if len(imagePNG) == 0 {
		return nil, nil
	}
	return imagePNG, nil
}

// ConsumeCaptchaChallenge serializes concurrent attempts with SELECT FOR UPDATE.
// A valid challenge is consumed in the same transaction that verifies it.
func (r *PostgresRepository) ConsumeCaptchaChallenge(
	ctx context.Context,
	id string,
	answerHash []byte,
	clientBindingHash []byte,
) (bool, error) {
	if id == "" || len(answerHash) != 32 || len(clientBindingHash) != 32 {
		return false, errors.New("invalid CAPTCHA verification input")
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin CAPTCHA verification: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(context.Background())
		}
	}()

	var storedAnswerHash, storedBindingHash []byte
	var expiresAt time.Time
	var consumedAt *time.Time
	var attempts, maxAttempts int
	err = tx.QueryRow(ctx, `
		SELECT answer_hash, client_binding_hash, expires_at,
		       consumed_at, attempts, max_attempts
		FROM auth_captcha_challenges
		WHERE id = $1
		FOR UPDATE
	`, id).Scan(
		&storedAnswerHash,
		&storedBindingHash,
		&expiresAt,
		&consumedAt,
		&attempts,
		&maxAttempts,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil {
			return false, fmt.Errorf("rollback unknown CAPTCHA challenge: %w", rollbackErr)
		}
		committed = true
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load CAPTCHA challenge: %w", err)
	}

	now := time.Now().UTC()
	if consumedAt != nil || attempts >= maxAttempts {
		if err := tx.Commit(ctx); err != nil {
			return false, fmt.Errorf("finish consumed CAPTCHA verification: %w", err)
		}
		committed = true
		return false, nil
	}

	nextAttempts := attempts + 1
	valid := now.Before(expiresAt) &&
		ConstantTimeDigestEqual(storedBindingHash, clientBindingHash) &&
		ConstantTimeDigestEqual(storedAnswerHash, answerHash)

	var consumeAt any
	if valid || nextAttempts >= maxAttempts || !now.Before(expiresAt) {
		consumeAt = now
	}
	if _, err := tx.Exec(ctx, `
		UPDATE auth_captcha_challenges
		SET attempts = $2,
		    consumed_at = COALESCE(consumed_at, $3)
		WHERE id = $1
	`, id, nextAttempts, consumeAt); err != nil {
		return false, fmt.Errorf("update CAPTCHA attempt: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit CAPTCHA verification: %w", err)
	}
	committed = true
	return valid, nil
}

func (r *PostgresRepository) FindUserByUsername(
	ctx context.Context,
	normalizedUsername string,
) (User, error) {
	var user User
	err := r.pool.QueryRow(ctx, `
		SELECT id::text, username, password_hash, status
		FROM user_accounts
		WHERE username = $1
	`, normalizedUsername).Scan(&user.ID, &user.Username, &user.PasswordHash, &user.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrUserNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("find user account: %w", err)
	}
	return user, nil
}

func (r *PostgresRepository) IsLoginRateLimited(
	ctx context.Context,
	usernameFingerprint []byte,
	ipAddress string,
) (bool, error) {
	if len(usernameFingerprint) != 32 {
		return false, errors.New("invalid username fingerprint")
	}
	var usernameFailures int64
	err := r.pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM auth_login_attempts
		WHERE username_fingerprint = $1
		  AND outcome <> 'SUCCESS'
		  AND attempted_at >= NOW() - ($2 * INTERVAL '1 second')
	`, usernameFingerprint, int64(rateLimitWindow.Seconds())).Scan(&usernameFailures)
	if err != nil {
		return false, fmt.Errorf("count username login failures: %w", err)
	}
	if usernameFailures >= usernameFailureThreshold {
		return true, nil
	}
	if ipAddress == "" {
		return false, nil
	}
	if net.ParseIP(ipAddress) == nil {
		return false, errors.New("invalid login client IP address")
	}

	var ipFailures int64
	err = r.pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM auth_login_attempts
		WHERE ip_address = $1
		  AND outcome <> 'SUCCESS'
		  AND attempted_at >= NOW() - ($2 * INTERVAL '1 second')
	`, ipAddress, int64(rateLimitWindow.Seconds())).Scan(&ipFailures)
	if err != nil {
		return false, fmt.Errorf("count IP login failures: %w", err)
	}
	return ipFailures >= ipFailureThreshold, nil
}

func (r *PostgresRepository) RecordLoginAttempt(
	ctx context.Context,
	id string,
	usernameFingerprint []byte,
	ipAddress string,
	outcome LoginOutcome,
	requestID string,
) error {
	if id == "" || len(usernameFingerprint) != 32 {
		return errors.New("invalid login attempt record")
	}
	switch outcome {
	case LoginPasswordFailure, LoginCaptchaFailure, LoginRateLimited, LoginAccountDisabled, LoginSuccess:
	default:
		return errors.New("unsupported login outcome")
	}

	var ipValue any
	if ipAddress != "" {
		if net.ParseIP(ipAddress) == nil {
			return errors.New("invalid login client IP address")
		}
		ipValue = ipAddress
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO auth_login_attempts (
			id, username_fingerprint, ip_address, outcome, request_id
		) VALUES ($1, $2, $3, $4, NULLIF($5, ''))
	`, id, usernameFingerprint, ipValue, string(outcome), requestID)
	if err != nil {
		return fmt.Errorf("record login attempt: %w", err)
	}
	return nil
}

func (r *PostgresRepository) CreateSession(
	ctx context.Context,
	id string,
	userID string,
	tokenHash []byte,
	csrfTokenHash []byte,
	ipAddress string,
	userAgent string,
	expiresAt time.Time,
) error {
	if id == "" || userID == "" || len(tokenHash) != 32 || len(csrfTokenHash) != 32 {
		return errors.New("invalid session creation input")
	}
	if !expiresAt.After(time.Now()) {
		return errors.New("session expiry must be in the future")
	}
	var ipValue any
	if ipAddress != "" {
		if net.ParseIP(ipAddress) == nil {
			return errors.New("invalid session IP address")
		}
		ipValue = ipAddress
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO auth_sessions (
			id, user_id, token_hash, csrf_token_hash,
			ip_address, user_agent, expires_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, id, userID, tokenHash, csrfTokenHash, ipValue, userAgent, expiresAt)
	if err != nil {
		return fmt.Errorf("create authentication session: %w", err)
	}
	return nil
}

func (r *PostgresRepository) FindSessionByTokenHash(
	ctx context.Context,
	tokenHash []byte,
	idleTimeout time.Duration,
) (*SessionRecord, error) {
	if len(tokenHash) != 32 || idleTimeout <= 0 {
		return nil, errors.New("invalid session lookup input")
	}
	var record SessionRecord
	err := r.pool.QueryRow(ctx, `
		SELECT s.id::text, s.user_id::text, u.username, u.status,
		       s.csrf_token_hash, s.expires_at, s.last_seen_at
		FROM auth_sessions s
		JOIN user_accounts u ON u.id = s.user_id
		WHERE s.token_hash = $1
		  AND s.revoked_at IS NULL
		  AND s.expires_at > NOW()
		  AND s.last_seen_at > NOW() - ($2 * INTERVAL '1 second')
		  AND u.status = 'ACTIVE'
	`, tokenHash, int64(idleTimeout.Seconds())).Scan(
		&record.ID,
		&record.UserID,
		&record.Username,
		&record.Status,
		&record.CSRFTokenHash,
		&record.ExpiresAt,
		&record.LastSeenAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find authentication session: %w", err)
	}
	if time.Since(record.LastSeenAt) > time.Minute {
		if _, err := r.pool.Exec(ctx,
			"UPDATE auth_sessions SET last_seen_at = NOW() WHERE id = $1 AND revoked_at IS NULL",
			record.ID,
		); err != nil {
			return nil, fmt.Errorf("touch authentication session: %w", err)
		}
	}
	return &record, nil
}

func (r *PostgresRepository) RevokeSession(ctx context.Context, sessionID string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE auth_sessions
		SET revoked_at = COALESCE(revoked_at, NOW())
		WHERE id = $1
	`, sessionID)
	if err != nil {
		return fmt.Errorf("revoke authentication session: %w", err)
	}
	return nil
}

func (r *PostgresRepository) RevokeUserSessions(ctx context.Context, userID string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE auth_sessions
		SET revoked_at = COALESCE(revoked_at, NOW())
		WHERE user_id = $1 AND revoked_at IS NULL
	`, userID)
	if err != nil {
		return fmt.Errorf("revoke user sessions: %w", err)
	}
	return nil
}

func (r *PostgresRepository) UpdateLastLogin(ctx context.Context, userID string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE user_accounts
		SET last_login_at = NOW(), updated_at = NOW()
		WHERE id = $1 AND status = 'ACTIVE'
	`, userID)
	if err != nil {
		return fmt.Errorf("update last login time: %w", err)
	}
	return nil
}

func (r *PostgresRepository) BootstrapInitialAdmin(
	ctx context.Context,
	input BootstrapInput,
) (BootstrapResult, error) {
	if input.UserID == "" || input.WorkspaceID == "" || input.AuditEventID == "" ||
		input.Username == "" || input.PasswordHash == "" {
		return BootstrapResult{}, errors.New("initial administrator bootstrap input is incomplete")
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return BootstrapResult{}, fmt.Errorf("begin initial administrator transaction: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(context.Background())
		}
	}()

	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", initialOwnerLockKey); err != nil {
		return BootstrapResult{}, fmt.Errorf("lock initial administrator bootstrap: %w", err)
	}
	var accountCount int64
	if err := tx.QueryRow(ctx, "SELECT COUNT(*) FROM user_accounts").Scan(&accountCount); err != nil {
		return BootstrapResult{}, fmt.Errorf("check initial administrator state: %w", err)
	}
	if accountCount != 0 {
		return BootstrapResult{}, ErrBootstrapAlreadyInitialized
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO user_accounts (id, username, password_hash, status, password_changed_at)
		VALUES ($1, $2, $3, 'ACTIVE', NOW())
	`, input.UserID, input.Username, input.PasswordHash)
	if err != nil {
		return BootstrapResult{}, fmt.Errorf("create initial administrator account: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO workspaces (id, name, description, status)
		VALUES ($1, $2, $3, 'ACTIVE')
	`, input.WorkspaceID, "默认工作空间", "鬼車初始化时创建的个人工作空间")
	if err != nil {
		return BootstrapResult{}, fmt.Errorf("create default workspace: %w", err)
	}

	var ownerRoleID, workspaceRoleID string
	if err := tx.QueryRow(ctx,
		"SELECT id::text FROM roles WHERE role_key = 'PLATFORM_OWNER' AND scope = 'PLATFORM' AND status = 'ACTIVE'",
	).Scan(&ownerRoleID); err != nil {
		return BootstrapResult{}, fmt.Errorf("load platform owner role: %w", err)
	}
	if err := tx.QueryRow(ctx,
		"SELECT id::text FROM roles WHERE role_key = 'WORKSPACE_OWNER' AND scope = 'WORKSPACE' AND status = 'ACTIVE'",
	).Scan(&workspaceRoleID); err != nil {
		return BootstrapResult{}, fmt.Errorf("load workspace owner role: %w", err)
	}

	userRoleID, err := identity.NewUUID()
	if err != nil {
		return BootstrapResult{}, err
	}
	workspaceMemberID, err := identity.NewUUID()
	if err != nil {
		return BootstrapResult{}, err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO user_roles (id, user_id, role_id, assigned_by)
		VALUES ($1, $2, $3, $2)
	`, userRoleID, input.UserID, ownerRoleID)
	if err != nil {
		return BootstrapResult{}, fmt.Errorf("assign platform owner role: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO workspace_members (
			id, workspace_id, user_id, role_id, status, added_by
		) VALUES ($1, $2, $3, $4, 'ACTIVE', $3)
	`, workspaceMemberID, input.WorkspaceID, input.UserID, workspaceRoleID)
	if err != nil {
		return BootstrapResult{}, fmt.Errorf("add initial administrator to workspace: %w", err)
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO system_audit_events (
			id, actor_type, actor_id, action, subject_type, subject_id,
			outcome, reason_code, metadata
		) VALUES (
			$1, 'SYSTEM', NULL, 'PLATFORM_OWNER_BOOTSTRAPPED', 'USER', $2,
			'SUCCESS', 'INITIAL_SETUP', '{"workspaceCreated":true}'::jsonb
		)
	`, input.AuditEventID, input.UserID)
	if err != nil {
		return BootstrapResult{}, fmt.Errorf("audit initial administrator bootstrap: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return BootstrapResult{}, fmt.Errorf("commit initial administrator bootstrap: %w", err)
	}
	committed = true

	return BootstrapResult{
		User: User{
			ID:       input.UserID,
			Username: input.Username,
			Status:   "ACTIVE",
		},
		WorkspaceID: input.WorkspaceID,
	}, nil
}

func (r *PostgresRepository) HasPermission(ctx context.Context, userID, permissionKey string) (bool, error) {
	var allowed bool
	err := r.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM user_roles ur
			JOIN roles role ON role.id = ur.role_id
			JOIN role_permissions rp ON rp.role_id = role.id
			JOIN permissions permission ON permission.id = rp.permission_id
		WHERE ur.user_id = $1
		  AND role.scope = 'PLATFORM'
		  AND role.status = 'ACTIVE'
		  AND permission.permission_key = $2
		)
	`, userID, permissionKey).Scan(&allowed)
	if err != nil {
		return false, fmt.Errorf("check platform permission: %w", err)
	}
	return allowed, nil
}
