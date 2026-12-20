package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
	_ "modernc.org/sqlite"
)

type Store struct{ db *sql.DB }

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`PRAGMA busy_timeout=5000; CREATE TABLE IF NOT EXISTS sessions (id TEXT PRIMARY KEY, created_at TEXT NOT NULL); CREATE TABLE IF NOT EXISTS messages (id INTEGER PRIMARY KEY AUTOINCREMENT, session_id TEXT NOT NULL REFERENCES sessions(id), data TEXT NOT NULL); CREATE INDEX IF NOT EXISTS messages_session ON messages(session_id,id); CREATE TABLE IF NOT EXISTS memories (id INTEGER PRIMARY KEY AUTOINCREMENT, session_id TEXT NOT NULL REFERENCES sessions(id), content TEXT NOT NULL, model TEXT NOT NULL, embedding TEXT NOT NULL, created_at TEXT NOT NULL);`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db}, nil
}
func (s *Store) Close() error { return s.db.Close() }
func (s *Store) Load(ctx context.Context, id string) ([]domain.Message, error) {
	if id == "" {
		return nil, fmt.Errorf("session ID is required")
	}
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO sessions(id,created_at) VALUES(?,?)`, id, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT data FROM messages WHERE session_id=? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var messages []domain.Message
	for rows.Next() {
		var raw string
		var m domain.Message
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			return nil, err
		}
		messages = append(messages, m)
	}
	return messages, rows.Err()
}
func (s *Store) Append(ctx context.Context, id string, messages []domain.Message) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, m := range messages {
		b, err := json.Marshal(m)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO messages(session_id,data) VALUES(?,?)`, id, string(b)); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s *Store) SaveMemory(ctx context.Context, id, content, model string, vector []float64) error {
	b, err := json.Marshal(vector)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO memories(session_id,content,model,embedding,created_at) VALUES(?,?,?,?,?)`, id, content, model, string(b), time.Now().UTC().Format(time.RFC3339Nano))
	return err
}

func (s *Store) Sessions(ctx context.Context) ([]domain.SessionInfo, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT s.id,s.created_at,COUNT(m.id) FROM sessions s LEFT JOIN messages m ON m.session_id=s.id GROUP BY s.id,s.created_at ORDER BY COALESCE(MAX(m.id),0) DESC,s.created_at DESC,s.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []domain.SessionInfo
	for rows.Next() {
		var item domain.SessionInfo
		if err = rows.Scan(&item.ID, &item.CreatedAt, &item.MessageCount); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}
