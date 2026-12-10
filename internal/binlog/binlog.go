// Package binlog reads what Servera needs from MySQL's and MariaDB's binary log files (ADR 0036):
// the time span of a file and where a point-in-time recovery stops. Only the event headers are read
// (format v4, the same in both servers since MySQL 5.0 and MariaDB 5.1); event bodies are left to the
// database that replays them.
package binlog

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// Magic starts every binary log file.
var Magic = []byte{0xfe, 'b', 'i', 'n'}

const headerSize = 19

// Event types that start a transaction: MySQL's GTID and anonymous GTID events, MariaDB's GTID event.
const (
	gtidLog          = 33
	anonymousGTIDLog = 34
	mariadbGTID      = 162
)

// outside are events that belong to no transaction: they must not move a transaction's time
// (a rotate written a second after the last commit, say).
var outside = map[byte]bool{
	3:   true, // stop
	4:   true, // rotate
	15:  true, // format description
	27:  true, // heartbeat
	35:  true, // previous GTIDs (MySQL)
	161: true, // binlog checkpoint (MariaDB)
	163: true, // GTID list (MariaDB)
}

// Event is an event's header: when it was written, its type, and where it starts and ends.
type Event struct {
	Time  uint32
	Type  byte
	Start int64
	End   int64
}

// Events reads the event headers of a whole binary log file.
func Events(r io.Reader) ([]Event, error) {
	var magic [4]byte
	if _, err := io.ReadFull(r, magic[:]); err != nil {
		return nil, fmt.Errorf("not a binary log: %w", err)
	}
	if !bytes.Equal(magic[:], Magic) {
		return nil, errors.New("not a binary log")
	}
	var out []Event
	pos := int64(4)
	var h [headerSize]byte
	for {
		if _, err := io.ReadFull(r, h[:]); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return out, nil // a file still being written may end inside an event: stop there
			}
			return nil, err
		}
		size := int64(binary.LittleEndian.Uint32(h[9:13]))
		if size < headerSize {
			return nil, fmt.Errorf("event at %d has a size of %d", pos, size)
		}
		ev := Event{Time: binary.LittleEndian.Uint32(h[0:4]), Type: h[4], Start: pos, End: pos + size}
		if _, err := io.CopyN(io.Discard, r, size-headerSize); err != nil {
			return out, nil
		}
		out = append(out, ev)
		pos += size
	}
}

// Span is the time of a file's first and last event (0 when it has none).
func Span(events []Event) (first, last uint32) {
	for _, e := range events {
		if e.Time == 0 {
			continue
		}
		if first == 0 || e.Time < first {
			first = e.Time
		}
		if e.Time > last {
			last = e.Time
		}
	}
	return first, last
}

// transactions groups events from start on: each transaction begins at a GTID event and ends where
// the next one begins; its time is its latest event's, when it committed.
type transaction struct {
	start int64
	time  uint32
}

func transactions(events []Event, from int64) []transaction {
	var out []transaction
	for _, e := range events {
		if e.Start < from {
			continue
		}
		switch e.Type {
		case gtidLog, anonymousGTIDLog, mariadbGTID:
			out = append(out, transaction{start: e.Start, time: e.Time})
		default:
			if n := len(out); n > 0 && !outside[e.Type] && e.Time > out[n-1].time {
				out[n-1].time = e.Time
			}
		}
	}
	return out
}

// Stop finds where replaying a file from position from must stop to include every transaction
// committed by target (a Unix time, whole seconds): the start of the first transaction committed
// after it. found is false when none in this file is later, so the whole file is replayed.
func Stop(events []Event, from int64, target uint32) (pos int64, found bool) {
	for _, t := range transactions(events, from) {
		if t.time > target {
			return t.start, true
		}
	}
	return 0, false
}
