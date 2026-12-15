# Heliosian

Last verified: bff8f634

# Helios Staff Birthdays

# Helios When

# Helios Gather
- RSVP after donating looks like Maybe
  @Gayle's feedback on the Helios "Applause for a Cause" RSVP page: "This flow after you pay is confusing. I donated, and then the most obvious thing is that now I'm on the Maybe screen."
  The screenshot shows that after a $50 donation the RSVP box says "You're on the list for 3" and "You've donated $50. Thank you!", but "Maybe later" is highlighted under "Make an additional donation?", with an "Update RSVP" button below, so the page reads as if she's in a Maybe state.
  Source: [Donation RSVP TODO](byre-app://task/tskNmosmxiIzmY)
- Fix the signed-out RSVP email test
  Fix the already-failing test `TestAVisitorIsMailedTheirRSVPWithTheirOwnPage` (`internal/db/invitevisitors_test.go`): the first email it finds to a signed-out guest reads "Thanks for your RSVP" and fails its check for their own page link. Find out whether the test or the email is wrong.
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

# Data model

# Issues

- Fix the failing page preload test
  Add `/history.js` to the module preloads in `web/wiki/index.html`; `TestEveryPagePreloadsItsWholeModuleGraph` in `internal/app/preload_test.go` fails without it.
