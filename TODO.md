# Heliosian

Last verified: bff8f634

- Show "Uploading…" on the Flyer card
  While a flyer uploads and its picture is made, the Flyer card in Celebrate, HCA-Team and When keeps saying "No flyer yet" with Upload still live, so someone could think nothing happened and upload again. Five photos uploaded in production since December 21 took 2 to 7 seconds each to process, and flyers go through the same step. Cover a first flyer as well as a replacement.
  Source: [Add Flyer upload TODO](byre-app://task/tsk5XjSyDCuG35?server=https://byre-iso.tailcecab.ts.net)
- Darken the shared no-picture tile in dark mode
  The default tile for something with no picture is a pale literal, `#cfe3e2`, in `web/common/cardgrid.css` (cards) and `web/common/heroimage.css` (the picture at the top of a page). Celebrate, Gather, When and Wiki load one or both, so their tiles may stay pale in dark mode. Found by reading the code, not seen on those apps' pages. HCA-Team sets its own category colors over it.
  Source: [Darken HCA-Team's no-picture tiles in dark mode](byre-app://task/tsk4vV4D4g8Wig?server=https://byre-biggie-davis.tailcecab.ts.net)
- Speed up the list of groups in the rule editor
  Opening the rules on an email list or guest list shows "Loading the groups…" for about half a second for a parent (520 ms on production, Dec 25). `ruleChoices` in `web/common/listrules.js` asks for every group whose members the person may see. On a copy of production's data, most of that time went on two rules in `internal/db/policy.go`, run on each of thousands of groups: `implementation_only`, which hides groups that only serve another one, and `sees_members`.
  Source: [Performance audit 5c7e48d](byre-app://task/tskNrvYuptwgxZ?server=https://byre-iso.tailcecab.ts.net)
- Tell people to reload a page that is older than the server
  When a page loaded before a deploy has a request refused because the server has changed, the person isn't told to reload. For example, tapping Yes on a Helios When event page left open across the Simplicity audit of 9f18ec57 saves the answer, but the calendar reload after it fails and the page shows neither the answer nor an error.
  Source: [Simplicity audit 9f18ec5](byre-app://task/tskywOFRkz1bcM?server=https://byre-iso.tailcecab.ts.net)
- Show why a picture import failed when the results are scrolled
  In the Find an image window (`openImageSearch` in `web/common/images.js`), "Importing…" and the reason an import failed appear only at the top. In Celebrate, When, Wiki and HCA-Team the whole window scrolls, so someone who picks a picture far down the list on a phone sees the tile fade and then clear, but not the reason. Heliosian scrolls only its results, so its message stays in view. Reproduced on the sample data at 375 pixels wide with a simulated failure.
  Source: [Share image search styles](byre-app://task/tskJYBsy3WnWAT?server=https://byre-biggie-davis.tailcecab.ts.net)

# Helios Staff Birthdays
- Don't offer last year's charity once it isn't allowed
  On a staff member's page in Staff Birthdays, the Last Year card still offers Use Last Year's Donation when last year's charity is no longer allowed. Tapping it fails with "you may not change BIRTHDAY_YEAR.charity" and records nothing. In production this affects two staff members still to be asked this school year, in March and May 2027. Don't offer the button there.
  Source: [Hide unavailable charity reuse](byre-app://task/tskCpDTun1ezNh?server=https://byre-iso.tailcecab.ts.net)
- Show Select Donation's button names on a phone in Staff Birthdays
  On a staff member's page at phone width, the two buttons beside Select Donation (Record Donation, and Use Last Year's Donation or Use Default Donation) are blank dots. Seen on the sample data on Hollis Grant's page at 390 pixels wide.
  `web/common/rows.css` hides the words of buttons in `.row-actions` on phones, leaving their icons, and these two have no icon (`askBand` in `web/birthday/pages/staff.js`). Either keep their words there, or give them icons.
  Source: [Audit of a728995: Consistency Audit](byre-app://task/tsk20ek2hsfqVS?server=https://byre-iso.tailcecab.ts.net)
- Refuse to leave Staff Birthdays without a setting its mail needs
  Refuse a write or a sheet load that leaves Staff Birthdays without its Year Start, Request Lead Days or Due By Lead Days setting. Deleting one of those `SETTING` rows, or renaming its key, is still accepted from a super admin or a direct sheet edit, and then no birthday mail goes out: the mailer panics on every pass, which is caught and logged. Opening Staff Birthdays fails too. Found by reading the code.
  `checkBirthdaySettings` in `internal/db/birthdays.go` already refuses a value the server can't read, on a write and on a load, but only looks at the rows that are there. `birthdayRows` and `birthdayYearOf` panic when one is missing.
  Source: [Security audit 41e14fe](byre-app://task/tskkkKXiKKiAta?server=https://byre-iso.tailcecab.ts.net)
- Make each birthday email fail on its own
  A panic while writing one birthday email stops the round before the emails already sent are recorded, so every later round (at least every five minutes) sends those again. With a failure forced on the fourth email, three rounds sent the first three people three copies each. Nothing known triggers it today, and only the server log would show it. Isolate each birthday email the way each invitation already is.
  Source: [Security audit 0001458](byre-app://task/tske8InkAsNsHz?server=https://byre-iso.tailcecab.ts.net)

# Helios When
- Stop Edit Event discarding classroom and category changes on school events
  On an event the calendar import brings, Helios When's Edit Event form has a Who tab where an admin can change the classrooms and the category. Saving drops both (`eventForm` in `web/when/eventform.js` calls `editEvent` with `classrooms: null, category: ''`) and still says "Saved over the school's version".
  Either save those changes or don't offer the tab on these events.
  Source: [Audit of 4858a78: Consistency Audit](byre-app://task/tskzVyLIQ2wKYN?server=https://byre-iso.tailcecab.ts.net)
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
- Send the cancellation to children whose parent said Yes for them
  When an invited parent answers Yes for a child, the child is emailed a calendar invite. If the host then cancels and notifies guests, the email goes only to people who were sent the invitation (`mailedBy` in `internal/db/invitations.go`), so the child isn't told and keeps the event on their calendar. In production, 13 students across three upcoming Gather parties are down as Yes this way: Greetings, Earthlings!, Halcon Winter Party and Jayvens' Winter Par-Tee. The first of the three, Halcon Winter Party, is on January 16.
  The same happens to anyone who opens an event's link and says Yes without being invited, reproduced on the sample data. By reading the code, it also covers Delete event, offered before any invitation goes out, which tells nobody, and a student invited with their parents copied, whose cancellation carries no calendar file.
  Send the calendar cancellation to everyone who was emailed a calendar invite, then drop the exceptions from the two cancel windows (`openCancel` in `web/common/guestpopups.js`, `cancelWithNotice` in `web/gather/editor.js`).
  Source: [Audit of 5c7e48d: Consistency Audit](byre-app://task/tskYRx8JjtwCck?server=https://byre-iso.tailcecab.ts.net)
- Update students' calendars when an event changes
  After changing an event, Send the update tells the host that each guest's "calendar invite is replaced with the new one". For a student whose parents are copied on the email, no calendar file is attached, so an event already on the student's calendar keeps its old time. Reproduced on the sample data: the student said Yes and got a calendar invite, then the update came without one.
  `sendCopy` in `internal/db/invitemail.go` leaves the file off any email with someone copied. Send the student the new calendar file separately, as their first one was. The TODO about sending cancellations to children covers the same gap for cancelled events.
  Source: [Consistency audit 391e5f9](byre-app://task/tskhsM3GHq77rA?server=https://byre-iso.tailcecab.ts.net)
- Stop copying parents who have left Helios on their child's mail
  When a parent leaves Helios and their child stays, the parent keeps their place in the family, so an invitation sent to the child is still copied to the parent's address. The child's email then also comes without its calendar invite, though the send windows say it has one. Reproduced on the sample data by marking Rowan Ashdown as having left and inviting Juni. Nobody in production is marked as having left today.
  Leave people with `PERSON.deactivated` set out of the parents `withParents` in `internal/db/membershipmail.go` finds, which the invitation, sign-up and ticket emails share.
  Source: [Consistency audit 9f18ec5](byre-app://task/tskpZOReTxkC3S?server=https://byre-iso.tailcecab.ts.net)
- Mark cancelled events in Helios When's lists
  A cancelled event stays under My Events, Attending for guests who said Yes, with nothing there saying it was cancelled. Reproduced on the sample data (`myEvents` in `web/when/state.js`). By reading the code, the month and the saved calendars' feeds don't leave it out either (`matchingQuery` in `web/common/calendar.js`, `internal/db/savedsearch.go`).
  Either mark it cancelled in each place or leave it out.
  Source: [Audit of 5c7e48d: Consistency Audit](byre-app://task/tskYRx8JjtwCck?server=https://byre-iso.tailcecab.ts.net)
- Say When's admins are emailed about an invite-only event
  The Invite only choice in Helios When and Helios Gather says Helios When's admins can open the event, but not that they are emailed its name, time and link as soon as it is added. Someone planning a surprise for an admin wouldn't know the admin has already been told.
  Say so in both choices (`web/when/eventform.js`, `sharingField` in `web/gather/editor.js`). `tellAdmins` in `internal/db/invitemail.go` sends the email, to every When admin but the person adding the event.
  Source: [Consistency audit 00014583](byre-app://task/tskwF1oCoIJZlL?server=https://byre-iso.tailcecab.ts.net)
- Use the theme's own answer words on Helios When's event page
  A themed Gather invitation's event page on Helios When shows Yes, No and No response on its Guest list card and table, while Gather shows the theme's words (Beam me down, Can’t make it, Still orbiting). Nothing under `web/when` sets `answerWords` on the event. Seen on the sample spring-gala invitation.
  Source: [Guest list theme answer words](byre-app://task/tskH61ONoFbSyb?server=https://byre-biggie-davis.tailcecab.ts.net)
- Keep an event on My Heliosian after someone answers Maybe
  In a category that is off by default (Athletics, Clubs, LARP, Deadline), someone invited by name who answers Maybe loses the event from My Heliosian, on both Helios When and the home page. A Maybe also takes it out of the RSVP panel, so it shows in neither place. Keep it on My Heliosian once the viewer has answered Maybe, even when its category is off by default. No event in production has named guests in those categories today.
  Source: [Audit of 0001458: Simplicity Audit](byre-app://task/tsktIGVsKOQHaA?server=https://byre-iso.tailcecab.ts.net)

# Helios Gather
- Try a real Google Photos pick on the live Gather
  After deploy, try one real Choose from Google Photos pick on the live Gather and confirm the copies land (the Google Cloud setup is already done).
- Make Hide hosts hide names on Gather invitations
  Hide hosts says "Only the hosts see who hosts this event now", but when an invitation has no "Hosted by" words, its public page, link preview and mail still name the hosts.
  The server can't tell hidden from never set: Hide hosts blanks the managers group's `visible_to`, and `createInvite` (`web/gather/state.js`) leaves it blank on every new invitation.
  Decide whether new invitations show their hosts, set `visible_to` when they are made, then have `hostedBy` (`internal/db/invitemail.go`) and `eventView` (`internal/db/invitehooks.go`) leave hidden hosts out.
  Source: [Security audit](byre-app://task/tskREubeHOzcCB?server=https://byre-iso.tailcecab.ts.net)
- Shrink large transparent theme pictures on Gather
  A parent invited to the event with the cookie theme downloads 3.0 MB on Gather's front page, and 2.3 MB of it is one picture, `cookie-seal.png` (`THEME_PICTURE` row `tpc0m1f0FBRqnc`). The server keeps transparent pictures as PNG at up to 2,048 pixels (`ReencodePicture` in `internal/blob/blob.go`), though a seal is drawn small. Atlantis's sticker is 1.4 MB for the same reason.
  Either make transparent theme pictures at a smaller size, or replace those two files with smaller ones. Check first how large each is drawn.
  Source: [Audit of 61ba9fb: Performance Audit](byre-app://task/tskxEg6vMIM9IC?server=https://byre-iso.tailcecab.ts.net)
- Keep Preview off the Notes from guests title in narrow windows
  Gather: between 901 and about 961 px wide, the Preview button touches the end of the Notes from guests title.
  Source: [Keep Preview and Edit under the theme editor](byre-app://task/tskbuDJ1oRB5QE?server=https://byre-biggie-davis.tailcecab.ts.net)
- Send hosts one email for each signed-out RSVP, not one for each person
  Hosts who turned on answer notices get a separate email for every person in an RSVP. On the sample data, one signed-out RSVP for 20 people sent the host 20 emails. A public event takes 200 of these RSVPs an hour, so someone could send each such host about 4,000 emails in an hour, with names they chose in the subjects.
  Send one email that names everyone in the RSVP (`tellHosts` in `internal/db/invitemail.go`, called for each `MEMBER` row from `react`).
  Source: [Security audit 391e5f9](byre-app://task/tsktT3NtOukemD?server=https://byre-iso.tailcecab.ts.net)
- Limit an event's answer emails to hosts across every route
  On a public event whose host has answer notices on, five signed-out RSVPs from different addresses, each followed by 60 calendar replies, sent that host 305 emails within seconds on the sample site. Calendar replies count only toward each guest's own 60 an hour (`replies` in `internal/db/invitehooks.go`), and every new address gets another 60.
  Bound the answer emails one event can send its hosts across signed-out RSVPs, guest links and calendar replies together, while still leaving hosts with each person's latest answer.
  Source: [Security audit 391e5f9](byre-app://task/tsktT3NtOukemD?server=https://byre-iso.tailcecab.ts.net)
- Say which admins can read a note to the hosts
  Guests writing to an event's hosts are told "the admins" can read the note, without saying which. The Invite only choice names Helios When's admins.
  Name them everywhere the note's readers are described: for guests and hosts in `web/common/hostnotes.js`, and on the page for guests outside Helios in `web/public/common/extrsvp.js`. The rule is `runs_list` in `internal/db/policy.go`: Helios When's admins and the super admins, and for a celebration's invitation, Celebrate's admins too.
  Source: [Consistency audit 00014583](byre-app://task/tskwF1oCoIJZlL?server=https://byre-iso.tailcecab.ts.net)
- Decide whether unsent guests count as No response
  The Guest list card's No response row leaves out people not yet sent the invitation (0 on the sample spring-gala), while the guest table labels those same 6 people with the unanswered word (Still orbiting). Ordinary invitations do the same with No response.
  Source: [Guest list theme answer words](byre-app://task/tskH61ONoFbSyb?server=https://byre-biggie-davis.tailcecab.ts.net)

# Helios Celebrate
- Test the Celebrate-hosted guest page
  Outside guests of a celebration invitation are linked to Celebrate's `/ext/{token}` (`guestLink`), and Celebrate serves that page. The link is checked in `TestCelebrationInvitationsSendFamiliesToCelebrate`. The page itself is not.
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
- Send waitlist emails to whoever is bringing the guest
  When a Celebrate waitlist place is for a named guest with no email address, "You're on the waitlist" goes to nobody, and the hosts' notice says a reply reaches the guest directly when it can't.
  Send the email to the person bringing the guest, name that person in the hosts' notice as the one a reply reaches, and put their address on Reply-To.
  Source: [Consistency audit 391e5f9](byre-app://task/tskhsM3GHq77rA?server=https://byre-iso.tailcecab.ts.net)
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
- Agree whose party tickets count as yours
  Heliosian's home page and Celebrate count a ticket as yours if you bought it for a guest or added the person. Helios When counts only tickets held by you or your family. So after buying only a guest's ticket, the home page says "You have a ticket" and When says "Get tickets". The wider rule also tells a host who gave someone a ticket that they have one. Found by reading the code.
  Pick one rule, then build the home page's party list from the calendar it already loads (`partiesWidget` in `web/home/parties.js`, `buildCalendar` in `web/common/calendar.js`), which would drop five queries.
  Source: [Simplicity audit 391e5f9](byre-app://task/tskbhOcjPO7ZY3?server=https://byre-iso.tailcecab.ts.net)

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

# Helios Loop
- Tell someone who left a Hidden list that they're unsubscribed
  On a Hidden email list's page in Helios Loop, someone who has unsubscribed sees only a Resubscribe button. Other lists also say "You unsubscribed and get no mail from it. Resubscribe to get its mail again." Show the same line there.
  Source: [Consistency audit 816040b](byre-app://task/tskwu5cO4o8GFF?server=https://byre-iso.tailcecab.ts.net)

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
- Shorten how long a big change to lists holds up everyone's saves
  Nobody else's save goes in until a write finishes, and each edit to a list or its people works out who is in every group again. With 541 people in the sample data, one write adding 400 lists took 11.7 seconds before the limits in `internal/db/memberships.go`, and 200 rules on one list took about 4 seconds with them. A member's write may hold 2,000 edits (`batchEdits` in `internal/db/writes.go`); the most seen in production in 30 days was 68, super admins aside.
  Either lower that limit, or keep the table of everyone's memberships (`effectiveAll` in `internal/db/effective.go`) from being rebuilt whole after each edit.
  Source: [Security audit 5c7e48d](byre-app://task/tskm5JqiUq7mwj?server=https://byre-iso.tailcecab.ts.net)
- Stop two members together passing the limit on memberships
  One member makes thousands of lists that each take in a second member's empty list. The second then adds everyone to that one list, and every list fills at once. `checkMemberships` in `internal/db/memberships.go` misses it because it counts only the groups of whoever makes the change and whoever made the changed list. With 541 people, 2,000 lists kept 444 MB of the server's memory and 4,000 kept 904 MB.
  Bound what a change adds across every group it fills, whoever made them.
  Source: [Security audit 5c7e48d](byre-app://task/tskm5JqiUq7mwj?server=https://byre-iso.tailcecab.ts.net)
- Stop one person's chained lists filling the server's memory
  A student can make lists that each take in the one before. On the sample data, saved as a student with every list empty, 2,000 of them keep about 107 MB in memory and 4,000 keep about 480 MB, because each list keeps a record of every list it draws from. Saving 4,000 took 52 s of processor time, and nobody else's save goes in meanwhile. A restart works the lists out and fills the memory again.
  The limit on memberships counts only people, so it never refuses these, and the item about two members together passing that limit wouldn't cover it. Make what chained lists cost stay in proportion to how many there are, and measure 2,000 and 4,000 as a student before and after.
  Source: [Security audit 816040b](byre-app://task/tskMww24Trhnzh?server=https://byre-iso.tailcecab.ts.net)
- Follow renamed school lists in the imports and permission rules
  The pages and the server's own lookups now find a list at a past address, but these still compare the current one only:
  1. Permission rules (`internal/db/policy.go`). After Staff is renamed, `role_group` no longer recognizes it as a list the import keeps. That was run on the sample data. By reading, this lifts the rule that stops people who manage such a list from changing its members by hand, and My Heliosian would stop including staff events for staff. `super_admin` finds its group by address too, so renaming super-admins would leave nobody a super admin.
  2. `tools/import` finds lists by their current address, so an import after a rename makes a second list at the old address. This was run on the sample data for a class's parents list (`parentsGroups` in `tools/import/plan.go`), where the second list also takes that class's school mail, and for Staff, where the people the import brought in were only on the new list, so anything shared with the original list would miss them. By reading, Students, Parents, Adults (`roles`) and Everyone (`ensureEveryone`) are looked up the same way and need the same check. Classroom updates (`planUpdates` in `tools/import/updates.go`) would stop with "no parents group".
  3. The calendar import would stop with "no role group" if the everyone, parents or staff list is renamed (`NewVocabulary` in `internal/db/calendar.go`). Found by reading the code.
  Either follow past addresses there too, or don't let these lists be renamed. The permission rules' text is also part of the Query page's Claude prompt, so changing it means trying that prompt again.
  Source: [Simplicity audit 00079d8](byre-app://task/tskexAnaGmAOXF?server=https://byre-iso.tailcecab.ts.net)
- Delete the leftover all_day columns from the production sheet
  `GROUP.all_day` is now worked out from the start, and `GROUP_SOURCE.all_day` is gone. The server ignores both columns in the production groups spreadsheet, but someone looking at the sheet can still see and edit them. Delete them once this change is live. It writes production data, so it needs Ian's explicit go. The unused `RECIPIENT.provider_id` column, already in this file, could go at the same time.
  Rolling back past this commit needs those columns, so delete them only once a rollback is off the table.
  Source: [Simplicity audit 9f18ec5](byre-app://task/tskywOFRkz1bcM?server=https://byre-iso.tailcecab.ts.net)
- Delete the unused provider_id column
  Nothing writes `RECIPIENT.provider_id`, and no production row has a value in it. Take it out of `internal/db/schema.go`, the `RECIPIENT` rule in `internal/db/policy.go` and the sample data. The production sheet's column has to go at the same time, which needs Ian's explicit go.
  Source: [Simplicity audit 00079d8](byre-app://task/tskexAnaGmAOXF?server=https://byre-iso.tailcecab.ts.net)
- Stop the stock preview test failing at random
  `TestAPreviewThatBreaksItsReaderCanBeAskedForAgain` (`internal/db/stock_async_test.go`) fails about 2 times in 60 with "no such object", on main too. Its sample picture has no `url`, so the background save is refused ("STOCK: url is required"), and the picture is probably dropped before the second request. Give it a `url`, then run it a few hundred times.
  Source: [Simplicity audit 5c7e48d](byre-app://task/tskykt0Cf8lGhy?server=https://byre-iso.tailcecab.ts.net)
- Stop a failed list email going out again after a restart
  When sending a Helios Loop email fails for hundreds of people at once, such as while Mailgun is down, the list of failures can pass the 50,000 characters a cell takes. The save is then refused, so the email stays marked as not sent on, and the next restart sends it to everyone again, including those who already got it. At about 160 characters for each failure, roughly 310 failures are enough, and the largest lists have over 500 people. Found by reading the code, not reproduced.
  Shorten the list of failures before saving it (`forward` in `internal/db/listmail.go`), keeping how many failed and the first few.
  Source: [Security audit 9f18ec5](byre-app://task/tskEylZEzHSsOd?server=https://byre-iso.tailcecab.ts.net)
- Limit how much text one write to Google Sheets carries
  Saves that arrive while a write is running are joined into one write with no ceiling. On the sample data, nine 15.5 MB saves sent together by one signed-in parent became a 15.5 MB write followed by one of 124 MB. A 16 MB write took about 30 seconds on a scratch spreadsheet, and Google ends a request after 180 seconds, so a write that size would probably fail every retry and end the server. That failure is an estimate; no joined write has been sent to Sheets.
  Split joined writes by size in the shared write path (`flush` in `internal/store/book.go`), and measure one of several joined 16 MB saves on a scratch spreadsheet before and after.
  Source: [Security audit 9f18ec5](byre-app://task/tskEylZEzHSsOd?server=https://byre-iso.tailcecab.ts.net)
- Keep a party's street address from people outside Helios until they pay
  Anyone who joins a full party's waitlist signed out, or takes a ticket and hasn't paid, is emailed the host's street address without signing in. Reproduced on the sample data. `partyLetter` and `partyEvent` in `internal/db/partymail.go` put the address in every party email and its calendar invite.
  For people outside Helios, leave the address out of both the waitlist email and the unpaid-ticket email, with its calendar invite, and send it once they have paid. Then update the Street address hint in `web/celebrate/edit.js` to match.
  Source: [Consistency audit 41e14fe](byre-app://task/tskO7ddUc8uWym?server=https://byre-iso.tailcecab.ts.net)
- Keep a celebration's address when its invitation is removed
  In Celebrate's Edit Celebration, setting Invitation to None and saving must not change the celebration's address. Greetings, Earthlings! has a two-line address, and the form's one-line Address field drops the line break, so the save counts it as an edit and stores the changed address.
  Keep the stored address unless the admin edits the field (`openCelebration` in `web/celebrate/edit.js`), and check it in a browser.
  Source: [Consistency audit 41e14fe](byre-app://task/tskO7ddUc8uWym?server=https://byre-iso.tailcecab.ts.net)
- Don't remind guests who were only just invited
  With Remind people who haven't answered set to 7 days before, someone invited 3 days before gets the invitation and then, within about five minutes, "We haven't heard from you yet". Reproduced in a test. Two upcoming parties use the setting: Halcon Winter Party on January 16 and Jayvens' Winter Par-Tee on February 7.
  `remindersDue` in `internal/db/autoremind.go` checks only the event's date. Also leave out anyone whose invitation went out after the reminder day.
  Source: [Consistency audit 41e14fe](byre-app://task/tskO7ddUc8uWym?server=https://byre-iso.tailcecab.ts.net)
- Copy the HCA on birthday emails started from the page
  Staff Birthdays' reminder email opens the outreach message with the CC on outreach address filled in, which is hca@heliosschool.org in production. Compose Email on the staff member's page and in the lists opens the same message without it. Found by reading the code.
  Add the CC to `emailLink` in `web/birthday/state.js`, and change the setting's hint in `web/birthday/edit.js`, which mentions only reminders.
  Source: [Consistency audit 41e14fe](byre-app://task/tskO7ddUc8uWym?server=https://byre-iso.tailcecab.ts.net)

# Issues
