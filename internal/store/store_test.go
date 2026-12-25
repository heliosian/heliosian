package store

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/data"
	"heliosian/internal/testkit/authtest"
)

type counts struct {
	things, uses, report, reportBuilds int
	consents, reportAtConsent          int
}

func consent(_ context.Context, m *counts) error {
	m.consents++
	m.reportAtConsent = m.report
	return nil
}

func noCheck(context.Context, *counts, *counts) error {
	return nil
}

var testChanges = ChangeLog{
	Tab:     "Change Log",
	Columns: []string{"Timestamp", "Actor", "Real Actor", "Action", "Tab", "Key", "Column", "Previous"},
	Row: func(c Change) Row {
		return Row{
			"Timestamp": c.At.Format(time.RFC3339), "Actor": c.Actor, "Real Actor": c.Real, "Action": c.Action,
			"Tab": c.Tab, "Key": c.Row, "Column": c.Column, "Previous": c.Previous,
		}
	},
}

func commit(s *Store[counts], ctx context.Context, actor access.Actor, app string, ops ...Op) error {
	_, err := s.Transact(ctx, actor, func(tx *Tx[counts]) error { return s.Stage(tx, app, ops...) })
	return err
}

func commitAndWait(s *Store[counts], ctx context.Context, actor access.Actor, app string, ops ...Op) error {
	done, err := s.Transact(ctx, actor, func(tx *Tx[counts]) error { return s.Stage(tx, app, ops...) })
	if err != nil || done == nil {
		return err
	}
	<-done
	return nil
}

func count(s *Store[counts], app, tab string, match Row) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := 0
	for _, row := range s.tables[app][tab] {
		if !slices.ContainsFunc(slices.Collect(maps.Keys(match)), func(column string) bool { return row[column] != match[column] }) {
			n++
		}
	}
	return n
}

type fixture struct {
	dir   *data.Dir
	store *Store[counts]
}

func write(t *testing.T, root, app, tab, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, app), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, app, tab+".csv"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func part() Part[counts] {
	return Part[counts]{
		App: "app",
		Tabs: []Tab{
			{Name: "Things", Columns: []string{"id", "Color", "Size"}},
			{Name: "Uses", Columns: []string{"id", "Thing", "By"}},
			{Name: "Events", Columns: []string{"id", "What"}, AppendOnly: true},
		},
		Build: func(_ context.Context, tables Tables, m *counts) error {
			for _, row := range tables["Things"] {
				if row["Color"] == "plaid" {
					return errors.New("plaid is not a color")
				}
			}
			m.things, m.uses = len(tables["Things"]), len(tables["Uses"])
			return nil
		},
		Loaded: func(*counts, time.Duration) {},
	}
}

func reportPart() Part[counts] {
	return Part[counts]{
		App:  "report",
		Tabs: []Tab{{Name: "Notes", Columns: []string{"id"}}},
		Build: func(_ context.Context, tables Tables, m *counts) error {
			m.report = len(tables["Notes"])
			m.reportBuilds++
			return nil
		},
		Loaded: func(*counts, time.Duration) {},
	}
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	root := t.TempDir()
	write(t, root, "app", "Things", "id,Color,Size\nhat,red,small\nboot,black,large\n")
	write(t, root, "app", "Uses", "id,Thing,By\nhat-ann,hat,ann\nhat-bo,hat,bo\nboot-ann,boot,ann\n")
	write(t, root, "app", "Events", "id,What\n1,made\n")
	write(t, root, "app", testChanges.Tab, strings.Join(testChanges.Columns, ",")+"\n")
	write(t, root, "report", "Notes", "id\nfirst\n")
	write(t, root, "report", testChanges.Tab, strings.Join(testChanges.Columns, ",")+"\n")
	dir := &data.Dir{Root: root}
	s, err := New([]Part[counts]{part()}, testChanges, consent, noCheck, dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	return fixture{dir: dir, store: s}
}

func (f fixture) rows(t *testing.T, tab string) []map[string]string {
	t.Helper()
	_, rows, err := f.dir.Table("app", tab)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func (f fixture) log(t *testing.T) []string {
	t.Helper()
	out := []string{}
	for _, row := range f.rows(t, testChanges.Tab) {
		out = append(out, row["Actor"]+"|"+row["Real Actor"]+"|"+row["Action"]+"|"+row["Tab"]+"|"+row["Key"]+"|"+row["Column"]+"|"+row["Previous"])
	}
	return out
}

func equal(t *testing.T, what string, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("%s:\n got %q\nwant %q", what, got, want)
	}
}

func signedIn(email string) context.Context {
	var ctx context.Context
	authtest.Fixed(email, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { ctx = r.Context() })).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	return ctx
}

