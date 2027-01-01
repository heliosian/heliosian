package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"heliosian/internal/access"
	"heliosian/internal/app"
	"heliosian/internal/artifacts"
	"heliosian/internal/ask"
	"heliosian/internal/auth"
	"heliosian/internal/blob"
	"heliosian/internal/capture"
	"heliosian/internal/claude"
	"heliosian/internal/data"
	"heliosian/internal/db"
	"heliosian/internal/describe"
	"heliosian/internal/devcache"
	"heliosian/internal/devtls"
	"heliosian/internal/env"
	"heliosian/internal/feedback"
	"heliosian/internal/geocode"
	"heliosian/internal/googlephotos"
	"heliosian/internal/intercept"
	"heliosian/internal/logging"
	"heliosian/internal/mail"
	"heliosian/internal/ops"
	"heliosian/internal/spreadsheets"
	"heliosian/internal/stripe"
	"heliosian/internal/vidigami"
)

const (
	logPath      = "local/heliosian-server.log"
	mailDir      = "local/mail"
	snapshotRoot = "local/snapshot"
)

const sampleUser = "jordan.whitfield@heliosschool.org"

func main() {
	real := flag.Bool("real", false, "serve the production assembly in the foreground")
	detach := flag.Bool("detach", false, "launch --real in the background with a log file")
	capturePath := flag.String("capture", "", "serve sample data in-process, capture this url (on any app's local hostname) as a PNG, and exit")
	out := flag.String("out", "local/screenshots/capture.png", "output png path for --capture")
	wait := flag.String("wait", "body", "css selector that must be visible before capturing, for --capture")
	width := flag.Int("width", 1280, "viewport width for --capture")
	height := flag.Int("height", 800, "viewport height for --capture")
	click := flag.String("click", "", "css selectors to click once --wait is visible, separated by |, for --capture")
	settle := flag.Duration("settle", 0, "how long to wait after the last click before capturing, for --capture")
	as := flag.String("as", "", "view as this directory address through Spoof Mode, for --capture")
	snapshot := flag.Bool("snapshot", false, "serve the snapshot tools/snapshot took under "+snapshotRoot+", disconnected: writes stay in memory and the media bucket is read but never written")
	email := flag.String("email", "", "the directory address to sign in as: anyone the sample's directory lists (the sample parent when left out), or, with --snapshot, the snapshot's")
	visitor := flag.Bool("visitor", false, "serve or capture the sample data signed out, as a visitor sees the apps open to visitors")
	run := flag.Bool("run", false, "start the server the other flags pick, run the command written after the flags against it, shut the server down, and exit with the command's status")
	flag.Parse()
	slog.SetDefault(logging.Console())

	switch {
	case *run:
		if flag.NArg() == 0 {
			logging.Fatal("--run needs a command after the flags")
		}
		slog.SetDefault(logging.File(serverLog()))
		fmt.Printf("log: %s\n", logPath)
		server, s := chosen(*real, *snapshot, *email)
		status := 0
		serving(server, s, func() {
			cmd := exec.Command(flag.Arg(0), flag.Args()[1:]...)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			err := cmd.Run()
			var exit *exec.ExitError
			switch {
			case err == nil:
			case errors.As(err, &exit):
				status = exit.ExitCode()
			default:
				logging.Fatal("run the command", "error", err)
			}
		})
		os.Exit(status)
	case *detach:
		detachReal()
	case *capturePath != "":
		user := cmp.Or(*email, sampleUser)
		if *visitor {
			user = ""
		}
		cookie := "heliosian-quan-shown=1"
		if *as != "" {
			cookie += "; spoof=" + auth.SpoofToken([]byte("sample"), user, *as, time.Now().Add(time.Hour))
		}
		captureOnce(capture.Options{URL: *capturePath, Wait: *wait, Width: *width, Height: *height, Cookie: cookie, Click: *click, Settle: *settle}, *out, user)
	case *visitor:
		app.Serve(sampleServer(""))
	default:
		app.Serve(chosen(*real, *snapshot, *email))
	}
}

func chosen(real, snapshot bool, email string) (*http.Server, *db.Store) {
	switch {
	case snapshot:
		if email == "" {
			logging.Fatal("--snapshot needs --email, the directory address to sign in as")
		}
		return snapshotServer(email)
	case real:
		devcache.Install()
		return localTLS(app.Production(app.DevDomain, app.DevDomain+":"+app.Port()))
	}
	return sampleServer(cmp.Or(email, sampleUser))
}

func sampleServer(user string) (*http.Server, *db.Store) {
	intercept.GoogleLogin("local/google")
	bucket := blob.NewMemoryBucket()
	fillSampleBucket(bucket)
	core := localCore(&data.Dir{Root: "sampledata"}, bucket)
	readyTheGala(core.Data)
	slog.Info("serving sample data", "as", user)
	return localServer(core, user)
}

const (
	sampleParent    = "per00000000002"
	sampleGala      = "grp00000009101"
	sampleGalaHosts = "grp00000009102"
)

var sampleParentsGalaAnswers = []string{"mem00000009311", "mem00000009312"}

