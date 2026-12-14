//go:build integration

package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/database/migrate"
	"github.com/shihao101/guiche/internal/identity"
	"github.com/shihao101/guiche/migrations"
)

func TestPostgres18AuthenticationBootstrapAndIPRateLimit(t *testing.T) {
	databaseURL := os.Getenv("GQ_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("GQ_TEST_DATABASE_URL is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	adminPool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("connect to PostgreSQL test service: %v", err)
	}
	defer adminPool.Close()

	schema := fmt.Sprintf("gq_auth_test_%d", time.Now().UnixNano())
	quotedSchema := pgx.Identifier{schema}.Sanitize()
	if _, err := adminPool.Exec(ctx, "CREATE SCHEMA "+quotedSchema); err != nil {
		t.Fatalf("create isolated test schema: %v", err)
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = adminPool.Exec(cleanupCtx, "DROP SCHEMA "+quotedSchema+" CASCADE")
	}()

	poolConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		t.Fatalf("parse PostgreSQL test URL: %v", err)
	}
	poolConfig.ConnConfig.RuntimeParams["search_path"] = schema
	poolConfig.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		t.Fatalf("create isolated PostgreSQL pool: %v", err)
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping isolated PostgreSQL pool: %v", err)
	}
	if err := migrate.Run(ctx, pool, migrations.Files); err != nil {
		t.Fatalf("run PostgreSQL 18 migrations: %v", err)
	}

	repository, err := NewPostgresRepository(pool)
	if err != nil {
		t.Fatal(err)
	}

	captchaID, err := identity.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	captchaAnswerHash := bytes.Repeat([]byte{0x31}, 32)
	captchaBindingHash := bytes.Repeat([]byte{0x42}, 32)
	captchaImage := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}
	if err := repository.CreateCaptchaChallenge(
		ctx, captchaID, captchaAnswerHash, captchaBindingHash, captchaImage,
		"198.51.100.78", 2*time.Minute, 5,
	); err != nil {
		t.Fatalf("persist CAPTCHA challenge: %v", err)
	}
	storedImage, err := repository.GetCaptchaImage(ctx, captchaID, captchaBindingHash)
	if err != nil || !bytes.Equal(storedImage, captchaImage) {
		t.Fatalf("load pending CAPTCHA image: equal=%v error=%v", bytes.Equal(storedImage, captchaImage), err)
	}
	validCaptcha, err := repository.ConsumeCaptchaChallenge(ctx, captchaID, captchaAnswerHash, captchaBindingHash)
	if err != nil || !validCaptcha {
		t.Fatalf("consume valid CAPTCHA challenge: valid=%v error=%v", validCaptcha, err)
	}
	expiredImage, err := repository.GetCaptchaImage(ctx, captchaID, captchaBindingHash)
	if err != nil || expiredImage != nil {
		t.Fatalf("consumed CAPTCHA image must not be retrievable: image_bytes=%d error=%v", len(expiredImage), err)
	}

	for attempt := 0; attempt < int(captchaIPThreshold)-1; attempt++ {
		challengeID, err := identity.NewUUID()
		if err != nil {
			t.Fatal(err)
		}
		if err := repository.CreateCaptchaChallenge(
			ctx, challengeID, captchaAnswerHash, captchaBindingHash, captchaImage,
			"198.51.100.79", 2*time.Minute, 5,
		); err != nil {
			t.Fatalf("create CAPTCHA challenge %d in IP rate-limit window: %v", attempt+1, err)
		}
	}
	limitedChallengeID, err := identity.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.CreateCaptchaChallenge(
		ctx, limitedChallengeID, captchaAnswerHash, captchaBindingHash, captchaImage,
		"198.51.100.79", 2*time.Minute, 5,
	); err != ErrCaptchaRateLimited {
		t.Fatalf("CAPTCHA request beyond per-IP threshold error = %v, want ErrCaptchaRateLimited", err)
	}

	created, err := BootstrapFirstAdministrator(ctx, repository, " RootAdmin ", "password-123")
	if err != nil {
		t.Fatalf("bootstrap first administrator: %v", err)
	}
	if created.User.Username != "rootadmin" || created.WorkspaceID == "" {
		t.Fatalf("unexpected bootstrap result: %+v", created)
	}
	if _, err := BootstrapFirstAdministrator(ctx, repository, "another-admin", "password-456"); err != ErrBootstrapAlreadyInitialized {
		t.Fatalf("second bootstrap error = %v, want ErrBootstrapAlreadyInitialized", err)
	}

	const clientIP = "198.51.100.77"
	probeFingerprint := sha256.Sum256([]byte("ip-rate-limit-probe-user"))
	for attempt := 1; attempt <= int(ipFailureThreshold); attempt++ {
		usernameFingerprint := sha256.Sum256([]byte(fmt.Sprintf("ip-rate-limit-user-%d", attempt)))
		attemptID, err := identity.NewUUID()
		if err != nil {
			t.Fatal(err)
		}
		if err := repository.RecordLoginAttempt(
			ctx,
			attemptID,
			usernameFingerprint[:],
			clientIP,
			LoginCaptchaFailure,
			"ip-rate-limit-integration",
		); err != nil {
			t.Fatalf("record IP login attempt %d: %v", attempt, err)
		}
		if attempt == int(ipFailureThreshold)-1 {
			limited, err := repository.IsLoginRateLimited(ctx, probeFingerprint[:], clientIP)
			if err != nil {
				t.Fatalf("check IP rate limit below threshold: %v", err)
			}
			if limited {
				t.Fatal("IP was rate limited before reaching the threshold")
			}
		}
	}

	limited, err := repository.IsLoginRateLimited(ctx, probeFingerprint[:], clientIP)
	if err != nil {
		t.Fatalf("check IP rate limit at threshold: %v", err)
	}
	if !limited {
		t.Fatal("IP should be rate limited after reaching the failure threshold")
	}
}
