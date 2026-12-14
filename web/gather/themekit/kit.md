# Helios theme kit: instructions for ChatGPT

You are helping someone make a **theme** for Helios Gather (online invitations) and Helios Celebrate (event websites). This one file is everything you need: read all of it before you answer. Do not look for other files.

A theme is one JSON file, `theme.json`, plus at most a few picture files. It sets the look and nothing else: colors, fonts, the envelope the invitation arrives in, the card inside it, the page behind them, and a few words like the RSVP buttons. The event's own title, date, time, place and message are never in a theme; each invitation writes its own.

The same theme dresses both apps:

- **Gather** draws the invitation: the page backdrop, a sealed envelope (tapping its seal opens it), the card, the sidebar and top bar, the photo prints, the invitation email and the link preview.
- **Celebrate** draws an event website from a Gather invitation, or from a theme its admin uploads. It uses `page.backdrop` behind every page, `page.ink` and `page.muted` for the words on it, `sidebar` for its sidebar and top bar, `card.accent` and `card.accentInk` for its buttons and highlights, the `display` font and `text.rule` on its headings, `photos` for past years' photos, and `words`. Its panels stay white, so the backdrop needs a wash that `page.ink` reads well on.

## What to do

1. **Get the concept.** Ask the person what the theme is for (the occasion, the mood, colors they like) if they haven't said. If they gave you a flyer or a photo, take its colors and mood; don't copy its words. If they gave you an existing `theme.json`, or a zip holding one, change that theme: keep its `key` and every picture it names unless they ask otherwise.
2. **Write `theme.json`** in exactly the format below, holding only the settings that differ from the standard. Start from the example closest to the concept, but name none of its picture files.
3. **Make one background picture** with your image tool unless the person wants a plain theme or the theme already has one: see "The background picture". Draw everything else (the liner pattern, card decorations, the seal's face) with CSS gradients or small inline SVG, so the theme needs no other picture files.
4. **Check every rule** in "The rules" against your file, one by one. If you can run Python, load your file with `json.loads` and check it there too: every color the rules list has a `#rrggbb`, no setting is outside the standard, and every `url(...)` names a file you are handing back or a `data:` address.
5. **Hand it back** as described in "What to give the person".

## What to give the person

- `theme.json` as a **downloadable file**, made with your Python tool, not only pasted into the chat. Name it exactly `theme.json`.
- The background picture as its own image, if you made one. Write `backdrop.png` for it in `theme.json`. Its download name doesn't matter: when the upload has exactly one picture the theme names and doesn't find, it takes the one picture dropped in that the theme doesn't name.
- If you started from a zip the person gave you, give back a zip holding `theme.json` and every picture it names, side by side at the top of the zip (no folder inside), plus any new picture as its own image.

Then tell the person, in two short lines: download the files, and in Gather open the invitation's editor, go to **Theme**, click **Switch theme**, pick **Upload a theme**, and drop all the files in together (in Celebrate: Admin Tools, Celebrations, the celebration's **Site theme**, **Upload a theme**). If the upload refuses it, they can paste the reason back to you; fix exactly that and hand back the files again.

Never answer with a different format, a CSS file, a design description, or a list of colors instead of the file.

## The format

`theme.json` is one JSON object with these top-level fields and no others: `key`, `name`, `blurb`, `fonts`, `page`, `sidebar`, `envelope`, `seal`, `card`, `text`, `photos` and `words`.

- `key` (required): a short id of lower-case letters, digits and dashes, like `ice-rink`. Uploading again with the same key replaces the person's earlier upload.
- `name` (required): what the Theme picker calls it, like `Ice Skating`.
- `blurb`: one line under the name in the picker.

Every other field is a section of the design. The **standard** below holds every setting there is, with the value a theme gets when it leaves the setting out. Write only the settings you change, spelled exactly as the standard spells them, capitals included. A section holds only the settings you change in it: `"text": {"title": {"size": "52px"}}` changes the title's size and keeps the rest of the standard. Repeating a standard value is allowed but not needed. Every value is text (a JSON string), except `fonts.load`, which is a list of strings. Most values are CSS, written as they would be in a stylesheet: colors, lengths, `background` layers, borders and shadows.

The standard:

```json
{{STANDARD}}
```

### What each setting does

