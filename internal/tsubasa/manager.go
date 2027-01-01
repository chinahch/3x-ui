package tsubasa

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
)

const MaxActivePeers = 64

type UserStats struct {
	Name            string `json:"name"`
	Sessions        int    `json:"sessions"`
	Flows           int    `json:"flows"`
	BytesFromClient int64  `json:"bytes_from_client"`
	BytesToClient   int64  `json:"bytes_to_client"`
	Since           string `json:"since"`
}

type ReloadFinal struct {
	Name            string `json:"name"`
	BytesFromClient int64  `json:"bytes_from_client"`
	BytesToClient   int64  `json:"bytes_to_client"`
}

type ReloadResponse struct {
	Added          []string      `json:"added"`
	Changed        []string      `json:"changed"`
	Removed        []string      `json:"removed"`
	SessionsClosed int           `json:"sessions_closed"`
	Final          []ReloadFinal `json:"final"`
}

type AboutResponse struct {
	Program string `json:"program"`
	Version string `json:"version"`
	System  string `json:"system"`
	Began   string `json:"began"`
	OnTrial bool   `json:"on_trial"`
}

type LogLine struct {
	N    int    `json:"n"`
	Text string `json:"text"`
}

type LogsResponse struct {
	Last  int       `json:"last"`
	Lines []LogLine `json:"lines"`
}

type TrafficDelta struct {
	Name string
	Up   int64
	Down int64
}

type counterBaseline struct {
	up    int64
	down  int64
	since string
}

// Manager owns the single tsubasa-tun child process and its Unix control socket.
type Manager struct {
	mu           sync.Mutex
	cmd          *exec.Cmd
	done         chan struct{}
	running      bool
	manuallyStop bool
	lastErr      string
	workDir      string
	sockPath     string
	exitPath     string
	peersPath    string
	baselines    map[string]counterBaseline
	liveUsers    map[string]UserStats
}

var (
	defaultMgrOnce sync.Once
	defaultMgr     *Manager
)

func GetManager() *Manager {
	defaultMgrOnce.Do(func() {
		dir := filepath.Join(config.GetDBFolderPath(), "tsubasa")
		defaultMgr = &Manager{
			workDir:   dir,
			sockPath:  filepath.Join(dir, "tsubasa-tun.sock"),
			exitPath:  filepath.Join(dir, "exit.toml"),
			peersPath: filepath.Join(dir, "peers.toml"),
			baselines: make(map[string]counterBaseline),
			liveUsers: make(map[string]UserStats),
		}
	})
	return defaultMgr
}

func FindBinary() string {
	candidates := []string{
		filepath.Join(config.GetBinFolderPath(), "tsubasa-tun"),
		"/usr/local/bin/tsubasa-tun",
		"/usr/bin/tsubasa-tun",
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	if p, err := exec.LookPath("tsubasa-tun"); err == nil {
		return p
	}
	return ""
}

func (m *Manager) IsRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running
}

func (m *Manager) IsManuallyStopped() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.manuallyStop
}

func (m *Manager) LastError() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastErr
}

func (m *Manager) LiveUsersSnapshot() map[string]UserStats {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]UserStats, len(m.liveUsers))
	for k, v := range m.liveUsers {
		out[k] = v
	}
	return out
}

func (m *Manager) ensureWorkDir() error {
	return os.MkdirAll(m.workDir, 0o700)
}

