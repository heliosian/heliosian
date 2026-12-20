# Heliosian

Last verified: bff8f634

# Helios Staff Birthdays

# Helios When
- Restore the Google Calendar link on When events
  When's event page used to link a Google-sourced event to its Google Calendar event. The link was lost in the data-model migration. The old model built it with `GoogleEventURL(key)`, which turned the event's UID (and, for a repeating event, its instance start) into a `calendar/event?eid=` address.
  Rebuild it from `GROUP_SOURCE.calendar_event` in `buildCalendar` (`web/common/calendar.js`) as the event's `sourceUrl`, and show it in `sourceCard` (`web/when/pages/event.js`) for `source === 'google'`, beside the PDF link that already works.
  Source: [Simplicity audit a96c8b0](byre-app://task/tsk1bTp8aoGjQp?server=https://byre-iso.tailcecab.ts.net)

# Helios Gather
- Fix the signed-out RSVP email test
  Fix the already-failing test `TestAVisitorIsMailedTheirRSVPWithTheirOwnPage` (`internal/db/invitevisitors_test.go`): the first email it finds to a signed-out guest reads "Thanks for your RSVP" and fails its check for their own page link. Find out whether the test or the email is wrong.
  The subject check passes, since "Your RSVP: Greetings, Earthlings" contains "Your RSVP". What fails is the link: the test expects `https://gather.test/ext/`, but the gala invitation belongs to a Celebrate celebration, so `guestLink` (`internal/db/invitemail.go`) gives `https://celebrate.test/ext/{token}`.
  Decide whether a visitor's RSVP confirmation for a Gather invitation linked to a Celebrate celebration should link to Gather or Celebrate, then fix either `guestLink` or `TestAVisitorIsMailedTheirRSVPWithTheirOwnPage`.
  Source: [Upgrade heliosian dependencies](byre-app://task/tskmOPoIsGvriZ?server=https://byre-iso.tailcecab.ts.net)
  Source: [Simplicity audit 7281477](byre-app://task/tsk05zdETAkwl6?server=https://byre-iso.tailcecab.ts.net)
  Source: [Simplicity audit 2398dc6](byre-app://task/tskMmwPuu4P58M?server=https://byre-iso.tailcecab.ts.net)
  Source: [Simplicity audit a96c8b0](byre-app://task/tsk1bTp8aoGjQp?server=https://byre-iso.tailcecab.ts.net)
  Source: [Performance audit cc7d774](byre-app://task/tsk0mAR0o6Cu5N?server=https://byre-iso.tailcecab.ts.net)
- Try a real Google Photos pick on the live Gather
  After deploy, try one real Choose from Google Photos pick on the live Gather and confirm the copies land (the Google Cloud setup is already done).
- Keep Preview and Edit under the theme editor
  Gather: the page's floating Preview and Edit buttons show on top of the theme editor window.
- Stop Preview and Edit covering titles on phones
  On a phone, Gather's Preview and Edit buttons overlap the page title (for example on Manage list).

# Helios Loop

# Helios Celebrate
- Test the Celebrate-hosted guest page
  Outside guests of a celebration invitation are linked to Celebrate's `/ext/{token}` (`guestLink`), and Celebrate serves that page. The link is checked in `TestCelebrationInvitationsSendFamiliesToCelebrate`. The page itself is not.
- Stop ticket purchase for parties that have passed
  Signed-in ticket purchase and joining (the `joins` rule in `internal/db/policy.go`) have no date check, except for parties of a superseded celebration. Guard them, and tighten the signed-out check in `takeTickets` from a day to the party's end time (or its start when it has no end), in school time, as `passed` does for RSVPs.

# Helios Who?
- Fix the directory's search box focus error
  Who's directory page throws `ReferenceError: input is not defined` at web/who/pages/people.js:189 (`queueMicrotask(() => input.focus())`) on every load, so the search box never takes focus.
  Source: [Upgrade heliosian dependencies](byre-app://task/tskmOPoIsGvriZ?server=https://byre-iso.tailcecab.ts.net)

# Data model
- Fix the flaky activity-guest restore test
  Fix the flaky `TestActivityBringersRestoreTheirOwnSentGuests` in `internal/db/activityguests_test.go`: run together with the other activity-guest tests, it fails about one batch in three on main, with "restoring a guest changed their commitment or invitation".
  Source: [Simplicity audit cc7d774](byre-app://task/tskeApYP0a6csd?server=https://byre-iso.tailcecab.ts.net)

# Issues
