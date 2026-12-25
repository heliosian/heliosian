package mail

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAnUnsignedCallIsNotUnpacked(t *testing.T) {
	const size = 6 << 20
	r := httptest.NewRequest(http.MethodPost, "/hooks/mail/mime", strings.NewReader(`{"a":[`+strings.Repeat("{},", size/3)+`{}]}`))
	r.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, ok := Notification(rec, r, "key")
	runtime.ReadMemStats(&after)
	if ok || rec.Code != http.StatusNotAcceptable {
		t.Errorf("answers %v %d", ok, rec.Code)
	}
	if took := after.TotalAlloc - before.TotalAlloc; took > 6*size {
		t.Errorf("a call of %d bytes takes %d", size, took)
	}
}

func TestACallIsReadAsAFormOrJSON(t *testing.T) {
	stamp := strconv.FormatInt(time.Now().Unix(), 10)
	sig := mailgunSignature("key", stamp, "tok")
	want := Received{signature: signature{Timestamp: stamp, Token: "tok", Signature: sig}, Recipient: "jays@loop.example.org", Sender: "rowan@example.org", From: "Rowan <rowan@example.org>", Subject: "Field trip", Message: "Subject: Field trip\r\n\r\nHi\r\n"}
	form := url.Values{"timestamp": {stamp}, "token": {"tok"}, "signature": {sig}, "recipient": {want.Recipient}, "sender": {want.Sender}, "From": {want.From}, "Subject": {want.Subject}, "body-mime": {want.Message}, "Received": {"by mx"}}
	body := `{"timestamp":"` + stamp + `","token":"tok","signature":"` + sig + `","recipient":"jays@loop.example.org","sender":"rowan@example.org","From":"Rowan <rowan@example.org>","Subject":"Field trip","body-mime":"Subject: Field trip\r\n\r\nHi\r\n","message-headers":[["To","jays"]]}`
	for kind, sent := range map[string]string{"application/x-www-form-urlencoded": form.Encode(), "application/json": body} {
		r := httptest.NewRequest(http.MethodPost, "/hooks/mail/mime", strings.NewReader(sent))
		r.Header.Set("Content-Type", kind)
		if got, ok := Notification(httptest.NewRecorder(), r, "key"); !ok || got != want {
			t.Errorf("%s: %v %+v", kind, ok, got)
		}
	}
}