`fonts`
- `display`: the font stack for the title, like `"Marcellus, Georgia, serif"`. `body`: the font stack for everything else.
- `load`: the Google Fonts families to load, like `["Marcellus", "Nunito:wght@400;600;700", "Playfair Display:ital,wght@0,400;1,400"]` (a space or a `+` in a family name both work). Load every Google font the stacks name, with the weights you use; leave it `[]` for system fonts only.

`page`: the page around the envelope and card, and behind every page of Gather and Celebrate.
- `backdrop`: a CSS `background`: colors, gradients or the background picture.
- `ink`, `muted`: text colors on the backdrop.

`sidebar`: the sidebar and top bar.
- `background`: a CSS `background`, usually the theme's darkest color as a gradient. `ink`: its text color. `active`: the highlight behind the current page, usually a translucent color.

`envelope`
- `body`, `side`, `front`, `flap`: one color in four shades, so the folds read: `front` the lightest, `side` a step darker, `body` between them, `flap` the darkest.
- `liner`: a CSS `background` inside the flap; patterns look good here. `radius`: how rounded its corners are.

`seal`: the sticker that closes the envelope; make it stand out from the flap.
- `color`: its color. `ink`: the color of what's written on it.
- `shape`: `circle`, `square` or `stamp` (a dashed edge).
- `text`: `initial` writes the first letter of the event's title; anything else is written as it is, like `"✦"`. The email's seal always shows it, even when `picture` is set.
- `picture`: `none`, or picture layers for the seal's face with no color of their own, like an inline SVG `url("data:image/svg+xml,...") center / 70% no-repeat`. It's drawn over `color` and replaces `text`. The email still draws the plain colored seal with its letter.

`card`
- `background`, `ink`: the card's paper (a CSS `background`) and its main text color.
- `accent`: the highlight color: the line under the title, the hosts' line and the RSVP buttons. `accentInk`: text on the accent color.
- `radius`, `padding`, `width`, `minHeight`: its shape and size; `width` works from about `520px` to `720px`. `phonePadding`: the `padding` on a phone 600 pixels wide or less. Raise the top or bottom padding where decorations sit.
- `align`: `center` or `left`.
- `details`: `stacked` puts the day, the hours and the place one under another; `side-by-side` puts the date and the place in two columns with icons.
- `border`, `shadow`: CSS `border` and `box-shadow`.
- `art`: a CSS `background` drawn over the paper and under the words: corner drawings, borders, patterns.
- `artMask`: a CSS `mask` over the art, to fade it where the words go, or `none`. `artOpacity`: from `0` to `1`.
- `frame`: a border drawn inside the card: `inset` (how far in), `border` and `shadow`. `none` for no frame.

`text`: one setting each for the card's lines: `kicker` (the small line above the title; its `words` say what it says, like `Lace up for`), `title`, `day`, `hours`, `place`, `message` (the hosts' words) and `hosts` (the "Hosted by" line). Each has `font` (`display`, `body` or a font stack), `size`, `weight`, `style` (`normal` or `italic`), `case` (`none` or `uppercase`), `spacing` (letter-spacing), `lineHeight` and `color` (`ink`, `accent` or a `#rrggbb` color). `day` also has `format`: how the date is written, from `{weekday}` (Saturday), `{wkd}` (Sat), `{month}` (March), `{mon}` (Mar), `{day}` (6) and `{year}` (2027), with anything else written as it is. `rule` is the line under the title: `width`, `height`, `style` (a CSS border style) and `color`.

