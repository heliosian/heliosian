package main

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	"heliosian/internal/app"
	"heliosian/internal/blob"
	"heliosian/internal/claude"
	"heliosian/internal/data"
	"heliosian/internal/db"
	"heliosian/internal/hosts"
	"heliosian/internal/logging"
	"heliosian/internal/parallel"
	"heliosian/internal/spreadsheets"
)

const (
	systemTokens    = 250
	outputTokens    = 250
	inputDollars    = 2.0
	outputDollars   = 10.0
	charsPerToken   = 4
	existsParallels = 16
)

func main() {
	sheet, err := data.NewSheet(spreadsheets.IDs(spreadsheets.All))
	if err != nil {
		logging.Fatal("sheet source", "error", err)
	}
	s, err := db.NewStore(sheet, nil, db.NewSearchIndex(), hosts.Origin(app.Domain))
	if err != nil {
		logging.Fatal("load the data sheets", "error", err)
	}
	bucket, err := blob.Open(blob.MediaBucket)
	if err != nil {
		logging.Fatal("media bucket", "error", err)
	}
	m := s.Model()
	texts, err := db.SearchTexts(context.Background(), m, bucket, map[string]string{})
	if err != nil {
		logging.Fatal("read the extracts", "error", err)
	}
	rows := m.SearchInputs(texts)
	inputs := map[string]string{}
	tables := map[string]map[string]bool{}
	for _, r := range rows {
		inputs[r.Object] = r.Input
		if tables[r.Table] == nil {
			tables[r.Table] = map[string]bool{}
		}
		tables[r.Table][r.Object] = true
	}
	objects := []string{}
	for object := range inputs {
		objects = append(objects, object)
	}
	slices.Sort(objects)
	held := parallel.Run(objects, existsParallels, func(object string) (bool, error) {
		return bucket.Exists(context.Background(), object)
	})
	missing, chars := 0, 0
	byTable := map[string]int{}
	for _, result := range held {
		object := result.Input
		if result.Err != nil {
			logging.Fatal("look for an object", "object", object, "error", result.Err)
		}
		if result.Value {
			continue
		}
		missing++
		chars += len(inputs[object])
		for table, set := range tables {
			if set[object] {
				byTable[table]++
			}
		}
	}
	in := missing*systemTokens + chars/charsPerToken
	out := missing * outputTokens
	dollars := float64(in)*inputDollars/1e6 + float64(out)*outputDollars/1e6
	slog.Info("search inputs", "rows", len(rows), "distinct", len(objects), "in_bucket", len(objects)-missing, "to_make", missing, "by_table", byTable)
	slog.Info("claude estimate", "model", claude.SearchSummaryModel, "input_tokens", in, "output_tokens", out, "output_per_row_with_thinking", outputTokens, "dollars", fmt.Sprintf("%.2f", dollars))
	slog.Info("vertex estimate", "tokens_to_embed", chars/charsPerToken)
}
