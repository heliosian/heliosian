# Heliosian

Last verified: bff8f634

# Helios Staff Birthdays

# Helios When

# Helios Gather
- Try a real Google Photos pick on the live Gather
  After deploy, try one real Choose from Google Photos pick on the live Gather and confirm the copies land (the Google Cloud setup is already done).
- Match Edit Photos help to the album button
  Gather's Edit Photos window says guests get "See every photo", but the button is labeled "See album". Make the help text match.
- Preload /addons.js in Gather and Celebrate
  Gather's and Celebrate's `index.html` don't preload `/addons.js`, which their `app.js` imports, so `TestEveryPagePreloadsItsWholeModuleGraph` in `internal/app` fails. Add the `modulepreload` line to both.

# Helios Loop

# Helios Celebrate
- Update guest-page docs and test Celebrate-hosted guest link
  Update docs/celebrate/celebrate.md (the line saying a guest from outside gets their page on Gather) and have the Celebrate-hosted guest page and email link tested.
- Stop ticket purchase for parties that have passed
  Signed-in ticket purchase and joining (the `joins` rule in `internal/db/policy.go`) have no date check, except for parties of a superseded celebration. Guard them, and tighten the signed-out check in `takeTickets` from a day to the party's end time (or its start when it has no end), in school time, as `passed` does for RSVPs.

# Helios Who?

# Data model

# Issues

- Wiki page edit history
  Wiki saves overwrite the page's content and the old version is swept away. Record every save as a revision, with a History view, diffs between revisions, and restore.
  Issue: https://github.com/heliosian/heliosian/issues/184
- Show Loop email messages
  Loop pages show only an email's metadata, though the raw message is stored. Show the rendered message and its attachments to the list's members and managers.
  Issue: https://github.com/heliosian/heliosian/issues/168
- Add public view for Celebrate
  Give Celebrate a public view so alumni with tickets can get in.
  Issue: https://github.com/heliosian/heliosian/issues/25
