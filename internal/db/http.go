package db

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"mime"
	"net/http"
	"slices"
	"strconv"

	"heliosian/internal/access"
	"heliosian/internal/auth"
	"heliosian/internal/cells"
	"heliosian/internal/mail"
	"heliosian/internal/serve"
	"heliosian/internal/store"
	"heliosian/internal/trace"
)

const (
	batchLimit = 16 << 20
)

type answer struct {
	Now       string                          `json:"now"`
	Query     string                          `json:"query"`
	Result    []string                        `json:"result"`
	Resources map[string]map[string]store.Row `json:"resources"`
}

type answerAll struct {
	Now       string                          `json:"now"`
	Results   map[string][]string             `json:"results"`
	Resources map[string]map[string]store.Row `json:"resources"`
}

func parseAll(kind string, raw []byte) ([]string, []*Query, bool, error) {
	var probe map[string]json.RawMessage
	if kind != "application/json" || json.Unmarshal(raw, &probe) != nil || probe["queries"] == nil {
		return nil, nil, false, nil
	}
	if len(probe) != 1 {
		return nil, nil, true, errors.New("a body with queries has nothing else")
	}
	var named map[string]json.RawMessage
	if err := json.Unmarshal(probe["queries"], &named); err != nil || len(named) == 0 {
		return nil, nil, true, errors.New("queries is an object naming at least one query")
	}
	names := slices.Sorted(maps.Keys(named))
	qs := []*Query{}
	size := 0
	for _, name := range names {
		var text string
		var q *Query
		var err error
		if json.Unmarshal(named[name], &text) == nil {
			q, err = Parse(text)
		} else {
			q, err = ParseJSON(named[name])
		}
		if err != nil {
			return nil, nil, true, fmt.Errorf("queries.%s: %v", name, err)
		}
		if size += q.size; size > maxConditions {
			return nil, nil, true, errConditions
		}
		qs = append(qs, q)
	}
	return names, qs, true, nil
}

func respond(ctx context.Context, w http.ResponseWriter, r *http.Request, root *trace.Span, out any) {
	_, encoding := trace.Start(ctx, "encode")
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(out); err != nil {
		serve.Error(w, r, err)
		return
	}
	encoding.Set("bytes", buf.Len())
	encoding.End()
	answerTrace(w, root)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(buf.Len()))
	if _, err := w.Write(buf.Bytes()); err != nil {
		slog.ErrorContext(r.Context(), "write response", "path", r.URL.Path, "error", err)
	}
}

type written struct {
	Result []string `json:"result"`
}

func body(w http.ResponseWriter, r *http.Request, limit int64) (string, []byte, bool) {
	kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if kind != "application/json" && kind != "text/plain" {
		http.Error(w, "send application/json, or text/plain for the query language", http.StatusUnsupportedMediaType)
		return "", nil, false
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
		return "", nil, false
	}
	if err != nil {
		serve.Error(w, r, err)
		return "", nil, false
	}
	return kind, raw, true
}

const (
	ModeHeader  = "Helios-Mode"
	SpoofHeader = "Helios-Spoof"
	TraceHeader = "Helios-Trace"
)

func traced(r *http.Request) (context.Context, *trace.Span) {
	if r.Header.Get(TraceHeader) == "" {
		return r.Context(), nil
	}
	root := trace.New("request")
	return trace.With(r.Context(), root), root
}

func answerTrace(w http.ResponseWriter, root *trace.Span) {
	if root == nil {
		return
	}
	root.End()
	w.Header().Set("Trace", root.Header())
}

func modelAction[In, Out any](s *Store, tokens auth.Tokens, run func(context.Context, *Model, Env, access.Actor, In) (Out, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m := s.Model()
		env, actor, ok := caller(w, r, m, tokens)
		if !ok {
			return
		}
		var in In
		if !serve.Decode(w, r, &in) {
			return
		}
		out, err := run(r.Context(), m, env, actor, in)
		if err != nil {
			serve.Error(w, r, err)
			return
		}
		serve.Write(w, r, http.StatusOK, out)
	}
}

