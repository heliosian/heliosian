package main

import (
	"context"
	"encoding/csv"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"

	"google.golang.org/api/drive/v3"
	"google.golang.org/api/option"

	"heliosian/internal/data"
	"heliosian/internal/logging"
)

type command struct {
	summary string
	run     func(args []string)
}

var commands = map[string]command{
	"create":   {"create an empty spreadsheet in the same shared drive folder as --sheet", create},
	"tabs":     {"list the tabs with their sizes and header rows", tabs},
	"rows":     {"print the rows of one tab", rows},
	"dump":     {"copy one tab to a local csv", dump},
	"write":    {"write a local csv into a tab, header-checked", write},
	"sync":     {"sync a tab's cells to a local csv by key column", sync},
	"set":      {"set one cell by key column, appending the row if missing", set},
	"delete":   {"delete the rows matching a key column value", deleteRows},
	"rename":   {"rename a tab", rename},
	"drop":     {"delete named columns from a tab, header and cells", drop},
	"drop-tab": {"delete a tab that holds no rows beyond its header", dropTab},
}

func usage() {
	names := []string{}
	for name := range commands {
		names = append(names, name)
	}
	slices.Sort(names)
	fmt.Fprintln(os.Stderr, "usage: go run ./tools/sheets <command> --sheet <spreadsheet id> [flags]")
	for _, name := range names {
		fmt.Fprintf(os.Stderr, "  %-8s %s\n", name, commands[name].summary)
	}
	os.Exit(2)
}

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	c, ok := commands[os.Args[1]]
	if !ok {
		usage()
	}
	c.run(os.Args[2:])
}

func flags(name string, args []string, define func(fs *flag.FlagSet), required ...string) string {
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	sheet := fs.String("sheet", "", "spreadsheet id")
	define(fs)
	fs.Parse(args)
	missing := []string{}
	for _, flagName := range append([]string{"sheet"}, required...) {
		if fs.Lookup(flagName).Value.String() == "" {
			missing = append(missing, "--"+flagName)
		}
	}
	if len(missing) > 0 {
		logging.Fatal("missing required flags", "command", name, "flags", strings.Join(missing, ", "))
	}
	return *sheet
}

func parse(name string, args []string, define func(fs *flag.FlagSet), required ...string) *data.Sheet {
	source, err := data.NewSheet(map[string]string{"sheet": flags(name, args, define, required...)})
	if err != nil {
		logging.Fatal("sheet source", "error", err)
	}
	return source
}

func raw(source *data.Sheet, tab string) [][]string {
	all, err := source.Raw("sheet", tab)
	if err != nil {
		logging.Fatal("read tab", "tab", tab, "error", err)
	}
	return all
}

func readCSV(path string) [][]string {
	f, err := os.Open(path)
	if err != nil {
		logging.Fatal("open", "path", path, "error", err)
	}
	records, err := csv.NewReader(f).ReadAll()
	if err != nil {
		logging.Fatal("read", "path", path, "error", err)
	}
	if err := f.Close(); err != nil {
		logging.Fatal("close", "path", path, "error", err)
	}
	if len(records) < 2 {
		logging.Fatal("the csv has no data rows", "path", path)
	}
	return records
}

func records(header []string, recs [][]string) []map[string]string {
	out := []map[string]string{}
	for _, rec := range recs {
		row := map[string]string{}
		for i, name := range header {
			if i < len(rec) {
				row[name] = rec[i]
			}
		}
		out = append(out, row)
	}
	return out
}

func create(args []string) {
	var title *string
	anchorID := flags("create", args, func(fs *flag.FlagSet) {
		title = fs.String("title", "", "spreadsheet title")
	}, "title")
	svc, err := drive.NewService(context.Background(), option.WithScopes(drive.DriveScope))
	if err != nil {
		logging.Fatal("create drive client", "error", err)
	}
	anchor, err := svc.Files.Get(anchorID).SupportsAllDrives(true).Fields("driveId, parents").Do()
	if err != nil {
		logging.Fatal("look up the spreadsheet", "sheet", anchorID, "error", err)
	}
	if anchor.DriveId == "" || len(anchor.Parents) == 0 {
		logging.Fatal("the spreadsheet is not in a shared drive", "sheet", anchorID)
	}
	existing, err := svc.Files.List().
		Q(fmt.Sprintf("name = '%s' and mimeType = 'application/vnd.google-apps.spreadsheet' and trashed = false", *title)).
		Corpora("drive").DriveId(anchor.DriveId).IncludeItemsFromAllDrives(true).SupportsAllDrives(true).
		Fields("files(id, name)").Do()
	if err != nil {
		logging.Fatal("list spreadsheets", "error", err)
	}
	if len(existing.Files) > 0 {
		logging.Fatal("a spreadsheet with that title already exists", "title", *title, "sheet", existing.Files[0].Id)
	}
	created, err := svc.Files.Create(&drive.File{
		Name:     *title,
		MimeType: "application/vnd.google-apps.spreadsheet",
		Parents:  anchor.Parents,
	}).SupportsAllDrives(true).Fields("id").Do()
	if err != nil {
		logging.Fatal("create spreadsheet", "error", err)
	}
	slog.Info("created", "title", *title, "beside", anchorID)
	fmt.Println(created.Id)
}

