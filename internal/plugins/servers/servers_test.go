package servers

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"

	"seeall/internal/core"
	"seeall/internal/plugin"
)

func TestParseTargets(t *testing.T) {
	raw := "生产=prod, root@10.0.0.2:2222，家庭NAS=ssh://admin@192.168.1.10:2200; prod bad/host"
	got := ParseTargets(raw)
	if len(got) != 3 {
		t.Fatalf("got %d targets, want 3: %+v", len(got), got)
	}
	if got[0].Name != "生产" || got[0].Alias != "prod" || got[0].Port != 0 {
		t.Errorf("target[0] = %+v", got[0])
	}
	if got[1].Name != "10.0.0.2" || got[1].User != "root" || got[1].Host != "10.0.0.2" || got[1].Port != 2222 {
		t.Errorf("target[1] = %+v", got[1])
	}
	if got[2].Name != "家庭NAS" || got[2].User != "admin" || got[2].Host != "192.168.1.10" || got[2].Port != 2200 {
		t.Errorf("target[2] = %+v", got[2])
	}
}

func TestParseTargetsCap(t *testing.T) {
	var parts []string
	for i := 0; i < 20; i++ {
		parts = append(parts, fmt.Sprintf("host-%02d", i))
	}
	got := ParseTargets(strings.Join(parts, ","))
	if len(got) != maxTargets {
		t.Fatalf("got %d targets, want cap %d", len(got), maxTargets)
	}
}

func TestSSHConfigResolve(t *testing.T) {
	cfgText := `
# Global comment
Host prod
    HostName 203.0.113.10
    User deploy
    Port 2222
    IdentityFile ~/.ssh/prod_ed25519

Host *.internal !bastion.internal
    User ops
    Port 2200
    IdentityFile ~/.ssh/internal_key

Host *
    User fallback
    Port 22
    IdentityFile ~/.ssh/id_default

Match host prod
    User ignored_match_user
`
	home := filepath.Join(t.TempDir(), "home")
	cfg := ParseSSHConfig(bufio.NewScanner(strings.NewReader(cfgText)), home, "", 0)

	// Alias resolution: first match wins, IdentityFile accumulates in order.
	prod := cfg.Resolve(ParseTargets("生产=prod")[0], "localuser")
	if prod.Host != "203.0.113.10" || prod.User != "deploy" || prod.Port != 2222 {
		t.Fatalf("prod resolved = %+v", prod)
	}
	if len(prod.IdentityFiles) != 2 || !strings.HasSuffix(prod.IdentityFiles[0], "prod_ed25519") {
		t.Fatalf("prod identity files = %v", prod.IdentityFiles)
	}

	// Explicit user & port in target string must override ~/.ssh/config.
	explicit := cfg.Resolve(ParseTargets("root@prod:2022")[0], "localuser")
	if explicit.Host != "203.0.113.10" || explicit.User != "root" || explicit.Port != 2022 {
		t.Fatalf("explicit override = %+v", explicit)
	}

	// Wildcard + negation pattern.
	web := cfg.Resolve(ParseTargets("web.internal")[0], "localuser")
	if web.User != "ops" || web.Port != 2200 {
		t.Fatalf("web.internal resolved = %+v", web)
	}
	bastion := cfg.Resolve(ParseTargets("bastion.internal")[0], "localuser")
	if bastion.User != "fallback" || bastion.Port != 22 {
		t.Fatalf("bastion.internal should be excluded by !bastion.internal, got %+v", bastion)
	}
}