func formAction[Out any](s *Store, tokens auth.Tokens, limit int64, what string, run func(*http.Request, *Model, Env, access.Actor) (Out, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		env, actor, ok := caller(w, r, s.Model(), tokens)
		if !ok {
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		if err := r.ParseMultipartForm(formMemory); err != nil {
			serve.Error(w, r, access.Invalid("send %s as multipart form data: %v", what, err))
			return
		}
		defer r.MultipartForm.RemoveAll()
		out, err := run(r, s.Model(), env, actor)
		if err != nil {
			serve.Error(w, r, err)
			return
		}
		serve.Write(w, r, http.StatusOK, out)
	}
}

func caller(w http.ResponseWriter, r *http.Request, m *Model, tokens auth.Tokens) (Env, access.Actor, bool) {
	mode, at := r.Header.Get(ModeHeader), tokens.Now()
	token, bearer := auth.Bearer(r)
	real, email := auth.RealEmail(r), auth.Email(r)
	if bearer {
		verified, _, err := tokens.Verify(token)
		if err != nil {
			http.Error(w, "unusable token: "+err.Error(), http.StatusUnauthorized)
			return Env{}, access.Actor{}, false
		}
		real, email = verified, verified
		auth.Identify(r, real, email)
	}
	if mode == "import" && !m.SuperAdmin(real) {
		http.Error(w, "only a super admin runs in import mode", http.StatusForbidden)
		return Env{}, access.Actor{}, false
	}
	if target := r.Header.Get(SpoofHeader); bearer && target != "" {
		if !m.SuperAdmin(real) {
			http.Error(w, "only a super admin may spoof", http.StatusForbidden)
			return Env{}, access.Actor{}, false
		}
		address, _, ok := m.SignedInAs(target)
		if !ok {
			http.Error(w, "nobody in the directory has the address "+target, http.StatusForbidden)
			return Env{}, access.Actor{}, false
		}
		slog.InfoContext(r.Context(), "spoof", "admin", real, "as", address)
		email = address
		auth.Identify(r, real, email)
	}
	viewer := m.SignedIn(email)
	if viewer == "" {
		http.Error(w, "not in the directory", http.StatusForbidden)
		return Env{}, access.Actor{}, false
	}
	return Env{Viewer: viewer, Mode: mode, Now: at}, access.Actor{Email: email, Background: mode == "import"}, true
}

func Register(mux *http.ServeMux, s *Store, pics *Pictures, tokens auth.Tokens) {
	registerDo(mux, s, pics, tokens)
	registerBlobs(mux, s, pics, tokens)
	registerMessages(mux, s, pics, tokens)
	registerExplain(mux, s, tokens)
	mux.HandleFunc("GET /api/openapi.json", openapi)
	mux.HandleFunc("QUERY /api/q", func(w http.ResponseWriter, r *http.Request) {
		ctx, root := traced(r)
		m := s.Model()
		env, _, ok := caller(w, r, m, tokens)
		if !ok {
			return
		}
		kind, raw, ok := body(w, r, QueryLimit)
		if !ok {
			return
		}
		env, done, err := m.Reading(env, len(raw))
		defer done()
		if err != nil {
			serve.Error(w, r, access.Invalid("%v", err))
			return
		}
		_, parsing := trace.Start(ctx, "parse")
		if names, qs, ok, err := parseAll(kind, raw); ok {
			parsing.End()
			if err != nil {
				serve.Error(w, r, access.Invalid("%v", err))
				return
			}
			out := answerAll{Now: env.Now.Format(cells.StampFormat), Results: map[string][]string{}, Resources: map[string]map[string]store.Row{}}
			copied := 0
			for i, result := range m.RunAll(ctx, qs, env) {
				slog.InfoContext(r.Context(), "query", "viewer", env.Viewer, "system", env.System, "name", names[i], "query", qs[i].tree.flat())
				if result.Err != nil {
					if ctx.Err() != nil {
						return
					}
					serve.Error(w, r, access.Invalid("%s: %v", names[i], result.Err))
					return
				}
				out.Results[names[i]] = result.IDs
				if result.repeat {
					continue
				}
				for table, rows := range result.Resources {
					for id, row := range rows {
						if out.Resources[table][id] != nil {
							copied += rowHolds(len(row))
						}
						merge(out.Resources, table, row)
					}
				}
			}
			if err := cmp.Or(env.use.add(copied), env.Sending(out.Resources, slices.Collect(maps.Values(out.Results))...)); err != nil {
				serve.Error(w, r, access.Invalid("%v", err))
				return
			}
			respond(ctx, w, r, root, out)
			return
		}
		var q *Query
		if kind == "text/plain" {
			q, err = Parse(string(raw))
		} else {
			q, err = ParseJSON(raw)
		}
		parsing.End()
		if err != nil {
			serve.Error(w, r, access.Invalid("%v", err))
			return
		}
		slog.InfoContext(r.Context(), "query", "viewer", env.Viewer, "system", env.System, "query", q.tree.flat())
		result := m.Run(ctx, q, env)
		if result.Err != nil {
			if ctx.Err() != nil {
				return
			}
			serve.Error(w, r, access.Invalid("%v", result.Err))
			return
		}
		if err := env.Sending(result.Resources, result.IDs); err != nil {
			serve.Error(w, r, access.Invalid("%v", err))
			return
		}
		out := answer{
			Now:       env.Now.Format(cells.StampFormat),
			Query:     q.String(),
			Result:    result.IDs,
			Resources: result.Resources,
		}
		respond(ctx, w, r, root, out)
	})
	mux.HandleFunc("POST /api/q", func(w http.ResponseWriter, r *http.Request) {
		env, actor, ok := caller(w, r, s.Model(), tokens)
		if !ok {
			return
		}
		kind, raw, ok := body(w, r, batchLimit)
		if !ok {
			return
		}
		if kind != "application/json" {
			http.Error(w, "a write is an application/json batch", http.StatusUnsupportedMediaType)
			return
		}
		b, err := s.Model().ReadBatch(env, raw)
		if err != nil {
			serve.Error(w, r, access.Invalid("%v", err))
			return
		}
		slog.InfoContext(r.Context(), "write", "viewer", env.Viewer, "system", env.System, "writes", len(b.Batch))
		ctx, root := traced(r)
		ids, err := Write(ctx, s, actor, env, b)
		answerTrace(w, root)
		if err != nil {
			serve.Error(w, r, err)
			return
		}
		serve.Write(w, r, http.StatusOK, written{Result: ids})
	})
}

func (m *Model) PersonOf(email string) string {
	row, ok := m.Table("PERSON_EMAIL").Find(mail.Normalize(email), "No")
	if !ok {
		return ""
	}
	return row["person"]
}

// SECURITY: only a directory address signs anyone in. A guest's address must never sign in, here or anywhere:
// guests reach only their event RSVP pages, by the token in the link. Sign-in to every app, the API and MCP all
// pass through this, so looking up guest addresses ("Yes") here lets every guest into everything.
// TestGuestsNeverSignIn holds this.
func (m *Model) SignedIn(email string) string {
	return m.activePerson(m.PersonOf(email))["id"]
}

func (m *Model) activePerson(id string) store.Row {
	if _, ok := m.Shown("PERSON").Get(id); !ok {
		return nil
	}
	p, _ := m.Table("PERSON").Get(id)
	if p["deactivated"] != "" {
		return nil
	}
	if p["hidden"] == "Yes" {
		return nil
	}
	return p
}

func (m *Model) SignedInAs(email string) (string, string, bool) {
	person := m.SignedIn(email)
	if person == "" {
		return "", "", false
	}
	p, _ := m.Shown("PERSON").Get(person)
	return m.addressOf(person), p["name_show"], true
}

func (m *Model) SuperAdmin(email string) bool {
	return m.superAdmin(m.SignedIn(email))
}
