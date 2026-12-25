# Heliosian

Last verified: bff8f634

- Show "Uploading…" on the Flyer card
  While a flyer uploads and its picture is made, the Flyer card in Celebrate, HCA-Team and When keeps saying "No flyer yet" with Upload still live, so someone could think nothing happened and upload again. Five photos uploaded in production since December 21 took 2 to 7 seconds each to process, and flyers go through the same step. Cover a first flyer as well as a replacement.
  Source: [Add Flyer upload TODO](byre-app://task/tsk5XjSyDCuG35?server=https://byre-iso.tailcecab.ts.net)
- Share the image search styles
  Celebrate, When, Wiki, HCA-Team and Heliosian each style the same Find an image window (`imageTools` in `web/common/images.js`) in their own `style.css`. Celebrate, When and Wiki match. HCA-Team and Heliosian draw taller 4:3 tiles and fade the picked one. Pick one look, move it to a shared stylesheet in `web/common`, and drop the five copies.
  Source: [Audit of ffaa5fc: Simplicity Audit](byre-app://task/tskELNuBv9HyVt?server=https://byre-iso.tailcecab.ts.net)
- Darken the shared no-picture tile in dark mode
  The default tile for something with no picture is a pale literal, `#cfe3e2`, in `web/common/cardgrid.css` (cards) and `web/common/heroimage.css` (the picture at the top of a page). Celebrate, Gather, When and Wiki load one or both, so their tiles may stay pale in dark mode. Found by reading the code, not seen on those apps' pages. HCA-Team sets its own category colors over it.
  Source: [Darken HCA-Team's no-picture tiles in dark mode](byre-app://task/tsk4vV4D4g8Wig?server=https://byre-biggie-davis.tailcecab.ts.net)
- Speed up the list of groups in the rule editor
  Opening the rules on an email list or guest list shows "Loading the groups…" for about half a second for a parent (520 ms on production, Dec 25). `ruleChoices` in `web/common/listrules.js` asks for every group whose members the person may see. On a copy of production's data, most of that time went on two rules in `internal/db/policy.go`, run on each of thousands of groups: `implementation_only`, which hides groups that only serve another one, and `sees_members`.
  Source: [Performance audit 5c7e48d](byre-app://task/tskNrvYuptwgxZ?server=https://byre-iso.tailcecab.ts.net)

# Helios Staff Birthdays
- Don't offer last year's charity once it isn't allowed
  On a staff member's page in Staff Birthdays, the Last Year card still offers Use Last Year's Donation when last year's charity is no longer allowed. Tapping it fails with "you may not change BIRTHDAY_YEAR.charity" and records nothing. In production this affects two staff members still to be asked this school year, in March and May 2027. Don't offer the button there.
  Source: [Hide unavailable charity reuse](byre-app://task/tskCpDTun1ezNh?server=https://byre-iso.tailcecab.ts.net)
- Show Select Donation's button names on a phone in Staff Birthdays
  On a staff member's page at phone width, the two buttons beside Select Donation (Record Donation, and Use Last Year's Donation or Use Default Donation) are blank dots. Seen on the sample data on Hollis Grant's page at 390 pixels wide.
  `web/common/rows.css` hides the words of buttons in `.row-actions` on phones, leaving their icons, and these two have no icon (`askBand` in `web/birthday/pages/staff.js`). Either keep their words there, or give them icons.
  Source: [Audit of a728995: Consistency Audit](byre-app://task/tsk20ek2hsfqVS?server=https://byre-iso.tailcecab.ts.net)

# Helios When
- Stop Edit Event discarding classroom and category changes on school events
  On an event the calendar import brings, Helios When's Edit Event form has a Who tab where an admin can change the classrooms and the category. Saving drops both (`eventForm` in `web/when/eventform.js` calls `editEvent` with `classrooms: null, category: ''`) and still says "Saved over the school's version".
  Either save those changes or don't offer the tab on these events.
  Source: [Audit of 4858a78: Consistency Audit](byre-app://task/tskzVyLIQ2wKYN?server=https://byre-iso.tailcecab.ts.net)
- Ask hosts' questions on Helios When's outside guest page
  `docs/gather/gather.md` says any event's questions are asked on the page for a guest from outside. When's own page for them (`web/public/when/ext.js`) shows no questions, no Maybe and no way to write the hosts, though the server sends and accepts all three (`/open/ext/{token}`). Gather's page (`web/public/common/ext.js`) has them.
  Found by reading the code, not by opening the page. Either add them to When's page or draw both from one script.
  Source: [Audit of e2364d5: Simplicity Audit](byre-app://task/tskzLBP6ztPYgr?server=https://byre-iso.tailcecab.ts.net)
- Load the calendar's events by period instead of all at once
  Every load of When and of Heliosian's home page downloads every event, party and activity ever added (874 today, most of the remaining 283 KB compressed), and When does it again after each RSVP. It grows every year. `calendarQueries` in `web/common/calendar.js` could fetch the current school year first and older or later months when someone pages to them. Search, links to old events and saved calendars all read the full list today, so they need to keep working.
  Source: [Audit of e2364d5: Performance Audit](byre-app://task/tskFQ6APrndBZ8?server=https://byre-iso.tailcecab.ts.net)
- Keep category edits made while Helios When is saving
  Save categories turns off only its own button while it saves. Anything changed in the list before it finishes, such as removing a new category or rewording a description, is replaced when the page reloads the saved list, with no warning. The wait is longest when a picture is being saved. The code review reproduced it by delaying the save.
  Turn off the list's controls until the save and reload finish (`categoriesTool` in `web/when/pages/admin.js`).
  Source: [Audit of 80e1a3b: Consistency Audit](byre-app://task/tskrjBodHVxQcU?server=https://byre-iso.tailcecab.ts.net)
- Make Hide event work on the sample site's own events
  On the sample site, Hide event fails with "MEMBER: group is required" on the events that come with it, such as Winter Solstice Supper. None of the 18 events, parties and activities in `sampledata/datagroups/GROUP.csv` has a `hidden_for` group. The server makes one only when something is added (`hiddenFor` in `internal/db/trigger.go`), so events added on the site work. Add the groups to the sample data, and check the tests that count or list sample groups.
  Source: [Consistency audit of ed99b733](byre-app://task/tskzbOAcOL6ohE?server=https://byre-iso.tailcecab.ts.net)
- Let people invited to an event waiting for approval open it
  On Helios When, a host can send invitations for a public event before an admin approves it. Someone at Helios gets the email, but the event's page tells them "Not here: That event is not on the calendar". A guest from outside Helios can open theirs. Reproduced on the sample data with Theo Marchetti invited to Rowan Ashdown's event.
  Either let invited people open it while it waits (`visible` in `internal/db/policy.go`), or hold its invitations until it is approved.
  Source: [Audit of 2628282: Consistency Audit](byre-app://task/tskZcNGOMmgwOq?server=https://byre-iso.tailcecab.ts.net)
- Let sample parents add public events
  On the sample site, anyone but an admin who adds a public event in Helios When gets "you may not add to GROUP". Its Misc and Community categories have no `adding` value, where production's have `approval`. Set it in `sampledata/datagroups/GROUP.csv`, so sharing and approving can be tried there.
  Source: [Audit of 2628282: Consistency Audit](byre-app://task/tskZcNGOMmgwOq?server=https://byre-iso.tailcecab.ts.net)
- Keep When and Staff Birthdays working if the Staff list is closed
  Closing the Staff list in Helios Loop leaves both apps blank for a parent. Reproduced on the sample data, on main too. Their queries use `(slug "staff")`, which fails when the list can't be seen (`calendarQueries` in `web/common/calendar.js`, `loadModel` in `web/birthday/state.js`).
  `roleGroup` in `web/common/groupaddress.js` finds the same list without failing. `internal/db/page_test.go` reads the calendar's queries as plain text, so it has to learn to read that.
  Source: [Simplicity audit 00079d8](byre-app://task/tskexAnaGmAOXF?server=https://byre-iso.tailcecab.ts.net)

# Helios Gather
- Try a real Google Photos pick on the live Gather
  After deploy, try one real Choose from Google Photos pick on the live Gather and confirm the copies land (the Google Cloud setup is already done).
- Keep Preview and Edit under the theme editor
  Gather: the page's floating Preview and Edit buttons show on top of the theme editor window.
- Stop Preview and Edit covering titles on phones
  On a phone, Gather's Preview and Edit buttons overlap the page title (for example on Manage list).
- Make Hide hosts hide names on Gather invitations
  Hide hosts says "Only the hosts see who hosts this event now", but when an invitation has no "Hosted by" words, its public page, link preview and mail still name the hosts.
  The server can't tell hidden from never set: Hide hosts blanks the managers group's `visible_to`, and `createInvite` (`web/gather/state.js`) leaves it blank on every new invitation.
  Decide whether new invitations show their hosts, set `visible_to` when they are made, then have `hostedBy` (`internal/db/invitemail.go`) and `eventView` (`internal/db/invitehooks.go`) leave hidden hosts out.
  Source: [Security audit](byre-app://task/tskREubeHOzcCB?server=https://byre-iso.tailcecab.ts.net)
- Shrink large transparent theme pictures on Gather
  A parent invited to the event with the cookie theme downloads 3.0 MB on Gather's front page, and 2.3 MB of it is one picture, `cookie-seal.png` (`THEME_PICTURE` row `tpc0m1f0FBRqnc`). The server keeps transparent pictures as PNG at up to 2,048 pixels (`ReencodePicture` in `internal/blob/blob.go`), though a seal is drawn small. Atlantis's sticker is 1.4 MB for the same reason.
  Either make transparent theme pictures at a smaller size, or replace those two files with smaller ones. Check first how large each is drawn.
  Source: [Audit of 61ba9fb: Performance Audit](byre-app://task/tskxEg6vMIM9IC?server=https://byre-iso.tailcecab.ts.net)
- Use the theme's own answer words on the Guest list card
  On an invitation whose theme sets its own words, the guest table uses them ("Still orbiting") but the Guest list card says Yes, Maybe, No and No response. The theme editor also still labels that setting "No answer yet". Seen on the sample spring-gala invitation.
  Source: [Consistency audit 61ba9fb](byre-app://task/tskSa1DNRI3R1y?server=https://byre-iso.tailcecab.ts.net)
- Stop a guest's link flooding hosts with answer emails
  An outside guest's link (`/open/ext/{token}`) can send endless answer emails to hosts who turned on answer notices, with the guest's own words in the subject, because a guest they bring can be given any name. On the sample data, a guest named with an insult and a web address had their answer flipped 20 times, and the host got 20 emails with that name in the subject. `tellHosts` in `internal/db/invitemail.go` sends one for every answer.
  A plain hourly limit isn't the fix, because it hides real cancellations: at 5 an hour, a party of five that answers yes and then no within the hour sends the host five Yes emails and never says they cancelled. Whatever bounds the mail has to leave the host with each person's latest answer.
  Source: [Audit of 80e1a3b: Security Audit](byre-app://task/tskvHjRFbQrRTc?server=https://byre-iso.tailcecab.ts.net)

# Helios Celebrate
- Test the Celebrate-hosted guest page
  Outside guests of a celebration invitation are linked to Celebrate's `/ext/{token}` (`guestLink`), and Celebrate serves that page. The link is checked in `TestCelebrationInvitationsSendFamiliesToCelebrate`. The page itself is not.
- Stop ticket purchase for parties that have passed
  Signed-in ticket purchase and joining (the `joins` rule in `internal/db/policy.go`) have no date check, except for parties of a superseded celebration. Guard them, and tighten the signed-out check in `takeTickets` from a day to the party's end time (or its start when it has no end), in school time, as `passed` does for RSVPs.
- Explain a repeat ticket request from a signed-out visitor
  On Celebrate, a signed-out visitor who asks for more tickets to the same party with the same name and email is refused with the raw error "MEMBER: two rows have the same group=…; person=…". `takeTickets` in `internal/db/celebratevisitors.go` makes the buyer a ticket holder again although they already hold one.
  Either give them the extra tickets for the other people named, or say plainly that they already have a ticket.
  Source: [Audit of 4161d93: Simplicity Audit](byre-app://task/tskULXEtDUmeLT?server=https://byre-iso.tailcecab.ts.net)
- Replace Celebrate's live Ticket Note
  The production `SETTING` row `setao0tIAGflC1` (app `celebrate`, key `Ticket Note`) says "You'll be invoiced by Helios within a few weeks after signing up." It shows on the ticket form above Continue to Payment and in the tickets email, but people pay by card through Stripe. Helios Ask repeats it too: asked how party tickets are paid for, it promises an invoice until this note changes, whatever its prompt says.
  Proposed value: "You pay by card when you get your tickets, or from the Pay button in your tickets email. Because this is a fundraiser, we don't offer refunds if you can't make it, but you are welcome to resell your ticket to another family."
  With that text in the sample data, Ask answered correctly. It is production data, so write it only on Ian's explicit go. The 2027 celebration's sales are closed now, so it matters on the ticket form once they open.
  Source: [Audit of 4858a78: Consistency Audit](byre-app://task/tskzVyLIQ2wKYN?server=https://byre-iso.tailcecab.ts.net)
- Show when a party or activity is cancelled, and stop sign-ups to it
  Celebrate and HCA-Team show an approved party or activity that was later cancelled as Open: `statusOf` in `web/celebrate/state.js` and `web/team/state.js` has no word for cancelled. The server also still accepts a free sign-up to a cancelled party (`joins` in `internal/db/policy.go` doesn't look at `status`), which reproduces on the sample data.
  Mark it Cancelled in both apps, and refuse new sign-ups and ticket purchases for it.
  Source: [Audit of e2364d5: Security Audit](byre-app://task/tskbG55vmEa6vR?server=https://byre-iso.tailcecab.ts.net)
- Stop one Celebrate payment taking several places
  At a priced party, a member can buy a place, pass the ticket on (Reassign), then take the place again on the same unpaid bill, and repeat. It works only through the write API, not Celebrate's form, and reproduces on the sample data. The rule that takes a paid place (`insert MEMBER` in `internal/db/policy.go`) only asks that an unpaid `PAYMENT` names the person, and passing a ticket on leaves its payment naming the old holder.
  Tie each place to its own bill, so a bill that has been used can't be used again. Checks that infer it from the rows there today were tried, and each was got round:
  1. Asking that every holder has a payment: buy for A and B, pass A's ticket to a guest and B's to A, then take B's place again. A's own payment hides the reuse.
  2. Comparing places with bills across the party: buy for A and R, the hosts remove R's ticket and a Celebrate admin cancels its bill, pass A's ticket to R, then take A's place again. The cancelled bill was counted.
  3. The same without cancelled bills: buy for A; another family buys, the hosts remove that ticket but leave its bill, and that family buys again, so it has two bills for one place; pass A's ticket to a guest, then take A's place again. The spare bill covers it.
  Totals can't settle it because nothing records which bill paid for which place, so one family's spare bill covers another's place. They can also refuse someone rightly billed, when the hosts gave a free place after that bill.
  Keep these working: a ticket passed on leaves its payment with whoever bought it, hosts give free places, and someone billed in an earlier write can be added later (`TestPartyInvitationsAcceptPaidExistingPeople`).
  Source: [Audit of ffaa5fc: Security Audit](byre-app://task/tskDN5x1GYyFIe?server=https://byre-iso.tailcecab.ts.net)
- Say plainly why a party or activity that has had mail can't be deleted
  Deleting one with a letter on record fails with "MESSAGE …: group … names no row". That includes any dated party someone has said Yes to, since they are sent a calendar invite, and any activity that has made someone a co-chair. Mail keeps naming the group it was about, so such a group is closed, not deleted (`docs/datamodel.md`). Reproduced on the sample data in Celebrate (`deleteParty` in `web/celebrate/edit.js`) and HCA-Team (`deleteActivity` in `web/team/writes.js`).
  Either say so in those words, or have Delete close it.
  Source: [Audit of ffaa5fc: Simplicity Audit](byre-app://task/tskELNuBv9HyVt?server=https://byre-iso.tailcecab.ts.net)
- Stop Edit celebration linking an invitation another celebration already uses
  Add a celebration refuses an invitation that is already a celebration. Edit celebration's Invitation menu still lists every Gather invitation (`openCelebration` in `web/celebrate/edit.js`), so an admin can point two celebrations at one invitation there, and the write API allows it too. Found by reading the code, not tried. A check on the server when `GROUP.invitation` is set would cover both.
  Source: [Audit of 80e1a3b: Consistency Audit](byre-app://task/tskrjBodHVxQcU?server=https://byre-iso.tailcecab.ts.net)

# HCA-Team
- Keep the whole week in view on HCA-Team's Calendar on a computer
  Each column grows to fit its longest activity name, so a month with many long names runs past the right edge and the last days can't be seen. With production's dated activities loaded into the sample site, November 2025 did this at 1440 pixels wide, and eight months did at 901. The live page may show fewer activities than that.
  Letting names wrap onto a second line would keep them readable in full with even columns (`.calendar` in `web/team/style.css` and `web/common/monthgrid.css`).
  Source: [Audit of ed99b73: Simplicity Audit](byre-app://task/tskoeyHBYjY6fx?server=https://byre-iso.tailcecab.ts.net)
- Show the activity's dates beside a role's own timing words in HCA-Team emails
  When a role has its own timing words but no date, and the activity above it has dates, the sign-up email shows only the words, such as "Friday Night", so a volunteer who reads only that email can't tell which Friday. The only role like this so far was in last year's Family Camping.
  Show the activity's dates beside the role's words.
  Source: [Consistency audit 00079d8](byre-app://task/tsk8pAe5SflagG?server=https://byre-iso.tailcecab.ts.net)

# Helios Who?
- Delete the unused Family Photo Stale Years setting
  Nothing reads this setting, and Helios Who?'s Admin Tools no longer offers it. The production `SETTING` row is `set3gdqWUpmFSV` (value 1.5). Deleting it writes production data, so it needs Ian's explicit go. Then take the key out of the Who? admins' settings rule in `internal/db/policy.go` and out of `sampledata/dataconfig/SETTING.csv`.
  Source: [Audit of 3b09741: Consistency Audit](byre-app://task/tskRMj5yRJBZ4O?server=https://byre-iso.tailcecab.ts.net)

# Helios Ask
- Stop Helios Ask answering with a blank reply
  Ask gets `maxRounds` (8) rounds with Claude per question, the last with no lookups allowed (`Respond` in `internal/ask/claude.go`). When that last round comes back with no words, the person sees an empty answer and no error.
  Seen with the prompt from before this change: "I made an invitation on Helios Gather. Who sees it on the school calendar, and can I put it there for everyone?" used all eight rounds and returned nothing. Make sure a question that runs out of rounds still gets an answer or a plain message.
  Source: [Audit of 4858a78: Consistency Audit](byre-app://task/tskzVyLIQ2wKYN?server=https://byre-iso.tailcecab.ts.net)

# Data model
- Let a host remove a guest whose answer a hidden person recorded
  If someone recorded a guest's Yes or No and was later hidden, a host who removes that guest is refused with "remove guest[0]: no MEMBER …". Main does the same.
  `stageGuestRemoval` in `internal/db/guest_writes.go` clears the answers as the host's own write, which can't see a row naming a hidden person. Making the clearing the server's write would fix it, but would also skip the check that stops answers changing after the event has passed, so keep that check.
  Source: [Audit of 4161d93: Simplicity Audit](byre-app://task/tskULXEtDUmeLT?server=https://byre-iso.tailcecab.ts.net)
- Limit Heliosian audience rules to groups the admin can see
  A Heliosian admin can add a rule to a front-page audience group that names any group by its ID, such as a private event, and then read who is in it (`insert RULE` under Home admins in `internal/db/policy.go`). It reproduces on the sample data. It needs a Heliosian admin who knows the ID.
  Loop's rules already ask that the author sees the members of each group a rule names. Ask the same here, still allowing the plain and admins groups a Heliosian admin may read, and cover `target`, `within` and `under`.
  Source: [Audit of e2364d5: Security Audit](byre-app://task/tskbG55vmEa6vR?server=https://byre-iso.tailcecab.ts.net)
- Bring old helper groups in step in production
  Needs Ian's explicit go, since it writes production data. These rows stay as they are until the activity's or party's own setting is changed. Check each one again first.
  Shown to more people than it should be: CAFE Halcons's Going (`grpsIrNHDzxtnU`) is seen by everyone though the activity is hidden.
  Shown to fewer than its guest list setting says: CAFE Jayvens's Going and Not Going (`grpfH9D6S39R1J`, `grpwtBnkE7SSx6`) and International Night's Going (`grpklJBXBgH4FZ`). Changing these shows who is coming to more people, so ask about them separately.
  Already hidden, with a leftover members setting: the waitlists of Chowpatty Pool Party and First Lego League and Beyond (`grpGPq8KvSPrKa`, `grpm9Q3xz929iG`).
  Source: [Audit of c26b93b: Simplicity Audit](byre-app://task/tskcCfwbI1h4bT?server=https://byre-iso.tailcecab.ts.net)
- Stop deleted parties and activities leaving their managers groups behind
  Deleting a party leaves its "<name> Managers" group, which then shows in its hosts' Helios Who? sidebar. Reproduced on the sample data.
  Nothing records whether a managers group was made for that one thing or is an existing team, so the server can't safely delete it. Decide how to record that first, or have the page ask when something is deleted.
  Seven groups in production no longer manage anything. Whether to delete them is Ian's call: Carnival (`grpvnFa5BGxxdZ`), Turkey (`grpTtmhyPaorvW`), Run a Booth (`grpsUhuWRdn5jK`), Lower School Activities (`grpjoVRVaPsjtg`), Italy (`grpxDLA24Ii8cN`), Helios Spin Class (`grpxZA0nuwzRq6`) and Make Cocoa (`grp0yCT9q5mtSz`).
  Source: [Audit of c26b93b: Simplicity Audit](byre-app://task/tskcCfwbI1h4bT?server=https://byre-iso.tailcecab.ts.net)
- Read long PDFs whose page list is stored separately
  A PDF over 20 pages can keep its list of pages (`/Kids`) as an object of its own. pdfcpu then splits it into runs that hold no pages, so its text is never read and nothing is logged. Reproduced with a made-up 30-page PDF, before and after the security audit of ed99b733; not seen on a production PDF.
  Either resolve that list before splitting in `readPDFPages` (`internal/db/pdfpages.go`), or refuse a run that comes out with fewer pages than asked for.
  Source: [Audit of ed99b73: Security Audit](byre-app://task/tskB86MsIFa8Rz?server=https://byre-iso.tailcecab.ts.net)
- Let one bad item fail alone in the consent, calendar and search jobs
  In the consent form job, the Google Calendar import and search's text reading, a panic on one item is caught and logged but still stops the whole job, so none of the other items are processed. With a bad search text in place, a restarted server never becomes ready. No input is known to trigger it.
  Make only the bad response, event or text fail and be logged while the rest are processed. The catches are around the whole job today: `Consent.loop` (`internal/db/consent.go`), `CalendarWatcher.work` (`internal/db/calendargoogle.go`) and `rowsFor` in `Searcher.followChanges` (`internal/db/search.go`).
  Source: [Audit of ed99b73: Security Audit](byre-app://task/tskB86MsIFa8Rz?server=https://byre-iso.tailcecab.ts.net)
- Limit how much an attached PDF can unpack to
  A small PDF attached to an email can still take over 1 GB of the server's memory for a moment, and production has about 2 GB free. `unpacksWithin` (`internal/db/pdfpages.go`) refuses a PDF whose compressed streams of objects pass 16 MB, but only once pdfcpu has read the file. During that read pdfcpu unpacks and keeps a whole stream when another stream's `/Length` is a number stored in it, and its own limit across streams is never under 1 GiB. A made-up 1.8 MB PDF with 60 such streams of 15 MB peaked at 1.3 GB before it was refused.
  pdfcpu 0.16.4 has no setting for that total. `newObjectStreamDecodeBudget` in its `pkg/pdfcpu/read.go` sets it, and the code review found that using `conf.DecodeLimit()` there refused the same kind of file in 15 ms with 121 MB at peak. Decide whether to carry a changed copy of pdfcpu (28 MB) or ask its author for the setting. Then drop the stream count in `unpacksWithin`, keep the object count, and test a `/Length` that points into a large stream.
  Source: [Audit of a728995: Security Audit](byre-app://task/tskr89ID4HazfZ?server=https://byre-iso.tailcecab.ts.net)
- Refuse a Helios MCP request holding too many values before it is unpacked
  The MCP library unpacks a whole request, up to 4 MB, before any limit applies. A 4 MB `helios_whoami` call from an ordinary member, its unused `_meta` field filled with tiny values (`"_meta":{"x":[{"":0},{"":0},...]}`), adds 663 MB and is answered. 24 at once took the process to 6.8 GB on a copy of production's data; production is one 4 GB server. This hasn't been tried against production.
  Refuse such a request before the library reads it, whichever field the values are in, while still letting a super admin's large `helios_write` through. Test it alone and 24 at once.
  Source: [Audit of 00079d8: Security Audit](byre-app://task/tsk71bpGszhXTP?server=https://byre-iso.tailcecab.ts.net)
- Stop queued resends when the event is cancelled
  A resend already in the outbox still goes to an unanswered guest after a host cancels the event: they get "Reminder: you're invited". Reminders and invitations are stopped.
  The cancelled check in `sendQueued` (`internal/db/invitemail.go`) names `invitation` and `reminder` but not `resend`. Reproduced on the code before and after the answered check was added.
  Source: [Stop queued reminders to guests who have answered](byre-app://task/tskd4gMtBoRnvp?server=https://byre-biggie-davis.tailcecab.ts.net)
- Follow renamed school lists in the imports and permission rules
  The pages and the server's own lookups now find a list at a past address, but these still compare the current one only:
  1. Permission rules (`internal/db/policy.go`). After Staff is renamed, `role_group` no longer recognizes it as a list the import keeps. That was run on the sample data. By reading, this lifts the rule that stops people who manage such a list from changing its members by hand, and My Heliosian would stop including staff events for staff. `super_admin` finds its group by address too, so renaming super-admins would leave nobody a super admin.
  2. `tools/import` finds lists by their current address, so an import after a rename makes a second list at the old address. This was run on the sample data for a class's parents list (`parentsGroups` in `tools/import/plan.go`), where the second list also takes that class's school mail, and for Staff, where the people the import brought in were only on the new list, so anything shared with the original list would miss them. By reading, Students, Parents, Adults (`roles`) and Everyone (`ensureEveryone`) are looked up the same way and need the same check. Classroom updates (`planUpdates` in `tools/import/updates.go`) would stop with "no parents group".
  3. The calendar import would stop with "no role group" if the everyone, parents or staff list is renamed (`NewVocabulary` in `internal/db/calendar.go`). Found by reading the code.
  Either follow past addresses there too, or don't let these lists be renamed. The permission rules' text is also part of the Query page's Claude prompt, so changing it means trying that prompt again.
  Source: [Simplicity audit 00079d8](byre-app://task/tskexAnaGmAOXF?server=https://byre-iso.tailcecab.ts.net)
- Delete the unused provider_id column
  Nothing writes `RECIPIENT.provider_id`, and no production row has a value in it. Take it out of `internal/db/schema.go`, the `RECIPIENT` rule in `internal/db/policy.go` and the sample data. The production sheet's column has to go at the same time, which needs Ian's explicit go.
  Source: [Simplicity audit 00079d8](byre-app://task/tskexAnaGmAOXF?server=https://byre-iso.tailcecab.ts.net)

# Issues
