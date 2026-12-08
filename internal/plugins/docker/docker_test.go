package docker

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"seeall/internal/core"
	"seeall/internal/plugin"
)

func TestParseContainersAndSnapshotSeverity(t *testing.T) {
	raw := `[
		{"Id":"aaaa111122223333","Names":["/redis"],"Image":"redis:7","State":"running","Status":"Up 2 hours","Ports":[{"PrivatePort":6379,"PublicPort":6379,"Type":"tcp"}]},
		{"Id":"bbbb111122223333","Names":["/worker"],"Image":"app:v1","State":"exited","Status":"Exited (137) 5 minutes ago","Ports":[]},
		{"Id":"cccc111122223333","Names":["/clean-job"],"Image":"busybox","State":"exited","Status":"Exited (0) 1 hour ago","Ports":[]}
	]`
	list, err := parseContainersJSON([]byte(raw))
	if err != nil {
		t.Fatalf("parseContainersJSON: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("len = %d, want 3", len(list))
	}
	// Crashed container must sort first, followed by running, then normal exited.
	if list[0].Name != "worker" || !list[0].HasExit || list[0].ExitCode != 137 {
		t.Errorf("first container = %+v, want crashed worker (137)", list[0])
	}
	if list[1].Name != "redis" || list[1].Ports != ":6379" {
		t.Errorf("second container = %+v, want running redis :6379", list[1])
	}

	snap := snapshotFor(list, time.Now())
	if snap.Status != core.StatusError {
		t.Errorf("crashed container snapshot status = %v, want StatusError", snap.Status)
	}
	r, ok := snap.Reading("containers")
	if !ok || r.Text != "1/3" || r.Severity != core.SeverityCritical {
		t.Errorf("containers reading = %+v, want 1/3 critical", r)
	}
	if !strings.Contains(snap.Title, "worker") {
		t.Errorf("title = %q, want crashed container named", snap.Title)
	}
}

func TestUnreachableEnginePublishesOfflineOnce(t *testing.T) {
	m := Manifest()
	env := plugin.NewEnv(m.ID, m, plugin.NewSettings(m.Settings))
	publishes := 0
	env.SetPublishHook(func(string, core.Snapshot) { publishes++ })

	in := &instance{
		env: env,
		list: func(context.Context, string) ([]core.Container, error) {
			return nil, errors.New("pipe not found")
		},
	}
	in.runOnce(context.Background())
	in.runOnce(context.Background())
	if publishes != 1 {
		t.Fatalf("offline docker published %d times, want 1", publishes)
	}
	if len(env.Snapshot().Readings) != 0 {
		t.Errorf("offline docker should publish empty readings for HideWhenOffline")
	}
}

func TestContainerActionValidatesInputs(t *testing.T) {
	if err := ContainerAction("", "../etc/passwd", "start"); err == nil {
		t.Error("expected path-traversal container ID to be rejected")
	}
	if err := ContainerAction("", "abcdef123456", "rm"); err == nil {
		t.Error("expected unsupported docker action to be rejected")
	}
}

func TestParseTCPDockerAddrAndDecodeLogStream(t *testing.T) {
	if addr, ok := parseTCPDockerAddr("tcp://127.0.0.1:2375/"); !ok || addr != "127.0.0.1:2375" {
		t.Fatalf("parseTCPDockerAddr = (%q, %v)", addr, ok)
	}
	if _, ok := parseTCPDockerAddr(`\\.\pipe\docker_engine`); ok {
		t.Fatalf("named pipe should not be parsed as tcp")
	}

	// Multiplexed Docker log frame: stdout "hello\n" + stderr "err\n"
	frame1 := append([]byte{1, 0, 0, 0, 0, 0, 0, 6}, []byte("hello\n")...)
	frame2 := append([]byte{2, 0, 0, 0, 0, 0, 0, 4}, []byte("err\n")...)
	got := decodeDockerLogStream(append(frame1, frame2...))
	if got != "hello\nerr" {
		t.Fatalf("decodeDockerLogStream(multiplexed) = %q, want %q", got, "hello\nerr")
	}

	// Plain TTY log output should pass through untouched.
	tty := decodeDockerLogStream([]byte("2026-12-08 starting server\n"))
	if tty != "2026-12-08 starting server" {
		t.Fatalf("decodeDockerLogStream(tty) = %q", tty)
	}
}
