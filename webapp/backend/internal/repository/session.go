package repository

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
)

type SessionRepository struct {
	db    DBTX
	cache sync.Map // key:sessionID -> *sessionCacheEntry
}

type sessionCacheEntry struct {
	userID int
	expiry time.Time
}

func NewSessionRepository(db DBTX) *SessionRepository {
	return &SessionRepository{db: db}
}

// セッションを作成し、セッションIDと有効期限を返す
func (r *SessionRepository) Create(ctx context.Context, userBusinessID int, duration time.Duration) (string, time.Time, error) {
	sessionUUID, err := uuid.NewRandom()
	if err != nil {
		return "", time.Time{}, err
	}
	expiresAt := time.Now().Add(duration)
	sessionIDStr := sessionUUID.String()

	query := "INSERT INTO user_sessions (session_uuid, user_id, expires_at) VALUES (?, ?, ?)"
	_, err = r.db.ExecContext(ctx, query, sessionIDStr, userBusinessID, expiresAt)
	if err != nil {
		return "", time.Time{}, err
	}
	return sessionIDStr, expiresAt, nil
}

// セッションIDからユーザーIDを取得（キャッシュ付き）
func (r *SessionRepository) FindUserBySessionID(ctx context.Context, sessionID string) (int, error) {
	// キャッシュチェック
	if v, ok := r.cache.Load(sessionID); ok {
		ce := v.(*sessionCacheEntry)
		if time.Now().Before(ce.expiry) {
			return ce.userID, nil
		}
		// 期限切れキャッシュ削除
		r.cache.Delete(sessionID)
	}

	var userID int
	query := `
		SELECT 
			u.user_id
		FROM users u
		JOIN user_sessions s ON u.user_id = s.user_id
		WHERE s.session_uuid = ? AND s.expires_at > ?`
	now := time.Now()
	err := r.db.GetContext(ctx, &userID, query, sessionID, now)
	if err != nil {
		return 0, err
	}

	// キャッシュ保存（有効期限は 30 秒に設定し認証負荷軽減）
	r.cache.Store(sessionID, &sessionCacheEntry{
		userID: userID,
		expiry: now.Add(30 * time.Second),
	})

	return userID, nil
}
