// Package servers monitors remote Linux servers over SSH without installing
// any agent on the remote machine. It reuses ~/.ssh/config, local SSH keys, and
// the OpenSSH agent, polling lightweight /proc and df readings over persistent
// SSH connections.
package servers

import (
	"bufio"
	"net"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
)

const maxTargets = 12

// Target is one configured remote server entry before or after ~/.ssh/config
// resolution.
type Target struct {
	Name          string   // Display name (explicit label, alias, or host)
	Raw           string   // Original address token (e.g. "prod", "root@1.2.3.4:2222")
	Alias         string   // Host alias used for ~/.ssh/config matching
	Host          string   // Resolved hostname or IP
	Port          int      // Resolved SSH port (default 22)
	User          string   // Resolved SSH username
	IdentityFiles []string // Resolved key paths from ~/.ssh/config (in priority order)
	ProxyJumps    []Target // Resolved ProxyJump bastion hops, in dial order
}

// Addr returns host:port suitable for net.Dial / ssh.Dial.
func (t Target) Addr() string {
	port := t.Port
	if port <= 0 {
		port = 22
	}
	return net.JoinHostPort(t.Host, strconv.Itoa(port))
}

// ParseTargets parses a comma/semicolon/whitespace-separated server list into
// up to maxTargets entries. Supported forms:
//   - prod                       (SSH config alias or hostname)
//   - root@10.0.0.2              (user@host)
//   - root@10.0.0.2:2222         (user@host:port)
//   - 生产=root@10.0.0.2:2222    (display name = target)
//   - 家庭NAS=ssh://admin@nas:22 (display name = ssh:// URI)
func ParseTargets(raw string) []Target {
	raw = strings.NewReplacer("，", ",", "；", ",", ";", ",", "\r", " ", "\n", " ", "\t", " ").Replace(raw)
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' '
	})
	out := make([]Target, 0, len(parts))
	seen := map[string]bool{}
	for _, item := range parts {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		name := ""
		spec := item
		if eq := strings.IndexByte(item, '='); eq > 0 && eq < len(item)-1 {
			left := strings.TrimSpace(item[:eq])
			if !strings.Contains(left, "://") && !strings.Contains(left, "@") {
				name = left
				spec = strings.TrimSpace(item[eq+1:])
			}
		}
		t, ok := parseSpec(name, spec)
		if !ok {
			continue
		}
		dedup := strings.ToLower(t.User + "@" + t.Alias + ":" + strconv.Itoa(t.Port))
		if seen[dedup] {
			continue
		}
		seen[dedup] = true
		out = append(out, t)
		if len(out) >= maxTargets {
			break
		}
	}
	return out
}

func parseSpec(name, spec string) (Target, bool) {
	if spec == "" {
		return Target{}, false
	}
	raw := spec
	var usr, host string
	var port int

	if strings.HasPrefix(strings.ToLower(spec), "ssh://") {
		u, err := url.Parse(spec)
		if err != nil || u.Hostname() == "" {
			return Target{}, false
		}
		host = u.Hostname()
		if u.User != nil {
			usr = u.User.Username()
		}
		if p := u.Port(); p != "" {
			if n, err := strconv.Atoi(p); err == nil && n > 0 && n <= 65535 {
				port = n
			} else {
				return Target{}, false
			}
		}
	} else {
		rest := spec
		if at := strings.LastIndexByte(rest, '@'); at >= 0 {
			if at == 0 {
				return Target{}, false
			}
			usr = strings.TrimSpace(rest[:at])
			rest = strings.TrimSpace(rest[at+1:])
		}
		if rest == "" {
			return Target{}, false
		}
		if h, p, err := net.SplitHostPort(rest); err == nil {
			n, err := strconv.Atoi(p)
			if err != nil || n <= 0 || n > 65535 || h == "" {
				return Target{}, false
			}
			host = h
			port = n
		} else {
			// Reject invalid bare characters or malformed brackets.
			if strings.ContainsAny(rest, " /\\") {
				return Target{}, false
			}
			host = strings.Trim(rest, "[]")
		}
	}

	if host == "" {
		return Target{}, false
	}
	if name == "" {
		name = host
	}
	return Target{
		Name:  name,
		Raw:   raw,
		Alias: host,
		Host:  host,
		Port:  port,
		User:  usr,
	}, true
}

// sshConfigBlock is one Host section parsed from ~/.ssh/config.
type sshConfigBlock struct {
	patterns      []string
	hostName      string
	user          string
	port          int
	identityFiles []string
	proxyJump     string
}

// SSHConfig holds parsed Host blocks from ~/.ssh/config.
type SSHConfig struct {
	blocks []sshConfigBlock
}

