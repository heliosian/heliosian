package describe

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"heliosian/internal/claude"
	"heliosian/internal/ratelimit"
)

const maxPrompt = 4 << 10

var ErrTooLong = errors.New("that's more than Claude needs to go on; shorten it")

const system = `You look up charities for a school community newsletter that announces staff birthday donations, and return two things: where to donate, and a one-sentence description.

Find the charity's own website (search the web by its name; when a donation link is given, start there) and fetch it. Return the URL of the page where a donation is made - the site's donate page, or the giving-platform page the site itself links to, or the homepage when neither can be found - as a URL you actually saw, never one you made up. Then write exactly one sentence that starts with the charity's name and says plainly what it does and for whom, in the same register as these:

- Second Harvest of Silicon Valley provides free nutritious groceries and fresh meals to families, seniors, and individuals experiencing food insecurity in Santa Clara and San Mateo counties.
- The Reeve Foundation helps individuals and families impacted by paralysis by funding innovative spinal cord injury research and improving their quality of life through grants, information, and advocacy.
- Camp Natoma provides immersive outdoor summer camp experiences that help youth connect with nature, build resilience, and develop life skills.

Say only what the site supports. No superlatives, no marketing language, no mention of donating or of the newsletter. If you cannot find the organization, return "Unknown" as the sentence and an empty donation link rather than guessing.`

var schema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"sentence":     map[string]any{"type": "string", "description": "the one sentence, or Unknown"},
		"donationLink": map[string]any{"type": "string", "description": "the URL where a donation is made, or empty"},
	},
	"required":             []string{"sentence", "donationLink"},
	"additionalProperties": false,
}

type Describer struct {
	client anthropic.Client
	limit  *ratelimit.Limiter
}

func New(key string, limit *ratelimit.Limiter) *Describer {
	return &Describer{client: anthropic.NewClient(option.WithAPIKey(key)), limit: limit}
}

type Info struct {
	DonationLink string `json:"donationLink"`
	Sentence     string `json:"sentence"`
}

func (d *Describer) Charity(ctx context.Context, actor, name, link string) (Info, error) {
	if !d.limit.Allow(actor, time.Now()) {
		return Info{}, claude.ErrTooMany
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	prompt := "Charity: " + strings.TrimSpace(name)
	if link = strings.TrimSpace(link); link != "" {
		prompt += "\nDonation link given: " + link
	}
	if len(prompt) > maxPrompt {
		return Info{}, ErrTooLong
	}
	fetch := anthropic.WebFetchTool20260209Param{MaxUses: anthropic.Int(4)}
	var out Info
	if _, err := claude.JSON(ctx, d.client, anthropic.MessageNewParams{
		Model:     claude.DescribeModel,
		MaxTokens: 16000,
		System:    []anthropic.TextBlockParam{{Text: system, CacheControl: anthropic.NewCacheControlEphemeralParam()}},
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(prompt))},
		Tools: []anthropic.ToolUnionParam{
			{OfWebFetchTool20260209: &fetch},
			{OfWebSearchTool20260209: &anthropic.WebSearchTool20260209Param{MaxUses: anthropic.Int(3)}},
		},
		OutputConfig: anthropic.OutputConfigParam{Effort: claude.DescribeEffort, Format: anthropic.JSONOutputFormatParam{Schema: schema}},
	}, &out); err != nil {
		return Info{}, err
	}
	slog.InfoContext(ctx, "described charity", "name", name)
	out.Sentence, out.DonationLink = strings.TrimSpace(out.Sentence), strings.TrimSpace(out.DonationLink)
	if strings.EqualFold(out.Sentence, "unknown") {
		out.Sentence = ""
	}
	if !strings.HasPrefix(out.DonationLink, "http://") && !strings.HasPrefix(out.DonationLink, "https://") {
		out.DonationLink = ""
	}
	if out.DonationLink == "" {
		out.DonationLink = link
	}
	return out, nil
}

type GroupFacts struct {
	Title      string
	Rules      []string
	Members    int
	Roles      map[string]int
	Grades     map[string]int
	Classrooms map[string]int
}

