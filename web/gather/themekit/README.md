# Gather theme kit

Helios Gather and Helios Celebrate use one theme format: this one. A Gather invitation arrives as an envelope. Tapping its seal opens it to a card. A **theme** is the design for all of it: the envelope, its liner and seal, the card, its fonts and the page behind it.

When Helios Celebrate draws a celebration from an invitation, the invitation's theme dresses the whole Celebrate site too: `page.backdrop` behind every page, `page.ink` and `page.muted` for the words on it, the `sidebar` colors on Celebrate's sidebar and top bar, `card.accent` and `card.accentInk` on its buttons and highlights, and the title font and rule on its page headings. Party cards and panels stay white, so the backdrop needs a wash dark or light enough for `page.ink` to read on it. A Celebrate admin can also upload a theme in Edit Celebration and pick it as the celebration's site theme, dressing Celebrate in it while the invitation keeps its own.

This kit holds everything needed to make one:

| In the kit | What it is |
| --- | --- |
| `README.md` | This file: the format, the rules, and a prompt for an AI. |
| `standard.json` | Every setting a theme has, with the value it gets when the theme leaves it out. |
| `my-theme/theme.json` | A starting point: a bare starter, or the theme you downloaded with the kit and its pictures. Rename the folder and edit the file. |
| `examples/` | Gather's own themes, each in its own folder with its pictures. |
| `preview.html` | Open it in a browser and choose a theme's folder. It draws the envelope and card the way Gather does and lists anything Gather would refuse. |

## Making a theme

1. Copy `my-theme` and edit its `theme.json`, or hand this whole kit to an AI with the prompt at the end of this file. To start from the theme an invitation already uses, open its editor in Gather, go to **Theme**, click **Customize theme** and then **Download theme**: the kit comes with that theme and its pictures in `my-theme/`.
2. Open `preview.html` in Chrome, Edge, Firefox or Safari, click **Choose a theme folder**, and pick the theme's folder. Fix whatever it lists, then choose the folder again to check.
   A theme already in Gather can also be changed setting by setting in Gather itself: **Customize theme** on the editor's **Theme** page.
3. In Gather, open an invitation's editor, go to **Theme**, click **Switch theme** beside the theme's name, pick **Upload a theme**, and drop in the theme's folder, a zip of it, or its `theme.json` with its pictures. Gather finds the theme file and the pictures it names, leaves out everything else, and draws the invitation in it.

Only your own invitations can use a theme you upload. Uploading again with the same `key` replaces it, and every invitation in it changes with it.

## The theme file

**This is the only format Gather and Celebrate read.** Don't invent your own: a file of `colors`, `typography`, `style`, `event` or `decorations` describes a look, and the upload refuses it. The whole file holds these top-level fields and no others: `key`, `name`, `blurb`, `fonts`, `page`, `sidebar`, `envelope`, `seal`, `card`, `text`, `photos` and `words`. The event's name, date, time and place are never in a theme: each invitation brings its own, and the card writes them.

`theme.json` is one JSON object. It has three fields of its own:

- `key`: a short name in lower-case letters, digits and dashes, like `ice-rink`. Upload it again with the same key to replace it.
- `name`: what the Theme picker calls it, like `Ice Skating`.
- `blurb`: one line under the name in the picker.

Everything else is the design, in the sections below. **Write only what differs from `standard.json`.** A theme that leaves out a setting gets the standard's value. Every value is text, except `fonts.load`, which is a list. Gather refuses a setting `standard.json` doesn't have, so check the spelling against it.

Most values are CSS: colors, lengths, `background` layers, borders and shadows, written as they would be in a stylesheet.

### `fonts`

- `display`: the font stack for the title, like `"Marcellus, Georgia, serif"`.
- `body`: the font stack for everything else.
- `load`: the Google Fonts families to load, as Google's `css2` address writes them, like `["Marcellus", "Nunito:wght@400;600;700"]`. A font that isn't loaded falls back to the next one in the stack.

Text settings name a font as `display`, `body`, or a stack of their own.

### `page`

The page around the envelope and card, and the invitation's pages.

- `backdrop`: a CSS `background`: a color, gradients, or pictures. A picture here is the best thing a theme can have; see "Give it a background picture".
- `ink`, `muted`: text colors on the backdrop.

### `sidebar`

The invitation's sidebar and top bar in Gather, and Celebrate's when a celebration is drawn from the invitation.

- `background`: a CSS `background`.
- `ink`: its text color.
- `active`: the highlight behind the page you're on, and badges. Usually a translucent color.

### `envelope`

