package model

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Recorder wraps a Model and writes every call under Dir as
// calls/NN/request.json and calls/NN/response.json, NN counting from 01.
// Replay reads them back.
type Recorder struct {
	Inner Model
	Dir   string
	n     int
}

// Name is the inner model's.
func (r *Recorder) Name() string { return r.Inner.Name() }

// Call forwards the request and records both sides. A provider error is
// written as error.json in place of response.json, so the run shows where
// it stopped and a replay skips the call.
func (r *Recorder) Call(ctx context.Context, req Request) (Response, error) {
	r.n++
	dir := CallDir(r.Dir, r.n)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Response{}, err
	}
	if err := writeJSON(filepath.Join(dir, "request.json"), req); err != nil {
		return Response{}, err
	}
	resp, err := r.Inner.Call(ctx, req)
	if err != nil {
		_ = writeJSON(filepath.Join(dir, "error.json"), map[string]string{"error": err.Error()})
		return Response{}, err
	}
	if err := writeJSON(filepath.Join(dir, "response.json"), resp); err != nil {
		return Response{}, err
	}
	return resp, nil
}

// Replay answers each request from a recording, by the request's Key. The
// same request recorded more than once is answered in recorded order, then
// with its last response. A request the recording does not hold is an error
// that names the call number it arrived as, so a drift in what the model
// would read fails loudly instead of being answered with the wrong response.
type Replay struct {
	dir       string
	responses map[string][]Response
	n         int
}

// NewReplay loads the recording under dir.
func NewReplay(dir string) (*Replay, error) {
	r := &Replay{dir: dir, responses: map[string][]Response{}}
	for n := 1; ; n++ {
		call := CallDir(dir, n)
		var req Request
		if err := readJSON(filepath.Join(call, "request.json"), &req); err != nil {
			if os.IsNotExist(err) {
				break
			}
			return nil, err
		}
		var resp Response
		if err := readJSON(filepath.Join(call, "response.json"), &resp); err != nil {
			if os.IsNotExist(err) {
				continue // the provider failed this call; error.json says why
			}
			return nil, err
		}
		key, err := Key(req)
		if err != nil {
			return nil, err
		}
		r.responses[key] = append(r.responses[key], resp)
	}
	if len(r.responses) == 0 {
		return nil, fmt.Errorf("replay: no calls under %s", dir)
	}
	return r, nil
}

// Name is "replay".
func (r *Replay) Name() string { return "replay" }

// Call looks the request up.
func (r *Replay) Call(_ context.Context, req Request) (Response, error) {
	r.n++
	key, err := Key(req)
	if err != nil {
		return Response{}, err
	}
	queue, ok := r.responses[key]
	if !ok {
		return Response{}, fmt.Errorf("replay: call %d is not in the recording under %s (request key %s)", r.n, r.dir, key)
	}
	resp := queue[0]
	if len(queue) > 1 {
		r.responses[key] = queue[1:]
	}
	return resp, nil
}

// CallDir is the directory of the n-th call of a run.
func CallDir(run string, n int) string { return filepath.Join(run, "calls", fmt.Sprintf("%02d", n)) }

func writeJSON(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644)
}

func readJSON(path string, v any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}
