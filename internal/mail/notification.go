package mail

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	maxNotification  = 40 << 20
	maxDeliveryEvent = 1 << 20
)

type signature struct {
	Timestamp string `json:"timestamp"`
	Token     string `json:"token"`
	Signature string `json:"signature"`
}

type DeliveryEvent struct {
	Event     string            `json:"event"`
	Timestamp float64           `json:"timestamp"`
	Severity  string            `json:"severity"`
	Recipient string            `json:"recipient"`
	Reason    string            `json:"reason"`
	Variables map[string]string `json:"user-variables"`
	Status    struct {
		Message     string `json:"message"`
		Description string `json:"description"`
	} `json:"delivery-status"`
}

func Notification(w http.ResponseWriter, r *http.Request, key string) (map[string]string, bool) {
	fields, err := notificationFields(w, r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return nil, false
	}
	if !signed(w, r, key, signature{Timestamp: fields["timestamp"], Token: fields["token"], Signature: fields["signature"]}) {
		return nil, false
	}
	return fields, true
}

func Delivery(w http.ResponseWriter, r *http.Request, key string) (DeliveryEvent, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxDeliveryEvent))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return DeliveryEvent{}, false
	}
	var call struct {
		Signature signature     `json:"signature"`
		Data      DeliveryEvent `json:"event-data"`
	}
	if err := json.Unmarshal(body, &call); err != nil {
		http.Error(w, "bad request body", http.StatusBadRequest)
		return DeliveryEvent{}, false
	}
	if !signed(w, r, key, call.Signature) {
		return DeliveryEvent{}, false
	}
	return call.Data, true
}

func notificationFields(w http.ResponseWriter, r *http.Request) (map[string]string, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxNotification)
	fields := map[string]string{}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		var raw map[string]any
		if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
			return nil, err
		}
		for k, v := range raw {
			if s, ok := v.(string); ok {
				fields[strings.ToLower(k)] = s
			}
		}
		return fields, nil
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(maxNotification); err != nil {
			return nil, err
		}
	} else if err := r.ParseForm(); err != nil {
		return nil, err
	}
	for k, v := range r.Form {
		if len(v) > 0 {
			fields[strings.ToLower(k)] = v[0]
		}
	}
	return fields, nil
}

func signed(w http.ResponseWriter, r *http.Request, key string, sig signature) bool {
	if err := verify(key, sig, time.Now()); err != nil {
		slog.WarnContext(r.Context(), "mailgun call refused", "path", r.URL.Path, "error", err)
		http.Error(w, "signature", http.StatusNotAcceptable)
		return false
	}
	return true
}

func mailgunSignature(key, timestamp, token string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(timestamp + token))
	return hex.EncodeToString(mac.Sum(nil))
}

func verify(key string, sig signature, now time.Time) error {
	if key == "" {
		return fmt.Errorf("mail: no mailgun signing key")
	}
	if sig.Timestamp == "" || sig.Token == "" || sig.Signature == "" {
		return fmt.Errorf("mail: mailgun signature fields missing")
	}
	at, err := strconv.ParseInt(sig.Timestamp, 10, 64)
	if err != nil {
		return fmt.Errorf("mail: mailgun timestamp: %w", err)
	}
	if d := now.Unix() - at; d > 900 || d < -900 {
		return fmt.Errorf("mail: mailgun timestamp is %d seconds off", d)
	}
	if subtle.ConstantTimeCompare([]byte(mailgunSignature(key, sig.Timestamp, sig.Token)), []byte(strings.ToLower(sig.Signature))) != 1 {
		return fmt.Errorf("mail: mailgun signature does not match")
	}
	return nil
}
