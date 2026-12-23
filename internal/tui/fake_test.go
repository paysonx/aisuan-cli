package tui

import (
	"context"
	"errors"
	"sync"
	"time"

	"aisuan/internal/contract"
)

// fakeBackend 是可在测试中注入的假 Backend，记录调用并允许按需定制返回值。
type fakeBackend struct {
	mu sync.Mutex

	precheckOut    string
	precheckDetail string
	precheckErr    error
	precheckCalls  int

	collectArtifact string
	collectErr      error
	collectCalls    [][]string
	collectProgress [][2]any

	loadPlan    StressPlan
	planExists  bool
	loadPlanErr error
	savedPlan   StressPlan
	savedPath   string
	savePlanErr error
	saveCalls   int

	startTaskID string
	startErr    error
	startPlan   StressPlan
	startCalls  int
	progress    PlanProgress
	progressErr error
	statusSeq   []contract.TaskStatus
	statusErr   error
	statusCalls int
	telemetry   Telemetry
	sampleErr   error
	cancelCalls int
	cancelErr   error

	reports      map[string]*contract.Report
	reportErr    map[string]error
	secondArt    string
	secondErr    error
	secondCalls  int
	secondReport *contract.Report

	artifacts     ReportArtifacts
	generateErr   error
	generateCalls int
	loadArt       ReportArtifacts
	loadArtExist  bool
	loadArtErr    error

	queryHWResult HardwareResult
	queryHWErr    error
	queryHWCalls  int
	lastQuery     HardwareQuery

	startToolID    string
	startToolErr   error
	startToolCalls int
	lastToolReq    TestToolRequest

	listTasks      []TaskSummary
	listTasksErr   error
	listTasksCalls int

	loadTask      TaskSummary
	loadTaskErr   error
	loadTaskCalls int
	loadTaskIDs   []string

	taskLog      string
	taskLogErr   error
	readLogCalls int
	readLogIDs   []string

	cancelTaskCalls int
	cancelTaskErr   error
	cancelTaskIDs   []string

	listRuns      []RunSummary
	listRunsErr   error
	listRunsCalls int

	loadRun      RunDetail
	loadRunErr   error
	loadRunCalls int
	loadRunNames []string
}

func (f *fakeBackend) Precheck(ctx context.Context) (string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.precheckCalls++
	return f.precheckOut, f.precheckDetail, f.precheckErr
}

func (f *fakeBackend) Collect(ctx context.Context, names []string, progress func(done, total int, name string)) (string, error) {
	f.mu.Lock()
	f.collectCalls = append(f.collectCalls, append([]string(nil), names...))
	art, err := f.collectArtifact, f.collectErr
	f.mu.Unlock()
	for i, n := range names {
		if progress != nil {
			progress(i+1, len(names), n)
		}
		f.mu.Lock()
		f.collectProgress = append(f.collectProgress, [2]any{i + 1, n})
		f.mu.Unlock()
	}
	return art, err
}

func (f *fakeBackend) LoadStressPlan(ctx context.Context) (StressPlan, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.loadPlan, f.planExists, f.loadPlanErr
}

func (f *fakeBackend) SaveStressPlan(ctx context.Context, plan StressPlan) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saveCalls++
	f.savedPlan = plan
	if f.savePlanErr != nil {
		return "", f.savePlanErr
	}
	if f.savedPath == "" {
		return "/tmp/stress-plan.json", nil
	}
	return f.savedPath, nil
}

func (f *fakeBackend) StartStress(ctx context.Context, plan StressPlan) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.startCalls++
	f.startPlan = plan
	if f.startErr != nil {
		return "", f.startErr
	}
	if f.startTaskID == "" {
		return "task-00000000-0000-4000-8000-000000000001", nil
	}
	return f.startTaskID, nil
}

func (f *fakeBackend) StressPlanProgress(ctx context.Context) (PlanProgress, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.progress, f.progressErr
}

func (f *fakeBackend) StressStatus(ctx context.Context, taskID string) (contract.TaskStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.statusCalls++
	if f.statusErr != nil {
		return "", f.statusErr
	}
	if len(f.statusSeq) == 0 {
		return contract.TaskRunning, nil
	}
	st := f.statusSeq[0]
	if len(f.statusSeq) > 1 {
		f.statusSeq = f.statusSeq[1:]
	}
	return st, nil
}

func (f *fakeBackend) SampleStress(ctx context.Context, taskID string) (Telemetry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sampleErr != nil {
		return Telemetry{}, f.sampleErr
	}
	return f.telemetry, nil
}

func (f *fakeBackend) CancelStress(ctx context.Context, taskID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancelCalls++
	return f.cancelErr
}

func (f *fakeBackend) LoadCollectReport(ctx context.Context, name string) (*contract.Report, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err, ok := f.reportErr[name]; ok {
		return nil, err
	}
	if r, ok := f.reports[name]; ok {
		return r, nil
	}
	return nil, errors.New("读取采集报告 " + name + " 失败")
}

func (f *fakeBackend) SecondCollect(ctx context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.secondCalls++
	if f.secondErr != nil {
		return "", f.secondErr
	}
	if f.secondReport != nil {
		if f.reports == nil {
			f.reports = map[string]*contract.Report{}
		}
		f.reports["collect-2"] = f.secondReport
	}
	if f.secondArt == "" {
		return "/tmp/collect-2", nil
	}
	return f.secondArt, nil
}

func (f *fakeBackend) GenerateReport(ctx context.Context) (ReportArtifacts, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.generateCalls++
	if f.generateErr != nil {
		return ReportArtifacts{}, f.generateErr
	}
	return f.artifacts, nil
}

func (f *fakeBackend) LoadReportResult(ctx context.Context) (ReportArtifacts, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.loadArt, f.loadArtExist, f.loadArtErr
}

func (f *fakeBackend) QueryHardware(ctx context.Context, q HardwareQuery) (HardwareResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queryHWCalls++
	f.lastQuery = q
	return f.queryHWResult, f.queryHWErr
}

func (f *fakeBackend) StartTestTool(ctx context.Context, req TestToolRequest) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.startToolCalls++
	f.lastToolReq = req
	if f.startToolErr != nil {
		return "", f.startToolErr
	}
	if f.startToolID == "" {
		return "task-00000000-0000-4000-8000-000000000001", nil
	}
	return f.startToolID, nil
}

func (f *fakeBackend) ListTasks(ctx context.Context) ([]TaskSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listTasksCalls++
	return f.listTasks, f.listTasksErr
}

func (f *fakeBackend) LoadTask(ctx context.Context, id string) (TaskSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loadTaskCalls++
	f.loadTaskIDs = append(f.loadTaskIDs, id)
	return f.loadTask, f.loadTaskErr
}

func (f *fakeBackend) ReadTaskLog(ctx context.Context, id string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.readLogCalls++
	f.readLogIDs = append(f.readLogIDs, id)
	return f.taskLog, f.taskLogErr
}

func (f *fakeBackend) CancelTask(ctx context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancelTaskCalls++
	f.cancelTaskIDs = append(f.cancelTaskIDs, id)
	return f.cancelTaskErr
}

func (f *fakeBackend) ListRuns(ctx context.Context) ([]RunSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listRunsCalls++
	return f.listRuns, f.listRunsErr
}

func (f *fakeBackend) LoadRun(ctx context.Context, name string) (RunDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loadRunCalls++
	f.loadRunNames = append(f.loadRunNames, name)
	return f.loadRun, f.loadRunErr
}

var _ = time.Now
