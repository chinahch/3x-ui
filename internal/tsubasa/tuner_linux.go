//go:build linux

package tsubasa

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	tuneSysctlConfPath  = "/etc/sysctl.d/99-tsubasa-tune.conf"
	tuneScriptPath      = "/usr/local/sbin/tsubasa-net-tune.sh"
	tuneOpenRCStartPath = "/etc/local.d/99-tsubasa-tune.start"
	tuneSystemdUnitPath = "/etc/systemd/system/tsubasa-tune.service"
)

var leasewebNodes = []string{
	"speedtest.hkg12.hk.leaseweb.net",
	"speedtest.sin1.sg.leaseweb.net",
	"speedtest.tyo11.jp.leaseweb.net",
	"speedtest.fra1.de.leaseweb.net",
	"speedtest.ams2.nl.leaseweb.net",
	"speedtest.lon12.uk.leaseweb.net",
	"speedtest.lax12.us.leaseweb.net",
	"speedtest.dal13.us.leaseweb.net",
}

func sysctlProcPath(key string) string {
	return filepath.Join("/proc/sys", strings.ReplaceAll(key, ".", string(os.PathSeparator)))
}

func cmdExists(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func runCmdOutput(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	return strings.TrimSpace(buf.String()), err
}

func readTrimmedFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func detectMemMB() int64 {
	// Prefer cgroup v2 memory limit inside containers when it's a finite cap.
	if raw := readTrimmedFile("/sys/fs/cgroup/memory.max"); raw != "" && raw != "max" {
		if val, err := strconv.ParseInt(raw, 10, 64); err == nil && val > 0 {
			return val / (1024 * 1024)
		}
	}
	if raw := readTrimmedFile("/proc/meminfo"); raw != "" {
		for _, line := range strings.Split(raw, "\n") {
			if strings.HasPrefix(line, "MemTotal:") {
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					if kb, err := strconv.ParseInt(fields[1], 10, 64); err == nil && kb > 0 {
						return kb / 1024
					}
				}
			}
		}
	}
	return 512
}

func detectInitSystem() string {
	if cmdExists("rc-service") {
		return "openrc"
	}
	if cmdExists("systemctl") {
		return "systemd"
	}
	return "unknown"
}

func ProbeWritableSysctls(keys []string) (map[string]bool, map[string]string) {
	writable := make(map[string]bool, len(keys))
	current := make(map[string]string, len(keys))
	for _, key := range keys {
		p := sysctlProcPath(key)
		raw, err := os.ReadFile(p)
		if err != nil {
			writable[key] = false
			continue
		}
		val := strings.Join(strings.Fields(string(raw)), " ")
		current[key] = val
		// Write back the exact current value to test kernel/LXC writability with zero side effect.
		if wErr := os.WriteFile(p, []byte(val+"\n"), 0o644); wErr == nil {
			writable[key] = true
		} else {
			writable[key] = false
		}
	}
	return writable, current
}

func parseDefaultRoute(out string) (route string, iface string) {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "default ") {
			continue
		}
		route = line
		fields := strings.Fields(line)
		for i := 0; i < len(fields)-1; i++ {
			if fields[i] == "dev" {
				iface = fields[i+1]
				break
			}
		}
		return route, iface
	}
	return "", ""
}

func stripRouteWindow(route string) string {
	fields := strings.Fields(route)
	out := make([]string, 0, len(fields))
	for i := 0; i < len(fields); i++ {
		if (fields[i] == "initcwnd" || fields[i] == "initrwnd") && i+1 < len(fields) {
			i++
			continue
		}
		out = append(out, fields[i])
	}
	return strings.Join(out, " ")
}

