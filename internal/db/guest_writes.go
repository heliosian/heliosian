package db

import (
	"context"
	"net/http"
	"slices"

	"heliosian/internal/access"
	"heliosian/internal/mail"
	"heliosian/internal/store"
)

func guestPersonEdits(as, name, address string, child bool) []Edit {
	row := map[string]any{"source": "guest"}
	if name != "" {
		row["name_long_override"] = name
	}
	if child {
		row["child"] = true
	}
	edits := []Edit{{Insert: "PERSON", As: as, Row: row}}
	if address != "" {
		edits = append(edits, Edit{Insert: "PERSON_EMAIL", Row: map[string]any{"person": "@" + as, "address": address, "primary": true, "source": "guest"}})
	}
	return edits
}

func guestFamilyEdits(people []string) []Edit {
	edits := []Edit{
		{Insert: "GROUP", As: "family", Row: map[string]any{"kind": "family", "status": "open", "consent": "listed", "address_consent": "withheld", "phone_consent": "withheld", "posting": "none", "replying": "none"}},
		{Set: "@family", Cells: map[string]any{"managed_by": "@family", "visible_to": "@family", "members_visible_to": "@family"}},
	}
	for _, p := range people {
		edits = append(edits, Edit{Insert: "MEMBER", Row: map[string]any{"group": "@family", "person": p, "member": "yes"}})
	}
	return edits
}

func stageGuestBuyer(s *Store, tx *store.Tx[Model], env Env, address, name, label string) (string, error) {
	if row, ok := s.In(tx).Table("PERSON_EMAIL").Find(address, "Yes"); ok {
		return row["person"], nil
	}
	ids, err := stageEdits(s, tx, env, guestPersonEdits("buyer", name, address, false), label, true)
	if err != nil {
		return "", err
	}
	return ids[0], nil
}

type removeGuestAsk struct {
	Group  string `json:"group"`
	Person string `json:"person"`
}

func (iv *Invitations) removeGuest(ctx context.Context, _ *Model, env Env, actor access.Actor, ask removeGuestAsk) (sentAnswer, error) {
	var written []string
	_, err := iv.s.Transact(ctx, actor, func(tx *store.Tx[Model]) error {
		m := iv.s.In(tx)
		g, err := m.guestList(ctx, env, ask.Group)
		if err != nil {
			return err
		}
		written, err = stageGuestRemoval(iv.s, tx, env, g, ask.Person)
		return err
	})
	return sentAnswer{Result: written}, err
}

func stageGuestRemoval(s *Store, tx *store.Tx[Model], env Env, g store.Row, person string) ([]string, error) {
	m := s.In(tx)
	row, exists := m.Table("MEMBER").Find(g["id"], person)
	column := "member"
	state := "excluded"
	if g["kind"] == "activity" {
		if row["member"] == "yes" {
			return nil, access.Refuse(http.StatusConflict, "cancel the sign-up in hca-team to leave the guest list")
		}
		column = "invited"
	} else {
		if exists {
			if err := m.Authorize(env, Change{Table: "MEMBER", Old: row}); err != nil {
				return nil, err
			}
		}
		runs, err := m.passes(tx.Context(), Env{Viewer: env.Viewer, Now: env.Now}, "GROUP", g["id"], "(runs_list @row)")
		if err != nil {
			return nil, err
		}
		if !runs && row["member"] != "excluded" {
			state = "cancelled"
		}
	}
	edit := Edit{Insert: "MEMBER", Row: map[string]any{"group": g["id"], "person": person, column: state, "added_by": env.Viewer, "added": stamp(env.Now)}}
	if exists {
		edit = Edit{Set: row["id"], Cells: map[string]any{column: state}}
		if column == "invited" && row["guest_of"] != "" {
			runs, err := m.passes(tx.Context(), Env{Viewer: env.Viewer, Now: env.Now}, "GROUP", g["id"], "(runs_list @row)")
			if err != nil {
				return nil, err
			}
			if runs || row["guest_of"] != env.Viewer {
				edit.Cells["guest_of"] = ""
			}
		}
	}
	edits := []Edit{}
	if g["kind"] != "activity" {
		edits = m.clearAnswerEdits(g, person)
	}
	edits = append(edits, edit)
	return stageEdits(s, tx, env, edits, "remove guest", m.whole(env))
}

func (m *Model) onOthersLists(ctx context.Context, env Env, person string) (bool, error) {
	lists := []string{}
	for _, row := range m.Table("MEMBER").Referencing("person", person) {
		g, _ := m.Table("GROUP").Get(row["group"])
		if answered, ok := m.answeredFor(g["id"]); ok {
			g = answered
		}
		if g["kind"] == "ticket" {
			g, _ = m.Table("GROUP").Get(g["parent"])
		}
		if g["kind"] != "family" && groupOpen(g) && !slices.Contains(lists, g["id"]) {
			lists = append(lists, g["id"])
		}
	}
	run, err := m.visibleIDs(ctx, Env{Viewer: env.Viewer, Now: env.Now}, "GROUP", " (runs_list @r)", lists)
	return len(run) < len(lists), err
}

type guestEmailAsk struct {
	Group  string `json:"group"`
	Person string `json:"person"`
	Email  string `json:"email"`
}

func (iv *Invitations) changeGuestEmail(ctx context.Context, _ *Model, env Env, actor access.Actor, ask guestEmailAsk) (sentAnswer, error) {
	address := mail.Normalize(ask.Email)
	if !mail.IsAddress(address) {
		return sentAnswer{}, access.Invalid("%q is not an address", ask.Email)
	}
	var written []string
	_, err := iv.s.Transact(ctx, actor, func(tx *store.Tx[Model]) error {
		m := iv.s.In(tx)
		g, err := m.guestList(ctx, env, ask.Group)
		if err != nil {
			return err
		}
		runs, err := m.passes(ctx, Env{Viewer: env.Viewer, Now: env.Now}, "GROUP", g["id"], "(runs_list @row)")
		if err != nil {
			return err
		}
		if !runs {
			return access.Forbidden("only the hosts change a guest's address")
		}
		person, ok := m.Table("PERSON").Get(ask.Person)
		if _, listed := m.Table("MEMBER").Find(g["id"], ask.Person); !ok || !listed || person["source"] != "guest" {
			return access.Missing("no guest %s on this list", ask.Person)
		}
		if shared, err := m.onOthersLists(ctx, env, ask.Person); err != nil {
			return err
		} else if shared {
			return access.Forbidden("%s is on other hosts' lists too, so their address can't change here; take them off this list and add them again with the new address", m.nameOf(ask.Person))
		}
		if other := m.personAt(address); other != "" && other != ask.Person {
			return access.Refuse(http.StatusConflict, "%s already has the address %s", m.nameOf(other), address)
		}
		edit := Edit{Insert: "PERSON_EMAIL", Row: map[string]any{"person": ask.Person, "address": address, "primary": true, "source": "guest"}}
		for _, row := range m.Table("PERSON_EMAIL").Referencing("person", ask.Person) {
			if row["primary"] == "Yes" {
				edit = Edit{Set: row["id"], Cells: map[string]any{"address": address}}
			}
		}
		written, err = stageEdits(iv.s, tx, Env{System: invitationsJob, Now: env.Now}, []Edit{edit}, "change guest email", m.whole(env))
		return err
	})
	return sentAnswer{Result: written}, err
}