const groupSystem = `You write the one- or two-sentence description of an email list for a school community's directory of email lists, from the email list's title, the rules that choose its members, and a tally of who the rules pick out today.

Say plainly who the email list reaches and what it is for, as a parent glancing at the list would want to know, in the register of these:

- Parents of every student in Grade 5 through Grade 8.
- The kindergarten class and their families.
- The players on the coastside soccer team and their parents.
- Everyone who volunteered for International Night, with the parents of the students among them.

Draw on the rules first, and on the tally to say who that comes to - a grade, a classroom, a role. Name nobody. No superlatives, no marketing language, no mention of email or of the rules themselves. One sentence, two at most; return the description alone.`

var groupSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"description": map[string]any{"type": "string", "description": "the description, one or two sentences"},
	},
	"required":             []string{"description"},
	"additionalProperties": false,
}

func (d *Describer) Group(ctx context.Context, actor string, facts GroupFacts) (string, error) {
	if !d.limit.Allow(actor, time.Now()) {
		return "", claude.ErrTooMany
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	prompt := &strings.Builder{}
	fmt.Fprintf(prompt, "Title: %s\n", strings.TrimSpace(facts.Title))
	fmt.Fprintf(prompt, "Rules:\n")
	for _, r := range facts.Rules {
		fmt.Fprintf(prompt, "- %s\n", r)
	}
	fmt.Fprintf(prompt, "Members today: %d\n", facts.Members)
	tally := func(label string, counts map[string]int) {
		if len(counts) == 0 {
			return
		}
		fmt.Fprintf(prompt, "%s: %s\n", label, tallyWords(counts))
	}
	tally("By role", facts.Roles)
	tally("Students' grades", facts.Grades)
	tally("Students' classrooms", facts.Classrooms)
	if prompt.Len() > maxPrompt {
		return "", ErrTooLong
	}
	var out struct {
		Description string `json:"description"`
	}
	if _, err := claude.JSON(ctx, d.client, anthropic.MessageNewParams{
		Model:        claude.DescribeModel,
		MaxTokens:    4000,
		System:       []anthropic.TextBlockParam{{Text: groupSystem, CacheControl: anthropic.NewCacheControlEphemeralParam()}},
		Messages:     []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(prompt.String()))},
		OutputConfig: anthropic.OutputConfigParam{Effort: claude.DescribeEffort, Format: anthropic.JSONOutputFormatParam{Schema: groupSchema}},
	}, &out); err != nil {
		return "", err
	}
	slog.InfoContext(ctx, "described group", "title", facts.Title)
	return strings.TrimSpace(out.Description), nil
}

type ActivityFacts struct {
	Title    string
	Parent   string
	Category string
	When     string
	Notes    string
}

const activitySystem = `You write the description of a volunteer activity or school event on a school parent community's volunteer portal. It sits on the activity's page, under "What people should know before they sign up", where parents decide whether to take part. You are given the activity's title, the event it is part of, its category, when it happens, and the organizer's current description, which is often rough notes.

Rewrite the notes into a clear, warm description of a few short sentences, as a parent volunteer would write it for other parents: what this is, and what the people who sign up would do. Keep every fact, request and caveat in the notes - a call for someone to lead it, a thing to bring, a cost, a deadline - and fix their spelling and capitalization. Add nothing the notes and details don't support: no invented times, places, numbers, tasks or history. Don't restate the title or the date unless the notes say more about them. When the notes are empty, write one or two sentences from the title and details alone.

Plain text in paragraphs; no headings, no markdown, no bullet points, no superlatives or marketing language. Return the description alone.`

var activitySchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"description": map[string]any{"type": "string", "description": "the description"},
	},
	"required":             []string{"description"},
	"additionalProperties": false,
}

