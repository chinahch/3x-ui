package controller

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tsubasa"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

type TsubasaController struct {
	tsubasaService service.TsubasaService
	localStatus    func() *service.Status
}

func NewTsubasaController(g *gin.RouterGroup, localStatus func() *service.Status) *TsubasaController {
	a := &TsubasaController{localStatus: localStatus}
	a.initRouter(g)
	return a
}

func detectServerHost(c *gin.Context, localStatus func() *service.Status) string {
	reqHost := strings.TrimSpace(c.Request.Host)
	if h, _, err := net.SplitHostPort(reqHost); err == nil {
		reqHost = h
	}
	reqHost = strings.Trim(reqHost, "[]")
	isLoopback := reqHost == "" || reqHost == "localhost" || reqHost == "127.0.0.1" || reqHost == "::1"
	if !isLoopback {
		return reqHost
	}
	if localStatus != nil {
		if st := localStatus(); st != nil {
			ip := strings.TrimSpace(st.PublicIP.IPv4)
			if ip != "" && ip != "N/A" {
				return ip
			}
		}
	}
	return reqHost
}

func (a *TsubasaController) initRouter(g *gin.RouterGroup) {
	g.GET("/status", a.getStatus)
	g.GET("/config", a.getConfig)
	g.POST("/config", a.saveConfig)
	g.POST("/start", a.start)
	g.POST("/stop", a.stop)
	g.POST("/restart", a.restart)
	g.GET("/users", a.listUsers)
	g.POST("/users/add", a.addUser)
	g.POST("/users/update/:id", a.updateUser)
	g.POST("/users/del/:id", a.deleteUser)
	g.POST("/users/reset/:id", a.resetUserTraffic)
	g.GET("/users/link/:id", a.getUserLink)
	g.GET("/logs", a.getLogs)
	g.GET("/tune/env", a.getTuneEnv)
	g.POST("/tune/run", a.runTune)
	g.POST("/tune/rollback", a.rollbackTune)
}

func (a *TsubasaController) getStatus(c *gin.Context) {
	status, err := a.tsubasaService.GetStatus()
	if err != nil {
		jsonMsg(c, "获取 Tsubasa 状态失败", err)
		return
	}
	status.DetectedHost = detectServerHost(c, a.localStatus)
	jsonObj(c, status, nil)
}

func (a *TsubasaController) getConfig(c *gin.Context) {
	cfg, err := a.tsubasaService.GetConfig()
	if err != nil {
		jsonMsg(c, "获取 Tsubasa 配置失败", err)
		return
	}
	jsonObj(c, cfg, nil)
}

func (a *TsubasaController) saveConfig(c *gin.Context) {
	var cfg model.TsubasaConfig
	if err := c.ShouldBind(&cfg); err != nil {
		jsonMsg(c, "配置参数无效", err)
		return
	}
	saved, err := a.tsubasaService.SaveConfig(&cfg)
	if err != nil {
		jsonMsg(c, "保存配置失败（若服务未启动请检查 tsubasa-tun 二进制或参数）", err)
		return
	}
	jsonObj(c, saved, nil)
}

func (a *TsubasaController) start(c *gin.Context) {
	err := a.tsubasaService.Start()
	jsonMsg(c, "启动 Tsubasa 服务", err)
}

func (a *TsubasaController) stop(c *gin.Context) {
	err := a.tsubasaService.Stop()
	jsonMsg(c, "停止 Tsubasa 服务", err)
}

func (a *TsubasaController) restart(c *gin.Context) {
	err := a.tsubasaService.Restart()
	jsonMsg(c, "重启 Tsubasa 服务", err)
}

func (a *TsubasaController) listUsers(c *gin.Context) {
	users, err := a.tsubasaService.ListUsers()
	if err != nil {
		jsonMsg(c, "获取用户列表失败", err)
		return
	}
	jsonObj(c, users, nil)
}

func (a *TsubasaController) addUser(c *gin.Context) {
	var input model.TsubasaUser
	if err := c.ShouldBind(&input); err != nil {
		jsonMsg(c, "用户参数无效", err)
		return
	}
	user, err := a.tsubasaService.AddUser(&input)
	if err != nil {
		jsonMsg(c, "添加用户失败", err)
		return
	}
	jsonObj(c, user, nil)
}

func (a *TsubasaController) updateUser(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, "无效的用户 ID", err)
		return
	}
	var input model.TsubasaUser
	if err := c.ShouldBind(&input); err != nil {
		jsonMsg(c, "用户参数无效", err)
		return
	}
	user, err := a.tsubasaService.UpdateUser(id, &input)
	if err != nil {
		jsonMsg(c, "更新用户失败", err)
		return
	}
	jsonObj(c, user, nil)
}

func (a *TsubasaController) deleteUser(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, "无效的用户 ID", err)
		return
	}
	err = a.tsubasaService.DeleteUser(id)
	jsonMsg(c, "删除用户", err)
}

func (a *TsubasaController) resetUserTraffic(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, "无效的用户 ID", err)
		return
	}
	err = a.tsubasaService.ResetUserTraffic(id)
	jsonMsg(c, "重置用户流量", err)
}

func (a *TsubasaController) getUserLink(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, "无效的用户 ID", err)
		return
	}
	host := strings.TrimSpace(c.Query("host"))
	if host == "" {
		host = detectServerHost(c, a.localStatus)
	}
	link, raw, err := a.tsubasaService.GetUserLink(id, host)
	if err != nil {
		jsonMsg(c, "生成链接失败", err)
		return
	}
	jsonObj(c, gin.H{
		"link": link,
		"raw":  raw,
	}, nil)
}

func (a *TsubasaController) getLogs(c *gin.Context) {
	after, _ := strconv.Atoi(c.DefaultQuery("after", "0"))
	logs, err := a.tsubasaService.GetLogs(after)
	if err != nil {
		jsonMsg(c, "获取日志失败", err)
		return
	}
	jsonObj(c, logs, nil)
}

func (a *TsubasaController) getTuneEnv(c *gin.Context) {
	overview, err := a.tsubasaService.GetTuneOverview(c.Request.Context())
	if err != nil {
		jsonMsg(c, "检测网络环境失败", err)
		return
	}
	jsonObj(c, overview, nil)
}

func (a *TsubasaController) runTune(c *gin.Context) {
	rc := http.NewResponseController(c.Writer)
	_ = rc.SetWriteDeadline(time.Now().Add(95 * time.Second))

	var req tsubasa.TuneRunRequest
	if err := c.ShouldBind(&req); err != nil {
		jsonMsg(c, "调优参数无效", err)
		return
	}
	res, err := a.tsubasaService.RunTune(c.Request.Context(), req)
	if err != nil {
		jsonMsg(c, "执行网络调优失败", err)
		return
	}
	jsonObj(c, res, nil)
}

func (a *TsubasaController) rollbackTune(c *gin.Context) {
	var body struct {
		ID string `json:"id" form:"id"`
	}
	if err := c.ShouldBind(&body); err != nil || strings.TrimSpace(body.ID) == "" {
		jsonMsg(c, "请提供有效的快照 ID", err)
		return
	}
	warnings, err := a.tsubasaService.RollbackTune(c.Request.Context(), body.ID)
	if err != nil {
		jsonMsg(c, "回滚失败", err)
		return
	}
	jsonObj(c, gin.H{"warnings": warnings}, nil)
}
