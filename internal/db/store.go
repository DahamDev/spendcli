package db

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

type Transaction struct {
	ID          int64
	Date        time.Time
	UniqueID    string
	TranType    string
	ChequeNumber string
	Payee       string
	Memo        string
	Description string
	Amount      float64
	CategoryID  sql.NullInt64
	Category    sql.NullString
	Fingerprint string
	CreatedAt   time.Time
}

type Category struct {
	ID           int64
	Name         string
	TransferType sql.NullString
	AccountName  sql.NullString
}

type Account struct {
	ID      int64
	Name    string
	Current float64
	In      float64
	Out     float64
	Balance float64
}

type Filter struct {
	CategoryID int64
	Keyword    string
	From       *time.Time
	To         *time.Time
}

type ReportRow struct {
	Period   string
	Category string
	Income   float64
	Spend    float64
	Net      float64
}

func Open(path string) (*Store, error) {
	database, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	database.SetMaxOpenConns(1)
	return &Store{db: database}, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) Migrate() error {
	queries := []string{
		`PRAGMA foreign_keys = ON;`,
		`CREATE TABLE IF NOT EXISTS categories (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL UNIQUE COLLATE NOCASE
		);`,
		`CREATE TABLE IF NOT EXISTS transactions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			date TEXT NOT NULL,
			unique_id TEXT NOT NULL,
			tran_type TEXT NOT NULL DEFAULT '',
			cheque_number TEXT NOT NULL DEFAULT '',
			payee TEXT NOT NULL DEFAULT '',
			memo TEXT NOT NULL DEFAULT '',
			description TEXT NOT NULL,
			amount REAL NOT NULL,
			category_id INTEGER REFERENCES categories(id) ON DELETE SET NULL,
			fingerprint TEXT NOT NULL UNIQUE,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		);`,
		`CREATE TABLE IF NOT EXISTS settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS accounts (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL UNIQUE COLLATE NOCASE,
			current_amount REAL NOT NULL DEFAULT 0
		);`,
		`CREATE TABLE IF NOT EXISTS category_transfers (
			category_id INTEGER PRIMARY KEY REFERENCES categories(id) ON DELETE CASCADE,
			account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
			direction TEXT NOT NULL CHECK(direction IN ('in', 'out'))
		);`,
		`INSERT OR IGNORE INTO categories(name) VALUES ('Income'), ('Expenses'), ('Savings In'), ('Savings Out');`,
		`INSERT OR IGNORE INTO accounts(name, current_amount) VALUES ('Savings', 0);`,
		`INSERT OR IGNORE INTO category_transfers(category_id, account_id, direction)
			SELECT c.id, a.id, 'in' FROM categories c, accounts a
			WHERE c.name = 'Savings In' AND a.name = 'Savings';`,
		`INSERT OR IGNORE INTO category_transfers(category_id, account_id, direction)
			SELECT c.id, a.id, 'out' FROM categories c, accounts a
			WHERE c.name = 'Savings Out' AND a.name = 'Savings';`,
		`INSERT OR IGNORE INTO settings(key, value) VALUES ('current_savings', '0');`,
		`UPDATE transactions
			SET category_id = (SELECT id FROM categories WHERE name = 'Income')
			WHERE category_id IS NULL AND amount > 0;`,
		`UPDATE transactions
			SET category_id = (SELECT id FROM categories WHERE name = 'Expenses')
			WHERE category_id IS NULL AND amount < 0;`,
	}
	for _, query := range queries {
		if _, err := s.db.Exec(query); err != nil {
			return err
		}
	}
	return nil
}

func Fingerprint(date time.Time, uniqueID, description string) string {
	key := fmt.Sprintf("%s|%s|%s", date.Format("2006-01-02"), strings.TrimSpace(uniqueID), strings.TrimSpace(description))
	return strings.ToLower(key)
}

