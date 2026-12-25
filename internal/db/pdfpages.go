package db

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/filter"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

const (
	pdfRangePages = 20
	pdfRangeBytes = 16 << 20
	pdfObjects    = 200_000
	pdfPacked     = 16 << 20
	pdfSteps      = 2_000_000
)

type pageRange struct {
	first, last int
	body        []byte
}

type pdfPages struct {
	ctx *model.Context
}

// pdfcpu asks its context whether to stop at each object, dictionary key and object a stream lists, so counting the
// asks bounds what a few bytes can list.
type pdfReading struct {
	context.Context
	steps int
}

func (r *pdfReading) Err() error {
	if r.steps++; r.steps > pdfSteps {
		return fmt.Errorf("the pdf takes more than %d steps to read", pdfSteps)
	}
	return r.Context.Err()
}

func readPDFPages(c context.Context, raw []byte) (pdfPages, error) {
	// pdfcpu holds a file without an index to no limit, so what its text says it holds is counted first: obj and endobj.
	if bytes.Count(raw, []byte("obj")) > 2*pdfObjects {
		return pdfPages{}, fmt.Errorf("the pdf holds more than %d objects", pdfObjects)
	}
	conf := model.NewDefaultConfiguration()
	conf.Cmd = model.EXTRACTPAGES
	conf.Limits.MaxObjectCount = pdfObjects
	conf.Limits.MaxDecodeBytes = pdfPacked
	ctx, err := api.ReadContext(&pdfReading{Context: c}, bytes.NewReader(raw), conf)
	if err != nil {
		return pdfPages{}, fmt.Errorf("read the pdf's pages: %w", err)
	}
	if err := unpacksWithin(ctx, pdfPacked); err != nil {
		return pdfPages{}, err
	}
	if err := ctx.EnsurePageCount(); err != nil {
		return pdfPages{}, fmt.Errorf("read the pdf's pages: %w", err)
	}
	if objects := len(ctx.Table); objects > pdfObjects || ctx.PageCount > objects {
		return pdfPages{}, fmt.Errorf("the pdf claims %d pages and holds %d objects", ctx.PageCount, objects)
	}
	return pdfPages{ctx: ctx}, nil
}

// unpacksWithin counts what pdfcpu doesn't sum. Reaching one object unpacks and keeps its whole stream, whatever else is
// in it, and each entry naming an object parses it again into many times its size, so streams and objects both count.
// It can't run before pdfcpu's read, which unpacks a stream itself when another's /Length is in it, up to 1 GiB in all.
func unpacksWithin(ctx *model.Context, most int) error {
	over := fmt.Errorf("the pdf's compressed objects unpack to more than %d bytes", most)
	left := most
	for _, entry := range ctx.Table {
		stream, ok := entry.Object.(types.ObjectStreamDict)
		if !ok {
			continue
		}
		whole := stream.StreamDict
		whole.Content = nil
		if err := whole.DecodeWithLimit(int64(max(left, 1))); errors.Is(err, filter.ErrDecodeLimitExceeded) {
			return over
		} else if err != nil {
			return fmt.Errorf("read the pdf's pages: %w", err)
		}
		if left -= len(whole.Content); left < 0 {
			return over
		}
	}
	left = most
	for _, entry := range ctx.Table {
		object, ok := entry.Object.(types.LazyObjectStreamObject)
		if !ok {
			continue
		}
		data, err := object.GetData()
		if err != nil {
			return fmt.Errorf("read the pdf's pages: %w", err)
		}
		if left -= len(data); left < 0 {
			return over
		}
	}
	return nil
}

func (p pdfPages) write(c context.Context, first, last int) ([]byte, error) {
	pages := []int{}
	for n := first; n <= last; n++ {
		pages = append(pages, n)
	}
	out, err := pdfcpu.ExtractPages(c, p.ctx, pages, false)
	if err != nil {
		return nil, fmt.Errorf("pages %d-%d: %w", first, last, err)
	}
	buf := &bytes.Buffer{}
	if err := api.WriteContext(c, out, buf); err != nil {
		return nil, fmt.Errorf("pages %d-%d: %w", first, last, err)
	}
	return buf.Bytes(), nil
}

func (p pdfPages) ranges(c context.Context) ([]pageRange, error) {
	out := []pageRange{}
	for first := 1; first <= p.ctx.PageCount; {
		n := min(pdfRangePages, p.ctx.PageCount-first+1)
		for {
			body, err := p.write(c, first, first+n-1)
			if err != nil {
				return nil, err
			}
			if len(body) <= pdfRangeBytes || n == 1 {
				out = append(out, pageRange{first: first, last: first + n - 1, body: body})
				break
			}
			n = max(1, n*pdfRangeBytes/len(body))
		}
		first += n
	}
	return out, nil
}

func spanName(first, last, total int) string {
	if first == last {
		return fmt.Sprintf("page %d of %d", first, total)
	}
	return fmt.Sprintf("pages %d–%d of %d", first, last, total)
}

func pageChildren(p pdfPages, ranges []pageRange) []extracted {
	out := []extracted{}
	for _, r := range ranges {
		out = append(out, extracted{relation: "pages", body: r.body, mime: pdfType, title: spanName(r.first, r.last, p.ctx.PageCount), firstPage: r.first, lastPage: r.last})
	}
	return out
}
