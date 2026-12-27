package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"loomway-desktop/internal/cf"
	"loomway-desktop/internal/ur"
)

// AutoPatrolState describes the background patrol loop.
type AutoPatrolState struct {
	Running    bool   `json:"running"`
	Interval   int    `json:"interval_min"`
	LastRun    string `json:"last_run,omitempty"`
	NextRun    string `json:"next_run,omitempty"`
	Checked    int    `json:"checked"`
	Rebound    int    `json:"rebound"`
	LastStatus string `json:"last_status,omitempty"`
}

// autoPatrol holds the loop state on the App.
type autoPatrol struct {
	mu      sync.Mutex
	running bool
	cancel  chan struct{}
	state   AutoPatrolState
}

func (a *App) tokens() map[string]string {
	out := map[string]string{}
	home, _ := os.UserHomeDir()
	p := filepath.Join(home, ".ur", "cf_tokens.json")
	b, err := os.ReadFile(p)
	if err != nil {
		return out
	}
	_ = json.Unmarshal(b, &out)
	return out
}

// StartAutoPatrol starts the loop (minutes >= 1).
func (a *App) StartAutoPatrol(minutes int) AutoPatrolState {
	if minutes < 1 {
		minutes = 30
	}
	a.ap.mu.Lock()
	defer a.ap.mu.Unlock()
	if a.ap.running {
		return a.ap.state
	}
	a.ap.running = true
	a.ap.cancel = make(chan struct{})
	a.ap.state = AutoPatrolState{Running: true, Interval: minutes}
	go a.patrolLoop(minutes, a.ap.cancel)
	return a.ap.state
}

// StopAutoPatrol stops the loop.
func (a *App) StopAutoPatrol() AutoPatrolState {
	a.ap.mu.Lock()
	defer a.ap.mu.Unlock()
	if a.ap.running && a.ap.cancel != nil {
		close(a.ap.cancel)
	}
	a.ap.running = false
	a.ap.cancel = nil
	a.ap.state.Running = false
	return a.ap.state
}

// AutoPatrolStatus returns the loop state.
func (a *App) AutoPatrolStatus() AutoPatrolState {
	a.ap.mu.Lock()
	defer a.ap.mu.Unlock()
	if a.ap.running && a.ap.state.NextRun != "" {
		if t, err := time.Parse(time.RFC3339, a.ap.state.NextRun); err == nil && time.Now().After(t) {
			// report the next tick instead of a stale value
			interval := time.Duration(a.ap.state.Interval) * time.Minute
			a.ap.state.NextRun = time.Now().Add(interval).UTC().Format(time.RFC3339)
		}
	}
	return a.ap.state
}

// History returns recent history entries.
func (a *App) History(limit int) []ur.HistoryEntry {
	return ur.ReadHistory(limit)
}

func (a *App) patrolLoop(minutes int, stop chan struct{}) {
	interval := time.Duration(minutes) * time.Minute
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			a.patrolOnce()
		}
	}
}

// patrolOnce checks every account, rebinds dead/drifted ones and hot-updates KV.
func (a *App) patrolOnce() {
	start := time.Now()
	rows := a.ListAccounts()
	relays, _ := loadProjectsState()
	tokens := a.tokens()
	checked, rebound := 0, 0
	lastStatus := ""
	for _, row := range rows {
		if row.Status != "PINNED" {
			continue
		}
		checked++
		res, err := ur.Patrol(row.File)
		if err != nil {
			continue
		}
		lastStatus = res.Status
		if res.Status == "HEALTHY" {
			continue
		}
		// rebind to the same country
		country := row.Country
		if country == "" {
			country = "US"
		}
		br, _, berr := ur.BindDetailed(row.File, country)
		if berr != nil || br == nil || !br.OK || br.Winner == nil {
			continue
		}
		rebound++
		ur.AppendHistory(ur.HistoryEntry{
			Account: row.Label, Kind: "rebind", Status: res.Status,
			ExitIP: br.Winner.ExitIP, PrevIP: row.ExitIP, Tier: strPtr(br.Winner.Tier),
		})
		// hot-update the KV of the relay deployed from this creds file
		for proj, relay := range relays {
			if !samePath(relay.Creds, row.File) {
				continue
			}
			token := tokens[relay.AccountID]
			if token == "" {
				break
			}
			outbound := br.Winner.OutboundURL()
			if outbound != "" {
				_ = cf.UpdateKVOutbound(token, relay.AccountID, proj, relay.KV, outbound)
			}
			break
		}
	}
	a.ap.mu.Lock()
	a.ap.state.Checked = checked
	a.ap.state.Rebound = rebound
	a.ap.state.LastRun = start.UTC().Format(time.RFC3339)
	a.ap.state.LastStatus = lastStatus
	a.ap.state.NextRun = time.Now().Add(time.Duration(a.ap.state.Interval) * time.Minute).UTC().Format(time.RFC3339)
	a.ap.mu.Unlock()
}

func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	aa, _ := filepath.Abs(strings.ReplaceAll(a, "~", mustHome()))
	bb, _ := filepath.Abs(b)
	return aa == bb
}

func mustHome() string {
	h, _ := os.UserHomeDir()
	return h
}

func strPtr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
