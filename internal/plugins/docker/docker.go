// Package docker watches local Docker Engine containers directly over the
// Windows named pipe (\\.\pipe\docker_engine) or Unix socket — zero external
// CLI processes, zero presence when Docker is not running (HideWhenOffline).
package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"seeall/internal/core"
	"seeall/internal/plugin"
)

const (
	visibleActiveInterval = 8 * time.Second
	hiddenActiveInterval  = 30 * time.Second
	idleBackoffInterval   = 60 * time.Second
	requestTimeout        = 2 * time.Second
	actionTimeout         = 12 * time.Second
	maxBodyBytes          = 2 << 20
)

// Manifest describes the local Docker plugin.
func Manifest() plugin.Manifest {
	return plugin.Manifest{
		ID:              "docker",
		Name:            "Docker",
		Summary:         "本机 Docker 容器运行状态与一键启停",
		Kind:            plugin.KindNetwork,
		Icon:            "docker",
		DefaultInstance: "Docker",
		Combined:        true,
		HideWhenOffline: true,
		Settings: []plugin.Setting{
			{
				Key:         "pipe",
				Label:       "引擎通道",
				Type:        plugin.SettingText,
				Default:     "",
				Placeholder: "默认 docker_engine 或 tcp://host:2375",
				Description: "留空自动连接本机 Docker 引擎，支持 tcp:// 地址，未启动时自动隐藏",
				Wide:        true,
			},
		},
	}
}

// Plugin is the local Docker container monitor.
type Plugin struct{}

// Manifest implements plugin.Plugin.
func (Plugin) Manifest() plugin.Manifest { return Manifest() }

// New implements plugin.Plugin.
func (Plugin) New(env *plugin.Env) plugin.Instance {
	return &instance{
		env:     env,
		visible: true,
		list:    listContainers,
	}
}

type instance struct {
	env  *plugin.Env
	list func(ctx context.Context, pipePath string) ([]core.Container, error)

	mu             sync.Mutex
	started        bool
	visible        bool
	active         bool
	publishedEmpty bool
	ctx            context.Context
	cancel         context.CancelFunc
	wake           chan struct{}
	wg             sync.WaitGroup
}

// Start implements plugin.Instance.
func (in *instance) Start() {
	in.mu.Lock()
	if in.started {
		in.mu.Unlock()
		return
	}
	in.started = true
	in.ctx, in.cancel = context.WithCancel(context.Background())
	in.wake = make(chan struct{}, 1)
	ctx, wake := in.ctx, in.wake
	in.wg.Add(1)
	in.mu.Unlock()

	go func() {
		defer in.wg.Done()
		in.runOnce(ctx)
		timer := time.NewTimer(in.currentInterval())
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-wake:
				in.runOnce(ctx)
				resetTimer(timer, in.currentInterval())
			case <-timer.C:
				in.runOnce(ctx)
				resetTimer(timer, in.currentInterval())
			}
		}
	}()
}

// Stop implements plugin.Instance.
func (in *instance) Stop() {
	in.mu.Lock()
	if !in.started {
		in.mu.Unlock()
		return
	}
	in.started = false
	cancel := in.cancel
	in.cancel = nil
	in.wake = nil
	in.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	in.wg.Wait()
}

// Poll implements plugin.Instance.
func (in *instance) Poll() {
	in.mu.Lock()
	wake := in.wake
	started := in.started
	in.mu.Unlock()
	if started && wake != nil {
		select {
		case wake <- struct{}{}:
		default:
		}
		return
	}
	in.runOnce(context.Background())
}

// SetVisible adapts Docker polling frequency to panel visibility.
func (in *instance) SetVisible(visible bool) {
	in.mu.Lock()
	changed := in.visible != visible
	in.visible = visible
	wake := in.wake
	in.mu.Unlock()
	if changed && wake != nil {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

// OnResume refreshes container states promptly after system wake.
func (in *instance) OnResume() { in.Poll() }

func (in *instance) currentInterval() time.Duration {
	in.mu.Lock()
	vis, active := in.visible, in.active
	in.mu.Unlock()
	if !active {
		if vis {
			return 20 * time.Second
		}
		return idleBackoffInterval
	}
	if vis {
		return visibleActiveInterval
	}
	return hiddenActiveInterval
}

func resetTimer(t *time.Timer, d time.Duration) {
	if !t.Stop() {
		select {
		case <-t.C:
		default:
		}
	}
	t.Reset(d)
}

func (in *instance) runOnce(parent context.Context) {
	if parent.Err() != nil {
		return
	}
	pipePath := strings.TrimSpace(in.env.Settings().Get("pipe"))
	ctx, cancel := context.WithTimeout(parent, requestTimeout)
	defer cancel()

	containers, err := in.list(ctx, pipePath)
	if err != nil {
		in.mu.Lock()
		in.active = false
		alreadyEmpty := in.publishedEmpty
		in.publishedEmpty = true
		in.mu.Unlock()
		if !alreadyEmpty {
			in.env.Publish(core.Snapshot{
				At:      time.Now(),
				Status:  core.StatusOffline,
				Primary: "containers",
			})
		}
		return
	}

	in.mu.Lock()
	in.active = true
	in.publishedEmpty = false
	in.mu.Unlock()

	in.env.Publish(snapshotFor(containers, time.Now()))
}

func dockerHTTPClient(pipePath string, timeout time.Duration) *http.Client {
	target := strings.TrimSpace(pipePath)
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				if addr, ok := parseTCPDockerAddr(target); ok {
					d := &net.Dialer{Timeout: timeout}
					return d.DialContext(ctx, "tcp", addr)
				}
				return dialDockerEngine(ctx, target)
			},
		},
	}
}

