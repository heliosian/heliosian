# Production deployment

The server runs as Cloud Run service `heliosian` in project `heliosian`, region `us-west1`. The one service hosts every app, choosing by hostname: `<app>.heliosian.com` names the app, the apex and `www` name home, and any other hostname gets a 404 even if Cloud Run routes it here (`internal/app`). Administration is driven with the gcloud CLI (`brew install --cask gcloud-cli`) authenticated as a project owner (`gcloud auth login`).

## Build and deploy pipeline

A push to `main` on `github.com/heliosian/heliosian` is meant to deploy production, through one Cloud Build trigger in `us-west1`, `build-main`, attached to the repository through a GitHub connection and carrying its build config inline — nothing in the repo describes a build. What it needs to do, in order:

- `docker build` of the repo's Dockerfile, tagged with the commit SHA and `latest`.
- Push the SHA tag to Artifact Registry: `us-west1-docker.pkg.dev/heliosian/heliosian/heliosian`.
- `gcloud run deploy heliosian --image …:<sha>` — image only, so every other service setting persists from the last full deploy.

It builds only when a push touches what the image is made from: the server's Go source and modules, `web/`, the Dockerfile and `.dockerignore`, listed in the trigger's `includedFiles`. Tests (`*_test.go`) and `testdata/` directories are listed in its `ignoredFiles`, since the server binary never contains them. A push of docs, `TODO.md`, `tools/` or tests alone deploys nothing. A new top-level source directory has to be added to that list. `.gcloudignore` has no part in this: it shapes only `gcloud builds submit` uploads, which a trigger never makes.

