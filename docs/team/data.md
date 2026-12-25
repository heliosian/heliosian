# Data model

The portal keeps everything in the data model (`docs/datamodel.md`): its pages read it in one `/api/q` batch of queries (`loadModel` in `web/team/state.js`) and write it in `/api/q` batches (`web/team/writes.js`), checked by the policies like any other write (`internal/db/policy.go`, the joining, adding and manager clauses and Team's admin grants).
## The tree

Everything the portal shows is a `GROUP` under the top-level `Community` category:

- **A school year** is a `kind=activity` group directly under `Community` (or under nothing, as in the sample data), named for its span (`2026 - 2027`). Its `notify` names the group whose members hear of every sign-up and addition in that year (Email in `team.md`).
- **A heading** is a `kind=category` group. Under a year it is a heading on the Opportunities page, its `listed` saying whether its events show there among everyone else's (it stays in the sidebar with its count either way). Under an activity it is one of that event's own categories, which the things under it are grouped by on its page.
- **An activity** is a `kind=activity` group under a heading or under another activity, to any depth: an event, a committee, a booth, a shift. A root is one whose nearest activity above it is a year, and the roots are what the Opportunities page lists; an activity under a year with no heading lists under Uncategorized.

`order` places a group among its siblings (`docs/storage.md`, Order), written by drag-and-drop on the page and in Volunteer settings. Moving an activity is a change of its `parent`, which its managers may make only to somewhere else they run.

## An activity's cells

- `name`, `description` (markdown, rendered with `/markdown.js`; its links and the highlight it once had are part of it), `location`, `start` and `end` (wall-clock, `2026-09-24 16:00` or `2026-09-24` for a whole day), `timing` (words in place of a date, "All Year").
- `slug` is its short name: its page is `/g/<slug>` and its email list `<slug>@loop.heliosian.com` (every activity is a mail list, `posting` and `replying` `members`). Slugs are unique across every group, so last year's are cleared by hand in the summer before next year's can take them; a copy into the next year has none. Renaming one leaves the old as a hidden `ALIAS` of the group (`groupSlugMoved` in `internal/db/trigger.go`), which the page and the server's redirects both resolve.
- `status`: `open`, `pending` (a suggestion waiting for approval), or `done`. Hidden is not a status: a hidden activity has a blank `visible_to`, and one shown has the `everyone` group there.
- `visible_to` and `members_visible_to`: the `everyone` group or blank. A blank `members_visible_to` is Show volunteers set to Hidden: only its managers see who signed up, and each person their own and their household's rows.
- `join` is Allow volunteers: `others` lets whoever sees it sign up themselves, their household or anyone they see; `below` takes sign-ups only on the things under it (No More); `none` is Volunteers Complete, which no control sets and the popup shows only where it is already set. `capacity` is the number of spots, blank for unlimited; full is the `member=yes` count against it, never a flag.
- `adding` is Allow new activities: `anyone` (Allowed, live), `approval` (Approval needed: anyone but a guest adds one that waits as `pending`), or `managers` (Prohibited). Every year's "Just an Idea" heading is `approval`, which is where Suggest an Idea files; its other headings are `managers`. Each group's `join` and `adding` are its own, never read from above.
- `priority` marks something the community most needs hands for; only a Team admin sets it.
- `flyer` is the poster, shown whole in the page's rail and on the share card ahead of any picture: the re-encode the server makes of `flyer_original`, which the page sets through `/api/do/flyer`. The banner is the group's first `PHOTO` by `order`: the page posts the chosen picture to `/api/do/photo`, an upload as its file and a stock picture by the `STOCK` ID `/api/images/import` answered, which makes the `PHOTO` row.
- `managed_by` is the activity's managers group, `<name> Managers`, made the first time someone is made a co-chair; its members and those of every managers group above run the activity (`manages` in the policies).
- `leads` is the activity's co-chairs, a plain group under it, `<name> Leads`, `join` blank, seen with who is in it by whoever sees the activity, `posting` and `replying` `none`, made the first time someone is made a co-chair (`docs/datamodel.md`).
- `rsvp_yes` and `rsvp_no` are the answers groups of an invite made on Helios When; each face wears its answer.
- `added_by` and `added`, shown to whoever runs it as "Proposed by".

## Sign-ups

A sign-up is a `MEMBER` row of the activity, `member=yes`, with `note`, `added_by` and `added`. Someone put on the activity's guest list on Helios When is `invited=yes` on their row instead (`docs/datamodel.md`, Guest lists): a guest, not a volunteer, taking no spot and sent none of Team's mail. A co-chair is a place in the activity's leads group plus one in its managers group; making or unmaking one writes both in one batch, and removing a co-chair's sign-up, or moving it, takes them out of the leads and managers groups with it. Someone open to co-chairing is a volunteer who is also in the activity's offers group (Offers to co-chair, below). Moving a sign-up to another activity removes the old sign-up and its co-chair or offer memberships and joins the destination in one batch. The destination role is granted before the source memberships are removed, with source management removed last so the actor keeps authority throughout the batch. A management membership shared with the destination stays when the person remains a co-chair there. An existing opened-invitation row at the destination becomes the sign-up, retaining its ID and opened timestamp. Availability follows the destination: only someone who manages it can grant a co-chair role there; other movers join as volunteers or offer to co-chair where offers are open. A person is on a thing once. Deleting an empty activity removes its inactive invitation rows and its offers, leads and answer groups in the same batch. A volunteer or invited guest keeps it from being empty; mail history still requires closing it instead of deleting it.

## Offers to co-chair

An activity open to offers names its offers group in `chair_offers` (`docs/datamodel.md`): a plain group under it, `<name> Co-Chair Offers`, `join` `direct`, `eligible` the activity with a `MEMBER.member=yes` volunteer sign-up required to offer, seen as the activity is, its members seen by its managers alone (`members_visible_to` blank, which the policies require), `posting` and `replying` `none`. Its co-chairs open and close it from the chairs card in the page's rail (Open to co-chair offers), which makes the group, or removes it with any offers in it. A sign-up as "Volunteer, and open to co-chairing" is the sign-up and a membership of the offers group, in one batch; going back to Volunteer, or removing the sign-up, takes the offer away. Make co-chair adds the person to the leads and managers groups and deletes their offer, in one batch. Hiding an activity hides its offers, leads and answer groups with it (`servingFollows`, `docs/datamodel.md`), and deleting one takes them with it (`servingGone`), the page first deleting who is in its offers and leads groups, since anyone in those stops the delete; a copy into the next year starts closed to offers.

## Hiding and approving

Hiding an activity or a heading blanks `visible_to` on it and everything under it, headings included, in one batch; showing it again sets `everyone` on all of them, so something hidden on its own before shows with the rest. Approving a pending activity sets it `open`; turning it down hides it. A pending activity is seen by its managers, the Team admins and whoever suggested it.

## The email list

An activity's list reaches its own members. Its settings' "Email list reaches everything under it" adds two `RULE` rows targeting the activity itself with `under` set, the second with `replace_with` `parents`, so the list reaches its co-chairs, everyone signed up for anything under it and their students' parents; unticking it deletes both.

## Everything else

- `SETTING` rows of app `team`: `Intro` and `Expense Form URL`, included in `helios_activities` answers for Helios Ask and Helios MCP (`internal/tools/apps.go`). The Opportunities page displays neither setting.
- `REDIRECT` rows of app `team`: `old` a path here (a whole link is read as its path, a bare word as `/g/<word>`), `new` a path here or a whole `https://` address, `added` the day it was made (Redirects in `team.md`).
- `ALIAS` rows: the ids activities and headings had in the `Events` sheet, and old short names, each naming its group.
- `APP` row `team`: its `admins` group is `team-admins`.

## Sample data

`sampledata/datagroups/` holds the 2026 - 2027 year with a Headline Events heading and International Night under it, run by its managers group, with a sign-up; `sampledata/dataconfig/SETTING.csv` holds the two settings.
