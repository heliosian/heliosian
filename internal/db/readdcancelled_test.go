package db

import (
	"net/http"
	"testing"
)

func TestAHostAddsBackSomeoneWhoCancelled(t *testing.T) {
	h := newInviteHarness(t)
	event, _ := h.s.Model().Table("GROUP").Get(h.event)
	ids := h.setup([]Edit{
		{Insert: "MEMBER", Row: map[string]any{"group": event["managed_by"], "person": h.s.Model().PersonOf(rowan), "member": "yes"}},
		{Insert: "PERSON", As: "gone", Row: map[string]any{"source": "guest", "name_long_override": "Gone Guest"}},
		{Insert: "PERSON_EMAIL", Row: map[string]any{"person": "@gone", "address": "gone@example.net", "primary": true, "source": "guest"}},
		{Insert: "MEMBER", Row: map[string]any{"group": h.event, "person": "@gone", "member": "cancelled"}},
	})
	add := map[string]any{"group": h.event, "people": []map[string]string{{"name": "Gone Guest", "email": "gone@example.net"}}}
	if rec := h.do(rowan, http.MethodPost, "/api/do/add-guests", add); rec.Code != http.StatusOK {
		t.Fatalf("adding back: %d %s", rec.Code, rec.Body)
	}
	row, _ := h.s.Model().Table("MEMBER").Find(h.event, ids[1])
	if row["member"] != "yes" {
		t.Errorf("member = %q", row["member"])
	}
}
