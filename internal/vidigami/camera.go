package vidigami

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"regexp"
	"time"
)

const (
	photoStart = 64 << 10
	videoStart = 200 << 10
	videoEnd   = 400 << 10
)

func (c *Client) cameraTime(ctx context.Context, photo item) (time.Time, error) {
	if !photo.video {
		start, err := c.part(ctx, photo, fmt.Sprintf("bytes=0-%d", photoStart-1), photoStart)
		return photoTime(start), err
	}
	start, err := c.part(ctx, photo, fmt.Sprintf("bytes=0-%d", videoStart-1), videoStart)
	if taken := videoTime(start); err != nil || !taken.IsZero() {
		return taken, err
	}
	end, err := c.part(ctx, photo, fmt.Sprintf("bytes=-%d", videoEnd), videoEnd)
	return videoTime(end), err
}

func (c *Client) part(ctx context.Context, photo item, part string, most int64) ([]byte, error) {
	response, err := c.file(ctx, photo, part)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	return io.ReadAll(io.LimitReader(response.Body, most))
}

// A time counts only beside its zone (0x9011): a phone, whose clock sets itself, writes that, and a camera somebody has to set often doesn't.
func photoTime(file []byte) time.Time {
	_, exif, _ := bytes.Cut(file, []byte("Exif\x00\x00"))
	if len(exif) < 8 {
		return time.Time{}
	}
	var order binary.ByteOrder = binary.BigEndian
	if exif[0] == 'I' {
		order = binary.LittleEndian
	}
	details := exifField(exif, order, order.Uint32(exif[4:]), 0x8769)
	if details == nil {
		return time.Time{}
	}
	text := exifField(exif, order, order.Uint32(details[8:]), 0x9003)
	zone := exifField(exif, order, order.Uint32(details[8:]), 0x9011)
	if text == nil || zone == nil {
		return time.Time{}
	}
	const layout = "2006:01:02 15:04:05"
	at := uint64(order.Uint32(text[8:]))
	if at+uint64(len(layout)) > uint64(len(exif)) {
		return time.Time{}
	}
	taken, _ := time.Parse(layout, string(exif[at:at+uint64(len(layout))]))
	return taken
}

func exifField(exif []byte, order binary.ByteOrder, at uint32, tag uint16) []byte {
	if uint64(at)+2 > uint64(len(exif)) {
		return nil
	}
	rest := exif[at+2:]
	for range order.Uint16(exif[at:]) {
		if len(rest) < 12 {
			return nil
		}
		if order.Uint16(rest) == tag {
			return rest[:12]
		}
		rest = rest[12:]
	}
	return nil
}

var filmed = regexp.MustCompile(`(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d)[+-]\d{4}`)

func videoTime(file []byte) time.Time {
	found := filmed.FindSubmatch(file)
	if found == nil {
		return time.Time{}
	}
	taken, _ := time.Parse("2006-01-02T15:04:05", string(found[1]))
	return taken
}
