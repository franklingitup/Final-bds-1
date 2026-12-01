//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	provisioning "github.com/bdsplatform/platform/backend/services/provisioning/internal"
)

func TestRotateCredentialKeyOnLocalData(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)

	var orgID string
	if err := conn.QueryRow(ctx, `SELECT id::text FROM organizations ORDER BY created_at LIMIT 1`).Scan(&orgID); err != nil {
		t.Fatalf("select local organization: %v", err)
	}

	oldKey := make([]byte, 32)
	newKey := make([]byte, 32)
	if _, err := rand.Read(oldKey); err != nil {
		t.Fatal(err)
	}
	if _, err := rand.Read(newKey); err != nil {
		t.Fatal(err)
	}
	oldEncryptor, _ := provisioning.NewAESEncryptor(oldKey)
	newEncryptor, _ := provisioning.NewAESEncryptor(newKey)
	plaintext := []byte(`{"accessKeyId":"phase5-proof","secretAccessKey":"redacted"}`)
	before, err := oldEncryptor.Encrypt(plaintext)
	if err != nil {
		t.Fatal(err)
	}

	credentialID := uuid.NewString()
	_, err = conn.Exec(ctx, `
		INSERT INTO cloud_credentials (id, org_id, name, provider, credentials)
		VALUES ($1, $2, $3, 'aws', $4)`,
		credentialID, orgID, "phase5-rotation-"+credentialID, before,
	)
	if err != nil {
		t.Fatalf("seed encrypted local credential: %v", err)
	}
	defer conn.Exec(ctx, `DELETE FROM cloud_credentials WHERE id = $1`, credentialID)

	result, err := rotateCredentials(ctx, databaseURL, oldKey, newKey, credentialID)
	if err != nil {
		t.Fatal(err)
	}
	if result.Rotated != 1 {
		t.Fatalf("rotated %d rows, want 1", result.Rotated)
	}

	var after []byte
	if err := conn.QueryRow(ctx, `SELECT credentials FROM cloud_credentials WHERE id = $1`, credentialID).Scan(&after); err != nil {
		t.Fatal(err)
	}
	decrypted, err := newEncryptor.Decrypt(after)
	if err != nil {
		t.Fatalf("new key cannot decrypt rotated credential: %v", err)
	}
	if !bytes.Equal(decrypted, plaintext) {
		t.Fatal("rotated credential plaintext changed")
	}
	if _, err := oldEncryptor.Decrypt(after); err == nil {
		t.Fatal("old key unexpectedly decrypts rotated ciphertext")
	}
	if bytes.Equal(before, after) {
		t.Fatal("ciphertext did not change")
	}

	beforeHash := sha256.Sum256(before)
	afterHash := sha256.Sum256(after)
	plaintextHash := sha256.Sum256(plaintext)
	fmt.Printf("ROTATION_PROOF rows=%d ciphertext_changed=true old_key_after=false new_key_after=true plaintext_sha256=%x before_sha256=%x after_sha256=%x\n",
		result.Rotated, plaintextHash[:8], beforeHash[:8], afterHash[:8])
}
