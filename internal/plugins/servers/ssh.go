package servers

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

const (
	sshDialTimeout  = 6 * time.Second
	sshCmdTimeout   = 5 * time.Second
	maxProbeOutSize = 512 * 1024 // 512 KiB safety cap per exec output
)

var (
	errHostKeyMismatch = errors.New("主机指纹变更")
	errKnownHostsBad   = errors.New("known_hosts 格式异常")
	errNoAuthMethod    = errors.New("未找到可用密钥")
)

type sshTransport struct {
	mu      sync.Mutex
	client  *ssh.Client
	homeDir string
	keyPath string
	logf    func(string, ...any)

	// Remember first-seen fingerprints across reconnects (TOFU) so mid-session
	// key changes are caught and unknown-host notices are logged only once.
	tofuMu        sync.Mutex
	tofuKeys      map[string]string
	loggedBadKH   bool

	// Optional test overrides.
	knownHostsPath string
	hostKeyCB      ssh.HostKeyCallback
	dialAgent      func() (io.ReadWriteCloser, error)
}

func newSSHTransport(homeDir, keyPath string, logf func(string, ...any)) *sshTransport {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	return &sshTransport{
		homeDir:   homeDir,
		keyPath:   keyPath,
		logf:      logf,
		tofuKeys:  map[string]string{},
		dialAgent: dialSSHAgent,
	}
}

func (tr *sshTransport) Close() {
	tr.mu.Lock()
	c := tr.client
	tr.client = nil
	tr.mu.Unlock()
	if c != nil {
		_ = c.Close()
	}
}

// Run executes cmd on target using a persistent SSH connection. If an existing
// pooled connection fails, it reconnects once and retries the command.
func (tr *sshTransport) Run(ctx context.Context, target Target, cmd string) (string, int, error) {
	tr.mu.Lock()
	c := tr.client
	tr.mu.Unlock()

	if c != nil {
		start := time.Now()
		out, err := execSSHCommand(ctx, c, cmd)
		if err == nil {
			return out, int(time.Since(start).Milliseconds()), nil
		}
		tr.dropClient(c)
		if ctx.Err() != nil {
			return "", -1, ctx.Err()
		}
	}

	newClient, err := tr.dial(ctx, target)
	if err != nil {
		return "", -1, err
	}
	tr.mu.Lock()
	old := tr.client
	tr.client = newClient
	tr.mu.Unlock()
	if old != nil && old != newClient {
		_ = old.Close()
	}

	start := time.Now()
	out, err := execSSHCommand(ctx, newClient, cmd)
	if err != nil {
		tr.dropClient(newClient)
		return "", -1, err
	}
	return out, int(time.Since(start).Milliseconds()), nil
}

func (tr *sshTransport) dropClient(c *ssh.Client) {
	tr.mu.Lock()
	if tr.client == c {
		tr.client = nil
	}
	tr.mu.Unlock()
	if c != nil {
		_ = c.Close()
	}
}