func TestCommitKeepsPreviousValuesOnly(t *testing.T) {
	f := newFixture(t)
	ctx := signedIn("admin@example.org")
	err := commitAndWait(f.store, ctx, access.Actor{Email: "ann@example.org"}, "app",
		Insert("Things", Row{"id": "cap", "Color": "blue"}),
		Update("Things", "boot", Row{"Color": "brown", "Size": ""}),
		Delete("Uses", "boot-ann"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if m := f.store.Model(); m.things != 3 || m.uses != 2 {
		t.Fatalf("model %v", m)
	}
	equal(t, "change log", f.log(t), []string{
		"ann@example.org|admin@example.org|insert|Things|cap||",
		"ann@example.org|admin@example.org|set|Things|boot|Color|black",
		"ann@example.org|admin@example.org|set|Things|boot|Size|large",
		"ann@example.org|admin@example.org|delete|Uses|boot-ann|By|ann",
		"ann@example.org|admin@example.org|delete|Uses|boot-ann|Thing|boot",
		"ann@example.org|admin@example.org|delete|Uses|boot-ann|id|boot-ann",
	})
	things := f.rows(t, "Things")
	if len(things) != 3 || things[1]["Color"] != "brown" || things[1]["Size"] != "" || things[2]["id"] != "cap" {
		t.Fatalf("sheet %v", things)
	}
}

func TestUpdateMatchingNothingWritesNothing(t *testing.T) {
	f := newFixture(t)
	if err := commitAndWait(f.store, context.Background(), access.System("job"), "app", Update("Things", "sock", Row{"Color": "grey"})); err != nil {
		t.Fatal(err)
	}
	if len(f.rows(t, "Things")) != 2 || len(f.log(t)) != 0 {
		t.Fatal("an update matching nothing wrote something")
	}
}

func TestAppendOnlyIsWrittenNotLogged(t *testing.T) {
	f := newFixture(t)
	if err := commitAndWait(f.store, context.Background(), access.System("job"), "app", Insert("Events", Row{"id": "2", "What": "sent"})); err != nil {
		t.Fatal(err)
	}
	if err := commitAndWait(f.store, context.Background(), access.System("job"), "app", Delete("Events", "1")); err != nil {
		t.Fatal(err)
	}
	if events := f.rows(t, "Events"); len(events) != 1 || events[0]["What"] != "sent" {
		t.Fatalf("sheet %v", events)
	}
	if len(f.log(t)) != 0 {
		t.Fatalf("an append-only tab was logged: %v", f.log(t))
	}
	if err := commitAndWait(f.store, context.Background(), access.System("job"), "app", Update("Events", "2", Row{"What": "bounced"})); err == nil || !strings.Contains(err.Error(), "append-only") {
		t.Fatalf("an edit of an append-only tab was taken: %v", err)
	}
}

func TestCommitAndWaitWaitsItsTurn(t *testing.T) {
	f := newFixture(t)
	release := make(chan struct{})
	f.store.Add(func() { <-release })
	done := make(chan error, 1)
	go func() {
		done <- commitAndWait(f.store, context.Background(), access.System("job"), "app", Insert("Things", Row{"id": "cap"}))
	}()
	select {
	case err := <-done:
		t.Fatalf("returned ahead of earlier queued work: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	if count(f.store, "app", "Things", Row{"id": "cap"}) != 1 {
		t.Fatal("the memory half waited on the queue")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if things := f.rows(t, "Things"); len(things) != 3 || things[2]["id"] != "cap" {
		t.Fatalf("returned before the row was written: %v", things)
	}
}

func TestRefusedWriteIsFatal(t *testing.T) {
	if os.Getenv("STORE_REFUSED_WRITE") == "1" {
		f := newFixture(t)
		commitAndWait(f.store, context.Background(), access.System("job"), "app", Insert("Things", Row{"id": "sock", "Weight": "1"}))
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestRefusedWriteIsFatal$")
	cmd.Env = append(os.Environ(), "STORE_REFUSED_WRITE=1")
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(out), "missing column") {
		t.Fatalf("a refused write did not end the process: %v\n%s", err, out)
	}
}

func TestUnmatchedSheetWriteIsFatal(t *testing.T) {
	if op := os.Getenv("STORE_UNMATCHED_WRITE"); op != "" {
		f := newFixture(t)
		if err := f.dir.DeleteMany("app", "Uses", "Thing", []string{"boot"}); err != nil {
			t.Fatal(err)
		}
		switch op {
		case "update":
			commitAndWait(f.store, context.Background(), access.System("job"), "app", Update("Uses", "boot-ann", Row{"By": "bo"}))
		case "delete":
			commitAndWait(f.store, context.Background(), access.System("job"), "app", Delete("Uses", "boot-ann"))
		}
		return
	}
	for _, op := range []string{"update", "delete"} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestUnmatchedSheetWriteIsFatal$")
		cmd.Env = append(os.Environ(), "STORE_UNMATCHED_WRITE="+op)
		out, err := cmd.CombinedOutput()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(out), "has no row") {
			t.Fatalf("an unmatched %s did not end the process: %v\n%s", op, err, out)
		}
	}
}

func TestRefusedChangeWritesNothing(t *testing.T) {
	f := newFixture(t)
	if err := commitAndWait(f.store, context.Background(), access.Actor{Email: "ann"}, "app", Update("Things", "hat", Row{"Color": "plaid"})); err == nil {
		t.Fatal("a change the model refuses was taken")
	}
	if count(f.store, "app", "Things", Row{"Color": "plaid"}) != 0 || f.rows(t, "Things")[0]["Color"] != "red" || len(f.log(t)) != 0 {
		t.Fatal("a refused change reached memory, the sheet or the log")
	}
}

func TestACellTooLongForASheetIsRefusedBeforeItIsWritten(t *testing.T) {
	f := newFixture(t)
	long := strings.Repeat("é", CellLimit+1)
	err := commitAndWait(f.store, context.Background(), access.Actor{Email: "ann"}, "app", Update("Things", "hat", Row{"Color": long}))
	if err == nil || !strings.Contains(err.Error(), "Things.Color would hold 50001 characters") {
		t.Fatalf("a cell over the limit answered %v", err)
	}
	if count(f.store, "app", "Things", Row{"Color": long}) != 0 || f.rows(t, "Things")[0]["Color"] != "red" || len(f.log(t)) != 0 {
		t.Fatal("a cell over the limit reached memory, the sheet or the log")
	}
	if err := commitAndWait(f.store, context.Background(), access.Actor{Email: "ann"}, "app", Update("Things", "hat", Row{"Color": strings.Repeat("é", CellLimit)})); err != nil {
		t.Fatalf("a cell at the limit was refused: %v", err)
	}
	emoji := strings.Repeat("😀", CellLimit/2)
	if err := commitAndWait(f.store, context.Background(), access.Actor{Email: "ann"}, "app", Update("Things", "hat", Row{"Color": emoji + "😀"})); err == nil || !strings.Contains(err.Error(), "Things.Color would hold 50002 characters") {
		t.Fatalf("a cell of more emoji than a sheet takes answered %v", err)
	}
	if err := commitAndWait(f.store, context.Background(), access.Actor{Email: "ann"}, "app", Update("Things", "hat", Row{"Color": emoji})); err != nil {
		t.Fatalf("a cell of as many emoji as a sheet takes was refused: %v", err)
	}
}

func TestATransactionCommitsEveryStageOrNone(t *testing.T) {
	f := newFixture(t)
	ran, swapped := false, 0
	_, err := f.store.Transact(context.Background(), access.Actor{Email: "ann"}, func(tx *Tx[counts]) error {
		tx.After(func() { ran = true })
		tx.Swapped(func() { swapped = f.store.Model().things })
		if err := f.store.Stage(tx, "app", Insert("Things", Row{"id": "cap"})); err != nil {
			return err
		}
		if f.store.In(tx).things != 3 || f.store.Model().things != 2 {
			t.Errorf("staged %v, current %v", f.store.In(tx), f.store.Model())
		}
		return f.store.Stage(tx, "app", Update("Things", "hat", Row{"Color": "plaid"}))
	})
	if err == nil {
		t.Fatal("a transaction with a refused stage was taken")
	}
	if ran || swapped != 0 || count(f.store, "app", "Things", Row{"id": "cap"}) != 0 || len(f.rows(t, "Things")) != 2 || len(f.log(t)) != 0 {
		t.Fatal("a refused transaction reached memory, the sheet, the log or its after-work")
	}
	done, err := f.store.Transact(context.Background(), access.Actor{Email: "ann"}, func(tx *Tx[counts]) error {
		tx.After(func() { ran = true })
		tx.Swapped(func() { swapped = f.store.Model().things })
		if err := f.store.Stage(tx, "app", Insert("Things", Row{"id": "cap"})); err != nil {
			return err
		}
		return f.store.Stage(tx, "app", Update("Things", "cap", Row{"Color": "blue"}))
	})
	if err != nil {
		t.Fatal(err)
	}
	<-done
	if !ran || swapped != 3 || count(f.store, "app", "Things", Row{"id": "cap", "Color": "blue"}) != 1 {
		t.Fatalf("a transaction's stages did not all land, or its swap work saw %d things, not 3", swapped)
	}
	equal(t, "change log", f.log(t), []string{"ann||insert|Things|cap||", "ann||set|Things|cap|Color|"})
}

func TestATransactionIsCheckedWhole(t *testing.T) {
	f := newFixture(t)
	atMostTwo := func(_ context.Context, _, m *counts) error {
		if m.things > 2 {
			return errors.New("three things")
		}
		return nil
	}
	s, err := New([]Part[counts]{part()}, testChanges, consent, atMostTwo, f.dir, f.dir)
	if err != nil {
		t.Fatal(err)
	}
	done, err := s.Transact(context.Background(), access.Actor{Email: "ann"}, func(tx *Tx[counts]) error {
		if err := s.Stage(tx, "app", Insert("Things", Row{"id": "cap"})); err != nil {
			return err
		}
		return s.Stage(tx, "app", Delete("Things", "boot"))
	})
	if err != nil {
		t.Fatalf("a transaction that ends within the check was refused for a state between its stages: %v", err)
	}
	<-done
	if s.Model().things != 2 || count(s, "app", "Things", Row{"id": "cap"}) != 1 {
		t.Fatalf("after the transaction: %+v", *s.Model())
	}
	if err := commit(s, context.Background(), access.Actor{Email: "ann"}, "app", Insert("Things", Row{"id": "sock"})); err == nil || !strings.Contains(err.Error(), "three things") {
		t.Fatalf("a transaction ending outside the check: %v", err)
	}
}

func reportFixture(t *testing.T) (fixture, *Store[counts]) {
	t.Helper()
	f := newFixture(t)
	s, err := New([]Part[counts]{reportPart(), part()}, testChanges, consent, noCheck, f.dir, f.dir)
	if err != nil {
		t.Fatal(err)
	}
	return f, s
}

func TestACommitRebuildsOnlyThePartItChanged(t *testing.T) {
	f, s := reportFixture(t)
	if m := s.Model(); m.report != 1 || m.reportBuilds != 1 {
		t.Fatalf("loaded %+v", *m)
	}
	if err := commitAndWait(s, context.Background(), access.System("job"), "app", Insert("Things", Row{"id": "cap"})); err != nil {
		t.Fatal(err)
	}
	if m := s.Model(); m.things != 3 || m.report != 1 || m.reportBuilds != 1 {
		t.Fatalf("after a change to another part: %+v", *m)
	}
	if err := commitAndWait(s, context.Background(), access.System("job"), "report", Insert("Notes", Row{"id": "second"})); err != nil {
		t.Fatal(err)
	}
	if m := s.Model(); m.report != 2 || m.reportBuilds != 2 {
		t.Fatalf("after a change to the report's own sheet: %+v", *m)
	}
	if _, rows, _ := f.dir.Table("report", "Notes"); len(rows) != 2 {
		t.Fatalf("the report's sheet holds %v", rows)
	}
}

func TestConsentRunsAfterEveryPart(t *testing.T) {
	_, s := reportFixture(t)
	if m := s.Model(); m.consents != 1 || m.reportAtConsent != 1 {
		t.Fatalf("loaded %+v", *m)
	}
	if err := commitAndWait(s, context.Background(), access.System("job"), "report", Insert("Notes", Row{"id": "second"})); err != nil {
		t.Fatal(err)
	}
	if m := s.Model(); m.consents != 2 || m.reportAtConsent != 2 {
		t.Fatalf("after a change: %+v", *m)
	}
}

func TestConsentThatRefusesRefusesTheWrite(t *testing.T) {
	f := newFixture(t)
	refusing := func(_ context.Context, m *counts) error {
		if m.things > 2 {
			return errors.New("three things")
		}
		return nil
	}
	s, err := New([]Part[counts]{part()}, testChanges, refusing, noCheck, f.dir, f.dir)
	if err != nil {
		t.Fatal(err)
	}
	err = commitAndWait(s, context.Background(), access.System("job"), "app", Insert("Things", Row{"id": "cap"}))
	if err == nil || !strings.Contains(err.Error(), "three things") {
		t.Fatalf("a write the consent step refuses: %v", err)
	}
}

type countingWriter struct {
	*data.Dir
	calls []string
}

func (w *countingWriter) Insert(app, table string, rows []map[string]string) error {
	w.calls = append(w.calls, "insert "+table)
	return w.Dir.Insert(app, table, rows)
}

func (w *countingWriter) SetMany(app, table, keyColumn string, cells map[string]map[string]string) error {
	w.calls = append(w.calls, "setmany "+table)
	return w.Dir.SetMany(app, table, keyColumn, cells)
}

func (w *countingWriter) DeleteMany(app, table, keyColumn string, keys []string) error {
	w.calls = append(w.calls, "delete "+table)
	return w.Dir.DeleteMany(app, table, keyColumn, keys)
}

func TestConsecutiveDeletesAreOneCall(t *testing.T) {
	f := newFixture(t)
	writer := &countingWriter{Dir: f.dir}
	s, err := New([]Part[counts]{part()}, testChanges, consent, noCheck, f.dir, writer)
	if err != nil {
		t.Fatal(err)
	}
	err = commitAndWait(s, context.Background(), access.System("job"), "app",
		Delete("Uses", "boot-ann"),
		Delete("Uses", "hat-ann"),
		Delete("Uses", "hat-bo"),
	)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "calls", writer.calls, []string{"delete Uses", "insert Change Log"})
	if rows := f.rows(t, "Uses"); len(rows) != 0 {
		t.Fatalf("uses left: %v", rows)
	}
}

func TestWritesToOneTabAreBatched(t *testing.T) {
	f := newFixture(t)
	writer := &countingWriter{Dir: f.dir}
	s, err := New([]Part[counts]{part()}, testChanges, consent, noCheck, f.dir, writer)
	if err != nil {
		t.Fatal(err)
	}
	err = commitAndWait(s, context.Background(), access.System("job"), "app",
		Insert("Things", Row{"id": "cap"}),
		Insert("Things", Row{"id": "sock"}),
		Update("Things", "hat", Row{"Color": "green"}),
		Update("Things", "boot", Row{"Size": "small"}),
		Update("Things", "hat", Row{"Size": "large"}),
		Update("Things", "cap", Row{"Color": "blue"}),
		Delete("Uses", "boot-ann"),
	)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "calls", writer.calls, []string{"insert Things", "setmany Things", "delete Uses", "insert Change Log"})
	got := []string{}
	for _, row := range f.rows(t, "Things") {
		got = append(got, row["id"]+"|"+row["Color"]+"|"+row["Size"])
	}
	equal(t, "sheet", got, []string{"hat|green|large", "boot|black|small", "cap|blue|", "sock||"})
}