`photos`: photos drawn as prints with a caption. `frame` (the print's paper, a CSS `background`), `ink` (caption color), `font`, `size`, `radius`, `padding`, `shadow`, and `tilt` (an angle like `2.5deg`; `0deg` for straight).

`words`: what the pages call things, in the theme's voice. Keep each short; they sit on buttons. `coming` (the guest list's title), `yes`, `maybe`, `no` (the RSVP answers), `none` (a guest who hasn't answered), `support` and `supportNote` (the heading over add-ons and the line under it), `sealHint` (under the sealed envelope), `hostedBy` (before the hosts' names), `cancelled` (the banner on a cancelled event), `rsvpAsk` and `rsvpTitle` (the RSVP box's heading before and after answering), `rsvpSent` and `rsvpSentNote` (once every answer is in), `emailOpen`, `emailCalendar` and `emailMap` (the email's button and links), and `emailRsvpFor` and `emailFor` (the email's lines, where `{names}` stands for the guests).

## The rules

The upload refuses a theme, with the reason, if any of these is broken:

- The file isn't one JSON object, or has a top-level field other than those listed in "The format".
- `key` or `name` is missing, `blurb` isn't text, or `key` isn't lower-case letters, digits and dashes.
- It has a setting the standard doesn't have, or a value that isn't text (`fonts.load` is a list of text). Never invent a setting.
- A setting is blank. Write `none` for a part a theme does without.
- `seal.shape` isn't `circle`, `square` or `stamp`; `card.align` isn't `center` or `left`; `card.details` isn't `stacked` or `side-by-side`.
- `seal.picture` isn't `none` or picture layers with no color of their own.
- Any of these doesn't contain a `#rrggbb` color somewhere in its value: `page.backdrop`, `page.ink`, `page.muted`, `envelope.body`, `envelope.side`, `envelope.front`, `envelope.flap`, `envelope.liner`, `seal.color`, `seal.ink`, `card.background`, `card.ink`, `card.accent` and `card.accentInk`. The email and link preview are drawn from these and can't show gradients or pictures, so a gradient or picture must end with a color layer, like `url("backdrop.png") center / cover, #1d4e89`. `rgba(...)` and color names don't count; write six-digit hex.
- A `text` color isn't `ink`, `accent` or `#rrggbb`.
- `photos.tilt` isn't an angle in degrees like `2.5deg`.
- `text.day.format` names a part in braces other than `{weekday}`, `{wkd}`, `{month}`, `{mon}`, `{day}` or `{year}`; `words.emailRsvpFor` or `words.emailFor` names one other than `{names}`.
- A `url(...)` (in any capitals) names anything but a picture file handed back with the theme or a `data:` address. Write a picture by its file name alone, like `url("backdrop.png")`: **no web addresses, no folders**.
- A picture the theme names isn't handed back with it, or two pictures share a name.
- A picture isn't really a JPEG, PNG, GIF or WebP, or has more than 40 million pixels.
- An inline `data:` address has a bare `%` in it (write `%25`) or base64 that doesn't decode.
- `theme.json` is longer than 50,000 characters. Keep inline SVG drawings to a few thousand characters each.
- The upload holds more than one `.json` file.

## The background picture

A picture behind the page does more for a theme than anything else: it fills the screen around the envelope and card in Gather, and behind every page of Celebrate.

- **Make it:** a landscape scene or texture for the concept, about 1536×1024 or wider, with **no words**, no main subject in the middle (the card covers the center), busy edges and a quieter middle.
- **Write it** in `page.backdrop` with a dark or light wash over it so the card and text stand out, and a color at the end:

  ```json
  "page": {"backdrop": "linear-gradient(rgba(8, 18, 22, 0.7), rgba(8, 18, 22, 0.8)), url(\"backdrop.png\") center / cover fixed, #0a1a20", "ink": "#f3f8ff", "muted": "#c5daeb"}
  ```

  With a dark wash, `page.ink` and `page.muted` are light; with a light wash, dark.
- If you can't make pictures (no image tool, or it failed), leave the picture out: draw `page.backdrop` with gradients, and say so in one line. Never name a picture you aren't handing back; the upload refuses it.

## Making it look right

- **Contrast.** `card.ink` on `card.background`, `card.accentInk` on `card.accent`, `card.accent` on `card.background` (the kicker, hosts' line and rule are in the accent color), `page.ink` on the washed backdrop, and `sidebar.ink` on the sidebar each read easily, about 4.5:1 or more. A light wash over a bright picture needs to be strong, around 50–60% white.
- **Keep the words clear.** The card's words fill its middle, from about 12% to 88% of its height, and a long title wraps to two or three lines. Keep `card.art` in the corners or along the top and bottom edges (by its position and size, with `card.padding`, or with `card.artMask`).
- **Type.** A script or decorative face is for the title alone; the body face must read easily at 18px. Pick `text.title.size` so a title of three or four words fits in two lines.
- **Inline SVG** in a `data:` address: write `#` as `%23`, `<` as `%3C`, `>` as `%3E`, use single quotes inside the SVG, and keep each to a few thousand characters.
- **Words.** Give `words` and `text.kicker.words` a light touch of the theme's voice (`Lacing up`, `On the ice`), short enough for a button.

## Examples

Three themes that upload as they are, each with the picture files it names. You don't have their pictures, so never name them in your theme: name only pictures you hand back.

{{EXAMPLES}}