- `body`, `side`, `front`, `flap`: the envelope's paper, from the back to the closing flap.
- `liner`: a CSS `background` for the inside of the flap. Patterns and pictures look good here.
- `radius`: how rounded its corners are.

### `seal`

The sticker that closes the envelope.

- `color`: its color.
- `ink`: the color of what's written on it.
- `shape`: `circle`, `square` or `stamp`. A stamp has a dashed edge.
- `text`: `initial` writes the first letter of the invitation's title. Anything else is written as it is: a symbol or an emoji, like `"✦"`.
- `picture`: `none`, or a picture for the seal's face, like `url("seal.png") center / cover`. It's drawn over `color` and cut to the seal's shape, and `text` is left off. Write picture layers only, with no color of their own. A PNG with a see-through background lets `color` show around it. The invitation email still draws the plain colored seal with its letter, so pick a `color` that suits the picture.

### `card`

- `background`, `ink`: the card's paper (a CSS `background`) and its main text color.
- `accent`: the color for highlights: the line under the title, the hosts and the guests' buttons.
- `accentInk`: text on the accent color.
- `radius`, `padding`, `width`, `minHeight`: its shape and size. `padding` keeps the words clear of the art. Raise its top or bottom when pictures sit there.
- `phonePadding`: the card's `padding` on a screen 600 pixels wide or less, standard `56px 26px 48px`.
- `align`: `center` or `left`.
- `details`: how the date and the place sit under the line beneath the title. `stacked` puts the day, the hours and the place one under another. `side-by-side` puts them in two columns with a thin line between: the day and the hours under a calendar icon, and the place's name and address (or the street and the town) under a map pin, the icons in the kicker's color. On a phone the two columns stack. The link preview picture lays them out the same way. The text settings `day`, `hours` and `place` style them either way.
- `border`, `shadow`: CSS `border` and `box-shadow`.
- `art`: a CSS `background` drawn over the paper and under the words: patterns, drawings and pictures.
- `artMask`: a CSS `mask` over the art, to fade it where the words go, or `none`.
- `artOpacity`: how strongly the art shows, from `0` to `1`.
- `frame`: a border drawn inside the card. `inset` is how far in, and `border` and `shadow` are CSS. Use `none` to have no frame.

### `text`

One setting each for the card's lines:

- `kicker`: the small line above the title. Its `words` say what it says, like `You’re invited to`.
- `title`: the invitation's name.
- `day`, `hours`, `place`: when and where. `day` also has a `format`: how the date is written, with `{weekday}` (Saturday), `{wkd}` (Sat), `{month}` (March), `{mon}` (Mar), `{day}` (6) and `{year}` (2027) standing for its parts and anything else written as it is. The standard is `{weekday}, {month} {day}, {year}`. A format that never names `{year}` gets `, {year}` on the end, so `{wkd} · {mon} {day}` writes "Sat · Mar 6, 2027". The invitation's card, its sidebar, its email and its link preview write the date this way.
- `message`: the hosts' words to their guests.
- `hosts`: the "Hosted by" line.

Each has `font` (`display`, `body` or a stack), `size`, `weight`, `style` (`normal` or `italic`), `case` (`none` or `uppercase`), `spacing` (letter-spacing), `lineHeight` and `color`.

`rule` is the line under the title: `width`, `height`, `style` (a CSS border style such as `solid`, `dashed`, `dotted` or `double`) and `color`.

A text `color` is `ink`, `accent`, or a `#rrggbb` color.

### `photos`

The highlights on the invitation's Photos page in Gather, and those from past years on Helios Celebrate's, each drawn as a print with its invitation's or celebration's name written under it. The standard is a white polaroid with a handwritten caption, scattered at slight angles.

- `frame`: the print's paper around the photo, a CSS `background`.
- `ink`: the caption's color.
- `font`: the caption's font, `display`, `body` or a stack. The standard handwriting is Caveat; a theme that names another web font loads it with `fonts.load`.
- `size`: the caption's size. Phones draw it at three quarters.
- `radius`, `padding`, `shadow`: the print's shape, the paper around the photo (the bottom padding leaves room under the caption), and its CSS `box-shadow`.
- `tilt`: how far the prints lean, at most, as an angle like `2.5deg`. Each leans its own way by part of it; `0deg` lines them up straight.

### `words`

What the invitation's pages and its email call things, in the theme's own voice. They show on Gather, on Helios Celebrate and on the page a guest from outside opens.

