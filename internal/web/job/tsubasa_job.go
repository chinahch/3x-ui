package job

import (
	"sync/atomic"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

type TsubasaJob struct {
	service service.TsubasaService
	running atomic.Bool
}

func NewTsubasaJob() *TsubasaJob {
	return &TsubasaJob{}
}

func (j *TsubasaJob) Run() {
	if !j.running.CompareAndSwap(false, true) {
		return
	}
	defer j.running.Store(false)

	if err := j.service.EnsureRunning(); err != nil {
		logger.Debug("tsubasa ensure running:", err)
		return
	}
	if err := j.service.SyncTrafficAndEnforceLimits(); err != nil {
		logger.Debug("tsubasa traffic sync:", err)
	}
}
