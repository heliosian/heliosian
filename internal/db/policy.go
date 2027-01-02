package db

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/cells"
	"heliosian/internal/store"
	"heliosian/internal/trace"
)

var PolicySource = policyOpening + servingDefinitions() + policyRest

const policyOpening = `
;; Definitions

; the viewer is an effective member of the group that manages @g or a group above it
(define (manages @g)
  (exists GROUP (in id (ancestors @g))
    (in managed_by (select EFFECTIVE_MEMBER.group (= person @viewer)))))

; @g is a plain group, not a role group, that manages a group of kind k and nothing else but itself
(define (managers_for @g k)
  (and (= @g.kind "group") (not (role_group @g))
       (exists GROUP (= managed_by @g) (= kind k))
       (not (exists GROUP (= managed_by @g) (!= kind k) (!= id @g)))))

; @g is the group that manages a group the viewer may see, unless its managers hid it by blanking who sees it
(define (manages_visible @g)
  (and (not (blank @g.visible_to))
       (exists GROUP @v (= managed_by @g) (visible @v))))

; @g holds those who said they are coming, or not, or maybe, to a group the viewer may see
(define (answers_visible @g)
  (or (exists GROUP @answered (= rsvp_yes @g) (visible @answered))
      (exists GROUP @answered (= rsvp_no @g) (visible @answered))
      (exists GROUP @answered (= rsvp_maybe @g) (visible @answered))))

(define (declines @g)
  (exists GROUP (= rsvp_no @g)))

(define (runs_answers @g)
  (or (exists GROUP @a (= rsvp_yes @g) (runs_list @a))
      (exists GROUP @a (= rsvp_no @g) (runs_list @a))
      (exists GROUP @a (= rsvp_maybe @g) (runs_list @a))))

; the viewer may answer for @m's person in @m's answer group: themselves, someone in their family, their guest at the group answered, or anyone in a group they manage
(define (answers_for @m)
  (or (in @m.person (household @viewer))
      (exists MEMBER (= group @m.group.parent) (= person @m.person) (= guest_of @viewer))
      (manages @m.group)))

; @p and everyone in a family with them
(define (household @p)
  (select PERSON.id
    (or (= id @p)
        (in id (select MEMBER.person
          (in group (select MEMBER.group (= person @p) (= member "yes") (= group.kind "family")))
          (= member "yes"))))))

; @g is one of the role groups the Veracross import keeps: students, parents, staff, adults, everyone
(define (role_group @g)
  (and (= @g.kind "group") (in @g.slug "students" "parents" "staff" "adults" "everyone")))

; @g is the waitlist a party names
(define (party_waitlist @g)
  (exists GROUP (= kind "party") (= waitlist @g)))

; the viewer is a super admin, or in effect a member of the app's admins group
(define (admin_of app)
  (or (super_admin)
      (exists EFFECTIVE_MEMBER (in group (select APP.admins (= key app))) (= person @viewer))))

(define (photos_member)
  (and (!= @viewer.source "guest")
       (exists EFFECTIVE_MEMBER (in group (select APP.visible_to (= key "photos"))) (= person @viewer))))

; the viewer is in effect a member of the group the Birthdays app is open to, or a Birthdays admin
(define (birthday_team)
  (or (admin_of "birthday")
      (exists EFFECTIVE_MEMBER (in group (select APP.visible_to (= key "birthday"))) (= person @viewer))))

; @p is in effect a member of the group the Birthdays app is open to, or of its admins group
(define (birthday_helper @p)
  (or (exists EFFECTIVE_MEMBER (in group (select APP.visible_to (= key "birthday"))) (= person @p))
      (exists EFFECTIVE_MEMBER (in group (select APP.admins (= key "birthday"))) (= person @p))))

; @t is no theme, one of the site's themes, or one the viewer uploaded
(define (usable_theme @t)
  (or (blank @t) (blank @t.added_by) (= @t.added_by @viewer)))

; the viewer is in effect a member of super-admins
(define (super_admin)
  (in @viewer (select EFFECTIVE_MEMBER.person (= group.slug "super-admins"))))

; something @g sits under waits for approval, was declined or closed, or was cancelled as it waited, which leaves it shown to its managers alone, and the viewer neither runs that, as its app's admins do, nor added it while it is pending
(define (under_unapproved @g)
  (exists GROUP @above (in id (ancestors @g.parent))
    (or (in status "pending" "closed") (and (= status "cancelled") (blank visible_to)))
    (not (and (= status "pending") (= added_by @viewer)))
    (not (runs_list @above))))

; @g is not closed, and the viewer manages it, added it while it is pending or, unless it or something it sits under waits for approval, is an effective member of the group it is visible to
(define (visible @g)
  (and (!= @g.status "closed")
       (or (!= @g.kind "album") (photos_member))
       (or (manages @g)
           (and (= @g.status "pending") (= @g.added_by @viewer))
           (and (!= @g.status "pending")
                (in @g.visible_to (select EFFECTIVE_MEMBER.group (= person @viewer)))
                (not (under_unapproved @g))))))

; the viewer may see @g, and manages it or is an effective member of the group its members are visible to
(define (shown_members @g)
  (and (visible @g)
       (or (manages @g)
           (and (not (declines @g))
                (in @g.members_visible_to (select EFFECTIVE_MEMBER.group (= person @viewer))))
           (runs_answers @g))))

; the viewer is shown @g's members and may read who they are: a past celebration's party keeps them for its managers and whoever runs that celebration
(define (sees_members @g)
  (and (shown_members @g)
       (or (not (past_celebration_party @g)) (manages @g) (runs_celebration @g))))

; @p is the viewer, a guest in the viewer's household, brought by it, whose place it pays for, in a group whose members are shown to the viewer, a past celebration's party included since a guest's record doesn't say which, or billed for a group the viewer manages, or anyone else not hidden and active; the consent step has already removed everyone unconsented
(define (person_visible @p)
  (or (= @p @viewer)
      (and (= @p.source "guest")
           (or (in @p (household @viewer))
               (exists MEMBER (= person @p) (or (in guest_of (household @viewer)) (shown_members group)))
               (exists PAYMENT (= for @p) (in person (household @viewer)))
               (exists PAYMENT (= person @p) (manages group))))
      (and (!= @p.source "guest") (not @p.hidden) (blank @p.deactivated))))

(define (eligible_for @g @p)
  (and (or (blank @g.eligible) (exists EFFECTIVE_MEMBER (= group @g.eligible) (= person @p)))
       (or (not (exists GROUP (= chair_offers @g)))
           (exists GROUP @activity (= chair_offers @g)
             (exists MEMBER (= group @activity) (= person @p) (= member "yes"))))))

(define (invites_guests @g @p)
  (or (and (= @g.kind "activity") (not (blank @g.guests_invited_by))
           (or (exists EFFECTIVE_MEMBER (= group @g.guests_invited_by) (= person @p))
               (and (= @p @viewer) (invited_guest @g))))
      (and (!= @g.kind "activity") (= @g.join "others")
           (or (blank @g.eligible) (exists EFFECTIVE_MEMBER (= group @g.eligible) (= person @p))))))

(define (invited_guest @g)
  (and (!= @g.status "closed") (= @viewer.source "guest")
       (exists EFFECTIVE_MEMBER (= group @g) (= person @viewer))
       (exists MEMBER (= group @g) (= person @viewer) (or (= member "yes") (= invited "yes")))))

(define (joins @m)
  (and (blank @m.invited) (or (visible @m.group) (invited_guest @m.group))
       (in @m.group.join "direct" "others") (blank @m.group.price)
       ; a party, and the waitlist a party names, take members only while that celebration's tickets are on sale
       (or (!= @m.group.kind "party") (on_sale @m.group))
       (or (not (party_waitlist @m.group)) (waits_on_sale @m.group))
       (= @m.member "yes")
       (or (and (in @m.person (household @viewer)) (eligible_for @m.group @m.person))
           (and (= @m.group.join "others")
                (or (eligible_for @m.group @viewer)
                    (and (!= @m.group.kind "activity") (invited_guest @m.group)))
                (or (!= @m.group.kind "activity") (!= @m.group.eligible @m.group)
                    (exists MEMBER (= group @m.group) (= person @viewer) (= member "yes")))
                (or (person_visible @m.person)
                    (and (= @m.person.source "guest") (in @m.guest_of (household @viewer))))))
       (or (blank @m.group.capacity)
           (< (count MEMBER (= group @m.group) (= member "yes")) @m.group.capacity))))

; @m keeps its person out of its group even when a rule or an invitation would put them in
(define (kept_off @m)
  (or (= @m.member "excluded")
      (and (= @m.member "cancelled") (in @m.group.kind "event" "party"))
      (and (= @m.invited "excluded") (!= @m.member "yes"))))

(define (leaves @m)
  (and (not (blank @m.group.join)) (blank @m.group.price)
       (or (= @m.person @viewer) (and (!= @m.group.join "self") (in @m.person (household @viewer))))))

; @g is the group of those who hid something from themselves
(define (hides @g)
  (exists GROUP (= hidden_for @g)))

; the viewer co-hosts the invitation celebration @c is drawn from
(define (cohosts_celebration @c)
  (and (= @c.kind "celebration") (not (blank @c.invitation)) (manages @c.invitation)))

; the viewer is a Celebrate admin, or co-hosts the invitation of the celebration @g is, or that @g sits under as a party, a heading or a party's waitlist
(define (runs_celebration @g)
  (or (admin_of "celebrate")
      (cohosts_celebration @g) (cohosts_celebration @g.parent) (cohosts_celebration @g.parent.parent)
      (exists GROUP @p (= waitlist @g) (= kind "party")
        (or (cohosts_celebration @p.parent) (cohosts_celebration @p.parent.parent)))))

; the viewer or someone in their household is on the guest list of the invitation celebration @c is drawn from
(define (on_celebration_list @c)
  (and (not (blank @c.invitation))
       (exists EFFECTIVE_MEMBER (= group @c.invitation) (in person (household @viewer)))))

; @g is the invitation a celebration the viewer runs is drawn from
(define (runs_celebration_invitation @g)
  (and (= @g.kind "event") (exists GROUP @c (= invitation @g) (= kind "celebration") (runs_celebration @c))))

; money billed for @g is money of a celebration the viewer runs: a party or the celebration itself, or something its invitation sells
(define (runs_billed @g)
  (or (and (in @g.kind "party" "celebration") (runs_celebration @g))
      (runs_celebration_invitation @g.parent)))

; @g is the invitation a celebration the viewer runs is drawn from, its hosts or one of its answers
(define (runs_celebration_list @g)
  (or (runs_celebration_invitation @g)
      (exists GROUP @e (or (= managed_by @g) (= rsvp_yes @g) (= rsvp_no @g) (= rsvp_maybe @g)) (runs_celebration_invitation @e))))

; @g hosts a party of a celebration the viewer runs
(define (runs_party_hosts @g)
  (and (managers_for @g "party")
       (or (admin_of "celebrate") (exists GROUP @p (= managed_by @g) (= kind "party") (runs_celebration @p)))))

; the viewer manages @g, is a super admin, is a When admin and @g an event, is a Team admin and @g an activity, a heading under one or one's co-chair offers or leads group, runs the celebration @g is or sits under as a party, a heading or a party's waitlist, or runs a celebration drawn from @g as its invitation, unless it is a family, whose members only super admins change, or a hidden group, which each member joins and leaves alone
(define (runs_list @g)
  (and (!= @g.kind "family") (not (hides @g))
       (or (manages @g) (super_admin)
           (and (admin_of "when")
                (or (= @g.kind "event") (and (= @g.kind "group") (= @g.parent.kind "event") (exists GROUP (= audience @g)))))
           (and (admin_of "team")
                (or (= @g.kind "activity") (and (= @g.kind "category") (= @g.parent.kind "activity"))
                    (and (= @g.kind "group") (= @g.parent.kind "activity")
                         (exists GROUP (or (= chair_offers @g) (= leads @g))))))
           (and (or (in @g.kind "party" "celebration") (and (= @g.kind "category") (= @g.parent.kind "celebration"))
                    (party_waitlist @g))
                (runs_celebration @g))
           (runs_celebration_invitation @g))))

; @g manages a group besides itself, and the viewer runs every one it manages, the unsubscribed group of one they run included
(define (runs_all_managed @g)
  (and (exists GROUP @s (= managed_by @g) (!= id @g) (runs_list @s))
       (not (exists GROUP @s (= managed_by @g) (!= id @g) (not (runs_list @s))
              (not (exists GROUP @l (= unsubscribed @s) (runs_list @l)))))))

; @g is the leads group of a group of kind k
(define (leads_for @g k)
  (exists GROUP (= leads @g) (= kind k)))

; the calendar import brings @g from a source, which keeps its times and place
(define (sourced @g)
  (exists GROUP_SOURCE (= group @g)))

; @g is the kind of what it sits under, a heading, under a heading the kind of what the heading sits under, an event filed under a category, or a party under a celebration or a heading of one, but never a celebration, which only Celebrate admins add
(define (child_kind @g)
  (and (!= @g.kind "celebration")
       (or (= @g.kind @g.parent.kind) (= @g.kind "category")
           (and (= @g.parent.kind "category") (= @g.kind @g.parent.parent.kind))
           (and (= @g.kind "event") (= @g.parent.kind "category"))
           (and (= @g.kind "party")
                (or (= @g.parent.kind "celebration")
                    (and (= @g.parent.kind "category") (= @g.parent.parent.kind "celebration"))))
           (and (in @g.kind "ticket" "item") (= @g.parent.kind "event")))))

; @a is a photo album with a link, filed under a category, or a category: an album with neither a link nor anything above it
(define (album_placed @a)
  (or (and (blank @a.parent) (blank @a.url))
      (and (not (blank @a.url)) (= @a.parent.kind "album") (blank @a.parent.parent) (blank @a.parent.url))))

; @e is an event filed under one of When's top-level categories, not one suggested under another event, so its hosts need approval only to list it, which authorizeCalendar asks for
(define (event_alone @e)
  (and (= @e.kind "event") (= @e.parent.kind "category") (blank @e.parent.parent)))

; @p is a party that isn't over and whose celebration has its tickets on sale
(define (on_sale @p)
  (not (or (passed @p.start @p.end)
           (and (= @p.parent.kind "celebration") @p.parent.sales_closed)
           (and (= @p.parent.kind "category") @p.parent.parent.sales_closed))))

; @w, wherever it sits, is the waitlist of an open party that isn't over and has its tickets on sale, whatever other party still names it
(define (waits_on_sale @w)
  (exists GROUP @p (= kind "party") (= waitlist @w) (= status "open") (on_sale @p)))

; @c is a celebration a later one has followed
(define (superseded @c)
  (exists GROUP (= kind "celebration") (!= status "closed") (> start @c.start)))

; @g is a party of a superseded celebration, or such a party's waitlist
(define (past_celebration_party @g)
  (or (and (= @g.kind "party")
           (or (and (= @g.parent.kind "celebration") (superseded @g.parent))
               (and (= @g.parent.kind "category") (= @g.parent.parent.kind "celebration") (superseded @g.parent.parent))))
      (exists GROUP @p (= waitlist @g) (= kind "party")
        (or (and (= @p.parent.kind "celebration") (superseded @p.parent))
            (and (= @p.parent.kind "category") (= @p.parent.parent.kind "celebration") (superseded @p.parent.parent))))))

; the viewer may change @ph: a picture of themselves or someone in their family, of a group they manage or run, a highlight of an event they run, or, unless a guest, of a wiki page
(define (edits_photo @ph)
  (or (and (not (blank @ph.person)) (in @ph.person (household @viewer)))
      (and (not (blank @ph.group)) (or (manages @ph.group) (runs_list @ph.group)))
      (and (not (blank @ph.highlight)) (= @ph.highlight.kind "event") (runs_list @ph.highlight))
      (and (not (blank @ph.document)) (= @ph.document.kind "wiki") (!= @viewer.source "guest"))))

; the viewer may see @ph: its person, its group, the event it is a highlight of or its wiki page
(define (photo_visible @ph)
  (or (and (not (blank @ph.person)) (person_visible @ph.person))
      (and (not (blank @ph.group)) (visible @ph.group))
      (and (not (blank @ph.highlight)) (visible @ph.highlight))
      (and (not (blank @ph.document)) (document_visible @ph.document))))

; the viewer sees @ph whole, its re-encode beside its crop: it is of them or someone in their family, or of a group they manage
(define (photo_whole @ph)
  (or (and (not (blank @ph.person)) (in @ph.person (household @viewer)))
      (and (not (blank @ph.group)) (manages @ph.group))))

; @g is a plain group someone may make and run: under nothing, linking nowhere, and seen by its managers alone
(define (own_group @g)
  (and (= @g.kind "group") (blank @g.parent) (blank @g.url) (blank @g.visible_to)))

`