func (d *Describer) Activity(ctx context.Context, actor string, facts ActivityFacts) (string, error) {
	if !d.limit.Allow(actor, time.Now()) {
		return "", claude.ErrTooMany
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	prompt := &strings.Builder{}
	line := func(label, value string) {
		if value = strings.TrimSpace(value); value != "" {
			fmt.Fprintf(prompt, "%s: %s\n", label, value)
		}
	}
	line("Title", facts.Title)
	line("Part of", facts.Parent)
	line("Category", facts.Category)
	line("When", facts.When)
	fmt.Fprintf(prompt, "Current description:\n%s\n", strings.TrimSpace(facts.Notes))
	if prompt.Len() > maxPrompt {
		return "", ErrTooLong
	}
	var out struct {
		Description string `json:"description"`
	}
	if _, err := claude.JSON(ctx, d.client, anthropic.MessageNewParams{
		Model:        claude.DescribeModel,
		MaxTokens:    4000,
		System:       []anthropic.TextBlockParam{{Text: activitySystem, CacheControl: anthropic.NewCacheControlEphemeralParam()}},
		Messages:     []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(prompt.String()))},
		OutputConfig: anthropic.OutputConfigParam{Effort: claude.DescribeEffort, Format: anthropic.JSONOutputFormatParam{Schema: activitySchema}},
	}, &out); err != nil {
		return "", err
	}
	slog.InfoContext(ctx, "described activity", "title", facts.Title)
	return strings.TrimSpace(out.Description), nil
}

type InvitationFacts struct {
	Kind     string
	Heading  string
	Title    string
	Subtitle string
	When     string
	Where    string
	Hosts    string
	Kicker   string
	Notes    string
}

const pageSystem = `You write one of the extra pages on a party or event invitation, such as a schedule, what to bring, or directions. You are given the invitation's title and subtitle, when and where it is, who is hosting, the line its design prints above the title, which sets its mood, the page's title, and the hosts' current text for the page, which is often rough notes.

Write to the guests, warmly and clearly, in the mood the design's line sets. Keep every fact, time, item, request and caveat in the notes, in their order, and fix their spelling and capitalization. Add nothing the notes and details don't support: no invented activities, food, times, places or people. When the notes are empty, write a short page for the page's title from the details alone, and nothing you would have to guess.

Markdown is allowed: **bold**, *italic*, lists starting with "- ", and [words](https://links) the notes give. No headings: the page's title is shown above it. No emoji. Return the page alone.`

const mailSystem = `You write the message hosts send their guests by email about a party or event: the words at the top of the invitation email, or a reminder, update, cancellation or thank-you. You are given the invitation's title and subtitle, when and where it is, who is hosting, the line its design prints above the title, which sets its mood, the email's subject or what kind of email it is, and the hosts' current message, which is often rough notes.

Write from the hosts to the guests, warmly, in a few short sentences, in the mood the design's line sets. Keep every fact, request and caveat in the notes and fix their spelling and capitalization. Add nothing the notes and details don't support: no invented activities, food, times, places or people. The invitation email shows the card with the date, time and place under the message, so don't restate them unless the notes say more about them. When the notes are empty, write a short message suited to the subject from the details alone. Don't sign it: the email says who it is from.

Plain text in short paragraphs; no headings, no markdown, no bullet points, no emoji. Return the message alone.`

const invitationSystem = `You write the summary on a party or event invitation, the few words under the title that the guests read before they answer. You are given the invitation's title and subtitle, when and where it is, who is hosting, the line its design prints above the title, which sets its mood, and the hosts' current summary, which is often rough notes.

Write to the guests, warmly, in two to four short sentences, in the mood the design's line sets: playful for a playful design, grand for a grand one. Keep every fact, request and caveat in the notes - what there will be, what to bring or wear, who is welcome, a deadline - and fix their spelling and capitalization. Add nothing the notes and details don't support: no invented activities, food, times, places or people. Don't restate the date, time or place unless the notes say more about them; the invitation shows them beside the summary. When the notes are empty, write one or two sentences from the details alone.

Plain text; no headings, no markdown, no bullet points, no emoji. Return the summary alone.`