func TestParseProbeOutputAndDeltas(t *testing.T) {
	sample1 := strings.Join([]string{
		"---STAT0---",
		"cpu  1000 0 500 8500 0 0 0 0 100 0",
		"---NET0---",
		"Inter-|   Receive                                                |  Transmit",
		" face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed",
		"    lo: 9999999 100 0 0 0 0 0 0 9999999 100 0 0 0 0 0 0",
		"  eth0: 1000000 100 0 0 0 0 0 0  500000 100 0 0 0 0 0 0",
		"veth1a: 8000000 100 0 0 0 0 0 0 8000000 100 0 0 0 0 0 0",
		"docker0: 8000000 100 0 0 0 0 0 0 8000000 100 0 0 0 0 0 0",
		"---STAT---",
		"cpu  1200 0 600 9200 0 0 0 0 150 0",
		"---MEM---",
		"MemTotal:       16384000 kB",
		"MemFree:         2000000 kB",
		"MemAvailable:    8192000 kB",
		"SwapTotal:       2097152 kB",
		"SwapFree:        1048576 kB",
		"---LOAD---",
		"0.84 0.62 0.51 2/312 12345",
		"---NPROC---",
		"4",
		"---UP---",
		"172860.50 680000.12",
		"---NET---",
		"    lo: 9999999 100 0 0 0 0 0 0 9999999 100 0 0 0 0 0 0",
		"  eth0: 1300000 120 0 0 0 0 0 0  650000 110 0 0 0 0 0 0",
		"veth1a: 9000000 120 0 0 0 0 0 0 9000000 110 0 0 0 0 0 0",
		"---DF---",
		"Filesystem     1024-blocks      Used Available Capacity Mounted on",
		"tmpfs              1638400      1200   1637200       1% /run",
		"overlay           52428800  10485760  41943040      20% /var/lib/docker/overlay2/abc/merged",
		"/dev/vda1         52428800  26214400  26214400      50% /",
		"/dev/vda1         52428800  26214400  26214400      50% /var/lib/kubelet/pods/xyz",
		"/dev/vdb1        104857600  83886080  20971520      80% /data",
		"/dev/loop0           65536     65536         0     100% /snap/core22/1",
		"---OS---",
		"prod-web-01",
		"6.8.0-45-generic",
	}, "\n")

	t0 := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	raw1 := parseProbeOutput(sample1, t0)
	srv1, prev1 := buildServerSample(Target{Name: "生产", Raw: "prod", Host: "10.0.0.1", Port: 22}, raw1, prevCounters{}, 18, nil)

	// Delta CPU from STAT0 -> STAT: dTotal = (1200+600+9200)-(1000+500+8500) = 1000, dIdle = 700 => 30%.
	// Crucially guest column (100 -> 150) must NOT inflate total!
	if !srv1.HasCPU || math.Abs(srv1.CPU-30.0) > 0.01 {
		t.Fatalf("CPU = %.2f (has=%v), want 30.0", srv1.CPU, srv1.HasCPU)
	}
	// Memory: 50% used of 16384000 KiB.
	if math.Abs(memPercent(srv1)-50.0) > 0.01 {
		t.Fatalf("memPercent = %.2f, want 50.0", memPercent(srv1))
	}
	if srv1.SwapTotal != 2097152*1024 || srv1.SwapUsed != 1048576*1024 {
		t.Fatalf("swap = %.0f/%.0f", srv1.SwapUsed, srv1.SwapTotal)
	}
	// Net: veth1a/docker0 ignored because eth0 exists; delta 300000B / 0.3s = 1MB/s.
	if !srv1.HasNetRate || srv1.NetIface != "eth0" || math.Abs(srv1.NetRxRate-1_000_000) > 1 {
		t.Fatalf("net = iface=%s rx=%.0f/s (has=%v)", srv1.NetIface, srv1.NetRxRate, srv1.HasNetRate)
	}
	// Disks: tmpfs/overlay/loop/kubelet filtered, "/" sorted first, /data second.
	if len(srv1.Disks) != 2 || srv1.Disks[0].Mount != "/" || srv1.Disks[1].Mount != "/data" {
		t.Fatalf("disks = %+v", srv1.Disks)
	}
	if srv1.Hostname != "prod-web-01" || srv1.Cores != 4 || srv1.Uptime < 48*time.Hour {
		t.Fatalf("meta = host=%s cores=%d uptime=%v", srv1.Hostname, srv1.Cores, srv1.Uptime)
	}

	// Second poll 5 seconds later uses previous counters instead of STAT0.
	sample2 := strings.Join([]string{
		"---STAT---",
		"cpu  1600 0 800 9600 0 0 0 0 150 0",
		"---NET---",
		"  eth0: 6300000 200 0 0 0 0 0 0 1650000 180 0 0 0 0 0 0",
	}, "\n")
	raw2 := parseProbeOutput(sample2, t0.Add(5*time.Second))
	srv2, _ := buildServerSample(Target{Name: "生产", Raw: "prod", Host: "10.0.0.1", Port: 22}, raw2, prev1, 12, srv1.CPUHistory)
	// dTotal = (1600+800+9600)-(1200+600+9200) = 1000, dIdle = 400 => 60%.
	if !srv2.HasCPU || math.Abs(srv2.CPU-60.0) > 0.01 {
		t.Fatalf("poll2 CPU = %.2f, want 60.0", srv2.CPU)
	}
	// Net delta: 5,000,000 B / 5s = 1,000,000 B/s rx; 1,000,000 B / 5s = 200,000 B/s tx.
	if math.Abs(srv2.NetRxRate-1_000_000) > 1 || math.Abs(srv2.NetTxRate-200_000) > 1 {
		t.Fatalf("poll2 net = rx %.0f tx %.0f", srv2.NetRxRate, srv2.NetTxRate)
	}
	if len(srv2.CPUHistory) != 2 || srv2.CPUHistory[0] != 30 || srv2.CPUHistory[1] != 60 {
		t.Fatalf("CPUHistory = %v, want [30 60]", srv2.CPUHistory)
	}
}

