package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

const invitationCookie = "invitation_session"

type InvitationIdentity struct {
	Email              string
	Name               string
	Subject            string
	AuthoritativeEmail bool
	ReadOnly           bool
}

func (a *Auth) invitationKey() []byte {
	mac := hmac.New(sha256.New, a.key)
	mac.Write([]byte("invitation sessions"))
	return mac.Sum(nil)
}

func (a *Auth) InvitationClient() string {
	return a.clientID
}

func (a *Auth) InvitationAccount(r *http.Request, event string) InvitationIdentity {
	school := a.schoolSession(r)
	email := school.Email
	if email != "" {
		if id := a.resolve(r, email); id.effective != email {
			return InvitationIdentity{Email: id.effective, ReadOnly: true}
		}
	}
	if s, ok := readSession(r, invitationCookie, a.invitationKey()); ok && s.Event == event && s.Subject != "" {
		return InvitationIdentity{Email: s.Email, Name: s.Name, Subject: s.Subject, AuthoritativeEmail: s.AuthoritativeEmail}
	}
	if school.Subject != "" && a.member(email) {
		return InvitationIdentity{Email: email, Subject: school.Subject, Name: school.Name, AuthoritativeEmail: true}
	}
	return InvitationIdentity{}
}

func (a *Auth) SignInInvitation(w http.ResponseWriter, r *http.Request, event string) {
	if !sameOrigin(w, r) {
		return
	}
	if a.InvitationAccount(r, event).ReadOnly {
		http.Error(w, "RSVP is read-only in Spoof Mode", http.StatusForbidden)
		return
	}
	var body struct {
		Credential string `json:"credential"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil || body.Credential == "" {
		http.Error(w, "missing Google credential", http.StatusBadRequest)
		return
	}
	payload := a.googleCredential(w, r, body.Credential)
	if payload == nil {
		return
	}
	email, _ := payload.Claims["email"].(string)
	verified, _ := payload.Claims["email_verified"].(bool)
	domain, _ := payload.Claims["hd"].(string)
	email = strings.ToLower(strings.TrimSpace(email))
	if !verified || email == "" {
		http.Error(w, "Google did not verify this email address", http.StatusForbidden)
		return
	}
	s := session{
		Email: email, Name: googleDisplayName(payload, email), Event: event, Issued: time.Now().Unix(), Subject: payload.Subject,
		AuthoritativeEmail: strings.HasSuffix(email, "@gmail.com") || domain != "",
	}
	if strings.HasSuffix(email, "@"+Domain) && !strings.EqualFold(domain, Domain) {
		s.AuthoritativeEmail = false
	}
	http.SetCookie(w, &http.Cookie{
		Name: invitationCookie, Value: signedSession(a.invitationKey(), s),
		Path: "/open/invitation/" + event + "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, MaxAge: int(sessionLength.Seconds()),
	})
	w.WriteHeader(http.StatusNoContent)
}