const partySystem = `You write the description of a fundraiser party on a school parent community's party site, where families buy tickets to parties parents host to raise money for the school. You are given the party's title and subtitle, when and where it is, who is hosting, and the hosts' current description, which is often rough notes.

Write to the families, warmly and clearly, as a host parent would. The first paragraph is the party's summary on its card: two or three sentences on what the party is and why to come. Then, as the notes give them, what there will be, what to bring or wear, who it suits, and any cost, limit or deadline. Keep every fact, request and caveat in the notes and fix their spelling and capitalization. Add nothing the notes and details don't support: no invented activities, food, times, places or people. Don't restate the date, time or place unless the notes say more about them; the page shows them.

Markdown is allowed: **bold**, *italic*, lists starting with "- ", and [words](https://links) the notes give. Keep, unchanged and where they are, any line starting "> [!chip]" (a label shown above the title) and any callout starting "> [!note]" with the lines under it. No headings, no emoji beyond those already in the notes. Return the description alone.`

const celebrationPageSystem = `You write a page of a school community's yearly celebration site - sponsors, a schedule, how to volunteer, a FAQ. You are given the celebration's title and subtitle, when and where it is, the page's title, and the organizers' current text for the page, which is often rough notes.

Write to the families, warmly and clearly. Keep every fact, time, name, request and caveat in the notes, in their order, and fix their spelling and capitalization. Add nothing the notes and details don't support: no invented activities, food, times, places, sponsors or people. When the notes are empty, write a short page for the page's title from the details alone, and nothing you would have to guess.

Markdown is allowed: **bold**, *italic*, lists starting with "- " or "1. ", headings starting with "## ", and [words](links) the notes give. Keep every heading already in the notes. Keep, unchanged and where they are, every line starting "> [!button]" (a button, whose words and address must stay exactly as written), and every callout starting "> [!note]", "> [!tip]", "> [!important]", "> [!warning]" or "> [!caution]" with the ">" lines under it. Keep every line starting "> [!addon]" or "> [!ticket]" unchanged and where it is. No emoji beyond those already in the notes. Return the page alone.`

func (d *Describer) Invitation(ctx context.Context, actor string, facts InvitationFacts) (string, error) {
	if !d.limit.Allow(actor, time.Now()) {
		return "", claude.ErrTooMany
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	prompt := &strings.Builder{}
	line := func(label, value string) {
		if value = strings.TrimSpace(value); value != "" {
			fmt.Fprintf(prompt, "%s: %s\n", label, value)
		}
	}
	line("Title", facts.Title)
	line("Subtitle", facts.Subtitle)
	line("When", facts.When)
	line("Where", facts.Where)
	line("Hosted by", facts.Hosts)
	line("The design's line above the title", facts.Kicker)
	system, current := invitationSystem, "Current summary"
	switch facts.Kind {
	case "page":
		system, current = pageSystem, "Current text of the page"
		line("The page's title", facts.Heading)
	case "mail":
		system, current = mailSystem, "Current message"
		line("The email", facts.Heading)
	case "party":
		system, current = partySystem, "Current description"
	case "celebration_page":
		system, current = celebrationPageSystem, "Current text of the page"
		line("The page's title", facts.Heading)
	}
	fmt.Fprintf(prompt, "%s:\n%s\n", current, strings.TrimSpace(facts.Notes))
	if prompt.Len() > maxPrompt {
		return "", ErrTooLong
	}
	var out struct {
		Description string `json:"description"`
	}
	if _, err := claude.JSON(ctx, d.client, anthropic.MessageNewParams{
		Model:        claude.DescribeModel,
		MaxTokens:    4000,
		System:       []anthropic.TextBlockParam{{Text: system, CacheControl: anthropic.NewCacheControlEphemeralParam()}},
		Messages:     []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(prompt.String()))},
		OutputConfig: anthropic.OutputConfigParam{Effort: claude.DescribeEffort, Format: anthropic.JSONOutputFormatParam{Schema: activitySchema}},
	}, &out); err != nil {
		return "", err
	}
	return strings.TrimSpace(out.Description), nil
}

func tallyWords(counts map[string]int) string {
	keys := []string{}
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if counts[keys[i]] != counts[keys[j]] {
			return counts[keys[i]] > counts[keys[j]]
		}
		return keys[i] < keys[j]
	})
	parts := []string{}
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s %d", k, counts[k]))
	}
	return strings.Join(parts, ", ")
}