func writeAtomic(path string, data []byte, perm os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func buildExitToml(cfg *model.TsubasaConfig, peersPath, sockPath string) string {
	var b strings.Builder
	b.WriteString("mode = \"server\"\n")
	listen := strings.TrimSpace(cfg.Listen)
	if listen == "" {
		listen = ":15300"
	}
	fmt.Fprintf(&b, "listen = %s\n", strconv.Quote(listen))
	tunAddr := strings.TrimSpace(cfg.TunAddr)
	if tunAddr == "" {
		tunAddr = "10.9.0.1/24"
	}
	fmt.Fprintf(&b, "tun-addr = %s\n", strconv.Quote(tunAddr))
	fmt.Fprintf(&b, "gateway = %t\n", cfg.Gateway)
	fmt.Fprintf(&b, "streams = %t\n", cfg.Streams)
	fmt.Fprintf(&b, "fec = %t\n", cfg.Fec)
	fmt.Fprintf(&b, "multi = %t\n", cfg.Multi)
	fmt.Fprintf(&b, "peers = %s\n", strconv.Quote(peersPath))
	fmt.Fprintf(&b, "control = %s\n", strconv.Quote("unix:"+sockPath))
	fmt.Fprintf(&b, "client-to-client = %t\n", cfg.ClientToClient)
	fmt.Fprintf(&b, "firewall = %t\n", cfg.Firewall)

	if v := strings.TrimSpace(cfg.Transport); v != "" && v != "udp" {
		if v == "faketcp" {
			v = "auto"
		}
		fmt.Fprintf(&b, "transport = %s\n", strconv.Quote(v))
	}
	if v := strings.TrimSpace(cfg.Look); v != "" {
		fmt.Fprintf(&b, "look = %s\n", strconv.Quote(v))
	}
	if v := strings.TrimSpace(cfg.LookSite); v != "" {
		fmt.Fprintf(&b, "look-site = %s\n", strconv.Quote(v))
	}
	if v := strings.TrimSpace(cfg.ObfsPrefix); v != "" {
		fmt.Fprintf(&b, "obfs-prefix = %s\n", strconv.Quote(v))
	}
	if v := strings.TrimSpace(cfg.MaxRate); v != "" {
		fmt.Fprintf(&b, "max-rate = %s\n", strconv.Quote(v))
	}
	if v := strings.TrimSpace(cfg.ConnWindow); v != "" {
		fmt.Fprintf(&b, "conn-window = %s\n", strconv.Quote(v))
	}
	if v := strings.TrimSpace(cfg.Idle); v != "" {
		fmt.Fprintf(&b, "idle = %s\n", strconv.Quote(v))
	}
	if extra := strings.TrimSpace(cfg.ExtraToml); extra != "" {
		b.WriteString("\n")
		b.WriteString(extra)
		b.WriteString("\n")
	}
	return b.String()
}

func buildPeersToml(users []model.TsubasaUser) string {
	var b strings.Builder
	for _, u := range users {
		fmt.Fprintf(&b, "[%s]\n", u.Name)
		fmt.Fprintf(&b, "password = %s\n", strconv.Quote(u.Password))
		ips := strings.TrimSpace(u.IPs)
		if strings.EqualFold(ips, "none") {
			b.WriteString("ips = \"none\"\n")
		} else {
			parts := strings.Split(ips, ",")
			quoted := make([]string, 0, len(parts))
			for _, p := range parts {
				p = strings.TrimSpace(p)
				if p != "" {
					quoted = append(quoted, strconv.Quote(p))
				}
			}
			if len(quoted) == 0 {
				b.WriteString("ips = \"none\"\n")
			} else {
				fmt.Fprintf(&b, "ips = [%s]\n", strings.Join(quoted, ", "))
			}
		}
		if !u.Enable {
			b.WriteString("refuse = \"disabled by panel\"\n")
		}
		b.WriteString("\n")
	}
	return b.String()
}

func (m *Manager) WriteConfigs(cfg *model.TsubasaConfig, users []model.TsubasaUser) error {
	if err := m.ensureWorkDir(); err != nil {
		return err
	}
	exitData := []byte(buildExitToml(cfg, m.peersPath, m.sockPath))
	if err := writeAtomic(m.exitPath, exitData, 0o600); err != nil {
		return err
	}
	peersData := []byte(buildPeersToml(users))
	return writeAtomic(m.peersPath, peersData, 0o600)
}

func (m *Manager) WritePeers(users []model.TsubasaUser) error {
	if err := m.ensureWorkDir(); err != nil {
		return err
	}
	return writeAtomic(m.peersPath, []byte(buildPeersToml(users)), 0o600)
}

func (m *Manager) Start(cfg *model.TsubasaConfig, users []model.TsubasaUser) error {
	m.mu.Lock()
	if m.running {
		m.mu.Unlock()
		return nil
	}
	m.manuallyStop = false
	m.mu.Unlock()

	bin := FindBinary()
	if bin == "" {
		err := errors.New("tsubasa-tun binary not found (place it in bin/tsubasa-tun or /usr/local/bin/tsubasa-tun)")
		m.mu.Lock()
		m.lastErr = err.Error()
		m.mu.Unlock()
		return err
	}

	if err := m.WriteConfigs(cfg, users); err != nil {
		m.mu.Lock()
		m.lastErr = err.Error()
		m.mu.Unlock()
		return err
	}

	_ = os.Remove(m.sockPath)

	cmd := exec.Command(bin, "-config", m.exitPath)
	configureCmd(cmd)
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		m.mu.Lock()
		m.lastErr = err.Error()
		m.mu.Unlock()
		return err
	}

	done := make(chan struct{})
	m.mu.Lock()
	m.cmd = cmd
	m.done = done
	m.running = true
	m.lastErr = ""
	m.baselines = make(map[string]counterBaseline)
	m.liveUsers = make(map[string]UserStats)
	m.mu.Unlock()

	go func() {
		waitErr := cmd.Wait()
		m.mu.Lock()
		if m.cmd == cmd {
			m.running = false
			m.cmd = nil
			m.liveUsers = make(map[string]UserStats)
			if waitErr != nil && !m.manuallyStop {
				errMsg := strings.TrimSpace(stderrBuf.String())
				if errMsg == "" {
					errMsg = waitErr.Error()
				}
				m.lastErr = errMsg
				logger.Warning("tsubasa-tun exited:", errMsg)
			}
		}
		m.mu.Unlock()
		close(done)
	}()

	// Wait briefly for the control socket to appear so immediate API calls succeed.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(m.sockPath); err == nil {
			break
		}
		select {
		case <-done:
			m.mu.Lock()
			msg := m.lastErr
			m.mu.Unlock()
			if msg == "" {
				msg = "tsubasa-tun exited immediately after start"
			}
			return errors.New(msg)
		case <-time.After(100 * time.Millisecond):
		}
	}
	return nil
}