const policyRest = `; two rows other than @g's own serving groups name @g as their audience, so @g serves more than one group
(define (shared_audience @g)
  (exists GROUP @a (= visible_to @g) (counted visible_to)
    (exists GROUP @b (= visible_to @g) (counted visible_to) (!= id @a))))

; @g belongs in the rail's lists: open, not a day, a part of one, a category or a photo album, and not there only to serve another group
(define (sidebar_group @g)
  (and (!= @g.status "closed") (not (in @g.kind "day" "day_part" "category" "album"))
       (or (shared_audience @g) (not (implementation_only @g)))))

; the viewer manages @g, or is in it and it is not hidden from all but its managers
(define (sees_mail @g)
  (or (manages @g)
      (and (not (blank @g.visible_to))
           (in @g (select EFFECTIVE_MEMBER.group (= person @viewer))))))

; @d or a document it sits under was sent to a group whose mail the viewer sees, or it is no mail and was sent to no group
(define (document_visible @d)
  (or (exists DOCUMENT_GROUP (in document (ancestors @d)) (= relation "sent_to") (sees_mail group))
      (and (not (exists DOCUMENT (in id (ancestors @d)) (= kind "mail")))
           (not (exists DOCUMENT_GROUP (in document (ancestors @d)) (= relation "sent_to"))))))

(define (home_group @g)
  (and (= @g.kind "group") (blank @g.slug) (blank @g.managed_by)
       (not (exists GROUP (or (= managed_by @g) (= hidden_for @g))))
       (not (exists APP (= admins @g)))))

; @g is a dedicated top-level plain group a front-page widget holds its links under
(define (home_section @g)
  (and (home_group @g) (blank @g.parent) (exists WIDGET (= group @g))))

; @g is a section of links on the front page, or a link in one
(define (home_thing @g)
  (and (home_group @g) (or (home_section @g) (home_section @g.parent))))

; @g is a plain group with no slug that something on the front page shows to: an app, a widget, or a link
(define (home_audience @g)
  (and (home_group @g) (blank @g.parent)
       (or (exists WIDGET (= visible_to @g))
           (exists APP (= visible_to @g))
           (exists GROUP @l (= visible_to @g) (home_section @l.parent)))))

; @g is a plain group or an admins group whose members Home admins may read
(define (home_reads @g)
  (and (in @g.kind "group" "admins") (not (declines @g)) (not (hides @g))))

; @d is a wiki page as it stands, not a kept version of one
(define (wiki_page @d)
  (and (= @d.kind "wiki") (blank @d.superseded_by)))

; @c is Markdown that no document but a wiki page or one of its side cards holds
(define (wiki_content @c)
  (and (= @c.mime "text/markdown")
       (not (exists DOCUMENT (= content @c) (!= kind "wiki") (!= relation "side")))))

; the viewer sent @m, received it, manages the group it went to, or it is an invitation to a student in their family
(define (message_visible @m)
  (or (= @m.from_person @viewer)
      (exists RECIPIENT (= message @m) (= person @viewer))
      (manages @m.group)
      (and (in @m.kind "invitation" "skip")
           (exists RECIPIENT (= message @m) (child_of_viewer person)))))

; current members of the same effective group the list mailer uses
(define (list_post_member @g)
  (exists EFFECTIVE_MEMBER (= group @g) (= person @viewer)))

; @p is a student in the viewer's family
(define (child_of_viewer @p)
  (and (in @p (household @viewer)) (student @p)))

; @p is a student
(define (student @p)
  (in @p (members (slug "students"))))

; the viewer may give answer @a: the event's hosts any, someone who sees the event one for a guest in their household or for a family they are in
(define (answers_question @a)
  (or (runs_list @a.question.group)
      (and (visible @a.question.group)
           (or (and (not (blank @a.person)) (blank @a.family) (!= @a.question.asked "household") (in @a.person (household @viewer)))
               (and (blank @a.person) (not (blank @a.family)) (= @a.question.asked "household")
                    (in @a.family (select MEMBER.group (= person @viewer))))))))

; the viewer runs a group, or is no student and sees a party taking joining that has a price or a waitlist
(define (brings_guests)
  (or (exists GROUP @l (runs_list @l))
      (and (not (student @viewer))
           (exists GROUP @p (= kind "party") (in join "direct" "others") (visible @p)
             (or (not (blank price)) (not (blank waitlist)))))))

; @p may hold a place the viewer buys at @g: any guest, or anyone in the directory the viewer sees whom it admits
(define (buys_for @g @p)
  (or (= @p.source "guest")
      (and (person_visible @p) (eligible_for @g @p))))

; the viewer's household holds a ticket, a sign-up or a yes for @e; a place on an event's guest list is only an invitation
(define (going @e)
  (or (and (!= @e.kind "event") (in @e (select MEMBER.group (in person (household @viewer)) (= member "yes"))))
      (in @e.rsvp_yes (select MEMBER.group (in person (household @viewer)) (= member "yes")))))

; someone in the viewer's household is on @e's waitlist
(define (waitlisted @e)
  (in @e.waitlist (select MEMBER.group (in person (household @viewer)) (= member "yes"))))

; the group whose slug is w covers @e's audience, has people when @e has no audience, or sits above @e
(define (searched_for @e w)
  (or (covers @e.audience (members (slug w)))
      (and (blank @e.audience) (exists PERSON (in id (members (slug w)))))
      (exists GROUP (= id (slug w)) (in id (ancestors @e)))))

; the students in the viewer's household with a classroom
(define (household_students)
  (select PERSON.id (in id (household @viewer)) (!= id @viewer) (not (blank grade)) (not (blank classroom))))

; @e is in the view My Heliosian has unless its owner kept another: for the classrooms of the viewer's students, or for staff when the viewer is staff, or for anyone when the viewer has no students, and in a category that is on by default, or one the viewer is going to or waitlisted for
(define (my_heliosian @e)
  (and (or (not (exists PERSON (in id (household_students))))
           (blank @e.audience)
           (exists PERSON @k (in @k.id (household_students))
             (or (covers @e.audience (members @k.classroom))
                 (covers @e.audience (members @k.classroom "parents"))
                 (in @k.classroom (ancestors @e))))
           (exists GROUP @s (in @s.id (select EFFECTIVE_MEMBER.group (= group.slug "staff") (= person @viewer)))
             (or (covers @e.audience (members @s)) (in @s.id (ancestors @e)))))
       (or (going @e) (waitlisted @e)
           (exists GROUP @c (in @c.id (ancestors @e)) (= @c.kind "category") (blank @c.parent) @c.default)
           (not (exists GROUP @c (= @c.kind "category") (blank @c.parent) (not @c.default))))))

; the viewer finds @e on a calendar or in a search: anything but an event shared by its link alone, which only shows to its hosts, the households on its guest list and whoever has answered it
(define (found @e)
  (or (!= @e.kind "event") @e.listed (!= @e.visible_to.slug "everyone")
      (manages @e) (going @e)
      (exists EFFECTIVE_MEMBER (= group @e) (in person (household @viewer)))
      (exists MEMBER (= person @viewer) (= member "yes") (or (= group @e.rsvp_no) (= group @e.rsvp_maybe)))))

; the viewer hid @e from themselves
(define (hidden_by_viewer @e)
  (in @e.hidden_for (select EFFECTIVE_MEMBER.group (= person @viewer))))

;; Consent

; a person shows when they are a guest, or consented to the directory and are not hidden; a row naming one who doesn't show doesn't show either
(show PERSON (or (= source "guest") (and (= consent "listed") (not hidden))))
; a family shows when it consented to the directory; a row naming one that doesn't show doesn't show either
(show GROUP (or (!= kind "family") (= consent "listed")))

;; Import mode

; a super admin in import mode sees every row, shown or not
(reveal (and (mode "import") (super_admin)))

;; Everyone

; people the viewer may see
(read PERSON (person_visible @row))
; every column of a person but what the form shares
(read PERSON
  (id source vc_name vc_legal_name vc_name_long name_long_override name_long
   vc_name_short name_short_override name_short vc_name_sort name_sort_override name_sort name_show slug
   vc_grade grade_override grade vc_classroom classroom_override classroom vc_crew crew_override crew
   vc_department department_override department vc_job_title job_title_override job_title
   phone vc_phone_visibility vc_address_visibility pronouns pronunciation facts facts_updated
   photo_updated vc_bio child google_email path href who_href)
  true)
; whoever brought an outside guest, or their own family, says whether they are a child
(set PERSON.child
  (and (= @old.source "guest")
       (or (in @old (household @viewer)) (exists MEMBER (= person @old) (= guest_of @viewer)))))
; a person's birthday and how they take part, to the Birthdays team
(read PERSON (birthday birthday_participation) (birthday_team))
; when a person last signed out everywhere and when the Veracross import dropped them, for the server and super admins
(read PERSON (signed_out deactivated) false)
; whether the form shares a person's address and phone, to them and their family
(read PERSON (address_consent phone_consent) (in @row (household @viewer)))
; a person or someone in their family overrides their long name
(set PERSON.name_long_override (in @old (household @viewer)))
; a person or someone in their family overrides their short name
(set PERSON.name_short_override (in @old (household @viewer)))
; a person or someone in their family overrides their sort name
(set PERSON.name_sort_override (in @old (household @viewer)))
; a person or someone in their family writes their pronouns
(set PERSON.pronouns (in @old (household @viewer)))
; a person or someone in their family records how their name is said
(set PERSON.pronunciation_original (in @old (household @viewer)))
; a person or someone in their family writes their about-me words
(set PERSON.facts (in @old (household @viewer)))
; a person or someone in their family dates their about-me words
(set PERSON.facts_updated (in @old (household @viewer)))
; a person or someone in their family dates their picture
(set PERSON.photo_updated (in @old (household @viewer)))
; the emails of people the viewer may see
(read PERSON_EMAIL (person_visible person))
; every column of an email
(read PERSON_EMAIL (id person address primary source guest) true)
; the photos of people, groups, events' highlights and wiki pages the viewer may see
(read PHOTO (photo_visible @row))
; every column of a photo but its original, its re-encode and its crop
(read PHOTO (id person group document highlight order crop_left crop_top crop_width crop_height thumbnail image ready) true)
; a photo's re-encode and crop, to its person and their family, or its group's managers
(read PHOTO (reencode crop) (photo_whole @row))
; add a picture of oneself, someone in one's family, a family one manages, or a wiki page
(insert PHOTO (edits_photo @new))
; move such a picture among its person's or family's
(set PHOTO.order (edits_photo @old))
; crop such a picture: the box's left edge
(set PHOTO.crop_left (edits_photo @old))
; crop such a picture: the box's top edge
(set PHOTO.crop_top (edits_photo @old))
; crop such a picture: the box's width
(set PHOTO.crop_width (edits_photo @old))
; crop such a picture: the box's height
(set PHOTO.crop_height (edits_photo @old))
; remove such a picture
(delete PHOTO (edits_photo @old))
; the viewer's own app settings
(read PERSON_SETTING (= person @viewer))
; write an app setting of one's own
(insert PERSON_SETTING (= @new.person @viewer))
; change an app setting of one's own
(set PERSON_SETTING.value (= @old.person @viewer))
; remove an app setting of one's own
(delete PERSON_SETTING (= @old.person @viewer))
; every column of an app setting
(read PERSON_SETTING (id person app key value) true)
; the birthday years of people the viewer may see, to the Birthdays team
(read BIRTHDAY_YEAR (and (birthday_team) (person_visible person)))
; every column of a birthday year
(read BIRTHDAY_YEAR
  (id person year assigned_to assigned invite_day contacted contacted_by charity note recorded
   recorded_by published published_by)
  true)
; the birthdays of people the viewer may see, each school year, to the Birthdays team
(read BIRTHDAY (and (birthday_team) (person_visible person)))
; every column of a birthday
(read BIRTHDAY (id person year day newsletter ask_by due_by record) true)
; the viewer's own saved searches
(read SAVED_SEARCH (= person @viewer))
; save a search of one's own
(insert SAVED_SEARCH (= @new.person @viewer))
; rename one's own saved search
(set SAVED_SEARCH.name (= @old.person @viewer))
; mark one's own saved search
(set SAVED_SEARCH.emoji (= @old.person @viewer))
; move one's own saved search among one's others
(set SAVED_SEARCH.order (= @old.person @viewer))
; make one's own saved search their My Heliosian, or not
(set SAVED_SEARCH.default (= @old.person @viewer))
; change the words of one's own saved search
(set SAVED_SEARCH.search (= @old.person @viewer))
; remove one's own saved search
(delete SAVED_SEARCH (= @old.person @viewer))
; every column of a saved search
(read SAVED_SEARCH (id person name emoji order default token search condition) true)
; the viewer's own bug reports and ideas
(read REPORT (= added_by @viewer))
; every column of a bug report or idea
(read REPORT
  (id app kind summary details url page browser viewport screen language time_zone errors screenshot
   status issue handled handled_by added_by added)
  true)

; groups the viewer may see
(read GROUP (visible @row))
; the waitlist of a party the viewer may see
(read GROUP (exists GROUP @p (= waitlist @row) (= kind "party") (visible @p)))
; the tickets and items an event the viewer may see sells
(read GROUP
  (and (in kind "ticket" "item") (exists GROUP @e (= id @row.parent) (visible @e))
       (or (not @row.sales_closed) (runs_list @row.parent)
           (exists MEMBER (= group @row) (or (in person (household @viewer)) (= guest_of @viewer)))
           (exists PAYMENT (= group @row) (in person (household @viewer))))))
; the group that manages a group the viewer may see
(read GROUP (manages_visible @row))
; who said they are coming, or not, to a group the viewer may see
(read GROUP (answers_visible @row))
; the group of those who hid something the viewer may see, so they can join it, though not who is in it
(read GROUP (exists GROUP @t (= hidden_for @row) (visible @t)))
; every column of a group but what its family's form shares
(read GROUP
  (id parent kind status slug name subtitle description color flyer share_picture pronunciation url listed
   default order visible_to members_visible_to managed_by address phone posting replying unsubscribed join adding
   eligible notify capacity minimum waitlist rsvp_yes rsvp_no rsvp_maybe maybe rsvp_style chair_offers leads audience hidden_for guests_invited_by auto_invite remind_days remind_after_days resend_days invite_subject invite_message invite_picture theme envelope seal liner hosted_by invitation sales_closed design card_picture backdrop_picture album priority price unit pricing donation_amounts ages per_person parent_ticket_required
   parent_attendance restriction start end all_day timing location place added_by added path href who_href loop_href when_href team_href celebrate_href)
  true)
; whether a family's adults all share their address and phone, to its members
(read GROUP (address_consent phone_consent) (exists MEMBER (= group @row) (= person @viewer)))
; a family's managers override its address
(set GROUP.address_override (and (= @old.kind "family") (manages @old)))
; a family's managers override its phone
(set GROUP.phone_override (and (= @old.kind "family") (manages @old)))
; a family's managers write the words under its photo
(set GROUP.description (and (= @old.kind "family") (manages @old)))
; a family's managers record how its name is said
(set GROUP.pronunciation_original (and (= @old.kind "family") (manages @old)))
; anyone but a guest makes a plain group of their own, a tag, run by a group they are in or, until they name one, by nobody
(insert GROUP
  (and (own_group @new) (= @new.status "open") (= @new.added_by @viewer) (!= @viewer.source "guest")
       (or (blank @new.managed_by) (exists EFFECTIVE_MEMBER (= group @new.managed_by) (= person @viewer)))))
; whoever made a plain group nobody runs makes it run itself, as a tag's managers group does
(set GROUP.managed_by (and (own_group @old) (= @old.added_by @viewer) (blank @old.managed_by) (= @new.managed_by @old.id)))
; whoever made a plain group that runs itself is the first in it
(insert MEMBER
  (and (blank @new.invited) (own_group @new.group) (= @new.group.added_by @viewer) (= @new.group.managed_by @new.group)
       (= @new.person @viewer) (= @new.member "yes") (not (exists MEMBER (= group @new.group)))))
; a plain group's managers rename it
(set GROUP.name (and (own_group @old) (manages @old)))
; a plain group's managers close it, or open it again
(set GROUP.status (and (own_group @old) (manages @old) (in @new.status "open" "closed")))
; a plain group's managers put someone in it: tag them, or share the tag through its managers group
(insert MEMBER
  (and (blank @new.invited) (own_group @new.group) (manages @new.group) (= @new.member "yes")))
; a plain group's managers take someone out of it, themselves included
(delete MEMBER (and (own_group @old.group) (manages @old.group)))
; an admins group's managers put someone in it
(insert MEMBER
  (and (blank @new.invited) (= @new.group.kind "admins") (manages @new.group) (= @new.member "yes")))
; an admins group's managers take someone out of it, leaving someone in one that manages itself
(delete MEMBER
  (and (= @old.group.kind "admins") (manages @old.group)
       (or (!= @old.group.managed_by @old.group) (exists MEMBER (= group @old.group) (!= id @old.id)))))
; where the calendar groups the viewer may see came from
(read GROUP_SOURCE (visible group))
; every column of where a calendar group came from
(read GROUP_SOURCE
  (id group calendar_event document name description start end location marker hash match)
  true)
; the rules of groups the viewer manages
(read RULE (manages group))
(read RULE
  (and (= group.parent.audience group) (in group.parent.kind "event" "party" "activity")
       (visible group.parent)))
; every column of a rule
(read RULE (id group order exclude target under person search property value replace_with within) true)
; the questions of an event the viewer may see
(read QUESTION (visible group))
; every column of a question
(read QUESTION (id group order text kind choices asked required going_only) true)
; an answer, to the hosts of the event that asks it and to the household it is for
(read ANSWER
  (or (runs_list question.group)
      (and (not (blank person)) (in person (household @viewer)))
      (and (not (blank family)) (in family (select MEMBER.group (= person @viewer))))))
; every column of an answer
(read ANSWER (id question person family value added added_by) true)
; a note to an event's hosts, to the hosts and to the household of the guest who wrote it or whose note it answers
(read COMMENT
  (or (runs_list group)
      (in person (household @viewer))
      (exists COMMENT @n (= id @row.reply_to) (in @n.person (household @viewer)))))
; every column of a note to the hosts
(read COMMENT (id group person reply_to text added) true)
; an invitation's pages, to whoever sees the event
(read INVITE_PAGE (visible group))
; every column of an invitation's page but its uploaded picture
(read INVITE_PAGE (id group order title body background picture) true)
; a celebration's own pages, to whoever sees the celebration, so an address held by a page they may not read still says so
(read CELEBRATION_PAGE (visible group))
; where a celebration's page sits and who it is for
(read CELEBRATION_PAGE (id group slug order audience) true)
; what a page says, to whoever runs its celebration and to the page's audience
(read CELEBRATION_PAGE (title body)
  (or (runs_celebration group)
      (blank audience)
      (= audience "helios")
      (and (= audience "invited") (on_celebration_list group))))
; the viewer's own, household's and guests' memberships, those in groups they manage, the managers of visible groups, and everyone where members are shown, but never who else hid something, nor a past celebration's party guests to anyone but its hosts
(read MEMBER
  (or (= person @viewer)
      (= guest_of @viewer)
      (and (not (hides group))
           (or (in person (household @viewer))
               (manages group)
               (and (not (declines group))
                    (or (manages_visible group) (sees_members group)))))
      (and (answers_visible group) (answers_for @row))
      (runs_answers group)))
; every column of a membership but its note
(read MEMBER
  (id group person member invited opened seats guest_of added_by added)
  true)
; the note on a sign-up for an activity, to whoever sees the sign-up; any other, such as a ticket's, to the person and whoever brought or added them, their households, and whoever runs the group
(read MEMBER (note)
  (or (= group.kind "activity")
      (in person (household @viewer)) (in guest_of (household @viewer)) (in added_by (household @viewer))
      (runs_list group)))
; say someone is coming, or not, to a group the viewer may see, for whoever the viewer may answer for
(insert MEMBER
  (and (blank @new.invited) (answers_visible @new.group) (= @new.member "yes") (answers_for @new)))
; take back someone's answer about coming to a group the viewer may see, for whoever the viewer may answer for
(delete MEMBER (and (answers_visible @old.group) (answers_for @old)))
; join a group that takes joining and no payment and has room: oneself or one's household when eligible, or with join others, anyone the viewer sees or an outside guest brought by their household
(insert MEMBER (and (= @new.added_by @viewer) (joins @new)))
(set MEMBER.member
  (and (in @old.group.kind "event" "party") (= @old.member "cancelled") (= @new.member "yes")
       (or (in @old.person (household @viewer)) (= @old.guest_of @viewer))
       (joins @new)))
; note that the viewer or someone in their family opened the invitation to a group the viewer sees, on a row that puts nobody in it
(insert MEMBER
  (and (blank @new.invited) (visible @new.group) (in @new.person (household @viewer)) (blank @new.member) (not (blank @new.opened))
       (blank @new.guest_of) (blank @new.note) (blank @new.added_by)))
; note when the viewer or someone in their family first opened the invitation
(set MEMBER.opened (and (in @old.person (household @viewer)) (blank @old.opened)))
(insert MEMBER
  (and (= @new.group.kind "activity") (blank @new.member) (= @new.invited "excluded")
       (blank @new.guest_of) (blank @new.opened) (blank @new.note) (= @new.added_by @viewer)
       (or (runs_list @new.group) (and (visible @new.group) (in @new.person (household @viewer))))))
(set MEMBER.invited
  (and (= @old.group.kind "activity") (= @new.invited "excluded")
       (or (runs_list @old.group)
           (and (!= @old.member "yes")
                (or (= @old.guest_of @viewer)
                    (and (visible @old.group) (in @old.person (household @viewer))))))))
(set MEMBER.guest_of
  (and (= @old.group.kind "activity") (blank @new.guest_of) (= @new.invited "excluded")
       (or (runs_list @old.group) (in @old.person (household @viewer)))))
(set MEMBER.member
  (and (= @old.group.kind "activity") (= @old.member "yes") (blank @new.member)
       (or (runs_list @old.group) (leaves @old))))
; take back a guest the viewer brought to a group that takes joining and no payment
(delete MEMBER
  (and (!= @old.group.kind "activity") (= @old.guest_of @viewer) (not (kept_off @old))
       (not (blank @old.group.join)) (blank @old.group.price)))
; take back a guest without a ticket from an event whose ticket sales are closed
(delete MEMBER
  (and (= @old.group.kind "event") (= @old.group.sales_closed true) (= @old.guest_of @viewer) (not (kept_off @old))
       (not (exists MEMBER (= person @old.person) (= group.kind "ticket") (= group.parent @old.group)))))
; hide something the viewer sees from themselves: join its hidden group, oneself alone
(insert MEMBER
  (and (blank @new.invited) (= @new.group.join "self") (= @new.person @viewer) (= @new.member "yes") (= @new.added_by @viewer)
       (exists GROUP @t (= hidden_for @new.group) (visible @t))))
; leave a group that takes joining and no payment, or take someone in one's family out of it unless each joins it alone, even once it is closed or full, but never by removing what keeps someone off it
(delete MEMBER (and (leaves @old) (not (kept_off @old))))
(insert MEMBER
  (and (in @new.group.kind "event" "party") (= @new.member "cancelled")
       (blank @new.invited) (blank @new.guest_of) (blank @new.opened) (blank @new.note)
       (= @new.added_by @viewer) (visible @new.group) (leaves @new)))
; a person, someone in their family unless each joins alone, or their host gives up a place at an event or party, but never one a manager keeps them from; the group's managers set anyone's but who hid something; never in a family, which only super admins change
(set MEMBER.member
  (and (!= @old.group.kind "family")
       (or (and (in @old.group.kind "event" "party")
                (or (= @old.person @viewer)
                    (and (!= @old.group.join "self") (in @old.person (household @viewer)))
                    (= @old.guest_of @viewer))
                (= @new.member "cancelled") (!= @old.member "excluded"))
           (and (manages @old.group) (not (hides @old.group))))))
; what the viewer, their household or a ticket of theirs was billed, and what was billed for a group they manage
(read PAYMENT
  (or (in person (household @viewer)) (and (not (blank for)) (in for (household @viewer))) (manages group)))
; every column of a payment
(read PAYMENT (id person for group name amount added stripe_invoice stripe_checkout status) true)
; pay for a place at a party at its price, owed and not yet invoiced: the viewer, not a student, for themselves or an adult in their household, for someone they may buy a place for
(insert PAYMENT
  (and (= @new.group.kind "party") (visible @new.group) (in @new.group.join "direct" "others") (not (student @viewer)) (on_sale @new.group)
       (in @new.person (household @viewer)) (not (student @new.person))
       (= @new.amount @new.group.price) (blank @new.status) (blank @new.stripe_invoice) (blank @new.stripe_checkout) (blank @new.name)
       (not (blank @new.for)) (buys_for @new.group @new.for)))
; take a paid place at a party that takes joining and has room, once its payment is in: the viewer, not a student, for someone they may buy a place for, a guest of theirs brought as theirs
(insert MEMBER
  (and (blank @new.invited) (visible @new.group) (= @new.group.kind "party") (in @new.group.join "direct" "others") (not (blank @new.group.price))
       (on_sale @new.group) (= @new.member "yes") (= @new.added_by @viewer) (not (student @viewer))
       (buys_for @new.group @new.person)
       (or (!= @new.person.source "guest") (= @new.guest_of @viewer))
       (or (blank @new.group.capacity)
           (< (count MEMBER (= group @new.group) (= member "yes")) @new.group.capacity))
       (exists PAYMENT (= group @new.group) (= for @new.person) (blank status))))
; ask for another place on a party's waitlist: a guest, brought by the viewer or someone in their household, or someone the viewer may buy a place for, brought by the viewer
(insert MEMBER
  (and (blank @new.invited) (visible @new.group) (waits_on_sale @new.group) (= @new.member "yes") (= @new.added_by @viewer)
       (or (and (= @new.person.source "guest") (in @new.guest_of (household @viewer)))
           (and (= @new.guest_of @viewer) (not (student @viewer)) (buys_for @new.group @new.person)))))
; pass a party ticket to someone else: its holder, their household, whoever brought them, or the party's hosts
(set MEMBER.person
  (and (= @old.group.kind "party") (= @old.member "yes")
       (or (in @old.person (household @viewer)) (= @old.guest_of @viewer) (runs_list @old.group))))
; the viewer's own and household's effective memberships, the managers of visible groups, and members of groups that show them, but never who else hid something
(read EFFECTIVE_MEMBER
  (or (= person @viewer)
      (and (not (hides group)) (in person (household @viewer)))
      (and (not (hides group)) (not (declines group))
           (or (manages_visible group)
               (sees_members group)))
      (and (answers_visible group) (answers_for @row))
      (runs_answers group)))
; every column of an effective membership
(read EFFECTIVE_MEMBER (id group person reasons) true)

; documents sent to a group whose mail the viewer sees, or no mail and sent to no group, and every document under them
(read DOCUMENT (document_visible @row))
; every column of a document
(read DOCUMENT
  (id parent superseded_by kind relation order name first_page last_page published author url fetch link filename content_id content thumbnail thumbnailed page_count rendered message
   summary key_points repeats digest classified extracted slug hidden source terminal path href)
  true)
; what the mail the viewer may read asks of its readers
(read TODO (document_visible document))
; every column of a to-do
(read TODO (id document point title summary details link due order) true)
; the viewer's own marks on to-dos
(read TODO_MARK (= person @viewer))
; every column of a mark
(read TODO_MARK (id person todo state changed) true)
; the viewer marks a to-do of mail they may read done or saved
(insert TODO_MARK (and (= @new.person @viewer) (document_visible @new.todo.document)))
; the viewer changes their own mark
(set TODO_MARK.state (= @old.person @viewer))
; and when they set it
(set TODO_MARK.changed (= @old.person @viewer))
; the viewer takes their own mark away
(delete TODO_MARK (= @old.person @viewer))
; the bytes and thumbnails of documents and the bytes of mail the viewer may see
(read CONTENT
  (or (exists DOCUMENT @d (or (= content @row) (= thumbnail @row)) (document_visible @d))
      (exists MESSAGE @m (= content @row) (message_visible @m))))
; the thumbnail and picture shown of a photo the viewer may see
(read CONTENT (exists PHOTO @p (or (= thumbnail @row) (= image @row)) (photo_visible @p)))
; the re-encode and crop of a photo the viewer sees whole
(read CONTENT (exists PHOTO @p (or (= reencode @row) (= crop @row)) (photo_visible @p) (photo_whole @p)))
; how the name of a person the viewer may see is said
(read CONTENT (exists PERSON @p (= pronunciation @row) (person_visible @p)))
; the flyer of a group the viewer may see, and how a family's name is said
(read CONTENT (exists GROUP @g (or (= flyer @row) (= share_picture @row) (= pronunciation @row) (= card_picture @row) (= backdrop_picture @row)) (visible @g)))
; the background picture of an invitation page the viewer may see
(read CONTENT (exists INVITE_PAGE @p (= picture @row) (visible @p.group)))
; the screenshot of a report the viewer sent
(read CONTENT (exists REPORT (= screenshot @row) (= added_by @viewer)))
; the preview and picture of a stock picture, to anyone
(read CONTENT (exists STOCK (or (= preview @row) (= picture @row))))
; every column of a document's bytes
(read CONTENT (id hash blob mime size) true)
; every stock picture an image search answered with
(read STOCK true)
; every column of a stock picture
(read STOCK (id source source_id preview_url url download context preview picture) true)
; links between a document and a group, where the viewer may see both
(read DOCUMENT_GROUP (and (document_visible document) (visible group)))
; every column of a link between a document and a group
(read DOCUMENT_GROUP (id document group relation) true)
; anyone but a guest starts a wiki page as its author, and may give it a slug
(insert DOCUMENT
  (and (wiki_page @new) (= @new.author @viewer) (!= @viewer.source "guest") (wiki_content @new.content)))
; anyone but a guest renames a wiki page
(set DOCUMENT.name (and (wiki_page @old) (!= @viewer.source "guest")))
; anyone but a guest rewrites a wiki page
(set DOCUMENT.content (and (wiki_page @old) (!= @viewer.source "guest") (wiki_content @new.content)))
; anyone but a guest moves a wiki page under another, or to the top
(set DOCUMENT.parent (and (wiki_page @old) (!= @viewer.source "guest")))
; anyone but a guest reorders a wiki page among its siblings
(set DOCUMENT.order (and (wiki_page @old) (!= @viewer.source "guest")))
; anyone but a guest adds a side card to a wiki page
(insert DOCUMENT
  (and (= @new.relation "side") (wiki_page @new.parent) (!= @viewer.source "guest") (wiki_content @new.content)))
; anyone but a guest retitles a wiki page's side card
(set DOCUMENT.name (and (= @old.relation "side") (wiki_page @old.parent) (!= @viewer.source "guest")))
; anyone but a guest rewrites a wiki page's side card
(set DOCUMENT.content (and (= @old.relation "side") (wiki_page @old.parent) (!= @viewer.source "guest") (wiki_content @new.content)))
; anyone but a guest reorders a wiki page's side cards
(set DOCUMENT.order (and (= @old.relation "side") (wiki_page @old.parent) (!= @viewer.source "guest")))
; anyone but a guest removes a wiki page's side card
(delete DOCUMENT (and (= @old.relation "side") (wiki_page @old.parent) (!= @viewer.source "guest")))
; a wiki page's author gives it a slug, changes it or takes it away
(set DOCUMENT.slug (and (wiki_page @old) (not (blank @old.author)) (= @old.author @viewer)))
; a wiki page's author hides it from the wiki's lists of pages, or shows it again
(set DOCUMENT.hidden (and (wiki_page @old) (not (blank @old.author)) (= @old.author @viewer)))
; a wiki page's author deletes it once it has no sub-pages
(delete DOCUMENT (and (wiki_page @old) (= @old.author @viewer) (not (exists DOCUMENT (= parent @old) (= kind "wiki")))))

; mail the viewer sent or received, and mail to groups they manage
(read MESSAGE (message_visible @row))
; every column of a message
(read MESSAGE
  (id direction kind group about parent from_person from_address subject header_id content created state detail)
  true)
; the viewer's own deliveries, invitations to the students in their family, deliveries of mail they sent, and of mail to groups they manage
(read RECIPIENT
  (or (= person @viewer)
      (and (in message.kind "invitation" "skip") (child_of_viewer person))
      (= message.from_person @viewer)
      (manages message.group)))
; every column of a delivery but its link token
(read RECIPIENT (id message person provider_id created sent delivered failed detail) true)
; a delivery's link token, to its recipient alone
(read RECIPIENT (token) (= person @viewer))

; app settings
(read SETTING true)
; every column of an app setting
(read SETTING (id app key value) true)
; the birthday charities, to the Birthdays team
(read CHARITY (birthday_team))
; every column of a charity
(read CHARITY (id name description url ein allowed not_allowed_reason added) true)
; the team gives a staff member's birthday its record of a school year, unless they asked to be left out, assigned to someone on the team, giving only to an allowed charity
(insert BIRTHDAY_YEAR
  (and (birthday_team) (person_visible @new.person) (!= @new.person.birthday_participation "skip")
       (or (blank @new.assigned_to) (birthday_helper @new.assigned_to))
       (or (blank @new.charity) @new.charity.allowed)))
; the team assigns a birthday to someone on the team, or takes it back
(set BIRTHDAY_YEAR.assigned_to
  (and (birthday_team) (!= @old.person.birthday_participation "skip")
       (or (blank @new.assigned_to) (birthday_helper @new.assigned_to))))
; the team says when it was assigned
(set BIRTHDAY_YEAR.assigned (birthday_team))
; the team says when the staff member was asked
(set BIRTHDAY_YEAR.contacted (birthday_team))
; the team says who asked
(set BIRTHDAY_YEAR.contacted_by (birthday_team))
; the team records the charity, an allowed one
(set BIRTHDAY_YEAR.charity (and (birthday_team) (or (blank @new.charity) @new.charity.allowed)))
; the team records the staff member's own words
(set BIRTHDAY_YEAR.note (birthday_team))
; the team says when the charity was recorded
(set BIRTHDAY_YEAR.recorded (birthday_team))
; the team says who recorded it
(set BIRTHDAY_YEAR.recorded_by (birthday_team))
; the team says when it went to the newsletter
(set BIRTHDAY_YEAR.published (birthday_team))
; the team says who sent it to the newsletter
(set BIRTHDAY_YEAR.published_by (birthday_team))
; a Birthdays admin removes a year's record
(delete BIRTHDAY_YEAR (admin_of "birthday"))
; the team keeps a staff member's birthday
(set PERSON.birthday (and (birthday_team) (in @old.id (members (slug "staff")))))
; the team keeps how a staff member takes part
(set PERSON.birthday_participation (and (birthday_team) (in @old.id (members (slug "staff")))))
; the team adds an allowed charity; a Birthdays admin also adds one that is not
(insert CHARITY (and (birthday_team) (or @new.allowed (admin_of "birthday"))))
; the team names a charity
(set CHARITY.name (birthday_team))
; the team writes the newsletter's sentence about a charity
(set CHARITY.description (birthday_team))
; the team keeps the page where a donation to a charity is made
(set CHARITY.url (birthday_team))
; the team keeps a charity's tax number
(set CHARITY.ein (birthday_team))
; a Birthdays admin allows a charity, or stops allowing it
(set CHARITY.allowed (admin_of "birthday"))
; a Birthdays admin says why a charity is not allowed
(set CHARITY.not_allowed_reason (admin_of "birthday"))
; a Birthdays admin removes a charity no birthday names
(delete CHARITY (and (admin_of "birthday") (not (exists BIRTHDAY_YEAR (= charity @old)))))
; a Birthdays admin changes Staff Birthdays' settings
(set SETTING.value (and (admin_of "birthday") (= @old.app "birthday")))
; a Birthdays admin adds a Staff Birthdays setting
(insert SETTING (and (admin_of "birthday") (= @new.app "birthday")))
; a Birthdays admin adds someone to a group whose members the Birthdays app is open to, but never an admins group, whose managers alone change it, or a role group the import keeps
(insert MEMBER
  (and (blank @new.invited) (admin_of "birthday") (= @new.member "yes") (!= @new.group.kind "admins") (not (role_group @new.group))
       (in @new.group (select RULE.target (in group (select APP.visible_to (= key "birthday")))))))
; a Birthdays admin takes someone out of a group whose members the Birthdays app is open to, but never an admins group or a role group
(delete MEMBER
  (and (admin_of "birthday") (!= @old.group.kind "admins") (not (role_group @old.group))
       (in @old.group (select RULE.target (in group (select APP.visible_to (= key "birthday")))))))
; apps open to a group the viewer is in
(read APP (exists EFFECTIVE_MEMBER (= group @row.visible_to) (= person @viewer)))
; every column of an app
(read APP (id key name subtitle admins visible_to order) true)
; front-page widgets open to a group the viewer is in
(read WIDGET (exists EFFECTIVE_MEMBER (= group @row.visible_to) (= person @viewer)))
; every column of a widget
(read WIDGET (id key group name icon style descriptions sidebar visible_to order) true)
; the coordinates of a family address the viewer may see; a withheld address is blank, so it matches nothing
(read GEOCODE
  (exists GROUP @f (= kind "family") (= address @row.address) (visible @f)))
; every column of a geocode
(read GEOCODE (id address lat lng) true)
; the invite list services
(read INVITE_SERVICE true)
; every column of an invite list service
(read INVITE_SERVICE (id name description header_row grouped) true)
; the invite list templates
(read INVITE_TEMPLATE true)
; every column of an invite list template
(read INVITE_TEMPLATE (id service order column template) true)
; shared greetings and the viewer's own
(read GREETING (or (blank added_by) (= added_by @viewer)))
; every column of a greeting
(read GREETING (id name format grouped individual added_by) true)
; anyone but a guest adds a greeting of their own
(insert GREETING (and (= @new.added_by @viewer) (!= @viewer.source "guest")))
; a greeting's owner renames it
(set GREETING.name (= @old.added_by @viewer))
; a greeting's owner rewrites it
(set GREETING.format (= @old.added_by @viewer))
; a greeting's owner says whether it addresses a family
(set GREETING.grouped (= @old.added_by @viewer))
; a greeting's owner says whether it addresses one person
(set GREETING.individual (= @old.added_by @viewer))
; a greeting's owner removes it
(delete GREETING (= @old.added_by @viewer))
; the site's themes, the viewer's own, those an invitation the viewer sees is drawn in, and every theme to Gather's admins
(read THEME
  (or (blank added_by) (= added_by @viewer) (admin_of "gather")
      (exists GROUP @g (or (= theme @row) (= envelope @row) (= seal @row) (= liner @row)) (visible @g))))
; every column of a theme
(read THEME (id key name blurb design added_by) true)
; anyone but a guest uploads a theme of their own
(insert THEME (and (= @new.added_by @viewer) (!= @viewer.source "guest")))
; a theme's owner renames it, rewrites its blurb and replaces its design
(set THEME.name (= @old.added_by @viewer))
(set THEME.blurb (= @old.added_by @viewer))
(set THEME.design (= @old.added_by @viewer))
; Gather's admins rename any theme and rewrite its blurb
(set THEME.name (admin_of "gather"))
(set THEME.blurb (admin_of "gather"))
; Gather's admins replace the design of any theme
(set THEME.design (admin_of "gather"))
; Gather's admins make a theme one of the site's own, or make one private to themselves
(set THEME.added_by (and (admin_of "gather") (or (blank @new.added_by) (= @new.added_by @viewer))))
; a theme's owner removes it
(delete THEME (= @old.added_by @viewer))
; Gather's admins remove any theme
(delete THEME (admin_of "gather"))
; the pictures of a theme the viewer may read
(read THEME_PICTURE
  (or (blank theme.added_by) (= theme.added_by @viewer) (admin_of "gather")
      (exists GROUP @g (or (= theme @row.theme) (= envelope @row.theme) (= seal @row.theme) (= liner @row.theme)) (visible @g))))
; every column of a theme picture but its original
(read THEME_PICTURE (id theme name picture) true)
; a theme's owner adds, replaces and removes its pictures
(insert THEME_PICTURE (= @new.theme.added_by @viewer))
(set THEME_PICTURE.original (= @old.theme.added_by @viewer))
(delete THEME_PICTURE (= @old.theme.added_by @viewer))
; Gather's admins remove any theme's pictures
(delete THEME_PICTURE (admin_of "gather"))
; Gather's admins add and replace the pictures of any theme
(insert THEME_PICTURE (admin_of "gather"))
(set THEME_PICTURE.original (admin_of "gather"))

;; Who? admins

; every person, deactivated too
(read PERSON (admin_of "who"))
; which people are hidden
(read PERSON (hidden) (admin_of "who"))
; override anyone's long name
(set PERSON.name_long_override (admin_of "who"))
; override anyone's short name
(set PERSON.name_short_override (admin_of "who"))
; override anyone's sort name
(set PERSON.name_sort_override (admin_of "who"))
; every directory group and plain group, pending too
(read GROUP (and (admin_of "who") (in kind "family" "group" "classroom" "grade" "gradeband" "crew" "department")))
; every directory group's and plain group's memberships, but who hid something
(read MEMBER (and (admin_of "who") (not (declines group)) (in group.kind "family" "group" "classroom" "grade" "gradeband" "crew" "department") (not (hides group))))
; every directory group's and plain group's effective members, but who hid something
(read EFFECTIVE_MEMBER (and (admin_of "who") (not (declines group)) (in group.kind "family" "group" "classroom" "grade" "gradeband" "crew" "department") (not (hides group))))
; the rules that pick each plain group's members
(read RULE (and (admin_of "who") (= group.kind "group")))
; every person's emails, deactivated too
(read PERSON_EMAIL (admin_of "who"))
; every picture's re-encode and crop, to crop it
(read PHOTO (reencode crop) (admin_of "who"))
; the bytes of every picture's re-encode and crop, to crop it
(read CONTENT (and (admin_of "who") (exists PHOTO (or (= reencode @row) (= crop @row)))))
; override anyone's grade
(set PERSON.grade_override (admin_of "who"))
; override anyone's classroom
(set PERSON.classroom_override (admin_of "who"))
; override anyone's crew
(set PERSON.crew_override (admin_of "who"))
; override anyone's department
(set PERSON.department_override (admin_of "who"))
; override anyone's job title
(set PERSON.job_title_override (admin_of "who"))
; override anyone's phone
(set PERSON.phone_override (admin_of "who"))
; write anyone's pronouns
(set PERSON.pronouns (admin_of "who"))
; record how anyone's name is said
(set PERSON.pronunciation_original (admin_of "who"))
; write anyone's about-me words
(set PERSON.facts (admin_of "who"))
; date anyone's about-me words
(set PERSON.facts_updated (admin_of "who"))
; date anyone's picture
(set PERSON.photo_updated (admin_of "who"))
; take anyone out of every view and sign-in; putting them back is for super admins in import mode
(set PERSON.hidden (admin_of "who"))
; make someone a gradeband's room parent
(insert MEMBER
  (and (blank @new.invited) (admin_of "who") (= @new.group.kind "group") (= @new.group.parent.kind "gradeband") (= @new.member "yes")))
; stop someone being a gradeband's room parent
(delete MEMBER (and (admin_of "who") (= @old.group.kind "group") (= @old.group.parent.kind "gradeband")))
; override any family's address
(set GROUP.address_override (and (admin_of "who") (= @old.kind "family")))
; override any family's phone
(set GROUP.phone_override (and (admin_of "who") (= @old.kind "family")))
; write the words under any family's photo
(set GROUP.description (and (admin_of "who") (= @old.kind "family")))
; record how any family's name is said
(set GROUP.pronunciation_original (and (admin_of "who") (= @old.kind "family")))
; a classroom's or grade's color
(set GROUP.color (and (admin_of "who") (in @old.kind "classroom" "grade")))
; a classroom's or grade's place among the others
(set GROUP.order (and (admin_of "who") (in @old.kind "classroom" "grade")))
; add a picture of anyone, any family, or a classroom's or grade's tile
(insert PHOTO (and (admin_of "who") (or (not (blank @new.person)) (in @new.group.kind "family" "classroom" "grade"))))
; move any such picture among its person's or group's
(set PHOTO.order (and (admin_of "who") (or (not (blank @old.person)) (in @old.group.kind "family" "classroom" "grade"))))
; crop any such picture: the box's left edge
(set PHOTO.crop_left (and (admin_of "who") (or (not (blank @old.person)) (in @old.group.kind "family" "classroom" "grade"))))
; crop any such picture: the box's top edge
(set PHOTO.crop_top (and (admin_of "who") (or (not (blank @old.person)) (in @old.group.kind "family" "classroom" "grade"))))
; crop any such picture: the box's width
(set PHOTO.crop_width (and (admin_of "who") (or (not (blank @old.person)) (in @old.group.kind "family" "classroom" "grade"))))
; crop any such picture: the box's height
(set PHOTO.crop_height (and (admin_of "who") (or (not (blank @old.person)) (in @old.group.kind "family" "classroom" "grade"))))
; remove any such picture
(delete PHOTO (and (admin_of "who") (or (not (blank @old.person)) (in @old.group.kind "family" "classroom" "grade"))))
; the directory's site-wide settings: how old a picture or about-me words may get, the staff color, the privacy links
(set SETTING.value
  (and (admin_of "who") (= @old.app "platform")
       (in @old.key "Facts Stale Years" "Family Photo Stale Years" "Photo Stale Years" "Staff Color"
           "Helios Who Opt-In URL" "Veracross Preferences URL")))

;; When admins

; every calendar group: events, days and their parts
(read GROUP (and (admin_of "when") (in kind "event" "day" "day_part")))
; add an event under a category, live
(insert GROUP (and (admin_of "when") (= @new.kind "event") (= @new.parent.kind "category")))
; add a top-level category
(insert GROUP (and (admin_of "when") (= @new.kind "category") (blank @new.parent)))
; a top-level category's name
(set GROUP.name (and (admin_of "when") (= @old.kind "category") (blank @old.parent)))
; a top-level category's description
(set GROUP.description (and (admin_of "when") (= @old.kind "category") (blank @old.parent)))
; whether When's filter starts with a top-level category on
(set GROUP.default (and (admin_of "when") (= @old.kind "category") (blank @old.parent)))
; a top-level category's place among the others
(set GROUP.order (and (admin_of "when") (= @old.kind "category") (blank @old.parent)))
; a top-level category's slug, the word saved searches name it by
(set GROUP.slug (and (admin_of "when") (= @old.kind "category") (blank @old.parent)))
; who may add events under a top-level category
(set GROUP.adding (and (admin_of "when") (= @old.kind "category") (blank @old.parent)))
; a top-level category nothing sits under
(delete GROUP (and (admin_of "when") (= @old.kind "category") (blank @old.parent) (not (exists GROUP (= parent @old)))))
; a top-level category's picture
(insert PHOTO (and (admin_of "when") (= @new.group.kind "category") (blank @new.group.parent)))
; remove a top-level category's picture
(delete PHOTO (and (admin_of "when") (= @old.group.kind "category") (blank @old.group.parent)))
; open, cancel or close an event
(set GROUP.status (and (admin_of "when") (= @old.kind "event")))
; put an event on the calendar or take it off
(set GROUP.listed (and (admin_of "when") (= @old.kind "event")))
; name the group of those coming to an event
(set GROUP.rsvp_yes (and (admin_of "when") (= @old.kind "event")))
; name the group of those not coming to an event
(set GROUP.rsvp_no (and (admin_of "when") (= @old.kind "event")))
; where every calendar group came from
(read GROUP_SOURCE (and (admin_of "when") (in group.kind "event" "day" "day_part")))
; every event's invitees and hosts
(read MEMBER (and (admin_of "when") (= group.kind "event")))
; make a plain group to manage events
(insert GROUP (and (admin_of "when") (= @new.kind "group")))
; name the group that manages an event, or what manages an event's managers
(set GROUP.managed_by (and (admin_of "when") (or (= @old.kind "event") (managers_for @old "event"))))
; every event's managers
(read GROUP (and (admin_of "when") (managers_for @row "event")))
; who manages events
(read MEMBER (and (admin_of "when") (managers_for group "event")))
; who in effect manages events
(read EFFECTIVE_MEMBER (and (admin_of "when") (managers_for group "event")))
; make someone a host of an event
(insert MEMBER
  (and (blank @new.invited) (admin_of "when") (managers_for @new.group "event")))
; make someone a host of an event again, or keep them from being one
(set MEMBER.member (and (admin_of "when") (managers_for @old.group "event")))
; stop someone being a host of an event
(delete MEMBER (and (admin_of "when") (managers_for @old.group "event")))
; every event's effective invitees
(read EFFECTIVE_MEMBER (and (admin_of "when") (= group.kind "event")))
; the rules that say who events and day parts are for
(read RULE (and (admin_of "when") (in group.kind "event" "day_part")))
; all mail about events
(read MESSAGE (and (admin_of "when") (= group.kind "event")))
; the bytes of all mail about events
(read CONTENT (and (admin_of "when") (exists MESSAGE (= content @row) (= group.kind "event"))))
; every delivery of mail about events
(read RECIPIENT (and (admin_of "when") (= message.group.kind "event")))

;; Team admins

; every activity
(read GROUP (and (admin_of "team") (in kind "activity")))
; open, finish, cancel or close an activity
(set GROUP.status (and (admin_of "team") (in @old.kind "activity")))
; name the group of those coming to an activity
(set GROUP.rsvp_yes (and (admin_of "team") (= @old.kind "activity")))
; name the group of those not coming to an activity
(set GROUP.rsvp_no (and (admin_of "team") (= @old.kind "activity")))
; every activity's volunteers
(read MEMBER (and (admin_of "team") (in group.kind "activity")))
; every activity's leads group
(read GROUP (and (admin_of "team") (leads_for @row "activity")))
; every activity's co-chairs
(read MEMBER (and (admin_of "team") (leads_for group "activity")))
; make a plain group to manage activities
(insert GROUP (and (admin_of "team") (= @new.kind "group")))
; name the group that manages an activity, or what manages an activity's managers
(set GROUP.managed_by (and (admin_of "team") (or (= @old.kind "activity") (managers_for @old "activity"))))
; every activity's managers
(read GROUP (and (admin_of "team") (managers_for @row "activity")))
; who manages activities
(read MEMBER (and (admin_of "team") (managers_for group "activity")))
; who in effect manages activities
(read EFFECTIVE_MEMBER (and (admin_of "team") (managers_for group "activity")))
; make someone a manager of an activity
(insert MEMBER
  (and (blank @new.invited) (admin_of "team") (managers_for @new.group "activity")))
; make someone a manager of an activity again, or keep them from being one
(set MEMBER.member (and (admin_of "team") (managers_for @old.group "activity")))
; stop someone being a manager of an activity
(delete MEMBER (and (admin_of "team") (managers_for @old.group "activity")))
; every activity's effective volunteers
(read EFFECTIVE_MEMBER (and (admin_of "team") (in group.kind "activity")))
; Team's introduction and expense form
(set SETTING.value (and (admin_of "team") (= @old.app "team")))
; a Team setting not yet written
(insert SETTING (and (admin_of "team") (= @new.app "team")))
; an old Team address and where it goes now
(insert REDIRECT (and (admin_of "team") (= @new.app "team")))
; where an old Team address goes
(set REDIRECT.new (and (admin_of "team") (= @old.app "team")))
; which old Team address it is
(set REDIRECT.old (and (admin_of "team") (= @old.app "team")))
; an old Team address no longer kept
(delete REDIRECT (and (admin_of "team") (= @old.app "team")))
; the rules that say who activities are for
(read RULE (and (admin_of "team") (in group.kind "activity")))
; all mail about activities
(read MESSAGE (and (admin_of "team") (in group.kind "activity")))
; the bytes of all mail about activities
(read CONTENT (and (admin_of "team") (exists MESSAGE (= content @row) (in group.kind "activity"))))
; every delivery of mail about activities
(read RECIPIENT (and (admin_of "team") (in message.group.kind "activity")))

;; Celebrate admins, and for a celebration drawn from an invitation, its co-hosts

; every party and celebration of a celebration the viewer runs
(read GROUP (and (in kind "party" "celebration") (runs_celebration @row)))
; open, cancel or close a party or celebration
(set GROUP.status (and (in @old.kind "party" "celebration") (runs_celebration @old)))
; dress Celebrate for a celebration in one of the site's themes or one the viewer uploaded
(set GROUP.theme (and (= @old.kind "celebration") (runs_celebration @old) (usable_theme @new.theme)))
; name the event a celebration is drawn from
(set GROUP.invitation (and (admin_of "celebrate") (= @new.kind "celebration")
                           (or (blank @new.invitation) (and (= @new.invitation.kind "event") (not (blank @new.invitation.theme))))))
; put a celebration's party tickets on sale or take them off, say whether an event's RSVP box offers payment, or put one of its tickets or add-ons on sale or take it off
(set GROUP.sales_closed
  (or (and (= @old.kind "celebration") (runs_celebration @old))
      (and (in @old.kind "event" "ticket" "item") (runs_list @old))))
; name the group of those coming to a party
(set GROUP.rsvp_yes (and (= @old.kind "party") (runs_celebration @old)))
; name the group of those not coming to a party
(set GROUP.rsvp_no (and (= @old.kind "party") (runs_celebration @old)))
; the ticket holders and hosts of the parties and celebrations the viewer runs
(read MEMBER (and (in group.kind "party" "celebration") (runs_celebration group)))
; every payment for what the viewer runs
(read PAYMENT (runs_celebration group))
; say where a payment stands
(set PAYMENT.status (runs_celebration @old.group))
; say who pays
(set PAYMENT.person (runs_celebration @old.group))
; Celebrate's introduction and ticket note
(set SETTING.value (and (admin_of "celebrate") (= @old.app "celebrate")))
; a Celebrate setting not yet written
(insert SETTING (and (admin_of "celebrate") (= @new.app "celebrate")))
; make a plain group of one's own to host a party, seen by its managers alone, or a waitlist under a party one runs, seen as the party is
(insert GROUP
  (and (= @new.kind "group") (= @new.added_by @viewer)
       (or (admin_of "celebrate") (exists GROUP @c (= kind "celebration") (cohosts_celebration @c)))
       (or (and (blank @new.parent) (blank @new.visible_to) (blank @new.members_visible_to))
           (and (= @new.parent.kind "party") (runs_celebration @new.parent)
                (= @new.visible_to @new.parent.visible_to) (= @new.members_visible_to @new.parent.visible_to)))))
; add a celebration under the Celebrate category
(insert GROUP
  (and (admin_of "celebrate") (= @new.kind "celebration") (= @new.parent (slug "celebrate"))
       (= @new.added_by @viewer) (blank @new.managed_by) (blank @new.url)))
; name the group that hosts a party, or what manages a party's hosts
(set GROUP.managed_by (or (and (= @old.kind "party") (runs_celebration @old)) (runs_party_hosts @old)))
; the hosts of the parties the viewer runs
(read GROUP (runs_party_hosts @row))
; who hosts those parties
(read MEMBER (runs_party_hosts group))
; who in effect hosts those parties
(read EFFECTIVE_MEMBER (runs_party_hosts group))
; make someone a host of such a party
(insert MEMBER
  (and (blank @new.invited) (runs_party_hosts @new.group)))
; make someone a host of such a party again, or keep them from being one
(set MEMBER.member (runs_party_hosts @old.group))
; stop someone being a host of such a party
(delete MEMBER (runs_party_hosts @old.group))
; the waitlists of the parties the viewer runs
(read GROUP (and (party_waitlist @row) (runs_celebration @row)))
; who waits on those waitlists
(read MEMBER (and (party_waitlist group) (runs_celebration group)))
; the effective members of the parties and celebrations the viewer runs
(read EFFECTIVE_MEMBER (and (in group.kind "party" "celebration") (runs_celebration group)))
; the rules that say who those parties and celebrations are for
(read RULE (and (in group.kind "party" "celebration") (runs_celebration group)))
; all mail about those parties and celebrations
(read MESSAGE (and (in group.kind "party" "celebration") (runs_celebration group)))
; the bytes of that mail
(read CONTENT (exists MESSAGE (= content @row) (in group.kind "party" "celebration") (runs_celebration group)))
; every delivery of that mail
(read RECIPIENT (and (in message.group.kind "party" "celebration") (runs_celebration message.group)))

;; Celebrate admins, for the invitation a celebration they run is drawn from

; the invitation, its hosts and the groups of its answers
(read GROUP (runs_celebration_list @row))
; who is on its list, hosts it and answered it
(read MEMBER (runs_celebration_list group))
; who is in effect on its list and hosts it
(read EFFECTIVE_MEMBER (runs_celebration_list group))
; the guests from outside on its list
(read PERSON (and (= @row.source "guest") (exists MEMBER (= person @row) (runs_celebration_invitation group))))
; their addresses
(read PERSON_EMAIL (exists MEMBER (= person @row.person) (runs_celebration_invitation group)))
; outside people billed for a celebration the viewer runs, its parties or what its invitation sells, whether or not they hold a place
(read PERSON (and (= @row.source "guest") (exists PAYMENT @bill (= person @row) (runs_billed @bill.group))))
; their addresses
(read PERSON_EMAIL (and (= @row.person.source "guest") (exists PAYMENT @bill (= person @row.person) (runs_billed @bill.group))))
; the rules that build its list
(read RULE (runs_celebration_invitation group))
; its invitations and other mail
(read MESSAGE (runs_celebration_invitation group))
; the bytes of that mail
(read CONTENT (exists MESSAGE (= content @row) (runs_celebration_invitation group)))
; every delivery of that mail
(read RECIPIENT (runs_celebration_invitation message.group))

;; Mail lists

; anyone but a guest makes a mail list, a plain group under nothing and linking nowhere, run by a group they are in, seen by its managers or by everyone
(insert GROUP
  (and (= @new.kind "group") (blank @new.parent) (blank @new.url)
       (= @new.status "open") (not (blank @new.slug)) (= @new.added_by @viewer)
       (!= @viewer.source "guest")
       (exists EFFECTIVE_MEMBER (= group @new.managed_by) (= person @viewer))
       (or (blank @new.visible_to) (= @new.visible_to (slug "everyone")))
       (or (blank @new.members_visible_to) (= @new.members_visible_to (slug "everyone")))))
; a mail list's managers rename it
(set GROUP.name (runs_list @old))
; a mail list's managers change its address or take it away
(set GROUP.slug (runs_list @old))
; a mail list's managers describe it
(set GROUP.description (runs_list @old))
; a mail list's managers say who may post to it
(set GROUP.posting (runs_list @old))
; a mail list's managers say who may reply to its posts
(set GROUP.replying (runs_list @old))
; a mail list's managers show it to its managers alone, its own members, or everyone, but what was cancelled, perhaps while it waited for approval, is shown again only by whoever runs what it sits under
(set GROUP.visible_to
  (and (runs_list @old)
       (or (blank @new.visible_to)
           (and (or (= @new.visible_to @old.id) (= @new.visible_to (slug "everyone")))
                (or (!= @old.status "cancelled") (blank @old.parent) (event_alone @old) (runs_list @old.parent))))))
; a mail list's managers show who is on it to its managers alone, its own members, or everyone
(set GROUP.members_visible_to
  (and (runs_list @old)
       (or (blank @new.members_visible_to) (= @new.members_visible_to @old.id)
           (= @new.members_visible_to (slug "everyone")))))
; a group's managers close it, open it again or say it happened, and whoever runs what it sits under approves it, and opens it again once closed or cancelled, but for what sits under nothing and an event on its own
(set GROUP.status
  (and (runs_list @old) (in @new.status "open" "closed" "done")
       (or (runs_list @old.parent)
           (and (!= @old.status "pending")
                (or (in @old.status "open" "done") (= @new.status "closed") (blank @old.parent) (event_alone @old))))))
; a group's managers say when it starts, unless the calendar import brings it
(set GROUP.start (and (runs_list @old) (not (sourced @old))))
; a group's managers say when it ends, unless the calendar import brings it
(set GROUP.end (and (runs_list @old) (not (sourced @old))))
; a group's managers say where it happens, unless the calendar import brings it
(set GROUP.location (and (runs_list @old) (not (sourced @old))))
(set GROUP.place (and (runs_list @old) (not (sourced @old))))
; a group's managers say in words when it happens
(set GROUP.timing (runs_list @old))
; a group's managers write the line under its name
(set GROUP.subtitle (runs_list @old))
; a group's managers say how many places it has
(set GROUP.capacity (runs_list @old))
; a party's hosts set its price
(set GROUP.price (and (runs_list @old) (in @old.kind "party" "ticket" "item")))
; an event's hosts say whether a ticket's or item's price only suggests what to pay
(set GROUP.pricing (and (runs_list @old) (in @old.kind "ticket" "item")))
(set GROUP.donation_amounts (and (runs_list @old) (= @old.kind "item")))
; an event's hosts say who a ticket is for by age
(set GROUP.ages (and (runs_list @old) (= @old.kind "ticket")))
; an event's hosts say the most of an item one buyer takes
(set GROUP.per_person (and (runs_list @old) (= @old.kind "item")))
; a party's hosts, and Celebrate admins for a celebration, give its street address
(set GROUP.address_override (and (runs_list @old) (in @old.kind "party" "celebration")))
; a party's hosts bill a place they give at its price, owed and not yet invoiced
(insert PAYMENT
  (and (= @new.group.kind "party") (runs_list @new.group) (= @new.amount @new.group.price)
       (blank @new.status) (blank @new.stripe_invoice) (blank @new.stripe_checkout) (blank @new.name)))
; a party's hosts say what its price is per
(set GROUP.unit (and (runs_list @old) (= @old.kind "party")))
; a party's hosts say how many it needs to go ahead
(set GROUP.minimum (and (runs_list @old) (= @old.kind "party")))
; a party's hosts say whether a student's place needs a parent with one
(set GROUP.parent_ticket_required (and (runs_list @old) (= @old.kind "party")))
; a party's hosts say how parents take part: drop-off only, parents welcome, or a parent required
(set GROUP.parent_attendance (and (runs_list @old) (= @old.kind "party")))
; a party's hosts say who else it is for, in words
(set GROUP.restriction (and (runs_list @old) (= @old.kind "party")))
; a party's hosts give it a waitlist, naming a group under it, or take it away
(set GROUP.waitlist
  (and (runs_list @old) (= @old.kind "party") (or (blank @new.waitlist) (= @new.waitlist.parent @old.id))))
; a group's managers give it a poster
(set GROUP.flyer_original (runs_list @old))
; a party's or event's hosts, and whoever runs a celebration, give it its own link preview picture
(set GROUP.share_picture_original (and (in @old.kind "party" "celebration" "event") (runs_list @old)))
; a group's managers say whether whoever newly comes onto its guest list is sent the invitation at once
(set GROUP.auto_invite (runs_list @old))
; a group's managers say how many days before it those who have not answered get a reminder, and how many days after the invitation those who have not opened it get it again
(set GROUP.remind_days (runs_list @old))
(set GROUP.remind_after_days (runs_list @old))
(set GROUP.resend_days (runs_list @old))
; a group's managers word its invitation email's subject and message
(set GROUP.invite_subject (runs_list @old))
(set GROUP.invite_message (runs_list @old))
(set GROUP.invite_picture (runs_list @old))
(set GROUP.rsvp_style (and (= @old.kind "event") (runs_list @old)))
; an event's hosts choose the design Helios Gather draws its invitation in, from the site's themes and their own
(set GROUP.theme (and (= @old.kind "event") (runs_list @old) (usable_theme @new.theme)))
(set GROUP.envelope (and (= @old.kind "event") (runs_list @old) (usable_theme @new.envelope)))
(set GROUP.liner (and (= @old.kind "event") (runs_list @old) (usable_theme @new.liner)))
(set GROUP.seal (and (= @old.kind "event") (runs_list @old) (usable_theme @new.seal)))
(set GROUP.design (and (= @old.kind "event") (runs_list @old)))
(set GROUP.hosted_by (and (= @old.kind "event") (runs_list @old)))
(set GROUP.card_picture_original (and (= @old.kind "event") (runs_list @old)))
(set GROUP.backdrop_picture_original (and (= @old.kind "event") (runs_list @old)))
; an event's hosts link the album that holds every photo of it
(set GROUP.album (and (= @old.kind "event") (runs_list @old)))
; an event's hosts let its guests answer Maybe, or stop offering it
(set GROUP.maybe (and (= @old.kind "event") (runs_list @old)))
; an event's hosts give its invitation a question
(insert QUESTION (and (= @new.group.kind "event") (runs_list @new.group)))
; an event's hosts reorder its questions
(set QUESTION.order (runs_list @old.group))
; an event's hosts reword a question
(set QUESTION.text (runs_list @old.group))
; an event's hosts change how a question is answered
(set QUESTION.kind (runs_list @old.group))
; an event's hosts change a question's choices
(set QUESTION.choices (runs_list @old.group))
; an event's hosts change whom a question is asked of
(set QUESTION.asked (runs_list @old.group))
; an event's hosts make a question required or not
(set QUESTION.required (runs_list @old.group))
; an event's hosts ask a question only of those who say yes, or of everyone
(set QUESTION.going_only (runs_list @old.group))
; an event's hosts take a question away, with its answers
(delete QUESTION (runs_list @old.group))
; a guest's household answers a question asked of each guest for them, a family answers one asked once of each family, and the hosts answer for anyone
(insert ANSWER (answers_question @new))
; and changes the answer
(set ANSWER.value (answers_question @old))
; and stamps when
(set ANSWER.added (answers_question @old))
; and who
(set ANSWER.added_by (and (answers_question @old) (= @new.added_by @viewer)))
; and takes it back
(delete ANSWER (answers_question @old))
; anyone who sees an event writes its hosts a note, as themselves
(insert COMMENT
  (and (= @new.group.kind "event") (visible @new.group) (= @new.person @viewer) (blank @new.reply_to)))
; an event's hosts reply to a guest's note, as themselves
(insert COMMENT
  (and (runs_list @new.group) (= @new.person @viewer) (not (blank @new.reply_to)) (= @new.reply_to.group @new.group)))
; the writer takes their note back, and the hosts take away any
(delete COMMENT (or (= @old.person @viewer) (runs_list @old.group)))
; an event's hosts add pages to its invitation, write them, order them and take them away
(insert INVITE_PAGE (and (= @new.group.kind "event") (runs_list @new.group)))
(set INVITE_PAGE.order (runs_list @old.group))
(set INVITE_PAGE.title (runs_list @old.group))
(set INVITE_PAGE.body (runs_list @old.group))
(set INVITE_PAGE.background (runs_list @old.group))
(set INVITE_PAGE.picture_original (runs_list @old.group))
(delete INVITE_PAGE (runs_list @old.group))
; whoever runs a celebration adds its pages, gives them their addresses, writes them, orders them and takes them away
(insert CELEBRATION_PAGE (and (= @new.group.kind "celebration") (runs_celebration @new.group)))
(set CELEBRATION_PAGE.slug (runs_celebration @old.group))
(set CELEBRATION_PAGE.title (runs_celebration @old.group))
(set CELEBRATION_PAGE.body (runs_celebration @old.group))
(set CELEBRATION_PAGE.order (runs_celebration @old.group))
(set CELEBRATION_PAGE.audience (runs_celebration @old.group))
(delete CELEBRATION_PAGE (runs_celebration @old.group))
(set GROUP.guests_invited_by
  (and (= @old.kind "activity") (runs_list @old)
       (or (blank @new.guests_invited_by) (sees_members @new.guests_invited_by))))
; a group's managers say who may join it by themselves and add others
(set GROUP.join (runs_list @old))
; a group's managers say whose members may join it, naming only a group whose members they see
(set GROUP.eligible (and (runs_list @old) (or (blank @new.eligible) (sees_members @new.eligible))))
; a group's managers say who may add groups under it
(set GROUP.adding (runs_list @old))
; a group's managers say who hears of sign-ups and additions on it and under it, naming only a group whose members they see
(set GROUP.notify (and (runs_list @old) (or (blank @new.notify) (sees_members @new.notify))))
; a group's managers open it to offers to co-chair it, naming a group under it, or close it
(set GROUP.chair_offers (and (runs_list @old) (or (blank @new.chair_offers) (= @new.chair_offers.parent @old.id))))
; a group's managers give it a co-chair offers group: open, under it, joined directly by its own members alone, seen as it is, and who offered seen by its managers alone
(insert GROUP
  (and (= @new.kind "group") (runs_list @new.parent) (= @new.status "open") (= @new.added_by @viewer)
       (blank @new.managed_by) (blank @new.url) (= @new.join "direct") (= @new.eligible @new.parent)
       (= @new.visible_to @new.parent.visible_to) (blank @new.members_visible_to)))
; a group's managers name the group under it of those who lead it, or take it away
(set GROUP.leads (and (runs_list @old) (or (blank @new.leads) (= @new.leads.parent @old.id))))
; a group's managers give it a leads group: open, under it, joined by nobody by themselves, it and who is in it seen as it is
(insert GROUP
  (and (= @new.kind "group") (runs_list @new.parent) (= @new.status "open") (= @new.added_by @viewer)
       (blank @new.managed_by) (blank @new.url) (blank @new.join) (blank @new.eligible)
       (or (blank @new.visible_to) (= @new.visible_to @new.parent.visible_to))
       (or (blank @new.members_visible_to) (= @new.members_visible_to @new.parent.visible_to))))
; a group's managers place it among the groups beside it
(set GROUP.order (runs_list @old))
; a group's managers move it under another group they run that takes its kind, so nothing waiting for approval is taken somewhere its hosts approve it themselves
(set GROUP.parent (and (runs_list @old) (not (blank @new.parent)) (runs_list @new.parent) (child_kind @new)))
; a group's managers add a group or heading under it, live, seen as it is or by its managers alone
(insert GROUP
  (and (runs_list @new.parent) (child_kind @new) (= @new.status "open") (= @new.added_by @viewer)
       (blank @new.managed_by) (blank @new.url)
       (or (blank @new.visible_to) (= @new.visible_to @new.parent.visible_to))
       (or (blank @new.members_visible_to) (= @new.members_visible_to @new.parent.members_visible_to))))
; anyone who sees a group that takes additions adds one under it, live or waiting for its managers as its adding says, seen as it is, but neither a heading nor something an event sells
(insert GROUP
  (and (visible @new.parent) (in @new.parent.adding "anyone" "approval") (not (in @new.kind "category" "ticket" "item")) (child_kind @new)
       (!= @viewer.source "guest") (= @new.added_by @viewer) (blank @new.managed_by) (blank @new.url)
       (= @new.visible_to @new.parent.visible_to) (= @new.members_visible_to @new.parent.members_visible_to)
       (or (and (= @new.parent.adding "anyone") (= @new.status "open")) (= @new.status "pending"))))
; anyone but a guest adds an event under a category, live, that nobody finds on the calendar: invite-only, seen by its managers alone until they show it to its guests, or unlisted, reached by its link
(insert GROUP
  (and (= @new.kind "event") (= @new.parent.kind "category") (!= @viewer.source "guest") (= @new.added_by @viewer)
       (blank @new.managed_by) (blank @new.url) (= @new.status "open")
       (usable_theme @new.theme) (usable_theme @new.envelope) (usable_theme @new.seal) (usable_theme @new.liner)
       (or (blank @new.visible_to) (and (= @new.visible_to @new.parent.visible_to) (not @new.listed)))))
; whoever added an event or party that has no managers gives it a plain group of their own to manage it, so they host it
(set GROUP.managed_by
  (and (in @old.kind "event" "party") (= @old.added_by @viewer) (blank @old.managed_by)
       (= @new.managed_by.kind "group") (= @new.managed_by.added_by @viewer) (= @new.managed_by.managed_by @new.managed_by)
       (not (exists GROUP (= managed_by @new.managed_by) (!= id @new.managed_by) (!= id @old.id)))))
; an event's hosts take it off the calendar, or put it on to wait for approval
(set GROUP.listed (and (= @old.kind "event") (runs_list @old) (or (not @new.listed) (= @new.status "pending"))))
; an event's hosts send it for approval as they put it on the calendar
(set GROUP.status (and (= @old.kind "event") (runs_list @old) (= @new.status "pending") @new.listed (not @old.listed)))
; the hosts of an event on its own open one waiting for approval as they take it off the calendar
(set GROUP.status (and (event_alone @old) (runs_list @old) (= @old.status "pending") (= @new.status "open") (not @new.listed)))
; an event's hosts name the group under it of those it is for
(set GROUP.audience (and (= @old.kind "event") (runs_list @old) (= @new.audience.parent @old.id)))
; a group's managers remove one under it, but for an event, that holds no one and nothing but its own answer, waitlist, co-chair offers and leads groups, with no one waiting
(delete GROUP
  (and (not (blank @old.parent)) (runs_list @old.parent) (!= @old.kind "event")
       (not (exists GROUP @c (= parent @old) (not (goes_with @c @old))))
       (not (exists MEMBER (or (= group @old) (= group @old.waitlist)))) (not (exists RULE (= group @old)))
       (not (exists PAYMENT (= group @old)))))
; whoever runs every group a plain group manages runs that group too: makes someone a co-chair, or stops them being one
(insert MEMBER
  (and (blank @new.invited) (= @new.group.kind "group") (not (role_group @new.group)) (= @new.member "yes")
       (runs_all_managed @new.group)))
; and takes someone out of it
(delete MEMBER
  (and (= @old.group.kind "group") (not (role_group @old.group))
       (runs_all_managed @old.group)))
; a group's managers give it a plain group of its own to manage it, one managing nothing else
(set GROUP.managed_by
  (and (runs_list @old) (= @new.managed_by.kind "group") (not (role_group @new.managed_by))
       (not (exists GROUP (= managed_by @new.managed_by) (!= id @new.managed_by) (!= id @old.id)))))
; Team admins mark an activity the community most needs hands for
(set GROUP.priority (and (admin_of "team") (= @old.kind "activity")))
; a mail list's managers give it a rule naming only groups and people whose members they may see, and reaching under a group only one they manage
(insert RULE
  (and (runs_list @new.group)
       (or (blank @new.target) (sees_members @new.target))
       (or (not @new.under) (manages @new.target) (super_admin))
       (or (blank @new.within) (sees_members @new.within))
       (or (blank @new.person) (person_visible @new.person))))
; a mail list's managers reorder its rules
(set RULE.order (runs_list @old.group))
; a mail list's managers take a rule away
(delete RULE (runs_list @old.group))
; a mail list's managers put someone on it by hand, or keep someone off it; an admins group's members follow its own rules, and a past celebration's party takes nobody new once it has happened
(insert MEMBER
  (and (blank @new.invited) (runs_list @new.group) (!= @new.group.kind "admins") (in @new.member "yes" "excluded")
       (not (and (past_celebration_party @new.group) (< @new.group.start now)))))
; a mail list's managers turn a hand addition into a keeping off, or back
(set MEMBER.member (and (runs_list @old.group) (!= @old.group.kind "admins") (in @new.member "yes" "excluded")))
; a mail list's managers take away a hand addition or a keeping off
(delete MEMBER (and (runs_list @old.group) (!= @old.group.kind "admins")))
; whoever runs a group adds someone outside the directory, by name alone, to put on one by hand, as does anyone but a student who sees a party they could buy a place at or wait for, to bring as their guest
(insert PERSON (source name_long_override child)
  (and (= @new.source "guest") (!= @viewer.source "guest") (brings_guests)))
; and gives them their address
(insert PERSON_EMAIL
  (and (= @new.source "guest") (= @new.person.source "guest") (!= @viewer.source "guest") (brings_guests)))
; a mail list's managers give it another address
(insert ALIAS (and (not @new.hidden) (exists GROUP @l (= id @new.target) (runs_list @l))))
; a mail list's managers take one of its other addresses away, but never a past ID
(delete ALIAS (and (not @old.hidden) (exists GROUP @l (= id @old.target) (runs_list @l))))

;; Home admins

; every plain group and admins group
(read GROUP (and (admin_of "home") (in kind "group" "admins")))
; the members of plain groups and admins groups, but who hid something
(read MEMBER (and (admin_of "home") (home_reads group)))
; the effective members of plain groups and admins groups, but who hid something
(read EFFECTIVE_MEMBER (and (admin_of "home") (home_reads group)))
; the rules that pick plain groups' and admins groups' members
(read RULE (and (admin_of "home") (in group.kind "group" "admins")))
; every app, whoever it is open to
(read APP (admin_of "home"))
; every front-page widget, whoever it is open to
(read WIDGET (admin_of "home"))
; rename an app, change its subtitle, its place, or whom it is open to
(set APP.name (admin_of "home"))
; and its subtitle
(set APP.subtitle (admin_of "home"))
; and its place in the app switch
(set APP.order (admin_of "home"))
; and whom it is open to
(set APP.visible_to (admin_of "home"))
; add a section of links
(insert WIDGET (and (admin_of "home") (= @new.key "links")))
; take a section of links away
(delete WIDGET (and (admin_of "home") (= @old.key "links")))
; a widget's heading
(set WIDGET.name (admin_of "home"))
; its mark
(set WIDGET.icon (admin_of "home"))
; how its links or apps are laid out
(set WIDGET.style (admin_of "home"))
; whether descriptions show
(set WIDGET.descriptions (admin_of "home"))
; whether it shows in the rail
(set WIDGET.sidebar (admin_of "home"))
; whom it shows to
(set WIDGET.visible_to (admin_of "home"))
; its place on the page
(set WIDGET.order (admin_of "home"))
; the front page's row layout
(insert SETTING (and (admin_of "home") (= @new.app "home") (= @new.key "layout")))
; and change it
(set SETTING.value (and (admin_of "home") (= @old.app "home") (= @old.key "layout")))
; start a plain group: a section's group, a link in a section, or the group a thing on the page shows to
(insert GROUP (and (admin_of "home") (= @new.kind "group") (blank @new.slug) (or (blank @new.parent) (home_section @new.parent))))
; a section's or a link's name
(set GROUP.name (and (admin_of "home") (home_thing @old)))
; a link's description
(set GROUP.description (and (admin_of "home") (home_thing @old)))
; a link's address
(set GROUP.url (and (admin_of "home") (home_thing @old)))
; whom a section or a link shows to
(set GROUP.visible_to (and (admin_of "home") (home_thing @old)))
; a link's place in its section
(set GROUP.order (and (admin_of "home") (home_thing @old)))
; move a link into another section
(set GROUP.parent (and (admin_of "home") (home_thing @old) (home_section @old.parent) (home_section @new.parent)))
; take a link away
(delete GROUP (and (admin_of "home") (home_thing @old) (home_section @old.parent)))
; take away a plain group nothing names any longer: a section after its widget, or the group a thing on the page showed to
(delete GROUP (and (admin_of "home") (home_group @old) (blank @old.parent) (not @old.listed)))
; a rule of the group a thing on the page shows to, naming only groups and people whose members they may see, and reaching under a group only one they manage
(insert RULE
  (and (admin_of "home") (home_audience @new.group)
       (or (blank @new.target) (home_reads @new.target) (sees_members @new.target))
       (or (not @new.under) (manages @new.target))
       (or (blank @new.within) (home_reads @new.within) (sees_members @new.within))
       (or (blank @new.person) (person_visible @new.person))))
; and take it away
(delete RULE (and (admin_of "home") (home_audience @old.group)))
; someone named by hand in the group a thing on the page shows to
(insert MEMBER
  (and (blank @new.invited) (admin_of "home") (home_audience @new.group) (= @new.member "yes")))
; and take them off
(delete MEMBER (and (admin_of "home") (home_audience @old.group)))
; a section's or a link's picture
(insert PHOTO (and (admin_of "home") (home_thing @new.group)))
; take it away
(delete PHOTO (and (admin_of "home") (home_thing @old.group)))

;; Wiki admins

; give any wiki page a slug, change it or take it away
(set DOCUMENT.slug (and (admin_of "wiki") (wiki_page @old)))
; hide any wiki page from the wiki's lists of pages, or show it again
(set DOCUMENT.hidden (and (admin_of "wiki") (wiki_page @old)))
; any wiki page with no sub-pages
(delete DOCUMENT (and (admin_of "wiki") (wiki_page @old) (not (exists DOCUMENT (= parent @old) (= kind "wiki")))))

;; Photo albums

; the viewer keeps the photo album @a: they added it, or they are a Photos admin, who alone keeps the categories
(define (keeps_album @a)
  (and (= @a.kind "album") (photos_member)
       (or (admin_of "photos") (and (= @a.added_by @viewer) (not (blank @a.url))))))

; anyone in the Photos audience adds an album under a category for everyone in Photos
(insert GROUP
  (and (= @new.kind "album") (not (blank @new.url)) (album_placed @new) (= @new.status "open") (blank @new.slug)
       (= @new.added_by @viewer) (photos_member) (blank @new.managed_by)
       (= @new.visible_to (slug "everyone"))))
; an album's name, to whoever added it, as with everything of an album below
(set GROUP.name (keeps_album @old))
; an album's link
(set GROUP.url (and (keeps_album @old) (album_placed @new)))
; the category an album is filed under
(set GROUP.parent (and (keeps_album @old) (album_placed @new)))
; an album's day
(set GROUP.start (keeps_album @old))
; an album's school year, in words, where its day is not known
(set GROUP.timing (keeps_album @old))
; take an album off the list
(delete GROUP (keeps_album @old))
; an album's cover
(insert PHOTO (keeps_album @new.group))
; take an album's cover away
(delete PHOTO (keeps_album @old.group))

;; Photos admins

; every photo album and category, one hidden from everyone else included
(read GROUP (and (admin_of "photos") (photos_member) (= kind "album")))
; add an album for anyone to see, or a category of them
(insert GROUP (and (admin_of "photos") (photos_member) (= @new.kind "album") (blank @new.slug) (album_placed @new)))
; a category's place among the others
(set GROUP.order (and (admin_of "photos") (photos_member) (= @old.kind "album")))
; an album's audience
(set GROUP.visible_to (and (admin_of "photos") (photos_member) (= @old.kind "album")))

;; Old addresses

; an old name of a person the viewer may see, so an old link still finds their page
(read ALIAS (exists PERSON @p (= id @row.target) (person_visible @p)))
; an old name of a group the viewer may see, so an old link still finds its page
(read ALIAS (exists GROUP @g (= id @row.target) (visible @g)))
; an old ticket ID of a guest the viewer may see, so an old guest link still finds them
(read ALIAS (exists MEMBER @m (= id @row.target) (person_visible @m.person)))
; every column of an alias
(read ALIAS (id alias target hidden) true)
; the wiki's, Team's and Celebrate's old page addresses, so an old link still finds its page
(read REDIRECT (in app "wiki" "team" "celebrate"))
; every column of a redirect
(read REDIRECT (id app old new added) true)
; every column of a search entry, to whoever may read it
(read SEARCH (id target source terminal input summary chunks object made failures) true)

;; Super admins

; every row of every table
(read * (super_admin))
; every column of every table; private ones only in import mode, since the consent view has none
(read * (*) (super_admin))
; add a row to any table
(insert * (super_admin))
; change any column of any table
(set *.* (super_admin))
; remove a row from any table
(delete * (super_admin))
`