func readDropStats(ctx context.Context, iface string) TuneDropStats {
	var stats TuneDropStats
	if raw := readTrimmedFile("/proc/net/snmp"); raw != "" {
		lines := strings.Split(raw, "\n")
		for i := 0; i+1 < len(lines); i++ {
			if strings.HasPrefix(lines[i], "Udp:") && strings.HasPrefix(lines[i+1], "Udp:") {
				keys := strings.Fields(lines[i])
				vals := strings.Fields(lines[i+1])
				for j := 1; j < len(keys) && j < len(vals); j++ {
					switch keys[j] {
					case "RcvbufErrors":
						stats.UdpRcvbufErrors, _ = strconv.ParseInt(vals[j], 10, 64)
					case "SndbufErrors":
						stats.UdpSndbufErrors, _ = strconv.ParseInt(vals[j], 10, 64)
					}
				}
			}
			if strings.HasPrefix(lines[i], "Tcp:") && strings.HasPrefix(lines[i+1], "Tcp:") {
				keys := strings.Fields(lines[i])
				vals := strings.Fields(lines[i+1])
				for j := 1; j < len(keys) && j < len(vals); j++ {
					if keys[j] == "RetransSegs" {
						stats.TcpRetransSegs, _ = strconv.ParseInt(vals[j], 10, 64)
					}
				}
			}
		}
	}
	if iface != "" && cmdExists("tc") {
		if out, err := runCmdOutput(ctx, "tc", "-s", "qdisc", "show", "dev", iface); err == nil {
			dropRe := regexp.MustCompile(`dropped\s+(\d+)`)
			plimitRe := regexp.MustCompile(`flows_plimit\s+(\d+)`)
			for _, m := range dropRe.FindAllStringSubmatch(out, -1) {
				v, _ := strconv.ParseInt(m[1], 10, 64)
				stats.TcDropped += v
			}
			for _, m := range plimitRe.FindAllStringSubmatch(out, -1) {
				v, _ := strconv.ParseInt(m[1], 10, 64)
				stats.TcFlowsPlimit += v
			}
		}
	}
	return stats
}

func ProbeTuneEnv(ctx context.Context) TuneEnv {
	writable, current := ProbeWritableSysctls(TunedSysctlKeys)
	kernel, _ := runCmdOutput(ctx, "uname", "-r")
	availCC := readTrimmedFile("/proc/sys/net/ipv4/tcp_available_congestion_control")
	isLXC := !writable["net.core.rmem_max"]
	if envData, err := os.ReadFile("/proc/1/environ"); err == nil {
		if strings.Contains(string(envData), "container=lxc") || strings.Contains(string(envData), "container=podman") {
			isLXC = true
		}
	}

	env := TuneEnv{
		Kernel:        kernel,
		CPUs:          runtime.NumCPU(),
		MemMB:         detectMemMB(),
		IsLXC:         isLXC,
		InitSystem:    detectInitSystem(),
		BBRAllowed:    strings.Contains(availCC, "bbr"),
		Writable:      writable,
		CurrentSysctl: current,
		Tools: TuneTools{
			Tc:      cmdExists("tc"),
			Ethtool: cmdExists("ethtool"),
			Iperf3:  cmdExists("iperf3"),
			IP:      cmdExists("ip"),
			Sysctl:  cmdExists("sysctl"),
			Nstat:   cmdExists("nstat"),
		},
	}

	if env.Tools.IP {
		if routeOut, err := runCmdOutput(ctx, "ip", "-4", "route", "show", "default"); err == nil {
			env.DefaultRoute, env.Iface = parseDefaultRoute(routeOut)
		}
	}
	if env.Iface != "" && env.Tools.Tc {
		if qOut, err := runCmdOutput(ctx, "tc", "qdisc", "show", "dev", env.Iface); err == nil {
			lines := strings.Split(qOut, "\n")
			if len(lines) > 0 {
				env.CurrentQdisc = strings.TrimSpace(lines[0])
			}
		}
	}
	if env.Iface != "" && env.Tools.Ethtool {
		if lOut, err := runCmdOutput(ctx, "ethtool", "-l", env.Iface); err == nil {
			// Current hardware settings come after "Current hardware settings:".
			if idx := strings.Index(lOut, "Current hardware settings:"); idx >= 0 {
				lOut = lOut[idx:]
			}
			re := regexp.MustCompile(`Combined:\s*(\d+)`)
			if m := re.FindStringSubmatch(lOut); len(m) == 2 {
				env.Combined, _ = strconv.Atoi(m[1])
				env.MultiQueue = env.Combined > 1
			}
		}
	}
	env.Drops = readDropStats(ctx, env.Iface)
	return env
}

