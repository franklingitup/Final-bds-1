// Command rotate-credential-key transactionally re-encrypts cloud credentials.
package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5"

	provisioning "github.com/bdsplatform/platform/backend/services/provisioning/internal"
)

type rotationResult struct {
	Rotated int
}

func main() {
	var (
		databaseURL  = flag.String("database-url", os.Getenv("DATABASE_URL"), "Postgres connection URL")
		oldKey       = flag.String("old-key", os.Getenv("OLD_CREDENTIAL_ENCRYPTION_KEY"), "current base64 AES-256 key")
		newKey       = flag.String("new-key", os.Getenv("NEW_CREDENTIAL_ENCRYPTION_KEY"), "replacement base64 AES-256 key")
		credentialID = flag.String("credential-id", "", "optional single credential UUID (verification use only)")
	)
	flag.Parse()

	oldKeyBytes, err := decodeKey(*oldKey)
	if err != nil {
		fatalf("old key: %v", err)
	}
	newKeyBytes, err := decodeKey(*newKey)
	if err != nil {
		fatalf("new key: %v", err)
	}
	if *databaseURL == "" {
		fatalf("database URL is required")
	}
	if bytes.Equal(oldKeyBytes, newKeyBytes) {
		fatalf("old and new keys must differ")
	}

	result, err := rotateCredentials(context.Background(), *databaseURL, oldKeyBytes, newKeyBytes, *credentialID)
	if err != nil {
		fatalf("rotation failed; transaction rolled back: %v", err)
	}
	fmt.Printf("rotation complete: %d cloud credential(s) re-encrypted and verified\n", result.Rotated)
}

func decodeKey(encoded string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("must be standard base64: %w", err)
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("must decode to exactly 32 bytes, got %d", len(key))
	}
	return key, nil
}

func rotateCredentials(ctx context.Context, databaseURL string, oldKey, newKey []byte, credentialID string) (rotationResult, error) {
	oldEncryptor, err := provisioning.NewAESEncryptor(oldKey)
	if err != nil {
		return rotationResult{}, err
	}
	newEncryptor, err := provisioning.NewAESEncryptor(newKey)
	if err != nil {
		return rotationResult{}, err
	}

	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return rotationResult{}, fmt.Errorf("connect: %w", err)
	}
	defer conn.Close(ctx)

	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return rotationResult{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx) // no-op after commit

	query := `SELECT id::text, credentials FROM cloud_credentials ORDER BY id FOR UPDATE`
	args := []any{}
	if credentialID != "" {
		query = `SELECT id::text, credentials FROM cloud_credentials WHERE id = $1::uuid FOR UPDATE`
		args = append(args, credentialID)
	}
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return rotationResult{}, fmt.Errorf("lock credentials: %w", err)
	}

	type credential struct {
		id         string
		ciphertext []byte
	}
	var credentials []credential
	for rows.Next() {
		var item credential
		if err := rows.Scan(&item.id, &item.ciphertext); err != nil {
			rows.Close()
			return rotationResult{}, fmt.Errorf("scan credential: %w", err)
		}
		credentials = append(credentials, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return rotationResult{}, fmt.Errorf("read credentials: %w", err)
	}
	rows.Close()
	if credentialID != "" && len(credentials) == 0 {
		return rotationResult{}, errors.New("credential not found")
	}

	for _, item := range credentials {
		plaintext, err := oldEncryptor.Decrypt(item.ciphertext)
		if err != nil {
			return rotationResult{}, fmt.Errorf("decrypt credential %s with old key: %w", item.id, err)
		}
		reEncrypted, err := newEncryptor.Encrypt(plaintext)
		if err != nil {
			return rotationResult{}, fmt.Errorf("encrypt credential %s with new key: %w", item.id, err)
		}
		verified, err := newEncryptor.Decrypt(reEncrypted)
		if err != nil || !bytes.Equal(verified, plaintext) {
			return rotationResult{}, fmt.Errorf("verify credential %s after re-encryption", item.id)
		}
		tag, err := tx.Exec(ctx,
			`UPDATE cloud_credentials SET credentials = $1, updated_at = NOW()
			 WHERE id = $2::uuid AND credentials = $3`,
			reEncrypted, item.id, item.ciphertext,
		)
		if err != nil {
			return rotationResult{}, fmt.Errorf("update credential %s: %w", item.id, err)
		}
		if tag.RowsAffected() != 1 {
			return rotationResult{}, fmt.Errorf("credential %s changed concurrently", item.id)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return rotationResult{}, fmt.Errorf("commit: %w", err)
	}
	return rotationResult{Rotated: len(credentials)}, nil
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