func TestWaitingCommitsAreWrittenTogether(t *testing.T) {
	f := newFixture(t)
	writer := &countingWriter{Dir: f.dir}
	s, err := New([]Part[counts]{part()}, testChanges, consent, noCheck, f.dir, writer)
	if err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	s.Add(func() { <-release })
	dones := []<-chan struct{}{}
	for _, ops := range [][]Op{
		{Insert("Things", Row{"id": "cap"}), Insert("Uses", Row{"id": "cap-cy", "Thing": "cap", "By": "cy"})},
		{Insert("Things", Row{"id": "sock"}), Insert("Uses", Row{"id": "sock-cy", "Thing": "sock", "By": "cy"})},
		{Update("Things", "hat", Row{"Color": "green"})},
	} {
		done, err := s.Transact(context.Background(), access.System("job"), func(tx *Tx[counts]) error { return s.Stage(tx, "app", ops...) })
		if err != nil {
			t.Fatal(err)
		}
		dones = append(dones, done)
	}
	close(release)
	for _, done := range dones {
		<-done
	}
	equal(t, "calls", writer.calls, []string{"insert Things", "insert Uses", "setmany Things", "insert Change Log"})
	things, uses := []string{}, []string{}
	for _, row := range f.rows(t, "Things") {
		things = append(things, row["id"]+"|"+row["Color"])
	}
	for _, row := range f.rows(t, "Uses") {
		uses = append(uses, row["Thing"]+"|"+row["By"])
	}
	equal(t, "things", things, []string{"hat|green", "boot|black", "cap|", "sock|"})
	equal(t, "uses", uses, []string{"hat|ann", "hat|bo", "boot|ann", "cap|cy", "sock|cy"})
	if n := len(f.log(t)); n != 5 {
		t.Fatalf("the change log holds %d entries", n)
	}
}

