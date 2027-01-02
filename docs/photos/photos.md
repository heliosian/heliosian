# Helios Photos

Helios Photos, at `photos.heliosian.com`, is one list of the school's photo albums. A tile is an album's cover, name and date, and opens the album: one on Vidigami here in the app, any other where it is kept, nearly always Google Photos, in a new tab. The photos themselves are never stored here. It is an app like any other, in `hosts.Apps` with an `APP` row of its own, so whom Heliosian and the app switch show it to is that row's `visible_to`, and its `admins` names the Photos admins.

## Albums

An album is a `GROUP` of kind `album` with a `url`, the share link. Its `parent` is its category, itself an `album` with neither `url` nor `parent`, placed among the others by `order`. `timing` is the school year it is filed under, as "2025 - 2026", chosen in the form from every year from 2015 - 2016 to this one, whether or not it has albums yet. `start` is the day of the photos and may be blank: the tile shows it, or the school year without one, and it orders the albums within a year, but it never decides the year, except for an album whose `timing` is blank. `visible_to` is the group that sees it, and `added_by` who added it. The cover is a `PHOTO` row of the group. Albums have no slug or members, and `sidebar_group` keeps them out of the rail's lists.

`visible_to` governs this app alone: whoever holds the link itself opens the album at Google.

## Who adds and removes them

The policies are the "Photo albums" and "Photos admins" sections of `internal/db/policy.go`, and every write is `POST /api/q`, a cover `POST /api/do/photo`.

- Anyone signed in, except a guest, adds an album under a category. It is listed for everyone at once.
- Whoever added an album edits and removes it, and nobody else's.
- Photos admins, the members of the app's `admins` group, and super admins edit and remove every album and category, and alone choose an audience narrower than everyone.

Removing an album takes it off the list and leaves the photos where they are. The form takes a Google Photos share link from anyone and another site's from an admin; the server does not check the link's host.

## Vidigami

The school's albums on Vidigami, and its pages there that hold photos, stand among the others labeled beside the date with a sync icon and "Vidigami", since their photos are brought in from there; a Google Photos album has Google's logo and "Google" instead. They are no rows of the data model: nobody edits, hides or removes one here, and search, Helios Ask and the MCP server know nothing of them. Which are listed, under which category, is decided by `VIDIGAMI_SCHOOL`, which holds the school's ids at Vidigami, this app's category for each of its categories, and the private ones whose pages never show; a page in a category it does not name is left out, so that a new private one never shows by itself.

The server reads Vidigami's web API and its pictures itself (`internal/vidigami`), with read requests only. Neither Vidigami's token nor the addresses of its pictures reach a browser: a page asks `GET /api/vidigami-albums`, `/api/vidigami-cover/{id}`, `/api/vidigami-photos/{id}`, `/api/vidigami-photo/{id}/{photo}/{size}` and `/api/vidigami-video/{id}/{photo}` (`internal/db/vidigami.go`). They answer everyone in the Everyone group, guests excepted, whether or not the `APP` row is there or shows them the app, just as the other albums show by their own `visible_to`. The list is everything one Vidigami account sees, whatever the viewer's own account there would show.

The token is sent to the server, which has no login of its own and doesn't care where the token came from:

    POST https://photos.heliosian.com/hooks/vidigami-token
    X-Vidigami-Key: <VIDIGAMI_TOKEN_KEY>

    {"token": "..."}

The key and the token travel in the header and the body, never in the address, which ends up in logs. `path` beside `token` names the API path Vidigami's website uses, when it isn't the usual `/graphql-red-live`. The server first tries the token at Vidigami, then saves it as the newest version of the Secret Manager secret `heliosian-vidigami-token`, destroys the versions before it, and reads the list again. It answers 204 once the token is saved, 401 to a wrong key, 400 to something that is no token, 422 to a token Vidigami refuses, which leaves the one from before in place, and 502 when it could not try or save it, which is worth sending again, and 503 while the server has no `VIDIGAMI_SCHOOL` and key, when it shows the other albums alone. Vidigami's tokens last about a day and a half and say nothing about when they end, so a new one has to come before that; without one the albums stay listed and their photos stop opening, and the log has `read vidigami` errors.

