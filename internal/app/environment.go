package app

import (
	"context"
	"os"

	cloudbuild "google.golang.org/api/cloudbuild/v1"
	run "google.golang.org/api/run/v2"

	"heliosian/internal/env"
	"heliosian/internal/feedback"
	"heliosian/internal/imagesearch"
	"heliosian/internal/logging"
	"heliosian/internal/mail"
	"heliosian/internal/ops"
	"heliosian/internal/vidigami"
)

const (
	mailFrom          = "HCA-Team <team@loop.heliosian.com>"
	birthdayMailFrom  = "Helios Staff Birthdays <birthday@reply.heliosian.com>"
	feedbackBase      = "https://heliosian.com"
	calendarMailFrom  = "Helios When <when@reply.heliosian.com>"
	calendarReplyTo   = "Helios When <when@reply.heliosian.com>"
	celebrateMailFrom = "Helios Celebrate <celebrate@reply.heliosian.com>"
)

func githubApp() *feedback.GitHubApp {
	app, err := feedback.NewGitHubApp(env.Required("GITHUB_APP_ID"), env.Required("GITHUB_APP_KEY"))
	if err != nil {
		logging.Fatal("read the github app key", "error", err)
	}
	return app
}

const runtimeAccount = "directory@heliosian.iam.gserviceaccount.com"

func OpsDeps(github *feedback.GitHubApp, adminKey string) ops.Deps {
	builds, err := cloudbuild.NewService(context.Background())
	if err != nil {
		logging.Fatal("cloud build client", "error", err)
	}
	runs, err := run.NewService(context.Background())
	if err != nil {
		logging.Fatal("cloud run client", "error", err)
	}
	return ops.Deps{GitHub: github, Builds: builds, Run: runs, AdminKey: adminKey}
}

func Vidigami(school string) *vidigami.Client {
	if school == "" {
		return nil
	}
	read, err := vidigami.ParseSchool(school)
	if err != nil {
		logging.Fatal("read the vidigami school", "error", err)
	}
	secret, err := vidigami.OpenSecret(context.Background())
	if err != nil {
		logging.Fatal("secret manager client", "error", err)
	}
	return vidigami.New(read, secret)
}

type CalendarMail struct {
	Sender  *mail.Mailgun
	ReplyTo string
}

func calendarMail() CalendarMail {
	return CalendarMail{Sender: newMailer(calendarMailFrom), ReplyTo: calendarReplyTo}
}

func mailgunKey() string {
	return env.Required("MAILGUN_KEY")
}

func mailgunSigningKey() string {
	return env.Required("MAILGUN_WEBHOOK_KEY")
}

func newMailer(from string) *mail.Mailgun {
	return mail.NewMailgun(mailgunKey(), from)
}

func ImageSearchKeys() imagesearch.Search {
	return imagesearch.Search{
		Unsplash: os.Getenv("UNSPLASH_KEY"),
		Pexels:   os.Getenv("PEXELS_KEY"),
		Pixabay:  os.Getenv("PIXABAY_KEY"),
	}
}