func TestBatchingReachesPastOtherTabs(t *testing.T) {
	for _, c := range []struct {
		name   string
		ops    []Op
		calls  []string
		things []string
		uses   []string
	}{
		{
			name: "interleaved tabs collapse to one call each",
			ops: []Op{
				Insert("Things", Row{"id": "cap"}), Insert("Uses", Row{"id": "hat-cy", "Thing": "hat", "By": "cy"}),
				Insert("Things", Row{"id": "sock"}), Insert("Uses", Row{"id": "boot-cy", "Thing": "boot", "By": "cy"}),
				Update("Things", "hat", Row{"Color": "green"}), Insert("Things", Row{"id": "scarf"}),
				Update("Things", "boot", Row{"Color": "brown"}),
			},
			calls:  []string{"insert Things", "insert Uses", "setmany Things", "insert Change Log"},
			things: []string{"hat|green", "boot|brown", "cap|", "sock|", "scarf|"},
			uses:   []string{"hat|ann", "hat|bo", "boot|ann", "hat|cy", "boot|cy"},
		},
		{
			name:   "a delete holds back a later insert of the row it matched",
			ops:    []Op{Insert("Things", Row{"id": "cap"}), Delete("Things", "cap"), Insert("Things", Row{"id": "cap", "Color": "blue"})},
			calls:  []string{"insert Things", "delete Things", "insert Things", "insert Change Log"},
			things: []string{"hat|red", "boot|black", "cap|blue"},
			uses:   []string{"hat|ann", "hat|bo", "boot|ann"},
		},
		{
			name:   "a row naming another tab's new row waits for it",
			ops:    []Op{Insert("Uses", Row{"id": "hat-cy", "Thing": "hat", "By": "cy"}), Insert("Things", Row{"id": "newt"}), Insert("Uses", Row{"id": "newt-cy", "Thing": "newt", "By": "cy"})},
			calls:  []string{"insert Uses", "insert Things", "insert Uses", "insert Change Log"},
			things: []string{"hat|red", "boot|black", "newt|"},
			uses:   []string{"hat|ann", "hat|bo", "boot|ann", "hat|cy", "newt|cy"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			writer := &countingWriter{Dir: f.dir}
			s, err := New([]Part[counts]{part()}, testChanges, consent, noCheck, f.dir, writer)
			if err != nil {
				t.Fatal(err)
			}
			if err := commitAndWait(s, context.Background(), access.System("job"), "app", c.ops...); err != nil {
				t.Fatal(err)
			}
			equal(t, "calls", writer.calls, c.calls)
			things, uses := []string{}, []string{}
			for _, row := range f.rows(t, "Things") {
				things = append(things, row["id"]+"|"+row["Color"])
			}
			for _, row := range f.rows(t, "Uses") {
				uses = append(uses, row["Thing"]+"|"+row["By"])
			}
			equal(t, "things", things, c.things)
			equal(t, "uses", uses, c.uses)
		})
	}
}