func TestMemInfoFallbackWithoutMemAvailable(t *testing.T) {
	lines := []string{
		"MemTotal: 1000 kB",
		"MemFree: 200 kB",
		"Buffers: 100 kB",
		"Cached: 300 kB",
	}
	total, avail, used, _, _ := parseProcMemInfo(lines)
	if total != 1000*1024 || avail != 600*1024 || used != 400*1024 {
		t.Fatalf("fallback mem = total:%.0f avail:%.0f used:%.0f", total, avail, used)
	}
}

// mockSSHServer is a real in-process SSH server for end-to-end testing of
// key authentication, connection pooling, reconnect on drop, and known_hosts
// MITM detection.
type mockSSHServer struct {
	ln       net.Listener
	hostKey  ssh.Signer
	clientPK ssh.PublicKey
	conns    atomic.Int32
	execs    atomic.Int32
	mu       sync.Mutex
	replyFn  func(cmd string, execNum int32) string
	active   []net.Conn
}

func startMockSSHServer(t *testing.T, clientPK ssh.PublicKey, hostKey ssh.Signer, replyFn func(string, int32) string) *mockSSHServer {
	t.Helper()
	if hostKey == nil {
		hostKey = generateTestSigner(t)
	}
	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(c ssh.ConnMetadata, pubKey ssh.PublicKey) (*ssh.Permissions, error) {
			if bytes.Equal(pubKey.Marshal(), clientPK.Marshal()) {
				return &ssh.Permissions{}, nil
			}
			return nil, errors.New("unknown public key")
		},
	}
	cfg.AddHostKey(hostKey)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	srv := &mockSSHServer{
		ln:       ln,
		hostKey:  hostKey,
		clientPK: clientPK,
		replyFn:  replyFn,
	}
	go srv.serve(cfg)
	t.Cleanup(srv.close)
	return srv
}

func (m *mockSSHServer) serve(cfg *ssh.ServerConfig) {
	for {
		conn, err := m.ln.Accept()
		if err != nil {
			return
		}
		m.conns.Add(1)
		m.mu.Lock()
		m.active = append(m.active, conn)
		m.mu.Unlock()
		go m.handleConn(conn, cfg)
	}
}

func (m *mockSSHServer) handleConn(raw net.Conn, cfg *ssh.ServerConfig) {
	defer raw.Close()
	sconn, chans, reqs, err := ssh.NewServerConn(raw, cfg)
	if err != nil {
		return
	}
	defer sconn.Close()
	go ssh.DiscardRequests(reqs)
	for newChan := range chans {
		if newChan.ChannelType() != "session" {
			_ = newChan.Reject(ssh.UnknownChannelType, "unsupported")
			continue
		}
		ch, requests, err := newChan.Accept()
		if err != nil {
			return
		}
		go func() {
			defer ch.Close()
			for req := range requests {
				if req.Type != "exec" {
					if req.WantReply {
						_ = req.Reply(false, nil)
					}
					continue
				}
				if len(req.Payload) < 4 {
					_ = req.Reply(false, nil)
					return
				}
				n := binary.BigEndian.Uint32(req.Payload[:4])
				cmd := ""
				if int(4+n) <= len(req.Payload) {
					cmd = string(req.Payload[4 : 4+n])
				}
				_ = req.Reply(true, nil)
				num := m.execs.Add(1)
				out := m.replyFn(cmd, num)
				_, _ = ch.Write([]byte(out))
				var status [4]byte
				_, _ = ch.SendRequest("exit-status", false, status[:])
				return
			}
		}()
	}
}

