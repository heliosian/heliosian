package db

import (
	"fmt"
	"strings"

	"heliosian/internal/store"
)

type Kind int

const (
	Text Kind = iota
	Enum
	ID
	Ref
	Bool
	Int
	Money
	Float
	Date
	Moment
	Blob
	Order
	Email
	URL
	Words
)

type Value struct {
	Name        string
	Description string
}

type Column struct {
	Name         string
	Kind         Kind
	Prefix       string
	Target       string
	Values       []Value
	Required     bool
	Default      string
	Generated    bool
	RetainOnHide bool
	Private      bool
	Made         bool
	Description  string
}

type Table struct {
	Name          string
	Sheet         string
	Unique        []string
	Distinct      []string
	Columns       []Column
	AppendOnly    bool
	Generated     bool
	Generate      func(row store.Row, rows func(id string) store.Row, origin func(app string) string)
	GeneratedFrom []string
	Description   string
}

const (
	PeopleSheet    = "datapeople"
	GroupsSheet    = "datagroups"
	DocumentsSheet = "datadocuments"
	MailSheet      = "datamail"
	ConfigSheet    = "dataconfig"
)

var Sheets = []string{PeopleSheet, GroupsSheet, DocumentsSheet, MailSheet, ConfigSheet}

func (t Table) In(sheet string) bool {
	return t.Sheet == sheet
}

var (
	apps = []Value{
		v("who", "Helios Who?, the directory"),
		v("when", "Helios When, the calendar"),
		v("team", "HCA-Team, volunteering"),
		v("celebrate", "Helios Celebrate, the fundraiser parties"),
		v("birthday", "Staff Birthdays"),
		v("loop", "Helios Loop, the email lists"),
		v("ask", "Helios Ask"),
		v("admin", "the admin pages"),
		v("home", "Heliosian, the front page"),
		v("wiki", "Helios Wiki, parent-to-parent info"),
		v("mcp", "Helios MCP, Helios's data for AI tools"),
		v("gather", "Helios Gather, invitations in an envelope"),
		v("photos", "Helios Photos, the index of photo albums"),
	}
	grades = []Value{
		v("K", "Kindergarten"),
		v("1", "Grade 1"),
		v("2", "Grade 2"),
		v("3", "Grade 3"),
		v("4", "Grade 4"),
		v("5", "Grade 5"),
		v("6", "Grade 6"),
		v("7", "Grade 7"),
		v("8", "Grade 8"),
	}
	sources = []Value{
		v("veracross", "written by the Veracross import"),
		v("manual", "added by hand or by an app"),
		v("guest", "a guest: someone outside the school's records, or the shown twin of someone who isn't"),
	}
	senders = []Value{
		v("everyone", "anyone, from any address, in Helios or not"),
		v("members", "its effective members and managers"),
		v("managers", "its managers alone"),
		v("none", "nobody"),
	}
	consents = []Value{
		v("listed", "consented: shown"),
		v("withheld", "not consented, or no answer: never shown outside import mode"),
	}
	shares = []Value{
		v("shared", "shown to whoever sees the row"),
		v("withheld", "never shown, not even to its owner"),
	}
)

func v(name, description string) Value {
	return Value{Name: name, Description: description}
}

func ident(prefix string) Column {
	return Column{Name: "id", Kind: ID, Prefix: prefix, Required: true, Description: "This row's ID."}
}

func token(name, prefix string) Column {
	return Column{Name: name, Kind: ID, Prefix: prefix, Required: true}
}

func ref(name, target string) Column {
	return Column{Name: name, Kind: Ref, Target: target}
}

func enum(name string, values ...Value) Column {
	return Column{Name: name, Kind: Enum, Values: values}
}

func col(name string, kind Kind) Column {
	return Column{Name: name, Kind: kind}
}

func generated(name string) Column {
	return Column{Name: name, Kind: Text, Generated: true}
}

func (c Column) required() Column {
	c.Required = true
	return c
}

func (c Column) byDefault(value string) Column {
	c.Required = true
	c.Default = value
	return c
}

func (c Column) private() Column {
	c.Private = true
	return c
}

func (c Column) made() Column {
	c.Made = true
	return c
}

func (c Column) retainOnHide() Column {
	c.RetainOnHide = true
	return c
}

func (c Column) about(description string) Column {
	c.Description = description
	return c
}

func (c Column) ValueNames() []string {
	out := []string{}
	for _, value := range c.Values {
		out = append(out, value.Name)
	}
	return out
}

