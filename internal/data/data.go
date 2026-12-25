package data

import (
	"context"
	"encoding/csv"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

func CheckColumns(table string, header, wanted []string) error {
	present := map[string]bool{}
	for _, h := range header {
		present[h] = true
	}
	for _, w := range wanted {
		if !present[w] {
			return fmt.Errorf("table %s is missing column %q", table, w)
		}
	}
	return nil
}

type Tab struct {
	Header []string
	Rows   []map[string]string
}

type Source interface {
	Tabs(ctx context.Context, app string, tables, headers []string) (map[string]Tab, error)
}

type Writer interface {
	Insert(app, table string, rows []map[string]string) error
	SetMany(app, table, keyColumn string, cells map[string]map[string]string) error
	DeleteMany(app, table, keyColumn string, keys []string) error
}

type table struct {
	header []string
	rows   []map[string]string
}

type Dir struct {
	Root   string
	mu     sync.Mutex
	tables map[string]*table
}

func (d *Dir) load(app, name string) (*table, error) {
	key := app + "/" + name
	if t, ok := d.tables[key]; ok {
		return t, nil
	}
	f, err := os.Open(filepath.Join(d.Root, app, name+".csv"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	reader := csv.NewReader(f)
	reader.FieldsPerRecord = -1
	records, err := reader.ReadAll()
	if err != nil {
		return nil, err
	}
	values := [][]any{}
	for _, row := range records {
		cells := []any{}
		for _, cell := range row {
			cells = append(cells, cell)
		}
		values = append(values, cells)
	}
	header, rows, err := parseTable(name, values)
	if err != nil {
		return nil, err
	}
	t := &table{header: header, rows: rows}
	if d.tables == nil {
		d.tables = map[string]*table{}
	}
	d.tables[key] = t
	return t, nil
}

func (d *Dir) Header(app, name string) ([]string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	t, err := d.load(app, name)
	if err != nil {
		return nil, err
	}
	return slices.Clone(t.header), nil
}

func (d *Dir) Table(app, name string) ([]string, []map[string]string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	t, err := d.load(app, name)
	if err != nil {
		return nil, nil, err
	}
	rows := []map[string]string{}
	for _, row := range t.rows {
		rows = append(rows, maps.Clone(row))
	}
	return slices.Clone(t.header), rows, nil
}

func (d *Dir) Tabs(_ context.Context, app string, tables, headers []string) (map[string]Tab, error) {
	out := map[string]Tab{}
	for _, name := range tables {
		header, rows, err := d.Table(app, name)
		if err != nil {
			return nil, err
		}
		out[name] = Tab{Header: header, Rows: rows}
	}
	for _, name := range headers {
		header, err := d.Header(app, name)
		if err != nil {
			return nil, err
		}
		out[name] = Tab{Header: header}
	}
	return out, nil
}

func (t *table) has(name string, columns ...map[string]string) error {
	for _, cells := range columns {
		for column := range cells {
			if !slices.Contains(t.header, column) {
				return fmt.Errorf("table %s is missing column %q", name, column)
			}
		}
	}
	return nil
}

func (d *Dir) SetMany(app, name, keyColumn string, cells map[string]map[string]string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	t, err := d.load(app, name)
	if err != nil {
		return err
	}
	if err := t.has(name, map[string]string{keyColumn: ""}); err != nil {
		return err
	}
	for _, c := range cells {
		if err := t.has(name, c); err != nil {
			return err
		}
	}
	seen := map[string]bool{}
	for _, row := range t.rows {
		key := row[keyColumn]
		if c, ok := cells[key]; ok {
			Fill(row, c)
			seen[key] = true
		}
	}
	for key := range cells {
		if !seen[key] {
			return fmt.Errorf("table %s has no row with %s %q", name, keyColumn, key)
		}
	}
	return nil
}

func (d *Dir) Insert(app, name string, rows []map[string]string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	t, err := d.load(app, name)
	if err != nil {
		return err
	}
	for _, cells := range rows {
		if err := t.has(name, cells); err != nil {
			return err
		}
	}
	for _, cells := range rows {
		record := map[string]string{}
		Fill(record, cells)
		t.rows = append(t.rows, record)
	}
	return nil
}

func (d *Dir) DeleteMany(app, name, keyColumn string, keys []string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	t, err := d.load(app, name)
	if err != nil {
		return err
	}
	if err := t.has(name, map[string]string{keyColumn: ""}); err != nil {
		return err
	}
	seen := map[string]bool{}
	kept := []map[string]string{}
	for _, row := range t.rows {
		if slices.Contains(keys, row[keyColumn]) {
			seen[row[keyColumn]] = true
			continue
		}
		kept = append(kept, row)
	}
	for _, key := range keys {
		if !seen[key] {
			return fmt.Errorf("table %s has no row matching %s %q", name, keyColumn, key)
		}
	}
	t.rows = kept
	return nil
}

func Fill(row, cells map[string]string) {
	for column, value := range cells {
		if value == "" {
			delete(row, column)
			continue
		}
		row[column] = value
	}
}
