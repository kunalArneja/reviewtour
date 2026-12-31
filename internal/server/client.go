package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Running is how another reviewtour command reaches the app that is already running. The file
// holds the app's key, so only the user can read it.
type Running struct {
	Base string `json:"base"`
	Key  string `json:"key"`
}

func runningFile(root string) string { return filepath.Join(root, ".running.json") }

// Find returns the app running for this workspace, or false.
func Find(root string) (Running, bool) {
	var r Running
	b, err := os.ReadFile(runningFile(root))
	if err != nil || json.Unmarshal(b, &r) != nil {
		return r, false
	}
	return r, r.call(http.MethodGet, "/api/ping", nil, nil) == nil
}

// Address opens the app in a browser that has not seen it yet.
func (r Running) Address() string { return r.Base + "/?key=" + r.Key }

// Start asks the running app to prepare a PR.
func (r Running) Start(in Input) (Job, error) {
	var j Job
	return j, r.call(http.MethodPost, "/api/reviews", in, &j)
}

// Stop ends the running app.
func (r Running) Stop() error { return r.call(http.MethodPost, "/api/stop", struct{}{}, nil) }

func (r Running) call(method, path string, body, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, r.Base+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", r.Base)
	req.AddCookie(&http.Cookie{Name: cookieName(req.Host), Value: r.Key})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		if json.NewDecoder(res.Body).Decode(&e) == nil && e.Error != "" {
			return errors.New(e.Error)
		}
		return fmt.Errorf("the app answered %s", res.Status)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}