type pausedSource struct {
	*data.Dir
	pause   *atomic.Bool
	reading chan struct{}
	release chan struct{}
}

func (p pausedSource) Tabs(ctx context.Context, app string, tables, headers []string) (map[string]data.Tab, error) {
	if p.pause.Load() {
		p.reading <- struct{}{}
		<-p.release
	}
	return p.Dir.Tabs(ctx, app, tables, headers)
}

func TestACommitDuringARefreshIsKeptAndTheRefreshSwaps(t *testing.T) {
	f := newFixture(t)
	paused := pausedSource{Dir: f.dir, pause: &atomic.Bool{}, reading: make(chan struct{}), release: make(chan struct{})}
	s, err := New([]Part[counts]{part()}, testChanges, consent, noCheck, paused, f.dir)
	if err != nil {
		t.Fatal(err)
	}
	paused.pause.Store(true)
	if err := f.dir.DeleteMany("app", "Uses", "By", []string{"bo"}); err != nil {
		t.Fatal(err)
	}
	s.Refresh()
	<-paused.reading
	if err := commit(s, context.Background(), access.Actor{Email: "ann"}, "app", Insert("Things", Row{"id": "cap"})); err != nil {
		t.Fatal(err)
	}
	close(paused.release)
	s.Flush()
	if count(s, "app", "Things", Row{"id": "cap"}) != 1 || s.Model().things != 3 {
		t.Fatal("a refresh read before the commit put the older sheet back")
	}
	if s.Model().uses != 2 {
		t.Fatal("a refresh a commit landed in did not swap its read in")
	}
	if len(f.rows(t, "Things")) != 3 {
		t.Fatalf("the sheet after the refresh: %v", f.rows(t, "Things"))
	}
}

