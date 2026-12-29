// Package store persists accounts, browser sessions and live shares in SQLite.
package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"

	"tgtweaks/internal/domain"
)

var ErrNotFound = errors.New("not found")

const schema = `
CREATE TABLE IF NOT EXISTS accounts (
	id         INTEGER PRIMARY KEY, -- Telegram user id
	name       TEXT NOT NULL,
	username   TEXT NOT NULL,
	avatar     BLOB,
	session    BLOB NOT NULL,       -- AES-256-GCM
	created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS web_sessions (
	token_hash BLOB PRIMARY KEY,
	account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	expires_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS shares (
	id          TEXT PRIMARY KEY,
	account_id  INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	peer_kind   TEXT NOT NULL,
	peer_id     INTEGER NOT NULL,
	access_hash INTEGER NOT NULL,
	is_self     INTEGER NOT NULL,
	chat_title  TEXT NOT NULL,
	message_id  INTEGER NOT NULL,
	lat         REAL NOT NULL,
	lng         REAL NOT NULL,
	started_at  INTEGER NOT NULL,
	updated_at  INTEGER NOT NULL,
	expires_at  INTEGER NOT NULL,
	ended       INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS birthdays ( -- cache; month 0 means "none or hidden"
	account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
	user_id    INTEGER NOT NULL,
	day        INTEGER NOT NULL,
	month      INTEGER NOT NULL,
	year       INTEGER NOT NULL,
	checked_at INTEGER NOT NULL,
	PRIMARY KEY (account_id, user_id)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS shares_active ON shares(account_id) WHERE ended = 0;
`

type Store struct {
	db   *sql.DB
	aead cipher.AEAD
}

func Open(path string, secret []byte) (*Store, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, err
		}
		// Create the file ourselves so that it is never world-readable.
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			return nil, err
		}
		f.Close()
	}
	block, err := aes.NewCipher(secret)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path+"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite has one writer; also keeps :memory: a single database
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return &Store{db: db, aead: aead}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// ---- accounts ----

func (s *Store) SaveAccount(ctx context.Context, p domain.Profile, session []byte) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO accounts(id,name,username,avatar,session,created_at) VALUES(?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, username=excluded.username, avatar=excluded.avatar, session=excluded.session`,
		p.UserID, p.Name, p.Username, p.Avatar, s.seal(p.UserID, session), time.Now().Unix())
	return err
}

func (s *Store) Profile(ctx context.Context, id int64) (p domain.Profile, err error) {
	p.UserID = id
	err = s.db.QueryRowContext(ctx, `SELECT name,username,avatar FROM accounts WHERE id=?`, id).Scan(&p.Name, &p.Username, &p.Avatar)
	return p, notFound(err)
}

func (s *Store) TelegramSession(ctx context.Context, id int64) ([]byte, error) {
	var sealed []byte
	if err := s.db.QueryRowContext(ctx, `SELECT session FROM accounts WHERE id=?`, id).Scan(&sealed); err != nil {
		return nil, notFound(err)
	}
	return s.open(id, sealed)
}

func (s *Store) UpdateTelegramSession(ctx context.Context, id int64, session []byte) error {
	_, err := s.db.ExecContext(ctx, `UPDATE accounts SET session=? WHERE id=?`, s.seal(id, session), id)
	return err
}

// DeleteAccount also removes browser sessions and shares (cascade).
func (s *Store) DeleteAccount(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM accounts WHERE id=?`, id)
	return err
}

// ---- browser sessions ----

