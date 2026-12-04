package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"heliosian/internal/env"
	"heliosian/internal/logging"
	"heliosian/internal/qclient"
)

func run(dir string, args ...string) error {
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func main() {
	dryRun := flag.Bool("dry-run", false, "print the batch the import would send, and send nothing")
	flag.Parse()

	signedIn, err := qclient.SignedIn(qclient.ImportMode, "")
	if err != nil {
		logging.Fatal("sign in", "error", err)
	}
	c := client{signedIn}
	anthropicKey := env.Required("ANTHROPIC_API_KEY")
	exporter := env.Required("VCEXPORT")
	website := env.Required("WEBEXPORT")
	out, err := os.MkdirTemp("", "vcexport")
	if err != nil {
		logging.Fatal("create the output directory", "error", err)
	}
	err = importData(c, anthropicKey, exporter, website, out, *dryRun)
	if rmErr := os.RemoveAll(out); rmErr != nil {
		logging.Fatal("remove the export", "dir", out, "error", rmErr)
	}
	if err != nil {
		logging.Fatal("import", "error", err)
	}
}

func importData(c client, anthropicKey, exporter, website, out string, dryRun bool) error {
	slog.Info("exporting from veracross", "into", out)
	if err := run(exporter, "go", "run", ".", "--out", out); err != nil {
		return fmt.Errorf("veracross export: %w", err)
	}
	slog.Info("exporting the school website", "into", out)
	if err := run(website, "go", "run", ".", "--out", out); err != nil {
		return fmt.Errorf("website export: %w", err)
	}
	link, err := os.ReadFile(filepath.Join(out, "School Calendar URL.txt"))
	if err != nil {
		return fmt.Errorf("read the school calendar link from the website export: %w", err)
	}
	calendarURL := strings.TrimSpace(string(link))
	if calendarURL == "" {
		return fmt.Errorf("the website export's school calendar link is empty")
	}
	if err := importDirectory(c, out, dryRun); err != nil {
		return fmt.Errorf("directory import: %w", err)
	}
	if err := importCalendar(c, anthropicKey, calendarURL, dryRun); err != nil {
		return fmt.Errorf("calendar import: %w", err)
	}
	return nil
}

func importDirectory(c client, out string, dryRun bool) error {
	updates, err := readUpdates(out)
	if err != nil {
		return fmt.Errorf("read classroom updates: %w", err)
	}
	x, err := readExport(out)
	if err != nil {
		return fmt.Errorf("read the export: %w", err)
	}
	p, err := planned(c, x)
	if err != nil {
		return fmt.Errorf("plan the import: %w", err)
	}
	uploads, err := c.updatePlan(updates, p.groups)
	if err != nil {
		return fmt.Errorf("plan classroom updates: %w", err)
	}
	attrs := []any{"writes", len(p.batch), "classroom updates", len(uploads)}
	for _, k := range slices.Sorted(maps.Keys(p.counts)) {
		attrs = append(attrs, k, p.counts[k])
	}
	slog.Info("planned", attrs...)
	if dryRun {
		portraits, err := p.portraits()
		if err != nil {
			return fmt.Errorf("read the photos: %w", err)
		}
		slog.Info("photos to add", "photos", len(portraits))
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{"batch": p.batch, "classroom_updates": uploads})
	}
	added, err := apply(c, x, p)
	if err != nil {
		return err
	}
	slog.Info("photos added", "photos", added)
	groups, _, err := c.table("GROUP")
	if err != nil {
		return err
	}
	uploads, err = c.updatePlan(updates, groups)
	if err != nil {
		return err
	}
	for _, upload := range uploads {
		if err := c.addUpdate(upload); err != nil {
			return fmt.Errorf("import classroom update for %s: %w", upload.Classroom, err)
		}
	}
	return nil
}

func planned(c client, x *export) (*planner, error) {
	st, err := c.read()
	if err != nil {
		return nil, err
	}
	return plan(x, st)
}

func apply(c client, x *export, p *planner) (int, error) {
	if len(p.batch) > 0 {
		written, err := c.write(p.batch)
		if err != nil {
			return 0, err
		}
		slog.Info("written", "writes", len(written))
		if p, err = planned(c, x); err != nil {
			return 0, err
		}
		if len(p.batch) > 0 {
			return 0, fmt.Errorf("after writing, a fresh plan still has %d writes", len(p.batch))
		}
	}
	portraits, err := p.portraits()
	if err != nil {
		return 0, err
	}
	for _, photo := range portraits {
		if err := c.addPhoto(photo); err != nil {
			return 0, err
		}
	}
	return len(portraits), nil
}
