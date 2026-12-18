package store

import (
	"context"

	"github.com/google/uuid"
)

// AdminUser, admin_users tablosundaki işletme hesabıdır.
type AdminUser struct {
	ID           uuid.UUID
	OperatorID   uuid.UUID
	Username     string
	PasswordHash string
}

// AdminUserByUsername, kullanıcı adıyla hesabı arar. Hesap yoksa found=false döner.
func (s *Store) AdminUserByUsername(ctx context.Context, username string) (u AdminUser, found bool, err error) {
	if username == "" || len(username) > 64 {
		return u, false, nil
	}
	err = s.pool.QueryRow(ctx, `SELECT id, operator_id, username, password_hash
		FROM admin_users WHERE username = $1`, username).Scan(&u.ID, &u.OperatorID, &u.Username, &u.PasswordHash)
	if isNoRows(err) {
		return u, false, nil
	}
	return u, err == nil, err
}