func (tr *sshTransport) dial(ctx context.Context, target Target) (*ssh.Client, error) {
	dialCtx, cancel := context.WithTimeout(ctx, sshDialTimeout)
	defer cancel()

	authMethod, cleanupAuth := tr.buildAuthMethod(dialCtx, target)
	defer cleanupAuth()

	hkcb := tr.hostKeyCB
	if hkcb == nil {
		khPath := tr.knownHostsPath
		if khPath == "" && tr.homeDir != "" {
			khPath = filepath.Join(tr.homeDir, ".ssh", "known_hosts")
		}
		hkcb = tr.makeHostKeyCallback(khPath)
	}

	cfg := &ssh.ClientConfig{
		User:            target.User,
		Auth:            []ssh.AuthMethod{authMethod},
		HostKeyCallback: hkcb,
		Timeout:         sshDialTimeout,
	}

	addr := target.Addr()
	var d net.Dialer
	rawConn, err := d.DialContext(dialCtx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	stopCancel := context.AfterFunc(dialCtx, func() {
		_ = rawConn.Close()
		cleanupAuth()
	})
	defer stopCancel()

	if dl, ok := dialCtx.Deadline(); ok {
		_ = rawConn.SetDeadline(dl)
	}
	c, chans, reqs, err := ssh.NewClientConn(rawConn, addr, cfg)
	if err != nil {
		_ = rawConn.Close()
		return nil, err
	}
	_ = rawConn.SetDeadline(time.Time{})
	return ssh.NewClient(c, chans, reqs), nil
}

func execSSHCommand(parent context.Context, client *ssh.Client, cmd string) (string, error) {
	ctx, cancel := context.WithTimeout(parent, sshCmdTimeout)
	defer cancel()

	type sessRes struct {
		sess *ssh.Session
		err  error
	}
	ch := make(chan sessRes, 1)
	go func() {
		s, err := client.NewSession()
		ch <- sessRes{s, err}
	}()

	var sess *ssh.Session
	select {
	case <-ctx.Done():
		_ = client.Close()
		return "", ctx.Err()
	case res := <-ch:
		if res.err != nil {
			return "", res.err
		}
		sess = res.sess
	}
	defer sess.Close()

	stop := context.AfterFunc(ctx, func() {
		_ = sess.Close()
		_ = client.Close()
	})
	defer stop()

	stdout, err := sess.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := sess.Start(cmd); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", err
	}
	data, readErr := io.ReadAll(io.LimitReader(stdout, maxProbeOutSize))
	waitErr := sess.Wait()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if readErr != nil {
		return "", readErr
	}
	if waitErr != nil && len(data) == 0 {
		return "", waitErr
	}
	return string(data), nil
}

// buildAuthMethod returns a SINGLE ssh.PublicKeysCallback aggregating both
// local unencrypted private keys and the OpenSSH Agent (deduplicated by public
// key). Merging them into one AuthMethod is critical because x/crypto/ssh marks
// "publickey" as tried after the first publickey AuthMethod and skips any second
// publickey AuthMethod.
func (tr *sshTransport) buildAuthMethod(dialCtx context.Context, target Target) (ssh.AuthMethod, func()) {
	var mu sync.Mutex
	var agentConn io.ReadWriteCloser
	var closed bool

	cleanup := func() {
		mu.Lock()
		closed = true
		c := agentConn
		agentConn = nil
		mu.Unlock()
		if c != nil {
			_ = c.Close()
		}
	}

	callback := func() ([]ssh.Signer, error) {
		var signers []ssh.Signer
		seenPath := map[string]bool{}
		seenPub := map[string]bool{}

		addSigner := func(s ssh.Signer) {
			if s == nil {
				return
			}
			pubKey := string(s.PublicKey().Marshal())
			if seenPub[pubKey] {
				return
			}
			seenPub[pubKey] = true
			signers = append(signers, s)
		}

		tryKey := func(p string) {
			p = expandHome(strings.TrimSpace(p), tr.homeDir)
			if p == "" {
				return
			}
			clean := filepath.Clean(p)
			if seenPath[clean] {
				return
			}
			seenPath[clean] = true
			data, err := os.ReadFile(clean)
			if err != nil {
				return
			}
			signer, err := ssh.ParsePrivateKey(data)
			if err != nil {
				// Passphrase-protected keys are served by the OpenSSH Agent below.
				return
			}
			addSigner(signer)
		}

		// 1. Explicit IdentityFile directives from ~/.ssh/config.
		for _, p := range target.IdentityFiles {
			tryKey(p)
		}
		// 2. Optional default key configured in SeeAll settings.
		if tr.keyPath != "" {
			tryKey(tr.keyPath)
		}
		// 3. Standard ~/.ssh default keys.
		if tr.homeDir != "" {
			for _, name := range []string{"id_ed25519", "id_ecdsa", "id_rsa"} {
				tryKey(filepath.Join(tr.homeDir, ".ssh", name))
			}
		}

		// 4. OpenSSH Agent (append deduplicated signers so passphrase-protected
		// keys and hardware tokens work seamlessly even when other local keys exist).
		dialFn := tr.dialAgent
		if dialFn == nil {
			dialFn = dialSSHAgent
		}
		if dialCtx.Err() == nil {
			if conn, err := dialFn(); err == nil {
				mu.Lock()
				if closed {
					mu.Unlock()
					_ = conn.Close()
				} else {
					agentConn = conn
					mu.Unlock()
					ag := agent.NewClient(conn)
					if agSigners, err := ag.Signers(); err == nil {
						for _, s := range agSigners {
							addSigner(s)
						}
					}
				}
			}
		}

		if len(signers) == 0 {
			return nil, errNoAuthMethod
		}
		return signers, nil
	}

	return ssh.PublicKeysCallback(callback), cleanup
}

