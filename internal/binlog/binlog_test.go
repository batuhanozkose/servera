package binlog

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// file builds a binary log from (time, type, size) events.
func file(events ...[3]uint32) []byte {
	b := bytes.NewBuffer(append([]byte(nil), Magic...))
	for _, e := range events {
		var h [headerSize]byte
		binary.LittleEndian.PutUint32(h[0:4], e[0])
		h[4] = byte(e[1])
		binary.LittleEndian.PutUint32(h[9:13], e[2])
		b.Write(h[:])
		b.Write(make([]byte, e[2]-headerSize))
	}
	return b.Bytes()
}

func TestStop(t *testing.T) {
	// A format event, then three transactions (GTID, query, rows, XID) at 100, 105 and 110.
	f := file(
		[3]uint32{99, 15, 123},
		[3]uint32{100, 33, 79}, [3]uint32{100, 2, 74}, [3]uint32{100, 30, 46}, [3]uint32{100, 16, 31},
		[3]uint32{104, 33, 79}, [3]uint32{105, 2, 74}, [3]uint32{105, 16, 31},
		[3]uint32{110, 33, 79}, [3]uint32{110, 2, 74}, [3]uint32{110, 16, 31},
		[3]uint32{111, 4, 44}, // rotate
	)
	evs, err := Events(bytes.NewReader(f))
	if err != nil || len(evs) != 12 {
		t.Fatalf("%d events, %v", len(evs), err)
	}
	second := evs[5].Start
	third := evs[8].Start
	cases := []struct {
		target uint32
		pos    int64
		found  bool
	}{
		{99, evs[1].Start, true}, // before everything: stop at the first transaction
		{104, second, true},      // the second committed at 105: not included
		{105, third, true},       // the second is in, the third (110) is not
		{110, 0, false},          // everything is in
	}
	for _, c := range cases {
		pos, found := Stop(evs, 4, c.target)
		if pos != c.pos || found != c.found {
			t.Errorf("target %d: got %d %v, want %d %v", c.target, pos, found, c.pos, c.found)
		}
	}
	// Replaying from the dump's position skips transactions before it.
	if pos, found := Stop(evs, second, 103); !found || pos != second {
		t.Errorf("from the second transaction: %d %v", pos, found)
	}
	if first, last := Span(evs); first != 99 || last != 111 {
		t.Errorf("span %d %d", first, last)
	}
	if _, err := Events(bytes.NewReader([]byte("nope"))); err == nil {
		t.Error("a file that is not a binary log was read")
	}
	// A file still being written can end inside an event.
	if evs, err := Events(bytes.NewReader(f[:len(f)-10])); err != nil || len(evs) != 11 {
		t.Errorf("truncated: %d %v", len(evs), err)
	}
}
