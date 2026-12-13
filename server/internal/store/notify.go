package store

import (
	"context"
	"database/sql"
	"errors"
)

// StaffRecipient — сотрудник, которому бот пишет о новых заявках и об
// ответах клиентов на документы. Привязка идёт по max_user_id: сотрудник
// сам входит в MAX кодом из приложения.
type StaffRecipient struct {
	MaxUserID      int64  `json:"maxUserId"`
	Name           string `json:"name"`
	CreatedAt      string `json:"createdAt"`
	NotifyRequests bool   `json:"notifyRequests"`
	NotifyReplies  bool   `json:"notifyReplies"`
}

func (s *Store) StaffRecipients(ctx context.Context) ([]StaffRecipient, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT max_user_id, name, created_at, notify_requests, notify_replies
		 FROM staff_recipients ORDER BY name, max_user_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]StaffRecipient, 0, 8)
	for rows.Next() {
		var r StaffRecipient
		var req, rep int
		if err := rows.Scan(&r.MaxUserID, &r.Name, &r.CreatedAt, &req, &rep); err != nil {
			return nil, err
		}
		r.NotifyRequests, r.NotifyReplies = req != 0, rep != 0
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) StaffRecipient(ctx context.Context, maxUserID int64) (StaffRecipient, error) {
	var r StaffRecipient
	var req, rep int
	err := s.db.QueryRowContext(ctx,
		`SELECT max_user_id, name, created_at, notify_requests, notify_replies
		 FROM staff_recipients WHERE max_user_id = ?`, maxUserID).
		Scan(&r.MaxUserID, &r.Name, &r.CreatedAt, &req, &rep)
	if errors.Is(err, sql.ErrNoRows) {
		return StaffRecipient{}, ErrNotFound
	}
	if err != nil {
		return StaffRecipient{}, err
	}
	r.NotifyRequests, r.NotifyReplies = req != 0, rep != 0
	return r, nil
}

func (s *Store) CreateStaffRecipient(ctx context.Context, maxUserID int64, name string) (StaffRecipient, error) {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO staff_recipients (max_user_id, name, created_at, notify_requests, notify_replies)
		 VALUES (?, ?, ?, 1, 1)
		 ON CONFLICT(max_user_id) DO UPDATE SET name = excluded.name`,
		maxUserID, name, now())
	if err != nil {
		return StaffRecipient{}, err
	}
	return s.StaffRecipient(ctx, maxUserID)
}

func (s *Store) SetRecipientKinds(ctx context.Context, maxUserID int64, requests, replies bool) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE staff_recipients SET notify_requests = ?, notify_replies = ? WHERE max_user_id = ?`,
		boolInt(requests), boolInt(replies), maxUserID)
	if err != nil {
		return err
	}
	return affected(res)
}

func (s *Store) DeleteStaffRecipient(ctx context.Context, maxUserID int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM staff_recipients WHERE max_user_id = ?`, maxUserID)
	if err != nil {
		return err
	}
	return affected(res)
}