// makeHostKeyCallback verifies host keys against ~/.ssh/known_hosts.
// - Known host with matching key -> allow.
// - Known host with CHANGED key -> reject with errHostKeyMismatch (MITM protection).
// - known_hosts file exists but fails to parse -> fail-closed (reject with errKnownHostsBad).
// - First-time unknown host -> TOFU read-only (remember fingerprint in memory across reconnects).
func (tr *sshTransport) makeHostKeyCallback(knownHostsPath string) ssh.HostKeyCallback {
	var khCallback ssh.HostKeyCallback
	var khLoadErr error
	if knownHostsPath != "" {
		if _, err := os.Stat(knownHostsPath); err == nil {
			cb, err := knownhosts.New(knownHostsPath)
			if err != nil {
				khLoadErr = err
			} else {
				khCallback = cb
			}
		} else if !os.IsNotExist(err) {
			khLoadErr = err
		}
	}

	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		if khLoadErr != nil {
			tr.tofuMu.Lock()
			if !tr.loggedBadKH {
				tr.loggedBadKH = true
				tr.logf("servers: 读取 %s 失败（%v），已拒绝连接以防指纹绕过", knownHostsPath, khLoadErr)
			}
			tr.tofuMu.Unlock()
			return fmt.Errorf("%w: %v", errKnownHostsBad, khLoadErr)
		}

		if khCallback != nil {
			err := khCallback(hostname, remote, key)
			if err == nil {
				return nil
			}
			var keyErr *knownhosts.KeyError
			if !errors.As(err, &keyErr) {
				return err
			}
			if len(keyErr.Want) > 0 {
				return fmt.Errorf("%w: %s", errHostKeyMismatch, hostname)
			}
		}

		// Unknown host (not in known_hosts): apply in-memory TOFU pinning across reconnects.
		fp := ssh.FingerprintSHA256(key)
		tr.tofuMu.Lock()
		prevFP, seen := tr.tofuKeys[hostname]
		if !seen {
			tr.tofuKeys[hostname] = fp
			tr.logf("servers: %s 未在 known_hosts 中记录，已按首次连接放行（指纹 %s）", hostname, fp)
		}
		tr.tofuMu.Unlock()
		if seen && !bytes.Equal([]byte(prevFP), []byte(fp)) {
			return fmt.Errorf("%w: %s", errHostKeyMismatch, hostname)
		}
		return nil
	}
}

// formatSSHError maps verbose crypto/net errors into short user-facing Chinese labels.
func formatSSHError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, errHostKeyMismatch) {
		return "指纹变更"
	}
	if errors.Is(err, errKnownHostsBad) {
		return "known_hosts 异常"
	}
	if errors.Is(err, errNoAuthMethod) {
		return "未找到密钥"
	}
	var ne net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
		return "连接超时"
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "unable to authenticate"), strings.Contains(msg, "no supported methods remain"):
		return "认证失败"
	case strings.Contains(msg, "connection refused"), strings.Contains(msg, "actively refused"):
		return "拒绝连接"
	case strings.Contains(msg, "no such host"), strings.Contains(msg, "lookup "):
		return "域名解析失败"
	case strings.Contains(msg, "network is unreachable"), strings.Contains(msg, "host is unreachable"):
		return "网络不可达"
	case strings.Contains(msg, "handshake failed"), strings.Contains(msg, "eof"):
		return "握手中断"
	default:
		return "连接失败"
	}
}