- `coming`: the guest list's title for the guests, standard `Who’s coming` (the hosts' own stays Guest list). A space party might say `Who’s beaming down`.
- `yes`, `maybe`, `no`: the answers, on the RSVP buttons, the guest list's sections and the answers in the hosts' table, like `I’m in`, `Maybe`, `Can’t make it`.
- `none`: a guest who hasn't answered yet, standard `No response`, like `Still orbiting`.
- `support`, `supportNote`: the heading over the add-ons in the RSVP box and the line under it, standard `Additional Support` and `Help enhance the event experience.` An invitation's hosts can reword both in Edit Tickets.

- `sealHint`: the line under the sealed envelope, standard `Tap the seal to open`.
- `hostedBy`: the words before the hosts' names on the card, the sidebar, the link preview and the email, standard `Hosted by`, like `Beamed in by`.
- `cancelled`: the banner on a cancelled invitation's card, standard `This event has been cancelled`.
- `rsvpAsk`, `rsvpTitle`: the RSVP box's heading before everyone has answered and after, standard `Will you be there?` and `Your RSVP`.
- `rsvpSent`, `rsvpSentNote`: the folded RSVP box once every answer is in, standard `RSVP sent` and `Your answers are in. Change them any time.`
- `emailOpen`, `emailCalendar`, `emailMap`: the invitation email's open button and its calendar and map links, standard `Open your invitation`, `Add to Google Calendar` and `View location`.
- `emailRsvpFor`, `emailFor`: the email's line under its card and its line at the foot, where `{names}` stands for the guests it is for, standard `RSVP for {names}` and `This invitation is for {names}. Please don’t forward it.`

Keep each short; they sit on buttons.

## The rules

Gather checks a theme when it's uploaded and refuses it with the reason if:

- The theme file isn't one JSON object, or has a top-level field other than `key`, `name`, `blurb` and the design's sections.
- `key` or `name` is missing, `blurb` isn't text, or `key` isn't lower-case letters, digits and dashes.
- It has a setting `standard.json` doesn't have, spelled exactly as it is there, capitals included, or a value that isn't text (`fonts.load` is a list of text).
- A setting is blank. Write `none` for a part a theme does without.
- `seal.shape` isn't `circle`, `square` or `stamp`, `card.align` isn't `center` or `left`, or `card.details` isn't `stacked` or `side-by-side`.
- `seal.picture` isn't `none` or picture layers with no color of their own.
- Any of these has no `#rrggbb` color in it: `page.backdrop`, `page.ink`, `page.muted`, `envelope.body`, `envelope.side`, `envelope.front`, `envelope.flap`, `envelope.liner`, `seal.color`, `seal.ink`, `card.background`, `card.ink`, `card.accent` and `card.accentInk`. Gather draws the invitation email and the link preview from these, and those can't show gradients or pictures. A gradient or picture works when it ends with a color layer, like `url("liner.jpg") center / cover, #1d4e89`.
- A `text` color isn't `ink`, `accent` or `#rrggbb`.
- `photos.tilt` isn't an angle in degrees, like `2.5deg` or `0deg`.
- `text.day.format` names a part in braces that isn't one of `{weekday}`, `{wkd}`, `{month}`, `{mon}`, `{day}` or `{year}`.
- `words.emailRsvpFor` or `words.emailFor` names a part in braces other than `{names}`.
- A `url(...)` points anywhere but a picture in the theme's folder or a `data:` address. Write a picture by its file name alone, like `url("card-top.jpg")`. No web addresses.
- A picture the theme names is missing, or two pictures share its name.
- A picture isn't really a JPEG, PNG, GIF or WebP, whatever its name says (an iPhone's HEIC isn't), can't be read, or has more than 40 million pixels.
- An inline `data:` address has a bare `%` in it (write `%25`, so `width='100%25'`) or base64 that doesn't decode.
- The files together are more than 200 MB.
- `theme.json` is longer than 50,000 characters once its JPEG, PNG, GIF and WebP pictures are moved into files (Pictures, below). Inline SVG drawings stay in it, so keep them small.
- There's no theme file, or more than one. The theme file is `theme.json`, or, with none of that name, the one `.json` file there. Drop one theme at a time.

## Pictures

Pictures are JPEG, PNG, GIF or WebP files in the theme's folder, named in the design by file name. Gather redraws each no more than 2048 pixels on its longest side: a picture with see-through parts stays a PNG, so they stay see-through; an animated GIF stays a moving GIF; everything else becomes a JPEG. Keep pictures under a few megabytes. Pictures are drawn as CSS backgrounds, so `center / cover`, `100% auto` and `no-repeat` work as they do anywhere.

