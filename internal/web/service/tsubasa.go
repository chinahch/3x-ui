package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/tsubasa"
)

var (
	validPeerNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$`)
	tsubasaInitMu   sync.Mutex
)

type TsubasaService struct{}

type TsubasaUserView struct {
	model.TsubasaUser
	Sessions int    `json:"sessions"`
	Flows    int    `json:"flows"`
	Since    string `json:"since,omitempty"`
}

type TsubasaStatusView struct {
	Running      bool                   `json:"running"`
	BinaryPath   string                 `json:"binaryPath"`
	Version      string                 `json:"version"`
	Began        string                 `json:"began"`
	LastError    string                 `json:"lastError"`
	OnlineUsers  int                    `json:"onlineUsers"`
	TotalUsers   int                    `json:"totalUsers"`
	ActiveUsers  int                    `json:"activeUsers"`
	TotalUp      int64                  `json:"totalUp"`
	TotalDown    int64                  `json:"totalDown"`
	DetectedHost string                 `json:"detectedHost"`
	Config       *model.TsubasaConfig   `json:"config"`
	About        *tsubasa.AboutResponse `json:"about,omitempty"`
}

func (s *TsubasaService) GetConfig() (*model.TsubasaConfig, error) {
	db := database.GetDB()
	var cfg model.TsubasaConfig
	err := db.First(&cfg).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		tsubasaInitMu.Lock()
		defer tsubasaInitMu.Unlock()
		if err = db.First(&cfg).Error; err == nil {
			return &cfg, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		cfg = model.TsubasaConfig{
			Enable:     true,
			Listen:     ":15300",
			TunAddr:    "10.9.0.1/24",
			Gateway:    true,
			Streams:    true,
			Fec:        true,
			Multi:      true,
			Transport:  "udp",
			ConnWindow: "32M",
			Idle:       "5m",
			Firewall:   true,
		}
		if createErr := db.Create(&cfg).Error; createErr != nil {
			return nil, createErr
		}
		var userCount int64
		if db.Model(&model.TsubasaUser{}).Count(&userCount).Error == nil && userCount == 0 {
			defaultUser := &model.TsubasaUser{
				Name:     "admin",
				Password: randomHexSecret(24),
				IPs:      s.allocateNextIP(cfg.TunAddr, nil),
				Remark:   "默认用户",
				Enable:   true,
			}
			if userErr := db.Create(defaultUser).Error; userErr != nil {
				logger.Warning("failed to create default tsubasa admin user:", userErr)
			}
		}
		return &cfg, nil
	}
	if err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (s *TsubasaService) SaveConfig(input *model.TsubasaConfig) (*model.TsubasaConfig, error) {
	cfg, err := s.GetConfig()
	if err != nil {
		return nil, err
	}
	cfg.Enable = input.Enable
	cfg.Listen = strings.TrimSpace(input.Listen)
	if cfg.Listen == "" {
		cfg.Listen = ":15300"
	}
	cfg.TunAddr = strings.TrimSpace(input.TunAddr)
	if cfg.TunAddr == "" {
		cfg.TunAddr = "10.9.0.1/24"
	}
	cfg.Gateway = input.Gateway
	cfg.Streams = input.Streams
	cfg.Fec = input.Fec
	cfg.Multi = input.Multi
	cfg.Transport = strings.TrimSpace(input.Transport)
	if cfg.Transport == "" {
		cfg.Transport = "udp"
	}
	cfg.Look = strings.TrimSpace(input.Look)
	cfg.LookSite = strings.TrimSpace(input.LookSite)
	if obfs := strings.TrimSpace(input.ObfsPrefix); obfs != "" {
		cfg.ObfsPrefix = obfs
	}
	cfg.MaxRate = strings.TrimSpace(input.MaxRate)
	cfg.ConnWindow = strings.TrimSpace(input.ConnWindow)
	cfg.Idle = strings.TrimSpace(input.Idle)
	cfg.ClientToClient = input.ClientToClient
	cfg.Firewall = input.Firewall
	cfg.PublicHost = strings.TrimSpace(input.PublicHost)
	cfg.ExtraToml = input.ExtraToml

	if err := database.GetDB().Save(cfg).Error; err != nil {
		return nil, err
	}

	users, err := s.getAllUsersRaw()
	if err != nil {
		return cfg, err
	}
	mgr := tsubasa.GetManager()
	if !cfg.Enable {
		_ = mgr.Stop(true)
		return cfg, nil
	}
	if err := mgr.Restart(cfg, users); err != nil {
		logger.Warning("tsubasa restart after config save failed:", err)
		return cfg, err
	}
	return cfg, nil
}

func (s *TsubasaService) getAllUsersRaw() ([]model.TsubasaUser, error) {
	var users []model.TsubasaUser
	err := database.GetDB().Order("id asc").Find(&users).Error
	return users, err
}

func (s *TsubasaService) ListUsers() ([]TsubasaUserView, error) {
	if _, err := s.GetConfig(); err != nil {
		return nil, err
	}
	users, err := s.getAllUsersRaw()
	if err != nil {
		return nil, err
	}
	live := tsubasa.GetManager().LiveUsersSnapshot()
	views := make([]TsubasaUserView, 0, len(users))
	for _, u := range users {
		v := TsubasaUserView{TsubasaUser: u}
		if st, ok := live[u.Name]; ok {
			v.Sessions = st.Sessions
			v.Flows = st.Flows
			v.Since = st.Since
		}
		views = append(views, v)
	}
	return views, nil
}

func randomHexSecret(bytesLen int) string {
	buf := make([]byte, bytesLen)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func (s *TsubasaService) allocateNextIP(tunAddr string, existing []model.TsubasaUser) string {
	firstCIDR := strings.TrimSpace(strings.Split(tunAddr, ",")[0])
	prefix, err := netip.ParsePrefix(firstCIDR)
	if err != nil || !prefix.Addr().Is4() {
		prefix = netip.MustParsePrefix("10.9.0.1/24")
	}
	used := make(map[string]struct{}, len(existing)+2)
	used[prefix.Addr().String()] = struct{}{}
	for _, u := range existing {
		for _, p := range strings.Split(u.IPs, ",") {
			used[strings.TrimSpace(p)] = struct{}{}
		}
	}
	base := prefix.Masked().Addr().As4()
	for host := 2; host <= 254; host++ {
		cand := netip.AddrFrom4([4]byte{base[0], base[1], base[2], byte(host)}).String()
		if _, ok := used[cand]; !ok {
			return cand
		}
	}
	return "none"
}

func (s *TsubasaService) AddUser(input *model.TsubasaUser) (*model.TsubasaUser, error) {
	name := strings.TrimSpace(input.Name)
	if !validPeerNameRe.MatchString(name) {
		return nil, errors.New("用户名只能包含字母、数字、点、横线或下划线（1-63字符）")
	}
	users, err := s.getAllUsersRaw()
	if err != nil {
		return nil, err
	}
	if len(users) >= tsubasa.MaxActivePeers {
		return nil, fmt.Errorf("tsubasa 单实例最多支持 %d 个用户", tsubasa.MaxActivePeers)
	}
	cfg, err := s.GetConfig()
	if err != nil {
		return nil, err
	}
	password := strings.TrimSpace(input.Password)
	if password == "" {
		password = randomHexSecret(24)
	}
	ips := strings.TrimSpace(input.IPs)
	if ips == "" {
		ips = s.allocateNextIP(cfg.TunAddr, users)
	}
	user := &model.TsubasaUser{
		Name:       name,
		Password:   password,
		IPs:        ips,
		Remark:     strings.TrimSpace(input.Remark),
		Enable:     input.Enable,
		Total:      max(input.Total, 0),
		ExpiryTime: max(input.ExpiryTime, 0),
	}
	if err := database.GetDB().Create(user).Error; err != nil {
		return nil, err
	}
	if err := s.applyPeersReload(); err != nil {
		logger.Warning("tsubasa reload after add user failed:", err)
	}
	return user, nil
}

func (s *TsubasaService) UpdateUser(id int, input *model.TsubasaUser) (*model.TsubasaUser, error) {
	db := database.GetDB()
	var user model.TsubasaUser
	if err := db.First(&user, id).Error; err != nil {
		return nil, err
	}
	if name := strings.TrimSpace(input.Name); name != "" && name != user.Name {
		if !validPeerNameRe.MatchString(name) {
			return nil, errors.New("用户名格式无效")
		}
		user.Name = name
	}
	if pw := strings.TrimSpace(input.Password); pw != "" {
		user.Password = pw
	}
	if ips := strings.TrimSpace(input.IPs); ips != "" {
		user.IPs = ips
	}
	user.Remark = strings.TrimSpace(input.Remark)
	user.Enable = input.Enable
	user.Total = max(input.Total, 0)
	user.ExpiryTime = max(input.ExpiryTime, 0)

	if err := db.Save(&user).Error; err != nil {
		return nil, err
	}
	if err := s.applyPeersReload(); err != nil {
		logger.Warning("tsubasa reload after update user failed:", err)
	}
	return &user, nil
}

func (s *TsubasaService) DeleteUser(id int) error {
	if err := database.GetDB().Delete(&model.TsubasaUser{}, id).Error; err != nil {
		return err
	}
	return s.applyPeersReload()
}

func (s *TsubasaService) ResetUserTraffic(id int) error {
	if err := database.GetDB().Model(&model.TsubasaUser{}).Where("id = ?", id).Updates(map[string]any{
		"up":   0,
		"down": 0,
	}).Error; err != nil {
		return err
	}
	return nil
}

func (s *TsubasaService) applyDeltas(deltas []tsubasa.TrafficDelta) error {
	if len(deltas) == 0 {
		return nil
	}
	db := database.GetDB()
	return db.Transaction(func(tx *gorm.DB) error {
		for _, d := range deltas {
			if d.Up == 0 && d.Down == 0 {
				continue
			}
			if err := tx.Model(&model.TsubasaUser{}).
				Where("name = ?", d.Name).
				Updates(map[string]any{
					"up":   gorm.Expr("up + ?", d.Up),
					"down": gorm.Expr("down + ?", d.Down),
				}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *TsubasaService) applyPeersReload() error {
	users, err := s.getAllUsersRaw()
	if err != nil {
		return err
	}
	deltas, err := tsubasa.GetManager().ReloadPeers(users)
	if len(deltas) > 0 {
		_ = s.applyDeltas(deltas)
	}
	return err
}

func (s *TsubasaService) EnsureRunning() error {
	cfg, err := s.GetConfig()
	if err != nil || !cfg.Enable {
		return err
	}
	mgr := tsubasa.GetManager()
	if mgr.IsRunning() || mgr.IsManuallyStopped() {
		return nil
	}
	users, err := s.getAllUsersRaw()
	if err != nil {
		return err
	}
	return mgr.Start(cfg, users)
}

func (s *TsubasaService) SyncTrafficAndEnforceLimits() error {
	mgr := tsubasa.GetManager()
	if !mgr.IsRunning() {
		return nil
	}
	deltas, err := mgr.ScrapeTraffic()
	if err != nil {
		return err
	}
	if err := s.applyDeltas(deltas); err != nil {
		return err
	}

	users, err := s.getAllUsersRaw()
	if err != nil {
		return err
	}
	nowMs := time.Now().UnixMilli()
	var disableIDs []int
	for _, u := range users {
		if !u.Enable {
			continue
		}
		overQuota := u.Total > 0 && (u.Up+u.Down) >= u.Total
		expired := u.ExpiryTime > 0 && nowMs >= u.ExpiryTime
		if overQuota || expired {
			disableIDs = append(disableIDs, u.Id)
		}
	}
	if len(disableIDs) > 0 {
		if err := database.GetDB().Model(&model.TsubasaUser{}).
			Where("id IN ?", disableIDs).
			Update("enable", false).Error; err != nil {
			return err
		}
		return s.applyPeersReload()
	}
	return nil
}

func (s *TsubasaService) Start() error {
	cfg, err := s.GetConfig()
	if err != nil {
		return err
	}
	users, err := s.getAllUsersRaw()
	if err != nil {
		return err
	}
	return tsubasa.GetManager().Start(cfg, users)
}

func (s *TsubasaService) Stop() error {
	return tsubasa.GetManager().Stop(true)
}

func (s *TsubasaService) Restart() error {
	cfg, err := s.GetConfig()
	if err != nil {
		return err
	}
	users, err := s.getAllUsersRaw()
	if err != nil {
		return err
	}
	return tsubasa.GetManager().Restart(cfg, users)
}

func (s *TsubasaService) GetStatus() (*TsubasaStatusView, error) {
	cfg, err := s.GetConfig()
	if err != nil {
		return nil, err
	}
	users, err := s.getAllUsersRaw()
	if err != nil {
		return nil, err
	}
	mgr := tsubasa.GetManager()
	live := mgr.LiveUsersSnapshot()
	var onlineUsers, activeUsers int
	var totalUp, totalDown int64
	for _, u := range users {
		totalUp += u.Up
		totalDown += u.Down
		if u.Enable {
			activeUsers++
		}
		if st, ok := live[u.Name]; ok && st.Sessions > 0 {
			onlineUsers++
		}
	}
	view := &TsubasaStatusView{
		Running:     mgr.IsRunning(),
		BinaryPath:  tsubasa.FindBinary(),
		LastError:   mgr.LastError(),
		OnlineUsers: onlineUsers,
		TotalUsers:  len(users),
		ActiveUsers: activeUsers,
		TotalUp:     totalUp,
		TotalDown:   totalDown,
		Config:      cfg,
	}
	if view.Running {
		if about, err := mgr.About(); err == nil {
			view.About = about
			view.Version = about.Version
			view.Began = about.Began
		}
	}
	return view, nil
}

func (s *TsubasaService) GetUserLink(id int, hostOverride string) (string, string, error) {
	var user model.TsubasaUser
	if err := database.GetDB().First(&user, id).Error; err != nil {
		return "", "", err
	}
	cfg, err := s.GetConfig()
	if err != nil {
		return "", "", err
	}
	users, err := s.getAllUsersRaw()
	if err != nil {
		return "", "", err
	}
	if err := tsubasa.GetManager().WriteConfigs(cfg, users); err != nil {
		return "", "", err
	}
	host := strings.TrimSpace(hostOverride)
	if host == "" {
		host = strings.TrimSpace(cfg.PublicHost)
	}
	links, raw, err := tsubasa.GetManager().GenerateLinks(host)
	if err != nil {
		return "", raw, err
	}
	if link, ok := links[user.Name]; ok && link != "" {
		return rewriteLinkTransport(link, cfg.Transport), raw, nil
	}
	if link, ok := links[""]; ok && link != "" {
		return rewriteLinkTransport(link, cfg.Transport), raw, nil
	}
	return "", raw, errors.New("未在 tsubasa-tun -link 输出中找到该用户的链接")
}

func rewriteLinkTransport(link, transport string) string {
	if strings.TrimSpace(transport) != "faketcp" {
		return link
	}
	if strings.Contains(link, "transport=faketcp-auto") {
		return strings.ReplaceAll(link, "transport=faketcp-auto", "transport=faketcp")
	}
	if strings.Contains(link, "transport=") {
		return link
	}
	hashIdx := strings.Index(link, "#")
	base, frag := link, ""
	if hashIdx >= 0 {
		base, frag = link[:hashIdx], link[hashIdx:]
	}
	sep := "?"
	if strings.Contains(base, "?") {
		sep = "&"
	}
	return base + sep + "transport=faketcp" + frag
}

func (s *TsubasaService) GetLogs(after int) (*tsubasa.LogsResponse, error) {
	return tsubasa.GetManager().Logs(after)
}

type TsubasaTuneOverview struct {
	Env       tsubasa.TuneEnv        `json:"env"`
	Snapshots []tsubasa.TuneSnapshot `json:"snapshots"`
}

func (s *TsubasaService) GetTuneOverview(ctx context.Context) (*TsubasaTuneOverview, error) {
	env := tsubasa.ProbeTuneEnv(ctx)
	snaps, err := tsubasa.GetManager().ListTuneSnapshots()
	if err != nil {
		return nil, err
	}
	return &TsubasaTuneOverview{
		Env:       env,
		Snapshots: snaps,
	}, nil
}

func (s *TsubasaService) RunTune(ctx context.Context, req tsubasa.TuneRunRequest) (*tsubasa.TuneRunResult, error) {
	var warnings []string
	if req.AutoInstall {
		warnings = append(warnings, tsubasa.EnsureTuneDeps(ctx)...)
	}
	env := tsubasa.ProbeTuneEnv(ctx)

	var bench *tsubasa.BenchmarkResult
	var mbps float64
	var retransmits int64
	var retransRatePct float64

	if strings.ToLower(strings.TrimSpace(req.Mode)) == "manual" {
		if req.ManualMbps <= 0 {
			return nil, errors.New("手动模式下请填写大于 0 的带宽值 (Mbps)")
		}
		mbps = req.ManualMbps
	} else {
		var err error
		bench, err = tsubasa.RunLeasewebBenchmark(ctx)
		if err != nil {
			return nil, err
		}
		mbps = bench.SteadyMbps
		retransmits = bench.Retransmits
		retransRatePct = bench.RetransRatePct
	}

	plan := tsubasa.ComputeTunePlan(env, mbps, retransmits, retransRatePct, req.ForceHTB, env.Writable)
	if req.DryRun {
		return &tsubasa.TuneRunResult{
			Env:       env,
			Benchmark: bench,
			Plan:      plan,
			Applied:   false,
			Warnings:  warnings,
		}, nil
	}

	cfg, err := s.GetConfig()
	if err != nil {
		return nil, err
	}
	snapID := time.Now().Format("20060102-150405")
	snap := tsubasa.TuneSnapshot{
		ID:            snapID,
		CreatedAt:     time.Now().Format(time.RFC3339),
		Note:          fmt.Sprintf("%s · %.0fM (%s)", req.Mode, plan.TargetMbps, plan.Tier),
		Iface:         env.Iface,
		DefaultRoute:  env.DefaultRoute,
		InitSystem:    env.InitSystem,
		Sysctl:        env.CurrentSysctl,
		TsubasaMax:    cfg.MaxRate,
		TsubasaWindow: cfg.ConnWindow,
		TsubasaIdle:   cfg.Idle,
		AppliedPlan:   &plan,
	}
	if err := tsubasa.GetManager().SaveTuneSnapshot(snap); err != nil {
		return nil, err
	}

	persistedPath, applyWarnings, err := tsubasa.ApplySystemTune(ctx, env, plan)
	warnings = append(warnings, applyWarnings...)
	if err != nil {
		return nil, err
	}

	cfg.MaxRate = plan.TsubasaMaxRate
	cfg.ConnWindow = plan.TsubasaConnWindow
	cfg.Idle = plan.TsubasaIdle
	if _, err := s.SaveConfig(cfg); err != nil {
		warnings = append(warnings, fmt.Sprintf("更新 Tsubasa 配置告警: %v", err))
	}

	afterEnv := tsubasa.ProbeTuneEnv(ctx)
	return &tsubasa.TuneRunResult{
		Env:           afterEnv,
		Benchmark:     bench,
		Plan:          plan,
		Applied:       true,
		SnapshotID:    snapID,
		PersistedPath: persistedPath,
		Warnings:      warnings,
	}, nil
}

func (s *TsubasaService) RollbackTune(ctx context.Context, id string) ([]string, error) {
	snap, err := tsubasa.GetManager().LoadTuneSnapshot(id)
	if err != nil {
		return nil, err
	}
	warnings := tsubasa.RollbackSystemTune(ctx, *snap)
	cfg, err := s.GetConfig()
	if err != nil {
		return warnings, err
	}
	cfg.MaxRate = snap.TsubasaMax
	cfg.ConnWindow = snap.TsubasaWindow
	cfg.Idle = snap.TsubasaIdle
	if _, err := s.SaveConfig(cfg); err != nil {
		warnings = append(warnings, fmt.Sprintf("恢复 Tsubasa 参数告警: %v", err))
	}
	return warnings, nil
}
