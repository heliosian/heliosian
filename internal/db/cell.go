package db

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"heliosian/internal/cells"
	"heliosian/internal/store"
)

var (
	wholeNumber = regexp.MustCompile(`^[0-9]+$`)
	money       = regexp.MustCompile(`^[0-9]+(\.[0-9]{1,2})?$`)
	address     = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
)

func (c Column) Check(raw string) error {
	if c.Generated {
		return fmt.Errorf("%s is generated, never stored", c.Name)
	}
	blank := strings.TrimSpace(raw) == ""
	if slices.Contains([]Kind{Enum, Bool, Date, Moment}, c.Kind) {
		blank = raw == ""
	}
	if blank {
		if c.Required {
			return fmt.Errorf("%s is required", c.Name)
		}
		return nil
	}
	if err := c.check(raw); err != nil {
		return fmt.Errorf("%s: %w", c.Name, err)
	}
	return nil
}

func (c Column) check(raw string) error {
	if n := store.CellLength(raw); n > store.CellLimit {
		return fmt.Errorf("%d characters, more than the %d a spreadsheet cell takes", n, store.CellLimit)
	}
	v := strings.TrimSpace(raw)
	switch c.Kind {
	case Text:
		return nil
	case Enum:
		if !slices.Contains(c.ValueNames(), raw) {
			return fmt.Errorf("%q is not one of %s", raw, strings.Join(c.ValueNames(), ", "))
		}
		return nil
	case ID:
		prefix, ok := ParseID(raw)
		if !ok || prefix != c.Prefix {
			return fmt.Errorf("%q is not a %s id", raw, c.Prefix)
		}
		return nil
	case Ref:
		return c.reference(raw)
	case Bool:
		if raw != "Yes" && raw != "No" {
			return fmt.Errorf("%q is not Yes, No, or blank", raw)
		}
		return nil
	case Int:
		if !wholeNumber.MatchString(v) {
			return fmt.Errorf("%q is not a whole number", raw)
		}
		return nil
	case Money:
		if !money.MatchString(v) {
			return fmt.Errorf("%q is not an amount like 12.50", raw)
		}
		return nil
	case Float:
		_, err := strconv.ParseFloat(v, 64)
		return err
	case Date:
		if _, err := time.Parse(time.DateOnly, raw); err != nil {
			return fmt.Errorf("%q is not a date like 2026-09-24", raw)
		}
		return nil
	case Moment:
		_, err := cells.When(raw)
		return err
	case Blob:
		if v != raw {
			return fmt.Errorf("object name %q has surrounding spaces", raw)
		}
		return nil
	case Order:
		return store.CheckKey(v)
	case Email:
		if !address.MatchString(v) {
			return fmt.Errorf("%q is not an email address", raw)
		}
		return nil
	case URL:
		return cells.URL(v, false)
	case Words:
		_, err := searchWords(v)
		return err
	}
	return fmt.Errorf("column kind %d has no check", c.Kind)
}

func (c Column) reference(raw string) error {
	table, ok := TableOf(raw)
	if !ok {
		return fmt.Errorf("%q is not an id", raw)
	}
	if c.Target != "" && table != c.Target {
		return fmt.Errorf("%q is a %s id, not a %s id", raw, table, c.Target)
	}
	return nil
}

func (t Table) Check(row map[string]string) error {
	for _, c := range t.Columns {
		if c.Generated {
			continue
		}
		if err := c.Check(row[c.Name]); err != nil {
			return fmt.Errorf("%s: %w", t.Name, err)
		}
	}
	return nil
}
