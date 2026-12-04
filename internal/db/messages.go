package db

import (
	"context"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"heliosian/internal/auth"
	"heliosian/internal/blob"
	"heliosian/internal/mail"
	"heliosian/internal/serve"
	"heliosian/internal/store"
)

const messagePath = "/api/message"

type messageArchive struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

func (m *Model) messageArchives(env Env) []messageArchive {
	read := m.newRun(env)
	groups, _ := Lookup("GROUP")
	effective, _ := Lookup("EFFECTIVE_MEMBER")
	person, _ := effective.Column("person")
	archives := []messageArchive{}
	for _, member := range m.generated(effective).by[person.Name][indexKey(person, env.Viewer)] {
		group, ok := m.Table("GROUP").Get(member["group"])
		if !ok || !groupOpen(group) || read.readable(groups, group) {
			continue
		}
		if group["slug"] == "" && !slices.ContainsFunc(m.Table("MESSAGE").Referencing("group", group["id"]), func(post store.Row) bool {
			return receivedPost(post) && post["state"] == postSent
		}) {
			continue
		}
		archives = append(archives, messageArchive{ID: group["id"], Name: group["name"], Slug: group["slug"]})
	}
	return archives
}

type messageSummary struct {
	ID          string `json:"id"`
	Subject     string `json:"subject"`
	FromPerson  string `json:"from_person"`
	FromAddress string `json:"from_address"`
	Created     string `json:"created"`
	State       string `json:"state"`
	Detail      string `json:"detail,omitempty"`
}

type messageAccess struct {
	member  bool
	manager bool
}

func (a messageAccess) sees(post store.Row) bool {
	return receivedPost(post) && (a.manager || a.member && post["state"] == postSent)
}

func (m *Model) messageAccess(ctx context.Context, env Env, id string) (messageAccess, error) {
	group, ok := m.Table("GROUP").Get(id)
	if !ok || !groupOpen(group) {
		return messageAccess{}, nil
	}
	query, err := Parse(`(from GROUP @g (where (= id ` + strconv.Quote(id) + `) (runs_list @g)) (columns id))`)
	if err != nil {
		return messageAccess{}, err
	}
	result := m.Run(ctx, query, env)
	return messageAccess{
		manager: m.runsGroup(id, env.Viewer) || len(result.IDs) != 0,
		member:  m.effectivelyIn(id, env.Viewer),
	}, result.Err
}

func registerMessages(mux *http.ServeMux, s *Store, pics *Pictures, tokens auth.Tokens) {
	mux.HandleFunc("GET "+messagePath+"/archives", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		m := s.Model()
		env, _, ok := caller(w, r, m, tokens)
		if ok {
			serve.Write(w, r, http.StatusOK, m.messageArchives(env))
		}
	})
	mux.HandleFunc("GET "+messagePath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		m := s.Model()
		env, _, ok := caller(w, r, m, tokens)
		if !ok {
			return
		}
		group := r.URL.Query().Get("group")
		access, err := m.messageAccess(r.Context(), env, group)
		if err != nil {
			serve.Error(w, r, err)
			return
		}
		if !access.manager && !access.member {
			http.NotFound(w, r)
			return
		}
		posts := []messageSummary{}
		read := m.newRun(env)
		for _, p := range m.Table("MESSAGE").Referencing("group", group) {
			if !access.sees(p) {
				continue
			}
			post := messageSummary{ID: p["id"], Subject: p["subject"],
				FromAddress: p["from_address"], Created: p["created"], State: p["state"]}
			if readable(read, "PERSON", p["from_person"]) {
				post.FromPerson = p["from_person"]
			}
			if access.manager {
				post.Detail = p["detail"]
			}
			posts = append(posts, post)
		}
		slices.SortStableFunc(posts, func(a, b messageSummary) int {
			return strings.Compare(b.Created, a.Created)
		})
		serve.Write(w, r, http.StatusOK, posts)
	})
	show := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		m := s.Model()
		env, _, ok := caller(w, r, m, tokens)
		if !ok {
			return
		}
		id := r.PathValue("id")
		post, ok := m.Table("MESSAGE").Get(id)
		if !ok || !receivedPost(post) {
			http.NotFound(w, r)
			return
		}
		access, err := m.messageAccess(r.Context(), env, post["group"])
		if err != nil {
			serve.Error(w, r, err)
			return
		}
		if !access.sees(post) {
			http.NotFound(w, r)
			return
		}
		content, ok := m.Table("CONTENT").Get(post["content"])
		if !ok || content["mime"] != mailType {
			http.NotFound(w, r)
			return
		}
		raw, _, err := pics.bucket.Get(r.Context(), content["blob"])
		if errors.Is(err, blob.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			serve.Error(w, r, err)
			return
		}
		if part := r.PathValue("part"); part != "" {
			writeMessageAttachment(w, r, id, part, raw)
			return
		}
		view, err := mail.MessageView(raw, messagePath+"/"+id+"/part/")
		if err != nil {
			unreadableMessage(w, r, id, err)
			return
		}
		serve.Write(w, r, http.StatusOK, view)
	}
	mux.HandleFunc("GET "+messagePath+"/{id}", show)
	mux.HandleFunc("GET "+messagePath+"/{id}/part/{part}", show)
}

func writeMessageAttachment(w http.ResponseWriter, r *http.Request, id, part string, raw []byte) {
	number, err := strconv.Atoi(part)
	if err != nil || number < 1 {
		http.NotFound(w, r)
		return
	}
	attachment, imageType, data, err := mail.MessageAttachment(raw, number)
	if err != nil {
		unreadableMessage(w, r, id, err)
		return
	}
	if attachment.Part == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Add("Content-Security-Policy", "sandbox")
	if r.URL.Query().Has("inline") {
		if imageType == "" || http.DetectContentType(data) != imageType {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", imageType)
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": attachment.Name}))
	}
	w.Write(data)
}

func unreadableMessage(w http.ResponseWriter, r *http.Request, id string, err error) {
	slog.WarnContext(r.Context(), "mail message could not be read", "message", id, "error", err)
	http.Error(w, "This email could not be read.", http.StatusUnprocessableEntity)
}
