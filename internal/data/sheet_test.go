package data

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"
	"google.golang.org/api/sheets/v4"
)

type fakeTab struct {
	rows [][]string
	read int
}

func (f *fakeTab) trimmed(rows [][]string) [][]string {
	out := [][]string{}
	for _, row := range rows {
		end := len(row)
		for end > 0 && row[end-1] == "" {
			end--
		}
		out = append(out, row[:end])
	}
	for len(out) > 0 && len(out[len(out)-1]) == 0 {
		out = out[:len(out)-1]
	}
	return out
}

func (f *fakeTab) get(ref string) [][]string {
	var from, to int
	if ref == "" {
		from, to = 1, len(f.rows)
	} else if _, err := fmt.Sscanf(ref, "%d:%d", &from, &to); err != nil {
		cells := [][]string{}
		for _, row := range f.rows {
			cells = append(cells, []string{row[ref[0]-'A']})
		}
		return f.trimmed(cells)
	}
	rows := f.trimmed(f.rows[from-1 : to])
	f.read += len(rows)
	return rows
}

func (f *fakeTab) put(ref string, values [][]any) {
	column, at := 0, 0
	if _, err := fmt.Sscanf(ref[1:], "%d", &at); err != nil {
		panic(err)
	}
	column = int(ref[0] - 'A')
	for i, row := range values {
		for j, cell := range row {
			f.rows[at-1+i][column+j] = fmt.Sprint(cell)
		}
	}
}

func (f *fakeTab) batch(requests []*sheets.Request) {
	for _, r := range requests {
		if r.AppendDimension != nil {
			for range r.AppendDimension.Length {
				f.rows = append(f.rows, make([]string, len(f.rows[0])))
			}
			continue
		}
		f.rows = slices.Delete(f.rows, int(r.DeleteDimension.Range.StartIndex), int(r.DeleteDimension.Range.EndIndex))
	}
}

func (f *fakeTab) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path, err := url.PathUnescape(r.URL.EscapedPath())
	if err != nil {
		panic(err)
	}
	_, ref, _ := strings.Cut(path, "!")
	var answer any = map[string]any{}
	switch {
	case strings.HasSuffix(path, "/values:batchUpdate"):
		var body sheets.BatchUpdateValuesRequest
		json.NewDecoder(r.Body).Decode(&body)
		for _, d := range body.Data {
			_, ref, _ := strings.Cut(d.Range, "!")
			f.put(ref, d.Values)
		}
	case strings.HasSuffix(path, ":batchUpdate"):
		var body sheets.BatchUpdateSpreadsheetRequest
		json.NewDecoder(r.Body).Decode(&body)
		f.batch(body.Requests)
	case r.Method == http.MethodPut:
		var body sheets.ValueRange
		json.NewDecoder(r.Body).Decode(&body)
		f.put(ref, body.Values)
	case strings.Contains(path, "/values/"):
		answer = map[string]any{"values": f.get(ref)}
	default:
		answer = map[string]any{"sheets": []any{map[string]any{"properties": map[string]any{"sheetId": 7, "title": "T", "gridProperties": map[string]any{"rowCount": len(f.rows)}}}}}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(answer)
}

func fakeSheet(t *testing.T, filled, blank int) (*fakeTab, *Sheet) {
	t.Helper()
	tab := &fakeTab{rows: [][]string{{"note", "id", "name"}}}
	for i := range filled {
		tab.rows = append(tab.rows, []string{"", fmt.Sprintf("row%d", i+2), "old"})
	}
	for range blank {
		tab.rows = append(tab.rows, []string{"", "", ""})
	}
	server := httptest.NewServer(tab)
	t.Cleanup(server.Close)
	service, err := sheets.NewService(context.Background(), option.WithEndpoint(server.URL), option.WithoutAuthentication())
	if err != nil {
		t.Fatal(err)
	}
	return tab, &Sheet{service: service, spreadsheets: map[string]string{"app": "s"}}
}

func TestAnInsertLandsAfterTheLastRowWithoutReadingTheTab(t *testing.T) {
	for _, c := range []struct{ filled, blank, most int }{
		{0, 0, 2}, {0, 999, 2}, {5, 0, 7}, {5000, 0, 1001}, {5000, 100, 1001}, {5000, 1000, 5002}, {5000, 2500, 10001},
	} {
		tab, s := fakeSheet(t, c.filled, c.blank)
		if err := s.Insert("app", "T", []map[string]string{{"id": "new1"}, {"id": "new2", "name": "n"}}); err != nil {
			t.Fatal(err)
		}
		last := 1 + c.filled
		if got := tab.rows[last : last+2]; got[0][1] != "new1" || got[1][1] != "new2" || got[1][2] != "n" {
			t.Errorf("%d rows then %d blank: wrote %v after row %d", c.filled, c.blank, got, last)
		}
		if c.filled > 0 && tab.rows[last-1][1] != fmt.Sprintf("row%d", last) {
			t.Errorf("%d rows then %d blank: overwrote the last row with %v", c.filled, c.blank, tab.rows[last-1])
		}
		if tab.read > c.most {
			t.Errorf("%d rows then %d blank: read %d rows", c.filled, c.blank, tab.read)
		}
	}
}

