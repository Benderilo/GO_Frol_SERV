package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// Object — объект (адрес), за которым закреплены клиенты, заказы и заявки.
// Счётчики и деньги досчитываются при чтении: хранить их отдельно значило бы
// завести вторую правду, которая рано или поздно разойдётся с заказами.
type Object struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	Address      string  `json:"address"`
	Note         string  `json:"note"`
	Lat          float64 `json:"lat"`
	Lon          float64 `json:"lon"`
	FolderID     *int64  `json:"folderId"`
	CreatedAt    string  `json:"createdAt"`
	UpdatedAt    string  `json:"updatedAt"`
	ClientsCount int     `json:"clientsCount"`
	OrdersCount  int     `json:"ordersCount"`
	ActiveOrders int     `json:"activeOrders"`
	AmountKop    int64   `json:"amountKop"`
	PaidKop      int64   `json:"paidKop"`
	DebtKop      int64   `json:"debtKop"`
}

// ObjectUpsert — то, что присылает приложение при создании и правке объекта.
type ObjectUpsert struct {
	Name    string  `json:"name"`
	Address string  `json:"address"`
	Note    string  `json:"note"`
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
}

const objectColumns = `id, name, address, note, lat, lon, folder_id, created_at, updated_at`

func scanObject(rows interface {
	Scan(dest ...any) error
}) (Object, error) {
	var o Object
	var folder sql.NullInt64
	if err := rows.Scan(&o.ID, &o.Name, &o.Address, &o.Note, &o.Lat, &o.Lon,
		&folder, &o.CreatedAt, &o.UpdatedAt); err != nil {
		return Object{}, err
	}
	if folder.Valid {
		v := folder.Int64
		o.FolderID = &v
	}
	return o, nil
}

// Objects возвращает объекты, досчитав по каждому клиентов, заказы и деньги.
func (s *Store) Objects(ctx context.Context) ([]Object, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+objectColumns+` FROM objects ORDER BY name, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	// Сначала читаем все строки и закрываем rows: у хранилища одна коннекция,
	// и запрос внутри обхода остался бы ждать её же — дедлок.
	out := make([]Object, 0, 16)
	for rows.Next() {
		o, err := scanObject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for i := range out {
		if err := s.fillObjectStats(ctx, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) Object(ctx context.Context, id int64) (Object, error) {
	o, err := scanObject(s.db.QueryRowContext(ctx,
		`SELECT `+objectColumns+` FROM objects WHERE id = ?`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Object{}, ErrNotFound
		}
		return Object{}, err
	}
	if err := s.fillObjectStats(ctx, &o); err != nil {
		return Object{}, err
	}
	return o, nil
}

// fillObjectStats досчитывает счётчики и деньги объекта. Активный заказ —
// тот, что ещё не закрыт: по нему работа идёт.
func (s *Store) fillObjectStats(ctx context.Context, o *Object) error {
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(SUM(price_kop), 0),
		        COALESCE(SUM(CASE WHEN closed_at = '' THEN 1 ELSE 0 END), 0)
		 FROM orders WHERE object_id = ?`, o.ID).
		Scan(&o.OrdersCount, &o.AmountKop, &o.ActiveOrders); err != nil {
		return err
	}
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM clients WHERE object_id = ?`, o.ID).
		Scan(&o.ClientsCount); err != nil {
		return err
	}
	paid, err := s.objectPaid(ctx, o.ID)
	if err != nil {
		return err
	}
	o.PaidKop = paid
	o.DebtKop = o.AmountKop - paid
	return nil
}

// objectPaid — сколько денег внесено по заказам объекта. Оплаты живут в кассе
// (cash_ops) со ссылкой на заказ.
func (s *Store) objectPaid(ctx context.Context, objectID int64) (int64, error) {
	var paid sql.NullInt64
	err := s.db.QueryRowContext(ctx,
		`SELECT SUM(c.amount_kop) FROM cash_ops c
		 JOIN orders o ON o.id = c.order_id
		 WHERE o.object_id = ? AND c.direction = 'in'`, objectID).Scan(&paid)
	return paid.Int64, err
}

func checkObject(u *ObjectUpsert) error {
	u.Name = strings.TrimSpace(u.Name)
	if u.Name == "" {
		return errors.New("название объекта не может быть пустым")
	}
	return nil
}

func (s *Store) CreateObject(ctx context.Context, u ObjectUpsert) (Object, error) {
	if err := checkObject(&u); err != nil {
		return Object{}, err
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO objects (name, address, note, lat, lon, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		u.Name, u.Address, u.Note, u.Lat, u.Lon, now(), now())
	if err != nil {
		return Object{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Object{}, err
	}
	return s.Object(ctx, id)
}

func (s *Store) UpdateObject(ctx context.Context, id int64, u ObjectUpsert) (Object, error) {
	if err := checkObject(&u); err != nil {
		return Object{}, err
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE objects SET name = ?, address = ?, note = ?, lat = ?, lon = ?, updated_at = ?
		 WHERE id = ?`,
		u.Name, u.Address, u.Note, u.Lat, u.Lon, now(), id)
	if err != nil {
		return Object{}, err
	}
	if err := affected(res); err != nil {
		return Object{}, err
	}
	return s.Object(ctx, id)
}

// SetObjectFolder закрепляет за объектом его папку в «Файлах».
func (s *Store) SetObjectFolder(ctx context.Context, id int64, folderID *int64) error {
	res, err := s.db.ExecContext(ctx, `UPDATE objects SET folder_id = ?, updated_at = ? WHERE id = ?`,
		folderID, now(), id)
	if err != nil {
		return err
	}
	return affected(res)
}

func (s *Store) DeleteObject(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM objects WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return affected(res)
}

// ObjectWorkers — сотрудники, закреплённые за объектом.
func (s *Store) ObjectWorkers(ctx context.Context, objectID int64) ([]Worker, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT w.id, w.name, w.phone, w.position, w.salary_type, w.salary_kop,
		        w.active, w.created_at, w.updated_at
		 FROM object_workers ow JOIN workers w ON w.id = ow.worker_id
		 WHERE ow.object_id = ? ORDER BY w.name, w.id`, objectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Worker, 0, 4)
	for rows.Next() {
		w, err := scanWorker(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *Store) AddObjectWorker(ctx context.Context, objectID, workerID int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO object_workers (object_id, worker_id, created_at)
		 VALUES (?, ?, ?)`, objectID, workerID, now())
	return err
}

func (s *Store) RemoveObjectWorker(ctx context.Context, objectID, workerID int64) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM object_workers WHERE object_id = ? AND worker_id = ?`, objectID, workerID)
	return err
}

// ObjectPayments — оплаты по заказам объекта, новые сверху.
func (s *Store) ObjectPayments(ctx context.Context, objectID int64) ([]CashOp, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT c.id, c.direction, c.amount_kop, c.method, c.category, c.order_id,
		        c.client_id, c.pair_id, c.doc_id, c.note, c.happened_at, c.created_at
		 FROM cash_ops c JOIN orders o ON o.id = c.order_id
		 WHERE o.object_id = ? AND c.direction = 'in'
		 ORDER BY c.happened_at DESC, c.id DESC`, objectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]CashOp, 0, 8)
	for rows.Next() {
		c, err := scanCashOp(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