type grant struct {
	cond    cond
	columns []string
	comment string
	gated   bool
	every   bool
	free    bool
}

type policySet struct {
	read    map[string][]grant
	open    map[string]bool
	insert  map[string][]grant
	set     map[string][]grant
	delete  map[string][]grant
	show    map[string]cond
	reveal  []grant
	clauses []Clause
}

type Clause struct {
	Section   string   `json:"section"`
	Comment   string   `json:"comment"`
	Kind      string   `json:"kind"`
	Table     string   `json:"table,omitempty"`
	Column    string   `json:"column,omitempty"`
	Columns   []string `json:"columns,omitempty"`
	Name      string   `json:"name,omitempty"`
	Params    []string `json:"params,omitempty"`
	Condition string   `json:"condition"`
	Actor     string   `json:"actor"`
	Rest      string   `json:"rest"`
	Form      string   `json:"form"`
	cond      cond
	actor     cond
	rest      cond
}

var actorHeads = map[string]bool{"admin_of": true, "super_admin": true, "birthday_team": true, "mode": true}

func splitActor(c *sexp) (*sexp, *sexp) {
	if actorHeads[c.head()] {
		return c, &sexp{kind: atomName, text: "true", pos: -1}
	}
	if c.head() != "and" || len(c.list) < 3 || !actorHeads[c.list[1].head()] {
		return nil, c
	}
	rest := c.list[2:]
	if len(rest) == 1 {
		return c.list[1], rest[0]
	}
	return c.list[1], &sexp{pos: -1, list: append([]*sexp{c.list[0]}, rest...)}
}