// parseTCPDockerAddr returns host:port when pipePath specifies a tcp:// or
// http:// Docker Engine endpoint (for WSL2 or remote daemons).
func parseTCPDockerAddr(raw string) (string, bool) {
	lower := strings.ToLower(raw)
	switch {
	case strings.HasPrefix(lower, "tcp://"):
		addr := strings.TrimRight(strings.TrimSpace(raw[6:]), "/")
		return addr, addr != ""
	case strings.HasPrefix(lower, "http://"):
		addr := strings.TrimRight(strings.TrimSpace(raw[7:]), "/")
		return addr, addr != ""
	default:
		return "", false
	}
}

type apiContainer struct {
	ID     string   `json:"Id"`
	Names  []string `json:"Names"`
	Image  string   `json:"Image"`
	State  string   `json:"State"`
	Status string   `json:"Status"`
	Ports  []struct {
		PrivatePort int    `json:"PrivatePort"`
		PublicPort  int    `json:"PublicPort"`
		Type        string `json:"Type"`
	} `json:"Ports"`
}

func listContainers(ctx context.Context, pipePath string) ([]core.Container, error) {
	client := dockerHTTPClient(pipePath, requestTimeout)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/containers/json?all=1", nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("docker API status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return nil, err
	}
	return parseContainersJSON(body)
}

var exitCodeRe = regexp.MustCompile(`Exited \((\d+)\)`)
var validContainerIDRe = regexp.MustCompile(`^[a-fA-F0-9]{6,64}$`)