func tabs(args []string) {
	source := parse("tabs", args, func(fs *flag.FlagSet) {})
	title, sizes, err := source.Layout("sheet")
	if err != nil {
		logging.Fatal("get spreadsheet", "error", err)
	}
	fmt.Println("title:", title)
	names := []string{}
	for _, t := range sizes {
		names = append(names, t.Title)
	}
	headers, err := source.Tabs(context.Background(), "sheet", nil, names)
	if err != nil {
		logging.Fatal("read headers", "error", err)
	}
	for _, t := range sizes {
		fmt.Printf("\ntab %q: %d rows x %d cols\n", t.Title, t.Rows, t.Columns)
		fmt.Printf("  header: %v\n", headers[t.Title].Header)
	}
}

func rows(args []string) {
	var tab *string
	var count, from *int
	var cells *bool
	source := parse("rows", args, func(fs *flag.FlagSet) {
		tab = fs.String("tab", "", "tab title")
		count = fs.Int("rows", 0, "print only n rows")
		from = fs.Int("from", 1, "with --rows, first row to print")
		cells = fs.Bool("cells", false, "print each non-empty cell with its column index")
	}, "tab")
	all := raw(source, *tab)
	if *count > 0 {
		start := min(max(*from-1, 0), len(all))
		all = all[start:min(start+*count, len(all))]
	}
	for _, row := range all {
		if !*cells {
			fmt.Println(row)
			continue
		}
		for i, cell := range row {
			if cell != "" {
				fmt.Printf("  %d: %q\n", i, cell)
			}
		}
		fmt.Println("---")
	}
}

func dump(args []string) {
	var tab, out *string
	source := parse("dump", args, func(fs *flag.FlagSet) {
		tab = fs.String("tab", "", "tab title")
		out = fs.String("out", "", "output csv path")
	}, "tab", "out")
	all := raw(source, *tab)
	f, err := os.Create(*out)
	if err != nil {
		logging.Fatal("create", "path", *out, "error", err)
	}
	w := csv.NewWriter(f)
	if err := w.WriteAll(all); err != nil {
		logging.Fatal("write csv", "error", err)
	}
	if err := f.Close(); err != nil {
		logging.Fatal("close", "path", *out, "error", err)
	}
	slog.Info("wrote rows", "rows", len(all), "path", *out)
}

func write(args []string) {
	var tab, in *string
	var appendRows, apply *bool
	source := parse("write", args, func(fs *flag.FlagSet) {
		tab = fs.String("tab", "", "tab title")
		in = fs.String("in", "", "input csv path (first row must match the tab header)")
		appendRows = fs.Bool("append", false, "append below existing rows instead of requiring an empty tab")
		apply = fs.Bool("apply", false, "write the rows; without it the run only reports them")
	}, "tab", "in")
	recs := readCSV(*in)
	existing := raw(source, *tab)
	if len(existing) == 0 {
		logging.Fatal("the tab has no header row", "tab", *tab)
	}
	if !*appendRows && len(existing) != 1 {
		logging.Fatal("the tab holds more than its header row", "tab", *tab, "rows", len(existing))
	}
	if !slices.Equal(existing[0], recs[0]) {
		logging.Fatal("header mismatch", "tab", fmt.Sprintf("%q", existing[0]), "csv", fmt.Sprintf("%q", recs[0]))
	}
	added := records(recs[0], recs[1:])
	slog.Info("csv rows go below the tab's rows", "csv_rows", len(added), "tab_rows", len(existing), "tab", *tab)
	if !*apply {
		slog.Info("reporting only, pass --apply to write")
		return
	}
	if err := source.Insert("sheet", *tab, added); err != nil {
		logging.Fatal("write rows", "error", err)
	}
	slog.Info("wrote rows", "rows", len(added), "tab", *tab)
}