func (cx *compiler) parts(d *Clause, c *sexp, sc *scope) error {
	actor, rest := splitActor(c)
	var err error
	if d.rest, err = cx.cond(rest, sc); err != nil {
		return err
	}
	d.Rest = rest.render(0)
	if actor == nil {
		return nil
	}
	d.Actor = actor.flat()
	d.actor, err = cx.cond(actor, sc)
	return err
}

var (
	policies     *policySet
	definitions  map[string]*define
	membersKnown cond
	runsList     cond
	whenAdmin    cond
	unapproved   cond
	foundBy      cond
)

func init() {
	p, d, err := compilePolicies(PolicySource)
	if err != nil {
		panic("db: policies: " + err.Error())
	}
	policies, definitions = p, d
	group, _ := Lookup("GROUP")
	for src, into := range map[string]*cond{
		"(or (sees_members @row) (runs_list @row))": &membersKnown,
		"(runs_list @row)":                          &runsList,
		`(admin_of "when")`:                         &whenAdmin,
		"(under_unapproved @row)":                   &unapproved,
		"(found @row)":                              &foundBy,
	} {
		tree, err := readSexp(src)
		if err != nil {
			panic("db: policies: " + err.Error())
		}
		if *into, err = newCompiler(true).cond(tree, &scope{table: group, name: "row"}); err != nil {
			panic("db: policies: " + err.Error())
		}
	}
}

