package tsubasa

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

type TuneDropStats struct {
	UdpRcvbufErrors int64 `json:"udpRcvbufErrors"`
	UdpSndbufErrors int64 `json:"udpSndbufErrors"`
	TcpRetransSegs  int64 `json:"tcpRetransSegs"`
	TcDropped       int64 `json:"tcDropped"`
	TcFlowsPlimit   int64 `json:"tcFlowsPlimit"`
}

type TuneTools struct {
	Tc      bool `json:"tc"`
	Ethtool bool `json:"ethtool"`
	Iperf3  bool `json:"iperf3"`
	IP      bool `json:"ip"`
	Sysctl  bool `json:"sysctl"`
	Nstat   bool `json:"nstat"`
}

type TuneEnv struct {
	Kernel        string            `json:"kernel"`
	CPUs          int               `json:"cpus"`
	MemMB         int64             `json:"memMB"`
	IsLXC         bool              `json:"isLXC"`
	InitSystem    string            `json:"initSystem"`
	Iface         string            `json:"iface"`
	DefaultRoute  string            `json:"defaultRoute"`
	Combined      int               `json:"combined"`
	MultiQueue    bool              `json:"multiQueue"`
	CurrentQdisc  string            `json:"currentQdisc"`
	BBRAllowed    bool              `json:"bbrAllowed"`
	Tools         TuneTools         `json:"tools"`
	Drops         TuneDropStats     `json:"drops"`
	Writable      map[string]bool   `json:"writable"`
	CurrentSysctl map[string]string `json:"currentSysctl"`
}

type BenchmarkResult struct {
	Node           string  `json:"node"`
	RTTMs          float64 `json:"rttMs"`
	SentMbps       float64 `json:"sentMbps"`
	RecvMbps       float64 `json:"recvMbps"`
	SteadyMbps     float64 `json:"steadyMbps"`
	Retransmits    int64   `json:"retransmits"`
	RetransRatePct float64 `json:"retransRatePct"`
	DurationSec    int     `json:"durationSec"`
}

type TunePlan struct {
	Tier              string            `json:"tier"`
	TargetMbps        float64           `json:"targetMbps"`
	UseHTB            bool              `json:"useHTB"`
	HTBRateMbit       int               `json:"htbRateMbit"`
	HTBBurstKB        int               `json:"htbBurstKB"`
	FQFlowLimit       int               `json:"fqFlowLimit"`
	InitCwnd          int               `json:"initCwnd"`
	InitRwnd          int               `json:"initRwnd"`
	EnableOffload     bool              `json:"enableOffload"`
	Sysctl            map[string]string `json:"sysctl"`
	SkippedSysctl     []string          `json:"skippedSysctl"`
	TsubasaMaxRate    string            `json:"tsubasaMaxRate"`
	TsubasaConnWindow string            `json:"tsubasaConnWindow"`
	TsubasaIdle       string            `json:"tsubasaIdle"`
	Notes             []string          `json:"notes"`
}

type TuneSnapshot struct {
	ID            string            `json:"id"`
	CreatedAt     string            `json:"createdAt"`
	Note          string            `json:"note"`
	Iface         string            `json:"iface"`
	DefaultRoute  string            `json:"defaultRoute"`
	InitSystem    string            `json:"initSystem"`
	Sysctl        map[string]string `json:"sysctl"`
	TsubasaMax    string            `json:"tsubasaMaxRate"`
	TsubasaWindow string            `json:"tsubasaConnWindow"`
	TsubasaIdle   string            `json:"tsubasaIdle"`
	AppliedPlan   *TunePlan         `json:"appliedPlan,omitempty"`
}

type TuneRunRequest struct {
	Mode        string  `json:"mode"`
	ManualMbps  float64 `json:"manualMbps"`
	ForceHTB    string  `json:"forceHTB"`
	AutoInstall bool    `json:"autoInstall"`
	DryRun      bool    `json:"dryRun"`
}

type TuneRunResult struct {
	Env           TuneEnv          `json:"env"`
	Benchmark     *BenchmarkResult `json:"benchmark,omitempty"`
	Plan          TunePlan         `json:"plan"`
	Applied       bool             `json:"applied"`
	SnapshotID    string           `json:"snapshotId,omitempty"`
	PersistedPath string           `json:"persistedPath,omitempty"`
	Warnings      []string         `json:"warnings,omitempty"`
}