func sync(args []string) {
	var tab, in, keyCol *string
	var apply *bool
	source := parse("sync", args, func(fs *flag.FlagSet) {
		tab = fs.String("tab", "", "tab title")
		in = fs.String("in", "", "input csv, whose columns are the ones synced")
		keyCol = fs.String("keycol", "", "column matching csv rows to tab rows")
		apply = fs.Bool("apply", false, "write the changes; without it the run only reports them")
	}, "tab", "in", "keycol")
	recs := readCSV(*in)
	header, wanted := recs[0], records(recs[0], recs[1:])
	result, err := source.Sync("sheet", *tab, header, wanted, *keyCol, false)
	if err != nil {
		logging.Fatal("sync", "error", err)
	}
	for _, e := range result.Edits {
		slog.Info("differs", "key", e.Key, "column", e.Column, "from", e.From, "to", e.To)
	}
	slog.Info("cells differ", "cells", len(result.Edits), "csv_rows", len(wanted))
	if len(result.Added) > 0 {
		logging.Fatal("csv rows match no tab row, which this tool will not add", "rows", len(result.Added), "keys", fmt.Sprintf("%q", result.Added))
	}
	if len(result.Detached) > 0 {
		slog.Info("tab rows absent from the csv are left alone", "rows", len(result.Detached))
	}
	if !*apply {
		slog.Info("reporting only, pass --apply to write")
		return
	}
	if len(result.Edits) == 0 {
		return
	}
	if _, err := source.Sync("sheet", *tab, header, wanted, *keyCol, true); err != nil {
		logging.Fatal("sync", "error", err)
	}
	slog.Info("wrote cells", "cells", len(result.Edits), "tab", *tab)
}

func column(all [][]string, tab, name string) int {
	if len(all) == 0 {
		logging.Fatal("the tab has no header row", "tab", tab)
	}
	i := slices.Index(all[0], name)
	if i < 0 {
		logging.Fatal("the tab has no such column", "tab", tab, "column", name)
	}
	return i
}

func matching(all [][]string, keyIndex int, keyCol, key string) []int {
	out := []int{}
	for i, row := range all[1:] {
		cell := ""
		if keyIndex < len(row) {
			cell = row[keyIndex]
		}
		if data.Matches(map[string]string{keyCol: cell}, map[string]string{keyCol: key}) {
			out = append(out, i+1)
		}
	}
	return out
}

func set(args []string) {
	var tab, keyCol, col, value *string
	var apply *bool
	keys := keyList{}
	source := parse("set", args, func(fs *flag.FlagSet) {
		tab = fs.String("tab", "", "tab title")
		keyCol = fs.String("keycol", "", "column whose value picks the row")
		fs.Var(&keys, "key", "value of --keycol in the row to set; repeat for several")
		col = fs.String("col", "", "column to write")
		value = fs.String("value", "", "value to write")
		apply = fs.Bool("apply", false, "write the cell; without it the run only reports it")
	}, "tab", "keycol", "key", "col")
	all := raw(source, *tab)
	keyIndex, colIndex := column(all, *tab, *keyCol), column(all, *tab, *col)
	present := map[string]map[string]string{}
	absent := []string{}
	for _, key := range keys {
		found := matching(all, keyIndex, *keyCol, key)
		for _, i := range found {
			from := ""
			if colIndex < len(all[i]) {
				from = all[i][colIndex]
			}
			slog.Info("would set", "row", i+1, "column", *col, "from", from, "to", *value)
		}
		if len(found) == 0 {
			slog.Info("no row has the key, so a row is appended", "keycol", *keyCol, "key", key)
			absent = append(absent, key)
			continue
		}
		present[key] = map[string]string{*col: *value}
	}
	if !*apply {
		slog.Info("reporting only, pass --apply to write")
		return
	}
	if len(present) > 0 {
		if err := source.SetMany("sheet", *tab, *keyCol, present); err != nil {
			logging.Fatal("set", "tab", *tab, "column", *col, "keycol", *keyCol, "keys", fmt.Sprintf("%q", keys), "error", err)
		}
	}
	rows := []map[string]string{}
	for key := range present {
		rows = append(rows, map[string]string{*keyCol: key, *col: *value})
	}
	existing := len(rows)
	for _, key := range absent {
		i := slices.IndexFunc(rows, func(row map[string]string) bool { return data.Key(row[*keyCol]) == data.Key(key) })
		if i < 0 {
			rows = append(rows, map[string]string{*keyCol: key})
			i = len(rows) - 1
		}
		rows[i][*col] = *value
	}
	added := rows[existing:]
	if err := source.Insert("sheet", *tab, added); err != nil {
		logging.Fatal("append rows", "tab", *tab, "keycol", *keyCol, "keys", fmt.Sprintf("%q", absent), "error", err)
	}
	slog.Info("set", "tab", *tab, "column", *col, "value", *value, "keycol", *keyCol, "keys", fmt.Sprintf("%q", keys))
}

type keyList []string

func (k *keyList) String() string {
	return strings.Join(*k, ",")
}

func (k *keyList) Set(v string) error {
	*k = append(*k, v)
	return nil
}