func compilePolicies(src string) (*policySet, map[string]*define, error) {
	forms, err := readForms(src)
	if err != nil {
		return nil, nil, err
	}
	cx := &compiler{policy: true, defines: map[string]*define{}}
	out := &policySet{read: map[string][]grant{}, open: map[string]bool{}, insert: map[string][]grant{}, set: map[string][]grant{}, delete: map[string][]grant{}, show: map[string]cond{}, reveal: []grant{}, clauses: []Clause{}}
	for _, parsed := range forms {
		form := parsed.expression
		head := form.head()
		described := Clause{Section: parsed.section, Comment: parsed.comment, Kind: head, Form: form.render(0)}
		if head == "define" {
			if err := cx.define(form); err != nil {
				return nil, nil, err
			}
			d := cx.defines[form.list[1].list[0].text]
			described.Name, described.Params, described.Condition = form.list[1].list[0].text, d.params, d.body.render(0)
			out.clauses = append(out.clauses, described)
			continue
		}
		if head == "show" {
			if err := cx.showClause(form, &described, out); err != nil {
				return nil, nil, err
			}
			out.clauses = append(out.clauses, described)
			continue
		}
		if head == "reveal" {
			if err := cx.revealClause(form, &described, out); err != nil {
				return nil, nil, err
			}
			out.clauses = append(out.clauses, described)
			continue
		}
		if head == "read" && len(form.list) == 4 {
			c, err := cx.columnGrant(form, parsed.comment, out)
			if err != nil {
				return nil, nil, err
			}
			described.Kind, described.Table, described.Condition, described.cond = "read columns", form.list[1].text, form.list[3].render(0), c
			var sc *scope
			if form.list[1].text != "*" {
				t, err := tableNamed(form.list[1])
				if err != nil {
					return nil, nil, err
				}
				sc = &scope{table: t, name: "row"}
			}
			if err := cx.parts(&described, form.list[3], sc); err != nil {
				return nil, nil, err
			}
			for _, item := range form.list[2].list {
				described.Columns = append(described.Columns, item.text)
			}
			out.clauses = append(out.clauses, described)
			continue
		}
		var inserted []string
		if head == "insert" && len(form.list) == 4 {
			if inserted, err = insertColumns(form); err != nil {
				return nil, nil, err
			}
			form = &sexp{pos: form.pos, list: []*sexp{form.list[0], form.list[1], form.list[3]}}
		}
		if len(form.list) != 3 || form.list[1].isList() || form.list[1].kind != atomName {
			return nil, nil, form.errorf("a policy is (%s TABLE[.column] condition)", head)
		}
		if form.list[1].text == "*" || form.list[1].text == "*.*" {
			if err := cx.wildcard(form, &described, out); err != nil {
				return nil, nil, err
			}
			out.clauses = append(out.clauses, described)
			continue
		}
		tableName, column, hasColumn := strings.Cut(form.list[1].text, ".")
		t, err := tableNamed(&sexp{text: tableName, pos: form.list[1].pos})
		if err != nil {
			return nil, nil, err
		}
		if hasColumn {
			if _, err := columnNamed(t, column, form.list[1]); err != nil {
				return nil, nil, err
			}
		}
		var sc *scope
		var into map[string][]grant
		switch {
		case head == "read" && !hasColumn:
			sc, into = &scope{table: t, name: "row"}, out.read
		case head == "set" && hasColumn:
			sc, into = &scope{table: t, name: "new", outer: &scope{table: t, name: "old"}}, out.set
		case head == "insert" && !hasColumn:
			sc, into = &scope{table: t, name: "new"}, out.insert
		case head == "delete" && !hasColumn:
			sc, into = &scope{table: t, name: "old"}, out.delete
		default:
			return nil, nil, form.errorf("policies are define, read TABLE, read TABLE (column…), set TABLE.column, insert TABLE and delete TABLE")
		}
		c, err := cx.cond(form.list[2], sc)
		if err != nil {
			return nil, nil, err
		}
		actor, _ := splitActor(form.list[2])
		free := !form.list[2].isList() && form.list[2].kind == atomName && form.list[2].text == "true"
		into[form.list[1].text] = append(into[form.list[1].text], grant{cond: c, columns: inserted, comment: parsed.comment, gated: actor != nil, free: free})
		described.Columns = inserted
		described.Table, described.Column, described.Condition, described.cond = tableName, column, form.list[2].render(0), c
		if err := cx.parts(&described, form.list[2], sc); err != nil {
			return nil, nil, err
		}
		out.clauses = append(out.clauses, described)
	}
	for _, t := range Tables {
		for _, c := range t.Columns {
			named := slices.ContainsFunc(out.read[t.Name+"."+c.Name], func(g grant) bool { return !g.every })
			if !named && !c.Private {
				return nil, nil, fmt.Errorf("%s.%s has no read grant", t.Name, c.Name)
			}
		}
	}
	for _, tables := range []map[string][]grant{out.read, out.insert, out.set, out.delete} {
		for _, grants := range tables {
			slices.SortStableFunc(grants, func(a, b grant) int {
				switch {
				case a.gated == b.gated:
					return 0
				case a.gated:
					return -1
				}
				return 1
			})
		}
	}
	return out, cx.defines, nil
}