func (m *mockSSHServer) dropAllConns() {
	m.mu.Lock()
	for _, c := range m.active {
		_ = c.Close()
	}
	m.active = nil
	m.mu.Unlock()
}

func (m *mockSSHServer) close() {
	_ = m.ln.Close()
	m.dropAllConns()
}

func generateTestSigner(t *testing.T) ssh.Signer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ed25519: %v", err)
	}
	s, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	return s
}

func writeTestPrivateKey(t *testing.T, dir, name string) (string, ssh.PublicKey) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ed25519: %v", err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatalf("marshal private key: %v", err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}
	s, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	return path, s.PublicKey()
}

func TestSSHTransportPoolingReconnectAndKnownHosts(t *testing.T) {
	dir := t.TempDir()
	keyPath, clientPK := writeTestPrivateKey(t, dir, "id_ed25519")
	hostKey := generateTestSigner(t)

	srv := startMockSSHServer(t, clientPK, hostKey, func(cmd string, n int32) string {
		if n == 1 {
			return "---STAT0---\ncpu 100 0 100 800 0 0 0 0\n---STAT---\ncpu 150 0 150 900 0 0 0 0\n---MEM---\nMemTotal: 4096000 kB\nMemAvailable: 2048000 kB\n---LOAD---\n0.50 0.40 0.30\n---NPROC---\n2\n---UP---\n3600 7200\n---OS---\nmock-linux\n6.6.0\n"
		}
		return "---STAT---\ncpu 250 0 250 1000 0 0 0 0\n---MEM---\nMemTotal: 4096000 kB\nMemAvailable: 2048000 kB\n---LOAD---\n0.90 0.50 0.35\n---NPROC---\n2\n---UP---\n3605 7210\n---OS---\nmock-linux\n6.6.0\n"
	})

	host, portStr, _ := net.SplitHostPort(srv.ln.Addr().String())
	var port int
	fmt.Sscanf(portStr, "%d", &port)
	target := Target{Name: "测试机", Raw: "test", Host: host, Port: port, User: "root"}

	// Write a valid known_hosts entry for hostKey.
	khPath := filepath.Join(dir, "known_hosts")
	line := knownhosts.Line([]string{knownhosts.Normalize(srv.ln.Addr().String())}, hostKey.PublicKey())
	if err := os.WriteFile(khPath, []byte(line+"\n"), 0o600); err != nil {
		t.Fatalf("write known_hosts: %v", err)
	}

	tr := newSSHTransport("", keyPath, nil)
	tr.knownHostsPath = khPath
	defer tr.Close()

	// First run dials and executes.
	out1, _, err := tr.Run(context.Background(), target, initialProbeCommand)
	if err != nil {
		t.Fatalf("first Run failed: %v", err)
	}
	if !strings.Contains(out1, "mock-linux") {
		t.Fatalf("unexpected out1: %q", out1)
	}
	// Second run must reuse the same SSH connection.
	if _, _, err := tr.Run(context.Background(), target, probeCommand); err != nil {
		t.Fatalf("second Run failed: %v", err)
	}
	if got := srv.conns.Load(); got != 1 {
		t.Fatalf("expected 1 pooled SSH connection, got %d", got)
	}

	// Simulate remote disconnect -> Run should transparently reconnect once.
	srv.dropAllConns()
	time.Sleep(30 * time.Millisecond)
	if _, _, err := tr.Run(context.Background(), target, probeCommand); err != nil {
		t.Fatalf("Run after drop should reconnect, got err: %v", err)
	}
	if got := srv.conns.Load(); got != 2 {
		t.Fatalf("expected 2 connections after reconnect, got %d", got)
	}

	// Replace known_hosts with a DIFFERENT key for the same host -> MITM must be rejected!
	otherKey := generateTestSigner(t)
	badLine := knownhosts.Line([]string{knownhosts.Normalize(srv.ln.Addr().String())}, otherKey.PublicKey())
	if err := os.WriteFile(khPath, []byte(badLine+"\n"), 0o600); err != nil {
		t.Fatalf("overwrite known_hosts: %v", err)
	}
	tr2 := newSSHTransport("", keyPath, nil)
	tr2.knownHostsPath = khPath
	defer tr2.Close()

	_, _, err = tr2.Run(context.Background(), target, probeCommand)
	if !errors.Is(err, errHostKeyMismatch) {
		t.Fatalf("expected errHostKeyMismatch, got %v", err)
	}
	if got := formatSSHError(err); got != "指纹变更" {
		t.Fatalf("formatSSHError = %q, want 指纹变更", got)
	}
}

