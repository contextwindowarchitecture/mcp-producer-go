package main

import (
	"encoding/json"
	"os"
	"time"
)

// clock hands out the instants a run reads: every result's receipt time in
// the bindings and each snapshot's assembly_time. Recording, it reads the
// wall clock and keeps each value; replaying, it returns the kept values in
// order, so the frozen snapshots carry the same times and the assembler
// makes the same decisions. The loop is single-threaded, so the order of
// reads is the order of events.
type clock struct {
	replay []time.Time
	seen   []time.Time
	i      int
}

func (c *clock) now() time.Time {
	var t time.Time
	if c.replay != nil {
		if c.i < len(c.replay) {
			t = c.replay[c.i]
		} else {
			t = c.replay[len(c.replay)-1] // more reads than recorded: the comparison of outputs reports it
		}
		c.i++
	} else {
		t = time.Now().UTC()
	}
	c.seen = append(c.seen, t)
	return t
}

func (c *clock) save(path string) error {
	raw, err := json.MarshalIndent(c.seen, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644)
}

func loadClock(path string) (*clock, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var times []time.Time
	if err := json.Unmarshal(raw, &times); err != nil {
		return nil, err
	}
	return &clock{replay: times}, nil
}