// CreateWebSession returns a random token; only its hash is stored.
func (s *Store) CreateWebSession(ctx context.Context, accountID int64, ttl time.Duration) (string, error) {
	token := rand.Text() + rand.Text()
	h := sha256.Sum256([]byte(token))
	now := time.Now()
	if _, err := s.db.ExecContext(ctx, `DELETE FROM web_sessions WHERE expires_at<?`, now.Unix()); err != nil {
		return "", err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO web_sessions VALUES(?,?,?)`, h[:], accountID, now.Add(ttl).Unix())
	return token, err
}

func (s *Store) AccountByToken(ctx context.Context, token string) (id int64, err error) {
	h := sha256.Sum256([]byte(token))
	err = s.db.QueryRowContext(ctx, `SELECT account_id FROM web_sessions WHERE token_hash=? AND expires_at>?`, h[:], time.Now().Unix()).Scan(&id)
	return id, notFound(err)
}

// ---- shares ----

const shareCols = `id,account_id,peer_kind,peer_id,access_hash,is_self,chat_title,message_id,lat,lng,started_at,updated_at,expires_at,ended`

func (s *Store) SaveShare(ctx context.Context, x domain.Share) error {
	var exp int64
	if !x.ExpiresAt.IsZero() {
		exp = x.ExpiresAt.Unix()
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO shares(`+shareCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET lat=excluded.lat, lng=excluded.lng, updated_at=excluded.updated_at, ended=excluded.ended`,
		x.ID, x.AccountID, x.Peer.Kind, x.Peer.ID, x.Peer.AccessHash, x.Peer.Self, x.ChatTitle, x.MessageID,
		x.Point.Lat, x.Point.Lng, x.StartedAt.Unix(), x.UpdatedAt.Unix(), exp, x.Ended)
	return err
}

func (s *Store) ActiveShares(ctx context.Context, accountID int64) ([]domain.Share, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+shareCols+` FROM shares
		WHERE account_id=? AND ended=0 AND (expires_at=0 OR expires_at>?) ORDER BY started_at`, accountID, time.Now().Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Share
	for rows.Next() {
		var x domain.Share
		var started, updated, exp int64
		if err := rows.Scan(&x.ID, &x.AccountID, &x.Peer.Kind, &x.Peer.ID, &x.Peer.AccessHash, &x.Peer.Self, &x.ChatTitle,
			&x.MessageID, &x.Point.Lat, &x.Point.Lng, &started, &updated, &exp, &x.Ended); err != nil {
			return nil, err
		}
		x.StartedAt, x.UpdatedAt = time.Unix(started, 0), time.Unix(updated, 0)
		if exp != 0 {
			x.ExpiresAt = time.Unix(exp, 0)
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// ---- birthdays ----

func (s *Store) SaveBirthday(ctx context.Context, accountID, userID int64, b domain.Birthday) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO birthdays VALUES(?,?,?,?,?,?)`, accountID, userID, b.Day, b.Month, b.Year, time.Now().Unix())
	return err
}

// Birthdays returns everyone checked since the given time and drops older records.
func (s *Store) Birthdays(ctx context.Context, accountID int64, since time.Time) (map[int64]domain.Birthday, error) {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM birthdays WHERE account_id=? AND checked_at<?`, accountID, since.Unix()); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT user_id,day,month,year FROM birthdays WHERE account_id=?`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]domain.Birthday{}
	for rows.Next() {
		var id int64
		var b domain.Birthday
		if err := rows.Scan(&id, &b.Day, &b.Month, &b.Year); err != nil {
			return nil, err
		}
		out[id] = b
	}
	return out, rows.Err()
}

// ---- encryption ----

// The account id is authenticated data: a blob can't be moved to another row.
func (s *Store) seal(id int64, plain []byte) []byte {
	nonce := make([]byte, s.aead.NonceSize())
	rand.Read(nonce) // never fails since Go 1.24
	return s.aead.Seal(nonce, nonce, plain, binary.BigEndian.AppendUint64(nil, uint64(id)))
}

func (s *Store) open(id int64, sealed []byte) ([]byte, error) {
	n := s.aead.NonceSize()
	if len(sealed) < n {
		return nil, errors.New("session blob is too short")
	}
	plain, err := s.aead.Open(nil, sealed[:n], sealed[n:], binary.BigEndian.AppendUint64(nil, uint64(id)))
	if err != nil {
		return nil, fmt.Errorf("decrypt session (was APP_SECRET changed?): %w", err)
	}
	return plain, nil
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