var Tables = []Table{
	{
		Name:        "PERSON",
		Sheet:       PeopleSheet,
		Distinct:    []string{"google_subject"},
		Generate:    personGenerated,
		Description: "Anyone the community touches: a student, parent or staff member, or a guest. Whether someone is a student, parent or staff member is their membership of the role groups. Never deleted: deactivated instead, so what names them keeps its record.",
		Columns: []Column{
			ident(PersonPrefix),
			enum("source", sources...).required().about("Where the person came from."),
			col("vc_name", Text).about("Their name as Veracross has it, preferred first name and legal first name in brackets (Juni (Juniper) Ashdown). Written by the import."),
			col("vc_legal_name", Text).about("Their legal name as Veracross has it. Written by the import."),
			col("vc_name_long", Text).about("Their full name as the import reads it from vc_name (Juni Ashdown); name_long_override overrides it."),
			col("name_long_override", Text).about("Their full name as set in the app, in place of vc_name_long."),
			generated("name_long").about("Their full name: the override, else the import's."),
			col("vc_name_short", Text).about("Their short name as the import reads it from vc_name (Juni); name_short_override overrides it."),
			col("name_short_override", Text).about("Their short name as set in the app, in place of vc_name_short."),
			generated("name_short").about("Their short name: the override, else the import's."),
			col("vc_name_sort", Text).about("Their sorting name as the import reads it from vc_name (Ashdown, Juni); name_sort_override overrides it."),
			col("name_sort_override", Text).about("Their sorting name as set in the app, in place of vc_name_sort."),
			generated("name_sort").about("Their sorting name: the override, else the import's."),
			generated("name_show").about("The name to show: name_long, else Guest for a guest, else [Missing Name]."),
			col("slug", Text).about("Their short name in Who?'s addresses (/p/<slug>): the part of their primary address before the @, in lower case. Written by the import; a guest has none."),
			enum("vc_grade", grades...).about("A student's grade as Veracross has it. Written by the import; grade_override overrides it."),
			enum("grade_override", grades...).about("A student's grade as set in the app, in place of vc_grade."),
			{Name: "grade", Kind: Enum, Values: grades, Generated: true, Description: "A student's grade: the override, else Veracross's."},
			ref("vc_classroom", "GROUP").about("A person's classroom as Veracross has it. Written by the import; classroom_override overrides it."),
			ref("classroom_override", "GROUP").about("The classroom a student attends or a staff member teaches, in place of vc_classroom."),
			{Name: "classroom", Kind: Ref, Target: "GROUP", Generated: true, Description: "The classroom a student attends or a staff member teaches: the override, else Veracross's."},
			ref("vc_crew", "GROUP").about("A student's crew as Veracross has it. Written by the import; crew_override overrides it."),
			ref("crew_override", "GROUP").about("The crew a student attends or a staff member teaches, in place of vc_crew."),
			{Name: "crew", Kind: Ref, Target: "GROUP", Generated: true, Description: "The crew a student attends or a staff member teaches: the override, else Veracross's."},
			ref("vc_department", "GROUP").about("A staff member's department as Veracross has it. Written by the import; department_override overrides it."),
			ref("department_override", "GROUP").about("A staff member's department as set in the app, in place of vc_department."),
			{Name: "department", Kind: Ref, Target: "GROUP", Generated: true, Description: "A staff member's department: the override, else Veracross's."},
			col("vc_job_title", Text).about("A staff member's job title, Veracross's, else the school website's. Written by the import; job_title_override overrides it."),
			col("job_title_override", Text).about("A staff member's job title as set in the app, in place of vc_job_title."),
			generated("job_title").about("A staff member's job title: the override, else the import's."),
			col("vc_phone", Text).private().about("Their phone number as Veracross has it. Written by the import; phone_override overrides it."),
			col("phone_override", Text).private().about("Their phone number as set in the app, in place of vc_phone."),
			generated("phone").about("Their phone number: the override, else Veracross's; blank unless phone_consent is shared."),
			enum("phone_consent", shares...).about("Whether their phone number is shown, from the opt-in form; written by the consent import."),
			enum("vc_phone_visibility",
				v("visible", "Veracross shows the numbers"),
				v("mixed", "Veracross shows some of them"),
				v("hidden", "Veracross hides them")).about("Veracross's own privacy setting for phone numbers, already applied to the export; kept only to explain it on the profile."),
			enum("address_consent", shares...).about("Whether their address is shown, from the opt-in form; written by the consent import."),
			enum("vc_address_visibility",
				v("full", "Veracross shows the address"),
				v("partial", "Veracross shows part of it"),
				v("hidden", "Veracross hides it")).about("Veracross's own privacy setting for the address, already applied to the export; kept only to explain it on the profile."),
			col("pronouns", Text).about("Their pronouns, as they write them."),
			ref("pronunciation_original", "CONTENT").private().about("The recording of how their name is said, as uploaded."),
			ref("pronunciation", "CONTENT").made().about("The recording of how their name is said, as an AAC M4A, mono, 48 kHz, 64 kbps. Made by the server; blanked when the original changes."),
			col("facts", Text).about("Their about-me words on the profile."),
			col("facts_updated", Date).about("When their about-me words last changed."),
			col("photo_updated", Date).about("When their picture last changed."),
			col("vc_bio", Text).about("A staff member's bio from the school website's staff page. Written by the import."),
			col("birthday", Date).about("A staff member's birthday, for Staff Birthdays; the year is not used."),
			enum("birthday_participation",
				v("skip", "left out altogether: no assignment, outreach or donation"),
				v("no_newsletter", "asked and given for, never in the newsletter")).about("How a staff member wants to take part in Staff Birthdays, every year; blank takes part fully."),
			enum("consent", consents...).private().about("Whether they consented to be in the directory, from the opt-in form; written by the consent import. Shown in import mode alone."),
			col("child", Bool).about("An outside guest who is a child, marked as they are added, so an invitation's questions for kids reach them and those for adults don't; a student is a child whatever it says."),
			col("hidden", Bool).about("Out of every view but import mode's, with every row naming them, and refused at sign-in without being deactivated."),
			col("deactivated", Moment).about("When they stopped being part of the community. A deactivated person can't sign in and is in no group's effective members."),
			col("signed_out", Moment).about("When they last signed out everywhere; sessions from before it are refused."),
			col("google_subject", Text).private().about("The Google account ID bound by a party-size RSVP, hex-encoded to preserve case."),
			col("google_email", Email).about("The contact address for a party-size guest created from a Google account. It does not grant directory sign-in."),
			generated("path").about("Their page's address within an app, /p/ and their slug, else their ID."),
			generated("href").about("The address of their page on Who?."),
			generated("who_href").about("The address of their page on Who?."),
		},
	},
	{
		Name:        "PERSON_EMAIL",
		Sheet:       PeopleSheet,
		Unique:      []string{"address", "guest"},
		Generate:    emailGenerated,
		Description: "An email address a person uses. Sign-in, replies and inbound mail find the person through it; outbound mail goes to the primary. One person holds an address among students, adults and staff, and one among guests.",
		Columns: []Column{
			ident(PersonEmailPrefix),
			ref("person", "PERSON").required().about("Whose address it is."),
			col("address", Email).required().about("The address, in lower case. Never a .noemail placeholder."),
			col("primary", Bool).about("The address mail goes to. Exactly one per person with any address."),
			enum("source", sources...).required().about("Where the address came from."),
			{Name: "guest", Kind: Bool, Generated: true, Description: "Whether a guest holds it: source is guest."},
		},
	},
	{
		Name:        "PHOTO",
		Sheet:       PeopleSheet,
		Unique:      []string{"person", "group", "document", "highlight", "original"},
		Generate:    photoGenerated,
		Description: "A picture of a person, a group or a wiki page, or one of an event's highlights, exactly one: a portrait, a family photo, a classroom or grade tile, a category's or activity's picture, a picture a wiki page shows, a highlight on an event's Photos page. The first of a person's or group's in order is the one shown. Added through /api/do/photo, or a highlight copied from Google Photos through /api/do/highlights-pick; the server makes the re-encode, crop and thumbnail after the commit.",
		Columns: []Column{
			ident(PhotoPrefix),
			ref("person", "PERSON").about("The person it is of."),
			ref("group", "GROUP").about("The group it is of."),
			ref("document", "DOCUMENT").about("The wiki page that shows it, its markdown naming the photo."),
			ref("highlight", "GROUP").about("The event it is a highlight of, shown on the event's Photos page and never as the event's own picture."),
			col("order", Order).about("Its place among the person's or group's pictures, the first shown, or among the event's highlights."),
			ref("original", "CONTENT").required().private().about("The picture as uploaded, which can carry location and face tags."),
			ref("reencode", "CONTENT").made().about("The original turned upright, its tags dropped, as a JPEG at most 2048 pixels on its long side. Made by the server."),
			col("crop_left", Int).about("The crop box's left edge, in pixels of the re-encode."),
			col("crop_top", Int).about("The crop box's top edge, in pixels of the re-encode."),
			col("crop_width", Int).about("The crop box's width, in pixels of the re-encode."),
			col("crop_height", Int).about("The crop box's height, in pixels of the re-encode."),
			ref("crop", "CONTENT").made().about("The re-encode cut to the box. Made by the server."),
			ref("thumbnail", "CONTENT").made().about("A small copy of the image. Made by the server."),
			{Name: "image", Kind: Ref, Target: "CONTENT", Generated: true, Description: "The picture to show: the crop, else the re-encode."},
			col("ready", Bool).made().about("The made pictures match the current original and box. Set by the server; cleared when either changes."),
		},
	},
	{
		Name:        "PERSON_SETTING",
		Sheet:       PeopleSheet,
		Unique:      []string{"person", "app", "key"},
		Description: "A person's preference in one app, by key: a Team admin's notice kinds, a host's answer notices.",
		Columns: []Column{
			ident(PersonSettingPrefix),
			ref("person", "PERSON").required().about("Whose preference it is."),
			enum("app", apps...).required().about("The app it belongs to."),
			col("key", Text).required().about("Which preference, as the app names it."),
			col("value", Text).about("The preference's value, as the app reads it."),
		},
	},
	{
		Name:        "TODO_MARK",
		Sheet:       PeopleSheet,
		Unique:      []string{"person", "todo"},
		Description: "A person's mark on a to-do in Heliosian's Reminders: done, or saved to keep it listed.",
		Columns: []Column{
			ident(ToDoMarkPrefix),
			ref("person", "PERSON").required().about("Whose mark it is."),
			ref("todo", "TODO").required().about("The to-do."),
			enum("state",
				v("done", "they did it"),
				v("saved", "they keep it listed after it would go")).required().about("The mark."),
			col("changed", Moment).about("When they set it."),
		},
	},
	{
		Name:        "BIRTHDAY_YEAR",
		Sheet:       PeopleSheet,
		Unique:      []string{"person", "year"},
		Description: "One staff member's birthday in one school year for Staff Birthdays: who on the team has it, the outreach, the charity chosen and the newsletter that carried it.",
		Columns: []Column{
			ident(BirthdayYearPrefix),
			ref("person", "PERSON").required().about("The staff member whose birthday it is."),
			col("year", Int).required().about("The school year, by the calendar year it starts in."),
			ref("assigned_to", "PERSON").about("Who on the birthday team is looking after it."),
			col("assigned", Moment).about("When it was assigned to them."),
			col("invite_day", Date).about("The day to ask the staff member that the assignee's calendar invite last named; a new invite goes out when the day moves."),
			col("contacted", Moment).about("When the staff member was asked for their charity."),
			ref("contacted_by", "PERSON").about("Who asked them."),
			ref("charity", "CHARITY").about("The charity given to in their name."),
			col("note", Text).about("The staff member's own words about their choice."),
			col("recorded", Moment).about("When the charity was recorded."),
			ref("recorded_by", "PERSON").about("Who recorded it; blank when the weekly copy to the shared sheet chose it for them."),
			col("published", Moment).about("When it was copied for the newsletter."),
			ref("published_by", "PERSON").about("Who copied it for the newsletter; blank for the weekly copy."),
		},
	},
	{
		Name:        "SAVED_SEARCH",
		Sheet:       PeopleSheet,
		Unique:      []string{"token"},
		Generate:    savedSearchGenerated,
		Description: "A search a person keeps: a calendar they saved in When. Its words say what it holds, and each is also a personal feed address.",
		Columns: []Column{
			ident(SavedSearchPrefix),
			ref("person", "PERSON").required().about("Whose saved search it is."),
			col("name", Text).about("What they call it."),
			col("emoji", Text).about("The mark they gave it."),
			col("order", Order).about("Its place among their saved searches. The first is the calendar When and Heliosian open to for them."),
			col("default", Bool).about("Whether it is My Heliosian, the one calendar nobody can delete. When and Heliosian open to the first in order, whichever that is."),
			token("token", FeedTokenPrefix).about("The secret in its feed address. Minted by the server."),
			col("search", Words).required().about("What it holds: a JSON list of lists of words, a thing holding when it matches a word of every list. A word is a group's slug - the thing is for every one of the group's effective members, or sits under the group - going, which the viewer's household has a ticket, sign-up or yes for, waitlisted, a party the household waits for, or my-heliosian, the view My Heliosian has unless its owner kept another: their students' classrooms and the default categories, as they stand when it is read. A list of no lists holds everything the viewer has not hidden."),
			{Name: "condition", Kind: Text, Generated: true, Description: "The search as a condition on a group named @e, for a query to splice into its where: (from GROUP @e (where condition))."},
		},
	},
	{
		Name:        "GROUP",
		Sheet:       GroupsSheet,
		Distinct:    []string{"slug"},
		Generate:    groupGenerated,
		Description: "Any set of people, anything things are filed under, and anything on the calendar. A group sits under its parent; a thing's category is its parent. Its managers are the effective members of its managed_by group and of every group above it.",
		Columns: []Column{
			ident(GroupPrefix),
			ref("parent", "GROUP").about("The group it sits under: its category, the event or activity it is part of, a recurring event for an instance, its celebration, its gradeband or classroom, its day."),
			enum("kind",
				v("family", "a household: it manages itself, its students its children and everyone else its parents; only super admins, through the Veracross import, change who is in it"),
				v("classroom", "a school classroom, kept from people's classrooms"),
				v("grade", "a school grade, kept from people's grades"),
				v("gradeband", "a gradeband: a pair of grades and their classrooms; it takes in each grade and classroom under it by a rule the import keeps"),
				v("crew", "a crew within a classroom"),
				v("department", "a staff department, Veracross's"),
				v("event", "a When event; on the calendar when it has a start, and a recurring event when it has none and its instances under it"),
				v("day", "a school day on its date, under its day-type category, for the classrooms its rules name or all of them"),
				v("day_part", "a part of a school day: Dropoff, School, Pickup or Aftercare"),
				v("activity", "a Team activity; each school year is a root activity holding that year's"),
				v("party", "a Celebrate party"),
				v("ticket", "a kind of ticket an event sells, under it: its price, who it is for by age (ages) and how many there are (capacity); each ticket held is a member"),
				v("item", "something an event sells under it that nobody holds, such as covering a staff ticket, a donation or a level of giving, with what it pays for (description) and the most one buyer takes (per_person), each sold a payment"),
				v("celebration", "a Celebrate celebration, holding its parties"),
				v("album", "a photo album kept elsewhere, its url the album, filed under a category on Helios Photos: an album with no url and no parent"),
				v("category", "a heading or filter things are filed under through their parent"),
				v("group", "a group that is only a set of people: role groups, tags, Loop lists, audiences, room parents, a party's waitlist, a group's managers, who said they are coming or not"),
				v("admins", "an app's admins, named by APP.admins")).required().about("What the group is, where it shows a different way."),
			enum("status",
				v("pending", "awaiting approval; seen by its managers and its app's admins alone"),
				v("open", "live"),
				v("done", "an activity that happened, still shown"),
				v("cancelled", "called off"),
				v("closed", "gone from every list and page, kept for the messages naming it")).about("Where it stands."),
			col("slug", Text).about("Its short name in addresses: a page's friendly address, a list's email address, a grade's grade-k to grade-8."),
			col("name", Text).about("Its name. A family's is written by a trigger from its members' last names. A plain group that serves another is named by a trigger when it is given none, and renamed with the group it serves: <name> Managers, Waitlist, Going, Not Going, Maybe, Unsubscribed, Co-Chair Offers, Leads, Audience or Hidden."),
			col("subtitle", Text).about("A line under the name."),
			col("description", Text).about("What it is, in words. A category's is what the calendar classifier reads."),
			col("color", Text).about("A classroom's or grade's color."),
			ref("flyer_original", "CONTENT").private().about("A poster as uploaded, which can carry location tags."),
			ref("flyer", "CONTENT").made().about("The poster to show, whole: the original turned upright, its tags dropped, as a JPEG at most 2048 pixels on its long side. Made by the server; blanked when the original changes."),
			ref("share_picture_original", "CONTENT").private().about("A celebration's, party's or event's own link preview picture, as uploaded, which can carry location tags."),
			ref("share_picture", "CONTENT").made().about("The picture a link to a celebration, party or event shows in place of the drawn share card, cropped to fill it: the original turned upright, its tags dropped, at most 2048 pixels on its long side. Made by the server; blanked when the original changes."),
			ref("pronunciation_original", "CONTENT").private().about("The recording of how a family's name is said, as uploaded."),
			ref("pronunciation", "CONTENT").made().about("The recording of how a family's name is said, as an AAC M4A, mono, 48 kHz, 64 kbps. Made by the server; blanked when the original changes."),
			col("url", URL).about("A page elsewhere that it stands for, so a link is a group like any other."),
			col("listed", Bool).about("Shown in its app's lists; a group of kind group is also shown in Who? and the pickers."),
			col("default", Bool).about("A When category the calendar's filter starts with on."),
			col("order", Order).about("Its place among the groups beside it."),
			ref("visible_to", "GROUP").about("The group whose effective members can see it: everyone for all, the group itself for its members, blank for its managers and its app's admins alone (a hidden group). Its managers and its app's admins always can."),
			ref("members_visible_to", "GROUP").about("The group whose effective members can see who is in it, among those who can see it: everyone, the group itself, or blank for its managers alone."),
			ref("managed_by", "GROUP").about("The group whose effective members manage it and every group under it: edit it, see everyone in it, set anyone's place. A family manages itself, and a managers group usually itself; blank for none but its app's admins and the managers of the groups above it."),
			col("vc_address", Text).private().about("A family's address as Veracross has it. Written by the import; address_override overrides it."),
			col("address_override", Text).private().about("Its address as set in the app, in place of vc_address."),
			generated("address").about("Its address: the override, else Veracross's; for a family, blank unless address_consent is shared."),
			enum("address_consent", shares...).about("Whether a family's address is shown: shared only when every parent's is. Written by the consent import."),
			col("vc_phone", Text).private().about("A family's phone number as Veracross has it. Written by the import; phone_override overrides it."),
			col("phone_override", Text).private().about("Its phone number as set in the app, in place of vc_phone."),
			generated("phone").about("Its phone number: the override, else Veracross's; for a family, blank unless phone_consent is shared."),
			enum("phone_consent", shares...).about("Whether a family's phone number is shown: shared only when every parent's is. Written by the consent import."),
			enum("consent", consents...).private().about("A family's consent: listed only when every parent's is. Written by the consent import."),
			enum("posting", senders...).byDefault("members").about("Who may post to the group's email list."),
			enum("replying", senders...).byDefault("members").about("Who may reply to its email list's posts."),
			ref("unsubscribed", "GROUP").about("The group of those who unsubscribed from its email list: they stay members and get none of its mail. Made at the first unsubscribe, and managed by the group's managers."),
			enum("join",
				v("direct", "whoever may join adds themselves and their household"),
				v("others", "whoever may join adds themselves, their household and anyone else they see, eligible or not"),
				v("below", "join something under it, not here"),
				v("self", "whoever sees what it hides adds themselves alone, and leaves; nobody adds anyone else"),
				v("none", "full or closed; nothing more is taken")).about("Who may add themselves and others to it. Blank lets nobody join by themselves, nor leave."),
			enum("adding",
				v("anyone", "anyone may add, and it goes live"),
				v("approval", "anyone may add, and it waits as pending for an admin"),
				v("managers", "only its managers add")).about("Who may add groups under it."),
			ref("eligible", "GROUP").about("The group whose effective members may join; blank for anyone."),
			ref("notify", "GROUP").about("The group whose effective members hear of every sign-up and addition on it and on every group under it."),
			col("capacity", Int).about("How many places there are; blank for no limit."),
			col("minimum", Int).about("How many it needs to go ahead."),
			ref("waitlist", "GROUP").about("The group whose members wait for a place in it when it is full, in the order their membership was added; set means it takes a waitlist. It sits under the party, whose managers manage it. Wanting two places is two members, the person and a guest of theirs; giving a place removes the waitlist membership and makes them a member here."),
			ref("rsvp_yes", "GROUP").about("The group of those who said they are coming, each membership's added and added_by when and by whom; set, with rsvp_no, means it takes answers. It sits under the group it answers, whose managers manage it. Joining it takes a person out of rsvp_no and rsvp_maybe; in none is no answer."),
			ref("rsvp_no", "GROUP").about("The group of those who said they are not coming, each membership's added and added_by when and by whom. It sits under the group it answers, whose managers manage it. Joining it takes a person out of rsvp_yes and rsvp_maybe."),
			ref("rsvp_maybe", "GROUP").about("An event's group of those who said maybe, each membership's added and added_by when and by whom, made when its hosts turn on maybe. It sits under the event, whose managers manage it. Joining it takes a person out of rsvp_yes and rsvp_no."),
			col("maybe", Bool).about("An event's guests may answer Maybe; its hosts turn it on and off, and turning it on makes rsvp_maybe. Turned off, Maybe is no longer offered and the answers already given stay."),
			ref("chair_offers", "GROUP").about("The group of those offering to co-chair it; set means it takes offers, and its managers set and clear it. It sits under the group it serves, whose managers manage it, and only that group's members join it. Making someone a co-chair takes them out of it."),
			ref("leads", "GROUP").about("The group of those who lead it: its co-chairs, an event's leads. Grants nothing; whether a lead also manages is whether they are in its managed_by group. It sits under the group it serves, whose managers manage it and alone put people in it, and is seen, with who is in it, by whoever sees that group."),
			ref("audience", "GROUP").about("The group of those an event is for, its rules saying who: a classroom's households, a gradeband's parents, the staff. Blank is for everyone, as a party or activity is. It sits under the event it serves, whose managers manage it, and is seen, with who is in it, by everyone; who is for an event is never secret, and its own members are its guest list."),
			ref("hidden_for", "GROUP").about("The group of those who hid an event, party or activity from themselves, so their saved searches leave it out. Made with it and removed with it; unlike the other serving groups it sits under nothing, so the managers of what it hides do not manage it. Joined by each person for themselves alone (join self), and who is in it read by nobody but each member, for themselves, and super admins."),
			ref("guests_invited_by", "GROUP").about("On an activity, the group whose effective members may invite guests; blank for its hosts alone. Independent of volunteer joining, eligibility and capacity."),
			col("auto_invite", Bool).about("Whoever newly comes onto its guest list is sent the invitation as they come, rather than waiting for its managers to send it."),
			col("remind_days", Int).about("How many days before it starts everyone sent its invitation who has not answered gets a reminder, once; blank for none, or when remind_after_days says when instead."),
			col("remind_after_days", Int).about("How many days after someone's invitation went out they get a reminder if they have not answered, once; blank for none, or when remind_days says when instead."),
			col("resend_days", Int).about("How many days after someone's invitation went out it is sent to them again if they have neither opened nor answered it, once; blank for none."),
			col("invite_subject", Text).about("The subject of its invitation email, in the hosts' words; a resent invitation's is Reminder: and this. Blank for the standard subject."),
			col("invite_message", Text).about("The hosts' own words at the top of its invitation email, the resent one and the updated one. Blank for none."),
			enum("invite_picture",
				v("envelope", "its sealed envelope"),
				v("share", "its link preview picture")).about("The one picture a Gather invitation's email shows; blank shows its card: its card picture, else the card as its link preview draws it."),
			ref("theme", "THEME").about("An event's invitation design on Helios Gather, which draws it as an envelope that opens to the card; blank for an event Gather does not show. On a celebration, the theme Celebrate's pages are dressed in, in place of its invitation's; blank for its invitation's."),
			ref("envelope", "THEME").about("The theme whose envelope Helios Gather wraps an event's invitation in; blank for the envelope of its theme."),
			ref("seal", "THEME").about("The theme whose seal sticker closes an event's invitation envelope; blank for the seal of its envelope."),
			ref("liner", "THEME").about("The theme whose liner lines an event's invitation envelope inside its flap; blank for the liner of its envelope."),
			col("hosted_by", Text).about("Who an event's Gather card says hosts it, after Hosted by; blank for the names of its hosts."),
			ref("invitation", "GROUP").about("A celebration's invitation: the event whose design, words, pages and guest list Celebrate draws the celebration with, and whose guests from the directory its mail sends to Celebrate; blank for a celebration drawn from its own columns."),
			col("sales_closed", Bool).about("A celebration whose parties' tickets aren't on sale, or an event whose RSVP box offers nothing to buy, what is on sale still selling elsewhere: nobody buys a place at a party or joins its waitlist while its celebration has it set; or a ticket or add-on that is off sale, which only its event's hosts and whoever holds or was billed for it read. Blank, they are on sale."),
			col("design", Text).about("An event's own changes to its Gather theme, as JSON: any of card.background, card.ink, card.accent and page.backdrop as #rrggbb colors, fonts.display and fonts.body as stacks a theme already uses, and card.words false when its card picture already carries the words. Blank keeps the theme as it is."),
			ref("card_picture_original", "CONTENT").private().about("A picture for an event's Gather card, as uploaded, which can carry location tags."),
			ref("card_picture", "CONTENT").made().about("The picture that fills an event's Gather card: the original turned upright, its tags dropped, as a JPEG at most 2048 pixels on its long side, or, for an animated GIF, the GIF kept moving, as uploaded when its long side is already at most 1280 pixels and redrawn down to that when larger, with tags other than its loop block dropped. Made by the server; blanked when the original changes."),
			ref("backdrop_picture_original", "CONTENT").private().about("A picture for the page behind an event's Gather card, as uploaded, which can carry location tags."),
			ref("backdrop_picture", "CONTENT").made().about("The picture that fills the page behind an event's Gather card, made from its original as card_picture is."),
			col("album", URL).about("Where every photo of an event is: a shared album elsewhere, such as Google Photos, that its Photos page links to beside its highlights; blank for none."),
			col("priority", Bool).about("An activity the community most needs hands for, marked by an admin."),
			col("price", Money).about("A party's or ticket's price per place, or an item's, in dollars; with pricing suggested, the amount a buyer starts from, and blank for an item of any amount."),
			col("unit", Text).about("What a party's price is per, in words (person, adult, couple)."),
			enum("pricing",
				v("suggested", "the buyer pays what they choose, the price only suggesting it, nothing making a ticket free")).about("How a ticket's or item's price is paid; blank pays the price as it is."),
			enum("ages",
				v("adults", "held by anyone but a child: a student, or someone marked child"),
				v("kids", "held by a child, or by an outside guest not marked one, but by no other adult")).about("Who a ticket is for by age; blank for anyone."),
			col("per_person", Int).about("The most of an item one buyer takes, across their orders; blank for no limit."),
			col("parent_ticket_required", Bool).about("A student's party place needs a parent with one."),
			enum("parent_attendance",
				v("dropoff", "students are dropped off; parents don't stay"),
				v("welcome", "parents may stay or drop their students off"),
				v("required", "a parent stays with each student")).about("How parents take part in a party students come to; blank where students don't."),
			col("restriction", Text).about("Who else a party is for, in words, beyond adults and students: an age, a grade, a limit, like Ages 6-10. Shown as a chip on the party."),
			col("start", Moment).about("When it starts; set means it is on the calendar. A date alone runs whole days."),
			col("end", Moment).about("When it ends; for an all-day one, the last day it runs."),
			{Name: "all_day", Kind: Bool, Generated: true, Description: "It runs whole days, without times: start is a date alone. Blank with no start."},
			col("timing", Text).about("When it happens, in words, where start can't say it (All Year, September/October)."),
			col("location", Text).about("Where it happens: its address, or the whole place in words where there is no place."),
			col("place", Text).about("The name of the place it happens (Palo Alto Elks Lodge), shown over location's address; blank where location says it all."),
			ref("added_by", "PERSON").about("Who added it."),
			col("added", Date).about("When it was added."),
			enum("rsvp_style", v("party", "each attendee reserves a number of seats under their name")).about("How guests answer a public invitation. Blank is an answer for each named person."),
			col("donation_amounts", Text).about("Preset dollar amounts for a variable-price add-on, one per line."),
			generated("path").about("Its page's address within an app, /g/ and its slug, else its ID; each app draws its own view of the group there."),
			generated("href").about("The address of its main page: an event's on When or, for party-size RSVP, Gather; an activity's on Team, a party's on Celebrate, a family's, classroom's or grade's on Who?, any other group's on Loop when it has one there; blank on the rest."),
			generated("who_href").about("A family's, classroom's or grade's page on Who?; blank on any other group."),
			generated("loop_href").about("Its page on Loop, for a group, event, party or activity; blank on any other group."),
			generated("when_href").about("Its page on When, for an event, party or activity with a start; blank on any other group."),
			generated("team_href").about("An activity's page on Team; blank on any other group."),
			generated("celebrate_href").about("A party's page on Celebrate; blank on any other group."),
		},
	},
	{
		Name:        "GROUP_SOURCE",
		Sheet:       GroupsSheet,
		Description: "A place a calendar group comes from and what it says there: a Google Calendar event, or an entry of the school's year-calendar PDF. A group lives until its last source goes. Written only by the calendar import.",
		Columns: []Column{
			ident(GroupSourcePrefix),
			ref("group", "GROUP").required().about("The group it brings."),
			col("calendar_event", Text).about("The Google Calendar event's key: its UID, and for an instance of a repeating event its original start. Counseling calendar keys begin with its calendar ID and a slash."),
			ref("document", "DOCUMENT").about("The year-calendar PDF it was read from."),
			col("name", Text).about("The name as the source has it: the event's title, the PDF entry's words."),
			col("description", Text).about("The description as the source has it, as plain text."),
			col("start", Moment).about("The start as the source has it."),
			col("end", Moment).about("The end as the source has it."),
			col("location", Text).about("The location as the source has it."),
			enum("marker",
				v("first_day", "the school year's first day"),
				v("last_day", "the school year's last day")).about("A PDF entry that bounds the school year."),
			col("hash", Text).about("A hash of the input it was last classified or read with, so an unchanged entry is never sent to Claude again."),
			col("match", Text).about("A hash of a Google event and the dated activities and parties it was last matched against, so it is asked again only when it or they change."),
		},
	},
	{
		Name:        "MEMBER",
		Sheet:       GroupsSheet,
		Unique:      []string{"group", "person"},
		Description: "A person's place in one group. Who runs a group is GROUP.managed_by; who leads it is GROUP.leads; who said they are coming is GROUP.rsvp_yes and rsvp_no.",
		Columns: []Column{
			ident(MemberPrefix),
			ref("group", "GROUP").required().about("The group."),
			ref("person", "PERSON").required().about("The person."),
			enum("member",
				v("yes", "in the group by name: a ticket on a party, a sign-up on an activity, on the guest list of an event, a place on a party's waitlist, in it for any other kind"),
				v("cancelled", "gave up a place, kept for the books; on events and parties, off the guest list until restored"),
				v("excluded", "kept out even though a rule would put them in: someone a manager keeps off an email list, or someone taken off a group invite")).about("Whether they are in the group by name. Of these values only yes makes an effective member; an activity's invited=yes does too."),
			enum("invited",
				v("yes", "on an activity's guest list without a volunteer commitment"),
				v("excluded", "off an activity's guest list even when a rule includes them, unless they are signed up")).about("An activity's guest-list override, independent of member. Blank follows membership and rules; a volunteer remains on the list."),
			col("opened", Moment).about("When they first opened the invitation."),
			ref("guest_of", "PERSON").about("Who bought or brought them: the buyer of a ticket bought for someone else, the member who brought a guest, who put them on a waitlist."),
			col("note", Text).about("Their note on it."),
			ref("added_by", "PERSON").about("Who added them."),
			col("added", Moment).about("When they were added, to the second by the server's clock when a person adds them; blank on a row that only notes an opened invitation."),
			col("seats", Int).about("The number of seats reserved by this person in an event's Going group. A blank Going membership counts as one."),
		},
	},
	{
		Name:        "PAYMENT",
		Sheet:       GroupsSheet,
		Description: "One thing billed: a party ticket, or an item sold outside the app. Paid through a Stripe Checkout, or, for an older row, the Stripe invoice it shares with the rows naming the same stripe_invoice. Never names a membership, so it outlives a ticket removed or passed on; a free ticket has none.",
		Columns: []Column{
			ident(PaymentPrefix),
			ref("person", "PERSON").required().about("Who pays."),
			ref("for", "PERSON").about("Who holds the ticket; blank for an item sold outside the app."),
			ref("group", "GROUP").required().about("What it is for: the party, the event's ticket or item, or the celebration an item sold outside the app was sold at."),
			col("name", Text).about("The item, when it is not a party."),
			col("amount", Money).required().about("What it cost, in dollars."),
			col("added", Moment).required().about("When it was sold."),
			col("stripe_invoice", Text).about("The Stripe invoice that bills it (in_...), for a row invoiced by hand."),
			col("stripe_checkout", Text).about("The Stripe Checkout Session (cs_...) last opened to pay it, and once it is paid the one that paid it. Written by the server alone."),
			enum("status",
				v("requested", "invoiced by hand; payment has been asked for"),
				v("paid", "paid"),
				v("cancelled", "not owed after all")).about("Where it stands; blank while it is owed and not yet asked for."),
		},
	},
	{
		Name:        "RULE",
		Sheet:       GroupsSheet,
		Description: "A rule that takes people into a group's effective members, or keeps them out. It selects with every selector it fills in at once, then may replace the selection with their relatives and keep only those within another group.",
		Columns: []Column{
			ident(RulePrefix),
			ref("group", "GROUP").required().about("The group it adds to or takes from."),
			col("order", Order).required().about("Its place among the group's rules, in at most 50 characters."),
			col("exclude", Bool).about("Keeps whoever it selects out, rather than taking them in."),
			ref("target", "GROUP").about("Selects this group's effective members."),
			col("under", Bool).about("Also selects the effective members of every group under target, but for the groups that serve one (its managers, waitlist, answer, unsubscribed, co-chair offers, leads, audience and hidden groups); target may then be the rule's own group."),
			ref("person", "PERSON").about("Selects this person."),
			col("search", Text).about("Selects whoever's name or address holds these words. A guest matches only when target, person or within already names them."),
			col("property", Text).about("Selects by a PERSON column holding value; the column must be readable by everyone who sees the person. A guest matches only when target, person or within already names them."),
			col("value", Text).about("What property must hold."),
			enum("replace_with",
				v("parents", "for a student, everyone in their families who isn't a student"),
				v("children", "for someone who isn't a student, the students in their families"),
				v("household", "everyone in their families, and themselves")).about("Replaces the selection with their relatives."),
			ref("within", "GROUP").about("Keeps only those among this group's effective members."),
		},
	},
	{
		Name:        "QUESTION",
		Sheet:       GroupsSheet,
		Description: "A question an event's invitation asks its guests as they answer it, set by its hosts.",
		Columns: []Column{
			ident(QuestionPrefix),
			ref("group", "GROUP").required().about("The event that asks it."),
			col("order", Order).required().about("Its place among the event's questions."),
			col("text", Text).required().about("The question, as guests read it."),
			enum("kind",
				v("text", "answered in words"),
				v("choice", "answered with one of its choices"),
				v("choices", "answered with any of its choices"),
				v("number", "answered with a whole number"),
				v("yes_no", "answered yes or no")).required().about("How it is answered."),
			col("choices", Text).about("What a choice or choices question offers, one to a line."),
			enum("asked",
				v("everyone", "of each guest"),
				v("adults", "of each guest who is not a child: not a student, and not an outside guest marked as a child"),
				v("kids", "of each guest who is a child: a student, or an outside guest marked as a child"),
				v("household", "once of each family on the guest list, answered for all of them")).required().about("Whom it is asked of."),
			col("required", Bool).about("An answer must be given to it."),
			col("going_only", Bool).about("Asked only of those who say yes."),
		},
	},
	{
		Name:        "ANSWER",
		Sheet:       GroupsSheet,
		Unique:      []string{"question", "person", "family"},
		Description: "One guest's, or one family's, answer to an invitation's question. Read by the event's hosts and by the household it is for.",
		Columns: []Column{
			ident(AnswerPrefix),
			ref("question", "QUESTION").required().about("The question it answers."),
			ref("person", "PERSON").about("The guest it is for, on a question asked of each guest; blank on one asked of each family."),
			ref("family", "GROUP").about("The family it is for, on a question asked once of each family; blank on one asked of each guest."),
			col("value", Text).about("The answer: the words, the number, yes or no, or the choices given, one to a line."),
			col("added", Moment).about("When it was given or last changed."),
			ref("added_by", "PERSON").about("Who gave it."),
		},
	},
	{
		Name:        "INVITE_PAGE",
		Sheet:       GroupsSheet,
		Description: "A page an event's hosts add to its invitation beside the card - a schedule, what to bring, directions - shown to everyone who sees the event.",
		Columns: []Column{
			ident(InvitePagePrefix),
			ref("group", "GROUP").required().about("The event it belongs to."),
			col("order", Order).required().about("Its place among the event's pages."),
			col("title", Text).required().about("Its name in the invitation's sidebar and at its head."),
			col("body", Text).about("What it says, in markdown."),
			col("background", Text).about("The page's own background color, as #rrggbb; blank for the card's."),
			ref("picture_original", "CONTENT").private().about("A picture for the page's background, as uploaded, which can carry location tags."),
			ref("picture", "CONTENT").made().about("The picture that fills the page's background, made from its original as GROUP.card_picture is; blank for the card's."),
		},
	},
	{
		Name:        "CELEBRATION_PAGE",
		Sheet:       GroupsSheet,
		Unique:      []string{"group", "slug"},
		Description: "A page a celebration's admins add to Celebrate at an address they choose - sponsors, a schedule, a FAQ - shown under that celebration alone. Whoever runs the celebration sees every page; who else reads it is its audience. A row whose slug starts with an underscore instead sets a row of the menu or a button under it.",
		Columns: []Column{
			ident(CelebrationPagePrefix),
			ref("group", "GROUP").required().about("The celebration it belongs to."),
			col("slug", Text).required().about("Its address under the celebration: /{slug} while the celebration is the latest, and /celebrations/{code}/{slug} always. Lowercase letters, digits and single hyphens, never one of Celebrate's own addresses; or what the row sets: a menu row (_invitation, _photos, _guests, _manage, _questions, _notes, _money, or _invite- and an invitation page's ID), or a button under the menu (_donate, or _button- and a made-up suffix for an added one)."),
			col("title", Text).required().about("Its name in the rail and at its head; on a menu or button row, its name, or the slug again for the standard one."),
			col("body", Text).about("What it says, in markdown; on an added button's row, where it goes."),
			col("order", Text).required().about("Its place among the celebration's pages, an order key as rows sort by it; a leading hyphen keeps that place and leaves the row out of the sidebar."),
			enum("audience",
				v("helios", "anyone signed in who sees the celebration"),
				v("invited", "the households on the guest list of the celebration's invitation"),
				v("private", "nobody besides, and it is in nobody's menu")).about("Who reads it besides whoever runs the celebration; blank is everyone who sees the celebration, signed out too when it is public."),
		},
	},
	{
		Name:        "COMMENT",
		Sheet:       GroupsSheet,
		Description: "A guest's note to an event's hosts, or a host's reply to one. Read by the hosts, and by the household of the guest whose note it is or answers; guests never see each other's.",
		Columns: []Column{
			ident(CommentPrefix),
			ref("group", "GROUP").required().about("The event it is about."),
			ref("person", "PERSON").required().about("Who wrote it."),
			ref("reply_to", "COMMENT").about("The guest's note a host's reply answers; blank on a guest's note."),
			col("text", Text).required().about("What they wrote."),
			col("added", Moment).required().about("When they wrote it."),
		},
	},
	{
		Name:        "DOCUMENT",
		Sheet:       DocumentsSheet,
		Description: "A place some content appears: a node in a tree. A root is a whole thing the community received or published and has a kind; everything else hangs under one through parent and has a relation to it.",
		Columns: []Column{
			ident(DocumentPrefix),
			ref("parent", "DOCUMENT").about("The document it hangs under."),
			ref("superseded_by", "DOCUMENT").retainOnHide().about("The document that replaces this whole document. Earlier versions point directly to the latest replacement; blank when none is declared. A kept version of a wiki page names the page."),
			enum("kind",
				v("mail", "an email the community received, its content the raw message; a Loop post's also names its MESSAGE"),
				v("calendar", "a version of the school's year-calendar PDF, which the calendar import reads"),
				v("file", "a file the school or HCA shared, such as a slide deck, its content the file as it was fetched"),
				v("wiki", "a page of Helios Wiki, its content the page's Markdown; one with superseded_by is a version of that page the server kept, its author who saved it and published when")).about("What a root is: mail, the year calendar, a shared file or a wiki page; where it came from is its url, author and the groups it was sent to."),
			enum("relation",
				v("part", "a MIME part of its parent message"),
				v("linked", "something its parent links to, fetched as content of its own"),
				v("image", "an image its parent shows, fetched as content of its own"),
				v("extract", "text read out of its parent's content, as Markdown"),
				v("page", "an image of one page of its parent PDF, drawn and uploaded by a client; first_page and last_page name that page"),
				v("pages", "a run of its parent PDF's pages, split off to be read on its own; first_page and last_page say which"),
				v("side", "a card beside its parent wiki page: its name the card's title, its content the card's Markdown")).about("What a non-root is to its parent."),
			col("order", Order).about("Its place among its parent's documents; on a kept version of a wiki page, its place among the page's versions, oldest first."),
			col("name", Text).about("Its title."),
			col("first_page", Int).about("For a rendered page or split of a PDF, the first of its parent's pages it holds, 1 for the parent's first."),
			col("last_page", Int).about("For a rendered page or split of a PDF, the last of its parent's pages it holds."),
			col("published", Moment).about("When it was sent, published or posted, to the second."),
			ref("author", "PERSON").about("Who wrote or sent it."),
			col("url", URL).about("Where it lives on the web; on a kept version of a wiki page, the page's address when it was saved."),
			enum("fetch",
				v("gone", "the address answered that it is not there, so it is never asked again"),
				v("sign_in", "the address wants someone signed in, so it waits for a fetch run with their credentials"),
				v("refused", "what the address answered is not kept: the wrong type, too large, a tracking pixel, or a page with nothing on it or saying its sign-up is gone"),
				v("skipped", "Claude judged the link not worth fetching")).about("Why a linked document with no content stopped being fetched, or was never fetched; blank while it is still to fetch."),
			enum("link",
				v("form", "a form to fill in"),
				v("signup", "a sign-up, RSVP, volunteer or ticket page"),
				v("social", "a social media profile or post"),
				v("homepage", "a site's front page, saying nothing about this email"),
				v("per_recipient", "a link made for the one person it was sent to: an account, a preference or an RSVP token"),
				v("tracking", "a mailer's tracking or unsubscribe link"),
				v("media", "a video, a map, an app store page or a photo gallery"),
				v("other", "anything else not worth fetching")).about("For a link Claude judged not worth fetching, what it judged the link to be."),
			col("filename", Text).about("The file name it came with."),
			col("content_id", Text).about("A mail part's Content-ID, which its parent's HTML refers to."),
			ref("content", "CONTENT").about("Its bytes."),
			ref("thumbnail", "CONTENT").made().about("A small JPEG of its content, when that can be drawn: an image scaled down, or a page's og:image. Made by the server."),
			col("page_count", Int).made().about("The number of pages in its PDF, reported by the client uploading page images."),
			col("rendered", Moment).made().about("When the client finished uploading an image of every PDF page; blank while that work is incomplete."),
			col("thumbnailed", Moment).made().about("When the server finished making its thumbnail, or found nothing to draw; blank while that work is still to do."),
			ref("message", "MESSAGE").made().about("The mail it was filed from."),
			col("summary", Text).made().about("For mail, one sentence on what it is about, as Heliosian's Inbox shows it under the subject."),
			col("key_points", Text).made().about("For mail, its key points, one a line, as Heliosian's Inbox shows them."),
			col("repeats", Text).made().about("For mail, each key point that repeats an earlier email's to-do, a line each: the point's number, a colon and the TODO's ID."),
			col("classified", Text).made().about("For mail, the revision of the classifier that filed it under its sent_to groups, or that found it came through a list; classified again when the classifier's revision moves past it."),
			col("digest", Text).made().about("For mail, the revision of the digest that wrote its summary, key points and to-dos; read again when the digest's revision moves past it."),
			col("extracted", Moment).made().about("When the server finished making the nodes read out of its content; blank while that work is still to do."),
			col("slug", Text).about("For a wiki page, its own part of its address in place of the one its title gives, after its parents' parts: lowercase letters, digits and single hyphens, at most 40, never shaped like an id, no two pages under the same parent the same."),
			col("hidden", Bool).about("For a wiki page, kept out of the wiki's lists of pages for all but its author and the wiki's admins; its link still opens it."),
			{Name: "source", Kind: Ref, Target: "DOCUMENT", Generated: true, Description: "On an extract or a split of a PDF, the document its text was read from: the nearest document above it that is not a split - an attachment, an image, a linked page, an email's body or a shared file. Blank on anything else."},
			{Name: "terminal", Kind: Ref, Target: "DOCUMENT", Generated: true, Description: "The nearest document above it with a kind - the email, shared file, year calendar or wiki page it is part of. Blank on a document with a kind."},
			generated("path").about("A wiki page's address within Helios Wiki, /p/ and its parents' parts and its own; blank on anything else."),
			generated("href").about("The address to open it at: a wiki page's on Helios Wiki, anything else's url.")},
		Generate:      documentGenerated,
		GeneratedFrom: []string{"parent", "superseded_by"},
	},
	{
		Name:        "CONTENT",
		Sheet:       DocumentsSheet,
		Unique:      []string{"hash", "mime"},
		Description: "Bytes of one type, once each: every byte the server keeps - a document, mail, a picture, a recording, a screenshot. The same bytes of the same type arriving twice are one row, and the same bytes are one object in the media bucket whatever their type. Deleted once nothing references it.",
		Columns: []Column{
			ident(ContentPrefix),
			col("hash", Text).required().about("The SHA-256 of the bytes."),
			col("blob", Blob).required().about("The object holding them, content/ and the hash."),
			col("mime", Text).required().about("Their type: read from the bytes, or text/markdown for a reading made of something else; never a file name."),
			col("size", Int).required().about("Their length in bytes."),
		},
	},
	{
		Name:        "STOCK",
		Sheet:       DocumentsSheet,
		Unique:      []string{"source", "source_id"},
		Description: "A picture a stock library answered an image search with: where it is and the preview and picture kept of it. Written only by the server.",
		Columns: []Column{
			ident(StockPrefix),
			col("source", Text).required().about("The library: Unsplash, Pexels or Pixabay."),
			col("source_id", Text).required().about("The library's own ID for it."),
			col("preview_url", URL).required().about("The library's address of its small copy."),
			col("url", URL).required().about("The library's address of the picture."),
			col("download", URL).about("The address the library asks to be told of when the picture is used."),
			col("context", URL).about("Its page on the library's site."),
			ref("preview", "CONTENT").about("The small copy, kept once fetched."),
			ref("picture", "CONTENT").about("The picture, kept once someone picked it."),
		},
	},
	{
		Name:        "DOCUMENT_GROUP",
		Sheet:       DocumentsSheet,
		Unique:      []string{"document", "group", "relation"},
		Description: "A document's tie to a group. A document with no sent_to and no for is for everyone.",
		Columns: []Column{
			ident(DocumentGroupPrefix),
			ref("document", "DOCUMENT").required().about("The document."),
			ref("group", "GROUP").required().about("The group."),
			enum("relation",
				v("sent_to", "mailed to the group"),
				v("for", "meant for the group's people"),
				v("attached", "attached to the group, as its file")).required().about("How the document concerns the group."),
		},
	},
	{
		Name:        "TODO",
		Sheet:       DocumentsSheet,
		Description: "Something an email asks its readers to do, as the digest reads it out of the email.",
		Columns: []Column{
			ident(ToDoPrefix),
			ref("document", "DOCUMENT").required().about("The email that asks it."),
			col("point", Int).about("The number of the email's key point that says the same thing, 1 for the first; blank when none does."),
			col("title", Text).required().about("The action, starting with a verb."),
			col("summary", Text).about("Five to ten words on what it is for."),
			col("details", Text).about("A sentence or two with what a reader needs to do it."),
			col("link", URL).about("The address the email gives for doing it."),
			col("due", Date).about("The day it has to be done by."),
			col("order", Order).about("Its place among the email's to-dos."),
		},
	},
	{
		Name:        "REPORT",
		Sheet:       DocumentsSheet,
		Description: "A bug or idea someone sent with Report a problem or idea, and its triage.",
		Columns: []Column{
			ident(ReportPrefix),
			enum("app", apps...).about("The app it was sent from."),
			enum("kind",
				v("bug", "something broken"),
				v("idea", "something wanted")).about("What it is."),
			col("summary", Text).about("Its one line."),
			col("details", Text).about("What its sender wrote."),
			col("url", Text).about("The page it was sent from."),
			col("page", Text).about("That page's title."),
			col("browser", Text).about("The browser it was sent from, as its user agent names it."),
			col("viewport", Text).about("The size of the browser's window, in CSS pixels."),
			col("screen", Text).about("The size of the screen, in CSS pixels, and its pixel ratio."),
			col("language", Text).about("The browser's language."),
			col("time_zone", Text).about("The browser's time zone."),
			col("errors", Text).about("The page's recent errors."),
			ref("screenshot", "CONTENT").about("A picture of the page."),
			enum("status",
				v("new", "not yet looked at"),
				v("filed", "made into a GitHub issue"),
				v("dismissed", "looked at and let go")).required().about("Where its triage stands."),
			col("issue", Text).about("The GitHub issue it became."),
			col("handled", Moment).about("When it was triaged."),
			ref("handled_by", "PERSON").about("Who triaged it."),
			ref("added_by", "PERSON").required().about("Who sent it."),
			col("added", Moment).about("When it came in."),
		},
	},
	{
		Name:        "MESSAGE",
		Sheet:       MailSheet,
		Description: "An email in or out: the send queue and the record at once. Kept forever, so the people and groups it names are deactivated or closed, never deleted.",
		Columns: []Column{
			ident(MessagePrefix),
			enum("direction",
				v("in", "received"),
				v("out", "sent, or to be sent")).required().about("Whether it came in or goes out."),
			enum("kind",
				v("post", "a Loop post: the one received, and its fan-out to the list"),
				v("invitation", "an invitation to an event"),
				v("skip", "records invitees not mailed"),
				v("update", "an event's changed details or its cancellation"),
				v("reminder", "a reminder: from a host, or, with no from_person, the one its remind_days sends"),
				v("resend", "an invitation sent again to someone who has not opened it, as its resend_days says"),
				v("thanks", "a host's thank-you note to the guests, once the event has begun"),
				v("calendar", "a calendar invite: to someone going or signed up, or to a birthday's assignee for the day to ask"),
				v("notice", "a notice about a place in a group: to whoever joined, left or now leads it, its managers, or those its notify groups name"),
				v("reply", "a reply to an invitation"),
				v("forward", "school mail forwarded in")).required().about("What it is."),
			ref("group", "GROUP").about("The group it is for or from."),
			ref("about", "").about("The row it concerns when its group isn't enough, in any table."),
			ref("parent", "MESSAGE").about("The message it came from: a list post's fan-out, a reply, a cancellation."),
			ref("from_person", "PERSON").about("Who it is from."),
			col("from_address", Email).about("The address it came from."),
			col("subject", Text).about("Its subject."),
			col("header_id", Text).about("Its Message-ID header."),
			ref("content", "CONTENT").about("Its raw mail."),
			col("created", Moment).required().about("When it was received or written."),
			enum("state",
				v("received", "taken in and not yet sent on"),
				v("sent", "sent on to the list"),
				v("dropped", "kept from the list: an auto-reply, mail that fails its checks, a sender the list doesn't take"),
				v("failed", "not sent on because something went wrong")).about("Where a received Loop post stands."),
			col("detail", Text).about("Why a Loop post was dropped or failed; what became of each copy is on its RECIPIENT."),
		},
	},
	{
		Name:        "RECIPIENT",
		Sheet:       MailSheet,
		Unique:      []string{"token"},
		Description: "One copy of an outbound message to one person: queued with only created, then sent, then delivered or failed.",
		Columns: []Column{
			ident(RecipientPrefix),
			ref("message", "MESSAGE").required().about("The message."),
			ref("person", "PERSON").required().about("Who it goes to."),
			token("token", MailTokenPrefix).about("The one secret every link and reply address in this copy carries. Minted by the server."),
			col("provider_id", Text).about("The mail provider's ID for the copy."),
			col("created", Moment).required().about("When it was queued."),
			col("sent", Moment).about("When it was handed to the provider."),
			col("delivered", Moment).about("When the provider delivered it."),
			col("failed", Moment).about("When the provider gave up on it."),
			col("detail", Text).about("Why it failed."),
		},
	},
	{
		Name:        "EFFECTIVE_MEMBER",
		Generated:   true,
		Description: "Who is in a group, and why: its member=yes rows, an activity's invited=yes rows, plus everyone its rules take in, less its exclude rules, everyone with member=excluded, cancelled event or party memberships, an activity's invited=excluded rows whose member is not yes, and everyone deactivated.",
		Columns: []Column{
			ident(EffectiveMemberPrefix),
			ref("group", "GROUP").about("The group."),
			ref("person", "PERSON").about("The person."),
			col("reasons", Text).about("Why they are in: member, invited, or rule and the rule's order."),
		},
	},
	{
		Name:        "BIRTHDAY",
		Generated:   true,
		Description: "A staff member's birthday in one school year of Staff Birthdays: one for each person with a birthday and each school year that has newsletter issues, with the issue that announces it and the days it is to be asked for and given by. A school year runs from the birthday Year Start setting to the next; the issue is the last one before the birthday that year, else the year's first.",
		Columns: []Column{
			ident(BirthdayPrefix),
			ref("person", "PERSON").about("Whose birthday it is."),
			col("year", Int).about("The school year, by the calendar year it starts in."),
			col("day", Date).about("The birthday's date in that school year."),
			ref("newsletter", "GROUP").about("The newsletter issue that announces it."),
			col("ask_by", Date).about("The day to ask the staff member for a charity: the issue's day less the Request Lead Days setting."),
			col("due_by", Date).about("The day the charity is due: the issue's day less the Due By Lead Days setting."),
			ref("record", "BIRTHDAY_YEAR").about("The team's record of it that year, blank until someone writes one."),
		},
	},
	{
		Name:        "SEARCH",
		Generated:   true,
		Description: "A group's, person's or document extract's search entry: the input built from what every reader of it may read, and what Claude and Vertex made of it, kept in the media bucket under its object. Read from the searcher's index as it stands, so an entry made since the last commit shows at once.",
		Columns: []Column{
			ident(SearchPrefix),
			ref("target", "").about("The group, person or document extract it is the entry of."),
			ref("source", "DOCUMENT").about("For an extract, the document its text was read from, as DOCUMENT.source has it."),
			ref("terminal", "DOCUMENT").about("For an extract, the email, shared file, year calendar or wiki page it is part of, as DOCUMENT.terminal has it."),
			col("input", Text).about("The search input, built from the row."),
			col("summary", Text).about("Claude's summary of it, shown under its name in search results; blank until made."),
			col("chunks", Int).about("How many pieces the input was cut into, each embedded by Vertex; blank until made."),
			col("object", Text).about("Where the entry is kept in the media bucket: search/ and the input's SHA-256."),
			col("made", Bool).about("Whether the entry is in the bucket; no until the makers have made it."),
			col("failures", Int).about("How many attempts to make it failed; an entry with no summary is tried again until it has three, and deleting it starts it over."),
		},
	},
	{
		Name:        "SETTING",
		Sheet:       ConfigSheet,
		Unique:      []string{"app", "key"},
		Description: "A setting of one app, or of the whole site, by key.",
		Columns: []Column{
			ident(SettingPrefix),
			enum("app", append([]Value{v("platform", "the whole site")}, apps...)...).required().about("The app it belongs to."),
			col("key", Text).required().about("Which setting, as the app names it."),
			col("value", Text).about("Its value, as the app reads it."),
		},
	},
	{
		Name:        "CHARITY",
		Sheet:       ConfigSheet,
		Description: "A charity Staff Birthdays can give to.",
		Columns: []Column{
			ident(CharityPrefix),
			col("name", Text).required().about("Its name."),
			col("description", Text).about("The newsletter's one sentence about it."),
			col("url", URL).about("The page where a donation is made."),
			col("ein", Text).about("Its US employer identification number, which shows it is a registered nonprofit."),
			col("allowed", Bool).about("It may still be chosen."),
			col("not_allowed_reason", Text).about("Why it may no longer be chosen."),
			col("added", Moment).about("When it was added."),
		},
	},
	{
		Name:        "APP",
		Sheet:       ConfigSheet,
		Unique:      []string{"key"},
		Description: "A community app: what it is called, who sees it in the app switch and on the front page, and who its admins are.",
		Columns: []Column{
			ident(AppPrefix),
			enum("key", apps...).required().about("Which app."),
			col("name", Text).required().about("What the switch and the front page call it."),
			col("subtitle", Text).about("The line under its name."),
			ref("admins", "GROUP").about("Its admins group; the super admins are admins of every app."),
			ref("visible_to", "GROUP").required().about("The group whose effective members see it; everyone for all."),
			col("order", Order).about("Its place in the switch and on the front page."),
		},
	},
	{
		Name:        "WIDGET",
		Sheet:       ConfigSheet,
		Unique:      []string{"key", "group"},
		Description: "A widget on the Heliosian front page: its place and who sees it. A section of links is a widget naming the group its links sit under.",
		Columns: []Column{
			ident(WidgetPrefix),
			enum("key",
				v("when", "Upcoming: the viewer's coming events"),
				v("team", "Team: activities wanting volunteers"),
				v("celebrate", "Celebrate: parties"),
				v("school", "Inbox: school mail"),
				v("birthday", "Birthdays: the staff birthdays in the next two newsletters"),
				v("todo", "Reminders: the to-dos the viewer's mail asks of them"),
				v("apps", "Apps: the community apps the viewer sees"),
				v("links", "A section of links: the groups with a url under its group")).required().about("Which widget."),
			ref("group", "GROUP").about("For a section of links, the group its links sit under by parent."),
			col("name", Text).about("For a section, its heading."),
			col("icon", Text).about("For a section, the mark beside its heading: icon:<name>, or an emoji."),
			enum("style",
				v("grid", "an icon grid"),
				v("list", "a compact list")).about("For a section, how its links or apps are laid out."),
			col("descriptions", Bool).about("For a section, whether each link's description or app's subtitle shows under its name."),
			col("sidebar", Bool).about("Its first few items also show in the page's rail."),
			ref("visible_to", "GROUP").required().about("The group whose effective members see it; everyone for all."),
			col("order", Order).about("Its place on the page."),
		},
	},
	{
		Name:        "GEOCODE",
		Sheet:       ConfigSheet,
		Unique:      []string{"address"},
		AppendOnly:  true,
		Description: "Where an address is on the map, kept so each address is looked up once.",
		Columns: []Column{
			ident(GeocodePrefix),
			col("address", Text).required().about("The address as written."),
			col("lat", Float).about("Its latitude."),
			col("lng", Float).about("Its longitude."),
		},
	},
	{
		Name:        "ALIAS",
		Sheet:       ConfigSheet,
		Unique:      []string{"alias"},
		Description: "Another name for a row: an old ID from the old sites, a friendly address, or a list's extra email address.",
		Columns: []Column{
			ident(AliasPrefix),
			col("alias", Text).required().about("The other name."),
			ref("target", "").required().about("The row it names, in any table."),
			col("hidden", Bool).about("A past ID or slug, kept so an old link still finds the row: left out of every list of the row's aliases."),
		},
	},
	{
		Name:        "REDIRECT",
		Sheet:       ConfigSheet,
		Unique:      []string{"app", "old"},
		Description: "An old path in an app and where it goes now.",
		Columns: []Column{
			ident(RedirectPrefix),
			enum("app", apps...).required().about("The app."),
			col("old", Text).required().about("The old path."),
			col("new", Text).required().about("Where it goes."),
			col("added", Date).about("When it was added."),
		},
	},
	{
		Name:        "INVITE_SERVICE",
		Sheet:       ConfigSheet,
		Unique:      []string{"name"},
		Description: "An invitation service the Invite List Builder exports to (Greenvelope, Evite, ...).",
		Columns: []Column{
			ident(InviteServicePrefix),
			col("name", Text).required().about("What the page calls it."),
			col("description", Text).about("What the page says about it."),
			col("header_row", Bool).about("Its export starts with a row of headings."),
			col("grouped", Bool).about("It can take a family as one invite."),
		},
	},
	{
		Name:        "INVITE_TEMPLATE",
		Sheet:       ConfigSheet,
		Description: "One column of an invitation service's export.",
		Columns: []Column{
			ident(InviteTemplatePrefix),
			ref("service", "INVITE_SERVICE").required().about("The service."),
			col("order", Order).required().about("Its place among the service's columns."),
			col("column", Text).about("The heading the export writes."),
			col("template", Text).about("What each row holds, as {{ parameter }} tokens filled in per family or person."),
		},
	},
	{
		Name:        "GREETING",
		Sheet:       ConfigSheet,
		Description: "A way the Invite List Builder can address a family or person: the site's own, or one someone added for themselves.",
		Columns: []Column{
			ident(GreetingPrefix),
			col("name", Text).required().about("What the page calls it."),
			col("format", Text).about("The greeting, as a sample the page fills in with real names."),
			col("grouped", Bool).about("It can address a family as one."),
			col("individual", Bool).about("It can address one person."),
			ref("added_by", "PERSON").about("Who added it; blank for the site's own."),
		},
	},
	{
		Name:        "THEME",
		Sheet:       ConfigSheet,
		Unique:      []string{"key", "added_by"},
		Description: "A design Helios Gather draws invitations in: the site's own, which every host picks from, or one a host uploaded, which only their own invitations use.",
		Columns: []Column{
			ident(ThemePrefix),
			col("key", Text).required().about("A short name for it, lower-case letters, digits and dashes, unique among one uploader's themes: their upload with the same key replaces it. The site's own plain theme is Create Your Own."),
			col("name", Text).required().about("What the Theme picker calls it."),
			col("blurb", Text).about("The line under its name in the picker."),
			col("design", Text).required().about("The design as JSON, in the shape docs/gather/themes.md describes: only where it differs from the standard every theme builds on. Pictures are named by their THEME_PICTURE name."),
			ref("added_by", "PERSON").about("Who uploaded it; blank for the site's own."),
		},
	},
	{
		Name:        "THEME_PICTURE",
		Sheet:       ConfigSheet,
		Unique:      []string{"theme", "name"},
		Description: "A picture a theme's design names: its card art, a backdrop, a liner.",
		Columns: []Column{
			ident(ThemePicturePrefix),
			ref("theme", "THEME").required().about("The theme it belongs to."),
			col("name", Text).required().about("The file name the design names it by, as uploaded."),
			ref("original", "CONTENT").private().about("The picture as uploaded, which can carry location tags."),
			ref("picture", "CONTENT").made().about("The picture as drawn: the original turned upright, its tags dropped, as a JPEG at most 2048 pixels on its long side, or an animated GIF kept moving as GROUP.card_picture is. Made by the server; blanked when the original changes."),
		},
	},
}