func TestSnapshotForStates(t *testing.T) {
	now := time.Now()

	// 1. Single healthy server.
	s1 := core.Server{
		Name:     "prod",
		Online:   true,
		RTTMs:    14,
		Cores:    4,
		CPU:      28,
		HasCPU:   true,
		Load1:    0.45,
		MemUsed:  4e9,
		MemTotal: 8e9,
		Disks:    []core.ServerDisk{{Mount: "/", Used: 20e9, Total: 100e9, Free: 80e9}},
	}
	snap := snapshotFor([]core.Server{s1}, now)
	if snap.Status != core.StatusOK {
		t.Fatalf("single ok status = %v", snap.Status)
	}
	lead, ok := snap.Lead()
	if !ok || lead.Value != 28 || lead.Unit != core.UnitPercent {
		t.Fatalf("single lead = %+v", lead)
	}

	// 2. Multi-server with one offline -> StatusError (tray red takeover).
	s2 := core.Server{Name: "db", Online: false, Err: "连接超时"}
	snap2 := snapshotFor([]core.Server{s1, s2}, now)
	if snap2.Status != core.StatusError {
		t.Fatalf("partial outage status = %v, want StatusError", snap2.Status)
	}
	lead2, _ := snap2.Lead()
	if lead2.Text != "1/2" || lead2.Severity != core.SeverityCritical {
		t.Fatalf("partial outage lead = %+v", lead2)
	}

	// 3. Single server at critical CPU -> StatusError.
	sHot := s1
	sHot.CPU = 97
	snapHot := snapshotFor([]core.Server{sHot}, now)
	if snapHot.Status != core.StatusError {
		t.Fatalf("critical cpu status = %v, want StatusError", snapHot.Status)
	}
}

type fakeRunner struct {
	mu    sync.Mutex
	calls int
	err   error
	out   string
}

func (f *fakeRunner) Run(_ context.Context, _ Target, _ string) (string, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return "", -1, f.err
	}
	return f.out, 8, nil
}

func (f *fakeRunner) Close() {}

func TestInstanceBackoffAndForcePoll(t *testing.T) {
	m := Manifest()
	settings := plugin.NewSettings(m.Settings)
	settings.Set("targets", "box=root@10.0.0.9")
	env := plugin.NewEnv(m.ID, m, settings)

	fr := &fakeRunner{err: errors.New("connection refused")}
	in := &instance{
		env:     env,
		visible: true,
		newRunner: func(_, _ string) runner {
			return fr
		},
		hosts: map[string]*hostState{},
	}

	// First failure triggers backoff.
	in.runOnce(context.Background(), false)
	if fr.calls != 1 {
		t.Fatalf("calls = %d, want 1", fr.calls)
	}
	if env.Snapshot().Status != core.StatusError {
		t.Fatalf("status = %v, want StatusError", env.Snapshot().Status)
	}

	// Immediate non-forced poll must respect backoff and skip dialing.
	in.runOnce(context.Background(), false)
	if fr.calls != 1 {
		t.Fatalf("backoff should skip non-forced poll, got calls=%d", fr.calls)
	}

	// Forced poll (manual Refresh) must bypass backoff and recover when healthy.
	fr.err = nil
	fr.out = "---STAT0---\ncpu 100 0 0 900\n---STAT---\ncpu 200 0 0 1800\n---MEM---\nMemTotal: 1000 kB\nMemAvailable: 500 kB\n---LOAD---\n0.10 0.10 0.10\n"
	in.runOnce(context.Background(), true)
	if fr.calls != 2 {
		t.Fatalf("forced poll should retry immediately, calls=%d", fr.calls)
	}
	if env.Snapshot().Status != core.StatusOK {
		t.Fatalf("expected recovery to StatusOK, got %v", env.Snapshot().Status)
	}
}

