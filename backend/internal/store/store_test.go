package store

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"

	"tgtweaks/internal/domain"
)

func TestTelegramSessionIsEncryptedAndBound(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "a.db")
	s, err := Open(path, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	secret := []byte("auth-key-material")
	for _, id := range []int64{1, 2} {
		if err := s.SaveAccount(ctx, domain.Profile{UserID: id}, secret); err != nil {
			t.Fatal(err)
		}
	}
	var raw []byte
	s.db.QueryRow(`SELECT session FROM accounts WHERE id=1`).Scan(&raw)
	if bytes.Contains(raw, secret) {
		t.Fatal("stored in plain text")
	}
	if got, err := s.TelegramSession(ctx, 1); err != nil || !bytes.Equal(got, secret) {
		t.Fatal(got, err)
	}
	s.db.Exec(`UPDATE accounts SET session=? WHERE id=2`, raw)
	if _, err := s.TelegramSession(ctx, 2); err == nil {
		t.Fatal("a session copied to another account must not open")
	}
	s.Close()
	key := make([]byte, 32)
	key[0] = 1
	if s, err = Open(path, key); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.TelegramSession(ctx, 1); err == nil {
		t.Fatal("opened with a wrong key")
	}
}