func EnsureTuneDeps(ctx context.Context) []string {
	var warnings []string
	if cmdExists("tc") && cmdExists("ethtool") && cmdExists("iperf3") {
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	switch {
	case cmdExists("apk"):
		if out, err := runCmdOutput(cctx, "apk", "add", "--no-cache", "iproute2", "ethtool", "iperf3"); err != nil {
			warnings = append(warnings, fmt.Sprintf("apk 安装依赖部分失败: %v (%s)", err, out))
		}
	case cmdExists("apt-get"):
		if out, err := runCmdOutput(cctx, "sh", "-c", "apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq iproute2 ethtool iperf3"); err != nil {
			warnings = append(warnings, fmt.Sprintf("apt-get 安装依赖部分失败: %v (%s)", err, out))
		}
	case cmdExists("dnf"):
		if out, err := runCmdOutput(cctx, "dnf", "install", "-y", "iproute", "ethtool", "iperf3"); err != nil {
			warnings = append(warnings, fmt.Sprintf("dnf 安装依赖部分失败: %v (%s)", err, out))
		}
	case cmdExists("yum"):
		if out, err := runCmdOutput(cctx, "yum", "install", "-y", "iproute", "ethtool", "iperf3"); err != nil {
			warnings = append(warnings, fmt.Sprintf("yum 安装依赖部分失败: %v (%s)", err, out))
		}
	default:
		warnings = append(warnings, "未识别包管理器，请手动安装 iproute2 / ethtool / iperf3")
	}
	return warnings
}

type nodeProbe struct {
	node string
	rtt  time.Duration
}

func rankLeasewebNodes(ctx context.Context) ([]nodeProbe, error) {
	results := make(chan nodeProbe, len(leasewebNodes))
	var wg sync.WaitGroup
	for _, host := range leasewebNodes {
		wg.Add(1)
		go func(h string) {
			defer wg.Done()
			d := net.Dialer{Timeout: 2500 * time.Millisecond}
			start := time.Now()
			conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(h, "5201"))
			if err != nil {
				return
			}
			rtt := time.Since(start)
			_ = conn.Close()
			results <- nodeProbe{node: h, rtt: rtt}
		}(host)
	}
	wg.Wait()
	close(results)
	ranked := make([]nodeProbe, 0, len(leasewebNodes))
	for r := range results {
		ranked = append(ranked, r)
	}
	if len(ranked) == 0 {
		return nil, errors.New("无法连接任何 Leaseweb 公共测速节点 (端口 5201)")
	}
	sort.Slice(ranked, func(i, j int) bool {
		return ranked[i].rtt < ranked[j].rtt
	})
	return ranked, nil
}