// TestAuthFallsBackToAgentWhenLocalKeyRejected locks down P1 #2: when a local
// unencrypted private key exists (and is rejected by the server), x/crypto/ssh
// must still try keys from the SSH agent inside the same publickey AuthMethod.
func TestAuthFallsBackToAgentWhenLocalKeyRejected(t *testing.T) {
	dir := t.TempDir()
	wrongKeyPath, _ := writeTestPrivateKey(t, dir, "wrong_id_ed25519")

	// Generate the real key accepted by the server and load it ONLY into a mock SSH agent.
	_, realPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ed25519: %v", err)
	}
	realSigner, err := ssh.NewSignerFromKey(realPriv)
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	kr := agent.NewKeyring()
	if err := kr.Add(agent.AddedKey{PrivateKey: realPriv}); err != nil {
		t.Fatalf("keyring add: %v", err)
	}

	srv := startMockSSHServer(t, realSigner.PublicKey(), nil, func(cmd string, _ int32) string {
		return "---OS---\nagent-ok\n6.8.0\n"
	})
	host, portStr, _ := net.SplitHostPort(srv.ln.Addr().String())
	var port int
	fmt.Sscanf(portStr, "%d", &port)
	target := Target{Name: "agent-box", Raw: "agent-box", Host: host, Port: port, User: "root"}

	tr := newSSHTransport("", wrongKeyPath, nil)
	tr.dialAgent = func() (io.ReadWriteCloser, error) {
		c1, c2 := net.Pipe()
		go func() {
			defer c2.Close()
			_ = agent.ServeAgent(kr, c2)
		}()
		return c1, nil
	}
	defer tr.Close()

	out, _, err := tr.Run(context.Background(), target, probeCommand)
	if err != nil {
		t.Fatalf("expected fallback to SSH agent key to succeed, got err: %v", err)
	}
	if !strings.Contains(out, "agent-ok") {
		t.Fatalf("unexpected output: %q", out)
	}
}

// TestKnownHostsCorruptFailsClosed locks down P1 #5: a corrupt known_hosts file
// must reject connections rather than silently failing open.
func TestKnownHostsCorruptFailsClosed(t *testing.T) {
	dir := t.TempDir()
	keyPath, clientPK := writeTestPrivateKey(t, dir, "id_ed25519")
	srv := startMockSSHServer(t, clientPK, nil, func(string, int32) string { return "" })

	badKH := filepath.Join(dir, "known_hosts")
	if err := os.WriteFile(badKH, []byte("not a valid known_hosts line !!!\n"), 0o600); err != nil {
		t.Fatalf("write bad known_hosts: %v", err)
	}

	host, portStr, _ := net.SplitHostPort(srv.ln.Addr().String())
	var port int
	fmt.Sscanf(portStr, "%d", &port)
	target := Target{Name: "kh-box", Raw: "kh-box", Host: host, Port: port, User: "root"}

	tr := newSSHTransport("", keyPath, nil)
	tr.knownHostsPath = badKH
	defer tr.Close()

	_, _, err := tr.Run(context.Background(), target, probeCommand)
	if !errors.Is(err, errKnownHostsBad) {
		t.Fatalf("expected errKnownHostsBad on corrupt known_hosts, got %v", err)
	}
}

// TestSyncTargetsDeduplicatesResolvedAliases locks down P1 #3.
func TestSyncTargetsDeduplicatesResolvedAliases(t *testing.T) {
	home := t.TempDir()
	sshDir := filepath.Join(home, ".ssh")
	_ = os.MkdirAll(sshDir, 0o700)
	_ = os.WriteFile(filepath.Join(sshDir, "config"), []byte("Host prod\n  HostName 10.0.0.5\n  User root\n  Port 22\n"), 0o600)

	m := Manifest()
	settings := plugin.NewSettings(m.Settings)
	env := plugin.NewEnv(m.ID, m, settings)
	in := &instance{
		env:     env,
		homeDir: home,
		visible: true,
		newRunner: func(_, _ string) runner {
			return &fakeRunner{}
		},
		hosts: map[string]*hostState{},
	}

	active := in.syncTargets("prod, prod:22, root@prod", "")
	if len(active) != 1 {
		t.Fatalf("resolved duplicate targets = %d, want 1", len(active))
	}
}