func TestARefreshReportsTheRowsTheSheetChanged(t *testing.T) {
	f := newFixture(t)
	seen := []string{}
	p := part()
	p.Refreshed = func(tab string, before, after Row) {
		seen = append(seen, tab+" "+before["id"]+" -> "+after["id"])
	}
	s, err := New([]Part[counts]{p}, testChanges, consent, noCheck, f.dir, f.dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := commitAndWait(s, context.Background(), access.Actor{Email: "ann"}, "app", Insert("Things", Row{"id": "cap"})); err != nil {
		t.Fatal(err)
	}
	if err := f.dir.Insert("app", "Things", []map[string]string{{"id": "sock"}}); err != nil {
		t.Fatal(err)
	}
	if err := f.dir.DeleteMany("app", "Uses", "By", []string{"bo"}); err != nil {
		t.Fatal(err)
	}
	s.Refresh()
	s.Flush()
	equal(t, "refreshed rows", seen, []string{"Things  -> sock", "Uses hat-bo -> "})
}

func TestARefreshRebuildsOnlyThePartsWhoseSheetsChanged(t *testing.T) {
	f := newFixture(t)
	app, report := part(), reportPart()
	appBuilds := 0
	build := app.Build
	app.Build = func(ctx context.Context, tables Tables, m *counts) error {
		appBuilds++
		return build(ctx, tables, m)
	}
	s, err := New([]Part[counts]{app, report}, testChanges, consent, noCheck, f.dir, f.dir)
	if err != nil {
		t.Fatal(err)
	}
	refresh := func() *counts {
		t.Helper()
		s.Refresh()
		s.Flush()
		return s.Model()
	}
	loaded := s.Model()
	if m := refresh(); m != loaded || appBuilds != 1 || m.reportBuilds != 1 {
		t.Fatalf("a refresh of unchanged sheets rebuilt: same model %v, app built %d times, report %d", m == loaded, appBuilds, m.reportBuilds)
	}
	if err := f.dir.Insert("report", "Notes", []map[string]string{{"id": "second"}}); err != nil {
		t.Fatal(err)
	}
	if m := refresh(); appBuilds != 1 || m.reportBuilds != 2 || m.report != 2 {
		t.Fatalf("a new note rebuilt app %d times and report %d times, report %d", appBuilds, m.reportBuilds, m.report)
	}
	if err := f.dir.Insert("app", "Things", []map[string]string{{"id": "sock"}}); err != nil {
		t.Fatal(err)
	}
	if m := refresh(); appBuilds != 2 || m.reportBuilds != 2 || m.things != 3 {
		t.Fatalf("a new thing rebuilt app %d times and report %d times, things %d", appBuilds, m.reportBuilds, m.things)
	}
}

func TestARefreshThatCannotTakeACommitKeepsTheModel(t *testing.T) {
	f := newFixture(t)
	paused := pausedSource{Dir: f.dir, pause: &atomic.Bool{}, reading: make(chan struct{}), release: make(chan struct{})}
	atMostThree := func(_ context.Context, _, m *counts) error {
		if m.things > 3 {
			return errors.New("four things")
		}
		return nil
	}
	s, err := New([]Part[counts]{part()}, testChanges, consent, atMostThree, paused, f.dir)
	if err != nil {
		t.Fatal(err)
	}
	paused.pause.Store(true)
	s.Refresh()
	<-paused.reading
	if err := f.dir.Insert("app", "Things", []map[string]string{{"id": "sock"}}); err != nil {
		t.Fatal(err)
	}
	if err := commit(s, context.Background(), access.Actor{Email: "ann"}, "app", Insert("Things", Row{"id": "cap"})); err != nil {
		t.Fatal(err)
	}
	paused.release <- struct{}{}
	s.Flush()
	if m := s.Model(); m.things != 3 {
		t.Fatalf("a refresh the commit could not be replayed on swapped in: %+v", *m)
	}
	select {
	case <-s.Refreshed():
		t.Fatal("a refresh that did not swap counted as the first")
	default:
	}
}

func TestACommitHeldOverARefreshIsKept(t *testing.T) {
	f := newFixture(t)
	if err := f.dir.DeleteMany("app", "Uses", "By", []string{"bo"}); err != nil {
		t.Fatal(err)
	}
	entered, hold := make(chan struct{}), make(chan struct{})
	committed := make(chan error, 1)
	go func() {
		_, err := f.store.Transact(context.Background(), access.Actor{Email: "ann"}, func(tx *Tx[counts]) error {
			close(entered)
			<-hold
			return f.store.Stage(tx, "app", Insert("Things", Row{"id": "cap"}))
		})
		committed <- err
	}()
	<-entered
	f.store.Refresh()
	time.Sleep(50 * time.Millisecond)
	close(hold)
	if err := <-committed; err != nil {
		t.Fatal(err)
	}
	f.store.Flush()
	if count(f.store, "app", "Things", Row{"id": "cap"}) != 1 || f.store.Model().uses != 2 {
		t.Fatal("a refresh waiting out a commit put the older sheet back")
	}
}

func TestAWriteWaitingBehindARefreshIsKept(t *testing.T) {
	f := newFixture(t)
	if err := f.dir.DeleteMany("app", "Uses", "By", []string{"bo"}); err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	f.store.Add(func() { <-release })
	f.store.Refresh()
	if err := commit(f.store, context.Background(), access.Actor{Email: "ann"}, "app", Insert("Things", Row{"id": "cap"})); err != nil {
		t.Fatal(err)
	}
	close(release)
	f.store.Flush()
	if count(f.store, "app", "Things", Row{"id": "cap"}) != 1 || f.store.Model().uses != 2 {
		t.Fatal("a refresh ahead of a commit's write put the older sheet back")
	}
	if len(f.rows(t, "Things")) != 3 {
		t.Fatalf("the sheet after the refresh: %v", f.rows(t, "Things"))
	}
}

func TestRefreshedClosesWithTheFirstRefreshDespiteWrites(t *testing.T) {
	f := newFixture(t)
	release := make(chan struct{})
	f.store.Add(func() { <-release })
	f.store.Refresh()
	if err := commit(f.store, context.Background(), access.Actor{Email: "ann"}, "app", Insert("Things", Row{"id": "cap"})); err != nil {
		t.Fatal(err)
	}
	close(release)
	f.store.Flush()
	select {
	case <-f.store.Refreshed():
	default:
		t.Fatal("a refresh with a write waiting behind it did not count")
	}
}

func TestARefreshSwapsEveryPartOrNone(t *testing.T) {
	f, s := reportFixture(t)
	if err := f.dir.DeleteMany("app", "Uses", "By", []string{"bo"}); err != nil {
		t.Fatal(err)
	}
	if err := f.dir.Insert("report", "Notes", []map[string]string{{"id": "second"}}); err != nil {
		t.Fatal(err)
	}
	s.Refresh()
	s.Flush()
	if m := s.Model(); m.uses != 2 || m.report != 2 {
		t.Fatalf("a refresh missed a part: %+v", *m)
	}
	if err := f.dir.Insert("report", "Notes", []map[string]string{{"id": "third"}}); err != nil {
		t.Fatal(err)
	}
	if err := f.dir.DeleteMany("app", "Uses", "By", []string{"ann"}); err != nil {
		t.Fatal(err)
	}
	if err := f.dir.SetMany("app", "Things", "id", map[string]Row{"hat": {"Color": "plaid"}}); err != nil {
		t.Fatal(err)
	}
	s.Refresh()
	s.Flush()
	if m := s.Model(); m.uses != 2 || m.report != 2 {
		t.Fatalf("a refresh one part refused swapped the others in: %+v", *m)
	}
}