var TunedSysctlKeys = []string{
	"net.ipv4.tcp_congestion_control",
	"net.core.default_qdisc",
	"net.core.rmem_default",
	"net.core.wmem_default",
	"net.core.rmem_max",
	"net.core.wmem_max",
	"net.core.somaxconn",
	"net.ipv4.tcp_rmem",
	"net.ipv4.tcp_wmem",
	"net.ipv4.tcp_notsent_lowat",
	"net.ipv4.udp_rmem_min",
	"net.ipv4.udp_wmem_min",
	"net.ipv4.tcp_fastopen",
	"net.ipv4.tcp_mtu_probing",
	"net.ipv4.tcp_slow_start_after_idle",
	"net.ipv4.tcp_no_metrics_save",
	"net.ipv4.tcp_max_syn_backlog",
	"net.ipv4.tcp_reordering",
	"net.ipv4.ip_local_port_range",
}

func clampInt(v, minV, maxV int) int {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

// ComputeTunePlan converts probed environment and measured/manual bandwidth into a deterministic tuning plan.
func ComputeTunePlan(env TuneEnv, mbps float64, retransmits int64, retransRatePct float64, forceHTB string, writable map[string]bool) TunePlan {
	if mbps <= 0 {
		mbps = 50
	}
	if mbps < 10 {
		mbps = 10
	}
	forceHTB = strings.ToLower(strings.TrimSpace(forceHTB))

	plan := TunePlan{
		TargetMbps:    math.Round(mbps*10) / 10,
		EnableOffload: true,
		Sysctl:        make(map[string]string),
		TsubasaIdle:   "5m",
	}

	candidates := map[string]string{
		"net.core.default_qdisc":            "fq",
		"net.core.rmem_default":             "1048576",
		"net.core.wmem_default":             "262144",
		"net.core.rmem_max":                 "33554432",
		"net.core.wmem_max":                 "33554432",
		"net.core.somaxconn":                "8192",
		"net.ipv4.udp_rmem_min":             "16384",
		"net.ipv4.udp_wmem_min":             "16384",
		"net.ipv4.tcp_fastopen":             "3",
		"net.ipv4.tcp_mtu_probing":          "1",
		"net.ipv4.tcp_slow_start_after_idle": "0",
		"net.ipv4.tcp_no_metrics_save":      "1",
		"net.ipv4.tcp_max_syn_backlog":      "8192",
		"net.ipv4.tcp_reordering":           "12",
		"net.ipv4.ip_local_port_range":      "32768 65535",
	}

	if env.BBRAllowed {
		candidates["net.ipv4.tcp_congestion_control"] = "bbr"
	} else {
		plan.Notes = append(plan.Notes, "内核未提供 BBR 拥塞控制，已自动跳过 tcp_congestion_control")
	}

	switch {
	case mbps <= 60:
		plan.Tier = "small"
		rmemMax := "16777216"
		if env.MemMB >= 768 {
			rmemMax = "33554432"
		}
		candidates["net.ipv4.tcp_rmem"] = "4096 262144 " + rmemMax
		candidates["net.ipv4.tcp_wmem"] = "4096 262144 " + rmemMax
		candidates["net.ipv4.tcp_notsent_lowat"] = "131072"
		plan.InitCwnd = 20
		plan.InitRwnd = 20
		plan.HTBRateMbit = max(5, int(math.Round(mbps))-2)
		plan.HTBBurstKB = 32
		plan.FQFlowLimit = 200
		plan.TsubasaConnWindow = "16M"
		plan.Notes = append(plan.Notes, fmt.Sprintf("小带宽档 (≤60M)：启用 tcp_notsent_lowat=128KiB 防积压，initcwnd=20，conn-window=16M"))
	case mbps <= 350:
		plan.Tier = "medium"
		candidates["net.ipv4.tcp_rmem"] = "4096 262144 33554432"
		candidates["net.ipv4.tcp_wmem"] = "4096 262144 33554432"
		plan.InitCwnd = 32
		plan.InitRwnd = 32
		plan.HTBRateMbit = max(40, int(math.Round(mbps))-10)
		plan.HTBBurstKB = clampInt(int(math.Round(float64(plan.HTBRateMbit)*0.5)), 50, 150)
		plan.FQFlowLimit = 300
		if env.MemMB > 0 && env.MemMB <= 512 {
			plan.TsubasaConnWindow = "16M"
		} else {
			plan.TsubasaConnWindow = "32M"
		}
		plan.Notes = append(plan.Notes, fmt.Sprintf("中带宽档 (61–350M)：tcp_rmem/wmem 上限 32M，initcwnd=32，conn-window=%s", plan.TsubasaConnWindow))
	default:
		plan.Tier = "large"
		candidates["net.ipv4.tcp_rmem"] = "4096 262144 33554432"
		candidates["net.ipv4.tcp_wmem"] = "4096 262144 33554432"
		plan.InitCwnd = 32
		plan.InitRwnd = 32
		plan.HTBRateMbit = max(200, int(math.Round(mbps))-25)
		plan.HTBBurstKB = clampInt(int(math.Round(float64(plan.HTBRateMbit)*0.5)), 250, 500)
		plan.FQFlowLimit = 500
		if env.MemMB >= 1024 {
			plan.TsubasaConnWindow = "64M"
		} else {
			plan.TsubasaConnWindow = "32M"
		}
		plan.Notes = append(plan.Notes, fmt.Sprintf("大带宽档 (>350M)：tcp_rmem/wmem 上限 32M，initcwnd=32，conn-window=%s", plan.TsubasaConnWindow))
	}

	switch forceHTB {
	case "on":
		plan.UseHTB = true
		plan.Notes = append(plan.Notes, fmt.Sprintf("已手动强制开启 HTB 整形：%dMbit（burst %dk）+ fq（flow_limit %d）", plan.HTBRateMbit, plan.HTBBurstKB, plan.FQFlowLimit))
	case "off":
		plan.UseHTB = false
		plan.Notes = append(plan.Notes, fmt.Sprintf("已手动指定仅使用纯 fq（flow_limit %d）", plan.FQFlowLimit))
	default:
		if retransRatePct > 0.5 || retransmits >= 80 {
			plan.UseHTB = true
			plan.Notes = append(plan.Notes, fmt.Sprintf("测速重传 %.2f%% (%d 包)，判定撞到机房限速器，自动开启 HTB %dMbit (burst %dk) + fq", retransRatePct, retransmits, plan.HTBRateMbit, plan.HTBBurstKB))
		} else {
			plan.UseHTB = false
			plan.Notes = append(plan.Notes, fmt.Sprintf("重传极低（%.2f%%），无需 HTB 整形，直接使用纯 fq（flow_limit %d）", retransRatePct, plan.FQFlowLimit))
		}
	}

	if env.Drops.TcFlowsPlimit > 0 && plan.FQFlowLimit < 500 {
		plan.FQFlowLimit = 500
		plan.Notes = append(plan.Notes, "检测到历史 fq flows_plimit 计数增长，已自动将 flow_limit 抬升至 500")
	}

	maxRate := max(5, int(math.Floor(mbps*0.95)))
	plan.TsubasaMaxRate = fmt.Sprintf("%dM", maxRate)
	plan.Notes = append(plan.Notes, fmt.Sprintf("Tsubasa 参数同步写入数据库：max-rate=%s（实测约 95%% 防撞限速器白发 FEC）、conn-window=%s、idle=%s", plan.TsubasaMaxRate, plan.TsubasaConnWindow, plan.TsubasaIdle))
	plan.Notes = append(plan.Notes, "安全原则：保留 tcp_timestamps / optmem_max / fs.file-max 默认值；本地端口段避让 tsubasa_lent (10217–32448)")

	keys := make([]string, 0, len(candidates))
	for k := range candidates {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if writable != nil && !writable[k] {
			plan.SkippedSysctl = append(plan.SkippedSysctl, k)
			continue
		}
		plan.Sysctl[k] = candidates[k]
	}
	if len(plan.SkippedSysctl) > 0 {
		plan.Notes = append(plan.Notes, fmt.Sprintf("已自动跳过 %d 项只读 sysctl（LXC/容器宿主机限制，不会报错）", len(plan.SkippedSysctl)))
	}
	return plan
}
