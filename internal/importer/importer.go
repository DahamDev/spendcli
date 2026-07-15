package importer

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"spendcli/internal/db"
)

type Result struct {
	File      string
	Imported  int
	Duplicate int
	Failed    int
}

func CSVFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, os.MkdirAll(dir, 0755)
		}
		return nil, err
	}
	var files []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if strings.EqualFold(filepath.Ext(entry.Name()), ".csv") {
			files = append(files, filepath.Join(dir, entry.Name()))
		}
	}
	return files, nil
}

func ImportFile(store *db.Store, path string) (Result, error) {
	file, err := os.Open(path)
	if err != nil {
		return Result{}, err
	}
	defer file.Close()

	reader := csv.NewReader(file)
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true

	result := Result{File: filepath.Base(path)}
	headerFound := false
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return result, err
		}
		if !headerFound {
			headerFound = len(record) >= 7 && strings.EqualFold(strings.TrimSpace(record[0]), "Date") && strings.EqualFold(strings.TrimSpace(record[1]), "Unique Id")
			continue
		}
		if len(record) < 7 || strings.TrimSpace(record[0]) == "" {
			continue
		}
		transaction, err := parseRecord(record)
		if err != nil {
			result.Failed++
			continue
		}
		inserted, err := store.InsertTransaction(transaction)
		if err != nil {
			return result, err
		}
		if inserted {
			result.Imported++
		} else {
			result.Duplicate++
		}
	}
	if !headerFound {
		return result, fmt.Errorf("could not find CSV transaction header")
	}
	return result, nil
}

func parseRecord(record []string) (db.Transaction, error) {
	date, err := time.Parse("2006/01/02", strings.TrimSpace(record[0]))
	if err != nil {
		return db.Transaction{}, err
	}
	amount, err := strconv.ParseFloat(strings.TrimSpace(record[6]), 64)
	if err != nil {
		return db.Transaction{}, err
	}
	payee := clean(record[4])
	memo := clean(record[5])
	description := strings.TrimSpace(strings.Join(nonEmpty(payee, memo), " - "))
	if description == "" {
		description = clean(record[2])
	}
	t := db.Transaction{
		Date:        date,
		UniqueID:    clean(record[1]),
		TranType:    clean(record[2]),
		ChequeNumber: clean(record[3]),
		Payee:       payee,
		Memo:        memo,
		Description: description,
		Amount:      amount,
	}
	t.Fingerprint = db.Fingerprint(t.Date, t.UniqueID, t.Description)
	return t, nil
}

func clean(value string) string {
	return strings.Trim(strings.TrimSpace(value), `"`)
}

func nonEmpty(values ...string) []string {
	var out []string
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			out = append(out, value)
		}
	}
	return out
}