func (cx *compiler) showClause(form *sexp, d *Clause, out *policySet) error {
	if len(form.list) != 3 || form.list[1].isList() || form.list[1].kind != atomName {
		return form.errorf("a show clause is (show TABLE condition)")
	}
	t, err := tableNamed(form.list[1])
	if err != nil {
		return err
	}
	if t.Generated {
		return form.list[1].errorf("%s is generated, so it shows as the rows it is made from do", t.Name)
	}
	if _, dup := out.show[t.Name]; dup {
		return form.errorf("%s has two show clauses", t.Name)
	}
	cx.rowOnly = true
	c, err := cx.cond(form.list[2], &scope{table: t, name: "row"})
	cx.rowOnly = false
	if err != nil {
		return err
	}
	out.show[t.Name] = c
	d.Table, d.Condition, d.Rest, d.cond, d.rest = t.Name, form.list[2].render(0), form.list[2].render(0), c, c
	return nil
}

func (cx *compiler) revealClause(form *sexp, d *Clause, out *policySet) error {
	if len(form.list) != 2 {
		return form.errorf("a reveal clause is (reveal condition)")
	}
	c, err := cx.cond(form.list[1], nil)
	if err != nil {
		return err
	}
	out.reveal = append(out.reveal, grant{cond: c, comment: d.Comment})
	d.Condition, d.cond = form.list[1].render(0), c
	return cx.parts(d, form.list[1], nil)
}

