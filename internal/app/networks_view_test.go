package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/network"

	"dockhand/internal/docker"
)

func sampleNetworks() []network.Summary {
	created := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	return []network.Summary{
		{Network: network.Network{Name: "bridge", ID: "n1aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Driver: "bridge", Scope: "local", Created: created}},
		{Network: network.Network{Name: "host", ID: "n2bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Driver: "host", Scope: "local"}},
	}
}

func newNetworksApp(t *testing.T, engine *fakeEngine) (*App, *ui.Tester) {
	t.Helper()
	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1040, 720)
	a.navigate(pageNetworks)
	tt.Frame()
	return a, tt
}

func TestNetworksLoadingState(t *testing.T) {
	sched := &manualScheduler{}
	engine := &fakeEngine{
		host:         "unix:///var/run/docker.sock",
		listNetworks: func(context.Context) ([]network.Summary, error) { return sampleNetworks(), nil },
	}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	tt := ui.NewTester(a.view, 1040, 720)
	a.navigate(pageNetworks)
	tt.Frame()
	if a.NetworkState() != LoadLoading || !tt.HasText("Loading networks…") {
		t.Fatalf("state=%v texts=%v", a.NetworkState(), tt.Texts())
	}
	sched.runJob(0)
	sched.runPosts()
	tt.Frame()
	if a.NetworkState() != LoadLoaded || !tt.HasText("bridge") || tt.HasText("Loading networks…") {
		t.Fatalf("after load: state=%v texts=%v", a.NetworkState(), tt.Texts())
	}
}

func TestNetworksPopulatedTable(t *testing.T) {
	engine := &fakeEngine{
		host:         "unix:///var/run/docker.sock",
		listNetworks: func(context.Context) ([]network.Summary, error) { return sampleNetworks(), nil },
	}
	a, tt := newNetworksApp(t, engine)
	if a.Page() != pageNetworks {
		t.Fatalf("page = %q", a.Page())
	}
	for _, want := range []string{
		"Networks", "Refresh", "2 networks",
		"Name", "Driver", "Scope", "ID", "Created",
		"bridge", "host", "local", "n1aaaaaaaaaa", "n2bbbbbbbbbb",
		"2026-01-02 03:04:05 UTC",
	} {
		if !tt.HasText(want) {
			t.Errorf("missing %q; texts: %v", want, tt.Texts())
		}
	}
}

func TestNetworksEmptyState(t *testing.T) {
	engine := &fakeEngine{
		host:         "unix:///var/run/docker.sock",
		listNetworks: func(context.Context) ([]network.Summary, error) { return nil, nil },
	}
	_, tt := newNetworksApp(t, engine)
	if !tt.HasText("No networks") || !tt.HasText("0 networks") {
		t.Fatalf("empty state texts: %v", tt.Texts())
	}
}

func TestNetworksErrorAndRetry(t *testing.T) {
	const host = "unix:///tmp/dockhand-networks.sock"
	msg := "Cannot reach the Docker daemon at " + host + ". Make sure Docker or OrbStack is running, then try again."
	fail := true
	engine := &fakeEngine{
		host: host,
		listNetworks: func(context.Context) ([]network.Summary, error) {
			if fail {
				return nil, &docker.Error{Op: "ListNetworks", Kind: docker.KindUnavailable, Host: host, Message: msg, Err: errors.New("no such file")}
			}
			return sampleNetworks(), nil
		},
	}
	a, tt := newNetworksApp(t, engine)
	for _, want := range []string{"Docker daemon unreachable", msg, "Socket: /tmp/dockhand-networks.sock", "Retry"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q; texts: %v", want, tt.Texts())
		}
	}
	fail = false
	click(t, tt, "Retry")
	if a.NetworkState() != LoadLoaded || !tt.HasText("bridge") || tt.HasText(msg) {
		t.Fatalf("after retry: state=%v texts=%v", a.NetworkState(), tt.Texts())
	}
}

func TestNetworksRefreshAction(t *testing.T) {
	calls := 0
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		listNetworks: func(context.Context) ([]network.Summary, error) {
			calls++
			return sampleNetworks(), nil
		},
	}
	a, tt := newNetworksApp(t, engine)
	if calls != 1 {
		t.Fatalf("initial calls = %d", calls)
	}
	click(t, tt, "Refresh")
	if calls != 2 || a.NetworkState() != LoadLoaded {
		t.Fatalf("after Refresh: calls=%d state=%v", calls, a.NetworkState())
	}
}