func runSingleIperf3(ctx context.Context, node string, port int, rttMs float64) (*BenchmarkResult, error) {
	bctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	out, err := runCmdOutput(bctx, "iperf3", "-4", "-c", node, "-p", strconv.Itoa(port), "-P", "1", "-t", "5", "-J")
	if err != nil && out == "" {
		return nil, fmt.Errorf("iperf3 测速失败 (%s:%d): %w", node, port, err)
	}
	var parsed struct {
		Error     string `json:"error"`
		Intervals []struct {
			Sum struct {
				BitsPerSecond float64 `json:"bits_per_second"`
			} `json:"sum"`
		} `json:"intervals"`
		End struct {
			SumSent struct {
				Bytes         float64 `json:"bytes"`
				BitsPerSecond float64 `json:"bits_per_second"`
				Retransmits   int64   `json:"retransmits"`
			} `json:"sum_sent"`
			SumReceived struct {
				Bytes         float64 `json:"bytes"`
				BitsPerSecond float64 `json:"bits_per_second"`
			} `json:"sum_received"`
		} `json:"end"`
	}
	if jErr := json.Unmarshal([]byte(out), &parsed); jErr != nil {
		return nil, fmt.Errorf("解析 iperf3 结果失败 (%s:%d): %w", node, port, jErr)
	}
	if parsed.Error != "" {
		return nil, fmt.Errorf("iperf3 节点忙碌或出错 (%s:%d): %s", node, port, parsed.Error)
	}
	sentMbps := parsed.End.SumSent.BitsPerSecond / 1e6
	recvMbps := parsed.End.SumReceived.BitsPerSecond / 1e6
	steadyMbps := recvMbps
	if len(parsed.Intervals) >= 3 {
		// Drop the first ramp-up second to capture steady-state throughput.
		var sum float64
		count := 0
		for _, iv := range parsed.Intervals[1:] {
			sum += iv.Sum.BitsPerSecond / 1e6
			count++
		}
		if count > 0 {
			steadyMbps = sum / float64(count)
		}
	}
	if steadyMbps <= 0 {
		steadyMbps = sentMbps
	}
	var retransRate float64
	if parsed.End.SumSent.Bytes > 0 && parsed.End.SumSent.Retransmits > 0 {
		approxPackets := parsed.End.SumSent.Bytes / 1400.0
		if approxPackets > 0 {
			retransRate = float64(parsed.End.SumSent.Retransmits) / approxPackets * 100.0
		}
	}
	return &BenchmarkResult{
		Node:           fmt.Sprintf("%s:%d", node, port),
		RTTMs:          float64(int(rttMs*10)) / 10,
		SentMbps:       float64(int(sentMbps*10)) / 10,
		RecvMbps:       float64(int(recvMbps*10)) / 10,
		SteadyMbps:     float64(int(steadyMbps*10)) / 10,
		Retransmits:    parsed.End.SumSent.Retransmits,
		RetransRatePct: float64(int(retransRate*100)) / 100,
		DurationSec:    5,
	}, nil
}

func RunLeasewebBenchmark(ctx context.Context) (*BenchmarkResult, error) {
	if !cmdExists("iperf3") {
		return nil, errors.New("未安装 iperf3，请勾选自动安装或切换为手动指定带宽模式")
	}
	ranked, err := rankLeasewebNodes(ctx)
	if err != nil {
		return nil, err
	}
	if len(ranked) > 4 {
		ranked = ranked[:4]
	}
	offset := int(time.Now().UnixNano() % 10)
	if offset < 0 {
		offset = -offset
	}
	var lastErr error
	for _, candidate := range ranked {
		rttMs := float64(candidate.rtt.Microseconds()) / 1000.0
		for i := range 4 {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			port := 5201 + ((offset + i) % 10)
			res, rErr := runSingleIperf3(ctx, candidate.node, port, rttMs)
			if rErr == nil && res != nil && res.SteadyMbps > 0 {
				return res, nil
			}
			if rErr != nil {
				lastErr = rErr
			}
		}
	}
	if lastErr == nil {
		lastErr = errors.New("所有 Leaseweb 测速节点与端口当前均不可用")
	}
	return nil, lastErr
}

func (m *Manager) backupDir() string {
	return filepath.Join(m.workDir, "tune-backups")
}

func (m *Manager) SaveTuneSnapshot(snap TuneSnapshot) error {
	dir := m.backupDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dir, snap.ID+".json"), raw, 0o600)
}

func (m *Manager) ListTuneSnapshots() ([]TuneSnapshot, error) {
	dir := m.backupDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []TuneSnapshot{}, nil
		}
		return nil, err
	}
	snaps := make([]TuneSnapshot, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, rErr := os.ReadFile(filepath.Join(dir, e.Name()))
		if rErr != nil {
			continue
		}
		var s TuneSnapshot
		if json.Unmarshal(raw, &s) == nil && s.ID != "" {
			snaps = append(snaps, s)
		}
	}
	sort.Slice(snaps, func(i, j int) bool {
		return snaps[i].ID > snaps[j].ID
	})
	return snaps, nil
}

