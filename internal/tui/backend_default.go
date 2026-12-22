package tui

import (
	"context"
	"errors"

	"aisuan/internal/contract"
)

// defaultBackend 是本地开发期的薄实现；依赖 Track A 尚未交付能力的动作
// 在 B2 中按计划接入，缺失部分返回明确错误并通过 Backend 注入点在集成时替换。
type defaultBackend struct {
	cfg Config
}

func newDefaultBackend(cfg Config) Backend {
	return &defaultBackend{cfg: cfg}
}

func (b *defaultBackend) Precheck(ctx context.Context) (string, string, error) {
	return "", "", errors.New("环境预检后端尚未接入")
}

func (b *defaultBackend) Collect(ctx context.Context, names []string, progress func(done, total int, name string)) (string, error) {
	return "", errors.New("硬件采集后端尚未接入")
}

func (b *defaultBackend) LoadStressPlan(ctx context.Context) (StressPlan, bool, error) {
	return StressPlan{}, false, errors.New("压测计划后端尚未接入")
}

func (b *defaultBackend) SaveStressPlan(ctx context.Context, plan StressPlan) (string, error) {
	return "", errors.New("压测计划后端尚未接入")
}

func (b *defaultBackend) StartStress(ctx context.Context, plan StressPlan) (string, error) {
	return "", errors.New("压测启动后端尚未接入")
}

func (b *defaultBackend) StressStatus(ctx context.Context, taskID string) (contract.TaskStatus, error) {
	return "", errors.New("压测状态后端尚未接入")
}

func (b *defaultBackend) SampleStress(ctx context.Context, taskID string) (Telemetry, error) {
	return Telemetry{}, errors.New("压测采样后端尚未接入")
}

func (b *defaultBackend) CancelStress(ctx context.Context, taskID string) error {
	return errors.New("压测取消后端尚未接入")
}

func (b *defaultBackend) LoadCollectReport(ctx context.Context, name string) (*contract.Report, error) {
	return nil, errors.New("采集报告读取后端尚未接入")
}

func (b *defaultBackend) SecondCollect(ctx context.Context) (string, error) {
	return "", errors.New("二次采集后端尚未接入")
}

func (b *defaultBackend) GenerateReport(ctx context.Context) (ReportArtifacts, error) {
	return ReportArtifacts{}, errors.New("报告生成需 Track A internal/report 与 internal/pdf 交付后接入（Backend.GenerateReport 注入点）")
}

func (b *defaultBackend) LoadReportResult(ctx context.Context) (ReportArtifacts, bool, error) {
	return ReportArtifacts{}, false, errors.New("报告产物读取后端尚未接入")
}