The trigger has to name its build service account (the project's default compute service account) explicitly; trigger creation in this project refuses to infer one. The trigger itself is the only record of what a build does — this page says what it needs to do, never what it does — so read it, and the recent builds with each one's outcome beside it, rather than this page:

    gcloud builds triggers describe build-main --region us-west1 --project heliosian
    gcloud builds list --region us-west1 --project heliosian --limit 10

Builds ship the pushed commit, never a working tree. To rebuild and redeploy current `main` without a push:

    gcloud builds triggers run build-main --region us-west1 --project heliosian --branch main

The Dockerfile has a compile stage and the serving image. The `golang` stage compiles the static server binary (`CGO_ENABLED=0`). The `serve` stage, `gcr.io/distroless/static-debian12` — CA certificates and tzdata, nothing else — carries the server binary plus `web/`, whose templates and static assets are read from disk at runtime. The repository keeps the ten most recent versions of the image and deletes the rest under a cleanup policy; what it holds is `gcloud artifacts repositories describe heliosian --location us-west1 --project heliosian`. `sampledata/` is deliberately excluded: production always sets the `DATA_*_SHEET` variables, and a misconfigured server fails at startup rather than silently serving sample data. `local/` never enters the image (`.dockerignore`, `.gcloudignore`), and the image holds no credentials of any kind — the runtime identity below is the only Google identity in play.

## Service configuration

`tools/deploy` holds the full service configuration and is the only place it is written down:

    go run ./tools/deploy

It deploys the `latest` image with every setting the pipeline does not touch, so it both creates the service from nothing and repairs drift on an existing one, then adds any domain mapping the service lacks (Domain, below). It reads nothing from the operator's environment: it finds the spreadsheet ids by their titles among the sheets `directory@` can see, the same lookup `tools/devenv` uses (`internal/spreadsheets/lookup`, kept apart so the server binary carries no Drive client), and hands every secret over by name from the list in `internal/env`, never reading a value, so none of them is written into the repository. Every spreadsheet id is required, here and in `Production()`. Because a per-push deploy only ever changes the image (see above), changing a spreadsheet id only ever takes effect through a `tools/deploy` run, never a plain push.

Why each setting is what it is:

- **service account** — the runtime identity, `directory@`. Application-default credentials inside the container resolve to it through the metadata server; there is no key file anywhere in the system.
- **min instances 1** — startup reads every sheet and the search index before listening (how long that takes is in the startup log; see Verifying a deploy); still worth avoiding on a cold request.
- **Sheets quota** — the API limits read requests and write requests per minute, each for one user and for the whole project. `gcloud beta quotas info list --service=sheets.googleapis.com --project=heliosian --format='table(quotaId,dimensionsInfos[0].details.value)'` prints the four limits, and the server and the tools run on a laptop share the project's. Startup reads each spreadsheet in one batch request (`Tabs` in `internal/data`), so a start costs about one read per sheet rather than one per tab. A burst of local tool runs beside a deploy can still use up a minute's requests. `internal/data/sheet.go` waits out a 429, and a 5xx (Sheets answers a brief outage with a 503), and retries (5, 10, 20, 40 seconds), within the 240-second startup window; a refused write is retried the same way rather than dropped, since a failed write stops the server. A row delete is the exception: it removes rows by position, so after a 5xx, which may have gone through, it reads the tab again and deletes only the rows still matching, never repeating the request as sent.
- **max instances 1** — the directory model and blob store live in per-instance memory with no cross-instance coherency; a self-service edit refreshes only the instance that handled it, so a second instance would serve stale data.
- **memory** (`--memory` in `tools/deploy`) — the data model, built from every sheet, and the search index are held in memory; the bucket's objects are fetched as they are asked for, and `internal/blob` keeps no cache (`docs/storage.md`, IO). The service's Metrics tab in the Cloud Run console (container memory utilization) shows what share of this limit the container takes, and Helios Admin's dashboard graphs the heap over the last hour (`docs/admin/admin.md`); resize when the footprint approaches half the limit. The Go runtime's soft memory limit (`memoryLimit` in `internal/app/wiring.go`) sits below the container's, so the collector works harder as the heap nears it rather than letting the heap double between collections; it must move with `--memory`.
- **concurrency 250** — with a single instance, every simultaneous request shares it, and a photo-heavy page fans out many image requests at once. The work is served from memory, so the ceiling exists to bound queueing, not CPU.
- **no CPU throttling** — every sheet and the blob store refresh together on one ticker (`refreshInterval` in `internal/store/store.go`) between requests; default throttling would starve them.
- **HTTP/2** — Cloud Run speaks cleartext HTTP/2 to the container, which the server accepts. Browsers already get HTTP/2 from the frontend either way.
- **allow unauthenticated** — the app enforces its own Google sign-in; Cloud Run must let everyone reach the login page.

Cloud Run injects `PORT`; the server honors it.

What the service carries right now - image, identity, resources, environment and secrets - is `gcloud run services describe heliosian --region us-west1 --project heliosian`.

## The school calendar watch

The service keeps the data model's events, series and days in step with the school's Google Calendar on its own, through a Calendar API watch channel posting to `https://when.heliosian.com/hooks/calendar` and an hourly sweep (`docs/datamodel.md`, Calendar import). It starts only on Cloud Run, which it knows by Cloud Run's own `K_SERVICE` variable, and needs nothing beyond what the service already carries: `directory@`, the Calendar API's read-only scope, the Anthropic key. Google offers no way to list channels, so the service log is the record - the channel each revision opened and when it expires, every post from Google, and every run with how long it took:

    jsonPayload.message:"calendar watch"
    jsonPayload.message="calendar changed"
    jsonPayload.message="calendar import"

Each run's own lines - the feed read and how many events it classified, the edits written - start `calendar import:`.

## Configuration values

Plain environment variables:

- `PREFERENCES_SHEET` — the `Preferences` sheet in the community shared drive: the sharing-consent form's response spreadsheet, which the consent import reads (`docs/datamodel.md`, Consent).
- `BIRTHDAY_SHARED_SHEET` — the `Staff Birthday List (Shared)` spreadsheet id: the association's own list, whose Newsletter tab Staff Birthdays' weekly copy writes each issue's birthdays to (`docs/birthday/birthday.md`, The weekly copy). It sits outside the shared drive, shared with `directory@` as an editor.
- `DATA_PEOPLE_SHEET`, `DATA_GROUPS_SHEET`, `DATA_DOCUMENTS_SHEET`, `DATA_MAIL_SHEET`, `DATA_CONFIG_SHEET` — the `Data: People`, `Data: Groups`, `Data: Documents`, `Data: Mail` and `Data: Config` spreadsheet ids: the tables of `internal/db` (`docs/datamodel.md`).
Secret Manager secrets, delivered as environment variables, each named beside its variable in `Secrets` in `internal/env`, which `tools/deploy` hands the service and `tools/devenv` reads for local development. Values are used raw, so payloads must not carry trailing newlines. Which exist is `gcloud secrets list --project heliosian`, and which the service is actually given is in its `describe` output (Service configuration, above); each is what the service needs, not a claim that it is there. Creating one grants nothing: every secret also needs `directory@` given Secret Manager Secret Accessor on it (IAM, below), and a deploy naming one that is missing either the secret or the grant is refused the same way, as `Permission denied on secret` - Cloud Run says that rather than reveal whether a secret exists, so check `gcloud secrets list` before reaching for the grant.

- `heliosian-session-key` — session-cookie HMAC key (any long random string), which also signs Helios Loop's unsubscribe links; losing or rotating it signs everyone out and leaves the unsubscribe links in mail already sent refused. Helios When's reply addresses carry each copy's own token instead (`docs/datamodel.md`, Guest lists). The one secret `tools/devenv` does not read: a laptop gets a local key of its own, so no cookie minted there is good in production
- `heliosian-oauth-client-id` — the OAuth web client id (as `GOOGLE_CLIENT_ID`); not itself secret, since every login page fetches it from `/auth/client`, but kept here with the rest so it stays out of the repository
- `heliosian-geocoding-key` — the Geocoding API server key; the Places API (New) needs to be enabled on the project (`gcloud services enable places.googleapis.com --project heliosian`) and allowed for this key - it is restricted by API, so `gcloud services api-keys update <key id> --api-target=service=geocoding-backend.googleapis.com --api-target=service=places.googleapis.com --project heliosian`, the id from `gcloud services api-keys list --project heliosian` - for the address suggestions (`docs/dev.md`, Maps)
- `heliosian-maps-browser-key` — the Maps JavaScript browser key
- `heliosian-pexels-key` / `heliosian-pixabay-key` — the Pexels and Pixabay API keys (as `PEXELS_KEY` / `PIXABAY_KEY`), two more sources for the image picker. The server runs without them, as without the Unsplash key, but `tools/deploy` and `tools/devenv` need all three secrets to exist
- `heliosian-unsplash-key` — the Unsplash API access key (as `UNSPLASH_KEY`) behind the portal's image picker's Unsplash source; the picker offers only the sources whose keys are set, and with none it has nowhere to look
- `heliosian-mailgun-key` — the Mailgun API key (as `MAILGUN_KEY`) every app's mail goes out through. What the apps need of the Mailgun account (US region) is written here as needs, never as what the account holds - the dashboard and the API, read below, are the only record of that. `reply.heliosian.com` is the domain every other app sends from; the volunteer portal sends as the `team` group in Helios Loop, so a reply to it reaches whoever that group holds, as does Loop's notice to someone a group does not let post. Each app's sending address is a constant in `internal/app/environment.go`: `mailFrom` for the portal, `celebrateMailFrom`, `birthdayMailFrom`, and `calendarMailFrom`, which is also the address of the guest-list mail of an event with a Gather theme (only its display name differs), while Helios When's and Gather's invites name as their organizer and reply address `calendarReplyTo` with a token of the person's own after a plus. So it needs to be verified for sending - its DKIM record and its SPF `include` in the Cloud DNS zone (Domain, below), where the wildcard CNAME otherwise answers for the name - and set up to receive, its MX records pointing at Mailgun, so that the Accept or Decline a person taps in their calendar app lands on Mailgun; and it needs one route matching every recipient under the domain - each invite's address is its own, so no route can name them - that forwards the message whole to `https://when.heliosian.com/hooks/replies/mime` (`docs/datamodel.md`, Guest lists), which reads the calendar's replies and drops everything else. Beside it, a route matching the one secret address a parent's school mailbox forwards to forwards the message whole to `https://ask.heliosian.com/hooks/mail/mime`, so the community's mail is filed into the data model's documents (`docs/datamodel.md`, Documents); the address is kept nowhere but that route. Every route is a `forward()` to an address ending in `mime`, which is what makes Mailgun post the raw message in the call rather than keep a copy for the server to fetch back with the account key, so the key never leaves the server but to send. Both routes fire for that address, and the calendar's hook drops the copy, since it reads only mail to its own reply address, with or without a plus. The domain also needs its webhooks for delivery, permanent failure, temporary failure and complaint pointing at `https://when.heliosian.com/hooks/events`, so every copy sent from it is stamped delivered or failed, and an address the invites cannot reach is warned about on every guest list it is on (`docs/datamodel.md`, Mail); events for mail no `RECIPIENT` row records name no copy and are ignored. `heliosian.com` is a domain no app may send from: its MX belongs to Google Workspace, where the school reads mail to its addresses, so an address there on an app's mail invites replies into an inbox nobody watches. `loop.heliosian.com` is Helios Loop's, and needs the same: sending verified, MX records at Mailgun (which is what takes the domain's mail away from Google Workspace, where it is otherwise a secondary domain), a route matching every recipient under it that forwards the message whole to `https://loop.heliosian.com/hooks/mail/mime`, and the domain's webhooks for delivery, permanent failure, temporary failure and complaint pointing at `https://loop.heliosian.com/hooks/events` (`docs/loop/data.md`, Mail). What the account holds, read with the key `tools/devenv` exports:

      curl --user "api:$MAILGUN_KEY" https://api.mailgun.net/v4/domains
      curl --user "api:$MAILGUN_KEY" https://api.mailgun.net/v4/domains/reply.heliosian.com
      curl --user "api:$MAILGUN_KEY" https://api.mailgun.net/v3/routes
      curl --user "api:$MAILGUN_KEY" https://api.mailgun.net/v3/domains/loop.heliosian.com/webhooks
      curl --user "api:$MAILGUN_KEY" https://api.mailgun.net/v3/domains/reply.heliosian.com/webhooks

  The first lists the domains and each one's state; the second is one domain's sending and receiving DNS records, each with whether Mailgun last found it valid (a `PUT` to the same address with `/verify` on the end makes it look again); the third is every route with its filter and its actions; the fourth is a domain's webhooks and where they point. What the zone answers right now, whatever Mailgun last saw:

      dig +short MX reply.heliosian.com
      dig +short TXT reply.heliosian.com

  Mail that has gone out, with each bounce and complaint, is under the domain's events - `https://api.mailgun.net/v3/reply.heliosian.com/events` with the same key, or Sending › Logs in the dashboard. Mailgun is the only way mail leaves: the server refuses to start without the key.
- `heliosian-mailgun-webhook-key` — Mailgun's HTTP webhook signing key (as `MAILGUN_WEBHOOK_KEY`), from the account's Webhooks page, which signs every route's notifications and every domain's event webhooks. It is required: the server refuses to start without it.
- `heliosian-github-app-id` / `heliosian-github-app-key` — the GitHub App the triage queue files a kept report as (`GITHUB_APP_ID` and `GITHUB_APP_KEY`), so an issue made of somebody's report is the bot's and not an admin's. Both required, so both must be wired through a `tools/deploy` run before a build carrying the triage queue is deployed. The app id is not itself secret; it lives here so that a deploy needs nothing of the operator's environment. The key never expires, unlike the yearly personal access token it replaced (`docs/feedback.md`, Setup)
- `heliosian-github-webhook-secret` — the secret GitHub signs that app's webhook with (as `GITHUB_WEBHOOK_SECRET`), which tells Helios Admin's dashboard of pushes and issues (`docs/admin/admin.md`, Dashboard); required by the service
- `heliosian-anthropic-admin-key` — the Anthropic Admin API key (as `ANTHROPIC_ADMIN_KEY`) the dashboard reads Claude spend with; required by the service
- `heliosian-anthropic-key` — the Anthropic API key (as `ANTHROPIC_API_KEY`) the calendar import job classifies and reads with, and the service uses for Staff Birthdays' one-sentence charity descriptions (`docs/birthday/birthday.md`) and for every answer in Helios Ask (`docs/ask/data.md`); required by the service. The key never reaches a browser: the server asks on behalf of someone signed in
- `heliosian-stripe-key` / `heliosian-stripe-webhook-secret` — the Stripe secret key (as `STRIPE_KEY`) the service opens Checkout Sessions with, and the signing secret (as `STRIPE_WEBHOOK_SECRET`) of the webhook endpoint that tells it when they are paid (`docs/celebrate/data.md`, Paying). Both required: the service and `tools/devenv` refuse to start without them, so both exist before a build carrying payments is deployed or merged. The endpoint is `https://celebrate.heliosian.com/open/payments/stripe`, sending `checkout.session.completed`, `checkout.session.async_payment_succeeded`, `checkout.session.async_payment_failed` and `invoice.paid`; what the account holds is its dashboard's Developers › Webhooks page. Real-data mode on a laptop writes the production rows, so it talks to the same Stripe account; only the sample and snapshot servers answer `api.stripe.com` themselves (`intercept.Stripe`, `docs/dev.md`).
- `heliosian-vidigami-school` — which school's albums Helios Photos reads from Vidigami and what it calls their categories, as one line of JSON (as `VIDIGAMI_SCHOOL`; the fields are `School` in `internal/vidigami`, what they do is in `docs/photos/photos.md`, Vidigami). Not itself secret; it lives here to stay out of the repository. The service starts without this and the key below, showing no Vidigami albums and answering a sent token 503, and refuses to start with one of the two alone; `tools/devenv` leaves out the ones with no value yet. `tools/deploy` names both, so Cloud Run refuses its deploy until both hold a value the service may read
- `heliosian-vidigami-token-key` — the key a sender of Vidigami tokens shows, at least 32 characters (as `VIDIGAMI_TOKEN_KEY`; `openssl rand -hex 32` makes one). Set together with the school, as above
- `heliosian-vidigami-token` — Vidigami's token itself, which the service writes and reads while it runs, so it is no environment variable and not in `internal/env`. It starts with no version; `directory@` needs both Secret Accessor and Secret Manager Secret Version Manager (`roles/secretmanager.secretVersionManager`) on it, to read, add and destroy versions. The Secret Manager API has to be on in the project

## Media storage

Every stored byte - each `CONTENT` row's object under `content/` (`docs/storage.md`, The media bucket) - and search's entries under `search/` live in `gs://heliosian-media`, the single source of truth for media. The bucket needs to be in `us-west1` with uniform access and public access prevented; what it is actually set to is `gcloud storage buckets describe gs://heliosian-media --project heliosian`. Nothing lists the bucket but search, over `search/`, and the content sweeper, over `content/` (`docs/datamodel.md`): the `CONTENT` rows are the index, each naming its object in full, and `GET /api/blob/{id}/{column}` reads it as the caller may (`docs/storage.md`, IO). Object versioning carries no upload history: an object is named for its own bytes, so rewriting it writes the same bytes, and each upload is an object that a row either names or does not.

Every read goes through the app's own sign-in gate, and no object may ever be publicly readable, which rests on the bucket's public access prevention (the `describe` above) and on its policy granting nothing to `allUsers` or `allAuthenticatedUsers` (`gcloud storage buckets get-iam-policy gs://heliosian-media --project heliosian`); the service reads and writes it as `directory@`.

Helios Loop keeps every post its email lists receive whole as `CONTENT` in the media bucket, under `content/` with the rest of the data model's bytes, served only to whoever may read the post (`docs/loop/data.md`, Mail).

## IAM

`directory@heliosian.iam.gserviceaccount.com` is both the data identity and the runtime identity. Each line here is what it needs and where to read whether it has it; none is a claim that it does:

- Data access: content manager on the community shared drive, which covers editing the `Data:` sheets inside it (every write sets cells and appends to a `CHANGES` tab) and reading the `Preferences` sheet. Shared in Drive directly, never through project IAM, so the shared drive's members list in Drive is the record, and `go run ./tools/devenv` is the working check: it lists every spreadsheet the account can see.
- Media: `roles/storage.objectAdmin` on `gs://heliosian-media`, granted on the bucket: `gcloud storage buckets get-iam-policy gs://heliosian-media --project heliosian`.
- Runtime: the Cloud Run service runs as it (`tools/deploy` sets it, and the service's `describe` output, above, says what it runs as), and it needs Secret Manager Secret Accessor on each secret individually: `gcloud secrets get-iam-policy <secret name> --project heliosian`, one secret at a time from `gcloud secrets list --project heliosian`.
- Vertex AI: search embeds every question and every row's entry through Gemini's embedding model on Vertex AI (`docs/datamodel.md`, Search), which needs the Vertex AI API (`aiplatform.googleapis.com`) on in the project and `roles/aiplatform.user` on the project for `directory@`: `gcloud projects get-iam-policy heliosian --flatten "bindings[].members" --filter "bindings.members:directory@" --format "value(bindings.role)"`.
- School calendar: the import reads the school's public Google Calendar through the Google Calendar API (`calendar-json.googleapis.com`, which has to be on in the project) with the read-only calendar scope, which the client asks for by name since a token without it is refused; the calendar being public, no sharing to `directory@` is needed. Which APIs the project has on is `gcloud services list --enabled --project heliosian`.
- Admin dashboard: `roles/cloudbuild.builds.viewer` and `roles/run.viewer` on the project, to read the builds and the serving revision (`docs/admin/admin.md`, Dashboard), read with the same `get-iam-policy` as Vertex AI's. The Pub/Sub push subscription that tells it a build changed signs its pushes as this account.
- Humans: `roles/iam.serviceAccountTokenCreator` on this account for whoever runs real-data development locally (`docs/dev.md`): `gcloud iam service-accounts get-iam-policy directory@heliosian.iam.gserviceaccount.com --project heliosian`.

The build service account (the default compute service account) needs `cloudbuild.builds.builder` and `run.developer` on the project (`gcloud projects get-iam-policy heliosian`) and Service Account User on `directory@` (the account's own policy, above) — the last because deploying a service that runs as an account requires permission to act as it.

The `heliosian.com` organization ships Google's secure-by-default org policies, two of which the design rests on. What each is set to, as it lands on the project:

    gcloud org-policies describe iam.managed.disableServiceAccountKeyCreation --project heliosian --effective
    gcloud org-policies describe iam.allowedPolicyMemberDomains --project heliosian --effective

- `iam.managed.disableServiceAccountKeyCreation` has to stay enforced. The keyless design depends on it: no key for `directory@` may exist.
- `iam.allowedPolicyMemberDomains` has to be allow-all at the project scope, and nowhere wider, because unauthenticated access requires granting `run.invoker` to `allUsers`.

## OAuth

The consent screen has to live in this project, audience External, published to production; APIs & Services › OAuth consent screen in the console is where that is set and the only place to read it, gcloud having no view of it. Internal is not an option: the app restricts sign-in to `heliosschool.org` accounts (`internal/auth`), and those live outside the `heliosian.com` org. Published-External keeps the basic sign-in scopes free of verification friction.

The web client's authorized JavaScript origins have to hold every origin a sign-in page is served from - each app's production hostname and each app's development hostname with its port (`docs/dev.md`, Hosts and files); sign-in fails on any origin not listed, and edits take a few minutes to propagate. The client is under APIs & Services › Credentials, the one whose id the `heliosian-oauth-client-id` secret carries, and its origins list there is the only record of what is allowed; gcloud has no view of it, so a sign-in on the host in question is the check. A new app's hostnames go here as well as into the domain mappings below. Google rejects made-up domains such as `.localhost` here, which is why local development runs under a real domain of its own that public DNS points at loopback, and it only accepts a plain-HTTP login URI on `localhost` itself, which is why the dev server serves HTTPS with a self-signed certificate (`docs/dev.md`). Gather's Choose from Google Photos (`docs/gather/gather.md`, Pages) signs the host in through the same web client with the scope `https://www.googleapis.com/auth/photospicker.mediaitems.readonly`, so it needs the Photos Picker API enabled in this project (APIs & Services › Library; `gcloud services list --enabled --project heliosian` shows whether it is) and `https://gather.heliosian.com/photos/connected` among the web client's authorized redirect URIs, beside its JavaScript origins. The scope is asked for when a host signs in to pick, and is not listed on the consent screen's Data Access page: listing it only matters for Google's verification, which the app does without, so a host may see Google's unverified-app warning before the picker. The sample server answers Google itself (`intercept.Photos`, `docs/dev.md`), so none of this is needed on a laptop.

The browser maps key is rendered into every page, so it has to carry an HTTP-referer restriction of its own covering every host the service answers to, production's domain and development's alike; what it is restricted to right now is

    gcloud services api-keys list --project heliosian --format "table(name,displayName,restrictions.browserKeyRestrictions.allowedReferrers)"

## Domain

Every hostname is a Cloud Run domain mapping on the one service. `tools/deploy` keeps them: the list of hostnames is the router's own (`app.Hostnames` in `internal/app` - every entry of every app's `Hosts` in `hosts.Apps`, `internal/hosts/hosts.go`), and after the service deploy it creates whatever mapping the service lacks. A mapping already there is left as it is and none is ever removed, so a hostname that leaves the router stays mapped until someone deletes it by hand. A new app therefore takes nothing here beyond its registry entry, a `tools/deploy` run, and its origins in the OAuth client. The current set, with each certificate's status:

    gcloud beta run domain-mappings list --region us-west1 --project heliosian --format "table(metadata.name,status.conditions[0].status)"

DNS is the Cloud DNS public zone `heliosian-com` in the `heliosian` project, which the registrar, Namecheap, delegates to. The zone carries a wildcard `CNAME ghs.googlehosted.com.` record, `*`, so that every subdomain resolves without a record of its own and a new mapping needs nothing in the zone; the apex, which cannot be a CNAME, and cannot be a Cloud DNS `ALIAS` either since the zone is signed, holds A and AAAA records for the eight fixed addresses Cloud Run prescribes for its apex mapping, which the mapping itself reports:

    gcloud beta run domain-mappings describe --domain heliosian.com --region us-west1 --project heliosian --format "yaml(status.resourceRecords)"

Cloud Run routes by hostname at Google's front end, so any of Google's addresses would serve, and certificate issuance only needs the challenge to be reachable; the apex holds the eight it names. Nothing under `heliosian.com` points anywhere but Google: development runs under `heliosiandev.com`, a domain of its own whose apex and `*` records answer loopback (`docs/dev.md`), so that production's cookies, scoped to `heliosian.com`, never reach a name a developer's machine answers. The zone is the record of what is set,

    gcloud dns record-sets list --zone heliosian-com --project heliosian

and what the world resolves right now is

    dig +short CNAME who.heliosian.com
    dig +short heliosian.com
    dig +short who.heliosiandev.com

the first answering `ghs.googlehosted.com.`, the second the apex addresses, the last `127.0.0.1`. Google provisions and renews each certificate once its name resolves, retrying on an hourly poll, so a fresh mapping can take up to an hour to show as provisioned.

The zone is DNSSEC-signed: Cloud DNS holds the keys and rolls the zone-signing key on its own, and `gcloud dns managed-zones describe heliosian-com --project heliosian` shows the state under `dnssecConfig`. The chain of trust is the DS record at the registrar, on Namecheap's Advanced DNS page under DNSSEC, whose value is the zone's key-signing key:

    gcloud dns dns-keys describe 0 --zone heliosian-com --project heliosian --format "value(ds_record())"

Whether the world validates the zone is the `ad` flag on `dig +dnssec heliosian.com @8.8.8.8`. The DS has to leave the registrar, and its TTL pass, before the nameservers change or signing turns off: a DS left behind makes every validating resolver refuse the whole domain, web and mail alike. Helios When answers under three labels, `calendar`, `cal` and `when`, so it takes three mappings, and its personal feed addresses (`/open/feed/…`) are fetched by calendar apps with no session, so nothing in front of the service may demand one.

## Logs

The server writes one JSON object per line to stdout (`internal/logging`), and Cloud Run's agent turns each into a structured entry: `severity` and `message` are promoted, `httpRequest` is rendered like the request log's own summary, and every other field lands in `jsonPayload`, where it can be filtered on. Every record written while handling a request carries `app` (the app's hostname label), `user` (the signed-in address), and Cloud Run's trace, so the Logs Explorer nests it under the Cloud Run request entry with the same trace. Each request past sign-in also gets one record of its own, `message="request"`, holding method, matched route, status, latency, and user agent. The matched route keeps bearer tokens and query values out of the server's own request record. Each batch posted to `POST /api/q` gets one record, `message="write"`, once it parses and before it runs, holding the `viewer` it runs as, the `system` reader it runs as when one does, and how many edits it holds (`writes`), so a batch the policies then refuse is logged too; a batch through Helios MCP logs `mcp: write` after it runs, with its `error` when it failed. What committed edits changed is in the sheet's `CHANGES` tab (`docs/storage.md`, Change log). While a super admin is in Spoof Mode (`docs/toolbar.md`) every record of theirs carries `as`, the person they are viewing as, beside their own `user`.

Queries that answer the usual questions, in Logs Explorer with the service selected or with `gcloud logging read`:

    jsonPayload.user="someone@heliosschool.org"
    severity>=ERROR
    jsonPayload.app="team" AND jsonPayload.message="write"
    httpRequest.status>=500
    trace="projects/heliosian/traces/<trace id>"
    jsonPayload.message="csp violation"

The last is a browser reporting what the content security policy (`policy` in `internal/app/csp.go`) blocked on a page: the page's origin, the directive, the blocked origin, the source origin and line. The report leaves paths, queries and script samples out of the log. A run of them after a deploy is the first sign a change reached for something the policy does not name.

Local development installs the same records over a text handler on stderr, so the dev server's output shows the same fields in `key=value` form.

## Verifying a deploy

A push to main builds and deploys; the build appears a half minute or so after the push. Waiting for the build of one commit to finish, and its outcome:

    timeout 540 bash -c 'f="substitutions.COMMIT_SHA:<sha>*"; until [ -n "$(gcloud builds list --region us-west1 --project heliosian --filter "$f AND status!=QUEUED AND status!=WORKING" --format "value(id)")" ]; do sleep 20; done; gcloud builds list --region us-west1 --project heliosian --filter "$f"'

The revisions, newest first, with which one takes traffic:

    gcloud run revisions list --service heliosian --region us-west1 --project heliosian --limit 3

What one revision logged at error or worse - the new one, or the old one since the push, with `AND timestamp>="<push time>"`:

    gcloud logging read 'resource.type="cloud_run_revision" AND resource.labels.revision_name="<revision>" AND severity>=ERROR' --project heliosian --limit 40 --format "value(timestamp,severity,jsonPayload.message,jsonPayload.error)"

The startup log (Cloud Run → Logs, or `gcloud logging read`) shows the full boot sequence: a `loaded data sheet` line for each sheet, with each of its tables' row counts and how long it took, then search's `search: read the index` and first `search: indexed` (production holds off listening until search has loaded every entry and trained its cells, so it never answers from an empty index), then `listening`; the boot time is the span from the instance's first line to that one. The workers start once the refresh thirty seconds after that is in (`reading again for the previous revision's last writes`), and `geocode: placed family addresses` then follows whenever a family's address had no `GEOCODE` row, off the startup path. The periodic refreshes log the same `loaded data sheet` lines, and `refreshed`, without a `listening`, so a boot is the run that ends in one. When the most recent boot happened:

    gcloud logging read 'resource.type="cloud_run_revision" AND resource.labels.service_name="heliosian" AND jsonPayload.message="listening"' --project heliosian --freshness 7d --limit 1 --format "value(timestamp)"

and its whole sequence, over the minute leading up to that time:

    gcloud logging read 'resource.type="cloud_run_revision" AND resource.labels.service_name="heliosian" AND timestamp>="<a minute before>" AND timestamp<="<that time>" AND (jsonPayload.message:"loaded data sheet" OR jsonPayload.message:"search:" OR jsonPayload.message:"geocode:" OR jsonPayload.message="listening")' --project heliosian --order asc --format "value(timestamp,jsonPayload)"

After any deploy, an existing session should still work — if everyone got signed out, `SESSION_KEY` stopped reaching the server.