func (m *Manager) LoadTuneSnapshot(id string) (*TuneSnapshot, error) {
	cleanID := filepath.Base(strings.TrimSpace(id))
	if cleanID == "" || cleanID == "." || strings.Contains(cleanID, "..") {
		return nil, errors.New("无效的快照 ID")
	}
	raw, err := os.ReadFile(filepath.Join(m.backupDir(), cleanID+".json"))
	if err != nil {
		return nil, err
	}
	var snap TuneSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, err
	}
	return &snap, nil
}

func buildSysctlConf(sysctl map[string]string) string {
	keys := make([]string, 0, len(sysctl))
	for k := range sysctl {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("# Managed by x-ui Tsubasa auto-tuner\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "%s = %s\n", k, sysctl[k])
	}
	return b.String()
}

func buildTuneScript(env TuneEnv, plan TunePlan) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("# Managed by x-ui Tsubasa auto-tuner (idempotent)\n")
	b.WriteString("set -u\n\n")
	fmt.Fprintf(&b, "if [ -f %s ] && command -v sysctl >/dev/null 2>&1; then\n", tuneSysctlConfPath)
	fmt.Fprintf(&b, "  sysctl -p %s >/dev/null 2>&1 || true\n", tuneSysctlConfPath)
	b.WriteString("fi\n\n")
	if env.Iface != "" {
		if plan.EnableOffload {
			fmt.Fprintf(&b, "if command -v ethtool >/dev/null 2>&1; then\n")
			fmt.Fprintf(&b, "  ethtool -K %s generic-receive-offload on rx-udp-gro-forwarding on >/dev/null 2>&1 || true\n", env.Iface)
			b.WriteString("fi\n\n")
		}
		b.WriteString("if command -v tc >/dev/null 2>&1; then\n")
		if plan.UseHTB {
			fmt.Fprintf(&b, "  tc qdisc del dev %s root >/dev/null 2>&1 || true\n", env.Iface)
			fmt.Fprintf(&b, "  tc qdisc add dev %s root handle 1: htb default 10 r2q 400 || true\n", env.Iface)
			fmt.Fprintf(&b, "  tc class add dev %s parent 1: classid 1:10 htb rate %dmbit burst %dk quantum 1514 || true\n", env.Iface, plan.HTBRateMbit, plan.HTBBurstKB)
			fmt.Fprintf(&b, "  tc qdisc add dev %s parent 1:10 handle 10: fq limit 10000 flow_limit %d || true\n", env.Iface, plan.FQFlowLimit)
		} else if env.MultiQueue {
			fmt.Fprintf(&b, "  if tc qdisc replace dev %s root handle 1: mq >/dev/null 2>&1; then\n", env.Iface)
			fmt.Fprintf(&b, "    for q in $(seq 1 %d); do tc qdisc replace dev %s parent 1:$(printf '%%x' \"$q\") fq limit 10000 flow_limit %d >/dev/null 2>&1 || true; done\n", max(1, env.Combined), env.Iface, plan.FQFlowLimit)
			b.WriteString("  else\n")
			fmt.Fprintf(&b, "    tc qdisc replace dev %s root fq limit 10000 flow_limit %d >/dev/null 2>&1 || true\n", env.Iface, plan.FQFlowLimit)
			b.WriteString("  fi\n")
		} else {
			fmt.Fprintf(&b, "  tc qdisc replace dev %s root fq limit 10000 flow_limit %d >/dev/null 2>&1 || true\n", env.Iface, plan.FQFlowLimit)
		}
		b.WriteString("fi\n\n")
	}
	if baseRoute := stripRouteWindow(env.DefaultRoute); baseRoute != "" {
		fmt.Fprintf(&b, "if command -v ip >/dev/null 2>&1; then\n")
		fmt.Fprintf(&b, "  ip -4 route change %s initcwnd %d initrwnd %d >/dev/null 2>&1 || true\n", baseRoute, plan.InitCwnd, plan.InitRwnd)
		b.WriteString("fi\n")
	}
	return b.String()
}

