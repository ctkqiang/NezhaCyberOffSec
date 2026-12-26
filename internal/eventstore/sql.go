package eventstore

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"
)

//go:embed migrations/sqlite/001_events.sql
var sqliteMigration string

//go:embed migrations/postgres/001_events.sql
var postgresMigration string

type sqlStore struct {
	db     *sql.DB
	driver string
}

func OpenSQLite(path string) (Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("SQLite 数据库路径不能为空")
	}
	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		dir := filepath.Dir(path)
		if dir != "." && dir != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("创建 SQLite 数据目录失败：%w", err)
			}
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("打开 SQLite 数据库失败：%w", err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA busy_timeout = 5000"); err != nil {
		db.Close()
		return nil, fmt.Errorf("设置 SQLite busy_timeout 失败：%w", err)
	}
	if _, err := db.Exec("PRAGMA journal_mode = WAL"); err != nil && !strings.Contains(err.Error(), "memory") {
		db.Close()
		return nil, fmt.Errorf("设置 SQLite journal_mode 失败：%w", err)
	}
	store := &sqlStore{db: db, driver: "sqlite"}
	if err := store.migrate(sqliteMigration); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func OpenPostgres(dsn string) (Store, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, errors.New("PostgreSQL 连接串不能为空")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("打开 PostgreSQL 数据库失败：%w", err)
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("连接 PostgreSQL 失败：%w", err)
	}
	store := &sqlStore{db: db, driver: "pgx"}
	if err := store.migrate(postgresMigration); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func (s *sqlStore) migrate(script string) error {
	for _, stmt := range strings.Split(script, ";") {
		trimmed := strings.TrimSpace(stmt)
		if trimmed == "" {
			continue
		}
		if _, err := s.db.Exec(trimmed); err != nil {
			return fmt.Errorf("执行数据库迁移失败：%w", err)
		}
	}
	return nil
}

func (s *sqlStore) rebind(query string) string {
	if s.driver != "pgx" {
		return query
	}
	var b strings.Builder
	idx := 0
	for _, r := range query {
		if r == '?' {
			idx++
			b.WriteString(fmt.Sprintf("$%d", idx))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isUniqueViolation(driver string, err error) bool {
	if driver == "pgx" {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return true
		}
		text := strings.ToLower(err.Error())
		return strings.Contains(text, "duplicate key") || strings.Contains(text, "unique constraint")
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "unique constraint failed") || strings.Contains(text, "constraint failed: unique")
}

func (s *sqlStore) currentVersion(ctx context.Context, streamID string) int64 {
	var current int64
	query := s.rebind("SELECT COALESCE(MAX(version), 0) FROM events WHERE stream_id = ?")
	if err := s.db.QueryRowContext(ctx, query, streamID).Scan(&current); err != nil {
		return -1
	}
	return current
}

func (s *sqlStore) Append(ctx context.Context, streamID string, expectedVersion int64, events []Event) ([]Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateBatch(streamID, expectedVersion, events); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("开启事件写入事务失败：%w", err)
	}
	defer tx.Rollback()
	var current int64
	query := s.rebind("SELECT COALESCE(MAX(version), 0) FROM events WHERE stream_id = ?")
	if err := tx.QueryRowContext(ctx, query, streamID).Scan(&current); err != nil {
		return nil, fmt.Errorf("读取流版本失败：%w", err)
	}
	if current != expectedVersion {
		return nil, &VersionConflictError{StreamID: streamID, Expected: expectedVersion, Actual: current}
	}
	insert := s.rebind("INSERT INTO events (id, stream_id, version, type, payload, recorded_at) VALUES (?, ?, ?, ?, ?, ?)")
	out := make([]Event, 0, len(events))
	for i, ev := range events {
		stored := cloneEvent(ev)
		stored.StreamID = streamID
		stored.Version = expectedVersion + int64(i) + 1
		stored.RecordedAt = stored.RecordedAt.UTC()
		_, err := tx.ExecContext(ctx, insert, stored.ID, stored.StreamID, stored.Version, stored.Type, string(stored.Payload), stored.RecordedAt.Format(time.RFC3339Nano))
		if err != nil {
			_ = tx.Rollback()
			if isUniqueViolation(s.driver, err) {
				actual := s.currentVersion(ctx, streamID)
				return nil, &VersionConflictError{StreamID: streamID, Expected: expectedVersion, Actual: actual}
			}
			return nil, fmt.Errorf("写入事件失败：%w", err)
		}
		out = append(out, stored)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("提交事件写入事务失败：%w", err)
	}
	return out, nil
}

func scanEvents(rows *sql.Rows) ([]Event, error) {
	defer rows.Close()
	out := make([]Event, 0)
	for rows.Next() {
		var ev Event
		var payload string
		var recordedAt string
		if err := rows.Scan(&ev.ID, &ev.StreamID, &ev.Version, &ev.Type, &payload, &recordedAt); err != nil {
			return nil, fmt.Errorf("扫描事件失败：%w", err)
		}
		ev.Payload = json.RawMessage([]byte(payload))
		parsed, err := time.Parse(time.RFC3339Nano, recordedAt)
		if err != nil {
			return nil, fmt.Errorf("解析事件记录时间失败：%w", err)
		}
		ev.RecordedAt = parsed.UTC()
		out = append(out, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历事件失败：%w", err)
	}
	return out, nil
}

func (s *sqlStore) Load(ctx context.Context, streamID string) ([]Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	query := s.rebind("SELECT id, stream_id, version, type, payload, recorded_at FROM events WHERE stream_id = ? ORDER BY version ASC")
	rows, err := s.db.QueryContext(ctx, query, streamID)
	if err != nil {
		return nil, fmt.Errorf("读取事件流失败：%w", err)
	}
	return scanEvents(rows)
}

func (s *sqlStore) LoadAll(ctx context.Context) ([]Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id, stream_id, version, type, payload, recorded_at FROM events ORDER BY seq ASC")
	if err != nil {
		return nil, fmt.Errorf("读取全部事件失败：%w", err)
	}
	return scanEvents(rows)
}

func (s *sqlStore) StreamIDs(ctx context.Context, prefix string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	query := s.rebind("SELECT DISTINCT stream_id FROM events WHERE stream_id LIKE ? ORDER BY stream_id ASC")
	rows, err := s.db.QueryContext(ctx, query, prefix+"%")
	if err != nil {
		return nil, fmt.Errorf("读取事件流列表失败：%w", err)
	}
	defer rows.Close()
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("扫描事件流标识失败：%w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历事件流列表失败：%w", err)
	}
	return ids, nil
}

func (s *sqlStore) Close() error {
	return s.db.Close()
}