func deleteRows(args []string) {
	var tab, keyCol *string
	var apply *bool
	keys := keyList{}
	source := parse("delete", args, func(fs *flag.FlagSet) {
		tab = fs.String("tab", "", "tab title")
		keyCol = fs.String("keycol", "", "column whose value picks the rows")
		fs.Var(&keys, "key", "value of --keycol in the rows to delete; repeat for several")
		apply = fs.Bool("apply", false, "delete the rows; without it the run only reports them")
	}, "tab", "keycol", "key")
	all := raw(source, *tab)
	index := column(all, *tab, *keyCol)
	found := 0
	for _, key := range keys {
		rows := matching(all, index, *keyCol, key)
		if len(rows) == 0 {
			logging.Fatal("the tab has no row with the key", "tab", *tab, "keycol", *keyCol, "key", key)
		}
		for _, i := range rows {
			slog.Info("would delete", "row", i+1, "cells", fmt.Sprintf("%q", all[i]))
		}
		found += len(rows)
	}
	if !*apply {
		slog.Info("reporting only, pass --apply to delete", "rows", found)
		return
	}
	if err := source.DeleteMany("sheet", *tab, *keyCol, keys); err != nil {
		logging.Fatal("delete", "tab", *tab, "keycol", *keyCol, "keys", fmt.Sprintf("%q", keys), "error", err)
	}
	slog.Info("deleted rows", "rows", found, "tab", *tab, "keycol", *keyCol, "keys", fmt.Sprintf("%q", keys))
}

func rename(args []string) {
	var from, to *string
	var apply *bool
	source := parse("rename", args, func(fs *flag.FlagSet) {
		from = fs.String("from", "", "current tab title")
		to = fs.String("to", "", "new tab title")
		apply = fs.Bool("apply", false, "rename the tab; without it the run only reports it")
	}, "from", "to")
	_, sizes, err := source.Layout("sheet")
	if err != nil {
		logging.Fatal("get spreadsheet", "error", err)
	}
	titles := []string{}
	for _, t := range sizes {
		titles = append(titles, t.Title)
	}
	if !slices.Contains(titles, *from) {
		logging.Fatal("the spreadsheet has no such tab", "tab", *from)
	}
	if slices.Contains(titles, *to) {
		logging.Fatal("the spreadsheet already has a tab with that title", "tab", *to)
	}
	if !*apply {
		slog.Info("reporting only, pass --apply to rename", "from", *from, "to", *to)
		return
	}
	if err := source.RenameTab("sheet", *from, *to); err != nil {
		logging.Fatal("rename", "tab", *from, "error", err)
	}
	slog.Info("renamed", "from", *from, "to", *to)
}

func drop(args []string) {
	var tab, columns *string
	var apply *bool
	source := parse("drop", args, func(fs *flag.FlagSet) {
		tab = fs.String("tab", "", "tab title")
		columns = fs.String("columns", "", "column headers to delete, comma-separated")
		apply = fs.Bool("apply", false, "delete the columns; without it the run only reports them")
	}, "tab", "columns")
	all := raw(source, *tab)
	if len(all) == 0 {
		logging.Fatal("the tab has no header row", "tab", *tab)
	}
	names := []string{}
	for _, name := range strings.Split(*columns, ",") {
		name = strings.TrimSpace(name)
		i := slices.Index(all[0], name)
		if i < 0 {
			logging.Fatal("the tab has no such column", "tab", *tab, "column", name)
		}
		filled := 0
		for _, row := range all[1:] {
			if i < len(row) && row[i] != "" {
				filled++
			}
		}
		slog.Info("filled cells", "column", name, "index", i, "filled", filled, "rows", len(all)-1)
		names = append(names, name)
	}
	if !*apply {
		slog.Info("reporting only, pass --apply to delete", "columns", len(names), "tab", *tab)
		return
	}
	if err := source.DropColumns("sheet", *tab, names); err != nil {
		logging.Fatal("delete columns", "tab", *tab, "error", err)
	}
	slog.Info("deleted columns", "tab", *tab, "columns", *columns)
}

func dropTab(args []string) {
	var tab *string
	var apply *bool
	source := parse("drop-tab", args, func(fs *flag.FlagSet) {
		tab = fs.String("tab", "", "tab title")
		apply = fs.Bool("apply", false, "delete the tab; without it the run only reports it")
	}, "tab")
	all := raw(source, *tab)
	if len(all) > 1 {
		logging.Fatal("the tab holds rows beyond its header", "tab", *tab, "rows", len(all)-1)
	}
	if !*apply {
		slog.Info("reporting only, pass --apply to delete the tab", "tab", *tab)
		return
	}
	if err := source.DeleteTab("sheet", *tab); err != nil {
		logging.Fatal("delete tab", "tab", *tab, "error", err)
	}
	slog.Info("deleted tab", "tab", *tab)
}