func readyTheGala(s *db.Store) {
	edits := []db.Edit{{Insert: "MEMBER", Row: map[string]any{"group": sampleGalaHosts, "person": sampleParent, "member": "yes"}}}
	for _, id := range sampleParentsGalaAnswers {
		edits = append(edits, db.Edit{Delete: id})
	}
	for _, q := range []map[string]any{
		{"order": "i", "text": "Any dietary needs we should know about?", "kind": "text", "asked": "adults", "going_only": true},
		{"order": "j", "text": "Will your child be joining Space Cadets (our kids' activity room)?", "kind": "yes_no", "asked": "kids", "required": true, "going_only": true},
		{"order": "k", "text": "Can your family help set up the hall?", "kind": "yes_no", "asked": "household", "going_only": true},
	} {
		q["group"] = sampleGala
		edits = append(edits, db.Edit{Insert: "QUESTION", Row: q})
	}
	for _, sold := range []map[string]any{
		{"kind": "ticket", "name": "Adult", "price": "75", "ages": "adults", "order": "a"},
		{"kind": "ticket", "name": "Childcare", "price": "20", "ages": "kids", "order": "b"},
		{"kind": "ticket", "name": "Staff", "ages": "adults", "order": "c"},
		{"kind": "item", "name": "Cover a staff ticket", "price": "75", "order": "d"},
		{"kind": "item", "name": "Donation", "pricing": "suggested", "order": "e"},
		{"kind": "item", "name": "Friend", "price": "50", "per_person": "1", "order": "f"},
		{"kind": "item", "name": "Sponsor", "price": "250", "per_person": "1", "description": "Art supplies for a classroom", "order": "g"},
	} {
		sold["parent"], sold["status"] = sampleGala, "open"
		edits = append(edits, db.Edit{Insert: "GROUP", Row: sold})
	}
	if _, err := db.Write(context.Background(), s, access.System("sample"), db.Env{System: "sample", Now: time.Now()}, db.Batch{Batch: edits}); err != nil {
		logging.Fatal("make the sample parent a host of the gala with no answers yet", "error", err)
	}
}

func snapshotServer(email string) (*http.Server, *db.Store) {
	devcache.Install()
	base, err := blob.Open(blob.MediaBucket)
	if err != nil {
		logging.Fatal("media bucket", "error", err)
	}
	core := localCore(&data.Dir{Root: snapshotRoot}, blob.Overlay(base))
	slog.Info("serving the snapshot, disconnected", "dir", snapshotRoot, "as", email)
	return localServer(core, email)
}

func localCore(dir *data.Dir, bucket *blob.Bucket) *app.Core {
	intercept.Install(mail.Host, intercept.Mail(mailDir))
	intercept.Install(intercept.ClaudeHost, intercept.Claude())
	intercept.Install(intercept.GeocodeHost, intercept.Geocode())
	intercept.Install(intercept.PlacesHost, intercept.Places())
	intercept.Install(intercept.VertexHost, intercept.Vertex())
	intercept.Install(intercept.GitHubHost, intercept.GitHub())
	intercept.Install(intercept.CloudBuildHost, intercept.CloudBuild())
	intercept.Install(intercept.CloudRunHost, intercept.CloudRun())
	accounts, picker := intercept.Photos()
	intercept.Install(googlephotos.AccountsHost, accounts)
	intercept.Install(googlephotos.Host, picker)
	school, tokenKey := sampleVidigami()
	intercept.Install(stripe.Host, intercept.Stripe("https://celebrate."+app.DevDomain+":"+app.Port()+db.StripeHookPath, "sample"))
	githubKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		logging.Fatal("sample github app key", "error", err)
	}
	embedder, err := artifacts.NewVertex()
	if err != nil {
		logging.Fatal("vertex embedder", "error", err)
	}
	core := app.NewCore(app.Config{
		Domain:        app.DevDomain + ":" + app.Port(),
		Source:        dir,
		Writer:        dir,
		Geocoder:      geocode.New("sample"),
		Bucket:        bucket,
		ChatKey:       []byte("sample"),
		AccessKey:     []byte("sample"),
		SessionKey:    []byte("sample"),
		LoginClientID: "sample",
		BrowserKey:    os.Getenv("GOOGLE_MAPS_BROWSER_KEY"),
		ImageSearch:   app.ImageSearchKeys(),
		Describer:     describe.New("sample", claude.NewLimiter()),
		Mail:          mail.NewMailgun("sample", "HCA-Team <hca@example.org>"),
		CelebrateMail: mail.NewMailgun("sample", "Helios Celebrate <celebrate@example.org>"),
		CalendarMail:  app.CalendarMail{Sender: mail.NewMailgun("sample", "Helios When <when@example.org>"), ReplyTo: "Helios When <rsvp@reply.example.org>"},
		MailHookKey:   "sample",
		BirthdayMail:  mail.NewMailgun("sample", "Helios Staff Birthdays <birthday@example.org>"),
		FeedbackBase:  "https://home.heliosiandev.com:" + app.Port(),
		Asker:         ask.NewClaude("sample"),
		Embedder:      embedder,
		Composer:      db.NewComposer("sample", claude.NewLimiter()),
		Ops:           app.OpsDeps(&feedback.GitHubApp{ID: "sample", PrivateKey: githubKey}, "sample"),
		Hooks:         ops.Hooks{GitHubSecret: []byte("sample"), Audience: "https://admin." + app.DevDomain + ":" + app.Port() + ops.BuildHookPath, PushAccount: "sample@example.org"},
		Stripe:        &stripe.Client{Key: "sample", WebhookSecret: "sample"},
		Photos:        &googlephotos.Client{ClientID: "sample"},
		Vidigami:      app.Vidigami(school),
		VidigamiKey:   tokenKey,
	})
	core.Data.Refresh()
	core.Search.StartMaking("sample")
	db.StartWarmer(core.Data)
	db.StartIdleWorkers(core.Data)
	go func() {
		<-core.Settled
		core.Pictures.Start()
		core.ListMail.Start()
		core.Invites.Start()
	}()
	return core
}

