package store

import (
	"context"
	"database/sql"
	"errors"
)

// CompanyQR — готовая строка платежа (payload) для QR по реквизитам ИП.
// Одна строка на всю базу: QR один.
type CompanyQR struct {
	Payload   string `json:"payload"`
	UpdatedAt string `json:"updatedAt"`
}

func (s *Store) CompanyQR(ctx context.Context) (CompanyQR, bool, error) {
	var q CompanyQR
	err := s.db.QueryRowContext(ctx,
		`SELECT payload, updated_at FROM company_qr WHERE id = 1`).Scan(&q.Payload, &q.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return CompanyQR{}, false, nil
	}
	if err != nil {
		return CompanyQR{}, false, err
	}
	return q, q.Payload != "", nil
}

func (s *Store) SaveCompanyQR(ctx context.Context, payload string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO company_qr (id, payload, updated_at) VALUES (1, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET payload = excluded.payload, updated_at = excluded.updated_at`,
		payload, now())
	return err
}

func (s *Store) DeleteCompanyQR(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM company_qr WHERE id = 1`)
	return err
}
