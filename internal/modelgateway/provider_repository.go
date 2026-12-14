package modelgateway

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

func (r *PostgresRepository) CreateProvider(ctx context.Context, item Provider) error {
	if item.ID == "" || strings.TrimSpace(item.Name) == "" || item.BaseURL == "" {
		return errors.New("provider identity, name and Base URL are required")
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO model_providers (
			id, name, protocol, base_url, auth_mode, credential_ciphertext,
			encryption_key_version, status, configuration_version
		) VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''), $8, 1)
	`, item.ID, item.Name, string(item.Protocol), item.BaseURL, item.AuthMode,
		item.CredentialCiphertext, item.EncryptionKeyVersion, item.Status)
	if err != nil {
		return fmt.Errorf("create model provider: %w", err)
	}
	return nil
}

func (r *PostgresRepository) ListProviders(ctx context.Context) ([]Provider, error) {
	rows, err := r.pool.Query(ctx, providerSelect+` ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("list model providers: %w", err)
	}
	defer rows.Close()
	items := make([]Provider, 0)
	for rows.Next() {
		item, err := scanProvider(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate model providers: %w", err)
	}
	return items, nil
}

func (r *PostgresRepository) GetProvider(ctx context.Context, providerID string) (Provider, error) {
	item, err := scanProvider(r.pool.QueryRow(ctx, providerSelect+` WHERE id = $1`, providerID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Provider{}, ErrProviderNotFound
	}
	if err != nil {
		return Provider{}, fmt.Errorf("get model provider: %w", err)
	}
	return item, nil
}

func (r *PostgresRepository) UpdateProvider(ctx context.Context, item Provider) error {
	command, err := r.pool.Exec(ctx, `
		UPDATE model_providers
		SET name = $2, protocol = $3, base_url = $4, auth_mode = $5,
		    credential_ciphertext = $6, encryption_key_version = $7,
		    configuration_version = configuration_version + 1,
		    last_tested_at = NULL, last_test_status = NULL, updated_at = NOW()
		WHERE id = $1
	`, item.ID, item.Name, string(item.Protocol), item.BaseURL, item.AuthMode,
		item.CredentialCiphertext, item.EncryptionKeyVersion)
	if err != nil {
		return fmt.Errorf("update model provider: %w", err)
	}
	if command.RowsAffected() == 0 {
		return ErrProviderNotFound
	}
	return nil
}

func (r *PostgresRepository) DeleteProvider(ctx context.Context, providerID string) error {
	command, err := r.pool.Exec(ctx, "DELETE FROM model_providers WHERE id = $1", providerID)
	if err != nil {
		return fmt.Errorf("delete model provider: %w", err)
	}
	if command.RowsAffected() == 0 {
		return ErrProviderNotFound
	}
	return nil
}

func (r *PostgresRepository) RecordProviderTest(ctx context.Context, providerID, status string) error {
	command, err := r.pool.Exec(ctx, `
		UPDATE model_providers SET last_tested_at = NOW(), last_test_status = $2,
		status = CASE
			WHEN status = 'DISABLED' THEN 'DISABLED'
			WHEN $2 = 'SUCCESS' THEN 'ACTIVE'
			ELSE 'UNAVAILABLE'
		END,
		updated_at = NOW()
		WHERE id = $1
	`, providerID, status)
	if err != nil {
		return fmt.Errorf("record provider connection test: %w", err)
	}
	if command.RowsAffected() == 0 {
		return ErrProviderNotFound
	}
	return nil
}

const providerSelect = `
	SELECT id::text, name, protocol, base_url, auth_mode, status,
	       credential_ciphertext, COALESCE(encryption_key_version, ''), configuration_version,
	       last_tested_at, COALESCE(last_test_status, ''), created_at, updated_at
	FROM model_providers
`

func scanProvider(row interface{ Scan(...any) error }) (Provider, error) {
	var item Provider
	err := row.Scan(
		&item.ID, &item.Name, &item.Protocol, &item.BaseURL, &item.AuthMode, &item.Status,
		&item.CredentialCiphertext, &item.EncryptionKeyVersion, &item.ConfigurationVersion,
		&item.LastTestedAt, &item.LastTestStatus, &item.CreatedAt, &item.UpdatedAt,
	)
	if err != nil {
		return Provider{}, err
	}
	item.CredentialPresent = len(item.CredentialCiphertext) > 0
	return item, nil
}
