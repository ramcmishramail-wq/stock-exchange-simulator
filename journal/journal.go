// Package journal records every command sent to an engine so that a session can
// be replayed and checked.
//
// A journal is a text file with one JSON value per line: a header with the
// engine's settings, one line per command, and a footer with a SHA-256 digest of
// every event. The engine is deterministic, so replaying the commands must give
// the same digest on any machine.
package journal

import (
	"bufio"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
)

// Version is the journal format this package reads and writes.
const Version = 1

// Digest is a running hash of an event stream.
type Digest struct {
	h      hash.Hash
	events uint64
	buf    [61]byte
}

// NewDigest returns the digest of an empty stream.
func NewDigest() *Digest { return &Digest{h: sha256.New()} }

// Clone returns a separate copy of the digest.
func (d *Digest) Clone() *Digest {
	h, err := d.h.(hash.Cloner).Clone()
	if err != nil { // never happens with SHA-256
		panic(err)
	}
	return &Digest{h: h, events: d.events}
}

// Add hashes events in order. Every field takes part, in a fixed layout.
func (d *Digest) Add(events []engine.Event) {
	le := binary.LittleEndian
	for i := range events {
		e, b := &events[i], d.buf[:]
		le.PutUint64(b[0:], e.Seq)
		le.PutUint64(b[8:], e.OrderID)
		le.PutUint64(b[16:], uint64(e.Price))
		le.PutUint64(b[24:], uint64(e.Qty))
		le.PutUint64(b[32:], uint64(e.PrevQty))
		le.PutUint64(b[40:], e.MakerID)
		le.PutUint32(b[48:], uint32(e.Owner))
		le.PutUint32(b[52:], uint32(e.MakerOwner))
		b[56], b[57], b[58] = byte(e.Kind), byte(e.Reason), byte(e.Phase)
		b[59], b[60] = byte(e.Side), byte(e.Aggressor)
		d.h.Write(b)
	}
	d.events += uint64(len(events))
}

// Events is how many events were added.
func (d *Digest) Events() uint64 { return d.events }

func (d *Digest) String() string { return hex.EncodeToString(d.h.Sum(nil)) }

type header struct {
	Format  string        `json:"format"`
	Version int           `json:"version"`
	Engine  engine.Config `json:"engine"`
}

type footer struct {
	Commands uint64 `json:"commands"`
	Events   uint64 `json:"events"`
	Digest   string `json:"digest"`
}

// line is a command or the footer.
type line struct {
	engine.Command
	End *footer `json:"end,omitempty"`
}

const format = "stock-exchange-simulator journal"

// Writer writes a journal. Errors are kept and returned by Close.
type Writer struct {
	w        *bufio.Writer
	enc      *json.Encoder
	commands uint64
	err      error
}

// NewWriter starts a journal for an engine that was created with cfg.
func NewWriter(w io.Writer, cfg engine.Config) *Writer {
	b := bufio.NewWriter(w)
	j := &Writer{w: b, enc: json.NewEncoder(b)}
	j.write(header{format, Version, cfg})
	return j
}

func (j *Writer) write(v any) {
	if j.err == nil {
		j.err = j.enc.Encode(v)
	}
}

// Command records one command. Lines are buffered, so a program that is killed
// loses the last few. What it did write can still be replayed.
func (j *Writer) Command(c engine.Command) {
	j.commands++
	j.write(c)
}

// Flush pushes buffered lines to the underlying writer.
func (j *Writer) Flush() error {
	if j.err == nil {
		j.err = j.w.Flush()
	}
	return j.err
}

// Close writes the footer. It does not close the underlying writer.
func (j *Writer) Close(d *Digest) error {
	j.write(struct {
		End footer `json:"end"`
	}{footer{j.commands, d.Events(), d.String()}})
	return j.Flush()
}

// Result describes a replay.
type Result struct {
	Commands uint64
	Events   uint64
	Digest   string
	Complete bool // the journal has a footer, and it matched
	Engine   *engine.Engine
}

// ErrMismatch means the replay did not reproduce the recorded session.
var ErrMismatch = errors.New("replay does not match the journal")

// Replay runs a journal through a new engine. each, if not nil, sees every
// command with its events. A journal without a footer replays up to its last
// whole line and reports Complete as false.
func Replay(r io.Reader, each func(engine.Command, []engine.Event)) (Result, error) {
	dec := json.NewDecoder(bufio.NewReader(r))
	var h header
	if err := dec.Decode(&h); err != nil {
		return Result{}, fmt.Errorf("reading journal header: %w", err)
	}
	if h.Format != format || h.Version != Version {
		return Result{}, fmt.Errorf("not a version %d journal (format %q, version %d)", Version, h.Format, h.Version)
	}
	res := Result{Engine: engine.NewEngine(h.Engine)}
	digest := NewDigest()
	for {
		var l line
		err := dec.Decode(&l)
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			res.Events, res.Digest = digest.Events(), digest.String()
			return res, nil
		}
		if err != nil {
			return res, fmt.Errorf("after command %d: %w", res.Commands, err)
		}
		if l.End != nil {
			res.Events, res.Digest = digest.Events(), digest.String()
			if want := (footer{res.Commands, res.Events, res.Digest}); *l.End != want {
				return res, fmt.Errorf("%w: recorded %+v, replayed %+v", ErrMismatch, *l.End, want)
			}
			res.Complete = true
			return res, nil
		}
		events := res.Engine.Apply(l.Command)
		digest.Add(events)
		res.Commands++
		if each != nil {
			each(l.Command, events)
		}
	}
}