func TestAnInsertKeepsRowsPastABlankRow(t *testing.T) {
	tab, s := fakeSheet(t, 5, 20)
	tab.rows[10] = []string{"by hand", "", ""}
	if err := s.Insert("app", "T", []map[string]string{{"id": "new"}}); err != nil {
		t.Fatal(err)
	}
	if tab.rows[10][0] != "by hand" || tab.rows[11][1] != "new" {
		t.Fatalf("rows 11 and 12 hold %v", tab.rows[10:12])
	}
}

func TestSetsAndDeletesFindTheirRowsByTheKeyColumn(t *testing.T) {
	tab, s := fakeSheet(t, 5, 3)
	tab.rows[2][1] = ""
	if err := s.SetMany("app", "T", "id", map[string]map[string]string{"row4": {"name": "new"}, "row6": {"note": "n"}}); err != nil {
		t.Fatal(err)
	}
	if tab.rows[3][2] != "new" || tab.rows[5][0] != "n" || tab.rows[4][2] != "old" {
		t.Fatalf("set %v", tab.rows)
	}
	if err := s.DeleteMany("app", "T", "id", []string{"row2", "row5"}); err != nil {
		t.Fatal(err)
	}
	if tab.rows[1][1] != "" || tab.rows[2][1] != "row4" || tab.rows[3][1] != "row6" || len(tab.rows) != 7 {
		t.Fatalf("after the deletes %v", tab.rows)
	}
	if err := s.SetMany("app", "T", "id", map[string]map[string]string{"row5": {"name": "x"}}); err == nil {
		t.Fatal("set a row that is gone")
	}
	if err := s.DeleteMany("app", "T", "id", []string{"row5"}); err == nil {
		t.Fatal("deleted a row that is gone")
	}
	if tab.read > 5 {
		t.Fatalf("read %d rows whole", tab.read)
	}
}

func TestKeysDifferingOnlyInCaseNameDifferentRows(t *testing.T) {
	tab, s := fakeSheet(t, 1, 0)
	tab.rows = append(tab.rows, []string{"", "ROW2", "old"}, []string{"", " row9 ", "old"})
	dir := dirWith(t, "id,name\nrow2,old\nROW2,old\n")
	for _, w := range []struct {
		Writer
		app, table string
	}{{s, "app", "T"}, {dir, "apps", "Categories"}} {
		if err := w.SetMany(w.app, w.table, "id", map[string]map[string]string{"row2": {"name": "new"}}); err != nil {
			t.Fatal(err)
		}
		if err := w.SetMany(w.app, w.table, "id", map[string]map[string]string{"row2": {"id": "row3"}}); err != nil {
			t.Fatalf("a key could not be renamed: %v", err)
		}
		if err := w.DeleteMany(w.app, w.table, "id", []string{"row3"}); err != nil {
			t.Fatal(err)
		}
	}
	if len(tab.rows) != 3 || tab.rows[1][1] != "ROW2" || tab.rows[1][2] != "old" {
		t.Fatalf("the sheet holds %v", tab.rows)
	}
	if _, rows, _ := dir.Table("apps", "Categories"); len(rows) != 1 || rows[0]["id"] != "ROW2" || rows[0]["name"] != "old" {
		t.Fatalf("the directory holds %v", rows)
	}
	if err := s.SetMany("app", "T", "id", map[string]map[string]string{"row9": {"name": "new"}}); err != nil {
		t.Fatalf("a padded cell was not found by its key: %v", err)
	}
}

func TestServerErrorsAreRetriedButNotForRemovals(t *testing.T) {
	quota := &googleapi.Error{Code: 429}
	down := &googleapi.Error{Code: 503}
	bad := &googleapi.Error{Code: 400}
	if !refused(quota) || refused(down) || refused(bad) {
		t.Fatal("only a 429 is refused")
	}
	if !unavailable(down) || unavailable(quota) || unavailable(bad) || unavailable(errors.New("plain")) {
		t.Fatal("only a 5xx is unavailable")
	}
	calls := 0
	_, err := callOnce("remove", func(...googleapi.CallOption) (int, error) {
		calls++
		return 0, down
	})
	if !errors.Is(err, down) || calls != 1 {
		t.Fatalf("a removal that met a server error was tried %d times: %v", calls, err)
	}
	calls = 0
	_, err = call("read", func(...googleapi.CallOption) (int, error) {
		calls++
		return 0, bad
	})
	if !errors.Is(err, bad) || calls != 1 {
		t.Fatalf("a bad request was tried %d times: %v", calls, err)
	}
}

func TestABlankKeyFindsTheRowsThatHoldACellPastIt(t *testing.T) {
	tab, s := fakeSheet(t, 3, 0)
	tab.rows[2] = []string{"only a note", "", ""}
	tab.rows = append(tab.rows, []string{"", "", "only a name"})
	if err := s.SetMany("app", "T", "id", map[string]map[string]string{"": {"name": "set"}}); err != nil {
		t.Fatal(err)
	}
	if tab.rows[2][2] != "" || tab.rows[4][2] != "set" {
		t.Fatalf("set %v", tab.rows)
	}
	if err := s.DeleteMany("app", "T", "id", []string{""}); err != nil {
		t.Fatal(err)
	}
	if len(tab.rows) != 4 || tab.rows[2][0] != "only a note" {
		t.Fatalf("after the delete %v", tab.rows)
	}
}