func parseContainersJSON(body []byte) ([]core.Container, error) {
	var raw []apiContainer
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	out := make([]core.Container, 0, len(raw))
	for _, c := range raw {
		name := c.ID
		if len(name) > 12 {
			name = name[:12]
		}
		if len(c.Names) > 0 {
			n := strings.TrimPrefix(strings.TrimSpace(c.Names[0]), "/")
			if n != "" {
				name = n
			}
		}
		state := strings.ToLower(strings.TrimSpace(c.State))
		exitCode, hasExit := parseExitCode(c.Status)

		seenPort := map[int]bool{}
		var ports []string
		for _, p := range c.Ports {
			if p.PublicPort > 0 && !seenPort[p.PublicPort] {
				seenPort[p.PublicPort] = true
				ports = append(ports, fmt.Sprintf(":%d", p.PublicPort))
			}
		}
		sort.Strings(ports)
		if len(ports) > 3 {
			ports = append(ports[:3], "…")
		}
		id := c.ID
		if len(id) > 12 {
			id = id[:12]
		}
		out = append(out, core.Container{
			ID:       id,
			Name:     name,
			Image:    c.Image,
			State:    state,
			Status:   c.Status,
			ExitCode: exitCode,
			HasExit:  hasExit,
			Ports:    strings.Join(ports, " "),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := containerRank(out[i]), containerRank(out[j])
		if ri != rj {
			return ri < rj
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func parseExitCode(status string) (int, bool) {
	m := exitCodeRe.FindStringSubmatch(status)
	if len(m) != 2 {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return 0, false
	}
	return n, true
}

func isCrashed(c core.Container) bool {
	if c.State == "dead" || c.State == "restarting" {
		return true
	}
	return c.State == "exited" && c.HasExit && c.ExitCode != 0
}

func containerRank(c core.Container) int {
	switch {
	case isCrashed(c):
		return 0
	case c.State == "running":
		return 1
	case c.State == "paused":
		return 2
	default:
		return 3
	}
}

func snapshotFor(containers []core.Container, at time.Time) core.Snapshot {
	total := len(containers)
	running, crashed := 0, 0
	var runNames, crashNames, tipLines []string
	for _, c := range containers {
		if c.State == "running" {
			running++
			runNames = append(runNames, c.Name)
		}
		if isCrashed(c) {
			crashed++
			crashNames = append(crashNames, c.Name)
		}
		tipLines = append(tipLines, fmt.Sprintf("%s · %s", c.Name, c.Status))
	}

	status := core.StatusOK
	sev := core.SeverityOK
	badge := "运行中"
	title := ""
	text := fmt.Sprintf("%d/%d", running, total)
	pct := 0.0
	if total > 0 {
		pct = 100 * float64(running) / float64(total)
	}

	switch {
	case total == 0:
		text = "0"
		badge = "空闲"
		title = "引擎已就绪 · 无容器"
	case crashed > 0:
		status = core.StatusError
		sev = core.SeverityCritical
		badge = fmt.Sprintf("%d 异常", crashed)
		title = strings.Join(crashNames, "、") + " 异常退出"
	case running == 0:
		sev = core.SeverityInfo
		badge = "已全部停止"
		title = fmt.Sprintf("共 %d 个已停止容器", total)
	default:
		if len(runNames) <= 2 {
			title = strings.Join(runNames, " · ")
		} else {
			title = fmt.Sprintf("%s · %s 等 %d 个", runNames[0], runNames[1], len(runNames))
		}
	}

	if len(tipLines) > 8 {
		tipLines = append(tipLines[:8], fmt.Sprintf("…共 %d 个容器", total))
	}

	return core.Snapshot{
		At:       at,
		Status:   status,
		Title:    title,
		Subtitle: fmt.Sprintf("运行 %d / 共 %d 个容器", running, total),
		Primary:  "containers",
		Readings: []core.Reading{
			{
				ID:       "containers",
				Label:    "容器",
				Value:    pct,
				Unit:     core.UnitPercent,
				Text:     text,
				Severity: sev,
				Tooltip:  strings.Join(tipLines, "\n"),
				At:       at,
			},
			{
				ID:       "link",
				Label:    "状态",
				Text:     badge,
				Severity: sev,
				At:       at,
			},
		},
		Containers: containers,
	}
}

// ContainerAction sends a start/stop/restart lifecycle action to the local
// Docker engine over its named pipe / Unix socket.
func ContainerAction(pipePath, containerID, action string) error {
	if !validContainerIDRe.MatchString(containerID) {
		return errors.New("无效的容器 ID")
	}
	var endpoint string
	switch action {
	case "start":
		endpoint = fmt.Sprintf("http://docker/containers/%s/start", containerID)
	case "stop":
		endpoint = fmt.Sprintf("http://docker/containers/%s/stop?t=5", containerID)
	case "restart":
		endpoint = fmt.Sprintf("http://docker/containers/%s/restart?t=5", containerID)
	default:
		return fmt.Errorf("不支持的操作：%s", action)
	}
	ctx, cancel := context.WithTimeout(context.Background(), actionTimeout)
	defer cancel()

	client := dockerHTTPClient(strings.TrimSpace(pipePath), actionTimeout)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusNotModified || resp.StatusCode == http.StatusOK {
		return nil
	}
	return fmt.Errorf("Docker 返回状态 %d", resp.StatusCode)
}

// ContainerLogs fetches the last tail lines of stdout+stderr for containerID
// directly from the Docker Engine API and strips Docker's 8-byte multiplexed
// stream framing when present.
func ContainerLogs(pipePath, containerID string, tail int) (string, error) {
	if !validContainerIDRe.MatchString(containerID) {
		return "", errors.New("无效的容器 ID")
	}
	if tail <= 0 || tail > 200 {
		tail = 30
	}
	ctx, cancel := context.WithTimeout(context.Background(), actionTimeout)
	defer cancel()

	client := dockerHTTPClient(strings.TrimSpace(pipePath), actionTimeout)
	endpoint := fmt.Sprintf("http://docker/containers/%s/logs?stdout=1&stderr=1&tail=%d", containerID, tail)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Docker 日志返回状态 %d", resp.StatusCode)
	}
	const maxLogBytes = 32 << 10
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxLogBytes))
	if err != nil {
		return "", err
	}
	return decodeDockerLogStream(raw), nil
}

// decodeDockerLogStream strips Docker's 8-byte multiplexed frame headers
// ([streamType, 0, 0, 0, len(4B BE)]) when the stream matches that framing,
// or returns the raw text as-is for TTY containers.
func decodeDockerLogStream(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	var out strings.Builder
	pos := 0
	decoded := 0
	for pos+8 <= len(raw) {
		stream := raw[pos]
		if (stream != 1 && stream != 2) || raw[pos+1] != 0 || raw[pos+2] != 0 || raw[pos+3] != 0 {
			if decoded == 0 {
				return strings.TrimSpace(string(raw))
			}
			break
		}
		size := int(raw[pos+4])<<24 | int(raw[pos+5])<<16 | int(raw[pos+6])<<8 | int(raw[pos+7])
		pos += 8
		if size < 0 || pos+size > len(raw) {
			if decoded == 0 {
				return strings.TrimSpace(string(raw))
			}
			out.Write(raw[pos:])
			break
		}
		out.Write(raw[pos : pos+size])
		pos += size
		decoded++
	}
	if decoded == 0 {
		return strings.TrimSpace(string(raw))
	}
	return strings.TrimSpace(out.String())
}