func (cx *compiler) wildcard(form *sexp, d *Clause, out *policySet) error {
	head, every := form.head(), form.list[1].text == "*.*"
	if (head == "set") != every || !slices.Contains([]string{"read", "insert", "delete", "set"}, head) {
		return form.errorf("a policy on every table is read *, insert *, delete * or set *.*")
	}
	c, err := cx.cond(form.list[2], nil)
	if err != nil {
		return err
	}
	actor, _ := splitActor(form.list[2])
	g := grant{cond: c, comment: d.Comment, gated: actor != nil, free: true}
	for _, t := range Tables {
		switch {
		case head == "read":
			out.read[t.Name] = append(out.read[t.Name], g)
		case t.Generated:
		case head == "insert":
			out.insert[t.Name] = append(out.insert[t.Name], g)
		case head == "delete":
			out.delete[t.Name] = append(out.delete[t.Name], g)
		default:
			for _, col := range t.Columns {
				if !col.Generated {
					out.set[t.Name+"."+col.Name] = append(out.set[t.Name+"."+col.Name], g)
				}
			}
		}
	}
	d.Table, d.Condition, d.cond = "*", form.list[2].render(0), c
	if every {
		d.Column = "*"
	}
	return cx.parts(d, form.list[2], nil)
}

func insertColumns(form *sexp) ([]string, error) {
	if form.list[1].isList() || form.list[1].text == "*" || !form.list[2].isList() || len(form.list[2].list) == 0 {
		return nil, form.errorf("an insert naming its columns is (insert TABLE (column…) condition)")
	}
	t, err := tableNamed(form.list[1])
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, item := range form.list[2].list {
		if _, err := columnNamed(t, item.text, item); err != nil {
			return nil, err
		}
		out = append(out, item.text)
	}
	return out, nil
}

func (g grant) fills(t *Table, row store.Row) bool {
	if g.columns == nil {
		return true
	}
	return !slices.ContainsFunc(t.Columns, func(c Column) bool {
		return c.Kind != ID && !c.Generated && row[c.Name] != "" && row[c.Name] != c.Default && !slices.Contains(g.columns, c.Name)
	})
}

