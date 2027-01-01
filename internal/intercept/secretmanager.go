package intercept

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

const SecretManagerHost = "secretmanager.googleapis.com"

func SecretManager(secret, first string) http.Handler {
	var mu sync.Mutex
	held := []string{base64.StdEncoding.EncodeToString([]byte(first))}
	version := func(i int) map[string]any {
		state := "ENABLED"
		if held[i] == "" {
			state = "DESTROYED"
		}
		return map[string]any{"name": fmt.Sprintf("%s/versions/%d", secret, i+1), "state": state}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		path, ok := strings.CutPrefix(r.URL.Path, "/v1/"+secret)
		n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(path, "/versions/"), ":destroy"))
		switch {
		case ok && path == ":addVersion":
			var sent struct{ Payload struct{ Data string } }
			if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			held = append(held, sent.Payload.Data)
			writeJSON(w, version(len(held)-1))
		case ok && path == "/versions/latest:access" && held[len(held)-1] != "":
			writeJSON(w, map[string]any{"payload": map[string]any{"data": held[len(held)-1]}})
		case ok && path == "/versions":
			versions := []any{}
			for i := len(held) - 1; i >= 0; i-- {
				versions = append(versions, version(i))
			}
			writeJSON(w, map[string]any{"versions": versions})
		case ok && err == nil && strings.HasSuffix(path, ":destroy") && n >= 1 && n <= len(held):
			held[n-1] = ""
			writeJSON(w, version(n-1))
		default:
			http.Error(w, "intercept has no such secret", http.StatusNotFound)
		}
	})
}
