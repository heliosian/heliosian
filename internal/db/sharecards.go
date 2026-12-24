package db

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"heliosian/internal/blob"
	"heliosian/internal/sharecard"
	"heliosian/internal/store"
)

func (m *Model) contentPicture(ctx context.Context, bucket *blob.Bucket, content string) sharecard.Picture {
	return sharecard.Picture{Name: content, Load: func() ([]byte, error) {
		data, _, err := m.contentBytes(ctx, bucket, content)
		return data, err
	}}
}

func (m *Model) cardPicture(ctx context.Context, bucket *blob.Bucket, app string, g store.Row, content string) sharecard.Picture {
	picture := m.contentPicture(ctx, bucket, content)
	read := picture.Load
	picture.Load = func() ([]byte, error) {
		data, err := read()
		if err != nil && !errors.Is(err, blob.ErrNotFound) {
			slog.ErrorContext(ctx, app+": read a share card's picture", "group", g["id"], "name", content, "error", err)
		}
		return data, nil
	}
	return picture
}

func whenCardLines(day, hours, location string) []sharecard.Line {
	return []sharecard.Line{{Icon: "calendar", Text: day}, {Icon: "clock", Text: hours}, {Icon: "pin", Text: location}}
}

func eventBlurb(g store.Row) string {
	parts := []string{}
	for _, s := range []string{whenText(g), whereWords(g), blurb(g["description"])} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, " — ")
}
