package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"aisuan/internal/contract"
	"aisuan/internal/delivery"
	"aisuan/internal/task"
)

const tempCSVHeader = "timestamp,gpu,temp_c,power_w"

// tempSampler 执行一次温度/功耗采样并返回 nvidia-smi 原始输出。
type tempSampler func(ctx context.Context) (string, error)

// stressTaskCanceler 抽象压测任务取消接口，生产环境由 *task.Manager 实现。
type stressTaskCanceler interface {
	Cancel(ctx context.Context, id string) (*task.Task, error)
}

// monitorDeps 汇总温度/功耗监控的可注入依赖（命令、采样器、时钟与取消器均可替换）。
type monitorDeps struct {
	Executor  task.Executor
	NvidiaSmi string
	Sampler   tempSampler
	Now       func() time.Time
	Ticks     <-chan time.Time
	Canceler  stressTaskCanceler
	OnSample  func()
}

// tempReading 表示 nvidia-smi 的一行采样结果。
type tempReading struct {
	GPU       int
	TempC     float64
	TempValid bool
	TempRaw   string
	PowerRaw  string
}

// stressMonitor 在后台按 SampleSec 周期采样温度/功耗并写入 CSV，超温时取消压测任务。
type stressMonitor struct {
	mu          sync.Mutex
	guard       contract.TempGuard
	taskID      string
	deps        monitorDeps
	file        *os.File
	cancelOnce  sync.Once
	cancelCalls int
	cancelErr   error
	stop        chan struct{}
	stopOnce    sync.Once
	wg          sync.WaitGroup
}

// defaultTempSampler 使用给定执行器运行 nvidia-smi 温度/功耗查询。
func defaultTempSampler(exec task.Executor, nvidiaSmi string) tempSampler {
	return func(ctx context.Context) (string, error) {
		if exec == nil {
			return "", fmt.Errorf("无法执行温度采样：未配置命令执行器")
		}
		if strings.TrimSpace(nvidiaSmi) == "" {
			nvidiaSmi = "nvidia-smi"
		}
		stdout, code, err := exec.Run(ctx, []string{
			nvidiaSmi,
			"--query-gpu=temperature.gpu,power.draw",
			"--format=csv,noheader,nounits",
		}, "", nil)
		if err != nil {
			return "", fmt.Errorf("执行温度采样命令失败: %w", err)
		}
		if code != 0 {
			return "", fmt.Errorf("温度采样命令退出码 %d: %s", code, strings.TrimSpace(stdout))
		}
		return stdout, nil
	}
}

// parseTempReadings 解析 nvidia-smi 的 `temp, power` 行；温度非数值（如 [N/A]）标记为无效读数。
func parseTempReadings(output string) ([]tempReading, error) {
	var readings []tempReading
	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if line == "" {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) != 2 {
			return nil, fmt.Errorf("无法解析 nvidia-smi 采样输出行: %q", line)
		}
		tempRaw := strings.TrimSpace(parts[0])
		powerRaw := strings.TrimSpace(parts[1])
		r := tempReading{GPU: len(readings), TempRaw: tempRaw, PowerRaw: powerRaw}
		if v, err := strconv.ParseFloat(tempRaw, 64); err == nil {
			r.TempC = v
			r.TempValid = true
		}
		readings = append(readings, r)
	}
	if len(readings) == 0 {
		return nil, fmt.Errorf("nvidia-smi 采样无输出")
	}
	return readings, nil
}

// startStressMonitor 创建温度 CSV 并启动后台采样 goroutine。
func startStressMonitor(ctx context.Context, runDir, taskID string, guard contract.TempGuard, deps monitorDeps) (*stressMonitor, error) {
	if guard.MaxCelsius <= 0 {
		guard.MaxCelsius = 85
	}
	if guard.SampleSec <= 0 {
		guard.SampleSec = 2
	}
	path := delivery.TempCSVPath(runDir, taskID)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("创建温度采样目录失败: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, fmt.Errorf("创建温度采样文件 %s 失败: %w", path, err)
	}
	if _, err := f.WriteString(tempCSVHeader + "\n"); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("写入温度采样文件 %s 失败: %w", path, err)
	}
	m := &stressMonitor{
		guard:  guard,
		taskID: taskID,
		deps:   deps,
		file:   f,
		stop:   make(chan struct{}),
	}
	m.wg.Add(1)
	go m.loop(ctx)
	return m, nil
}

// loop 按注入的 Ticks 或真实 ticker（SampleSec 秒）周期采样；使用真实 ticker 时先立即采样一次。
func (m *stressMonitor) loop(ctx context.Context) {
	defer m.wg.Done()
	if m.deps.Ticks != nil {
		for {
			select {
			case <-ctx.Done():
				return
			case <-m.stop:
				return
			case <-m.deps.Ticks:
				m.sampleOnce(ctx)
			}
		}
	}
	interval := time.Duration(m.guard.SampleSec) * time.Second
	if interval <= 0 {
		interval = 2 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	m.sampleOnce(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.stop:
			return
		case <-ticker.C:
			m.sampleOnce(ctx)
		}
	}
}

func (m *stressMonitor) nowTime() time.Time {
	if m.deps.Now != nil {
		return m.deps.Now()
	}
	return time.Now()
}

// sampleOnce 执行一轮采样：写入 CSV、检查温度阈值，任一 GPU 温度 > MaxCelsius 时取消压测任务。
func (m *stressMonitor) sampleOnce(ctx context.Context) {
	sampler := m.deps.Sampler
	if sampler == nil {
		sampler = defaultTempSampler(m.deps.Executor, m.deps.NvidiaSmi)
	}
	out, err := sampler(ctx)
	if err == nil {
		readings, perr := parseTempReadings(out)
		if perr == nil {
			exceeded := false
			ts := m.nowTime().Format(time.RFC3339)
			m.mu.Lock()
			if m.file != nil {
				for _, r := range readings {
					_, _ = fmt.Fprintf(m.file, "%s,%d,%s,%s\n", ts, r.GPU, r.TempRaw, r.PowerRaw)
					if r.TempValid && r.TempC > float64(m.guard.MaxCelsius) {
						exceeded = true
					}
				}
			}
			m.mu.Unlock()
			if exceeded {
				m.triggerCancel()
			}
		}
	}
	if m.deps.OnSample != nil {
		m.deps.OnSample()
	}
}

// triggerCancel 仅取消一次压测任务，避免重复调用 Cancel。
func (m *stressMonitor) triggerCancel() {
	m.cancelOnce.Do(func() {
		m.mu.Lock()
		m.cancelCalls++
		m.mu.Unlock()
		if m.deps.Canceler == nil {
			return
		}
		_, err := m.deps.Canceler.Cancel(context.Background(), m.taskID)
		m.mu.Lock()
		m.cancelErr = err
		m.mu.Unlock()
	})
}

// Stop 停止采样 goroutine 并关闭 CSV 文件（可重复调用）。
func (m *stressMonitor) Stop() {
	m.stopOnce.Do(func() { close(m.stop) })
	m.wg.Wait()
	m.mu.Lock()
	if m.file != nil {
		_ = m.file.Close()
		m.file = nil
	}
	m.mu.Unlock()
}