The list is read as the server starts and kept in memory. One older than an hour is answered as it is and read again behind the answer; while Vidigami does not answer or refuses the token, the last list stays, and a server that has read none yet shows the other albums alone. Covers are kept as Google's are (Covers, below), and pictures the same way, 64 MB of each size, with a day in the viewer's own browser. Videos pass through, in the parts the browser asks for, and are never kept.

### An album's page

`web/photos/album.js` follows Google Photos: the name large and centered over the date and count, on a phone laid over the first photo, then every photo and video, oldest first, in rows that fill the width with each photo in its own shape (`rows.js`). The grid shows the small pictures, at most 512 pixels a side, or the medium one where a wide photo fills much of a row. Only the photos within three screens of the one shown are in the page at all (`sheet.js`), however large the album.

The round button at the top right switches between that collage and a feed (`feed.js`): one photo after another down to the album's last, each as wide as the page allows and no taller than the screen. The browser remembers the choice, and the photo in the middle stays there through a switch or a turn of the phone. A photo in the feed is the small picture until it is on screen or next to it, then the medium one, at most 1280 pixels, and over that the large one where the screen needs it (`sharp.js`); none is asked for during a fast scroll. A video plays in its place, and scrolling it away stops its download. The round button is away while one is open, since it would cover the video's own.

A photo opens over the whole screen (`viewer.js`) at an address of its own. It stands there at once as the small picture and sharpens with the medium one, and then with the large one, at most 2048 pixels, where the screen or a zoom shows more than the medium one has; a phone rarely does. The photos beside it are read ahead as soon as the medium one stands. The photos lie side by side in a strip the browser itself scrolls and snaps, so a swipe on a phone or trackpad follows the finger; only the five around the one on screen exist at a time, however large the album. Back, the day, Download, Share and Info stay on screen until a click or tap on the photo, which leaves the photo alone there; another brings them back. A tap waits 0.3 seconds, in case it is the first of a double one, and a playing video keeps its taps for its own controls. The arrow keys step, as do round buttons where there is a mouse; Escape or a pull down closes, and I shows the details. A pinch, on a phone or trackpad, zooms the photo around the fingers up to six times; a double tap, Z or, where there is a mouse, the magnifier glides to twice the size, or more where a photo needs it to fill the screen, and back, and the magnifier shows a minus whenever the photo is zoomed. The spot tapped stays under the finger, unless that would show black past the photo's edge. After a double tap or a pinch the controls hide until the photo is back to its size or a tap brings them back. While it is zoomed, a swipe moves the photo rather than stepping to the next. Closing returns to the grid at the photo last seen.