Save every photo or painted picture as its own file beside `theme.json` and name it there; don't write it into `theme.json` as a base64 `data:` address. If one is written in anyway, Gather moves it into a file of its own when the theme is uploaded.

Small drawings work well as SVG in a `data:` address, like `Ice Skating` in `examples/`. Keep each to a few thousand characters. Write `#` as `%23`, `<` as `%3C` and `>` as `%3E`, and use single quotes inside the SVG.

### Pictures that move

A picture can move if it's an animated GIF, named in the design like any other. Gather keeps it moving: one whose longest side is already within 1280 pixels is kept as uploaded, and a larger one is redrawn down to that. An animated WebP, or any other format, is drawn still. Link previews show the GIF's first frame, so make that frame stand on its own. Keep a moving picture short and small, a loop of a few seconds and a few megabytes, since a backdrop fills the screen of every guest who opens the invitation.

## Give it a background picture

A picture behind the page does more for a theme than anything else. It fills the whole screen around the envelope and the card, and behind every page of the invitation, so guests are somewhere from the moment they open it: a frozen pond at dusk, a torchlit great hall, a desert under a starry sky. Area 51 in `examples/` shows how much a backdrop carries. Every theme should have one unless it's meant to be plain.

- **What makes a good one:** a scene or texture with no words and no main subject in the middle, since the envelope and card cover the center. Busy edges and a quieter middle work best. Landscape, at least 1920 pixels wide.
- **How to write it:** name it in `page.backdrop`, with a dark or light wash over it so the card stands out, and a color at the end for the email:

  ```json
  "page": {"backdrop": "linear-gradient(rgba(8, 18, 22, 0.7), rgba(8, 18, 22, 0.8)), url(\"backdrop.jpg\") center / cover fixed, #0a1a20"}
  ```

  `fixed` keeps it still while the page scrolls. Pick `page.ink` and `page.muted` to read on the washed picture.
- **The same picture, elsewhere:** a crop of it often makes a good `envelope.liner` or band of `card.art`, so the envelope, the card and the page feel like one place.

## Starting from a flyer or poster

A finished flyer can't be the card: its words would sit under the words Gather writes, with a date that can't change. Take its colors and fonts into the settings, and crop out a part of its art that has no words in it, as its own picture file, for `card.art` and `page.backdrop`. Pictures in the folder that the theme never names are left out.

## Making it look right

- **Envelope shades.** The envelope's four parts are one color in four shades: `front` the lightest, `side` a step darker, `body` between them, `flap` the darkest, so the folds read. The seal stands out from the flap.
- **Contrast.** `card.ink` on `card.background`, `card.accentInk` on `card.accent`, `page.ink` on the backdrop and `sidebar.ink` on the sidebar each need to read easily, at about 4.5:1 or more. The sidebar is usually the theme's darkest color as a gradient.
- **Art stays out of the words.** The card's words fill the middle, from about 12% to 88% of its height. Keep art in the corners or along the top and bottom edges, by where it's placed, with `card.padding`, or with `card.artMask`. A long title wraps to two or three lines, so leave room for it.
- **Pictures behind the page** take a dark or light `linear-gradient` wash over them so the card stands out (see "Give it a background picture").
- **Type.** A script or decorative face is for the title alone. The body face should read easily at 18px. Pick `text.title.size` so a title of three or four words fits in two lines.

## A prompt for an AI

Give an AI this whole kit, or at least `README.md`, `standard.json` and one example, along with this:

> Make a Helios Gather invitation theme for **[the occasion, the mood, the colors you like]**. Follow README.md exactly. Write one `theme.json` with a `key`, `name` and `blurb`, holding only the settings that differ from standard.json. Use that format exactly: no fields of your own, and nothing about the event itself such as its date or place. If I give you a flyer, follow README.md's "Starting from a flyer or poster". Give it a background picture: name `backdrop.jpg` in `page.backdrop` with a wash over it, as README.md's "Give it a background picture" shows, and also make the picture, or if you can't, describe it in a few sentences I can give an image generator. Draw the card art and the liner pattern with CSS gradients or small inline SVG in `data:` addresses, or name other picture files and make or describe them the same way. Never write a photo or painted picture into theme.json as base64; give it as a file. A picture that should move must be an animated GIF, as README.md's "Pictures that move" says. Keep the words easy to read over the art: use `card.padding` and `card.artMask` to keep the middle of the card clear. Every color the rules list must contain a `#rrggbb` color. Check every rule in README.md's "The rules" before you answer, and give me the finished `theme.json` and the pictures or their descriptions.

Then put the file in a folder of its own with its pictures, named as the theme names them, and check it in `preview.html`.