func (m *Manager) Stop(manual bool) error {
	m.mu.Lock()
	cmd := m.cmd
	done := m.done
	if manual {
		m.manuallyStop = true
	}
	if !m.running || cmd == nil {
		m.mu.Unlock()
		return nil
	}
	m.mu.Unlock()

	_ = stopProcess(cmd)
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		_ = killProcess(cmd)
		<-done
	}
	return nil
}

func (m *Manager) Restart(cfg *model.TsubasaConfig, users []model.TsubasaUser) error {
	if err := m.Stop(false); err != nil {
		return err
	}
	return m.Start(cfg, users)
}

func (m *Manager) httpClient() *http.Client {
	return &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", m.sockPath)
			},
		},
	}
}

func (m *Manager) doControl(method, path string, body any, out any) error {
	if !m.IsRunning() {
		return errors.New("tsubasa-tun is not running")
	}
	var reqBody io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reqBody = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, "http://localhost"+path, reqBody)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := m.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		var errResp struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(data, &errResp) == nil && errResp.Error != "" {
			return errors.New(errResp.Error)
		}
		return fmt.Errorf("control API %s %s failed: HTTP %d", method, path, resp.StatusCode)
	}
	if out != nil && len(data) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

// ReloadPeers atomically writes peers.toml, invokes POST /v1/reload, and returns any
// final traffic deltas reported for removed or disconnected users.
func (m *Manager) ReloadPeers(users []model.TsubasaUser) ([]TrafficDelta, error) {
	if err := m.WritePeers(users); err != nil {
		return nil, err
	}
	if !m.IsRunning() {
		return nil, nil
	}
	var resp ReloadResponse
	if err := m.doControl(http.MethodPost, "/v1/reload", nil, &resp); err != nil {
		return nil, err
	}
	if len(resp.Final) == 0 {
		return nil, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	deltas := make([]TrafficDelta, 0, len(resp.Final))
	for _, f := range resp.Final {
		prev := m.baselines[f.Name]
		up := max(f.BytesFromClient-prev.up, 0)
		down := max(f.BytesToClient-prev.down, 0)
		delete(m.baselines, f.Name)
		delete(m.liveUsers, f.Name)
		if up > 0 || down > 0 {
			deltas = append(deltas, TrafficDelta{Name: f.Name, Up: up, Down: down})
		}
	}
	return deltas, nil
}

// ScrapeTraffic fetches /v1/users, updates live session snapshots, and returns incremental deltas.
func (m *Manager) ScrapeTraffic() ([]TrafficDelta, error) {
	var users []UserStats
	if err := m.doControl(http.MethodGet, "/v1/users", nil, &users); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	nextLive := make(map[string]UserStats, len(users))
	deltas := make([]TrafficDelta, 0, len(users))
	for _, u := range users {
		nextLive[u.Name] = u
		prev, ok := m.baselines[u.Name]
		var up, down int64
		if !ok || (prev.since != "" && u.Since != "" && prev.since != u.Since) ||
			u.BytesFromClient < prev.up || u.BytesToClient < prev.down {
			up = u.BytesFromClient
			down = u.BytesToClient
		} else {
			up = u.BytesFromClient - prev.up
			down = u.BytesToClient - prev.down
		}
		m.baselines[u.Name] = counterBaseline{
			up:    u.BytesFromClient,
			down:  u.BytesToClient,
			since: u.Since,
		}
		if up > 0 || down > 0 {
			deltas = append(deltas, TrafficDelta{Name: u.Name, Up: up, Down: down})
		}
	}
	m.liveUsers = nextLive
	return deltas, nil
}

func (m *Manager) About() (*AboutResponse, error) {
	var about AboutResponse
	if err := m.doControl(http.MethodGet, "/v1/about", nil, &about); err != nil {
		return nil, err
	}
	return &about, nil
}

func (m *Manager) Logs(after int) (*LogsResponse, error) {
	var logs LogsResponse
	path := fmt.Sprintf("/v1/logs?after=%d", after)
	if err := m.doControl(http.MethodGet, path, nil, &logs); err != nil {
		return nil, err
	}
	return &logs, nil
}

// GenerateLinks runs `tsubasa-tun -config exit.toml -link <host>` and parses per-user links.
func (m *Manager) GenerateLinks(host string) (map[string]string, string, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return nil, "", errors.New("public host is required to generate client links")
	}
	var rawOutput string
	if m.IsRunning() {
		var runResp struct {
			Output string `json:"output"`
			Stdout string `json:"stdout"`
		}
		err := m.doControl(http.MethodPost, "/v1/run", map[string]any{
			"args": []string{"-config", m.exitPath, "-link", host},
		}, &runResp)
		if err == nil {
			rawOutput = runResp.Output
			if rawOutput == "" {
				rawOutput = runResp.Stdout
			}
		}
	}
	if strings.TrimSpace(rawOutput) == "" {
		bin := FindBinary()
		if bin == "" {
			return nil, "", errors.New("tsubasa-tun binary not found")
		}
		out, err := exec.Command(bin, "-config", m.exitPath, "-link", host).CombinedOutput()
		if err != nil {
			return nil, "", fmt.Errorf("tsubasa-tun -link failed: %s (%w)", strings.TrimSpace(string(out)), err)
		}
		rawOutput = string(out)
	}
	links := parseLinkOutput(rawOutput)
	return links, rawOutput, nil
}

func parseLinkOutput(raw string) map[string]string {
	result := make(map[string]string)
	var currentName string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if idx := strings.Index(line, "://"); idx > 0 {
			// Handles both "name: tsubasa://..." and standalone "tsubasa://..." lines.
			before := line[:idx]
			if sep := strings.IndexAny(before, " \t:"); sep > 0 {
				candidateName := strings.TrimSpace(strings.TrimSuffix(line[:sep], ":"))
				linkStart := strings.Index(line[sep:], "tsubasa://")
				if linkStart >= 0 {
					result[candidateName] = strings.TrimSpace(line[sep+linkStart:])
					currentName = ""
					continue
				}
			}
			if currentName != "" {
				result[currentName] = line
				currentName = ""
			} else {
				result[""] = line
			}
			continue
		}
		currentName = strings.TrimSuffix(line, ":")
	}
	return result
}