// TestParseEdgeCases covers @host rejection, top-level SSH config + Include,
// BusyBox sleep-1 uptime delta, and root overlay mount retention.
func TestParseEdgeCases(t *testing.T) {
	// Reject "@10.0.0.2" with empty user.
	if got := ParseTargets("@10.0.0.2"); len(got) != 0 {
		t.Fatalf("expected @10.0.0.2 to be rejected, got %+v", got)
	}

	// Top-level directive + Include after Host block.
	dir := t.TempDir()
	incPath := filepath.Join(dir, "extra.conf")
	_ = os.WriteFile(incPath, []byte("Host extra\n  HostName 10.9.9.9\n  Port 2202\n"), 0o600)
	mainCfg := "User topuser\nHost a\n  HostName 10.0.0.1\nInclude extra.conf\n"
	cfg := ParseSSHConfig(bufio.NewScanner(strings.NewReader(mainCfg)), dir, dir, 0)
	extra := cfg.Resolve(ParseTargets("extra")[0], "fallback")
	if extra.Host != "10.9.9.9" || extra.Port != 2202 || extra.User != "topuser" {
		t.Fatalf("Include + top-level resolve = %+v", extra)
	}

	// BusyBox 1s sleep delta via UP0/UP + root overlay mount kept.
	out := strings.Join([]string{
		"---UP0---",
		"1000.00 2000.00",
		"---NET0---",
		"  eth0: 1000 1 0 0 0 0 0 0 500 1 0 0 0 0 0 0",
		"---UP---",
		"1001.00 2001.00",
		"---NET---",
		"  eth0: 2000 2 0 0 0 0 0 0 1500 2 0 0 0 0 0 0",
		"---DF---",
		"Filesystem 1024-blocks Used Available Capacity Mounted on",
		"overlay 10240 5120 5120 50% /",
		"overlay 10240 5120 5120 50% /var/lib/docker/overlay2/abc/merged",
	}, "\n")
	raw := parseProbeOutput(out, time.Now())
	srv, _ := buildServerSample(Target{Name: "openwrt", Host: "192.168.1.1", Port: 22}, raw, prevCounters{}, 5, nil)
	if !srv.HasNetRate || math.Abs(srv.NetRxRate-1000) > 1 {
		t.Fatalf("BusyBox 1s delta net rx = %.2f, want 1000 B/s", srv.NetRxRate)
	}
	if len(srv.Disks) != 1 || srv.Disks[0].Mount != "/" {
		t.Fatalf("root overlay mount should be retained, got %+v", srv.Disks)
	}
}

// TestConcurrentStopAndPollClosesAllRunners locks down P1 #4.
func TestConcurrentStopAndPollClosesAllRunners(t *testing.T) {
	m := Manifest()
	settings := plugin.NewSettings(m.Settings)
	settings.Set("targets", "box=root@10.0.0.9")
	env := plugin.NewEnv(m.ID, m, settings)

	var closed atomic.Int32
	in := &instance{
		env:     env,
		visible: true,
		newRunner: func(_, _ string) runner {
			return &closingRunner{onClose: func() { closed.Add(1) }}
		},
		hosts: map[string]*hostState{},
	}

	in.Start()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			in.Poll()
		}
	}()
	go func() {
		defer wg.Done()
		time.Sleep(5 * time.Millisecond)
		in.Stop()
	}()
	wg.Wait()

	if closed.Load() == 0 {
		t.Fatal("expected runner Close() to be called on Stop")
	}
}

type closingRunner struct {
	onClose func()
}

func (c *closingRunner) Run(ctx context.Context, _ Target, _ string) (string, int, error) {
	select {
	case <-ctx.Done():
		return "", -1, ctx.Err()
	case <-time.After(2 * time.Millisecond):
		return "---OS---\nbox\n6.8\n", 2, nil
	}
}

func (c *closingRunner) Close() {
	if c.onClose != nil {
		c.onClose()
	}
}