const sampleTokenKey = "sample-key-for-sending-vidigami-tokens"

func sampleVidigami() (school, tokenKey string) {
	text, err := json.Marshal(intercept.SampleSchool)
	if err != nil {
		logging.Fatal("the sample vidigami school", "error", err)
	}
	api, media := intercept.Vidigami()
	intercept.Install(vidigami.APIHost, api)
	intercept.Install(vidigami.MediaHost, media)
	intercept.Install(intercept.SecretManagerHost, intercept.SecretManager(vidigami.SecretName, `{"token": "`+intercept.SampleVidigamiToken+`"}`))
	return string(text), sampleTokenKey
}

func localServer(core *app.Core, user string) (*http.Server, *db.Store) {
	signIn := auth.New(app.DevDomain, "", []byte("sample"), auth.Login{}, core.SignedIn, []string{auth.OptInPath}, core.Sessions)
	signIn.Spoof = core.Spoof
	for _, m := range core.Muxes() {
		m.Handle("POST /auth/logout", http.RedirectHandler("/", http.StatusSeeOther))
		signIn.RegisterSpoof(m)
	}
	return localTLS(app.Server(app.DevDomain, core.Handlers(func(key string, next http.Handler) http.Handler {
		if user == "" {
			gate := auth.New(app.DevDomain, "", []byte("sample"), auth.Login{}, core.SignedIn, []string{auth.OptInPath}, core.Sessions)
			gate.Visitors = core.VisitorsOf(key)
			return gate.Wrap(next)
		}
		return signIn.Fixed(user, next)
	}), core.Aliased()), core.Data)
}

func fillSampleBucket(bucket *blob.Bucket) {
	if err := bucket.FillFrom("sampledata/bucket"); err != nil {
		logging.Fatal("fill the sample bucket", "error", err)
	}
}

func localTLS(server *http.Server, s *db.Store) (*http.Server, *db.Store) {
	server.TLSConfig = &tls.Config{Certificates: []tls.Certificate{devtls.Certificate(app.DevDomain)}}
	return server, s
}

func detachReal() {
	env.Required("SESSION_KEY")
	spreadsheets.IDs(spreadsheets.All)

	logFile := serverLog()
	self, err := os.Executable()
	if err != nil {
		logging.Fatal("resolve own binary", "error", err)
	}
	cmd := exec.Command(self, "--real")
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		logging.Fatal("start server", "error", err)
	}

	fmt.Printf("log: %s\n", logPath)
	fmt.Printf("stop with: kill -- -%d\n", cmd.Process.Pid)
}

func serverLog() *os.File {
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		logging.Fatal("create local directory", "error", err)
	}
	logFile, err := os.Create(logPath)
	if err != nil {
		logging.Fatal("create server log", "error", err)
	}
	return logFile
}

func captureOnce(opts capture.Options, out, user string) {
	var png []byte
	var captureErr error
	server, s := sampleServer(user)
	serving(server, s, func() {
		png, captureErr = capture.PNG(opts)
	})
	if captureErr != nil {
		logging.Fatal("capture", "error", captureErr)
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		logging.Fatal("create output dir", "error", err)
	}
	if err := os.WriteFile(out, png, 0o644); err != nil {
		logging.Fatal("write capture", "out", out, "error", err)
	}
	slog.Info("captured", "url", opts.URL, "out", out)
}

func serving(server *http.Server, s *db.Store, work func()) {
	served := make(chan error, 1)
	go func() {
		served <- app.ListenAndServe(server)
	}()
	base := "https://who.heliosiandev.com:" + app.Port()
	probe := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	ready := false
	for range 100 {
		select {
		case err := <-served:
			logging.Fatal("server", "error", err)
		default:
		}
		resp, err := probe.Get(base + "/people")
		if err == nil {
			resp.Body.Close()
			ready = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !ready {
		logging.Fatal("server did not become ready", "base", base)
	}

	work()
	if err := server.Shutdown(context.Background()); err != nil {
		slog.Error("shutdown", "error", err)
	}
	<-served
	<-s.Drain()
}