func (s *Store) InsertTransaction(t Transaction) (bool, error) {
	if t.Fingerprint == "" {
		t.Fingerprint = Fingerprint(t.Date, t.UniqueID, t.Description)
	}
	if err := s.applyAmountCategory(&t); err != nil {
		return false, err
	}
	_, err := s.db.Exec(`INSERT INTO transactions
		(date, unique_id, tran_type, cheque_number, payee, memo, description, amount, category_id, fingerprint)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.Date.Format("2006-01-02"), t.UniqueID, t.TranType, t.ChequeNumber, t.Payee, t.Memo, t.Description, t.Amount, nullableInt(t.CategoryID), t.Fingerprint)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (s *Store) UpdateTransaction(t Transaction) error {
	if t.ID == 0 {
		return errors.New("transaction id is required")
	}
	t.Description = strings.TrimSpace(t.Description)
	t.Fingerprint = Fingerprint(t.Date, t.UniqueID, t.Description)
	if err := s.applyAmountCategory(&t); err != nil {
		return err
	}
	_, err := s.db.Exec(`UPDATE transactions SET
		date = ?, unique_id = ?, tran_type = ?, cheque_number = ?, payee = ?, memo = ?,
		description = ?, amount = ?, category_id = ?, fingerprint = ?
		WHERE id = ?`,
		t.Date.Format("2006-01-02"), t.UniqueID, t.TranType, t.ChequeNumber, t.Payee, t.Memo, t.Description, t.Amount, nullableInt(t.CategoryID), t.Fingerprint, t.ID)
	return err
}

func (s *Store) applyAmountCategory(t *Transaction) error {
	if t.Amount == 0 {
		return nil
	}
	if t.CategoryID.Valid {
		current, err := s.categoryNameByID(t.CategoryID.Int64)
		if err != nil {
			return err
		}
		if !strings.EqualFold(current, "Income") && !strings.EqualFold(current, "Expenses") {
			return nil
		}
	}
	name := "Expenses"
	if t.Amount > 0 {
		name = "Income"
	}
	id, err := s.categoryIDByName(name)
	if err != nil {
		return err
	}
	t.CategoryID = sql.NullInt64{Int64: id, Valid: true}
	return nil
}

func (s *Store) categoryIDByName(name string) (int64, error) {
	var id int64
	if err := s.db.QueryRow(`SELECT id FROM categories WHERE name = ? COLLATE NOCASE`, name).Scan(&id); err != nil {
		return 0, err
	}
	return id, nil
}

func (s *Store) categoryNameByID(id int64) (string, error) {
	var name string
	if err := s.db.QueryRow(`SELECT name FROM categories WHERE id = ?`, id).Scan(&name); err != nil {
		return "", err
	}
	return name, nil
}

func (s *Store) DeleteTransaction(id int64) error {
	_, err := s.db.Exec(`DELETE FROM transactions WHERE id = ?`, id)
	return err
}

func (s *Store) Transactions(f Filter, limit int) ([]Transaction, error) {
	query := `SELECT t.id, t.date, t.unique_id, t.tran_type, t.cheque_number, t.payee, t.memo, t.description,
		t.amount, t.category_id, c.name, t.fingerprint, t.created_at
		FROM transactions t LEFT JOIN categories c ON c.id = t.category_id WHERE 1=1`
	args := []any{}
	if f.CategoryID > 0 {
		query += ` AND t.category_id = ?`
		args = append(args, f.CategoryID)
	}
	if f.Keyword != "" {
		query += ` AND (t.description LIKE ? OR t.payee LIKE ? OR t.memo LIKE ? OR t.unique_id LIKE ?)`
		kw := "%" + f.Keyword + "%"
		args = append(args, kw, kw, kw, kw)
	}
	if f.From != nil {
		query += ` AND date(t.date) >= date(?)`
		args = append(args, f.From.Format("2006-01-02"))
	}
	if f.To != nil {
		query += ` AND date(t.date) <= date(?)`
		args = append(args, f.To.Format("2006-01-02"))
	}
	query += ` ORDER BY date(t.date) DESC, t.id DESC`
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTransactions(rows)
}

func (s *Store) AddCategory(name string) error {
	_, err := s.db.Exec(`INSERT INTO categories(name) VALUES (?)`, strings.TrimSpace(name))
	return err
}

func (s *Store) AddCategoryWithTransfer(name, direction, accountName string) error {
	name = strings.TrimSpace(name)
	direction = strings.ToLower(strings.TrimSpace(direction))
	accountName = strings.TrimSpace(accountName)
	if direction == "" || direction == "none" {
		return s.AddCategory(name)
	}
	if direction != "in" && direction != "out" {
		return fmt.Errorf("transfer direction must be in, out, or blank")
	}
	if accountName == "" {
		return fmt.Errorf("account name is required for transfer categories")
	}
	accountID, err := s.ensureAccount(accountName, 0)
	if err != nil {
		return err
	}
	res, err := s.db.Exec(`INSERT INTO categories(name) VALUES (?)`, name)
	if err != nil {
		return err
	}
	categoryID, err := res.LastInsertId()
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO category_transfers(category_id, account_id, direction) VALUES (?, ?, ?)`, categoryID, accountID, direction)
	return err
}

