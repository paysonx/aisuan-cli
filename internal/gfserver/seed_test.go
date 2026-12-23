package gfserver

import (
	"os"
	"strings"
	"testing"
	"time"

	"aisuan/internal/contract"
)

func TestSeedPopulatesSevenNodesAndTimeline(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, _ := startTestServer(t, false, func() time.Time { return now })
	s.cfgMu.Lock()
	s.cfg.OnlineWindowS = maxOnlineWindowS
	s.cfgMu.Unlock()
	s.seed()
	s.seed() // 幂等

	// 节点
	nodes, err := s.store.ListNodes()
	if err != nil || len(nodes) != 7 {
		t.Fatalf("nodes = %d, err = %v", len(nodes), err)
	}
	online, offline := 0, 0
	osCount := map[string]int{}
	for _, n := range nodes {
		osCount[n.OS]++
		if s.online(n.LastSeen) {
			online++
		} else {
			offline++
		}
	}
	if online != 6 || offline != 1 {
		t.Fatalf("online/offline = %d/%d，期望 6/1", online, offline)
	}
	off, err := s.store.GetNode("srv-edge-001")
	if err != nil || s.online(off.LastSeen) {
		t.Fatalf("离线节点 = %+v, err = %v", off, err)
	}
	if now.Sub(off.LastSeen) < 29*24*time.Hour {
		t.Fatalf("离线节点 last_seen 应回填 30 天: %v", off.LastSeen)
	}
	if osCount["Ubuntu 22.04.3 LTS"] != 2 || osCount["Rocky Linux 9.2"] != 2 || len(osCount) != 5 {
		t.Fatalf("OS 分布 = %v", osCount)
	}

	// 执行：21 条、3 失败、都在近 7 天
	execs, _ := s.store.ListAllExecResults(1000)
	if len(execs) != 21 {
		t.Fatalf("execs = %d", len(execs))
	}
	failed := 0
	perDay := map[string]int{}
	for _, e := range execs {
		if e.ExitCode != 0 {
			failed++
		}
		if e.CreatedAt.Before(now.AddDate(0, 0, -7)) || e.CreatedAt.After(now) {
			t.Fatalf("执行时间超范围: %v", e.CreatedAt)
		}
		perDay[e.CreatedAt.UTC().Format("2006-01-02")]++
	}
	if failed != 3 {
		t.Fatalf("failed = %d，期望 3", failed)
	}
	if len(perDay) != 7 {
		t.Fatalf("应覆盖 7 天: %v", perDay)
	}
	for day, n := range perDay {
		if n != 3 {
			t.Fatalf("%s 条数 = %d", day, n)
		}
	}

	// 报告：6 份、文件存在且非空
	reports, _ := s.store.ListReports()
	if len(reports) != 6 {
		t.Fatalf("reports = %d", len(reports))
	}
	for _, r := range reports {
		fi, err := os.Stat(r.StoredPath)
		if err != nil || fi.Size() == 0 {
			t.Fatalf("报告归档文件缺失: %s (%v)", r.StoredPath, err)
		}
		if len(r.Manifest) == 0 || !strings.Contains(string(r.Manifest), `"modules"`) {
			t.Fatalf("manifest 不完整: %s", r.Manifest)
		}
	}
}

func TestSeedSkippedWhenNodesExist(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	s, _ := startTestServer(t, false, func() time.Time { return now })
	_ = s.store.UpsertNodeAt(contract.NodeReport{MachineID: "real-1", Hostname: "h", OS: "Ubuntu"}, now)
	s.seed()
	nodes, _ := s.store.ListNodes()
	if len(nodes) != 1 || nodes[0].MachineID != "real-1" {
		t.Fatalf("非空库不应写入种子: %+v", nodes)
	}
	execs, _ := s.store.ListAllExecResults(100)
	if len(execs) != 0 {
		t.Fatalf("不应写执行: %d", len(execs))
	}
}