Download and Share take the original as it was uploaded, passed through and never kept (`/api/vidigami-photo/{id}/{photo}/original`, or the video's own address), or the largest size Vidigami makes if it gives no original, named after the album and the photo's place in it. An original keeps what the camera wrote into it, the place included; Vidigami's own sizes don't. Share hands the system's share sheet the file alone, never an address; a browser that cannot share files shows no Share button. On an iPhone or iPad, where a page can't save into the Photos app by itself, Download opens that same sheet, whose Save Image does.

The original is read only once Share or Download is tapped, and kept until the photo changes, so a second tap doesn't read it again; stepping on or closing stops it. The button's icon fills as a ring and its label says what is downloading, and the sheet opens when the file is there. Safari opens the sheet only within about five seconds of a tap. If that took too long, the button turns white and asks for one more tap.

Vidigami makes a size when it is first asked for, which takes a few seconds once per photo and half a second from then on. It makes many side by side, so the grid loads up to 24 pictures at once. Of every photo it has a square one from the start, 384 pixels cut from the middle: a tile whose picture takes longer than 0.6 seconds, or has to wait its turn, shows that one meanwhile. It gives no smaller copy of a video, so the original plays. As that is often tens of megabytes, a video is a still with a play button: nothing of it loads until somebody presses play, and leaving it stops the download. Under the day, the viewer shows the time and weekday the camera wrote into the original file, which the server reads for the photo on screen (`/api/vidigami-photo/{id}/{photo}/taken`); the day then comes from there too. About a third of the photos and nearly all videos have it. For the others only the weekday shows, since Vidigami's own time is that of the upload.

## Covers

A tile shows the picture somebody chose for the album, and without one the cover the album has in Google Photos. Google's Photos API reads no album its own app did not create, so the tile's image is `GET /api/album-cover/{id}/{side}` (`internal/db/albumcover.go`): for an album the viewer may read, `googlephotos.AlbumCover` opens the share link signed in as nobody and passes on the picture the page names for link previews (`og:image`), as a square of 256, 400, 600 or 1000 pixels, whichever the tile asks for by its size on the screen (`/api/album-cover/{id}/{side}`). A chosen picture is its thumbnail where that is sharp enough. It follows redirects only between Google Photos' two share hosts and takes pictures only from `lh3.googleusercontent.com`.

The covers on screen load first, from the top, eight at a time; then those within two screens of it, nearest first and four at a time, and scrolling moves whatever is now on screen to the front (`web/photos/covers.js`). A fast scroll asks for nothing until it slows, and a picture scrolled past before it arrived is put back, which also takes it off the server's queue. One that fails is asked for once more. The tiles are kept from page to page, so a category, a filter or a search shows them as they are. The browser keeps a cover for 30 minutes, and for a day after that shows it while asking whether it changed. The server keeps the covers it read in memory, up to 64 MB, and reads eight at a time from Google. It reads Vidigami's along with the list, and every Google cover once somebody asks for the first. A cover older than 30 minutes is answered as it is and read again behind the answer, so one changed at Google, or an album no longer shared, shows on a later visit, and one Google fails to answer for keeps showing. An album whose link gives no cover, or that is kept on another site, shows a plain icon until somebody chooses a picture; its link is tried again after two minutes.

## The feed

The app opens on the feed (`web/photos/timeline.js`), which shows what was added lately, newest first and without any filter; the sidebar, or on a phone the switch at the top, goes between it and Explore, the list of albums, which keeps its filters meanwhile. A Vidigami post, the photos somebody added at once, is a card with who posted them, the day, any words, the category and the album: one large photo, or two side by side, over a row of up to four small ones, the last saying how many the post holds. A photo opens the album scrolled to it (`/vidigami/{id}?photo={photo}`), and the album's name opens it at the top. An album kept at Google or on another site is a card with its cover, and opens there.

The posts come from Vidigami's own feed through `GET /api/vidigami-posts`, held and refreshed as the album list is. A post stands at the day it was posted, and a Google album at its `start`. One without a `start` stands at the last day of its photos, which its share page names in its title (`googlephotos.AlbumDay`, `GET /api/album-days`); the server reads those pages as it starts and again when asked six hours later. One with neither stands at the beginning of its school year.

Ten cards are drawn at a time. A small photo is the square picture Vidigami has ready; a large one is the small picture until its card is near, then sharpens as a photo in an album's feed does.

## Pages

- `/` - the feed
- `/explore` - every album under its school year, newest first; `?tab=events` keeps to one category and `?year=2025` to one school year, named by the year it starts in, and `?class=jays` to one class, alone or together. Every choice is an address of its own, to bookmark, share or step back through
- `/feed`, `/years`, `/years/{year}` and `/` with a `tab`, `year` or `class` - the addresses these views had before, moved to `/`, `/explore` and `/explore?year=`
- `/vidigami/{id}` - the photos of an album or page on Vidigami, and `/vidigami/{id}/{photo}` one of them over the whole screen
- `/g/{id}` - goes to the album's own link

Every page of albums has the same bar above them: All, the categories, and at the right Filter, so a category, a year and a class narrow the list together. Filter opens a sheet from the bottom of a phone, or a popup on a computer, with large choices for the school year and the class, each class nested under its school and both schools under All classes, where choosing the school marks all its classes and with no class chosen everything is marked, Clear, and a button that counts the albums it will show. What is chosen stands under the bar as chips, each removed by a tap.

An album's classes are read from its name (`classes.js`): a class name, "Cospreys" for Condors and Ospreys together, Lower School or LS, Middle School or MS, or grades such as "(K - 4)" or "8th Grade". A class counts under its school too, while an album that names only a school or grades is under the school and none of its classes. An album whose name says none of these shows only under All classes, the choice that narrows nothing.

The bar does the work of a menu, so there is no rail or menu button and the albums take the whole width: on a computer the logo stands in the top bar and Add album ends the bar, and on a phone Add album floats at the bottom right with no title and no tab bar. The page's title is there for screen readers and the browser's tab alone.

Search covers every album's name, date and year, whichever page it is typed on. The light top bar and its wide search follow Google Photos' web layout rather than the dark rail the other apps share.