func (cx *compiler) columnGrant(form *sexp, comment string, out *policySet) (cond, error) {
	if form.list[1].isList() || form.list[1].kind != atomName || !form.list[2].isList() || len(form.list[2].list) == 0 {
		return cond{}, form.errorf("a column grant is (read TABLE (column…) condition)")
	}
	if form.list[1].text == "*" {
		if len(form.list[2].list) != 1 || form.list[2].list[0].isList() || form.list[2].list[0].text != "*" {
			return cond{}, form.errorf("a column grant on every table is (read * (*) condition)")
		}
		c, err := cx.cond(form.list[3], nil)
		if err != nil {
			return cond{}, err
		}
		for _, t := range Tables {
			for _, col := range t.Columns {
				if !col.Private {
					out.read[t.Name+"."+col.Name] = append(out.read[t.Name+"."+col.Name], grant{cond: c, comment: comment, every: true, free: true})
				}
			}
		}
		return c, nil
	}
	t, err := tableNamed(form.list[1])
	if err != nil {
		return cond{}, err
	}
	c, err := cx.cond(form.list[3], &scope{table: t, name: "row"})
	if err != nil {
		return cond{}, err
	}
	open := !form.list[3].isList() && form.list[3].kind == atomName && form.list[3].text == "true"
	for _, item := range form.list[2].list {
		if item.isList() || item.kind != atomName {
			return cond{}, item.errorf("a column grant lists column names")
		}
		col, err := columnNamed(t, item.text, item)
		if err != nil {
			return cond{}, err
		}
		if col.Private {
			return cond{}, item.errorf("%s.%s is private, kept from every view but the whole tables by the consent step", t.Name, col.Name)
		}
		key := t.Name + "." + col.Name
		out.read[key] = append(out.read[key], grant{cond: c, comment: comment, free: open})
		if open {
			out.open[key] = true
		}
	}
	return c, nil
}

func (cx *compiler) define(form *sexp) error {
	if len(form.list) != 3 || !form.list[1].isList() || len(form.list[1].list) == 0 || form.list[1].list[0].isList() {
		return form.errorf("a definition is (define (name params…) body)")
	}
	name := form.list[1].list[0].text
	if _, dup := cx.defines[name]; dup {
		return form.errorf("%s is defined twice", name)
	}
	d := &define{body: form.list[2]}
	for _, p := range form.list[1].list[1:] {
		switch {
		case p.isList():
			return p.errorf("a parameter is @name or name")
		case p.kind == atomAt:
			d.params = append(d.params, "@"+p.text)
		case p.kind == atomName:
			d.params = append(d.params, p.text)
		default:
			return p.errorf("a parameter is @name or name")
		}
	}
	cx.defines[name] = d
	return nil
}

func holds(grants []grant, f *frame, tally *trace.Span) bool {
	for _, g := range grants {
		clause := tally.Tally(g.comment)
		start := time.Now()
		held := g.cond.eval(f)
		clause.Add(time.Since(start))
		if held {
			clause.Inc("held")
			return true
		}
	}
	return false
}

func (r *run) check(name string, grants []grant, f *frame) bool {
	tally := r.policy.Tally(name)
	start := time.Now()
	held := holds(grants, f, tally)
	took := time.Since(start)
	tally.Add(took)
	r.policy.Add(took)
	if held {
		tally.Inc("held")
	}
	return held
}

func (r *run) readable(t *Table, row store.Row) bool {
	if r.system != "" || r.everyRow(t, "") {
		return true
	}
	key := cellKey{table: t.Name, id: row["id"]}
	if seen, ok := r.rows[key]; ok {
		r.policy.Tally(t.Name).Inc("cached")
		return seen
	}
	ok := r.check(t.Name, policies.read[t.Name], &frame{table: t, row: row, name: "row", run: r})
	r.rows[key] = ok
	r.hold(readableHolds)
	return ok
}

func (r *run) columnReadable(t *Table, row store.Row, c Column) bool {
	if c.Private || r.system != "" {
		// The consent step strips private columns from every view but the whole tables.
		return true
	}
	if r.everyRow(t, c.Name) {
		return true
	}
	key := cellKey{table: t.Name, column: c.Name, id: row["id"]}
	if seen, ok := r.columns[key]; ok {
		return seen
	}
	held := r.check(t.Name+" columns", policies.read[t.Name+"."+c.Name], &frame{table: t, row: row, name: "row", run: r})
	r.columns[key] = held
	r.hold(readableHolds)
	return held
}

func (r *run) everyRow(t *Table, column string) bool {
	key := cellKey{table: t.Name, column: column}
	if held, ok := r.every[key]; ok {
		return held
	}
	name, policy := t.Name, t.Name
	if column != "" {
		name, policy = t.Name+" columns", t.Name+"."+column
	}
	free := []grant{}
	for _, g := range policies.read[policy] {
		if g.free {
			free = append(free, g)
		}
	}
	held := r.check(name, free, &frame{run: r})
	r.every[key] = held
	return held
}

func (r *run) idReadable(id string) bool {
	table, ok := TableOf(id)
	if !ok {
		return false
	}
	if t, _ := Lookup(table); t.Generated {
		return false
	}
	rows := r.table(table)
	row, ok := rows.Get(id)
	if !ok {
		return false
	}
	return r.readable(rows.Table(), row)
}

func (r *run) cell(guarded bool, t *Table, row store.Row, c Column) value {
	raw := row[c.Name]
	if guarded {
		raw = r.guardedCell(t, row, c)
	}
	v := cellValue(c, raw)
	if c.Kind == ID && !v.blank {
		v.s = raw
	}
	return v
}

func (r *run) guardedCell(t *Table, row store.Row, c Column) string {
	raw := row[c.Name]
	if raw == "" || !r.columnReadable(t, row, c) {
		return ""
	}
	if c.Kind == Ref && !r.idReadable(raw) {
		return ""
	}
	return raw
}

func (r *run) sees(t *Table, row store.Row, c Column) bool {
	return !c.Private && r.readable(t, row) && r.columnReadable(t, row, c) && (c.Kind != Ref || row[c.Name] == "" || r.idReadable(row[c.Name]))
}

func (r *run) redact(t *Table, row store.Row, columns []Column) store.Row {
	if columns == nil {
		columns = t.Columns
	}
	out := store.Row{"id": row["id"]}
	for _, c := range columns {
		if v := r.guardedCell(t, row, c); v != "" {
			out[c.Name] = v
		}
	}
	size := rowHolds(len(out))
	r.kept += size
	r.hold(size)
	return out
}

type Change struct {
	Table    string
	Old      store.Row
	New      store.Row
	Before   []Change
	uploaded string
	named    store.Row
}

func (m *Model) authorizeServingGroups(viewer string, c Change) error {
	for _, column := range servingColumns {
		id := c.New[column]
		if id == "" || c.Old != nil && c.Old[column] == id {
			continue
		}
		if column == "managed_by" {
			if m.runsGroup(id, viewer) {
				continue
			}
			if id == c.New["id"] && c.Old != nil && c.Old["kind"] == "group" && c.Old["managed_by"] == "" && c.Old["added_by"] == viewer &&
				c.Old["parent"] == "" && c.Old["url"] == "" && c.Old["visible_to"] == "" &&
				!slices.Contains([]string{"students", "parents", "staff", "adults", "everyone"}, c.Old["slug"]) &&
				!slices.ContainsFunc(m.Table("GROUP").Referencing("managed_by", id), func(g store.Row) bool { return g["id"] != id }) {
				continue
			}
			return access.Forbidden("you must manage a managers group before assigning it")
		}
		if column == "hidden_for" || column == "unsubscribed" {
			return access.Forbidden("only the server assigns GROUP.%s", column)
		}
		child, ok := m.Table("GROUP").Get(id)
		if !ok || child["kind"] != "group" || child["parent"] != c.New["id"] {
			return access.Forbidden("GROUP.%s must name a plain group under this group", column)
		}
	}
	return nil
}

func (r *run) groupHolds(c cond, g store.Row) bool {
	t, _ := Lookup("GROUP")
	return c.eval(&frame{table: t, row: g, name: "row", run: r})
}

var reservedAddresses = []string{"abuse", "admin", "administrator", "hostmaster", "noreply", "no-reply", "postmaster", "root", unsubscribeLocal, "webmaster"}

func (m *Model) authorizeAddress(r *run, c Change) error {
	column, named := "slug", c.New["id"]
	if c.Table == "ALIAS" {
		column, named = "alias", c.New["target"]
	}
	address := cells.NormalizePretty(c.New[column])
	if address == "" || address == cells.NormalizePretty(c.Old[column]) {
		return nil
	}
	if slices.Contains(reservedAddresses, address) {
		return access.Forbidden("%s is an address mail systems keep for themselves", address)
	}
	groups := m.Table("GROUP")
	holder, _ := groups.Distinct("slug", address)
	if c.Table == "GROUP" {
		alias, _ := m.Table("ALIAS").Find(address)
		holder, _ = groups.Get(alias["target"])
	}
	if holder != nil && holder["id"] != named && !r.groupHolds(runsList, holder) {
		return access.Forbidden("%s", addressTaken(c, address))
	}
	return nil
}

func onCalendar(g store.Row) bool {
	return g["kind"] == "event" && g["listed"] == "Yes" && g["status"] != "pending" && g["status"] != "closed"
}

func (m *Model) authorizeCalendar(r *run, c Change) error {
	if !onCalendar(c.New) || onCalendar(c.Old) || r.groupHolds(whenAdmin, c.New) {
		return nil
	}
	groups := m.Table("GROUP")
	parent, _ := groups.Get(c.New["parent"])
	top := parent
	for top["kind"] == "category" {
		top, _ = groups.Get(top["parent"])
	}
	if onCalendar(top) || top == nil && parent != nil && (parent["adding"] == "anyone" || r.groupHolds(runsList, parent)) {
		return nil
	}
	return access.Forbidden("an event goes on the calendar once a When admin approves it: list it as pending")
}

func (m *Model) Authorize(env Env, c Change) error {
	t, ok := Lookup(c.Table)
	if !ok || t.Generated && (c.Old == nil || c.New != nil) {
		return access.Forbidden("no table %s to change", c.Table)
	}
	if env.System != "" {
		return nil
	}
	r := m.newRun(env)
	old := &frame{table: t, row: c.Old, name: "old", run: r}
	changed := &frame{table: t, row: c.New, name: "new", outer: old, run: r}
	maySet := func(col Column) error {
		grants := policies.set[t.Name+"."+col.Name]
		if holds(grants, changed, nil) {
			return nil
		}
		if m.onlyPassed(env, t, c, grants) {
			return errPartyOver
		}
		return access.Forbidden("you may not change %s.%s", t.Name, col.Name)
	}
	// Taking a cell that matches one the writer can't read would confirm a guess at it, as would refusing it in other words.
	for _, col := range t.Columns {
		if _, named := c.named[col.Name]; named && !r.sees(t, c.Old, col) {
			if err := maySet(col); err != nil {
				return err
			}
		}
	}
	if c.Table == "PERSON" && c.New != nil && (c.New["google_subject"] != c.Old["google_subject"] || c.New["google_email"] != c.Old["google_email"]) {
		return access.Forbidden("only a verified Google sign-in assigns an RSVP account")
	}
	if c.Table == "GROUP" && c.New != nil && !m.superAdmin(env.Viewer) {
		if err := m.authorizeServingGroups(env.Viewer, c); err != nil {
			return err
		}
	}
	if c.Table == "MEMBER" {
		row := changedRow(c)
		if g, ok := m.answeredFor(row["group"]); ok && g["kind"] == "event" {
			if passed(g, env.Now) {
				return access.Forbidden("this event has passed")
			}
			if g["rsvp_style"] == "party" && !m.runsGroup(g["id"], env.Viewer) && !m.superAdmin(env.Viewer) {
				return access.Forbidden("use the RSVP on the invitation")
			}
		}
	}
	if c.Table == "GROUP" {
		row := changedRow(c)
		if slices.Contains([]string{"ticket", "item"}, row["kind"]) {
			if event, ok := m.Table("GROUP").Get(row["parent"]); ok && event["kind"] == "event" && passed(event, env.Now) {
				return access.Forbidden("this event has passed, so its tickets can no longer change")
			}
		}
	}
	if c.New != nil && !m.superAdmin(env.Viewer) {
		for _, col := range t.Columns {
			if col.Made && c.New[col.Name] != "" && c.New[col.Name] != c.Old[col.Name] {
				return access.Forbidden("only the server writes %s.%s", t.Name, col.Name)
			}
		}
		if by := c.New["added_by"]; by != "" && by != c.Old["added_by"] && by != env.Viewer {
			return access.Forbidden("%s.added_by is whoever adds the row: you, not %s", t.Name, by)
		}
		if c.Table == "GROUP" || c.Table == "ALIAS" {
			if err := m.authorizeAddress(r, c); err != nil {
				return err
			}
		}
		if c.Table == "GROUP" {
			if err := m.authorizeCalendar(r, c); err != nil {
				return err
			}
		}
	}
	switch {
	case c.Old == nil:
		grants := slices.DeleteFunc(slices.Clone(policies.insert[t.Name]), func(g grant) bool { return !g.fills(t, c.New) })
		if !holds(grants, changed, nil) {
			if m.onlyPassed(env, t, c, grants) {
				return errPartyOver
			}
			return access.Forbidden("you may not add to %s", t.Name)
		}
		if c.Table == "GROUP" && !m.superAdmin(env.Viewer) {
			for _, column := range []string{"eligible", "notify", "guests_invited_by"} {
				named, ok := m.Table("GROUP").Get(c.New[column])
				if ok && !r.groupHolds(membersKnown, named) {
					return access.Forbidden("you may name only a group whose members you see as GROUP.%s", column)
				}
			}
		}
		if c.Table == "GROUP" && c.New["invitation"] != "" && !holds(policies.set["GROUP.invitation"], changed, nil) {
			return access.Forbidden("you may not assign a celebration's invitation")
		}
	case c.New == nil:
		if !holds(policies.delete[t.Name], old, nil) {
			return access.Forbidden("you may not remove from %s", t.Name)
		}
	default:
		for _, col := range t.Columns {
			if col.Generated || c.Old[col.Name] == c.New[col.Name] {
				continue
			}
			if err := maySet(col); err != nil {
				return err
			}
		}
	}
	if c.Table == "GROUP" {
		if id := c.New["invitation"]; id != "" && id != c.Old["invitation"] && !r.idReadable(id) {
			return access.Forbidden("you may not link to an invitation you cannot see")
		}
	}
	if c.New != nil && !m.superAdmin(env.Viewer) {
		for _, col := range t.Columns {
			id := c.New[col.Name]
			if col.Kind != Ref || col.Target != "CONTENT" || id == "" || id == c.Old[col.Name] || id == c.uploaded {
				continue
			}
			if !r.idReadable(id) {
				return access.Forbidden("you may not attach unreadable content to %s.%s", t.Name, col.Name)
			}
		}
	}
	return m.addressFree(c)
}

var errPartyOver = access.Forbidden("this party has happened")

// onlyPassed says a refused change to a place or a payment would be allowed were nothing over yet.
func (m *Model) onlyPassed(env Env, t *Table, c Change, grants []grant) bool {
	if t.Name != "MEMBER" && t.Name != "PAYMENT" {
		return false
	}
	r := m.newRun(env)
	r.at = time.Time{}
	old := &frame{table: t, row: c.Old, name: "old", run: r}
	return holds(grants, &frame{table: t, row: c.New, name: "new", outer: old, run: r}, nil)
}

func (m *Model) addressFree(c Change) error {
	word, holder := "", store.Row(nil)
	switch c.Table {
	case "GROUP":
		word = cells.NormalizePretty(c.New["slug"])
		holder, _ = m.Table("GROUP").Distinct("slug", word)
	case "ALIAS":
		word = c.New["alias"]
		holder, _ = m.Table("ALIAS").Find(word)
	case "CELEBRATION_PAGE":
		word = c.New["slug"]
		if !strings.HasPrefix(word, "_") {
			holder, _ = m.Table("CELEBRATION_PAGE").Find(c.New["group"], word)
		}
	}
	if c.New == nil || holder == nil || holder["id"] == c.New["id"] {
		return nil
	}
	return access.Invalid("%s", addressTaken(c, word))
}

func addressTaken(c Change, word string) string {
	added := c.Old == nil
	switch {
	case c.Table == "CELEBRATION_PAGE":
		return fmt.Sprintf("this celebration already has a page at /%s; try another address", word)
	case added && c.New["kind"] == "celebration":
		return fmt.Sprintf("this celebration's code would be %s, which is taken; give its invitation another custom URL on Gather, then add it again", word)
	case added && c.New["kind"] == "category":
		return fmt.Sprintf("a category can't be called %s, since the address %s is taken; remove it and add it under another name", c.New["name"], word)
	}
	return fmt.Sprintf("%s is taken; try another", word)
}

func changedRow(c Change) store.Row {
	if c.New != nil {
		return c.New
	}
	return c.Old
}