// LoadSSHConfig reads and parses ~/.ssh/config (silently returning an empty
// config if the file does not exist).
func LoadSSHConfig(homeDir string) *SSHConfig {
	if homeDir == "" {
		return &SSHConfig{}
	}
	path := filepath.Join(homeDir, ".ssh", "config")
	return loadSSHConfigFile(path, homeDir, 0)
}

func loadSSHConfigFile(path, homeDir string, depth int) *SSHConfig {
	if depth > 4 {
		return &SSHConfig{}
	}
	f, err := os.Open(path)
	if err != nil {
		return &SSHConfig{}
	}
	defer f.Close()
	return ParseSSHConfig(bufio.NewScanner(f), homeDir, filepath.Dir(path), depth)
}

// ParseSSHConfig parses OpenSSH client config lines. OpenSSH uses first-match
// wins semantics for single-valued directives (HostName, User, Port) and
// accumulates IdentityFile entries in order. Top-level directives before any
// Host block apply as a wildcard block ("*").
func ParseSSHConfig(sc *bufio.Scanner, homeDir, baseDir string, depth int) *SSHConfig {
	cfg := &SSHConfig{}
	// curIdx == -2 means inside an unsupported Match block (skip directives).
	// curIdx == -1 means top-level before any Host block (lazy wildcard block).
	curIdx := -1

	ensureTopBlock := func() *sshConfigBlock {
		if curIdx == -1 {
			cfg.blocks = append(cfg.blocks, sshConfigBlock{patterns: []string{"*"}})
			curIdx = len(cfg.blocks) - 1
		}
		return &cfg.blocks[curIdx]
	}

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = stripSSHComment(line)
		key, val := splitSSHDirective(line)
		if key == "" || val == "" {
			continue
		}
		lkey := strings.ToLower(key)
		switch lkey {
		case "host":
			pats := splitSSHArgs(val)
			if len(pats) == 0 {
				curIdx = -2
				continue
			}
			cfg.blocks = append(cfg.blocks, sshConfigBlock{patterns: pats})
			curIdx = len(cfg.blocks) - 1
		case "match":
			// Stop applying directives to the previous Host block when a Match
			// block begins.
			curIdx = -2
		case "include":
			// Support Include at top-level or after Host blocks (common in
			// VS Code / Colima / OrbStack configs). Skip inside Match blocks.
			if curIdx != -2 && depth < 4 {
				for _, pat := range splitSSHArgs(val) {
					p := expandHome(pat, homeDir)
					if !filepath.IsAbs(p) && baseDir != "" {
						p = filepath.Join(baseDir, p)
					}
					matches, _ := filepath.Glob(p)
					for _, m := range matches {
						sub := loadSSHConfigFile(m, homeDir, depth+1)
						cfg.blocks = append(cfg.blocks, sub.blocks...)
					}
				}
			}
		default:
			if curIdx == -2 {
				continue
			}
			b := ensureTopBlock()
			switch lkey {
			case "hostname":
				if b.hostName == "" {
					b.hostName = unquoteSSH(val)
				}
			case "user":
				if b.user == "" {
					b.user = unquoteSSH(val)
				}
			case "port":
				if b.port == 0 {
					if n, err := strconv.Atoi(unquoteSSH(val)); err == nil && n > 0 && n <= 65535 {
						b.port = n
					}
				}
			case "identityfile":
				p := expandHome(unquoteSSH(val), homeDir)
				if p != "" {
					b.identityFiles = append(b.identityFiles, p)
				}
			case "proxyjump":
				if b.proxyJump == "" {
					b.proxyJump = unquoteSSH(val)
				}
			}
		}
	}
	return cfg
}

// Resolve applies matching ~/.ssh/config directives to a Target without
// overriding explicit user or port provided in the target string itself.
func (cfg *SSHConfig) Resolve(t Target, defaultUser string) Target {
	return cfg.resolve(t, defaultUser, map[string]bool{}, 0)
}