func TestSSHConfigProxyJumpResolutionAndCycleGuard(t *testing.T) {
	cfgText := strings.Join([]string{
		"Host bastion",
		"  HostName 198.51.100.1",
		"  User jumpuser",
		"  Port 2222",
		"",
		"Host mid",
		"  HostName 10.0.1.2",
		"  User ops",
		"  ProxyJump bastion",
		"",
		"Host prod",
		"  HostName 10.0.2.9",
		"  User deploy",
		"  ProxyJump mid",
		"",
		"Host direct",
		"  HostName 10.0.3.4",
		"  ProxyJump none",
		"",
		"Host loopA",
		"  HostName 10.0.9.1",
		"  ProxyJump loopB",
		"",
		"Host loopB",
		"  HostName 10.0.9.2",
		"  ProxyJump loopA",
	}, "\n")
	cfg := ParseSSHConfig(bufio.NewScanner(strings.NewReader(cfgText)), "/home/dev", "", 0)

	prod := cfg.Resolve(ParseTargets("prod")[0], "local")
	if len(prod.ProxyJumps) != 2 {
		t.Fatalf("prod ProxyJumps = %+v, want 2 flattened hops", prod.ProxyJumps)
	}
	if prod.ProxyJumps[0].Addr() != "198.51.100.1:2222" || prod.ProxyJumps[0].User != "jumpuser" {
		t.Errorf("first hop = %+v, want jumpuser@198.51.100.1:2222", prod.ProxyJumps[0])
	}
	if prod.ProxyJumps[1].Addr() != "10.0.1.2:22" || prod.ProxyJumps[1].User != "ops" {
		t.Errorf("second hop = %+v, want ops@10.0.1.2:22", prod.ProxyJumps[1])
	}

	direct := cfg.Resolve(ParseTargets("direct")[0], "local")
	if len(direct.ProxyJumps) != 0 {
		t.Errorf("ProxyJump none should yield 0 hops, got %+v", direct.ProxyJumps)
	}

	// Cycle guard must terminate and avoid infinite recursion.
	loopA := cfg.Resolve(ParseTargets("loopA")[0], "local")
	if len(loopA.ProxyJumps) != 1 || loopA.ProxyJumps[0].Alias != "loopB" {
		t.Errorf("cyclic ProxyJump = %+v, want single loopB hop", loopA.ProxyJumps)
	}
}

func TestEncryptedKeyReportsActionableError(t *testing.T) {
	dir := t.TempDir()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ed25519: %v", err)
	}
	block, err := ssh.MarshalPrivateKeyWithPassphrase(priv, "", []byte("secret-pass"))
	if err != nil {
		t.Fatalf("MarshalPrivateKeyWithPassphrase: %v", err)
	}
	encPath := filepath.Join(dir, "id_ed25519_enc")
	if err := os.WriteFile(encPath, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatalf("write encrypted key: %v", err)
	}

	var logs []string
	tr := newSSHTransport("", encPath, func(format string, args ...any) {
		logs = append(logs, fmt.Sprintf(format, args...))
	})
	tr.dialAgent = func() (io.ReadWriteCloser, error) {
		return nil, errors.New("agent unavailable")
	}

	authMethod, cleanup := tr.buildAuthMethod(context.Background(), Target{Host: "127.0.0.1", Port: 22, User: "root"})
	defer cleanup()

	// Exercise the PublicKeysCallback by dialing a mock server (or triggering handshake).
	srv := startMockSSHServer(t, nil, nil, func(string, int32) string { return "" })
	_ = authMethod
	host, portStr, _ := net.SplitHostPort(srv.ln.Addr().String())
	var port int
	fmt.Sscanf(portStr, "%d", &port)
	_, _, runErr := tr.Run(context.Background(), Target{Name: "enc", Host: host, Port: port, User: "root"}, probeCommand)
	if !errors.Is(runErr, errEncryptedKey) {
		t.Fatalf("expected errEncryptedKey, got %v", runErr)
	}
	if got := formatSSHError(runErr); got != "私钥已加密(需ssh-add)" {
		t.Errorf("formatSSHError = %q, want 私钥已加密(需ssh-add)", got)
	}
	if !strings.Contains(strings.Join(logs, "\n"), "ssh-add") {
		t.Errorf("expected actionable ssh-add log message, got %v", logs)
	}
}

// TestRunOncePublishDoesNotHoldRunMu ensures env.Publish is never invoked
// while holding runMu, preventing AB-BA deadlocks with closeAllRunners/Stop.
func TestRunOncePublishDoesNotHoldRunMu(t *testing.T) {
	m := Manifest()
	settings := plugin.NewSettings(m.Settings)
	env := plugin.NewEnv("servers", m, settings)
	in := &instance{
		env:       env,
		homeDir:   t.TempDir(),
		hosts:     map[string]*hostState{},
		newRunner: func(string, string) runner { return &fakeRunner{} },
	}
	done := make(chan struct{})
	env.SetPublishHook(func(string, core.Snapshot) {
		in.closeAllRunners()
	})
	go func() {
		defer close(done)
		in.runOnce(context.Background(), true)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("runOnce deadlocked holding runMu during Publish")
	}
}
