package main

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	"heliosian/internal/data"
	"heliosian/internal/db"
	"heliosian/internal/env"
	"heliosian/internal/logging"
	"heliosian/internal/spreadsheets"
)

type tab struct {
	title  string
	header []string
}

var layouts = map[string][]tab{
	"Staff Birthday List (Shared)": {
		{db.BirthdaySharedTab, db.BirthdaySharedColumns},
	},
}

func applyLayout(source *data.Sheet, layout string) (tabs, columns int, err error) {
	title, sizes, err := source.Layout(layout)
	if err != nil {
		return 0, 0, err
	}
	if title != layout {
		return 0, 0, fmt.Errorf("spreadsheet is titled %q, want %q", title, layout)
	}
	existing := []string{}
	for _, size := range sizes {
		existing = append(existing, size.Title)
	}
	present := []string{}
	for _, t := range layouts[layout] {
		if slices.Contains(existing, t.title) {
			present = append(present, t.title)
		}
	}
	headers, err := source.Tabs(context.Background(), layout, nil, present)
	if err != nil {
		return 0, 0, err
	}
	for _, t := range layouts[layout] {
		if slices.Contains(present, t.title) {
			missing := []string{}
			for _, name := range t.header {
				if !slices.Contains(headers[t.title].Header, name) {
					missing = append(missing, name)
				}
			}
			if len(missing) > 0 {
				if err := source.AddColumns(layout, t.title, missing); err != nil {
					return 0, 0, err
				}
				slog.Info("added columns", "tab", t.title, "columns", fmt.Sprintf("%q", missing))
				columns += len(missing)
			}
			if !dataLayouts[layout] {
				continue
			}
			moved, err := source.MoveColumns(layout, t.title, t.header)
			if err != nil {
				return 0, 0, err
			}
			if moved > 0 {
				slog.Info("moved columns into the schema's order", "tab", t.title, "moved", moved)
			}
			continue
		}
		if err := source.AddTab(layout, t.title, t.header); err != nil {
			return 0, 0, err
		}
		slog.Info("created tab", "tab", t.title, "spreadsheet", layout, "columns", len(t.header))
		tabs++
	}
	return tabs, columns, nil
}

var dataLayouts = map[string]bool{}

func addDataLayouts() {
	for _, s := range spreadsheets.All {
		if !slices.Contains(db.Sheets, s.Source) {
			continue
		}
		tabs := []tab{}
		for _, t := range db.Tables {
			if t.Sheet == s.Source {
				tabs = append(tabs, tab{t.Name, t.Stored()})
			}
		}
		layouts[s.Title] = append(tabs, tab{db.ChangesTab, db.ChangesColumns})
		dataLayouts[s.Title] = true
	}
}

func main() {
	addDataLayouts()
	sheets := []spreadsheets.Spreadsheet{}
	for _, s := range spreadsheets.All {
		if _, ok := layouts[s.Title]; ok {
			sheets = append(sheets, s)
		}
	}
	ids := map[string]string{}
	for _, s := range sheets {
		ids[s.Title] = env.Required(s.Env)
	}
	source, err := data.NewSheet(ids)
	if err != nil {
		logging.Fatal("sheet source", "error", err)
	}
	tabs, columns := 0, 0
	for _, s := range sheets {
		created, added, err := applyLayout(source, s.Title)
		if err != nil {
			logging.Fatal("apply the layout", "spreadsheet", s.Env, "error", err)
		}
		tabs += created
		columns += added
	}
	slog.Info("checked spreadsheets", "spreadsheets", len(sheets), "tabs_created", tabs, "columns_added", columns)
}