func (cfg *SSHConfig) resolve(t Target, defaultUser string, visited map[string]bool, depth int) Target {
	out := t
	proxyJump := ""
	if cfg != nil {
		hostName := ""
		cfgUser := ""
		cfgPort := 0
		var idFiles []string
		seenKey := map[string]bool{}

		for _, b := range cfg.blocks {
			if !matchSSHHostPatterns(t.Alias, b.patterns) {
				continue
			}
			if hostName == "" && b.hostName != "" {
				hostName = strings.ReplaceAll(b.hostName, "%h", t.Alias)
			}
			if cfgUser == "" && b.user != "" {
				cfgUser = b.user
			}
			if cfgPort == 0 && b.port > 0 {
				cfgPort = b.port
			}
			if proxyJump == "" && b.proxyJump != "" {
				proxyJump = b.proxyJump
			}
			for _, id := range b.identityFiles {
				if !seenKey[id] {
					seenKey[id] = true
					idFiles = append(idFiles, id)
				}
			}
		}
		if hostName != "" {
			out.Host = hostName
		}
		if out.User == "" && cfgUser != "" {
			out.User = cfgUser
		}
		if out.Port == 0 && cfgPort > 0 {
			out.Port = cfgPort
		}
		out.IdentityFiles = idFiles
	}
	if out.Port <= 0 {
		out.Port = 22
	}
	if out.User == "" {
		out.User = defaultUser
	}
	if out.User == "" {
		out.User = "root"
	}
	if proxyJump != "" && !strings.EqualFold(strings.TrimSpace(proxyJump), "none") && depth < 4 {
		selfKey := strings.ToLower(t.Alias)
		visited[selfKey] = true
		defer delete(visited, selfKey)

		hops := strings.Split(proxyJump, ",")
		var resolvedHops []Target
		for _, rawHop := range hops {
			rawHop = strings.TrimSpace(rawHop)
			if rawHop == "" || strings.EqualFold(rawHop, "none") {
				continue
			}
			hop, ok := parseSpec("", rawHop)
			if !ok {
				continue
			}
			hopKey := strings.ToLower(hop.Alias)
			if visited[hopKey] {
				continue
			}
			resolved := cfg.resolve(hop, defaultUser, visited, depth+1)
			// Flatten nested ProxyJump chains in dial order before this hop.
			if len(resolved.ProxyJumps) > 0 {
				resolvedHops = append(resolvedHops, resolved.ProxyJumps...)
				resolved.ProxyJumps = nil
			}
			resolvedHops = append(resolvedHops, resolved)
			if len(resolvedHops) >= 4 {
				resolvedHops = resolvedHops[:4]
				break
			}
		}
		out.ProxyJumps = resolvedHops
	}
	return out
}

func currentLocalUsername() string {
	u, err := user.Current()
	if err != nil || u.Username == "" {
		return "root"
	}
	name := u.Username
	if idx := strings.LastIndexByte(name, '\\'); idx >= 0 {
		name = name[idx+1:]
	}
	return name
}

func matchSSHHostPatterns(alias string, patterns []string) bool {
	matched := false
	for _, pat := range patterns {
		neg := false
		if strings.HasPrefix(pat, "!") {
			neg = true
			pat = pat[1:]
		}
		if pat == "" {
			continue
		}
		if wildcardMatch(pat, alias) {
			if neg {
				return false
			}
			matched = true
		}
	}
	return matched
}

// wildcardMatch matches OpenSSH Host patterns supporting '*' and '?'.
func wildcardMatch(pattern, s string) bool {
	p, t := 0, 0
	starIdx, matchIdx := -1, 0
	for t < len(s) {
		if p < len(pattern) && (pattern[p] == '?' || pattern[p] == s[t]) {
			p++
			t++
		} else if p < len(pattern) && pattern[p] == '*' {
			starIdx = p
			matchIdx = t
			p++
		} else if starIdx != -1 {
			p = starIdx + 1
			matchIdx++
			t = matchIdx
		} else {
			return false
		}
	}
	for p < len(pattern) && pattern[p] == '*' {
		p++
	}
	return p == len(pattern)
}

func stripSSHComment(line string) string {
	inQuote := false
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '"':
			inQuote = !inQuote
		case '#':
			if !inQuote {
				return strings.TrimSpace(line[:i])
			}
		}
	}
	return line
}

func splitSSHDirective(line string) (string, string) {
	// OpenSSH allows "Key Value" or "Key=Value".
	idx := strings.IndexAny(line, " \t=")
	if idx <= 0 {
		return "", ""
	}
	key := strings.TrimSpace(line[:idx])
	val := strings.TrimSpace(line[idx+1:])
	val = strings.TrimLeft(val, "= \t")
	return key, val
}

func splitSSHArgs(val string) []string {
	var out []string
	var cur strings.Builder
	inQuote := false
	for i := 0; i < len(val); i++ {
		ch := val[i]
		switch {
		case ch == '"':
			inQuote = !inQuote
		case !inQuote && (ch == ' ' || ch == '\t'):
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteByte(ch)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func unquoteSSH(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return s
}

func expandHome(p, homeDir string) string {
	if p == "" || homeDir == "" {
		return p
	}
	if p == "~" {
		return homeDir
	}
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		return filepath.Join(homeDir, p[2:])
	}
	return p
}
