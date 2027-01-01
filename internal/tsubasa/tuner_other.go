//go:build !linux

package tsubasa

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func ProbeTuneEnv(_ context.Context) TuneEnv {
	return TuneEnv{
		InitSystem:    "unsupported",
		Writable:      map[string]bool{},
		CurrentSysctl: map[string]string{},
	}
}

func EnsureTuneDeps(_ context.Context) []string {
	return []string{"网络调优仅支持 Linux 服务器"}
}

func RunLeasewebBenchmark(_ context.Context) (*BenchmarkResult, error) {
	return nil, errors.New("网络调优仅支持 Linux 服务器")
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
	return nil, errors.New("网络调优仅支持 Linux 服务器")
}

func ApplySystemTune(_ context.Context, _ TuneEnv, _ TunePlan) (string, []string, error) {
	return "", nil, errors.New("网络调优仅支持 Linux 服务器")
}

func RollbackSystemTune(_ context.Context, _ TuneSnapshot) []string {
	return []string{"网络调优仅支持 Linux 服务器"}
}