var byName = func() map[string]*Table {
	if err := checkDescribed(Tables); err != nil {
		panic("db: schema: " + err.Error())
	}
	out := map[string]*Table{}
	for i := range Tables {
		out[Tables[i].Name] = &Tables[i]
	}
	return out
}()

func checkDescribed(tables []Table) error {
	for _, t := range tables {
		if strings.TrimSpace(t.Description) == "" {
			return fmt.Errorf("%s has no description", t.Name)
		}
		for _, c := range t.Columns {
			if strings.TrimSpace(c.Description) == "" {
				return fmt.Errorf("%s.%s has no description", t.Name, c.Name)
			}
			seen := map[string]bool{}
			for _, value := range c.Values {
				if seen[strings.ToLower(value.Name)] {
					return fmt.Errorf("%s.%s lists %s twice", t.Name, c.Name, value.Name)
				}
				seen[strings.ToLower(value.Name)] = true
				if strings.TrimSpace(value.Description) == "" {
					return fmt.Errorf("%s.%s value %s has no description", t.Name, c.Name, value.Name)
				}
			}
		}
	}
	return nil
}

var prefixTable = func() map[string]string {
	out := map[string]string{}
	for _, t := range Tables {
		if c, ok := t.Column("id"); ok && c.Kind == ID {
			out[c.Prefix] = t.Name
		}
	}
	return out
}()

func Lookup(name string) (*Table, bool) {
	t, ok := byName[name]
	return t, ok
}

func TableOf(s string) (string, bool) {
	prefix, ok := ParseID(s)
	if !ok {
		return "", false
	}
	table, ok := prefixTable[prefix]
	return table, ok
}

func (t Table) Column(name string) (Column, bool) {
	for _, c := range t.Columns {
		if c.Name == name {
			return c, true
		}
	}
	return Column{}, false
}

func (t Table) Stored() []string {
	out := []string{}
	for _, c := range t.Columns {
		if !c.Generated {
			out = append(out, c.Name)
		}
	}
	return out
}