func (s *Store) DeleteCategory(id int64) error {
	_, err := s.db.Exec(`DELETE FROM categories WHERE id = ?`, id)
	return err
}

func (s *Store) Categories() ([]Category, error) {
	rows, err := s.db.Query(`SELECT c.id, c.name, ct.direction, a.name
		FROM categories c
		LEFT JOIN category_transfers ct ON ct.category_id = c.id
		LEFT JOIN accounts a ON a.id = ct.account_id
		ORDER BY c.name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var categories []Category
	for rows.Next() {
		var c Category
		if err := rows.Scan(&c.ID, &c.Name, &c.TransferType, &c.AccountName); err != nil {
			return nil, err
		}
		categories = append(categories, c)
	}
	return categories, rows.Err()
}

func (s *Store) SetCurrentSavings(amount float64) error {
	_, err := s.db.Exec(`INSERT INTO settings(key, value) VALUES ('current_savings', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, fmt.Sprintf("%.2f", amount))
	return err
}

func (s *Store) CurrentSavings() (float64, error) {
	var value string
	if err := s.db.QueryRow(`SELECT value FROM settings WHERE key = 'current_savings'`).Scan(&value); err != nil {
		return 0, err
	}
	var amount float64
	_, err := fmt.Sscanf(value, "%f", &amount)
	return amount, err
}

func (s *Store) AddAccount(name string, current float64) error {
	_, err := s.ensureAccount(name, current)
	return err
}

func (s *Store) Accounts() ([]Account, error) {
	rows, err := s.db.Query(`SELECT a.id, a.name, a.current_amount,
		COALESCE(SUM(CASE WHEN ct.direction = 'in' THEN ABS(t.amount) ELSE 0 END), 0) AS transfer_in,
		COALESCE(SUM(CASE WHEN ct.direction = 'out' THEN ABS(t.amount) ELSE 0 END), 0) AS transfer_out
		FROM accounts a
		LEFT JOIN category_transfers ct ON ct.account_id = a.id
		LEFT JOIN transactions t ON t.category_id = ct.category_id
		GROUP BY a.id, a.name, a.current_amount
		ORDER BY a.name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var accounts []Account
	for rows.Next() {
		var a Account
		if err := rows.Scan(&a.ID, &a.Name, &a.Current, &a.In, &a.Out); err != nil {
			return nil, err
		}
		a.Balance = a.Current + a.In - a.Out
		accounts = append(accounts, a)
	}
	return accounts, rows.Err()
}

func (s *Store) ensureAccount(name string, current float64) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, fmt.Errorf("account name is required")
	}
	_, err := s.db.Exec(`INSERT OR IGNORE INTO accounts(name, current_amount) VALUES (?, ?)`, name, current)
	if err != nil {
		return 0, err
	}
	var id int64
	if err := s.db.QueryRow(`SELECT id FROM accounts WHERE name = ? COLLATE NOCASE`, name).Scan(&id); err != nil {
		return 0, err
	}
	return id, nil
}

func (s *Store) ReportYearToDateByCategory() ([]ReportRow, error) {
	now := time.Now()
	start := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, now.Location()).Format("2006-01-02")
	return s.reportByCategoryPeriod(`'Year to date'`, `AND date(t.date) >= date(?)`, []any{start})
}

func (s *Store) ReportWeeklyPeriods() ([]ReportRow, error) {
	return s.reportPeriods(`strftime('%Y-W%W', date(t.date))`, ``, nil)
}

func (s *Store) ReportMonthlyPeriods() ([]ReportRow, error) {
	return s.reportPeriods(`strftime('%Y-%m', date(t.date))`, ``, nil)
}

func (s *Store) ReportWeeklyCategoryDetail(period string) ([]ReportRow, error) {
	return s.reportByCategoryPeriod(`strftime('%Y-W%W', date(t.date))`, `AND strftime('%Y-W%W', date(t.date)) = ?`, []any{period})
}

func (s *Store) ReportMonthlyCategoryDetail(period string) ([]ReportRow, error) {
	return s.reportByCategoryPeriod(`strftime('%Y-%m', date(t.date))`, `AND strftime('%Y-%m', date(t.date)) = ?`, []any{period})
}

func (s *Store) reportPeriods(periodExpr, extraWhere string, args []any) ([]ReportRow, error) {
	rows, err := s.db.Query(fmt.Sprintf(`SELECT %s AS period,
		COALESCE(SUM(CASE WHEN t.amount > 0 AND ct.category_id IS NULL THEN t.amount ELSE 0 END), 0) AS income,
		COALESCE(SUM(CASE WHEN t.amount < 0 AND ct.category_id IS NULL THEN ABS(t.amount) ELSE 0 END), 0) AS spend,
		COALESCE(SUM(CASE WHEN ct.category_id IS NULL THEN t.amount ELSE 0 END), 0) AS net
		FROM transactions t LEFT JOIN categories c ON c.id = t.category_id
		LEFT JOIN category_transfers ct ON ct.category_id = c.id
		WHERE 1=1 %s
		GROUP BY period
		ORDER BY period DESC`, periodExpr, extraWhere), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var report []ReportRow
	for rows.Next() {
		var row ReportRow
		if err := rows.Scan(&row.Period, &row.Income, &row.Spend, &row.Net); err != nil {
			return nil, err
		}
		report = append(report, row)
	}
	return report, rows.Err()
}

func (s *Store) reportByCategoryPeriod(periodExpr, extraWhere string, args []any) ([]ReportRow, error) {
	rows, err := s.db.Query(fmt.Sprintf(`SELECT %s AS period,
		COALESCE(c.name, 'Uncategorised') AS category,
		COALESCE(SUM(CASE WHEN t.amount > 0 AND ct.category_id IS NULL THEN t.amount ELSE 0 END), 0) AS income,
		COALESCE(SUM(CASE WHEN t.amount < 0 AND ct.category_id IS NULL THEN ABS(t.amount) ELSE 0 END), 0) AS spend,
		COALESCE(SUM(CASE WHEN ct.category_id IS NULL THEN t.amount ELSE 0 END), 0) AS net
		FROM transactions t LEFT JOIN categories c ON c.id = t.category_id
		LEFT JOIN category_transfers ct ON ct.category_id = c.id
		WHERE 1=1 %s
		AND ct.category_id IS NULL
		GROUP BY period, category
		ORDER BY period DESC, category COLLATE NOCASE`, periodExpr, extraWhere), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var report []ReportRow
	for rows.Next() {
		var row ReportRow
		if err := rows.Scan(&row.Period, &row.Category, &row.Income, &row.Spend, &row.Net); err != nil {
			return nil, err
		}
		report = append(report, row)
	}
	return report, rows.Err()
}

func scanTransactions(rows *sql.Rows) ([]Transaction, error) {
	var transactions []Transaction
	for rows.Next() {
		var t Transaction
		var dateText, createdText string
		if err := rows.Scan(&t.ID, &dateText, &t.UniqueID, &t.TranType, &t.ChequeNumber, &t.Payee, &t.Memo,
			&t.Description, &t.Amount, &t.CategoryID, &t.Category, &t.Fingerprint, &createdText); err != nil {
			return nil, err
		}
		t.Date, _ = time.Parse("2006-01-02", dateText)
		t.CreatedAt, _ = time.Parse("2006-01-02 15:04:05", createdText)
		transactions = append(transactions, t)
	}
	return transactions, rows.Err()
}

func nullableInt(v sql.NullInt64) any {
	if !v.Valid {
		return nil
	}
	return v.Int64
}
