package vidigami

import (
	"encoding/binary"
	"testing"
	"time"
)

func photoTaken(order binary.AppendByteOrder, mark, text string, zone uint16) []byte {
	field := func(b []byte, tag, kind uint16, count, value uint32) []byte {
		b = order.AppendUint16(order.AppendUint16(b, tag), kind)
		return order.AppendUint32(order.AppendUint32(b, count), value)
	}
	exif := order.AppendUint32(order.AppendUint16([]byte(mark), 42), 8)
	exif = field(order.AppendUint16(exif, 2), 0x010F, 2, 4, 0)
	exif = field(exif, 0x8769, 4, 1, 38)
	exif = order.AppendUint32(exif, 0)
	exif = field(order.AppendUint16(exif, 2), 0x9003, 2, 20, 68)
	exif = field(exif, zone, 2, 7, 0)
	exif = order.AppendUint32(exif, 0)
	return append(append([]byte("\xff\xd8\xff\xe1\x00\x60Exif\x00\x00"), exif...), text+"\x00"...)
}

func TestPhotoTime(t *testing.T) {
	t.Parallel()
	want := time.Date(2026, 10, 3, 15, 55, 12, 0, time.UTC)
	const zone = 0x9011
	whole := photoTaken(binary.BigEndian, "MM", "2026:10:03 15:55:12", zone)
	for _, file := range [][]byte{whole, photoTaken(binary.LittleEndian, "II", "2026:10:03 15:55:12", zone)} {
		if got := photoTime(file); !got.Equal(want) {
			t.Errorf("got %s", got)
		}
	}
	for size := range len(whole) - 1 {
		if got := photoTime(whole[:size]); !got.IsZero() {
			t.Errorf("the first %d bytes gave %s", size, got)
		}
	}
	for _, file := range [][]byte{photoTaken(binary.BigEndian, "MM", "0000:00:00 00:00:00", zone), photoTaken(binary.BigEndian, "MM", "2026:10:03 15:55:12", 0x9012)} {
		if got := photoTime(file); !got.IsZero() {
			t.Errorf("a clock nobody can trust gave %s", got)
		}
	}
}