func ApplySystemTune(ctx context.Context, env TuneEnv, plan TunePlan) (string, []string, error) {
	var warnings []string
	if err := os.MkdirAll("/etc/sysctl.d", 0o755); err != nil {
		return "", warnings, err
	}
	if err := writeAtomic(tuneSysctlConfPath, []byte(buildSysctlConf(plan.Sysctl)), 0o644); err != nil {
		return "", warnings, err
	}
	for k, v := range plan.Sysctl {
		if err := os.WriteFile(sysctlProcPath(k), []byte(v+"\n"), 0o644); err != nil {
			warnings = append(warnings, fmt.Sprintf("sysctl %s 写入跳过: %v", k, err))
		}
	}
	if err := os.MkdirAll(filepath.Dir(tuneScriptPath), 0o755); err != nil {
		return "", warnings, err
	}
	script := buildTuneScript(env, plan)
	if err := writeAtomic(tuneScriptPath, []byte(script), 0o755); err != nil {
		return "", warnings, err
	}
	if out, err := runCmdOutput(ctx, "sh", tuneScriptPath); err != nil {
		warnings = append(warnings, fmt.Sprintf("执行调优脚本告警: %v (%s)", err, out))
	}

	persisted := tuneScriptPath
	switch env.InitSystem {
	case "openrc":
		if err := os.MkdirAll(filepath.Dir(tuneOpenRCStartPath), 0o755); err == nil {
			startBody := "#!/bin/sh\n" + tuneScriptPath + "\n"
			if err := writeAtomic(tuneOpenRCStartPath, []byte(startBody), 0o755); err == nil {
				_, _ = runCmdOutput(ctx, "rc-update", "add", "local", "default")
				persisted = tuneOpenRCStartPath
			} else {
				warnings = append(warnings, fmt.Sprintf("写入 OpenRC 启动项失败: %v", err))
			}
		}
	case "systemd":
		unit := "[Unit]\nDescription=Tsubasa Network Auto-Tune\nAfter=network-online.target\nWants=network-online.target\n\n[Service]\nType=oneshot\nExecStart=" + tuneScriptPath + "\nRemainAfterExit=yes\n\n[Install]\nWantedBy=multi-user.target\n"
		if err := writeAtomic(tuneSystemdUnitPath, []byte(unit), 0o644); err == nil {
			_, _ = runCmdOutput(ctx, "systemctl", "daemon-reload")
			_, _ = runCmdOutput(ctx, "systemctl", "enable", "tsubasa-tune.service")
			persisted = tuneSystemdUnitPath
		} else {
			warnings = append(warnings, fmt.Sprintf("写入 systemd 服务失败: %v", err))
		}
	}
	return persisted, warnings, nil
}

func RollbackSystemTune(ctx context.Context, snap TuneSnapshot) []string {
	var warnings []string
	for _, p := range []string{tuneSysctlConfPath, tuneOpenRCStartPath, tuneSystemdUnitPath, tuneScriptPath} {
		_ = os.Remove(p)
	}
	if snap.InitSystem == "systemd" && cmdExists("systemctl") {
		_, _ = runCmdOutput(ctx, "systemctl", "daemon-reload")
	}
	for k, v := range snap.Sysctl {
		if v == "" {
			continue
		}
		if err := os.WriteFile(sysctlProcPath(k), []byte(v+"\n"), 0o644); err != nil {
			warnings = append(warnings, fmt.Sprintf("恢复 sysctl %s 失败: %v", k, err))
		}
	}
	if snap.Iface != "" && cmdExists("tc") {
		_, _ = runCmdOutput(ctx, "tc", "qdisc", "del", "dev", snap.Iface, "root")
	}
	if baseRoute := stripRouteWindow(snap.DefaultRoute); baseRoute != "" && cmdExists("ip") {
		_, _ = runCmdOutput(ctx, "ip", "-4", "route", "change", "default")
		if _, err := runCmdOutput(ctx, "sh", "-c", "ip -4 route change "+baseRoute); err != nil {
			warnings = append(warnings, fmt.Sprintf("恢复默认路由窗口失败: %v", err))
		}
	}
	return warnings
}
