package db

import (
	"context"
	"slices"
	"testing"
	"time"
)

func TestACellIsKeptAsALoadReadsIt(t *testing.T) {
	s := sample(t)
	if _, err := writeAs(s, student, Edit{Set: student, Cells: map[string]any{"facts": " Likes tea.\n"}}); err != nil {
		t.Fatal(err)
	}
	if got := mustCell(t, s, student, "facts"); got != "Likes tea." {
		t.Errorf("about-me words are kept as %q", got)
	}
	for _, name := range []string{" ", "\t\n", "\u00a0"} {
		ids, err := writeAs(s, parent, Edit{Insert: "PERSON", Row: map[string]any{"source": "guest", "name_long_override": name}})
		if err != nil {
			t.Fatal(err)
		}
		if got := mustCell(t, s, ids[0], "name_show"); got != "Guest" {
			t.Errorf("a guest named %q shows as %q", name, got)
		}
	}
}

func TestAnInvitationGoesToAGuestNamedWithASpace(t *testing.T) {
	iv, _, recorder, group := queuedInvitations(t)
	ids, err := writeAs(iv.s, parent,
		Edit{Insert: "PERSON", As: "guest", Row: map[string]any{"source": "guest", "name_long_override": " "}},
		Edit{Insert: "PERSON_EMAIL", Row: map[string]any{"person": "@guest", "address": "pat@example.net", "primary": true, "source": "guest"}})
	if err != nil {
		t.Fatal(err)
	}
	apply(t, iv.s, append([]Edit{{Insert: "MEMBER", Row: map[string]any{"group": group, "person": ids[0], "member": "yes"}}},
		invitationEdits(group, staff, "invitation", []string{ids[0]}, time.Now())...))
	iv.sendQueued(context.Background())
	if sent := recorder.Wait(t, 1); !slices.Contains(sent[0].To, "pat@example.net") {
		t.Errorf("the invitation went to %v", sent[0].To)
	}
}

func TestALetterThatPanicsFailsAlone(t *testing.T) {
	iv, _, recorder, group := queuedInvitations(t)
	content := iv.s.Model().Table("CONTENT").All()[0]["id"]
	apply(t, iv.s, queuedMail(map[string]any{"kind": "reminder", "group": group, "from_person": staff, "subject": "Soon", "content": content}, []string{parent}, time.Now()))
	apply(t, iv.s, invitationEdits(group, staff, "invitation", []string{parent}, time.Now()))
	iv.pics = nil
	iv.sendQueued(context.Background())
	recorder.Wait(t, 1)
}
